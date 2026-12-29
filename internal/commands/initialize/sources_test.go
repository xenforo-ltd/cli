package initialize

import (
	"context"
	"errors"
	"testing"

	"github.com/xenforo-ltd/cli/internal/clierror"
	"github.com/xenforo-ltd/cli/internal/customerapi"
)

type fakeSources struct {
	licenses []customerapi.License
	subs     []customerapi.CloudSubscription
	cloudErr error
}

func (f fakeSources) GetLicenses(context.Context) ([]customerapi.License, error) {
	return f.licenses, nil
}
func (f fakeSources) HasCloudScope() bool { return true }
func (f fakeSources) CloudSubscriptions(context.Context) ([]customerapi.CloudSubscription, error) {
	return f.subs, f.cloudErr
}

func TestInstallationSources(t *testing.T) {
	license := []customerapi.License{{LicenseKey: "ABC", CanDownload: true}}
	outage := errors.New("Cloud is down")

	for _, tc := range []struct {
		name string
		api  fakeSources
		want []string
		err  error
	}{
		{"licenses and usable subscriptions", fakeSources{license, []customerapi.CloudSubscription{{ID: 41, CanDownload: true}, {ID: 42}}, nil}, []string{"ABC", "cloud-41"}, nil},
		{"licenses stay available when Cloud fails", fakeSources{license, nil, outage}, []string{"ABC"}, nil},
		{"Cloud failure is reported when it hides every source", fakeSources{nil, nil, outage}, nil, outage},
		{"nothing to install", fakeSources{}, nil, clierror.ErrNotFound},
		{"Cloud subscription that isn't ready", fakeSources{nil, []customerapi.CloudSubscription{{ID: 42, CanActivate: true}}, nil}, nil, clierror.ErrForbidden},
		{"licenses without downloads", fakeSources{[]customerapi.License{{LicenseKey: "OLD"}}, nil, nil}, nil, clierror.ErrForbidden},
	} {
		t.Run(tc.name, func(t *testing.T) {
			options, err := installationSources(t.Context(), tc.api)
			if !errors.Is(err, tc.err) {
				t.Fatalf("error = %v, want %v", err, tc.err)
			}
			if len(options) != len(tc.want) {
				t.Fatalf("options = %v", options)
			}
			for i, want := range tc.want {
				if options[i].Value != want {
					t.Fatalf("options = %v, want %v", options, tc.want)
				}
			}
		})
	}
}

func TestInstallationSourcesStopsWhenCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	api := fakeSources{licenses: []customerapi.License{{LicenseKey: "ABC", CanDownload: true}}, cloudErr: context.Canceled}
	if _, err := installationSources(ctx, api); !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v", err)
	}
}
