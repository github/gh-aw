const fs = require("node:fs");
const path = require("node:path");
const os = require("node:os");
const { randomUUID } = require("node:crypto");
const { spawnSync } = require("node:child_process");
const { parseTestPolicy } = require("./tested_candidate_supervisor.cjs");
const { validateTestProposal, readTestProposal } = require("./tested_candidate_proposal.cjs");

const image = "test/runtime@sha256:" + "a".repeat(64);
const command = ["sh", "-c", "printf '%s' \"$1\"", "sh", "$(ignored)"];
const env = { GITHUB_EVENT_NAME: "push", GITHUB_SHA: "1".repeat(40), GITHUB_REPOSITORY: "example/repo", GITHUB_REF: "refs/heads/main" };
const proposal = { type: "create_pull_request", branch: "topic/change", repo: env.GITHUB_REPOSITORY, base_branch: "main", title: "hello", body: "world", output_id: "so_123456789abc" };
const identity = { repository: env.GITHUB_REPOSITORY, base: env.GITHUB_SHA, branch: "topic/change" };

describe("trusted test policy", () => {
  it("keeps a pinned image and literal argument boundaries", () => {
    expect(parseTestPolicy(JSON.stringify({ image, command }))).toEqual({ image, command });
  });
  it.each([
    { image: "test/runtime:latest" },
    { image: "test/runtime@sha256:0123" },
    { image: "--mount@sha256:" + "a".repeat(64) },
    { image: image + "\n" },
    { image: "a".repeat(510) + image },
    { command: "sh -c test" },
    { command: [] },
    { command: Array(65).fill("x") },
    { command: ["ls", ""] },
    { command: ["ls", "${{ github.actor }}"] },
    { command: ["ls", "a\0b"] },
    { command: ["x".repeat(4097)] },
    { command: [42] },
    { env: ["GITHUB_TOKEN"] },
  ])("rejects invalid policy %#", override => {
    expect(() => parseTestPolicy(JSON.stringify({ image, command, ...override }))).toThrow();
  });
});

describe("branch-run proposal identity", () => {
  it("accepts a same-repository single head on either supported event", () => {
    for (const event of ["push", "workflow_dispatch"]) {
      expect(validateTestProposal({ ...proposal, head_repo: "example/repo", base_commit: env.GITHUB_SHA, base: "main" }, { ...env, GITHUB_EVENT_NAME: event })).toEqual(identity);
    }
  });
  it.each([
    { repo: "other/repo" },
    { head_repo: "other/repo" },
    { base_commit: "2".repeat(40) },
    { base: "release" },
    { base_branch: "release" },
    { branch: "main" },
    { branch: undefined },
    { branch: "x\n" },
    { branch: "refs/heads/other" },
    { branch: "-fail" },
    { branch: "a..b" },
    { branch: "a/.b" },
    { dependencies: [] },
    { stack_root: "main" },
    { stack_position: 1 },
    { labels: ["x"] },
    { patch_path: "alternate" },
    { command: ["other"] },
    { image: "other" },
  ])("rejects unsupported proposal %#", override => {
    expect(() => validateTestProposal({ ...proposal, ...override }, env)).toThrow();
  });
  it.each([
    { GITHUB_REF: "refs/tags/main" },
    { GITHUB_REF: "refs/pull/1/merge" },
    { GITHUB_EVENT_NAME: "pull_request_target" },
    { GITHUB_EVENT_NAME: "schedule" },
    { GITHUB_SHA: "HEAD" },
    { GITHUB_REF_TYPE: "tag" },
    { GITHUB_REF_NAME: "elsewhere" },
    { GITHUB_HEAD_REF: "pr-head" },
  ])("rejects unsupported trigger %#", override => {
    expect(() => validateTestProposal(proposal, { ...env, ...override })).toThrow();
  });
});

describe("untrusted agent output", () => {
  let root, file;
  beforeEach(() => {
    root = path.join(os.tmpdir(), `gh-aw-proposal-test-${randomUUID()}`);
    fs.mkdirSync(root, { mode: 0o700 });
    file = path.join(root, "agent_output.json");
  });
  afterEach(() => fs.rmSync(root, { recursive: true, force: true }));
  function read() {
    return readTestProposal({ ...env, GH_AW_TEST_ARTIFACT_DIR: root });
  }
  it("counts only canonical proposals and refuses ambiguous envelopes", () => {
    fs.writeFileSync(file, JSON.stringify({ items: [{ type: "noop" }, proposal] }));
    expect(read()).toEqual(identity);
    for (const items of [[], [proposal, proposal], [proposal, { ...proposal, type: "create-pull-request" }], [proposal, { tool: "create_pull_request" }], [proposal, { name: "create_pull_request", type: "other" }]]) {
      fs.writeFileSync(file, JSON.stringify({ items }));
      expect(read).toThrow();
    }
    fs.writeFileSync(file, `{"items":[],"items":[${JSON.stringify(proposal)}]}`);
    expect(read).toThrow();
  });
  it("rejects reported collection errors and malformed errors fields", () => {
    for (const errors of [["collection failed"], [null], "collection failed", "", { length: 0 }, false, 0, null]) {
      fs.writeFileSync(file, JSON.stringify({ items: [proposal], errors }));
      expect(read).toThrow("Unsupported tested candidate proposal");
    }
  });
  it("rejects nonregular or oversized proposal files", () => {
    fs.writeFileSync(path.join(root, "target"), JSON.stringify({ items: [proposal] }));
    fs.symlinkSync("target", file);
    expect(read).toThrow();
    fs.unlinkSync(file);
    fs.writeFileSync(file, "");
    fs.truncateSync(file, 8 * 1024 * 1024 + 1);
    expect(read).toThrow();
  });
  it("prints only a constant failure, never parser diagnostics or workflow commands", () => {
    fs.writeFileSync(file, '{"items":[::warning::candidate controlled bytes');
    const output = path.join(root, "out");
    fs.writeFileSync(output, "");
    const run = spawnSync(process.execPath, [require.resolve("./tested_candidate_supervisor.cjs")], {
      env: { ...env, GH_AW_TEST_POLICY: JSON.stringify({ image, command }), GH_AW_AGENT_OUTPUT: file, GITHUB_OUTPUT: output },
      encoding: "utf8",
    });
    expect(run.status).toBe(1);
    expect(run.stdout).toBe("");
    expect(run.stderr).toBe("Tested candidate verification failed; no evidence published.\n");
    expect(fs.readFileSync(output, "utf8")).toBe("");
  });
});
