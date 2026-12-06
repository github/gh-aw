import { ESLintUtils } from "@typescript-eslint/utils";
import { buildTryCatchSuggestion, createFsSyncMethodResolver, findEnclosingStatement, isInsideTryBlock } from "./try-catch-rule-utils";

const createRule = ESLintUtils.RuleCreator(name => `https://github.com/github/gh-aw/tree/main/eslint-factory#${name}`);

const FS_SYNC_METHODS = new Set(["mkdtempSync", "mkdtempDisposableSync"]);

export const requireMkdtempSyncTryCatchRule = createRule({
  name: "require-mkdtempsync-try-catch",
  meta: {
    type: "problem",
    hasSuggestions: true,
    docs: {
      description:
        "Require fs.mkdtempSync and fs.mkdtempDisposableSync calls in actions/setup/js scripts to be wrapped in try/catch. " +
        "Both methods throw synchronously when the parent directory does not exist, permissions are denied, " +
        "or disk space is exhausted; a call-site catch can name the failed directory prefix while preserving the original error as `{ cause }`.",
    },
    schema: [],
    messages: {
      requireTryCatch:
        "Wrap fs.{{methodName}}(...) in try/catch — include the failed directory prefix in the error message and preserve the original error with `{ cause }`; a subsequent cleanup try/finally does not catch creation failures.",
      wrapInTryCatch: "Wrap fs.{{methodName}} in try { ... } catch { ... } and re-throw with { cause: err }; add the failed directory prefix to the message.",
      hoistConstInTryCatch: "Wrap fs.{{methodName}} in try { ... } catch { ... }, changing const to let; re-throw with { cause: err } and include the failed directory prefix.",
    },
  },
  defaultOptions: [],
  create(context) {
    const sourceCode = context.sourceCode;
    const resolveFsSyncMethod = createFsSyncMethodResolver(sourceCode, FS_SYNC_METHODS, { allowUnboundFsIdentifier: true, allowInlineRequire: true });

    return {
      CallExpression(node) {
        const methodName = resolveFsSyncMethod(node);
        if (methodName === null) return;
        if (isInsideTryBlock(sourceCode, node, { callbackBoundary: true })) return;

        const argText = node.arguments.length > 0 ? sourceCode.getText(node.arguments[0]) : "";
        const prefixArg = node.arguments[0];
        const declarator = node.parent?.type === "VariableDeclarator" && node.parent.init === node ? node.parent : null;
        const declaration = declarator?.parent?.type === "VariableDeclaration" ? declarator.parent : null;
        const binding = declarator?.id.type === "Identifier" ? declarator.id : null;
        const declarationParent = declaration?.parent;
        const canHoist =
          declaration &&
          declarator &&
          binding &&
          (declaration.kind === "const" || declaration.kind === "let") &&
          declaration.declarations.length === 1 &&
          (declarationParent?.type === "Program" || declarationParent?.type === "BlockStatement" || declarationParent?.type === "SwitchCase") &&
          sourceCode.getCommentsInside(declaration).length === 0 &&
          !sourceCode.getDeclaredVariables(declarator).some(variable => variable.references.some(reference => reference.identifier.range[0] >= node.range[0] && reference.identifier.range[1] <= node.range[1]));
        const stmt = canHoist ? declaration : findEnclosingStatement(sourceCode, node);

        context.report({
          node,
          messageId: "requireTryCatch",
          data: { methodName },
          suggest:
            stmt && prefixArg && prefixArg.type !== "SpreadElement"
              ? [
                  {
                    messageId: canHoist && declaration.kind === "const" ? "hoistConstInTryCatch" : "wrapInTryCatch",
                    data: { methodName },
                    fix(fixer) {
                      const startLine = stmt.loc?.start.line;
                      const stmtLine = startLine !== undefined ? (sourceCode.lines[startLine - 1] ?? "") : "";
                      const indent = stmtLine.match(/^(\s*)/)?.[1] ?? "";
                      let prefixName = "_mkdtempPrefix";
                      while (sourceCode.text.includes(prefixName)) prefixName += "_";
                      const wrappedNode = canHoist && declarator ? node : stmt;
                      const stmtText = sourceCode.getText(wrappedNode);
                      const argStart = prefixArg.range[0] - wrappedNode.range[0];
                      const argEnd = prefixArg.range[1] - wrappedNode.range[0];
                      const capturedArg = prefixArg.type === "SequenceExpression" ? `(${argText})` : argText;
                      const capturedStmt = `${stmtText.slice(0, argStart)}(${prefixName} = ${capturedArg})${stmtText.slice(argEnd)}`;
                      if (canHoist) {
                        return fixer.replaceText(
                          stmt,
                          `let ${sourceCode.getText(binding)};\n${indent}let ${prefixName};\n${indent}${buildTryCatchSuggestion(`${binding.name} = ${capturedStmt};`, {
                            indent,
                            errorPrefix: `fs.${methodName} failed: `,
                            errorPrefixExpression: `"fs.${methodName} failed for prefix " + (typeof ${prefixName} === "string" ? ${prefixName} : "<unavailable>") + ": "`,
                          })}`
                        );
                      }
                      return fixer.replaceText(
                        stmt,
                        `{\n${indent}  let ${prefixName};\n${indent}  ${buildTryCatchSuggestion(capturedStmt, {
                          indent: `${indent}  `,
                          errorPrefix: `fs.${methodName} failed: `,
                          errorPrefixExpression: `"fs.${methodName} failed for prefix " + (typeof ${prefixName} === "string" ? ${prefixName} : "<unavailable>") + ": "`,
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
