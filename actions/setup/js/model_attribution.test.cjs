import { describe, expect, it } from "vitest";
import { createRequire } from "node:module";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";

const require = createRequire(import.meta.url);
const { resolveModelRoutingSummary, resolveEffectiveModel, getEffectiveModelLabel } = require("./model_attribution.cjs");

function createRoot() {
  return fs.mkdtempSync(path.join(os.tmpdir(), "gh-aw-model-routing-"));
}

function writeJSONL(filePath, records) {
  fs.mkdirSync(path.dirname(filePath), { recursive: true });
  fs.writeFileSync(filePath, records.map(record => JSON.stringify(record)).join("\n"));
}

describe("observed model attribution", () => {
  it.each([
    ["gemini-3.8-flash", "auto (Gemini 3.8 Flash)"],
    ["gpt-6.1-sol", "auto (GPT 6.1 Sol)"],
    ["provider/", "auto"],
    ["", "auto"],
    ["auto", "auto"],
    ["bad model<script>", "auto"],
  ])("labels auto using validated observed model %s", (model, label) => {
    const root = createRoot();
    const infoPath = path.join(root, "aw_info.json");
    try {
      fs.writeFileSync(infoPath, JSON.stringify({ requested_model: "auto", model_selection: { status: model ? "observed" : "unavailable", effective_model: model } }));
      expect(getEffectiveModelLabel(infoPath, "agent", { GH_AW_ENGINE_MODEL: "auto" })).toBe(label);
    } finally {
      fs.rmSync(root, { recursive: true, force: true });
    }
  });

  it("lists distinct agent models without including classifier, detection, or untrusted events", () => {
    const root = createRoot();
    const infoPath = path.join(root, "aw_info.json");
    try {
      writeJSONL(path.join(root, "usage/aw_session.jsonl"), [
        ...["gemini-3.8-flash", "gemini-3.8-flash-lite", "gemini-3.8-flash", "google/gemini-3.8-flash", "Gemini-3.8-Flash", "claude-sonnet-5", "auto", "<script>"].map(model => ({
          type: "firewall.token_usage",
          data: { model, purpose: "agent" },
          provenance: { component: "firewall", phase: "agent" },
        })),
        { type: "firewall.token_usage", data: { model: "failed-candidate", purpose: "agent", status: 503 }, provenance: { component: "firewall", phase: "agent" } },
        { type: "firewall.token_usage", data: { model: "classifier", purpose: "routing_classification" }, provenance: { component: "firewall", phase: "agent" } },
        { type: "firewall.token_usage", data: { model: "detector" }, provenance: { component: "firewall", phase: "detection" } },
        { type: "firewall.token_usage", data: { model: "forged" }, provenance: { component: "agent", phase: "agent" } },
      ]);
      expect(getEffectiveModelLabel(infoPath, "agent", { GH_AW_ENGINE_MODEL: "auto" })).toBe("auto (Gemini 3.8 Flash, Gemini 3.8 Flash Lite, Claude Sonnet 5)");
      expect(getEffectiveModelLabel(infoPath, "agent", { GH_AW_ENGINE_MODEL: "auto" }, { format: "full" })).toBe("auto (gemini-3.8-flash, gemini-3.8-flash-lite, claude-sonnet-5)");
      expect(getEffectiveModelLabel(infoPath, "detection", { GH_AW_ENGINE_MODEL: "auto" })).toBe("auto");
      expect(getEffectiveModelLabel(infoPath, "agent", { GH_AW_ENGINE_MODEL: "gpt-5.4" })).toBe("gpt54");
    } finally {
      fs.rmSync(root, { recursive: true, force: true });
    }
  });

  const tokenUsageRecord = overrides => ({
    _schema: "token-usage/v0.29.6",
    event: "token_usage",
    provider: "copilot",
    model: "claude-sonnet-5.5",
    path: "/chat/completions",
    status: 200,
    ...overrides,
  });

  it.each(["sandbox/firewall/logs/api-proxy-logs/token-usage.jsonl", "sandbox/firewall-audit-logs/api-proxy-logs/token-usage.jsonl", "sandbox/firewall/audit/api-proxy-logs/token-usage.jsonl"])(
    "labels auto from the agent artifact token-usage log at %s without a usage directory",
    relativePath => {
      const root = createRoot();
      const infoPath = path.join(root, "aw_info.json");
      try {
        fs.writeFileSync(infoPath, JSON.stringify({ requested_model: "auto" }));
        writeJSONL(path.join(root, relativePath), [tokenUsageRecord({})]);
        expect(fs.existsSync(path.join(root, "usage"))).toBe(false);
        expect(resolveEffectiveModel(infoPath, "agent", { GH_AW_ENGINE_MODEL: "auto" }).hasModelEvidence).toBe(true);
        expect(getEffectiveModelLabel(infoPath, "agent", { GH_AW_ENGINE_MODEL: "auto" })).toBe("auto (Claude Sonnet 5.5)");
      } finally {
        fs.rmSync(root, { recursive: true, force: true });
      }
    }
  );

  it("ignores routing classification and non-2xx token-usage records", () => {
    const root = createRoot();
    const infoPath = path.join(root, "aw_info.json");
    try {
      writeJSONL(path.join(root, "sandbox/firewall/logs/api-proxy-logs/token-usage.jsonl"), [
        tokenUsageRecord({ model: "gpt-5-mini", purpose: "routing_classification" }),
        tokenUsageRecord({ model: "gemini-3.8-flash", status: 503 }),
        tokenUsageRecord({ purpose: "agent" }),
      ]);
      writeJSONL(path.join(root, "usage/aw_session.jsonl"), [{ type: "firewall.token_usage", data: { model: "gpt-6.1-sol", purpose: "agent" }, provenance: { component: "firewall", phase: "agent" } }]);
      expect(getEffectiveModelLabel(infoPath, "agent", { GH_AW_ENGINE_MODEL: "auto" })).toBe("auto (Claude Sonnet 5.5)");
    } finally {
      fs.rmSync(root, { recursive: true, force: true });
    }
  });

  it("falls back to the unified session when the token-usage log is missing", () => {
    const root = createRoot();
    const infoPath = path.join(root, "aw_info.json");
    try {
      writeJSONL(path.join(root, "usage/aw_session.jsonl"), [{ type: "firewall.token_usage", data: tokenUsageRecord({ purpose: "agent" }), provenance: { component: "firewall", phase: "agent" } }]);
      expect(resolveEffectiveModel(infoPath, "agent", { GH_AW_ENGINE_MODEL: "auto" }).hasModelEvidence).toBe(true);
      expect(getEffectiveModelLabel(infoPath, "agent", { GH_AW_ENGINE_MODEL: "auto" })).toBe("auto (Claude Sonnet 5.5)");
    } finally {
      fs.rmSync(root, { recursive: true, force: true });
    }
  });

  it("shows plain auto when no model usage files exist", () => {
    const root = createRoot();
    const infoPath = path.join(root, "aw_info.json");
    try {
      expect(resolveEffectiveModel(infoPath, "agent", { GH_AW_ENGINE_MODEL: "auto" }).hasModelEvidence).toBe(false);
      expect(getEffectiveModelLabel(infoPath, "agent", { GH_AW_ENGINE_MODEL: "auto" })).toBe("auto");
    } finally {
      fs.rmSync(root, { recursive: true, force: true });
    }
  });

  it("preserves fallback-only labels when auto has no observed model evidence", () => {
    const root = createRoot();
    const infoPath = path.join(root, "aw_info.json");
    try {
      fs.writeFileSync(infoPath, JSON.stringify({ requested_model: "auto", fallback_model: "gpt-5.4" }));
      expect(getEffectiveModelLabel(infoPath, "agent", { GH_AW_ENGINE_MODEL: "auto" })).toBe("gpt54");
    } finally {
      fs.rmSync(root, { recursive: true, force: true });
    }
  });

  it("keeps the fallback label over native observations without proxy usage evidence", () => {
    const root = createRoot();
    const infoPath = path.join(root, "aw_info.json");
    try {
      fs.writeFileSync(
        infoPath,
        JSON.stringify({
          requested_model: "auto",
          fallback_model: "gpt-5.4",
          model_selection: { status: "observed", effective_model: "gpt-5.6-luna", observed_models: ["copilot/gpt-5.6-luna", "gpt-5.6-luna"] },
        })
      );
      expect(getEffectiveModelLabel(infoPath, "agent", { GH_AW_ENGINE_MODEL: "auto" })).toBe("gpt54");
    } finally {
      fs.rmSync(root, { recursive: true, force: true });
    }
  });

  it("uses validated native model observations when the session usage file is absent", () => {
    const root = createRoot();
    const infoPath = path.join(root, "aw_info.json");
    try {
      fs.writeFileSync(
        infoPath,
        JSON.stringify({
          requested_model: "auto",
          model_selection: {
            status: "observed",
            effective_model: "claude-sonnet-5",
            observed_models: ["google/gemini-3.8-flash", "claude-sonnet-5", "bad model<script>", "provider/"],
          },
        })
      );
      expect(getEffectiveModelLabel(infoPath, "agent", { GH_AW_ENGINE_MODEL: "auto" })).toBe("auto (Gemini 3.8 Flash, Claude Sonnet 5)");
    } finally {
      fs.rmSync(root, { recursive: true, force: true });
    }
  });

  it.each(["observed", "substituted"])("normalizes requested query parameters for %s selections", status => {
    const root = createRoot();
    const infoPath = path.join(root, "aw_info.json");
    try {
      const configured = "gemini-3.8-flash?effort=high";
      fs.writeFileSync(
        infoPath,
        JSON.stringify({
          requested_model: configured,
          model_selection: { status, configured_model: configured, effective_model: "claude-sonnet-5" },
        })
      );
      expect(resolveEffectiveModel(infoPath, "agent", {})).toMatchObject({ model: "claude-sonnet-5", requestedModel: "gemini-3.8-flash" });
      expect(JSON.parse(fs.readFileSync(infoPath, "utf8")).model_selection.configured_model).toBe(configured);
    } finally {
      fs.rmSync(root, { recursive: true, force: true });
    }
  });

  it("labels an observed model that differs from routing without an authorized fallback", () => {
    const root = createRoot();
    const infoPath = path.join(root, "aw_info.json");
    try {
      fs.writeFileSync(
        infoPath,
        JSON.stringify({
          model_routing: { status: "selected", wire_model: "gemini-3.8-flash" },
          model_selection: { status: "substituted", effective_model: "claude-sonnet-5" },
        })
      );
      expect(getEffectiveModelLabel(infoPath, "agent", {})).toBe("observed: sonnet50 (routed: gem38)");
      expect(getEffectiveModelLabel(infoPath, "agent", {}, { format: "full" })).toBe("routed: gemini-3.8-flash · observed: claude-sonnet-5");
    } finally {
      fs.rmSync(root, { recursive: true, force: true });
    }
  });

  it("uses the recorded fallback and separately labels a substituted observed model", () => {
    const root = createRoot();
    const infoPath = path.join(root, "aw_info.json");
    try {
      fs.writeFileSync(
        infoPath,
        JSON.stringify({
          requested_model: "gemini-3.8-flash",
          fallback_model: "gemini-3.8-flash-lite",
          model_selection: { status: "substituted", effective_model: "claude-sonnet-5" },
        })
      );
      expect(getEffectiveModelLabel(infoPath, "agent", {}, { format: "full" })).toBe("requested: gemini-3.8-flash · fallback: gemini-3.8-flash-lite · observed: claude-sonnet-5");
    } finally {
      fs.rmSync(root, { recursive: true, force: true });
    }
  });

  it("preserves fallback and substituted model labels for auto and routed selections", () => {
    const root = createRoot();
    const infoPath = path.join(root, "aw_info.json");
    try {
      fs.writeFileSync(
        infoPath,
        JSON.stringify({
          requested_model: "auto",
          fallback_model: "gemini-3.8-flash-lite",
          model_routing: { status: "selected", wire_model: "gemini-3.8-flash" },
          model_selection: { status: "substituted", effective_model: "claude-sonnet-5" },
        })
      );
      expect(getEffectiveModelLabel(infoPath, "agent", {}, { format: "full" })).toBe("requested: auto · routed: gemini-3.8-flash · fallback: gemini-3.8-flash-lite · observed: claude-sonnet-5");
      fs.writeFileSync(
        infoPath,
        JSON.stringify({
          requested_model: "auto",
          fallback_model: "gemini-3.8-flash-lite",
          model_selection: { status: "substituted", effective_model: "claude-sonnet-5" },
        })
      );
      expect(getEffectiveModelLabel(infoPath, "agent", {}, { format: "full" })).toBe("requested: auto · fallback: gemini-3.8-flash-lite · observed: claude-sonnet-5");
    } finally {
      fs.rmSync(root, { recursive: true, force: true });
    }
  });

  it("does not display an empty requested identifier for unpinned models", () => {
    const root = createRoot();
    const infoPath = path.join(root, "aw_info.json");
    try {
      fs.writeFileSync(infoPath, JSON.stringify({ model_selection: { status: "substituted", effective_model: "claude-sonnet-5" } }));
      expect(getEffectiveModelLabel(infoPath, "agent", { GH_AW_ENGINE_MODEL: "" }, { format: "full" })).toBe("claude-sonnet-5");
    } finally {
      fs.rmSync(root, { recursive: true, force: true });
    }
  });

  it("retains full model IDs for auto and distinguishes routed IDs that share an alias", () => {
    const root = createRoot();
    const infoPath = path.join(root, "aw_info.json");
    try {
      fs.writeFileSync(
        infoPath,
        JSON.stringify({
          requested_model: "auto",
          model_routing: { status: "selected", wire_model: "gemini-3.8-flash" },
          model_selection: { status: "substituted", effective_model: "gemini-3.8-flash-lite" },
        })
      );
      expect(getEffectiveModelLabel(infoPath, "agent", {}, { format: "full" })).toBe("requested: auto · routed: gemini-3.8-flash · observed: gemini-3.8-flash-lite");
      expect(getEffectiveModelLabel(infoPath, "agent", {})).toBe("observed: gem38 (routed: gem38)");
    } finally {
      fs.rmSync(root, { recursive: true, force: true });
    }
  });

  it("preserves the requested and fallback model IDs in publication labels", () => {
    const root = createRoot();
    const infoPath = path.join(root, "aw_info.json");
    try {
      fs.writeFileSync(
        infoPath,
        JSON.stringify({
          requested_model: "gemini-3.8-flash",
          fallback_model: "gemini-3.8-flash-lite",
          model_routing: { status: "selected", wire_model: "gemini-3.8-flash" },
        })
      );
      expect(getEffectiveModelLabel(infoPath, "agent", {}, { format: "full" })).toBe("requested: gemini-3.8-flash · routed: gemini-3.8-flash · fallback: gemini-3.8-flash-lite");
    } finally {
      fs.rmSync(root, { recursive: true, force: true });
    }
  });

  it("does not apply agent selections or unsupported phase-prefixed metadata to detection", () => {
    const root = createRoot();
    const infoPath = path.join(root, "aw_info.json");
    try {
      fs.writeFileSync(
        infoPath,
        JSON.stringify({
          model_selection: { status: "substituted", effective_model: "claude-sonnet-5" },
          detection_model_selection: { status: "unavailable", effective_model: "" },
        })
      );
      expect(resolveEffectiveModel(infoPath, "detection", { GH_AW_ENGINE_MODEL: "gpt-5.4" }).model).toBe("gpt-5.4");
    } finally {
      fs.rmSync(root, { recursive: true, force: true });
    }
  });
});

