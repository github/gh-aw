import { ESLintUtils, TSESLint, TSESTree } from "@typescript-eslint/utils";

const createRule = ESLintUtils.RuleCreator(name => `https://github.com/github/gh-aw/tree/main/eslint-factory#${name}`);

export const noSingleCharStringReplaceRule = createRule({
  name: "no-single-char-string-replace",
  meta: {
    type: "problem",
    hasSuggestions: true,
    docs: {
      description: "Disallow String.prototype.replace() with a single-character string pattern, which silently replaces only the first occurrence.",
    },
    schema: [],
    messages: {
      singleCharReplace: 'replace("{{pattern}}", ...) only replaces the first occurrence. Use replaceAll() (or a global RegExp) to replace every occurrence.',
      regexEscapeReplace: 'replace("{{pattern}}", ...) looks like regex-escaping intent, but only replaces the first occurrence. Use replaceAll() (or a global RegExp) to escape every occurrence.',
      useReplaceAll: "Use replaceAll() instead of replace().",
    },
  },
  defaultOptions: [],
  create(context) {
    return {
      CallExpression(node: TSESTree.CallExpression) {
        const callee = node.callee;
        if (callee.type !== "MemberExpression" || callee.computed || callee.property.type !== "Identifier" || callee.property.name !== "replace") {
          return;
        }
        if (node.arguments.length !== 2) {
          return;
        }
        const pattern = node.arguments[0];
        const value = pattern.type === "Literal" && typeof pattern.value === "string" ? pattern.value : pattern.type === "TemplateLiteral" && pattern.expressions.length === 0 ? pattern.quasis[0].value.cooked : null;
        if (value == null || [...value].length !== 1) {
          return;
        }
        const receiver = callee.object;
        if (
          value === "T" &&
          receiver.type === "CallExpression" &&
          receiver.callee.type === "MemberExpression" &&
          !receiver.callee.computed &&
          receiver.callee.property.type === "Identifier" &&
          receiver.callee.property.name === "toISOString"
        ) {
          return;
        }
        const replacement = node.arguments[1];
        const replacementValue =
          replacement.type === "Literal" && typeof replacement.value === "string" ? replacement.value : replacement.type === "TemplateLiteral" && replacement.expressions.length === 0 ? replacement.quasis[0].value.cooked : null;
        context.report({
          node: callee.property,
          messageId: replacementValue?.includes("\\") ? "regexEscapeReplace" : "singleCharReplace",
          data: { pattern: value },
          suggest: [
            {
              messageId: "useReplaceAll",
              fix(fixer: TSESLint.RuleFixer) {
                return fixer.replaceText(callee.property, "replaceAll");
              },
            },
          ],
        });
      },
    };
  },
});
