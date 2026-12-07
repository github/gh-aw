import { ASTUtils, ESLintUtils, TSESLint, TSESTree } from "@typescript-eslint/utils";

const createRule = ESLintUtils.RuleCreator(name => `https://github.com/github/gh-aw/tree/main/eslint-factory#${name}`);

// Only exclude endpoints documented without pagination parameters: listLanguages
// returns a language-to-byte-count object, not a paginated list.
const nonPaginatedRestListMethods = new Set(["repos.listLanguages"]);
const paginatedNonListMethods = new Set(["search.issuesAndPullRequests", "search.code", "search.commits", "search.repos", "search.users", "search.topics", "search.labels", "repos.compareCommits", "repos.compareCommitsWithBasehead"]);
const paginatedNonListMethodNames = new Set(Array.from(paginatedNonListMethods, method => method.slice(method.indexOf(".") + 1)));

function memberName(member: TSESTree.MemberExpression): string | null {
  if (!member.computed && member.property.type === "Identifier") return member.property.name;
  if (member.computed && member.property.type === "Literal" && typeof member.property.value === "string") return member.property.value;
  return null;
}

function unwrap(node: TSESTree.Expression): TSESTree.Expression {
  while (node.type === "TSAsExpression" || node.type === "TSSatisfiesExpression" || node.type === "TSNonNullExpression" || node.type === "TSTypeAssertion") {
    node = node.expression;
  }
  return node;
}

function destructuredProperty(identifier: TSESTree.Identifier, sourceCode: TSESLint.SourceCode): { name: string; init: TSESTree.Expression } | null {
  const variable = ASTUtils.findVariable(sourceCode.getScope(identifier), identifier);
  if (!variable || variable.defs.length !== 1) return null;
  const def = variable.defs[0];
  if (def.type !== "Variable" || def.parent.kind !== "const" || def.node.id.type !== "ObjectPattern" || !def.node.init) return null;
  const property = def.node.id.properties.find(p => p.type === "Property" && p.value.type === "Identifier" && p.value.name === identifier.name);
  if (!property || property.type !== "Property") return null;
  const name = !property.computed && property.key.type === "Identifier" ? property.key.name : property.key.type === "Literal" && typeof property.key.value === "string" ? property.key.value : null;
  return name ? { name, init: def.node.init } : null;
}

function isRest(node: TSESTree.Expression, sourceCode: TSESLint.SourceCode, seen = new Set<TSESLint.Scope.Variable>()): boolean {
  node = unwrap(node);
  if (node.type === "MemberExpression") return memberName(node) === "rest";
  if (node.type !== "Identifier") return false;
  if (destructuredProperty(node, sourceCode)?.name === "rest") return true;
  const variable = ASTUtils.findVariable(sourceCode.getScope(node), node);
  const def = variable?.defs[0];
  if (
    !variable ||
    seen.has(variable) ||
    variable.defs.length !== 1 ||
    def?.type !== "Variable" ||
    def.parent.kind !== "const" ||
    def.node.id.type !== "Identifier" ||
    !def.node.init ||
    variable.references.some(ref => !ref.init && ref.isWrite())
  )
    return false;
  seen.add(variable);
  return isRest(def.node.init, sourceCode, seen);
}

function isPaginate(callee: TSESTree.Expression): boolean {
  if (callee.type !== "MemberExpression") return false;
  const name = ASTUtils.getPropertyName(callee);
  return name === "paginate" || (name === "iterator" && callee.object.type === "MemberExpression" && ASTUtils.getPropertyName(callee.object) === "paginate");
}

function isRestListCallee(callee: TSESTree.Node | undefined, sourceCode: TSESLint.SourceCode): string | null {
  // Matches paginated <client>.rest.<namespace> methods.
  if (callee?.type !== "MemberExpression") return null;
  const method = memberName(callee);
  if (!method) return null;
  if (!method.startsWith("list") && !paginatedNonListMethodNames.has(method)) return null;
  const ns = callee.object;
  let name: string | null = null;
  if (ns.type === "MemberExpression") {
    name = isRest(ns.object, sourceCode) ? memberName(ns) : null;
  } else if (ns.type === "Identifier") {
    const alias = destructuredProperty(ns, sourceCode);
    name = alias && isRest(alias.init, sourceCode) ? alias.name : null;
  }
  if (!name) return null;
  const qualified = `${name}.${method}`;
  return method.startsWith("list") || paginatedNonListMethods.has(qualified) ? qualified : null;
}

