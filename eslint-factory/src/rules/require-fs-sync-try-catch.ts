import { AST_NODE_TYPES, ESLintUtils } from "@typescript-eslint/utils";
import { buildTryCatchSuggestion, createFsSyncMethodResolver, findEnclosingStatement, isInsideTryBlock } from "./try-catch-rule-utils";

const createRule = ESLintUtils.RuleCreator(name => `https://github.com/github/gh-aw/tree/main/eslint-factory#${name}`);

// fs module methods that throw on I/O failure and are in scope for this rule.
// readFileSync / writeFileSync / appendFileSync are the highest-frequency, highest-risk callers
// in actions/setup/js. Other sync methods (mkdirSync, unlinkSync, …) are left out of scope for
// now to keep FP risk low on the first iteration.
const FS_SYNC_METHODS = new Set(["readFileSync", "writeFileSync", "appendFileSync"]);

export const requireFsSyncTryCatchRule = createRule({
  name: "require-fs-sync-try-catch",
  meta: {
    type: "problem",
    hasSuggestions: true,
    docs: {
      description:
        "Require fs.readFileSync, fs.writeFileSync, and fs.appendFileSync calls in actions/setup/js scripts to be wrapped in try/catch. " +
        "These methods throw synchronously on missing files, permission errors, and disk failures; " +
        "without a call-site try/catch, the entrypoint-level catch produces a generic engine-level stack instead of a specific message that preserves the error as `{ cause }`.",
    },
    schema: [],
    messages: {
      requireTryCatch:
        "Wrap {{method}}({{arg}}) in try/catch — synchronous fs methods throw on I/O errors " +
        "(missing file, permission denied, disk full); without a call-site try/catch, you lose the original error context and get a generic engine-level stack instead of a specific message with `{ cause }`. For declarations, hoist the binding above the try block if needed.",
      wrapInTryCatch: "Wrap in try { ... } catch { ... } and re-throw with { cause: err } to preserve context.",
      hoistConstInTryCatch: "Convert const to let, hoist the declaration, and assign inside try/catch.",
      hoistLetInTryCatch: "Hoist the let declaration and assign inside try/catch.",
    },
  },
  defaultOptions: [],
  create(context) {
    const sourceCode = context.sourceCode;
    const resolveFsSyncMethod = createFsSyncMethodResolver(sourceCode, FS_SYNC_METHODS, { allowUnboundFsIdentifier: true, allowInlineRequire: true });

    return {
      CallExpression(node) {
        const methodName = resolveFsSyncMethod(node);

        if (!methodName) return;

        if (isInsideTryBlock(sourceCode, node)) return;

        const arg = Array.from(node.arguments.length > 0 ? sourceCode.getText(node.arguments[0]) : "");
        const argText = arg.length > 40 ? `${arg.slice(0, 39).join("")}…` : arg.join("");
        const method = methodName;
        const stmt = findEnclosingStatement(sourceCode, node);
        const declarator = node.parent;
        const declaration = declarator?.type === AST_NODE_TYPES.VariableDeclarator && declarator.init === node ? declarator.parent : null;
        const canHoist =
          declaration?.type === AST_NODE_TYPES.VariableDeclaration &&
          (declaration.kind === "const" || declaration.kind === "let") &&
          declaration.declarations.length === 1 &&
          declarator.type === AST_NODE_TYPES.VariableDeclarator &&
          declarator.id.type === AST_NODE_TYPES.Identifier &&
          (declaration.parent?.type === AST_NODE_TYPES.Program || declaration.parent?.type === AST_NODE_TYPES.BlockStatement || declaration.parent?.type === AST_NODE_TYPES.SwitchCase) &&
          sourceCode.getCommentsInside(declaration).length === 0 &&
          sourceCode
            .getDeclaredVariables(declaration)
            .some(
              variable =>
                variable.references.some(reference => reference.isRead() && reference.identifier.range[0] > declaration.range[1]) &&
                !variable.references.some(reference => reference.isRead() && reference.identifier.range[0] >= node.range[0] && reference.identifier.range[1] <= node.range[1])
            );
        const target = canHoist ? declaration : stmt;

        context.report({
          node,
          messageId: "requireTryCatch",
          data: { method, arg: argText },
          suggest: target
            ? [
                {
                  messageId: canHoist ? (declaration.kind === "const" ? "hoistConstInTryCatch" : "hoistLetInTryCatch") : "wrapInTryCatch",
                  fix(fixer) {
                    const startLine = target.loc?.start.line;
                    const stmtLine = startLine !== undefined ? (sourceCode.lines[startLine - 1] ?? "") : "";
                    const indent = stmtLine.match(/^(\s*)/)?.[1] ?? "";
                    // Insert the original call after indentation so multiline literals remain unchanged.
                    const placeholder = "__gh_aw_hoisted_assignment__";
                    const stmtText = canHoist ? placeholder : sourceCode.getText(target);
                    const hoisted = canHoist ? `let ${sourceCode.getText(declarator.id)};\n${indent}` : "";
                    const wrapped = buildTryCatchSuggestion(stmtText, {
                      indent,
                      todoComment: `TODO: handle I/O failure for this fs.${method} call.`,
                      errorPrefix: `fs.${method} failed: `,
                    });
                    return fixer.replaceText(target, hoisted + (canHoist ? wrapped.replace(placeholder, () => `${sourceCode.getText(declarator.id)} = ${sourceCode.getText(node)};`) : wrapped));
                  },
                },
              ]
            : [],
        });
      },
    };
  },
});
