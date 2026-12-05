import { ASTUtils, ESLintUtils, TSESTree } from "@typescript-eslint/utils";

const createRule = ESLintUtils.RuleCreator(name => `https://github.com/github/gh-aw/tree/main/eslint-factory#${name}`);

const nonPaginatedRestListMethods = new Set(["repos.listLanguages"]);

function isRestListCallee(callee: TSESTree.Node | undefined): string | null {
  // Matches <client>.rest.<namespace>.list*(...)
  if (callee?.type !== "MemberExpression" || callee.computed || callee.property.type !== "Identifier" || !callee.property.name.startsWith("list")) {
    return null;
  }
  const ns = callee.object;
  if (ns.type !== "MemberExpression" || ns.computed || ns.property.type !== "Identifier") {
    return null;
  }
  const rest = ns.object;
  if (rest.type !== "MemberExpression" || rest.computed || rest.property.type !== "Identifier" || rest.property.name !== "rest") {
    return null;
  }
  return `${ns.property.name}.${callee.property.name}`;
}

export const requirePerPageOnGithubListCallRule = createRule({
  name: "require-per-page-on-github-list-call",
  meta: {
    type: "problem",
    docs: {
      description: "Require an explicit per_page on Octokit REST list* calls, otherwise only the default 30 items are returned.",
    },
    schema: [{ type: "object", properties: { checkPaginate: { type: "boolean" } }, additionalProperties: false }],
    messages: {
      missingPerPage: "{{method}}() without per_page returns only the default 30 items. Pass per_page: 100 (and paginate if more results may exist).",
      missingPaginatePerPage: "Paginating {{method}} without per_page requests only 30 items per page. Pass per_page: 100 to reduce requests.",
    },
  },
  defaultOptions: [{ checkPaginate: false }],
  create(context, [{ checkPaginate }]) {
    type PageSize = "absent" | "undefined" | "possiblySet";
    const cache = new Map<TSESTree.Node, PageSize>();

    function pageSize(node: TSESTree.Expression): PageSize {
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
          return (value.type === "Identifier" && value.name === "undefined" && (!variable || variable.defs.length === 0)) || (value.type === "UnaryExpression" && value.operator === "void") ? "undefined" : "possiblySet";
        }
      }
      return "absent";
    }

    return {
      CallExpression(node: TSESTree.CallExpression) {
        const paginate = checkPaginate && node.callee.type === "MemberExpression" && ASTUtils.getPropertyName(node.callee) === "paginate";
        if (!paginate && node.arguments.length !== 1) return;
        const method = isRestListCallee(paginate ? node.arguments[0] : node.callee);
        if (!method || nonPaginatedRestListMethods.has(method)) return;
        const arg = node.arguments[paginate ? 1 : 0];
        if (arg?.type !== "ObjectExpression") return;
        if (pageSize(arg) !== "possiblySet") {
          context.report({ node: node.callee, messageId: paginate ? "missingPaginatePerPage" : "missingPerPage", data: { method } });
        }
      },
    };
  },
});
