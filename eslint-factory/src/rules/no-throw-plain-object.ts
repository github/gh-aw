import { AST_NODE_TYPES, ASTUtils, ESLintUtils, TSESLint, TSESTree } from "@typescript-eslint/utils";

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

function unwrapExpression(node: TSESTree.Expression): TSESTree.Expression {
  switch (node.type) {
    case AST_NODE_TYPES.TSAsExpression:
    case AST_NODE_TYPES.TSTypeAssertion:
    case AST_NODE_TYPES.TSNonNullExpression:
    case AST_NODE_TYPES.TSSatisfiesExpression:
      return unwrapExpression(node.expression);
    default:
      // JavaScript parentheses are already removed by the parser.
      return node;
  }
}

export const noThrowPlainObjectRule = createRule({
  name: "no-throw-plain-object",
  meta: {
    type: "problem",
    hasSuggestions: true,
    docs: {
      description:
        "Disallow throwing or rejecting with plain object literals. Plain objects lack a `.stack` trace and a meaningful `.message` string, making errors hard to debug and incompatible with catch-clause error utilities (getErrorMessage, etc.). Use `new Error(...)` instead, and attach extra context via `Object.assign` or the `cause` option.",
    },
    schema: [],
    messages: {
      noThrowPlainObject:
        "Throwing or rejecting with a plain object literal loses the stack trace. Use `new Error(message)` instead; attach extra fields with `Object.assign(new Error(message), { ... })` if needed. JSON-RPC error objects with only a negative integer literal `code`, a `message`, and optional `data` are exempt.",
      useObjectAssign: "Rewrite as `Object.assign(new Error(...), { ... })`.",
    },
  },
  defaultOptions: [],
  create(context) {
    const src = context.sourceCode;

    function binding(node: TSESTree.Identifier): TSESLint.Scope.Variable | null {
      return ASTUtils.findVariable(src.getScope(node), node);
    }

    function isGlobalPromise(node: TSESTree.Expression): boolean {
      return node.type === AST_NODE_TYPES.Identifier && node.name === "Promise" && !binding(node)?.defs.length;
    }

    function isExecutorReject(node: TSESTree.Identifier): boolean {
      const variable = binding(node);
      if (!variable || variable.defs.length !== 1 || variable.references.some(ref => ref.isWrite() && !ref.init)) return false;
      const def = variable.defs[0];
      if (def.type !== "Parameter") return false;
      const executor = def.node;
      if (executor.type !== AST_NODE_TYPES.ArrowFunctionExpression && executor.type !== AST_NODE_TYPES.FunctionExpression) return false;
      const promise = executor.parent;
      return executor.params[1] === def.name && promise.type === AST_NODE_TYPES.NewExpression && promise.arguments[0] === executor && isGlobalPromise(promise.callee);
    }

    function checkExpression(expression: TSESTree.Expression, suggestionsAllowed = true): void {
      const arg = unwrapExpression(expression);
      // Replacing an asserted literal can invalidate `as const` or narrow types.
      const canSuggest = suggestionsAllowed && arg === expression;
      if (arg.type === AST_NODE_TYPES.ConditionalExpression) {
        checkExpression(arg.consequent, canSuggest);
        checkExpression(arg.alternate, canSuggest);
        return;
      }
      if (arg.type === AST_NODE_TYPES.LogicalExpression) {
        // A truthy left operand of && is never the resulting value.
        if (arg.operator !== "&&") checkExpression(arg.left, canSuggest);
        checkExpression(arg.right, canSuggest);
        return;
      }
      if (arg.type === AST_NODE_TYPES.Identifier) {
        const variable = binding(arg);
        if (!variable || variable.defs.length !== 1 || variable.references.some(ref => ref.isWrite() && !ref.init)) return;
        const def = variable.defs[0];
        if (def.type !== "Variable" || def.parent.kind !== "const" || def.node.id.type !== AST_NODE_TYPES.Identifier || !def.node.init) return;
        const init = unwrapExpression(def.node.init);
        if (init.type === AST_NODE_TYPES.ObjectExpression && !isJsonRpcErrorShape(init.properties)) {
          context.report({ node: arg, messageId: "noThrowPlainObject" });
        }
        return;
      }
      if (arg.type !== AST_NODE_TYPES.ObjectExpression) return;

      const { properties: props } = arg;

      // Exempt intentional JSON-RPC error throws: { code: <negative int>, message: <any>, data?: <any> }
      if (isJsonRpcErrorShape(props)) return;

      const msgProp = props.find((prop): prop is TSESTree.Property => prop.type === AST_NODE_TYPES.Property && !prop.computed && getPropertyName(prop) === "message");
      if (!canSuggest || hasUnsafeProperties(props) || src.getCommentsInside(arg).length > 0 || (msgProp && !canMoveMessageToConstructor(msgProp, props))) {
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
    }

    return {
      ThrowStatement(node) {
        if (node.argument) checkExpression(node.argument);
      },
      CallExpression(node) {
        const callee = node.callee;
        const isPromiseReject =
          callee.type === AST_NODE_TYPES.MemberExpression &&
          isGlobalPromise(callee.object) &&
          (callee.computed ? callee.property.type === AST_NODE_TYPES.Literal && callee.property.value === "reject" : callee.property.type === AST_NODE_TYPES.Identifier && callee.property.name === "reject");
        if (!isPromiseReject && !(callee.type === AST_NODE_TYPES.Identifier && isExecutorReject(callee))) return;
        const arg = node.arguments[0];
        if (arg && arg.type !== AST_NODE_TYPES.SpreadElement) checkExpression(arg);
      },
    };
  },
});
