// @ts-check
import { describe, it, expect, afterEach } from "vitest";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { execFileSync } from "node:child_process";
import { createRequire } from "node:module";

const require = createRequire(import.meta.url);
const effects = require("./work_queue_effects.cjs");
const { errorCode } = require("./work_queue_codec.cjs");
const { expectGolden, oracleResult } = require("./work_queue_golden.test_helpers.cjs");
const { SCENARIO_REPOSITORY, runScenario, inClaimExecution } = require("./work_queue_scenario.test_helpers.cjs");

const SCENARIOS = path.join(__dirname, "..", "..", "..", "specs", "work-queue", "fixtures", "scenarios");
const GHES = { GITHUB_SERVER_URL: "https://ghe.example.com", GITHUB_API_URL: "https://ghe.example.com/api/v3" };

const dirs = [];
/** @param {string} prefix */
function tempDir(prefix) {
  const dir = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), prefix)));
  dirs.push(dir);
  return dir;
}
afterEach(() => {
  for (const dir of dirs.splice(0)) fs.rmSync(dir, { recursive: true, force: true });
});

/**
 * Compares fn over [label, ...args] cases with golden <family>/cases.jsonl.
 * @param {string} family
 * @param {any[][]} cases
 * @param {(...args: any[]) => unknown} fn
 */
function expectCases(family, cases, fn) {
  expectGolden(
    family,
    "cases",
    cases.map(([, ...args]) => oracleResult(() => fn(...args))),
    cases.map(([label]) => label)
  );
}

describe("work_queue_effects goldens", () => {
  it("repositoryFromRoute", () => {
    const routes = [
      ["/repos/o/r/issues", {}],
      ["POST /repos/o/r/issues/1/comments", {}],
      ["https://api.github.com/repos/o/r/pulls", {}],
      ["https://evil.example/repos/o/r", {}],
      ["/repos/{owner}/{repo}/issues", { owner: "a", repo: "b" }],
      ["/repos/{owner}/{repo}/issues", { owner: "a" }],
      ["/user/repos", { owner: "a", repo: "b" }],
      ["", { owner: "a", repo: "b" }],
      ["/repos/o%2Fx/r", {}],
      ["/repos/o/r%ZZ", {}],
      ["https://ghe.example.com/api/v3/repos/o/r/issues", {}, GHES],
      ["/api/v3/repos/o/r/issues", {}, GHES],
      ["/repos/o/r?x=1", {}],
    ];
    expectCases(
      "repositoryFromRoute",
      routes.map(([route, params, env]) => [route, env ?? {}, route, params]),
      effects.repositoryFromRoute
    );
  });

  it("mutationArguments", () => {
    const queries = [
      [`mutation { addComment(input:{subjectId:$id, body:"hi"}) { clientMutationId } }`, { id: "I_1" }],
      [`mutation M($input: AddCommentInput!) { addComment(input: $input) { commentEdge { node { id } } } }`, { input: { subjectId: "I_1", body: "x" } }],
      [`mutation { a: closeIssue(input:{issueId:$i}) { issue { id } } reopen: reopenIssue(input:{issueId:$j}) { clientMutationId } }`, { i: "I_1", j: "I_2" }],
      [`mutation { addComment(input:{subjectId:"I_1"}) { clientMutationId } }`, {}],
      [`mutation { createCommitOnBranch(input:{branch:{repositoryNameWithOwner:"o/r"}}) { commit { oid } } }`, {}],
      [`mutation { x(input:{a:[1, 2.5, -3e2, true, null, ENUM]}) { y } }`, {}],
      [`mutation { x(input:$missing) { y } }`, {}],
      [`mutation { x(a:1, a:2) { y } }`, {}],
      [`query { viewer { login } }`, {}],
      [`mutation { }`, {}],
      [`mutation { x(input:"""block""") { y } }`, {}],
      [`mutation { x @skip(if:true) }`, {}],
      ['mutation # comment\n { x(input:{a:"\\u0041\\n"}) { y } }', {}],
      [`mutation { x { y } } extra`, {}],
      [`mutation { x(input:{a:{b:{c:{d:{e:{f:{g:{h:{i:{j:{k:{l:{m:{n:{o:{p:{q:{r:1}}}}}}}}}}}}}}}}}}) { y } }`, {}],
      [`mutation { x(input:{a:1) { y } }`, {}],
    ];
    expectCases(
      "mutationArguments",
      queries.map(([query, variables]) => [query, query, variables]),
      effects.mutationArguments
    );
  });

  it("graphEffectIdentity", () => {
    expectCases("graphEffectIdentity", [["identity", "mutation { x }", { a: 1 }, { x: { id: "N" } }]], effects.graphEffectIdentity);
  });

  it("validateEffectResource", () => {
    const resources = [
      [`{"repository":"o/r"}`],
      [`{"repository":"o/r","kind":"issue","number":"5","host":"github.com","repository_id":"1","resource_id":"2","comment_id":"3","run_id":"4","ref":"refs/heads/x","path":"a/b.txt"}`],
      [`{"repository":"o"}`],
      [`{"repository":5}`],
      [`[]`],
      [`{"repository":"o/r","other":"x"}`],
      [`{"repository":"o/r","number":5}`],
      [`{"repository":"o/r","number":"05"}`],
      [`{"repository":"o/r","ref":""}`],
      [`{"repository":"o/r","ref":"a\\u0001"}`],
      [`{"repository":"o/r","host":"ghe.example.com"}`],
      [`{"repository":"o/r","host":"ghe.example.com"}`, GHES],
      [`{"repository":"o/r","host":"github.com"}`, { GITHUB_SERVER_URL: "http://github.com" }],
      [`{"repository":"o/r","kind":"comment"}`],
      [`{"repository":"o/r","path":"/a"}`],
      [`{"repository":"o/r","path":"a/../b"}`],
      [`{"repository":"o/r","path":"a\\\\b"}`],
      [`{"repository":"o/r","path":"a//b"}`],
    ];
    expectCases(
      "validateEffectResource",
      resources.map(([resource, env]) => [resource, env ?? {}, JSON.parse(resource)]),
      effects.validateEffectResource
    );
  });

  it("canonicalResourceTarget", () => {
    const targets = [
      `{"repository":"o/r","kind":"issue","id":7,"number":5,"url":"https://x"}`,
      `{"repository":"o/r","kind":"comment","id":"9"}`,
      `{"repository":"o/r","kind":"release","id":3,"resource_id":"4"}`,
      `{"repository":"o/r","kind":"git_ref","target_run_id":12}`,
      `{"repository":"o/r","kind":"unknown"}`,
      `{"repository":"o/r","kind":"widget"}`,
      `{"repository":"o/r","branch":"x"}`,
      `{"repository":"o/r","number":0}`,
      `{"repository":"o/r","number":1.5}`,
      `{"repository":"o/r","kind":"issue","id":"0"}`,
      `null`,
    ];
    expectCases(
      "canonicalResourceTarget",
      targets.map(target => [target, {}, JSON.parse(target)]),
      effects.canonicalResourceTarget
    );
  });

  it("gitPushRepository", () => {
    const remotes = [
      ["https://github.com/o/r.git"],
      ["https://x-access-token:t@github.com/o/r"],
      ["ssh://git@github.com/o/r.git"],
      ["git@github.com:o/r.git"],
      ["github.com:o/r"],
      ["https://GitHub.com/o/r"],
      ["https://github.com:8443/o/r"],
      ["https://github.com:443/o/r"],
      ["https://evil.example/o/r"],
      ["https://github.com/o"],
      ["https://github.com/o/r/extra"],
      ["/local/path"],
      ["https://ghe.example.com/o/r", GHES],
      ["git@ghe.example.com:o/r.git", GHES],
    ];
    expectCases(
      "gitPushRepository",
      remotes.map(([url, env]) => [url, env ?? {}, url]),
      effects.gitPushRepository
    );
  });
});

