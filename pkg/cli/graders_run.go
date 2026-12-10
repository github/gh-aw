package cli

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/github/gh-aw/actions/setup"
	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/workflow"
)

var gradersRunLog = logger.New("cli:graders_run")

const (
	maxGraderPayloadBytes = 50 * 1024 * 1024
	graderJSTimeout       = 7 * time.Second
)

//go:embed graders_run.cjs
var gradersRunScript []byte

//go:embed graders_native.go
var nativeGraderSource []byte

//go:embed graders_native_firewall.go
var nativeFirewallGraderSource []byte

//go:embed graders_native_revision_json.go
var nativeJSONGraderSource []byte

type graderRunConfig struct {
	Workflow string
	GraderID string
	RunID    int64
	Repo     string
	Input    io.Reader
	Output   io.Writer
}

type graderRunDefinition struct {
	Selector    string         `json:"-"`
	Workflow    string         `json:"-"`
	ID          string         `json:"id"`
	Name        string         `json:"name"`
	Description string         `json:"description,omitempty"`
	Source      string         `json:"source"`
	Unit        string         `json:"unit"`
	Direction   string         `json:"direction"`
	Threshold   *float64       `json:"threshold"`
	Config      map[string]any `json:"config,omitempty"`
	Script      string         `json:"script,omitempty"`
}

func runGrader(ctx context.Context, config graderRunConfig) error {
	gradersRunLog.Printf("Running grader %q from workflow %q (runID=%d)", config.GraderID, config.Workflow, config.RunID)
	grader, err := loadGraderRunDefinition(config.Workflow, config.GraderID)
	if err != nil {
		return err
	}
	payload, err := loadGraderRunPayload(ctx, config)
	if err != nil {
		return err
	}
	return runSessionGrader(ctx, grader, payload, config.Output)
}

func loadGraderRunDefinition(workflowArg, graderID string) (graderRunDefinition, error) {
	return loadGraderRunDefinitionMode(workflowArg, graderID, false)
}

func loadGraderRunDefinitionMode(workflowArg, graderID string, collection bool) (graderRunDefinition, error) {
	workflowPath, err := ResolveWorkflowPath(workflowArg)
	if err != nil {
		return graderRunDefinition{}, err
	}
	compiler := workflow.NewCompiler(workflow.WithWorkflowIdentifier(workflowPath))
	if collection {
		compiler.SetReadOnly(true)
	}
	data, err := compiler.ParseWorkflowFile(workflowPath)
	if err != nil {
		return graderRunDefinition{}, fmt.Errorf("cannot parse graders in %s: %w", workflowPath, err)
	}
	definition := data.Graders.Graders[graderID]
	if definition == nil {
		return graderRunDefinition{}, fmt.Errorf("workflow %s does not enable grader %q", workflowPath, graderID)
	}
	if definition.Enabled != nil && !*definition.Enabled {
		return graderRunDefinition{}, fmt.Errorf("grader %q is disabled in workflow %s", graderID, workflowPath)
	}
	source := "builtin"
	if definition.ID == "operational-value" && definition.Script != "" {
		source = "operational-value"
	} else if definition.Script != "" {
		source = "inline"
	}
	gradersRunLog.Printf("Loaded grader %q: source=%s, collection=%t", graderID, source, collection)
	return graderRunDefinition{
		Workflow: workflowPath, Selector: workflowPath + ":" + graderID,
		ID: graderID, Name: definition.Name, Description: definition.Description, Source: source, Unit: definition.Unit,
		Direction: definition.Direction, Threshold: definition.Threshold, Config: definition.Config, Script: definition.Script,
	}, nil
}

