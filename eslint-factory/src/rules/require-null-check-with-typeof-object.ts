import { AST_NODE_TYPES, ASTUtils, ESLintUtils, TSESLint, TSESTree } from "@typescript-eslint/utils";

const createRule = ESLintUtils.RuleCreator(name => `https://github.com/github/gh-aw/tree/main/eslint-factory#${name}`);

const EQUALITY_OPERATORS = new Set(["===", "!==", "==", "!="]);
const TYPEOF_OBJECT_OPERATORS = new Set(["===", "=="]);

/** Source-level name of an identifier or member chain with identifier/literal keys; null for other expressions. */
function subjectText(node: TSESTree.Node, sourceCode: TSESLint.SourceCode): string | null {
  let current: TSESTree.Node = node;
  while (current.type === AST_NODE_TYPES.ChainExpression) current = current.expression;
  if (current.type === AST_NODE_TYPES.Identifier) return current.name;
  if (current.type === AST_NODE_TYPES.ThisExpression) return "this";
  if (current.type === AST_NODE_TYPES.MemberExpression) {
    const objectText = subjectText(current.object, sourceCode);
    if (objectText === null) return null;
    if (current.computed && (current.property.type === AST_NODE_TYPES.Identifier || current.property.type === AST_NODE_TYPES.Literal)) {
      return sourceCode.getText(current);
    }
    if (!current.computed && current.property.type === AST_NODE_TYPES.Identifier) return `${objectText}.${current.property.name}`;
  }
  return null;
}

function isNullish(node: TSESTree.Node): boolean {
  return (node.type === AST_NODE_TYPES.Literal && node.value === null && node.raw === "null") || (node.type === AST_NODE_TYPES.Identifier && node.name === "undefined");
}

/** Matches `typeof <subject> <op> "object"` in either operand order. */
function matchTypeofObject(node: TSESTree.BinaryExpression, sourceCode: TSESLint.SourceCode): { text: string; operator: string; subject: TSESTree.Expression } | null {
  if (!TYPEOF_OBJECT_OPERATORS.has(node.operator)) return null;
  const isObjectLiteral = (n: TSESTree.Node) => n.type === AST_NODE_TYPES.Literal && n.value === "object";
  const typeofSide = isObjectLiteral(node.right) ? node.left : isObjectLiteral(node.left) ? node.right : null;
  if (!typeofSide || typeofSide.type !== AST_NODE_TYPES.UnaryExpression || typeofSide.operator !== "typeof") return null;
  const text = subjectText(typeofSide.argument, sourceCode);
  return text === null ? null : { text, operator: node.operator, subject: typeofSide.argument };
}

type GuardEffect = "nonNull" | "nullish" | null;

/** Describes whether a true result from `node` proves `text` non-null or nullish. */
function guardEffect(node: TSESTree.Node, text: string, sourceCode: TSESLint.SourceCode): GuardEffect {
  if (node.type === AST_NODE_TYPES.UnaryExpression && node.operator === "!") {
    const effect = guardEffect(node.argument, text, sourceCode);
    return effect === "nonNull" ? "nullish" : effect === "nullish" ? "nonNull" : null;
  }
  if (node.type === AST_NODE_TYPES.CallExpression && node.callee.type === AST_NODE_TYPES.Identifier && node.callee.name === "Boolean" && node.arguments.length === 1) {
    return subjectText(node.arguments[0], sourceCode) === text ? "nonNull" : null;
  }
  if (node.type === AST_NODE_TYPES.BinaryExpression && EQUALITY_OPERATORS.has(node.operator)) {
    const other = isNullish(node.right) ? node.left : isNullish(node.left) ? node.right : null;
    if (other === null || subjectText(other, sourceCode) !== text) return null;
    const nullLiteral = (node.left.type === AST_NODE_TYPES.Literal && node.left.value === null) || (node.right.type === AST_NODE_TYPES.Literal && node.right.value === null);
    if (nullLiteral) {
      return node.operator === "!=" || node.operator === "!==" ? "nonNull" : "nullish";
    }
    if (node.operator === "==") return "nullish";
    if (node.operator === "!=") return "nonNull";
    return null;
  }
  return subjectText(node, sourceCode) === text ? "nonNull" : null;
}

