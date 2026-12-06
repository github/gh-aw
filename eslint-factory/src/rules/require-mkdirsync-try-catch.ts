import { AST_NODE_TYPES, ASTUtils, ESLintUtils, TSESLint, TSESTree } from "@typescript-eslint/utils";
import { buildTryCatchSuggestion, createFsSyncMethodResolver, findEnclosingStatement, isInsideTryBlock } from "./try-catch-rule-utils";

const createRule = ESLintUtils.RuleCreator(name => `https://github.com/github/gh-aw/tree/main/eslint-factory#${name}`);

const FS_SYNC_METHODS = new Set(["mkdirSync"]);

function isKnownNonRecursive(node: TSESTree.CallExpression, sourceCode: TSESLint.SourceCode): boolean {
  const isUndefined = (value: TSESTree.Node) => value.type === AST_NODE_TYPES.Identifier && value.name === "undefined" && !ASTUtils.findVariable(sourceCode.getScope(value), value)?.defs.length;
  if (node.arguments.some(arg => arg.type === AST_NODE_TYPES.SpreadElement)) return false;
  const options = node.arguments[1];
  if (!options) return true;
  if (options.type === AST_NODE_TYPES.Literal) return typeof options.value === "number" || typeof options.value === "string" || options.value === null;
  if (isUndefined(options)) return true;
  if (options.type !== AST_NODE_TYPES.ObjectExpression) return false;

  for (const property of options.properties) {
    if (property.type === AST_NODE_TYPES.SpreadElement || (property.computed && !(property.key.type === AST_NODE_TYPES.Literal && typeof property.key.value === "string"))) return false;
    const name = property.key.type === AST_NODE_TYPES.Identifier ? property.key.name : property.key.type === AST_NODE_TYPES.Literal ? property.key.value : null;
    // In object literals, __proto__ sets the prototype and can inherit recursive: true.
    if (name === "__proto__") return false;
    if (
      name === "recursive" &&
      (property.kind !== "init" || !(isUndefined(property.value) || (property.value.type === AST_NODE_TYPES.Literal && (property.value.value === false || property.value.value === 0 || property.value.value === null))))
    )
      return false;
  }
  return true;
}

export const requireMkdirSyncTryCatchRule = createRule({
  name: "require-mkdirsync-try-catch",
  meta: {
    type: "problem",
    hasSuggestions: true,
    docs: {
      description:
        "Require fs.mkdirSync calls in actions/setup/js scripts to be wrapped in try/catch. " +
        "mkdirSync throws synchronously on permission errors, invalid paths, or unexpected filesystem state; " +
        "without a call-site try/catch, the entrypoint-level catch produces a generic engine-level stack instead of a specific message that preserves the error as `{ cause }`.",
    },
    schema: [],
    messages: {
      requireTryCatch:
        "Wrap fs.mkdirSync({{arg}}) in try/catch — mkdirSync throws on permission denied, invalid path, or filesystem errors; without a call-site try/catch, you lose the original error context and get a generic engine-level stack instead of a specific message with `{ cause }`.",
      requireTryCatchNonRecursive:
        "Wrap fs.mkdirSync({{arg}}) in try/catch — non-recursive mkdirSync throws EEXIST when the directory exists; inspect err.code and handle filesystem errors while preserving the original error as `{ cause }`.",
      wrapInTryCatch: "Wrap in try { ... } catch { ... } and re-throw with { cause: err } to preserve context.",
    },
  },
  defaultOptions: [],
  create(context) {
    const sourceCode = context.sourceCode;
    const resolveFsSyncMethod = createFsSyncMethodResolver(sourceCode, FS_SYNC_METHODS, { allowUnboundFsIdentifier: true });

    return {
      CallExpression(node) {
        const methodName = resolveFsSyncMethod(node);
        if (methodName !== "mkdirSync") return;
        if (isInsideTryBlock(sourceCode, node, { functionDeclarationBoundary: true })) return;

        const argText = node.arguments.length > 0 ? sourceCode.getText(node.arguments[0]) : "";
        const stmt = findEnclosingStatement(sourceCode, node);
        const nonRecursive = isKnownNonRecursive(node, sourceCode);

        context.report({
          node,
          messageId: nonRecursive ? "requireTryCatchNonRecursive" : "requireTryCatch",
          data: { arg: argText },
          suggest: stmt
            ? [
                {
                  messageId: "wrapInTryCatch",
                  fix(fixer) {
                    const stmtText = sourceCode.getText(stmt);
                    const startLine = stmt.loc?.start.line;
                    const stmtLine = startLine !== undefined ? (sourceCode.lines[startLine - 1] ?? "") : "";
                    const indent = stmtLine.match(/^(\s*)/)?.[1] ?? "";
                    return fixer.replaceText(
                      stmt,
                      buildTryCatchSuggestion(stmtText, {
                        indent,
                        todoComment: nonRecursive ? "TODO: inspect err.code for EEXIST and handle filesystem failure for this fs.mkdirSync call." : "TODO: handle filesystem failure for this fs.mkdirSync call.",
                        errorPrefix: "fs.mkdirSync failed: ",
                      })
                    );
                  },
                },
              ]
            : [],
        });
      },
    };
  },
});
