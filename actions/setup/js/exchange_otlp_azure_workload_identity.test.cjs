// @ts-check
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { createRequire } from "node:module";
import childProcess from "node:child_process";
import { EventEmitter, once } from "node:events";
import { PassThrough } from "node:stream";
import { createHash } from "node:crypto";

const { main, exchange, curlRequest, readBoundedBody } = createRequire(import.meta.url)("./exchange_otlp_azure_workload_identity.cjs");

/**
 * Fake async curl child: records stdin and emits stdout, then close with the given status.
 * @param {{ status?: number, stdout?: string, hang?: boolean }} result
 */
function fakeCurl({ status = 0, stdout = "", hang = false } = {}) {
  const child = Object.assign(new EventEmitter(), { stdout: new PassThrough(), stdin: new PassThrough(), kill: vi.fn(), input: "" });
  child.stdin.on("data", chunk => (child.input += chunk));
  if (!hang) {
    child.stdout.on("end", () => child.emit("close", status));
    setImmediate(() => child.stdout.end(stdout));
  }
  return child;
}
const coreMock = { getIDToken: vi.fn(), setSecret: vi.fn(), setOutput: vi.fn(), debug: vi.fn() };
const tenant = "00000000-0000-0000-0000-000000000001";
const client = "00000000-0000-0000-0000-000000000002";
const defaults = {
  GH_AW_OTLP_AZURE_TENANT_ID: tenant,
  GH_AW_OTLP_AZURE_CLIENT_ID: client,
  GH_AW_OTLP_AZURE_CLOUD: "",
  GH_AW_OTLP_WIF_AUDIENCE: "",
  GH_AW_OTLP_ENDPOINTS: JSON.stringify([{ url: "https://example.region.ingest.monitor.azure.com/path?api-version=1" }]),
  OTEL_EXPORTER_OTLP_ENDPOINT: "",
  OTEL_EXPORTER_OTLP_TRACES_ENDPOINT: "",
  OTEL_EXPORTER_OTLP_LOGS_ENDPOINT: "",
  OTEL_EXPORTER_OTLP_METRICS_ENDPOINT: "",
  GH_AW_OTLP_METRICS_ENDPOINT: "",
  GH_AW_OTLP_IF_MISSING: "",
  HTTPS_PROXY: "",
  https_proxy: "",
  ALL_PROXY: "",
  all_proxy: "",
  NO_PROXY: "",
  no_proxy: "",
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
    expect(coreMock.debug).toHaveBeenCalledWith("[otlp] Azure Monitor workload identity exchange succeeded");
    expect(JSON.stringify(coreMock.debug.mock.calls)).not.toMatch(/oidc-assertion|access-token/);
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

  it("exports non-secret refresh metadata with the token expiry", async () => {
    const exportVariable = vi.fn();
    vi.stubGlobal("core", { ...coreMock, exportVariable });
    vi.mocked(fetch).mockResolvedValue(json({ access_token: "access-token", token_type: "Bearer", expires_in: 3600 }));
    const before = Math.floor(Date.now() / 1000);
    expect(await main()).toBe("access-token");
    expect(exportVariable).toHaveBeenCalledTimes(1);
    const [name, value] = exportVariable.mock.calls[0];
    expect(name).toBe("GH_AW_OTLP_AZURE_REFRESH");
    expect(value).not.toContain("access-token");
    expect(value).not.toContain("oidc-assertion");
    const metadata = JSON.parse(value);
    expect(metadata).toMatchObject({ tenant, client, cloud: "public", audience: "api://AzureADTokenExchange", token_sha256: createHash("sha256").update("access-token").digest("hex") });
    expect(metadata.expires_on).toBeGreaterThanOrEqual(before + 3600);
    expect(metadata.expires_on).toBeLessThanOrEqual(Math.floor(Date.now() / 1000) + 3600);
  });

  it("allows a configured metrics_url override", async () => {
    const url = "https://example.ingest.monitor.azure.com/metrics";
    vi.stubEnv("GH_AW_OTLP_ENDPOINTS", JSON.stringify([{ url: "http://localhost:4318", metrics_url: url }]));
    vi.stubEnv("OTEL_EXPORTER_OTLP_METRICS_ENDPOINT", url);
    await expect(main()).resolves.toBe("access-token");
  });

  it("allows an explicitly empty metrics_url to disable metrics export", async () => {
    vi.stubEnv("GH_AW_OTLP_ENDPOINTS", JSON.stringify([{ url: "https://example.ingest.monitor.azure.com/traces", metrics_url: "" }]));
    await expect(main()).resolves.toBe("access-token");
  });

  it("allows only the logs URL derived from the same Azure stream, path and query", async () => {
    const base = "https://example.ingest.monitor.azure.com/dataCollectionRules/dcr-id/streams/Microsoft-OTLP-Traces/otlp/v1/traces/?api-version=1";
    const logs = "https://example.ingest.monitor.azure.com/dataCollectionRules/dcr-id/streams/Microsoft-OTLP-Logs/otlp/v1/logs?api-version=1";
    vi.stubEnv("GH_AW_OTLP_ENDPOINTS", JSON.stringify([{ url: base }]));
    vi.stubEnv("OTEL_EXPORTER_OTLP_LOGS_ENDPOINT", logs);
    await expect(main()).resolves.toBe("access-token");
    for (const invalid of [logs.replace("dcr-id", "other"), logs.replace("api-version=1", "api-version=2"), logs.replace("example.ingest", "other.ingest"), logs.replace("/v1/logs", "/v1/traces")]) {
      vi.stubEnv("OTEL_EXPORTER_OTLP_LOGS_ENDPOINT", invalid);
      await expect(main()).rejects.toThrow("OTEL_EXPORTER_OTLP_LOGS_ENDPOINT");
    }
    expect(coreMock.getIDToken).toHaveBeenCalledTimes(1);
  });

  it.each(["", "[]", '[{"url":""}]', '[{"url":"   "}]'])("skips missing endpoint %s only in ignore mode", async value => {
    vi.stubEnv("GH_AW_OTLP_ENDPOINTS", value);
    vi.stubEnv("GH_AW_OTLP_IF_MISSING", "ignore");
    vi.stubEnv("GH_AW_OTLP_AZURE_TENANT_ID", "");
    await expect(main()).resolves.toBeUndefined();
    expect(coreMock.getIDToken).not.toHaveBeenCalled();
    expect(coreMock.setOutput).not.toHaveBeenCalled();
    expect(fetch).not.toHaveBeenCalled();
  });

  it.each(['[{"url":"https://evil.example"}]', '[{"url":""},{"url":"https://evil.example"}]', '[{"url":"","metrics_url":"https://evil.example"}]', '[{"url":null}]', "{"])(
    "rejects unsafe or malformed endpoints in ignore mode: %s",
    async value => {
      vi.stubEnv("GH_AW_OTLP_IF_MISSING", "ignore");
      vi.stubEnv("GH_AW_OTLP_ENDPOINTS", value);
      await expect(main()).rejects.toThrow("GH_AW_OTLP_ENDPOINTS");
      expect(coreMock.getIDToken).not.toHaveBeenCalled();
    }
  );

  it("does not ignore unsafe signal overrides when the endpoint is missing", async () => {
    vi.stubEnv("GH_AW_OTLP_IF_MISSING", "ignore");
    vi.stubEnv("GH_AW_OTLP_ENDPOINTS", '[{"url":""}]');
    vi.stubEnv("OTEL_EXPORTER_OTLP_LOGS_ENDPOINT", "https://evil.example");
    await expect(main()).rejects.toThrow("OTEL_EXPORTER_OTLP_LOGS_ENDPOINT");
    expect(coreMock.getIDToken).not.toHaveBeenCalled();
  });

  it.each(["HTTPS_PROXY", "https_proxy", "ALL_PROXY", "all_proxy"])("uses curl with %s and preserves NO_PROXY without exposing assertions in arguments", async key => {
    vi.stubEnv(key, "******proxy.example:3128");
    vi.stubEnv("NO_PROXY", ".microsoftonline.com");
    const child = fakeCurl({ stdout: '{"access_token":"access-token","token_type":"Bearer"}\n200' });
    const spawn = vi.spyOn(childProcess, "spawn").mockReturnValue(child);
    await expect(main()).resolves.toBe("access-token");
    expect(fetch).not.toHaveBeenCalled();
    const [command, args, options] = spawn.mock.calls[0];
    expect(command).toBe("curl");
    expect(args[0]).toBe("--disable");
    expect(args).not.toContain("--location");
    expect(args).toContain("--max-filesize");
    expect(args).toContain("--data-binary");
    expect(JSON.stringify(args)).not.toContain("oidc-assertion");
    expect(JSON.stringify(args)).not.toContain("proxy-secret");
    expect(child.input).toContain("client_assertion=oidc-assertion");
    expect(options.env).toBeUndefined();
    expect(process.env.NO_PROXY).toBe(".microsoftonline.com");
  });

  it.each([
    [{ status: 0, stdout: "secret provider detail\n302" }, "HTTP 302"],
    [{ status: 0, stdout: "secret provider detail\n401" }, "HTTP 401"],
    [{ status: 63, stdout: "proxy-secret" }, "request failed"],
    [{ status: 0, stdout: `${"x".repeat(65537)}\n200` }, "size limit"],
    [{ status: 0, stdout: "{\n200" }, "valid JSON"],
  ])("fails safely for proxy response %#", async (result, reason) => {
    vi.stubEnv("HTTPS_PROXY", "http://proxy.example");
    vi.spyOn(childProcess, "spawn").mockReturnValue(fakeCurl(result));
    const error = await main().catch(error => error);
    expect(error.message).toContain(reason);
    expect(error.message).not.toMatch(/proxy-secret|provider detail|oidc-assertion/);
    expect(coreMock.setOutput).not.toHaveBeenCalled();
  });

  it("bounds a stalled proxy request without blocking the event loop", async () => {
    vi.useFakeTimers();
    try {
      const child = fakeCurl({ hang: true });
      vi.spyOn(childProcess, "spawn").mockReturnValue(child);
      let settled = false;
      const request = curlRequest("https://login.microsoftonline.com/", [], "secret-input").finally(() => (settled = true));
      request.catch(() => {});
      await vi.advanceTimersByTimeAsync(30_000);
      expect(settled).toBe(false);
      await vi.advanceTimersByTimeAsync(1_001);
      await expect(request).rejects.toThrow("request failed");
      expect(child.kill).toHaveBeenCalledWith("SIGKILL");
    } finally {
      vi.useRealTimers();
    }
  });

  it("stops reading proxy output that exceeds the size limit", async () => {
    const child = fakeCurl({ hang: true });
    vi.spyOn(childProcess, "spawn").mockReturnValue(child);
    const request = curlRequest("https://login.microsoftonline.com/", [], "");
    child.stdout.write(Buffer.alloc(65541));
    await expect(request).rejects.toThrow("response too large");
    expect(child.kill).toHaveBeenCalledWith("SIGKILL");
  });

  it("cancels an oversized fetch body instead of buffering it", async () => {
    const cancel = vi.fn();
    let pulls = 0;
    const body = new ReadableStream({
      pull(controller) {
        pulls++;
        controller.enqueue(new Uint8Array(16384));
      },
      cancel,
    });
    await expect(readBoundedBody(new Response(body))).rejects.toThrow("response too large");
    expect(cancel).toHaveBeenCalled();
    expect(pulls).toBeLessThan(10);
  });

  it("uses a real proxy CONNECT for Entra without sending the assertion to the proxy", async () => {
    const proxy = childProcess.spawn(
      process.execPath,
      [
        "-e",
        `const http = require("node:http");
         const server = http.createServer();
         server.on("connect", (req, socket) => {
           console.log(req.url + " " + JSON.stringify(req.headers));
           socket.end("HTTP/1.1 403 Forbidden\\r\\nContent-Length: 0\\r\\n\\r\\n");
         });
         server.listen(0, "127.0.0.1", () => console.log(server.address().port));`,
      ],
      { stdio: ["ignore", "pipe", "pipe"] }
    );
    try {
      const [ready] = await once(proxy.stdout, "data");
      vi.stubEnv("HTTPS_PROXY", `http://127.0.0.1:${ready.toString().trim()}`);
      const observed = once(proxy.stdout, "data");
      await expect(main()).rejects.toThrow("Entra request failed");
      const [data] = await observed;
      expect(data.toString()).toContain("login.microsoftonline.com:443");
      expect(data.toString()).not.toContain("oidc-assertion");
      expect(coreMock.setOutput).not.toHaveBeenCalled();
    } finally {
      proxy.kill();
    }
  });

  it("honors NO_PROXY with a real curl transport", async () => {
    const server = childProcess.spawn(
      process.execPath,
      [
        "-e",
        `const net = require("node:net");
         const target = net.createServer(socket => {
           console.log("direct");
           socket.destroy();
         });
         target.listen(0, "127.0.0.1", () => console.log(target.address().port));`,
      ],
      { stdio: ["ignore", "pipe", "pipe"] }
    );
    try {
      const [ready] = await once(server.stdout, "data");
      vi.stubEnv("HTTPS_PROXY", "http://127.0.0.1:1");
      vi.stubEnv("NO_PROXY", "127.0.0.1");
      const observed = once(server.stdout, "data");
      await expect(exchange(`https://127.0.0.1:${ready.toString().trim()}/`, new URLSearchParams())).rejects.toThrow("Entra request failed");
      const [data] = await observed;
      expect(data.toString()).toContain("direct");
    } finally {
      server.kill();
    }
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
  ])("normalizes cloud %s and derives its pinned scope", async (cloud, suffix, authority) => {
    vi.stubEnv("GH_AW_OTLP_AZURE_CLOUD", cloud);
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
    await expect(main()).rejects.toThrow("GitHub OIDC assertion request failed");
    await expect(main()).rejects.toThrow("GitHub OIDC assertion is invalid");
    expect(fetch).not.toHaveBeenCalled();
  });

  it("reports safe actionable configuration and HTTP reasons without echoing values or bodies", async () => {
    vi.stubEnv("GH_AW_OTLP_ENDPOINTS", JSON.stringify([{ url: "http://localhost:4318" }, { url: "******evil.example/path?secret=1" }]));
    const configError = await main().catch(error => error);
    expect(configError.message).toContain("GH_AW_OTLP_ENDPOINTS[1].url");
    expect(configError.message).not.toContain("secret");
    vi.stubEnv("GH_AW_OTLP_ENDPOINTS", defaults.GH_AW_OTLP_ENDPOINTS);
    vi.mocked(fetch).mockResolvedValueOnce(new Response("secret provider body", { status: 401 }));
    const httpError = await main().catch(error => error);
    expect(httpError.message).toContain("HTTP 401");
    expect(httpError.message).not.toContain("secret");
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
});
