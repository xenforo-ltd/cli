package initialize

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// Run as root in a Linux container; ordinary runs only check the mode.
func TestRestoreDirectoryIsPrivateToTheContainerUser(t *testing.T) {
	target := filepath.Join(t.TempDir(), "copy")
	if err := createPrivateTarget(target); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(target)
	if err != nil || info.Mode().Perm() != 0o700 {
		t.Fatalf("mode %v: %v", info.Mode(), err)
	}
	want := uint32(os.Getuid())
	if want == 0 {
		want = 82
	}
	if owner := info.Sys().(*syscall.Stat_t).Uid; owner != want {
		t.Fatalf("owner %d, want %d", owner, want)
	}
}