/** True when a conjunction guards the `typeof` check with a test for `text`. */
function hasSameExpressionGuard(node: TSESTree.Node, text: string, sourceCode: TSESLint.SourceCode): boolean {
  let chain = node;
  while (chain.parent?.type === AST_NODE_TYPES.LogicalExpression && chain.parent.operator === "&&") {
    chain = chain.parent;
  }
  const operands: TSESTree.Node[] = [];
  const flattenAnd = (current: TSESTree.Node) => {
    if (current.type === AST_NODE_TYPES.LogicalExpression && current.operator === "&&") {
      flattenAnd(current.left);
      flattenAnd(current.right);
    } else {
      operands.push(current);
    }
  };
  flattenAnd(chain);
  const nodeIndex = operands.indexOf(node);
  const isGuardSyntax = (candidate: TSESTree.Node) =>
    guardEffect(candidate, text, sourceCode) !== null ||
    (candidate.type === AST_NODE_TYPES.BinaryExpression &&
      EQUALITY_OPERATORS.has(candidate.operator) &&
      ((isNullish(candidate.left) && subjectText(candidate.right, sourceCode) === text) || (isNullish(candidate.right) && subjectText(candidate.left, sourceCode) === text)));
  if (nodeIndex >= 0) {
    for (let index = 0; index < operands.length; index++) {
      if (index === nodeIndex || guardEffect(operands[index], text, sourceCode) !== "nonNull") continue;
      if (index < nodeIndex || operands.slice(nodeIndex + 1, index).every(isGuardSyntax)) return true;
    }
  }

  return false;
}

function canSuggestNullCheck(node: TSESTree.BinaryExpression, sourceCode: TSESLint.SourceCode): boolean {
  const isTestExpression = (candidate: TSESTree.Node) =>
    (candidate.parent?.type === AST_NODE_TYPES.IfStatement && candidate.parent.test === candidate) || (candidate.parent?.type === AST_NODE_TYPES.ConditionalExpression && candidate.parent.test === candidate);

  let current: TSESTree.Node = node;
  let negationCount = 0;
  while (current.parent?.type === AST_NODE_TYPES.UnaryExpression && current.parent.operator === "!") {
    current = current.parent;
    negationCount++;
  }
  const negated = current !== node;
  let inLogicalChain = false;
  while (current.parent?.type === AST_NODE_TYPES.LogicalExpression) {
    const parent: TSESTree.LogicalExpression = current.parent;
    if (parent.operator !== "&&") return false;
    inLogicalChain = true;
    current = parent;
  }

  if (negated) {
    return negationCount % 2 === 1 && !inLogicalChain && current.parent?.type === AST_NODE_TYPES.IfStatement && current.parent.test === current && exitsUnconditionally(current.parent.consequent);
  }
  if (!inLogicalChain) return isTestExpression(current);
  if (sourceCode.getTokens(current).some(token => token.value === "||")) return false;
  return isTestExpression(current) || (current.parent?.type === AST_NODE_TYPES.VariableDeclarator && current.parent.init === current) || (current.parent?.type === AST_NODE_TYPES.ReturnStatement && current.parent.argument === current);
}

function exitsUnconditionally(statement: TSESTree.Statement): boolean {
  if (statement.type === AST_NODE_TYPES.ReturnStatement || statement.type === AST_NODE_TYPES.ThrowStatement || statement.type === AST_NODE_TYPES.BreakStatement || statement.type === AST_NODE_TYPES.ContinueStatement) return true;
  return statement.type === AST_NODE_TYPES.BlockStatement && statement.body.length > 0 && exitsUnconditionally(statement.body[statement.body.length - 1]);
}

function enclosingFunction(node: TSESTree.Node): TSESTree.FunctionDeclaration | TSESTree.FunctionExpression | TSESTree.ArrowFunctionExpression | null {
  let current: TSESTree.Node | undefined = node.parent;
  while (current) {
    if (current.type === AST_NODE_TYPES.FunctionDeclaration || current.type === AST_NODE_TYPES.FunctionExpression || current.type === AST_NODE_TYPES.ArrowFunctionExpression) {
      return current;
    }
    current = current.parent;
  }
  return null;
}

function contains(outer: TSESTree.Node, inner: TSESTree.Node): boolean {
  return outer.range[0] <= inner.range[0] && outer.range[1] >= inner.range[1];
}

