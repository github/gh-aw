import { AST_NODE_TYPES, ASTUtils, ESLintUtils, TSESTree } from "@typescript-eslint/utils";

const createRule = ESLintUtils.RuleCreator(name => `https://github.com/github/gh-aw/tree/main/eslint-factory#${name}`);

function isStaticallyNullish(node: TSESTree.Node): boolean {
  if (node.type === AST_NODE_TYPES.Literal && node.value == null) return true;
  if (node.type === AST_NODE_TYPES.Identifier && node.name === "undefined") return true;
  if (node.type === AST_NODE_TYPES.UnaryExpression && node.operator === "void") return true;
  return false;
}

/**
 * Returns true when the fetch call's options object argument (if any) carries
 * a `signal` property, which is how callers wire in `AbortSignal.timeout(...)`
 * or an `AbortController`-backed abort deadline, or cannot be inspected.
 */
function hasSignalOption(optionsArg: TSESTree.CallExpression["arguments"][number] | undefined): boolean {
  if (!optionsArg) return false;
  if (isStaticallyNullish(optionsArg)) return false;

  // Spread arguments (`fetch(url, ...opts)`) can't be statically inspected;
  // assume the caller may have included a signal to avoid false positives.
  if (optionsArg.type === AST_NODE_TYPES.SpreadElement) return true;

  if (optionsArg.type === AST_NODE_TYPES.ObjectExpression) {
    let hasSignal = false;
    for (const prop of optionsArg.properties) {
      if (prop.type === AST_NODE_TYPES.SpreadElement) {
        hasSignal = true;
        continue;
      }
      if (prop.type === AST_NODE_TYPES.Property) {
        const staticKey = prop.key.type === AST_NODE_TYPES.TemplateLiteral && prop.key.expressions.length === 0 ? prop.key.quasis[0].value.cooked : prop.key.type === AST_NODE_TYPES.Literal ? prop.key.value : null;
        const isSignalProp = (!prop.computed && prop.key.type === AST_NODE_TYPES.Identifier && prop.key.name === "signal") || staticKey === "signal";
        if (!isSignalProp) {
          if (prop.computed && staticKey === null) hasSignal = true;
          continue;
        }

        hasSignal = !isStaticallyNullish(prop.value);
      }
    }
    return hasSignal;
  }

  // Other expressions can't be statically inspected.
  return true;
}

export const requireFetchTimeoutRule = createRule({
  name: "require-fetch-timeout",
  meta: {
    type: "problem",
    docs: {
      description: "Require fetch() calls in actions/setup/js scripts to pass an abort signal so requests cannot hang indefinitely in CI",
    },
    schema: [],
    messages: {
      requireSignal:
        "fetch() call has no `signal` option. Follow the actions/setup/js convention: pass `signal: AbortSignal.timeout(<ms>)` (or an AbortController-backed signal) so a stalled network request cannot hang the job indefinitely.",
    },
  },
  defaultOptions: [],
  create(context) {
    const sourceCode = context.sourceCode;
    function isRequireSource(node: TSESTree.Node | null): boolean {
      if (node?.type === AST_NODE_TYPES.MemberExpression) return isRequireSource(node.object);
      return node?.type === AST_NODE_TYPES.CallExpression && node.callee.type === AST_NODE_TYPES.Identifier && node.callee.name === "require";
    }

    function hasLocalBinding(node: TSESTree.Node, name: string): boolean {
      const variable = ASTUtils.findVariable(sourceCode.getScope(node), name);
      if (!variable?.defs.length) return false;
      return !variable.defs.some(def => {
        if (def.type === "ImportBinding") return true;
        if (def.type !== "Variable") return false;
        const { id, init } = def.node;
        if (isRequireSource(init)) return true;
        if (id.type !== AST_NODE_TYPES.ObjectPattern || init?.type !== AST_NODE_TYPES.Identifier || (init.name !== "globalThis" && init.name !== "global")) return false;
        if (
          name !== "fetch" ||
          !id.properties.some(
            prop =>
              prop.type === AST_NODE_TYPES.Property &&
              ((prop.value.type === AST_NODE_TYPES.Identifier && prop.value.name === name) || (prop.value.type === AST_NODE_TYPES.AssignmentPattern && prop.value.left.type === AST_NODE_TYPES.Identifier && prop.value.left.name === name)) &&
              ((!prop.computed && prop.key.type === AST_NODE_TYPES.Identifier && prop.key.name === "fetch") || (prop.key.type === AST_NODE_TYPES.Literal && prop.key.value === "fetch"))
          )
        )
          return false;
        const source = ASTUtils.findVariable(sourceCode.getScope(init), init);
        return !source?.defs.length || source.defs.some(sourceDef => sourceDef.type === "ImportBinding" || (sourceDef.type === "Variable" && isRequireSource(sourceDef.node.init)));
      });
    }

    function isGlobalFetchCall(callee: TSESTree.Expression): callee is TSESTree.MemberExpression {
      if (callee.type !== AST_NODE_TYPES.MemberExpression) return false;

      const propertyName =
        !callee.computed && callee.property.type === AST_NODE_TYPES.Identifier
          ? callee.property.name
          : callee.computed && callee.property.type === AST_NODE_TYPES.Literal && typeof callee.property.value === "string"
            ? callee.property.value
            : null;
      if (propertyName !== "fetch") return false;

      return callee.object.type === AST_NODE_TYPES.Identifier && (callee.object.name === "globalThis" || callee.object.name === "global");
    }

    function resolveOptions(optionsArg: TSESTree.CallExpression["arguments"][number] | undefined) {
      if (optionsArg?.type !== AST_NODE_TYPES.Identifier) return optionsArg;
      const scope = sourceCode.getScope(optionsArg);
      const variable = ASTUtils.findVariable(scope, optionsArg);
      if (!variable || variable.scope !== scope || variable.defs.length !== 1) return optionsArg;
      const def = variable.defs[0];
      if (def.type !== "Variable" || def.parent.kind !== "const" || def.node.id.type !== AST_NODE_TYPES.Identifier || def.node.init?.type !== AST_NODE_TYPES.ObjectExpression) return optionsArg;
      if (def.parent.parent?.type === AST_NODE_TYPES.ExportNamedDeclaration) return optionsArg;
      // Other uses may mutate or expose the object, even though its binding is const.
      if (variable.references.some(ref => !ref.init && ref.identifier !== optionsArg)) return optionsArg;
      return def.node.init;
    }

    return {
      CallExpression(node: TSESTree.CallExpression) {
        const callee = node.callee;
        const isBareFetch = callee.type === AST_NODE_TYPES.Identifier && callee.name === "fetch";
        const isMemberFetch = isGlobalFetchCall(callee);
        if (!isBareFetch && !isMemberFetch) return;
        if (isBareFetch && hasLocalBinding(node, "fetch")) return;
        if (isMemberFetch && callee.object.type === AST_NODE_TYPES.Identifier && hasLocalBinding(node, callee.object.name)) return;

        if (hasSignalOption(resolveOptions(node.arguments[1]))) return;

        context.report({ node, messageId: "requireSignal" });
      },
    };
  },
});
