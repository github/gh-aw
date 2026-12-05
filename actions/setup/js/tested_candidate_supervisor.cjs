// @ts-check
"use strict";

const fs = require("node:fs");
const path = require("node:path");
const { execFile } = require("node:child_process");
const { randomUUID } = require("node:crypto");
const { promisify } = require("node:util");
const { parseStrictJSON } = require("./work_queue_codec.cjs");
const { readTestProposal } = require("./tested_candidate_proposal.cjs");

const execute = promisify(execFile);
const TEST_TIMEOUT_MS = 10 * 60_000;
const IMAGE = /^[a-z0-9][a-zA-Z0-9._:/-]*@sha256:[0-9a-f]{64}$/;

function check(condition) {
  if (!condition) throw new Error("Unsupported tested candidate");
}

function parseTestPolicy(value) {
  const policy = parseStrictJSON(value, { maxBytes: 4 * 1024 * 1024 });
  check(policy && Object.keys(policy).sort().join(",") === "command,image");
  check(typeof policy.image === "string" && policy.image.length <= 512 && IMAGE.test(policy.image) && !/\s/.test(policy.image));
  check(Array.isArray(policy.command) && policy.command.length > 0 && policy.command.length <= 64);
  check(policy.command.every(arg => typeof arg === "string" && arg.length > 0 && Array.from(arg).length <= 4096 && !arg.includes("\0") && !arg.includes("${{")) && policy.command[0].trim());
  return policy;
}

// No runner env, user Docker config (including automatic proxy injection), or
// current working directory from the checkout. Never attach to container stdio.
async function docker(root, args, signal, timeout = 30_000) {
  const { stdout } = await execute("/usr/bin/docker", ["--config", root, "--host", "unix:///var/run/docker.sock", ...args], {
    cwd: root,
    env: { HOME: root, PATH: "/usr/bin:/bin" },
    signal,
    timeout,
    killSignal: "SIGKILL",
    maxBuffer: 64 * 1024,
    encoding: "utf8",
  });
  return stdout;
}

async function testInDocker({ root, filesDir, policy, signal, testTimeoutMs = TEST_TIMEOUT_MS }) {
  const { image, command } = policy;
  const inspectImage = () => docker(root, ["image", "inspect", "--format", "{{len .Config.Volumes}}", image], signal);
  let volumes;
  try {
    volumes = await inspectImage();
  } catch {
    signal.throwIfAborted();
    await docker(root, ["pull", "--quiet", image], signal, 120_000);
    volumes = await inspectImage();
  }
  // Docker silently provisions writable anonymous volumes for image VOLUMEs,
  // even with --read-only. Reject them rather than exposing extra storage.
  check(volumes === "0\n");
  check(!/[,"\n\r]/.test(filesDir)); // --mount is CSV
  const name = `gh-aw-tested-${randomUUID()}`;
  try {
    signal.throwIfAborted();
    // Let the bounded create request settle before cleanup on cancellation;
    // starting the candidate is a separate operation.
    await docker(
      root,
      [
        "create",
        "--pull=never",
        "--name",
        name,
        "--network=none",
        "--ipc=none",
        "--user=65534:65534",
        "--cap-drop=ALL",
        "--security-opt=no-new-privileges",
        "--read-only",
        "--pids-limit=128",
        "--cpus=2",
        "--memory=1g",
        "--memory-swap=1g",
        "--ulimit=nofile=1024:1024",
        "--ulimit=core=0:0",
        "--log-driver=none",
        "--no-healthcheck",
        "--mount",
        `type=bind,src=${filesDir},dst=/candidate,readonly,bind-recursive=disabled`,
        "--tmpfs",
        "/scratch:rw,nosuid,nodev,size=256m,mode=0700,uid=65534,gid=65534",
        "--workdir=/candidate",
        "--env=HOME=/scratch",
        "--env=TMPDIR=/scratch",
        `--entrypoint=${command[0]}`,
        image,
        ...command.slice(1),
      ],
      undefined
    );
    signal.throwIfAborted();
    await docker(root, ["start", name], signal);
    // `docker wait` exits zero even when the workload failed. Only an exact
    // zero *container* status plus a normal, non-OOM exit constitutes success.
    check((await docker(root, ["wait", name], signal, testTimeoutMs)) === "0\n");
    check((await docker(root, ["inspect", "--format", "{{.State.Status}} {{.State.ExitCode}} {{.State.OOMKilled}} {{json .State.Error}}", name], signal)) === 'exited 0 false ""\n');
  } finally {
    // Killing the client doesn't terminate a workload owned by dockerd.
    // Cleanup is bounded but intentionally independent of the abort signal.
    await docker(root, ["rm", "--force", "--volumes", name], undefined);
  }
}

function outside(parent, child) {
  const relative = path.relative(parent, child);
  return relative === ".." || relative.startsWith(`..${path.sep}`);
}

async function supervise(env, signal) {
  const policy = parseTestPolicy(env.GH_AW_TEST_POLICY);
  check(env.GH_AW_AGENT_OUTPUT);
  const proposal = readTestProposal(env, env.GH_AW_AGENT_OUTPUT);
  const cwd = fs.realpathSync(env.GITHUB_WORKSPACE);
  const artifactDir = fs.realpathSync(env.GH_AW_TEST_ARTIFACT_DIR);
  const temp = fs.realpathSync(env.RUNNER_TEMP);
  check(outside(cwd, temp) && outside(artifactDir, temp));
  const root = path.join(temp, `gh-aw-tested-${randomUUID()}`);
  fs.mkdirSync(root, { mode: 0o700 });
  let evidence;
  try {
    const filesDir = path.join(root, "files");
    fs.mkdirSync(filesDir, { mode: 0o755 });
    signal.throwIfAborted();
    ({ evidence } = await require("./tested_candidate.cjs").prepareTestedCandidate({
      cwd,
      artifactDir,
      ...proposal,
      policy,
      runId: env.GITHUB_RUN_ID,
      runAttempt: env.GITHUB_RUN_ATTEMPT,
      filesDir,
    }));
    signal.throwIfAborted();
    check(evidence && typeof evidence === "object");
    await testInDocker({ root, filesDir, policy, signal });
  } finally {
    fs.rmSync(root, { recursive: true, force: true });
  }
  signal.throwIfAborted();
  fs.appendFileSync(env.GITHUB_OUTPUT, `evidence=${JSON.stringify(evidence)}\n`);
}

if (require.main === module) {
  const controller = new AbortController();
  const cancel = () => controller.abort();
  process.on("SIGINT", cancel);
  process.on("SIGTERM", cancel);
  supervise(process.env, controller.signal)
    .catch(() => {
      // Git, malformed JSON and subprocess errors may contain proposal bytes.
      process.stderr.write("Tested candidate verification failed; no evidence published.\n");
      process.exitCode = 1;
    })
    .finally(() => {
      process.off("SIGINT", cancel);
      process.off("SIGTERM", cancel);
    });
}

module.exports = { parseTestPolicy, testInDocker, supervise };