function isLoop(node: TSESTree.Node): node is TSESTree.ForStatement | TSESTree.ForInStatement | TSESTree.ForOfStatement | TSESTree.WhileStatement | TSESTree.DoWhileStatement {
  return (
    node.type === AST_NODE_TYPES.ForStatement || node.type === AST_NODE_TYPES.ForInStatement || node.type === AST_NODE_TYPES.ForOfStatement || node.type === AST_NODE_TYPES.WhileStatement || node.type === AST_NODE_TYPES.DoWhileStatement
  );
}

function writeMayPrecede(write: TSESTree.Node, node: TSESTree.Node): boolean {
  for (let ancestor = node.parent; ancestor; ancestor = ancestor.parent) {
    if (
      ancestor.type === AST_NODE_TYPES.AssignmentExpression &&
      (ancestor.left.type === AST_NODE_TYPES.ArrayPattern || ancestor.left.type === AST_NODE_TYPES.ObjectPattern) &&
      contains(ancestor.left, node) &&
      contains(ancestor.right, write)
    )
      return true;
    if (ancestor.type === AST_NODE_TYPES.VariableDeclarator && ancestor.init && contains(ancestor.id, node) && contains(ancestor.init, write)) return true;
    if ((ancestor.type === AST_NODE_TYPES.ForInStatement || ancestor.type === AST_NODE_TYPES.ForOfStatement) && contains(ancestor.right, node) && contains(ancestor.left, write)) return false;
  }
  if (write.range[0] < node.range[0]) {
    for (let ancestor = write.parent; ancestor; ancestor = ancestor.parent) {
      if (ancestor.type === AST_NODE_TYPES.AssignmentPattern && contains(ancestor.right, node)) return false;
      if (ancestor.type === AST_NODE_TYPES.AssignmentExpression || ancestor.type === AST_NODE_TYPES.VariableDeclarator) {
        const target = ancestor.type === AST_NODE_TYPES.AssignmentExpression ? ancestor.left : ancestor.id;
        if (contains(ancestor, node) && contains(target, write)) return contains(target, node);
        break;
      }
    }
    return true;
  }
  for (let ancestor = node.parent; ancestor && !enclosingFunctionBoundary(ancestor); ancestor = ancestor.parent) {
    if (isLoop(ancestor) && contains(ancestor, write)) {
      if ((ancestor.type === AST_NODE_TYPES.ForInStatement || ancestor.type === AST_NODE_TYPES.ForOfStatement) && contains(ancestor.right, node)) continue;
      return true;
    }
  }
  return false;
}

function enclosingFunctionBoundary(node: TSESTree.Node): boolean {
  return node.type === AST_NODE_TYPES.FunctionDeclaration || node.type === AST_NODE_TYPES.FunctionExpression || node.type === AST_NODE_TYPES.ArrowFunctionExpression;
}

function isMemberWrite(target: TSESTree.Node): boolean {
  let candidate = target;
  while (
    candidate.parent?.type === AST_NODE_TYPES.ArrayPattern ||
    candidate.parent?.type === AST_NODE_TYPES.ObjectPattern ||
    candidate.parent?.type === AST_NODE_TYPES.RestElement ||
    candidate.parent?.type === AST_NODE_TYPES.AssignmentPattern ||
    (candidate.parent?.type === AST_NODE_TYPES.Property && candidate.parent.value === candidate && candidate.parent.parent.type === AST_NODE_TYPES.ObjectPattern)
  )
    candidate = candidate.parent;
  const parent = candidate.parent;
  return (
    !!parent &&
    ((parent.type === AST_NODE_TYPES.AssignmentExpression && parent.left === candidate) ||
      (parent.type === AST_NODE_TYPES.UpdateExpression && parent.argument === candidate) ||
      (parent.type === AST_NODE_TYPES.UnaryExpression && parent.operator === "delete") ||
      ((parent.type === AST_NODE_TYPES.ForInStatement || parent.type === AST_NODE_TYPES.ForOfStatement) && parent.left === candidate))
  );
}

