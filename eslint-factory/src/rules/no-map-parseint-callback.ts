import { ESLintUtils, TSESTree } from "@typescript-eslint/utils";

const createRule = ESLintUtils.RuleCreator(name => `https://github.com/github/gh-aw/tree/main/eslint-factory#${name}`);

export const noMapParseIntCallbackRule = createRule({
  name: "no-map-parseint-callback",
  meta: {
    type: "problem",
    docs: {
      description: "Disallow passing parseInt directly as an array callback, because the element index is used as the radix.",
    },
    schema: [],
    messages: {
      noMapParseInt: 'Do not pass parseInt directly as a mapping callback; the index becomes the radix (["10","10","10"].map(parseInt) yields [10, NaN, 2]). Use value => parseInt(value, 10) or Number instead.',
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

    function isParseInt(node: TSESTree.Node): boolean {
      if (node.type === "Identifier") {
        return node.name === "parseInt" && !isShadowed(node, "parseInt");
      }
      return (
        node.type === "MemberExpression" &&
        node.object.type === "Identifier" &&
        ["Number", "globalThis", "window", "global"].includes(node.object.name) &&
        !isShadowed(node, node.object.name) &&
        ((!node.computed && node.property.type === "Identifier" && node.property.name === "parseInt") || (node.computed && node.property.type === "Literal" && node.property.value === "parseInt"))
      );
    }

    return {
      CallExpression(node) {
        const callee = node.callee;
        if (callee.type !== "MemberExpression" || callee.computed || callee.property.type !== "Identifier") {
          return;
        }
        let arg: TSESTree.CallExpressionArgument | undefined;
        if (callee.property.name === "map" || callee.property.name === "flatMap") {
          arg = node.arguments[0];
        } else if (callee.property.name === "from" && callee.object.type === "Identifier" && callee.object.name === "Array" && !isShadowed(callee.object, "Array") && node.arguments[0]?.type !== "SpreadElement") {
          arg = node.arguments[1];
        }
        if (arg && isParseInt(arg)) {
          context.report({ node: arg, messageId: "noMapParseInt" });
        }
      },
    };
  },
});
