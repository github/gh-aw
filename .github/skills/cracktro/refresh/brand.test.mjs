import { test } from "node:test";
import assert from "node:assert/strict";
import { createServer } from "node:http";
import { once } from "node:events";
import { extractBrand, contrast, normHex, get, sniff } from "./brand.mjs";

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

test("suggested accents use the lightest tint that meets contrast", () => {
  const { skin } = extractBrand({
    html: "",
    css: [`:root{--ink-primary:#1f6feb;--ink-shade-40:#04112a;--ink-tint-20:#6ea8ff;--ink-tint-40:#cfe2ff}`],
  });
  assert.ok(skin.accents.includes("#cfe2ff"));
});

test("invalid theme-color falls back to extracted colours", () => {
  const b = extractBrand({
    html: `<meta name="theme-color" content="rgb(255, 0, 0)"><style>a{color:#E52D27}</style>`,
  });
  assert.equal(b.themeColor, "");
  assert.equal(b.primary, "#e52d27");
});

test("four-digit hex values are not accepted as ramps", () => {
  const b = extractBrand({ html: "", css: [`:root{--ink-primary:#abcd}`] });
  assert.deepEqual(b.ramps, {});
});

test("uiAccent fallback meets contrast on a light base", () => {
  const { skin } = extractBrand({
    html: "",
    css: [`:root{--ink-primary:#1f6feb;--ink-shade-40:#eeeeee}`],
  });
  assert.ok(contrast(skin.uiAccent, "#eeeeee") >= 4.5);
});

test("normHex expands short hex", () => assert.equal(normHex("#ABC"), "#aabbcc"));

test("rejects alpha hex and non-hex theme colors", () => {
  const b = extractBrand({
    html: '<meta name="theme-color" content="rgb(10, 20, 30)"><style>p{color:#123abc}</style>',
    css: [":root{--brand-primary:#512bd4;--brand-shade-45:#0804;--brand-tint-10:#abcd}"],
  });
  assert.equal(b.themeColor, "");
  assert.deepEqual(b.skin.base, [13, 17, 23]);
  assert.deepEqual(b.ramps.brand.tints, {});
  assert.equal(extractBrand({ html: '<meta name="theme-color" content="red"><style>p{color:#123abc}</style>' }).primary, "#123abc");
  assert.equal(extractBrand({ html: '<meta name="theme-color" content="#ABC">' }).primary, "#aabbcc");
});

test("chooses the highest-luminance readable tint and a contrasting neutral fallback", () => {
  const b = extractBrand({ css: [":root{--brand-primary:#1f6feb;--brand-shade-40:#04112a;--brand-tint-20:#6ea8ff;--brand-tint-40:#cfe2ff}"] });
  assert.equal(b.skin.uiAccent, "#cfe2ff");
  const light = extractBrand({ css: [":root{--brand-primary:#f65163;--brand-shade-10:#dfe9f5}"] });
  assert.equal(light.skin.uiAccent, "#000000");
  assert.ok(contrast(light.skin.uiAccent, "#dfe9f5") >= 4.5);
  const mid = extractBrand({ css: [":root{--brand-primary:#f65163;--brand-shade-10:#cb4150}"] });
  assert.ok(contrast(mid.skin.uiAccent, "#cb4150") >= 4.5);
});

async function server(handler, fn) {
  const s = createServer(handler);
  s.listen(0, "127.0.0.1");
  await once(s, "listening");
  try {
    await fn(`http://127.0.0.1:${s.address().port}`);
  } finally {
    s.closeAllConnections();
    await new Promise(resolve => s.close(resolve));
  }
}

test("resolves stylesheets against the redirected page and skips malformed URLs", async () => {
  await server(
    (req, res) => {
      if (req.url === "/product") {
        res.writeHead(302, { location: "/product/" });
        res.end();
      } else if (req.url === "/product/") res.end('<link rel="stylesheet" href="http://["><link rel="stylesheet" href="style.css">');
      else if (req.url === "/product/style.css") res.end(":root{--brand-primary:#512bd4}");
      else {
        res.writeHead(404);
        res.end();
      }
    },
    async origin => {
      const b = await sniff(`${origin}/product`);
      assert.equal(b.url, `${origin}/product/`);
      assert.equal(b.primary, "#512bd4");
    }
  );
});

test("does not follow stylesheet redirects and reports failed stylesheet URLs", async () => {
  let followed = false;
  await server(
    (req, res) => {
      if (req.url === "/") res.end('<link rel="stylesheet" href="/style.css">');
      else if (req.url === "/style.css") {
        res.writeHead(302, { location: "/target" });
        res.end();
      } else {
        followed = true;
        res.end();
      }
    },
    async origin => {
      await assert.rejects(sniff(origin), /style\.css: HTTP 302/);
      assert.equal(followed, false);
    }
  );
});

test("bounds response size and duration, including the body stream", async () => {
  await server(
    (req, res) => {
      if (req.url === "/large") res.end("123456789");
      else {
        res.writeHead(200);
        res.write("x");
      }
    },
    async origin => {
      await assert.rejects(get(`${origin}/large`, { maxBytes: 8 }), /exceeds 8 bytes/);
      await assert.rejects(get(`${origin}/slow`, { timeoutMs: 50 }), /timed out/);
    }
  );
});

test("without ramps, the UI accent is the most frequent readable chromatic colour", () => {
  const { skin } = extractBrand({ html: "", css: [`a{color:#007acc}b{color:#007acc}i{color:#007acc}u{color:#3794ff}s{color:#3794ff}q{color:#ffcc00}`] });
  assert.equal(skin.uiAccent, "#3794ff");
  assert.deepEqual(skin.accents, ["#3794ff", "#ffcc00"]);
});
