// Astro integration: adds each deck's canonical slide list (slides.md) to its talk page's JSON-LD and agent-guide
// slide index, and generates the deck's closed captions (captions.js) from it, at build time and in dev.
// public/<page>index.html stays the hand-written source; only the served or built copy is enhanced.

import { readFile, writeFile } from "node:fs/promises";
import { fileURLToPath } from "node:url";
import { DECKS, injectSlideMetadata, loadSlides, renderCaptions } from "./slides.js";

const REPO_ROOT = new URL("../../../../", import.meta.url);
const sourceOf = (/** @type {URL} */ file) => file.href.slice(REPO_ROOT.href.length);

/** @returns {import("astro").AstroIntegration} */
export default function cracktroMetadata() {
  /** @type {URL} */
  let publicDir;
  /** @type {{ page: string, slides: URL, pageUrl: string }[]} */
  let decks = [];

  return {
    name: "cracktro-metadata",
    hooks: {
      "astro:config:setup": ({ config, updateConfig }) => {
        if (!config.site) throw new Error("cracktro-metadata needs `site` to build absolute slide URLs");
        publicDir = config.publicDir;
        const base = config.base.endsWith("/") ? config.base : `${config.base}/`;
        decks = DECKS.map(deck => ({ ...deck, pageUrl: new URL(`${base}${deck.page}`, config.site).href }));
        for (const deck of decks) loadSlides(deck.slides); // fail fast on an invalid slides.md
        /** @type {Map<string, { deck: (typeof decks)[number], captions: boolean }>} */
        const routes = new Map();
        for (const deck of decks) {
          for (const path of [`${base}${deck.page}`, `${base}${deck.page}index.html`, `/${deck.page}`, `/${deck.page}index.html`]) routes.set(path, { deck, captions: false });
          for (const path of [`${base}${deck.page}captions.js`, `/${deck.page}captions.js`]) routes.set(path, { deck, captions: true });
        }
        updateConfig({
          vite: {
            plugins: [
              {
                name: "cracktro-metadata-dev",
                apply: "serve",
                // Registered directly (not returned), so it runs before Vite's public-file handler.
                configureServer(server) {
                  server.middlewares.use(async (req, res, next) => {
                    const path = new URL(req.url ?? "/", "http://localhost").pathname;
                    const route = routes.get(path);
                    if ((req.method !== "GET" && req.method !== "HEAD") || !route) return next();
                    const { deck, captions } = route;
                    try {
                      const slides = loadSlides(deck.slides);
                      const body = captions ? renderCaptions(slides, sourceOf(deck.slides)) : injectSlideMetadata(await readFile(new URL(`${deck.page}index.html`, publicDir), "utf8"), slides, deck.pageUrl);
                      res.setHeader("Content-Type", captions ? "text/javascript; charset=utf-8" : "text/html; charset=utf-8");
                      res.setHeader("Content-Length", Buffer.byteLength(body));
                      res.setHeader("Cache-Control", "no-cache");
                      res.end(req.method === "HEAD" ? undefined : body);
                    } catch (error) {
                      next(error);
                    }
                  });
                },
              },
            ],
          },
        });
      },
      "astro:build:done": async ({ dir, logger }) => {
        for (const deck of decks) {
          const file = new URL(`${deck.page}index.html`, dir);
          const slides = loadSlides(deck.slides);
          await writeFile(file, injectSlideMetadata(await readFile(file, "utf8"), slides, deck.pageUrl));
          logger.info(`added ${slides.length} slides to ${fileURLToPath(file)} JSON-LD and slide index`);
          const captions = new URL(`${deck.page}captions.js`, dir);
          await writeFile(captions, renderCaptions(slides, sourceOf(deck.slides)));
          logger.info(`generated ${fileURLToPath(captions)} from ${sourceOf(deck.slides)} captions`);
        }
      },
    },
  };
}
