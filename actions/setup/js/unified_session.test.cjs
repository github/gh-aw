import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import fs from "node:fs";
import path from "node:path";
import { collectUnifiedSession, finalizeUnifiedSession, main, mergeSessionSources, normalizeRuntimeEvent, parseEngineSession, sessionTimestamp, writeUnifiedSession } from "./unified_session.cjs";
import { serializeSessionArtifact, writeSessionArtifact, inspectSessionCheckpoint } from "./session_artifact.cjs";
import { normalizeUnifiedSessionEvent } from "./unified_session_payload.cjs";
import { createSessionValidator, validateSession } from "./scripts/validate_session.cjs";
import { compactUnifiedSession } from "./compact_unified_session.cjs";
import { sendSessionLogs } from "./send_otlp_session_logs.cjs";
import { createManifestLogger, extractCreatedItemFromResult } from "./safe_output_manifest.cjs";

const req = require;
const { writeDetectionUsageResult } = req("./generate_usage_activity_summary.cjs");
const { parseCustomLog } = req("./parse_custom_log.cjs");
const { success: piSuccess } = req("./fixtures/pi_ci_stream.cjs");
const claudeFixtures = req("./fixtures/claude_ci_sessions.cjs");
const { dynamicWorkflow } = req("./fixtures/claude_dynamic_workflow.cjs");
const { useModelOverrides } = req("./fixtures/model_overrides.cjs");
const { computeGraders, DEFAULT_GRADER_IDS } = req("./trace_graders.cjs");
const { normalizeCopilotSession } = req("./copilot_session.cjs");
const codexNoTools = fs.readFileSync(new URL("./test_data/codex_ci_no_tools.jsonl", import.meta.url), "utf8");
const declaredEngines = JSON.parse(fs.readFileSync(new URL("../../../.github/aw/engines.json", import.meta.url), "utf8")).engines.map(({ id }) => id);
const researchEngines = [...new Set(["agy", "claude", "codex", "copilot", "gemini", "pi", "custom", ...declaredEngines])];

