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
 * Compares fn over [label, ...args] cases with golden <family>/cases.jsonl (Go runClaimCases).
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
  // effect_graphql_test.go TestEffectGraphqlIsGraphMutation: [name, query, "mutation" | "query" | "invalid"].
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

  // TestEffectGraphqlCommitOnBranchReceipt: the receipt of a single createCommitOnBranch root, else null.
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
});

describe("work_queue_effects scenarios", () => {
  it("S16", async () => {
    const fixture = JSON.parse(fs.readFileSync(path.join(SCENARIOS, "S16.json"), "utf8"));
    expectGolden("scenario", "S16", await runScenario(fixture));
  }, 60000);
});

// Go effect_gate.go gateREST/resolveRESTResource: a REST write is resolved
// from the selectors its endpoint consumes and every target is re-proved;
// the refusals carry effect_gate.go's texts.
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
});
