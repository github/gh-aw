import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { spawnSync } from "node:child_process";
import { createHash } from "node:crypto";
import { sessionCLI, UnrecognizedSessionError } from "./session_cli.cjs";
import { inspectSessionCheckpoint } from "./session_artifact.cjs";

describe("Session CLI adapter", () => {
  let root;
  beforeEach(() => {
    root = fs.mkdtempSync(path.join(os.tmpdir(), "gh-aw-session-cli-"));
  });
  afterEach(() => {
    vi.restoreAllMocks();
    fs.rmSync(root, { recursive: true, force: true });
  });

  function write(name, events) {
    const file = path.join(root, name);
    fs.mkdirSync(path.dirname(file), { recursive: true });
    fs.writeFileSync(file, typeof events === "string" ? events : events.map(event => JSON.stringify(event)).join("\n") + "\n");
    return file;
  }

  it("reconstructs compact unified JSONL with source provenance and no invented timestamps", () => {
    write("agent-session.jsonl", [{ type: "assistant.message", id: "native-id", data: { content: "  exact text\n" } }]);
    const jsonl = sessionCLI(["reconstruct", root]);
    const lines = jsonl.trimEnd().split("\n");
    const events = lines.map(JSON.parse);
    expect(events[0]).toMatchObject({ type: "session.format", data: { version: 1 } });
    expect(events.find(event => event.type === "assistant.message")).toEqual({
      type: "assistant.message",
      id: "native-id",
      data: { content: "  exact text\n" },
      provenance: { component: "agent", phase: "agent", path: "agent-session.jsonl", index: 0 },
    });
    expect(lines).toContain('{"data":{"content":"  exact text\\n"},"id":"native-id","provenance":{"component":"agent","index":0,"path":"agent-session.jsonl","phase":"agent"},"type":"assistant.message"}');
    expect(jsonl.endsWith("\n")).toBe(true);
    expect(inspectSessionCheckpoint(jsonl).status).toBe("valid");
  });

  it("rejects corrupt checkpointed files before rendering or normalization", () => {
    write("agent-session.jsonl", [{ type: "assistant.message", data: { content: "Original" } }]);
    const content = sessionCLI(["reconstruct", root]);
    const file = write("checkpointed.jsonl", content);
    expect(sessionCLI(["normalize", file])).toBe(content);
    expect(sessionCLI(["markdown", file])).not.toContain("session.checkpoint");
    write("checkpointed.jsonl", content.replace("Original", "Modified"));
    for (const mode of ["normalize", "markdown"]) expect(() => sessionCLI([mode, file])).toThrow("digest mismatch");
  });

  it("renders legacy Agy records and reseals their canonicalized replacement", () => {
    const header = { type: "session.format", data: { version: 1 }, provenance: { component: "collector", phase: "conclusion", path: "usage/aw_session.jsonl", index: 0 } };
    const legacy = { type: "session.checkpoint", data: { step_type: "checkpoint", step_index: 1 }, provenance: { component: "agent", phase: "agent", path: "agent-stdio.log", index: 0 } };
    const prefix = `${JSON.stringify(header)}\n${JSON.stringify(legacy)}\n`;
    const digest = createHash("sha256").update(prefix).digest("hex");
    const footer = {
      type: "session.checkpoint",
      data: { algorithm: "sha256", digest, eventCount: 2, version: 1 },
      provenance: { component: "collector", phase: "conclusion", path: "usage/aw_session.jsonl", index: 2 },
    };
    const file = write("legacy-checkpoint.jsonl", `${prefix}${JSON.stringify(footer)}\n`);
    const markdown = sessionCLI(["markdown", file]);
    expect(markdown).toContain("agy.checkpoint");
    expect(markdown).not.toContain("session.checkpoint");
    const normalized = sessionCLI(["normalize", file]);
    expect(normalized.split("\n")[1]).toBe('{"data":{"step_index":1,"step_type":"checkpoint"},"provenance":{"component":"agent","index":0,"path":"agent-stdio.log","phase":"agent"},"type":"agy.checkpoint"}');
    expect(inspectSessionCheckpoint(normalized)).toMatchObject({ status: "valid", checkpoint: { eventCount: 2, digest: expect.not.stringMatching(digest) } });
  });

  it("renders unified Markdown using the privacy-preserving shared summary", () => {
    write("agent-session.jsonl", [
      { type: "user.message", data: { content: "private user prompt" } },
      { type: "assistant.message", data: { content: "Visible assistant response" } },
      { type: "tool.execution_start", data: { toolName: "bash", arguments: { command: "visible shell command" } } },
    ]);
    const file = write("usage/aw_session.jsonl", sessionCLI(["reconstruct", root]));
    const markdown = sessionCLI(["markdown", file]);
    expect(markdown).toMatch(/^<details><summary>Unified session<\/summary>\n\n/);
    expect(markdown).toContain("Visible assistant response");
    expect(markdown).toContain("tool.execution_start");
    expect(markdown).not.toContain("private user prompt");
    expect(markdown).toContain("$ visible shell command [pending]");
  });

  it("uses the engine parser for audit Markdown", () => {
    const file = write("agent-stdio.log", '{"type":"item.completed","item":{"type":"agent_message","text":"Codex response"}}\n');
    expect(sessionCLI(["agent-markdown", file, "codex"])).toContain("Codex response");
  });

  it("normalizes published Pi observations without replaying messages or changing provenance", () => {
    const header = { type: "session.format", data: { version: 1 }, provenance: { component: "collector" } };
    const provenance = { component: "agent", phase: "agent", path: "agent-session.jsonl", index: 1 };
    const records = [
      header,
      { type: "pi.message_snapshot", timestamp: 0, data: { role: "assistant", model: "reported", usage: { input: 0 } }, provenance },
      { type: "assistant.message", data: { content: " exact answer\n", nativeExtra: [false, 0, null] }, provenance: { ...provenance, index: 2 } },
      { type: "session.result", data: { numTurns: 1, usage: { inputTokens: 0 } }, provenance: { ...provenance, index: 3 } },
      { type: "pi.future_extension", data: { opaque: [false, 0, null] }, provenance: { ...provenance, index: 4 } },
    ];
    const file = write("published.jsonl", records);
    const text = sessionCLI(["normalize", file, "pi"]);
    const normalized = text.trim().split("\n").map(JSON.parse);
    expect(normalized[1]).toEqual({ type: "session.info", timestamp: 0, data: { model: "reported", sourceType: "message_snapshot", role: "assistant", usageSnapshot: { input: 0 } }, provenance });
    expect(normalized.slice(2, -1)).toEqual(records.slice(2));
    expect(inspectSessionCheckpoint(text).status).toBe("valid");
    expect(sessionCLI(["normalize", write("normalized.jsonl", text), "pi"])).toBe(text);
    expect(sessionCLI(["normalize", file, "copilot"])).toBe(fs.readFileSync(file, "utf8"));
    expect(sessionCLI(["normalize", file])).toBe(fs.readFileSync(file, "utf8"));
  });

  it("projects every expanded legacy subagent observation while retaining its source provenance", () => {
    const provenance = { component: "agent", phase: "agent", path: "agent-session.jsonl", index: 0 };
    const file = write("published-subagent.jsonl", [
      { type: "session.format", data: { version: 1 }, provenance: { component: "collector" } },
      { type: "pi.subagent_dispatch", data: { agent: "reader", invocation_id: "child", resolved_model: "small" }, provenance },
    ]);
    const normalized = sessionCLI(["normalize", file, "pi"]).trim().split("\n").map(JSON.parse);
    expect(normalized.slice(1, -1)).toEqual([
      { type: "subagent.started", agentId: "child", data: { invocationId: "child", agentName: "reader", resolvedModel: "small" }, provenance },
      { type: "subagent.configured", agentId: "child", data: { invocationId: "child", model: "small" }, provenance },
    ]);
  });

  it("rejects unrecognized agent logs rather than returning a metadata-only session", () => {
    write("agent-stdio.log", "unrecognized log text\n");
    vi.spyOn(console, "error").mockImplementation(() => {});
    expect(() => sessionCLI(["reconstruct", root, "claude"])).toThrow("No recognizable agent session");
    expect(() => sessionCLI(["reconstruct", root, "claude"])).toThrow(UnrecognizedSessionError);
  });

  it("uses a distinct exit status for unsupported sessions without disguising genuine parser failures", () => {
    write("agent-stdio.log", "unrecognized log text\n");
    const executable = path.join(import.meta.dirname, "session_cli.cjs");
    const unsupported = spawnSync(process.execPath, [executable, "reconstruct", root, "claude"], { encoding: "utf8" });
    expect(unsupported.error).toBeUndefined();
    expect(unsupported.status).toBe(2);
    expect(unsupported.stdout).toBe("");
    expect(unsupported.stderr).toContain("No recognizable agent session");
    const invalid = spawnSync(process.execPath, [executable, "markdown", write("invalid.jsonl", "not JSON")], { encoding: "utf8" });
    expect(invalid.error).toBeUndefined();
    expect(invalid.status).toBe(1);
    expect(invalid.stderr).toContain("Malformed session JSONL");
  });

  it("rejects invalid session files and unsupported versions", () => {
    expect(() => sessionCLI(["markdown", write("invalid.jsonl", "not JSON")])).toThrow();
    expect(() => sessionCLI(["markdown", write("invalid-event.jsonl", [{ type: "assistant.message", data: [] }])])).toThrow("Invalid session event");
    expect(() => sessionCLI(["markdown", write("missing-header.jsonl", [{ type: "assistant.message", data: {} }])])).toThrow("missing its leading");
    expect(() => sessionCLI(["markdown", write("future.jsonl", [{ type: "session.format", data: { version: 2 }, provenance: { component: "collector" } }])])).toThrow("Unsupported unified session file-format version");
  });

  it("reconstructs an error-only historical startup failure", () => {
    write("agent-stdio.log", "Access denied by policy settings\n[copilot-harness] done: exitCode=1\n");
    const events = sessionCLI(["reconstruct", root, "copilot"]).trim().split("\n").map(JSON.parse);
    expect(events.filter(event => event.type === "agent.execution")).toMatchObject([{ data: { categories: ["inference_access_error"], errorCodes: [], errorTypes: [], exitCode: 1 } }]);
  });

  it("rejects duplicate or malformed execution entries when reading unified files", () => {
    const header = { type: "session.format", data: { version: 1 }, provenance: { component: "collector" } };
    const execution = { type: "agent.execution", data: { categories: [], errorCodes: [], errorTypes: [], exitCode: 0 } };
    expect(() => sessionCLI(["markdown", write("duplicate.jsonl", [header, execution, execution])])).toThrow("multiple agent.execution");
    expect(() => sessionCLI(["markdown", write("malformed.jsonl", [header, { ...execution, data: { ...execution.data, exitCode: "0" } }])])).toThrow("Invalid agent.execution exitCode");
  });

  it("reports missing input, engine, and invalid modes", () => {
    expect(() => sessionCLI([])).toThrow("input path is required");
    expect(() => sessionCLI(["agent-markdown", root])).toThrow("engine is required");
    expect(() => sessionCLI(["invalid", root])).toThrow("Unsupported session CLI mode");
  });
});
