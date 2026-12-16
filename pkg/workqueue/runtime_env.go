//go:build !js && !wasm

package workqueue

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Token purposes: the ledger and API token, the worker-launch token and the
// Issue-projector token. Each falls back to the queue token.
const (
	TokenQueue     = "queue"
	TokenDispatch  = "dispatch"
	TokenProjector = "projector"
)

// Runtime is the GitHub Actions job context of a runtime command: its
// environment, clock, output channels and GitHub clients.
type Runtime struct {
	// Env is the job environment.
	Env map[string]string
	// Out receives step-visible lines; Err receives annotations.
	Out, Err io.Writer
	// Now is the clock; commit times are Now().UnixMilli().
	Now func() time.Time
	// NewUUID returns a random UUID (intent identities).
	NewUUID func() string
	// NewGitHub returns an API client authenticated by token.
	NewGitHub func(token string) (GitHub, error)

	// Outputs and Summaries record what the command published.
	Outputs   map[string]string
	Summaries []string

	// branch overrides DefaultBranch; openStore overrides the Git ledger store (tests).
	branch    string
	openStore func(ctx context.Context, repository, branch, token string) (ledgerStore, error)
}

// NewRuntime returns the runtime of the current process.
func NewRuntime(out, errOut io.Writer) *Runtime {
	env := map[string]string{}
	for _, entry := range os.Environ() {
		if key, value, ok := strings.Cut(entry, "="); ok {
			env[key] = value
		}
	}
	runtime := &Runtime{Env: env, Out: out, Err: errOut, Now: time.Now, NewUUID: uuid.NewString, Outputs: map[string]string{}}
	runtime.NewGitHub = func(token string) (GitHub, error) {
		apiURL, err := runtime.APIURL()
		if err != nil {
			return nil, err
		}
		return NewHTTPGitHub(apiURL, token), nil
	}
	return runtime
}

// Getenv returns an environment variable, or "".
func (r *Runtime) Getenv(name string) string { return r.Env[name] }

// LookupEnv reports an environment variable and whether it is set.
func (r *Runtime) LookupEnv(name string) (string, bool) {
	value, ok := r.Env[name]
	return value, ok
}

// Repository returns GITHUB_REPOSITORY as owner and name.
func (r *Runtime) Repository() (string, string, error) {
	owner, name, ok := strings.Cut(r.Getenv("GITHUB_REPOSITORY"), "/")
	if !ok || owner == "" || name == "" || strings.Contains(name, "/") {
		return "", "", queueError("request_invalid", "actor requires the repository context")
	}
	return owner, name, nil
}

// FullRepository returns GITHUB_REPOSITORY.
func (r *Runtime) FullRepository() (string, error) {
	owner, name, err := r.Repository()
	if err != nil {
		return "", err
	}
	return owner + "/" + name, nil
}

// Host is the validated GitHub host of GITHUB_SERVER_URL.
func (r *Runtime) Host() (string, error) {
	return expectedGitHubHost(r.Getenv("GITHUB_SERVER_URL"))
}

// ServerURL is https://<host>.
func (r *Runtime) ServerURL() (string, error) {
	host, err := r.Host()
	if err != nil {
		return "", err
	}
	return "https://" + host, nil
}

// APIURL is GITHUB_API_URL, validated to belong to the GitHub host.
func (r *Runtime) APIURL() (string, error) {
	apiURL := r.Getenv("GITHUB_API_URL")
	if apiURL == "" {
		apiURL = "https://api.github.com"
	}
	trusted, err := trustedGitHubAPIURL(r.Getenv("GITHUB_SERVER_URL"), apiURL)
	if err != nil {
		return "", err
	}
	if !trusted {
		//nolint:staticcheck // ST1005: message is byte-identical to the former JavaScript error, pinned by goldens.
		return "", errors.New("Work queue requires GITHUB_API_URL on the GitHub host")
	}
	return strings.TrimSuffix(apiURL, "/"), nil
}

// Token returns the token of a purpose: its own variable, else the queue token
// (GH_AW_WORK_QUEUE_TOKEN, GH_TOKEN, GITHUB_TOKEN).
func (r *Runtime) Token(purpose string) string {
	switch purpose {
	case TokenDispatch:
		if token := r.Getenv("GH_AW_WORK_QUEUE_DISPATCH_TOKEN"); token != "" {
			return token
		}
	case TokenProjector:
		if token := r.Getenv("GH_AW_WORK_QUEUE_PROJECTOR_TOKEN"); token != "" {
			return token
		}
	}
	for _, name := range []string{"GH_AW_WORK_QUEUE_TOKEN", "GH_TOKEN", "GITHUB_TOKEN"} {
		if token := r.Getenv(name); token != "" {
			return token
		}
	}
	return ""
}

