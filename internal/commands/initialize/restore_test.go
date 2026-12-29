package initialize

import (
	"reflect"
	"testing"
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
