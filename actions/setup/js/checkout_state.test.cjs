import { afterEach, expect, it, vi } from "vitest";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import childProcess, { execFileSync } from "node:child_process";
import { capture, validate, restoreRefs } from "./checkout_state.cjs";
import { readBundleDiff } from "./threat_bundle_diff.cjs";

afterEach(() => {
  vi.unstubAllEnvs();
  vi.restoreAllMocks();
});

it.each([
  [".", undefined],
  ["./", undefined],
  ["side", undefined],
  [".", "ORG/repo"],
])("replays captured objects after branches move (%s, event repo %s)", (relative, eventRepository) => {
  const temp = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), "detection-checkout-")));
  const agent = path.join(temp, "agent");
  const detection = path.join(temp, "detection");
  const source = path.resolve(agent, relative);
  const target = path.resolve(detection, relative);
  fs.mkdirSync(source, { recursive: true });
  fs.mkdirSync(detection);
  const git = (cwd, ...args) =>
    execFileSync("git", ["-C", cwd, "-c", "user.name=fixture", "-c", "user.email=fixture@example.com", ...args], {
      encoding: "utf8",
      env: { PATH: process.env.PATH, HOME: temp, GIT_CONFIG_NOSYSTEM: "1", GIT_CONFIG_GLOBAL: "/dev/null", GIT_TERMINAL_PROMPT: "0" },
    }).trim();
  try {
    git(source, "init", "-q", "--initial-branch=main", "--template=");
    fs.writeFileSync(path.join(source, "doc"), "main\n");
    git(source, "add", ".");
    git(source, "commit", "-qm", "main");
    git(source, "checkout", "-qb", "development");
    fs.appendFileSync(path.join(source, "doc"), "development\n");
    git(source, "commit", "-qam", "development base");
    git(source, "checkout", "-q", "main");
    fs.writeFileSync(path.join(source, "base-file"), "base branch addition\n");
    git(source, "add", ".");
    git(source, "commit", "-qm", "fetched base");
    const fetchedBase = git(source, "rev-parse", "HEAD");
    git(source, "update-ref", "refs/remotes/origin/main", fetchedBase);
    git(source, "checkout", "-q", "development");
    for (const [key, value] of Object.entries({
      GITHUB_WORKSPACE: agent,
      RUNNER_TEMP: temp,
      GH_AW_CHECKOUT_STATE_COUNT: "1",
      GH_AW_CHECKOUT_STATE_0_KEY: "root",
      GH_AW_CHECKOUT_STATE_0_PATH: relative,
      GH_AW_CHECKOUT_STATE_0_REPOSITORY: "org/repo",
      GH_AW_CHECKOUT_STATE_0_DYNAMIC: "",
    }))
      vi.stubEnv(key, value);
    const state = capture();
    const base = state.root[0].sha;
    git(source, "checkout", "-qb", "agent-change");
    git(source, "merge", "-q", "--no-edit", "main");
    fs.appendFileSync(path.join(source, "doc"), "agent addition\n");
    git(source, "commit", "-qam", "agent change");
    const bundle = path.join(temp, "aw-change.bundle");
    git(source, "bundle", "create", bundle, `${base}..HEAD`, `^${fetchedBase}`);
    git(source, "checkout", "-q", "development");
    fs.appendFileSync(path.join(source, "doc"), "upstream change\n");
    git(source, "commit", "-qam", "branch moved");
    expect(git(source, "rev-parse", "HEAD")).not.toBe(base);
    git(source, "checkout", "-q", "main");
    fs.appendFileSync(path.join(source, "base-file"), "base branch moved\n");
    git(source, "commit", "-qam", "base branch moved");
    git(temp, "clone", "-q", "--depth=1", "--branch=main", `file://${source}`, target);
    vi.stubEnv("GH_AW_DETECTION_CHECKOUT_PATHS", JSON.stringify([relative]));
    expect(() => readBundleDiff(bundle, detection)).toThrow(/missing prerequisite/);
    const eventHead = git(target, "rev-parse", "HEAD");
    if (!eventRepository) {
      // Explicit checkouts receive the captured SHA and original fetch depth.
      git(target, "fetch", "-q", "--depth=1", "origin", base);
      git(target, "checkout", "-q", "--detach", base);
      expect(() => readBundleDiff(bundle, detection)).toThrow(/missing prerequisite/);
    }
    vi.stubEnv("GITHUB_WORKSPACE", detection);
    const realExec = childProcess.execFileSync;
    const fetches = [];
    const spy = vi.spyOn(childProcess, "execFileSync").mockImplementation((command, args, options) => {
      if (command === "git" && args.includes("fetch")) {
        fetches.push(args);
        expect(options.env.GIT_CONFIG_VALUE_1).toContain(Buffer.from("x-access-token:checkout-secret").toString("base64"));
        // Exercise the real shallow fetch with a local transport, never the network.
        expect(args).toContain(`https://github.com/${eventRepository ?? "org/repo"}.git`);
        args = args.map(arg => (arg === `https://github.com/${eventRepository ?? "org/repo"}.git` ? `file://${source}` : arg));
      }
      return realExec(command, args, options);
    });
    if (eventRepository) {
      expect(() => restoreRefs({ ...state.root[0], repository: "other/repo" }, "checkout-secret", 1, eventRepository)).toThrow(/does not match/);
      expect(() => restoreRefs({ ...state.root[0], path: "side" }, "checkout-secret", 1, eventRepository)).toThrow(/does not match/);
      expect(fetches).toHaveLength(0);
    }
    restoreRefs(state.root[0], "checkout-secret", 1, eventRepository);
    spy.mockRestore();
    expect(fetches.map(args => args.at(-1))).toEqual(eventRepository ? [base, fetchedBase] : [fetchedBase]);
    expect(fs.readFileSync(path.join(target, ".git/config"), "utf8")).not.toContain("checkout-secret");
    expect(git(target, "rev-parse", "HEAD")).toBe(eventRepository ? eventHead : base);
    expect(git(target, "rev-parse", "refs/remotes/origin/main")).toBe(eventRepository ? eventHead : fetchedBase);
    // More than 100 object stores is valid when the configured checkout cap allows it.
    vi.stubEnv("GH_AW_DETECTION_CHECKOUT_PATHS", JSON.stringify(Array(101).fill(relative)));
    // Inspection must use only the object store, never repository configuration.
    fs.writeFileSync(path.join(target, ".git/config"), "[broken\n");
    const diff = readBundleDiff(bundle, detection);
    expect(diff).toContain("+agent addition");
    expect(diff).not.toContain("upstream change");
    expect(state.root[0].sha).toBe(base);
    vi.stubEnv("GH_AW_DETECTION_CHECKOUT_PATHS", JSON.stringify(["../agent"]));
    expect(() => readBundleDiff(bundle, detection)).toThrow(/checkout path/);
  } finally {
    fs.rmSync(temp, { recursive: true, force: true });
  }
});

