//go:build !integration

package workflow

import (
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/conditions"
)

func TestBuildConditionTree(t *testing.T) {
	tests := []struct {
		name              string
		existingCondition string
		draftCondition    string
		expectedPattern   string
	}{
		{
			name:              "empty existing condition",
			existingCondition: "",
			draftCondition:    "draft_condition",
			expectedPattern:   "draft_condition",
		},
		{
			name:              "both conditions present",
			existingCondition: "existing_condition",
			draftCondition:    "draft_condition",
			expectedPattern:   "(existing_condition) && (draft_condition)",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := BuildConditionTree(tt.existingCondition, tt.draftCondition)
			if rendered := result.Render(); rendered != tt.expectedPattern {
				t.Errorf("Expected '%s', got '%s'", tt.expectedPattern, rendered)
			}
		})
	}
}

func TestBuildReactionConditionForTargetsExcludesPullRequests(t *testing.T) {
	result := BuildReactionConditionForTargets(true, false, true, false)
	rendered := result.Render()

	if strings.Contains(rendered, "github.event_name == 'pull_request'") {
		t.Errorf("Expected pull_request event to be excluded when pull request reactions are disabled, got: %s", rendered)
	}
	if strings.Contains(rendered, "github.event_name == 'pull_request_review_comment'") {
		t.Errorf("Expected pull_request_review_comment event to be excluded when pull request reactions are disabled, got: %s", rendered)
	}
	if strings.Contains(rendered, "github.event_name == 'pull_request_review'") {
		t.Errorf("Expected pull_request_review event to be excluded when pull request reactions are disabled, got: %s", rendered)
	}
	if !strings.Contains(rendered, "github.event_name == 'issues'") {
		t.Errorf("Expected issues event to remain when issue reactions are enabled, got: %s", rendered)
	}
}

func TestBuildReactionConditionExcludesPullRequestReview(t *testing.T) {
	result := BuildReactionConditionForTargets(true, true, true, false)
	rendered := result.Render()

	if strings.Contains(rendered, "github.event_name == 'pull_request_review'") {
		t.Errorf("Expected pull_request_review to be excluded from reaction condition, got: %s", rendered)
	}
	if !strings.Contains(rendered, "github.event_name == 'issues'") {
		t.Errorf("Expected issues event to remain in reaction condition, got: %s", rendered)
	}
	if !strings.Contains(rendered, "github.event_name == 'pull_request' && github.event.pull_request.head.repo.id == github.repository_id") {
		t.Errorf("Expected pull_request with fork guard to remain in reaction condition, got: %s", rendered)
	}
	if !strings.Contains(rendered, "github.event_name == 'discussion'") {
		t.Errorf("Expected discussion event to remain in reaction condition, got: %s", rendered)
	}
}

func TestBuildStatusCommentConditionExcludesPullRequestReview(t *testing.T) {
	result := BuildStatusCommentCondition(true, true, true, false)
	rendered := result.Render()

	if strings.Contains(rendered, "github.event_name == 'pull_request_review'") {
		t.Errorf("Expected pull_request_review to be excluded from status comment condition, got: %s", rendered)
	}
	if !strings.Contains(rendered, "github.event_name == 'issues'") {
		t.Errorf("Expected issues event to remain in status comment condition, got: %s", rendered)
	}
	if !strings.Contains(rendered, "github.event_name == 'pull_request' && github.event.pull_request.head.repo.id == github.repository_id") {
		t.Errorf("Expected pull_request with fork guard to remain in status comment condition, got: %s", rendered)
	}
	if !strings.Contains(rendered, "github.event_name == 'discussion'") {
		t.Errorf("Expected discussion event to remain in status comment condition, got: %s", rendered)
	}
}

func TestBuildStatusCommentConditionExcludesPullRequestReviewWhenPullRequestsDisabled(t *testing.T) {
	result := BuildStatusCommentCondition(true, false, true, false)
	rendered := result.Render()

	if strings.Contains(rendered, "github.event_name == 'pull_request_review'") {
		t.Errorf("Expected pull_request_review event to be excluded when includePullRequests is false, got: %s", rendered)
	}
}

func TestBuildReactionConditionForTargetsIncludesWorkflowDispatchForCentralized(t *testing.T) {
	result := BuildReactionConditionForTargets(true, false, true, true)
	rendered := result.Render()

	if !strings.Contains(rendered, "github.event_name == 'workflow_dispatch'") {
		t.Errorf("Expected workflow_dispatch branch for centralized reaction condition, got: %s", rendered)
	}
	if !strings.Contains(rendered, "fromJSON(github.event.inputs.aw_context || '{}').event_type == 'issue_comment'") {
		t.Errorf("Expected aw_context source event condition for issue_comment, got: %s", rendered)
	}
	if strings.Contains(rendered, "fromJSON(github.event.inputs.aw_context || '{}').event_type == 'pull_request'") {
		t.Errorf("Did not expect pull_request aw_context condition when includePullRequests is false, got: %s", rendered)
	}
}

func TestBuildStatusCommentConditionIncludesWorkflowDispatchForCentralized(t *testing.T) {
	result := BuildStatusCommentCondition(true, true, true, true)
	rendered := result.Render()

	if !strings.Contains(rendered, "github.event_name == 'workflow_dispatch'") {
		t.Errorf("Expected workflow_dispatch branch for centralized status-comment condition, got: %s", rendered)
	}
	if strings.Contains(rendered, "fromJSON(github.event.inputs.aw_context || '{}').event_type == 'pull_request_review'") {
		t.Errorf("Expected aw_context pull_request_review source event condition to be excluded, got: %s", rendered)
	}
}

