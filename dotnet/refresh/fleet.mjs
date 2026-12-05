// Classifies every AW in data/inventory.json into a deck cluster and writes the compact FLEET table into
// ../docs/public/cracktro/dotnet/deck.js between the @fleet-begin / @fleet-end markers.
// Usage from dotnet/: node refresh/fleet.mjs
import fs from "node:fs";
const inv = JSON.parse(fs.readFileSync("data/inventory.json", "utf8"));
const RULES = [
  ["ci", /build-failure|^ci-|failure-observer|quarantine|flaky-test-detector|ci-quality|code-radiator|postmortem/],
  ["fix", /fix|leak|monster|repo-assist|autopilot|refactoring|skill-runner|dreaming|corpus-scanner|api-diff-worker|otel/],
  ["review", /review|docs-check|community-pr|security-scan|malicious-scan|artifact-audit|quality-review|parallel-safety|evaluate-tests/],
  ["triage", /triage|labeler|duplicate|trace-regression|repro|investigate|tactics|attention|stale-reference|closed-issue|state-machine|labelops-pr-maintenance|shepherd/],
  ["upkeep", /./],
];
const cluster = id => RULES.find(([, re]) => re.test(id))[0];
const repos = inv.repos
  .map(r => ({
    r: r.repo.replace(/^dotnet\//, ""),
    prs: r.prs, iss: r.issues, mrg: r.mergedPrs,
    aws: r.aws.map(a => [a.id.replace(/\.agent$/, ""), cluster(a.id), a.runs.total, a.triggers.join(" "), a.safe.join(" "), a.runs.done, a.runs.ok, a.runs.skip]),
  }))
  .sort((a, b) => b.aws.reduce((s, x) => s + x[2], 0) - a.aws.reduce((s, x) => s + x[2], 0));
const FLEET = { snapshot: inv.snapshot, since: inv.since, repos };
const all = repos.flatMap(r => r.aws);
const sum = (k) => all.reduce((s, x) => s + x[k], 0);
const by = {};
for (const a of all) by[a[1]] = (by[a[1]] || 0) + 1;
console.log({ aws: all.length, repos: repos.length, active: all.filter(a => a[2] > 0).length, runs: sum(2), capped: all.filter(a => a[2] >= 2500).length, done: sum(5), ok: sum(6), skip: sum(7), by,
  prs: repos.reduce((s, r) => s + r.prs, 0), iss: repos.reduce((s, r) => s + r.iss, 0), mrg: repos.reduce((s, r) => s + r.mrg, 0) });
const deck = "../docs/public/cracktro/dotnet/deck.js";
const src = fs.readFileSync(deck, "utf8");
const re = /(\/\/ @fleet-begin\n)[\s\S]*?(\n\s*\/\/ @fleet-end)/;
if (!re.test(src)) throw new Error("fleet markers missing");
fs.writeFileSync(deck, src.replace(re, `$1  const FLEET = ${JSON.stringify(FLEET)};$2`));
