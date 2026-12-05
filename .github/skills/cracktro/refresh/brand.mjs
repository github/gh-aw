#!/usr/bin/env node
// Sniff a product landing page for its brand: colour tokens, dominant hues and font families, plus a
// suggested dark skin. Read-only; fetches the page and up to 4 same-origin stylesheets, sends no secrets.
//   node .github/skills/cracktro/refresh/brand.mjs <landing-url> > brand.json
// The result informs, never overrides, brand.md: neutral canvas, one accent hue per slide, no logos.
import { pathToFileURL } from "node:url";

const HEX = /#([0-9a-f]{6}|[0-9a-f]{3})\b/gi;

export function normHex(h) {
  h = h.toLowerCase().replace("#", "");
  if (h.length === 3) h = [...h].map(c => c + c).join("");
  return `#${h}`;
}

export function hsl(hex) {
  const [r, g, b] = normHex(hex)
    .match(/\w\w/g)
    .map(x => parseInt(x, 16) / 255);
  const max = Math.max(r, g, b),
    min = Math.min(r, g, b),
    l = (max + min) / 2,
    d = max - min;
  if (!d) return { h: 0, s: 0, l };
  const s = d / (1 - Math.abs(2 * l - 1));
  const h = max === r ? ((g - b) / d) % 6 : max === g ? (b - r) / d + 2 : (r - g) / d + 4;
  return { h: Math.round((h * 60 + 360) % 360), s, l };
}

export function luminance(hex) {
  return normHex(hex)
    .match(/\w\w/g)
    .map(x => parseInt(x, 16) / 255)
    .map(v => (v <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4))
    .reduce((a, v, i) => a + v * [0.2126, 0.7152, 0.0722][i], 0);
}

export function contrast(a, b) {
  const [x, y] = [luminance(a), luminance(b)].sort((p, q) => q - p);
  return (x + 0.05) / (y + 0.05);
}

const chromatic = hex => {
  const c = hsl(hex);
  return c.s >= 0.35 && c.l > 0.08 && c.l < 0.92;
};

// Group `--<family>-primary|shade-N|tint-N` custom properties into ramps.
export function ramps(css) {
  const out = {};
  for (const m of css.matchAll(/--([a-z][\w-]*?)-(primary|shade-\d+|tint-\d+)\s*:\s*(#[0-9a-f]{3,6})\b/gi)) {
    const r = (out[m[1].toLowerCase()] ??= { shades: {}, tints: {} });
    const hex = normHex(m[3]);
    if (m[2] === "primary") r.primary = hex;
    else r[m[2].startsWith("shade") ? "shades" : "tints"][m[2].split("-")[1]] = hex;
  }
  return Object.fromEntries(Object.entries(out).filter(([, r]) => r.primary && chromatic(r.primary)));
}

export function extractBrand({ url = "", html = "", css = [] }) {
  const all = [html, ...css].join("\n");
  const meta = name => html.match(new RegExp(`<meta[^>]+(?:name|property)=["']${name}["'][^>]*content=["']([^"']+)`, "i"))?.[1] || "";
  const counts = new Map();
  for (const m of all.matchAll(HEX)) {
    const h = normHex(m[0]);
    counts.set(h, (counts.get(h) || 0) + 1);
  }
  const colors = [...counts]
    .filter(([h]) => chromatic(h))
    .sort((a, b) => b[1] - a[1])
    .slice(0, 12)
    .map(([hex, n]) => ({ hex, n, hue: hsl(hex).h }));
  const fonts = new Map();
  for (const m of all.matchAll(/font-family\s*:\s*([^;}]+)/gi)) {
    const f = m[1].split(",")[0].trim().replace(/["']/g, "");
    if (f && !f.startsWith("var(") && !/^(inherit|initial|sans-serif|serif|monospace)$/i.test(f)) fonts.set(f, (fonts.get(f) || 0) + 1);
  }
  const r = ramps(all);
  // Primary: the ramp named like brand, else the ramp whose primary is the most frequent colour.
  const freq = h => counts.get(h) || 0;
  const names = Object.keys(r).sort((a, b) => /brand/.test(b) - /brand/.test(a) || freq(r[b].primary) - freq(r[a].primary));
  const primary = r[names[0]]?.primary || normHex(meta("theme-color") || colors[0]?.hex || "#8250df");
  return {
    url,
    site: meta("og:site_name"),
    themeColor: meta("theme-color") ? normHex(meta("theme-color")) : "",
    primary,
    ramps: Object.fromEntries(names.map(n => [n, r[n]])),
    colors,
    fonts: [...fonts]
      .sort((a, b) => b[1] - a[1])
      .slice(0, 4)
      .map(([family, n]) => ({ family, n })),
    skin: suggestSkin(
      primary,
      names.map(n => r[n])
    ),
  };
}

// Dark skin seed: canvas from the primary's darkest shades, glows from its mid shades, readable accents
// from each ramp's lightest tint that keeps >= 4.5:1 on the canvas.
export function suggestSkin(primary, rs = []) {
  const main = rs.find(r => r.primary === primary) || { shades: {}, tints: {} };
  const byKey = o =>
    Object.entries(o)
      .sort((a, b) => Number(b[0]) - Number(a[0]))
      .map(([, v]) => v);
  const shades = byKey(main.shades); // darkest first
  const base = shades[0] || "#0d1117";
  const accent = r => {
    const tints = Object.entries(r.tints)
      .sort((a, b) => Number(a[0]) - Number(b[0]))
      .map(([, v]) => v);
    return [r.primary, ...tints].find(t => contrast(t, base) >= 4.5) || null;
  };
  return {
    base: normHex(base)
      .match(/\w\w/g)
      .map(x => parseInt(x, 16)),
    pal: shades.slice(1, 5).concat(Array(4).fill(base)).slice(0, 4),
    accents: rs.map(accent).filter(Boolean),
    uiAccent: accent(main.primary ? main : { primary, tints: {} }) || "#79c0ff",
  };
}

async function get(u) {
  const res = await fetch(u, { headers: { "user-agent": "Mozilla/5.0 cracktro-brand" }, redirect: "follow" });
  if (!res.ok) throw new Error(`${u}: HTTP ${res.status}`);
  return res.text();
}

async function main() {
  const url = process.argv[2];
  if (!url) {
    console.error("usage: brand.mjs <landing-url>");
    process.exit(2);
  }
  const html = await get(url);
  const origin = new URL(url).origin;
  const hrefs = [...html.matchAll(/<link[^>]+rel=["']?stylesheet[^>]*>/gi)]
    .map(m => m[0].match(/href=["']([^"']+)/i)?.[1])
    .filter(Boolean)
    .map(h => new URL(h, url))
    .filter(u => u.origin === origin)
    .slice(0, 4);
  const css = [];
  for (const u of hrefs) css.push(await get(u.href).catch(() => ""));
  process.stdout.write(`${JSON.stringify(extractBrand({ url, html, css }), null, 2)}\n`);
}

if (import.meta.url === pathToFileURL(process.argv[1] || "").href) await main();
