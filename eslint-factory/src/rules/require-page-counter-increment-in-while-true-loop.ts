import { ESLintUtils, TSESLint, TSESTree } from "@typescript-eslint/utils";

const createRule = ESLintUtils.RuleCreator(name => `https://github.com/github/gh-aw/tree/main/eslint-factory#${name}`);

type PaginationLoop = TSESTree.WhileStatement | TSESTree.ForStatement;

export const requirePageCounterIncrementInWhileTrueLoopRule = createRule({
  name: "require-page-counter-increment-in-while-true-loop",
  meta: {
    type: "problem",
    docs: {
      description: "Require page counters used by unconditional pagination loops to be incremented or reassigned.",
    },
    hasSuggestions: true,
    schema: [],
    messages: {
      requirePageCounterIncrement:
        "Page counter '{{name}}', declared at line {{line}}, is used in this unconditional loop but is not advanced on every path to the next iteration. The loop can repeatedly fetch the same page; increment it (for example `page++`) before the next iteration, or derive it from the response.",
      incrementPageCounter: "Increment '{{name}}' at the end of the loop body.",
    },
  },
  defaultOptions: [],
  create(context) {
    const assignments: TSESTree.AssignmentExpression[] = [];
    const breaks: TSESTree.BreakStatement[] = [];
    const continues: TSESTree.ContinueStatement[] = [];
    const functions: (TSESTree.FunctionDeclaration | TSESTree.FunctionExpression | TSESTree.ArrowFunctionExpression)[] = [];
    const identifiers: TSESTree.Identifier[] = [];
    const updates: TSESTree.UpdateExpression[] = [];
    const declarations: TSESTree.VariableDeclarator[] = [];
    const sourceCode = context.sourceCode;
    type Segment = TSESLint.CodePathSegment;
    const activeSegments = new Set<Segment>();
    const segmentStack: Set<Segment>[] = [];
    const segmentNodes = new Map<Segment, TSESTree.Node[]>();
    const loopEntries = new Map<PaginationLoop, Segment[]>();
    const loopBackEdges = new Map<PaginationLoop, [Segment, Segment][]>();

    function isWithin(node: TSESTree.Node, container: TSESTree.Node): boolean {
      return node.range[0] >= container.range[0] && node.range[1] <= container.range[1];
    }

    function isInNestedFunction(node: TSESTree.Node, loop: PaginationLoop): boolean {
      return functions.some(fn => isWithin(fn, loop.body) && isWithin(node, fn));
    }

    function isNumericInitializer(node: TSESTree.Expression | null | undefined): boolean {
      if (!node) return false;
      if (node.type === "Literal") return typeof node.value === "number";
      if (node.type === "UnaryExpression" && (node.operator === "+" || node.operator === "-")) {
        return node.argument.type === "Literal" && typeof node.argument.value === "number";
      }
      return node.type === "CallExpression" && node.callee.type === "Identifier" && (node.callee.name === "Number" || node.callee.name === "parseInt");
    }

    function getCountersImmediatelyBefore(loop: PaginationLoop): TSESTree.VariableDeclarator[] {
      let statement: TSESTree.Statement = loop;
      while (statement.parent?.type === "LabeledStatement") statement = statement.parent;
      const parent = statement.parent;
      if (parent?.type !== "BlockStatement" && parent?.type !== "Program") return [];

      const index = parent.body.indexOf(statement);
      const counters: TSESTree.VariableDeclarator[] = [];
      for (let i = index - 1; i >= 0; i--) {
        const statement = parent.body[i];
        if (statement?.type !== "VariableDeclaration") break;
        if (statement.kind === "let" || statement.kind === "var") {
          counters.unshift(...statement.declarations.filter(declaration => declaration.id.type === "Identifier" && isNumericInitializer(declaration.init)));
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

    function findCounterReference(loop: PaginationLoop, counter: TSESTree.VariableDeclarator): TSESTree.Identifier | undefined {
      const variable = sourceCode.getDeclaredVariables(counter).find(variable => variable.identifiers.includes(counter.id as TSESTree.Identifier));
      return identifiers.find(node => isWithin(node, loop.body) && !variable?.identifiers.includes(node) && isCounterIdentifier(node, counter));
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

    function hasBreak(loop: PaginationLoop): boolean {
      return breaks.some(node => {
        if (!isWithin(node, loop.body) || isInNestedFunction(node, loop)) return false;
        let reachedLoop = false;
        for (let parent: TSESTree.Node | undefined = node.parent; parent; parent = parent.parent) {
          if (node.label) {
            if (parent.type === "LabeledStatement" && parent.label.name === node.label.name) return !isWithin(parent, loop.body);
            if (parent === loop) reachedLoop = true;
            else if (reachedLoop && (parent.type === "WhileStatement" || parent.type === "DoWhileStatement" || parent.type === "ForStatement" || parent.type === "ForInStatement" || parent.type === "ForOfStatement")) return false;
          } else if (parent.type === "WhileStatement" || parent.type === "DoWhileStatement" || parent.type === "ForStatement" || parent.type === "ForInStatement" || parent.type === "ForOfStatement" || parent.type === "SwitchStatement") {
            return parent === loop;
          }
        }
        return false;
      });
    }

    function numericLiteralValue(node: TSESTree.Expression): number | undefined {
      if (node.type === "Literal" && typeof node.value === "number") return node.value;
      if (node.type === "UnaryExpression" && (node.operator === "+" || node.operator === "-") && node.argument.type === "Literal" && typeof node.argument.value === "number") {
        return node.operator === "-" ? -node.argument.value : node.argument.value;
      }
      return undefined;
    }

    function isNonPositiveNumericLiteral(node: TSESTree.Expression): boolean {
      const value = numericLiteralValue(node);
      return value !== undefined && value <= 0;
    }

    function isNonAdvancingCounterOperation(operator: string, right: TSESTree.Expression): boolean {
      const value = numericLiteralValue(right);
      if (value === undefined) return false;
      switch (operator) {
        case "+":
        case "|":
        case "^":
        case "<<":
        case ">>":
        case ">>>":
          return value === 0;
        case "*":
          return value === 0 || value === 1;
        case "/":
          return value === 1;
        case "%":
          return Math.abs(value) === 1;
        case "&":
          return value === 0;
        default:
          return false;
      }
    }

    function isCounterAdvanceAssignment(node: TSESTree.AssignmentExpression, counter: TSESTree.VariableDeclarator): boolean {
      if (node.operator === "+=") return !isNonPositiveNumericLiteral(node.right);
      if (node.operator === "-=" || node.operator === "||=" || node.operator === "??=") return false;
      if (node.operator === "=") return isCounterAdvanceValue(node.right, counter);
      if (node.operator === "&&=") return isCounterAdvanceValue(node.right, counter);

      const binaryOperator = {
        "*=": "*",
        "/=": "/",
        "%=": "%",
        "**=": "**",
        "<<=": "<<",
        ">>=": ">>",
        ">>>=": ">>>",
        "&=": "&",
        "^=": "^",
        "|=": "|",
      }[node.operator];
      return binaryOperator !== undefined && !isNonAdvancingCounterOperation(binaryOperator, node.right);
    }

    function isCounterAdvanceValue(node: TSESTree.Expression, counter: TSESTree.VariableDeclarator): boolean {
      if (node.type === "Literal" || (node.type === "UnaryExpression" && isNumericInitializer(node)) || (node.type === "Identifier" && isCounterIdentifier(node, counter))) return false;
      if (node.type !== "BinaryExpression" && node.type !== "LogicalExpression") return true;

      const leftIsCounter = node.left.type === "Identifier" && isCounterIdentifier(node.left, counter);
      const rightIsCounter = node.right.type === "Identifier" && isCounterIdentifier(node.right, counter);
      if (node.type === "BinaryExpression" && node.operator === "-" && (leftIsCounter || rightIsCounter)) return false;
      if ((node.operator === "||" || node.operator === "??") && leftIsCounter) return false;
      return !leftIsCounter || !isNonAdvancingCounterOperation(node.operator, node.right);
    }

    function propertyKey(node: TSESTree.Property): string | undefined {
      if (!node.computed && node.key.type === "Identifier") return node.key.name;
      if (node.key.type === "Literal") return String(node.key.value);
      return undefined;
    }

    function patternAdvancesCounter(node: TSESTree.Node, value: TSESTree.Expression | null | undefined, counter: TSESTree.VariableDeclarator): boolean {
      switch (node.type) {
        case "Identifier":
          return isCounterIdentifier(node, counter) && value !== null && (value === undefined || isCounterAdvanceValue(value, counter));
        case "ObjectPattern":
          return node.properties.some(property => {
            if (property.type !== "Property") return patternAdvancesCounter(property, value, counter);
            let assignedValue: TSESTree.Expression | null | undefined;
            if (value?.type === "ObjectExpression" && value.properties.every(candidate => candidate.type === "Property" && candidate.kind === "init" && propertyKey(candidate) !== undefined) && propertyKey(property) !== undefined) {
              const assignedProperty = [...value.properties].reverse().find(candidate => candidate.type === "Property" && propertyKey(candidate) === propertyKey(property));
              assignedValue = assignedProperty?.type === "Property" ? (assignedProperty.value as TSESTree.Expression) : null;
            }
            return patternAdvancesCounter(property.value, assignedValue, counter);
          });
        case "ArrayPattern":
          return node.elements.some((element, index) => {
            if (element === null) return false;
            const assignedValue = value?.type === "ArrayExpression" && !value.elements.some(candidate => candidate?.type === "SpreadElement") ? (value.elements[index] ?? null) : undefined;
            return patternAdvancesCounter(element, assignedValue?.type === "SpreadElement" ? undefined : assignedValue, counter);
          });
        case "AssignmentPattern":
          return patternAdvancesCounter(node.left, value === null ? node.right : value, counter);
        case "RestElement":
          return patternAdvancesCounter(node.argument, undefined, counter);
        default:
          return false;
      }
    }

    function isCounterReassignment(node: TSESTree.AssignmentExpression, counter: TSESTree.VariableDeclarator): boolean {
      if (node.left.type === "Identifier") return isCounterIdentifier(node.left, counter) && isCounterAdvanceAssignment(node, counter);
      return (node.left.type === "ObjectPattern" || node.left.type === "ArrayPattern") && patternAdvancesCounter(node.left, node.right, counter);
    }

    function hasCounterAdvance(loop: PaginationLoop, counter: TSESTree.VariableDeclarator): boolean {
      return (
        updates.some(node => node.operator === "++" && node.argument.type === "Identifier" && isCounterIdentifier(node.argument, counter) && isWithin(node, loop.body) && !isInNestedFunction(node, loop)) ||
        assignments.some(node => isCounterReassignment(node, counter) && isWithin(node, loop.body) && !isInNestedFunction(node, loop)) ||
        declarations.some(node => node.parent.type === "VariableDeclaration" && node.parent.kind === "var" && node.init && patternAdvancesCounter(node.id, node.init, counter) && isWithin(node, loop.body) && !isInNestedFunction(node, loop))
      );
    }

    function continueTarget(node: TSESTree.ContinueStatement): TSESTree.Node | undefined {
      for (let parent: TSESTree.Node | undefined = node.parent; parent; parent = parent.parent) {
        if (node.label) {
          if (parent.type === "LabeledStatement" && parent.label.name === node.label.name) {
            let target: TSESTree.Node = parent.body;
            while (target.type === "LabeledStatement") target = target.body;
            return target;
          }
        } else if (parent.type === "WhileStatement" || parent.type === "DoWhileStatement" || parent.type === "ForStatement" || parent.type === "ForInStatement" || parent.type === "ForOfStatement") {
          return parent;
        }
      }
      return undefined;
    }

    function recordNode(node: TSESTree.Node): void {
      for (const segment of activeSegments) {
        const nodes = segmentNodes.get(segment) ?? [];
        nodes.push(node);
        segmentNodes.set(segment, nodes);
      }
    }

    function hasUnadvancedBackEdge(loop: PaginationLoop, counter: TSESTree.VariableDeclarator): boolean {
      const edges = loopBackEdges.get(loop) ?? [];
      const visited = new Set<Segment>();
      const pending = [...(loopEntries.get(loop) ?? [])];
      while (pending.length) {
        const segment = pending.pop()!;
        if (visited.has(segment)) continue;
        visited.add(segment);
        const nodes = segmentNodes.get(segment) ?? [];
        if (
          nodes.some(
            node =>
              (node.type === "UpdateExpression" && node.operator === "++" && node.argument.type === "Identifier" && isCounterIdentifier(node.argument, counter)) ||
              (node.type === "AssignmentExpression" && isCounterReassignment(node, counter)) ||
              (node.type === "VariableDeclarator" && node.parent.type === "VariableDeclaration" && node.parent.kind === "var" && node.init && patternAdvancesCounter(node.id, node.init, counter))
          )
        )
          continue;
        if (edges.some(([from]) => from === segment)) return true;
        for (const next of segment.nextSegments) {
          if ((segmentNodes.get(next) ?? []).some(node => isWithin(node, loop.body)) && !edges.some(([from, to]) => from === segment && to === next)) pending.push(next);
        }
      }
      return false;
    }

    function checkLoop(node: PaginationLoop): void {
      if (node.body.type !== "BlockStatement" || !hasBreak(node)) return;

      for (const counter of getCountersImmediatelyBefore(node)) {
        const name = (counter.id as TSESTree.Identifier).name;
        const reference = findCounterReference(node, counter);
        const hasAdvance = hasCounterAdvance(node, counter);
        if (reference && (!hasAdvance || hasUnadvancedBackEdge(node, counter))) {
          const body = node.body;
          const lastStatement = body.body[body.body.length - 1];
          const closingBrace = sourceCode.getLastToken(body);
          const lastToken = closingBrace && sourceCode.getTokenBefore(closingBrace, { includeComments: true });
          const canSuggest =
            !hasAdvance &&
            !continues.some(continueNode => continueTarget(continueNode) === node && isWithin(continueNode, body)) &&
            lastStatement &&
            canFallThrough(lastStatement) &&
            closingBrace &&
            lastToken &&
            !sourceCode.getScope(body).set.has(name);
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
    }

    const codePathListeners = {
      onCodePathStart() {
        segmentStack.push(new Set(activeSegments));
        activeSegments.clear();
      },
      onCodePathEnd() {
        activeSegments.clear();
        for (const segment of segmentStack.pop() ?? []) activeSegments.add(segment);
      },
      onCodePathSegmentStart(segment: Segment, node: TSESTree.Node) {
        activeSegments.add(segment);
        recordNode(node);
      },
      onCodePathSegmentEnd(segment: Segment) {
        activeSegments.delete(segment);
      },
      onCodePathSegmentLoop(from: Segment, to: Segment, node: TSESTree.Node) {
        const target = node.type === "ContinueStatement" ? continueTarget(node) : node;
        if (target?.type === "WhileStatement" || target?.type === "ForStatement") {
          const edges = loopBackEdges.get(target) ?? [];
          edges.push([from, to]);
          loopBackEdges.set(target, edges);
        }
      },
    } as unknown as TSESLint.RuleListener;

    return {
      ...codePathListeners,
      BlockStatement(node) {
        if (node.parent?.type === "WhileStatement" || node.parent?.type === "ForStatement") {
          loopEntries.set(node.parent, [...activeSegments]);
        }
      },
      AssignmentExpression(node) {
        assignments.push(node);
      },
      "AssignmentExpression:exit"(node) {
        recordNode(node);
      },
      ArrowFunctionExpression(node) {
        functions.push(node);
      },
      BreakStatement(node) {
        breaks.push(node);
      },
      ContinueStatement(node) {
        continues.push(node);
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
      "UpdateExpression:exit"(node) {
        recordNode(node);
      },
      VariableDeclarator(node) {
        declarations.push(node);
      },
      "VariableDeclarator:exit"(node) {
        recordNode(node);
      },
      "WhileStatement:exit"(node) {
        if (node.test.type === "Literal" && ["boolean", "number", "string"].includes(typeof node.test.value) && Boolean(node.test.value)) checkLoop(node);
      },
      "ForStatement:exit"(node) {
        if (!node.init && !node.test && !node.update) checkLoop(node);
      },
    };
  },
});
