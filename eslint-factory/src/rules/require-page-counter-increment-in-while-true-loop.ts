import { ESLintUtils, TSESTree } from "@typescript-eslint/utils";

const createRule = ESLintUtils.RuleCreator(name => `https://github.com/github/gh-aw/tree/main/eslint-factory#${name}`);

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
    const breaks: TSESTree.BreakStatement[] = [];
    const forHeads: (TSESTree.ForInStatement | TSESTree.ForOfStatement)[] = [];
    const functions: (TSESTree.FunctionDeclaration | TSESTree.FunctionExpression | TSESTree.ArrowFunctionExpression)[] = [];
    const identifiers: TSESTree.Identifier[] = [];
    const updates: TSESTree.UpdateExpression[] = [];
    const sourceCode = context.sourceCode;

    function isWithin(node: TSESTree.Node, container: TSESTree.Node): boolean {
      return node.range[0] >= container.range[0] && node.range[1] <= container.range[1];
    }

    function isInNestedFunction(node: TSESTree.Node, loop: TSESTree.WhileStatement): boolean {
      return functions.some(fn => isWithin(fn, loop.body) && isWithin(node, fn));
    }

    function getCountersImmediatelyBefore(loop: TSESTree.WhileStatement): TSESTree.VariableDeclarator[] {
      const parent = loop.parent;
      if (parent?.type !== "BlockStatement" && parent?.type !== "Program") return [];

      const index = parent.body.indexOf(loop);
      const counters: TSESTree.VariableDeclarator[] = [];
      for (let i = index - 1; i >= 0; i--) {
        const statement = parent.body[i];
        if (statement?.type !== "VariableDeclaration") break;
        if (statement.kind === "let") {
          counters.unshift(...statement.declarations.filter(declaration => declaration.id.type === "Identifier" && declaration.init?.type === "Literal" && typeof declaration.init.value === "number"));
        }
      }
      return counters;
    }

    function isCounterIdentifier(identifier: TSESTree.Identifier, counter: TSESTree.VariableDeclarator): boolean {
      if (
        (identifier.parent?.type === "Property" && identifier.parent.key === identifier && !identifier.parent.computed && !identifier.parent.shorthand) ||
        (identifier.parent?.type === "MemberExpression" && identifier.parent.property === identifier && !identifier.parent.computed)
      ) {
        return false;
      }

      const counterIdentifier = counter.id as TSESTree.Identifier;
      const counterVariable = sourceCode.getDeclaredVariables(counter).find(variable => variable.identifiers.includes(counterIdentifier));
      if (!counterVariable || identifier.name !== counterIdentifier.name) return false;

      for (let scope: ReturnType<typeof sourceCode.getScope> | null = sourceCode.getScope(identifier); scope; scope = scope.upper) {
        const variable = scope.set.get(identifier.name);
        if (variable) return variable === counterVariable;
      }
      return false;
    }

    function findCounterReference(loop: TSESTree.WhileStatement, counter: TSESTree.VariableDeclarator): TSESTree.Identifier | undefined {
      return identifiers.find(node => isWithin(node, loop.body) && isCounterIdentifier(node, counter));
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

    function hasBreak(loop: TSESTree.WhileStatement): boolean {
      return breaks.some(node => isWithin(node, loop.body) && !isInNestedFunction(node, loop));
    }

    function isNonPositiveNumericLiteral(node: TSESTree.Expression): boolean {
      if (node.type === "Literal" && typeof node.value === "number") return node.value <= 0;
      if (node.type === "UnaryExpression" && node.operator === "-" && node.argument.type === "Literal" && typeof node.argument.value === "number") return true;
      return false;
    }

    function isCounterAdvanceAssignment(node: TSESTree.AssignmentExpression, counter: TSESTree.VariableDeclarator): boolean {
      if (node.operator === "+=") return !isNonPositiveNumericLiteral(node.right);
      if (node.operator !== "=") return false;
      if (node.right.type === "Literal" || (node.right.type === "Identifier" && isCounterIdentifier(node.right, counter))) return false;
      return node.right.type !== "BinaryExpression" || node.right.operator !== "-" || ![node.right.left, node.right.right].some(operand => operand.type === "Identifier" && isCounterIdentifier(operand, counter));
    }

    function patternBindsCounter(node: TSESTree.Node, counter: TSESTree.VariableDeclarator): boolean {
      switch (node.type) {
        case "Identifier":
          return isCounterIdentifier(node, counter);
        case "ObjectPattern":
          return node.properties.some(property => patternBindsCounter(property.type === "Property" ? property.value : property, counter));
        case "ArrayPattern":
          return node.elements.some(element => element !== null && patternBindsCounter(element, counter));
        case "AssignmentPattern":
          return patternBindsCounter(node.left, counter);
        case "RestElement":
          return patternBindsCounter(node.argument, counter);
        default:
          return false;
      }
    }

    function isCounterReassignment(node: TSESTree.AssignmentExpression, counter: TSESTree.VariableDeclarator): boolean {
      if (node.left.type === "Identifier") return isCounterIdentifier(node.left, counter) && isCounterAdvanceAssignment(node, counter);
      return (node.left.type === "ObjectPattern" || node.left.type === "ArrayPattern") && patternBindsCounter(node.left, counter);
    }

    function hasCounterAdvance(loop: TSESTree.WhileStatement, counter: TSESTree.VariableDeclarator): boolean {
      return (
        updates.some(node => node.operator === "++" && node.argument.type === "Identifier" && isCounterIdentifier(node.argument, counter) && isWithin(node, loop.body) && !isInNestedFunction(node, loop)) ||
        assignments.some(node => isCounterReassignment(node, counter) && isWithin(node, loop.body) && !isInNestedFunction(node, loop)) ||
        forHeads.some(node => node.left.type !== "VariableDeclaration" && patternBindsCounter(node.left, counter) && isWithin(node, loop.body) && !isInNestedFunction(node, loop))
      );
    }

    return {
      AssignmentExpression(node) {
        assignments.push(node);
      },
      ArrowFunctionExpression(node) {
        functions.push(node);
      },
      BreakStatement(node) {
        breaks.push(node);
      },
      ForInStatement(node) {
        forHeads.push(node);
      },
      ForOfStatement(node) {
        forHeads.push(node);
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
        if (node.test.type !== "Literal" || node.test.value !== true || node.body.type !== "BlockStatement" || !hasBreak(node)) return;

        for (const counter of getCountersImmediatelyBefore(node)) {
          const name = (counter.id as TSESTree.Identifier).name;
          const reference = findCounterReference(node, counter);
          if (reference && !hasCounterAdvance(node, counter)) {
            const body = node.body;
            const lastStatement = body.body[body.body.length - 1];
            const closingBrace = sourceCode.getLastToken(body);
            const lastToken = closingBrace && sourceCode.getTokenBefore(closingBrace, { includeComments: true });
            const canSuggest = lastStatement && canFallThrough(lastStatement) && closingBrace && lastToken && !sourceCode.getScope(body).set.has(name);
            context.report({
              node: reference,
              messageId: "requirePageCounterIncrement",
              data: { name, line: counter.loc.start.line },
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
