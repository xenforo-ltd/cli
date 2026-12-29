package cloud

import (
	"testing"

	"github.com/xenforo-ltd/cli/internal/customerapi"
)

func TestAccessStatus(t *testing.T) {
	for _, tc := range []struct {
		name string
		sub  customerapi.CloudSubscription
		want string
	}{
		{"ready", customerapi.CloudSubscription{ID: 41, Activated: true, CanActivate: true, CanDownload: true}, "xf init my-forum --cloud 41"},
		{"not activated", customerapi.CloudSubscription{CanActivate: true}, "Activate local development in the customer area"},
		{"blocked before activation", customerapi.CloudSubscription{}, "Unavailable, check the subscription in the customer area"},
		{"blocked after activation", customerapi.CloudSubscription{Activated: true}, "Unavailable, check the subscription in the customer area"},
	} {
		if got := accessStatus(tc.sub); got != tc.want {
			t.Errorf("%s: %q", tc.name, got)
		}
	}
}
