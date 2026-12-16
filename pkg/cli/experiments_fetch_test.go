//go:build !integration

package cli

import (
	"encoding/base64"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func installExperimentFetchFakeGH(t *testing.T, workflowContent, state string) string {
	t.Helper()
	binDir := t.TempDir()
	argsLog := filepath.Join(binDir, "gh-args.log")
	t.Setenv("EXPERIMENT_GH_ARGS_LOG", argsLog)
	t.Setenv("EXPERIMENT_GH_WORKFLOW_CONTENT", base64.StdEncoding.EncodeToString([]byte(workflowContent)))
	script := fmt.Sprintf(`#!/bin/sh
printf '%%s\n' "$@" >> "$EXPERIMENT_GH_ARGS_LOG"
printf '\n' >> "$EXPERIMENT_GH_ARGS_LOG"
for arg in "$@"; do
  case "$arg" in
    --repo|*'{owner}'*|*'{repo}'*) echo "invalid gh api argument: $arg" >&2; exit 1 ;;
  esac
done
case "$*" in
  *"/branches "*)
    if [ "$EXPERIMENT_GH_FAIL_BRANCHES" = "1" ]; then echo 'access denied' >&2; exit 1; fi
    if [ "$EXPERIMENT_GH_PAGED_BRANCHES" = "1" ]; then
      case "$*" in
        *"page=1 "*)
          printf '["other/0"'
          for n in $(seq 1 99); do printf ',"other/%%s"' "$n"; done
          echo ']' ;;
        *"page=2 "*)
          if [ "$EXPERIMENT_GH_FAIL_SECOND_PAGE" = "1" ]; then echo 'access denied' >&2; exit 1; fi
          echo '["experiments/ci-coach","experiments/second"]' ;;
        *) exit 1 ;;
      esac
    else
      echo '["experiments/ci-coach"]'
    fi ;;
  *"/branches/experiments%%2Fci-coach"*) echo "experiments/ci-coach" ;;
  *"contents/.github/workflows "*) echo '["ci-coach.md"]' ;;
  *"ci-coach.md"*) printf '%%s\n' "$EXPERIMENT_GH_WORKFLOW_CONTENT" ;;
  *"state.jsonl"*) echo %q ;;
  *"evals.jsonl"*) echo 'eyJpZCI6InF1YWxpdHkiLCJhbnN3ZXIiOiJZRVMiLCJydW5pZCI6IjEifQo=' ;;
  *) exit 1 ;;
esac
`, base64.StdEncoding.EncodeToString([]byte(state)))
	require.NoError(t, os.WriteFile(filepath.Join(binDir, "gh"), []byte(script), 0o755))
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("GH_TOKEN", "")
	t.Setenv("GITHUB_TOKEN", "")
	t.Setenv("GH_REPO", "unrelated/checkout")
	t.Setenv("EXPERIMENT_GH_PAGED_BRANCHES", "")
	t.Setenv("EXPERIMENT_GH_FAIL_BRANCHES", "")
	t.Setenv("EXPERIMENT_GH_FAIL_SECOND_PAGE", "")
	return argsLog
}

func TestLocalExperimentConfigsAndForecastMetadata(t *testing.T) {
	t.Chdir(t.TempDir())
	require.NoError(t, os.MkdirAll(getWorkflowsDir(), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(getWorkflowsDir(), "trial.md"), []byte(`---
experiments:
  storage: cache
  quality:
    variants: [control, candidate]
    weight: [70, 30]
    metric: adoption:accepted
    adoption_window: 3d
  style: [short, long]
---
# Trial
`), 0o600))

	configs := loadLocalExperimentConfigs("trial").ExperimentConfigs
	require.Len(t, configs, 2)
	require.NotNil(t, configs["quality"])
	assert.Equal(t, "3d", configs["quality"].OutcomeWindow)
	assert.Equal(t, []int{70, 30}, configs["quality"].Weight)
	assert.Equal(t, []ForecastVariantResult{
		{ExperimentName: "quality", Variant: "candidate"},
		{ExperimentName: "quality", Variant: "control"},
		{ExperimentName: "style", Variant: "long"},
		{ExperimentName: "style", Variant: "short"},
	}, loadWorkflowMeta("trial", false).variants)
}

func TestExperimentLoadersIgnoreInvalidFrontmatter(t *testing.T) {
	for _, invalid := range []string{"tracker-id: short", "import-schema: invalid-shape"} {
		t.Run(invalid, func(t *testing.T) {
			source := "---\n" + invalid + "\nexperiments:\n  style: [concise, detailed]\n---\n# Workflow\n"
			t.Chdir(t.TempDir())
			require.NoError(t, os.MkdirAll(getWorkflowsDir(), 0o755))
			require.NoError(t, os.WriteFile(filepath.Join(getWorkflowsDir(), "ci-coach.md"), []byte(source), 0o600))
			installExperimentFetchFakeGH(t, source, "")

			assert.Empty(t, loadLocalExperimentConfigs("cicoach"))
			assert.Empty(t, loadRemoteExperimentConfigs("octo/repo", "cicoach"))
		})
	}
}

func TestLoadRemoteExperimentConfigsResolvesWorkflowFilename(t *testing.T) {
	argsLog := installExperimentFetchFakeGH(t, `---
experiments:
  style:
    variants: [concise, detailed]
---
# Workflow
`, "")

	result := loadRemoteExperimentConfigs("octo/repo", "cicoach")

	require.Contains(t, result.ExperimentConfigs, "style")
	assert.Equal(t, []string{"concise", "detailed"}, result.ExperimentConfigs["style"].Variants)
	assert.Equal(t, [][]string{
		{"api", "repos/octo/repo/contents/.github/workflows", "--jq", `[.[] | select(.name | endswith(".md")) | .name]`},
		{"api", "repos/octo/repo/contents/.github/workflows/ci-coach.md", "--jq", ".content"},
	}, readExperimentGHArgs(t, argsLog))
}

func TestLoadRemoteExperimentConfigsRejectsUnsafeNames(t *testing.T) {
	for _, name := range []string{"../../x", "nested/../../../x", "../x", "/x", ".."} {
		t.Run(name, func(t *testing.T) {
			argsLog := installExperimentFetchFakeGH(t, "", "")

			result := loadRemoteExperimentConfigs("octo/repo", name)

			assert.Empty(t, result)
			_, err := os.Stat(argsLog)
			assert.ErrorIs(t, err, os.ErrNotExist, "unsafe experiment names must not invoke gh")
		})
	}
}

func TestLoadRemoteExperimentConfigsDecodesContentsResponse(t *testing.T) {
	const workflowContent = "---\nexperiments:\n  style:\n    variants: [concise, detailed]\n---\n# Workflow\n"
	encoded := base64.StdEncoding.EncodeToString([]byte(workflowContent))
	for _, tt := range []struct {
		name    string
		raw     string
		wantErr bool
	}{
		{name: "wrapped whitespace", raw: " \t" + encoded[:60] + "\r\n" + encoded[60:64] + " \t" + encoded[64:] + "\u2003\n"},
		{name: "malformed", raw: encoded + "!!!!", wantErr: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			installExperimentFetchFakeGH(t, workflowContent, "")
			t.Setenv("EXPERIMENT_GH_WORKFLOW_CONTENT", tt.raw)

			result := loadRemoteExperimentConfigs("octo/repo", "cicoach")
			if tt.wantErr {
				assert.Empty(t, result, "malformed content must not be parsed, even after a valid prefix")
				return
			}
			require.Contains(t, result.ExperimentConfigs, "style")
			assert.Equal(t, []string{"concise", "detailed"}, result.ExperimentConfigs["style"].Variants)
		})
	}
}

