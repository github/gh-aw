package workqueue

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/github/gh-aw/pkg/nodejs/nodejstest"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/require"
)

// Differential scenarios (D5) run scripted multi-step jobs twice: the JavaScript
// steps through testdata/nodejs/scenario_harness.cjs and the Go steps in
// process, each against its own fake GitHub seeded with the same data. After
// every step both report {exit, outputs, summary, files, ledger, api_writes}.

const scenarioRepository = "owner/repo"

type scenario struct {
	// Ledger is the initial queue log.
	Ledger string `json:"ledger,omitempty"`
	// Policy is the compiled policy environment, set as GH_AW_WORK_QUEUE_POLICY.
	Policy any `json:"policy,omitempty"`
	// GitHub is the fake's canned data ("repository", "runs", "issues", "fail", ...).
	GitHub map[string]any `json:"github,omitempty"`
	Steps  []scenarioStep `json:"steps"`
	// scope is the fake route scope of the scenario's file (scenarioScopes).
	scope string
}

type scenarioStep struct {
	// Entry names the harness entry; Go runs the step of the same name ("_" → "-")
	// or a scenarioEntries function.
	Entry string `json:"entry"`
	// Args are the Go step's flags; Options are the JavaScript main options.
	Args    []string          `json:"args,omitempty"`
	Options map[string]any    `json:"options,omitempty"`
	Now     int64             `json:"now"`
	Env     map[string]string `json:"env,omitempty"`
	Event   map[string]any    `json:"event,omitempty"`
	// Files are written under the step directory ($DIR) before the step runs.
	Files map[string]string `json:"files,omitempty"`
}

type scenarioReport struct {
	Exit      int               `json:"exit"`
	Outputs   map[string]string `json:"outputs"`
	Summary   string            `json:"summary"`
	Files     map[string]string `json:"files"`
	Ledger    string            `json:"ledger"`
	APIWrites []fakeWrite       `json:"api_writes"`
}

// scenarioEntries are Go entries that are not runtime steps.
var scenarioEntries = map[string]func(ctx context.Context, runtime *Runtime, step scenarioStep) error{
	"operator_submit_work": func(ctx context.Context, runtime *Runtime, step scenarioStep) error {
		var options struct {
			Actor Actor `json:"actor"`
			Work  struct {
				Payload       json.RawMessage `json:"payload"`
				GraphID       *string         `json:"graph_id"`
				NodeKey       string          `json:"node_key"`
				Pool          string          `json:"pool"`
				Priority      int             `json:"priority"`
				WorkerProfile string          `json:"worker_profile"`
			} `json:"work"`
		}
		if err := remarshal(step.Options, &options); err != nil {
			return err
		}
		branch, err := runtime.Branch()
		if err != nil {
			return err
		}
		publication, err := branch.SubmitWork(ctx, options.Actor, NewWorkRequest{Payload: options.Work.Payload, GraphID: options.Work.GraphID, NodeKey: options.Work.NodeKey, Pool: options.Work.Pool, Priority: options.Work.Priority, WorkerProfile: options.Work.WorkerProfile})
		if err != nil {
			return err
		}
		data, err := json.Marshal(publication)
		if err != nil {
			return err
		}
		return runtime.SetOutput("publication", string(data))
	},
	"operator_read": func(ctx context.Context, runtime *Runtime, _ scenarioStep) error {
		branch, err := runtime.Branch()
		if err != nil {
			return err
		}
		snapshot, err := branch.Read(ctx)
		if err != nil {
			return err
		}
		data, err := SerializeProjection(snapshot.State)
		if err != nil {
			return err
		}
		return runtime.SetOutput("projection", string(data))
	},
}

func remarshal(value, target any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, target)
}

// scenarioUUIDs is the seeded UUID sequence both sides draw from.
func scenarioUUIDs() []string {
	ids := make([]string, 64)
	for index := range ids {
		ids[index] = "00000000-0000-4000-8000-" + strings.Repeat("0", 10) + string(rune('a'+index/26)) + string(rune('a'+index%26))
	}
	return ids
}

// scenarioEnv is the base job environment of a step in dir.
func scenarioEnv(t *testing.T, sc scenario, step scenarioStep, dir string) map[string]string {
	t.Helper()
	env := map[string]string{
		"GITHUB_REPOSITORY":   scenarioRepository,
		"GITHUB_SERVER_URL":   "https://github.com",
		"GITHUB_API_URL":      "https://api.github.com",
		"GITHUB_GRAPHQL_URL":  "https://api.github.com/graphql",
		"GITHUB_RUN_ID":       "100",
		"GITHUB_RUN_ATTEMPT":  "1",
		"GITHUB_WORKFLOW_REF": scenarioRepository + "/.github/workflows/scenario.yml@refs/heads/main",
		"GITHUB_SHA":          strings.Repeat("c", 40),
		"GITHUB_REF":          "refs/heads/main",
		"GITHUB_TOKEN":        "scenario-token",
		"RUNNER_TEMP":         filepath.Join(dir, "runner"),
		"GITHUB_OUTPUT":       filepath.Join(dir, ".output"),
		"GITHUB_STEP_SUMMARY": filepath.Join(dir, ".summary"),
		"GITHUB_ENV":          filepath.Join(dir, ".env"),
		"GITHUB_EVENT_PATH":   filepath.Join(dir, ".event.json"),
	}
	if sc.Policy != nil {
		policy, err := json.Marshal(sc.Policy)
		require.NoError(t, err)
		env["GH_AW_WORK_QUEUE_POLICY"] = string(policy)
	}
	for key, value := range step.Env {
		env[key] = strings.ReplaceAll(value, "$DIR", dir)
	}
	return env
}

