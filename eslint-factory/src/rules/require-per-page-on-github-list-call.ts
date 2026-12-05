import { ASTUtils, ESLintUtils, TSESLint, TSESTree } from "@typescript-eslint/utils";

const createRule = ESLintUtils.RuleCreator(name => `https://github.com/github/gh-aw/tree/main/eslint-factory#${name}`);

// Only exclude endpoints documented without pagination parameters: listLanguages
// returns a language-to-byte-count object, not a paginated list.
const nonPaginatedRestListMethods = new Set(["repos.listLanguages"]);

function memberName(member: TSESTree.MemberExpression): string | null {
  if (!member.computed && member.property.type === "Identifier") return member.property.name;
  if (member.computed && member.property.type === "Literal" && typeof member.property.value === "string") return member.property.value;
  return null;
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

function isRest(node: TSESTree.Expression, sourceCode: TSESLint.SourceCode): boolean {
  if (node.type === "MemberExpression") return memberName(node) === "rest";
  if (node.type !== "Identifier") return false;
  return destructuredProperty(node, sourceCode)?.name === "rest";
}

function isRestListCallee(callee: TSESTree.Expression, sourceCode: TSESLint.SourceCode): string | null {
  // Matches <client>.rest.<namespace>.list*(...)
  if (callee.type !== "MemberExpression") return null;
  const method = memberName(callee);
  if (!method?.startsWith("list")) return null;
  const ns = callee.object;
  if (ns.type === "MemberExpression") {
    const name = memberName(ns);
    return name && isRest(ns.object, sourceCode) ? `${name}.${method}` : null;
  }
  if (ns.type === "Identifier") {
    const alias = destructuredProperty(ns, sourceCode);
    return alias && isRest(alias.init, sourceCode) ? `${alias.name}.${method}` : null;
  }
  return null;
}

export const requirePerPageOnGithubListCallRule = createRule({
  name: "require-per-page-on-github-list-call",
  meta: {
    type: "problem",
    docs: {
      description: "Require an explicit per_page on Octokit REST list* calls, otherwise only the default 30 items are returned.",
    },
    schema: [],
    messages: {
      missingPerPage: "{{method}}() without per_page returns only the default 30 items. Pass per_page: 100; use a page loop or github.paginate to retrieve more results.",
    },
  },
  defaultOptions: [],
  create(context) {
    return {
      CallExpression(node: TSESTree.CallExpression) {
        const method = isRestListCallee(node.callee, context.sourceCode);
        if (!method || nonPaginatedRestListMethods.has(method) || node.arguments.length === 0) {
          return;
        }
        const arg = node.arguments[0];
        if (arg.type !== "ObjectExpression") {
          return;
        }
        // A spread may supply per_page; stay conservative.
        if (arg.properties.some(p => p.type === "SpreadElement")) {
          return;
        }
        const perPageProperty = arg.properties.find(p => p.type === "Property" && ((!p.computed && p.key.type === "Identifier" && p.key.name === "per_page") || (p.key.type === "Literal" && p.key.value === "per_page")));
        const hasInvalidPerPage =
          perPageProperty?.type === "Property" &&
          ((perPageProperty.value.type === "Identifier" && perPageProperty.value.name === "undefined") ||
            (perPageProperty.value.type === "UnaryExpression" && perPageProperty.value.operator === "void") ||
            (perPageProperty.value.type === "Literal" && (perPageProperty.value.value === null || perPageProperty.value.value === 0)));
        if (!perPageProperty || hasInvalidPerPage) {
          context.report({ node: node.callee, messageId: "missingPerPage", data: { method } });
        }
      },
    };
  },
});
