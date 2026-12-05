import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { execFileSync } from "node:child_process";
import { createRequire } from "node:module";
import fs from "node:fs";
import path from "node:path";
import os from "node:os";
import { fileURLToPath } from "node:url";
import { expectExecutionProvenance, useExecutionProvenanceFixture } from "./test_execution_provenance.js";

const require = createRequire(import.meta.url);
const { main } = require("./create_pull_request.cjs");
const { prepareTestedCandidate } = require("./tested_candidate.cjs");
const { embedBaseCommit } = require("./generate_git_patch.cjs");
useExecutionProvenanceFixture();

const message = { type: "create_pull_request", branch: "candidate", title: "Review candidate", body: "Check @outsider", draft: false };
const policy = { image: `example.invalid/check@sha256:${"a".repeat(64)}`, command: ["check"] };
const config = { tested_candidate: policy };
const baseBranch = "release/v1";
const repository = "test-owner/test-repo";
let root, cwd, artifactDir, base, evidence, api, remote;

function git(dir, args, input) {
  return execFileSync("git", ["-C", dir, ...args], { input, encoding: "utf8", stdio: ["pipe", "pipe", "pipe"] }).trimEnd();
}

// The REST double has only the base checkout, not the local candidate objects.
// Git hashes the REST payload (including blob bytes, deletes and modes) and
// signs that actual tree and parent with an ephemeral fixture SSH key.
function restDouble() {
  const refs = new Map([[`refs/heads/${baseBranch}`, base]]);
  const key = path.join(root, "signer");
  execFileSync("ssh-keygen", ["-q", "-t", "ed25519", "-f", key, "-N", ""]);
  git(remote, ["config", "gpg.format", "ssh"]);
  git(remote, ["config", "user.signingKey", key]);
  const signers = path.join(root, "allowed_signers");
  fs.writeFileSync(signers, `tester ${fs.readFileSync(`${key}.pub`, "utf8")}`);
  git(remote, ["config", "gpg.ssh.allowedSignersFile", signers]);
  const rest = {
    git: {
      getRef: vi.fn(async ({ ref }) => {
        const sha = refs.get(`refs/${ref}`);
        if (!sha) throw Object.assign(new Error("Not Found"), { status: 404 });
        return { data: { ref: `refs/${ref}`, object: { type: "commit", sha } } };
      }),
      createBlob: vi.fn(async ({ content, encoding }) => ({ data: { sha: git(remote, ["hash-object", "-w", "--stdin"], Buffer.from(content, encoding)) } })),
      createTree: vi.fn(async ({ base_tree, tree }) => {
        git(remote, ["read-tree", base_tree]);
        for (const { mode, sha, path } of tree) {
          if (sha === null) git(remote, ["update-index", "--force-remove", "--", path]);
          else git(remote, ["update-index", "--add", "--cacheinfo", mode, sha, path]);
        }
        return { data: { sha: git(remote, ["write-tree"]) } };
      }),
      createCommit: vi.fn(async ({ tree, parents, message }) => {
        const sha = git(remote, ["commit-tree", "-S", tree, ...parents.flatMap(p => ["-p", p]), "-m", message]);
        git(remote, ["verify-commit", sha]);
        return {
          data: {
            sha,
            tree: { sha: git(remote, ["show", "-s", "--format=%T", sha]) },
            parents: git(remote, ["show", "-s", "--format=%P", sha])
              .split(" ")
              .map(sha => ({ sha })),
            verification: { verified: true, reason: "valid" },
          },
        };
      }),
      createRef: vi.fn(async ({ ref, sha }) => {
        if (refs.has(ref)) throw Object.assign(new Error("Reference already exists"), { status: 422 });
        refs.set(ref, sha);
        return { data: { ref, object: { sha, type: "commit" } } };
      }),
    },
    pulls: {
      create: vi.fn(async ({ head, base }) => ({ data: { id: 1, number: 1, html_url: `https://github.com/${repository}/pull/1`, head: { sha: refs.get(`refs/heads/${head}`) }, base: { sha: refs.get(`refs/heads/${base}`) } } })),
    },
  };
  return { refs, rest };
}

const setEvidence = data => vi.stubEnv("GH_AW_TESTED_CANDIDATE_EVIDENCE", JSON.stringify(data));
const artifact = pathName => path.join(artifactDir, pathName);
const invoke = async (cfg = config, item = message) => (await main(cfg))(item, {});