func loadGraderRunPayload(ctx context.Context, config graderRunConfig) (payload json.RawMessage, err error) {
	if config.RunID == 0 {
		gradersRunLog.Print("Reading grader payload from standard input")
		return readGraderPayload(config.Input, "standard input")
	}
	gradersRunLog.Printf("Downloading usage artifact for run %d", config.RunID)
	tempDir, err := os.MkdirTemp("", "gh-aw-grader-run-*")
	if err != nil {
		return nil, fmt.Errorf("failed to create grader run directory: %w", err)
	}
	defer os.RemoveAll(tempDir)
	params := buildConcurrentDownloadParams(tempDir, false, config.Repo, nil, false, nil)
	names, err := listRunArtifactNames(ctx, config.RunID, params.dlOwner, params.dlRepo, params.dlHost, false)
	if err != nil {
		return nil, err
	}
	name, err := sessionArtifactName(names, constants.UsageArtifactName.String(), "")
	if err != nil {
		return nil, err
	}
	if name == "" {
		return nil, fmt.Errorf("run %d has no usage artifact containing a unified session", config.RunID)
	}
	run := &parser.GitHubURLComponents{Number: config.RunID, Owner: params.dlOwner, Repo: params.dlRepo, Host: params.dlHost}
	if err := downloadSessionArtifact(ctx, run, params.dlHost, name, filepath.Join(tempDir, "usage"), false); err != nil {
		return nil, err
	}
	sessionPath, err := findUnifiedSessionPath(tempDir)
	if err != nil {
		return nil, err
	}
	if sessionPath == "" {
		return nil, fmt.Errorf("run %d usage artifact does not contain aw_session.jsonl", config.RunID)
	}
	file, err := os.Open(sessionPath)
	if err != nil {
		return nil, fmt.Errorf("cannot read unified session for run %d: %w", config.RunID, err)
	}
	defer func() {
		if closeErr := file.Close(); closeErr != nil {
			err = errors.Join(err, fmt.Errorf("cannot close unified session for run %d: %w", config.RunID, closeErr))
		}
	}()
	return readGraderPayload(file, "run usage artifact")
}

func readGraderPayload(reader io.Reader, source string) (json.RawMessage, error) {
	if reader == nil {
		return nil, fmt.Errorf("cannot read unified session from %s", source)
	}
	data, err := io.ReadAll(io.LimitReader(reader, maxGraderPayloadBytes+1))
	if err != nil {
		return nil, fmt.Errorf("cannot read unified session from %s: %w", source, err)
	}
	if len(data) > maxGraderPayloadBytes {
		return nil, fmt.Errorf("unified session from %s exceeds the %d-byte limit", source, maxGraderPayloadBytes)
	}
	hasCheckpoint, err := verifyUnifiedSessionCheckpoint(data)
	if err != nil {
		return nil, fmt.Errorf("unified session from %s has an invalid checkpoint: %w", source, err)
	}
	if hasCheckpoint {
		data, _ = sessionCheckpointPrefix(data)
	}
	data = bytes.TrimSpace(data)
	if len(data) == 0 {
		return nil, fmt.Errorf("unified session from %s is empty", source)
	}
	var events []json.RawMessage
	if bytes.HasPrefix(data, []byte("[")) {
		if err := json.Unmarshal(data, &events); err != nil {
			return nil, fmt.Errorf("unified session from %s is not a valid JSON array: %w", source, err)
		}
	} else {
		for index, line := range bytes.Split(data, []byte("\n")) {
			line = bytes.TrimSpace(line)
			if len(line) == 0 {
				continue
			}
			if !json.Valid(line) {
				return nil, fmt.Errorf("unified session from %s has invalid JSON on line %d", source, index+1)
			}
			events = append(events, json.RawMessage(line))
		}
	}
	for index, event := range events {
		var entry struct {
			Type       string          `json:"type"`
			Data       json.RawMessage `json:"data"`
			Provenance json.RawMessage `json:"provenance"`
		}
		if err := json.Unmarshal(event, &entry); err != nil || entry.Type == "" ||
			!bytes.HasPrefix(entry.Data, []byte("{")) || !bytes.HasPrefix(entry.Provenance, []byte("{")) {
			return nil, fmt.Errorf("unified session from %s has an invalid event at index %d; expected type, data, and provenance", source, index)
		}
	}
	return json.Marshal(events)
}