/** Earlier guards count only when a top-level early exit excludes null before this check. */
function hasEarlierExitGuard(node: TSESTree.Node, text: string, subject: TSESTree.Expression, sourceCode: TSESLint.SourceCode): boolean {
  const fn = enclosingFunction(node);
  if (!fn || fn.body.type !== AST_NODE_TYPES.BlockStatement) return false;
  let root: TSESTree.Node = subject;
  const keys: TSESTree.Identifier[] = [];
  const paths = new Set<string>();
  while (root.type === AST_NODE_TYPES.ChainExpression || root.type === AST_NODE_TYPES.MemberExpression) {
    if (root.type === AST_NODE_TYPES.ChainExpression) {
      root = root.expression;
    } else {
      const path = subjectText(root, sourceCode);
      if (path) paths.add(path);
      if (root.computed && root.property.type === AST_NODE_TYPES.Identifier) keys.push(root.property);
      root = root.object;
    }
  }
  const identifiers = root.type === AST_NODE_TYPES.Identifier ? [root, ...keys] : keys;
  const references = identifiers.flatMap(identifier => {
    const scope = sourceCode.getScope(identifier);
    return ASTUtils.findVariable(scope, identifier)?.references ?? sourceCode.getScope(fn).through.filter(ref => ref.identifier.name === identifier.name);
  });
  const writes: { identifier: TSESTree.Node; isWrite: boolean; memberRoot: boolean }[] = references.map(ref => ({
    identifier: ref.identifier,
    isWrite: ref.isWrite(),
    memberRoot: root.type === AST_NODE_TYPES.Identifier && ref.identifier.name === root.name,
  }));
  if (root.type === AST_NODE_TYPES.ThisExpression) {
    const visit = (current: TSESTree.Node) => {
      if (current !== fn.body && enclosingFunctionBoundary(current) && current.type !== AST_NODE_TYPES.ArrowFunctionExpression) return;
      if (current.type === AST_NODE_TYPES.ThisExpression) writes.push({ identifier: current, isWrite: false, memberRoot: true });
      for (const key of sourceCode.visitorKeys[current.type] ?? []) {
        const child = (current as unknown as Record<string, unknown>)[key];
        if (Array.isArray(child))
          child.forEach(item => {
            if (item && typeof item === "object" && "type" in item) visit(item as TSESTree.Node);
          });
        else if (child && typeof child === "object" && "type" in child) visit(child as TSESTree.Node);
      }
    };
    visit(fn.body);
  }
  return fn.body.body.some(
    statement =>
      statement.range[1] < node.range[0] &&
      statement.type === AST_NODE_TYPES.IfStatement &&
      guardEffect(statement.test, text, sourceCode) === "nullish" &&
      exitsUnconditionally(statement.consequent) &&
      !writes.some(ref => {
        let target: TSESTree.Node = ref.identifier;
        if (!ref.isWrite) {
          if (!ref.memberRoot) return false;
          while (target.parent?.type === AST_NODE_TYPES.MemberExpression && target.parent.object === target) {
            target = target.parent;
            if (paths.has(subjectText(target, sourceCode) ?? "") && isMemberWrite(target)) break;
          }
          if (target === ref.identifier || !paths.has(subjectText(target, sourceCode) ?? "") || !isMemberWrite(target)) return false;
        }
        let writeFunction = enclosingFunction(ref.identifier);
        let execution: TSESTree.Node = target;
        while (writeFunction && writeFunction !== fn) {
          if (writeFunction.generator) return false;
          if (writeFunction.parent.type === AST_NODE_TYPES.CallExpression && writeFunction.parent.callee === writeFunction) {
            execution = writeFunction.parent;
          } else {
            const name =
              writeFunction.type === AST_NODE_TYPES.FunctionDeclaration
                ? writeFunction.id
                : writeFunction.parent.type === AST_NODE_TYPES.VariableDeclarator && writeFunction.parent.id.type === AST_NODE_TYPES.Identifier
                  ? writeFunction.parent.id
                  : null;
            if (!name) return false;
            const variable = ASTUtils.findVariable(sourceCode.getScope(name), name);
            const outerFunction = enclosingFunction(writeFunction);
            const call = variable?.references.find(
              reference =>
                reference.isRead() &&
                reference.identifier.parent.type === AST_NODE_TYPES.CallExpression &&
                reference.identifier.parent.callee === reference.identifier &&
                enclosingFunction(reference.identifier) === outerFunction &&
                reference.identifier.range[0] > statement.range[1] &&
                writeMayPrecede(reference.identifier, node)
            );
            if (!call) return false;
            execution = call.identifier.parent.type === AST_NODE_TYPES.CallExpression && call.identifier.parent.callee === call.identifier ? call.identifier.parent : call.identifier;
          }
          writeFunction = enclosingFunction(writeFunction);
        }
        if (execution.range[0] <= statement.range[1]) return false;
        if (execution.type === AST_NODE_TYPES.CallExpression && contains(execution, node)) return false;
        return writeMayPrecede(execution, node);
      })
  );
}

