//go:build !integration

package workflow

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/feature/excludedenv"
	"github.com/stretchr/testify/require"
)

func TestExternalDetectionExcludedEnvPolicy(t *testing.T) {
	for _, otlp := range []bool{false, true} {
		t.Run(fmt.Sprintf("otlp=%t", otlp), func(t *testing.T) {
			// Spare capacity catches an OTLP append that aliases the source slice.
			backing := make([]string, 32)
			copy(backing, []string{"HOST_ONLY", "COPILOT_GITHUB_TOKEN", "HOST_ONLY", "OTEL_EXPORTER_OTLP_HEADERS"})
			before := slices.Clone(backing)
			data := &WorkflowData{
				AI:     "copilot",
				Slices: FeatureSlices{ExcludedEnv: excludedenv.Config{Names: backing[:4]}},
				EngineConfig: &EngineConfig{ID: "copilot", Env: map[string]string{
					"HOST_ONLY":   "static-value",
					"AUTO_SECRET": "${{ secrets.DETECTOR_SECRET }}",
					"AUTO_TOKEN":  "${{ needs.token.outputs.token }}",
					"PUBLIC_ENV":  "public-value",
				}},
			}
			if otlp {
				data.Env = "env:\n  OTEL_EXPORTER_OTLP_ENDPOINT: https://traces.example.com\n"
			}
			detector := buildExternalDetectorWorkflowData(data, "copilot")
			policies := make(map[string][]string)
			for phase, context := range map[string]*WorkflowData{"agent": data, "detection": detector} {
				excluded := ComputeAWFExcludeEnvVarNames(context, []string{"COPILOT_GITHUB_TOKEN"})
				args := BuildAWFArgs(AWFCommandConfig{WorkflowData: context, ExcludeEnvVarNames: excluded})
				for i, arg := range args {
					if arg == "--exclude-env" {
						policies[phase] = append(policies[phase], args[i+1])
					}
				}
				for _, name := range []string{"HOST_ONLY", "COPILOT_GITHUB_TOKEN", "AUTO_SECRET", "AUTO_TOKEN", "OTEL_EXPORTER_OTLP_HEADERS", "ACTIONS_ID_TOKEN_REQUEST_TOKEN"} {
					require.Contains(t, policies[phase], name, phase)
				}
				require.NotContains(t, policies[phase], "PUBLIC_ENV", phase)
				require.Equal(t, otlp, slices.Contains(policies[phase], "OTEL_EXPORTER_OTLP_ENDPOINT"), phase)
				if otlp {
					for _, name := range otlpSandboxExcludedEnvVarNames {
						require.Contains(t, policies[phase], name, phase)
					}
				}
				require.Equal(t, policies[phase], slices.Compact(slices.Clone(policies[phase])), "exclusions must be unique: %s", phase)
			}
			require.ElementsMatch(t, policies["agent"], policies["detection"])
			require.Equal(t, before, backing, "building detection must not modify the source backing array")
			detector.Slices.ExcludedEnv.Names[0] = "DETECTOR_ONLY"
			require.Equal(t, before, backing, "the detector must own its exclusion slice")
		})
	}
}

func TestCompiledExternalDetectionExcludedEnv(t *testing.T) {
	for _, otlp := range []bool{false, true} {
		t.Run(fmt.Sprintf("otlp=%t", otlp), func(t *testing.T) {
			source := `---
on: push
strict: false
engine:
  id: copilot
  env:
    HOST_ONLY: static-value
    AUTO_SECRET: ${{ secrets.DETECTOR_SECRET }}
    PUBLIC_ENV: public-value
excluded-env:
  - HOST_ONLY
  - HOST_ONLY
  - COPILOT_GITHUB_TOKEN
  - OTEL_EXPORTER_OTLP_HEADERS
safe-outputs:
  noop:
`
			if otlp {
				source += "observability:\n  otlp:\n    endpoint: https://traces.example.com\n"
			} else {
				source += "observability:\n  otlp: false\n"
			}
			lock := compileWorkflowAndReadLock(t, source+"---\nInspect the repository.\n")
			for _, job := range []string{"agent", "detection"} {
				section := extractJobSection(lock, job)
				require.NotEmpty(t, section, job)
				require.Contains(t, section, "HOST_ONLY: static-value", job)
				for _, name := range []string{"HOST_ONLY", "COPILOT_GITHUB_TOKEN", "AUTO_SECRET", "OTEL_EXPORTER_OTLP_HEADERS"} {
					require.Equal(t, 1, strings.Count(section, "--exclude-env "+name+" "), "%s: %s", job, name)
				}
				require.NotContains(t, section, "--exclude-env PUBLIC_ENV", job)
				require.Equal(t, otlp, strings.Contains(section, "--exclude-env OTEL_EXPORTER_OTLP_ENDPOINT "), job)
			}
		})
	}
}

func TestCompiledDeprecatedDetectionFlagPreservesExcludedEnv(t *testing.T) {
	for _, otlp := range []bool{false, true} {
		t.Run(fmt.Sprintf("otlp=%t", otlp), func(t *testing.T) {
			source := `---
on: push
engine: copilot
excluded-env: [HOST_ONLY]
safe-outputs:
  noop:
features:
  gh-aw-detection: false
`
			if otlp {
				source += "observability:\n  otlp:\n    endpoint: https://traces.example.com\n"
			} else {
				source += "observability:\n  otlp: false\n"
			}
			lock := compileWorkflowAndReadLock(t, source+"---\nInspect the repository.\n")
			require.Contains(t, extractJobSection(lock, "agent"), "--exclude-env HOST_ONLY ")
			detection := extractJobSection(lock, "detection")
			require.NotEmpty(t, detection)
			require.Contains(t, detection, "--exclude-env COPILOT_GITHUB_TOKEN ")
			require.Contains(t, detection, "--exclude-env HOST_ONLY ")
			for _, name := range otlpSandboxExcludedEnvVarNames {
				require.Equal(t, otlp, strings.Contains(detection, "--exclude-env "+name+" "), name)
			}
		})
	}
}
