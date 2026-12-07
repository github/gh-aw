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
      invalidRadix: "parseInt() radix {{radix}} is invalid: {{reason}}. Use an explicit radix from 2 to 36.",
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
    function isProperty(node: TSESTree.MemberExpression, name: string): boolean {
      const property = node.property;
      const isDirectAccess = !node.computed && property.type === "Identifier" && property.name === name;
      const isComputedAccess = node.computed && ((property.type === "Literal" && property.value === name) || (property.type === "TemplateLiteral" && property.expressions.length === 0 && property.quasis[0].value.cooked === name));

      return isDirectAccess || isComputedAccess;
    }

    function isStaticRadixExpression(node: TSESTree.Node, allowBigInt = true): boolean {
      switch (node.type) {
        case "Literal":
          return !("regex" in node) && (allowBigInt || typeof node.value !== "bigint");
        case "TemplateLiteral":
          return node.expressions.every(expression => isStaticRadixExpression(expression, allowBigInt));
        case "Identifier":
          return (node.name === "undefined" || node.name === "NaN" || node.name === "Infinity") && !hasLocalBinding(node, node.name);
        case "ChainExpression":
          return isStaticRadixExpression(node.expression, allowBigInt);
        case "MemberExpression":
          return node.object.type === "Identifier" && node.object.name === "Number" && !hasLocalBinding(node, "Number") && ["NaN", "POSITIVE_INFINITY", "NEGATIVE_INFINITY"].some(name => isProperty(node, name));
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
    function invalidRadixReason(arg: TSESTree.CallExpressionArgument): string | undefined {
      if (!isStaticRadixExpression(arg)) {
        return undefined;
      }
      const result = ASTUtils.getStaticValue(arg, sourceCode.getScope(arg));
      if (!result) {
        return undefined;
      }
      try {
        if (typeof result.value === "bigint") {
          return "BigInt is not coercible to a number";
        }
        const radix = Number(result.value) | 0;
        if (radix === 0) {
          return "the value causes implicit base detection";
        }
        return radix < 2 || radix > 36 ? "the value is outside the range 2..36" : undefined;
      } catch {
        return "the value is not coercible to a number";
      }
    }

    return {
      CallExpression(node) {
        // Aliased and destructured bindings are intentionally out of scope.
        let callee = node.callee;
        while (callee.type === "SequenceExpression") {
          callee = callee.expressions[callee.expressions.length - 1];
        }
        let invocation: "direct" | "call" | "apply" = "direct";
        if (callee.type === "MemberExpression" && (isProperty(callee, "call") || isProperty(callee, "apply"))) {
          invocation = isProperty(callee, "call") ? "call" : "apply";
          callee = callee.object;
          while (callee.type === "SequenceExpression") {
            callee = callee.expressions[callee.expressions.length - 1];
          }
        }
        const isGlobalParseInt = callee.type === "Identifier" && callee.name === "parseInt" && !hasLocalBinding(node, "parseInt");
        const isGlobalProperty = callee.type === "MemberExpression" && callee.object.type === "Identifier" && GLOBAL_PARSE_INT_OBJECTS.has(callee.object.name) && !hasLocalBinding(node, callee.object.name) && isProperty(callee, "parseInt");
        if (!isGlobalParseInt && !isGlobalProperty) {
          return;
        }

        let args: (TSESTree.CallExpressionArgument | null)[] = node.arguments;
        let array: TSESTree.ArrayExpression | undefined;
        if (invocation !== "direct") {
          if (node.arguments[0]?.type === "SpreadElement") {
            return;
          }
          if (invocation === "call") {
            args = node.arguments.slice(1);
          } else {
            const argArray = node.arguments[1];
            if (!argArray || argArray.type !== "ArrayExpression") {
              return;
            }
            array = argArray;
            args = argArray.elements;
          }
        }

        if ((args[0]?.type === "SpreadElement" && (invocation !== "direct" || args.length >= 2)) || args[1]?.type === "SpreadElement") {
          return;
        }

        const firstArg = args[0];
        const secondArg = args[1];
        const reason = args.length >= 2 ? (secondArg ? invalidRadixReason(secondArg) : "the value causes implicit base detection") : undefined;
        if (args.length >= 2 && !reason) {
          return;
        }

        const suggest =
          reason && secondArg
            ? [
                {
                  messageId: "addRadix10" as const,
                  fix(fixer: TSESLint.RuleFixer) {
                    return fixer.replaceText(secondArg, "10");
                  },
                },
              ]
            : array && args.length >= 2 && !secondArg
              ? [
                  {
                    messageId: "addRadix10" as const,
                    fix(fixer: TSESLint.RuleFixer) {
                      let delimiter = sourceCode.getTokenAfter(firstArg ?? sourceCode.getFirstToken(array)!)!;
                      while (delimiter.value !== ",") {
                        delimiter = sourceCode.getTokenAfter(delimiter)!;
                      }
                      return fixer.insertTextAfter(delimiter, " 10");
                    },
                  },
                ]
              : args.length === 1 && firstArg && firstArg.type !== "SpreadElement"
                ? [
                    {
                      messageId: "addRadix10" as const,
                      fix(fixer: TSESLint.RuleFixer) {
                        const closing = sourceCode.getLastToken(array ?? node)!;
                        let last = sourceCode.getTokenBefore(closing)!;
                        if (last.value === ",") {
                          last = sourceCode.getTokenBefore(last)!;
                        }
                        return fixer.insertTextAfter(last, ", 10");
                      },
                    },
                  ]
                : undefined;

        context.report({ node, messageId: reason ? "invalidRadix" : "requireRadix", data: reason ? { reason, radix: secondArg ? sourceCode.getText(secondArg) : "<empty slot>" } : undefined, suggest });
      },
    };
  },
});
