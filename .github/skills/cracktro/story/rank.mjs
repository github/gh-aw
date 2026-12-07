#!/usr/bin/env node
// Cracktro story rank: turns extracted slide records into review signals, validates judged rubric scores, ranks
// slides by storytelling quality and stores the ranks in the slides file. Usage and rubric: ../story-rank.md.
//   node rank.mjs signals --extract extract.json [--out records.json] [--fresh] [--slides FILE] [--deck deck.js]
//   node rank.mjs rank --records records.json [--scores scores.json] [--worst 10] [--all] [--json out.json] [--slides FILE]
//   node rank.mjs store --records records.json --scores scores.json [--date YYYY-MM-DD] [--slides FILE]
// Exit 0 ok, 1 invalid input, 2 tool error.
import { createHash } from "node:crypto";
import { readFileSync, writeFileSync } from "node:fs";
import { parseArgs } from "node:util";
import { fileURLToPath } from "node:url";
import { join } from "node:path";
import { loadLayout } from "../build/layout.js";
import { parseSlides } from "../build/slides.js";
import { CRITERIA, RUBRIC, formatRank, total } from "../build/rank.js";

export { CRITERIA, RUBRIC, total };

const words = t => (t ? String(t).trim().split(/\s+/).filter(Boolean).length : 0);
const tokens = t =>
  new Set(
    String(t)
      .toLowerCase()
      .match(/[a-z0-9]{4,}/g) || []
  );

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
const VERB =
  /\b(is|are|was|were|be|can|cannot|can't|do|does|don't|will|won't|make|makes|turn|turns|keep|keeps|stop|stops|run|runs|ship|ships|land|lands|need|needs|get|gets|find|finds|fix|fixes|meet|meets|beat|beats|cut|cuts|save|saves|let|lets|go|goes|grow|grows|become|becomes|has|have|never|always|\w+ed|\w+ing)\b/i;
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

// Top-level slide blocks of the deck source: the two-space-indented `{` ... `}` sections that build slides. Shared
// top-level helpers outside these blocks (repoWidget, kpi) are not hashed (story-rank.md "Stored ranks").
export function deckBlocks(deck) {
  const blocks = [];
  let start = -1;
  const lines = String(deck).split("\n");
  lines.forEach((line, i) => {
    if (line === "  {") start = i;
    else if (line === "  }" && start >= 0) {
      blocks.push(lines.slice(start, i + 1).join("\n"));
      start = -1;
    }
  });
  return blocks;
}

// The deck block holding a slide's code: the one containing most of its methods' exact source (rank-extract.js), ties
// broken by its kicker text (remade slides share step engines). Slides built by a runtime helper (aw.concept) have
// method source from runtime.js, not deck.js: their block is the one holding the kicker. Null when no single block
// resolves: such a slide's fingerprint cannot see edits to its block, so signals never marks it cached.
export function sourceOf(blocks, probe) {
  if (!probe) return null;
  const { methods, kicker = null } = typeof probe === "object" && !Array.isArray(probe) ? probe : { methods: [probe].flat() };
  const hits = blocks.map(b => methods.filter(m => b.includes(m)).length);
  const best = Math.max(0, ...hits);
  let found = best ? blocks.filter((_, i) => hits[i] === best) : [];
  if (kicker && (found.length > 1 || !best)) found = (best ? found : blocks).filter(b => b.includes(kicker));
  return found.length === 1 ? found[0] : null;
}

// A stored Rank is current while what the judge relied on is unchanged: the slide's code (sourceOf) and its slides-file
// Heading, Notes, Summary, Captions and Visualization. Rendered text is not hashed: animated slides differ between runs.
export function fingerprint(record, code) {
  const seen = {
    heading: record.heading,
    illustrative: record.illustrative,
    summary: record.summary,
    captions: record.captions,
    visualization: record.visualization,
    code: code ?? null,
  };
  return createHash("sha256").update(JSON.stringify(seen)).digest("hex").slice(0, 12);
}

// `fresh` ignores every stored Rank (judge all slides again). A stored Rank is cached only when its fingerprint matches,
// its rubric is the current RUBRIC and the slide's deck block resolved.
export function signals(extract, slides, deck = "", { fresh = false } = {}) {
  const blocks = deckBlocks(deck);
  const byId = new Map(slides.map(s => [s.id, s]));
  const missing = slides.filter(s => !extract.some(r => r.id === s.id)).map(s => s.id);
  const records = extract.map(r => {
    const slide = byId.get(r.id);
    const record = {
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
    const code = sourceOf(blocks, r.source);
    if (r.source && code === null) record.unresolved = true;
    record.fingerprint = fingerprint(record, code);
    record.cached = !fresh && !record.unresolved && !!slide?.rank && slide.rank.fingerprint === record.fingerprint && slide.rank.rubric === RUBRIC;
    return record;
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

// Fresh scores plus the stored Rank of every cached record that was not re-judged (fresh scores win).
export function merge(records, scores, slides) {
  const byId = new Map(slides.map(s => [s.id, s])),
    fresh = new Set(scores.map(s => s.id));
  const stored = records
    .filter(r => r.cached && !fresh.has(r.id) && byId.get(r.id)?.rank)
    .map(r => {
      const { scores, why, fix, ranked } = byId.get(r.id).rank;
      return { id: r.id, scores, why: why ?? "", fix: fix ?? "", cached: ranked };
    });
  return [...scores, ...stored];
}

// Writes (or replaces) the `#### Rank` field, always a section's last field, of each slide in `ranks` (id → Rank).
export function writeRanks(text, ranks) {
  const lines = text.split("\n"),
    out = [];
  let id = null;
  const flush = () => {
    if (!id || !ranks.has(id)) return;
    while (out.length && !out[out.length - 1].trim()) out.pop();
    out.push("", "#### Rank", "", ...formatRank(ranks.get(id)), "");
  };
  let skipping = false,
    fenced = false;
  for (const line of lines) {
    if (/^\s*(```|~~~)/.test(line)) fenced = !fenced;
    const slide = !fenced && /^### .*\{#([^}]*)\}\s*$/.exec(line);
    if (slide || (!fenced && /^## /.test(line))) {
      flush();
      id = slide ? slide[1] : null;
      skipping = false;
    } else if (!fenced && /^#### Rank\s*$/.test(line) && id && ranks.has(id)) {
      skipping = true;
      continue;
    }
    if (!skipping) out.push(line);
  }
  flush();
  if (out[out.length - 1] !== "") out.push("");
  return out.join("\n");
}

export function table(rows) {
  const keys = Object.keys(CRITERIA);
  const head = `| Rank | Slide | Total | ${keys.join(" | ")} | Flags | Why | Stored |\n|---|---|---|${keys.map(() => "---").join("|")}|---|---|---|`;
  const esc = t =>
    String(t ?? "")
      .replace(/\|/g, "&#124;")
      .replace(/\n/g, " ");
  return [head, ...rows.map((r, i) => `| ${i + 1} | \`#${r.id}\` ${esc(r.heading)} | ${r.total} | ${keys.map(k => r.scores[k] ?? "–").join(" | ")} | ${r.flags.join(", ")} | ${esc(r.why)} | ${r.cached ?? ""} |`)].join("\n");
}

const read = f => JSON.parse(readFileSync(f, "utf8"));

export function main(argv = process.argv.slice(2), log = console.log) {
  const [cmd, ...rest] = argv;
  const { values: o } = parseArgs({
    args: rest,
    options: {
      extract: { type: "string" },
      out: { type: "string" },
      records: { type: "string" },
      scores: { type: "string" },
      worst: { type: "string" },
      json: { type: "string" },
      slides: { type: "string" },
      deck: { type: "string" },
      all: { type: "boolean" },
      fresh: { type: "boolean" },
      date: { type: "string" },
    },
  });
  const file = o.slides ?? loadLayout().slides;
  const load = () => parseSlides(readFileSync(file, "utf8"), String(file));
  if (cmd === "signals") {
    if (!o.extract) throw new Error("signals needs --extract FILE");
    const deck = readFileSync(o.deck ?? join(loadLayout().deck, "deck.js"), "utf8");
    const { records, missing } = signals(read(o.extract), load(), deck, { fresh: !!o.fresh });
    const out = JSON.stringify(records, null, 2);
    o.out ? writeFileSync(o.out, out + "\n") : log(out);
    const flagged = records.filter(r => r.flags.length);
    const judge = records.filter(r => r.kind === "slide" && !r.cached).map(r => r.id);
    const unresolved = records.filter(r => r.unresolved).map(r => r.id);
    log(
      `${records.length} records, ${flagged.length} flagged, ${records.filter(r => r.cached).length} with a current stored Rank${o.fresh ? " (--fresh: stored ranks ignored)" : ""}${missing.length ? `; not in the extract: ${missing.join(", ")}` : ""}`
    );
    if (unresolved.length) log(`deck block not found (never cached): ${unresolved.join(", ")}`);
    log(judge.length ? `judge: ${judge.join(", ")}` : "judge: none (every slide has a current stored Rank)");
    return 0;
  }
  if (cmd === "rank" || cmd === "store") {
    if (!o.records || (cmd === "store" && !o.scores)) throw new Error(`${cmd} needs --records FILE${cmd === "store" ? " --scores FILE" : " [--scores FILE]"}`);
    const records = read(o.records),
      fresh = o.scores ? read(o.scores) : [];
    const errors = validate(records, fresh);
    const slides = load();
    const scores = cmd === "rank" ? merge(records, fresh, slides) : fresh;
    if (cmd === "rank") {
      const unscored = records.filter(r => r.kind === "slide" && !scores.some(s => s.id === r.id)).map(r => r.id);
      if (unscored.length) errors.push(`unscored slides (no score and no current stored Rank): ${unscored.join(", ")}`);
    }
    if (errors.length) {
      errors.forEach(e => log(`error: ${e}`));
      return 1;
    }
    if (cmd === "store") {
      const byId = new Map(records.map(r => [r.id, r]));
      const ranked = o.date ?? new Date().toISOString().slice(0, 10);
      if (!/^\d{4}-\d{2}-\d{2}$/.test(ranked)) throw new Error(`--date must be YYYY-MM-DD, got ${ranked}`);
      const known = new Set(slides.map(s => s.id));
      const ranks = new Map(fresh.filter(s => known.has(s.id)).map(s => [s.id, { scores: s.scores, fingerprint: byId.get(s.id).fingerprint, rubric: RUBRIC, ranked, why: s.why, fix: s.fix }]));
      const text = writeRanks(readFileSync(file, "utf8"), ranks);
      parseSlides(text, String(file));
      writeFileSync(file, text);
      log(`stored ${ranks.size} Rank fields in ${file}`);
      return 0;
    }
    const ranked = rank(records, scores);
    const rows = o.worst ? worst(ranked, Number(o.worst)) : o.all ? ranked : ranked.filter(r => r.kind === "slide");
    log(table(rows));
    if (o.json) writeFileSync(o.json, JSON.stringify(rows, null, 2) + "\n");
    return 0;
  }
  log(
    "usage: rank.mjs signals --extract FILE [--out FILE] [--fresh] [--slides FILE] [--deck FILE] | rank --records FILE [--scores FILE] [--worst N] [--all] [--json FILE] [--slides FILE] | store --records FILE --scores FILE [--date YYYY-MM-DD] [--slides FILE]"
  );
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
