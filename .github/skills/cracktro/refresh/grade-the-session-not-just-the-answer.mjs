#!/usr/bin/env node
// Read-only: recomputes the measured data for the cracktro "Grade the session, not just the answer" slide (#the-grader-catalog).
// Usage: node .github/skills/cracktro/refresh/grade-the-session-not-just-the-answer.mjs > "$TMPDIR/gcat.json"
// Reads local files only (no network, no secrets). Exit 1 when the slide's G list drifts from the registry.
import { readFileSync } from "node:fs";
import { execFileSync } from "node:child_process";
import { join } from "node:path";
import vm from "node:vm";

const ROOT = execFileSync("git", ["rev-parse", "--show-toplevel"], { encoding: "utf8" }).trim();
const read = p => readFileSync(join(ROOT, p), "utf8");

// 1. Registry: every built-in grader id.
const registry = Object.keys(JSON.parse(read("actions/setup/js/builtin_graders.json")));

// 2. Defaults: DEFAULT_GRADER_IDS in the runtime (mirrors DefaultGraderIDs in pkg/workflow/graders_config.go).
const defLine = read("actions/setup/js/trace_graders.cjs").match(/const DEFAULT_GRADER_IDS = \[([^\]]*)\]/);
const defaults = [...defLine[1].matchAll(/"([^"]+)"/g)].map(m => m[1]);

// 3. Model calls: the graders spec states graders run without additional model calls.
const noModel = /without additional model calls/.test(read("docs/src/content/docs/specs/graders-specification.md"));

// 4. Slide: evaluate the data block (from "const CATS" to "const Q = [") after the "// The Grader Catalog" marker.
const deck = read("docs/public/cracktro/deck.js");
const start = deck.indexOf("// The Grader Catalog");
const block = deck.slice(deck.indexOf("const CATS = [", start), deck.indexOf("const Q = [", start));
const { CATS, G } = vm.runInNewContext(block + "\n;({ CATS, G })", {}, { timeout: 1000 });
const slide = G.map(g => ({ id: g[0], cat: g[2], prov: g[3], def: !!g[4] }));

const ids = new Set(slide.map(g => g.id));
const reg = new Set(registry);
const missing = registry.filter(id => !ids.has(id)); // new graders the slide must classify
const extra = slide.filter(g => !reg.has(g.id)).map(g => g.id); // graders the registry dropped
const defMismatch = slide.filter(g => g.def !== defaults.includes(g.id)).map(g => g.id);
const byCategory = CATS.map((name, k) => ({ category: name, question: k, graders: slide.filter(g => g.cat === k).length, defaults: slide.filter(g => g.cat === k && g.def).length }));
const byProvenance = {};
for (const g of slide) byProvenance[g.prov] = (byProvenance[g.prov] || 0) + 1;

const out = {
  snapshot: new Date().toISOString().slice(0, 10),
  registry: registry.length,
  slide: slide.length,
  defaults: defaults.length,
  optIn: registry.length - defaults.length,
  callModel: noModel ? 0 : null,
  byCategory,
  byProvenance,
  drift: { missing, extra, defMismatch, noModelClaimFound: noModel },
};
console.log(JSON.stringify(out, null, 2));
process.exit(missing.length || extra.length || defMismatch.length || !noModel ? 1 : 0);
