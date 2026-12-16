// @ts-check

const fs = require("node:fs");
const path = require("node:path");
const { execFile, execFileSync } = require("node:child_process");
const { randomBytes } = require("node:crypto");
const { promisify } = require("node:util");
const { startLspEvidenceSession } = require("./lsp_client.cjs");
const { diffStructuralSnapshots } = require("./lsp_structural_diff.cjs");
const { MAX_TRANSFER_BYTES } = require("./lsp_snapshot_capture.cjs");
const { MAX_FILE_BYTES, MAX_FILES, MAX_ARTIFACT_BYTES, MAX_CROSS_RUN_ARTIFACT_BYTES } = require("./structural_diff_limits.cjs");
const { readGuardedFile, writeGuardedFile } = require("./symlink_guard.cjs");

const DEADLINE_MS = 90000;
/**
 * Roslyn needs more threads, memory, and time for a cold .NET start.
 * @typedef {{documentTimeoutMs: number, memory: string, pids: number, cpus: number, tmpfs: string}} SandboxBudget
 * @type {{default: SandboxBudget, go: SandboxBudget, typescript: SandboxBudget, markdown: SandboxBudget, csharp: SandboxBudget}}
 */
const SANDBOX_BUDGETS = {
  default: { documentTimeoutMs: 6000, memory: "512m", pids: 64, cpus: 1, tmpfs: "32m" },
  go: { documentTimeoutMs: 15000, memory: "512m", pids: 64, cpus: 1, tmpfs: "32m" },
  typescript: { documentTimeoutMs: 15000, memory: "512m", pids: 64, cpus: 1, tmpfs: "32m" },
  markdown: { documentTimeoutMs: 15000, memory: "512m", pids: 64, cpus: 1, tmpfs: "32m" },
  csharp: { documentTimeoutMs: 29000, memory: "1536m", pids: 256, cpus: 2, tmpfs: "128m" },
};
/** Session hooks for servers that need protocol setup before a document is opened. */
const SESSION_HOOKS = {
  /** @param {number} timeoutMs */
  csharp: timeoutMs => require("./lsp_mcp_csharp.cjs").structuralSession(timeoutMs),
};
const dockerEnv = { PATH: "/usr/bin:/bin", HOME: "/nonexistent", DOCKER_HOST: "unix:///var/run/docker.sock" };
const exec = promisify(execFile);

/** @param {string} languageId */
function sandboxBudget(languageId) {
  if (languageId === "csharp") return SANDBOX_BUDGETS.csharp;
  if (languageId === "go") return SANDBOX_BUDGETS.go;
  if (languageId === "markdown") return SANDBOX_BUDGETS.markdown;
  if (/^(?:typescript|javascript)(?:react)?$/.test(languageId)) return SANDBOX_BUDGETS.typescript;
  return SANDBOX_BUDGETS.default;
}

/** @param {string} runnerTemp @param {string} goRoot @param {string} image @param {string} command @param {string[]} args @param {SandboxBudget} [budget] @param {string} [name] */
function sandboxCommand(runnerTemp, goRoot, image, command, args, budget = SANDBOX_BUDGETS.default, name) {
  /** @param {string} from @param {string} to */
  const bind = (from, to) => ["--mount", `type=bind,src=${from},dst=${to},readonly`];
  return [
    "run",
    "--rm",
    ...(name ? ["--name", name] : []),
    "-i",
    "--pull=never",
    "--network=none",
    "--log-driver=none",
    "--read-only",
    "--cap-drop=ALL",
    "--security-opt=no-new-privileges",
    `--pids-limit=${budget.pids}`,
    `--cpus=${budget.cpus}`,
    `--memory=${budget.memory}`,
    `--memory-swap=${budget.memory}`,
    "--user=65532:65532",
    "--tmpfs",
    `/tmp:rw,noexec,nosuid,nodev,size=${budget.tmpfs}`,
    "--workdir",
    "/tmp",
    "--env",
    "HOME=/tmp",
    "--env",
    "GOMAXPROCS=2",
    "--env",
    "GOPROXY=off",
    "--env",
    "GOSUMDB=off",
    "--env",
    "GOTOOLCHAIN=local",
    "--env",
    "GOENV=off",
    "--env",
    "GOWORK=off",
    "--env",
    "GOTELEMETRY=off",
    "--env",
    "GOPACKAGESDRIVER=off",
    // The slim image does not bundle ICU for Marksman's self-contained .NET runtime.
    ...(command === "/tools/bin/marksman" ? ["--env", "DOTNET_SYSTEM_GLOBALIZATION_INVARIANT=1"] : []),
    "--env",
    "PATH=/go/bin:/usr/local/bin:/usr/bin:/bin",
    ...bind(path.join(runnerTemp, "gh-aw/lsp-analysis"), "/tools"),
    ...bind(path.join(runnerTemp, "gh-aw/engine-cli/typescript-lsp"), "/typescript"),
    ...(goRoot ? bind(goRoot, "/go") : []),
    ...(goRoot ? ["--env", "GOROOT=/go"] : []),
    "--entrypoint",
    "/usr/bin/timeout",
    image,
    "--kill-after=1s",
    `${DEADLINE_MS / 1000}s`,
    command,
    ...args,
  ];
}

