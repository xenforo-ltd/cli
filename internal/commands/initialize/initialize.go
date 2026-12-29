package initialize

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"charm.land/huh/v2"

	"github.com/xenforo-ltd/cli/internal/clierror"
	"github.com/xenforo-ltd/cli/internal/config"
	"github.com/xenforo-ltd/cli/internal/customerapi"
	"github.com/xenforo-ltd/cli/internal/downloads"
	"github.com/xenforo-ltd/cli/internal/environment"
	"github.com/xenforo-ltd/cli/internal/setup"
	"github.com/xenforo-ltd/cli/internal/ui"
)

// InitOptions controls fresh or existing installation setup, including product
// selection, credentials, container startup, skipped steps and environment values.
// Internal fields cache resolved versions, overrides and titles during setup.
type InitOptions struct {
	TargetPath       string
	LicenseKey       string
	CloudID          int
	Restore          bool
	Products         []string
	VersionID        int
	versionString    string
	AdminUser        string
	AdminPassword    string
	AdminEmail       string
	SiteTitle        string
	InstanceName     string
	SkipUp           bool
	SkipInstall      bool
	SkipComposer     bool
	SkipBuildJS      bool
	ExistingOnly     bool
	Contexts         []string
	StartContainers  bool
	EnvFile          string
	EnvFlags         []string
	envResolved      map[string]string
	productOverrides map[string]int
	coreVersions     []customerapi.Version
	productTitleMap  map[string]string
}

// Run initializes a fresh installation or configures an existing one, with a
// longer timeout for a queued Cloud export. It updates opts in place.
func Run(ctx context.Context, opts *InitOptions) error {
	timeout := 30 * time.Minute
	if opts.Restore {
		timeout = 24 * time.Hour
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	absPath, err := filepath.Abs(opts.TargetPath)
	if err != nil {
		return fmt.Errorf("invalid target path: %w", err)
	}

	opts.TargetPath = absPath
	opts.productOverrides = map[string]int{}
	opts.productTitleMap = map[string]string{}

	fileEnv := map[string]string{}
	if opts.EnvFile != "" {
		fileEnv, err = parseEnvFile(opts.EnvFile)
		if err != nil {
			return fmt.Errorf("failed to parse --env-file: %w", err)
		}
	}

	flagEnv, err := parseEnvFlags(opts.EnvFlags)
	if err != nil {
		return fmt.Errorf("failed to parse --env: %w", err)
	}

	opts.envResolved = mergeEnvMaps(map[string]string{}, fileEnv, flagEnv)

	hasXenForo, err := detectXenForo(absPath)
	if err != nil {
		return err
	}

	if opts.CloudID < 0 || (opts.CloudID > 0 && (opts.ExistingOnly || opts.LicenseKey != "")) {
		return clierror.Usage(fmt.Errorf("--cloud requires a positive subscription ID and a fresh installation: %w", clierror.ErrInvalidInput))
	}
	if opts.Restore {
		if opts.CloudID > 0 {
			opts.LicenseKey = customerapi.CloudSource(opts.CloudID)
		}
		return restoreCloud(ctx, opts)
	}
	if opts.CloudID > 0 {
		if hasXenForo {
			if err := setup.RefuseCloudCopy(opts.TargetPath); err != nil {
				return err
			}
			return fmt.Errorf("%s already contains XenForo, choose a new directory or run xf init without --cloud to set up its Docker environment", opts.TargetPath)
		}
		opts.LicenseKey = customerapi.CloudSource(opts.CloudID)
	}
	if hasXenForo || opts.ExistingOnly {
		shared := &setup.Options{
			TargetPath: opts.TargetPath, InstanceName: opts.InstanceName, SiteTitle: opts.SiteTitle,
			AdminUser: opts.AdminUser, AdminPassword: opts.AdminPassword, AdminEmail: opts.AdminEmail,
			Contexts: opts.Contexts, EnvResolved: opts.envResolved, StartContainers: opts.StartContainers,
			SkipComposer: opts.SkipComposer, SkipBuildJS: opts.SkipBuildJS, SkipInstall: opts.SkipInstall,
		}

		err := setup.Existing(ctx, shared)
		opts.InstanceName, opts.SiteTitle = shared.InstanceName, shared.SiteTitle
		return err
	}

	if err := setup.CheckPrerequisites(ctx); err != nil {
		return err
	}

	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("failed to load configuration: %w", err)
	}

	if cfg.NoInteraction {
		err = validateNonInteractiveFlags(opts)
	} else {
		err = runInteractiveSetup(ctx, opts)
	}

	if err != nil {
		return err
	}

	return executeInit(ctx, opts)
}

