package workqueue

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// Differential tests compare the Go implementation with the output of the
// JavaScript implementation it replaced, frozen in testdata/golden (JavaScript
// baseline in testdata/golden/JS_BASELINE). The goldens are not regenerated: a
// Go change that alters one is a behavior change to review, not a refresh.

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

// readGolden returns the lines of the frozen golden testdata/golden/<dir>/<name>.jsonl.
func readGolden(t *testing.T, dir, name string, count int) []string {
	t.Helper()
	path := filepath.Join("testdata", "golden", dir, name+".jsonl")
	data, err := os.ReadFile(path)
	require.NoError(t, err, "missing golden %s", path)
	lines := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	if count == 0 {
		lines = nil
	}
	require.Len(t, lines, count, "golden %s does not match the generated cases", path)
	return lines
}

// oracleBatch returns the expected result line (goldenLine form; compare with
// requireOracle) of each input of op from testdata/golden/<op>/<name>.jsonl.
func oracleBatch[T any](t *testing.T, op, name string, inputs []T) []string {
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

// oracleResult renders a Go result as a golden line.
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
			t.Errorf("case %d (%s) differs at byte %d\n go: …%.400s\n golden: …%.400s", index, label, start, actual[index][start:], expected[index][min(start, len(expected[index])):])
		}
	}
	require.Zero(t, mismatches, "%d of %d differential cases differ", mismatches, len(expected))
}
