package cli

import (
	"github.com/spf13/cobra"
	"github.com/xenforo-ltd/cli/internal/commands/cloud"
)

func newCloudCommand() *cobra.Command {
	cmd := &cobra.Command{Use: "cloud", Short: "Manage XenForo Cloud development copies", GroupID: "start", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error { return cmd.Help() }}
	cmd.AddCommand(&cobra.Command{Use: "list", Short: "List your Cloud sites and local development access", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error { return cloud.List(cmd.Context()) }})
	return cmd
}