it.each([undefined, "", "null", "[]", JSON.stringify({ root: [{ repository: "org/repo", path: ".", sha: "main" }] }), JSON.stringify({ root: [{ repository: "org/repo", path: "../outside", sha: "a".repeat(40) }] })])(
  "rejects unusable checkout state (%s)",
  value => {
    expect(() => validate(value)).toThrow();
  }
);

it("captures more than 100 descriptors and retains only the final root occupant", () => {
  const temp = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), "checkout-occupant-")));
  try {
    fs.mkdirSync(path.join(temp, ".git"));
    vi.stubEnv("GITHUB_WORKSPACE", temp);
    vi.stubEnv("RUNNER_TEMP", temp);
    vi.stubEnv("GH_AW_CHECKOUT_STATE_COUNT", "101");
    for (let index = 0; index < 101; index++) {
      const prefix = `GH_AW_CHECKOUT_STATE_${index}_`;
      vi.stubEnv(`${prefix}KEY`, index === 0 ? "root" : `checkout_${index}`);
      vi.stubEnv(`${prefix}PATH`, index === 0 ? "." : "./");
      vi.stubEnv(`${prefix}REPOSITORY`, index === 0 ? "org/host" : "org/side");
      vi.stubEnv(`${prefix}DYNAMIC`, "");
    }
    vi.spyOn(childProcess, "execFileSync").mockImplementation((_command, args) => {
      if (args.includes("config")) return "https://github.com/org/side.git\n";
      if (args.includes("rev-parse")) return "a".repeat(40) + "\n";
      if (args.includes("for-each-ref")) return "";
      throw new Error("Unexpected Git command");
    });
    const state = capture();
    expect(state.root).toEqual([]);
    expect(Object.values(state).flat()).toEqual([{ repository: "org/side", path: ".", sha: "a".repeat(40), refs: [] }]);
    expect(state.checkout_100).toHaveLength(1);
    const entries = Array.from({ length: 101 }, (_, index) => ({ repository: `org/repo-${index}`, path: `targets/repo-${index}`, sha: "a".repeat(40) }));
    expect(validate(JSON.stringify({ root: entries })).root).toHaveLength(101);
  } finally {
    fs.rmSync(temp, { recursive: true, force: true });
  }
});

