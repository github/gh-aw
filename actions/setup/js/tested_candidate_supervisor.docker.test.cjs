// Opt in with GH_AW_TEST_DOCKER=1 on Ubuntu with a local Docker daemon.
// This is a real end-to-end fixture: no Docker, Git or supervisor mocks.
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const { randomUUID } = require("node:crypto");
const { execFile, execFileSync } = require("node:child_process");
const { setTimeout: delay } = require("node:timers/promises");
const { testInDocker } = require("./tested_candidate_supervisor.cjs");
const { digest } = require("./work_queue_codec.cjs");

const image = "ghcr.io/github/gh-aw-mcpg@sha256:3f6567e6db31d820e43031fa17a745e5a056fd074604192a884ac12a443ff5c1";
const cli = require.resolve("./tested_candidate_supervisor.cjs");
const probe = `#!/bin/sh
set -eu
test "$PWD" = /candidate
test "$(id -u):$(id -g)" = 65534:65534
test "$(ls -A)" = "$(printf 'base.txt\\nprobe.sh')"
test "$(cat base.txt)" = "tracked base file"
test "$1" = 'two words; $(echo literal)'
test ! -e "$2"
test ! -e /var/run/docker.sock
test ! -e /run/containerd/containerd.sock
test ! -e /.git
test ! -e /.dockercfg
if env | grep -Eq '^(GITHUB_|GH_AW_|GH_TOKEN=|ACTIONS_|RUNNER_|SUPERVISOR_CANARY=|HTTP_PROXY=|HTTPS_PROXY=)'; then exit 10; fi
test "$(ls /sys/class/net)" = lo
grep -Eq '^CapEff:[[:space:]]+0+$' /proc/self/status
grep -Eq '^NoNewPrivs:[[:space:]]+1$' /proc/self/status
awk '$5=="/candidate" && $6 ~ /^ro,/ {found=1} END {exit !found}' /proc/self/mountinfo
awk '$5=="/" && $6 ~ /^ro,/ {found=1} END {exit !found}' /proc/self/mountinfo
if touch /candidate/extra 2>/dev/null; then exit 11; fi
test -z "$(ls -A /scratch)"
test "$HOME:$TMPDIR" = /scratch:/scratch
echo private > "$TMPDIR/test-output"
test "$(cat "$TMPDIR/test-output")" = private
echo "::warning::candidate stdout"
echo "::error::candidate stderr" >&2
`;