beforeEach(() => {
  root = fs.mkdtempSync(path.join(os.tmpdir(), "publisher-fixture-"));
  cwd = path.join(root, "checkout");
  remote = path.join(root, "api");
  artifactDir = path.join(root, "artifact");
  [cwd, artifactDir].forEach(p => fs.mkdirSync(p));
  for (const [name, value] of Object.entries({
    GITHUB_REF: `refs/heads/${baseBranch}`,
    GITHUB_REF_NAME: baseBranch,
    GITHUB_REF_TYPE: "branch",
    GITHUB_BASE_REF: "",
    GITHUB_HEAD_REF: "",
    GITHUB_EVENT_NAME: "push",
    GITHUB_WORKSPACE: cwd,
    GH_AW_TEST_ARTIFACT_DIR: artifactDir,
    GH_AW_PROMPTS_DIR: fileURLToPath(new URL("../md/", import.meta.url)),
    GH_AW_DETECTION_CONCLUSION: "success",
    GH_AW_SAFE_OUTPUTS_STAGED: "false",
    GIT_AUTHOR_NAME: "Fixture",
    GIT_COMMITTER_NAME: "Publisher",
    GIT_AUTHOR_EMAIL: "tester@example.invalid",
    GIT_COMMITTER_EMAIL: "tester@example.invalid",
    GIT_CONFIG_NOSYSTEM: "1",
    GIT_CONFIG_GLOBAL: "/dev/null",
  }))
    vi.stubEnv(name, value);
  git(cwd, ["init", "-q", "-b", baseBranch]);
  fs.writeFileSync(path.join(cwd, "old"), "remove\n");
  fs.writeFileSync(path.join(cwd, "stay"), "preserve\n");
  git(cwd, ["add", "."]);
  git(cwd, ["commit", "-qm", "base"]);
  base = git(cwd, ["rev-parse", "HEAD"]);
  vi.stubEnv("GITHUB_SHA", base);
  git(root, ["clone", "-q", "--no-local", cwd, remote]);
  git(cwd, ["checkout", "-qb", message.branch]);
  const executable = path.join(cwd, "binary");
  fs.writeFileSync(executable, Buffer.from([255, 0, 254, 10]), { mode: 0o755 });
  fs.unlinkSync(path.join(cwd, "old"));
  git(cwd, ["add", "-A"]);
  git(cwd, ["commit", "-qm", "candidate"]);
  const prefix = `aw-test-owner-test-repo-${message.branch}`;
  fs.writeFileSync(artifact(`${prefix}.patch`), embedBaseCommit(git(cwd, ["format-patch", "--binary", "--full-index", "--stdout", `${base}..HEAD`]) + "\n", base));
  git(cwd, ["bundle", "create", artifact(`${prefix}.bundle`), `refs/heads/${message.branch}`, `^${base}`]);
  git(cwd, ["checkout", "-q", base]);
  fs.writeFileSync(artifact("agent_output.json"), JSON.stringify({ items: [message] }));
  api = restDouble();
  vi.stubGlobal("github", { rest: api.rest });
  vi.stubGlobal("context", { payload: {}, repo: { owner: "test-owner", repo: "test-repo" }, runId: 12345 });
  vi.stubGlobal("core", { warning: vi.fn(), info: vi.fn(), debug: vi.fn(), summary: { addRaw: vi.fn().mockReturnThis(), write: vi.fn() } });
  evidence = prepareTestedCandidate({ cwd, artifactDir, repository, base, branch: message.branch, policy, runId: "12345", runAttempt: "1" }).evidence;
  // Object key order is not part of JSON structure.
  setEvidence(Object.fromEntries(Object.entries(evidence).reverse()));
});
afterEach(() => {
  vi.unstubAllGlobals();
  fs.rmSync(root, { recursive: true, force: true });
});

