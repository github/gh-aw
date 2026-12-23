//go:build !js && !wasm

package ghcli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"

	"github.com/github/gh-aw/pkg/console"
	"github.com/github/gh-aw/pkg/ctxutil"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/tty"
)

var githubCLILog = logger.New("workflow:github_cli")
var defaultGHHost struct {
	mu   sync.RWMutex
	host string
}

// SetDefaultGHHost sets the default host used by gh CLI helper commands when GH_HOST
// is not set in the process environment.
func SetDefaultGHHost(host string) {
	defaultGHHost.mu.Lock()
	defer defaultGHHost.mu.Unlock()
	defaultGHHost.host = host
}

// DefaultHost returns the CLI default without applying GH_HOST.
func DefaultHost() string {
	defaultGHHost.mu.RLock()
	defer defaultGHHost.mu.RUnlock()
	return defaultGHHost.host
}

// GitHubCLIHost returns the host used by gh helpers, including repository detection.
// An empty result lets go-gh resolve the host from the user's gh configuration.
func GitHubCLIHost() string {
	return RequestHost(context.Background())
}

// setupGHCommand creates an exec.Cmd for gh CLI with proper token configuration.
// This is the core implementation shared by ExecGH and ExecGHContext.
// When ctx is nil, it falls back to context.Background().
func setupGHCommand(ctx context.Context, args ...string) *exec.Cmd {
	// Check if GH_TOKEN or GITHUB_TOKEN is available
	ghToken := lookupProcessEnv("GH_TOKEN")
	githubToken := lookupProcessEnv("GITHUB_TOKEN")
	ghHost := lookupProcessEnv("GH_HOST")

	ctx = ctxutil.OrBackground(ctx)
	cmd := exec.CommandContext(ctx, "gh", args...)

	if ghToken != "" || githubToken != "" {
		githubCLILog.Printf("Token detected, using gh CLI for command: gh %v", args)
	} else {
		githubCLILog.Printf("No token available, using default gh CLI for command: gh %v", args)
	}

	// Set up environment to ensure token is available
	// Only add GH_TOKEN if it's not set but GITHUB_TOKEN is available
	if ghToken == "" && githubToken != "" {
		githubCLILog.Printf("GH_TOKEN not set, using GITHUB_TOKEN for gh CLI")
		cmd.Env = append(filteredGHCLIEnv(ghToken, githubToken, ghHost), "GH_TOKEN="+githubToken)
	}
	if ghHost == "" {
		defaultHost, bound := requestDefaultGHHost(ctx)
		if defaultHost == "github.com" && bound {
			ForceGitHubComGHEnvContext(ctx, cmd)
		} else if defaultHost != "" && defaultHost != "github.com" {
			if cmd.Env == nil {
				cmd.Env = filteredGHCLIEnv(ghToken, githubToken, ghHost)
			}
			SetGHHostEnv(cmd, defaultHost)
		}
	}

	return cmd
}

func filteredGHCLIEnv(ghToken, githubToken, ghHost string) []string {
	env := make([]string, 0, len(os.Environ())+3)
	for _, entry := range os.Environ() {
		if strings.HasPrefix(entry, "GH_TOKEN=") || strings.HasPrefix(entry, "GITHUB_TOKEN=") || strings.HasPrefix(entry, "GH_HOST=") {
			continue
		}
		env = append(env, entry)
	}
	if ghToken != "" {
		env = append(env, "GH_TOKEN="+ghToken)
	}
	if githubToken != "" {
		env = append(env, "GITHUB_TOKEN="+githubToken)
	}
	if ghHost != "" {
		env = append(env, "GH_HOST="+ghHost)
	}
	return env
}

// ExecGH wraps gh CLI calls and ensures proper token configuration.
// It uses go-gh/v2 to execute gh commands when GH_TOKEN or GITHUB_TOKEN is available,
// otherwise falls back to direct exec.Command for backward compatibility.
//
// Usage:
//
//	cmd := ExecGH("api", "/user")
//	output, err := cmd.Output()
func ExecGH(args ...string) *exec.Cmd {
	return setupGHCommand(context.Background(), args...)
}

// ExecGHContext wraps gh CLI calls with context support and ensures proper token configuration.
// Similar to ExecGH but accepts a context for cancellation and timeout support.
//
// Usage:
//
//	cmd := ExecGHContext(ctx, "api", "/user")
//	output, err := cmd.Output()
func ExecGHContext(ctx context.Context, args ...string) *exec.Cmd {
	return setupGHCommand(ctx, args...)
}

// EnrichGHError enriches an error returned from a gh CLI command with the
// stderr output captured in *exec.ExitError. When cmd.Output() (stdout-only
// capture) fails, Go populates ExitError.Stderr with the command's stderr,
// which typically contains the human-readable error message from gh.
// This function appends that message to the error so callers see useful
// diagnostics instead of a bare "exit status 1".
func EnrichGHError(err error) error {
	if err == nil {
		return nil
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) && len(exitErr.Stderr) > 0 {
		stderr := strings.TrimSpace(string(exitErr.Stderr))
		if stderr != "" {
			return fmt.Errorf("%w: %s", err, stderr)
		}
	}
	return err
}

