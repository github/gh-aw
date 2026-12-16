import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";

const { preparePiSubagents } = await import("./pi_subagent_config.cjs");
const { prepareMarkdownFixtures } = await import("../../../scripts/markdown_metadata_test_adapter.cjs");
const reflectFixtures = await import("./fixtures/model_resolution_reflect.cjs");
let dir;
let frontmatter;
const catalog = ["github-copilot/claude-haiku-4.5", "github-copilot/gpt-5.6-luna", "anthropic/claude-haiku-4-5"];

beforeEach(() => {
  dir = fs.mkdtempSync(path.join(os.tmpdir(), "pi-subagents-"));
  fs.mkdirSync(path.join(dir, "agents"));
  fs.writeFileSync(path.join(dir, "agents/reader.md"), "Fixture");
  frontmatter = { description: "Read files", model: "claude-haiku-4.5", tools: ["read"] };
  vi.stubEnv("GH_AW_PI_MODEL_ALIASES", JSON.stringify({ small: ["copilot/*haiku*", "anthropic/*haiku*"], recursive: ["small"] }));
  vi.stubEnv("GH_AW_PI_COMMAND", path.join(dir, "pi"));
  vi.stubEnv("GH_AW_TMP_DIR", dir);
  fs.writeFileSync(path.join(dir, "pi"), "#!/bin/sh\nprintf '1.3.0\\n'\n", { mode: 0o700 });
});
afterEach(() => {
  vi.unstubAllEnvs();
  fs.rmSync(dir, { recursive: true, force: true });
});

const prepare = overrides => {
  const content = `---\n${JSON.stringify(frontmatter)}\n---\nRead the requested file.`;
  prepareMarkdownFixtures(content);
  fs.writeFileSync(path.join(dir, "agents/reader.md"), content);
  return preparePiSubagents({ agentDir: dir, sdk: {}, provider: "github-copilot", catalog, gateway: true, parentModel: "github-copilot/gpt-5.6-luna", ...overrides });
};

