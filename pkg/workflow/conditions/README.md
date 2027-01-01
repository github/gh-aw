# Workflow Conditions

This package builds, renders, parses, simplifies, and validates GitHub Actions
expressions used by workflow compilation.

## Public API

`ConditionNode` and its implementations represent expression trees. Rendering
preserves operator precedence and escapes single quotes in string literals.
`ParseExpression` parses logical operators into condition nodes;
`OptimizeExpression` applies bounded boolean simplifications while preserving
status-check calls. Helpers also remove expression wrappers, split long
expressions, and escape YAML values.

`ValidateBalancedBraces` and `ValidateExpressionSyntax` check expression
structure. `ValidateExpressionSafety` separately checks Markdown expressions
against allowed expressions, references, and patterns; valid syntax alone does
not imply an expression is safe. It rejects multiline expressions and
dangerous JavaScript property names. `ValidateTopLevelEnvExpressions` rejects
references to contexts unavailable in workflow-level environment variables.
