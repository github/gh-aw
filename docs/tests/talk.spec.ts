import { test, expect, type Page } from "@playwright/test";
import { readFileSync, readdirSync } from "node:fs";
import { join } from "node:path";
import { loadCracktroMetadata } from "../../.github/scripts/prepare_cracktro.mjs";

const {
  slides: { captionHash, injectSlideMetadata, loadSlides, parseSlides, renderCaptions, serializeJsonLd, slideParts },
} = await loadCracktroMetadata();

function readGeneratedAssignment<T>(source: string, name: string): T {
  const assignment = source
    .split("\n")
    .filter(line => !line.startsWith("//"))
    .join("\n")
    .trim();
  const prefix = `window.${name} = `;
  if (!assignment.startsWith(prefix) || !assignment.endsWith(";")) throw new Error(`Missing generated ${name} assignment`);
  return JSON.parse(assignment.slice(prefix.length, -1));
}

// The ordered slide list lives in docs/src/cracktro/slides.md; a slide's number is its position, its link the stable #id.
const SLIDES = loadSlides();
const PAGE_URL = "https://github.github.com/gh-aw/cracktro/";
const SOURCE_HTML = readFileSync(new URL("../public/cracktro/index.html", import.meta.url), "utf8");
// Same check as the deck.js privacy test: no handles, private repository references or full commit SHAs.
const PRIVATE_REFS = /\bwho:\s|(?<![.\w])github(?:next)?\/(?!squad\b)[\w.-]+|\b[a-f0-9]{40}\b/i;
const jsonLd = (html: string) => [...html.matchAll(/<script type="application\/ld\+json">([\s\S]*?)<\/script>/g)].map(m => JSON.parse(m[1])).filter(d => d["@type"] === "PresentationDigitalDocument");
const TOTAL = SLIDES.length;
const slideNo = (heading: string) => {
  const n = SLIDES.findIndex(s => s.heading === heading) + 1;
  if (!n) throw new Error(`slide "${heading}" missing from slides.md`);
  return n;
};
const slideId = (heading: string) => SLIDES[slideNo(heading) - 1].id;
// the current slide is the active dot of the slide mini-map (the deck shows no slide counter)
const CURRENT = '.cr-dots button.on[aria-label^="Slide "]';
const at = (n: number) => `Slide ${n}`;
const SECURITY = slideNo("Security");
const HANDOFFS = slideNo("Event-driven Hand-offs");

test.use({ reducedMotion: "reduce" });

