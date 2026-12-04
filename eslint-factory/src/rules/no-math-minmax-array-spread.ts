import { AST_NODE_TYPES, ESLintUtils, TSESTree } from "@typescript-eslint/utils";

const createRule = ESLintUtils.RuleCreator(name => `https://github.com/github/gh-aw/tree/main/eslint-factory#${name}`);

const MATH_MIN_MAX_METHODS = new Set(["min", "max"]);

// The identity value for each method: the value returned by `Math.min()` / `Math.max()`
// when called with no arguments (and thus what an empty spread, e.g. `Math.max(...[])`,
// evaluates to). Using it as the `reduce()` initializer keeps empty-input behavior
// identical to the spread form instead of throwing on an empty array.
const IDENTITY_VALUE: Record<string, string> = { min: "Infinity", max: "-Infinity" };

export const noMathMinMaxArraySpreadRule = createRule({
  name: "no-math-minmax-array-spread",
  meta: {
    type: "problem",
    docs: {
      description:
        "Disallow spreading an iterable of unknown size into Math.min(...) / Math.max(...). Spreading a large iterable into call arguments can throw `RangeError: Maximum call stack size exceeded` once it exceeds the engine argument limit.",
    },
    schema: [],
    messages: {
      noMathMinMaxArraySpread:
        "Avoid {{invocation}} — spreading an iterable of unknown size can throw `RangeError: Maximum call stack size exceeded`. Use `{{arg}}.reduce((a, b) => Math.{{method}}(a, b), {{identity}})` instead — the `{{identity}}` initializer preserves the same result as `{{invocation}}` on an empty iterable.",
      spreadWithFixedArguments:
        "Avoid {{invocation}} — spreading an iterable of unknown size can throw `RangeError: Maximum call stack size exceeded`. Reduce the spread iterable with `Math.{{method}}` using `{{identity}}` as the initializer, then combine the result with the fixed arguments, preserving the original argument evaluation and iteration order.",
      spreadWithThisArgument:
        "Avoid {{invocation}} — spreading an iterable of unknown size can throw `RangeError: Maximum call stack size exceeded`. Reduce the spread iterable with `Math.{{method}}` using `{{identity}}` as the initializer, preserving evaluation of the `this` argument and the original argument evaluation and iteration order.",
      multipleSpreads:
        "Avoid {{invocation}} — spreading an iterable of unknown size can throw `RangeError: Maximum call stack size exceeded`. Reduce each spread iterable with `Math.{{method}}` using `{{identity}}` as the initializer, then combine the results and any fixed arguments with `Math.{{method}}`, preserving the original argument evaluation and iteration order.",
    },
  },
  defaultOptions: [],
  create(context) {
    const sourceCode = context.sourceCode;
    type SourceCodeScope = ReturnType<typeof sourceCode.getScope>;
    const BOUNDED_ARRAY_METHODS = new Set(["filter", "slice"]);

    /**
     * Checks whether a given identifier name is locally bound in the current scope chain,
     * which means the global `Math` object is shadowed at that location.
     */
    function hasLocalBinding(node: TSESTree.Node, name: string): boolean {
      let scope: SourceCodeScope | null = sourceCode.getScope(node);

      while (scope) {
        const variable = scope.set.get(name);
        if (variable && variable.defs.length > 0) return true;
        scope = scope.upper;
      }

      return false;
    }

    /**
     * Returns "min" / "max" when the member expression accesses `Math.min` or `Math.max`
     * (direct or string-literal computed access), and undefined otherwise.
     */
    function getMathMinMaxMethod(node: TSESTree.MemberExpression): string | undefined {
      if (node.object.type !== AST_NODE_TYPES.Identifier || node.object.name !== "Math") return undefined;

      const property = node.property;
      if (!node.computed && property.type === AST_NODE_TYPES.Identifier && MATH_MIN_MAX_METHODS.has(property.name)) return property.name;
      if (node.computed && property.type === AST_NODE_TYPES.Literal && typeof property.value === "string" && MATH_MIN_MAX_METHODS.has(property.value)) return property.value;

      return undefined;
    }

    /**
     * Later references in a shared loop or captured function may execute before use.
     */
    function mayExecuteBeforeUse(identifier: TSESTree.Node, use: TSESTree.Node, bindingScope: TSESTree.Node): boolean {
      for (let ancestor = identifier.parent; ancestor; ancestor = ancestor.parent) {
        if (ancestor !== bindingScope && (ancestor.type === AST_NODE_TYPES.FunctionDeclaration || ancestor.type === AST_NODE_TYPES.FunctionExpression || ancestor.type === AST_NODE_TYPES.ArrowFunctionExpression)) return true;
        if (
          (ancestor.type === AST_NODE_TYPES.ForStatement ||
            ancestor.type === AST_NODE_TYPES.ForInStatement ||
            ancestor.type === AST_NODE_TYPES.ForOfStatement ||
            ancestor.type === AST_NODE_TYPES.WhileStatement ||
            ancestor.type === AST_NODE_TYPES.DoWhileStatement) &&
          ancestor.range[0] <= use.range[0] &&
          ancestor.range[1] >= use.range[1]
        )
          return true;
        if (ancestor === bindingScope) break;
      }
      return false;
    }

    /**
     * Returns true when a const binding starts with a fixed-size array literal
     * and only passes through size-non-increasing array methods.
     */
    function isBoundedArrayExpression(node: TSESTree.Node, seen = new Set<TSESTree.Node>(), usePosition = node.range[0], spreadArgument: TSESTree.Node = node): boolean {
      if (node.type === AST_NODE_TYPES.ArrayExpression) {
        return node.elements.every(element => element?.type !== AST_NODE_TYPES.SpreadElement);
      }
      if (node.type === AST_NODE_TYPES.ConditionalExpression) {
        return isBoundedArrayExpression(node.consequent, seen, usePosition, spreadArgument) && isBoundedArrayExpression(node.alternate, seen, usePosition, spreadArgument);
      }
      if (node.type === AST_NODE_TYPES.LogicalExpression) {
        return isBoundedArrayExpression(node.left, seen, usePosition, spreadArgument) && isBoundedArrayExpression(node.right, seen, usePosition, spreadArgument);
      }
      if (node.type === AST_NODE_TYPES.CallExpression && !node.optional && node.callee.type === AST_NODE_TYPES.MemberExpression && !node.callee.optional && !node.callee.computed) {
        const { object, property } = node.callee;
        return property.type === AST_NODE_TYPES.Identifier && BOUNDED_ARRAY_METHODS.has(property.name) && isBoundedArrayExpression(object, seen, usePosition, spreadArgument);
      }
      if (node.type === AST_NODE_TYPES.Identifier) {
        let scope: SourceCodeScope | null = sourceCode.getScope(node);
        while (scope) {
          const variable = scope.set.get(node.name);
          if (variable) {
            if (variable.defs.length !== 1 || variable.references.some(ref => ref.isWrite() && !ref.init)) return false;
            const def = variable.defs[0];
            if (def.type !== "Variable" || def.parent.kind !== "const" || def.node.id.type !== AST_NODE_TYPES.Identifier || seen.has(def.node)) return false;
            // Const fixes the binding, not the array's length. Source order only
            // rules out later mutations outside shared loops and captured functions.
            const bindingScope = scope.block;
            if (
              variable.references.some(ref => {
                const identifier = ref.identifier;
                if (ref.init || identifier === node) return false;
                if (identifier.range[0] >= spreadArgument.range[0] && identifier.range[1] <= spreadArgument.range[1]) return false;
                if (identifier.range[0] >= usePosition && !mayExecuteBeforeUse(identifier, spreadArgument, bindingScope)) return false;
                const parent = identifier.parent;
                if (parent.type !== AST_NODE_TYPES.MemberExpression || parent.object !== identifier || parent.computed || parent.property.type !== AST_NODE_TYPES.Identifier || parent.property.name !== "length") return true;
                const use = parent.parent;
                return (use.type === AST_NODE_TYPES.AssignmentExpression && use.left === parent) || (use.type === AST_NODE_TYPES.UpdateExpression && use.argument === parent);
              })
            )
              return false;
            if (!def.node.init) return false;
            seen.add(def.node);
            const bounded = isBoundedArrayExpression(def.node.init, seen, usePosition, spreadArgument);
            seen.delete(def.node);
            return bounded;
          }
          scope = scope.upper;
        }
        return false;
      }
      return false;
    }

    function isUnboundedSpreadArgument(node: TSESTree.Node, spreadArgument = node): boolean {
      if (node.type === AST_NODE_TYPES.ArrayExpression || node.type === AST_NODE_TYPES.Identifier || node.type === AST_NODE_TYPES.LogicalExpression || node.type === AST_NODE_TYPES.ConditionalExpression) {
        return !isBoundedArrayExpression(node, new Set(), node.range[0], spreadArgument);
      }
      if (node.type === AST_NODE_TYPES.CallExpression && isBoundedArrayExpression(node, new Set(), node.range[0], spreadArgument)) return false;
      if (node.type === AST_NODE_TYPES.AwaitExpression) return isUnboundedSpreadArgument(node.argument, spreadArgument);
      if (node.type === AST_NODE_TYPES.TSAsExpression || node.type === AST_NODE_TYPES.TSTypeAssertion || node.type === AST_NODE_TYPES.TSNonNullExpression || node.type === AST_NODE_TYPES.TSSatisfiesExpression) {
        return isUnboundedSpreadArgument(node.expression, spreadArgument);
      }
      return node.type !== AST_NODE_TYPES.Literal;
    }

    return {
      CallExpression(node) {
        if (node.callee.type !== AST_NODE_TYPES.MemberExpression) return;

        let method = getMathMinMaxMethod(node.callee);
        let invocationType: "direct" | "apply" | "call" = "direct";
        if (!method && node.callee.object.type === AST_NODE_TYPES.MemberExpression) {
          const property = node.callee.property;
          const name = !node.callee.computed && property.type === AST_NODE_TYPES.Identifier ? property.name : node.callee.computed && property.type === AST_NODE_TYPES.Literal ? property.value : undefined;
          if (name !== "apply" && name !== "call") return;
          method = getMathMinMaxMethod(node.callee.object);
          invocationType = name;
        }
        if (!method) return;
        if (hasLocalBinding(node, "Math")) return;

        if (invocationType === "apply") {
          const argument = node.arguments[1];
          if (!argument || node.arguments[0].type === AST_NODE_TYPES.SpreadElement || argument.type === AST_NODE_TYPES.SpreadElement || !isUnboundedSpreadArgument(argument)) return;
          if (argument.type === AST_NODE_TYPES.Identifier && argument.name === "undefined" && !hasLocalBinding(argument, "undefined")) return;
          const argText = sourceCode.getText(argument);
          context.report({
            node,
            messageId: "noMathMinMaxArraySpread",
            data: {
              method,
              arg: `Array.from(${argument.type === AST_NODE_TYPES.SequenceExpression ? `(${argText})` : argText})`,
              identity: IDENTITY_VALUE[method],
              invocation: sourceCode.getText(node),
            },
          });
          return;
        }

        if (invocationType === "call" && node.arguments[0]?.type === AST_NODE_TYPES.SpreadElement) return;
        const args = invocationType === "call" ? node.arguments.slice(1) : node.arguments;
        // Fixed extra arguments (e.g. `Math.max(0, ...arr)`) are clamp/floor values, not a
        // size bound on any spread array. One unbounded spread is enough to report the call.
        const spreads = args.filter(argument => argument.type === AST_NODE_TYPES.SpreadElement);
        const unboundedSpread = spreads.find(({ argument }) => isUnboundedSpreadArgument(argument));
        if (!unboundedSpread) return;

        if (spreads.length > 1) {
          context.report({
            node,
            messageId: "multipleSpreads",
            data: { method, identity: IDENTITY_VALUE[method], invocation: sourceCode.getText(node) },
          });
          return;
        }

        if (args.length > 1) {
          context.report({
            node,
            messageId: "spreadWithFixedArguments",
            data: { method, identity: IDENTITY_VALUE[method], invocation: sourceCode.getText(node) },
          });
          return;
        }

        const thisArgument = node.arguments[0];
        if (invocationType === "call" && (thisArgument.type !== AST_NODE_TYPES.Literal || thisArgument.value !== null)) {
          context.report({
            node,
            messageId: "spreadWithThisArgument",
            data: { method, identity: IDENTITY_VALUE[method], invocation: sourceCode.getText(node) },
          });
          return;
        }

        const { argument } = unboundedSpread;
        const argText = sourceCode.getText(argument);
        const { type } = argument;
        const needsArrayFrom = type !== AST_NODE_TYPES.ArrayExpression || argument.elements.some(element => element === null);
        const arg = needsArrayFrom ? `Array.from(${type === AST_NODE_TYPES.SequenceExpression ? `(${argText})` : argText})` : argText;
        const invocation = sourceCode.getText(node);

        context.report({
          node,
          messageId: "noMathMinMaxArraySpread",
          data: { method, arg, identity: IDENTITY_VALUE[method], invocation },
        });
      },
    };
  },
});
