import { AST_NODE_TYPES, ESLintUtils, TSESLint, TSESTree } from "@typescript-eslint/utils";
import { isChildProcessImportBinding, isChildProcessObjectBinding, isRequireChildProcess } from "./try-catch-rule-utils";

const createRule = ESLintUtils.RuleCreator(name => `https://github.com/github/gh-aw/tree/main/eslint-factory#${name}`);

type SourceCodeScope = ReturnType<TSESLint.SourceCode["getScope"]>;

function isExecFileSyncBinding(identifierName: string, scopeNode: TSESTree.Node, sourceCode: TSESLint.SourceCode): boolean {
  let scope: SourceCodeScope | null = sourceCode.getScope(scopeNode);
  while (scope) {
    const variable = scope.set.get(identifierName);
    if (variable && variable.defs.length > 0) {
      for (const def of variable.defs) {
        if (isChildProcessImportBinding(def) && def.node.type === AST_NODE_TYPES.ImportSpecifier) {
          const imported = def.node.imported;
          if (imported.type === AST_NODE_TYPES.Identifier && imported.name === "execFileSync") return true;
        }

        if (def.type !== "Variable") continue;
        const declarator = def.node as TSESTree.VariableDeclarator;
        if (declarator.id.type === AST_NODE_TYPES.ObjectPattern && isRequireChildProcess(declarator.init)) {
          return declarator.id.properties.some(
            prop => prop.type === AST_NODE_TYPES.Property && prop.key.type === AST_NODE_TYPES.Identifier && prop.key.name === "execFileSync" && prop.value.type === AST_NODE_TYPES.Identifier && prop.value.name === identifierName
          );
        }
        if (declarator.id.type === AST_NODE_TYPES.Identifier && declarator.init?.type === AST_NODE_TYPES.MemberExpression) {
          const init = declarator.init;
          if (
            !init.computed &&
            init.object.type === AST_NODE_TYPES.Identifier &&
            isChildProcessObjectBinding(init.object.name, init.object, sourceCode) &&
            init.property.type === AST_NODE_TYPES.Identifier &&
            init.property.name === "execFileSync"
          ) {
            return true;
          }
        }
      }
      return false;
    }
    scope = scope.upper;
  }
  return false;
}

function isExecFileSyncCall(node: TSESTree.CallExpression, sourceCode: TSESLint.SourceCode): boolean {
  const callee = node.callee;
  if (callee.type === AST_NODE_TYPES.Identifier) return isExecFileSyncBinding(callee.name, callee, sourceCode);
  if (callee.type !== AST_NODE_TYPES.MemberExpression || callee.computed || callee.property.type !== AST_NODE_TYPES.Identifier || callee.property.name !== "execFileSync") return false;

  if (callee.object.type === AST_NODE_TYPES.CallExpression && isRequireChildProcess(callee.object)) return true;
  return callee.object.type === AST_NODE_TYPES.Identifier && isChildProcessObjectBinding(callee.object.name, callee.object, sourceCode);
}

function isGitExecutable(argument: TSESTree.CallExpressionArgument | undefined, sourceCode: TSESLint.SourceCode): boolean {
  if (!argument || argument.type === AST_NODE_TYPES.SpreadElement) return false;
  if (argument.type === AST_NODE_TYPES.Literal) return typeof argument.value === "string" && /(?:^|[\\/])git$/.test(argument.value);
  if (argument.type !== AST_NODE_TYPES.Identifier) return false;

  let scope: SourceCodeScope | null = sourceCode.getScope(argument);
  while (scope) {
    const variable = scope.set.get(argument.name);
    if (variable && variable.defs.length > 0) {
      if (variable.references.some(reference => reference.isWrite() && !reference.init)) return false;
      for (const def of variable.defs) {
        if (def.type !== "Variable") continue;
        const declarator = def.node as TSESTree.VariableDeclarator;
        if (
          declarator.id.type === AST_NODE_TYPES.Identifier &&
          declarator.id.name === argument.name &&
          declarator.init?.type === AST_NODE_TYPES.Literal &&
          typeof declarator.init.value === "string" &&
          /(?:^|[\\/])git$/.test(declarator.init.value)
        ) {
          return true;
        }
      }
      return false;
    }
    scope = scope.upper;
  }
  return false;
}

export const noDirectGitExecFileSyncRule = createRule({
  name: "no-direct-git-execfilesync",
  meta: {
    type: "suggestion",
    docs: {
      description: "Require Git execFileSync calls to use the centralized Git helper.",
    },
    schema: [],
    messages: {
      useGitHelper: "Do not invoke Git directly with execFileSync. Use execGitFileSync or an existing execGitSync helper from git_helpers.cjs.",
    },
  },
  defaultOptions: [],
  create(context) {
    const sourceCode = context.sourceCode;
    const filename = context.filename.replace(/\\/g, "/");
    if (filename.endsWith("/actions/setup/js/git_helpers.cjs")) return {};

    return {
      CallExpression(node) {
        if (!isExecFileSyncCall(node, sourceCode) || !isGitExecutable(node.arguments[0], sourceCode)) return;
        context.report({ node: node.arguments[0], messageId: "useGitHelper" });
      },
    };
  },
});