/** @param {string} runnerTemp @param {string} goRoot @param {string} image @param {import("./lsp_snapshot_capture.cjs").Language} language @param {(message: string) => void} warn @param {number} timeoutMs */
function startSandboxSession(runnerTemp, goRoot, image, language, warn, timeoutMs) {
  const name = `gh-aw-structural-lsp-${randomBytes(16).toString("hex")}`;
  const docker = "/usr/bin/docker";
  const options = { cwd: "/", env: dockerEnv };
  const hooks = language.languageId === "csharp" ? SESSION_HOOKS.csharp(timeoutMs) : {};
  const args = sandboxCommand(runnerTemp, goRoot, image, language.command, language.args, sandboxBudget(language.languageId), name);
  const session = startLspEvidenceSession({ command: docker, args, ...options, ...hooks });
  return {
    ...session,
    async close() {
      await session.close();
      // Killing the attached Docker client is not sufficient to stop the container.
      try {
        await exec(docker, ["rm", "--force", name], { ...options, timeout: 2000, maxBuffer: 4096 });
      } catch (error) {
        const stderr = error instanceof Error && "stderr" in error ? String(error.stderr) : "";
        if (!stderr.includes(`No such container: ${name}`) && !stderr.includes(`removal of container ${name} is already in progress`)) {
          warn("Offline structural analysis container cleanup could not be confirmed");
        }
      }
    },
  };
}

/** @param {unknown} side */
function isSide(side) {
  if (side === null) return true;
  if (typeof side !== "object") return false;
  if (Array.isArray(side) || Object.keys(side).length !== 1 || !Object.hasOwn(side, "text")) return false;
  const text = Reflect.get(side, "text");
  return text === null || (typeof text === "string" && Buffer.byteLength(text) <= MAX_FILE_BYTES && !text.includes("\0"));
}

/** @param {string} file @param {Map<string, import("./lsp_snapshot_capture.cjs").Language>} languages */
function readTransfer(file, languages) {
  const transfer = JSON.parse(new TextDecoder("utf-8", { fatal: true }).decode(readGuardedFile(file, MAX_TRANSFER_BYTES)));
  if (
    transfer?.version !== 1 ||
    !["ready", "unavailable"].includes(transfer.status) ||
    !Number.isSafeInteger(transfer.skippedFiles) ||
    transfer.skippedFiles < 0 ||
    transfer.skippedFiles > 20000 ||
    !Array.isArray(transfer.changes) ||
    transfer.changes.length > MAX_FILES ||
    (transfer.status === "unavailable" && transfer.changes.length !== 0)
  )
    throw new Error("Invalid structural snapshot manifest");
  const seen = new Set();
  for (const change of transfer.changes) {
    if (!change || typeof change.path !== "string" || !/^[0-9a-f]{64}$/u.test(change.path) || seen.has(change.path) || !languages.has(change.extension) || !isSide(change.before) || !isSide(change.after) || (!change.before && !change.after))
      throw new Error("Invalid structural snapshot entry");
    seen.add(change.path);
  }
  return /** @type {{status: string, skippedFiles: number, changes: import("./lsp_snapshot_capture.cjs").Change[]}} */ transfer;
}

/** @typedef {{warn: (message: string) => void, startSession?: typeof startSandboxSession, preflight?: () => void, now?: () => number, key?: Buffer}} AnalysisOptions */
/** @typedef {{languages: import("./lsp_snapshot_capture.cjs").Language[], runnerTemp: string, goRoot: string, image: string, crossRunFingerprints?: boolean}} AnalysisConfig */

