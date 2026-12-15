import { test, expect } from "@playwright/test";

const summary = "/gh-aw/reference/enterprise-configuration/#deployment-and-runner-applicability";
const awf = "https://github.com/github/gh-aw-firewall/blob/main/docs/";

test("using at scale maps self-hosted routing for each job group", async ({ page }) => {
  const response = await page.goto("/gh-aw/guides/using-at-scale/#self-hosted-runners");
  expect(response?.status()).toBe(200);

  const content = page.locator(".sl-markdown-content");
  const routing = content.locator("ul").filter({ hasText: "runs-on-slim:" });
  await expect(routing).toContainText("runs-on: selects only the main agent job");
  await expect(routing).toContainText("runs-on-slim: selects framework job runners, including safe-output jobs");
  await expect(routing).toContainText("safe-outputs.runs-on: overrides the runner for safe-output jobs");
  await expect(routing).toContainText("safe-outputs.threat-detection.runs-on: selects the detection job runner");
  await expect(content.getByRole("link", { name: "Configuring the framework job runner", exact: true })).toHaveAttribute("href", "/gh-aw/reference/self-hosted-runners/#configuring-the-framework-job-runner");
  await expect(content.getByRole("link", { name: "require_self_hosted_runners", exact: true })).toHaveAttribute("href", "/gh-aw/reference/self-hosted-runners/");
  await expect(content).toContainText("fail compilation if any generated job selects a GitHub-hosted runner");
  await expect(content).toContainText("GitHub-hosted runners are not available on GHES");
  await expect(content.locator(`a[href="${summary}"]`)).toBeVisible();
});

test("enterprise reference separates deployment, topology, and support evidence", async ({ page }) => {
  const response = await page.goto(summary);
  expect(response?.status()).toBe(200);

  const content = page.locator(".sl-markdown-content");
  const tables = content.locator("table");
  await expect(tables.nth(0)).toContainText("GitHub deployment");
  await expect(tables.nth(0)).toContainText("github.com");
  await expect(tables.nth(0)).toContainText("*.ghe.com");
  await expect(tables.nth(0)).toContainText("GHES");
  await expect(tables.nth(1)).toContainText("Runner topology");
  await expect(tables.nth(1)).toContainText("GitHub-hosted Linux");
  await expect(tables.nth(1)).toContainText("Self-hosted Linux");
  await expect(tables.nth(1)).toContainText("Self-hosted ARC/DinD");
  await expect(content).toContainText("Component compatibility is not end-to-end product support");
  await expect(content).toContainText("selected engine and inference provider");
  await expect(content).toContainText("Actions runner, and dependent GitHub services");
  await expect(content).toContainText("Those combinations remain unconfirmed");
  await expect(content).toContainText("not Kubernetes ARC");
  await expect(content).toContainText("No owner-confirmed release-by-release support commitment is documented");
  await expect(content.locator('a[href="https://github.com/github/gh-aw/issues/75716"]')).toContainText("tracking issue");

  for (const document of ["compatibility.md#environment-and-runner-applicability", "enterprise-configuration.md", "arc-dind.md"]) {
    await expect(content.locator(`a[href="${awf}${document}"]`).first()).toBeVisible();
  }
  for (const schema of ["https://github.com/github/gh-aw-firewall/blob/v0.29.7/docs/awf-config.schema.json", "https://github.com/github/gh-aw-firewall/blob/v0.29.7/src/awf-config-schema.json"]) {
    await expect(content.locator(`a[href="${schema}"]`)).toBeVisible();
  }
});

for (const route of [
  "reference/self-hosted-runners",
  "reference/arc-dind-copilot-agent",
  "reference/faq",
  "troubleshooting/common-issues",
  "introduction/overview",
  "setup/quick-start",
  "blog/2026-03-18-weekly-update",
  "blog/2026-07-20-weekly-update",
]) {
  test(`${route} links to the consolidated applicability summary`, async ({ page }) => {
    const response = await page.goto(`/gh-aw/${route}/`);
    expect(response?.status()).toBe(200);
    const content = page.locator(".sl-markdown-content");
    await expect(content.locator(`a[href="${summary}"]`).first()).toBeVisible();

    if (route.startsWith("reference/") || route.startsWith("troubleshooting/")) {
      await expect(content.locator(`a[href="${awf}compatibility.md#environment-and-runner-applicability"]`).first()).toBeVisible();
      await expect(content).toContainText(route === "reference/arc-dind-copilot-agent" ? "does not certify ARC or GHES availability" : "unconfirmed");
    }
  });
}

