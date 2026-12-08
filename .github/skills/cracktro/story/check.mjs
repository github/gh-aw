#!/usr/bin/env node
// Validates cracktro story dossiers (storytelling.md) and the deck-wide story inventory.
// Usage: node .github/skills/cracktro/story/check.mjs [--inventory] [--slides FILE] [--tours FILE] [--mode MODE] [--json] [dir-or-file ...];
// include deck.json for deck-wide checks. Defaults to the refresh/ folder next to the layout's `slides` file, where shipped slides keep a ```json story block.
//   --inventory      print the dossier inventory table, then the visualization inventory of the slides file
//   --visuals        print only the visualization inventory (no dossiers are loaded)
//   --slides FILE    slides file for the visualization inventory (default: the layout's `slides`)
//   --tours FILE     JSON { "<tour>": ["slide-id", ...] } (export: CracktroDeck.deck().tourSlides(name) per tours() entry)
//   --mode MODE      analytical, editorial or experimental (default: the layout's `visualization`, else editorial)
//   --json           print the visualization inventory as JSON instead of Markdown; stdout holds only that JSON
//                    (the dossier table and summary go to stderr)
// Visualization inventory warnings print as "warning: visual: ..." and never fail the run.
import { existsSync, readFileSync, readdirSync, statSync } from "node:fs";
import { basename, dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { loadLayout } from "../build/layout.js";
import { loadSlides } from "../build/slides.js";
import {
  ANALYTICAL_INTENTS,
  NARRATIVE_PATTERNS,
  TECHNIQUES as VISUAL_TECHNIQUES,
  VISUAL_SCORES,
  VISUALIZATION_MODES,
  renderVisualInventory,
  visualInventory,
  vocabularyError,
} from "../build/visualization.js";

export { ANALYTICAL_INTENTS, NARRATIVE_PATTERNS, VISUAL_TECHNIQUES, VISUAL_SCORES, VISUALIZATION_MODES };
export { ANIMATIONS, COMPOSITIONS, DEVICES, SLIDE_TYPES } from "../build/visualization.js";

export const PATTERNS = ["transformation", "accumulation", "discovery", "struggle", "breakthrough", "prevention", "evolution", "irony", "trade-off", "unfinished"];
export const STRUCTURES = ["aristotelian", "reversal", "recognition", "tension", "labov", "in-medias-res", "nonlinear", "parallel"];
export const TECHNIQUES = ["extended-metaphor", "personification", "juxtaposition", "foreshadowing", "motif", "callback", "defamiliarization", "irony", "metonymy", "specificity"];
export const LEVELS = ["mechanism", "context", "activity", "outcome", "impact"];
export const MECHANICS = ["composition", "typography", "animation", "transition", "visualization", "interaction", "revelation", "pacing", "evidence", "audio"];
export const CONCEPT_SCORES = ["intent", "mapping", "evidence", "surprise", "comprehension", "originality", "feasibility"];
export const REVIEW_SCORES = ["intent", "mechanism", "grounding", "significance", "metaphor", "delight", "visual", "originality", "honesty", "coherence"];
const CAUSAL = /\b(because|caus(?:ed|es|ing)|prevent(?:ed|s)|led to|leads to|thanks to|saved|resulted in|due to|therefore|drove)\b/i;
// Match causal uses of common connectors without treating date-based "since" or "once per" as causal.
const IMPLIED_CAUSAL = [
  /\b(?:more|less|fewer|higher|lower|increased|decreased|rose|fell|improved|worsened|grew|shrank)\b.{0,80}\bas\b/i,
  /\bsince\s+(?!\d{1,4}\b|(?:jan(?:uary)?|feb(?:ruary)?|mar(?:ch)?|apr(?:il)?|may|jun(?:e)?|jul(?:y)?|aug(?:ust)?|sep(?:tember)?|oct(?:ober)?|nov(?:ember)?|dec(?:ember)?)\b)/i,
  /\bso\s+(?=(?:more|less|fewer|higher|lower|increased|decreased|rose|fell|improved|worsened|grew|shrank)\b)/i,
  /\bonce\b(?!\s+per\b)(?=.{0,100}\b(?:then|,|so|more|less|fewer|higher|lower|increased|decreased|rose|fell|improved|worsened|grew|shrank)\b)/i,
];
const causal = text => CAUSAL.test(text) || IMPLIED_CAUSAL.some(pattern => pattern.test(text));
const STARS = [5, 7, 9, 11];
// Layout vocabulary: slide-patterns.md "## Archetypes" headings, the two house styles, or "custom".
export const ARCHETYPES = (() => {
  const md = readFileSync(fileURLToPath(new URL("../slide-patterns.md", import.meta.url)), "utf8");
  const section = md.split(/^## Archetypes\s*$/m)[1]?.split(/^## /m)[0] ?? "";
  return [...section.matchAll(/^### (.+)$/gm)].map(m => m[1].trim()).concat(["Concept manifesto", "Guide board", "custom"]);
})();
export const archetypeOf = layout => ARCHETYPES.find(a => norm(layout) === norm(a) || norm(layout).startsWith(`${norm(a)}:`)) ?? null;
// Pattern compared for band diversity: the archetype, or "custom: <name>" for custom layouts, so custom slides cannot bypass the check.
export const patternOf = layout => {
  const a = archetypeOf(layout);
  if (a !== "custom") return a;
  const name = String(layout).replace(/^\s*custom\s*:?/i, "").trim();
  return name ? `custom: ${name}` : null;
};

const str = v => typeof v === "string" && v.trim().length > 0;
const arr = v => Array.isArray(v) && v.length > 0;
const norm = v =>
  String(v ?? "")
    .trim()
    .toLowerCase();
const score = v => Number.isInteger(v) && v >= 0 && v <= 3;
const kind = x => String(x).split(":")[0].trim();

// A concept's visual signature: its technique set and composition; colour or styling changes do not change it.
const signature = visual => `${[...visual.techniques].sort().join("+")}|${visual.composition}`;
const VISUAL = { takeaway: "the one sentence a viewer should remember", audience: "who reads it and what they know", data: "the data shape (fields, scale, window)", inventory: "what the visualization inventory showed" };

// Visualization exploration (storytelling stage 5): `visualization` plus `concepts[].visual`. Opt-in: without a top-level
// `visualization` only malformed `visual` blocks are reported.
function checkVisualization(d, err) {
  const cs = Array.isArray(d.concepts) ? d.concepts : [];
  const valid = [];
  for (const [i, c] of cs.entries()) {
    const v = c?.visual;
    if (v === undefined) continue;
    const at = `concepts[${i}].visual`;
    if (!v || typeof v !== "object" || Array.isArray(v)) {
      err(`${at} must be an object { techniques[], composition, animation, scores }`);
      continue;
    }
    const problems = [];
    if (!arr(v.techniques)) problems.push(`${at}.techniques[] needs at least one technique id`);
    else {
      if (new Set(v.techniques).size !== v.techniques.length) problems.push(`${at}.techniques[] must not repeat a technique`);
      for (const t of v.techniques) problems.push(vocabularyError("techniques", t, ` in ${at}`));
    }
    for (const k of ["composition", "animation"]) problems.push(typeof v[k] === "string" ? vocabularyError(k, v[k], ` in ${at}`) : `${at}.${k} must be one id (string)`);
    for (const k of VISUAL_SCORES) if (!score(v.scores?.[k])) problems.push(`${at}: scores.${k} must be 0-3`);
    const found = problems.filter(Boolean);
    found.forEach(err);
    if (!found.length) valid.push(v);
  }
  const vz = d.visualization;
  if (vz === undefined) return;
  if (!vz || typeof vz !== "object" || Array.isArray(vz)) return err("visualization must be an object { takeaway, audience, data, intent[], patterns[], inventory }");
  for (const [k, what] of Object.entries(VISUAL)) if (!str(vz[k])) err(`visualization.${k} is required (${what})`);
  if (!arr(vz.intent) || !vz.intent.every(x => ANALYTICAL_INTENTS.includes(x))) err(`visualization.intent[] must be from: ${ANALYTICAL_INTENTS.join(", ")}`);
  if (!arr(vz.patterns) || !vz.patterns.every(x => NARRATIVE_PATTERNS.includes(x))) err(`visualization.patterns[] must be from: ${NARRATIVE_PATTERNS.join(", ")}`);
  if (cs.filter(c => c?.visual !== undefined).length < 3) err("concepts[] need a visual block on at least three concepts (techniques, composition, animation, scores)");
  if (new Set(valid.map(signature)).size < 3) err("concepts[] need three materially different visualization concepts (technique set or composition); colour or styling changes do not count");
  const pick = cs.find(c => c?.selected === true);
  if (pick) {
    if (pick.visual === undefined) err("selected concept needs a visual block");
    else if (pick.visual && typeof pick.visual === "object") {
      if (VISUAL_SCORES.some(k => pick.visual.scores?.[k] === 0)) err("selected concept's visual scores 0 on a criterion");
      if (score(pick.visual.scores?.accuracy) && pick.visual.scores.accuracy < 2) err("selected concept's visual scores.accuracy must be at least 2");
    }
  }
  for (const k of ["diversity", "encoding"]) if (!str(d.review?.tests?.[k])) err(`review.tests.${k} must record the check and verdict (visualization exploration)`);
}

export function checkDossier(d, where = d?.id ?? "?", { persisted = false } = {}) {
  const errors = [];
  const err = msg => errors.push(`${where}: ${msg}`);
  if (!d || typeof d !== "object" || Array.isArray(d)) return [`${where}: dossier must be an object`];
  if (!/^[a-z0-9]+(-[a-z0-9]+)*$/.test(d.id ?? "")) err("id must be a kebab-case slide id");
  if (!arr(d.workflows) || !d.workflows.every(str)) err("workflows[] must list workflow ids");
  if (!["measured", "illustrative"].includes(d.status)) err('status must be "measured" or "illustrative"');

  const it = d.intent ?? {};
  if (!["frontmatter", "prompt", "inferred"].includes(it.source)) err('intent.source must be "frontmatter", "prompt" or "inferred"');
  if (!(str(it.provenance) || (arr(it.provenance) && it.provenance.every(str)))) err("intent.provenance must name the sources used");
  for (const k of ["problem", "outcome", "mechanism", "beneficiaries"]) if (!str(it[k])) err(`intent.${k} is required`);
  if (!arr(it.success)) err("intent.success[] needs at least one criterion");
  if (!arr(it.questions)) err("intent.questions[] needs the questions evidence must answer");
  if (!Array.isArray(it.evolution) || !it.evolution.every(e => str(e?.when) && str(e?.change))) err("intent.evolution[] entries need when and change");

  const ev = Array.isArray(d.evidence) ? d.evidence : [];
  if (!ev.length) err("evidence[] ledger is empty");
  const ids = new Map();
  for (const [i, e] of ev.entries()) {
    const at = `evidence[${i}]${e?.id ? ` (${e.id})` : ""}`;
    if (!str(e?.id)) err(`${at}: id is required`);
    else if (ids.has(e.id)) err(`${at}: duplicate id`);
    else ids.set(e.id, e);
    if (!LEVELS.includes(e?.level)) err(`${at}: level must be one of ${LEVELS.join(", ")}`);
    if (!str(e?.claim)) err(`${at}: claim is required`);
    if (!str(e?.source)) err(`${at}: source (query, refresh skill or file) is required`);
    if (e?.value !== undefined && (!str(e.window) || !str(e.snapshot))) err(`${at}: a value needs window and snapshot`);
    if (e?.level === "impact" && !str(e.attribution)) err(`${at}: impact needs attribution (how the link to the workflow is established)`);
  }
  if (d.status === "measured" && !ev.some(e => e?.value !== undefined && e.level !== "mechanism")) err("measured dossier needs at least one measured activity, outcome or impact value");
  const hasImpact = ev.some(e => e?.level === "impact");

  const n = d.narrative ?? {};
  if (!arr(n.patterns) || !n.patterns.every(p => PATTERNS.includes(p))) err(`narrative.patterns must be from: ${PATTERNS.join(", ")}`);
  if (!str(n.thesis)) err("narrative.thesis is required");
  else {
    if (n.thesis.length > 220) err("narrative.thesis must be at most 220 characters");
    if (causal(n.thesis) && !hasImpact) err("narrative.thesis makes a causal claim without impact evidence");
  }
  if (!STRUCTURES.includes(n.structure)) err(`narrative.structure must be one of: ${STRUCTURES.join(", ")}`);
  if (!arr(n.techniques) || !n.techniques.every(t => TECHNIQUES.includes(t))) err(`narrative.techniques must be from: ${TECHNIQUES.join(", ")}`);
  if (!arr(n.limits) || !n.limits.every(str)) err("narrative.limits[] must name failures, uncertainty or contradicting evidence");
  const beats = Array.isArray(n.beats) ? n.beats : [];
  if (beats.length < 2 || beats.length > 5) err("narrative.beats[] needs 2 to 5 assertion-evidence beats");
  for (const [i, b] of beats.entries()) {
    if (!str(b?.assertion)) err(`beats[${i}]: assertion is required`);
    if (!str(b?.visual)) err(`beats[${i}]: visual is required`);
    if (!arr(b?.evidence)) err(`beats[${i}]: cite at least one evidence id`);
    else for (const id of b.evidence) if (!ids.has(id)) err(`beats[${i}]: unknown evidence id ${id}`);
    const beatEvidence = Array.isArray(b?.evidence) ? b.evidence : [];
    if (str(b?.assertion) && causal(b.assertion) && !beatEvidence.some(id => ids.get(id)?.level === "impact")) err(`beats[${i}]: causal assertion must cite impact evidence`);
  }

  const cs = Array.isArray(d.concepts) ? d.concepts : [];
  if (cs.length < 3) err("concepts[] needs at least three creative concepts");
  const selected = cs.filter(c => c?.selected === true);
  if (selected.length !== 1) err("exactly one concept must be selected");
  if (new Set(cs.map(c => c?.stars)).size < 3) err("concepts[] must cover at least three star levels");
  const worlds = cs.map(c => norm(c?.metaphor)).filter(w => w && w !== "none");
  if (new Set(worlds).size !== worlds.length) err("concepts[] must use distinct metaphor worlds");
  for (const [i, c] of cs.entries()) {
    if (!STARS.includes(c?.stars)) err(`concepts[${i}]: stars must be 5, 7, 9 or 11`);
    for (const k of ["name", "metaphor", "mechanics"]) if (!str(c?.[k])) err(`concepts[${i}]: ${k} is required`);
    for (const k of CONCEPT_SCORES) if (!score(c?.scores?.[k])) err(`concepts[${i}]: scores.${k} must be 0-3`);
  }
  const pick = selected[0];
  if (pick) {
    if (!str(pick.rationale)) err("selected concept needs a rationale (why it beat the runner-up)");
    if (CONCEPT_SCORES.some(k => pick.scores?.[k] === 0)) err("selected concept scores 0 on a criterion");
  }

  const m = d.metaphor ?? {};
  if (!str(m.world)) err('metaphor.world is required ("none" for a plain assertion-evidence slide)');
  else {
    if (pick && norm(pick.metaphor) !== norm(m.world)) err("metaphor.world must match the selected concept's metaphor");
  }
  if (str(m.world) && norm(m.world) !== "none") {
    const map = Array.isArray(m.mapping) ? m.mapping : [];
    if (map.length < 3 || !map.every(p => str(p?.source) && str(p?.target))) err("metaphor.mapping[] needs at least three source/target pairs");
    const mech = Array.isArray(m.mechanics) ? m.mechanics : [];
    if (new Set(mech.map(kind)).size < 2 || !mech.every(x => MECHANICS.includes(kind(x)))) err(`metaphor.mechanics[] needs at least two of: ${MECHANICS.join(", ")} (as "<kind>: how")`);
  }
  if (!archetypeOf(d.layout)) err(`layout must be "<archetype>" or "<archetype>: detail" with an archetype from: ${ARCHETYPES.join(", ")}`);
  else if (!patternOf(d.layout)) err('custom layout needs a pattern name: "custom: <name>" (the structure, not the content)');
  if (!str(d.interaction)) err("interaction (optional exploration after the stepped story) is required");
  if (!str(d.band?.id) || !str(d.band?.role)) err("band.id and band.role are required");
  if (!arr(d.reconsider) || !d.reconsider.every(str)) err("reconsider[] must list conditions that reopen the narrative on refresh");

  const r = d.review ?? {};
  for (const k of REVIEW_SCORES) if (!score(r.scores?.[k])) err(`review.scores.${k} must be 0-3`);
  if (REVIEW_SCORES.some(k => r.scores?.[k] === 0)) err("review blocks publication: a criterion scored 0");
  for (const k of ["honesty", "grounding"]) if (score(r.scores?.[k]) && r.scores[k] < 2) err(`review.scores.${k} must be at least 2`);
  for (const k of ["removal", "substitution", "causality"]) if (!str(r.tests?.[k])) err(`review.tests.${k} must record the check and verdict`);
  if (!["plan", "slide"].includes(r.stage)) err('review.stage must be "plan" (before production) or "slide" (reviewed on captures)');
  else if (persisted && r.stage !== "slide") err('a persisted story needs review.stage "slide" (reviewed on the shipped slide)');
  if (!["editor", "self"].includes(r.reviewer)) err('review.reviewer must be "editor" (fresh context) or "self"');
  checkVisualization(d, err);
  return errors;
}

export function checkStories(dossiers, deck = null) {
  const errors = [];
  const warnings = [];
  const seen = new Map();
  if (!dossiers.length) errors.push("no story dossiers loaded");
  for (const { story, where, persisted } of dossiers) {
    errors.push(...checkDossier(story, where, { persisted }));
    if (persisted && story?.review?.reviewer === "self") warnings.push(`${where}: review was not done by a fresh editor context`);
    // A warning, not an error: persisted dossiers written before stage 5 recorded `visualization` keep passing until reworked.
    if (story?.status === "measured" && story.visualization === undefined) warnings.push(`${where}: no visualization exploration recorded (storytelling stage 5)`);
    if (story?.id) {
      if (seen.has(story.id)) errors.push(`${where}: duplicate slide id ${story.id} (also in ${seen.get(story.id)})`);
      else seen.set(story.id, where);
    }
  }
  const stories = dossiers.map(d => d.story).filter(s => s && typeof s === "object" && !Array.isArray(s));
  const motifs = new Set((deck?.motifs ?? []).map(norm));
  const byWorld = new Map();
  for (const s of stories) {
    const w = norm(s.metaphor?.world);
    if (!w || w === "none") continue;
    if (byWorld.has(w) && !motifs.has(w)) errors.push(`${s.id}: metaphor world "${s.metaphor.world}" already used by ${byWorld.get(w)}; vary it or name it a deck motif`);
    else if (!byWorld.has(w)) byWorld.set(w, s.id);
  }
  const bandLayouts = new Map();
  const planned = new Map((Array.isArray(deck?.bands) ? deck.bands : []).map(b => [b?.id, b]));
  for (const s of stories) {
    const a = patternOf(s.layout);
    if (!a || !str(s.band?.id)) continue;
    const key = `${s.band.id}\n${norm(a)}`;
    if (!bandLayouts.has(key)) {
      bandLayouts.set(key, s.id);
      continue;
    }
    // Strict when deck.json plans the band (generated decks) unless it justifies the repeat; dossier-only checks warn.
    const band = planned.get(s.band.id);
    const excused = Object.entries(band?.layoutRepeats ?? {}).some(([k, why]) => norm(k) === norm(a) && str(why));
    if (!excused) (band ? errors : warnings).push(`${s.id}: layout archetype "${a}" already used by ${bandLayouts.get(key)} in band ${s.band.id}; pick another archetype or justify it in deck.json layoutRepeats`);
  }
  const pairs = new Map();
  for (const s of stories) {
    const key = `${s.narrative?.structure} + ${archetypeOf(s.layout) ?? s.layout}`;
    pairs.set(key, [...(pairs.get(key) ?? []), s.id]);
  }
  for (const [key, ids] of pairs) if (ids.length > 2) warnings.push(`structure + layout "${key}" repeats on ${ids.join(", ")}`);

  if (deck) {
    if (!str(deck.thesis)) errors.push("deck.json: thesis is required");
    const bands = Array.isArray(deck.bands) ? deck.bands : [];
    if (!bands.length) errors.push("deck.json: bands[] is required");
    const byId = new Map(stories.map(s => [s.id, s]));
    for (const b of bands) {
      if (!str(b?.id) || !str(b?.arc)) errors.push(`deck.json: band ${b?.id ?? "?"} needs id and arc`);
      if (!Array.isArray(b?.slides)) {
        errors.push(`deck.json: band ${b?.id ?? "?"} slides[] is required`);
        continue;
      }
      const order = [];
      for (const id of b.slides) {
        if (!str(id)) {
          errors.push(`deck.json: band ${b?.id ?? "?"} contains an invalid slide id`);
          continue;
        }
        const story = byId.get(id);
        if (!story) {
          warnings.push(`band ${b.id}: slide ${id} has no story dossier; retained as a non-dossier slide`);
          order.push(null);
          continue;
        }
        if (story.band?.id !== b.id) errors.push(`${id}: listed in deck.json band ${b.id} but its dossier belongs to band ${story.band?.id ?? "?"}`);
        order.push(story);
      }
      for (let i = 1; i < order.length; i++) {
        const [a, c] = [order[i - 1], order[i]];
        if (!a || !c) continue;
        const p = a.narrative?.patterns?.[0];
        if (p && p === c.narrative?.patterns?.[0]) warnings.push(`band ${b.id}: adjacent ${a.id} and ${c.id} share primary pattern ${p}`);
      }
    }
    for (const s of stories) {
      const band = bands.find(b => b?.id === s.band?.id);
      if (!band) errors.push(`${s.id}: band ${s.band?.id} is not in deck.json`);
      else if (!(band.slides ?? []).includes(s.id)) errors.push(`${s.id}: not listed in deck.json band ${band.id} slides`);
    }
  }
  const inventory = stories.map(s => ({
    slide: s.id,
    band: s.band?.id ?? "",
    patterns: Array.isArray(s.narrative?.patterns) ? s.narrative.patterns.join(" ") : "",
    structure: s.narrative?.structure ?? "",
    metaphor: s.metaphor?.world ?? "",
    layout: archetypeOf(s.layout) ?? s.layout ?? "",
    interaction: s.interaction ?? "",
  }));
  return { errors, warnings, inventory };
}

// Dossiers persisted in Markdown use a fence with info string `json story` (refresh/<slug>.md `## Story`).
export function extractStories(markdown) {
  return [...markdown.matchAll(/^```json story[ \t]*\r?\n([\s\S]*?)^```[ \t]*$/gm)].map(m => m[1]);
}

export function load(paths) {
  const dossiers = [];
  const errors = [];
  let deck = null;
  const files = [];
  for (const p of paths) {
    if (statSync(p).isDirectory()) {
      for (const f of readdirSync(p).sort()) if (/\.(json|md)$/.test(f)) files.push(join(p, f));
    } else files.push(p);
  }
  for (const f of files) {
    const text = readFileSync(f, "utf8");
    const blocks = f.endsWith(".md") ? extractStories(text) : [text];
    blocks.forEach((b, i) => {
      const where = blocks.length > 1 ? `${f}#${i + 1}` : f;
      try {
        const v = JSON.parse(b);
        if (basename(f) === "deck.json") deck = v;
        else dossiers.push({ story: v, where, persisted: f.endsWith(".md") });
      } catch (e) {
        errors.push(`${where}: invalid JSON: ${e.message}`);
      }
    });
  }
  return { dossiers, deck, errors };
}

// The refresh/ folder next to the layout's slides file, when it exists; the skill ships no talk content.
export function defaultPaths(layout = loadLayout()) {
  return [join(dirname(layout.slides), "refresh")].filter(p => existsSync(p));
}

const AUTHORITATIVE = "slides.md Visualization is authoritative for the implemented slide; update it or the dossier";

// Dossiers with a top-level `visualization` against the slides file: the selected concept's visual must match the slide's
// Visualization metadata (technique set, primary composition and, when both record one, primary animation). Slides not yet in the list are skipped unless persisted.
export function checkVisualConsistency(dossiers, slides) {
  const warnings = [];
  const byId = new Map(slides.map(s => [s.id, s]));
  const set = list => [...list].sort().join("+");
  for (const { story, where, persisted } of dossiers) {
    if (!story || typeof story !== "object" || Array.isArray(story) || story.visualization === undefined) continue;
    const slide = byId.get(story.id);
    if (!slide) {
      if (persisted) warnings.push(`${where}: slide #${story.id} is not in the slides file; ${AUTHORITATIVE}`);
      continue;
    }
    const visual = (Array.isArray(story.concepts) ? story.concepts : []).find(c => c?.selected === true)?.visual;
    if (!visual || !Array.isArray(visual.techniques)) continue;
    const v = slide.visualization;
    if (!v) {
      warnings.push(`${where}: slide #${story.id} has no Visualization field; ${AUTHORITATIVE}`);
      continue;
    }
    const diffs = [];
    if (set(v.techniques ?? []) !== set(visual.techniques)) diffs.push(`techniques ${set(v.techniques ?? []) || "(none)"} vs ${set(visual.techniques)}`);
    if (v.composition?.[0] !== visual.composition) diffs.push(`composition ${v.composition?.[0] ?? "(none)"} vs ${visual.composition}`);
    if (v.animation?.length && typeof visual.animation === "string" && v.animation[0] !== visual.animation) diffs.push(`animation ${v.animation[0]} vs ${visual.animation}`);
    if (diffs.length) warnings.push(`${where}: selected concept's visual disagrees with slide #${story.id} (slide vs dossier: ${diffs.join("; ")}); ${AUTHORITATIVE}`);
  }
  return warnings;
}

const VALUE_FLAGS = ["--slides", "--tours", "--mode"];

function parseArgs(argv) {
  const opts = { inventory: false, visuals: false, json: false, slides: "", tours: "", mode: "", paths: [] };
  for (let i = 0; i < argv.length; i++) {
    const a = argv[i];
    if (a === "--inventory" || a === "--visuals" || a === "--json") opts[a.slice(2)] = true;
    else if (VALUE_FLAGS.includes(a)) {
      const value = argv[++i];
      if (!value || value.startsWith("--")) throw new Error(`${a} needs a value`);
      opts[a.slice(2)] = value;
    } else opts.paths.push(a);
  }
  if (opts.mode && !VISUALIZATION_MODES.includes(opts.mode)) throw new Error(`--mode "${opts.mode}" is not one of ${VISUALIZATION_MODES.join(", ")}`);
  return opts;
}

function readTours(file) {
  const tours = JSON.parse(readFileSync(file, "utf8"));
  const ok = tours && typeof tours === "object" && !Array.isArray(tours) && Object.values(tours).every(ids => Array.isArray(ids) && ids.every(str));
  if (!ok) throw new Error(`${file}: tours must be a JSON object { "<tour>": ["slide-id", ...] }`);
  return tours;
}

// Slides and mode for the visualization inventory: --slides, else the layout's slides; --mode, else the layout's preference.
// Returns { slides } on success or { skip } when no slides file is available.
function visualSource(opts) {
  let layout = null;
  let missing = "";
  try {
    layout = loadLayout();
  } catch (e) {
    missing = e.message;
  }
  if (!opts.slides && !layout) return { skip: missing };
  const file = opts.slides ? resolve(opts.slides) : layout.slides;
  return { file, slides: loadSlides(file), mode: opts.mode || layout?.visualization || "editorial" };
}

function printVisuals(source, opts) {
  const inv = visualInventory(source.slides, { tours: opts.tours ? readTours(resolve(opts.tours)) : {}, mode: source.mode });
  console.log(opts.json ? JSON.stringify(inv, null, 2) : renderVisualInventory(inv).trimEnd());
  for (const w of inv.warnings) console.warn(`warning: visual: ${w}`);
}

function main(argv) {
  let opts;
  try {
    opts = parseArgs(argv);
  } catch (e) {
    console.error(`error: ${e.message}`);
    return 1;
  }
  if (opts.visuals) {
    try {
      const source = visualSource(opts);
      if (source.skip) {
        console.error(`error: --visuals needs --slides FILE or a deck layout: ${source.skip}`);
        return 1;
      }
      printVisuals(source, opts);
    } catch (e) {
      console.error(`error: ${e.message}`);
      return 1;
    }
    return 0;
  }
  const paths = opts.paths.length ? opts.paths : defaultPaths();
  if (!paths.length) console.warn("note: no refresh/ folder next to the layout's slides file; no dossiers to check");
  const loaded = load(paths.map(p => resolve(p)));
  const res = checkStories(loaded.dossiers, loaded.deck);
  const errors = [...loaded.errors, ...res.errors];
  if (!loaded.deck && paths.length) errors.push("deck.json is required for deck-wide checks; include it in the input paths");
  // Slides are read only for --inventory, an explicit --slides, or dossiers that record a visualization exploration.
  let source = null;
  if (opts.inventory || opts.slides || loaded.dossiers.some(d => d.story?.visualization !== undefined)) {
    try {
      source = visualSource(opts);
      if (source.skip) {
        if (opts.inventory) console.warn(`note: visualization inventory skipped (no slides file): ${source.skip}`);
        source = null;
      }
    } catch (e) {
      if (opts.slides || opts.inventory) errors.push(e.message);
      else console.warn(`note: visualization consistency skipped: ${e.message}`);
      source = null;
    }
  }
  if (source) res.warnings.push(...checkVisualConsistency(loaded.dossiers, source.slides));
  // With --json, stdout holds only the visualization inventory JSON; everything else goes to stderr.
  const info = opts.json ? console.error : console.log;
  if (opts.inventory && res.inventory.length) {
    const cols = Object.keys(res.inventory[0]);
    info(`| ${cols.join(" | ")} |\n|${cols.map(() => "---").join("|")}|`);
    for (const row of res.inventory) info(`| ${cols.map(c => row[c]).join(" | ")} |`);
  }
  if (opts.inventory && source) {
    try {
      info("");
      printVisuals(source, opts);
    } catch (e) {
      errors.push(e.message);
    }
  }
  for (const w of res.warnings) console.warn(`warning: ${w}`);
  for (const e of errors) console.error(`error: ${e}`);
  info(`story check: ${loaded.dossiers.length} dossier(s), ${errors.length} error(s), ${res.warnings.length} warning(s)`);
  return errors.length ? 1 : 0;
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) process.exitCode = main(process.argv.slice(2));
