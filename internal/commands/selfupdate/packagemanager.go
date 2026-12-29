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

var (
	homebrew = packageManager{name: "Homebrew", upgradeCmd: "brew upgrade xf-cli"}
	winGet   = packageManager{name: "WinGet", upgradeCmd: "winget upgrade XenForo.CLI"}
)

// winGetPrefix begins the lowercased name WinGet gives the package's directory
// and index file: XenForo.CLI_<source>.
const winGetPrefix = "xenforo.cli_"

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
// WinGet extracts portable packages under <root>\XenForo.CLI_<source>\. Only the
// package directory is matched for WinGet, because its root is configurable.
// Installing with --location omits that directory, so WinGet's index file is
// checked as well.
// Both expose the binary through a link, so execPath must already be resolved.
// Separators are normalized here rather than with filepath, so a Windows path
// is recognized on any platform.
func detectPackageManager(execPath string) (packageManager, bool) {
	normalized := strings.ReplaceAll(strings.ToLower(execPath), `\`, "/")
	segments := strings.Split(normalized, "/")

	for i := 0; i+1 < len(segments); i++ {
		if segments[i] == "caskroom" && segments[i+1] == "xf-cli" {
			return homebrew, true
		}

		if strings.HasPrefix(segments[i], winGetPrefix) {
			return winGet, true
		}
	}

	if hasWinGetIndex(execPath) {
		return winGet, true
	}

	return packageManager{}, false
}

// hasWinGetIndex reports whether WinGet's index for the package is in the
// install location of the binary at execPath. WinGet keeps the release archive's
// layout, so the location is the directory above xf_windows_amd64\bin. Parents
// beyond it are not searched, as they may hold unrelated installs.
func hasWinGetIndex(execPath string) bool {
	location := filepath.Join(filepath.Dir(execPath), "..", "..")

	entries, err := os.ReadDir(location)
	if err != nil {
		return false
	}

	for _, entry := range entries {
		name := strings.ToLower(entry.Name())
		if !entry.IsDir() && strings.HasPrefix(name, winGetPrefix) && strings.HasSuffix(name, ".db") {
			return true
		}
	}

	return false
}