describe("work_queue_effects GraphQL documents", () => {
  // Mutation classification: [name, query, "mutation" | "query" | "invalid"].
  it.each([
    ["anonymous query", `{ viewer { login } }`, "query"],
    ["named query with inline fragment and directive", `query Q($skip: Boolean = false) { node(id: "x") { ... on Issue @skip(if: $skip) { title } } }`, "query"],
    ["mutation", `mutation { addComment(input: {subjectId: $id, body: "x"}) { clientMutationId } }`, "mutation"],
    ["mutation word in a comment", "# mutation\n{ viewer { login } }", "query"],
    ["bare CR ends a comment", 'query { viewer { login } }\r# x\rmutation M { closeIssue(input: {issueId: "x"}) { clientMutationId } }', "mutation"],
    ["CRLF ends a comment", '# x\r\nmutation M { closeIssue(input: {issueId: "x"}) { clientMutationId } }', "mutation"],
    ["mutation word in a string", `query { search(query: "mutation") { issueCount } }`, "query"],
    ["mutation word in a block string", `query { search(query: """mutation""") { issueCount } }`, "query"],
    ["hash in a string does not hide a mutation", `fragment F on Issue { title(x: "#") } mutation { closeIssue(input: {issueId: $id}) { clientMutationId } }`, "mutation"],
    ["query then mutation", `query A { viewer { login } } mutation B { closeIssue(input: {issueId: $id}) { clientMutationId } }`, "mutation"],
    ["object default in variables", `mutation M($input: CloseIssueInput = {issueId: "x"}) { closeIssue(input: $input) { clientMutationId } }`, "mutation"],
    ["unterminated string", `mutation { closeIssue(input: {issueId: "x}) { clientMutationId } }`, "invalid"],
    ["unterminated block string", `query { search(query: """mutation) { issueCount } }`, "invalid"],
    ["unbalanced selection", `mutation { closeIssue(input: {issueId: $id}) { clientMutationId }`, "invalid"],
    ["definition without selection set", `mutation M`, "invalid"],
    ["fragments only", `fragment F on Issue { title }`, "invalid"],
    ["unknown definition", `extend type Issue { x: Int }`, "invalid"],
    ["empty document", "  # nothing\n", "invalid"],
  ])("isGraphMutation: %s", (_name, query, want) => {
    if (want === "invalid") {
      expect(() => effects.isGraphMutation(query)).toThrow();
    } else {
      expect(effects.isGraphMutation(query)).toBe(want === "mutation");
    }
  });

  // The receipt of a single createCommitOnBranch root, else null.
  const commit = `mutation($input: CreateCommitOnBranchInput!) { createCommitOnBranch(input: $input) { commit { oid } } }`;
  const input = { branch: { repositoryNameWithOwner: "o/r", branchName: "feature" }, expectedHeadOid: "abc", message: { headline: "x" } };
  it.each([
    ["variable input", commit, { input }, { operation: "createCommitOnBranch", branch_name: "feature", expected_head_oid: "abc" }],
    [
      "inline input",
      `mutation($r: String!) { createCommitOnBranch(input: {branch: {repositoryNameWithOwner: $r, branchName: "main"}, expectedHeadOid: "def"}) { commit { oid } } }`,
      { r: "o/r" },
      { operation: "createCommitOnBranch", branch_name: "main", expected_head_oid: "def" },
    ],
    ["branch by ID omits absent members", commit, { input: { branch: { id: "B_1" } } }, { operation: "createCommitOnBranch" }],
    ["other mutation", `mutation { addComment(input: {subjectId: "I_1", body: "x"}) { clientMutationId } }`, {}, null],
    ["two roots", `mutation($input: CreateCommitOnBranchInput!) { a: createCommitOnBranch(input: $input) { commit { oid } } b: createCommitOnBranch(input: $input) { commit { oid } } }`, { input }, null],
    ["unsupported syntax", `mutation { createCommitOnBranch(input: """x""") { commit { oid } } }`, {}, null],
  ])("commitOnBranchMutation: %s", (_name, query, variables, want) => {
    expect(effects.commitOnBranchMutation(query, variables)).toEqual(want);
  });

  // The arguments of a gated mutation, or the syntax refusal.
  it.each([
    ["literal values", `mutation { x(a: false, b: true, c: null) }`, [{ field: "x", args: { a: false, b: true, c: null } }], ""],
    ["selection depth", `mutation { ${"a { ".repeat(34)}${"}".repeat(35)}`, null, "Claim GraphQL selection depth exceeded"],
    ["unterminated variable definitions", "mutation ($a: X", null, "Malformed Claim GraphQL variable definitions"],
    ["list closed by a parenthesis", "mutation { x(a: [1) { y } }", null, "Malformed Claim GraphQL value"],
    ["unterminated list", "mutation { x(a: [1", null, "Malformed Claim GraphQL value"],
    ["missing value", "mutation { x(a: ", null, "Malformed Claim GraphQL value"],
    ["unterminated selection", "mutation { x", null, "Malformed Claim GraphQL field"],
    ["unbound variable", "mutation M { x(a: $v) { y } }", null, "Missing Claim GraphQL variable"],
    ["inline repository", `mutation { x(input: {repositoryNameWithOwner: "o/r"}) { y } }`, null, "Claim GraphQL effects require variable-bound repositories"],
    ["token bound", `mutation { ${"a ".repeat(32770)}}`, null, "Claim GraphQL operation size exceeded"],
  ])("mutationArguments: %s", (_name, query, want, message) => {
    if (message !== "") {
      expect(() => effects.mutationArguments(query, {})).toThrow(message);
    } else {
      expect(effects.mutationArguments(query, {})).toEqual(want);
    }
  });
});

