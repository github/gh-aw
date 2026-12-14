import { expect, test } from "@playwright/test";

test("mobile menu supports the hamburger button selector", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto("/gh-aw/");

  const menuButton = page.locator(".hamburger-btn");
  await expect(menuButton).toBeVisible();
  await expect(menuButton).toHaveAttribute("aria-expanded", "false");
  await menuButton.click();
  await expect(menuButton).toHaveAttribute("aria-expanded", "true");
  await expect(page.locator("#site-menu")).toBeVisible();
});

for (const { path, target } of [
  { path: "/gh-aw/", target: "site-menu" },
  { path: "/gh-aw/introduction/how-they-work/", target: "starlight__sidebar" },
]) {
  test(`mobile menu exposes native ${target} state without JavaScript`, async ({ browser }) => {
    const context = await browser.newContext({
      viewport: { width: 360, height: 800 },
      javaScriptEnabled: false,
    });
    const page = await context.newPage();
    await page.goto(path);
    const button = page.locator(".site-menu-toggle");
    const sheet = page.locator(`#${target}`);
    const cdp = await context.newCDPSession(page);
    const { root } = await cdp.send("DOM.getDocument");
    const { nodeId } = await cdp.send("DOM.querySelector", { nodeId: root.nodeId, selector: ".site-menu-toggle" });
    const expanded = async () => {
      const { nodes } = await cdp.send("Accessibility.getPartialAXTree", { nodeId });
      return nodes[0].properties?.find(property => property.name === "expanded")?.value.value;
    };

    await expect(button).not.toHaveAttribute("aria-expanded");
    expect(await expanded()).toBe(false);
    await button.click();
    await expect(sheet).toBeVisible();
    expect(await expanded()).toBe(true);
    await button.click();
    await expect(sheet).toBeHidden();
    expect(await expanded()).toBe(false);
    await context.close();
  });

  test(`mobile menu synchronizes an early-opened ${target}`, async ({ page }) => {
    await page.setViewportSize({ width: 360, height: 800 });
    let releaseScripts!: () => void;
    const scriptsReady = new Promise<void>(resolve => {
      releaseScripts = resolve;
    });
    await page.route(/\/_astro\/.*\.js(?:\?.*)?$/, async route => {
      await scriptsReady;
      await route.continue();
    });

    try {
      await page.goto(path, { waitUntil: "commit" });
      const sheet = page.locator(`#${target}`);
      await sheet.waitFor({ state: "attached" });
      await sheet.evaluate(
        (element: HTMLElement) =>
          new Promise<void>(resolve => {
            element.addEventListener("toggle", () => resolve(), { once: true });
            element.showPopover();
          })
      );
      await expect(sheet).toBeVisible();
    } finally {
      releaseScripts();
    }

    await page.waitForLoadState("load");
    const menuButton = page.locator(".site-menu-toggle");
    await expect(menuButton).toHaveAttribute("aria-expanded", "true");
    await page.keyboard.press("Escape");
    await expect(page.locator(`#${target}`)).toBeHidden();
    await expect(menuButton).toHaveAttribute("aria-expanded", "false");
  });

  test(`mobile menu reflects ${target} state at 360×800`, async ({ page }) => {
    await page.setViewportSize({ width: 360, height: 800 });
    await page.goto(path);

    const menuButton = page.locator(".site-menu-toggle");
    const sheet = page.locator(`#${target}`);
    await expect(menuButton).toHaveAttribute("aria-controls", target);
    await expect(menuButton).toHaveAttribute("aria-expanded", "false");
    await expect(sheet).toBeHidden();

    await menuButton.click();
    await expect(sheet).toBeVisible();
    await expect(menuButton).toHaveAttribute("aria-expanded", "true");

    await menuButton.click();
    await expect(sheet).toBeHidden();
    await expect(menuButton).toHaveAttribute("aria-expanded", "false");

    await menuButton.click();
    await expect(menuButton).toHaveAttribute("aria-expanded", "true");
    await page.keyboard.press("Escape");
    await expect(sheet).toBeHidden();
    await expect(menuButton).toHaveAttribute("aria-expanded", "false");
  });
}

test("homepage exposes one primary hero heading and labels decorative logos", async ({ page }) => {
  await page.goto("/gh-aw/");

  await expect(page.getByRole("heading", { level: 1 })).toHaveCount(1);
  await expect(page.getByRole("heading", { level: 1, name: "AI-powered workflows for GitHub" })).toBeVisible();
  await expect(page.locator("#hero [data-variant] h1")).toHaveCount(1);
  await expect(page.locator("#hero [data-variant] h2")).toHaveCount(2);

  const logos = page.locator(".theme-logo, .site-footer-logo");
  await expect(logos).toHaveCount(3);
  for (let index = 0; index < (await logos.count()); index++) {
    await expect(logos.nth(index)).toHaveAttribute("alt", "");
    await expect(logos.nth(index)).toHaveAttribute("aria-hidden", "true");
  }
});