/** Only propagate guards for stable identifier bindings, not mutable property accesses. */
function hasEnclosingGuard(node: TSESTree.Node, subject: TSESTree.Expression, text: string, sourceCode: TSESLint.SourceCode): boolean {
  if (subject.type !== AST_NODE_TYPES.Identifier) return false;
  if (!sourceCode.scopeManager?.globalScope) return false;
  const variable = ASTUtils.findVariable(sourceCode.getScope(subject), subject);
  const references = variable?.references ?? sourceCode.scopeManager.globalScope.through.filter(reference => reference.identifier.name === text);
  let crossedFunction = false;

  const stableSince = (test: TSESTree.Node) => {
    if (ASTUtils.findVariable(sourceCode.getScope(test), text) !== variable) return false;
    return !references.some(reference => reference.isWrite() && (reference.identifier.range[0] >= test.range[0] || (crossedFunction && !reference.init)));
  };

  let current: TSESTree.Node = node;
  while (current.parent) {
    const parent: TSESTree.Node = current.parent;
    if (parent.type === AST_NODE_TYPES.IfStatement || parent.type === AST_NODE_TYPES.ConditionalExpression) {
      const effect = guardEffect(parent.test, text, sourceCode);
      if (((parent.consequent === current && effect === "nonNull") || (parent.alternate === current && effect === "nullish")) && stableSince(parent.test)) return true;
    }
    if (parent.type === AST_NODE_TYPES.BlockStatement || parent.type === AST_NODE_TYPES.Program) {
      for (const statement of parent.body) {
        if (statement === current) break;
        if (statement.type === AST_NODE_TYPES.IfStatement && guardEffect(statement.test, text, sourceCode) === "nullish" && exitsUnconditionally(statement.consequent) && stableSince(statement.test)) return true;
      }
    }
    if (parent.type === AST_NODE_TYPES.FunctionDeclaration) break;
    if (parent.type === AST_NODE_TYPES.FunctionExpression || parent.type === AST_NODE_TYPES.ArrowFunctionExpression) crossedFunction = true;
    current = parent;
  }
  return false;
}

export const requireNullCheckWithTypeofObjectRule = createRule({
  name: "require-null-check-with-typeof-object",
  meta: {
    type: "problem",
    hasSuggestions: true,
    docs: {
      description: 'Require a null check for the same value alongside `typeof value === "object"`, because `typeof null === "object"` and a null value would otherwise be treated as an object. Call-expression subjects are not supported.',
    },
    schema: [],
    messages: {
      missingNullCheck: '`typeof {{subject}} {{operator}} "object"` is true for null; add `{{subject}} !== null` (or exit early on null).',
      addNullCheck: "Add a null check before this typeof expression.",
    },
  },
  defaultOptions: [],
  create(context: Readonly<TSESLint.RuleContext<"missingNullCheck" | "addNullCheck", []>>) {
    return {
      BinaryExpression(node: TSESTree.BinaryExpression) {
        const match = matchTypeofObject(node, context.sourceCode);
        if (!match) return;

        if (
          hasSameExpressionGuard(node, match.text, context.sourceCode) ||
          hasEarlierExitGuard(node, match.text, match.subject, context.sourceCode) ||
          hasEnclosingGuard(node, match.subject, match.text, context.sourceCode)
        )
          return;

        const subject = context.sourceCode.getText(match.subject);
        context.report({
          node,
          messageId: "missingNullCheck",
          data: { subject, operator: match.operator },
          ...(canSuggestNullCheck(node, context.sourceCode)
            ? {
                suggest: [
                  {
                    messageId: "addNullCheck" as const,
                    fix(fixer: TSESLint.RuleFixer) {
                      const guarded = `${subject} !== null && ${context.sourceCode.getText(node)}`;
                      const needsParens = node.parent.type === AST_NODE_TYPES.UnaryExpression;
                      return fixer.replaceText(node, needsParens ? `(${guarded})` : guarded);
                    },
                  },
                ],
              }
            : {}),
        });
      },
    };
  },
});