func runSessionGrader(ctx context.Context, grader graderRunDefinition, payload json.RawMessage, output io.Writer) error {
	if handled, err := runNativeBuiltinGrader(grader, payload, output); handled || err != nil {
		return err
	}
	nodePath, err := exec.LookPath("node")
	if err != nil {
		return errors.New("node is required to run graders")
	}
	permissionFlag, err := graderNodePermissionFlag(ctx, nodePath)
	if err != nil {
		return err
	}
	directory, err := os.MkdirTemp("", "gh-aw-grader-runtime-*")
	if err != nil {
		return fmt.Errorf("failed to stage grader runtime: %w", err)
	}
	defer os.RemoveAll(directory)
	directory, err = stageGraderRuntime(directory)
	if err != nil {
		return err
	}
	input, err := json.Marshal(struct {
		Grader  graderRunDefinition `json:"grader"`
		Payload json.RawMessage     `json:"payload"`
	}{grader, payload})
	if err != nil {
		return fmt.Errorf("failed to encode grader input: %w", err)
	}
	timeout := graderJSTimeout
	gradersRunLog.Printf("Executing grader %q via node: source=%s, timeout=%s, payloadBytes=%d", grader.ID, grader.Source, timeout, len(payload))
	commandCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	args := graderRuntimeArgs(directory, permissionFlag, grader)
	cmd := exec.CommandContext(commandCtx, nodePath, args...)
	cmd.Env = []string{}
	cmd.Stdin = bytes.NewReader(input)
	cmd.Stdout = output
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if errors.Is(commandCtx.Err(), context.DeadlineExceeded) {
			return fmt.Errorf("grader timed out after %s", timeout)
		}
		return fmt.Errorf("grader failed: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return nil
}

func graderRuntimeArgs(directory, permissionFlag string, grader graderRunDefinition) []string {
	runner := filepath.Join(directory, "graders_run.cjs")
	args := []string{permissionFlag, "--allow-fs-read=" + directory}
	if grader.Source == "inline" || grader.Source == "operational-value" && grader.Script != "" {
		args = append(args, "--allow-child-process")
	}
	return append(args, runner)
}

// Offline staging and the replay implementation digest must cover identical sources.
var graderRuntimeSources = []string{
	"default_graders.json",
	"trace_graders.cjs", "grader_session.cjs", "session_checkpoint.cjs", "error_codes.cjs", "trajectory_graders.cjs", "builtin_graders.json", "working_set_metrics_core.cjs", "custom_graders_runtime.cjs", "custom_grader_worker.cjs",
	"request_evidence_graders.cjs", "retry_evidence_graders.cjs", "invocation_evidence_graders.cjs", "revision_evidence_graders.cjs", "enforcement_evidence_graders.cjs",
	"context_evidence_graders.cjs", "context_memory_evidence_graders.cjs",
	"agent_session.cjs", "provider_refusal.cjs", "harness_retry_record.cjs", "mask_value_matcher.cjs",
}

func stageGraderRuntime(directory string) (string, error) {
	for _, name := range graderRuntimeSources {
		content, err := setup.SessionParserSources.ReadFile("js/" + name)
		if err != nil {
			return "", fmt.Errorf("cannot load grader runtime %s: %w", name, err)
		}
		if err := os.WriteFile(filepath.Join(directory, name), content, constants.FilePermSensitive); err != nil {
			return "", fmt.Errorf("failed to stage grader runtime %s: %w", name, err)
		}
	}
	if err := os.WriteFile(filepath.Join(directory, "graders_run.cjs"), gradersRunScript, constants.FilePermSensitive); err != nil {
		return "", fmt.Errorf("failed to stage grader runner: %w", err)
	}
	resolved, err := filepath.EvalSymlinks(directory)
	if err != nil {
		return "", fmt.Errorf("failed to resolve grader runtime path: %w", err)
	}
	return resolved, nil
}

func graderNodePermissionFlag(ctx context.Context, nodePath string) (string, error) {
	probeCtx, cancel := context.WithTimeout(ctx, graderJSTimeout)
	defer cancel()
	cmd := exec.CommandContext(probeCtx, nodePath, "--print",
		`process.allowedNodeEnvironmentFlags.has("--permission") ? "--permission" : process.allowedNodeEnvironmentFlags.has("--experimental-permission") ? "--experimental-permission" : ""`)
	cmd.Env = []string{}
	output, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("failed to detect Node.js permission support: %w", err)
	}
	flag := strings.TrimSpace(string(output))
	if flag != "--permission" && flag != "--experimental-permission" {
		return "", errors.New("node permission support is required to run graders; install Node.js 20 or newer")
	}
	return flag, nil
}

func parseGraderRunID(value string) (int64, error) {
	runID, err := strconv.ParseInt(value, 10, 64)
	if err != nil || runID <= 0 {
		return 0, errors.New("run ID must be a positive integer")
	}
	return runID, nil
}
