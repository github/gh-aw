import { AST_NODE_TYPES, ASTUtils, ESLintUtils, TSESTree } from "@typescript-eslint/utils";
import { buildTryCatchSuggestion, SAFE_WRAPPABLE_STATEMENT_TYPES } from "./try-catch-rule-utils";

const createRule = ESLintUtils.RuleCreator(name => `https://github.com/github/gh-aw/tree/main/eslint-factory#${name}`);
const SYNCHRONOUS_ARRAY_METHODS = new Set(["map", "forEach", "filter", "reduce", "reduceRight", "some", "every", "find", "findIndex", "findLast", "findLastIndex", "flatMap", "sort", "toSorted"]);

export const requireNewUrlTryCatchRule = createRule({
  name: "require-new-url-try-catch",
  meta: {
    type: "problem",
    hasSuggestions: true,
    docs: {
      description:
        "Require new URL(variable) calls in actions/setup/js scripts to be wrapped in try/catch. " +
        "The URL constructor throws a TypeError when given an invalid or relative URL string. " +
        "Without a call-site try/catch, the entrypoint-level catch produces a generic engine-level stack instead of a specific message that preserves the error as `{ cause }`.",
    },
    schema: [],
    messages: {
      requireTryCatch:
        "Wrap new URL({{args}}){{position}} in try/catch — the URL constructor throws TypeError for invalid or relative URLs; " +
        "without a call-site try/catch, you lose the original error context and get a generic engine-level stack instead of a specific message with `{ cause }`.",
      wrapInTryCatch: "Wrap in try { ... } catch { ... } and re-throw with { cause: err } to preserve context.",
    },
  },
  defaultOptions: [],
  create(context) {
    const sourceCode = context.sourceCode;
    type SourceCodeScope = ReturnType<typeof sourceCode.getScope>;

    /** Returns true when name is bound by a local definition, meaning it shadows the global. */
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

    function isUrlModule(value: unknown): boolean {
      return value === "url" || value === "node:url";
    }

    function isUrlProperty(node: TSESTree.Node, computed: boolean): boolean {
      return (!computed && node.type === AST_NODE_TYPES.Identifier && node.name === "URL") || (node.type === AST_NODE_TYPES.Literal && node.value === "URL");
    }

    function resolveUrlBinding(node: TSESTree.Node, seen = new Set<TSESTree.Node>()): "module" | "constructor" | null {
      if (node.type === AST_NODE_TYPES.CallExpression && node.callee.type === AST_NODE_TYPES.Identifier && node.callee.name === "require" && node.arguments.length === 1) {
        const binding = ASTUtils.findVariable(sourceCode.getScope(node.callee), node.callee);
        const references = binding ? binding.references : sourceCode.getScope(sourceCode.ast).through.filter(ref => ref.identifier.name === "require");
        return !binding?.defs.length && !references.some(ref => ref.isWrite()) && node.arguments[0].type === AST_NODE_TYPES.Literal && isUrlModule(node.arguments[0].value) ? "module" : null;
      }
      if (node.type === AST_NODE_TYPES.MemberExpression && isUrlProperty(node.property, node.computed)) {
        if (node.object.type === AST_NODE_TYPES.Identifier && ["globalThis", "global", "window"].includes(node.object.name) && !hasLocalBinding(node.object, node.object.name)) return "constructor";
        return resolveUrlBinding(node.object, seen) === "module" ? "constructor" : null;
      }
      if (node.type !== AST_NODE_TYPES.Identifier) return null;

      const variable = ASTUtils.findVariable(sourceCode.getScope(node), node);
      if (!variable?.defs.length) return node.name === "URL" ? "constructor" : null;
      if (variable.defs.length !== 1 || variable.references.some(ref => ref.isWrite() && !ref.init)) return null;
      const def = variable.defs[0];
      if (seen.has(def.node)) return null;
      seen.add(def.node);
      if (def.type === "ImportBinding" && def.parent.type === AST_NODE_TYPES.ImportDeclaration && isUrlModule(def.parent.source.value)) {
        if (def.node.type === AST_NODE_TYPES.ImportNamespaceSpecifier || def.node.type === AST_NODE_TYPES.ImportDefaultSpecifier) return "module";
        if (def.node.type === AST_NODE_TYPES.ImportSpecifier) {
          const imported = def.node.imported.type === AST_NODE_TYPES.Identifier ? def.node.imported.name : def.node.imported.value;
          return imported === "URL" ? "constructor" : imported === "default" ? "module" : null;
        }
      }
      if (def.type !== "Variable") return null;
      const init = def.node.init;
      if (!init) return null;
      if (def.node.id.type === AST_NODE_TYPES.Identifier) return resolveUrlBinding(init, seen);
      if (def.node.id.type !== AST_NODE_TYPES.ObjectPattern || resolveUrlBinding(init, seen) !== "module") return null;
      return def.node.id.properties.some(property => {
        if (property.type !== AST_NODE_TYPES.Property || !isUrlProperty(property.key, property.computed)) return false;
        const value = property.value.type === AST_NODE_TYPES.AssignmentPattern ? property.value.left : property.value;
        return value.type === AST_NODE_TYPES.Identifier && value.name === node.name;
      })
        ? "constructor"
        : null;
    }

    function isInsideTryBlock(node: TSESTree.Node): boolean {
      const ancestors = sourceCode.getAncestors(node);

      for (let i = ancestors.length - 1; i >= 0; i--) {
        const ancestor = ancestors[i];

        if (ancestor.type === "TryStatement" && ancestor.handler != null) {
          const block = ancestor.block;
          if (node.range != null && block.range != null && node.range[0] >= block.range[0] && node.range[1] <= block.range[1]) {
            return true;
          }
        }

        if (ancestor.type === AST_NODE_TYPES.FunctionDeclaration) return false;
        if (ancestor.type === AST_NODE_TYPES.FunctionExpression || ancestor.type === AST_NODE_TYPES.ArrowFunctionExpression) {
          const parent = ancestor.parent;
          const synchronousCall =
            !ancestor.async &&
            !ancestor.generator &&
            parent?.type === AST_NODE_TYPES.CallExpression &&
            (parent.callee === ancestor ||
              (parent.arguments[0] === ancestor &&
                parent.callee.type === AST_NODE_TYPES.MemberExpression &&
                !parent.callee.computed &&
                parent.callee.property.type === AST_NODE_TYPES.Identifier &&
                SYNCHRONOUS_ARRAY_METHODS.has(parent.callee.property.name)));
          if (!synchronousCall) return false;
        }
      }

      return false;
    }

    function findEnclosingStatement(node: TSESTree.Node): TSESTree.Statement | null {
      const ancestors = sourceCode.getAncestors(node);
      for (let i = ancestors.length - 1; i >= 0; i--) {
        const ancestor = ancestors[i];
        if (ancestor.type === AST_NODE_TYPES.FunctionDeclaration || ancestor.type === AST_NODE_TYPES.FunctionExpression || ancestor.type === AST_NODE_TYPES.ArrowFunctionExpression) {
          return null;
        }
        if (SAFE_WRAPPABLE_STATEMENT_TYPES.has(ancestor.type) || ancestor.type === AST_NODE_TYPES.VariableDeclaration) {
          return ancestor as TSESTree.Statement;
        }
      }
      return null;
    }

    function canSuggestHoistedDeclaration(stmt: TSESTree.Statement, node: TSESTree.NewExpression): stmt is TSESTree.VariableDeclaration {
      if (stmt.type !== AST_NODE_TYPES.VariableDeclaration || (stmt.kind !== "const" && stmt.kind !== "let") || stmt.declarations.length !== 1) {
        return false;
      }

      const declarator = stmt.declarations[0];
      if (declarator.id.type !== AST_NODE_TYPES.Identifier || declarator.init !== node) {
        return false;
      }

      const body = stmt.parent;
      if (
        body?.type !== AST_NODE_TYPES.BlockStatement ||
        !body.body.includes(stmt) ||
        (body.parent?.type !== AST_NODE_TYPES.FunctionDeclaration && body.parent?.type !== AST_NODE_TYPES.FunctionExpression && body.parent?.type !== AST_NODE_TYPES.ArrowFunctionExpression) ||
        body.parent.body !== body
      ) {
        return false;
      }

      const statementEnd = stmt.range?.[1];
      if (statementEnd === undefined) return false;

      const references = sourceCode.getDeclaredVariables(stmt).flatMap(variable => variable.references);
      return (
        references.some(reference => reference.isRead() && (reference.identifier.range?.[0] ?? -1) > statementEnd) &&
        references.every(reference => {
          if (reference.init) return true;
          const referenceStart = reference.identifier.range?.[0];
          return referenceStart !== undefined && referenceStart > statementEnd;
        })
      );
    }

    /** Returns true when an expression is a compile-time constant string. */
    function isStaticStringExpression(arg: TSESTree.CallExpressionArgument): boolean {
      if (arg.type === AST_NODE_TYPES.Literal && typeof (arg as TSESTree.StringLiteral).value === "string") return true;
      if (arg.type === AST_NODE_TYPES.TemplateLiteral && (arg as TSESTree.TemplateLiteral).expressions.length === 0) return true;
      if (arg.type === AST_NODE_TYPES.BinaryExpression && arg.operator === "+") {
        return isStaticStringExpression(arg.left) && isStaticStringExpression(arg.right);
      }
      return false;
    }

    /** Returns true when an argument is a runtime-dynamic expression (not a compile-time constant). */
    function isDynamicArg(arg: TSESTree.CallExpressionArgument): boolean {
      return !isStaticStringExpression(arg);
    }

    /**
     * Returns true when an argument is a known-safe value that never throws in URL position.
     * `import.meta.url` is always a valid absolute URL in ES modules.
     */
    function isKnownSafeUrlArgument(arg: TSESTree.CallExpressionArgument): boolean {
      // import.meta.url is a MemberExpression: { object: MetaProperty(import.meta), property: Identifier(url) }
      if (arg.type !== AST_NODE_TYPES.MemberExpression) return false;
      const memberExpr = arg as TSESTree.MemberExpression;
      if (memberExpr.computed) return false;
      if (memberExpr.property.type !== AST_NODE_TYPES.Identifier || (memberExpr.property as TSESTree.Identifier).name !== "url") return false;
      if (memberExpr.object.type !== AST_NODE_TYPES.MetaProperty) return false;
      const metaProp = memberExpr.object as TSESTree.MetaProperty;
      return metaProp.meta.name === "import" && metaProp.property.name === "meta";
    }

    return {
      NewExpression(node) {
        if (resolveUrlBinding(node.callee) !== "constructor") return;

        const firstArg = node.arguments[0];
        const secondArg = node.arguments[1];

        // `new URL()` with zero arguments always throws TypeError at runtime — always flag it.
        const noArgs = firstArg === undefined;
        // Flag when the first argument is a runtime-dynamic expression, excluding known-safe
        // values such as import.meta.url.
        const firstArgDynamic = !noArgs && !isKnownSafeUrlArgument(firstArg) && isDynamicArg(firstArg);
        // Flag when the second (base) argument is dynamic and not a known-safe value such as
        // import.meta.url. An invalid base throws the same TypeError as an invalid URL string.
        const secondArgDynamic = secondArg !== undefined && !isKnownSafeUrlArgument(secondArg) && isDynamicArg(secondArg);

        if (!noArgs && !firstArgDynamic && !secondArgDynamic) return;

        if (isInsideTryBlock(node)) return;

        const argsText = node.arguments.map(arg => sourceCode.getText(arg)).join(", ");
        const position = noArgs ? "" : firstArgDynamic ? " (first argument)" : " (base argument)";
        const stmt = findEnclosingStatement(node);

        context.report({
          node,
          messageId: "requireTryCatch",
          data: { args: argsText, position },
          suggest: stmt
            ? SAFE_WRAPPABLE_STATEMENT_TYPES.has(stmt.type) || canSuggestHoistedDeclaration(stmt, node)
              ? [
                  {
                    messageId: "wrapInTryCatch",
                    fix(fixer) {
                      const startLine = stmt.loc?.start.line;
                      const stmtLine = startLine !== undefined ? (sourceCode.lines[startLine - 1] ?? "") : "";
                      const indent = stmtLine.match(/^(\s*)/)?.[1] ?? "";
                      if (canSuggestHoistedDeclaration(stmt, node)) {
                        const declarator = stmt.declarations[0];
                        const identifier = declarator.id as TSESTree.Identifier;
                        const name = identifier.name;
                        const identifierText = sourceCode.getText(identifier);
                        const initText = sourceCode.getText(declarator.init as TSESTree.Node);
                        const wrappedAssignment = buildTryCatchSuggestion(`${name} = ${initText};`, {
                          indent,
                          todoComment: "TODO: handle invalid URL for this new URL(...) call.",
                          errorPrefix: "URL constructor call failed: ",
                        });
                        const statementRange = stmt.range;
                        if (statementRange == null) return null;
                        return fixer.replaceTextRange([statementRange[0], statementRange[1]], `let ${identifierText};\n${indent}${wrappedAssignment}`);
                      }

                      const stmtText = sourceCode.getText(stmt);
                      return fixer.replaceText(
                        stmt,
                        buildTryCatchSuggestion(stmtText, {
                          indent,
                          todoComment: "TODO: handle invalid URL for this new URL(...) call.",
                          errorPrefix: "URL constructor call failed: ",
                        })
                      );
                    },
                  },
                ]
              : []
            : [],
        });
      },
    };
  },
});