// GitHub returns the API client of a token purpose.
func (r *Runtime) GitHub(purpose string) (GitHub, error) {
	token := r.Token(purpose)
	if token == "" {
		return nil, queueError("repository_unavailable", "queue Git transport requires a repository token")
	}
	return r.NewGitHub(token)
}

// Branch returns the queue branch of this repository bound to the queue token.
func (r *Runtime) Branch() (Branch, error) {
	repository, err := r.FullRepository()
	if err != nil {
		return Branch{}, err
	}
	host, err := r.Host()
	if err != nil {
		return Branch{}, err
	}
	token := r.Token(TokenQueue)
	if token == "" {
		return Branch{}, queueError("repository_unavailable", "queue Git transport requires a repository token")
	}
	name := r.branch
	if name == "" {
		name = DefaultBranch
	}
	branch := Branch{Remote: repository, Name: name, Host: host, token: token, clock: r.Now, getenv: r.Getenv}
	if r.openStore != nil {
		store, err := r.openStore(context.Background(), repository, name, token)
		if err != nil {
			return Branch{}, err
		}
		branch.store = store
	}
	return branch, nil
}

// RunID and RunAttempt identify this workflow run.
func (r *Runtime) RunID() string { return r.Getenv("GITHUB_RUN_ID") }

// RunAttempt is GITHUB_RUN_ATTEMPT, defaulting to 1.
func (r *Runtime) RunAttempt() int {
	attempt, err := strconv.Atoi(r.Getenv("GITHUB_RUN_ATTEMPT"))
	if err != nil {
		return 1
	}
	return attempt
}

// Event returns the decoded GITHUB_EVENT_PATH payload, or an empty object.
func (r *Runtime) Event() (map[string]any, error) {
	path := r.Getenv("GITHUB_EVENT_PATH")
	if path == "" {
		return map[string]any{}, nil
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return map[string]any{}, nil
	}
	if err != nil {
		return nil, err
	}
	payload := map[string]any{}
	decoder := json.NewDecoder(strings.NewReader(string(data)))
	decoder.UseNumber()
	if err := decoder.Decode(&payload); err != nil {
		return nil, fmt.Errorf("invalid event payload: %w", err)
	}
	return payload, nil
}

// SetOutput publishes a step output.
func (r *Runtime) SetOutput(name, value string) error {
	if r.Outputs == nil {
		r.Outputs = map[string]string{}
	}
	r.Outputs[name] = value
	return r.appendCommandFile("GITHUB_OUTPUT", name, value)
}

// ExportVariable publishes an environment variable to later steps.
func (r *Runtime) ExportVariable(name, value string) error {
	r.Env[name] = value
	return r.appendCommandFile("GITHUB_ENV", name, value)
}

func (r *Runtime) appendCommandFile(variable, name, value string) error {
	path := r.Getenv(variable)
	if path == "" {
		return nil
	}
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return err
	}
	delimiter := "ghadelimiter_" + hex.EncodeToString(nonce[:])
	file, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(file, "%s<<%s\n%s\n%s\n", name, delimiter, value, delimiter)
	return errors.Join(err, file.Close())
}

// Summary appends Markdown to the step summary.
func (r *Runtime) Summary(markdown string) error {
	r.Summaries = append(r.Summaries, markdown)
	path := r.Getenv("GITHUB_STEP_SUMMARY")
	if path == "" {
		return nil
	}
	file, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	_, err = io.WriteString(file, markdown)
	return errors.Join(err, file.Close())
}

// Info prints a step-visible line.
func (r *Runtime) Info(line string) { fmt.Fprintln(r.Out, line) }

// Warning prints a warning annotation.
func (r *Runtime) Warning(message string) {
	fmt.Fprintln(r.Out, "::warning::"+escapeAnnotation(message))
}

// Error prints an error annotation.
func (r *Runtime) Error(message string) { fmt.Fprintln(r.Err, "::error::"+escapeAnnotation(message)) }

// escapeAnnotation escapes workflow-command data as @actions/core does.
func escapeAnnotation(message string) string {
	return strings.NewReplacer("%", "%25", "\r", "%0D", "\n", "%0A").Replace(message)
}

// Staged reports GH_AW_SAFE_OUTPUTS_STAGED.
func (r *Runtime) Staged() bool { return r.Getenv("GH_AW_SAFE_OUTPUTS_STAGED") == "true" }
