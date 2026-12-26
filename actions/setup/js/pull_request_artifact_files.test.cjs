import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import fs from "node:fs";
import path from "node:path";
import { randomUUID } from "node:crypto";
import { createRequire } from "node:module";
import { createServer, processReadBuffer, registerTool } from "./mcp_server_core.cjs";
import { createHandlers } from "./safe_outputs_handlers.cjs";
import { createAppendFunction } from "./safe_outputs_append.cjs";
import { attachHandlers } from "./safe_outputs_tools_loader.cjs";
import { resolvePullRequestArtifactFiles, resolveCreatePullRequestArtifacts } from "./pull_request_artifact_files.cjs";
import { simulateLinuxDescriptors } from "./test_linux_descriptors.mjs";

const type = "create_pull_request_artifact";
const png = Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=", "base64");
const { artifactLimits, validateArtifactAttachments } = createRequire(import.meta.url)("./pull_request_artifact_limits.cjs");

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
      attachments: [{ name: "figure.png", data: png }],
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
      { name: "Report", content: "![Shot](shot.png)", attachments: [{ name: "shot.png", data: png }] },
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
    expect(resolvePullRequestArtifactFiles({ content: "![image](figure.PNG)", attachments: ["figure.PNG"] }, root, { allowed_extensions: [".png"] }).attachments).toEqual([{ name: "figure.PNG", data: png }]);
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
    expect(() => resolvePullRequestArtifactFiles(input, root)).toThrow("attachments must contain at most 3 PNG images");
    expect(resolvePullRequestArtifactFiles({ ...input, attachments: input.attachments.slice(0, 3) }, root).attachments).toHaveLength(3);
    const pair = { content: "![a](a.png) ![b](b.png)", attachments: ["a.png", "b.png"] };
    const policy = { max_attachments_size: png.length * 2 - 1 };
    const expected = `PNG attachment b.png is ${png.length} bytes. Each image is limited to 524288 bytes; ${png.length - 1} bytes remain of the ${policy.max_attachments_size}-byte aggregate image limit. Resize or compress`;
    expect(() => resolvePullRequestArtifactFiles(pair, root, policy)).toThrow(expected);
    expect(() => resolveCreatePullRequestArtifacts([{ name: "Report", ...pair }], { max_artifacts: 1, artifact_policy: policy }, root)).toThrow(`artifacts[0]: ${expected}`);
    expect(resolvePullRequestArtifactFiles(pair, root, { max_attachments_size: png.length * 2 }).attachments).toHaveLength(2);
  });

  it("caps each report at three PNG attachments", () => {
    const attachments = Array.from({ length: 4 }, (_, index) => ({ name: `${index}.png`, data: png }));
    expect(() => validateArtifactAttachments(attachments, artifactLimits({ max_attachments_size: 1024 * 1024 }))).toThrow("at most 3 PNG attachments");
  });

  it("accepts 512 KiB of PNG attachments but rejects larger inputs", () => {
    const bytes = Buffer.concat([png, Buffer.alloc(512 * 1024 - png.length)]);
    fs.writeFileSync(local("large.png"), bytes);
    const input = { content: "![large](large.png)", attachments: ["large.png"] };
    const result = resolve(input, { max_attachments_size: 512 * 1024 });
    expect(result.attachments[0].data).toEqual(bytes);
    const defaultBytes = Buffer.concat([png, Buffer.alloc(32 * 1024 - png.length)]);
    fs.writeFileSync(local("default.png"), defaultBytes);
    expect(resolve({ content: "![default](default.png)", attachments: ["default.png"] }).attachments[0].data).toEqual(defaultBytes);
    expect(() => resolve(input)).toThrow("PNG attachment large.png is 524288 bytes");
    fs.appendFileSync(local("large.png"), Buffer.alloc(1));
    expect(() => resolve(input)).toThrow("large.png is 524289 bytes. Each image is limited to 524288 bytes; 32768 bytes remain of the 32768-byte aggregate image limit. Resize or compress");
  });

  it("allows 1 MiB of images and rejects one byte over the aggregate budget", () => {
    const half = Buffer.concat([png, Buffer.alloc(512 * 1024 - png.length)]);
    fs.writeFileSync(local("a.png"), half);
    fs.writeFileSync(local("b.png"), half);
    fs.writeFileSync(local("c.png"), png.subarray(0, 8));
    const pair = { content: "report", attachments: ["a.png", "b.png"] };
    expect(resolve(pair, { max_attachments_size: 1024 * 1024 }).attachments).toHaveLength(2);
    fs.truncateSync(local("b.png"), half.length - 7);
    expect(() => resolve({ ...pair, attachments: [...pair.attachments, "c.png"] }, { max_attachments_size: 1024 * 1024 })).toThrow("7 bytes remain of the 1048576-byte aggregate image limit");
  });

  it("does not mistake inaccessible PNGs for oversized images", () => {
    fs.symlinkSync(local("missing.png"), local("link.png"));
    for (const name of ["missing.png", "link.png"]) {
      try {
        resolve({ content: "report", attachments: [name] });
        throw new Error("expected an unreadable file error");
      } catch (error) {
        expect(error.message).toContain("cannot read file");
        expect(error.message).not.toContain("Resize or compress");
      }
    }
  });

  it("returns resize guidance from both MCP tools without appending or consuming quota", async () => {
    fs.writeFileSync(local("large.png"), Buffer.concat([png, Buffer.alloc(1)]));
    const load = createRequire(import.meta.url);
    const filesPath = load.resolve("./pull_request_artifact_files.cjs");
    const handlersPath = load.resolve("./safe_outputs_handlers.cjs");
    const filesModule = load.cache[filesPath];
    const previousFiles = filesModule.exports;
    const previousHandlers = load.cache[handlersPath];
    filesModule.exports = {
      ...previousFiles,
      resolvePullRequestArtifactFiles: (entry, unused, policy) => previousFiles.resolvePullRequestArtifactFiles(entry, root, policy),
      resolveCreatePullRequestArtifacts: (artifacts, config) => previousFiles.resolveCreatePullRequestArtifacts(artifacts, config, root),
    };
    delete load.cache[handlersPath];
    try {
      const { createHandlers: createLocalHandlers } = load(handlersPath);
      const append = vi.fn();
      const policy = { max_attachments_size: png.length };
      const config = { [type]: { max: 1, ...policy }, create_pull_request: { max: 1, max_artifacts: 1, artifact_policy: policy } };
      const handlers = createLocalHandlers(createServer({ name: "safeoutputs", version: "1" }), append, config);
      const definitions = load("./safe_outputs_tools.json").filter(definition => [type, "create_pull_request"].includes(definition.name));
      const tools = Object.fromEntries(attachHandlers(definitions, handlers).map(tool => [tool.name, tool]));
      const report = { name: "Report", content: "![large](large.png)", attachments: ["large.png"] };
      for (const [tool, args] of [
        [tools[type], report],
        [tools.create_pull_request, { title: "Test", body: "Test", artifacts: [report] }],
      ]) {
        for (let attempt = 0; attempt < 2; attempt++) {
          const result = await tool.handler(args);
          expect(result.isError).toBe(true);
          expect(JSON.stringify(result)).toContain("Resize or compress");
          expect(JSON.stringify(result)).toContain(`${png.length} bytes remain`);
        }
      }
      expect(append).not.toHaveBeenCalled();
      fs.writeFileSync(local("small.png"), png);
      const stage = local("staged-images");
      vi.stubEnv("GH_AW_PR_ARTIFACT_IMAGES_DIR", stage);
      const valid = { name: "Report", content: "![image](small.png)", attachments: ["small.png"] };
      append.mockImplementationOnce(() => {
        throw new Error("queue rejected");
      });
      expect(() => tools[type].handler(valid)).toThrow("queue rejected");
      expect(fs.existsSync(path.join(stage, "manifest.json"))).toBe(false);
      expect(fs.readdirSync(path.join(stage, "images"))).toEqual([]);
      append.mockClear();
      expect((await tools[type].handler(valid)).isError).not.toBe(true);
      expect(append).toHaveBeenCalledOnce();
      const queued = append.mock.calls[0][0];
      expect(queued.attachments[0]._issue_pr_image_bytes).toBe(png.length);
      expect(queued.attachments[0]).not.toHaveProperty("data");
      expect(fs.readFileSync(path.join(stage, "images", `${queued.attachments[0]._issue_pr_image_sha256}.png`))).toEqual(png);

      const large = Buffer.concat([png, Buffer.alloc(512 * 1024 - png.length)]);
      fs.writeFileSync(local("one.png"), large);
      large[large.length - 1] = 1;
      fs.writeFileSync(local("two.png"), large);
      vi.stubEnv("GH_AW_PR_ARTIFACT_IMAGES_DIR", local("queue-images"));
      const queue = local("native-queue.jsonl");
      const queuedHandlers = createLocalHandlers(createServer({ name: "safeoutputs", version: "1" }), createAppendFunction(queue), { [type]: { max: 3, max_attachments_size: 1024 * 1024 } });
      const [queuedTool] = attachHandlers(
        definitions.filter(definition => definition.name === type),
        queuedHandlers
      );
      for (const name of ["one.png", "two.png"]) expect((await queuedTool.handler({ name: "Report", content: `![image](${name})`, attachments: [name] })).isError).not.toBe(true);
      const originalQueue = fs.readFileSync(queue, "utf8");
      expect(originalQueue.length).toBeLessThan(4096);
      expect(originalQueue).not.toContain(png.toString("base64"));
      expect(() => queuedTool.handler(valid)).toThrow("0 bytes remain of the 1048576-byte aggregate budget. Resize or compress");
      expect(fs.readFileSync(queue, "utf8")).toBe(originalQueue);
      expect(fs.readdirSync(local("queue-images/images"))).toHaveLength(2);
      expect(Object.keys(JSON.parse(fs.readFileSync(local("queue-images/manifest.json"), "utf8")).records)).toHaveLength(2);
    } finally {
      filesModule.exports = previousFiles;
      if (previousHandlers) load.cache[handlersPath] = previousHandlers;
      else delete load.cache[handlersPath];
    }
  });

  it("rejects ambiguous, ill-formed, and oversized bodies", () => {
    fs.writeFileSync(local("bad"), Buffer.from([0xff]));
    fs.writeFileSync(local("big"), Buffer.alloc(32 * 1024 + 1, 65));
    for (const args of [{}, { file: "bad", content: "ok" }, { file: "bad" }, { file: "big" }, { content: "\ud800" }, { content: "é".repeat(16385) }]) {
      expect(() => resolve(args)).toThrow();
    }
  });

  it("rejects mixed issue and PR fields before staging", () => {
    expect(() => resolve({ content: "PR report", body: "Issue report" })).toThrow("issue artifact fields are not supported");
    expect(() => resolve({ content: "PR report", issue_number: 42 })).toThrow("use artifact_type, content or file, and pull_request_number");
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
    for (const attachments of [["bad.png"], ["a.png", "a.png"], ["../a.png"], [{ name: "a.png", data: "forged" }]]) {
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

  it("counts raw PNG bytes across artifacts without charging base64 to the safe-output envelope", () => {
    const queue = local("images.jsonl");
    const append = createAppendFunction(queue);
    const image = Buffer.concat([png, Buffer.alloc(512 * 1024 - png.length)]);
    const message = (name, bytes) => ({
      type,
      name,
      content: "report",
      attachments: [{ name: `${name}.png`, _issue_pr_image_ref: "aw_pr_image_000000000000000000000000", _issue_pr_image_sha256: "0".repeat(64), _issue_pr_image_bytes: bytes.length }],
    });
    append(message("a", image));
    append(message("b", image));
    expect(fs.statSync(queue).size).toBeLessThan(4096);
    const original = fs.readFileSync(queue, "utf8");
    expect(() => append(message("c", png))).toThrow("0 bytes remain of the 1048576-byte aggregate budget. Resize or compress");
    expect(fs.readFileSync(queue, "utf8")).toBe(original);
  });
});
