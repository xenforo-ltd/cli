package initialize

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	mathrand "math/rand/v2"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/xenforo-ltd/cli/internal/clierror"
	"github.com/xenforo-ltd/cli/internal/customerapi"
	"github.com/xenforo-ltd/cli/internal/downloads"
	"github.com/xenforo-ltd/cli/internal/environment"
	"github.com/xenforo-ltd/cli/internal/setup"
	"github.com/xenforo-ltd/cli/internal/ui"
	"github.com/xenforo-ltd/cli/internal/xf"
)

const externalStorageNotice = "This backup is incomplete. The site keeps files in external storage, so attachments, avatars and other uploads are missing from the copy. Contact XenForo support if you need them."

// containerUserID is www-data in the PHP image.
const containerUserID = 82

// restoreCloud builds a private copy of a Cloud site from its latest backup.
// The directory and Docker project are new, so a failure removes both and the
// same command can be run again.
func restoreCloud(ctx context.Context, opts *InitOptions) (err error) {
	customInstall := opts.AdminEmail != "" || opts.AdminPassword != "" || opts.AdminUser != "" || opts.VersionID != 0 || len(opts.Products) > 0
	customDocker := opts.SkipUp || opts.SkipInstall || len(opts.Contexts) > 0 || opts.EnvFile != "" || len(opts.EnvFlags) > 0 || opts.StartContainers
	if opts.CloudID <= 0 || customInstall || customDocker {
		return clierror.Usage(fmt.Errorf("--restore requires --cloud and uses the backup's versions, accounts and a dedicated Docker configuration: %w", clierror.ErrInvalidInput))
	}
	if opts.InstanceName == "" {
		opts.InstanceName = environment.GenerateInstanceName(filepath.Base(opts.TargetPath))
	}
	if environment.GenerateInstanceName(opts.InstanceName) != opts.InstanceName {
		return clierror.Usage(fmt.Errorf("invalid instance name: %w", clierror.ErrInvalidInput))
	}
	if _, err := os.Lstat(opts.TargetPath); !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("%s already exists, choose a new directory for the restore", opts.TargetPath)
	}
	if err := setup.CheckPrerequisites(ctx); err != nil {
		return err
	}
	// Held until any cleanup has finished, because cleanup removes the project.
	release, err := environment.ReserveProject(ctx, opts.InstanceName)
	if err != nil {
		return err
	}
	defer func() {
		if err := release(); err != nil {
			ui.PrintWarning(err.Error())
		}
	}()
	if exists, err := environment.ProjectExists(ctx, opts.InstanceName); err != nil {
		return err
	} else if exists {
		return fmt.Errorf("instance name %q is already used by a Docker project, choose another with --instance", opts.InstanceName)
	}
	client, err := customerapi.NewClient()
	if err != nil {
		return err
	}
	// Queue the backup first. This checks backup access before anything is
	// downloaded, and the export is prepared in the meantime.
	job, err := client.RequestCloudBackup(ctx, opts.CloudID)
	if err != nil {
		return err
	}
	subs, err := client.CloudSubscriptions(ctx)
	if err != nil {
		return err
	}
	externalStorage := false
	for _, sub := range subs {
		if sub.ID == opts.CloudID && sub.CanDownload {
			opts.VersionID = sub.VersionID
			externalStorage = sub.ExternalStorage
			break
		}
	}
	if opts.VersionID <= 0 {
		return fmt.Errorf("check development access for Cloud subscription #%d in the customer area", opts.CloudID)
	}
	if externalStorage {
		ui.PrintWarning(externalStorageNotice)
	}
	ui.PrintWarning("Restoring private member data and uploads. Keep this directory and its Docker volumes private.")
	port, err := freeLocalPort()
	if err != nil {
		return err
	}
	if err := createPrivateTarget(opts.TargetPath); err != nil {
		return err
	}
	var runner *environment.Runner
	started := false
	defer func() {
		if err == nil {
			return
		}
		if !started {
			runner = nil
		}
		removeIncompleteRestore(runner, opts.TargetPath)
	}()
	sql, err := os.CreateTemp("", "xf-cloud-*.sql")
	if err != nil {
		return err
	}
	defer func() {
		if err := os.Remove(sql.Name()); err != nil {
			ui.PrintWarning("Could not delete the temporary database dump, which contains private data: " + err.Error())
		}
	}()
	defer sql.Close()

	opts.Products = []string{"xenforo"}
	opts.AdminEmail = "admin@example.invalid"
	opts.SkipUp = true
	opts.Contexts = []string{"caddy", "mysql", "development", "mailpit", environment.CloudCopyContext}
	opts.envResolved = map[string]string{"XF_DB_PASSWORD": rand.Text(), "XF_DEVELOPMENT": "0", "XF_DEBUG": "0", "XF_LOCAL_PORT": strconv.Itoa(port)}
	if os.Getuid() > 0 {
		opts.envResolved["XF_LOCAL_USER"] = fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid())
	}
	if err := executeInit(ctx, opts); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(opts.TargetPath, "src", "config.override.php"), []byte(restoreConfig), 0644); err != nil {
		return err
	}
	ui.PrintInfo("Preparing the latest completed Cloud backup…")
	body, size, err := client.OpenCloudBackup(ctx, opts.CloudID, job)
	if err != nil {
		return err
	}
	defer body.Close()
	ui.PrintInfo("Extracting uploads and database…")
	if err := unpackBackup(body, size, opts.TargetPath, sql); err != nil {
		return fmt.Errorf("extracting Cloud backup: %w", err)
	}
	if _, err := sql.Seek(0, io.SeekStart); err != nil {
		return err
	}
	if err := normalizeRuntimeStorage(opts.TargetPath); err != nil {
		return err
	}
	runner, err = environment.NewRunner(opts.TargetPath)
	if err != nil {
		return err
	}
	ui.PrintInfo("Importing the database into a new MariaDB volume…")
	if exists, err := environment.ProjectExists(ctx, opts.InstanceName); err != nil {
		return err
	} else if exists {
		return fmt.Errorf("instance name %q is now used by another Docker project", opts.InstanceName)
	}
	started = true
	if err := runner.Compose(ctx, nil, os.Stdout, os.Stderr, "up", "-d", "mysql"); err != nil {
		return err
	}
	installed, err := importCloudDB(ctx, runner, sql)
	if err != nil {
		return err
	}
	if err := restoreProducts(ctx, client, opts, installed); err != nil {
		return err
	}
	if err := runner.Compose(ctx, nil, os.Stdout, os.Stderr, "up", "-d", "xf"); err != nil {
		return err
	}
	if err := runRestorePHP(ctx, runner, rebuildPHP, map[string]string{"XF_RESTORING": "1"}); err != nil {
		return fmt.Errorf("rebuilding restored caches: %w", err)
	}
	// The archive's compiled templates and phrases are never restored, and
	// XenForo renders a missing template as an empty page.
	ui.PrintInfo("Rebuilding templates, phrases and styles…")
	if err := runner.ExecOutput(ctx, "xf", nil, io.Discard, "php", "cmd.php", "xf:rebuild-master-data"); err != nil {
		return fmt.Errorf("rebuilding templates and phrases: %w", err)
	}
	if err := runner.Compose(ctx, nil, os.Stdout, os.Stderr, "up", "-d", "caddy"); err != nil {
		return err
	}
	siteURL, err := runner.GetURL(ctx)
	if err != nil {
		return err
	}
	if err := runRestorePHP(ctx, runner, saveURLPHP, map[string]string{"XF_SITE_URL": siteURL}); err != nil {
		return fmt.Errorf("saving the local address: %w", err)
	}
	if err := os.WriteFile(filepath.Join(opts.TargetPath, "src", "cloud-url.txt"), []byte(siteURL), 0644); err != nil {
		return err
	}
	mailURL, err := runner.GetMailURL(ctx)
	if err != nil {
		return err
	}
	ui.PrintSuccess("Restored Cloud development copy at " + siteURL)
	ui.PrintInfo("Email is never delivered. Read it, including login codes and password resets, at " + mailURL)
	ui.PrintInfo("Sign in with your existing forum account. Third-party add-ons and Enhanced Search are disabled.")
	if externalStorage {
		ui.PrintWarning(externalStorageNotice)
	}
	return nil
}

