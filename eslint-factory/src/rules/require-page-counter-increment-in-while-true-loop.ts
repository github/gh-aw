import { ESLintUtils, TSESLint, TSESTree } from "@typescript-eslint/utils";

const createRule = ESLintUtils.RuleCreator(name => `https://github.com/github/gh-aw/tree/main/eslint-factory#${name}`);

type FunctionNode = TSESTree.FunctionDeclaration | TSESTree.FunctionExpression | TSESTree.ArrowFunctionExpression;
type Variable = TSESLint.Scope.Variable;

const BREAKABLE_TYPES = new Set<string>(["ForStatement", "ForInStatement", "ForOfStatement", "WhileStatement", "DoWhileStatement", "SwitchStatement"]);
const FUNCTION_TYPES = new Set<string>(["FunctionDeclaration", "FunctionExpression", "ArrowFunctionExpression"]);

export const requirePageCounterIncrementInWhileTrueLoopRule = createRule({
  name: "require-page-counter-increment-in-while-true-loop",
  meta: {
    type: "problem",
    docs: {
      description: "Require page counters used by manual `while (true)` pagination loops to be incremented or reassigned.",
    },
    hasSuggestions: true,
    schema: [],
    messages: {
      requirePageCounterIncrement:
        "Page counter '{{name}}', declared at line {{line}}, is used in this `while (true)` loop but is never incremented or reassigned. The loop can repeatedly fetch the same page; increment it (for example `page++`) before the next iteration, or derive it from the response.",
      incrementPageCounter: "Increment '{{name}}' at the end of the loop body.",
    },
  },
  defaultOptions: [],
  create(context) {
    const assignments: TSESTree.AssignmentExpression[] = [];
    const functions: FunctionNode[] = [];
    const identifiers: TSESTree.Identifier[] = [];
    const updates: TSESTree.UpdateExpression[] = [];
    const sourceCode = context.sourceCode;

    function isWithin(node: TSESTree.Node, container: TSESTree.Node): boolean {
      return node.range[0] >= container.range[0] && node.range[1] <= container.range[1];
    }

    function isInNestedFunction(node: TSESTree.Node, loop: TSESTree.WhileStatement): boolean {
      return functions.some(fn => isWithin(fn, loop.body) && isWithin(node, fn));
    }

    function isNonReferenceIdentifier(identifier: TSESTree.Identifier): boolean {
      const parent = identifier.parent;
      if ((parent?.type === "LabeledStatement" || parent?.type === "BreakStatement" || parent?.type === "ContinueStatement") && parent.label === identifier) return true;
      return (parent?.type === "Property" && parent.key === identifier && !parent.computed && !parent.shorthand) || (parent?.type === "MemberExpression" && parent.property === identifier && !parent.computed);
    }

    function resolveVariable(identifier: TSESTree.Identifier): Variable | null {
      if (isNonReferenceIdentifier(identifier)) return null;
      for (let scope: TSESLint.Scope.Scope | null = sourceCode.getScope(identifier); scope; scope = scope.upper) {
        const variable = scope.set.get(identifier.name);
        if (variable) return variable;
      }
      return null;
    }

    function isCounterIdentifier(identifier: TSESTree.Identifier, counter: Variable): boolean {
      return identifier.name === counter.name && resolveVariable(identifier) === counter;
    }

    // Returns the declarator of a numeric `let`/`var` counter declared before the loop in the
    // same function scope, provided it is not reassigned between its declaration and the loop.
    function getCounterDeclarator(variable: Variable, loop: TSESTree.WhileStatement): TSESTree.VariableDeclarator | null {
      if (variable.defs.length !== 1) return null;
      const def = variable.defs[0];
      if (def.type !== "Variable") return null;
      const declarator = def.node as TSESTree.VariableDeclarator;
      const declaration = def.parent as TSESTree.VariableDeclaration | null;
      if (!declaration || (declaration.kind !== "let" && declaration.kind !== "var")) return null;
      if (declarator.id.type !== "Identifier" || declarator.init?.type !== "Literal" || typeof declarator.init.value !== "number") return null;
      if (declarator.range[1] > loop.range[0]) return null;
      if (variable.scope.variableScope !== sourceCode.getScope(loop).variableScope) return null;

      const hasInterveningWrite = variable.references.some(ref => ref.isWrite() && !ref.init && ref.identifier.range[0] >= declarator.range[1] && ref.identifier.range[1] <= loop.range[0]);
      return hasInterveningWrite ? null : declarator;
    }

    function getCounters(loop: TSESTree.WhileStatement): Map<Variable, TSESTree.VariableDeclarator> {
      const counters = new Map<Variable, TSESTree.VariableDeclarator>();
      const seen = new Set<Variable>();
      for (const identifier of identifiers) {
        if (!isWithin(identifier, loop.body)) continue;
        const variable = resolveVariable(identifier);
        if (!variable || seen.has(variable)) continue;
        seen.add(variable);
        const declarator = getCounterDeclarator(variable, loop);
        if (declarator) counters.set(variable, declarator);
      }
      return counters;
    }

    // A loop terminates when its body contains a `break` bound to the loop itself, or a
    // `return`/`throw` outside nested functions. Breaks bound to nested loops, switches,
    // or labels declared inside the body do not exit the loop, nor do throws caught locally.
    function hasLoopExit(loop: TSESTree.WhileStatement): boolean {
      const visitorKeys = sourceCode.visitorKeys as Record<string, readonly string[] | undefined>;

      function visit(node: TSESTree.Node, inNestedBreakable: boolean, innerLabels: readonly string[], inCatchingTry: boolean): boolean {
        if (FUNCTION_TYPES.has(node.type)) return false;
        switch (node.type) {
          case "ReturnStatement":
            return true;
          case "ThrowStatement":
            return !inCatchingTry;
          case "BreakStatement":
            return node.label ? !innerLabels.includes(node.label.name) : !inNestedBreakable;
          case "TryStatement":
            return (
              visit(node.block, inNestedBreakable, innerLabels, inCatchingTry || node.handler !== null) ||
              (node.handler !== null && visit(node.handler, inNestedBreakable, innerLabels, inCatchingTry)) ||
              (node.finalizer !== null && visit(node.finalizer, inNestedBreakable, innerLabels, inCatchingTry))
            );
          default:
            break;
        }

        const childBreakable = inNestedBreakable || BREAKABLE_TYPES.has(node.type);
        const childLabels = node.type === "LabeledStatement" ? [...innerLabels, node.label.name] : innerLabels;
        for (const key of visitorKeys[node.type] ?? []) {
          const value = (node as unknown as Record<string, unknown>)[key];
          const children = Array.isArray(value) ? value : [value];
          for (const child of children) {
            if (child && typeof child === "object" && typeof (child as TSESTree.Node).type === "string" && visit(child as TSESTree.Node, childBreakable, childLabels, inCatchingTry)) return true;
          }
        }
        return false;
      }

      return visit(loop.body, false, [], false);
    }

    function canFallThrough(statement: TSESTree.Statement): boolean {
      switch (statement.type) {
        case "ExpressionStatement":
        case "VariableDeclaration":
        case "EmptyStatement":
        case "DebuggerStatement":
          return true;
        case "BlockStatement":
          return statement.body.every(canFallThrough);
        case "IfStatement":
          return !statement.alternate || canFallThrough(statement.consequent) || canFallThrough(statement.alternate);
        default:
          return false;
      }
    }

    function isNonPositiveNumericLiteral(node: TSESTree.Expression): boolean {
      if (node.type === "Literal" && typeof node.value === "number") return node.value <= 0;
      if (node.type === "UnaryExpression" && node.operator === "-" && node.argument.type === "Literal" && typeof node.argument.value === "number") return true;
      return false;
    }

    function isCounterAdvanceAssignment(node: TSESTree.AssignmentExpression, counter: Variable): boolean {
      if (node.operator === "+=") return !isNonPositiveNumericLiteral(node.right);
      if (node.operator !== "=") return false;
      if (node.right.type === "Literal" || (node.right.type === "Identifier" && isCounterIdentifier(node.right, counter))) return false;
      return node.right.type !== "BinaryExpression" || node.right.operator !== "-" || ![node.right.left, node.right.right].some(operand => operand.type === "Identifier" && isCounterIdentifier(operand, counter));
    }

    function hasCounterAdvance(loop: TSESTree.WhileStatement, counter: Variable): boolean {
      return (
        updates.some(node => node.operator === "++" && node.argument.type === "Identifier" && isCounterIdentifier(node.argument, counter) && isWithin(node, loop.body) && !isInNestedFunction(node, loop)) ||
        assignments.some(node => node.left.type === "Identifier" && isCounterIdentifier(node.left, counter) && isCounterAdvanceAssignment(node, counter) && isWithin(node, loop.body) && !isInNestedFunction(node, loop))
      );
    }

    return {
      AssignmentExpression(node) {
        assignments.push(node);
      },
      ArrowFunctionExpression(node) {
        functions.push(node);
      },
      FunctionDeclaration(node) {
        functions.push(node);
      },
      FunctionExpression(node) {
        functions.push(node);
      },
      Identifier(node) {
        identifiers.push(node);
      },
      UpdateExpression(node) {
        updates.push(node);
      },
      "WhileStatement:exit"(node) {
        if (node.test.type !== "Literal" || node.test.value !== true || node.body.type !== "BlockStatement" || !hasLoopExit(node)) return;

        for (const [counter, declarator] of getCounters(node)) {
          const name = counter.name;
          const reference = identifiers.find(identifier => isWithin(identifier, node.body) && isCounterIdentifier(identifier, counter));
          if (reference && !hasCounterAdvance(node, counter)) {
            const body = node.body;
            const lastStatement = body.body[body.body.length - 1];
            const closingBrace = sourceCode.getLastToken(body);
            const lastToken = closingBrace && sourceCode.getTokenBefore(closingBrace, { includeComments: true });
            const canSuggest = lastStatement && canFallThrough(lastStatement) && closingBrace && lastToken && !sourceCode.getScope(body).set.has(name);
            context.report({
              node: reference,
              messageId: "requirePageCounterIncrement",
              data: { name, line: declarator.loc.start.line },
              ...(canSuggest
                ? {
                    suggest: [
                      {
                        messageId: "incrementPageCounter" as const,
                        data: { name },
                        fix(fixer) {
                          const multiline = lastToken.loc.end.line < closingBrace.loc.start.line;
                          const linePrefix = sourceCode.lines[lastStatement.loc.start.line - 1].slice(0, lastStatement.loc.start.column);
                          const closingPrefix = sourceCode.lines[closingBrace.loc.start.line - 1].slice(0, closingBrace.loc.start.column);
                          const indent = /^\s*$/.test(linePrefix) ? linePrefix : `${/^\s*$/.test(closingPrefix) ? closingPrefix : ""}  `;
                          const lastValue = sourceCode.getLastToken(lastStatement)?.value;
                          const separator = lastValue === ";" || (lastValue === "}" && (lastStatement.type === "IfStatement" || lastStatement.type === "BlockStatement")) ? "" : ";";
                          return fixer.insertTextAfter(lastToken, multiline ? `\n${indent}${name}++;` : `${separator} ${name}++;`);
                        },
                      },
                    ],
                  }
                : {}),
            });
          }
        }
      },
    };
  },
});
