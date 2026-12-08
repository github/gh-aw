#!/usr/bin/env node
// Read-only: recompute the "Instrument · Debug · Repeat" slide data: the go-logger `[log] ` PR cohort and the
// pkg/ file grid (logger declared, recognised by the manifest predicate, touched by a cohort PR).
// Usage: node instrument-debug-repeat.mjs [FROM=2026-10-20] [TO=today]   (run from the checkout root; needs gh)
import { execFileSync } from "node:child_process";
import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { repo } from "./repo.mjs";
const [FROM = "2026-10-20", TO = new Date().toISOString().slice(0, 10)] = process.argv.slice(2);
const REPO = repo();
const gh = args => JSON.parse(execFileSync("gh", args, { encoding: "utf8", maxBuffer: 1 << 28 }));

// Cohort: literal "[log] " title prefix plus the go-logger footer; any other PR fails the run.
const nums = execFileSync("gh", ["api", "-X", "GET", "search/issues", "--paginate", "-f", `q=repo:${REPO} "[log]" in:title created:${FROM}..${TO} is:pr`, "--jq", '.items[]|select(.title|startswith("[log] "))|.number'], { encoding: "utf8" })
  .split("\n")
  .filter(Boolean)
  .map(Number);
const prs = nums.map(n => {
  const p = gh(["api", `repos/${REPO}/pulls/${n}`]);
  if (!/gh-aw-workflow-id: go-logger/.test(p.body || "")) throw new Error(`#${n} lacks the go-logger footer`);
  const files = execFileSync("gh", ["api", "--paginate", `repos/${REPO}/pulls/${n}/files`, "--jq", ".[].filename"], { encoding: "utf8" })
    .split("\n")
    .filter(Boolean);
  return { n, created: p.created_at, merged: p.merged, mergedAt: p.merged_at, files, additions: p.additions };
});
prs.sort((a, b) => a.created.localeCompare(b.created));
const touched = new Set(prs.flatMap(p => p.files));
const latest = prs.filter(p => p.merged).at(-1);
const diff = latest ? execFileSync("gh", ["pr", "diff", String(latest.n), "-R", REPO], { encoding: "utf8", maxBuffer: 1 << 28 }) : "";

// Grid: every non-test Go file under pkg/, path-sorted, grouped by top-level package.
const walk = d => readdirSync(d, { withFileTypes: true }).flatMap(e => (e.isDirectory() ? walk(join(d, e.name)) : [join(d, e.name)]));
const files = walk("pkg")
  .filter(f => f.endsWith(".go") && !f.endsWith("_test.go"))
  .sort();
// a: no logger.New; b: declares one under another name; c: the literal the manifest greps for. Upper case: a cohort PR touched it.
const code = f => {
  const s = readFileSync(f, "utf8");
  const c = s.includes("var log = logger.New") ? "c" : s.includes("logger.New") ? "b" : "a";
  return touched.has(f) ? c.toUpperCase() : c;
};
const BIG = ["workflow", "cli", "linters"];
const sec = f => (BIG.includes(f.split("/")[1]) ? f.split("/")[1] : "other");
const order = [...BIG, "other"];
const dir = f =>
  f
    .split("/")
    .slice(1, -1)
    .join("/")
    .replace(/\/testdata\/.*/, "/testdata");
const sorted = order.flatMap(s => files.filter(f => sec(f) === s).sort((a, b) => dir(a).localeCompare(dir(b)) || a.localeCompare(b)));
const codes = sorted.map(code).join("");
const dirs = [];
for (const f of sorted) {
  const d = dir(f);
  if (dirs.at(-1)?.[0] === d) dirs.at(-1)[1]++;
  else dirs.push([d, 1]);
}
const lc = codes.toLowerCase();
const count = ch => [...lc].filter(c => ch.includes(c)).length;
console.log(
  JSON.stringify(
    {
      window: [FROM, TO],
      snapshot: new Date().toISOString().slice(0, 10),
      opened: prs.length,
      merged: prs.filter(p => p.merged).length,
      touches: prs.reduce((s, p) => s + p.files.length, 0),
      uniqueFiles: touched.size,
      additions: prs.reduce((s, p) => s + p.additions, 0),
      sessions: prs.map(p => [p.created.slice(0, 10), p.merged ? 1 : 0, p.files.length]),
      latest: latest && {
        mergedAt: latest.mergedAt,
        files: latest.files,
        additions: latest.additions,
        logCalls: (diff.match(/^\+.*\.Printf\(/gm) || []).length,
        namespaces: [...diff.matchAll(/^\+var \w+ = logger\.New\("([^"]+)"\)/gm)].map(m => m[1]),
      },
      grid: {
        files: files.length,
        declared: count("bc"),
        fixtures: files.filter(f => f.includes("/testdata/")).length,
        recognised: count("c"),
        flagged: count("ab"),
        misread: count("b"),
        latest: (latest?.files || []).map(f => sorted.indexOf(f)).filter(i => i >= 0),
        sections: order.map(s => [s, sorted.filter(f => sec(f) === s).length]),
        codes,
        // Runs of [directory relative to its section ("" = the section root), file count], in grid order.
        dirs: dirs.map(([d, n]) => `${BIG.includes(d.split("/")[0]) ? d.split("/").slice(1).join("/") : d}:${n}`).join(","),
      },
    },
    null,
    0
  )
);
