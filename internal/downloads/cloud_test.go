package downloads_test

import (
	"context"
	"strings"
	"testing"

	"github.com/xenforo-ltd/cli/internal/customerapi"
	"github.com/xenforo-ltd/cli/internal/downloads"
)

type cloudVersions map[string][]customerapi.Version

func (c cloudVersions) GetLicenseVersions(_ context.Context, _, product string) (*customerapi.LicenseVersions, error) {
	return &customerapi.LicenseVersions{Versions: c[product]}, nil
}

func (cloudVersions) GetDownloadInfo(context.Context, string, string, int) (*customerapi.DownloadInfo, error) {
	return &customerapi.DownloadInfo{}, nil
}

// Real pairings: a core patch release often ships with an unpatched add-on, or
// with one from an earlier release.
func TestCloudAddOnMatchesCoreRelease(t *testing.T) {
	version := func(id int, name string) customerapi.Version {
		return customerapi.Version{VersionID: id, VersionStr: name}
	}
	client := cloudVersions{
		"xenforo": {version(2040031, "2.4.0 Beta 1"), version(2031371, "2.3.13 (2026.11)"), version(2030973, "2.3.9 (2026.11)")},
		"xfes":    {version(2040010, "2.4.0 Alpha"), version(2031470, "2.3.14"), version(2031370, "2.3.13"), version(2030870, "2.3.8")},
		"xfmg":    {version(902040031, "2.4.0 Beta 1"), version(902031470, "2.3.14"), version(902031371, "2.3.13 (2026.11)"), version(902030973, "2.3.9 (2026.11)")},
		"xfnew":   {version(2040031, "2.4.0 Beta 1")},
	}

	for _, tc := range []struct {
		name, product, want string
		core                int
	}{
		{"unpatched add-on for a patched core", "xfes", "2.3.13", 2031371},
		{"add-on from an earlier release", "xfes", "2.3.8", 2030973},
		{"exact release of a prefixed ID", "xfmg", "2.3.13 (2026.11)", 2031371},
		{"beta stays with beta", "xfmg", "2.4.0 Beta 1", 2040031},
		{"earlier pre-release of the same series", "xfes", "2.4.0 Alpha", 2040031},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := downloads.ResolveSelections(t.Context(), client, "cloud-41", []string{tc.product}, tc.core, "", nil, nil)
			if err != nil || len(got) != 1 || got[0].VersionString != tc.want {
				t.Fatalf("got %+v, %v, want %s", got, err, tc.want)
			}
		})
	}

	t.Run("never a newer series", func(t *testing.T) {
		if got, err := downloads.ResolveSelections(t.Context(), client, "cloud-41", []string{"xfnew"}, 2031371, "", nil, nil); err == nil || !strings.Contains(err.Error(), "no matching xfnew") {
			t.Fatalf("got %+v, %v", got, err)
		}
	})
}
