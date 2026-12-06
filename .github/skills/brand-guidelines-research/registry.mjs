#!/usr/bin/env node
// Brand metadata registry tool (dependency-free). Records live in registry/<id>.json, one researched brand each,
// validated against schema.json plus semantic rules the schema cannot express.
//
//   node .github/skills/brand-guidelines-research/registry.mjs validate [FILE...]         schema + semantic checks
//   node .github/skills/brand-guidelines-research/registry.mjs stale [--today YYYY-MM-DD]  records due for revalidation
//   node .github/skills/brand-guidelines-research/registry.mjs missing --brands a,b,c      ids with no record yet
//   node .github/skills/brand-guidelines-research/registry.mjs status [--brands a,b,c]     state + open issues per brand
//   node .github/skills/brand-guidelines-research/registry.mjs compile [--out FILE]        write the runtime registry
//
// compile writes .github/skills/cracktro/brand-grid/registry.js (UMD global CracktroBrandRegistry): every record
// without evidence quotations, for brand-grid.js resolve() and the picker. Run validate first; compile refuses
// invalid records.
import { existsSync, readdirSync, readFileSync, writeFileSync } from "node:fs";
import { basename, dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const HERE = dirname(fileURLToPath(import.meta.url));
export const SCHEMA = JSON.parse(readFileSync(join(HERE, "schema.json"), "utf8"));
export const REGISTRY_DIR = join(HERE, "registry");
export const COMPILED = join(HERE, "..", "cracktro", "brand-grid", "registry.js");

const typeOf = v => (Array.isArray(v) ? "array" : v === null ? "null" : Number.isInteger(v) ? "integer" : typeof v);

/** Validate a value against the JSON Schema subset used by schema.json; returns ["path: message", ...]. */
export function check(value, schema = SCHEMA, root = SCHEMA, path = "$") {
  if (schema.$ref) return check(value, root.$defs[schema.$ref.replace("#/$defs/", "")], root, path);
  const errs = [];
  if (schema.oneOf) {
    const ok = schema.oneOf.filter(s => check(value, s, root, path).length === 0).length;
    if (ok !== 1) errs.push(`${path}: must match exactly one alternative (matched ${ok})`);
    return errs;
  }
  if (schema.const !== undefined && value !== schema.const) errs.push(`${path}: must be ${JSON.stringify(schema.const)}`);
  if (schema.enum && !schema.enum.includes(value)) errs.push(`${path}: must be one of ${schema.enum.join(", ")}`);
  const t = typeOf(value);
  if (schema.type && !(schema.type === t || (schema.type === "number" && t === "integer"))) return [...errs, `${path}: must be ${schema.type}`];
  if (t === "string") {
    if (schema.minLength && value.length < schema.minLength) errs.push(`${path}: too short`);
    if (schema.pattern && !new RegExp(schema.pattern).test(value)) errs.push(`${path}: must match ${schema.pattern}`);
  }
  if (t === "number" || t === "integer") {
    if (schema.minimum != null && value < schema.minimum) errs.push(`${path}: must be >= ${schema.minimum}`);
    if (schema.maximum != null && value > schema.maximum) errs.push(`${path}: must be <= ${schema.maximum}`);
    if (schema.exclusiveMinimum != null && value <= schema.exclusiveMinimum) errs.push(`${path}: must be > ${schema.exclusiveMinimum}`);
  }
  if (t === "array") {
    if (schema.minItems && value.length < schema.minItems) errs.push(`${path}: needs at least ${schema.minItems} item(s)`);
    if (schema.items) value.forEach((v, i) => errs.push(...check(v, schema.items, root, `${path}[${i}]`)));
  }
  if (t === "object") {
    for (const k of schema.required || []) if (!(k in value)) errs.push(`${path}: missing ${k}`);
    for (const [k, v] of Object.entries(value)) {
      if (schema.properties?.[k]) errs.push(...check(v, schema.properties[k], root, `${path}.${k}`));
      else if (schema.additionalProperties === false) errs.push(`${path}: unexpected property ${k}`);
    }
  }
  return errs;
}

const ENFORCEABLE = ["minSize", "clearSpace", "colors", "transforms"];
const LIMITING = ["permission-required", "prohibited"];

/** Semantic rules: evidence indices exist, verified states cite official sources and are complete, restrictions propagate, unknowns are surfaced. */
export function semantic(rec, { file, today } = {}) {
  const errs = [];
  const sources = rec.sources || [];
  const n = sources.length;
  const checkRefs = (list, path) => list.forEach((e, i) => e.source >= n && errs.push(`${path}[${i}]: source ${e.source} does not exist`));
  const walk = (v, path) => {
    if (Array.isArray(v)) v.forEach((x, i) => walk(x, `${path}[${i}]`));
    else if (v && typeof v === "object") {
      if (Array.isArray(v.evidence)) checkRefs(v.evidence, `${path}.evidence`);
      else if (v.evidence && typeof v.evidence === "object") for (const [k, list] of Object.entries(v.evidence)) if (Array.isArray(list)) checkRefs(list, `${path}.evidence.${k}`);
      for (const [k, x] of Object.entries(v)) if (k !== "evidence") walk(x, `${path}.${k}`);
    }
  };
  walk(rec, "$");
  if (file && basename(file, ".json") !== rec.id) errs.push(`$.id: ${rec.id} must match the file name`);
  if (today && rec.verified > today) errs.push(`$.verified: ${rec.verified} is in the future`);
  if (!sources.some(s => s.official) && rec.status === "verified") errs.push("$.status: verified needs at least one official source");
  // A verified decision needs its own citation of an official source; an official source cited elsewhere does not count.
  const officialCited = list => Array.isArray(list) && list.some(e => sources[e.source]?.official === true);
  const needOfficial = (list, path) => {
    if (!Array.isArray(list) || !list.length) errs.push(`${path}: verified needs evidence`);
    else if (!officialCited(list)) errs.push(`${path}: verified needs evidence citing an official source (catalogs never verify a rule)`);
  };
  (rec.variants || []).forEach((v, i) => {
    const p = `$.variants[${i}]`;
    for (const k of ENFORCEABLE) if (v[k]?.status === "verified") needOfficial(v[k].evidence, `${p}.${k}`);
    for (const k of ["approved", "background"]) if (v[k] === "verified") needOfficial(v.evidence?.[k], `${p}.${k}`);
    if (v.minSize?.status === "verified" && !(v.minSize.heightPx || v.minSize.widthPx)) errs.push(`${p}.minSize: verified needs widthPx or heightPx`);
    if (v.clearSpace?.status === "verified" && v.clearSpace.ratio == null && v.clearSpace.minPx == null) errs.push(`${p}.clearSpace: verified needs ratio or minPx`);
    if (v.transforms?.status === "verified" && Object.entries(v.transforms).some(([k, x]) => k !== "status" && k !== "evidence" && x === "unknown"))
      errs.push(`${p}.transforms: verified must not leave a rule unknown (set the block to unknown and add an issue)`);
  });
  const u = rec.usage || {};
  if (u.status === "verified") needOfficial(u.evidence, "$.usage");
  for (const k of ["commercialUse", "customerShowcase"]) if (LIMITING.includes(u[k]) && u.status !== "restricted") errs.push(`$.usage.status: ${k} is ${u[k]}, so usage must be restricted`);
  if (u.status === "restricted" && rec.status !== "restricted") errs.push(`$.status: usage is restricted, so the record must be restricted (not ${rec.status})`);
  if (rec.status === "verified") {
    const complete = v => v.approved === "verified" && v.background === "verified" && ENFORCEABLE.every(k => v[k]?.status === "verified");
    if (!(rec.variants || []).some(complete)) errs.push("$.status: verified needs one variant whose approval, background, minSize, clearSpace, colors and transforms are all verified");
  }
  if (rec.status !== "verified" && !(rec.issues || []).length) errs.push(`$.issues: a ${rec.status} record must list the missing, ambiguous, conflicting or restricted requirements`);
  if (rec.status === "restricted" && !(rec.issues || []).some(i => i.kind === "restricted")) errs.push("$.issues: a restricted record needs an issue of kind restricted");
  return errs;
}

export function load(dir = REGISTRY_DIR) {
  if (!existsSync(dir)) return [];
  return readdirSync(dir)
    .filter(f => f.endsWith(".json"))
    .sort()
    .map(f => ({ file: join(dir, f), record: JSON.parse(readFileSync(join(dir, f), "utf8")) }));
}

export function validate(entries, { today } = {}) {
  return entries.map(({ file, record }) => ({ file, errors: [...check(record), ...semantic(record, { file, today })] }));
}

const addDays = (date, days) => new Date(Date.parse(`${date}T00:00:00Z`) + days * 864e5).toISOString().slice(0, 10);

export function stale(entries, today) {
  return entries.map(({ record: r }) => ({ id: r.id, verified: r.verified, due: addDays(r.verified, r.revalidateDays) })).filter(r => r.due <= today);
}

export function missing(entries, ids) {
  const have = new Set(entries.map(e => e.record.id));
  return ids.filter(id => !have.has(id));
}

const strip = v =>
  Array.isArray(v)
    ? v.map(strip)
    : v && typeof v === "object"
      ? Object.fromEntries(
          Object.entries(v)
            .filter(([k]) => k !== "evidence" && k !== "$schema")
            .map(([k, x]) => [k, strip(x)])
        )
      : v;

/** The runtime registry: id -> record without evidence quotations. */
export function compile(entries) {
  const out = {};
  for (const { record } of entries) out[record.id] = strip(record);
  const json = JSON.stringify(out);
  return `// Generated by .github/skills/brand-guidelines-research/registry.mjs compile; do not edit.
// Brand compliance records (registry/*.json without evidence quotations). Automated checks cover layout only;
// legal permission and trademark authorization always need human review.
// prettier-ignore
(function (root, data) {
  if (typeof module === "object" && module.exports) module.exports = data;
  else root.CracktroBrandRegistry = data;
})(typeof self !== "undefined" ? self : this, ${json});
`;
}

const today = () => new Date().toISOString().slice(0, 10);
const arg = (args, name, dflt) => {
  const i = args.indexOf(name);
  return i < 0 ? dflt : args[i + 1];
};

function main([cmd, ...args]) {
  const entries = load();
  const day = arg(args, "--today", today());
  const ids = (arg(args, "--brands", "") || "")
    .split(",")
    .map(s => s.trim())
    .filter(Boolean);
  if (cmd === "validate") {
    const files = args.filter(a => !a.startsWith("--") && a !== day);
    const sel = files.length ? files.map(f => ({ file: resolve(f), record: JSON.parse(readFileSync(f, "utf8")) })) : entries;
    let bad = 0;
    for (const { file, errors } of validate(sel, { today: day })) {
      if (errors.length) bad++;
      console.log(`${errors.length ? "FAIL" : "ok  "} ${basename(file)}`);
      for (const e of errors) console.log(`     ${e}`);
    }
    if (bad) process.exitCode = 1;
  } else if (cmd === "stale") {
    for (const s of stale(entries, day)) console.log(`${s.id.padEnd(24)} verified ${s.verified}, due ${s.due}`);
  } else if (cmd === "missing") {
    if (!ids.length) throw new Error("missing needs --brands a,b,c");
    for (const id of missing(entries, ids)) console.log(id);
  } else if (cmd === "status") {
    for (const { record: r } of entries) {
      if (ids.length && !ids.includes(r.id)) continue;
      console.log(`${r.id.padEnd(24)} ${r.status.padEnd(10)} usage ${r.usage.status.padEnd(10)} verified ${r.verified}`);
      for (const i of r.issues) console.log(`     ${i.kind}: ${i.field}: ${i.detail}`);
    }
  } else if (cmd === "compile") {
    const bad = validate(entries, { today: day }).filter(r => r.errors.length);
    if (bad.length) throw new Error(`invalid records: ${bad.map(b => basename(b.file)).join(", ")}; run validate`);
    const out = resolve(arg(args, "--out", COMPILED));
    writeFileSync(out, compile(entries));
    console.log(`wrote ${out} (${entries.length} record(s))`);
  } else {
    console.log("usage: registry.mjs validate [FILE...] | stale [--today D] | missing --brands a,b | status [--brands a,b] | compile [--out FILE]");
    process.exitCode = cmd ? 1 : 0;
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) main(process.argv.slice(2));
