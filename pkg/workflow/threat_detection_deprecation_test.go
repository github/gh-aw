//go:build !integration

package workflow

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/scanfindings"
	"github.com/github/gh-aw/pkg/testutil"
	"github.com/goccy/go-yaml"
	"github.com/stretchr/testify/require"
)

func TestDeprecatedDetectionFlagWarning(t *testing.T) {
	for _, batch := range []bool{false, true} {
		for _, flag := range []string{"", "true", "false"} {
			t.Run(fmt.Sprintf("batch=%t/flag=%s", batch, flag), func(t *testing.T) {
				compiler := NewFileCompiler(CompilerOptions{BatchMode: batch})
				data := &WorkflowData{}
				if flag != "" {
					data.WorkflowPolicy.Features = map[string]any{"gh-aw-detection": flag == "true"}
				}
				output := testutil.CaptureStderr(t, func() {
					_, err := compiler.standaloneSteps().validateFeatureConfig(data, "deprecated.md")
					require.NoError(t, err)
					if batch {
						_, err = compiler.standaloneSteps().validateFeatureConfig(data, "another.md")
						require.NoError(t, err)
					}
				})
				if flag == "" {
					require.Empty(t, output)
					require.Zero(t, compiler.BatchReport().WarningCount)
					require.Empty(t, compiler.BatchReport().FeatureUsage)
					require.Zero(t, compiler.BatchReport().LowSeverityWarnings)
				} else {
					require.Equal(t, compiler.BatchReport().WarningCount, compiler.BatchReport().LowSeverityWarnings)
					for _, diagnostic := range compiler.BatchReport().Diagnostics {
						require.Equal(t, scanfindings.SeverityLow, diagnostic.Severity)
						require.Equal(t, DetectionFlagDeprecationWarning, diagnostic.Message)
					}
					if batch {
						require.Empty(t, output)
						require.Equal(t, 2, compiler.BatchReport().FeatureUsage[DetectionFlagDeprecationWarning])
						require.Equal(t, 2, compiler.BatchReport().WarningCount)
					} else {
						require.Contains(t, output, DetectionFlagDeprecationWarning)
						require.Empty(t, compiler.BatchReport().FeatureUsage)
						require.Equal(t, 1, compiler.BatchReport().WarningCount)
					}
				}
				require.Zero(t, compiler.BatchReport().ExperimentalWarnings)
				compiler.ResetWarningCount()
				require.Zero(t, compiler.BatchReport().LowSeverityWarnings)
			})
		}
	}
}

func TestDeprecatedDetectionFlagCompilation(t *testing.T) {
	for _, detectionConfig := range []string{"", "  threat-detection: false\n", "  threat-detection:\n    enabled: false\n", "  threat-detection:\n    engine: false\n    steps:\n      - run: echo custom-check\n"} {
		t.Run(detectionConfig, func(t *testing.T) {
			var baseline string
			var baselineWorkflow map[string]any
			for _, flag := range []string{"", "true", "false"} {
				source := "---\non: push\nengine: copilot\nsafe-outputs:\n  noop:\n" + detectionConfig
				if flag != "" {
					source += "features:\n  gh-aw-detection: " + flag + "\n"
				}
				var compiled string
				stderr := testutil.CaptureStderr(t, func() {
					compiled = compileWorkflowAndReadLock(t, source+"---\nInspect the repository.\n")
				})
				require.Equal(t, flag != "", strings.Contains(stderr, "features.gh-aw-detection is deprecated and ignored"))
				detection := extractJobSection(compiled, "detection")
				workflow := normalizeDeprecatedDetectionLock(t, compiled)
				if flag == "" {
					baseline = detection
					baselineWorkflow = workflow
				} else {
					require.Equal(t, baseline, detection, "flag=%s must not change the detection job", flag)
					require.Equal(t, baselineWorkflow, workflow, "flag=%s must not change any generated job or workflow policy", flag)
				}
				if strings.Contains(detectionConfig, "threat-detection: false") || strings.Contains(detectionConfig, "enabled: false") {
					require.Empty(t, detection)
					continue
				}
				require.Contains(t, detection, "id: detection_guard")
				require.Contains(t, detection, "run_detection=false")
				require.Contains(t, detection, "steps.detection_guard.outputs.run_detection")
				if strings.Contains(detectionConfig, "engine: false") {
					require.Contains(t, detection, "echo custom-check")
					require.NotContains(t, detection, "stage_threat_detection_runtime.cjs")
				} else {
					require.Contains(t, detection, "stage_threat_detection_runtime.cjs")
					require.Contains(t, detection, "detection_result.json")
					require.NotContains(t, detection, "parse_threat_detection_results.cjs")
				}
			}
		})
	}
}

// Compare executable YAML while retaining every field except the deprecated
// feature's metadata and the frontmatter-derived portion of source identifiers.
// Prompt/body hashes and all other feature metadata remain part of the comparison.
func normalizeDeprecatedDetectionLock(t *testing.T, compiled string) map[string]any {
	t.Helper()
	var workflow map[string]any
	require.NoError(t, yaml.Unmarshal([]byte(compiled), &workflow))
	var visit func(any)
	visit = func(value any) {
		switch node := value.(type) {
		case map[string]any:
			if env, ok := node["env"].(map[string]any); ok {
				if raw, exists := env["GH_AW_INFO_FEATURES"]; exists {
					var features map[string]any
					require.NoError(t, json.Unmarshal([]byte(raw.(string)), &features))
					delete(features, "gh-aw-detection")
					if len(features) == 0 {
						delete(env, "GH_AW_INFO_FEATURES")
					} else {
						env["GH_AW_INFO_FEATURES"] = features
					}
				}
				for _, key := range []string{"GH_AW_ADMISSION_WORKFLOW_HASH", "GH_AW_HARNESS_VERSION", "GH_AW_ROUTING_GENERATION"} {
					if raw, exists := env[key]; exists {
						text := raw.(string)
						require.Regexp(t, `^[a-f0-9]{64}:[a-f0-9]{64}$`, text)
						env[key] = regexp.MustCompile(`^[a-f0-9]{64}:`).ReplaceAllString(text, "<frontmatter>:")
					}
				}
			}
			for _, child := range node {
				visit(child)
			}
		case []any:
			for _, child := range node {
				visit(child)
			}
		}
	}
	visit(workflow)
	return workflow
}
