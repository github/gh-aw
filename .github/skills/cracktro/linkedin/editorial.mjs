#!/usr/bin/env node
// LinkedIn editorial helper for the Cracktro deck: slide inventory, seeded concept selection, conceptual deduplication
// against a publication ledger, and deep links that reopen the exact selected slides as a custom view (the share
// dialog's "This view" choice feeds its PDF tab). Dependency-free; reads the layout's slide list and `url`, never the
// network or writing anything: ledger writes go through the workflow's `ledger_append` safe output, so `propose` and
// `status` print the payload to submit. Editorial policy and workflow contract: ./README.md.
//
// LEDGER is the `tools.ledger` table projection (`ledger.db`, read-only) or a JSONL file of entries; missing = empty.
//
//   node editorial.mjs inventory
//   node editorial.mjs list    --ledger LEDGER
//   node editorial.mjs select  --ledger LEDGER [--seed TEXT] [--max 12] [--min 4] [--deck-list FILE]
//   node editorial.mjs link    --slides a,b,c --title TEXT [--deck-list FILE]
//   node editorial.mjs check   --ledger LEDGER --proposal FILE [--deck-list FILE]
//   node editorial.mjs propose --ledger LEDGER --proposal FILE [--date YYYY-MM-DD] [--deck-list FILE]
//   node editorial.mjs status  --ledger LEDGER --id PROPOSAL_ID --status proposed|published|declined [--issue N]
//
// Every command prints JSON. `check` and `propose` exit 1 on a conceptual duplicate; usage or validation errors exit 2.

import { existsSync, readFileSync } from "node:fs";
import { createRequire } from "node:module";
import { fileURLToPath } from "node:url";
import { loadLayout } from "../build/layout.js";
import { loadSlides } from "../build/slides.js";

/**
 * @typedef {import("../build/slides.js").Slide} Slide
 * @typedef {{ id: string, heading: string, summary: string, keywords: string[], section: string, index: number, header: boolean }} Item
 * @typedef {{ id: string, date: string, title: string, concept: string, summary: string, keywords: string[], related: string[], slides: string[], link: string, issue: number | null, status: string }} Entry
 * @typedef {{ id?: string, title: string, concept: string, summary: string, keywords: string[], related?: string[], slides: string[] }} Proposal
 * @typedef {{ id: string, parent?: string | null }} DeckRow
 */

export const LEDGER = "linkedin-publications";
export const STATUSES = ["proposed", "published", "declined"];
// A proposal at or above either score against a ledger entry restates that entry's concept.
export const DUPLICATE = { terms: 0.4, keywords: 0.5 };
const BAND = /^Band header \(([^)]*)\):\s*/;
const STOP = new Set(
  "a an and are as at be by can do does for from has have how in into is it its more most not of on or that the their them then they this to was what when where which who why will with without you your every each one two any all also than only same just via per over under about".split(
    " "
  )
);

// ---------- text ----------

const stem = (/** @type {string} */ w) => (w.length > 4 && w.endsWith("ies") ? w.slice(0, -3) + "y" : w.length > 3 && w.endsWith("s") && !w.endsWith("ss") ? w.slice(0, -1) : w);

