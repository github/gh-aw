import { ASTUtils, ESLintUtils, TSESLint, TSESTree } from "@typescript-eslint/utils";

const createRule = ESLintUtils.RuleCreator(name => `https://github.com/github/gh-aw/tree/main/eslint-factory#${name}`);

function stringValue(node: TSESTree.Node): string | null {
  return node.type === "Literal" && typeof node.value === "string" ? node.value : node.type === "TemplateLiteral" && node.expressions.length === 0 ? node.quasis[0].value.cooked : null;
}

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
    const sourceCode = context.sourceCode;

    function patternValue(node: TSESTree.Node): string | null {
      if (node.type !== "Identifier") return stringValue(node);
      const variable = ASTUtils.findVariable(sourceCode.getScope(node), node);
      if (!variable || variable.defs.length !== 1 || variable.references.some(ref => ref.isWrite() && !ref.init)) return null;
      const def = variable.defs[0];
      if (def.type !== "Variable" || def.parent.kind !== "const" || def.node.id.type !== "Identifier" || !def.node.init) return null;
      return stringValue(def.node.init);
    }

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
        const value = patternValue(pattern);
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
        const matchesPattern = (expr: TSESTree.Node) => (pattern.type === "Identifier" && expr.type === "Identifier" && pattern.name === expr.name) || stringValue(expr) === value;
        const isEscape =
          stringValue(replacement) === `\\${value}` ||
          (replacement.type === "BinaryExpression" && replacement.operator === "+" && stringValue(replacement.left) === "\\" && matchesPattern(replacement.right)) ||
          (replacement.type === "TemplateLiteral" && replacement.expressions.length === 1 && replacement.quasis[0].value.cooked === "\\" && replacement.quasis[1].value.cooked === "" && matchesPattern(replacement.expressions[0]));
        context.report({
          node: callee.property,
          messageId: isEscape ? "regexEscapeReplace" : "singleCharReplace",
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
