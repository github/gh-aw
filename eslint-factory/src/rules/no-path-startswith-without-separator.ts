import { ASTUtils, ESLintUtils, TSESLint, TSESTree } from "@typescript-eslint/utils";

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
      noBarePathPrefix: "startsWith() with bare path `{{name}}` can match sibling directories.",
      appendSeparator: "Lexical check only: resolve both paths first, ensure a trailing separator, and handle the root separately; not symlink-aware.",
      includeRoot: "Lexical check only: resolve both paths first, then allow the root and descendants; not symlink-aware.",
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
      if (name === "sep" || PATH_METHODS.has(name)) return `${module}:${name}`;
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
      if (binding === `${module}:sep` || (module === "module" && binding === "posix:sep") || (module === "win32" && binding === "module:sep")) return true;
      if (node.type === "Literal" && typeof node.value === "string") {
        return node.value.endsWith(module === "win32" ? "\\" : "/");
      }
      if (node.type === "TemplateLiteral") {
        const tail = node.quasis[node.quasis.length - 1]?.value.cooked;
        return tail?.endsWith(module === "win32" ? "\\" : "/") === true;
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

    function isBarePathValue(node: TSESTree.Node): boolean {
      if (pathCallMethod(node)) {
        return !isSeparatorTerminatedPathCall(node);
      }
      if (node.type !== "Identifier") {
        return false;
      }
      let scope: ReturnType<typeof sourceCode.getScope> | null = sourceCode.getScope(node);
      while (scope) {
        const variable = scope.set.get(node.name);
        if (variable) {
          if (variable.defs.length !== 1 || variable.references.some(ref => ref.isWrite() && !ref.init)) {
            return false;
          }
          const def = variable.defs[0];
          return def.type === "Variable" && def.node.type === "VariableDeclarator" && def.node.id.type === "Identifier" && def.node.init != null && pathCallMethod(def.node.init) != null && !isSeparatorTerminatedPathCall(def.node.init);
        }
        scope = scope.upper;
      }
      return false;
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

    function variablePathModule(node: TSESTree.Node, at: TSESTree.Node): string | null {
      if (node.type !== "Identifier") return null;
      const variable = ASTUtils.findVariable(sourceCode.getScope(node), node);
      if (!variable || variable.defs.length !== 1 || variable.references.some(ref => ref.isWrite() && !ref.init)) return null;
      const def = variable.defs[0];
      if (def.type !== "Variable" || def.parent.kind !== "const" || !def.node.init) return null;
      const init = def.node.init;
      const module = suggestionPathModule(init);
      if (!module || init.type !== "CallExpression" || init.callee.type !== "MemberExpression") return null;
      const object = init.callee.object;
      if (sourceCode.getCommentsInside(object).length) return null;
      const identifier = object.type === "Identifier" ? object : object.type === "MemberExpression" ? object.object : null;
      if (identifier?.type !== "Identifier" || ASTUtils.findVariable(sourceCode.getScope(identifier), identifier) !== ASTUtils.findVariable(sourceCode.getScope(at), identifier.name)) return null;
      return module;
    }

    return {
      CallExpression(node) {
        const callee = node.callee;
        if (callee.type !== "MemberExpression" || callee.computed || callee.property.type !== "Identifier" || callee.property.name !== "startsWith") {
          return;
        }
        const arg = node.arguments[0];
        if (arg && isBarePathValue(arg)) {
          const pathModule = suggestionPathModule(arg);
          const variableModule = variablePathModule(arg, node);
          const receiver = callee.object;
          const canIncludeRoot = receiver.type === "Identifier" && !node.optional && !callee.optional && node.parent?.type !== "ChainExpression" && node.arguments.length === 1 && sourceCode.getCommentsInside(node).length === 0;
          const suggestions = [];
          if (pathModule) {
            suggestions.push({ messageId: "appendSeparator" as const, fix: (fixer: TSESLint.RuleFixer) => fixer.replaceText(arg, `${pathModule}.join(${sourceCode.getText(arg)}, ${pathModule}.sep)`) });
          }
          if (canIncludeRoot && (pathModule || variableModule)) {
            const value = sourceCode.getText(receiver);
            const root = sourceCode.getText(arg);
            const sep = `${pathModule || variableModule}.sep`;
            const replacement = pathModule
              ? `((value, root, sep) => value === root || value.startsWith(root.endsWith(sep) ? root : root + sep))(${value}, ${root}, ${sep})`
              : `(${value} === ${root} || ${value}.startsWith(${root}.endsWith(${sep}) ? ${root} : ${root} + ${sep}))`;
            const statement = node.parent;
            const list = statement?.type === "ExpressionStatement" && statement.expression === node && statement.range[0] === node.range[0] ? statement.parent : null;
            const statements = list?.type === "Program" || list?.type === "BlockStatement" ? list.body : list?.type === "SwitchCase" ? list.consequent : [];
            const previousToken = sourceCode.getTokenBefore(node);
            const needsBoundary = statements.indexOf(statement as TSESTree.Statement) > 0 && previousToken?.value !== ";";
            suggestions.push({ messageId: "includeRoot" as const, fix: (fixer: TSESLint.RuleFixer) => fixer.replaceText(node, `${needsBoundary ? ";" : ""}${replacement}`) });
          }
          context.report({
            node: arg,
            messageId: "noBarePathPrefix",
            data: { name: sourceCode.getText(arg) },
            suggest: suggestions,
          });
        }
      },
    };
  },
});
