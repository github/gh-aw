import { RuleTester } from "eslint";
import * as parser from "@typescript-eslint/parser";
import { describe, expect, it } from "vitest";
import { requirePerPageOnGithubListCallRule } from "./require-per-page-on-github-list-call";

const ruleTester = new RuleTester({ languageOptions: { ecmaVersion: 2022, sourceType: "commonjs" } });

describe("require-per-page-on-github-list-call", () => {
  it("uses the correct docs URL", () => {
    expect(requirePerPageOnGithubListCallRule.meta.docs.url).toBe("https://github.com/github/gh-aw/tree/main/eslint-factory#require-per-page-on-github-list-call");
  });

  it("explains search and compare pagination limits", () => {
    expect(requirePerPageOnGithubListCallRule.meta.messages.missingSearchPerPage).toContain("1,000");
    expect(requirePerPageOnGithubListCallRule.meta.messages.missingPaginateSearchPerPage).toContain("1,000");
    expect(requirePerPageOnGithubListCallRule.meta.messages.missingComparePerPage).toContain("compare endpoint pagination limits");
  });

  it("valid and invalid cases", () => {
    ruleTester.run("require-per-page-on-github-list-call", requirePerPageOnGithubListCallRule, {
      valid: [
        `async function f() { await github.rest.issues.listComments({ owner, repo, issue_number: 1, per_page: 100 }); }`,
        `async function f() { await github.rest.issues.listComments({ owner, repo, issue_number: 1, "per_page": 100 }); }`,
        `async function f() { const per_page = 100; await github?.rest.issues.listComments({ per_page }); }`,
        `async function f() { const { rest: api } = github; await api["issues"]["listComments"]({ per_page: 100 }, extra); }`,
        `async function f() { const { issues } = github.rest; await issues.listComments({ per_page: 100 }); }`,
        `async function f() { const { repos } = github.rest; await repos.listLanguages({ owner, repo }); }`,
        `async function f() { const { rest } = github; function inner(rest) { rest.issues.listComments({}); } }`,
        `async function f() { const issues = other.issues; await issues.listComments({}); }`,
        `const x = other.issues; x.listComments({});`,
        `let rest = github.rest; rest = other; rest.issues.listComments({});`,
        `const rest = github.rest; function inner(rest) { rest.issues.listComments({}); }`,
        `const rest = other.issues; rest.issues.listComments({});`,
        `const rest = alias; const alias = rest; rest.issues.listComments({});`,
        `const rest = github.rest; rest = other; rest.issues.listComments({});`,
        `async function f() { await github.rest.actions.listWorkflowRuns({ owner, repo, per_page: MAX }); }`,
        `async function f() { await github.rest.repos.listLanguages({ owner, repo }); }`,
        `github.rest.search.issuesAndPullRequests({ q, per_page: 1 });`,
        `github.rest.search.topics({ q, per_page: 100 });`,
        `github.rest.search.topicsExtra({ q });`,
        `github.rest.other.code({ q });`,
        `github.rest.other.compareCommits({ owner, repo, base, head });`,
        `github.rest.repos.compareCommits({ owner, repo, base, head, per_page: 100 });`,
        `github.rest.repos.compareCommitsExtra({ owner, repo, base, head });`,
        `async function f() { await github.rest.issues.listComments({ ...base }); }`,
        `const base = { per_page: 100 }; github.rest.issues.listComments({ per_page: undefined, ...base, ...context.repo });`,
        `const base = { ...unknown }; github.rest.issues.listComments({ ...context.repo, ...base });`,
        `const base = {}; base.per_page = 100; github.rest.issues.listComments({ ...base });`,
        `const base = {}; function f(base) { github.rest.issues.listComments({ ...base }); }`,
        `const base = { [key]: 100 }; github.rest.issues.listComments({ ...base });`,
        `const context = { repo: { per_page: 100 } }; github.rest.issues.listComments({ ...context.repo });`,
        `function f(context) { github.rest.issues.listComments({ ...context.repo }); }`,
        `const base = { get owner() { this.per_page = 100; return "o"; }, repo: "r", per_page: undefined }; github.rest.issues.listComments({ ...base });`,
        `function f(undefined) { const base = { per_page: undefined }; github.rest.issues.listComments({ ...base }); } f(100);`,
        `function f(undefined) { github.rest.issues.listComments({ per_page: undefined }); }`,
        { code: `function f(context, undefined) { github.paginate(github.rest.issues.listComments, { ...context.repo, per_page: undefined }); }`, options: [{ checkPaginate: true }] },
        `async function f() { await github.rest.issues.listComments(params); }`,
        `const params = { per_page: 100 }; github.rest.issues.listComments(params);`,
        `const params = { ...unknown }; github.rest.issues.listComments(params);`,
        `let params = {}; params = { per_page: 100 }; github.rest.issues.listComments(params);`,
        `const params = {}; params = { per_page: 100 }; github.rest.issues.listComments(params);`,
        `function f(params) { github.rest.issues.listComments(params); }`,
        `const params = {}; params.per_page = 100; github.rest.issues.listComments(params);`,
        `const params = {}; Object.assign(params, { per_page: 100 }); github.rest.issues.listComments(params);`,
        `const params = {}; const alias = params; alias.per_page = 100; github.rest.issues.listComments(params);`,
        `const params = {}; github.rest.issues.listComments(params); params.per_page = 100;`,
        `const params = {}; function f(params) { github.rest.issues.listComments(params); }`,
        { code: `const params = { per_page: 100 }; github.paginate(github.rest.issues.listComments, params);`, options: [{ checkPaginate: true }] },
        `async function f() { await github.rest.issues.get({ owner, repo, issue_number: 1 }); }`,
        `async function f() { await github.paginate(github.rest.issues.listComments, { owner, repo }); }`,
        `github.paginate.iterator(github.rest.issues.listComments, {});`,
        "github[`paginate`][`iterator`](github.rest.issues.listComments, {});",
        { code: `github.paginate(github.rest.issues.listComments, { ...context.repo, per_page: 100 });`, options: [{ checkPaginate: true }] },
        { code: `github.paginate.iterator(github.rest.issues.listComments, { per_page: 100 });`, options: [{ checkPaginate: true }] },
        { code: "github[`paginate`][`iterator`](github.rest.issues.listComments, { per_page: 100 });", options: [{ checkPaginate: true }] },
        { code: "github[`paginate${suffix}`](github.rest.issues.listComments, {});", options: [{ checkPaginate: true }] },
        { code: "github.paginate[`iterator${suffix}`](github.rest.issues.listComments, {});", options: [{ checkPaginate: true }] },
        { code: `const params = { per_page: 100 }; github.paginate?.["iterator"](github.rest.issues.listComments, params);`, options: [{ checkPaginate: true }] },
        { code: `github.other.iterator(github.rest.issues.listComments, {});`, options: [{ checkPaginate: true }] },
        { code: `github.paginate.iterator(github.rest.repos.listLanguages, {});`, options: [{ checkPaginate: true }] },
        { code: `github.paginate(github.rest.issues.listComments, { ...unknown });`, options: [{ checkPaginate: true }] },
        { code: `github.paginate(github.rest.repos.listLanguages, { owner, repo });`, options: [{ checkPaginate: true }] },
        { code: `github.paginate("GET /repos/{owner}/{repo}/issues", { owner, repo });`, options: [{ checkPaginate: true }] },
        `async function f() { await list.listItems({ owner }); }`,
      ],
      invalid: [
        ...["issuesAndPullRequests", "code", "commits", "repos", "users", "topics", "labels"].map(method => ({
          code: `github.rest.search.${method}({ q });`,
          errors: [{ messageId: "missingSearchPerPage" as const, data: { method: `search.${method}` } }],
        })),
        {
          code: `const { search: api } = github.rest; const params = { q }; api["code"](params);`,
          errors: [{ messageId: "missingSearchPerPage", data: { method: "search.code" } }],
        },
        {
          code: `github.paginate(github.rest.search.issuesAndPullRequests, { q });`,
          options: [{ checkPaginate: true }],
          errors: [{ messageId: "missingPaginateSearchPerPage", data: { method: "search.issuesAndPullRequests" } }],
        },
        ...["compareCommits", "compareCommitsWithBasehead"].map(method => ({
          code: `github.rest.repos.${method}({ owner, repo, base, head });`,
          errors: [{ messageId: "missingComparePerPage" as const, data: { method: `repos.${method}` } }],
        })),
        {
          code: `github.paginate(github.rest.repos.compareCommitsWithBasehead, { owner, repo, basehead });`,
          options: [{ checkPaginate: true }],
          errors: [{ messageId: "missingComparePerPage", data: { method: "repos.compareCommitsWithBasehead" } }],
        },
        {
          code: `github.paginate(github.rest.issues.listComments, { owner, repo });`,
          options: [{ checkPaginate: true }],
          errors: [{ messageId: "missingPaginatePerPage", data: { method: "issues.listComments" } }],
        },
        {
          code: `github.paginate(github.rest.issues.listComments, { ...context.repo, per_page: undefined }, mapFn);`,
          options: [{ checkPaginate: true }],
          errors: [{ messageId: "missingPaginatePerPage" }],
        },
        {
          code: `const base = { owner, repo }; const options = { ...base }; github.rest.issues.listComments({ ...options, issue_number: 1 });`,
          errors: [{ messageId: "missingPerPage" }],
        },
        {
          code: `const repo = context.repo; github.rest.issues.listComments({ ...repo });`,
          errors: [{ messageId: "missingPerPage" }],
        },
        {
          code: `github.rest.issues.listComments({ per_page: 100, ...{ per_page: void 0 } });`,
          errors: [{ messageId: "missingPerPage" }],
        },
        {
          code: `const base = { get owner() { return "o"; } }; github.rest.issues.listComments({ ...base, per_page: undefined });`,
          errors: [{ messageId: "missingPerPage" }],
        },
        {
          code: `async function f() { await github.rest.actions.listWorkflowRunArtifacts({ owner, repo, run_id: 1 }); }`,
          errors: [{ messageId: "missingPerPage", data: { method: "actions.listWorkflowRunArtifacts" } }],
        },
        {
          code: `async function f() { await githubClient.rest.pulls.listReviews({ owner, repo, pull_number: 1 }); }`,
          errors: [{ messageId: "missingPerPage" }],
        },
        {
          code: `async function f() { await github.rest.issues.listComments({ owner, repo, issue_number: 1, per_page: undefined }); }`,
          errors: [{ messageId: "missingPerPage" }],
        },
        {
          code: `async function f() { await github.rest.issues.listComments({ owner, repo, issue_number: 1, per_page: void 0 }); }`,
          errors: [{ messageId: "missingPerPage" }],
        },
        ...[
          `const params = { owner, repo }; github.rest.issues.listComments(params)`,
          `const params = { per_page: undefined }; github.rest.issues.listComments(params)`,
          `const base = { owner, repo }; const params = { ...base }; github.rest.issues.listComments(params)`,
          `const params = { per_page: 100, ...{ per_page: null } }; github.rest.issues.listComments(params)`,
          `github["rest"]["issues"]["listComments"]({})`,
          `github?.rest.issues.listComments({})`,
          `github.rest.issues?.listComments?.({})`,
          `github.rest.issues.listComments({}, extra)`,
          `github.rest.issues.listComments({ per_page: null })`,
          `github.rest.issues.listComments({ per_page: 0 })`,
          `const { rest } = github; rest.issues["listComments"]({ ...context.repo }, extra)`,
          `const base = { per_page: null }; github.rest.issues.listComments({ ...base })`,
          `github.rest.issues.listComments({ ...context.repo, per_page: 0 }, extra)`,
          `(() => { const { rest } = github; rest.issues.listComments({}); })()`,
          `(() => { const { rest: api } = github; api.issues.listComments({}); })()`,
          `(() => { const { issues: api } = github.rest; api.listComments({}); })()`,
          `(() => { const { rest } = github; const { issues } = rest; issues.listComments({}); })()`,
          `const rest = github.rest; rest.issues.listComments({})`,
          `const octokit = github["rest"]; octokit.issues.listComments({})`,
          `const rest = github.rest; const api = rest; api.issues.listComments({})`,
          `const rest = github.rest; const { issues } = rest; issues.listComments({})`,
          `const { rest } = github; const api = rest; api.issues.listComments({})`,
        ].map(code => ({ code, errors: [{ messageId: "missingPerPage", data: { method: "issues.listComments" } }] })),
        {
          code: `const params = {}; github.rest.issues.listComments(params); github.rest.issues.listComments(params)`,
          errors: [{ messageId: "missingPerPage" }, { messageId: "missingPerPage" }],
        },
        ...[
          `const params = {}; github.paginate(github.rest.issues.listComments, params)`,
          `const { rest } = github; github.paginate(rest.issues["listComments"], { ...context.repo })`,
          `github.paginate(github["rest"].issues.listComments, { per_page: null })`,
          `github.paginate(github.rest.issues.listComments, { per_page: 0 })`,
          `github.paginate.iterator(github.rest.issues.listComments, {})`,
          `github.paginate?.iterator(github.rest.issues.listComments, {})`,
          `github.paginate["iterator"](github.rest.issues.listComments, {})`,
          `github["paginate"]?.["iterator"](github.rest.issues.listComments, {})`,
          "github[`paginate`](github.rest.issues.listComments, {})",
          "github.paginate[`iterator`](github.rest.issues.listComments, {})",
          "github[`paginate`]?.[`iterator`](github.rest.issues.listComments, {})",
          "const params = {}; github[`paginate`][`iterator`](github.rest.issues.listComments, params)",
          `const params = {}; github.paginate.iterator(github.rest.issues.listComments, params)`,
          `const rest = github.rest; github.paginate.iterator(rest.issues.listComments, {})`,
        ].map(code => ({ code, options: [{ checkPaginate: true }], errors: [{ messageId: "missingPaginatePerPage", data: { method: "issues.listComments" } }] })),
      ],
    });
  });

  it("checks TypeScript-wrapped arguments", () => {
    const tsTester = new RuleTester({ languageOptions: { parser, ecmaVersion: 2022, sourceType: "module" } });
    tsTester.run("require-per-page-on-github-list-call", requirePerPageOnGithubListCallRule, {
      valid: [
        `github.rest.issues.listComments(({ per_page: 100 } as any));`,
        `github.rest.issues.listComments(({ per_page: 100 } satisfies object));`,
        `github.rest.issues.listComments(({ per_page: 100 })!);`,
        `github.rest.issues.listComments(<any>{ per_page: 100 });`,
        `const params = {} as any; params.per_page = 100; github.rest.issues.listComments(params as any);`,
        `const params = {}; Object.assign(params as any, { per_page: 100 }); github.rest.issues.listComments(params!);`,
      ],
      invalid: [
        `github.rest.issues.listComments(({ owner, repo } as any));`,
        `github.rest.issues.listComments(({ owner, repo } satisfies object));`,
        `github.rest.issues.listComments(({ owner, repo })!);`,
        `github.rest.issues.listComments(<any>{ owner, repo });`,
        `const params = { owner, repo } as const; github.rest.issues.listComments((params as any)!);`,
        `github.rest.issues.listComments(({ ...({ owner, repo } as object) } satisfies object));`,
      ].map(code => ({ code, errors: [{ messageId: "missingPerPage" as const }] })),
    });
  });
});
