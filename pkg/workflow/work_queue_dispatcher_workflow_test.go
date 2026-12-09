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

func generateWorkQueueDispatchers(t *testing.T, directory, workQueue string, policy *WorkQueuePolicyConfig) error {
	t.Helper()
	data := &WorkflowData{Name: "worker", WorkflowID: "worker", Tools: map[string]any{"work-queue": map[string]any{"worker": true}}, WorkQueuePolicy: policy}
	return GenerateWorkQueueDispatcherWorkflows(context.Background(), GenerateWorkQueueDispatcherWorkflowsOptions{
		WorkflowDataList: []*WorkflowData{data},
		WorkflowDir:      directory,
		Version:          "v1.0.0",
		ActionMode:       ActionModeRelease,
		RepoConfig:       &RepoConfig{WorkQueue: json.RawMessage(workQueue)},
		RepoSlug:         "owner/repo",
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
	policy := &WorkQueuePolicyConfig{PolicyJSON: `{"version":5}`}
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
		Jobs map[string]struct {
			If          string            `yaml:"if"`
			Permissions map[string]string `yaml:"permissions"`
			Steps       []struct {
				Env  map[string]string `yaml:"env"`
				With map[string]string `yaml:"with"`
			} `yaml:"steps"`
		} `yaml:"jobs"`
	}
	require.NoError(t, yaml.Unmarshal([]byte(reports), &doc))
	require.Len(t, doc.On.Schedule, 1)
	require.Regexp(t, `^[0-4]/5 \* \* \* \*$`, doc.On.Schedule[0].Cron)
	require.Len(t, doc.Jobs, 1)
	job := doc.Jobs["dispatch"]
	require.NotContains(t, job.If, "github.event.schedule", "a dispatcher workflow owns its schedule")
	require.Equal(t, map[string]string{"actions": "write", "contents": "write", "issues": "read", "pull-requests": "read"}, job.Permissions)
	step := job.Steps[len(job.Steps)-1]
	require.Contains(t, step.With["script"], "workqueue.cjs")
	require.Equal(t, "wq-reports", step.Env["GH_AW_WORKFLOW_ID"])
	require.Equal(t, `{"version":5}`, step.Env["GH_AW_WORK_QUEUE_POLICY"])
	require.JSONEq(t, `{"pool":"reports","parallel":2,"retry":4,"frequency":"every 5m"}`, step.Env["GH_AW_WORK_QUEUE_DISPATCHER"])

	require.Regexp(t, `cron: "\d+ \d+ \* \* \*"  # daily`, readDispatcherWorkflow(t, directory, "nightly"))
	require.Contains(t, readDispatcherWorkflow(t, directory, "fixed"), `cron: "0 */3 * * *"  # 0 */3 * * *`, "a cron frequency is used as written")
	require.Contains(t, readDispatcherWorkflow(t, directory, "default"), `\"pool\":\"default\",\"parallel\":1,\"retry\":1,\"frequency\":\"every 1h\"`, "the implicit default pool dispatches hourly")

	again := t.TempDir()
	require.NoError(t, generateWorkQueueDispatchers(t, again, workQueue, policy))
	require.Equal(t, reports, readDispatcherWorkflow(t, again, "reports"), "scattering must be deterministic")
}

func TestWorkQueueDispatcherWorkflowPoolsScatterIndependently(t *testing.T) {
	directory := t.TempDir()
	const pools = `{"pools":{"pa":{"frequency":"daily"},"pb":{"frequency":"daily"},"pc":{"frequency":"daily"},"pd":{"frequency":"daily"},"pe":{"frequency":"daily"},"pf":{"frequency":"daily"},"pg":{"frequency":"daily"},"ph":{"frequency":"daily"}}}`
	require.NoError(t, generateWorkQueueDispatchers(t, directory, pools, &WorkQueuePolicyConfig{PolicyJSON: `{"version":5}`}))
	cron := regexp.MustCompile(`cron: "([^"]+)"`)
	crons := map[string]bool{}
	for index := range 8 {
		crons[cron.FindStringSubmatch(readDispatcherWorkflow(t, directory, "p"+string(rune('a'+index))))[1]] = true
	}
	require.Greater(t, len(crons), 1, "pools with the same fuzzy frequency must not all fire at once")
}

func TestWorkQueueDispatcherWorkflowIssuesPermission(t *testing.T) {
	for _, mirroring := range []bool{false, true} {
		content, err := buildWorkQueueDispatcherWorkflowYAML(workQueueDispatcherWorkflowBuild{actionMode: ActionModeRelease, setupActionRef: "github/gh-aw/actions/setup@v1", policy: `{"version":5}`, issues: mirroring},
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

func TestWorkQueueDispatcherWorkflowStaleAndForeignFiles(t *testing.T) {
	directory := t.TempDir()
	policy := &WorkQueuePolicyConfig{PolicyJSON: `{"version":5}`}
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

	require.NoError(t, generateWorkQueueDispatchers(t, directory, `{"pools":{"kept":{}}}`, nil))
	require.NoFileExists(t, filepath.Join(directory, "wq-kept.yml"), "without a compiled worker policy nothing dispatches")
	require.NoFileExists(t, filepath.Join(directory, "wq-default.yml"))
	require.FileExists(t, foreign)
}

func TestWorkQueueDispatcherWorkflowNotInMaintenance(t *testing.T) {
	directory := t.TempDir()
	data := &WorkflowData{Name: "worker", WorkflowID: "worker", Tools: map[string]any{"work-queue": map[string]any{"worker": true}}, WorkQueuePolicy: &WorkQueuePolicyConfig{PolicyJSON: `{"version":5}`}}
	require.NoError(t, GenerateMaintenanceWorkflow(context.Background(), GenerateMaintenanceWorkflowOptions{
		WorkflowDataList: []*WorkflowData{data},
		WorkflowDir:      directory,
		Version:          "v1.0.0",
		ActionMode:       ActionModeRelease,
		RepoConfig:       &RepoConfig{WorkQueue: json.RawMessage(`{"pools":{"reports":{"frequency":"every 10m"}}}`)},
	}))
	content, err := os.ReadFile(filepath.Join(directory, "agentics-maintenance.yml"))
	require.NoError(t, err)
	require.NotContains(t, string(content), "workqueue.cjs")
	require.NotContains(t, string(content), "github.event.schedule")
	require.NoFileExists(t, filepath.Join(directory, "wq-reports.yml"), "maintenance does not generate dispatcher workflows")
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
