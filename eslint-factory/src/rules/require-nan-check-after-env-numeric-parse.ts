import { ASTUtils, ESLintUtils, TSESTree } from "@typescript-eslint/utils";

const createRule = ESLintUtils.RuleCreator(name => `https://github.com/github/gh-aw/tree/main/eslint-factory#${name}`);

export const requireNanCheckAfterEnvNumericParseRule = createRule({
  name: "require-nan-check-after-env-numeric-parse",
  meta: {
    type: "problem",
    docs: {
      description: "Require NaN validation after parsing numeric values from process.env to prevent silent NaN propagation into comparisons, loop bounds, or API payloads.",
    },
    schema: [],
    messages: {
      requireNaNCheck:
        "Numeric value '{{name}}' parsed from process.env is never validated. Before use, add a guard such as Number.isNaN({{name}}), isNaN({{name}}), Number.isFinite({{name}}), isFinite({{name}}), Number.isInteger({{name}}), Number.isSafeInteger({{name}}), {{name}} !== {{name}}, a truthiness check, or a logical fallback.",
    },
  },
  defaultOptions: [],
  create(context) {
    function findVariable(node: TSESTree.Identifier) {
      return ASTUtils.findVariable(context.sourceCode.getScope(node), node);
    }

    const unvalidated: { name: string; binding: ReturnType<typeof findVariable> | string; node: TSESTree.Node }[] = [];
    const validated = new Set<ReturnType<typeof findVariable> | string>();

    function isProcessEnv(node: TSESTree.Node): boolean {
      return node.type === "MemberExpression" && !node.computed && node.object.type === "Identifier" && node.object.name === "process" && node.property.type === "Identifier" && node.property.name === "env";
    }

    function constDefinition(node: TSESTree.Identifier) {
      const variable = findVariable(node);
      if (!variable || variable.defs.length !== 1 || variable.references.some(ref => ref.isWrite() && !ref.init)) return;
      const def = variable.defs[0];
      if (def.type === "Variable" && def.parent.kind === "const" && def.node.init) return def;
    }

    /**
     * Returns true when the given node contains or is a process.env property access.
     * Handles member expressions, optional chaining, logical fallbacks, and ternaries.
     */
    function containsEnvAccess(node: TSESTree.Node, resolveAlias = true): boolean {
      switch (node.type) {
        case "Identifier": {
          if (!resolveAlias) return false;
          const def = constDefinition(node);
          if (!def?.node.init) return false;
          if (def.node.id.type === "Identifier") return containsEnvAccess(def.node.init, false);
          if (def.node.id.type !== "ObjectPattern" || !isProcessEnv(def.node.init)) return false;
          return def.node.id.properties.some(prop => {
            if (prop.type !== "Property") return false;
            const value = prop.value.type === "AssignmentPattern" ? prop.value.left : prop.value;
            return value.type === "Identifier" && value.name === node.name;
          });
        }
        case "MemberExpression": {
          const obj = node.object;
          // Direct process.env.FOO or process.env["FOO"]
          if (isProcessEnv(obj)) {
            return true;
          }
          if (resolveAlias && obj.type === "Identifier") {
            const def = constDefinition(obj);
            if (def?.node.id.type === "Identifier" && def.node.init && isProcessEnv(def.node.init)) return true;
          }
          // Recurse into the object to handle deeper chains
          return containsEnvAccess(obj, resolveAlias);
        }
        case "ChainExpression":
        case "TSAsExpression":
        case "TSNonNullExpression":
          return containsEnvAccess(node.expression, resolveAlias);
        case "CallExpression":
          // process.env.FOO?.trim() — method call chained on an env access
          if (node.callee.type === "MemberExpression") {
            return containsEnvAccess(node.callee.object, resolveAlias);
          }
          if (node.callee.type === "Identifier" && node.callee.name === "String" && node.arguments[0]?.type !== "SpreadElement" && node.arguments[0]) {
            return containsEnvAccess(node.arguments[0], resolveAlias);
          }
          return false;
        case "TemplateLiteral":
          return node.expressions.some(expr => containsEnvAccess(expr, resolveAlias));
        case "UnaryExpression":
          return node.operator === "+" && containsEnvAccess(node.argument, resolveAlias);
        case "LogicalExpression":
          // process.env.FOO || "default" or process.env.FOO ?? "default"
          return containsEnvAccess(node.left, resolveAlias) || containsEnvAccess(node.right, resolveAlias);
        case "ConditionalExpression":
          // ternary: process.env.FOO ? x : y  or  cond ? process.env.FOO : y
          return containsEnvAccess(node.test, resolveAlias) || containsEnvAccess(node.consequent, resolveAlias) || containsEnvAccess(node.alternate, resolveAlias);
        default:
          return false;
      }
    }

    /**
     * Returns true when the call expression is a numeric-parse function whose
     * first argument traces back to a process.env access.
     */
    function isNumericParseCallFromEnv(node: TSESTree.CallExpression): boolean {
      const { callee, arguments: args } = node;

      if (args.length === 0 || args[0].type === "SpreadElement") return false;

      const firstArg = args[0] as TSESTree.Expression;

      // Global parseInt(envExpr, ...) or parseFloat(envExpr)
      if (callee.type === "Identifier" && (callee.name === "parseInt" || callee.name === "parseFloat")) {
        return containsEnvAccess(firstArg);
      }

      // Number.parseInt(envExpr, ...) or Number.parseFloat(envExpr)
      if (
        callee.type === "MemberExpression" &&
        callee.object.type === "Identifier" &&
        callee.object.name === "Number" &&
        !callee.computed &&
        callee.property.type === "Identifier" &&
        (callee.property.name === "parseInt" || callee.property.name === "parseFloat")
      ) {
        return containsEnvAccess(firstArg);
      }

      // Number(envExpr) — Number used as a conversion function
      if (callee.type === "Identifier" && callee.name === "Number") {
        return containsEnvAccess(firstArg);
      }

      return false;
    }

    /**
     * Returns true when the call expression is a NaN-validating global:
     * isNaN(...), isFinite(...), or a Number validation method.
     */
    function isIsNaNCall(node: TSESTree.CallExpression): boolean {
      const { callee } = node;

      // Global isNaN(x) / isFinite(x)
      if (callee.type === "Identifier" && (callee.name === "isNaN" || callee.name === "isFinite")) {
        return true;
      }

      // Number validation methods that reject NaN
      if (
        callee.type === "MemberExpression" &&
        callee.object.type === "Identifier" &&
        callee.object.name === "Number" &&
        !callee.computed &&
        callee.property.type === "Identifier" &&
        (callee.property.name === "isNaN" || callee.property.name === "isFinite" || callee.property.name === "isInteger" || callee.property.name === "isSafeInteger")
      ) {
        return true;
      }

      return false;
    }

    /**
     * Marks a bare identifier (or `!identifier`) used as a condition test as validated,
     * since NaN is falsy and such a truthiness guard rejects it.
     */
    function markTruthinessGuard(test: TSESTree.Node): void {
      let expr = test;
      while (expr.type === "UnaryExpression" && expr.operator === "!") {
        expr = expr.argument;
      }
      if (expr.type === "Identifier") {
        validated.add(findVariable(expr) ?? expr.name);
      }
    }

    function trackParse(target: TSESTree.Identifier, value: TSESTree.Node | null): void {
      if (!value) return;
      if (value.type === "LogicalExpression") {
        // Only || replaces a NaN left operand; the right always needs validation.
        if (value.operator !== "||") trackParse(target, value.left);
        trackParse(target, value.right);
        return;
      }
      if (
        value.type === "CallExpression" &&
        value.callee.type === "MemberExpression" &&
        !value.callee.computed &&
        value.callee.object.type === "Identifier" &&
        value.callee.object.name === "Math" &&
        !findVariable(value.callee.object)?.defs.length &&
        value.callee.property.type === "Identifier"
      ) {
        const method = value.callee.property.name;
        if (["min", "max", "floor", "round", "ceil", "trunc"].includes(method)) {
          const args = method === "min" || method === "max" ? value.arguments : value.arguments.slice(0, 1);
          for (const arg of args) {
            if (arg.type !== "SpreadElement") trackParse(target, arg);
          }
          return;
        }
      }
      if ((value.type === "CallExpression" && isNumericParseCallFromEnv(value)) || (value.type === "UnaryExpression" && value.operator === "+" && containsEnvAccess(value.argument))) {
        unvalidated.push({ name: target.name, binding: findVariable(target) ?? target.name, node: value });
      }
    }

    function markValidationArgument(expr: TSESTree.Node): void {
      if (expr.type === "Identifier") {
        validated.add(findVariable(expr) ?? expr.name);
      } else if (expr.type === "TSAsExpression" || expr.type === "TSNonNullExpression") {
        markValidationArgument(expr.expression);
      } else if (expr.type === "UnaryExpression" && expr.operator === "+") {
        markValidationArgument(expr.argument);
      } else if (expr.type === "CallExpression" && expr.callee.type === "Identifier" && expr.callee.name === "Number" && !findVariable(expr.callee)?.defs.length && expr.arguments.length === 1) {
        markValidationArgument(expr.arguments[0]);
      }
    }

    return {
      VariableDeclarator(node) {
        if (node.id.type === "Identifier") trackParse(node.id, node.init);
      },

      AssignmentExpression(node) {
        if (node.operator === "=" && node.left.type === "Identifier") trackParse(node.left, node.right);
      },

      CallExpression(node) {
        if (isIsNaNCall(node) && node.arguments.length === 1) {
          markValidationArgument(node.arguments[0]);
        }
      },

      LogicalExpression(node) {
        if (node.operator !== "??") markTruthinessGuard(node.left);
      },

      WhileStatement(node) {
        markTruthinessGuard(node.test);
      },

      DoWhileStatement(node) {
        markTruthinessGuard(node.test);
      },

      ForStatement(node) {
        if (node.test) markTruthinessGuard(node.test);
      },

      BinaryExpression(node) {
        if (node.operator === "!==" && node.left.type === "Identifier" && node.right.type === "Identifier" && (findVariable(node.left) ?? node.left.name) === (findVariable(node.right) ?? node.right.name)) {
          validated.add(findVariable(node.left) ?? node.left.name);
        }
      },

      IfStatement(node) {
        markTruthinessGuard(node.test);
      },

      ConditionalExpression(node) {
        markTruthinessGuard(node.test);
      },

      "Program:exit"() {
        for (const { name, binding, node } of unvalidated) {
          if (!validated.has(binding)) {
            context.report({
              node,
              messageId: "requireNaNCheck",
              data: { name },
            });
          }
        }
      },
    };
  },
});