// runRestorePHP runs a script that prints "ready" once it has finished. PHP can
// exit successfully without finishing.
func runRestorePHP(ctx context.Context, runner *environment.Runner, script string, env map[string]string) error {
	var output bytes.Buffer
	if err := runner.ExecOutput(ctx, "xf", env, &output, "php", "-r", script); err != nil {
		return err
	}
	if strings.TrimSpace(output.String()) != "ready" {
		return errors.New("XenForo did not confirm that it finished")
	}
	return nil
}

// createPrivateTarget makes a new directory that only this user and the
// container can enter. It protects the uploads inside, which the container
// needs to be able to write.
func createPrivateTarget(target string) error {
	if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
		return err
	}
	if err := os.Mkdir(target, 0700); err != nil {
		return err
	}
	// The container normally runs as this user. PHP doesn't run as root, so then
	// it needs a directory that belongs to its own account.
	if os.Getuid() == 0 {
		return os.Chown(target, containerUserID, containerUserID)
	}
	return nil
}

// removeIncompleteRestore deletes the private data left by a failed restore.
// runner is nil if no containers were started.
func removeIncompleteRestore(runner *environment.Runner, target string) {
	// The restore's own context may already have been cancelled.
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	var output bytes.Buffer
	var err error
	if runner != nil {
		if err = runner.Compose(ctx, nil, &output, &output, "down", "--volumes", "--remove-orphans"); err != nil {
			ui.PrintHiddenOutputTail("Docker output", strings.Split(strings.TrimSpace(output.String()), "\n"))
		}
	}
	// Compose needs the project's files, so keep them if it couldn't finish.
	if err == nil {
		err = os.RemoveAll(target)
	}
	if err != nil {
		ui.PrintWarning("Could not remove the incomplete copy: " + err.Error())
		ui.PrintWarning("It may contain private data. Run xf compose down --volumes in " + target + ", then delete the directory.")
		return
	}
	ui.PrintInfo("Removed the incomplete copy. Run the same command to try again.")
}