// detectXenForo reports whether path contains the XenForo entry point.
func detectXenForo(path string) (bool, error) {
	xfPath := filepath.Join(path, "src", "XF.php")

	_, err := os.Stat(xfPath)
	if err == nil {
		return true, nil
	}

	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}

	return false, fmt.Errorf("failed to check XenForo path: %w", err)
}

// validateNonInteractiveFlags requires fresh-install credentials and selection,
// and ensures the selected products include core first.
func validateNonInteractiveFlags(opts *InitOptions) error {
	var missing []string

	if opts.LicenseKey == "" {
		missing = append(missing, "--license")
	}

	if opts.VersionID == 0 {
		missing = append(missing, "--version")
	}

	if opts.AdminUser == "" {
		missing = append(missing, "--admin-user")
	}

	if opts.AdminPassword == "" {
		missing = append(missing, "--admin-password")
	}

	if opts.AdminEmail == "" {
		missing = append(missing, "--admin-email")
	}

	if len(missing) > 0 {
		return clierror.Usage(fmt.Errorf("missing required flags in non-interactive mode: %s: %w", strings.Join(missing, ", "), clierror.ErrInvalidInput))
	}

	if len(opts.Products) == 0 {
		opts.Products = []string{"xenforo"}
	} else {
		opts.Products = ensureCoreFirstUnique(opts.Products)
	}

	return nil
}

// sourceClient lists what the customer can install.
type sourceClient interface {
	GetLicenses(ctx context.Context) ([]customerapi.License, error)
	AvailableCloudSubscriptions(ctx context.Context) ([]customerapi.CloudSubscription, error)
}

// installationSources lists downloadable licenses and Cloud subscriptions. A
// Cloud failure only matters if there is no license to choose instead.
func installationSources(ctx context.Context, client sourceClient) ([]huh.Option[string], error) {
	licenses, err := client.GetLicenses(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch licenses: %w", err)
	}

	sources := downloadableLicenseOptions(licenses)
	cloudUnavailable := false

	subs, err := client.AvailableCloudSubscriptions(ctx)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return nil, ctxErr
	}

	if err != nil {
		err = fmt.Errorf("failed to fetch Cloud subscriptions: %w", err)
		if len(sources) == 0 {
			return nil, err
		}

		ui.PrintWarning("Your Cloud subscriptions aren't listed: " + err.Error())
	}

	for _, sub := range subs {
		if sub.CanDownload {
			sources = append(sources, huh.NewOption("Cloud · "+sub.Name, customerapi.CloudSource(sub.ID)))
		} else {
			cloudUnavailable = true
		}
	}

	if len(sources) == 0 && cloudUnavailable {
		return nil, clierror.MarkAs(clierror.ErrForbidden, "none of your licenses or Cloud subscriptions can be installed yet, run xf cloud list to see why")
	}

	if len(sources) == 0 && len(licenses) == 0 {
		return nil, clierror.MarkAs(clierror.ErrNotFound, "no licenses found for your account")
	}

	if len(sources) == 0 {
		return nil, clierror.MarkAs(clierror.ErrForbidden, "no licenses with download access found")
	}

	return sources, nil
}

// selectSource prompts for a license or Cloud subscription with download
// access, starting from the current selection.
func selectSource(ctx context.Context, client *customerapi.Client, opts *InitOptions) error {
	sources, err := installationSources(ctx, client)
	if err != nil {
		return err
	}

	source := opts.LicenseKey
	if err := huh.NewSelect[string]().
		Title("Select an installation source").
		Options(sources...).
		Value(&source).
		Run(); err != nil {
		return clierror.Prompt(err, "installation source selection")
	}

	opts.setSource(source)

	return nil
}

