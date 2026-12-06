// @ts-check

const fs = require("node:fs");
const path = require("node:path");
const { execFileSync } = require("node:child_process");
const { randomBytes } = require("node:crypto");
const { collectLspEvidence } = require("./lsp_client.cjs");
const { diffStructuralSnapshots } = require("./lsp_structural_diff.cjs");
const { MAX_TRANSFER_BYTES } = require("./lsp_snapshot_capture.cjs");
const { MAX_FILE_BYTES, MAX_FILES, MAX_ARTIFACT_BYTES } = require("./structural_diff_limits.cjs");
const { readGuardedFile, writeGuardedFile } = require("./symlink_guard.cjs");

const DEADLINE_MS = 90000;
/**
 * Per-document container budgets. Roslyn needs more threads, memory, and time for a cold .NET start.
 * @typedef {{seconds: number, memory: string, pids: number, cpus: number, tmpfs: string}} SandboxBudget
 * @type {{default: SandboxBudget, csharp: SandboxBudget}}
 */
const SANDBOX_BUDGETS = {
  default: { seconds: 7, memory: "512m", pids: 64, cpus: 1, tmpfs: "32m" },
  csharp: { seconds: 30, memory: "1536m", pids: 256, cpus: 2, tmpfs: "128m" },
};
/** Session hooks for servers that need protocol setup before a document is opened. */
const SESSION_HOOKS = {
  /** @param {number} timeoutMs */
  csharp: timeoutMs => require("./lsp_mcp_csharp.cjs").structuralSession(timeoutMs),
};
/**
 * Features a server advertises but cannot provide for an isolated document. Roslyn returns an empty
 * semantic token stream for miscellaneous files, which would otherwise read as collected evidence.
 * @type {Record<string, "semanticTokens"[]>}
 */
const UNSUPPORTED_FEATURES = { csharp: ["semanticTokens"] };
const dockerEnv = { PATH: "/usr/bin:/bin", HOME: "/nonexistent", DOCKER_HOST: "unix:///var/run/docker.sock" };

/** @param {string} languageId */
function sandboxBudget(languageId) {
  return languageId === "csharp" ? SANDBOX_BUDGETS.csharp : SANDBOX_BUDGETS.default;
}

/** @param {string} runnerTemp @param {string} goRoot @param {string} image @param {string} command @param {string[]} args @param {SandboxBudget} [budget] */
function sandboxCommand(runnerTemp, goRoot, image, command, args, budget = SANDBOX_BUDGETS.default) {
  /** @param {string} from @param {string} to */
  const bind = (from, to) => ["--mount", `type=bind,src=${from},dst=${to},readonly`];
  return [
    "run",
    "--rm",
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
    `${budget.seconds}s`,
    command,
    ...args,
  ];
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

/**
 * @param {{languages: import("./lsp_snapshot_capture.cjs").Language[], input: string, runnerTemp: string, goRoot: string, image: string}} config
 * @param {{warn: (message: string) => void, collect?: typeof collectLspEvidence, preflight?: () => void, now?: () => number, key?: Buffer}} options
 */
async function analyze({ languages, input, runnerTemp, goRoot, image }, { warn, collect = collectLspEvidence, preflight, now = Date.now, key = randomBytes(32) }) {
  const lookup = new Map(languages.map(language => [language.extension, language]));
  let transfer;
  try {
    transfer = readTransfer(input, lookup);
  } catch {
    warn("Structural diff snapshot artifact is missing or invalid");
    return report([], "unavailable", 0, key);
  }
  if (transfer.status === "unavailable") return report([], "unavailable", transfer.skippedFiles, key);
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
  let exhaustedBudget = false;
  for (const change of transfer.changes) {
    const language = lookup.get(change.extension);
    if (!language) throw new Error("Unknown compiled structural diff language");
    const uri = `file:///tmp/document${language.extension}`;
    /** @param {import("./lsp_snapshot_capture.cjs").Source|null} side */
    const inspect = async side => {
      if (!side) return null;
      if (typeof side.text !== "string" || !offline || change.before?.text === change.after?.text) return side;
      const remaining = deadline - now();
      if (remaining <= 0) {
        exhaustedBudget = true;
        return side;
      }
      try {
        const budget = sandboxBudget(language.languageId);
        // Leave the container's own deadline as the backstop for a client that stops responding.
        const timeoutMs = Math.min((budget.seconds - 1) * 1000, remaining);
        const hooks = language.languageId === "csharp" ? SESSION_HOOKS.csharp(timeoutMs) : {};
        const evidence = await collect({
          ...hooks,
          command: "/usr/bin/docker",
          args: sandboxCommand(runnerTemp, goRoot, image, language.command, language.args, budget),
          cwd: "/",
          env: dockerEnv,
          uri,
          languageId: language.languageId,
          text: side.text,
          timeoutMs,
        });
        for (const feature of UNSUPPORTED_FEATURES[language.languageId] ?? []) {
          evidence[feature] = null;
          evidence.coverage[feature] = "unsupported";
        }
        return { ...side, ...evidence, uri };
      } catch {
        // Do not publish protocol errors or server output; coverage identifies failed collection.
        return side;
      }
    };
    changes.push({ path: change.path, languageId: language.languageId, before: await inspect(change.before), after: await inspect(change.after) });
  }
  if (exhaustedBudget) warn("Structural analysis deadline reached; using textual fallback for the remaining snapshots");
  return report(changes, "ready", transfer.skippedFiles, key);
}

/** @param {string} runnerTemp @param {string} image */
function prepareSandbox(runnerTemp, image) {
  for (const dir of ["gh-aw/lsp-analysis", "gh-aw/engine-cli/typescript-lsp"]) {
    fs.mkdirSync(path.join(runnerTemp, dir), { recursive: true, mode: 0o755 });
  }
  execFileSync("/usr/bin/docker", ["pull", image], { cwd: "/", env: dockerEnv, timeout: 60000, stdio: "ignore" });
}

/** @param {Parameters<typeof diffStructuralSnapshots>[0]} changes @param {string} captureStatus @param {number} skippedFiles @param {Buffer} key */
function report(changes, captureStatus, skippedFiles, key) {
  const result = diffStructuralSnapshots(changes, key);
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
  const result = await analyze(
    {
      languages: JSON.parse(process.env.GH_AW_LSP_LANGUAGES ?? ""),
      input: path.join(runnerTemp, "gh-aw-lsp-input/snapshots.json"),
      runnerTemp,
      goRoot: process.env.GH_AW_LSP_GO_ROOT ?? "",
      image: process.env.GH_AW_LSP_IMAGE ?? "",
    },
    { warn: message => console.log(`::warning::${message}`) }
  );
  const bytes = Buffer.from(JSON.stringify(result));
  if (bytes.length > MAX_ARTIFACT_BYTES) {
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

module.exports = { SANDBOX_BUDGETS, analyze, analysisLogSummary, sandboxBudget, sandboxCommand, readTransfer };
