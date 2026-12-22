// @ts-check
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { createRequire } from "node:module";
import { createHash } from "node:crypto";
import { EventEmitter } from "node:events";
import { PassThrough } from "node:stream";
import childProcess from "node:child_process";

const require = createRequire(import.meta.url);
const refresh = require("./otlp_azure_token_refresh.cjs");
const { sendOTLPSpan } = require("./send_otlp_span.cjs");

const tenant = "00000000-0000-0000-0000-000000000001";
const client = "00000000-0000-0000-0000-000000000002";
const endpoint = "https://example.region.ingest.monitor.azure.com/dataCollectionRules/dcr/streams/Microsoft-OTLP-Traces/otlp";
const sha256 = value => createHash("sha256").update(value).digest("hex");
const header = token => `Authorization=Bearer ${token}`;
const coreMock = { setSecret: vi.fn(), warning: vi.fn(), debug: vi.fn() };

/** @param {number} expiresOnSeconds */
function stubMetadata(expiresOnSeconds, token = "initial-token") {
  vi.stubEnv("GH_AW_OTLP_AZURE_REFRESH", JSON.stringify({ tenant, client, cloud: "public", audience: "api://AzureADTokenExchange", expires_on: expiresOnSeconds, token_sha256: sha256(token) }));
}

const nowSeconds = () => Math.floor(Date.now() / 1000);
const json = (value, status = 200) => new Response(JSON.stringify(value), { status });

function stubNetwork({ entraStatus = 200, freshTokens = ["fresh-token"], oidcBody = "" } = {}) {
  let issued = 0;
  const fetchMock = vi.fn(async (url, options = {}) => {
    const target = String(url);
    if (target.startsWith("https://token.actions.example/")) return oidcBody ? new Response(oidcBody) : json({ value: "oidc-assertion" });
    if (target.startsWith("https://login.microsoftonline.com/")) {
      if (entraStatus !== 200) return json({ error: "invalid_client" }, entraStatus);
      const token = freshTokens[Math.min(issued++, freshTokens.length - 1)];
      return json({ access_token: token, token_type: "Bearer", expires_in: 3600 });
    }
    throw new Error(`unexpected request to ${target} ${options.method || "GET"}`);
  });
  vi.stubGlobal("fetch", fetchMock);
  return fetchMock;
}

/** Fake async curl child that records stdin and replies with stdout. */
function fakeCurl(stdout) {
  const child = Object.assign(new EventEmitter(), { stdout: new PassThrough(), stdin: new PassThrough(), kill: vi.fn(), input: "" });
  child.stdin.on("data", chunk => (child.input += chunk));
  child.stdout.on("end", () => child.emit("close", 0));
  setImmediate(() => child.stdout.end(stdout));
  return child;
}

const callsTo = (fetchMock, prefix) => fetchMock.mock.calls.filter(([url]) => String(url).startsWith(prefix));

