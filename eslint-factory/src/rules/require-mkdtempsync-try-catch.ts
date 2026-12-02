import { ESLintUtils } from "@typescript-eslint/utils";
import { buildTryCatchSuggestion, createFsSyncMethodResolver, findEnclosingStatement, isInsideTryBlock } from "./try-catch-rule-utils";

const createRule = ESLintUtils.RuleCreator(name => `https://github.com/github/gh-aw/tree/main/eslint-factory#${name}`);

const FS_SYNC_METHODS = new Set(["mkdtempSync"]);

export const requireMkdtempSyncTryCatchRule = createRule({
  name: "require-mkdtempsync-try-catch",
  meta: {
    type: "problem",
    hasSuggestions: true,
    docs: {
      description:
        "Require fs.mkdtempSync calls in actions/setup/js scripts to be wrapped in try/catch. " +
        "mkdtempSync throws synchronously when the parent directory does not exist, permissions are denied, " +
        "or disk space is exhausted; a call-site catch can name the failed directory prefix while preserving the original error as `{ cause }`.",
    },
    schema: [],
    messages: {
      requireTryCatch:
        "Wrap fs.mkdtempSync({{arg}}) in try/catch — include the failed directory prefix in the error message and preserve the original error with `{ cause }`; a subsequent cleanup try/finally does not catch creation failures.",
      wrapInTryCatch: "Wrap in try { ... } catch { ... } and re-throw with { cause: err }; add the failed directory prefix to the message.",
    },
  },
  defaultOptions: [],
  create(context) {
    const sourceCode = context.sourceCode;
    const resolveFsSyncMethod = createFsSyncMethodResolver(sourceCode, FS_SYNC_METHODS, { allowUnboundFsIdentifier: true, allowInlineRequire: true });

    return {
      CallExpression(node) {
        const methodName = resolveFsSyncMethod(node);
        if (methodName !== "mkdtempSync") return;
        if (isInsideTryBlock(sourceCode, node, { callbackBoundary: true })) return;

        const argText = node.arguments.length > 0 ? sourceCode.getText(node.arguments[0]) : "";
        const prefixArg = node.arguments[0];
        const stmt = findEnclosingStatement(sourceCode, node);
        const crossesFunctionBoundary =
          stmt &&
          sourceCode
            .getAncestors(node)
            .some(ancestor => (ancestor.type === "ArrowFunctionExpression" || ancestor.type === "FunctionExpression" || ancestor.type === "FunctionDeclaration") && ancestor.range[0] >= stmt.range[0] && ancestor.range[1] <= stmt.range[1]);

        context.report({
          node,
          messageId: "requireTryCatch",
          data: { arg: argText },
          suggest:
            stmt && !crossesFunctionBoundary && prefixArg && prefixArg.type !== "SpreadElement"
              ? [
                  {
                    messageId: "wrapInTryCatch",
                    fix(fixer) {
                      const startLine = stmt.loc?.start.line;
                      const stmtLine = startLine !== undefined ? (sourceCode.lines[startLine - 1] ?? "") : "";
                      const indent = stmtLine.match(/^(\s*)/)?.[1] ?? "";
                      let prefixName = "_mkdtempPrefix";
                      while (sourceCode.text.includes(prefixName)) prefixName += "_";
                      const stmtText = sourceCode.getText(stmt);
                      const argStart = prefixArg.range[0] - stmt.range[0];
                      const argEnd = prefixArg.range[1] - stmt.range[0];
                      const capturedStmt = `${stmtText.slice(0, argStart)}(${prefixName} = ${argText})${stmtText.slice(argEnd)}`;
                      return fixer.replaceText(
                        stmt,
                        `{\n${indent}  let ${prefixName};\n${indent}  ${buildTryCatchSuggestion(capturedStmt, {
                          indent: `${indent}  `,
                          errorPrefix: "fs.mkdtempSync failed: ",
                          errorPrefixExpression: `"fs.mkdtempSync failed for prefix " + (typeof ${prefixName} === "string" ? ${prefixName} : "<unavailable>") + ": "`,
                        })}\n${indent}}`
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
