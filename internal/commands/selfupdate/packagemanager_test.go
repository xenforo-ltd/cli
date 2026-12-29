package selfupdate

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDetectPackageManager(t *testing.T) {
	tests := []struct {
		name     string
		path     string
		wantName string
		wantCmd  string
	}{
		{
			name:     "Homebrew on Apple silicon",
			path:     "/opt/homebrew/Caskroom/xf-cli/0.5.1/xf_macOS_arm64/bin/xf",
			wantName: "Homebrew",
			wantCmd:  "brew upgrade xf-cli",
		},
		{
			name:     "Homebrew on Intel",
			path:     "/usr/local/Caskroom/xf-cli/0.5.1/xf_macOS_amd64/bin/xf",
			wantName: "Homebrew",
			wantCmd:  "brew upgrade xf-cli",
		},
		{
			name:     "WinGet user scope",
			path:     `C:\Users\Chris\AppData\Local\Microsoft\WinGet\Packages\XenForo.CLI_Microsoft.Winget.Source_8wekyb3d8bbwe\xf_windows_amd64\bin\xf.exe`,
			wantName: "WinGet",
			wantCmd:  "winget upgrade XenForo.CLI",
		},
		{
			name:     "WinGet machine scope",
			path:     `C:\Program Files\WinGet\Packages\XenForo.CLI_Microsoft.Winget.Source_8wekyb3d8bbwe\xf_windows_amd64\bin\xf.exe`,
			wantName: "WinGet",
			wantCmd:  "winget upgrade XenForo.CLI",
		},
		{
			name:     "WinGet custom package root",
			path:     `D:\Tools\XenForo.CLI_Microsoft.Winget.Source_8wekyb3d8bbwe\xf_windows_amd64\bin\xf.exe`,
			wantName: "WinGet",
			wantCmd:  "winget upgrade XenForo.CLI",
		},
		{
			name:     "WinGet custom package root at the top of a drive",
			path:     `D:\XenForo.CLI_Microsoft.Winget.Source_8wekyb3d8bbwe\xf.exe`,
			wantName: "WinGet",
			wantCmd:  "winget upgrade XenForo.CLI",
		},
		{name: "manual install", path: "/usr/local/bin/xf"},
		{name: "another cask", path: "/opt/homebrew/Caskroom/other/1.0/bin/xf"},
		{name: "another WinGet package", path: `C:\Users\Chris\AppData\Local\Microsoft\WinGet\Packages\Other.Tool_source\xf.exe`},
		{name: "another package in a custom WinGet root", path: `D:\Tools\Other.Tool_source\xf.exe`},
		{name: "manual install in a XenForo.CLI folder", path: `D:\Tools\XenForo.CLI\xf.exe`},
		{name: "file named like a WinGet package", path: `D:\Tools\XenForo.CLI_source.exe`},
		{name: "Caskroom as the last segment", path: "/opt/homebrew/Caskroom"},
		{name: "WinGet Packages without a package", path: `C:\WinGet\Packages`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := detectPackageManager(tt.path)

			if ok != (tt.wantName != "") {
				t.Fatalf("detectPackageManager(%q) managed = %v, want %v", tt.path, ok, tt.wantName != "")
			}

			if got.name != tt.wantName || got.upgradeCmd != tt.wantCmd {
				t.Fatalf("detectPackageManager(%q) = %+v, want name %q and command %q", tt.path, got, tt.wantName, tt.wantCmd)
			}
		})
	}
}

// WinGet uses the path given to --location as is, so only its index file shows
// that it owns the binary.
func TestDetectPackageManagerWinGetLocation(t *testing.T) {
	const index = "XenForo.CLI_Microsoft.Winget.Source_8wekyb3d8bbwe.db"

	tests := []struct {
		name    string
		file    string
		managed bool
	}{
		{name: "index in the install location", file: index, managed: true},
		{name: "index in different case", file: "xenforo.cli_source.DB", managed: true},
		{name: "no index", file: "README.md"},
		{name: "index of another package", file: "Other.Tool_source.db"},
		{name: "another file named like the package", file: "XenForo.CLI_notes.txt"},
		{name: "index above the install location", file: filepath.Join("..", index)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			location := filepath.Join(t.TempDir(), "xf")
			binDir := filepath.Join(location, "xf_windows_amd64", "bin")

			if err := os.MkdirAll(binDir, 0o755); err != nil {
				t.Fatal(err)
			}

			if err := os.WriteFile(filepath.Join(location, tt.file), nil, 0o600); err != nil {
				t.Fatal(err)
			}

			got, ok := detectPackageManager(filepath.Join(binDir, "xf.exe"))

			if ok != tt.managed {
				t.Fatalf("managed = %v, want %v", ok, tt.managed)
			}

			if ok && got != winGet {
				t.Fatalf("detectPackageManager() = %+v, want %+v", got, winGet)
			}
		})
	}
}
