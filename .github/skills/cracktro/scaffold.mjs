#!/usr/bin/env node
// Starts a cracktro deck in the current repository, wherever this skill is installed (`gh skill install`).
// Run from the root of your checkout:
//   node <skill-dir>/scaffold.mjs [--dir DIR] [--title TEXT] [--from PATH] [--source OWNER/REPO] [--ref REF] [--trust-source]
// Engine files (runtime.js, runtime.d.ts, fonts) are vendored from the skill's source repository at the installed
// ref (SKILL.md `metadata.github-repo`/`github-ref`, else github/gh-aw main), or copied from a local checkout with
// --from; rerun to update them. A --source/--ref that differs from the installed source fetches executable JS from
// elsewhere, so it also needs --trust-source. Talk files (index.html, deck.js, slides.md) are written only when missing;
// deck.js and slides.md start as the self-teaching tutorial in starter/ (a cracktro about cracktro).
// Paths come from the repository's deck layout, LAYOUT front matter (`deck`, `slides`, `serve`), written on first
// run per setup.md; --dir overrides `deck` (slides.md then sits beside it). No layout and no --dir is an error:
// the layout differs per repository, so it is discovered, never assumed.
import { existsSync, mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { dirname, join, relative } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";
import { parseArgs } from "node:util";
import { repo as repositorySlug, repoRoot } from "./refresh/repo.mjs";

export const LAYOUT = ".github/cracktro.md";

// `key: value` lines of the layout file's front matter (values may carry a trailing `# comment`).
export const readLayout = text => {
  const fm = /^---\r?\n([\s\S]*?)\r?\n---/.exec(text)?.[1] || "";
  return Object.fromEntries(
    fm
      .split(/\r?\n/)
      .map(l => /^([\w-]+):\s*(.*?)\s*(?:#.*)?$/.exec(l))
      .filter(m => m && m[2])
      .map(m => [m[1], m[2].replace(/^["']|["']$/g, "")])
  );
};

// [path in the source repository, path inside the deck directory]
export const ENGINE = [
  ["docs/public/cracktro/runtime.js", "runtime.js"],
  ["docs/public/cracktro/runtime.d.ts", "runtime.d.ts"],
  ["docs/public/cracktro/fonts/MonaspaceNeonVF.woff", "fonts/MonaspaceNeonVF.woff"],
  ["docs/public/cracktro/fonts/Monaspace-LICENSE.txt", "fonts/Monaspace-LICENSE.txt"],
  ["docs/public/fonts/MonaSansVF.woff2", "fonts/MonaSansVF.woff2"],
  ["docs/public/fonts/MonaSans-LICENSE.txt", "fonts/MonaSans-LICENSE.txt"],
  // Mascot avatars drawn by CracktroDeck.aw person nodes (aw.developer, aw.maintainer, aw.contributor).
  ["docs/public/cracktro/assets/avatars/mona.jpg", "assets/avatars/mona.jpg"],
  ["docs/public/cracktro/assets/avatars/ducky.jpg", "assets/avatars/ducky.jpg"],
];

// Source repository and ref from the frontmatter `gh skill install` adds to SKILL.md.
export const installSource = skillMd => {
  const field = k => new RegExp(`^\\s+${k}:\\s*(\\S+)\\s*$`, "m").exec(skillMd)?.[1] || "";
  const repo = field("github-repo").replace(/^https:\/\/github\.com\//, "").replace(/\.git$/, "");
  return { repo: /^[\w.-]+\/[\w.-]+$/.test(repo) ? repo : "github/gh-aw", ref: field("github-ref") || "main" };
};

// Error message when the requested engine source differs from the installed one without explicit trust, else "".
export const checkSource = ({ installed, requested, trusted }) =>
  trusted || (requested.repo === installed.repo && requested.ref === installed.ref)
    ? ""
    : `scaffold: ${requested.repo}@${requested.ref} is not the installed source ${installed.repo}@${installed.ref}; review it, then rerun with --trust-source to fetch engine code from it`;

export const rawUrl = (repo, ref, path) => `https://raw.githubusercontent.com/${repo}/${ref.split("/").map(encodeURIComponent).join("/")}/${path}`;

const esc = s => String(s).replace(/[&<>"]/g, c => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" })[c]);

export const starterIndex = title => `<!doctype html>
<html lang="en">
  <head>
    <meta charset="utf-8">
    <meta name="viewport" content="width=device-width, initial-scale=1">
    <title>${esc(title)}</title>
  </head>
  <body>
    <noscript>This interactive talk requires JavaScript.</noscript>
    <script src="./runtime.js"></script>
    <script src="./deck.js"></script>
  </body>
</html>
`;

// The starter talk (starter/deck.js and starter/slides.md): a tutorial deck about the deck and this skill.
const STARTER = join(dirname(fileURLToPath(import.meta.url)), "starter");
const fill = (file, value) => readFileSync(join(STARTER, file), "utf8").split(file.endsWith(".js") ? '"%TITLE%"' : "%TITLE%").join(value);

export const starterDeck = title => fill("deck.js", JSON.stringify(String(title)));

export const starterSlides = title => fill("slides.md", String(title).replace(/\s+/g, " ").trim());

const isMain = process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href;
if (isMain) {
  const { values: o } = parseArgs({
    options: { dir: { type: "string" }, title: { type: "string" }, from: { type: "string" }, source: { type: "string" }, ref: { type: "string" }, "trust-source": { type: "boolean" } },
  });
  const here = dirname(fileURLToPath(import.meta.url));
  const skillMd = existsSync(join(here, "SKILL.md")) ? readFileSync(join(here, "SKILL.md"), "utf8") : "";
  const src = installSource(skillMd);
  const repo = o.source || src.repo;
  const ref = o.ref || src.ref;
  const untrusted = o.from ? "" : checkSource({ installed: src, requested: { repo, ref }, trusted: o["trust-source"] });
  if (untrusted) {
    console.error(untrusted);
    process.exit(1);
  }
  const root = repoRoot();
  const layoutFile = join(root, LAYOUT);
  const layout = existsSync(layoutFile) ? readLayout(readFileSync(layoutFile, "utf8")) : {};
  if (!o.dir && !layout.deck) {
    console.error(`scaffold: no deck layout; follow ${join(here, "setup.md")} to discover this repository's docs and write ${LAYOUT}, or pass --dir DIR`);
    process.exit(1);
  }
  const dir = join(root, o.dir || layout.deck);
  const slidesFile = o.dir || !layout.slides ? join(dir, "slides.md") : join(root, layout.slides);
  const serve = layout.serve && !o.dir ? join(root, layout.serve) : dirname(dir);
  let title = o.title;
  if (!title) {
    try {
      title = repositorySlug().split("/").at(-1);
    } catch (error) {
      if (!(error instanceof Error) || !error.message.startsWith("cracktro: cannot resolve the repository;")) throw error;
      title = "Cracktro";
    }
  }

  for (const [from, to] of ENGINE) {
    let data;
    if (o.from) data = readFileSync(join(o.from, from));
    else {
      const res = await fetch(rawUrl(repo, ref, from));
      if (!res.ok) throw new Error(`scaffold: ${rawUrl(repo, ref, from)}: HTTP ${res.status}`);
      data = Buffer.from(await res.arrayBuffer());
    }
    mkdirSync(dirname(join(dir, to)), { recursive: true });
    writeFileSync(join(dir, to), data);
  }
  const wrote = [];
  for (const [file, text] of [[join(dir, "index.html"), starterIndex(title)], [join(dir, "deck.js"), starterDeck(title)], [slidesFile, starterSlides(title)]]) {
    if (existsSync(file)) continue;
    mkdirSync(dirname(file), { recursive: true });
    writeFileSync(file, text);
    wrote.push(relative(root, file));
  }
  const origin = o.from ? o.from : `${repo}@${ref}`;
  console.log(`cracktro: engine from ${origin} in ${relative(root, dir)}/; new: ${wrote.join(", ") || "none (kept existing talk files)"}`);
  console.log(`preview: python3 -m http.server 4329 --bind 127.0.0.1 --directory ${relative(root, serve) || "."}  then open http://127.0.0.1:4329/${relative(serve, dir)}/`);
}