test("Fuzzy schedules runs the queue comparison on its secondary slide", async ({ page }) => {
  const instance = () => page.evaluate(() => Reflect.get(window, "CracktroSim").find("runner-queue-simulation/fixed")?.instanceId ?? null);
  await page.goto(`/gh-aw/cracktro/#${slideId("Fuzzy schedules")}`);
  const active = page.locator(".slide.active");
  const measured = active.locator(".fzs-cap");
  await expect(measured).toBeVisible();
  expect(await instance()).toBeNull();

  await page.keyboard.press("ArrowDown");
  await expect(page).toHaveURL(/#runner-queue-simulation$/);
  await expect(active.getByRole("heading", { name: "Staggering cuts the queue" })).toBeVisible();
  const sim = active.getByRole("region", { name: "Runner queue simulation" });
  const slots = sim.getByRole("slider", { name: "Runner slots" });
  const selectedStop = sim.locator(".fzs-sim-ticks .on");
  const fixed = sim.getByRole("status", { name: "Fixed schedule peak waiting" });
  const staggered = sim.getByRole("status", { name: "Staggered schedule peak waiting" });
  await expect(measured).toBeHidden();
  await expect(fixed).toHaveText("8");
  await expect(staggered).toHaveText("0");
  await expect(selectedStop).toHaveText("4");
  await expect(sim.getByText("Only the fixed schedule queues.")).toBeVisible();
  const first = await instance();
  expect(first).not.toBeNull();

  await slots.press("ArrowLeft");
  await expect(slots).toHaveValue("3");
  await expect(selectedStop).toHaveText("3");
  await expect(fixed).toHaveText("9");
  await expect(staggered).toHaveText("3");
  await expect(sim.getByText("Both schedules queue.")).toBeVisible();
  await slots.press("End");
  await expect(slots).toHaveValue("12");
  await expect(selectedStop).toHaveText("12");
  await expect(sim.getByText("Neither schedule queues.")).toBeVisible();
  await expect(page).toHaveURL(/#runner-queue-simulation$/);

  await slots.blur();
  await page.keyboard.press("ArrowUp");
  await expect(page).toHaveURL(/#fuzzy-schedules$/);
  await expect(measured).toBeVisible();
  await expect.poll(instance).toBeNull();
  await page.keyboard.press("ArrowDown");
  await expect(fixed).toHaveText("8");
  expect(await instance()).not.toBe(first);
  await page.keyboard.press("ArrowDown");
  await expect(page).toHaveURL(/#week-of-daily-runs$/);
  await expect.poll(instance).toBeNull();
});

test("explains how to recover when the runner simulation cannot load", async ({ page }) => {
  const model = "**/cracktro/pipeline.js";
  await page.context().route(model, route => route.abort());
  await page.goto(`/gh-aw/cracktro/#${slideId("Staggering cuts the queue")}`);
  const sim = page.locator(".slide.active").getByRole("region", { name: "Runner queue simulation" });
  await expect(sim.getByRole("status")).toHaveText("Could not load the runner simulation. Reload this slide to try again. If you’re using a local preview, restart its server before reloading.");
  await expect(sim.getByRole("slider", { name: "Runner slots" })).toBeDisabled();
  await page.context().unroute(model);
  await page.reload();
  await expect(sim.getByRole("status", { name: "Fixed schedule peak waiting" })).toHaveText("8");
});

test("workflow-editor loads the WASM compiler only on intent", async ({ page }) => {
  const wasm: string[] = [];
  page.on("request", r => r.url().includes("/wasm/") && wasm.push(r.url()));
  await page.goto("/gh-aw/cracktro/#workflow-editor");
  const slide = page.locator(".slide.active");
  await expect(slide.getByRole("heading", { name: "13 lines you write. 2,428 you don't." })).toBeVisible();
  const editor = slide.locator(".wfe-ta");
  await expect(editor).toBeEditable();
  for (let i = 0; i < 2; i++) await page.keyboard.press("ArrowRight");
  await expect(slide.locator(".wfe-big")).toHaveText("line 2");
  await expect(slide.locator(".wfe-term")).toContainText("Did you mean: copilot?");
  await slide.getByRole("button", { name: "Clean" }).click();
  await expect(slide.locator(".wfe-big")).toHaveText("2,428");
  await page.keyboard.press("ArrowLeft");
  await page.keyboard.press("ArrowRight");
  expect(wasm).toEqual([]);

  await editor.click();
  for (const key of ["ArrowRight", "ArrowDown", " ", "w", "t", "1"]) await page.keyboard.press(key);
  await expect(page).toHaveURL(/#workflow-editor$/);
  await expect(editor).toHaveValue(/ wt1/);
  await page.keyboard.press("Escape");
  await expect(editor).not.toBeFocused();

  await slide.locator(".wfe-run").click();
  await expect.poll(() => wasm.some(u => u.endsWith("/wasm/compiler-loader.js"))).toBe(true);
  // a docs build without make build-wasm shows the inline fallback instead of throwing
  await expect(slide.locator(".wfe-term")).toContainText(/compiled in this tab|error|compiler not available/, { timeout: 30_000 });
  await expect(page).toHaveURL(/#workflow-editor$/);
});

test("Cost management teaches context economics on secondary simulation slides", async ({ page }) => {
  const instance = (slide: string) => page.evaluate(id => Reflect.get(window, "CracktroSim").find(`${id}/context`)?.instanceId ?? null, slide);
  await page.goto(`/gh-aw/cracktro/#${slideId("Cost management")}`);
  const active = page.locator(".slide.active");

  await page.keyboard.press("ArrowDown");
  await expect(page).toHaveURL(/#context-window-simulation$/);
  await expect(active.getByRole("heading", { name: "Every turn re-reads the context" })).toBeVisible();
  const ctx = active.getByRole("region", { name: "Context window simulation" });
  const tool = ctx.getByRole("slider", { name: "Tool output per turn" });
  await expect(ctx.getByText("Billed input is 7.4× the new tokens · the window filled once.")).toBeVisible();
  await expect(ctx.getByLabel("Billed input billed")).toHaveText("1,272k");
  expect(await instance("context-window-simulation")).not.toBeNull();
  await tool.press("Home");
  await expect(tool).toHaveValue("1");
  await expect(ctx.getByLabel("Context sent each turn compactions")).toHaveText("0");

  await tool.blur();
  await page.keyboard.press("ArrowDown");
  await expect(page).toHaveURL(/#model-switch-simulation$/);
  await expect.poll(() => instance("context-window-simulation")).toBeNull();
  const swap = active.getByRole("region", { name: "Model switch simulation" });
  const at = swap.getByRole("slider", { name: "Switch at turn" });
  await expect(swap.getByText("Switching late costs more than staying.")).toBeVisible();
  await expect(swap.getByLabel("Cumulative cost switch vs stay")).toHaveText("+2%");
  await at.fill("6");
  await expect(swap.getByText("Switching saves 68% · a fresh handoff saves 71%.")).toBeVisible();
});

test("presents the slides listed in slides.md in bands without the removed sections", async ({ page }) => {
  test.slow();
  const errors: string[] = [];
  page.on("pageerror", error => errors.push(error.message));
  await page.emulateMedia({ reducedMotion: "no-preference" });
  await page.goto("/gh-aw/cracktro/");
  await expect(page).toHaveTitle("GitHub Agentic Workflows Talk");
  await expect(page.locator(".slide")).toHaveCount(TOTAL);
  await expect(page.locator(".stage")).not.toContainText(/the crew|the story|akeso|security at (?:hyper)?scale/i);
  await expect(page.locator(".stage")).not.toContainText(/\[object (?:SVG\w+Element|DocumentFragment)\]/);

  const headings = SLIDES.map(s => s.heading);
  for (const [index, heading] of headings.entries()) {
    await page.getByRole("button", { name: `Slide ${index + 1}`, exact: true }).click();
    await expect(page.locator(CURRENT)).toHaveAttribute("aria-label", at(index + 1));
    await expect(page.locator(".slide.active").getByRole("heading").first()).toHaveText(heading);
    await expect(page.locator(".cr-notes .cue")).toHaveText([/^What: \S/, /^Why: \S/, /^When: \S/]);
    await page.evaluate(() => new Promise(requestAnimationFrame));
  }
  expect(errors).toEqual([]);
});

test("preserves navigation, slide links, speaker notes, and sound controls", async ({ page }) => {
  await page.goto(`/gh-aw/cracktro/#${HANDOFFS}`);
  await expect(page.locator(CURRENT)).toHaveAttribute("aria-label", at(HANDOFFS));
  await page.keyboard.press("n");
  await expect(page.locator(".cr-notes")).toBeVisible();
  await expect(page.locator(".cr-notes")).toContainText("LabelOps");
  await page.keyboard.press("n");
  await expect(page.locator(".cr-notes")).toBeHidden();

  await page.getByRole("button", { name: "Toggle sound (M)", exact: true }).click();
  expect(await page.evaluate(() => localStorage.getItem("aw-mute"))).toBe("1");
  await page.keyboard.press("m");
  expect(await page.evaluate(() => localStorage.getItem("aw-mute"))).toBe("0");
  await page.getByRole("button", { name: "Toggle sound (M)", exact: true }).evaluate(button => button.blur());

  // Space follows the main line from Event-driven Hand-offs to Slash commands compile into guarded triggers
  await page.keyboard.press("Space");
  await expect(page).toHaveURL(new RegExp(`/gh-aw/cracktro/#${slideId("Slash commands compile into guarded triggers")}$`));
  await page.keyboard.press("Alt+ArrowLeft");
  await expect(page.locator(CURRENT)).toHaveAttribute("aria-label", at(HANDOFFS));
  await page.reload();
  await expect(page.locator(CURRENT)).toHaveAttribute("aria-label", at(HANDOFFS));
  await page.keyboard.press("Home");
  await page.keyboard.press("Alt+ArrowLeft");
  await expect(page.locator(CURRENT)).toHaveAttribute("aria-label", at(1));
  await page.keyboard.press("End");
  await page.keyboard.press("Alt+ArrowRight");
  await expect(page.locator(CURRENT)).toHaveAttribute("aria-label", at(TOTAL));
});

test("keeps the arrow cursor across controls, dialogs, drawing, and idle kiosk mode", async ({ page }) => {
  await page.goto(`/gh-aw/cracktro/#${slideId("Security")}`);
  await expect(page.locator(".slide.active")).toHaveCSS("cursor", "default");
  await expect(page.locator(".cr-snd")).toHaveCSS("cursor", "default");
  await page.getByRole("button", { name: "Draw arrows", exact: true }).click();
  await expect(page.locator(".cr-ink-pad")).toHaveCSS("cursor", "default");
  await page.keyboard.press("Control+2");
  await page.getByRole("button", { name: "Search slides (/)", exact: true }).click();
  await expect(page.getByRole("combobox", { name: "Search slides" })).toHaveCSS("cursor", "default");
  await page.keyboard.press("Escape");
  await page.keyboard.press("w");
  await expect(page.locator("dialog.wz .wz-b").first()).toHaveCSS("cursor", "default");
  await page.keyboard.press("Escape");
  await page.evaluate(() => document.body.classList.add("kiosk", "nav-idle"));
  await expect(page.locator("body")).toHaveCSS("cursor", "default");
  await expect(page.locator(".slide.active")).toHaveCSS("cursor", "default");
});

test("toggles speaker notes from the toolbar and keyboard without advancing slides", async ({ page }) => {
  await page.goto(`/gh-aw/cracktro/#${slideId("Safe outputs")}`);
  const toggle = page.getByRole("button", { name: "Toggle speaker notes (N)", exact: true });
  const notes = page.getByRole("complementary", { name: "Speaker notes" });
  await expect(toggle).toHaveAttribute("aria-pressed", "false");
  await expect(toggle).toHaveAttribute("aria-keyshortcuts", "N");
  await expect(toggle).toHaveAttribute("aria-controls", "speaker-notes");
  await expect(notes).toBeHidden();
  await toggle.click();
  await expect(toggle).toHaveAttribute("aria-pressed", "true");
  await expect(notes).toBeVisible();
  await expect(page).toHaveURL(new RegExp(`#${slideId("Safe outputs")}$`));
  const firstNotes = await notes.textContent();
  await notes.click();
  await page.keyboard.press("ArrowDown");
  await expect(page).toHaveURL(new RegExp(`#${slideId("Safe outputs")}$`));
  await page.keyboard.press("Escape");
  await expect(notes).toBeHidden();
  await expect(toggle).toHaveAttribute("aria-pressed", "false");
  await expect(toggle).toBeFocused();
  await page.keyboard.press("N");
  await expect(toggle).toHaveAttribute("aria-pressed", "true");
  await page.keyboard.press("Alt+ArrowRight");
  await expect(notes).toBeVisible();
  await expect(notes).not.toHaveText(firstNotes!);
  await toggle.focus();
  await page.keyboard.press("Space");
  await expect(notes).toBeHidden();
  await expect(toggle).toHaveAttribute("aria-pressed", "false");
  await page.keyboard.press("Enter");
  await expect(notes).toBeVisible();
});

test("keeps speaker notes and compact toolbar controls usable on a phone", async ({ page }) => {
  await page.setViewportSize({ width: 320, height: 640 });
  await page.goto(`/gh-aw/cracktro/#${slideId("Daily Improvers")}`);
  const toggle = page.getByRole("button", { name: "Toggle speaker notes (N)", exact: true });
  await toggle.click();
  const notes = page.getByRole("complementary", { name: "Speaker notes" });
  await expect(notes).toBeVisible();
  const boxes = await page.locator(".cr-arrows button, .cr-ntb, .cr-smb, .cr-fzb, .cr-snd, .cr-vnb.on").evaluateAll(els =>
    els.map(el => {
      const { x, y, width, height } = el.getBoundingClientRect();
      return { x, y, width, height };
    })
  );
  for (const [i, a] of boxes.entries()) {
    expect(a.x).toBeGreaterThanOrEqual(0);
    expect(a.x + a.width).toBeLessThanOrEqual(320);
    for (const b of boxes.slice(i + 1)) expect(a.x + a.width <= b.x || b.x + b.width <= a.x || a.y + a.height <= b.y || b.y + b.height <= a.y).toBe(true);
  }
  // Cue labels stack above their text on a phone instead of taking a column.
  await expect(notes.locator(".cue").first()).toHaveCSS("grid-template-columns", /^\S+$/);
  const panel = (await notes.boundingBox())!;
  expect(panel.y).toBeGreaterThanOrEqual(0);
  expect(panel.x + panel.width).toBeLessThanOrEqual(320);
  expect(panel.y + panel.height).toBeLessThanOrEqual(Math.min(...boxes.map(b => b.y)));
  // Long evidence notes remain scrollable without turning a scroll gesture into navigation.
  await notes.evaluate(el => {
    el.textContent = "Speaker cue\n".repeat(100);
  });
  await notes.focus();
  await page.keyboard.press("End");
  await expect.poll(() => notes.evaluate(el => el.scrollTop)).toBeGreaterThan(0);
  await expect(page).toHaveURL(new RegExp(`#${slideId("Daily Improvers")}$`));
});

test("fuzzy-searches slide titles, keywords, summaries and text from the dock's search dialog", async ({ page }) => {
  const errors: string[] = [];
  page.on("pageerror", error => errors.push(error.message));
  const count = page.locator(CURRENT);
  const dialog = page.getByRole("dialog", { name: "Search slides" });
  const input = dialog.getByRole("combobox", { name: "Search slides" });
  const options = dialog.getByRole("option");
  await page.goto("/gh-aw/cracktro/#actions-basics");
  await expect(dialog).toBeHidden();

  // the search button sits just left of the sound toggle
  const [search, sound] = await Promise.all([page.locator(".cr-fzb").boundingBox(), page.locator(".cr-snd").boundingBox()]);
  expect(search!.x + search!.width).toBeLessThanOrEqual(sound!.x);
  expect(Math.abs(search!.y - sound!.y)).toBeLessThan(1);

  // an empty query lists every slide; a typo still finds the slide by its title, with the matched bounds marked
  await page.getByRole("button", { name: "Search slides (/)", exact: true }).click();
  await expect(dialog).toBeVisible();
  await expect(input).toBeFocused();
  await expect(options).toHaveCount(TOTAL);
  await input.fill("nothng steal");
  await expect(options.first()).toContainText("Nothing to steal");
  await expect(options.first().locator(".cr-fz-t mark")).toHaveText(["Nothing", "steal"]);
  await page.keyboard.press("Enter");
  await expect(dialog).toBeHidden();
  await expect(count).toHaveAttribute("aria-label", at(slideNo("Nothing to steal")));
  // deck keys work again once the dialog closes
  await page.keyboard.press("Alt+ArrowRight");
  await expect(count).toHaveAttribute("aria-label", at(slideNo("Nothing to steal") + 1));

  // "/" opens it; summaries from slides.md are searchable and shown; arrows pick a result; Escape leaves the deck alone
  await page.keyboard.press("/");
  await expect(dialog).toBeVisible();
  const summary = SLIDES[SECURITY + 1].summary;
  const words = summary
    .split(/\W+/)
    .filter(w => w.length > 6)
    .slice(0, 2);
  await input.fill(words.join(" "));
  await expect(options.filter({ hasText: summary.slice(0, 40) }).first()).toBeVisible();
  // slides.md keywords match even when the slide never shows the word, and the matched keyword is displayed
  await input.fill("dogfooding");
  await expect(options).toHaveCount(1);
  await expect(options.first().locator(".cr-fz-t")).toContainText("AW factory");
  await expect(options.first().locator(".cr-fz-k mark")).toHaveText("dogfooding");
  await input.fill("no such slide qqqzzz");
  await expect(options).toHaveCount(0);
  await expect(dialog).toContainText("No slides match");
  await input.fill(`#${SECURITY}`);
  await expect(options).toHaveCount(1);
  await page.keyboard.press("Escape");
  await expect(dialog).toBeHidden();
  await expect(count).toHaveAttribute("aria-label", at(slideNo("Nothing to steal") + 1));
  await page.keyboard.press("/");
  await input.fill("");
  await page.keyboard.press("ArrowDown");
  await page.keyboard.press("ArrowDown");
  await expect(options.nth(2)).toHaveAttribute("aria-selected", "true");
  await page.keyboard.press("Enter");
  await expect(count).toHaveAttribute("aria-label", at(3));
  expect(errors).toEqual([]);
});

test("jumps to any slide from the dock's full-screen slide map", async ({ page }) => {
  const errors: string[] = [];
  page.on("pageerror", error => errors.push(error.message));
  const count = page.locator(CURRENT);
  const dialog = page.getByRole("dialog", { name: "Slide map" });
  const tiles = dialog.getByRole("button", { name: /^Go to slide \d+:/ });
  const button = page.getByRole("button", { name: "Slide map", exact: true });
  await page.goto("/gh-aw/cracktro/#actions-basics");
  await expect(dialog).toBeHidden();
  await expect(button).toHaveAttribute("aria-keyshortcuts", "G");

  // the map lists every slide, marks and focuses the current one, and a click jumps there
  await button.click();
  await expect(dialog).toBeVisible();
  await expect(tiles).toHaveCount(TOTAL);
  // each band is a region headed by its title and slide range, above its tiles
  const security = dialog.getByRole("region", { name: /^Security #/ });
  await expect(security.getByRole("heading", { level: 3 })).toHaveText(new RegExp(`^Security #${SECURITY}–\\d+$`));
  await expect(security.getByRole("button", { name: new RegExp(`^Go to slide ${SECURITY}:`) })).toBeVisible();
  // a column's examples are stacked below its pattern tile
  const kids = dialog.getByRole("group", { name: "Daily Improvers examples" });
  await expect(kids.getByRole("button", { name: new RegExp(`^Go to slide ${slideNo("Repo Assist")}:`) })).toBeVisible();
  const current = dialog.locator('[aria-current="true"]');
  await expect(current).toHaveAccessibleName(/^Go to slide 3:/);
  await expect(current).toBeFocused();
  await dialog.getByRole("button", { name: new RegExp(`^Go to slide ${SECURITY}:`) }).click();
  await expect(dialog).toBeHidden();
  await expect(count).toHaveAttribute("aria-label", at(SECURITY));

  // G opens it, Right then Enter picks the next slide, and Escape closes it without navigating
  await page.keyboard.press("g");
  await expect(dialog).toBeVisible();
  await page.keyboard.press("ArrowRight");
  await page.keyboard.press("Enter");
  await expect(dialog).toBeHidden();
  await expect(count).toHaveAttribute("aria-label", at(SECURITY + 1));
  await page.keyboard.press("g");
  await expect(dialog).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(dialog).toBeHidden();
  await expect(count).toHaveAttribute("aria-label", at(SECURITY + 1));
  expect(errors).toEqual([]);
});

test("moves down to the start of the next band and up keeping the horizontal position", async ({ page }) => {
  const count = page.locator(CURRENT);
  await page.goto("/gh-aw/cracktro/#github-agentic-workflows");
  await page.keyboard.press("ArrowDown");
  await expect(count).toHaveAttribute("aria-label", at(2));
  await expect(page.locator(".slide.active").getByRole("heading").first()).toHaveText("Agentic Workflows");
  await page.keyboard.press("Alt+ArrowRight");
  await expect(count).toHaveAttribute("aria-label", at(3));
  // from a plain interior slide, down lands on the first slide of the next band
  await page.keyboard.press("ArrowDown");
  await expect(count).toHaveAttribute("aria-label", at(SECURITY));
  // down walks the Continuous AI column first, then leaves for the first slide of the next band
  await page.goto(`/gh-aw/cracktro/#${slideId("CI/CD meetsContinuous AI")}`);
  await page.keyboard.press("ArrowDown");
  await expect(count).toHaveAttribute("aria-label", at(slideNo("Continuous AI")));
  await page.keyboard.press("ArrowDown");
  await expect(count).toHaveAttribute("aria-label", at(SECURITY));
  // left from a band header wraps to the last main-line slide of the band above (just before the header), skipping its column of examples
  await page.keyboard.press("Alt+ArrowLeft");
  await expect(count).toHaveAttribute("aria-label", at(SECURITY - 1));
  await page.keyboard.press("ArrowUp");
  await expect(count).toHaveAttribute("aria-label", at(1));
  await page.keyboard.press("ArrowUp");
  await expect(count).toHaveAttribute("aria-label", at(1));
  // up keeps the position, clamped to a shorter band's end; down always returns to a band's start
  await page.goto(`/gh-aw/cracktro/#${slideId("Continuous Red Teaming")}`);
  await expect(count).toHaveAttribute("aria-label", at(slideNo("Continuous Red Teaming")));
  await page.keyboard.press("ArrowUp");
  await expect(count).toHaveAttribute("aria-label", at(SECURITY - 1));
  await page.keyboard.press("PageUp");
  await expect(count).toHaveAttribute("aria-label", at(1));
  await page.keyboard.press("PageDown");
  await expect(count).toHaveAttribute("aria-label", at(2));
  await page.keyboard.press("PageDown");
  await expect(count).toHaveAttribute("aria-label", at(SECURITY));
  // Shift+Home returns to the first slide of the band
  await page.goto(`/gh-aw/cracktro/#${slideId("Continuous Red Teaming")}`);
  await page.keyboard.press("Shift+Home");
  await expect(count).toHaveAttribute("aria-label", at(SECURITY));
});

test("draws ZoomIt-style arrows and boxes that stay on their slide until cleared", async ({ page }) => {
  await page.goto(`/gh-aw/cracktro/#${slideId("Security")}`);
  const ink = page.locator(".slide.active .cr-ink g");
  const clear = page.getByRole("button", { name: "Clear drawings", exact: true });
  const stage = (await page.locator(".stage").boundingBox())!;
  const at = (fx: number, fy: number) => [stage.x + stage.width * fx, stage.y + stage.height * fy] as const;
  const drag = async (from: readonly [number, number], to: readonly [number, number]) => {
    await page.mouse.move(...from);
    await page.mouse.down();
    await page.mouse.move(...to, { steps: 4 });
    await page.mouse.up();
  };
  await expect(clear).toBeHidden();
  await page.getByRole("button", { name: "Draw arrows", exact: true }).click();
  await drag(at(0.3, 0.3), at(0.6, 0.6));
  await expect(ink).toHaveCount(1);
  // the arrow's head sits where the drag started (ZoomIt): its path starts at the tail and ends at the press point
  const [tx, ty, hx, hy] = ((await ink.first().locator("path").last().getAttribute("d")) || "").match(/[\d.]+/g)!.map(Number);
  for (const [got, want] of [
    [tx, 1152],
    [ty, 648],
    [hx, 576],
    [hy, 324],
  ])
    expect(Math.abs(got - want)).toBeLessThan(4);
  await expect(ink.first().locator("path").last()).toHaveAttribute("stroke", "#ffe135");
  await expect(clear).toBeVisible();
  // leaving draw mode, a Ctrl+drag draws a box on any slide
  await page.keyboard.press("Control+2");
  await page.keyboard.down("Control");
  await drag(at(0.1, 0.1), at(0.25, 0.2));
  await page.keyboard.up("Control");
  await expect(ink).toHaveCount(2);
  await expect(ink.last().locator("path").last()).toHaveAttribute("d", /Z$/);
  // drawings belong to their slide and survive navigation
  await page.keyboard.press("Alt+ArrowRight");
  await expect(ink).toHaveCount(0);
  await expect(clear).toBeHidden();
  await page.keyboard.press("Alt+ArrowLeft");
  await expect(ink).toHaveCount(2);
  await page.keyboard.press("Escape");
  await expect(ink).toHaveCount(0);
  await expect(clear).toBeHidden();
});

test("zooms around the pointer and clears zoom annotations when Escape exits zoom", async ({ page }) => {
  await page.goto(`/gh-aw/cracktro/?motion=0#${slideId("Security")}`);
  const stage = page.locator(".stage"),
    zoom = page.getByRole("button", { name: "Zoom", exact: true }),
    ink = page.locator(".slide.active .cr-ink g");
  const fittedStyle = await stage.getAttribute("style");
  const box = (await stage.boundingBox())!;
  const at = (fx: number, fy: number) => [box.x + box.width * fx, box.y + box.height * fy] as const;
  // Ctrl+1 zooms about the point under the pointer; + steps in, the wheel steps out
  await page.mouse.move(...at(0.25, 0.3));
  await page.keyboard.press("Control+1");
  await expect(zoom).toHaveAttribute("aria-pressed", "true");
  await expect(stage).toHaveAttribute("style", /translate\(4[78]\d(\.\d+)?px, 3[12]\d(\.\d+)?px\) scale\(2\)/);
  await page.keyboard.press("=");
  await expect(stage).toHaveAttribute("style", /\) scale\(2\.5\)/);
  await page.mouse.wheel(0, 100);
  await expect(stage).toHaveAttribute("style", /\) scale\(2\.217\)/);
  // ZoomIt-style panning keeps the slide point under the pointer, so a Ctrl+drag
  // starting where (600,300) sits unzoomed draws from (600,300) while zoomed
  const [sx, sy] = at(600 / 1920, 300 / 1080);
  await page.mouse.move(sx, sy);
  await page.keyboard.down("Control");
  await page.mouse.down();
  await page.mouse.move(sx + 60, sy + 40, { steps: 4 });
  await page.mouse.up();
  await page.keyboard.up("Control");
  await expect(ink).toHaveCount(1);
  const [l, t] = ((await ink.last().locator("path").last().getAttribute("d")) || "").match(/[\d.]+/g)!.map(Number);
  expect(Math.abs(l - 600) + Math.abs(t - 300)).toBeLessThan(4);
  await page.keyboard.press("Escape");
  await expect(zoom).toHaveAttribute("aria-pressed", "false");
  await expect(stage).toHaveAttribute("style", fittedStyle!);
  await expect(ink).toHaveCount(0);
});

test("gives every navigation button a keyboard shortcut", async ({ page }) => {
  const count = page.locator(CURRENT);
  await page.goto("/gh-aw/cracktro/#actions-basics");
  for (const name of ["First slide of the band", "Previous band", "Previous slide", "Next slide", "Next band", "Slide map", "Search slides (/)", "Toggle sound (M)"])
    await expect(page.getByRole("button", { name, exact: true })).toHaveAttribute("aria-keyshortcuts", /\S/);
  // every button (chrome, map tiles, header tiles, in-slide controls) has a title naming its shortcut
  const untitled = await page.locator("button:not(.cr-vnb, .cracktro-reader button), [data-go]").evaluateAll(els => els.filter(el => !/\(.+\)/.test(el.getAttribute("title") || "")).map(el => el.className));
  expect(untitled).toEqual([]);
  // Shift+Down switches bands even on a column head, landing on the next band's first slide; Shift+Up returns to where it started
  await page.keyboard.press("Shift+ArrowDown");
  await expect(count).toHaveAttribute("aria-label", at(SECURITY));
  await page.keyboard.press("Shift+ArrowUp");
  await expect(count).toHaveAttribute("aria-label", at(3));
  // a typed slide number then Enter jumps there
  for (const k of [...String(HANDOFFS), "Enter"]) await page.keyboard.press(k);
  await expect(count).toHaveAttribute("aria-label", at(HANDOFFS));
  // U returns from any example to its pattern
  const head = slideNo("Daily Improvers");
  await page.goto(`/gh-aw/cracktro/#${head + 2}`);
  await page.keyboard.press("u");
  await expect(count).toHaveAttribute("aria-label", at(head));
  // P opens a slide's original prompt; Escape closes it
  await page.goto(`/gh-aw/cracktro/#${slideId("Speech To Agent")}`);
  await page.keyboard.press("p");
  await expect(page.getByRole("dialog", { name: "Original prompt" })).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(page.getByRole("dialog", { name: "Original prompt" })).toBeHidden();
});

test("hangs CI reuse below workflow anatomy", async ({ page }) => {
  const parent = slideNo("Anatomy of a workflow");
  const child = slideNo("Eight pieces carry over, only the sandbox is new");
  const count = page.locator(CURRENT);
  await page.goto(`/gh-aw/cracktro/#${parent}`);
  await expect(page.getByRole("button", { name: "1 example below", exact: true })).toBeVisible();
  await page.keyboard.press("ArrowDown");
  await expect(count).toHaveAttribute("aria-label", at(child));
  await expect(page.locator(".slide.active").getByRole("heading").first()).toHaveText("Eight pieces carry over, only the sandbox is new");
  await page.keyboard.press("ArrowUp");
  await expect(count).toHaveAttribute("aria-label", at(parent));
  await page.locator(".cr-vnb").click();
  await expect(count).toHaveAttribute("aria-label", at(child));
  await page.getByRole("button", { name: "Back to the pattern", exact: true }).click();
  await expect(count).toHaveAttribute("aria-label", at(parent));
  await page.getByRole("button", { name: "Slide map", exact: true }).click();
  const kids = page.getByRole("group", { name: "Anatomy of a workflow examples", exact: true });
  await expect(kids.getByRole("button", { name: new RegExp(`^Go to slide ${child}:`) })).toBeVisible();
});

test("keeps the CI reuse card text inside its cards", async ({ page }) => {
  await page.goto(`/gh-aw/cracktro/#${slideId("Eight pieces carry over, only the sandbox is new")}`);
  await page.evaluate(() => document.fonts.ready);
  const overflowing = await page.locator(".cwa-card h3, .cwa-card code, .cwa-job, .cwa-steps").evaluateAll(els => els.filter(el => el.scrollWidth > el.clientWidth).map(el => el.textContent));
  expect(overflowing).toEqual([]);
});

test("walks a pattern's column of examples with up/down and hints at it from the toolbar", async ({ page }) => {
  const count = page.locator(CURRENT);
  const vnb = page.locator(".cr-vnb");
  const head = slideNo("Daily Improvers");
  const first = slideNo("Repo Assist");
  const last = slideNo("Go Fan");
  const n = last - head;
  await page.goto(`/gh-aw/cracktro/#${slideId("Speech To Agent")}`);
  await expect(vnb).toBeHidden();
  // Right from an example of the previous column continues from its pattern to the next main-line slide
  await page.goto(`/gh-aw/cracktro/#${slideId("Decide · Draft · Record")}`);
  await page.keyboard.press("Alt+ArrowRight");
  await expect(count).toHaveAttribute("aria-label", at(slideNo("Issues as intent")));
  await page.keyboard.press("Alt+ArrowRight");
  await expect(count).toHaveAttribute("aria-label", at(head));
  // the head lights a toolbar button hinting that a column of examples lies below
  await expect(page.getByRole("button", { name: `${n} examples below` })).toBeVisible();
  await expect(vnb).toHaveText(`${n}`);
  await page.keyboard.press("ArrowDown");
  await expect(count).toHaveAttribute("aria-label", at(first));
  await expect(page.locator(".slide.active").getByRole("heading").first()).toHaveText("Repo Assist");
  await expect(vnb).toHaveText(`1/${n}`);
  await page.keyboard.press("ArrowUp");
  await expect(count).toHaveAttribute("aria-label", at(head));
  // the toolbar button steps down the column; Right from an example rejoins the main line
  await vnb.click();
  await vnb.click();
  await expect(count).toHaveAttribute("aria-label", at(head + 2));
  await page.keyboard.press("Alt+ArrowRight");
  await expect(count).toHaveAttribute("aria-label", at(last + 1));
  await expect(vnb).toBeHidden();
  // Left from the main line skips the column back to its head
  await page.keyboard.press("Alt+ArrowLeft");
  await expect(count).toHaveAttribute("aria-label", at(head));
  // on the last example the button leads back up to the pattern
  await page.goto(`/gh-aw/cracktro/#${last}`);
  await page.getByRole("button", { name: "Back to the pattern" }).click();
  await expect(count).toHaveAttribute("aria-label", at(head));
  // past the bottom of the column, Down moves on to the next band (trust the process)
  await page.goto(`/gh-aw/cracktro/#${last}`);
  await expect(count).toHaveAttribute("aria-label", at(last));
  await page.keyboard.press("ArrowDown");
  await expect(count).toHaveAttribute("aria-label", at(slideNo("For PMs") + 1));
});

test("swaps the slide dots for arrows on narrow screens", async ({ page }) => {
  await page.setViewportSize({ width: 480, height: 720 });
  await page.goto("/gh-aw/cracktro/#github-agentic-workflows");
  await expect(page.getByRole("button", { name: "Slide 1", exact: true })).toBeHidden();
  const prev = page.getByRole("button", { name: "Previous slide", exact: true });
  const next = page.getByRole("button", { name: "Next slide", exact: true });
  await expect(prev).toBeDisabled();
  await next.click();
  await expect(page.locator(CURRENT)).toHaveAttribute("aria-label", at(2));
  // clicks in the gaps between the arrows do not fall through to the slide click handler
  const nb = (await page.getByRole("button", { name: "Next band", exact: true }).boundingBox())!;
  await page.mouse.click(nb.x - 3, nb.y + nb.height / 2);
  await expect(page.locator(CURRENT)).toHaveAttribute("aria-label", at(2));
  await prev.click();
  await expect(page.locator(CURRENT)).toHaveAttribute("aria-label", at(1));

  await page.setViewportSize({ width: 1280, height: 720 });
  await expect(page.getByRole("button", { name: "Slide 1", exact: true })).toBeVisible();
  await expect(next).toBeHidden();
  await expect(page.getByRole("button", { name: "Previous band", exact: true })).toBeHidden();
  await expect(page.getByRole("button", { name: "Next band", exact: true })).toBeHidden();
});

test("jumps between bands with the compact track buttons", async ({ page }) => {
  const count = page.locator(CURRENT);
  const prevBand = page.getByRole("button", { name: "Previous band", exact: true });
  const nextBand = page.getByRole("button", { name: "Next band", exact: true });
  await page.setViewportSize({ width: 320, height: 640 });
  await page.goto("/gh-aw/cracktro/#github-agentic-workflows");
  await expect(prevBand).toBeDisabled();
  await expect(nextBand).toBeEnabled();
  await nextBand.click();
  await expect(count).toHaveAttribute("aria-label", at(2));
  // from an interior slide, next band opens the band below at its start, previous band returns to the
  // remembered position, and the first button returns to the band's start
  const interior = slideNo("Anatomy of a workflow");
  const lineStartBtn = page.getByRole("button", { name: "First slide of the band", exact: true });
  await page.goto(`/gh-aw/cracktro/#${interior}`);
  await expect(count).toHaveAttribute("aria-label", at(interior));
  await expect(lineStartBtn).toBeEnabled();
  await nextBand.click();
  await expect(count).toHaveAttribute("aria-label", at(SECURITY));
  await prevBand.click();
  await expect(count).toHaveAttribute("aria-label", at(interior));
  await lineStartBtn.click();
  await expect(count).toHaveAttribute("aria-label", at(2));
  await expect(lineStartBtn).toBeDisabled();
  await prevBand.click();
  await expect(count).toHaveAttribute("aria-label", at(1));
  await expect(prevBand).toBeDisabled();
  await page.goto(`/gh-aw/cracktro/#${TOTAL}`);
  await expect(count).toHaveAttribute("aria-label", at(TOTAL));
  await expect(nextBand).toBeDisabled();
  await expect(page.getByRole("button", { name: "Next slide", exact: true })).toBeDisabled();
  await expect(prevBand).toBeEnabled();
  // keyboard activation of a focused button navigates exactly once
  await page.goto("/gh-aw/cracktro/#actions-basics");
  await expect(count).toHaveAttribute("aria-label", at(3));
  await nextBand.focus();
  await page.keyboard.press("Enter");
  await expect(count).toHaveAttribute("aria-label", at(SECURITY + 1));

  // at 320px the five arrows pack right-aligned beneath the notes, map, search and sound row
  const rects = (sel: string) =>
    page.locator(sel).evaluateAll(els =>
      els.map(e => {
        const r = e.getBoundingClientRect();
        return { left: r.left, right: r.right, top: r.top, bottom: r.bottom };
      })
    );
  const arrowBoxes = await rects(".cr-arrows button");
  const toolBoxes = await rects(".cr-ntb, .cr-smb, .cr-fzb, .cr-snd");
  expect(arrowBoxes).toHaveLength(5);
  expect(toolBoxes).toHaveLength(4);
  for (let i = 1; i < 5; i++) expect(arrowBoxes[i].left).toBeGreaterThan(arrowBoxes[i - 1].right);
  const toolRight = Math.max(...toolBoxes.map(b => b.right));
  expect(Math.abs(arrowBoxes[4].right - toolRight)).toBeLessThanOrEqual(1);
  expect(toolRight).toBeLessThanOrEqual(320);
  expect(arrowBoxes[0].left).toBeGreaterThanOrEqual(0);
  expect(Math.min(...arrowBoxes.map(b => b.top))).toBeGreaterThanOrEqual(Math.max(...toolBoxes.map(b => b.bottom)));
  // kiosk and the column button extend that row to the left, inside the screen and clear of every dock control and each other
  await page.goto(`/gh-aw/cracktro/#${slideId("Daily Improvers")}`);
  await expect(page.locator(".cr-vnb")).toBeVisible();
  const raised = await page.evaluate(() =>
    [".cr-ksb", ".cr-vnb", ".cr-arrows button", ".cr-ntb", ".cr-smb", ".cr-fzb", ".cr-snd"]
      .flatMap(s => [...document.querySelectorAll(s)])
      .map(e => {
        const r = e.getBoundingClientRect();
        return { left: r.left, right: r.right, top: r.top, bottom: r.bottom };
      })
  );
  const overlap = (a: (typeof raised)[0], b: (typeof raised)[0]) => a.left < b.right && b.left < a.right && a.top < b.bottom && b.top < a.bottom;
  for (const [i, box] of raised.slice(0, 2).entries()) {
    expect(box.left).toBeGreaterThanOrEqual(0);
    expect(box.right).toBeLessThanOrEqual(320);
    for (const other of raised.slice(i + 1)) expect(overlap(box, other)).toBe(false);
  }
});

test("animates the compact arrows into the right-aligned dock unless motion is reduced", async ({ page }) => {
  await page.emulateMedia({ reducedMotion: "no-preference" });
  await page.setViewportSize({ width: 600, height: 720 });
  await page.goto("/gh-aw/cracktro/#github-agentic-workflows");
  const arrows = page.locator(".cr-arrows");
  const transition = () =>
    arrows.evaluate(el => {
      const cs = getComputedStyle(el);
      const props = cs.transitionProperty.split(", ");
      return props.includes("transform") ? cs.transitionDuration.split(", ")[props.indexOf("transform")] : "none";
    });
  await expect.poll(transition).toBe("0.45s");
  await expect(page.locator(".cr-snd")).toHaveCSS("transition-property", /bottom/);
  await page.emulateMedia({ reducedMotion: "reduce" });
  await expect.poll(transition).toBe("none");
});

test.describe("compact navigation on touch screens", () => {
  test.use({ hasTouch: true, viewport: { width: 320, height: 640 } });

  test("navigates once per tap and cancels the touch defaults", async ({ page }) => {
    const count = page.locator(CURRENT);
    await page.goto("/gh-aw/cracktro/#actions-basics");
    await expect(count).toHaveAttribute("aria-label", at(3));
    await page.getByRole("button", { name: "Next slide", exact: true }).tap();
    await expect(count).toHaveAttribute("aria-label", at(slideNo("Anatomy of a workflow")));
    await page.getByRole("button", { name: "Next band", exact: true }).tap();
    await expect(count).toHaveAttribute("aria-label", at(SECURITY));

    // rapid taps: every touchend is cancelled (no synthetic click, no double-tap zoom), never reaches
    // the window swipe handlers, and moves exactly one band per tap
    const result = await page.evaluate(() => {
      const btn = document.querySelector('[aria-label="Previous band"]') as HTMLButtonElement;
      const seen: string[] = [];
      for (const type of ["touchstart", "touchend"]) addEventListener(type, () => seen.push(type));
      const r = btn.getBoundingClientRect();
      const fire = (type: string) => {
        const t = new Touch({ identifier: 1, target: btn, clientX: r.left + r.width / 2, clientY: r.top + r.height / 2 });
        const e = new TouchEvent(type, { bubbles: true, cancelable: true, touches: type === "touchend" ? [] : [t], changedTouches: [t] });
        btn.dispatchEvent(e);
        return e.defaultPrevented;
      };
      const prevented: boolean[] = [];
      for (let i = 0; i < 2; i++) {
        fire("touchstart");
        prevented.push(fire("touchend"));
      }
      return { prevented, seen, count: document.querySelector('.cr-dots button.on[aria-label^="Slide "]')!.getAttribute("aria-label") };
    });
    expect(result.prevented).toEqual([true, true]);
    expect(result.seen).toEqual([]);
    expect(result.count).toBe(at(1));
    await expect(count).toHaveAttribute("aria-label", at(1));
    await expect(page.locator(".cr-arrows")).toHaveCSS("touch-action", "manipulation");
  });

  test("never moves on a click, swipes between slides, opens band-header tiles on tap and pinches to the map", async ({ page }) => {
    const count = page.locator(CURRENT);
    await page.goto(`/gh-aw/cracktro/#${SECURITY + 1}`);
    await expect(count).toHaveAttribute("aria-label", at(SECURITY + 1));
    // a click anywhere on the slide (either side) keeps the slide
    await page.mouse.click(300, 300);
    await page.mouse.click(20, 300);
    await expect(count).toHaveAttribute("aria-label", at(SECURITY + 1));

    const swipe = (dx: number, dy: number, fingers = 1) =>
      page.evaluate(
        ([dx, dy, fingers]) => {
          const el = document.querySelector(".slide.active")!;
          const touches = (x: number, y: number) => Array.from({ length: fingers }, (_, i) => new Touch({ identifier: i, target: el, clientX: x + i * 40, clientY: y }));
          el.dispatchEvent(new TouchEvent("touchstart", { bubbles: true, cancelable: true, touches: touches(160, 300), changedTouches: touches(160, 300) }));
          el.dispatchEvent(new TouchEvent("touchend", { bubbles: true, cancelable: true, touches: [], changedTouches: touches(160 + dx, 300 + dy) }));
        },
        [dx, dy, fingers]
      );
    await swipe(-120, 0);
    await expect(count).toHaveAttribute("aria-label", at(SECURITY + 2));
    await swipe(120, 0);
    await expect(count).toHaveAttribute("aria-label", at(SECURITY + 1));
    // a two-finger gesture (pinch) is not a swipe
    await swipe(-120, 0, 2);
    await expect(count).toHaveAttribute("aria-label", at(SECURITY + 1));
    await swipe(120, 0);
    await expect(count).toHaveAttribute("aria-label", at(SECURITY));

    // tapping a band-header tile opens its slide exactly once and cancels the synthetic click
    const tile = page.locator(".slide.active .bh-row li[data-go]").nth(1);
    const target = Number(await tile.getAttribute("data-go")) + 1;
    await tile.tap();
    await expect(count).toHaveAttribute("aria-label", at(target));

    // pinching in (two fingers closing) zooms out to the slide map
    await page.evaluate(() => {
      const el = document.querySelector(".slide.active")!;
      const two = (gap: number) => [0, 1].map(i => new Touch({ identifier: i, target: el, clientX: 160 + (i ? gap : -gap), clientY: 300 }));
      el.dispatchEvent(new TouchEvent("touchstart", { bubbles: true, touches: two(100), changedTouches: two(100) }));
      el.dispatchEvent(new TouchEvent("touchmove", { bubbles: true, touches: two(40), changedTouches: two(40) }));
      el.dispatchEvent(new TouchEvent("touchend", { bubbles: true, touches: [], changedTouches: two(40) }));
    });
    await expect(page.locator("dialog.cr-smp")).toBeVisible();
  });

  test("claims WebKit's two-finger pinch before the map opens, without blocking native zoom elsewhere", async ({ page }) => {
    await page.addInitScript(() => {
      // Enable the WebKit path in the Chromium test project.
      if (!("GestureEvent" in window)) Object.defineProperty(window, "GestureEvent", { value: Event });
    });
    await page.goto("/gh-aw/cracktro/#security");
    const canceled = await page.evaluate(() => {
      const slide = document.querySelector(".slide.active")!;
      const input = document.createElement("input");
      slide.append(input);
      const touch = (id: number, x: number, target = slide) => new Touch({ identifier: id, target, clientX: x, clientY: 300 });
      const send = (type: string, touches: Touch[], target = slide) => !target.dispatchEvent(new TouchEvent(type, { bubbles: true, cancelable: true, touches }));
      const gesture = (type: string) => !slide.dispatchEvent(new Event(type, { bubbles: true, cancelable: true }));
      const pair = [touch(0, 60), touch(1, 260)];
      const first = send("touchstart", pair.slice(0, 1));
      const second = send("touchstart", pair);
      const start = gesture("gesturestart");
      const beforeThreshold = send("touchmove", [touch(0, 70), touch(1, 250)]);
      const change = gesture("gesturechange");
      const openedEarly = document.querySelector<HTMLDialogElement>("dialog.cr-smp")!.open;
      send("touchcancel", []);
      const afterCancel = gesture("gesturechange");
      const mixed = send("touchstart", [touch(0, 60, input), pair[1]]);
      send("touchcancel", []);
      Object.defineProperty(window.visualViewport, "scale", { configurable: true, value: 2 });
      const zoomed = send("touchstart", pair);
      send("touchcancel", []);
      Reflect.deleteProperty(window.visualViewport, "scale");
      send("touchstart", pair);
      const inward = send("touchmove", [touch(0, 120), touch(1, 200)]);
      const afterOpen = send("touchmove", [touch(0, 130), touch(1, 190)]);
      send("touchend", [], document.querySelector("dialog.cr-smp")!);
      const afterEnd = gesture("gesturechange");
      return { first, second, start, beforeThreshold, change, openedEarly, afterCancel, mixed, zoomed, inward, afterOpen, afterEnd };
    });
    expect(canceled).toEqual({
      first: false,
      second: true,
      start: true,
      beforeThreshold: true,
      change: true,
      openedEarly: false,
      afterCancel: false,
      mixed: false,
      zoomed: false,
      inward: true,
      afterOpen: true,
      afterEnd: false,
    });
    await expect(page.locator("dialog.cr-smp")).toBeVisible();
  });

  test("dims the idle toolbar without swallowing the first tap or hiding keyboard focus", async ({ page }) => {
    const count = page.locator(CURRENT);
    const arrows = page.locator(".cr-arrows");
    const sound = page.locator(".cr-snd");
    await page.goto("/gh-aw/cracktro/#actions-basics");
    await expect(count).toHaveAttribute("aria-label", at(3));
    await expect(arrows).toHaveCSS("opacity", "1");
    await expect(page.locator("body")).toHaveClass(/\bnav-idle\b/, { timeout: 5000 });
    await expect(arrows).toHaveCSS("opacity", "0.4");
    await expect(sound).toHaveCSS("opacity", "0.4");
    // the first tap on a dimmed button both wakes the toolbar and navigates, exactly once
    await page.getByRole("button", { name: "Next slide", exact: true }).tap();
    await expect(count).toHaveAttribute("aria-label", at(slideNo("Anatomy of a workflow")));
    await expect(page.locator("body")).not.toHaveClass(/\bnav-idle\b/);
    await expect(arrows).toHaveCSS("opacity", "1");
    // a keyboard-focused control stays fully readable while the rest of the toolbar dims again
    await page.keyboard.press("Shift");
    await page.getByRole("button", { name: "Next band", exact: true }).focus();
    await expect(page.locator("body")).toHaveClass(/\bnav-idle\b/, { timeout: 5000 });
    await expect(arrows).toHaveCSS("opacity", "1");
    await expect(sound).toHaveCSS("opacity", "0.4");
  });
});

test("draws edge to edge on phones and keeps the wide-screen dock opaque", async ({ page }) => {
  await page.goto("/gh-aw/cracktro/#github-agentic-workflows");
  await expect(page.locator('meta[name="viewport"]')).toHaveAttribute("content", /viewport-fit=cover/);
  await expect(page.locator('meta[name="apple-mobile-web-app-capable"]')).toHaveAttribute("content", "yes");
  await expect(page.locator('meta[name="apple-mobile-web-app-status-bar-style"]')).toHaveAttribute("content", "black-translucent");
  // the dim only applies to the compact (phone) toolbar
  await page.evaluate(() => document.body.classList.add("nav-idle"));
  await expect(page.locator(".cr-snd")).toHaveCSS("opacity", "1");
});

test("gives button clicks subtle feedback without doubling navigation sounds", async ({ page }) => {
  await page.goto(`/gh-aw/cracktro/#${HANDOFFS}`);
  await expect(page.locator(CURRENT)).toHaveAttribute("aria-label", at(HANDOFFS));
  await page.evaluate(() => {
    const w = window as unknown as { sfx: { ui(kind: string): void }; uiKinds: string[] };
    w.uiKinds = [];
    w.sfx.ui = kind => w.uiKinds.push(kind);
  });
  const kinds = () => page.evaluate(() => (window as unknown as { uiKinds: string[] }).uiKinds);
  const notes = page.getByRole("button", { name: "Toggle speaker notes (N)", exact: true });
  await notes.click();
  await expect.poll(kinds).toEqual(["on"]);
  await notes.click();
  await expect.poll(kinds).toEqual(["on", "off"]);
  // a dot click moves the slide: its whoosh is the feedback, so no extra button tick
  await page.getByRole("button", { name: `Slide ${HANDOFFS + 1}`, exact: true }).click();
  await expect(page.locator(CURRENT)).toHaveAttribute("aria-label", at(HANDOFFS + 1));
  await page.evaluate(() => new Promise(r => setTimeout(r, 50)));
  expect(await kinds()).toEqual(["on", "off"]);
  // scripted clicks are not user feedback
  await notes.evaluate(b => (b as HTMLButtonElement).click());
  await page.evaluate(() => new Promise(r => setTimeout(r, 50)));
  expect(await kinds()).toEqual(["on", "off"]);
});

test("starts the slide-change whoosh silent instead of with a full-scale bass burst", async ({ page }) => {
  await page.goto("/gh-aw/cracktro/#github-agentic-workflows");
  // render one slide change offline: a GainNode passes at full gain until its first scheduled event,
  // so an oscillator started before its envelope used to blast an unshaped burst that clicks phone speakers
  const level = await page.evaluate(async () => {
    const SR = 48000;
    const w = window as unknown as { AudioContext: unknown; sfx: { slide(dir: number, music?: string): void } };
    let ac: OfflineAudioContext | undefined;
    w.AudioContext = class extends OfflineAudioContext {
      constructor() {
        super(1, SR, SR);
        ac = this;
      }
      resume() {
        return Promise.resolve();
      }
    };
    w.sfx.slide(1);
    const d = (await ac!.startRendering()).getChannelData(0);
    let peak = 0,
      jump = 0,
      early = 0;
    for (let i = 1; i < d.length; i++) {
      const v = Math.abs(d[i]);
      peak = Math.max(peak, v);
      jump = Math.max(jump, Math.abs(d[i] - d[i - 1]));
      if (i >= 0.1 * SR && i < 0.135 * SR) early = Math.max(early, v);
    }
    return { peak, jump, early };
  });
  expect(level.peak).toBeGreaterThan(0.01);
  expect(level.early).toBeLessThan(0.02);
  expect(level.jump).toBeLessThan(0.05);
  expect(level.peak).toBeLessThan(0.3);
});

test("walks the choose-your-own-workflow wizard from the dock to a generated prompt", async ({ page }) => {
  const errors: string[] = [];
  page.on("pageerror", e => errors.push(e.message));
  await page.goto(`/gh-aw/cracktro/#${SLIDES[0].id}`);
  await expect(page.locator(".cr-wzb")).toHaveAttribute("title", /\(W\)/);
  await page.keyboard.press("w");
  const dlg = page.locator("dialog.wz");
  await expect(dlg).toBeVisible();
  await page.keyboard.press("Enter");
  await expect(dlg.locator(".wz-page .wz-h")).toHaveText(["Why do you set out?"]);
  await page.keyboard.press("ArrowRight");
  await expect(dlg.locator(".wz-page .wz-pno")).toHaveText(["PAGE 14"]);
  // keyboard focus survives the page turn and Up/Down move between the choice cards
  await expect(dlg.locator(".wz-page .wz-h")).toBeFocused();
  const cards = dlg.locator(".wz-page .wz-c:visible");
  await cards.first().focus();
  await page.keyboard.press("ArrowDown");
  await expect(cards.nth(1)).toBeFocused();
  await page.keyboard.press("1");
  await expect(dlg.locator(".wz-page .wz-h")).toHaveText(["When does your agent wake?"]);
  for (const no of [42, 58, 77]) {
    await page.keyboard.press("ArrowRight");
    await expect(dlg.locator(".wz-page .wz-pno")).toHaveText([`PAGE ${no}`]);
  }
  await page.keyboard.press("1");
  const prompt = dlg.locator(".wz-scrollp pre");
  await expect(prompt).toContainText("The purpose of the workflow is:");
  await expect(dlg.locator(".wz-tale")).not.toContainText("..");
  await page.keyboard.press("Escape");
  await expect(dlg).toBeHidden();
  expect(errors).toEqual([]);
});

test("ships local assets with the docs and links to the talk from the footer", async ({ page, request }) => {
  await page.goto("/gh-aw/");
  await page.locator(".site-footer").getByRole("link", { name: "Interactive talk", exact: true }).click();
  await expect(page).toHaveURL(new RegExp(`/gh-aw/cracktro/#${SLIDES[0].id}$`));

  const assets = [
    "runtime.js",
    "measurements.js",
    "pdf.js",
    "cracktro-LICENSE.txt",
    "captions.js",
    "voice/index.js",
    "voice/finale.webm",
    "wizard-data.js",
    "wizard.js",
    `deck/${SLIDES[0].id}.js`,
    "deck.js",
    "fonts/MonaspaceNeonVF.woff",
    "fonts/MonaspaceNeonVF.pdf.json",
    "fonts/Monaspace-LICENSE.txt",
    "../fonts/MonaSansVF.woff2",
    "../fonts/MonaSansVF.pdf.json",
    "assets/avatars/mona.jpg",
    "assets/avatars/ducky.jpg",
  ];
  for (const asset of assets) {
    const response = await request.get(`/gh-aw/cracktro/${asset}`);
    expect(response.ok(), asset).toBe(true);
    expect((await response.body()).length, asset).toBeGreaterThan(0);
    expect(response.headers()["content-type"], asset).not.toContain("text/html");
  }
  await page.evaluate(() => document.fonts.ready);
  expect(await page.evaluate(() => document.fonts.check('16px "Monaspace Neon"'))).toBe(true);
});

test("generates the kiosk closed captions from slides.md, in deck order, as one inert script", () => {
  const run = (source: string) => readGeneratedAssignment<{ scripts: Record<string, string[]>; reading: CracktroDeck.ReadingIndex }>(source, "CracktroCaptions");
  const { scripts, reading } = run(renderCaptions(SLIDES));
  expect(Object.keys(scripts)).toEqual(SLIDES.map(slide => slide.id));
  for (const { id, heading, summary, captions } of SLIDES) {
    expect(scripts[id], id).toEqual(captions);
    expect(reading[id], id).toMatchObject({ heading, summary: summary.replace(/^Band header \([^)]*\):\s*/, "") });
  }
  const hostile = parseSlides(["### A {#a}", "#### Summary", "First.", "#### Keywords", "k", "#### Captions", "- </script>\u2028x", '- `${x}` & "q"'].join("\n"));
  const source = renderCaptions(hostile);
  expect(source).not.toMatch(/<\/script|\u2028/);
  expect(run(source).scripts).toEqual({ a: ["</script>\u2028x", '`${x}` & "q"'] });
});

test("opens the release's reading view with the authored slide summary", async ({ page }) => {
  const slide = SLIDES[0];
  await page.goto(`/gh-aw/cracktro/#${slide.id}`);
  await page.getByRole("button", { name: "Accessibility settings", exact: true }).focus();
  await page.keyboard.press("Enter");
  await page.getByRole("dialog", { name: "Accessibility settings" }).getByRole("button", { name: "Low vision reading view" }).click();
  const reader = page.getByRole("main", { name: "Low vision reading view" });
  await expect(reader.getByRole("heading", { name: slide.heading, exact: true })).toBeFocused();
  await expect(reader).toContainText(slide.summary);
  await expect(page.locator(".stage")).toBeHidden();
  await reader.getByRole("button", { name: "Back to stage" }).click();
  await expect(reader).toBeHidden();
  await expect(page.locator(".stage")).toBeVisible();
});

test("lists every slide and reports the voice track in sync at runtime", async ({ page }) => {
  await page.goto("/gh-aw/cracktro/");
  const { list, sync } = await page.evaluate(() => {
    const deck = CracktroDeck.deck()!;
    return { list: deck.list(), sync: deck.voiceSync() };
  });
  expect(list.map(s => s.id)).toEqual(SLIDES.map(slide => slide.id));
  expect(list.map(s => s.index)).toEqual(SLIDES.map((_, i) => i));
  expect(list.every(s => s.voice === "synced")).toBe(true);
  expect(sync).toMatchObject({ ok: true, captions: true, stale: [], missing: [], unverified: [], orphans: [] });
  expect(sync.synced).toEqual(SLIDES.map(slide => slide.id));
});

test("keeps published CAO slide links working after the split", async ({ page }) => {
  await page.goto("/gh-aw/cracktro/#at-128-701-repos-you-cant-watch-runs-only-aggregates&tour=executive");
  await expect(page).toHaveURL(/#hyperscale-agentics&tour=executive$/);
  await page.goto("/gh-aw/cracktro/?slide=one-control-repo-rolls-each-campaign-out-to-every-enrolled-org");
  await expect(page).toHaveURL(/#centralized-campaigns$/);
});

test("counts the in-slide steps of every stepped slide for the toolbar step indicator", async ({ page }) => {
  await page.goto("/gh-aw/cracktro/");
  const invalid = await page.evaluate(() =>
    CracktroDeck.deck()!.slides.flatMap(slide => {
      if (!slide.onNext) return [];
      const steps = slide.steps?.();
      return steps?.length === 2 && steps.every(Number.isFinite) ? [] : [slide.id];
    })
  );
  expect(invalid).toEqual([]);
});

test("preserves step navigation on Nothing to steal with reduced motion", async ({ page }) => {
  const id = slideId("Nothing to steal");
  await page.goto(`/gh-aw/cracktro/#${id}`);
  const indicator = page.locator(".cr-stp");
  await expect(indicator.locator("i")).toHaveCount(3);
  await expect(indicator.locator("i.d")).toHaveCount(0);

  for (let step = 1; step <= 3; step++) {
    await page.keyboard.press("ArrowRight");
    await expect(page).toHaveURL(new RegExp(`#${id}$`));
    await expect(indicator.locator("i.d")).toHaveCount(step);
  }

  await page.keyboard.press("ArrowRight");
  await expect(page).not.toHaveURL(new RegExp(`#${id}$`));
  await page.keyboard.press("Alt+ArrowLeft");
  await expect(page).toHaveURL(new RegExp(`#${id}$`));
  await expect(indicator.locator("i.d")).toHaveCount(3);
});

test("publishes a social card for link previews", async ({ page, request }) => {
  await page.goto("/gh-aw/cracktro/");
  const image = "https://github.github.com/gh-aw/cracktro/og-image.png";
  await expect(page.locator('meta[property="og:image"]')).toHaveAttribute("content", image);
  await expect(page.locator('meta[name="twitter:image"]')).toHaveAttribute("content", image);
  await expect(page.locator('meta[name="twitter:card"]')).toHaveAttribute("content", "summary_large_image");
  const response = await request.get("/gh-aw/cracktro/og-image.png");
  expect(response.ok()).toBe(true);
  expect(response.headers()["content-type"]).toContain("image/png");
});

// Show evidence panels: [slide heading, panel title, pinned code-view permalink or generated-item
// link, then a generated item's pinned source permalink]. Regenerate with prepare_cracktro.mjs --tool evidence.
// (repin rewrites these permalinks; mine --apply adds item links).
const EVIDENCE_PERMALINKS: [string, string, string, string?][] = [
  ["GitHub Actions, in five steps", "A real plain Actions workflow", "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/agent-local-settings-security.yml?plain=1#L6-L15"],
  ["CI/CD meetsContinuous AI", "A real agent job in a compiled lock file", "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/go-fan.lock.yml?plain=1#L580-L588"],
  ["Anatomy of a workflow", "A real workflow: front matter, then prompt", "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/dev.md?plain=1#L21-L30"],
  ["Eight pieces carry over, only the sandbox is new", "A real custom Actions job", "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/ace-editor.md?plain=1#L21-L30"],
  ["Turn Intent to Workflows", "A real compiled lock file header", "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/go-fan.lock.yml?plain=1#L20-L22"],
  [
    "Workflows evolve. Runs select.",
    "Real evals and an A/B experiment",
    "https://github.com/github/gh-aw/issues/35160",
    "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/go-fan.md?plain=1#L43-L49",
  ],
  [
    "Turn Workflows to Value",
    "A real value report prompt",
    "https://github.com/github/gh-aw/issues/38301",
    "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/objective-impact-report.md?plain=1#L62-L65",
  ],
  ["Ask once. The agent picks the guide.", "The real routing agent", "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/agents/agentic-workflows.md?plain=1#L1-L10"],
  ["Personas test the guide. Agent fixes it.", "Real persona: Backend Engineer", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/agent-persona-explorer.md?plain=1#L105-L107"],
  ["Personas test the guide. Agent fixes it.", "Real persona: Frontend Developer", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/agent-persona-explorer.md?plain=1#L106-L108"],
  ["Personas test the guide. Agent fixes it.", "Real persona: DevOps Engineer", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/agent-persona-explorer.md?plain=1#L107-L109"],
  ["Personas test the guide. Agent fixes it.", "Real persona: QA Tester", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/agent-persona-explorer.md?plain=1#L108-L110"],
  ["Personas test the guide. Agent fixes it.", "Real persona: Product Manager", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/agent-persona-explorer.md?plain=1#L109-L111"],
  ["Personas test the guide. Agent fixes it.", "Real persona: Program Manager", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/agent-persona-explorer.md?plain=1#L110-L112"],
  ["Personas test the guide. Agent fixes it.", "Real persona: Designer", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/agent-persona-explorer.md?plain=1#L111-L113"],
  ["Personas test the guide. Agent fixes it.", "Real persona: Legal / Compliance", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/agent-persona-explorer.md?plain=1#L112-L114"],
  ["Personas test the guide. Agent fixes it.", "Real persona: Information Worker", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/agent-persona-explorer.md?plain=1#L113-L115"],
  ["Personas test the guide. Agent fixes it.", "Real daily trigger", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/agent-persona-explorer.md?plain=1#L4-L7"],
  ["Personas test the guide. Agent fixes it.", "Real persona-evaluator call", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/agent-persona-explorer.md?plain=1#L217-L221"],
  ["Personas test the guide. Agent fixes it.", "Real five score dimensions", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/agent-persona-explorer.md?plain=1#L202-L208"],
  ["Personas test the guide. Agent fixes it.", "Real prefix probe", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/agent-persona-explorer.md?plain=1#L248-L253"],
  ["Personas test the guide. Agent fixes it.", "Real report issue output", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/agent-persona-explorer.md?plain=1#L47-L53"],
  [
    "Personas test the guide. Agent fixes it.",
    "Real persona and prefix evals",
    "https://github.com/github/gh-aw/issues/48034",
    "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/agent-persona-explorer.md?plain=1#L64-L70",
  ],
  ["Personas test the guide. Agent fixes it.", "Real 8,000-byte budget", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/agent-persona-explorer.md?plain=1#L83-L90"],
  ["Untrusted in, sandboxed run, only declared writes out", "Real sandbox and declared writes", "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/firewall-escape.md?plain=1#L38-L47"],
  ["Integrity filtering", "A real minimum-integrity filter", "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/pr-sous-chef.md?plain=1#L47-L52"],
  ["Nothing to steal", "A real micro-VM agent sandbox", "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/smoke-work-queue.md?plain=1#L18-L21"],
  [
    "Safe outputs",
    "Real safe-outputs: declared writes, with limits",
    "https://github.com/github/gh-aw/issues/67839",
    "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/semantic-function-refactor.md?plain=1#L25-L34",
  ],
  ["Extend writes without handing the agent a token", "A real custom safe job", "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/daily-choice-test.md?plain=1#L40-L47"],
  ["Token efficiency is security", "Real routing on the GitHub provider", "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/auto-triage-issues.md?plain=1#L19-L24"],
  ["Need-to-know enclaves", "The documented enclaves contract", "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/docs/src/content/docs/experimental/enclaves.md?plain=1#L6-L8"],
  ["Model-checked", "A real daily model check", "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/daily-workflow-security-model.md?plain=1#L6-L9"],
  [
    "At 128 factories, a person still makes every merge",
    "A real issue handed to a coding agent",
    "https://github.com/github/gh-aw/issues/73121#issuecomment-6593839401",
    "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/issue-monster.md?plain=1#L4-L13",
  ],
  ["Repo Assist", "Real scheduled task pick", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/docs/src/content/docs/gallery/maintaining-repos.md?plain=1#L16-L18"],
  ["Repo Assist", "Real labelling task", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/aw/maintainer.md?plain=1#L93-L95"],
  ["Repo Assist", "Real label allowlist", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/aw/maintainer.md?plain=1#L131-L134"],
  ["Repo Assist", "Real investigation task", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/aw/maintainer.md?plain=1#L96-L98"],
  ["Repo Assist", "Real substantive comment", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/aw/maintainer.md?plain=1#L13-L16"],
  ["Repo Assist", "Real stale PR task", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/aw/maintainer.md?plain=1#L99-L101"],
  ["Repo Assist", "Real stale PR nudge", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/aw/maintainer.md?plain=1#L126-L132"],
  ["Repo Assist", "Real performance task", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/aw/maintainer.md?plain=1#L102-L104"],
  ["Repo Assist", "Real draft PR rule", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/aw/maintainer.md?plain=1#L142-L145"],
  ["Repo Assist", "Real testing task", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/aw/maintainer.md?plain=1#L103-L105"],
  ["Repo Assist", "Real validated draft PR", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/aw/maintainer.md?plain=1#L160-L167"],
  ["Repo Assist", "Real maintainer review", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/docs/src/content/docs/gallery/maintaining-repos.md?plain=1#L24-L28"],
  [
    "Slash commands compile into guarded triggers",
    "Real slash and label commands",
    "https://github.com/github/gh-aw/issues/21087",
    "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/cloclo.md?plain=1#L4-L10",
  ],
  ["Issue statuses", "Real status safe output", "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/auto-triage-issues.md?plain=1#L89-L92"],
  ["Pull Request Review²", "Real draft-to-ready rule", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/aw/triggers.md?plain=1#L57-L59"],
  ["Pull Request Review²", "Real reviewer trigger model", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/aw/pr-reviewer.md?plain=1#L12-L21"],
  ["Pull Request Review²", "Real skills reviewer", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/mattpocock-skills-reviewer.md?plain=1#L67-L72"],
  [
    "Pull Request Review²",
    "Real ready-for-review trigger",
    "https://github.com/github/gh-aw/pull/85096#discussion_r4818089394",
    "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/pr-code-quality-reviewer.md?plain=1#L6-L13",
  ],
  ["Pull Request Review²", "Real test quality reviewer", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/test-quality-sentinel.md?plain=1#L4-L8"],
  ["Pull Request Review²", "Real Sous Chef schedule", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/pr-sous-chef.md?plain=1#L9-L16"],
  ["Pull Request Review²", "Real Copilot fix brief", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/pr-sous-chef.md?plain=1#L154-L157"],
  ["Pull Request Review²", "Real maintainer hand-off", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/pr-sous-chef.md?plain=1#L199-L201"],
  ["Pull Request Review²", "Real no-approve verdicts", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/pr-code-quality-reviewer.md?plain=1#L91-L97"],
  ["Ponytail Reviewer", "Real ready-for-review trigger", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/ponytail-reviewer.md?plain=1#L6-L15"],
  ["Ponytail Reviewer", "Real lean-only prompt", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/ponytail-reviewer.md?plain=1#L123-L126"],
  [
    "Ponytail Reviewer",
    "Real comment-only review",
    "https://github.com/github/gh-aw/pull/85096#discussion_r4818060680",
    "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/ponytail-reviewer.md?plain=1#L95-L100",
  ],
  ["Ponytail Reviewer", "Real @copilot handoff", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/pr-sous-chef.md?plain=1#L274-L279"],
  ["Ponytail Reviewer", "Real Lean already noop", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/ponytail-reviewer.md?plain=1#L129-L131"],
  ["Issues as intent", "Real debug request", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/docs/src/content/docs/reference/custom-agent-for-aw.mdx?plain=1#L86-L92"],
  ["Issues as intent", "Real debug.md agent", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/docs/src/content/docs/reference/custom-agent-for-aw.mdx?plain=1#L94-L96"],
  ["Issues as intent", "Real redaction rule", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/aw/debug-agentic-workflow.md?plain=1#L32-L34"],
  ["Issues as intent", "Real /plan command", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/plan.md?plain=1#L4-L10"],
  ["Issues as intent", "Real Copilot assignment", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/docs/src/content/docs/reference/copilot-cloud-agent.mdx?plain=1#L41-L47"],
  ["Issues as intent", "Real Copilot pull request", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/docs/src/content/docs/reference/copilot-cloud-agent.mdx?plain=1#L91-L95"],
  ["Issues as intent", "Real agentic reviewer", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/pr-code-quality-reviewer.md?plain=1#L4-L8"],
  ["Issues as intent", "Real human hand-off", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/pr-sous-chef.md?plain=1#L154-L157"],
  ["Issues as intent", "Real merged closures", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/daily-community-attribution.md?plain=1#L169-L176"],
  ["Issues as intent", "Real failing run", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/aw/debug-bootstrap.md?plain=1#L13-L19"],
  ["Issues as intent", "Real private evidence", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/aw/debug-bootstrap.md?plain=1#L141-L149"],
  ["Daily Improvers", "Real nightly detector", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/duplicate-code-detector.md?plain=1#L4-L9"],
  ["Daily Improvers", "Real Copilot assignment", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/docs/src/content/docs/patterns/research-plan-assign-ops.md?plain=1#L71-L73"],
  ["Daily Improvers", "Real issue assigned to Copilot", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/docs/src/content/docs/patterns/research-plan-assign-ops.md?plain=1#L129-L137"],
  ["Daily Improvers", "Real draft pull request output", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/duplicate-code-detector.md?plain=1#L45-L50"],
  ["Daily Improvers", "Real human merge", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/docs/src/content/docs/patterns/research-plan-assign-ops.md?plain=1#L101-L103"],
  ["Daily Improvers", "Real review and refine", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/docs/src/content/docs/patterns/research-plan-assign-ops.md?plain=1#L105-L107"],
  ["Daily Improvers", "Real .go and .cjs scan scope", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/duplicate-code-detector.md?plain=1#L96-L101"],
  ["Cost management", "Real cost levers in one frontmatter", "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/example-workflow-analyzer.md?plain=1#L6-L15"],
  ["Cost guardrails", "Real execution controls and a daily budget", "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/ai-moderator.md?plain=1#L23-L29"],
  ["Budget steering", "The real token-steering setting", "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/docs/src/content/docs/reference/frontmatter-full.md?plain=1#L2937-L2941"],
  ["Model routing", "A real routed workflow", "https://github.com/github/gh-aw/pull/31676", "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/daily-doc-updater.md?plain=1#L40-L43"],
  [
    "Adaptive routing",
    "Real adaptive routing, switched on",
    "https://github.com/github/gh-aw/pull/85208",
    "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/daily-go-test-parallelizer.md?plain=1#L14-L17",
  ],
  ["DeterministicOps", "A real deterministic data step", "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/workflow-health-manager.md?plain=1#L42-L50"],
  ["CLI vs MCP", "Real gh-proxy and cli-proxy tools", "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/org-health-report.md?plain=1#L18-L21"],
  [
    "Inlined Skills & Agents",
    "A real inline agent on a smaller model",
    "https://github.com/github/gh-aw/issues/53026",
    "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/code-simplifier.md?plain=1#L288-L292",
  ],
  ["Any agent, any provider", "Real engine and model provider", "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/cloclo.md?plain=1#L30-L33"],
  ["Bring your own key", "A real bring-your-own-key provider", "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/smoke-copilot-aoai-apikey.md?plain=1#L26-L32"],
  ["MCP through the gateway", "A real MCP server with an integrity floor", "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/auto-triage-issues.md?plain=1#L36-L42"],
  ["Read the hits, not the files", "The documented indexing job", "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/docs/src/content/docs/experimental/qmd.md?plain=1#L69-L74"],
  ["Precision checkout", "A real sparse checkout", "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/pr-sous-chef.md?plain=1#L31-L35"],
  [
    "Compose workflows from shared parts: review once, reuse everywhere",
    "Real imports with inputs",
    "https://github.com/github/gh-aw/issues/27191",
    "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/daily-doc-healer.md?plain=1#L16-L23",
  ],
  ["Skills install on demand and show up in the session", "Real skills-reviewer trigger", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/mattpocock-skills-reviewer.md?plain=1#L29-L38"],
  ["Skills install on demand and show up in the session", "Real run-started message", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/mattpocock-skills-reviewer.md?plain=1#L60-L64"],
  [
    "Skills install on demand and show up in the session",
    "Real skill-prefixed review comment",
    "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/mattpocock-skills-reviewer.md?plain=1#L254-L258",
  ],
  ["Skills install on demand and show up in the session", "Real @copilot mention allowlist", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/mattpocock-skills-reviewer.md?plain=1#L57-L59"],
  ["Skills install on demand and show up in the session", "Real follow-up contract", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/mattpocock-skills-reviewer.md?plain=1#L86-L88"],
  ["Skills install on demand and show up in the session", "Real commit-pinned skills", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/mattpocock-skills-reviewer.md?plain=1#L66-L72"],
  [
    "Skills install on demand and show up in the session",
    "Real skill.inventory event",
    "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/docs/src/content/docs/specs/unified-agent-session-specification.md?plain=1#L1080-L1082",
  ],
  ["Skills install on demand and show up in the session", "Real Copilot engine", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/mattpocock-skills-reviewer.md?plain=1#L9-L13"],
  [
    "Skills install on demand and show up in the session",
    "Real skill.invoked event",
    "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/docs/src/content/docs/specs/unified-agent-session-specification.md?plain=1#L1083-L1085",
  ],
  ["Skills install on demand and show up in the session", "Real review-comment safe output", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/mattpocock-skills-reviewer.md?plain=1#L49-L56"],
  [
    "Skills install on demand and show up in the session",
    "Real OpenTelemetry session logs",
    "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/docs/src/content/docs/reference/compiler-enterprise-environment-controls.md?plain=1#L152-L157",
  ],
  ["Skills in review", "Skills reviewer trigger", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/mattpocock-skills-reviewer.md?plain=1#L30-L37"],
  ["Skills in review", "Skill inventory and invoked events", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/docs/src/content/docs/specs/acs-agbom-implementation-specification.md?plain=1#L156-L158"],
  ["Skills in review", "Reviewer footer and outputs", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/mattpocock-skills-reviewer.md?plain=1#L60-L66"],
  ["Skills in review", "Skill-tagged inline comment", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/mattpocock-skills-reviewer.md?plain=1#L252-L255"],
  ["Skills in review", "Comments ask @copilot", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/mattpocock-skills-reviewer.md?plain=1#L256-L258"],
  ["Skills in review", "Sentry and Grafana exporters", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/shared/otlp.md?plain=1#L6-L13"],
  ["Instructions Janitor", "Real daily janitor trigger", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/instructions-janitor.md?plain=1#L3-L5"],
  ["Instructions Janitor", "Real release change audit", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/instructions-janitor.md?plain=1#L114-L123"],
  ["Instructions Janitor", "Real byte and line count", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/instructions-janitor.md?plain=1#L128-L136"],
  ["Instructions Janitor", "Real prefix-end marker rule", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/instructions-janitor.md?plain=1#L138-L145"],
  ["Instructions Janitor", "Real duplicate consolidation", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/instructions-janitor.md?plain=1#L157-L166"],
  ["Instructions Janitor", "Real 400-line split rule", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/instructions-janitor.md?plain=1#L146-L151"],
  ["Instructions Janitor", "Real [instructions] pull request", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/instructions-janitor.md?plain=1#L19-L28"],
  ["Instructions Janitor", "Real no-op when clean", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/instructions-janitor.md?plain=1#L191-L197"],
  [
    "Fuzzy schedules",
    "A real fuzzy daily schedule",
    "https://github.com/github/gh-aw/pull/83891",
    "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/actions-aw-lint-rule-minter.md?plain=1#L5-L8",
  ],
  [
    "Don’t Run the Agent",
    "A real cheap gate before the agent",
    "https://github.com/github/gh-aw/issues/55615",
    "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/daily-trajectory-grader-implementer.md?plain=1#L9-L12",
  ],
  ["It’s ok to say no(op)", "Real honest outcomes", "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/ci-front-door-researcher.md?plain=1#L33-L38"],
  ["Agent memory", "Real cache and repository memory", "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/firewall-escape.md?plain=1#L59-L64"],
  ["Memory with a History", "A real ledger table", "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/audit-workflows.md?plain=1#L40-L45"],
  ["Durable execution", "A real request-continuation", "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/audit-workflows.md?plain=1#L89-L91"],
  ["Agents Trigger Agents", "A real dispatch to a worker agent", "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/code-scanning-dispatcher.md?plain=1#L45-L50"],
  ["Safe outputs expire so human attention does not", "Real outputs that carry their own end", "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/daily-news.md?plain=1#L65-L69"],
  [
    "Agents that debug agents",
    "A real agent that debugs agents",
    "https://github.com/github/gh-aw/issues/51034",
    "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/aw-failure-investigator.md?plain=1#L380-L384",
  ],
  ["Agents that debug agents", "Real agentic-workflows tool", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/shared/meta-analysis-base.md?plain=1#L17-L23"],
  ["Agents that debug agents", "Real logs tool", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/docs/src/content/docs/reference/gh-aw-as-mcp-server.md?plain=1#L130-L135"],
  ["Agents that debug agents", "Real audit call", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/aw-failure-investigator.md?plain=1#L413-L415"],
  ["Agents that debug agents", "Real report-missing-tool output", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/docs/src/content/docs/reference/safe-outputs.md?plain=1#L1626-L1634"],
  ["Agents that debug agents", "Real audit Key Findings", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/docs/src/content/docs/reference/audit.md?plain=1#L236-L240"],
  ["Agents that debug agents", "Real bash allow-list", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/docs/src/content/docs/reference/tools.md?plain=1#L49-L59"],
  ["Agents that debug agents", "Real MCP compile", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/docs/src/content/docs/guides/repo-factory.md?plain=1#L264-L266"],
  ["Agents that debug agents", "Real audit-diff comparison", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/aw-failure-investigator.md?plain=1#L417-L423"],
  [
    "A/B test the agent. Guardrails can veto the winner.",
    "A real experiment scored by a grader",
    "https://github.com/github/gh-aw/issues/53332",
    "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/go-fan.md?plain=1#L52-L58",
  ],
  ["Grade the session, not just the answer", "Graders read one recorded session", "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/docs/src/content/docs/experimental/grader-catalog.md?plain=1#L6-L10"],
  ["Delivered is not adopted", "Value counts decisions, never delivery", "https://github.com/github/gh-aw/blob/9d843dfa22e4be2b3cc635f354ca6d8072e2c863/docs/src/content/docs/reference/delivery-adoption.md?plain=1#L92-L97"],
  [
    "Turn Intent into Value",
    "The real workflow's deterministic check",
    "https://github.com/github/gh-aw/pull/63949",
    "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/schema-feature-coverage.md?plain=1#L54-L60",
  ],
  ["Audit & Optimize", "Real workflow health manager", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/workflow-health-manager.md?plain=1#L2-L11"],
  ["Audit & Optimize", "Real audit-first optimizer route", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/aw/optimize-agentic-workflow.md?plain=1#L40-L47"],
  ["Audit & Optimize", "A real audit-and-optimize agent", "https://github.com/github/gh-aw/issues/42631", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/q.md?plain=1#L65-L71"],
  ["Audit & Optimize", "Real human review before merge", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/docs/src/content/docs/introduction/how-they-work.mdx?plain=1#L63-L67"],
  ["Audit & Optimize", "Real health tiers", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/workflow-health-manager.md?plain=1#L129-L135"],
  ["Audit & Optimize", "Real gh aw audit", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/docs/src/content/docs/reference/audit.md?plain=1#L8-L12"],
  ["Audit & Optimize", "Real cost-driver checks", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/aw/optimize-agentic-workflow.md?plain=1#L55-L60"],
  ["Audit & Optimize", "Real edit-and-recompile steps", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/aw/optimize-agentic-workflow.md?plain=1#L114-L119"],
  ["Continuous Red Teaming", "Real AWF sandbox", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/firewall-escape.md?plain=1#L38-L40"],
  ["Continuous Red Teaming", "Real Great Escapi", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/firewall-escape.md?plain=1#L4-L9"],
  ["Continuous Red Teaming", "Real Squid egress proxy", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/docs/src/content/docs/introduction/architecture.mdx?plain=1#L189-L191"],
  ["Continuous Red Teaming", "Real attack-surface brief", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/firewall-escape.md?plain=1#L259-L262"],
  ["Continuous Red Teaming", "Real allowed host", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/firewall-escape.md?plain=1#L33-L36"],
  ["Continuous Red Teaming", "Real escape check", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/firewall-escape.md?plain=1#L299-L302"],
  ["Continuous Red Teaming", "Real escape memory", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/firewall-escape.md?plain=1#L361-L370"],
  ["Continuous Red Teaming", "Real findings report", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/firewall-escape.md?plain=1#L42-L47"],
  [
    "People stay accountable: the agent only proposes",
    "A real staged, screened workflow",
    "https://github.com/github/gh-aw/issues/44185",
    "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/designer-drift-audit.md?plain=1#L20-L24",
  ],
  [
    "Agentic workflows compile to plain Actions, so everything you run Actions on still applies",
    "A real lock file: the write job",
    "https://github.com/github/gh-aw/blob/77d4eda69671e9c55efa179a80e12a62771b3da3/.github/workflows/daily-assign-issue-to-user.lock.yml?plain=1#L2544-L2554",
  ],
  [
    "One trace id follows a task across three repositories and a rerun",
    "Episode and hop attributes",
    "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/docs/src/content/docs/reference/open-telemetry-attributes.mdx?plain=1#L238-L245",
  ],
  ["Agentic jobs answer to the same rules as any other job", "A real job held by a protected environment", "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/release.md?plain=1#L584-L588"],
  [
    "Every job runs on your runners, and the compiler enforces it",
    "Documented self-hosted runner enforcement",
    "https://github.com/github/gh-aw/blob/35a5c7d9b3196830ad3e5d90b2d5c83f30b6d949/docs/src/content/docs/reference/self-hosted-runners.md?plain=1#L15-L23",
  ],
  ["Every gate must agree before an agent's request becomes a write", "A real shared GitHub App import", "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/shared/app-config.md?plain=1#L1-L6"],
  ["OIDC token broker", "The documented broker exchange", "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/docs/src/content/docs/experimental/token-broker.md?plain=1#L54-L61"],
  ["Hyperscale Agentics", "A real shared OTLP import", "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/shared/otlp.md?plain=1#L6-L14"],
  [
    "One dispatcher, one repo per worker, one mission per prompt",
    "Real dispatcher: only the listed worker, once per run",
    "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/code-scanning-dispatcher.md?plain=1#L45-L50",
  ],
  [
    "AW maintenance",
    "Real failure triage: duplicates folded into one issue",
    "https://github.com/github/gh-aw/issues/52195",
    "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/aw-failure-investigator.md?plain=1#L50-L55",
  ],
  ["Session data lake", "The specified redaction boundary", "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/docs/src/content/docs/specs/unified-agent-session-specification.md?plain=1#L515-L521"],
  [
    "Agents find your costliest workflow in one read-only query",
    "Real optimizer: one costly workflow per weekday",
    "https://github.com/github/gh-aw/issues/66609",
    "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/agentic-token-optimizer.md?plain=1#L2-L6",
  ],
  ["Connectors", "A real workflow importing a connector", "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/smoke-issues.md?plain=1#L19-L23"],
  ["Entra trades OIDC for Azure tokens", "A real engine on Azure with no stored key", "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/smoke-azure-codex.md?plain=1#L14-L21"],
  [
    "Outside events arrive verified, batched and untrusted",
    "A documented gateway subscription",
    "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/docs/src/content/docs/reference/webhook-triggers.mdx?plain=1#L44-L53",
  ],
  ["Your traces go to your collector", "Documented organisation-wide OTLP defaults", "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/docs/src/content/docs/reference/open-telemetry.mdx?plain=1#L101-L110"],
  ["SBOM and AgBOM", "The documented SSDF toolchain inventories", "https://github.com/github/gh-aw/blob/7487bb645b50708dd784c99a8919f6c27752f02c/docs/src/content/docs/reference/ssdf.md?plain=1#L91-L99"],
  ["Issue Monster", "Real deep-report issues", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/deep-report.md?plain=1#L60-L66"],
  ["Issue Monster", "Real aw-failures issues", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/aw-failure-investigator.md?plain=1#L44-L49"],
  ["Issue Monster", "Real lint-monster outputs", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/lint-monster.md?plain=1#L73-L81"],
  ["Issue Monster", "Real refactor issues", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/semantic-function-refactor.md?plain=1#L32-L36"],
  ["Issue Monster", "Real cli-consistency issues", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/cli-consistency-checker.md?plain=1#L85-L89"],
  ["Issue Monster", "Real open pull request gate", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/issue-monster.md?plain=1#L11-L14"],
  ["Issue Monster", "Real green build gate", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/issue-monster.md?plain=1#L15-L21"],
  ["Issue Monster", "Real rate limit gate", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/issue-monster.md?plain=1#L594-L597"],
  ["Issue Monster", "Real cookie queue", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/issue-monster.md?plain=1#L146-L149"],
  ["Issue Monster", "Real 15-minute schedule", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/issue-monster.md?plain=1#L8-L10"],
  ["Issue Monster", "Real issue scoring", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/issue-monster.md?plain=1#L414-L422"],
  ["Issue Monster", "Real retry block", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/issue-monster.md?plain=1#L390-L397"],
  ["Issue Monster", "Real Issue Monster prompt", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/issue-monster.md?plain=1#L570-L576"],
  [
    "Issue Monster",
    "Real assign-to-agent gate",
    "https://github.com/github/gh-aw/issues/73121#issuecomment-6564988519",
    "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/issue-monster.md?plain=1#L546-L552",
  ],
  ["Research · Assign · Observe", "Real deep research agent", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/copilot-cli-deep-research.md?plain=1#L82-L84"],
  ["Research · Assign · Observe", "Real repository read tools", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/copilot-cli-deep-research.md?plain=1#L38-L47"],
  ["Research · Assign · Observe", "Real research issue output", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/copilot-cli-deep-research.md?plain=1#L22-L27"],
  ["Research · Assign · Observe", "Real Issue Monster definition", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/issue-monster.md?plain=1#L2-L4"],
  ["Research · Assign · Observe", "Real Copilot assignment", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/issue-monster.md?plain=1#L727-L733"],
  ["Research · Assign · Observe", "Real human PR review", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/docs/src/content/docs/reference/compliance-patterns.md?plain=1#L14-L18"],
  ["Research · Assign · Observe", "Real review and merge", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/docs/src/content/docs/patterns/research-plan-assign-ops.md?plain=1#L101-L103"],
  ["Research · Assign · Observe", "Real OTLP export", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/shared/otlp.md?plain=1#L6-L14"],
  ["Research · Assign · Observe", "Real benchmark history", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/daily-cli-performance.md?plain=1#L45-L51"],
  ["Hunt · Falsify · Fix", "Real repo snapshot", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/daily-vulnhunter-scan.md?plain=1#L52-L56"],
  ["Hunt · Falsify · Fix", "Real source-only filter", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/daily-vulnhunter-scan.md?plain=1#L57-L60"],
  ["Hunt · Falsify · Fix", "Real risk ranking", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/daily-vulnhunter-scan.md?plain=1#L63-L72"],
  ["Hunt · Falsify · Fix", "Real bounded scan scope", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/daily-vulnhunter-scan.md?plain=1#L80-L84"],
  ["Hunt · Falsify · Fix", "Real daily schedule", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/daily-vulnhunter-scan.md?plain=1#L6-L8"],
  ["Hunt · Falsify · Fix", "Real rotating window", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/daily-vulnhunter-scan.md?plain=1#L86-L93"],
  ["Hunt · Falsify · Fix", "Real falsification step", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/daily-vulnhunter-scan.md?plain=1#L185-L190"],
  ["Hunt · Falsify · Fix", "Real noop rule", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/daily-vulnhunter-scan.md?plain=1#L191-L193"],
  [
    "Hunt · Falsify · Fix",
    "Real VulnHunter issue",
    "https://github.com/github/gh-aw/issues/47940",
    "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/daily-vulnhunter-scan.md?plain=1#L133-L138",
  ],
  ["Hunt · Falsify · Fix", "Real Copilot fix", "https://github.com/github/gh-aw/pull/47957"],
  ["Hunt · Falsify · Fix", "Real VulnHunter prompt", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/daily-vulnhunter-scan.md?plain=1#L164-L167"],
  ["Hunt · Falsify · Fix", "Real Copilot assignment", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/issue-monster.md?plain=1#L547-L551"],
  ["Hunt · Falsify · Fix", "Real maintainer review", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/docs/src/content/docs/patterns/research-plan-assign-ops.md?plain=1#L99-L103"],
  ["Query · Ask · Grow", "Real OTel advisor", "https://github.com/github/gh-aw/blob/60f2c075c10ca57d2a6111b285228b24d516480d/.github/workflows/daily-otel-instrumentation-advisor.md?plain=1#L35-L43"],
  ["Query · Ask · Grow", "Real one-issue output", "https://github.com/github/gh-aw/blob/60f2c075c10ca57d2a6111b285228b24d516480d/.github/workflows/daily-otel-instrumentation-advisor.md?plain=1#L20-L26"],
  [
    "Query · Ask · Grow",
    "Real Copilot pull request",
    "https://github.com/github/gh-aw/pull/32340",
    "https://github.com/github/gh-aw/blob/60f2c075c10ca57d2a6111b285228b24d516480d/.github/workflows/daily-otel-instrumentation-advisor.md?plain=1#L178-L183",
  ],
  ["Query · Ask · Grow", "Real OTLP span export", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/aw/otel.md?plain=1#L13-L19"],
  ["Query · Ask · Grow", "Real live-span sampler", "https://github.com/github/gh-aw/blob/60f2c075c10ca57d2a6111b285228b24d516480d/.github/workflows/daily-otel-instrumentation-advisor.md?plain=1#L260-L265"],
  ["Query · Ask · Grow", "Real DevOps questions", "https://github.com/github/gh-aw/blob/60f2c075c10ca57d2a6111b285228b24d516480d/.github/workflows/daily-otel-instrumentation-advisor.md?plain=1#L83-L88"],
  ["Instrument · Debug · Repeat", "Real station scope", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/go-logger.md?plain=1#L38-L42"],
  ["Instrument · Debug · Repeat", "Real session limits", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/go-logger.md?plain=1#L214-L219"],
  ["Instrument · Debug · Repeat", "Real logbook entry", "https://github.com/github/gh-aw/pull/30747", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/go-logger.md?plain=1#L23-L28"],
  ["Instrument · Debug · Repeat", "Real manifest predicate", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/go-logger.md?plain=1#L59-L63"],
  ["Instrument · Debug · Repeat", "Real DEBUG rerun", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/docs/src/content/docs/troubleshooting/common-issues.md?plain=1#L415-L422"],
  ["Dreaming", "Real review mining", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/linter-miner.md?plain=1#L220-L222"],
  ["Dreaming", "Real session insights", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/copilot-session-insights.md?plain=1#L3-L8"],
  ["Dreaming", "Real issue clustering", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/aw-issue-clustering.md?plain=1#L2-L7"],
  ["Dreaming", "Real PR conversation mining", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/copilot-pr-nlp-analysis.md?plain=1#L3-L8"],
  ["Dreaming", "Real failed-run mining", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/aw-failure-investigator.md?plain=1#L380-L385"],
  ["Dreaming", "Real token audit", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/agentic-token-audit.md?plain=1#L117-L121"],
  ["Dreaming", "Real dreaming workflow", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/weekly-git-simulator-dreaming.md?plain=1#L3-L8"],
  ["Dreaming", "Real repeated-pattern hunt", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/linter-miner.md?plain=1#L222-L224"],
  ["Dreaming", "Real failure clusters", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/aw-failure-investigator.md?plain=1#L403-L407"],
  ["Dreaming", "Real turns analysis", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/agentic-token-optimizer.md?plain=1#L195-L197"],
  ["Dreaming", "Real linter PR output", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/linter-miner.md?plain=1#L72-L78"],
  ["Dreaming", "Real workflow opportunities", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/repo-audit-analyzer.md?plain=1#L346-L352"],
  ["Dreaming", "Real prompt efficiency check", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/agentic-token-optimizer.md?plain=1#L256-L261"],
  ["Dreaming", "Real skill evolution", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/evoskill-evolver.md?plain=1#L3-L9"],
  ["Mine · Refine · Apply", "Real Linter Miner trigger", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/linter-miner.md?plain=1#L2-L6"],
  ["Mine · Refine · Apply", "Real mining brief", "https://github.com/github/gh-aw/issues/49601", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/linter-miner.md?plain=1#L220-L224"],
  ["Mine · Refine · Apply", "Real analyzer draft PR", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/linter-miner.md?plain=1#L73-L79"],
  ["Mine · Refine · Apply", "Real analyzer review", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/linter-miner.md?plain=1#L94-L100"],
  ["Mine · Refine · Apply", "Real review-thread list", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/pr-sous-chef.md?plain=1#L287-L290"],
  ["Mine · Refine · Apply", "Real @copilot fix request", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/pr-sous-chef.md?plain=1#L274-L278"],
  ["Mine · Refine · Apply", "Real CI fix follow-up", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/pr-sous-chef.md?plain=1#L301-L305"],
  ["Mine · Refine · Apply", "Real LintMonster trigger", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/lint-monster.md?plain=1#L4-L8"],
  ["Mine · Refine · Apply", "Real lint categories", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/lint-monster.md?plain=1#L138-L141"],
  [
    "Mine · Refine · Apply",
    "Real cleanup assignment",
    "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/docs/src/content/docs/blog/2026-06-26-custom-linters-sergo-linter-miner-and-lintmonster.md?plain=1#L124-L127",
  ],
  [
    "Mine · Refine · Apply",
    "Real cleanup merges",
    "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/docs/src/content/docs/blog/2026-06-26-custom-linters-sergo-linter-miner-and-lintmonster.md?plain=1#L147-L151",
  ],
  ["Explore · Reuse · Lint", "Real Sergo strategy log", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/sergo.md?plain=1#L137-L140"],
  ["Explore · Reuse · Lint", "Real Sergo analysis step", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/sergo.md?plain=1#L121-L124"],
  ["Explore · Reuse · Lint", "Real Sergo fix PRs", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/sergo.md?plain=1#L28-L35"],
  ["Explore · Reuse · Lint", "Real strategy split", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/sergo.md?plain=1#L111-L114"],
  ["Semantic clustering", "Real refactoring agent", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/semantic-function-refactor.md?plain=1#L3-L7"],
  ["Semantic clustering", "Real function packet", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/semantic-function-refactor.md?plain=1#L82-L86"],
  ["Semantic clustering", "Real duplicate rule", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/semantic-function-refactor.md?plain=1#L134-L136"],
  ["Semantic clustering", "Real validator moves", "https://github.com/github/gh-aw/pull/30770"],
  [
    "Semantic clustering",
    "Real YAML outlier",
    "https://github.com/github/gh-aw/issues/30711",
    "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/semantic-function-refactor.md?plain=1#L133-L136",
  ],
  ["Semantic clustering", "Real refactor issue output", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/semantic-function-refactor.md?plain=1#L32-L36"],
  ["Spec · Model · Test", "Real work-queue guarantees", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/docs/src/content/docs/specs/work-queue-specification.md?plain=1#L477-L481"],
  ["Spec · Model · Test", "Real TLA+ model setup", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/aw/tla.md?plain=1#L32-L36"],
  ["Spec · Model · Test", "Real bounded TLC check", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/aw/tla.md?plain=1#L38-L46"],
  ["Spec · Model · Test", "Real daily TLC workflow", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/daily-work-queue-formal-verification.md?plain=1#L2-L10"],
  ["Spec · Model · Test", "Real negative controls", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/aw/tla.md?plain=1#L48-L54"],
  ["Spec · Model · Test", "Real traces become tests", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/daily-tlc-test-expert.md?plain=1#L174-L180"],
  ["Spec · Model · Test", "Real Go and JS engines", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/docs/src/content/docs/specs/work-queue-specification.md?plain=1#L13-L17"],
  ["Spec · Model · Test", "Real shared conformance fixtures", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/docs/src/content/docs/specs/work-queue-specification.md?plain=1#L466-L471"],
  ["Two workers, one git log: only the up-to-date claim can win", "One log, serialized by compare-and-swap", "https://github.com/github/gh-aw/blob/cd23057907b20a8525aef8ff4ffddf7ca44190f6/specs/work-queue/README.md?plain=1#L21-L22"],
  ["Two workers, one git log: only the up-to-date claim can win", "The mutant that must fail (v3 model)", "https://github.com/github/gh-aw/blob/219e660c534def0401aa4e069c79d7b7cf954146/specs/work-queue/README.md?plain=1#L1645-L1645"],
  ["Go Fan", "Real weekday schedule", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/go-fan.md?plain=1#L2-L5"],
  ["Go Fan", "Real go.mod pick", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/go-fan.md?plain=1#L101-L105"],
  ["Go Fan", "Real Go Fan workflow", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/go-fan.md?plain=1#L29-L35"],
  ["Go Fan", "Real upstream research", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/go-fan.md?plain=1#L195-L199"],
  ["Go Fan", "Real usage analysis", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/go-fan.md?plain=1#L221-L229"],
  ["Go Fan", "Real Go Fan review recommendations", "https://github.com/github/gh-aw/issues/45415", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/go-fan.md?plain=1#L19-L26"],
  ["Go Fan", "Real Copilot assignment", "https://github.com/github/gh-aw/issues/45415#issuecomment-4968544314"],
  ["Go Fan", "Real Copilot pull request", "https://github.com/github/gh-aw/pull/45450"],
  ["Go Fan", "Real human review", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/docs/src/content/docs/gallery/dependency-analysis.md?plain=1#L21-L23"],
  ["Go Fan", "Real merged fix", "https://github.com/github/gh-aw/pull/42945"],
  ["Terminal Stylist", "Real daily schedule", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/terminal-stylist.md?plain=1#L5-L8"],
  ["Terminal Stylist", "Real stylist role", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/terminal-stylist.md?plain=1#L46-L48"],
  ["Terminal Stylist", "Real one-issue output", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/terminal-stylist.md?plain=1#L37-L41"],
  ["Terminal Stylist", "Real Scooby Doo hand-off", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/scooby-doo-worker.md?plain=1#L58-L64"],
  ["Terminal Stylist", "Real Copilot pull request", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/scooby-doo-worker.md?plain=1#L117-L122"],
  ["Terminal Stylist", "Real human review", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/docs/src/content/docs/reference/compliance-patterns.md?plain=1#L14-L18"],
  ["Terminal Stylist", "Real human merge", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/docs/src/content/docs/patterns/research-plan-assign-ops.md?plain=1#L8-L10"],
  ["Terminal Stylist", "Real pkg/ scan", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/terminal-stylist.md?plain=1#L90-L95"],
  ["Terminal Stylist", "Real console audit", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/terminal-stylist.md?plain=1#L106-L114"],
  ["Terminal Stylist", "Real recheck and dedupe", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/terminal-stylist.md?plain=1#L138-L141"],
  ["Delight", "Real daily schedule", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/delight.md?plain=1#L2-L5"],
  ["Delight", "Real Issue Monster query", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/issue-monster.md?plain=1#L146-L148"],
  ["Delight", "Real Copilot hand-off", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/issue-monster.md?plain=1#L546-L551"],
  ["Delight", "Real cookie safe output", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/delight.md?plain=1#L25-L32"],
  ["Delight", "Real plan prefix", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/plan.md?plain=1#L32-L36"],
  ["Delight", "Real one-file task template", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/delight.md?plain=1#L452-L458"],
  ["Delight", "Real one-issue report", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/delight.md?plain=1#L510-L512"],
  ["Delight", "Real one-file rule", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/delight.md?plain=1#L504-L508"],
  ["Delight", "Real tasks inside the report", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/delight.md?plain=1#L443-L448"],
  [
    "Continuous Web Accessibility",
    "Real accessibility audit step",
    "https://github.com/github/gh-aw/issues/51530",
    "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/daily-multi-device-docs-tester.md?plain=1#L233-L238",
  ],
  ["Continuous Web Accessibility", "Real severity triage", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/daily-multi-device-docs-tester.md?plain=1#L246-L251"],
  ["Continuous Web Accessibility", "Real Copilot hand-off", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/issue-monster.md?plain=1#L599-L602"],
  ["Continuous Web Accessibility", "Real docs build on PRs", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/docs.yml?plain=1#L11-L16"],
  ["Continuous Web Accessibility", "Real before → after PR", "https://github.com/github/gh-aw/pull/83759"],
  ["Continuous Web Accessibility", "Real daily schedule", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/daily-multi-device-docs-tester.md?plain=1#L6-L8"],
  ["Decide · Draft · Record", "Real gate trigger", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/design-decision-gate.md?plain=1#L5-L9"],
  [
    "Decide · Draft · Record",
    "Real ADR write scope",
    "https://github.com/github/gh-aw/pull/82616#issuecomment-7294843618",
    "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/design-decision-gate.md?plain=1#L86-L95",
  ],
  ["Decide · Draft · Record", "Real hand-off to people", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/design-decision-gate.md?plain=1#L358-L366"],
  ["Decide · Draft · Record", "Real ADR store", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/agents/adr-writer.agent.md?plain=1#L17-L21"],
  ["Decide · Draft · Record", "Real ADR reader", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/pr-specification-reviewer.md?plain=1#L216-L220"],
  ["Spec-driven testing", "Real spec extractor", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/spec-extractor.md?plain=1#L157-L164"],
  ["Spec-driven testing", "Real W3C spec writer", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/agents/w3c-specification-writer.agent.md?plain=1#L7-L16"],
  ["Spec-driven testing", "Real spec enforcer", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/spec-enforcer.md?plain=1#L27-L36"],
  ["Spec-driven testing", "Real spec librarian", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/spec-librarian.md?plain=1#L70-L72"],
  ["Spec-driven testing", "Real change request", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/docs/src/content/docs/patterns/spec-ops.md?plain=1#L34-L41"],
  ["Docs that heal", "Real merged-PR scan", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/daily-doc-updater.md?plain=1#L142-L147"],
  ["Docs that heal", "Real doc updater", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/daily-doc-updater.md?plain=1#L23-L29"],
  ["Docs that heal", "Real unbloat editor", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/unbloat-docs.md?plain=1#L211-L213"],
  ["Docs that heal", "Real noob tester", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/docs-noob-tester.md?plain=1#L137-L139"],
  ["Docs that heal", "Real doc healer", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/daily-doc-healer.md?plain=1#L24-L33"],
  ["Multi-device tester", "Real phone viewports", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/daily-multi-device-docs-tester.md?plain=1#L189-L193"],
  ["Multi-device tester", "Real tablet viewports", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/daily-multi-device-docs-tester.md?plain=1#L191-L194"],
  ["Multi-device tester", "Real desktop viewports", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/daily-multi-device-docs-tester.md?plain=1#L193-L195"],
  ["Multi-device tester", "Real report issue", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/daily-multi-device-docs-tester.md?plain=1#L49-L51"],
  ["Multi-device tester", "Real Copilot fix PR", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/docs/src/content/docs/patterns/research-plan-assign-ops.md?plain=1#L94-L99"],
  ["Multi-device tester", "Real tester schedule", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/daily-multi-device-docs-tester.md?plain=1#L6-L13"],
  ["Multi-device tester", "Real tester mission", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/daily-multi-device-docs-tester.md?plain=1#L157-L159"],
  ["Multi-device tester", "Real cookie hand-off", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/issue-monster.md?plain=1#L547-L550"],
  ["Multi-device tester", "Real developer review", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/docs/src/content/docs/patterns/research-plan-assign-ops.md?plain=1#L103-L107"],
  ["Findings that land", "Enterprise docs audit issues", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/enterprise-docs-audit.md?plain=1#L39-L45"],
  ["Findings that land", "Spec librarian issues", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/spec-librarian.md?plain=1#L36-L45"],
  ["Findings that land", "Multi-device docs issues", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/daily-multi-device-docs-tester.md?plain=1#L59-L63"],
  ["Findings that land", "CLI checker issue output", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/cli-consistency-checker.md?plain=1#L82-L89"],
  ["Findings that land", "Doc healer issues", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/daily-doc-healer.md?plain=1#L25-L32"],
  ["Findings that land", "Spec coverage report issue", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/daily-spec-coverage-kiro.md?plain=1#L39-L45"],
  ["Findings that land", "Docs SEO report issue", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/daily-github-docs-seo-optimizer.md?plain=1#L31-L36"],
  ["Findings that land", "Designer drift draft PR", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/designer-drift-audit.md?plain=1#L34-L38"],
  ["Findings that land", "Checkable finding format", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/cli-consistency-checker.md?plain=1#L138-L144"],
  ["Findings that land", "One daily SEO report", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/daily-github-docs-seo-optimizer.md?plain=1#L57-L61"],
  ["Personas · Probe · Patch", "Real PM persona scenario", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/agent-persona-explorer.md?plain=1#L166-L168"],
  ["Personas · Probe · Patch", "Real Designer persona scenario", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/agent-persona-explorer.md?plain=1#L169-L171"],
  ["Personas · Probe · Patch", "Real Legal persona scenario", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/agent-persona-explorer.md?plain=1#L170-L172"],
  ["Personas · Probe · Patch", "Real five-dimension scorecard", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/agent-persona-explorer.md?plain=1#L201-L207"],
  ["Personas · Probe · Patch", "Real move-rules-up advice", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/agent-persona-explorer.md?plain=1#L281-L283"],
  ["Personas · Probe · Patch", "Real 8,000-byte prefix probe", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/agent-persona-explorer.md?plain=1#L83-L86"],
  ["Personas · Probe · Patch", "Real persona report issue", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/agent-persona-explorer.md?plain=1#L48-L52"],
  ["Personas · Probe · Patch", "Real persona explorer schedule", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/agent-persona-explorer.md?plain=1#L5-L7"],
  ["Personas · Probe · Patch", "Real persona explorer mission", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/agent-persona-explorer.md?plain=1#L98-L100"],
  ["Personas · Probe · Patch", "Real isolated evaluator", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/agent-persona-explorer.md?plain=1#L223-L227"],
  ["Personas · Probe · Patch", "Real assign-to-Copilot step", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/docs/src/content/docs/patterns/research-plan-assign-ops.md?plain=1#L73-L75"],
  ["Personas · Probe · Patch", "Real maintainer merge step", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/docs/src/content/docs/patterns/research-plan-assign-ops.md?plain=1#L101-L104"],
  ["Speech To Agent", "Real agent dictation", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/docs/src/content/docs/reference/custom-agent-for-aw.mdx?plain=1#L104-L108"],
  ["Speech To Agent", "Real function namer", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/daily-function-namer.md?plain=1#L4-L9"],
  ["Speech To Agent", "Real dictation prompt", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/dictation-prompt.md?plain=1#L4-L9"],
  ["Speech To Agent", "Real approval gate", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/docs/src/content/docs/reference/frontmatter-full.md?plain=1#L11127-L11131"],
  ["Speech To Agent", "Real dictation how-to", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/docs/src/content/docs/setup/working-with-workflows.mdx?plain=1#L59-L63"],
  ["Speech To Agent", "Real misheard terms", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/aw/agentic-chat.md?plain=1#L92-L99"],
  ["Speech To Agent", "Real glossary spec", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/dictation-prompt.md?plain=1#L133-L139"],
  ["Speech To Agent", "Real dictation brief", "https://github.com/github/gh-aw/pull/21059", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/dictation-prompt.md?plain=1#L71-L73"],
  ["Speech To Agent", "Real reference search", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/daily-function-namer.md?plain=1#L105-L108"],
  ["Speech To Agent", "Real rename rule", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/daily-function-namer.md?plain=1#L142-L144"],
  ["Scan · Fix · Learn", "Real CI failure investigator", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/docs/src/content/docs/gallery/ci-failure-investigation.md?plain=1#L1-L6"],
  ["Scan · Fix · Learn", "Real known-incident key", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/aw/workflow-patterns.md?plain=1#L51-L55"],
  ["Scan · Fix · Learn", "Real hourly CI fixer", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/avenger.md?plain=1#L1-L9"],
  ["Scan · Fix · Learn", "Real draft fix PR", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/avenger.md?plain=1#L166-L172"],
  ["Scan · Fix · Learn", "Real unverified-fix rule", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/aw/maintainer.md?plain=1#L167-L169"],
  ["Scan · Fix · Learn", "Real diagnosis comment", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/docs/src/content/docs/gallery/ci-failure-investigation.md?plain=1#L26-L30"],
  ["Scan · Fix · Learn", "Real human review rule", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/aw/responsible-ai.md?plain=1#L139-L142"],
  ["Scan · Fix · Learn", "Real prompt-healing agent", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/daily-doc-healer.md?plain=1#L97-L106"],
  ["Scan · Fix · Learn", "Real improvement issues", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/agent-performance-analyzer.md?plain=1#L35-L42"],
  ["Scan · Fix · Learn", "Real maintainer tuning", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/aw/maintainer.md?plain=1#L205-L212"],
  ["Scan · Fix · Learn", "Real CI status check", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/avenger.md?plain=1#L64-L71"],
  ["Scan · Fix · Learn", "Real quality rubric", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/agent-performance-analyzer.md?plain=1#L203-L212"],
  ["PR Sous Chef", "Real open-PR scan", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/pr-sous-chef.md?plain=1#L9-L16"],
  ["PR Sous Chef", "Real Sous Chef prompt", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/pr-sous-chef.md?plain=1#L197-L203"],
  ["PR Sous Chef", "Real Copilot hand-off", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/pr-sous-chef.md?plain=1#L125-L131"],
  ["Patch to PR", "A real create-pull-request config", "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/cloclo.md?plain=1#L49-L56"],
  ["Chaos PR Bundle Fuzzer", "Chaos weekly schedule", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/chaos-pr-bundle-fuzzer.md?plain=1#L3-L7"],
  ["Chaos PR Bundle Fuzzer", "Chaos persona role", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/chaos-pr-bundle-fuzzer.md?plain=1#L61-L67"],
  ["Chaos PR Bundle Fuzzer", "Chaos strategy pick", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/chaos-pr-bundle-fuzzer.md?plain=1#L85-L87"],
  ["Chaos PR Bundle Fuzzer", "Chaos strategy ledger", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/chaos-pr-bundle-fuzzer.md?plain=1#L79-L83"],
  ["Chaos PR Bundle Fuzzer", "Chaos branch rule", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/chaos-pr-bundle-fuzzer.md?plain=1#L71-L73"],
  ["Chaos PR Bundle Fuzzer", "Chaos git operations", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/chaos-pr-bundle-fuzzer.md?plain=1#L95-L97"],
  ["Chaos PR Bundle Fuzzer", "Chaos sandboxed edits", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/chaos-pr-bundle-fuzzer.md?plain=1#L91-L94"],
  ["Chaos PR Bundle Fuzzer", "Bundle transport docs", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/docs/src/content/docs/reference/safe-outputs-pull-requests.md?plain=1#L161-L165"],
  ["Chaos PR Bundle Fuzzer", "Chaos threat detection", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/chaos-pr-bundle-fuzzer.md?plain=1#L48-L50"],
  ["Chaos PR Bundle Fuzzer", "Chaos allowed files", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/chaos-pr-bundle-fuzzer.md?plain=1#L36-L39"],
  ["Chaos PR Bundle Fuzzer", "Chaos excluded files", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/chaos-pr-bundle-fuzzer.md?plain=1#L40-L42"],
  ["Chaos PR Bundle Fuzzer", "Chaos protected files", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/chaos-pr-bundle-fuzzer.md?plain=1#L42-L44"],
  ["Chaos PR Bundle Fuzzer", "Chaos test PR config", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/chaos-pr-bundle-fuzzer.md?plain=1#L25-L33"],
  ["Chaos PR Bundle Fuzzer", "Chaos close older PRs", "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/chaos-pr-bundle-fuzzer.md?plain=1#L33-L35"],
];
// The panel's source link reads "View lines <first>–<last> at commit <short SHA>"; a generated item's link reads
// "Open <issue | pull request | comment on | review comment on | discussion> #<number>".
const evidencePin = (href: string) => {
  const item = /\/(issues|pull|discussions)\/(\d+)(?:#(issuecomment|discussion_r|discussioncomment))?/.exec(href);
  if (item && !/\/blob\//.test(href)) {
    const [, path, n, anchor] = item;
    const noun = anchor === "issuecomment" ? "comment on" : anchor === "discussion_r" ? "review comment on" : path === "issues" ? "issue" : path === "pull" ? "pull request" : "discussion";
    return { sha: "", first: 0, last: 0, link: new RegExp(`^Open ${noun} #${n} ↗$`) };
  }
  const [, sha, first, last] = /\/blob\/([0-9a-f]{7})[0-9a-f]{33}\/.*#L(\d+)-L(\d+)$/.exec(href)!;
  return { sha, first: Number(first), last: Number(last), link: new RegExp(`lines ${first}–${last} at commit ${sha}`) };
};

test("publishes synthetic examples without profile assets or private source references", async ({ page, request }) => {
  const allowedAvatar = /^assets\/avatars\/(?:mona\.jpg|ducky\.jpg|mona-full\.png)$/;
  for (const asset of readdirSync(new URL("../public/cracktro/assets/", import.meta.url), { recursive: true }) as string[]) {
    const normalized = asset.replaceAll("\\", "/");
    expect(normalized === "avatars" || allowedAvatar.test(`assets/${normalized}`), asset).toBe(true);
  }
  const slideScripts = readdirSync(new URL("../public/cracktro/deck/", import.meta.url)).map(file => `deck/${file}`);
  const source = (
    await Promise.all(
      ["runtime.js", "measurements.js", "captions.js", "deck.js", ...slideScripts].map(async file => {
        const response = await request.get(`/gh-aw/cracktro/${file}`);
        expect(response.ok(), file).toBe(true);
        return response.text();
      })
    )
  ).join("\n");
  // Show evidence panels link their bundled excerpts to the exact lines of public gh-aw files at a full commit SHA, in code view:
  // workflows (including shared imports and lock files), instructions, and spec or docs pages;
  // generated-item excerpts link the gh-aw issue, pull request, comment, review comment or discussion whose body they quote.
  const EVIDENCE_LINK =
    /https:\/\/github\.com\/github\/gh-aw\/(?:blob\/[0-9a-f]{40}\/(?:\.github\/(?:workflows|aw|agents)|docs\/src\/content\/docs|specs\/work-queue)\/[\w./-]+\.(?:md|mdx|ya?ml)\?plain=1#L\d+-L\d+|issues\/\d+(?:#issuecomment-\d+)?|pull\/\d+(?:#(?:issuecomment-|discussion_r)\d+)?|discussions\/\d+(?:#discussioncomment-\d+)?)/g;
  expect((source.match(EVIDENCE_LINK) ?? []).sort()).toEqual(EVIDENCE_PERMALINKS.flatMap(([, , href, src]) => (src ? [href, src] : [href])).sort());
  const unpinned = source.replace(EVIDENCE_LINK, "");
  for (const ref of source.match(/assets\/avatars\/[^"'`\s)]*/g) ?? []) expect(ref).toMatch(allowedAvatar);
  // The runtime builds citation links with a regex inside the DOI template expression.
  const url = /https:\/\/doi\.org\/(?=\$\{r\.DOI\.replace\()|https:\/\/[^"'`\s\\)]+/g;
  const assignHelp = "https://docs.github.com/en/copilot/how-tos/use-copilot-agents/coding-agent/create-a-pr#assigning-an-issue-to-copilot";
  const raw = "https://raw.githubusercontent.com/github/gh-aw/main/";
  expect((unpinned.match(url) ?? []).sort()).toEqual(
    [
      "https://github.com/",
      "https://doi.org/",
      "https://github.com/${RELEASE.repo}/releases/tag/${RELEASE.tag}",
      "https://github.github.com/gh-aw/introduction/overview/",
      "https://api.github.com/repositories/",
      "https://myrouter.example.com/v1",
      "https://github.com/github/gh-aw",
      "https://github.com/chrizbo/agentics-beyond-code",
      ...Array(3).fill(assignHelp),
      ...Array(2).fill(`${raw}debug.md`),
      `${raw}.github/aw/debug-bootstrap.md`,
      ...Array(4).fill(`${raw}DICTATION.md`),
      ...Array(2).fill("https://github.com/OWNER/REPO/actions/runs/RUN_ID"),
    ].sort()
  );
  // Public non-URL references: the runtime stamp, its skin attribution and the skill pin quoted in evidence.
  const remaining = unpinned
    .replace(url, "")
    .replace('"repo":"githubnext/cracktro","tag":', '"tag":')
    .replace("// mindset deck (githubnext/the-factory-mindset)", "")
    .replace(/mattpocock\/skills\/(?:diagnosing-bugs|tdd|improve-codebase-architecture|grill-with-docs|codebase-design)@4ae2317ddb22b046e26455e4f9c9b3aaaf62212d"/g, '"');
  expect(remaining).not.toMatch(PRIVATE_REFS);

  const externalRequests: string[] = [];
  const errors: string[] = [];
  page.on("pageerror", error => errors.push(error.message));
  await page.route("**/*", route => {
    if (new URL(route.request().url()).origin === "http://localhost:4321") return route.continue();
    externalRequests.push(route.request().url());
    return route.abort();
  });
  await page.clock.install();
  await page.goto(`/gh-aw/cracktro/#${slideId("Mine · Refine · Apply")}`);
  await page.clock.runFor(15_000);
  for (const author of await page.locator(".mra-who").allTextContents()) {
    expect(author).toMatch(/^(?:linter miner|lintmonster|copilot) · /);
  }
  for (const href of await page.locator("svg image").evaluateAll(images => images.map(image => image.getAttribute("href")))) {
    expect(href).toMatch(allowedAvatar);
  }
  await expect(page.locator(".mra-repo-t")).toContainText("gh-aw · May–Nov 2026");
  await page.keyboard.press("n");
  for (const slide of SLIDES.flatMap((s, i) => (s.illustrative ? [i + 1] : []))) {
    await page.getByRole("button", { name: `Slide ${slide}`, exact: true }).click();
    await expect(page.locator(".cr-notes")).toContainText(/illustrative|synthetic|simulated/i);
  }
  expect(errors).toEqual([]);
  expect(externalRequests).toEqual([]);
});

test("keeps role and avatar circles flat", async ({ page }) => {
  test.slow();
  await page.goto("/gh-aw/cracktro/");
  for (const index of SLIDES.keys()) {
    await page.getByRole("button", { name: `Slide ${index + 1}`, exact: true }).click();
    const shaded = await page.locator(".slide.active").evaluate(slide => [
      ...[...slide.querySelectorAll("circle")].flatMap(circle => {
        const id = getComputedStyle(circle).fill.match(/url\("?#([^")]+)/)?.[1];
        return id && slide.ownerDocument.getElementById(id)?.tagName === "radialGradient" ? [`circle → #${id}`] : [];
      }),
      ...[...slide.querySelectorAll<HTMLElement>("*")].flatMap(el => {
        const style = getComputedStyle(el);
        return style.borderRadius === "50%" && style.backgroundImage.includes("radial-gradient") ? [el.className.toString()] : [];
      }),
    ]);
    expect(shaded, SLIDES[index].heading).toEqual([]);
  }
});

test("keeps every key on the host side of the nothing-to-steal (zero-secret agents) diagram", async ({ page }) => {
  const errors: string[] = [];
  page.on("pageerror", error => errors.push(error.message));
  await page.goto(`/gh-aw/cracktro/#${slideId("Nothing to steal")}`);
  await expect(page.locator(".slide.active h2")).toContainText("Nothing to steal");
  await expect(page.locator(".zs-vm-g .zs-key")).toHaveCount(0);
  await expect(page.locator(".zs-svg .zs-key")).toHaveCount(2);
  expect(errors).toEqual([]);
});

test("pulses glows by fading static layers instead of re-blurring shadows every frame", async ({ page }) => {
  await page.emulateMedia({ reducedMotion: "no-preference" });
  await page.goto(`/gh-aw/cracktro/#${slideId("Untrusted in, sandboxed run, only declared writes out")}`);
  // an infinite animation of box-shadow, text-shadow or a blur/drop-shadow filter re-rasterizes its glow on every frame
  const repainting = await page.evaluate(() => {
    const flat = (rules: CSSRule[]): CSSRule[] => rules.flatMap(r => ("cssRules" in r ? [r, ...flat([...(r as CSSGroupingRule).cssRules])] : [r]));
    const rules = flat([...document.styleSheets].flatMap(s => [...s.cssRules]));
    const painted = new Set(rules.flatMap(r => (r instanceof CSSKeyframesRule && /box-shadow|text-shadow|blur\(|drop-shadow\(/.test(r.cssText) ? [r.name] : [])));
    return rules.flatMap(r => {
      if (!(r instanceof CSSStyleRule)) return [];
      const names = r.style.animationName.split(","),
        counts = r.style.animationIterationCount.split(",");
      return names.flatMap((n, i) => (painted.has(n.trim()) && counts[i % counts.length].trim() === "infinite" ? [`${r.selectorText} → ${n.trim()}`] : []));
    });
  });
  expect(repainting).toEqual([]);
});

test("each slide's Evidence button opens its bundled excerpt with a code-view permalink", async ({ page }) => {
  const errors: string[] = [];
  page.on("pageerror", error => errors.push(error.message));
  // A slide may hold several triggers: flow nodes are labelled "Show evidence: <title>", and placed buttons are labelled
  // "Show evidence" and taken in order, one per table row that no node of that slide carries.
  const placed = new Map<string, number>();
  for (const [heading, title, href, src] of EVIDENCE_PERMALINKS) {
    await page.goto(`/gh-aw/cracktro/#${slideId(heading)}`);
    await expect(page.locator(".slide.active h2")).toHaveText(heading);
    const slide = page.locator(".slide.active");
    const node = slide.getByRole("button", { name: `Show evidence: ${title}`, exact: true }).first();
    let trigger = node;
    if (!(await node.count())) {
      const i = placed.get(heading) ?? 0;
      placed.set(heading, i + 1);
      trigger = slide.getByRole("button", { name: "Show evidence", exact: true }).nth(i);
      await expect(trigger).toHaveText("");
    }
    await trigger.click();
    const panel = page.getByRole("dialog", { name: title });
    await expect(panel).toBeVisible();
    await expect(panel.locator("mark.cr-evd-l").first()).toBeVisible();
    await expect(panel.getByRole("link", { name: evidencePin(href).link })).toHaveAttribute("href", href);
    if (src) {
      await expect(panel.locator(".cr-evd-o")).toBeVisible();
      await expect(panel.locator(".cr-evd-gen").getByRole("link", { name: evidencePin(src).link })).toHaveAttribute("href", src);
    }
    await page.keyboard.press("Escape");
    await expect(panel).toBeHidden();
    await expect(trigger).toBeFocused();
  }
  expect(errors).toEqual([]);
});

test("Show evidence holds the Patch to PR demo over a bundled, pinned YAML excerpt and resumes it", async ({ page }) => {
  const errors: string[] = [];
  const requests: string[] = [];
  page.on("pageerror", error => errors.push(error.message));
  await page.clock.install({ time: 0 });
  await page.clock.pauseAt(1000);
  await page.goto(`/gh-aw/cracktro/#${slideId("Patch to PR")}`);
  await expect(page.locator(".slide.active h2")).toHaveText("Patch to PR");
  await page.clock.runFor(1500);
  const diagram = page.locator(".slide.active svg[data-run]");
  const run = await diagram.getAttribute("data-run");
  const step = await diagram.getAttribute("data-step");
  expect(Number(step)).toBeGreaterThan(0);
  // Opening the panel must not touch the network: the excerpt ships in deck.js (a lazily loaded webfont is the only allowed request).
  page.on("request", request => {
    if (request.resourceType() !== "font") requests.push(request.url());
  });

  const trigger = page.locator(".slide.active").getByRole("button", { name: "Show evidence" });
  await trigger.focus();
  await page.keyboard.press("Enter");
  const panel = page.getByRole("dialog", { name: "A real create-pull-request config" });
  await expect(panel).toBeVisible();
  await expect(panel.locator(".cr-evd-code")).toContainText("create-pull-request:");
  await expect(panel.locator(".cr-evd-code")).toContainText("protected-files: fallback-to-issue");
  await expect(panel.locator("mark.cr-evd-l")).toHaveText([/excluded-files:/, /\.lock\.yml/, /protected-files: fallback-to-issue/]);
  // Lines 6-8 of the excerpt (excluded-files, its lock-file glob, protected-files) are highlighted, wherever the pin puts them.
  const href = EVIDENCE_PERMALINKS.find(([heading]) => heading === "Patch to PR")![2];
  const pin = evidencePin(href);
  expect(await panel.locator("mark.cr-evd-l").evaluateAll(marks => marks.map(m => (m as HTMLElement).dataset.line))).toEqual([5, 6, 7].map(k => String(pin.first + k)));
  const source = panel.getByRole("link", { name: pin.link });
  await expect(source).toHaveAttribute("href", href);
  await expect(source).toHaveAttribute("rel", "noopener noreferrer");
  await expect(panel.getByRole("button", { name: /Close/ })).toBeFocused();
  // Tab cycles inside the panel instead of reaching the slide or the toolbar.
  for (let i = 0; i < 4; i++) {
    await page.keyboard.press("Tab");
    expect(await panel.evaluate(d => d.contains(document.activeElement))).toBe(true);
  }
  // The demo holds while the panel is open.
  await page.clock.runFor(10_000);
  await expect(diagram).toHaveAttribute("data-run", run!);
  await expect(diagram).toHaveAttribute("data-step", step!);

  await page.keyboard.press("Escape");
  await page.clock.runFor(300);
  await expect(panel).toBeHidden();
  await expect(trigger).toBeFocused();
  await expect(page.locator(".slide.active h2")).toHaveText("Patch to PR");
  expect(new URL(page.url()).hash).toBe("#patch-to-pr");
  await expect(diagram).toHaveAttribute("data-run", run!);
  await expect(diagram).toHaveAttribute("data-step", step!);
  // ...and resumes from that point.
  await page.clock.runFor(800);
  await expect(diagram).toHaveAttribute("data-run", run!);
  expect(Number(await diagram.getAttribute("data-step"))).toBeGreaterThan(Number(step));
  expect(requests).toEqual([]);
  expect(errors).toEqual([]);
});

test.describe("agentic engineering slides", () => {
  const open = async (page: Page, heading: string, ms: number) => {
    const errors: string[] = [];
    page.on("pageerror", error => errors.push(error.message));
    await page.clock.install({ time: 0 });
    await page.clock.pauseAt(1000);
    await page.goto(`/gh-aw/cracktro/#${slideId(heading)}`);
    await expect(page.locator(".slide.active h2")).toHaveText(heading);
    // Slide timelines derive state from elapsed time, so jumping ahead is equivalent to waiting.
    await page.clock.runFor(500);
    await page.clock.fastForward(ms);
    await page.clock.runFor(200);
    return errors;
  };

  test("routes every gate but the last to skip before the agent runs", async ({ page }) => {
    const errors = await open(page, "Don’t Run the Agent", 19_000);
    await expect(page.locator(".dra-svg .dra-gate")).toHaveCount(7);
    for (const text of ["on: types", "if: !draft", "skip-if-match", "skip-if-no-match", "on.steps:", "jobs: filter:", "noop record", "skip-if-decision", "on.admission", "→ Cost management"]) {
      await expect(page.locator(".dra-svg")).toContainText(text);
    }
    await expect(page.locator(".dra-svg .dra-out.on")).toHaveCount(7);
    await expect(page.locator("#draE")).toHaveClass(/\bon\b/);
    await page.keyboard.press("n");
    await expect(page.locator(".cr-notes")).toContainText("Any deny skips that invocation");
    await expect(page.locator(".cr-notes")).toContainText("abstain as unknown");
    await expect(page.locator(".cr-notes")).toContainText("Cost management");
    expect(errors).toEqual([]);
  });

  test("replaces an invented output with an honest noop or report", async ({ page }) => {
    const errors = await open(page, "It’s ok to say no(op)", 1_000);
    for (const text of ["noop", "report_missing_tool", "report_missing_data", "report_incomplete"]) {
      await expect(page.locator(".nop-side")).toContainText(text);
    }
    // The scenarios cycle; sample the fourth scenario's final state atomically instead of at a fixed delay.
    await expect
      .poll(
        () =>
          page.evaluate(() => ({
            steps: document.querySelectorAll(".nop-step span.on").length,
            bad: document.querySelector(".nop-bad.done")?.textContent?.includes("✕ hides failure") ?? false,
            good: document.querySelector(".nop-good")?.textContent?.includes("report_incomplete") ?? false,
            row: document.querySelector(".nop-row.on")?.textContent?.includes("report_incomplete") ?? false,
          })),
        { timeout: 40_000, intervals: [250] }
      )
      .toEqual({ steps: 4, bad: true, good: true, row: true });
    await expect(page.locator(".nop-row em")).toHaveCount(4);
    await expect(page.locator(".nop-cap")).toContainText(/MEASURED · gh aw audit .* snapshot .* illustrative/);
    expect(errors).toEqual([]);
  });

  test("appends a validated ledger record from a trusted job", async ({ page }) => {
    const errors = await open(page, "Memory with a History", 12_000);
    await expect(page.locator("#mhlR4")).toHaveClass(/\bon\b/);
    await expect(page.locator(".mhl-svg")).toContainText("push_ledger_changes");
    expect(errors).toEqual([]);
  });

  test("chains three runs through dispatches and completion signals", async ({ page }) => {
    const errors = await open(page, "Agents Trigger Agents", 12_500);
    await expect(page.locator(".att-svg .att-run.done")).toHaveCount(3);
    await expect(page.locator(".att-svg")).toContainText("dispatch_workflow");
    await expect(page.locator(".att-svg")).toContainText("workflow_run");
    expect(errors).toEqual([]);
  });
});

test("places the enterprise tracing, access and event slides beside their neighbours", async ({ page }) => {
  expect(slideNo("One trace id follows a task across three repositories and a rerun")).toBe(slideNo("Your traces go to your collector") + 1);
  expect(slideNo("Every gate must agree before an agent's request becomes a write")).toBe(slideNo("Every job runs on your runners, and the compiler enforces it") + 1);
  expect(slideNo("Multi-repo PRs")).toBe(slideNo("Every gate must agree before an agent's request becomes a write") + 1);
  expect(slideNo("OIDC token broker")).toBe(slideNo("Multi-repo PRs") + 1);
  expect(slideNo("Entra trades OIDC for Azure tokens")).toBe(slideNo("Connectors") + 1);
  expect(slideNo("Outside events arrive verified, batched and untrusted")).toBe(slideNo("Entra trades OIDC for Azure tokens") + 1);
  expect(slideNo("Connectors")).toBe(slideNo("OIDC token broker") + 1);
  expect(slideNo("Your traces go to your collector")).toBe(slideNo("Outside events arrive verified, batched and untrusted") + 1);
  expect(slideNo("SBOM and AgBOM")).toBe(slideNo("One trace id follows a task across three repositories and a rerun") + 1);
  const errors: string[] = [];
  page.on("pageerror", error => errors.push(error.message));
  const NEW: [string, string | null][] = [
    ["One trace id follows a task across three repositories and a rerun", null],
    ["Every gate must agree before an agent's request becomes a write", null],
    ["Multi-repo PRs", null],
    ["OIDC token broker", "Experimental"],
    ["Outside events arrive verified, batched and untrusted", "Experimental"],
  ];
  for (const [heading, badge] of NEW) {
    const n = slideNo(heading);
    await page.goto(`/gh-aw/cracktro/#${n}`);
    await expect(page.locator(CURRENT)).toHaveAttribute("aria-label", at(n));
    const slide = page.locator(".slide.active");
    await expect(slide.locator("h2")).toHaveText(heading);
    await expect(slide.locator(".xsv")).toBeVisible();
    await expect(slide.locator(".xsv [data-s]").first()).toBeAttached();
    if (badge) await expect(slide.locator(".cr-xbadge")).toContainText(badge);
    else await expect(slide.locator(".cr-xbadge")).toHaveCount(0);
  }
  // Arrow navigation reaches the slide after each new one.
  await page.goto(`/gh-aw/cracktro/#${slideId("One trace id follows a task across three repositories and a rerun")}`);
  await expect(page.locator(CURRENT)).toHaveAttribute("aria-label", at(slideNo("One trace id follows a task across three repositories and a rerun")));
  await page.keyboard.press("Alt+ArrowRight");
  await expect(page.locator(".slide.active h2")).toHaveText("Agentic jobs answer to the same rules as any other job");
  expect(errors).toEqual([]);
});

test("labels exactly the slides that show experimental features", async ({ page }) => {
  // pkg/workflow/data/experimental_features.json is the single source of truth for experimental features.
  const { features } = JSON.parse(readFileSync(new URL("../../pkg/workflow/data/experimental_features.json", import.meta.url), "utf8")) as {
    features: { id: string; cracktro?: { slide: string; badge: string }[] }[];
  };
  const badges = new Map<string, string>();
  for (const feature of features) {
    for (const { slide, badge } of feature.cracktro ?? []) {
      const existing = badges.get(slide);
      expect(existing ?? badge, `${feature.id}: slide "${slide}" has conflicting badges`).toBe(badge);
      badges.set(slide, badge);
    }
  }
  const expected = [...badges.keys()].sort((a, b) => slideNo(a) - slideNo(b));
  await page.goto("/gh-aw/cracktro/");
  const labelled = await page.evaluate(() =>
    [...document.querySelectorAll("section.slide")]
      .filter(s => s.querySelector(":scope > .cr-xbadge"))
      .map(s => ({
        heading: (s.querySelector("h2")?.textContent || "").replace(/\s+/g, " ").trim(),
        badge: (s.querySelector(":scope > .cr-xbadge > span")?.textContent || "").trim(),
      }))
  );
  expect(labelled.map(l => l.heading)).toEqual(expected);
  for (const { heading, badge } of labelled) {
    expect(badge, heading).toBe(badges.get(heading));
    expect(SLIDES[slideNo(heading) - 1].summary, heading).toMatch(/experimental/i);
  }
});

test("marks every CAO slide as a research prototype", async ({ page }) => {
  await page.goto("/gh-aw/cracktro/");
  const slides = await page.evaluate(() =>
    [...document.querySelectorAll("section.slide")].map(s => {
      const own = s.cloneNode(true) as Element;
      own.querySelectorAll(".bh-map").forEach(m => m.remove());
      const badge = own.querySelector(":scope > .cr-proto");
      const text = (own.textContent || "").replace(/\s+/g, " ");
      badge?.remove();
      return {
        heading: (s.querySelector("h2")?.textContent || "").replace(/\s+/g, " ").trim(),
        badge: !!badge,
        text,
        cao: /\bCAO\b|gh cao|Central Agentic Ops/.test(own.textContent || ""),
      };
    })
  );
  expect(slides.filter(s => s.badge).map(s => s.heading)).toEqual(["Central Agentic Ops", "Hyperscale Agentics", "Centralized campaigns", "AW maintenance", "Session data lake", "Agents find your costliest workflow in one read-only query"]);
  const cao = slides.filter(s => s.badge || s.cao);
  expect(cao.map(s => s.heading)).toEqual(expect.arrayContaining(["Turn Intent into Value", "Outside events arrive verified, batched and untrusted"]));
  for (const { heading, text, badge } of cao) {
    expect(text, heading).toMatch(/research prototype/i);
    if (badge || heading === "Outside events arrive verified, batched and untrusted") expect(SLIDES[slideNo(heading) - 1].summary, heading).toMatch(/research prototype/i);
  }
});

test("keeps the frame loop running through the routed steps of the enterprise diagrams", async ({ page }) => {
  const errors: string[] = [];
  page.on("pageerror", error => errors.push(error.message));
  for (const heading of ["One trace id follows a task across three repositories and a rerun", "Outside events arrive verified, batched and untrusted"]) {
    await page.goto(`/gh-aw/cracktro/#${slideId(heading)}`);
    await expect(page.locator(".slide.active h2")).toHaveText(heading);
    await expect(page.locator(".slide.active .xsv [data-s='7'].on").first()).toBeAttached({ timeout: 12_000 });
  }
  expect(errors).toEqual([]);
});

test("steps the cost guardrails slide from execution controls to admission", async ({ page }) => {
  const errors: string[] = [];
  page.on("pageerror", error => errors.push(error.message));
  await page.goto(`/gh-aw/cracktro/#${slideId("Cost guardrails")}`);
  const slide = page.locator(".slide.active");
  await expect(slide.locator("h2")).toHaveText("Cost guardrails");
  await expect(slide.locator(".cg-node")).toHaveCount(5);
  await expect(slide.locator(".cg-status b")).toHaveText(/EVENTS|THROTTLE/);
  const expected = ["CHECKED|RUNNING", "NOTICE", "HARD STOP", "BLOCKED", "APPROVED", "DENIED"];
  for (const label of expected) {
    await page.keyboard.press("Space");
    await expect(slide.locator(".cg-status b")).toHaveText(new RegExp(label), { timeout: 6000 });
  }
  await expect(slide.locator(".cg-run em")).toHaveText("ALLOWANCE 250");
  await expect(slide.locator(".cg-mode.on b")).toHaveText("ADMIT");
  await page.keyboard.press("Backspace");
  await expect(slide.locator(".cg-status b")).toHaveText("ADMISSION");
  await expect(page.locator(".slide.active h2")).toHaveText("Cost guardrails");
  expect(errors).toEqual([]);
});

test("steps the budget steering slide from the 80% notice to a submitted pull request", async ({ page }) => {
  const errors: string[] = [];
  page.on("pageerror", error => errors.push(error.message));
  await page.goto(`/gh-aw/cracktro/#${slideId("Budget steering")}`);
  const slide = page.locator(".slide.active");
  await expect(slide.locator("h2")).toHaveText("Budget steering");
  await expect(slide.locator(".bst-lamp.on")).toHaveCount(0);
  await page.keyboard.press("Space");
  await expect(slide.locator(".bst-lamp.on")).toHaveCount(1);
  await expect(slide.locator(".bst-m.nt .big b")).toHaveText("402 / 500", { timeout: 8000 });
  await page.keyboard.press("Space");
  await expect(slide.locator(".bst-m.ok")).toContainText("create_pull_request", { timeout: 15000 });
  await expect(slide.locator(".bst-lamp.on")).toHaveCount(2);
  await page.keyboard.press("Backspace");
  await expect(slide.locator(".bst-m.ok")).toHaveCount(0);
  await expect(page.locator(".slide.active h2")).toHaveText("Budget steering");
  expect(errors).toEqual([]);
});

test("splits inline skills and agents, defers context and preserves step navigation", async ({ page }) => {
  const errors: string[] = [];
  page.on("pageerror", error => errors.push(error.message));
  const number = slideNo("Inlined Skills & Agents");
  await page.goto(`/gh-aw/cracktro/#${number}`);
  const slide = page.locator(".slide.isa");
  const diagram = slide.locator(".isa-svg");
  await expect(slide).toHaveClass(/active/);
  await expect(diagram).not.toHaveClass(/\bs1\b/);
  const measured = slide.getByRole("region", { name: "Measured inline skills and agents usage on gh-aw" });
  await expect(measured).toBeVisible();
  const layout = await slide.evaluate(el => {
    const diagram = el.querySelector(".isa-svg")!.getBoundingClientRect();
    const strip = el.querySelector(".isa-measured")!.getBoundingClientRect();
    const caption = el.querySelector(".isa-caption")!.getBoundingClientRect();
    return {
      separated: diagram.bottom <= strip.top,
      captionClear: strip.bottom <= caption.top,
      contained: caption.bottom <= el.getBoundingClientRect().bottom,
      labelsFit: [...el.querySelectorAll<HTMLElement>(".isa-example, .isa-inventory")].every(node => node.scrollWidth <= node.clientWidth),
    };
  });
  expect(layout).toEqual({ separated: true, captionClear: true, contained: true, labelsFit: true });

  await page.keyboard.press("Space");
  await expect(diagram).toHaveClass(/\bs1\b/);
  await expect(slide.locator(".isa-blk.skill").first()).toHaveAttribute("transform", /translate\(556\.0 /);
  await page.keyboard.press("Space");
  await expect(slide.locator(".isa-take")).toHaveClass(/on/, { timeout: 10_000 });
  await expect(slide.locator(".isa-ml.aft.sm.on")).toHaveCount(2);
  const context = await slide.evaluate(el => {
    const height = (selector: string) => el.querySelector<SVGGraphicsElement>(selector)!.getBBox().height;
    return {
      first: height("#isaPa0"),
      last: height("#isaPa5"),
      monolith: height("#isaPb5"),
    };
  });
  expect(context.first).toBeLessThan(context.last);
  expect(context.last).toBeLessThan(context.monolith);

  await page.keyboard.press("Backspace");
  await expect(diagram).not.toHaveClass(/\bs2\b/);
  await expect(slide.locator(".isa-take")).not.toHaveClass(/on/);
  await page.keyboard.press("Backspace");
  await expect(diagram).not.toHaveClass(/\bs1\b/);
  await expect(slide.locator(".isa-blk.core")).toHaveAttribute("transform", /translate\(36\.0 /);
  await page.keyboard.press("Space");
  await page.keyboard.press("Space");
  await page.keyboard.press("Space");
  await expect(page.locator(".slide.active h2")).toHaveText("Audit & Optimize");
  await page.keyboard.press("Alt+ArrowLeft");
  await expect(slide).toHaveClass(/active/);
  await expect(slide.locator(".isa-take")).toHaveClass(/on/);
  expect(errors).toEqual([]);
});

test.describe("slides.md metadata", () => {
  const ORDER = ["Frozen", "Notes", "Summary", "Keywords", "Captions"];
  // One slide section: "### <title>" then "#### <Field>" sections; undefined omits a field.
  const entry = (title: string, fields: Record<string, string | undefined> = {}) => {
    const all: Record<string, string | undefined> = { Summary: "First.", Keywords: "k", Captions: "- c\n- d", ...fields };
    const names = [...ORDER.filter(name => name in all), ...Object.keys(all).filter(name => !ORDER.includes(name))];
    return [`### ${title}`, "", ...names.filter(name => all[name] !== undefined).flatMap(name => [`#### ${name}`, "", ...all[name]!.split("\n"), ""])];
  };
  // Slides start on line 3; with default fields each takes 15 lines (the next starts on line 18).
  const md = (...lines: string[][]) => ["# Slides", "", ...lines.flat()].join("\n");
  const RANK = "scores: thesis 3, arc 3, focus 3, encoding 3, evidence -, voice 3, memorability 3\nfingerprint: 0123456789ab\nranked: 2026-12-06";

  test("parses every slide with a unique id, a unique, public summary and keywords", () => {
    expect(SLIDES.length).toBeGreaterThan(0);
    const text = [
      "# Slides",
      "",
      "```markdown",
      "### Example {#example}",
      "```",
      "",
      ...entry("A {#a}", { Keywords: "one" }),
      ...entry("B {#b-2}", { Notes: "illustrative", Summary: "Second\npart.", Keywords: "two words, CI/CD ,x", Captions: "- c\n  more\n- d" }),
      ...entry("C {#c}", { Frozen: "Measured\nrecord.", Summary: "Third.", Keywords: "three" }),
    ].join("\n");
    expect(parseSlides(text)).toEqual([
      { id: "a", heading: "A", illustrative: false, summary: "First.", keywords: ["one"], captions: ["c", "d"], line: 7 },
      { id: "b-2", heading: "B", illustrative: true, summary: "Second part.", keywords: ["two words", "CI/CD", "x"], captions: ["c more", "d"], line: 22 },
      { id: "c", heading: "C", illustrative: false, summary: "Third.", keywords: ["three"], captions: ["c", "d"], line: 43, frozen: "Measured record." },
    ]);
    for (const slide of SLIDES) {
      expect(`${slide.heading} ${slide.summary} ${slide.keywords.join(" ")}`, slide.heading).not.toMatch(PRIVATE_REFS);
      expect(`${slide.summary} ${slide.keywords.join(" ")} ${slide.captions.join(" ")}`, slide.heading).not.toMatch(/https?:|@[\w-]|#\d/);
      expect(slide.captions.join(" "), slide.heading).not.toMatch(PRIVATE_REFS);
    }
  });

  test("rejects malformed slide lists with the offending line", () => {
    const cases: [string, RegExp][] = [
      [md(entry("A {#A}")), /:3: invalid Id "A" for "A"/],
      [md(entry("A {#}")), /:3: invalid Id "" for "A"/],
      [md(entry("A {#a}"), entry("B {#a}", { Summary: "Second." })), /:18: duplicate Id "a" \(first on line 3\)/],
      [md(entry(" {#a}")), /:3: empty Heading/],
      [md(entry("A")), /:3: expected "### <Heading> \{#<id>\}" or "#### <Field>", found "### A"/],
      [md(entry("A {#a}"), ["## Later"]), /:18: expected "### <Heading> \{#<id>\}" or "#### <Field>", found "## Later"/],
      [md(entry("A {#a}", { Summary: "" })), /:5: empty Summary for "A"/],
      [md(entry("A {#a}", { Keywords: "" })), /:9: empty keyword for "A"/],
      [md(entry("A {#a}", { Keywords: "k,, l" })), /:9: empty keyword for "A"/],
      [md(entry("A {#a}", { Keywords: "Key, key" })), /:9: duplicate keyword "key" for "A"/],
      [md(entry("A {#a}", { Notes: "synthetic" })), /:5: unknown Notes value "synthetic"/],
      [md(entry("A {#a}", { Frozen: "" })), /:5: empty Frozen for "A"/],
      [md(entry("A {#a}", { Notes: "illustrative" }), ["#### Frozen", "", "x"]), /:22: field "Frozen" for "A" must come before "Notes"/],
      [md(entry("A {#a}", { Rank: RANK.replace("evidence -", "evidence 4") })), /:20: Rank evidence for "A" must be 0–3 or -, got 4/],
      [md(entry("A {#a}", { Rank: RANK.replace("thesis 3, ", "") })), /:20: missing Rank criteria for "A": thesis/],
      [md(entry("A {#a}", { Rank: `${RANK}\ncolor: red` })), /:23: unknown Rank key "color" for "A"/],
      [md(entry("A {#a}", { Rank: RANK }), ["#### Visualization", "", "intent: compare"]), /:24: field "Visualization" for "A" must come before "Rank"/],
      [md(entry("A {#a}", { Keywords: undefined })), /:3: missing "#### Keywords" for "A"/],
      [md(entry("A {#a}", { Extra: "x" })), /:18: unknown field "Extra" for "A"/],
      [md(entry("A {#a}"), ["#### Summary", "", "Again."]), /:18: duplicate field "Summary" for "A"/],
      [md(entry("A {#a}"), ["#### Notes", "", "illustrative"]), /:18: field "Notes" for "A" must come before "Summary"/],
      [md(["### A {#a}", "stray"]), /:4: text outside a "#### <Field>" section of "A": stray/],
      [md(entry("A {#a}"), entry("A {#b}", { Summary: "Second." })), /:18: duplicate Heading "A" \(first on line 3\)/],
      [md(entry("Human agent processes {#a}"), entry("Human Agent Processes {#b}", { Summary: "Second." })), /:18: duplicate Heading "Human Agent Processes" \(first on line 3\)/],
      [md(entry("A {#a}", { Summary: "Same." }), entry("B {#b}", { Summary: "Same." })), /:20: duplicate Summary for "B" \(first on line 5\)/],
      [md(entry("A {#a}", { Captions: "- Only one turn." })), /:13: Captions for "A" need at least two speaker turns/],
      [md(entry("A {#a}", { Captions: "- c\n-\n- d" })), /:16: empty caption turn for "A"/],
      [md(entry("A {#a}", { Captions: "c >> d" })), /:15: Captions for "A" must be a "- " list/],
      ["# Slides\n\n```\n### A {#a}\n```\n", /no slides/],
      ["no slides here", /no slides/],
    ];
    for (const [text, error] of cases) expect(() => parseSlides(text, "slides.md"), String(error)).toThrow(error);
  });

  test("injects escaped, idempotent JSON-LD and leaves the rest of the page untouched", () => {
    const hostile = parseSlides(md(entry("A </script><script>alert(1)</script> {#a}", { Summary: "Uses $& and $1 & <b>tags</b>\u2028.", Keywords: "</script>, a&b" })));
    const html = injectSlideMetadata(SOURCE_HTML, hostile, PAGE_URL);
    expect(html.match(/<\/script>/gi)).toHaveLength(SOURCE_HTML.match(/<\/script>/gi)!.length);
    expect(html).not.toContain("<b>");
    const [doc] = jsonLd(html);
    expect(doc.hasPart).toEqual(slideParts(hostile, PAGE_URL));
    expect(doc.hasPart[0].description).toBe("Uses $& and $1 & <b>tags</b>\u2028.");
    expect(doc.hasPart[0].keywords).toBe("</script>, a&b");
    expect(serializeJsonLd({ s: "</script>&\u2029" })).toBe('{"s":"\\u003c/script\\u003e\\u0026\\u2029"}');

    const real = injectSlideMetadata(SOURCE_HTML, SLIDES, PAGE_URL);
    expect(injectSlideMetadata(real, SLIDES, PAGE_URL)).toBe(real);
    // The agent guide comment inlines every slide anchor, in order, between its markers.
    const index = /@slide-index-begin\n([\s\S]*?)^[ \t]*@slide-index-end/m;
    expect(index.exec(SOURCE_HTML)?.[1]).toBe("");
    const lines = index.exec(real)![1].trimEnd().split("\n");
    expect(lines.map(line => /#([a-z0-9-]+)\s/.exec(line)?.[1])).toEqual(SLIDES.map(slide => slide.id));
    const indexed = real.replace(index.exec(real)![1], "");
    const [start, end] = [SOURCE_HTML.indexOf('<script type="application/ld+json">'), SOURCE_HTML.indexOf("</script>")];
    expect(indexed.slice(0, start)).toBe(SOURCE_HTML.slice(0, start));
    expect(indexed.slice(indexed.length - (SOURCE_HTML.length - end))).toBe(SOURCE_HTML.slice(end));
    const { hasPart, ...rest } = jsonLd(real)[0];
    expect(rest).toEqual(jsonLd(SOURCE_HTML)[0]);
    expect(hasPart).toHaveLength(SLIDES.length);
    // The hand-written source stays free of generated metadata; the build adds it.
    expect(jsonLd(SOURCE_HTML)[0].hasPart).toBeUndefined();

    expect(() => injectSlideMetadata(SOURCE_HTML, SLIDES, "https://example.com/talk/")).toThrow(/does not match/);
    expect(() => injectSlideMetadata("<head></head>", SLIDES, PAGE_URL)).toThrow(/found 0/);
    const block = SOURCE_HTML.slice(start, end + "</script>".length);
    expect(() => injectSlideMetadata(SOURCE_HTML.replace(block, block + block), SLIDES, PAGE_URL)).toThrow(/found 2/);
    expect(() => injectSlideMetadata(SOURCE_HTML.replace(/^.*@slide-index-begin.*\n/m, ""), SLIDES, PAGE_URL)).toThrow(/@slide-index-begin.*found 0/);
  });
});

test("serves the slide list in the talk page head without running the deck", async ({ request }) => {
  const response = await request.get("/gh-aw/cracktro/");
  expect(response.ok()).toBe(true);
  const html = await response.text();
  expect(html).toBe(injectSlideMetadata(SOURCE_HTML, SLIDES, PAGE_URL));
  const head = html.slice(0, html.indexOf("</head>"));
  const docs = jsonLd(head);
  expect(docs).toHaveLength(1);
  expect(docs[0].url).toBe(PAGE_URL);
  expect(docs[0].hasPart).toEqual(slideParts(SLIDES, PAGE_URL));
  expect(docs[0].hasPart.every((part: { description: string }) => !part.description.startsWith("Band header ("))).toBe(true);
  const { origin, pathname } = new URL(PAGE_URL);
  const paths = [new URL("..", PAGE_URL).pathname, pathname, `${pathname}og-image.png`];
  const urls = head.match(/https:\/\/[^"\s]+/g) ?? [];
  expect(urls.length).toBeGreaterThan(0);
  for (const raw of urls) {
    const url = new URL(raw);
    if (url.origin === "https://schema.org") {
      expect(url.pathname, raw).toBe("/");
    } else {
      expect(url.origin, raw).toBe(origin);
      expect(paths, raw).toContain(url.pathname);
    }
  }
});

test("opens every slide from its metadata #id link", async ({ page, request }) => {
  test.slow();
  const [doc] = jsonLd(await (await request.get("/gh-aw/cracktro/")).text());
  await page.goto("/gh-aw/cracktro/");
  for (const part of doc.hasPart) {
    const hash = new URL(part.url).hash;
    await page.evaluate(h => (location.hash = h), hash);
    await expect(page.locator(CURRENT)).toHaveAttribute("aria-label", at(part.position));
    await expect(page.locator(".slide.active").getByRole("heading").first()).toHaveText(part.name);
    await expect(page).toHaveURL(new RegExp(`${hash}$`));
  }
});

test("names every slide with its slides.md id and rewrites legacy #N links", async ({ page }) => {
  await page.goto("/gh-aw/cracktro/");
  const ids = await page.locator(".cr-dots button").evaluateAll(dots =>
    dots.map(dot => {
      (dot as HTMLElement).click();
      return location.hash.slice(1);
    })
  );
  expect(ids).toEqual(SLIDES.map(s => s.id));
  await page.goto(`/gh-aw/cracktro/#${SECURITY}`);
  await expect(page.locator(CURRENT)).toHaveAttribute("aria-label", at(SECURITY));
  await expect(page).toHaveURL(new RegExp(`#${slideId("Security")}$`));
  await page.goto("/gh-aw/cracktro/#no-such-slide");
  await expect(page.locator(CURRENT)).toHaveAttribute("aria-label", at(1));
});

test("rewinds a timed demo without immediately replaying it", async ({ page }) => {
  await page.clock.install({ time: 0 });
  await page.clock.pauseAt(1000);
  await page.goto("/gh-aw/cracktro/#deliver-accept-attribute");
  const steps = page.locator(".stp");
  await page.clock.runFor(50);
  await expect(steps).toHaveAttribute("aria-label", /^Step 0 of 1/);
  await page.clock.fastForward(8500);
  await expect(steps).toHaveAttribute("aria-label", /^Last step shown \(1 of 1\)/);
  await page.keyboard.press("ArrowLeft");
  await page.clock.fastForward(8500);
  await expect(page).toHaveURL(/#deliver-accept-attribute$/);
  await expect(steps).toHaveAttribute("aria-label", /^Step 0 of 1/);
  await page.keyboard.press("ArrowRight");
  await page.clock.runFor(50);
  await expect(steps).toHaveAttribute("aria-label", /^Last step shown \(1 of 1\)/);
  await page.keyboard.press("ArrowDown");
  await expect(page).toHaveURL(/#from-delivery-to-value$/);
  await page.keyboard.press("ArrowUp");
  await expect(page).toHaveURL(/#deliver-accept-attribute$/);
  await page.clock.runFor(50);
  await expect(steps).toHaveAttribute("aria-label", /^Last step shown \(1 of 1\)/);
});

test("rewinds issue statuses and removes later state from the diagram", async ({ page }) => {
  const id = "issue-statuses";
  const next = SLIDES[SLIDES.findIndex(slide => slide.id === id) + 1].id;
  await page.goto(`/gh-aw/cracktro/#${next}`);
  await page.evaluate(id => (location.hash = id), id);
  await expect(page).toHaveURL(/#issue-statuses$/);
  const slide = page.locator(".slide.active");
  await expect(slide.locator(".lsm-cap")).toHaveText(/the issue closes as Done/);
  await expect(slide.locator("#ist_done")).toHaveClass(/\bon\b/);
  await page.keyboard.press("ArrowLeft");
  await expect(slide.locator(".lsm-cap")).toHaveText(/closing needs allow-close, rejected/);
  await expect(slide.locator("#ist_done")).not.toHaveClass(/\b(on|seen)\b/);
  await expect(slide.locator("#istNo")).toHaveClass(/\bon\b/);
  await page.keyboard.press("ArrowLeft");
  await expect(slide.locator(".lsm-cap")).toHaveText(/moves it to In review/);
  await expect(slide.locator("#istNo")).not.toHaveClass(/\bon\b/);
  await page.keyboard.press("ArrowRight");
  await expect(slide.locator("#istNo")).toHaveClass(/\bon\b/);
});

test("opens every hard-coded tour from the hash with all its slides found", async ({ page }) => {
  const warnings: string[] = [];
  page.on("console", msg => msg.type() === "warning" && warnings.push(msg.text()));
  await page.goto("/gh-aw/cracktro/#finale&tour=overview");
  await expect(page.locator(".cr-tourp")).toContainText("Overview");
  await expect(page.locator(".cr-tourp-n")).toHaveText("13/13");
  await page.goto("/gh-aw/cracktro/#github-agentic-workflows&tour=executive");
  await expect(page.locator(".cr-tourp")).toContainText("Executive briefing");
  await expect(page.locator(".cr-tourp-n")).toHaveText("1/11");
  const dots = page.locator(".cr-dots");
  for (const heading of ["CI/CD meets Continuous AI", "At 128 factories, a person still makes every merge", "Stop manually translating intent into code.", "Go Fan", "Hyperscale Agentics"]) {
    await expect(dots.getByRole("button", { name: at(slideNo(heading)), exact: true })).toBeVisible();
  }
  for (const heading of [
    "Enterprise",
    "Agentic jobs answer to the same rules as any other job",
    "Every job runs on your runners, and the compiler enforces it",
    "Every gate must agree before an agent's request becomes a write",
    "AW factory",
    "GıtHub Agentic Workflows",
  ]) {
    await expect(dots.getByRole("button", { name: at(slideNo(heading)), exact: true })).toHaveCount(0);
  }
  await page.keyboard.press("g");
  const tours = page.getByRole("group", { name: "Tours" });
  await expect(tours.getByRole("button")).toHaveCount(8);
  await expect(tours.getByRole("button", { name: /^Executive briefing/ })).toBeVisible();
  expect(warnings.filter(w => w.startsWith("CracktroDeck: tour "))).toEqual([]);
});

test("links each Go Fan example to the review issue and merged fix", async ({ page }) => {
  await page.goto("/gh-aw/cracktro/?motion=0#go-fan&tour=executive");
  const rows = page.locator(".gf-row");
  await expect(rows).toHaveCount(5);
  for (const row of await rows.all()) {
    await expect(row.getByRole("link", { name: /review issue/ })).toHaveAttribute("href", /^https:\/\/github\.com\/github\/gh-aw\/issues\/\d+$/);
    await expect(row.getByRole("link", { name: /merged pull request/ })).toHaveAttribute("href", /^https:\/\/github\.com\/github\/gh-aw\/pull\/\d+$/);
  }
});

test("cycles every deck skin with T and loads one from a link", async ({ page }) => {
  const errors: string[] = [];
  page.on("pageerror", error => errors.push(error.message));
  await page.goto("/gh-aw/cracktro/?skin=chiptune#security");
  const root = page.locator("html");
  await expect(root).toHaveAttribute("data-skin", "chiptune");
  expect(await page.evaluate(() => getComputedStyle(document.documentElement).getPropertyValue("--display"))).toContain("Monaspace");
  const seen: (string | null)[] = [];
  for (let i = 0; i < 12 && !seen.includes("chiptune"); i++) {
    await page.keyboard.press("t");
    seen.push(await root.getAttribute("data-skin"));
  }
  // every skin is reachable, each with a title, and the cycle returns to the start
  expect(seen.at(-1)).toBe("chiptune");
  expect(new Set(seen).size).toBe(seen.length);
  await page.keyboard.press("g");
  const help = await page.getByRole("region", { name: "Keyboard" }).locator("dd", { hasText: "Theme: next or previous look" }).textContent();
  expect(help?.match(/\((.*)\)/)?.[1].split(", ")).toHaveLength(seen.length);
  expect(errors).toEqual([]);
});

test("ends the slide map with a keyboard manual of every shortcut and touch gesture", async ({ page }) => {
  await page.goto("/gh-aw/cracktro/");
  await page.keyboard.press("g");
  const keys = page.getByRole("region", { name: "Keyboard" });
  await expect(page.locator(".cr-smp-body > :last-child")).toHaveClass(/smp-keys/);
  for (const group of ["Move", "Jump", "Show", "Slide map", "Design a view"]) await expect(keys.getByRole("heading", { name: group, exact: true })).toBeVisible();
  await expect(keys.locator("dt", { hasText: "Shift+Home" })).toHaveCount(1);
  await expect(keys).toContainText("First slide of the band");
  await expect(keys).toContainText("Previous or next slide, skipping in-slide steps");
  await expect(keys).toContainText("In the map: previous or next tile, in slide order");
  await expect(keys.locator(".cr-kb-k")).toHaveCount(102);
  await expect(keys).toContainText("Closed captioning (CC) in kiosk mode");
  await expect(keys.locator('.cr-kb-k.on[data-k="G"]')).toHaveCount(1);
  await expect(keys.locator('.cr-kb-arc[data-parts="Shift Home"]')).toHaveCount(1);
  await keys.locator('.cr-kb-k[data-k="G"]').hover();
  await expect(keys.locator(".cr-smp-kcap")).toContainText("Slide map");
  await expect(keys.getByRole("button")).toHaveCount(0);
  const touch = keys.locator(".cr-smp-ph");
  await expect(touch.getByRole("img", { name: /touch gestures/ })).toBeVisible();
  for (const g of ["Swipe ←", "Swipe →", "Swipe ↑", "Swipe ↓", "Tap", "Pinch in"]) await expect(touch.locator("dt", { hasText: g })).toHaveCount(1);
  await expect(touch).toContainText("Next step, or jump on a tile");
  await touch.locator("dt", { hasText: "Pinch in" }).hover();
  await expect(touch).toHaveClass(/solo/);
  await expect(touch.locator(".cr-ph-g.on .cr-ph-lb")).toHaveText("Slide map");
});

test("runs a ZoomIt-style break timer from the slide map or Ctrl+3", async ({ page }) => {
  await page.clock.install();
  await page.goto("/gh-aw/cracktro/");
  await page.keyboard.press("g");
  const lengths = page.getByRole("group", { name: "Break timer lengths" });
  await page.keyboard.press("b");
  await expect(lengths.getByRole("button", { name: /^10 min/ })).toBeFocused();
  await lengths.getByRole("button", { name: /^5 min/ }).click();
  const timer = page.getByRole("dialog", { name: "Break timer" }),
    time = timer.getByRole("timer");
  await expect(page.locator("dialog.cr-smp")).not.toHaveAttribute("open");
  await expect(time).toHaveText("5:00");
  await expect(timer).toContainText(/Back at/);
  await page.keyboard.press("ArrowUp");
  await expect(time).toHaveText("6:00");
  await page.keyboard.press("Space");
  await expect(timer).toContainText("Paused");
  const tick = timer.getByRole("button", { name: "Tick" });
  await expect(tick).toHaveAttribute("aria-pressed", "true");
  await page.keyboard.press("t");
  await expect(tick).toHaveAttribute("aria-pressed", "false");
  await page.keyboard.press("t");
  await expect(tick).toHaveAttribute("aria-pressed", "true");
  await page.clock.fastForward(30000);
  await expect(time).toHaveText("6:00");
  await page.keyboard.press("Space");
  await page.clock.fastForward(6 * 60000 + 5000);
  await expect(time).toHaveText(/^\+0:0\d$/);
  await expect(timer).toContainText("Time's up");
  await page.keyboard.press("Escape");
  await expect(timer).toBeHidden();

  // Ctrl+3 toggles the timer with the remembered length; the deck keys are back once it is closed
  await page.keyboard.press("Control+3");
  await expect(time).toHaveText("6:00");
  await page.keyboard.press("Control+3");
  await expect(timer).toBeHidden();
  await page.keyboard.press("g");
  await expect(lengths.getByRole("button", { name: /^6 min/ })).toHaveAttribute("aria-pressed", "true");
  // the map's top bar starts it at the remembered length too
  await page.locator("dialog.cr-smp .cr-smp-bar").getByRole("button", { name: "Break timer" }).click();
  await expect(time).toHaveText("6:00");
  await expect(timer).toBeFocused();
});

test("animates the break timer in and out as a view transition unless motion is reduced", async ({ page }) => {
  await page.emulateMedia({ reducedMotion: "no-preference" });
  await page.goto("/gh-aw/cracktro/");
  const timer = page.getByRole("dialog", { name: "Break timer" });
  const press = () =>
    page.evaluate(() => {
      dispatchEvent(new KeyboardEvent("keydown", { key: "3", code: "Digit3", ctrlKey: true, bubbles: true }));
      return { open: (document.querySelector("dialog.cr-tmr") as HTMLDialogElement).open, vt: document.documentElement.classList.contains("tmr-vt") };
    });
  // the dialog opens in the transition's update, after the old state is captured
  expect(await press()).toEqual({ open: false, vt: true });
  await expect(timer).toBeVisible();
  await expect(timer).toHaveCSS("view-transition-name", "cracktro-timer");
  await expect(page.locator("html")).not.toHaveClass(/\btmr-vt\b/);
  await page.keyboard.press("Escape");
  await expect(timer).toBeHidden();
  await expect(page.locator("html")).not.toHaveClass(/\btmr-vt\b/);
  // reduced motion (and browsers without the API) open and close it at once
  await page.emulateMedia({ reducedMotion: "reduce" });
  expect(await press()).toEqual({ open: true, vt: false });
  await page.keyboard.press("Escape");
  await expect(timer).toBeHidden();
  await page.emulateMedia({ reducedMotion: "no-preference" });
  await page.evaluate(() => ((document as any).startViewTransition = undefined));
  expect(await press()).toEqual({ open: true, vt: false });
});

test("keeps an example in a view only together with its pattern slide", async ({ page }) => {
  const view = (s: string[]) => Buffer.from(JSON.stringify({ s })).toString("base64url");
  await page.goto(`/gh-aw/cracktro/#github-agentic-workflows&view=${view(["github-agentic-workflows", "repo-assist"])}`);
  await expect(page.locator(".cr-tourp-n")).toHaveText("1/1");
  await page.evaluate(h => (location.hash = h), `#daily-improvers&view=${view(["daily-improvers", "repo-assist"])}`);
  await expect(page.locator(".cr-tourp-n")).toHaveText("1/2");
  await page.keyboard.press("ArrowDown");
  await expect(page).toHaveURL(/#repo-assist&view=/);

  // in design mode, unpicking a pattern drops its examples and disables their tiles
  await page.keyboard.press("g");
  await page.getByRole("button", { name: /^Design a view/ }).click();
  const pattern = page.getByRole("button", { name: /: Daily Improvers$/ }),
    example = page.getByRole("button", { name: /: Repo Assist$/ });
  await expect(example).toHaveAttribute("aria-pressed", "true");
  await pattern.click();
  await expect(example).toHaveAttribute("aria-pressed", "false");
  await expect(example).toHaveAttribute("aria-disabled", "true");
  await example.click();
  await expect(example).toHaveAttribute("aria-pressed", "false");
  await expect(page.getByRole("group", { name: "Design a view" })).toContainText(`0 of ${SLIDES.length} slides`);
  await pattern.click();
  await expect(example).not.toHaveAttribute("aria-disabled");
});

// A tiny second deck on runtime.js alone: no talk content, themes, solo labels or sound service.
const TINY_DECK = `<!doctype html><html lang="en"><head><meta charset="utf-8"><title>Tiny deck</title></head><body>
<script src="./runtime.js"></script>
<script>
  window.hooks = [];
  window.themes = [];
  let steps = 0;
  const query = new URLSearchParams(location.search);
  const last = query.get("last");
  const examples = query.has("examples");
  // ?reveal gives Goodbye three in-slide steps (window.shown); entering backwards shows them all
  window.shown = 0;
  const reveal = query.has("reveal")
    ? {
        enter: d => (window.shown = d < 0 ? 3 : 0),
        onNext: () => window.shown < 3 && ++window.shown > 0,
        onPrev: () => window.shown > 0 && --window.shown >= 0,
        steps: () => [window.shown, 3],
      }
    : {};
  // ?auto reveals them on its own like the deck's timed slides, one per 700 ms of the slide clock (enter stamps
  // CracktroDeck.now(), tick reads t); window.seen logs every step shown
  window.seen = [];
  let t0 = 0;
  if (query.has("auto"))
    Object.assign(reveal, {
      enter: () => {
        t0 = CracktroDeck.now();
        window.seen.push((window.shown = 0));
      },
      tick: t => {
        const k = Math.max(0, Math.min(3, Math.floor((t - t0) / 700)));
        if (k !== window.shown) window.seen.push((window.shown = k));
      },
    });
  let muted = query.get("sound") === "off";
  const sound = query.has("sound")
    ? { get muted() { return muted; }, toggle: () => (muted = !muted), unlock: () => hooks.push("unlock"), theme: s => themes.push(s), cut() {}, techno() {}, slide() {}, touch() {}, step() {} }
    : undefined;
  window.deck = window.CracktroDeck.create({
    slides: ({ h, letters, current }) => {
      const slide = (group, title, extra = {}) => ({ group, notes: title + " notes", el: h("section", { class: "slide" }, h("h2", {}, letters(title))), ...extra });
      return [
        slide("intro", "Hello", {
          enter: d => hooks.push("enter:" + d),
          onNext: () => steps++ < 1 && hooks.push("step") > 0,
          onKey: e => e.key === "x" && hooks.push("key:" + current().notes) > 0,
        }),
        slide("outro", "Goodbye", reveal),
        slide("part", "Alpha", { notes: "What: <b>bold</b> stays text\\nWhy: Labels split cues.", ...(examples ? { key: "alpha" } : {}) }),
        ...(examples ? [slide("part", "Alpha example", { under: "alpha" })] : []),
        slide("part", "Beta", query.has("evidence") ? { evidence: { kind: "run", title: "Tiny run", lines: ["ok"], first: 1, href: "https://github.github.com/gh-aw/introduction/overview/" } } : {}),
      ];
    },
    bands: { part: ["Part one", "The only band"] },
    tours: { ends: { title: "Both ends", summary: "first and last", slides: ["hello", "goodbye"] }, part: { title: "Just the part", bands: ["part"] }, ghost: { slides: ["nope"] } },
    last: last === "none" ? null : last || "outro",
    kioskInterval: +query.get("kiosk") || undefined,
    captions: query.has("cc")
      ? {
          scripts: {
            hello:
              query.get("cc") === "long"
                ? ["Opening words come first in this long turn, then many more words follow on and on across several caption rows until the closing words."]
                : ["Good evening, the top story.", "Thanks, glad to be here."],
          },
        }
      : undefined,
    voice: query.has("vt")
      ? { base: "voice/tiny-", slides: { hello: [query.get("vt") === "stale" ? "00000000" : "${captionHash(["Good evening, the top story.", "Thanks, glad to be here."])}", 3] } }
      : undefined,
    sound,
    ...(query.has("skins")
      ? {
          type: { mono: '"Tiny Mono", monospace', weight: 450, faces: [{ family: "Tiny Mono", src: "fonts/tiny-mono.woff2" }] },
          tokens: { "--tiny": "deck" },
          skin: "plain",
          skins: {
            plain: { title: "Plain" },
            ink: {
              title: "Ink",
              summary: "dotted, flat",
              band: { pattern: "dots", glow: 0 },
              tokens: { "--ui-accent": "#4493f8", "--tiny": "ink" },
              type: { display: "var(--mono)", tracking: "0.02em" },
              sound: { music: false, echo: 0.5 },
            },
          },
        }
      : {}),
  });
</script></body></html>`;

test.describe("reusable runtime", () => {
  const open = async (page: Page, path: string) => {
    const requests: string[] = [];
    const errors: string[] = [];
    page.on("pageerror", error => errors.push(error.message));
    page.on("request", request => requests.push(new URL(request.url()).pathname));
    await page.route("**/gh-aw/cracktro/tiny.html*", route => route.fulfill({ contentType: "text/html", body: TINY_DECK }));
    await page.goto(path);
    return { requests, errors };
  };
  const heading = (page: Page) => page.locator(".slide.active h2");

  test("runs a second deck without the talk's content, theme or sound", async ({ page }) => {
    const { requests, errors } = await open(page, "/gh-aw/cracktro/tiny.html#2");
    await expect(page.locator(".slide")).toHaveCount(5);
    await expect(page.locator(CURRENT)).toHaveAttribute("aria-label", at(2));
    await expect(heading(page)).toHaveText("Part one");
    await expect(page.locator(".cr-snd")).toHaveCount(0);
    await expect(page.locator(".cr-wzb")).toHaveCount(0);
    await expect(page.locator(".stage")).not.toContainText(/agentic|github/i);
    expect(await page.locator(".cr-dots .cr-drow").evaluateAll(rows => rows.map(r => r.getAttribute("title")))).toEqual(["intro", "Part one", "outro"]);
    expect(requests.filter(p => /\/(?:deck|ops-visuals)\.js$/.test(p))).toEqual([]);
    expect(await page.evaluate(() => typeof (window as unknown as { sfx?: unknown }).sfx)).toBe("undefined");

    await page.keyboard.press("Alt+ArrowRight");
    await expect(page).toHaveURL(/#alpha$/);
    await expect(heading(page)).toHaveText("Alpha");
    await page.keyboard.press("End");
    await expect(page).toHaveURL(/#goodbye$/);
    await expect(heading(page)).toHaveText("Goodbye");
    await page.keyboard.press("m");
    await expect(page).toHaveURL(/#goodbye$/);
    expect(errors).toEqual([]);
  });

  test("gives every deck the agentic workflow kit (CracktroDeck.aw)", async ({ page }) => {
    const { errors } = await open(page, "/gh-aw/cracktro/tiny.html");
    await expect(heading(page)).toHaveText("Hello");
    const got = await page.evaluate(() => {
      const { aw } = (window as unknown as { CracktroDeck: typeof CracktroDeck }).CracktroDeck;
      const a = aw.pickEngine(),
        b = aw.pickEngine();
      const seq = Array.from({ length: 12 }, () => a());
      const throws = (fn: () => unknown) => {
        try {
          fn();
          return "";
        } catch (e) {
          return (e as Error).message;
        }
      };
      const svg = aw.svg(
        { viewBox: "0 0 400 200", label: "Flow" },
        aw.arrows("t"),
        aw.agent({ id: "a1", x: 60, y: 60, w: 200, engine: "claude" }),
        aw.contributor({ x: 60, y: 150, w: 220 }),
        aw.wire({ d: "M0 0H10", color: "b", prefix: "t" })
      );
      document.body.append(svg);
      const badge = aw.badge({ x: 0, y: 0, r: 20, icon: "pr" });
      const agent = aw.agent({ x: 50, y: 60, engine: "claude" });
      const disc = aw.badge({ x: 50, y: 60, engine: "claude" });
      const arrow = aw.arrow("z", "#fff", 6);
      // @ts-expect-error exercise the runtime's unknown-icon guard
      const unknownIcon = throws(() => aw.icon("nope", 0, 0, 24));
      // @ts-expect-error exercise the runtime's mascot guard
      const realPerson = throws(() => aw.developer({ x: 0, y: 0, avatar: "octocat" }));
      return {
        same: seq.join() === Array.from({ length: 12 }, () => b()).join(),
        known: seq.every(e => aw.engines.includes(e)),
        enginesMode: aw.enginesMode(),
        declared: [aw.pickEngine()("claude"), aw.pickEngine()()],
        merge: aw.icon("merge", 0, 0, 32).getAttribute("transform"),
        inheritFill: aw.icon("pr", 0, 0, 24, null).hasAttribute("fill"),
        badgeIsAgentDisc: [...disc.children].every((node, i) => node.isEqualNode(agent.children[i])),
        badgeIcon: [...badge.querySelectorAll("[fill]")].map(node => node.getAttribute("fill")),
        arrow: [arrow.id, arrow.getAttribute("markerWidth"), arrow.querySelector("path")?.getAttribute("fill")],
        unknownIcon,
        realPerson,
        role: svg.getAttribute("role"),
        label: svg.getAttribute("aria-label"),
        disc: svg.querySelector("#a1 circle")?.getAttribute("fill"),
        pill: svg.querySelector("#a1 .fm-pill text")?.textContent,
        avatar: svg.querySelector("image")?.getAttribute("href"),
        clip: svg.querySelector("clipPath")?.id === svg.querySelector("image")?.getAttribute("clip-path")?.slice(5, -1),
        marker: svg.querySelector(".fm-wire.b")?.getAttribute("marker-end"),
        taskOpacity: getComputedStyle(svg.querySelector("#a1")!).opacity,
      };
    });
    expect(got.same).toBe(true);
    expect(got.known).toBe(true);
    // Without a cracktro-engines meta the picker returns each workflow's declared engine (copilot when omitted).
    expect(got.enginesMode).toBe("workflow");
    expect(got.declared).toEqual(["claude", "copilot"]);
    expect(got.merge).toContain("scale(2)");
    expect(got.inheritFill).toBe(false);
    expect(got.badgeIsAgentDisc).toBe(true);
    expect(got.badgeIcon).toEqual(expect.arrayContaining(["#8957e5", "#f0f6fc"]));
    expect(got.arrow).toEqual(["z", "6", "#fff"]);
    expect(got.unknownIcon).toMatch(/unknown icon "nope"/);
    expect(got.realPerson).toMatch(/people are only the mascots mona, ducky/);
    expect(got).toMatchObject({ role: "img", label: "Flow", disc: "#d97757", pill: "Claude", avatar: "assets/avatars/ducky.jpg", clip: true, marker: "url(#tB)", taskOpacity: "0.45" });
    expect(errors).toEqual([]);
  });

  test("runs agentic workflow processes (aw.lanes, aw.edges, aw.process, aw.cues)", async ({ page }) => {
    const { errors } = await open(page, "/gh-aw/cracktro/tiny.html");
    await expect(heading(page)).toHaveText("Hello");
    const got = await page.evaluate(() => {
      const { aw, s } = (window as unknown as { CracktroDeck: typeof CracktroDeck }).CracktroDeck;
      const svg = aw.svg(
        { viewBox: "0 0 800 300" },
        aw.lanes(
          [
            [0, 400, "AGENTS"],
            [400, 800, "PEOPLE"],
          ],
          { id: "pL", width: 800, height: 300 }
        ),
        aw.arrows("p"),
        aw.edges(
          [
            ["e1", "M100 100H300", "p", ["opens", "PR"], 200, 80],
            ["e2", "M300 100H600", "b", null],
          ],
          { prefix: "p" }
        ),
        aw.agent({ id: "n0", x: 100, y: 100 }),
        aw.box({ id: "n1", x: 300, y: 100, icon: "pr" }),
        aw.maintainer({ id: "n2", x: 600, y: 100, w: 0 }),
        s("circle", { class: "fm-dot", r: 9 })
      );
      document.body.append(svg);
      const log: string[] = [];
      const flow = aw.process({
        svg,
        seq: [
          ["e1", "n1"],
          [null, "n1", 500],
          ["e2", "n2"],
        ],
        start: 100,
        step: 1000,
        hold: 400,
        first: "n0",
        lane: { n0: 0, n1: 0, n2: 1 },
        lanePrefix: "pL",
        stages: { null: (f: number, k: number) => log.push(`stage ${k}`) },
        pop: (k: number) => log.push(`pop ${k}`),
        onArrive: (k: number, n: string) => log.push(`arrive ${k} ${n}`),
      });
      const dot = svg.querySelector(".fm-dot") as SVGElement;
      const at = (ms: number) => (flow.tick(1 + ms), { on: [...svg.querySelectorAll(".on")].map(e => e.id).join(), hot: [...svg.querySelectorAll(".hot")].map(e => e.id).join(), dot: dot.style.opacity });
      flow.reset();
      const snapshots = [at(0), at(500), at(950), at(1300), at(2000), at(2500), at(2700)];
      const wrapped = at(flow.cycle + 10);
      const cues = aw.cues({ svg, pop: (k: number) => log.push(`fly ${k}`) });
      const { at: cue, flight } = cues.clear();
      cue(50, () => log.push("cue"));
      flight(100, "e2", 200, "#4493f8", 3);
      cues.play(150);
      const flying = { hot: svg.querySelector("#e2")!.classList.contains("hot"), fill: dot.getAttribute("fill"), dot: dot.style.opacity };
      cues.play(400);
      return {
        lanes: [...svg.querySelectorAll(".mra-lane")].map(e => e.id + ":" + e.textContent).join(),
        dividers: svg.querySelectorAll(".fm-div").length,
        label: svg.querySelector("#e1 + .mra-l")?.textContent,
        tspans: svg.querySelectorAll("#e1 + .mra-l tspan").length,
        unlabelled: svg.querySelector("#e2")?.nextElementSibling?.classList.contains("mra-l"),
        marker: svg.querySelector("#e2")?.getAttribute("marker-end"),
        timeline: aw.timeline(
          [
            ["a", "x"],
            [null, "y", 500],
          ],
          100,
          1000
        ),
        cycle: flow.cycle,
        snapshots,
        wrapped,
        flying,
        landed: { hot: svg.querySelector("#e2")!.classList.contains("hot"), dot: dot.style.opacity },
        log,
      };
    });
    expect(got).toMatchObject({ lanes: "pL0:AGENTS,pL1:PEOPLE", dividers: 1, label: "opensPR", tspans: 2, unlabelled: false, marker: "url(#pB)", timeline: { at: [100, 1100], end: 1600 }, cycle: 3000 });
    expect(got.snapshots).toEqual([
      { on: "pL0,n0", hot: "", dot: "0" },
      { on: "pL0,n0", hot: "e1", dot: "1" },
      { on: "pL0,n0,n1", hot: "e1", dot: "1" },
      { on: "pL0,n0,n1", hot: "", dot: "0" },
      { on: "pL0,n0,n1", hot: "e2", dot: "1" },
      { on: "pL0,pL1,n0,n1,n2", hot: "e2", dot: "1" },
      { on: "pL0,pL1,n0,n1,n2", hot: "", dot: "0" },
    ]);
    expect(got.wrapped).toEqual({ on: "pL0,n0", hot: "", dot: "0" });
    expect(got.flying).toEqual({ hot: true, fill: "#4493f8", dot: "1" });
    expect(got.landed).toEqual({ hot: false, dot: "0" });
    expect(got.log).toEqual(["pop 0", "pop 0", "arrive 0 n1", "stage 1", "pop 0", "pop 2", "arrive 2 n2", "cue", "fly 3"]);
    expect(errors).toEqual([]);
  });

  test("builds concept slides (aw.concept, aw.conceptTheme, aw.tiles, aw.race)", async ({ page }) => {
    const { errors } = await open(page, "/gh-aw/cracktro/tiny.html");
    await expect(heading(page)).toHaveText("Hello");
    const got = await page.evaluate(() => {
      const { aw } = (window as unknown as { CracktroDeck: { aw: Record<string, any> } }).CracktroDeck;
      const log: string[] = [];
      const tiles = aw.tiles({ n: 3, glyphs: ["pr"], rand: () => 0 });
      const split = aw.concept({ group: "g", kicker: "K", problem: "P", answer: "A", visual: tiles });
      const race = aw.race({ slow: { label: "slow", ms: 1000 }, fast: { label: "fast", ms: 250 }, max: 3, delay: 1100, rest: 500, onSlow: () => log.push("slow"), onFast: (n: number) => log.push(`fast ${n}`) });
      const center = aw.concept({
        group: "g",
        layout: "center",
        cls: "x",
        kicker: "K",
        problem: "P",
        answer: ["A", "B"],
        visual: race,
        mascot: "m.png",
        enter(this: unknown, d: number) {
          log.push(`enter ${d} ${this === center}`);
        },
        tick: (t: number) => log.push(`tick ${t}`),
      });
      const kids = (el: Element) => [...el.children].map(e => e.className).join();
      const trays = () => [...race.el.querySelectorAll(".cn-tray")].map(e => e.children.length).join();
      const fills = () => [...race.el.querySelectorAll(".cn-pill i")].map(e => (e as HTMLElement).style.width).join();
      center.enter(1);
      center.tick(10);
      center.tick(1760);
      const mid = { trays: trays(), fills: fills() };
      center.tick(2120);
      const lap = { trays: trays(), fills: fills() };
      center.tick(2615);
      const rested = trays();
      center.tick(2700);
      center.enter(-1);
      tiles.tick(200);
      return {
        split: { cls: split.el.className, slide: kids(split.el), copy: kids(split.el.firstElementChild!), group: split.group },
        center: { cls: center.el.className, slide: kids(center.el), copy: kids(center.el.firstElementChild!), go: [...center.el.querySelectorAll(".cn-go")].map(e => e.textContent).join() },
        mascot: center.el.querySelector(".cn-mascot image")?.getAttribute("href"),
        labels: [...race.el.querySelectorAll(".cn-pill span")].map(e => e.textContent).join(),
        tiles: {
          count: tiles.el.children.length,
          n: tiles.el.style.getPropertyValue("--n"),
          glyphs: tiles.el.querySelectorAll(".cn-tile.g.grey svg").length,
          last: (tiles.el.lastElementChild as HTMLElement).style.getPropertyValue("--i"),
          flipped: tiles.el.firstElementChild!.classList.contains("flip"),
        },
        mid,
        lap,
        rested,
        reset: { trays: trays(), fills: fills() },
        log,
        theme: aw.conceptTheme({ ang: 1, music: "m" }),
      };
    });
    expect(got.split).toEqual({ cls: "slide cn cn-split", slide: "cn-copy,cn-tiles cn-vis", copy: "kicker,cn-stop,cn-go", group: "g" });
    expect(got.center).toEqual({ cls: "slide cn cn-center x", slide: "cn-copy,cn-mascot", copy: "kicker,cn-stop,cn-vs cn-vis,cn-go,cn-go", go: "A,B" });
    expect(got).toMatchObject({ mascot: "m.png", labels: "slow,fast", tiles: { count: 9, n: "3", glyphs: 9, last: "4", flipped: true } });
    expect(got.mid).toEqual({ trays: "0,2", fills: "65%,60%" });
    expect(got.lap).toEqual({ trays: "1,3", fills: "100%,100%" });
    expect(got.rested).toBe("0,0");
    expect(got.reset).toEqual({ trays: "0,0", fills: "0px,0px" });
    expect(got.log).toEqual(["enter 1 true", "tick 10", "fast 1", "fast 2", "tick 1760", "fast 3", "slow", "tick 2120", "tick 2615", "tick 2700", "enter -1 true"]);
    expect(got.theme).toMatchObject({ light: true, grid: [200, 209, 218, 0, 0], ang: 1, music: "m", prog: [0] });
    expect(errors).toEqual([]);
  });

  test("builds timelines, activity grids and crews (aw.history, aw.activity, aw.crew) with mascot people", async ({ page }) => {
    const { requests, errors } = await open(page, "/gh-aw/cracktro/tiny.html");
    await expect(heading(page)).toHaveText("Hello");
    const got = await page.evaluate(() => {
      const { aw } = (window as unknown as { CracktroDeck: { aw: Record<string, any> } }).CracktroDeck;
      const throws = (f: () => unknown) => {
        try {
          f();
          return "";
        } catch (e) {
          return (e as Error).message;
        }
      };
      const kd = (key: string, init: KeyboardEventInit = {}) => new KeyboardEvent("keydown", { key, ...init });
      // Without a cracktro-people meta every person is a mascot, even one with a login.
      const people = { mode: aw.people(), login: aw.who({ login: "octocat", role: "maintainer" }, 0), alt: aw.who({}, 1).mascot, engine: aw.who({ engine: "copilot" }).kind };
      const r1 = aw.rand(7),
        r2 = aw.rand(7);
      const rand = [r1(), r1()].join() === [r2(), r2()].join();
      const crew = aw.crew({
        groups: [
          { name: "Core", members: [{ login: "octocat" }, { mascot: "ducky", weight: 3 }] },
          { name: "Agents", color: "#a371f7", members: [{ engine: "claude" }] },
        ],
      });
      // Teams: group hosts (people stay mascots), a ring legend, stacked one-person groups and labelled rows.
      const teams = aw.crew({
        stack: true,
        legend: [
          { label: "docs", color: "#ffa657" },
          { label: "cli", color: "#4493f8" },
        ],
        groups: [
          { name: "Docs", host: { login: "octocat" }, members: [{ mascot: "mona", colors: ["#ffa657", "#4493f8"] }, { mascot: "ducky" }] },
          { name: "Solo A", members: [{ mascot: "ducky" }] },
          { name: "Solo B", hostLabel: "Run by", host: { engine: "copilot" }, members: [{ engine: "codex" }] },
        ],
      });
      const box = (i: number) => (teams.el.querySelectorAll(".cw-box")[i] as HTMLElement).style;
      const rows = aw.crew({
        layout: "rows",
        groups: [
          { name: "Crew", host: { mascot: "ducky" }, members: [{ mascot: "mona" }, { engine: "claude" }] },
          { name: "New", members: [{ mascot: "ducky" }] },
        ],
      });
      const progress: number[] = [];
      const seen: string[] = [];
      const hist = aw.history({
        events: [
          { date: "2026-03-01", title: "B" },
          { date: "2026-01-01", title: "A", big: true },
          { date: "2026-10-28", title: "GA", who: { login: "octocat" } },
        ],
        onEvent: (e: { title: string }) => seen.push(e.title),
        onProgress: (u: number) => progress.push(u),
      });
      const on = () => [...hist.el.querySelectorAll(".hs-ev.on")].length;
      const start = { at: hist.at(), stops: hist.stops, on: on() };
      hist.next();
      for (let t = 16; t < 20000; t += 16) hist.tick(t);
      const first = { at: hist.at(), on: on(), seen: seen.join() };
      const keys = { home: hist.key(kd("Home")), p: hist.key(kd("p")), ctrlA: hist.key(kd("a", { ctrlKey: true })), dot: hist.key(kd(".")) };
      const atEnd = hist.at();
      const play = hist.key(kd("A"));
      hist.reset(-1);
      const all = { at: hist.at(), on: on(), next: hist.next() };
      hist.reset(1);
      const act = aw.activity({ start: "2026-01-01", counts: [0, 1, 2, 3, 4, 5, 0, 8], caption: "Commits per day", unit: "commits" });
      const total = () => act.el.querySelector(".ac-n b")!.textContent;
      const grid = { days: act.days, cells: act.el.querySelectorAll("rect").length, shown: act.shown(), total: total(), label: act.el.getAttribute("aria-label") };
      act.show("2026-01-04");
      const mid = { shown: act.shown(), total: total(), hot: act.el.querySelectorAll("rect.hot").length, on: act.el.classList.contains("on") };
      act.show(Date.parse("2025-12-31"));
      const before = act.shown();
      act.show();
      const full = { shown: act.shown(), total: total(), off: act.el.querySelectorAll("rect.off").length, hot: act.el.querySelectorAll("rect.hot").length };
      return {
        people,
        rand,
        crew: {
          boxes: [...crew.el.querySelectorAll(".cw-box > b")].map(e => e.textContent).join(),
          labels: [...crew.el.querySelectorAll(".cw-l b")].map(e => e.textContent).join(),
          srcs: [...crew.el.querySelectorAll("img")].map(e => e.getAttribute("src")).join(),
          engines: crew.el.querySelectorAll(".cw-face.eng").length,
        },
        teams: {
          boxes: teams.el.querySelectorAll(".cw-box").length,
          stacked: box(1).left === box(2).left && box(1).top !== box(2).top && box(0).left !== box(1).left,
          hosts: [...teams.el.querySelectorAll(".cw-host")].map(e => e.textContent).join(),
          key: [...teams.el.querySelectorAll(".cw-key span")].map(e => e.textContent).join(),
          multi: (teams.el.querySelector(".cw-b") as HTMLElement).style.getPropertyValue("--ring").includes("#4493f8"),
          rows: [...rows.el.querySelectorAll(".cw-tag")].map(e => e.textContent).join("|"),
          rowBubbles: rows.el.querySelectorAll(".cw-b").length,
          rowBoxes: rows.el.querySelectorAll(".cw-box").length,
        },
        hist: { start, first, keys, atEnd, play, all, label: hist.el.getAttribute("aria-label"), who: hist.el.querySelector(".hs-who")?.textContent, rising: progress[0] === 0 && Math.max(...progress) === 1 },
        grid,
        mid,
        before,
        full,
        errors: {
          history: throws(() => aw.history({ events: [{ date: "soon", title: "x" }] })),
          empty: throws(() => aw.history({ events: [] })),
          counts: throws(() => aw.activity({ start: "2026-01-01", counts: [1, -1] })),
          start: throws(() => aw.activity({ start: "someday", counts: [1] })),
          date: throws(() => act.show("someday")),
          mascot: throws(() => aw.who({ mascot: "octocat" })),
          crew: throws(() => aw.crew({ groups: [] })),
        },
      };
    });
    expect(got.people).toEqual({ mode: "mascots", login: { kind: "mascot", mascot: "mona", label: "Mona", sub: "maintainer", src: "assets/avatars/mona.jpg" }, alt: "ducky", engine: "engine" });
    expect(got.rand).toBe(true);
    expect(got.crew).toEqual({ boxes: "Core,Agents", labels: "Mona,Ducky,Claude", srcs: "assets/avatars/mona.jpg,assets/avatars/ducky.jpg", engines: 1 });
    expect(got.teams).toEqual({ boxes: 3, stacked: true, hosts: "Hosted byMona,Run byCopilot", key: "docs,cli", multi: true, rows: "Crew2Hosted byDucky|New1", rowBubbles: 3, rowBoxes: 0 });
    expect(got.hist.start).toEqual({ at: -1, stops: 4, on: 0 });
    expect(got.hist.first).toEqual({ at: 0, on: 1, seen: "A" });
    expect(got.hist.keys).toEqual({ home: false, p: false, ctrlA: false, dot: true });
    expect(got.hist.atEnd).toBe(3);
    expect(got.hist.play).toBe(true);
    expect(got.hist.all).toEqual({ at: 3, on: 3, next: false });
    expect(got.hist).toMatchObject({ label: "1 Jan 2026: A; 1 Mar 2026: B; 28 Oct 2026: GA", who: "Mona", rising: true });
    expect(got.grid).toEqual({ days: 8, cells: 8, shown: 0, total: "0", label: "Commits per day: 23 commits, 1 Jan 2026 to 8 Jan 2026" });
    expect(got.mid).toEqual({ shown: 4, total: "6", hot: 3, on: true });
    expect(got.before).toBe(0);
    expect(got.full).toEqual({ shown: 8, total: "23", off: 0, hot: 0 });
    expect(got.errors).toEqual({
      history: 'CracktroDeck.aw.history: invalid date "soon"',
      empty: "CracktroDeck.aw.history: no events",
      counts: "CracktroDeck.aw.activity: counts must be non-negative numbers",
      start: 'CracktroDeck.aw.activity: invalid start "someday"',
      date: 'CracktroDeck.aw.activity: invalid date "someday"',
      mascot: expect.stringContaining('unknown mascot "octocat"'),
      crew: "CracktroDeck.aw.crew: no groups",
    });
    expect(requests.filter(p => p.endsWith(".png") && !p.includes("/assets/avatars/"))).toEqual([]);
    expect(errors).toEqual([]);
  });

  test("draws people with a login as GitHub users when the layout sets people: github", async ({ page }) => {
    const errors: string[] = [];
    page.on("pageerror", error => errors.push(error.message));
    // Never load real avatars in tests: answer any github.com request with an empty response.
    await page.route("https://github.com/**", route => route.fulfill({ status: 204, body: "" }));
    await page.route("**/gh-aw/cracktro/tiny-gh.html*", route => route.fulfill({ contentType: "text/html", body: TINY_DECK.replace('<meta charset="utf-8">', '<meta charset="utf-8"><meta name="cracktro-people" content="github">') }));
    await page.goto("/gh-aw/cracktro/tiny-gh.html");
    await expect(heading(page)).toHaveText("Hello");
    const got = await page.evaluate(() => {
      const { aw } = (window as unknown as { CracktroDeck: { aw: Record<string, any> } }).CracktroDeck;
      let invalid = "";
      try {
        aw.who({ login: "-bad login" });
      } catch (e) {
        invalid = (e as Error).message;
      }
      return { mode: aw.people(), login: aw.who({ login: "octocat", role: "maintainer" }), anon: aw.who({}, 1).kind, invalid };
    });
    expect(got).toEqual({
      mode: "github",
      login: { kind: "github", label: "@octocat", sub: "maintainer", src: "https://github.com/octocat.png?size=160" },
      anon: "mascot",
      invalid: 'CracktroDeck.aw: invalid GitHub login "-bad login"',
    });
    expect(errors).toEqual([]);
  });

  test("draws seeded random engines when the layout sets engines: random", async ({ page }) => {
    const errors: string[] = [];
    page.on("pageerror", error => errors.push(error.message));
    await page.route("**/gh-aw/cracktro/tiny-rnd.html*", route => route.fulfill({ contentType: "text/html", body: TINY_DECK.replace('<meta charset="utf-8">', '<meta charset="utf-8"><meta name="cracktro-engines" content="random">') }));
    await page.goto("/gh-aw/cracktro/tiny-rnd.html");
    await expect(heading(page)).toHaveText("Hello");
    const got = await page.evaluate(() => {
      const { aw } = (window as unknown as { CracktroDeck: { aw: Record<string, any> } }).CracktroDeck;
      const a = aw.pickEngine(),
        b = aw.pickEngine();
      const seq = Array.from({ length: 12 }, () => a("claude"));
      return { mode: aw.enginesMode(), same: seq.join() === Array.from({ length: 12 }, () => b()).join(), distinct: new Set(seq).size };
    });
    // Random mode ignores the declared engine and draws the same seeded sequence on every load.
    expect(got.mode).toBe("random");
    expect(got.same).toBe(true);
    expect(got.distinct).toBeGreaterThan(1);
    expect(errors).toEqual([]);
  });

  test("calls slide hooks and follows the URL hash", async ({ page }) => {
    const { errors } = await open(page, "/gh-aw/cracktro/tiny.html");
    await expect(heading(page)).toHaveText("Hello");
    await page.keyboard.press("x");
    // Cmd/Alt+Left/Right change slide without running in-slide steps; Right runs a step first, like Space
    await page.keyboard.press("Alt+ArrowRight");
    await expect(page).toHaveURL(/#part-one$/);
    await page.keyboard.press("Alt+ArrowLeft");
    await expect(page).toHaveURL(/#hello$/);
    await page.keyboard.press("Control+ArrowRight");
    await expect(page).toHaveURL(/#hello$/);
    await page.keyboard.press("Meta+ArrowRight");
    await expect(page).toHaveURL(/#part-one$/);
    await page.keyboard.press("Meta+ArrowLeft");
    await expect(page).toHaveURL(/#hello$/);
    await page.keyboard.press("ArrowRight");
    await expect(page).toHaveURL(/#hello$/);
    expect(await page.evaluate(() => (window as unknown as { hooks: string[] }).hooks)).toEqual(["enter:1", "key:Hello notes", "enter:-1", "enter:-1", "step"]);
    await page.keyboard.press("ArrowRight");
    await expect(page).toHaveURL(/#part-one$/);
    await page.keyboard.press("ArrowLeft");
    await expect(page).toHaveURL(/#hello$/);
    await page.evaluate(() => (location.hash = "#beta"));
    await expect(heading(page)).toHaveText("Beta");
    await page.keyboard.press("PageUp");
    await expect(heading(page)).toHaveText("Hello");
    await page.keyboard.press("PageDown");
    await expect(heading(page)).toHaveText("Part one");
    await page.evaluate(() => (location.hash = "#beta"));
    await expect(heading(page)).toHaveText("Beta");
    await page.keyboard.press("Shift+Home");
    await expect(heading(page)).toHaveText("Part one");
    await page.keyboard.press("Home");
    await expect(heading(page)).toHaveText("Hello");
    expect(errors).toEqual([]);
  });

  test("shows a slide's in-slide steps in a subtle indicator so → reads as step or slide", async ({ page }) => {
    const { errors } = await open(page, "/gh-aw/cracktro/tiny.html?reveal#hello");
    const stp = page.locator(".cr-stp");
    // slides without steps() show nothing
    await expect(stp).not.toHaveClass(/\bon\b/);
    await page.evaluate(() => (location.hash = "#goodbye"));
    await expect(heading(page)).toHaveText("Goodbye");
    await expect(stp).toHaveClass(/\bon\b/);
    await expect(stp.locator("i")).toHaveCount(3);
    await expect(stp.locator("i.d")).toHaveCount(0);
    await expect(stp).toHaveAttribute("aria-label", "Step 0 of 3 shown · → runs the next step");
    await page.keyboard.press("ArrowRight");
    await page.keyboard.press("ArrowRight");
    await expect(stp.locator("i.d")).toHaveCount(2);
    await expect(stp).not.toHaveClass(/\bend\b/);
    await page.keyboard.press("ArrowRight");
    await expect(stp.locator("i.d")).toHaveCount(3);
    await expect(stp).toHaveClass(/\bend\b/);
    await expect(stp).toHaveAttribute("aria-label", "Last step shown (3 of 3) · → next slide");
    await page.keyboard.press("ArrowLeft");
    await expect(stp.locator("i.d")).toHaveCount(2);
    await expect(stp).not.toHaveClass(/\bend\b/);
    expect(errors).toEqual([]);
  });

  test("switches data-driven skins: themes, chrome tokens, typography and sound", async ({ page }) => {
    const { errors } = await open(page, "/gh-aw/cracktro/tiny.html?skins&sound#alpha");
    const root = page.locator("html");
    const css = (name: string) => page.evaluate(n => getComputedStyle(document.documentElement).getPropertyValue(n).trim(), name);
    await expect(root).toHaveAttribute("data-skin", "plain");
    expect(await css("--tiny")).toBe("deck");
    expect(await css("--mono")).toBe('"Tiny Mono", monospace');
    await expect(page.locator("#cracktro-type")).toContainText('@font-face { font-family: "Tiny Mono"; src: url("fonts/tiny-mono.woff2"); font-display: swap; }');
    expect(await page.evaluate(() => getComputedStyle(document.body).fontWeight)).toBe("450");
    expect(await page.evaluate(() => (window as unknown as { CracktroDeck: { font(role?: string): string } }).CracktroDeck.font("display"))).toContain("Mona Sans");

    await page.keyboard.press("t");
    await expect(root).toHaveAttribute("data-skin", "ink");
    await expect(page.locator(".cr-skt")).toContainText("Ink");
    expect(await css("--ui-accent")).toBe("#4493f8");
    expect(await css("--tiny")).toBe("ink");
    expect(await page.evaluate(() => (window as unknown as { CracktroDeck: { font(role?: string): string } }).CracktroDeck.font("display"))).toBe('"Tiny Mono", monospace');
    expect(await page.evaluate(() => getComputedStyle(document.querySelector(".slide.active h2")!).fontFamily)).toContain("Tiny Mono");
    expect(await page.evaluate(() => localStorage.getItem("aw-skin"))).toBe("ink");
    expect(await page.evaluate(() => (window as unknown as { themes: object[] }).themes)).toEqual([{}, { music: false, echo: 0.5 }]);

    await page.keyboard.press("Shift+T");
    await expect(root).toHaveAttribute("data-skin", "plain");
    expect(await css("--ui-accent")).toBe("#3fb950");
    expect(await css("--tiny")).toBe("deck");

    // the controller reads and sets skins and rejects unknown names; the choice survives a reload
    type Deck = { deck: { skin(name?: string): string; skins(): string[] } };
    expect(await page.evaluate(() => (window as unknown as Deck).deck.skins())).toEqual(["plain", "ink"]);
    expect(await page.evaluate(() => (window as unknown as Deck).deck.skin("ink"))).toBe("ink");
    expect(
      await page.evaluate(() => {
        try {
          (window as unknown as Deck).deck.skin("nope");
          return "no error";
        } catch (e) {
          return (e as Error).message;
        }
      })
    ).toContain('unknown skin "nope"');
    await page.reload();
    await expect(root).toHaveAttribute("data-skin", "ink");

    // a link overrides the remembered skin, and the share dialog carries a non-default skin
    await page.goto("/gh-aw/cracktro/tiny.html?skins#hello&skin=plain");
    await expect(root).toHaveAttribute("data-skin", "plain");
    await page.keyboard.press("t");
    await page.keyboard.press("s");
    await expect(page.getByRole("textbox", { name: "Link to share" })).toHaveValue(/[?&]skin=ink(?:&|$)/);
    expect(errors).toEqual([]);
  });

  test("embeds always name their skin and keep it across a reload without saving it", async ({ page }) => {
    const { errors } = await open(page, "/gh-aw/cracktro/tiny.html?skins#hello");
    await page.keyboard.press("s");
    const dialog = page.locator("dialog.cr-shr");
    await dialog.getByRole("radio", { name: "Embed" }).check();
    // the default skin is named too, so a reader's own saved pick cannot restyle the frame
    await expect(dialog.locator("textarea[readonly]")).toHaveValue(/\?slide=hello&amp;skin=plain&amp;embed=1"/);

    await page.goto("about:blank");
    await page.goto("/gh-aw/cracktro/tiny.html?skins&slide=alpha&skin=ink&embed=1");
    const root = page.locator("html");
    await expect(root).toHaveAttribute("data-skin", "ink");
    await expect(page).toHaveURL(/\?skins=?#alpha&skin=ink&embed=1$/);
    await page.reload();
    await expect(root).toHaveAttribute("data-skin", "ink");
    expect(await page.evaluate(() => localStorage.getItem("aw-skin"))).toBeNull();
    expect(errors).toEqual([]);
  });

  test("hides the theme key and toast without skins", async ({ page }) => {
    const { errors } = await open(page, "/gh-aw/cracktro/tiny.html#hello");
    await page.keyboard.press("t");
    await expect(page.locator("html")).not.toHaveAttribute("data-skin");
    await page.keyboard.press("g");
    await expect(page.getByRole("region", { name: "Keyboard" })).not.toContainText("Theme:");
    expect(errors).toEqual([]);
  });

  test("renders labelled notes as cue blocks and other notes as plain text", async ({ page }) => {
    const { errors } = await open(page, "/gh-aw/cracktro/tiny.html#alpha");
    const notes = page.getByRole("complementary", { name: "Speaker notes" });
    await page.keyboard.press("n");
    await expect(notes.locator(".cue")).toHaveText(["What: <b>bold</b> stays text", "Why: Labels split cues."]);
    await expect(notes.locator(".cue-k")).toHaveText(["What:", "Why:"]);
    await expect(notes.locator("b")).toHaveCount(0);
    await page.keyboard.press("Home");
    await expect(notes).toHaveText("Hello notes");
    await expect(notes.locator(".cue")).toHaveCount(0);
    expect(errors).toEqual([]);
  });

  test("keeps rows in first-appearance order when the last group is absent", async ({ page }) => {
    for (const last of ["none", "finale"]) {
      const { errors } = await open(page, `/gh-aw/cracktro/tiny.html?last=${last}#2`);
      await expect(heading(page)).toHaveText("Goodbye");
      await page.keyboard.press("End");
      await expect(heading(page)).toHaveText("Beta");
      expect(errors).toEqual([]);
    }
  });

  test("walks a tour from the hash and leaves it on a jump outside", async ({ page }) => {
    const { errors } = await open(page, "/gh-aw/cracktro/tiny.html#goodbye&tour=ends");
    await expect(heading(page)).toHaveText("Goodbye");
    await expect(page.locator(".cr-tourp")).toBeVisible();
    await expect(page.locator(".cr-tourp")).toContainText("Both ends");
    await expect(page.locator(".cr-tourp")).toContainText("2/2");
    await expect(page.locator(".cr-dots button:visible")).toHaveCount(2);
    await page.keyboard.press("Alt+ArrowLeft");
    await expect(heading(page)).toHaveText("Hello");
    await expect(page).toHaveURL(/#hello&tour=ends$/);
    await page.keyboard.press("Alt+ArrowRight");
    await page.keyboard.press("Alt+ArrowRight");
    await expect(heading(page)).toHaveText("Goodbye");
    await page.keyboard.press("Home");
    await expect(heading(page)).toHaveText("Hello");
    await page.keyboard.press("PageDown");
    await expect(heading(page)).toHaveText("Goodbye");

    // a hash slide outside the tour opens the tour's first slide; an unknown or empty tour shows every slide
    await page.evaluate(() => (location.hash = "#alpha&tour=part"));
    await expect(heading(page)).toHaveText("Alpha");
    await expect(page.locator(".cr-tourp")).toContainText("Just the part");
    await page.evaluate(() => (location.hash = "#hello&tour=part"));
    await expect(heading(page)).toHaveText("Part one");
    await expect(page).toHaveURL(/#part-one&tour=part$/);
    await page.evaluate(() => (location.hash = "#alpha&tour=ghost"));
    await expect(page).toHaveURL(/#alpha$/);
    await expect(page.locator(".cr-tourp")).toBeHidden();

    // jumping to a slide outside the tour (map, search, header tile) leaves it; the pill stays as the way back
    await page.evaluate(() => (location.hash = "#alpha&tour=ends"));
    await expect(heading(page)).toHaveText("Hello");
    await page.getByRole("button", { name: "Slide 3", exact: true }).evaluate(b => (b as HTMLElement).click());
    await expect(heading(page)).toHaveText("Alpha");
    await expect(page).toHaveURL(/#alpha$/);
    await expect(page.locator("body")).not.toHaveClass(/\btouring\b/);
    await expect(page.locator(".cr-tourp")).toContainText("Back to");
    expect(errors).toEqual([]);
  });

  test("resume keeps a step reached on its own, its clock stopped while away", async ({ page }) => {
    await page.clock.install();
    const { errors } = await open(page, "/gh-aw/cracktro/tiny.html?reveal&auto#goodbye&tour=ends");
    const shown = () => page.evaluate(() => (window as unknown as { shown: number }).shown);
    const seen = () => page.evaluate(() => (window as unknown as { seen: number[] }).seen.slice());
    await expect(heading(page)).toHaveText("Goodbye");
    await expect.poll(shown).toBe(1);
    await page.keyboard.press("3");
    await page.keyboard.press("Enter");
    await expect(heading(page)).toHaveText("Alpha");
    const left = await shown(),
      before = (await seen()).length;
    expect(left).toBeGreaterThan(0);
    expect(left).toBeLessThan(3);

    // away longer than the remaining steps take: the parked slide neither ticks nor re-enters
    await page.clock.runFor(2500);
    expect(await shown()).toBe(left);
    await page.locator(".cr-tourp-b").click();
    await expect(heading(page)).toHaveText("Goodbye");
    await expect(page).toHaveURL(/#goodbye&tour=ends$/);

    // the clock goes on from the jump: the next step follows the one left, with no restart (0) and no skip
    await expect.poll(shown).toBe(left + 1);
    expect((await seen()).slice(before)).toEqual([left + 1]);
    expect(errors).toEqual([]);
  });

  test("resumes a tour where a number, search or map jump left it, reveal step included", async ({ page }) => {
    const { errors } = await open(page, "/gh-aw/cracktro/tiny.html?reveal#goodbye&tour=ends");
    const shown = () => page.evaluate(() => (window as unknown as { shown: number }).shown);
    const back = page.getByRole("button", { name: /^Back to the tour “Both ends” at 2\/2/ });
    await expect(heading(page)).toHaveText("Goodbye");
    await page.keyboard.press("ArrowRight");
    await page.keyboard.press("ArrowRight");
    expect(await shown()).toBe(2);

    // a slide number outside the tour leaves it; the pill turns into the way back (B)
    await page.keyboard.press("3");
    await page.keyboard.press("Enter");
    await expect(heading(page)).toHaveText("Alpha");
    await expect(page).toHaveURL(/#alpha$/);
    await expect(back).toHaveAttribute("aria-keyshortcuts", "B");
    await expect(page.locator(".cr-tourp-n")).toHaveText("2/2");

    // more jumps (search, then a map tile) keep the first return point
    await page.keyboard.press("/");
    await page.getByRole("combobox", { name: "Search slides" }).fill("beta");
    await page.keyboard.press("Enter");
    await expect(heading(page)).toHaveText("Beta");
    await page.keyboard.press("g");
    await page.getByRole("button", { name: /^Go to slide 1:/ }).click();
    await expect(heading(page)).toHaveText("Hello");
    await expect(back).toBeVisible();

    // B returns to the tour slide as it was left, and the return point is used up
    await page.keyboard.press("b");
    await expect(heading(page)).toHaveText("Goodbye");
    await expect(page).toHaveURL(/#goodbye&tour=ends$/);
    await expect(page.locator(".cr-tourp-b")).toHaveAttribute("aria-keyshortcuts", "G");
    await expect(page.locator(".cr-tourp-n")).toHaveText("2/2");
    await expect.poll(shown).toBe(2);
    await page.keyboard.press("ArrowRight");
    await expect.poll(shown).toBe(3);

    // coming back to the left slide by any route resumes the tour there, its step untouched
    await page.keyboard.press("ArrowLeft");
    await page.getByRole("button", { name: "Slide 4", exact: true }).evaluate(b => (b as HTMLElement).click());
    await expect(heading(page)).toHaveText("Beta");
    await expect(back).toBeVisible();
    await page.keyboard.press("End");
    await expect(heading(page)).toHaveText("Goodbye");
    await expect(page).toHaveURL(/#goodbye&tour=ends$/);
    await expect(page.locator(".cr-tourp-b")).toHaveAttribute("aria-keyshortcuts", "G");
    expect(await shown()).toBe(2);

    // X forgets the way back
    await page.keyboard.press("3");
    await page.keyboard.press("Enter");
    await expect(back).toBeVisible();
    await page.keyboard.press("x");
    await expect(page.locator(".cr-tourp")).toBeHidden();
    await page.keyboard.press("b");
    await expect(heading(page)).toHaveText("Alpha");
    await expect(page).toHaveURL(/#alpha$/);
    expect(errors).toEqual([]);
  });

  test("picks tours from the bottom of the slide map", async ({ page }) => {
    const { errors } = await open(page, "/gh-aw/cracktro/tiny.html#beta");
    await page.keyboard.press("g");
    const tours = page.getByRole("group", { name: "Tours" });
    await expect(tours.getByRole("button")).toHaveText([/^All slides\s*5 slides$/, /^Both ends\s*2 slides · first and last$/, /^Just the part\s*3 slides$/, /^Design a view/]);
    await expect(tours.getByRole("button", { name: /^All slides/ })).toHaveAttribute("aria-pressed", "true");
    await tours.getByRole("button", { name: /^Both ends/ }).click();
    await expect(page.locator(".cr-smp")).toBeHidden();
    await expect(heading(page)).toHaveText("Hello");
    await expect(page).toHaveURL(/#hello&tour=ends$/);
    await page.keyboard.press("g");
    await expect(page.locator(".cr-smp-t.out")).toHaveCount(3);
    await tours.getByRole("button", { name: /^All slides/ }).click();
    await expect(page).toHaveURL(/#hello$/);
    await expect(page.locator(".cr-tourp")).toBeHidden();
    // X leaves a tour from the keyboard
    await page.evaluate(() => (location.hash = "#goodbye&tour=ends"));
    await expect(page.locator(".cr-tourp")).toBeVisible();
    await page.keyboard.press("x");
    await expect(page).toHaveURL(/#goodbye$/);
    await expect(page.locator(".cr-tourp")).toBeHidden();
    expect(errors).toEqual([]);
  });

  test("designs a custom view from slides and whole bands and shares it as a link", async ({ page }) => {
    const { errors } = await open(page, "/gh-aw/cracktro/tiny.html#hello");
    await page.keyboard.press("g");
    await page.getByRole("button", { name: /^Design a view/ }).click();
    const bar = page.getByRole("group", { name: "Design a view" });
    await expect(bar).toBeVisible();
    await expect(bar).toContainText("0 of 5 slides");
    await expect(bar.getByRole("button", { name: "Apply view" })).toBeDisabled();
    await page.keyboard.press("a");
    await expect(bar).toContainText("5 of 5 slides");
    await page.keyboard.press("c");
    await expect(bar).toContainText("0 of 5 slides");
    // a tile toggles instead of navigating; a band checkbox takes the whole band
    await page.getByRole("button", { name: /^Go to slide 5:/ }).click();
    await expect(page.getByRole("button", { name: /^Go to slide 5:/ })).toHaveAttribute("aria-pressed", "true");
    await page.getByRole("checkbox", { name: "Include the whole Part one band" }).check();
    await expect(bar).toContainText("4 of 5 slides");
    await page.getByRole("button", { name: /^Go to slide 4:/ }).click();
    await expect(page.getByRole("checkbox", { name: "Include the whole Part one band" })).toHaveJSProperty("indeterminate", true);
    await expect(bar).toContainText("3 of 5 slides");
    await bar.getByRole("textbox", { name: "View title" }).fill("Part and outro");
    const link = await bar.getByRole("textbox", { name: "Link to this view" }).inputValue();
    const payload = link.match(/[?&]slide=part-one&view=([\w-]+)$/)![1];
    // whole bands travel by group (slides added to them later join the view), the rest by slide id
    expect(JSON.parse(Buffer.from(payload, "base64url").toString())).toEqual({ t: "Part and outro", b: ["outro"], s: ["part-one", "alpha"] });

    await bar.getByRole("button", { name: "Apply view" }).click();
    await expect(page.locator(".cr-smp")).toBeHidden();
    await expect(heading(page)).toHaveText("Part one");
    await expect(page.locator(".cr-tourp")).toContainText("Part and outro");
    await page.keyboard.press("End");
    await expect(heading(page)).toHaveText("Goodbye");
    await expect(page).toHaveURL(new RegExp(`#goodbye&view=${payload}$`));

    // the shared link reopens the same view in a fresh page
    await page.goto(link);
    await expect(heading(page)).toHaveText("Part one");
    await expect(page.locator(".cr-tourp")).toContainText("Part and outro");
    await page.keyboard.press("Alt+ArrowLeft");
    await expect(heading(page)).toHaveText("Part one");
    await page.getByRole("button", { name: "Leave the tour and show all slides" }).click();
    await expect(page).toHaveURL(/#part-one$/);
    await page.keyboard.press("Alt+ArrowLeft");
    await expect(heading(page)).toHaveText("Hello");
    expect(errors).toEqual([]);
  });

  // A fake Fullscreen API (real fullscreen is unreliable headless): ?fs=grant enters, ?fs=deny rejects, ?fs=none
  // has no API (iPhone Safari); window.fsCalls records requests and exits. Run before goto, like page.clock.install.
  const fakeFullscreen = (page: Page) =>
    page.addInitScript(() => {
      const mode = new URLSearchParams(location.search).get("fs");
      if (!mode) return;
      const w = window as unknown as { fsCalls: string[] };
      w.fsCalls = [];
      let full: Element | null = null;
      const change = () => document.dispatchEvent(new Event("fullscreenchange"));
      for (const k of ["fullscreenElement", "webkitFullscreenElement"]) Object.defineProperty(Document.prototype, k, { configurable: true, get: () => full });
      const request =
        mode === "none"
          ? undefined
          : function (this: Element) {
              w.fsCalls.push("request");
              if (mode === "deny") return Promise.reject(new TypeError("Permissions check failed"));
              full = this;
              change();
              return Promise.resolve();
            };
      for (const k of ["requestFullscreen", "webkitRequestFullscreen"]) Object.defineProperty(Element.prototype, k, { configurable: true, writable: true, value: request });
      Document.prototype.exitFullscreen = function () {
        w.fsCalls.push("exit");
        full = null;
        change();
        return Promise.resolve();
      };
    });
  const fsCalls = (page: Page) => page.evaluate(() => (window as unknown as { fsCalls: string[] }).fsCalls);
  const KIOSK_MS = 15_000;

  test("leaves the deck on manual navigation unless kiosk mode is started", async ({ page }) => {
    await page.clock.install();
    const { errors } = await open(page, "/gh-aw/cracktro/tiny.html#hello");
    await expect(heading(page)).toHaveText("Hello");
    await page.clock.runFor(4 * KIOSK_MS);
    await expect(heading(page)).toHaveText("Hello");
    await expect(page.locator("body")).not.toHaveClass(/\bkiosk\b/);
    const kiosk = page.locator(".cr-ksb");
    await expect(kiosk).toHaveAttribute("aria-pressed", "false");
    await expect(kiosk).toHaveAttribute("title", "Start kiosk mode: rotate slides in fullscreen (K)");
    await expect(kiosk).toHaveAttribute("aria-keyshortcuts", "K");
    expect(errors).toEqual([]);
  });

  test("rotates the main line in fullscreen kiosk mode, skipping examples, wrapping to the first", async ({ page }) => {
    await page.clock.install();
    await fakeFullscreen(page);
    const { errors } = await open(page, "/gh-aw/cracktro/tiny.html?examples&fs=grant#hello");
    await expect(heading(page)).toHaveText("Hello");
    // a held K (auto-repeat) starts kiosk mode once instead of toggling it on and off
    await page.keyboard.down("k");
    await page.keyboard.down("k");
    await page.keyboard.up("k");
    const kiosk = page.getByRole("button", { name: "Stop kiosk mode (K or Esc)" });
    await expect(kiosk).toHaveAttribute("aria-pressed", "true");
    await expect(page.locator("body")).toHaveClass(/\bkiosk\b/);
    expect(await fsCalls(page)).toEqual(["request"]);
    // the presentation chrome hides; only the stop button stays
    for (const chrome of [".cr-dots", ".cr-progress", ".cr-fzb", ".cr-smb", ".cr-ntb"]) await expect(page.locator(chrome)).toBeHidden();
    await expect(kiosk).toBeVisible();

    await page.clock.runFor(KIOSK_MS - 1000);
    await expect(heading(page)).toHaveText("Hello");
    // Hello's onNext step does not hold the rotation; the column's example is skipped
    for (const title of ["Part one", "Alpha", "Beta", "Goodbye", "Hello"]) {
      await page.clock.runFor(title === "Part one" ? 1000 : KIOSK_MS);
      await expect(heading(page)).toHaveText(title);
    }

    // a manual move restarts the countdown
    await page.keyboard.press("PageDown");
    await expect(heading(page)).toHaveText("Part one");
    await page.clock.runFor(KIOSK_MS - 1000);
    await expect(heading(page)).toHaveText("Part one");
    await page.clock.runFor(1000);
    await expect(heading(page)).toHaveText("Alpha");

    // the rotation holds while a dialog is open; Escape closes the dialog without stopping kiosk mode
    await page.keyboard.press("g");
    await expect(page.locator(".cr-smp")).toBeVisible();
    await page.clock.runFor(2 * KIOSK_MS);
    await page.keyboard.press("Escape");
    await expect(page.locator(".cr-smp")).toBeHidden();
    await expect(heading(page)).toHaveText("Alpha");
    await expect(page.locator("body")).toHaveClass(/\bkiosk\b/);

    // the kiosk dock's break timer opens over kiosk mode without stopping it; the slide holds, then gets a full dwell
    const timer = page.getByRole("dialog", { name: "Break timer" });
    await page.getByRole("button", { name: "Break timer (Ctrl+3)" }).click();
    await expect(timer).toBeVisible();
    await page.clock.runFor(2 * KIOSK_MS);
    await expect(heading(page)).toHaveText("Alpha");
    await page.keyboard.press("Escape");
    await expect(timer).toBeHidden();
    await expect(page.locator("body")).toHaveClass(/\bkiosk\b/);
    await page.keyboard.press("Control+3");
    await expect(timer).toBeVisible();
    await page.keyboard.press("Control+3");
    await expect(timer).toBeHidden();
    await expect(kiosk).toHaveAttribute("aria-pressed", "true");
    await page.clock.runFor(KIOSK_MS - 1000);
    await expect(heading(page)).toHaveText("Alpha");
    await page.clock.runFor(1000);
    await expect(heading(page)).toHaveText("Beta");

    // the button stops it, leaves the fullscreen it entered, restores the chrome and leaves no timer behind
    await kiosk.click();
    await expect(page.getByRole("button", { name: "Start kiosk mode: rotate slides in fullscreen (K)" })).toHaveAttribute("aria-pressed", "false");
    await expect(page.locator("body")).not.toHaveClass(/\bkiosk\b/);
    expect(await fsCalls(page)).toEqual(["request", "exit"]);
    await expect(page.locator(".cr-dots")).toBeVisible();
    await page.clock.runFor(4 * KIOSK_MS);
    await expect(heading(page)).toHaveText("Alpha");
    expect(errors).toEqual([]);
  });

  test("rotates only a tour's slides and stops when fullscreen ends", async ({ page }) => {
    await page.clock.install();
    await fakeFullscreen(page);
    const { errors } = await open(page, "/gh-aw/cracktro/tiny.html?examples&fs=grant#alpha-example&tour=part");
    await expect(heading(page)).toHaveText("Alpha example");
    await page.keyboard.press("k");
    await expect(page.locator("body")).toHaveClass(/\bkiosk\b/);
    await expect(page.locator(".cr-tourp")).toBeHidden();
    // starting on an example continues along the main line after it
    for (const title of ["Beta", "Part one", "Alpha", "Beta", "Part one"]) {
      await page.clock.runFor(KIOSK_MS);
      await expect(heading(page)).toHaveText(title);
    }
    await expect(page).toHaveURL(/#part-one&tour=part$/);

    // Escape in real fullscreen never reaches the page: the browser leaves fullscreen, which ends kiosk mode
    await page.evaluate(() => document.exitFullscreen());
    await expect(page.locator("body")).not.toHaveClass(/\bkiosk\b/);
    await expect(page.locator(".cr-tourp")).toBeVisible();
    await page.clock.runFor(4 * KIOSK_MS);
    await expect(heading(page)).toHaveText("Part one");
    expect(await fsCalls(page)).toEqual(["request", "exit"]);
    expect(errors).toEqual([]);
  });

  test("rotates in the window when fullscreen is refused or missing and stops on Escape", async ({ page }) => {
    await page.clock.install();
    await fakeFullscreen(page);
    for (const fs of ["deny", "none"]) {
      const { errors } = await open(page, `/gh-aw/cracktro/tiny.html?fs=${fs}#hello`);
      await expect(heading(page)).toHaveText("Hello");
      await page.getByRole("button", { name: "Start kiosk mode: rotate slides in fullscreen (K)" }).click();
      await expect(page.locator("body")).toHaveClass(/\bkiosk\b/);
      expect(await fsCalls(page)).toEqual(fs === "deny" ? ["request"] : []);
      await page.clock.runFor(KIOSK_MS);
      await expect(heading(page)).toHaveText("Part one");
      await expect(page.locator("body")).toHaveClass(/\bkiosk\b/);
      await page.keyboard.press("Escape");
      await expect(page.locator("body")).not.toHaveClass(/\bkiosk\b/);
      await expect(page.locator(".cr-ksb")).toHaveAttribute("aria-pressed", "false");
      await page.clock.runFor(4 * KIOSK_MS);
      await expect(heading(page)).toHaveText("Part one");
      expect(await fsCalls(page)).toEqual(fs === "deny" ? ["request"] : []);
      expect(errors).toEqual([]);
    }
  });

  test("keeps a labelled sound toggle beside the kiosk stop button and unlocks audio from the starting gesture", async ({ page }) => {
    await page.clock.install();
    await fakeFullscreen(page);
    const { errors } = await open(page, "/gh-aw/cracktro/tiny.html?sound&fs=none#hello");
    const sound = page.getByRole("button", { name: "Toggle sound (M)", exact: true });
    await expect(sound).toHaveAttribute("aria-pressed", "true");
    await page.getByRole("button", { name: "Start kiosk mode: rotate slides in fullscreen (K)" }).click();
    await expect(page.locator("body")).toHaveClass(/\bkiosk\b/);
    expect(await page.evaluate(() => (window as unknown as { hooks: string[] }).hooks)).toContain("unlock");
    await expect(sound).toBeVisible();
    const [stop, toggle] = await Promise.all([page.locator(".cr-ksb").boundingBox(), sound.boundingBox()]);
    expect(stop && toggle).toBeTruthy();
    expect(toggle!.left).toBeGreaterThan(stop!.right);
    expect(toggle!.left - stop!.right).toBeLessThanOrEqual(8);
    expect(Math.abs(toggle!.top - stop!.top)).toBeLessThanOrEqual(1);
    // the toggle and M flip the pressed state and the struck-out icon without leaving kiosk mode
    await sound.click();
    await expect(sound).toHaveAttribute("aria-pressed", "false");
    await expect(sound).toHaveClass(/\boff\b/);
    await page.keyboard.press("m");
    await expect(sound).toHaveAttribute("aria-pressed", "true");
    await expect(sound).not.toHaveClass(/\boff\b/);
    await expect(page.locator("body")).toHaveClass(/\bkiosk\b/);
    await page.clock.runFor(KIOSK_MS);
    await expect(heading(page)).toHaveText("Part one");
    expect(errors).toEqual([]);
  });

  test("starts kiosk mode without unlocking audio while sound is off", async ({ page }) => {
    await page.clock.install();
    await fakeFullscreen(page);
    const { errors } = await open(page, "/gh-aw/cracktro/tiny.html?sound=off&fs=none#hello");
    const sound = page.getByRole("button", { name: "Toggle sound (M)", exact: true });
    await expect(sound).toHaveAttribute("aria-pressed", "false");
    await page.keyboard.press("k");
    await expect(page.locator("body")).toHaveClass(/\bkiosk\b/);
    await expect(sound).toBeVisible();
    expect(await page.evaluate(() => (window as unknown as { hooks: string[] }).hooks)).not.toContain("unlock");
    await sound.click();
    await expect(sound).toHaveAttribute("aria-pressed", "true");
    expect(errors).toEqual([]);
  });

  test("opens a presenter window from kiosk mode that syncs slides and drawings with the clean audience window", async ({ page }) => {
    await fakeFullscreen(page);
    await page.context().route("**/gh-aw/cracktro/tiny.html*", route => route.fulfill({ contentType: "text/html", body: TINY_DECK }));
    const { errors } = await open(page, "/gh-aw/cracktro/tiny.html?fs=none#hello");
    const button = page.getByRole("button", { name: "Presenter view: notes, next slide and timer in a second window (P)" });
    await expect(button).toBeHidden();
    await page.keyboard.press("k");
    await expect(page.locator("body")).toHaveClass(/\bkiosk\b/);
    await expect(button).toBeVisible();
    const [presenter] = await Promise.all([page.waitForEvent("popup"), button.click()]);
    const pErrors: string[] = [];
    presenter.on("pageerror", error => pErrors.push(error.message));
    await expect(presenter).toHaveURL(/tiny\.html\?fs=none#hello&presenter=[0-9a-f]{16}$/);
    // another tab of the same deck has no pairing id: it neither links nor follows
    const other = await page.context().newPage();
    await other.goto("/gh-aw/cracktro/tiny.html?fs=none#hello");
    const panel = presenter.getByRole("complementary", { name: "Presenter view" });
    await expect(panel).toBeVisible();
    await expect(presenter.locator(".cr-prv-st")).toHaveText("Audience connected");
    await expect(button).toHaveAttribute("aria-pressed", "true");
    await expect(presenter.locator(".cr-prv-notes")).toContainText("Hello notes");
    await expect(presenter.locator(".cr-prv-nt")).toHaveText("Part one");
    // the audience stays clean: no notes, no presenter panel
    await expect(page.locator(".cr-prv")).toHaveCount(0);
    await expect(page.locator(".cr-notes")).toBeHidden();

    // either window moves both, and kiosk rotation holds while linked
    await presenter.keyboard.press("Alt+ArrowRight");
    await expect(heading(page)).toHaveText("Part one");
    await expect(heading(presenter)).toHaveText("Part one");
    await expect(heading(other)).toHaveText("Hello");
    await other.close();
    await page.keyboard.press("Alt+ArrowLeft");
    await expect(heading(presenter)).toHaveText("Hello");
    await expect(presenter.locator(".cr-prv-notes")).toContainText("Hello notes");
    await expect(page.locator("body")).toHaveClass(/\bkiosk\b/);

    // a tour started or left in the audience window is the presenter's too: its next-slide still follows
    await page.evaluate(() => (window as any).deck.tour("ends"));
    await expect(presenter.locator(".cr-prv-nt")).toHaveText("Goodbye");
    await page.keyboard.press("Shift+X");
    await expect(presenter.locator(".cr-prv-nt")).toHaveText("Part one");

    // an arrow drawn in the presenter shows on the audience slide; Clear empties both
    await panel.getByRole("button", { name: "Draw arrows (Ctrl+2)" }).click();
    const box = (await presenter.locator(".stage").boundingBox())!;
    await presenter.mouse.move(box.x + box.width * 0.3, box.y + box.height * 0.3);
    await presenter.mouse.down();
    await presenter.mouse.move(box.x + box.width * 0.6, box.y + box.height * 0.6, { steps: 4 });
    await presenter.mouse.up();
    await expect(presenter.locator(".slide.active svg.cr-ink g")).toHaveCount(1);
    await expect(page.locator(".slide.active svg.cr-ink g")).toHaveCount(1);
    await panel.getByRole("button", { name: "Clear drawings (Esc)" }).click();
    await expect(page.locator(".slide.active svg.cr-ink g")).toHaveCount(0);

    await presenter.close({ runBeforeUnload: true });
    await expect(button).toHaveAttribute("aria-pressed", "false");
    expect(errors).toEqual([]);
    expect(pErrors).toEqual([]);
  });

  test("opens and closes a Show evidence panel in both linked presenter and audience windows", async ({ page }) => {
    await fakeFullscreen(page);
    await page.context().route("**/gh-aw/cracktro/tiny.html*", route => route.fulfill({ contentType: "text/html", body: TINY_DECK }));
    const { errors } = await open(page, "/gh-aw/cracktro/tiny.html?fs=none&evidence#beta");
    await page.keyboard.press("k");
    const [presenter] = await Promise.all([page.waitForEvent("popup"), page.keyboard.press("p")]);
    const pErrors: string[] = [];
    presenter.on("pageerror", error => pErrors.push(error.message));
    await expect(presenter.locator(".cr-prv-st")).toHaveText("Audience connected");
    await expect(heading(presenter)).toHaveText("Beta");
    // opened in the presenter window: the audience sees the same panel and stays in kiosk mode
    await presenter.locator(".slide.active").getByRole("button", { name: "Show evidence" }).click();
    const panel = (p: typeof page) => p.getByRole("dialog", { name: "Tiny run" });
    await expect(panel(presenter)).toBeVisible();
    await expect(panel(page)).toBeVisible();
    await expect(page.locator("body")).toHaveClass(/\bkiosk\b/);
    await expect(page.locator("body")).toHaveClass(/\bevd-hold\b/);
    // closed in either window: both resume
    await page.keyboard.press("Escape");
    await expect(panel(page)).toBeHidden();
    await expect(panel(presenter)).toBeHidden();
    await expect(presenter.locator("body")).not.toHaveClass(/\bevd-hold\b/);
    await presenter.locator(".slide.active").getByRole("button", { name: "Show evidence" }).click();
    await expect(panel(page)).toBeVisible();
    await presenter.keyboard.press("Escape");
    await expect(panel(page)).toBeHidden();
    await expect(page.locator("body")).not.toHaveClass(/\bevd-hold\b/);
    await presenter.close({ runBeforeUnload: true });
    expect(errors).toEqual([]);
    expect(pErrors).toEqual([]);
  });

  test("shares a deep link whose kiosk lobby starts sound, captions and fullscreen kiosk from one click", async ({ page }) => {
    await page.clock.install();
    await fakeFullscreen(page);
    const { errors } = await open(page, "/gh-aw/cracktro/tiny.html?sound=off&cc&fs=grant#alpha");
    await page.keyboard.press("s");
    const dialog = page.locator("dialog.cr-shr");
    await expect(dialog).toBeVisible();
    const link = dialog.locator("input[readonly]");
    const cc = dialog.getByRole("checkbox", { name: /Captions/ });
    await expect(link).toHaveValue(/[?&]slide=alpha&sound=0$/);
    // captions and voice only apply to kiosk links
    await expect(cc).toBeDisabled();
    await dialog.getByRole("checkbox", { name: /Kiosk/ }).check();
    await dialog.getByRole("checkbox", { name: /Sound/ }).check();
    await expect(cc).toBeEnabled();
    await cc.check();
    // voice is offered only where the browser can speak; keep it off so the rotation is not held
    const voice = dialog.getByRole("checkbox", { name: /Voice/ });
    if (await voice.isEnabled()) await voice.uncheck();
    await expect(link).toHaveValue(/[?&]slide=alpha&kiosk=1&sound=1&cc=1(&voice=0)?$/);
    await dialog.getByRole("checkbox", { name: /Start at this slide/ }).uncheck();
    await expect(link).toHaveValue(/&kiosk=1&sound=1&cc=1(&voice=0)?$/);
    await dialog.getByRole("checkbox", { name: /Start at this slide/ }).check();
    const url = await link.inputValue();
    // query parameters, not a #fragment: social sites such as LinkedIn drop fragments from posted links
    expect(url).not.toContain("#");

    // a fresh page waits in the lobby, paused and chrome-free, until the Start gesture
    await page.goto("about:blank");
    await page.goto(url);
    const lobby = page.locator(".cr-lby");
    await expect(lobby).toBeVisible();
    await expect(lobby).toContainText("sound on");
    await expect(heading(page)).toHaveText("Alpha");
    await expect(page).toHaveURL(/#alpha$/);
    await expect(page.locator("body")).toHaveClass(/\blobby\b/);
    await expect(page.locator(".cr-dots")).toBeHidden();
    await page.clock.runFor(2 * KIOSK_MS);
    await expect(heading(page)).toHaveText("Alpha");
    expect(await fsCalls(page)).toEqual([]);
    await lobby.getByRole("button", { name: "Start" }).click();
    await expect(lobby).toBeHidden();
    await expect(page.locator("body")).toHaveClass(/\bkiosk\b/);
    await expect(page.locator("body")).toHaveClass(/\bcc-on\b/);
    await expect(page.getByRole("button", { name: "Toggle sound (M)", exact: true })).toHaveAttribute("aria-pressed", "true");
    expect(await fsCalls(page)).toEqual(["request"]);
    expect(await page.evaluate(() => (window as unknown as { hooks: string[] }).hooks)).toContain("unlock");
    await page.clock.runFor(KIOSK_MS);
    await expect(heading(page)).toHaveText("Beta");

    // Escape leaves the lobby for manual browsing
    await page.goto(url.replace("#alpha", "#hello"));
    await expect(lobby).toBeVisible();
    await page.keyboard.press("Escape");
    await expect(lobby).toBeHidden();
    await expect(page.locator("body")).not.toHaveClass(/\b(kiosk|lobby)\b/);
    await expect(page.locator(".cr-dots")).toBeVisible();
    expect(errors).toEqual([]);
  });

  test("shares iframe code for one embedded slide that plays its steps on its own and never navigates", async ({ page }) => {
    await page.clock.install();
    const { errors } = await open(page, "/gh-aw/cracktro/tiny.html?sound#hello");
    expect(await page.evaluate(() => (window as unknown as { CracktroDeck: { embed: boolean } }).CracktroDeck.embed)).toBe(false);
    await page.keyboard.press("s");
    const dialog = page.locator("dialog.cr-shr");
    await expect(dialog.locator("textarea[readonly]")).toBeHidden();
    await dialog.getByRole("radio", { name: "Embed" }).check();
    await expect(dialog.getByRole("heading", { name: "Embed a slide" })).toBeVisible();
    await expect(dialog.locator("input[readonly]")).toBeHidden();
    await expect(dialog.getByRole("button", { name: "Preview" })).toBeVisible();
    const code = await dialog.locator("textarea[readonly]").inputValue();
    expect(code).toMatch(/^<iframe src="[^"]+\/tiny\.html\?slide=hello&amp;embed=1" title="Hello · Tiny deck" [^>]*sandbox="allow-scripts allow-same-origin"><\/iframe>$/);
    const src = code.match(/src="([^"]+)"/)![1].replace(/&amp;/g, "&");

    await page.goto("about:blank");
    await page.goto(src);
    await expect(heading(page)).toHaveText("Hello");
    await expect(page).toHaveURL(/#hello&embed=1$/);
    await expect(page.locator("body")).toHaveClass(/\bembed\b/);
    expect(await page.evaluate(() => (window as unknown as { CracktroDeck: { embed: boolean } }).CracktroDeck.embed)).toBe(true);
    for (const chrome of [".cr-dots", ".cr-arrows", ".cr-shb", ".cr-ksb", ".cr-progress"]) await expect(page.locator(chrome)).toBeHidden();
    await expect(page.locator(".stage")).toHaveJSProperty("inert", true);
    // no key, hash change or dialog moves it: it is an illustration, not a deck
    for (const key of ["Meta+ArrowRight", "Alt+ArrowRight", "ArrowRight", "End", "g", "s", "k", "/"]) await page.keyboard.press(key);
    await page.evaluate(() => (location.hash = "#beta"));
    await expect(heading(page)).toHaveText("Hello");
    await expect(page.locator("dialog[open], .cr-lby")).toHaveCount(0);
    expect(await page.evaluate(() => (window as unknown as { hooks: string[] }).hooks)).toEqual(["enter:1"]);
    // it runs the slide's step, holds, then replays the slide from its entrance
    await page.clock.runFor(KIOSK_MS / 4);
    expect(await page.evaluate(() => (window as unknown as { hooks: string[] }).hooks)).toEqual(["enter:1", "step"]);
    await page.clock.runFor(KIOSK_MS + 100);
    expect(await page.evaluate(() => (window as unknown as { hooks: string[] }).hooks)).toEqual(["enter:1", "step", "enter:1"]);
    await expect(heading(page)).toHaveText("Hello");
    expect(errors).toEqual([]);
  });

  test("picks PDF slides by title with check boxes, a band box and a filter instead of page numbers", async ({ page }) => {
    const { errors } = await open(page, "/gh-aw/cracktro/tiny.html#beta");
    await page.keyboard.press("s");
    const dialog = page.locator("dialog.cr-shr");
    await dialog.getByRole("radio", { name: "PDF" }).check();
    const pick = dialog.locator("#shr-pick");
    const summary = pick.locator("summary");
    const download = dialog.getByRole("button", { name: "Download PDF" });
    // collapsed until asked, every slide of the choice ticked
    await expect(summary).toHaveText("SlidesAll 5");
    await expect(pick.getByRole("checkbox", { name: "Alpha", exact: true })).toBeHidden();
    await summary.click();
    const band = pick.getByRole("checkbox", { name: "Every slide in Part one" });
    const alpha = pick.getByRole("checkbox", { name: "Alpha", exact: true });
    await expect(alpha).toBeChecked();
    // a band box clears its slides; one slide back makes it mixed
    await band.uncheck();
    await expect(summary).toHaveText("Slides2 of 5");
    await alpha.check();
    await expect(band).toHaveJSProperty("indeterminate", true);
    await expect(dialog.locator(".cr-shr-note:visible")).toHaveText(/^3 of 5 slides/);
    // the filter narrows the list; None clears only what it shows
    await pick.getByRole("searchbox", { name: "Filter slides" }).fill("bye");
    await expect(alpha).toBeHidden();
    await pick.getByRole("button", { name: "None", exact: true }).click();
    await expect(summary).toHaveText("Slides2 of 5");
    await pick.getByRole("button", { name: "None", exact: true }).click();
    await pick.getByRole("searchbox", { name: "Filter slides" }).fill("");
    await pick.getByRole("button", { name: "None", exact: true }).click();
    await expect(summary).toHaveText("Slides0 of 5");
    await expect(pick).toHaveAttribute("aria-invalid", "true");
    await expect(download).toBeDisabled();
    await expect(dialog.locator(".cr-shr-pdf-s")).toHaveText("No slide is ticked: choose at least one slide.");
    await pick.getByRole("button", { name: "All", exact: true }).click();
    await expect(download).toBeEnabled();
    await expect(dialog.locator(".cr-shr-pdf-s")).toHaveText("");
    // Current ticks the slide the deck shows and nothing else
    await pick.getByRole("button", { name: "Current", exact: true }).click();
    await expect(summary).toHaveText("Slides1 of 5");
    await expect(pick.getByRole("checkbox", { name: "Beta", exact: true })).toBeChecked();
    await expect(alpha).not.toBeChecked();
    await pick.getByRole("button", { name: "All", exact: true }).click();
    // a new slide choice starts with all of its slides ticked
    await pick.getByRole("checkbox", { name: "Hello", exact: true }).uncheck();
    await dialog.locator("#shr-tour").selectOption("tour=part");
    await expect(summary).toHaveText(/^SlidesAll \d+$/);
    await expect(pick.getByRole("checkbox", { name: "Hello", exact: true })).toHaveCount(0);
    // reopening clears the filter and shows the slides it hid
    await dialog.locator("#shr-tour").selectOption({ label: "All slides" });
    await pick.getByRole("searchbox", { name: "Filter slides" }).fill("bye");
    await expect(alpha).toBeHidden();
    await dialog.getByRole("radio", { name: "PDF" }).focus();
    await page.keyboard.press("Escape");
    await expect(dialog).toBeHidden();
    await page.keyboard.press("s");
    await dialog.getByRole("radio", { name: "PDF" }).check();
    await summary.click();
    await expect(pick.getByRole("searchbox", { name: "Filter slides" })).toHaveValue("");
    await expect(alpha).toBeVisible();
    expect(errors).toEqual([]);
  });

  test("settles the current connector without rewinding a provider transition", async ({ page }) => {
    await page.goto("/gh-aw/cracktro/");
    const result = await page.evaluate(() => {
      const slide = CracktroDeck.deck()!.slides.find(s => s.key === "connectors")!;
      slide.enter!(1);
      for (let t = 1; t < 30000; t += 100) {
        slide.tick!(t);
        if (slide.el.querySelector(".cn-tab em")?.textContent === "jira") break;
      }
      const before = slide.el.querySelector(".cn-tab em")?.textContent;
      slide.still!();
      return { before, after: slide.el.querySelector(".cn-tab em")?.textContent, code: slide.el.querySelector(".cn-code")?.textContent };
    });
    expect(result.before).toBe("jira");
    expect(result.after).toBe("jira");
    expect(result.code).toContain("connectors/jira.md");
    expect(result.code).toContain("{personal: [getJiraIssue]}");
    expect(result.code).toContain("jira-add-comment");
  });

  test("shows register misreads only from the register beat", async ({ page }) => {
    await page.goto("/gh-aw/cracktro/#instrument-debug-repeat");
    const crosses = page.locator(".idr-over path");
    await expect(crosses).toHaveAttribute("d", "");
    await page.keyboard.press("ArrowRight");
    await expect(crosses).toHaveAttribute("d", "");
    await page.keyboard.press("ArrowRight");
    await expect(crosses).not.toHaveAttribute("d", "");
    await page.keyboard.press("ArrowLeft");
    await expect(crosses).toHaveAttribute("d", "");
    await page.evaluate(() => {
      const slide = CracktroDeck.deck()!.slides.find(slide => slide.id === "instrument-debug-repeat")!;
      slide.enter!(-1);
    });
    await expect(crosses).not.toHaveAttribute("d", "");
  });

  test("skips PDF settling and releases both canvases when a context is unavailable", async ({ page }) => {
    await page.goto("/gh-aw/cracktro/tiny.html");
    await page.addScriptTag({ url: "/gh-aw/cracktro/pdf.js" });
    const result = await page.evaluate(async () => {
      const source = document.createElement("canvas");
      document.body.append(source);
      const descriptor = Object.getOwnPropertyDescriptor(HTMLCanvasElement.prototype, "getContext")!;
      const canvases: HTMLCanvasElement[] = [];
      Object.defineProperty(HTMLCanvasElement.prototype, "getContext", {
        ...descriptor,
        value: function (this: HTMLCanvasElement) {
          canvases.push(this);
          return null;
        },
      });
      try {
        await window.CracktroPdf!.picture(source, { width: 64, height: 36 });
        return { error: "", sizes: canvases.map(c => [c.width, c.height]) };
      } catch (error) {
        return { error: (error as Error).message, sizes: canvases.map(c => [c.width, c.height]) };
      } finally {
        Object.defineProperty(HTMLCanvasElement.prototype, "getContext", descriptor);
        source.remove();
      }
    });
    expect(result.error).toBe("");
    expect(result.sizes).toEqual([
      [0, 0],
      [0, 0],
    ]);
  });

  test("downloads only the selected slides with their populated final frames", async ({ page }) => {
    await page.goto("/gh-aw/cracktro/");
    await page.addScriptTag({ url: "/gh-aw/cracktro/pdf.js" });
    type Frame = { title: string; content: string; hasMap: boolean };
    const frames: Frame[] = [];
    await page.exposeFunction("recordPdfFrame", (frame: Frame) => {
      frames.push(frame);
    });
    await page.evaluate(() => {
      const lib = window.CracktroPdf!;
      const picture = lib.picture;
      lib.picture = async (el, options) => {
        if (el.classList.contains("slide")) {
          const chart = el.querySelector(".idr-over path");
          const code = el.querySelector(".cn-code");
          await (window as Window & { recordPdfFrame(frame: Frame): Promise<void> }).recordPdfFrame({
            title: el.querySelector("h2")?.textContent ?? "",
            content: code?.textContent ?? [...el.querySelectorAll(".idr-card.on .idr-tag")].map(card => card.textContent).join(","),
            hasMap: Boolean(chart?.getAttribute("d") && el.querySelector(".idr-wrap.b2")),
          });
        }
        return picture(el, options);
      };
    });
    await page.keyboard.press("s");
    const dialog = page.locator("dialog.cr-shr");
    await dialog.getByRole("radio", { name: "PDF" }).check();
    const pick = dialog.locator("#shr-pick");
    await pick.locator("summary").click();
    await pick.getByRole("button", { name: "None", exact: true }).click();
    for (const title of ["Connectors", "Instrument · Debug · Repeat"]) {
      await pick.getByRole("checkbox", { name: title, exact: true }).check();
    }
    const [download] = await Promise.all([page.waitForEvent("download"), dialog.getByRole("button", { name: "Download PDF" }).click()]);
    const pdf = readFileSync(await download.path(), "latin1");
    expect(pdf).toMatch(/\/Type \/Pages \/Kids \[[^\]]+\] \/Count 2\b/);
    expect(pdf.match(/\/MediaBox \[0 0 960 540\]/g)).toHaveLength(2);
    expect(pdf.match(/\/FontFile2 \d+ 0 R/g)).toHaveLength(2);
    const titles = ["Instrument · Debug · Repeat", "Connectors"].sort((a, b) => slideNo(a) - slideNo(b));
    expect(frames.map(frame => frame.title)).toEqual(titles);
    expect(frames.find(frame => frame.title === "Instrument · Debug · Repeat")).toMatchObject({ hasMap: true, content: expect.stringContaining("RECOVERY") });
    const code = frames.find(frame => frame.title === "Connectors")?.content;
    expect(code).toContain("connectors/linear.md");
    expect(code).toContain("[get-issue, list-comments]");
    expect(code).toContain("add-comment");
    await expect(dialog.locator(".cr-shr-pdf-s")).toContainText("(2 pages,");
  });

  test("records the chosen slides into a video with burned-in captions, then restores the deck", async ({ page }) => {
    test.setTimeout(90_000);
    // the browser's share prompt and save picker can't be answered headless: a canvas stream stands in for the tab,
    // and the picker hands back a file whose writes are read back instead of saved
    await page.addInitScript(() => {
      const w = window as unknown as { saved: { name: string; size: number; type: string } | null; share: string; shared: unknown };
      w.saved = null;
      w.share = "ok";
      const c = document.createElement("canvas");
      c.width = 64;
      c.height = 36;
      navigator.mediaDevices.getDisplayMedia = async options => {
        w.shared = options;
        if (w.share !== "ok") throw new DOMException("denied", w.share);
        const g = c.getContext("2d")!;
        setInterval(() => g.fillRect(0, 0, 64, 36), 50);
        return c.captureStream(30);
      };
      (window as unknown as { showSaveFilePicker: unknown }).showSaveFilePicker = async ({ suggestedName }: { suggestedName: string }) => ({
        name: suggestedName,
        createWritable: async () => ({
          write: async (b: Blob) => (w.saved = { name: suggestedName, size: b.size, type: b.type }),
          close: async () => {},
        }),
      });
    });
    const { errors } = await open(page, "/gh-aw/cracktro/tiny.html?cc#beta");
    await page.keyboard.press("s");
    const dialog = page.locator("dialog.cr-shr");
    await dialog.getByRole("radio", { name: "Video" }).check();
    await expect(dialog.getByRole("heading", { name: "Record a video" })).toBeVisible();
    // no recorded voice track: the voice option stays off, since speech synthesis never reaches a tab capture
    await expect(dialog.getByRole("checkbox", { name: /^Voice/ })).toBeDisabled();
    const note = dialog.locator(".cr-shr-note:visible");
    await dialog.locator("#shr-pick summary").click();
    await dialog.getByRole("button", { name: "None", exact: true }).click();
    for (const name of ["Hello", "Goodbye"]) await dialog.getByRole("checkbox", { name, exact: true }).check();
    const paced = await note.textContent();
    await dialog.locator("#shr-step").selectOption("1.5");
    // the estimate follows the chosen pace before anything is recorded
    await expect(note).not.toHaveText(paced!);
    const plain = await note.textContent();
    await dialog.getByRole("checkbox", { name: /^Captions/ }).check();
    // captions hold each slide until they have aired, so the estimate grows
    await expect(note).not.toHaveText(plain!);

    await page.evaluate(() => ((window as unknown as { share: string }).share = "NotAllowedError"));
    await dialog.getByRole("button", { name: "Record video" }).click();
    await expect(dialog.locator(".cr-shr-pdf-s")).toHaveText(/^Recording cancelled/);
    await expect(page).toHaveURL(/#beta$/);

    await page.evaluate(() => ((window as unknown as { share: string }).share = "ok"));
    await dialog.getByRole("button", { name: "Record video" }).click();
    await expect(page.locator("body")).toHaveClass(/\brec\b/);
    await expect(page.locator("body")).toHaveClass(/\bcc-on\b/);
    await expect(heading(page)).toHaveText("Hello");
    await expect(page.locator(".cr-dots")).toBeHidden();
    // the captions air on the stage itself, inside the cropped picture
    await expect(page.locator(".cr-cc-box")).toContainText("GOOD EVENING", { timeout: 15_000 });
    // the chrome is off camera and keys can't move the recording
    await page.keyboard.press("Meta+ArrowRight");
    await expect(heading(page)).toHaveText("Hello");
    await expect(heading(page)).toHaveText("Goodbye", { timeout: 30_000 });
    await expect(page).toHaveTitle(/^● REC 2\/2 · Tiny deck$/);
    await expect(dialog).toBeVisible({ timeout: 30_000 });
    // the recording waits in the dialog, playable, until Save video… writes it where the reader chooses
    await expect(dialog.locator(".cr-shr-pdf-s")).toHaveText(/^Recorded Tiny deck - 2 of 5 slides\.webm \(2 slides, .*Save video… to choose where it goes/);
    await expect(dialog.locator("video.cr-shr-vid")).toHaveAttribute("src", /^blob:/);
    await expect(dialog.getByRole("button", { name: "Save video…" })).toBeFocused();
    expect(await page.evaluate(() => (window as unknown as { saved: unknown }).saved)).toBeNull();
    await dialog.getByRole("button", { name: "Save video…" }).click();
    await expect(dialog.locator(".cr-shr-pdf-s")).toHaveText("Saved Tiny deck - 2 of 5 slides.webm in the folder you chose.");
    const saved = await page.waitForFunction(() => (window as unknown as { saved: unknown }).saved).then(h => h.jsonValue() as Promise<{ name: string; size: number; type: string }>);
    expect(saved.name).toBe("Tiny deck - 2 of 5 slides.webm");
    expect(saved.type).toBe("video/webm");
    expect(saved.size).toBeGreaterThan(0);
    // captions requested no audio: neither sound nor voice was chosen
    expect(await page.evaluate(() => (window as unknown as { shared: { audio: unknown } }).shared.audio)).toBe(false);
    await expect(page).toHaveTitle("Tiny deck");
    await expect(page).toHaveURL(/#beta$/);
    await expect(heading(page)).toHaveText("Beta");
    await expect(page.locator("body")).not.toHaveClass(/\b(rec|cc-on|kiosk)\b/);
    await expect(dialog.getByRole("radio", { name: "Video" })).toBeChecked();
    await dialog.getByRole("button", { name: "Discard" }).click();
    await expect(dialog.locator(".cr-shr-vo")).toBeHidden();
    await expect(dialog.locator("video.cr-shr-vid")).not.toHaveAttribute("src");
    expect(errors).toEqual([]);
  });

  test("records live narration from the chosen microphone into the video", async ({ page }) => {
    test.setTimeout(60_000);
    // headless browsers have no microphones: two fake inputs, labelled once permission is granted, play a tone
    await page.addInitScript(() => {
      const w = window as unknown as { asked: unknown[]; mics: MediaStreamTrack[]; mic: string; recorded: number };
      w.asked = [];
      w.mics = [];
      w.mic = "ok";
      w.recorded = -1;
      let granted = false;
      const tone = () => {
        const ac = new AudioContext();
        const out = ac.createMediaStreamDestination();
        const o = ac.createOscillator();
        o.connect(out);
        o.start();
        return out.stream;
      };
      const md = navigator.mediaDevices;
      md.enumerateDevices = async () =>
        (granted
          ? [
              { kind: "audioinput", deviceId: "default", label: "Default - Desk mic" },
              { kind: "audioinput", deviceId: "desk", label: "Desk mic" },
              { kind: "audioinput", deviceId: "usb", label: "USB mic" },
              { kind: "videoinput", deviceId: "cam", label: "Camera" },
            ]
          : [{ kind: "audioinput", deviceId: "", label: "" }]) as MediaDeviceInfo[];
      md.getUserMedia = async constraints => {
        w.asked.push(constraints);
        if (w.mic !== "ok") throw new DOMException("denied", w.mic);
        granted = true;
        const s = tone();
        w.mics.push(...s.getAudioTracks());
        return s;
      };
      const c = document.createElement("canvas");
      c.width = 64;
      c.height = 36;
      md.getDisplayMedia = async () => {
        const g = c.getContext("2d")!;
        setInterval(() => g.fillRect(0, 0, 64, 36), 50);
        return c.captureStream(30);
      };
      const Recorder = window.MediaRecorder;
      window.MediaRecorder = class extends Recorder {
        constructor(s: MediaStream, o?: MediaRecorderOptions) {
          super(s, o);
          w.recorded = s.getAudioTracks().length;
        }
      };
    });
    const { errors } = await open(page, "/gh-aw/cracktro/tiny.html#beta");
    await page.keyboard.press("s");
    const dialog = page.locator("dialog.cr-shr");
    await dialog.getByRole("radio", { name: "Video" }).check();
    const mic = dialog.getByRole("checkbox", { name: /^Microphone/ });
    const pick = dialog.locator("#shr-mic");
    await expect(mic).not.toBeChecked();
    await expect(pick).toBeHidden();
    // ticking it asks once for permission, so the picker can name each input
    await mic.check();
    await expect(pick.locator("option")).toHaveText(["Default microphone", "Desk mic", "USB mic"]);
    await pick.selectOption("usb");
    expect(await page.evaluate(() => localStorage.getItem("aw-mic"))).toBe("usb");
    await dialog.locator("#shr-pick summary").click();
    await dialog.getByRole("button", { name: "None", exact: true }).click();
    await dialog.getByRole("checkbox", { name: "Hello", exact: true }).check();
    await dialog.locator("#shr-step").selectOption("1.5");

    await page.evaluate(() => ((window as unknown as { mic: string }).mic = "NotAllowedError"));
    await dialog.getByRole("button", { name: "Record video" }).click();
    await expect(dialog.locator(".cr-shr-pdf-s")).toHaveText("Recording cancelled: the microphone was not allowed.");
    await expect(page.locator("body")).not.toHaveClass(/\brec\b/);

    await page.evaluate(() => ((window as unknown as { mic: string }).mic = "ok"));
    await dialog.getByRole("button", { name: "Record video" }).click();
    await expect(dialog.locator(".cr-shr-pdf-s")).toHaveText(/^Recorded Tiny deck - Hello\.webm/, { timeout: 30_000 });
    const w = await page.evaluate(() => {
      const v = window as unknown as { asked: unknown[]; mics: MediaStreamTrack[]; recorded: number };
      return { asked: v.asked.at(-1), recorded: v.recorded, live: v.mics.filter(t => t.readyState === "live").length };
    });
    expect(w.asked).toEqual({ audio: { deviceId: { exact: "usb" }, echoCancellation: true, noiseSuppression: true } });
    // the narration is the recording's audio, and the microphone is released afterwards
    expect(w.recorded).toBe(1);
    expect(w.live).toBe(0);
    expect(errors).toEqual([]);
  });

  test("starts kiosk mode with closed captions on, toggles them from the CC button or C, and ends them with kiosk mode", async ({ page }) => {
    await page.clock.install();
    await fakeFullscreen(page);
    const { errors } = await open(page, "/gh-aw/cracktro/tiny.html?cc&fs=none#hello");
    const cc = page.locator(".cr-ccb");
    const box = page.locator(".cr-cc-box");
    await expect(cc).toBeHidden();
    await page.keyboard.press("k");
    await expect(page.locator("body")).toHaveClass(/\bkiosk\b/);
    await expect(page.locator("body")).toHaveClass(/\bcc-on\b/);
    await expect(cc).toBeVisible();
    await expect(cc).toHaveAttribute("aria-pressed", "true");
    await expect(cc).toHaveAttribute("title", "Turn off closed captions (CC) (C)");
    await page.clock.runFor(8000);
    await expect(box).toContainText(">> GOOD EVENING");
    await expect(box).toContainText(">> THANKS");
    // the button turns captions off and back on without leaving kiosk mode
    await cc.click();
    await expect(page.locator("body")).not.toHaveClass(/\bcc-on\b/);
    await expect(cc).toHaveAttribute("title", "Turn on closed captions (CC) (C)");
    await expect(page.locator("body")).toHaveClass(/\bkiosk\b/);
    await expect(box).toBeHidden();
    // turned off, captions stay off for the next kiosk run; C turns them back on (and starts kiosk mode if needed)
    await page.keyboard.press("Escape");
    await expect(page.locator("body")).not.toHaveClass(/\bkiosk\b/);
    await page.keyboard.press("k");
    await expect(page.locator("body")).toHaveClass(/\bkiosk\b/);
    await expect(page.locator("body")).not.toHaveClass(/\bcc-on\b/);
    await page.keyboard.press("Escape");
    await page.keyboard.press("c");
    await expect(page.locator("body")).toHaveClass(/\bkiosk\b/);
    await expect(page.locator("body")).toHaveClass(/\bcc-on\b/);
    await page.keyboard.press("Escape");
    await expect(page.locator("body")).not.toHaveClass(/\bkiosk\b/);
    await expect(page.locator("body")).not.toHaveClass(/\bcc-on\b/);
    expect(errors).toEqual([]);
  });

  test("moves the captions below the slide when a tall window leaves room under the stage", async ({ page }) => {
    await page.clock.install();
    await fakeFullscreen(page);
    await page.setViewportSize({ width: 960, height: 540 });
    const { errors } = await open(page, "/gh-aw/cracktro/tiny.html?cc&fs=none#hello");
    await page.keyboard.press("k");
    await page.clock.runFor(8000);
    const box = page.locator(".cr-cc-box");
    const stageBottom = async () => {
      const s = (await page.locator(".stage").boundingBox())!;
      return s.y + s.height;
    };
    // 16:9: no letterbox, so the captions stay over the bottom of the slide
    expect((await box.boundingBox())!.y).toBeLessThan(await stageBottom());
    // a tall window: the captions drop entirely below the slide
    await page.setViewportSize({ width: 960, height: 900 });
    await expect.poll(async () => (await box.boundingBox())!.y).toBeGreaterThanOrEqual(await stageBottom());
    const b = (await box.boundingBox())!;
    expect(b.y + b.height).toBeLessThanOrEqual(900);
    expect(errors).toEqual([]);
  });

  test("reads the caption lines aloud with browser speech synthesis and holds the kiosk slide until they end", async ({ page }) => {
    await page.clock.install();
    await fakeFullscreen(page);
    // a fake engine: speaks one utterance at a time for 15 s each, so two lines outlast the 15 s kiosk dwell
    await page.addInitScript(() => {
      const w = window as unknown as { spoken: string[]; voices: string[]; speechSynthesis: unknown; SpeechSynthesisUtterance: unknown };
      w.spoken = [];
      w.voices = [];
      // fake voices are plain objects, which the native voice setter rejects, so the utterance keeps its own
      class Utterance extends SpeechSynthesisUtterance {}
      const picked = new WeakMap<object, unknown>();
      Object.defineProperty(Utterance.prototype, "voice", {
        get() {
          return picked.get(this) ?? null;
        },
        set(v) {
          picked.set(this, v);
        },
      });
      w.SpeechSynthesisUtterance = Utterance;
      let queue: SpeechSynthesisUtterance[] = [];
      let timer: ReturnType<typeof setTimeout> | undefined;
      const run = () => {
        const u = queue[0];
        if (!u) return;
        w.spoken.push(u.text);
        w.voices.push((u.voice as { name: string } | null)?.name ?? "");
        timer = setTimeout(() => {
          queue.shift();
          u.dispatchEvent(new Event("end"));
          run();
        }, 15000);
      };
      Object.defineProperty(window, "speechSynthesis", {
        configurable: true,
        value: {
          // only local voices are used: the remote voice ranks higher but would need the network
          getVoices: () => [
            { name: "Remote Natural Online", lang: "en-US", localService: false },
            { name: "Local Alex", lang: "en-US", localService: true },
          ],
          speak: (u: SpeechSynthesisUtterance) => queue.push(u) === 1 && run(),
          cancel: () => {
            clearTimeout(timer);
            queue = [];
          },
        },
      });
    });
    const { errors } = await open(page, "/gh-aw/cracktro/tiny.html?cc&fs=none#hello");
    const voice = page.locator(".cr-vcb");
    const spoken = () => page.evaluate(() => (window as unknown as { spoken: string[] }).spoken);
    await expect(voice).toBeHidden();
    // voice is off by default: kiosk mode alone starts silent
    await page.keyboard.press("k");
    await expect(page.locator("body")).toHaveClass(/\bkiosk\b/);
    await expect(voice).toHaveAttribute("aria-pressed", "false");
    expect(await spoken()).toEqual([]);
    await page.keyboard.press("Escape");
    await expect(page.locator("body")).not.toHaveClass(/\bkiosk\b/);
    // V starts kiosk mode with the voice on and speaks the slide's first line from that gesture
    await page.keyboard.press("v");
    await expect(page.locator("body")).toHaveClass(/\bkiosk\b/);
    await expect(voice).toBeVisible();
    await expect(voice).toBeEnabled();
    await expect(voice).toHaveAttribute("aria-pressed", "true");
    await expect(voice).toHaveAttribute("title", "Turn off the voice (V)");
    expect(await spoken()).toEqual(["Good evening, the top story."]);
    // the slide waits past its dwell until the second line ends (30 s)
    await page.clock.runFor(20000);
    await expect(heading(page)).toHaveText("Hello");
    expect(await spoken()).toEqual(["Good evening, the top story.", "Thanks, glad to be here."]);
    expect(await page.evaluate(() => (window as unknown as { voices: string[] }).voices)).toEqual(["Local Alex", "Local Alex"]);
    await page.clock.runFor(11000);
    await expect(heading(page)).not.toHaveText("Hello");
    // the button turns it off without leaving kiosk mode; Escape ends kiosk mode, and the choice holds for the next run
    await voice.click();
    await expect(voice).toHaveAttribute("aria-pressed", "false");
    await expect(page.locator("body")).toHaveClass(/\bkiosk\b/);
    await page.keyboard.press("v");
    await expect(voice).toHaveAttribute("aria-pressed", "true");
    await page.keyboard.press("Escape");
    await expect(page.locator("body")).not.toHaveClass(/\bkiosk\b/);
    await expect(voice).toHaveAttribute("aria-pressed", "false");
    await page.keyboard.press("k");
    await expect(voice).toHaveAttribute("aria-pressed", "true");
    expect(errors).toEqual([]);
  });

  test("plays the recorded voice file of a slide whose captions match, else falls back to speech synthesis", async ({ page }) => {
    await page.clock.install();
    await fakeFullscreen(page);
    type Fake = { played: [string, number][]; spoken: string[]; audio: { currentTime: number; paused: boolean; onended: () => void } };
    await page.addInitScript(() => {
      const w = window as unknown as Record<string, unknown> & { played: [string, number][]; spoken: string[] };
      w.played = [];
      w.spoken = [];
      // a fake media element: records where each play starts; the test ends it through onended
      class FakeAudio {
        preload = "";
        readyState = 1;
        paused = true;
        currentTime = 0;
        onended: (() => void) | null = null;
        onerror: (() => void) | null = null;
        src = "";
        canPlayType = (type: string) => (/opus/.test(type) ? "probably" : "");
        getAttribute = (name: string) => (name === "src" ? this.src : null);
        addEventListener() {}
        play() {
          this.paused = false;
          w.played.push([this.src, this.currentTime]);
          w.audio = this;
          // ?abort: the first start is interrupted, as a browser does when a load restarts
          if (/[?&]abort/.test(location.search) && w.played.length === 1) return Promise.reject(new DOMException("The operation was aborted.", "AbortError"));
          return Promise.resolve();
        }
        pause() {
          this.paused = true;
        }
      }
      w.Audio = FakeAudio;
      class Utterance extends SpeechSynthesisUtterance {}
      Object.defineProperty(Utterance.prototype, "voice", { get: () => null, set() {} });
      w.SpeechSynthesisUtterance = Utterance;
      Object.defineProperty(window, "speechSynthesis", {
        configurable: true,
        value: { getVoices: () => [{ name: "Local Alex", lang: "en-US", localService: true }], speak: (u: SpeechSynthesisUtterance) => w.spoken.push(u.text), cancel: () => {} },
      });
    });
    const state = () => page.evaluate(() => (({ played, spoken }) => ({ played, spoken }))(window as unknown as Fake));
    const { errors } = await open(page, "/gh-aw/cracktro/tiny.html?cc&vt&fs=none#hello");
    await page.keyboard.press("v");
    await expect(page.locator(".cr-vcb")).toHaveAttribute("aria-pressed", "true");
    expect(await state()).toEqual({ played: [["voice/tiny-hello.webm", 0]], spoken: [] });
    // the slide holds past its dwell until the file ends
    await page.clock.runFor(20000);
    await expect(heading(page)).toHaveText("Hello");
    await page.evaluate(() => {
      const a = (window as unknown as Fake).audio;
      a.paused = true;
      a.onended();
    });
    await page.clock.runFor(1000);
    await expect(heading(page)).not.toHaveText("Hello");
    // captions edited since the track was generated: never play stale audio, speak the live lines instead
    await page.goto("/gh-aw/cracktro/tiny.html?cc&vt=stale&fs=none#hello");
    await page.keyboard.press("v");
    await expect(page.locator(".cr-vcb")).toHaveAttribute("aria-pressed", "true");
    expect(await state()).toEqual({ played: [], spoken: ["Good evening, the top story.", "Thanks, glad to be here."] });
    // no captions.js (a bare static preview): the recorded file still plays, never the robotic "Now showing" fallback
    await page.goto("/gh-aw/cracktro/tiny.html?vt&fs=none#hello");
    await page.keyboard.press("v");
    await expect(page.locator(".cr-vcb")).toHaveAttribute("aria-pressed", "true");
    expect(await state()).toEqual({ played: [["voice/tiny-hello.webm", 0]], spoken: [] });
    // an interrupted start (AbortError) retries the same file instead of falling back to speech synthesis
    await page.goto("/gh-aw/cracktro/tiny.html?cc&vt&abort&fs=none#hello");
    await page.keyboard.press("v");
    await expect(page.locator(".cr-vcb")).toHaveAttribute("aria-pressed", "true");
    await expect.poll(state).toEqual({
      played: [
        ["voice/tiny-hello.webm", 0],
        ["voice/tiny-hello.webm", 0],
      ],
      spoken: [],
    });
    expect(errors).toEqual([]);
  });

  test("releases a kiosk slide whose voice never ends 60 s after its dwell, not after its entry", async ({ page }) => {
    await page.clock.install();
    await fakeFullscreen(page);
    // a stalled engine: accepts utterances but never fires end or error
    await page.addInitScript(() => {
      // fake voices are plain objects, which the native voice setter rejects, so the utterance keeps its own
      class Utterance extends SpeechSynthesisUtterance {}
      const picked = new WeakMap<object, unknown>();
      Object.defineProperty(Utterance.prototype, "voice", {
        get() {
          return picked.get(this) ?? null;
        },
        set(v) {
          picked.set(this, v);
        },
      });
      (window as unknown as { SpeechSynthesisUtterance: unknown }).SpeechSynthesisUtterance = Utterance;
      Object.defineProperty(window, "speechSynthesis", {
        configurable: true,
        value: { getVoices: () => [{ name: "Local Alex", lang: "en-US", localService: true }], speak: () => {}, cancel: () => {} },
      });
    });
    const { errors } = await open(page, "/gh-aw/cracktro/tiny.html?cc&fs=none#hello");
    await page.keyboard.press("v");
    await expect(page.locator("body")).toHaveClass(/\bkiosk\b/);
    // dwell (15 s) plus most of the hold: still on the slide well past 60 s from entry
    await page.clock.runFor(15000 + 59000);
    await expect(heading(page)).toHaveText("Hello");
    await page.clock.runFor(2000);
    await expect(heading(page)).not.toHaveText("Hello");
    expect(errors).toEqual([]);
  });

  test("disables the voice button where the browser has no speech synthesis", async ({ page }) => {
    await page.clock.install();
    await fakeFullscreen(page);
    await page.addInitScript(() => Object.defineProperty(window, "speechSynthesis", { configurable: true, value: undefined }));
    const { errors } = await open(page, "/gh-aw/cracktro/tiny.html?cc&fs=none#hello");
    const voice = page.locator(".cr-vcb");
    await page.keyboard.press("v");
    await expect(page.locator("body")).not.toHaveClass(/\bkiosk\b/);
    await page.keyboard.press("k");
    await expect(voice).toBeVisible();
    await expect(voice).toBeDisabled();
    await expect(voice).toHaveAttribute("aria-pressed", "false");
    await expect(voice).toHaveAttribute("title", "Voice is not supported in this browser");
    expect(errors).toEqual([]);
  });

  test("rolls a long caption turn up a row at a time under reduced motion, showing its opening before it scrolls off", async ({ page }) => {
    await page.emulateMedia({ reducedMotion: "reduce" });
    await page.clock.install();
    await fakeFullscreen(page);
    const { errors } = await open(page, "/gh-aw/cracktro/tiny.html?cc=long&fs=none#hello");
    const box = page.locator(".cr-cc-box");
    await page.keyboard.press("k");
    await expect(page.locator("body")).toHaveClass(/\bcc-on\b/);
    await page.clock.runFor(1500);
    await expect(box).toContainText(">> OPENING WORDS");
    await expect(box).not.toContainText("CLOSING WORDS");
    // step to the end of the turn: its closing row arrives before the slide's dwell ends
    for (let t = 0; t < 40 && !(await box.textContent())?.includes("CLOSING WORDS."); t++) await page.clock.runFor(500);
    await expect(box).toContainText("CLOSING WORDS.");
    await expect(box).not.toContainText("OPENING WORDS");
    expect(errors).toEqual([]);
  });

  test("hides open speaker notes in kiosk mode and stops kiosk before Escape closes them", async ({ page }) => {
    await page.clock.install();
    await fakeFullscreen(page);
    const { errors } = await open(page, "/gh-aw/cracktro/tiny.html?fs=none#hello");
    const notes = page.getByRole("complementary", { name: "Speaker notes" });
    const notesBtn = page.getByRole("button", { name: "Toggle speaker notes (N)", exact: true });
    await page.keyboard.press("n");
    await expect(notes).toBeVisible();
    await page.keyboard.press("k");
    await expect(page.locator("body")).toHaveClass(/\bkiosk\b/);
    await expect(notes).toBeHidden();
    await expect(notesBtn).toBeHidden();
    await page.keyboard.press("Escape");
    await expect(page.locator("body")).not.toHaveClass(/\bkiosk\b/);
    await expect(notes).toBeVisible();
    await expect(notesBtn).toHaveAttribute("aria-pressed", "true");
    await page.keyboard.press("Escape");
    await expect(notes).toBeHidden();
    await expect(notesBtn).toHaveAttribute("aria-pressed", "false");
    expect(errors).toEqual([]);
  });
});
