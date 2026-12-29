package cli

import (
	"time"

	"github.com/spf13/cobra"

	authcommand "github.com/xenforo-ltd/cli/internal/commands/auth"
)

var (
	// flagAuthStatusJSON selects JSON authentication status output.
	flagAuthStatusJSON bool
	// flagAuthTimeout sets the login timeout in seconds.
	flagAuthTimeout             int
	flagCloud, flagCloudBackups bool
)

// newAuthCommand builds the auth command family. Its parent rejects unknown
// subcommands instead of silently showing help.
func newAuthCommand() *cobra.Command {
	authCmd := &cobra.Command{
		Use:   "auth",
		Short: "Manage authentication",
		Long: `Manage OAuth authentication with XenForo customer area.

Authentication is required to download XenForo packages and access your licenses.
Tokens use your configured keychain or file store. XF_TOKEN overrides stored credentials.`,
		Example: `  # Log in to your XenForo account
  xf auth login

  # Check current authentication status
  xf auth status

  # Log out and revoke tokens
  xf auth logout`,
		Args:    cobra.NoArgs,
		GroupID: "start",
		RunE: func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		},
	}

	authLoginCmd := &cobra.Command{
		Use:   "login",
		Short: "Authenticate with XenForo",
		Long: `Start the OAuth authentication flow to log in to your XenForo customer account.

This will open your browser to complete authentication. The CLI will automatically
receive the authorization when you complete the login. Keychain tokens are stored
securely. File-store tokens are plaintext, protected only by filesystem permissions.`,
		Example: `  # Standard login (opens browser)
  xf auth login

  # Include Cloud development access
  xf auth login --cloud

  # Include development and private backup access
  xf auth login --cloud-backups

  # Login with custom timeout
  xf auth login --timeout 600`,
		Args: cobra.NoArgs,
		RunE: runAuthLogin,
	}

	authStatusCmd := &cobra.Command{
		Use:   "status",
		Short: "Show authentication status",
		Long: `Display the current authentication status, including token validity.

This command shows whether you're authenticated, token expiration time,
and performs server-side validation to ensure the token is still active.`,
		Example: `  # Show authentication status
  xf auth status

  # Output as JSON (useful for scripts)
  xf auth status --json`,
		Args: cobra.NoArgs,
		RunE: runAuthStatus,
	}

	authLogoutCmd := &cobra.Command{
		Use:   "logout",
		Short: "Log out and revoke tokens",
		Long:  `Log out by revoking the access and refresh tokens and removing them from the configured credential store.`,
		Example: `  # Log out
  xf auth logout`,
		Args: cobra.NoArgs,
		RunE: runAuthLogout,
	}

	authRefreshCmd := &cobra.Command{
		Use:   "refresh",
		Short: "Refresh the access token",
		Long: `Manually refresh the access token using the stored refresh token.

Normally, tokens are refreshed automatically when needed. Use this command
to manually refresh before the token expires.`,
		Example: `  # Manually refresh token
  xf auth refresh`,
		Args: cobra.NoArgs,
		RunE: runAuthRefresh,
	}

	authCmd.AddCommand(authLoginCmd)
	authCmd.AddCommand(authStatusCmd)
	authCmd.AddCommand(authLogoutCmd)
	authCmd.AddCommand(authRefreshCmd)

	defaultTimeout := 5 * time.Minute

	authStatusCmd.Flags().BoolVar(&flagAuthStatusJSON, "json", false, "output as JSON")
	authLoginCmd.Flags().BoolVar(&flagCloud, "cloud", false, "request Cloud development downloads")
	authLoginCmd.Flags().BoolVar(&flagCloudBackups, "cloud-backups", false, "also request Cloud development and private backup access")
	authLoginCmd.Flags().IntVar(&flagAuthTimeout, "timeout", int(defaultTimeout/time.Second), "timeout in seconds for browser authentication")

	return authCmd
}

// runAuthLogin starts browser authentication with the configured timeout.
func runAuthLogin(cmd *cobra.Command, args []string) error {
	return authcommand.Login(cmd.Context(), authcommand.LoginOptions{Timeout: flagAuthTimeout, Cloud: flagCloud, CloudBackups: flagCloudBackups})
}

// runAuthStatus displays authentication status in the selected format.
func runAuthStatus(cmd *cobra.Command, args []string) error {
	return authcommand.Status(cmd.Context(), authcommand.StatusOptions{JSON: flagAuthStatusJSON})
}

// runAuthLogout revokes and removes stored credentials.
func runAuthLogout(cmd *cobra.Command, args []string) error { return authcommand.Logout(cmd.Context()) }

// runAuthRefresh refreshes the stored access token.
func runAuthRefresh(cmd *cobra.Command, args []string) error {
	return authcommand.Refresh(cmd.Context())
}
