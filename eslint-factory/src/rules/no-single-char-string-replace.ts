import { ASTUtils, ESLintUtils, TSESLint, TSESTree } from "@typescript-eslint/utils";
import ts from "typescript";

const createRule = ESLintUtils.RuleCreator(name => `https://github.com/github/gh-aw/tree/main/eslint-factory#${name}`);

// Each pair identifies a known single-occurrence pattern in a method's result.
const firstOccurrenceAllowList = [{ method: "toISOString", pattern: "T" }];

function isDefinitelyNonString(type: ts.Type): boolean {
  if (type.isUnion()) return type.types.every(isDefinitelyNonString);
  if (type.isIntersection()) return type.types.every(isDefinitelyNonString);
  if (type.flags & ts.TypeFlags.Object) return !isDefinitelyString(type);
  return !!(type.flags & (ts.TypeFlags.NumberLike | ts.TypeFlags.BooleanLike | ts.TypeFlags.BigIntLike | ts.TypeFlags.ESSymbolLike | ts.TypeFlags.Null | ts.TypeFlags.Undefined | ts.TypeFlags.Void | ts.TypeFlags.NonPrimitive));
}

function isDefinitelyString(type: ts.Type): boolean {
  if (type.isUnion()) return type.types.every(isDefinitelyString);
  if (type.isIntersection()) return type.types.some(isDefinitelyString);
  if (type.flags & ts.TypeFlags.StringLike) return true;
  if (!(type.flags & ts.TypeFlags.Object)) return false;
  if (type.getSymbol()?.getName() === "String") return true;
  if ((type as ts.ObjectType).objectFlags & ts.ObjectFlags.ClassOrInterface) return (type.getBaseTypes() ?? []).some(isDefinitelyString);
  return false;
}

function unwrapReceiver(node: TSESTree.Node): TSESTree.Node {
  switch (node.type) {
    case "TSAsExpression":
    case "TSTypeAssertion":
    case "TSNonNullExpression":
    case "TSSatisfiesExpression":
    case "TSInstantiationExpression":
    case "ChainExpression":
      return unwrapReceiver(node.expression);
    case "AwaitExpression":
      return unwrapReceiver(node.argument);
    default:
      return node;
  }
}

function isSupportedReceiver(node: TSESTree.Node): boolean {
  node = unwrapReceiver(node);
  switch (node.type) {
    case "ConditionalExpression":
      return isSupportedReceiver(node.consequent) || isSupportedReceiver(node.alternate);
    case "LogicalExpression":
      return isSupportedReceiver(node.left) || isSupportedReceiver(node.right);
    case "NewExpression":
      return node.callee.type === "Identifier" && node.callee.name === "String";
    case "Literal":
      return typeof node.value === "string";
    default:
      return node.type === "Identifier" || node.type === "TemplateLiteral" || node.type === "CallExpression" || node.type === "MemberExpression";
  }
}

function stringValue(node: TSESTree.Node): string | null {
  return node.type === "Literal" && typeof node.value === "string" ? node.value : node.type === "TemplateLiteral" && node.expressions.length === 0 ? node.quasis[0].value.cooked : null;
}

function isTimestampReceiver(node: TSESTree.Node): boolean {
  node = unwrapReceiver(node);
  if (node.type === "Identifier") return /(timestamp|time|date|at|iso)$/i.test(node.name);
  if (node.type === "MemberExpression") {
    const name = !node.computed && node.property.type === "Identifier" ? node.property.name : node.computed ? stringValue(node.property) : null;
    return name !== null && /(timestamp|time|date|at|iso)$/i.test(name);
  }
  if (node.type === "CallExpression" && node.callee.type === "MemberExpression" && !node.callee.computed && node.callee.property.type === "Identifier") {
    if (node.callee.property.name === "slice") return isTimestampReceiver(node.callee.object);
    if (node.callee.property.name === "replace" && node.arguments.length === 2) {
      const [pattern, replacement] = node.arguments;
      const text = stringValue(replacement);
      return (stringValue(pattern) !== null || (pattern.type === "Literal" && "regex" in pattern)) && text !== null && !/[T$]/.test(text) && isTimestampReceiver(node.callee.object);
    }
  }
  return false;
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
        const services = sourceCode.parserServices;
        const receiverType = services?.program && services.esTreeNodeToTSNodeMap ? services.program.getTypeChecker().getTypeAtLocation(services.esTreeNodeToTSNodeMap.get(receiver)) : null;
        if (receiverType && isDefinitelyNonString(receiverType)) return;
        if (!(receiverType && isDefinitelyString(receiverType)) && !isSupportedReceiver(receiver)) return;
        let unwrappedReceiver = unwrapReceiver(receiver);
        if (unwrappedReceiver.type === "Identifier") {
          const variable = ASTUtils.findVariable(sourceCode.getScope(unwrappedReceiver), unwrappedReceiver);
          const def = variable?.defs.length === 1 && !variable.references.some(ref => ref.isWrite() && !ref.init) ? variable.defs[0] : null;
          if (def?.type === "Variable" && def.parent.kind === "const" && def.node.id.type === "Identifier" && def.node.init) {
            unwrappedReceiver = unwrapReceiver(def.node.init);
          }
        }
        if (unwrappedReceiver.type === "CallExpression" && unwrappedReceiver.callee.type === "MemberExpression" && !unwrappedReceiver.callee.computed && unwrappedReceiver.callee.property.type === "Identifier") {
          const method = unwrappedReceiver.callee.property.name;
          if (firstOccurrenceAllowList.some(entry => entry.pattern === value && entry.method === method)) return;
        }
        const replacement = node.arguments[1];
        if (value === "T" && (stringValue(replacement) === " " || stringValue(replacement) === "") && isTimestampReceiver(receiver)) return;
        const matchesPattern = (expr: TSESTree.Node) => patternValue(expr) === value;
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
