package initialize_test

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"fmt"
	"io/fs"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/xenforo-ltd/cli/internal/commands/initialize"
	"github.com/xenforo-ltd/cli/internal/config"
	"github.com/xenforo-ltd/cli/internal/environment"
	"github.com/xenforo-ltd/cli/internal/xf"
)

func TestCloudInstall(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX Docker fixture")
	}
	if os.Getenv("XF_CLOUD_CHILD") != "1" {
		cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestCloudInstall$")
		cmd.Env = append(os.Environ(), "XF_CLOUD_CHILD=1")
		output, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v\n%s", err, output)
		}
		// Shown before the work starts and again with the result.
		if _, restored, _ := strings.Cut(string(output), "Removed the incomplete copy"); strings.Count(restored, "uploads are missing") != 2 {
			t.Fatalf("incomplete backup not explained:\n%s", output)
		}
		// Login codes and password resets are only useful if they can be found.
		if !strings.Contains(string(output), "https://mail.copy.xf.local") {
			t.Fatalf("captured email address not shown:\n%s", output)
		}
		return
	}
	dir := t.TempDir()
	var backup bytes.Buffer
	gz := gzip.NewWriter(&backup)
	tw := tar.NewWriter(gz)
	for _, name := range []string{"./database/latest.sql", "./upload/data/avatars/avatar.jpg"} {
		if err := tw.WriteHeader(&tar.Header{Name: name, Size: 4}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte("data")); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}

	var blocked, unauthorised atomic.Bool
	var packages atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		action := strings.TrimPrefix(r.URL.Path, "/api/customer-oauth2/cloud-")
		if r.Header.Get("Authorization") != "Bearer fixture" || q.Has("license_key") || (action != "subscriptions" && q.Get("subscription_id") != "41") {
			t.Errorf("unexpected request %s", r.URL)
		}
		switch action {
		case "subscriptions":
			fmt.Fprint(w, `{"subscriptions":[{"subscription_id":41,"can_download":true,"version_id":2031570,"external_storage":true}]}`)
		case "downloadables":
			fmt.Fprint(w, `{"downloadables":[{"download_id":"xenforo","title":"XenForo"}]}`)
		case "versions":
			if q.Get("download_id") == "xfmg" {
				fmt.Fprint(w, `{"versions":[{"version_id":902031570,"version_string":"2.3.15","stable":true}]}`)
				return
			}
			fmt.Fprint(w, `{"versions":[{"version_id":2040031,"version_string":"2.4.0 Beta 1","stable":false},{"version_id":2031570,"version_string":"2.3.15","stable":true}]}`)
		case "download-info":
			if blocked.Load() {
				http.Error(w, `{"errors":[{"message":"suspended"}]}`, http.StatusForbidden)
				return
			}
			if q.Get("version_id") == "902031571" {
				http.Error(w, `{"errors":[{"message":"unavailable"}]}`, http.StatusNotFound)
				return
			}
			v := "2.3.15"
			if q.Get("version_id") == "2040031" {
				v = "2.4.0 Beta 1"
			}
			fmt.Fprintf(w, `{"download":{"version_string":%q,"filename":"package.zip"}}`, v)
		case "download":
			packages.Add(1)
			zw := zip.NewWriter(w)
			f, _ := zw.Create("upload/src/XF.php")
			fmt.Fprint(f, "core")
			if err := zw.Close(); err != nil {
				t.Error(err)
			}
		case "backup":
			if unauthorised.Load() {
				http.Error(w, `{"errors":[{"message":"Sign in with xf auth login --cloud-backups."}]}`, http.StatusForbidden)
				return
			}
			if r.Method == "POST" {
				fmt.Fprint(w, `{"download_id":9}`)
				return
			}
			if q.Get("download_id") != "9" {
				t.Error("wrong export")
			}
			fmt.Fprintf(w, `{"status":"completed","bytes":%d}`, backup.Len())
		case "backup-file":
			if q.Get("download_id") != "9" {
				t.Error("wrong file")
			}
			_, _ = w.Write(backup.Bytes())
		default:
			t.Errorf("unexpected endpoint %s", r.URL)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	// The site runs Cloud-only patches of XenForo and Media Gallery.
	docker := `#!/bin/sh
echo "$*" >> "` + filepath.Join(dir, "docker.log") + `"
case "$*" in
"info"|"compose version"|ps*|"volume ls"*) exit 0;;
"info --format"*) echo OrbStack;;
"network create"*) [ ! -f "` + filepath.Join(dir, "reserved") + `" ] || { echo "network already exists" >&2; exit 1; };;
"network rm"*) exit 0;;
*" up -d "*|*"healthcheck.sh"*|*"SHOW TABLES"*) exit 0;;
*"SELECT addon_id"*) printf 'XF\t2031571\nXFMG\t902031571\n';;
*"mysql mariadb"*) [ "$(/bin/cat)" = "data" ] || exit 8;;
*" down "*) exit 0;;
*"XF_SITE_URL"*) printf %s "$XF_SITE_URL" > "` + filepath.Join(dir, "board-url") + `"; echo ready;;
*"php -r"*) [ ! -f "` + filepath.Join(dir, "broken") + `" ] || exit 9; echo ready;;
*"cmd.php xf:rebuild-master-data") exit 0;;
*) echo "unexpected docker $*" >&2; exit 1;;
esac
`
	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(docker), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	t.Setenv("XF_TOKEN", "fixture")
	t.Setenv("XF_NO_INTERACTION", "true")
	t.Setenv("XF_OAUTH_BASE_URL", server.URL)
	t.Setenv("XF_CACHE_PATH", filepath.Join(dir, "cache"))
	cfg := filepath.Join(dir, "cfg.json")
	if err := os.WriteFile(cfg, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := config.Init(cfg); err != nil {
		t.Fatal(err)
	}
	install := func(name string) error {
		return initialize.Run(t.Context(), &initialize.InitOptions{TargetPath: filepath.Join(dir, name), CloudID: 41, VersionID: 2040031, AdminUser: "local", AdminPassword: "setup", AdminEmail: "local@example.invalid", SkipUp: true, SkipBuildJS: true})
	}
	if err := install("beta"); err != nil {
		t.Fatal(err)
	}
	meta, err := xf.ReadMetadata(filepath.Join(dir, "beta"))
	if err != nil || meta.CloudID != 41 || meta.LicenseKey != "" || meta.InstalledVersionID != 2040031 {
		t.Fatalf("metadata %+v: %v", meta, err)
	}
	blocked.Store(true)
	if err := install("blocked"); err == nil || !strings.Contains(err.Error(), "suspended") || packages.Load() != 1 {
		t.Fatalf("warm cache allowed: %v", err)
	}
	blocked.Store(false)
	target := filepath.Join(dir, "copy")
	restore := func() error {
		return initialize.Run(t.Context(), &initialize.InitOptions{TargetPath: target, CloudID: 41, Restore: true})
	}
	// Backup access is checked before anything is downloaded or created.
	unauthorised.Store(true)
	before := packages.Load()
	if err := restore(); err == nil || !strings.Contains(err.Error(), "--cloud-backups") || packages.Load() != before {
		t.Fatalf("restore without consent: %v", err)
	}
	if _, err := os.Lstat(target); !os.IsNotExist(err) {
		t.Fatalf("refused restore left its directory: %v", err)
	}
	unauthorised.Store(false)

	// Two restores can share a name if their directories do. The second must
	// not touch the first one's project.
	reserved := filepath.Join(dir, "reserved")
	if err := os.WriteFile(reserved, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := restore(); err == nil || !strings.Contains(err.Error(), "another restore") {
		t.Fatalf("concurrent restore: %v", err)
	}
	if log, err := os.ReadFile(filepath.Join(dir, "docker.log")); err != nil || !strings.HasSuffix(string(log), "network create xf-restore-copy\n") {
		t.Fatalf("concurrent restore changed the other project: %v\n%s", err, log)
	}
	if err := os.Remove(reserved); err != nil {
		t.Fatal(err)
	}

	// A failed restore removes its private data, so the same command works again.
	broken := filepath.Join(dir, "broken")
	if err := os.WriteFile(broken, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := restore(); err == nil || !strings.Contains(err.Error(), "rebuilding") {
		t.Fatalf("broken restore: %v", err)
	}
	if _, err := os.Lstat(target); !os.IsNotExist(err) {
		t.Fatalf("failed restore left its directory: %v", err)
	}
	log, err := os.ReadFile(filepath.Join(dir, "docker.log"))
	if err != nil || !strings.Contains(string(log), "down --volumes") {
		t.Fatalf("failed restore left its database: %v\n%s", err, log)
	}
	if err := os.WriteFile(filepath.Join(dir, "docker.log"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(broken); err != nil {
		t.Fatal(err)
	}

	if err := restore(); err != nil {
		t.Fatal(err)
	}
	log, err = os.ReadFile(filepath.Join(dir, "docker.log"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(log), "network rm xf-restore-copy") {
		t.Fatalf("restore kept its name reserved:\n%s", log)
	}
	// Backups have no compiled templates, so pages are blank until they are rebuilt.
	calls := string(log)
	rebuild, serve := strings.Index(calls, "xf:rebuild-master-data"), strings.Index(calls, "up -d caddy")
	if rebuild < 0 || rebuild > serve {
		t.Fatalf("site served before its templates were rebuilt:\n%s", calls)
	}
	// The copy's own rules must come last to keep captured email off the network.
	mailpit, local := strings.Index(calls, "compose.mailpit.yaml"), strings.Index(calls, "compose.cloud-local.yaml")
	if mailpit < 0 || mailpit > local {
		t.Fatalf("email is not captured privately:\n%s", calls)
	}
	meta, err = xf.ReadMetadata(target)
	if err != nil || !slices.Equal(meta.InstalledProducts, []string{"xenforo", "xfmg"}) {
		t.Fatalf("restored metadata %+v: %v", meta, err)
	}
	if avatar, err := os.ReadFile(filepath.Join(target, "data/avatars/avatar.jpg")); err != nil || string(avatar) != "data" {
		t.Fatalf("avatar: %v", err)
	}
	if site, err := os.ReadFile(filepath.Join(target, "src/cloud-url.txt")); err != nil || string(site) != "https://copy.xf.local" {
		t.Fatalf("URL %s: %v", site, err)
	}
	// XenForo drops config overrides when it rebuilds its options, so the
	// database can't keep the live site's address either.
	if saved, err := os.ReadFile(filepath.Join(dir, "board-url")); err != nil || string(saved) != "https://copy.xf.local" {
		t.Fatalf("saved URL %s: %v", saved, err)
	}
	// The address must survive restarts, or links in the copy break.
	env, err := environment.ReadEnvFile(filepath.Join(target, ".env"))
	if port, convErr := strconv.Atoi(env["XF_LOCAL_PORT"]); err != nil || convErr != nil || port < 1024 {
		t.Fatalf("port %q: %v %v", env["XF_LOCAL_PORT"], err, convErr)
	}
	// Setting up Docker again would put the live data on the network.
	private := snapshotFiles(t, target)
	for _, opts := range []initialize.InitOptions{
		{},
		{ExistingOnly: true, StartContainers: true},
		{Contexts: []string{"caddy", "mysql"}},
		{EnvFlags: []string{"XF_DEBUG=1"}},
		{CloudID: 41},
	} {
		opts.TargetPath = target
		if err := initialize.Run(t.Context(), &opts); err == nil || !strings.Contains(err.Error(), "restored Cloud copy") || strings.Contains(err.Error(), "without --cloud") {
			t.Fatalf("init in a restored copy with %+v: %v", opts, err)
		}
	}
	if got := snapshotFiles(t, target); !maps.Equal(got, private) {
		t.Fatal("init changed a restored copy")
	}
	if err := install("beta"); err == nil || !strings.Contains(err.Error(), "without --cloud") {
		t.Fatalf("init in a clean Cloud installation: %v", err)
	}
	if err := restore(); err == nil || !strings.Contains(err.Error(), "choose a new directory") {
		t.Fatalf("existing project: %v", err)
	}
	if _, err := os.Stat(filepath.Join(target, "data/avatars/avatar.jpg")); err != nil {
		t.Fatalf("existing project damaged: %v", err)
	}
}

// snapshotFiles returns the contents of every file below root.
func snapshotFiles(t *testing.T, root string) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || !entry.Type().IsRegular() {
			return err
		}
		data, err := os.ReadFile(path)
		files[path] = string(data)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}
