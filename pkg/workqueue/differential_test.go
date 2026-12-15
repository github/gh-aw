package workqueue

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/nodejs/nodejstest"
	"github.com/stretchr/testify/require"
)

// Differential tests compare the Go implementation with the JavaScript one it
// replaced. With GH_AW_WQ_ORACLE=js the JavaScript oracle
// (testdata/nodejs/differential_oracle.cjs) computes every expectation live and
// -update rewrites testdata/golden; otherwise the committed goldens are the
// expectations.

var updateGoldens = flag.Bool("update", false, "rewrite testdata/golden from the JavaScript differential oracle")

// goldenInlineBytes bounds a golden line stored verbatim; longer results are
// stored as their SHA-256.
const goldenInlineBytes = 2048

type oracleCase struct {
	Op    string `json:"op"`
	Input any    `json:"input"`
}

func liveOracle() bool { return os.Getenv("GH_AW_WQ_ORACLE") == "js" }

// runOracle runs the JavaScript oracle on cases and returns one result line per case.
func runOracle(t *testing.T, cases []oracleCase) []string {
	t.Helper()
	jsRoot, err := filepath.Abs(filepath.Join("..", "..", "actions", "setup", "js"))
	require.NoError(t, err)
	input, err := json.Marshal(map[string]any{"cases": cases})
	require.NoError(t, err)
	command := nodejstest.Command(t, nodejstest.Fixture(t, "differential_oracle.cjs"), jsRoot)
	command.Stdin = bytes.NewReader(input)
	var stderr bytes.Buffer
	command.Stderr = &stderr
	output, err := command.Output()
	require.NoError(t, err, stderr.String())
	lines := strings.Split(strings.TrimSuffix(string(output), "\n"), "\n")
	if len(cases) == 0 {
		lines = nil
	}
	require.Len(t, lines, len(cases))
	return lines
}

// goldenLine is the stored form of one result line.
func goldenLine(line string) string {
	if len(line) <= goldenInlineBytes {
		return line
	}
	sum := sha256.Sum256([]byte(line))
	return `{"bytes":` + jsonInt(len(line)) + `,"sha256":"` + hex.EncodeToString(sum[:]) + `"}`
}

func jsonInt(value int) string {
	data, _ := json.Marshal(value)
	return string(data)
}

// oracleBatch returns the expected result line of each input of op. name selects
// the golden file testdata/golden/<op>/<name>.jsonl. Live expectations are full
// lines; golden expectations are goldenLine forms (compare with requireOracle).
func oracleBatch[T any](t *testing.T, op, name string, inputs []T) []string {
	t.Helper()
	path := filepath.Join("testdata", "golden", op, name+".jsonl")
	if liveOracle() {
		cases := make([]oracleCase, len(inputs))
		for index, input := range inputs {
			cases[index] = oracleCase{Op: op, Input: input}
		}
		lines := runOracle(t, cases)
		var golden strings.Builder
		for _, line := range lines {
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
		return lines
	}
	data, err := os.ReadFile(path)
	require.NoError(t, err, "missing golden; run with GH_AW_WQ_ORACLE=js -update")
	lines := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	if len(inputs) == 0 {
		lines = nil
	}
	require.Len(t, lines, len(inputs), "golden %s does not match the generated cases; run with GH_AW_WQ_ORACLE=js -update", path)
	return lines
}

// oracleMatches reports whether a Go result line equals an expectation from oracleBatch.
func oracleMatches(expected, actual string) bool {
	if expected == actual {
		return true
	}
	return goldenLine(actual) == expected
}

// oracleResult renders a Go result as an oracle line.
func oracleResult(t *testing.T, value any, err error) string {
	t.Helper()
	var record any
	if err != nil {
		record = map[string]any{"ok": false, "code": ErrorKey(err)}
	} else {
		record = map[string]any{"ok": true, "value": value}
	}
	data, marshalErr := CanonicalValue(record)
	require.NoError(t, marshalErr)
	return string(data)
}

// requireOracle compares each Go result with its expectation, reporting up to 50 mismatches.
func requireOracle(t *testing.T, labels, expected, actual []string) {
	t.Helper()
	require.Len(t, actual, len(expected))
	mismatches := 0
	for index := range expected {
		if oracleMatches(expected[index], actual[index]) {
			continue
		}
		mismatches++
		if mismatches <= 50 {
			label := ""
			if index < len(labels) {
				label = labels[index]
			}
			start := 0
			for start < len(actual[index]) && start < len(expected[index]) && actual[index][start] == expected[index][start] {
				start++
			}
			start = max(0, start-120)
			t.Errorf("case %d (%s) differs at byte %d\n go: …%.400s\n js: …%.400s", index, label, start, actual[index][start:], expected[index][min(start, len(expected[index])):])
		}
	}
	require.Zero(t, mismatches, "%d of %d differential cases differ", mismatches, len(expected))
}
