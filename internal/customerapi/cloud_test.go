package customerapi

import (
	"net/http"
	"strings"
	"testing"

	"github.com/xenforo-ltd/cli/internal/auth"
)

type scopedToken struct {
	fixedToken
	token auth.Token
}

func (s scopedToken) LoadToken() (*auth.Token, error) { return &s.token, nil }

func TestAvailableCloudSubscriptions(t *testing.T) {
	const listed = `{"subscriptions":[{"subscription_id":41}]}`
	const refused = `{"errors":[{"message":"Sign in with xf auth login --cloud."}]}`

	for _, tc := range []struct {
		name     string
		token    auth.Token
		status   int
		body     string
		requests int
		count    int
		err      string
	}{
		{"signed in with Cloud access", auth.Token{Scope: "licenses:read cloud:development"}, 200, listed, 1, 1, ""},
		{"signed in for licenses only", auth.Token{Scope: "licenses:read"}, 200, listed, 0, 0, ""},
		{"refused despite Cloud access", auth.Token{Scope: "cloud:development"}, 403, refused, 1, 0, "Sign in with"},
		{"external token with Cloud access", auth.Token{External: true}, 200, listed, 1, 1, ""},
		{"external token for licenses only", auth.Token{External: true}, 403, refused, 1, 0, ""},
		{"external token during an outage", auth.Token{External: true}, 502, "bad gateway", 1, 0, "502"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			requests := 0
			client := backupClient(func(*http.Request) (*http.Response, error) {
				requests++
				return reply(tc.status, tc.body)
			})
			tc.token.AccessToken = "fixture"
			client.store = scopedToken{token: tc.token}

			subs, err := client.AvailableCloudSubscriptions(t.Context())
			if (err != nil) != (tc.err != "") || err != nil && !strings.Contains(err.Error(), tc.err) {
				t.Fatalf("error = %v, want %q", err, tc.err)
			}
			if len(subs) != tc.count || requests != tc.requests {
				t.Fatalf("%d subscriptions after %d requests", len(subs), requests)
			}
		})
	}
}