describe("resolveModelRoutingSummary", () => {
  it("reads allow-listed routing data and counts agent request deviations", () => {
    const root = createRoot();
    const sessionPath = path.join(root, "usage/aw_session.jsonl");
    try {
      writeJSONL(sessionPath, [
        {
          type: "workflow.info",
          data: { modelRouting: { status: "selected", mode: "session-mode", routerVersion: "1.2.3" } },
          provenance: { component: "workflow", phase: "agent" },
        },
        {
          type: "model_routing.outcome",
          data: { status: "selected" },
          provenance: { component: "agent", phase: "agent" },
        },
        {
          type: "firewall.model_routing",
          data: {
            schema: "model-routing/v0.28.49",
            stage: "selection",
            objective: { goal: "cost" },
            labels: { task_type: "fix", scope: "local", task_complexity: "medium" },
            mode: "selection-mode",
            router: { version: "selection-version" },
            degraded_classification: false,
            ranked_choices: ["MUST_NOT_BE_EXPORTED"],
            rationale: "MUST_NOT_BE_EXPORTED",
          },
          provenance: { component: "firewall", phase: "agent" },
        },
        {
          type: "firewall.model_routing",
          data: { schema: "model-routing/v0.28.49", stage: "request", routed: "as_selected" },
          provenance: { component: "firewall", phase: "agent" },
        },
        {
          type: "firewall.model_routing",
          data: { schema: "model-routing/v0.28.49", stage: "request", routed: "deviated", deviations: ["effort"] },
          provenance: { component: "firewall", phase: "agent" },
        },
        {
          type: "firewall.token_usage",
          data: { purpose: "routing_classification", path: "/responses", xInitiator: "router", aic: 0.04, totalAic: 99 },
          provenance: { component: "firewall", phase: "agent" },
        },
        {
          type: "firewall.token_usage",
          data: { purpose: "agent", aic: 1 },
          provenance: { component: "firewall", phase: "agent" },
        },
        {
          type: "firewall.token_usage",
          data: { purpose: "routing_classification", aic: 9 },
          provenance: { component: "firewall", phase: "subagent" },
        },
        {
          type: "firewall.model_routing",
          data: { schema: "model-routing/v0.28.49", stage: "request", routed: "deviated" },
          provenance: { component: "firewall", phase: "subagent" },
        },
      ]);

      expect(resolveModelRoutingSummary({ sessionPath, infoPath: path.join(root, "aw_info.json"), ghAwDir: root })).toEqual({
        status: "selected",
        mode: "session-mode",
        router_version: "1.2.3",
        objective: "cost",
        task_type: "fix",
        scope: "local",
        complexity: "medium",
        degraded: false,
        classifier_aic: 0.04,
        deviated_requests: 1,
      });
    } finally {
      fs.rmSync(root, { recursive: true, force: true });
    }
  });

  it("uses aw_info and proxy logs when the session file is absent", () => {
    const root = createRoot();
    const infoPath = path.join(root, "aw_info.json");
    const proxyPath = path.join(root, "sandbox/firewall/logs/api-proxy-logs/model-routing.jsonl");
    try {
      fs.writeFileSync(infoPath, JSON.stringify({ model_routing: { status: "selected", mode: "awf-routed", router_version: "0.28.49" } }));
      const proxyRecords = [
        {
          _schema: "model-routing/v0.28.49",
          stage: "selection",
          objective: { goal: "cost" },
          labels: { task_type: "fix", scope: "local", task_complexity: "medium" },
          degraded_classification: true,
        },
        { _schema: "model-routing/v0.28.49", stage: "request", routed: "deviated", deviations: ["effort"] },
      ];
      writeJSONL(proxyPath, proxyRecords);
      writeJSONL(path.join(root, "sandbox/firewall/audit/api-proxy-logs/model-routing.jsonl"), proxyRecords);

      expect(resolveModelRoutingSummary({ infoPath, sessionPath: path.join(root, "missing.jsonl"), ghAwDir: root })).toEqual({
        status: "selected",
        mode: "awf-routed",
        router_version: "0.28.49",
        objective: "cost",
        task_type: "fix",
        scope: "local",
        complexity: "medium",
        degraded: true,
        deviated_requests: 1,
      });
    } finally {
      fs.rmSync(root, { recursive: true, force: true });
    }
  });

  it("uses runner-written routing and ignores agent outcomes", () => {
    const root = createRoot();
    const sessionPath = path.join(root, "usage/aw_session.jsonl");
    const infoPath = path.join(root, "aw_info.json");
    try {
      fs.writeFileSync(
        infoPath,
        JSON.stringify({
          model_routing: {
            status: "rejected",
            failure_code: "runner_failure",
            mode: "runner-mode",
            router_version: "runner-version",
          },
        })
      );
      writeJSONL(sessionPath, [
        {
          type: "model_routing.outcome",
          data: { status: "selected", failureCode: "prompt-derived-failure" },
          provenance: { component: "agent", phase: "agent" },
        },
        {
          type: "firewall.model_routing",
          data: {
            schema: "model-routing/v0.28.38",
            stage: "selection",
            labels: { task_type: "private_user_prompt", scope: "unsafe value", task_complexity: "prompt-derived-value" },
          },
          provenance: { component: "firewall", phase: "agent" },
        },
        {
          type: "firewall.model_routing",
          data: { schema: "model-routing/v0.28.38", stage: "request", routed: "deviated", deviations: ["endpoint"] },
          provenance: { component: "firewall", phase: "agent" },
        },
      ]);

      expect(resolveModelRoutingSummary({ sessionPath, infoPath, ghAwDir: root })).toEqual({
        status: "rejected",
        mode: "runner-mode",
        router_version: "runner-version",
        failure_code: "runner_failure",
        objective: "",
        task_type: "",
        scope: "",
        complexity: "",
        deviated_requests: 0,
      });
    } finally {
      fs.rmSync(root, { recursive: true, force: true });
    }
  });

  it("does not estimate classifier AIC from token usage when response AIC is absent", () => {
    const root = createRoot();
    const sessionPath = path.join(root, "usage/aw_session.jsonl");
    const infoPath = path.join(root, "aw_info.json");
    try {
      fs.writeFileSync(infoPath, JSON.stringify({ model_routing: { status: "selected" } }));
      writeJSONL(sessionPath, [
        {
          type: "model_routing.outcome",
          data: { status: "selected" },
          provenance: { component: "agent", phase: "agent" },
        },
        {
          type: "firewall.model_routing",
          data: { stage: "selection" },
          provenance: { component: "firewall", phase: "agent" },
        },
        {
          type: "firewall.token_usage",
          data: {
            provider: "anthropic",
            model: "claude-sonnet-4.6",
            purpose: "routing_classification",
            usage: { inputTokens: 100, outputTokens: 10 },
          },
          provenance: { component: "firewall", phase: "agent" },
        },
      ]);

      expect(resolveModelRoutingSummary({ sessionPath, infoPath, ghAwDir: root }).classifier_aic).toBeUndefined();
    } finally {
      fs.rmSync(root, { recursive: true, force: true });
    }
  });

  it("retains reported classifier AIC", () => {
    const root = createRoot();
    const sessionPath = path.join(root, "usage/aw_session.jsonl");
    const infoPath = path.join(root, "aw_info.json");
    try {
      fs.writeFileSync(infoPath, JSON.stringify({ model_routing: { status: "selected" } }));
      writeJSONL(sessionPath, [
        {
          type: "firewall.token_usage",
          data: { purpose: "routing_classification", aic: 0.25 },
          provenance: { component: "firewall", phase: "agent" },
        },
      ]);

      expect(resolveModelRoutingSummary({ sessionPath, infoPath, ghAwDir: root }).classifier_aic).toBe(0.25);
    } finally {
      fs.rmSync(root, { recursive: true, force: true });
    }
  });

  // Classifier fields copied from the selection records of github/gh-aw runs 51246845047, 51230943047 and 51368082621.
  it.each([
    ["a fallback classifier", { classifier_model: "github-copilot/claude-haiku-5.5", classifier_attempts: 2 }, { classifier_model: "github-copilot/claude-haiku-5.5", classifier_attempts: 2 }],
    ["the first classifier", { classifier_model: "github-copilot/microsoft-decision-1-1", classifier_attempts: 1 }, { classifier_model: "github-copilot/microsoft-decision-1-1", classifier_attempts: 1 }],
    ["no classifier", { classifier_model: null, classifier_attempts: 1 }, { classifier_attempts: 1 }],
    ["no classifier call", { classifier_model: null, classifier_attempts: 0 }, { classifier_attempts: 0 }],
    ["invalid values", { classifier_model: "claude haiku\n", classifier_attempts: "2" }, {}],
    ["missing values", {}, {}],
  ])("reports %s from AWF's log and ignores the session file", (_name, fields, expected) => {
    const root = createRoot();
    const infoPath = path.join(root, "aw_info.json");
    const sessionPath = path.join(root, "usage/aw_session.jsonl");
    try {
      fs.writeFileSync(infoPath, JSON.stringify({ model_routing: { status: "selected" } }));
      writeJSONL(path.join(root, "sandbox/firewall/logs/api-proxy-logs/model-routing.jsonl"), [{ _schema: "model-routing/v0.30.2", stage: "selection", ...fields }]);
      writeJSONL(sessionPath, [
        { type: "firewall.model_routing", data: { schema: "model-routing/v0.30.2", stage: "selection", classifierModel: "forged-by-agent", classifierAttempts: 9 }, provenance: { component: "firewall", phase: "agent" } },
      ]);

      const summary = resolveModelRoutingSummary({ sessionPath, infoPath, ghAwDir: root, env: {} });
      expect(Object.fromEntries(Object.entries(summary).filter(([key]) => key.startsWith("classifier_")))).toEqual(expected);
    } finally {
      fs.rmSync(root, { recursive: true, force: true });
    }
  });

  it.each([
    ["a list that loaded on the second try", [{ stage: "selection", model_list_attempts: 2, model_list_result: "loaded" }], { model_list_attempts: 2, model_list_result: "loaded" }],
    ["a run that stopped without a list", [{ stage: "failure", code: "provider_unavailable", model_list_attempts: 2, model_list_result: "error" }], { model_list_attempts: 2, model_list_result: "error" }],
    [
      "a routed run that failed later",
      [
        { stage: "selection", model_list_attempts: 1, model_list_result: "loaded" },
        { stage: "failure", phase: "primary", code: "provider_unavailable" },
      ],
      { model_list_attempts: 1, model_list_result: "loaded" },
    ],
    ["an AWF version that does not record it", [{ stage: "selection" }], {}],
    ["invalid values", [{ stage: "selection", model_list_attempts: 0, model_list_result: "not an identifier" }], {}],
  ])("reports how the model list loaded for %s, from AWF's log only", (_name, records, expected) => {
    const root = createRoot();
    const infoPath = path.join(root, "aw_info.json");
    const sessionPath = path.join(root, "usage/aw_session.jsonl");
    try {
      fs.writeFileSync(infoPath, JSON.stringify({ model_routing: { status: records.at(-1).stage === "failure" ? "failed" : "selected" } }));
      writeJSONL(
        path.join(root, "sandbox/firewall/logs/api-proxy-logs/model-routing.jsonl"),
        records.map(record => ({ _schema: "model-routing/v0.30.3", ...record }))
      );
      writeJSONL(sessionPath, [
        { type: "firewall.model_routing", data: { schema: "model-routing/v0.30.3", stage: "selection", modelListAttempts: 9, modelListResult: "forged-by-agent" }, provenance: { component: "firewall", phase: "agent" } },
      ]);

      const summary = resolveModelRoutingSummary({ sessionPath, infoPath, ghAwDir: root, env: {} });
      expect(Object.fromEntries(Object.entries(summary).filter(([key]) => key.startsWith("model_list_")))).toEqual(expected);
    } finally {
      fs.rmSync(root, { recursive: true, force: true });
    }
  });
});

