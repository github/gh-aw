import { AST_NODE_TYPES, ESLintUtils } from "@typescript-eslint/utils";
import { buildTryCatchSuggestion, createFsSyncMethodResolver, findEnclosingStatement, isInsideTryBlock } from "./try-catch-rule-utils";

const createRule = ESLintUtils.RuleCreator(name => `https://github.com/github/gh-aw/tree/main/eslint-factory#${name}`);

const FS_SYNC_METHODS = new Set(["realpathSync"]);

export const requireRealpathSyncTryCatchRule = createRule({
  name: "require-realpathsync-try-catch",
  meta: {
    type: "problem",
    hasSuggestions: true,
    docs: {
      description:
        "Require fs.realpathSync calls in actions/setup/js scripts to be wrapped in try/catch. " +
        "realpathSync throws synchronously when the target path is missing, permissions are denied, or a symlink cycle is encountered; " +
        "handle failure by propagating the error or using an appropriate fallback; for path containment, treat failure as denial.",
    },
    schema: [],
    messages: {
      requireTryCatch: "Wrap fs.realpathSync({{arg}}) in try/catch and handle failure. For containment or symlink guards, treat failure as denial rather than continuing with an unresolved path.",
      wrapInTryCatch: "Wrap in try { ... } catch { ... } and re-throw with { cause: err } to preserve context.",
    },
  },
  defaultOptions: [],
  create(context) {
    const sourceCode = context.sourceCode;
    const resolveFsSyncMethod = createFsSyncMethodResolver(sourceCode, FS_SYNC_METHODS, { allowUnboundFsIdentifier: true, allowRealpathSyncNative: true });

    return {
      CallExpression(node) {
        const methodName = resolveFsSyncMethod(node);
        if (methodName !== "realpathSync") return;
        if (isInsideTryBlock(sourceCode, node, { functionDeclarationBoundary: true })) return;

        const argText = node.arguments.length > 0 ? sourceCode.getText(node.arguments[0]) : "";
        const declarator = node.parent;
        const declaration = declarator?.type === AST_NODE_TYPES.VariableDeclarator && declarator.init === node ? declarator.parent : null;
        const canHoist =
          declaration?.type === AST_NODE_TYPES.VariableDeclaration &&
          (declaration.kind === "const" || declaration.kind === "let") &&
          declaration.declarations.length === 1 &&
          declarator?.type === AST_NODE_TYPES.VariableDeclarator &&
          declarator.id.type === AST_NODE_TYPES.Identifier &&
          declaration.parent?.type === AST_NODE_TYPES.BlockStatement &&
          declaration.parent.body.includes(declaration) &&
          sourceCode.getCommentsInside(declaration).every(comment => comment.range[0] >= node.range[0] && comment.range[1] <= node.range[1]) &&
          sourceCode.getDeclaredVariables(declaration).every(variable => variable.references.every(reference => reference.init || reference.identifier.range[0] > declaration.range[1]));
        const stmt = canHoist ? declaration : findEnclosingStatement(sourceCode, node);

        context.report({
          node,
          messageId: "requireTryCatch",
          data: { arg: argText },
          suggest: stmt
            ? [
                {
                  messageId: "wrapInTryCatch",
                  fix(fixer) {
                    const startLine = stmt.loc?.start.line;
                    const stmtLine = startLine !== undefined ? (sourceCode.lines[startLine - 1] ?? "") : "";
                    const indent = stmtLine.match(/^(\s*)/)?.[1] ?? "";
                    const name = canHoist && declarator?.type === AST_NODE_TYPES.VariableDeclarator ? sourceCode.getText(declarator.id) : null;
                    const stmtText = name ? `${name} = ${sourceCode.getText(node)};` : sourceCode.getText(stmt);
                    const wrapped = buildTryCatchSuggestion(stmtText, {
                      indent,
                      errorPrefix: "fs.realpathSync failed: ",
                    });
                    return fixer.replaceText(stmt, name ? `let ${name};\n${indent}${wrapped}` : wrapped);
                  },
                },
              ]
            : [],
        });
      },
    };
  },
});