// freeLocalPort picks an unused port for the copy to keep. Docker would assign
// a different one after each restart, leaving the site's saved address wrong.
// The range is below the ports that operating systems hand out themselves.
func freeLocalPort() (int, error) {
	const first, count = 20000, 10000
	var lastErr error
	for range 50 {
		port := first + mathrand.IntN(count)
		listener, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
		if err != nil {
			lastErr = err
			continue
		}
		if err := listener.Close(); err != nil {
			return 0, err
		}
		return port, nil
	}
	return 0, fmt.Errorf("finding a free local port: %w", lastErr)
}

func importCloudDB(ctx context.Context, r *environment.Runner, sql io.Reader) (string, error) {
	user, pw := r.DatabaseCredentials()
	env := map[string]string{"MYSQL_PWD": pw}
	args := []string{"mariadb", "--binary-mode", "--local-infile=0", "--max-allowed-packet=1G", "--batch", "--skip-column-names", "--user=" + user, "--database=" + r.DatabaseName()}
	query := func(statement string) (string, error) {
		var buf bytes.Buffer
		err := r.ExecOutput(ctx, "mysql", env, &buf, append(args, "-e", statement)...)
		return strings.TrimSpace(buf.String()), err
	}
	ready, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	if err := r.Compose(ready, nil, io.Discard, os.Stderr, "exec", "-T", "mysql", "sh", "-c", `until healthcheck.sh --connect --innodb_initialized >/dev/null 2>&1; do sleep 1; done`); err != nil {
		return "", fmt.Errorf("waiting for MariaDB: %w", err)
	}
	tables, err := query("SHOW TABLES")
	if err != nil {
		return "", err
	}
	if tables != "" {
		return "", fmt.Errorf("refusing to restore over existing database tables")
	}
	if err := r.ExecInput(ctx, "mysql", env, sql, args...); err != nil {
		return "", fmt.Errorf("importing Cloud database: %w", err)
	}
	return query(localizeSQL)
}

