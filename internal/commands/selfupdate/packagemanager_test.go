package selfupdate

import "testing"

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
		{name: "manual install", path: "/usr/local/bin/xf"},
		{name: "another cask", path: "/opt/homebrew/Caskroom/other/1.0/bin/xf"},
		{name: "another WinGet package", path: `C:\Users\Chris\AppData\Local\Microsoft\WinGet\Packages\Other.Tool_source\xf.exe`},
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
