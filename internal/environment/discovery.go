package environment

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// IsOrbStack reports whether the Docker engine is OrbStack, which exposes
// container services to the host at <service>.<project>.orb.local without
// publishing ports.
func IsOrbStack(ctx context.Context) (bool, error) {
	info, err := exec.CommandContext(ctx, "docker", "info", "--format", "{{.OperatingSystem}}").Output()
	if err != nil {
		return false, contextError(ctx, fmt.Errorf("docker info failed: %w", err))
	}

	return strings.TrimSpace(string(info)) == "OrbStack", nil
}

// FallbackBoardURL returns the instance's conventional HTTPS development URL.
func FallbackBoardURL(instanceName string) string {
	return fmt.Sprintf("https://%s.xf.local", instanceName)
}

// GetURL returns the URL for accessing the XenForo site.
// It detects OrbStack vs standard Docker.
func (r *Runner) GetURL(ctx context.Context) (string, error) {
	return r.serviceURL(ctx, FallbackBoardURL(r.instance), "caddy", "80")
}

// GetMailURL returns the URL of the Mailpit inbox.
func (r *Runner) GetMailURL(ctx context.Context) (string, error) {
	return r.serviceURL(ctx, FallbackBoardURL("mail."+r.instance), "mailpit", "8025")
}

func (r *Runner) serviceURL(ctx context.Context, orbStackURL, service, internalPort string) (string, error) {
	isOrbStack, err := IsOrbStack(ctx)
	if err != nil {
		return "", err
	}

	if isOrbStack {
		return orbStackURL, nil
	}

	port, err := r.getServicePort(ctx, service, internalPort)
	if err != nil {
		return "", err
	}

	return "http://localhost:" + port, nil
}

// composeProjectLabel is the label Docker Compose stamps on every container and
// volume it creates for a project.
const composeProjectLabel = "com.docker.compose.project"

// ProjectExists reports whether a Compose project already owns containers or
// volumes under the given instance name.
//
// Compose derives container and volume names from the project name, so a second
// environment reusing one would adopt the first's resources. Volumes are checked
// as well as containers because `docker compose down` leaves volumes behind: an
// environment can be stopped with no containers at all and still collide.
//
// A failed Docker command is returned as an error rather than reported as an
// absent project. Treating an unreachable Docker as "free" would let creation
// proceed onto a name that may already be in use.
func ProjectExists(ctx context.Context, instance string) (bool, error) {
	probes := [][]string{
		{"ps", "--all", "--filter", "label=" + composeProjectLabel + "=" + instance, "--format", "{{.ID}}"},
		{"volume", "ls", "--filter", "label=" + composeProjectLabel + "=" + instance, "--format", "{{.Name}}"},
	}

	for _, args := range probes {
		cmd := exec.CommandContext(ctx, "docker", args...)

		out, err := cmd.Output()
		if err != nil {
			return false, contextError(ctx, fmt.Errorf("failed to inspect Docker Compose project %q: %w", instance, err))
		}

		if strings.TrimSpace(string(out)) != "" {
			return true, nil
		}
	}

	return false, nil
}

// ReserveProject claims an instance name while its project is being created, so
// that a concurrent command can't adopt or remove the same project. Docker
// refuses a second network with the same name, which makes the claim atomic.
// Check ProjectExists after reserving, and call release when finished.
func ReserveProject(ctx context.Context, instance string) (release func() error, err error) {
	name := "xf-restore-" + instance
	if out, err := exec.CommandContext(ctx, "docker", "network", "create", name).CombinedOutput(); err != nil {
		if strings.Contains(string(out), "already exists") {
			return nil, fmt.Errorf("another restore is using the instance name %q, choose another with --instance (if none is running, run docker network rm %s)", instance, name)
		}

		return nil, contextError(ctx, fmt.Errorf("failed to reserve instance name %q: %s: %w", instance, strings.TrimSpace(string(out)), err))
	}

	return func() error {
		// The command's own context may already have been cancelled.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()

		if out, err := exec.CommandContext(ctx, "docker", "network", "rm", name).CombinedOutput(); err != nil {
			return fmt.Errorf("failed to remove the Docker network %s: %s: %w", name, strings.TrimSpace(string(out)), err)
		}

		return nil
	}, nil
}

// CheckDockerRunning returns an error if docker info fails.
func CheckDockerRunning(ctx context.Context) error {
	cmd := exec.CommandContext(ctx, "docker", "info")
	if err := cmd.Run(); err != nil {
		return contextError(ctx, fmt.Errorf("docker not running: %w", err))
	}

	return nil
}

// CheckDockerComposeAvailable returns an error if docker compose version fails.
func CheckDockerComposeAvailable(ctx context.Context) error {
	cmd := exec.CommandContext(ctx, "docker", "compose", "version")
	if err := cmd.Run(); err != nil {
		return contextError(ctx, fmt.Errorf("docker compose not available: %w", err))
	}

	return nil
}
