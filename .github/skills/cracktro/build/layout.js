// Cracktro deck layout (.github/cracktro.md front matter: `deck`, `slides`, `serve`, `url`, `people`, `engines`, `visualization`), shared by scaffold.mjs,
// the docs build (integration.js, slides.js), tts/voice.mjs and the tests. The layout is per repository and written
// on first run per setup.md; paths resolve against the repository root, never against this skill's install location.

import { existsSync, readFileSync } from "node:fs";
import { dirname, join, relative, resolve, sep } from "node:path";
import { fileURLToPath } from "node:url";
import { VISUALIZATION_MODES, visualizationMode } from "./visualization.js";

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

// Nearest directory at or above `start` holding LAYOUT, else "".
export const findLayoutRoot = start => {
  for (let dir = resolve(start); ; dir = dirname(dir)) {
    if (existsSync(join(dir, LAYOUT))) return dir;
    if (dirname(dir) === dir) return "";
  }
};

// The layout's `people` key: `mascots` (default) draws every person as the mona or ducky mascot; `github` lets slides
// show real GitHub logins and avatars. The deck page mirrors it as <meta name="cracktro-people"> for the runtime (aw.who).
export const PEOPLE = /** @type {const} */ (["mascots", "github"]);
export const peopleMode = (/** @type {string | undefined} */ v) => {
  if (!v) return "mascots";
  if (!PEOPLE.includes(/** @type {any} */ (v))) throw new Error(`cracktro: layout people "${v}" is not one of ${PEOPLE.join(", ")}`);
  return /** @type {"mascots" | "github"} */ (v);
};

// The layout's `engines` key: `workflow` (default) draws each workflow with its declared engine; `random` draws a seeded
// engine per slide. The deck page mirrors it as <meta name="cracktro-engines"> for the runtime (aw.pickEngine).
export const ENGINES = /** @type {const} */ (["workflow", "random"]);
export const enginesMode = (/** @type {string | undefined} */ v) => {
  if (!v) return "workflow";
  if (!ENGINES.includes(/** @type {any} */ (v))) throw new Error(`cracktro: layout engines "${v}" is not one of ${ENGINES.join(", ")}`);
  return /** @type {"workflow" | "random"} */ (v);
};

// The layout's `visualization` key: the repository's visualization preference, `editorial` (default), `analytical` or
// `experimental`; it sets the visualization inventory's soft-penalty thresholds (story/check.mjs --visuals).
export const VISUALIZATION = VISUALIZATION_MODES;
export { visualizationMode };

const HERE = dirname(fileURLToPath(import.meta.url));

/**
 * Absolute layout paths for the repository holding this skill (`.github/skills/cracktro` or `.agents/skills/cracktro`),
 * else the working directory's. `slides` defaults to `<deck>/slides.md`, `serve` to the deck's parent and `page` is
 * the deck folder relative to `serve`, with a trailing slash (`cracktro/`).
 * @param {string} [root]
 */
export function loadLayout(root = findLayoutRoot(HERE) || findLayoutRoot(process.cwd())) {
  if (!root) throw new Error(`cracktro: no ${LAYOUT} above ${HERE} or ${process.cwd()}; follow the cracktro skill's setup.md to write it`);
  const fm = readLayout(readFileSync(join(root, LAYOUT), "utf8"));
  if (!fm.deck) throw new Error(`cracktro: ${join(root, LAYOUT)} has no \`deck\` in its front matter`);
  const deck = resolve(root, fm.deck);
  const serve = fm.serve ? resolve(root, fm.serve) : dirname(deck);
  const page = relative(serve, deck).split(sep).join("/");
  if (!page || page.startsWith("..")) throw new Error(`cracktro: layout deck ${fm.deck} is not inside serve ${fm.serve}`);
  return { root, deck, slides: fm.slides ? resolve(root, fm.slides) : join(deck, "slides.md"), serve, page: `${page}/`, url: fm.url || "", people: peopleMode(fm.people), engines: enginesMode(fm.engines), visualization: visualizationMode(fm.visualization) };
}
