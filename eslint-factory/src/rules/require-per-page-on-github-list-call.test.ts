import { RuleTester } from "eslint";
import { describe, expect, it } from "vitest";
import { requirePerPageOnGithubListCallRule } from "./require-per-page-on-github-list-call";

const ruleTester = new RuleTester({ languageOptions: { ecmaVersion: 2022, sourceType: "commonjs" } });

describe("require-per-page-on-github-list-call", () => {
  it("uses the correct docs URL", () => {
    expect(requirePerPageOnGithubListCallRule.meta.docs.url).toBe("https://github.com/github/gh-aw/tree/main/eslint-factory#require-per-page-on-github-list-call");
  });

  it("valid and invalid cases", () => {
    ruleTester.run("require-per-page-on-github-list-call", requirePerPageOnGithubListCallRule, {
      valid: [
        `async function f() { await github.rest.issues.listComments({ owner, repo, issue_number: 1, per_page: 100 }); }`,
        `async function f() { await github.rest.issues.listComments({ owner, repo, issue_number: 1, "per_page": 100 }); }`,
        `async function f() { await github.rest.actions.listWorkflowRuns({ owner, repo, per_page: MAX }); }`,
        `async function f() { await github.rest.repos.listLanguages({ owner, repo }); }`,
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
        `async function f() { await github.rest.issues.get({ owner, repo, issue_number: 1 }); }`,
        `async function f() { await github.paginate(github.rest.issues.listComments, { owner, repo }); }`,
        { code: `github.paginate(github.rest.issues.listComments, { ...context.repo, per_page: 100 });`, options: [{ checkPaginate: true }] },
        { code: `github.paginate(github.rest.issues.listComments, { ...unknown });`, options: [{ checkPaginate: true }] },
        { code: `github.paginate(github.rest.repos.listLanguages, { owner, repo });`, options: [{ checkPaginate: true }] },
        { code: `github.paginate("GET /repos/{owner}/{repo}/issues", { owner, repo });`, options: [{ checkPaginate: true }] },
        `async function f() { await list.listItems({ owner }); }`,
      ],
      invalid: [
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
      ],
    });
  });
});
