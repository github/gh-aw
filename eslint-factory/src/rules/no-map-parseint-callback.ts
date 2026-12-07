import { ESLintUtils, TSESTree } from "@typescript-eslint/utils";

const createRule = ESLintUtils.RuleCreator(name => `https://github.com/github/gh-aw/tree/main/eslint-factory#${name}`);

export const noMapParseIntCallbackRule = createRule({
  name: "no-map-parseint-callback",
  meta: {
    type: "problem",
    hasSuggestions: true,
    docs: {
      description: "Disallow passing parseInt directly as an array callback, because the element index is used as the radix.",
    },
    schema: [],
    messages: {
      noMapParseInt:
        "Do not pass parseInt directly to index-passing array callbacks: the index becomes the radix, so ['1', '2', '3'].map(parseInt) returns [1, NaN, NaN]. Use a callback with radix 10. Number converts the whole string instead: Number('') is 0, Number('12px') is NaN, and Number('0x10') is 16, unlike parseInt with radix 10.",
      wrapWithExplicitRadix: "Wrap parseInt in a callback that supplies radix 10.",
    },
  },
  defaultOptions: [],
  create(context) {
    const sourceCode = context.sourceCode;

    function isShadowed(node: TSESTree.Node, name: string): boolean {
      let scope: ReturnType<typeof sourceCode.getScope> | null = sourceCode.getScope(node);
      while (scope) {
        const variable = scope.set.get(name);
        if (variable && variable.defs.length > 0) {
          return true;
        }
        scope = scope.upper;
      }
      return false;
    }

    function hasProperty(node: TSESTree.MemberExpression, name: string): boolean {
      return node.computed
        ? (node.property.type === "Literal" && node.property.value === name) || (node.property.type === "TemplateLiteral" && node.property.expressions.length === 0 && node.property.quasis[0].value.cooked === name)
        : node.property.type === "Identifier" && node.property.name === name;
    }

    function isParseInt(node: TSESTree.Node): boolean {
      if (node.type === "ChainExpression") {
        return isParseInt(node.expression);
      }
      if (node.type === "Identifier") {
        return node.name === "parseInt" && !isShadowed(node, "parseInt");
      }
      return node.type === "MemberExpression" && node.object.type === "Identifier" && ["Number", "globalThis", "global", "window", "self"].includes(node.object.name) && !isShadowed(node, node.object.name) && hasProperty(node, "parseInt");
    }

    function suggestionParameter(node: TSESTree.Node): string {
      const identifiers = new Set(
        sourceCode
          .getTokens(node)
          .filter(token => token.type === "Identifier")
          .map(token => token.value)
      );
      for (let scope: ReturnType<typeof sourceCode.getScope> | null = sourceCode.getScope(node); scope; scope = scope.upper) {
        for (const name of scope.set.keys()) {
          identifiers.add(name);
        }
      }
      let name = "value";
      for (let suffix = 1; identifiers.has(name); suffix++) {
        name = `value${suffix}`;
      }
      return name;
    }

    return {
      CallExpression(node) {
        const callee = node.callee;
        if (callee.type !== "MemberExpression") {
          return;
        }
        let arg: TSESTree.CallExpressionArgument | undefined;
        if (["map", "flatMap", "filter", "some", "every", "find", "findIndex", "forEach"].some(name => hasProperty(callee, name))) {
          arg = node.arguments[0];
        } else if (hasProperty(callee, "from") && callee.object.type === "Identifier" && callee.object.name === "Array" && !isShadowed(callee, "Array") && node.arguments[0]?.type !== "SpreadElement") {
          arg = node.arguments[1];
        }
        if (arg && isParseInt(arg)) {
          context.report({
            node: arg,
            messageId: "noMapParseInt",
            suggest: [
              {
                messageId: "wrapWithExplicitRadix",
                fix(fixer) {
                  const parameter = suggestionParameter(arg);
                  return fixer.replaceText(arg, `${parameter} => ${sourceCode.getText(arg)}(${parameter}, 10)`);
                },
              },
            ],
          });
        }
      },
    };
  },
});
