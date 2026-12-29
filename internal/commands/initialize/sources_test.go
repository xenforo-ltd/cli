package initialize

import (
	"context"
	"errors"
	"maps"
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
func (f fakeSources) AvailableCloudSubscriptions(context.Context) ([]customerapi.CloudSubscription, error) {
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

func TestSetSource(t *testing.T) {
	overrides := map[string]int{"xfmg": 902031570}
	for _, tc := range []struct {
		name, from, to string
		cloudID        int
		overrides      map[string]int
	}{
		{"license to Cloud", "ABC", "cloud-41", 41, map[string]int{}},
		{"Cloud to license", "cloud-41", "ABC", 0, map[string]int{}},
		{"Cloud to Cloud", "cloud-41", "cloud-42", 42, map[string]int{}},
		{"unchanged", "cloud-41", "cloud-41", 41, overrides},
	} {
		t.Run(tc.name, func(t *testing.T) {
			opts := &InitOptions{
				LicenseKey: tc.from, CloudID: customerapi.CloudID(tc.from),
				coreVersions:     []customerapi.Version{{VersionID: 2031570}},
				productTitleMap:  map[string]string{"xfmg": "Media Gallery"},
				productOverrides: maps.Clone(overrides),
			}
			opts.setSource(tc.to)
			if opts.LicenseKey != tc.to || opts.CloudID != tc.cloudID {
				t.Fatalf("source %q, Cloud ID %d", opts.LicenseKey, opts.CloudID)
			}
			if opts.productOverrides == nil || !maps.Equal(opts.productOverrides, tc.overrides) {
				t.Fatalf("overrides = %#v", opts.productOverrides)
			}
			if changed := tc.from != tc.to; changed != (len(opts.coreVersions) == 0) || changed != (len(opts.productTitleMap) == 0) {
				t.Fatalf("cached choices: %v %v", opts.coreVersions, opts.productTitleMap)
			}
		})
	}
}
