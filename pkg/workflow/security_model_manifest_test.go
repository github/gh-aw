//go:build !integration

package workflow

import (
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/lockmanifest"

	"github.com/stretchr/testify/require"
)

func TestSecurityModelDetectionPolicyManifest(t *testing.T) {
	condition := "${{ inputs.enable_detection }}"
	tests := []struct {
		name   string
		config *SafeOutputsConfig
		mode   string
		expr   string
	}{
		{"not-configured", nil, "disabled", ""},
		{"disabled", &SafeOutputsConfig{}, "disabled", ""},
		{"enabled", &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{}}, "enabled", ""},
		{"no-runnable-engine", &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{EngineDisabled: true}}, "disabled", ""},
		{"custom-detector", &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{EngineDisabled: true, Steps: []any{"scan"}}}, "enabled", ""},
		{"conditional", &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{EnabledExpr: &condition}}, "conditional", condition},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			compiler := NewCompiler()
			var header strings.Builder
			err := compiler.standaloneSteps().generateWorkflowHeader(&header, &WorkflowData{
				SafeOutputs: tc.config,
			}, "hash", "body", headerInventory{}, nil)
			require.NoError(t, err)
			manifest, err := lockmanifest.Extract(header.String())
			require.NoError(t, err)
			require.NotNil(t, manifest)
			require.NotNil(t, manifest.ThreatDetection)
			require.Equal(t, tc.mode, manifest.ThreatDetection.Mode)
			require.Equal(t, tc.expr, manifest.ThreatDetection.Condition)
		})
	}
}