describe("Pi sub-agent model resolution", () => {
  it("derives name from the marker filename and qualifies bare models through the gateway", async () => {
    expect(await prepare()).toEqual([expect.objectContaining({ name: "reader", requested: "claude-haiku-4.5", model: "aw-gateway/claude-haiku-4.5", tools: ["read"] })]);
    expect(JSON.parse(fs.readFileSync(path.join(dir, "subagents.json"), "utf8"))[0].declaredModel).toBe("claude-haiku-4.5");
    expect(JSON.parse(fs.readFileSync(path.join(dir, "subagents.json"), "utf8"))[0]).not.toHaveProperty("description");
  });

  it("accepts agents without an authored description", async () => {
    delete frontmatter.description;
    expect((await prepare())[0]).toMatchObject({ name: "reader", prompt: "Read the requested file.", tools: ["read"] });
  });

  it.each(["small", "recursive"])("resolves alias %s only on the parent's provider", async model => {
    frontmatter.model = model;
    expect((await prepare())[0]).toMatchObject({ requested: model, model: "aw-gateway/claude-haiku-4.5" });
  });

  it("inherits an unspecified model and supports native execution", async () => {
    delete frontmatter.model;
    const [agent] = await prepare({ gateway: false });
    expect(agent).toMatchObject({ requested: "github-copilot/gpt-5.6-luna", model: "github-copilot/gpt-5.6-luna" });
    expect(agent.declaredModel).toBeUndefined();
    expect(JSON.parse(fs.readFileSync(path.join(dir, "agent/model-resolution.json"), "utf8"))[0].configured_model).toBe(agent.requested);
  });

  it.each(["none", "minimal", "low", "medium", "high", "xhigh", "max"])("translates %s effort into Pi thinking settings", async effort => {
    frontmatter.model = `small?effort=${effort}`;
    expect((await prepare())[0]).toMatchObject({ modelId: "claude-haiku-4.5", thinking: effort === "none" ? "off" : effort });
  });

  it("rejects unsupported thinking efforts", async () => {
    frontmatter.model = "small?effort=invalid";
    await expect(prepare()).rejects.toThrow("unsupported thinking effort");
  });

  it.each([true, false])("rejects resolved max effort on older Pi before writing launch configuration (gateway=%s)", async gateway => {
    fs.writeFileSync(path.join(dir, "pi"), "#!/bin/sh\nprintf '1.2.0\\n'\n");
    frontmatter.model = "small?effort=max";
    await expect(prepare({ gateway })).rejects.toThrow("v1.3.0 or newer is required for effort=max");
    expect(fs.existsSync(path.join(dir, "subagents.json"))).toBe(false);
    frontmatter.model = "small?effort=high";
    expect((await prepare({ gateway }))[0].thinking).toBe("high");
  });

  it("checks inherited and alias-selected max effort on older Pi", async () => {
    fs.writeFileSync(path.join(dir, "pi"), "#!/bin/sh\nprintf '1.2.0\\n'\n");
    delete frontmatter.model;
    await expect(prepare({ parentModel: "github-copilot/gpt-5.6-luna?effort=max" })).rejects.toThrow("v1.3.0 or newer");
    vi.stubEnv("GH_AW_PI_MODEL_ALIASES", JSON.stringify({ small: ["copilot/*haiku*?effort=max"] }));
    frontmatter.model = "small";
    await expect(prepare()).rejects.toThrow("v1.3.0 or newer");
  });

  it("refuses unresolved aliases instead of silently using the parent model", async () => {
    frontmatter.model = "small";
    await expect(prepare({ catalog: ["github-copilot/gpt-5.6-luna"] })).rejects.toThrow("did not resolve");
  });

  it("workflow-defined alias overrides built-in", async () => {
    const reflectData = reflectFixtures.withCopilotModels(["claude-opus-6"]);
    frontmatter.model = "opus";
    // No workflow aliases: the variable is omitted and built-ins come from the bundled file.
    vi.stubEnv("GH_AW_PI_MODEL_ALIASES", "");
    expect((await prepare({ catalog: undefined, reflectData }))[0].modelId).toBe("claude-opus-6");
    vi.stubEnv("GH_AW_PI_MODEL_ALIASES", JSON.stringify({ opus: ["copilot/claude-opus-5*"] }));
    expect((await prepare({ catalog: undefined, reflectData }))[0].modelId).toBe("claude-opus-5.5");
    expect(JSON.parse(fs.readFileSync(path.join(dir, "agent/model-resolution.json"), "utf8"))).toEqual([
      { engine: "pi", role: "reader", configured_model: "opus", resolved_model: "claude-opus-5.5", provider: "copilot", status: "resolved", cause: null },
    ]);
  });

  // gpt-5-mini is both a built-in alias and a live id in the recorded /reflect of run
  // 38945917145; the "absent" case removes it from a copy of the recording.
  it("a live exact id wins over an alias with the same name", async () => {
    vi.stubEnv("GH_AW_PI_MODEL_ALIASES", JSON.stringify(reflectFixtures.builtinAliases()));
    for (const model of ["copilot/gpt-5-mini", "gpt-5-mini"]) {
      frontmatter.model = model;
      expect((await prepare({ catalog: undefined, reflectData: reflectFixtures.ddgReflect() }))[0]).toMatchObject({ model: "aw-gateway/gpt-5-mini", modelId: "gpt-5-mini" });
      expect(JSON.parse(fs.readFileSync(path.join(dir, "agent/model-resolution.json"), "utf8"))).toEqual([
        { engine: "pi", role: "reader", configured_model: model, resolved_model: "gpt-5-mini", provider: "copilot", status: "exact", cause: null },
      ]);
    }
    frontmatter.model = "gpt-5-mini";
    expect((await prepare({ catalog: undefined, reflectData: reflectFixtures.withoutCopilotModels(["gpt-5-mini"]) }))[0].modelId).toBe("gpt-5.4-mini");
  });

  // Incomplete discovery is derived from the recorded /reflect of run 38945917145
  // (models_fetch_complete: false, Copilot models: null); no recorded run has this shape.
  it("incomplete discovery passes exact ids through and fails aliases with catalog_unavailable", async () => {
    const reflectData = reflectFixtures.incompleteDiscovery();
    vi.stubEnv("GH_AW_PI_MODEL_ALIASES", JSON.stringify(reflectFixtures.builtinAliases()));
    frontmatter.model = "claude-haiku-5.5";
    expect((await prepare({ catalog: undefined, reflectData }))[0].modelId).toBe("claude-haiku-5.5");
    frontmatter.model = "haiku";
    let error;
    try {
      await prepare({ catalog: undefined, reflectData });
    } catch (err) {
      error = err;
    }
    expect(error).toMatchObject({ name: "ModelAliasResolutionError", reason: "catalog_unavailable" });
    expect(error.message).toContain('Pi sub-agent "reader" model alias "haiku" did not resolve');
  });

  it("refuses other provider routes", async () => {
    frontmatter.model = "anthropic/claude-haiku-4-5";
    await expect(prepare()).rejects.toThrow("different provider");
  });

  it.each([
    ["google", "gemini/gemini-3.1-pro"],
    ["gemini", "google/gemini-3.1-pro"],
  ])("treats google and gemini as the same canonical provider (%s parent, %s child)", async (provider, model) => {
    frontmatter.model = model;
    const [agent] = await prepare({ provider, parentModel: `${provider}/gemini-3.1-pro`, catalog: ["google/gemini-3.1-pro"] });
    expect(agent).toMatchObject({ modelId: "gemini-3.1-pro", model: "aw-gateway/gemini-3.1-pro" });
    expect(JSON.parse(fs.readFileSync(path.join(dir, "agent/model-resolution.json"), "utf8"))).toEqual([
      { engine: "pi", role: "reader", configured_model: model, resolved_model: "gemini-3.1-pro", provider: "gemini", status: "exact", cause: null },
    ]);
  });

  it("rejects a sub-agent named main before selector calls or writing subagents.json", async () => {
    fs.unlinkSync(path.join(dir, "agents/reader.md"));
    const content = `---\n${JSON.stringify({ description: "Reserved", model: "auto" })}\n---\nDo work.`;
    prepareMarkdownFixtures(content);
    fs.writeFileSync(path.join(dir, "agents/main.md"), content);
    vi.stubEnv("AWF_REFLECT_ENABLED", "1");
    const fetchSelectModel = vi.fn();
    await expect(
      preparePiSubagents({
        agentDir: dir,
        sdk: {},
        provider: "github-copilot",
        reflectData: { model_selector: { endpoint: "/select-model", method: "POST" } },
        gateway: true,
        parentModel: "github-copilot/gpt-5.6-luna",
        fetchSelectModel,
      })
    ).rejects.toThrow('name "main" is reserved');
    expect(fetchSelectModel).not.toHaveBeenCalled();
    expect(fs.existsSync(path.join(dir, "subagents.json"))).toBe(false);
  });

  describe("AWF POST /select-model tier-fallback selection for explicit auto sub-agents", () => {
    const selectorReflect = {
      models_fetch_complete: true,
      endpoints: [{ provider: "copilot", configured: true, models: ["claude-sonnet-5", "gpt-5.6-luna", "claude-haiku-4.5"] }],
      model_selector: { endpoint: "/select-model", method: "POST", supported_providers: ["copilot", "openai", "anthropic"] },
    };

    beforeEach(() => {
      vi.stubEnv("AWF_REFLECT_ENABLED", "1");
      vi.stubEnv("GH_AW_PI_MODEL_ALIASES", "");
    });

    it.each(["auto", "copilot/auto", "github-copilot/auto"])("selects %s via POST /select-model, forwards endpoint and thinking, and records role provenance", async model => {
      frontmatter.model = model;
      let capturedBody = null;
      const fetchSelectModel = vi.fn(async (_url, init) => {
        capturedBody = JSON.parse(String(init?.body || "{}"));
        return {
          ok: true,
          status: 200,
          json: async () => ({
            status: "selected",
            provider: "copilot",
            wire_model: "claude-sonnet-5",
            endpoint: "/v1/messages",
            effort: "high",
            tier: "standard",
            selection_source: "tier_fallback",
          }),
        };
      });

      const [agent] = await prepare({ catalog: undefined, reflectData: selectorReflect, fetchSelectModel });
      expect(fetchSelectModel).toHaveBeenCalledTimes(1);
      expect(capturedBody).toEqual({
        provider: "copilot",
        endpoints: ["/v1/messages", "/responses", "/chat/completions"],
        supported_efforts: ["none", "minimal", "low", "medium", "high", "xhigh", "max"],
      });
      expect(agent).toMatchObject({
        name: "reader",
        requested: model,
        modelId: "claude-sonnet-5",
        model: "aw-gateway/claude-sonnet-5",
        selectedEndpoint: "/v1/messages",
        thinking: "high",
      });
      expect(JSON.parse(fs.readFileSync(path.join(dir, "agent/model-resolution.json"), "utf8"))).toEqual([
        {
          engine: "pi",
          role: "reader",
          configured_model: model,
          resolved_model: "claude-sonnet-5",
          provider: "copilot",
          status: "resolved",
          cause: null,
          effort: "high",
          tier: "standard",
          selection_source: "tier_fallback",
        },
      ]);
    });

    it("excludes max from supported_efforts on Pi 1.2 and maps effort=none to thinking=off", async () => {
      fs.writeFileSync(path.join(dir, "pi"), "#!/bin/sh\nprintf '1.2.0\\n'\n");
      frontmatter.model = "auto?effort=none";
      let capturedBody = null;
      const fetchSelectModel = vi.fn(async (_url, init) => {
        capturedBody = JSON.parse(String(init?.body || "{}"));
        return {
          ok: true,
          status: 200,
          json: async () => ({
            status: "selected",
            provider: "copilot",
            wire_model: "gpt-5.6-luna",
            endpoint: "/responses",
            effort: "none",
            tier: "standard",
            selection_source: "tier_fallback",
          }),
        };
      });

      const [agent] = await prepare({ catalog: undefined, reflectData: selectorReflect, piModelApi: "openai-responses", fetchSelectModel });
      expect(capturedBody).toEqual({
        provider: "copilot",
        endpoints: ["/responses"],
        supported_efforts: ["none", "minimal", "low", "medium", "high", "xhigh"],
        effort_override: "none",
      });
      expect(agent).toMatchObject({ modelId: "gpt-5.6-luna", selectedEndpoint: "/responses", thinking: "off" });
    });

    it("rejects auto?effort=max on Pi 1.2 and unsupported auto params before calling POST /select-model", async () => {
      fs.writeFileSync(path.join(dir, "pi"), "#!/bin/sh\nprintf '1.2.0\\n'\n");
      const fetchSelectModel = vi.fn();
      frontmatter.model = "auto?effort=max";
      await expect(prepare({ catalog: undefined, reflectData: selectorReflect, fetchSelectModel })).rejects.toThrow("v1.3.0 or newer is required for effort=max");
      frontmatter.model = "auto?foo=bar";
      await expect(prepare({ catalog: undefined, reflectData: selectorReflect, fetchSelectModel })).rejects.toThrow("supports only the effort model parameter");
      expect(fetchSelectModel).not.toHaveBeenCalled();
    });

    it("makes zero POST /select-model calls for sub-agents omitting model, concrete pins, shadowed models.auto, older AWF, unsandboxed runs, and model-catalog: false", async () => {
      const fetchSelectModel = vi.fn();

      // Omitted model inherits parent with zero selector calls.
      delete frontmatter.model;
      const [inherited] = await prepare({ catalog: undefined, reflectData: selectorReflect, parentModel: "github-copilot/gpt-5.6-luna", fetchSelectModel });
      expect(inherited).toMatchObject({ modelId: "gpt-5.6-luna", model: "aw-gateway/gpt-5.6-luna" });
      expect(inherited.selectedEndpoint).toBeUndefined();

      // Concrete pin makes zero selector calls.
      frontmatter.model = "claude-haiku-4.5";
      await prepare({ catalog: undefined, reflectData: selectorReflect, fetchSelectModel });

      // Shadowed models.auto alias bypasses POST /select-model.
      vi.stubEnv("GH_AW_PI_MODEL_ALIASES", JSON.stringify({ auto: ["copilot/claude-haiku-4.5"] }));
      frontmatter.model = "auto";
      const [shadowed] = await prepare({ catalog: undefined, reflectData: selectorReflect, fetchSelectModel });
      expect(shadowed.modelId).toBe("claude-haiku-4.5");
      vi.stubEnv("GH_AW_PI_MODEL_ALIASES", "");

      // Older AWF without model_selector falls back to legacy alias resolution.
      frontmatter.model = "auto";
      const [olderAwf] = await prepare({
        catalog: undefined,
        reflectData: { models_fetch_complete: true, endpoints: [{ provider: "copilot", configured: true, models: ["gpt-5.6-luna"] }] },
        fetchSelectModel,
      });
      expect(olderAwf.modelId).toBe("gpt-5.6-luna");

      // Unsandboxed (gateway: false) skips POST /select-model.
      await prepare({ catalog: ["github-copilot/gpt-5.6-luna"], reflectData: selectorReflect, gateway: false, fetchSelectModel });

      // engine.model-catalog: false uses auto verbatim with zero selector calls.
      vi.stubEnv("GH_AW_MODEL_CATALOG", "false");
      const [noCatalog] = await prepare({ catalog: undefined, reflectData: selectorReflect, fetchSelectModel });
      expect(noCatalog).toMatchObject({ modelId: "auto", model: "aw-gateway/auto" });

      expect(fetchSelectModel).not.toHaveBeenCalled();
    });

    it("falls back to compatibility resolution when POST /select-model returns unsupported_provider and fails closed on no_eligible_candidate", async () => {
      frontmatter.model = "auto";
      const unsupportedFetch = vi.fn(async () => ({
        ok: true,
        status: 200,
        json: async () => ({ status: "unsupported_provider", provider: "google" }),
      }));
      const [fallbackAgent] = await prepare({
        provider: "google",
        parentModel: "google/gemini-3.1-pro",
        catalog: ["google/gemini-3.1-pro"],
        reflectData: selectorReflect,
        fetchSelectModel: unsupportedFetch,
      });
      expect(unsupportedFetch).toHaveBeenCalledTimes(1);
      expect(fallbackAgent).toMatchObject({ modelId: "gemini-3.1-pro", model: "aw-gateway/gemini-3.1-pro" });
      expect(fallbackAgent.selectedEndpoint).toBeUndefined();

      const noCandidateFetch = vi.fn(async () => ({
        ok: true,
        status: 200,
        json: async () => ({ status: "no_eligible_candidate", provider: "copilot" }),
      }));
      await expect(prepare({ catalog: undefined, reflectData: selectorReflect, fetchSelectModel: noCandidateFetch })).rejects.toMatchObject({
        name: "ModelAliasResolutionError",
        reason: "no_eligible_candidate",
      });
      expect(JSON.parse(fs.readFileSync(path.join(dir, "agent/model-resolution.json"), "utf8"))).toEqual([
        {
          engine: "pi",
          role: "reader",
          configured_model: "auto",
          resolved_model: null,
          provider: "copilot",
          status: "failed",
          cause: "no_eligible_candidate",
          selection_source: "tier_fallback",
        },
      ]);

      frontmatter.model = "anthropic/auto";
      const mismatchFetch = vi.fn();
      await expect(prepare({ catalog: undefined, reflectData: selectorReflect, fetchSelectModel: mismatchFetch })).rejects.toMatchObject({
        name: "ModelAliasResolutionError",
        reason: "model_unavailable",
      });
      expect(mismatchFetch).not.toHaveBeenCalled();
      expect(JSON.parse(fs.readFileSync(path.join(dir, "agent/model-resolution.json"), "utf8"))).toEqual([
        {
          engine: "pi",
          role: "reader",
          configured_model: "anthropic/auto",
          resolved_model: null,
          provider: "anthropic",
          status: "failed",
          cause: "model_unavailable",
        },
      ]);
    });
  });

  describe("with engine.model-catalog: false on a provider without a catalogue", () => {
    beforeEach(() => {
      vi.stubEnv("GH_AW_MODEL_CATALOG", "false");
      vi.stubEnv("GH_AW_PI_MODEL_ALIASES", JSON.stringify({ small: ["copilot/*haiku*"] }));
    });
    const noCatalogue = overrides => prepare({ catalog: undefined, reflectData: undefined, gateway: false, ...overrides });

    it("uses an inherited built-in alias name verbatim", async () => {
      delete frontmatter.model;
      expect((await noCatalogue({ parentModel: "github-copilot/gpt-5-mini" }))[0]).toMatchObject({ requested: "github-copilot/gpt-5-mini", modelId: "gpt-5-mini", model: "github-copilot/gpt-5-mini" });
      expect(JSON.parse(fs.readFileSync(path.join(dir, "agent/model-resolution.json"), "utf8"))).toEqual([
        { engine: "pi", role: "reader", configured_model: "github-copilot/gpt-5-mini", resolved_model: "gpt-5-mini", provider: "copilot", status: "exact", cause: null },
      ]);
    });

    it.each(["gpt-5-mini", "small", "haiku?effort=low"])("uses declared model %s verbatim", async model => {
      frontmatter.model = model;
      expect((await noCatalogue())[0]).toMatchObject({ requested: model, modelId: model.split("?")[0] });
    });

    it("still refuses other provider routes", async () => {
      frontmatter.model = "anthropic/claude-haiku-4-5";
      await expect(noCatalogue()).rejects.toThrow("different provider");
    });

    it("fails closed on explicit router values instead of forwarding literal router upstream", async () => {
      frontmatter.model = "router/economy";
      await expect(noCatalogue()).rejects.toMatchObject({ name: "ModelAliasResolutionError", reason: "catalog_unavailable" });
      frontmatter.model = "router";
      await expect(noCatalogue()).rejects.toMatchObject({ name: "ModelAliasResolutionError", reason: "catalog_unavailable" });
    });
  });

  it("resolves explicit router values via router-backed POST /select-model with objective and role", async () => {
    vi.stubEnv("AWF_REFLECT_ENABLED", "1");
    frontmatter.model = "router/economy";
    /** @type {any[]} */
    const requests = [];
    const routerReflect = {
      models_fetch_complete: true,
      model_selector: { endpoint: "/select-model", method: "POST", router_backed: true, supported_providers: ["copilot", "openai", "anthropic"] },
      endpoints: [{ provider: "copilot", configured: true, models: ["claude-haiku-5.5"] }],
    };
    const agents = await prepare({
      catalog: undefined,
      reflectData: routerReflect,
      fetchSelectModel: async (_url, init) => {
        requests.push(JSON.parse(String(init?.body || "{}")));
        return /** @type {any} */ {
          ok: true,
          status: 200,
          json: async () => ({
            status: "selected",
            provider: "copilot",
            wire_model: "claude-haiku-5.5",
            endpoint: "/v1/messages",
            effort: "low",
            tier: "lightweight",
            selection_source: "router",
          }),
        };
      },
    });
    expect(requests).toEqual([expect.objectContaining({ provider: "copilot", objective: "economy", role: "reader" })]);
    expect(agents[0]).toMatchObject({ name: "reader", modelId: "claude-haiku-5.5", model: "aw-gateway/claude-haiku-5.5", thinking: "low" });
    expect(JSON.parse(fs.readFileSync(path.join(dir, "agent/model-resolution.json"), "utf8"))).toEqual([
      expect.objectContaining({ engine: "pi", role: "reader", configured_model: "router/economy", resolved_model: "claude-haiku-5.5", selection_source: "router", status: "resolved" }),
    ]);
  });

  it("routes unshadowed auto through router-backed POST /select-model with objective=auto and respects GH_AW_MODEL_ROUTING_DISABLED", async () => {
    vi.stubEnv("AWF_REFLECT_ENABLED", "1");
    frontmatter.model = "auto?effort=low";
    /** @type {any[]} */
    const requests = [];
    const routerReflect = {
      models_fetch_complete: true,
      model_selector: { endpoint: "/select-model", method: "POST", router_backed: true, supported_providers: ["copilot", "openai", "anthropic"] },
      endpoints: [{ provider: "copilot", configured: true, models: ["claude-haiku-5.5"] }],
    };
    const fetchStub = async (_url, init) => {
      requests.push(JSON.parse(String(init?.body || "{}")));
      return /** @type {any} */ {
        ok: true,
        status: 200,
        json: async () => ({
          status: "selected",
          provider: "copilot",
          wire_model: "claude-haiku-5.5",
          endpoint: "/v1/messages",
          effort: "low",
          tier: "lightweight",
          selection_source: requests[requests.length - 1].objective ? "router" : "tier_fallback",
        }),
      };
    };

    const agents = await prepare({ catalog: undefined, reflectData: routerReflect, fetchSelectModel: fetchStub });
    expect(requests).toEqual([expect.objectContaining({ provider: "copilot", objective: "auto", role: "reader", effort_override: "low" })]);
    expect(agents[0]).toMatchObject({ name: "reader", modelId: "claude-haiku-5.5", thinking: "low" });
    expect(JSON.parse(fs.readFileSync(path.join(dir, "agent/model-resolution.json"), "utf8"))).toEqual([
      expect.objectContaining({ engine: "pi", role: "reader", configured_model: "auto?effort=low", resolved_model: "claude-haiku-5.5", selection_source: "router", status: "resolved" }),
    ]);

    requests.length = 0;
    vi.stubEnv("GH_AW_MODEL_ROUTING_DISABLED", "1");
    await prepare({ catalog: undefined, reflectData: routerReflect, fetchSelectModel: fetchStub });
    expect(requests[0].objective).toBeUndefined();
    expect(requests[0].role).toBeUndefined();

    // Conflicting routed auto sub-agent refuses reselection instead of writing duplicate staged-role records.
    vi.stubEnv("GH_AW_MODEL_ROUTING_DISABLED", "");
    requests.length = 0;
    await expect(
      prepare({
        catalog: undefined,
        reflectData: routerReflect,
        fetchSelectModel: fetchStub,
        acceptGatewaySelection: () => "endpoint conflict with pinned sibling",
      })
    ).rejects.toThrow(/cannot reselect a router-backed Pi sub-agent/);
    expect(requests).toHaveLength(1);
  });

  it.each([{ model: 123 }, { tools: { read: true } }])("rejects malformed frontmatter %j", async invalid => {
    Object.assign(frontmatter, invalid);
    await expect(prepare()).rejects.toThrow();
  });

  it("rejects symlinked agent files rather than reading outside the staging directory", async () => {
    fs.unlinkSync(path.join(dir, "agents/reader.md"));
    fs.symlinkSync(path.join(dir, "outside.md"), path.join(dir, "agents/reader.md"));
    expect(await prepare()).toEqual([]);
  });
});