type ghRunOptions struct {
	stdin     io.Reader
	combined  bool
	noSpinner bool
}

// RunGHContextNoSpinner preserves timing and stderr details on shared terminals.
func RunGHContextNoSpinner(ctx context.Context, message string, args ...string) ([]byte, error) {
	return runGHCommand(ctx, message, ghRunOptions{noSpinner: true}, args...)
}

// runGHCommand reports the same operation and error with or without a spinner.
func runGHCommand(ctx context.Context, spinnerMessage string, opts ghRunOptions, args ...string) (result []byte, resultErr error) {
	var operation strings.Builder
	operation.WriteString("GitHub CLI: ")
	operation.WriteString(spinnerMessage)
	for _, arg := range args {
		if strings.HasPrefix(arg, "/repos/") || strings.HasPrefix(arg, "repos/") {
			endpoint, _, _ := strings.Cut(arg, "?")
			operation.WriteByte(' ')
			operation.WriteString(endpoint)
			break
		}
	}
	finish := ctxutil.StartOperation(ctx, operation.String())
	defer func() { finish(resultErr) }()
	cmd := ExecGHContext(ctx, args...)
	cmd.Stdin = opts.stdin

	if !opts.noSpinner && tty.IsStderrTerminal() {
		spinner := console.NewSpinner(spinnerMessage)
		spinner.Start()
		defer spinner.Stop()
	}

	if opts.combined {
		return cmd.CombinedOutput()
	}
	output, err := cmd.Output()
	return output, EnrichGHError(err)
}

// RunGHInputContext executes a gh CLI command with context, a spinner, and an io.Reader piped
// to the command's stdin. Use this when passing request bodies via stdin (e.g., gh api --input -).
// The spinner is shown in interactive terminals to provide feedback during network operations.
//
// Usage:
//
//	output, err := RunGHInputContext(ctx, "Creating project...", bytes.NewReader(jsonBody), "api", "graphql", "--input", "-")
func RunGHInputContext(ctx context.Context, spinnerMessage string, input io.Reader, args ...string) ([]byte, error) {
	return runGHCommand(ctx, spinnerMessage, ghRunOptions{stdin: input}, args...)
}

// RunGH executes a gh CLI command with a spinner and returns the stdout output.
// The spinner is shown in interactive terminals to provide feedback during network operations.
// The spinnerMessage parameter describes what operation is being performed.
//
// Usage:
//
//	output, err := RunGH("Fetching user info...", "api", "/user")
func RunGH(spinnerMessage string, args ...string) ([]byte, error) {
	return RunGHContext(context.Background(), spinnerMessage, args...)
}

// RunGHContext executes a gh CLI command with context support (for cancellation/timeout), a
// spinner, and returns the stdout output. The spinner is shown in interactive terminals to
// provide feedback during network operations.
//
// Usage:
//
//	output, err := RunGHContext(ctx, "Fetching user info...", "api", "/user")
func RunGHContext(ctx context.Context, spinnerMessage string, args ...string) ([]byte, error) {
	return runGHCommand(ctx, spinnerMessage, ghRunOptions{}, args...)
}

// RunGHCombined executes a gh CLI command with a spinner and returns combined stdout+stderr output.
// The spinner is shown in interactive terminals to provide feedback during network operations.
// Use this when you need to capture error messages from stderr.
//
// Usage:
//
//	output, err := RunGHCombined("Creating repository...", "repo", "create", "myrepo")
func RunGHCombined(spinnerMessage string, args ...string) ([]byte, error) {
	return RunGHCombinedContext(context.Background(), spinnerMessage, args...)
}

// RunGHCombinedContext executes a gh CLI command with context support (for cancellation/timeout),
// a spinner, and returns combined stdout+stderr output. The spinner is shown in interactive
// terminals to provide feedback during network operations.
//
// Usage:
//
//	output, err := RunGHCombinedContext(ctx, "Fetching releases...", "api", "/repos/owner/repo/releases")
func RunGHCombinedContext(ctx context.Context, spinnerMessage string, args ...string) ([]byte, error) {
	return runGHCommand(ctx, spinnerMessage, ghRunOptions{combined: true}, args...)
}

// RunGHContextWithHost executes a gh CLI command with context support, a spinner,
// and an explicit GitHub host.
func RunGHContextWithHost(ctx context.Context, spinnerMessage string, host string, args ...string) ([]byte, error) {
	cmd := ExecGHContext(ctx, args...)
	ForceGHHostEnv(cmd, host)

	if tty.IsStderrTerminal() {
		spinner := console.NewSpinner(spinnerMessage)
		spinner.Start()
		defer spinner.Stop()
		output, err := cmd.Output()
		return output, EnrichGHError(err)
	}

	output, err := cmd.Output()
	return output, EnrichGHError(err)
}

