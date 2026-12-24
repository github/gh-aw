//go:build !integration

package workflow

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"
)

func generateWorkQueueDispatchers(t *testing.T, directory, workQueue string, policyJSON string) error {
	t.Helper()
	return generateWorkQueueDispatchersWithConfig(t, directory, &RepoConfig{WorkQueue: json.RawMessage(workQueue)}, policyJSON)
}

func generateWorkQueueDispatchersWithConfig(t *testing.T, directory string, repoConfig *RepoConfig, policyJSON string) error {
	t.Helper()
	return GenerateWorkQueueDispatcherWorkflows(context.Background(), GenerateWorkQueueDispatcherWorkflowsOptions{
		WorkQueuePolicies: WorkQueuePolicies{{PolicyJSON: policyJSON}},
		WorkflowDir:       directory,
		Version:           "v1.0.0",
		ActionMode:        ActionModeRelease,
		RepoConfig:        repoConfig,
		RepoSlug:          "owner/repo",
	})
}

func readDispatcherWorkflow(t *testing.T, directory, pool string) string {
	t.Helper()
	content, err := os.ReadFile(filepath.Join(directory, "wq-"+pool+".yml"))
	require.NoError(t, err)
	return string(content)
}

func TestWorkQueueDispatcherWorkflowPerPool(t *testing.T) {
	directory := t.TempDir()
	const workQueue = `{"pools":{"reports":{"concurrency":2,"retry":{"max_attempts":4},"frequency":"every 5m"},"nightly":{"frequency":"daily"},"fixed":{"frequency":"0 */3 * * *"}}}`
	policy := `{"version":6}`
	require.NoError(t, generateWorkQueueDispatchers(t, directory, workQueue, policy))

	entries, err := os.ReadDir(directory)
	require.NoError(t, err)
	var files []string
	for _, entry := range entries {
		files = append(files, entry.Name())
	}
	require.Equal(t, []string{"wq-default.yml", "wq-fixed.yml", "wq-nightly.yml", "wq-reports.yml"}, files, "one workflow per pool, nothing else")

	reports := readDispatcherWorkflow(t, directory, "reports")
	var doc struct {
		On struct {
			Schedule []struct {
				Cron string `yaml:"cron"`
			} `yaml:"schedule"`
			WorkflowDispatch *struct{} `yaml:"workflow_dispatch"`
		} `yaml:"on"`
		Env  map[string]string `yaml:"env"`
		Jobs map[string]struct {
			If          string            `yaml:"if"`
			Permissions map[string]string `yaml:"permissions"`
			Steps       []struct {
				Name string            `yaml:"name"`
				Run  string            `yaml:"run"`
				Env  map[string]string `yaml:"env"`
				With map[string]string `yaml:"with"`
			} `yaml:"steps"`
		} `yaml:"jobs"`
	}
	require.NoError(t, yaml.Unmarshal([]byte(reports), &doc))
	require.Len(t, doc.On.Schedule, 1)
	require.Regexp(t, `^[0-4]/5 \* \* \* \*$`, doc.On.Schedule[0].Cron)
	require.Len(t, doc.Jobs, 1)
	require.Equal(t, "${{ secrets.GH_AW_DEFAULT_OTLP_ENDPOINT || vars.GH_AW_DEFAULT_OTLP_ENDPOINT }}", doc.Env["OTEL_EXPORTER_OTLP_ENDPOINT"])
	require.Equal(t, "${{ secrets.GH_AW_DEFAULT_OTLP_HEADERS }}", doc.Env["OTEL_EXPORTER_OTLP_HEADERS"])
	require.Equal(t, "gh-aw.wq-reports", doc.Env["OTEL_SERVICE_NAME"])
	require.Equal(t, "ignore", doc.Env["GH_AW_OTLP_IF_MISSING"])
	for _, key := range []string{"OTEL_EXPORTER_OTLP_PROTOCOL", "GH_AW_OTEL_METRICS", "OTEL_RESOURCE_ATTRIBUTES", "GH_AW_OTLP_ENDPOINTS"} {
		require.Contains(t, doc.Env, key)
	}
	job := doc.Jobs["dispatch"]
	require.NotContains(t, job.If, "github.event.schedule", "a dispatcher workflow owns its schedule")
	require.Equal(t, map[string]string{"actions": "write", "contents": "write", "issues": "read", "pull-requests": "read"}, job.Permissions)
	names := make([]string, 0, len(job.Steps))
	for _, step := range job.Steps {
		names = append(names, step.Name)
	}
	// Headers are masked before the dispatch step can log them.
	require.Equal(t, []string{"Setup Scripts", "Mask OTLP telemetry headers", "Check OTLP telemetry configuration", "Dispatch work queue pool reports"}, names)
	setup := job.Steps[0]
	require.Equal(t, "${{ github.job }}", setup.With["job-name"])
	require.Equal(t, map[string]string{
		"GH_AW_SETUP_WORKFLOW_NAME":  "Work Queue Dispatcher (reports)",
		"GH_AW_CURRENT_WORKFLOW_REF": "${{ github.repository }}/.github/workflows/wq-reports.yml@${{ github.ref }}",
	}, setup.Env)
	require.Contains(t, job.Steps[1].Run, "mask_otlp_headers.sh")
	require.Contains(t, job.Steps[2].Run, "check_otlp_default_credentials.sh")
	step := job.Steps[len(job.Steps)-1]
	require.Contains(t, step.With["script"], `await main("dispatch");`)
	require.Equal(t, "${{ github.token }}", step.Env["GH_AW_WORK_QUEUE_TOKEN"])
	require.Equal(t, "wq-reports", step.Env["GH_AW_WORKFLOW_ID"])
	require.Equal(t, `{"version":6}`, step.Env["GH_AW_WORK_QUEUE_POLICY"])
	require.JSONEq(t, `{"pool":"reports","parallel":2,"retry":4,"frequency":"every 5m"}`, step.Env["GH_AW_WORK_QUEUE_DISPATCHER"])

	require.Regexp(t, `cron: "\d+ \d+ \* \* \*"  # daily`, readDispatcherWorkflow(t, directory, "nightly"))
	require.Contains(t, readDispatcherWorkflow(t, directory, "fixed"), `cron: "0 */3 * * *"  # 0 */3 * * *`, "a cron frequency is used as written")
	require.Contains(t, readDispatcherWorkflow(t, directory, "default"), `\"pool\":\"default\",\"parallel\":16,\"retry\":3,\"frequency\":\"every 1h\"`, "the implicit default pool dispatches hourly")

	again := t.TempDir()
	require.NoError(t, generateWorkQueueDispatchers(t, again, workQueue, policy))
	require.Equal(t, reports, readDispatcherWorkflow(t, again, "reports"), "scattering must be deterministic")
}

