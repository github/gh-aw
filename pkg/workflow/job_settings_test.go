package workflow

import (
	"strings"
	"testing"

	"github.com/goccy/go-yaml"
	"github.com/stretchr/testify/require"
)

func renderedSetting(t *testing.T, key string, value any) string {
	t.Helper()
	var b strings.Builder
	require.NoError(t, (&Job{}).writeFields(&b, jobField{key, value}))
	return strings.TrimSpace(b.String())
}

func TestJobSettingsRemainValuesUntilRendering(t *testing.T) {
	fields := map[string]any{
		"runs-on":                []any{"self-hosted", "pool #1", "1.10"},
		"environment":            map[string]any{"name": "production: blue", "url": "https://example.com"},
		"container":              "image:1.10",
		"services":               map[string]any{"db": map[string]any{"image": "db:1.10"}},
		"strategy":               map[string]any{"matrix": map[string]any{"version": []any{"1.10"}}},
		"defaults":               map[string]any{"run": map[string]any{"shell": "bash"}},
		"snapshot":               "snapshot #1",
		"concurrency":            "group: blue",
		"cancel-timeout-minutes": uint64(2),
		"timeout-minutes":        "${{ inputs.timeout }}",
	}
	job := &Job{Name: "example"}
	require.NoError(t, extractCustomJobProperties(job, job.Name, fields))
	require.Equal(t, fields["runs-on"], job.RunsOn)
	require.Equal(t, fields["environment"], job.Environment)
	var b strings.Builder
	require.NoError(t, job.writePlacement(&b))
	require.NoError(t, job.writeLimits(&b))
	var got map[string]any
	require.NoError(t, yaml.Unmarshal([]byte(b.String()), &got))
	require.Equal(t, fields, got)
}
