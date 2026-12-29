package customerapi

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/xenforo-ltd/cli/internal/auth"
)

type fixedToken struct{}

func (fixedToken) LoadToken() (*auth.Token, error) {
	return &auth.Token{AccessToken: "fixture", External: true}, nil
}
func (fixedToken) SaveToken(*auth.Token) error { return nil }

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func reply(status int, body string) (*http.Response, error) {
	return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
}

func backupClient(f roundTrip) *Client {
	return &Client{baseURL: "https://example.test", httpClient: &http.Client{Transport: f}, store: fixedToken{}}
}

func TestCloudBackupSurvivesTemporaryFailures(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var steps []func() (*http.Response, error)
		client := backupClient(func(*http.Request) (*http.Response, error) {
			step := steps[0]
			steps = steps[1:]
			return step()
		})
		offline := func() (*http.Response, error) { return nil, errors.New("network is down") }
		status := func(code int, body string) func() (*http.Response, error) {
			return func() (*http.Response, error) { return reply(code, body) }
		}
		steps = []func() (*http.Response, error){
			offline, status(200, `{"download_id":9}`),
			status(200, `{"status":"pending"}`), offline, status(502, "bad gateway"), status(429, `{"errors":[]}`),
			status(200, `{"status":"completed","bytes":4}`),
			status(503, "maintenance"), status(200, "data"),
		}

		job, err := client.RequestCloudBackup(t.Context(), 41)
		if err != nil || job != 9 {
			t.Fatalf("job %d: %v", job, err)
		}
		body, size, err := client.OpenCloudBackup(t.Context(), 41, job)
		if err != nil {
			t.Fatal(err)
		}
		defer body.Close()
		if data, err := io.ReadAll(body); err != nil || string(data) != "data" || size != 4 {
			t.Fatalf("backup %q (%d): %v", data, size, err)
		}
		if len(steps) != 0 {
			t.Fatalf("%d responses unused", len(steps))
		}
	})
}

func TestCloudBackupGivesUp(t *testing.T) {
	for _, tc := range []struct {
		name     string
		respond  func() (*http.Response, error)
		want     string
		requests int
	}{
		{"refusals are final", func() (*http.Response, error) {
			return reply(403, `{"errors":[{"message":"Sign in with xf auth login --cloud-backups."}]}`)
		}, "API error: Sign in with xf auth login --cloud-backups.", 1},
		{"long outages end the wait", func() (*http.Response, error) { return nil, errors.New("network is down") }, "network is down", maxBackupFailures},
		{"a failed export is final", func() (*http.Response, error) { return reply(200, `{"status":"failed"}`) }, "backup #9 failed", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				requests := 0
				client := backupClient(func(*http.Request) (*http.Response, error) {
					requests++
					return tc.respond()
				})
				_, _, err := client.OpenCloudBackup(t.Context(), 41, 9)
				if err == nil || !strings.Contains(err.Error(), tc.want) {
					t.Fatalf("error = %v, want %q", err, tc.want)
				}
				if requests != tc.requests {
					t.Fatalf("%d requests, want %d", requests, tc.requests)
				}
			})
		})
	}
}

func TestCloudBackupStopsWaitingWhenCancelled(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		requests := 0
		client := backupClient(func(*http.Request) (*http.Response, error) {
			requests++
			cancel()
			return nil, errors.New("network is down")
		})
		if _, _, err := client.OpenCloudBackup(ctx, 41, 9); !errors.Is(err, context.Canceled) || requests != 1 {
			t.Fatalf("%d requests: %v", requests, err)
		}
	})
}

func TestErrorsStateTheReasonOnce(t *testing.T) {
	client := backupClient(func(*http.Request) (*http.Response, error) {
		return reply(403, `{"errors":[{"message":"Sign in again."}]}`)
	})
	if _, err := client.GetLicenses(t.Context()); err == nil || err.Error() != "API error: Sign in again." {
		t.Fatalf("error = %v", err)
	}
}

func TestSourceNamesHideInternalKeys(t *testing.T) {
	if got := SourceName(CloudSource(41)); got != "Cloud subscription #41" {
		t.Fatal(got)
	}
	if got := SourceName("ABC123"); got != "license ABC123" {
		t.Fatal(got)
	}
}
