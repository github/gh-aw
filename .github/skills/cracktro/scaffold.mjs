#!/usr/bin/env node
// Starts a cracktro deck in the current repository, wherever this skill is installed (`gh skill install`).
// Run from the root of your checkout:
//   node <skill-dir>/scaffold.mjs [--dir DIR] [--title TEXT]
// Engine files (engine/: runtime.js, runtime.d.ts, fonts, mascot avatars) are copied from this skill's folder, so the
// installed skill version is the engine version; rerun after `gh skill update` to update them. Talk files (index.html,
// deck.js, slides.md) are written only when missing; deck.js and slides.md start as the self-teaching tutorial in
// starter/ (a cracktro about cracktro).
// The layout's `people` (mascots|github) and `engines` (workflow|random) modes are mirrored into index.html's
// cracktro-people and cracktro-engines metas on every run.
// Paths come from the repository's deck layout, LAYOUT front matter (`deck`, `slides`, `serve`), written on first
// run per setup.md; --dir overrides `deck` (slides.md then sits beside it). No layout and no --dir is an error:
// the layout differs per repository, so it is discovered, never assumed.
import { copyFileSync, existsSync, mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { dirname, join, relative } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";
import { parseArgs } from "node:util";
import { enginesMode, LAYOUT, peopleMode, readLayout } from "./build/layout.js";
import { repo as repositorySlug, repoRoot } from "./refresh/repo.mjs";

export { LAYOUT, readLayout };

const HERE = dirname(fileURLToPath(import.meta.url));
export const ENGINE_DIR = join(HERE, "engine");

// Engine files, at the same path under engine/ and inside the deck directory.
export const ENGINE = [
  "runtime.js",
  "runtime.d.ts",
  // PDF export (share dialog, PDF tab): loaded by runtime.js from beside it on first use.
  "pdf.js",
  "fonts/MonaspaceNeonVF.woff",
  "fonts/Monaspace-LICENSE.txt",
  "fonts/MonaSansVF.woff2",
  "fonts/MonaSans-LICENSE.txt",
  // Mascot avatars drawn by CracktroDeck.aw person nodes (aw.developer, aw.maintainer, aw.contributor).
  "assets/avatars/mona.jpg",
  "assets/avatars/ducky.jpg",
];

const esc = s => String(s).replace(/[&<>"]/g, c => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" })[c]);

// First-paint loader (#cracktro-loader): inline HTML and CSS painted before any script runs; runtime.js fades it out.
// gh-aw's index.html embeds the same block (test-enforced); a deck's own index.html may restyle it freely.
export const loaderHead = String.raw`    <!-- Loader: painted from this inline HTML and CSS before any script runs (system fonts, no requests, transform-only
      animation); runtime.js fades it out after the deck's first frame. Theme it with the --ld-* variables below (each
      skin's are saved by the runtime in localStorage aw-loader and applied by the inline script) and configure it with
      create({ loader }). -->
    <style>
      html { background: #0d1117; }
      #cracktro-loader {
        --ld-bg: #0d1117; --ld-fg: #f0f6fc; --ld-muted: #9198a1; --ld-accent: #3fb950; --ld-track: #ffffff1f;
        --ld-font: -apple-system, BlinkMacSystemFont, "Segoe UI", "Noto Sans", Helvetica, Arial, sans-serif;
        --ld-size: clamp(40px, 7vw, 120px); --ld-fade: 0.4s;
        position: fixed; inset: 0; z-index: 2147483646; display: flex; flex-direction: column; align-items: center;
        justify-content: center; gap: 24px; padding: 24px; box-sizing: border-box; text-align: center;
        background: var(--ld-bg); color: var(--ld-fg); font: 16px/1.4 var(--ld-font); transition: opacity var(--ld-fade) ease;
        pointer-events: none;
      }
      #cracktro-loader p { margin: 0; }
      #cracktro-loader .ld-kicker { color: var(--ld-muted); font-size: 14px; letter-spacing: 0.12em; text-transform: uppercase; }
      #cracktro-loader .ld-title { max-width: 14ch; font-size: var(--ld-size); font-weight: 700; line-height: 1.05; letter-spacing: -0.02em; }
      #cracktro-loader .ld-bar { position: relative; width: min(320px, 60vw); height: 4px; overflow: hidden; border-radius: 2px; background: var(--ld-track); }
      #cracktro-loader .ld-bar i { position: absolute; inset: 0; width: 40%; border-radius: inherit; background: var(--ld-accent); animation: ld-run 1.2s cubic-bezier(0.65, 0, 0.35, 1) infinite; }
      #cracktro-loader .ld-note { color: var(--ld-muted); font-size: 14px; }
      #cracktro-loader .ld-error { display: none; color: var(--ld-muted); }
      #cracktro-loader a { color: var(--ld-accent); }
      #cracktro-loader[data-state="error"] .ld-bar, #cracktro-loader[data-state="error"] .ld-note { display: none; }
      #cracktro-loader[data-state="error"] { pointer-events: auto; }
      #cracktro-loader[data-state="error"] .ld-error { display: block; }
      #cracktro-loader[data-state="done"] { opacity: 0; pointer-events: none; }
      #cracktro-loader[data-motion="off"] .ld-bar i { animation: none; width: 100%; opacity: 0.5; }
      @media (prefers-reduced-motion: reduce) { #cracktro-loader .ld-bar i { animation: none; width: 100%; opacity: 0.5; } }
      @keyframes ld-run { from { transform: translateX(-100%); } to { transform: translateX(250%); } }
    </style>
    <noscript><style>#cracktro-loader { display: none; }</style></noscript>`;