/** @param {AnalysisConfig & {input: string}} config @param {AnalysisOptions} options */
async function analyze({ input, ...config }, options) {
  const { languages } = config;
  const lookup = new Map(languages.map(language => [language.extension, language]));
  let transfer;
  try {
    transfer = readTransfer(input, lookup);
  } catch {
    options.warn("Structural diff snapshot artifact is missing or invalid");
    return report([], "unavailable", 0, options.key ?? randomBytes(32));
  }
  return analyzeTransfer(transfer, config, options);
}

/** @param {ReturnType<typeof readTransfer>} transfer @param {AnalysisConfig} config @param {AnalysisOptions} options */
async function analyzeTransfer(transfer, { languages, runnerTemp, goRoot, image, crossRunFingerprints }, { warn, startSession = startSandboxSession, preflight, now = Date.now, key = randomBytes(32) }) {
  if (transfer.status === "unavailable") return report([], "unavailable", transfer.skippedFiles, key);
  const lookup = new Map(languages.map(language => [language.extension, language]));
  let offline = true;
  const changedText = transfer.changes.some(change => change.before?.text !== change.after?.text && (typeof change.before?.text === "string" || typeof change.after?.text === "string"));
  if (changedText) {
    try {
      if (preflight) preflight();
      else prepareSandbox(runnerTemp, image);
    } catch {
      warn("Offline structural analysis container is unavailable; using textual fallback");
      offline = false;
    }
  }
  const deadline = now() + DEADLINE_MS;
  const changes = [];
  /** @type {Map<string, {language: import("./lsp_snapshot_capture.cjs").Language, change: import("./lsp_snapshot_capture.cjs").Change}[]>} */
  const backends = new Map();
  for (const change of transfer.changes) {
    const language = lookup.get(change.extension);
    if (!language) throw new Error("Unknown compiled structural diff language");
    const backend = JSON.stringify([language.command, language.args]);
    const batch = backends.get(backend) ?? [];
    batch.push({ language, change });
    backends.set(backend, batch);
  }
  let exhaustedBudget = false;
  for (const batch of backends.values()) {
    /** @type {Partial<Record<"before"|"after", ReturnType<typeof startSandboxSession> | null>>} */
    const sessions = {};
    /** @type {Partial<Record<"before"|"after", boolean>>} */
    const retried = {};
    /** @param {"before"|"after"} phase @param {(typeof batch)[number]} entry @param {string} uri */
    const inspect = async (phase, { change, language }, uri) => {
      const side = change[phase];
      if (typeof side?.text !== "string" || !offline || change.before?.text === change.after?.text) return side;
      for (;;) {
        const remaining = deadline - now();
        if (remaining <= 0) {
          exhaustedBudget = true;
          return side;
        }
        const timeoutMs = Math.min(sandboxBudget(language.languageId).documentTimeoutMs, remaining);
        if (sessions[phase] === undefined) {
          try {
            sessions[phase] = startSession(runnerTemp, goRoot, image, language, warn, timeoutMs);
          } catch {
            // A failed session does not trigger a cold start for every remaining file.
            sessions[phase] = null;
            warn("Offline structural analysis session could not be started; using textual fallback");
          }
        }
        const session = sessions[phase];
        if (!session?.alive()) return side;
        const evidence = await session.collect({ uri, languageId: language.languageId, text: side.text, timeoutMs });
        if (session.alive()) return { ...side, ...evidence, uri };
        const reason = session.stopReason() ?? "unknown reason";
        if (reason === "LSP document deadline exceeded" && !retried[phase] && deadline - now() > 0) {
          retried[phase] = true;
          warn(`Offline structural analysis session timed out (${language.languageId}); retrying in a new session`);
          await session.close();
          sessions[phase] = undefined;
          continue;
        }
        warn(`Offline structural analysis session stopped (${language.languageId}: ${reason}); using textual fallback for its remaining snapshots`);
        return { ...side, ...evidence, uri };
      }
    };
    try {
      for (const [index, entry] of batch.entries()) {
        const uri = `file:///tmp/document-${index}${entry.language.extension}`;
        changes.push({ path: entry.change.path, languageId: entry.language.languageId, before: await inspect("before", entry, uri), after: await inspect("after", entry, uri) });
      }
    } finally {
      await Promise.all(Object.values(sessions).map(session => session?.close()));
    }
  }
  if (exhaustedBudget) warn("Structural analysis deadline reached; using textual fallback for the remaining snapshots");
  return report(changes, "ready", transfer.skippedFiles, key, crossRunFingerprints);
}