describe("work_queue_effects Claim git effects", () => {
  const target = { host: "github.com", ref: "refs/heads/feature", repository: SCENARIO_REPOSITORY, repository_id: "1" };
  const inExecution = inClaimExecution;

  /** @param {unknown} error @param {string} code @param {string} message */
  function expectFailure(error, code, message) {
    expect(error).toBeInstanceOf(Error);
    expect(/** @type {Error} */ error.message).toContain(message);
    if (code !== "") expect(errorCode(error)).toBe(code);
  }

  it.each([
    ["allowed branch", SCENARIO_REPOSITORY, [], false, [target], "", ""],
    [
      "allowed paths deduplicated",
      SCENARIO_REPOSITORY,
      ["a.txt", "dir/b.txt", "a.txt"],
      false,
      [
        { ...target, path: "a.txt" },
        { ...target, path: "dir/b.txt" },
      ],
      "",
      "",
    ],
    ["foreign repository", "other/repo", [], false, null, "E004", "work_queue_effect_scope_denied"],
    ["path outside repository", SCENARIO_REPOSITORY, ["../escape"], false, null, "claim_scope_invalid", "effect paths must be exact nontraversing repository-relative paths"],
    ["staged preview", SCENARIO_REPOSITORY, [], true, null, "claim_scope_invalid", "read-only Claim preview cannot perform resource effects"],
  ])("withGitEffects: %s", async (_name, repository, paths, staged, targets, code, message) => {
    await inExecution(async x => {
      x.staged = staged;
      /** @type {unknown} */
      let seen = null;
      /** @type {unknown} */
      let failure;
      try {
        await effects.withGitEffects(x, repository, "feature", paths, () => {
          seen = x.resourceEffects("git.push");
        });
      } catch (error) {
        failure = error;
      }
      if (message !== "") {
        expectFailure(failure, code, message);
        expect(seen).toBeNull();
        return;
      }
      expect(failure).toBeUndefined();
      expect(seen).toEqual(targets);
      expect(x.resourceEffects("git.push")).toBeNull();
    });
  });

  it("authorizeGitPush", async () => {
    const dir = tempDir("wq-effects-git-");
    execFileSync("git", ["init", "-q", dir]);
    execFileSync("git", ["-C", dir, "remote", "add", "origin", "https://github.com/owner/repo.git"]);
    execFileSync("git", ["-C", dir, "remote", "add", "foreign", "https://github.com/other/repo.git"]);
    const cases = [
      ["https url", "https://github.com/owner/repo.git", [SCENARIO_REPOSITORY], "", ""],
      ["scp url", "git@github.com:owner/repo.git", [SCENARIO_REPOSITORY], "", ""],
      ["default origin alias", "", [SCENARIO_REPOSITORY], "", ""],
      ["foreign repository alias", "foreign", null, "E004", "work_queue_effect_scope_denied"],
      ["foreign repository url", "https://github.com/other/repo.git", null, "E004", "work_queue_effect_scope_denied"],
      ["unapproved server", "https://evil.example/owner/repo.git", null, "", "Claim git push uses an unapproved server"],
      ["unapproved port", "https://github.com:8443/owner/repo.git", null, "", "Claim git push uses an unapproved server"],
      ["invalid alias", "bad alias!", null, "", "Claim git remote alias is invalid"],
      ["unknown alias", "missing", null, "", "Failed to resolve Claim git remote"],
    ];
    for (const [name, remote, want, code, message] of cases) {
      await inExecution(async x => {
        if (message === "") {
          expect(await effects.authorizeGitPush(x, remote, dir, "feature"), String(name)).toEqual(want);
          return;
        }
        await effects.authorizeGitPush(x, remote, dir, "feature").then(
          () => expect.fail(`${name}: expected a failure`),
          error => expectFailure(error, String(code), String(message))
        );
      });
    }
  }, 60000);

  it("authorizeGitPush reports a git that cannot start", async () => {
    const missing = path.join(tempDir("wq-effects-git-"), "missing");
    await inExecution(async x => {
      await expect(effects.authorizeGitPush(x, "origin", missing, "feature")).rejects.toThrow(/^Failed to resolve Claim git remote: (?!exit status)/);
    });
  });

  it("handlers decode their requests like the Go rpc handlers", async () => {
    await inExecution(async x => {
      const base = { assignment: x.assignment };
      expect(await effects.effectGate(x.runtime, { ...base, protocol: "graphql", query: "{ viewer { login } }" })).toEqual({ kind: "read" });
      expect(await effects.effectGate(x.runtime, { ...base, protocol: "rest", names: ["rest", "issues", "get"], method: "get", url: "/repos/owner/repo/issues/1" })).toEqual({ kind: "read" });
      await expect(effects.effectGate(x.runtime, { ...base, protocol: "rest", names: [] })).rejects.toThrow("Claim effect call requires its client property path");
      await expect(effects.effectGate(x.runtime, { ...base, protocol: "rest", names: ["paginate"], method: "POST", url: "/repos/owner/repo/issues" })).rejects.toThrow("Claim effect clients only paginate explicit read endpoints");
      await expect(effects.effectGate(x.runtime, { ...base, protocol: "rest", names: ["request"], method: "GET", url: "https://evil.example/x" })).rejects.toThrow("Claim clients cannot use an unapproved API origin");
      expect(await effects.effectResources(x.runtime, { ...base, git: { repository: SCENARIO_REPOSITORY, branch: "feature", paths: ["a.txt"] } })).toEqual({ targets: [{ ...target, path: "a.txt" }] });
      await expect(effects.effectResources(x.runtime, { ...base, resources: ["x"], operations: ["rest.issues.create"] })).rejects.toThrow("Claim effect target requires an independently resolved resource");
      await expect(effects.effectExecute(x.runtime, { ...base, kind: "github_rest" })).rejects.toThrow("Claim effect requires an object message");
      await expect(effects.effectExecute(x.runtime, { ...base, kind: "nope", message: {} })).rejects.toThrow('request_invalid: unsupported Claim effect "nope"');
      await expect(effects.gitAuthorizePush(x.runtime, { ...base, remote: "bad alias!", branch: "feature" })).rejects.toThrow("Claim git remote alias is invalid");
    });
  });

  it.each([
    ["concrete resources", { resources: [{ repository: SCENARIO_REPOSITORY }], operations: ["rest.issues.create"] }, { targets: [{ repository: SCENARIO_REPOSITORY }] }, "", ""],
    ["no resources", {}, null, "claim_scope_invalid", "adapter effects require bounded concrete targets and native operations"],
    ["git without a repository", { git: {} }, null, "E004", "work_queue_effect_scope_denied"],
  ])("effectResources: %s", async (_name, request, want, code, message) => {
    await inExecution(async x => {
      const result = effects.effectResources(x.runtime, { assignment: x.assignment, ...request });
      if (message === "") {
        expect(await result).toEqual(want);
        return;
      }
      expectFailure(
        await result.then(
          () => undefined,
          error => error
        ),
        code,
        message
      );
    });
  });

  it.each([
    ["non-string query", { protocol: "graphql", query: 5 }, "Malformed Claim GraphQL document"],
    ["non-object variables", { protocol: "graphql", query: "mutation { addComment(input: $input) { y } }", variables: 5 }, "Missing Claim GraphQL variable"],
    ["non-string url", { protocol: "rest", names: ["rest", "issues", "update"], url: 5, params: 5 }, "Claim effect has no independently resolved repository target"],
  ])("effectGate decodes %s as empty", async (_name, request, message) => {
    await inExecution(async x => {
      await expect(effects.effectGate(x.runtime, { assignment: x.assignment, ...request })).rejects.toThrow(message);
    });
  });
});

