#!/usr/bin/env node
// Brand Grid upstream catalog: the pinned simple-icons-font package (CC0-1.0 icon set data; the marks stay their owners'
// trademarks, see its DISCLAIMER.md). No copy of the upstream logos is committed: `index` writes a compact searchable
// index (slug, title, code point, catalog colour, glyph bounding box) and `install` copies the web font into a deck,
// where brand-grid.js lazy-loads it only when a slide shows an upstream glyph.
//
//   node .github/skills/cracktro/brand-grid/catalog.mjs index [--from DIR]      regenerate simple-icons-index.js
//   node .github/skills/cracktro/brand-grid/catalog.mjs install --dir DECK [--no-font]  copy brand-grid.js, the index, the compiled registry
//                                                                            and the font + licence (DECK/brand-fonts/) into DECK
//   node .github/skills/cracktro/brand-grid/catalog.mjs search QUERY [--limit N] search upstream + local + registry
//   node .github/skills/cracktro/brand-grid/catalog.mjs info SLUG               upstream metadata (source, guidelines, licence)
//
// npm resolves the package through your configured registry (`npm pack`), and the tarball must match INTEGRITY.
import { execFileSync } from "node:child_process";
import { createHash } from "node:crypto";
import { copyFileSync, existsSync, mkdirSync, mkdtempSync, readFileSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { ensureEngine } from "../engine.mjs";

export const PACKAGE = "simple-icons-font";
export const VERSION = "16.38.1";
export const INTEGRITY = "sha512-xSa0ZWSoyg80kjgmLlVEYsjG5T8NZrur9IDOnYpVl6jw19+Lf7CZCRfPzGoBrE3vikAOM7NPd0/9lRhep9fMWQ==";
export const FONT_FAMILY = "CracktroSimpleIcons";
const HERE = dirname(fileURLToPath(import.meta.url));
export const INDEX_FILE = join(HERE, "simple-icons-index.js");

/** Download (npm pack), verify and unpack the pinned package; returns the package directory. */
export function fetchPackage(from) {
  if (from) return resolve(from);
  const dir = mkdtempSync(join(process.env.TMPDIR || tmpdir(), "sif-"));
  const out = execFileSync("npm", ["pack", `${PACKAGE}@${VERSION}`, "--pack-destination", dir, "--json", "--silent"], { encoding: "utf8" });
  const [{ filename }] = JSON.parse(out);
  const tgz = join(dir, filename);
  const got = "sha512-" + createHash("sha512").update(readFileSync(tgz)).digest("base64");
  if (got !== INTEGRITY) throw new Error(`${PACKAGE}@${VERSION}: integrity mismatch (got ${got})`);
  execFileSync("tar", ["-xzf", tgz, "-C", dir]);
  return join(dir, "package");
}

/** Glyph bounding boxes from a TrueType font: Map(codePoint -> [xMin, yMin, xMax, yMax]) plus unitsPerEm. */
export function glyphBoxes(buf) {
  const u16 = o => buf.readUInt16BE(o);
  const i16 = o => buf.readInt16BE(o);
  const u32 = o => buf.readUInt32BE(o);
  const tables = {};
  for (let i = 0, n = u16(4); i < n; i++) {
    const r = 12 + i * 16;
    tables[buf.toString("latin1", r, r + 4)] = u32(r + 8);
  }
  const head = tables.head;
  const upm = u16(head + 18);
  const longLoca = i16(head + 50) === 1;
  const loca = gid => (longLoca ? u32(tables.loca + gid * 4) : u16(tables.loca + gid * 2) * 2);
  const cmap = tables.cmap;
  const map = new Map();
  for (let i = 0, n = u16(cmap + 2); i < n; i++) {
    const sub = cmap + u32(cmap + 4 + i * 8 + 4);
    const fmt = u16(sub);
    if (fmt === 12) {
      for (let g = 0, groups = u32(sub + 12); g < groups; g++) {
        const r = sub + 16 + g * 12;
        for (let c = u32(r); c <= u32(r + 4); c++) map.set(c, u32(r + 8) + c - u32(r));
      }
    } else if (fmt === 4 && !map.size) {
      const segs = u16(sub + 6) / 2;
      const ends = sub + 14,
        starts = ends + segs * 2 + 2,
        deltas = starts + segs * 2,
        offs = deltas + segs * 2;
      for (let s = 0; s < segs; s++) {
        const end = u16(ends + s * 2),
          start = u16(starts + s * 2),
          delta = i16(deltas + s * 2),
          ro = u16(offs + s * 2);
        for (let c = start; c <= end && c !== 0xffff; c++) {
          let gid;
          if (!ro) gid = (c + delta) & 0xffff;
          else {
            gid = u16(offs + s * 2 + ro + (c - start) * 2);
            if (gid) gid = (gid + delta) & 0xffff;
          }
          if (gid) map.set(c, gid);
        }
      }
    }
  }
  const boxes = new Map();
  for (const [code, gid] of map) {
    const at = loca(gid);
    if (loca(gid + 1) === at) continue; // empty glyph
    const g = tables.glyf + at;
    boxes.set(code, [i16(g + 2), i16(g + 4), i16(g + 6), i16(g + 8)]);
  }
  return { upm, boxes };
}

/** Build the index module source from an unpacked package directory. */
export function buildIndex(pkg) {
  const icons = JSON.parse(readFileSync(join(pkg, "font/simple-icons.json"), "utf8"));
  const { upm, boxes } = glyphBoxes(readFileSync(join(pkg, "font/SimpleIcons.ttf")));
  const clean = s =>
    String(s)
      .replace(/[|\n;]/g, " ")
      .trim();
  const rows = [];
  for (const ic of icons) {
    const box = boxes.get(parseInt(ic.code, 16));
    if (!box) continue;
    const aka = (ic.aliases?.aka || []).map(clean).join(";");
    rows.push([ic.slug, clean(ic.title), ic.code, ic.hex.toUpperCase(), ...box, ic.guidelines ? 1 : 0, ic.license?.type ? clean(ic.license.type) : "", aka].join("|"));
  }
  rows.sort();
  return `// Generated by brand-grid/catalog.mjs from ${PACKAGE}@${VERSION}; do not edit. Fields: slug|title|code|hex|xMin|yMin|xMax|yMax|guidelines|license|aka.
// The icon set is CC0-1.0 but every mark remains its owner's trademark: a glyph is never an approved logo variant by itself.
(function (root, data) {
  if (typeof module === "object" && module.exports) module.exports = data;
  else root.CracktroSimpleIcons = data;
})(typeof globalThis !== "undefined" ? globalThis : this, {
  package: ${JSON.stringify(PACKAGE)},
  version: ${JSON.stringify(VERSION)},
  family: ${JSON.stringify(FONT_FAMILY)},
  upm: ${upm},
  rows: ${JSON.stringify(rows.join("\n"))},
});
`;
}

/** Copy the web font and its licence into a deck folder (brand-fonts/). */
// Brand Grid is opt-in: these files are copied into a deck only by `install`, never by scaffold.mjs.
export const DECK_FILES = [
  ["../engine/brand-grid.js", "brand-grid.js"],
  ["simple-icons-index.js", "simple-icons-index.js"],
  ["registry.js", "brand-registry.js"],
];

/** Copy the Brand Grid engine, the searchable index and the compiled registry into DIR, plus the font unless `noFont`. */
export function install(dir, pkg, { noFont = false } = {}) {
  ensureEngine();
  dir = resolve(dir);
  mkdirSync(dir, { recursive: true });
  for (const [from, to] of DECK_FILES) copyFileSync(join(HERE, from), join(dir, to));
  if (noFont) return dir;
  const out = join(dir, "brand-fonts");
  mkdirSync(out, { recursive: true });
  copyFileSync(join(pkg, "font/SimpleIcons.woff2"), join(out, "SimpleIcons.woff2"));
  copyFileSync(join(pkg, "LICENSE.md"), join(out, "SimpleIcons-LICENSE.md"));
  copyFileSync(join(pkg, "DISCLAIMER.md"), join(out, "SimpleIcons-DISCLAIMER.md"));
  return dir;
}

const arg = (args, name, dflt) => {
  const i = args.indexOf(name);
  return i < 0 ? dflt : args[i + 1];
};

async function main(argv) {
  const [cmd, ...args] = argv;
  if (cmd === "index") {
    writeFileSync(INDEX_FILE, buildIndex(fetchPackage(arg(args, "--from"))));
    console.log(`wrote ${INDEX_FILE}`);
  } else if (cmd === "install") {
    const dir = arg(args, "--dir");
    if (!dir) throw new Error("install needs --dir DECK");
    const noFont = args.includes("--no-font");
    console.log(`installed Brand Grid into ${install(dir, noFont ? null : fetchPackage(arg(args, "--from")), { noFont })}`);
  } else if (cmd === "search") {
    ensureEngine();
    const BG = (await import("../engine/brand-grid.js")).default;
    const index = (await import(INDEX_FILE)).default;
    const registry = existsSync(join(HERE, "registry.js")) ? (await import(join(HERE, "registry.js"))).default : {};
    const cat = BG.catalog({ upstream: index, registry });
    for (const b of cat.search(args.filter(a => !a.startsWith("--") && a !== arg(args, "--limit")).join(" "), +arg(args, "--limit", 20))) console.log(`${b.id.padEnd(28)} ${b.name.padEnd(32)} ${b.source.padEnd(12)} ${b.status}`);
  } else if (cmd === "info") {
    const pkg = fetchPackage(arg(args, "--from"));
    const icons = JSON.parse(readFileSync(join(pkg, "font/simple-icons.json"), "utf8"));
    console.log(JSON.stringify(icons.find(i => i.slug === args[0]) ?? null, null, 2));
  } else {
    console.log("usage: catalog.mjs index|install --dir DECK|search QUERY|info SLUG [--from UNPACKED_PACKAGE]");
    process.exitCode = cmd ? 1 : 0;
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) await main(process.argv.slice(2));