func restoreProducts(ctx context.Context, client *customerapi.Client, opts *InitOptions, installed string) error {
	products, overrides, err := snapshotProducts(installed, opts.VersionID)
	if err != nil {
		return err
	}
	for _, product := range products {
		listed, err := client.GetLicenseVersions(ctx, opts.LicenseKey, product)
		if err != nil {
			return err
		}
		if version := publicAddOn(listed.Versions, overrides[product]); version > 0 {
			overrides[product] = version
			continue
		}
		// A disabled add-on may have been left behind by the site's upgrades.
		addOn := downloads.AddOnIDs[product]
		ui.PrintWarning(fmt.Sprintf("The backup's %s release isn't available, so the copy has newer files. Run xf xf-addon:upgrade %s in the copy before using it.", addOn, addOn))
		delete(overrides, product)
	}
	if len(products) > 0 {
		opts.Products = products
		opts.productOverrides = overrides
		files, err := downloadProducts(ctx, client, opts, opts.productTitleMap)
		if err != nil {
			return err
		}
		if err := downloads.ExtractCachedFiles(files, opts.TargetPath, opts.productTitleMap, "Extracted"); err != nil {
			return err
		}
	}
	return xf.WriteMetadata(opts.TargetPath, &xf.Metadata{CloudID: opts.CloudID, InstanceName: opts.InstanceName, InstalledProducts: append([]string{"xenforo"}, products...), InstalledVersionID: opts.VersionID, InstalledVersion: opts.versionString})
}

// publicAddOn returns the download that matches an installed add-on, or 0. A
// Cloud-only patch has no public download, so it uses the newest public version
// of the release it patches. The last digit of a version ID is the patch.
func publicAddOn(listed []customerapi.Version, installed int) int {
	best := 0
	for _, v := range listed {
		if v.VersionID/10 == installed/10 && v.VersionID <= installed {
			best = max(best, v.VersionID)
		}
	}
	return best
}

// Use the dump's exact installed add-on IDs. A newer beta can then be tested
// with xf upgrade, never as an implicit part of importing a live database.
func snapshotProducts(installed string, current int) ([]string, map[string]int, error) {
	ids := map[string]string{}
	for product, addon := range downloads.AddOnIDs {
		ids[addon] = product
	}
	var products []string
	overrides := map[string]int{}
	core := 0
	for line := range strings.SplitSeq(installed, "\n") {
		addon, raw, _ := strings.Cut(line, "\t")
		version, err := strconv.Atoi(raw)
		if err != nil || version <= 0 {
			return nil, nil, fmt.Errorf("invalid version for %q in backup", addon)
		}
		if addon == "XF" {
			core = version
			continue
		}
		if id, ok := ids[addon]; ok {
			products = append(products, id)
			overrides[id] = version
		}
	}
	// Cloud may patch a release without publishing it. The last digit of a
	// version ID is the patch, and rebuildPHP aligns the copy with its files.
	// An older backup still needs its upgrade steps, so it can't be aligned.
	if core < current || core/10 != current/10 {
		return nil, nil, fmt.Errorf("backup version %d does not match Cloud release %d, use a matching backup", core, current)
	}
	return products, overrides, nil
}