func TestWorkQueueDispatcherWorkflowPoolsScatterIndependently(t *testing.T) {
	directory := t.TempDir()
	const pools = `{"pools":{"pa":{"frequency":"daily"},"pb":{"frequency":"daily"},"pc":{"frequency":"daily"},"pd":{"frequency":"daily"},"pe":{"frequency":"daily"},"pf":{"frequency":"daily"},"pg":{"frequency":"daily"},"ph":{"frequency":"daily"}}}`
	require.NoError(t, generateWorkQueueDispatchers(t, directory, pools, `{"version":6}`))
	cron := regexp.MustCompile(`cron: "([^"]+)"`)
	crons := map[string]bool{}
	for index := range 8 {
		crons[cron.FindStringSubmatch(readDispatcherWorkflow(t, directory, "p"+string(rune('a'+index))))[1]] = true
	}
	require.Greater(t, len(crons), 1, "pools with the same fuzzy frequency must not all fire at once")
}

func TestWorkQueueDispatcherWorkflowIssuesPermission(t *testing.T) {
	for _, mirroring := range []bool{false, true} {
		content, err := buildWorkQueueDispatcherWorkflowYAML(workQueueDispatcherWorkflowBuild{actionMode: ActionModeRelease, githubScript: "actions/github-script@v8", setupActionRef: "github/gh-aw/actions/setup@v1", policy: `{"version":6}`, issues: mirroring},
			workQueueDispatcher{pool: "reports", parallel: 1, retry: 3, frequency: "every 10m", cron: "3/10 * * * *"})
		require.NoError(t, err)
		var doc struct {
			Jobs map[string]struct {
				Permissions map[string]string `yaml:"permissions"`
			} `yaml:"jobs"`
		}
		require.NoError(t, yaml.Unmarshal([]byte(content), &doc))
		want := "read"
		if mirroring {
			want = "write"
		}
		require.Equal(t, want, doc.Jobs["dispatch"].Permissions["issues"], "Issue mirroring %v", mirroring)
	}
}