/** Lowercase content words, light plural stemming, no stop words. */
export const tokens = (/** @type {string} */ text) =>
  (text.toLowerCase().match(/[a-z0-9][a-z0-9+#-]*/g) || [])
    .flatMap(w => [w, ...(w.includes("-") ? w.split("-") : [])])
    .map(stem)
    .filter(w => w.length > 2 && !STOP.has(w));

/** Normalized keyword phrase. */
export const phrase = (/** @type {string} */ k) => tokens(k).join(" ");

/** @param {Set<string>} a @param {Set<string>} b */
export const jaccard = (a, b) => {
  if (!a.size || !b.size) return 0;
  let n = 0;
  for (const x of a) if (b.has(x)) n++;
  return n / (a.size + b.size - n);
};

const round = (/** @type {number} */ x) => Math.round(x * 1000) / 1000;

// ---------- inventory ----------

/**
 * Slides in deck order with their section (the band header above them, else "").
 * @param {Slide[]} slides
 * @returns {Item[]}
 */
export function inventory(slides) {
  let section = "";
  return slides.map((s, index) => {
    const band = BAND.exec(s.summary);
    if (band) section = band[1];
    return { id: s.id, heading: s.heading, summary: s.summary.replace(BAND, ""), keywords: s.keywords, section, index, header: !!band };
  });
}

/** Slides a carousel may feature: no band headers, and not the deck's opening title or closing slide. */
export const contentSlides = (/** @type {Item[]} */ items) => items.filter((it, i) => !it.header && i > 0 && i < items.length - 1);

/** TF-IDF vectors over slide text; `vector` embeds any other text (ledger concepts) with the same weights. */
export function corpus(/** @type {Item[]} */ items) {
  const docs = items.map(it => tokens(`${it.heading} ${it.summary} ${it.keywords.join(" ")}`));
  const df = new Map();
  for (const d of docs) for (const w of new Set(d)) df.set(w, (df.get(w) || 0) + 1);
  const n = docs.length;
  /** @param {string[]} words */
  const vector = words => {
    /** @type {Map<string, number>} */
    const v = new Map();
    for (const w of words) v.set(w, (v.get(w) || 0) + Math.log((n + 1) / ((df.get(w) || 0) + 1)) + 1);
    const norm = Math.sqrt([...v.values()].reduce((a, x) => a + x * x, 0)) || 1;
    for (const [w, x] of v) v.set(w, x / norm);
    return v;
  };
  return { vectors: docs.map(vector), vector };
}

/** @param {Map<string, number>} a @param {Map<string, number>} b */
export const cosine = (a, b) => {
  let s = 0;
  for (const [w, x] of a) s += x * (b.get(w) || 0);
  return s;
};

// ---------- ledger ----------

/** @returns {Entry} */
export function validateEntry(/** @type {any} */ e) {
  for (const k of ["id", "date", "title", "concept", "summary", "link"]) if (typeof e?.[k] !== "string" || !e[k].trim()) throw new Error(`ledger entry needs a non-empty "${k}"`);
  if (!/^\d{4}-\d{2}-\d{2}$/.test(e.date)) throw new Error(`ledger entry "${e.id}" date must be YYYY-MM-DD`);
  for (const k of ["keywords", "related", "slides"]) if (!Array.isArray(e[k]) || e[k].some((/** @type {unknown} */ x) => typeof x !== "string")) throw new Error(`ledger entry "${e.id}" needs a string array "${k}"`);
  if (!e.slides.length) throw new Error(`ledger entry "${e.id}" has no slides`);
  if (e.issue !== null && !(Number.isInteger(e.issue) && e.issue > 0)) throw new Error(`ledger entry "${e.id}" issue must be null or a positive integer`);
  if (!STATUSES.includes(e.status)) throw new Error(`ledger entry "${e.id}" status must be one of ${STATUSES.join(", ")}`);
  return e;
}

/**
 * Current ledger entries: the `state` rows of a `tools.ledger` table projection (`*.db`, opened read-only with
 * node:sqlite) or the lines of a JSONL file. A missing file is an empty ledger (first run).
 * @returns {Entry[]}
 */
export function readLedger(/** @type {string} */ file) {
  if (!file || !existsSync(file)) return [];
  /** @type {[string, string][]} */
  let rows;
  if (/\.(db|sqlite3?)$/.test(file)) {
    const { DatabaseSync } = createRequire(import.meta.url)("node:sqlite");
    const db = new DatabaseSync(file, { readOnly: true });
    try {
      rows = db
        .prepare("SELECT key, value FROM state ORDER BY key")
        .all()
        .map((/** @type {any} */ r) => [`${file} key ${r.key}`, String(r.value)]);
    } finally {
      db.close();
    }
  } else
    rows = readFileSync(file, "utf8")
      .split(/\r?\n/)
      .map((line, i) => /** @type {[string, string]} */ ([`${file}:${i + 1}`, line]))
      .filter(([, line]) => line.trim());
  return rows.map(([at, text]) => {
    try {
      return validateEntry(JSON.parse(text));
    } catch (e) {
      throw new Error(`${at}: ${/** @type {Error} */ (e).message}`);
    }
  });
}

/** Concept text of a proposal or ledger entry: what it explains, not which slides it shows. */
const conceptTerms = (/** @type {Proposal | Entry} */ p) => tokens(`${p.concept} ${p.summary} ${p.keywords.join(" ")} ${(p.related || []).join(" ")}`);

/**
 * Conceptual similarity of a proposal to every ledger entry, most similar first. Slide overlap is reported but never
 * decides: the same slide may support a different narrative, and different slides may restate the same concept.
 * @param {Proposal} proposal
 * @param {Entry[]} ledger
 */
export function similarity(proposal, ledger) {
  const terms = new Set(conceptTerms(proposal)),
    keys = new Set(proposal.keywords.map(phrase).filter(Boolean)),
    slides = new Set(proposal.slides);
  return ledger
    .map(e => {
      const t = jaccard(terms, new Set(conceptTerms(e))),
        k = jaccard(keys, new Set(e.keywords.map(phrase).filter(Boolean)));
      return { id: e.id, title: e.title, status: e.status, issue: e.issue, terms: round(t), keywords: round(k), sharedSlides: e.slides.filter(id => slides.has(id)), duplicate: t >= DUPLICATE.terms || k >= DUPLICATE.keywords };
    })
    .sort((a, b) => Math.max(b.terms, b.keywords) - Math.max(a.terms, a.keywords));
}

// ---------- selection ----------

/** Seeded PRNG: mulberry32 over an FNV-1a hash of the seed text. */
export function rng(/** @type {string} */ seed) {
  let h = 2166136261;
  for (const c of seed) h = Math.imul(h ^ c.charCodeAt(0), 16777619);
  let a = h >>> 0;
  return () => {
    a = (a + 0x6d2b79f5) >>> 0;
    let t = a;
    t = Math.imul(t ^ (t >>> 15), t | 1);
    t ^= t + Math.imul(t ^ (t >>> 7), t | 61);
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
}

export const contiguous = (/** @type {number[]} */ idx) => idx.every((x, i) => i === 0 || x === idx[i - 1] + 1);

/**
 * Picks an anchor slide at random, weighted towards concepts the ledger has not covered (declined proposals count as
 * covered), then gathers the slides most related to it from anywhere in the deck. Returns a candidate collection in
 * deck order; the agent refines it into one story. Given a deck list, an example slide brings its pattern slide along
 * (the runtime drops orphan examples from a view) or is left out when that would exceed `max`.
 * @param {Item[]} items
 * @param {Entry[]} ledger
 * @param {{ seed?: string, max?: number, min?: number, related?: number, deck?: DeckRow[] }} [opts]
 */
export function select(items, ledger, { seed = "", max = 12, min = 4, related = 0.12, deck } = {}) {
  if (!Number.isSafeInteger(max) || max < 1 || max > 12) throw new Error("max must be an integer from 1 to 12");
  if (!Number.isSafeInteger(min) || min < 1 || min > max) throw new Error("min must be an integer from 1 to max");
  const { vectors, vector } = corpus(items),
    past = ledger.map(e => vector(conceptTerms(e))),
    scored = contentSlides(items).map(it => ({ it, novelty: 1 - Math.min(1, Math.max(0, ...past.map(p => cosine(vectors[it.index], p)))) })),
    parentOf = new Map((deck || []).map(r => [r.id, r.parent || null])),
    content = new Set(scored.map(s => s.it.id));
  if (!scored.length) return { seed, anchor: null, slides: [], sections: [], sufficient: false, warnings: ["the deck has no content slides"] };
  /** The slide and its missing ancestors, or null for a missing/non-content parent or a cycle. */
  const withParents = (/** @type {string} */ id, /** @type {Set<string>} */ picked = new Set()) => {
    const need = [],
      seen = new Set();
    for (let at = id; at && !picked.has(at); at = parentOf.get(at) || "") {
      if (!content.has(at) || seen.has(at)) return null;
      seen.add(at);
      need.push(at);
    }
    return need;
  };
  const anchors = scored.filter(s => {
    const need = withParents(s.it.id);
    return need && need.length <= max;
  });
  if (!anchors.length) return { seed, anchor: null, slides: [], sections: [], sufficient: false, warnings: ["no content slide has a valid parent chain within max: skip the run"] };
  const weights = anchors.map(s => s.novelty ** 3 + 1e-6),
    r = rng(seed)() * weights.reduce((a, b) => a + b, 0);
  let pick = anchors.length - 1;
  for (let i = 0, acc = 0; i < anchors.length; i++) {
    acc += weights[i];
    if (acc >= r) {
      pick = i;
      break;
    }
  }
  const anchor = anchors[pick];
  const byId = new Map(scored.map(s => [s.it.id, { ...s, score: cosine(vectors[anchor.it.index], vectors[s.it.index]) }])),
    /** @type {Map<string, typeof scored[number] & { score: number }>} */ picked = new Map();
  const candidates = [
    anchor.it.id,
    ...[...byId.values()]
      .filter(s => s.it.id !== anchor.it.id && s.score >= related)
      .sort((a, b) => b.score - a.score || a.it.index - b.it.index)
      .map(s => s.it.id),
  ];
  for (const id of candidates) {
    const need = withParents(id, new Set(picked.keys()));
    if (!need || picked.size + need.length > max) continue;
    for (const n of need) picked.set(n, /** @type {any} */ (byId.get(n)));
  }
  const chosen = [...picked.values()].map(c => (c.it.id === anchor.it.id ? { ...c, score: 1 } : c)).sort((a, b) => a.it.index - b.it.index);
  const warnings = [];
  if (chosen.length > 1 && contiguous(chosen.map(c => c.it.index))) warnings.push("the collection is one run of consecutive slides: widen it or reframe the concept");
  if (chosen.length < min) warnings.push(`only ${chosen.length} related slides (minimum ${min}): skip the run or choose another concept`);
  return {
    seed,
    anchor: { id: anchor.it.id, heading: anchor.it.heading, section: anchor.it.section, novelty: round(anchor.novelty) },
    slides: chosen.map(c => ({ id: c.it.id, heading: c.it.heading, section: c.it.section, relatedness: round(c.score), novelty: round(c.novelty) })),
    sections: [...new Set(chosen.map(c => c.it.section))],
    sufficient: chosen.length >= min,
    warnings,
  };
}

// ---------- deep links ----------

/**
 * The deck URL that opens exactly `ids` as a custom view: `?slide=<first>&view=<base64url JSON {t, s}>`, the query form
 * the runtime moves into its hash (LinkedIn drops #fragments). The runtime walks a view in deck order and drops an
 * example slide (`under` a pattern) whose pattern is not selected, so ids are sorted into deck order and, given a deck
 * list (`CracktroDeck.deck().list()` exported from the browser), orphan examples are rejected.
 * @param {Item[]} items
 * @param {string[]} ids
 * @param {string} title
 * @param {string} url
 * @param {DeckRow[]} [deck]
 */
export function deepLink(items, ids, title, url, deck) {
  if (!url) throw new Error("the layout has no `url`: cannot build a published deep link");
  if (!ids.length) throw new Error("no slides selected");
  const at = new Map(items.map(it => [it.id, it.index]));
  const unknown = ids.filter(id => !at.has(id));
  if (unknown.length) throw new Error(`unknown slide ids: ${unknown.join(", ")}`);
  const dup = ids.filter((id, i) => ids.indexOf(id) !== i);
  if (dup.length) throw new Error(`duplicate slide ids: ${[...new Set(dup)].join(", ")}`);
  if (deck) {
    const parent = new Map(deck.map(r => [r.id, r.parent || null])),
      picked = new Set(ids),
      orphans = ids.filter(id => {
        const p = parent.get(id);
        return p && !picked.has(p);
      });
    if (orphans.length) throw new Error(`example slides without their pattern slide (the deck would drop them): ${orphans.map(id => `${id} (needs ${parent.get(id)})`).join(", ")}`);
  }
  const t = title.trim().slice(0, 80);
  if (!t) throw new Error("the view needs a title");
  const slides = [...ids].sort((a, b) => Number(at.get(a)) - Number(at.get(b)));
  const view = Buffer.from(JSON.stringify({ t, s: slides }), "utf8").toString("base64url");
  return { url: `${url.split(/[?#]/)[0]}?slide=${encodeURIComponent(slides[0])}&view=${view}`, slides, title: t };
}

/** Decodes a deep link's view payload the way the runtime does (base64url JSON). */
export function decodeView(/** @type {string} */ link) {
  const v = new URL(link).searchParams.get("view");
  if (!v) throw new Error("no view parameter");
  return JSON.parse(Buffer.from(v, "base64url").toString("utf8"));
}

// ---------- proposals ----------

/** @returns {Proposal} */
export function validateProposal(/** @type {any} */ p) {
  for (const k of ["title", "concept", "summary"]) if (typeof p?.[k] !== "string" || !p[k].trim()) throw new Error(`proposal needs a non-empty "${k}"`);
  for (const k of ["keywords", "slides"]) if (!Array.isArray(p[k]) || !p[k].length || p[k].some((/** @type {unknown} */ x) => typeof x !== "string" || !x.trim())) throw new Error(`proposal needs a non-empty string array "${k}"`);
  if (p.related !== undefined && (!Array.isArray(p.related) || p.related.some((/** @type {unknown} */ x) => typeof x !== "string"))) throw new Error(`proposal "related" must be a string array`);
  return p;
}

export const slug = (/** @type {string} */ s) =>
  s
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/^-+/, "")
    .slice(0, 48)
    .replace(/-+$/, "");

/**
 * Validates a proposal: deep link first, then conceptual duplicates against the ledger.
 * @param {Item[]} items
 * @param {Entry[]} ledger
 * @param {Proposal} proposal
 * @param {string} url
 * @param {DeckRow[]} [deck]
 */
export function check(items, ledger, proposal, url, deck) {
  validateProposal(proposal);
  const link = deepLink(items, proposal.slides, proposal.title, url, deck),
    matches = similarity(proposal, ledger),
    at = new Map(items.map(it => [it.id, it.index])),
    warnings = [];
  if (link.slides.length > 1 && contiguous(link.slides.map(id => Number(at.get(id))))) warnings.push("the slides are one consecutive run of the deck");
  if (link.slides.length < 6 || link.slides.length > 12) warnings.push(`${link.slides.length} slides: a carousel of about 6-12 is preferred when the concept supports it`);
  const duplicates = matches.filter(m => m.duplicate);
  return { ok: !duplicates.length, link: link.url, slides: link.slides, duplicates, nearest: matches.slice(0, 3), warnings };
}

/**
 * Builds the ledger entry for a checked proposal (`proposed`, with a stable id the issue body carries as a marker) and
 * the ledger as it will read once the entry is appended.
 * @param {Item[]} items
 * @param {Entry[]} ledger
 * @param {Proposal} proposal
 * @param {string} url
 * @param {string} date
 * @param {DeckRow[]} [deck]
 */
export function record(items, ledger, proposal, url, date, deck) {
  const res = check(items, ledger, proposal, url, deck);
  if (!res.ok) return { ...res, entry: null, ledger };
  const base = proposal.id || `li-${date}-${slug(proposal.concept)}`;
  let id = base;
  for (let n = 2; ledger.some(e => e.id === id); n++) id = `${base}-${n}`;
  const entry = validateEntry({
    id,
    date,
    title: proposal.title.trim(),
    concept: proposal.concept.trim(),
    summary: proposal.summary.trim(),
    keywords: proposal.keywords.map(k => k.trim()),
    related: (proposal.related || []).map(k => k.trim()),
    slides: res.slides,
    link: res.link,
    issue: null,
    status: "proposed",
  });
  return { ...res, entry, ledger: [...ledger, entry] };
}

/** The ledger with an entry's publication status and, when known, its issue number changed. */
export function setStatus(/** @type {Entry[]} */ ledger, /** @type {string} */ id, /** @type {string} */ status, /** @type {number | null} */ issue = null) {
  if (!STATUSES.includes(status)) throw new Error(`status must be one of ${STATUSES.join(", ")}`);
  if (!ledger.some(e => e.id === id)) throw new Error(`no ledger entry "${id}"`);
  return ledger.map(e => (e.id === id ? validateEntry({ ...e, status, issue: issue ?? e.issue }) : e));
}

// ---------- CLI ----------

function parseArgs(/** @type {string[]} */ argv) {
  /** @type {Record<string, string>} */
  const o = {};
  for (let i = 0; i < argv.length; i += 2) {
    const a = argv[i],
      v = argv[i + 1];
    if (!a.startsWith("--")) throw new Error(`unexpected argument "${a}"`);
    if (v === undefined || v.startsWith("--")) throw new Error(`${a} needs a value`);
    o[a.slice(2)] = v;
  }
  return o;
}

export function main(argv = process.argv.slice(2)) {
  const [cmd, ...rest] = argv,
    o = parseArgs(rest),
    need = (/** @type {string} */ k) => {
      if (!o[k]) throw new Error(`--${k} is required`);
      return o[k];
    },
    json = (/** @type {string} */ f) => JSON.parse(readFileSync(f, "utf8")),
    bound = (/** @type {string} */ k, /** @type {number} */ fallback) => {
      if (o[k] === undefined) return fallback;
      if (!/^\d+$/.test(o[k])) throw new Error(`--${k} must be a positive integer`);
      return Number(o[k]);
    },
    deck = o["deck-list"] ? /** @type {DeckRow[]} */ (json(o["deck-list"])) : undefined,
    today = new Date().toISOString().slice(0, 10),
    out = (/** @type {unknown} */ v) => console.log(JSON.stringify(v, null, 2)),
    layout = loadLayout(),
    items = inventory(loadSlides(layout.slides));
  switch (cmd) {
    case "inventory":
      return out(items);
    case "select":
      return out(select(items, readLedger(need("ledger")), { seed: o.seed ?? today, max: bound("max", 12), min: bound("min", 4), deck }));
    case "link":
      return out(
        deepLink(
          items,
          need("slides")
            .split(",")
            .map(s => s.trim())
            .filter(Boolean),
          need("title"),
          layout.url,
          deck
        )
      );
    case "check": {
      const res = check(items, readLedger(need("ledger")), json(need("proposal")), layout.url, deck);
      out(res);
      if (!res.ok) process.exitCode = 1;
      return;
    }
    case "list":
      return out(readLedger(need("ledger")));
    case "propose": {
      const res = record(items, readLedger(need("ledger")), json(need("proposal")), layout.url, o.date || today, deck);
      out({ ok: res.ok, entry: res.entry, ledger_append: res.entry && { ledger: LEDGER, operation: "insert", value: res.entry }, link: res.link, duplicates: res.duplicates, warnings: res.warnings });
      if (!res.ok) process.exitCode = 1;
      return;
    }
    case "status": {
      const id = need("id"),
        e = /** @type {Entry} */ (setStatus(readLedger(need("ledger")), id, need("status"), o.issue ? Number(o.issue) : null).find(x => x.id === id));
      return out({ ledger_append: { ledger: LEDGER, operation: "update", key: id, patch: { status: e.status, issue: e.issue } } });
    }
    default:
      throw new Error(`unknown command "${cmd ?? ""}" (inventory, list, select, link, check, propose, status)`);
  }
}

if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) {
  try {
    main();
  } catch (e) {
    console.error(`editorial: ${/** @type {Error} */ (e).message}`);
    process.exitCode = 2;
  }
}