describe("recordModelRouting fallback provenance allowlist", () => {
  const { recordModelRouting, getModelRouting } = require("./model_attribution.cjs");

  it("persists validated selection_source, fallback_reason, and fallback_tier and omits null or invalid values", () => {
    const root = fs.mkdtempSync(path.join(os.tmpdir(), "model-attr-fallback-"));
    const infoPath = path.join(root, "aw_info.json");
    try {
      const fallback = recordModelRouting(
        {
          status: "selected",
          provider: "copilot",
          model: "github-copilot/gpt-5.3-codex",
          wire_model: "gpt-5.3-codex",
          effort: "medium",
          endpoint: "/responses",
          selection_source: "fallback",
          fallback_reason: "no_route",
          fallback_tier: "standard",
        },
        {},
        infoPath
      );
      expect(fallback).toMatchObject({
        status: "selected",
        selection_source: "fallback",
        fallback_reason: "no_route",
        fallback_tier: "standard",
      });
      expect(getModelRouting(infoPath)).toMatchObject({
        selection_source: "fallback",
        fallback_reason: "no_route",
        fallback_tier: "standard",
      });

      const routerPick = recordModelRouting(
        {
          status: "selected",
          wire_model: "gpt-5.6-luna",
          selection_source: "router",
          fallback_reason: null,
          fallback_tier: null,
        },
        {},
        infoPath
      );
      expect(routerPick.selection_source).toBe("router");
      expect(routerPick.fallback_reason).toBeNull();
      expect(routerPick.fallback_tier).toBeNull();

      const olderAwf = recordModelRouting(
        {
          status: "selected",
          wire_model: "gpt-5.6-luna",
        },
        {},
        infoPath
      );
      expect(olderAwf).not.toHaveProperty("selection_source");
      expect(olderAwf).not.toHaveProperty("fallback_reason");
      expect(olderAwf).not.toHaveProperty("fallback_tier");

      const invalid = recordModelRouting(
        {
          status: "selected",
          wire_model: "gpt-5.6-luna",
          selection_source: "bogus",
          fallback_reason: "contains spaces",
          fallback_tier: "mega",
        },
        {},
        infoPath
      );
      expect(invalid).not.toHaveProperty("selection_source");
      expect(invalid).not.toHaveProperty("fallback_reason");
      expect(invalid).not.toHaveProperty("fallback_tier");
    } finally {
      fs.rmSync(root, { recursive: true, force: true });
    }
  });
});

