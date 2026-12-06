import { ESLintUtils, TSESTree } from "@typescript-eslint/utils";

const createRule = ESLintUtils.RuleCreator(name => `https://github.com/github/gh-aw/tree/main/eslint-factory#${name}`);

export const requireNanCheckAfterSplitIndexParseRule = createRule({
  name: "require-nan-check-after-split-index-parse",
  meta: {
    type: "problem",
    docs: {
      description: "Require NaN validation after assigning a numeric value parsed from a split element to a local identifier; direct property, argument, and return parses are not tracked.",
    },
    schema: [],
    hasSuggestions: true,
    messages: {
      requireNaNCheck: "Numeric value '{{name}}' parsed from a split element is not validated before use. Check for NaN or use a finite/integer guard; truthiness checks also reject the valid value 0.",
      insertNaNCheck: "Insert a NaN check for '{{name}}' after the declaration.",
    },
  },
  defaultOptions: [],
  create(context) {
    const sourceCode = context.sourceCode;
    type SourceCodeScope = ReturnType<typeof sourceCode.getScope>;
    type Variable = ReturnType<typeof sourceCode.getDeclaredVariables>[number];
    type Tracked = { variable: Variable; origin: TSESTree.VariableDeclarator | TSESTree.AssignmentExpression };

    const unvalidated: Tracked[] = [];

    function resolveVariable(identifier: TSESTree.Identifier): Variable | null {
      let scope: SourceCodeScope | null = sourceCode.getScope(identifier);
      while (scope) {
        const variable = scope.set.get(identifier.name);
        if (variable) return variable;
        scope = scope.upper;
      }
      return null;
    }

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
     * Resolves an Identifier reference to the VariableDeclarator that declared it,
     * using scope analysis so that same-named variables in different scopes are distinguished.
     */
    function resolveDeclarator(identifier: TSESTree.Identifier): TSESTree.VariableDeclarator | null {
      const def = resolveVariable(identifier)?.defs.find(d => d.node.type === "VariableDeclarator");
      return def?.node.type === "VariableDeclarator" ? def.node : null;
    }

    function unwrap(node: TSESTree.Node): TSESTree.Node {
      while (node.type === "ChainExpression" || node.type === "TSNonNullExpression") node = node.expression;
      return node;
    }

    function isSplitCall(node: TSESTree.Node): boolean {
      node = unwrap(node);
      if (node.type !== "CallExpression") return false;
      const callee = unwrap(node.callee);
      return callee.type === "MemberExpression" && !callee.computed && callee.property.type === "Identifier" && callee.property.name === "split";
    }

    function isSplitArray(node: TSESTree.Node): boolean {
      node = unwrap(node);
      if (isSplitCall(node)) return true;
      if (node.type !== "Identifier") return false;
      const declaration = resolveDeclarator(node);
      return !!declaration && declaration.id.type === "Identifier" && declaration.parent?.type === "VariableDeclaration" && declaration.parent.kind === "const" && !!declaration.init && isSplitCall(declaration.init);
    }

    function isSplitIndexAccess(node: TSESTree.Node): boolean {
      node = unwrap(node);
      if (node.type === "MemberExpression" && node.computed) return isSplitArray(node.object);
      if (node.type === "CallExpression") {
        const callee = unwrap(node.callee);
        return callee.type === "MemberExpression" && !callee.computed && callee.property.type === "Identifier" && (callee.property.name === "pop" || callee.property.name === "at") && isSplitArray(callee.object);
      }
      if (node.type === "Identifier") {
        const declaration = resolveDeclarator(node);
        return (
          !!declaration &&
          declaration.id.type === "ArrayPattern" &&
          declaration.id.elements.some(element => element === resolveVariable(node)?.defs[0]?.name || (element?.type === "AssignmentPattern" && element.left === resolveVariable(node)?.defs[0]?.name)) &&
          declaration.parent?.type === "VariableDeclaration" &&
          declaration.parent.kind === "const" &&
          !!declaration.init &&
          isSplitArray(declaration.init)
        );
      }
      return false;
    }

    /**
     * Returns true when the given node is or contains a split-index access within
     * a logical fallback or conditional branch.
     */
    function isSplitIndexAccessDeep(node: TSESTree.Node): boolean {
      node = unwrap(node);
      if (node.type === "LogicalExpression") {
        return isSplitIndexAccessDeep(node.left) || isSplitIndexAccessDeep(node.right);
      }
      if (node.type === "ConditionalExpression") {
        return isSplitIndexAccessDeep(node.consequent) || isSplitIndexAccessDeep(node.alternate);
      }
      return isSplitIndexAccess(node);
    }

    /**
     * Returns true when the call expression is a numeric-parse function whose
     * first argument is a `split(...)[index]` access.
     */
    function isNumericParseCallFromSplitIndex(node: TSESTree.CallExpression): boolean {
      const { callee, arguments: args } = node;

      if (args.length === 0 || args[0].type === "SpreadElement") return false;

      const firstArg = args[0] as TSESTree.Expression;

      // Global parseInt(splitExpr, ...), parseFloat(splitExpr), or Number(splitExpr)
      if (callee.type === "Identifier" && (callee.name === "parseInt" || callee.name === "parseFloat" || callee.name === "Number") && !hasLocalBinding(callee, callee.name)) {
        return isSplitIndexAccessDeep(firstArg);
      }

      // Number.parseInt(splitExpr, ...) or Number.parseFloat(splitExpr)
      if (
        callee.type === "MemberExpression" &&
        callee.object.type === "Identifier" &&
        callee.object.name === "Number" &&
        !hasLocalBinding(callee.object, "Number") &&
        !callee.computed &&
        callee.property.type === "Identifier" &&
        (callee.property.name === "parseInt" || callee.property.name === "parseFloat")
      ) {
        return isSplitIndexAccessDeep(firstArg);
      }

      return false;
    }

    function isNumericParseFromSplitIndex(node: TSESTree.Node): boolean {
      node = unwrap(node);
      return (node.type === "CallExpression" && isNumericParseCallFromSplitIndex(node)) || (node.type === "UnaryExpression" && node.operator === "+" && isSplitIndexAccessDeep(node.argument));
    }

    /**
     * Returns true when the call expression is a NaN-validating global:
     * isNaN(...), Number.isNaN(...), isFinite(...) or Number.isFinite(...).
     */
    function isIsNaNCall(node: TSESTree.CallExpression): boolean {
      const { callee } = node;

      // Global isNaN(x) / isFinite(x)
      if (callee.type === "Identifier" && (callee.name === "isNaN" || callee.name === "isFinite") && !hasLocalBinding(callee, callee.name)) {
        return true;
      }

      // Number.isNaN(x) / Number.isFinite(x)
      if (
        callee.type === "MemberExpression" &&
        callee.object.type === "Identifier" &&
        callee.object.name === "Number" &&
        !hasLocalBinding(callee.object, "Number") &&
        !callee.computed &&
        callee.property.type === "Identifier" &&
        (callee.property.name === "isNaN" || callee.property.name === "isFinite" || callee.property.name === "isInteger" || callee.property.name === "isSafeInteger")
      ) {
        return true;
      }

      return false;
    }

    // Whether each outcome of an expression proves that the parsed value is not NaN.
    type Outcomes = { truthy: boolean; falsy: boolean };
    const neither: Outcomes = { truthy: false, falsy: false };

    function isVariable(node: TSESTree.Node, declaration: Tracked): boolean {
      return node.type === "Identifier" && resolveVariable(node) === declaration.variable;
    }

    function isBooleanExpression(node: TSESTree.Node): boolean {
      if (node.type === "UnaryExpression" && node.operator === "!") return true;
      if (node.type === "BinaryExpression") return ["==", "===", "!=", "!==", "<", "<=", ">", ">=", "in", "instanceof"].includes(node.operator);
      if (node.type === "CallExpression") return isIsNaNCall(node);
      if (node.type === "LogicalExpression") return isBooleanExpression(node.left) && isBooleanExpression(node.right);
      return false;
    }

    function outcomes(node: TSESTree.Node, declaration: Tracked): Outcomes {
      if (isVariable(node, declaration)) return { truthy: true, falsy: false };
      if (node.type === "UnaryExpression" && node.operator === "!") {
        const inner = outcomes(node.argument, declaration);
        return { truthy: inner.falsy, falsy: inner.truthy };
      }
      if (node.type === "LogicalExpression" && (node.operator === "&&" || node.operator === "||")) {
        const left = outcomes(node.left, declaration);
        const right = outcomes(node.right, declaration);
        return node.operator === "&&" ? { truthy: left.truthy || right.truthy, falsy: left.falsy && right.falsy } : { truthy: left.truthy && right.truthy, falsy: left.falsy || right.falsy };
      }
      if (node.type === "CallExpression" && isIsNaNCall(node) && node.arguments.length === 1 && isVariable(node.arguments[0], declaration)) {
        const callee = node.callee;
        const isNan = callee.type === "Identifier" ? callee.name === "isNaN" : callee.type === "MemberExpression" && callee.property.type === "Identifier" && callee.property.name === "isNaN";
        return isNan ? { truthy: false, falsy: true } : { truthy: true, falsy: false };
      }
      if (node.type === "BinaryExpression") {
        const left = isVariable(node.left, declaration);
        const right = isVariable(node.right, declaration);
        if (left && right && (node.operator === "!==" || node.operator === "!=" || node.operator === "===" || node.operator === "==")) {
          return node.operator === "!==" || node.operator === "!=" ? { truthy: false, falsy: true } : { truthy: true, falsy: false };
        }
        if ((left || right) && ["<", "<=", ">", ">="].includes(node.operator)) return { truthy: true, falsy: false };
        if (["===", "==", "!==", "!="].includes(node.operator)) {
          const boolean = node.left.type === "Literal" && typeof node.left.value === "boolean" ? node.left : node.right.type === "Literal" && typeof node.right.value === "boolean" ? node.right : null;
          const operand = boolean === node.left ? node.right : node.left;
          if (boolean && isBooleanExpression(operand)) {
            const inner = outcomes(operand, declaration);
            const same = (node.operator === "===" || node.operator === "==") === boolean.value;
            return same ? inner : { truthy: inner.falsy, falsy: inner.truthy };
          }
        }
      }
      return neither;
    }

    function exits(node: TSESTree.Node): boolean {
      if (node.type === "ReturnStatement" || node.type === "ThrowStatement" || node.type === "ContinueStatement" || node.type === "BreakStatement") return true;
      if (node.type === "BlockStatement" && node.body.length > 0) return exits(node.body[node.body.length - 1]);
      return false;
    }

    function functionBoundary(node: TSESTree.Node): TSESTree.Node | undefined {
      let current: TSESTree.Node | undefined = node;
      while (current && !["Program", "FunctionDeclaration", "FunctionExpression", "ArrowFunctionExpression"].includes(current.type)) current = current.parent;
      return current;
    }

    function isAssert(node: TSESTree.Node): node is TSESTree.CallExpression {
      if (node.type !== "CallExpression" || node.callee.type !== "Identifier" || node.arguments.length === 0) return false;
      const declaration = resolveDeclarator(node.callee);
      if (!declaration || declaration.id.type !== "Identifier" || declaration.init?.type !== "CallExpression") return false;
      const init = declaration.init;
      if (init.callee.type !== "Identifier" || init.callee.name !== "require" || hasLocalBinding(init.callee, "require")) return false;
      if (init.arguments.length !== 1 || init.arguments[0].type !== "Literal" || !["assert", "node:assert", "assert/strict", "node:assert/strict"].includes(String(init.arguments[0].value))) return false;
      return sourceCode.getDeclaredVariables(declaration)[0].references.every(ref => !ref.isWrite() || ref.identifier === declaration.id);
    }

    function isGuardReference(identifier: TSESTree.Identifier, declaration: Tracked): boolean {
      let current: TSESTree.Node = identifier;
      while (current.parent) {
        const parent: TSESTree.Node = current.parent;
        if (parent.type === "IfStatement" && parent.test === current) return outcomes(current, declaration) !== neither;
        if (parent.type === "ConditionalExpression" && parent.test === current) return outcomes(current, declaration) !== neither;
        if (isAssert(parent) && parent.arguments[0] === current) return outcomes(current, declaration).truthy;
        if (parent.type === "LogicalExpression" && parent.left === current) {
          const result = outcomes(current, declaration);
          if ((parent.operator === "&&" && result.truthy) || (parent.operator === "||" && (result.falsy || isVariable(current, declaration)))) return true;
        }
        if (parent.type !== "UnaryExpression" && parent.type !== "BinaryExpression" && parent.type !== "LogicalExpression" && !(parent.type === "CallExpression" && isIsNaNCall(parent))) return false;
        if (parent.type === "BinaryExpression" && outcomes(parent, declaration) === neither) return false;
        current = parent;
      }
      return false;
    }

    function safeAt(identifier: TSESTree.Identifier, declaration: Tracked): boolean {
      let current: TSESTree.Node = identifier;
      const boundary = functionBoundary(identifier);
      while (current.parent && current !== boundary) {
        const parent: TSESTree.Node = current.parent;
        if ((parent.type === "IfStatement" || parent.type === "ConditionalExpression") && parent.test.range[0] > declaration.origin.range[1]) {
          const result = outcomes(parent.test, declaration);
          if ((parent.consequent === current && result.truthy) || (parent.alternate === current && result.falsy)) return true;
        }
        if (parent.type === "LogicalExpression" && parent.right === current && parent.left.range[0] > declaration.origin.range[1]) {
          const result = outcomes(parent.left, declaration);
          if ((parent.operator === "&&" && result.truthy) || (parent.operator === "||" && result.falsy)) return true;
        }
        if (parent.type === "BlockStatement" || parent.type === "Program") {
          for (const statement of parent.body) {
            if (statement === current) break;
            if (statement.range[0] <= declaration.origin.range[1]) continue;
            if (statement.type === "IfStatement") {
              const result = outcomes(statement.test, declaration);
              if ((exits(statement.consequent) && result.falsy) || (statement.alternate && exits(statement.alternate) && result.truthy)) return true;
            }
            if (statement.type === "ExpressionStatement" && isAssert(statement.expression) && outcomes(statement.expression.arguments[0], declaration).truthy) return true;
          }
        }
        current = parent;
      }
      return false;
    }

    return {
      VariableDeclarator(node) {
        if (node.id.type === "Identifier" && node.init && isNumericParseFromSplitIndex(node.init)) {
          const variable = sourceCode.getDeclaredVariables(node)[0];
          if (variable) unvalidated.push({ variable, origin: node });
        }
      },

      AssignmentExpression(node) {
        if (node.operator === "=" && node.left.type === "Identifier" && isNumericParseFromSplitIndex(node.right)) {
          const variable = resolveVariable(node.left);
          if (variable) unvalidated.push({ variable, origin: node });
        }
      },

      "Program:exit"() {
        for (const declaration of unvalidated) {
          const { variable, origin } = declaration;
          const references = variable.references.filter(ref =>
            origin.type === "VariableDeclarator" ? ref.identifier !== origin.id : ref.identifier.range[0] > origin.range[1] || (ref.identifier !== origin.left && functionBoundary(ref.identifier) !== functionBoundary(origin))
          );
          let guarded = false;
          let unsafe = origin.type === "AssignmentExpression" && origin.parent?.type !== "ExpressionStatement";
          for (const reference of references) {
            const id = reference.identifier;
            if (id.type !== "Identifier" || reference.isWrite() || id.range[0] <= origin.range[1]) {
              unsafe = true;
            } else if (isGuardReference(id, declaration)) {
              guarded = true;
            } else if (!safeAt(id, declaration)) {
              unsafe = true;
            }
          }
          if (!guarded || unsafe) {
            const name = variable.name;
            const statement = origin.parent;
            const canSuggest =
              origin.type === "VariableDeclarator" &&
              statement?.type === "VariableDeclaration" &&
              statement.declarations.length === 1 &&
              (statement.parent?.type === "Program" || statement.parent?.type === "BlockStatement") &&
              !hasLocalBinding(origin, "Number");
            context.report({
              node: origin,
              messageId: "requireNaNCheck",
              data: { name },
              suggest: canSuggest
                ? [
                    {
                      messageId: "insertNaNCheck",
                      data: { name },
                      fix: fixer => fixer.insertTextAfter(statement, `\nif (Number.isNaN(${name})) { throw new Error("Invalid ${name}"); }`),
                    },
                  ]
                : [],
            });
          }
        }
      },
    };
  },
});
