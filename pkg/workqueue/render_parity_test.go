package workqueue

import (
	"encoding/json"
	"fmt"
	"strconv"
	"testing"

	"github.com/github/gh-aw/pkg/workqueue/protocol"
	"github.com/stretchr/testify/require"
)

// Differential render (D2): renderPool must print exactly RenderPool's Markdown for
// the shared fixture ledgers and synthetic ledgers that hit every cap.

type renderInput struct {
	Transactions []json.RawMessage `json:"transactions"`
	Pool         string            `json:"pool"`
	label        string
}

func rawCommits(t *testing.T, commits []protocol.QueueCommit) []json.RawMessage {
	t.Helper()
	records := make([]json.RawMessage, len(commits))
	for index, commit := range commits {
		data, err := protocol.CanonicalValue(commit)
		require.NoError(t, err)
		records[index] = data
	}
	return records
}

// renderCapLedger holds 70 densely chained Work in one graph whose ID has no label
// characters, plus 40 single-Work graphs with hostile keys sharing three Issue gates.
func renderCapLedger(t *testing.T) []protocol.QueueCommit {
	t.Helper()
	var works []protocol.WorkDefinition
	for index := range 70 {
		work := testWork(t, fmt.Sprintf("chain-%d", index), func(work *protocol.WorkDefinition) {
			work.GraphID = "é😀<>"
			work.Priority = 1 + index%5
			for back := 1; back <= 5 && back <= index; back++ {
				work.DependsOn = append(work.DependsOn, protocol.Dependency{Kind: "work", WorkID: works[index-back].WorkID})
			}
			if index%10 == 0 {
				resource := issueResource(strconv.Itoa(80 + index%3))
				work.DependsOn = append(work.DependsOn, protocol.Dependency{Kind: "issue", Resource: &resource, Condition: "completed"})
			}
		})
		works = append(works, work)
	}
	for index := range 40 {
		resource := issueResource(strconv.Itoa(80 + index%3))
		works = append(works, testWork(t, fmt.Sprintf(`a b|c<d>"é😀#@x%d`, index), func(work *protocol.WorkDefinition) {
			work.GraphID = fmt.Sprintf("single %d", index)
			if index%2 == 0 {
				work.DependsOn = []protocol.Dependency{{Kind: "issue", Resource: &resource, Condition: "completed"}}
			}
		}))
	}
	log := testSubmit(t, nil, works...)
	log, _ = testDispatchNext(t, log, testDispatchParameters(nil))
	return log
}

func TestDifferentialRender(t *testing.T) {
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

	expected := readGolden(t, "renderPool", "fixtures", len(inputs))
	labels := make([]string, len(inputs))
	actual := make([]string, len(inputs))
	for index, input := range inputs {
		state, err := replayRaw(input.Transactions)
		require.NoError(t, err, input.label)
		labels[index] = input.label
		actual[index] = oracleResult(t, renderPool(state, input.Pool), nil)
	}
	requireOracle(t, labels, expected, actual)
}
