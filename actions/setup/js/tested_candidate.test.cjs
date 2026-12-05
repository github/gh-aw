import { afterEach, beforeEach, describe, expect, it } from "vitest";
import { execFileSync } from "node:child_process";
import crypto from "node:crypto";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";

const { prepareTestedCandidate } = require("./tested_candidate.cjs");
const { getPatchPathForBranchInRepo } = require("./git_patch_utils.cjs");
const { getBundlePathForBranchInRepo } = require("./generate_git_bundle.cjs");
const hash = bytes => crypto.createHash("sha256").update(bytes).digest("hex");
const git = (cwd, args, input) =>
  execFileSync("git", ["-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "-c", "core.hooksPath=/dev/null", ...args], {
    cwd,
    env: { PATH: process.env.PATH, GIT_CONFIG_GLOBAL: "/dev/null", GIT_CONFIG_NOSYSTEM: "1", LC_ALL: "C" },
    input,
    encoding: "utf8",
    stdio: ["pipe", "pipe", "pipe"],
  });

describe("tested candidate preparation using local Git objects", () => {
  let root, source, cwd, artifactDir, patch, bundle, branch, base, repository, options;
  beforeEach(() => {
    root = fs.mkdtempSync(path.join(os.tmpdir(), "candidate-test-"));
    source = path.join(root, "producer");
    cwd = path.join(root, "checkout");
    artifactDir = path.join(root, "agent");
    fs.mkdirSync(source);
    fs.mkdirSync(artifactDir);
    branch = "Proposal/Feature";
    repository = "Owner/Repo";
    patch = path.join(artifactDir, path.basename(getPatchPathForBranchInRepo(branch, repository)));
    bundle = path.join(artifactDir, path.basename(getBundlePathForBranchInRepo(branch, repository)));
    git(source, ["init", "--template=", "-b", "main"]);
    fs.writeFileSync(path.join(source, "base.txt"), "base\n");
    git(source, ["add", "base.txt"]);
    git(source, ["commit", "-m", "Base"]);
    base = git(source, ["rev-parse", "HEAD"]).trim();
    git(root, ["clone", "--no-local", "-q", source, cwd]);
    git(source, ["switch", "-c", branch]);
    options = { cwd, artifactDir, repository, base, branch, policy: { image: "image-id", commands: ["test"] }, runId: 12, runAttempt: "2" };
  });
  afterEach(() => fs.rmSync(root, { recursive: true, force: true }));

  // Use precisely generateGitBundle's two supported ranges and
  // generateGitPatch's format-patch + embedded base header. No network.
  function packageCommit(ref = `refs/heads/${branch}`) {
    const tip = git(source, ["rev-parse", ref]).trim();
    const tree = git(source, ["rev-parse", `${tip}^{tree}`]).trim();
    git(source, ["bundle", "create", bundle, `${base}..${ref}`]);
    const mail = git(source, ["format-patch", "--binary", "--stdout", "-1", tip]);
    fs.writeFileSync(patch, mail.replace("\n", `\nX-GH-AW-Base-Commit: ${base}\n`));
    return { tip, tree };
  }

  function commit(files = { "change.txt": "change\n" }) {
    for (const [name, data] of Object.entries(files)) {
      fs.mkdirSync(path.dirname(path.join(source, name)), { recursive: true });
      fs.writeFileSync(path.join(source, name), data);
    }
    git(source, ["add", "-A"]);
    git(source, ["commit", "-m", "Proposed change"]);
  }

  it.each([false, true])("accepts actual producer artifacts (filtered=%s)", filtered => {
    commit({ "ordinary.txt": "included\n", "excluded.txt": "sensitive\n" });
    // Isolate the producer's fixed transport output location. All actual Git
    // commands, patch/bundle generation and filename generation are unchanged.
    execFileSync(
      process.execPath,
      [
        "-e",
        `
        const path = require("node:path");
        const [artifactDir, branch, serialized] = process.argv.slice(1);
        const scope = require("./work_queue_claim_scope.cjs");
        const originalPath = scope.scopedArtifactFilename;
        scope.scopedArtifactFilename = name => path.join(artifactDir, path.basename(originalPath(name)));
        const { generateGitPatch } = require("./generate_git_patch.cjs");
        const { generateGitBundle } = require("./generate_git_bundle.cjs");
        (async () => {
          const options = JSON.parse(serialized);
          for (const generate of [generateGitPatch, generateGitBundle]) {
            const result = await generate(branch, "main", options);
            if (!result.success) throw Error(result.error);
          }
        })().catch(e => { console.error(e); process.exitCode = 1; });
        `,
        artifactDir,
        branch,
        JSON.stringify({ cwd: source, repoSlug: repository, excludedFiles: filtered ? ["excluded.txt"] : [] }),
      ],
      { cwd: __dirname, env: { PATH: process.env.PATH, TMPDIR: root, GITHUB_SHA: base, GIT_CONFIG_NOSYSTEM: "1", GIT_CONFIG_GLOBAL: "/dev/null" } }
    );
    const filesDir = path.join(root, "files");
    const { evidence } = prepareTestedCandidate({ ...options, filesDir });
    expect(fs.readFileSync(path.join(filesDir, "ordinary.txt"), "utf8")).toBe("included\n");
    expect(fs.existsSync(path.join(filesDir, "excluded.txt"))).toBe(!filtered);
    expect(fs.readFileSync(patch, "utf8")).toMatch(`From ${evidence.candidate_commit} `);
    expect(git(source, ["bundle", "list-heads", bundle]).trim()).toBe(`${evidence.candidate_commit} ${filtered ? "HEAD" : `refs/heads/${branch}`}`);
  });

  it.each(["HEAD", "branch"])("binds the %s producer ref and exports exact bytes/modes without changing the checkout", shape => {
    const blob = Buffer.from([0, 255, 13, 10, 77]);
    commit({ "sub/run": blob, "drop.txt": "$Format:%H$\n", ".gitattributes": "drop.txt export-ignore export-subst filter=refused\nsub/run -text\n" });
    git(source, ["update-index", "--chmod=+x", "sub/run"]);
    git(source, ["commit", "--amend", "--no-edit"]);
    git(cwd, ["config", "filter.refused.smudge", "false"]);
    git(cwd, ["config", "filter.refused.required", "true"]);
    const { tip, tree } = packageCommit(shape === "HEAD" ? "HEAD" : `refs/heads/${branch}`);
    const filesDir = path.join(root, "files");
    fs.mkdirSync(filesDir);
    fs.mkdirSync(path.join(artifactDir, "logs"));
    fs.writeFileSync(path.join(artifactDir, "logs", "output.json"), "{}");
    const initialRefs = git(cwd, ["show-ref"]);
    const initialIndex = fs.readFileSync(path.join(cwd, ".git", "index"));
    const { evidence } = prepareTestedCandidate({ ...options, filesDir });
    expect(evidence).toEqual({
      repository,
      base_commit: base,
      branch,
      candidate_commit: tip,
      candidate_tree: tree,
      patch_sha256: hash(fs.readFileSync(patch)),
      bundle_sha256: hash(fs.readFileSync(bundle)),
      run_id: "12",
      run_attempt: "2",
      policy_sha256: hash('{"commands":["test"],"image":"image-id"}'),
    });
    expect(prepareTestedCandidate({ ...options, policy: { commands: ["test"], image: "image-id" }, config: {} }).evidence).toEqual(evidence);
    expect(fs.readFileSync(path.join(filesDir, "sub/run"))).toEqual(blob);
    expect(fs.statSync(path.join(filesDir, "sub/run")).mode & 0o777).toBe(0o755);
    expect(fs.statSync(path.join(filesDir, "base.txt")).mode & 0o777).toBe(0o644);
    expect(fs.readFileSync(path.join(filesDir, "drop.txt"), "utf8")).toBe("$Format:%H$\n");
    expect(fs.readdirSync(filesDir).sort()).toEqual([".gitattributes", "base.txt", "drop.txt", "sub"]);
    expect(git(cwd, ["rev-parse", `${tip}^{tree}`]).trim()).toBe(tree);
    expect(fs.readdirSync(cwd).sort()).toEqual([".git", "base.txt"]);
    expect(fs.readFileSync(path.join(cwd, ".git", "index"))).toEqual(initialIndex);
    expect(git(cwd, ["show-ref"])).toBe(initialRefs);
  });

  it("rejects alternate, partial, legacy, nested, linked and recovery transports", () => {
    commit();
    packageCommit();
    for (const name of ["aw-legacy.patch", "other.bundle", "nested/other.patch"]) {
      const alternate = path.join(artifactDir, name);
      fs.mkdirSync(path.dirname(alternate), { recursive: true });
      fs.copyFileSync(patch, alternate);
      expect(() => prepareTestedCandidate(options)).toThrow(/ambiguous/);
      fs.unlinkSync(alternate);
    }
    fs.renameSync(bundle, path.join(root, "original"));
    expect(() => prepareTestedCandidate(options)).toThrow(/pair/);
    fs.symlinkSync(path.join(root, "original"), bundle);
    expect(() => prepareTestedCandidate(options)).toThrow(/transport/);
    fs.unlinkSync(bundle);
    fs.writeFileSync(bundle, "GH-AW-OBJECT-PACK 1\nheader\n\nPACK");
    expect(() => prepareTestedCandidate(options)).toThrow(/bundle format/);
  });

  it("rejects multiple advertised refs and a different branch", () => {
    commit();
    packageCommit();
    git(source, ["branch", "other", "HEAD"]);
    git(source, ["bundle", "create", bundle, "other", branch, `^${base}`]);
    expect(() => prepareTestedCandidate(options)).toThrow(/one advertised/);
    packageCommit("other");
    expect(() => prepareTestedCandidate(options)).toThrow(/one advertised/);
  });

  it("requires the advertised commit in the supplied pack even when it is available locally", () => {
    commit();
    const { tip } = packageCommit();
    prepareTestedCandidate(options);
    const originalMail = fs.readFileSync(patch);
    git(source, ["switch", "-C", branch, base]);
    commit({ "other.txt": "other\n" });
    const { tip: otherTip } = packageCommit();
    const bytes = fs.readFileSync(bundle);
    bytes.write(tip, bytes.indexOf(`${otherTip} refs/heads/`), "ascii");
    fs.writeFileSync(bundle, bytes);
    fs.writeFileSync(patch, originalMail);
    expect(() => prepareTestedCandidate(options)).toThrow(/missing from bundle/);
  });

  it("rejects oversized transports before import", () => {
    commit();
    packageCommit();
    fs.truncateSync(bundle, 64 * 1024 * 1024 + 1);
    expect(() => prepareTestedCandidate(options)).toThrow(/input limits/);
  });

  it("rejects a non-base parent, a merge and an empty delta", () => {
    commit();
    const first = git(source, ["rev-parse", "HEAD"]).trim();
    commit({ "second.txt": "second\n" });
    packageCommit();
    expect(() => prepareTestedCandidate(options)).toThrow(/directly on the trusted base/);
    const tree = git(source, ["rev-parse", "HEAD^{tree}"]).trim();
    const merge = git(source, ["commit-tree", tree, "-p", base, "-p", first, "-m", "Merge"]).trim();
    git(source, ["update-ref", `refs/heads/${branch}`, merge]);
    // format-patch skips merges; preserve the single-commit envelope so the
    // parent-count check, not an empty input check, makes the decision here.
    git(source, ["bundle", "create", bundle, `${base}..refs/heads/${branch}`]);
    const mail = fs.readFileSync(patch, "utf8").replace(/^From [0-9a-f]{40} /, `From ${merge} `);
    fs.writeFileSync(patch, mail);
    expect(() => prepareTestedCandidate(options)).toThrow(/directly on the trusted base/);
    const empty = git(source, ["commit-tree", `${base}^{tree}`, "-p", base, "-m", "Empty"]).trim();
    git(source, ["update-ref", `refs/heads/${branch}`, empty]);
    git(source, ["bundle", "create", bundle, `${base}..refs/heads/${branch}`]);
    fs.writeFileSync(patch, mail.replace(merge, empty));
    expect(() => prepareTestedCandidate(options)).toThrow(/Empty candidate/);
  });

  it("rejects mismatched base or content even when the patch advertises identical paths and candidate commit", () => {
    commit();
    packageCommit();
    const bytes = fs.readFileSync(patch, "utf8");
    fs.writeFileSync(patch, bytes.replace(base, "8".repeat(40)));
    expect(() => prepareTestedCandidate(options)).toThrow(/patch identity/);
    fs.writeFileSync(patch, bytes.replace("+change\n", "+different\n"));
    expect(() => prepareTestedCandidate(options)).toThrow(/does not produce/);
    expect(() => prepareTestedCandidate({ ...options, base: "9".repeat(40) })).toThrow(/trusted base/);
  });

  it("enforces limits, exclusions, allowlist and manifest protection on actual changed paths, including deletions", () => {
    git(source, ["rm", "base.txt"]);
    commit({ ".github/workflows/test.lock.yml": "change\n".repeat(256) });
    packageCommit();
    for (const [config, expected] of [
      [{ max_patch_files: 1 }, /max-patch-files/],
      [{ max_patch_size: 1 }, /max-patch-size/],
      [{ excluded_files: ["base.txt"] }, /excluded/],
      [{ exclude_lock_yml: true }, /excluded/],
      [{ allowed_files: [".github/**"] }, /protection/],
      [{ protected_files: ["base.txt"], protected_files_policy: "fallback-to-issue" }, /protection/],
      [{ protect_top_level_dot_folders: true, protected_files_policy: "request-review" }, /protection/],
    ]) {
      expect(() => prepareTestedCandidate({ ...options, config })).toThrow(expected);
    }
  });

  it("rejects symlinks, unsafe paths and occupied export destinations", () => {
    fs.symlinkSync("base.txt", path.join(source, "link"));
    commit();
    packageCommit();
    expect(() => prepareTestedCandidate(options)).toThrow(/Unsupported mode/);
    fs.unlinkSync(path.join(source, "link"));
    fs.writeFileSync(path.join(source, "line\nbreak"), "data");
    git(source, ["add", "-A"]);
    git(source, ["commit", "--amend", "--no-edit"]);
    packageCommit();
    expect(() => prepareTestedCandidate(options)).toThrow(/Unsafe path/);
    git(source, ["rm", "line\nbreak"]);
    git(source, ["commit", "--amend", "--no-edit"]);
    packageCommit();
    expect(() => prepareTestedCandidate({ ...options, filesDir: artifactDir })).toThrow(/empty real directory/);
    expect(() => prepareTestedCandidate({ ...options, filesDir: path.join(cwd, "files") })).toThrow(/outside the checkout/);
  });
});
