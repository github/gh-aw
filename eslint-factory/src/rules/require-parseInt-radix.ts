import { ASTUtils, ESLintUtils, TSESLint, TSESTree } from "@typescript-eslint/utils";

const createRule = ESLintUtils.RuleCreator(name => `https://github.com/github/gh-aw/tree/main/eslint-factory#${name}`);
const GLOBAL_PARSE_INT_OBJECTS = new Set(["Number", "globalThis", "window", "global"]);

export const requireParseIntRadixRule = createRule({
  name: "require-parseInt-radix",
  meta: {
    type: "problem",
    hasSuggestions: true,
    docs: {
      description: "Require parseInt() calls in gh-aw JavaScript runtime scripts to include an explicit radix argument to avoid implicit base detection (e.g., 0x prefix silently parsed as hexadecimal)",
    },
    schema: [],
    messages: {
      requireRadix: "parseInt() must be called with an explicit radix (e.g., parseInt(str, 10)) to avoid implicit base detection in gh-aw JavaScript runtime scripts.",
      addRadix10: "Use radix 10 as a safe default, then confirm the intended base for this input (e.g., 16/8 may be correct in some contexts).",
    },
  },
  defaultOptions: [],
  create(context) {
    const sourceCode = context.sourceCode;
    type SourceCodeScope = ReturnType<typeof sourceCode.getScope>;

    /**
     * Checks whether a given identifier name is locally bound in the current scope chain.
     * @param node AST node to start the scope search from.
     * @param name Identifier name to search for.
     * @returns true if the name has a local binding, false otherwise.
     */
    function hasLocalBinding(node: TSESTree.Node, name: string): boolean {
      let scope: SourceCodeScope | null = sourceCode.getScope(node);

      while (scope) {
        const variable = scope.set.get(name);

        if (variable?.defs.length) {
          return true;
        }

        scope = scope.upper;
      }

      return false;
    }

    /**
     * Checks whether a MemberExpression property is parseInt, either direct or computed.
     * @param node MemberExpression node to inspect.
     * @returns true if the property is parseInt.
     */
    function isParseIntProperty(node: TSESTree.MemberExpression): boolean {
      const property = node.property;
      const isDirectAccess = property.type === "Identifier" && property.name === "parseInt";
      const isComputedAccess = (property.type === "Literal" && property.value === "parseInt") || (property.type === "TemplateLiteral" && property.expressions.length === 0 && property.quasis[0].value.cooked === "parseInt");

      return isDirectAccess || isComputedAccess;
    }

    function isStaticRadixExpression(node: TSESTree.Node, allowBigInt = true): boolean {
      switch (node.type) {
        case "Literal":
          return !("regex" in node) && (allowBigInt || typeof node.value !== "bigint");
        case "TemplateLiteral":
          return node.expressions.every(expression => isStaticRadixExpression(expression, allowBigInt));
        case "Identifier":
          return (node.name === "undefined" || node.name === "NaN") && !hasLocalBinding(node, node.name);
        case "UnaryExpression":
          return node.operator !== "delete" && isStaticRadixExpression(node.argument, allowBigInt);
        case "BinaryExpression":
          return isStaticRadixExpression(node.left, false) && isStaticRadixExpression(node.right, false);
        case "LogicalExpression":
          return isStaticRadixExpression(node.left, allowBigInt) && isStaticRadixExpression(node.right, allowBigInt);
        case "ConditionalExpression":
          return isStaticRadixExpression(node.test, allowBigInt) && isStaticRadixExpression(node.consequent, allowBigInt) && isStaticRadixExpression(node.alternate, allowBigInt);
        default:
          return false;
      }
    }

    /**
     * Reject known radices that infer the base, fall outside 2..36, or cannot be coerced.
     * Leave dynamic expressions alone, even if a binding happens to have a constant initializer.
     */
    function isValidSecondArg(arg: TSESTree.CallExpressionArgument): boolean {
      if (!isStaticRadixExpression(arg)) {
        return true;
      }
      const result = ASTUtils.getStaticValue(arg, sourceCode.getScope(arg));
      if (!result) {
        return true;
      }
      try {
        if (typeof result.value === "bigint") {
          return false;
        }
        const radix = Number(result.value) | 0;
        return radix >= 2 && radix <= 36;
      } catch {
        return false;
      }
    }

    return {
      CallExpression(node) {
        // Aliased and destructured bindings are intentionally out of scope.
        let callee = node.callee;
        while (callee.type === "SequenceExpression") {
          callee = callee.expressions[callee.expressions.length - 1];
        }
        const isGlobalParseInt = callee.type === "Identifier" && callee.name === "parseInt" && !hasLocalBinding(node, "parseInt");
        const isGlobalProperty = callee.type === "MemberExpression" && callee.object.type === "Identifier" && GLOBAL_PARSE_INT_OBJECTS.has(callee.object.name) && !hasLocalBinding(node, callee.object.name) && isParseIntProperty(callee);
        if (!isGlobalParseInt && !isGlobalProperty) {
          return;
        }

        if (node.arguments.length >= 2 && node.arguments[0].type === "SpreadElement") {
          return;
        }

        if (node.arguments.length >= 2 && isValidSecondArg(node.arguments[1])) {
          return;
        }

        // Do not offer a fix when the first argument is a spread (e.g. parseInt(...args)):
        // inserting ", 10" after a SpreadElement produces broken output.
        const firstArg = node.arguments[0];
        const secondArg = node.arguments[1];
        const suggest =
          secondArg && !isValidSecondArg(secondArg)
            ? [
                {
                  messageId: "addRadix10" as const,
                  fix(fixer: TSESLint.RuleFixer) {
                    return fixer.replaceText(secondArg, "10");
                  },
                },
              ]
            : node.arguments.length === 1 && firstArg.type !== "SpreadElement"
              ? [
                  {
                    messageId: "addRadix10" as const,
                    fix(fixer: TSESLint.RuleFixer) {
                      return fixer.insertTextAfter(firstArg, ", 10");
                    },
                  },
                ]
              : undefined;

        context.report({ node, messageId: "requireRadix", suggest });
      },
    };
  },
});
