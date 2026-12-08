import { afterEach, expect, it, vi } from "vitest";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { execFileSync } from "node:child_process";
import { capture, validate } from "./checkout_state.cjs";
import { readBundleDiff } from "./threat_bundle_diff.cjs";

afterEach(() => vi.unstubAllEnvs());

it.each([".", "side"])("replays a nondefault checkout after its branch moves (%s)", relative => {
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
    fs.appendFileSync(path.join(source, "doc"), "agent addition\n");
    git(source, "commit", "-qam", "agent change");
    const bundle = path.join(temp, "aw-change.bundle");
    git(source, "bundle", "create", bundle, `${base}..HEAD`);
    git(source, "checkout", "-q", "development");
    fs.appendFileSync(path.join(source, "doc"), "upstream change\n");
    git(source, "commit", "-qam", "branch moved");
    expect(git(source, "rev-parse", "HEAD")).not.toBe(base);
    git(temp, "clone", "-q", "--depth=1", "--branch=main", `file://${source}`, target);
    vi.stubEnv("GH_AW_DETECTION_CHECKOUT_PATHS", JSON.stringify([relative]));
    expect(() => readBundleDiff(bundle, detection)).toThrow(/missing prerequisite/);
    // actions/checkout receives this captured SHA and the original fetch depth.
    git(target, "fetch", "-q", "--depth=1", "origin", base);
    git(target, "checkout", "-q", "--detach", base);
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