func TestWorkQueueDispatcherWorkflowStampsReleaseVersionOnly(t *testing.T) {
	original := IsRelease()
	defer SetIsRelease(original)
	for _, release := range []bool{false, true} {
		SetIsRelease(release)
		content, err := buildWorkQueueDispatcherWorkflowYAML(
			workQueueDispatcherWorkflowBuild{actionMode: ActionModeRelease, githubScript: "actions/github-script@v8", version: "v1.2.3", setupActionRef: "github/gh-aw/actions/setup@v1", policy: `{"version":6}`},
			workQueueDispatcher{pool: "reports", parallel: 1, retry: 3, frequency: "every 10m", cron: "3/10 * * * *"},
		)
		require.NoError(t, err)
		var doc struct {
			Jobs map[string]struct {
				Steps []struct {
					Name string            `yaml:"name"`
					Env  map[string]string `yaml:"env"`
				} `yaml:"steps"`
			} `yaml:"jobs"`
		}
		require.NoError(t, yaml.Unmarshal([]byte(content), &doc))
		setup := doc.Jobs["dispatch"].Steps[0]
		require.Equal(t, "Setup Scripts", setup.Name)
		if release {
			require.Equal(t, "v1.2.3", setup.Env["GH_AW_INFO_CLI_VERSION"])
		} else {
			require.NotContains(t, setup.Env, "GH_AW_INFO_CLI_VERSION", "a development build ID must not reach the generated file")
		}
	}
}

func TestWorkQueueDispatcherWorkflowStaleAndForeignFiles(t *testing.T) {
	directory := t.TempDir()
	policy := `{"version":6}`
	require.NoError(t, generateWorkQueueDispatchers(t, directory, `{"pools":{"old":{},"kept":{}}}`, policy))
	foreign := filepath.Join(directory, "wq-custom.yml")
	require.NoError(t, os.WriteFile(foreign, []byte("name: custom\n"), 0o644))

	require.NoError(t, generateWorkQueueDispatchers(t, directory, `{"pools":{"kept":{}}}`, policy))
	require.NoFileExists(t, filepath.Join(directory, "wq-old.yml"), "a removed pool's workflow is deleted")
	require.FileExists(t, filepath.Join(directory, "wq-kept.yml"))
	require.FileExists(t, foreign, "a wq-*.yml gh-aw did not generate is never deleted")

	err := generateWorkQueueDispatchers(t, directory, `{"pools":{"kept":{},"custom":{},"new":{}}}`, policy)
	require.ErrorIs(t, err, ErrWorkQueueDispatcherWorkflow)
	require.ErrorContains(t, err, "wq-custom.yml exists and was not generated by gh-aw")
	content, readErr := os.ReadFile(foreign)
	require.NoError(t, readErr)
	require.Equal(t, "name: custom\n", string(content), "a user-authored workflow is never overwritten")
	require.NoFileExists(t, filepath.Join(directory, "wq-new.yml"), "a failed generation writes nothing")

	require.NoError(t, generateWorkQueueDispatchers(t, directory, `{"pools":{"kept":{}}}`, ""))
	require.NoFileExists(t, filepath.Join(directory, "wq-kept.yml"), "without a compiled worker policy nothing dispatches")
	require.NoFileExists(t, filepath.Join(directory, "wq-default.yml"))
	require.FileExists(t, foreign)
}

