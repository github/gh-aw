package workqueue

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// Differential tests pin Go output in testdata/golden. The protocol goldens
// (replay/, renderPool/) and specs/work-queue/fixtures/ change only with a
// spec change. The rest record current behavior: refresh them with
// `go test ./pkg/workqueue -update` and review the diff.

var update = flag.Bool("update", false, "rewrite goldens and the conformance fixture from the Go implementation")

// goldenInlineBytes bounds a golden line stored verbatim; longer results are
// stored as their SHA-256.
const goldenInlineBytes = 2048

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

// golden is the expectation stored in testdata/golden/<dir>/<name>.jsonl.
// With -update, lines is nil and requireOracle rewrites path.
type golden struct {
	path  string
	lines []string
}

// readGolden returns the golden testdata/golden/<dir>/<name>.jsonl.
func readGolden(t *testing.T, dir, name string, count int) golden {
	t.Helper()
	path := filepath.Join("testdata", "golden", dir, name+".jsonl")
	if *update {
		return golden{path: path}
	}
	data, err := os.ReadFile(path)
	require.NoError(t, err, "missing golden %s (run go test ./pkg/workqueue -update)", path)
	lines := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	if count == 0 {
		lines = nil
	}
	require.Len(t, lines, count, "golden %s does not match the generated cases", path)
	return golden{path: path, lines: lines}
}

// oracleBatch returns the expected result lines (goldenLine form; compare with
// requireOracle) of the inputs of op from testdata/golden/<op>/<name>.jsonl.
func oracleBatch[T any](t *testing.T, op, name string, inputs []T) golden {
	t.Helper()
	return readGolden(t, op, name, len(inputs))
}

// oracleMatches reports whether a Go result line equals an expectation from oracleBatch.
func oracleMatches(expected, actual string) bool {
	if expected == actual {
		return true
	}
	return goldenLine(actual) == expected
}

// errorKey identifies a failure for comparison: the protocol code, else the message.
func errorKey(err error) string {
	if code := ErrorCode(err); code != "" {
		return code
	}
	return err.Error()
}

// oracleResult renders a Go result as a golden line.
func oracleResult(t *testing.T, value any, err error) string {
	t.Helper()
	var record any
	if err != nil {
		record = map[string]any{"ok": false, "code": errorKey(err)}
	} else {
		record = map[string]any{"ok": true, "value": value}
	}
	data, marshalErr := CanonicalValue(record)
	require.NoError(t, marshalErr)
	return string(data)
}

// requireOracle compares each Go result with its expectation, reporting up to
// 50 mismatches. With -update it rewrites the golden from actual instead.
func requireOracle(t *testing.T, labels []string, golden golden, actual []string) {
	t.Helper()
	if *update {
		var buffer strings.Builder
		for _, line := range actual {
			buffer.WriteString(goldenLine(line))
			buffer.WriteByte('\n')
		}
		require.NoError(t, os.MkdirAll(filepath.Dir(golden.path), 0o755))
		require.NoError(t, os.WriteFile(golden.path, []byte(buffer.String()), 0o644))
		return
	}
	expected := golden.lines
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
			t.Errorf("case %d (%s) differs at byte %d\n go: …%.400s\n golden: …%.400s", index, label, start, actual[index][start:], expected[index][min(start, len(expected[index])):])
		}
	}
	require.Zero(t, mismatches, "%d of %d differential cases differ", mismatches, len(expected))
}