it.each(["skipped", "failure", "cancelled", ""])("ignores an authored checkout with outcome %s when resolving destination ownership", outcome => {
  const temp = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), "checkout-outcome-")));
  try {
    fs.mkdirSync(path.join(temp, ".git"));
    vi.stubEnv("GITHUB_WORKSPACE", temp);
    vi.stubEnv("RUNNER_TEMP", temp);
    vi.stubEnv("GH_AW_CHECKOUT_STATE_COUNT", "2");
    for (let index = 0; index < 2; index++) {
      const prefix = `GH_AW_CHECKOUT_STATE_${index}_`;
      vi.stubEnv(`${prefix}KEY`, `checkout_${index}`);
      vi.stubEnv(`${prefix}PATH`, ".");
      vi.stubEnv(`${prefix}REPOSITORY`, "org/repo");
      vi.stubEnv(`${prefix}DYNAMIC`, "");
      vi.stubEnv(`${prefix}OUTCOME`, index === 0 ? "success" : outcome);
    }
    const git = vi.spyOn(childProcess, "execFileSync").mockImplementation((_command, args) => {
      if (args.includes("config")) return "https://github.com/org/repo.git\n";
      if (args.includes("rev-parse")) return "a".repeat(40) + "\n";
      if (args.includes("for-each-ref")) return "";
      throw new Error("Unexpected Git command");
    });
    const state = capture();
    expect(state.checkout_0).toHaveLength(1);
    expect(state.checkout_1).toEqual([]);
    expect(git).toHaveBeenCalledTimes(3);
  } finally {
    fs.rmSync(temp, { recursive: true, force: true });
  }
});

it("uses the final successful checkout's depth when a shared destination overflows", () => {
  const temp = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), "checkout-final-depth-")));
  try {
    fs.mkdirSync(path.join(temp, ".git"));
    vi.stubEnv("GITHUB_WORKSPACE", temp);
    vi.stubEnv("RUNNER_TEMP", temp);
    vi.stubEnv("GH_AW_CHECKOUT_STATE_COUNT", "3");
    for (let index = 0; index < 3; index++) {
      const prefix = `GH_AW_CHECKOUT_STATE_${index}_`;
      vi.stubEnv(`${prefix}KEY`, index === 0 ? "root" : `checkout_${index}`);
      vi.stubEnv(`${prefix}PATH`, index === 1 ? "./" : ".");
      vi.stubEnv(`${prefix}REPOSITORY`, "org/repo");
      vi.stubEnv(`${prefix}DYNAMIC`, "");
      vi.stubEnv(`${prefix}OUTCOME`, index === 2 ? "skipped" : "success");
      vi.stubEnv(`${prefix}FETCH_DEPTH`, index === 1 ? "0" : "");
    }
    const sha = "a".repeat(40);
    vi.spyOn(childProcess, "execFileSync").mockImplementation((_command, args) => {
      if (args.includes("config")) return "https://github.com/org/repo.git";
      if (args.includes("HEAD^{commit}")) return sha;
      if (args.includes("--is-shallow-repository")) return "false";
      if (args.includes("for-each-ref") && args.includes("refs/remotes/")) throw Object.assign(new Error("spawnSync git ENOBUFS"), { code: "ENOBUFS" });
      if (args.includes("for-each-ref") || args.includes("symbolic-ref")) return "";
      throw new Error("Ref does not exist");
    });
    expect(capture()).toEqual({
      root: [],
      checkout_1: [{ repository: "org/repo", path: ".", sha, refs: [] }],
      checkout_2: [],
    });
  } finally {
    fs.rmSync(temp, { recursive: true, force: true });
  }
});

