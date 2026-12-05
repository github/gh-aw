import { test } from "node:test";
import assert from "node:assert/strict";
import { extractBrand, contrast, normHex } from "./brand.mjs";

const html = `<html><head><meta property="og:site_name" content="Acme"><style>a{color:#E52D27}</style></head></html>`;
const css = [
  `:root{--ink-primary:#1f6feb;--ink-shade-40:#04112a;--ink-shade-20:#0a2a66;--ink-shade-10:#123f99;--ink-tint-20:#6ea8ff;--ink-tint-40:#cfe2ff;
  --brand-violet-primary:#512bd4;--brand-violet-shade-45:#080415;--brand-violet-shade-30:#201155;--brand-violet-shade-20:#311a7f;--brand-violet-tint-20:#9780e5;
  --grey-primary:#777777;--night-primary:#190649}
  body{font-family:"Open Sans",Helvetica,sans-serif}h1{font-family:Space Grotesk,sans-serif}p{font-family:var(--x)}`,
];

test("extractBrand prefers the brand-named ramp and skips neutral ramps", () => {
  const b = extractBrand({ url: "https://acme.example/", html, css });
  assert.equal(b.site, "Acme");
  assert.equal(b.primary, "#512bd4");
  assert.deepEqual(Object.keys(b.ramps), ["brand-violet", "ink", "night"]);
  assert.deepEqual(
    b.fonts.map(f => f.family),
    ["Open Sans", "Space Grotesk"]
  );
});

test("suggested skin uses the darkest shade and only readable accents", () => {
  const { skin } = extractBrand({ html, css });
  assert.deepEqual(skin.base, [8, 4, 21]);
  assert.equal(skin.pal[0], "#201155");
  assert.equal(skin.uiAccent, "#9780e5");
  assert.ok(!skin.accents.includes("#190649"), "unreadable ramp dropped");
  for (const a of skin.accents) assert.ok(contrast(a, "#080415") >= 4.5, a);
});

test("normHex expands short hex", () => assert.equal(normHex("#ABC"), "#aabbcc"));
