#!/usr/bin/env node
// Cracktro story rank: turns extracted slide records into review signals, validates judged rubric scores and
// ranks slides by storytelling quality. Usage and rubric: ../story-rank.md.
//   node rank.mjs signals --extract extract.json [--out records.json]
//   node rank.mjs rank --records records.json --scores scores.json [--worst 10] [--json out.json]
// Exit 0 ok, 1 invalid input, 2 tool error.
import { readFileSync, writeFileSync } from "node:fs";
import { parseArgs } from "node:util";
import { fileURLToPath } from "node:url";
import { loadSlides } from "../build/slides.js";

// Rubric criteria, 0–3 each (story-rank.md). `evidence` may be null when the slide states no number or claim.
export const CRITERIA = {
  thesis: { weight: 2, nullable: false },
  arc: { weight: 2, nullable: false },
  focus: { weight: 1.5, nullable: false },
  encoding: { weight: 2, nullable: false },
  evidence: { weight: 1.5, nullable: true },
  voice: { weight: 1, nullable: false },
  memorability: { weight: 1, nullable: false },
};

const words = t => (t ? String(t).trim().split(/\s+/).filter(Boolean).length : 0);
const tokens = t => new Set(String(t).toLowerCase().match(/[a-z0-9]{4,}/g) || []);

// Share of the caption vocabulary already printed on the slide: high means the voice reads the slide aloud.
export function overlap(captions, slideText) {
  const c = tokens(captions.join(" ")),
    s = tokens(slideText);
  if (!c.size) return 0;
  let n = 0;
  for (const w of c) if (s.has(w)) n++;
  return Math.round((n / c.size) * 100) / 100;
}

