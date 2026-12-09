const { spawnSync } = require("node:child_process");
const fs = require("node:fs");
const path = require("node:path");

const MAX_AGE_MS = 24 * 60 * 60 * 1000;
const SOURCES = ["code-scanning", "secret-scanning"];

function collectScan(source, repo, { run = spawnSync, now = () => new Date() } = {}) {
  const endpoint = `repos/${repo}/${source}/alerts?state=open`;
  const options = {
    encoding: "utf8",
    stdio: ["ignore", "pipe", "pipe"],
    timeout: 120000,
    maxBuffer: 32 * 1024 * 1024,
  };
  // Use the same credential as collection, suppressing the body even on failure.
  const probe = run("gh", ["api", "--include", "--silent", `${endpoint}&per_page=1`], options);
  const matches = [...(probe.stdout || "").matchAll(/^HTTP\/\S+ ([1-5]\d{2})(?:\s|$)/gm)];
  const httpStatus = matches.length ? Number(matches.at(-1)[1]) : null;
  const readable = !probe.error && probe.status === 0 && httpStatus === 200;
  const diagnostics = {
    http_status: httpStatus,
    availability: readable ? "available" : "unknown",
    credential_read_access: readable ? "verified" : [401, 403].includes(httpStatus) ? "denied" : "unknown",
  };
  const evidence = { source, status: "unavailable", checked_at: now().toISOString(), observed_at: null, diagnostics };
  // A denial is not proof that scanning is disabled. Do not retry denied reads.
  if (!readable) return evidence;
  const result = run("gh", ["api", "--paginate", "--slurp", `${endpoint}&per_page=100`], options);
  evidence.checked_at = now().toISOString();
  // Never persist API bodies or errors: secret-scanning responses can contain credentials.
  if (result.error || result.status !== 0) {
    if (result.stdout?.length) evidence.status = "partial";
    return evidence;
  }
  try {
    const pages = JSON.parse(result.stdout);
    if (!Array.isArray(pages) || pages.length === 0 || !pages.every(Array.isArray)) {
      evidence.status = "malformed";
      return evidence;
    }
    const alerts = pages.flat();
    const numbers = alerts.map(alert => alert?.number);
    if (
      pages.slice(0, -1).some(page => page.length !== 100) ||
      pages.some(page => page.length > 100) ||
      alerts.some(alert => !Number.isSafeInteger(alert?.number) || alert.number < 1 || alert.state !== "open") ||
      new Set(numbers).size !== numbers.length
    ) {
      evidence.status = "partial";
      return evidence;
    }
    return { ...evidence, status: "available", observed_at: evidence.checked_at, count: alerts.length, alert_numbers: numbers };
  } catch {
    return { ...evidence, status: "malformed" };
  }
}

function assessScans(evidence, now = new Date()) {
  const sources = SOURCES.map(source => {
    const entry = evidence.find(item => item.source === source);
    const age = now.getTime() - Date.parse(entry?.observed_at);
    if (entry?.status === "available" && Number.isFinite(age) && age >= 0 && age <= MAX_AGE_MS && Number.isSafeInteger(entry.count) && entry.count >= 0 && Array.isArray(entry.alert_numbers) && entry.alert_numbers.length === entry.count) {
      return entry;
    }
    const status = entry?.status === "available" ? "stale" : entry?.status || "unavailable";
    return { source, status, checked_at: entry?.checked_at || null, observed_at: entry?.observed_at || null, ...(entry?.diagnostics ? { diagnostics: entry.diagnostics } : {}) };
  });
  return {
    status: sources.every(source => source.status === "available") ? "complete" : "incomplete",
    max_age_hours: 24,
    sources,
  };
}

function writeScanEvidence(evidence, runnerTemp) {
  if (!runnerTemp || !path.isAbsolute(runnerTemp)) throw new Error("RUNNER_TEMP must be an absolute path");
  const root = path.join(runnerTemp, "gh-aw");
  fs.mkdirSync(root, { recursive: true });
  const dir = fs.mkdtempSync(path.join(root, "uk-ai-scan-evidence-"));
  const options = { flag: "wx", mode: 0o600 };
  for (const source of evidence.sources) {
    fs.writeFileSync(path.join(dir, `open-${source.source}-alerts.json`), `${JSON.stringify(source, null, 2)}\n`, options);
  }
  fs.writeFileSync(path.join(dir, "scan-evidence.json"), `${JSON.stringify(evidence, null, 2)}\n`, options);
  return dir;
}

function main() {
  const repo = process.env.GITHUB_REPOSITORY;
  if (!/^[\w.-]+\/[\w.-]+$/.test(repo || "")) throw new Error("GITHUB_REPOSITORY must be owner/repo");
  const evidence = assessScans(SOURCES.map(source => collectScan(source, repo)));
  process.stdout.write(`${writeScanEvidence(evidence, process.env.RUNNER_TEMP)}\n`);
}

module.exports = { collectScan, assessScans, writeScanEvidence };
if (require.main === module) main();
