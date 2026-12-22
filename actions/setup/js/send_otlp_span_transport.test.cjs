import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { createRequire } from "module";
import { Worker } from "worker_threads";
import childProcess from "child_process";
import fs from "fs";

const require = createRequire(import.meta.url);
const { sendOTLPSpan } = require("./send_otlp_span.cjs");
const { MAX_OTLP_RESPONSE_BYTES } = require("./otlp_response.cjs");
// Preload the lazy encoder before the readFileSync mock prevents Node from loading it.
require("./otlp_protobuf.cjs");
const realSpawnSync = childProcess.spawnSync;
let spawn, warn, append;

beforeEach(() => {
  for (const key of ["HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy", "ALL_PROXY", "all_proxy", "OTEL_EXPORTER_OTLP_TRACES_PROTOCOL", "OTEL_EXPORTER_OTLP_LOGS_PROTOCOL"]) vi.stubEnv(key, "");
  vi.stubEnv("HTTPS_PROXY", "http://proxy.invalid");
  vi.stubEnv("OTEL_EXPORTER_OTLP_PROTOCOL", "http/json");
  vi.spyOn(fs, "mkdirSync").mockImplementation(() => {});
  vi.spyOn(fs, "readFileSync").mockImplementation(() => {
    throw new Error("No prior failures");
  });
  vi.spyOn(fs, "writeFileSync").mockImplementation(() => {});
  append = vi.spyOn(fs, "appendFileSync").mockImplementation(() => {});
  warn = vi.spyOn(global.core, "warning").mockImplementation(() => {});
  spawn = vi.spyOn(childProcess, "spawnSync");
});

afterEach(() => {
  vi.restoreAllMocks();
  vi.unstubAllEnvs();
  vi.unstubAllGlobals();
});

function overflow(headers) {
  return {
    status: null,
    error: Object.assign(new Error("spawnSync curl ENOBUFS"), { code: "ENOBUFS" }),
    // A truncated body is not a trusted status channel, even with a valid suffix.
    stdout: Buffer.from(headers + "arbitrary collector body\n200\napplication/json"),
    stderr: Buffer.alloc(0),
  };
}

function runCurlWithoutProxy(command, args, options) {
  const curlArgs = args[0] === "--disable" ? ["--disable", "--noproxy", "*", ...args.slice(1)] : ["--noproxy", "*", ...args];
  return realSpawnSync(command, curlArgs, options);
}