it.each([
  ["keeps context refs when they fit", 1, true, false],
  ["drops only optional context refs", 1377, false, false],
  ["rejects oversized required PR refs", 1378, false, true],
])("%s on full-history JSON overflow", (_label, pullCount, keepContext, reject) => {
  const temp = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), "checkout-many-refs-")));
  try {
    fs.mkdirSync(path.join(temp, ".git"));
    vi.stubEnv("GITHUB_WORKSPACE", temp);
    vi.stubEnv("RUNNER_TEMP", temp);
    vi.stubEnv("GITHUB_BASE_REF", "release");
    vi.stubEnv("GITHUB_HEAD_REF", "");
    vi.stubEnv("GITHUB_REF_NAME", "main");
    vi.stubEnv("GH_AW_CHECKOUT_STATE_COUNT", "1");
    vi.stubEnv("GH_AW_CHECKOUT_STATE_0_KEY", "root");
    vi.stubEnv("GH_AW_CHECKOUT_STATE_0_PATH", ".");
    vi.stubEnv("GH_AW_CHECKOUT_STATE_0_REPOSITORY", "org/large-repo");
    vi.stubEnv("GH_AW_CHECKOUT_STATE_0_DYNAMIC", "");
    vi.stubEnv("GH_AW_CHECKOUT_STATE_0_FETCH_DEPTH", "0");

    const headSha = "a".repeat(40);
    const mainSha = "b".repeat(40);
    const releaseSha = "c".repeat(40);
    const prSha = "d".repeat(40);
    const context = [
      { name: "refs/remotes/origin/HEAD", sha: mainSha },
      { name: "refs/remotes/origin/main", sha: mainSha },
      { name: "refs/remotes/origin/release", sha: releaseSha },
    ];
    const required = [{ name: "refs/remotes/origin/pr-head", sha: prSha }, ...Array.from({ length: pullCount }, (_, i) => ({ name: `refs/remotes/origin/pull/${String(i).padStart(4, "0")}/head`, sha: prSha }))];
    const ordinary = keepContext ? Array.from({ length: 1350 }, (_, i) => ({ name: `refs/remotes/origin/self-care/branch-${String(i).padStart(4, "0")}`, sha: headSha })) : [];
    const refs = [...context, ...required, ...ordinary];
    const snapshot = refs => ({ root: [{ repository: "org/large-repo", path: ".", sha: headSha, refs }] });
    const refOutput = refs.map(({ name, sha }) => `${name} ${sha}\n`).join("");
    expect(Buffer.byteLength(refOutput)).toBeLessThan(128 * 1024);
    expect(Buffer.byteLength(JSON.stringify(snapshot(refs)))).toBeGreaterThan(128 * 1024);

    vi.spyOn(childProcess, "execFileSync").mockImplementation((_command, args) => {
      if (args.includes("config")) return "https://github.com/org/large-repo.git\n";
      if (args.includes("--is-shallow-repository")) return "false\n";
      if (args.includes("symbolic-ref")) return "refs/remotes/origin/main\n";
      if (args.includes("rev-parse")) return `${headSha}\n`;
      if (args.includes("for-each-ref")) return refOutput;
      throw new Error(`Unexpected Git command: ${args.join(" ")}`);
    });

    if (reject) {
      expect(() => capture()).toThrow(/Pre-agent checkout state exceeds 128 KiB; reduce checkout\.fetch/);
    } else {
      expect(capture()).toEqual(snapshot(keepContext ? [...context, ...required] : required));
    }
  } finally {
    fs.rmSync(temp, { recursive: true, force: true });
  }
});

