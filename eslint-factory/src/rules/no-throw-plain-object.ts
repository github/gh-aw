import { AST_NODE_TYPES, ESLintUtils, TSESLint, TSESTree } from "@typescript-eslint/utils";

const createRule = ESLintUtils.RuleCreator(name => `https://github.com/github/gh-aw/tree/main/eslint-factory#${name}`);

function getPropertyName(prop: TSESTree.Property): string | undefined {
  const { key } = prop;
  if (key.type === AST_NODE_TYPES.Identifier) return key.name;
  if (key.type === AST_NODE_TYPES.Literal && typeof key.value === "string") return key.value;
}

/** Returns true when the object has properties that cannot be safely rewritten. */
function hasUnsafeProperties(props: TSESTree.ObjectLiteralElement[]): boolean {
  let hasMessage = false;
  return props.some(prop => {
    if (prop.type !== AST_NODE_TYPES.Property) return true;
    if (prop.computed) return true;
    if (prop.kind === "get" || prop.kind === "set") return true;
    if (prop.method) return true;
    const name = getPropertyName(prop);
    if (name === "__proto__") return true;
    if (name === "message") {
      if (hasMessage) return true;
      hasMessage = true;
    }
    return false;
  });
}

function canMoveMessageToConstructor(msgProp: TSESTree.Property, props: TSESTree.ObjectLiteralElement[]): boolean {
  const { value } = msgProp;
  // Only suggest syntactically known strings; Error would coerce other values.
  if (value.type === AST_NODE_TYPES.Literal && typeof value.value === "string") return true;
  if (value.type !== AST_NODE_TYPES.TemplateLiteral) return false;
  if (value.expressions.length === 0) return true;

  // The constructor runs before the residual properties, so don't move an
  // interpolated template ahead of property values that may have side effects.
  return props.slice(0, props.indexOf(msgProp)).every(prop => prop.type === AST_NODE_TYPES.Property && prop.value.type === AST_NODE_TYPES.Literal);
}

/** Returns true when the node is a negative integer literal (e.g. -32602 or -(32602)). */
function isNegativeNumericLiteral(node: TSESTree.Node): boolean {
  // In JS source, -32602 is parsed as UnaryExpression(-) + Literal(32602).
  if (node.type === AST_NODE_TYPES.UnaryExpression && node.operator === "-" && node.argument.type === AST_NODE_TYPES.Literal) {
    const value = (node.argument as TSESTree.Literal).value;
    return typeof value === "number" && Number.isInteger(value) && value > 0;
  }
  // A raw negative numeric literal is also accepted for completeness.
  return node.type === AST_NODE_TYPES.Literal && typeof node.value === "number" && Number.isInteger(node.value) && node.value < 0;
}

/**
 * Returns true when the thrown ObjectExpression matches the intentional JSON-RPC error idiom.
 * All three conditions must hold:
 *   1. Keys come only from { code, message, data } (no extra properties allowed).
 *   2. `code` is present and its value is a negative numeric literal (e.g. -32602).
 *   3. `message` is present (the value may be a literal, template, variable, or call expression).
 * The protocol boundary reads these fields directly instead of using a stack trace, so the
 * rule's regression-guard value does not apply to them.
 */
function isJsonRpcErrorShape(props: TSESTree.ObjectLiteralElement[]): boolean {
  if (props.length === 0) return false;
  if (hasUnsafeProperties(props)) return false;

  const ALLOWED_KEYS = new Set(["code", "message", "data"]);
  let hasNegativeCode = false;
  let hasMessage = false;

  for (const prop of props) {
    if (prop.type !== AST_NODE_TYPES.Property) return false;
    if (prop.computed) return false;

    const keyName = getPropertyName(prop);
    if (keyName === undefined || !ALLOWED_KEYS.has(keyName)) return false;

    if (keyName === "code") {
      if (!isNegativeNumericLiteral(prop.value)) return false;
      hasNegativeCode = true;
    }

    if (keyName === "message") {
      hasMessage = true;
    }
  }

  return hasNegativeCode && hasMessage;
}

export const noThrowPlainObjectRule = createRule({
  name: "no-throw-plain-object",
  meta: {
    type: "problem",
    hasSuggestions: true,
    docs: {
      description:
        "Disallow throwing plain object literals (`throw { ... }`). Plain objects lack a `.stack` trace and a meaningful `.message` string, making errors hard to debug and incompatible with catch-clause error utilities (getErrorMessage, etc.). Use `new Error(...)` instead, and attach extra context via `Object.assign` or the `cause` option.",
    },
    schema: [],
    messages: {
      noThrowPlainObject:
        "Throwing a plain object literal loses the stack trace. Use `new Error(message)` instead; attach extra fields with `Object.assign(new Error(message), { ... })` if needed. JSON-RPC error objects with only a negative integer literal `code`, a `message`, and optional `data` are exempt.",
      useObjectAssign: "Rewrite as `Object.assign(new Error(...), { ... })`.",
    },
  },
  defaultOptions: [],
  create(context) {
    return {
      ThrowStatement(node) {
        const arg = node.argument;
        if (!arg) return;
        if (arg.type !== AST_NODE_TYPES.ObjectExpression) return;

        const { properties: props } = arg;

        // Exempt intentional JSON-RPC error throws: { code: <negative int>, message: <any>, data?: <any> }
        if (isJsonRpcErrorShape(props)) return;

        const src = context.sourceCode;
        const msgProp = props.find((prop): prop is TSESTree.Property => prop.type === AST_NODE_TYPES.Property && !prop.computed && getPropertyName(prop) === "message");
        if (hasUnsafeProperties(props) || src.getCommentsInside(arg).length > 0 || (msgProp && !canMoveMessageToConstructor(msgProp, props))) {
          context.report({ node: arg, messageId: "noThrowPlainObject" });
          return;
        }

        context.report({
          node: arg,
          messageId: "noThrowPlainObject",
          suggest: [
            {
              messageId: "useObjectAssign",
              fix(fixer: TSESLint.RuleFixer) {
                const errorArg = msgProp ? src.getText(msgProp.value) : "";
                const residual = props.filter(p => p !== msgProp);
                const newErr = errorArg ? `new Error(${errorArg})` : "new Error()";

                // With no remaining fields, just throw the Error.
                if (residual.length === 0) {
                  return fixer.replaceText(arg, newErr);
                }

                // throw { code, message, data } → throw Object.assign(new Error(message), { code, data })
                const residualText = residual.map(p => src.getText(p)).join(", ");
                return fixer.replaceText(arg, `Object.assign(${newErr}, { ${residualText} })`);
              },
            },
          ],
        });
      },
    };
  },
});