export const loaderBody = (title, home = "") => String.raw`    <div id="cracktro-loader" role="status" aria-live="polite">
      <p class="ld-kicker">An interactive talk</p>
      <p class="ld-title">${esc(title)}</p>
      <div class="ld-bar"><i></i></div>
      <p class="ld-note">Loading the talk…</p>
      <p class="ld-error">The talk could not start.${home ? ` <a href="${esc(home)}">Read the documentation instead.</a>` : " Reload the page to try again."}</p>
    </div>
    <script>
      (function () {
        var l = document.getElementById("cracktro-loader");
        var p = function (k) {
          var v = new URLSearchParams(location.hash.slice(1)).get(k);
          return v != null ? v : new URLSearchParams(location.search).get(k);
        };
        try {
          var m = JSON.parse(localStorage.getItem("aw-loader") || "null"), s = m && m.skins;
          var t = (s && (s[p("skin")] || s[localStorage.getItem("aw-skin")] || s[m.default])) || {};
          for (var k in t) if (/^--ld-[\w-]+$/.test(k)) l.style.setProperty(k, String(t[k]));
          var mo = p("motion");
          if (mo != null ? /^(0|off|false|no)$/i.test(mo) : localStorage.getItem("aw-motion") === "off") l.dataset.motion = "off";
        } catch (e) {}
        addEventListener("load", function () {
          var d = window.CracktroDeck;
          if (l.isConnected && !(d && d.deck && d.deck())) l.dataset.state = "error";
        });
      })();
    </script>`;

export const starterIndex = (title, people = "mascots", engines = "workflow") => `<!doctype html>
<html lang="en">
  <head>
    <meta charset="utf-8">
    <meta name="viewport" content="width=device-width, initial-scale=1">
    <meta name="cracktro-people" content="${esc(people)}">
    <meta name="cracktro-engines" content="${esc(engines)}">
    <title>${esc(title)}</title>
${loaderHead}
  </head>
  <body>
    <noscript>This interactive talk requires JavaScript.</noscript>
${loaderBody(title)}
    <script defer src="./runtime.js"></script>
    <script defer src="./deck.js"></script>
  </body>
</html>
`;

// Mirrors a layout mode into a deck page: replaces its cracktro-<name> meta, else adds one after the charset.
export const syncMeta = (html, name, value) => {
  const tag = `<meta name="cracktro-${name}" content="${esc(value)}">`;
  const re = new RegExp(`<meta\\s+name="cracktro-${name}"\\s+content="[^"]*"\\s*\\/?>`);
  if (re.test(html)) return html.replace(re, tag);
  return html.replace(/(<meta\s+charset="[^"]*"\s*\/?>)(\r?\n?)(\s*)/i, (_, m, nl, ind) => `${m}${nl || "\n"}${ind}${tag}${nl || "\n"}${ind}`);
};
export const syncPeopleMeta = (html, people) => syncMeta(html, "people", people);

// The starter talk (starter/deck.js and starter/slides.md): a tutorial deck about the deck and this skill.
const STARTER = join(HERE, "starter");
const fill = (file, value) =>
  readFileSync(join(STARTER, file), "utf8")
    .split(file.endsWith(".js") ? '"%TITLE%"' : "%TITLE%")
    .join(value);

export const starterDeck = title => fill("deck.js", JSON.stringify(String(title)));

export const starterSlides = title => fill("slides.md", String(title).replace(/\s+/g, " ").trim());

const isMain = process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href;
if (isMain) {
  const { values: o } = parseArgs({ options: { dir: { type: "string" }, title: { type: "string" } } });
  const root = repoRoot();
  const layoutFile = join(root, LAYOUT);
  const layout = existsSync(layoutFile) ? readLayout(readFileSync(layoutFile, "utf8")) : {};
  if (!o.dir && !layout.deck) {
    console.error(`scaffold: no deck layout; follow ${join(HERE, "setup.md")} to discover this repository's docs and write ${LAYOUT}, or pass --dir DIR`);
    process.exit(1);
  }
  const dir = join(root, o.dir || layout.deck);
  const slidesFile = o.dir || !layout.slides ? join(dir, "slides.md") : join(root, layout.slides);
  const serve = layout.serve && !o.dir ? join(root, layout.serve) : dirname(dir);
  const people = peopleMode(layout.people);
  const engines = enginesMode(layout.engines);
  let title = o.title;
  if (!title) {
    try {
      title = repositorySlug().split("/").at(-1);
    } catch (error) {
      if (!(error instanceof Error) || !error.message.startsWith("cracktro: cannot resolve the repository;")) throw error;
      title = "Cracktro";
    }
  }

  for (const file of ENGINE) {
    mkdirSync(dirname(join(dir, file)), { recursive: true });
    copyFileSync(join(ENGINE_DIR, file), join(dir, file));
  }
  const wrote = [];
  for (const [file, text] of [
    [join(dir, "index.html"), starterIndex(title, people, engines)],
    [join(dir, "deck.js"), starterDeck(title)],
    [slidesFile, starterSlides(title)],
  ]) {
    if (existsSync(file)) continue;
    mkdirSync(dirname(file), { recursive: true });
    writeFileSync(file, text);
    wrote.push(relative(root, file));
  }
  const index = join(dir, "index.html");
  const html = readFileSync(index, "utf8");
  const synced = syncMeta(syncPeopleMeta(html, people), "engines", engines);
  if (synced !== html) writeFileSync(index, synced);
  console.log(`cracktro: engine from ${relative(root, ENGINE_DIR) || ENGINE_DIR} in ${relative(root, dir)}/; new: ${wrote.join(", ") || "none (kept existing talk files)"}`);
  console.log(`preview: python3 -m http.server 4329 --bind 127.0.0.1 --directory ${relative(root, serve) || "."}  then open http://127.0.0.1:4329/${relative(serve, dir)}/`);
}
