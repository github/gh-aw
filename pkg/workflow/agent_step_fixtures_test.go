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

func renderStepSection(name string, steps stepList) (string, error) {
	if len(steps) == 0 {
		return "", nil
	}
	var out strings.Builder
	out.WriteString(name + ":\n")
	for _, step := range steps {
		text, err := ConvertStepToYAML(step)
		if err != nil {
			return "", err
		}
		for line := range strings.SplitAfterSeq(text, "\n") {
			out.WriteString(strings.TrimPrefix(line, "      "))
		}
	}
	return out.String(), nil
}