// setSource installs from a license or Cloud subscription. Versions, titles and
// version overrides belong to one source, so a different one discards them.
func (opts *InitOptions) setSource(source string) {
	if source == opts.LicenseKey {
		return
	}

	opts.LicenseKey = source
	opts.CloudID = customerapi.CloudID(source)
	opts.coreVersions = nil
	opts.productTitleMap = nil
	opts.productOverrides = map[string]int{}
}

// promptAdminCredentials collects administrator credentials with sensible defaults.
func promptAdminCredentials(opts *InitOptions) error {
	if opts.AdminUser == "" {
		opts.AdminUser = "admin"
	}

	if opts.AdminEmail == "" {
		opts.AdminEmail = "admin@example.com"
	}

	if opts.SiteTitle == "" {
		opts.SiteTitle = "XenForo"
	}

	form := huh.NewForm(
		huh.NewGroup(
			huh.NewInput().
				Title("Admin username").
				Value(&opts.AdminUser).
				Validate(validateAdminUsername),
			huh.NewInput().
				Title("Admin password").
				Value(&opts.AdminPassword).
				EchoMode(huh.EchoModePassword).
				Validate(validatePassword),
			huh.NewInput().
				Title("Admin email").
				Value(&opts.AdminEmail).
				Validate(validateEmail),
		),
	)

	if err := form.Run(); err != nil {
		return clierror.Prompt(err, "credential input")
	}

	return nil
}

// runInteractiveSetup collects and reviews the selections for a fresh installation.
func runInteractiveSetup(ctx context.Context, opts *InitOptions) error {
	client, err := customerapi.NewClient()
	if err != nil {
		return fmt.Errorf("failed to create customer API client: %w", err)
	}

	if title := inferSiteTitleFromEnv(opts); title != "" {
		opts.SiteTitle = title
	}

	if opts.LicenseKey == "" {
		if err := selectSource(ctx, client, opts); err != nil {
			return err
		}
	}

	if len(opts.Products) == 0 {
		downloadables, err := client.GetLicenseDownloadables(ctx, opts.LicenseKey)
		if err != nil {
			return fmt.Errorf("failed to fetch available downloads for %s: %w", customerapi.SourceName(opts.LicenseKey), err)
		}

		products, err := promptProducts(downloadables, nil)
		if err != nil {
			return err
		}

		opts.Products = products
	}

	if len(opts.Products) > 0 {
		opts.Products = ensureCoreFirstUnique(opts.Products)
	}

	versions, err := client.GetLicenseVersions(ctx, opts.LicenseKey, "xenforo")
	if err != nil {
		return fmt.Errorf("failed to fetch XenForo versions for %s: %w", customerapi.SourceName(opts.LicenseKey), err)
	}

	if len(versions.Versions) == 0 {
		return clierror.MarkAs(clierror.ErrNotFound, "no versions available")
	}

	downloads.SortVersions(versions.Versions)
	opts.coreVersions = versions.Versions

	if opts.VersionID == 0 {
		if err := chooseCoreVersionInteractively(opts); err != nil {
			return err
		}
	}

	if opts.versionString == "" {
		for _, v := range opts.coreVersions {
			if v.VersionID == opts.VersionID {
				opts.versionString = v.VersionStr
				break
			}
		}
	}

	if opts.VersionID == 0 {
		return clierror.MarkAs(clierror.ErrInvalidInput, "core version is required")
	}

	if opts.AdminUser == "" || opts.AdminPassword == "" || opts.AdminEmail == "" {
		if err := promptAdminCredentials(opts); err != nil {
			return err
		}
	}

	if opts.InstanceName == "" {
		opts.InstanceName = environment.GenerateInstanceName(filepath.Base(opts.TargetPath))
	}

	return runInteractiveReview(ctx, client, opts)
}