func TestWorkQueueDispatcherWorkflowNotInMaintenance(t *testing.T) {
	directory := t.TempDir()
	data := &WorkflowData{
		DisplayName: "worker",
		WorkflowID:  "worker",
		Tools:       &ToolsConfig{WorkQueue: workQueueWorkerPolicySlice()},
	}
	require.NoError(t, GenerateMaintenanceWorkflow(context.Background(), GenerateMaintenanceWorkflowOptions{
		WorkflowDataList:  []*WorkflowData{data},
		WorkQueuePolicies: WorkQueuePolicies{{PolicyJSON: `{"version":5}`}},
		WorkflowDir:       directory,
		Version:           "v1.0.0",
		ActionMode:        ActionModeRelease,
		RepoConfig:        &RepoConfig{WorkQueue: json.RawMessage(`{"pools":{"reports":{"frequency":"every 10m"}}}`)},
	}))
	content, err := os.ReadFile(filepath.Join(directory, "agentics-maintenance.yml"))
	require.NoError(t, err)
	require.NotContains(t, string(content), `await main("dispatch");`)
	require.NotContains(t, string(content), "github.event.schedule")
	require.NoFileExists(t, filepath.Join(directory, "wq-reports.yml"), "maintenance does not generate dispatcher workflows")
}

func TestWorkQueueDispatcherWorkflowCaseOnlyConflicts(t *testing.T) {
	policy := `{"version":6}`
	for _, existing := range []string{"wq-Reports.yml", "WQ-reports.yml", "wq-reports.YML"} {
		t.Run(existing, func(t *testing.T) {
			directory := t.TempDir()
			require.NoError(t, generateWorkQueueDispatchers(t, directory, `{"pools":{"old":{}}}`, policy))
			path := filepath.Join(directory, existing)
			const foreign = "name: hand-written\n"
			require.NoError(t, os.WriteFile(path, []byte(foreign), 0o644))

			err := generateWorkQueueDispatchers(t, directory, `{"pools":{"reports":{}}}`, policy)
			require.ErrorIs(t, err, ErrWorkQueueDispatcherWorkflow)
			require.ErrorContains(t, err, existing+" differs from the dispatcher workflow wq-reports.yml only in case")
			content, readErr := os.ReadFile(path)
			require.NoError(t, readErr)
			require.Equal(t, foreign, string(content), "a case-only conflict is never overwritten")
			require.FileExists(t, filepath.Join(directory, "wq-old.yml"), "a failed generation deletes nothing")
		})
	}

	t.Run("generated file of a renamed pool", func(t *testing.T) {
		directory := t.TempDir()
		require.NoError(t, generateWorkQueueDispatchers(t, directory, `{"pools":{"Reports":{}}}`, policy))
		before := readDispatcherWorkflow(t, directory, "Reports")
		err := generateWorkQueueDispatchers(t, directory, `{"pools":{"reports":{}}}`, policy)
		require.ErrorContains(t, err, "wq-Reports.yml differs from the dispatcher workflow wq-reports.yml only in case")
		require.Equal(t, before, readDispatcherWorkflow(t, directory, "Reports"), "the stale file is neither removed nor rewritten")
	})
}

