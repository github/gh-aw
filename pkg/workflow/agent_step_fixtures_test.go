package workflow

import (
	"strings"
	"testing"

	"github.com/goccy/go-yaml"
	"github.com/stretchr/testify/require"
)

func testSteps(t testing.TB, text string) stepList {
	t.Helper()
	if text == "" {
		return nil
	}
	if strings.HasPrefix(text, "run:") {
		text = "- " + text
	}
	var steps stepList
	if strings.HasPrefix(strings.TrimSpace(text), "-") {
		require.NoError(t, yaml.Unmarshal([]byte(text), &steps))
		return steps
	}
	var doc map[string]stepList
	require.NoError(t, yaml.Unmarshal([]byte(text), &doc))
	require.Len(t, doc, 1)
	for _, list := range doc {
		steps = list
	}
	return steps
}

func testSection(t testing.TB, name string, steps stepList) string {
	t.Helper()
	text, err := renderStepSection(name, steps)
	require.NoError(t, err)
	return text
}
