package conditions

import (
	"strings"

	"github.com/github/gh-aw/pkg/logger"
)

var expressionBuilderLog = logger.New("workflow:expression_builder")

func BuildOr(left ConditionNode, right ConditionNode) ConditionNode {
	return &OrNode{Left: left, Right: right}
}

func BuildAnd(left ConditionNode, right ConditionNode) ConditionNode {
	expressionBuilderLog.Print("Building AND condition node")
	return &AndNode{Left: left, Right: right}
}

func BuildPropertyAccess(path string) *PropertyAccessNode {
	return &PropertyAccessNode{PropertyPath: path}
}

func BuildStringLiteral(value string) *StringLiteralNode {
	return &StringLiteralNode{Value: value}
}

func BuildEquals(left ConditionNode, right ConditionNode) *ComparisonNode {
	return BuildComparison(left, "==", right)
}

func BuildNotEquals(left ConditionNode, right ConditionNode) *ComparisonNode {
	return BuildComparison(left, "!=", right)
}

func BuildComparison(left ConditionNode, operator string, right ConditionNode) *ComparisonNode {
	return &ComparisonNode{Left: left, Operator: operator, Right: right}
}

func BuildEventTypeEquals(eventType string) *ComparisonNode {
	return BuildEquals(
		BuildPropertyAccess("github.event_name"),
		BuildStringLiteral(eventType),
	)
}

func RenderCondition(node ConditionNode) string {
	return OptimizeExpression(node).Render()
}

func WrapExpression(expression string) string {
	return "${{ " + strings.TrimSpace(expression) + " }}"
}
