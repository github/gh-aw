//go:build !integration

package workflow

import (
	"testing"

	"github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/stretchr/testify/assert"
)

func TestRealWorld_ForkCheckNotOptimized(t *testing.T) {
	// github.event.pull_request.head.repo.id == github.repository_id
	// Must remain unchanged (no literals, no duplicates).
	forkCheck := BuildNotFromFork()
	result := conditions.OptimizeExpression(forkCheck)
	assert.Equal(t, forkCheck.Render(), result.Render(), "fork check should be preserved unchanged")
}

// ---------------------------------------------------------------------------
// RenderCondition helper
// ---------------------------------------------------------------------------

func TestRenderCondition_SimplifiesIdentity(t *testing.T) {
	// RenderCondition must apply the optimizer – A && true → A
	a := &conditions.ExpressionNode{Expression: "github.event_name == 'issues'"}
	result := RenderCondition(BuildAnd(a, BuildBooleanLiteral(true)))
	assert.Equal(t, "github.event_name == 'issues'", result, "RenderCondition should simplify A && true → A")
}

func TestRenderCondition_PreservesStatusFunc(t *testing.T) {
	always := BuildFunctionCall("always")
	condition := &conditions.ExpressionNode{Expression: "steps.run.outcome == 'success'"}
	result := RenderCondition(BuildAnd(always, condition))
	assert.Contains(t, result, "always()", "RenderCondition must preserve status functions")
}

// ---------------------------------------------------------------------------
// Real-world rendered pattern improvements
// ---------------------------------------------------------------------------

func TestRealWorld_AlwaysWithConditionRenderedCleanly(t *testing.T) {
	// always() && X should render WITHOUT extra parens around always()
	always := BuildFunctionCall("always")
	guard := BuildComparison(BuildPropertyAccess("steps.guard.outputs.run"), "==", BuildStringLiteral("true"))
	result := RenderCondition(BuildAnd(always, guard))
	assert.Equal(t, "always() && steps.guard.outputs.run == 'true'", result, "always() && X should render without extra parens")
}

func TestRealWorld_CancelledWithConditionRenderedCleanly(t *testing.T) {
	// !cancelled() && X: NotNode is wrapped in parens as AND operand to avoid YAML ! tag issue.
	notCancelled := &conditions.NotNode{Child: BuildFunctionCall("cancelled")}
	skipped := BuildComparison(BuildPropertyAccess("needs.agent.result"), "!=", BuildStringLiteral("skipped"))
	result := RenderCondition(BuildAnd(notCancelled, skipped))
	assert.Equal(t, "(!cancelled()) && needs.agent.result != 'skipped'", result, "!cancelled() wrapped in AND for YAML safety")
}

func TestRealWorld_NestedAndFlatRendering(t *testing.T) {
	// (!cancelled()) && (A != B) && (C == D) should flatten to: (!cancelled()) && A != B && C == D
	notCancelled := &conditions.NotNode{Child: BuildFunctionCall("cancelled")}
	agentNotSkipped := BuildComparison(BuildPropertyAccess("needs.agent.result"), "!=", BuildStringLiteral("skipped"))
	detectionSuccess := BuildComparison(BuildPropertyAccess("needs.agent.outputs.detection_success"), "==", BuildStringLiteral("true"))
	node := BuildAnd(BuildAnd(notCancelled, agentNotSkipped), detectionSuccess)
	result := RenderCondition(node)
	assert.Equal(t, "(!cancelled()) && needs.agent.result != 'skipped' && needs.agent.outputs.detection_success == 'true'", result)
}
