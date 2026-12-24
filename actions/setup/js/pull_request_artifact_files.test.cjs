import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import fs from "node:fs";
import path from "node:path";
import { randomUUID } from "node:crypto";
import { createServer, processReadBuffer, registerTool } from "./mcp_server_core.cjs";
import { createHandlers } from "./safe_outputs_handlers.cjs";
import { createAppendFunction } from "./safe_outputs_append.cjs";
import { attachHandlers } from "./safe_outputs_tools_loader.cjs";
import { resolvePullRequestArtifactFiles, resolveCreatePullRequestArtifacts } from "./pull_request_artifact_files.cjs";
import { simulateLinuxDescriptors } from "./test_linux_descriptors.mjs";

const type = "create_pull_request_artifact";
const png = Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=", "base64");

describe("PR artifact MCP inputs", () => {
  let root;
  let restore;
  const local = name => path.join(root, name);
  const resolve = (args, policy) => resolvePullRequestArtifactFiles(args, root, policy);

  beforeEach(() => {
    root = path.resolve(`.pr-artifact-${randomUUID()}`);
    fs.mkdirSync(root);
    restore = simulateLinuxDescriptors(vi);
  });

  afterEach(() => {
    restore?.();
    vi.unstubAllGlobals();
    fs.rmSync(root, { recursive: true, force: true });
  });

  it("snapshots the body and PNG bytes, not local paths", () => {
    fs.writeFileSync(local("report.md"), "![🌐](figure.png)");
    fs.writeFileSync(local("figure.png"), png);
    const fields = { name: "report", artifact_type: "generic", pull_request_number: 17, head_sha: "a".repeat(40) };
    expect(resolve({ ...fields, file: "report.md", attachments: ["figure.png"] })).toEqual({
      ...fields,
      content: "![🌐](figure.png)",
      attachments: [{ name: "figure.png", data: png.toString("base64") }],
    });
  });

  it("snapshots create_pull_request artifacts within max-artifacts", () => {
    fs.writeFileSync(local("report.md"), "![Shot](shot.png)");
    fs.writeFileSync(local("shot.png"), png);
    const artifacts = [
      { name: "Report", file: "report.md", attachments: ["shot.png"] },
      { name: "Notes", artifact_type: "embedded_html", content: "<p>ok</p>" },
    ];
    expect(resolveCreatePullRequestArtifacts(artifacts, { max_artifacts: 2 }, root)).toEqual([
      { name: "Report", content: "![Shot](shot.png)", attachments: [{ name: "shot.png", data: png.toString("base64") }] },
      { name: "Notes", artifact_type: "embedded_html", content: "<p>ok</p>" },
    ]);
  });

  it("enforces max-artifacts and the create_pull_request artifact shape", () => {
    const artifacts = [
      { name: "A", content: "x" },
      { name: "B", artifact_type: "embedded_html", content: "<p>ok</p>" },
    ];
    expect(() => resolveCreatePullRequestArtifacts(artifacts, {}, root)).toThrow("disabled by max-artifacts");
    expect(resolveCreatePullRequestArtifacts(artifacts, { max_artifacts: 2 }, root)).toEqual(artifacts);
    expect(() => resolveCreatePullRequestArtifacts(artifacts, { max_artifacts: 0 }, root)).toThrow("disabled by max-artifacts");
    expect(() => resolveCreatePullRequestArtifacts(artifacts, { max_artifacts: 1 }, root)).toThrow("max-artifacts limit of 1");
    expect(() => resolveCreatePullRequestArtifacts([{ name: "A", content: "x", pull_request_number: 3 }], { max_artifacts: 2 }, root)).toThrow("accepts only");
    expect(() =>
      resolveCreatePullRequestArtifacts(
        [
          { name: "A", content: "x" },
          { name: "A", content: "y" },
        ],
        { max_artifacts: 2 },
        root
      )
    ).toThrow("distinct");
    expect(() => resolveCreatePullRequestArtifacts([{ name: "A", artifact_type: "plan", content: "x" }], { max_artifacts: 2 }, root)).toThrow("not allowed");
    expect(() => resolveCreatePullRequestArtifacts([{ name: "A", content: "x", attachments: ["a.png"] }], { max_artifacts: 2 }, root)).toThrow("artifacts[0]:");
  });

  it("applies the standalone artifact policy to inline reports", () => {
    const config = {
      max_artifacts: 2,
      artifact_policy: { allowed_types: ["generic"], allowed_extensions: [".md"], max_size: 4 },
    };
    expect(() => resolveCreatePullRequestArtifacts([{ name: "Report", artifact_type: "embedded_html", content: "x" }], config, root)).toThrow("not allowed");
    expect(() => resolveCreatePullRequestArtifacts([{ name: "Report", content: "12345" }], config, root)).toThrow("4 bytes");
    fs.writeFileSync(local("report.txt"), "x");
    expect(() => resolveCreatePullRequestArtifacts([{ name: "Report", file: "report.txt" }], config, root)).toThrow("allowed-extensions");
  });

  it("accepts uppercase PNG extensions while applying the PNG policy", () => {
    fs.writeFileSync(local("figure.PNG"), png);
    expect(resolvePullRequestArtifactFiles({ content: "![image](figure.PNG)", attachments: ["figure.PNG"] }, root, { allowed_extensions: [".png"] }).attachments).toEqual([{ name: "figure.PNG", data: png.toString("base64") }]);
  });

  it("limits UTF-8 bytes and local extensions before queuing reports", () => {
    const policy = { max_size: 4, allowed_extensions: [".md"] };
    const submit = entry => resolvePullRequestArtifactFiles(entry, root, policy);
    fs.writeFileSync(local("report.MD"), "éé");
    fs.writeFileSync(local("report.txt"), "text");
    fs.writeFileSync(local("large.md"), "ééé");
    expect(submit({ file: "report.MD" })).toEqual({ content: "éé" });
    expect(() => submit({ file: "report.txt" })).toThrow("allowed-extensions");
    expect(() => submit({ file: "large.md" })).toThrow("4 bytes");
    expect(() => submit({ content: "ééa" })).toThrow("4 bytes");
    expect(() => submit({ content: "text", attachments: ["a.png"] })).toThrow("allowed-extensions");
  });

  it("checks the combined PNG budget before materialization", () => {
    for (const name of ["a.png", "b.png", "c.png", "d.png"]) fs.writeFileSync(local(name), png);
    const input = { content: "![a](a.png) ![b](b.png) ![c](c.png) ![d](d.png)", attachments: ["a.png", "b.png", "c.png", "d.png"] };
    expect(resolvePullRequestArtifactFiles(input, root).attachments).toHaveLength(4);
    const pair = { content: "![a](a.png) ![b](b.png)", attachments: ["a.png", "b.png"] };
    expect(() => resolvePullRequestArtifactFiles(pair, root, { max_attachments_size: png.length * 2 - 1 })).toThrow("remaining");
    expect(resolvePullRequestArtifactFiles(pair, root, { max_attachments_size: png.length * 2 }).attachments).toHaveLength(2);
  });

  it("accepts 512 KiB of PNG attachments but rejects larger inputs", () => {
    const bytes = Buffer.concat([png, Buffer.alloc(512 * 1024 - png.length)]);
    fs.writeFileSync(local("large.png"), bytes);
    const input = { content: "![large](large.png)", attachments: ["large.png"] };
    const result = resolve(input, { max_attachments_size: 512 * 1024 });
    expect(Buffer.from(result.attachments[0].data, "base64")).toEqual(bytes);
    expect(() => resolve(input)).toThrow();
    fs.appendFileSync(local("large.png"), Buffer.alloc(1));
    expect(() => resolve(input, { max_attachments_size: 512 * 1024 })).toThrow("within the remaining 524288 bytes");
  });

  it("rejects ambiguous, ill-formed, and oversized bodies", () => {
    fs.writeFileSync(local("bad"), Buffer.from([0xff]));
    fs.writeFileSync(local("big"), Buffer.alloc(32 * 1024 + 1, 65));
    for (const args of [{}, { file: "bad", content: "ok" }, { file: "bad" }, { file: "big" }, { content: "\ud800" }, { content: "é".repeat(16385) }]) {
      expect(() => resolve(args)).toThrow();
    }
  });

  it("rejects traversal, absolute paths, links, and non-regular files", () => {
    fs.writeFileSync(local("original"), "report");
    fs.linkSync(local("original"), local("hard"));
    fs.symlinkSync(local("original"), local("soft"));
    fs.mkdirSync(local("directory"));
    for (const file of ["../original", "dir\\original", local("original"), "hard", "soft", "directory"]) {
      expect(() => resolve({ file })).toThrow();
    }
  });

  it("requires distinct local PNGs within the aggregate byte budget", () => {
    fs.writeFileSync(local("a.png"), png);
    fs.writeFileSync(local("b.png"), Buffer.concat([png, Buffer.alloc(512 * 1024 - png.length)]));
    fs.writeFileSync(local("bad.png"), "not a PNG");
    for (const attachments of [["a.png", "b.png"], ["bad.png"], ["a.png", "a.png"], ["../a.png"], [{ name: "a.png", data: "forged" }]]) {
      expect(() => resolve({ content: "report", attachments })).toThrow();
    }
    expect(resolve({ content: "a".repeat(32768), attachments: ["b.png"] }, { max_attachments_size: 512 * 1024 }).attachments).toHaveLength(1);
  });

  it("rejects missing wildcard targets and forbidden default types before consuming quota", () => {
    const append = vi.fn();
    const handlers = createHandlers(createServer({ name: "safeoutputs", version: "1" }), append, { [type]: { max: 1, max_size: 15, target: "*", allowed_types: ["embedded_html"] } });
    const [tool] = attachHandlers(
      require("./safe_outputs_tools.json").filter(definition => definition.name === type),
      handlers
    );
    const report = { name: "Tests", content: "<p>Verified</p>", artifact_type: "embedded_html" };
    expect(tool.handler(report).isError).toBe(true);
    expect(tool.handler({ ...report, pull_request_number: 7, content: "a".repeat(16) }).isError).toBe(true);
    expect(tool.handler({ ...report, pull_request_number: -1 }).isError).toBe(true);
    expect(tool.handler({ name: "Tests", content: "Verified", pull_request_number: 7 }).isError).toBe(true);
    expect(append).not.toHaveBeenCalled();
    tool.handler({ ...report, pull_request_number: 7 });
    expect(append).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({ ...report, pull_request_number: 7 }));
  });

  it("queues full-size text without offloading or logging it; invalid calls do not consume max", async () => {
    const append = vi.fn();
    const server = createServer({ name: "safeoutputs", version: "1" });
    server.debug = vi.fn();
    server.replyResult = vi.fn();
    server.replyError = vi.fn();
    const handlers = createHandlers(server, append, { [type]: { max: 1 } });
    const [tool] = attachHandlers([{ name: type, inputSchema: { type: "object", properties: { content: { type: "string", maxLength: 32768 } } } }], handlers);
    registerTool(server, tool);
    expect(tool.handler({ content: "bad", file: "bad" }).isError).toBe(true);
    const content = "private".padEnd(32768, "x");
    server.readBuffer.readMessage = vi.fn().mockReturnValueOnce({ jsonrpc: "2.0", id: 1, method: "tools/call", params: { name: type, arguments: { content } } });
    await processReadBuffer(server);
    expect(append).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({ type, content }));
    expect(JSON.stringify([server.debug.mock.calls, server.replyResult.mock.calls])).not.toContain("private");
    expect(() => tool.handler({ content: "again" })).toThrow();
  });

  it("includes earlier messages and generated metadata in the complete queue budget", () => {
    const queue = local("output.jsonl");
    const append = createAppendFunction(queue);
    append({ type: "noop", message: "x".repeat(1024 * 1024) });
    const original = fs.readFileSync(queue, "utf8");
    expect(() => append({ type, content: "a".repeat(32768) })).toThrow("1 MiB");
    expect(fs.readFileSync(queue, "utf8")).toEqual(original);
  });
});
