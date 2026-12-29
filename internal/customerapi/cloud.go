package customerapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

// CloudSubscription contains public identifiers only. The site's subscription
// key never enters the CLI, including the cache or project metadata.
type CloudSubscription struct {
	ID              int    `json:"subscription_id"`
	Name            string `json:"name"`
	VersionID       int    `json:"version_id"`
	Version         string `json:"version_string"`
	Activated       bool   `json:"activated"`
	CanDownload     bool   `json:"can_download"`
	ExternalStorage bool   `json:"external_storage"`
	CanActivate     bool   `json:"can_activate"`
}

func (c *Client) CloudSubscriptions(ctx context.Context) ([]CloudSubscription, error) {
	var result struct {
		Subscriptions []CloudSubscription `json:"subscriptions"`
	}
	if err := c.getJSON(ctx, "/api/customer-oauth2/cloud-subscriptions", &result); err != nil {
		return nil, err
	}
	return result.Subscriptions, nil
}

// AvailableCloudSubscriptions returns none, without an error, if the login only
// covers licenses. An external token's access is unknown until it is used.
func (c *Client) AvailableCloudSubscriptions(ctx context.Context) ([]CloudSubscription, error) {
	t, err := c.store.LoadToken()
	if err != nil {
		return nil, fmt.Errorf("failed to load authentication token from store: %w", err)
	}
	if !t.External && !slices.Contains(strings.Fields(t.Scope), "cloud:development") {
		return nil, nil
	}
	subs, err := c.CloudSubscriptions(ctx)
	if refused, ok := errors.AsType[*responseError](err); ok && t.External && refused.status == http.StatusForbidden {
		return nil, nil
	}
	return subs, err
}

// CloudSource is the internal cache namespace for a subscription.
func CloudSource(id int) string { return fmt.Sprintf("cloud-%d", id) }

// SourceName describes a license or Cloud source in messages.
func SourceName(source string) string {
	if id := CloudID(source); id > 0 {
		return fmt.Sprintf("Cloud subscription #%d", id)
	}
	return "license " + source
}

func CloudID(source string) int {
	if raw, ok := strings.CutPrefix(source, "cloud-"); ok {
		if id, err := strconv.Atoi(raw); err == nil && id > 0 && CloudSource(id) == source {
			return id
		}
	}
	return 0
}

func downloadPath(action, source string, params url.Values) string {
	if params == nil {
		params = url.Values{}
	}
	route := "license-"
	if id := CloudID(source); id > 0 {
		route = "cloud-"
		params.Set("subscription_id", strconv.Itoa(id))
	} else {
		params.Set("license_key", source)
	}
	return "/api/customer-oauth2/" + route + action + "?" + params.Encode()
}
