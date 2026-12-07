// Stored story rank: the agent-only `#### Rank` field of a slides file section (../story-rank.md "Stored ranks").
// Single source of the rubric criteria for the parser (slides.js) and the story rank CLI (../story/rank.mjs).
// Dependency-free; every result is plain JSON so agents can read it.

// Rubric criteria, 0–3 each (story-rank.md). `evidence` may be null when the slide states no number or claim.
export const CRITERIA = Object.freeze({
  thesis: { weight: 2, nullable: false },
  arc: { weight: 2, nullable: false },
  focus: { weight: 1.5, nullable: false },
  encoding: { weight: 2, nullable: false },
  evidence: { weight: 1.5, nullable: true },
  voice: { weight: 1, nullable: false },
  memorability: { weight: 1, nullable: false },
});

// Rubric version: bump it whenever the rubric (criteria, weights or anchors in story-rank.md) changes, so every stored
// Rank judged under an older rubric stops being current without rehashing any fingerprint.
export const RUBRIC = 1;

// Field keys in canonical order; `total` is informational (rank.mjs recomputes it from `scores`).
export const RANK_KEYS = Object.freeze(["total", "scores", "fingerprint", "rubric", "ranked", "why", "fix"]);
const REQUIRED = ["scores", "fingerprint", "rubric", "ranked"];
const LINE = /^\s*([a-z-]+)\s*:\s*(.*?)\s*$/;
export const FINGERPRINT = /^[0-9a-f]{12}$/;
const DATE = /^\d{4}-\d{2}-\d{2}$/;

/**
 * @typedef {{ total?: number, scores: Record<string, number | null>, fingerprint: string, rubric: number, ranked: string, why?: string, fix?: string }} Rank
 */

// Weighted 0–100 score; null criteria leave the denominator.
export function total(/** @type {Record<string, number | null | undefined>} */ scores) {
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

/**
 * Parses a `#### Rank` field: `key: value` lines (RANK_KEYS); an indented line continues the previous key.
 * `scores` lists every criterion as `name value` (0–3, or `-` for a null `evidence`).
 * @param {{ index: number, text: string }[]} lines
 * @param {{ fail: (index: number, message: string) => never, heading: string, index: number }} at
 * @returns {Rank}
 */
export function parseRank(lines, { fail, heading, index }) {
  const label = `"${heading}"`;
  if (!lines.length) fail(index, `empty Rank for ${label} (expected "key: value" lines: ${RANK_KEYS.join(", ")})`);
  /** @type {Map<string, { index: number, value: string }>} */
  const raw = new Map();
  /** @type {string | undefined} */
  let last;
  for (const line of lines) {
    if (last && /^\s/.test(line.text) && line.text.trim()) {
      const entry = /** @type {{ index: number, value: string }} */ (raw.get(last));
      entry.value = `${entry.value} ${line.text.trim()}`;
      continue;
    }
    const match = LINE.exec(line.text);
    if (!match) fail(line.index, `Rank for ${label} must be "key: value" lines: ${line.text.trim()}`);
    const [, key, value] = /** @type {RegExpExecArray} */ (match);
    if (!RANK_KEYS.includes(key)) fail(line.index, `unknown Rank key "${key}" for ${label} (expected ${RANK_KEYS.join(", ")})`);
    if (raw.has(key)) fail(line.index, `duplicate Rank key "${key}" for ${label}`);
    if (!value) fail(line.index, `empty Rank ${key} for ${label}`);
    raw.set(key, { index: line.index, value });
    last = key;
  }
  for (const key of REQUIRED) if (!raw.has(key)) fail(index, `missing Rank ${key} for ${label}`);
  const get = (/** @type {string} */ key) => /** @type {{ index: number, value: string }} */ (raw.get(key));

  /** @type {Record<string, number | null>} */
  const scores = {};
  for (const part of get("scores").value.split(",")) {
    const m = /^\s*([a-z]+)\s+(-|\d+)\s*$/.exec(part);
    if (!m) fail(get("scores").index, `Rank scores for ${label} must be "criterion value" pairs separated by commas: ${part.trim()}`);
    const [, name, v] = /** @type {RegExpExecArray} */ (m);
    const c = CRITERIA[/** @type {keyof typeof CRITERIA} */ (name)];
    if (!c) fail(get("scores").index, `unknown Rank criterion "${name}" for ${label} (expected ${Object.keys(CRITERIA).join(", ")})`);
    if (name in scores) fail(get("scores").index, `duplicate Rank criterion "${name}" for ${label}`);
    if (v === "-" ? !c.nullable : Number(v) > 3) fail(get("scores").index, `Rank ${name} for ${label} must be 0–3${c.nullable ? " or -" : ""}, got ${v}`);
    scores[name] = v === "-" ? null : Number(v);
  }
  const absent = Object.keys(CRITERIA).filter(k => !(k in scores));
  if (absent.length) fail(get("scores").index, `missing Rank criteria for ${label}: ${absent.join(", ")}`);
  if (!FINGERPRINT.test(get("fingerprint").value)) fail(get("fingerprint").index, `Rank fingerprint for ${label} must be 12 lowercase hex characters (rank.mjs store writes it)`);
  if (!/^[1-9]\d*$/.test(get("rubric").value)) fail(get("rubric").index, `Rank rubric for ${label} must be a positive integer (rank.mjs store writes it)`);
  if (!DATE.test(get("ranked").value)) fail(get("ranked").index, `Rank ranked for ${label} must be a YYYY-MM-DD date`);

  /** @type {Rank} */
  const rank = { scores, fingerprint: get("fingerprint").value, rubric: Number(get("rubric").value), ranked: get("ranked").value };
  if (raw.has("total")) {
    const t = Number(get("total").value);
    if (!Number.isFinite(t)) fail(get("total").index, `Rank total for ${label} must be a number`);
    rank.total = t;
  }
  if (raw.has("why")) rank.why = get("why").value;
  if (raw.has("fix")) rank.fix = get("fix").value;
  return rank;
}

// The `#### Rank` field body (lines without the `#### Rank` heading), in RANK_KEYS order, one line per key.
export function formatRank(/** @type {Rank} */ rank) {
  const one = (/** @type {string | undefined} */ t) => String(t ?? "").replace(/\s+/g, " ").trim();
  const lines = [
    `total: ${total(rank.scores)}`,
    `scores: ${Object.keys(CRITERIA)
      .map(k => `${k} ${rank.scores[k] ?? "-"}`)
      .join(", ")}`,
    `fingerprint: ${rank.fingerprint}`,
    `rubric: ${rank.rubric}`,
    `ranked: ${rank.ranked}`,
  ];
  if (one(rank.why)) lines.push(`why: ${one(rank.why)}`);
  if (one(rank.fix)) lines.push(`fix: ${one(rank.fix)}`);
  return lines;
}
