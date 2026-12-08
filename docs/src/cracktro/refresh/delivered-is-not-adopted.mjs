#!/usr/bin/env node
// Read-only: recompute the "Delivered is not adopted" cracktro slide from the Metrics Collector's retained lifecycle data.
// Needs `gh auth login`. Usage: node delivered-is-not-adopted.mjs
// Reads metrics/lifecycle.json (memory/meta-orchestrators) and lifecycle.jsonl (memory/output-lifecycle) and prints one JSON object.
import { execFileSync } from "node:child_process";
import { repo } from "../../../../.github/skills/cracktro/refresh/repo.mjs";

const REPO = repo();
const raw = (path, ref) =>
  execFileSync("gh", ["api", `repos/${REPO}/contents/${path}?ref=${ref}`, "-H", "Accept: application/vnd.github.raw"], {
    encoding: "utf8",
    maxBuffer: 64 << 20,
  });

const fleet = JSON.parse(raw("metrics/lifecycle.json", "memory/meta-orchestrators"));
const rows = raw("lifecycle.jsonl", "memory/output-lifecycle")
  .trim()
  .split("\n")
  .map(l => JSON.parse(l).lifecycle);

// The collector's fleet buckets (countRecord in actions/setup/js/collect_lifecycle.cjs), recomputed per item:
// coverage first, so any record without available coverage is unknown whatever its state; acceptance must be verified.
const bucket = r => {
  const a = r.adoption || {};
  if (a.coverage !== "available") return "unknown";
  if (a.state === "accepted") {
    if (a.acceptance_kind === "explicit_human" && a.human_verified) return "accepted_human";
    if (a.acceptance_kind === "automation" && !a.human_verified) return "accepted_automation";
    if (a.acceptance_kind === "fallback_delivery" && !a.human_verified) return "accepted_delivery_fallback";
    return "invalid";
  }
  return ["rejected", "pending", "lifecycle", "not_applicable", "unknown"].includes(a.state) ? a.state : "invalid";
};
const recount = {};
let first = "",
  last = "";
for (const r of rows) {
  const b = bucket(r);
  recount[b] = (recount[b] || 0) + 1;
  const d = r.delivery?.at || "";
  if (d && (!first || d < first)) first = d;
  if (d > last) last = d;
}
const t = fleet.totals;
const mismatch = Object.keys(recount).filter(k => recount[k] !== t[k]);
if (rows.length !== t.delivered || mismatch.length) process.stderr.write(`warning: ledger and fleet totals differ (${rows.length} rows; ${mismatch.join(", ")})\n`);

const prs = rows.filter(r => r.type === "create_pull_request");
const issues = rows.filter(r => r.type === "create_issue");
const human = list => list.filter(r => bucket(r) === "accepted_human").length;

console.log(
  JSON.stringify(
    {
      repository: fleet.repository,
      snapshot: fleet.observed_at,
      coverage: fleet.coverage,
      discovery_complete: fleet.discovery_complete,
      unavailable_runs: fleet.unavailable_runs,
      deferred: fleet.deferred,
      errors: fleet.errors,
      window: { first, last, rows: rows.length },
      totals: t,
      // the slide's seven rows, top to bottom
      slide: {
        human: t.accepted_human,
        bot: [t.accepted_automation, t.lifecycle],
        delivery: t.accepted_delivery_fallback,
        na: t.not_applicable,
        pending: t.pending,
        unknown: t.unknown,
        rejected: t.rejected,
      },
      pull_requests: { delivered: prs.length, accepted_human: human(prs) },
      issues: { delivered: issues.length, accepted_human: human(issues) },
    },
    null,
    2
  )
);