func TestBuildReactionConditionForTargetsNoTargetsReturnsFalse(t *testing.T) {
	result := BuildReactionConditionForTargets(false, false, false, false)
	rendered := RenderCondition(result)

	if rendered != "false" {
		t.Errorf("Expected false condition when all reaction targets are disabled, got: %s", rendered)
	}
}

func TestBuildStatusCommentConditionNoTargetsReturnsFalseWithDispatch(t *testing.T) {
	result := BuildStatusCommentCondition(false, false, false, true)
	rendered := RenderCondition(result)

	if rendered != "false" {
		t.Errorf("Expected false condition when all status-comment targets are disabled, got: %s", rendered)
	}
}

// TestHelperFunctions tests the helper functions for building expressions
func TestHelperFunctions(t *testing.T) {
	t.Run("BuildPropertyAccess", func(t *testing.T) {
		node := BuildPropertyAccess("github.event.action")
		expected := "github.event.action"
		if result := node.Render(); result != expected {
			t.Errorf("Expected '%s', got '%s'", expected, result)
		}
	})

	t.Run("BuildStringLiteral", func(t *testing.T) {
		node := BuildStringLiteral("opened")
		expected := "'opened'"
		if result := node.Render(); result != expected {
			t.Errorf("Expected '%s', got '%s'", expected, result)
		}
	})

	t.Run("BuildBooleanLiteral", func(t *testing.T) {
		node := BuildBooleanLiteral(true)
		expected := "true"
		if result := node.Render(); result != expected {
			t.Errorf("Expected '%s', got '%s'", expected, result)
		}
	})

	t.Run("BuildEquals", func(t *testing.T) {
		node := BuildEquals(
			BuildPropertyAccess("github.event.action"),
			BuildStringLiteral("opened"),
		)
		expected := "github.event.action == 'opened'"
		if result := node.Render(); result != expected {
			t.Errorf("Expected '%s', got '%s'", expected, result)
		}
	})

	t.Run("BuildFunctionCall", func(t *testing.T) {
		node := BuildFunctionCall("startsWith",
			BuildPropertyAccess("github.ref"),
			BuildStringLiteral("refs/heads/"),
		)
		expected := "startsWith(github.ref, 'refs/heads/')"
		if result := node.Render(); result != expected {
			t.Errorf("Expected '%s', got '%s'", expected, result)
		}
	})

}

// TestConvenienceHelpers tests the convenience helper functions
func TestConvenienceHelpers(t *testing.T) {
	t.Run("BuildEventTypeEquals", func(t *testing.T) {
		node := BuildEventTypeEquals("push")
		expected := "github.event_name == 'push'"
		if result := node.Render(); result != expected {
			t.Errorf("Expected '%s', got '%s'", expected, result)
		}
	})

}

// TestRealWorldExpressionPatterns tests common expression patterns used in GitHub Actions
func TestRealWorldExpressionPatterns(t *testing.T) {
	tests := []struct {
		name       string
		expression conditions.ConditionNode
		expected   string
	}{
		{
			name: "run on main branch only",
			expression: BuildEquals(
				BuildPropertyAccess("github.ref"),
				BuildStringLiteral("refs/heads/main"),
			),
			expected: "github.ref == 'refs/heads/main'",
		},
		{
			name: "skip draft PRs",
			expression: &conditions.AndNode{
				Left: BuildEventTypeEquals("pull_request"),
				Right: &conditions.NotNode{
					Child: BuildPropertyAccess("github.event.pull_request.draft"),
				},
			},
			// ComparisonNode is not wrapped in AND; NotNode is wrapped (YAML ! safety)
			expected: "github.event_name == 'pull_request' && (!(github.event.pull_request.draft))",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if result := tt.expression.Render(); result != tt.expected {
				t.Errorf("Expected '%s', got '%s'", tt.expected, result)
			}
		})
	}
}

// TestHelperFunctionsForMultiline tests the new helper functions
func TestHelperFunctionsForMultiline(t *testing.T) {
	t.Run("BuildDisjunction with multiline", func(t *testing.T) {
		term1 := &conditions.ExpressionNode{Expression: "github.event_name == 'issues'", Description: "Handle issue events"}
		term2 := &conditions.ExpressionNode{Expression: "github.event_name == 'pull_request'", Description: "Handle PR events"}

		disjunction := BuildDisjunction(true, term1, term2)

		if !disjunction.Multiline {
			t.Error("Expected Multiline to be true")
		}

		expected := "# Handle issue events\ngithub.event_name == 'issues' ||\n# Handle PR events\ngithub.event_name == 'pull_request'"
		if result := disjunction.Render(); result != expected {
			t.Errorf("Expected '%s', got '%s'", expected, result)
		}
	})

	t.Run("BuildDisjunction with single term", func(t *testing.T) {
		term := &conditions.ExpressionNode{Expression: "github.event_name == 'issues'", Description: "Handle issue events"}

		// Test with multiline=false
		disjunctionSingle := BuildDisjunction(false, term)
		expected := "github.event_name == 'issues'"
		if result := disjunctionSingle.Render(); result != expected {
			t.Errorf("Expected '%s', got '%s'", expected, result)
		}

		// Test with multiline=true - should still render as single term without OR
		disjunctionMulti := BuildDisjunction(true, term)
		if result := disjunctionMulti.Render(); result != expected {
			t.Errorf("Expected '%s', got '%s'", expected, result)
		}
	})
}

func TestBuildNotFromFork(t *testing.T) {
	result := BuildNotFromFork()
	rendered := result.Render()

	expected := "github.event.pull_request.head.repo.id == github.repository_id"
	if rendered != expected {
		t.Errorf("Expected '%s', got '%s'", expected, rendered)
	}
}