/** @param {string} runnerTemp @param {string} image */
function prepareSandbox(runnerTemp, image) {
  for (const dir of ["gh-aw/lsp-analysis", "gh-aw/engine-cli/typescript-lsp"]) {
    fs.mkdirSync(path.join(runnerTemp, dir), { recursive: true, mode: 0o755 });
  }
  execFileSync("/usr/bin/docker", ["pull", image], { cwd: "/", env: dockerEnv, timeout: 60000, stdio: "ignore" });
}

/** @param {Parameters<typeof diffStructuralSnapshots>[0]} changes @param {string} captureStatus @param {number} skippedFiles @param {Buffer} key @param {boolean} [crossRunFingerprints] */
function report(changes, captureStatus, skippedFiles, key, crossRunFingerprints) {
  const result = diffStructuralSnapshots(changes, key);
  if (!crossRunFingerprints) {
    for (const { edits } of result.observations) {
      for (const edit of edits) delete edit.crossRunFingerprint;
    }
  }
  const incomplete =
    skippedFiles ||
    Object.values(result.coverage).some(feature => feature.missing || feature.partial || feature.unsupported) ||
    result.summary.unavailableFiles ||
    result.summary.skippedFiles ||
    result.summary.omittedGroups ||
    result.observations.some(file => file.omittedEdits);
  return {
    ...result,
    status: captureStatus === "unavailable" ? "unavailable" : incomplete ? "partial" : "complete",
    provenance: { source: "agent-worktree-snapshots", analysis: "isolated-lsp", attested: false },
    capture: { skippedFiles },
  };
}

/** @param {ReturnType<typeof report>} result */
function analysisLogSummary({ status, summary, capture, coverage }) {
  const { structuralFiles, mixedFiles, textualFiles, unavailableFiles, unchangedFiles } = summary;
  const counts = `structural=${structuralFiles}, mixed=${mixedFiles}, textual=${textualFiles}, unavailable=${unavailableFiles}, unchanged=${unchangedFiles}, omitted=${capture.skippedFiles + summary.skippedFiles}`;
  const features = Object.entries(coverage)
    .map(([name, { available, partial, unsupported, missing }]) => `${name}=${available}/${partial}/${unsupported}/${missing}`)
    .join(", ");
  return `Structural diff analysis: ${status}; files: ${counts}; document coverage (available/partial/unsupported/missing): ${features}`;
}

async function main() {
  const runnerTemp = process.env.RUNNER_TEMP;
  if (!runnerTemp) throw new Error("Missing runner temp directory");
  const crossRunFingerprints = process.argv[2] === "--cross-run-fingerprints";
  const result = await analyze(
    {
      languages: JSON.parse(process.env.GH_AW_LSP_LANGUAGES ?? ""),
      input: path.join(runnerTemp, "gh-aw-lsp-input/snapshots.json"),
      runnerTemp,
      goRoot: process.env.GH_AW_LSP_GO_ROOT ?? "",
      image: process.env.GH_AW_LSP_IMAGE ?? "",
      crossRunFingerprints,
    },
    { warn: message => console.log(`::warning::${message}`) }
  );
  const bytes = Buffer.from(JSON.stringify(result));
  if (bytes.length > (crossRunFingerprints ? MAX_CROSS_RUN_ARTIFACT_BYTES : MAX_ARTIFACT_BYTES)) {
    console.error("::error::Structural diff report exceeds the artifact size limit");
    process.exitCode = 1;
    return;
  }
  writeGuardedFile(path.join(runnerTemp, "gh-aw-lsp-result/structural-diffs.json"), bytes);
  console.log(analysisLogSummary(result));
}

if (require.main === module) {
  main().catch(() => {
    console.error("::error::Structural diff analysis could not publish its report");
    process.exitCode = 1;
  });
}

module.exports = { analyze, analyzeTransfer, analysisLogSummary, sandboxBudget, sandboxCommand, readTransfer };