describe.skipIf(process.env.GH_AW_TEST_DOCKER !== "1")("real Docker tested-candidate job", () => {
  let root, repo, temp, evidenceFile, agentOutput, artifactDir, base, commit, tree, env;

  beforeEach(() => {
    root = path.join(os.tmpdir(), `gh-aw-supervisor-fixture-${randomUUID()}`);
    repo = path.join(root, "checkout");
    temp = path.join(root, "runner-temp");
    artifactDir = path.join(root, "download");
    evidenceFile = path.join(root, "GITHUB_OUTPUT");
    agentOutput = path.join(artifactDir, "agent_output.json");
    for (const dir of [root, repo, temp, artifactDir]) fs.mkdirSync(dir, { mode: 0o700 });
    const git = (...args) =>
      execFileSync("git", ["-c", "user.name=Test", "-c", "user.email=test@example.invalid", "-c", "commit.gpgsign=false", "-c", "core.hooksPath=/dev/null", ...args], {
        cwd: repo,
        env: { PATH: "/usr/bin:/bin", HOME: root, GIT_CONFIG_NOSYSTEM: "1" },
        encoding: "utf8",
        stdio: ["ignore", "pipe", "pipe"],
      });
    git("init", "--template=", "-b", "main");
    fs.writeFileSync(path.join(repo, "base.txt"), "tracked base file\n");
    git("add", "base.txt");
    git("commit", "-m", "base");
    base = git("rev-parse", "HEAD").trim();
    git("switch", "-c", "topic");
    fs.writeFileSync(path.join(repo, "probe.sh"), probe, { mode: 0o755 });
    git("add", "probe.sh");
    git("commit", "-m", "candidate");
    commit = git("rev-parse", "HEAD").trim();
    tree = git("rev-parse", "HEAD^{tree}").trim();
    const prefix = path.join(artifactDir, "aw-example-repo-topic");
    git("bundle", "create", `${prefix}.bundle`, `${base}..refs/heads/topic`);
    fs.writeFileSync(`${prefix}.patch`, git("format-patch", "--stdout", "--binary", "-1", "HEAD").replace("\n", `\nX-GH-AW-Base-Commit: ${base}\n`));
    git("switch", "main");
    fs.writeFileSync(path.join(repo, "untracked-secret"), "publisher only");
    fs.writeFileSync(
      agentOutput,
      JSON.stringify({ items: [{ type: "create_pull_request", branch: "topic", repo: "example/repo", head_repo: "example/repo", base_branch: "main", base_commit: base, title: "Test", body: "::error::do not echo me" }] })
    );
    fs.writeFileSync(evidenceFile, "");
    env = {
      PATH: "/usr/bin:/bin",
      TMPDIR: temp,
      RUNNER_TEMP: temp,
      GH_AW_AGENT_OUTPUT: agentOutput,
      GH_AW_TEST_ARTIFACT_DIR: artifactDir,
      GITHUB_WORKSPACE: repo,
      GITHUB_OUTPUT: evidenceFile,
      GITHUB_SHA: base,
      GITHUB_REF: "refs/heads/main",
      GITHUB_EVENT_NAME: "push",
      GITHUB_REPOSITORY: "example/repo",
      GITHUB_RUN_ID: "123",
      GITHUB_RUN_ATTEMPT: "2",
      GITHUB_ENV: path.join(root, "GITHUB_ENV"),
      GITHUB_PATH: path.join(root, "GITHUB_PATH"),
      GITHUB_STEP_SUMMARY: path.join(root, "summary"),
      ACTIONS_ID_TOKEN_REQUEST_TOKEN: "fixture",
      ACTIONS_RUNTIME_TOKEN: "fixture",
      SUPERVISOR_CANARY: "fixture",
      GH_TOKEN: "fixture",
      DOCKER_HOST: "unix:///unavailable-docker-socket",
      HTTPS_PROXY: "http://proxy.invalid",
    };
  });
  afterEach(() => fs.rmSync(root, { recursive: true, force: true }));

  function launch(command) {
    let child;
    const done = new Promise(resolve => {
      child = execFile(process.execPath, [cli], { env: { ...env, GH_AW_TEST_POLICY: JSON.stringify({ image, command }) }, timeout: 60_000 }, (error, stdout, stderr) => resolve({ status: error?.code ?? 0, stdout, stderr }));
    });
    return { done, child };
  }
  function containersWithFixtureMount() {
    const names = execFileSync("docker", ["ps", "--all", "--filter", "name=gh-aw-tested-", "--format", "{{.Names}}"], { encoding: "utf8" }).trim().split("\n").filter(Boolean);
    return names.filter(name => {
      const mounts = JSON.parse(execFileSync("docker", ["inspect", "--format", "{{json .Mounts}}", name], { encoding: "utf8" }));
      return mounts.some(mount => mount.Source?.startsWith(root + path.sep));
    });
  }
  function assertCleanup() {
    expect(containersWithFixtureMount()).toEqual([]);
    expect(fs.readdirSync(temp)).toEqual([]);
    expect(fs.readFileSync(path.join(repo, "untracked-secret"), "utf8")).toBe("publisher only");
    expect(fs.existsSync(env.GITHUB_ENV) || fs.existsSync(env.GITHUB_PATH) || fs.existsSync(env.GITHUB_STEP_SUMMARY)).toBe(false);
  }
  it("tests the exported candidate, keeps workflow channels private, and emits bound evidence", async () => {
    const command = ["./probe.sh", "two words; $(echo literal)", root];
    expect(await launch(command).done).toEqual({ status: 0, stdout: "", stderr: "" });
    const line = fs.readFileSync(evidenceFile, "utf8");
    expect(line).toMatch(/^evidence=\{[^\r\n]+\}\n$/);
    expect(JSON.parse(line.slice("evidence=".length))).toMatchObject({
      repository: "example/repo",
      branch: "topic",
      base_commit: base,
      candidate_commit: commit,
      candidate_tree: tree,
      policy_sha256: digest({ image, command }),
      run_id: "123",
      run_attempt: "2",
    });
    assertCleanup();
  }, 90_000);

  it("does not treat Docker wait's own zero exit as workload success or forward logs", async () => {
    expect(await launch(["/bin/sh", "-c", "echo '::error::untrusted'; echo 'evidence=fake' >&2; exit 23"]).done).toEqual({ status: 1, stdout: "", stderr: "Tested candidate verification failed; no evidence published.\n" });
    expect(fs.readFileSync(evidenceFile, "utf8")).toBe("");
    assertCleanup();
  }, 90_000);

  it("cancels and removes a running workload without publishing", async () => {
    const { child, done } = launch(["/bin/sleep", "30"]);
    try {
      let running = false;
      for (let i = 0; i < 100 && !running; i++) {
        await delay(50);
        running = containersWithFixtureMount().some(name => execFileSync("docker", ["inspect", "--format", "{{.State.Running}}", name], { encoding: "utf8" }).trim() === "true");
      }
      expect(running).toBe(true);
    } finally {
      child.kill("SIGTERM");
    }
    expect((await done).status).toBe(1);
    expect(fs.readFileSync(evidenceFile, "utf8")).toBe("");
    assertCleanup();
  }, 90_000);

  it("times out a live container and removes it even after killing the wait client", async () => {
    await expect(testInDocker({ root: temp, filesDir: artifactDir, policy: { image, command: ["/bin/sleep", "30"] }, signal: new AbortController().signal, testTimeoutMs: 125 })).rejects.toThrow();
    assertCleanup();
  }, 90_000);
});
