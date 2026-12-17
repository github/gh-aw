import { afterEach, expect, it, vi } from "vitest";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";

const { selectDeclarativeModelFromAWF } = require("./awf_model_routing.cjs");
const roots = [];
afterEach(() => roots.splice(0).forEach(root => fs.rmSync(root, { recursive: true, force: true })));

function detector(engine, payload) {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), "declarative-detector-"));
  roots.push(root);
  const recordPath = path.join(root, "agent/model-resolution.json");
  fs.mkdirSync(path.dirname(recordPath));
  const original = '[{"engine":"claude","role":"main","provider":"anthropic","resolved_model":"main-model"}]\n';
  fs.writeFileSync(recordPath, original);
  const logger = vi.fn();
  const fetchImpl = vi.fn(async () => ({ ok: true, status: 200, json: async () => payload }));
  return {
    recordPath,
    original,
    logger,
    fetchImpl,
    options: {
      engine,
      configuredModel: "copilot/auto?effort=high",
      provider: "github",
      reflectData: { model_selector: { endpoint: "/select-model", method: "POST" } },
      env: { GH_AW_PHASE: "detection", GH_AW_MODEL_ROUTING: "0", AWF_REFLECT_ENABLED: "1", GH_AW_TMP_DIR: root },
      logger,
      fetchImpl,
    },
  };
}

const selected = {
  status: "selected",
  provider: "copilot",
  wire_model: "claude-sonnet-5.5",
  endpoint: "/chat/completions",
  effort: "high",
  tier: "standard",
  selection_source: "tier_fallback",
};

it.each(["aider", "opencode"])("resolves %s detection auto independently of main-agent provenance", async engine => {
  const fixture = detector(engine, selected);
  const result = await selectDeclarativeModelFromAWF(fixture.options);
  expect(result.status).toBe("selected");
  expect({ ...result.selection, status: result.status }).toEqual(selected);
  expect(result.mappedEffort).toBe("high");
  expect(fixture.fetchImpl).toHaveBeenCalledOnce();
  expect(JSON.parse(fixture.fetchImpl.mock.calls[0][1].body)).toEqual({
    provider: "copilot",
    endpoints: ["/chat/completions"],
    supported_efforts: ["none", "minimal", "low", "medium", "high", "xhigh", "max"],
    effort_override: "high",
  });
  expect(fixture.logger.mock.calls.flat().join("\n")).toContain("role=detection");
  expect(result.publish()).toBe(false);
  expect(fs.readFileSync(fixture.recordPath, "utf8")).toBe(fixture.original);
});

it.each(["aider", "opencode"])("rejects unavailable or incompatible %s detector selections", async engine => {
  for (const payload of [
    { status: "no_eligible_candidate", provider: "copilot" },
    { status: "catalog_unavailable", provider: "copilot" },
    { ...selected, provider: "anthropic" },
    { ...selected, endpoint: "/responses" },
    { ...selected, effort: "low" },
    { ...selected, wire_model: "" },
  ]) {
    const fixture = detector(engine, payload);
    await expect(selectDeclarativeModelFromAWF(fixture.options)).rejects.toThrow();
    expect(fixture.fetchImpl).toHaveBeenCalledOnce();
    expect(fs.readFileSync(fixture.recordPath, "utf8")).toBe(fixture.original);
  }
});

it.each(["aider", "opencode"])("preserves selector compatibility gates for %s detection", async engine => {
  const fixture = detector(engine, selected);
  for (const override of [
    { configuredModel: "copilot/claude-sonnet-5.5" },
    { configuredModel: "" },
    { configuredModel: "openai/auto" },
    { configuredModel: "openai/auto", provider: "openai" },
    { aliasMap: { auto: ["copilot/claude-sonnet-5.5"] } },
    { env: { ...fixture.options.env, GH_AW_MODEL_CATALOG: "false" } },
    { env: { ...fixture.options.env, AWF_REFLECT_ENABLED: "0" } },
    { env: { ...fixture.options.env, GH_AW_PHASE: "evals" } },
    { reflectData: {} },
  ]) {
    expect(await selectDeclarativeModelFromAWF({ ...fixture.options, ...override })).toEqual({ status: "skipped" });
  }
  expect(fixture.fetchImpl).not.toHaveBeenCalled();
  expect(fs.readFileSync(fixture.recordPath, "utf8")).toBe(fixture.original);
});
