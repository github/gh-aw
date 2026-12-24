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

func TestJobFieldLayout(t *testing.T) {
	var b strings.Builder
	main := &Job{RunsOn: []any{"self-hosted", "linux"}, workflowRunner: true,
		Container: map[string]any{"image": "node:20", "ports": []any{8080}}}
	require.NoError(t, main.writePlacement(&b))
	require.Equal(t, "    runs-on:\n    - self-hosted\n    - linux\n    container:\n      image: node:20\n      ports:\n      - 8080\n", b.String())

	b.Reset()
	custom := &Job{Name: "build"}
	require.NoError(t, extractCustomJobProperties(custom, custom.Name, map[string]any{
		"container":   map[string]any{"image": "node:20"},
		"services":    map[string]any{"db": "postgres"},
		"concurrency": map[string]any{"group": "deploy"},
	}))
	require.NoError(t, custom.writePlacement(&b))
	require.NoError(t, custom.writeLimits(&b))
	require.Equal(t, "    container:\n      image: node:20\n\n    services:\n      db:\n        image: postgres\n\n    concurrency:\n      cancel-in-progress: false\n      group: deploy\n\n", b.String())
}

func TestJobDisplayNameRoundTrip(t *testing.T) {
	for _, name := range []string{"Deploy: production", "Deploy #1", "Deploy\nblue", "1.10"} {
		var b strings.Builder
		job := &Job{Name: "deploy", DisplayName: name}
		require.NoError(t, (&JobManager{}).renderJobWithOrigins(&b, job, nil))
		var got map[string]map[string]any
		require.NoError(t, yaml.Unmarshal([]byte(b.String()), &got))
		require.Equal(t, name, got["deploy"]["name"])
	}
}