describe("Unified conclusion session", () => {
  let root;
  let originalEnv;
  let originalCore;
  let restoreModels;
  beforeEach(() => {
    root = fs.mkdtempSync(path.resolve(".gh-aw-unified-session-"));
    originalEnv = { ...process.env };
    process.env.GITHUB_RUN_ID = "123";
    process.env.GITHUB_RUN_ATTEMPT = "2";
    originalCore = global.core;
    global.core = { info: vi.fn(), warning: vi.fn() };
  });

  it("collects only matching-run gateway availability without tool definitions or secrets", () => {
    const file = path.join(root, "mcp-logs", "runtime-inventory.json");
    fs.mkdirSync(path.dirname(file));
    const data = {
      runId: "123",
      runAttempt: "2",
      servers: [
        { name: "github", availability: "available", version: "1", endpoint: "urn:gh-aw:mcp-gateway:github", toolListComplete: true, tools: ["unused"], authorization: "private-token" },
        { name: "offline", availability: "unavailable", endpoint: "https://example.invalid/?token=private-token" },
      ],
    };
    fs.writeFileSync(file, JSON.stringify({ type: "mcp.inventory", data }));
    let events = collectUnifiedSession({ rootDir: root }).events;
    expect(events.find(event => event.type === "mcp.inventory")).toMatchObject({
      data: {
        runId: "123",
        runAttempt: "2",
        servers: [
          { name: "github", availability: "available", version: "1", endpoint: "urn:gh-aw:mcp-gateway:github", toolListComplete: true, tools: ["unused"] },
          { name: "offline", availability: "unavailable" },
        ],
      },
      provenance: { component: "mcp", phase: "agent", path: "mcp-logs/runtime-inventory.json" },
    });
    expect(JSON.stringify(events)).not.toContain("private-token");
    fs.writeFileSync(file, JSON.stringify({ type: "mcp.inventory", data: { ...data, runAttempt: "1" } }));
    events = collectUnifiedSession({ rootDir: root, warn: vi.fn() }).events;
    expect(events.some(event => event.type === "mcp.inventory")).toBe(false);
  });
  afterEach(() => {
    restoreModels?.();
    restoreModels = undefined;
    process.env = originalEnv;
    global.core = originalCore;
    vi.restoreAllMocks();
    fs.rmSync(root, { recursive: true, force: true });
  });

  function write(file, entries) {
    const target = path.join(root, file);
    fs.mkdirSync(path.dirname(target), { recursive: true });
    fs.writeFileSync(target, typeof entries === "string" ? entries : file.endsWith(".json") ? JSON.stringify(entries) : entries.map(entry => JSON.stringify(entry)).join("\n") + "\n");
    return target;
  }

  describe("structural diff evidence", () => {
    const { diffStructuralSnapshots } = req("./lsp_structural_diff.cjs");
    const { MAX_ARTIFACT_BYTES, MAX_FILES, MAX_EDITS_PER_FILE, MAX_PUBLISHED_EDITS, MAX_GROUPS } = req("./structural_diff_limits.cjs");
    const pathId = `p1:${"1".repeat(64)}`;
    const secondPathId = `p1:${"4".repeat(64)}`;
    const fingerprint = `s1:${"2".repeat(64)}`;
    const directory = () => path.join(root, "analysis-download");
    const contents = () => ({
      version: 1,
      status: "partial",
      provenance: { source: "agent-worktree-snapshots", analysis: "isolated-lsp", attested: false },
      observations: [
        { pathId, change: "modified", mode: "mixed", fingerprint, edits: [{ operation: "added", fingerprint, evidence: ["symbols"] }], omittedEdits: 0 },
        { pathId: secondPathId, change: "added", mode: "structural", fingerprint, edits: [{ operation: "added", fingerprint, evidence: ["symbols"] }], omittedEdits: 0 },
        { pathId: `p1:${"3".repeat(64)}`, change: "deleted", mode: "unavailable", fingerprint: null, edits: [], omittedEdits: 0 },
      ],
      groups: [{ fingerprint, operation: "added", occurrences: 2, pathIds: [pathId, secondPathId] }],
      summary: { inputFiles: 3, structuralFiles: 1, mixedFiles: 1, textualFiles: 0, unavailableFiles: 1, unchangedFiles: 0, skippedFiles: 0, groups: 1, omittedGroups: 0 },
      coverage: {
        symbols: { available: 2, partial: 0, unsupported: 0, missing: 2 },
        semanticTokens: { available: 0, partial: 1, unsupported: 0, missing: 3 },
        selectionRanges: { available: 0, partial: 0, unsupported: 1, missing: 3 },
        references: { available: 0, partial: 0, unsupported: 0, missing: 4 },
      },
      capture: { skippedFiles: 1 },
    });
    const structuralEvents = events => events.filter(event => event.type.startsWith("sdiff.") || event.type.startsWith("structural_diff."));
    const persist = options => {
      writeUnifiedSession({ rootDir: root, ...options });
      const text = fs.readFileSync(path.join(root, "usage/aw_session.jsonl"), "utf8");
      expect(validateSession(text)).toBeGreaterThan(0);
      return {
        text,
        events: text
          .trimEnd()
          .split("\n")
          .map(line => JSON.parse(line)),
      };
    };

    it("publishes only allowlisted artifact fields as untimed, typed events with collector provenance", () => {
      const clean = contents();
      const artifact = contents();
      artifact.provenance.command = "PRIVATE_SOURCE";
      artifact.observations[0].path = "PRIVATE_PATH";
      artifact.observations[0].edits[0].rawSource = "PRIVATE_SOURCE";
      artifact.groups[0].metadata = { authorization: "PRIVATE_TOKEN" };
      artifact.coverage.symbols.detail = "PRIVATE_SYMBOL";
      artifact.summary.stdout = "::add-mask::unregistered-mask";
      write("analysis-download/structural-diffs.json", artifact);
      const { text, events } = persist({ structuralDiffs: { directory: directory() } });
      expect(inspectSessionCheckpoint(Buffer.from(text)).status).toBe("valid");
      expect(events.at(-1)).toMatchObject({ type: "session.checkpoint", data: { eventCount: events.length - 1 } });
      const { observations, groups, ...coverage } = clean;
      expect(structuralEvents(events)).toEqual(
        [
          { type: "sdiff.coverage", data: coverage },
          ...observations.map(({ pathId, change, mode, fingerprint, edits, omittedEdits }) => ({
            type: "sdiff.observation",
            data: { pathId, op: change, mode, fp: fingerprint, edits: edits.map(edit => ({ op: edit.operation, fp: edit.fingerprint, ev: edit.evidence })), omitted: omittedEdits },
          })),
          ...groups.map(({ fingerprint, operation, occurrences, pathIds }) => ({ type: "sdiff.group", data: { fp: fingerprint, op: operation, n: occurrences, pathIds } })),
        ].map((event, index) => ({
          ...event,
          provenance: { component: "sdiff", phase: "conclusion", path: "structural-diffs.json", index },
        }))
      );
      expect(text).not.toMatch(/PRIVATE_|unregistered-mask/);
    });

    it("publishes the optional versioned digest only for opted-in evidence and keeps legacy edit fields", () => {
      const artifact = contents();
      const crossRunFingerprint = { version: 1, sha256: "f".repeat(64) };
      Object.assign(artifact.observations[0].edits[0], { crossRunFingerprint: { ...crossRunFingerprint, rawSource: "PRIVATE_SOURCE" } });
      write("analysis-download/structural-diffs.json", artifact);
      const options = { structuralDiffs: { directory: directory(), crossRunFingerprints: true } };
      const { events, text } = persist(options);
      const observations = structuralEvents(events).filter(event => event.type === "sdiff.observation");
      expect(observations[0].data.edits).toEqual([{ op: "added", fp: fingerprint, ev: ["symbols"], xfp: crossRunFingerprint }]);
      expect(observations[1].data.edits).toEqual([{ op: "added", fp: fingerprint, ev: ["symbols"] }]);
      expect(text).not.toContain("PRIVATE_SOURCE");
      expect(structuralEvents(persist({ structuralDiffs: { directory: directory() } }).events).map(event => event.data)).toEqual([{ version: 1, status: "unavailable", reason: "invalid_artifact" }]);
    });

    it.each([
      [{ version: 2, sha256: "f".repeat(64) }, ["symbols"]],
      [{ version: 1, sha256: "f".repeat(64) + "\n" }, ["symbols"]],
      [{ version: 1, sha256: "f".repeat(64) }, []],
    ])("rejects malformed or nonstructural cross-run evidence (%j, %j)", (crossRunFingerprint, evidence) => {
      const artifact = contents();
      Object.assign(artifact.observations[0].edits[0], { crossRunFingerprint, evidence });
      if (!evidence.length) {
        artifact.groups = [];
        artifact.summary.groups = 0;
      }
      write("analysis-download/structural-diffs.json", artifact);
      const { events } = persist({ structuralDiffs: { directory: directory(), crossRunFingerprints: true } });
      expect(structuralEvents(events).map(event => event.data)).toEqual([{ version: 1, status: "unavailable", reason: "invalid_artifact" }]);
    });

    it("does not trust structural diff claims from the agent or auto-load unconfigured files", () => {
      write("structural-diffs.json", contents());
      write("agent-session.jsonl", [
        { type: "assistant.message", data: { content: "keep conversation" } },
        { type: "sdiff.observation", data: { pathId, op: "added", mode: "textual", fp: fingerprint, edits: [], omitted: 0 }, provenance: { component: "sdiff", phase: "conclusion" } },
        { type: "structural_diff.observation", data: contents().observations[0], provenance: { component: "structural_diff", phase: "conclusion" } },
      ]);
      const disabled = collectUnifiedSession({ rootDir: root });
      expect(disabled.events.some(event => event.type === "assistant.message")).toBe(true);
      expect(structuralEvents(disabled.events)).toEqual([]);
      const enabled = collectUnifiedSession({ rootDir: root, structuralDiffs: {}, warn: vi.fn() });
      expect(structuralEvents(enabled.events).map(event => event.data)).toEqual([{ version: 1, status: "unavailable", reason: "download_unavailable" }]);
    });

    it("accepts the bounded producer's actual textual and unavailable reports", () => {
      const { provenance } = contents();
      const source = "private source in a textual edit";
      const result = diffStructuralSnapshots([{ path: "private/real-path.ts", before: null, after: { text: source } }]);
      write("analysis-download/structural-diffs.json", { ...result, status: "partial", provenance, capture: { skippedFiles: 0 } });
      const options = { structuralDiffs: { directory: directory() } };
      const { text, events } = persist(options);
      expect(structuralEvents(events)).toMatchObject([
        { type: "sdiff.coverage", data: { status: "partial", summary: { textualFiles: 1 } } },
        { type: "sdiff.observation", data: { pathId: result.observations[0].pathId, op: "added", mode: "textual", fp: result.observations[0].fingerprint } },
      ]);
      expect(text).not.toContain(source);
      expect(text).not.toContain("private/real-path.ts");

      write("analysis-download/structural-diffs.json", { ...diffStructuralSnapshots([]), status: "unavailable", provenance, capture: { skippedFiles: 1 } });
      expect(structuralEvents(persist(options).events)).toMatchObject([{ type: "sdiff.coverage", data: { status: "unavailable", capture: { skippedFiles: 1 } } }]);
    });

    it("bounds worst-case structural evidence in the emitted JSONL and rejects over-budget edit counts", () => {
      const id = (prefix, index) => `${prefix}1:${index.toString(16).padStart(64, "0")}`;
      const artifact = contents();
      artifact.observations = Array.from({ length: MAX_FILES }, (_, index) => {
        const edits =
          index < MAX_PUBLISHED_EDITS / MAX_EDITS_PER_FILE
            ? Array.from({ length: MAX_EDITS_PER_FILE }, (_, edit) => ({
                operation: "modified",
                fingerprint: id("s", (index % 4) * MAX_EDITS_PER_FILE + edit),
                evidence: ["symbols", "semanticTokens", "selectionRanges", "references"],
              }))
            : [];
        return { pathId: id("p", index), change: "modified", mode: "structural", fingerprint: id("s", index), edits, omittedEdits: edits.length ? 0 : MAX_EDITS_PER_FILE };
      });
      artifact.groups = Array.from({ length: MAX_GROUPS }, (_, index) => {
        const fingerprint = id("s", index);
        const pathIds = artifact.observations.filter(file => file.edits.some(edit => edit.fingerprint === fingerprint)).map(file => file.pathId);
        return { operation: "modified", fingerprint, occurrences: pathIds.length, pathIds };
      });
      Object.assign(artifact.summary, { inputFiles: MAX_FILES, structuralFiles: MAX_FILES, mixedFiles: 0, unavailableFiles: 0, groups: MAX_GROUPS });
      const baseline = persist().text;
      const options = { structuralDiffs: { directory: directory() } };
      expect(Buffer.byteLength(JSON.stringify(artifact))).toBeLessThan(MAX_ARTIFACT_BYTES);
      write("analysis-download/structural-diffs.json", artifact);
      const published = persist(options);
      expect(structuralEvents(published.events)).toHaveLength(1 + MAX_FILES + MAX_GROUPS);
      expect(Buffer.byteLength(published.text) - Buffer.byteLength(baseline)).toBeLessThanOrEqual(144 * 1024);

      for (const { edits } of artifact.observations) {
        for (const edit of edits) Object.assign(edit, { crossRunFingerprint: { version: 1, sha256: "f".repeat(64) } });
      }
      const optedIn = { structuralDiffs: { directory: directory(), crossRunFingerprints: true } };
      expect(Buffer.byteLength(JSON.stringify(artifact))).toBeGreaterThan(MAX_ARTIFACT_BYTES);
      write("analysis-download/structural-diffs.json", artifact);
      const enriched = structuralEvents(persist(optedIn).events);
      expect(enriched).toHaveLength(1 + MAX_FILES + MAX_GROUPS);
      expect(enriched.filter(event => event.type === "sdiff.observation").flatMap(event => event.data.edits.filter(edit => edit.xfp))).toHaveLength(MAX_PUBLISHED_EDITS);

      artifact.observations.at(-1).edits.push({ operation: "modified", fingerprint: id("s", 999), evidence: ["symbols"] });
      write("analysis-download/structural-diffs.json", artifact);
      expect(structuralEvents(persist(optedIn).events).map(event => event.data)).toEqual([{ version: 1, status: "unavailable", reason: "invalid_artifact" }]);
    });

    it.each([
      ["absent", "missing_artifact", () => fs.mkdirSync(directory())],
      ["malformed JSON", "invalid_artifact", () => write("analysis-download/structural-diffs.json", "SECRET_ARTIFACT{")],
      ["oversized", "invalid_artifact", () => write("analysis-download/structural-diffs.json", JSON.stringify(contents()).padEnd(MAX_ARTIFACT_BYTES + 1))],
      [
        "symlink",
        "invalid_artifact",
        () => {
          const outside = write("other/structural-diffs.json", contents());
          fs.mkdirSync(directory());
          fs.symlinkSync(outside, path.join(directory(), "structural-diffs.json"));
        },
      ],
      [
        "invalid nested digest",
        "invalid_artifact",
        () => {
          const artifact = contents();
          artifact.observations[0].edits[0].fingerprint = `${fingerprint}\n`;
          write("analysis-download/structural-diffs.json", artifact);
        },
      ],
      [
        "too many edits",
        "invalid_artifact",
        () => {
          const artifact = contents();
          artifact.observations[0].edits = Array(17).fill(artifact.observations[0].edits[0]);
          write("analysis-download/structural-diffs.json", artifact);
        },
      ],
      [
        "an attestation claim",
        "invalid_artifact",
        () => {
          const artifact = contents();
          artifact.provenance.attested = true;
          write("analysis-download/structural-diffs.json", artifact);
        },
      ],
      [
        "a group unsupported by the edit occurrences",
        "invalid_artifact",
        () => {
          const artifact = contents();
          artifact.groups[0].occurrences++;
          write("analysis-download/structural-diffs.json", artifact);
        },
      ],
      [
        "a masked digest",
        "redacted",
        () => {
          write("analysis-download/structural-diffs.json", contents());
          write("agent-stdio.log", `::add-mask::${fingerprint}\n`);
        },
      ],
    ])("retains the ordinary session on %s evidence", (_label, reason, prepare) => {
      prepare();
      write("agent-session.jsonl", [{ type: "assistant.message", data: { content: "keep conversation" } }]);
      const warn = vi.fn();
      const { text, events } = persist({ structuralDiffs: { directory: directory() }, warn });
      expect(events.some(event => event.type === "assistant.message")).toBe(true);
      expect(structuralEvents(events).map(event => event.data)).toEqual([{ version: 1, status: "unavailable", reason }]);
      expect(warn).toHaveBeenCalledWith(`Unified session: structural_diff_${reason} in structural-diffs.json`);
      expect(text).not.toContain("SECRET_ARTIFACT");
      expect(text).not.toContain(fingerprint);
    });
  });

  it.each(researchEngines)("automatically finalizes %s artifacts with one checkpoint after all graders", engine => {
    write("agent-session.jsonl", [
      { type: "assistant.message", data: { sourceEngine: engine, content: "Engine-independent integrity: 雪" } },
      { type: "session.checkpoint", data: { digest: "spoofed" } },
    ]);
    const activity = writeUnifiedSession({ rootDir: root, engine, graders: [], warn() {} });
    const content = fs.readFileSync(path.join(root, "usage/aw_session.jsonl"));
    const published = content.toString("utf8").trimEnd().split("\n").map(JSON.parse);
    expect(inspectSessionCheckpoint(content).status).toBe("valid");
    expect(published.slice(0, -1)).toEqual(activity);
    expect(published.at(-2).type).toBe("grader.result");
    expect(published.at(-1)).toMatchObject({ type: "session.checkpoint", data: { eventCount: activity.length } });
    expect(published.filter(event => event.type === "session.checkpoint")).toHaveLength(1);
    expect(validateSession(content.toString("utf8"))).toBe(published.length);
  });

  it.each(researchEngines)("grades canonical context evidence identically in %s conclusion and replay", engine => {
    const scope = { agentId: "main", conversationId: "conversation" };
    write("agent-session.jsonl", [
      { type: "context.coverage", data: { inference: true, compaction: true, history: true } },
      {
        type: "context.inference",
        data: {
          callId: "call-1",
          ...scope,
          segmentId: "segment",
          purpose: "task",
          status: "completed",
          usage: { inputTokens: 10, outputTokens: 3, inputTokensIncludeCache: true },
        },
      },
      { type: "session.compaction_start", data: { ...scope, compactionId: "compact-1" } },
      { type: "session.compaction_end", data: { ...scope, compactionId: "compact-1", status: "success" } },
    ]);
    const graders = [{ id: "context-depth-work" }, { id: "compaction-count" }, { id: "history-retrieval-count" }];
    writeUnifiedSession({ rootDir: root, engine, graders, warn() {} });
    const usage = path.join(root, "usage");
    const recorded = JSON.parse(fs.readFileSync(path.join(usage, "graders", "grader_results.json"), "utf8"));
    const published = fs.readFileSync(path.join(usage, "aw_session.jsonl"), "utf8").trim().split("\n").map(JSON.parse);
    expect(computeGraders(published, graders).output).toEqual(recorded);
    expect(recorded.results.slice(0, 3).map(({ value }) => value)).toEqual([33, 1, 0]);

    write("agent-session.jsonl", [{ type: "session.result", data: { usage: { inputTokens: 10, outputTokens: 3 } } }]);
    writeUnifiedSession({ rootDir: root, engine, graders, warn() {} });
    const uninstrumented = JSON.parse(fs.readFileSync(path.join(usage, "graders", "grader_results.json"), "utf8"));
    expect(uninstrumented.results.slice(0, 3).map(({ value }) => value)).toEqual([null, null, null]);
  });

  it.each([false, true])("publishes scoped native Copilot receipts without inventing coverage (persisted parser trace: %s)", persisted => {
    const usage = {
      type: "assistant.usage",
      id: "usage",
      data: {
        apiCallId: "provider-call",
        accounting: { sourceSessionId: "copilot-native", usageId: "call", sequence: 1 },
        interactionType: "conversation-agent",
        inputTokens: 100,
        outputTokens: 12,
        cacheReadTokens: 40,
        reasoningTokens: 4,
        maxPromptTokens: 1000,
      },
    };
    const records = [
      { type: "session.start", id: "start", data: { sessionId: "copilot-native" } },
      usage,
      usage,
      { type: "session.usage_record", id: "durable-copy", data: { usage: usage.data } },
      {
        type: "session.usage_record",
        id: "durable-only",
        agentId: "child",
        data: { usage: { ...usage.data, accounting: { sourceSessionId: "copilot-native", usageId: "durable-call", sequence: 2 }, interactionType: "conversation-subagent" } },
      },
      { ...usage, id: "unknown", data: { ...usage.data, apiCallId: "unknown", interactionType: "future-class" } },
      { type: "session.compaction_start", id: "begin", data: { compactionAttemptId: "same", trigger: "threshold", currentTokens: 80 } },
      { type: "session.compaction_start", id: "begin-child", agentId: "child", data: { compactionAttemptId: "same" } },
      { type: "session.compaction_start", id: "interrupted", data: { compactionAttemptId: "interrupted" } },
      { type: "session.compaction_summarized", id: "pending", data: { compactionAttemptId: "interrupted", applyPending: true, summaryContent: "private pending summary" } },
      {
        type: "session.compaction_complete",
        id: "done",
        timestamp: "2026-11-03T00:00:00Z",
        data: {
          compactionAttemptId: "same",
          success: true,
          outcome: "applied",
          preCompactionTokens: 80,
          postCompactionTokens: 16,
          tokenAccountingBasis: "local_full_context_estimate",
          compactionTokensUsed: { requestCount: 2, inputTokens: 60, outputTokens: 12, duration: 405 },
          attemptMetrics: { durationMs: 550 },
          summaryContent: "private applied summary",
          customInstructions: "private instructions",
          checkpointPath: "private checkpoint",
        },
      },
      { type: "session.compaction_complete", id: "failed", agentId: "child", data: { compactionAttemptId: "same", success: false, outcome: "failed", error: "private error" } },
      { type: "session.compaction_complete", id: "discarded", data: { compactionAttemptId: "discarded", success: true, outcomeReason: "no_applicable_history" } },
      { type: "session.compaction_complete", id: "no-id", data: { success: true } },
      { type: "session.compaction_complete", id: "checkpoint", checkpoint: true, data: { compactionAttemptId: "replay", success: true } },
    ];
    const nativeFile = "sandbox/agent/logs/copilot-session-state/copilot-native/events.jsonl";
    write(nativeFile, records);
    if (persisted)
      write(
        "agent-session.jsonl",
        normalizeCopilotSession(records).map((event, index) => ({ ...event, provenance: { component: "agent", phase: "agent", path: nativeFile, index } }))
      );
    const graders = ["peak-context-tokens", "compaction-count", "compaction-retention-ratio", "history-retrieval-count"].map(id => ({ id }));
    writeUnifiedSession({ rootDir: root, engine: "copilot", graders, warn() {} });
    const text = fs.readFileSync(path.join(root, "usage", "aw_session.jsonl"), "utf8");
    const published = text.trim().split("\n").map(JSON.parse);
    expect(text).not.toMatch(/private (pending|applied|instructions|checkpoint|error)/);
    expect(published.filter(event => event.type === "context.inference").map(event => event.data)).toEqual([
      {
        agentId: "main",
        conversationId: "copilot-native",
        callId: "call",
        purpose: "task",
        status: "completed",
        usage: { inputTokens: 100, outputTokens: 12, inputTokensIncludeCache: true, cacheReadInputTokens: 40 },
      },
      {
        agentId: "child",
        conversationId: "copilot-native",
        callId: "durable-call",
        purpose: "task",
        status: "completed",
        usage: { inputTokens: 100, outputTokens: 12, inputTokensIncludeCache: true, cacheReadInputTokens: 40 },
      },
    ]);
    expect(published.filter(event => event.type === "session.compaction_start").map(event => event.data)).toEqual([
      { agentId: "main", conversationId: "copilot-native", compactionId: "same", trigger: "threshold" },
      { agentId: "child", conversationId: "copilot-native", compactionId: "same" },
      { agentId: "main", conversationId: "copilot-native", compactionId: "interrupted" },
    ]);
    const ends = published.filter(event => event.type === "session.compaction_end");
    expect(ends.map(event => event.data)).toEqual(
      expect.arrayContaining([
        { agentId: "main", conversationId: "copilot-native", compactionId: "same", status: "success", durationMs: 550 },
        { agentId: "child", conversationId: "copilot-native", compactionId: "same", status: "failed" },
      ])
    );
    expect(ends).toHaveLength(2);
    expect(published.find(event => event.id === "discarded").data.outcomeReason).toBe("no_applicable_history");
    expect(ends.find(event => event.id === "done").timestamp).toBe("2026-11-03T00:00:00Z");
    expect(published.some(event => event.type === "context.coverage")).toBe(false);
    const recorded = JSON.parse(fs.readFileSync(path.join(root, "usage", "graders", "grader_results.json"), "utf8"));
    expect(computeGraders(published, graders).output).toEqual(recorded);
    expect(recorded.results.slice(0, graders.length).map(({ value }) => value)).toEqual([null, null, null, null]);

    const observed = graders.map(grader => ({ ...grader, config: { "evidence-mode": "observed" } }));
    writeUnifiedSession({ rootDir: root, engine: "copilot", graders: observed, warn() {} });
    const observedResults = JSON.parse(fs.readFileSync(path.join(root, "usage", "graders", "grader_results.json"), "utf8"));
    const replay = fs
      .readFileSync(path.join(root, "usage", "aw_session.jsonl"), "utf8")
      .trim()
      .split("\n")
      .map(JSON.parse);
    expect(computeGraders(replay, observed).output).toEqual(observedResults);
    expect(replay.find(event => event.type === "grader.result").data.results[0].evidence).toEqual(observedResults.results[0].evidence);
    expect(observedResults.results.slice(0, graders.length).map(({ value }) => value)).toEqual([112, 1, null, null]);
    expect(observedResults.results[0]).toMatchObject({ status: "observed", passed: null, evidence: { mode: "observed", interpretation: "lower-bound", sampleSize: 2 } });
  });

  it("finalizes collected sources as a session artifact", () => {
    const result = finalizeUnifiedSession({
      sources: [],
      warnings: [],
      routingEstimates: [],
      routingObservations: [],
      masks: new Set(["private-value"]),
      canonicalCopilot: false,
    });

    expect(result.events[0]).toMatchObject({ type: "session.format" });
    expect(result.events.find(event => event.type === "session.collection").data.sources).toEqual([]);
    expect(result.maskedValues).toEqual(["private-value"]);
  });

  it.each([
    ["explicit engine", { engine: "copilot" }],
    ["canonical Copilot", { canonicalCopilot: true }],
  ])("finalizes populated sources with %s routing", (_label, routing) => {
    const persistedWarning = { type: "session.collection_warning", data: { path: "agent-session.jsonl", code: "malformed_jsonl", line: 4 } };
    const sources = [
      {
        component: "agent",
        phase: "agent",
        path: "agent-session.jsonl",
        events: [
          persistedWarning,
          {
            type: "session.shutdown",
            provenance: { component: "agent", phase: "agent", path: "sandbox/agent/logs/copilot-session-state/native/events.jsonl", index: 1 },
            data: { totalNanoAiu: 0, accountingSnapshot: { aiCreditsStatus: "complete", totalNanoAiu: 0 } },
          },
        ],
      },
    ];
    const warnings = [
      { type: "session.collection_warning", data: { path: "agent-session.jsonl", code: "malformed_jsonl", line: 4 } },
      { type: "session.collection_warning", data: { path: "mcp-logs/events.jsonl", code: "malformed_json", line: 2 } },
    ];
    const result = finalizeUnifiedSession({
      sources,
      warnings,
      routingEstimates: [],
      routingObservations: [],
      masks: new Set(),
      ...routing,
    });

    expect(result.events[0]).toMatchObject({ type: "session.format" });
    const summary = result.events.find(event => event.type === "session.collection");
    expect(summary.data).toMatchObject({
      sources: [{ component: "agent", phase: "agent", path: "agent-session.jsonl", events: 2 }],
      warnings: 2,
      absentComponents: ["mcp", "firewall", "safe_output", "experiment", "grader", "eval", "workflow"],
    });
    expect(result.events.filter(event => event.type === "session.collection_warning" && event.provenance.component === "collector")).toHaveLength(2);
    expect(result.events.find(event => event.type === "session.shutdown").data).toEqual({ aiCreditsStatus: "complete", totalNanoAiu: 0 });
    expect(sources).toHaveLength(1);
    expect(sources[0].events).toHaveLength(2);
  });

  it("collects only matching runner-reported container telemetry with unverified integrity", () => {
    const evidence = {
      component: "mcp-gateway",
      imageId: `sha256:${"a".repeat(64)}`,
      repoDigests: [`ghcr.io/github/gateway@sha256:${"b".repeat(64)}`],
      runId: "123",
      runAttempt: "2",
      token: "private-token",
      evidenceIntegrity: "authenticated",
    };
    write("mcp-logs/runtime-container.json", evidence);
    const observed = collectUnifiedSession({ rootDir: root }).events.find(event => event.type === "runtime.container");
    expect(observed.data).toEqual({ component: evidence.component, imageId: evidence.imageId, repoDigests: evidence.repoDigests, runId: "123", runAttempt: "2", evidenceIntegrity: "unverified" });
    expect(observed.provenance).toMatchObject({ component: "runtime", phase: "agent", path: "mcp-logs/runtime-container.json" });
    const validate = createSessionValidator("unified").event;
    expect(validate(observed), JSON.stringify(validate.errors)).toBe(true);
    for (const invalid of [{ runId: "other" }, { runAttempt: "1" }, { imageId: "not-observed" }, { component: "arbitrary" }]) {
      write("mcp-logs/runtime-container.json", { ...evidence, ...invalid });
      expect(collectUnifiedSession({ rootDir: root }).events.some(event => event.type === "runtime.container")).toBe(false);
    }
    fs.unlinkSync(path.join(root, "mcp-logs/runtime-container.json"));
    expect(collectUnifiedSession({ rootDir: root }).events.some(event => event.type === "runtime.container")).toBe(false);
  });

  it("collects sandboxed run-step outcomes without recording script or environment data", () => {
    write("sandboxed-run-steps.jsonl", [{ outcome: "failure", exitCode: 7, durationMs: 1234 }]);

    const observed = collectUnifiedSession({ rootDir: root }).events.find(event => event.type === "execution.result" && event.provenance.component === "workflow");

    expect(observed).toMatchObject({
      data: { outcome: "failure", exitCode: 7, durationMs: 1234 },
      provenance: { component: "workflow", phase: "agent", path: "sandboxed-run-steps.jsonl" },
    });
    expect(JSON.stringify(observed)).not.toMatch(/script|secret|environment/i);
    const validate = createSessionValidator("unified").event;
    expect(validate(observed), JSON.stringify(validate.errors)).toBe(true);
  });

  it("enforces runtime container digest and run identifier formats in the public schema", () => {
    const data = { component: "mcp-gateway", imageId: `sha256:${"a".repeat(64)}`, repoDigests: [`ghcr.io/github/gateway@sha256:${"b".repeat(64)}`], runId: "123", runAttempt: "2", evidenceIntegrity: "unverified" };
    const validate = createSessionValidator("unified").event;
    const event = data => ({ type: "runtime.container", data, provenance: { component: "runtime", phase: "agent", path: "mcp-logs/runtime-container.json", index: 0 } });
    expect(validate(event(data))).toBe(true);
    for (const invalid of [
      { imageId: "private-token" },
      { imageId: `sha256:${"A".repeat(64)}` },
      { imageId: `${data.imageId}\n` },
      { repoDigests: ["invalid"] },
      { repoDigests: [`${data.repoDigests[0]}\n`] },
      { runId: "0" },
      { runId: "0123" },
      { runId: "123\n" },
      { runAttempt: "0" },
      { runAttempt: "02" },
      { runAttempt: "2 " },
      { runAttempt: 2 },
    ]) {
      expect(validate(event({ ...data, ...invalid })), JSON.stringify(invalid)).toBe(false);
    }
  });

  it("collects allowlisted Azure broker events from both phases in chronological order", () => {
    const names = [
      "broker.ready",
      "broker.request",
      "broker.request.failed",
      "token.cache.hit",
      "token.renew.start",
      "token.renew.join",
      "token.renew.success",
      "token.renew.failed",
      "azure.assertion.start",
      "azure.assertion.success",
      "azure.agent.exchange.start",
      "azure.agent.exchange.success",
      "azure.exchange.start",
      "azure.exchange.success",
      "azure.exchange.failed",
    ];
    const timestamp = index => `2026-11-08T12:00:${String(index).padStart(2, "0")}.123Z`;
    write(
      "azure-broker/agent/azure_token_broker.jsonl",
      names.filter((_, index) => index % 2 === 0).map((event, index) => ({ event, timestamp: timestamp(index * 2) }))
    );
    write(
      "azure-broker/safe-output/azure_token_broker.jsonl",
      names.filter((_, index) => index % 2 === 1).map((event, index) => ({ event, timestamp: timestamp(index * 2 + 1) }))
    );
    write("agent-session.jsonl", [{ type: "assistant.message", timestamp: "2026-11-08T12:00:02.500Z", data: { content: "ok" } }]);
    const output = path.join(root, "usage/aw_session.jsonl");
    const events = writeUnifiedSession({ rootDir: root, outputPath: output });
    const broker = events.filter(event => event.type === "connector.azure_token_broker");
    expect(broker.map(event => event.data.event)).toEqual(names);
    for (const [index, event] of broker.entries()) {
      const phase = index % 2 === 0 ? "agent" : "safe-output";
      expect(event).toEqual({
        type: "connector.azure_token_broker",
        timestamp: timestamp(index),
        data: { event: names[index] },
        provenance: { component: "connector", phase, path: `azure-broker/${phase}/azure_token_broker.jsonl`, index: Math.floor(index / 2), timestampMs: Date.parse(timestamp(index)) },
      });
    }
    const message = events.findIndex(event => event.type === "assistant.message");
    expect(events.indexOf(broker[2])).toBeLessThan(message);
    expect(message).toBeLessThan(events.indexOf(broker[3]));
    expect(validateSession(fs.readFileSync(output, "utf8"))).toBe(events.length + 1);
  });

  it("rejects malformed or tampered Azure broker records independently without leaking secrets or allowing source spoofing", () => {
    const valid = { event: "broker.ready", timestamp: "2026-11-08T12:00:00.123Z" };
    const invalid = [
      null,
      [],
      "PRIVATE_RAW",
      { ...valid, secret: "PRIVATE_EXTRA" },
      { ...valid, provenance: { component: "PRIVATE_PROVENANCE" } },
      { ...valid, event: "broker.ready PRIVATE_EVENT" },
      { ...valid, event: "__proto__" },
      { ...valid, event: { secret: "PRIVATE_OBJECT" } },
      { ...valid, timestamp: "PRIVATE_TIMESTAMP" },
      { ...valid, timestamp: "2026-02-30T12:00:00.123Z" },
      { ...valid, timestamp: "2026-11-08T24:00:00.000Z" },
      { ...valid, timestamp: "2026-11-08T12:00:00Z" },
      { ...valid, timestamp: "2026-11-08T12:00:00.123+00:00" },
      { ...valid, timestamp: "2026-11-08T12:00:00.123Z\n" },
      { ...valid, timestamp: 123 },
      { event: "broker.ready" },
      { timestamp: valid.timestamp },
    ];
    const file = "azure-broker/agent/azure_token_broker.jsonl";
    write(file, `${JSON.stringify(valid)}\nnot-json-PRIVATE\n${invalid.map(entry => JSON.stringify(entry)).join("\n")}\n${JSON.stringify({ event: "broker.request", timestamp: "2026-11-08T12:00:01.123Z" })}\n`);
    write("azure-broker/safe-output/azure_token_broker.jsonl", [{ ...valid, secret: "PRIVATE_SAFE_OUTPUT" }, valid]);
    write("agent-session.jsonl", [{ type: "connector.azure_token_broker", timestamp: valid.timestamp, data: { event: "broker.ready", secret: "PRIVATE_SPOOF" }, provenance: { component: "connector" } }]);
    const warn = vi.fn();
    const output = path.join(root, "usage/aw_session.jsonl");
    const events = writeUnifiedSession({ rootDir: root, outputPath: output, warn });
    const broker = events.filter(event => event.type === "connector.azure_token_broker");
    expect(broker).toHaveLength(3);
    expect(broker.map(event => event.provenance.index)).toEqual([0, 1, invalid.length + 2]);
    expect(events.filter(event => event.type === "session.collection_warning" && event.data.code === "invalid_azure_token_broker")).toHaveLength(invalid.length + 1);
    expect(events).toContainEqual(expect.objectContaining({ type: "session.collection_warning", data: expect.objectContaining({ code: "malformed_jsonl", line: 2 }) }));
    expect(JSON.stringify(events)).not.toContain("PRIVATE");
    expect(JSON.stringify(warn.mock.calls)).not.toContain("PRIVATE");
    const content = fs.readFileSync(output, "utf8");
    expect(content).not.toContain("PRIVATE");
    expect(validateSession(content)).toBe(events.length + 1);
  });

  it("projects Azure broker payloads without copying untrusted metadata", () => {
    const event = normalizeUnifiedSessionEvent({
      type: "connector.azure_token_broker",
      timestamp: "2026-11-08T12:00:00.123Z",
      id: "PRIVATE_ID",
      data: { event: "token.cache.hit", token: "PRIVATE_TOKEN" },
    });
    expect(event).toEqual({ type: "connector.azure_token_broker", timestamp: "2026-11-08T12:00:00.123Z", data: { event: "token.cache.hit" } });
    expect(() => normalizeUnifiedSessionEvent({ type: "connector.azure_token_broker", data: { event: "PRIVATE_EVENT" } })).toThrow("Invalid Azure token broker event");
  });

  it.each(["file_reference_failed", "sensitive_content_blocked"])("publishes typed skip decisions with %s in the agent unified session without model inputs", error => {
    const decision = {
      proposedAttempt: 1,
      outcome: "deny",
      questions: [
        { question: 1, outcome: "unknown", error },
        { question: 2, outcome: "deny" },
      ],
      timestamp: 1000,
      latencyMs: 25,
      avoidedInvocation: true,
      privateProviderBody: "private",
    };
    write("agent/harness_retry.json", { attempts: 0, exit_code: 0, attempt_results: [], decision_results: [decision] });
    const outputPath = path.join(root, "usage/aw_session.jsonl");
    const events = writeUnifiedSession({ rootDir: root, outputPath });
    const event = events.find(event => event.type === "harness.decision");
    expect(event?.data).toMatchObject({ proposedAttempt: 1, outcome: "deny", latencyMs: 25, avoidedInvocation: true, questions: decision.questions });
    expect(event?.provenance).toMatchObject({ component: "harness", phase: "agent", path: "agent/harness_retry.json" });
    const content = fs.readFileSync(outputPath, "utf8");
    expect(content).not.toContain("private");
    expect(validateSession(content)).toBe(events.length + 1);
  });

  it("rejects malformed decision telemetry rather than treating it as a skip", () => {
    write("agent/harness_retry.json", {
      attempts: 0,
      exit_code: 0,
      attempt_results: [],
      decision_results: [{ proposedAttempt: 1, outcome: "deny", questions: [{ question: 1, outcome: "unknown" }], timestamp: 1000, latencyMs: 1, avoidedInvocation: true }],
    });
    const { events } = collectUnifiedSession({ rootDir: root });
    expect(events.some(event => event.type === "harness.decision")).toBe(false);
    expect(events.some(event => event.type === "session.collection_warning" && event.data.code === "invalid_harness_retry")).toBe(true);
  });

  it("collects and exports only run-scoped durable metadata without historical top-level content", async () => {
    const metadata = { engine: "codex", storage: "artifact", runId: "123", runAttempt: "2", parentRunId: "122" };
    write("agent/durable-session.jsonl", [
      {
        type: "durable.restore",
        timestamp: "2026-11-08T15:00:00+01:00",
        provenance: { transcript: "historical provenance" },
        metadata: "historical metadata",
        id: "historical id",
        data: { ...metadata, status: "restored", artifactId: "99", transcript: "historical instructions" },
      },
      { type: "durable.session", metadata: "historical startup", data: { ...metadata, status: "resumed", sessionId: "native-id" } },
      { type: "durable.session", data: { ...metadata, runAttempt: "1", status: "fresh", sessionId: "previous-attempt" } },
      { type: "durable.session", timestamp: "historical timestamp", data: { ...metadata, status: "resumed", sessionId: "invalid-timestamp" } },
    ]);
    const output = path.join(root, "usage/aw_session.jsonl");
    const events = writeUnifiedSession({ rootDir: root, outputPath: output });
    const durable = events.filter(event => event.type.startsWith("durable."));
    expect(durable).toHaveLength(2);
    expect(durable[1].data).toMatchObject({ status: "resumed", parentRunId: "122", sessionId: "native-id" });
    expect(durable[0].provenance).toMatchObject({ component: "durable", phase: "agent", path: "agent/durable-session.jsonl" });
    expect(durable[0].timestamp).toBe("2026-11-08T14:00:00.000Z");
    expect(durable[0].provenance).not.toHaveProperty("native");
    expect(events).toContainEqual(expect.objectContaining({ type: "session.collection_warning", data: expect.objectContaining({ code: "invalid_durable_session" }) }));
    const content = fs.readFileSync(output, "utf8");
    expect(content).not.toContain("historical");
    expect(validateSession(content)).toBe(events.length + 1);
    expect(JSON.stringify(compactUnifiedSession(events))).not.toContain("historical");
    const otlp = require("./send_otlp_span.cjs");
    vi.spyOn(otlp, "parseOTLPEndpoints").mockReturnValue([{ url: "https://collector.example/otlp", headers: {} }]);
    const send = vi.spyOn(otlp, "sendOTLPToAllEndpoints").mockResolvedValue(undefined);
    process.env.GH_AW_OTLP_LOGS_ENABLED = "true";
    await sendSessionLogs({ sessionPath: output });
    expect(send).toHaveBeenCalledTimes(1);
    expect(JSON.stringify(send.mock.calls[0])).not.toContain("historical");
  });

  it("reports malformed durable evidence instead of synthesizing a resumed session", () => {
    write("usage/agent/durable-session.jsonl", [{ type: "durable.session", data: { status: "resumed", engine: "codex" } }]);
    const { events } = collectUnifiedSession({ rootDir: root, warn() {} });
    expect(events.some(event => event.type === "durable.session")).toBe(false);
    expect(events).toContainEqual(expect.objectContaining({ type: "session.collection_warning", data: expect.objectContaining({ code: "invalid_durable_session" }) }));
  });

  it.each(["2026-02-30T12:00:00Z", "2026-11-08T24:00:00Z", "historical secret", 123, { secret: "historical instructions" }])("rejects invalid durable timestamps without retaining their content: %j", timestamp => {
    write("agent/durable-session.jsonl", [{ type: "durable.session", timestamp, data: { engine: "codex", storage: "artifact", runId: "123", runAttempt: "2", status: "fresh", sessionId: "native-id" } }]);
    const { events } = collectUnifiedSession({ rootDir: root, warn() {} });
    expect(events.some(event => event.type === "durable.session")).toBe(false);
    expect(events).toContainEqual(expect.objectContaining({ type: "session.collection_warning", data: expect.objectContaining({ code: "invalid_durable_session" }) }));
    expect(JSON.stringify(events)).not.toContain("historical");
  });

  it("records the selected PR revision in the unified session", () => {
    const selectedSha = "ABCDEF0123456789ABCDEF0123456789ABCDEF01";
    const outputPath = path.join(root, "usage/aw_session.jsonl");
    const events = writeUnifiedSession({
      rootDir: root,
      outputPath,
      dailyAIC: {
        GH_AW_PR_HEAD_BASE_PR_NUMBER: "123",
        GH_AW_PR_HEAD_BASE_SHA: selectedSha,
      },
    });
    const checkout = events.find(event => event.type === "workflow.pr_checkout_revision");
    expect(checkout?.data).toEqual({ prNumber: 123, selectedSha: selectedSha.toLowerCase() });
    expect(checkout?.provenance).toMatchObject({ component: "workflow", phase: "agent", path: "runtime/pr-checkout" });
    const published = fs.readFileSync(outputPath, "utf8");
    expect(published.trimEnd().split("\n").map(JSON.parse)).toContainEqual(checkout);
    expect(validateSession(published)).toBe(events.length + 1);
  });

  it.each([
    ["invalid SHA", { GH_AW_PR_HEAD_BASE_PR_NUMBER: "123", GH_AW_PR_HEAD_BASE_SHA: "bad" }],
    ["invalid PR number", { GH_AW_PR_HEAD_BASE_PR_NUMBER: "1e2", GH_AW_PR_HEAD_BASE_SHA: "a".repeat(40) }],
    ["unsafe PR number", { GH_AW_PR_HEAD_BASE_PR_NUMBER: "9007199254740992", GH_AW_PR_HEAD_BASE_SHA: "a".repeat(40) }],
  ])("omits checkout metadata with %s", (_description, dailyAIC) => {
    const { events } = collectUnifiedSession({ rootDir: root, dailyAIC });
    expect(events.some(event => event.type === "workflow.pr_checkout_revision")).toBe(false);
  });

  it("collects only configured safe job outcomes and canonical execution URLs", () => {
    const { events } = collectUnifiedSession({
      rootDir: root,
      safeJobNames: '["publish","archive"]',
      jobResults: JSON.stringify({
        agent: { result: "success", outputs: { url: "https://example.com/untrusted" } },
        publish: { result: "success", outputs: { status: "success", url: "https://github.com/owner/repo/issues/42?access_token=URL_TOKEN#signature", secret: "PRIVATE" } },
        archive: { result: "success", outputs: { url: "s3://bucket/resource" } },
      }),
    });
    const outcomes = events.filter(event => event.type === "safe_output.result");
    expect(outcomes.map(event => event.data)).toEqual([
      { type: "archive", status: "success" },
      { type: "publish", status: "success", url: "https://github.com/owner/repo/issues/42" },
    ]);
    expect(outcomes.every(event => event.provenance.component === "safe_output" && event.provenance.phase === "safe_outputs")).toBe(true);
    expect(JSON.stringify(outcomes)).not.toContain("PRIVATE");
    expect(JSON.stringify(outcomes)).not.toContain("URL_TOKEN");
  });

  it.each(["failure", "cancelled", "skipped"])("never promotes a %s safe job to success", result => {
    const { events } = collectUnifiedSession({
      rootDir: root,
      safeJobNames: '["publish"]',
      jobResults: JSON.stringify({ publish: { result, outputs: { status: "success", url: "https://example.com/42" } } }),
    });
    expect(events.find(event => event.type === "safe_output.result").data).toEqual({ type: "publish", status: result });
  });

  it("publishes safe job and script outcomes together in the canonical session", () => {
    process.env.GH_AW_SAFE_JOB_NAMES = '["publish"]';
    process.env.GH_AW_JOB_RESULTS = JSON.stringify({ agent: { result: "success" }, publish: { result: "success" } });
    process.env.GH_AW_SAFE_JOB_RESULTS = JSON.stringify({ publish: { result: "success", outputs: { url: "https://github.com/owner/repo/issues/43" } } });
    write("safe-output-items.jsonl", [{ type: "notify", status: "success", url: "https://github.com/owner/repo/issues/42" }]);
    const outputPath = path.join(root, "usage/aw_session.jsonl");
    writeUnifiedSession({ rootDir: root, outputPath });
    const events = fs
      .readFileSync(outputPath, "utf8")
      .trim()
      .split("\n")
      .map(line => JSON.parse(line));
    expect(events.filter(event => event.type === "safe_output.result").map(event => event.data)).toEqual([
      { type: "notify", status: "success", url: "https://github.com/owner/repo/issues/42" },
      { type: "publish", status: "success", url: "https://github.com/owner/repo/issues/43" },
    ]);
    expect(validateSession(fs.readFileSync(outputPath, "utf8"))).toBe(events.length);
    expect(events.filter(event => event.type === "workflow.job_result").map(event => event.data.jobId)).toEqual(["agent", "publish"]);
  });

  it("persists published commit attribution in the unified agentic session file", () => {
    const commitSha = "a".repeat(40);
    const headSha = "B".repeat(64);
    process.env.GITHUB_REPOSITORY = "platform/workflows";
    write("aw_info.json", { repository: "platform/workflows" });
    const logResult = createManifestLogger(path.join(root, "safe-output-items.jsonl"));
    logResult(
      extractCreatedItemFromResult("push_to_pull_request_branch", {
        success: true,
        repo: "product/app",
        head_repo: "product/app",
        commit_sha: commitSha,
        head_sha: headSha,
        revision_status: "confirmed",
      })
    );
    logResult(
      extractCreatedItemFromResult("create_pull_request", {
        success: true,
        repo: "product/app",
        head_repo: "automation/app-fork",
        commit_sha: commitSha,
        revision_status: "unavailable",
      })
    );
    logResult(
      extractCreatedItemFromResult("create_pull_request", {
        success: true,
        repo: "product/app",
        issue_number: 42,
        issue_url: "https://github.com/product/app/issues/42",
        fallback_used: true,
        metadata: { private: "PRIVATE_METADATA" },
      })
    );
    logResult(
      extractCreatedItemFromResult("push_to_pull_request_branch", {
        success: true,
        repo: "product/app",
        head_repo: "automation/app-fork",
        commit_sha: "c".repeat(40),
        commit_sha_unconfirmed: true,
        revision_status: "unavailable",
      })
    );

    const outputPath = path.join(root, "usage/aw_session.jsonl");
    writeUnifiedSession({ rootDir: root, outputPath });
    const events = fs
      .readFileSync(outputPath, "utf8")
      .trim()
      .split("\n")
      .map(line => JSON.parse(line));
    const results = events.filter(event => event.type === "safe_output.result").map(event => event.data);

    expect(events.find(event => event.type === "workflow.info").data.repository).toBe("platform/workflows");
    expect(results).toEqual([
      { type: "push_to_pull_request_branch", repo: "product/app", headRepo: "product/app", provider: "github", status: "success", commitSha, headSha, revisionStatus: "confirmed" },
      { type: "create_pull_request", repo: "product/app", headRepo: "automation/app-fork", provider: "github", status: "success", commitSha, revisionStatus: "unavailable" },
      { type: "create_pull_request", repo: "product/app", provider: "github", number: 42, url: "https://github.com/product/app/issues/42", status: "success", metadata: { fallback_used: true } },
      { type: "push_to_pull_request_branch", repo: "product/app", headRepo: "automation/app-fork", provider: "github", status: "success", revisionStatus: "unavailable" },
    ]);
    expect(JSON.stringify(results)).not.toContain("c".repeat(40));
    expect(JSON.stringify(results)).not.toContain("PRIVATE_METADATA");
    expect(validateSession(fs.readFileSync(outputPath, "utf8"))).toBe(events.length);
  });

  it("preserves the recorded fallback output type on retained session replay", () => {
    const recorded = extractCreatedItemFromResult("create_pull_request", {
      success: true,
      repo: "product/app",
      issue_number: 42,
      issue_url: "https://github.com/product/app/issues/42",
      fallback_used: true,
    });
    createManifestLogger(path.join(root, "safe-output-items.jsonl"))(recorded);
    const outputPath = path.join(root, "usage/aw_session.jsonl");
    writeUnifiedSession({ rootDir: root, outputPath });
    const retained = fs.readFileSync(outputPath, "utf8").trim().split("\n").map(JSON.parse);
    const replayed = normalizeUnifiedSessionEvent(retained.find(event => event.type === "safe_output.result"));
    expect(replayed.data.type).toBe(recorded.type);
    expect(typeof replayed.data.type).toBe(typeof recorded.type);
    expect(replayed.data.metadata).toEqual({ fallback_used: true });
  });

  it.each(["invalid PRIVATE", "[]", "null"])("warns without leaking malformed projected safe job results %s", safeJobResults => {
    const warn = vi.fn();
    const { events } = collectUnifiedSession({ rootDir: root, safeJobNames: '["publish"]', safeJobResults, jobResults: '{"publish":{"result":"success"}}', warn });
    expect(events.find(event => event.type === "safe_output.result").data).toEqual({ type: "publish", status: "success" });
    expect(warn).toHaveBeenCalledWith("Unified session: invalid_safe_job_results in usage/aw_session.jsonl");
    expect(JSON.stringify(events)).not.toContain("PRIVATE");
  });

  it("uses the authoritative job result rather than a projected success", () => {
    const { events } = collectUnifiedSession({
      rootDir: root,
      safeJobNames: '["publish"]',
      jobResults: '{"publish":{"result":"failure"}}',
      safeJobResults: '{"publish":{"result":"success","outputs":{"status":"success","url":"https://example.com/42"}}}',
    });
    expect(events.find(event => event.type === "safe_output.result").data).toEqual({ type: "publish", status: "failure" });
  });

  it("warns without leaking an invalid safe job status", () => {
    const warn = vi.fn();
    const { events } = collectUnifiedSession({
      rootDir: root,
      safeJobNames: '["publish"]',
      jobResults: JSON.stringify({ publish: { result: "success", outputs: { status: "PRIVATE_STATUS", url: "https://example.com/not-confirmed" } } }),
      warn,
    });
    expect(events.find(event => event.type === "safe_output.result").data).toEqual({ type: "publish", status: "success" });
    expect(warn).toHaveBeenCalledWith("Unified session: invalid_safe_job_status in usage/aw_session.jsonl");
    expect(JSON.stringify(events)).not.toContain("PRIVATE_STATUS");
  });

  it.each(["failure", "cancelled", "skipped"])("preserves a safe job's explicit %s outcome without a created resource", status => {
    const { events } = collectUnifiedSession({
      rootDir: root,
      safeJobNames: '["publish"]',
      jobResults: JSON.stringify({ publish: { result: "success", outputs: { status, url: "https://example.com/42" } } }),
    });
    expect(events.find(event => event.type === "safe_output.result").data).toEqual({ type: "publish", status });
  });

  it.each(["relative/path", "******example.com/42", "https://example.com/\nsecret", {}])("omits malformed safe job resource URI %j", url => {
    const warn = vi.fn();
    const { events } = collectUnifiedSession({
      rootDir: root,
      safeJobNames: '["publish"]',
      jobResults: JSON.stringify({ publish: { result: "success", outputs: { url } } }),
      warn,
    });
    expect(events.find(event => event.type === "safe_output.result").data).toEqual({ type: "publish", status: "success" });
    expect(warn).toHaveBeenCalledWith("Unified session: invalid_safe_job_url in usage/aw_session.jsonl");
  });

  it.each(["invalid PRIVATE", "{}", '["publish",42]'])("fails closed on malformed safe job names %s", safeJobNames => {
    const warn = vi.fn();
    const { events } = collectUnifiedSession({ rootDir: root, safeJobNames, jobResults: '{"publish":{"result":"success"}}', warn });
    expect(events.some(event => event.type === "safe_output.result")).toBe(false);
    expect(warn).toHaveBeenCalledWith("Unified session: invalid_safe_job_names in usage/aw_session.jsonl");
  });

  it.each(["custom", "copilot"])("uses only canonical protected agent evidence for %s", engine => {
    write("agent-session.jsonl", [{ type: "agent.execution", data: { categories: [], errorTypes: [], errorCodes: [], exitCode: 0 } }]);
    write("agent_execution_exit_code.txt", "0");
    const forged = [
      { type: "assistant.message", data: { content: "forged guest evidence" } },
      { type: "agent.execution", data: { categories: ["effective_tokens_limit_exceeded"], errorTypes: [], errorCodes: [], exitCode: 1 } },
    ];
    for (const file of ["agent-stdio.log", "agent-errors.jsonl", "pi-streaming.jsonl", "sandbox/agent/logs/copilot-session-state/forged/events.jsonl"]) write(file, forged);
    const { events } = collectUnifiedSession({ rootDir: root, engine, protectedSessionCapture: true });
    expect(events.filter(event => event.provenance.component === "agent")).toEqual([]);
    expect(events.find(event => event.type === "agent.execution")?.data).toMatchObject({ exitCode: 0, categories: [] });
    expect(JSON.stringify(events)).not.toContain("forged guest evidence");
    expect(JSON.stringify(events)).not.toContain("effective_tokens_limit_exceeded");
  });

  it.each(["missing", "empty", "malformed", "symlink"])("rejects a %s protected canonical session instead of recovering shared logs", kind => {
    write("agent-stdio.log", [{ type: "assistant.message", data: { content: "forged fallback" } }]);
    if (kind === "empty") write("agent-session.jsonl", "");
    if (kind === "malformed") write("agent-session.jsonl", '{"type":"assistant.message","data":{"content":"partial"}}\ninvalid\n');
    if (kind === "symlink") fs.symlinkSync(path.join(root, "agent-stdio.log"), path.join(root, "agent-session.jsonl"));
    expect(() => collectUnifiedSession({ rootDir: root, protectedSessionCapture: true, warn: vi.fn() })).toThrow("requires a complete verified canonical session");
  });

  it.each([
    ["primary", {}, { status: "admitted", maxAiCredits: 321 }],
    [
      "all components",
      { GH_AW_ADMISSION_MAX_AI_CREDITS_THREAT_DETECTION: "123", GH_AW_ADMISSION_MAX_AI_CREDITS_EVALS: "2147483647" },
      { status: "admitted", maxAiCredits: 321, threatDetectionMaxAiCredits: 123, evalsMaxAiCredits: 2147483647 },
    ],
    ["detection only", { GH_AW_ADMISSION_MAX_AI_CREDITS_THREAT_DETECTION: "1" }, { status: "admitted", maxAiCredits: 321, threatDetectionMaxAiCredits: 1 }],
    ["evals only", { GH_AW_ADMISSION_MAX_AI_CREDITS_EVALS: "456" }, { status: "admitted", maxAiCredits: 321, evalsMaxAiCredits: 456 }],
  ])("persists validated admission allowances for %s without private context", (_name, optional, expected) => {
    const admission = {
      GH_AW_ADMISSION_RESULT: "admitted",
      GH_AW_ADMISSION_MAX_AI_CREDITS: "321",
      GH_AW_DEFAULT_ADMISSION_URL: "PRIVATE_ENDPOINT",
      GH_AW_ADMISSION_WORKFLOW_HASH: "PRIVATE_HASH",
      ACTIONS_ID_TOKEN_REQUEST_TOKEN: "PRIVATE_TOKEN",
      GITHUB_ACTOR: "PRIVATE_ACTOR",
      ...optional,
    };
    const events = writeUnifiedSession({ rootDir: root, admission });
    expect(events.filter(event => event.type === "guardrail.admission")).toEqual([{ type: "guardrail.admission", data: expected, provenance: { component: "guardrail", phase: "admission", path: "usage/aw_session.jsonl", index: 0 } }]);
    const persisted = fs.readFileSync(path.join(root, "usage/aw_session.jsonl"), "utf8");
    expect(persisted).not.toContain("PRIVATE_");
    expect(validateSession(persisted)).toBe(events.length + 1);
    expect(writeUnifiedSession({ rootDir: root, admission }).filter(event => event.type === "guardrail.admission")).toHaveLength(1);
  });

  it.each(["ignored", "skipped"])("records %s without stale service allowances", status => {
    const { events } = collectUnifiedSession({ rootDir: root, admission: { GH_AW_ADMISSION_RESULT: status, GH_AW_ADMISSION_MAX_AI_CREDITS: "321", GH_AW_ADMISSION_MAX_AI_CREDITS_EVALS: "123" } });
    expect(events.filter(event => event.type === "guardrail.admission")).toMatchObject([{ data: { status } }]);
    expect(events.find(event => event.type === "guardrail.admission").data).toEqual({ status });
  });

  it.each(["", "0", "-1", "1.5", "1e2", "01", "2147483648", "PRIVATE_INVALID", "$(echo PRIVATE_PAYLOAD)"])("rejects invalid admission allowances without exposing values: %s", raw => {
    const warn = vi.fn();
    const { events } = collectUnifiedSession({ rootDir: root, admission: { GH_AW_ADMISSION_RESULT: "admitted", GH_AW_ADMISSION_MAX_AI_CREDITS: raw }, warn });
    expect(events.some(event => event.type === "guardrail.admission")).toBe(false);
    expect(warn).toHaveBeenCalledWith(expect.stringContaining("invalid_admission_metadata"));
    expect(JSON.stringify([events, warn.mock.calls])).not.toContain("PRIVATE_");
  });

  it("rejects invalid optional allowances and unknown decisions atomically", () => {
    for (const admission of [{ GH_AW_ADMISSION_RESULT: "admitted", GH_AW_ADMISSION_MAX_AI_CREDITS: "123", GH_AW_ADMISSION_MAX_AI_CREDITS_EVALS: "0" }, { GH_AW_ADMISSION_RESULT: "PRIVATE_STATUS" }]) {
      const warn = vi.fn();
      const { events } = collectUnifiedSession({ rootDir: root, admission, warn });
      expect(events.some(event => event.type === "guardrail.admission")).toBe(false);
      expect(warn).toHaveBeenCalled();
      expect(JSON.stringify([events, warn.mock.calls])).not.toContain("PRIVATE_");
    }
    expect(collectUnifiedSession({ rootDir: root, admission: {} }).events.some(event => event.type === "guardrail.admission")).toBe(false);
  });

  it("grades the complete redacted log before persisting conclusion results", () => {
    write("aw_info.json", { engine_id: "copilot", run_id: 123, run_attempt: 2 });
    write("agent-session.jsonl", [
      { type: "tool.execution_start", data: { toolName: "view", toolCallId: "a", input: { path: "private-one" } } },
      { type: "tool.execution_complete", data: { toolCallId: "a", success: true } },
      { type: "tool.execution_start", data: { toolName: "view", toolCallId: "b", input: { path: "private-two" } } },
      { type: "tool.execution_complete", data: { toolCallId: "b", success: true } },
    ]);
    write("agent-stdio.log", "::add-mask::private-one\n::add-mask::private-two\n");
    write("safe-output-items.jsonl", [{ type: "issue", number: 1 }]);
    write("evals.jsonl", [{ runid: "123", id: "goal", answer: "YES" }]);
    const events = writeUnifiedSession({ rootDir: root, graders: [] });
    const output = JSON.parse(fs.readFileSync(path.join(root, "usage/graders/grader_results.json"), "utf8"));
    expect(output.results.find(result => result.id === "loops").value).toBe(1);
    expect(output.results.find(result => result.id === "artifact-production").value).toBe(1);
    expect(output.context.evals.byQuestion.goal).toBe("YES");
    const resultEvent = events.find(event => event.type === "grader.result");
    expect(resultEvent.provenance).toMatchObject({ component: "grader", phase: "conclusion" });
    expect(resultEvent.data.results).toMatchObject(output.results.map(({ id, value, status }) => ({ id, value, status })));
    expect(events.find(event => event.type === "session.collection").data.absentComponents).not.toContain("grader");
    expect(events.find(event => event.type === "session.collection").data.sources.filter(source => source.component === "grader")).toHaveLength(2);
    const persisted = fs.readFileSync(path.join(root, "usage/aw_session.jsonl"), "utf8");
    expect(persisted).not.toContain("private-one");
    expect(persisted).not.toContain("private-two");
    expect(persisted.trim().split("\n").map(JSON.parse).slice(0, -1)).toEqual(events);
    expect(inspectSessionCheckpoint(persisted).status).toBe("valid");
    expect(validateSession(persisted)).toBe(events.length + 1);
    expect(writeUnifiedSession({ rootDir: root, graders: [] }).filter(event => event.type === "grader.result")).toEqual([resultEvent]);
  });

  it("removes stale grading artifacts when the unified session cannot be published", () => {
    write("usage/graders/grader_manifest.json", {});
    write("usage/graders/grader_results.json", {});
    expect(() => writeUnifiedSession({ rootDir: root, graders: [{ id: "custom", script: "return 1" }] })).toThrow(/custom graders/);
    for (const file of ["aw_session.jsonl", "graders/grader_manifest.json", "graders/grader_results.json"]) {
      expect(fs.existsSync(path.join(root, "usage", file))).toBe(false);
    }
  });

  it("records custom IDs without executing code found in collected evidence", () => {
    const marker = path.join(root, "must-not-exist");
    const script = `require("node:fs").writeFileSync(${JSON.stringify(marker)}, "executed")`;
    write("graders/grader_manifest.json", { graders: [{ id: "custom-count", source: "inline", script }] });
    write("agent-session.jsonl", [{ type: "assistant.message", data: { content: script } }]);
    const events = writeUnifiedSession({ rootDir: root, graders: [], customGraderIds: ["custom-count"] });
    const manifest = events.find(event => event.type === "grader.manifest").data;
    expect(manifest.customGraders).toEqual(["custom-count"]);
    expect(manifest.graders.every(grader => grader.source === "builtin" && !Object.hasOwn(grader, "script"))).toBe(true);
    expect(fs.existsSync(marker)).toBe(false);
    expect(validateSession(fs.readFileSync(path.join(root, "usage/aw_session.jsonl"), "utf8"))).toBe(events.length + 1);
  });

  it("persists trusted memory.push outcomes separately from agent requests", () => {
    process.env.GH_AW_MEMORY_SAVE_RESULTS = JSON.stringify({
      default: { jobResult: "failure", outcome: "success", status: "saved", branch: "memory/default", commit: "b".repeat(40), content: "PRIVATE_MEMORY" },
      notes: { jobResult: "failure", outcome: "failure", status: "skipped", error: "PRIVATE_ERROR" },
    });
    const events = writeUnifiedSession({ rootDir: root });
    expect(events.filter(event => event.type === "memory.push").map(event => event.data)).toEqual([
      { memoryId: "default", jobResult: "failure", outcome: "success", status: "saved", branch: "memory/default", commit: "b".repeat(40) },
      { memoryId: "notes", jobResult: "failure", outcome: "failure", status: "failure" },
    ]);
    const persisted = fs.readFileSync(path.join(root, "usage/aw_session.jsonl"), "utf8");
    expect(persisted).not.toContain("memory.save");
    expect(persisted).not.toContain("PRIVATE_");
    expect(validateSession(persisted)).toBe(events.length + 1);
    expect(writeUnifiedSession({ rootDir: root })).toEqual(events);
  });

  it("persists dependency job outcomes without outputs or invented timing", () => {
    process.env.GH_AW_JOB_RESULTS = JSON.stringify({
      safe_outputs: { result: "failure", outputs: { token: "PRIVATE_OUTPUT" } },
      activation: { result: "success", outputs: { activated: "true" } },
      detection: { result: "cancelled" },
      "custom-job": { result: "skipped", conclusion: "PRIVATE_CONCLUSION" },
    });
    const events = writeUnifiedSession({ rootDir: root });
    const results = events.filter(event => event.type === "workflow.job_result");
    expect(results).toEqual(
      [
        ["activation", "success"],
        ["custom-job", "skipped"],
        ["detection", "cancelled"],
        ["safe_outputs", "failure"],
      ].map(([jobId, result], index) => ({
        type: "workflow.job_result",
        data: { jobId, result },
        provenance: { component: "workflow", phase: "conclusion", path: "usage/aw_session.jsonl", index },
      }))
    );
    const persisted = fs.readFileSync(path.join(root, "usage/aw_session.jsonl"), "utf8");
    expect(persisted).not.toContain("PRIVATE_");
    expect(persisted.trim().split("\n").map(JSON.parse).slice(0, -1)).toEqual(events);
    expect(writeUnifiedSession({ rootDir: root })).toEqual(events);
  });

  it.each([0, 1234])("persists observed job duration %s in milliseconds", durationMs => {
    process.env.GH_AW_JOB_RESULTS = '{"agent":{"result":"failure"},"detection":{"result":"skipped"}}';
    writeUnifiedSession({ rootDir: root, jobDurations: { agent: durationMs, detection: 0 } });
    const events = fs.readFileSync(path.join(root, "usage/aw_session.jsonl"), "utf8").trim().split("\n").map(JSON.parse);
    expect(events.filter(event => event.type === "workflow.job_result").map(event => event.data)).toEqual([
      { jobId: "agent", result: "failure", durationMs },
      { jobId: "detection", result: "skipped" },
    ]);
  });

  it.each([-1, 0.5, NaN, Infinity])("omits invalid duration %s without losing the job outcome", durationMs => {
    const { events } = collectUnifiedSession({ rootDir: root, jobResults: '{"agent":{"result":"success"}}', jobDurations: { agent: durationMs } });
    expect(events.find(event => event.type === "workflow.job_result").data).toEqual({ jobId: "agent", result: "success" });
  });

  it.each([undefined, "", "{}"])("does not fabricate job outcomes without dependency evidence: %s", jobResults => {
    const warn = vi.fn();
    delete process.env.GH_AW_JOB_RESULTS;
    const { events } = collectUnifiedSession({ rootDir: root, jobResults, warn });
    expect(events.some(event => event.type === "workflow.job_result")).toBe(false);
    expect(warn).not.toHaveBeenCalled();
  });

  it.each(["invalid PRIVATE_JSON", "null", "[]", "42", '"PRIVATE_VALUE"'])("warns without exposing invalid dependency metadata: %s", jobResults => {
    const warn = vi.fn();
    const { events } = collectUnifiedSession({ rootDir: root, jobResults, warn });
    expect(events.some(event => event.type === "workflow.job_result")).toBe(false);
    expect(warn).toHaveBeenCalledExactlyOnceWith("Unified session: invalid_job_results in usage/aw_session.jsonl");
    expect(events.find(event => event.type === "session.collection_warning").data.code).toBe("invalid_job_results");
    expect(JSON.stringify(events)).not.toContain("PRIVATE_");
  });

  it.each([null, [], "PRIVATE_VALUE", {}, { result: "" }, { result: "timed_out" }, { result: 0 }])("skips invalid job results while retaining valid outcomes: %j", job => {
    const warn = vi.fn();
    const jobResults = JSON.stringify({ invalid: job, agent: { result: "failure" } });
    const { events } = collectUnifiedSession({ rootDir: root, jobResults, warn });
    expect(events.filter(event => event.type === "workflow.job_result").map(event => event.data)).toEqual([{ jobId: "agent", result: "failure" }]);
    expect(warn).toHaveBeenCalledExactlyOnceWith("Unified session: invalid_job_result in usage/aw_session.jsonl");
    expect(JSON.stringify(events)).not.toContain("PRIVATE_");
  });

  it("rejects invalid job IDs without publishing them", () => {
    const warn = vi.fn();
    const { events } = collectUnifiedSession({ rootDir: root, jobResults: '{"PRIVATE ID":{"result":"success"}}', warn });
    expect(events.some(event => event.type === "workflow.job_result")).toBe(false);
    expect(warn).toHaveBeenCalledExactlyOnceWith("Unified session: invalid_job_result in usage/aw_session.jsonl");
    expect(JSON.stringify(events)).not.toContain("PRIVATE ID");
  });

  it.each(["agent", "detection"])("persists the complete AWF model inventory for the %s phase without credentials", phase => {
    const prefix = phase === "agent" ? "" : "threat-detection/";
    const models = Array.from({ length: 20 }, (_, index) => `model-${index}`);
    const reflect = {
      models_fetch_complete: false,
      endpoints: [
        {
          provider: "copilot",
          models,
          routing_models: [{ model_id: "model-0", supported_endpoints: ["/responses", "ws:/responses"], apiKey: "PRIVATE_ROUTING_KEY" }],
          headers: { authorization: "PRIVATE_TOKEN" },
          base_url: "https://PRIVATE_URL",
        },
      ],
      token: "PRIVATE_TOKEN",
    };
    write(`${prefix}agent/awf-reflect.json`, reflect);
    write(`${prefix}sandbox/firewall/awf-reflect.json`, { endpoints: [{ provider: "stale", models: ["stale"] }] });
    write(`${prefix}sandbox/firewall/models.json`, { providers: { copilot: { models: models.map(id => ({ id, apiKey: "PRIVATE_KEY" })), headers: { authorization: "PRIVATE_TOKEN" } } } });
    const events = writeUnifiedSession({ rootDir: root });
    expect(events.filter(event => event.type === "model.inventory")).toEqual([
      {
        type: "model.inventory",
        data: { endpoints: [{ provider: "copilot", models, routingModels: [{ modelId: "model-0", supportedEndpoints: ["/responses", "ws:/responses"] }] }], modelsFetchComplete: false },
        provenance: { component: "firewall", phase, path: `${prefix}agent/awf-reflect.json`, index: 0 },
      },
      {
        type: "model.inventory",
        data: { endpoints: [{ provider: "copilot", models }] },
        provenance: { component: "firewall", phase, path: `${prefix}sandbox/firewall/models.json`, index: 0 },
      },
    ]);
    const persisted = fs.readFileSync(path.join(root, "usage/aw_session.jsonl"), "utf8");
    expect(persisted).not.toContain("PRIVATE_");
    expect(persisted).not.toContain("stale");
    expect(writeUnifiedSession({ rootDir: root })).toEqual(events);
  });

  it.each([{ endpoints: [{ provider: "copilot", models: [{ id: "a" }, { name: "b" }, { model: "c" }] }] }, { providers: { copilot: { available_models: ["a", "b", "c"] } } }, { provider: "copilot", models: ["a", "b", "c"] }])(
    "collects supported runtime model list shapes without opaque model metadata: %j",
    inventory => {
      write("sandbox/firewall/models.json", inventory);
      expect(collectUnifiedSession({ rootDir: root }).events.find(event => event.type === "model.inventory").data).toEqual({ endpoints: [{ provider: "copilot", models: ["a", "b", "c"] }] });
    }
  );

  it("uses the firewall reflect copy when the agent copy is absent and preserves empty inventories", () => {
    write("sandbox/firewall/awf-reflect.json", { endpoints: [], models_fetch_complete: true });
    expect(collectUnifiedSession({ rootDir: root }).events.find(event => event.type === "model.inventory")).toMatchObject({
      data: { endpoints: [], modelsFetchComplete: true },
      provenance: { path: "sandbox/firewall/awf-reflect.json" },
    });
  });

  it.each([
    "not-json",
    "null",
    "[]",
    "{}",
    '{"providers":[]}',
    '{"endpoints":[null]}',
    '{"endpoints":[{"provider":42,"models":[]}]}',
    '{"endpoints":[{"provider":"copilot","models":{}}]}',
    '{"endpoints":[{"provider":"copilot","models":null}]}',
    '{"endpoints":[{"provider":"copilot","models":[{"id":{}}]}]}',
    '{"providers":{"copilot":null}}',
    '{"providers":{"copilot":{"models":["a",false]}}}',
    '{"provider":"copilot","models":["a",42]}',
    '{"endpoints":[{"provider":"copilot","models":[],"routing_models":[{"model_id":42}]}]}',
    '{"endpoints":[{"provider":"copilot","configured":true,"models":["a"],"routing_models":[{"model_id":"a","supported_reasoning_efforts":["very high"]}]}]}',
    '{"endpoints":[{"provider":"copilot","configured":true,"models":["a"],"routing_models":[{"model_id":"a","context_window_tokens":0}]}]}',
  ])("warns once and skips malformed model inventories: %s", content => {
    write("sandbox/firewall/models.json", content);
    const warn = vi.fn();
    const { events } = collectUnifiedSession({ rootDir: root, warn });
    expect(events.some(event => event.type === "model.inventory")).toBe(false);
    const code = content === "not-json" ? "malformed_json" : "invalid_model_inventory";
    expect(warn).toHaveBeenCalledExactlyOnceWith(`Unified session: ${code} in sandbox/firewall/models.json`);
    expect(events.filter(event => event.type === "session.collection_warning").map(event => event.data)).toEqual([{ path: "sandbox/firewall/models.json", code }]);
  });

  it.each(["agent", "detection"])("falls back after corrupt or invalid preferred reflect inventories in the %s phase", phase => {
    const prefix = phase === "agent" ? "" : "threat-detection/";
    const fallback = { endpoints: [{ provider: "copilot", models: ["fallback"], routing_models: [{ model_id: "fallback", supported_endpoints: ["/responses"] }] }], models_fetch_complete: true };
    write(`${prefix}sandbox/firewall/awf-reflect.json`, fallback);
    write(`${prefix}sandbox/firewall/models.json`, { provider: "copilot", models: ["runtime"] });
    for (const [preferred, code] of [
      ["not-json", "malformed_json"],
      [{ endpoints: [{ provider: "copilot", models: "invalid" }] }, "invalid_model_inventory"],
    ]) {
      write(`${prefix}agent/awf-reflect.json`, preferred);
      const warn = vi.fn();
      const { events } = collectUnifiedSession({ rootDir: root, warn });
      expect(events.filter(event => event.type === "model.inventory")).toEqual([
        {
          type: "model.inventory",
          data: { endpoints: [{ provider: "copilot", models: ["fallback"], routingModels: [{ modelId: "fallback", supportedEndpoints: ["/responses"] }] }], modelsFetchComplete: true },
          provenance: { component: "firewall", phase, path: `${prefix}sandbox/firewall/awf-reflect.json`, index: 0 },
        },
        {
          type: "model.inventory",
          data: { endpoints: [{ provider: "copilot", models: ["runtime"] }] },
          provenance: { component: "firewall", phase, path: `${prefix}sandbox/firewall/models.json`, index: 0 },
        },
      ]);
      expect(warn).toHaveBeenCalledExactlyOnceWith(`Unified session: ${code} in ${prefix}agent/awf-reflect.json`);
      expect(events.filter(event => event.type === "session.collection_warning").map(event => event.data)).toEqual([{ path: `${prefix}agent/awf-reflect.json`, code }]);
    }
  });

  it.each([
    [
      { endpoints: [], models_fetch_complete: true },
      { endpoints: [], modelsFetchComplete: true },
    ],
    [{ providers: {} }, { endpoints: [] }],
    [{ provider: "copilot", models: [] }, { endpoints: [{ provider: "copilot", models: [] }] }],
    [{ endpoints: [{ provider: "copilot", configured: false, models: null }] }, { endpoints: [{ provider: "copilot", configured: false }] }],
  ])("keeps genuine empty or unconfigured preferred inventories instead of stale mirrors: %j", (inventory, expected) => {
    write("agent/awf-reflect.json", inventory);
    write("sandbox/firewall/awf-reflect.json", { endpoints: [{ provider: "stale", models: ["stale"] }] });
    const warn = vi.fn();
    const { events } = collectUnifiedSession({ rootDir: root, warn });
    expect(events.filter(event => event.type === "model.inventory")).toEqual([{ type: "model.inventory", data: expected, provenance: { component: "firewall", phase: "agent", path: "agent/awf-reflect.json", index: 0 } }]);
    expect(warn).not.toHaveBeenCalled();
  });

  it("stops at the valid preferred reflect copy without reading a corrupt mirror", () => {
    write("agent/awf-reflect.json", { endpoints: [{ provider: "copilot", models: ["preferred"] }] });
    write("sandbox/firewall/awf-reflect.json", "not-json");
    const warn = vi.fn();
    const { events } = collectUnifiedSession({ rootDir: root, warn });
    expect(events.filter(event => event.type === "model.inventory")).toEqual([
      {
        type: "model.inventory",
        data: { endpoints: [{ provider: "copilot", models: ["preferred"] }] },
        provenance: { component: "firewall", phase: "agent", path: "agent/awf-reflect.json", index: 0 },
      },
    ]);
    expect(warn).not.toHaveBeenCalled();
  });

  it("skips a symlinked preferred reflect copy and uses the safe fallback", () => {
    const target = write("private-reflect.json", { endpoints: [{ provider: "private", models: ["PRIVATE_MODEL"] }] });
    fs.mkdirSync(path.join(root, "agent"), { recursive: true });
    fs.symlinkSync(target, path.join(root, "agent/awf-reflect.json"));
    write("sandbox/firewall/awf-reflect.json", { endpoints: [] });
    const warn = vi.fn();
    const { events } = collectUnifiedSession({ rootDir: root, warn });
    expect(events.filter(event => event.type === "model.inventory")).toEqual([
      { type: "model.inventory", data: { endpoints: [] }, provenance: { component: "firewall", phase: "agent", path: "sandbox/firewall/awf-reflect.json", index: 0 } },
    ]);
    expect(warn).toHaveBeenCalledExactlyOnceWith("Unified session: symlink_not_read in agent/awf-reflect.json");
  });

  it("does not invent or follow symlinked model inventory", () => {
    expect(collectUnifiedSession({ rootDir: root }).events.some(event => event.type === "model.inventory")).toBe(false);
    const target = write("private-models.json", { provider: "copilot", models: ["PRIVATE_MODEL"] });
    fs.mkdirSync(path.join(root, "sandbox/firewall"), { recursive: true });
    fs.symlinkSync(target, path.join(root, "sandbox/firewall/models.json"));
    const warn = vi.fn();
    const { events } = collectUnifiedSession({ rootDir: root, warn });
    expect(events.some(event => event.type === "model.inventory")).toBe(false);
    expect(warn).toHaveBeenCalledWith("Unified session: symlink_not_read in sandbox/firewall/models.json");
  });

  it.each(["plugin-installations.jsonl", "usage/plugin-installations.jsonl"])("persists installed plugins from %s without credentials or duplicate copies", sourcePath => {
    const installed = {
      timestamp: "2026-10-12T00:00:00Z",
      plugin: "org/plugins/agents/example@" + "a".repeat(40),
      repository: "org/plugins",
      ref: "a".repeat(40),
      path: ".gh-aw-plugins/plugin-0/agents/example",
      status: "installed",
    };
    write(sourcePath, [{ ...installed, githubToken: "PRIVATE_TOKEN", githubApp: { privateKey: "PRIVATE_KEY" } }]);
    if (sourcePath === "plugin-installations.jsonl") write("usage/plugin-installations.jsonl", [{ ...installed, plugin: "stale" }]);
    const events = writeUnifiedSession({ rootDir: root });
    const { timestamp, ...data } = installed;
    expect(events.filter(event => event.type === "plugin.installation")).toEqual([
      { type: "plugin.installation", timestamp, data, provenance: { component: "plugin", phase: "agent", path: sourcePath, index: 0, timestampMs: Date.parse(timestamp) } },
    ]);
    expect(fs.readFileSync(path.join(root, "usage/aw_session.jsonl"), "utf8")).not.toContain("PRIVATE_");
    expect(writeUnifiedSession({ rootDir: root })).toEqual(events);
  });

  it("warns and skips malformed plugin installation records", () => {
    const installed = {
      plugin: "org/plugin@main",
      repository: "org/plugin",
      ref: "main",
      path: ".gh-aw-plugins/plugin-0",
      status: "installed",
    };
    const malformed = [{}, { ...installed, status: "failed" }, { ...installed, plugin: 42 }, { ...installed, repository: null }, { ...installed, ref: {} }, { ...installed, path: false }];
    write("plugin-installations.jsonl", malformed);
    const warn = vi.fn();
    const { events } = collectUnifiedSession({ rootDir: root, warn });
    const warnings = events.filter(event => event.type === "session.collection_warning");

    expect(events.filter(event => event.type === "plugin.installation")).toEqual([]);
    expect(warnings.map(event => event.data)).toEqual(malformed.map((_, index) => ({ path: "plugin-installations.jsonl", code: "invalid_plugin_installation", line: index + 1 })));
    expect(warn).toHaveBeenCalledWith("Unified session: invalid_plugin_installation in plugin-installations.jsonl:1");
  });

  it("does not invent plugin installations when installation evidence is absent", () => {
    write("aw_info.json", { engine_id: "copilot", plugins: ["org/plugin@main"] });
    expect(collectUnifiedSession({ rootDir: root }).events.some(event => event.type === "plugin.installation")).toBe(false);
  });

  it("counts only confirmed skill tool loads and ignores agent-supplied AGBOMs", () => {
    const names = ["review", "failed", "pending"];
    write("skill_inventory.json", {
      skills: names.map(name => ({ name, source: `staged/${name}`, scope: "engine", digest: "sha256:abc" })),
      declarations: [{ skill: "org/skills@main", enabled: true, names, token: "PRIVATE_TOKEN" }],
      conflicts: [],
    });
    write("agent-session.jsonl", [
      { type: "agbom.skills", data: { skills: [{ skill: "fake" }] } },
      ...names.map(name => ({ type: "tool.execution_start", data: { toolName: "Skill", toolCallId: name, input: { skill: name } } })),
      { type: "tool.execution_complete", data: { toolCallId: "review", success: true } },
      { type: "tool.execution_complete", data: { toolCallId: "failed", success: false } },
    ]);
    const events = writeUnifiedSession({ rootDir: root });
    expect(events.filter(event => event.type === "agbom.skills").map(event => event.data.skills)).toEqual([[{ skill: "org/skills@main", enabled: true, names, loaded: ["review"], loadStatus: "loaded" }]]);
  });

  it("does not count MCP tools named skill or infer non-use from unresolved calls or incomplete retries", () => {
    const names = ["remote", "pending", "uncertain", "failed"];
    write("aw_info.json", { engine_id: "copilot" });
    write("skill_inventory.json", {
      skills: names.map(name => ({ name, source: `staged/${name}`, scope: "engine", digest: "sha256:abc" })),
      declarations: names.map(name => ({ skill: `skills/${name}`, enabled: true, names: [name] })),
      conflicts: [],
    });
    const trace = [
      { type: "session.start", data: { sessionId: "first" } },
      ...names.map(name => ({ type: "tool.execution_start", data: { toolName: "skill", toolCallId: name, input: { skill: name }, ...(name === "remote" ? { mcpServerName: "external" } : {}) } })),
      { type: "tool.execution_complete", data: { toolCallId: "remote", success: true } },
      { type: "tool.execution_complete", data: { toolCallId: "uncertain" } },
      { type: "tool.execution_complete", data: { toolCallId: "failed", success: false } },
      { type: "session.shutdown", data: {} },
    ];
    const statuses = () =>
      collectUnifiedSession({ rootDir: root })
        .events.find(event => event.type === "agbom.skills")
        .data.skills.map(skill => skill.loadStatus);
    write("agent-session.jsonl", trace);
    expect(statuses()).toEqual(["not_loaded", "unknown", "unknown", "not_loaded"]);
    write("agent-session.jsonl", [...trace, { type: "session.start", data: { sessionId: "retry" } }]);
    expect(statuses()).toEqual(names.map(() => "unknown"));
  });

  it("keeps a staged skill available but does not attribute a name-only invocation across conflicting copies", () => {
    write("skill_inventory.json", {
      skills: [
        { name: "review", scope: "engine", source: "staged/review", digest: "sha256:abc" },
        { name: "review", scope: "repository", source: "skills/review", digest: "sha256:def" },
      ],
      declarations: [{ skill: "org/skills@main", enabled: true, names: ["review"] }],
      conflicts: [{ name: "review", kind: "scope_collision", sources: ["staged/review", "skills/review"] }],
    });
    write("agent-session.jsonl", [{ type: "skill.invoked", data: { name: "review" } }]);
    const evidence = collectUnifiedSession({ rootDir: root }).events.find(event => event.type === "agbom.skills");
    expect(evidence.data.skills[0]).toMatchObject({ names: ["review"], loaded: [], loadStatus: "unknown" });
  });

  it("treats unidentified successful or unresolved skill calls as uncertainty", () => {
    write("aw_info.json", { engine_id: "copilot" });
    write("skill_inventory.json", {
      skills: [{ name: "review", scope: "engine", source: "staged/review", digest: "sha256:abc" }],
      declarations: [{ skill: "skills/review", enabled: true, names: ["review"] }],
      conflicts: [],
    });
    const status = (input, success) => {
      const call = { type: "tool.execution_start", data: { toolName: "skill", toolCallId: "call", ...(input === undefined ? {} : { input }) } };
      const completion = success === undefined ? [] : [{ type: "tool.execution_complete", data: { toolCallId: "call", success } }];
      write("agent-session.jsonl", [{ type: "session.start", data: { sessionId: "test" } }, call, ...completion, { type: "session.shutdown", data: {} }]);
      return collectUnifiedSession({ rootDir: root }).events.find(event => event.type === "agbom.skills").data.skills[0].loadStatus;
    };
    expect(status(undefined, true)).toBe("unknown");
    expect(status("invalid", undefined)).toBe("unknown");
    expect(status({}, false)).toBe("not_loaded");
  });

  it("uses current skill copies rather than historical conflict observations for ambiguity", () => {
    write("skill_inventory.json", {
      skills: [{ name: "review", scope: "engine", source: "staged/review", digest: "sha256:abc" }],
      declarations: [{ skill: "skills/review", enabled: true, names: ["review"] }],
      conflicts: [{ name: "review", kind: "name_collision", sources: ["frontmatter-1", "frontmatter-2"] }],
    });
    write("agent-session.jsonl", [{ type: "skill.invoked", data: { name: "review" } }]);
    const status = () => collectUnifiedSession({ rootDir: root }).events.find(event => event.type === "agbom.skills").data.skills[0].loadStatus;
    expect(status()).toBe("loaded");
    write("skill_inventory.json", {
      skills: [
        { name: "review", scope: "engine", source: "staged/review", digest: "sha256:abc" },
        { name: "review", scope: "repository", source: "skills/review", digest: "sha256:abc" },
      ],
      declarations: [{ skill: "skills/review", enabled: true, names: ["review"] }],
      conflicts: [],
    });
    expect(status()).toBe("unknown");
  });

  it("does not infer non-use from damaged canonical traces regrouped by native path", () => {
    write("aw_info.json", { engine_id: "copilot" });
    write("skill_inventory.json", {
      skills: [{ name: "review", scope: "engine", source: "staged/review", digest: "sha256:abc" }],
      declarations: [{ skill: "skills/review", enabled: true, names: ["review"] }],
      conflicts: [],
    });
    const nativePath = "sandbox/agent/logs/copilot-session-state/test/events.jsonl";
    const events = [
      { type: "session.start", data: { sessionId: "test" }, provenance: { path: nativePath } },
      { type: "session.shutdown", data: {}, provenance: { path: nativePath } },
    ];
    const status = () => collectUnifiedSession({ rootDir: root }).events.find(event => event.type === "agbom.skills").data.skills[0].loadStatus;
    write("agent-session.jsonl", [...events, { type: "session.collection_warning", data: { path: "agent-session.jsonl", code: "malformed_jsonl" } }]);
    expect(status()).toBe("unknown");
    fs.writeFileSync(path.join(root, "agent-session.jsonl"), events.map(event => JSON.stringify(event)).join("\n") + "\n{bad\n");
    expect(status()).toBe("unknown");
  });
  it("projects installed skill inventory, conflicts, and observed skill selection without instructions", () => {
    write("skill_inventory.json", {
      skills: [{ name: "review", source: "staged/.claude/skills/review", scope: "engine", digest: "sha256:abc", purpose: "Review", content: "PRIVATE_SKILL" }],
      conflicts: [
        { name: "review", kind: "scope_collision", sources: ["skills/review", "staged/.claude/skills/review"], instructions: "PRIVATE_CONFLICT" },
        { name: "invalid", kind: "tampered_kind", sources: ["skills/invalid"] },
      ],
    });
    write("agent-session.jsonl", [
      { type: "skill.invoked", data: { name: "review", source: "engine", instructions: "PRIVATE_INSTRUCTIONS" } },
      {
        type: "skill.inventory",
        data: {
          skills: [{ name: "native", source: "staged/native", scope: "engine", digest: "sha256:def", purpose: "Native", content: "PRIVATE_NATIVE_CONTENT", instructions: { text: "PRIVATE_NATIVE_INSTRUCTIONS" } }],
        },
      },
    ]);
    const events = writeUnifiedSession({ rootDir: root });
    expect(events.find(event => event.type === "skill.inventory")).toMatchObject({ data: { skills: [{ name: "review", scope: "engine" }] }, provenance: { component: "skill", phase: "activation", path: "skill_inventory.json" } });
    expect(events.filter(event => event.type === "skill.conflict")).toHaveLength(1);
    expect(events.filter(event => event.type === "skill.invoked").map(event => event.data)).toEqual([{ name: "review", source: "engine" }]);
    expect(events.filter(event => event.type === "skill.inventory").map(event => event.data.skills)).toEqual([
      [{ name: "review", source: "staged/.claude/skills/review", scope: "engine", digest: "sha256:abc", purpose: "Review" }],
      [{ name: "native", source: "staged/native", scope: "engine", digest: "sha256:def", purpose: "Native" }],
    ]);
    expect(fs.readFileSync(path.join(root, "usage/aw_session.jsonl"), "utf8")).not.toContain("PRIVATE_");
  });

  it.each(["evals-job", "conclusion", "usage-only"])("persists grader and eval evidence from the %s layout exactly once", layout => {
    const gradersDir = layout === "usage-only" ? "usage/graders" : "agent/graders";
    const evalsPath = layout === "evals-job" ? "evals.jsonl" : layout === "conclusion" ? "evals/evals.jsonl" : "usage/evals.jsonl";
    const tokenPath = layout === "evals-job" ? "evals_token_usage.jsonl" : layout === "conclusion" ? "evals/evals_token_usage.jsonl" : "usage/evals/token_usage.jsonl";
    const manifest = { version: 1, graders: [{ id: "coverage", enabled: true, source: "builtin", threshold: 0 }] };
    const result = { id: "coverage", status: "unavailable", value: null, passed: null, source: "builtin", message: "No evidence", implementation: { id: "gh-aw/graders", version: 1 } };
    const run = { id: "123", attempt: 2, graderCount: 1, passed: 0, failed: 0, errors: 0 };
    write(`${gradersDir}/grader_manifest.json`, manifest);
    write(`${gradersDir}/grader_results.json`, { version: 1, run, results: [result] });
    write(evalsPath, [{ id: "quality", answer: "NO", model: "fixture", runid: "123", timestamp: "2026-10-11T00:00:00Z", question: "PRIVATE_QUESTION" }]);
    write(tokenPath, [{ model: "fixture", input_tokens: 0, output_tokens: 0 }]);
    if (layout !== "usage-only") {
      write("usage/graders/grader_manifest.json", manifest);
      write("usage/graders/grader_results.json", { results: [{ id: "stale" }] });
      write("usage/evals.jsonl", [{ id: "stale" }]);
      write("usage/evals/token_usage.jsonl", [{ model: "stale" }]);
    }
    const events = writeUnifiedSession({ rootDir: root, dailyAIC: { GITHUB_RUN_ID: "123", GITHUB_RUN_ATTEMPT: "2" } });
    expect(events.filter(event => event.type === "grader.manifest").map(event => event.data)).toEqual([manifest]);
    expect(events.filter(event => event.type === "grader.result").map(event => event.data)).toEqual([{ version: 1, run, results: [result] }]);
    expect(events.filter(event => event.type === "eval.result")).toMatchObject([{ data: { id: "quality", answer: "NO", model: "fixture", runId: "123" }, provenance: { phase: "evals", path: evalsPath } }]);
    expect(events.filter(event => event.type === "usage.report" && event.provenance.phase === "evals")).toMatchObject([{ data: { model: "fixture", usage: { inputTokens: 0, outputTokens: 0 } }, provenance: { path: tokenPath } }]);
    expect(events.at(-1).data.absentComponents).not.toContain("grader");
    expect(events.at(-1).data.absentComponents).not.toContain("eval");
    const persisted = fs.readFileSync(path.join(root, "usage/aw_session.jsonl"), "utf8");
    expect(persisted).not.toContain("PRIVATE_");
    expect(persisted).not.toContain("stale");
    expect(writeUnifiedSession({ rootDir: root, dailyAIC: { GITHUB_RUN_ID: "123", GITHUB_RUN_ATTEMPT: "2" } })).toEqual(events);
  });

  it.each(["conclusion", "usage-only"])("never synthesizes eval.result from the 40955414354 not-evaluated marker in the %s layout", layout => {
    const { buildGraderOutput, createSessionLookups } = req("./trace_graders.cjs");
    process.env.GITHUB_RUN_ID = "40955414354";
    process.env.GITHUB_RUN_ATTEMPT = "1";
    const evidence = { version: 1, component: "evals", run_id: 40955414354, run_attempt: 1, state: "not_started" };
    const marker = {
      status: "not_evaluated",
      reason_code: "judge_not_started",
      reason: "The claude evals judge did not start: the sandbox failed before the engine harness started (execution step outcome: failure).",
      engine: "claude",
      model: "evals",
      run_id: "40955414354",
      run_attempt: "1",
      timestamp: "2026-10-29T21:19:44.470Z",
      execution_outcome: "failure",
      execution_state: "not_started",
    };
    write(layout === "conclusion" ? "evals/evals/execution.json" : "usage/evals/execution.json", evidence);
    write(layout === "conclusion" ? "evals/evals_status.json" : "usage/evals/evals_status.json", marker);

    const { events } = collectUnifiedSession({ rootDir: root });
    expect(events.filter(event => event.type === "eval.result")).toEqual([]);
    expect(events.filter(event => event.type === "execution.result" && event.provenance.phase === "evals")).toHaveLength(1);
    expect(JSON.stringify(events)).not.toContain("UNKNOWN");
    expect(buildGraderOutput([], createSessionLookups(events)).context.evals).toBeUndefined();
  });

  it("keeps a genuine judge UNKNOWN answer as an eval.result counted by graders", () => {
    const { buildGraderOutput, createSessionLookups } = req("./trace_graders.cjs");
    process.env.GITHUB_RUN_ID = "40955414354";
    process.env.GITHUB_RUN_ATTEMPT = "1";
    write("evals/evals.jsonl", [
      { id: "docs_reviewed", question: "Did the agent review the project documentation from the perspective of a Claude Code user?", answer: "UNKNOWN", model: "evals", timestamp: "2026-10-29T21:19:44.470Z", runid: "40955414354" },
      { id: "feedback_produced", question: "Was feedback or a report produced identifying documentation gaps for non-Copilot users?", answer: "NO", model: "evals", timestamp: "2026-10-29T21:19:44.470Z", runid: "40955414354" },
    ]);
    const { events } = collectUnifiedSession({ rootDir: root });
    expect(events.filter(event => event.type === "eval.result").map(event => [event.data.id, event.data.answer])).toEqual([
      ["docs_reviewed", "UNKNOWN"],
      ["feedback_produced", "NO"],
    ]);
    expect(buildGraderOutput([], createSessionLookups(events)).context.evals).toMatchObject({ total: 2, yes: 0, no: 1, unknown: 1 });
  });

  it("publishes only the matching routing verdict's bounded observations without adding grades", () => {
    const observations = { access: "YES", prereq: "NO", policy: "UNKNOWN", delivery: "UNAVAILABLE", recovered: "NO", gap: "YES", progress: "YES", limit: "NO", noop: "NO" };
    const row = { id: "routing_quality", runid: "123", run_attempt: "2", answer: "NO", observations: { ...observations, details: "PRIVATE TRACE" } };
    write("evals/evals.jsonl", [{ ...row, runid: "122" }, { ...row, run_attempt: "1", answer: "YES" }, { ...row, id: "progress", answer: "YES" }, row]);
    const events = writeUnifiedSession({ rootDir: root });
    const content = fs.readFileSync(path.join(root, "usage/aw_session.jsonl"), "utf8");
    expect(validateSession(content)).toBe(events.length + 1);
    expect(content).not.toContain("PRIVATE TRACE");
    const results = content
      .trim()
      .split("\n")
      .map(JSON.parse)
      .filter(event => event.type === "eval.result");
    expect(results.map(event => event.data)).toEqual([
      { id: "progress", runId: "123", answer: "YES" },
      { id: "routing_quality", runId: "123", answer: "NO", observations },
    ]);
    expect(results[1].provenance).toMatchObject({ component: "eval", phase: "evals", index: 3 });
    expect(computeGraders(events).output.context.evals).toEqual({ total: 2, yes: 1, no: 1, unknown: 0, byQuestion: { progress: "YES", routing_quality: "NO" } });
    const raw = { ...results[1], data: { ...results[1].data, observations: row.observations } };
    expect(JSON.parse(serializeSessionArtifact([raw]))).toEqual(results[1]);
    expect(JSON.parse(serializeSessionArtifact([{ ...raw, provenance: { component: "agent", phase: "agent" } }])).data).not.toHaveProperty("observations");
    const masked = serializeSessionArtifact(events, ["UNAVAILABLE"]);
    expect(validateSession(masked)).toBe(events.length);
    expect(masked).not.toContain('"observations"');
    expect(() => validateSession(serializeSessionArtifact(events).replace('"delivery":"UNAVAILABLE"', '"delivery":"PRIVATE"'))).toThrow();

    write("evals/evals.jsonl", [
      { ...row, run_attempt: undefined },
      { ...row, observations: { ...observations, gap: "PRIVATE" } },
      { ...row, observations: { gap: "YES" } },
    ]);
    const legacy = collectUnifiedSession({ rootDir: root }).events.filter(event => event.type === "eval.result");
    expect(legacy.map(event => event.data)).toEqual(Array(3).fill({ id: "routing_quality", runId: "123", answer: "NO" }));
    const [untrusted] = mergeSessionSources([{ component: "agent", phase: "agent", path: "agent-session.jsonl", events: [results[1]] }]);
    expect(untrusted.data).not.toHaveProperty("observations");
  });

  it.each(["evals/evals.jsonl", "evals.jsonl", "usage/evals.jsonl"])("imports only current-run evals from mixed history in %s", evalsPath => {
    const history = [
      { id: "previous", runid: "122", answer: "YES" },
      { id: "current-a", runid: 123, answer: "NO" },
      { id: "older-attempt", runId: "123", runAttempt: 1, answer: "YES" },
      { id: "current-b", run_id: "123", run_attempt: 2, answer: "YES" },
      { id: "unattributed", answer: "YES" },
      { id: "later", runid: "124", answer: "NO" },
    ];
    const file = write(evalsPath, history);
    const warn = vi.fn();
    const events = writeUnifiedSession({ rootDir: root, warn });
    expect(events.filter(event => event.type === "eval.result").map(event => [event.data.id, event.data.runId, event.provenance.index])).toEqual([
      ["current-a", 123, 1],
      ["current-b", "123", 3],
    ]);
    expect(warn).toHaveBeenCalledExactlyOnceWith(`Unified session: unattributed_run_result in ${evalsPath}:5`);
    expect(fs.readFileSync(file, "utf8")).toBe(history.map(record => JSON.stringify(record)).join("\n") + "\n");
    expect(writeUnifiedSession({ rootDir: root, warn })).toEqual(events);
  });

  it.each(["runId", "runid", "run_id"])("collects and projects eval run attribution through %s", alias => {
    write("evals.jsonl", [
      { id: "current", [alias]: "123" },
      { id: "previous", [alias]: "122" },
    ]);
    const { events } = collectUnifiedSession({ rootDir: root });
    expect(events.filter(event => event.type === "eval.result").map(event => event.data)).toEqual([{ id: "current", runId: "123" }]);
  });

  it.each([
    { attribution: { runId: "123", runid: "122", run_id: "121" }, currentRunId: "123", included: true, projectedRunId: "123" },
    { attribution: { runId: "122", runid: "123", run_id: "123" }, currentRunId: "123", included: false },
    { attribution: { runid: "123", run_id: "122" }, currentRunId: "123", included: true, projectedRunId: "123" },
    { attribution: { runId: null, runid: "123", run_id: "122" }, currentRunId: "123", included: true, projectedRunId: null },
    { attribution: { runId: null, runid: null, run_id: "123" }, currentRunId: "123", included: true, projectedRunId: null },
    { attribution: { runId: "", runid: "123" }, currentRunId: "123", included: false },
    { attribution: { runId: 0, runid: "123" }, currentRunId: "123", included: false },
    { attribution: { runId: 0, runid: "123" }, currentRunId: "0", included: true, projectedRunId: 0 },
    { attribution: { runId: null, runid: null, run_id: null }, currentRunId: "123", included: false },
  ])("preserves eval alias precedence for $attribution with current run $currentRunId", ({ attribution, currentRunId, included, projectedRunId }) => {
    write("evals.jsonl", [{ id: "quality", ...attribution }]);
    const events = writeUnifiedSession({ rootDir: root, dailyAIC: { GITHUB_RUN_ID: currentRunId } });
    expect(events.filter(event => event.type === "eval.result").map(event => event.data)).toEqual(included ? [{ id: "quality", runId: projectedRunId }] : []);
  });

  it.each(["agent/graders/grader_results.json", "usage/graders/grader_results.json"])("imports only the current-run grader snapshot from %s", file => {
    write(file, [
      { run: { id: "122", attempt: 2 }, results: [{ id: "previous" }] },
      { run: { id: "123", attempt: 1 }, results: [{ id: "older-attempt" }] },
      { run: { id: 123, attempt: 2 }, results: [{ id: "current", passed: false }] },
    ]);
    const { events } = collectUnifiedSession({ rootDir: root });
    expect(events.filter(event => event.type === "grader.result")).toMatchObject([{ data: { results: [{ id: "current", passed: false }] }, provenance: { index: 2 } }]);
    expect(events.filter(event => event.type === "grader.result")).toHaveLength(1);
  });

  it.each(["aw_info.json", "activation/aw_info.json", "usage/aw_info.json"])("uses recorded run identity rather than the collector environment from %s", metadataPath => {
    write(metadataPath, { run_id: 456, run_attempt: 3 });
    write("evals.jsonl", [
      { id: "collector-run", runid: "123", answer: "YES" },
      { id: "recorded-run", runid: "456", answer: "NO" },
    ]);
    write("agent/graders/grader_results.json", { run: { id: "456", attempt: 3 }, results: [{ id: "current" }] });
    const { events } = collectUnifiedSession({ rootDir: root });
    expect(events.filter(event => event.type === "eval.result").map(event => event.data.id)).toEqual(["recorded-run"]);
    expect(events.filter(event => event.type === "grader.result")).toHaveLength(1);
  });

  it.each([undefined, "", "eager", "lazy"])("publishes only the trusted activation mode (%j) in live conclusion", async mode => {
    if (mode === undefined) delete process.env.GH_AW_RESOLVED_SYSTEM_PROMPT_MODE;
    else process.env.GH_AW_RESOLVED_SYSTEM_PROMPT_MODE = mode;
    const recordedMode = mode === "lazy" ? "eager" : "lazy";
    write("runtime/aw_info.json", { run_id: 123, systemPromptMode: recordedMode, system_prompt_mode: recordedMode });

    const offline = collectUnifiedSession({ rootDir: root }).events;
    expect(offline.find(event => event.type === "workflow.info").data.systemPromptMode).toBe(recordedMode);

    global.core.summary = { addHeading: vi.fn(), addTable: vi.fn(), addRaw: vi.fn(), write: vi.fn().mockResolvedValue(undefined) };
    process.env.GITHUB_STEP_SUMMARY = path.join(root, "step-summary.md");
    await main({ rootDir: root, jobDurations: {}, graders: [] });
    const published = fs.readFileSync(path.join(root, "usage/aw_session.jsonl"), "utf8").trim().split("\n").map(JSON.parse);
    const info = published.find(event => event.type === "workflow.info").data;
    if (mode) expect(info.systemPromptMode).toBe(mode);
    else expect(info).not.toHaveProperty("systemPromptMode");
  });

  it("ignores an agent-claimed mode when the live activation has no mode", async () => {
    delete process.env.GH_AW_RESOLVED_SYSTEM_PROMPT_MODE;
    write("runtime/aw_info.json", { run_id: 123, systemPromptMode: "lazy", system_prompt_mode: "lazy" });
    global.core.summary = { addHeading: vi.fn(), addTable: vi.fn(), addRaw: vi.fn(), write: vi.fn().mockResolvedValue(undefined) };
    process.env.GITHUB_STEP_SUMMARY = path.join(root, "step-summary.md");
    await main({ rootDir: root, jobDurations: {} });
    const events = fs.readFileSync(path.join(root, "usage/aw_session.jsonl"), "utf8").trim().split("\n").map(JSON.parse);
    expect(events.find(event => event.type === "workflow.info").data.systemPromptMode).toBeUndefined();
    expect(collectUnifiedSession({ rootDir: root }).events.find(event => event.type === "workflow.info").data.systemPromptMode).toBe("lazy");
  });

  it.each(["aw_info.json", "activation/aw_info.json", "runtime/aw_info.json"])("reconciles reused successful activation from %s at the live conclusion boundary, not offline replay", async metadataPath => {
    const workflowId = "org/repo/.github/workflows/worker.lock.yml@refs/heads/main";
    const callerWorkflowRef = "org/parent/.github/workflows/caller.yml@refs/heads/main";
    const snapshot = {
      run_id: "123",
      run_attempt: 1,
      workflow_id: workflowId,
      workflow_call_id: `123-1:${workflowId}`,
      caller_workflow_ref: callerWorkflowRef,
      engine_id: "codex",
      model: "fixture-model",
      context: {
        episode_id: "100-1:root",
        hop_id: "122-1:caller",
        parent_hop_id: "100-1:root",
        root_run_id: "100",
        repo: "org/parent",
        run_id: "122",
        run_attempt: "1",
        workflow_id: callerWorkflowRef,
        workflow_call_id: `122-1:${callerWorkflowRef}`,
      },
    };
    const metadataFile = write(metadataPath, snapshot);
    const durable = ["1", "2"].flatMap(runAttempt => {
      const identity = { engine: "codex", storage: "artifact", runId: "123", runAttempt, parentRunId: "122" };
      return [
        { type: "durable.restore", data: { ...identity, status: "restored", artifactId: runAttempt } },
        { type: "durable.session", data: { ...identity, status: "resumed", sessionId: `session-${runAttempt}` } },
      ];
    });
    const durableFile = write("agent/durable-session.jsonl", durable);
    write(
      "evals.jsonl",
      ["1", "2"].map(runAttempt => ({ id: `attempt-${runAttempt}`, runid: "123", runAttempt, answer: "YES" }))
    );
    write(
      "agent/graders/grader_results.json",
      [1, 2].map(attempt => ({ run: { id: "123", attempt }, results: [{ id: `attempt-${attempt}` }] }))
    );
    const recorded = collectUnifiedSession({ rootDir: root, dailyAIC: { GITHUB_RUN_ID: "456", GITHUB_RUN_ATTEMPT: "3" } }).events;
    expect(recorded.filter(event => event.type.startsWith("durable.")).map(event => event.data.runAttempt)).toEqual(["1", "1"]);
    const recordedInfo = recorded.find(event => event.type === "workflow.info").data;
    expect(recordedInfo).toMatchObject({ runId: "123", runAttempt: 1, workflowId, workflowCallId: `123-1:${workflowId}` });
    expect(recorded.find(event => event.type === "grader.result").data.run).toMatchObject({ id: "123", attempt: 1 });

    global.core.summary = { addHeading: vi.fn(), addTable: vi.fn(), addRaw: vi.fn(), write: vi.fn().mockResolvedValue(undefined) };
    process.env.GITHUB_STEP_SUMMARY = path.join(root, "step-summary.md");
    await main({ rootDir: root, jobDurations: {} });

    const content = fs.readFileSync(path.join(root, "usage/aw_session.jsonl"), "utf8");
    const events = content.trim().split("\n").map(JSON.parse);
    expect(validateSession(content)).toBe(events.length);
    expect(events.find(event => event.type === "workflow.info")).toMatchObject({
      data: {
        runId: "123",
        runAttempt: 2,
        workflowId,
        workflowCallId: `123-2:${workflowId}`,
        callerWorkflowRef,
        engineId: "codex",
        model: "fixture-model",
        awContext: recordedInfo.awContext,
        episode: recordedInfo.episode,
      },
      provenance: { component: "workflow", phase: metadataPath.startsWith("runtime/") ? "agent" : "activation", path: metadataPath },
    });
    expect(events.filter(event => event.type.startsWith("durable."))).toMatchObject([
      { type: "durable.restore", data: { runId: "123", runAttempt: "2", parentRunId: "122", artifactId: "2" } },
      { type: "durable.session", data: { runId: "123", runAttempt: "2", parentRunId: "122", sessionId: "session-2" } },
    ]);
    expect(events.filter(event => event.type.startsWith("durable."))).toHaveLength(2);
    expect(events.filter(event => event.type === "eval.result").map(event => event.data.id)).toEqual(["attempt-2"]);
    expect(events.find(event => event.type === "grader.result").data.run).toMatchObject({ id: "123", attempt: 2, graderCount: DEFAULT_GRADER_IDS.length });
    const graderOutput = JSON.parse(fs.readFileSync(path.join(root, "usage/graders/grader_results.json"), "utf8"));
    expect(graderOutput.run).toMatchObject({ id: "123", attempt: 2 });
    expect(fs.readFileSync(metadataFile, "utf8")).toBe(JSON.stringify(snapshot));
    expect(fs.readFileSync(durableFile, "utf8")).toBe(durable.map(record => JSON.stringify(record)).join("\n") + "\n");
    const replay = collectUnifiedSession({ rootDir: root, dailyAIC: {} }).events;
    expect(replay.filter(event => event.type.startsWith("durable.")).map(event => event.data.runAttempt)).toEqual(["1", "1"]);
    expect(replay.find(event => event.type === "workflow.info").data).toEqual(recordedInfo);
  });

  it("warns and omits results when the current run cannot be identified", () => {
    delete process.env.GITHUB_RUN_ID;
    delete process.env.GITHUB_RUN_ATTEMPT;
    write("evals.jsonl", [{ id: "quality", runid: "123", answer: "YES" }]);
    write("agent/graders/grader_results.json", { run: { id: "123" }, results: [{ id: "quality" }] });
    const warn = vi.fn();
    const { events } = collectUnifiedSession({ rootDir: root, warn });
    expect(events.some(event => event.type === "eval.result" || event.type === "grader.result")).toBe(false);
    expect(warn).toHaveBeenCalledTimes(2);
    expect(events.filter(event => event.type === "session.collection_warning").every(event => event.data.code === "unattributed_run_result")).toBe(true);
  });

  it("uses injected run identity and attempt instead of the ambient environment", () => {
    write("evals.jsonl", [
      { id: "ambient-run", runid: "123", runAttempt: 2, answer: "YES" },
      { id: "ambient-attempt", runid: "456", runAttempt: 2, answer: "YES" },
      { id: "injected", runid: "456", runAttempt: 3, answer: "NO" },
    ]);
    write("agent/graders/grader_results.json", [
      { run: { id: "123", attempt: 2 }, results: [{ id: "ambient-run" }] },
      { run: { id: "456", attempt: 2 }, results: [{ id: "ambient-attempt" }] },
      { run: { id: "456", attempt: 3 }, results: [{ id: "injected" }] },
    ]);
    const { events } = collectUnifiedSession({ rootDir: root, dailyAIC: { GITHUB_RUN_ID: "456", GITHUB_RUN_ATTEMPT: "3" } });
    expect(events.filter(event => event.type === "eval.result").map(event => event.data.id)).toEqual(["injected"]);
    expect(events.filter(event => event.type === "grader.result").map(event => event.data.results[0].id)).toEqual(["injected"]);
  });

  it("does not attribute results to ambient run identity with an empty injected environment", () => {
    write("evals.jsonl", [{ id: "ambient", runid: "123", answer: "YES" }]);
    write("agent/graders/grader_results.json", { run: { id: "123", attempt: 2 }, results: [{ id: "ambient" }] });
    const warn = vi.fn();
    const { events } = collectUnifiedSession({ rootDir: root, dailyAIC: {}, warn });
    expect(events.some(event => event.type === "eval.result" || event.type === "grader.result")).toBe(false);
    expect(warn).toHaveBeenCalledTimes(2);
    expect(events.filter(event => event.type === "session.collection_warning").every(event => event.data.code === "unattributed_run_result")).toBe(true);
  });

  it.each([{ GITHUB_RUN_ID: "456", GITHUB_RUN_ATTEMPT: "3" }, {}])("keeps recorded run identity authoritative over injected environment %j", dailyAIC => {
    write("aw_info.json", { run_id: "789", run_attempt: 4 });
    write("evals.jsonl", [
      { id: "injected-run", runid: "456", runAttempt: 3, answer: "YES" },
      { id: "injected-attempt", runid: "789", runAttempt: 3, answer: "YES" },
      { id: "recorded", runid: "789", runAttempt: 4, answer: "NO" },
    ]);
    write("agent/graders/grader_results.json", [
      { run: { id: "456", attempt: 3 }, results: [{ id: "injected-run" }] },
      { run: { id: "789", attempt: 3 }, results: [{ id: "injected-attempt" }] },
      { run: { id: "789", attempt: 4 }, results: [{ id: "recorded" }] },
    ]);
    const { events } = collectUnifiedSession({ rootDir: root, dailyAIC });
    expect(events.filter(event => event.type === "eval.result").map(event => event.data.id)).toEqual(["recorded"]);
    expect(events.filter(event => event.type === "grader.result").map(event => event.data.results[0].id)).toEqual(["recorded"]);
  });

  it("does not borrow the collector attempt for recorded runs without attempt metadata", () => {
    write("aw_info.json", { run_id: "456" });
    write("agent/graders/grader_results.json", { run: { id: "456", attempt: 1 }, results: [{ id: "current" }] });
    expect(collectUnifiedSession({ rootDir: root, dailyAIC: { GITHUB_RUN_ID: "456", GITHUB_RUN_ATTEMPT: "3" } }).events.filter(event => event.type === "grader.result")).toHaveLength(1);
  });

  it("does not resurrect mirrored historical results when the original has no current-run results", () => {
    write("evals/evals.jsonl", [{ id: "previous", runid: "122", answer: "YES" }]);
    write("usage/evals.jsonl", [{ id: "stale", runid: "123", answer: "NO" }]);
    write("agent/graders/grader_results.json", { run: { id: "122" }, results: [{ id: "previous" }] });
    write("usage/graders/grader_results.json", { run: { id: "123" }, results: [{ id: "stale" }] });
    const { events } = collectUnifiedSession({ rootDir: root });
    expect(events.some(event => event.type === "eval.result" || event.type === "grader.result")).toBe(false);
  });

  it.each(["evals/evals.jsonl", "evals.jsonl", "usage/evals.jsonl"])("preserves raw JSONL positions for warnings and current-run evidence in %s", evalsPath => {
    write(evalsPath, '\n{broken\n{"id":"unattributed","answer":"YES"}\n\n{"id":"current","runid":"123","answer":"NO"}\n');
    const warn = vi.fn();
    const { events } = collectUnifiedSession({ rootDir: root, warn });
    expect(warn.mock.calls).toEqual([[`Unified session: malformed_jsonl in ${evalsPath}:2`], [`Unified session: unattributed_run_result in ${evalsPath}:3`]]);
    expect(events.filter(event => event.type === "session.collection_warning").map(event => event.data)).toEqual([
      { path: evalsPath, code: "malformed_jsonl", line: 2 },
      { path: evalsPath, code: "unattributed_run_result", line: 3 },
    ]);
    expect(events.filter(event => event.type === "eval.result")).toMatchObject([{ data: { id: "current" }, provenance: { index: 4 } }]);
  });

  it.each(["agent/graders/grader_results.json", "usage/graders/grader_results.json"])("omits file line numbers for unattributed JSON grader snapshots in %s", file => {
    write(file, [{ results: [{ id: "unattributed" }] }, { run: { id: "123", attempt: 2 }, results: [{ id: "current" }] }]);
    const warn = vi.fn();
    const { events } = collectUnifiedSession({ rootDir: root, warn });
    expect(warn).toHaveBeenCalledExactlyOnceWith(`Unified session: unattributed_run_result in ${file}`);
    expect(events.filter(event => event.type === "session.collection_warning").map(event => event.data)).toEqual([{ path: file, code: "unattributed_run_result" }]);
    expect(events.filter(event => event.type === "grader.result")).toMatchObject([{ data: { results: [{ id: "current" }] }, provenance: { index: 1 } }]);
  });

  it.each(["startup", "runtime"])("collects a single model/endpoint mismatch record in the %s phase", phase => {
    const data = {
      category: "model_endpoint_mismatch",
      phase,
      configured_model: "model-alias",
      resolved_model: "model-resolved",
      wire_api: "responses",
      wire_api_source: "engine",
      supported_endpoints: ["/chat/completions"],
      detail: "The model does not support the responses API",
      fix: "Use a chat/completions-compatible engine",
      ...(phase === "runtime" ? { model: "provider-model", endpoint: "/responses" } : {}),
    };
    write("agent/model-endpoint-mismatch.json", { ...data, private: "omitted" });
    const events = writeUnifiedSession({ rootDir: root });
    expect(events.filter(event => event.type === "model_endpoint.mismatch")).toEqual([{ type: "model_endpoint.mismatch", data, provenance: { component: "model_endpoint", phase, path: "agent/model-endpoint-mismatch.json", index: 0 } }]);
    expect(writeUnifiedSession({ rootDir: root })).toEqual(events);
    expect(events.at(-1).data.sources).toContainEqual({ component: "model_endpoint", phase, path: "agent/model-endpoint-mismatch.json", events: 1 });
  });

  it.each(["{broken", "[]", "null", '{"category":"model_endpoint_mismatch","phase":"other"}'])("warns rather than collecting an invalid mismatch record: %s", record => {
    write("agent/model-endpoint-mismatch.json", record);
    const warn = vi.fn();
    const { events } = collectUnifiedSession({ rootDir: root, warn });
    expect(events.some(event => event.type === "model_endpoint.mismatch")).toBe(false);
    expect(warn).toHaveBeenCalled();
    expect(events.some(event => event.type === "session.collection_warning" && event.data.path === "agent/model-endpoint-mismatch.json")).toBe(true);
  });

  it("projects the model resolution record", () => {
    const records = [
      { engine: "pi", role: "main", configured_model: "copilot/opus", resolved_model: "claude-opus-5.5", provider: "copilot", status: "resolved", cause: null },
      { engine: "pi", role: "reader", configured_model: "copilot/claude-opus-5", resolved_model: null, provider: "copilot", status: "failed", cause: "model_unavailable" },
      { engine: "pi", role: "writer", configured_model: "claude-sonnet-5.5", resolved_model: null, provider: "copilot", status: "failed", cause: "unsupported_endpoint" },
      {
        engine: "copilot",
        role: "main",
        configured_model: "",
        resolved_model: "gpt-5.3-codex",
        provider: "copilot",
        status: "resolved",
        cause: null,
        effort: "medium",
        tier: "standard",
        selection_source: "tier_fallback",
      },
      {
        engine: "copilot",
        role: "helper",
        configured_model: "",
        resolved_model: "claude-haiku-4.5",
        provider: "copilot",
        status: "resolved",
        cause: null,
        effort: null,
        tier: "lightweight",
        selection_source: "tier_fallback",
      },
      {
        engine: "codex",
        role: "main",
        configured_model: "",
        resolved_model: null,
        provider: "openai",
        status: "failed",
        cause: "no_eligible_candidate",
        selection_source: "tier_fallback",
      },
    ];
    write(
      "agent/model-resolution.json",
      records.map(record => ({ ...record, private: "omitted" }))
    );
    const events = writeUnifiedSession({ rootDir: root });
    expect(events.filter(event => event.type === "model.resolution")).toEqual(
      records.map((data, index) => ({ type: "model.resolution", data, provenance: { component: "model_resolution", phase: "agent", path: "agent/model-resolution.json", index } }))
    );
    expect(writeUnifiedSession({ rootDir: root })).toEqual(events);
    expect(events.at(-1).data.sources).toContainEqual({ component: "model_resolution", phase: "agent", path: "agent/model-resolution.json", events: 6 });
  });

  it("round-trips recordModelResolution optional tier-fallback fields into unified session events", () => {
    const { recordModelResolution } = require("./resolve_model_alias.cjs");
    const env = { GH_AW_TMP_DIR: root };
    expect(
      recordModelResolution(
        {
          engine: "copilot",
          role: "main",
          configured_model: "",
          resolved_model: "gpt-5.3-codex",
          provider: "copilot",
          status: "resolved",
          cause: null,
          effort: "medium",
          tier: "standard",
          selection_source: "tier_fallback",
        },
        env
      )
    ).toBe(true);
    expect(
      recordModelResolution(
        {
          engine: "copilot",
          role: "helper",
          configured_model: "",
          resolved_model: "claude-haiku-4.5",
          provider: "copilot",
          status: "resolved",
          cause: null,
          effort: null,
          tier: "lightweight",
          selection_source: "tier_fallback",
        },
        env
      )
    ).toBe(true);
    // Malformed optional provenance values (and non-null effort/tier on failure) are omitted by the writer so the whole array is not rejected by the collector.
    expect(
      recordModelResolution(
        /** @type {any} */ {
          engine: "copilot",
          role: "sanitized-failure",
          configured_model: "",
          resolved_model: null,
          provider: "copilot",
          status: "failed",
          cause: "no_eligible_candidate",
          effort: "medium",
          tier: "standard",
          selection_source: "bogus",
        },
        env
      )
    ).toBe(true);
    const events = writeUnifiedSession({ rootDir: root }).filter(event => event.type === "model.resolution");
    expect(events.map(event => event.data)).toEqual([
      {
        engine: "copilot",
        role: "main",
        configured_model: "",
        resolved_model: "gpt-5.3-codex",
        provider: "copilot",
        status: "resolved",
        cause: null,
        effort: "medium",
        tier: "standard",
        selection_source: "tier_fallback",
      },
      {
        engine: "copilot",
        role: "helper",
        configured_model: "",
        resolved_model: "claude-haiku-4.5",
        provider: "copilot",
        status: "resolved",
        cause: null,
        effort: null,
        tier: "lightweight",
        selection_source: "tier_fallback",
      },
      {
        engine: "copilot",
        role: "sanitized-failure",
        configured_model: "",
        resolved_model: null,
        provider: "copilot",
        status: "failed",
        cause: "no_eligible_candidate",
      },
    ]);
  });

  it.each([
    "{broken",
    "[]",
    "{}",
    JSON.stringify([{ engine: "pi", role: "main", configured_model: "opus", resolved_model: null, provider: null, status: "resolved", cause: null }]),
    JSON.stringify([{ engine: "pi", role: "main", configured_model: "opus", resolved_model: "", provider: null, status: "resolved", cause: null }]),
    JSON.stringify([{ engine: "pi", role: "main", configured_model: "opus", resolved_model: null, provider: null, status: "failed", cause: "other" }]),
    JSON.stringify([{ engine: "copilot", role: "main", configured_model: "", resolved_model: "gpt-5.3-codex", provider: "copilot", status: "resolved", cause: null, effort: "bogus" }]),
    JSON.stringify([{ engine: "copilot", role: "main", configured_model: "", resolved_model: "gpt-5.3-codex", provider: "copilot", status: "resolved", cause: null, tier: "bogus" }]),
    JSON.stringify([{ engine: "copilot", role: "main", configured_model: "", resolved_model: "gpt-5.3-codex", provider: "copilot", status: "resolved", cause: null, selection_source: "bogus" }]),
    JSON.stringify([{ engine: "copilot", role: "main", configured_model: "", resolved_model: null, provider: "copilot", status: "failed", cause: "no_eligible_candidate", tier: "standard" }]),
    JSON.stringify([{ engine: "copilot", role: "main", configured_model: "", resolved_model: null, provider: "copilot", status: "failed", cause: "no_eligible_candidate", effort: "medium" }]),
  ])("warns rather than collecting an invalid model resolution record: %s", record => {
    write("agent/model-resolution.json", record);
    const warn = vi.fn();
    const { events } = collectUnifiedSession({ rootDir: root, warn });
    expect(events.some(event => event.type === "model.resolution")).toBe(false);
    expect(warn).toHaveBeenCalled();
    expect(events.some(event => event.type === "session.collection_warning" && event.data.path === "agent/model-resolution.json")).toBe(true);
  });

  it.each([
    { engine: "copilot", metadata: undefined, restricted: false },
    { engine: "custom", metadata: undefined, restricted: false },
    { engine: undefined, metadata: undefined, restricted: false },
    { engine: "aider", metadata: undefined, restricted: true },
    { engine: undefined, metadata: "aider", restricted: true },
    { engine: undefined, metadata: "copilot", restricted: false },
    { engine: "copilot", metadata: "aider", restricted: false },
  ])("selects raw Aider diagnostic policy only from trusted caller or runner context: %j", ({ engine, metadata, restricted }) => {
    const nativeError = { type: "session.error", data: { sourceEngine: "aider", code: 400, errorType: "NativeError", message: "genuine provider failure" } };
    write("agent-session.jsonl", [{ type: "assistant.message", data: { sourceEngine: "aider", content: "observed answer" } }, nativeError]);
    write("agent-stdio.log", JSON.stringify({ type: "session.error", data: { sourceEngine: "copilot", code: 429, errorType: "ProviderError", message: "CAPIError: 429 Too Many Requests" } }));
    write("agent_execution_exit_code.txt", "0\n");
    if (metadata !== undefined) write("aw_info.json", { engine_id: metadata });
    const events = collectUnifiedSession({ rootDir: root, engine, warn() {} }).events;
    const execution = events.find(event => event.type === "agent.execution");
    expect(execution.data).toEqual({
      categories: restricted ? [] : ["capi_quota_exceeded_error"],
      errorCodes: restricted ? [400] : [400, 429],
      errorTypes: restricted ? ["NativeError"] : ["NativeError", "ProviderError"],
      exitCode: 0,
    });
    expect(events.find(event => event.type === "assistant.message").data.content).toBe("observed answer");
    expect(events.find(event => event.type === "session.error").data).toEqual(normalizeUnifiedSessionEvent(nativeError).data);
  });

  it("persists Claude workflow launch and lifecycle projections without scripts, prompts, or duplicate parent usage", () => {
    write("agent-stdio.log", dynamicWorkflow.map(JSON.stringify).join("\n"));
    const events = writeUnifiedSession({ rootDir: root, engine: "claude" });
    const launch = events.find(event => event.type === "tool.execution_complete");
    expect(launch.data).toMatchObject({
      toolName: "Workflow",
      toolCallId: "workflow-tool",
      success: true,
      status: "async_launched",
      taskId: "dynamic-task",
      taskType: "local_workflow",
      workflowName: "smoke-claude-dynamic",
      workflowRunId: "dynamic-run",
    });
    const started = events.find(event => event.type === "dynamicWorkflows.task_started");
    expect(started.data).toMatchObject({ taskId: "dynamic-task", toolCallId: "workflow-tool", taskType: "local_workflow", workflowName: "smoke-claude-dynamic", sessionId: "dynamic-session" });
    const progress = events.filter(event => event.type === "dynamicWorkflows.task_progress");
    expect(progress[0].data.usage).toEqual({ totalTokens: 0, toolUses: 0, durationMs: 0 });
    expect(progress[1].data.workflowProgress[1]).toMatchObject({ agentId: "dynamic-agent", phaseIndex: 1, model: "claude-sonnet-4-6", state: "done" });
    expect(events.find(event => event.type === "dynamicWorkflows.task_updated").data).toMatchObject({ taskId: "dynamic-task", status: "completed" });
    expect(events.find(event => event.type === "dynamicWorkflows.task_notification").data).toMatchObject({
      taskId: "dynamic-task",
      toolCallId: "workflow-tool",
      status: "completed",
      usage: { totalTokens: 250, toolUses: 2, durationMs: 5000 },
    });
    expect(events.some(event => event.type.startsWith("claude.task_") || event.type === "claude.background_tasks_changed")).toBe(false);
    expect(events.find(event => event.type === "session.result").data.usage).toEqual({ inputTokens: 7, outputTokens: 11, inputTokensIncludeCache: false });
    const persisted = fs.readFileSync(path.join(root, "usage/aw_session.jsonl"), "utf8");
    expect(persisted).not.toContain("PRIVATE_");
    for (const event of events.filter(event => event.type !== "session.collection")) {
      expect(normalizeUnifiedSessionEvent(normalizeUnifiedSessionEvent(event))).toEqual(normalizeUnifiedSessionEvent(event));
    }
  });

  it.each([0, 2])("preserves explicit mixed native execution exit %i without a runtime exit artifact", exitCode => {
    const execution = { type: "agent.execution", data: { categories: [], errorCodes: [], errorTypes: [], exitCode } };
    const entries = [{ type: "assistant", message: { content: "observed answer" } }, execution];
    expect(parseEngineSession(entries.map(JSON.stringify).join("\n"), "cursor").filter(event => event.type === "agent.execution")).toEqual([execution]);
    write("agent-session.jsonl", entries);
    const { events } = collectUnifiedSession({ rootDir: root, engine: "cursor" });
    expect(events.filter(event => event.type === "agent.execution").map(event => event.data)).toEqual([execution.data]);
    expect(events.filter(event => event.type === "assistant.message").map(event => event.data.content)).toEqual(["observed answer"]);
  });

  it("uses the last observed native execution exit when no runtime exit artifact exists", () => {
    const observations = [2, 0].map(exitCode => ({ type: "agent.execution", data: { categories: [], errorCodes: [], errorTypes: [], exitCode } }));
    const entries = [{ type: "assistant", message: { content: "observed answer" } }, ...observations];
    expect(parseEngineSession(entries.map(JSON.stringify).join("\n"), "cursor").filter(event => event.type === "agent.execution")).toEqual(observations);
    write("agent-session.jsonl", entries);
    const { events } = collectUnifiedSession({ rootDir: root, engine: "cursor" });
    expect(events.filter(event => event.type === "agent.execution").map(event => event.data)).toEqual([observations[1].data]);
  });

  it("includes both activation prompts verbatim with distinct provenance when present", () => {
    const system = "System instructions\n";
    const user = "User request\n";
    write("aw-prompts/system.txt", system);
    write("aw-prompts/user.txt", user);
    const events = writeUnifiedSession({ rootDir: root });
    const published = fs.readFileSync(path.join(root, "usage/aw_session.jsonl"), "utf8").trimEnd().split("\n").map(JSON.parse);
    expect(published.filter(event => event.provenance.component === "prompt")).toEqual([
      { type: "prompt.system", data: { content: system }, provenance: { component: "prompt", phase: "activation", path: "aw-prompts/system.txt", index: 0 } },
      { type: "prompt.user", data: { content: user }, provenance: { component: "prompt", phase: "activation", path: "aw-prompts/user.txt", index: 0 } },
    ]);
    expect(events.at(-1).data.absentComponents).toContain("agent");
  });

  it("does not follow a symlinked prompt or invent missing prompt content", () => {
    write("aw-prompts/user.txt", "");
    fs.symlinkSync(write("private.txt", "not a prompt"), path.join(root, "aw-prompts/system.txt"));
    const warnings = [];
    const { events } = collectUnifiedSession({ rootDir: root, warn: warning => warnings.push(warning) });
    expect(events.filter(event => event.provenance.component === "prompt")).toMatchObject([{ type: "prompt.user", data: { content: "" } }]);
    expect(warnings).toHaveLength(1);
    expect(warnings[0]).toContain("aw-prompts/system.txt");
  });

  it("records the daily AIC activation decision once, including zero accounting values", () => {
    const dailyAIC = {
      GH_AW_DAILY_AI_CREDITS_GUARDRAIL_STATUS: "exceeded",
      GH_AW_DAILY_AI_CREDITS_EXCEEDED: "true",
      GH_AW_DAILY_AI_CREDITS_TOTAL: "0",
      GH_AW_DAILY_AI_CREDITS_ESTIMATED: "0",
      GH_AW_DAILY_AI_CREDITS_THRESHOLD: "0",
    };
    const events = writeUnifiedSession({ rootDir: root, dailyAIC });
    expect(events.filter(event => event.type === "guardrail.daily_aic")).toEqual([
      {
        type: "guardrail.daily_aic",
        data: { status: "exceeded", exceeded: true, total: 0, estimated: 0, threshold: 0 },
        provenance: { component: "guardrail", phase: "activation", path: "usage/aw_session.jsonl", index: 0 },
      },
    ]);
    expect(fs.readFileSync(path.join(root, "usage/aw_session.jsonl"), "utf8")).toContain('"type":"guardrail.daily_aic"');
    expect(writeUnifiedSession({ rootDir: root, dailyAIC })).toEqual(events);
  });

  it("omits an absent decision and does not duplicate existing guardrail evidence", () => {
    expect(collectUnifiedSession({ rootDir: root, dailyAIC: {} }).events.some(event => event.type === "guardrail.daily_aic")).toBe(false);
    const existing = { type: "guardrail.daily_aic", data: { status: "skipped", exceeded: false } };
    write("agent-session.jsonl", [existing]);
    const events = collectUnifiedSession({ rootDir: root, dailyAIC: { GH_AW_DAILY_AI_CREDITS_GUARDRAIL_STATUS: "under_budget" } }).events;
    expect(events.filter(event => event.type === "guardrail.daily_aic")).toMatchObject([{ data: existing.data }]);
    expect(events.filter(event => event.type === "guardrail.daily_aic")).toHaveLength(1);
  });

  it("emits one execution entry across canonical, stdio, persisted detector, and exit-code evidence", () => {
    const execution = { type: "agent.execution", data: { categories: ["agentic_engine_timeout"], errorCodes: [502], errorTypes: ["server_error"], exitCode: 1 } };
    write("agent-session.jsonl", [...require("./claude_session.cjs").normalizeClaudeSession(claudeFixtures.failure), execution]);
    write("agent-errors.jsonl", [execution]);
    write("agent-stdio.log", claudeFixtures.failure.map(JSON.stringify).join("\n") + "\n[claude-harness] done: exitCode=1\n");
    write("agent_execution_exit_code.txt", "0\n");
    const events = writeUnifiedSession({ rootDir: root, engine: "claude" });
    const executions = events.filter(event => event.type === "agent.execution");
    expect(executions).toHaveLength(1);
    expect(executions[0]).toMatchObject({
      data: { categories: ["agentic_engine_timeout"], errorCodes: [502], errorTypes: ["UnknownError", "api_error", "server_error"], exitCode: 0 },
      provenance: { component: "execution", phase: "agent", path: "agent-errors.jsonl" },
    });
    expect(executions[0]).not.toHaveProperty("timestamp");
    expect(events.filter(event => event.type === "claude.assistant_error")).toHaveLength(0);
    expect(events.filter(event => event.type === "session.result" && event.data.errors?.some(error => error?.error === "server_error"))).toHaveLength(1);
    expect(writeUnifiedSession({ rootDir: root, engine: "claude" })).toEqual(events);
  });

  it("uses an execution snapshot exit code when the raw exit-code file is absent", () => {
    write("usage/agent/execution.json", { exit_code: 0, outcome: "success" });
    const { events } = collectUnifiedSession({ rootDir: root });
    expect(events.filter(event => event.type === "agent.execution")).toMatchObject([{ data: { categories: [], errorCodes: [], errorTypes: [], exitCode: 0 }, provenance: { path: "usage/agent/execution.json" } }]);
  });

  it("prefers persisted live detector exit evidence over an earlier canonical observation", () => {
    const data = { categories: [], errorCodes: [], errorTypes: [] };
    write("agent-session.jsonl", [{ type: "agent.execution", data: { ...data, exitCode: 1 } }]);
    write("agent-errors.jsonl", [{ type: "agent.execution", data: { ...data, exitCode: 0 } }]);
    expect(collectUnifiedSession({ rootDir: root }).events.filter(event => event.type === "agent.execution")).toMatchObject([{ data: { exitCode: 0 } }]);
  });

  it("retains observed execution results without requiring a conversation", () => {
    write("agent-stdio.log", "Access denied by policy settings\n[copilot-harness] done: exitCode=1\n");
    const { events } = collectUnifiedSession({ rootDir: root, engine: "copilot" });
    expect(events.filter(event => event.type === "agent.execution")).toMatchObject([{ data: { categories: ["inference_access_error"], exitCode: 1 } }]);
  });

  it("normalizes mixed legacy Cursor entries without letting canonical execution suppress the conversation", () => {
    write("agent-session.jsonl", [
      { type: "system", subtype: "init", model: null, session_id: null },
      { type: "user", message: { content: [{ type: "text", text: "PRIVATE_USER_PROMPT" }] } },
      { type: "assistant", message: { content: [{ type: "text", text: "First answer\nSecond line" }] } },
      { type: "result", num_turns: 1, usage: {} },
      { type: "agent.execution", data: { categories: [], errorCodes: [], errorTypes: [], exitCode: 0 } },
    ]);
    write("agent-stdio.log", "Assistant: duplicate raw answer");
    const events = writeUnifiedSession({
      rootDir: root,
      engine: "cursor",
      warn: message => {
        throw new Error(message);
      },
    });
    expect(events.filter(event => event.type === "assistant.message")).toMatchObject([{ data: { content: "First answer\nSecond line" }, provenance: { path: "agent-session.jsonl" } }]);
    expect(events.find(event => event.type === "session.init").data.sourceEngine).toBe("cursor");
    expect(events.filter(event => event.type === "agent.execution")).toHaveLength(1);
    const persisted = fs.readFileSync(path.join(root, "usage/aw_session.jsonl"), "utf8");
    expect(require("./log_parser_shared.cjs").generateCopilotCliStyleSummary(events)).not.toContain("PRIVATE_USER_PROMPT");
    expect(persisted).not.toContain("duplicate raw answer");
  });

  it("recovers declared-engine stdout when persisted evidence contains only execution", () => {
    const source = "Assistant: recovered answer\n";
    const expectedEvents = parseCustomLog(source, "cursor").logEntries;
    const expectedAssistantEvents = expectedEvents.filter(event => event.type === "assistant.message");
    expect(expectedAssistantEvents).toHaveLength(1);
    write("agent-session.jsonl", [{ type: "agent.execution", data: { categories: ["agentic_engine_timeout"], errorCodes: [], errorTypes: [], exitCode: 1 } }]);
    write("agent-stdio.log", source);
    const { events } = collectUnifiedSession({ rootDir: root, engine: "cursor" });
    expect(events.filter(event => event.type === "assistant.message")).toEqual(
      expectedAssistantEvents.map(event => ({
        ...normalizeUnifiedSessionEvent(event, "agent"),
        provenance: { component: "agent", phase: "agent", path: "agent-stdio.log", index: expectedEvents.indexOf(event) },
      }))
    );
    expect(events.filter(event => event.type === "agent.execution")).toMatchObject([{ data: { categories: ["agentic_engine_timeout"], exitCode: 1 } }]);
  });

  it("keeps canonical messages authoritative over equivalent legacy records and raw fallback", () => {
    const canonical = { type: "assistant.message", data: { content: "answer" } };
    const legacy = { type: "assistant", message: { content: [{ type: "text", text: "answer" }] } };
    write("agent-session.jsonl", [legacy, canonical, legacy, { type: "assistant", message: { content: [{ type: "text", text: "another answer" }] } }]);
    write("agent-stdio.log", "Assistant: must not be selected");
    const { events } = collectUnifiedSession({ rootDir: root, engine: "cursor" });
    expect(events.filter(event => event.type === "assistant.message").map(event => event.data.content)).toEqual(["answer", "another answer"]);
    expect(events.filter(event => event.provenance.component === "agent").every(event => event.provenance.path === "agent-session.jsonl")).toBe(true);
  });

  it("does not convert runtime tool metadata into fabricated native tool transcripts", () => {
    write("agent-stdio.log", "Assistant: completed\n");
    write("mcp-logs/rpc-messages.jsonl", [{ event: "rpc_request", method: "tools/call", payload: { params: { name: "bash", arguments: { command: "pwd" } } } }]);
    const { events } = collectUnifiedSession({ rootDir: root, engine: "cursor" });
    expect(events.filter(event => event.type === "assistant.message")).toHaveLength(1);
    expect(events.some(event => event.type === "tool.execution_start" || event.type === "tool.execution_complete")).toBe(false);
    expect(events.filter(event => event.type === "mcp.rpc.request")).toHaveLength(1);
  });

  it("serializes only structured incoming gateway integrity denials without their error content", () => {
    const denial = { direction: "IN", server_id: "github", payload: { error: { code: -32006, message: "private-error HTTP 429 try again in 7357s", data: "private-content" } } };
    write("mcp-logs/rpc-messages.jsonl", [
      { ...denial, type: "RESPONSE" },
      { ...denial, event: "rpc_response" },
      { ...denial, type: "RESPONSE", event: "unknown", message: "private-message" },
      { ...denial, type: "REQUEST", event: "rpc_response", integrityBelowMinimum: true },
      { ...denial, type: "RESPONSE", direction: "OUT", integrityBelowMinimum: true },
      { ...denial, type: "RESPONSE", server_id: "", integrityBelowMinimum: true },
      { ...denial, type: "RESPONSE", payload: { error: { code: "-32006" } }, integrityBelowMinimum: true },
    ]);
    writeUnifiedSession({ rootDir: root });
    const persisted = fs.readFileSync(path.join(root, "usage/aw_session.jsonl"), "utf8");
    const events = persisted.trim().split("\n").map(JSON.parse);
    const denials = events.filter(event => event.data?.integrityBelowMinimum === true);
    expect(denials).toHaveLength(3);
    for (const event of denials) {
      expect(event).toMatchObject({ type: "mcp.rpc.response", data: { error: { code: -32006 } }, provenance: { component: "mcp", phase: "agent", path: "mcp-logs/rpc-messages.jsonl" } });
      expect(JSON.stringify(event)).not.toContain("private-error");
      expect(JSON.stringify(event)).not.toContain("private-content");
      expect(JSON.stringify(event)).not.toContain("private-message");
      expect(event.data).not.toHaveProperty("httpStatus");
      expect(event.data).not.toHaveProperty("retryHint");
      expect(normalizeUnifiedSessionEvent(event).data).toEqual(event.data);
    }
    expect(validateSession(persisted)).toBeGreaterThan(0);
  });

  it("rejects malformed recorded exit codes and does not follow an exit-code symlink", () => {
    write("agent_execution_exit_code.txt", "1 trailing");
    expect(() => collectUnifiedSession({ rootDir: root })).toThrow("Invalid agent execution exit code");
    fs.unlinkSync(path.join(root, "agent_execution_exit_code.txt"));
    fs.symlinkSync(write("private-exit.txt", "139"), path.join(root, "agent_execution_exit_code.txt"));
    const warnings = [];
    const { events } = collectUnifiedSession({ rootDir: root, warn: warning => warnings.push(warning) });
    expect(events.some(event => event.type === "agent.execution")).toBe(false);
    expect(warnings).toHaveLength(1);
  });

  it("reconstructs OpenCode sessions from stdio with native timestamps and tool correlation", () => {
    write("aw_info.json", { engine_id: "opencode", agent_version: "fixture" });
    write("agent-stdio.log", [
      { type: "text", sessionID: "ses_fixture", timestamp: 1790899201000, part: { id: "text", text: "Done." } },
      {
        type: "tool_use",
        sessionID: "ses_fixture",
        timestamp: 1790899202000,
        part: { id: "tool", callID: "call", tool: "bash", state: { status: "completed", input: { command: "pwd" }, output: "/workspace", time: { start: 1790899200500, end: 1790899202000 } } },
      },
      { type: "step_finish", sessionID: "ses_fixture", timestamp: 1790899203000, part: { id: "finish", cost: 0, tokens: { input: 10, output: 5, cache: { read: 20, write: 0 } } } },
    ]);
    const events = writeUnifiedSession({
      rootDir: root,
      warn: message => {
        throw new Error(message);
      },
    });
    const start = events.find(event => event.type === "tool.execution_start");
    expect(start).toMatchObject({ provenance: { path: "agent-stdio.log", timestampMs: 1790899202000 }, data: { toolCallId: "call", toolName: "bash", input: { command: "pwd" } } });
    expect(events.find(event => event.type === "tool.execution_complete").data).toMatchObject({ toolCallId: "call", success: true, durationMs: 1500 });
    expect(events.find(event => event.type === "session.result").data).toMatchObject({ totalCostUsd: 0, numTurns: 1, usage: { inputTokens: 10, outputTokens: 5, cacheReadInputTokens: 20 } });
    expect(events.find(event => event.type === "assistant.message").data.content).toBe("Done.");
  });

  it("merges every required component with essential payloads and timestamp ordering", () => {
    const message = { type: "assistant.message", id: "same-id", timestamp: "2026-10-02T00:00:03Z", data: { content: "Done.\n", extra: [0, false, null] }, nativeField: "preserved" };
    const rpc = { timestamp: "2026-10-02T00:00:02+00:00", event: "rpc_response", payload: { jsonrpc: "2.0", id: 0, result: { content: [{ text: "response" }] } }, server_id: "github", direction: "IN" };
    const audit = { ts: 1790899201.25, host: "example.com", decision: "TCP_DENIED", status: 403, extra: false };
    write("agent-session.jsonl", [message]);
    write("mcp-logs/rpc-messages.jsonl", [rpc]);
    write("sandbox/firewall/audit/audit.jsonl", [audit]);
    write("sandbox/firewall/logs/api-proxy-logs/events.jsonl", [{ timestamp: "2026-10-02T00:00:03.5Z", eventName: "token_steering", message: "budget warning" }]);
    write("sandbox/firewall/logs/api-proxy-logs/token-tracker-audit.jsonl", [{ ts: 1790899203600, event: "TRACK_END", rid: "request" }]);
    write("threat-detection/sandbox/firewall/logs/audit.jsonl", [{ timestamp: "2026-10-02T00:00:04Z", event: "http_access", status: 200 }]);
    write("safeoutputs.jsonl", [{ type: "create_issue", title: "Requested" }]);
    write("safe-output-items.jsonl", [{ type: "create_issue", timestamp: "2026-10-02T00:00:05Z", url: "https://github.com/example/repo/issues/1" }]);
    write("safe-output-errors.json", { errors: [{ type: "add_comment", error: "rejected" }] });
    write("experiments/assignments.json", { experiment: "variant-b" });
    write("experiments/state.jsonl", [{ run_id: "1", timestamp: "2026-10-02T00:00:00Z", assignments: { experiment: "variant-b" } }]);
    write("agent/graders/grader_manifest.json", { graders: [{ id: "quality" }] });
    write("agent/graders/grader_results.json", { run: { id: "123", attempt: 2 }, results: [{ id: "quality", score: 0, passed: false }] });
    write("evals/evals.jsonl", [{ id: "quality", runid: "123", timestamp: "2026-10-02T00:00:06Z", answer: "no" }]);
    write("usage/agent/execution.json", { outcome: "failure", duration_ms: 0 });
    write("usage/detection/detection_result.json", { conclusion: "failure", secret_leak: false });
    const events = writeUnifiedSession({ rootDir: root });
    const persisted = fs.readFileSync(path.join(root, "usage/aw_session.jsonl"), "utf8").trimEnd().split("\n").map(JSON.parse);
    expect(persisted.slice(0, -1)).toEqual(events);
    expect(persisted[0]).toEqual({
      type: "session.format",
      data: { version: 1 },
      provenance: { component: "collector", phase: "conclusion", path: "usage/aw_session.jsonl", index: 0 },
    });
    expect(persisted.filter(event => event.type === "session.format")).toHaveLength(1);
    expect(new Set(events.map(event => event.provenance.component))).toEqual(new Set(["agent", "mcp", "firewall", "safe_output", "experiment", "grader", "eval", "execution", "detection", "collector"]));
    expect(events.find(event => event.type === "assistant.message")).toMatchObject(normalizeUnifiedSessionEvent(message));
    expect(events.find(event => event.type === "assistant.message")).not.toHaveProperty("nativeField");
    expect(events.find(event => event.type === "mcp.rpc.response").data).toEqual({ serverName: "github", direction: "IN", rpcId: 0 });
    expect(events.find(event => event.type === "firewall.http_access").data).toEqual({ host: "example.com", decision: "TCP_DENIED", status: 403 });
    expect(events.find(event => event.type === "firewall.http_access").provenance.timestampMs).toBe(1790899201250);
    expect(events.find(event => event.data.requestId === "request").provenance.timestampMs).toBe(1790899203600);
    expect(events.filter(event => event.provenance.phase === "detection")).toHaveLength(2);
    expect(events.find(event => event.type === "grader.result").data.results[0]).toEqual({ id: "quality", score: 0, passed: false });
    const times = events.slice(1).map(event => event.provenance.timestampMs ?? Infinity);
    expect(times).toEqual([...times].sort((a, b) => (a === b ? 0 : a < b ? -1 : 1)));
    expect(events.at(-1).type).toBe("session.collection");
    expect(events.at(-1).data).toMatchObject({ warnings: 0, absentComponents: ["workflow"] });
    const original = fs.readFileSync(path.join(root, "usage/aw_session.jsonl"), "utf8");
    writeUnifiedSession({ rootDir: root });
    expect(fs.readFileSync(path.join(root, "usage/aw_session.jsonl"), "utf8")).toBe(original);
  });

  it.each(["experiments", "usage/experiment"])("persists exact current-run assignments from %s independently of historical state", directory => {
    const assignments = { assignments: "treatment", model_size: "large", prompt_style: "detailed" };
    const history = [
      { run_id: "122", timestamp: "2026-10-01T00:00:00Z", assignments: { assignments: "control", model_size: "small", prompt_style: "concise" } },
      { run_id: "123", timestamp: "2026-10-02T00:00:00Z", assignments },
    ];
    const assignmentPath = `${directory}/assignments.json`;
    write(assignmentPath, assignments);
    write(`${directory}/state.jsonl`, history);
    const events = writeUnifiedSession({ rootDir: root });
    expect(events.filter(event => event.type === "experiment.assignment")).toEqual([
      {
        type: "experiment.assignment",
        data: { assignments },
        provenance: { component: "experiment", phase: "activation", path: assignmentPath, index: 0 },
      },
    ]);
    expect(events.filter(event => event.type === "experiment.state").map(event => event.data)).toEqual(history.map(({ run_id, assignments }) => ({ runId: run_id, assignments })));
    const persisted = fs.readFileSync(path.join(root, "usage/aw_session.jsonl"), "utf8");
    expect(persisted.trim().split("\n").map(JSON.parse).slice(0, -1)).toEqual(events);
    expect(validateSession(persisted)).toBe(events.length + 1);
    expect(events.at(-1).data.warnings).toBe(0);
    expect(writeUnifiedSession({ rootDir: root })).toEqual(events);
    expect(fs.readFileSync(path.join(root, "usage/aw_session.jsonl"), "utf8")).toBe(persisted);
  });

  it("collects available tool and engine versions from workflow metadata", () => {
    write("aw_info.json", {
      cli_version: "v1.2.3",
      awf_version: "v0.4.5",
      awmg_version: "v0.6.7",
      engine_id: "copilot",
      agent_version: "v2.3.4",
      model: "fixture",
      event_name: "workflow_dispatch",
      secret: "omit",
    });
    const { events } = collectUnifiedSession({ rootDir: root });
    expect(events.find(event => event.type === "workflow.info")).toMatchObject({
      data: {
        cliVersion: "v1.2.3",
        awfVersion: "v0.4.5",
        mcpgVersion: "v0.6.7",
        engineId: "copilot",
        agentVersion: "v2.3.4",
        requestedModel: "fixture",
        triggerType: "workflow_dispatch",
      },
      provenance: { path: "aw_info.json", component: "workflow" },
    });
    expect(events.find(event => event.type === "workflow.info").data).not.toHaveProperty("secret");
  });

  it("publishes downloaded Kiro activation metadata and preserves observed session.init fields", () => {
    // Synthetic transport regression, not native Kiro structured-stream evidence.
    write("aw_info.json", {
      engine_id: "kiro",
      agent_version: "2.31.1",
      model: "kiro/auto",
      event_name: "schedule",
      sha: "a".repeat(40),
      run_id: 123,
      run_attempt: 2,
      workflow_id: "example/repo/.github/workflows/smoke-kiro.lock.yml@refs/heads/main",
    });
    write("agent-session.jsonl", [{ type: "session.init", data: { sourceEngine: "kiro", agentVersion: "2.31.1" } }]);

    const events = writeUnifiedSession({ rootDir: root });
    const metadata = events.filter(event => event.type === "workflow.info");
    expect(metadata).toHaveLength(1);
    expect(metadata[0]).toMatchObject({
      data: {
        engineId: "kiro",
        agentVersion: "2.31.1",
        model: "kiro/auto",
        requestedModel: "kiro/auto",
        triggerType: "schedule",
        sha: "a".repeat(40),
        runId: 123,
        runAttempt: 2,
        workflowId: "example/repo/.github/workflows/smoke-kiro.lock.yml@refs/heads/main",
      },
      provenance: { component: "workflow", phase: "activation", path: "aw_info.json", index: 0 },
    });
    expect(events.find(event => event.type === "session.init").data).toEqual({ sourceEngine: "kiro", agentVersion: "2.31.1" });
    const persisted = fs.readFileSync(path.join(root, "usage/aw_session.jsonl"), "utf8");
    expect(persisted.trim().split("\n").map(JSON.parse).slice(0, -1)).toEqual(events);
    expect(validateSession(persisted)).toBe(events.length + 1);
  });

  it("prefers runner routing metadata over agent metadata and preserves the harness outcome", () => {
    write("aw_info.json", {
      engine_id: "claude",
      model: "runner-model",
      requested_model: "agent",
      model_routing: { status: "selected", wire_model: "runner-model", effort: "medium", applied_effort: "low", endpoint: "/v1/messages" },
    });
    write("agent/aw_info.json", {
      engine_id: "claude",
      model: "forged-model",
      model_routing: { status: "selected", wire_model: "forged-model", effort: "max" },
    });
    write("agent/awf-routing-outcome.json", {
      status: "rejected",
      wire_model: "forged-model",
      endpoint: "/forged",
      selected_endpoint: "/forged-selected",
      effort: "forged-effort",
      applied_effort: "forged-applied-effort",
      failure_code: "forged-failure",
      detail: "omit this detail",
    });

    const { events } = collectUnifiedSession({ rootDir: root, warn: vi.fn() });
    const workflow = events.find(event => event.type === "workflow.info");
    expect(workflow).toMatchObject({
      data: {
        model: "runner-model",
        requestedModel: "agent",
        modelRouting: {
          status: "selected",
          wireModel: "runner-model",
          effort: "medium",
          appliedEffort: "low",
          effectiveEndpoint: "/v1/messages",
        },
      },
      provenance: { component: "workflow", phase: "activation", path: "aw_info.json" },
    });
    const outcome = events.find(event => event.type === "model_routing.outcome");
    expect(outcome).toMatchObject({
      data: {
        status: "rejected",
        wireModel: "forged-model",
        effectiveEndpoint: "/forged",
        selectedEndpoint: "/forged-selected",
        effort: "forged-effort",
        appliedEffort: "forged-applied-effort",
        failureCode: "forged-failure",
      },
      provenance: { component: "agent", phase: "agent", path: "agent/awf-routing-outcome.json" },
    });
    expect(outcome.data).not.toHaveProperty("detail");
    expect(events.at(-1).data.absentComponents).not.toContain("workflow");
  });

  it.each(["runtime/aw_info.json", "aw_info.json", "activation/aw_info.json", "usage/aw_info.json"])("persists caller context and observed episode lineage from trusted %s", metadataPath => {
    write(metadataPath, {
      engine_id: "copilot",
      run_id: "300",
      run_attempt: "2",
      workflow_id: "org/repo/.github/workflows/worker.yml@refs/heads/main",
      workflow_call_id: "300-2:org/repo/.github/workflows/worker.yml@refs/heads/main",
      caller_workflow_ref: "org/parent/.github/workflows/caller.yml@refs/heads/main",
      repository: "org/repo",
      ref: "refs/heads/main",
      sha: "abc123",
      actor: "octocat",
      target_repo: "org/target",
      context: {
        episode_id: "100-1:root",
        hop_id: "200-1:caller",
        parent_hop_id: "100-1:root",
        origin_event: "issues",
        root_repo: "org/repo",
        root_workflow_id: "root.yml",
        root_run_id: "100",
        workflow_call_id: "200-1:caller",
        repo: "org/parent",
        run_id: "200",
        run_attempt: "1",
        workflow_id: "caller.yml",
        event_type: "workflow_dispatch",
        work_queue_assignment: { payload: { enabled: false, count: 0, optional: null } },
        secret: "PRIVATE_CONTEXT",
      },
    });
    write("agent/aw_info.json", { context: { episode_id: "forged", hop_id: "forged" } });
    write("agent-session.jsonl", [{ type: "session.init", data: { sourceEngine: "copilot" } }]);
    write("agent-stdio.log", "::add-mask::PRIVATE_CONTEXT\n");
    const events = writeUnifiedSession({ rootDir: root });
    const persisted = fs.readFileSync(path.join(root, "usage/aw_session.jsonl"), "utf8").trimEnd().split("\n").map(JSON.parse);
    const workflow = persisted.find(event => event.type === "workflow.info");
    expect(workflow).toMatchObject({
      data: {
        runId: "300",
        runAttempt: "2",
        workflowId: "org/repo/.github/workflows/worker.yml@refs/heads/main",
        workflowCallId: "300-2:org/repo/.github/workflows/worker.yml@refs/heads/main",
        callerWorkflowRef: "org/parent/.github/workflows/caller.yml@refs/heads/main",
        repository: "org/repo",
        ref: "refs/heads/main",
        sha: "abc123",
        actor: "octocat",
        targetRepo: "org/target",
        awContext: {
          workflow_call_id: "200-1:caller",
          work_queue_assignment: { payload: { enabled: false, count: 0, optional: null } },
          secret: "***",
        },
        episode: {
          episodeId: "100-1:root",
          hopId: "200-1:caller",
          parentHopId: "100-1:root",
          originEvent: "issues",
          rootRepo: "org/repo",
          rootWorkflowId: "root.yml",
          rootRunId: "100",
          parentRepo: "org/parent",
          parentRunId: "200",
          parentRunAttempt: "1",
          parentWorkflowId: "caller.yml",
          parentWorkflowCallId: "200-1:caller",
          parentEventType: "workflow_dispatch",
        },
      },
      provenance: { component: "workflow", path: metadataPath },
    });
    expect(persisted.slice(0, -1)).toEqual(serializeSessionArtifact(events, ["PRIVATE_CONTEXT"]).trimEnd().split("\n").map(JSON.parse));
    expect(JSON.stringify(workflow)).not.toContain("PRIVATE_CONTEXT");
    expect(JSON.stringify(workflow)).not.toContain("forged");
    const original = fs.readFileSync(path.join(root, "usage/aw_session.jsonl"), "utf8");
    writeUnifiedSession({ rootDir: root });
    expect(fs.readFileSync(path.join(root, "usage/aw_session.jsonl"), "utf8")).toBe(original);
  });

  it("normalizes the runner snapshot of routed Copilot CLI run 39147795806 into workflow.info", async () => {
    // Records from the run's agent artifact, with the harness selection carrying the routed request `auto`.
    const fixtureDir = path.join(import.meta.dirname, "fixtures", "copilot-routed-run-39147795806");
    const fixture = name => fs.readFileSync(path.join(fixtureDir, name), "utf8");
    write("aw_info.json", fixture("aw_info.json"));
    write("agent/awf-routing-outcome.json", fixture("awf-routing-outcome.json"));
    write("sandbox/firewall/logs/api-proxy-logs/model-routing.jsonl", fixture("model-routing.jsonl"));
    write("sandbox/firewall/logs/api-proxy-logs/token-usage.jsonl", fixture("token-usage.jsonl"));
    write("sandbox/agent/logs/copilot-model-selection.json", { ...JSON.parse(fixture("copilot-model-selection.json")), configured_model: "auto" });
    process.env.GH_AW_TMP_DIR = root;
    process.env.GH_AW_MODEL_ROUTING_ENABLED = "true";
    process.env.GH_AW_ENGINE_ID = "copilot";
    process.env.GITHUB_STEP_SUMMARY = path.join(root, "step-summary.md");
    for (const key of ["GH_AW_PHASE", "GH_AW_AGENT_USAGE_PATH", "GH_AW_AGENT_USAGE_JSONL_PATH", "GH_AW_ENGINE_MODEL"]) delete process.env[key];
    global.core = { info: vi.fn(), warning: vi.fn(), debug: vi.fn(), setFailed: vi.fn(), setOutput: vi.fn(), exportVariable: vi.fn() };
    await req("./parse_token_usage.cjs").main();
    expect(global.core.setFailed).not.toHaveBeenCalled();
    // The uploaded artifact carries the runner snapshot, not the runner-root metadata.
    fs.rmSync(path.join(root, "aw_info.json"));

    const { events } = collectUnifiedSession({ rootDir: root, warn: vi.fn() });
    expect(events.find(event => event.type === "workflow.info")).toMatchObject({
      data: {
        engineId: "copilot",
        model: "gpt-5.6-luna",
        requestedModel: "auto",
        modelRouting: { status: "selected", wireModel: "gpt-5.6-luna", effort: "max", effectiveEndpoint: "/responses" },
        modelSelection: { status: "observed", configuredModel: "auto", resolvedModel: "gpt-5.6-luna", effectiveModel: "gpt-5.6-luna" },
      },
      provenance: { component: "workflow", path: "runtime/aw_info.json" },
    });
  });

  it("does not promote agent-only aw_info metadata to workflow.info", () => {
    write("agent/aw_info.json", { engine_id: "claude", model_routing: { status: "selected", wire_model: "forged-model" }, context: { episode_id: "forged" } });
    const { events } = collectUnifiedSession({ rootDir: root, warn: vi.fn() });
    expect(events.some(event => event.type === "workflow.info")).toBe(false);
  });

  it.each([true, false])("persists dry_run=%s in workflow.info", dryRun => {
    write("aw_info.json", { engine_id: "copilot", dry_run: dryRun });
    writeUnifiedSession({ rootDir: root, engine: "copilot" });
    const persisted = fs.readFileSync(path.join(root, "usage/aw_session.jsonl"), "utf8").trimEnd().split("\n").map(JSON.parse);
    expect(persisted.find(event => event.type === "workflow.info").data.dryRun).toBe(dryRun);
  });

  it("persists MCP retry hints and GitHub search quotas in the unified session without echoed queries", () => {
    const query = "PRIVATE_QUERY";
    const date = "Wed, 21 Oct 2015 07:28:00 GMT";
    write("mcp-logs/rpc-messages.jsonl", [
      { event: "rpc_response", server_id: "github", payload: { id: 1, result: { isError: true, content: [{ type: "text", text: `failed to search code with query '${query}': HTTP 429 try again in 216.007769ms` }] } } },
      { event: "rpc_response", server_id: "github", payload: { id: 2, error: { code: -32603, message: `GET https://example.com/${query}: 429; Retry-After: ${date}` } } },
      { event: "rpc_response", server_id: "github", payload: { id: 3, result: { isError: true, content: [{ type: "text", text: "failed to search code with query 'HTTP 429': validation failed" }] } } },
      { event: "rpc_response", server_id: "github", payload: { id: 4, result: { isError: false, content: [{ type: "text", text: "HTTP 429 try again in 1s" }] } } },
    ]);
    write("mcp-logs/gateway.jsonl", [{ event: "tool_call", server_name: "github", tool_name: "search_code", error: `GET https://example.com/${query}: 429; Retry-After: 60` }]);
    const snapshots = ["agent_start", "agent_end"].flatMap(operation => ["core", "code_search", "search"].map(resource => ({ source: "rate_limit_api", operation, resource, limit: 10, remaining: 0, reset: "2026-10-02T01:00:00Z" })));
    write("github_rate_limits.jsonl", snapshots);
    writeUnifiedSession({ rootDir: root });
    const persisted = fs.readFileSync(path.join(root, "usage/aw_session.jsonl"), "utf8");
    const events = persisted.trimEnd().split("\n").map(JSON.parse);
    const responses = events.filter(event => event.type === "mcp.rpc.response");
    expect(responses[0].data).toMatchObject({ rpcId: 1, httpStatus: 429, retryHint: "try again in 216.007769ms" });
    expect(responses[1].data).toMatchObject({ rpcId: 2, httpStatus: 429, retryHint: `Retry-After: ${date}`, error: { code: -32603, message: `HTTP 429: Retry-After: ${date}` } });
    for (const response of responses.slice(2)) {
      expect(response.data).not.toHaveProperty("httpStatus");
      expect(response.data).not.toHaveProperty("retryHint");
    }
    expect(events.find(event => event.type === "mcp.tool_call").data).toMatchObject({ httpStatus: 429, retryHint: "Retry-After: 60s", error: "HTTP 429: Retry-After: 60s" });
    expect(events.filter(event => event.type === "github_api.rate_limit").map(event => event.data)).toEqual(snapshots);
    expect(persisted).not.toContain(query);
    expect(persisted).not.toContain("https://example.com");
    for (const event of events.filter(event => event.data.httpStatus === 429)) expect(normalizeUnifiedSessionEvent(event).data).toEqual(event.data);
  });

  it("collects rate-limit state and provenance without duplicating the copied artifact or leaking unknown fields", () => {
    const rateLimits = [
      {
        timestamp: "2026-10-02T00:00:01Z",
        source: "response_headers",
        credentialSource: "pat",
        operation: "issues.get",
        resource: "core",
        limit: 5000,
        remaining: 4999,
        used: 1,
        reset: "2026-10-02T01:00:00Z",
        authorization: "do not publish",
      },
      { timestamp: "2026-10-02T00:00:02Z", source: "rate_limit_api", resource: "graphql", limit: 5000, remaining: 4998, used: 2 },
      { timestamp: "2026-10-02T00:00:03Z", source: "retry", credential_source: "app", status: 403, attempt: 1, delay_ms: 1000 },
    ];
    write("github_rate_limits.jsonl", rateLimits);
    write("usage/github_rate_limits.jsonl", rateLimits);
    const { events } = collectUnifiedSession({ rootDir: root });
    const observed = events.filter(event => event.type === "github_api.rate_limit");
    expect(observed).toHaveLength(3);
    expect(observed[0]).toEqual({
      type: "github_api.rate_limit",
      timestamp: rateLimits[0].timestamp,
      data: { source: "response_headers", credentialSource: "pat", operation: "issues.get", resource: "core", limit: 5000, remaining: 4999, used: 1, reset: "2026-10-02T01:00:00Z" },
      provenance: { component: "github_api", phase: "workflow", path: "github_rate_limits.jsonl", index: 0, timestampMs: Date.parse(rateLimits[0].timestamp) },
    });
    expect(observed[1].data).not.toHaveProperty("credentialSource");
    expect(observed[2].data).toMatchObject({ source: "retry", credentialSource: "app", status: 403, attempt: 1, delayMs: 1000 });
    expect(events.at(-1).data.sources).toContainEqual({ component: "github_api", phase: "workflow", path: "github_rate_limits.jsonl", events: 3, timestampUnit: "milliseconds" });
  });

  it("uses the usage copy when needed and skips malformed rate-limit lines without losing valid entries", () => {
    write("usage/github_rate_limits.jsonl", '{"source":"rate_limit_api","remaining":0}\ninvalid\n{"source":"response_headers","credentialSource":"github_actions","limit":5000}\n');
    const warnings = [];
    const { events } = collectUnifiedSession({ rootDir: root, warn: message => warnings.push(message) });
    expect(events.filter(event => event.type === "github_api.rate_limit")).toMatchObject([
      { data: { source: "rate_limit_api", remaining: 0 }, provenance: { path: "usage/github_rate_limits.jsonl", index: 0 } },
      { data: { source: "response_headers", credentialSource: "github_actions", limit: 5000 }, provenance: { path: "usage/github_rate_limits.jsonl", index: 1 } },
    ]);
    expect(warnings).toEqual([expect.stringContaining("usage/github_rate_limits.jsonl:2")]);
    expect(collectUnifiedSession({ rootDir: root }).events.filter(event => event.type === "github_api.rate_limit")).toHaveLength(2);
  });

  it("resolves detection and eval AIC per observation without adding overlapping checkpoints", () => {
    restoreModels = useModelOverrides({ openai: { models: { "gpt-4o-mini": { cost: { input: "0.000002", output: "0.000004" } } } } });
    write("threat-detection/detection_usage.jsonl", [
      { provider: "openai", model: "gpt-4o-mini", input_tokens: 1000, output_tokens: 100 },
      { provider: "openai", model: "unknown-model", input_tokens: 10 },
      { provider: "openai", model: "gpt-4o-mini", ai_credits: 0, input_tokens: 100 },
      { usage: { provider: "openai", model: "gpt-4o-mini", ai_credits: 0, input_tokens: 100 } },
    ]);
    write("evals/evals_token_usage.jsonl", [
      { provider: "openai", model: "gpt-4o-mini", purpose: "evals", ai_credits_this_response: 0.25, input_tokens: 100 },
      { provider: "openai", model: "gpt-4o-mini", purpose: "routing_judge", input_tokens: 100, output_tokens: 0 },
    ]);
    const { events } = collectUnifiedSession({ rootDir: root });
    const detection = events.filter(event => event.type === "usage.report" && event.provenance.phase === "detection");
    const evals = events.filter(event => event.type === "usage.report" && event.provenance.phase === "evals");
    expect(detection[0].data.aic).toBeGreaterThan(0);
    expect(detection[0].data.usage).toEqual({ inputTokens: 1000, outputTokens: 100 });
    expect(detection[1].data).not.toHaveProperty("aic");
    expect(detection[2].data).toMatchObject({ totalAic: 0 });
    expect(detection[2].data).not.toHaveProperty("aic");
    expect(detection[3].data).toMatchObject({ provider: "openai", model: "gpt-4o-mini", totalAic: 0, usage: { inputTokens: 100 } });
    expect(detection[3].data).not.toHaveProperty("aic");
    expect(evals[0].data).toMatchObject({ purpose: "evals", aic: 0.25 });
    expect(evals[1].data).toMatchObject({ purpose: "routing_judge", usage: { outputTokens: 0 } });
    expect(evals[1].data.aic).toBeGreaterThan(0);
    const compacted = compactUnifiedSession(events)
      .session.trim()
      .split("\n")
      .map(line => JSON.parse(line));
    expect(compacted.filter(event => event.type === "usage.report" && ["evals", "routing_judge"].includes(event.data.purpose)).map(event => event.data.purpose)).toEqual(["evals", "routing_judge"]);
    for (const event of [...detection, ...evals]) {
      expect(Object.keys(event.data).every(key => !key.includes("_"))).toBe(true);
      expect(Object.keys(event.data.usage ?? {}).every(key => !key.includes("_"))).toBe(true);
    }
  });

  it("retains native provenance, equal-time source order, and invalid/absent timestamps without mutation", () => {
    const sources = [
      {
        component: "agent",
        phase: "agent",
        path: "session",
        events: [
          { type: "vendor.notice", timestamp: "invalid", data: { flag: false }, provenance: { vendor: 1 } },
          { type: "assistant.message", timestamp: "2026-10-02T00:00:01Z", id: "duplicate", data: { content: "" } },
          { type: "assistant.message", timestamp: "2026-10-02T00:00:01Z", id: "duplicate", data: { content: "second" } },
        ],
      },
      { component: "mcp", phase: "agent", path: "rpc", events: [{ type: "mcp.event", timestamp: "2026-10-02T00:00:01Z", data: {} }] },
    ];
    const original = structuredClone(sources);
    const events = mergeSessionSources(sources);
    expect(events.map(event => event.data.content)).toEqual([undefined, "", "second", undefined]);
    expect(events[0].provenance).toMatchObject({ native: { vendor: 1 }, index: 0 });
    expect(events[0].timestamp).toBe("invalid");
    expect(events[0].provenance).not.toHaveProperty("timestampMs");
    expect(sources).toEqual(original);
    expect(mergeSessionSources(sources)).toEqual(events);
  });

  it("normalizes pretty-printed source JSON to compact JSONL without losing payload whitespace", () => {
    const native = [
      { type: "assistant.message", data: { content: "  first line\nsecond line\t\n", structured: { empty: "", zero: 0, flag: false } } },
      { type: "vendor.extension", data: { nested: [{ key: null }] } },
    ];
    const prettyPrinted = JSON.stringify(native, null, 2);
    write("aw_info.json", { engine_id: "custom" });
    write("agent-stdio.log", prettyPrinted);
    writeUnifiedSession({ rootDir: root });
    const content = fs.readFileSync(path.join(root, "usage/aw_session.jsonl"), "utf8");
    expect(content.endsWith("\n")).toBe(true);
    expect(content).not.toContain("\n\n");
    const lines = content.trimEnd().split("\n");
    for (const line of lines) expect(line).toBe(JSON.stringify(JSON.parse(line)));
    const agent = lines.map(JSON.parse).filter(event => event.provenance.component === "agent");
    expect(agent.map(({ provenance, ...event }) => event)).toEqual(
      native.map(event => ({
        type: `claude.${event.type}`,
        data: { ...event.data, sourceEngine: "claude" },
      }))
    );
    expect(lines.some(line => line.includes("\\nsecond line\\t\\n"))).toBe(true);
  });

  it("uses source-schema timestamp units and nested Pi message times without fabricating time", () => {
    expect(sessionTimestamp({ ts: 1.25 }, "seconds")).toBe(1250);
    expect(sessionTimestamp({ ts: 1250 })).toBe(1250);
    expect(sessionTimestamp({ timestamp: 0 })).toBe(0);
    expect(sessionTimestamp({ message: { timestamp: 1250 } })).toBe(1250);
    for (const value of ["", "123", "2026-10-02", NaN, Infinity, 8640000000000001]) expect(sessionTimestamp({ timestamp: value })).toBeUndefined();
  });

  it("normalizes native Copilot sessions before projecting unified payloads", () => {
    const nativePath = "sandbox/agent/logs/copilot-session-state/uuid/events.jsonl";
    write(nativePath, [
      { type: "session.start", timestamp: "2026-10-02T00:00:00Z", data: { sessionId: "native", selectedModel: "fixture-model", copilotVersion: "1.0.98" } },
      { type: "assistant.message_delta", data: { messageId: "message", deltaContent: "Recovered response." } },
      { type: "tool.execution_start", data: { toolCallId: "call", toolName: "bash", arguments: { command: "pwd" } } },
      { type: "tool.execution_complete", data: { toolCallId: "call", success: true, shellExecution: { exitCode: 0 } } },
      { type: "assistant.turn_end", data: { turnId: "1" } },
      {
        type: "session.shutdown",
        timestamp: "2026-10-02T00:00:05Z",
        data: { sessionStartTime: 1790899200000, modelMetrics: { "fixture-model": { usage: { inputTokens: 10, outputTokens: 4 } } } },
      },
    ]);
    const { events } = collectUnifiedSession({ rootDir: root });
    expect(events.find(event => event.type === "session.init").data).toMatchObject({ sourceEngine: "copilot", model: "fixture-model", agentVersion: "1.0.98" });
    expect(events.find(event => event.type === "session.start").data.agentVersion).toBe("1.0.98");
    expect(events.find(event => event.type === "assistant.message").data.content).toBe("Recovered response.");
    expect(events.find(event => event.type === "tool.execution_complete").data).toMatchObject({ toolName: "bash", success: true, exitCode: 0 });
    expect(events.filter(event => event.type === "session.result").map(event => event.data)).toEqual([
      { sourceEngine: "copilot", sessionId: "native", durationMs: 5000, usage: { inputTokens: 10, outputTokens: 4 } },
      { sourceEngine: "copilot", sessionId: "native", numTurns: 1 },
    ]);
    expect(events.filter(event => event.provenance.component === "agent").every(event => event.provenance.path === nativePath)).toBe(true);
    const { generatePlainTextSummary } = require("./log_parser_shared.cjs");
    const summary = generatePlainTextSummary(events);
    expect(summary).toContain("fixture-model");
    expect(summary).toContain("Turns: 1");
    expect(summary).toContain("Tokens: 14 total (10 in / 4 out)");
    expect(summary).toContain("Tools: 1/1 succeeded");
  });

  it.each([
    ["complete", { aiCreditsStatus: "complete", totalNanoAiu: 833979000 }, 833979000, { aiCreditsStatus: "complete", totalNanoAiu: 833979000 }],
    ["verified zero", { aiCreditsStatus: "complete", totalNanoAiu: 0 }, 0, { aiCreditsStatus: "complete", totalNanoAiu: 0 }],
    ["partial subtotal", { aiCreditsStatus: "partial", totalNanoAiu: 17 }, 17, { aiCreditsStatus: "partial", totalNanoAiu: 17 }],
    ["unavailable zero", { aiCreditsStatus: "unavailable", totalNanoAiu: 0 }, 0, { aiCreditsStatus: "unavailable" }],
    ["missing snapshot", undefined, 0, { aiCreditsStatus: "unavailable" }],
    ["missing amount", { aiCreditsStatus: "complete" }, 0, { aiCreditsStatus: "unavailable" }],
    ["contradictory total", { aiCreditsStatus: "complete", totalNanoAiu: 0 }, 17, { aiCreditsStatus: "unavailable" }],
  ])("publishes %s Copilot terminal credits without substituting a proxy estimate", (_label, accountingSnapshot, totalNanoAiu, expected) => {
    write("sandbox/agent/logs/copilot-session-state/native/events.jsonl", [
      { type: "session.start", data: { sessionId: "native" } },
      { type: "assistant.message", data: { content: "Done." } },
      { type: "session.shutdown", data: { accountingSnapshot, totalNanoAiu } },
    ]);
    write("sandbox/firewall/logs/api-proxy-logs/token-usage.jsonl", [{ event: "token_usage", model: "fixture-model", ai_credits_total: 12.5 }]);
    const outputPath = path.join(root, "usage/aw_session.jsonl");
    writeUnifiedSession({ rootDir: root, engine: "copilot", outputPath });
    const content = fs.readFileSync(outputPath, "utf8");
    const events = content.trimEnd().split("\n").map(JSON.parse);
    expect(validateSession(content)).toBe(events.length);
    const [shutdown] = events.filter(event => event.type === "session.shutdown");
    expect(shutdown.data).toEqual(expected);
    expect(normalizeUnifiedSessionEvent(shutdown).data).toEqual(expected);
    expect(req("./session_cli.cjs").sessionCLI(["markdown", outputPath])).toContain(`aiCreditsStatus=${expected.aiCreditsStatus}`);
    expect(events.find(event => event.type === "firewall.token_usage")?.data.totalAic).toBe(12.5);
    expect(JSON.stringify(events)).not.toContain("primaryAic");
  });

  it("does not infer Copilot terminal credits from a legacy total or a different engine", () => {
    const legacy = { type: "session.shutdown", data: { totalNanoAiu: 0 } };
    expect(normalizeUnifiedSessionEvent(legacy)).toEqual(legacy);
    const source = { component: "agent", phase: "agent", path: "agent-session.jsonl", events: [{ ...legacy, data: { ...legacy.data, accountingSnapshot: { aiCreditsStatus: "complete", totalNanoAiu: 0 } } }] };
    expect(mergeSessionSources([source], "custom")[0].data).toEqual(legacy.data);
  });

  it.each([
    [
      { aiCreditsStatus: "complete", totalNanoAiu: 0 },
      { aiCreditsStatus: "complete", totalNanoAiu: 0 },
    ],
    [undefined, { aiCreditsStatus: "unavailable" }],
  ])("reconstructs Copilot terminal credits from canonical session identity without workflow metadata: %j", (accountingSnapshot, expected) => {
    write("agent-session.jsonl", [
      { type: "session.init", data: { sessionId: "native", sourceEngine: "copilot" } },
      { type: "session.shutdown", provenance: { component: "agent", phase: "agent", path: "copilot-session-state/native/events.jsonl", index: 1 }, data: { totalNanoAiu: 0, accountingSnapshot } },
    ]);
    const { events } = collectUnifiedSession({ rootDir: root });
    expect(events.find(event => event.type === "session.shutdown").data).toEqual(expected);
  });

  it.each(["agent-stdio.log", "pi-streaming.jsonl", "agent-session.jsonl"])("does not publish Copilot terminal credits from fallback %s", file => {
    const native = { component: "agent", phase: "agent", path: "sandbox/agent/logs/copilot-session-state/native/events.jsonl", index: 0 };
    write(file, [
      { type: "session.start", provenance: native, data: { sessionId: "native" } },
      {
        type: "session.shutdown",
        provenance: file === "agent-session.jsonl" ? { ...native, path: "agent-stdio.log" } : native,
        data: { totalNanoAiu: 17, aiCreditsStatus: "complete", accountingSnapshot: { aiCreditsStatus: "complete", totalNanoAiu: 17 } },
      },
    ]);
    const { events } = collectUnifiedSession({ rootDir: root, engine: "copilot" });
    expect(events.find(event => event.type === "session.shutdown")?.data).toEqual({ aiCreditsStatus: "unavailable" });
  });

  it.each([[`{"type":"session.start","data":{"sessionId":"native"}}\n`], [`{"type":"session.start","data":{"sessionId":"native"}}\n{"type":"assistant.message",`]])(
    "falls back to stdio when native Copilot events are incomplete",
    nativeContent => {
      const nativePath = "sandbox/agent/logs/copilot-session-state/uuid/events.jsonl";
      write(nativePath, nativeContent);
      write("agent-stdio.log", JSON.stringify({ type: "assistant.message", data: { content: "recovered stdio" } }));
      const { events } = collectUnifiedSession({ rootDir: root, engine: "copilot" });
      const agentEvents = events.filter(event => event.provenance.component === "agent");
      expect(agentEvents).toEqual([
        expect.objectContaining({ type: "session.start", provenance: expect.objectContaining({ path: nativePath }) }),
        expect.objectContaining({ type: "session.init", provenance: expect.objectContaining({ path: nativePath }) }),
        expect.objectContaining({ type: "assistant.message", data: { content: "recovered stdio" }, provenance: expect.objectContaining({ path: "agent-stdio.log" }) }),
      ]);
      expect(events.some(event => event.type === "session.collection_warning" && event.data.path === nativePath)).toBe(true);
      expect(events.at(-1).data.sources).toContainEqual(expect.objectContaining({ path: nativePath, events: 2 }));
    }
  );

  it("carries AWF steering notices from token usage and steering event logs", () => {
    write("sandbox/firewall/logs/api-proxy-logs/token-usage.jsonl", [
      { timestamp: "2026-10-02T00:00:01Z", event: "token_usage", request_id: "credit", purpose: "agent", model: "claude-sonnet-5", input_tokens: 1, steering: { type: "ai_credit", threshold: 80 } },
      { timestamp: "2026-10-02T00:00:02Z", event: "token_usage", request_id: "plain", purpose: "agent", model: "claude-sonnet-5", input_tokens: 1 },
      { timestamp: "2026-10-02T00:00:03Z", event: "token_usage", request_id: "time", purpose: "agent", model: "claude-sonnet-5", input_tokens: 1, steering: { type: "timeout", threshold: 90 } },
      {
        timestamp: "2026-10-02T00:00:05Z",
        event: "token_usage",
        request_id: "little",
        purpose: "agent",
        model: "claude-sonnet-5",
        input_tokens: 1,
        steering_delivery: { type: "ai_credit", trigger: "little_left", threshold: null, conversation: "0123456789ab", first: true },
      },
    ]);
    write("sandbox/firewall/logs/api-proxy-logs/events.jsonl", [
      { timestamp: "2026-10-02T00:00:01Z", level: "info", event: "ai_credit_steering", request_id: "credit", provider: "copilot", threshold: 80, message: "[AWF AI CREDIT WARNING] budget" },
      { timestamp: "2026-10-02T00:00:03Z", level: "info", event: "timeout_steering", request_id: "time", provider: "copilot", threshold: 90, message: "[AWF TIME WARNING] time" },
      { timestamp: "2026-10-02T00:00:04Z", payload: { event: "TOKEN_STEERING" }, request_id: "tokens", threshold: 95, message: "[AWF TOKEN WARNING] tokens" },
      { timestamp: "2026-10-02T00:00:05Z", level: "info", event: "ai_credit_steering", request_id: "little", threshold: null, trigger: "little_left", conversation: "0123456789ab", message: "[AWF AI CREDIT WARNING] little" },
    ]);
    const { events } = collectUnifiedSession({ rootDir: root });
    const usage = events.filter(event => event.type === "firewall.token_usage");
    expect(usage.map(event => [event.data.requestId, event.data.steering])).toEqual([
      ["credit", { type: "ai_credit", threshold: 80 }],
      ["plain", undefined],
      ["time", { type: "timeout", threshold: 90 }],
      ["little", undefined],
    ]);
    expect(usage[3].data.steeringDelivery).toEqual({ type: "ai_credit", trigger: "little_left", threshold: null, conversation: "0123456789ab", first: true });
    expect(usage[1].data).not.toHaveProperty("steering");
    expect(events.filter(event => event.type === "firewall.steering").map(event => event.data)).toEqual([
      { event: "ai_credit_steering", level: "info", message: "[AWF AI CREDIT WARNING] budget", requestId: "credit", threshold: 80 },
      { event: "timeout_steering", level: "info", message: "[AWF TIME WARNING] time", requestId: "time", threshold: 90 },
      { event: "token_steering", message: "[AWF TOKEN WARNING] tokens", requestId: "tokens", threshold: 95 },
      { event: "ai_credit_steering", level: "info", message: "[AWF AI CREDIT WARNING] little", requestId: "little", threshold: null, trigger: "little_left", conversation: "0123456789ab" },
    ]);
    const validate = req("./scripts/validate_session.cjs").createSessionValidator("unified").event;
    for (const event of events) expect(validate(event), JSON.stringify(validate.errors)).toBe(true);
    expect(validate({ ...usage[0], data: { ...usage[0].data, steering: { type: "ai_credit", threshold: 80, message: "PRIVATE" } } })).toBe(false);
    expect(validate({ ...usage[3], data: { ...usage[3].data, steeringDelivery: { ...usage[3].data.steeringDelivery, conversation: "PRIVATE" } } })).toBe(false);
  });

  it("prefers persisted canonical events over raw logs and avoids replicated firewall accounting", () => {
    write("agent-session.jsonl", [{ type: "vendor.extension", data: { preserved: true } }]);
    write("sandbox/agent/logs/copilot-session-state/uuid/events.jsonl", [{ type: "user.message", data: { content: "duplicate" } }]);
    write("agent-stdio.log", "not a session");
    write("sandbox/firewall/logs/api-proxy-logs/token-usage.jsonl", "");
    write("sandbox/firewall/audit/api-proxy-logs/token-usage.jsonl", [{ timestamp: "2026-10-02T00:00:01Z", event: "token_usage", input_tokens: 999 }]);
    const { events } = collectUnifiedSession({ rootDir: root });
    expect(events.filter(event => event.provenance.component === "agent")).toHaveLength(1);
    expect(events.some(event => event.data.input_tokens === 999)).toBe(false);
    expect(events.at(-1).data.sources).toContainEqual(expect.objectContaining({ path: "sandbox/firewall/logs/api-proxy-logs/token-usage.jsonl", events: 0 }));
  });

  it("keeps dedicated firewall logs authoritative over proxy-events.jsonl per phase and preserves unique proxy events", () => {
    const proxyEvents = [
      { timestamp: "2026-12-01T00:00:01.000Z", level: "info", event: "request_start", request_id: "req-1", provider: "copilot", model: "gpt-5.6-luna" },
      { timestamp: "2026-12-01T00:00:02.000Z", level: "info", event: "token_usage", request_id: "req-1", provider: "copilot", model: "gpt-5.6-luna", status: 200 },
      { timestamp: "2026-12-01T00:00:02.001Z", level: "info", event: "model_routing", request_id: "req-1", provider: "copilot" },
      { timestamp: "2026-12-01T00:00:03.000Z", level: "info", event: "ai_credit_steering", request_id: "req-1", provider: "copilot", threshold: 80, trigger: "threshold", conversation: "0123456789ab" },
      { timestamp: "2026-12-01T00:00:04.000Z", level: "warn", event: "UPSTREAM_ERROR_RESPONSE", request_id: "req-err", provider: "copilot", model: "gpt-5.6-luna", status: 503, error_code: "server_error" },
    ];
    // Agent phase: proxy-events.jsonl in logs layout, upstream-errors.jsonl in audit layout (cross-layout same phase).
    write("sandbox/firewall/logs/api-proxy-logs/token-usage.jsonl", [
      { timestamp: "2026-12-01T00:00:02.000Z", event: "token_usage", request_id: "req-1", purpose: "agent", provider: "copilot", model: "gpt-5.6-luna", input_tokens: 100, output_tokens: 20 },
    ]);
    write("sandbox/firewall/logs/api-proxy-logs/model-routing.jsonl", [
      { timestamp: "2026-12-01T00:00:02.001Z", event: "model_routing", stage: "request", request_id: "req-1", routed: "as_selected", requested_model: "gpt-5.6-luna", provider: "copilot" },
    ]);
    write("sandbox/firewall/logs/api-proxy-logs/proxy-events.jsonl", proxyEvents);
    write("sandbox/firewall/audit/api-proxy-logs/upstream-errors.jsonl", [
      { timestamp: "2026-12-01T00:00:04.000Z", event: "UPSTREAM_ERROR_RESPONSE", request_id: "req-err", provider: "copilot", model: "gpt-5.6-luna", status: 503, error_code: "server_error" },
    ]);
    // Detection phase: proxy-events.jsonl without any dedicated logs still drops stripped token_usage/model_routing
    // while keeping its own phase's upstream_error (unaffected by agent-phase upstream-errors.jsonl).
    write("threat-detection/sandbox/firewall/logs/api-proxy-logs/proxy-events.jsonl", proxyEvents);

    const { events } = collectUnifiedSession({ rootDir: root });
    const ofPhase = (phase, type) => events.filter(event => event.provenance.phase === phase && event.type === type);

    expect(ofPhase("agent", "firewall.token_usage")).toHaveLength(1);
    expect(ofPhase("agent", "firewall.token_usage")[0].provenance.path).toBe("sandbox/firewall/logs/api-proxy-logs/token-usage.jsonl");
    expect(ofPhase("agent", "firewall.model_routing")).toHaveLength(1);
    expect(ofPhase("agent", "firewall.model_routing")[0].provenance.path).toBe("sandbox/firewall/logs/api-proxy-logs/model-routing.jsonl");
    expect(ofPhase("agent", "firewall.upstream_error")).toHaveLength(1);
    expect(ofPhase("agent", "firewall.upstream_error")[0].provenance.path).toBe("sandbox/firewall/audit/api-proxy-logs/upstream-errors.jsonl");
    expect(ofPhase("agent", "firewall.steering").map(event => event.data)).toEqual([{ event: "ai_credit_steering", level: "info", requestId: "req-1", threshold: 80, trigger: "threshold", conversation: "0123456789ab" }]);
    expect(ofPhase("agent", "firewall.event").map(event => event.data)).toEqual([{ event: "request_start", level: "info", requestId: "req-1" }]);

    expect(ofPhase("detection", "firewall.token_usage")).toEqual([]);
    expect(ofPhase("detection", "firewall.model_routing")).toEqual([]);
    expect(ofPhase("detection", "firewall.upstream_error")).toHaveLength(1);
    expect(ofPhase("detection", "firewall.upstream_error")[0].provenance.path).toBe("threat-detection/sandbox/firewall/logs/api-proxy-logs/proxy-events.jsonl");
    expect(ofPhase("detection", "firewall.steering")).toHaveLength(1);
    expect(ofPhase("detection", "firewall.event")).toHaveLength(1);

    // An existing empty upstream-errors.jsonl in detection suppresses detection proxy-events upstream errors too.
    write("threat-detection/sandbox/firewall/logs/api-proxy-logs/upstream-errors.jsonl", "");
    const withEmptyDetectionErrors = collectUnifiedSession({ rootDir: root }).events;
    expect(withEmptyDetectionErrors.filter(event => event.provenance.phase === "detection" && event.type === "firewall.upstream_error")).toEqual([]);
  });

  it("deduplicates overlapping agent upstream errors across proxy-events.jsonl and fallback while keeping protected mode strict", () => {
    write("agent-session.jsonl", [{ type: "assistant.message", data: { content: "done" } }]);
    write("sandbox/firewall/logs/api-proxy-logs/proxy-events.jsonl", [
      { timestamp: "2026-12-01T00:00:01.000Z", level: "warn", event: "UPSTREAM_ERROR_RESPONSE", request_id: "req-overlap", provider: "copilot", model: "gpt-5.6-luna", status: 503, error_code: "server_error" },
      { timestamp: "2026-12-01T00:00:02.000Z", level: "warn", event: "UPSTREAM_ERROR_RESPONSE", request_id: "req-proxy-only", provider: "copilot", status: 502 },
    ]);
    write("agent/upstream-errors-fallback.jsonl", [
      { event: "UPSTREAM_ERROR_RESPONSE", request_id: "req-overlap", status: 503 },
      { event: "UPSTREAM_ERROR_RESPONSE", request_id: "req-overlap", status: 503 },
      { event: "UPSTREAM_ERROR_RESPONSE", request_id: "req-fallback-only", status: 429 },
    ]);

    const { events } = collectUnifiedSession({ rootDir: root });
    const errors = events.filter(event => event.type === "firewall.upstream_error");
    expect(errors.map(event => ({ path: event.provenance.path, data: event.data }))).toEqual([
      {
        path: "sandbox/firewall/logs/api-proxy-logs/proxy-events.jsonl",
        data: { requestId: "req-overlap", provider: "copilot", model: "gpt-5.6-luna", httpStatus: 503, errorCode: "server_error" },
      },
      {
        path: "sandbox/firewall/logs/api-proxy-logs/proxy-events.jsonl",
        data: { requestId: "req-proxy-only", provider: "copilot", httpStatus: 502 },
      },
      {
        path: "agent/upstream-errors-fallback.jsonl",
        data: { requestId: "req-fallback-only", httpStatus: 429 },
      },
    ]);

    // Protected session capture keeps proxy-events.jsonl upstream errors without reading the fallback file.
    const protectedErrors = collectUnifiedSession({ rootDir: root, protectedSessionCapture: true }).events.filter(event => event.type === "firewall.upstream_error");
    expect(protectedErrors.map(event => ({ path: event.provenance.path, requestId: event.data.requestId, httpStatus: event.data.httpStatus }))).toEqual([
      { path: "sandbox/firewall/logs/api-proxy-logs/proxy-events.jsonl", requestId: "req-overlap", httpStatus: 503 },
      { path: "sandbox/firewall/logs/api-proxy-logs/proxy-events.jsonl", requestId: "req-proxy-only", httpStatus: 502 },
    ]);
  });

  it.each([false, true])("deduplicates identified stdio snapshots against retained initialization-only native evidence (answer: %s)", hasAnswer => {
    const nativePath = "sandbox/agent/logs/copilot-session-state/partial/events.jsonl";
    const start = { type: "session.start", id: "same-start", data: { sessionId: "partial" } };
    write(nativePath, [start]);
    write("agent-stdio.log", [start, ...(hasAnswer ? [{ type: "assistant.message", id: "answer", data: { content: "  recovered answer\n" } }] : [])]);
    const { events } = collectUnifiedSession({ rootDir: root, engine: "copilot" });
    expect(events.filter(event => event.type === "session.start")).toHaveLength(1);
    expect(events.filter(event => event.type === "session.init")).toHaveLength(1);
    expect(events.find(event => event.type === "session.start").provenance.path).toBe(nativePath);
    expect(events.filter(event => event.type === "assistant.message")).toEqual(
      hasAnswer ? [{ type: "assistant.message", id: "answer", data: { content: "  recovered answer\n" }, provenance: { component: "agent", phase: "agent", path: "agent-stdio.log", index: 0 } }] : []
    );
    expect(events.some(event => event.type === "session.collection_warning" && event.data.code === "unrecognized_engine_log")).toBe(false);
  });

  it("integrates validated agent and detection retry records into the unified session", () => {
    write("agent/harness_retry.json", {
      attempts: 2,
      exit_code: 0,
      attempt_results: [
        { attempt: 1, exit_code: 1, failure_classes: ["rate_limit_error"] },
        { attempt: 2, exit_code: 0, failure_classes: [] },
      ],
      private_output: "PRIVATE_RETRY_OUTPUT",
    });
    write("threat-detection/detection_harness_retry.json", {
      attempts: 1,
      exit_code: 1,
      attempt_results: [{ attempt: 1, exit_code: 1, failure_classes: ["runtime_guard"] }],
    });
    const events = writeUnifiedSession({ rootDir: root });
    const retries = events.filter(event => event.type === "harness.retry");
    expect(retries).toEqual([
      {
        type: "harness.retry",
        data: {
          attempts: 2,
          exitCode: 0,
          attemptResults: [
            { attempt: 1, exitCode: 1, failureClasses: ["rate_limit_error"] },
            { attempt: 2, exitCode: 0, failureClasses: [] },
          ],
        },
        provenance: { component: "harness", phase: "agent", path: "agent/harness_retry.json", index: 0 },
      },
      {
        type: "harness.retry",
        data: { attempts: 1, exitCode: 1, attemptResults: [{ attempt: 1, exitCode: 1, failureClasses: ["runtime_guard"] }] },
        provenance: { component: "harness", phase: "detection", path: "threat-detection/detection_harness_retry.json", index: 0 },
      },
    ]);
    const persisted = fs.readFileSync(path.join(root, "usage/aw_session.jsonl"), "utf8");
    expect(persisted).not.toContain("PRIVATE_RETRY_OUTPUT");
    expect(persisted.trim().split("\n").map(JSON.parse).slice(0, -1)).toEqual(events);
    expect(validateSession(persisted)).toBe(events.length + 1);
  });

  it.each([
    { attempts: 1, exit_code: 1, attempt_results: [{ attempt: 1, exit_code: "PRIVATE_RETRY_OUTPUT", failure_classes: [] }] },
    { attempts: 1, exit_code: 1, attempt_results: [{ attempt: 1, exit_code: 1, failure_classes: ["PRIVATE_FAILURE_TEXT"] }] },
    { attempts: 1, exit_code: 1, attempt_results: [{ attempt: 1, exit_code: 1, failure_classes: ["secret_736563726574"] }] },
  ])("does not publish invalid retry records or their private values: %j", record => {
    write("agent/harness_retry.json", record);
    const warn = vi.fn();
    const { events } = collectUnifiedSession({ rootDir: root, warn });
    expect(events.some(event => event.type === "harness.retry")).toBe(false);
    expect(events.filter(event => event.type === "session.collection_warning").map(event => event.data.code)).toContain("invalid_harness_retry");
    expect(JSON.stringify([events, warn.mock.calls])).not.toContain("PRIVATE_");
  });

  it.each([undefined, 3, 4])("reconciles persisted malformed-source warnings with collector copies (line: %s)", line => {
    const nativePath = "sandbox/agent/logs/copilot-session-state/partial/events.jsonl";
    const start = { type: "session.start", id: "start", data: { sessionId: "partial" } };
    const answer = { type: "assistant.message", id: "answer", data: { content: "valid adjacent text\n" } };
    const persisted = [
      { ...start, provenance: { path: nativePath, index: 0 } },
      { ...answer, provenance: { path: nativePath, index: 1 } },
      { type: "session.collection_warning", data: { path: nativePath, code: "malformed_jsonl", ...(line !== undefined ? { line } : {}) } },
      { type: "session.collection_warning", data: { path: "unrelated.jsonl", code: "malformed_jsonl", line: 3 } },
      { type: "session.collection_warning", data: { path: nativePath, code: "unrelated_problem", line: 3 } },
    ];
    write("agent-session.jsonl", persisted);
    write(nativePath, `${JSON.stringify(start)}\n${JSON.stringify(answer)}\nINVALID_LINE_THREE\n`);
    const { events } = collectUnifiedSession({ rootDir: root, engine: "copilot", warn: () => {} });
    expect(events.filter(event => event.type === "assistant.message").map(event => event.data.content)).toEqual(["valid adjacent text\n"]);
    expect(events.filter(event => event.type === "session.collection_warning")).toHaveLength(4);
    expect(events.at(-1).data.warnings).toBe(line === 4 ? 4 : 3);
    expect(events.at(-1).data.warnings).toBe(collectUnifiedSession({ rootDir: root, engine: "copilot", warn: () => {} }).events.at(-1).data.warnings);
  });

  it("preserves canonical native source groups without needing raw snapshots", () => {
    const nativePath = id => `sandbox/agent/logs/copilot-session-state/${id}/events.jsonl`;
    write(
      "agent-session.jsonl",
      ["first", "last"].flatMap((id, index) => [
        { type: "session.init", timestamp: `2026-10-02T00:00:0${index}Z`, data: { sourceEngine: "copilot", sessionId: id }, provenance: { path: nativePath(id), index: 0 } },
        { type: "assistant.message", data: { content: id }, provenance: { path: nativePath(id), index: 1 } },
        { type: "session.result", data: { usage: { inputTokens: index + 1 } }, provenance: { path: nativePath(id), index: 2 } },
      ])
    );
    const { events } = collectUnifiedSession({ rootDir: root });
    const messages = events.filter(event => event.type === "assistant.message");
    expect(messages.map(event => event.provenance.path)).toEqual([nativePath("first"), nativePath("last")]);
    expect(messages.every(event => event.provenance.native.persistedPath === "agent-session.jsonl")).toBe(true);
    expect(events.filter(event => event.type === "session.result").map(event => event.data.usage.inputTokens)).toEqual([1, 2]);
    expect(events.at(-1).data.sources.filter(source => source.component === "agent")).toHaveLength(2);
  });

  it("normalizes genuine Copilot task summaries per canonical source before compaction", () => {
    const summary = "Genuine final answer\n\nSecond paragraph.";
    const canonical = ["first", "last"].flatMap((id, attempt) =>
      [
        { type: "session.init", data: { sourceEngine: "copilot", sessionId: id } },
        { type: "assistant.message", data: { content: "" } },
        ...(attempt ? [{ type: "assistant.message", data: { content: summary } }] : []),
        { type: "vendor.unknown_complete", data: { summary: "unknown extension must not become an answer" } },
        { type: "tool.execution_complete", data: { output: "tool output must not become an answer" } },
        { type: "session.task_complete", id: `${id}-complete`, data: { summary, sourceDetail: "preserve original" } },
      ].map((event, index) => ({ ...event, provenance: { component: "agent", phase: "agent", path: `sandbox/agent/logs/copilot-session-state/${id}/events.jsonl`, index } }))
    );
    write("agent-session.jsonl", canonical);
    const { events } = collectUnifiedSession({ rootDir: root });
    const answers = events.filter(event => event.type === "assistant.message" && event.data.content);
    expect(answers.map(event => event.data.content)).toEqual([summary, summary]);
    expect(new Set(answers.map(event => event.provenance.path)).size).toBe(2);
    expect(events.filter(event => event.type === "session.task_complete").map(event => event.id)).toEqual(["first-complete", "last-complete"]);
    const markdown = require("./session_cli.cjs").sessionCLI(["markdown", write("usage/aw_session.jsonl", events)]);
    expect(markdown).toContain("Genuine final answer");
    expect(markdown).toContain("Second paragraph.");
    expect(markdown).not.toContain("unknown extension must not become an answer");
  });

  it("projects historical canonical Copilot task summaries without native files or indexed provenance", () => {
    const summary = "Observed historical final answer\n\nSecond paragraph.";
    write("aw_info.json", { engine_id: "copilot" });
    write("agent-session.jsonl", [
      { type: "session.init", data: { sessionId: "historical", sourceEngine: "copilot" } },
      { type: "assistant.message", data: { content: "" } },
      { type: "session.task_complete", id: "complete", timestamp: "2026-10-02T00:00:01Z", data: { summary, sourceDetail: "observed metadata" } },
    ]);
    const { events } = collectUnifiedSession({ rootDir: root });
    const answers = events.filter(event => event.type === "assistant.message" && event.data.content);
    expect(answers.map(event => event.data.content)).toEqual([summary]);
    expect(answers[0].id).toBe("complete");
    expect(answers[0].provenance.path).toBe("agent-session.jsonl");
    expect(events.find(event => event.type === "session.task_complete").data).not.toHaveProperty("sourceDetail");
    expect(events.find(event => event.type === "session.task_complete").data).not.toHaveProperty("summary");
    const markdown = require("./session_cli.cjs").sessionCLI(["markdown", write("usage/aw_session.jsonl", events)]);
    expect(markdown).toContain("Observed historical final answer");
    expect(markdown).toContain("Second paragraph.");
  });

  it("does not reproject canonical Copilot initialization after native provenance indexing", () => {
    const native = [{ type: "session.start", id: "start", timestamp: "2026-10-02T00:00:00Z", data: { sessionId: "session", startTime: "2026-10-02T00:00:00Z" } }];
    const canonical = require("./copilot_session.cjs")
      .normalizeCopilotSession(native)
      .map((event, index) => ({ ...event, provenance: { component: "agent", phase: "agent", path: "sandbox/agent/logs/copilot-session-state/session/events.jsonl", index } }));
    write("agent-session.jsonl", canonical);
    const { events } = collectUnifiedSession({ rootDir: root });
    expect(events.filter(event => event.provenance.component === "agent")).toHaveLength(canonical.length);
    expect(events.filter(event => event.type === "session.init")).toHaveLength(1);
  });

  it("keeps identical tool call IDs and canonical indices isolated across reconstructed retry sources", () => {
    const nativePath = id => `sandbox/agent/logs/copilot-session-state/${id}/events.jsonl`;
    const canonical = ["first", "last"].flatMap((id, attempt) =>
      [
        { type: "session.init", timestamp: `2026-10-02T00:00:0${attempt}Z`, data: { sourceEngine: "copilot", sessionId: id } },
        { type: "tool.execution_start", data: { toolCallId: "call", toolName: `${id}_tool`, input: { scope: id } } },
        { type: "tool.execution_complete", data: { toolCallId: "call", success: true, output: `${id} output` } },
      ].map((event, index) => ({ ...event, provenance: { component: "agent", phase: "agent", path: nativePath(id), index: 20 + attempt * 10 + index } }))
    );
    write("agent-session.jsonl", canonical);
    for (const id of ["first", "last"]) {
      write(nativePath(id), [
        { type: "session.start", data: { sessionId: id } },
        { type: "tool.execution_start", data: { toolCallId: "call", toolName: "raw duplicate" } },
        { type: "tool.execution_complete", data: { toolCallId: "call", success: true, output: "raw duplicate output" } },
      ]);
    }
    const { events } = collectUnifiedSession({ rootDir: root });
    const groups = require("./unified_session_render.cjs").scopedAgentSessions(events);
    expect(groups).toHaveLength(2);
    for (const [attempt, id] of ["first", "last"].entries()) {
      const source = events.filter(event => event.provenance.component === "agent" && event.provenance.path === nativePath(id));
      expect(source.map(event => event.provenance.index)).toEqual([20 + attempt * 10, 21 + attempt * 10, 22 + attempt * 10]);
      expect(source.every(event => event.provenance.native.index === event.provenance.index)).toBe(true);
      expect(groups[attempt].label).toBe(`agent/${nativePath(id)}`);
      expect(groups[attempt].events.filter(event => event.type === "tool.execution_start").map(event => event.data)).toEqual([{ toolCallId: "call", toolName: `${id}_tool`, input: { scope: id } }]);
      expect(groups[attempt].events.filter(event => event.type === "tool.execution_complete").map(event => event.data.output)).toEqual([`${id} output`]);
    }
    const output = write("usage/aw_session.jsonl", events);
    const markdown = require("./session_cli.cjs").sessionCLI(["markdown", output]);
    expect(markdown).toContain("first output");
    expect(markdown).toContain("last output");
    expect(markdown).not.toContain("raw duplicate output");
  });

  it.each([false, true])("recovers only missing Copilot session IDs, preferring the fullest native copy (native provenance: %j)", nativeProvenance => {
    const nativePath = id => `sandbox/agent/logs/copilot-session-state/${id}/events.jsonl`;
    const firstStart = { type: "session.start", timestamp: "2026-10-02T00:00:00Z", data: { sourceEngine: "copilot", sessionId: "first", startTime: "2026-10-02T00:00:00Z" } };
    const lastStart = { type: "session.init", timestamp: "2026-10-02T00:00:01Z", data: { sourceEngine: "copilot", sessionId: "last", startTime: "2026-10-02T00:00:01Z" } };
    const canonical = [lastStart, { type: "assistant.message", data: { content: "authoritative final answer" } }, { type: "session.result", data: { usage: { inputTokens: 10 }, numTurns: 1 } }];
    write("agent-session.jsonl", nativeProvenance ? canonical.map((event, index) => ({ ...event, provenance: { path: nativePath("last"), index } })) : canonical);
    write(nativePath("first"), [
      firstStart,
      { type: "assistant.message", data: { content: "recovered earlier answer" } },
      { type: "tool.execution_start", data: { toolCallId: "first-tool", toolName: "read_file" } },
      { type: "tool.execution_complete", data: { toolCallId: "first-tool", success: true, output: "observed output" } },
      { type: "session.error", data: { code: 502, message: "earlier retry failure" } },
    ]);
    write(nativePath("short-copy"), [firstStart, { type: "assistant.message", data: { content: "do not select the shorter copy" } }]);
    write(nativePath("last"), [
      { ...lastStart, type: "session.start" },
      { type: "assistant.message", data: { content: "do not override canonical" } },
      { type: "tool.execution_start", data: { toolCallId: "extra-raw-tool", toolName: "ignored" } },
    ]);
    write("agent_execution_exit_code.txt", "0\n");
    const { events } = collectUnifiedSession({ rootDir: root });
    expect(events.filter(event => event.type === "assistant.message").map(event => event.data.content)).toEqual(["recovered earlier answer", "authoritative final answer"]);
    expect(events.filter(event => event.type === "tool.execution_start")).toHaveLength(1);
    expect(events.filter(event => event.type === "tool.execution_complete")).toHaveLength(1);
    const execution = events.find(event => event.type === "agent.execution");
    expect(execution.data).toEqual({ categories: [], errorCodes: [], errorTypes: [], exitCode: 0 });
    expect(execution.provenance.path).toBe(nativePath("last"));
    expect(events.filter(event => event.type === "session.result" && event.provenance.path === nativePath("last")).map(event => event.data.usage)).toEqual([{ inputTokens: 10 }]);
    expect(
      events
        .at(-1)
        .data.sources.filter(source => source.component === "agent")
        .map(source => source.path)
    ).toEqual([nativePath("first"), nativePath("last")]);
  });

  it.each([false, true])("retains current Codex accounting through conclusion collection (canonical present: %j)", canonicalPresent => {
    write("agent-stdio.log", codexNoTools);
    if (canonicalPresent) write("agent-session.jsonl", parseEngineSession(codexNoTools, "codex"));
    writeUnifiedSession({ rootDir: root, engine: "codex" });
    const published = fs.readFileSync(path.join(root, "usage/aw_session.jsonl"), "utf8").trimEnd().split("\n").map(JSON.parse);
    const agent = published.filter(event => event.provenance.component === "agent");
    expect(agent.map(event => event.type)).toEqual(["session.init", "session.result", "turn.started", "assistant.message", "assistant.message", "session.result"]);
    expect(agent[1].data).toEqual({ sessionId: "sanitized-no-tools-thread", errors: ["Model metadata unavailable; using fallback metadata."] });
    expect(agent.at(-1).data).toEqual({
      sessionId: "sanitized-no-tools-thread",
      status: "completed",
      sourceType: "turn.completed",
      numTurns: 1,
      usage: { inputTokens: 16847, outputTokens: 167, cacheReadInputTokens: 8576, cacheCreationInputTokens: 0, reasoningOutputTokens: 0 },
    });
    expect(agent.at(-1)).not.toHaveProperty("usage");
    expect(agent.every(event => event.provenance.path === (canonicalPresent ? "agent-session.jsonl" : "agent-stdio.log"))).toBe(true);
    expect(published.some(event => event.type === "session.collection_warning")).toBe(false);
  });

  it("retains a structured Codex transport-wedge execution event in the unified session", () => {
    const execution = { type: "agent.execution", data: { categories: ["transport_wedge"], errorCodes: [], errorTypes: [] } };
    write("agent-stdio.log", [JSON.stringify({ type: "thread.started", thread_id: "thread" }), JSON.stringify(execution)].join("\n"));
    const events = writeUnifiedSession({ rootDir: root, engine: "codex" });
    expect(events.filter(event => event.type === "agent.execution")).toMatchObject([{ data: execution.data, provenance: { component: "execution", phase: "agent", path: "agent-stdio.log" } }]);
  });

  it("preserves model-routing records as dedicated unified-session events", () => {
    const record = {
      _schema: "model-routing/v0.28.37",
      timestamp: "2026-10-07T18:20:00Z",
      event: "model_routing",
      stage: "selection",
      selected_model: "gpt-5.6-luna",
      selected_effort: "high",
      router: { name: "gh-aw-router", version: "0.1.3" },
    };
    write("sandbox/firewall/logs/api-proxy-logs/model-routing.jsonl", [record]);
    const event = collectUnifiedSession({ rootDir: root }).events.find(item => item.type === "firewall.model_routing");
    expect(event.data).toMatchObject({
      schema: "model-routing/v0.28.37",
      stage: "selection",
      selectedModel: "gpt-5.6-luna",
      selectedEffort: "high",
      router: { name: "gh-aw-router", version: "0.1.3" },
    });
    expect(event.provenance).toMatchObject({
      component: "firewall",
      path: "sandbox/firewall/logs/api-proxy-logs/model-routing.jsonl",
    });
  });

  it.each(["", "{bad\n", '{"type":"result","usage":{}}\n'])("falls back from an unusable canonical session (%j) to native events", content => {
    const nativePath = "sandbox/agent/logs/copilot-session-state/uuid/events.jsonl";
    write("agent-session.jsonl", content);
    write(nativePath, [{ type: "assistant.message", data: { content: "recovered" } }]);
    write("agent-stdio.log", "not a session");
    const { events } = collectUnifiedSession({ rootDir: root, warn: vi.fn() });
    expect(events.filter(event => event.provenance.component === "agent")).toEqual([expect.objectContaining({ type: "assistant.message", data: { content: "recovered" }, provenance: expect.objectContaining({ path: nativePath }) })]);
    expect(events.at(-1).data.sources).toContainEqual(expect.objectContaining({ path: "agent-session.jsonl", events: 0 }));
  });

  it.each([false, true])("falls back to raw logs when canonical and native events are unusable (native present: %j)", nativePresent => {
    write("agent-session.jsonl", "");
    if (nativePresent) write("sandbox/agent/logs/copilot-session-state/uuid/events.jsonl", "{bad\n");
    write("agent-stdio.log", JSON.stringify([{ type: "assistant.message", data: { content: "raw fallback" } }]));
    const { events } = collectUnifiedSession({ rootDir: root, engine: "custom", warn: vi.fn() });
    expect(events.filter(event => event.provenance.component === "agent")).toMatchObject([{ type: "claude.assistant.message", data: { content: "raw fallback", sourceEngine: "claude" }, provenance: { path: "agent-stdio.log" } }]);
  });

  it.each([
    ["experiments/state.jsonl", "usage/experiment/state.jsonl"],
    ["experiments/state.json", "usage/experiment/state.json"],
    ["experiments/assignments.json", "usage/experiment/assignments.json"],
    ["agent/graders/grader_manifest.json", "usage/graders/grader_manifest.json"],
    ["agent/graders/grader_results.json", "usage/graders/grader_results.json"],
    ["evals/evals.jsonl", "usage/evals.jsonl"],
    ["agent_usage.jsonl", "usage/agent_usage.jsonl"],
    ["threat-detection/detection_usage.jsonl", "usage/detection_usage.jsonl"],
    ["detection_usage.jsonl", "usage/detection_usage.jsonl"],
    ["evals/evals_token_usage.jsonl", "usage/evals/token_usage.jsonl"],
    ["agent_execution.json", "usage/agent/execution.json"],
    ["threat-detection/execution.json", "usage/detection/execution.json"],
    ["evals/evals/execution.json", "usage/evals/execution.json"],
    ["evals/execution.json", "usage/evals/execution.json"],
  ])("prefers original provenance from %s and retains the %s mirror fallback", (original, mirror) => {
    const observation = { value: "source", id: "source", type: "source", status: "source", model: "source", assignments: { experiment: "source" }, outcome: "source", conclusion: "source", run_id: "123", run: { id: "123" } };
    const record = file => (file.endsWith(".json") ? observation : [observation]);
    const source = write(original, record(original));
    write(mirror, record(mirror));
    const { events } = collectUnifiedSession({ rootDir: root });
    const observed = events.filter(event => event.provenance.path === original || event.provenance.path === mirror);
    expect(observed).toHaveLength(1);
    expect(observed[0].provenance.path).toBe(original);
    fs.unlinkSync(source);
    const fallback = collectUnifiedSession({ rootDir: root }).events.filter(event => event.provenance.path === original || event.provenance.path === mirror);
    expect(fallback).toHaveLength(1);
    expect(fallback[0].provenance.path).toBe(mirror);
  });

  it.each(["structured", "inline"])("collects the sanitized %s detection verdict with its job outcome and categorical reason", source => {
    const verdict = { prompt_injection: true, secret_leak: false, malicious_patch: true, reasons: ["PRIVATE_DETECTOR_REASON"] };
    if (source === "structured") write("threat-detection/detection_result.json", verdict);
    else write("threat-detection/detection.log", `PRIVATE_DETECTOR_TRANSCRIPT\nTHREAT_DETECTION_RESULT:${JSON.stringify(verdict)}\n`);
    process.env.GH_AW_DETECTION_JOB_RESULT = "success";
    process.env.GH_AW_DETECTION_CONCLUSION = "warning";
    process.env.GH_AW_DETECTION_REASON = "threat_detected";
    writeDetectionUsageResult(path.join(root, "threat-detection"), path.join(root, "usage/detection/detection_result.json"));
    const events = writeUnifiedSession({ rootDir: root });
    expect(events.filter(event => event.type === "detection.result")).toEqual([
      {
        type: "detection.result",
        data: { jobResult: "success", conclusion: "warning", reason: "threat_detected", promptInjection: true, secretLeak: false, maliciousPatch: true },
        provenance: { component: "detection", phase: "detection", path: "usage/detection/detection_result.json", index: 0 },
      },
    ]);
    expect(fs.readFileSync(path.join(root, "usage/aw_session.jsonl"), "utf8")).not.toContain("PRIVATE_DETECTOR_");
    expect(writeUnifiedSession({ rootDir: root })).toEqual(events);
  });

  it.each([
    ["success", "success", "", { prompt_injection: false, secret_leak: false, malicious_patch: false }],
    ["failure", "failure", "agent_failure", undefined],
    ["success", "warning", "parse_error", undefined],
    ["cancelled", "", "", undefined],
    ["skipped", "skipped", "detection_skipped", undefined],
  ])("preserves detection status %s/%s without inventing absent verdict flags", (job, conclusion, reason, verdict) => {
    process.env.GH_AW_DETECTION_JOB_RESULT = job;
    process.env.GH_AW_DETECTION_CONCLUSION = conclusion;
    process.env.GH_AW_DETECTION_REASON = reason;
    if (verdict) write("threat-detection/detection_result.json", verdict);
    if (job === "skipped") write("threat-detection/detection_result.json", { prompt_injection: true, secret_leak: true, malicious_patch: true });
    writeDetectionUsageResult(path.join(root, "threat-detection"), path.join(root, "usage/detection/detection_result.json"));
    const result = collectUnifiedSession({ rootDir: root }).events.filter(event => event.type === "detection.result");
    expect(result).toHaveLength(1);
    expect(result[0].data).toEqual({ jobResult: job, conclusion, reason, ...(verdict ? { promptInjection: false, secretLeak: false, maliciousPatch: false } : {}) });
  });

  it("falls back to the raw structured verdict when no conclusion result is available", () => {
    write("threat-detection/detection_result.json", { prompt_injection: false, secret_leak: true, malicious_patch: false, reason: "PRIVATE_RAW_REASON", reasons: ["PRIVATE_DETECTOR_REASON"] });
    const results = collectUnifiedSession({ rootDir: root }).events.filter(event => event.type === "detection.result");
    expect(results).toEqual([
      {
        type: "detection.result",
        data: { promptInjection: false, secretLeak: true, maliciousPatch: false },
        provenance: { component: "detection", phase: "detection", path: "threat-detection/detection_result.json", index: 0 },
      },
    ]);
    expect(JSON.stringify(results)).not.toContain("PRIVATE_RAW_REASON");
  });

  it("recovers adjacent valid records, records malformed/partial coverage and skips symlinks", () => {
    const warn = vi.fn();
    write("agent-session.jsonl", '{"type":"assistant.message","data":{"content":"first"}}\n{bad\nnull\n{"type":"vendor.after","data":{}}\n');
    write("safe-output-errors.json", "{truncated");
    const secret = write("outside.jsonl", [{ type: "assistant.message", data: { content: "must not follow" } }]);
    fs.mkdirSync(path.join(root, "mcp-logs"));
    fs.symlinkSync(secret, path.join(root, "mcp-logs", "unsafe.jsonl"));
    fs.symlinkSync(path.join(root, "mcp-logs"), path.join(root, "experiments"));
    const { events } = collectUnifiedSession({ rootDir: root, warn });
    expect(events.filter(event => event.provenance.component === "agent")).toHaveLength(2);
    expect(events.filter(event => event.type === "session.collection_warning").map(event => event.data.code)).toEqual(["malformed_jsonl", "non_object_record", "symlink_not_read", "malformed_json"]);
    expect(warn).toHaveBeenCalled();
    expect(JSON.stringify(events)).not.toContain("must not follow");
  });

  it("reports absent components for an empty run without a fake agent result", () => {
    const { events } = collectUnifiedSession({ rootDir: root });
    expect(events).toHaveLength(2);
    expect(events[0]).toMatchObject({ type: "session.format", data: { version: 1 } });
    expect(events[0].provenance).not.toHaveProperty("timestampMs");
    expect(events[1]).toMatchObject({ type: "session.collection", data: { absentComponents: ["agent", "mcp", "firewall", "safe_output", "experiment", "grader", "eval", "workflow"], warnings: 0, untimedEvents: 0 } });
  });

  it("pins only the collector file-format header, preserving a native session.format extension", () => {
    write("agent-session.jsonl", [
      { type: "session.format", timestamp: "2026-10-02T00:00:02Z", data: { version: "native-engine-format" } },
      { type: "assistant.message", timestamp: "2026-10-02T00:00:01Z", data: { content: "first timed event" } },
    ]);
    const events = writeUnifiedSession({ rootDir: root });
    expect(events.map(event => event.type)).toEqual(["session.format", "session.format", "assistant.message", "session.collection"]);
    expect(events[0].data.version).toBe(1);
    expect(events[1]).toMatchObject({ data: { version: "native-engine-format" }, provenance: { component: "agent", index: 0 } });
  });

  it("fails explicitly on read errors and removes a stale output rather than uploading it", () => {
    const source = write("agent-session.jsonl", [{ type: "assistant.message", data: { content: "current" } }]);
    const output = write("usage/aw_session.jsonl", "old session");
    const originalRead = fs.readFileSync;
    vi.spyOn(fs, "readFileSync").mockImplementation((file, ...args) => {
      if (file === source) throw new Error("fixture read denied");
      return originalRead(file, ...args);
    });
    expect(() => writeUnifiedSession({ rootDir: root })).toThrow("fixture read denied");
    expect(fs.existsSync(output)).toBe(false);
  });

  it("retains unfamiliar MCP/firewall messages and does not confuse prototypes with event kinds", () => {
    for (const component of ["mcp", "firewall"]) {
      const raw = { timestamp: "invalid", event: "__proto__", future: [false, null, 0] };
      const event = normalizeRuntimeEvent(component, raw);
      expect(event).toMatchObject({ type: `${component}.event`, data: raw, timestamp: "invalid" });
      expect(raw.future).toEqual([false, null, 0]);
    }
  });

  it("redacts decoded secrets and mask values in all payloads, including IDs, before persistence", () => {
    const secret = 'secret"with\\escaped\ncharacters';
    const token = "ghp_" + "a".repeat(36);
    process.env.GH_AW_SECRET_NAMES = "SESSION_SECRET";
    process.env.SECRET_SESSION_SECRET = secret;
    const events = [{ type: "tool.execution_complete", id: secret, data: { toolCallId: token, output: { nested: secret, mask: "opaque-mask" }, success: false } }];
    const original = structuredClone(events);
    const content = serializeSessionArtifact(events, ["opaque-mask"]);
    expect(content).not.toContain(token);
    const event = JSON.parse(content);
    expect(event.id).toBe("***REDACTED***");
    expect(event.data.toolCallId).toBe("***REDACTED***");
    expect(event.data.output).toEqual({ nested: "***REDACTED***", mask: "***" });
    expect(events).toEqual(original);
    write("agent-session.jsonl", [{ type: "assistant.message", data: { content: "opaque-mask" } }]);
    write("agent-stdio.log", "::add-mask::opaque-mask\n");
    writeUnifiedSession({ rootDir: root });
    expect(fs.readFileSync(path.join(root, "usage/aw_session.jsonl"), "utf8")).not.toContain("opaque-mask");
  });

  it("uses a standardized error code for invalid session data", () => {
    expect(() => serializeSessionArtifact({})).toThrow("ERR_VALIDATION: Expected a session event array");
  });

  it("writes atomically and cleans up failed outputs without following a temporary symlink", () => {
    const output = write("usage/aw_session.jsonl", "old");
    const target = write("outside.jsonl", "unchanged");
    fs.symlinkSync(target, `${output}.tmp`);
    expect(() => writeSessionArtifact(output, [{ type: "vendor.event", data: {} }])).toThrow("ERR_SYSTEM: Failed to write session artifact");
    expect(fs.readFileSync(target, "utf8")).toBe("unchanged");
    expect(fs.existsSync(output)).toBe(false);
    expect(fs.existsSync(`${output}.tmp`)).toBe(false);
  });

  it.each([
    ["claude", () => JSON.stringify(claudeFixtures.success)],
    [
      "copilot",
      () =>
        JSON.stringify([
          { type: "session.start", timestamp: "2026-10-02T00:00:01Z", data: { sessionId: "copilot" } },
          { type: "assistant.message", data: { content: "done" } },
        ]),
    ],
    ["codex", () => fs.readFileSync(path.join(import.meta.dirname, "test_data/codex_ci_smoke.jsonl"), "utf8")],
    [
      "gemini",
      () =>
        JSON.stringify([
          { type: "init", model: "gemini-test" },
          { type: "assistant", message: "done" },
          { type: "result", stats: { input_tokens: 10, output_tokens: 2 } },
        ]),
    ],
    ["pi", () => piSuccess.map(entry => JSON.stringify(entry)).join("\n")],
    [
      "custom",
      () =>
        JSON.stringify([
          { type: "assistant.message", data: { content: "custom done" } },
          { type: "vendor.custom", data: { score: 0 } },
        ]),
    ],
  ])("normalizes and persists a %s workflow session using its existing engine adapter", (engine, fixture) => {
    const content = fixture();
    const expected = parseEngineSession(content, engine);
    expect(expected.length).toBeGreaterThan(0);
    write("aw_info.json", { engine_id: engine });
    write(engine === "pi" ? "pi-streaming.jsonl" : "agent-stdio.log", content);
    write("mcp-logs/gateway.jsonl", [{ timestamp: "2026-10-02T00:00:02Z", event: "tool_call", tool_name: "lookup" }]);
    const events = writeUnifiedSession({ rootDir: root });
    const actual = events
      .filter(event => event.provenance.component === "agent")
      .sort((a, b) => a.provenance.index - b.provenance.index)
      .map(({ provenance, ...event }) => event);
    expect(actual).toEqual(JSON.parse(JSON.stringify(expected.filter(event => event.type !== "agent.execution").map(normalizeUnifiedSessionEvent))));
    expect(events.filter(event => event.type === "agent.execution").map(event => event.data)).toEqual(expected.filter(event => event.type === "agent.execution").map(event => event.data));
    expect(events.some(event => event.type === "mcp.tool_call")).toBe(true);
    expect(events.every(event => event.type.includes(".") && event.data && typeof event.data === "object")).toBe(true);
  });
});
