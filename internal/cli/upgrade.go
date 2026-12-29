package cli

import (
	"github.com/spf13/cobra"
	"github.com/xenforo-ltd/cli/internal/commands/upgrade"
	"github.com/xenforo-ltd/cli/internal/completion"
)

var (
	// flagUpgradeLicense selects the license for the upgrade.
	flagUpgradeLicense string
	// flagUpgradeVersion selects the target version.
	flagUpgradeVersion int
	// flagUpgradeSkipCmd skips the XenForo upgrade command.
	flagUpgradeSkipCmd bool
)

// newUpgradeCommand builds the upgrade command.
func newUpgradeCommand() *cobra.Command {
	upgradeCmd := &cobra.Command{
		Use:   "upgrade [path]",
		Short: "Upgrade an existing XenForo installation",
		Long: `Upgrade an existing XenForo installation to a newer version.

This command:
  1. Detects the current XenForo version
  2. Shows available upgrade versions
  3. Downloads the new version
  4. Overlays new files (preserving config and data)
  5. Runs 'xf xf:upgrade' to complete the upgrade
  6. Runs 'xf xf-addon:upgrade' for each official add-on it updated

The target directory must contain an existing XenForo installation.
For installations created with 'xf init', the license key or Cloud subscription
is detected automatically. Cloud upgrades include eligible pre-releases.
For other installations, specify a license with --license.`,
		Example: `  # Interactive upgrade (prompts for version)
  xf upgrade ./my-project

  # Upgrade to a specific version
  xf upgrade ./my-project --version 2030971

  # Non-interactive upgrade
  xf upgrade ./my-project --version 2030971 --non-interactive`,
		Args: cobra.MaximumNArgs(1), GroupID: "env", RunE: runUpgrade,
	}

	upgradeCmd.Flags().StringVar(&flagUpgradeLicense, "license", "", "license key (auto-detected if not specified)")
	upgradeCmd.Flags().IntVar(&flagUpgradeVersion, "version", 0, "target version ID")
	upgradeCmd.Flags().BoolVar(&flagUpgradeSkipCmd, "skip-upgrade", false, "skip running xf:upgrade and add-on upgrade commands")
	completion.Register(upgradeCmd, "license", completion.LicenseKeys)

	return upgradeCmd
}

// runUpgrade upgrades the selected installation, defaulting to the current directory.
func runUpgrade(cmd *cobra.Command, args []string) error {
	targetPath := "."
	if len(args) > 0 {
		targetPath = args[0]
	}

	return upgrade.Run(cmd.Context(), &upgrade.UpgradeOptions{
		TargetPath: targetPath, LicenseKey: flagUpgradeLicense,
		TargetVersionID: flagUpgradeVersion, SkipUpgrade: flagUpgradeSkipCmd,
	})
}
