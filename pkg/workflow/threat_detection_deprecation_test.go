//go:build !integration

package workflow

import (
	"fmt"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/scanfindings"
	"github.com/github/gh-aw/pkg/testutil"
	"github.com/stretchr/testify/require"
)

func TestDeprecatedDetectionFlagWarning(t *testing.T) {
	for _, batch := range []bool{false, true} {
		for _, flag := range []string{"", "true", "false"} {
			t.Run(fmt.Sprintf("batch=%t/flag=%s", batch, flag), func(t *testing.T) {
				compiler := NewFileCompiler(CompilerOptions{BatchMode: batch})
				data := &WorkflowData{}
				if flag != "" {
					data.Slices.WorkflowPolicy.Features = map[string]any{"gh-aw-detection": flag == "true"}
				}
				output := testutil.CaptureStderr(t, func() {
					require.NoError(t, compiler.validateFeatureConfig(data, "deprecated.md"))
					if batch {
						require.NoError(t, compiler.validateFeatureConfig(data, "another.md"))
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
				if flag == "" {
					baseline = detection
				} else {
					require.Equal(t, baseline, detection, "flag=%s must not change the detection job", flag)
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