func TestFetchRemoteExperimentDetailsLoadsState(t *testing.T) {
	installExperimentFetchFakeGH(t, "", `{"run_id":"1","timestamp":"2026-08-18T12:00:00Z","assignments":{"style":"concise"}}`)

	details, err := fetchRemoteExperimentDetails("octo/repo", "experiments/ci-coach", "ci-coach")

	require.NoError(t, err)
	assert.Equal(t, "ci-coach", details.WorkflowID)
	assert.Equal(t, 1, details.TotalRuns)
	require.Len(t, details.Experiments, 1)
	assert.Equal(t, "style", details.Experiments[0].Name)
	assert.Equal(t, map[string]int{"concise": 1}, details.Experiments[0].Variants)
}

func readExperimentGHArgs(t *testing.T, path string) [][]string {
	t.Helper()
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	var calls [][]string
	for call := range strings.SplitSeq(strings.TrimSuffix(string(data), "\n\n"), "\n\n") {
		calls = append(calls, strings.Split(call, "\n"))
	}
	return calls
}

func TestRemoteExperimentAPIRequests(t *testing.T) {
	for _, tt := range []struct {
		name string
		repo string
		host string
	}{
		{name: "owner/repo", repo: "octo/repo"},
		{name: "enterprise", repo: "github.example.com/octo/repo", host: "github.example.com"},
		{name: "explicit github.com", repo: "github.com/octo/repo", host: "github.com"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			argsLog := installExperimentFetchFakeGH(t, `---
experiments:
  style:
    variants: [concise, detailed]
---
# Workflow
`, `{"run_id":"1","timestamp":"2026-08-18T12:00:00Z","assignments":{"style":"concise"}}`)
			t.Setenv("GH_HOST", "ambient.example.com")
			t.Setenv("EXPERIMENT_GH_PAGED_BRANCHES", "1")

			experiments, err := fetchRemoteExperiments(tt.repo)
			require.NoError(t, err)
			require.Len(t, experiments, 2, "all paginated branch arrays must be read")
			assert.Equal(t, "ci-coach", experiments[0].WorkflowID)
			assert.Equal(t, "second", experiments[1].WorkflowID)
			for _, experiment := range experiments {
				assert.Equal(t, 1, experiment.TotalRuns)
			}

			frontmatter, details, evals, err := loadExperimentAnalysisInputs(ExperimentsAnalyzeConfig{
				RepoOverride: tt.repo, ExperimentName: "ci-coach",
			})
			require.NoError(t, err)
			require.Contains(t, frontmatter.ExperimentConfigs, "style")
			assert.Equal(t, 1, details.TotalRuns)
			require.Contains(t, evals, "quality")
			assert.Equal(t, 1, evals["quality"].Yes)

			expected := [][]string{
				{"api", "repos/octo/repo/branches", "--method", "GET", "--raw-field", "per_page=100", "--raw-field", "page=1", "--jq", `[.[].name]`},
				{"api", "repos/octo/repo/branches", "--method", "GET", "--raw-field", "per_page=100", "--raw-field", "page=2", "--jq", `[.[].name]`},
				{"api", "repos/octo/repo/contents/state.jsonl", "--method", "GET", "--raw-field", "ref=experiments/ci-coach", "--jq", ".content"},
				{"api", "repos/octo/repo/contents/state.jsonl", "--method", "GET", "--raw-field", "ref=experiments/second", "--jq", ".content"},
				{"api", "repos/octo/repo/contents/.github/workflows", "--jq", `[.[] | select(.name | endswith(".md")) | .name]`},
				{"api", "repos/octo/repo/contents/.github/workflows/ci-coach.md", "--jq", ".content"},
				{"api", "repos/octo/repo/branches/experiments%2Fci-coach", "--jq", ".name"},
				{"api", "repos/octo/repo/contents/state.jsonl", "--method", "GET", "--raw-field", "ref=experiments/ci-coach", "--jq", ".content"},
				{"api", "repos/octo/repo/contents/evals.jsonl", "--method", "GET", "--raw-field", "ref=evals/cicoach", "--jq", ".content"},
			}

			if tt.host != "" {
				for i := range expected {
					expected[i] = append(expected[i], "--hostname", tt.host)
				}
			}
			assert.Equal(t, expected, readExperimentGHArgs(t, argsLog))
		})
	}
}