export const requirePerPageOnGithubListCallRule = createRule({
  name: "require-per-page-on-github-list-call",
  meta: {
    type: "problem",
    docs: {
      description: "Require an explicit per_page on paginated Octokit REST calls.",
    },
    schema: [{ type: "object", properties: { checkPaginate: { type: "boolean" } }, additionalProperties: false }],
    messages: {
      missingPerPage: "{{method}}() without per_page returns only the default 30 items. Pass per_page: 100; use a page loop or github.paginate to retrieve more results.",
      missingSearchPerPage: "{{method}}() without per_page returns only the default 30 items. Pass an explicit per_page; search returns at most 1,000 results.",
      missingPaginatePerPage: "Paginating {{method}} without per_page requests only 30 items per page. Pass per_page: 100 to reduce requests.",
      missingPaginateSearchPerPage: "Paginating {{method}} without per_page requests only 30 items per page. Pass an explicit per_page; search returns at most 1,000 results.",
      missingComparePerPage: "{{method}} without per_page can return incomplete commit results. Pass an explicit per_page and account for compare endpoint pagination limits.",
    },
  },
  defaultOptions: [{ checkPaginate: false }],
  create(context, [{ checkPaginate }]) {
    type PageSize = "absent" | "undefined" | "possiblySet";
    const cache = new Map<TSESTree.Node, PageSize>();

    function pageSize(node: TSESTree.Expression): PageSize {
      node = unwrap(node);
      const cached = cache.get(node);
      if (cached) return cached;
      // Break cycles while resolving nested spreads.
      cache.set(node, "possiblySet");
      const result = inspect(node);
      cache.set(node, result);
      return result;
    }

    function inspect(node: TSESTree.Expression): PageSize {
      if (node.type === "MemberExpression" && node.object.type === "Identifier" && node.object.name === "context" && ASTUtils.getPropertyName(node) === "repo") {
        const variable = ASTUtils.findVariable(context.sourceCode.getScope(node.object), node.object);
        if (!variable || variable.defs.length === 0) return "absent";
      }
      if (node.type === "Identifier") {
        const variable = ASTUtils.findVariable(context.sourceCode.getScope(node), node);
        const def = variable?.defs[0];
        if (!variable || variable.defs.length !== 1 || def?.type !== "Variable" || def.node.id.type !== "Identifier" || !def.node.init || def.parent.parent.type === "ExportNamedDeclaration") return "possiblySet";
        // A binding used only in object spreads cannot mutate or expose the original object.
        if (variable.references.some(ref => !ref.init && !(ref.identifier.parent.type === "SpreadElement" && ref.identifier.parent.parent.type === "ObjectExpression"))) return "possiblySet";
        return pageSize(def.node.init);
      }
      if (node.type !== "ObjectExpression") return "possiblySet";
      if (node.properties.some(property => property.type === "Property" && property.kind === "get")) return "possiblySet";
      // The last property (including one copied by a spread) wins.
      for (let i = node.properties.length - 1; i >= 0; i--) {
        const property = node.properties[i];
        if (property.type === "SpreadElement") {
          const spread = pageSize(property.argument);
          if (spread !== "absent") return spread;
        } else {
          const key = ASTUtils.getPropertyName(property);
          if (key === null) return "possiblySet";
          if (key !== "per_page") continue;
          const value = property.value;
          const variable = value.type === "Identifier" && value.name === "undefined" ? ASTUtils.findVariable(context.sourceCode.getScope(value), value) : null;
          return (value.type === "Identifier" && value.name === "undefined" && (!variable || variable.defs.length === 0)) ||
            (value.type === "UnaryExpression" && value.operator === "void") ||
            (value.type === "Literal" && (value.value === null || value.value === 0))
            ? "undefined"
            : "possiblySet";
        }
      }
      return "absent";
    }

    function argumentObject(arg: TSESTree.Expression): TSESTree.ObjectExpression | null {
      const unwrapped = unwrap(arg);
      if (unwrapped.type === "ObjectExpression") return unwrapped;
      if (unwrapped.type !== "Identifier") return null;
      const variable = ASTUtils.findVariable(context.sourceCode.getScope(unwrapped), unwrapped);
      const def = variable?.defs[0];
      if (!variable || variable.defs.length !== 1 || def?.type !== "Variable" || def.parent.kind !== "const" || def.node.id.type !== "Identifier" || !def.node.init || def.parent.parent.type === "ExportNamedDeclaration") return null;
      const init = unwrap(def.node.init);
      if (init.type !== "ObjectExpression") return null;
      if (
        variable.references.some(ref => {
          if (ref.init) return false;
          if (ref.isWrite()) return true;
          let use: TSESTree.Node = ref.identifier;
          while (use.parent && (use.parent.type === "TSAsExpression" || use.parent.type === "TSSatisfiesExpression" || use.parent.type === "TSNonNullExpression" || use.parent.type === "TSTypeAssertion") && use.parent.expression === use) {
            use = use.parent;
          }
          const parent = use.parent;
          if (parent?.type === "SpreadElement" && parent.parent.type === "ObjectExpression") return false;
          if (parent?.type !== "CallExpression") return true;
          const paginate = checkPaginate && isPaginate(parent.callee);
          const index = paginate ? 1 : 0;
          return parent.arguments[index] !== use || !isRestListCallee(paginate ? parent.arguments[0] : parent.callee, context.sourceCode);
        })
      )
        return null;
      return init;
    }

    return {
      CallExpression(node: TSESTree.CallExpression) {
        const paginate = checkPaginate && isPaginate(node.callee);
        if (!paginate && node.arguments.length === 0) return;
        const method = isRestListCallee(paginate ? node.arguments[0] : node.callee, context.sourceCode);
        if (!method || nonPaginatedRestListMethods.has(method)) return;
        const arg = node.arguments[paginate ? 1 : 0];
        if (!arg || arg.type === "SpreadElement") return;
        const object = argumentObject(arg);
        if (object && pageSize(object) !== "possiblySet") {
          const search = method.startsWith("search.");
          const compare = method === "repos.compareCommits" || method === "repos.compareCommitsWithBasehead";
          const messageId = compare ? "missingComparePerPage" : paginate ? (search ? "missingPaginateSearchPerPage" : "missingPaginatePerPage") : search ? "missingSearchPerPage" : "missingPerPage";
          context.report({ node: node.callee, messageId, data: { method } });
        }
      },
    };
  },
});
