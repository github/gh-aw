import { AST_NODE_TYPES, ESLintUtils, TSESLint, TSESTree } from "@typescript-eslint/utils";
import { buildTryCatchSuggestion, createFsSyncMethodResolver, findEnclosingStatement, isInsideTryBlock } from "./try-catch-rule-utils";

const createRule = ESLintUtils.RuleCreator(name => `https://github.com/github/gh-aw/tree/main/eslint-factory#${name}`);

const FS_SYNC_METHODS = new Set(["rmSync"]);

function isCleanupContext(sourceCode: TSESLint.SourceCode, node: TSESTree.Node): boolean {
  for (const ancestor of sourceCode.getAncestors(node).reverse()) {
    if (ancestor.type === AST_NODE_TYPES.FunctionDeclaration || ancestor.type === AST_NODE_TYPES.FunctionExpression || ancestor.type === AST_NODE_TYPES.ArrowFunctionExpression) return false;
    if (ancestor.type === AST_NODE_TYPES.CatchClause) return true;
    if (ancestor.type === AST_NODE_TYPES.BlockStatement && ancestor.parent?.type === AST_NODE_TYPES.TryStatement && ancestor.parent.finalizer === ancestor) return true;
  }
  return false;
}

function hasLiteralForceTrue(node: TSESTree.CallExpression): boolean {
  if (node.arguments.some(arg => arg.type === AST_NODE_TYPES.SpreadElement)) return false;
  const options = node.arguments[1];
  if (options?.type !== AST_NODE_TYPES.ObjectExpression) return false;
  for (const property of [...options.properties].reverse()) {
    if (property.type === AST_NODE_TYPES.SpreadElement) return false;
    if (property.computed && property.key.type !== AST_NODE_TYPES.Literal) return false;
    const name = property.key.type === AST_NODE_TYPES.Identifier && !property.computed ? property.key.name : property.key.type === AST_NODE_TYPES.Literal ? property.key.value : null;
    if (name === "force") return property.kind === "init" && property.value.type === AST_NODE_TYPES.Literal && property.value.value === true;
  }
  return false;
}

export const requireRmSyncTryCatchRule = createRule({
  name: "require-rmsync-try-catch",
  meta: {
    type: "problem",
    hasSuggestions: true,
    docs: {
      description:
        "Require fs.rmSync calls in actions/setup/js scripts to be wrapped in try/catch. " +
        "rmSync throws synchronously on permission errors, invalid paths, or unexpected filesystem state; " +
        "without a call-site try/catch, the entrypoint-level catch produces a generic engine-level stack instead of a specific message that preserves the error as `{ cause }`.",
    },
    schema: [],
    messages: {
      requireTryCatch:
        "Wrap fs.rmSync({{arg}}) in try/catch — rmSync throws on permission denied, missing paths, or filesystem errors; without a call-site try/catch, you lose the original error context and get a generic engine-level stack instead of a specific message with `{ cause }`.",
      requireTryCatchForce: "Wrap fs.rmSync({{arg}}) in try/catch — even with force: true, rmSync can throw on permission denied or filesystem errors; preserve the original error context with `{ cause }`.",
      requireCleanupTryCatch: "Wrap cleanup fs.rmSync({{arg}}) in try/catch — rmSync can throw on permission denied, missing paths, or filesystem errors; log and swallow cleanup errors to preserve the original result or error.",
      requireCleanupTryCatchForce: "Wrap cleanup fs.rmSync({{arg}}) in try/catch — even with force: true, rmSync can throw on permission denied or filesystem errors; log and swallow cleanup errors to preserve the original result or error.",
      wrapInTryCatch: "Wrap in try { ... } catch { ... } and re-throw with { cause: err } to preserve context.",
      wrapCleanupInTryCatch: "Wrap cleanup in try/catch, log the failure, and swallow it.",
    },
  },
  defaultOptions: [],
  create(context) {
    const sourceCode = context.sourceCode;
    const resolveFsSyncMethod = createFsSyncMethodResolver(sourceCode, FS_SYNC_METHODS, { allowUnboundFsIdentifier: true });

    return {
      CallExpression(node) {
        const methodName = resolveFsSyncMethod(node);
        if (methodName !== "rmSync") return;
        if (isInsideTryBlock(sourceCode, node)) return;

        const argText = node.arguments.length > 0 ? sourceCode.getText(node.arguments[0]) : "";
        const stmt = findEnclosingStatement(sourceCode, node);
        const cleanup = isCleanupContext(sourceCode, node);
        const force = hasLiteralForceTrue(node);

        context.report({
          node,
          messageId: cleanup ? (force ? "requireCleanupTryCatchForce" : "requireCleanupTryCatch") : force ? "requireTryCatchForce" : "requireTryCatch",
          data: { arg: argText },
          suggest: stmt
            ? [
                {
                  messageId: cleanup ? "wrapCleanupInTryCatch" : "wrapInTryCatch",
                  fix(fixer) {
                    const stmtText = sourceCode.getText(stmt);
                    const startLine = stmt.loc?.start.line;
                    const stmtLine = startLine !== undefined ? (sourceCode.lines[startLine - 1] ?? "") : "";
                    const indent = stmtLine.match(/^(\s*)/)?.[1] ?? "";
                    return fixer.replaceText(
                      stmt,
                      buildTryCatchSuggestion(stmtText, {
                        indent,
                        todoComment: cleanup ? undefined : "TODO: handle filesystem failure for this fs.rmSync call.",
                        errorPrefix: cleanup ? "fs.rmSync cleanup failed: " : "fs.rmSync failed: ",
                        logAndSwallow: cleanup,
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