it.each([
  ["shallow checkout marked for full-history replay hitting JSON cap", "true", "0", false],
  ["unmarked checkout that was unshallowed locally hitting JSON cap", "false", "", false],
  ["shallow checkout marked for full-history replay hitting ENOBUFS", "true", "0", true],
  ["unmarked checkout that was unshallowed locally hitting ENOBUFS", "false", "", true],
])("rejects oversized refs with 128 KiB guidance (%s)", (_label, isShallow, configuredDepth, triggerEnobufs) => {
  const temp = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), "checkout-reject-refs-")));
  try {
    fs.mkdirSync(path.join(temp, ".git"));
    vi.stubEnv("GITHUB_WORKSPACE", temp);
    vi.stubEnv("RUNNER_TEMP", temp);
    vi.stubEnv("GH_AW_CHECKOUT_STATE_COUNT", "1");
    vi.stubEnv("GH_AW_CHECKOUT_STATE_0_KEY", "root");
    vi.stubEnv("GH_AW_CHECKOUT_STATE_0_PATH", ".");
    vi.stubEnv("GH_AW_CHECKOUT_STATE_0_REPOSITORY", "org/large-repo");
    vi.stubEnv("GH_AW_CHECKOUT_STATE_0_DYNAMIC", "");
    vi.stubEnv("GH_AW_CHECKOUT_STATE_0_FETCH_DEPTH", configuredDepth);

    const sha = "a".repeat(40);
    const refOutput = Array.from({ length: 1500 }, (_, i) => `refs/remotes/origin/branch-${String(i).padStart(4, "0")} ${sha}`).join("\n") + "\n";

    vi.spyOn(childProcess, "execFileSync").mockImplementation((_command, args) => {
      if (args.includes("config")) return "https://github.com/org/large-repo.git\n";
      if (args.includes("--is-shallow-repository")) return `${isShallow}\n`;
      if (args.includes("rev-parse")) return `${sha}\n`;
      if (args.includes("for-each-ref")) {
        if (triggerEnobufs) {
          const err = new Error("spawnSync git ENOBUFS");
          err.code = "ENOBUFS";
          throw err;
        }
        return refOutput;
      }
      throw new Error(`Unexpected Git command: ${args.join(" ")}`);
    });

    expect(() => capture()).toThrow(/Pre-agent checkout state exceeds 128 KiB; reduce checkout\.fetch/);
  } finally {
    fs.rmSync(temp, { recursive: true, force: true });
  }
});

