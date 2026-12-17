package selfupdate

import (
	"context"
	"fmt"

	"github.com/xenforo-ltd/cli/internal/clierror"
	"github.com/xenforo-ltd/cli/internal/ui"
)

// Run checks for a CLI update and installs it unless checkOnly is set.
func Run(ctx context.Context, checkOnly bool) error {
	u := newUpdater()

	spinner := ui.NewSpinner("Checking for updates...")
	spinner.Start()

	info, err := u.checkForUpdate(ctx)
	if err != nil {
		spinner.StopWithMessage("error", "Failed to check for updates")
		return fmt.Errorf("failed to check for updates: %w", err)
	}

	spinner.StopWithMessage("info", "Current version "+ui.Version.Render(info.currentVersion)+", latest "+ui.Version.Render(info.latestVersion))

	if !info.hasUpdate {
		ui.PrintSuccess("Already on the latest version")
		return nil
	}

	ui.PrintInfo("Update available: " + ui.Version.Render(info.latestVersion))

	if info.releaseURL != "" {
		ui.PrintKeyValuePadded([]ui.KVPair{ui.KV("Release notes", ui.URL.Render(info.releaseURL))})
	}

	manager, managed := installedPackageManager()

	if checkOnly {
		installCmd := "xf self-update"
		if managed {
			installCmd = manager.upgradeCmd
		}

		ui.PrintHint("Run " + ui.Command.Render(installCmd) + " to install")
		return nil
	}

	if managed {
		return clierror.WithHint(
			fmt.Errorf("xf was installed with %s, which must install its updates", manager.name),
			"Run "+ui.Command.Render(manager.upgradeCmd)+" to update",
		)
	}

	ui.PrintSubstep("Downloading " + info.assetName)

	var (
		progressBar *ui.ProgressBar
		dlSpinner   *ui.Spinner
	)

	stopSpinner := func() {
		if dlSpinner != nil {
			dlSpinner.Stop()
			dlSpinner = nil
		}
	}

	err = u.update(ctx, info, func(downloaded, total int64) {
		if total > 0 {
			stopSpinner()

			if progressBar == nil {
				progressBar = ui.NewProgressBar(total, info.assetName)
			}

			progressBar.Update(downloaded)
		} else if dlSpinner == nil {
			dlSpinner = ui.NewSpinner("Downloading " + info.assetName)
			dlSpinner.Start()
		}
	})

	if err != nil {
		if progressBar != nil {
			progressBar.Abandon()
		}

		stopSpinner()

		return fmt.Errorf("failed to install self-update: %w", err)
	}

	if progressBar != nil {
		progressBar.Finish()
	}

	stopSpinner()

	ui.Println()
	ui.SuccessBox("Updated to "+ui.Version.Render(info.latestVersion), []ui.KVPair{
		ui.KV("Previous version", info.currentVersion),
		ui.KV("Current version", info.latestVersion),
	})

	return nil
}

// installedPackageManager reports the package manager that owns the running
// binary. A path that cannot be resolved is treated as unmanaged, leaving the
// update itself to report the failure.
func installedPackageManager() (packageManager, bool) {
	execPath, err := installedExecutable()
	if err != nil {
		return packageManager{}, false
	}

	return detectPackageManager(execPath)
}