// prepareScenarioStep writes the step's event and files and truncates the
// command files so the report holds only this step's outputs.
func prepareScenarioStep(t *testing.T, step scenarioStep, dir string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "runner"), 0o755))
	event := step.Event
	if event == nil {
		event = map[string]any{}
	}
	data, err := json.Marshal(event)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(dir, ".event.json"), data, 0o644))
	for _, name := range []string{".output", ".summary", ".env"} {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), nil, 0o644))
	}
	for name, content := range step.Files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte(strings.ReplaceAll(content, "$DIR", dir)), 0o644))
	}
}

// parseCommandFile parses name<<DELIMITER heredoc records of GITHUB_OUTPUT.
func parseCommandFile(data string) map[string]string {
	values := map[string]string{}
	lines := strings.Split(data, "\n")
	for index := 0; index < len(lines); index++ {
		name, delimiter, ok := strings.Cut(lines[index], "<<")
		if !ok {
			if key, value, ok := strings.Cut(lines[index], "="); ok {
				values[key] = value
			}
			continue
		}
		var value []string
		for index++; index < len(lines) && lines[index] != delimiter; index++ {
			value = append(value, lines[index])
		}
		values[name] = strings.Join(value, "\n")
	}
	return values
}

// collectScenarioReport reads a step's observable effects.
func collectScenarioReport(t *testing.T, fake *fakeGitHub, dir string, exit int) string {
	t.Helper()
	output, err := os.ReadFile(filepath.Join(dir, ".output"))
	require.NoError(t, err)
	summary, err := os.ReadFile(filepath.Join(dir, ".summary"))
	require.NoError(t, err)
	report := scenarioReport{Exit: exit, Outputs: parseCommandFile(string(output)), Summary: strings.ReplaceAll(string(summary), dir, "$DIR"), Files: map[string]string{}, Ledger: fake.ledger(), APIWrites: fake.writes}
	if report.APIWrites == nil {
		report.APIWrites = []fakeWrite{}
	}
	fake.writes = nil
	for name, value := range report.Outputs {
		report.Outputs[name] = strings.ReplaceAll(value, dir, "$DIR")
	}
	require.NoError(t, filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		name, _ := filepath.Rel(dir, path)
		if strings.HasPrefix(filepath.Base(name), ".") {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		report.Files[filepath.ToSlash(name)] = strings.ReplaceAll(string(data), dir, "$DIR")
		return nil
	}))
	data, err := CanonicalValue(report)
	require.NoError(t, err)
	return string(data)
}

// runJSScenario runs every step through the JavaScript harness.
func runJSScenario(t *testing.T, sc scenario) []string {
	t.Helper()
	fake := newFakeGitHub(scenarioRepository, DefaultBranch, cloneData(t, sc.GitHub), sc.Ledger)
	fake.scope = sc.scope
	server := httptest.NewServer(fake)
	defer server.Close()
	jsRoot, err := filepath.Abs(filepath.Join("..", "..", "actions", "setup", "js"))
	require.NoError(t, err)
	dir := t.TempDir()
	reports := make([]string, len(sc.Steps))
	for index, step := range sc.Steps {
		prepareScenarioStep(t, step, dir)
		input, err := json.Marshal(map[string]any{"entry": step.Entry, "options": step.Options, "env": scenarioEnv(t, sc, step, dir), "now": step.Now, "api": server.URL, "uuids": scenarioUUIDs()})
		require.NoError(t, err)
		command := nodejstest.Command(t, nodejstest.Fixture(t, "scenario_harness.cjs"), jsRoot)
		command.Stdin = bytes.NewReader(input)
		var stderr bytes.Buffer
		command.Stdout, command.Stderr = io.Discard, &stderr
		exit := 0
		if err := command.Run(); err != nil {
			var exitErr *exec.ExitError
			require.ErrorAs(t, err, &exitErr, stderr.String())
			exit = exitErr.ExitCode()
			t.Logf("JavaScript step %d (%s) exited %d: %s", index, step.Entry, exit, stderr.String())
		}
		reports[index] = collectScenarioReport(t, fake, dir, exit)
	}
	return reports
}

