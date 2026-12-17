package cli

import (
	"github.com/spf13/cobra"

	"github.com/xenforo-ltd/cli/internal/commands/doctor"
)

// newDoctorCommand builds the doctor command.
func newDoctorCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "doctor",
		Short: "Check system health and dependencies",
		Long: `Run diagnostic checks to verify that your system is properly configured
for XenForo CLI.

This command checks:
  - Credential storage availability
  - Authentication status
  - Git installation (used by worktrees)
  - Docker installation and daemon status
  - Cache directory permissions
  - Disk space availability
  - Network connectivity`,
		Example: `  # Run all health checks
  xf doctor`,
		Args:    cobra.NoArgs,
		GroupID: "maint",
		RunE:    runDoctor,
	}
}

// runDoctor checks system health and dependencies.
func runDoctor(cmd *cobra.Command, args []string) error {
	return doctor.Run(cmd.Context())
}