describe("Azure Monitor OTLP token refresh", () => {
  beforeEach(() => {
    refresh.resetForTests();
    vi.stubGlobal("core", coreMock);
    for (const key of [
      "HTTPS_PROXY",
      "https_proxy",
      "ALL_PROXY",
      "all_proxy",
      "OTEL_EXPORTER_OTLP_ENDPOINT",
      "OTEL_EXPORTER_OTLP_TRACES_ENDPOINT",
      "OTEL_EXPORTER_OTLP_LOGS_ENDPOINT",
      "OTEL_EXPORTER_OTLP_METRICS_ENDPOINT",
      "GH_AW_OTLP_METRICS_ENDPOINT",
      "GH_AW_OTLP_IF_MISSING",
      "OTEL_EXPORTER_OTLP_PROTOCOL",
      "OTEL_EXPORTER_OTLP_TRACES_PROTOCOL",
    ])
      vi.stubEnv(key, "");
    vi.stubEnv("GH_AW_OTLP_ENDPOINTS", JSON.stringify([{ url: endpoint, headers: header("initial-token") }]));
    vi.stubEnv("ACTIONS_ID_TOKEN_REQUEST_URL", "https://token.actions.example/idtoken?api-version=2.0");
    vi.stubEnv("ACTIONS_ID_TOKEN_REQUEST_TOKEN", "request-token");
  });
  afterEach(() => {
    vi.restoreAllMocks();
    vi.unstubAllEnvs();
    vi.unstubAllGlobals();
    vi.clearAllMocks();
  });

  it("keeps a token that is not near expiry", async () => {
    stubMetadata(nowSeconds() + 3600);
    const fetchMock = stubNetwork();
    expect(await refresh.resolveOTLPAuthorizationHeaders(header("initial-token"))).toEqual({ headers: header("initial-token"), managed: true });
    expect(fetchMock).not.toHaveBeenCalled();
  });

  it("refreshes exactly at the skew boundary and retries a failed refresh after the cooldown", async () => {
    vi.useFakeTimers({ toFake: ["Date"] });
    try {
      vi.setSystemTime(new Date("2026-01-01T00:00:00Z"));
      stubMetadata(nowSeconds() + refresh.REFRESH_SKEW_MS / 1000 + 1);
      const fetchMock = stubNetwork({ entraStatus: 400 });
      expect((await refresh.resolveOTLPAuthorizationHeaders(header("initial-token"))).headers).toBe(header("initial-token"));
      expect(fetchMock).not.toHaveBeenCalled();

      vi.advanceTimersByTime(1000);
      await refresh.resolveOTLPAuthorizationHeaders(header("initial-token"));
      expect(callsTo(fetchMock, "https://login.microsoftonline.com/")).toHaveLength(1);

      vi.advanceTimersByTime(refresh.FAILURE_COOLDOWN_MS - 1);
      await refresh.resolveOTLPAuthorizationHeaders(header("initial-token"));
      expect(callsTo(fetchMock, "https://login.microsoftonline.com/")).toHaveLength(1);

      vi.advanceTimersByTime(1);
      stubNetwork();
      expect((await refresh.resolveOTLPAuthorizationHeaders(header("initial-token"))).headers).toBe(header("fresh-token"));
    } finally {
      vi.useRealTimers();
    }
  });

  it("refreshes a token within the expiry skew window and masks it", async () => {
    stubMetadata(nowSeconds() + 60);
    const fetchMock = stubNetwork();
    const result = await refresh.resolveOTLPAuthorizationHeaders(`X-Tenant=acme,${header("initial-token")}`);
    expect(result).toEqual({ headers: `X-Tenant=acme,${header("fresh-token")}`, managed: true });

    const [[oidcURL, oidcOptions]] = callsTo(fetchMock, "https://token.actions.example/");
    expect(new URL(oidcURL).searchParams.get("audience")).toBe("api://AzureADTokenExchange");
    expect(oidcOptions).toMatchObject({ headers: { Authorization: "Bearer request-token" }, redirect: "error" });
    const [[entraURL, entraOptions]] = callsTo(fetchMock, "https://login.microsoftonline.com/");
    expect(entraURL).toBe(`https://login.microsoftonline.com/${tenant}/oauth2/v2.0/token`);
    expect(Object.fromEntries(entraOptions.body)).toMatchObject({ client_id: client, client_assertion: "oidc-assertion", scope: "https://monitor.azure.com/.default" });
    expect(coreMock.setSecret).toHaveBeenCalledWith("oidc-assertion");
    expect(coreMock.setSecret).toHaveBeenCalledWith("fresh-token");
    expect(coreMock.debug).toHaveBeenCalledWith("[otlp] refreshed Azure Monitor access token");
    expect(coreMock.warning).not.toHaveBeenCalled();
    expect(JSON.stringify(coreMock.debug.mock.calls)).not.toMatch(/initial-token|request-token|oidc-assertion|fresh-token/);

    // The refreshed token is cached for later exports in the same process.
    fetchMock.mockClear();
    expect((await refresh.resolveOTLPAuthorizationHeaders(header("initial-token"))).headers).toBe(header("fresh-token"));
    expect(fetchMock).not.toHaveBeenCalled();
  });

  it("shares one in-flight refresh across concurrent exports", async () => {
    stubMetadata(nowSeconds() - 10);
    const fetchMock = stubNetwork();
    const results = await Promise.all([1, 2, 3].map(() => refresh.resolveOTLPAuthorizationHeaders(header("initial-token"))));
    expect(results.map(r => r.headers)).toEqual([header("fresh-token"), header("fresh-token"), header("fresh-token")]);
    expect(callsTo(fetchMock, "https://token.actions.example/")).toHaveLength(1);
    expect(callsTo(fetchMock, "https://login.microsoftonline.com/")).toHaveLength(1);
    expect(coreMock.debug).toHaveBeenCalledWith("[otlp] waiting for an in-flight Azure Monitor token refresh");
  });

  it("forces one refresh after a rejection and reuses it for exports holding the rejected token", async () => {
    stubMetadata(nowSeconds() + 3600);
    const fetchMock = stubNetwork();
    expect((await refresh.resolveOTLPAuthorizationHeaders(header("initial-token"), { forceRefresh: true })).headers).toBe(header("fresh-token"));
    expect((await refresh.resolveOTLPAuthorizationHeaders(header("initial-token"), { forceRefresh: true })).headers).toBe(header("fresh-token"));
    expect(callsTo(fetchMock, "https://login.microsoftonline.com/")).toHaveLength(1);
  });

  it("never touches tokens that gh-aw did not mint", async () => {
    stubMetadata(nowSeconds() - 10);
    const fetchMock = stubNetwork();
    expect(await refresh.resolveOTLPAuthorizationHeaders(header("user-token"), { forceRefresh: true })).toEqual({ headers: header("user-token"), managed: false });
    vi.stubEnv("GH_AW_OTLP_AZURE_REFRESH", "");
    expect(await refresh.resolveOTLPAuthorizationHeaders(header("initial-token"))).toEqual({ headers: header("initial-token"), managed: false });
    expect(fetchMock).not.toHaveBeenCalled();
  });

  it("replaces only the managed Authorization value, including percent-encoded tokens", async () => {
    stubMetadata(nowSeconds() - 10, "initial.token");
    stubNetwork();
    const raw = "X-Copy=initial.token,Authorization=Bearer%20initial%2Etoken";
    const { headers } = await refresh.resolveOTLPAuthorizationHeaders(raw);
    expect(headers).toBe("X-Copy=initial.token,Authorization=Bearer%20fresh-token");
    const { parseOTLPHeaders } = require("./otlp_header_helpers.cjs");
    expect(parseOTLPHeaders(headers)).toEqual({ "X-Copy": "initial.token", Authorization: "Bearer fresh-token" });
  });

  it("refreshes through a proxy with asynchronous curl and keeps credentials out of argv", async () => {
    stubMetadata(nowSeconds() - 10);
    vi.stubEnv("HTTPS_PROXY", "http://proxy.example:3128");
    vi.stubGlobal("fetch", vi.fn());
    const children = [fakeCurl('{"value":"oidc-assertion"}\n200'), fakeCurl('{"access_token":"fresh-token","token_type":"Bearer","expires_in":3600}\n200')];
    const spawn = vi.spyOn(childProcess, "spawn").mockImplementation(() => children[spawn.mock.calls.length - 1]);
    const spawnSync = vi.spyOn(childProcess, "spawnSync");
    expect((await refresh.resolveOTLPAuthorizationHeaders(header("initial-token"))).headers).toBe(header("fresh-token"));
    expect(spawnSync).not.toHaveBeenCalled();
    expect(fetch).not.toHaveBeenCalled();
    expect(spawn).toHaveBeenCalledTimes(2);
    expect(JSON.stringify(spawn.mock.calls)).not.toMatch(/request-token|oidc-assertion/);
    expect(children[0].input).toBe("Authorization: Bearer request-token\n");
    expect(children[1].input).toContain("client_assertion=oidc-assertion");
  });

  it.each([
    ["the OIDC request environment is missing", () => vi.stubEnv("ACTIONS_ID_TOKEN_REQUEST_URL", ""), {}],
    ["Entra rejects the assertion", () => {}, { entraStatus: 400 }],
    ["the OIDC response exceeds the size limit", () => {}, { oidcBody: "x".repeat(70000) }],
  ])("fails open with a single warning when %s", async (_name, arrange, network) => {
    stubMetadata(nowSeconds() - 10);
    arrange();
    const fetchMock = stubNetwork(network);
    expect((await refresh.resolveOTLPAuthorizationHeaders(header("initial-token"))).headers).toBe(header("initial-token"));
    const requests = fetchMock.mock.calls.length;
    // Cooldown: a second export does not hammer the token endpoints.
    expect((await refresh.resolveOTLPAuthorizationHeaders(header("initial-token"))).headers).toBe(header("initial-token"));
    expect(fetchMock.mock.calls.length).toBe(requests);
    expect(coreMock.warning).toHaveBeenCalledTimes(1);
    const logged = [...coreMock.warning.mock.calls, ...coreMock.debug.mock.calls].flat().join("\n");
    for (const secret of ["initial-token", "request-token", "oidc-assertion"]) expect(logged).not.toContain(secret);
  });

  it("retries an export once with a fresh token after HTTP 401", async () => {
    stubMetadata(nowSeconds() + 3600);
    const network = stubNetwork();
    /** @type {string[]} */
    const authorizations = [];
    vi.stubGlobal(
      "fetch",
      vi.fn(async (url, options) => {
        if (!String(url).startsWith("https://example.region.")) return network(url, options);
        authorizations.push(options.headers.Authorization);
        return new Response("", { status: authorizations.length === 1 ? 401 : 200 });
      })
    );
    expect(await sendOTLPSpan(endpoint, { resourceSpans: [] }, { skipJSONL: true, headersOverride: header("initial-token"), baseDelayMs: 0 })).toBe(true);
    expect(authorizations).toEqual(["Bearer initial-token", "Bearer fresh-token"]);
  });

  it("retries after HTTP 401 without another backoff when an earlier attempt failed", async () => {
    stubMetadata(nowSeconds() + 3600);
    const network = stubNetwork();
    const statuses = [503, 401, 200];
    /** @type {string[]} */
    const authorizations = [];
    vi.stubGlobal(
      "fetch",
      vi.fn(async (url, options) => {
        if (!String(url).startsWith("https://example.region.")) return network(url, options);
        authorizations.push(options.headers.Authorization);
        return new Response("", { status: statuses.shift() });
      })
    );
    const setTimeoutSpy = vi.spyOn(globalThis, "setTimeout");
    expect(await sendOTLPSpan(endpoint, { resourceSpans: [] }, { skipJSONL: true, headersOverride: header("initial-token"), baseDelayMs: 7 })).toBe(true);
    expect(authorizations).toEqual(["Bearer initial-token", "Bearer initial-token", "Bearer fresh-token"]);
    // Only the 503 backs off; the refreshed-token retry is immediate.
    expect(setTimeoutSpy.mock.calls.map(([, delay]) => delay).filter(delay => delay === 7 || delay === 14)).toEqual([7]);
  });

  it.each([
    ["traces", "Microsoft-OTLP-Traces/otlp/v1/traces"],
    ["metrics", "Microsoft-OTLP-Metrics/otlp/v1/metrics"],
  ])("refreshes the token in every configured endpoint's %s headers but leaves user credentials alone", async (signal, path) => {
    vi.stubEnv("GH_AW_OTEL_METRICS", "true");
    stubMetadata(nowSeconds() - 10);
    const network = stubNetwork();
    const base = "https://example.region.ingest.monitor.azure.com/dataCollectionRules";
    vi.stubEnv(
      "GH_AW_OTLP_ENDPOINTS",
      JSON.stringify([
        {
          url: `${base}/dcr-a/streams/Microsoft-OTLP-Traces/otlp`,
          headers: header("initial-token"),
          metrics_url: `${base}/dcr-a/streams/Microsoft-OTLP-Metrics/otlp/v1/metrics`,
          metrics_headers: `X-Stream=metrics,${header("initial-token")}`,
        },
        { url: `${base}/dcr-b/streams/Microsoft-OTLP-Traces/otlp`, headers: header("initial-token") },
        { url: `${base}/dcr-user/streams/Microsoft-OTLP-Traces/otlp`, headers: header("user-token") },
      ])
    );
    /** @type {Record<string, string>} */
    const authorizations = {};
    vi.stubGlobal(
      "fetch",
      vi.fn(async (url, options) => {
        if (!String(url).startsWith(base)) return network(url, options);
        authorizations[String(url).slice(base.length + 1)] = options.headers.Authorization;
        return new Response("", { status: 200 });
      })
    );
    const { parseOTLPEndpoints, sendOTLPToAllEndpoints } = require("./send_otlp_span.cjs");
    const payload = signal === "metrics" ? { resourceMetrics: [] } : { resourceSpans: [] };
    expect(await sendOTLPToAllEndpoints(parseOTLPEndpoints(), payload, { skipJSONL: true, baseDelayMs: 0, signal })).toEqual([true, true, true]);

    expect(authorizations).toEqual({
      [`dcr-a/streams/${path}`]: "Bearer fresh-token",
      [`dcr-b/streams/${path}`]: "Bearer fresh-token",
      [`dcr-user/streams/${path}`]: "Bearer user-token",
    });
    // One refresh serves every endpoint that holds the gh-aw-minted token.
    expect(callsTo(network, "https://login.microsoftonline.com/")).toHaveLength(1);
  });
});
