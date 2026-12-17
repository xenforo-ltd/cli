package selfupdate

import (
	"os"
	"path/filepath"
	"strings"
)

// packageManager describes a package manager that owns the installed binary.
type packageManager struct {
	name       string
	upgradeCmd string
}

// installedExecutable returns the resolved path of the running binary.
func installedExecutable() (string, error) {
	execPath, err := os.Executable()
	if err != nil {
		return "", err
	}

	return filepath.EvalSymlinks(execPath)
}

// detectPackageManager reports which package manager installed the binary at
// execPath, if any. Replacing a managed binary in place leaves the package
// manager recording the old version, so its own upgrade command must be used.
//
// Homebrew installs the cask under <prefix>/Caskroom/xf-cli/<version>/, and
// WinGet extracts portable packages under ...\WinGet\Packages\XenForo.CLI_<source>\.
// Both expose the binary through a link, so execPath must already be resolved.
// Separators are normalized here rather than with filepath, so a Windows path
// is recognized on any platform.
func detectPackageManager(execPath string) (packageManager, bool) {
	normalized := strings.ReplaceAll(strings.ToLower(execPath), `\`, "/")
	segments := strings.Split(normalized, "/")

	for i := 0; i+1 < len(segments); i++ {
		if segments[i] == "caskroom" && segments[i+1] == "xf-cli" {
			return packageManager{name: "Homebrew", upgradeCmd: "brew upgrade xf-cli"}, true
		}

		if i+2 < len(segments) && segments[i] == "winget" && segments[i+1] == "packages" &&
			strings.HasPrefix(segments[i+2], "xenforo.cli_") {
			return packageManager{name: "WinGet", upgradeCmd: "winget upgrade XenForo.CLI"}, true
		}
	}

	return packageManager{}, false
}
