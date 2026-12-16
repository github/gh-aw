// Ported from an inline `node -e` script: keeps its argv layout and working-directory module resolution.
process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));

const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const collector = require(process.argv[1]);
const base = process.argv[2],
  uid = process.getuid(),
  gid = process.getgid();
const runId = "a".repeat(32),
  invocationId = "b".repeat(24);
function fixture(kind) {
  const root = path.join(base, kind);
  fs.mkdirSync(root, { mode: 0o700 });
  const roots = { backend: "docker", sourceUid: uid, trustedRoot: root, journal: path.join(root, "journal"), debug: path.join(root, "debug") };
  for (const name of ["journal", "debug", "export"]) fs.mkdirSync(path.join(root, name), { mode: 0o700 });
  const options = { privilegedUid: uid, exportRoot: path.join(root, "export"), exportTrustedRoot: root, candidatesForBackend: () => [roots] };
  const args = ["docker", "101-1", String(uid), String(gid)];
  assert.equal(collector.main(["prepare", ...args], options), 0);
  const records = [
    { version: 1, runId, state: "open" },
    { runId, invocationId, entryId: "script", state: "terminal", outcome: "executor-failure" },
  ];
  fs.writeFileSync(path.join(roots.journal, runId + ".journal"), records.map(JSON.stringify).join("\n") + "\n", { mode: 0o600 });
  const artifacts = path.join(roots.debug, runId, invocationId);
  fs.mkdirSync(artifacts, { recursive: true, mode: 0o700 });
  const envelope = {
    version: 1,
    runId,
    invocationId,
    entryId: "script",
    runtime: "docker",
    executorKind: "script",
    stage: "execution",
    failure: "workload-exit",
    exitCode: 7,
    workloadStopped: true,
    workloadLaunched: true,
    stopProof: "verified",
    stages: [],
    retentionEligibility: { publicDebug: true, repositoryVisibility: "all-public-verified" },
    streams: { stdout: "captured", stderr: "captured", session: "captured" },
    streamCoverage: { stdout: { artifactSource: "workload-file", agentSession: "unavailable" }, stderr: { artifactSource: "workload-file", agentSession: "unavailable" }, copilotDiagnostics: "unavailable" },
    session: { status: "empty", bytes: 0 },
    backendEvidence: { dockerInspect: { status: "captured", running: false, exitCode: 7, oomKilled: false }, vmCounters: { status: "not-applicable" }, network: { status: "unavailable" } },
  };
  if (kind === "identity") envelope.invocationId = "c".repeat(24);
  if (kind === "stop") envelope.workloadStopped = false;
  if (kind === "docker-stop") envelope.backendEvidence.dockerInspect.running = true;
  if (kind === "private") envelope.retentionEligibility.repositoryVisibility = "private";
  fs.writeFileSync(path.join(artifacts, "diagnostics.json"), JSON.stringify(envelope), { mode: 0o600 });
  for (const name of ["stdout.log", "stderr.log", "enclave-session.log"]) fs.writeFileSync(path.join(artifacts, name), name === "stderr.log" ? "public workload exit 7\n" : "", { mode: 0o600 });
  const stdout = path.join(artifacts, "stdout.log");
  if (kind === "hardlink") fs.linkSync(stdout, path.join(root, "alias"));
  if (kind === "symlink") {
    fs.unlinkSync(stdout);
    fs.symlinkSync(path.join(artifacts, "stderr.log"), stdout);
  }
  if (kind === "permissions") fs.chmodSync(stdout, 0o644);
  const result = collector.main(["collect", ...args], options);
  const upload = path.join(root, "export", "101-1", "upload");
  const names = fs.readdirSync(upload).sort();
  const status = fs.readFileSync(path.join(upload, "collection-status.txt"), "utf8");
  if (kind === "nonzero") {
    assert.equal(result, 0);
    assert.equal(JSON.parse(fs.readFileSync(path.join(upload, "diagnostics.json"))).exitCode, 7);
    assert(status.includes("Shared diagnostics envelope: validated"));
    assert(names.includes("stderr.log"));
  } else {
    assert.equal(result, 1);
    assert.deepEqual(names, ["collection-status.txt"]);
    const expected = { identity: "diagnostics-identity", stop: "stop-proof", "docker-stop": "docker-stop-proof", private: "retention-eligibility", hardlink: "file-links", symlink: "source-link", permissions: "file-permissions" }[kind];
    assert(status.includes("failedCheck=" + expected), status);
    assert(status.includes("category="), status);
    assert(!status.includes("public workload exit"), status);
  }
}
for (const kind of ["nonzero", "identity", "stop", "docker-stop", "private", "hardlink", "symlink", "permissions"]) fixture(kind);