describe("work_queue_effects scenarios", () => {
  it("S16", async () => {
    const fixture = JSON.parse(fs.readFileSync(path.join(SCENARIOS, "S16.json"), "utf8"));
    expectGolden("scenario", "S16", await runScenario(fixture));
  }, 60000);
});

// A REST write is resolved from the selectors its endpoint consumes and every
// target is re-proved.
describe("work_queue_effects REST gate", () => {
  const issue = { host: "github.com", kind: "issue", number: "7", repository: SCENARIO_REPOSITORY, repository_id: "1", resource_id: "17" };

  /** @param {any} x @param {Record<string, any>} call */
  const gate = (x, call) => effects.effectGate(x.runtime, { assignment: x.assignment, protocol: "rest", method: "POST", ...call });

  it("resolves an Issue comment from its concrete number", async () => {
    await inClaimExecution(async x => {
      expect(await gate(x, { names: ["rest", "issues", "createComment"], url: "/repos/owner/repo/issues/7/comments", params: { owner: "owner", repo: "repo", issue_number: 7 }, body: { body: "x", extra: 1 } })).toEqual({
        kind: "write",
        record: { repository: SCENARIO_REPOSITORY, number: 7, kind: "comment", expected: { body: "x" } },
        targets: [issue],
      });
    });
  });

  it("resolves a comment update through the comment's parent", async () => {
    await inClaimExecution(async x => {
      expect(await gate(x, { names: ["rest", "issues", "updateComment"], method: "patch", url: "/repos/owner/repo/issues/comments/55", params: { comment_id: 55 }, body: { body: "y" } })).toEqual({
        kind: "write",
        record: { repository: SCENARIO_REPOSITORY, number: 7, kind: "comment", expected: { body: "y" } },
        targets: [{ ...issue, comment_id: "55" }],
      });
    });
  });

  it.each([
    ["base URL override", { names: ["rest", "issues", "create"], url: "/repos/owner/repo/issues", params: { baseUrl: "https://evil.example/api" } }, "Claim clients cannot override the approved API base URL"],
    ["foreign write URL", { names: ["request"], route: "POST /repos/{owner}/{repo}/issues", url: "https://evil.example/repos/owner/repo/issues" }, "Claim clients cannot use an unapproved API origin"],
    ["no repository", { names: ["request"], url: "/user/repos" }, "Claim effect has no independently resolved repository target"],
    [
      "templated comment ID",
      { names: ["rest", "issues", "updateComment"], url: "/repos/{owner}/{repo}/issues/comments/{comment_id}", params: { owner: "owner", repo: "repo", comment_id: true } },
      "comment_id must be a string or an integer",
    ],
    ["ref without selector", { names: ["rest", "git", "createRef"], url: "/repos/owner/repo/git/refs", params: {} }, "Claim native ref has no resolved effect selector"],
    ["ref conflicts with route", { names: ["rest", "git", "updateRef"], method: "PATCH", url: "/repos/owner/repo/git/refs/heads/a", params: { ref: "heads/b" } }, "Claim native ref conflicts with its request selector"],
    ["path conflicts with route", { names: ["rest", "repos", "createOrUpdateFileContents"], method: "PUT", url: "/repos/owner/repo/contents/a.txt", params: { path: "b.txt" } }, "Claim native file path conflicts with its request selector"],
    ["empty branch", { names: ["rest", "repos", "createOrUpdateFileContents"], method: "PUT", url: "/repos/owner/repo/contents/a.txt", params: { branch: "" } }, "Claim native branch is not a resolved string"],
    ["empty git tree", { names: ["rest", "git", "createTree"], url: "/repos/owner/repo/git/trees", params: { tree: [] } }, "Claim git tree requires a bounded concrete path set"],
    ["git tree entry without path", { names: ["rest", "git", "createTree"], url: "/repos/owner/repo/git/trees", params: { tree: [{ mode: "100644" }] } }, "Claim git tree has an unresolved effect path"],
    ["foreign fixed repository", { names: ["rest", "issues", "createComment"], url: "/repos/owner/repo/issues/7/comments", target_repository: "other/repo" }, "Claim adapter effect target conflicts with its fixed repository"],
  ])("refuses %s", async (_name, call, message) => {
    await inClaimExecution(async x => {
      await expect(gate(x, call)).rejects.toThrow(message);
    });
  });

  it.each([
    ["a cross-repository pull head", { head: "fork:feature" }, [{ ref: "refs/heads/feature" }], "Claim pull head requires an independently resolved native branch repository"],
    ["a different target", { issue_number: 8 }, [{ ...issue }], "Native adapter operation conflicts with its independently resolved Claim target"],
    ["a protected selector the call omits", {}, [{ ...issue, path: "a.txt" }], "Native adapter operation omits its protected Claim target selector"],
  ])("refuses a compiled adapter call with %s", async (_name, params, compiled, message) => {
    await inClaimExecution(async x => {
      const names = Object.hasOwn(params, "head") ? ["rest", "pulls", "create"] : ["rest", "issues", "update"];
      const url = Object.hasOwn(params, "head") ? "/repos/owner/repo/pulls" : "/repos/{owner}/{repo}/issues/{issue_number}";
      await expect(gate(x, { names, method: Object.hasOwn(params, "head") ? "POST" : "PATCH", url, params: { owner: "owner", repo: "repo", issue_number: 7, ...params }, compiled_resources: compiled })).rejects.toThrow(message);
    });
  });

  it("limits a compiled git tree to its adapter paths", async () => {
    await inClaimExecution(async x => {
      const compiled = [{ host: "github.com", repository: SCENARIO_REPOSITORY, repository_id: "1", path: "a.txt" }];
      const call = { names: ["rest", "git", "createTree"], url: "/repos/owner/repo/git/trees", compiled_resources: compiled };
      await expect(gate(x, { ...call, params: { tree: [{ path: "b.txt" }] } })).rejects.toThrow("Claim git tree path is outside its protected adapter target set");
    });
  });

  const repository = { host: "github.com", repository: SCENARIO_REPOSITORY, repository_id: "1" };
  /** @param {string} kind @param {number | null} number @param {Record<string, any>} [extra] */
  const record = (kind, number = null, extra = {}) => ({ repository: SCENARIO_REPOSITORY, number, kind, ...extra });
  /** @param {string} path @param {[number, unknown]} response */
  const onGet = (path, response) => ({ intercept: (/** @type {any} */ request) => (request.method === "GET" && request.path === path ? response : undefined) });
  const API = "https://api.github.com";
  /** An Issue 7 that is a Pull Request, read back with pull overrides. @param {Record<string, any>} pull @param {Record<string, any>} [issue] */
  const pullRequest = (pull, issue = {}) => ({
    intercept: (/** @type {any} */ request) => {
      if (request.method !== "GET") return undefined;
      if (request.path === "/repos/owner/repo/issues/7") return [200, { id: 17, number: 7, pull_request: { url: `${API}/repos/owner/repo/pulls/7` }, ...issue }];
      if (request.path === "/repos/owner/repo/pulls/7") return [200, { id: 27, number: 7, base: { repo: { full_name: SCENARIO_REPOSITORY, id: 1 } }, ...pull }];
      return undefined;
    },
  });
  const issueUpdate = { names: ["rest", "issues", "update"], method: "PATCH", url: "/repos/owner/repo/issues/7", body: { title: "t" } };
  const pull = { ...issue, kind: "pull_request", resource_id: "27" };

  it.each([
    ["an Issue that is a Pull Request", issueUpdate, pullRequest({}), { kind: "write", record: record("issue", 7, { expected: { title: "t" } }), targets: [pull] }],
    ["a Pull Request without a base", issueUpdate, pullRequest({ base: null }), { kind: "write", record: record("issue", 7, { expected: { title: "t" } }), targets: [pull] }],
    [
      "a Pull Request review comment",
      { names: ["rest", "pulls", "updateReviewComment"], method: "PATCH", url: "/repos/owner/repo/pulls/comments/55", body: { body: "z" } },
      {
        intercept: (/** @type {any} */ request) => {
          if (request.path === "/repos/owner/repo/pulls/comments/55") return [200, { id: 55, pull_request_url: `${API}/repos/owner/repo/pulls/7` }];
          if (request.path === "/repos/owner/repo/pulls/7") return [200, { id: 27, number: 7 }];
          return undefined;
        },
      },
      { kind: "write", record: record("comment", 7, { expected: { body: "z" } }), targets: [{ ...pull, comment_id: "55" }] },
    ],
    [
      "a templated comment ID",
      { names: ["rest", "issues", "updateComment"], method: "PATCH", url: "/repos/{owner}/{repo}/issues/comments/{comment_id}", params: { owner: "owner", repo: "repo", comment_id: 55 } },
      {},
      { kind: "write", record: record("comment", 7), targets: [{ ...issue, comment_id: "55" }] },
    ],
    ["a workflow run route", { names: ["rest", "actions", "reRunWorkflow"], url: "/repos/owner/repo/actions/runs/123/rerun" }, {}, { kind: "write", record: record("unknown"), targets: [{ ...repository, run_id: "123" }] }],
    [
      "a templated workflow run",
      { names: ["rest", "actions", "reRunWorkflow"], url: "/repos/{owner}/{repo}/actions/runs/{run_id}/rerun", params: { owner: "owner", repo: "repo", run_id: 123 } },
      {},
      { kind: "write", record: record("unknown"), targets: [{ ...repository, run_id: "123" }] },
    ],
    ["a release", { names: ["rest", "repos", "createRelease"], url: "/repos/owner/repo/releases" }, {}, { kind: "write", record: record("release"), targets: [repository] }],
    ["a deployment", { names: ["rest", "repos", "createDeployment"], url: "/repos/owner/repo/deployments" }, {}, { kind: "write", record: record("deployment"), targets: [repository] }],
    ["a check run", { names: ["rest", "checks", "create"], url: "/repos/owner/repo/check-runs" }, {}, { kind: "write", record: record("check_run"), targets: [repository] }],
    [
      "an Issue by route",
      { names: ["request"], route: "POST /repos/{owner}/{repo}/issues", url: "/repos/owner/repo/issues", body: { title: "x" } },
      {},
      { kind: "write", record: record("issue", null, { expected: { title: "x" } }), targets: [repository] },
    ],
    ["a Pull Request by route", { names: ["request"], route: "POST /repos/{owner}/{repo}/pulls", url: "/repos/owner/repo/pulls" }, {}, { kind: "write", record: record("pull_request"), targets: [repository] }],
    ["an unclassified route", { names: ["request"], route: "POST /repos/{owner}/{repo}/dispatches", url: "/repos/owner/repo/dispatches" }, {}, { kind: "write", record: record("unknown"), targets: [repository] }],
    [
      "a short ref selector",
      { names: ["rest", "git", "createRef"], url: "/repos/owner/repo/git/refs", params: { ref: "heads/x" }, body: { ref: "refs/heads/x", sha: "abc" } },
      {},
      { kind: "write", record: record("git_ref", null, { expected: { ref: "refs/heads/x", sha: "abc" } }), targets: [{ ...repository, ref: "refs/heads/x" }] },
    ],
    [
      "a ref selector equal to its route",
      { names: ["rest", "git", "updateRef"], method: "PATCH", url: "/repos/owner/repo/git/refs/heads/a", params: { ref: "refs/heads/a" }, body: { sha: "abc" } },
      {},
      { kind: "write", record: record("git_ref", null, { expected: { ref: "refs/heads/a", sha: "abc" } }), targets: [{ ...repository, ref: "refs/heads/a" }] },
    ],
    [
      "a file write on a branch",
      { names: ["rest", "repos", "createOrUpdateFileContents"], method: "PUT", url: "/repos/owner/repo/contents/a.txt", params: { branch: "b" } },
      {},
      { kind: "write", record: record("unknown"), targets: [{ ...repository, path: "a.txt", ref: "refs/heads/b" }] },
    ],
    [
      "endpoint selectors without a route",
      { names: ["rest", "repos", "createOrUpdateFileContents"], method: "PUT", url: "", params: { owner: "owner", repo: "repo", path: "a.txt", branch: "b" } },
      {},
      { kind: "write", record: record("unknown"), targets: [{ ...repository, path: "a.txt", ref: "refs/heads/b" }] },
    ],
    [
      "a git ref without a route",
      { names: ["rest", "git", "createRef"], url: "", params: { owner: "owner", repo: "repo", ref: "refs/heads/x" } },
      {},
      { kind: "write", record: record("git_ref", null, { expected: { ref: "refs/heads/x" } }), targets: [{ ...repository, ref: "refs/heads/x" }] },
    ],
    ["the approved base URL", { names: ["rest", "issues", "create"], url: "/repos/owner/repo/issues", params: { baseUrl: "https://api.github.com/" } }, {}, { kind: "write", record: record("issue"), targets: [repository] }],
    [
      "an absolute approved URL",
      { names: ["request"], url: "https://api.github.com/repos/owner/repo/issues?x=1", body: { title: "t" } },
      {},
      { kind: "write", record: record("unknown", null, { expected: { title: "t" } }), targets: [repository] },
    ],
    ["a paginated read", { names: ["paginate"], method: "GET", url: "/repos/owner/repo/issues" }, {}, { kind: "read" }],
    ["a compiled Issue target", { ...issueUpdate, body: null, compiled_resources: [issue] }, {}, { kind: "write", record: record("issue", 7), targets: [issue] }],
    [
      "a compiled git tree",
      { names: ["rest", "git", "createTree"], url: "/repos/owner/repo/git/trees", params: { tree: [{ path: "a.txt" }] }, compiled_resources: [{ ...repository, path: "a.txt" }] },
      {},
      { kind: "write", record: record("git_tree"), targets: [{ ...repository, path: "a.txt" }] },
    ],
    [
      "a git tree",
      { names: ["rest", "git", "createTree"], url: "/repos/owner/repo/git/trees", params: { tree: [{ path: "a.txt" }, { path: "b.txt" }] } },
      {},
      {
        kind: "write",
        record: record("git_tree"),
        targets: [
          { ...repository, path: "a.txt" },
          { ...repository, path: "b.txt" },
        ],
      },
    ],
    [
      "a compiled pull head",
      { names: ["rest", "pulls", "create"], url: "/repos/owner/repo/pulls", params: { head: "feature" }, compiled_resources: [{ ...repository, ref: "refs/heads/feature" }] },
      {},
      { kind: "write", record: record("pull_request"), targets: [{ ...repository, ref: "refs/heads/feature" }] },
    ],
  ])("resolves %s", async (_name, call, options, want) => {
    await inClaimExecution(async x => {
      expect(await gate(x, call)).toEqual(want);
    }, options);
  });

  it.each([
    ["a Pull Request URL that is not the Issue's", issueUpdate, pullRequest({}, { pull_request: { url: "x" } }), "", "Claim Pull Request target cannot be independently resolved"],
    ["a Pull Request of another number", issueUpdate, pullRequest({ number: 8 }), "", "Claim Pull Request parent identity mismatch"],
    ["a Pull Request of another repository", issueUpdate, pullRequest({ base: { repo: { full_name: "other/repo", id: 1 } } }), "", "Claim Pull Request repository identity mismatch"],
    ["a Pull Request of a recreated repository", issueUpdate, pullRequest({ base: { repo: { full_name: SCENARIO_REPOSITORY, id: 2 } } }), "", "Claim Pull Request repository identity changed"],
    ["an Issue of another number", issueUpdate, onGet("/repos/owner/repo/issues/7", [200, { id: 17, number: 8 }]), "", "Claim effect parent identity mismatch"],
    ["a renamed repository", issueUpdate, onGet("/repos/owner/repo", [200, { id: 1, full_name: "x/y" }]), "", "Claim effect repository identity mismatch"],
    ["an API not served by the GitHub server", issueUpdate, { env: { GITHUB_SERVER_URL: "https://ghe.example.com" } }, "", "Claim effect API endpoint does not match the configured GitHub server"],
    [
      "a comment of another ID",
      { names: ["rest", "issues", "updateComment"], method: "PATCH", url: "/repos/owner/repo/issues/comments/55" },
      onGet("/repos/owner/repo/issues/comments/55", [200, { id: 56 }]),
      "",
      "Claim comment target identity mismatch",
    ],
    [
      "a comment without a parent",
      { names: ["rest", "issues", "updateComment"], method: "PATCH", url: "/repos/owner/repo/issues/comments/55" },
      onGet("/repos/owner/repo/issues/comments/55", [200, { id: 55, issue_url: "x" }]),
      "",
      "Claim comment target has no independently resolved parent",
    ],
    [
      "an unsafe number",
      { names: ["rest", "issues", "update"], method: "PATCH", url: "/repos/{owner}/{repo}/issues/{issue_number}", params: { owner: "owner", repo: "repo", issue_number: "99999999999999999999" } },
      {},
      "",
      "Claim resource number is invalid",
    ],
    ["a non-string ref selector", { names: ["rest", "git", "updateRef"], method: "PATCH", url: "/repos/owner/repo/git/refs/heads/a", params: { ref: 5 } }, {}, "request_invalid", "resource.ref must be a string"],
    [
      "a selector no target field binds",
      { names: ["rest", "repos", "updateRelease"], method: "PATCH", url: "/repos/owner/repo/releases/{release_id}", params: { release_id: 9 } },
      {},
      "",
      "Unsupported Claim effect target field: release_id",
    ],
    ["a non-string base URL", { names: ["rest", "issues", "create"], url: "/repos/owner/repo/issues", params: { baseUrl: 5 } }, {}, "", "Claim API target is not a valid URL"],
    ["a protocol-relative URL", { names: ["request"], url: "//evil.example/repos/owner/repo/issues" }, {}, "", "Claim clients cannot use an unapproved API origin"],
    ["a malformed path encoding", { names: ["request"], url: "/repos/owner/repo/issues/%ZZ" }, {}, "", "Claim native target has malformed path encoding"],
    ["a non-object compiled target", { ...issueUpdate, compiled_resources: ["x"] }, {}, "", "Native adapter operation conflicts with its independently resolved Claim target"],
  ])("refuses %s", async (_name, call, options, code, message) => {
    await inClaimExecution(async x => {
      const error = await gate(x, call).then(
        () => undefined,
        failure => failure
      );
      expect(error).toBeInstanceOf(Error);
      expect(error.message).toContain(message);
      if (code !== "") expect(errorCode(error)).toBe(code);
    }, options);
  });

  describe("Work effect_contract targets", () => {
    const comment = { names: ["rest", "issues", "createComment"], url: "/repos/owner/repo/issues/7/comments", params: { owner: "owner", repo: "repo", issue_number: 7 }, body: { body: "x" } };
    const selector = { repository: SCENARIO_REPOSITORY, repository_id: "1", kind: "pull_request", number: "7" };
    /** @param {any} x @param {unknown} targets @param {Record<string, any>} call */
    const boundGate = (x, targets, call) => {
      const [member] = x.assignment.claims;
      const assignment = { ...x.assignment, claims: [{ ...member, work: { ...member.work, effect_contract: { version: 1, targets } } }] };
      return effects.effectGate(x.runtime, { assignment, protocol: "rest", method: "POST", ...call });
    };

    // Issue endpoints on a Pull Request resolve as kind pull_request, so one selector covers every stale-PR write.
    it.each([
      ["a comment through the Issue endpoint", comment],
      ["labels through the Issue endpoint", { names: ["rest", "issues", "addLabels"], url: "/repos/owner/repo/issues/7/labels", params: { owner: "owner", repo: "repo", issue_number: 7 }, body: { labels: ["stale"] } }],
      ["a close through the Pull Request endpoint", { names: ["rest", "pulls", "update"], method: "PATCH", url: "/repos/owner/repo/pulls/7", params: { owner: "owner", repo: "repo", pull_number: 7 }, body: { state: "closed" } }],
    ])("allows %s on the bound Pull Request", async (_name, call) => {
      await inClaimExecution(async x => {
        expect((await boundGate(x, [selector], call)).targets).toEqual([pull]);
      }, pullRequest({}));
    });

    it("lets a repository-only selector authorize any write in its repository", async () => {
      await inClaimExecution(async x => {
        const label = { names: ["rest", "issues", "createLabel"], url: "/repos/owner/repo/labels", body: { name: "stale" } };
        expect((await boundGate(x, [{ repository: SCENARIO_REPOSITORY }], label)).targets).toEqual([repository]);
      }, pullRequest({}));
    });
    it.each([
      ["another Pull Request", [{ ...selector, number: "8" }], comment, "effect target lies outside the Work effect_contract targets"],
      ["a repository-level write", [selector], { names: ["rest", "issues", "createLabel"], url: "/repos/owner/repo/labels", body: { name: "stale" } }, "effect target lies outside the Work effect_contract targets"],
      ["an empty selector list", [], comment, "Work effect_contract targets must list 1 to 128 effect resource selectors"],
      ["a non-string selector field", [{ ...selector, number: 7 }], comment, "effect target fields must be closed bounded nonempty identities"],
    ])("refuses %s", async (_name, targets, call, message) => {
      await inClaimExecution(async x => {
        await expect(boundGate(x, targets, call)).rejects.toThrow(message);
      }, pullRequest({}));
    });

    it.each([
      ["an array contract", [{ targets: [selector] }]],
      ["a misspelled targets key", { version: 1, target: [selector] }],
    ])("refuses a write under %s", async (_name, contract) => {
      await inClaimExecution(async x => {
        const [member] = x.assignment.claims;
        const assignment = { ...x.assignment, claims: [{ ...member, work: { ...member.work, effect_contract: contract } }] };
        await expect(effects.effectGate(x.runtime, { assignment, protocol: "rest", method: "POST", ...comment })).rejects.toThrow("Work effect_contract must be an object of version, kind, no_writes, outputs and targets");
      }, pullRequest({}));
    });
  });
});