func TestExperimentsListReportsRemoteFailure(t *testing.T) {
	installExperimentFetchFakeGH(t, "", "")
	t.Setenv("EXPERIMENT_GH_FAIL_BRANCHES", "1")
	err := RunExperimentsList(ExperimentsListConfig{RepoOverride: "octo/repo", JSONOutput: true})
	require.ErrorContains(t, err, "access denied")
}

func TestFetchRemoteExperimentsRejectsPartialResults(t *testing.T) {
	installExperimentFetchFakeGH(t, "", "")
	t.Setenv("EXPERIMENT_GH_PAGED_BRANCHES", "1")
	t.Setenv("EXPERIMENT_GH_FAIL_SECOND_PAGE", "1")
	experiments, err := fetchRemoteExperiments("octo/repo")
	require.ErrorContains(t, err, "access denied")
	assert.Empty(t, experiments)
}

func TestReadRemoteExperimentStateLegacyFallback(t *testing.T) {
	binDir := t.TempDir()
	argsLog := filepath.Join(binDir, "gh-args.log")
	t.Setenv("EXPERIMENT_GH_ARGS_LOG", argsLog)
	script := `#!/bin/sh
printf '%s\n' "$@" >> "$EXPERIMENT_GH_ARGS_LOG"
printf '\n' >> "$EXPERIMENT_GH_ARGS_LOG"
case "$2" in
  repos/octo/repo/contents/state.jsonl) echo 'HTTP 404: Not Found' >&2; exit 1 ;;
  repos/octo/repo/contents/state.json) echo 'eyJjb3VudHMiOnsic3R5bGUiOnsiY29uY2lzZSI6Mn19fQ==' ;;
  *) exit 1 ;;
esac
`
	require.NoError(t, os.WriteFile(filepath.Join(binDir, "gh"), []byte(script), 0o755))
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	state, err := readRemoteExperimentState("octo/repo", "experiments/legacy")
	require.NoError(t, err)
	assert.Equal(t, map[string]map[string]int{"style": {"concise": 2}}, state.Counts)
	assert.Equal(t, [][]string{
		{"api", "repos/octo/repo/contents/state.jsonl", "--method", "GET", "--raw-field", "ref=experiments/legacy", "--jq", ".content"},
		{"api", "repos/octo/repo/contents/state.json", "--method", "GET", "--raw-field", "ref=experiments/legacy", "--jq", ".content"},
	}, readExperimentGHArgs(t, argsLog))
}

