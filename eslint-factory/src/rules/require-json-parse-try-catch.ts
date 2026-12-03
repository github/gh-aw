import { AST_NODE_TYPES, ESLintUtils, TSESTree } from "@typescript-eslint/utils";
import { buildTryCatchSuggestion, findEnclosingStatement, isDeferredCallback, SAFE_WRAPPABLE_STATEMENT_TYPES } from "./try-catch-rule-utils";

const createRule = ESLintUtils.RuleCreator(name => `https://github.com/github/gh-aw/tree/main/eslint-factory#${name}`);

// Statement node types that can be directly wrapped in a try/catch block.
const WRAPPABLE_STATEMENT_TYPES = new Set<AST_NODE_TYPES>([...SAFE_WRAPPABLE_STATEMENT_TYPES, AST_NODE_TYPES.VariableDeclaration, AST_NODE_TYPES.ThrowStatement]);

export const requireJsonParseTryCatchRule = createRule({
  name: "require-json-parse-try-catch",
  meta: {
    type: "problem",
    hasSuggestions: true,
    docs: {
      description: "Require JSON.parse calls in actions/setup/js scripts to be wrapped in try/catch",
    },
    schema: [],
    messages: {
      requireTryCatch: "Wrap JSON.parse({{arg}}) in try/catch to avoid uncaught runtime failures in actions/setup/js.",
      useHelper: "Wrap in try { ... } catch { ... }. For JSONL or possibly-malformed JSON, prefer the established safe-parse helpers: parseJsonWithRepair (collect_ndjson_output.cjs) or parseJsonlContent (jsonl_helpers.cjs).",
    },
  },
  defaultOptions: [],
  create(context) {
    const sourceCode = context.sourceCode;

    function isInsideTryBlock(node: TSESTree.Node): boolean {
      const ancestors = sourceCode.getAncestors(node);
      // Walk from innermost ancestor outward. If we cross a deferred function boundary
      // (e.g., a .then/.on/setTimeout callback), a try statement further out does NOT
      // protect the node — the callback runs after the try has already returned.
      let crossedDeferredBoundary = false;

      for (let i = ancestors.length - 1; i >= 0; i--) {
        const ancestor = ancestors[i];

        if (isDeferredCallback(ancestor)) {
          crossedDeferredBoundary = true;
        }

        if (ancestor.type === "TryStatement" && !crossedDeferredBoundary && ancestor.handler != null) {
          const block = ancestor.block;
          if (node.range[0] >= block.range[0] && node.range[1] <= block.range[1]) {
            return true;
          }
        }
      }

      return false;
    }

    function canSuggestWrapStatement(stmt: TSESTree.Statement): boolean {
      if (stmt.type !== AST_NODE_TYPES.VariableDeclaration) {
        return true;
      }

      const parent = stmt.parent;
      const isStandaloneVariableDeclaration =
        parent != null &&
        ((parent.type === AST_NODE_TYPES.Program && parent.body.includes(stmt)) ||
          (parent.type === AST_NODE_TYPES.BlockStatement && parent.body.includes(stmt)) ||
          (parent.type === AST_NODE_TYPES.SwitchCase && parent.consequent.includes(stmt)));
      if (!isStandaloneVariableDeclaration) {
        return false;
      }

      if (stmt.kind === "var") {
        return true;
      }

      const statementRange = stmt.range;
      if (!statementRange) return false;
      const [statementStart, statementEnd] = statementRange;

      const hasReferenceOutsideStatement = sourceCode.getDeclaredVariables(stmt).some(variable =>
        variable.references.some(reference => {
          const referenceRange = reference.identifier.range;
          return referenceRange == null || referenceRange[0] < statementStart || referenceRange[1] > statementEnd;
        })
      );

      return !hasReferenceOutsideStatement;
    }

    return {
      CallExpression(node) {
        if (node.callee.type !== "MemberExpression") {
          return;
        }

        if (node.callee.object.type !== "Identifier") {
          return;
        }

        if (node.callee.object.name !== "JSON") {
          return;
        }

        // Accept both direct property access (JSON.parse) and computed string-literal
        // access (JSON["parse"]). Aliased (const p = JSON.parse; p(raw)) and
        // destructured (const { parse } = JSON; parse(raw)) bindings are intentionally
        // out of scope: tracking them reliably requires full scope analysis and is
        // disproportionate to the current risk surface.
        const property = node.callee.property;
        const isParseProperty = (property.type === "Identifier" && property.name === "parse") || (property.type === "Literal" && property.value === "parse");

        if (!isParseProperty) {
          return;
        }

        if (!isInsideTryBlock(node)) {
          const argText = node.arguments.length > 0 ? sourceCode.getText(node.arguments[0]) : "";

          const stmt = findEnclosingStatement(sourceCode, node, WRAPPABLE_STATEMENT_TYPES);

          context.report({
            node,
            messageId: "requireTryCatch",
            data: { arg: argText },
            suggest:
              stmt && canSuggestWrapStatement(stmt)
                ? [
                    {
                      messageId: "useHelper",
                      fix(fixer) {
                        const stmtText = sourceCode.getText(stmt);
                        // ESLint always sets loc on parsed nodes; the optional chain guards
                        // against hypothetical missing loc. loc.start.line is 1-based, so
                        // subtract 1 for the 0-based lines array index.
                        const startLine = stmt.loc?.start.line;
                        const stmtLine = startLine !== undefined ? (sourceCode.lines[startLine - 1] ?? "") : "";
                        const indent = stmtLine.match(/^(\s*)/)?.[1] ?? "";
                        return fixer.replaceText(
                          stmt,
                          buildTryCatchSuggestion(stmtText, {
                            indent,
                            todoComment: "TODO: handle parse failure for this code path.",
                            errorPrefix: "Failed to parse JSON: ",
                          })
                        );
                      },
                    },
                  ]
                : [],
          });
        }
      },
    };
  },
});