// Claim clients call Octokit endpoints and GraphQL through the gate.
describe("work_queue_effects Claim client calls", () => {
  const comments = "/repos/{owner}/{repo}/issues/{issue_number}/comments";

  it.each([
    [
      "an Issue comment",
      ["rest", "issues", "createComment"],
      "POST",
      comments,
      { owner: "owner", repo: "repo", issue_number: 7, body: "x" },
      { id: 77, issue_url: "https://api.github.com/repos/owner/repo/issues/7" },
      { repository: SCENARIO_REPOSITORY, number: 7, kind: "comment", expected: { body: "x" }, outcome: "succeeded", id: "77" },
    ],
    [
      "an Issue update",
      ["rest", "issues", "update"],
      "PATCH",
      "/repos/{owner}/{repo}/issues/{issue_number}",
      { owner: "owner", repo: "repo", issue_number: 7, title: "t" },
      { id: 17, number: 7 },
      { repository: SCENARIO_REPOSITORY, number: 7, kind: "issue", expected: { title: "t" }, outcome: "succeeded", id: "17" },
    ],
    [
      "a git blob",
      ["rest", "git", "createBlob"],
      "POST",
      "/repos/{owner}/{repo}/git/blobs",
      { owner: "owner", repo: "repo", content: "aGk=", encoding: "base64" },
      { sha: "32f95c0d1244a78b2be1bab8de17906fabb2c4a8" },
      { repository: SCENARIO_REPOSITORY, number: null, kind: "git_blob", expected: {}, outcome: "succeeded", id: "32f95c0d1244a78b2be1bab8de17906fabb2c4a8" },
    ],
    [
      "a git ref",
      ["rest", "git", "createRef"],
      "POST",
      "/repos/{owner}/{repo}/git/refs",
      { owner: "owner", repo: "repo", ref: "refs/heads/zz", sha: "b".repeat(40) },
      { object: { sha: "b".repeat(40), type: "commit" }, ref: "refs/heads/zz" },
      { repository: SCENARIO_REPOSITORY, number: null, kind: "git_ref", expected: { ref: "refs/heads/zz", sha: "b".repeat(40) }, outcome: "succeeded", id: "b".repeat(40) },
    ],
    ["a read", ["rest", "repos", "get"], "GET", "/repos/{owner}/{repo}", { owner: "owner", repo: "repo" }, { default_branch: "main", full_name: SCENARIO_REPOSITORY, id: 1, node_id: "R_1", size: 1 }, null],
  ])("restCall performs %s", async (_name, names, method, template, parameters, data, want) => {
    await inClaimExecution(async x => {
      const before = x.effectRecords().length;
      expect(await effects.restCall(x, names, method, template, parameters)).toEqual(data);
      const records = x.effectRecords().slice(before);
      expect(records).toEqual(want === null ? [] : [expect.objectContaining(want)]);
    });
  });

  it.each([
    ["a missing parameter", { owner: "owner", repo: "repo" }, "", "Claim native request is missing its issue_number parameter"],
    ["an empty parameter", { owner: "owner", repo: "repo", issue_number: "" }, "request_invalid", "Claim native request parameter issue_number must be a non-empty string or an integer"],
  ])("restCall refuses %s", async (_name, parameters, code, message) => {
    await inClaimExecution(async x => {
      const error = await effects.restCall(x, ["rest", "issues", "createComment"], "POST", comments, parameters).then(
        () => undefined,
        failure => failure
      );
      expect(error.message).toContain(message);
      if (code !== "") expect(errorCode(error)).toBe(code);
    });
  });

  it("graphCall records a mutation and passes a read", async () => {
    await inClaimExecution(async x => {
      const before = x.effectRecords().length;
      const query = `mutation($input: AddCommentInput!) { addComment(input: $input) { clientMutationId } }`;
      const variables = { input: { subjectId: "I_7", body: "x" } };
      const response = await effects.graphCall(x, query, variables);
      expect(response).toEqual({ addComment: { clientMutationId: null } });
      expect(x.effectRecords().slice(before)).toEqual([expect.objectContaining({ repository: SCENARIO_REPOSITORY, number: null, kind: "graphql", outcome: "succeeded", id: effects.graphEffectIdentity(query, variables, response) })]);
      const reads = x.effectRecords().length;
      expect(await effects.graphCall(x, "{ viewer { login } }", {})).toEqual({ addComment: { clientMutationId: null } });
      expect(x.effectRecords()).toHaveLength(reads);
    });
  });
});

