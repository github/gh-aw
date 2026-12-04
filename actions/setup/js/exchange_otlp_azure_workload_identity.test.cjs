// @ts-check
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { createRequire } from "node:module";
import { readFileSync } from "node:fs";

const { main } = createRequire(import.meta.url)("./exchange_otlp_azure_workload_identity.cjs");
const coreMock = { getIDToken: vi.fn(), setSecret: vi.fn(), setOutput: vi.fn() };
const tenant = "00000000-0000-0000-0000-000000000001";
const client = "00000000-0000-0000-0000-000000000002";
const defaults = {
  GH_AW_OTLP_AZURE_TENANT_ID: tenant,
  GH_AW_OTLP_AZURE_CLIENT_ID: client,
  GH_AW_OTLP_AZURE_CLOUD: "",
  GH_AW_OTLP_AZURE_SCOPE: "",
  GH_AW_OTLP_WIF_AUDIENCE: "",
  GH_AW_OTLP_ENDPOINTS: JSON.stringify([{ url: "https://example.region.ingest.monitor.azure.com/path?api-version=1" }]),
  OTEL_EXPORTER_OTLP_ENDPOINT: "",
  OTEL_EXPORTER_OTLP_TRACES_ENDPOINT: "",
  OTEL_EXPORTER_OTLP_LOGS_ENDPOINT: "",
  OTEL_EXPORTER_OTLP_METRICS_ENDPOINT: "",
  GH_AW_OTLP_METRICS_ENDPOINT: "",
};
const json = value => new Response(JSON.stringify(value));

