import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";

const { processFile } = await import("./redact_secrets.cjs");
let dir;
let originalCore;

beforeEach(() => {
  dir = fs.mkdtempSync(path.join(os.tmpdir(), "pi-export-redaction-"));
  originalCore = global.core;
  global.core = { info: vi.fn(), warning: vi.fn(), setFailed: vi.fn() };
});
afterEach(() => {
  global.core = originalCore;
  fs.rmSync(dir, { recursive: true, force: true });
});

describe("Pi encoded HTML artifact redaction", () => {
  it("redacts recovered messages, rendered tools, known tokens, and runtime masks", () => {
    const token = "ghp_" + "a".repeat(36);
    const secret = 'custom-"secret-value';
    const data = { entries: [{ message: { content: [{ text: `${token} ${secret} runtime-mask-value` }] } }], renderedTools: { call: { callHtml: `secret ${secret}` } } };
    const file = path.join(dir, "session.html");
    fs.writeFileSync(file, `<html><script type="application/json" id="session-data">${Buffer.from(JSON.stringify(data)).toString("base64")}</script></html>`);
    expect(processFile(file, [secret], ["runtime-mask-value"])).toBeGreaterThan(0);
    const html = fs.readFileSync(file, "utf8");
    const encoded = /id="session-data">([^<]+)</.exec(html)[1];
    const decoded = Buffer.from(encoded, "base64").toString("utf8");
    expect(decoded).not.toContain(secret);
    expect(decoded).not.toContain(token);
    expect(decoded).not.toContain("runtime-mask-value");
    expect(JSON.parse(decoded).entries[0].message.content[0].text).toContain("***REDACTED***");
  });
  it.each(["{{SESSION_DATA}}", " \t{{SESSION_DATA}}\r\n"])("still scans surrounding HTML with a placeholder (%j)", payload => {
    const file = path.join(dir, "template.html");
    const placeholder = `<script id="session-data" type="application/json">${payload}</script>`;
    const secret = "synthetic-html-private-value";
    fs.writeFileSync(file, `${placeholder}<pre>${secret}</pre>`);

    expect(processFile(file, [secret])).toBeGreaterThan(0);
    expect(fs.readFileSync(file, "utf8")).toBe(`${placeholder}<pre>***REDACTED***</pre>`);
    expect(global.core.setFailed).not.toHaveBeenCalled();
  });
  it.each(["", "not base64!", "{{SESSION_DATA}}extra", "{{***_DATA}}extra", Buffer.from("invalid JSON").toString("base64")])("removes an unsanitizable export rather than leaving it uploadable (%j)", payload => {
    for (const relativePath of ["session.html", "node_modules/@earendil-works/pi-coding-agent/dist/core/export-html/template.html"]) {
      const file = path.join(dir, relativePath);
      fs.mkdirSync(path.dirname(file), { recursive: true });
      fs.writeFileSync(file, `<script id="session-data">${payload}</script>`);
      processFile(file, []);
      expect(fs.existsSync(file)).toBe(false);
      expect(global.core.setFailed).toHaveBeenCalled();
    }
  });
  it("rejects redacted placeholder lookalikes outside the installed template", () => {
    const file = path.join(dir, "session.html");
    fs.writeFileSync(file, '<script id="session-data">{{***_DATA}}</script>');
    processFile(file, []);
    expect(fs.existsSync(file)).toBe(false);
    expect(global.core.setFailed).toHaveBeenCalled();
  });
  it("still decodes and sanitizes a real export at the installed template path", () => {
    const file = path.join(dir, "node_modules/@earendil-works/pi-coding-agent/dist/core/export-html/template.html");
    const secret = "synthetic-export-private-value";
    fs.mkdirSync(path.dirname(file), { recursive: true });
    fs.writeFileSync(file, `<script id="session-data">${Buffer.from(JSON.stringify({ text: secret })).toString("base64")}</script>`);
    expect(processFile(file, [secret])).toBeGreaterThan(0);
    const payload = /id="session-data">([^<]+)</.exec(fs.readFileSync(file, "utf8"))[1];
    expect(JSON.parse(Buffer.from(payload, "base64").toString("utf8"))).toEqual({ text: "***REDACTED***" });
    expect(global.core.setFailed).not.toHaveBeenCalled();
  });
  it.each([
    [["SESSION", "outside-template-private-value"], []],
    [[], ["SESSION", "outside-template-private-value"]],
  ])("recognizes an actively redacted placeholder outside the installed template with secrets %j and masks %j", (secrets, masks) => {
    const file = path.join(dir, "session.html");
    fs.writeFileSync(file, '<script id="session-data">{{SESSION_DATA}}</script><pre>outside-template-private-value SESSION</pre>');

    expect(processFile(file, secrets, masks)).toBeGreaterThan(0);
    const first = fs.readFileSync(file, "utf8");
    expect(first).not.toContain("SESSION");
    expect(first).not.toContain("outside-template-private-value");
    expect(processFile(file, secrets, masks)).toBe(0);
    expect(fs.readFileSync(file, "utf8")).toBe(first);
    expect(global.core.setFailed).not.toHaveBeenCalled();
  });
  it("recognizes a masked installed-template tag on a later pass while scanning surrounding text", () => {
    const file = path.join(dir, "node_modules/@earendil-works/pi-coding-agent/dist/core/export-html/template.html");
    fs.mkdirSync(path.dirname(file), { recursive: true });
    fs.writeFileSync(file, '<script id="session-data">{{SESSION_DATA}}</script><pre>surrounding-private-value</pre>');

    expect(processFile(file, [], ["script", "surrounding-private-value"])).toBeGreaterThan(0);
    const first = fs.readFileSync(file, "utf8");
    expect(first).toContain('<*** id="session-data">');
    expect(first).not.toContain("surrounding-private-value");
    expect(processFile(file, [], ["script", "surrounding-private-value"])).toBe(0);
    expect(fs.readFileSync(file, "utf8")).toBe(first);
    expect(global.core.setFailed).not.toHaveBeenCalled();
  });
  it.each([
    [["SESSION"], []],
    [[], ["SESSION"]],
    [["SESSION"], ["DATA"]],
  ])("recognizes an installed template redacted with secrets %j and masks %j on a later pass", (secrets, masks) => {
    const file = path.join(dir, "node_modules/@earendil-works/pi-coding-agent/dist/core/export-html/template.html");
    fs.mkdirSync(path.dirname(file), { recursive: true });
    fs.writeFileSync(file, '<script id="session-data">{{SESSION_DATA}}</script><pre>SESSION DATA</pre>');
    expect(processFile(file, secrets, masks)).toBeGreaterThan(0);
    const first = fs.readFileSync(file, "utf8");
    for (const value of [...secrets, ...masks]) expect(first).not.toContain(value);
    processFile(file, secrets, masks);
    expect(fs.readFileSync(file, "utf8")).toBe(first);
    expect(global.core.setFailed).not.toHaveBeenCalled();
  });
});
