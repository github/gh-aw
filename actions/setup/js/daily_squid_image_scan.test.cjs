import { afterEach, describe, expect, it, vi } from "vitest";
import { createRequire } from "node:module";
import { spawnSync } from "node:child_process";
import { mkdtempSync, readdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { Readable } from "node:stream";
import { readLockFileHeaders } from "./lock_file_headers.cjs";

const require = createRequire(import.meta.url);
const { buildCopilotSDKPermissionHandler } = require("./copilot_sdk_permissions.cjs");
const { parseCopilotSDKToolConfig } = require("./copilot_sdk_tool_config.cjs");
const { main: createCloseIssueHandler } = require("./close_issue.cjs");
const { processMessages } = require("./safe_output_handler_manager.cjs");

const scanLog = "/tmp/gh-aw/agent/image-scan/compile-output.txt";
const candidateLog = "/tmp/gh-aw/agent/image-scan/candidate-output.txt";
const source = readFileSync(new URL("../../../.github/workflows/daily-squid-image-scan.md", import.meta.url), "utf8");
const lock = readFileSync(new URL("../../../.github/workflows/daily-squid-image-scan.lock.yml", import.meta.url), "utf8");
const safeOutputsConfigLine = lock.match(/^\s+GH_AW_SAFE_OUTPUTS_CONFIG: (".+")$/m);
const handlerConfigLine = lock.match(/^\s+GH_AW_SAFE_OUTPUTS_HANDLER_CONFIG: (".+")$/m);
const compiledCloseConfig = JSON.parse(JSON.parse(handlerConfigLine[1])).close_issue;
const configLine = lock.match(/^\s+GH_AW_COPILOT_SDK_TOOL_CONFIG: (".+")$/m);
const config = parseCopilotSDKToolConfig(configLine ? JSON.parse(configLine[1]) : undefined);
const onPermission = buildCopilotSDKPermissionHandler(config.permissions, () => {
  throw new Error("The scanner must not rely on unrestricted permission approval");
});
const gate = source
  .split("  - name: Enforce vendored vulnerability and license gates\n")[1]
  .split("timeout-minutes:")[0]
  .split("    run: |\n")[1]
  .replace(/^      /gm, "");
const scanSteps = ["Scan committed container image pins", "Refresh container image pins (best effort)", "Scan refreshed candidate container image pins"];
const stepScript = name =>
  source
    .split(`  - name: ${name}\n`)[1]
    .split(/  - name:|post-steps:/)[0]
    .split("    run: |\n")[1]
    .replace(/^      /gm, "");
const indexScript = stepScript("Index scan logs with fixed queries");

describe("daily container image scan analysis", () => {
  it("instructs the agent to report incomplete when required issue data is filtered or unavailable", () => {
    const normalizedSource = source.replace(/\s+/g, " ");
    expect(normalizedSource).toContain("integrity-filtered search or read that prevents verifying a family tracker or duplicates, stop immediately");
    expect(normalizedSource).toContain("Call `report_incomplete` with the blocker and unfinished work");
    expect(normalizedSource).toContain("do not retry filtered reads, create an unverified tracker, close issues, or call `noop`");
    expect(normalizedSource).toContain("Never treat filtered search results as proof that an issue does not exist");
    expect(normalizedSource).toContain("This also applies if a required safe-output call fails");
    expect(JSON.parse(JSON.parse(handlerConfigLine[1])).report_incomplete).toBeDefined();
  });

  it.each(["ghcr.io/github/gh-aw-node", "node:lts-alpine"])("uses the same immutable %s pin in the compiler caches and every compiled manifest", async image => {
    const cachePaths = ["../../../.github/aw/actions-lock.json", "../../../pkg/actionpins/data/action_pins.json", "../../../pkg/workflow/data/action_pins.json"];
    const pins = cachePaths.map(path => JSON.parse(readFileSync(new URL(path, import.meta.url), "utf8")).containers[image].pinned_image);
    expect(pins[0]).toMatch(/@sha256:[a-f0-9]{64}$/);
    expect(pins[0].split("@")[0]).toBe(image);
    expect(new Set(pins).size).toBe(1);
    if (image === "ghcr.io/github/gh-aw-node") {
      const blockedDigest = "ghcr.io/github/gh-aw-node@sha256:23746305eeded20dc2726ab18bb081962d66ee3b2e09a54291afd1869ab3ef6d";
      // This build contains the vulnerable brotli-libs and libcurl packages found by the scanner.
      expect(pins[0], `Do not use ${blockedDigest}: it contains vulnerable brotli-libs and libcurl packages`).not.toBe(blockedDigest);
    } else if (image === "node:lts-alpine") {
      expect(pins[0], "Node.js 26.14.0 is affected by CVE-2026-143945").not.toBe("node:lts-alpine@sha256:0b8e30cad39525bc7475b098af04fae90f37a981945a51bc129288087ec9129f");
    }
    const workflowDir = new URL("../../../.github/workflows/", import.meta.url);
    let references = 0;
    for (const file of readdirSync(workflowDir).filter(file => file.endsWith(".lock.yml"))) {
      const compiled = readFileSync(new URL(file, workflowDir), "utf8");
      const { manifest } = await readLockFileHeaders(Readable.from([compiled]));
      for (const container of manifest.containers ?? []) {
        if (container.image === image) {
          expect(container.pinned_image, file).toBe(pins[0]);
          references++;
        }
      }
    }
    expect(references).toBeGreaterThan(0);
  });

  it.each([
    ["26.13.1", true],
    ["26.15.0", true],
    ["26.15.0-rc.1", true],
    ["26.15.1-rc.1", true],
    ["26.15.1", false],
    ["26.16.0", false],
  ])("checks Node.js %s during the safe-output build", (version, rejected) => {
    const dockerfile = readFileSync(new URL("./Dockerfile.safe-outputs-mcp", import.meta.url), "utf8");
    const check = dockerfile.replaceAll("\\\n", "").match(/RUN node -e '([^']+)'/);
    expect(check).not.toBeNull();
    const result = spawnSync(process.execPath, ["-e", `Object.defineProperty(process.versions, "node", { value: process.argv[1] }); ${check[1]}`, version]);
    expect(result.status).toBe(rejected ? 1 : 0);
  });

  it("checks the selected base image at build time, including NODE_IMAGE overrides", () => {
    const dockerfile = readFileSync(new URL("./Dockerfile.safe-outputs-mcp", import.meta.url), "utf8");
    expect(dockerfile).toContain("ARG NODE_IMAGE=node:lts-alpine\nFROM ${NODE_IMAGE}");
    expect(dockerfile.indexOf("FROM ${NODE_IMAGE}")).toBeLessThan(dockerfile.indexOf("RUN node -e"));
  });

  it("requires fixed brotli, zlib, libexpat, and undici versions in the vendored Node rebuild", () => {
    const dockerfile = readFileSync(new URL("./Dockerfile.safe-outputs-mcp", import.meta.url), "utf8");
    expect(dockerfile).toContain('apk add --no-cache git "brotli-libs>=1.2.1-r0"');
    expect(dockerfile).toContain('"undici@^6.29.1"');
    const install = dockerfile.match(/&& apk add --no-cache ([^\n]+)/);
    expect(install).not.toBeNull();
    expect(install[1]).toContain('"zlib>=1.4-r0"');
    expect(install[1]).toContain('"libexpat>=2.10.0-r0"');
    expect(dockerfile).toContain("RUN apk upgrade --no-cache");
    expect(dockerfile).not.toMatch(/apk (add|upgrade)[^\n]*(?:\|\| true|--force-broken-world)/);
  });

  it("classifies the locally built Node image as vendored without promising automatic release upgrades", () => {
    expect(source).toContain("`ghcr.io/github/gh-aw-node` is **vendored**");
    expect(source).toContain("actions/setup/js/Dockerfile.safe-outputs-mcp");
    expect(source).toContain("it does not rebuild images, select newer release tags, or publish a pin");
    expect(source).toContain("tag/digest and compiler pin caches have been updated in a commit");
    expect(source).toContain("workflows regenerated and committed, and those committed pins rescanned");
    expect(source).toContain("not adoption");
  });

  it("reports family duplicates for review while restricting closure to legacy findings", () => {
    const closeConfig = source.split("  close-issue:\n")[1].split("  noop:\n")[0];
    expect(closeConfig).toContain('required-title-prefix: "[container-image-scan] Container findings for "');
    expect(closeConfig).toContain("required-labels: [cookie, security]");
    expect(closeConfig).toContain("state-reason: duplicate");
    expect(source).toContain("preserve unique unresolved findings and tracking links");
    expect(source).toContain("report the duplicate issue links there and in #52657");
    expect(source).toContain("Do not automatically close family duplicates");
    expect(source).toContain("Never close the canonical tracker, #52657, or operational-failure issues");
  });

  it("wires the same gates and duplicate constraints into the compiled workflow", () => {
    const compiledGate = lock.match(/- name: Enforce vendored vulnerability and license gates\n(?: {8,}.*\n)*? {8}run: (".+")/);
    expect(compiledGate).not.toBeNull();
    expect(JSON.parse(compiledGate[1]).trim()).toBe(gate.trim());
    expect(compiledCloseConfig.required_title_prefix).toBe("[container-image-scan] Container findings for ");
    expect(compiledCloseConfig.required_labels).toEqual(["cookie", "security"]);
    expect(compiledCloseConfig.state_reason).toBe("duplicate");
    expect(JSON.parse(JSON.parse(safeOutputsConfigLine[1])).close_issue).toEqual(compiledCloseConfig);
  });

  describe("compiled daily scan close authorization", () => {
    afterEach(() => vi.unstubAllGlobals());

    it.each([
      ["[container-image-scan] Node CVE burn-down", ["cookie", "security"], false],
      ["[container-image-scan] Firewall CVE burn-down", ["cookie", "security"], false],
      ["Container CVE burn-down", ["cookie", "security"], false],
      ["[container-image-scan] Container CVE burn-down", ["cookie", "security"], false],
      ["[container-image-scan] Container scan operational failure", ["cookie", "security"], false],
      ["[container-image-scan] Unrelated scan issue", ["cookie", "security"], false],
      ["[container-image-scan] Container findings for ghcr.io/github/gh-aw-node:old", ["cookie"], false],
      ["[container-image-scan] Container findings for ghcr.io/github/gh-aw-node:old", ["security"], false],
      ["[container-image-scan] Container findings for ghcr.io/github/gh-aw-node:old", ["cookie", "security"], true],
    ])("enforces runtime close eligibility for %s with labels %j", async (title, labels, eligible) => {
      const issue = {
        number: 100,
        title,
        labels: labels.map(name => ({ name })),
        state: "open",
        node_id: "node_100",
        html_url: "https://github.com/github/gh-aw/issues/100",
      };
      const issues = {
        get: vi.fn(async ({ issue_number }) => ({
          data: issue_number === 100 ? issue : { ...issue, number: 50, node_id: "node_50" },
        })),
        update: vi.fn(async () => ({ data: issue })),
        createComment: vi.fn(async () => ({ data: { id: 1, html_url: `${issue.html_url}#issuecomment-1` } })),
      };
      const graphql = vi.fn(async () => ({}));
      vi.stubGlobal("core", { info: vi.fn(), warning: vi.fn(), error: vi.fn(), debug: vi.fn() });
      vi.stubGlobal("github", { rest: { issues }, graphql });
      vi.stubGlobal("context", { repo: { owner: "github", repo: "gh-aw" }, payload: {} });

      const handler = await createCloseIssueHandler(compiledCloseConfig);
      const result = await handler({ issue_number: 100, body: "Superseded by the family tracker.", duplicate_of: 50 }, {});

      expect(result.success).toBe(eligible);
      if (eligible) {
        expect(issues.update).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({ issue_number: 100, state: "closed", state_reason: "duplicate" }));
        expect(issues.createComment).toHaveBeenCalledOnce();
        expect(graphql).toHaveBeenCalledExactlyOnceWith(expect.stringContaining("markAsDuplicate"), { duplicateId: "node_100", canonicalId: "node_50" });
      } else {
        expect(result.error).toContain(labels.length === 2 ? "doesn't start with" : "Missing required labels");
        expect(issues.update).not.toHaveBeenCalled();
        expect(issues.createComment).not.toHaveBeenCalled();
        expect(graphql).not.toHaveBeenCalled();
      }
    });

    it("cannot close a family duplicate even after the canonical update fails", async () => {
      const issues = {
        get: vi.fn(async () => ({
          data: { number: 100, title: "[container-image-scan] Node CVE burn-down", labels: [{ name: "cookie" }, { name: "security" }], state: "open" },
        })),
        update: vi.fn(),
        createComment: vi.fn(),
      };
      const graphql = vi.fn();
      vi.stubGlobal("core", { info: vi.fn(), warning: vi.fn(), error: vi.fn(), debug: vi.fn() });
      vi.stubGlobal("github", { rest: { issues }, graphql });
      vi.stubGlobal("context", { repo: { owner: "github", repo: "gh-aw" }, payload: {} });
      const update = vi.fn(async () => ({ success: false, error: "Canonical update rejected" }));
      const close = vi.fn(await createCloseIssueHandler(compiledCloseConfig));

      const result = await processMessages(
        new Map([
          ["update_issue", update],
          ["close_issue", close],
        ]),
        [
          { type: "update_issue", issue_number: 50, body: "Preserve unique unresolved findings." },
          { type: "close_issue", issue_number: 100, body: "Duplicate family tracker.", duplicate_of: 50 },
        ]
      );

      expect(update).toHaveBeenCalledOnce();
      expect(close).toHaveBeenCalledOnce();
      expect(result.results).toEqual([
        expect.objectContaining({ type: "update_issue", success: false, error: "Canonical update rejected" }),
        expect.objectContaining({ type: "close_issue", success: false, error: expect.stringContaining("doesn't start with") }),
      ]);
      expect(issues.update).not.toHaveBeenCalled();
      expect(issues.createComment).not.toHaveBeenCalled();
      expect(graphql).not.toHaveBeenCalled();
    });
  });

  it("keeps vulnerable committed evidence authoritative when a refreshed candidate is clean", () => {
    const directory = mkdtempSync(join(tmpdir(), "image-evidence-"));
    const finding = "ghcr.io/github/gh-aw-node@sha256:committed:1:1: warning: [High] CVE-2026-1234: pkg@1 (fix: 2)";
    const candidate = "syft scanned ghcr.io/github/gh-aw-node@sha256:candidate: no vulnerabilities";
    try {
      writeFileSync(
        join(directory, "gh-aw"),
        `#!/bin/bash
if [[ "$*" == "compile --force-refresh-container-pins" ]]; then
  touch "$GITHUB_WORKSPACE/refreshed"
  echo "Resolved candidate digest"
elif [[ -f "$GITHUB_WORKSPACE/refreshed" ]]; then
  echo "${candidate}"
else
  echo "${finding}"
fi
`,
        { mode: 0o700 }
      );
      const positions = scanSteps.map(name => source.indexOf(`  - name: ${name}\n`));
      expect(positions).toEqual([...positions].sort((a, b) => a - b));
      for (const name of scanSteps) {
        const result = spawnSync("bash", ["-c", stepScript(name).replaceAll("/tmp/gh-aw/agent/image-scan", directory)], {
          encoding: "utf8",
          env: { ...process.env, GITHUB_WORKSPACE: directory },
          timeout: 10000,
        });
        expect(result.error).toBeUndefined();
        expect(result.status, result.stdout + result.stderr).toBe(0);
        const compiledRun = lock.split(`      - name: ${name}\n`)[1].split("\n      - ")[0].split("        run: ")[1];
        const compiledScript = compiledRun.startsWith("|")
          ? compiledRun
              .split("\n")
              .slice(1)
              .join("\n")
              .replace(/^          /gm, "")
          : JSON.parse(compiledRun.split("\n")[0]);
        expect(compiledScript.trim()).toBe(stepScript(name).trim());
      }
      expect(readFileSync(join(directory, "compile-output.txt"), "utf8")).toBe(`${finding}\n`);
      expect(readFileSync(join(directory, "candidate-output.txt"), "utf8")).toContain(candidate);
      expect(readFileSync(join(directory, "candidate-output.txt"), "utf8")).not.toContain(finding);
      const result = spawnSync("bash", ["--noprofile", "--norc", "-e", "-o", "pipefail", "-c", gate.replaceAll(scanLog, join(directory, "compile-output.txt"))], {
        encoding: "utf8",
        timeout: 10000,
      });
      expect(result.error).toBeUndefined();
      expect(result.status, result.stdout + result.stderr).toBe(1);
      expect(result.stdout).toContain("High vulnerabilities with available fixes");
    } finally {
      rmSync(directory, { recursive: true, force: true });
    }
  });

  it.each([
    ["ghcr.io/github/gh-aw-node:1:1: error: [Critical] CVE-2026-4738: zlib@1.3.2-r1 (fix: 1.4-r0)", 1],
    ["ghcr.io/github/gh-aw-node:1:1: error: [High] CVE-2026-113351: libexpat@2.9.0-r0 (fix: 2.10.0-r0)", 1],
    ["ghcr.io/github/gh-aw-node:1:1: error: [Critical] CVE-2026-111497: brotli-libs@1.2.0-r1 (fix: 1.2.1-r0)", 1],
    ["ghcr.io/github/gh-aw-node:1:1: error: [High] CVE-2026-92392: libcurl@8.22.0-r0 (fix: 8.23.0-r0)", 1],
    ["ghcr.io/github/gh-aw-node@sha256:abc:1:1: warning: [High] CVE-2026-1234: pkg@1 (fix: 2)", 1],
    ["ghcr.io/github/gh-aw-node:latest:1:1: error: [Critical] CVE-2026-1234: pkg@1", 1],
    ["ghcr.io/github/gh-aw-node@sha256:abc:1:1: warning: [High] CVE-2026-1234: pkg@1", 0],
    ["ghcr.io/github/gh-aw-node@sha256:abc:1:1: warning: [Medium] CVE-2026-1234: pkg@1 (fix: 2)", 0],
    ["node:lts-alpine:1:1: warning: [High] CVE-2026-1234: pkg@1 (fix: 2)", 0],
    ["ghcr.io/github/gh-aw-mcpg:v1:1:1: error: [Critical] CVE-2026-1234: pkg@1 (fix: 2)", 0],
    ["ghcr.io/github/gh-aw-node-other:1:1:1: warning: [High] CVE-2026-1234: pkg@1 (fix: 2)", 0],
    ["ghcr.io/github/gh-aw-node@sha256:abc:1:1: error: license policy violation: pkg@1", 1],
  ])("enforces vendored gates for %s", (finding, status) => {
    const directory = mkdtempSync(join(tmpdir(), "image-gate-"));
    try {
      const fixture = join(directory, "compile-output.txt");
      writeFileSync(fixture, `${finding}\n`);
      const result = spawnSync("bash", ["--noprofile", "--norc", "-e", "-o", "pipefail", "-c", gate.replaceAll(scanLog, fixture)], { encoding: "utf8", timeout: 10000 });
      expect(result.error).toBeUndefined();
      expect(result.status, result.stdout + result.stderr).toBe(status);
    } finally {
      rmSync(directory, { recursive: true, force: true });
    }
  });

  it.each([
    ["clean vendored image with upstream Critical and license failures", [], 0, ""],
    ["unfixed vendored High and fixed Medium findings", ["warning: [High] CVE-2026-1111: openssl@1", "warning: [Medium] CVE-2026-2222: zlib@1 (fix: 2)"], 0, ""],
    ["fixable vendored High among mixed findings", ["warning: [High] CVE-2026-3333: libexpat@1 (fix: 2)"], 1, "High vulnerabilities with available fixes"],
    ["vendored Critical among mixed findings", ["error: [Critical] CVE-2026-4444: openssl@1"], 1, "Critical vulnerabilities"],
    ["vendored license failure among mixed findings", ["error: license policy violation: package@1"], 1, "License policy violations"],
  ])("gates realistic multi-image logs: %s", (_name, vendoredFindings, status, message) => {
    const directory = mkdtempSync(join(tmpdir(), "image-mixed-gate-"));
    try {
      const vendored = "ghcr.io/github/gh-aw-node@sha256:committed";
      const lines = [
        ...Array(10000).fill("Compilation progress without image findings.".repeat(2)),
        "Running syft on ghcr.io/github/gh-aw-mcpg:v1@sha256:upstream",
        "ghcr.io/github/gh-aw-mcpg:v1@sha256:upstream:1:1: error: [Critical] CVE-2026-5555: package@1 (fix: 2)",
        "node:lts-alpine@sha256:upstream:1:1: warning: [High] CVE-2026-6666: package@1 (fix: 2)",
        "ghcr.io/github/gh-aw-firewall/squid:v1@sha256:upstream:1:1: error: license policy violation: package@1",
        "ghcr.io/github/gh-aw-node-other:v1:1:1: error: [Critical] CVE-2026-7777: package@1",
        `Running grype on ${vendored}`,
        ...["Low", "Negligible", "Unknown"].map(severity => `${vendored}:1:1: info: [${severity}] CVE-2026-8888: package@1`),
        ...Array(10000).fill(`${vendored}:1:1: info: [Low] CVE-2026-9999: package@1`),
        `syft scanned ${vendored}`,
        ...vendoredFindings.map(finding => `${vendored}:1:1: ${finding}`),
      ];
      const fixture = join(directory, "compile-output.txt");
      const log = `${lines.join("\n")}\n`;
      expect(Buffer.byteLength(log)).toBeGreaterThan(500000);
      writeFileSync(fixture, log);
      const result = spawnSync("bash", ["--noprofile", "--norc", "-e", "-o", "pipefail", "-c", gate.replaceAll(scanLog, fixture)], { encoding: "utf8", timeout: 10000 });
      expect(result.error).toBeUndefined();
      expect(result.status, result.stdout + result.stderr).toBe(status);
      if (message) expect(result.stdout).toContain(message);
      else expect(result.stdout).not.toContain("::error::");
    } finally {
      rmSync(directory, { recursive: true, force: true });
    }
  });

  it("gates a late unterminated vendored Critical after earlier non-critical findings", () => {
    const directory = mkdtempSync(join(tmpdir(), "image-late-gate-"));
    try {
      const vendored = "ghcr.io/github/gh-aw-node@sha256:committed";
      const lines = [
        `${vendored}:1:1: warning: [High] CVE-2026-1111: openssl@1`,
        `${vendored}:1:1: warning: [Medium] CVE-2026-2222: zlib@1 (fix: 2)`,
        "ghcr.io/github/gh-aw-node-other:v1:1:1: error: [Critical] CVE-2026-7777: package@1",
        ...Array(20000).fill(`${vendored}:1:1: info: [Low] CVE-2026-9999: package@1 progress`),
        `${vendored}:1:1: error: [Critical] CVE-2026-4444: openssl@1`,
      ];
      const fixture = join(directory, "compile-output.txt");
      const log = lines.join("\n");
      expect(Buffer.byteLength(log)).toBeGreaterThan(500000);
      writeFileSync(fixture, log);
      const result = spawnSync("bash", ["--noprofile", "--norc", "-e", "-o", "pipefail", "-c", gate.replaceAll(scanLog, fixture)], { encoding: "utf8", timeout: 10000 });
      expect(result.error).toBeUndefined();
      expect(result.signal).toBeNull();
      expect(result.status, result.stdout + result.stderr).toBe(1);
      expect(result.stdout.match(/::error::/g)).toHaveLength(1);
      expect(result.stdout).toContain("Critical vulnerabilities");
    } finally {
      rmSync(directory, { recursive: true, force: true });
    }
  });

  it("documents paginated native reads and runs fixed indexes before the shell-disabled agent", () => {
    expect(source).toContain("Use native file inspection");
    expect(source).toContain("use `view_range` to read successive ranges from each\noriginal log through its end");
    expect(source).toContain("Read every finding, including lower severities,\nlicense results, and scanner errors");
    expect(source).toContain("Bash is disabled for the\nagent");
    expect(source).toContain("Do not retry with another unapproved command");
    expect(config.capabilities.bash).toBe(false);
    expect(config.explicitlyDisabledTools).toContain("bash");
    expect(config.permissions.allowedTools.some(tool => tool === "*" || tool === "bash" || tool.startsWith("shell"))).toBe(false);
    for (const file of ["compile-output.txt", "candidate-output.txt", "compile-markers.txt", "candidate-markers.txt", "compile-finding-counts.txt"]) {
      expect(onPermission({ kind: "read", path: join(scanLog, "..", file) })).toEqual({ kind: "approve-once" });
    }
    expect(onPermission({ kind: "shell", fullCommandText: indexScript }).kind).toBe("reject");
    const compiledIndex = lock.match(/- name: Index scan logs with fixed queries\n(?: {8,}.*\n)*? {8}run: (".+")/);
    expect(compiledIndex).not.toBeNull();
    expect(JSON.parse(compiledIndex[1]).trim()).toBe(indexScript.trim());
    expect(lock.indexOf("name: Index scan logs with fixed queries")).toBeLessThan(lock.indexOf("name: Execute GitHub Copilot CLI"));
  });

  it.each(["cd", "cut", "sed", "awk", "python", "python3", "jq", "grep", "cat", "wc", "sort", "uniq"])("keeps %s and unrestricted shell access denied", command => {
    expect(config.permissions.allowedTools).not.toContain("shell");
    expect(onPermission({ kind: "shell", fullCommandText: `${command} ${scanLog}` }).kind).toBe("reject");
  });

  it("indexes large committed and candidate logs without merging image tags or findings", () => {
    const directory = mkdtempSync(join(tmpdir(), "image-scan-"));
    try {
      const fixture = join(directory, "compile-output.txt");
      const image = "ghcr.io/example/image";
      const severities = ["Critical", "High", "Medium", "Low", "Negligible", "Unknown"];
      const findings = severities.map(severity => `${image}:v1:1:1: warning: [${severity}] CVE-2026-1234: package@1.0`);
      findings.push(findings[0], `${image}:v2:1:1: error: [Critical] CVE-2026-5678: package@2.0`);
      const lines = [
        ...Array(10000).fill("Compilation progress without image findings.".repeat(2)),
        `Running (grype) on ${image}:v1`,
        ...findings,
        `${image}:v1:1:1: error: license policy violation: package@1`,
        "Scanner error: registry unavailable",
        `syft scanned ${image}:v1`,
      ];
      const log = `${lines.join("\n")}\n`;
      expect(Buffer.byteLength(log)).toBeGreaterThan(500000);
      writeFileSync(fixture, log);
      const candidate = `Running (grype) on ${image}:candidate\n${image}:candidate:1:1: error: [Critical] CVE-2026-9999: package@3.0\nsyft scanned ${image}:candidate`;
      writeFileSync(join(directory, "candidate-output.txt"), candidate);

      const result = spawnSync("bash", ["--noprofile", "--norc", "-c", indexScript.replaceAll("/tmp/gh-aw/agent/image-scan", directory)], {
        encoding: "utf8",
        env: { PATH: process.env.PATH },
        timeout: 10000,
      });
      expect(result.error).toBeUndefined();
      expect(result.status, result.stdout + result.stderr).toBe(0);
      expect(readFileSync(join(directory, "compile-markers.txt"), "utf8")).toBe(`10001:Running (grype) on ${image}:v1\n${lines.length}:syft scanned ${image}:v1\n`);
      expect(readFileSync(join(directory, "candidate-markers.txt"), "utf8")).toBe(`1:Running (grype) on ${image}:candidate\n3:syft scanned ${image}:candidate\n`);
      const counts = Object.fromEntries(
        readFileSync(join(directory, "compile-finding-counts.txt"), "utf8")
          .trim()
          .split("\n")
          .map(line => {
            const [, count, finding] = line.match(/^\s*(\d+) (.+)$/);
            return [finding, Number(count)];
          })
      );
      expect(counts).toEqual({
        ...Object.fromEntries(severities.map(severity => [`${image}:v1:1:1: warning: [${severity}]`, severity === "Critical" ? 2 : 1])),
        [`${image}:v2:1:1: error: [Critical]`]: 1,
      });
      expect(readFileSync(fixture, "utf8")).toBe(log);
      expect(readFileSync(join(directory, "candidate-output.txt"), "utf8")).toBe(candidate);
    } finally {
      rmSync(directory, { recursive: true, force: true });
    }
  });

  it("records operational failures in every index when scan logs are missing", () => {
    const directory = mkdtempSync(join(tmpdir(), "image-missing-index-"));
    try {
      const result = spawnSync("bash", ["--noprofile", "--norc", "-c", indexScript.replaceAll("/tmp/gh-aw/agent/image-scan", directory)], {
        encoding: "utf8",
        timeout: 10000,
      });
      expect(result.error).toBeUndefined();
      expect(result.status, result.stdout + result.stderr).toBe(0);
      for (const [index, log] of [
        ["compile-markers.txt", "compile-output.txt"],
        ["candidate-markers.txt", "candidate-output.txt"],
        ["compile-finding-counts.txt", "compile-output.txt"],
      ]) {
        expect(readFileSync(join(directory, index), "utf8")).toBe(`ERROR: Scan output not found: ${join(directory, log)}\n`);
      }
    } finally {
      rmSync(directory, { recursive: true, force: true });
    }
  });
});