// SetGHHostEnv sets the GH_HOST environment variable on the command for non-github.com hosts.
// This is needed for GitHub Enterprise Server (GHES) and Proxima (data residency) instances
// because commands like `gh repo view`, `gh pr create`, and `gh run view` do not accept a
// --hostname flag (unlike `gh api` which does).
func SetGHHostEnv(cmd *exec.Cmd, host string) {
	if host == "" || host == "github.com" {
		return
	}
	if cmd.Env == nil {
		cmd.Env = append(os.Environ(), "GH_HOST="+host)
	} else {
		cmd.Env = append(cmd.Env, "GH_HOST="+host)
	}
}

// ForceGHHostEnv forces GH_HOST=<host> on the command's environment, overriding
// any GH_HOST already present in the process environment or cmd.Env.
// Unlike SetGHHostEnv, this always sets GH_HOST — including for "github.com" —
// so that a GHE host in the process environment cannot be inherited by the subprocess.
func ForceGHHostEnv(cmd *exec.Cmd, host string) {
	if host == "" {
		return
	}
	base := cmd.Env
	if base == nil {
		base = os.Environ()
	}
	filtered := make([]string, 0, len(base)+1)
	for _, e := range base {
		if !strings.HasPrefix(e, "GH_HOST=") {
			filtered = append(filtered, e)
		}
	}
	cmd.Env = append(filtered, "GH_HOST="+host)
}

// ForceGitHubComGHEnv targets github.com and selects github.com credentials for
// gh subprocesses that must reach public GitHub (action pin resolution and
// advisory lookups). GH_AW_GITHUB_COM_TOKEN takes precedence on every host.
// Otherwise, when the configured host (or, absent host configuration, the git
// origin remote host) is a GHE.com or GHES deployment, GH_TOKEN and
// GITHUB_TOKEN are treated as enterprise credentials and are not sent to
// github.com; gh then falls back to its stored github.com login, if any, or
// makes anonymous requests.
func ForceGitHubComGHEnv(cmd *exec.Cmd) {
	ForceGitHubComGHEnvContext(context.Background(), cmd)
}

// ForceGitHubComGHEnvContext applies the same github.com targeting and credential
// rules as ForceGitHubComGHEnv using the request's host. Callers relying on the
// git origin to identify enterprise credentials must register a detector with
// SetOriginRemoteHostDetector before running lookups.
func ForceGitHubComGHEnvContext(ctx context.Context, cmd *exec.Cmd) {
	ForceGHHostEnv(cmd, "github.com")
	token := lookupProcessEnv(GitHubComTokenEnvVar)
	enterpriseHost := configuredEnterpriseGitHubHost(ctx)
	if token == "" && enterpriseHost == "" {
		return
	}
	env := make([]string, 0, len(cmd.Env)+1)
	for _, entry := range cmd.Env {
		if strings.HasPrefix(entry, "GH_TOKEN=") || strings.HasPrefix(entry, "GITHUB_TOKEN=") {
			continue
		}
		env = append(env, entry)
	}
	if token != "" {
		githubCLILog.Printf("Using %s for github.com request", GitHubComTokenEnvVar)
		env = append(env, "GH_TOKEN="+token)
	} else {
		githubCLILog.Printf("Configured host %s is not github.com; not sending enterprise GH_TOKEN/GITHUB_TOKEN to github.com", enterpriseHost)
	}
	cmd.Env = env
}

// configuredEnterpriseGitHubHost returns the configured GHE.com or GHES host,
// or "" when gh-aw targets github.com. When no host is configured, it falls
// back to the cached origin-remote host so enterprise credentials are not sent
// to github.com from repositories whose host is known only from git.
func configuredEnterpriseGitHubHost(ctx context.Context) string {
	hosts := []string{RequestHost(ctx), parser.GetGitHubHost()}
	if !parser.IsAnyGitHubHostEnvVarSet() {
		hosts = append(hosts, originRemoteGitHubHost())
	}
	for _, host := range hosts {
		host = strings.ToLower(strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(host, "https://"), "http://"), "/"))
		if host != "" && host != "github.com" {
			return host
		}
	}
	return ""
}

var originRemoteHost struct {
	mu       sync.Mutex
	detect   func() string
	host     string
	resolved bool
}

// SetOriginRemoteHostDetector registers the function that reports the git
// origin remote host. Its result is computed at most once, on first use.
func SetOriginRemoteHostDetector(detect func() string) {
	originRemoteHost.mu.Lock()
	defer originRemoteHost.mu.Unlock()
	originRemoteHost.detect = detect
	originRemoteHost.host = ""
	originRemoteHost.resolved = false
}

func originRemoteGitHubHost() string {
	originRemoteHost.mu.Lock()
	defer originRemoteHost.mu.Unlock()
	if !originRemoteHost.resolved && originRemoteHost.detect != nil {
		originRemoteHost.host = originRemoteHost.detect()
		originRemoteHost.resolved = true
		githubCLILog.Printf("Detected GitHub host from origin remote: %q", originRemoteHost.host)
	}
	return originRemoteHost.host
}