// A topic label ("Cost controls") rather than an action title ("Budgets stop runaway runs"): short, verbless.
const VERB = /\b(is|are|was|were|be|can|cannot|can't|do|does|don't|will|won't|make|makes|turn|turns|keep|keeps|stop|stops|run|runs|ship|ships|land|lands|need|needs|get|gets|find|finds|fix|fixes|meet|meets|beat|beats|cut|cuts|save|saves|let|lets|go|goes|grow|grows|become|becomes|has|have|never|always|\w+ed|\w+ing)\b/i;
export function topicLabel(heading) {
  const h = String(heading || "").trim();
  return words(h) <= 4 && !VERB.test(h.replace(/\b(Actions|Workflows|Agents|Agentic|GitHub|Ops|Tools|Outputs|Skills)\b/g, ""));
}

// Deterministic flags a judge must look at; they never score by themselves.
export function flags(r, slide) {
  const f = [];
  if (!r.header && r.id !== "github-agentic-workflows") {
    if (topicLabel(r.heading)) f.push("topic-title");
    if (r.steps === 0 && !r.animated) f.push("static");
    if (r.words.last > 170) f.push("text-heavy");
    if (r.marks.list >= 6 && r.marks.svg < 40 && r.marks.canvas === 0) f.push("bullet-list");
    if (r.numbers.length >= 3 && !r.evidence && !r.labelIllustrative && !r.notesIllustrative) f.push("unlabelled-numbers");
    if (r.notesIllustrative && !r.labelIllustrative && r.numbers.length >= 3) f.push("illustrative-label-hidden");
    if (slide && overlap(slide.captions, r.text.last) > 0.6) f.push("captions-read-slide");
    if (slide && !slide.visualization && (r.numbers.length >= 3 || r.marks.canvas > 0)) f.push("unclassified-visual");
  }
  return f;
}

export function signals(extract, slides) {
  const byId = new Map(slides.map(s => [s.id, s]));
  const missing = slides.filter(s => !extract.some(r => r.id === s.id)).map(s => s.id);
  const records = extract.map(r => {
    const slide = byId.get(r.id);
    return {
      id: r.id,
      heading: r.heading,
      band: r.group,
      kind: r.header ? "header" : r.id === slides[0]?.id ? "title" : "slide",
      steps: r.steps,
      animated: r.animated,
      evidence: r.evidence,
      illustrative: !!(slide?.illustrative || r.notesIllustrative),
      frozen: !!slide?.frozen,
      words: r.words,
      marks: r.marks,
      numbers: r.numbers,
      captionOverlap: slide ? overlap(slide.captions, r.text.last) : null,
      flags: flags(r, slide),
      summary: slide?.summary ?? null,
      captions: slide?.captions ?? [],
      visualization: slide?.visualization ?? null,
      text: r.text,
    };
  });
  return { records, missing };
}

// Validates judged scores against the records; returns errors (empty when valid).
export function validate(records, scores) {
  const errors = [],
    ids = new Set(records.map(r => r.id)),
    seen = new Set();
  for (const s of scores) {
    if (!ids.has(s.id)) errors.push(`${s.id}: unknown slide id`);
    if (seen.has(s.id)) errors.push(`${s.id}: scored twice`);
    seen.add(s.id);
    for (const [k, c] of Object.entries(CRITERIA)) {
      const v = s.scores?.[k];
      if (v === null && c.nullable) continue;
      if (!Number.isInteger(v) || v < 0 || v > 3) errors.push(`${s.id}: ${k} must be an integer 0–3${c.nullable ? " or null" : ""}, got ${JSON.stringify(v)}`);
    }
    for (const k of Object.keys(s.scores || {})) if (!(k in CRITERIA)) errors.push(`${s.id}: unknown criterion ${k}`);
    if (Object.values(s.scores || {}).some(v => v !== null && v <= 1) && !String(s.why || "").trim()) errors.push(`${s.id}: a score of 0 or 1 needs a "why"`);
  }
  return errors;
}

// Weighted 0–100 score; null criteria leave the denominator.
export function total(scores) {
  let got = 0,
    max = 0;
  for (const [k, c] of Object.entries(CRITERIA)) {
    const v = scores[k];
    if (v === null || v === undefined) continue;
    got += v * c.weight;
    max += 3 * c.weight;
  }
  return max ? Math.round((got / max) * 1000) / 10 : 0;
}

// Ascending by total (worst first); ties: lower thesis + arc, then more flags, then id.
export function rank(records, scores) {
  const byId = new Map(records.map(r => [r.id, r]));
  return scores
    .map(s => ({ ...s, total: total(s.scores), kind: byId.get(s.id)?.kind ?? "slide", heading: byId.get(s.id)?.heading ?? "", frozen: !!byId.get(s.id)?.frozen, flags: byId.get(s.id)?.flags ?? [] }))
    .sort((a, b) => a.total - b.total || a.scores.thesis + a.scores.arc - (b.scores.thesis + b.scores.arc) || b.flags.length - a.flags.length || a.id.localeCompare(b.id));
}

// Remake candidates: slides only, never headers, the title or frozen slides.
export function worst(ranked, n) {
  return ranked.filter(r => r.kind === "slide" && !r.frozen).slice(0, n);
}

export function table(rows) {
  const keys = Object.keys(CRITERIA);
  const head = `| Rank | Slide | Total | ${keys.join(" | ")} | Flags | Why |\n|---|---|---|${keys.map(() => "---").join("|")}|---|---|`;
  const esc = t => String(t ?? "").replace(/\|/g, "&#124;").replace(/\n/g, " ");
  return [head, ...rows.map((r, i) => `| ${i + 1} | \`#${r.id}\` ${esc(r.heading)} | ${r.total} | ${keys.map(k => r.scores[k] ?? "–").join(" | ")} | ${r.flags.join(", ")} | ${esc(r.why)} |`)].join("\n");
}

const read = f => JSON.parse(readFileSync(f, "utf8"));

export function main(argv = process.argv.slice(2), log = console.log) {
  const [cmd, ...rest] = argv;
  const { values: o } = parseArgs({
    args: rest,
    options: { extract: { type: "string" }, out: { type: "string" }, records: { type: "string" }, scores: { type: "string" }, worst: { type: "string" }, json: { type: "string" }, slides: { type: "string" }, all: { type: "boolean" } },
  });
  if (cmd === "signals") {
    if (!o.extract) throw new Error("signals needs --extract FILE");
    const { records, missing } = signals(read(o.extract), o.slides ? loadSlides(o.slides) : loadSlides());
    const out = JSON.stringify(records, null, 2);
    o.out ? writeFileSync(o.out, out + "\n") : log(out);
    const flagged = records.filter(r => r.flags.length);
    log(`${records.length} records, ${flagged.length} flagged${missing.length ? `; not in the extract: ${missing.join(", ")}` : ""}`);
    return 0;
  }
  if (cmd === "rank") {
    if (!o.records || !o.scores) throw new Error("rank needs --records FILE --scores FILE");
    const records = read(o.records),
      scores = read(o.scores);
    const errors = validate(records, scores);
    const unscored = records.filter(r => r.kind === "slide" && !scores.some(s => s.id === r.id)).map(r => r.id);
    if (unscored.length) errors.push(`unscored slides: ${unscored.join(", ")}`);
    if (errors.length) {
      errors.forEach(e => log(`error: ${e}`));
      return 1;
    }
    const ranked = rank(records, scores);
    const rows = o.worst ? worst(ranked, Number(o.worst)) : o.all ? ranked : ranked.filter(r => r.kind === "slide");
    log(table(rows));
    if (o.json) writeFileSync(o.json, JSON.stringify(rows, null, 2) + "\n");
    return 0;
  }
  log("usage: rank.mjs signals --extract FILE [--out FILE] [--slides FILE] | rank --records FILE --scores FILE [--worst N] [--all] [--json FILE]");
  return cmd ? 1 : 0;
}

if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) {
  try {
    process.exitCode = main();
  } catch (e) {
    console.error(`story rank: ${e.message}`);
    process.exitCode = 2;
  }
}