// runGoScenario runs every step in process.
func runGoScenario(t *testing.T, sc scenario) []string {
	t.Helper()
	fake := newFakeGitHub(scenarioRepository, DefaultBranch, cloneData(t, sc.GitHub), sc.Ledger)
	fake.scope = sc.scope
	dir := t.TempDir()
	reports := make([]string, len(sc.Steps))
	for index, step := range sc.Steps {
		prepareScenarioStep(t, step, dir)
		uuids := scenarioUUIDs()
		runtime := &Runtime{
			Env: scenarioEnv(t, sc, step, dir), Out: io.Discard, Err: io.Discard,
			Now:     func() time.Time { return time.UnixMilli(step.Now) },
			NewUUID: func() string { id := uuids[0]; uuids = uuids[1:]; return id },
			NewGitHub: func(string) (GitHub, error) {
				return fake, nil
			},
			openStore: func(context.Context, string, string, string) (ledgerStore, error) { return fake.store(), nil },
		}
		var stderr bytes.Buffer
		runtime.Err = &stderr
		exit := 0
		if err := runScenarioEntry(t.Context(), runtime, step); err != nil {
			exit = 1
			t.Logf("Go step %d (%s) failed: %v %s", index, step.Entry, err, stderr.String())
		}
		reports[index] = collectScenarioReport(t, fake, dir, exit)
	}
	return reports
}

func runScenarioEntry(ctx context.Context, runtime *Runtime, step scenarioStep) error {
	if entry, ok := scenarioEntries[step.Entry]; ok {
		return entry(ctx, runtime, step)
	}
	name := strings.ReplaceAll(step.Entry, "_", "-")
	for _, spec := range steps {
		if spec.name != name {
			continue
		}
		command := &cobra.Command{Use: spec.name}
		if spec.flags != nil {
			spec.flags(command)
		}
		if err := command.ParseFlags(step.Args); err != nil {
			return err
		}
		return spec.run(ctx, runtime, command)
	}
	return errors.New("unknown scenario entry " + step.Entry)
}

func cloneData(t *testing.T, data map[string]any) map[string]any {
	t.Helper()
	clone := map[string]any{}
	if data == nil {
		return clone
	}
	encoded, err := json.Marshal(data)
	require.NoError(t, err)
	decoder := json.NewDecoder(bytes.NewReader(encoded))
	decoder.UseNumber()
	require.NoError(t, decoder.Decode(&clone))
	return clone
}

// requireScenario compares the Go run of sc with the JavaScript run (live) or
// its golden testdata/golden/scenario/<name>.jsonl.
func requireScenario(t *testing.T, name string, sc scenario) {
	t.Helper()
	path := filepath.Join("testdata", "golden", "scenario", name+".jsonl")
	var expected []string
	if liveOracle() {
		expected = runJSScenario(t, sc)
		var golden strings.Builder
		for _, line := range expected {
			golden.WriteString(goldenLine(line))
			golden.WriteByte('\n')
		}
		if *updateGoldens {
			require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
			require.NoError(t, os.WriteFile(path, []byte(golden.String()), 0o644))
		} else {
			committed, err := os.ReadFile(path)
			require.NoError(t, err, "missing golden; run with GH_AW_WQ_ORACLE=js -update")
			require.Equal(t, golden.String(), string(committed), "golden %s is stale; run with GH_AW_WQ_ORACLE=js -update", path)
		}
	} else {
		data, err := os.ReadFile(path)
		require.NoError(t, err, "missing golden; run with GH_AW_WQ_ORACLE=js -update")
		expected = strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	}
	actual := runGoScenario(t, sc)
	labels := make([]string, len(sc.Steps))
	for index, step := range sc.Steps {
		labels[index] = step.Entry
	}
	requireOracle(t, labels, expected, actual)
}

// scenarios are the D5 scenarios by name ("S1"…); each component registers its
// own in init.
var scenarios = map[string]func() scenario{
	"S1": func() scenario {
		actor := map[string]any{"role": "administrator", "repository": scenarioRepository}
		work := map[string]any{"payload": map[string]any{"task": "one"}, "node_key": "root", "pool": "default", "priority": 3, "worker_profile": "worker"}
		return scenario{Steps: []scenarioStep{
			{Entry: "operator_read", Now: 1000},
			{Entry: "operator_submit_work", Now: 2000, Options: map[string]any{"actor": actor, "work": work}},
			{Entry: "operator_submit_work", Now: 3000, Options: map[string]any{"actor": actor, "work": work}},
			{Entry: "operator_read", Now: 4000},
		}}
	},
}

func TestDifferentialScenario(t *testing.T) {
	names := make([]string, 0, len(scenarios))
	for name := range scenarios {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			sc := scenarios[name]()
			sc.scope = scenarioScopes[name]
			requireScenario(t, name, sc)
		})
	}
}
