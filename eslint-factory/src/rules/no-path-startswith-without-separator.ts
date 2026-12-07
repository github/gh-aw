import { ASTUtils, ESLintUtils, TSESTree } from "@typescript-eslint/utils";

const createRule = ESLintUtils.RuleCreator(name => `https://github.com/github/gh-aw/tree/main/eslint-factory#${name}`);

const PATH_METHODS = new Set(["resolve", "join", "normalize"]);

export const noPathStartsWithoutSeparatorRule = createRule({
  name: "no-path-startswith-without-separator",
  meta: {
    type: "problem",
    hasSuggestions: true,
    docs: {
      description: "Disallow containment checks that call startsWith with a bare path.resolve/join/normalize result, because sibling directories sharing the prefix pass the check.",
    },
    schema: [],
    messages: {
      noBarePathPrefix:
        "startsWith() with bare directory path `{{name}}` also matches sibling directories (e.g. /work/repo-evil starts with /work/repo). Compare against `root.endsWith(path.sep) ? root : root + path.sep` (and allow `=== root` separately), or use path.relative() and reject `relative === '..'`, `relative.startsWith('..' + path.sep)`, or `path.isAbsolute(relative)`.",
      appendSeparator: "Ensure the path ends with a separator (and handle the root directory separately).",
    },
  },
  defaultOptions: [],
  create(context) {
    const sourceCode = context.sourceCode;

    function pathModule(specifier: unknown): string | null {
      if (specifier === "path" || specifier === "node:path") return "module";
      if (specifier === "path/posix" || specifier === "node:path/posix") return "posix";
      if (specifier === "path/win32" || specifier === "node:path/win32") return "win32";
      return null;
    }

    function pathMember(name: string, module: string): string | null {
      if (name === "posix" || name === "win32") return name;
      if (name === "sep" || name === "dirname" || PATH_METHODS.has(name)) return `${module}:${name}`;
      return null;
    }

    function isPathModule(binding: string | null): binding is string {
      return binding === "module" || binding === "posix" || binding === "win32";
    }

    function resolvePathBinding(node: TSESTree.Node, seen = new Set<TSESTree.Node>()): string | null {
      if (node.type === "CallExpression" && node.callee.type === "Identifier" && node.callee.name === "require" && node.arguments.length === 1) {
        const arg = node.arguments[0];
        const requireBinding = ASTUtils.findVariable(sourceCode.getScope(node.callee), node.callee);
        const writes = requireBinding ? requireBinding.references : sourceCode.getScope(sourceCode.ast).through.filter(ref => ref.identifier.name === "require");
        return arg.type === "Literal" && !requireBinding?.defs.length && !writes.some(ref => ref.isWrite()) ? pathModule(arg.value) : null;
      }
      if (node.type === "MemberExpression" && !node.computed && node.property.type === "Identifier") {
        const module = resolvePathBinding(node.object, seen);
        return isPathModule(module) ? pathMember(node.property.name, module) : null;
      }
      if (node.type !== "Identifier") return null;
      const variable = ASTUtils.findVariable(sourceCode.getScope(node), node);
      if (!variable || variable.defs.length !== 1 || variable.references.some(ref => ref.isWrite() && !ref.init)) return null;
      const def = variable.defs[0];
      if (seen.has(def.node)) return null;
      seen.add(def.node);
      if (def.type === "ImportBinding" && def.parent.type === "ImportDeclaration") {
        const module = pathModule(def.parent.source.value);
        if (!module) return null;
        if (def.node.type === "ImportDefaultSpecifier" || def.node.type === "ImportNamespaceSpecifier") return module;
        if (def.node.type === "ImportSpecifier") {
          const imported = def.node.imported.type === "Identifier" ? def.node.imported.name : def.node.imported.value;
          if (typeof imported === "string") return imported === "default" ? module : pathMember(imported, module);
        }
      }
      if (def.type !== "Variable") return null;
      const declarator = def.node;
      if (!declarator.init) return null;
      if (declarator.id.type === "Identifier") return resolvePathBinding(declarator.init, seen);
      if (declarator.id.type !== "ObjectPattern") return null;
      const module = resolvePathBinding(declarator.init, seen);
      if (!isPathModule(module)) return null;
      const name = node.name;
      function resolvePattern(pattern: TSESTree.ObjectPattern, binding: string): string | null {
        for (const prop of pattern.properties) {
          if (prop.type !== "Property" || prop.computed) continue;
          const key = prop.key.type === "Identifier" ? prop.key.name : prop.key.type === "Literal" ? prop.key.value : null;
          if (typeof key !== "string") continue;
          const member = pathMember(key, binding);
          if (!member) continue;
          if (prop.value.type === "Identifier" && prop.value.name === name) return member;
          if (prop.value.type === "ObjectPattern" && isPathModule(member)) {
            const nested = resolvePattern(prop.value, member);
            if (nested) return nested;
          }
        }
        return null;
      }
      return resolvePattern(declarator.id, module);
    }

    function pathCallMethod(node: TSESTree.Node): string | null {
      if (node.type !== "CallExpression") return null;
      const method = resolvePathBinding(node.callee);
      return method && PATH_METHODS.has(method.split(":")[1]) ? method : null;
    }

    function isPathSeparator(node: TSESTree.Node, module: string): boolean {
      if (node.type === "BinaryExpression" && node.operator === "+") {
        return isPathSeparator(node.right, module);
      }
      const binding = resolvePathBinding(node);
      if (binding === `${module}:sep` || (module === "module" && binding === "posix:sep") || (module === "win32" && (binding === "module:sep" || binding === "posix:sep"))) return true;
      if (node.type === "Literal" && typeof node.value === "string") {
        return node.value.endsWith("/") || (module === "win32" && node.value.endsWith("\\"));
      }
      if (node.type === "TemplateLiteral") {
        const tail = node.quasis[node.quasis.length - 1]?.value.cooked;
        if (tail?.endsWith("/") === true || (module === "win32" && tail?.endsWith("\\") === true)) return true;
        const lastExpression = node.expressions[node.expressions.length - 1];
        return tail === "" && lastExpression != null && isPathSeparator(lastExpression, module);
      }
      return false;
    }

    function isSeparatorTerminatedPathCall(node: TSESTree.Node): boolean {
      if (node.type !== "CallExpression") return false;
      const binding = pathCallMethod(node);
      if (!binding) return false;
      const [module, method] = binding.split(":");
      const firstArgument = node.arguments[0];
      if (method === "resolve" && module !== "win32" && node.arguments.length === 1 && firstArgument?.type === "Literal" && firstArgument.value === "/") {
        return true;
      }
      if (method === "join") {
        const lastArgument = node.arguments[node.arguments.length - 1];
        return lastArgument != null && isPathSeparator(lastArgument, module);
      }
      if (method === "normalize") {
        const argument = node.arguments[0];
        return argument != null && isPathSeparator(argument, module);
      }
      return false;
    }

    function executionBoundary(node: TSESTree.Node): TSESTree.Node {
      for (let ancestor = node; ancestor.parent; ancestor = ancestor.parent) {
        if (ancestor.type === "FunctionDeclaration" || ancestor.type === "FunctionExpression" || ancestor.type === "ArrowFunctionExpression" || (ancestor.type === "PropertyDefinition" && !ancestor.static)) return ancestor;
      }
      return sourceCode.ast;
    }

    function inLoop(node: TSESTree.Node): boolean {
      const boundary = executionBoundary(node);
      for (let ancestor = node; ancestor !== boundary; ancestor = ancestor.parent!) {
        if (ancestor.type === "ForStatement" || ancestor.type === "ForInStatement" || ancestor.type === "ForOfStatement" || ancestor.type === "WhileStatement" || ancestor.type === "DoWhileStatement") return true;
      }
      return false;
    }

    function orderedBefore(before: TSESTree.Node, after: TSESTree.Node): boolean {
      return executionBoundary(before) === executionBoundary(after) && !inLoop(before) && !inLoop(after) && before.range[1] <= after.range[0];
    }

    function definitelyBefore(write: TSESTree.Node, read: TSESTree.Node): boolean {
      if (!orderedBefore(write, read)) return false;
      let statement: TSESTree.Node = write;
      if (statement.type === "AssignmentExpression" && statement.parent.type === "ExpressionStatement") statement = statement.parent;
      else if (statement.type === "VariableDeclarator") statement = statement.parent;
      else return false;
      while (statement.parent?.type === "BlockStatement" || statement.parent?.type === "Program") {
        const container: TSESTree.Node = statement.parent;
        for (let ancestor: TSESTree.Node | undefined = read; ancestor; ancestor = ancestor.parent) {
          if (ancestor === container) return true;
          if (ancestor === executionBoundary(read)) break;
        }
        statement = container;
      }
      return false;
    }

    type PrefixWrite = { node: TSESTree.Node; value: TSESTree.Node | null; operator: string; constant: boolean };

    function prefixPathMethod(node: TSESTree.Node): string | null {
      const method = pathCallMethod(node);
      if (method) return method;
      if (node.type === "BinaryExpression" && node.operator === "+") return prefixPathMethod(node.left);
      if (node.type === "TemplateLiteral") {
        for (const expression of node.expressions) {
          const expressionMethod = prefixPathMethod(expression);
          if (expressionMethod) return expressionMethod;
        }
      }
      return null;
    }

    function prefixWrites(node: TSESTree.Identifier): PrefixWrite[] {
      const variable = ASTUtils.findVariable(sourceCode.getScope(node), node);
      if (!variable) return [];
      const writes = variable.defs.flatMap<PrefixWrite>(def => {
        if (def.type !== "Variable") return [];
        if (def.node.init) return [{ node: def.node, value: def.node.init, operator: def.node.id.type === "Identifier" ? "=" : "unknown", constant: def.parent.kind === "const" }];
        const parent = def.parent.parent;
        return parent?.type === "ForInStatement" || parent?.type === "ForOfStatement" ? [{ node: parent, value: null, operator: "unknown", constant: false }] : [];
      });
      for (const ref of variable.references) {
        if (!ref.isWrite() || ref.init) continue;
        let parent = ref.identifier.parent;
        while (parent.parent && parent.type !== "AssignmentExpression" && parent.type !== "ForInStatement" && parent.type !== "ForOfStatement") parent = parent.parent;
        const simple = parent.type === "AssignmentExpression" && parent.left === ref.identifier;
        writes.push({
          node: parent,
          value: ref.writeExpr ?? null,
          operator: simple && parent.type === "AssignmentExpression" ? parent.operator : "unknown",
          constant: false,
        });
      }
      return writes.filter(write => !orderedBefore(node, write.node));
    }

    function safePrefixWrite(write: PrefixWrite, module: string): boolean {
      if (!write.value) return false;
      if (write.operator === "+=") return isPathSeparator(write.value, module);
      return write.operator === "=" && (isPathSeparator(write.value, module) || isGuardedSeparator(write.value, module) || (isSeparatorTerminatedPathCall(write.value) && !isUnresolvedRoot(write.value, new Set([module]))));
    }

    function protectedByWrites(writes: PrefixWrite[], read: TSESTree.Node, module: string, origin?: PrefixWrite): boolean {
      return writes.some(write => {
        if (!safePrefixWrite(write, module)) return false;
        if (write !== origin && !definitelyBefore(write.node, read)) return false;
        if (write === origin && write.node.range[0] <= read.range[0] && read.range[1] <= write.node.range[1]) return false;
        return writes.every(other => other === write || safePrefixWrite(other, module) || orderedBefore(other.node, write.node));
      });
    }

    function isProtectedPrefix(node: TSESTree.Node, flavors: Set<string>): boolean {
      if (node.type !== "Identifier") return false;
      const writes = prefixWrites(node);
      return writes.some(write => write.value && prefixPathMethod(write.value)) && [...flavors].every(module => protectedByWrites(writes, node, module));
    }

    function isBarePathValue(node: TSESTree.Node, followAlias = true): boolean {
      if (pathCallMethod(node)) return !isSeparatorTerminatedPathCall(node);
      if (node.type !== "Identifier") return false;
      if (resolvePathBinding(node)) return false;
      const writes = prefixWrites(node);
      return writes.some(write => {
        const { value, constant } = write;
        if (write.operator === "unknown") {
          return !protectedByWrites(writes, node, "module");
        }
        if (!value) return false;
        const method = prefixPathMethod(value);
        if (method && ["=", "&&=", "||=", "??="].includes(write.operator)) {
          return !protectedByWrites(writes, node, method.split(":")[0], write);
        }
        return followAlias && constant && value.type === "Identifier" && isBarePathValue(value, false);
      });
    }

    function pathFlavors(node: TSESTree.Node, seen = new Set<TSESTree.Node>()): Set<string> {
      const method = pathCallMethod(node);
      if (method) return new Set([method.split(":")[0]]);
      if (node.type === "CallExpression" && resolvePathBinding(node.callee)?.endsWith(":dirname") && node.arguments.length === 1) {
        const argument = node.arguments[0];
        if (argument.type !== "SpreadElement" && pathFlavors(argument, seen).size) {
          return new Set([resolvePathBinding(node.callee)!.split(":")[0]]);
        }
      }
      if (node.type !== "Identifier") return new Set();
      const variable = ASTUtils.findVariable(sourceCode.getScope(node), node);
      if (!variable || variable.defs.length !== 1) return new Set();
      const def = variable.defs[0];
      if (def.type !== "Variable" || def.node.id.type !== "Identifier" || seen.has(def.node)) return new Set();
      seen.add(def.node);
      const flavors = def.node.init ? pathFlavors(def.node.init, seen) : new Set<string>();
      for (const ref of variable.references) {
        if (!ref.isWrite() || ref.init) continue;
        const value = ref.writeExpr;
        if (!(
          ref.identifier.parent.type === "AssignmentExpression" &&
          ref.identifier.parent.operator === "=" &&
          ref.identifier.parent.left === ref.identifier &&
          value?.type === "CallExpression" &&
          resolvePathBinding(value.callee)?.endsWith(":dirname") === true &&
          value.arguments.length === 1 &&
          value.arguments[0].type === "Identifier" &&
          ASTUtils.findVariable(sourceCode.getScope(value.arguments[0]), value.arguments[0]) === variable
        ))
          return new Set();
        flavors.add(resolvePathBinding(value.callee)!.split(":")[0]);
      }
      return flavors;
    }

    function sameIdentifier(a: TSESTree.Node, b: TSESTree.Node): boolean {
      if (a.type !== "Identifier" || b.type !== "Identifier") return false;
      const variable = ASTUtils.findVariable(sourceCode.getScope(a), a);
      const other = ASTUtils.findVariable(sourceCode.getScope(b), b);
      return a.name === b.name && variable === other;
    }

    function sameSeparator(a: TSESTree.Node, b: TSESTree.Node): boolean {
      const binding = resolvePathBinding(a);
      if (binding?.endsWith(":sep")) return binding === resolvePathBinding(b);
      return a.type === "Literal" && b.type === "Literal" && typeof a.value === "string" && a.value === b.value;
    }

    function isGuardedSeparator(node: TSESTree.Node, module: string): boolean {
      if (node.type !== "ConditionalExpression" || node.test.type !== "CallExpression" || node.test.optional || node.test.arguments.length !== 1) return false;
      const callee = node.test.callee;
      const separator = node.test.arguments[0];
      if (callee.type !== "MemberExpression" || callee.computed || callee.optional || callee.property.type !== "Identifier" || callee.property.name !== "endsWith" || separator.type === "SpreadElement") return false;
      const alternate = node.alternate;
      return (
        alternate.type === "BinaryExpression" &&
        alternate.operator === "+" &&
        sameIdentifier(callee.object, node.consequent) &&
        sameIdentifier(callee.object, alternate.left) &&
        isPathSeparator(separator, module) &&
        sameSeparator(separator, alternate.right)
      );
    }

    function isUnresolvedRoot(node: TSESTree.Node, flavors: Set<string>, seen = new Set<TSESTree.Node>()): boolean {
      const method = pathCallMethod(node);
      if (method) {
        const pathFlavor = method.split(":")[0];
        return !isSeparatorTerminatedPathCall(node) || [...flavors].some(flavor => pathFlavor !== "posix" && pathFlavor !== flavor && !(pathFlavor === "module" && flavor === "win32"));
      }
      if (isProtectedPrefix(node, flavors)) return false;
      if ([...flavors].every(module => isPathSeparator(node, module) || isGuardedSeparator(node, module))) return false;
      if (node.type === "Literal" || (node.type === "TemplateLiteral" && node.expressions.length === 0)) return false;
      if (node.type === "MemberExpression") return true;
      if (node.type !== "Identifier") return true;
      const variable = ASTUtils.findVariable(sourceCode.getScope(node), node);
      if (!variable || variable.defs.length !== 1) return true;
      const def = variable.defs[0];
      if (def.type !== "Variable" || def.node.id.type !== "Identifier" || seen.has(def.node)) return true;
      seen.add(def.node);
      const writes = prefixWrites(node);
      if (writes.some(write => write.operator !== "=" || !write.value)) return true;
      const values = writes.map(write => write.value!);
      if (!values.length) return true;
      return values.some(value => {
        return isUnresolvedRoot(value, flavors, new Set(seen));
      });
    }

    function suggestionPathModule(node: TSESTree.Node): string | null {
      if (node.type !== "CallExpression" || node.optional || node.callee.type !== "MemberExpression" || node.callee.computed || node.callee.optional) return null;
      const firstArgument = node.arguments[0];
      if (pathCallMethod(node)?.startsWith("win32:") && node.arguments.length === 1 && firstArgument?.type === "Literal" && (firstArgument.value === "/" || firstArgument.value === "\\")) return null;
      const object = node.callee.object;
      if (
        object.type !== "Identifier" &&
        !(object.type === "MemberExpression" && !object.computed && !object.optional && object.object.type === "Identifier" && object.property.type === "Identifier" && (object.property.name === "posix" || object.property.name === "win32"))
      )
        return null;
      return isPathModule(resolvePathBinding(object)) ? sourceCode.getText(object) : null;
    }

    return {
      CallExpression(node) {
        const callee = node.callee;
        if (callee.type !== "MemberExpression" || callee.computed || callee.property.type !== "Identifier" || callee.property.name !== "startsWith") {
          return;
        }
        const arg = node.arguments[0];
        const flavors = pathFlavors(callee.object);
        if (arg && (isBarePathValue(arg) || (flavors.size > 0 && isUnresolvedRoot(arg, flavors)))) {
          const pathModule = isSeparatorTerminatedPathCall(arg) ? null : suggestionPathModule(arg);
          context.report({
            node: arg,
            messageId: "noBarePathPrefix",
            data: { name: sourceCode.getText(arg) },
            suggest: pathModule ? [{ messageId: "appendSeparator", fix: fixer => fixer.replaceText(arg, `${pathModule}.join(${sourceCode.getText(arg)}, ${pathModule}.sep)`) }] : undefined,
          });
        }
      },
    };
  },
});