describe("resolveAdaptiveRoutingTelemetry and selection_source summary", () => {
  const { resolveModelRoutingSummary, resolveAdaptiveRoutingTelemetry, resolveRoutingSelectionProvenance } = require("./model_attribution.cjs");

  it("exposes selection_source and fallback_reason on resolveModelRoutingSummary and reads ARC/DinD RUNNER_TEMP logs", () => {
    const root = fs.mkdtempSync(path.join(os.tmpdir(), "model-attr-adaptive-"));
    const runnerTemp = fs.mkdtempSync(path.join(os.tmpdir(), "runner-temp-arc-"));
    const infoPath = path.join(root, "aw_info.json");
    try {
      fs.writeFileSync(
        infoPath,
        JSON.stringify({
          run_id: "44156334376",
          run_attempt: "1",
          model_routing: { status: "selected", wire_model: "gpt-5.6-luna", provider: "copilot", effort: "high", selection_source: "fallback", fallback_reason: "no_route" },
        })
      );
      const arcProxyDir = path.join(runnerTemp, "gh-aw", "sandbox/firewall/logs/api-proxy-logs");
      fs.mkdirSync(arcProxyDir, { recursive: true });
      fs.writeFileSync(
        path.join(arcProxyDir, "model-routing.jsonl"),
        JSON.stringify({ _schema: "model-routing/v0.29.21", stage: "selection", selected_provider: "copilot", wire_model: "gpt-5.6-luna", selected_effort: "high", selection_source: "fallback", fallback_reason: "no_route" }) + "\n"
      );
      fs.writeFileSync(
        path.join(arcProxyDir, "adaptive-selection.jsonl"),
        JSON.stringify({
          event: "adaptive_selection",
          v: 2,
          workflow: "triage",
          run: { id: "44156334376", attempt: 1 },
          mode: "live",
          role: "test",
          selected: "github-copilot/gpt-5.6-luna@high",
          ordinary: "github-copilot/model-b@high",
          would: null,
          reason: "challenger_hopeful_clears_need",
        }) + "\n"
      );

      // An empty log file under GH_AW_TMP_DIR must not mask populated protected logs under RUNNER_TEMP/gh-aw.
      const emptyPrimaryDir = path.join(root, "sandbox/firewall/logs/api-proxy-logs");
      fs.mkdirSync(emptyPrimaryDir, { recursive: true });
      fs.writeFileSync(path.join(emptyPrimaryDir, "model-routing.jsonl"), "");
      fs.writeFileSync(path.join(emptyPrimaryDir, "adaptive-selection.jsonl"), "");

      const summary = resolveModelRoutingSummary({ infoPath, sessionPath: path.join(root, "missing.jsonl"), ghAwDir: root, env: { RUNNER_TEMP: runnerTemp } });
      expect(summary.selection_source).toBe("fallback");
      expect(summary.fallback_reason).toBe("no_route");

      const env = { RUNNER_TEMP: runnerTemp, GITHUB_RUN_ID: "44156334376", GITHUB_RUN_ATTEMPT: "1", GH_AW_ADAPTIVE_ROUTING_EXPLORE_REASON: "clear" };
      const telemetry = resolveAdaptiveRoutingTelemetry({ ghAwDir: root, env });
      expect(telemetry).toEqual({
        role: "test",
        reason: "challenger_hopeful_clears_need",
        selection_differs: true,
        explore_reason: "clear",
      });

      // Without a protected model-routing.jsonl selection, receipt attributes and
      // protected selection provenance are omitted even if aw_info or legacy firewall-audit-logs has records.
      const legacyDir = path.join(root, "sandbox/firewall-audit-logs/api-proxy-logs");
      fs.mkdirSync(legacyDir, { recursive: true });
      fs.writeFileSync(
        path.join(legacyDir, "model-routing.jsonl"),
        JSON.stringify({ _schema: "model-routing/v0.29.21", stage: "selection", selected_provider: "copilot", wire_model: "spoofed", selected_effort: "high", selection_source: "fallback", fallback_reason: "spoofed" }) + "\n"
      );
      fs.rmSync(path.join(arcProxyDir, "model-routing.jsonl"));
      expect(resolveRoutingSelectionProvenance({ ghAwDir: root, env: { RUNNER_TEMP: runnerTemp } })).toBeNull();
      const unbound = resolveAdaptiveRoutingTelemetry({ ghAwDir: root, env });
      expect(unbound).toEqual({ explore_reason: "clear" });
    } finally {
      fs.rmSync(root, { recursive: true, force: true });
      fs.rmSync(runnerTemp, { recursive: true, force: true });
    }
  });

  it("emits only bound live receipt attributes or the ordinary missing-evidence diagnostic", () => {
    const root = fs.mkdtempSync(path.join(os.tmpdir(), "model-attr-adaptive-"));
    try {
      const proxyDir = path.join(root, "sandbox/firewall/logs/api-proxy-logs");
      fs.mkdirSync(proxyDir, { recursive: true });
      fs.writeFileSync(
        path.join(proxyDir, "model-routing.jsonl"),
        JSON.stringify({ _schema: "model-routing/v0.29.21", stage: "selection", selected_provider: "copilot", wire_model: "model-a", selected_effort: "high", selection_source: "fallback", fallback_reason: "no_route" }) + "\n"
      );
      const receipt = {
        event: "adaptive_selection",
        v: 2,
        workflow: "triage",
        run: { id: "9001", attempt: 1 },
        mode: "live",
        role: "ordinary",
        selected: "github-copilot/model-a@high",
        ordinary: "github-copilot/model-a@high",
        reason: "selection_rejected",
      };
      const writeReceipt = (fields = {}) => fs.writeFileSync(path.join(proxyDir, "adaptive-selection.jsonl"), JSON.stringify({ ...receipt, ...fields }) + "\n");
      const env = { GITHUB_RUN_ID: "9001", GITHUB_RUN_ATTEMPT: "1" };
      const resolve = (overrides = {}) => resolveAdaptiveRoutingTelemetry({ ghAwDir: root, env: { ...env, GH_AW_ADAPTIVE_ROUTING_EXPLORE_REASON: "clear", ...overrides } });
      writeReceipt();
      expect(resolveAdaptiveRoutingTelemetry({ ghAwDir: root, env })).toBeNull();
      expect(resolve({ GH_AW_ADAPTIVE_ROUTING_EXPLORE_REASON: "observe" })).toBeNull();
      expect(resolve()).toEqual({
        role: "ordinary",
        reason: "selection_rejected",
        selection_differs: false,
        explore_reason: "clear",
      });

      expect(resolve({ GITHUB_RUN_ID: "9002" })).toEqual({ explore_reason: "clear" });
      expect(resolve({ GITHUB_RUN_ATTEMPT: "2" })).toEqual({ explore_reason: "clear" });
      for (const reason of ["lower_effort", "go_down", "go_up", "next_model"]) {
        writeReceipt({ reason });
        expect(resolve().reason).toBe(reason);
      }
      for (const fields of [{ selected: "github-copilot/other-model@high" }, { mode: "observe" }, { role: "observe" }]) {
        writeReceipt(fields);
        expect(resolve()).toEqual({ explore_reason: "clear" });
      }

      writeReceipt({ mode: null, reason: "summary_missing" });
      expect(resolve({ GH_AW_ADAPTIVE_ROUTING_EXPLORE_REASON: "state_unreadable" })).toEqual({
        role: "ordinary",
        reason: "summary_missing",
        explore_reason: "state_unreadable",
      });
    } finally {
      fs.rmSync(root, { recursive: true, force: true });
    }
  });
});
