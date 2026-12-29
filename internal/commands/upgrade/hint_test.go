package upgrade

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"charm.land/lipgloss/v2"
)

// The commands are meant to be pasted, so a shell has to accept them as shown.
func TestUpgradeCommandsRunWhenPasted(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("requires a POSIX shell")
	}
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	project := filepath.Join(dir, "It's $HOME (My Forum)")
	log := filepath.Join(dir, "calls.log")
	writeFile(t, filepath.Join(project, "compose.yaml"), "services: {}\n")
	writeFile(t, filepath.Join(dir, "bin", "xf"), "#!/bin/sh\necho \"$PWD: $*\" >> \"$XF_LOG\"\n")
	if err := os.Chmod(filepath.Join(dir, "bin", "xf"), 0o755); err != nil {
		t.Fatal(err)
	}

	var shown bytes.Buffer
	if _, err := lipgloss.Fprint(&shown, upgradeCommands(project, true, "XFMG")); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), "sh", "-c", shown.String())
	cmd.Env = append(os.Environ(), "PATH="+filepath.Join(dir, "bin")+":"+os.Getenv("PATH"), "XF_LOG="+log)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s: %v\n%s", shown.String(), err, output)
	}
	want := project + ": xf:upgrade\n" + project + ": xf-addon:upgrade XFMG --skip-unavailable\n"
	if got := readFile(t, log); got != want {
		t.Fatalf("ran:\n%swant:\n%s", got, want)
	}
}
