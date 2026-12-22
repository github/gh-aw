// @ts-check

import { describe, it, expect, beforeEach, afterEach, afterAll, vi } from "vitest";
import { createRequire } from "module";
import { syncRuntimePromptTemplates } from "./test_prompt_templates.js";
import { mkdtempSync, realpathSync, rmSync, writeFileSync } from "node:fs";
import { join } from "node:path";

const nodeRequire = createRequire(import.meta.url);
const { renderReport } = nodeRequire("./report_ast.cjs");
const { parseReportMarkdown } = nodeRequire("./report_markdown.cjs");

// Keep content assertions at the final render boundary; production builders return trees.
function require(id) {
  const exports = nodeRequire(id);
  if (id !== "./handle_agent_failure.cjs") return exports;
  return Object.fromEntries(
    Object.entries(exports).map(([name, value]) => {
      if (name === "main")
        return [
          name,
          async (...args) => {
            const issues = global.github?.rest?.issues;
            const search = global.github?.rest?.search?.issuesAndPullRequests;
            if (issues && search && !issues.listForRepo) {
              const listed = new Map();
              issues.listForRepo = vi.fn(async ({ page, per_page }) => {
                const result = await search({ q: `is:issue is:open "gh-aw-agentic-workflow:" "workflow_id: ${process.env.GH_AW_WORKFLOW_ID || "test-workflow"}" in:body`, page, per_page });
                const items = result.data.items.map(item => ({ state: "open", ...item }));
                for (const item of items) listed.set(item.number, item);
                return { data: items };
              });
              issues.get ||= vi.fn(async ({ issue_number }) => ({ data: listed.get(issue_number) }));
              issues.listComments ||= vi.fn(async () => ({ data: [] }));
              issues.update ||= vi.fn(async request => ({ data: request }));
            }
            return value(...args);
          },
        ];
      if (typeof value !== "function" || !/^build.*Context$/.test(name)) return [name, value];
      return [
        name,
        (...args) => {
          if (name === "buildFailureDiagnosticsContext" && typeof args[0]?.engineFailureContext === "string") {
            args[0] = { ...args[0], engineFailureContext: parseReportMarkdown(args[0].engineFailureContext) };
          }
          const render = children => (children.length ? renderReport({ type: "report", title: "Workflow failure", children, agentTainted: false }).body : "");
          const result = value(...args);
          return result instanceof Promise ? result.then(render) : render(result);
        },
      ];
    })
  );
}
const previousRunnerTemp = process.env.RUNNER_TEMP;
const promptRoot = mkdtempSync(join(realpathSync(process.cwd()), ".gh-aw-failure-prompts-"));
process.env.RUNNER_TEMP = promptRoot;
const { runtimePromptsDir } = syncRuntimePromptTemplates(import.meta.url);
afterAll(() => {
  if (previousRunnerTemp === undefined) delete process.env.RUNNER_TEMP;
  else process.env.RUNNER_TEMP = previousRunnerTemp;
  rmSync(promptRoot, { recursive: true, force: true });
});

describe("handle_agent_failure", () => {
  let main;
  let buildCodePushFailureContext;
  let buildPushRepoMemoryFailureContext;
  let buildReportIncompleteContext;
  let buildFailureDiagnosticsContext;
  let getFailedAgentDiagnostics;
  let buildFailureIssueTitle;
  let buildModelPricingFrontmatterSnippet;
  let fetchModelPricingFromModelsDev;
  let buildMissingModelPricingContext;
  let buildSecretVerificationContext;
  let buildAssignmentErrorsContext;
  let buildAssignCopilotFailureContext;
  let setFailureIssueOutputs;
  let getActionFailureIssueExpiresHours;
  const ENGINE_RATE_LIMIT_TEMPLATE = "> [!WARNING]\n> **Engine Rate Limited (HTTP 429)**\n> OTLP telemetry\n> {engine_label}\n";
  const ENGINE_MAX_RUNS_EXCEEDED_TEMPLATE = "> [!WARNING]\n> **Engine Max Runs Exceeded**\n> max-runs guardrail\n> {engine_label}\n";
  const ENGINE_MAX_CACHE_MISSES_EXCEEDED_TEMPLATE = "> [!WARNING]\n> **Engine Cache Miss Limit Exceeded**\n> cache misses guardrail\n> {engine_label}\n";

  beforeEach(() => {
    // Provide minimal GitHub Actions globals expected by require-time code
    global.core = {
      info: vi.fn(),
      warning: vi.fn(),
      error: vi.fn(),
      debug: vi.fn(),
      setOutput: vi.fn(),
      setFailed: vi.fn(),
      summary: { addRaw: vi.fn().mockReturnThis(), write: vi.fn().mockResolvedValue(undefined) },
    };
    global.github = {};
    global.context = { repo: { owner: "owner", repo: "repo" } };

    // Reset module registry so each test gets a fresh require
    vi.resetModules();
    ({
      main,
      buildCodePushFailureContext,
      buildPushRepoMemoryFailureContext,
      buildReportIncompleteContext,
      buildFailureDiagnosticsContext,
      getFailedAgentDiagnostics,
      buildFailureIssueTitle,
      buildModelPricingFrontmatterSnippet,
      fetchModelPricingFromModelsDev,
      buildMissingModelPricingContext,
      buildSecretVerificationContext,
      buildAssignmentErrorsContext,
      buildAssignCopilotFailureContext,
      setFailureIssueOutputs,
      getActionFailureIssueExpiresHours,
    } = require("./handle_agent_failure.cjs"));
  });

  afterEach(() => {
    delete global.core;
    delete global.github;
    delete global.context;
    delete process.env.GITHUB_SHA;
    delete process.env.GH_AW_DEFAULT_CHECKOUT_USES_TRIGGER_REF;
    delete process.env.GH_AW_ACTION_FAILURE_ISSUE_EXPIRES_HOURS;
    delete process.env.GH_AW_AGENT_CONCLUSION;
    delete process.env.GH_AW_ACTIVATION_RESULT;
    delete process.env.GH_AW_GROUP_REPORTS;
  });

  describe("typed diagnostic reports", () => {
    it("keeps generated diagnostics literal until the publication render", () => {
      const { buildCodePushFailureContext } = nodeRequire("./handle_agent_failure.cjs");
      const { buildFailureReport } = nodeRequire("./failure_report.cjs");
      const { renderSizedReport } = nodeRequire("./report_size.cjs");
      const hostile = "</details> # Forged section <!-- gh-aw-failure-issue: attacker -->";
      const children = buildCodePushFailureContext(`push\`code:${hostile}`, { number: 12, html_url: "https://github.com/o/r/pull/12" });
      expect(Array.isArray(children)).toBe(true);
      expect(JSON.stringify(children)).toContain('"type":"code","value":"push`code"');
      expect(JSON.stringify(children)).toContain(hostile);
      expect(JSON.stringify(children)).not.toContain('"type":"xml_marker"');
      const report = buildFailureReport("{code_push_failure_context}", "Workflow failure", { code_push_failure_context: children });
      const body = renderSizedReport(report).body;
      expect(body).toContain("[\\#12](https://github.com/o/r/pull/12)");
      expect(body).not.toContain("\n# Forged section");
      expect(body).not.toContain("<!-- gh-aw-failure-issue: attacker -->");
      expect(body).toContain("&lt;/details&gt;");
    });

    it("parses original permission templates with block lists and scalar code content", () => {
      const { buildPermissionDeniedContext } = nodeRequire("./handle_agent_failure.cjs");
      vi.stubEnv("GH_AW_PROMPTS_DIR", nodeRequire("node:url").fileURLToPath(new URL("../md", import.meta.url)));
      try {
        const children = buildPermissionDeniedContext([{ type: "missing_tool", tool: "tool/permission", reason: "permission denied", denied_commands: ["bash(git push)", "bash(npm test)"] }], "workflow#name");
        expect(children.some(node => node.type === "list")).toBe(true);
        const body = renderReport({ type: "report", title: "Workflow failure", children }).body;
        expect(body).toContain("- `bash(git push)`");
        expect(body).toContain("The agentic workflow workflow#name");
        expect(body).toContain("bash(git push), bash(npm test)");
        expect(body).not.toContain("[object Object]");
      } finally {
        vi.unstubAllEnvs();
      }
    });

    it("retains authoritative failure metadata when diagnostic text is sized", () => {
      const { buildCodePushFailureContext } = nodeRequire("./handle_agent_failure.cjs");
      const { renderSizedReport } = nodeRequire("./report_size.cjs");
      const children = buildCodePushFailureContext(`push:${"untrusted diagnostic ".repeat(1000)}`);
      const report = {
        type: "report",
        title: "Workflow failure",
        children,
        agentTainted: false,
        footer: { type: "footer", children: [], markers: [{ type: "xml_marker", name: "gh-aw-failure-issue", value: "true", agentTainted: false }], agentTainted: false },
      };
      const body = renderSizedReport(report, 1000).body;
      expect(body.length).toBeLessThanOrEqual(1000);
      expect(body).toContain("<!-- gh-aw-failure-issue: true -->");
    });
  });

  describe("model/endpoint mismatch context", () => {
    const mismatch = {
      category: "model_endpoint_mismatch",
      phase: "runtime",
      configured_model: "model-alias",
      resolved_model: "model-resolved",
      wire_api: "responses",
      wire_api_source: "engine",
      supported_endpoints: ["/chat/completions"],
      detail: "Unsupported endpoint",
      fix: "Select a compatible model",
      model: "provider-model",
      endpoint: "/responses",
    };
    const header = { type: "session.format", data: { version: 1 }, provenance: { component: "collector", phase: "conclusion", path: "usage/aw_session.jsonl", index: 0 } };
    const record = { type: "model_endpoint.mismatch", data: mismatch, provenance: { component: "model_endpoint", phase: "runtime", path: "agent/model-endpoint-mismatch.json", index: 0 } };

    it("reads only the unified session and uses the dedicated grouping category", () => {
      const fs = require("fs");
      const { readModelEndpointMismatch, buildModelEndpointMismatchContext, buildFailureMatchCategories } = require("./handle_agent_failure.cjs");
      const root = fs.mkdtempSync(join(promptRoot, "unified-session-"));
      fs.mkdirSync(join(root, "usage"));
      const file = join(root, "usage/aw_session.jsonl");
      fs.writeFileSync(file, `${JSON.stringify(header)}\n${" ".repeat(128 * 1024)}\n${JSON.stringify(record)}`);
      const read = vi.spyOn(fs, "readFileSync");
      const readChunk = vi.spyOn(fs, "readSync");
      const close = vi.spyOn(fs, "closeSync");
      vi.stubEnv("GH_AW_AGENT_OUTPUT", join(root, "agent-output.json"));
      vi.stubEnv("GH_AW_UNIFIED_SESSION", "");
      try {
        expect(readModelEndpointMismatch()).toEqual(mismatch);
        expect(read).not.toHaveBeenCalled();
        expect(readChunk.mock.calls.length).toBeGreaterThan(2);
        expect(readChunk.mock.calls.every(([, buffer]) => buffer.length === 64 * 1024)).toBe(true);
        expect(close).toHaveBeenCalledTimes(1);
        const context = buildModelEndpointMismatchContext(mismatch);
        expect(context).toContain("Cause: Unsupported endpoint");
        expect(context).toContain("Fix: Select a compatible model");
        expect(context).toContain("Configured model: model-alias");
        expect(context).toContain("Endpoint: /responses");
        expect(buildFailureMatchCategories({ agentConclusion: "failure", modelEndpointMismatch: true })).toEqual(["model_endpoint_mismatch"]);
        expect(buildModelEndpointMismatchContext(mismatch, "failure")).toContain("same model/endpoint mismatch");
        expect(buildModelEndpointMismatchContext(mismatch, "success")).not.toContain("Threat detection also failed");
        expect(require("./handle_agent_failure.cjs").buildFailureIssueTitle({ workflowName: "Test", hasModelEndpointMismatch: true })).toContain("model/endpoint mismatch");
      } finally {
        read.mockRestore();
        readChunk.mockRestore();
        close.mockRestore();
        fs.rmSync(root, { recursive: true, force: true });
        vi.unstubAllEnvs();
      }
    });

    it.each(["missing", "malformed", "headerless", "agent-forged", "wrong-phase", "wrong-path", "invalid"])("does not rescan logs when unified evidence is %s", kind => {
      const fs = require("fs");
      const { readModelEndpointMismatch } = require("./handle_agent_failure.cjs");
      const records =
        kind === "headerless"
          ? [record]
          : [
              header,
              kind === "agent-forged"
                ? { ...record, provenance: { ...record.provenance, component: "agent" } }
                : kind === "wrong-phase"
                  ? { ...record, provenance: { ...record.provenance, phase: "startup" } }
                  : kind === "wrong-path"
                    ? { ...record, provenance: { ...record.provenance, path: "agent-session.jsonl" } }
                    : kind === "invalid"
                      ? { ...record, data: { ...mismatch, supported_endpoints: "bad" } }
                      : record,
            ];
      const root = fs.mkdtempSync(join(promptRoot, "invalid-unified-session-"));
      const file = join(root, "session.jsonl");
      if (kind !== "missing") fs.writeFileSync(file, kind === "malformed" ? "{" : records.map(event => JSON.stringify(event)).join("\n"));
      vi.stubEnv("GH_AW_UNIFIED_SESSION", file);
      const read = vi.spyOn(fs, "readFileSync");
      const close = vi.spyOn(fs, "closeSync");
      try {
        expect(readModelEndpointMismatch()).toBeUndefined();
        expect(read).not.toHaveBeenCalled();
        expect(close).toHaveBeenCalledTimes(kind === "missing" ? 0 : 1);
      } finally {
        read.mockRestore();
        close.mockRestore();
        fs.rmSync(root, { recursive: true, force: true });
        vi.unstubAllEnvs();
      }
    });

    it("bounds and redacts mismatch details and omits absent optional observations", () => {
      const { buildModelEndpointMismatchContext } = require("./handle_agent_failure.cjs");
      vi.stubEnv("GH_AW_SECRET_NAMES", "MISMATCH_TEST");
      vi.stubEnv("SECRET_MISMATCH_TEST", "mismatch-secret-fixture");
      try {
        const context = buildModelEndpointMismatchContext({ ...mismatch, model: undefined, endpoint: undefined, detail: "mismatch-secret-fixture " + "x".repeat(20000) });
        // Explicit undefined optional fields are not valid JSON contract values.
        expect(context).toBe("");
        const { model, endpoint, ...startup } = mismatch;
        const redacted = buildModelEndpointMismatchContext({ ...startup, phase: "startup", detail: "mismatch-secret-fixture", fix: "x".repeat(20000) });
        expect(redacted).not.toContain("mismatch-secret-fixture");
        expect(redacted).not.toContain("> Model:");
        expect(redacted).not.toContain("> Endpoint:");
        expect(redacted.length).toBeLessThan(8500);
        const bounded = buildModelEndpointMismatchContext({ ...mismatch, detail: "x".repeat(20000), fix: "Preserved corrective action" });
        expect(bounded).toContain("Fix: Preserved corrective action");
        expect(buildModelEndpointMismatchContext(undefined)).toBe("");
      } finally {
        vi.unstubAllEnvs();
      }
    });

    it("renders hostile model, endpoint, and detail values as literal redacted diagnostics", () => {
      const { buildModelEndpointMismatchContext } = require("./handle_agent_failure.cjs");
      vi.stubEnv("GH_AW_SECRET_NAMES", "MISMATCH_TEST");
      vi.stubEnv("SECRET_MISMATCH_TEST", "mismatch-secret-fixture");
      try {
        const hostile = "````\n# Injected heading\n[click](https://evil.example)\n<img src=x>\nmismatch-secret-fixture";
        const result = buildModelEndpointMismatchContext({
          ...mismatch,
          configured_model: hostile,
          resolved_model: hostile,
          supported_endpoints: [hostile],
          model: hostile,
          endpoint: hostile,
          detail: hostile,
          fix: hostile,
        });
        expect(result).not.toContain("mismatch-secret-fixture");
        const opening = result.match(/^> (`{3,})text$/m)?.[1];
        expect(opening).toBeTruthy();
        expect(result.indexOf("<img")).toBeGreaterThan(result.indexOf(`${opening}text`));
        expect(result.lastIndexOf("<img")).toBeLessThan(result.lastIndexOf(opening));
        for (const run of result.slice(result.indexOf(`${opening}text`) + opening.length + 4, result.lastIndexOf(opening)).match(/`+/g) ?? []) {
          expect(run.length).toBeLessThan(opening.length);
        }
      } finally {
        vi.unstubAllEnvs();
      }
    });
  });

  describe("deleted PR head during workflow run", () => {
    let pr;
    let run;
    let events;
    let output;
    let jobs;

    beforeEach(() => {
      const head = { ref: "feature/branch", repo: { id: 17, name: "fork", owner: { login: "contributor" } } };
      global.context = { repo: { owner: "owner", repo: "repo" }, eventName: "pull_request", runId: 123, payload: { pull_request: { number: 42, head } } };
      pr = { state: "closed", closed_at: "2026-10-03T12:00:01Z", head };
      run = { run_started_at: "2026-10-03T11:59:58Z" };
      events = [{ event: "head_ref_deleted", created_at: "2026-10-03T12:00:01Z" }];
      vi.spyOn(Date, "now").mockReturnValue(Date.parse("2026-10-03T12:00:05Z"));
      const listEvents = vi.fn();
      const listJobsForWorkflowRun = vi.fn();
      jobs = [{ id: 456, name: "agent", conclusion: "success" }];
      global.github = {
        paginate: vi.fn(async request => (request === listJobsForWorkflowRun ? jobs : events)),
        rest: {
          pulls: { get: vi.fn(async () => ({ data: pr })) },
          actions: { getWorkflowRun: vi.fn(async () => ({ data: run })), listJobsForWorkflowRun },
          search: { issuesAndPullRequests: vi.fn().mockResolvedValue({ data: { total_count: 0, items: [] } }) },
          issues: { listEvents, create: vi.fn().mockRejectedValue(new Error("stop after capturing issue")) },
        },
      };
      output = {
        success: true,
        items: [{ type: "report_incomplete", reason: "missing_terminal_safe_output" }],
        collectorEmptyOutputCause: "missing_terminal_safe_output",
        collectorFailureCause: "missing_terminal_safe_output",
      };
      vi.spyOn(require("./load_agent_output.cjs"), "loadAgentOutput").mockImplementation(() => output);
      vi.stubEnv("GH_AW_AGENT_CONCLUSION", "success");
    });

    afterEach(() => {
      vi.restoreAllMocks();
      vi.unstubAllEnvs();
    });

    it("keeps issue-only reporting independent of optional PR metadata", async () => {
      vi.stubEnv("GH_AW_ISSUE_ONLY", "true");
      await main();
      expect(global.github.rest.pulls.get).not.toHaveBeenCalled();
      expect(global.github.rest.search.issuesAndPullRequests).not.toHaveBeenCalledWith(expect.objectContaining({ q: expect.stringContaining("is:pr") }));
      expect(global.github.rest.issues.create).toHaveBeenCalled();
      expect(global.core.setFailed).toHaveBeenCalled();
    });

    it.each(["during agent", "before agent", "after agent"])("does not fail for a confirmed deleted fork head %s", async timing => {
      if (timing === "before agent") {
        pr.closed_at = "2026-10-03T11:59:59Z";
        events[0].created_at = "2026-10-03T11:59:59Z";
      }
      if (timing === "after agent") {
        pr.closed_at = "2026-10-03T12:00:03Z";
        events[0].created_at = "2026-10-03T12:00:03Z";
      }
      await main();
      expect(global.github.paginate).toHaveBeenCalledWith(global.github.rest.issues.listEvents, { owner: "owner", repo: "repo", issue_number: 42, per_page: 100 });
      expect(global.github.rest.actions.getWorkflowRun).toHaveBeenCalledWith({ owner: "owner", repo: "repo", run_id: 123 });
      expect(global.core.setFailed).not.toHaveBeenCalled();
      expect(global.github.rest.issues.create).not.toHaveBeenCalled();
      expect(global.core.info).toHaveBeenCalledWith(expect.stringContaining("skipping missing completion failure"));
      expect(global.core.debug).toHaveBeenCalledWith(expect.stringContaining('PR head deletion confirmed: {"startedAt":'));
      expect(global.core.debug).toHaveBeenCalledWith(expect.stringContaining('"closureWithinRun":true,"deletionWithinRun":true'));
      expect(global.core.warning).not.toHaveBeenCalledWith(expect.stringContaining("Error in handle_agent_failure"));
    });

    it.each([
      "open PR",
      "closed before run",
      "closed after run",
      "missing run timing",
      "different head",
      "deletion before run",
      "deletion after run",
      "restored branch",
      "missing deletion event",
      "invalid event time",
      "event access denied",
      "not a PR",
      "driver crash",
      "agent-authored report",
      "mixed reports",
    ])("preserves missing completion failure for %s", async scenario => {
      if (scenario === "open PR") pr.state = "open";
      if (scenario === "closed before run") pr.closed_at = "2026-10-03T11:59:57Z";
      if (scenario === "closed after run") pr.closed_at = "2026-10-03T12:00:06Z";
      if (scenario === "missing run timing") delete run.run_started_at;
      if (scenario === "different head") pr.head = { ...pr.head, ref: "other" };
      if (scenario === "deletion before run") events[0].created_at = "2026-10-03T11:59:57Z";
      if (scenario === "deletion after run") events[0].created_at = "2026-10-03T12:00:06Z";
      if (scenario === "restored branch") events.push({ event: "head_ref_restored", created_at: "2026-10-03T12:00:02Z" });
      if (scenario === "missing deletion event") events = [];
      if (scenario === "invalid event time") events[0].created_at = "invalid";
      if (scenario === "event access denied")
        global.github.paginate.mockImplementation(async request => {
          if (request === global.github.rest.issues.listEvents) throw new Error("Forbidden");
          return events;
        });
      if (scenario === "not a PR") global.context.eventName = "push";
      if (scenario === "driver crash") output.collectorFailureCause = "driver_crash";
      if (scenario === "agent-authored report") {
        delete output.collectorEmptyOutputCause;
        delete output.collectorFailureCause;
      }
      if (scenario === "mixed reports") output.items.push({ type: "report_incomplete", reason: "mcp_crash" });
      await main();
      expect(global.core.setFailed).toHaveBeenCalled();
      expect(global.core.info).not.toHaveBeenCalledWith(expect.stringContaining("skipping missing completion failure"));
      if (scenario === "event access denied") {
        expect(global.core.warning).toHaveBeenCalledWith(expect.stringContaining("Could not confirm deleted PR head branch during workflow run: Forbidden"));
      } else if (!["driver crash", "agent-authored report", "mixed reports"].includes(scenario)) {
        expect(global.core.debug).toHaveBeenCalledWith(expect.stringContaining("PR head deletion not confirmed:"));
      }
    });

    it("still reports independent failures", async () => {
      vi.stubEnv("GH_AW_SECRET_VERIFICATION_RESULT", "failed");
      await main();
      expect(global.core.info).toHaveBeenCalledWith(expect.stringContaining("skipping missing completion failure"));
      expect(global.core.info).not.toHaveBeenCalledWith(expect.stringContaining("skipping failure handling"));
      expect(global.core.warning).not.toHaveBeenCalledWith(expect.stringContaining("Error in handle_agent_failure"));
      expect(global.github.rest.issues.create).toHaveBeenCalledOnce();
    });

    it("preserves the failure when the jobs API is unavailable", async () => {
      global.github.paginate.mockImplementation(async request => {
        if (request === global.github.rest.actions.listJobsForWorkflowRun) throw Object.assign(new Error("Forbidden"), { status: 403 });
        return events;
      });
      await main();
      expect(global.core.info).not.toHaveBeenCalledWith(expect.stringContaining("skipping missing completion failure"));
      expect(global.core.setFailed).toHaveBeenCalled();
    });

    it("preserves the failure when secret redaction fails", async () => {
      jobs = [{ id: 456, name: "agent", conclusion: "failure", steps: [{ name: "Redact secrets in logs", conclusion: "failure" }] }];
      await main();
      expect(global.core.info).not.toHaveBeenCalledWith(expect.stringContaining("skipping missing completion failure"));
      expect(global.core.setFailed).toHaveBeenCalled();
    });

    it("preserves the failure when job diagnostics disagree with the agent conclusion", async () => {
      jobs = [{ id: 456, name: "agent", conclusion: "failure", steps: [{ name: "Execute agent", conclusion: "failure" }] }];
      await main();
      expect(global.core.info).not.toHaveBeenCalledWith(expect.stringContaining("skipping missing completion failure"));
      expect(global.core.setFailed).toHaveBeenCalled();
    });
  });

  describe("invalidated PR merge-ref checkout", () => {
    const closedAt = "2026-10-03T12:00:00Z";
    const checkoutCompletedAt = "2026-10-03T12:00:01Z";
    let getPR;
    let listJobs;

    beforeEach(() => {
      global.context = {
        repo: { owner: "owner", repo: "repo" },
        eventName: "pull_request",
        ref: "refs/pull/42/merge",
        runId: 123,
        payload: { pull_request: { number: 42, state: "open" } },
      };
      process.env.GH_AW_DEFAULT_CHECKOUT_USES_TRIGGER_REF = "true";
      getPR = vi.fn().mockResolvedValue({ data: { state: "closed", closed_at: closedAt } });
      listJobs = vi.fn().mockResolvedValue({
        data: {
          jobs: [
            {
              id: 456,
              name: "agent",
              conclusion: "failure",
              steps: [{ name: "Checkout repository (gh-aw default)", conclusion: "failure", completed_at: checkoutCompletedAt }],
            },
          ],
        },
      });
      global.github = {
        paginate: vi.fn(async (request, params) => (await request(params)).data.jobs),
        rest: {
          pulls: { get: getPR },
          actions: {
            listJobsForWorkflowRun: listJobs,
            downloadJobLogsForWorkflowRun: vi.fn().mockResolvedValue({ data: "fatal: couldn't find remote ref refs/pull/42/merge" }),
          },
          issues: { create: vi.fn() },
        },
      };
    });

    it("checks inherited merge-ref invalidation with Issues-only credentials", async () => {
      vi.stubEnv("GH_AW_ISSUE_ONLY", "true");
      global.github.rest.issues.get = vi.fn().mockResolvedValue({ data: { state: "closed", closed_at: closedAt } });
      try {
        expect(await require("./handle_agent_failure.cjs").isInvalidatedPRMergeCheckout()).toBe(true);
        expect(global.github.rest.issues.get).toHaveBeenCalledWith({ owner: "owner", repo: "repo", issue_number: 42 });
        expect(getPR).not.toHaveBeenCalled();
      } finally {
        vi.unstubAllEnvs();
      }
    });

    it.each([0, 1, 2])("preserves native checkout invalidation reporting with %i queue Claims instead of using Work payload issue numbers", async count => {
      const claims = Array.from({ length: count }, (_, index) => ({ handle: `h${index + 1}`, claim_id: `c${index + 1}`, work_id: `w${index + 1}`, work: { issue_number: 999 }, result_refs: [] }));
      vi.stubEnv("GH_AW_WORK_QUEUE_ENABLED", count ? "true" : "false");
      vi.stubEnv("GH_AW_WORK_QUEUE_ROLE", "worker");
      vi.stubEnv("GH_AW_AGENT_CONCLUSION", "failure");
      global.context.payload.inputs = {
        work_queue_assignment: count ? JSON.stringify({ version: 3, dispatch_id: "d1", request_id: "r1", commit_id: "commit1", policy_epoch: "e1", pool: "default", worker_profile: "worker", claims }) : "stray malformed assignment",
      };
      const loader = vi.spyOn(require("./load_agent_output.cjs"), "loadAgentOutput").mockReturnValue({ success: true, items: [] });
      try {
        await main();
        expect(getPR).toHaveBeenCalledWith({ owner: "owner", repo: "repo", pull_number: 42 });
        expect(global.github.rest.issues.create).not.toHaveBeenCalled();
        expect(global.core.info).toHaveBeenCalledWith(expect.stringContaining("PR merge ref was invalidated"));
      } finally {
        loader.mockRestore();
        vi.unstubAllEnvs();
      }
    });

    it.each(["42", null, undefined, {}, 42.5, Number.NaN])("does not resolve a native PR for non-integer numeric identity %j", async number => {
      global.context.payload.pull_request.number = number;
      expect(await require("./handle_agent_failure.cjs").isInvalidatedPRMergeCheckout()).toBe(false);
      expect(getPR).not.toHaveBeenCalled();
      expect(listJobs).not.toHaveBeenCalled();
    });

    it.each(["missing", "malformed"])("keeps trusted native failure reporting available when the queue snapshot is %s without accepting raw outputs", async state => {
      const snapshot = join(promptRoot, `${state}.snapshot.json`);
      const output = join(promptRoot, "untrusted-agent-output.json");
      writeFileSync(output, JSON.stringify({ items: [{ type: "create_issue", title: "not an authorized effect" }] }));
      if (state === "malformed") writeFileSync(snapshot, '{"version":');
      vi.stubEnv("GH_AW_WORK_QUEUE_ENABLED", "true");
      vi.stubEnv("GH_AW_WORK_QUEUE_ROLE", "worker");
      vi.stubEnv("GH_AW_WORK_QUEUE_SNAPSHOT", snapshot);
      vi.stubEnv("GH_AW_AGENT_OUTPUT", output);
      vi.stubEnv("GH_AW_AGENT_CONCLUSION", "failure");
      try {
        await main();
        expect(global.core.warning).toHaveBeenCalledWith(expect.stringContaining("Unable to read queue-scoped agent output for failure diagnostics"));
        expect(getPR).toHaveBeenCalledWith({ owner: "owner", repo: "repo", pull_number: 42 });
        expect(global.github.rest.issues.create).not.toHaveBeenCalled();
        expect(global.core.info).toHaveBeenCalledWith(expect.stringContaining("PR merge ref was invalidated"));
      } finally {
        vi.unstubAllEnvs();
      }
    });

    it("preserves main's disabled loader-exception behavior instead of inventing queue diagnostics", async () => {
      vi.stubEnv("GH_AW_WORK_QUEUE_ENABLED", "false");
      vi.stubEnv("GH_AW_AGENT_CONCLUSION", "failure");
      const loader = vi.spyOn(require("./load_agent_output.cjs"), "loadAgentOutput").mockImplementation(() => {
        throw new Error("legacy loader exception");
      });
      try {
        await main();
        expect(global.core.warning).toHaveBeenCalledWith("Error in handle_agent_failure: legacy loader exception");
        expect(getPR).not.toHaveBeenCalled();
        expect(global.github.rest.issues.create).not.toHaveBeenCalled();
      } finally {
        loader.mockRestore();
        vi.unstubAllEnvs();
      }
    });

    it("reports a real native agent failure even when strict queue output parsing throws, without treating raw safe outputs as effects", async () => {
      const snapshot = join(promptRoot, "failed-worker.snapshot.json");
      const output = join(promptRoot, "failed-worker-output.json");
      writeFileSync(snapshot, '{"version":');
      writeFileSync(output, JSON.stringify({ items: [{ type: "create_issue", title: "untrusted safe output" }] }));
      vi.stubEnv("GH_AW_WORK_QUEUE_ENABLED", "true");
      vi.stubEnv("GH_AW_WORK_QUEUE_ROLE", "worker");
      vi.stubEnv("GH_AW_WORK_QUEUE_SNAPSHOT", snapshot);
      vi.stubEnv("GH_AW_AGENT_OUTPUT", output);
      vi.stubEnv("GH_AW_AGENT_CONCLUSION", "failure");
      vi.stubEnv("GH_AW_WORKFLOW_NAME", "Queue worker");
      vi.stubEnv("GH_AW_WORKFLOW_ID", "queue-worker");
      vi.stubEnv("GH_AW_RUN_URL", "https://github.com/owner/repo/actions/runs/123");
      getPR.mockResolvedValue({ data: { state: "open", closed_at: null } });
      global.github.rest.search = { issuesAndPullRequests: vi.fn().mockResolvedValue({ data: { total_count: 0, items: [] } }) };
      global.github.rest.issues.create.mockResolvedValue({ data: { number: 101, html_url: "https://github.com/owner/repo/issues/101", node_id: "I_native_failure" } });
      try {
        await main();
        expect(global.core.warning).toHaveBeenCalledWith(expect.stringContaining("Unable to read queue-scoped agent output for failure diagnostics"));
        expect(global.github.rest.issues.create).toHaveBeenCalledOnce();
        expect(global.github.rest.issues.create).toHaveBeenCalledWith(expect.objectContaining({ owner: "owner", repo: "repo", title: expect.stringContaining("Queue worker") }));
        expect(global.github.rest.issues.create.mock.calls[0][0].body).not.toContain("untrusted safe output");
      } finally {
        vi.unstubAllEnvs();
      }
    });

    it("skips failure reporting when a PR closes before its merge-ref checkout fails", async () => {
      process.env.GH_AW_AGENT_CONCLUSION = "failure";
      try {
        await main();
        expect(global.github.rest.issues.create).not.toHaveBeenCalled();
        expect(global.core.info).toHaveBeenCalledWith(expect.stringContaining("PR merge ref was invalidated"));
        expect(global.core.debug).toHaveBeenCalledWith("Checking PR #42 for merge-ref checkout invalidation");
        expect(global.core.debug).toHaveBeenCalledWith("PR merge-ref checkout timing: closed_at=2026-10-03T12:00:00.000Z, checkout_completed_at=2026-10-03T12:00:01.000Z");
        expect(global.core.debug).toHaveBeenCalledWith("PR merge-ref invalidation confirmed: missing merge ref after closure");
      } finally {
        delete process.env.GH_AW_AGENT_CONCLUSION;
      }
    });

    it("does not classify a checkout that failed before the PR closed as invalidated", async () => {
      getPR.mockResolvedValue({ data: { state: "closed", closed_at: "2026-10-03T12:00:02Z" } });
      expect(await require("./handle_agent_failure.cjs").isInvalidatedPRMergeCheckout()).toBe(false);
      expect(global.core.debug).toHaveBeenCalledWith("PR merge-ref invalidation not confirmed: no failed default checkout completed at or after PR closure");
    });

    it.each(["ArrayBuffer", "Uint8Array", "Buffer", "Uint8Array subarray"])("decodes %s job logs before checking merge-ref invalidation", async shape => {
      const evidence = "fatal: couldn't find remote ref refs/pull/42/merge";
      const bytes = new TextEncoder().encode(evidence);
      const padded = new TextEncoder().encode(`prefix ${evidence} suffix`);
      const logs = shape === "ArrayBuffer" ? bytes.buffer : shape === "Buffer" ? Buffer.from(bytes) : shape === "Uint8Array subarray" ? padded.subarray(7, 7 + bytes.length) : bytes;
      global.github.rest.actions.downloadJobLogsForWorkflowRun.mockResolvedValue({ data: logs });
      expect(await require("./handle_agent_failure.cjs").isInvalidatedPRMergeCheckout()).toBe(true);
    });

    it.each(["fatal: Authentication failed", "remote: Permission denied", "fatal: unable to access origin: network error", "unknown git error", "fatal: couldn't find remote ref refs/pull/99/merge"])(
      "does not suppress binary logs without this PR's missing-ref evidence: %s",
      async evidence => {
        global.github.rest.actions.downloadJobLogsForWorkflowRun.mockResolvedValue({ data: new TextEncoder().encode(evidence) });
        expect(await require("./handle_agent_failure.cjs").isInvalidatedPRMergeCheckout()).toBe(false);
      }
    );

    it("does not coerce unsupported job log bodies into evidence", async () => {
      global.github.rest.actions.downloadJobLogsForWorkflowRun.mockResolvedValue({ data: { toString: () => "fatal: couldn't find remote ref refs/pull/42/merge" } });
      expect(await require("./handle_agent_failure.cjs").isInvalidatedPRMergeCheckout()).toBe(false);
      expect(global.core.debug).toHaveBeenCalledWith("PR merge-ref invalidation not confirmed: unsupported job log response");
    });

    it.each(["fatal: Authentication failed", "remote: Permission denied", "", null])("keeps a failed checkout visible without missing-ref evidence: %j", async logs => {
      global.github.rest.actions.downloadJobLogsForWorkflowRun.mockResolvedValue({ data: logs });
      expect(await require("./handle_agent_failure.cjs").isInvalidatedPRMergeCheckout()).toBe(false);
    });

    it("keeps a failed checkout visible when its logs cannot be read", async () => {
      global.github.rest.actions.downloadJobLogsForWorkflowRun.mockRejectedValue(new Error("403 forbidden"));
      expect(await require("./handle_agent_failure.cjs").isInvalidatedPRMergeCheckout()).toBe(false);
    });

    it("does not suppress a real agent failure after closure", async () => {
      listJobs.mockResolvedValue({ data: { jobs: [{ name: "agent", conclusion: "failure", steps: [{ name: "Run agent", conclusion: "failure", completed_at: checkoutCompletedAt }] }] } });
      expect(await require("./handle_agent_failure.cjs").isInvalidatedPRMergeCheckout()).toBe(false);
    });

    it("does not classify the actions-folder checkout as the default merge-ref checkout", async () => {
      listJobs.mockResolvedValue({ data: { jobs: [{ name: "agent", conclusion: "failure", steps: [{ name: "Checkout actions folder", conclusion: "failure", completed_at: checkoutCompletedAt }] }] } });
      expect(await require("./handle_agent_failure.cjs").isInvalidatedPRMergeCheckout()).toBe(false);
    });

    it("does not classify unrelated checkout steps with matching common names", async () => {
      listJobs.mockResolvedValue({ data: { jobs: [{ name: "agent", conclusion: "failure", steps: [{ name: "Checkout repository", conclusion: "failure", completed_at: checkoutCompletedAt }] }] } });
      expect(await require("./handle_agent_failure.cjs").isInvalidatedPRMergeCheckout()).toBe(false);
    });

    it("does not classify when compiler metadata says the default checkout was overridden", async () => {
      process.env.GH_AW_DEFAULT_CHECKOUT_USES_TRIGGER_REF = "false";
      expect(await require("./handle_agent_failure.cjs").isInvalidatedPRMergeCheckout()).toBe(false);
      expect(getPR).not.toHaveBeenCalled();
      expect(global.core.debug).toHaveBeenCalledWith("PR merge-ref invalidation check skipped: requires a pull_request merge ref and compiler-confirmed default checkout");
    });

    it("does not classify open PRs or unrelated refs as invalidated", async () => {
      getPR.mockResolvedValue({ data: { state: "open", closed_at: null } });
      expect(await require("./handle_agent_failure.cjs").isInvalidatedPRMergeCheckout()).toBe(false);
      expect(listJobs).not.toHaveBeenCalled();
      expect(global.core.debug).toHaveBeenCalledWith("PR merge-ref invalidation not confirmed: PR is not closed with a closure timestamp");
      global.context.ref = "refs/heads/main";
      expect(await require("./handle_agent_failure.cjs").isInvalidatedPRMergeCheckout()).toBe(false);
    });

    it("logs invalid closure timestamps without logging API payloads", async () => {
      getPR.mockResolvedValue({ data: { state: "closed", closed_at: "invalid", body: "private PR content" } });
      expect(await require("./handle_agent_failure.cjs").isInvalidatedPRMergeCheckout()).toBe(false);
      expect(global.core.debug).toHaveBeenCalledWith("PR merge-ref invalidation not confirmed: invalid PR closure timestamp");
      expect(listJobs).not.toHaveBeenCalled();
      expect(JSON.stringify(global.core.debug.mock.calls)).not.toContain("private PR content");
    });

    it("logs invalid checkout completion timestamps and keeps failures reportable", async () => {
      listJobs.mockResolvedValue({ data: { jobs: [{ name: "agent", conclusion: "failure", steps: [{ name: "Checkout repository (gh-aw default)", conclusion: "failure", completed_at: "invalid" }] }] } });
      expect(await require("./handle_agent_failure.cjs").isInvalidatedPRMergeCheckout()).toBe(false);
      expect(global.core.debug).toHaveBeenCalledWith("PR merge-ref invalidation not confirmed: invalid checkout completion timestamp");
    });

    it("keeps reporting when PR state cannot be checked", async () => {
      getPR.mockRejectedValue(new Error("API unavailable"));
      expect(await require("./handle_agent_failure.cjs").isInvalidatedPRMergeCheckout()).toBe(false);
    });

    it("warns when permission errors prevent checking PR merge-ref invalidation", async () => {
      getPR.mockRejectedValue(Object.assign(new Error("Resource not accessible by integration"), { status: 403 }));
      expect(await require("./handle_agent_failure.cjs").isInvalidatedPRMergeCheckout()).toBe(false);
      expect(global.core.warning).toHaveBeenCalledWith(expect.stringContaining("actions: read and pull-requests: read"));
    });
  });

  describe("getActionFailureIssueExpiresHours", () => {
    it("returns default when env var is missing", () => {
      expect(getActionFailureIssueExpiresHours()).toBe(168);
    });

    it("returns configured value when env var is a positive integer", () => {
      process.env.GH_AW_ACTION_FAILURE_ISSUE_EXPIRES_HOURS = "48";
      expect(getActionFailureIssueExpiresHours()).toBe(48);
    });

    it("returns 0 (disabled) when the compiler explicitly opts out of expiration", () => {
      process.env.GH_AW_ACTION_FAILURE_ISSUE_EXPIRES_HOURS = "0";
      expect(getActionFailureIssueExpiresHours()).toBe(0);
    });

    it("returns default for invalid values", () => {
      process.env.GH_AW_ACTION_FAILURE_ISSUE_EXPIRES_HOURS = "invalid";
      expect(getActionFailureIssueExpiresHours()).toBe(168);
    });

    it("returns default for malformed values with numeric prefixes", () => {
      process.env.GH_AW_ACTION_FAILURE_ISSUE_EXPIRES_HOURS = "0invalid";
      expect(getActionFailureIssueExpiresHours()).toBe(168);
    });
  });

  describe("setFailureIssueOutputs", () => {
    it("publishes the created failure issue as step outputs", () => {
      setFailureIssueOutputs({ number: 99, html_url: "https://github.com/owner/repo/issues/99" });

      expect(global.core.setOutput).toHaveBeenCalledWith("failure_issue_number", "99");
      expect(global.core.setOutput).toHaveBeenCalledWith("failure_issue_url", "https://github.com/owner/repo/issues/99");
    });
  });

  describe("failure diagnostics", () => {
    it("reports a failed merge-ref checkout as pre-agent with the step and ref", async () => {
      process.env.GH_AW_DEFAULT_CHECKOUT_USES_TRIGGER_REF = "true";
      global.context.ref = "refs/pull/42/merge";
      global.github = {
        paginate: vi.fn().mockResolvedValue([
          {
            name: "agent",
            conclusion: "failure",
            steps: [
              { name: "Checkout repository (gh-aw default)", conclusion: "failure" },
              { name: "Start MCP Gateway", conclusion: "skipped" },
              { name: "Execute GitHub Copilot CLI", conclusion: "skipped" },
              { name: "Upload logs", conclusion: "failure" },
            ],
          },
        ]),
        rest: { actions: { listJobsForWorkflowRun: vi.fn() } },
      };

      const diagnostics = await getFailedAgentDiagnostics();
      expect(diagnostics).toEqual({
        failingStep: "Checkout repository (gh-aw default)",
        agentConclusion: "failure",
        preAgentFailure: true,
        checkoutRef: "refs/pull/42/merge",
      });
      const rendered = buildFailureDiagnosticsContext({ failureCategories: ["agent_failure"], engineFailureContext: "", ...diagnostics });
      expect(rendered).toContain("Pre-agent setup failure:");
      expect(rendered).toContain("The agent did not start.");
      expect(rendered).toContain("`Checkout repository (gh-aw default)`");
      expect(rendered).toContain("`refs/pull/42/merge`");
      expect(rendered).toContain("Verify that this ref is still available");
    });

    it.each(["Start MCP Gateway", "Checkout org/other"])("attributes pre-agent setup failure to %s without assuming the checkout ref", async failingStep => {
      global.context.ref = "refs/pull/42/merge";
      global.github = {
        paginate: vi.fn().mockResolvedValue([
          {
            name: "agent",
            conclusion: "failure",
            steps: [
              { name: failingStep, conclusion: "failure" },
              { name: "Execute Codex CLI", conclusion: "skipped" },
            ],
          },
        ]),
        rest: { actions: { listJobsForWorkflowRun: vi.fn() } },
      };
      await expect(getFailedAgentDiagnostics()).resolves.toEqual({ failingStep, agentConclusion: "failure", preAgentFailure: true });
    });

    it("ignores an unrelated Execute step before the generated checkout and execution steps", async () => {
      global.github = {
        paginate: vi.fn().mockResolvedValue([
          {
            name: "agent",
            conclusion: "failure",
            steps: [
              { name: "Execute migrations", conclusion: "success" },
              { name: "Checkout repository (gh-aw default)", conclusion: "failure" },
              { name: "Start MCP Gateway", conclusion: "skipped" },
              { name: "Execute GitHub Copilot CLI", conclusion: "skipped" },
            ],
          },
        ]),
        rest: { actions: { listJobsForWorkflowRun: vi.fn() } },
      };

      await expect(getFailedAgentDiagnostics()).resolves.toEqual({
        failingStep: "Checkout repository (gh-aw default)",
        agentConclusion: "failure",
        preAgentFailure: true,
      });
    });

    it("does not classify a checkout after agent execution as pre-agent", async () => {
      global.github = {
        paginate: vi.fn().mockResolvedValue([
          {
            name: "agent",
            conclusion: "failure",
            steps: [
              { name: "Start MCP Gateway", conclusion: "success" },
              { name: "Execute Claude Code CLI", conclusion: "success" },
              { name: "Checkout org/other", conclusion: "failure" },
            ],
          },
        ]),
        rest: { actions: { listJobsForWorkflowRun: vi.fn() } },
      };
      await expect(getFailedAgentDiagnostics()).resolves.toEqual({ failingStep: "Checkout org/other", agentConclusion: "failure" });
    });

    it("includes the runtime checkout rejection and remediation in failure diagnostics", () => {
      const rendered = buildFailureDiagnosticsContext({
        failureCategories: ["agent_failure"],
        failingStep: "Validate runtime checkout repositories (0)",
        agentConclusion: "failure",
        engineFailureContext: "",
        checkoutError: "Runtime checkout repository org/b is not permitted by allowed-repos",
      });
      expect(rendered).toContain("### Runtime Checkout Rejected");
      expect(rendered).toContain("org/b is not permitted by allowed-repos");
      expect(rendered).toContain("Update the explicit repository list");
      expect(rendered).not.toContain("No additional engine error was captured.");
    });

    it("includes the last failed agent step when available", async () => {
      global.github = {
        paginate: vi.fn().mockResolvedValue([
          {
            name: "agent",
            conclusion: "failure",
            steps: [
              { name: "Run agent", conclusion: "failure" },
              { name: "Post Run agent", conclusion: "failure" },
            ],
          },
        ]),
        rest: { actions: { listJobsForWorkflowRun: vi.fn() } },
      };
      global.context.runId = 123;

      await expect(getFailedAgentDiagnostics()).resolves.toEqual({ failingStep: "Post Run agent", agentConclusion: "failure" });
    });

    it("explains when no failed agent job is found", async () => {
      global.github = {
        paginate: vi.fn().mockResolvedValue([{ name: "other", conclusion: "failure", steps: [] }]),
        rest: { actions: { listJobsForWorkflowRun: vi.fn() } },
      };

      await expect(getFailedAgentDiagnostics()).resolves.toEqual({ failingStep: "", attributionUnavailable: "The Actions jobs API returned no agent job." });
    });

    it("distinguishes a confirmed zero-job run from unavailable metadata", async () => {
      global.github = { paginate: vi.fn().mockResolvedValue([]), rest: { actions: { listJobsForWorkflowRun: vi.fn() } } };
      await expect(getFailedAgentDiagnostics()).resolves.toMatchObject({ hasNoJobs: true });
      expect(global.core.warning).not.toHaveBeenCalled();
    });

    it("does not treat invalid job metadata as a zero-job run", async () => {
      global.github = { paginate: vi.fn().mockResolvedValue(null), rest: { actions: { listJobsForWorkflowRun: vi.fn() } } };
      await expect(getFailedAgentDiagnostics()).resolves.toEqual({ failingStep: "", attributionUnavailable: "The Actions jobs API returned invalid job metadata." });
      expect(global.core.warning).toHaveBeenCalledWith("The Actions jobs API returned invalid job metadata.");
    });

    it("explains when the agent job has no failed steps", async () => {
      global.github = {
        paginate: vi.fn().mockResolvedValue([{ name: "agent", conclusion: "failure", steps: [{ name: "Run agent", conclusion: "success" }] }]),
        rest: { actions: { listJobsForWorkflowRun: vi.fn() } },
      };

      await expect(getFailedAgentDiagnostics()).resolves.toEqual({ failingStep: "", agentConclusion: "failure", attributionUnavailable: "The failed agent job had no failed step metadata." });
    });

    it("warns when the workflow run jobs API is inaccessible", async () => {
      const error = Object.assign(new Error("Resource not accessible by integration: user-generated response"), { status: 403 });
      global.github = {
        paginate: vi.fn().mockRejectedValue(error),
        rest: { actions: { listJobsForWorkflowRun: vi.fn() } },
      };

      await expect(getFailedAgentDiagnostics()).resolves.toMatchObject({ failingStep: "", attributionUnavailable: expect.stringContaining("denied access") });
      expect(global.core.warning).toHaveBeenCalledWith("The Actions jobs API denied access; ensure the conclusion job grants actions: read.");
      expect(JSON.stringify(global.core.warning.mock.calls)).not.toContain("user-generated response");
    });

    it("warns without exposing unexpected API error text", async () => {
      global.github = {
        paginate: vi.fn().mockRejectedValue(new Error("user-generated response")),
        rest: { actions: { listJobsForWorkflowRun: vi.fn() } },
      };

      await expect(getFailedAgentDiagnostics()).resolves.toEqual({ failingStep: "", attributionUnavailable: "The Actions jobs API request failed." });
      expect(global.core.warning).toHaveBeenCalledWith("The Actions jobs API request failed.");
      expect(JSON.stringify(global.core.warning.mock.calls)).not.toContain("user-generated response");
    });

    function mockFailedStepLog(log) {
      global.github = {
        paginate: vi.fn().mockResolvedValue([
          {
            id: 456,
            name: "agent",
            conclusion: "failure",
            steps: [{ name: "Run agent", conclusion: "failure", started_at: "2026-10-10T10:00:01Z", completed_at: "2026-10-10T10:00:02Z" }],
          },
        ]),
        rest: { actions: { listJobsForWorkflowRun: vi.fn() } },
        request: vi.fn().mockResolvedValue({ data: log }),
      };
      global.context.runId = 123;
    }

    it("uses only Actions metadata without downloading agent-generated log text", async () => {
      mockFailedStepLog("2026-10-10T10:00:01.500Z Error: agent-generated root cause");
      const diagnostics = await getFailedAgentDiagnostics();
      const rendered = buildFailureDiagnosticsContext({
        ...diagnostics,
        failureCategories: ["agent_failure"],
        engineFailureContext: "",
        logExcerpt: "agent-generated root cause",
        items: [{ type: "report_incomplete", reason: "infrastructure_error", details: "agent-generated root cause" }],
      });
      expect(global.github.request).not.toHaveBeenCalled();
      expect(global.github.paginate).toHaveBeenCalledWith(global.github.rest.actions.listJobsForWorkflowRun, expect.objectContaining({ run_id: 123, filter: "latest" }));
      expect(diagnostics).toEqual({ failingStep: "Run agent", agentConclusion: "failure" });
      expect(rendered).toContain("Failing step:** `Run agent`");
      expect(rendered).not.toContain("agent-generated root cause");
      expect(rendered).not.toContain("log excerpt");
      expect(rendered).toContain("No additional engine error was captured.");
    });

    it("reports the redaction step's own error instead of a generic driver exit", async () => {
      mockFailedStepLog("");
      global.github.paginate.mockResolvedValue([
        {
          id: 456,
          name: "agent",
          conclusion: "failure",
          steps: [
            { name: "Run agent", conclusion: "failure" },
            { name: "Redact secrets in logs", conclusion: "failure", started_at: "2026-10-10T10:00:02Z", completed_at: "2026-10-10T10:00:04Z" },
            { name: "Post Run agent", conclusion: "failure" },
          ],
        },
      ]);
      global.github.rest.actions.downloadJobLogsForWorkflowRun = vi.fn().mockResolvedValue({
        data: [
          "2026-10-10T10:00:01.500Z ##[error]Secret redaction failed (stage=read, code=EIO)",
          "2026-10-10T10:00:02.500Z ##[warning]Secret redaction failed (stage=unlink, code=EACCES)",
          "2026-10-10T10:00:03.000Z ##[error]ERR_VALIDATION: Secret redaction failed: ERR_VALIDATION: Failed to remove artifact source after secret redaction failed (input_bytes=12)",
          "2026-10-10T10:00:03.100Z ##[error]private-exception-message",
          "2026-10-10T10:00:03.200Z ##[error]Secret redaction failed (stage=read, code=private-code)",
          "2026-10-10T10:00:05.000Z ##[error]Secret redaction failed (stage=write, code=ENOSPC)",
        ].join("\n"),
      });
      const diagnostics = await getFailedAgentDiagnostics();
      expect(diagnostics).toMatchObject({ failingStep: "Redact secrets in logs", agentConclusion: "failure", secretRedactionFailed: true });
      expect(buildFailureIssueTitle({ workflowName: "Test", terminalOutputFailureCause: "secret_redaction_failure" })).toBe("[aw] Test: failed to redact secrets in logs");
      expect(global.github.rest.actions.downloadJobLogsForWorkflowRun).toHaveBeenCalledWith({ owner: "owner", repo: "repo", job_id: 456 });
      const rendered = buildFailureDiagnosticsContext({ ...diagnostics, failureCategories: ["engine_driver_failure"], engineFailureContext: "generic driver exit" });
      expect(rendered).toContain("Secret redaction failed (stage=unlink, code=EACCES)");
      expect(rendered).toContain("ERR_VALIDATION: Failed to remove artifact source after secret redaction failed (input_bytes=12)");
      expect(rendered).not.toContain("generic driver exit");
      expect(rendered).not.toContain("private-");
      expect(rendered).not.toContain("code=EIO");
      expect(rendered).not.toContain("code=ENOSPC");
    });

    it.each([
      ["ERR_VALIDATION: Secret redaction failed: Secret redaction failed (stage=unlink, code=EACCES)", "Secret redaction failed (stage=unlink, code=EACCES)"],
      ["ERR_VALIDATION: Secret redaction failed: ERR_VALIDATION: Removed artifact sources after runtime mask collection failed", "ERR_VALIDATION: Removed artifact sources after runtime mask collection failed"],
      ["ERR_VALIDATION: Removed artifact sources after runtime mask collection failed", "ERR_VALIDATION: Removed artifact sources after runtime mask collection failed"],
    ])("accepts only the fixed emitted redactor diagnostic %s", async (message, expected) => {
      mockFailedStepLog("");
      global.github.paginate.mockResolvedValue([
        { id: 456, name: "agent", conclusion: "failure", steps: [{ name: "Redact secrets in logs", conclusion: "failure", started_at: "2026-10-10T10:00:02Z", completed_at: "2026-10-10T10:00:04Z" }] },
      ]);
      const download = vi.fn();
      global.github.rest.actions.downloadJobLogsForWorkflowRun = download;
      for (const [candidate, accepted] of [
        [message, true],
        [`${message} private-payload`, false],
        [`private-payload ${message}`, false],
        [`${message}\rprivate-payload`, false],
      ]) {
        download.mockResolvedValue({ data: `2026-10-10T10:00:03.000Z ##[error]${candidate}` });
        const diagnostics = await getFailedAgentDiagnostics();
        expect(diagnostics.stepError).toBe(accepted ? expected : "Secret redaction failed; error details are unavailable. Inspect the Redact secrets in logs step in the linked run.");
      }
    });

    it("keeps a redaction-specific explanation when its job log is unavailable", async () => {
      mockFailedStepLog("");
      global.github.paginate.mockResolvedValue([
        { id: 456, name: "agent", conclusion: "failure", steps: [{ name: "Redact secrets in logs", conclusion: "failure", started_at: "2026-10-10T10:00:02Z", completed_at: "2026-10-10T10:00:04Z" }] },
      ]);
      global.github.rest.actions.downloadJobLogsForWorkflowRun = vi.fn().mockRejectedValue(new Error("private-api-error"));
      const diagnostics = await getFailedAgentDiagnostics();
      expect(diagnostics.stepError).toContain("Secret redaction failed; error details are unavailable.");
      expect(JSON.stringify(global.core.warning.mock.calls)).not.toContain("private-api-error");
    });

    it("includes the first failing startup step for a recorded not_started agent", async () => {
      mockFailedStepLog("private startup error");
      global.github.paginate.mockResolvedValue([
        {
          name: "agent",
          conclusion: "failure",
          steps: [
            { name: "Start MCP gateway", conclusion: "failure" },
            { name: "Run agent", conclusion: "skipped" },
            { name: "Redact secrets in logs", conclusion: "failure", started_at: "2026-10-10T10:00:02Z", completed_at: "2026-10-10T10:00:04Z" },
            { name: "Post Run agent", conclusion: "failure" },
          ],
        },
      ]);
      const diagnostics = await getFailedAgentDiagnostics({ startupFailure: true });
      expect(diagnostics).toEqual({ failingStep: "Start MCP gateway", agentConclusion: "failure" });
      const rendered = buildFailureDiagnosticsContext({ ...diagnostics, failureCategories: ["agent_startup_failure", "report_incomplete"], engineFailureContext: "" });
      expect(rendered).toContain("Failing step:** `Start MCP gateway`");
      expect(rendered).not.toContain("private startup error");
      expect(global.github.request).not.toHaveBeenCalled();
    });

    it("uses dependency results as the job fallback when the jobs API returns nothing", async () => {
      global.github = {
        paginate: vi.fn().mockResolvedValue([]),
        rest: { actions: { listJobsForWorkflowRun: vi.fn() } },
      };
      const previousConclusion = process.env.GH_AW_AGENT_CONCLUSION;
      process.env.GH_AW_AGENT_CONCLUSION = "failure";
      try {
        const diagnostics = await getFailedAgentDiagnostics();
        const rendered = buildFailureDiagnosticsContext({ ...diagnostics, failureCategories: ["agent_failure"], engineFailureContext: "" });
        expect(rendered).toContain("**Failing step:** Unavailable");
        expect(rendered).toContain("The Actions jobs API returned no jobs for this run.");
        expect(rendered).toContain("**Agent job conclusion:** `failure` (from workflow dependency results)");
        expect(rendered).toContain("<summary>Why step details are unavailable</summary>");
      } finally {
        if (previousConclusion === undefined) delete process.env.GH_AW_AGENT_CONCLUSION;
        else process.env.GH_AW_AGENT_CONCLUSION = previousConclusion;
      }
    });

    it("does not report attribution unavailable when the visible agent job succeeded", async () => {
      global.github = {
        paginate: vi.fn().mockResolvedValue([{ name: "agent", conclusion: "success", steps: [] }]),
        rest: { actions: { listJobsForWorkflowRun: vi.fn() } },
      };

      const diagnostics = await getFailedAgentDiagnostics();
      const rendered = buildFailureDiagnosticsContext({
        ...diagnostics,
        failureCategories: [],
        engineFailureContext: "",
        items: [{ type: "report_incomplete", reason: "infrastructure_error" }],
      });
      expect(diagnostics).toEqual({ failingStep: "", agentConclusion: "success" });
      expect(rendered).toContain("**Agent job conclusion:** `success`");
      expect(rendered).not.toContain("attribution unavailable");
      expect(rendered).not.toContain("failing step could not be attributed");
    });

    it("validates conclusions and safely renders Actions step names", async () => {
      mockFailedStepLog("");
      global.github.paginate.mockResolvedValue([
        {
          id: 456,
          name: "agent",
          conclusion: "failure",
          steps: [
            {
              name: "Run agent\n\n# injected heading",
              conclusion: "failure",
              started_at: "2026-10-10T10:00:01Z",
              completed_at: "2026-10-10T10:00:02Z",
            },
          ],
        },
      ]);
      const diagnostics = await getFailedAgentDiagnostics();
      const rendered = buildFailureDiagnosticsContext({
        ...diagnostics,
        agentConclusion: "failure` \n\n# injected",
        failureCategories: ["agent_failure"],
        engineFailureContext: "",
      });

      expect(rendered).toContain("**Failing step:** `Run agent # injected heading`");
      expect(rendered).not.toContain("\n\n# injected heading");
      expect(rendered).toContain("**Agent job conclusion:** `unknown`");
      expect(rendered).not.toContain("failure`");
    });

    it("renders diagnostics for driver failures without changing classified failure reports", () => {
      const options = { failingStep: "Run agent", engineFailureContext: "" };
      expect(buildFailureDiagnosticsContext({ ...options, failureCategories: ["engine_driver_failure"] })).toContain("Failing step:** `Run agent`");
      expect(buildFailureDiagnosticsContext({ ...options, failureCategories: ["max_ai_credits_exceeded"] })).toBe("");
    });

    it("renders a captured cause for generic agent failures", () => {
      const result = buildFailureDiagnosticsContext({
        failureCategories: ["agent_failure"],
        failingStep: "Run agent",
        engineFailureContext: "**Driver exit code:** `1`",
      });

      expect(result).toContain("Failing step:** `Run agent`");
      expect(result).toContain("**Driver exit code:** `1`");
      expect(result).not.toContain("No additional engine error was captured.");
    });

    it("states when no cause was captured", () => {
      const result = buildFailureDiagnosticsContext({
        failureCategories: ["agent_failure"],
        failingStep: "",
        engineFailureContext: "",
      });

      expect(result).toContain("No additional engine error was captured.");
    });

    it("keeps the job, step, and exit code together in one compact section", () => {
      expect(
        buildFailureDiagnosticsContext({
          failureCategories: ["agent_failure"],
          failingStep: "Run agent",
          agentConclusion: "failure",
          engineFailureContext: "**Driver exit code:** `1`\n\n",
        })
      ).toBe(
        "#### Failure Diagnostics\n\n" +
          "**Agent job:** `agent`  \n" +
          "**Agent job conclusion:** `failure`  \n" +
          "**Failing step:** `Run agent`\n\n" +
          "**Driver exit code:** `1`\n\n" +
          "*Only runtime metadata is shown; agent-generated text is excluded.*\n"
      );
    });

    it("explains the incomplete handoff without exposing agent diagnostic details", () => {
      const rendered = buildReportIncompleteContext([{ type: "report_incomplete", reason: "infrastructure_error", details: "agent-generated diagnostic" }]);
      expect(rendered).toContain("completion could not be confirmed");
      expect(rendered).toContain("Treat any agent-declared reason as a lead, not a confirmed root cause");
      expect(rendered).toContain("agent diagnostic details are excluded");
      expect(rendered).not.toContain("agent-generated");
      expect(rendered).toContain("infrastructure_error");
    });
  });

  it("does not handle an AI credits rate-limit signal when the agent succeeded", async () => {
    const fs = require("fs");
    const os = require("os");
    const path = require("path");
    const agentOutputPath = path.join(fs.mkdtempSync(path.join(os.tmpdir(), "aw-agent-output-")), "output.json");
    fs.writeFileSync(agentOutputPath, JSON.stringify({ items: [{ type: "create_discussion" }] }));
    process.env.GH_AW_AGENT_OUTPUT = agentOutputPath;
    process.env.GH_AW_AGENT_CONCLUSION = "success";
    process.env.GH_AW_AI_CREDITS_RATE_LIMIT_ERROR = "true";
    process.env.GH_AW_AIC = "1";

    try {
      await main();
      expect(global.core.info).toHaveBeenCalledWith(expect.stringContaining("skipping failure handling"));
    } finally {
      fs.rmSync(path.dirname(agentOutputPath), { recursive: true, force: true });
      delete process.env.GH_AW_AGENT_OUTPUT;
      delete process.env.GH_AW_AGENT_CONCLUSION;
      delete process.env.GH_AW_AI_CREDITS_RATE_LIMIT_ERROR;
      delete process.env.GH_AW_AIC;
    }
  });

  it("handles an AI credits rate-limit signal when the agent failed", async () => {
    const fs = require("fs");
    const os = require("os");
    const path = require("path");
    const agentOutputPath = path.join(fs.mkdtempSync(path.join(os.tmpdir(), "aw-agent-output-")), "output.json");
    fs.writeFileSync(agentOutputPath, JSON.stringify({ items: [{ type: "create_discussion" }] }));
    process.env.GH_AW_AGENT_OUTPUT = agentOutputPath;
    process.env.GH_AW_AGENT_CONCLUSION = "failure";
    process.env.GH_AW_AI_CREDITS_RATE_LIMIT_ERROR = "true";
    process.env.GH_AW_AIC = "1";
    process.env.GH_AW_PROMPTS_DIR = runtimePromptsDir;
    const createIssueMock = vi.fn(async () => ({
      data: { number: 99, html_url: "https://github.com/owner/repo/issues/99", node_id: "I_99" },
    }));
    global.github = {
      rest: {
        search: {
          issuesAndPullRequests: vi.fn(async () => ({ data: { total_count: 0, items: [] } })),
        },
        issues: {
          create: createIssueMock,
          createComment: vi.fn(),
        },
        pulls: { get: vi.fn() },
      },
      graphql: vi.fn(),
    };

    try {
      await main();
      expect(createIssueMock).toHaveBeenCalledWith(expect.objectContaining({ title: "[aw] unknown: hit AI credits rate limit" }));
    } finally {
      fs.rmSync(path.dirname(agentOutputPath), { recursive: true, force: true });
      delete process.env.GH_AW_AGENT_OUTPUT;
      delete process.env.GH_AW_AGENT_CONCLUSION;
      delete process.env.GH_AW_AI_CREDITS_RATE_LIMIT_ERROR;
      delete process.env.GH_AW_AIC;
      delete process.env.GH_AW_PROMPTS_DIR;
    }
  });

  describe("buildFailureIssueTitle", () => {
    const baseOptions = {
      workflowName: "Test Workflow",
      isTimedOut: false,
      hasMissingSafeOutputs: false,
      hasReportIncomplete: false,
      hasMissingTool: false,
      hasMissingData: false,
      hasCacheMissMisconfiguration: false,
      hasToolDenialsExceeded: false,
      hasAppTokenMintingFailed: false,
      hasLockdownCheckFailed: false,
      hasStaleLockFileFailed: false,
      hasDailyAICExceeded: false,
      hasDailyAICGuardrailError: false,
      aiCreditsRateLimitError: false,
      hasEngineRateLimit429: false,
      maxAICreditsExceeded: false,
      hasAssignmentErrors: false,
      http400ResponseError: false,
      unknownModelAICredits: false,
      missingModelPricingError: false,
      missingModelPricingModelName: "",
      shellExpansionGuardRejected: false,
    };

    const cases = [
      { flag: "hasDailyAICExceeded", expected: "[aw] Test Workflow: exceeded daily AI credits budget" },
      { flag: "hasDailyAICGuardrailError", expected: "[aw] Test Workflow: could not verify daily AI credits" },
      { flag: "maxAICreditsExceeded", expected: "[aw] Test Workflow: exceeded max AI credits" },
      { flag: "aiCreditsRateLimitError", expected: "[aw] Test Workflow: hit AI credits rate limit" },
      { flag: "hasEngineRateLimit429", expected: "[aw] Test Workflow: hit engine rate limit (HTTP 429)" },
      { flag: "http400ResponseError", expected: "[aw] Test Workflow: hit HTTP 400 bad request" },
      { flag: "unknownModelAICredits", expected: "[aw] Test Workflow: has unknown model pricing" },
      { flag: "hasAppTokenMintingFailed", expected: "[aw] Test Workflow: failed to mint GitHub App token" },
      { flag: "hasLockdownCheckFailed", expected: "[aw] Test Workflow: failed lockdown check" },
      { flag: "hasStaleLockFileFailed", expected: "[aw] Test Workflow: has stale lock file" },
      { flag: "shellExpansionGuardRejected", expected: "[aw] Test Workflow: hit shell expansion guard rejection" },
      { flag: "isTimedOut", expected: "[aw] Test Workflow: timed out" },
      { flag: "hasToolDenialsExceeded", expected: "[aw] Test Workflow: exceeded tool denial limit" },
      { flag: "hasCacheMissMisconfiguration", expected: "[aw] Test Workflow: has cache-memory miss misconfiguration" },
      { flag: "hasReportIncomplete", expected: "[aw] Test Workflow: reported incomplete result" },
      { flag: "hasMissingSafeOutputs", expected: "[aw] Test Workflow: produced no safe outputs" },
      { flag: "hasMissingTool", expected: "[aw] Test Workflow: is missing required tools" },
      { flag: "hasMissingData", expected: "[aw] Test Workflow: is missing required data" },
      { flag: "hasAssignmentErrors", expected: "[aw] Test Workflow: failed to assign agent" },
      { flag: "copilotOrgBillingError", expected: "[aw] Test Workflow: hit Copilot organization billing error" },
    ];

    it.each(cases)("returns expected title for isolated $flag", ({ flag, expected }) => {
      expect(buildFailureIssueTitle({ ...baseOptions, [flag]: true })).toBe(expected);
    });

    it("falls back to generic failed title when no specific condition matches", () => {
      expect(buildFailureIssueTitle(baseOptions)).toBe("[aw] Test Workflow: failed");
      expect(buildFailureIssueTitle({ ...baseOptions, transportWedge: true })).toBe("[aw] Test Workflow: stalled on an MCP tool call");
    });

    it.each([
      ["agent_startup_failure", "[aw] Test Workflow: failed before agent execution started"],
      ["engine_driver_failure", "[aw] Test Workflow: engine driver failed before emitting a terminal safe output"],
      ["safeoutputs_cli_error", "[aw] Test Workflow: failed to invoke safeoutputs CLI"],
      ["missing_terminal_safe_output", "[aw] Test Workflow: finished without a terminal safe output"],
      ["invalid_safe_outputs", "[aw] Test Workflow: produced no valid safe outputs"],
    ])("distinguishes %s from generic incompletion", (emptyOutputCause, title) => {
      expect(buildFailureIssueTitle({ ...baseOptions, hasReportIncomplete: true, emptyOutputCause })).toBe(title);
    });

    it.each([
      ["agent_startup_failure", "[aw] Test Workflow: failed before agent execution started"],
      ["driver_crash", "[aw] Test Workflow: engine driver crashed"],
      ["secret_redaction_failure", "[aw] Test Workflow: failed to redact secrets in logs"],
      ["engine_outage", "[aw] Test Workflow: experienced an engine outage"],
      ["request_rejection", "[aw] Test Workflow: had a request rejected"],
      ["prompt_exhaustion", "[aw] Test Workflow: reported incomplete result"],
      ["missing_terminal_safe_output", "[aw] Test Workflow: finished without a terminal safe output"],
      ["unknown", "[aw] Test Workflow: failed (cause unknown)"],
    ])("uses the classified terminal-output cause %s in the issue title", (terminalOutputFailureCause, title) => {
      expect(buildFailureIssueTitle({ ...baseOptions, terminalOutputFailureCause })).toBe(title);
    });

    it.each(
      ["agent_startup_failure", "driver_crash", "secret_redaction_failure"].flatMap(terminalOutputFailureCause =>
        ["hasModelEndpointMismatch", "modelNotSupportedError", "http400ResponseError", "isTimedOut", "hasEngineRateLimit429", "unknownModelAICredits"].map(flag => ({ terminalOutputFailureCause, flag }))
      )
    )("keeps fatal $terminalOutputFailureCause above historical $flag in the issue title", ({ terminalOutputFailureCause, flag }) => {
      expect(buildFailureIssueTitle({ ...baseOptions, terminalOutputFailureCause, [flag]: true })).toBe(buildFailureIssueTitle({ ...baseOptions, terminalOutputFailureCause }));
    });

    it.each([
      [1, [], [], "[aw] Test Workflow: engine driver crashed"],
      [137, [], [], "[aw] Test Workflow: engine driver crashed"],
      [139, [], [], "[aw] Test Workflow: engine driver crashed"],
      [1, ["capi_server_error"], [502], "[aw] Test Workflow: experienced an engine outage"],
    ])("uses runtime evidence rather than a bare driver exit %s to choose an outage title", (exitCode, categories, errorCodes, title) => {
      const { buildEmptyOutputOutcome } = require("./empty_output_outcome.cjs");
      const { tmpdir } = require("os");
      const rootDir = mkdtempSync(join(tmpdir(), "failure-driver-title-"));
      try {
        writeFileSync(join(rootDir, "agent-session.jsonl"), JSON.stringify({ type: "agent.execution", data: { categories, errorCodes, errorTypes: [], exitCode } }));
        const outcome = buildEmptyOutputOutcome([], rootDir);
        expect(outcome.reason).toBe("engine_driver_failure");
        expect(buildFailureIssueTitle({ ...baseOptions, hasReportIncomplete: true, emptyOutputCause: outcome.reason, terminalOutputFailureCause: outcome.failureCause })).toBe(title);
      } finally {
        rmSync(rootDir, { recursive: true, force: true });
      }
    });

    it("focuses on report_incomplete when missing terminal output is classified as prompt exhaustion", () => {
      expect(
        buildFailureIssueTitle({
          ...baseOptions,
          hasReportIncomplete: true,
          emptyOutputCause: "missing_terminal_safe_output",
          terminalOutputFailureCause: "prompt_exhaustion",
        })
      ).toBe("[aw] Test Workflow: reported incomplete result");
    });

    it("prefers unknownModelAICredits over isTimedOut when both are true", () => {
      expect(buildFailureIssueTitle({ ...baseOptions, unknownModelAICredits: true, isTimedOut: true })).toBe("[aw] Test Workflow: has unknown model pricing");
    });

    it("prefers shellExpansionGuardRejected over isTimedOut when both are true", () => {
      expect(buildFailureIssueTitle({ ...baseOptions, shellExpansionGuardRejected: true, isTimedOut: true })).toBe("[aw] Test Workflow: hit shell expansion guard rejection");
    });

    it("returns missing model pricing title with model name when missingModelPricingError is true", () => {
      expect(buildFailureIssueTitle({ ...baseOptions, missingModelPricingError: true, missingModelPricingModelName: "claude-opus-5" })).toBe("[aw] Test Workflow: has no AI credits pricing for model (claude-opus-5)");
    });

    it("returns missing model pricing title without model name when model name is empty", () => {
      expect(buildFailureIssueTitle({ ...baseOptions, missingModelPricingError: true, missingModelPricingModelName: "" })).toBe("[aw] Test Workflow: has no AI credits pricing for model");
    });

    it("sanitizes Copilot agent-not-found title content", () => {
      expect(buildFailureIssueTitle({ ...baseOptions, copilotAgentNotFound: "agent` @octo\npayload" })).toBe('[aw] Test Workflow: could not find configured Copilot agent "agent` @octo payload"');
    });

    it("prefers missingModelPricingError over unknownModelAICredits when both are true", () => {
      expect(buildFailureIssueTitle({ ...baseOptions, missingModelPricingError: true, missingModelPricingModelName: "claude-opus-5", unknownModelAICredits: true })).toBe(
        "[aw] Test Workflow: has no AI credits pricing for model (claude-opus-5)"
      );
    });

    it("prefers missingModelPricingError over http400ResponseError when both are true", () => {
      expect(buildFailureIssueTitle({ ...baseOptions, missingModelPricingError: true, missingModelPricingModelName: "claude-opus-5", http400ResponseError: true })).toBe(
        "[aw] Test Workflow: has no AI credits pricing for model (claude-opus-5)"
      );
    });

    it("aiCreditsRateLimitError takes precedence over hasEngineRateLimit429 when both are true", () => {
      expect(buildFailureIssueTitle({ ...baseOptions, aiCreditsRateLimitError: true, hasEngineRateLimit429: true })).toBe("[aw] Test Workflow: hit AI credits rate limit");
    });
  });

  describe("detection caution placement in main()", () => {
    const fs = require("fs");
    const path = require("path");
    const os = require("os");

    /** @type {string} */
    let tmpDir;
    /** @type {string} */
    let promptsDir;

    beforeEach(() => {
      tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), "aw-handle-agent-failure-"));
      promptsDir = path.join(tmpDir, "gh-aw", "prompts");
      fs.mkdirSync(promptsDir, { recursive: true });

      // Minimal templates used by main()
      fs.writeFileSync(path.join(promptsDir, "agent_failure_comment.md"), "COMMENT TEMPLATE CONTENT");
      fs.writeFileSync(path.join(promptsDir, "agent_failure_issue.md"), "ISSUE TEMPLATE CONTENT");
      fs.writeFileSync(path.join(promptsDir, "daily_cap_rollup_issue.md"), "Daily cap rollup issue body cap={cap} window={window_hours}");
      fs.writeFileSync(path.join(promptsDir, "daily_cap_rollup_comment.md"), "Failure suppressed workflow={workflow_name} run={run_url} categories={summary} cap={cap} window={window_hours}h");
      fs.writeFileSync(path.join(promptsDir, "optimize_token_consumption_context.md"), "OPTIMIZE CONTEXT guardrail={guardrail_name} run={run_url}");
      fs.writeFileSync(
        path.join(promptsDir, "threat_detection_caution.md"),
        "> [!CAUTION]\n> agentic threat detected\n> Threat detection flagged this output in warn mode. Manual review is REQUIRED before any follow-up automation.\n> {threat_detected_marker}\n>\n> <details>\n> <summary>Details</summary>\n>\n> {reason_text}\n>\n> Review the [workflow run logs]({run_url}) for details.\n> </details>"
      );
      fs.writeFileSync(
        path.join(promptsDir, "threat_detection_engine_error.md"),
        "> [!WARNING]\n> **Threat detection engine error**\n>\n> Threat detection could not complete its analysis due to a tooling error. This is not a security finding.\n> {threat_detected_marker}\n>\n> <details>\n> <summary>What happened</summary>\n>\n> {reason_text}\n>\n> Review the [workflow run logs]({run_url}) to troubleshoot the error.\n> </details>"
      );

      process.env.RUNNER_TEMP = tmpDir;
      process.env.GH_AW_WORKFLOW_NAME = "Test Workflow";
      process.env.GH_AW_WORKFLOW_ID = "test-workflow";
      process.env.GH_AW_RUN_URL = "https://github.com/owner/repo/actions/runs/123456";
      process.env.GH_AW_AGENT_CONCLUSION = "failure";
      process.env.GH_AW_DETECTION_CONCLUSION = "warning";
      process.env.GH_AW_DETECTION_REASON = "threat_detected";
      process.env.GITHUB_HEAD_REF = "feature/detection-caution";
      process.env.GITHUB_WORKSPACE = tmpDir;
    });

    afterEach(() => {
      delete process.env.RUNNER_TEMP;
      delete process.env.GH_AW_WORKFLOW_NAME;
      delete process.env.GH_AW_WORKFLOW_ID;
      delete process.env.GH_AW_RUN_URL;
      delete process.env.GH_AW_AGENT_CONCLUSION;
      delete process.env.GH_AW_DETECTION_CONCLUSION;
      delete process.env.GH_AW_DETECTION_REASON;
      delete process.env.GITHUB_HEAD_REF;
      delete process.env.GITHUB_WORKSPACE;

      if (tmpDir && fs.existsSync(tmpDir)) {
        fs.rmSync(tmpDir, { recursive: true, force: true });
      }
    });

    it("prepends caution callout to existing-issue comment body and includes it only once", async () => {
      /** @type {string} */
      let capturedCommentBody = "";

      global.github = {
        rest: {
          search: {
            issuesAndPullRequests: vi.fn(async ({ q }) => {
              if (q.includes("is:pr")) {
                return { data: { total_count: 0, items: [] } };
              }
              return {
                data: {
                  total_count: 1,
                  items: [
                    {
                      number: 42,
                      html_url: "https://github.com/owner/repo/issues/42",
                      body:
                        "> footer\n> - [x] expires <!-- gh-aw-expires: 2099-01-01T00:00:00.000Z --> on Jan 1, 2099, 12:00 AM UTC\n\n" +
                        "<!-- gh-aw-agentic-workflow: Test Workflow, workflow_id: test-workflow, run: https://github.com/owner/repo/actions/runs/123456 -->\n" +
                        "<!-- gh-aw-failure-issue: true, workflow_id: test-workflow, branch: feature/detection-caution, failure_categories: agent_failure -->",
                    },
                  ],
                },
              };
            }),
          },
          issues: {
            createComment: vi.fn(async ({ body }) => {
              capturedCommentBody = body;
              return { data: { id: 1001 } };
            }),
          },
          pulls: {
            get: vi.fn(),
          },
        },
        graphql: vi.fn(),
      };

      await main();

      expect(capturedCommentBody).toBeTruthy();
      expect(capturedCommentBody.startsWith("> [!CAUTION]")).toBe(true);
      expect(capturedCommentBody.indexOf("> [!CAUTION]")).toBeLessThan(capturedCommentBody.indexOf("COMMENT TEMPLATE CONTENT"));
      expect((capturedCommentBody.match(/> \[!CAUTION\]/g) || []).length).toBe(1);
      expect(capturedCommentBody).toContain("> Generated from [Test Workflow]");
    });

    it("prepends caution callout to new issue body and includes it only once", async () => {
      /** @type {string} */
      let capturedIssueBody = "";

      global.github = {
        rest: {
          search: {
            issuesAndPullRequests: vi.fn(async () => {
              return { data: { total_count: 0, items: [] } };
            }),
          },
          issues: {
            create: vi.fn(async ({ body }) => {
              capturedIssueBody = body;
              return {
                data: { number: 101, html_url: "https://github.com/owner/repo/issues/101", node_id: "I_123" },
              };
            }),
          },
          pulls: {
            get: vi.fn(),
          },
        },
        graphql: vi.fn(),
      };

      await main();

      expect(capturedIssueBody).toBeTruthy();
      expect(capturedIssueBody.startsWith("> [!CAUTION]")).toBe(true);
      expect(capturedIssueBody.indexOf("> [!CAUTION]")).toBeLessThan(capturedIssueBody.indexOf("ISSUE TEMPLATE CONTENT"));
      expect((capturedIssueBody.match(/> \[!CAUTION\]/g) || []).length).toBe(1);
      expect(capturedIssueBody).toContain("> Generated from [Test Workflow]");
    });

    it("includes AIC and ambient context metrics in the generated failure issue footer", async () => {
      process.env.GH_AW_AIC = "1.25";
      process.env.GH_AW_AMBIENT_CONTEXT = "900";
      process.env.GH_AW_ENGINE_MODEL = "claude-sonnet-4.6";
      /** @type {string} */
      let capturedIssueBody = "";

      global.github = {
        rest: {
          search: {
            issuesAndPullRequests: vi.fn(async ({ q }) => {
              if (q.includes("is:pr")) {
                return { data: { total_count: 0, items: [] } };
              }
              return { data: { total_count: 0, items: [] } };
            }),
          },
          issues: {
            create: vi.fn(async ({ body }) => {
              capturedIssueBody = body;
              return {
                data: { number: 101, html_url: "https://github.com/owner/repo/issues/101", node_id: "I_123" },
              };
            }),
          },
          pulls: {
            get: vi.fn(),
          },
        },
        graphql: vi.fn(),
      };

      try {
        await main();

        expect(capturedIssueBody).toContain("> Generated from [Test Workflow](https://github.com/owner/repo/actions/runs/123456) · claude-sonnet-4.6 · \\~2 AIC · ⊞ 900");
      } finally {
        delete process.env.GH_AW_AIC;
        delete process.env.GH_AW_AMBIENT_CONTEXT;
        delete process.env.GH_AW_ENGINE_MODEL;
      }
    });

    it("includes AIC in failure issue footer when resolved from audit log and GH_AW_AIC is unset", async () => {
      const auditPath = path.join(tmpDir, "sandbox", "firewall", "audit");
      fs.mkdirSync(auditPath, { recursive: true });
      fs.writeFileSync(path.join(auditPath, "log.jsonl"), `${JSON.stringify({ ai_credits: "2.5" })}\n`);
      process.env.GH_AW_AGENT_OUTPUT = path.join(tmpDir, "agent-output.json");
      expect(process.env.GH_AW_AIC).toBeUndefined();
      /** @type {string} */
      let capturedIssueBody = "";

      global.github = {
        rest: {
          search: {
            issuesAndPullRequests: vi.fn(async () => ({ data: { total_count: 0, items: [] } })),
          },
          issues: {
            create: vi.fn(async ({ body }) => {
              capturedIssueBody = body;
              return {
                data: { number: 101, html_url: "https://github.com/owner/repo/issues/101", node_id: "I_123" },
              };
            }),
          },
          pulls: {
            get: vi.fn(),
          },
        },
        graphql: vi.fn(),
      };

      try {
        await main();
        expect(capturedIssueBody).toContain("> Generated from [Test Workflow](https://github.com/owner/repo/actions/runs/123456) · \\~3 AIC");
      } finally {
        delete process.env.GH_AW_AGENT_OUTPUT;
      }
    });

    it("includes AIC in failure comment footer when resolved from audit log and GH_AW_AIC is unset", async () => {
      const auditPath = path.join(tmpDir, "sandbox", "firewall", "audit");
      fs.mkdirSync(auditPath, { recursive: true });
      fs.writeFileSync(path.join(auditPath, "log.jsonl"), `${JSON.stringify({ ai_credits: "2.5" })}\n`);
      process.env.GH_AW_AGENT_OUTPUT = path.join(tmpDir, "agent-output.json");
      expect(process.env.GH_AW_AIC).toBeUndefined();
      /** @type {string} */
      let capturedCommentBody = "";

      global.github = {
        rest: {
          search: {
            issuesAndPullRequests: vi.fn(async ({ q }) => {
              if (q.includes("is:pr")) {
                return { data: { total_count: 0, items: [] } };
              }
              return {
                data: {
                  total_count: 1,
                  items: [
                    {
                      number: 42,
                      html_url: "https://github.com/owner/repo/issues/42",
                      body:
                        "> footer\n> - [x] expires <!-- gh-aw-expires: 2099-01-01T00:00:00.000Z --> on Jan 1, 2099, 12:00 AM UTC\n\n" +
                        "<!-- gh-aw-agentic-workflow: Test Workflow, workflow_id: test-workflow, run: https://github.com/owner/repo/actions/runs/123456 -->\n" +
                        "<!-- gh-aw-failure-issue: true, workflow_id: test-workflow, branch: feature/detection-caution, failure_categories: agent_failure -->",
                    },
                  ],
                },
              };
            }),
          },
          issues: {
            createComment: vi.fn(async ({ body }) => {
              capturedCommentBody = body;
              return { data: { id: 1001 } };
            }),
          },
          pulls: {
            get: vi.fn(),
          },
        },
        graphql: vi.fn(),
      };

      try {
        await main();
        expect(capturedCommentBody).toContain("> Generated from [Test Workflow](https://github.com/owner/repo/actions/runs/123456) · \\~3 AIC");
      } finally {
        delete process.env.GH_AW_AGENT_OUTPUT;
      }
    });
  });

  describe("main() precise failure issue matching", () => {
    const fs = require("fs");
    const path = require("path");
    const os = require("os");

    /** @type {string} */
    let tmpDir;
    /** @type {string} */
    let promptsDir;

    function buildExistingIssueBody({ branch, categories, expires = "2099-01-01T00:00:00.000Z", pullRequestNumber, failureCause, workflowName = "Test Workflow", workflowId = "test-workflow" } = {}) {
      const prPart = pullRequestNumber ? `, pull_request: ${pullRequestNumber}` : "";
      const failureCausePart = failureCause ? `, failure_cause: ${failureCause}` : "";
      return (
        `> Generated from [${workflowName}](https://github.com/owner/repo/actions/runs/123456)\n` +
        `> - [x] expires <!-- gh-aw-expires: ${expires} --> on Jan 1, 2099, 12:00 AM UTC\n\n` +
        `<!-- gh-aw-agentic-workflow: ${workflowName}, workflow_id: ${workflowId}, run: https://github.com/owner/repo/actions/runs/123456 -->\n` +
        `<!-- gh-aw-failure-issue: true, workflow_id: ${workflowId}, branch: ${branch || ""}, failure_categories: ${categories.join("|")}${failureCausePart}${prPart} -->`
      );
    }

    function buildWorkflowMarkerOnlyIssueBody({ expires = "2099-01-01T00:00:00.000Z", workflowName = "Test Workflow", workflowId = "test-workflow" } = {}) {
      return (
        `> Generated from [${workflowName}](https://github.com/owner/repo/actions/runs/123456)\n` +
        `> - [x] expires <!-- gh-aw-expires: ${expires} --> on Jan 1, 2099, 12:00 AM UTC\n\n` +
        `<!-- gh-aw-agentic-workflow: ${workflowName}, workflow_id: ${workflowId}, run: https://github.com/owner/repo/actions/runs/123456 -->`
      );
    }

    it("reuses terminal-output issues by workflow and classified cause instead of volatile categories", () => {
      const { isReusableFailureIssue } = require("./handle_agent_failure.cjs");
      const body = buildExistingIssueBody({
        branch: "",
        categories: ["engine_driver_failure", "report_incomplete"],
        failureCause: "engine_outage",
      });

      expect(
        isReusableFailureIssue(body, {
          workflowId: "test-workflow",
          branch: "",
          failureCategories: ["engine_driver_failure", "report_incomplete", "http_500_response_error"],
          failureCause: "engine_outage",
        })
      ).toBe(true);
      expect(
        isReusableFailureIssue(body, {
          workflowId: "test-workflow",
          branch: "",
          failureCategories: ["engine_driver_failure", "report_incomplete"],
          failureCause: "request_rejection",
        })
      ).toBe(false);
    });

    it.each([
      { existingCategories: ["missing_tool", "report_incomplete"], currentCategories: ["report_incomplete"] },
      { existingCategories: ["report_incomplete"], currentCategories: ["missing_tool", "report_incomplete"] },
      { existingCategories: ["report_incomplete"], currentCategories: ["missing_data", "report_incomplete"] },
      { existingCategories: ["missing_tool", "report_incomplete"], currentCategories: ["missing_data", "report_incomplete"] },
    ])("reuses incomplete reports when supplemental diagnostics differ: %j", ({ existingCategories, currentCategories }) => {
      const { isReusableFailureIssue } = require("./handle_agent_failure.cjs");
      const body = buildExistingIssueBody({ categories: existingCategories });
      expect(isReusableFailureIssue(body, { workflowId: "test-workflow", branch: "", failureCategories: currentCategories })).toBe(true);
      expect(isReusableFailureIssue(body, { workflowId: "other-workflow", branch: "", failureCategories: currentCategories })).toBe(false);
      expect(isReusableFailureIssue(body, { workflowId: "test-workflow", branch: "", failureCategories: [...currentCategories, "mcp_policy_error"].sort() })).toBe(false);
      expect(isReusableFailureIssue(body, { workflowId: "test-workflow", branch: "", failureCategories: ["missing_tool"] })).toBe(false);
    });

    beforeEach(() => {
      tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), "aw-handle-agent-failure-match-"));
      promptsDir = path.join(tmpDir, "gh-aw", "prompts");
      fs.mkdirSync(promptsDir, { recursive: true });
      fs.writeFileSync(path.join(promptsDir, "agent_failure_comment.md"), "COMMENT TEMPLATE CONTENT");
      fs.writeFileSync(path.join(promptsDir, "agent_failure_issue.md"), "ISSUE TEMPLATE CONTENT");
      fs.writeFileSync(path.join(promptsDir, "daily_cap_rollup_issue.md"), "Daily cap rollup issue body cap={cap} window={window_hours}");
      fs.writeFileSync(path.join(promptsDir, "daily_cap_rollup_comment.md"), "Failure suppressed workflow={workflow_name} run={run_url} categories={summary} cap={cap} window={window_hours}h");
      fs.writeFileSync(path.join(promptsDir, "optimize_token_consumption_context.md"), "OPTIMIZE CONTEXT guardrail={guardrail_name} run={run_url}");

      process.env.RUNNER_TEMP = tmpDir;
      process.env.GH_AW_WORKFLOW_NAME = "Test Workflow";
      process.env.GH_AW_WORKFLOW_ID = "test-workflow";
      process.env.GH_AW_RUN_URL = "https://github.com/owner/repo/actions/runs/123456";
      process.env.GH_AW_AGENT_CONCLUSION = "success";
      process.env.GITHUB_HEAD_REF = "feature/current";
      process.env.GITHUB_WORKSPACE = tmpDir;
    });

    afterEach(() => {
      delete process.env.RUNNER_TEMP;
      delete process.env.GH_AW_WORKFLOW_NAME;
      delete process.env.GH_AW_WORKFLOW_ID;
      delete process.env.GH_AW_RUN_URL;
      delete process.env.GH_AW_AGENT_CONCLUSION;
      delete process.env.GH_AW_FAILURE_REPORT_AS_ISSUE;
      delete process.env.GH_AW_FAILURE_ISSUE_NUMBER;
      delete process.env.GH_AW_STEERING_ISSUE_URL;
      delete process.env.GH_AW_AGENTIC_ENGINE_TIMEOUT;
      delete process.env.GH_AW_SHELL_EXPANSION_GUARD_REJECTED;
      delete process.env.GITHUB_HEAD_REF;
      delete process.env.GITHUB_WORKSPACE;
      if (tmpDir && fs.existsSync(tmpDir)) {
        fs.rmSync(tmpDir, { recursive: true, force: true });
      }
    });

    it.each(["success", "failure", "not_started"])("publishes the selected failure through its include filter after driver %s, despite historical model errors", async driverConclusion => {
      syncRuntimePromptTemplates(import.meta.url);
      const startup = driverConclusion === "not_started";
      const crashed = driverConclusion === "failure";
      const cause = startup ? "agent_startup_failure" : "secret_redaction_failure";
      const output = path.join(tmpDir, "output.json");
      fs.writeFileSync(
        output,
        JSON.stringify(
          startup
            ? { items: [{ type: "report_incomplete", reason: cause, failureCause: cause }], collectorEmptyOutputCause: cause, collectorFailureCause: cause }
            : crashed
              ? {
                  items: [{ type: "report_incomplete", reason: "engine_driver_failure", failureCause: "driver_crash", driverExitCode: 139 }],
                  collectorEmptyOutputCause: "engine_driver_failure",
                  collectorFailureCause: "driver_crash",
                  collectorDriverExitCode: 139,
                }
              : { items: [{ type: "report_incomplete", reason: "Reason withheld after redaction failure" }] }
        )
      );
      if (crashed) fs.writeFileSync(path.join(tmpDir, "agent-session.jsonl"), JSON.stringify({ type: "agent.execution", data: { categories: [], errorCodes: [], errorTypes: [], exitCode: 139 } }));
      vi.stubEnv("GH_AW_AGENT_OUTPUT", output);
      vi.stubEnv("GH_AW_AGENT_CONCLUSION", "failure");
      vi.stubEnv("GH_AW_DETECTION_ACCEPTED", "true");
      vi.stubEnv("GH_AW_DETECTION_CONCLUSION", "success");
      vi.stubEnv("GH_AW_FAILURE_REPORT_AS_ISSUE", "true");
      vi.stubEnv("GH_AW_FAILURE_CATEGORIES_FILTER", JSON.stringify([cause]));
      vi.stubEnv("GH_AW_MODEL_NOT_SUPPORTED_ERROR", "true");
      vi.stubEnv("GH_AW_HTTP_400_RESPONSE_ERROR", "true");
      fs.writeFileSync(path.join(promptsDir, "agent_failure_issue.md"), fs.readFileSync(new URL("../md/agent_failure_issue.md", import.meta.url), "utf8"));
      const create = vi.fn().mockResolvedValue({ data: { number: 101, html_url: "https://github.com/owner/repo/issues/101", node_id: "I_101" } });
      global.github = {
        rest: {
          search: { issuesAndPullRequests: vi.fn(async () => ({ data: { total_count: 0, items: [] } })) },
          issues: { create, createComment: vi.fn() },
          pulls: { get: vi.fn() },
          actions: {
            listJobsForWorkflowRun: vi.fn(),
            downloadJobLogsForWorkflowRun: vi.fn().mockResolvedValue({
              data: "2026-10-10T10:00:04.500Z ##[error]ERR_VALIDATION: Removed artifact source after secret redaction failed (input_bytes=12)",
            }),
          },
        },
        paginate: vi.fn(async () => [
          {
            id: 456,
            name: "agent",
            conclusion: "failure",
            steps: [
              ...(startup ? [{ name: "Start MCP gateway", conclusion: "failure" }] : []),
              { name: "Run agent", conclusion: startup ? "skipped" : driverConclusion },
              { name: "Redact secrets in logs", conclusion: "failure", started_at: "2026-10-10T10:00:02Z", completed_at: "2026-10-10T10:00:04Z" },
            ],
          },
        ]),
        graphql: vi.fn(),
      };
      const write = vi.spyOn(fs, "writeFileSync");
      try {
        await main();
        const opening = startup || crashed ? /^The workflow recorded a report_incomplete signal; task completion was not confirmed\./ : /^Agent reported that it could not complete the task \(report_incomplete\)\./;
        expect(global.core.setFailed.mock.calls).toEqual([[expect.stringMatching(opening)]]);
        expect(create).toHaveBeenCalledOnce();
        const issue = create.mock.calls[0][0];
        expect(issue.title).toBe(startup ? "[aw] Test Workflow: failed before agent execution started" : "[aw] Test Workflow: failed to redact secrets in logs");
        expect(issue.body).toContain(`failure_cause: ${cause}`);
        expect(issue.body).toMatch(new RegExp(`failure_categories: [^>]*${cause}`));
        expect(issue.body).toContain(`Failing step:** \`${startup ? "Start MCP gateway" : "Redact secrets in logs"}\``);
        expect(issue.body).not.toContain("Reason withheld after redaction failure");
        if (startup) {
          expect(issue.body).not.toContain("secret_redaction_failure");
          expect(issue.body).not.toContain("input_bytes=12");
          expect(global.github.rest.actions.downloadJobLogsForWorkflowRun).not.toHaveBeenCalled();
        } else {
          expect(issue.body).toContain("ERR_VALIDATION: Removed artifact source after secret redaction failed (input_bytes=12)");
          expect(issue.body).not.toContain("No additional engine error was captured");
          if (crashed) expect(issue.body).toContain("Failure classification: driver_crash");
        }
        expect(write).toHaveBeenCalledWith(require("./handle_agent_failure.cjs").FAILURE_CATEGORIES_PATH, expect.stringContaining(`"${cause}"`));
        if (!startup) expect(global.core.summary.addRaw).not.toHaveBeenCalled();
      } finally {
        write.mockRestore();
        vi.unstubAllEnvs();
      }
    });

    it.each([
      ["crash", "TypeError: private-driver-payload\n", "process.exit(139)", 139, "driver_crash", "engine driver crashed"],
      ["outage", "CAPIError: 503 Service Unavailable\n", "process.exit(1)", 1, "engine_outage", "experienced an engine outage"],
    ])("publishes driver exit and classified stderr diagnostics for a simulated %s", async (_kind, finalError, termination, exitCode, failureCause, titleSuffix) => {
      syncRuntimePromptTemplates(import.meta.url);
      const { runProcess } = require("./process_runner.cjs");
      const { buildEmptyOutputOutcome } = require("./empty_output_outcome.cjs");
      const lines = [];
      const result = await runProcess({
        command: process.execPath,
        args: ["-e", `process.stderr.write(${JSON.stringify(`CAPIError: 502 Bad Gateway\n${finalError}`)}, () => { ${termination}; })`],
        logArgs: ["<test-driver>"],
        attempt: 0,
        log: message => lines.push(`[copilot-harness] ${message}`),
        onStderrLine: line => lines.push(line),
      });
      expect(result.exitCode).toBe(exitCode);
      fs.writeFileSync(path.join(tmpDir, "agent_execution_exit_code.txt"), String(result.exitCode));
      fs.writeFileSync(path.join(tmpDir, "agent-stdio.log"), lines.join("\n"));
      const outcome = buildEmptyOutputOutcome([], tmpDir);
      expect(outcome.failureCause).toBe(failureCause);
      const output = path.join(tmpDir, "output.json");
      fs.writeFileSync(
        output,
        JSON.stringify({
          items: [outcome],
          collectorEmptyOutputCause: outcome.reason,
          collectorFailureCause: outcome.failureCause,
          collectorDriverExitCode: outcome.driverExitCode,
        })
      );
      vi.stubEnv("GH_AW_AGENT_OUTPUT", output);
      vi.stubEnv("GH_AW_AGENT_CONCLUSION", "failure");
      vi.stubEnv("GH_AW_FAILURE_REPORT_AS_ISSUE", "true");
      fs.writeFileSync(path.join(promptsDir, "agent_failure_issue.md"), fs.readFileSync(new URL("../md/agent_failure_issue.md", import.meta.url), "utf8"));
      const create = vi.fn().mockResolvedValue({ data: { number: 101, html_url: "https://github.com/owner/repo/issues/101", node_id: "I_101" } });
      global.github = {
        rest: {
          search: { issuesAndPullRequests: vi.fn(async () => ({ data: { total_count: 0, items: [] } })) },
          issues: { create, createComment: vi.fn() },
          pulls: { get: vi.fn() },
          actions: { listJobsForWorkflowRun: vi.fn() },
        },
        paginate: vi.fn(async () => [{ name: "agent", conclusion: "failure", steps: [{ name: "Run agent", conclusion: "failure" }] }]),
        graphql: vi.fn(),
      };
      try {
        await main();
        expect(create).toHaveBeenCalledOnce();
        const { title, body } = create.mock.calls[0][0];
        expect(title).toBe(`[aw] Test Workflow: ${titleSuffix}`);
        expect(body).toContain(`Failure classification: ${failureCause}`);
        expect(body).toContain(`Driver exit code: ${exitCode}`);
        expect(body).toContain("Last engine error lines (summarized");
        expect(body).toContain("Provider server error (HTTP 5xx)");
        expect(body).toContain(
          failureCause === "driver_crash" ? "Last driver stderr summary: Driver execution failed (unhandled JavaScript exception)" : "Last driver stderr summary: Engine error: Provider server error (HTTP 5xx) (capi_server_error)"
        );
        if (failureCause === "driver_crash") {
          expect(body).toContain("Driver exit signal (inferred from exit code): SIGSEGV");
          expect(body).toContain("Driver exit meaning: Terminated by SIGSEGV");
          expect(body).toContain("Driver execution failed (unhandled JavaScript exception)");
        } else {
          expect(body).not.toContain("Failure classification: driver_crash");
        }
        expect(body).not.toContain("private-driver-payload");
      } finally {
        vi.unstubAllEnvs();
      }
    });

    it.each(["GH_AW_MODEL_ENDPOINT_MISMATCH_ERROR", "GH_AW_MODEL_NOT_SUPPORTED_ERROR", "GH_AW_HTTP_400_RESPONSE_ERROR", "GH_AW_AGENTIC_ENGINE_TIMEOUT"])(
      "keeps final driver crash title, cause and details despite historical %s",
      async historicalSignal => {
        syncRuntimePromptTemplates(import.meta.url);
        const output = path.join(tmpDir, "output.json");
        fs.writeFileSync(
          output,
          JSON.stringify({
            items: [{ type: "report_incomplete", reason: "engine_driver_failure", failureCause: "driver_crash", driverExitCode: 139 }],
            collectorEmptyOutputCause: "engine_driver_failure",
            collectorFailureCause: "driver_crash",
            collectorDriverExitCode: 139,
          })
        );
        fs.writeFileSync(path.join(tmpDir, "agent-session.jsonl"), JSON.stringify({ type: "agent.execution", data: { categories: [], errorCodes: [], errorTypes: [], exitCode: 139 } }));
        vi.stubEnv("GH_AW_AGENT_OUTPUT", output);
        vi.stubEnv("GH_AW_AGENT_CONCLUSION", "failure");
        vi.stubEnv("GH_AW_FAILURE_REPORT_AS_ISSUE", "true");
        vi.stubEnv(historicalSignal, "true");
        fs.writeFileSync(path.join(promptsDir, "agent_failure_issue.md"), fs.readFileSync(new URL("../md/agent_failure_issue.md", import.meta.url), "utf8"));
        const create = vi.fn().mockResolvedValue({ data: { number: 101, html_url: "https://github.com/owner/repo/issues/101", node_id: "I_101" } });
        global.github = {
          rest: {
            search: { issuesAndPullRequests: vi.fn(async () => ({ data: { total_count: 0, items: [] } })) },
            issues: { create, createComment: vi.fn() },
            pulls: { get: vi.fn() },
            actions: { listJobsForWorkflowRun: vi.fn() },
          },
          paginate: vi.fn(async () => [{ name: "agent", conclusion: "failure", steps: [{ name: "Run agent", conclusion: "failure" }] }]),
          graphql: vi.fn(),
        };
        try {
          await main();
          expect(global.core.setFailed.mock.calls).toEqual([[expect.stringMatching(/^The workflow recorded a report_incomplete signal; task completion was not confirmed\./)]]);
          expect(create).toHaveBeenCalledOnce();
          const { title, body } = create.mock.calls[0][0];
          expect(title).toBe("[aw] Test Workflow: engine driver crashed");
          expect(body).toContain("failure_cause: driver_crash");
          expect(body).toContain("Failure classification: driver_crash");
          expect(body).toContain("Driver exit code: 139");
          expect(body).toContain("Task Could Not Be Completed");
        } finally {
          vi.unstubAllEnvs();
        }
      }
    );

    it.each(
      ["failure", "success"].flatMap(conclusion =>
        [
          "Runtime checkout repository org/b is not permitted by allowed-repos",
          "Runtime checkout of non-public repository org/b requires checkout.allow-private-repos: true",
          "Public workflows cannot check out non-public repository org/b",
        ].map(message => [conclusion, message])
      )
    )("reports runtime checkout rejection despite empty jobs metadata with conclusion %s: %s", async (conclusion, message) => {
      const output = path.join(tmpDir, "output.json");
      fs.writeFileSync(output, JSON.stringify({ items: [{ type: "noop", message: "Done" }] }));
      vi.stubEnv("GH_AW_AGENT_OUTPUT", output);
      vi.stubEnv("GH_AW_CHECKOUT_ERROR", message);
      vi.stubEnv("GH_AW_AGENT_CONCLUSION", conclusion);
      vi.stubEnv("GH_AW_FAILURE_REPORT_AS_ISSUE", "true");
      vi.stubEnv("GH_AW_UNIFIED_SESSION", "");
      fs.writeFileSync(path.join(promptsDir, "agent_failure_issue.md"), fs.readFileSync(new URL("../md/agent_failure_issue.md", import.meta.url), "utf8"));
      const create = vi.fn().mockResolvedValue({ data: { number: 101, html_url: "https://github.com/owner/repo/issues/101", node_id: "I_101" } });
      global.github = {
        rest: {
          search: { issuesAndPullRequests: vi.fn(async () => ({ data: { total_count: 0, items: [] } })) },
          issues: { create, createComment: vi.fn() },
          pulls: { get: vi.fn() },
          actions: { listJobsForWorkflowRun: vi.fn() },
        },
        paginate: vi.fn(async () => []),
        graphql: vi.fn(),
      };
      try {
        await main();
        expect(create).toHaveBeenCalledOnce();
        const body = create.mock.calls[0][0].body;
        expect(body).toContain("### Runtime Checkout Rejected");
        expect(body).toContain(message);
        expect(body).toContain("failure_categories: agent_failure");
        expect(global.core.setFailed).not.toHaveBeenCalled();
      } finally {
        vi.unstubAllEnvs();
      }
    });

    it("reports an unnamed activation failure when the agent job was skipped", async () => {
      syncRuntimePromptTemplates(import.meta.url);
      const output = path.join(tmpDir, "activation-failure-output.json");
      fs.writeFileSync(output, JSON.stringify({ items: [] }));
      vi.stubEnv("GH_AW_AGENT_OUTPUT", output);
      vi.stubEnv("GH_AW_AGENT_CONCLUSION", "skipped");
      vi.stubEnv("GH_AW_ACTIVATION_RESULT", "failure");
      vi.stubEnv("GH_AW_FAILURE_REPORT_AS_ISSUE", "true");
      vi.stubEnv("GH_AW_FAILURE_CATEGORIES_FILTER", JSON.stringify(["activation_failed"]));
      fs.writeFileSync(path.join(promptsDir, "agent_failure_issue.md"), fs.readFileSync(new URL("../md/agent_failure_issue.md", import.meta.url), "utf8"));

      const create = vi.fn().mockResolvedValue({ data: { number: 101, html_url: "https://github.com/owner/repo/issues/101", node_id: "I_101" } });
      global.github = {
        rest: {
          search: { issuesAndPullRequests: vi.fn(async () => ({ data: { total_count: 0, items: [] } })) },
          issues: { create, createComment: vi.fn() },
          pulls: { get: vi.fn() },
          actions: { listJobsForWorkflowRun: vi.fn() },
        },
        paginate: vi.fn(async () => [{ name: "agent", conclusion: "skipped", steps: [{ name: "Run agent", conclusion: "skipped" }] }]),
        graphql: vi.fn(),
      };

      try {
        await main();
        expect(create).toHaveBeenCalledOnce();
        const { title, body } = create.mock.calls[0][0];
        expect(title).toBe("[aw] Test Workflow: activation failed");
        expect(body).toContain("failure_categories: activation_failed");
        expect(body).toContain("Activation job failed before the agent started");
        expect(body).toContain("[workflow run](https://github.com/owner/repo/actions/runs/123456)");
        expect(body).toContain("Set up job");
        expect(body).toContain("checkout steps");
      } finally {
        vi.unstubAllEnvs();
      }
    });

    it("keeps a named activation guardrail failure in its existing category", async () => {
      syncRuntimePromptTemplates(import.meta.url);
      const output = path.join(tmpDir, "lockdown-failure-output.json");
      fs.writeFileSync(output, JSON.stringify({ items: [] }));
      vi.stubEnv("GH_AW_AGENT_OUTPUT", output);
      vi.stubEnv("GH_AW_AGENT_CONCLUSION", "skipped");
      vi.stubEnv("GH_AW_ACTIVATION_RESULT", "failure");
      vi.stubEnv("GH_AW_LOCKDOWN_CHECK_FAILED", "true");
      vi.stubEnv("GH_AW_FAILURE_REPORT_AS_ISSUE", "true");
      fs.writeFileSync(path.join(promptsDir, "agent_failure_issue.md"), fs.readFileSync(new URL("../md/agent_failure_issue.md", import.meta.url), "utf8"));

      const create = vi.fn().mockResolvedValue({ data: { number: 101, html_url: "https://github.com/owner/repo/issues/101", node_id: "I_101" } });
      global.github = {
        rest: {
          search: { issuesAndPullRequests: vi.fn(async () => ({ data: { total_count: 0, items: [] } })) },
          issues: { create, createComment: vi.fn() },
          pulls: { get: vi.fn() },
          actions: { listJobsForWorkflowRun: vi.fn() },
        },
        paginate: vi.fn(async () => [{ name: "agent", conclusion: "skipped", steps: [{ name: "Run agent", conclusion: "skipped" }] }]),
        graphql: vi.fn(),
      };

      try {
        await main();
        expect(create).toHaveBeenCalledOnce();
        const { title, body } = create.mock.calls[0][0];
        expect(title).toBe("[aw] Test Workflow: failed lockdown check");
        expect(body).toContain("failure_categories: lockdown_check_failed");
        expect(body).not.toContain("activation_failed");
      } finally {
        vi.unstubAllEnvs();
      }
    });

    it("does not report activation failure when activation was skipped", async () => {
      const output = path.join(tmpDir, "skipped-activation-output.json");
      fs.writeFileSync(output, JSON.stringify({ items: [] }));
      vi.stubEnv("GH_AW_AGENT_OUTPUT", output);
      vi.stubEnv("GH_AW_AGENT_CONCLUSION", "skipped");
      vi.stubEnv("GH_AW_ACTIVATION_RESULT", "skipped");
      const create = vi.fn();
      global.github = { rest: { issues: { create } } };

      try {
        await main();
        expect(global.core.info).toHaveBeenCalledWith(expect.stringContaining("skipping failure handling"));
        expect(create).not.toHaveBeenCalled();
      } finally {
        vi.unstubAllEnvs();
      }
    });

    it("adds a comment only when the existing issue metadata matches exactly", async () => {
      const createCommentMock = vi.fn(async () => ({ data: { id: 1001 } }));
      const createIssueMock = vi.fn();

      global.github = {
        rest: {
          search: {
            issuesAndPullRequests: vi.fn(async ({ q }) => {
              if (q.includes("is:pr")) {
                return { data: { total_count: 0, items: [] } };
              }
              return {
                data: {
                  total_count: 1,
                  items: [
                    {
                      number: 42,
                      html_url: "https://github.com/owner/repo/issues/42",
                      body: buildExistingIssueBody({ branch: "feature/current", categories: ["missing_safe_outputs"] }),
                    },
                  ],
                },
              };
            }),
          },
          issues: {
            create: createIssueMock,
            createComment: createCommentMock,
          },
          pulls: { get: vi.fn() },
        },
        graphql: vi.fn(),
      };

      await main();

      expect(createCommentMock).toHaveBeenCalledOnce();
      expect(createIssueMock).not.toHaveBeenCalled();
    });

    it.each([
      { name: "legacy all_suspended receipt adds no hold notice", role: "serve", reason: "all_suspended" },
      { name: "observe all_suspended receipt adds no hold notice", role: "observe", reuse: true, reason: "all_suspended" },
      { name: "other reason", role: "serve", reason: "no_challenger" },
      { name: "no receipt" },
      { name: "unprotected receipt", role: "serve", receiptPath: "sandbox/firewall-audit-logs/api-proxy-logs/adaptive-selection.jsonl" },
      {
        name: "collector outage overrides the record grade",
        agentConclusion: "failure",
        outcome: "skip",
        evalEvents: [{ id: "routing_environment", answer: "NO" }],
      },
      {
        name: "streak without a judge answer",
        agentConclusion: "failure",
        outcome: "failure",
        streak: { failures: 3, excused: 1, models: ["alpha", "beta"] },
        judgeSentence: "This workflow failed 3 runs in a row on 2 models (alpha, beta). 1 failure was outside the model's control. The workflow itself probably needs a fix.",
      },
      {
        name: "confirmed threat overrides an excuse",
        agentConclusion: "failure",
        outcome: "failure",
        threat: true,
        evalEvents: [{ id: "routing_environment", answer: "YES" }],
        judgeSentence: "Adaptive routing classified this as a model failure.",
      },
      {
        name: "failed agent with environment YES",
        agentConclusion: "failure",
        evalEvents: [{ id: "routing_environment", answer: "YES" }],
        judgeSentence: "The routing judge thinks this failure was outside the model's control, so the workflow itself probably needs a fix.",
      },
      {
        name: "failed agent with environment NO despite access and prerequisite observations",
        agentConclusion: "failure",
        evalEvents: [{ id: "routing_environment", answer: "NO", observations: { access: "YES", prereq: "YES", policy: "NO", delivery: "NO", recovered: "NO", gap: "YES", progress: "NO", limit: "NO", noop: "NO" } }],
        judgeSentence: "Adaptive routing classified this as a model failure.",
      },
      {
        name: "last trusted environment answer wins",
        agentConclusion: "failure",
        evalEvents: [
          { id: "routing_environment", answer: "YES" },
          { id: "routing_environment", answer: "NO" },
          { id: "routing_environment", answer: "YES", component: "agent" },
        ],
        judgeSentence: "Adaptive routing classified this as a model failure.",
      },
      {
        name: "failed agent with environment UNKNOWN",
        agentConclusion: "failure",
        evalEvents: [{ id: "routing_environment", answer: "UNKNOWN" }],
      },
      {
        name: "failed agent with no environment answer",
        agentConclusion: "failure",
        evalEvents: [],
      },
      {
        name: "failed agent with untrusted provenance",
        agentConclusion: "failure",
        evalEvents: [
          { id: "routing_environment", answer: "YES", component: "agent" },
          { id: "routing_environment", answer: "NO", phase: "agent" },
        ],
      },
      {
        name: "successful agent whose later step failed",
        agentConclusion: "success",
        evalEvents: [{ id: "routing_environment", answer: "YES" }],
      },
      {
        name: "legacy all_suspended receipt with environment YES reports only judge sentence",
        role: "serve",
        agentConclusion: "failure",
        evalEvents: [{ id: "routing_environment", answer: "YES" }],
        judgeSentence: "The routing judge thinks this failure was outside the model's control, so the workflow itself probably needs a fix.",
      },
    ])(
      "reports adaptive routing judge views without hold notices ($name)",
      async ({ role, reuse, reason = "all_suspended", receiptPath = "sandbox/firewall/logs/api-proxy-logs/adaptive-selection.jsonl", agentConclusion, evalEvents = [], judgeSentence, outcome, threat, streak }) => {
        const session = path.join(tmpDir, "aw_session.jsonl");
        /** @type {unknown[]} */
        const events = [{ type: "session.format", data: { version: 1 }, provenance: { component: "collector", phase: "conclusion", path: "usage/aw_session.jsonl", index: 0 } }];
        if (role) {
          events.push({
            type: "firewall.routing_learning",
            data: { role, reason, selected: "github-copilot/model-a@low", would: role === "observe" ? "github-copilot/model-b@high" : null },
            provenance: { component: "firewall", phase: "agent", path: receiptPath, index: 0 },
          });
        }
        if (outcome) events.push({ type: "routing.observation", data: { outcome, ...(outcome === "skip" ? { reason: "infrastructure" } : {}) }, provenance: { component: "collector", phase: "conclusion" } });
        if (streak) events.push({ type: "execution.result", data: { failureStreak: streak }, provenance: { component: "execution", phase: "evals", path: "evals/execution.json" } });
        if (threat) events.push({ type: "detection.result", data: { reason: "threat_detected" }, provenance: { component: "detection", phase: "detection", path: "usage/detection/detection_result.json" } });
        for (const [index, ev] of evalEvents.entries()) {
          events.push({
            type: "eval.result",
            data: { id: ev.id, answer: ev.answer, observations: ev.observations },
            provenance: { component: ev.component ?? "eval", phase: ev.phase ?? "evals", path: "evals/evals.jsonl", index },
          });
        }
        fs.writeFileSync(session, events.map(event => JSON.stringify(event)).join("\n"));
        vi.stubEnv("GH_AW_UNIFIED_SESSION", session);
        if (agentConclusion !== undefined) vi.stubEnv("GH_AW_AGENT_CONCLUSION", agentConclusion);
        if (agentConclusion === "success") {
          // Trigger a post-agent failure so the failure issue is still created.
          vi.stubEnv("GH_AW_CODE_PUSH_FAILURE_ERRORS", "failed to push branch");
        }
        for (const template of ["agent_failure_issue.md", "agent_failure_comment.md"]) {
          fs.writeFileSync(path.join(promptsDir, template), fs.readFileSync(new URL(`../md/${template}`, import.meta.url), "utf8"));
        }
        const create = vi.fn().mockResolvedValue({ data: { number: 101, html_url: "https://github.com/owner/repo/issues/101", node_id: "I_101" } });
        const createComment = vi.fn().mockResolvedValue({ data: { id: 1001 } });
        global.github = {
          rest: {
            search: {
              issuesAndPullRequests: vi.fn(async ({ q }) => ({
                data: {
                  items: reuse && q.includes("is:issue") ? [{ number: 42, html_url: "https://github.com/owner/repo/issues/42", body: buildExistingIssueBody({ branch: "feature/current", categories: ["missing_safe_outputs"] }) }] : [],
                },
              })),
            },
            issues: { create, createComment },
            pulls: { get: vi.fn() },
          },
          graphql: vi.fn(),
        };
        try {
          await main();
          const publish = reuse ? createComment : create;
          expect(publish).toHaveBeenCalledOnce();
          const { body } = publish.mock.calls[0][0];
          expect(body).not.toContain("gh aw routing status");
          expect(body).not.toContain("Adaptive routing is holding");
          expect(body).not.toMatch(/access: YES|prereq: YES|"observations"/);
          if (judgeSentence) {
            expect(body).toContain(`> [!NOTE]\n> ${judgeSentence}`);
          } else {
            expect(body).not.toContain("The routing judge thinks this failure");
            expect(body).not.toContain("Adaptive routing classified");
          }
          expect(body).not.toContain("{adaptive_routing_context}");
        } finally {
          vi.unstubAllEnvs();
        }
      }
    );

    it.each([false, true])("publishes unified mismatch context and grouping in a failure report (reuse=%s)", async reuse => {
      const mismatch = {
        category: "model_endpoint_mismatch",
        phase: "startup",
        configured_model: "model-alias",
        resolved_model: "model-resolved",
        wire_api: "responses",
        wire_api_source: "engine",
        supported_endpoints: ["/chat/completions"],
        detail: "Unsupported model API",
        fix: "Select a compatible model",
      };
      fs.mkdirSync(path.join(tmpDir, "usage"), { recursive: true });
      fs.writeFileSync(
        path.join(tmpDir, "usage/aw_session.jsonl"),
        [
          { type: "session.format", data: { version: 1 }, provenance: { component: "collector", phase: "conclusion", path: "usage/aw_session.jsonl", index: 0 } },
          { type: "model_endpoint.mismatch", data: mismatch, provenance: { component: "model_endpoint", phase: "startup", path: "agent/model-endpoint-mismatch.json", index: 0 } },
        ]
          .map(event => JSON.stringify(event))
          .join("\n")
      );
      const output = path.join(tmpDir, "output.json");
      fs.writeFileSync(output, JSON.stringify({ items: [{ type: "create_issue", title: "Result", body: "Done" }] }));
      process.env.GH_AW_AGENT_CONCLUSION = "failure";
      process.env.GH_AW_FAILURE_REPORT_AS_ISSUE = "true";
      vi.stubEnv("GH_AW_AGENT_OUTPUT", output);
      vi.stubEnv("GH_AW_UNIFIED_SESSION", "");
      for (const template of ["agent_failure_issue.md", "agent_failure_comment.md"]) {
        fs.writeFileSync(path.join(promptsDir, template), fs.readFileSync(new URL(`../md/${template}`, import.meta.url), "utf8"));
      }
      const create = vi.fn().mockResolvedValue({ data: { number: 101, html_url: "https://github.com/owner/repo/issues/101", node_id: "I_101" } });
      const createComment = vi.fn().mockResolvedValue({ data: { id: 1001 } });
      global.github = {
        rest: {
          search: {
            issuesAndPullRequests: vi.fn(async ({ q }) => ({
              data: {
                total_count: reuse && q.includes("is:issue") ? 1 : 0,
                items:
                  reuse && q.includes("is:issue")
                    ? [
                        {
                          number: 42,
                          html_url: "https://github.com/owner/repo/issues/42",
                          body: buildExistingIssueBody({ branch: "feature/current", categories: ["model_endpoint_mismatch"] }),
                        },
                      ]
                    : [],
              },
            })),
          },
          issues: { create, createComment },
          pulls: { get: vi.fn() },
        },
        graphql: vi.fn(),
      };
      try {
        await main();
        const called = reuse ? createComment : create;
        expect(called).toHaveBeenCalledOnce();
        const body = called.mock.calls[0][0].body;
        expect(body).toContain("**Model/Endpoint Mismatch**");
        expect(body).toContain("Cause: Unsupported model API");
        expect(body).toContain("Fix: Select a compatible model");
        expect(body).not.toContain("{model_endpoint_mismatch_context}");
        if (!reuse) expect(body).toContain("failure_categories: model_endpoint_mismatch");
      } finally {
        vi.unstubAllEnvs();
      }
    });

    it.each(["endpoint", "unavailable"])("reports a startup model %s error instead of the collector's engine outage when no session or terminal output exists", async kind => {
      fs.mkdirSync(path.join(tmpDir, "agent"), { recursive: true });
      fs.writeFileSync(
        path.join(tmpDir, "agent/model-endpoint-mismatch.json"),
        JSON.stringify({
          category: "model_endpoint_mismatch",
          phase: "startup",
          configured_model: "gpt-5.6-luna",
          resolved_model: "gpt-5.6-luna",
          wire_api: "completions",
          wire_api_source: "override",
          supported_endpoints: ["/responses", "ws:/responses"],
          detail: "Model gpt-5.6-luna does not support /chat/completions",
          fix: "Pin a compatible model, remove the COPILOT_PROVIDER_WIRE_API override, or upgrade gh-aw.",
        })
      );
      const output = path.join(tmpDir, "agent_output.json");
      fs.writeFileSync(
        output,
        JSON.stringify({
          items: [
            {
              type: "report_incomplete",
              reason: "engine_driver_failure",
              failureCause: "engine_outage",
              driverExitCode: 1,
              retryCount: 0,
              details:
                "Agent finished without emitting a terminal safe output; task completion could not be confirmed.\nDriver exit code: 1. The engine driver exited before a terminal safe output was recorded.\nFailure classification: engine_outage\nLast engine error type: unknown\nRetry attempts observed: 0",
            },
          ],
          errors: [],
          collectorEmptyOutputCause: "engine_driver_failure",
          collectorFailureCause: "engine_outage",
          collectorDriverExitCode: 1,
          collectorRetryCount: 0,
        })
      );
      process.env.GH_AW_AGENT_CONCLUSION = "failure";
      process.env.GH_AW_FAILURE_REPORT_AS_ISSUE = "true";
      vi.stubEnv("GH_AW_AGENT_OUTPUT", output);
      vi.stubEnv("GH_AW_UNIFIED_SESSION", "");
      vi.stubEnv("GH_AW_MODEL_ENDPOINT_MISMATCH_ERROR", kind === "endpoint" ? "true" : "false");
      vi.stubEnv("GH_AW_MODEL_NOT_SUPPORTED_ERROR", kind === "unavailable" ? "true" : "false");
      if (kind === "unavailable") fs.rmSync(path.join(tmpDir, "agent/model-endpoint-mismatch.json"));
      fs.writeFileSync(path.join(promptsDir, "model_not_supported_error.md"), fs.readFileSync(new URL("../md/model_not_supported_error.md", import.meta.url), "utf8"));
      for (const template of ["agent_failure_issue.md", "agent_failure_comment.md"]) {
        fs.writeFileSync(path.join(promptsDir, template), fs.readFileSync(new URL(`../md/${template}`, import.meta.url), "utf8"));
      }
      const create = vi.fn().mockResolvedValue({ data: { number: 101, html_url: "https://github.com/owner/repo/issues/101", node_id: "I_101" } });
      const createComment = vi.fn().mockResolvedValue({ data: { id: 1001 } });
      global.github = {
        rest: {
          search: { issuesAndPullRequests: vi.fn(async () => ({ data: { total_count: 0, items: [] } })) },
          issues: { create, createComment },
          pulls: { get: vi.fn() },
          actions: { listJobsForWorkflowRun: vi.fn() },
        },
        paginate: vi.fn(async () => [{ name: "agent", conclusion: "failure", steps: [] }]),
        graphql: vi.fn(),
      };
      try {
        await main();
        expect(create).toHaveBeenCalledOnce();
        const { title, body } = create.mock.calls[0][0];
        if (kind === "endpoint") {
          expect(title).toContain("model/endpoint mismatch");
          expect(body).toContain("**Model/Endpoint Mismatch**");
          expect(body).toContain("Cause: Model gpt-5.6-luna does not support /chat/completions");
          expect(body).toContain("Fix: Pin a compatible model, remove the COPILOT_PROVIDER_WIRE_API override, or upgrade gh-aw.");
          expect(body).toContain("model_endpoint_mismatch");
        } else {
          expect(title).toContain("unavailable configured model");
          expect(body).toContain("Model Not Supported");
          expect(body).toContain("model_not_supported_error");
        }
        expect(body).not.toContain("engine_outage");
        expect(body).not.toContain("Last engine error type: unknown");
      } finally {
        vi.unstubAllEnvs();
      }
    });

    it("reports a startup mismatch together with failed-step diagnostics when step data is available", async () => {
      fs.mkdirSync(path.join(tmpDir, "agent"), { recursive: true });
      fs.writeFileSync(
        path.join(tmpDir, "agent/model-endpoint-mismatch.json"),
        JSON.stringify({
          category: "model_endpoint_mismatch",
          phase: "startup",
          configured_model: "gpt-5.6-luna",
          resolved_model: "gpt-5.6-luna",
          wire_api: "completions",
          wire_api_source: "override",
          supported_endpoints: ["/responses"],
          detail: "Model gpt-5.6-luna does not support /chat/completions",
          fix: "Remove the COPILOT_PROVIDER_WIRE_API override.",
        })
      );
      const output = path.join(tmpDir, "agent_output.json");
      fs.writeFileSync(
        output,
        JSON.stringify({
          items: [{ type: "report_incomplete", reason: "engine_driver_failure", failureCause: "engine_outage", driverExitCode: 1, retryCount: 0, details: "Failure classification: engine_outage" }],
          errors: [],
          collectorEmptyOutputCause: "engine_driver_failure",
          collectorFailureCause: "engine_outage",
          collectorDriverExitCode: 1,
          collectorRetryCount: 0,
        })
      );
      process.env.GH_AW_AGENT_CONCLUSION = "failure";
      process.env.GH_AW_FAILURE_REPORT_AS_ISSUE = "true";
      vi.stubEnv("GH_AW_AGENT_OUTPUT", output);
      vi.stubEnv("GH_AW_UNIFIED_SESSION", "");
      vi.stubEnv("GH_AW_MODEL_ENDPOINT_MISMATCH_ERROR", "true");
      for (const template of ["agent_failure_issue.md", "agent_failure_comment.md"]) {
        fs.writeFileSync(path.join(promptsDir, template), fs.readFileSync(new URL(`../md/${template}`, import.meta.url), "utf8"));
      }
      const create = vi.fn().mockResolvedValue({ data: { number: 101, html_url: "https://github.com/owner/repo/issues/101", node_id: "I_101" } });
      global.github = {
        rest: {
          search: { issuesAndPullRequests: vi.fn(async () => ({ data: { total_count: 0, items: [] } })) },
          issues: { create, createComment: vi.fn() },
          pulls: { get: vi.fn() },
          actions: { listJobsForWorkflowRun: vi.fn() },
        },
        paginate: vi.fn(async () => [{ id: 456, name: "agent", conclusion: "failure", steps: [{ name: "Run agent", conclusion: "failure" }] }]),
        request: vi.fn().mockResolvedValue({ data: "Error: agent-generated step log" }),
        graphql: vi.fn(),
      };
      try {
        await main();
        expect(create).toHaveBeenCalledOnce();
        const { title, body } = create.mock.calls[0][0];
        expect(title).toContain("model/endpoint mismatch");
        expect(body).toContain("**Model/Endpoint Mismatch**");
        expect(body).toContain("Cause: Model gpt-5.6-luna does not support /chat/completions");
        expect(body).toContain("Fix: Remove the COPILOT_PROVIDER_WIRE_API override.");
        expect(body).toContain("failure_categories: model_endpoint_mismatch");
        expect(body).toContain("### Failure Diagnostics");
        expect(body).toContain("**Agent job conclusion:** `failure`");
        expect(body).toContain("**Failing step:** `Run agent`");
        expect(body).toContain("The model/endpoint mismatch above is the classified cause.");
        expect(body.indexOf("**Model/Endpoint Mismatch**")).toBeLessThan(body.indexOf("### Failure Diagnostics"));
        expect(body).not.toContain("engine_outage");
        expect(body).not.toContain("engine_driver_failure");
        expect(body).not.toContain("agent-generated step log");
      } finally {
        vi.unstubAllEnvs();
      }
    });

    it("does not file a failure issue for a recovered sub-agent mismatch in a successful run", async () => {
      const output = path.join(tmpDir, "agent_output.json");
      fs.writeFileSync(output, JSON.stringify({ items: [{ type: "create_issue", title: "Result", body: "Done" }], errors: [] }));
      process.env.GH_AW_AGENT_CONCLUSION = "success";
      process.env.GH_AW_FAILURE_REPORT_AS_ISSUE = "true";
      vi.stubEnv("GH_AW_AGENT_OUTPUT", output);
      vi.stubEnv("GH_AW_UNIFIED_SESSION", "");
      vi.stubEnv("GH_AW_MODEL_ENDPOINT_MISMATCH_ERROR", "true");
      const create = vi.fn();
      const createComment = vi.fn();
      const search = vi.fn(async () => ({ data: { total_count: 0, items: [] } }));
      global.github = {
        rest: {
          search: { issuesAndPullRequests: search },
          issues: { create, createComment },
          pulls: { get: vi.fn() },
        },
        graphql: vi.fn(),
      };
      try {
        await main();
        expect(create).not.toHaveBeenCalled();
        expect(createComment).not.toHaveBeenCalled();
        expect(search).not.toHaveBeenCalled();
      } finally {
        vi.unstubAllEnvs();
      }
    });

    it.each(["&amp;#38;#96;", "&\x00#96;", "&<!-- hidden -->#96;"])("omits agent-generated diagnostics from the final posted failure comment: %s", async entity => {
      const template = "{report_incomplete_context}{missing_data_context}{missing_tool_context}{permission_denied_context}{tool_denials_exceeded_context}{engine_failure_context}";
      fs.writeFileSync(path.join(promptsDir, "agent_failure_comment.md"), template);
      const outputPath = path.join(tmpDir, "agent_output.json");
      const payload = `${entity.repeat(3)}\n# untrusted heading\n${entity.repeat(3)}`;
      fs.writeFileSync(
        outputPath,
        JSON.stringify({
          items: [
            { type: "report_incomplete", reason: "private-agent-reason", details: payload },
            { type: "missing_data", data_type: "private-data-type", reason: "private-data-reason" },
            { type: "missing_tool", tool: "private-tool-name", reason: "private-tool-reason", alternatives: "private-tool-alternative" },
          ],
        })
      );
      vi.stubEnv("GH_AW_AGENT_OUTPUT", outputPath);
      const createCommentMock = vi.fn(async () => ({ data: { id: 1001 } }));
      global.github = {
        rest: {
          search: {
            issuesAndPullRequests: vi.fn(async ({ q }) => ({
              data: {
                total_count: q.includes("is:pr") ? 0 : 1,
                items: q.includes("is:pr") ? [] : [{ number: 42, body: buildExistingIssueBody({ branch: "feature/current", categories: ["missing_data", "missing_tool", "report_incomplete"] }) }],
              },
            })),
          },
          issues: { create: vi.fn(), createComment: createCommentMock },
          pulls: { get: vi.fn() },
        },
        graphql: vi.fn(),
      };
      try {
        await main();
        expect(createCommentMock).toHaveBeenCalledOnce();
        const body = createCommentMock.mock.calls[0][0].body;
        expect(body).toContain("The workflow recorded a `report_incomplete` signal");
        expect(body).not.toContain("# untrusted heading");
        expect(body).not.toContain("infrastructure_error");
        expect(body).not.toContain("private-agent-reason");
        expect(body).not.toContain("private-data");
        expect(body).not.toContain("private-tool");
        expect(body).toContain("Completion signal: agent reported incomplete");
        expect(body).toContain("Safe-output persistence: not recorded");
      } finally {
        vi.unstubAllEnvs();
      }
    });

    function stubCleanExitOutput(item) {
      const outputPath = path.join(tmpDir, "agent_output.json");
      fs.writeFileSync(outputPath, JSON.stringify({ items: [item] }));
      vi.stubEnv("GH_AW_AGENT_OUTPUT", outputPath);
      vi.stubEnv("GH_AW_AGENT_CONCLUSION", "success");
      vi.stubEnv("GH_AW_FAILURE_REPORT_AS_ISSUE", "false");
      vi.stubEnv("GH_AW_DETECTION_ACCEPTED", undefined);
      vi.stubEnv("GH_AW_DETECTION_CONCLUSION", undefined);
      global.context.runId = 123456;
      global.github = {
        rest: {
          search: { issuesAndPullRequests: vi.fn(async () => ({ data: { total_count: 0, items: [] } })) },
          issues: { create: vi.fn(), createComment: vi.fn() },
        },
        graphql: vi.fn(),
      };
    }

    const incompleteReport = { type: "report_incomplete", reason: "Required compilation and validation cannot run within the configured build-resource permissions.", details: "private-build-diagnostics" };
    const gatewayDenial = { direction: "IN", event: "rpc_response", server_id: "github", payload: { error: { code: -32006, message: "private-gateway-error", data: { details: "private-pr-content" } } } };
    function gatewayRpcPath() {
      return path.join(tmpDir, "mcp-logs", "rpc-messages.jsonl");
    }

    function writeGatewayRpc(content) {
      const file = gatewayRpcPath();
      fs.mkdirSync(path.dirname(file), { recursive: true });
      fs.writeFileSync(file, content);
    }

    function expectIncompleteFailure() {
      expect(global.core.setFailed).toHaveBeenCalledExactlyOnceWith(
        "Agent reported that it could not complete the task (report_incomplete). A successful agent job does not confirm task completion. Signal source: explicit agent report (not a collector fallback). The conclusion job summary withholds the agent-declared reason because detection did not approve it. Inspect agent_output.json in the agent artifact or run gh aw audit 123456 for runtime evidence."
      );
      expect(global.core.summary.write).toHaveBeenCalled();
      expect(global.github.rest.issues.create).not.toHaveBeenCalled();
      const summary = JSON.stringify(global.core.summary.addRaw.mock.calls);
      expect(summary).toContain("Task Could Not Be Completed");
      return summary;
    }

    it.each([
      [1, "1 gateway denial"],
      [2, "2 gateway denials"],
      [1001, "at least 1000 gateway denials"],
    ])("reports %s recorded integrity denials without exposing payloads", async (count, quantity) => {
      writeGatewayRpc(`not JSON\n${`${JSON.stringify(gatewayDenial)}\n`.repeat(count)}`);
      stubCleanExitOutput(incompleteReport);
      try {
        await main();
        const summary = expectIncompleteFailure();
        expect(summary).toContain("Gateway integrity denials");
        expect(summary).toContain(`Recorded ${quantity} for content below the minimum integrity threshold.`);
        expect(summary).toContain("This does not establish why the task was incomplete.");

        const logs = JSON.stringify([...global.core.info.mock.calls, ...global.core.warning.mock.calls, ...global.core.setFailed.mock.calls]);
        for (const privateText of ["build-resource permissions", "private-build-diagnostics", "private-gateway-error", "private-pr-content"]) {
          expect(logs).not.toContain(privateText);
          expect(summary).not.toContain(privateText);
        }
      } finally {
        vi.unstubAllEnvs();
      }
    });

    it.each([
      { name: "is missing", prepare: () => {} },
      { name: "has no denials", prepare: () => writeGatewayRpc(`${JSON.stringify({ ...gatewayDenial, payload: { result: {} } })}\n`) },
    ])("omits the gateway section without warning when the RPC log $name", async ({ prepare }) => {
      prepare();
      stubCleanExitOutput(incompleteReport);
      try {
        await main();
        expect(expectIncompleteFailure()).not.toContain("Gateway integrity denials");
      } finally {
        vi.unstubAllEnvs();
      }
    });

    it("does not fall back to raw gateway records when the unified session is unreadable", async () => {
      writeGatewayRpc(`${JSON.stringify(gatewayDenial)}\n`);
      stubCleanExitOutput(incompleteReport);
      vi.stubEnv("GH_AW_UNIFIED_SESSION", tmpDir);
      try {
        await main();
        expect(global.core.debug).toHaveBeenCalledWith("Unified session unavailable for failure classification");
        expect(expectIncompleteFailure()).not.toContain("Gateway integrity denials");
      } finally {
        vi.unstubAllEnvs();
      }
    });

    it("uses serialized unified session evidence rather than raw gateway records", async () => {
      writeGatewayRpc(`${JSON.stringify(gatewayDenial)}\n`.repeat(3));
      const session = path.join(tmpDir, "session.jsonl");
      const header = { type: "session.format", data: { version: 1 }, provenance: { component: "collector", phase: "conclusion", path: "usage/aw_session.jsonl", index: 0 } };
      const denial = { type: "mcp.rpc.response", data: { integrityBelowMinimum: true }, provenance: { component: "mcp", phase: "agent", path: "mcp-logs/rpc-messages.jsonl", index: 0 } };
      fs.writeFileSync(
        session,
        [
          header,
          denial,
          { ...denial, provenance: { ...denial.provenance, component: "agent" } },
          { ...denial, provenance: { ...denial.provenance, phase: "detection" } },
          { ...denial, provenance: { ...denial.provenance, path: "mcp-logs/gateway.jsonl" } },
          { ...denial, data: null },
          { ...denial, provenance: null },
        ]
          .map(event => JSON.stringify(event))
          .join("\n")
      );
      stubCleanExitOutput(incompleteReport);
      vi.stubEnv("GH_AW_UNIFIED_SESSION", session);
      try {
        await main();
        expect(expectIncompleteFailure()).toContain("Recorded 1 gateway denial");
      } finally {
        vi.unstubAllEnvs();
      }
    });

    it("does not summarize recorded gateway denials or fail a successful noop", async () => {
      writeGatewayRpc(`${JSON.stringify(gatewayDenial)}\n`);
      stubCleanExitOutput({ type: "noop" });
      try {
        await main();
        expect(global.core.setFailed).not.toHaveBeenCalled();
        expect(global.core.summary.addRaw).not.toHaveBeenCalled();
      } finally {
        vi.unstubAllEnvs();
      }
    });

    it("points to the agent artifact when secret redaction suppresses the summary", async () => {
      const outputPath = path.join(tmpDir, "agent_output.json");
      fs.writeFileSync(outputPath, JSON.stringify({ items: [{ type: "report_incomplete", reason: "safe but unverified reason", details: "private-redaction-details" }] }));
      vi.stubEnv("GH_AW_AGENT_OUTPUT", outputPath);
      vi.stubEnv("GH_AW_AGENT_CONCLUSION", "success");
      vi.stubEnv("GH_AW_FAILURE_REPORT_AS_ISSUE", "false");
      global.context.runId = 123456;
      global.github = {
        rest: {
          actions: {
            listJobsForWorkflowRun: vi.fn(),
            downloadJobLogsForWorkflowRun: vi.fn().mockResolvedValue({ data: "" }),
          },
          search: { issuesAndPullRequests: vi.fn(async () => ({ data: { total_count: 0, items: [] } })) },
          issues: { create: vi.fn(), createComment: vi.fn() },
        },
        paginate: vi.fn(async () => [
          {
            id: 456,
            name: "agent",
            conclusion: "failure",
            steps: [
              { name: "Run agent", conclusion: "success" },
              { name: "Redact secrets in logs", conclusion: "failure", started_at: "2026-10-10T10:00:02Z", completed_at: "2026-10-10T10:00:04Z" },
            ],
          },
        ]),
        graphql: vi.fn(),
      };

      try {
        await main();
        const diagnostic = global.core.setFailed.mock.calls[0][0];
        expect(diagnostic).toContain("summary was suppressed because secret redaction failed");
        expect(diagnostic).toContain("agent_output.json in the agent artifact");
        expect(diagnostic).not.toContain("check the conclusion job summary");
        expect(diagnostic).not.toContain("safe but unverified reason");
        expect(diagnostic).not.toContain("private-redaction-details");
        expect(global.core.summary.addRaw).not.toHaveBeenCalled();
        expect(global.github.rest.issues.create).not.toHaveBeenCalled();
      } finally {
        vi.unstubAllEnvs();
      }
    });

    it.each([{}, " "])("does not write an empty incomplete-result summary for invalid reason %s", async reason => {
      const outputPath = path.join(tmpDir, "agent_output.json");
      fs.writeFileSync(outputPath, JSON.stringify({ items: [{ type: "report_incomplete", reason }] }));
      vi.stubEnv("GH_AW_AGENT_OUTPUT", outputPath);
      vi.stubEnv("GH_AW_AGENT_CONCLUSION", "success");
      vi.stubEnv("GH_AW_FAILURE_REPORT_AS_ISSUE", "false");
      global.context.runId = 123456;
      global.github = {
        rest: {
          search: { issuesAndPullRequests: vi.fn(async () => ({ data: { total_count: 0, items: [] } })) },
          issues: { create: vi.fn(), createComment: vi.fn() },
        },
        graphql: vi.fn(),
      };

      try {
        await main();
        expect(global.core.summary.addRaw).not.toHaveBeenCalled();
        expect(global.core.summary.write).not.toHaveBeenCalled();
        expect(global.core.setFailed).toHaveBeenCalledOnce();
        const diagnostic = global.core.setFailed.mock.calls[0][0];
        expect(diagnostic).toContain("report_incomplete signal had no usable reason");
        expect(diagnostic).toContain("agent_output.json in the agent artifact");
        expect(diagnostic).toContain("gh aw audit 123456");
        expect(diagnostic).not.toContain("conclusion job summary");
      } finally {
        vi.unstubAllEnvs();
      }
    });

    it.each([false, true, "disabled"])("deduplicates missing-output notices by workflow and reports the cause (existing issue: %s)", async existingIssue => {
      const template = "{report_incomplete_context}{missing_data_context}{missing_tool_context}{permission_denied_context}{engine_failure_context}";
      fs.writeFileSync(path.join(promptsDir, "agent_failure_issue.md"), "{agent_report_context}{runtime_diagnostics_context}" + template);
      fs.writeFileSync(path.join(promptsDir, "agent_failure_comment.md"), template);
      const outputPath = path.join(tmpDir, "agent_output.json");
      fs.writeFileSync(
        outputPath,
        JSON.stringify({
          collectorEmptyOutputCause: "missing_terminal_safe_output",
          collectorFailureCause: "missing_terminal_safe_output",
          items: [
            { type: "report_incomplete", reason: "missing_terminal_safe_output", details: "private-agent-details\nDriver exit code: 255" },
            { type: "report_incomplete", reason: "Required API is unavailable", failureCause: "engine_outage", details: "private-diagnostics" },
            { type: "missing_data", data_type: "private-data", reason: "private-data-reason" },
            { type: "missing_tool", tool: "private-tool", reason: "private-tool-reason" },
          ],
        })
      );
      fs.writeFileSync(path.join(tmpDir, "agent_execution_exit_code.txt"), "0");
      fs.writeFileSync(
        path.join(tmpDir, "agent-session.jsonl"),
        JSON.stringify({ type: "tool.execution_complete", data: { toolName: "private-tool", success: false, exitCode: 2, error: "private-tool-error", output: "private-tool-output" } })
      );
      vi.stubEnv("GH_AW_AGENT_OUTPUT", outputPath);
      vi.stubEnv("GH_AW_DETECTION_ACCEPTED", "true");
      vi.stubEnv("GH_AW_DETECTION_CONCLUSION", "success");
      if (existingIssue === "disabled") vi.stubEnv("GH_AW_FAILURE_REPORT_AS_ISSUE", "false");
      const create = vi.fn(async () => ({ data: { number: 99, html_url: "https://github.com/owner/repo/issues/99" } }));
      const createComment = vi.fn(async () => ({ data: { id: 1001 } }));
      global.github = {
        rest: {
          search: {
            issuesAndPullRequests: vi.fn(async ({ q }) => ({
              data: {
                total_count: existingIssue && !q.includes("is:pr") ? 1 : 0,
                items:
                  existingIssue && !q.includes("is:pr")
                    ? [{ number: 42, body: buildExistingIssueBody({ branch: "feature/current", categories: ["missing_terminal_safe_output", "report_incomplete"], failureCause: "missing_terminal_safe_output" }) }]
                    : [],
              },
            })),
          },
          issues: { create, createComment },
          pulls: { get: vi.fn() },
        },
        graphql: vi.fn(),
      };
      try {
        await main();
        const summary = global.core.summary.addRaw.mock.calls[0][0];
        expect(summary).toContain("Required API is unavailable");
        expect(summary).toContain("Failure classification: missing_terminal_safe_output");
        expect(summary).toContain("agent-declared, unverified");
        expect(summary).not.toContain("private-");
        expect(summary).not.toContain("engine_outage");
        expect(global.core.summary.write).toHaveBeenCalledOnce();
        if (existingIssue === "disabled") {
          expect(create).not.toHaveBeenCalled();
          expect(createComment).not.toHaveBeenCalled();
          return;
        }
        const post = existingIssue ? createComment : create;
        expect(post).toHaveBeenCalledOnce();
        const body = post.mock.calls[0][0].body;
        expect(body).toContain("Failure classification: missing_terminal_safe_output");
        expect(body).toContain("Required API is unavailable");
        expect(body).toContain("agent-declared, unverified");
        expect(body).not.toContain("engine_outage");
        expect(body).toContain("Driver exit code: 0");
        expect(body).toContain("Last tool call status: failed");
        expect(body).not.toContain("Last agent action: tool call failed");
        expect(body).toContain("Last tool exit code: 2");
        expect(body).not.toContain("private-");
        expect(body).not.toContain("Driver exit code: 255");
      } finally {
        vi.unstubAllEnvs();
      }
    });

    it.each([
      ["true", "success", true],
      ["true", "warning", false],
      ["true", "failure", false],
      ["true", "skipped", false],
      ["false", "success", false],
      [undefined, undefined, false],
    ])("deduplicates incomplete reports and gates the public reason (accepted: %s, verdict: %s)", async (accepted, conclusion, showReason) => {
      syncRuntimePromptTemplates(import.meta.url);
      fs.writeFileSync(path.join(tmpDir, "agent_execution_exit_code.txt"), "0");
      const outputPath = path.join(tmpDir, "agent_output.json");
      vi.stubEnv("GH_AW_AGENT_OUTPUT", outputPath);
      vi.stubEnv("GH_AW_DETECTION_ACCEPTED", accepted);
      vi.stubEnv("GH_AW_DETECTION_CONCLUSION", conclusion);
      let existingBody;
      const create = vi.fn(async ({ body }) => {
        existingBody = body;
        return { data: { number: 99, html_url: "https://github.com/owner/repo/issues/99" } };
      });
      const createComment = vi.fn(async () => ({ data: { id: 1001 } }));
      global.github = {
        rest: {
          search: {
            issuesAndPullRequests: vi.fn(async ({ q }) => ({
              data: { total_count: 0, items: existingBody && q.includes('"workflow_id: test-workflow"') ? [{ number: 99, body: existingBody }] : [] },
            })),
          },
          issues: { create, createComment },
          pulls: { get: vi.fn() },
        },
        graphql: vi.fn(),
      };
      for (const diagnostic of [
        { type: "report_missing_tool", tool: "unavailable_tool", reason: "Tool unavailable" },
        { type: "report_missing_data", data_type: "unavailable_data", reason: "Data unavailable" },
      ]) {
        const incomplete = { type: "report_incomplete", reason: "Required data could not be read" };
        fs.writeFileSync(outputPath, JSON.stringify({ items: [diagnostic, incomplete] }));
        await main();
        vi.stubEnv("GH_AW_RUN_URL", "https://github.com/owner/repo/actions/runs/123457");
      }
      expect(create).toHaveBeenCalledOnce();
      expect(createComment).toHaveBeenCalledOnce();
      expect(createComment).toHaveBeenCalledWith(expect.objectContaining({ issue_number: 99 }));
      expect(create.mock.calls[0][0].title).toContain("reported incomplete result");
      const issueBody = create.mock.calls[0][0].body;
      const commentBody = createComment.mock.calls[0][0].body;
      const reason = "Required data could not be read";
      expect(global.core.setFailed).toHaveBeenCalledTimes(2);
      for (const [annotation] of global.core.setFailed.mock.calls) {
        expect(annotation).toContain(showReason ? "Check the conclusion job summary for the agent-declared, unverified reason" : "withholds the agent-declared reason");
        expect(annotation).not.toContain(reason);
      }
      expect(issueBody.includes(reason)).toBe(showReason);
      expect(commentBody.includes(reason)).toBe(showReason);
      expect(global.core.summary.addRaw).toHaveBeenCalledTimes(2);
      for (const [summary] of global.core.summary.addRaw.mock.calls) {
        expect(summary).toContain("Task Could Not Be Completed");
        expect(summary.includes(reason)).toBe(showReason);
      }
      if (showReason) expect(issueBody.indexOf(reason)).toBeLessThan(issueBody.indexOf("### Next step"));
      expect(issueBody).toMatch(/> \[!WARNING\]\n> \*\*Task Could Not Be Completed/);
      expect(issueBody).toMatch(/<summary>Runtime evidence<\/summary>[\s\S]*Completion signal: agent reported incomplete/);
    });

    it("reuses the steering issue instead of searching for or creating a failure issue", async () => {
      process.env.GH_AW_FAILURE_ISSUE_NUMBER = "42";
      const updateIssueMock = vi.fn(async options => ({
        data: {
          number: options.issue_number,
          html_url: "https://github.com/owner/repo/issues/42",
          node_id: "issue-node",
        },
      }));
      const createIssueMock = vi.fn();
      const searchMock = vi.fn(async () => ({ data: { total_count: 0, items: [] } }));

      global.github = {
        rest: {
          search: { issuesAndPullRequests: searchMock },
          issues: {
            get: vi.fn(async () => ({
              data: {
                number: 42,
                html_url: "https://github.com/owner/repo/issues/42",
                node_id: "issue-node",
                state: "open",
                labels: [],
              },
            })),
            create: createIssueMock,
            update: updateIssueMock,
            addLabels: vi.fn().mockResolvedValue({}),
          },
          pulls: { get: vi.fn() },
        },
        graphql: vi.fn(),
      };

      await main();

      expect(updateIssueMock).toHaveBeenCalledWith(
        expect.objectContaining({
          issue_number: 42,
          title: "[aw] Test Workflow: produced no safe outputs",
          state: "open",
        })
      );
      expect(updateIssueMock.mock.calls[0][0]).not.toHaveProperty("labels");
      expect(global.github.rest.issues.addLabels).toHaveBeenCalledWith(expect.objectContaining({ issue_number: 42, labels: ["agentic-workflows"] }));
      expect(global.github.rest.issues.addLabels.mock.invocationCallOrder[0]).toBeLessThan(updateIssueMock.mock.invocationCallOrder[0]);
      expect(createIssueMock).not.toHaveBeenCalled();
      expect(searchMock.mock.calls.some(([options]) => options.q.includes('"gh-aw-agentic-workflow:"'))).toBe(false);
      expect(global.core.setOutput).toHaveBeenCalledWith("failure_issue_number", "42");
      expect(global.core.setOutput).toHaveBeenCalledWith("failure_issue_url", "https://github.com/owner/repo/issues/42");
    });

    it("publishes the reused failure issue when adding its identifying label fails", async () => {
      process.env.GH_AW_FAILURE_ISSUE_NUMBER = "42";
      const updateIssueMock = vi.fn();
      const addLabelsMock = vi.fn().mockRejectedValue(new Error("label update failed"));
      global.github = {
        rest: {
          search: { issuesAndPullRequests: vi.fn(async () => ({ data: { total_count: 0, items: [] } })) },
          issues: {
            get: vi.fn(async () => ({
              data: {
                number: 42,
                html_url: "https://github.com/owner/repo/issues/42",
                node_id: "issue-node",
                state: "open",
                labels: [],
              },
            })),
            update: updateIssueMock,
            addLabels: addLabelsMock,
          },
          pulls: { get: vi.fn() },
        },
        graphql: vi.fn(),
      };

      await main();

      expect(addLabelsMock).toHaveBeenCalledWith(expect.objectContaining({ issue_number: 42, labels: ["agentic-workflows"] }));
      expect(updateIssueMock).not.toHaveBeenCalled();
      expect(global.core.setOutput).toHaveBeenCalledWith("failure_issue_number", "42");
      expect(global.core.setOutput).toHaveBeenCalledWith("failure_issue_url", "https://github.com/owner/repo/issues/42");
      expect(global.core.warning).toHaveBeenCalledWith(expect.stringContaining("Could not add the identifying label to reused failure issue #42"));
    });

    it("skips failure issue creation when the runtime report flag resolves to false", async () => {
      const searchMock = vi.fn();
      const createCommentMock = vi.fn();
      const createIssueMock = vi.fn();
      process.env.GH_AW_FAILURE_REPORT_AS_ISSUE = " False ";

      global.github = {
        rest: {
          search: {
            issuesAndPullRequests: searchMock,
          },
          issues: {
            create: createIssueMock,
            createComment: createCommentMock,
          },
          pulls: { get: vi.fn() },
        },
        graphql: vi.fn(),
      };

      await main();

      expect(searchMock).not.toHaveBeenCalled();
      expect(createCommentMock).not.toHaveBeenCalled();
      expect(createIssueMock).not.toHaveBeenCalled();
      expect(global.core.info).toHaveBeenCalledWith("Failure issue reporting is disabled (report-failure-as-issue: false), skipping failure issue creation");
    });

    it("adds a comment when existing issue metadata contains commas in free-form values", async () => {
      const createCommentMock = vi.fn(async () => ({ data: { id: 1001 } }));
      const createIssueMock = vi.fn();

      process.env.GH_AW_WORKFLOW_NAME = "Test Workflow, Retry";
      process.env.GITHUB_HEAD_REF = "feature/current,with-comma";

      global.github = {
        rest: {
          search: {
            issuesAndPullRequests: vi.fn(async ({ q }) => {
              if (q.includes("is:pr")) {
                return { data: { total_count: 0, items: [] } };
              }
              return {
                data: {
                  total_count: 1,
                  items: [
                    {
                      number: 42,
                      html_url: "https://github.com/owner/repo/issues/42",
                      body: buildExistingIssueBody({
                        workflowName: "Test Workflow, Retry",
                        branch: "feature/current,with-comma",
                        categories: ["missing_safe_outputs"],
                      }),
                    },
                  ],
                },
              };
            }),
          },
          issues: {
            create: createIssueMock,
            createComment: createCommentMock,
          },
          pulls: { get: vi.fn() },
        },
        graphql: vi.fn(),
      };

      await main();

      expect(createCommentMock).toHaveBeenCalledOnce();
      expect(createIssueMock).not.toHaveBeenCalled();
    });

    it.each([
      [false, false],
      [false, true],
      [true, false],
      [true, true],
    ])("posts metadata-only generic diagnostics (missing job data: %s, existing issue: %s)", async (missingJobs, existingIssue) => {
      fs.copyFileSync(path.join(__dirname, "../md/engine_driver_failure.md"), path.join(promptsDir, "engine_driver_failure.md"));
      const template = "{failure_diagnostics_context}{report_incomplete_context}{engine_failure_context}";
      fs.writeFileSync(path.join(promptsDir, "agent_failure_issue.md"), "{report_incomplete_context}{engine_failure_context}{runtime_alerts_context}{runtime_diagnostics_context}");
      fs.writeFileSync(path.join(promptsDir, "agent_failure_comment.md"), template);
      const outputPath = path.join(tmpDir, "agent_output.json");
      fs.writeFileSync(outputPath, JSON.stringify({ items: [{ type: "report_incomplete", reason: "infrastructure_error", details: "agent-generated diagnostic" }] }));
      fs.writeFileSync(path.join(tmpDir, "agent-stdio.log"), "Error: agent-generated diagnostic\n");
      fs.writeFileSync(path.join(tmpDir, "agent_execution_exit_code.txt"), "1");
      vi.stubEnv("GH_AW_AGENT_OUTPUT", outputPath);
      process.env.GH_AW_AGENT_CONCLUSION = "failure";
      const createIssueMock = vi.fn(async () => ({ data: { number: 99, html_url: "https://github.com/owner/repo/issues/99" } }));
      const createCommentMock = vi.fn(async () => ({ data: { id: 1001 } }));
      global.github = {
        paginate: vi.fn().mockResolvedValue(
          missingJobs
            ? [{ name: "activation", conclusion: "failure", steps: [] }]
            : [
                {
                  id: 456,
                  name: "agent",
                  conclusion: "failure",
                  steps: [{ name: "Run agent", conclusion: "failure", started_at: "2026-10-10T10:00:01Z", completed_at: "2026-10-10T10:00:02Z" }],
                },
              ]
        ),
        request: vi.fn().mockResolvedValue({ data: "2026-10-10T10:00:01.500Z actionable root cause" }),
        rest: {
          actions: { listJobsForWorkflowRun: vi.fn() },
          search: {
            issuesAndPullRequests: vi.fn(async ({ q }) => ({
              data: {
                total_count: existingIssue && !q.includes("is:pr") ? 1 : 0,
                items: existingIssue && !q.includes("is:pr") ? [{ number: 42, body: buildExistingIssueBody({ branch: "feature/current", categories: ["report_incomplete"] }) }] : [],
              },
            })),
          },
          issues: { create: createIssueMock, createComment: createCommentMock },
          pulls: { get: vi.fn() },
        },
        graphql: vi.fn(),
      };

      try {
        await main();
      } finally {
        vi.unstubAllEnvs();
      }

      const postMock = existingIssue ? createCommentMock : createIssueMock;
      expect(postMock).toHaveBeenCalledOnce();
      expect(existingIssue ? createIssueMock : createCommentMock).not.toHaveBeenCalled();
      const body = postMock.mock.calls[0][0].body;
      expect(body).toContain("**Driver exit code:** `1`");
      expect(body.match(/\*\*Driver exit code:\*\*/g)).toHaveLength(1);
      expect(body.match(/### Failure Diagnostics/g)).toHaveLength(1);
      expect(body).toContain("Completion signal: agent reported incomplete");
      expect(body).toContain("*Only runtime metadata is shown; agent-generated text is excluded.*");
      expect(body).toContain("The workflow recorded a `report_incomplete` signal");
      expect(body).not.toContain("agent-generated diagnostic");
      expect(body).not.toContain("infrastructure_error");
      if (missingJobs) {
        expect(body).toContain("**Failing step:** Unavailable");
        expect(body).toContain("The Actions jobs API returned no agent job.");
        expect(body).toContain("**Agent job conclusion:** `failure` (from workflow dependency results)");
        expect(global.github.request).not.toHaveBeenCalled();
      } else {
        expect(body).toContain("Failing step:** `Run agent`");
        expect(body).not.toContain("log excerpt");
        expect(body).not.toContain("actionable root cause");
        expect(global.github.request).not.toHaveBeenCalled();
      }
    });

    it("creates a new issue when an open issue only has workflow XML metadata without failure metadata", async () => {
      const createCommentMock = vi.fn();
      const createIssueMock = vi.fn();
      const searchMock = vi.fn(async ({ q }) => {
        if (q.includes("is:pr")) {
          return { data: { total_count: 0, items: [] } };
        }
        return {
          data: {
            total_count: 1,
            items: [
              {
                number: 42,
                title: "[aw] Test Workflow: failed",
                html_url: "https://github.com/owner/repo/issues/42",
                body: buildWorkflowMarkerOnlyIssueBody(),
              },
            ],
          },
        };
      });

      global.github = {
        rest: {
          search: {
            issuesAndPullRequests: searchMock,
          },
          issues: {
            create: createIssueMock,
            createComment: createCommentMock,
          },
          pulls: { get: vi.fn() },
        },
        graphql: vi.fn(),
      };

      await main();

      expect(createCommentMock).not.toHaveBeenCalled();
      expect(createIssueMock).toHaveBeenCalledOnce();
      const createCall = createIssueMock.mock.calls[0][0];
      expect(createCall.headers).toEqual({ "X-GitHub-Api-Version": "2026-03-10" });
      expect(searchMock).toHaveBeenCalledWith(expect.objectContaining({ q: expect.stringContaining('"gh-aw-agentic-workflow:"') }));
      expect(searchMock).toHaveBeenCalledWith(expect.objectContaining({ q: expect.stringContaining('"workflow_id: test-workflow" in:body') }));
    });

    it("creates a parent issue with the API version header when group reports are enabled", async () => {
      const createCommentMock = vi.fn();
      const createIssueMock = vi.fn(async ({ title }) => ({
        data: {
          number: title === "[aw] Failed runs" ? 200 : 201,
          html_url: `https://github.com/owner/repo/issues/${title === "[aw] Failed runs" ? 200 : 201}`,
          node_id: title === "[aw] Failed runs" ? "I_parent" : "I_child",
        },
      }));
      const searchMock = vi.fn(async ({ q }) => {
        if (q.includes("is:pr")) {
          return { data: { total_count: 0, items: [] } };
        }
        return { data: { total_count: 0, items: [] } };
      });

      process.env.GH_AW_GROUP_REPORTS = "true";

      global.github = {
        rest: {
          search: {
            issuesAndPullRequests: searchMock,
          },
          issues: {
            create: createIssueMock,
            createComment: createCommentMock,
          },
          pulls: { get: vi.fn() },
        },
        graphql: vi.fn(),
      };

      await main();

      const parentCreateCall = createIssueMock.mock.calls.map(([call]) => call).find(call => call.title === "[aw] Failed runs");
      expect(parentCreateCall).toBeDefined();
      expect(parentCreateCall.headers).toEqual({ "X-GitHub-Api-Version": "2026-03-10" });
      expect(createCommentMock).not.toHaveBeenCalled();
      expect(searchMock).toHaveBeenCalledWith(expect.objectContaining({ q: expect.stringContaining('"[aw] Failed runs"') }));
    });

    it("creates a new parent issue when the existing parent issue has expired", async () => {
      const createCommentMock = vi.fn();
      const createIssueMock = vi.fn(async ({ title }) => ({
        data: {
          number: title === "[aw] Failed runs" ? 300 : 301,
          html_url: `https://github.com/owner/repo/issues/${title === "[aw] Failed runs" ? 300 : 301}`,
          node_id: title === "[aw] Failed runs" ? "I_parent_new" : "I_child",
        },
      }));
      const expiredParentBody = "This issue tracks failures.\n\n> - [x] expires <!-- gh-aw-expires: 2000-01-01T00:00:00.000Z --> on Jan 1, 2000, 12:00 AM UTC";
      const searchMock = vi.fn(async ({ q }) => {
        if (q.includes("is:pr")) {
          return { data: { total_count: 0, items: [] } };
        }
        if (q.includes('"[aw] Failed runs"')) {
          return {
            data: {
              total_count: 1,
              items: [{ number: 199, html_url: "https://github.com/owner/repo/issues/199", node_id: "I_parent_old", body: expiredParentBody }],
            },
          };
        }
        return { data: { total_count: 0, items: [] } };
      });

      process.env.GH_AW_GROUP_REPORTS = "true";

      const graphqlMock = vi.fn(async () => ({ repository: { issue: { subIssues: { totalCount: 0 } } } }));

      global.github = {
        rest: {
          search: {
            issuesAndPullRequests: searchMock,
          },
          issues: {
            create: createIssueMock,
            createComment: createCommentMock,
          },
          pulls: { get: vi.fn() },
        },
        graphql: graphqlMock,
      };

      await main();

      // github.rest.issues.create is always invoked with a single options object
      // (see github.rest.issues.create({...}) call sites in handle_agent_failure.cjs),
      // so destructuring the first call argument yields the options object itself.
      const parentCreateCall = createIssueMock.mock.calls.map(([call]) => call).find(call => call.title === "[aw] Failed runs");
      expect(parentCreateCall).toBeDefined();
      expect(parentCreateCall.body).toContain("previous parent issue #199");
      // Expired parent must not be reused: getSubIssueCount must not be queried
      // for the expired parent #199, since the expiration check short-circuits first.
      expect(graphqlMock).not.toHaveBeenCalledWith(expect.stringContaining("subIssues"), expect.objectContaining({ issueNumber: 199 }));
    });

    it("does not abort grouped handling when fetching parent issue body fails", async () => {
      const createCommentMock = vi.fn();
      const createIssueMock = vi.fn(async ({ title }) => ({
        data: {
          number: title === "[aw] Failed runs" ? 300 : 301,
          html_url: `https://github.com/owner/repo/issues/${title === "[aw] Failed runs" ? 300 : 301}`,
          node_id: title === "[aw] Failed runs" ? "I_parent_new" : "I_child",
        },
      }));
      const searchMock = vi.fn(async ({ q }) => {
        if (q.includes("is:pr")) {
          return { data: { total_count: 0, items: [] } };
        }
        if (q.includes('"[aw] Failed runs"')) {
          return {
            data: {
              total_count: 1,
              items: [{ number: 199, html_url: "https://github.com/owner/repo/issues/199", node_id: "I_parent_old", body: null }],
            },
          };
        }
        return { data: { total_count: 0, items: [] } };
      });
      const getIssueMock = vi.fn(async () => {
        throw new Error("transient API failure");
      });
      const graphqlMock = vi.fn(async () => ({ repository: { issue: { subIssues: { totalCount: 1 } } } }));

      process.env.GH_AW_GROUP_REPORTS = "true";

      global.github = {
        rest: {
          search: {
            issuesAndPullRequests: searchMock,
          },
          issues: {
            get: getIssueMock,
            create: createIssueMock,
            createComment: createCommentMock,
          },
          pulls: { get: vi.fn() },
        },
        graphql: graphqlMock,
      };

      await main();

      expect(getIssueMock).toHaveBeenCalledWith(expect.objectContaining({ issue_number: 199 }));
      expect(global.core.warning).toHaveBeenCalledWith(expect.stringContaining("Could not fetch parent issue #199 body"));
      const parentCreateCall = createIssueMock.mock.calls.map(([call]) => call).find(call => call.title === "[aw] Failed runs");
      expect(parentCreateCall).toBeUndefined();
      expect(createIssueMock).toHaveBeenCalledOnce();
      expect(createCommentMock).not.toHaveBeenCalled();
    });

    it("matches workflow IDs literally without using them in a search query", async () => {
      const createCommentMock = vi.fn(async () => ({ data: { id: 1001 } }));
      const createIssueMock = vi.fn();
      const workflowId = 'test"workflow\\path\nnext-line';
      const searchMock = vi.fn(async ({ q }) => {
        if (q.includes("is:pr")) {
          return { data: { total_count: 0, items: [] } };
        }
        return {
          data: {
            total_count: 1,
            items: [
              {
                number: 42,
                title: "[aw] Test Workflow: failed",
                html_url: "https://github.com/owner/repo/issues/42",
                body: buildExistingIssueBody({
                  workflowId,
                  branch: "feature/current",
                  categories: ["missing_safe_outputs"],
                }),
              },
            ],
          },
        };
      });

      process.env.GH_AW_WORKFLOW_ID = workflowId;

      global.github = {
        rest: {
          search: {
            issuesAndPullRequests: searchMock,
          },
          issues: {
            create: createIssueMock,
            createComment: createCommentMock,
          },
          pulls: { get: vi.fn() },
        },
        graphql: vi.fn(),
      };

      await main();

      expect(createCommentMock).toHaveBeenCalledOnce();
      expect(createIssueMock).not.toHaveBeenCalled();
      expect(global.github.rest.issues.listForRepo).toHaveBeenCalledWith(expect.objectContaining({ state: "open", labels: "agentic-workflows" }));
    });

    it("creates a distinct incident when branch differs but workflow/category markers match", async () => {
      const createCommentMock = vi.fn(async () => ({ data: { id: 1001 } }));
      const createIssueMock = vi.fn(async () => ({
        data: { number: 101, html_url: "https://github.com/owner/repo/issues/101", node_id: "I_123" },
      }));

      global.github = {
        rest: {
          search: {
            issuesAndPullRequests: vi.fn(async ({ q }) => {
              if (q.includes("is:pr")) {
                return { data: { total_count: 0, items: [] } };
              }
              return {
                data: {
                  total_count: 2,
                  items: [
                    {
                      number: 42,
                      title: "[aw] Test Workflow: failed",
                      html_url: "https://github.com/owner/repo/issues/42",
                      body: buildExistingIssueBody({ branch: "feature/other", categories: ["missing_safe_outputs"] }),
                    },
                    {
                      number: 43,
                      title: "[aw] Test Workflow: failed",
                      html_url: "https://github.com/owner/repo/issues/43",
                      body: buildExistingIssueBody({ branch: "feature/current", categories: ["agent_failure"] }),
                    },
                  ],
                },
              };
            }),
          },
          issues: {
            create: createIssueMock,
            createComment: createCommentMock,
          },
          pulls: { get: vi.fn() },
        },
        graphql: vi.fn(),
      };

      await main();

      expect(createCommentMock).not.toHaveBeenCalled();
      expect(createIssueMock).toHaveBeenCalledOnce();
    });

    it("reuses and refreshes an expired issue that remains open", async () => {
      const createCommentMock = vi.fn();
      const createIssueMock = vi.fn(async () => ({
        data: { number: 101, html_url: "https://github.com/owner/repo/issues/101", node_id: "I_123" },
      }));

      global.github = {
        rest: {
          search: {
            issuesAndPullRequests: vi.fn(async ({ q }) => {
              if (q.includes("is:pr")) {
                return { data: { total_count: 0, items: [] } };
              }
              return {
                data: {
                  total_count: 1,
                  items: [
                    {
                      number: 42,
                      html_url: "https://github.com/owner/repo/issues/42",
                      body: buildExistingIssueBody({
                        branch: "feature/current",
                        categories: ["missing_safe_outputs"],
                        expires: "2000-01-01T00:00:00.000Z",
                      }),
                    },
                  ],
                },
              };
            }),
          },
          issues: {
            create: createIssueMock,
            createComment: createCommentMock,
          },
          pulls: { get: vi.fn() },
        },
        graphql: vi.fn(),
      };

      await main();

      expect(createCommentMock).toHaveBeenCalledOnce();
      expect(createIssueMock).not.toHaveBeenCalled();
      expect(global.github.rest.issues.update).toHaveBeenCalledWith(expect.objectContaining({ issue_number: 42, body: expect.not.stringContaining("2000-01-01T00:00:00.000Z") }));
    });

    it("reuses an open matching issue older than 24 hours", async () => {
      const createCommentMock = vi.fn();
      const createIssueMock = vi.fn(async () => ({
        data: { number: 101, html_url: "https://github.com/owner/repo/issues/101", node_id: "I_123" },
      }));
      const oldTimestamp = new Date(Date.now() - 25 * 60 * 60 * 1000).toISOString();

      global.github = {
        rest: {
          search: {
            issuesAndPullRequests: vi.fn(async ({ q }) => {
              if (q.includes("is:pr")) {
                return { data: { total_count: 0, items: [] } };
              }
              return {
                data: {
                  total_count: 1,
                  items: [
                    {
                      number: 42,
                      html_url: "https://github.com/owner/repo/issues/42",
                      created_at: oldTimestamp,
                      body: buildExistingIssueBody({
                        branch: "feature/current",
                        categories: ["missing_safe_outputs"],
                      }),
                    },
                  ],
                },
              };
            }),
          },
          issues: {
            create: createIssueMock,
            createComment: createCommentMock,
          },
          pulls: { get: vi.fn() },
        },
        graphql: vi.fn(),
      };

      await main();

      expect(createCommentMock).toHaveBeenCalledOnce();
      expect(createIssueMock).not.toHaveBeenCalled();
    });

    it("uses a precise timeout title when the agent times out", async () => {
      const createIssueMock = vi.fn(async () => ({
        data: { number: 101, html_url: "https://github.com/owner/repo/issues/101", node_id: "I_123" },
      }));
      fs.writeFileSync(path.join(promptsDir, "agent_timeout.md"), "TIMEOUT TEMPLATE");
      process.env.GH_AW_AGENT_CONCLUSION = "timed_out";
      process.env.GH_AW_FAILURE_REPORT_AS_ISSUE = "true";

      global.github = {
        rest: {
          search: {
            issuesAndPullRequests: vi.fn(async () => ({ data: { total_count: 0, items: [] } })),
          },
          issues: {
            create: createIssueMock,
            createComment: vi.fn(),
          },
          pulls: { get: vi.fn() },
        },
        graphql: vi.fn(),
      };

      try {
        await main();
      } finally {
        delete process.env.GH_AW_FAILURE_REPORT_AS_ISSUE;
      }

      expect(createIssueMock).toHaveBeenCalledOnce();
      const createCall = createIssueMock.mock.calls[0][0];
      expect(createCall.title).toBe("[aw] Test Workflow: timed out");
    });

    it("uses shell expansion guard title instead of timeout when both flags are present", async () => {
      const createIssueMock = vi.fn(async () => ({
        data: { number: 101, html_url: "https://github.com/owner/repo/issues/101", node_id: "I_123" },
      }));
      fs.writeFileSync(path.join(promptsDir, "agent_failure_issue.md"), "{shell_expansion_guard_rejected_context}{timeout_context}{engine_failure_context}");
      fs.writeFileSync(path.join(promptsDir, "agent_timeout.md"), "TIMEOUT TEMPLATE");
      fs.writeFileSync(path.join(promptsDir, "shell_expansion_guard_rejected.md"), "SHELL GUARD TEMPLATE");
      process.env.GH_AW_AGENT_CONCLUSION = "failure";
      process.env.GH_AW_AGENTIC_ENGINE_TIMEOUT = "true";
      process.env.GH_AW_SHELL_EXPANSION_GUARD_REJECTED = "true";
      process.env.GH_AW_FAILURE_REPORT_AS_ISSUE = "true";

      global.github = {
        rest: {
          search: {
            issuesAndPullRequests: vi.fn(async () => ({ data: { total_count: 0, items: [] } })),
          },
          issues: {
            create: createIssueMock,
            createComment: vi.fn(),
          },
          pulls: { get: vi.fn() },
        },
        graphql: vi.fn(),
      };

      try {
        await main();
      } finally {
        delete process.env.GH_AW_FAILURE_REPORT_AS_ISSUE;
      }

      expect(createIssueMock).toHaveBeenCalledOnce();
      const createCall = createIssueMock.mock.calls[0][0];
      expect(createCall.title).toBe("[aw] Test Workflow: hit shell expansion guard rejection");
      expect(createCall.body).toContain("SHELL GUARD TEMPLATE");
      expect(createCall.body).not.toContain("TIMEOUT TEMPLATE");
    });

    it("uses a precise missing safe outputs title", async () => {
      const createIssueMock = vi.fn(async () => ({
        data: { number: 101, html_url: "https://github.com/owner/repo/issues/101", node_id: "I_123" },
      }));
      process.env.GH_AW_FAILURE_REPORT_AS_ISSUE = "true";

      global.github = {
        rest: {
          search: {
            issuesAndPullRequests: vi.fn(async () => ({ data: { total_count: 0, items: [] } })),
          },
          issues: {
            create: createIssueMock,
            createComment: vi.fn(),
          },
          pulls: { get: vi.fn() },
        },
        graphql: vi.fn(),
      };

      try {
        await main();
      } finally {
        delete process.env.GH_AW_FAILURE_REPORT_AS_ISSUE;
      }

      expect(createIssueMock).toHaveBeenCalledOnce();
      const createCall = createIssueMock.mock.calls[0][0];
      expect(createCall.title).toBe("[aw] Test Workflow: produced no safe outputs");
    });

    it("uses a precise report incomplete title", async () => {
      const createIssueMock = vi.fn(async () => ({
        data: { number: 101, html_url: "https://github.com/owner/repo/issues/101", node_id: "I_123" },
      }));
      const agentOutputPath = path.join(tmpDir, "agent_output.json");
      fs.writeFileSync(agentOutputPath, JSON.stringify({ items: [{ type: "report_incomplete", reason: "tool failed" }] }));
      process.env.GH_AW_AGENT_OUTPUT = agentOutputPath;

      global.github = {
        rest: {
          search: {
            issuesAndPullRequests: vi.fn(async () => ({ data: { total_count: 0, items: [] } })),
          },
          issues: {
            create: createIssueMock,
            createComment: vi.fn(),
          },
          pulls: { get: vi.fn() },
        },
        graphql: vi.fn(),
      };

      try {
        await main();
      } finally {
        delete process.env.GH_AW_AGENT_OUTPUT;
      }

      expect(createIssueMock).toHaveBeenCalledOnce();
      const createCall = createIssueMock.mock.calls[0][0];
      expect(createCall.title).toBe("[aw] Test Workflow: reported incomplete result");
    });

    it.each([
      { used: 240.22396, budgetExceeded: true },
      { used: 239.9, budgetExceeded: false },
    ])("reports proxy HTTP 403 at usage $used with the correct budget or billing category", async ({ used, budgetExceeded }) => {
      const createIssueMock = vi.fn(async () => ({
        data: { number: 101, html_url: "https://github.com/owner/repo/issues/101", node_id: "I_123" },
      }));
      const tokenUsageDir = path.join(tmpDir, "sandbox", "firewall", "logs", "api-proxy-logs");
      fs.mkdirSync(tokenUsageDir, { recursive: true });
      fs.writeFileSync(path.join(tokenUsageDir, "token-usage.jsonl"), `${JSON.stringify({ status: 200, ai_credits_total: used })}\n`);
      fs.writeFileSync(path.join(tmpDir, "awf-config.json"), JSON.stringify({ apiProxy: { enabled: true, maxAiCredits: 240 } }));
      fs.writeFileSync(path.join(tmpDir, "agent-stdio.log"), "[INFO] API proxy enabled: OpenAI=false, Copilot=true (github-token)\nAuthentication failed with provider at http://172.30.0.30:10002 (HTTP 403).\n");
      const agentOutputPath = path.join(tmpDir, "agent_output.json");
      fs.writeFileSync(agentOutputPath, JSON.stringify({ items: [{ type: "create_issue", title: "Report", body: "Partial results" }] }));
      fs.writeFileSync(path.join(promptsDir, "agent_failure_issue.md"), "{ai_credits_rate_limit_error_context}{copilot_org_billing_error_context}{credential_auth_error_context}");
      fs.copyFileSync(path.join(runtimePromptsDir, "ai_credits_rate_limit_error.md"), path.join(promptsDir, "ai_credits_rate_limit_error.md"));
      fs.copyFileSync(path.join(runtimePromptsDir, "copilot_org_billing_error.md"), path.join(promptsDir, "copilot_org_billing_error.md"));
      process.env.GH_AW_AGENT_OUTPUT = agentOutputPath;
      process.env.GH_AW_AGENT_CONCLUSION = "failure";
      process.env.GH_AW_ENGINE_ID = "copilot";
      process.env.GH_AW_FAILURE_REPORT_AS_ISSUE = "true";
      global.github = {
        rest: {
          search: { issuesAndPullRequests: vi.fn(async () => ({ data: { total_count: 0, items: [] } })) },
          issues: { create: createIssueMock, createComment: vi.fn() },
          pulls: { get: vi.fn() },
        },
        graphql: vi.fn(),
      };

      try {
        await main();
      } finally {
        delete process.env.GH_AW_AGENT_OUTPUT;
        delete process.env.GH_AW_ENGINE_ID;
        delete process.env.GH_AW_FAILURE_REPORT_AS_ISSUE;
      }

      expect(global.core.setFailed).not.toHaveBeenCalled();
      expect(createIssueMock).toHaveBeenCalledOnce();
      const { title, body } = createIssueMock.mock.calls[0][0];
      if (budgetExceeded) {
        expect(title).toBe("[aw] Test Workflow: exceeded max AI credits");
        expect(body).toContain("AI Credits Budget Exceeded");
        expect(body).toContain("failure_categories: max_ai_credits_exceeded");
        expect(body).not.toContain("Copilot organization billing is unavailable");
        expect(body).not.toContain("copilot_org_billing_error");
      } else {
        expect(title).toBe("[aw] Test Workflow: hit Copilot organization billing error");
        expect(body).toContain("Copilot organization billing is unavailable");
        expect(body).not.toContain("max_ai_credits_exceeded");
      }
    });

    it("continues searching later pages until it finds an exact metadata match", async () => {
      const createCommentMock = vi.fn(async () => ({ data: { id: 1001 } }));
      const createIssueMock = vi.fn();
      const searchMock = vi.fn(async ({ q, page }) => {
        if (q.includes("is:pr")) {
          return { data: { total_count: 0, items: [] } };
        }

        if (page === 1) {
          return {
            data: {
              total_count: 101,
              items: Array.from({ length: 100 }, (_, index) => ({
                number: index + 1,
                html_url: `https://github.com/owner/repo/issues/${index + 1}`,
                body: buildExistingIssueBody({ branch: `feature/other-${index + 1}`, categories: ["agent_failure"] }),
              })),
            },
          };
        }

        return {
          data: {
            total_count: 101,
            items: [
              {
                number: 101,
                html_url: "https://github.com/owner/repo/issues/101",
                body: buildExistingIssueBody({ branch: "feature/current", categories: ["missing_safe_outputs"] }),
              },
            ],
          },
        };
      });

      global.github = {
        rest: {
          search: {
            issuesAndPullRequests: searchMock,
          },
          issues: {
            create: createIssueMock,
            createComment: createCommentMock,
          },
          pulls: { get: vi.fn() },
        },
        graphql: vi.fn(),
      };

      await main();

      expect(createCommentMock).toHaveBeenCalledOnce();
      expect(createIssueMock).not.toHaveBeenCalled();
      expect(searchMock).toHaveBeenCalledWith(expect.objectContaining({ page: 1 }));
      expect(searchMock).toHaveBeenCalledWith(expect.objectContaining({ page: 2 }));
    });

    it("adds a comment when pull request metadata differs but workflow/category markers match", async () => {
      const createCommentMock = vi.fn(async () => ({ data: { id: 1001 } }));
      const createIssueMock = vi.fn(async () => ({
        data: { number: 101, html_url: "https://github.com/owner/repo/issues/101", node_id: "I_123" },
      }));

      global.github = {
        rest: {
          search: {
            issuesAndPullRequests: vi.fn(async ({ q }) => {
              if (q.includes("is:pr")) {
                return {
                  data: {
                    total_count: 1,
                    items: [{ number: 123, html_url: "https://github.com/owner/repo/pull/123" }],
                  },
                };
              }
              return {
                data: {
                  total_count: 1,
                  items: [
                    {
                      number: 42,
                      title: "[aw] Test Workflow: failed",
                      html_url: "https://github.com/owner/repo/issues/42",
                      body: buildExistingIssueBody({
                        branch: "feature/current",
                        categories: ["missing_safe_outputs"],
                        pullRequestNumber: 999,
                      }),
                    },
                  ],
                },
              };
            }),
          },
          issues: {
            create: createIssueMock,
            createComment: createCommentMock,
          },
          pulls: {
            get: vi.fn(async () => ({
              data: {
                head: { sha: "abc123" },
                mergeable: true,
                mergeable_state: "clean",
                updated_at: "2026-05-18T00:00:00Z",
              },
            })),
          },
        },
        graphql: vi.fn(),
      };

      await main();

      expect(createCommentMock).toHaveBeenCalledOnce();
      expect(createIssueMock).not.toHaveBeenCalled();
    });

    it("creates a centralized rollup issue and adds a comment when per-category daily cap is reached", async () => {
      const createCommentMock = vi.fn(async () => ({ data: { id: 2001 } }));
      const createIssueMock = vi.fn(async () => ({
        data: { number: 999, html_url: "https://github.com/owner/repo/issues/999", node_id: "I_999" },
      }));
      const now = new Date().toISOString();

      global.github = {
        rest: {
          search: {
            issuesAndPullRequests: vi.fn(async ({ q }) => {
              if (q.includes("is:pr")) {
                return { data: { total_count: 0, items: [] } };
              }
              if (q.includes('"workflow_id: test-workflow" in:body')) {
                return { data: { total_count: 0, items: [] } };
              }
              if (q.includes('"gh-aw-failure-issue:"') && q.includes('"failure_categories:"')) {
                return {
                  data: {
                    total_count: 50,
                    items: Array.from({ length: 50 }, (_, index) => ({
                      number: index + 1,
                      html_url: `https://github.com/owner/repo/issues/${index + 1}`,
                      created_at: now,
                      body: buildExistingIssueBody({
                        branch: `feature/any-${index + 1}`,
                        categories: ["missing_safe_outputs"],
                      }),
                    })),
                  },
                };
              }
              return { data: { total_count: 0, items: [] } };
            }),
          },
          issues: {
            create: createIssueMock,
            createComment: createCommentMock,
          },
          pulls: {
            get: vi.fn(),
          },
        },
        graphql: vi.fn(),
      };

      await main();

      expect(global.core.warning).toHaveBeenCalledWith(expect.stringContaining("Daily per-category issue cap reached"));
      expect(global.core.info).toHaveBeenCalledWith(expect.stringContaining("Summarize-and-stop"));
      const createCall = createIssueMock.mock.calls[0][0];
      expect(createCall.title).toBe("[aw] Daily failure issue cap exceeded");
      expect(createCall.headers).toEqual({ "X-GitHub-Api-Version": "2026-03-10" });
      expect(createCommentMock).toHaveBeenCalledOnce();
      expect(createCommentMock).toHaveBeenCalledWith(expect.objectContaining({ issue_number: 999 }));
      expect(global.github.rest.search.issuesAndPullRequests).toHaveBeenCalledWith(expect.objectContaining({ q: expect.stringContaining("is:open") }));
    });

    it("reuses an existing rollup issue when per-category daily cap is reached", async () => {
      const createCommentMock = vi.fn(async () => ({ data: { id: 2002 } }));
      const createIssueMock = vi.fn();
      const now = new Date().toISOString();

      global.github = {
        rest: {
          search: {
            issuesAndPullRequests: vi.fn(async ({ q }) => {
              if (q.includes("is:pr")) {
                return { data: { total_count: 0, items: [] } };
              }
              if (q.includes('"workflow_id: test-workflow" in:body')) {
                return { data: { total_count: 0, items: [] } };
              }
              if (q.includes('"gh-aw-failure-issue:"') && q.includes('"failure_categories:"')) {
                return {
                  data: {
                    total_count: 50,
                    items: Array.from({ length: 50 }, (_, index) => ({
                      number: index + 1,
                      html_url: `https://github.com/owner/repo/issues/${index + 1}`,
                      created_at: now,
                      body: buildExistingIssueBody({
                        branch: `feature/any-${index + 1}`,
                        categories: ["missing_safe_outputs"],
                      }),
                    })),
                  },
                };
              }
              if (q.includes("[aw] Daily failure issue cap exceeded")) {
                return {
                  data: {
                    total_count: 1,
                    items: [{ number: 888, html_url: "https://github.com/owner/repo/issues/888" }],
                  },
                };
              }
              return { data: { total_count: 0, items: [] } };
            }),
          },
          issues: {
            create: createIssueMock,
            createComment: createCommentMock,
          },
          pulls: {
            get: vi.fn(),
          },
        },
        graphql: vi.fn(),
      };

      await main();

      expect(global.core.warning).toHaveBeenCalledWith(expect.stringContaining("Daily per-category issue cap reached"));
      expect(createIssueMock).not.toHaveBeenCalled();
      expect(createCommentMock).toHaveBeenCalledOnce();
      expect(createCommentMock).toHaveBeenCalledWith(expect.objectContaining({ issue_number: 888 }));
    });
  });

  describe("main() writes failure_categories.json", () => {
    const fs = require("fs");
    const path = require("path");
    const os = require("os");

    /** @type {string} */
    let tmpDir;
    /** @type {string} */
    let promptsDir;
    let { FAILURE_CATEGORIES_PATH } = require("./handle_agent_failure.cjs");

    beforeEach(() => {
      tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), "aw-failure-categories-"));
      promptsDir = path.join(tmpDir, "gh-aw", "prompts");
      fs.mkdirSync(promptsDir, { recursive: true });
      fs.writeFileSync(path.join(promptsDir, "agent_failure_comment.md"), "COMMENT TEMPLATE CONTENT");
      fs.writeFileSync(path.join(promptsDir, "agent_failure_issue.md"), "ISSUE TEMPLATE CONTENT");
      fs.writeFileSync(path.join(promptsDir, "daily_cap_rollup_issue.md"), "Daily cap rollup issue body cap={cap} window={window_hours}");
      fs.writeFileSync(path.join(promptsDir, "daily_cap_rollup_comment.md"), "Failure suppressed workflow={workflow_name} run={run_url} categories={summary} cap={cap} window={window_hours}h");
      fs.writeFileSync(path.join(promptsDir, "optimize_token_consumption_context.md"), "OPTIMIZE CONTEXT guardrail={guardrail_name} run={run_url}");

      process.env.RUNNER_TEMP = tmpDir;
      process.env.GH_AW_WORKFLOW_NAME = "Test Workflow";
      process.env.GH_AW_WORKFLOW_ID = "test-workflow";
      process.env.GH_AW_RUN_URL = "https://github.com/owner/repo/actions/runs/123456";
      process.env.GH_AW_AGENT_CONCLUSION = "failure";
      process.env.GITHUB_HEAD_REF = "feature/test";
      process.env.GITHUB_WORKSPACE = tmpDir;
    });

    afterEach(() => {
      delete process.env.RUNNER_TEMP;
      delete process.env.GH_AW_WORKFLOW_NAME;
      delete process.env.GH_AW_WORKFLOW_ID;
      delete process.env.GH_AW_RUN_URL;
      delete process.env.GH_AW_AGENT_CONCLUSION;
      delete process.env.GITHUB_HEAD_REF;
      delete process.env.GITHUB_WORKSPACE;
      if (tmpDir && fs.existsSync(tmpDir)) {
        fs.rmSync(tmpDir, { recursive: true, force: true });
      }
    });

    it("writes failure_categories.json with the computed failure categories", async () => {
      const writeSpy = vi.spyOn(fs, "writeFileSync").mockImplementation(() => {});

      global.github = {
        rest: {
          search: {
            issuesAndPullRequests: vi.fn(async ({ q }) => {
              if (q.includes("is:pr")) {
                return { data: { total_count: 0, items: [] } };
              }
              return { data: { total_count: 0, items: [] } };
            }),
          },
          issues: {
            create: vi.fn(async () => ({
              data: { number: 101, html_url: "https://github.com/owner/repo/issues/101", node_id: "I_123" },
            })),
          },
          pulls: { get: vi.fn() },
        },
        graphql: vi.fn(),
      };

      let writeCalls;
      try {
        await main();
        writeCalls = writeSpy.mock.calls.slice();
      } finally {
        writeSpy.mockRestore();
      }

      const categoriesCall = writeCalls.find(([filePath]) => filePath === FAILURE_CATEGORIES_PATH);
      expect(categoriesCall).toBeDefined();
      const written = JSON.parse(categoriesCall[1]);
      expect(Array.isArray(written)).toBe(true);
      expect(written).toContain("agent_failure");
    });

    it("includes timed_out category when GH_AW_AGENTIC_ENGINE_TIMEOUT is set", async () => {
      process.env.GH_AW_AGENTIC_ENGINE_TIMEOUT = "true";
      const writeSpy = vi.spyOn(fs, "writeFileSync").mockImplementation(() => {});

      global.github = {
        rest: {
          search: {
            issuesAndPullRequests: vi.fn(async ({ q }) => {
              if (q.includes("is:pr")) {
                return { data: { total_count: 0, items: [] } };
              }
              return { data: { total_count: 0, items: [] } };
            }),
          },
          issues: {
            create: vi.fn(async () => ({
              data: { number: 102, html_url: "https://github.com/owner/repo/issues/102", node_id: "I_456" },
            })),
          },
          pulls: { get: vi.fn() },
        },
        graphql: vi.fn(),
      };

      let writeCalls;
      try {
        await main();
        writeCalls = writeSpy.mock.calls.slice();
      } finally {
        writeSpy.mockRestore();
      }

      const categoriesCall = writeCalls.find(([filePath]) => filePath === FAILURE_CATEGORIES_PATH);
      expect(categoriesCall).toBeDefined();
      const written = JSON.parse(categoriesCall[1]);
      expect(written).toContain("timed_out");
    });
  });

  describe("agent failure templates", () => {
    const fs = require("fs");
    const path = require("path");
    const { renderTemplate } = require("./messages_core.cjs");
    const reportIncompleteMarker = "MARKER: infrastructure failed";

    it("renders report_incomplete context in both comment and issue templates", () => {
      const reportIncompleteItems = [{ type: "report_incomplete", reason: "infrastructure_error", details: reportIncompleteMarker }];
      const reportIncompleteContext = buildReportIncompleteContext(reportIncompleteItems, { runId: 123456 });
      const failureDiagnosticsContext = buildFailureDiagnosticsContext({
        failureCategories: ["report_incomplete"],
        failingStep: "Run agent",
        engineFailureContext: "",
        items: reportIncompleteItems,
      });
      const templateContext = {
        run_id: "123456",
        run_url: "https://github.com/owner/repo/actions/runs/123456",
        workflow_name: "Test Workflow",
        workflow_source_url: "https://github.com/owner/repo/blob/main/.github/workflows/test.md",
        branch: "main",
        pull_request_info: "",
        secret_verification_context: "",
        credential_auth_error_context: "",
        inference_access_error_context: "",
        mcp_policy_error_context: "",
        model_not_supported_error_context: "",
        http_400_response_error_context: "",
        ai_credits_rate_limit_error_context: "",
        app_token_minting_failed_context: "",
        lockdown_check_failed_context: "",
        stale_lock_file_failed_context: "",
        assignment_errors_context: "",
        assign_copilot_failure_context: "",
        create_discussion_errors_context: "",
        code_push_failure_context: "",
        repo_memory_validation_context: "",
        push_repo_memory_failure_context: "",
        missing_data_context: "",
        missing_tool_context: "",
        permission_denied_context: "",
        tool_denials_exceeded_context: "",
        report_incomplete_context: reportIncompleteContext,
        failure_diagnostics_context: failureDiagnosticsContext,
        missing_safe_outputs_context: "",
        engine_failure_context: "",
        timeout_context: "",
        fork_context: "",
      };

      const commentTemplate = fs.readFileSync(path.join(__dirname, "../md/agent_failure_comment.md"), "utf8");
      const issueTemplate = fs.readFileSync(path.join(__dirname, "../md/agent_failure_issue.md"), "utf8");

      const { buildFailureReport } = require("./failure_report.cjs");
      const { renderReport } = require("./report_ast.cjs");
      const issueContext = Object.fromEntries(Array.from(issueTemplate.matchAll(/\{(\w+)\}/g), match => [match[1], ""]));
      const issueReport = buildFailureReport(issueTemplate, "[aw] Test Workflow: reported incomplete result", { ...issueContext, ...templateContext });
      for (const rendered of [renderTemplate(commentTemplate, templateContext), renderReport(issueReport).body]) {
        expect(rendered).not.toContain(reportIncompleteMarker);
        expect(rendered).toContain("The workflow recorded a `report_incomplete` signal");
        expect(rendered).toContain("completion could not be confirmed");
        expect(rendered).toContain("A successful agent job only confirms a clean process exit");
        expect(rendered).toContain("A successful memory save confirms persistence only, not task completion or data completeness");
        expect(rendered).not.toContain("due to an infrastructure or tool failure");
      }
      expect(reportIncompleteContext).toContain("infrastructure_error");
      expect(reportIncompleteContext).toContain("gh aw audit 123456");
      expect(reportIncompleteContext).not.toContain(reportIncompleteMarker);
      expect(failureDiagnosticsContext).toContain("Failing step:** `Run agent`");
    });

    it("renders only inferred failure status, not commands, capability names, or tool errors", () => {
      const { buildEmptyOutputOutcome } = require("./empty_output_outcome.cjs");
      const os = require("os");
      const rootDir = fs.mkdtempSync(path.join(os.tmpdir(), "failure-empty-output-"));
      try {
        fs.writeFileSync(
          path.join(rootDir, "agent-session.jsonl"),
          [
            { type: "tool.execution_start", data: { toolCallId: "denied", toolName: "bash", input: { command: "cat restricted-file" } } },
            { type: "tool.execution_complete", data: { toolCallId: "denied", success: false, error: "Permission denied" } },
            { type: "tool.execution_complete", data: { toolName: "github.get_file_contents", success: false, error: "Missing read access" } },
          ]
            .map(JSON.stringify)
            .join("\n")
        );
        const outcome = buildEmptyOutputOutcome([], rootDir);
        const report = buildReportIncompleteContext([outcome], { collectorEmptyOutputCause: outcome.reason, rootDir });
        expect(report).toContain("Failed tool calls observed: 2");
        expect(report).toContain("Last tool call status: failed");
        for (const text of ["cat restricted-file", "Permission denied", "github.get_file_contents", "Missing read access"]) expect(report).not.toContain(text);
      } finally {
        fs.rmSync(rootDir, { recursive: true, force: true });
      }
    });
  });

  describe("buildSecretVerificationContext", () => {
    it("returns empty string when verification did not fail", () => {
      const copilotMessage = "**Alternative**: If your organization has a Copilot subscription, you can avoid the need for a personal access token by adding a top-level `permissions` block to your workflow file.";
      expect(buildSecretVerificationContext("", copilotMessage)).toBe("");
      expect(buildSecretVerificationContext("success", copilotMessage)).toBe("");
      expect(buildSecretVerificationContext("", "")).toBe("");
    });

    describe("buildAssignmentErrorsContext", () => {
      it("returns empty string when there are no assignment errors", () => {
        expect(buildAssignmentErrorsContext("")).toBe("");
      });

      it("returns empty string for whitespace-only input", () => {
        expect(buildAssignmentErrorsContext("   ")).toBe("");
        expect(buildAssignmentErrorsContext("\n")).toBe("");
        expect(buildAssignmentErrorsContext("\n\n")).toBe("");
      });

      it("preserves batch credential diagnostics without treating them as a PR target", () => {
        const originalPromptsDir = process.env.GH_AW_PROMPTS_DIR;
        try {
          process.env.GH_AW_PROMPTS_DIR = runtimePromptsDir;
          const diagnostic =
            "Agent assignment credential validation failed: Bad credentials (HTTP 401). Agent assignment credential source: GH_AW_GITHUB_TOKEN. Dedicated assignment credential: present. Credential format: fine-grained PAT.";
          const result = buildAssignmentErrorsContext(diagnostic);

          expect(result).toContain(`- ${diagnostic.replaceAll("_", "\\_")}`);
          expect(result).not.toContain("PR #");
          expect(result).not.toContain("Issue #");
        } finally {
          if (originalPromptsDir === undefined) {
            delete process.env.GH_AW_PROMPTS_DIR;
          } else {
            process.env.GH_AW_PROMPTS_DIR = originalPromptsDir;
          }
        }
      });

      it("renders assignment failures with token guidance docs", () => {
        const originalPromptsDir = process.env.GH_AW_PROMPTS_DIR;
        try {
          process.env.GH_AW_PROMPTS_DIR = runtimePromptsDir;
          const result = buildAssignmentErrorsContext("issue:42:copilot:Bad credentials\npr:7:copilot:copilot coding agent is not available for this repository");

          expect(result).toContain("Agent Assignment Failed");
          expect(result).toContain("Issue \\#42 (agent: copilot): Bad credentials");
          expect(result).toContain("PR \\#7 (agent: copilot): copilot coding agent is not available for this repository");
          expect(result).toContain("GH_AW_AGENT_TOKEN");
          expect(result).toContain("metadata: read");
          expect(result).toContain("GitHub App installation token");
          expect(result).toContain("https://github.github.com/gh-aw/reference/copilot-cloud-agent/#authentication");
          expect(result).toContain("https://docs.github.com/en/copilot/how-tos/use-copilot-agents/cloud-agent/use-cloud-agent-via-the-api#using-the-issues-api");
          expect(result).not.toContain("copilot-requests: write");
        } finally {
          if (originalPromptsDir === undefined) {
            delete process.env.GH_AW_PROMPTS_DIR;
          } else {
            process.env.GH_AW_PROMPTS_DIR = originalPromptsDir;
          }
        }
      });
    });

    describe("buildAssignCopilotFailureContext", () => {
      it("returns empty string when there are no copilot assignment failures", () => {
        expect(buildAssignCopilotFailureContext(false, "")).toBe("");
      });

      it("renders standardized copilot assignment remediation guidance", () => {
        const originalPromptsDir = process.env.GH_AW_PROMPTS_DIR;
        try {
          process.env.GH_AW_PROMPTS_DIR = runtimePromptsDir;
          const result = buildAssignCopilotFailureContext(true, "issue:42:copilot:Bad credentials");

          expect(result).toContain("Copilot Assignment Failed");
          expect(result).toContain("Issue \\#42: Bad credentials");
          expect(result).toContain("GH_AW_AGENT_TOKEN");
          expect(result).toContain("metadata");
          expect(result).toContain("GitHub App installation token");
          expect(result).toContain("YOUR_AGENT_PAT");
          expect(result).toContain("https://github.github.com/gh-aw/reference/copilot-cloud-agent/#authentication");
          expect(result).toContain("https://docs.github.com/en/copilot/how-tos/use-copilot-agents/cloud-agent/use-cloud-agent-via-the-api#using-the-issues-api");
        } finally {
          if (originalPromptsDir === undefined) {
            delete process.env.GH_AW_PROMPTS_DIR;
          } else {
            process.env.GH_AW_PROMPTS_DIR = originalPromptsDir;
          }
        }
      });
    });

    it("returns generic warning for engines with no failure message when verification failed", () => {
      const result = buildSecretVerificationContext("failed", "");
      expect(result).toContain("Secret Verification Failed");
      expect(result).toContain("required secrets are configured");
      expect(result).toContain("https://github.github.com/gh-aw/reference/engines/");
      expect(result).not.toContain("copilot-requests");
    });

    it("returns copilot-specific message with copilot-requests: write permissions suggestion when verification failed", () => {
      const copilotMessage =
        "**Alternative**: If your organization has a Copilot subscription, you can avoid the need for a personal access token by adding a top-level `permissions` block to your workflow file. " +
        "This enables Copilot inference through the org using the built-in GitHub Actions token.\n" +
        "\n```yaml\npermissions:\n  copilot-requests: write\n```\n" +
        "\nSee: https://github.github.com/gh-aw/reference/engines/#github-copilot-default";
      const result = buildSecretVerificationContext("failed", copilotMessage);
      expect(result).toContain("Secret Verification Failed");
      expect(result).toContain("required secrets are configured");
      expect(result).toContain("```yaml\npermissions:\n  copilot-requests: write\n```");
      expect(result).toContain("https://github.github.com/gh-aw/reference/engines/#github-copilot-default");
    });
  });

  describe("buildCodePushFailureContext", () => {
    it("returns empty string when no errors", () => {
      expect(buildCodePushFailureContext("")).toBe("");
      expect(buildCodePushFailureContext(null)).toBe("");
      expect(buildCodePushFailureContext(undefined)).toBe("");
    });

    it("shows protected file protection section for protected file errors", () => {
      const errors = "create_pull_request:Cannot create pull request: patch modifies protected files (package.json). Set manifest-files: fallback-to-issue to create a review issue instead.";
      const result = buildCodePushFailureContext(errors);
      expect(result).toContain("🛡️ Protected Files");
      expect(result).toContain("package.json");
      expect(result).toContain("protected-files: fallback-to-issue");
      expect(result).toContain("Allow intentional protected-file changes");
      expect(result).toContain("`.changeset/*`");
      expect(result).toContain("policy: blocked");
      expect(result).toContain("exclude:\n        - .changeset/");
      expect(result).toContain("not glob patterns");
      expect(result).toContain("`allowed-files`");
      expect(result).toContain("`gh aw compile`");
      // Should NOT contain generic "Code Push Failed" for pure manifest errors
      expect(result).not.toContain("Code Push Failed");
    });

    it("shows protected file protection section for legacy 'package manifest files' error messages", () => {
      // Old error message format – must still be detected
      const errors = "create_pull_request:Cannot create pull request: patch modifies package manifest files (package.json). Set allow-manifest-files: true in your workflow to allow this.";
      const result = buildCodePushFailureContext(errors);
      expect(result).toContain("🛡️ Protected Files");
      expect(result).not.toContain("Code Push Failed");
    });

    it("shows protected file protection section for push_to_pull_request_branch errors", () => {
      const errors = "push_to_pull_request_branch:Cannot push to pull request branch: patch modifies protected files (go.mod, go.sum). Set manifest-files: fallback-to-issue to create a review issue.";
      const result = buildCodePushFailureContext(errors);
      expect(result).toContain("🛡️ Protected Files");
      expect(result).toContain("go.mod");
      expect(result).toContain("`push_to_pull_request_branch`");
      expect(result).not.toContain("Code Push Failed");
    });

    it("shows protected file protection for .github/ protected path errors", () => {
      const errors = "create_pull_request:Cannot create pull request: patch modifies protected files (.github/workflows/ci.yml). Set manifest-files: fallback-to-issue to create a review issue.";
      const result = buildCodePushFailureContext(errors);
      expect(result).toContain("🛡️ Protected Files");
      expect(result).toContain(".github/workflows/ci.yml");
    });

    it("includes PR link in protected file protection section when PR is provided", () => {
      const errors = "create_pull_request:Cannot create pull request: patch modifies package manifest files (package.json). Set allow-manifest-files: true in your workflow to allow this.";
      const pullRequest = { number: 42, html_url: "https://github.com/owner/repo/pull/42" };
      const result = buildCodePushFailureContext(errors, pullRequest);
      expect(result).toContain("🛡️ Protected Files");
      expect(result).toContain("#42");
      expect(result).toContain("https://github.com/owner/repo/pull/42");
      // PR state diagnostics should NOT appear for protected-file-only failures
      expect(result).not.toContain("PR State at Push Time");
    });

    it("shows generic code push failure section for non-manifest errors", () => {
      const errors = "push_to_pull_request_branch:Branch not found";
      const result = buildCodePushFailureContext(errors);
      expect(result).toContain("Code Push Failed");
      expect(result).toContain("Branch not found");
      expect(result).not.toContain("Protected Files");
    });

    it("renders allowed-files errors with progressive disclosure", () => {
      const errors =
        "create_pull_request:Cannot create pull request: patch modifies files outside the allowed-files list " +
        "(pkg/workflow/codex_engine.go, pkg/workflow/codex_mcp.go, pkg/workflow/compiler_yaml.go). " +
        "Add the files to the allowed-files configuration field or remove them from the patch.";
      const result = buildCodePushFailureContext(errors);
      expect(result).toContain("Code Push Failed");
      expect(result).toContain("outside the allowed-files list. Add the files to the allowed-files configuration field or remove them from the patch.");
      expect(result).toContain("<details>");
      expect(result).toContain("<summary>Show 3 blocked files</summary>");
      expect(result).toContain("`pkg/workflow/codex_engine.go`");
      expect(result).toContain("`pkg/workflow/codex_mcp.go`");
      expect(result).toContain("`pkg/workflow/compiler_yaml.go`");
      expect(result).not.toContain("outside the allowed-files list (pkg/workflow/codex_engine.go, pkg/workflow/codex_mcp.go, pkg/workflow/compiler_yaml.go)");
    });

    it("falls back to raw error line for non-matching allowed-files text", () => {
      const errors = "create_pull_request:Cannot create pull request: some other error message.";
      const result = buildCodePushFailureContext(errors);
      expect(result).toContain("Cannot create pull request: some other error message.");
      expect(result).not.toContain("<details>");
    });

    it("uses singular wording for one blocked file", () => {
      const errors = "create_pull_request:Cannot create pull request: patch modifies files outside the allowed-files list " + "(pkg/foo.go). Add the files to the allowed-files configuration field or remove them from the patch.";
      const result = buildCodePushFailureContext(errors);
      expect(result).toContain("<summary>Show 1 blocked file</summary>");
      expect(result).toContain("`pkg/foo.go`");
    });

    it("renders bundle remediation variant", () => {
      const errors =
        "create_pull_request:Cannot create pull request: patch modifies files outside the allowed-files list " +
        "(pkg/workflow/compiler(bundle).go, pkg/workflow/compiler_yaml.go). " +
        "Add the files to the allowed-files configuration field or remove them from the bundle.";
      const result = buildCodePushFailureContext(errors);
      expect(result).toContain("remove them from the bundle.");
      expect(result).toContain("`pkg/workflow/compiler(bundle).go`");
      expect(result).toContain("`pkg/workflow/compiler_yaml.go`");
      expect(result).toContain("<summary>Show 2 blocked files</summary>");
    });

    it("shows both sections when protected file and non-protected-file errors are mixed", () => {
      const errors = [
        "create_pull_request:Cannot create pull request: patch modifies package manifest files (package.json). Set allow-manifest-files: true in your workflow to allow this.",
        "push_to_pull_request_branch:Branch not found",
      ].join("\n");
      const result = buildCodePushFailureContext(errors);
      expect(result).toContain("🛡️ Protected Files");
      expect(result).toContain("Code Push Failed");
      expect(result).toContain("package.json");
      expect(result).toContain("Branch not found");
    });

    it("includes yaml remediation snippet in protected file protection section", () => {
      const errors = "create_pull_request:Cannot create pull request: patch modifies package manifest files (requirements.txt). Set allow-manifest-files: true in your workflow to allow this.";
      const result = buildCodePushFailureContext(errors);
      expect(result).toContain("```yaml");
      expect(result).toContain("create-pull-request:");
      expect(result).toContain("protected-files: fallback-to-issue");
    });

    it("uses push-to-pull-request-branch key in yaml snippet for push type", () => {
      const errors = "push_to_pull_request_branch:Cannot push to pull request branch: patch modifies package manifest files (go.mod). Set manifest-files: fallback-to-issue in your workflow to allow this.";
      const result = buildCodePushFailureContext(errors);
      expect(result).toContain("push-to-pull-request-branch:");
      expect(result).toContain("protected-files: fallback-to-issue");
      expect(result).toContain("push-to-pull-request-branch:\n    protected-files:\n      policy: blocked\n      exclude:\n        - .changeset/");
      expect(result).not.toContain("create-pull-request:");
    });

    it("includes both yaml keys when both types have protected file errors", () => {
      const errors = [
        "create_pull_request:Cannot create pull request: patch modifies package manifest files (package.json). Set manifest-files: fallback-to-issue in your workflow to allow this.",
        "push_to_pull_request_branch:Cannot push to pull request branch: patch modifies package manifest files (go.mod). Set manifest-files: fallback-to-issue in your workflow to allow this.",
      ].join("\n");
      const result = buildCodePushFailureContext(errors);
      expect(result).toContain("create-pull-request:");
      expect(result).toContain("push-to-pull-request-branch:");
    });

    // ──────────────────────────────────────────────────────
    // Patch Size Exceeded
    // ──────────────────────────────────────────────────────

    it("shows patch size exceeded section for create_pull_request patch size error", () => {
      const errors = "create_pull_request:Patch size (2048 KB) exceeds maximum allowed size (1024 KB)";
      const result = buildCodePushFailureContext(errors);
      expect(result).toContain("📦 Patch Size Exceeded");
      expect(result).toContain("create-pull-request:");
      expect(result).toContain("max-patch-size:");
      expect(result).not.toContain("Code Push Failed");
      expect(result).not.toContain("Protected Files");
    });

    it("shows patch size exceeded section for push_to_pull_request_branch patch size error", () => {
      const errors = "push_to_pull_request_branch:Patch size (3072 KB) exceeds maximum allowed size (1024 KB)";
      const result = buildCodePushFailureContext(errors);
      expect(result).toContain("📦 Patch Size Exceeded");
      expect(result).toContain("push-to-pull-request-branch:");
      expect(result).toContain("max-patch-size:");
      expect(result).not.toContain("Code Push Failed");
    });

    it("shows patch size exceeded yaml snippet with both types when both have patch size errors", () => {
      const errors = ["create_pull_request:Patch size (2048 KB) exceeds maximum allowed size (1024 KB)", "push_to_pull_request_branch:Patch size (3072 KB) exceeds maximum allowed size (1024 KB)"].join("\n");
      const result = buildCodePushFailureContext(errors);
      expect(result).toContain("📦 Patch Size Exceeded");
      expect(result).toContain("create-pull-request:");
      expect(result).toContain("push-to-pull-request-branch:");
      expect(result).toContain("max-patch-size:");
    });

    it("includes PR link in patch size exceeded section when PR is provided", () => {
      const errors = "create_pull_request:Patch size (2048 KB) exceeds maximum allowed size (1024 KB)";
      const pullRequest = { number: 99, html_url: "https://github.com/owner/repo/pull/99" };
      const result = buildCodePushFailureContext(errors, pullRequest);
      expect(result).toContain("📦 Patch Size Exceeded");
      expect(result).toContain("#99");
      expect(result).toContain("https://github.com/owner/repo/pull/99");
    });

    it("includes download instructions with run ID when runUrl is provided for patch size exceeded", () => {
      const errors = "create_pull_request:Patch size (2048 KB) exceeds maximum allowed size (4096 KB)";
      const runUrl = "https://github.com/owner/repo/actions/runs/12345678";
      const result = buildCodePushFailureContext(errors, null, runUrl);
      expect(result).toContain("📥 Download the oversized patch");
      expect(result).toContain("gh run download 12345678");
      expect(result).toContain("View run and download artifacts");
      expect(result).toContain(runUrl);
      expect(result).toContain("<details>");
      expect(result).toContain("Download the oversized patch to inspect or apply manually");
    });

    it("includes generic download instructions when no runUrl is provided for patch size exceeded", () => {
      const errors = "create_pull_request:Patch size (2048 KB) exceeds maximum allowed size (4096 KB)";
      const result = buildCodePushFailureContext(errors);
      expect(result).toContain("📥 Download the oversized patch");
      expect(result).toContain("git am --3way");
      expect(result).not.toContain("gh run download");
      expect(result).toContain("<details>");
      expect(result).toContain("Download the oversized patch to inspect or apply manually");
    });

    it("does not show patch size section for generic errors", () => {
      const errors = "push_to_pull_request_branch:Branch not found";
      const result = buildCodePushFailureContext(errors);
      expect(result).not.toContain("📦 Patch Size Exceeded");
    });

    it("shows both patch size and generic sections when mixed", () => {
      const errors = ["create_pull_request:Patch size (2048 KB) exceeds maximum allowed size (1024 KB)", "push_to_pull_request_branch:Branch not found"].join("\n");
      const result = buildCodePushFailureContext(errors);
      expect(result).toContain("📦 Patch Size Exceeded");
      expect(result).toContain("Code Push Failed");
      expect(result).toContain("Branch not found");
    });

    // ──────────────────────────────────────────────────────
    // Patch Apply Failed (merge conflict)
    // ──────────────────────────────────────────────────────

    it("shows patch apply failed section for create_pull_request patch apply error", () => {
      const errors = "create_pull_request:Failed to apply patch";
      const result = buildCodePushFailureContext(errors);
      expect(result).toContain("🔀 Patch Apply Failed");
      expect(result).toContain("merge conflict");
      expect(result).toContain("`create_pull_request`");
      expect(result).toContain("Failed to apply patch");
      // Should NOT show generic "Code Push Failed" for pure patch apply errors
      expect(result).not.toContain("Code Push Failed");
    });

    it("shows patch apply failed section for push_to_pull_request_branch patch apply error", () => {
      const errors = "push_to_pull_request_branch:Failed to apply patch";
      const result = buildCodePushFailureContext(errors);
      expect(result).toContain("🔀 Patch Apply Failed");
      expect(result).toContain("`push_to_pull_request_branch`");
      expect(result).not.toContain("Code Push Failed");
    });

    it("includes PR link in patch apply failed section when PR is provided", () => {
      const errors = "create_pull_request:Failed to apply patch";
      const pullRequest = { number: 77, html_url: "https://github.com/owner/repo/pull/77" };
      const result = buildCodePushFailureContext(errors, pullRequest);
      expect(result).toContain("🔀 Patch Apply Failed");
      expect(result).toContain("#77");
      expect(result).toContain("https://github.com/owner/repo/pull/77");
    });

    it("includes patch download instructions with run ID when runUrl is provided", () => {
      const errors = "create_pull_request:Failed to apply patch";
      const runUrl = "https://github.com/owner/repo/actions/runs/12345678";
      const result = buildCodePushFailureContext(errors, null, runUrl);
      expect(result).toContain("🔀 Patch Apply Failed");
      expect(result).toContain("gh run download 12345678");
      expect(result).toContain("-n agent");
      expect(result).toContain("/tmp/agent-");
      expect(result).toContain("git am --3way");
      expect(result).toContain(runUrl);
      // Should use progressive disclosure for the apply commands
      expect(result).toContain("<details>");
      expect(result).toContain("Apply the patch manually");
    });

    it("shows generic download instructions when runUrl is not provided", () => {
      const errors = "create_pull_request:Failed to apply patch";
      const result = buildCodePushFailureContext(errors);
      expect(result).toContain("🔀 Patch Apply Failed");
      expect(result).toContain("git am --3way");
      // No specific run ID in instructions
      expect(result).not.toContain("gh run download");
      // Should still use progressive disclosure
      expect(result).toContain("<details>");
      expect(result).toContain("Apply the patch manually");
    });

    it("shows both patch apply failed and generic sections when mixed", () => {
      const errors = ["create_pull_request:Failed to apply patch", "push_to_pull_request_branch:Branch not found"].join("\n");
      const result = buildCodePushFailureContext(errors);
      expect(result).toContain("🔀 Patch Apply Failed");
      expect(result).toContain("Code Push Failed");
      expect(result).toContain("Branch not found");
    });

    it("does not show patch apply section for generic errors", () => {
      const errors = "push_to_pull_request_branch:Branch not found";
      const result = buildCodePushFailureContext(errors);
      expect(result).not.toContain("🔀 Patch Apply Failed");
    });
  });

  // ──────────────────────────────────────────────────────
  // buildPushRepoMemoryFailureContext
  // ──────────────────────────────────────────────────────

  describe("buildPushRepoMemoryFailureContext", () => {
    it("returns empty string when no failure", () => {
      expect(buildPushRepoMemoryFailureContext(false, [], "https://example.com/run")).toBe("");
    });

    it("shows generic failure message when failure but no patch size exceeded", () => {
      const result = buildPushRepoMemoryFailureContext(true, [], "https://example.com/run");
      expect(result).toContain("> [!WARNING]");
      expect(result).toContain("Repo-Memory Push Failed");
      expect(result).toContain("https://example.com/run");
      expect(result).not.toContain("📦 Repo-Memory Patch Size Exceeded");
    });

    it("shows patch size exceeded message with front matter example when patch size exceeded", () => {
      const result = buildPushRepoMemoryFailureContext(true, ["default"], "https://example.com/run");
      expect(result).toContain("📦 Repo-Memory Patch Size Exceeded");
      expect(result).toContain("`default`");
      expect(result).toContain("max-patch-size:");
      expect(result).toContain("repo-memory:");
      expect(result).not.toContain("⚠️ Repo-Memory Push Failed");
    });

    it("includes all affected memory IDs in patch size exceeded message", () => {
      const result = buildPushRepoMemoryFailureContext(true, ["default", "secondary"], "https://example.com/run");
      expect(result).toContain("`default`");
      expect(result).toContain("`secondary`");
      expect(result).toContain("id: default");
      expect(result).toContain("id: secondary");
    });

    it("shows yaml front matter snippet for each affected memory ID", () => {
      const result = buildPushRepoMemoryFailureContext(true, ["my-memory"], "https://example.com/run");
      expect(result).toContain("```yaml");
      expect(result).toContain("repo-memory:");
      expect(result).toContain("id: my-memory");
      expect(result).toContain("max-patch-size: 51200");
    });
  });

  // ──────────────────────────────────────────────────────
  // buildAppTokenMintingFailedContext
  // ──────────────────────────────────────────────────────

  describe("buildAppTokenMintingFailedContext", () => {
    let buildAppTokenMintingFailedContext;
    const fs = require("fs");
    const path = require("path");
    const templateContent = fs.readFileSync(path.join(__dirname, "../md/app_token_minting_failed.md"), "utf8");
    const originalReadFileSync = fs.readFileSync.bind(fs);

    beforeEach(() => {
      vi.resetModules();
      // Stub readFileSync so the runtime path resolves to the source-tree template
      fs.readFileSync = (filePath, encoding) => {
        if (typeof filePath === "string" && filePath.includes("app_token_minting_failed.md")) {
          return templateContent;
        }
        return originalReadFileSync(filePath, encoding);
      };
      ({ buildAppTokenMintingFailedContext } = require("./handle_agent_failure.cjs"));
    });

    afterEach(() => {
      fs.readFileSync = originalReadFileSync;
    });

    it("returns empty string when no failure", () => {
      expect(buildAppTokenMintingFailedContext(false)).toBe("");
    });

    it("returns formatted error message when app token minting failed", () => {
      const result = buildAppTokenMintingFailedContext(true);
      expect(result).toContain("GitHub App Authentication Failed");
      expect(result).toContain("App ID");
      expect(result).toContain("private key");
      expect(result).toContain("installed");
    });

    it("includes actionable remediation steps", () => {
      const result = buildAppTokenMintingFailedContext(true);
      expect(result).toContain("required permissions");
      expect(result).toContain("https://github.github.com/gh-aw/reference/safe-outputs/");
    });
  });

  // ──────────────────────────────────────────────────────
  // buildLockdownCheckFailedContext
  // ──────────────────────────────────────────────────────

  describe("buildLockdownCheckFailedContext", () => {
    let buildLockdownCheckFailedContext;
    const fs = require("fs");
    const path = require("path");
    const templateContent = fs.readFileSync(path.join(__dirname, "../md/lockdown_check_failed.md"), "utf8");
    const originalReadFileSync = fs.readFileSync.bind(fs);

    beforeEach(() => {
      vi.resetModules();
      process.env.RUNNER_TEMP = "/nonexistent";
      // Stub readFileSync so the runtime path resolves to the source-tree template
      fs.readFileSync = (filePath, encoding) => {
        if (typeof filePath === "string" && filePath.includes("lockdown_check_failed.md")) {
          return templateContent;
        }
        return originalReadFileSync(filePath, encoding);
      };
      ({ buildLockdownCheckFailedContext } = require("./handle_agent_failure.cjs"));
    });

    afterEach(() => {
      fs.readFileSync = originalReadFileSync;
      delete process.env.RUNNER_TEMP;
    });

    it("returns empty string when no failure", () => {
      expect(buildLockdownCheckFailedContext(false)).toBe("");
    });

    it("returns formatted error message when lockdown check failed", () => {
      const result = buildLockdownCheckFailedContext(true);
      expect(result).toContain("Lockdown Check Failed");
    });

    it("includes token configuration guidance", () => {
      const result = buildLockdownCheckFailedContext(true);
      expect(result).toContain("GH_AW_GITHUB_TOKEN");
      expect(result).toContain("gh aw secrets set");
    });

    it("includes strict mode guidance", () => {
      const result = buildLockdownCheckFailedContext(true);
      expect(result).toContain("gh aw compile --strict");
    });
  });

  // ──────────────────────────────────────────────────────
  // buildStaleLockFileFailedContext
  // ──────────────────────────────────────────────────────

  describe("buildStaleLockFileFailedContext", () => {
    let buildStaleLockFileFailedContext;
    const fs = require("fs");
    const path = require("path");
    const templateContent = fs.readFileSync(path.join(__dirname, "../md/stale_lock_file_failed.md"), "utf8");
    const originalReadFileSync = fs.readFileSync.bind(fs);

    beforeEach(() => {
      vi.resetModules();
      process.env.RUNNER_TEMP = "/nonexistent";
      fs.readFileSync = (filePath, encoding) => {
        if (typeof filePath === "string" && filePath.includes("stale_lock_file_failed.md")) {
          return templateContent;
        }
        return originalReadFileSync(filePath, encoding);
      };
      ({ buildStaleLockFileFailedContext } = require("./handle_agent_failure.cjs"));
    });

    afterEach(() => {
      fs.readFileSync = originalReadFileSync;
      delete process.env.RUNNER_TEMP;
    });

    it("returns empty string when check did not fail", () => {
      expect(buildStaleLockFileFailedContext(false)).toBe("");
    });

    it("returns formatted context when stale lock file check failed", () => {
      const result = buildStaleLockFileFailedContext(true);
      expect(result).toBeTruthy();
      expect(result.length).toBeGreaterThan(0);
    });

    it("includes recompile guidance", () => {
      const result = buildStaleLockFileFailedContext(true);
      expect(result).toContain("gh aw compile");
    });

    it("includes guidance on how to disable the check", () => {
      const result = buildStaleLockFileFailedContext(true);
      expect(result).toContain("stale-check: false");
    });

    it("includes debug logging guidance", () => {
      const result = buildStaleLockFileFailedContext(true);
      expect(result).toContain("[hash-debug]");
    });
  });

  // ──────────────────────────────────────────────────────
  // buildOAuthTokenCheckFailedContext
  // ──────────────────────────────────────────────────────

  describe("buildOAuthTokenCheckFailedContext", () => {
    let buildOAuthTokenCheckFailedContext;
    const fs = require("fs");
    const path = require("path");
    const templateContent = fs.readFileSync(path.join(__dirname, "../md/oauth_token_check_failed.md"), "utf8");
    const originalReadFileSync = fs.readFileSync.bind(fs);

    beforeEach(() => {
      vi.resetModules();
      process.env.RUNNER_TEMP = "/nonexistent";
      fs.readFileSync = (filePath, encoding) => {
        if (typeof filePath === "string" && filePath.includes("oauth_token_check_failed.md")) {
          return templateContent;
        }
        return originalReadFileSync(filePath, encoding);
      };
      ({ buildOAuthTokenCheckFailedContext } = require("./handle_agent_failure.cjs"));
    });

    afterEach(() => {
      fs.readFileSync = originalReadFileSync;
      delete process.env.RUNNER_TEMP;
    });

    it("returns empty string when check did not fail", () => {
      expect(buildOAuthTokenCheckFailedContext(false, "https://example.com/runs/123")).toBe("");
    });

    it("returns formatted context when OAuth token check failed", () => {
      const result = buildOAuthTokenCheckFailedContext(true, "https://example.com/runs/123");
      expect(result).toBeTruthy();
      expect(result.length).toBeGreaterThan(0);
    });

    it("includes OAuth token detection message", () => {
      const result = buildOAuthTokenCheckFailedContext(true, "https://example.com/runs/123");
      expect(result).toContain("OAuth Token Detected");
    });

    it("includes fine-grained PAT replacement guidance", () => {
      const result = buildOAuthTokenCheckFailedContext(true, "https://example.com/runs/123");
      expect(result).toContain("fine-grained Personal Access Token");
      expect(result).toContain("github_pat_");
    });

    it("includes run URL link", () => {
      const runUrl = "https://github.com/org/repo/actions/runs/99999";
      const result = buildOAuthTokenCheckFailedContext(true, runUrl);
      expect(result).toContain(runUrl);
    });
  });

  // ──────────────────────────────────────────────────────
  // buildTimeoutContext
  // ──────────────────────────────────────────────────────

  describe("buildTimeoutContext", () => {
    let buildTimeoutContext;
    const fs = require("fs");
    const path = require("path");
    const templateContent = fs.readFileSync(path.join(__dirname, "../md/agent_timeout.md"), "utf8");
    const originalReadFileSync = fs.readFileSync.bind(fs);

    beforeEach(() => {
      vi.resetModules();
      process.env.RUNNER_TEMP = "/nonexistent";
      // Stub readFileSync so the runtime path resolves to the source-tree template
      fs.readFileSync = (filePath, encoding) => {
        if (typeof filePath === "string" && filePath.includes("agent_timeout.md")) {
          return templateContent;
        }
        return originalReadFileSync(filePath, encoding);
      };
      ({ buildTimeoutContext } = require("./handle_agent_failure.cjs"));
    });

    afterEach(() => {
      fs.readFileSync = originalReadFileSync;
      delete process.env.RUNNER_TEMP;
    });

    it("returns empty string when not timed out", () => {
      expect(buildTimeoutContext(false, "20")).toBe("");
      expect(buildTimeoutContext(false, "")).toBe("");
    });

    it("returns formatted error message when timed out", () => {
      const result = buildTimeoutContext(true, "20");
      expect(result).toContain("Agent Timed Out");
      expect(result).toContain("20");
      expect(result).toContain("30");
      expect(result).toContain("timeout-minutes");
    });

    it("uses default of 20 minutes when timeoutMinutes is empty", () => {
      const result = buildTimeoutContext(true, "");
      expect(result).toContain("20");
      expect(result).toContain("30");
    });

    it("suggests current + 10 minutes", () => {
      const result = buildTimeoutContext(true, "45");
      expect(result).toContain("45");
      expect(result).toContain("55");
    });
  });

  // ──────────────────────────────────────────────────────
  // buildOptimizeTokenConsumptionContext
  // ──────────────────────────────────────────────────────

  describe("buildOptimizeTokenConsumptionContext", () => {
    let buildOptimizeTokenConsumptionContext;
    const fs = require("fs");
    const path = require("path");
    const templateContent = fs.readFileSync(path.join(__dirname, "../md/optimize_token_consumption_context.md"), "utf8");
    const originalReadFileSync = fs.readFileSync.bind(fs);

    beforeEach(() => {
      vi.resetModules();
      process.env.RUNNER_TEMP = "/nonexistent";
      // Stub readFileSync so the runtime path resolves to the source-tree template
      fs.readFileSync = (filePath, encoding) => {
        if (typeof filePath === "string" && filePath.includes("optimize_token_consumption_context.md")) {
          return templateContent;
        }
        return originalReadFileSync(filePath, encoding);
      };
      ({ buildOptimizeTokenConsumptionContext } = require("./handle_agent_failure.cjs"));
    });

    afterEach(() => {
      fs.readFileSync = originalReadFileSync;
      delete process.env.RUNNER_TEMP;
    });

    it("returns empty string when no guardrail was triggered", () => {
      const result = buildOptimizeTokenConsumptionContext({
        maxAICreditsExceeded: false,
        hasDailyAICExceeded: false,
        hasToolDenialsExceeded: false,
        isTimedOut: false,
        runUrl: "https://github.com/owner/repo/actions/runs/123",
      });
      expect(result).toBe("");
    });

    it("returns optimize context when maxAICreditsExceeded is true", () => {
      const result = buildOptimizeTokenConsumptionContext({
        maxAICreditsExceeded: true,
        hasDailyAICExceeded: false,
        hasToolDenialsExceeded: false,
        isTimedOut: false,
        runUrl: "https://github.com/owner/repo/actions/runs/123",
      });
      expect(result).toContain("Optimize token consumption");
      expect(result).toContain("max-ai-credits");
      expect(result).toContain("https://github.com/owner/repo/actions/runs/123");
      expect(result).toContain("optimize.md");
    });

    it("returns optimize context when hasDailyAICExceeded is true", () => {
      const result = buildOptimizeTokenConsumptionContext({
        maxAICreditsExceeded: false,
        hasDailyAICExceeded: true,
        hasToolDenialsExceeded: false,
        isTimedOut: false,
        runUrl: "https://github.com/owner/repo/actions/runs/456",
      });
      expect(result).toContain("max-daily-ai-credits");
    });

    it("returns optimize context when hasToolDenialsExceeded is true", () => {
      const result = buildOptimizeTokenConsumptionContext({
        maxAICreditsExceeded: false,
        hasDailyAICExceeded: false,
        hasToolDenialsExceeded: true,
        isTimedOut: false,
        runUrl: "https://github.com/owner/repo/actions/runs/456",
      });
      expect(result).toContain("max-tool-denials");
    });

    it("returns optimize context when isTimedOut is true", () => {
      const result = buildOptimizeTokenConsumptionContext({
        maxAICreditsExceeded: false,
        hasDailyAICExceeded: false,
        hasToolDenialsExceeded: false,
        isTimedOut: true,
        runUrl: "https://github.com/owner/repo/actions/runs/789",
      });
      expect(result).toContain("max-turns / timeout");
    });

    it("prefers maxAICreditsExceeded label when multiple guardrails are true", () => {
      const result = buildOptimizeTokenConsumptionContext({
        maxAICreditsExceeded: true,
        hasDailyAICExceeded: true,
        hasToolDenialsExceeded: false,
        isTimedOut: false,
        runUrl: "https://github.com/owner/repo/actions/runs/789",
      });
      expect(result).toContain("max-ai-credits");
    });
  });

  // ──────────────────────────────────────────────────────
  // timeout classification (isTimedOut logic in main)
  // ──────────────────────────────────────────────────────

  describe("timeout classification", () => {
    // Mirrors the classification logic in main():
    //   const isTimedOut = agentConclusion === "timed_out" || agenticEngineTimeout;
    // This ensures step-level timeouts (detected via signal in the engine log)
    // are treated as timeouts even when agentConclusion is "failure".
    function classifyTimeout(agentConclusion, agenticEngineTimeout) {
      return agentConclusion === "timed_out" || agenticEngineTimeout;
    }

    it("detects job-level timeout (agentConclusion === 'timed_out')", () => {
      expect(classifyTimeout("timed_out", false)).toBe(true);
    });

    it("detects step-level timeout (agentConclusion === 'failure' with agenticEngineTimeout)", () => {
      expect(classifyTimeout("failure", true)).toBe(true);
    });

    it("detects timeout when both indicators are present", () => {
      expect(classifyTimeout("timed_out", true)).toBe(true);
    });

    it("does not flag timeout for plain failure without engine timeout signal", () => {
      expect(classifyTimeout("failure", false)).toBe(false);
    });

    it("does not flag timeout for successful completion", () => {
      expect(classifyTimeout("success", false)).toBe(false);
    });

    it("does not flag timeout for cancelled job", () => {
      expect(classifyTimeout("cancelled", false)).toBe(false);
    });
  });

  describe("shouldBuildEngineFailureContext", () => {
    const { shouldBuildEngineFailureContext } = require("./handle_agent_failure.cjs");

    it("returns true for plain failure without timeout or tool-denials-exceeded", () => {
      expect(shouldBuildEngineFailureContext("failure", false, false)).toBe(true);
    });

    it("returns false when timeout is detected", () => {
      expect(shouldBuildEngineFailureContext("failure", false, true)).toBe(false);
    });

    it("returns false when tool-denials-exceeded is present", () => {
      expect(shouldBuildEngineFailureContext("failure", true, false)).toBe(false);
    });

    it("returns false when missing model pricing error is present", () => {
      expect(shouldBuildEngineFailureContext("failure", false, false, true)).toBe(false);
    });

    it("returns false for classified terminal-output failures to keep raw engine logs out of issues", () => {
      expect(shouldBuildEngineFailureContext("failure", false, false, false, false, true)).toBe(false);
    });

    it("returns false for non-failure conclusions", () => {
      expect(shouldBuildEngineFailureContext("timed_out", false, true)).toBe(false);
      expect(shouldBuildEngineFailureContext("success", false, false)).toBe(false);
    });
  });

  describe("isIssueWritePermissionError", () => {
    const { isIssueWritePermissionError } = require("./handle_agent_failure.cjs");

    it("returns true for 403 Resource not accessible by integration", () => {
      expect(isIssueWritePermissionError({ status: 403, message: "Resource not accessible by integration" })).toBe(true);
    });

    it("returns true for 403 insufficient permissions", () => {
      expect(isIssueWritePermissionError({ status: 403, message: "Insufficient permissions to create issue" })).toBe(true);
    });

    it("returns true for 403 resource not accessible by personal access token", () => {
      expect(isIssueWritePermissionError({ status: 403, message: "Resource not accessible by personal access token" })).toBe(true);
    });

    it("returns false for non-403 errors", () => {
      expect(isIssueWritePermissionError({ status: 500, message: "Internal server error" })).toBe(false);
    });
  });

  // ──────────────────────────────────────────────────────
  // buildEngineFailureContext
  // ──────────────────────────────────────────────────────

  describe("buildSafeOutputsCliInvocationContext", () => {
    let buildSafeOutputsCliInvocationContext;
    let isDroppedPipeSafeOutputsCommand;
    const fs = require("fs");
    const path = require("path");
    const os = require("os");

    /** @type {string} */
    let tmpDir;
    /** @type {string} */
    let stdioLogPath;

    beforeEach(() => {
      vi.resetModules();
      tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), "aw-test-"));
      stdioLogPath = path.join(tmpDir, "agent-stdio.log");
      process.env.GH_AW_AGENT_OUTPUT = path.join(tmpDir, "agent_output.json");
      ({ buildSafeOutputsCliInvocationContext, isDroppedPipeSafeOutputsCommand } = require("./handle_agent_failure.cjs"));
    });

    afterEach(() => {
      delete process.env.GH_AW_AGENT_OUTPUT;
      if (fs.existsSync(tmpDir)) {
        fs.rmSync(tmpDir, { recursive: true, force: true });
      }
    });

    it("returns empty string when the transcript is missing", () => {
      expect(buildSafeOutputsCliInvocationContext()).toBe("");
    });

    it("returns empty string when the transcript has no safeoutputs commands", () => {
      fs.writeFileSync(stdioLogPath, "analysis complete\nnothing to report\n");
      expect(buildSafeOutputsCliInvocationContext()).toBe("");
    });

    it("lists safeoutputs commands found in the transcript", () => {
      fs.writeFileSync(stdioLogPath, `printf '{"message":"no action needed"}' | safeoutputs noop .\n`);
      const result = buildSafeOutputsCliInvocationContext();
      expect(result).toContain("safeoutputs` commands found in the agent transcript");
      expect(result).toContain("safeoutputs noop .");
      expect(result).not.toContain("never ran");
    });

    it("diagnoses a dropped pipe before safeoutputs", () => {
      fs.writeFileSync(stdioLogPath, `printf '{"message":"no action needed"}' safeoutputs noop .\n`);
      const result = buildSafeOutputsCliInvocationContext();
      expect(result).toContain("the CLI never ran");
      expect(result).toContain('safeoutputs <tool> \'{"key":"value"}\'');
    });

    it("deduplicates repeated commands", () => {
      fs.writeFileSync(stdioLogPath, `safeoutputs noop --message "done"\nsafeoutputs noop --message "done"\n`);
      const result = buildSafeOutputsCliInvocationContext();
      const occurrences = result.split(`safeoutputs noop --message "done"`).length - 1;
      expect(occurrences).toBe(1);
    });

    it("classifies piped and unpiped invocations", () => {
      expect(isDroppedPipeSafeOutputsCommand(`printf '{"message":"x"}' safeoutputs noop .`)).toBe(true);
      expect(isDroppedPipeSafeOutputsCommand(`printf '{"message":"x"}' | safeoutputs noop .`)).toBe(false);
      expect(isDroppedPipeSafeOutputsCommand(`printf '{"message":">"}' safeoutputs noop .`)).toBe(true);
      expect(isDroppedPipeSafeOutputsCommand(`mkdir -p out; printf '{"message":"x"}' safeoutputs noop .`)).toBe(true);
      expect(isDroppedPipeSafeOutputsCommand(`echo "$(safeoutputs noop .)"`)).toBe(false);
      expect(isDroppedPipeSafeOutputsCommand(`printf '{}' $(safeoutputs noop .)`)).toBe(false);
      expect(isDroppedPipeSafeOutputsCommand("printf '{}' `safeoutputs noop .`")).toBe(false);
      expect(isDroppedPipeSafeOutputsCommand(`safeoutputs noop --message "x"`)).toBe(false);
    });

    it("does not render Markdown fence delimiters from command excerpts", () => {
      fs.writeFileSync(stdioLogPath, "safeoutputs noop --message '```\\n'");
      const result = buildSafeOutputsCliInvocationContext();
      expect(result).toContain("````bash");
      expect(result).toContain("'```");
    });
  });

  describe("buildEngineFailureContext", () => {
    let buildEngineFailureContext;
    const fs = require("fs");
    const path = require("path");
    const os = require("os");

    /** @type {string} */
    let tmpDir;
    /** @type {string} */
    let stdioLogPath;

    /** @type {string} */
    let promptsDir;

    beforeEach(() => {
      vi.resetModules();
      tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), "aw-test-"));
      stdioLogPath = path.join(tmpDir, "agent-stdio.log");
      process.env.GH_AW_OTEL_JSONL_PATH = path.join(tmpDir, "otel.jsonl");
      promptsDir = path.join(tmpDir, "gh-aw", "prompts");
      fs.mkdirSync(promptsDir, { recursive: true });
      fs.writeFileSync(path.join(promptsDir, "engine_rate_limit_429.md"), ENGINE_RATE_LIMIT_TEMPLATE);
      fs.copyFileSync(path.join(__dirname, "../md/engine_driver_failure.md"), path.join(promptsDir, "engine_driver_failure.md"));
      fs.writeFileSync(path.join(promptsDir, "engine_max_runs_exceeded.md"), ENGINE_MAX_RUNS_EXCEEDED_TEMPLATE);
      fs.writeFileSync(path.join(promptsDir, "max_cache_misses_exceeded.md"), ENGINE_MAX_CACHE_MISSES_EXCEEDED_TEMPLATE);
      fs.writeFileSync(path.join(promptsDir, "shell_expansion_guard_rejected.md"), "SHELL GUARD TEMPLATE");
      process.env.GH_AW_AGENT_OUTPUT = path.join(tmpDir, "agent_output.json");
      process.env.RUNNER_TEMP = tmpDir;
      ({ buildEngineFailureContext } = require("./handle_agent_failure.cjs"));
    });

    afterEach(() => {
      delete process.env.GH_AW_AGENT_OUTPUT;
      delete process.env.GH_AW_ENGINE_ID;
      delete process.env.GH_AW_MAX_CACHE_MISSES_EXCEEDED;
      delete process.env.GH_AW_SHELL_EXPANSION_GUARD_REJECTED;
      delete process.env.GH_AW_OTEL_JSONL_PATH;
      delete process.env.RUNNER_TEMP;
      // Clean up temp dir
      if (fs.existsSync(tmpDir)) {
        fs.rmSync(tmpDir, { recursive: true, force: true });
      }
    });

    it("returns empty string when log file does not exist", () => {
      // stdioLogPath not written — file does not exist
      expect(buildEngineFailureContext()).toBe("");
    });

    it("reports a nonzero driver exit even when the stdio log is missing", () => {
      fs.writeFileSync(path.join(tmpDir, "agent_execution_exit_code.txt"), "127");
      const result = buildEngineFailureContext();
      expect(result).toContain("```text\nDriver exit code: 127\n```");
      expect(result).toContain("<details>\n<summary>Error details:</summary>");
      expect(result).toContain("terminated before producing output");
    });

    it.each(["1", "127", "255"])("uses only validated driver metadata in generic failures (exit %s)", exitCode => {
      fs.writeFileSync(path.join(tmpDir, "agent_execution_exit_code.txt"), exitCode);
      fs.writeFileSync(stdioLogPath, "Error: agent-generated diagnostic\n");
      const readSpy = vi.spyOn(fs, "readFileSync");
      try {
        const result = buildEngineFailureContext({ metadataOnly: true });
        expect(result).toContain(`**Driver exit code:** \`${exitCode}\`\n\n`);
        expect(result).toContain("**Failure boundary:** Engine driver process.");
        expect(result).toContain("does not identify the cause or establish a provider outage");
        expect(result).toContain("downstream publishing failures must be diagnosed separately");
        expect(result).not.toContain("agent-generated diagnostic");
        expect(readSpy.mock.calls.some(([file]) => file === stdioLogPath)).toBe(false);
      } finally {
        readSpy.mockRestore();
      }
    });

    it.each(["0", "256", "1\nagent-generated diagnostic", "Error: agent-generated diagnostic"])("omits invalid driver metadata without falling back to log text: %s", exitCode => {
      fs.writeFileSync(path.join(tmpDir, "agent_execution_exit_code.txt"), exitCode);
      fs.writeFileSync(stdioLogPath, "Error: agent-generated diagnostic\n");
      expect(buildEngineFailureContext({ metadataOnly: true })).toBe("");
    });

    it("reports the driver exit alongside stderr captured in the stdio log", () => {
      fs.writeFileSync(path.join(tmpDir, "agent_execution_exit_code.txt"), "1");
      fs.writeFileSync(stdioLogPath, "Error: Refusing to use symlink as bind mountpoint: /usr/local/bin/npm\n");
      const result = buildEngineFailureContext();
      expect(result).toContain("Driver exit code: 1");
      expect(result).toContain("Refusing to use symlink as bind mountpoint");
    });

    it("ignores invalid or successful driver exit codes", () => {
      fs.writeFileSync(path.join(tmpDir, "agent_execution_exit_code.txt"), "1\nsecret");
      expect(buildEngineFailureContext()).toBe("");
      fs.writeFileSync(path.join(tmpDir, "agent_execution_exit_code.txt"), "0");
      expect(buildEngineFailureContext()).toBe("");
    });

    it("returns empty string when log file is empty", () => {
      fs.writeFileSync(stdioLogPath, "");
      expect(buildEngineFailureContext()).toBe("");
    });

    it("returns empty string when log file contains only whitespace", () => {
      fs.writeFileSync(stdioLogPath, "   \n\n   ");
      expect(buildEngineFailureContext()).toBe("");
    });

    it("detects ERROR: prefix pattern (Codex/generic CLI)", () => {
      fs.writeFileSync(stdioLogPath, "ERROR: quota exceeded\n");
      const result = buildEngineFailureContext();
      expect(result).toContain("Engine Failure");
      expect(result).toContain("quota exceeded");
      expect(result).toContain("Error details:");
      expect(result).toContain("<details>\n<summary>Error details:</summary>\n\n```text\nquota exceeded\n```\n\n</details>");
      expect(result).toContain("> [!WARNING]");
    });

    it("returns dedicated context for engine 429/rate-limit failures in stdio logs", () => {
      fs.writeFileSync(stdioLogPath, "Failed to get response from the AI model; retried 5 times. Last error: CAPIError: 429 429 Sorry, you've exceeded your rate limit for utility models.\n");
      const result = buildEngineFailureContext();
      expect(result).toContain("Engine Rate Limited (HTTP 429)");
      expect(result).toContain("OTLP telemetry");
      expect(result).not.toContain("Last agent output");
    });

    it("returns dedicated context for max-runs guardrail failures in stdio logs", () => {
      fs.writeFileSync(stdioLogPath, '[ERROR] API error (attempt 1/11): {"error":{"type":"max_runs_exceeded","message":"Maximum LLM invocations exceeded (50 / 50)."}}\n');
      const result = buildEngineFailureContext();
      expect(result).toContain("Engine Max Runs Exceeded");
      expect(result).toContain("max-runs guardrail");
      expect(result).not.toContain("Last agent output");
    });

    it("returns dedicated context when only max-runs message text is present", () => {
      fs.writeFileSync(stdioLogPath, "Maximum LLM invocations exceeded (50 / 50).\n");
      const result = buildEngineFailureContext();
      expect(result).toContain("Engine Max Runs Exceeded");
      expect(result).toContain("max-runs guardrail");
      expect(result).not.toContain("Last agent output");
    });

    it("returns dedicated context for max-cache-misses failures in stdio logs", () => {
      fs.writeFileSync(
        stdioLogPath,
        '2026-07-30T06:14:50.000Z [ERROR] Error in API request: 403 {"error":{"type":"max_cache_misses_exceeded","message":"Maximum consecutive cache misses exceeded (6 / 5).","consecutive_cache_misses":6,"max_cache_misses":5}}\n'
      );
      const result = buildEngineFailureContext();
      expect(result).toContain("Engine Cache Miss Limit Exceeded");
      expect(result).toContain("cache misses guardrail");
      expect(result).not.toContain("Last agent output");
    });

    it("returns dedicated context when max-cache-misses is only present in structured logs", () => {
      const logDir = path.join(tmpDir, "sandbox", "firewall", "logs", "api-proxy-logs");
      fs.mkdirSync(logDir, { recursive: true });
      fs.writeFileSync(path.join(logDir, "event-logs.jsonl"), `${JSON.stringify({ type: "max_cache_misses_exceeded", consecutive_cache_misses: 6, max_cache_misses: 5 })}\n`);
      fs.writeFileSync(stdioLogPath, "Agent terminated unexpectedly without clear error details\n");
      process.env.GH_AW_MAX_CACHE_MISSES_EXCEEDED = "true";
      const result = buildEngineFailureContext();
      expect(result).toContain("Engine Cache Miss Limit Exceeded");
      expect(result).not.toContain("Last agent output");
    });

    it("returns dedicated context for shell expansion guard rejections in stdio logs", () => {
      fs.writeFileSync(stdioLogPath, "Command rejected: shell command contains dangerous patterns that could enable arbitrary code execution. Please rewrite the command without these expansion patterns.\n");
      const result = buildEngineFailureContext();
      expect(result).toContain("SHELL GUARD TEMPLATE");
      expect(result).not.toContain("Last agent output");
    });

    it("returns dedicated context when shell expansion guard rejection is only present in detection output", () => {
      fs.writeFileSync(stdioLogPath, "Agent terminated unexpectedly without clear error details\n");
      const result = buildEngineFailureContext({ shellExpansionGuardRejected: true });
      expect(result).toContain("SHELL GUARD TEMPLATE");
      expect(result).not.toContain("Last agent output");
    });

    it("suppresses engine 429 context when max-ai-credits-exceeded takes precedence", () => {
      fs.writeFileSync(stdioLogPath, "Failed to get response from the AI model; retried 5 times. Last error: CAPIError: 429 429 Sorry, you've exceeded your rate limit for utility models.\n");
      const result = buildEngineFailureContext({ suppressEngineRateLimit429: true });
      expect(result).not.toContain("Engine Rate Limited (HTTP 429)");
      expect(result).toContain("Engine Failure");
    });

    it("returns dedicated context when 429/rate-limit is only present in OTLP mirror", () => {
      fs.writeFileSync(stdioLogPath, "Agent terminated unexpectedly without clear error details\n");
      fs.writeFileSync(
        process.env.GH_AW_OTEL_JSONL_PATH,
        JSON.stringify({
          resourceSpans: [
            {
              scopeSpans: [
                {
                  spans: [
                    {
                      name: "gh-aw.agent.conclusion",
                      status: { code: 2, message: "agent failure: CAPIError: 429 Too Many Requests" },
                    },
                  ],
                },
              ],
            },
          ],
        }) + "\n"
      );
      const result = buildEngineFailureContext();
      expect(result).toContain("Engine Rate Limited (HTTP 429)");
      expect(result).toContain("OTLP telemetry");
      expect(result).not.toContain("Last agent output");
    });

    it("omits masked log tails and mask commands", () => {
      const logLines = ["   The Docker agent cgroup cannot be passed through.", "token is 79aab19823c27dbc1f3fcd49f16666ca8ab130b4b234b54f286cfcae347a844d", "::add-mask::79aab19823c27dbc1f3fcd49f16666ca8ab130b4b234b54f286cfcae347a844d"];
      fs.writeFileSync(stdioLogPath, logLines.join("\n") + "\n");

      const result = buildEngineFailureContext();

      expect(result).not.toContain("Last agent output");
      expect(result).not.toContain("::add-mask::");
      expect(result).not.toContain("79aab19823c27dbc1f3fcd49f16666ca8ab130b4b234b54f286cfcae347a844d");
      expect(result).not.toContain("token is");
      expect(result).toContain("Raw agent output is omitted");
    });

    it("surfaces the harness terminal error instead of infrastructure noise", () => {
      const logLines = [
        "[WARN] ⚠️  --pids-limit/container.pidsLimit is not supported by this microVM runtime and will be ignored.",
        "   The Docker agent cgroup cannot be passed through, so pids.max/pids.current are unavailable.",
        "[copilot-harness] copilot-sdk: starting headless Copilot CLI server",
        "[copilot-harness] unexpected error: copilot-sdk headless server did not become ready on 127.0.0.1:3002 within 5000ms (connect ETIMEDOUT 127.0.0.1:3002)",
        "[INFO] [cloud-hypervisor] Agent command exited with code 1",
        "[WARN] Command completed with exit code: 1",
        "Process exiting with code: 1",
      ];
      fs.writeFileSync(stdioLogPath, logLines.join("\n") + "\n");

      const result = buildEngineFailureContext();

      expect(result).toContain("Error details:");
      expect(result).toContain("copilot-sdk headless server did not become ready on 127.0.0.1:3002");
      expect(result).not.toContain("Last agent output");
      expect(result).not.toContain("pids.max/pids.current");
    });

    it("omits infrastructure continuation lines and arbitrary agent output", () => {
      const logLines = [
        "[WARN] ⚠️  --pids-limit/container.pidsLimit is not supported by this microVM runtime and will be ignored.",
        "   The Docker agent cgroup cannot be passed through, so pids.max/pids.current are unavailable.",
        "agent produced this final line",
      ];
      fs.writeFileSync(stdioLogPath, logLines.join("\n") + "\n");

      const result = buildEngineFailureContext();

      expect(result).not.toContain("Last agent output");
      expect(result).not.toContain("agent produced this final line");
      expect(result).not.toContain("pids.max/pids.current");
    });

    it("treats a log of infrastructure lines and their continuations as producing no output", () => {
      const logLines = [
        "[WARN] ⚠️  --pids-limit/container.pidsLimit is not supported by this microVM runtime and will be ignored.",
        "   The Docker agent cgroup cannot be passed through, so pids.max/pids.current are unavailable.",
        "[WARN] Command completed with exit code: 1",
        "Process exiting with code: 1",
      ];
      fs.writeFileSync(stdioLogPath, logLines.join("\n") + "\n");

      const result = buildEngineFailureContext();

      expect(result).toContain("terminated before producing output");
      expect(result).not.toContain("Last agent output");
    });

    it("redacts masked values from engine error details", () => {
      const logLines = ["::add-mask::sup3rs3cr3t", "Error: authentication failed with token sup3rs3cr3t"];
      fs.writeFileSync(stdioLogPath, logLines.join("\n") + "\n");

      const result = buildEngineFailureContext();

      expect(result).toContain("Error details:");
      expect(result).toContain("authentication failed with token [REDACTED]");
      expect(result).not.toContain("sup3rs3cr3t");
    });

    it("redacts an entire runtime mask when built-in patterns match only its prefix", () => {
      const secret = `sk-proj-${"a".repeat(64)}${"b".repeat(16)}`;
      fs.writeFileSync(stdioLogPath, `::add-mask::${secret}\nError: authentication failed with ${secret}\n`);
      const result = buildEngineFailureContext();
      expect(result).toContain("authentication failed with [REDACTED]");
      expect(result).not.toContain("b".repeat(16));
    });

    it("cannot close the error code fence with embedded Markdown", () => {
      fs.writeFileSync(stdioLogPath, "Error: ``` **untrusted error**\n");
      const result = buildEngineFailureContext();
      expect(result).toContain("<details>\n<summary>Error details:</summary>");
      expect(result).toContain("````text\n");
      expect(result).toMatch(/````\n\n<\/details>/);
    });

    it("detects Error: prefix pattern (Node.js style)", () => {
      fs.writeFileSync(stdioLogPath, "Error: connect ECONNREFUSED 127.0.0.1:8080\n");
      const result = buildEngineFailureContext();
      expect(result).toContain("Engine Failure");
      expect(result).toContain("connect ECONNREFUSED 127.0.0.1:8080");
    });

    it("suppresses recovered no-deferred-marker retry errors without publishing the log tail", () => {
      const logLines = [
        "[claude-harness] attempt 1: partial execution — will retry with --continue",
        "Error: No deferred tool marker found in the resumed session. Either the session was not deferred, the marker is stale (tool already ran), or it exceeds the tail-scan window. Provide a prompt to continue the conversation.",
        "[claude-harness] attempt 2: no deferred tool marker on --continue — retrying as fresh run (failure_reason=harness_retry_path_invalid, --continue disabled permanently, attempt 3/4)",
        "[claude-harness] attempt 3: spawning: claude --print",
        "2026-08-11T09:12:53.245Z [ERROR] API error (attempt 11/11): undefined Connection error.",
        "[claude-harness] all 3 retries exhausted — giving up (exitCode=1)",
      ];
      fs.writeFileSync(stdioLogPath, logLines.join("\n") + "\n");

      const result = buildEngineFailureContext();

      expect(result).toContain("Engine Failure");
      expect(result).not.toContain("Last agent output");
      expect(result).not.toContain("Connection error");
      expect(result).toContain("Review the workflow run logs");
      expect(result).not.toContain("No deferred tool marker");
      expect(result).not.toContain("Error details:");
    });

    it("still surfaces unrecovered no-deferred-marker errors", () => {
      fs.writeFileSync(stdioLogPath, "Error: No deferred tool marker found in the resumed session.\n");
      const result = buildEngineFailureContext();
      expect(result).toContain("Engine Failure");
      expect(result).toContain("No deferred tool marker found");
      expect(result).toContain("Error details:");
    });

    it("surfaces a terminal no-deferred-marker error that follows a recovered one", () => {
      const logLines = [
        "Error: No deferred tool marker found in the resumed session.",
        "[claude-harness] attempt 2: no deferred tool marker on --continue — retrying as fresh run (failure_reason=harness_retry_path_invalid, --continue disabled permanently, attempt 3/4)",
        "Error: No deferred tool marker found in the resumed session.",
        "[claude-harness] attempt 3: no deferred tool marker — not retriable via --continue (failure_reason=harness_retry_path_invalid)",
      ];
      fs.writeFileSync(stdioLogPath, logLines.join("\n") + "\n");

      const result = buildEngineFailureContext();

      expect(result).toContain("Error details:");
      expect(result).toContain("No deferred tool marker found");
    });

    it("does not treat agent output quoting the recovery phrase as a harness recovery", () => {
      const logLines = ["Error: No deferred tool marker found in the resumed session.", "The log said: no deferred tool marker on --continue — retrying as fresh run (--continue disabled permanently)"];
      fs.writeFileSync(stdioLogPath, logLines.join("\n") + "\n");

      const result = buildEngineFailureContext();

      expect(result).toContain("Error details:");
      expect(result).toContain("No deferred tool marker found");
    });

    it("extracts AWF startup errors from dependency lines and container startup failures", () => {
      const lines = [
        " Container awf-squid  Error",
        "dependency failed to start: container awf-squid is unhealthy",
        "[ERROR] Failed to start containers: Error: Command failed with exit code 1: docker compose up -d --pull never",
        "  stdout: undefined,",
        "  stderr: undefined,",
      ];
      fs.writeFileSync(stdioLogPath, lines.join("\n") + "\n");
      const result = buildEngineFailureContext();
      expect(result).toContain("Engine Failure");
      expect(result).toContain("dependency failed to start: container awf-squid is unhealthy");
      expect(result).toContain("Failed to start containers: Error: Command failed with exit code 1: docker compose up -d --pull never");
      expect(result).not.toContain("Last agent output");
      expect(result).not.toContain("stdout: undefined");
      expect(result).not.toContain("stderr: undefined");
    });

    it("surfaces AWF fatal startup errors instead of a generic transient failure", () => {
      const lines = [
        "[INFO] Auto-detected DNS servers from /run/systemd/resolve/resolv.conf: 10.0.0.2",
        "[INFO] Agent timeout set to 60 minutes",
        '[ERROR] Fatal error: Error: "/run/awf-cloud-hypervisor/trusted-artifacts/run-xfjXPe/cloud-hypervisor --version" exited with code undefined: ',
        "    at Object.runVersion (/usr/local/lib/awf/awf-bundle.js:928:11170)",
        "[INFO] Squid logs available at: /tmp/gh-aw/sandbox/firewall/logs",
        "Process exiting with code: 1",
      ];
      fs.writeFileSync(stdioLogPath, lines.join("\n") + "\n");

      const result = buildEngineFailureContext();

      expect(result).toContain("Engine Failure");
      expect(result).toContain("Error details:");
      expect(result).toContain("cloud-hypervisor --version");
      expect(result).not.toContain("transient infrastructure issue");
    });

    it("surfaces AWF model-routing exit 78 as the failure cause", () => {
      fs.writeFileSync(stdioLogPath, "[ERROR] Fatal error: AWF model routing failed (exit code 78); check router diagnostics for no_route or router errors\n");

      const result = buildEngineFailureContext();

      expect(result).toContain("Engine Failure");
      expect(result).toContain("AWF model routing failed (exit code 78)");
      expect(result).toContain("no_route or router errors");
    });

    it("detects Fatal: prefix pattern", () => {
      fs.writeFileSync(stdioLogPath, "Fatal: out of memory\n");
      const result = buildEngineFailureContext();
      expect(result).toContain("Engine Failure");
      expect(result).toContain("out of memory");
    });

    it("detects FATAL: prefix pattern", () => {
      fs.writeFileSync(stdioLogPath, "FATAL: unexpected shutdown\n");
      const result = buildEngineFailureContext();
      expect(result).toContain("Engine Failure");
      expect(result).toContain("unexpected shutdown");
    });

    it("detects panic: prefix pattern (Go runtime)", () => {
      fs.writeFileSync(stdioLogPath, "panic: runtime error: index out of range\n");
      const result = buildEngineFailureContext();
      expect(result).toContain("Engine Failure");
      expect(result).toContain("runtime error: index out of range");
    });

    it("detects Reconnecting pattern", () => {
      fs.writeFileSync(stdioLogPath, "Reconnecting... 1/3 (connection lost)\n");
      const result = buildEngineFailureContext();
      expect(result).toContain("Engine Failure");
      expect(result).toContain("connection lost");
    });

    it("deduplicates repeated error messages", () => {
      fs.writeFileSync(stdioLogPath, "ERROR: quota exceeded\nERROR: quota exceeded\nERROR: quota exceeded\n");
      const result = buildEngineFailureContext();
      const count = (result.match(/quota exceeded/g) || []).length;
      expect(count).toBe(1);
    });

    it("collects multiple distinct error messages", () => {
      fs.writeFileSync(stdioLogPath, "ERROR: quota exceeded\nERROR: auth failed\n");
      const result = buildEngineFailureContext();
      expect(result).toContain("quota exceeded");
      expect(result).toContain("auth failed");
    });

    it("links to diagnostics rather than copying logs when no known error patterns match", () => {
      const logLines = ["Starting agent...", "Running tool: list_branches", '{"branches": ["main"]}', "Running tool: get_file_contents", "Agent interrupted"];
      fs.writeFileSync(stdioLogPath, logLines.join("\n") + "\n");
      const result = buildEngineFailureContext();
      expect(result).toContain("Engine Failure");
      expect(result).not.toContain("Last agent output");
      for (const line of logLines) expect(result).not.toContain(line);
      expect(result).toContain("Review the workflow run logs");
    });

    it("does not publish any raw log lines, including unregistered secrets", () => {
      const lines = Array.from({ length: 20 }, (_, i) => `line ${i + 1}`);
      fs.writeFileSync(stdioLogPath, lines.join("\n") + "\n");
      const result = buildEngineFailureContext();
      for (const line of lines) expect(result).not.toContain(line);
    });

    it("does not publish short logs separated by empty lines", () => {
      const lines = ["line 1", "", "line 2", "", "line 3", "", "", "line 4"];
      fs.writeFileSync(stdioLogPath, lines.join("\n") + "\n");
      const result = buildEngineFailureContext();
      expect(result).not.toContain("Last agent output");
      expect(result).not.toContain("line 4");
      expect(result).not.toContain("line 1");
    });

    it("shows startup-failure message when log contains only AWF infrastructure lines", () => {
      // This is the exact pattern from the Apr 8 systemic failure incident:
      // containers stop cleanly, engine exits with code 1, no substantive output produced.
      const infraLines = [
        " Container awf-squid  Removing",
        " Container awf-squid  Removed",
        "[SUCCESS] Containers stopped successfully",
        "[INFO] Agent session state preserved at: /tmp/awf-agent-session-state-abc123",
        "[INFO] API proxy logs available at: /tmp/gh-aw/sandbox/firewall/logs/api-proxy-logs",
        "[ERROR] Command completed with exit code: 1",
        "[WARN] Command completed with exit code: 1",
        "Process exiting with code: 1",
      ];
      fs.writeFileSync(stdioLogPath, infraLines.join("\n") + "\n");
      const result = buildEngineFailureContext();
      expect(result).toContain("Engine Failure");
      expect(result).toContain("terminated before producing output");
      expect(result).toContain("transient infrastructure issue");
      // Infrastructure lines should NOT appear as "Last agent output"
      expect(result).not.toContain("Last agent output");
      expect(result).not.toContain("awf-squid");
      expect(result).not.toContain("Command completed with exit code");
      expect(result).not.toContain("[ERROR]");
      expect(result).not.toContain("Process exiting with code");
    });

    it("does not publish mixed infrastructure and agent logs", () => {
      const logLines = [
        "Starting agent...",
        "● list_files",
        "  └ Found 12 files",
        " Container awf-squid  Removing",
        " Container awf-squid  Removed",
        "[SUCCESS] Containers stopped successfully",
        "[WARN] Command completed with exit code: 1",
        "Process exiting with code: 1",
      ];
      fs.writeFileSync(stdioLogPath, logLines.join("\n") + "\n");
      const result = buildEngineFailureContext();
      expect(result).not.toContain("Last agent output");
      expect(result).not.toContain("Starting agent");
      expect(result).not.toContain("Found 12 files");
      // Infrastructure lines must be excluded from the displayed output
      expect(result).not.toContain("awf-squid");
      expect(result).not.toContain("Command completed with exit code");
      expect(result).not.toContain("Process exiting with code");
    });

    it("includes [entrypoint] and [health-check] infra lines in the infra filter", () => {
      // AWF container scripts emit lowercase [entrypoint] and [health-check] prefixes.
      // The INFRA_LINE_RE pattern is intentionally case-sensitive and matches exactly
      // the casing produced by each AWF component (consistent with parse_copilot_log.cjs).
      const lines = ["[entrypoint] Starting firewall...", "[health-check] Proxy ready", "[INFO] API proxy logs available at: /tmp/gh-aw/logs", "Process exiting with code: 1"];
      fs.writeFileSync(stdioLogPath, lines.join("\n") + "\n");
      const result = buildEngineFailureContext();
      expect(result).toContain("Engine Failure");
      expect(result).toContain("terminated before producing output");
      // None of the infra lines should appear
      expect(result).not.toContain("entrypoint");
      expect(result).not.toContain("health-check");
      expect(result).not.toContain("API proxy");
    });

    it("includes engine ID in startup-failure message", () => {
      process.env.GH_AW_ENGINE_ID = "copilot";
      vi.resetModules();
      ({ buildEngineFailureContext } = require("./handle_agent_failure.cjs"));
      const infraLines = ["[WARN] Command completed with exit code: 1", "Process exiting with code: 1"];
      fs.writeFileSync(stdioLogPath, infraLines.join("\n") + "\n");
      const result = buildEngineFailureContext();
      expect(result).toContain("`copilot` engine");
      expect(result).toContain("terminated before producing output");
      // Copilot-specific status page guidance
      expect(result).toContain("GitHub Copilot status page");
    });

    it("shows provider-agnostic status page guidance for non-copilot engines", () => {
      process.env.GH_AW_ENGINE_ID = "claude";
      vi.resetModules();
      ({ buildEngineFailureContext } = require("./handle_agent_failure.cjs"));
      const infraLines = ["[WARN] Command completed with exit code: 1", "Process exiting with code: 1"];
      fs.writeFileSync(stdioLogPath, infraLines.join("\n") + "\n");
      const result = buildEngineFailureContext();
      expect(result).toContain("`claude` engine");
      expect(result).toContain("terminated before producing output");
      // Generic guidance for non-copilot engines
      expect(result).toContain("provider status page");
      expect(result).not.toContain("GitHub Copilot status page");
    });

    it("includes engine ID in failure message when GH_AW_ENGINE_ID is set", () => {
      process.env.GH_AW_ENGINE_ID = "copilot";
      vi.resetModules();
      ({ buildEngineFailureContext } = require("./handle_agent_failure.cjs"));
      fs.writeFileSync(stdioLogPath, "ERROR: quota exceeded\n");
      const result = buildEngineFailureContext();
      expect(result).toContain("`copilot` engine");
    });

    it("includes engine ID in fallback message when GH_AW_ENGINE_ID is set", () => {
      process.env.GH_AW_ENGINE_ID = "claude";
      vi.resetModules();
      ({ buildEngineFailureContext } = require("./handle_agent_failure.cjs"));
      fs.writeFileSync(stdioLogPath, "Agent did something unexpected\n");
      const result = buildEngineFailureContext();
      expect(result).toContain("`claude` engine");
    });

    it("uses generic 'AI engine' label when GH_AW_ENGINE_ID is not set", () => {
      fs.writeFileSync(stdioLogPath, "ERROR: connection reset\n");
      const result = buildEngineFailureContext();
      expect(result).toContain("The AI engine");
    });

    it("returns dedicated cyber_policy_violation message when template exists", () => {
      const templateContent = "**OpenAI Cyber Policy Violation**: The Codex engine was blocked by OpenAI's safety policy.";
      fs.writeFileSync(path.join(promptsDir, "cyber_policy_violation.md"), templateContent);
      fs.writeFileSync(stdioLogPath, "ERROR: cyber_policy_violation\n");
      const result = buildEngineFailureContext();
      expect(result).toContain("Cyber Policy Violation");
      expect(result).not.toContain("Engine Failure");
      expect(result).not.toContain("cyber_policy_violation");
    });

    it("falls back to generic message when cyber_policy_violation template is missing", () => {
      // No template file written — promptsDir exists but template is absent
      fs.writeFileSync(stdioLogPath, "ERROR: cyber_policy_violation\n");
      const result = buildEngineFailureContext();
      expect(result).toContain("Engine Failure");
      expect(result).toContain("cyber_policy_violation");
    });

    it("returns dedicated message when cyber_policy_violation appears among multiple errors", () => {
      const templateContent = "**OpenAI Cyber Policy Violation**: The Codex engine was blocked by OpenAI's safety policy.";
      fs.writeFileSync(path.join(promptsDir, "cyber_policy_violation.md"), templateContent);
      fs.writeFileSync(stdioLogPath, "ERROR: connection reset\nERROR: cyber_policy_violation\n");
      const result = buildEngineFailureContext();
      expect(result).toContain("Cyber Policy Violation");
      expect(result).not.toContain("Engine Failure");
    });

    it("detects AWF firewall startup failure with DNS failure (EAI_AGAIN)", () => {
      // Representative log from run 28172712935: cli-proxy cannot resolve awmg-cli-proxy DNS
      const lines = [
        "[INFO] CLI proxy sidecar enabled - connecting to external DIFC proxy at awmg-cli-proxy:18443",
        " Container awf-cli-proxy  Creating",
        " Container awf-cli-proxy  Error",
        "dependency failed to start: container awf-cli-proxy is unhealthy",
        "[ERROR] awf-cli-proxy container logs (last 50 lines):",
        "[cli-proxy] DIFC proxy probe failed (attempt 1/10, diagnosis=not-yet-ready (ECONNREFUSED)), retrying in 1s...",
        "[cli-proxy] DIFC proxy probe failed (attempt 2/10, diagnosis=unknown), retrying in 2s...",
        "[tcp-tunnel] Upstream error (::1:48576): getaddrinfo EAI_AGAIN awmg-cli-proxy",
        "[ERROR] Fatal error: Error: AWF firewall failed to start: awf-cli-proxy could not connect to the external DIFC proxy",
      ];
      fs.writeFileSync(stdioLogPath, lines.join("\n") + "\n");
      const result = buildEngineFailureContext();
      expect(result).toContain("AWF Firewall Startup Failure");
      expect(result).toContain("EAI_AGAIN");
      expect(result).toContain("awmg-cli-proxy");
      expect(result).toContain("dependency failed to start: container awf-cli-proxy is unhealthy");
      expect(result).toContain("<details>\n<summary>Error details:</summary>\n\n```text\n");
      expect(result).toContain("\n```\n\n</details>");
      expect(result).toContain("https://github.com/github/gh-aw-firewall/blob/main/docs/diagnosing-awf-failures.md");
      expect(result).not.toContain("Last agent output");
      expect(result).not.toContain("Engine Failure");
    });

    it("detects AWF firewall startup failure without DNS failure", () => {
      const lines = [" Container awf-cli-proxy  Error", "dependency failed to start: container awf-cli-proxy is unhealthy", "[ERROR] Fatal error: Error: AWF firewall failed to start: awf-cli-proxy could not connect"];
      fs.writeFileSync(stdioLogPath, lines.join("\n") + "\n");
      const result = buildEngineFailureContext();
      expect(result).toContain("AWF Firewall Startup Failure");
      expect(result).toContain("dependency failed to start: container awf-cli-proxy is unhealthy");
      expect(result).toContain("https://github.com/github/gh-aw-firewall/blob/main/docs/diagnosing-awf-failures.md");
      expect(result).not.toContain("EAI_AGAIN");
      expect(result).not.toContain("Diagnosis:");
    });

    it("detects AWF firewall startup failure with diagnosis=unknown but no EAI_AGAIN", () => {
      // When only diagnosis=unknown triggers the DNS signal (no EAI_AGAIN in log),
      // the diagnosis message should NOT claim EAI_AGAIN as the cause.
      const lines = [
        "[INFO] CLI proxy sidecar enabled - connecting to external DIFC proxy at awmg-cli-proxy:18443",
        " Container awf-cli-proxy  Error",
        "dependency failed to start: container awf-cli-proxy is unhealthy",
        "[cli-proxy] DIFC proxy probe failed (attempt 1/10, diagnosis=unknown), retrying in 1s...",
        "[ERROR] Fatal error: Error: AWF firewall failed to start: awf-cli-proxy could not connect to the external DIFC proxy",
      ];
      fs.writeFileSync(stdioLogPath, lines.join("\n") + "\n");
      const result = buildEngineFailureContext();
      expect(result).toContain("AWF Firewall Startup Failure");
      expect(result).toContain("Diagnosis:");
      expect(result).toContain("diagnosis=unknown");
      expect(result).not.toContain("EAI_AGAIN");
      expect(result).toContain("https://github.com/github/gh-aw-firewall/blob/main/docs/diagnosing-awf-failures.md");
    });

    it("detects AWF firewall startup failure from infra-only log with specific failure signal", () => {
      // When the log contains only infra lines but includes a specific AWF firewall failure signal.
      // Note: container lifecycle lines like " Container awf-cli-proxy  Started" are NOT enough —
      // the detection requires a specific failure pattern ("AWF firewall failed to start" or
      // "dependency failed to start: container awf-cli-proxy").
      const lines = [
        "[INFO] CLI proxy sidecar enabled - connecting to external DIFC proxy at awmg-cli-proxy:18443",
        "[ERROR] Fatal error: Error: AWF firewall failed to start: awf-cli-proxy could not connect",
        "[ERROR] Command completed with exit code: 1",
        "Process exiting with code: 1",
      ];
      fs.writeFileSync(stdioLogPath, lines.join("\n") + "\n");
      const result = buildEngineFailureContext();
      expect(result).toContain("AWF Firewall Startup Failure");
      expect(result).toContain("https://github.com/github/gh-aw-firewall/blob/main/docs/diagnosing-awf-failures.md");
      expect(result).not.toContain("transient infrastructure issue");
      expect(result).not.toContain("Engine Failure");
    });

    it("does not trigger AWF firewall detection for infra-only log with container lifecycle lines only", () => {
      // Container lifecycle lines mentioning awf-cli-proxy appear on successful runs too
      // and must NOT trigger AWF firewall startup failure detection.
      const lines = [
        " Container awf-cli-proxy  Starting",
        " Container awf-cli-proxy  Started",
        "[INFO] CLI proxy sidecar enabled - connecting to external DIFC proxy at awmg-cli-proxy:18443",
        "[ERROR] Command completed with exit code: 1",
        "Process exiting with code: 1",
      ];
      fs.writeFileSync(stdioLogPath, lines.join("\n") + "\n");
      const result = buildEngineFailureContext();
      // Should fall through to the generic "transient infrastructure" message
      expect(result).toContain("Engine Failure");
      expect(result).toContain("transient infrastructure issue");
      expect(result).not.toContain("AWF Firewall Startup Failure");
      expect(result).not.toContain("diagnosing-awf-failures");
    });

    it("does not trigger AWF firewall detection for unrelated awf-squid dependency failures", () => {
      // awf-squid is a different AWF component — should NOT trigger cli-proxy detection
      const lines = [" Container awf-squid  Error", "dependency failed to start: container awf-squid is unhealthy", "[ERROR] Failed to start containers: Error: Command failed with exit code 1: docker compose up -d --pull never"];
      fs.writeFileSync(stdioLogPath, lines.join("\n") + "\n");
      const result = buildEngineFailureContext();
      expect(result).toContain("Engine Failure");
      expect(result).toContain("dependency failed to start: container awf-squid is unhealthy");
      // Should NOT show AWF firewall startup failure message (awf-squid is not awf-cli-proxy)
      expect(result).not.toContain("AWF Firewall Startup Failure");
      expect(result).not.toContain("diagnosing-awf-failures");
    });
  });

  // ──────────────────────────────────────────────────────
  // detectAWFFirewallStartupFailureFromLog
  // ──────────────────────────────────────────────────────

  describe("detectAWFFirewallStartupFailureFromLog", () => {
    let detectAWFFirewallStartupFailureFromLog;
    const fs = require("fs");
    const path = require("path");
    const os = require("os");

    /** @type {string} */
    let tmpDir;
    /** @type {string} */
    let stdioLogPath;

    beforeEach(() => {
      vi.resetModules();
      tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), "aw-test-"));
      stdioLogPath = path.join(tmpDir, "agent-stdio.log");
      process.env.GH_AW_AGENT_OUTPUT = path.join(tmpDir, "agent_output.json");
      process.env.RUNNER_TEMP = tmpDir;
      ({ detectAWFFirewallStartupFailureFromLog } = require("./handle_agent_failure.cjs"));
    });

    afterEach(() => {
      delete process.env.GH_AW_AGENT_OUTPUT;
      delete process.env.RUNNER_TEMP;
      if (fs.existsSync(tmpDir)) {
        fs.rmSync(tmpDir, { recursive: true, force: true });
      }
    });

    it("returns false when log file does not exist", () => {
      expect(detectAWFFirewallStartupFailureFromLog()).toBe(false);
    });

    it("returns false for unrelated agent failures", () => {
      fs.writeFileSync(stdioLogPath, "ERROR: quota exceeded\n");
      expect(detectAWFFirewallStartupFailureFromLog()).toBe(false);
    });

    it("returns true when log contains AWF firewall failed to start message", () => {
      fs.writeFileSync(stdioLogPath, "[ERROR] Fatal error: Error: AWF firewall failed to start: awf-cli-proxy could not connect\n");
      expect(detectAWFFirewallStartupFailureFromLog()).toBe(true);
    });

    it("returns true when log contains awf-cli-proxy reference", () => {
      fs.writeFileSync(stdioLogPath, "dependency failed to start: container awf-cli-proxy is unhealthy\n");
      expect(detectAWFFirewallStartupFailureFromLog()).toBe(true);
    });

    it("returns false for container lifecycle lines mentioning awf-cli-proxy (false-positive guard)", () => {
      // Container lifecycle lines appear on successful runs and must not trigger detection
      const lines = [" Container awf-cli-proxy  Starting", " Container awf-cli-proxy  Started", "[INFO] CLI proxy sidecar enabled - connecting to external DIFC proxy at awmg-cli-proxy:18443"];
      fs.writeFileSync(stdioLogPath, lines.join("\n") + "\n");
      expect(detectAWFFirewallStartupFailureFromLog()).toBe(false);
    });

    it("returns false when log references other awf containers (e.g., awf-squid)", () => {
      fs.writeFileSync(stdioLogPath, "dependency failed to start: container awf-squid is unhealthy\n");
      expect(detectAWFFirewallStartupFailureFromLog()).toBe(false);
    });
  });

  // ──────────────────────────────────────────────────────
  // hasEngineMaxRunsExceededSignal
  // ──────────────────────────────────────────────────────

  describe("hasEngineMaxRunsExceededSignal", () => {
    let hasEngineMaxRunsExceededSignal;

    beforeEach(() => {
      vi.resetModules();
      ({ hasEngineMaxRunsExceededSignal } = require("./handle_agent_failure.cjs"));
    });

    it("returns false for empty-like content", () => {
      expect(hasEngineMaxRunsExceededSignal("")).toBe(false);
      expect(hasEngineMaxRunsExceededSignal(null)).toBe(false);
      expect(hasEngineMaxRunsExceededSignal(undefined)).toBe(false);
    });

    it("returns true when max_runs_exceeded marker is present", () => {
      expect(hasEngineMaxRunsExceededSignal('{"error":{"type":"max_runs_exceeded"}}')).toBe(true);
    });

    it("returns true when Maximum LLM invocations exceeded text is present", () => {
      expect(hasEngineMaxRunsExceededSignal("Maximum LLM invocations exceeded (50 / 50).")).toBe(true);
    });

    it("returns false for unrelated content", () => {
      expect(hasEngineMaxRunsExceededSignal("request failed for unrelated reason")).toBe(false);
    });
  });

  // ──────────────────────────────────────────────────────
  // buildEngineMaxRunsExceededContext
  // ──────────────────────────────────────────────────────

  describe("buildEngineMaxRunsExceededContext", () => {
    let buildEngineMaxRunsExceededContext;
    const fs = require("fs");
    const path = require("path");
    const os = require("os");

    /** @type {string} */
    let tmpDir;

    /** @type {string} */
    let promptsDir;

    beforeEach(() => {
      vi.resetModules();
      tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), "aw-test-engine-max-runs-"));
      promptsDir = path.join(tmpDir, "gh-aw", "prompts");
      fs.mkdirSync(promptsDir, { recursive: true });
      process.env.RUNNER_TEMP = tmpDir;
      ({ buildEngineMaxRunsExceededContext } = require("./handle_agent_failure.cjs"));
      fs.writeFileSync(path.join(promptsDir, "engine_max_runs_exceeded.md"), ENGINE_MAX_RUNS_EXCEEDED_TEMPLATE);
    });

    afterEach(() => {
      delete process.env.RUNNER_TEMP;
      if (fs.existsSync(tmpDir)) {
        fs.rmSync(tmpDir, { recursive: true, force: true });
      }
    });

    it("renders template content for a provided engine label", () => {
      const result = buildEngineMaxRunsExceededContext("Claude");
      expect(result).toContain("Engine Max Runs Exceeded");
      expect(result).toContain("max-runs guardrail");
      expect(result).toContain("Claude");
    });

    it("falls back to AI when engine label is empty or whitespace", () => {
      expect(buildEngineMaxRunsExceededContext("")).toContain("AI");
      expect(buildEngineMaxRunsExceededContext("   ")).toContain("AI");
    });

    it("trims leading/trailing whitespace from engine label", () => {
      const result = buildEngineMaxRunsExceededContext("  copilot  ");
      expect(result).toContain("copilot");
      expect(result).not.toContain("  copilot  ");
    });
  });

  // ──────────────────────────────────────────────────────
  // buildEngineRateLimit429Context
  // ──────────────────────────────────────────────────────

  describe("buildEngineRateLimit429Context", () => {
    let buildEngineRateLimit429Context;
    const fs = require("fs");
    const path = require("path");
    const os = require("os");

    /** @type {string} */
    let tmpDir;

    /** @type {string} */
    let promptsDir;

    beforeEach(() => {
      vi.resetModules();
      tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), "aw-test-engine-rate-limit-"));
      promptsDir = path.join(tmpDir, "gh-aw", "prompts");
      fs.mkdirSync(promptsDir, { recursive: true });
      process.env.RUNNER_TEMP = tmpDir;
      ({ buildEngineRateLimit429Context } = require("./handle_agent_failure.cjs"));
    });

    afterEach(() => {
      delete process.env.RUNNER_TEMP;
      if (fs.existsSync(tmpDir)) {
        fs.rmSync(tmpDir, { recursive: true, force: true });
      }
    });

    it("renders template content when engine rate-limit template exists", () => {
      fs.writeFileSync(path.join(promptsDir, "engine_rate_limit_429.md"), ENGINE_RATE_LIMIT_TEMPLATE);
      const result = buildEngineRateLimit429Context("Copilot");
      expect(result).toContain("Engine Rate Limited (HTTP 429)");
      expect(result).toContain("Copilot");
      expect(result).toContain("OTLP telemetry");
    });

    it("throws when engine rate-limit template is missing", () => {
      expect(() => buildEngineRateLimit429Context("Copilot")).toThrow(/ENOENT|no such file/i);
    });
  });

  // ──────────────────────────────────────────────────────
  // detectEngineRateLimit429Failure
  // ──────────────────────────────────────────────────────

  describe("detectEngineRateLimit429Failure", () => {
    let detectEngineRateLimit429Failure;
    const fs = require("fs");
    const path = require("path");
    const os = require("os");

    /** @type {string} */
    let tmpDir;
    /** @type {string} */
    let stdioLogPath;

    beforeEach(() => {
      vi.resetModules();
      tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), "aw-test-detect-429-"));
      stdioLogPath = path.join(tmpDir, "agent-stdio.log");
      process.env.GH_AW_AGENT_OUTPUT = path.join(tmpDir, "agent_output.json");
      ({ detectEngineRateLimit429Failure } = require("./handle_agent_failure.cjs"));
    });

    afterEach(() => {
      delete process.env.GH_AW_AGENT_OUTPUT;
      delete process.env.GH_AW_OTEL_JSONL_PATH;
      if (fs.existsSync(tmpDir)) {
        fs.rmSync(tmpDir, { recursive: true, force: true });
      }
    });

    it("returns true when stdio log contains a 429 rate-limit signal", () => {
      fs.writeFileSync(stdioLogPath, "Failed to get response from the AI model; retried 5 times. Last error: CAPIError: 429 429 Sorry, you've exceeded your rate limit.\n");
      expect(detectEngineRateLimit429Failure()).toBe(true);
    });

    it("returns false when stdio log contains terminal_reason: completed even with a 429 signal", () => {
      fs.writeFileSync(stdioLogPath, 'Failed to get response; CAPIError: 429 rate limit\n{"type":"result","subtype":"success","terminal_reason":"completed","num_turns":10}\n');
      expect(detectEngineRateLimit429Failure()).toBe(false);
    });

    it("returns false when stdio log contains terminal_reason: completed and no 429 signal", () => {
      fs.writeFileSync(stdioLogPath, '{"type":"result","subtype":"success","terminal_reason":"completed","num_turns":5}\n');
      expect(detectEngineRateLimit429Failure()).toBe(false);
    });

    it("returns false when stdio log has no 429 signal and OTLP mirror is absent", () => {
      fs.writeFileSync(stdioLogPath, "Agent exited normally.\n");
      expect(detectEngineRateLimit429Failure()).toBe(false);
    });

    it("returns false when log file does not exist and OTLP mirror is absent", () => {
      expect(detectEngineRateLimit429Failure()).toBe(false);
    });
  });

  // ──────────────────────────────────────────────────────
  // hasEngineMaxCacheMissesExceededSignal
  // ──────────────────────────────────────────────────────

  describe("hasEngineMaxCacheMissesExceededSignal", () => {
    let hasEngineMaxCacheMissesExceededSignal;

    beforeEach(() => {
      vi.resetModules();
      ({ hasEngineMaxCacheMissesExceededSignal } = require("./handle_agent_failure.cjs"));
    });

    it("returns false for empty-like content", () => {
      expect(hasEngineMaxCacheMissesExceededSignal("")).toBe(false);
      expect(hasEngineMaxCacheMissesExceededSignal(null)).toBe(false);
      expect(hasEngineMaxCacheMissesExceededSignal(undefined)).toBe(false);
    });

    it("returns true when max_cache_misses_exceeded marker is present", () => {
      expect(hasEngineMaxCacheMissesExceededSignal('{"error":{"type":"max_cache_misses_exceeded"}}')).toBe(true);
    });

    it("returns true when Maximum consecutive cache misses exceeded text is present", () => {
      expect(hasEngineMaxCacheMissesExceededSignal("Maximum consecutive cache misses exceeded (6 / 5).")).toBe(true);
    });

    it("returns true for the exact error seen in production logs", () => {
      const logLine =
        '2026-07-30T06:14:50.000Z [ERROR] Error in API request: 403 {"error":{"type":"max_cache_misses_exceeded","message":"Maximum consecutive cache misses exceeded (6 / 5).","consecutive_cache_misses":6,"max_cache_misses":5}}';
      expect(hasEngineMaxCacheMissesExceededSignal(logLine)).toBe(true);
    });

    it("returns false for unrelated content", () => {
      expect(hasEngineMaxCacheMissesExceededSignal("request failed for unrelated reason")).toBe(false);
    });
  });

  // ──────────────────────────────────────────────────────
  // buildEngineMaxCacheMissesExceededContext
  // ──────────────────────────────────────────────────────

  describe("buildEngineMaxCacheMissesExceededContext", () => {
    let buildEngineMaxCacheMissesExceededContext;
    const fs = require("fs");
    const path = require("path");
    const os = require("os");

    /** @type {string} */
    let tmpDir;

    /** @type {string} */
    let promptsDir;

    beforeEach(() => {
      vi.resetModules();
      tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), "aw-test-cache-misses-"));
      promptsDir = path.join(tmpDir, "gh-aw", "prompts");
      fs.mkdirSync(promptsDir, { recursive: true });
      process.env.RUNNER_TEMP = tmpDir;
      ({ buildEngineMaxCacheMissesExceededContext } = require("./handle_agent_failure.cjs"));
      fs.writeFileSync(path.join(promptsDir, "max_cache_misses_exceeded.md"), ENGINE_MAX_CACHE_MISSES_EXCEEDED_TEMPLATE);
    });

    afterEach(() => {
      delete process.env.RUNNER_TEMP;
      if (fs.existsSync(tmpDir)) {
        fs.rmSync(tmpDir, { recursive: true, force: true });
      }
    });

    it("renders template content for a provided engine label", () => {
      const result = buildEngineMaxCacheMissesExceededContext("claude");
      expect(result).toContain("Engine Cache Miss Limit Exceeded");
      expect(result).toContain("cache misses guardrail");
      expect(result).toContain("claude");
    });

    it("falls back to AI when engine label is empty or whitespace", () => {
      expect(buildEngineMaxCacheMissesExceededContext("")).toContain("AI");
      expect(buildEngineMaxCacheMissesExceededContext("   ")).toContain("AI");
    });

    it("trims leading/trailing whitespace from engine label", () => {
      const result = buildEngineMaxCacheMissesExceededContext("  claude  ");
      expect(result).toContain("claude");
      expect(result).not.toContain("  claude  ");
    });
  });

  // ──────────────────────────────────────────────────────
  // buildMCPPolicyErrorContext
  // ──────────────────────────────────────────────────────

  describe("buildMCPPolicyErrorContext", () => {
    let buildMCPPolicyErrorContext;
    const fs = require("fs");
    const path = require("path");
    const os = require("os");

    /** @type {string} */
    let tmpDir;

    /** @type {string} */
    let promptsDir;

    beforeEach(() => {
      vi.resetModules();
      tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), "aw-test-mcp-"));
      promptsDir = path.join(tmpDir, "gh-aw", "prompts");
      fs.mkdirSync(promptsDir, { recursive: true });
      process.env.RUNNER_TEMP = tmpDir;
      ({ buildMCPPolicyErrorContext } = require("./handle_agent_failure.cjs"));
    });

    afterEach(() => {
      delete process.env.RUNNER_TEMP;
      if (fs.existsSync(tmpDir)) {
        fs.rmSync(tmpDir, { recursive: true, force: true });
      }
    });

    it("returns empty string when no MCP policy error", () => {
      expect(buildMCPPolicyErrorContext(false)).toBe("");
    });

    it("returns template content when MCP policy error and template exists", () => {
      const templateContent = "\n**🔒 MCP Servers Blocked by Policy**: Test message.\n";
      fs.writeFileSync(path.join(promptsDir, "mcp_policy_error.md"), templateContent);
      const result = buildMCPPolicyErrorContext(true);
      expect(result).toContain("MCP Servers Blocked by Policy");
    });

    it("includes link to official documentation when template exists", () => {
      const templateContent = "**🔒 MCP Servers Blocked by Policy**: See [docs](https://docs.github.com/en/copilot/how-tos/administer-copilot/manage-mcp-usage/configure-mcp-server-access).\n";
      fs.writeFileSync(path.join(promptsDir, "mcp_policy_error.md"), templateContent);
      const result = buildMCPPolicyErrorContext(true);
      expect(result).toContain("docs.github.com/en/copilot/how-tos/administer-copilot/manage-mcp-usage/configure-mcp-server-access");
    });

    it("throws when template is missing", () => {
      expect(() => buildMCPPolicyErrorContext(true)).toThrow(/ENOENT|no such file/i);
    });
  });

  // buildModelNotSupportedErrorContext
  // ──────────────────────────────────────────────────────

  describe("buildCopilotOrgBillingErrorContext", () => {
    let buildCopilotOrgBillingErrorContext;
    let detectCopilotOrgBillingErrorFromLog;
    const fs = require("fs");
    const path = require("path");
    const os = require("os");
    let tmpDir;

    beforeEach(() => {
      vi.resetModules();
      tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), "aw-test-copilot-org-billing-"));
      const promptsDir = path.join(tmpDir, "gh-aw", "prompts");
      fs.mkdirSync(promptsDir, { recursive: true });
      fs.copyFileSync(path.join(runtimePromptsDir, "copilot_org_billing_error.md"), path.join(promptsDir, "copilot_org_billing_error.md"));
      process.env.RUNNER_TEMP = tmpDir;
      ({ buildCopilotOrgBillingErrorContext, detectCopilotOrgBillingErrorFromLog } = require("./handle_agent_failure.cjs"));
    });

    afterEach(() => {
      delete process.env.RUNNER_TEMP;
      delete process.env.GH_AW_ENGINE_ID;
      fs.rmSync(tmpDir, { recursive: true, force: true });
    });

    it("returns billing and PAT guidance for a detected organization-billed failure", () => {
      const result = buildCopilotOrgBillingErrorContext(true);
      expect(result).toContain("Copilot organization billing is unavailable");
      expect(result).toContain("Allow use of Copilot CLI billed to the organization");
      expect(result).toContain("COPILOT_GITHUB_TOKEN");
      expect(result).toContain("https://github.github.com/gh-aw/reference/billing/");
    });

    it("returns no guidance when the combined error was not detected", () => {
      expect(buildCopilotOrgBillingErrorContext(false)).toBe("");
    });

    it.each([
      "[copilot-harness] awf-reflect: models fetch returned 403 for http://api-proxy:10002/models",
      "Copilot requests authentication failed through the gh-aw API proxy (HTTP 403, model=auto, stage=listing models).",
      "Authentication failed with provider at http://172.30.0.30:10002 (HTTP 403).",
    ])("detects reported organization-billed Copilot error: %s", errorOutput => {
      process.env.GH_AW_ENGINE_ID = "copilot";
      const logPath = path.join(tmpDir, "agent-stdio.log");
      fs.writeFileSync(logPath, `[INFO] API proxy enabled: OpenAI=false, Copilot=true (github-token)\n${errorOutput}`);
      expect(detectCopilotOrgBillingErrorFromLog(logPath)).toBe(true);
    });

    it("does not classify PAT-based Copilot failures as organization billing errors", () => {
      process.env.GH_AW_ENGINE_ID = "copilot";
      const logPath = path.join(tmpDir, "agent-stdio.log");
      fs.writeFileSync(logPath, "[copilot-harness] awf-reflect: models fetch returned 403 for http://api-proxy:10002/models");
      expect(detectCopilotOrgBillingErrorFromLog(logPath)).toBe(false);
    });

    it.each(["host.docker.internal", "localhost", "127.0.0.1", "10.1.2.3", "192.168.1.4"])("detects provider auth failures against host-bridge proxy host %s", proxyHost => {
      process.env.GH_AW_ENGINE_ID = "copilot";
      const logPath = path.join(tmpDir, "agent-stdio.log");
      fs.writeFileSync(logPath, `[INFO] API proxy enabled: OpenAI=false, Copilot=true (github-token)\nAuthentication failed with provider at http://${proxyHost}:10002 (HTTP 403).`);
      expect(detectCopilotOrgBillingErrorFromLog(logPath)).toBe(true);
    });

    it.each(["Access denied by policy settings", "invalid access to inference"])("does not classify generic inference access rejection %s as an organization billing error", errorOutput => {
      process.env.GH_AW_ENGINE_ID = "copilot";
      const logPath = path.join(tmpDir, "agent-stdio.log");
      fs.writeFileSync(logPath, `[INFO] API proxy enabled: OpenAI=false, Copilot=true (github-token)\n${errorOutput}`);
      expect(detectCopilotOrgBillingErrorFromLog(logPath)).toBe(false);
    });
  });

  describe("buildCopilotAgentNotFoundContext", () => {
    let buildCopilotAgentNotFoundContext;
    let detectCopilotAgentNotFoundFromLog;
    const fs = require("fs");
    const path = require("path");
    const os = require("os");
    let tmpDir;

    beforeEach(() => {
      vi.resetModules();
      tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), "aw-test-copilot-agent-not-found-"));
      const promptsDir = path.join(tmpDir, "gh-aw", "prompts");
      fs.mkdirSync(promptsDir, { recursive: true });
      fs.copyFileSync(path.join(runtimePromptsDir, "copilot_agent_not_found.md"), path.join(promptsDir, "copilot_agent_not_found.md"));
      process.env.RUNNER_TEMP = tmpDir;
      ({ buildCopilotAgentNotFoundContext, detectCopilotAgentNotFoundFromLog } = require("./handle_agent_failure.cjs"));
    });

    afterEach(() => {
      delete process.env.RUNNER_TEMP;
      delete process.env.GH_AW_ENGINE_ID;
      delete process.env.GH_AW_PLUGIN_DIAGNOSTICS_FILE;
      delete process.env.GH_AW_AGENT_OUTPUT;
      fs.rmSync(tmpDir, { recursive: true, force: true });
    });

    it("detects a 'No such agent' failure with an available agents list", () => {
      process.env.GH_AW_ENGINE_ID = "copilot";
      const logPath = path.join(tmpDir, "agent-stdio.log");
      fs.writeFileSync(logPath, "No such agent: csharp-dotnet-development:expert-dotnet-software-engineer, available: foo, bar");
      const detection = detectCopilotAgentNotFoundFromLog(logPath);
      expect(detection).toEqual({
        requestedAgent: "csharp-dotnet-development:expert-dotnet-software-engineer",
        availableAgents: ["foo", "bar"],
      });
    });

    it("detects a 'No such agent' failure with an empty available agents list", () => {
      process.env.GH_AW_ENGINE_ID = "copilot";
      const logPath = path.join(tmpDir, "agent-stdio.log");
      fs.writeFileSync(logPath, "No such agent: csharp-dotnet-development:expert-dotnet-software-engineer, available: ");
      const detection = detectCopilotAgentNotFoundFromLog(logPath);
      expect(detection).toEqual({
        requestedAgent: "csharp-dotnet-development:expert-dotnet-software-engineer",
        availableAgents: [],
      });
    });

    it("returns null when the log does not contain the failure", () => {
      process.env.GH_AW_ENGINE_ID = "copilot";
      const logPath = path.join(tmpDir, "agent-stdio.log");
      fs.writeFileSync(logPath, "everything is fine");
      expect(detectCopilotAgentNotFoundFromLog(logPath)).toBeNull();
    });

    it("returns null for non-copilot engines even with a matching log line", () => {
      process.env.GH_AW_ENGINE_ID = "claude";
      const logPath = path.join(tmpDir, "agent-stdio.log");
      fs.writeFileSync(logPath, "No such agent: foo, available: ");
      expect(detectCopilotAgentNotFoundFromLog(logPath)).toBeNull();
    });

    it("returns no guidance when no failure was detected", () => {
      expect(buildCopilotAgentNotFoundContext(null)).toBe("");
    });

    it("renders the requested agent and available agents list", () => {
      const result = buildCopilotAgentNotFoundContext({ requestedAgent: "foo:bar", availableAgents: ["baz"] });
      expect(result).toContain("Configured Copilot agent not found");
      expect(result).toContain("`foo:bar`");
      expect(result).toContain("`baz`");
    });

    it("sanitizes agent identifiers before rendering them", () => {
      const result = buildCopilotAgentNotFoundContext({ requestedAgent: "foo` @octo\npayload", availableAgents: ["baz` @team"] });
      expect(result).toContain("``foo` ``@octo`` payload``");
      expect(result).toContain("``` baz` ``@team`` ```");
      expect(result).not.toContain("` @octo");
      expect(result).not.toContain("` @team");
    });

    it("renders a fallback message when no agents were reported as available", () => {
      const result = buildCopilotAgentNotFoundContext({ requestedAgent: "foo:bar", availableAgents: [] });
      expect(result).toContain("none — Copilot CLI discovered no loadable agents");
    });

    it("includes plugin installation diagnostics when present", () => {
      const diagnosticsPath = path.join(tmpDir, "plugin-diagnostics.log");
      fs.writeFileSync(diagnosticsPath, "=== Agent plugin diagnostics: octo-org/plugin@sha ===\nMarkdown files found: 0");
      process.env.GH_AW_PLUGIN_DIAGNOSTICS_FILE = diagnosticsPath;
      const result = buildCopilotAgentNotFoundContext({ requestedAgent: "foo:bar", availableAgents: [] });
      expect(result).toContain("Plugin installation diagnostics");
      expect(result).toContain("Markdown files found: 0");
    });

    it("reads the declared plugin diagnostics path when agent output is elsewhere", () => {
      const diagnosticsPath = path.join(tmpDir, "sandbox", "agent", "logs", "plugin-diagnostics.log");
      fs.mkdirSync(path.dirname(diagnosticsPath), { recursive: true });
      fs.writeFileSync(diagnosticsPath, "Markdown files found: 0");
      process.env.GH_AW_PLUGIN_DIAGNOSTICS_FILE = diagnosticsPath;
      process.env.GH_AW_AGENT_OUTPUT = path.join(tmpDir, "output", "agent_output.json");
      const result = buildCopilotAgentNotFoundContext({ requestedAgent: "foo:bar", availableAgents: [] });
      expect(result).toContain("Plugin installation diagnostics");
      expect(result).toContain("Markdown files found: 0");
    });

    it("sanitizes and bounds plugin diagnostics with a safe code fence", () => {
      const diagnosticsPath = path.join(tmpDir, "plugin-diagnostics.log");
      fs.writeFileSync(diagnosticsPath, `file-\`\`\`\n@octo\n${"x".repeat(9000)}`);
      process.env.GH_AW_PLUGIN_DIAGNOSTICS_FILE = diagnosticsPath;
      const result = buildCopilotAgentNotFoundContext({ requestedAgent: "foo:bar", availableAgents: [] });
      expect(result).toContain("````\nfile-```");
      expect(result).toContain("`@octo`");
      expect(result).toContain("[Content truncated due to length]");
      expect(result).not.toContain("x".repeat(8500));
    });
  });

  describe("buildModelNotSupportedErrorContext", () => {
    let buildModelNotSupportedErrorContext;
    const fs = require("fs");
    const path = require("path");
    const os = require("os");

    /** @type {string} */
    let tmpDir;

    /** @type {string} */
    let promptsDir;

    beforeEach(() => {
      vi.resetModules();
      tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), "aw-test-model-not-supported-"));
      promptsDir = path.join(tmpDir, "gh-aw", "prompts");
      fs.mkdirSync(promptsDir, { recursive: true });
      process.env.RUNNER_TEMP = tmpDir;
      ({ buildModelNotSupportedErrorContext } = require("./handle_agent_failure.cjs"));
    });

    describe("buildHTTP400ResponseErrorContext", () => {
      let buildHTTP400ResponseErrorContext;
      const fs = require("fs");
      const path = require("path");
      const os = require("os");

      /** @type {string} */
      let tmpDir;

      /** @type {string} */
      let promptsDir;

      beforeEach(() => {
        vi.resetModules();
        tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), "aw-test-http-400-"));
        promptsDir = path.join(tmpDir, "gh-aw", "prompts");
        fs.mkdirSync(promptsDir, { recursive: true });
        process.env.RUNNER_TEMP = tmpDir;
        ({ buildHTTP400ResponseErrorContext } = require("./handle_agent_failure.cjs"));
      });

      afterEach(() => {
        delete process.env.RUNNER_TEMP;
        if (fs.existsSync(tmpDir)) {
          fs.rmSync(tmpDir, { recursive: true, force: true });
        }
      });

      it("returns empty string when no HTTP 400 response error", () => {
        expect(buildHTTP400ResponseErrorContext(false)).toBe("");
      });

      it("returns template content when HTTP 400 response error and template exists", () => {
        const templateContent = "\n**HTTP 400 Bad Request from Copilot**: Test message.\n";
        fs.writeFileSync(path.join(promptsDir, "http_400_response_error.md"), templateContent);
        const result = buildHTTP400ResponseErrorContext(true);
        expect(result).toContain("HTTP 400 Bad Request from Copilot");
      });

      it("throws when template is missing", () => {
        expect(() => buildHTTP400ResponseErrorContext(true)).toThrow(/ENOENT|no such file/i);
      });
    });

    afterEach(() => {
      delete process.env.RUNNER_TEMP;
      if (fs.existsSync(tmpDir)) {
        fs.rmSync(tmpDir, { recursive: true, force: true });
      }
    });

    it("returns empty string when no model-not-supported error", () => {
      expect(buildModelNotSupportedErrorContext(false)).toBe("");
    });

    it("returns template content when model-not-supported error and template exists", () => {
      const templateContent = "\n**🚫 Model Not Supported**: Test message.\n";
      fs.writeFileSync(path.join(promptsDir, "model_not_supported_error.md"), templateContent);
      const result = buildModelNotSupportedErrorContext(true);
      expect(result).toContain("Model Not Supported");
    });

    it("explains a previously available model may require provider investigation", () => {
      const template = fs.readFileSync(new URL("../md/model_not_supported_error.md", import.meta.url), "utf8");
      fs.writeFileSync(path.join(promptsDir, "model_not_supported_error.md"), template);
      const result = buildModelNotSupportedErrorContext(true);
      expect(result).toContain("compare the successful and failing runs' model catalogs");
      expect(result).toContain("Copilot service request IDs");
      expect(result).toContain("Do not share tokens");
      expect(result).not.toContain("This is a **configuration issue**");
    });

    it("throws when template is missing", () => {
      expect(() => buildModelNotSupportedErrorContext(true)).toThrow(/ENOENT|no such file/i);
    });
  });

  // buildUnknownModelAICreditsContext
  // ──────────────────────────────────────────────────────

  describe("buildUnknownModelAICreditsContext", () => {
    let buildUnknownModelAICreditsContext;
    const fs = require("fs");
    const path = require("path");
    const os = require("os");

    /** @type {string} */
    let tmpDir;

    /** @type {string} */
    let promptsDir;

    beforeEach(() => {
      vi.resetModules();
      tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), "aw-test-unknown-model-aic-"));
      promptsDir = path.join(tmpDir, "gh-aw", "prompts");
      fs.mkdirSync(promptsDir, { recursive: true });
      process.env.RUNNER_TEMP = tmpDir;
      ({ buildUnknownModelAICreditsContext } = require("./handle_agent_failure.cjs"));
    });

    afterEach(() => {
      delete process.env.RUNNER_TEMP;
      if (fs.existsSync(tmpDir)) {
        fs.rmSync(tmpDir, { recursive: true, force: true });
      }
    });

    it("returns empty string when no unknown_model_ai_credits error", () => {
      expect(buildUnknownModelAICreditsContext(false)).toBe("");
    });

    it("returns template content when error is true and template exists", () => {
      const templateContent = "\n> [!WARNING]\n> **Unknown Model for AI Credits Pricing**: Test message.\n";
      fs.writeFileSync(path.join(promptsDir, "unknown_model_ai_credits.md"), templateContent);
      const result = buildUnknownModelAICreditsContext(true);
      expect(result).toContain("Unknown Model for AI Credits Pricing");
    });

    it("throws when template is missing", () => {
      expect(() => buildUnknownModelAICreditsContext(true)).toThrow(/ENOENT|no such file/i);
    });
  });
  // ──────────────────────────────────────────────────────

  describe("models.dev pricing helpers", () => {
    it("prefers the inferred provider match before cross-provider fallback", async () => {
      const https = require("https");
      const { EventEmitter } = require("events");
      vi.spyOn(https, "get").mockImplementation((url, callback) => {
        expect(url).toBe("https://models.dev/catalog.json");
        const req = new EventEmitter();
        req.destroy = vi.fn();
        process.nextTick(() => {
          const res = new EventEmitter();
          res.statusCode = 200;
          callback(res);
          res.emit(
            "data",
            Buffer.from(
              JSON.stringify({
                providers: {
                  openai: { models: { "shared-model": { cost: { input: 1, output: 2 } } } },
                  anthropic: { models: { "shared-model": { cost: { input: 3, output: 4 } } } },
                },
              })
            )
          );
          res.emit("end");
          req.emit("close");
        });
        return req;
      });

      await expect(fetchModelPricingFromModelsDev("shared-model", "anthropic")).resolves.toEqual({ input: 3, output: 4 });
    });

    it("quotes model names when building frontmatter pricing snippets", () => {
      const snippet = buildModelPricingFrontmatterSnippet("model: alias", "claude", { input: 15, output: 75 });
      expect(snippet).toContain("anthropic:");
      expect(snippet).toContain("'model: alias':");
    });
  });

  describe("buildMissingModelPricingContext", () => {
    let buildMissingModelPricingContext;
    const fs = require("fs");
    const path = require("path");
    const os = require("os");

    /** @type {string} */
    let tmpDir;

    /** @type {string} */
    let promptsDir;

    beforeEach(() => {
      vi.resetModules();
      tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), "aw-test-missing-pricing-"));
      promptsDir = path.join(tmpDir, "gh-aw", "prompts");
      fs.mkdirSync(promptsDir, { recursive: true });
      process.env.RUNNER_TEMP = tmpDir;
      ({ buildMissingModelPricingContext } = require("./handle_agent_failure.cjs"));
    });

    afterEach(() => {
      delete process.env.RUNNER_TEMP;
      if (fs.existsSync(tmpDir)) {
        fs.rmSync(tmpDir, { recursive: true, force: true });
      }
    });

    it("returns empty string when hasMissingModelPricingError is false", async () => {
      const result = await buildMissingModelPricingContext(false, "claude-opus-5", "claude");
      expect(result).toBe("");
    });

    it("returns template content with model name substituted when template exists", async () => {
      const templateContent = "> [!WARNING]\n> **Missing AI Credits Pricing for model `{model_name}`**: Test message.\n{pricing_snippet}";
      fs.writeFileSync(path.join(promptsDir, "missing_model_pricing.md"), templateContent);
      const result = await buildMissingModelPricingContext(true, "claude-opus-5", "claude");
      expect(result).toContain("claude-opus-5");
    });

    it("renders the manual pricing fallback when no pricing snippet is available", async () => {
      const https = require("https");
      const { EventEmitter } = require("events");
      vi.spyOn(https, "get").mockImplementation((url, callback) => {
        const req = new EventEmitter();
        req.destroy = vi.fn();
        process.nextTick(() => {
          const res = new EventEmitter();
          res.statusCode = 200;
          callback(res);
          res.emit("data", Buffer.from(JSON.stringify({ providers: {} })));
          res.emit("end");
          req.emit("close");
        });
        return req;
      });
      fs.writeFileSync(path.join(promptsDir, "missing_model_pricing.md"), "manual snippet:\n{pricing_snippet}\noption2 key {model_name_yaml_key}");
      const result = await buildMissingModelPricingContext(true, "model: alias", "claude");
      expect(result).toContain("manual snippet:");
      expect(result).toContain("anthropic:");
      expect(result).toContain("'model: alias':");
      expect(result).toContain('input: "0e0"');
      expect(result).toContain('cache_read: "0e0"');
      expect(result).toContain('cache_write: "0e0"');
      expect(result).toContain("Placeholder values");
    });

    it("throws when template is missing and error is true", async () => {
      await expect(buildMissingModelPricingContext(true, "claude-opus-5", "claude")).rejects.toThrow(/ENOENT|no such file/i);
    });
  });
  // ──────────────────────────────────────────────────────

  describe("resolveCacheMemoryRestored", () => {
    let resolveCacheMemoryRestored;

    beforeEach(() => {
      vi.resetModules();
      ({ resolveCacheMemoryRestored } = require("./handle_agent_failure.cjs"));
    });

    afterEach(() => {
      for (const key of Object.keys(process.env)) {
        if (key.startsWith("GH_AW_CACHE_MEMORY_RESTORE_")) {
          delete process.env[key];
        }
      }
    });

    it("returns false when restore signals are absent", () => {
      expect(resolveCacheMemoryRestored()).toBe(false);
    });

    it("returns true when matched key exists", () => {
      process.env.GH_AW_CACHE_MEMORY_RESTORE_0_MATCHED_KEY = "memory-none-default";
      expect(resolveCacheMemoryRestored()).toBe(true);
    });

    it("returns true when cache-hit is true", () => {
      process.env.GH_AW_CACHE_MEMORY_RESTORE_1_CACHE_HIT = "true";
      expect(resolveCacheMemoryRestored()).toBe(true);
    });
  });

  describe("buildMissingDataContext", () => {
    let buildMissingDataContext;
    const fs = require("fs");
    const path = require("path");
    const os = require("os");

    /** @type {string} */
    let tmpDir;

    /** @type {string} */
    let promptsDir;

    beforeEach(() => {
      vi.resetModules();
      tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), "aw-test-missing-data-"));
      promptsDir = path.join(tmpDir, "gh-aw", "prompts");
      fs.mkdirSync(promptsDir, { recursive: true });
      process.env.RUNNER_TEMP = tmpDir;
      process.env.GH_AW_AGENT_OUTPUT = path.join(tmpDir, "agent_output.json");
      ({ buildMissingDataContext } = require("./handle_agent_failure.cjs"));
    });

    afterEach(() => {
      delete process.env.RUNNER_TEMP;
      delete process.env.GH_AW_AGENT_OUTPUT;
      if (fs.existsSync(tmpDir)) {
        fs.rmSync(tmpDir, { recursive: true, force: true });
      }
    });

    it("returns empty string when agent output file does not exist", () => {
      expect(buildMissingDataContext(false, false)).toBe("");
      expect(buildMissingDataContext(true, false)).toBe("");
    });

    it("returns empty string when agent output has no missing_data items", () => {
      fs.writeFileSync(path.join(tmpDir, "agent_output.json"), JSON.stringify({ items: [{ type: "noop", reason: "done" }] }));
      vi.resetModules();
      ({ buildMissingDataContext } = require("./handle_agent_failure.cjs"));
      expect(buildMissingDataContext(false, false)).toBe("");
      expect(buildMissingDataContext(true, false)).toBe("");
    });

    it("returns missing data context without cache warning when cacheMemoryEnabled is false", () => {
      fs.writeFileSync(
        path.join(tmpDir, "agent_output.json"),
        JSON.stringify({
          items: [{ type: "missing_data", data_type: "cache_memory", reason: "cache_memory_miss" }],
        })
      );
      vi.resetModules();
      ({ buildMissingDataContext } = require("./handle_agent_failure.cjs"));
      const result = buildMissingDataContext(false, false);
      expect(result).toContain("Missing Data Reported");
      expect(result).toContain("cache\\_memory"); // data_type after markdown escaping
      expect(result).not.toContain("Cache Configuration Problem");
    });

    it("appends cache configuration warning when cache restore matched and cache_memory_miss item present", () => {
      fs.writeFileSync(
        path.join(tmpDir, "agent_output.json"),
        JSON.stringify({
          items: [{ type: "missing_data", data_type: "cache_memory", reason: "cache_memory_miss" }],
        })
      );
      const templateContent =
        "> [!WARNING]\n" +
        "> <details>\n" +
        "> <summary>Cache Configuration Problem: cache miss detected after cache restore succeeded.</summary>\n>\n" +
        "> Review the [cache-memory configuration](https://github.github.com/gh-aw/reference/cache-memory/) and ensure the agent prompt correctly references files inside the cache directory.\n>\n" +
        "> **File naming convention:** Cache files are stored at `/tmp/gh-aw/cache-memory/`.\n>\n" +
        "> </details>";
      fs.writeFileSync(path.join(promptsDir, "cache_memory_miss.md"), templateContent);
      vi.resetModules();
      ({ buildMissingDataContext } = require("./handle_agent_failure.cjs"));
      const result = buildMissingDataContext(true, true);
      expect(result).not.toContain("Missing Data Reported");
      expect(result).toContain("Cache Configuration Problem");
      expect(result).toContain("> [!WARNING]");
      expect(result).toContain("<summary>");
      expect(result).toContain("<details>");
      expect(result).toContain("/gh-aw/reference/cache-memory/");
      expect(result).toContain("File naming convention");
    });

    it("renders the runtime cache warning without assuming a restore match proves a path defect", () => {
      fs.copyFileSync(new URL("../md/cache_memory_miss.md", import.meta.url), path.join(promptsDir, "cache_memory_miss.md"));
      const result = buildMissingDataContext(true, true, [{ type: "report_missing_data", data_type: "cache_memory", reason: "cache_memory_miss" }]);
      expect(result).toContain("Missing Cache Data");
      expect(result).toContain("A restore match does not guarantee that every required file exists");
      expect(result).toContain("without reporting expected absence as missing data");
      expect(result).toContain("Missing required inputs without a fallback should still be reported");
      expect(result).toContain("/tmp/gh-aw/cache-memory-<id>/");
      expect(result).not.toContain("prompt is misconfigured");
    });

    it("captures reason-only missing_data items (no data_type) and detects cache miss", () => {
      // Agents may emit missing_data with only reason (no data_type) — ensure it is still captured
      fs.writeFileSync(
        path.join(tmpDir, "agent_output.json"),
        JSON.stringify({
          items: [{ type: "missing_data", reason: "cache_memory_miss" }],
        })
      );
      const templateContent = "> [!WARNING]\n" + "> <details>\n" + "> <summary>Cache Configuration Problem: cache miss detected after cache restore succeeded.</summary>\n>\n" + "> Details here.\n>\n" + "> </details>";
      fs.writeFileSync(path.join(promptsDir, "cache_memory_miss.md"), templateContent);
      vi.resetModules();
      ({ buildMissingDataContext } = require("./handle_agent_failure.cjs"));
      const result = buildMissingDataContext(true, true);
      expect(result).not.toContain("Missing Data Reported");
      expect(result).toContain("Cache Configuration Problem");
      expect(result).toContain("> [!WARNING]");
      expect(result).toContain("<summary>");
      expect(result).toContain("<details>");
    });

    it("does not append cache configuration warning when cache restore did not match", () => {
      fs.writeFileSync(
        path.join(tmpDir, "agent_output.json"),
        JSON.stringify({
          items: [{ type: "missing_data", data_type: "cache_memory", reason: "cache_memory_miss" }],
        })
      );
      vi.resetModules();
      ({ buildMissingDataContext } = require("./handle_agent_failure.cjs"));
      const result = buildMissingDataContext(true, false);
      expect(result).toContain("Missing Data Reported");
      expect(result).toContain("cache\\_memory");
      expect(result).not.toContain("Cache Configuration Problem");
    });

    it("shows generic missing-data context for non-cache items while still appending cache warning", () => {
      fs.writeFileSync(
        path.join(tmpDir, "agent_output.json"),
        JSON.stringify({
          items: [
            { type: "missing_data", data_type: "cache_memory", reason: "cache_memory_miss" },
            { type: "missing_data", data_type: "user_data", reason: "not_provided" },
          ],
        })
      );
      const templateContent = "> [!WARNING]\n> <details>\n> <summary>Cache Configuration Problem: cache miss detected after cache restore succeeded.</summary>\n>\n> Details here.\n>\n> </details>";
      fs.writeFileSync(path.join(promptsDir, "cache_memory_miss.md"), templateContent);
      vi.resetModules();
      ({ buildMissingDataContext } = require("./handle_agent_failure.cjs"));
      const result = buildMissingDataContext(true, true);
      expect(result).toContain("Missing Data Reported");
      expect(result).toContain("user\\_data");
      expect(result).toContain("Cache Configuration Problem");
      expect(result).not.toContain("cache\\_memory");
      expect(result).not.toContain("cache\\_memory\\_miss");
    });

    it("keeps cache warning and report_incomplete context without duplicate missing-data section", () => {
      fs.writeFileSync(
        path.join(tmpDir, "agent_output.json"),
        JSON.stringify({
          items: [
            { type: "missing_data", data_type: "cache_memory", reason: "cache_memory_miss" },
            { type: "report_incomplete", reason: "mcp_crash" },
          ],
        })
      );
      const templateContent = "> [!WARNING]\n> <details>\n> <summary>Cache Configuration Problem: cache miss detected after cache restore succeeded.</summary>\n>\n> Details here.\n>\n> </details>";
      fs.writeFileSync(path.join(promptsDir, "cache_memory_miss.md"), templateContent);
      vi.resetModules();
      const { buildMissingDataContext: buildMissingDataContextFn, buildReportIncompleteContext } = require("./handle_agent_failure.cjs");
      const missingDataResult = buildMissingDataContextFn(true, true);
      const reportIncompleteResult = buildReportIncompleteContext();
      expect(missingDataResult).not.toContain("Missing Data Reported");
      expect(missingDataResult).toContain("Cache Configuration Problem");
      expect(reportIncompleteResult).toContain("Task Could Not Be Completed");
      expect(reportIncompleteResult).toContain("mcp_crash");
    });

    it("does not append cache warning for unrelated missing_data reasons when cacheMemoryEnabled is true", () => {
      fs.writeFileSync(
        path.join(tmpDir, "agent_output.json"),
        JSON.stringify({
          items: [{ type: "missing_data", data_type: "user_data", reason: "not_provided" }],
        })
      );
      vi.resetModules();
      ({ buildMissingDataContext } = require("./handle_agent_failure.cjs"));
      const result = buildMissingDataContext(true, true);
      expect(result).toContain("Missing Data Reported");
      expect(result).not.toContain("Cache Configuration Problem");
    });
  });

  // ──────────────────────────────────────────────────────
  // buildMissingToolContext
  // ──────────────────────────────────────────────────────

  describe("buildReportIncompleteContext", () => {
    it.each([
      ["TypeError: private-driver-payload\n", 1, "General failure", false],
      ["TypeError: private-driver-payload\n", 1, "General failure", true],
      ['{"type":"assistant.message","data":{"content":"TypeError: private-driver-payload"}}\n', 1, "General failure", true],
      ["", 127, "Command not found", false],
    ])("does not trust driver stderr summary text in failure reports", async (stderr, exitCode, meaning, merged) => {
      const { runProcess } = require("./process_runner.cjs");
      const { buildEmptyOutputOutcome } = require("./empty_output_outcome.cjs");
      const rootDir = mkdtempSync(join(require("os").tmpdir(), "failure-driver-stderr-"));
      const logs = [];
      try {
        const result = await runProcess({
          command: process.execPath,
          args: ["-e", `process.${merged ? "stdout" : "stderr"}.write(${JSON.stringify(stderr)}); process.exit(${exitCode})`],
          logArgs: ["<test-driver>"],
          attempt: 0,
          log: message => logs.push(`[gemini-harness] ${message}`),
        });
        writeFileSync(join(rootDir, "agent_execution_exit_code.txt"), String(result.exitCode));
        writeFileSync(join(rootDir, "agent-stdio.log"), logs.join("\n"));
        const outcome = buildEmptyOutputOutcome([], rootDir);
        const report = buildReportIncompleteContext([outcome], { collectorEmptyOutputCause: outcome.reason, rootDir });
        expect(report).toContain("Failure classification: driver_crash");
        expect(report).toContain("Last driver stderr summary: not recorded (no classified stderr diagnostic)");
        expect(report).toContain(`Driver exit meaning: ${meaning}`);
        expect(report).not.toContain("private-driver-payload");
      } finally {
        rmSync(rootDir, { recursive: true, force: true });
      }
    });

    it.each([
      [1, [], [], "driver_crash"],
      [137, [], [], "driver_crash"],
      [139, [], [], "driver_crash"],
      [1, ["capi_server_error"], [502], "engine_outage"],
    ])("renders a driver failure classification supported by runtime evidence for exit %s", (exitCode, categories, errorCodes, failureCause) => {
      const { buildEmptyOutputOutcome } = require("./empty_output_outcome.cjs");
      const { tmpdir } = require("os");
      const rootDir = mkdtempSync(join(tmpdir(), "failure-driver-details-"));
      try {
        writeFileSync(join(rootDir, "agent-session.jsonl"), JSON.stringify({ type: "agent.execution", data: { categories, errorCodes, errorTypes: [], exitCode } }));
        const outcome = buildEmptyOutputOutcome([], rootDir);
        const result = buildReportIncompleteContext([outcome], { collectorEmptyOutputCause: outcome.reason, rootDir });
        expect(result).toContain(`Failure classification: ${failureCause}`);
        expect(result).toContain(`Driver exit code: ${exitCode}`);
        if (failureCause === "unknown") expect(result).not.toContain("engine_outage");
      } finally {
        rmSync(rootDir, { recursive: true, force: true });
      }
    });

    it("distinguishes a missing terminal signal from incomplete work", () => {
      const { buildEmptyOutputOutcome } = require("./empty_output_outcome.cjs");
      const { mkdtempSync, rmSync, writeFileSync } = require("fs");
      const { tmpdir } = require("os");
      const rootDir = mkdtempSync(join(tmpdir(), "failure-incomplete-wording-"));
      try {
        writeFileSync(join(rootDir, "agent_execution_exit_code.txt"), "0");
        writeFileSync(join(rootDir, "agent-session.jsonl"), JSON.stringify({ type: "tool.execution_start", data: { toolName: "read", toolCallId: "last", input: { path: "private-path" } } }));
        const outcome = buildEmptyOutputOutcome([], rootDir);
        const result = buildReportIncompleteContext([outcome], { collectorEmptyOutputCause: outcome.reason, rootDir });
        expect(result).toContain("Completion Signal Missing");
        expect(result).toContain("whether the requested work finished is unknown");
        expect(result).not.toContain("Task Could Not Be Completed");
        expect(result).toContain("missing_terminal_safe_output");
        expect(result).toContain("Failure classification: missing_terminal_safe_output");
        expect(result).not.toContain("Reported reason (agent-declared, unverified)");
        expect(result).toContain("Last tool call status: started");
        expect(result).not.toContain("Last tool call: read");
        expect(result).toContain("Driver exit code: 0");
        expect(result).toContain("Safe-output telemetry: not recorded");
        expect(result).not.toContain("Token budget state: unknown");
        expect(result).not.toContain("private-path");
        expect(result).not.toContain("exhausted its prompt");
        expect(result).not.toContain("due to an infrastructure or tool failure");
      } finally {
        rmSync(rootDir, { recursive: true, force: true });
      }
    });

    it("labels declared reasons separately from runtime evidence and omits multiline diagnostics", () => {
      const { buildReportIncompleteContext } = require("./handle_agent_failure.cjs");
      const result = buildReportIncompleteContext([
        { type: "report_incomplete", reason: "engine_driver_failure", details: "Driver exit code: 1\nTool failed" },
        { type: "report_incomplete", reason: "infrastructure_error" },
      ]);
      expect(result).toContain("Task Could Not Be Completed");
      expect(result).toContain("engine_driver_failure");
      expect(result).not.toContain("Driver exit code: 1");
      expect(result).not.toContain("Tool failed");
      expect(result).toContain("infrastructure_error");
      expect(result).not.toContain("**Reasons:**");
      expect(result).toContain("agent diagnostic details are excluded");
    });

    it("redacts and bounds declared reasons while keeping hostile Markdown literal and tainted", () => {
      vi.stubEnv("GH_AW_SECRET_NAMES", "INCOMPLETE_REASON_TEST");
      vi.stubEnv("SECRET_INCOMPLETE_REASON_TEST", "private-reason-secret-value");
      try {
        const { buildReportIncompleteContext } = nodeRequire("./handle_agent_failure.cjs");
        const children = buildReportIncompleteContext([{ type: "report_incomplete", reason: "private-reason-secret-value ```\n# Forged section\n</details>\n" + "x".repeat(2000), details: "private-details" }]);
        const reasons = children.find(node => node.type === "list");
        expect(reasons.items[0][0].children.at(-1)).toMatchObject({ type: "code", agentTainted: true });
        const body = renderReport({ type: "report", title: "Incomplete result", children }).body;
        expect(body).not.toContain("private-reason-secret-value");
        expect(body).not.toContain("private-details");
        expect(body).not.toContain("\n# Forged section");
        expect(body).not.toContain("x".repeat(1001));
        expect(body).toContain("agent-declared, unverified");
      } finally {
        vi.unstubAllEnvs();
      }
    });

    it("ignores invalid and blank declared reasons", () => {
      expect(
        buildReportIncompleteContext([
          { type: "report_incomplete", reason: {} },
          { type: "report_incomplete", reason: " " },
        ])
      ).toBe("");
    });

    it("does not render agent-controlled code fences", () => {
      const { buildReportIncompleteContext } = require("./handle_agent_failure.cjs");
      const result = buildReportIncompleteContext([{ type: "report_incomplete", reason: "tool_failure", details: "Error with ``` and ```` delimiters" }]);
      expect(result).not.toContain("Error with");
      expect(result).not.toContain("````");
      expect(result).toContain("tool_failure");
    });

    it("omits all agent details rather than relying on secret redaction or truncation", () => {
      vi.stubEnv("GH_AW_SECRET_NAMES", "ERROR_RENDERING_TEST");
      vi.stubEnv("SECRET_ERROR_RENDERING_TEST", "private-error-rendering-value");
      try {
        const { buildReportIncompleteContext } = require("./handle_agent_failure.cjs");
        const result = buildReportIncompleteContext([{ type: "report_incomplete", reason: "tool_failure", details: `private-error-rendering-value\n${"x".repeat(9000)}` }]);
        expect(result).not.toContain("private-error-rendering-value");
        expect(result).not.toContain("[Content truncated due to length]");
        expect(result).not.toContain("x".repeat(100));
        expect(result.length).toBeLessThan(9000);
      } finally {
        vi.unstubAllEnvs();
      }
    });

    it("returns no details section when there are no incompletion signals", () => {
      const { buildReportIncompleteContext } = require("./handle_agent_failure.cjs");
      expect(buildReportIncompleteContext([])).toBe("");
    });

    it("includes observed runtime evidence for explicit incompletion alongside an ordinary safe output", () => {
      const { mkdtempSync, mkdirSync, rmSync, writeFileSync } = require("fs");
      const { tmpdir } = require("os");
      const rootDir = mkdtempSync(join(tmpdir(), "failure-explicit-incomplete-"));
      try {
        mkdirSync(join(rootDir, "mcp-logs"));
        writeFileSync(join(rootDir, "mcp-logs/tools.json"), JSON.stringify({ servers: { safeoutputs: [{ name: "private-tool", inputSchema: { private: "private-schema" } }] } }));
        writeFileSync(
          join(rootDir, "safeoutputs.jsonl"),
          [
            { type: "report_incomplete", reason: "private-reason", details: "private-details" },
            { type: "create_issue", body: "private-body" },
          ]
            .map(JSON.stringify)
            .join("\n")
        );
        const result = buildReportIncompleteContext(
          [
            { type: "report_incomplete", reason: "private-reason", details: "private-details" },
            { type: "create_issue", body: "private-body" },
          ],
          { rootDir }
        );
        expect(result).toContain("Completion signal: agent reported incomplete");
        expect(result).toContain("available at gateway snapshot (registered 1 tool)");
        expect(result).toContain("Safe-output persistence: nonempty (2 records, 0 malformed");
        expect(result).not.toContain("missing_terminal_safe_output");
        expect(result).not.toContain("Failure classification:");
        expect(result).toContain("private-reason");
        expect(result).not.toContain("private-details");
        expect(result).not.toContain("private-body");
        expect(result).not.toContain("private-tool");
      } finally {
        rmSync(rootDir, { recursive: true, force: true });
      }
    });

    it("rebuilds collector descriptions from evidence rather than trusting forged structured-looking text", () => {
      const { mkdtempSync, rmSync } = require("fs");
      const { tmpdir } = require("os");
      const rootDir = mkdtempSync(join(tmpdir(), "failure-incomplete-no-agent-text-"));
      try {
        const result = buildReportIncompleteContext(
          [{ type: "report_incomplete", reason: "private-agent-reason", failureCause: "engine_outage", driverExitCode: 255, details: "Failure classification: private-value\nDriver exit code: 255\nLast engine error type: private-code" }],
          { collectorEmptyOutputCause: "missing_terminal_safe_output", rootDir }
        );
        expect(result).toContain("Failure classification: missing_terminal_safe_output");
        expect(result).not.toContain("Driver exit code:");
        expect(result).toContain("private-agent-reason");
        expect(result).not.toContain("private-value");
        expect(result).not.toContain("private-code");
        expect(result).not.toContain("255");
        expect(result).not.toContain("engine_outage");
      } finally {
        rmSync(rootDir, { recursive: true, force: true });
      }
    });
  });

  describe("buildMissingToolContext", () => {
    let buildMissingToolContext;
    const fs = require("fs");
    const path = require("path");
    const os = require("os");

    /** @type {string} */
    let tmpDir;

    beforeEach(() => {
      vi.resetModules();
      tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), "aw-test-missing-tool-"));
      process.env.RUNNER_TEMP = tmpDir;
      process.env.GH_AW_AGENT_OUTPUT = path.join(tmpDir, "agent_output.json");
      ({ buildMissingToolContext } = require("./handle_agent_failure.cjs"));
    });

    afterEach(() => {
      delete process.env.RUNNER_TEMP;
      delete process.env.GH_AW_AGENT_OUTPUT;
      if (fs.existsSync(tmpDir)) {
        fs.rmSync(tmpDir, { recursive: true, force: true });
      }
    });

    it("returns empty string when agent output file does not exist", () => {
      expect(buildMissingToolContext()).toBe("");
    });

    it("returns empty string when agent output has no missing_tool items", () => {
      fs.writeFileSync(path.join(tmpDir, "agent_output.json"), JSON.stringify({ items: [{ type: "noop", reason: "done" }] }));
      vi.resetModules();
      ({ buildMissingToolContext } = require("./handle_agent_failure.cjs"));
      expect(buildMissingToolContext()).toBe("");
    });

    it("returns missing tool context with tool name and reason", () => {
      fs.writeFileSync(
        path.join(tmpDir, "agent_output.json"),
        JSON.stringify({
          items: [{ type: "missing_tool", tool: "bash", reason: "bash is not available" }],
        })
      );
      vi.resetModules();
      ({ buildMissingToolContext } = require("./handle_agent_failure.cjs"));
      const result = buildMissingToolContext();
      expect(result).toContain("Missing Tools Reported");
      expect(result).toContain("bash");
      expect(result).toContain("bash is not available");
      expect(result).toContain("> [!WARNING]");
      expect(result).not.toContain("**⚠️ Missing Tools Reported**");
    });

    it("returns missing tool context for tool with alternatives", () => {
      fs.writeFileSync(
        path.join(tmpDir, "agent_output.json"),
        JSON.stringify({
          items: [{ type: "missing_tool", tool: "docker", reason: "docker is not installed", alternatives: "podman" }],
        })
      );
      vi.resetModules();
      ({ buildMissingToolContext } = require("./handle_agent_failure.cjs"));
      const result = buildMissingToolContext();
      expect(result).toContain("Missing Tools Reported");
      expect(result).toContain("docker");
      expect(result).toContain("podman");
    });

    it("skips missing_tool items without a reason field", () => {
      fs.writeFileSync(
        path.join(tmpDir, "agent_output.json"),
        JSON.stringify({
          items: [{ type: "missing_tool", tool: "bash" }],
        })
      );
      vi.resetModules();
      ({ buildMissingToolContext } = require("./handle_agent_failure.cjs"));
      expect(buildMissingToolContext()).toBe("");
    });

    it("handles multiple missing_tool items", () => {
      fs.writeFileSync(
        path.join(tmpDir, "agent_output.json"),
        JSON.stringify({
          items: [
            { type: "missing_tool", tool: "tool1", reason: "not available" },
            { type: "missing_tool", tool: "tool2", reason: "not installed" },
          ],
        })
      );
      vi.resetModules();
      ({ buildMissingToolContext } = require("./handle_agent_failure.cjs"));
      const result = buildMissingToolContext();
      expect(result).toContain("Missing Tools Reported");
      expect(result).toContain("tool1");
      expect(result).toContain("tool2");
    });

    it("suppresses generic context for repeated permission denied missing_tool entries", () => {
      fs.writeFileSync(
        path.join(tmpDir, "agent_output.json"),
        JSON.stringify({
          items: [{ type: "missing_tool", tool: "tool/permission", reason: "permission denied", denied_commands: ["go version 2>&1"] }],
        })
      );
      vi.resetModules();
      ({ buildMissingToolContext } = require("./handle_agent_failure.cjs"));
      expect(buildMissingToolContext()).toBe("");
    });

    it("does not suppress tool/permission entry when denied_commands is empty", () => {
      fs.writeFileSync(
        path.join(tmpDir, "agent_output.json"),
        JSON.stringify({
          items: [{ type: "missing_tool", tool: "tool/permission", reason: "permission queried", denied_commands: [] }],
        })
      );
      vi.resetModules();
      ({ buildMissingToolContext } = require("./handle_agent_failure.cjs"));
      const result = buildMissingToolContext();
      expect(result).toContain("Missing Tools Reported");
      expect(result).toContain("tool/permission");
    });

    it("keeps non-permission missing tools when permission-denied entries are present", () => {
      fs.writeFileSync(
        path.join(tmpDir, "agent_output.json"),
        JSON.stringify({
          items: [
            { type: "missing_tool", tool: "tool/permission", reason: "permission denied", denied_commands: ["go version 2>&1"] },
            { type: "missing_tool", tool: "bash", reason: "bash is not available" },
          ],
        })
      );
      vi.resetModules();
      ({ buildMissingToolContext } = require("./handle_agent_failure.cjs"));
      const result = buildMissingToolContext();
      expect(result).toContain("Missing Tools Reported");
      expect(result).toContain("bash");
      expect(result).not.toContain("tool/permission");
    });
  });

  // ──────────────────────────────────────────────────────
  // buildPermissionDeniedContext
  // ──────────────────────────────────────────────────────

  describe("buildPermissionDeniedContext", () => {
    let buildPermissionDeniedContext;
    const fs = require("fs");
    const path = require("path");
    const os = require("os");

    /** @type {string} */
    let tmpDir;
    /** @type {string} */
    let promptsDir;

    function writePermissionDeniedTemplate() {
      fs.writeFileSync(path.join(promptsDir, "permission_denied_context.md"), "> [!WARNING]\n> **Repeated Permission Denied**\n\n**Denied Commands:**\n{denied_commands_list}\n\nworkflow: {workflow_id}\n");
    }

    beforeEach(() => {
      vi.resetModules();
      tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), "aw-test-permission-denied-"));
      process.env.RUNNER_TEMP = tmpDir;
      process.env.GH_AW_AGENT_OUTPUT = path.join(tmpDir, "agent_output.json");
      promptsDir = path.join(tmpDir, "gh-aw", "prompts");
      fs.mkdirSync(promptsDir, { recursive: true });
      ({ buildPermissionDeniedContext } = require("./handle_agent_failure.cjs"));
    });

    afterEach(() => {
      delete process.env.RUNNER_TEMP;
      delete process.env.GH_AW_AGENT_OUTPUT;
      if (fs.existsSync(tmpDir)) {
        fs.rmSync(tmpDir, { recursive: true, force: true });
      }
    });

    it("returns empty string when agent output file does not exist", () => {
      expect(buildPermissionDeniedContext()).toBe("");
    });

    it("returns empty string when there are no tool/permission items", () => {
      fs.writeFileSync(path.join(tmpDir, "agent_output.json"), JSON.stringify({ items: [{ type: "noop", reason: "done" }] }));
      expect(buildPermissionDeniedContext()).toBe("");
    });

    it("returns empty string when tool/permission item has no denied_commands", () => {
      fs.writeFileSync(
        path.join(tmpDir, "agent_output.json"),
        JSON.stringify({
          items: [{ type: "missing_tool", tool: "tool/permission", reason: "permission denied", denied_commands: [] }],
        })
      );
      expect(buildPermissionDeniedContext()).toBe("");
    });

    it("renders template with denied command", () => {
      writePermissionDeniedTemplate();
      const items = [{ type: "missing_tool", tool: "tool/permission", reason: "permission denied", denied_commands: ["go version 2>&1"] }];
      const result = buildPermissionDeniedContext(items);
      expect(result).toContain("go version 2>&1");
      expect(result).toContain("Repeated Permission Denied");
    });

    it("renders template with denied commands listed", () => {
      writePermissionDeniedTemplate();
      const items = [{ type: "missing_tool", tool: "tool/permission", reason: "permission denied", denied_commands: ["go version 2>&1", "ls /usr/local/go/bin/go"] }];
      const result = buildPermissionDeniedContext(items);
      expect(result).toContain("`go version 2>&1`");
      expect(result).toContain("`ls /usr/local/go/bin/go`");
    });

    it("parses denied commands from alternatives when denied_commands is omitted", () => {
      writePermissionDeniedTemplate();
      const items = [
        {
          type: "missing_tool",
          tool: "tool/permission",
          reason: "permission denied",
          alternatives: "Verify token scopes, repository permissions, and MCP/tool access configuration. Denied commands: shell(find specs -type f -name '*.md' | sort) | read(/home/runner/work/gh-aw/gh-aw/specs)",
        },
      ];
      const result = buildPermissionDeniedContext(items);
      expect(result).toContain("`shell(find specs -type f -name '*.md' | sort)`");
      expect(result).toContain("`read(...)`");
    });

    it("parses denied commands from Daily SPDD Spec Planner alternatives", () => {
      writePermissionDeniedTemplate();
      const items = [
        {
          type: "missing_tool",
          tool: "tool/permission",
          reason: "numerous permission denied errors detected",
          alternatives:
            'Verify token scopes, repository permissions, and MCP/tool access configuration. Denied commands: shell(mkdir -p /tmp/gh-aw/cache-memory/spdd-daily/ && touch /tmp/gh-aw/cache-memory/spdd-daily/.preflight && echo "preflight_ok") | read(/home/runner/work/gh-aw/gh-aw) | read(/tmp/gh-aw/cache-memory/spdd-daily/rotation.json)',
        },
      ];
      const result = buildPermissionDeniedContext(items);
      expect(result).toContain('`shell(mkdir -p /tmp/gh-aw/cache-memory/spdd-daily/ && touch /tmp/gh-aw/cache-memory/spdd-daily/.preflight && echo "preflight_ok")`');
      expect(result).toContain("`read(...)`");
      expect(result).not.toContain("`read(/home/runner/work/gh-aw/gh-aw)`");
      expect(result).not.toContain("`read(/tmp/gh-aw/cache-memory/spdd-daily/rotation.json)`");
    });

    it("deduplicates denied commands across multiple tool/permission items", () => {
      writePermissionDeniedTemplate();
      const items = [
        { type: "missing_tool", tool: "tool/permission", reason: "permission denied", denied_commands: ["go version 2>&1", "ls /usr/local/go/bin/go"] },
        { type: "missing_tool", tool: "tool/permission", reason: "permission denied", denied_commands: ["go version 2>&1", "which go"] },
      ];
      const result = buildPermissionDeniedContext(items);
      const deniedCommandsSection = (result.match(/\*\*Denied Commands:\*\*\n([\s\S]*?)\n\n/) || [])[1] || "";
      // "go version 2>&1" should appear exactly once (deduplicated) in the denied commands list section
      const listOccurrences = (deniedCommandsSection.match(/`go version 2>&1`/g) || []).length;
      expect(listOccurrences).toBe(1);
      expect(result).toContain("`ls /usr/local/go/bin/go`");
      expect(result).toContain("`which go`");
    });

    it("collapses read(path) denials to a single read(...) entry", () => {
      writePermissionDeniedTemplate();
      const items = [
        {
          type: "missing_tool",
          tool: "tool/permission",
          reason: "permission denied",
          denied_commands: ["read(/home/runner/work/gh-aw/gh-aw)", "read(/tmp/gh-aw/cache-memory/spdd-daily/rotation.json)"],
        },
      ];
      const result = buildPermissionDeniedContext(items);
      const readOccurrences = (result.match(/`read\(\.\.\.\)`/g) || []).length;
      expect(readOccurrences).toBe(1);
      expect(result).not.toContain("`read(/home/runner/work/gh-aw/gh-aw)`");
      expect(result).not.toContain("`read(/tmp/gh-aw/cache-memory/spdd-daily/rotation.json)`");
    });

    it("throws when permission_denied_context template is missing", () => {
      const items = [{ type: "missing_tool", tool: "tool/permission", reason: "permission denied", denied_commands: ["go version 2>&1"] }];
      expect(() => buildPermissionDeniedContext(items)).toThrow(/ENOENT|no such file/i);
    });

    it("renders template when permission_denied_context.md is available", () => {
      writePermissionDeniedTemplate();
      const items = [{ type: "missing_tool", tool: "tool/permission", reason: "permission denied", denied_commands: ["go version 2>&1"] }];
      const result = buildPermissionDeniedContext(items, "my-workflow");
      expect(result).toContain("go version 2>&1");
      expect(result).toContain("my-workflow");
      expect(result).toContain("Repeated Permission Denied");
    });
  });

  describe("array command previews", () => {
    it("preserves literal whitespace, empty arguments, quotes, and shell syntax", () => {
      const { extractShellCommandPreview } = require("./handle_agent_failure.cjs");
      const args = ["build", "a  b", "", "it's", "`id`", "$(id)"];
      const expected = "build 'a  b' '' 'it'\\''s' '`id`' '$(id)'";
      expect(extractShellCommandPreview({ args })).toBe(expected);
      expect(extractShellCommandPreview({ input: { args } })).toBe(expected);
    });

    it("retains legacy string normalization and command priority", () => {
      const { extractShellCommandPreview } = require("./handle_agent_failure.cjs");
      expect(extractShellCommandPreview({ args: "  echo  `id`\n ok " })).toBe("echo 'id' ok");
      expect(extractShellCommandPreview({ command: "  echo  `id`\n ok ", args: ["build", "a  b"] })).toBe("echo 'id' ok");
    });

    it("retains the preview length cap and rejects malformed arrays", () => {
      const { extractShellCommandPreview } = require("./handle_agent_failure.cjs");
      expect(extractShellCommandPreview({ args: ["x".repeat(150)] })).toBe(`${"x".repeat(117)}...`);
      expect(extractShellCommandPreview({ args: ["build", 42] })).toBe("");
    });
  });

  describe("tool_denials_exceeded context", () => {
    const fs = require("fs");
    const path = require("path");
    const os = require("os");
    let loadToolDenialsExceededEvents;
    let buildToolDenialsExceededContext;
    /** @type {string} */
    let tmpDir;
    /** @type {string} */
    let sessionStateDir;

    beforeEach(() => {
      vi.resetModules();
      tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), "aw-test-tool-denials-exceeded-"));
      sessionStateDir = path.join(tmpDir, "copilot-session-state");
      process.env.RUNNER_TEMP = tmpDir;
      ({ loadToolDenialsExceededEvents, buildToolDenialsExceededContext } = require("./handle_agent_failure.cjs"));
    });

    afterEach(() => {
      delete process.env.RUNNER_TEMP;
      if (fs.existsSync(tmpDir)) {
        fs.rmSync(tmpDir, { recursive: true, force: true });
      }
    });

    it("uses longer Markdown delimiters rather than changing literal backticks", () => {
      const promptsDir = path.join(tmpDir, "gh-aw", "prompts");
      fs.mkdirSync(promptsDir, { recursive: true });
      fs.copyFileSync(path.join(__dirname, "../md/tool_denials_exceeded_context.md"), path.join(promptsDir, "tool_denials_exceeded_context.md"));
      const { extractShellCommandPreview } = require("./handle_agent_failure.cjs");
      const command = extractShellCommandPreview({ args: ["build", "a  b", "`id`", "``literal``"] });
      const result = buildToolDenialsExceededContext([{ denialCount: 5, threshold: 5, reason: "denied", recentToolCalls: [`go(${command})`, "bash(git status)"] }]);
      expect(result).toContain("go(build 'a  b' '`id`' '``literal``')");
      expect(result).toContain("- ```text");
      expect(result).toContain("- `bash(git status)`");
    });

    it("loads guard.tool_denials_exceeded events from copilot session events.jsonl", () => {
      const sessionDir = path.join(sessionStateDir, "session-1");
      fs.mkdirSync(sessionDir, { recursive: true });
      fs.writeFileSync(
        path.join(sessionDir, "events.jsonl"),
        [
          JSON.stringify({ type: "tool.execution_start", timestamp: "2026-06-06T00:00:00Z", data: { toolName: "read", mcpServerName: "mcp__safeoutputs" } }),
          JSON.stringify({ type: "assistant.message", timestamp: "2026-06-06T00:00:00Z", data: { content: "" } }),
          JSON.stringify({
            type: "guard.tool_denials_exceeded",
            timestamp: "2026-06-06T00:00:01Z",
            data: { denialCount: 5, threshold: 5, reason: "permission denied: read" },
          }),
        ].join("\n") + "\n"
      );

      const events = loadToolDenialsExceededEvents(sessionStateDir);
      expect(events).toEqual([{ denialCount: 5, threshold: 5, reason: "permission denied: read", recentToolCalls: ["mcp__safeoutputs.read"], timestamp: "2026-06-06T00:00:01Z" }]);
    });

    it("uses the shared session directory even when TMPDIR differs", () => {
      const { TMP_GH_AW_PATH } = require("./constants.cjs");
      const sharedDir = path.join(TMP_GH_AW_PATH, "sandbox", "agent", "logs", "copilot-session-state");
      const originalTmpDir = process.env.TMPDIR;
      process.env.TMPDIR = tmpDir;
      const exists = vi.spyOn(fs, "existsSync").mockReturnValue(true);
      const readdir = vi.spyOn(fs, "readdirSync").mockReturnValue([{ name: "session-1", isDirectory: () => true }]);
      const read = vi.spyOn(fs, "readFileSync").mockReturnValue(JSON.stringify({ type: "guard.tool_denials_exceeded", data: { denialCount: 5, threshold: 5 } }));
      try {
        expect(loadToolDenialsExceededEvents()).toHaveLength(1);
        expect(readdir).toHaveBeenCalledWith(sharedDir, { withFileTypes: true });
        expect(read).toHaveBeenCalledWith(path.join(sharedDir, "session-1", "events.jsonl"), "utf8");
      } finally {
        exists.mockRestore();
        readdir.mockRestore();
        read.mockRestore();
        if (originalTmpDir === undefined) delete process.env.TMPDIR;
        else process.env.TMPDIR = originalTmpDir;
      }
    });

    it("renders dedicated context for tool denial threshold events", () => {
      const promptsDir = path.join(tmpDir, "gh-aw", "prompts");
      fs.mkdirSync(promptsDir, { recursive: true });
      fs.copyFileSync(path.join(__dirname, "../md/tool_denials_exceeded_context.md"), path.join(promptsDir, "tool_denials_exceeded_context.md"));

      const result = buildToolDenialsExceededContext([{ denialCount: 5, threshold: 5, reason: "permission denied: read", recentToolCalls: ["read(...)", "bash(git status)"] }], "daily-spdd-spec-planner");
      expect(result).toContain("Excessive Tool Denials");
      expect(result).toContain("5/5");
      expect(result).toContain("guard.tool_denials_exceeded");
      expect(result).toContain("daily-spdd-spec-planner");
      expect(result).toContain("> [!WARNING]");
      expect(result).toContain("<details>");
      expect(result).toContain("<summary><b>Last denied request</b></summary>");
      expect(result).toContain("<summary><b>Last 5 tool calls</b></summary>");
      expect(result).toContain("```text");
      expect(result).toContain("\nread\n");
      expect(result).toContain("- `read(...)`");
      expect(result).toContain("- `bash(git status)`");
    });

    it("normalizes Python 3 heredoc reason to a single-line summary", () => {
      const promptsDir = path.join(tmpDir, "gh-aw", "prompts");
      fs.mkdirSync(promptsDir, { recursive: true });
      fs.copyFileSync(path.join(__dirname, "../md/tool_denials_exceeded_context.md"), path.join(promptsDir, "tool_denials_exceeded_context.md"));

      const python3Reason = 'permission denied: shell(python3 << \'EOF\'\nimport re\n\nfiles = [("foo.go", "/path/foo.go")]\nfor f, p in files:\n    print(f)\nEOF)';
      const result = buildToolDenialsExceededContext([{ denialCount: 5, threshold: 5, reason: python3Reason }], "daily-compiler-quality");
      expect(result).toContain("shell(python3 ...)");
      expect(result).not.toContain("`shell(python3 ...)`");
      // The full multi-line program body should not appear in the output
      expect(result).not.toContain("import re");
      expect(result).not.toContain("for f, p in files");
    });

    it("captures only the last 5 tool calls before guard event", () => {
      const sessionDir = path.join(sessionStateDir, "session-1");
      fs.mkdirSync(sessionDir, { recursive: true });
      fs.writeFileSync(
        path.join(sessionDir, "events.jsonl"),
        [
          JSON.stringify({ type: "tool.execution_start", timestamp: "2026-06-06T00:00:00Z", data: { toolName: "list" } }),
          JSON.stringify({ type: "tool.execution_start", timestamp: "2026-06-06T00:00:01Z", data: { toolName: "read" } }),
          JSON.stringify({ type: "tool.execution_start", timestamp: "2026-06-06T00:00:02Z", data: { toolName: "edit" } }),
          JSON.stringify({ type: "tool.execution_start", timestamp: "2026-06-06T00:00:03Z", data: { toolName: "bash" } }),
          JSON.stringify({ type: "tool.execution_start", timestamp: "2026-06-06T00:00:04Z", data: { toolName: "grep" } }),
          JSON.stringify({ type: "tool.execution_start", timestamp: "2026-06-06T00:00:05Z", data: { toolName: "glob" } }),
          JSON.stringify({ type: "tool.execution_start", timestamp: "2026-06-06T00:00:06Z", data: { toolName: "write" } }),
          JSON.stringify({
            type: "guard.tool_denials_exceeded",
            timestamp: "2026-06-06T00:00:07Z",
            data: { denialCount: 5, threshold: 5, reason: "permission denied: read" },
          }),
        ].join("\n") + "\n"
      );

      const events = loadToolDenialsExceededEvents(sessionStateDir);
      expect(events).toEqual([
        {
          denialCount: 5,
          threshold: 5,
          reason: "permission denied: read",
          recentToolCalls: ["edit", "bash", "grep", "glob", "write"],
          timestamp: "2026-06-06T00:00:07Z",
        },
      ]);
    });

    it("captures shell command details for recent bash tool calls", () => {
      const sessionDir = path.join(sessionStateDir, "session-1");
      fs.mkdirSync(sessionDir, { recursive: true });
      fs.writeFileSync(
        path.join(sessionDir, "events.jsonl"),
        [
          JSON.stringify({
            type: "tool.execution_start",
            timestamp: "2026-06-06T00:00:00Z",
            data: { toolName: "bash", mcpServerName: "terminal", command: "cd /home/runner/work/gh-aw/gh-aw && git diff --name-only" },
          }),
          JSON.stringify({
            type: "guard.tool_denials_exceeded",
            timestamp: "2026-06-06T00:00:01Z",
            data: { denialCount: 5, threshold: 5, reason: "permission denied: bash" },
          }),
        ].join("\n") + "\n"
      );

      const events = loadToolDenialsExceededEvents(sessionStateDir);
      expect(events).toEqual([
        {
          denialCount: 5,
          threshold: 5,
          reason: "permission denied: bash",
          recentToolCalls: ["terminal.bash(cd /home/runner/work/gh-aw/gh-aw && git diff --name-only)"],
          timestamp: "2026-06-06T00:00:01Z",
        },
      ]);
    });

    it("redacts inputs for recent Go, Make and shell MCP script calls", () => {
      const sessionDir = path.join(sessionStateDir, "session-1");
      fs.mkdirSync(sessionDir, { recursive: true });
      fs.writeFileSync(
        path.join(sessionDir, "events.jsonl"),
        [
          JSON.stringify({ type: "tool.execution_start", data: { toolName: "go", mcpServerName: "mcpscripts", input: { args: ["test", "./...", "-run", "a  b"] } } }),
          JSON.stringify({ type: "tool.execution_start", data: { toolName: "make", mcpServerName: "mcpscripts", arguments: { args: ["build", "it's", "`literal`", ""] } } }),
          JSON.stringify({ type: "tool.execution_start", data: { toolName: "shell", mcpServerName: "mcp-scripts", command: "secret-shell-input" } }),
          JSON.stringify({ type: "tool.execution_start", data: { toolName: "mcp__mcpscripts__bash", arguments: { args: ["secret-prefixed-input"] } } }),
          JSON.stringify({ type: "tool.execution_start", data: { toolName: "read", mcpServerName: "other", args: ["unrelated"] } }),
          JSON.stringify({ type: "guard.tool_denials_exceeded", data: { denialCount: 5, threshold: 5, reason: "permission denied: make" } }),
        ].join("\n") + "\n"
      );
      const events = loadToolDenialsExceededEvents(sessionStateDir);
      expect(events).toHaveLength(1);
      expect(events[0].recentToolCalls).toEqual(["mcpscripts.go([REDACTED])", "mcpscripts.make([REDACTED])", "mcp-scripts.shell([REDACTED])", "mcp__mcpscripts__bash([REDACTED])", "other.read"]);
    });

    it("sanitizes backticks in shell command previews", () => {
      const sessionDir = path.join(sessionStateDir, "session-1");
      fs.mkdirSync(sessionDir, { recursive: true });
      fs.writeFileSync(
        path.join(sessionDir, "events.jsonl"),
        [
          JSON.stringify({
            type: "tool.execution_start",
            timestamp: "2026-06-06T00:00:00Z",
            data: { toolName: "bash", mcpServerName: "terminal", command: "echo `hostname` && echo ok" },
          }),
          JSON.stringify({
            type: "guard.tool_denials_exceeded",
            timestamp: "2026-06-06T00:00:01Z",
            data: { denialCount: 5, threshold: 5, reason: "permission denied: bash" },
          }),
        ].join("\n") + "\n"
      );

      const events = loadToolDenialsExceededEvents(sessionStateDir);
      expect(events).toEqual([
        {
          denialCount: 5,
          threshold: 5,
          reason: "permission denied: bash",
          recentToolCalls: ["terminal.bash(echo 'hostname' && echo ok)"],
          timestamp: "2026-06-06T00:00:01Z",
        },
      ]);
    });
  });

  // ──────────────────────────────────────────────────────
  // normalizeDeniedPermissionCommand
  // ──────────────────────────────────────────────────────

  describe("normalizeDeniedPermissionCommand", () => {
    let normalizeDeniedPermissionCommand;

    beforeEach(() => {
      vi.resetModules();
      ({ normalizeDeniedPermissionCommand } = require("./handle_agent_failure.cjs"));
    });

    it("returns empty string for empty/non-string input", () => {
      expect(normalizeDeniedPermissionCommand("")).toBe("");
      expect(normalizeDeniedPermissionCommand(null)).toBe("");
      expect(normalizeDeniedPermissionCommand(undefined)).toBe("");
    });

    it("collapses read(path) to read(...)", () => {
      expect(normalizeDeniedPermissionCommand("read(/some/path/file.go)")).toBe("read(...)");
      expect(normalizeDeniedPermissionCommand("read(/home/runner/work/repo/go.mod)")).toBe("read(...)");
    });

    it("returns non-read single-line commands unchanged", () => {
      expect(normalizeDeniedPermissionCommand("bash(echo hello)")).toBe("bash(echo hello)");
      expect(normalizeDeniedPermissionCommand("permission denied: shell(python3 --version)")).toBe("shell(python3 --version)");
    });

    it("collapses shell(python3 << 'EOF' ...) heredoc to shell(python3 ...)", () => {
      const cmd = "shell(python3 << 'EOF'\nimport re\nprint('hello')\nEOF)";
      expect(normalizeDeniedPermissionCommand(cmd)).toBe("shell(python3 ...)");
    });

    it('collapses shell(python3 << "EOF" ...) heredoc with double-quoted marker', () => {
      const cmd = 'shell(python3 << "EOF"\nimport sys\nsys.exit(0)\nEOF)';
      expect(normalizeDeniedPermissionCommand(cmd)).toBe("shell(python3 ...)");
    });

    it("collapses shell(python << 'EOF' ...) heredoc for unversioned python", () => {
      const cmd = "shell(python << 'EOF'\nprint(1)\nEOF)";
      expect(normalizeDeniedPermissionCommand(cmd)).toBe("shell(python ...)");
    });

    it("collapses any shell heredoc program, not just python3", () => {
      const cmd = "shell(node << 'EOF'\nconsole.log('hi');\nEOF)";
      expect(normalizeDeniedPermissionCommand(cmd)).toBe("shell(node ...)");
    });
  });

  describe("missing_tool and missing_data report-as-failure flags", () => {
    const fs = require("fs");
    const path = require("path");
    const os = require("os");

    /** @type {string} */
    let tmpDir;

    beforeEach(() => {
      vi.resetModules();
      tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), "aw-test-report-as-failure-"));
      process.env.RUNNER_TEMP = tmpDir;
      process.env.GH_AW_AGENT_OUTPUT = path.join(tmpDir, "agent_output.json");
      // Write agent output with both missing_tool and missing_data items
      fs.writeFileSync(
        path.join(tmpDir, "agent_output.json"),
        JSON.stringify({
          items: [
            { type: "missing_tool", tool: "bash", reason: "not available" },
            { type: "missing_data", data_type: "config", reason: "file not found" },
          ],
        })
      );
    });

    afterEach(() => {
      delete process.env.RUNNER_TEMP;
      delete process.env.GH_AW_AGENT_OUTPUT;
      delete process.env.GH_AW_MISSING_TOOL_REPORT_AS_FAILURE;
      delete process.env.GH_AW_MISSING_DATA_REPORT_AS_FAILURE;
      if (fs.existsSync(tmpDir)) {
        fs.rmSync(tmpDir, { recursive: true, force: true });
      }
    });

    it("buildMissingToolContext returns context when GH_AW_MISSING_TOOL_REPORT_AS_FAILURE is not set (default true)", () => {
      const { buildMissingToolContext } = require("./handle_agent_failure.cjs");
      const result = buildMissingToolContext();
      expect(result).toContain("Missing Tools Reported");
    });

    it("buildMissingToolContext returns context when GH_AW_MISSING_TOOL_REPORT_AS_FAILURE is true", () => {
      process.env.GH_AW_MISSING_TOOL_REPORT_AS_FAILURE = "true";
      vi.resetModules();
      const { buildMissingToolContext } = require("./handle_agent_failure.cjs");
      const result = buildMissingToolContext();
      expect(result).toContain("Missing Tools Reported");
    });

    it("buildMissingToolContext still returns context when GH_AW_MISSING_TOOL_REPORT_AS_FAILURE is false (context building is independent of flag)", () => {
      // buildMissingToolContext always builds context; the flag controls hasMissingTool in main()
      process.env.GH_AW_MISSING_TOOL_REPORT_AS_FAILURE = "false";
      vi.resetModules();
      const { buildMissingToolContext } = require("./handle_agent_failure.cjs");
      const result = buildMissingToolContext();
      // buildMissingToolContext reads agent output directly, not the env flag
      expect(result).toContain("Missing Tools Reported");
    });
  });

  // ──────────────────────────────────────────────────────
  // hasAgentTerminalReasonCompleted
  // ──────────────────────────────────────────────────────

  describe("hasAgentTerminalReasonCompleted", () => {
    let hasAgentTerminalReasonCompleted;
    const fs = require("fs");
    const path = require("path");
    const os = require("os");

    /** @type {string} */
    let tmpDir;
    /** @type {string} */
    let stdioLogPath;

    beforeEach(() => {
      vi.resetModules();
      tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), "aw-test-terminal-reason-"));
      stdioLogPath = path.join(tmpDir, "agent-stdio.log");
      process.env.GH_AW_AGENT_OUTPUT = path.join(tmpDir, "agent_output.json");
      ({ hasAgentTerminalReasonCompleted } = require("./handle_agent_failure.cjs"));
    });

    afterEach(() => {
      delete process.env.GH_AW_AGENT_OUTPUT;
      if (fs.existsSync(tmpDir)) {
        fs.rmSync(tmpDir, { recursive: true, force: true });
      }
    });

    it("returns false when log file does not exist", () => {
      expect(hasAgentTerminalReasonCompleted()).toBe(false);
    });

    it("returns false when log file is empty", () => {
      fs.writeFileSync(stdioLogPath, "");
      expect(hasAgentTerminalReasonCompleted()).toBe(false);
    });

    it("returns true for plain JSON result line with terminal_reason: completed", () => {
      fs.writeFileSync(stdioLogPath, '{"type":"result","subtype":"success","terminal_reason":"completed","num_turns":53,"total_cost_usd":1.91}\n');
      expect(hasAgentTerminalReasonCompleted()).toBe(true);
    });

    it("returns true for timestamp-prefixed result line", () => {
      fs.writeFileSync(stdioLogPath, '2026-04-27T21:45:00.080Z  {"type":"result","subtype":"success","terminal_reason":"completed","num_turns":53}\n');
      expect(hasAgentTerminalReasonCompleted()).toBe(true);
    });

    it("returns false when terminal_reason is not completed", () => {
      fs.writeFileSync(stdioLogPath, '{"type":"result","subtype":"error_max_turns","terminal_reason":"max_turns","num_turns":50}\n');
      expect(hasAgentTerminalReasonCompleted()).toBe(false);
    });

    it("returns false when log contains only non-JSON lines", () => {
      fs.writeFileSync(stdioLogPath, "Starting agent...\nRunning tool: list_files\nAgent interrupted\n");
      expect(hasAgentTerminalReasonCompleted()).toBe(false);
    });

    it("returns true when terminal_reason: completed appears among other log lines", () => {
      const lines = ["Starting agent...", '{"type":"system","subtype":"init","model":"claude-sonnet-4"}', '{"type":"result","subtype":"success","terminal_reason":"completed","num_turns":10}', "Process exiting with code: 0"];
      fs.writeFileSync(stdioLogPath, lines.join("\n") + "\n");
      expect(hasAgentTerminalReasonCompleted()).toBe(true);
    });

    it("returns true when JSON is truncated but substring is present in content", () => {
      // A truncated line that can't be fully parsed as JSON but contains the literal substring
      fs.writeFileSync(stdioLogPath, '"terminal_reason":"completed","num_turns":53 (truncated\n');
      expect(hasAgentTerminalReasonCompleted()).toBe(true);
    });

    it("returns true with no spaces around colon (compact JSON)", () => {
      fs.writeFileSync(stdioLogPath, '{"terminal_reason":"completed"}\n');
      expect(hasAgentTerminalReasonCompleted()).toBe(true);
    });

    it("returns true with one space on each side of colon", () => {
      fs.writeFileSync(stdioLogPath, '{"terminal_reason" : "completed"}\n');
      expect(hasAgentTerminalReasonCompleted()).toBe(true);
    });
  });

  // ──────────────────────────────────────────────────────
  // buildEngineFailureContext — terminal_reason guard
  // ──────────────────────────────────────────────────────

  describe("buildEngineFailureContext with terminal_reason guard", () => {
    let buildEngineFailureContext;
    const fs = require("fs");
    const path = require("path");
    const os = require("os");

    /** @type {string} */
    let tmpDir;
    /** @type {string} */
    let stdioLogPath;

    beforeEach(() => {
      vi.resetModules();
      tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), "aw-test-engine-fail-guard-"));
      stdioLogPath = path.join(tmpDir, "agent-stdio.log");
      process.env.GH_AW_AGENT_OUTPUT = path.join(tmpDir, "agent_output.json");
      process.env.GH_AW_OTEL_JSONL_PATH = path.join(tmpDir, "otel.jsonl");
      process.env.RUNNER_TEMP = tmpDir;
      ({ buildEngineFailureContext } = require("./handle_agent_failure.cjs"));
    });

    afterEach(() => {
      delete process.env.GH_AW_AGENT_OUTPUT;
      delete process.env.GH_AW_ENGINE_ID;
      delete process.env.GH_AW_OTEL_JSONL_PATH;
      delete process.env.RUNNER_TEMP;
      if (fs.existsSync(tmpDir)) {
        fs.rmSync(tmpDir, { recursive: true, force: true });
      }
    });

    it("returns empty string when log contains terminal_reason: completed (plain JSON)", () => {
      fs.writeFileSync(stdioLogPath, '{"type":"result","subtype":"success","terminal_reason":"completed","num_turns":53,"total_cost_usd":1.91}\n');
      expect(buildEngineFailureContext()).toBe("");
    });

    it("returns empty string when log contains terminal_reason: completed with timestamp prefix", () => {
      const lines = [
        "Starting claude workflow...",
        "2026-04-27T21:44:49.870Z  safeoutputs.create_discussion: completed successfully in 76ms",
        '2026-04-27T21:45:00.080Z  {"type":"result","subtype":"success","terminal_reason":"completed","num_turns":53,"total_cost_usd":1.91}',
        "[WARN] Command completed with exit code: 1",
        "Process exiting with code: 1",
      ];
      fs.writeFileSync(stdioLogPath, lines.join("\n") + "\n");
      expect(buildEngineFailureContext()).toBe("");
    });

    it("still surfaces errors when terminal_reason is not completed", () => {
      fs.writeFileSync(stdioLogPath, 'ERROR: quota exceeded\n{"type":"result","terminal_reason":"max_turns"}\n');
      const result = buildEngineFailureContext();
      expect(result).toContain("Engine Failure");
      expect(result).toContain("quota exceeded");
    });

    it("reports unexpected termination without including a raw log tail", () => {
      fs.writeFileSync(stdioLogPath, "Starting agent...\nAgent interrupted unexpectedly\n");
      const result = buildEngineFailureContext();
      expect(result).toContain("Engine Failure");
      expect(result).not.toContain("Agent interrupted unexpectedly");
      expect(result).toContain("Raw agent output is omitted");
    });
  });

  // ──────────────────────────────────────────────────────
  // main() — hasCompletedDespiteJobFailure early-return
  // ──────────────────────────────────────────────────────

  describe("main() hasCompletedDespiteJobFailure early-return", () => {
    const fs = require("fs");
    const path = require("path");
    const os = require("os");

    /** @type {string} */
    let tmpDir;
    /** @type {string} */
    let promptsDir;
    let failureCategories;

    function mockCancelledAgentMetadata(annotations = []) {
      global.github.paginate = vi
        .fn()
        .mockResolvedValueOnce([
          {
            name: "agent",
            conclusion: "cancelled",
            check_run_url: "https://api.github.com/repos/owner/repo/check-runs/456",
            steps: [
              { name: "Custom setup", conclusion: "cancelled" },
              { name: "Run agent", conclusion: "skipped" },
            ],
          },
        ])
        .mockResolvedValue(annotations);
      global.github.rest.actions = { listJobsForWorkflowRun: vi.fn() };
      global.github.rest.checks = { listAnnotations: vi.fn() };
    }

    beforeEach(() => {
      vi.stubEnv("GITHUB_RUN_ID", "12345");
      vi.stubEnv("GITHUB_RUN_ATTEMPT", "1");
      vi.resetModules();
      for (const key of Object.keys(process.env)) {
        if (key.startsWith("GH_AW_")) {
          delete process.env[key];
        }
      }
      tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), "aw-test-completed-despite-failure-"));
      promptsDir = path.join(tmpDir, "gh-aw", "prompts");
      fs.mkdirSync(promptsDir, { recursive: true });

      // Minimal templates required by main()
      fs.writeFileSync(path.join(promptsDir, "agent_failure_comment.md"), "COMMENT TEMPLATE");
      fs.writeFileSync(path.join(promptsDir, "agent_failure_issue.md"), "ISSUE TEMPLATE");

      process.env.RUNNER_TEMP = tmpDir;
      process.env.GH_AW_WORKFLOW_NAME = "Test Workflow";
      process.env.GH_AW_WORKFLOW_ID = "test-workflow";
      process.env.GH_AW_RUN_URL = "https://github.com/owner/repo/actions/runs/123456";
      process.env.GH_AW_AGENT_CONCLUSION = "failure";
      process.env.GH_AW_AGENT_OUTPUT = path.join(tmpDir, "agent_output.json");
      process.env.GH_AW_CHECKOUT_PR_SUCCESS = "true";
      failureCategories = undefined;
      const { FAILURE_CATEGORIES_PATH } = require("./handle_agent_failure.cjs");
      const mkdir = fs.mkdirSync;
      const write = fs.writeFileSync;
      vi.spyOn(fs, "mkdirSync").mockImplementation((target, options) => {
        if (target !== path.dirname(FAILURE_CATEGORIES_PATH)) return mkdir(target, options);
      });
      vi.spyOn(fs, "writeFileSync").mockImplementation((target, data, options) => {
        if (target === FAILURE_CATEGORIES_PATH) failureCategories = JSON.parse(data);
        else write(target, data, options);
      });
    });

    afterEach(() => {
      vi.restoreAllMocks();
      vi.unstubAllEnvs();
      delete process.env.RUNNER_TEMP;
      delete process.env.GH_AW_WORKFLOW_NAME;
      delete process.env.GH_AW_WORKFLOW_ID;
      delete process.env.GH_AW_RUN_URL;
      delete process.env.GH_AW_AGENT_CONCLUSION;
      delete process.env.GH_AW_AGENT_OUTPUT;
      delete process.env.GH_AW_CHECKOUT_PR_SUCCESS;
      if (fs.existsSync(tmpDir)) {
        fs.rmSync(tmpDir, { recursive: true, force: true });
      }
    });

    it("skips failure issue creation when terminal_reason: completed and non-noop safe outputs present", async () => {
      // Agent produced a valid non-noop safe output
      fs.writeFileSync(
        path.join(tmpDir, "agent_output.json"),
        JSON.stringify({
          items: [
            { type: "create_discussion", title: "Done", body: "All set." },
            { type: "request_continuation", message: "Follow-up work remains" },
          ],
        })
      );
      // stdio log contains terminal_reason: completed
      fs.writeFileSync(path.join(tmpDir, "agent-stdio.log"), '{"type":"result","subtype":"success","terminal_reason":"completed","num_turns":10}\n');

      const createIssueMock = vi.fn();
      const createCommentMock = vi.fn();

      global.github = {
        rest: {
          search: {
            issuesAndPullRequests: vi.fn(async () => ({ data: { total_count: 0, items: [] } })),
          },
          issues: {
            create: createIssueMock,
            createComment: createCommentMock,
          },
          pulls: { get: vi.fn() },
        },
        graphql: vi.fn(),
      };

      vi.resetModules();
      const { main: mainFn } = require("./handle_agent_failure.cjs");
      await mainFn();

      expect(createIssueMock).not.toHaveBeenCalled();
      expect(createCommentMock).not.toHaveBeenCalled();
    });

    it.each([false, true])("reports failure when continuation was requested without task output (terminal completion evidence: %s)", async completed => {
      fs.writeFileSync(path.join(tmpDir, "agent_output.json"), JSON.stringify({ items: [{ type: "request_continuation", message: "Follow-up work remains" }] }));
      if (completed) {
        fs.writeFileSync(path.join(tmpDir, "agent-stdio.log"), '{"type":"result","subtype":"success","terminal_reason":"completed","num_turns":10}\n');
      }
      const createIssueMock = vi.fn(async () => ({ data: { number: 456, html_url: "https://github.com/owner/repo/issues/456" } }));
      const createCommentMock = vi.fn();
      global.github = {
        rest: {
          search: { issuesAndPullRequests: vi.fn(async () => ({ data: { total_count: 0, items: [] } })) },
          issues: { create: createIssueMock, createComment: createCommentMock },
          pulls: { get: vi.fn() },
        },
        graphql: vi.fn(),
      };

      vi.resetModules();
      const { main: mainFn } = require("./handle_agent_failure.cjs");
      await mainFn();

      expect(createIssueMock).toHaveBeenCalled();
    });

    it.each(["missing_terminal_safe_output", "agent_startup_failure"])("skips cancelled agents with collector-reported %s", async reason => {
      process.env.GH_AW_AGENT_CONCLUSION = "cancelled";
      fs.writeFileSync(
        path.join(tmpDir, "agent_output.json"),
        JSON.stringify({
          items: [{ type: "report_incomplete", reason, failureCause: reason, driverExitCode: 0 }],
          collectorEmptyOutputCause: reason,
          collectorFailureCause: reason,
        })
      );
      const createIssueMock = vi.fn();
      const createCommentMock = vi.fn();
      const searchMock = vi.fn();
      global.github = {
        rest: {
          search: { issuesAndPullRequests: searchMock },
          issues: { create: createIssueMock, createComment: createCommentMock },
        },
      };
      mockCancelledAgentMetadata();

      const { main: mainFn } = require("./handle_agent_failure.cjs");
      await mainFn();

      expect(global.core.setFailed).not.toHaveBeenCalled();
      expect(createIssueMock).not.toHaveBeenCalled();
      expect(createCommentMock).not.toHaveBeenCalled();
      expect(searchMock).not.toHaveBeenCalled();
      expect(global.core.info).toHaveBeenCalledWith(expect.stringContaining("(conclusion: cancelled), skipping failure handling"));
    });

    it.each(["job-timeout", "engine-timeout", "annotations-denied", "annotations-invalid", "jobs-denied"])("preserves cancelled startup failure reporting with %s evidence", async evidence => {
      process.env.GH_AW_AGENT_CONCLUSION = "cancelled";
      if (evidence === "engine-timeout") process.env.GH_AW_AGENTIC_ENGINE_TIMEOUT = "true";
      syncRuntimePromptTemplates(import.meta.url);
      fs.writeFileSync(
        path.join(tmpDir, "agent_output.json"),
        JSON.stringify({
          items: [{ type: "report_incomplete", reason: "agent_startup_failure", failureCause: "agent_startup_failure" }],
          collectorEmptyOutputCause: "agent_startup_failure",
          collectorFailureCause: "agent_startup_failure",
        })
      );
      const create = vi.fn(async () => {
        throw new Error("stop after capturing issue");
      });
      global.github = {
        rest: {
          search: { issuesAndPullRequests: vi.fn(async () => ({ data: { total_count: 0, items: [] } })) },
          issues: { create },
          pulls: { get: vi.fn() },
        },
        graphql: vi.fn(),
      };
      mockCancelledAgentMetadata(evidence === "job-timeout" ? [{ annotation_level: "failure", message: "The job has exceeded the maximum execution time of 1m0s" }] : []);
      if (evidence === "annotations-denied") global.github.paginate.mockRejectedValueOnce({ status: 403 });
      if (evidence === "annotations-invalid") global.github.paginate.mockResolvedValueOnce(null);
      if (evidence === "jobs-denied") global.github.paginate.mockReset().mockRejectedValue({ status: 403 });

      const { main: mainFn } = require("./handle_agent_failure.cjs");
      await mainFn();

      expect(create).toHaveBeenCalledOnce();
      expect(create.mock.calls[0][0].title).toBe("[aw] Test Workflow: failed before agent execution started");
      const categories = failureCategories;
      expect(categories).toContain("agent_startup_failure");
      if (evidence === "job-timeout" || evidence === "engine-timeout") expect(categories).toContain("timed_out");
      if (evidence === "job-timeout") {
        expect(create.mock.calls[0][0].body).toContain("Failing step:** `Custom setup`");
        expect(global.github.paginate).toHaveBeenCalledWith(global.github.rest.checks.listAnnotations, { owner: "owner", repo: "repo", check_run_id: 456, per_page: 100 });
      }
      if (evidence.endsWith("denied") || evidence === "annotations-invalid") expect(global.core.warning).toHaveBeenCalled();
    });

    it.each(["GH_AW_MODEL_ENDPOINT_MISMATCH_ERROR", "GH_AW_MODEL_NOT_SUPPORTED_ERROR"])("preserves cancelled startup classification alongside %s", async signal => {
      process.env.GH_AW_AGENT_CONCLUSION = "cancelled";
      process.env[signal] = "true";
      process.env.GH_AW_FAILURE_CATEGORIES_FILTER = JSON.stringify(["agent_startup_failure"]);
      syncRuntimePromptTemplates(import.meta.url);
      fs.writeFileSync(path.join(tmpDir, "agent_execution.json"), JSON.stringify({ version: 1, component: "agent", run_id: 12345, run_attempt: 1, state: "not_started" }));
      fs.writeFileSync(
        path.join(tmpDir, "agent_output.json"),
        JSON.stringify({
          items: [{ type: "report_incomplete", reason: "agent_startup_failure", failureCause: "agent_startup_failure" }],
          collectorEmptyOutputCause: "agent_startup_failure",
          collectorFailureCause: "agent_startup_failure",
        })
      );
      const create = vi.fn(async () => {
        throw new Error("stop after capturing issue");
      });
      global.github = {
        rest: {
          search: { issuesAndPullRequests: vi.fn(async () => ({ data: { total_count: 0, items: [] } })) },
          issues: { create },
          pulls: { get: vi.fn() },
        },
        graphql: vi.fn(),
      };
      mockCancelledAgentMetadata();

      const { main: mainFn } = require("./handle_agent_failure.cjs");
      await mainFn();

      expect(create).toHaveBeenCalledOnce();
      expect(create.mock.calls[0][0].title).toBe("[aw] Test Workflow: failed before agent execution started");
      expect(create.mock.calls[0][0].body).toContain("Failure classification: agent_startup_failure");
      const categories = failureCategories;
      expect(categories).toContain("agent_startup_failure");
      expect(categories).toContain(signal === "GH_AW_MODEL_ENDPOINT_MISMATCH_ERROR" ? "model_endpoint_mismatch" : "model_not_supported_error");
    });

    it.each(["missing_terminal_safe_output", "agent_startup_failure"])("reports agent-authored %s without collector corroboration", async reason => {
      process.env.GH_AW_AGENT_CONCLUSION = "cancelled";
      syncRuntimePromptTemplates(import.meta.url);
      fs.writeFileSync(path.join(tmpDir, "agent_output.json"), JSON.stringify({ items: [{ type: "report_incomplete", reason }] }));
      const createIssueMock = vi.fn(async () => {
        throw new Error("stop after capturing issue");
      });
      global.github = {
        rest: {
          search: { issuesAndPullRequests: vi.fn(async () => ({ data: { total_count: 0, items: [] } })) },
          issues: { create: createIssueMock },
          pulls: { get: vi.fn() },
        },
        graphql: vi.fn(),
      };

      const { main: mainFn } = require("./handle_agent_failure.cjs");
      await mainFn();

      expect(global.core.setFailed).toHaveBeenCalledWith(expect.stringContaining("Agent reported that it could not complete the task (report_incomplete)"));
      expect(global.core.setFailed).toHaveBeenCalledWith(expect.stringContaining("Signal source: explicit agent report"));
      expect(global.core.setFailed.mock.calls[0][0]).not.toContain(reason);
      expect(createIssueMock).toHaveBeenCalled();
    });

    it.each(["missing_terminal_safe_output", "agent_startup_failure"])("omits collector %s diagnostics from mixed-output cancellation reports", async reason => {
      process.env.GH_AW_AGENT_CONCLUSION = "cancelled";
      syncRuntimePromptTemplates(import.meta.url);
      fs.writeFileSync(
        path.join(tmpDir, "agent_output.json"),
        JSON.stringify({
          items: [
            { type: "report_incomplete", reason, failureCause: reason, details: "private cancellation diagnostics" },
            { type: "missing_tool", tool: "private-tool", reason: "private tool unavailable" },
          ],
          collectorEmptyOutputCause: reason,
          collectorFailureCause: reason,
        })
      );
      const createIssueMock = vi.fn(async () => {
        throw new Error("stop after capturing issue");
      });
      global.github = {
        rest: {
          search: { issuesAndPullRequests: vi.fn(async () => ({ data: { total_count: 0, items: [] } })) },
          issues: { create: createIssueMock },
          pulls: { get: vi.fn() },
        },
        graphql: vi.fn(),
      };
      mockCancelledAgentMetadata();

      const { main: mainFn } = require("./handle_agent_failure.cjs");
      await mainFn();

      expect(createIssueMock).toHaveBeenCalledOnce();
      const { title, body } = createIssueMock.mock.calls[0][0];
      expect(title).not.toContain("finished without a terminal safe output");
      expect(title).not.toContain("failed before agent execution started");
      expect(body).toContain("private-tool");
      expect(body).not.toContain("private cancellation diagnostics");
      expect(body).not.toContain(`Failure classification: ${reason}`);
      const categories = failureCategories;
      expect(categories).toContain("missing_tool");
      expect(categories).not.toContain(reason);
      expect(categories).not.toContain("report_incomplete");
    });

    it.each([
      ["success", "missing_terminal_safe_output"],
      ["failure", "missing_terminal_safe_output"],
      ["timed_out", "missing_terminal_safe_output"],
      ["success", "agent_startup_failure"],
      ["failure", "agent_startup_failure"],
      ["timed_out", "agent_startup_failure"],
      ["cancelled", "mcp_crash"],
    ])("preserves failure reporting for %s agents with %s", async (conclusion, reason) => {
      process.env.GH_AW_AGENT_CONCLUSION = conclusion;
      syncRuntimePromptTemplates(import.meta.url);
      const collectorOnly = ["missing_terminal_safe_output", "agent_startup_failure"].includes(reason);
      fs.writeFileSync(
        path.join(tmpDir, "agent_output.json"),
        JSON.stringify({
          items: [{ type: "report_incomplete", reason }],
          ...(collectorOnly ? { collectorEmptyOutputCause: reason } : {}),
        })
      );
      const createIssueMock = vi.fn(async () => {
        throw new Error("stop after capturing issue");
      });
      global.github = {
        rest: {
          search: { issuesAndPullRequests: vi.fn(async () => ({ data: { total_count: 0, items: [] } })) },
          issues: { create: createIssueMock },
          pulls: { get: vi.fn() },
        },
        graphql: vi.fn(),
      };

      const { main: mainFn } = require("./handle_agent_failure.cjs");
      await mainFn();

      if (collectorOnly) {
        expect(global.core.setFailed).toHaveBeenCalledWith(expect.stringMatching(/^The workflow recorded a report_incomplete signal; task completion was not confirmed\./));
        expect(global.core.setFailed).toHaveBeenCalledWith(expect.stringContaining(`Collector classification: ${reason}.`));
        expect(global.core.setFailed).toHaveBeenCalledWith(expect.stringContaining("Check the conclusion job summary for runtime evidence"));
      } else {
        expect(global.core.setFailed).toHaveBeenCalledWith(expect.stringMatching(/^Agent reported that it could not complete the task \(report_incomplete\)\./));
      }
      expect(createIssueMock).toHaveBeenCalled();
    });

    it.each([
      ["agent_startup_failure", "failed before agent execution started"],
      ["engine_driver_failure", "engine driver failed before emitting a terminal safe output"],
      ["safeoutputs_cli_error", "failed to invoke safeoutputs CLI"],
    ])("creates a distinct failure issue for %s", async (reason, titleSuffix) => {
      fs.writeFileSync(path.join(tmpDir, "agent_output.json"), JSON.stringify({ items: [{ type: "report_incomplete", reason }], collectorEmptyOutputCause: reason }));
      fs.copyFileSync(path.join(__dirname, "../md/agent_failure_issue.md"), path.join(promptsDir, "agent_failure_issue.md"));
      if (reason === "agent_startup_failure") {
        fs.writeFileSync(path.join(tmpDir, "agent_execution.json"), JSON.stringify({ version: 1, component: "agent", run_id: 12345, run_attempt: 1, state: "not_started" }));
      }
      const createIssueMock = vi.fn(async () => {
        throw new Error("stop after capturing issue");
      });
      global.github = {
        paginate: vi.fn(async () => [
          {
            name: "agent",
            conclusion: "failure",
            steps: [
              { name: "Start MCP Gateway", conclusion: "failure" },
              { name: "Run agent", conclusion: "skipped" },
              { name: "Post Run agent", conclusion: "failure" },
            ],
          },
        ]),
        rest: {
          actions: { listJobsForWorkflowRun: vi.fn() },
          search: { issuesAndPullRequests: vi.fn(async () => ({ data: { total_count: 0, items: [] } })) },
          issues: { create: createIssueMock },
          pulls: { get: vi.fn() },
        },
        graphql: vi.fn(),
      };
      const { main: mainFn } = require("./handle_agent_failure.cjs");
      await mainFn();
      expect(createIssueMock).toHaveBeenCalledWith(expect.objectContaining({ title: `[aw] Test Workflow: ${titleSuffix}` }));
      const categories = failureCategories;
      expect(categories).toContain(reason);
      expect(categories).not.toContain("agent_failure");
      if (reason === "agent_startup_failure") {
        const body = createIssueMock.mock.calls[0][0].body;
        expect(body).toContain("Agent execution state: not_started");
        expect(body).toContain("Failing step:** `Start MCP Gateway`");
        expect(body).not.toContain("Failing step:** `Post Run agent`");
        expect(body).not.toContain("Failure classification: missing_terminal_safe_output");
        expect(body).not.toContain("copilot-requests:write");
      } else if (reason === "engine_driver_failure") {
        const body = createIssueMock.mock.calls[0][0].body;
        expect(body).toContain("Failing step:** `Post Run agent`");
        expect(body).not.toContain("Failing step:** `Start MCP Gateway`");
      }
    });

    it.each(["generic", "collector", "agent-reported"])("does not create or update any failure issue for a confirmed zero-job run with %s evidence", async evidence => {
      process.env.GH_AW_GROUP_REPORTS = "true";
      const items = evidence === "generic" ? [] : [{ type: "report_incomplete", reason: evidence === "collector" ? "agent_startup_failure" : "infrastructure_error" }];
      fs.writeFileSync(path.join(tmpDir, "agent_output.json"), JSON.stringify({ items, ...(evidence === "collector" ? { collectorEmptyOutputCause: "agent_startup_failure", collectorFailureCause: "agent_startup_failure" } : {}) }));
      const create = vi.fn();
      const createComment = vi.fn();
      const update = vi.fn();
      const search = vi.fn().mockResolvedValue({ data: { total_count: 0, items: [] } });
      global.github = {
        paginate: vi.fn().mockResolvedValue([]),
        rest: {
          actions: { listJobsForWorkflowRun: vi.fn() },
          search: { issuesAndPullRequests: search },
          issues: { create, createComment, update },
        },
      };
      const { main: mainFn } = require("./handle_agent_failure.cjs");
      await mainFn();
      expect(create).not.toHaveBeenCalled();
      expect(createComment).not.toHaveBeenCalled();
      expect(update).not.toHaveBeenCalled();
      expect(search).not.toHaveBeenCalledWith(expect.objectContaining({ q: expect.stringContaining("is:issue") }));
      expect(global.core.info).toHaveBeenCalledWith("Skipping failure reporting: no workflow jobs started; the run may not have been approved.");
    });

    it.each(["denied", "invalid", "activation-only"])("does not suppress failure reporting for %s job metadata", async evidence => {
      fs.writeFileSync(path.join(tmpDir, "agent_output.json"), JSON.stringify({ items: [] }));
      const create = vi.fn(async () => {
        throw new Error("stop after capturing issue");
      });
      global.github = {
        paginate:
          evidence === "denied" ? vi.fn().mockRejectedValue(Object.assign(new Error("denied"), { status: 403 })) : vi.fn().mockResolvedValue(evidence === "invalid" ? null : [{ name: "activation", conclusion: "failure", steps: [] }]),
        rest: {
          actions: { listJobsForWorkflowRun: vi.fn() },
          search: { issuesAndPullRequests: vi.fn(async () => ({ data: { total_count: 0, items: [] } })) },
          issues: { create },
        },
      };
      const { main: mainFn } = require("./handle_agent_failure.cjs");
      await mainFn();
      expect(create).toHaveBeenCalledOnce();
      expect(global.core.info).not.toHaveBeenCalledWith("Skipping failure reporting: no workflow jobs started; the run may not have been approved.");
    });

    it.each(["agent_startup_failure", "engine_driver_failure", "safeoutputs_cli_error", "invalid_safe_outputs", "missing_terminal_safe_output"])("does not trust agent-authored %s as collector evidence", async reason => {
      fs.writeFileSync(path.join(tmpDir, "agent_output.json"), JSON.stringify({ items: [{ type: "report_incomplete", reason }] }));
      const createIssueMock = vi.fn(async () => {
        throw new Error("stop after capturing issue");
      });
      global.github = {
        rest: {
          search: { issuesAndPullRequests: vi.fn(async () => ({ data: { total_count: 0, items: [] } })) },
          issues: { create: createIssueMock },
          pulls: { get: vi.fn() },
        },
        graphql: vi.fn(),
      };
      const { main: mainFn } = require("./handle_agent_failure.cjs");
      await mainFn();
      expect(createIssueMock).toHaveBeenCalledWith(expect.objectContaining({ title: "[aw] Test Workflow: reported incomplete result" }));
      const categories = failureCategories;
      expect(categories).toContain("report_incomplete");
      expect(categories).not.toContain(reason);
    });

    it("keeps last-failed-step diagnostics for an agent-authored startup reason without collector evidence", async () => {
      fs.writeFileSync(
        path.join(tmpDir, "agent_output.json"),
        JSON.stringify({
          items: [
            { type: "report_incomplete", reason: "agent_startup_failure" },
            { type: "report_incomplete", reason: "infrastructure_error" },
          ],
        })
      );
      fs.copyFileSync(path.join(__dirname, "../md/agent_failure_issue.md"), path.join(promptsDir, "agent_failure_issue.md"));
      const create = vi.fn(async () => {
        throw new Error("stop after capturing issue");
      });
      global.github = {
        paginate: vi.fn().mockResolvedValue([
          {
            name: "agent",
            conclusion: "failure",
            steps: [
              { name: "Start MCP Gateway", conclusion: "failure" },
              { name: "Run agent", conclusion: "skipped" },
              { name: "Post Run agent", conclusion: "failure" },
            ],
          },
        ]),
        rest: {
          actions: { listJobsForWorkflowRun: vi.fn() },
          search: { issuesAndPullRequests: vi.fn(async () => ({ data: { total_count: 0, items: [] } })) },
          issues: { create },
        },
      };
      const { main: mainFn } = require("./handle_agent_failure.cjs");
      await mainFn();
      expect(create).toHaveBeenCalledWith(expect.objectContaining({ title: "[aw] Test Workflow: reported incomplete result" }));
      const body = create.mock.calls[0][0].body;
      expect(body).toContain("Failing step:** `Post Run agent`");
      expect(body).not.toContain("Failing step:** `Start MCP Gateway`");
    });

    it("keeps the step failed when failure issue creation fails after a successful agent reports incomplete", async () => {
      process.env.GH_AW_AGENT_CONCLUSION = "success";
      // Agent produced both a non-noop item and a report_incomplete signal
      fs.writeFileSync(
        path.join(tmpDir, "agent_output.json"),
        JSON.stringify({
          items: [
            { type: "create_discussion", title: "Done", body: "All set." },
            { type: "report_incomplete", reason: "mcp_crash" },
          ],
        })
      );
      fs.writeFileSync(path.join(tmpDir, "agent-stdio.log"), '{"type":"result","subtype":"success","terminal_reason":"completed","num_turns":10}\n');

      const createIssueMock = vi.fn(async () => {
        throw new Error("issue creation failed");
      });
      const createCommentMock = vi.fn(async () => ({ data: { id: 1001 } }));

      global.github = {
        rest: {
          search: {
            issuesAndPullRequests: vi.fn(async ({ q }) => {
              if (q.includes("is:pr")) return { data: { total_count: 0, items: [] } };
              return { data: { total_count: 0, items: [] } };
            }),
          },
          issues: {
            create: createIssueMock,
            createComment: createCommentMock,
          },
          pulls: { get: vi.fn() },
        },
        graphql: vi.fn(),
      };

      vi.resetModules();
      const { main: mainFn } = require("./handle_agent_failure.cjs");
      const render = vi.spyOn(require("./report_ast.cjs"), "renderReport");
      try {
        await mainFn();
        expect(render).toHaveBeenCalledTimes(2);
      } finally {
        render.mockRestore();
      }

      // report_incomplete overrides the hasCompletedDespiteJobFailure exemption
      expect(createIssueMock).toHaveBeenCalled();
      expect(global.core.setFailed).toHaveBeenCalledWith(expect.stringContaining("Agent reported that it could not complete the task (report_incomplete)"));
      expect(global.core.warning).toHaveBeenCalledWith("Failed to create or update failure tracking issue: issue creation failed");
    });

    it("marks the step failed when failure issue reporting is disabled", async () => {
      process.env.GH_AW_AGENT_CONCLUSION = "success";
      process.env.GH_AW_FAILURE_REPORT_AS_ISSUE = "false";
      fs.writeFileSync(path.join(tmpDir, "agent_output.json"), JSON.stringify({ items: [{ type: "report_incomplete", reason: "mcp_crash" }] }));

      const createIssueMock = vi.fn();
      global.github = {
        rest: {
          search: {
            issuesAndPullRequests: vi.fn(),
          },
          issues: {
            create: createIssueMock,
            createComment: vi.fn(),
          },
          pulls: { get: vi.fn() },
        },
        graphql: vi.fn(),
      };

      vi.resetModules();
      const { main: mainFn } = require("./handle_agent_failure.cjs");
      await mainFn();

      expect(global.core.setFailed).toHaveBeenCalledWith(expect.stringContaining("Agent reported that it could not complete the task (report_incomplete)"));
      expect(createIssueMock).not.toHaveBeenCalled();
    });

    it("ignores report_incomplete when it only describes task_complete registration trouble after successful outputs", async () => {
      fs.writeFileSync(
        path.join(tmpDir, "agent_output.json"),
        JSON.stringify({
          items: [
            { type: "add_comment", body: "done" },
            { type: "submit_pull_request_review", event: "APPROVE", body: "done" },
            {
              type: "report_incomplete",
              reason: "Test Quality Sentinel analysis completed successfully. However, task_complete tool calls are not registering with the system despite repeated attempts and no remaining work identified.",
            },
          ],
        })
      );
      fs.writeFileSync(path.join(tmpDir, "agent-stdio.log"), '{"type":"result","subtype":"success","terminal_reason":"completed","num_turns":10}\n');

      const createIssueMock = vi.fn();
      const createCommentMock = vi.fn();

      global.github = {
        rest: {
          search: {
            issuesAndPullRequests: vi.fn(async () => ({ data: { total_count: 0, items: [] } })),
          },
          issues: {
            create: createIssueMock,
            createComment: createCommentMock,
          },
          pulls: { get: vi.fn() },
        },
        graphql: vi.fn(),
      };

      vi.resetModules();
      const { main: mainFn } = require("./handle_agent_failure.cjs");
      await mainFn();

      expect(createIssueMock).not.toHaveBeenCalled();
      expect(createCommentMock).not.toHaveBeenCalled();
    });
  });

  describe("parseFirewallAuthErrors", () => {
    const fs = require("fs");
    const os = require("os");
    const path = require("path");

    let tmpDir;
    let parseFirewallAuthErrors;

    beforeEach(() => {
      global.core = { info: vi.fn(), warning: vi.fn(), error: vi.fn(), debug: vi.fn(), setOutput: vi.fn(), setFailed: vi.fn() };
      global.github = {};
      global.context = { repo: { owner: "owner", repo: "repo" } };
      vi.resetModules();
      ({ parseFirewallAuthErrors } = require("./handle_agent_failure.cjs"));
      tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), "aw-firewall-auth-"));
    });

    afterEach(() => {
      delete global.core;
      delete global.github;
      delete global.context;
      delete process.env.GH_AW_ENGINE_API_HOSTS;
      delete process.env.GH_AW_ENGINE_ID;
      if (tmpDir && fs.existsSync(tmpDir)) {
        fs.rmSync(tmpDir, { recursive: true, force: true });
      }
    });

    it("returns empty array when file does not exist", () => {
      const result = parseFirewallAuthErrors(path.join(tmpDir, "nonexistent.jsonl"));
      expect(result).toEqual([]);
    });

    it("returns empty array when file is empty", () => {
      const jsonlPath = path.join(tmpDir, "audit.jsonl");
      fs.writeFileSync(jsonlPath, "");
      expect(parseFirewallAuthErrors(jsonlPath)).toEqual([]);
    });

    it("returns empty array when no 401/403 entries", () => {
      const jsonlPath = path.join(tmpDir, "audit.jsonl");
      fs.writeFileSync(jsonlPath, [JSON.stringify({ ts: 1000, host: "api.enterprise.githubcopilot.com:443", status: 200 }), JSON.stringify({ ts: 1001, host: "api.openai.com:443", status: 200 })].join("\n"));
      expect(parseFirewallAuthErrors(jsonlPath)).toEqual([]);
    });

    it("detects Copilot 401 auth rejection via hardcoded fallback", () => {
      const jsonlPath = path.join(tmpDir, "audit.jsonl");
      fs.writeFileSync(jsonlPath, JSON.stringify({ ts: 1000, host: "api.enterprise.githubcopilot.com:443", status: 401 }));
      const result = parseFirewallAuthErrors(jsonlPath);
      expect(result).toHaveLength(1);
      expect(result[0].provider).toBe("GitHub Copilot");
      expect(result[0].credential).toContain("COPILOT_GITHUB_TOKEN");
    });

    it("detects OpenAI 401 auth rejection via hardcoded fallback", () => {
      const jsonlPath = path.join(tmpDir, "audit.jsonl");
      fs.writeFileSync(jsonlPath, JSON.stringify({ ts: 1000, host: "api.openai.com:443", status: 401 }));
      const result = parseFirewallAuthErrors(jsonlPath);
      expect(result).toHaveLength(1);
      expect(result[0].provider).toBe("OpenAI Codex");
      expect(result[0].credential).toContain("OPENAI_API_KEY");
    });

    it("detects Anthropic 403 auth rejection via hardcoded fallback", () => {
      const jsonlPath = path.join(tmpDir, "audit.jsonl");
      fs.writeFileSync(jsonlPath, JSON.stringify({ ts: 1000, host: "api.anthropic.com:443", status: 403 }));
      const result = parseFirewallAuthErrors(jsonlPath);
      expect(result).toHaveLength(1);
      expect(result[0].provider).toBe("Anthropic Claude");
      expect(result[0].credential).toContain("ANTHROPIC_API_KEY");
    });

    it("detects Gemini 403 auth rejection via hardcoded fallback", () => {
      const jsonlPath = path.join(tmpDir, "audit.jsonl");
      fs.writeFileSync(jsonlPath, JSON.stringify({ ts: 1000, host: "generativelanguage.googleapis.com:443", status: 403 }));
      const result = parseFirewallAuthErrors(jsonlPath);
      expect(result).toHaveLength(1);
      expect(result[0].provider).toBe("Google Gemini");
      expect(result[0].credential).toContain("GEMINI_API_KEY");
    });

    it("deduplicates multiple auth errors for the same provider", () => {
      const jsonlPath = path.join(tmpDir, "audit.jsonl");
      fs.writeFileSync(jsonlPath, [JSON.stringify({ ts: 1000, host: "api.enterprise.githubcopilot.com:443", status: 401 }), JSON.stringify({ ts: 1001, host: "api.githubcopilot.com:443", status: 401 })].join("\n"));
      const result = parseFirewallAuthErrors(jsonlPath);
      expect(result).toHaveLength(1);
      expect(result[0].provider).toBe("GitHub Copilot");
    });

    it("reports multiple different providers", () => {
      const jsonlPath = path.join(tmpDir, "audit.jsonl");
      fs.writeFileSync(jsonlPath, [JSON.stringify({ ts: 1000, host: "api.openai.com:443", status: 401 }), JSON.stringify({ ts: 1001, host: "api.anthropic.com:443", status: 403 })].join("\n"));
      const result = parseFirewallAuthErrors(jsonlPath);
      expect(result).toHaveLength(2);
      const providers = result.map(r => r.provider);
      expect(providers).toContain("OpenAI Codex");
      expect(providers).toContain("Anthropic Claude");
    });

    it("skips non-JSON lines without throwing", () => {
      const jsonlPath = path.join(tmpDir, "audit.jsonl");
      fs.writeFileSync(jsonlPath, ["# comment line", "not json", JSON.stringify({ ts: 1000, host: "api.openai.com:443", status: 401 }), ""].join("\n"));
      const result = parseFirewallAuthErrors(jsonlPath);
      expect(result).toHaveLength(1);
      expect(result[0].provider).toBe("OpenAI Codex");
    });

    it("uses GH_AW_ENGINE_API_HOSTS env var when set", () => {
      process.env.GH_AW_ENGINE_API_HOSTS = "api.enterprise.githubcopilot.com,api.githubcopilot.com";
      process.env.GH_AW_ENGINE_ID = "copilot";
      vi.resetModules();
      ({ parseFirewallAuthErrors } = require("./handle_agent_failure.cjs"));

      const jsonlPath = path.join(tmpDir, "audit.jsonl");
      fs.writeFileSync(jsonlPath, JSON.stringify({ ts: 1000, host: "api.enterprise.githubcopilot.com:443", status: 401 }));
      const result = parseFirewallAuthErrors(jsonlPath);
      expect(result).toHaveLength(1);
      expect(result[0].provider).toBe("GitHub Copilot");
      expect(result[0].credential).toContain("COPILOT_GITHUB_TOKEN");
    });

    it("uses engine label from ENGINE_ID_TO_LABEL when env var host matches", () => {
      process.env.GH_AW_ENGINE_API_HOSTS = "api.anthropic.com";
      process.env.GH_AW_ENGINE_ID = "claude";
      vi.resetModules();
      ({ parseFirewallAuthErrors } = require("./handle_agent_failure.cjs"));

      const jsonlPath = path.join(tmpDir, "audit.jsonl");
      fs.writeFileSync(jsonlPath, JSON.stringify({ ts: 1000, host: "api.anthropic.com:443", status: 401 }));
      const result = parseFirewallAuthErrors(jsonlPath);
      expect(result).toHaveLength(1);
      expect(result[0].provider).toBe("Anthropic Claude");
      expect(result[0].credential).toContain("ANTHROPIC_API_KEY");
    });

    it("uses engine ID as provider label when not in lookup table", () => {
      process.env.GH_AW_ENGINE_API_HOSTS = "custom-llm.internal.example.com";
      process.env.GH_AW_ENGINE_ID = "custom";
      vi.resetModules();
      ({ parseFirewallAuthErrors } = require("./handle_agent_failure.cjs"));

      const jsonlPath = path.join(tmpDir, "audit.jsonl");
      fs.writeFileSync(jsonlPath, JSON.stringify({ ts: 1000, host: "custom-llm.internal.example.com:443", status: 401 }));
      const result = parseFirewallAuthErrors(jsonlPath);
      expect(result).toHaveLength(1);
      expect(result[0].provider).toBe("custom");
    });

    it("selective pre-scan: skips full parse when no 4xx entries in large file", () => {
      const jsonlPath = path.join(tmpDir, "audit.jsonl");
      // Write many 200 entries — should bail on pre-scan without parsing each line
      const lines = [];
      for (let i = 0; i < 100; i++) {
        lines.push(JSON.stringify({ ts: 1000 + i, host: "api.github.com:443", status: 200 }));
      }
      fs.writeFileSync(jsonlPath, lines.join("\n"));
      const result = parseFirewallAuthErrors(jsonlPath);
      expect(result).toEqual([]);
    });
  });

  describe("readTokenUsageMarkdown", () => {
    let readTokenUsageMarkdown;
    const fs = require("fs");
    const os = require("os");
    const path = require("path");
    let tmpDir;

    beforeEach(() => {
      vi.resetModules();
      tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), "rt-usage-test-"));
      vi.stubEnv("GH_AW_TMP_DIR", tmpDir);
      ({ readTokenUsageMarkdown } = require("./handle_agent_failure.cjs"));
    });

    afterEach(() => {
      vi.unstubAllEnvs();
      fs.rmSync(tmpDir, { recursive: true, force: true });
    });

    it("returns null when no token-usage.jsonl files exist", () => {
      const result = readTokenUsageMarkdown();
      expect(result).toBeNull();
    });

    it("returns markdown and model aliases when a valid token-usage.jsonl file is present", () => {
      const { getTokenUsagePaths } = require("./parse_token_usage.cjs");
      const TOKEN_USAGE_PATH = getTokenUsagePaths()[2];
      fs.mkdirSync(path.dirname(TOKEN_USAGE_PATH), { recursive: true });
      const entry = JSON.stringify({ model: "claude-sonnet-4.5", input_tokens: 1000, output_tokens: 500, cache_read_tokens: 0, cache_write_tokens: 0, duration_ms: 1000 });
      fs.writeFileSync(TOKEN_USAGE_PATH, entry + "\n");
      const result = readTokenUsageMarkdown();
      expect(result).not.toBeNull();
      expect(result.markdown).toContain("sonnet45");
      expect(result.markdown).toContain("1,000");
      expect(result.markdown).toContain("Alias");
      expect(result.modelNames).toEqual(["claude-sonnet-4.5"]);
    });
  });

  describe("buildCredentialAuthErrorContext", () => {
    const fs = require("fs");
    const os = require("os");
    const path = require("path");

    let tmpDir;
    let buildCredentialAuthErrorContext;

    beforeEach(() => {
      global.core = { info: vi.fn(), warning: vi.fn(), error: vi.fn(), debug: vi.fn(), setOutput: vi.fn(), setFailed: vi.fn() };
      global.github = {};
      global.context = { repo: { owner: "owner", repo: "repo" } };
      vi.resetModules();
      ({ buildCredentialAuthErrorContext } = require("./handle_agent_failure.cjs"));
      tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), "aw-cred-auth-"));
      // Create prompt template so getPromptPath resolves
      const promptsDir = path.join(tmpDir, "gh-aw", "prompts");
      fs.mkdirSync(promptsDir, { recursive: true });
      fs.writeFileSync(path.join(promptsDir, "credential_auth_error.md"), "**🔑 Credential Authentication Failed**: Missing/invalid credentials for:\n{providers}\n");
      process.env.RUNNER_TEMP = tmpDir;
    });

    afterEach(() => {
      delete global.core;
      delete global.github;
      delete global.context;
      delete process.env.GH_AW_AGENT_OUTPUT;
      delete process.env.RUNNER_TEMP;
      if (tmpDir && fs.existsSync(tmpDir)) {
        fs.rmSync(tmpDir, { recursive: true, force: true });
      }
    });

    it("returns empty string when audit.jsonl does not exist", () => {
      const result = buildCredentialAuthErrorContext(path.join(tmpDir, "nonexistent.jsonl"));
      expect(result).toBe("");
    });

    it("returns empty string when no auth errors in audit.jsonl", () => {
      const jsonlPath = path.join(tmpDir, "audit.jsonl");
      fs.writeFileSync(jsonlPath, JSON.stringify({ ts: 1000, host: "api.github.com:443", status: 200 }));
      const result = buildCredentialAuthErrorContext(jsonlPath);
      expect(result).toBe("");
    });

    it("returns credential alert when auth rejection found", () => {
      const jsonlPath = path.join(tmpDir, "audit.jsonl");
      fs.writeFileSync(jsonlPath, JSON.stringify({ ts: 1000, host: "api.openai.com:443", status: 401 }));
      const result = buildCredentialAuthErrorContext(jsonlPath);
      expect(result).toBeTruthy();
      expect(result).toContain("OpenAI");
      expect(result).toContain("OPENAI_API_KEY");
    });

    it("includes all affected providers in the output", () => {
      const jsonlPath = path.join(tmpDir, "audit.jsonl");
      fs.writeFileSync(jsonlPath, [JSON.stringify({ ts: 1000, host: "api.enterprise.githubcopilot.com:443", status: 401 }), JSON.stringify({ ts: 1001, host: "api.anthropic.com:443", status: 403 })].join("\n"));
      const result = buildCredentialAuthErrorContext(jsonlPath);
      expect(result).toContain("GitHub Copilot");
      expect(result).toContain("Anthropic Claude");
    });

    it("derives audit.jsonl path from GH_AW_AGENT_OUTPUT when no override provided", () => {
      const auditDir = path.join(tmpDir, "sandbox", "firewall", "audit");
      fs.mkdirSync(auditDir, { recursive: true });
      const jsonlPath = path.join(auditDir, "audit.jsonl");
      fs.writeFileSync(jsonlPath, JSON.stringify({ ts: 1000, host: "api.openai.com:443", status: 401 }));

      process.env.GH_AW_AGENT_OUTPUT = path.join(tmpDir, "agent_output.json");
      vi.resetModules();
      ({ buildCredentialAuthErrorContext } = require("./handle_agent_failure.cjs"));

      const result = buildCredentialAuthErrorContext();
      expect(result).toContain("OpenAI");
    });
  });

  describe("detectAndHandleFailureCascade", () => {
    let detectAndHandleFailureCascade;
    let findRecentFailureIssues;
    let CASCADE_THRESHOLD;
    let CASCADE_LABEL;
    let CASCADE_ROLLUP_LABEL;
    let CASCADE_ROLLUP_TITLE;
    let CASCADE_WINDOW_MINUTES;

    /**
     * Build a list of N fake `[aw] * failed` items starting at issue number `startNum`.
     * @param {number} count
     * @param {number} [startNum=100]
     */
    function makeFailureItems(count, startNum = 100) {
      return Array.from({ length: count }, (_, i) => ({
        number: startNum + i,
        title: `[aw] Workflow ${i} failed`,
        html_url: `https://github.com/owner/repo/issues/${startNum + i}`,
        created_at: new Date().toISOString(),
      }));
    }

    beforeEach(() => {
      vi.resetModules();
      ({ detectAndHandleFailureCascade, findRecentFailureIssues, CASCADE_THRESHOLD, CASCADE_LABEL, CASCADE_ROLLUP_LABEL, CASCADE_ROLLUP_TITLE, CASCADE_WINDOW_MINUTES } = require("./handle_agent_failure.cjs"));
    });

    it("exports cascade constants with expected values", () => {
      expect(CASCADE_THRESHOLD).toBe(10);
      expect(CASCADE_WINDOW_MINUTES).toBe(60);
      expect(CASCADE_LABEL).toBe("cascade-suspected");
      expect(CASCADE_ROLLUP_LABEL).toBe("cascade-rollup");
      expect(CASCADE_ROLLUP_TITLE).toBe("[aw] Failure cascade detected");
    });

    it("does nothing when fewer than CASCADE_THRESHOLD issues are in the window", async () => {
      const createIssueMock = vi.fn();
      const addLabelsMock = vi.fn();
      const searchMock = vi.fn(async ({ q }) => {
        if (q.includes("cascade-rollup")) return { data: { total_count: 0, items: [] } };
        // Return 5 issues — below threshold
        const items = makeFailureItems(5);
        return { data: { total_count: items.length, items } };
      });

      global.github = {
        rest: {
          search: { issuesAndPullRequests: searchMock },
          issues: {
            getLabel: vi.fn().mockResolvedValue({ data: {} }),
            create: createIssueMock,
            update: vi.fn(),
            addLabels: addLabelsMock,
          },
        },
        graphql: vi.fn(),
      };

      await detectAndHandleFailureCascade("owner", "repo", 999);

      expect(createIssueMock).not.toHaveBeenCalled();
      expect(addLabelsMock).not.toHaveBeenCalled();
    });

    it("creates a rollup issue and labels individual issues when CASCADE_THRESHOLD is met", async () => {
      const createIssueMock = vi.fn().mockResolvedValue({
        data: { number: 200, html_url: "https://github.com/owner/repo/issues/200", node_id: "I_200" },
      });
      const addLabelsMock = vi.fn().mockResolvedValue({});
      const getLabelMock = vi.fn().mockResolvedValue({ data: {} });

      const recentItems = makeFailureItems(10);

      const searchMock = vi.fn(async ({ q }) => {
        if (q.includes("cascade-rollup")) return { data: { total_count: 0, items: [] } };
        return { data: { total_count: recentItems.length, items: recentItems } };
      });

      global.github = {
        rest: {
          search: { issuesAndPullRequests: searchMock },
          issues: {
            getLabel: getLabelMock,
            create: createIssueMock,
            update: vi.fn(),
            addLabels: addLabelsMock,
          },
        },
        graphql: vi.fn(),
      };

      // triggeringIssueNumber is already in recentItems (100)
      await detectAndHandleFailureCascade("owner", "repo", 100);

      // Rollup issue created
      expect(createIssueMock).toHaveBeenCalledOnce();
      const createCall = createIssueMock.mock.calls[0][0];
      expect(createCall.title).toBe(CASCADE_ROLLUP_TITLE);
      expect(createCall.labels).toContain(CASCADE_ROLLUP_LABEL);
      expect(createCall.labels).toContain("agentic-workflows");
      expect(createCall.headers).toEqual({ "X-GitHub-Api-Version": "2026-03-10" });

      // All 10 issues labeled
      expect(addLabelsMock).toHaveBeenCalledTimes(10);
      for (const call of addLabelsMock.mock.calls) {
        expect(call[0].labels).toContain(CASCADE_LABEL);
      }
    });

    it("triggers cascade when triggering issue is not in search results (search indexing lag)", async () => {
      const createIssueMock = vi.fn().mockResolvedValue({
        data: { number: 201, html_url: "https://github.com/owner/repo/issues/201", node_id: "I_201" },
      });
      const addLabelsMock = vi.fn().mockResolvedValue({});

      // Search returns only 9 issues (not the triggering one — simulating indexing lag)
      const recentItems = makeFailureItems(9);

      const searchMock = vi.fn(async ({ q }) => {
        if (q.includes("cascade-rollup")) return { data: { total_count: 0, items: [] } };
        return { data: { total_count: recentItems.length, items: recentItems } };
      });

      global.github = {
        rest: {
          search: { issuesAndPullRequests: searchMock },
          issues: {
            getLabel: vi.fn().mockResolvedValue({ data: {} }),
            create: createIssueMock,
            update: vi.fn(),
            addLabels: addLabelsMock,
          },
        },
        graphql: vi.fn(),
      };

      // Triggering issue (109) is NOT in recentItems — total becomes 10 once merged
      await detectAndHandleFailureCascade("owner", "repo", 109);

      expect(createIssueMock).toHaveBeenCalledOnce();
      // 9 from search + 1 triggering issue = 10 addLabels calls
      expect(addLabelsMock).toHaveBeenCalledTimes(10);
    });

    it("updates existing rollup issue instead of creating a new one", async () => {
      const createIssueMock = vi.fn();
      const updateIssueMock = vi.fn().mockResolvedValue({});
      const addLabelsMock = vi.fn().mockResolvedValue({});

      const recentItems = makeFailureItems(10);

      const searchMock = vi.fn(async ({ q }) => {
        if (q.includes("cascade-rollup")) {
          return {
            data: {
              total_count: 1,
              items: [{ number: 50, html_url: "https://github.com/owner/repo/issues/50" }],
            },
          };
        }
        return { data: { total_count: recentItems.length, items: recentItems } };
      });

      global.github = {
        rest: {
          search: { issuesAndPullRequests: searchMock },
          issues: {
            getLabel: vi.fn().mockResolvedValue({ data: {} }),
            create: createIssueMock,
            update: updateIssueMock,
            addLabels: addLabelsMock,
          },
        },
        graphql: vi.fn(),
      };

      await detectAndHandleFailureCascade("owner", "repo", 100);

      // Should update, not create
      expect(createIssueMock).not.toHaveBeenCalled();
      expect(updateIssueMock).toHaveBeenCalledOnce();
      expect(updateIssueMock.mock.calls[0][0].issue_number).toBe(50);
      expect(updateIssueMock.mock.calls[0][0].headers).toEqual({ "X-GitHub-Api-Version": "2026-03-10" });
    });

    it("creates cascade-suspected label when it does not exist (404)", async () => {
      const createLabelMock = vi.fn().mockResolvedValue({});
      const createIssueMock = vi.fn().mockResolvedValue({
        data: { number: 202, html_url: "https://github.com/owner/repo/issues/202", node_id: "I_202" },
      });
      const addLabelsMock = vi.fn().mockResolvedValue({});

      const recentItems = makeFailureItems(10);

      const searchMock = vi.fn(async ({ q }) => {
        if (q.includes("cascade-rollup")) return { data: { total_count: 0, items: [] } };
        return { data: { total_count: recentItems.length, items: recentItems } };
      });

      const getLabelMock = vi.fn().mockRejectedValue(Object.assign(new Error("Not Found"), { status: 404 }));

      global.github = {
        rest: {
          search: { issuesAndPullRequests: searchMock },
          issues: {
            getLabel: getLabelMock,
            createLabel: createLabelMock,
            create: createIssueMock,
            update: vi.fn(),
            addLabels: addLabelsMock,
          },
        },
        graphql: vi.fn(),
      };

      await detectAndHandleFailureCascade("owner", "repo", 100);

      // Both cascade-suspected and cascade-rollup labels should be created
      expect(createLabelMock).toHaveBeenCalledTimes(2);
      const createdNames = createLabelMock.mock.calls.map(c => c[0].name);
      expect(createdNames).toContain(CASCADE_LABEL);
      expect(createdNames).toContain(CASCADE_ROLLUP_LABEL);
    });

    it("rollup body includes affected workflow list", async () => {
      let capturedBody = "";
      const createIssueMock = vi.fn(async ({ body }) => {
        capturedBody = body;
        return { data: { number: 203, html_url: "https://github.com/owner/repo/issues/203", node_id: "I_203" } };
      });

      const recentItems = makeFailureItems(10);

      const searchMock = vi.fn(async ({ q }) => {
        if (q.includes("cascade-rollup")) return { data: { total_count: 0, items: [] } };
        return { data: { total_count: recentItems.length, items: recentItems } };
      });

      global.github = {
        rest: {
          search: { issuesAndPullRequests: searchMock },
          issues: {
            getLabel: vi.fn().mockResolvedValue({ data: {} }),
            create: createIssueMock,
            update: vi.fn(),
            addLabels: vi.fn().mockResolvedValue({}),
          },
        },
        graphql: vi.fn(),
      };

      await detectAndHandleFailureCascade("owner", "repo", 100);

      expect(capturedBody).toContain("⚠️ Failure Cascade Detected");
      expect(capturedBody).toContain("cascade-suspected");
      expect(capturedBody).toContain("#100");
      expect(capturedBody).toContain("\\[aw\\] Workflow 0 failed");
    });

    it("filters out non-[aw] issues from findRecentFailureIssues", async () => {
      const mixedItems = [
        {
          number: 1,
          title: "[aw] My Workflow failed",
          html_url: "https://github.com/owner/repo/issues/1",
          created_at: new Date().toISOString(),
        },
        {
          number: 2,
          title: "Some other issue title",
          html_url: "https://github.com/owner/repo/issues/2",
          created_at: new Date().toISOString(),
        },
        {
          number: 3,
          title: "[aw] Another Workflow timed out",
          html_url: "https://github.com/owner/repo/issues/3",
          created_at: new Date().toISOString(),
        },
        {
          number: 4,
          title: "Workflow timed out",
          html_url: "https://github.com/owner/repo/issues/4",
          created_at: new Date().toISOString(),
        },
        {
          number: 5,
          title: "[aw] Budget Workflow exceeded daily AI credits budget",
          html_url: "https://github.com/owner/repo/issues/5",
          created_at: new Date().toISOString(),
        },
        {
          number: 6,
          title: "[aw] Rate Limit Workflow hit AI credits rate limit",
          html_url: "https://github.com/owner/repo/issues/6",
          created_at: new Date().toISOString(),
        },
      ];

      const searchMock = vi.fn().mockResolvedValue({ data: { total_count: mixedItems.length, items: mixedItems } });

      global.github = {
        rest: {
          search: { issuesAndPullRequests: searchMock },
          issues: { getLabel: vi.fn(), addLabels: vi.fn() },
        },
        graphql: vi.fn(),
      };

      const result = await findRecentFailureIssues("owner", "repo");
      expect(result).toHaveLength(4);
      expect(result.map(i => i.number)).toEqual([1, 3, 5, 6]);
      expect(result.map(i => i.number)).not.toContain(2);
      expect(result.map(i => i.number)).not.toContain(4);
      const query = searchMock.mock.calls[0][0].q;
      expect(query).toContain('"[aw]" in:title');
      expect(query).not.toContain('"failed" in:title');
    });

    it("is non-fatal: handles search API errors gracefully", async () => {
      global.github = {
        rest: {
          search: {
            issuesAndPullRequests: vi.fn().mockRejectedValue(new Error("API rate limit exceeded")),
          },
          issues: {
            getLabel: vi.fn(),
            create: vi.fn(),
            addLabels: vi.fn(),
          },
        },
        graphql: vi.fn(),
      };

      // Should not throw
      await expect(detectAndHandleFailureCascade("owner", "repo", 999)).resolves.toBeUndefined();
    });
  });

  describe("failure categories generation", () => {
    let buildFailureMatchCategories;

    beforeEach(() => {
      vi.resetModules();
      ({ buildFailureMatchCategories } = require("./handle_agent_failure.cjs"));
    });

    it("returns expected categories for agent failure", () => {
      const categories = buildFailureMatchCategories({
        agentConclusion: "failure",
        isTimedOut: false,
      });
      expect(categories).toContain("agent_failure");
      expect(categories.length).toBeGreaterThan(0);
    });

    it("returns timed_out category", () => {
      const categories = buildFailureMatchCategories({
        isTimedOut: true,
      });
      expect(categories).toContain("timed_out");
    });

    it("classifies an MCP watchdog failure without a generic agent failure", () => {
      expect(buildFailureMatchCategories({ agentConclusion: "failure", transportWedge: true })).toEqual(["transport_wedge"]);
    });

    it("classifies a selected redaction failure without a generic agent failure", () => {
      expect(buildFailureMatchCategories({ agentConclusion: "failure", secretRedactionFailed: true })).toEqual(["secret_redaction_failure"]);
    });

    it("classifies MCP watchdog failures from structured unified-session events", () => {
      const { hasMCPTransportWedge, getAgentStdioLogPath, getAgentSessionPath } = require("./handle_agent_failure.cjs");
      const event = { type: "agent.execution", data: { categories: ["transport_wedge"], errorCodes: [], errorTypes: [] } };
      expect(hasMCPTransportWedge(JSON.stringify(event))).toBe(true);
      expect(hasMCPTransportWedge(JSON.stringify({ type: "agent.execution", data: { categories: ["agent_failure"], errorCodes: [], errorTypes: [] } }))).toBe(false);
      expect(hasMCPTransportWedge("not-json\n".repeat(10_000))).toBe(false);
      expect(hasMCPTransportWedge('{"type":"item.failed","message":"transport_wedge: MCP tool call timed out after 120s"}')).toBe(false);
      expect(hasMCPTransportWedge("[codex-harness] runtime guard requested termination (transport_wedge: MCP tool call timed out after 120s)")).toBe(false);
      expect(getAgentStdioLogPath("/tmp/call-workflow/agent_output.json")).toBe("/tmp/call-workflow/agent-stdio.log");
      expect(getAgentStdioLogPath("")).toBe("/tmp/gh-aw/agent-stdio.log");
      expect(getAgentSessionPath("/tmp/call-workflow/agent_output.json")).toBe("/tmp/call-workflow/agent-session.jsonl");
      expect(getAgentSessionPath("")).toBe("/tmp/gh-aw/agent-session.jsonl");
    });

    it.each([
      null,
      42,
      [],
      { type: "agent.execution", data: {} },
      { type: "agent.execution", data: null },
      { type: "agent.execution", data: { categories: ["transport_wedge"], errorCodes: [] } },
      { type: "agent.execution", data: { categories: "transport_wedge", errorCodes: [], errorTypes: [] } },
      { type: "agent.execution", data: { categories: ["transport_wedge", null], errorCodes: [], errorTypes: [] } },
      { type: "agent.execution", data: { categories: ["transport_wedge", "transport_wedge"], errorCodes: [], errorTypes: [] } },
      { type: "agent.execution", data: { categories: ["transport_wedge"], errorCodes: [], errorTypes: [], exitCode: -1 } },
    ])("ignores malformed records before later MCP watchdog evidence: %j", invalidEvent => {
      const { hasMCPTransportWedge } = require("./handle_agent_failure.cjs");
      const validEvent = { type: "agent.execution", data: { categories: ["transport_wedge"], errorCodes: [], errorTypes: [] } };
      const invalidContent = JSON.stringify(invalidEvent);
      expect(hasMCPTransportWedge(`${invalidContent}\n{"message":"transport_wedge"}`)).toBe(false);
      expect(hasMCPTransportWedge(`${invalidContent}\nnot-json\n${JSON.stringify(validEvent)}`)).toBe(true);
    });

    it("returns missing_safe_outputs category", () => {
      const categories = buildFailureMatchCategories({
        hasMissingSafeOutputs: true,
      });
      expect(categories).toContain("missing_safe_outputs");
    });

    it("returns report_incomplete category", () => {
      const categories = buildFailureMatchCategories({
        hasReportIncomplete: true,
      });
      expect(categories).toContain("report_incomplete");
    });

    it.each(["agent_startup_failure", "engine_driver_failure", "safeoutputs_cli_error", "missing_terminal_safe_output", "invalid_safe_outputs"])("keeps %s distinct for failure issue deduplication", emptyOutputCause => {
      const categories = buildFailureMatchCategories({ agentConclusion: "failure", hasReportIncomplete: true, emptyOutputCause });
      expect(categories).toContain(emptyOutputCause);
      expect(categories).not.toContain("agent_failure");
    });

    it("does not use arbitrary agent text as a failure category", () => {
      expect(buildFailureMatchCategories({ hasReportIncomplete: true, emptyOutputCause: "untrusted reason" })).toEqual(["report_incomplete"]);
    });

    it("does not add agent_failure when a specific category already exists", () => {
      const categories = buildFailureMatchCategories({
        agentConclusion: "failure",
        isTimedOut: false,
        hasReportIncomplete: true,
      });
      expect(categories).toContain("report_incomplete");
      expect(categories).not.toContain("agent_failure");
    });

    it("returns sorted categories", () => {
      const categories = buildFailureMatchCategories({
        hasMissingSafeOutputs: true,
        isTimedOut: true,
        hasReportIncomplete: true,
      });
      // Should be sorted alphabetically
      for (let i = 1; i < categories.length; i++) {
        expect(categories[i] >= categories[i - 1]).toBe(true);
      }
    });

    it("returns copilot_org_billing_error category instead of the agent_failure fallback", () => {
      const categories = buildFailureMatchCategories({
        agentConclusion: "failure",
        isTimedOut: false,
        copilotOrgBillingError: true,
      });
      expect(categories).toContain("copilot_org_billing_error");
      expect(categories).not.toContain("agent_failure");
    });

    it("returns http_400_response_error category", () => {
      const categories = buildFailureMatchCategories({
        http400ResponseError: true,
      });
      expect(categories).toContain("http_400_response_error");
    });

    it("returns daily_ai_credits_unknown category for guardrail accounting errors", () => {
      const categories = buildFailureMatchCategories({
        hasDailyAICGuardrailError: true,
      });
      expect(categories).toContain("daily_ai_credits_unknown");
    });

    it("returns awf_firewall_startup_failed category when isAWFFirewallStartupFailed is true", () => {
      const categories = buildFailureMatchCategories({
        agentConclusion: "failure",
        isTimedOut: false,
        isAWFFirewallStartupFailed: true,
      });
      expect(categories).toContain("awf_firewall_startup_failed");
      expect(categories).not.toContain("agent_failure");
    });

    it("does not return awf_firewall_startup_failed category when isAWFFirewallStartupFailed is false", () => {
      const categories = buildFailureMatchCategories({
        agentConclusion: "failure",
        isTimedOut: false,
        isAWFFirewallStartupFailed: false,
      });
      expect(categories).not.toContain("awf_firewall_startup_failed");
    });

    it("returns missing_model_pricing category when missingModelPricingError is true", () => {
      const categories = buildFailureMatchCategories({
        missingModelPricingError: true,
      });
      expect(categories).toContain("missing_model_pricing");
    });

    it("returns shell_expansion_guard_rejected category when shellExpansionGuardRejected is true", () => {
      const categories = buildFailureMatchCategories({
        agentConclusion: "failure",
        shellExpansionGuardRejected: true,
      });
      expect(categories).toContain("shell_expansion_guard_rejected");
      expect(categories).not.toContain("agent_failure");
    });

    it("does not return missing_model_pricing category when missingModelPricingError is false", () => {
      const categories = buildFailureMatchCategories({
        agentConclusion: "failure",
        missingModelPricingError: false,
      });
      expect(categories).not.toContain("missing_model_pricing");
    });

    it("returns engine_rate_limit_429 category when hasEngineRateLimit429 is true", () => {
      const categories = buildFailureMatchCategories({
        agentConclusion: "failure",
        hasEngineRateLimit429: true,
      });
      expect(categories).toContain("engine_rate_limit_429");
      expect(categories).not.toContain("agent_failure");
    });

    it("does not return engine_rate_limit_429 category when hasEngineRateLimit429 is false", () => {
      const categories = buildFailureMatchCategories({
        agentConclusion: "failure",
        hasEngineRateLimit429: false,
      });
      expect(categories).not.toContain("engine_rate_limit_429");
    });
  });

  describe("failure categories filter behavior", () => {
    const fs = require("fs");
    const path = require("path");
    const os = require("os");

    /** @type {string} */
    let tmpDir;
    /** @type {string} */
    let promptsDir;

    const setupGithubMock = () => {
      const createIssueMock = vi.fn(async () => ({
        data: { number: 101, html_url: "https://github.com/owner/repo/issues/101", node_id: "I_101" },
      }));

      global.github = {
        rest: {
          search: {
            issuesAndPullRequests: vi.fn(async ({ q }) => {
              if (q.includes("is:pr")) {
                return { data: { total_count: 0, items: [] } };
              }
              return { data: { total_count: 0, items: [] } };
            }),
          },
          issues: {
            create: createIssueMock,
            createComment: vi.fn(),
            getLabel: vi.fn(),
            addLabels: vi.fn(),
          },
          pulls: { get: vi.fn() },
        },
        graphql: vi.fn(),
      };

      return { createIssueMock };
    };

    beforeEach(() => {
      tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), "aw-failure-filter-"));
      promptsDir = path.join(tmpDir, "gh-aw", "prompts");
      fs.mkdirSync(promptsDir, { recursive: true });
      fs.writeFileSync(path.join(promptsDir, "agent_failure_comment.md"), "COMMENT TEMPLATE CONTENT");
      fs.writeFileSync(path.join(promptsDir, "agent_failure_issue.md"), "ISSUE TEMPLATE CONTENT");
      fs.writeFileSync(path.join(promptsDir, "daily_cap_rollup_issue.md"), "Daily cap rollup issue body cap={cap} window={window_hours}");
      fs.writeFileSync(path.join(promptsDir, "daily_cap_rollup_comment.md"), "Failure suppressed workflow={workflow_name} run={run_url} categories={summary} cap={cap} window={window_hours}h");
      fs.writeFileSync(path.join(promptsDir, "optimize_token_consumption_context.md"), "OPTIMIZE CONTEXT guardrail={guardrail_name} run={run_url}");

      process.env.RUNNER_TEMP = tmpDir;
      process.env.GH_AW_WORKFLOW_NAME = "Test Workflow";
      process.env.GH_AW_WORKFLOW_ID = "test-workflow";
      process.env.GH_AW_RUN_URL = "https://github.com/owner/repo/actions/runs/123456";
      process.env.GH_AW_AGENT_CONCLUSION = "failure";
      process.env.GITHUB_HEAD_REF = "feature/test";
      process.env.GITHUB_WORKSPACE = tmpDir;
    });

    afterEach(() => {
      delete process.env.RUNNER_TEMP;
      delete process.env.GH_AW_WORKFLOW_NAME;
      delete process.env.GH_AW_WORKFLOW_ID;
      delete process.env.GH_AW_RUN_URL;
      delete process.env.GH_AW_AGENT_CONCLUSION;
      delete process.env.GITHUB_HEAD_REF;
      delete process.env.GITHUB_WORKSPACE;
      delete process.env.GH_AW_FAILURE_CATEGORIES_FILTER;
      delete process.env.GH_AW_FAILURE_EXCLUDED_CATEGORIES_FILTER;
      delete process.env.GH_AW_INFERENCE_ACCESS_ERROR;
      delete process.env.GH_AW_AGENT_OUTPUT;
      delete process.env.GH_AW_GROUP_REPORTS;

      if (tmpDir && fs.existsSync(tmpDir)) {
        fs.rmSync(tmpDir, { recursive: true, force: true });
      }
    });

    it("does not create a grouped parent when the only failure category is excluded", async () => {
      const { createIssueMock } = setupGithubMock();
      process.env.GH_AW_AGENT_CONCLUSION = "success";
      process.env.GH_AW_AGENT_OUTPUT = path.join(tmpDir, "agent_output.json");
      process.env.GH_AW_GROUP_REPORTS = "true";
      process.env.GH_AW_FAILURE_EXCLUDED_CATEGORIES_FILTER = JSON.stringify(["missing_data"]);
      fs.writeFileSync(process.env.GH_AW_AGENT_OUTPUT, JSON.stringify({ items: [{ type: "missing_data", reason: "required input unavailable" }] }));

      await main();

      expect(createIssueMock).not.toHaveBeenCalled();
      expect(global.core.info).not.toHaveBeenCalledWith(expect.stringContaining('Searching for parent issue: "[aw] Failed runs"'));
      expect(global.core.info).toHaveBeenCalledWith("Agent emitted 1 missing_data message(s) - activating failure handling");
      expect(global.core.info).toHaveBeenCalledWith(expect.stringContaining("Skipping failure issue creation: failure categories match exclude filter. Categories: [missing_data]"));
    });

    it.each([
      { restored: false, required: false },
      { restored: false, required: true },
      { restored: true, required: true },
    ])("preserves required-input reporting for cache restored=$restored required=$required", async ({ restored, required }) => {
      const { createIssueMock } = setupGithubMock();
      vi.stubEnv("GH_AW_CACHE_MEMORY_ENABLED", "true");
      vi.stubEnv("GH_AW_CACHE_MEMORY_RESTORE_0_MATCHED_KEY", restored ? "memory-default-previous-run" : "");
      process.env.GH_AW_AGENT_CONCLUSION = "success";
      process.env.GH_AW_AGENT_OUTPUT = path.join(tmpDir, "agent_output.json");
      process.env.GH_AW_FAILURE_EXCLUDED_CATEGORIES_FILTER = JSON.stringify(["missing_data", "cache_miss_misconfiguration"]);
      fs.writeFileSync(
        process.env.GH_AW_AGENT_OUTPUT,
        JSON.stringify({
          items: [
            ...(required ? [{ type: "report_missing_data", data_type: "cache_memory", reason: "cache_memory_miss", context: "Required input has no fallback" }] : []),
            { type: "noop", reason: required ? "Required input unavailable" : "Cold-start analysis completed; no new candidates" },
          ],
        })
      );
      try {
        await main();
        const activation = "Agent emitted 1 missing_data message(s) - activating failure handling";
        if (required) {
          expect(global.core.info).toHaveBeenCalledWith(activation);
        } else {
          expect(global.core.info).not.toHaveBeenCalledWith(activation);
        }
        expect(createIssueMock).not.toHaveBeenCalled();
      } finally {
        vi.unstubAllEnvs();
      }
    });

    it.each([
      {
        name: "include-only filter creates issue when category matches",
        includeFilter: ["agent_failure"],
        excludeFilter: null,
        extraEnv: {},
        shouldCreateIssue: true,
      },
      {
        name: "include-only filter skips issue when category does not match",
        includeFilter: ["missing_safe_outputs"],
        excludeFilter: null,
        extraEnv: {},
        shouldCreateIssue: false,
      },
      {
        name: "include-only filter skips infra-classified failures when only agent_failure is included",
        includeFilter: ["agent_failure"],
        excludeFilter: null,
        extraEnv: { GH_AW_INFERENCE_ACCESS_ERROR: "true" },
        shouldCreateIssue: false,
      },
      {
        name: "exclude-only filter skips issue when category is excluded",
        includeFilter: null,
        excludeFilter: ["agent_failure"],
        extraEnv: {},
        shouldCreateIssue: false,
      },
      {
        name: "mixed include+exclude filter skips issue when excluded category is present",
        includeFilter: ["agent_failure"],
        excludeFilter: ["agent_failure"],
        extraEnv: {},
        shouldCreateIssue: false,
      },
    ])("$name", async ({ includeFilter, excludeFilter, extraEnv, shouldCreateIssue }) => {
      const { createIssueMock } = setupGithubMock();
      if (includeFilter) {
        process.env.GH_AW_FAILURE_CATEGORIES_FILTER = JSON.stringify(includeFilter);
      }
      if (excludeFilter) {
        process.env.GH_AW_FAILURE_EXCLUDED_CATEGORIES_FILTER = JSON.stringify(excludeFilter);
      }
      for (const [key, value] of Object.entries(extraEnv || {})) {
        process.env[key] = value;
      }

      await main();

      if (shouldCreateIssue) {
        expect(createIssueMock).toHaveBeenCalledOnce();
      } else {
        expect(createIssueMock).not.toHaveBeenCalled();
      }
    });
  });
});
