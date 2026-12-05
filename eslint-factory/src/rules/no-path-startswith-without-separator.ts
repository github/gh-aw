import { ASTUtils, ESLintUtils, TSESTree } from "@typescript-eslint/utils";

const createRule = ESLintUtils.RuleCreator(name => `https://github.com/github/gh-aw/tree/main/eslint-factory#${name}`);

const PATH_METHODS = new Set(["resolve", "join", "normalize"]);

export const noPathStartsWithoutSeparatorRule = createRule({
  name: "no-path-startswith-without-separator",
  meta: {
    type: "problem",
    hasSuggestions: true,
    docs: {
      description: "Disallow prefix containment checks with a bare path.resolve/join/normalize result, because sibling directories sharing the prefix pass the check.",
    },
    schema: [],
    messages: {
      noBarePathPrefix:
        "Prefix check with bare directory path `{{name}}` also matches sibling directories (e.g. /work/repo-evil starts with /work/repo). Compare against `root.endsWith(path.sep) ? root : root + path.sep` (and allow `=== root` separately), or use path.relative() and reject `relative === '..'`, `relative.startsWith('..' + path.sep)`, or `path.isAbsolute(relative)`.",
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

    function memberName(node: TSESTree.Node): string | null {
      if (node.type !== "MemberExpression") return null;
      if (!node.computed && node.property.type === "Identifier") return node.property.name;
      return node.computed && node.property.type === "Literal" && typeof node.property.value === "string" ? node.property.value : null;
    }

    function isZero(node: TSESTree.Node | undefined): boolean {
      return node?.type === "Literal" && node.value === 0;
    }

    function isKnownString(node: TSESTree.Node, seen = new Set<TSESTree.Node>()): boolean {
      if ((node.type === "Literal" && typeof node.value === "string") || node.type === "TemplateLiteral" || pathCallMethod(node)) return true;
      if (node.type !== "Identifier" || seen.has(node)) return false;
      const variable = ASTUtils.findVariable(sourceCode.getScope(node), node);
      if (!variable || variable.defs.length !== 1 || variable.references.some(ref => ref.isWrite() && !ref.init)) return false;
      const def = variable.defs[0];
      if (def.type !== "Variable" || !def.node.init || seen.has(def.node)) return false;
      seen.add(def.node);
      if (def.node.id.type === "Identifier") return isKnownString(def.node.init, seen);
      if (def.node.id.type !== "ArrayPattern" || def.node.init.type !== "ArrayExpression") return false;
      const index = def.node.id.elements.findIndex(element => element?.type === "Identifier" && element.name === node.name);
      if (index < 0 || def.node.init.elements.slice(0, index + 1).some(element => element?.type === "SpreadElement")) return false;
      const element = def.node.init.elements[index];
      return element != null && element.type !== "SpreadElement" && isKnownString(element, seen);
    }

    function isNativeStartsWith(node: TSESTree.Node): boolean {
      if (node.type !== "MemberExpression" || memberName(node) !== "startsWith") return false;
      const prototype = node.object;
      if (prototype.type !== "MemberExpression" || memberName(prototype) !== "prototype" || prototype.object.type !== "Identifier" || prototype.object.name !== "String") return false;
      const binding = ASTUtils.findVariable(sourceCode.getScope(prototype.object), prototype.object);
      const references = binding ? binding.references : sourceCode.getScope(sourceCode.ast).through.filter(ref => ref.identifier.name === "String");
      return !binding?.defs.length && !references.some(ref => ref.isWrite());
    }

    function sameExpression(left: TSESTree.Node, right: TSESTree.Node): boolean {
      const leftTokens = sourceCode.getTokens(left);
      const rightTokens = sourceCode.getTokens(right);
      return leftTokens.length === rightTokens.length && leftTokens.every((token, index) => token.type === rightTokens[index].type && token.value === rightTokens[index].value);
    }

    function reportPrefix(arg: TSESTree.Node | undefined, allowSuggestion = true): void {
      if (arg && isBarePathValue(arg)) {
        const pathModule = allowSuggestion ? suggestionPathModule(arg) : null;
        context.report({
          node: arg,
          messageId: "noBarePathPrefix",
          data: { name: sourceCode.getText(arg) },
          suggest: pathModule ? [{ messageId: "appendSeparator", fix: fixer => fixer.replaceText(arg, `${pathModule}.join(${sourceCode.getText(arg)}, ${pathModule}.sep)`) }] : undefined,
        });
      }
    }

    return {
      CallExpression(node) {
        const callee = node.callee;
        if (callee.type !== "MemberExpression") return;
        if (memberName(callee) === "startsWith") reportPrefix(node.arguments[0]);
        else if (memberName(callee) === "call" && isNativeStartsWith(callee.object)) reportPrefix(node.arguments[1]);
      },
      BinaryExpression(node) {
        if (!["===", "!==", "==", "!="].includes(node.operator)) return;
        for (const [operand, compared] of [
          [node.left, node.right],
          [node.right, node.left],
        ]) {
          const call = operand.type === "ChainExpression" ? operand.expression : operand;
          if (call.type !== "CallExpression" || call.callee.type !== "MemberExpression") continue;
          const method = memberName(call.callee);
          if (
            isZero(compared) &&
            isKnownString(call.callee.object) &&
            ((method === "indexOf" && (call.arguments.length === 1 || (call.arguments.length === 2 && isZero(call.arguments[1])))) || (method === "lastIndexOf" && call.arguments.length === 2 && isZero(call.arguments[1])))
          ) {
            reportPrefix(call.arguments[0]);
          } else if (method === "slice" && call.arguments.length === 2 && isZero(call.arguments[0])) {
            const end = call.arguments[1];
            if (end.type === "MemberExpression" && memberName(end) === "length" && sameExpression(end.object, compared)) reportPrefix(compared, false);
          }
        }
      },
    };
  },
});
