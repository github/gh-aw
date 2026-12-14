import { describe, expect, it, vi } from "vitest";
import { once } from "node:events";
import fs from "node:fs";
import path from "node:path";
import { randomBytes } from "node:crypto";
import { tokenSource, start } from "./connector_azure_oidc.cjs";
import { startBroker, stopBroker, publishAudit, readToken, serve } from "./connector_credential_broker.cjs";
import { spawn } from "node:child_process";
import { createHash } from "node:crypto";
import os from "node:os";

const env = {
  GH_AW_AZURE_TENANT_ID: "00000000-0000-0000-0000-000000000001",
  GH_AW_AZURE_CLIENT_ID: "00000000-0000-0000-0000-000000000002",
  GH_AW_AZURE_SCOPE: "https://monitor.azure.com/.default",
  ACTIONS_ID_TOKEN_REQUEST_URL: "https://issuer.example/assertion?api-version=2&audience=old",
  ACTIONS_ID_TOKEN_REQUEST_TOKEN: "runner-fixture",
  GH_AW_AZURE_AGENT_ID_REQUIRED: "false",
};
const json = value => new Response(JSON.stringify(value));
const granted = id => ({ token_type: "Bearer", access_token: "access-" + id, expires_in: 3600 });

describe("trusted connector Entra exchange", () => {
  it.each([
    ["public", "login.microsoftonline.com", ""],
    ["usgovernment", "login.microsoftonline.us", "api://sovereign"],
    ["china", "login.chinacloudapi.cn", "api://sovereign"],
  ])("pins %s authority, assertion audience, client and scope", async (cloud, host, audience) => {
    const fetchImpl = vi
      .fn()
      .mockResolvedValueOnce(json({ value: "assertion-fixture" }))
      .mockResolvedValueOnce(json(granted(1)));
    const getToken = tokenSource({ ...env, GH_AW_AZURE_CLOUD: cloud, GH_AW_AZURE_AUDIENCE: audience }, fetchImpl);
    expect(fetchImpl).not.toHaveBeenCalled();
    expect(await getToken()).toBe("access-1");
    const [[url, issue], [authority, exchange]] = fetchImpl.mock.calls;
    expect(new URL(url).searchParams.getAll("audience")).toEqual([audience || "api://AzureADTokenExchange"]);
    expect(new URL(url).searchParams.get("api-version")).toBe("2");
    expect(issue.headers.authorization).toBe(["Bearer", env.ACTIONS_ID_TOKEN_REQUEST_TOKEN].join(" "));
    expect(authority).toBe(`https://${host}/${env.GH_AW_AZURE_TENANT_ID}/oauth2/v2.0/token`);
    expect(exchange.headers).toBeUndefined();
    expect(Object.fromEntries(exchange.body)).toEqual({
      client_id: env.GH_AW_AZURE_CLIENT_ID,
      scope: env.GH_AW_AZURE_SCOPE,
      grant_type: "client_credentials",
      client_assertion_type: "urn:ietf:params:oauth:client-assertion-type:jwt-bearer",
      client_assertion: "assertion-fixture",
    });
    for (const opts of [issue, exchange]) expect(opts).toMatchObject({ redirect: "error", cache: "no-store", credentials: "omit" });
  });

  it("exchanges through a fixed Entra agent identity when GH_AW_AZURE_AGENT_ID is set", async () => {
    const agent = "00000000-0000-0000-0000-0000000000a1";
    const debug = vi.fn();
    const fetchImpl = vi
      .fn()
      .mockResolvedValueOnce(json({ value: "assertion-fixture" }))
      .mockResolvedValueOnce(json({ token_type: "Bearer", access_token: "blueprint-t1", expires_in: 3900 }))
      .mockResolvedValueOnce(json(granted("agent")));
    const getToken = tokenSource({ ...env, GH_AW_AZURE_AGENT_ID: agent, GH_AW_AZURE_AGENT_ID_REQUIRED: "true" }, fetchImpl, Date.now, debug);
    expect(await getToken()).toBe("access-agent");
    const [, [, first], [, second]] = fetchImpl.mock.calls;
    expect(Object.fromEntries(first.body)).toEqual({
      client_id: env.GH_AW_AZURE_CLIENT_ID,
      scope: "api://AzureADTokenExchange/.default",
      grant_type: "client_credentials",
      client_assertion_type: "urn:ietf:params:oauth:client-assertion-type:jwt-bearer",
      client_assertion: "assertion-fixture",
      fmi_path: agent,
    });
    expect(Object.fromEntries(second.body)).toEqual({
      client_id: agent,
      scope: env.GH_AW_AZURE_SCOPE,
      grant_type: "client_credentials",
      client_assertion_type: "urn:ietf:params:oauth:client-assertion-type:jwt-bearer",
      client_assertion: "blueprint-t1",
    });
    expect(debug.mock.calls.flat()).toContain("azure.agent.exchange.success");
    expect(debug.mock.calls.flat().join(" ")).not.toMatch(/blueprint-t1|assertion-fixture|access-agent/);
  });

  it.each([
    ["non-UUID agent", { GH_AW_AZURE_AGENT_ID: "not-a-uuid", GH_AW_AZURE_AGENT_ID_REQUIRED: "true" }],
    ["agent equal to blueprint client", { GH_AW_AZURE_AGENT_ID: env.GH_AW_AZURE_CLIENT_ID.toUpperCase(), GH_AW_AZURE_AGENT_ID_REQUIRED: "true" }],
    ["sovereign cloud", { GH_AW_AZURE_AGENT_ID: "00000000-0000-0000-0000-0000000000a1", GH_AW_AZURE_AGENT_ID_REQUIRED: "true", GH_AW_AZURE_CLOUD: "usgovernment" }],
    [
      "agent resolved equal to an opposite-tier identity",
      { GH_AW_AZURE_AGENT_ID: "00000000-0000-0000-0000-0000000000a1", GH_AW_AZURE_AGENT_ID_REQUIRED: "true", GH_AW_AZURE_PEER_IDS: "00000000-0000-0000-0000-0000000000B9, 00000000-0000-0000-0000-0000000000A1" },
    ],
    ["blueprint resolved equal to an opposite-tier identity", { GH_AW_AZURE_AGENT_ID: "00000000-0000-0000-0000-0000000000a1", GH_AW_AZURE_AGENT_ID_REQUIRED: "true", GH_AW_AZURE_PEER_IDS: env.GH_AW_AZURE_CLIENT_ID }],
    ["plain client resolved equal to an opposite-tier identity", { GH_AW_AZURE_PEER_IDS: ` ${env.GH_AW_AZURE_CLIENT_ID.toUpperCase()} ` }],
    ["oversized peer list", { GH_AW_AZURE_PEER_IDS: "x".repeat(16385) }],
  ])("rejects %s before minting", (_name, extra) => {
    const fetchImpl = vi.fn();
    expect(() => tokenSource({ ...env, ...extra }, fetchImpl)).toThrow(/^Connector Azure credential unavailable;/);
    expect(fetchImpl).not.toHaveBeenCalled();
  });

  it.each([
    ["inherited agent ID on a plain route", { GH_AW_AZURE_AGENT_ID: "00000000-0000-0000-0000-0000000000a1" }],
    ["missing opt-in marker", { GH_AW_AZURE_AGENT_ID_REQUIRED: undefined }],
    ["unknown opt-in marker", { GH_AW_AZURE_AGENT_ID_REQUIRED: "yes" }],
  ])("fails closed on %s instead of choosing an undeclared identity", (_name, extra) => {
    const fetchImpl = vi.fn();
    expect(() => tokenSource({ ...env, ...extra }, fetchImpl)).toThrow(/^Connector Azure credential unavailable;/);
    expect(fetchImpl).not.toHaveBeenCalled();
  });

  it("mints when distinct or unresolved peer identities are configured", async () => {
    const fetchImpl = vi
      .fn()
      .mockResolvedValueOnce(json({ value: "assertion-fixture" }))
      .mockResolvedValueOnce(json({ token_type: "Bearer", access_token: "blueprint-t1", expires_in: 3900 }))
      .mockResolvedValueOnce(json(granted("agent")));
    const get = tokenSource(
      { ...env, GH_AW_AZURE_AGENT_ID: "00000000-0000-0000-0000-0000000000a1", GH_AW_AZURE_AGENT_ID_REQUIRED: "true", GH_AW_AZURE_PEER_IDS: "00000000-0000-0000-0000-0000000000b9,,00000000-0000-0000-0000-0000000000b8" },
      fetchImpl
    );
    expect(await get()).toBe("access-agent");
  });

  it("fails closed without leaking diagnostics when the blueprint hop is refused", async () => {
    const fetchImpl = vi
      .fn()
      .mockResolvedValueOnce(json({ value: "assertion-fixture" }))
      .mockResolvedValueOnce(new Response("AADSTS82001 private diagnostic", { status: 400 }));
    const get = tokenSource({ ...env, GH_AW_AZURE_AGENT_ID: "00000000-0000-0000-0000-0000000000a1", GH_AW_AZURE_AGENT_ID_REQUIRED: "true" }, fetchImpl);
    await expect(get()).rejects.toThrow(/^Connector Azure credential unavailable; check federation, scope, and job OIDC permission$/);
    expect(fetchImpl).toHaveBeenCalledTimes(2);
  });

  it.each([
    ["resolved empty", { GH_AW_AZURE_AGENT_ID: "", GH_AW_AZURE_AGENT_ID_REQUIRED: "true" }],
    ["missing", { GH_AW_AZURE_AGENT_ID_REQUIRED: "true" }],
  ])("fails closed instead of using the blueprint when a required agent ID is %s", async (_name, extra) => {
    const fetchImpl = vi.fn();
    expect(() => tokenSource({ ...env, ...extra }, fetchImpl)).toThrow(/^Connector Azure credential unavailable;/);
    expect(fetchImpl).not.toHaveBeenCalled();
    await expect(start({ ...env, ...extra, GITHUB_OUTPUT: "/dev/null", GH_AW_CONNECTOR_BROKER_TIMEOUT_MINUTES: "1" })).rejects.toThrow(/^Connector Azure credential unavailable;/);
  });

  it.each([
    ["missing token_type", { access_token: "blueprint-t1", expires_in: 3600 }],
    ["non-bearer token_type", { token_type: "pop", access_token: "blueprint-t1", expires_in: 3600 }],
    ["missing access_token", { token_type: "Bearer", expires_in: 3600 }],
  ])("rejects a blueprint hop with %s without calling the agent hop", async (_name, body) => {
    const fetchImpl = vi
      .fn()
      .mockResolvedValueOnce(json({ value: "assertion-fixture" }))
      .mockResolvedValueOnce(json(body));
    const get = tokenSource({ ...env, GH_AW_AZURE_AGENT_ID: "00000000-0000-0000-0000-0000000000a1", GH_AW_AZURE_AGENT_ID_REQUIRED: "true" }, fetchImpl);
    await expect(get()).rejects.toThrow(/^Connector Azure credential unavailable;/);
    expect(fetchImpl).toHaveBeenCalledTimes(2);
  });

  it.each([
    ["refused", new Response("AADSTS700016 private diagnostic", { status: 400 })],
    ["malformed", json({ token_type: "Bearer", access_token: "access-agent", expires_in: "soon" })],
  ])("fails closed and never serves the blueprint token when the agent hop is %s", async (_name, response) => {
    const fetchImpl = vi
      .fn()
      .mockResolvedValueOnce(json({ value: "assertion-fixture" }))
      .mockResolvedValueOnce(json({ token_type: "Bearer", access_token: "blueprint-t1", expires_in: 3600 }))
      .mockResolvedValueOnce(response);
    const get = tokenSource({ ...env, GH_AW_AZURE_AGENT_ID: "00000000-0000-0000-0000-0000000000a1", GH_AW_AZURE_AGENT_ID_REQUIRED: "true" }, fetchImpl);
    const error = await get().catch(e => e);
    expect(error.message).toMatch(/^Connector Azure credential unavailable;/);
    expect(error.message).not.toMatch(/blueprint-t1|AADSTS/);
    expect(fetchImpl).toHaveBeenCalledTimes(3);
  });

  it("renews through both hops using the agent token lifetime, not the blueprint token", async () => {
    let time = 0;
    let round = 0;
    const fetchImpl = vi.fn(async (_url, init) => {
      if (init.method === "GET") return json({ value: "assertion-" + ++round });
      const body = Object.fromEntries(init.body);
      if (body.fmi_path) return json({ token_type: "Bearer", access_token: "blueprint-" + round, expires_in: 120 });
      expect(body.client_assertion).toBe("blueprint-" + round);
      return json(granted("agent-" + round));
    });
    const get = tokenSource({ ...env, GH_AW_AZURE_AGENT_ID: "00000000-0000-0000-0000-0000000000a1", GH_AW_AZURE_AGENT_ID_REQUIRED: "true" }, fetchImpl, () => time);
    expect(await get()).toBe("access-agent-1");
    time += (3600 - 61) * 1000;
    expect(await get()).toBe("access-agent-1");
    expect(fetchImpl).toHaveBeenCalledTimes(3);
    time += 2000;
    expect(await get()).toBe("access-agent-2");
    expect(fetchImpl).toHaveBeenCalledTimes(6);
    expect(Object.fromEntries(fetchImpl.mock.calls[4][1].body).fmi_path).toBe("00000000-0000-0000-0000-0000000000a1");
  });

  it("reuses a healthy token, coalesces renewal, and never falls back to expired credentials", async () => {
    let time = 0;
    let issued = 0;
    const fetchImpl = vi.fn(async (_url, init) => {
      if (init.method === "GET") return json({ value: "assertion-" + ++issued });
      if (issued === 3) return new Response("sensitive provider diagnostic", { status: 401 });
      return json(granted(issued));
    });
    const get = tokenSource(env, fetchImpl, () => time);
    expect(await Promise.all([get(), get()])).toEqual(["access-1", "access-1"]);
    time += (3600 - 61) * 1000;
    expect(await get()).toBe("access-1");
    expect(fetchImpl).toHaveBeenCalledTimes(2);
    time += 1000;
    expect(await Promise.all([get(), get()])).toEqual(["access-2", "access-2"]);
    time += 3600 * 1000;
    await expect(get()).rejects.toThrow(/^Connector Azure credential unavailable;/);
    expect(await get()).toBe("access-4");
    expect(fetchImpl).toHaveBeenCalledTimes(8);
  });

  it.each([
    [60, 54000],
    [30, 27000],
    [600, 540000],
  ])("renews a %ss token at %sms, before expiry", async (lifetime, refreshAt) => {
    let time = 0;
    let issued = 0;
    const fetchImpl = vi.fn(async (_url, init) => (init.method === "GET" ? json({ value: "assertion-" + ++issued }) : json({ token_type: "Bearer", access_token: "access-" + issued, expires_in: lifetime })));
    const get = tokenSource(env, fetchImpl, () => time);
    expect(await get()).toBe("access-1");
    time = refreshAt - 1;
    expect(await get()).toBe("access-1");
    time = refreshAt;
    expect(await get()).toBe("access-2");
    expect(fetchImpl).toHaveBeenCalledTimes(4);
  });

  it("measures lifetime from the grant request so a slow exchange renews early", async () => {
    let time = 0;
    let issued = 0;
    const fetchImpl = vi.fn(async (_url, init) => {
      if (init.method === "GET") return json({ value: "assertion-" + ++issued });
      time += 20000;
      return json({ token_type: "Bearer", access_token: "access-" + issued, expires_in: 3600 });
    });
    const get = tokenSource(env, fetchImpl, () => time);
    expect(await get()).toBe("access-1");
    time = (3600 - 60) * 1000 - 1;
    expect(await get()).toBe("access-1");
    time += 1;
    expect(await get()).toBe("access-2");
  });

  it("serves renewed tokens over the broker socket and never a stale one when renewal fails", async () => {
    vi.useFakeTimers({ toFake: ["Date"] });
    const socketPath = process.platform === "win32" ? `\\\\.\\pipe\\gh-aw-broker-${randomBytes(6).toString("hex")}` : path.join(os.tmpdir(), `gh-aw-broker-${randomBytes(6).toString("hex")}.sock`);
    let issued = 0;
    const fetchImpl = vi.fn(async (_url, init) => {
      if (init.method === "GET") return json({ value: "assertion-" + ++issued });
      if (issued === 3) throw new Error("entra unavailable");
      return json({ token_type: "Bearer", access_token: "access-" + issued, expires_in: 60 });
    });
    const server = serve(socketPath, tokenSource(env, fetchImpl));
    try {
      await once(server, "listening");
      expect(await readToken(socketPath)).toBe("access-1");
      vi.setSystemTime(Date.now() + 53000);
      expect(await readToken(socketPath)).toBe("access-1");
      vi.setSystemTime(Date.now() + 1000);
      expect(await readToken(socketPath)).toBe("access-2");
      vi.setSystemTime(Date.now() + 60000);
      await expect(readToken(socketPath)).rejects.toThrow(/^Connector credential broker unavailable/);
      expect(await readToken(socketPath)).toBe("access-4");
    } finally {
      server.close();
      vi.useRealTimers();
    }
  });

  it("records the agent hop through the default broker debug path", async () => {
    const write = vi.spyOn(fs, "writeSync").mockImplementation(() => 0);
    vi.stubEnv("GH_AW_CONNECTOR_BROKER_DEBUG", "1");
    try {
      const fetchImpl = vi
        .fn()
        .mockResolvedValueOnce(json({ value: "assertion-fixture" }))
        .mockResolvedValueOnce(json({ token_type: "Bearer", access_token: "blueprint-t1", expires_in: 3900 }))
        .mockResolvedValueOnce(json(granted("agent")));
      expect(await tokenSource({ ...env, GH_AW_AZURE_AGENT_ID: "00000000-0000-0000-0000-0000000000a1", GH_AW_AZURE_AGENT_ID_REQUIRED: "true" }, fetchImpl)()).toBe("access-agent");
      const logged = write.mock.calls.filter(([fd]) => fd === 3).map(([, line]) => String(line).trim());
      expect(logged).toEqual(expect.arrayContaining(["azure.agent.exchange.start", "azure.agent.exchange.success", "azure.exchange.success"]));
    } finally {
      vi.unstubAllEnvs();
      write.mockRestore();
    }
  });

  it("reports only fixed events for successful and failed exchanges", async () => {
    let time = 0;
    const debug = vi.fn();
    const fetchImpl = vi
      .fn()
      .mockResolvedValueOnce(json({ value: "assertion-private" }))
      .mockResolvedValueOnce(json(granted("private")))
      .mockRejectedValueOnce(new Error("provider-private-diagnostic"));
    const get = tokenSource(env, fetchImpl, () => time, debug);
    expect(await Promise.all([get(), get()])).toEqual(["access-private", "access-private"]);
    expect(await get()).toBe("access-private");
    time += 3600 * 1000;
    await expect(get()).rejects.toThrow("unavailable");
    expect(debug.mock.calls.flat()).toEqual([
      "token.renew.start",
      "azure.assertion.start",
      "token.renew.join",
      "azure.assertion.success",
      "azure.exchange.start",
      "azure.exchange.success",
      "token.renew.success",
      "token.cache.hit",
      "token.renew.start",
      "azure.assertion.start",
      "azure.exchange.failed",
      "token.renew.failed",
    ]);
  });

  it.skipIf(process.platform === "win32")("collects timestamped broker activity without serializing untrusted data", async () => {
    const root = fs.mkdtempSync(path.join(os.tmpdir(), "broker-test-"));
    const output = path.join(root, "output");
    const fixture = path.join(root, "fixture.cjs");
    const broker = path.resolve("connector_credential_broker.cjs");
    fs.writeFileSync(fixture, `const b = require(${JSON.stringify(broker)}); b.runBroker(process.argv[3], b.renewableToken(async () => ({ value: "private-token", expiresAt: Date.now() + 60000 })), Number(process.argv[4]));`);
    const job = { RUNNER_TEMP: root, GITHUB_OUTPUT: output, RUNNER_TRACKING_ID: "private-job-id", GH_AW_CONNECTOR_BROKER_TIMEOUT_MINUTES: "30" };
    let child;
    try {
      child = await startBroker(fixture, job, [], true);
      const directory = fs.readFileSync(output, "utf8").match(/^directory=(.+)\n$/u)[1];
      expect(await readToken(path.join(directory, "token.sock"))).toBe("private-token");
      expect(await readToken(path.join(directory, "token.sock"))).toBe("private-token");
      fs.appendFileSync(
        path.join(directory, "azure_token_broker.jsonl"),
        JSON.stringify({ event: "azure.exchange.success", timestamp: "2026-01-01T00:00:00.000Z", secret: "private-field" }) + "\n" + JSON.stringify({ event: "private-user-string", timestamp: "2026-01-01T00:00:00.000Z" }) + "\n"
      );
      publishAudit({ ...job, GH_AW_CONNECTOR_AUDIT_DIRECTORY_0: directory });
      const auditOutput = fs.readFileSync(output, "utf8").match(/^path=(.+)$/mu)[1];
      const exited = once(child, "exit");
      stopBroker({ ...job, GH_AW_CONNECTOR_BROKER_DIRECTORY: directory });
      await exited;
      child = undefined;
      const serialized = fs.readFileSync(auditOutput, "utf8");
      const records = serialized
        .trim()
        .split("\n")
        .map(line => JSON.parse(line));
      expect(records.map(record => record.event)).toEqual(expect.arrayContaining(["broker.ready", "broker.request", "token.renew.start", "token.renew.success", "token.cache.hit"]));
      for (const record of records) {
        expect(Object.keys(record).sort()).toEqual(["event", "timestamp"]);
        expect(new Date(record.timestamp).toISOString()).toBe(record.timestamp);
      }
      for (const value of ["private-token", "private-field", "private-user-string", job.RUNNER_TRACKING_ID, directory]) expect(serialized).not.toContain(value);
    } finally {
      if (child) {
        const exited = once(child, "exit");
        child.kill();
        await exited;
      }
      fs.rmSync(root, { recursive: true, force: true });
    }
  });

  it.skipIf(process.platform === "win32")("does not publish unselected or unsafe broker directories", () => {
    const root = fs.mkdtempSync(path.join(os.tmpdir(), "broker-test-"));
    const output = path.join(root, "output");
    const job = { RUNNER_TEMP: root, GITHUB_OUTPUT: output, RUNNER_TRACKING_ID: "job-a" };
    try {
      publishAudit({ ...job, GH_AW_CONNECTOR_AUDIT_DIRECTORY_0: "" });
      expect(fs.existsSync(output)).toBe(false);
      expect(() => publishAudit({ ...job, GH_AW_CONNECTOR_AUDIT_DIRECTORY_0: root })).toThrow("unavailable");
      expect(fs.existsSync(output)).toBe(false);
    } finally {
      fs.rmSync(root, { recursive: true, force: true });
    }
  });

  it.skipIf(process.platform === "win32")("bounds multiple broker logs and rejects symlinked audit files", () => {
    const root = fs.mkdtempSync(path.join(os.tmpdir(), "broker-test-"));
    const output = path.join(root, "output");
    const tracking = "job-a";
    const job = { RUNNER_TEMP: root, GITHUB_OUTPUT: output, RUNNER_TRACKING_ID: tracking };
    const prefix = "aw-" + createHash("sha256").update(tracking).digest("hex").slice(0, 16) + "-";
    const record = JSON.stringify({ event: "azure.exchange.success", timestamp: "2026-01-01T00:00:00.000Z" }) + "\n";
    try {
      const directories = Array.from({ length: 5 }, () => {
        const directory = fs.mkdtempSync(path.join(root, prefix));
        fs.writeFileSync(path.join(directory, "azure_token_broker.jsonl"), record.repeat(4096), { mode: 0o600 });
        return directory;
      });
      const inputs = Object.fromEntries(directories.map((directory, i) => [`GH_AW_CONNECTOR_AUDIT_DIRECTORY_${i}`, directory]));
      publishAudit({ ...job, ...inputs });
      const auditOutput = fs.readFileSync(output, "utf8").match(/^path=(.+)$/mu)[1];
      const published = fs.readFileSync(auditOutput, "utf8");
      expect(Buffer.byteLength(published)).toBeLessThanOrEqual(1024 * 1024);
      expect(published).toContain('"event":"broker.audit.truncated"');
      fs.unlinkSync(output);
      fs.unlinkSync(path.join(directories[0], "azure_token_broker.jsonl"));
      fs.symlinkSync(path.join(directories[1], "azure_token_broker.jsonl"), path.join(directories[0], "azure_token_broker.jsonl"));
      expect(() => publishAudit({ ...job, ...inputs })).toThrow();
      expect(fs.existsSync(output)).toBe(false);
    } finally {
      fs.rmSync(root, { recursive: true, force: true });
    }
  });

  it.skipIf(process.platform === "win32").each([
    ["DEBUG", "connector:credential-broker", true],
    ["RUNNER_DEBUG", "1", true],
    ["ACTIONS_RUNNER_DEBUG", "true", true],
    ["RUNNER_DEBUG", "0", false],
    ["ACTIONS_RUNNER_DEBUG", "false", false],
    ["DEBUG", "unrelated:*", false],
  ])("replays only approved detached broker debug events with %s=%s", async (debugKey, debugValue, enabled) => {
    const root = fs.mkdtempSync(path.join(os.tmpdir(), "broker-test-"));
    const fixture = path.join(root, "fixture.cjs");
    const output = path.join(root, "output");
    const broker = path.resolve("connector_credential_broker.cjs");
    fs.writeFileSync(fixture, `const b = require(${JSON.stringify(broker)}); b.runBroker(process.argv[3], b.renewableToken(async () => ({ value: "access-private", expiresAt: Date.now() + 60000 })), Number(process.argv[4]));`);
    const job = { RUNNER_TEMP: root, GITHUB_OUTPUT: output, RUNNER_TRACKING_ID: "job-a", GH_AW_CONNECTOR_BROKER_TIMEOUT_MINUTES: "30" };
    vi.stubEnv("DEBUG", "");
    vi.stubEnv("RUNNER_DEBUG", "");
    vi.stubEnv("ACTIONS_RUNNER_DEBUG", "");
    vi.stubEnv(debugKey, debugValue);
    const stderr = vi.spyOn(process.stderr, "write").mockImplementation(() => true);
    let child;
    try {
      child = await startBroker(fixture, job, []);
      const directory = fs.readFileSync(output, "utf8").match(/^directory=(.+)\n$/u)[1];
      expect(await readToken(path.join(directory, "token.sock"))).toBe("access-private");
      expect(await readToken(path.join(directory, "token.sock"))).toBe("access-private");
      const debugFile = path.join(directory, "token-broker.log");
      expect(fs.existsSync(debugFile)).toBe(enabled);
      if (enabled) fs.appendFileSync(debugFile, "private-provider-response\n::warning::private-command\n");
      const exited = once(child, "exit");
      stopBroker({ ...job, GH_AW_CONNECTOR_BROKER_DIRECTORY: directory });
      await exited;
      child = undefined;
      const logs = stderr.mock.calls.map(call => String(call[0])).join("");
      for (const event of ["broker.started", "broker.ready", "broker.request", "token.renew.start", "token.renew.success", "token.cache.hit"]) {
        if (enabled) expect(logs).toContain(event);
        else expect(logs).not.toContain(event);
      }
      for (const secret of ["access-private", "private-provider-response", "::warning::", job.RUNNER_TRACKING_ID, directory]) expect(logs).not.toContain(secret);
      expect(fs.existsSync(directory)).toBe(false);
    } finally {
      if (child) {
        const exited = once(child, "exit");
        child.kill();
        await exited;
      }
      stderr.mockRestore();
      vi.unstubAllEnvs();
      fs.rmSync(root, { recursive: true, force: true });
    }
  });

  it.skipIf(process.platform === "win32")("removes debug files when the broker expires before teardown", async () => {
    const root = fs.mkdtempSync(path.join(os.tmpdir(), "broker-test-"));
    const fixture = path.join(root, "fixture.cjs");
    const output = path.join(root, "output");
    const broker = path.resolve("connector_credential_broker.cjs");
    fs.writeFileSync(fixture, `require(${JSON.stringify(broker)}).runBroker(process.argv[3], async () => "unused", Date.now() + 1000);`);
    const job = { RUNNER_TEMP: root, GITHUB_OUTPUT: output, RUNNER_TRACKING_ID: "job-a", GH_AW_CONNECTOR_BROKER_TIMEOUT_MINUTES: "30" };
    vi.stubEnv("DEBUG", "connector:credential-broker");
    const stderr = vi.spyOn(process.stderr, "write").mockImplementation(() => true);
    try {
      const child = await startBroker(fixture, job, []);
      const directory = fs.readFileSync(output, "utf8").match(/^directory=(.+)\n$/u)[1];
      await once(child, "exit");
      expect(fs.existsSync(path.join(directory, "token-broker.log"))).toBe(true);
      stopBroker({ ...job, GH_AW_CONNECTOR_BROKER_DIRECTORY: directory });
      expect(fs.existsSync(directory)).toBe(false);
    } finally {
      stderr.mockRestore();
      vi.unstubAllEnvs();
      fs.rmSync(root, { recursive: true, force: true });
    }
  });

  it.each([undefined, 0, -1, "Infinity", "", [100], [], null])("rejects malformed or absent expires_in (%j)", async expiry => {
    const fetchImpl = vi
      .fn()
      .mockResolvedValueOnce(json({ value: "assertion" }))
      .mockResolvedValueOnce(json({ ...granted(1), expires_in: expiry }));
    await expect(tokenSource(env, fetchImpl)()).rejects.toThrow("unavailable");
  });
  it.each([
    { GH_AW_AZURE_TENANT_ID: "../outside" },
    { GH_AW_AZURE_CLIENT_ID: "not-an-id" },
    { GH_AW_AZURE_SCOPE: "https://example.invalid/.default another/.default" },
    { GH_AW_AZURE_CLOUD: "other.example" },
    { ACTIONS_ID_TOKEN_REQUEST_TOKEN: undefined },
    { ACTIONS_ID_TOKEN_REQUEST_URL: "http://insecure.example" },
  ])("rejects invalid routing before any request", override => {
    const fetchImpl = vi.fn();
    expect(() => tokenSource({ ...env, ...override }, fetchImpl)).toThrow("unavailable");
    expect(fetchImpl).not.toHaveBeenCalled();
  });
  it("fails closed on redirect, oversized response, or malformed assertion", async () => {
    for (const response of [new Response("", { status: 307 }), json({ value: "a".repeat(65537) }), json({ value: "\r\nheader" })]) {
      const fetchImpl = vi.fn().mockResolvedValueOnce(response);
      await expect(tokenSource(env, fetchImpl)()).rejects.toThrow("unavailable");
      expect(fetchImpl).toHaveBeenCalledTimes(1);
    }
  });

  it.skipIf(process.platform === "win32").each([undefined, "/etc/company-ca.pem"])("passes only approved environment to the broker (extra CA: %s)", async extraCA => {
    const root = path.resolve(".az-" + randomBytes(4).toString("hex"));
    fs.mkdirSync(root, { mode: 0o700 });
    const fixture = path.join(root, "broker.cjs");
    const observed = path.join(root, "observed.json");
    const output = path.join(root, "output");
    fs.writeFileSync(fixture, `require("node:fs").writeFileSync(${JSON.stringify(observed)}, JSON.stringify({ env: process.env, execArgv: process.execArgv })); process.send("ready");`);
    const job = {
      RUNNER_TEMP: root,
      GITHUB_OUTPUT: output,
      RUNNER_TRACKING_ID: "job-a",
      GH_AW_CONNECTOR_BROKER_TIMEOUT_MINUTES: "30",
      ALLOWED: "allowed-value",
      NODE_EXTRA_CA_CERTS: extraCA,
      NODE_OPTIONS: "--require=nonexistent-preload",
      NODE_PATH: "untrusted-modules",
      UNRELATED_SECRET: "secret-value",
    };
    vi.stubEnv("PARENT_SECRET", "parent-secret");
    vi.stubEnv("NODE_OPTIONS", "--require=nonexistent-parent-preload");
    try {
      const child = await startBroker(fixture, job, ["ALLOWED"]);
      if (child.exitCode === null && child.signalCode === null) await once(child, "exit");
      const result = JSON.parse(fs.readFileSync(observed, "utf8"));
      expect(result.env).toEqual({
        ALLOWED: "allowed-value",
        RUNNER_TRACKING_ID: "job-a",
        ...(extraCA === undefined ? {} : { NODE_EXTRA_CA_CERTS: extraCA }),
      });
      expect(result.execArgv).toEqual([]);
    } finally {
      vi.unstubAllEnvs();
      fs.rmSync(root, { recursive: true, force: true });
    }
  });

  it.skipIf(process.platform === "win32")("starts a private broker with no identity fetch or token in files or step outputs", async () => {
    const root = path.resolve(".az-" + randomBytes(4).toString("hex"));
    fs.mkdirSync(root, { mode: 0o700 });
    let proc;
    try {
      const output = path.join(root, "output");
      const job = { RUNNER_TEMP: root, GITHUB_OUTPUT: output, RUNNER_TRACKING_ID: "job-a", GH_AW_CONNECTOR_BROKER_TIMEOUT_MINUTES: "30" };
      for (const invalid of [{ RUNNER_TRACKING_ID: "" }, { RUNNER_TRACKING_ID: " " }, { GH_AW_CONNECTOR_BROKER_TIMEOUT_MINUTES: "" }, { GH_AW_CONNECTOR_BROKER_TIMEOUT_MINUTES: "7201" }]) {
        await expect(start({ ...env, ...job, ...invalid })).rejects.toThrow("unavailable");
        expect(fs.readdirSync(root)).toEqual([]);
      }
      proc = await start({ ...env, ...job });
      const directory = fs.readFileSync(output, "utf8").match(/^directory=(.+)\n$/u)[1];
      expect(path.dirname(directory)).toBe(root);
      expect(fs.statSync(directory).mode & 0o077).toBe(0);
      expect(fs.readdirSync(directory).sort()).toEqual(["azure_token_broker.jsonl", "token.sock"]);
      expect(fs.readFileSync(path.join(directory, "azure_token_broker.jsonl"), "utf8")).not.toContain(env.ACTIONS_ID_TOKEN_REQUEST_TOKEN);
      const socket = fs.lstatSync(path.join(directory, "token.sock"));
      expect(socket.isSocket()).toBe(true);
      expect(socket.mode & 0o077).toBe(0);
      const stopEnv = { ...job, GH_AW_CONNECTOR_BROKER_DIRECTORY: directory };
      expect(() => stopBroker({ ...stopEnv, RUNNER_TRACKING_ID: "job-b" })).toThrow();
      expect(() => stopBroker({ ...stopEnv, GH_AW_CONNECTOR_BROKER_DIRECTORY: path.join(root, "unrelated") })).toThrow();
      const link = directory.slice(0, -6) + "symlnk";
      fs.symlinkSync(directory, link);
      expect(() => stopBroker({ ...stopEnv, GH_AW_CONNECTOR_BROKER_DIRECTORY: link })).toThrow();
      const exited = once(proc, "exit");
      stopBroker(stopEnv);
      await exited;
      proc = undefined;
      expect(fs.existsSync(directory)).toBe(false);
      stopBroker(stopEnv);
    } finally {
      if (proc) {
        const exited = once(proc, "exit");
        proc.kill();
        await exited;
      }
      fs.rmSync(root, { recursive: true, force: true });
    }
  });

  it.skipIf(process.platform === "win32")("automatically retires a serving broker at its original deadline", async () => {
    const tracking = "tracked-job";
    const prefix = "aw-" + createHash("sha256").update(tracking).digest("hex").slice(0, 16) + "-";
    const dir = fs.mkdtempSync(path.resolve(prefix));
    const socket = path.join(dir, "token.sock");
    const child = spawn(
      process.execPath,
      [
        "-e",
        `
      require("./connector_credential_broker.cjs").runBroker(process.argv[1], async () => "bounded-credential", Date.now() + 1000)
    `,
        socket,
      ],
      { env: { RUNNER_TRACKING_ID: tracking }, stdio: ["ignore", "ignore", "ignore", "ipc"] }
    );
    const exited = once(child, "exit");
    try {
      expect((await Promise.race([once(child, "message"), exited]))[0]).toBe("ready");
      expect(await readToken(socket)).toBe("bounded-credential");
      expect(await exited).toEqual([0, null]);
      expect(fs.existsSync(dir)).toBe(false);
      await expect(readToken(socket)).rejects.toThrow("unavailable");
    } finally {
      if (child.exitCode === null && child.signalCode === null) child.kill();
      fs.rmSync(dir, { recursive: true, force: true });
    }
  });
});
