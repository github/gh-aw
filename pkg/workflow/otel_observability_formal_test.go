package workflow

import (
	"testing"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/feature/observability"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func resolveTestObservability(t *testing.T, data *WorkflowData, frontmatter map[string]any) *WorkflowData {
	t.Helper()
	if data == nil {
		data = &WorkflowData{}
	}
	resolvedObservability, resolveErr := resolveObservability(frontmatter, nil)
	require.NoError(t, resolveErr)
	data.Observability = resolvedObservability
	return data
}

func TestFormal_ServiceNameFormation(t *testing.T) {
	assert.Equal(t, "gh-aw", otelServiceName(nil))
	assert.Equal(t, "gh-aw.repo-triage-weekly", otelServiceName(&WorkflowData{WorkflowID: "repo-triage-weekly", DisplayName: "Sample Name"}))
	assert.Equal(t, "gh-aw.repo-triage-weekly", otelServiceName(&WorkflowData{WorkflowID: "Repo Triage/Weekly", DisplayName: "Sample Name"}))
	assert.Equal(t, "gh-aw.workflow-name", otelServiceName(&WorkflowData{DisplayName: "Workflow Name"}))
}

func TestFormal_MirrorPathConstant(t *testing.T) {
	assert.Equal(t, "/tmp/gh-aw/otel.jsonl", constants.TmpGhAwDirSlash+constants.OtelJsonlFilename.String())
	assert.Equal(t, "/tmp/gh-aw/otel-metrics.jsonl", constants.TmpGhAwDirSlash+constants.OtelMetricsJsonlFilename.String())
}

func TestFormal_InvalidIfMissingFallsBackToDefault(t *testing.T) {
	for _, mode := range []string{"fail", "silent", "skip", "abort"} {
		assert.Empty(t, observability.NormalizeIfMissingMode(mode))
	}

	_, resolveErr := resolveObservability(map[string]any{
		"observability": map[string]any{
			"otlp": map[string]any{
				"endpoint":   "https://traces.example.com:4317",
				"if-missing": "fail",
			},
		},
	}, nil)
	require.Error(t, resolveErr)

	workflowData := &WorkflowData{
		Observability: observability.Resolved{
			State:              observability.StateConfigured,
			Endpoints:          []observability.ResolvedEndpoint{{URL: "https://traces.example.com:4317"}},
			EffectiveIfMissing: "fail",
		},
	}
	(&Compiler{}).injectOTLPConfig(workflowData)
	assert.NotContains(t, workflowData.Env.YAML, "GH_AW_OTLP_IF_MISSING")

	validWorkflowData := resolveTestObservability(t, nil, map[string]any{
		"observability": map[string]any{
			"otlp": map[string]any{
				"endpoint":   "https://traces.example.com:4317",
				"if-missing": "warn",
			},
		},
	})
	(&Compiler{}).injectOTLPConfig(validWorkflowData)
	assert.Contains(t, validWorkflowData.Env.YAML, "GH_AW_OTLP_IF_MISSING")
	assert.Contains(t, validWorkflowData.Env.YAML, "warn")
}

// P16 — SecretRefResourceAttributeRejected
// validateOTLPResourceAttributes must reject any resource-attribute value that
// references secrets.* or vars.* and must accept literal string values and nil
// workflow data without error.
func TestFormal_SecretRefResourceAttributeRejected(t *testing.T) {
	// Nil workflow data is safe — no attributes to reject.
	require.NoError(t, validateOTLPResourceAttributes(nil))

	// Literal string values are accepted.
	literalData := resolveTestObservability(t, nil, map[string]any{
		"observability": map[string]any{
			"otlp": map[string]any{
				"resource-attributes": map[string]any{
					"deployment.environment": "production",
					"team.name":              "platform",
				},
			},
		},
	})
	require.NoError(t, validateOTLPResourceAttributes(literalData))

	// References to secrets.* must be rejected.
	secretsData := resolveTestObservability(t, nil, map[string]any{
		"observability": map[string]any{
			"otlp": map[string]any{
				"resource-attributes": map[string]any{
					"auth.token": "${{ secrets.MY_TOKEN }}",
				},
			},
		},
	})
	require.Error(t, validateOTLPResourceAttributes(secretsData))

	// References to vars.* must also be rejected.
	varsData := resolveTestObservability(t, nil, map[string]any{
		"observability": map[string]any{
			"otlp": map[string]any{
				"resource-attributes": map[string]any{
					"config.value": "${{ vars.SOME_VAR }}",
				},
			},
		},
	})
	require.Error(t, validateOTLPResourceAttributes(varsData))
}

// P20 — MetricResourceCardinalityBound
// High-cardinality per-run/per-user identifiers (gh-aw.run.id, gh-aw.run.uuid,
// user.id, session.id, trace.id, job.id, span.id, git.commit.sha, pr.number,
// issue.number, actor.id, url, conversation.id) must be excluded from default
// metric dimensions to prevent unbounded label growth. Stable, bounded
// attributes such as service.name and gh-aw.workflow.name must be allowed.
//
// Pending: no production metric-cardinality filter exists in pkg/workflow yet.
// Wire this predicate to the real filter once
// https://github.com/github/gh-aw/issues is addressed.
// See also specs/otel-observability-spec.md §metric-cardinality and ADR-49809.
func TestFormal_MetricResourceCardinalityBound(t *testing.T) {
	t.Skip("pending: no production metricAttributeRegistry implementation in pkg/workflow; " +
		"replace t.Skip with assertions against the real filter once it lands")
}

// P21 — InstrumentationScopeNaming
// The core instrumentation scope must be "gh-aw" and the MCP gateway scope
// must be "gh-aw-mcpg". The two scopes must be distinct so traces from each
// component can be filtered independently.
//
// Pending: no production instrumentation-scope resolver exists in pkg/workflow yet.
// Wire this predicate to the real resolver once it is implemented.
// See specs/otel-observability-spec.md §instrumentation-scope and ADR-49809.
func TestFormal_InstrumentationScopeNaming(t *testing.T) {
	t.Skip("pending: no production instrumentationScopeResolver implementation in pkg/workflow; " +
		"replace t.Skip with assertions against the real resolver once it lands")
}
