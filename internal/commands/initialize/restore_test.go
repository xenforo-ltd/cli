package initialize

import (
	"reflect"
	"testing"

	"github.com/xenforo-ltd/cli/internal/customerapi"
)

func TestSnapshotProducts(t *testing.T) {
	products, versions, err := snapshotProducts("XF\t2031570\nXFMG\t902031570", 2031570)
	if err != nil || !reflect.DeepEqual(products, []string{"xfmg"}) || versions["xfmg"] != 902031570 {
		t.Fatalf("products %v %v: %v", products, versions, err)
	}

	for _, tc := range []struct {
		name string
		core string
		ok   bool
	}{
		{"Cloud-only patch of the public release", "2031571", true},
		{"backup older than the release needs an upgrade", "2031470", false},
		{"backup older by a patch needs an upgrade", "2031569", false},
		{"backup from a newer release", "2031670", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, _, err := snapshotProducts("XF\t"+tc.core, 2031570); (err == nil) != tc.ok {
				t.Fatalf("error = %v", err)
			}
		})
	}
	if _, _, err := snapshotProducts("XF\t2031570", 2031571); err == nil {
		t.Fatal("accepted a backup that still needs a patch upgrade")
	}
}

// Files newer than the database need an upgrade, which a restore never runs.
func TestPublicAddOnStaysOnTheInstalledRelease(t *testing.T) {
	listed := []customerapi.Version{{VersionID: 902031570}, {VersionID: 902031472}, {VersionID: 902031470}, {VersionID: 902031471}}

	for _, tc := range []struct {
		name            string
		installed, want int
	}{
		{"published version", 902031470, 902031470},
		{"Cloud-only patch", 902031571, 902031570},
		{"newest public patch it includes", 902031473, 902031472},
		{"release that isn't listed", 902031371, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := publicAddOn(listed, tc.installed); got != tc.want {
				t.Fatalf("got %d, want %d", got, tc.want)
			}
		})
	}
}