// A GraphQL mutation is resolved from its node IDs, named repositories, refs
// and paths, and every target is re-proved.
describe("work_queue_effects GraphQL gate", () => {
  const repository = { host: "github.com", repository: SCENARIO_REPOSITORY, repository_id: "1" };
  const issue = { ...repository, kind: "issue", number: "7", resource_id: "17" };
  const record = { repository: SCENARIO_REPOSITORY, number: null, kind: "graphql" };
  /** @param {string} field */
  const mutation = field => `mutation($input: X!) { ${field}(input: $input) { y } }`;
  /** @param {any} x @param {string} query @param {unknown} variables */
  const gate = (x, query, variables) => effects.effectGate(x.runtime, { assignment: x.assignment, protocol: "graphql", query, variables });
  /** @param {number} depth @returns {unknown} */
  const nested = depth => (depth === 0 ? 1 : { a: nested(depth - 1) });

  it.each([
    ["allows a node of a bound Issue", "7", null],
    ["refuses a node outside the bound Issue", "8", "effect target lies outside the Work effect_contract targets"],
  ])("%s under Work effect_contract targets", async (_name, number, message) => {
    await inClaimExecution(async x => {
      const [member] = x.assignment.claims;
      const targets = [{ repository: SCENARIO_REPOSITORY, kind: "issue", number }];
      const assignment = { ...x.assignment, claims: [{ ...member, work: { ...member.work, effect_contract: { version: 1, targets } } }] };
      const result = effects.effectGate(x.runtime, { assignment, protocol: "graphql", query: mutation("addComment"), variables: { input: { subjectId: "I_7", body: "x" } } });
      if (message === null) await expect(result).resolves.toEqual({ kind: "write", record, targets: [issue] });
      else await expect(result).rejects.toThrow(message);
    });
  });

  it.each([
    ["a node", "addComment", { subjectId: "I_7", body: "x" }, { kind: "write", record, targets: [issue] }],
    ["repeated node IDs", "closeIssue", { issueIds: ["I_7", "I_7"], clientMutationId: "I_9" }, { kind: "write", record, targets: [issue] }],
    [
      "a commit on a named branch",
      "createCommitOnBranch",
      { branch: { repositoryNameWithOwner: SCENARIO_REPOSITORY, branchName: "feature" }, fileChanges: { additions: [{ path: "a.txt" }], deletions: [{ path: "b.txt" }] } },
      {
        kind: "write",
        record: { ...record, operation: "createCommitOnBranch", branch_name: "feature" },
        targets: [
          { ...repository, path: "a.txt", ref: "refs/heads/feature" },
          { ...repository, path: "b.txt", ref: "refs/heads/feature" },
        ],
      },
    ],
    ["a commit on a branch node", "createCommitOnBranch", { branch: { id: "R_1" } }, { kind: "write", record: { ...record, operation: "createCommitOnBranch" }, targets: [repository] }],
    ["a created ref", "createRef", { repositoryId: "R_1", name: "refs/heads/x" }, { kind: "write", record, targets: [{ ...repository, ref: "refs/heads/x" }] }],
    [
      "updated refs",
      "updateRefs",
      { repositoryId: "R_1", refUpdates: [{ name: "refs/heads/x" }, { name: "refs/heads/y" }] },
      {
        kind: "write",
        record,
        targets: [
          { ...repository, ref: "refs/heads/x" },
          { ...repository, ref: "refs/heads/y" },
        ],
      },
    ],
  ])("resolves %s", async (_name, field, input, want) => {
    await inClaimExecution(async x => {
      expect(await gate(x, mutation(field), { input })).toEqual(want);
    });
  });

  it.each([
    ["a foreign node", "addComment", { subjectId: "I_9" }, "E004", "work_queue_effect_scope_denied"],
    ["no ref updates", "updateRefs", { repositoryId: "R_1", refUpdates: [] }, "", "Claim GraphQL ref requires bounded native names"],
    ["a short ref name", "createRef", { repositoryId: "R_1", name: "heads/x" }, "", "Claim GraphQL ref has no resolved native name"],
    ["a non-object branch", "createCommitOnBranch", { branch: "x" }, "", "Claim GraphQL commit has no resolved branch"],
    ["a named repository without a branch name", "createCommitOnBranch", { branch: { repositoryNameWithOwner: SCENARIO_REPOSITORY } }, "", "Claim GraphQL commit has no resolved branch name"],
    ["a branch without a target", "createCommitOnBranch", { branch: {} }, "", "Claim GraphQL commit has no resolved branch target"],
    ["non-object file changes", "createCommitOnBranch", { branch: { id: "R_1" }, fileChanges: "x" }, "", "Claim GraphQL commit has no resolved file changes"],
    ["non-array additions", "createCommitOnBranch", { branch: { id: "R_1" }, fileChanges: { additions: "x" } }, "", "Claim GraphQL commit requires bounded file changes"],
    ["an addition without a path", "createCommitOnBranch", { branch: { id: "R_1" }, fileChanges: { additions: [{}] } }, "", "Claim GraphQL commit has an unresolved file path"],
    ["no node or repository", "closeThing", { body: "x" }, "", "Claim GraphQL effect has no resolved node targets"],
    ["a non-string repository", "createThing", { repositoryNameWithOwner: 5 }, "", "Claim GraphQL repository target is invalid"],
    ["a non-string node ID", "closeIssue", { issueId: 5 }, "", "Claim effect node target is invalid"],
    ["deep arguments", "closeIssue", nested(18), "", "Claim effect target depth exceeded"],
    ["deep arguments under clientMutationId", "closeIssue", { issueId: "I_7", clientMutationId: nested(18) }, "", "Claim effect target depth exceeded"],
    ["too many node IDs", "closeIssue", { issueIds: Array.from({ length: 129 }, (_, index) => `I_${index + 10}`) }, "", "Claim effect target count exceeded"],
  ])("refuses %s", async (_name, field, input, code, message) => {
    await inClaimExecution(async x => {
      const error = await gate(x, mutation(field), { input }).then(
        () => undefined,
        failure => failure
      );
      expect(error).toBeInstanceOf(Error);
      expect(error.message).toContain(message);
      if (code !== "") expect(errorCode(error)).toBe(code);
    });
  });

  // The node query's answer for node I_7, as the native target it binds or the refusal.
  const native = { nameWithOwner: SCENARIO_REPOSITORY, databaseId: 1 };
  it.each([
    ["a Pull Request", [{ id: "I_7", __typename: "PullRequest", databaseId: 27, number: 7, repository: native }], [{ ...issue, kind: "pull_request", resource_id: "27" }], ""],
    ["a comment of an Issue", [{ id: "I_7", __typename: "IssueComment", databaseId: 55, issue: { __typename: "Issue", databaseId: 17, number: 7, repository: native } }], [{ ...issue, comment_id: "55" }], ""],
    ["a Ref", [{ id: "I_7", __typename: "Ref", name: "feature", prefix: "refs/heads/", repository: native }], [{ ...repository, ref: "refs/heads/feature" }], ""],
    ["no nodes", [], null, "Claim GraphQL effect targets could not be independently resolved"],
    ["another node", [{ id: "X", __typename: "Issue", repository: native }], null, "Claim GraphQL effect node identity mismatch"],
    ["a null node", [null], null, "Claim transport requires resolved object parameters"],
    ["a node without a repository", [{ id: "I_7", __typename: "Issue" }], null, "Unsupported Claim GraphQL effect resource"],
    ["a Ref without a native prefix", [{ id: "I_7", __typename: "Ref", name: "x", prefix: "heads/", repository: native }], null, "Claim GraphQL Ref has no resolved native name"],
  ])("binds the node query's %s", async (_name, nodes, targets, message) => {
    const intercept = (/** @type {any} */ request) => (request.path === "/graphql" && String(request.body?.query).includes("WorkQueueEffectTargets") ? [200, { data: { nodes } }] : undefined);
    await inClaimExecution(
      async x => {
        const result = gate(x, mutation("closeIssue"), { input: { issueId: "I_7" } });
        if (message !== "") {
          await expect(result).rejects.toThrow(message);
          return;
        }
        expect(await result).toEqual({ kind: "write", record, targets });
      },
      { intercept }
    );
  });

  it("refuses a ref update that conflicts with its Ref node", async () => {
    const nodes = [{ id: "I_7", __typename: "Ref", name: "feature", prefix: "refs/heads/", repository: native }];
    const intercept = (/** @type {any} */ request) => (request.path === "/graphql" ? [200, { data: { nodes } }] : undefined);
    await inClaimExecution(
      async x => {
        await expect(gate(x, mutation("updateRefs"), { input: { refId: "I_7", refUpdates: [{ name: "refs/heads/other" }] } })).rejects.toThrow("Claim GraphQL ref conflicts with its native node target");
      },
      { intercept }
    );
  });
});
