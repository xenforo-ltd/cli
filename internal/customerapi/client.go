// Package customerapi provides an authenticated HTTP client for the XenForo Customer API.
package customerapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/xenforo-ltd/cli/internal/auth"
	"github.com/xenforo-ltd/cli/internal/config"
	"github.com/xenforo-ltd/cli/internal/version"
)

// errAuthExpired indicates the authentication token has expired.
var errAuthExpired = errors.New("authentication expired")

// Client is an authenticated HTTP client for the XenForo Customer API.
// Concurrent refreshes are serialized within a client, and a refresh is
// skipped if another request has already replaced the stale token.
type Client struct {
	baseURL    string
	httpClient *http.Client
	store      tokenStore
	oauthCfg   *config.OAuthConfig
	refreshFn  func(ctx context.Context, staleToken string) error

	mu sync.Mutex
}

// tokenStore loads and saves credentials for API requests.
type tokenStore interface {
	LoadToken() (*auth.Token, error)
	SaveToken(token *auth.Token) error
}

// NewClient creates a new API client with authentication.
func NewClient() (*Client, error) {
	store, err := auth.NewStore()
	if err != nil {
		return nil, err
	}

	token, err := auth.RequireAuthFrom(store)
	if err != nil {
		return nil, fmt.Errorf("failed to load authentication token: %w", err)
	}

	cfg, err := config.Load()
	if err != nil {
		return nil, fmt.Errorf("failed to load customer API configuration: %w", err)
	}

	return &Client{
		baseURL: strings.TrimSuffix(token.BaseURL, "/"),
		httpClient: &http.Client{
			Timeout: 30 * time.Second,
		},
		store: store,
		oauthCfg: &config.OAuthConfig{
			BaseURL:  token.BaseURL,
			ClientID: cfg.OAuth.ClientID,
		},
	}, nil
}

// userAgent returns the CLI version and platform for API requests.
func userAgent() string {
	v := version.Get()
	return fmt.Sprintf("xenforo-cli/%s (%s/%s)", v.Version, v.OS, v.Arch)
}

// do sends an HTTP request and returns the response.
func (c *Client) do(ctx context.Context, method, path string, body io.Reader) (*http.Response, error) {
	var bodyBytes []byte

	if body != nil {
		data, err := io.ReadAll(body)
		if err != nil {
			return nil, fmt.Errorf("failed to read request body: %w", err)
		}

		bodyBytes = data
	}

	return c.doWithClient(ctx, c.httpClient, method, path, bodyBytes, true)
}

// getJSON performs a GET request and decodes the JSON response into result.
func (c *Client) getJSON(ctx context.Context, path string, result any) error {
	resp, err := c.do(ctx, http.MethodGet, path, nil)
	if err != nil {
		return err
	}

	defer resp.Body.Close()

	if err := checkResponse(resp); err != nil {
		return err
	}

	if err := json.NewDecoder(resp.Body).Decode(result); err != nil {
		return fmt.Errorf("failed to decode API response for %s: %w", path, err)
	}

	return nil
}

// doWithClient sends an authenticated request and, when allowRetry is true,
// refreshes once after a 401 except for external tokens. The caller must close
// a returned response body.
func (c *Client) doWithClient(ctx context.Context, client *http.Client, method, path string, body []byte, allowRetry bool) (*http.Response, error) {
	token, err := c.store.LoadToken()
	if err != nil {
		return nil, fmt.Errorf("failed to load authentication token from store: %w", err)
	}

	url := c.baseURL + path

	var bodyReader io.Reader
	if body != nil {
		bodyReader = bytes.NewReader(body)
	}

	req, err := http.NewRequestWithContext(ctx, method, url, bodyReader)
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}

	req.Header.Set("Authorization", "Bearer "+token.AccessToken)
	req.Header.Set("User-Agent", userAgent())
	req.Header.Set("Accept", "application/json")

	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request failed: %w", err)
	}

	if resp.StatusCode == http.StatusUnauthorized && allowRetry {
		resp.Body.Close()
		if token.External {
			return nil, fmt.Errorf("XF_TOKEN was rejected; replace it with a valid access token: %w", errAuthExpired)
		}

		refresh := c.refreshFn
		if refresh == nil {
			refresh = c.refreshToken
		}

		if err := refresh(ctx, token.AccessToken); err != nil {
			return nil, fmt.Errorf("authentication expired and refresh failed - run 'xf auth login': %w", err)
		}

		return c.doWithClient(ctx, client, method, path, body, false)
	}

	return resp, nil
}

// refreshToken serializes refreshes and skips one if the token has changed.
func (c *Client) refreshToken(ctx context.Context, staleToken string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	token, err := c.store.LoadToken()
	if err != nil {
		return fmt.Errorf("failed to load authentication token from store: %w", err)
	}

	if token.AccessToken != staleToken {
		return nil
	}

	if token.External {
		return fmt.Errorf("replace XF_TOKEN with a valid access token: %w", errAuthExpired)
	}

	if token.RefreshToken == "" {
		return fmt.Errorf("no refresh token available: %w", errAuthExpired)
	}

	oauthClient := auth.NewOAuthClient(c.oauthCfg)

	newToken, err := oauthClient.RefreshToken(ctx, token.RefreshToken)
	if err != nil {
		return fmt.Errorf("failed to refresh authentication token: %w", err)
	}

	if err := c.store.SaveToken(newToken); err != nil {
		return fmt.Errorf("failed to save refreshed authentication token: %w", err)
	}

	return nil
}

// apiError represents an error response from the API.
type apiError struct {
	Message string `json:"message"`
}

// errorResponse represents the error response structure from XenForo API.
type errorResponse struct {
	Errors []apiError `json:"errors"`
}

// parseError parses an API error response.
func parseError(body []byte) (*errorResponse, error) {
	var errResp errorResponse
	if err := json.Unmarshal(body, &errResp); err != nil {
		return nil, fmt.Errorf("failed to parse API error response: %w", err)
	}

	return &errResp, nil
}

// responseError is an unsuccessful HTTP response from the API.
type responseError struct {
	status int
	// message is the API's own explanation, or empty when it gave none.
	message string
	body    string
}

func (e *responseError) Error() string {
	if e.message != "" {
		return "API error: " + e.message
	}

	return fmt.Sprintf("API error (status %d): %s", e.status, strings.TrimSpace(e.body))
}

// checkResponse checks if an HTTP response indicates an error and returns a formatted error.
func checkResponse(resp *http.Response) error {
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return nil
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("API error (status %d): failed to read response: %w", resp.StatusCode, err)
	}

	result := &responseError{status: resp.StatusCode, body: string(body)}
	if errResp, err := parseError(body); err == nil && len(errResp.Errors) > 0 {
		result.message = errResp.Errors[0].Message
	}

	return result
}