describe("Azure Monitor workload identity exchange", () => {
  beforeEach(() => {
    vi.stubGlobal("core", coreMock);
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(json({ access_token: "access-token", token_type: "Bearer" })));
    for (const [key, value] of Object.entries(defaults)) vi.stubEnv(key, value);
    coreMock.getIDToken.mockResolvedValue("oidc-assertion");
  });
  afterEach(() => {
    vi.restoreAllMocks();
    vi.unstubAllEnvs();
    vi.unstubAllGlobals();
    vi.clearAllMocks();
    coreMock.getIDToken.mockReset();
  });

  it.each([
    ["public", "com", "login.microsoftonline.com"],
    ["usgovernment", "us", "login.microsoftonline.us"],
    ["china", "cn", "login.chinacloudapi.cn"],
  ])("pins %s authority, scope and endpoints", async (cloud, suffix, authority) => {
    vi.stubEnv("GH_AW_OTLP_AZURE_CLOUD", cloud);
    vi.stubEnv("GH_AW_OTLP_AZURE_SCOPE", `https://monitor.azure.${suffix}/.default`);
    vi.stubEnv("GH_AW_OTLP_ENDPOINTS", JSON.stringify([{ url: `https://example.ingest.monitor.azure.${suffix}/traces`, metrics_url: `https://example.metrics.ingest.monitor.azure.${suffix}/metrics` }]));
    expect(await main()).toBe("access-token");
    expect(coreMock.getIDToken).toHaveBeenCalledExactlyOnceWith("api://AzureADTokenExchange");
    expect(fetch).toHaveBeenCalledTimes(1);
    const [url, options] = vi.mocked(fetch).mock.calls[0];
    expect(url).toBe(`https://${authority}/${tenant}/oauth2/v2.0/token`);
    expect(options).toMatchObject({ method: "POST", redirect: "error", credentials: "omit", cache: "no-store", signal: expect.any(AbortSignal) });
    expect(Object.fromEntries(options.body)).toEqual({
      client_id: client,
      scope: `https://monitor.azure.${suffix}/.default`,
      grant_type: "client_credentials",
      client_assertion_type: "urn:ietf:params:oauth:client-assertion-type:jwt-bearer",
      client_assertion: "oidc-assertion",
    });
    expect(coreMock.setSecret.mock.calls).toEqual([["oidc-assertion"], ["access-token"]]);
    expect(coreMock.setSecret.mock.invocationCallOrder[0]).toBeLessThan(vi.mocked(fetch).mock.invocationCallOrder[0]);
    expect(coreMock.setSecret.mock.invocationCallOrder[1]).toBeLessThan(coreMock.setOutput.mock.invocationCallOrder[0]);
    expect(coreMock.setOutput).toHaveBeenCalledWith("token", "access-token");
  });

  it.each(["OTEL_EXPORTER_OTLP_ENDPOINT", "OTEL_EXPORTER_OTLP_TRACES_ENDPOINT", "OTEL_EXPORTER_OTLP_LOGS_ENDPOINT", "OTEL_EXPORTER_OTLP_METRICS_ENDPOINT", "GH_AW_OTLP_METRICS_ENDPOINT"])(
    "validates %s and rejects mismatched overrides before any network call",
    async key => {
      vi.stubEnv(key, "https://other.ingest.monitor.azure.com/path");
      await expect(main()).rejects.toThrow("unavailable");
      vi.stubEnv(key, "https://evil.example");
      await expect(main()).rejects.toThrow("unavailable");
      expect(coreMock.getIDToken).not.toHaveBeenCalled();
      expect(fetch).not.toHaveBeenCalled();
      vi.stubEnv(key, "https://example.region.ingest.monitor.azure.com/path?api-version=1");
      await expect(main()).resolves.toBe("access-token");
    }
  );

  it("allows a configured metrics_url override", async () => {
    const url = "https://example.ingest.monitor.azure.com/metrics";
    vi.stubEnv("GH_AW_OTLP_ENDPOINTS", JSON.stringify([{ url: "http://localhost:4318", metrics_url: url }]));
    vi.stubEnv("OTEL_EXPORTER_OTLP_METRICS_ENDPOINT", url);
    await expect(main()).resolves.toBe("access-token");
  });

  it("uses a configured audience and defaults to public cloud and scope", async () => {
    vi.stubEnv("GH_AW_OTLP_WIF_AUDIENCE", "api://custom-audience");
    await main();
    expect(coreMock.getIDToken).toHaveBeenCalledWith("api://custom-audience");
    expect(vi.mocked(fetch).mock.calls[0][1].body.get("scope")).toBe("https://monitor.azure.com/.default");
  });

  it.each([
    ["  PuBLic  ", "com", "login.microsoftonline.com"],
    ["  UsGoVeRnMeNt ", "us", "login.microsoftonline.us"],
    [" ChInA ", "cn", "login.chinacloudapi.cn"],
    ["   ", "com", "login.microsoftonline.com"],
  ])("normalizes cloud %s and accepts the matching scope regardless of case", async (cloud, suffix, authority) => {
    vi.stubEnv("GH_AW_OTLP_AZURE_CLOUD", cloud);
    vi.stubEnv("GH_AW_OTLP_AZURE_SCOPE", `  HTTPS://MONITOR.AZURE.${suffix.toUpperCase()}/.DeFaUlT  `);
    vi.stubEnv("GH_AW_OTLP_ENDPOINTS", JSON.stringify([{ url: `https://example.ingest.monitor.azure.${suffix}/traces` }]));
    await expect(main()).resolves.toBe("access-token");
    const [url, options] = vi.mocked(fetch).mock.calls[0];
    expect(url).toBe(`https://${authority}/${tenant}/oauth2/v2.0/token`);
    expect(options.body.get("scope")).toBe(`https://monitor.azure.${suffix}/.default`);
  });

  it.each(["http://localhost:4318/v1/traces", "https://localhost/v1/traces", "http://127.0.0.1:4318", "http://[::1]:4318", "https://example.ingest.monitor.azure.com:443/"])("allows %s", async url => {
    vi.stubEnv("GH_AW_OTLP_ENDPOINTS", JSON.stringify([{ url, metrics_url: url }]));
    await expect(main()).resolves.toBe("access-token");
  });

  it.each([
    ["unknown cloud", "GH_AW_OTLP_AZURE_CLOUD", "constructor"],
    ["invalid tenant", "GH_AW_OTLP_AZURE_TENANT_ID", "../common"],
    ["invalid client", "GH_AW_OTLP_AZURE_CLIENT_ID", "client"],
    ["unpinned scope", "GH_AW_OTLP_AZURE_SCOPE", "https://evil.example/.default"],
    ["wrong cloud scope", "GH_AW_OTLP_AZURE_SCOPE", "https://monitor.azure.us/.default"],
    ["invalid audience", "GH_AW_OTLP_WIF_AUDIENCE", "bad\nvalue"],
    ["missing endpoints", "GH_AW_OTLP_ENDPOINTS", ""],
    ["malformed endpoints", "GH_AW_OTLP_ENDPOINTS", "{"],
    ["non-array endpoints", "GH_AW_OTLP_ENDPOINTS", "{}"],
    ["empty endpoints", "GH_AW_OTLP_ENDPOINTS", "[]"],
    ["missing URL", "GH_AW_OTLP_ENDPOINTS", "[{}]"],
    ["null endpoint", "GH_AW_OTLP_ENDPOINTS", "[null]"],
    ["late invalid endpoint", "GH_AW_OTLP_ENDPOINTS", JSON.stringify([{ url: "http://localhost:4318" }, { url: "https://evil.example" }])],
    ["invalid metrics endpoint", "GH_AW_OTLP_ENDPOINTS", JSON.stringify([{ url: "http://localhost:4318", metrics_url: "https://evil.example" }])],
    ["null metrics endpoint", "GH_AW_OTLP_ENDPOINTS", JSON.stringify([{ url: "http://localhost:4318", metrics_url: null }])],
  ])("rejects %s before minting an assertion", async (_label, key, value) => {
    vi.stubEnv(key, value);
    await expect(main()).rejects.toThrow("unavailable");
    expect(coreMock.getIDToken).not.toHaveBeenCalled();
    expect(fetch).not.toHaveBeenCalled();
  });

  it.each([
    "https://monitor.azure.com",
    "https://evil.monitor.azure.com",
    "https://ingest.monitor.azure.com",
    "https://example.ingest.monitor.azure.com.evil.example",
    "https://example.ingest.monitor.azure.us",
    "http://example.ingest.monitor.azure.com",
    "https://example.ingest.monitor.azure.com:444",
    "https://user@example.ingest.monitor.azure.com",
    "https://@example.ingest.monitor.azure.com",
    "https://example.ingest.monitor.azure.com/#fragment",
    "https://example.ingest.monitor.azure.com\\@evil.example",
    "https://example.ingest.monitor.azure.com\n.evil.example",
    "http://127.1:4318",
    "http://127.0.0.2:4318",
    "http://localhost.evil.example",
    "file:///etc/passwd",
  ])("rejects unsafe URL %s before any network call", async url => {
    vi.stubEnv("GH_AW_OTLP_ENDPOINTS", JSON.stringify([{ url }]));
    await expect(main()).rejects.toThrow("unavailable");
    expect(coreMock.getIDToken).not.toHaveBeenCalled();
    expect(fetch).not.toHaveBeenCalled();
  });

  it("fails safely when minting the assertion fails or returns an invalid token", async () => {
    coreMock.getIDToken.mockRejectedValueOnce(new Error("private diagnostic")).mockResolvedValueOnce("bad\nassertion");
    await expect(main()).rejects.toThrow(/^Azure Monitor workload identity unavailable/);
    await expect(main()).rejects.toThrow(/^Azure Monitor workload identity unavailable/);
    expect(fetch).not.toHaveBeenCalled();
  });

  it.each([
    ["rejected fetch", () => Promise.reject(new Error("private diagnostic"))],
    ["HTTP error", () => Promise.resolve(new Response("private response", { status: 401 }))],
    ["redirect", () => Promise.resolve({ ok: true, redirected: true, body: null })],
    ["missing body", () => Promise.resolve({ ok: true, redirected: false, body: null })],
    ["malformed JSON", () => Promise.resolve(new Response("{"))],
    ["oversized response", () => Promise.resolve(new Response("x".repeat(65537)))],
    ["missing access token", () => Promise.resolve(json({ token_type: "Bearer" }))],
    ["invalid access token", () => Promise.resolve(json({ access_token: "bad\ntoken", token_type: "Bearer" }))],
    ["invalid token type", () => Promise.resolve(json({ access_token: "secret-token", token_type: "Basic" }))],
  ])("fails closed on %s without provider diagnostics or output", async (_label, response) => {
    vi.mocked(fetch).mockImplementation(response);
    await expect(main()).rejects.toThrow(/^Azure Monitor workload identity unavailable/);
    expect(coreMock.setOutput).not.toHaveBeenCalled();
  });

  it("keeps the embedded script byte-identical", () => {
    const source = readFileSync(new URL("./exchange_otlp_azure_workload_identity.cjs", import.meta.url));
    const embedded = readFileSync(new URL("../../../pkg/workflow/js/exchange_otlp_azure_workload_identity.cjs", import.meta.url));
    expect(embedded.equals(source)).toBe(true);
  });
});