describe("exact tested draft publisher", () => {
  it("publishes only the verified tree and parent; duplicate invocation and rerun cannot move or mint another head", async () => {
    const handler = await main(config);
    const result = await handler(message, {});
    const { head, body, base: target, draft } = api.rest.pulls.create.mock.calls[0][0];
    expect(target).toBe(baseBranch);
    expect(draft).toBe(true);
    expect(body).toContain("Check `@outsider`");
    expectExecutionProvenance(body);
    expect(result.commit_sha).not.toBe(evidence.candidate_commit);
    expect(result.head_sha).toBe(api.refs.get(`refs/heads/${head}`));
    expect(git(remote, ["rev-parse", `${result.head_sha}^{tree}`])).toBe(evidence.candidate_tree);
    expect(git(remote, ["rev-parse", `${result.head_sha}^`])).toBe(base);
    await expect(handler(message)).rejects.toThrow(/exactly one/);
    vi.stubEnv("GITHUB_RUN_ATTEMPT", "2");
    setEvidence({ ...evidence, run_attempt: "2" });
    await expect(invoke()).rejects.toThrow(/new head ref/);
    expect(api.rest.git.createRef).toHaveBeenCalledTimes(1);
    expect(api.rest.pulls.create).toHaveBeenCalledTimes(1);
  });

  it.each(["wrong base", "wrong tree", "changed policy", "missing field", "extra field", "missing output", "invalid JSON", "ambiguous proposal", "cross-repo", "file protection", "file limit", "tag", "staged"])(
    "has no remote writes for %s",
    async reason => {
      let settings = config,
        item = message;
      if (reason === "wrong base") setEvidence({ ...evidence, base_commit: evidence.candidate_commit });
      if (reason === "wrong tree") setEvidence({ ...evidence, candidate_tree: evidence.candidate_commit });
      if (reason === "changed policy") settings = { tested_candidate: { ...policy, command: ["other"] } };
      if (reason === "missing field") setEvidence({ ...evidence, patch_sha256: undefined });
      if (reason === "extra field") setEvidence({ ...evidence, extension: { verify: true } });
      if (reason === "missing output") vi.stubEnv("GH_AW_TESTED_CANDIDATE_EVIDENCE", undefined);
      if (reason === "invalid JSON") vi.stubEnv("GH_AW_TESTED_CANDIDATE_EVIDENCE", "{");
      if (reason === "ambiguous proposal") fs.writeFileSync(artifact("agent_output.json"), JSON.stringify({ items: [message, message] }));
      if (reason === "cross-repo") item = { ...message, repo: "outside/project" };
      if (reason === "file protection") settings = { ...config, protected_files: ["old"], protected_files_policy: "request-review" };
      if (reason === "file limit") settings = { ...config, max_patch_files: 1 };
      if (reason === "tag") vi.stubEnv("GITHUB_REF", "refs/tags/v1");
      if (reason === "staged") {
        vi.stubEnv("GH_AW_SAFE_OUTPUTS_STAGED", "true");
        await expect(invoke(settings, item)).resolves.toMatchObject({ staged: true });
      } else await expect(invoke(settings, item)).rejects.toThrow();
      for (const method of ["createBlob", "createTree", "createCommit", "createRef"]) expect(api.rest.git[method]).not.toHaveBeenCalled();
      expect(api.rest.pulls.create).not.toHaveBeenCalled();
    }
  );

  it.each(["blob", "tree", "signed tree", "signed parent", "unsigned", "base drift", "ref collision", "replaced head"])("refuses %s without repairing, substituting or opening a PR", async reason => {
    const gitApi = api.rest.git;
    const other = "0".repeat(40);
    if (reason === "blob") gitApi.createBlob.mockResolvedValue({ data: { sha: other } });
    if (reason === "tree") gitApi.createTree.mockResolvedValue({ data: { sha: other } });
    const commit = gitApi.createCommit.getMockImplementation();
    gitApi.createCommit.mockImplementation(async payload => {
      const result = await commit(payload);
      if (reason === "signed tree") result.data.tree.sha = other;
      if (reason === "signed parent") result.data.parents.push({ sha: other });
      if (reason === "unsigned") result.data.verification.verified = false;
      if (reason === "base drift") api.refs.set(`refs/heads/${baseBranch}`, other);
      return result;
    });
    const create = gitApi.createRef.getMockImplementation();
    gitApi.createRef.mockImplementation(async payload => {
      if (reason === "ref collision") api.refs.set(payload.ref, other);
      const response = await create(payload);
      if (reason === "replaced head") api.refs.set(payload.ref, other);
      return response;
    });
    await expect(invoke()).rejects.toThrow();
    if (!["replaced head", "ref collision"].includes(reason)) expect(gitApi.createRef).not.toHaveBeenCalled();
    expect(api.rest.pulls.create).not.toHaveBeenCalled();
  });

  it("refuses malformed opt-in or missing compiler policy rather than entering the legacy path", async () => {
    await expect(main({ tested_candidate: null })).rejects.toThrow("Invalid tested_candidate");
    await expect(main({})).rejects.toThrow("without a tested_candidate configuration");
    await expect(main({ ...config, signed_commits: false })).rejects.toThrow("requires signed_commits");
    await expect(main({ ...config, recreate_ref: true })).rejects.toThrow("cannot enable recreate_ref");
  });
});