describe("bounded curl response status", () => {
  it.each(["traces", "logs"].flatMap(signal => ["http/json", "http/protobuf"].map(protocol => [signal, protocol])))("does not retry oversized known-2xx %s %s exports", async (signal, protocol) => {
    vi.stubEnv("OTEL_EXPORTER_OTLP_PROTOCOL", protocol);
    spawn.mockReturnValue(overflow("HTTP/2 200\r\ncontent-type: application/json\r\n\r\n"));
    await expect(sendOTLPSpan("https://collector.invalid", {}, { signal, skipJSONL: true, baseDelayMs: 1 })).resolves.toBe(false);
    expect(spawn).toHaveBeenCalledOnce();
    expect(warn.mock.calls[0][0]).toContain("acceptance unknown");
    expect(append.mock.calls[0][1]).toContain('"status":200');
    const args = spawn.mock.calls[0][1];
    expect(args).toContain("--suppress-connect-headers");
    expect(args.slice(args.indexOf("--dump-header") + 1, args.indexOf("--dump-header") + 2)).toEqual(["-"]);
    expect(spawn.mock.calls[0][2].stdio).toEqual(["pipe", "pipe", "pipe"]);
    expect(spawn.mock.calls[0][2].maxBuffer).toBeLessThan(2 * MAX_OTLP_RESPONSE_BYTES);
  });

  it.each([401, 403, 503])("preserves oversized HTTP %s retry policy", async status => {
    spawn.mockReturnValue(overflow(`HTTP/1.1 ${status} Error\r\nContent-Type: text/plain\r\n\r\n`));
    await expect(sendOTLPSpan("https://collector.invalid", {}, { skipJSONL: true, baseDelayMs: 1 })).resolves.toBe(false);
    expect(spawn).toHaveBeenCalledTimes(status === 503 ? 3 : 1);
    expect(append.mock.calls[0][1]).toContain(`"status":${status}`);
    expect(warn.mock.calls[0][0]).toContain(status === 503 ? "retrying" : "authorization failed");
    expect(JSON.stringify(warn.mock.calls)).not.toContain("acceptance unknown");
  });

  it.each([0, 200, 401, 403, 503])("preserves known HTTP %s status if the subprocess deadline is reached", async status => {
    spawn.mockReturnValue({
      status: null,
      error: Object.assign(new Error("spawnSync curl ETIMEDOUT"), { code: "ETIMEDOUT" }),
      stdout: Buffer.from(status ? `HTTP/1.1 ${status} Response\r\n\r\n{}\n200\napplication/json` : "untrusted body\n200\napplication/json"),
      stderr: Buffer.alloc(0),
    });
    await expect(sendOTLPSpan("https://collector.invalid", {}, { skipJSONL: true, baseDelayMs: 1 })).resolves.toBe(false);
    expect(spawn).toHaveBeenCalledTimes(status === 0 || status === 503 ? 3 : 1);
    if (status) expect(append.mock.calls[0][1]).toContain(`"status":${status}`);
    else expect(append.mock.calls[0][1]).not.toContain('"status"');
    expect(JSON.stringify(warn.mock.calls)).toContain(status === 200 ? "acceptance unknown" : status === 401 || status === 403 ? "authorization failed" : "retrying");
  });

  it.each(["", "HTTP/1.1 200 OK\r\nContent-Type: application/json", "HTTP/1.1 100 Continue\r\n\r\n", "HTTP/1.1 302 Found\r\nLocation: /next\r\n\r\nHTTP/1.1 200", "HTTP/1.1 302 Found\r\nLocation: /next\r\n\r\nHTTP/1.1 503"])(
    "never treats unknown or incomplete final status as success: %j",
    async headers => {
      spawn.mockReturnValue(overflow(headers));
      await sendOTLPSpan("https://collector.invalid", {}, { skipJSONL: true, baseDelayMs: 1 });
      expect(spawn).toHaveBeenCalledTimes(3);
      expect(JSON.stringify(warn.mock.calls)).not.toContain("acceptance unknown");
      expect(append).toHaveBeenCalledOnce();
    }
  );

  it.each([200, 401, 403, 503])("does not interpret HTTP-looking body bytes after final HTTP %s headers", async status => {
    spawn.mockReturnValue(overflow(`HTTP/1.1 ${status} Response\r\n\r\nHTTP/1.1 200 OK\r\n\r\nHTTP/1.1 503`));
    await sendOTLPSpan("https://collector.invalid", {}, { skipJSONL: true, baseDelayMs: 1 });
    expect(spawn).toHaveBeenCalledTimes(status === 503 ? 3 : 1);
    expect(append.mock.calls[0][1]).toContain(`"status":${status}`);
    expect(JSON.stringify(warn.mock.calls)).toContain(status === 200 ? "acceptance unknown" : status === 503 ? "retrying" : "authorization failed");
  });

  it("preserves non-bearer redirect handling and reads the final response headers", async () => {
    spawn.mockReturnValue(overflow("HTTP/1.1 302 Found\r\nLocation: /next\r\n\r\nHTTP/1.1 100 Continue\r\n\r\nHTTP/2 503\r\n\r\n"));
    await expect(sendOTLPSpan("https://collector.invalid", {}, { skipJSONL: true, baseDelayMs: 1 })).resolves.toBe(false);
    expect(spawn).toHaveBeenCalledTimes(3);
    expect(spawn.mock.calls[0][1][0]).not.toBe("--disable");
    expect(spawn.mock.calls[0][1]).toContain("--location");
    expect(append.mock.calls[0][1]).toContain('"status":503');
    expect(warn.mock.calls[0][0]).toContain("retrying");
  });

  it("rejects bearer-authenticated redirects without parsing subsequent headers", async () => {
    vi.stubEnv("OTEL_EXPORTER_OTLP_HEADERS", ["Authorization=Bearer", "credential"].join("%20"));
    spawn.mockReturnValue(overflow("HTTP/1.1 302 Found\r\nLocation: /next\r\n\r\nHTTP/1.1 100 Continue\r\n\r\nHTTP/2 503\r\n\r\n"));
    await expect(sendOTLPSpan("https://collector.invalid", {}, { skipJSONL: true, baseDelayMs: 1 })).resolves.toBe(false);
    expect(spawn).toHaveBeenCalledOnce();
    expect(spawn.mock.calls[0][1][0]).toBe("--disable");
    expect(spawn.mock.calls[0][1]).not.toContain("--location");
    expect(append.mock.calls[0][1]).toContain('"status":302');
    expect(warn.mock.calls[0][0]).toContain("redirect rejected");
  });

  it.each(["http/json", "http/protobuf"].flatMap(protocol => [false, true].flatMap(redirect => [false, true].map(partial => [protocol, redirect, partial]))))(
    "handles real curl %s response bodies (redirect: %s, partial rejection: %s)",
    async (protocol, redirect, partial) => {
      vi.stubEnv("OTEL_EXPORTER_OTLP_PROTOCOL", protocol);
      const type = protocol === "http/json" ? "application/json" : "application/x-protobuf";
      const body = protocol === "http/json" ? Buffer.from(partial ? '{"partialSuccess":{"rejectedSpans":"2"}}' : "{}") : Buffer.from(partial ? [0x0a, 0x02, 0x08, 0x02] : []);
      const server = new Worker(
        `
        const { parentPort } = require("worker_threads");
        const http = require("http");
        const server = http.createServer((req, res) => {
          req.resume();
          req.on("end", () => {
            if (${redirect} && req.url !== "/final") {
              res.writeHead(307, { Location: "/final" }).end("ignored redirect body");
              return;
            }
            res.writeContinue();
            res.writeHead(200, { "Content-Type": "${type}" });
            res.end(Buffer.from("${body.toString("base64")}", "base64"));
          });
        });
        server.listen(0, "127.0.0.1", () => parentPort.postMessage(server.address().port));
        `,
        { eval: true }
      );
      try {
        const port = await new Promise((resolve, reject) => {
          server.once("message", resolve);
          server.once("error", reject);
        });
        spawn.mockImplementation(runCurlWithoutProxy);
        if (redirect) vi.stubEnv("OTEL_EXPORTER_OTLP_HEADERS", ["Authorization=Bearer", "credential"].join("%20"));
        const result = await sendOTLPSpan(`http://127.0.0.1:${port}`, {}, { skipJSONL: true, baseDelayMs: 1 });
        expect(spawn).toHaveBeenCalledOnce();
        expect(result).toBe(!redirect && !partial);
        expect(warn).toHaveBeenCalledTimes(redirect || partial ? 1 : 0);
        expect(append).toHaveBeenCalledTimes(redirect || partial ? 1 : 0);
        const args = spawn.mock.calls[0][1];
        if (redirect) {
          expect(args[0]).toBe("--disable");
          expect(args).not.toContain("--location");
        } else {
          expect(args[0]).not.toBe("--disable");
          expect(args).toContain("--location");
        }
        if (partial && !redirect) expect(append.mock.calls[0][1]).toContain("rejected_spans=2");
      } finally {
        await server.terminate();
      }
    }
  );

  it.each(["Authorization", "X-Sentry-Auth"])("does not forward bearer %s to a redirect destination through curl", async header => {
    const server = new Worker(
      `
      const { parentPort } = require("worker_threads");
      const http = require("http");
      const requests = [];
      const sink = http.createServer((req, res) => {
        requests.push({ target: "sink", url: req.url, authorization: req.headers[${JSON.stringify(header.toLowerCase())}] || "" });
        req.resume();
        req.on("end", () => res.writeHead(200).end("{}"));
      });
      sink.listen(0, "127.0.0.1", () => {
        const sinkPort = sink.address().port;
        const source = http.createServer((req, res) => {
          requests.push({ target: "source", url: req.url, authorization: req.headers[${JSON.stringify(header.toLowerCase())}] || "" });
          req.resume();
          req.on("end", () => res.writeHead(307, { Location: "http://127.0.0.1:" + sinkPort + "/final" }).end());
        });
        source.listen(0, "127.0.0.1", () => parentPort.postMessage({ type: "ports", sourcePort: source.address().port }));
        parentPort.on("message", message => {
          if (message === "report") parentPort.postMessage({ type: "requests", requests });
        });
      });
      `,
      { eval: true }
    );
    try {
      const { sourcePort } = await new Promise((resolve, reject) => {
        server.once("message", resolve);
        server.once("error", reject);
      });
      vi.stubEnv("OTEL_EXPORTER_OTLP_HEADERS", [`${header}=Bearer`, "credential"].join("%20"));
      spawn.mockImplementation(runCurlWithoutProxy);

      await expect(sendOTLPSpan(`http://127.0.0.1:${sourcePort}`, {}, { skipJSONL: true, baseDelayMs: 1 })).resolves.toBe(false);

      const { requests } = await new Promise(resolve => {
        server.once("message", resolve);
        server.postMessage("report");
      });
      expect(requests).toHaveLength(1);
      expect(requests[0]).toMatchObject({ target: "source", url: "/v1/traces" });
      expect(requests[0].authorization).not.toBe("");
      expect(spawn.mock.calls[0][1][0]).toBe("--disable");
      expect(spawn.mock.calls[0][1]).not.toContain("--location");
    } finally {
      await server.terminate();
    }
  });

  it.each([false, true])("retries DNS errors mentioning redirect with bearer protection: %s", async bearer => {
    vi.stubEnv("HTTPS_PROXY", "");
    vi.stubEnv("OTEL_EXPORTER_OTLP_HEADERS", bearer ? ["Authorization=Bearer", "credential"].join("%20") : "");
    const fetchMock = vi.fn().mockRejectedValue(new TypeError("fetch failed", { cause: Object.assign(new Error("getaddrinfo EAI_AGAIN redirect.example.com"), { code: "EAI_AGAIN" }) }));
    vi.stubGlobal("fetch", fetchMock);
    await expect(sendOTLPSpan("https://redirect.example.com", {}, { skipJSONL: true, baseDelayMs: 1 })).resolves.toBe(false);
    expect(fetchMock).toHaveBeenCalledTimes(3);
    expect(JSON.stringify(warn.mock.calls)).not.toContain("redirect rejected");
  });

  it("rejects a real fetch redirect with bearer x-sentry-auth", async () => {
    vi.stubEnv("HTTPS_PROXY", "");
    vi.stubEnv("OTEL_EXPORTER_OTLP_HEADERS", ["X-Sentry-Auth=Bearer", "credential"].join("%20"));
    const server = new Worker(
      `
          const { parentPort } = require("worker_threads");
          const http = require("http");
          let requests = 0;
          const server = http.createServer((req, res) => {
            requests++;
            req.resume();
            req.on("end", () => res.writeHead(307, { Location: "/destination" }).end());
          });
          server.listen(0, "127.0.0.1", () => parentPort.postMessage(server.address().port));
          parentPort.on("message", () => parentPort.postMessage(requests));
          `,
      { eval: true }
    );
    try {
      const port = await new Promise((resolve, reject) => {
        server.once("message", resolve);
        server.once("error", reject);
      });
      await expect(sendOTLPSpan(`http://127.0.0.1:${port}`, {}, { skipJSONL: true, baseDelayMs: 1 })).resolves.toBe(false);
      const requests = await new Promise(resolve => {
        server.once("message", resolve);
        server.postMessage("report");
      });
      expect(requests).toBe(1);
      expect(warn).toHaveBeenCalledWith("OTLP export redirect rejected; configure the collector URL directly");
    } finally {
      await server.terminate();
    }
  });

  it.each([false, true])("handles explicit redirect errors only when protected: %s", async bearer => {
    vi.stubEnv("HTTPS_PROXY", "");
    vi.stubEnv("OTEL_EXPORTER_OTLP_HEADERS", bearer ? ["x-sentry-auth=Bearer", "credential"].join("%20") : "");
    const fetchMock = vi.fn().mockRejectedValue(new TypeError("fetch failed", { cause: new Error("unexpected redirect") }));
    vi.stubGlobal("fetch", fetchMock);
    await expect(sendOTLPSpan("https://collector.example", {}, { skipJSONL: true, baseDelayMs: 1 })).resolves.toBe(false);
    expect(fetchMock).toHaveBeenCalledTimes(bearer ? 1 : 3);
    expect(JSON.stringify(warn.mock.calls).includes("redirect rejected")).toBe(bearer);
  });

  it.each([
    [false, 302, true, 3],
    [true, 302, true, 1],
    [true, 302, false, 3],
    [true, 304, true, 3],
  ])("classifies curl response only for protected redirects: protected=%s status=%s location=%s", async (bearer, status, location, attempts) => {
    vi.stubEnv("OTEL_EXPORTER_OTLP_HEADERS", bearer ? ["Authorization=Bearer", "credential"].join("%20") : "");
    spawn.mockReturnValue({
      status: 0,
      stdout: Buffer.from(`HTTP/1.1 ${status} Response\r\n${location ? "Location: /next\r\n" : ""}\r\n\n${status}\n`),
      stderr: Buffer.alloc(0),
    });
    await expect(sendOTLPSpan("https://collector.example", {}, { skipJSONL: true, baseDelayMs: 1 })).resolves.toBe(false);
    expect(spawn).toHaveBeenCalledTimes(attempts);
    expect(JSON.stringify(warn.mock.calls).includes("redirect rejected")).toBe(attempts === 1);
  });
  it.each([200, 401, 403, 503].flatMap(status => [false, true].map(forceOverflow => [status, forceOverflow])))("retains real curl HTTP %s status on a chunked oversized body (force ENOBUFS: %s)", async (status, forceOverflow) => {
    // The server must run outside this thread because spawnSync blocks its loop.
    const server = new Worker(
      `
      const { parentPort } = require("worker_threads");
      const http = require("http");
      const server = http.createServer((req, res) => {
        req.resume();
        req.on("end", () => {
          res.writeHead(${status}, { "Content-Type": "application/json" });
          res.end(" ".repeat(2 * 1024 * 1024));
        });
      });
      server.listen(0, "127.0.0.1", () => parentPort.postMessage(server.address().port));
      `,
      { eval: true }
    );
    try {
      const port = await new Promise((resolve, reject) => {
        server.once("message", resolve);
        server.once("error", reject);
      });
      const results = [];
      spawn.mockImplementation((command, args, options) => {
        // Emulate curl versions that don't enforce max-filesize for chunked
        // bodies, ensuring Node's real ENOBUFS path is exercised on modern curl.
        const index = args.indexOf("--max-filesize");
        const boundedArgs = forceOverflow ? [...args.slice(0, index), ...args.slice(index + 2)] : args;
        const result = runCurlWithoutProxy(command, boundedArgs, options);
        results.push(result);
        return result;
      });
      await expect(sendOTLPSpan(`http://127.0.0.1:${port}`, {}, { skipJSONL: true, baseDelayMs: 1 })).resolves.toBe(false);
      expect(results).toHaveLength(status === 503 ? 3 : 1);
      for (const result of results) {
        if (forceOverflow) expect(result.error?.code).toBe("ENOBUFS");
        else expect(result.status).toBe(63);
        expect(result.stdout.toString()).toMatch(new RegExp(`^HTTP/1\\.1 ${status} `));
      }
      expect(append.mock.calls[0][1]).toContain(`"status":${status}`);
      expect(JSON.stringify(warn.mock.calls)).toContain(status === 200 ? "acceptance unknown" : status === 503 ? "retrying" : "authorization failed");
    } finally {
      await server.terminate();
    }
  });

  it.each(["traces", "logs"].flatMap(signal => ["http/json", "http/protobuf"].flatMap(protocol => [0, 200, 401, 403, 503].map(status => [signal, protocol, status]))))(
    "bounds real curl %s %s stalled HTTP %s responses without retrying known acceptance",
    async (signal, protocol, status) => {
      vi.stubEnv("OTEL_EXPORTER_OTLP_PROTOCOL", protocol);
      const server = new Worker(
        `
        const { parentPort } = require("worker_threads");
        const http = require("http");
        const server = http.createServer((req, res) => {
          req.resume();
          req.on("end", () => {
            if (${status}) {
              res.writeHead(${status}, { "Content-Type": "application/json" });
              res.write("{}");
            }
          });
        });
        server.listen(0, "127.0.0.1", () => parentPort.postMessage(server.address().port));
        `,
        { eval: true }
      );
      try {
        const port = await new Promise((resolve, reject) => {
          server.once("message", resolve);
          server.once("error", reject);
        });
        const results = [];
        spawn.mockImplementation((command, args, options) => {
          const index = args.indexOf("--max-time");
          expect(index).toBeGreaterThan(-1);
          expect(Number(args[index + 1]) * 1000).toBeLessThan(options.timeout);
          // Shorten the actual curl deadline, not the production configuration.
          const boundedArgs = [...args];
          boundedArgs[index + 1] = "0.1";
          const result = runCurlWithoutProxy(command, boundedArgs, options);
          results.push(result);
          return result;
        });
        await expect(sendOTLPSpan(`http://127.0.0.1:${port}`, {}, { signal, skipJSONL: true, baseDelayMs: 1 })).resolves.toBe(false);
        expect(results).toHaveLength(status === 0 || status === 503 ? 3 : 1);
        for (const result of results) {
          expect(result.error).toBeUndefined();
          expect(result.status).toBe(28);
        }
        expect(append).toHaveBeenCalledOnce();
        if (status) expect(append.mock.calls[0][1]).toContain(`"status":${status}`);
        else expect(append.mock.calls[0][1]).not.toContain('"status"');
        expect(JSON.stringify(warn.mock.calls)).toContain(status === 200 ? "acceptance unknown" : status === 401 || status === 403 ? "authorization failed" : "retrying");
        if (status === 200) expect(warn.mock.calls[0][0]).toContain(`OTLP ${signal} response diagnostics unavailable`);
      } finally {
        await server.terminate();
      }
    }
  );

  it.each([200, 401, 403, 503])("retains real curl HTTP %s with a 64 KiB body and long Content-Type", async status => {
    const server = new Worker(
      `
      const { parentPort } = require("worker_threads");
      const http = require("http");
      const server = http.createServer((req, res) => {
        req.resume();
        req.on("end", () => {
          res.writeHead(${status}, { "Content-Type": "application/json; private=" + "s".repeat(8192) });
          res.end(" ".repeat(${MAX_OTLP_RESPONSE_BYTES}));
        });
      });
      server.listen(0, "127.0.0.1", () => parentPort.postMessage(server.address().port));
      `,
      { eval: true }
    );
    try {
      const port = await new Promise((resolve, reject) => {
        server.once("message", resolve);
        server.once("error", reject);
      });
      const results = [];
      spawn.mockImplementation((command, args, options) => {
        const result = runCurlWithoutProxy(command, args, options);
        results.push(result);
        return result;
      });
      await expect(sendOTLPSpan(`http://127.0.0.1:${port}`, {}, { skipJSONL: true, baseDelayMs: 1 })).resolves.toBe(false);
      expect(results).toHaveLength(status === 503 ? 3 : 1);
      for (const result of results) expect(result.error?.code).toBe("ENOBUFS");
      expect(append.mock.calls[0][1]).toContain(`"status":${status}`);
      expect(JSON.stringify(warn.mock.calls)).toContain(status === 200 ? "acceptance unknown" : status === 503 ? "retrying" : "authorization failed");
      expect(JSON.stringify(warn.mock.calls)).not.toContain("private=");
    } finally {
      await server.terminate();
    }
  });
});
