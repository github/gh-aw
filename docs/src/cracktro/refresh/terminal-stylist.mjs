#!/usr/bin/env node
// Read-only: recomputes the measured data for the cracktro "Terminal Stylist" and "Delight" slides.
// Usage: node docs/src/cracktro/refresh/terminal-stylist.mjs [END=YYYY-MM-DD] [PREFIX="[terminal-stylist] "] [SINCE=2026-11-28] > "$TMPDIR/ts.json"
// Delight: node docs/src/cracktro/refresh/terminal-stylist.mjs END "[delight] " 2026-11-29 > "$TMPDIR/dl.json"
// SINCE is the day the workflow switched from audit discussions to issues; earlier issues under the prefix are ignored.
// Needs an authenticated `gh`; makes only read queries.
import { execFileSync } from "node:child_process";

import { repo } from "./repo.mjs";
const REPO = repo(); // from context (env, gh, origin)
const END = process.argv[2] || new Date().toISOString().slice(0, 10);
const PREFIX = process.argv[3] || "[terminal-stylist] ";
const SINCE = process.argv[4] || "2026-11-28";
const gh = args => JSON.parse(execFileSync("gh", args, { encoding: "utf8", maxBuffer: 1 << 28 }));
const DAY = 864e5;
const median = a => {
  const s = [...a].sort((x, y) => x - y);
  return s.length ? (s.length % 2 ? s[(s.length - 1) / 2] : (s[s.length / 2 - 1] + s[s.length / 2]) / 2) : null;
};

// 1. Report issues. The search also matches bodies and other titles, so filter on the exact title prefix.
const issues = gh([
  "issue",
  "list",
  "-R",
  REPO,
  "--state",
  "all",
  "--limit",
  "1000",
  "--search",
  `"${PREFIX.trim()}" in:title created:<=${END}`,
  "--json",
  "number,title,createdAt,closedAt,state,stateReason,assignees,closedByPullRequestsReferences",
])
  .filter(i => i.title.startsWith(PREFIX) && i.createdAt.slice(0, 10) >= SINCE)
  .sort((a, b) => a.createdAt.localeCompare(b.createdAt));

// 2. Closing pull requests. Copilot coding-agent PRs are authored by app/copilot-swe-agent or, more recently, by the gh-aw bot on a copilot/ head branch.
const prCache = new Map();
const pr = n => {
  if (!prCache.has(n)) prCache.set(n, gh(["pr", "view", String(n), "-R", REPO, "--json", "number,author,mergedAt,title,headRefName,additions,deletions,changedFiles"]));
  return prCache.get(n);
};
const byCopilot = p => p.author.login === "app/copilot-swe-agent" || p.headRefName.startsWith("copilot/");

const first = Date.parse(issues[0].createdAt.slice(0, 10) + "T00:00:00Z");
const REPORTS = [];
const detail = [];
const hours = [];
let copilotAssigned = 0;
for (const i of issues) {
  const day = Math.round((Date.parse(i.createdAt.slice(0, 10) + "T00:00:00Z") - first) / DAY);
  const merged = i.closedByPullRequestsReferences.map(r => pr(r.number)).filter(p => p.mergedAt);
  if (i.assignees.some(a => a.login === "Copilot")) copilotAssigned++;
  let c = "x";
  if (merged.length) {
    c = "f";
    hours.push((Math.min(...merged.map(p => Date.parse(p.mergedAt))) - Date.parse(i.createdAt)) / 36e5);
  } else if (i.state === "OPEN") c = "open";
  REPORTS.push([day, c]);
  detail.push([day, c, i.number, i.stateReason, merged.map(p => `${p.number} ${byCopilot(p) ? "copilot" : p.author.login} +${p.additions}-${p.deletions} ${p.changedFiles}f ${p.title}`)]);
}
// 3. Earlier audit reports posted as discussions under the same title prefix.
const discussions = [];
for (let after = null; ;) {
  const page = gh([
    "api",
    "graphql",
    "-f",
    `query=query($q:String!,$a:String){search(query:$q,type:DISCUSSION,first:100,after:$a){pageInfo{hasNextPage endCursor} nodes{... on Discussion{title createdAt}}}}`,
    "-f",
    `q=repo:${REPO} in:title "${PREFIX.trim()}" created:<=${END}`,
    ...(after ? ["-f", `a=${after}`] : []),
  ]).data.search;
  discussions.push(...page.nodes.filter(d => d.title.startsWith(PREFIX)));
  if (!page.pageInfo.hasNextPage) break;
  after = page.pageInfo.endCursor;
}
discussions.sort((a, b) => a.createdAt.localeCompare(b.createdAt));

const fixPrs = [...prCache.values()].filter(p => p.mergedAt);
const out = {
  snapshot: END,
  prefix: PREFIX,
  since: SINCE,
  discussions: discussions.length,
  discussionWindow: discussions.length ? [discussions[0].createdAt.slice(0, 10), discussions.at(-1).createdAt.slice(0, 10)] : null,
  window: [issues[0].createdAt.slice(0, 10), issues.at(-1).createdAt.slice(0, 10)],
  days: REPORTS.at(-1)[0],
  reports: issues.length,
  copilotAssigned,
  fixed: REPORTS.filter(r => r[1] === "f").length,
  noMergedPr: REPORTS.filter(r => r[1] === "x").length,
  notPlanned: issues.filter((i, k) => REPORTS[k][1] === "x" && i.stateReason === "NOT_PLANNED").length,
  open: REPORTS.filter(r => r[1] === "open").length,
  mergedPrs: fixPrs.length,
  copilotPrs: fixPrs.filter(byCopilot).length,
  additions: fixPrs.reduce((s, p) => s + p.additions, 0),
  deletions: fixPrs.reduce((s, p) => s + p.deletions, 0),
  filesTouched: fixPrs.reduce((s, p) => s + p.changedFiles, 0),
  medianHoursToMerge: Math.round(median(hours) * 10) / 10,
  REPORTS,
  detail,
};
process.stdout.write(JSON.stringify(out, null, 1) + "\n");