it.each(["refs/remotes/origin/pull/42/head", "refs/remotes/origin/pr-head"])("replays a fetched PR prerequisite after ENOBUFS (%s)", prRef => {
  const temp = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), "checkout-pr-replay-")));
  const agent = path.join(temp, "agent");
  const detection = path.join(temp, "detection");
  fs.mkdirSync(agent);
  fs.mkdirSync(detection);
  const runGit = (cwd, ...args) =>
    execFileSync("git", ["-C", cwd, "-c", "user.name=fixture", "-c", "user.email=fixture@example.com", ...args], {
      encoding: "utf8",
      env: { PATH: process.env.PATH, HOME: temp, GIT_CONFIG_NOSYSTEM: "1", GIT_CONFIG_GLOBAL: "/dev/null", GIT_TERMINAL_PROMPT: "0" },
    }).trim();
  try {
    runGit(agent, "init", "-q", "--initial-branch=main", "--template=");
    fs.writeFileSync(path.join(agent, "doc"), "main\n");
    runGit(agent, "add", ".");
    runGit(agent, "commit", "-qm", "main");
    const mainSha = runGit(agent, "rev-parse", "HEAD");
    runGit(agent, "update-ref", "refs/remotes/origin/main", mainSha);
    runGit(agent, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/main");

    // The fork PR commit is reachable only via the fetched PR ref, not a branch or tag.
    runGit(agent, "checkout", "-q", "--detach", mainSha);
    fs.writeFileSync(path.join(agent, "fork-pr.txt"), "fork pr base\n");
    runGit(agent, "add", ".");
    runGit(agent, "commit", "-qm", "fork pr commit");
    const prSha = runGit(agent, "rev-parse", "HEAD");
    runGit(agent, "update-ref", prRef, prSha);
    runGit(agent, "checkout", "-q", "main");

    // Simulate a large repo where full refs/remotes/ + refs/tags/ overflows 128 KiB with ENOBUFS.
    for (const [key, value] of Object.entries({
      GITHUB_WORKSPACE: agent,
      RUNNER_TEMP: temp,
      GITHUB_BASE_REF: "",
      GITHUB_HEAD_REF: "",
      GITHUB_REF_NAME: "main",
      GH_AW_CHECKOUT_STATE_COUNT: "1",
      GH_AW_CHECKOUT_STATE_0_KEY: "root",
      GH_AW_CHECKOUT_STATE_0_PATH: ".",
      GH_AW_CHECKOUT_STATE_0_REPOSITORY: "org/huge-repo",
      GH_AW_CHECKOUT_STATE_0_DYNAMIC: "",
      GH_AW_CHECKOUT_STATE_0_FETCH_DEPTH: "0",
    }))
      vi.stubEnv(key, value);

    const realExec = childProcess.execFileSync;
    const captureSpy = vi.spyOn(childProcess, "execFileSync").mockImplementation((command, args, options) => {
      if (command === "git" && args.includes("for-each-ref") && args.includes("refs/remotes/")) {
        const err = new Error("spawnSync git ENOBUFS");
        err.code = "ENOBUFS";
        throw err;
      }
      return realExec(command, args, options);
    });
    const state = capture();
    captureSpy.mockRestore();

    expect(state.root[0].refs).toEqual([
      { name: prRef, sha: prSha },
      { name: "refs/remotes/origin/HEAD", sha: mainSha },
      { name: "refs/remotes/origin/main", sha: mainSha },
    ]);

    // A full branch/tag clone does not fetch the PR ref.
    runGit(temp, "clone", "-q", `file://${agent}`, detection);
    runGit(detection, "checkout", "-q", "--detach", mainSha);

    // Agent bases a change on the fork PR commit.
    runGit(agent, "checkout", "-qb", "agent-pr-work", prSha);
    fs.appendFileSync(path.join(agent, "fork-pr.txt"), "agent follow-up\n");
    runGit(agent, "commit", "-qam", "agent follow-up");
    const bundle = path.join(temp, "pr-change.bundle");
    runGit(agent, "bundle", "create", bundle, `${prSha}..HEAD`);
    vi.stubEnv("GITHUB_WORKSPACE", detection);
    vi.stubEnv("GH_AW_DETECTION_CHECKOUT_PATHS", JSON.stringify(["."]));
    expect(() => readBundleDiff(bundle, detection)).toThrow(/missing prerequisite/);

    const restoreSpy = vi.spyOn(childProcess, "execFileSync").mockImplementation((command, args, options) => {
      if (command === "git" && args.includes("fetch")) {
        args = args.map(arg => (arg === "https://github.com/org/huge-repo.git" ? `file://${agent}` : arg));
      }
      return realExec(command, args, options);
    });
    restoreRefs(state.root[0], "checkout-secret", 0);
    restoreSpy.mockRestore();

    const diff = readBundleDiff(bundle, detection);
    expect(diff).toContain("+agent follow-up");
  } finally {
    fs.rmSync(temp, { recursive: true, force: true });
  }
});