func TestWorkQueueDispatcherWorkflowRunner(t *testing.T) {
	policy := `{"version":6}`
	workQueue := json.RawMessage(`{"pools":{"reports":{}}}`)
	runsOn := func(t *testing.T, directory string) any {
		t.Helper()
		var doc struct {
			Jobs map[string]struct {
				RunsOn any `yaml:"runs-on"`
			} `yaml:"jobs"`
		}
		require.NoError(t, yaml.Unmarshal([]byte(readDispatcherWorkflow(t, directory, "reports")), &doc))
		return doc.Jobs["dispatch"].RunsOn
	}

	directory := t.TempDir()
	require.NoError(t, generateWorkQueueDispatchersWithConfig(t, directory, &RepoConfig{WorkQueue: workQueue}, policy))
	require.Equal(t, "ubuntu-slim", runsOn(t, directory))

	for _, label := range []string{"1.10", "a #2", "a: b", "yes"} {
		directory = t.TempDir()
		config := &RepoConfig{WorkQueue: workQueue, Maintenance: &MaintenanceConfig{RunsOn: RunsOnValue{label}}}
		require.NoError(t, generateWorkQueueDispatchersWithConfig(t, directory, config, policy))
		require.Equal(t, label, runsOn(t, directory))
	}

	directory = t.TempDir()
	require.NoError(t, generateWorkQueueDispatchersWithConfig(t, directory, &RepoConfig{WorkQueue: workQueue, RequireSelfHostedRunners: true, Maintenance: &MaintenanceConfig{RunsOn: RunsOnValue{"self-hosted", "linux"}}}, policy))
	require.Equal(t, []any{"self-hosted", "linux"}, runsOn(t, directory), "dispatch runs on maintenance.runs_on")

	directory = t.TempDir()
	for _, config := range []*RepoConfig{
		{WorkQueue: workQueue, RequireSelfHostedRunners: true},
		{WorkQueue: workQueue, RequireSelfHostedRunners: true, Maintenance: &MaintenanceConfig{RunsOn: RunsOnValue{"ubuntu-latest"}}},
	} {
		err := generateWorkQueueDispatchersWithConfig(t, directory, config, policy)
		require.ErrorIs(t, err, ErrWorkQueueDispatcherWorkflow)
		require.ErrorContains(t, err, "without selecting a self-hosted runner")
		require.NoFileExists(t, filepath.Join(directory, "wq-reports.yml"), "a hosted dispatcher is never written under a self-hosted policy")
	}

	t.Setenv("GH_AW_REQUIRE_SELF_HOSTED_RUNNERS", "true")
	err := generateWorkQueueDispatchersWithConfig(t, directory, &RepoConfig{WorkQueue: workQueue}, policy)
	require.ErrorContains(t, err, "without selecting a self-hosted runner", "the environment policy applies too")

	for name, test := range map[string]struct {
		awJSON string
		want   any
	}{
		"work_queue.runs_on with maintenance disabled": {
			awJSON: `{"maintenance":false,"require_self_hosted_runners":true,"work_queue":{"runs_on":["self-hosted","linux"],"pools":{"reports":{}}}}`,
			want:   []any{"self-hosted", "linux"},
		},
		"work_queue.runs_on overrides maintenance.runs_on": {
			awJSON: `{"maintenance":{"runs_on":"ubuntu-latest"},"work_queue":{"runs_on":"self-hosted","pools":{"reports":{}}}}`,
			want:   "self-hosted",
		},
	} {
		t.Run(name, func(t *testing.T) {
			gitRoot := t.TempDir()
			writeAWJSON(t, gitRoot, test.awJSON)
			config, err := LoadRepoConfig(gitRoot)
			require.NoError(t, err, "aw.json accepts work_queue.runs_on")
			directory := t.TempDir()
			require.NoError(t, generateWorkQueueDispatchersWithConfig(t, directory, config, policy))
			require.Equal(t, test.want, runsOn(t, directory))
		})
	}
}

func TestWorkQueueDispatcherRepoConfigValidation(t *testing.T) {
	for frequency, valid := range map[string]bool{"every 10m": true, "daily": true, "10m": false} {
		dir := t.TempDir()
		writeAWJSON(t, dir, `{"work_queue":{"pools":{"reports":{"frequency":"`+frequency+`"}}}}`)
		_, err := LoadRepoConfig(dir)
		if valid {
			require.NoError(t, err, frequency)
		} else {
			require.Error(t, err, frequency)
			require.Contains(t, err.Error(), "frequency", "error should name frequency")
		}
	}
}