test("ARC runner image guidance requires a reviewed pin", async ({ page }) => {
  const response = await page.goto("/gh-aw/reference/arc-dind-copilot-agent/");
  expect(response?.status()).toBe(200);
  const content = page.locator(".sl-markdown-content");
  await expect(content).toContainText("pin a reviewed runner image by version tag or digest");
  await expect(content).toContainText("Replace <REVIEWED_RUNNER_IMAGE> with a reviewed runner image reference pinned by version tag or digest");
  await expect(content.locator("pre").filter({ hasText: 'helm install "arc-runner-set"' })).toContainText('"image": "<REVIEWED_RUNNER_IMAGE>"');
  const imageRow = content.locator("tr").filter({ hasText: "Runner image" });
  await expect(imageRow).toContainText("Yes");
  await expect(imageRow).toContainText("version tag or digest");
  await expect(content).not.toContainText("ghcr.io/actions/actions-runner:latest");
});

test("GHES action requirements are scoped and ARC paths remain daemon-visible", async ({ page }) => {
  await page.goto("/gh-aw/reference/enterprise-configuration/#ghes-compatibility-mode");
  const content = page.locator(".sl-markdown-content");
  await expect(content).toContainText("GHES 3.21.x and earlier / Actions Runner 2.327.1+");
  await expect(content).toContainText("not a tested GHES release matrix");
  await expect(content).toContainText("Omitting cache-mode removes the scoped-token cache restriction");
  await expect(content).toContainText("Standalone AWF users must configure");

  await page.goto("/gh-aw/reference/arc-dind-copilot-agent/");
  await expect(content).toContainText("not the separate GitHub Copilot coding-agent service");
  await expect(content).toContainText("historical component-specific fix floors");
  await expect(content).toContainText("${RUNNER_TEMP}/gh-aw/tool-cache");
  await expect(content).toContainText("overriding any value set in the pod template");
  await expect(content).toContainText("runner and daemon see at the same absolute path");
  await expect(content).toContainText("The redirect does not emit a tool-cache warning");
  await expect(content).not.toContainText("RUNNER_TOOL_CACHE is under /opt");
  await expect(content).toContainText("a symlink alone does not expose a daemon-private socket");
});

test("GHES troubleshooting distinguishes inference availability from repository credentials", async ({ page }) => {
  await page.goto("/gh-aw/troubleshooting/common-issues/#copilot-engine-prerequisites-on-ghes");
  const content = page.locator(".sl-markdown-content");
  await expect(content).toContainText("GitHub Connect alone does not establish");
  await expect(content).toContainText("A GHES repository token or ARC registration credential does not grant cloud Copilot inference access");
  const errorTable = content.locator("table").filter({ hasText: "Resource not accessible by personal access token" });
  await expect(errorTable).toContainText("classic PATs are rejected");
  await expect(errorTable).not.toContainText("or classic PAT with");
  const diagnosis = "Possible endpoint, account, model, or policy mismatch; this error alone does not prove a GitHub Connect issue";
  await expect(content.locator("tr").filter({ hasText: "Error loading models: 400 Bad Request" })).toContainText(diagnosis);

  await page.goto("/gh-aw/reference/auth/");
  const authEntry = page.locator(".sl-markdown-content p").filter({ hasText: "Error loading models: 400 Bad Request" }).locator("+ p");
  await expect(authEntry).toContainText(diagnosis);
  await expect(authEntry.getByRole("link", { name: "Copilot Engine Prerequisites on GHES" })).toHaveAttribute("href", "/gh-aw/troubleshooting/common-issues/#copilot-engine-prerequisites-on-ghes");
});