func TestReadRemoteExperimentStateReportsAccessFailure(t *testing.T) {
	binDir := t.TempDir()
	script := "#!/bin/sh\necho 'HTTP 403: access denied' >&2\nexit 1\n"
	require.NoError(t, os.WriteFile(filepath.Join(binDir, "gh"), []byte(script), 0o755))
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	state, err := readRemoteExperimentState("octo/repo", "experiments/example")
	require.ErrorContains(t, err, "failed to read experiment state on experiments/example")
	assert.Nil(t, state)
}

func TestLocalExperimentsDoNotCallGitHubAPI(t *testing.T) {
	argsLog := installExperimentFetchFakeGH(t, "", "")
	t.Chdir(t.TempDir())
	require.NoError(t, os.WriteFile("state.jsonl", []byte(`{"run_id":"1","timestamp":"2026-08-18T12:00:00Z","assignments":{"style":"concise"}}`), 0o644))
	for _, args := range [][]string{
		{"init", "-b", "experiments/local"},
		{"add", "state.jsonl"},
		{"-c", "user.name=Test", "-c", "user.email=test@example.com", "-c", "commit.gpgsign=false", "commit", "-m", "Initial commit"},
	} {
		out, err := exec.Command("git", args...).CombinedOutput()
		require.NoError(t, err, "%s", out)
	}

	experiments, err := fetchLocalExperiments()
	require.NoError(t, err)
	require.Len(t, experiments, 1)
	assert.Equal(t, "local", experiments[0].WorkflowID)
	assert.Equal(t, 1, experiments[0].TotalRuns)
	details, err := fetchLocalExperimentDetails("experiments/local", "local")
	require.NoError(t, err)
	assert.Equal(t, 1, details.TotalRuns)
	_, err = os.Stat(argsLog)
	assert.ErrorIs(t, err, os.ErrNotExist, "local mode must not invoke gh")
}
