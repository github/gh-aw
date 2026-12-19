import { execFileSync, spawnSync } from "child_process";
import fs from "fs";
import os from "os";
import path from "path";

export function runtimeCheckoutFixture(vi, fallback, metadata = {}) {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), "runtime-checkout-handler-"));
  const checkout = path.join(root, "checkout");
  const remote = path.join(root, "remote.git");
  const globalConfig = path.join(root, "gitconfig");
  const origin = "https://github.com/test-owner/test-repo.git";
  const compiled = metadata.compiled && require("./testdata/runtime_checkout_compiled_env.json")[metadata.compiled];
  const outputs = metadata.outputs || {};
  function evaluate(value) {
    if (!value.startsWith("${{")) return value;
    const expression = value.slice(3, -2).trim();
    const output = term => {
      if (!Object.hasOwn(outputs, term)) throw new Error(`Unknown compiled checkout expression: ${term}`);
      return outputs[term];
    };
    if (expression.endsWith(" != ''")) return String(Boolean(output(expression.slice(0, -6))));
    return expression.split(" || ").map(output).find(Boolean) || "";
  }
  const checkoutToken = compiled ? evaluate(compiled.GH_AW_DYNAMIC_TOKEN) : "";
  const header = compiled ? `Authorization: basic ${Buffer.from(`x-access-token:${checkoutToken}`).toString("base64")}` : "Authorization: basic checkout-read-fixture";
  const originalCwd = process.cwd();
  fs.mkdirSync(checkout);
  fs.writeFileSync(globalConfig, "");
  const env = { ...process.env, GIT_CONFIG_GLOBAL: globalConfig, GIT_CONFIG_NOSYSTEM: "1" };
  const git = (...args) => execFileSync("git", args, { cwd: checkout, env, encoding: "utf8" }).trim();
  git("init", "-q");
  git("config", "user.name", "Test");
  git("config", "user.email", "test@example.com");
  git("commit", "--allow-empty", "-qm", "fixture");
  git("branch", "feature-branch");
  git("init", "--bare", "-q", remote);
  git("push", "-q", remote, "feature-branch");
  git("remote", "add", "origin", origin);
  git("config", "--local", "http.https://github.com/.extraheader", header);
  const manifestPath = path.join(root, "manifest.json");
  const entry = { repository: "test-owner/test-repo", path: ".", default_branch: "main", runtime_selected: true };
  if (metadata.skipped_mint || compiled) {
    const planDir = path.join(root, "gh-aw", "dynamic-checkouts");
    fs.mkdirSync(planDir, { recursive: true });
    const index = compiled ? compiled.GH_AW_DYNAMIC_CHECKOUT_INDEXES : "0";
    fs.writeFileSync(path.join(planDir, `${index}.json`), JSON.stringify([{ repository: entry.repository, path: entry.path }]));
    const values = {
      RUNNER_TEMP: root,
      GH_AW_CHECKOUT_MANIFEST_COUNT: "0",
      ...(compiled
        ? Object.fromEntries(
            Object.entries(compiled)
              .filter(([key]) => key !== "GH_AW_DYNAMIC_TOKEN")
              .map(([key, value]) => [key, evaluate(value)])
          )
        : { GH_AW_DYNAMIC_CHECKOUT_INDEXES: "0", GH_AW_DYNAMIC_PUSH_REPO_0: entry.repository, GH_AW_DYNAMIC_PUSH_MINTED_0: "false" }),
    };
    const previous = Object.fromEntries(Object.keys(values).map(key => [key, process.env[key]]));
    try {
      Object.assign(process.env, values);
      const builder = require("./build_checkout_manifest.cjs");
      const result = builder.buildCheckoutManifest(builder.readManifestEntriesFromEnv(), { runnerTemp: root });
      fs.copyFileSync(result.manifestPath, manifestPath);
    } finally {
      for (const [key, value] of Object.entries(previous)) {
        if (value === undefined) delete process.env[key];
        else process.env[key] = value;
      }
    }
  } else {
    fs.writeFileSync(manifestPath, JSON.stringify({ "test-owner/test-repo": { ...entry, ...metadata } }));
  }
  vi.stubEnv("GITHUB_WORKSPACE", checkout);
  vi.stubEnv("GITHUB_SERVER_URL", "https://github.com");
  vi.stubEnv("GH_AW_CHECKOUT_MANIFEST", manifestPath);
  vi.stubEnv("GIT_CONFIG_GLOBAL", globalConfig);
  vi.stubEnv("GIT_CONFIG_NOSYSTEM", "1");
  require("./checkout_manifest.cjs")._resetCache();
  process.chdir(checkout);

  const pushes = [];
  async function getExecOutput(cmd, args, options = {}) {
    if (cmd === "git" && args[0] === "remote" && args[1] === "get-url") {
      const result = spawnSync("git", args, { cwd: checkout, env, encoding: "utf8" });
      return { exitCode: result.status, stdout: result.stdout, stderr: result.stderr };
    }
    if (cmd === "git" && args[0] === "ls-remote") {
      const result = spawnSync(
        "git",
        args.map(arg => (arg === "origin" ? remote : arg)),
        { cwd: checkout, env, encoding: "utf8" }
      );
      return { exitCode: result.status, stdout: result.stdout, stderr: result.stderr };
    }
    if (cmd === "git" && args.includes("push") && args.includes("origin")) {
      const effective = spawnSync("git", ["config", "--get-urlmatch", "http.extraheader", origin], { cwd: checkout, env: options.env, encoding: "utf8" });
      const ref = args
        .at(-1)
        .split(":")[0]
        .replace(/^refs\/heads\//, "");
      git("branch", "-f", ref, "HEAD");
      const result = spawnSync(
        "git",
        args.map(arg => (arg === "origin" ? remote : arg)),
        { cwd: checkout, env: options.env, encoding: "utf8" }
      );
      pushes.push({ header: effective.stdout.trim(), status: result.status, stderr: result.stderr, ref });
      return { exitCode: result.status, stdout: result.stdout, stderr: result.stderr };
    }
    return fallback(cmd, args, options);
  }

  return {
    getExecOutput,
    verify(expect, token) {
      this.verifyHeader(expect, `Authorization: basic ${Buffer.from(`x-access-token:${token}`).toString("base64")}`);
    },
    verifyHeader(expect, expectedHeader) {
      expect(pushes).toHaveLength(1);
      expect(pushes[0].header).toBe(expectedHeader);
      expect(pushes[0].status, pushes[0].stderr).toBe(0);
      expect(git("--git-dir", remote, "rev-parse", `refs/heads/${pushes[0].ref}`)).toBe(git("rev-parse", "HEAD"));
      expect(git("config", "--local", "--get", "http.https://github.com/.extraheader")).toBe(header);
    },
    verifyNoPush(expect) {
      expect(pushes).toHaveLength(0);
      expect(git("config", "--local", "--get", "http.https://github.com/.extraheader")).toBe(header);
    },
    cleanup() {
      process.chdir(originalCwd);
      require("./checkout_manifest.cjs")._resetCache();
      fs.rmSync(root, { recursive: true, force: true });
    },
  };
}
