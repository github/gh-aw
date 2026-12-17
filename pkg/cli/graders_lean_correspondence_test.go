package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/github/gh-aw/pkg/nodejs"
	"github.com/stretchr/testify/require"
)

// leanGraderBinEnv names the Lean executable used to evaluate
// specs/graders/lean/Graders.lean. When it is set the correspondence check is
// mandatory and fails closed; when it is unset the check is skipped and only
// the JavaScript/Go parity test runs.
const leanGraderBinEnv = "GH_AW_GRADER_LEAN_BIN"

const leanGraderModelPath = "specs/graders/lean/Graders.lean"

// leanGraderEvidence is the canonical evidence projection consumed by the Lean
// grader model. Lists are in session order.
type leanGraderEvidence struct {
	// Tools are the canonical merged native and gateway tool calls. Key is
	// equal for two calls iff their scope, name and canonical arguments match.
	Tools []leanToolEvidence `json:"tools"`
	// Retries holds one flag per canonical retry record; true when it counts.
	Retries []bool `json:"retries"`
	// Usage is the selected agent usage stream: firewall.token_usage when
	// present, otherwise usage.report. Nil means the field was absent.
	Usage []leanUsageEvidence `json:"usage"`
	// FallbackDurations are agent execution.result durations in order.
	FallbackDurations []*float64 `json:"fallbackDurations"`
	// Artifacts holds one flag per safe_output.result after authoritative
	// safe-output job outcome suppression; true when it counts.
	Artifacts []bool `json:"artifacts"`
}

type leanToolEvidence struct {
	Name      string `json:"name"`
	Key       string `json:"key"`
	Failed    bool   `json:"failed"`
	Completed bool   `json:"completed"`
}

type leanUsageEvidence struct {
	Input              *float64 `json:"input"`
	Output             *float64 `json:"output"`
	Duration           *float64 `json:"duration"`
	Provider           string   `json:"provider,omitempty"`
	CacheRead          *float64 `json:"cacheRead,omitempty"`
	CacheCreation      *float64 `json:"cacheCreation,omitempty"`
	InputIncludesCache *bool    `json:"inputIncludesCache,omitempty"`
}

type leanGraderCase struct {
	ID        string             `json:"id"`
	Evidence  leanGraderEvidence `json:"evidence"`
	Threshold *float64           `json:"threshold"`
	Direction string             `json:"direction"`
}

type graderOutcome struct {
	ID     string   `json:"id"`
	Value  *float64 `json:"value"`
	Status string   `json:"status"`
	Passed *bool    `json:"passed"`
}

func (outcome graderOutcome) String() string {
	value := "null"
	if outcome.Value != nil {
		value = strconv.FormatFloat(*outcome.Value, 'g', -1, 64)
	}
	passed := "null"
	if outcome.Passed != nil {
		passed = strconv.FormatBool(*outcome.Passed)
	}
	return fmt.Sprintf("%s value=%s status=%s passed=%s", outcome.ID, value, outcome.Status, passed)
}

func leanInclusiveUsage(input, output, duration float64) leanUsageEvidence {
	return leanUsageEvidence{
		Input: new(input), Output: new(output), Duration: new(duration), InputIncludesCache: new(true),
	}
}

func leanCompletedTool(name, key string, failed bool) leanToolEvidence {
	return leanToolEvidence{Name: name, Key: key, Failed: failed, Completed: true}
}

func (evidence leanGraderEvidence) normalized() leanGraderEvidence {
	if evidence.Tools == nil {
		evidence.Tools = []leanToolEvidence{}
	}
	if evidence.Retries == nil {
		evidence.Retries = []bool{}
	}
	if evidence.Usage == nil {
		evidence.Usage = []leanUsageEvidence{}
	}
	if evidence.FallbackDurations == nil {
		evidence.FallbackDurations = []*float64{}
	}
	if evidence.Artifacts == nil {
		evidence.Artifacts = []bool{}
	}
	return evidence
}

func TestNativeGraderParityFixturesHaveLeanEvidence(t *testing.T) {
	for _, fixture := range nativeGraderParityFixtures() {
		require.NotNil(t, fixture.evidence, "fixture %q needs a hand-written Lean evidence projection", fixture.name)
	}
}

// TestBuiltinGradersCorrespondToLeanModel checks that the JavaScript and Go
// built-in grader implementations agree with the executable Lean model on
// every parity fixture, comparing value, status and passed exactly.
func TestBuiltinGradersCorrespondToLeanModel(t *testing.T) {
	leanBin := os.Getenv(leanGraderBinEnv)
	if leanBin == "" {
		t.Skipf("%s unset; Lean correspondence not checked", leanGraderBinEnv)
	}
	_, err := nodejs.Executable()
	require.NoError(t, err, "node is required when %s is set", leanGraderBinEnv)

	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	require.NoError(t, err)
	require.FileExists(t, filepath.Join(repoRoot, leanGraderModelPath))

	fixtures := nativeGraderParityFixtures()
	definitions := nativeDefaultGraderDefinitions(t)
	require.Len(t, definitions, 10)

	var cases []leanGraderCase
	for _, fixture := range fixtures {
		require.NotNil(t, fixture.evidence, fixture.name)
		for _, grader := range definitions {
			cases = append(cases, leanGraderCase{
				ID:        grader.ID,
				Evidence:  fixture.evidence.normalized(),
				Threshold: grader.Threshold,
				Direction: grader.Direction,
			})
		}
	}
	encodedCases, err := json.Marshal(cases)
	require.NoError(t, err)

	command := exec.Command(leanBin, "--run", leanGraderModelPath)
	command.Dir = repoRoot
	command.Stdin = bytes.NewReader(encodedCases)
	var stderr bytes.Buffer
	command.Stderr = &stderr
	leanOutput, err := command.Output()
	require.NoError(t, err, "Lean model failed: %s", stderr.String())
	var leanResults []graderOutcome
	require.NoError(t, json.Unmarshal(leanOutput, &leanResults))
	require.Len(t, leanResults, len(cases))

	jsResults := runJavaScriptBuiltinGraders(t, fixtures, definitions)

	for fixtureIndex, fixture := range fixtures {
		t.Run(fixture.name, func(t *testing.T) {
			for graderIndex, grader := range definitions {
				t.Run(grader.ID, func(t *testing.T) {
					lean := leanResults[fixtureIndex*len(definitions)+graderIndex]
					require.Equal(t, grader.ID, lean.ID)

					var javaScript graderOutcome
					require.NoError(t, json.Unmarshal(jsResults[fixtureIndex][graderIndex], &javaScript))

					var nativeOutput bytes.Buffer
					handled, err := runNativeBuiltinGrader(grader, json.RawMessage(fixture.session), &nativeOutput)
					require.NoError(t, err)
					require.True(t, handled)
					var native graderOutcome
					require.NoError(t, json.Unmarshal(nativeOutput.Bytes(), &native))

					require.Equal(t, lean, javaScript, "Lean: %s; JavaScript: %s", lean, javaScript)
					require.Equal(t, lean, native, "Lean: %s; Go: %s", lean, native)
				})
			}
		})
	}
}
