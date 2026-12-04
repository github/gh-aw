import { test, expect } from "@playwright/test";
import { readFileSync } from "node:fs";
import { DECKS, injectSlideMetadata, loadSlides, slideParts } from "../src/lib/cracktro/slides.js";

// The .NET fleet deck (public/cracktro/dotnet/): built on the shared runtime and its AW slide kit from
// generated fleet data (.github/skills/cracktro/refresh/fleet.mjs).
const DECK = DECKS.find(d => d.page === "cracktro/dotnet/")!;
const SLIDES = loadSlides(DECK.slides);
const PAGE = "/gh-aw/cracktro/dotnet/";
const PAGE_URL = "https://github.github.com/gh-aw/cracktro/dotnet/";
const SOURCE_HTML = readFileSync(new URL("../public/cracktro/dotnet/index.html", import.meta.url), "utf8");
const CURRENT = '.dots button.on[aria-label^="Slide "]';
// Show evidence links: exact lines of a public dotnet workflow at a full commit SHA, in code view.
const PERMALINK = /https:\/\/github\.com\/dotnet\/[\w.-]+\/blob\/[0-9a-f]{40}\/\.github\/workflows\/[\w./-]+\.md\?plain=1#L\d+-L\d+/g;
const jsonLd = (html: string) => [...html.matchAll(/<script type="application\/ld\+json">([\s\S]*?)<\/script>/g)].map(m => JSON.parse(m[1])).filter(d => d["@type"] === "PresentationDigitalDocument");

test.use({ reducedMotion: "reduce" });

test("presents the .NET deck slides listed in its slides.md, in order, with notes", async ({ page }) => {
  test.slow();
  const errors: string[] = [];
  page.on("pageerror", error => errors.push(error.message));
  await page.goto(PAGE);
  await expect(page).toHaveTitle("Agentic workflows across .NET");
  await expect(page.locator(".slide")).toHaveCount(SLIDES.length);
  const list = await page.evaluate(() => (window as any).CracktroDeck.deck().list().map((s: { id: string; heading: string }) => [s.id, s.heading]));
  expect(list).toEqual(SLIDES.map(s => [s.id, s.heading]));
  for (const [index, slide] of SLIDES.entries()) {
    await page.evaluate(h => (location.hash = h), `#${slide.id}`);
    await expect(page.locator(CURRENT)).toHaveAttribute("aria-label", `Slide ${index + 1}`);
    await expect(page.locator(".slide.active").getByRole("heading").first()).toHaveText(slide.heading);
    if (!slide.summary.startsWith("Band header (")) await expect(page.locator(".notes .cue")).toHaveText([/^What: \S/, /^Why: \S/, /^When: \S/]);
  }
  expect(errors).toEqual([]);
});

test("opens each workflow slide's pinned evidence excerpt", async ({ page }) => {
  const errors: string[] = [];
  page.on("pageerror", error => errors.push(error.message));
  await page.goto(PAGE);
  const withEvidence: string[] = await page.evaluate(() =>
    (window as any).CracktroDeck.deck()
      .list()
      .filter((_: unknown, i: number) => (window as any).CracktroDeck.deck().slides[i].evidence)
      .map((s: { id: string }) => s.id)
  );
  expect(withEvidence.length).toBeGreaterThan(0);
  for (const id of withEvidence) {
    await page.evaluate(h => (location.hash = h), `#${id}`);
    const trigger = page.locator(".slide.active").getByRole("button", { name: "Show evidence" });
    await trigger.click();
    const panel = page.locator("dialog.evd[open]");
    await expect(panel).toBeVisible();
    const href = await panel.locator("a[href^='https://github.com/dotnet/']").getAttribute("href");
    expect(href, id).toMatch(new RegExp(`^${PERMALINK.source}$`));
    await page.keyboard.press("Escape");
    await expect(panel).toBeHidden();
    await expect(trigger).toBeFocused();
  }
  expect(errors).toEqual([]);
});

test("publishes only measured public data without private references or external requests", async ({ page, request }) => {
  await page.goto(PAGE);
  const fleet = await page.evaluate(() => (window as any).CracktroFleet);
  // Evidence excerpt lines are verbatim public source at the pinned commit; everything else must follow content-rules.md.
  const data = JSON.stringify(fleet, (key, value) => (key === "lines" ? undefined : value));
  const code = await Promise.all(["/gh-aw/cracktro/runtime.js", `${PAGE}captions.js`, `${PAGE}deck.js`].map(async url => (await request.get(url)).text()));
  const source = [...code, data].join("\n");
  const unpinned = source.replace(PERMALINK, "");
  expect(unpinned.match(/\bwho:\s|\b[a-f0-9]{40}\b/i)).toBeNull();
  expect(unpinned.match(/https:\/\/[^"'\s\\]+/g)).toBeNull();
  const repos = new Set(fleet.repos.map((r: { repo: string }) => r.repo));
  const pins = source.match(PERMALINK) ?? [];
  expect(pins.length).toBe(fleet.repos.reduce((n: number, r: { workflows: unknown[] }) => n + r.workflows.length, 0));
  for (const href of pins) expect(repos.has(new URL(href).pathname.split("/").slice(1, 3).join("/")), href).toBe(true);

  const externalRequests: string[] = [];
  await page.route("**/*", route => {
    if (new URL(route.request().url()).origin === "http://localhost:4321") return route.continue();
    externalRequests.push(route.request().url());
    return route.abort();
  });
  await page.goto(`${PAGE}#finale`);
  await expect(page.locator(".slide.active h1")).toBeVisible();
  expect(externalRequests).toEqual([]);
});

test("serves the .NET slide list in the deck page head", async ({ request }) => {
  const response = await request.get(PAGE);
  expect(response.ok()).toBe(true);
  const html = await response.text();
  expect(html).toBe(injectSlideMetadata(SOURCE_HTML, SLIDES, PAGE_URL));
  const docs = jsonLd(html.slice(0, html.indexOf("</head>")));
  expect(docs).toHaveLength(1);
  expect(docs[0].url).toBe(PAGE_URL);
  expect(docs[0].hasPart).toEqual(slideParts(SLIDES, PAGE_URL));
  expect(html).toContain(`#${SLIDES[0].id}  ${SLIDES[0].heading}`);
});
