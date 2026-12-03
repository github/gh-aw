package workqueue

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// Render parity: work_queue_render.cjs renderPool must print exactly RenderPool's
// Markdown for the shared fixture ledgers and synthetic ledgers that hit every cap.

type renderInput struct {
	Transactions []json.RawMessage `json:"transactions"`
	Pool         string            `json:"pool"`
	label        string
}

const jsRenderHarness = `
const { replayTransactions } = require("./actions/setup/js/work_queue_replay.cjs");
const { renderPool } = require("./actions/setup/js/work_queue_render.cjs");
const { parseStrictJSON } = require("./actions/setup/js/work_queue_codec.cjs");
const inputs = parseStrictJSON(require("node:fs").readFileSync(0, "utf8"), { maxBytes: 80 * 1024 * 1024 });
process.stdout.write(JSON.stringify(inputs.map(input => renderPool(replayTransactions(input.transactions), input.pool))));
`

func jsRenderPools(t *testing.T, inputs []renderInput) []string {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is required for the render parity test")
	}
	data, err := json.Marshal(inputs)
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	command := exec.CommandContext(ctx, node, "-e", jsRenderHarness)
	command.Dir = "../.."
	command.Stdin = bytes.NewReader(data)
	var stderr bytes.Buffer
	command.Stderr = &stderr
	output, err := command.Output()
	require.NoError(t, err, stderr.String())
	var results []string
	require.NoError(t, json.Unmarshal(output, &results))
	require.Len(t, results, len(inputs))
	return results
}

func rawCommits(t *testing.T, commits []QueueCommit) []json.RawMessage {
	t.Helper()
	records := make([]json.RawMessage, len(commits))
	for index, commit := range commits {
		data, err := CanonicalValue(commit)
		require.NoError(t, err)
		records[index] = data
	}
	return records
}

// renderCapLedger holds 70 densely chained Work in one graph whose ID has no label
// characters, plus 40 single-Work graphs with hostile keys sharing three Issue gates.
func renderCapLedger(t *testing.T) []QueueCommit {
	t.Helper()
	var works []WorkDefinition
	for index := range 70 {
		work := testWork(t, fmt.Sprintf("chain-%d", index), func(work *WorkDefinition) {
			work.GraphID = "é😀<>"
			work.Priority = 1 + index%5
			for back := 1; back <= 5 && back <= index; back++ {
				work.DependsOn = append(work.DependsOn, Dependency{Kind: "work", WorkID: works[index-back].WorkID})
			}
			if index%10 == 0 {
				resource := issueResource(strconv.Itoa(80 + index%3))
				work.DependsOn = append(work.DependsOn, Dependency{Kind: "issue", Resource: &resource, Condition: "completed"})
			}
		})
		works = append(works, work)
	}
	for index := range 40 {
		resource := issueResource(strconv.Itoa(80 + index%3))
		works = append(works, testWork(t, fmt.Sprintf(`a b|c<d>"é😀#@x%d`, index), func(work *WorkDefinition) {
			work.GraphID = fmt.Sprintf("single %d", index)
			if index%2 == 0 {
				work.DependsOn = []Dependency{{Kind: "issue", Resource: &resource, Condition: "completed"}}
			}
		}))
	}
	log := testSubmit(t, nil, works...)
	log, _ = testDispatchNext(t, log, testDispatchParameters(nil))
	return log
}

func TestRenderParityWithJavaScript(t *testing.T) {
	var fixture prefixFixture
	loadFixture(t, "canonical-prefix.json", &fixture)
	inputs := []renderInput{{Transactions: []json.RawMessage{}, Pool: "missing", label: "empty"}}
	addPrefixes := func(name string, records []json.RawMessage) {
		for index := range records {
			inputs = append(inputs, renderInput{Transactions: records[:index+1], Pool: "default", label: fmt.Sprintf("%s prefix %d", name, index)})
		}
		inputs = append(inputs, renderInput{Transactions: records, Pool: "missing", label: name + " missing pool"})
	}
	addPrefixes("lifecycle", fixture.Commits)
	addPrefixes("continuation", fixture.Continuation.Commits)
	addPrefixes("steering", fixture.Steering.Commits)
	pruning, _ := pruningLedger(t)
	addPrefixes("pruning", rawCommits(t, pruning))
	addPrefixes("caps", rawCommits(t, renderCapLedger(t)))

	expected := jsRenderPools(t, inputs)
	for index, input := range inputs {
		state, err := ReplayRaw(input.Transactions)
		require.NoError(t, err, input.label)
		require.Equal(t, expected[index], RenderPool(state, input.Pool), input.label)
	}
}
