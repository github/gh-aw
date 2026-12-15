#!/usr/bin/env node
// Read-only: recomputes the measured data for the cracktro "Continuous Web Accessibility" slide.
// Usage: node docs/src/cracktro/refresh/continuous-web-accessibility.mjs [END=YYYY-MM-DD] > "$TMPDIR/a11y.json"
// Needs an authenticated `gh`; makes only read queries.
import { execFileSync } from "node:child_process";

import { repo } from "./repo.mjs";
const REPO = repo(); // from context (env, gh, origin)
const END = process.argv[2] || new Date().toISOString().slice(0, 10);
const gh = args => JSON.parse(execFileSync("gh", args, { encoding: "utf8", maxBuffer: 1 << 28 }));

// PRs currently on the slide (FIX in deck/continuous-web-accessibility.js); the script flags additions and removals.
const CURATED = [9784, 12075, 21019, 22463, 22891, 24099, 26660, 27342, 27583, 28618, 28786, 45224, 54748, 73533, 74795, 78010, 83759];
const SITE = /^docs\/(src|public)\/|^docs\/astro\.config/;
const A11Y = /accessib|a11y|wcag|aria-|screen reader|assistive|skip.?link|landmark|touch target|tap target|44\s*px|\bh1\b|heading|alt=|alt text|contrast|forced-colors|focus ring|focus-visible|keyboard/i;

// 1. Daily report issues. The search tokenises the emoji and matches bodies, so filter on the title.
const issues = gh(["issue", "list", "-R", REPO, "--state", "all", "--limit", "1000", "--search", `"Multi-Device" in:title created:<=${END}`, "--json", "number,title,createdAt,state,closedByPullRequestsReferences"])
  .filter(i => /^🔍 Multi-Device Doc/.test(i.title))
  .sort((a, b) => a.createdAt.localeCompare(b.createdAt));

// 2. Merged closing PRs that change the docs site and mention an accessibility term.
const seen = new Set();
const fixes = [];
for (const i of issues)
  for (const r of i.closedByPullRequestsReferences) {
    if (seen.has(r.number)) continue;
    seen.add(r.number);
    const p = gh(["pr", "view", String(r.number), "-R", REPO, "--json", "number,author,mergedAt,title,body,files"]);
    if (!p.mergedAt || !p.files.some(f => SITE.test(f.path))) continue;
    const hit = `${p.title}\n${p.body}`.match(A11Y);
    if (!hit && !CURATED.includes(p.number)) continue;
    fixes.push({ merged: p.mergedAt.slice(0, 10), pr: p.number, issue: i.number, author: p.author.login, title: p.title, term: hit?.[0] ?? null, curated: CURATED.includes(p.number) });
  }
fixes.sort((a, b) => a.merged.localeCompare(b.merged));

// 3. Latest report: its overview line and the Accessibility Findings section.
const last = issues.at(-1);
const body = gh(["issue", "view", String(last.number), "-R", REPO, "--json", "body"]).body;
const section = (body.split(/^#+ .*Accessibility.*$/im)[1] || "").split(/^#+ /m)[0].trim().slice(0, 1500);

const out = {
  snapshot: END,
  reports: issues.length,
  reportWindow: [issues[0]?.createdAt.slice(0, 10), last?.createdAt.slice(0, 10)],
  curatedFound: fixes.filter(f => f.curated).length,
  curatedMissing: CURATED.filter(n => !fixes.some(f => f.pr === n)),
  candidates: fixes.filter(f => !f.curated),
  fixes,
  latest: {
    issue: last?.number,
    created: last?.createdAt.slice(0, 10),
    state: last?.state,
    closedBy: last?.closedByPullRequestsReferences.map(r => r.number),
    overview: (body.match(/(passed|warning|critical)[^\n]*/gi) || []).slice(0, 6),
    accessibility: section,
  },
};
process.stdout.write(JSON.stringify(out, null, 1) + "\n");
