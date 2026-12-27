import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import childProcess from "child_process";
import fs from "fs";
import os from "os";
import path from "path";
import { createRequire } from "module";

const require = createRequire(import.meta.url);
const nodeFs = require("node:fs");
const perfHooks = require("perf_hooks");
const originalMkdirSync = nodeFs.mkdirSync.bind(nodeFs);
const originalOpenSync = nodeFs.openSync.bind(nodeFs);
const originalReadSync = nodeFs.readSync.bind(nodeFs);
const originalCloseSync = nodeFs.closeSync.bind(nodeFs);
const originalExistsSync = nodeFs.existsSync.bind(nodeFs);
const originalSemconvStabilityOptIn = process.env.OTEL_SEMCONV_STABILITY_OPT_IN;

// Keep the suite's virtual files available through streaming reads as well.
// Most cases assert the legacy span shape, so the suite opts out of the GenAI default (spec §6.7).
beforeEach(() => {
  process.env.OTEL_SEMCONV_STABILITY_OPT_IN = "gen_ai_compat";
  const files = new Map();
  let nextFd = -100;
  vi.spyOn(fs, "existsSync").mockImplementation(file => (String(file) === "/tmp/gh-aw/aw_info.json" ? false : originalExistsSync(file)));
  vi.spyOn(fs, "openSync").mockImplementation((file, flags, mode) => {
    if (String(file) === "/tmp/gh-aw/otel-metrics.jsonl") return nextFd--;
    if (!vi.isMockFunction(fs.readFileSync)) return originalOpenSync(file, flags, mode);
    const content = Buffer.from(fs.readFileSync(file, "utf8"));
    const fd = nextFd--;
    files.set(fd, { content, offset: 0 });
    return fd;
  });
  vi.spyOn(fs, "readSync").mockImplementation((fd, buffer, offset, length, position) => {
    const file = files.get(fd);
    if (!file) return originalReadSync(fd, buffer, offset, length, position);
    const start = position ?? file.offset;
    const count = file.content.copy(buffer, offset, start, start + length);
    if (position === null) file.offset += count;
    return count;
  });
  vi.spyOn(fs, "closeSync").mockImplementation(fd => {
    if (!files.delete(fd)) originalCloseSync(fd);
  });
});

afterEach(() => {
  vi.restoreAllMocks();
  if (originalSemconvStabilityOptIn === undefined) {
    delete process.env.OTEL_SEMCONV_STABILITY_OPT_IN;
  } else {
    process.env.OTEL_SEMCONV_STABILITY_OPT_IN = originalSemconvStabilityOptIn;
  }
});

// ---------------------------------------------------------------------------
// Module import
// ---------------------------------------------------------------------------

const {
  buildServiceRequestHeaders,
  isValidTraceId,
  isValidSpanId,
  generateTraceId,
  generateSpanId,
  toNanoString,
  buildAttr,
  buildDoubleAttr,
  buildGitHubActionsResourceAttributes,
  buildOTLPSpan,
  buildOTLPBatchPayload,
  buildOTLPBatchPayloads,
  buildOTLPPayload,
  sanitizeOTLPPayload,
  parseOTLPHeaders,
  parseOTLPEndpoints,
  sendOTLPSpan,
  sendOTLPToAllEndpoints,
  sendJobSetupSpan,
  sendJobConclusionSpan,
  readLastRateLimitEntry,
  GITHUB_RATE_LIMITS_JSONL_PATH,
  OTEL_JSONL_PATH,
  appendToOTLPJSONL,
  SPAN_KIND_INTERNAL,
  SPAN_KIND_SERVER,
  buildCurrentWorkflowCallId,
  buildEpisodeAttributesFromContext,
  buildExperimentAttributes,
  buildGraderTelemetry,
  selectGraderOutputForJob,
  buildEvalTelemetry,
  hasProxyConfigured,
  resolveEngineId,
  parseOTLPCustomAttributes,
  buildCustomOTLPAttributes,
  FAILURE_CATEGORIES_PATH,
  resolveGenAiProvider,
  resolveRunGenAiProvider,
  isGenAiV1,
  GEN_AI_SCHEMA_URL,
  resolveInclusiveInputTokens,
} = await import("./send_otlp_span.cjs");

const { readExperimentAssignments, EXPERIMENT_ASSIGNMENTS_PATH } = await import("./experiment_helpers.cjs");
const otlpMetrics = require("./otlp_metrics.cjs");

describe("service request correlation", () => {
  const traceId = "a".repeat(32);
  const spanId = "b".repeat(16);

  it("propagates the current context and percent-encodes job identity without forwarding other metadata", () => {
    expect(
      buildServiceRequestHeaders({
        GITHUB_AW_OTEL_TRACE_ID: traceId,
        GITHUB_AW_OTEL_PARENT_SPAN_ID: spanId,
        GITHUB_JOB: "safe outputs/review\r\n",
        TRACEPARENT: "untrusted",
        BAGGAGE: "private=never-forward",
        OTEL_BAGGAGE: "private",
        OTEL_EXPORTER_OTLP_HEADERS: "authorization=private",
      })
    ).toEqual({ traceparent: `00-${traceId}-${spanId}-01`, baggage: "cicd.pipeline.task.name=safe%20outputs%2Freview%0D%0A" });
  });

  it("encodes baggage delimiters, literal percent signs, and UTF-8 bytes", () => {
    expect(buildServiceRequestHeaders({ GITHUB_JOB: "review,step;key=100% \u00e9" }).baggage).toBe("cicd.pipeline.task.name=review%2Cstep%3Bkey%3D100%25%20%C3%A9");
    expect(buildServiceRequestHeaders({})).toEqual({});
  });

  it("omits malformed job baggage without losing valid trace context", () => {
    expect(
      buildServiceRequestHeaders({
        GITHUB_AW_OTEL_TRACE_ID: traceId,
        GITHUB_AW_OTEL_PARENT_SPAN_ID: spanId,
        GITHUB_JOB: "\ud800",
      })
    ).toEqual({ traceparent: `00-${traceId}-${spanId}-01` });
  });

  it.each(["safe_outputs", "review\r\ninjected: value", "review\t\u0000\u007f\u0085", 'review,"step";key=100% \u00e9'])("produces HTTP-safe baggage without changing job identity (%j)", jobId => {
    const headers = new Headers(buildServiceRequestHeaders({ GITHUB_JOB: jobId }));
    const baggage = headers.get("baggage");
    expect(baggage).toMatch(/^[\x21-\x7e]+$/);
    expect(baggage.split(",")).toHaveLength(1);
    expect(decodeURIComponent(baggage.slice("cicd.pipeline.task.name=".length))).toBe(jobId);
    expect([...headers.keys()]).toEqual(["baggage"]);
  });

  it.each([
    {},
    { GITHUB_AW_OTEL_TRACE_ID: traceId },
    { GITHUB_AW_OTEL_PARENT_SPAN_ID: spanId },
    { GITHUB_AW_OTEL_TRACE_ID: "0".repeat(32), GITHUB_AW_OTEL_PARENT_SPAN_ID: spanId },
    { GITHUB_AW_OTEL_TRACE_ID: traceId, GITHUB_AW_OTEL_PARENT_SPAN_ID: "0".repeat(16) },
    { GITHUB_AW_OTEL_TRACE_ID: "invalid", GITHUB_AW_OTEL_PARENT_SPAN_ID: spanId },
  ])("omits missing or invalid context without losing job identity (%j)", env => {
    expect(buildServiceRequestHeaders({ ...env, GITHUB_JOB: "agent" })).toEqual({ baggage: "cicd.pipeline.task.name=agent" });
  });
});

// ---------------------------------------------------------------------------
// isValidTraceId
// ---------------------------------------------------------------------------

describe("isValidTraceId", () => {
  it("rejects the W3C-invalid all-zero trace ID", () => {
    expect(isValidTraceId("0".repeat(32))).toBe(false);
  });
  it("accepts a valid 32-character lowercase hex trace ID", () => {
    expect(isValidTraceId("a".repeat(32))).toBe(true);
    expect(isValidTraceId("0123456789abcdef0123456789abcdef")).toBe(true);
  });

  it("rejects uppercase hex characters", () => {
    expect(isValidTraceId("A".repeat(32))).toBe(false);
  });

  it("rejects strings that are too short or too long", () => {
    expect(isValidTraceId("a".repeat(31))).toBe(false);
    expect(isValidTraceId("a".repeat(33))).toBe(false);
  });

  it("rejects empty string", () => {
    expect(isValidTraceId("")).toBe(false);
  });

  it("rejects non-hex characters", () => {
    expect(isValidTraceId("z".repeat(32))).toBe(false);
  });
});

// ---------------------------------------------------------------------------
// isValidSpanId
// ---------------------------------------------------------------------------

describe("isValidSpanId", () => {
  it("rejects the W3C-invalid all-zero span ID", () => {
    expect(isValidSpanId("0".repeat(16))).toBe(false);
  });
  it("accepts a valid 16-character lowercase hex span ID", () => {
    expect(isValidSpanId("b".repeat(16))).toBe(true);
    expect(isValidSpanId("0123456789abcdef")).toBe(true);
  });

  it("rejects uppercase hex characters", () => {
    expect(isValidSpanId("B".repeat(16))).toBe(false);
  });

  it("rejects strings that are too short or too long", () => {
    expect(isValidSpanId("b".repeat(15))).toBe(false);
    expect(isValidSpanId("b".repeat(17))).toBe(false);
  });

  it("rejects empty string", () => {
    expect(isValidSpanId("")).toBe(false);
  });

  it("rejects non-hex characters", () => {
    expect(isValidSpanId("z".repeat(16))).toBe(false);
  });
});

// ---------------------------------------------------------------------------
// generateTraceId
// ---------------------------------------------------------------------------

describe("generateTraceId", () => {
  it("returns a 32-character hex string", () => {
    const id = generateTraceId();
    expect(id).toMatch(/^[0-9a-f]{32}$/);
  });

  it("returns a unique value on each call", () => {
    expect(generateTraceId()).not.toBe(generateTraceId());
  });
});

// ---------------------------------------------------------------------------
// generateSpanId
// ---------------------------------------------------------------------------

describe("generateSpanId", () => {
  it("returns a 16-character hex string", () => {
    const id = generateSpanId();
    expect(id).toMatch(/^[0-9a-f]{16}$/);
  });

  it("returns a unique value on each call", () => {
    expect(generateSpanId()).not.toBe(generateSpanId());
  });
});

// ---------------------------------------------------------------------------
// toNanoString
// ---------------------------------------------------------------------------

describe("toNanoString", () => {
  it("converts milliseconds to nanoseconds string", () => {
    expect(toNanoString(1000)).toBe("1000000000");
  });

  it("handles zero", () => {
    expect(toNanoString(0)).toBe("0");
  });

  it("handles a realistic GitHub Actions timestamp without precision loss", () => {
    const ms = 1700000000000; // 2023-11-14T22:13:20Z
    const nanos = toNanoString(ms);
    expect(nanos).toBe("1700000000000000000");
  });

  it("truncates fractional milliseconds", () => {
    // 1500.9 ms should truncate to 1500
    expect(toNanoString(1500.9)).toBe("1500000000");
  });
});

// ---------------------------------------------------------------------------
// buildAttr
// ---------------------------------------------------------------------------

describe("buildAttr", () => {
  it("uses the generated attribute registry and preserves caller-defined keys", () => {
    expect(buildAttr("gh-aw.work_queue.snapshot.present", true).key).toBe("gh-aw.work_queue.snapshot.present");
    expect(buildAttr("custom.attribute", true).key).toBe("custom.attribute");
  });

  it("returns stringValue for string input", () => {
    expect(buildAttr("k", "v")).toEqual({ key: "k", value: { stringValue: "v" } });
  });

  it("returns intValue for number input", () => {
    expect(buildAttr("k", 42)).toEqual({ key: "k", value: { intValue: 42 } });
  });

  it("returns doubleValue for non-integer numbers", () => {
    expect(buildAttr("k", 1.25)).toEqual({ key: "k", value: { doubleValue: 1.25 } });
  });

  it("returns boolValue for boolean input", () => {
    expect(buildAttr("k", true)).toEqual({ key: "k", value: { boolValue: true } });
    expect(buildAttr("k", false)).toEqual({ key: "k", value: { boolValue: false } });
  });

  it("coerces non-string non-number non-boolean to stringValue", () => {
    // @ts-expect-error intentional type violation for coverage
    expect(buildAttr("k", null).value).toHaveProperty("stringValue");
  });
});

describe("buildDoubleAttr", () => {
  it("returns doubleValue for integer 0", () => {
    expect(buildDoubleAttr("k", 0)).toEqual({ key: "k", value: { doubleValue: 0 } });
  });

  it("returns doubleValue for positive float", () => {
    expect(buildDoubleAttr("k", 1.25)).toEqual({ key: "k", value: { doubleValue: 1.25 } });
  });

  it("returns doubleValue for positive integer", () => {
    expect(buildDoubleAttr("k", 42)).toEqual({ key: "k", value: { doubleValue: 42 } });
  });

  it("falls back to doubleValue 0 for non-finite values", () => {
    expect(buildDoubleAttr("k", Infinity).value).toEqual({ doubleValue: 0 });
    expect(buildDoubleAttr("k", NaN).value).toEqual({ doubleValue: 0 });
  });
});

describe("buildCurrentWorkflowCallId", () => {
  it("includes workflow ref so reusable workflow invocations in one run stay distinct", () => {
    expect(buildCurrentWorkflowCallId("12345", "2", "owner/repo/.github/workflows/test.yml@refs/heads/main")).toBe("12345-2:owner/repo/.github/workflows/test.yml@refs/heads/main");
  });

  it("defaults the attempt to 1 when omitted", () => {
    expect(buildCurrentWorkflowCallId("12345", "", "owner/repo/.github/workflows/test.yml@refs/heads/main")).toBe("12345-1:owner/repo/.github/workflows/test.yml@refs/heads/main");
  });

  it("returns empty string when run id is unavailable", () => {
    expect(buildCurrentWorkflowCallId("", "2")).toBe("");
  });
});

describe("buildEpisodeAttributesFromContext", () => {
  it("prefers canonical lineage fields and keeps workflow_call aliases for compatibility", () => {
    process.env.GITHUB_WORKFLOW_REF = "owner/repo/.github/workflows/child.yml@refs/heads/main";
    const attrs = buildEpisodeAttributesFromContext(
      {
        context: {
          episode_id: "episode-42",
          hop_id: "200-3:owner/repo/.github/workflows/parent.yml@refs/heads/main",
          parent_hop_id: "199-1:owner/repo/.github/workflows/root.yml@refs/heads/main",
          origin_event: "workflow_run",
          root_repo: "owner/repo",
          root_workflow_id: "owner/repo/.github/workflows/root.yml@refs/heads/main",
          workflow_call_id: "200-3:owner/repo/.github/workflows/parent.yml@refs/heads/main",
        },
      },
      "200",
      "3"
    );
    expect(attrs).toContainEqual({ key: "gh-aw.episode.id", value: { stringValue: "episode-42" } });
    expect(attrs).toContainEqual({ key: "gh-aw.episode.kind", value: { stringValue: "workflow_call" } });
    expect(attrs).toContainEqual({ key: "gh-aw.hop.id", value: { stringValue: "200-3:owner/repo/.github/workflows/child.yml@refs/heads/main" } });
    expect(attrs).toContainEqual({ key: "gh-aw.hop.parent_id", value: { stringValue: "200-3:owner/repo/.github/workflows/parent.yml@refs/heads/main" } });
    expect(attrs).toContainEqual({ key: "gh-aw.origin.event", value: { stringValue: "workflow_run" } });
    expect(attrs).toContainEqual({ key: "gh-aw.root.repo", value: { stringValue: "owner/repo" } });
    expect(attrs).toContainEqual({ key: "gh-aw.root.workflow_id", value: { stringValue: "owner/repo/.github/workflows/root.yml@refs/heads/main" } });
    expect(attrs).toContainEqual({ key: "gh-aw.workflow_call.id", value: { stringValue: "200-3:owner/repo/.github/workflows/child.yml@refs/heads/main" } });
    expect(attrs).toContainEqual({ key: "gh-aw.workflow_call.parent_id", value: { stringValue: "200-3:owner/repo/.github/workflows/parent.yml@refs/heads/main" } });
  });

  it("falls back to legacy workflow_call_id when canonical lineage fields are absent", () => {
    process.env.GITHUB_WORKFLOW_REF = "owner/repo/.github/workflows/child.yml@refs/heads/main";
    const attrs = buildEpisodeAttributesFromContext({ context: { workflow_call_id: "200-3:owner/repo/.github/workflows/parent.yml@refs/heads/main" } }, "200", "3");
    expect(attrs).toContainEqual({ key: "gh-aw.episode.id", value: { stringValue: "200-3:owner/repo/.github/workflows/parent.yml@refs/heads/main" } });
    expect(attrs).toContainEqual({ key: "gh-aw.hop.id", value: { stringValue: "200-3:owner/repo/.github/workflows/child.yml@refs/heads/main" } });
    expect(attrs).toContainEqual({ key: "gh-aw.hop.parent_id", value: { stringValue: "200-3:owner/repo/.github/workflows/parent.yml@refs/heads/main" } });
  });

  it("falls back to the current run when no inherited lineage exists", () => {
    process.env.GITHUB_WORKFLOW_REF = "owner/repo/.github/workflows/root.yml@refs/heads/main";
    const attrs = buildEpisodeAttributesFromContext({}, "300", "4");
    expect(attrs).toContainEqual({ key: "gh-aw.episode.id", value: { stringValue: "300-4:owner/repo/.github/workflows/root.yml@refs/heads/main" } });
    expect(attrs).toContainEqual({ key: "gh-aw.episode.kind", value: { stringValue: "run" } });
    expect(attrs).toContainEqual({ key: "gh-aw.hop.id", value: { stringValue: "300-4:owner/repo/.github/workflows/root.yml@refs/heads/main" } });
    expect(attrs).toContainEqual({ key: "gh-aw.workflow_call.id", value: { stringValue: "300-4:owner/repo/.github/workflows/root.yml@refs/heads/main" } });
    const keys = attrs.map(attr => attr.key);
    expect(keys).not.toContain("gh-aw.workflow_call.parent_id");
  });

  it("retains the parent when context already describes the current hop", () => {
    vi.stubEnv("GITHUB_WORKFLOW_REF", "owner/repo/.github/workflows/current.yml@refs/heads/main");
    const attrs = buildEpisodeAttributesFromContext({ context: { episode_id: "root-episode", hop_id: "200-1:owner/repo/.github/workflows/current.yml@refs/heads/main", parent_hop_id: "caller" } }, "200", "1");
    expect(attrs).toContainEqual(buildAttr("gh-aw.hop.parent_id", "caller"));
    expect(attrs).toContainEqual(buildAttr("gh-aw.workflow_call.parent_id", "caller"));
    vi.unstubAllEnvs();
  });

  it("does not emit a self-parent for root context", () => {
    vi.stubEnv("GITHUB_WORKFLOW_REF", "owner/repo/.github/workflows/root.yml@refs/heads/main");
    const hopId = "100-1:owner/repo/.github/workflows/root.yml@refs/heads/main";
    const attrs = buildEpisodeAttributesFromContext({ context: { episode_id: hopId, hop_id: hopId, parent_hop_id: "" } }, "100", "1");
    expect(attrs).toContainEqual(buildAttr("gh-aw.episode.kind", "run"));
    expect(attrs.map(attr => attr.key)).not.toContain("gh-aw.hop.parent_id");
    vi.unstubAllEnvs();
  });
});

// ---------------------------------------------------------------------------
// buildOTLPPayload
// ---------------------------------------------------------------------------

describe("buildOTLPPayload", () => {
  it("produces a valid OTLP resourceSpans structure", () => {
    const traceId = "a".repeat(32);
    const spanId = "b".repeat(16);
    const payload = buildOTLPPayload({
      traceId,
      spanId,
      spanName: "gh-aw.job.setup",
      startMs: 1000,
      endMs: 2000,
      serviceName: "gh-aw",
      scopeVersion: "v1.2.3",
      attributes: [buildAttr("foo", "bar")],
    });

    expect(payload.resourceSpans).toHaveLength(1);
    const rs = payload.resourceSpans[0];

    // Resource
    expect(rs.resource.attributes).toContainEqual({ key: "service.name", value: { stringValue: "gh-aw" } });
    expect(rs.resource.attributes).toContainEqual({ key: "service.version", value: { stringValue: "v1.2.3" } });

    // Scope — name is always "gh-aw"; version comes from scopeVersion
    expect(rs.scopeSpans).toHaveLength(1);
    expect(rs.scopeSpans[0].scope.name).toBe("gh-aw");
    expect(rs.scopeSpans[0].scope.version).toBe("v1.2.3");

    // Span
    const span = rs.scopeSpans[0].spans[0];
    expect(span.traceId).toBe(traceId);
    expect(span.spanId).toBe(spanId);
    expect(span.name).toBe("gh-aw.job.setup");
    expect(span.kind).toBe(SPAN_KIND_INTERNAL);
    expect(span.startTimeUnixNano).toBe(toNanoString(1000));
    expect(span.endTimeUnixNano).toBe(toNanoString(2000));
    expect(span.status.code).toBe(1);
    expect(span.attributes).toContainEqual({ key: "foo", value: { stringValue: "bar" } });
  });

  it("uses 'unknown' as scope version when scopeVersion is omitted", () => {
    const payload = buildOTLPPayload({
      traceId: "a".repeat(32),
      spanId: "b".repeat(16),
      spanName: "test",
      startMs: 0,
      endMs: 1,
      serviceName: "gh-aw",
      attributes: [],
    });
    expect(payload.resourceSpans[0].scopeSpans[0].scope.version).toBe("unknown");
  });

  it("omits service.version from resource attributes when scopeVersion is 'unknown'", () => {
    const payload = buildOTLPPayload({
      traceId: "a".repeat(32),
      spanId: "b".repeat(16),
      spanName: "test",
      startMs: 0,
      endMs: 1,
      serviceName: "gh-aw",
      scopeVersion: "unknown",
      attributes: [],
    });
    const resourceKeys = payload.resourceSpans[0].resource.attributes.map(a => a.key);
    expect(resourceKeys).not.toContain("service.version");
  });

  it("omits service.version from resource attributes when scopeVersion is omitted", () => {
    const payload = buildOTLPPayload({
      traceId: "a".repeat(32),
      spanId: "b".repeat(16),
      spanName: "test",
      startMs: 0,
      endMs: 1,
      serviceName: "gh-aw",
      attributes: [],
    });
    const resourceKeys = payload.resourceSpans[0].resource.attributes.map(a => a.key);
    expect(resourceKeys).not.toContain("service.version");
  });

  it("merges caller-supplied resourceAttributes into the resource block", () => {
    const payload = buildOTLPPayload({
      traceId: "a".repeat(32),
      spanId: "b".repeat(16),
      spanName: "test",
      startMs: 0,
      endMs: 1,
      serviceName: "gh-aw",
      scopeVersion: "v1.0.0",
      attributes: [],
      resourceAttributes: [buildAttr("github.repository", "owner/repo"), buildAttr("github.run_id", "123")],
    });
    const rs = payload.resourceSpans[0];
    expect(rs.resource.attributes).toContainEqual({ key: "github.repository", value: { stringValue: "owner/repo" } });
    expect(rs.resource.attributes).toContainEqual({ key: "github.run_id", value: { stringValue: "123" } });
    expect(rs.resource.attributes).toContainEqual({ key: "service.version", value: { stringValue: "v1.0.0" } });
  });

  it("includes parentSpanId in span when provided", () => {
    const payload = buildOTLPPayload({
      traceId: "a".repeat(32),
      spanId: "b".repeat(16),
      parentSpanId: "c".repeat(16),
      spanName: "test",
      startMs: 0,
      endMs: 1,
      serviceName: "gh-aw",
      attributes: [],
    });
    const span = payload.resourceSpans[0].scopeSpans[0].spans[0];
    expect(span.parentSpanId).toBe("c".repeat(16));
  });

  it("omits parentSpanId from span when not provided", () => {
    const payload = buildOTLPPayload({
      traceId: "a".repeat(32),
      spanId: "b".repeat(16),
      spanName: "test",
      startMs: 0,
      endMs: 1,
      serviceName: "gh-aw",
      attributes: [],
    });
    const span = payload.resourceSpans[0].scopeSpans[0].spans[0];
    expect(span.parentSpanId).toBeUndefined();
  });

  it("uses SPAN_KIND_INTERNAL (1) by default when kind is not specified", () => {
    const payload = buildOTLPPayload({
      traceId: "a".repeat(32),
      spanId: "b".repeat(16),
      spanName: "test",
      startMs: 0,
      endMs: 1,
      serviceName: "gh-aw",
      attributes: [],
    });
    const span = payload.resourceSpans[0].scopeSpans[0].spans[0];
    expect(span.kind).toBe(SPAN_KIND_INTERNAL);
  });

  it("uses the caller-supplied kind when specified (e.g. SPAN_KIND_SERVER)", () => {
    const payload = buildOTLPPayload({
      traceId: "a".repeat(32),
      spanId: "b".repeat(16),
      spanName: "test",
      startMs: 0,
      endMs: 1,
      serviceName: "gh-aw",
      attributes: [],
      kind: SPAN_KIND_SERVER,
    });
    const span = payload.resourceSpans[0].scopeSpans[0].spans[0];
    expect(span.kind).toBe(SPAN_KIND_SERVER);
  });

  it("includes events array in span when events are provided", () => {
    const events = [
      {
        timeUnixNano: toNanoString(1000),
        name: "exception",
        attributes: [buildAttr("exception.message", "something failed")],
      },
    ];
    const payload = buildOTLPPayload({
      traceId: "a".repeat(32),
      spanId: "b".repeat(16),
      spanName: "test",
      startMs: 0,
      endMs: 1,
      serviceName: "gh-aw",
      attributes: [],
      events,
    });
    const span = payload.resourceSpans[0].scopeSpans[0].spans[0];
    expect(span.events).toHaveLength(1);
    expect(span.events[0].name).toBe("exception");
    expect(span.events[0].attributes).toContainEqual({ key: "exception.message", value: { stringValue: "something failed" } });
  });

  it("includes multiple events when provided", () => {
    const events = [
      { timeUnixNano: toNanoString(1000), name: "exception", attributes: [buildAttr("exception.message", "error A")] },
      { timeUnixNano: toNanoString(1000), name: "exception", attributes: [buildAttr("exception.message", "error B")] },
    ];
    const payload = buildOTLPPayload({
      traceId: "a".repeat(32),
      spanId: "b".repeat(16),
      spanName: "test",
      startMs: 0,
      endMs: 1,
      serviceName: "gh-aw",
      attributes: [],
      events,
    });
    const span = payload.resourceSpans[0].scopeSpans[0].spans[0];
    expect(span.events).toHaveLength(2);
    expect(span.events[0].attributes[0].value.stringValue).toBe("error A");
    expect(span.events[1].attributes[0].value.stringValue).toBe("error B");
  });

  it("omits events from span when events array is empty", () => {
    const payload = buildOTLPPayload({
      traceId: "a".repeat(32),
      spanId: "b".repeat(16),
      spanName: "test",
      startMs: 0,
      endMs: 1,
      serviceName: "gh-aw",
      attributes: [],
      events: [],
    });
    const span = payload.resourceSpans[0].scopeSpans[0].spans[0];
    expect(span.events).toBeUndefined();
  });

  it("omits events from span when events is not provided", () => {
    const payload = buildOTLPPayload({
      traceId: "a".repeat(32),
      spanId: "b".repeat(16),
      spanName: "test",
      startMs: 0,
      endMs: 1,
      serviceName: "gh-aw",
      attributes: [],
    });
    const span = payload.resourceSpans[0].scopeSpans[0].spans[0];
    expect(span.events).toBeUndefined();
  });
});

describe("buildOTLPBatchPayload", () => {
  it("wraps multiple spans in a single OTLP payload", () => {
    const spans = [
      buildOTLPSpan({
        traceId: "a".repeat(32),
        spanId: "b".repeat(16),
        spanName: "span.one",
        startMs: 1000,
        endMs: 1001,
        attributes: [buildAttr("k1", "v1")],
      }),
      buildOTLPSpan({
        traceId: "a".repeat(32),
        spanId: "c".repeat(16),
        parentSpanId: "b".repeat(16),
        spanName: "span.two",
        startMs: 1002,
        endMs: 1003,
        attributes: [buildAttr("k2", "v2")],
      }),
    ];

    const payload = buildOTLPBatchPayload({
      serviceName: "gh-aw-batch",
      scopeVersion: "v1.0.0",
      resourceAttributes: [buildAttr("github.repository", "owner/repo")],
      spans,
    });

    expect(payload.resourceSpans).toHaveLength(1);
    expect(payload.resourceSpans[0].scopeSpans).toHaveLength(1);
    expect(payload.resourceSpans[0].scopeSpans[0].spans).toHaveLength(2);
    expect(payload.resourceSpans[0].scopeSpans[0].spans[1].parentSpanId).toBe("b".repeat(16));
    expect(payload.resourceSpans[0].resource.attributes).toContainEqual({
      key: "github.repository",
      value: { stringValue: "owner/repo" },
    });
  });
});

describe("buildOTLPBatchPayloads", () => {
  it("chunks spans into multiple payloads when maxSpansPerPayload is exceeded", () => {
    const spans = Array.from({ length: 5 }, (_, index) =>
      buildOTLPSpan({
        traceId: "d".repeat(32),
        spanId: `${index + 1}`.padStart(16, "0"),
        spanName: `span.${index + 1}`,
        startMs: 1000 + index,
        endMs: 1001 + index,
        attributes: [],
      })
    );

    const payloads = buildOTLPBatchPayloads({
      serviceName: "gh-aw-batch",
      spans,
      maxSpansPerPayload: 2,
    });

    expect(payloads).toHaveLength(3);
    expect(payloads[0].resourceSpans[0].scopeSpans[0].spans).toHaveLength(2);
    expect(payloads[1].resourceSpans[0].scopeSpans[0].spans).toHaveLength(2);
    expect(payloads[2].resourceSpans[0].scopeSpans[0].spans).toHaveLength(1);
  });
});

// ---------------------------------------------------------------------------
// sanitizeOTLPPayload
// ---------------------------------------------------------------------------

describe("sanitizeOTLPPayload", () => {
  /** Build a minimal OTLP payload with the given span and resource attributes. */
  function makePayload(spanAttrs = [], resourceAttrs = []) {
    return buildOTLPPayload({
      traceId: "a".repeat(32),
      spanId: "b".repeat(16),
      spanName: "test",
      startMs: 0,
      endMs: 1,
      serviceName: "gh-aw",
      attributes: spanAttrs,
      resourceAttributes: resourceAttrs,
    });
  }

  it("redacts span attribute values whose keys match sensitive patterns", () => {
    const payload = makePayload([buildAttr("gh.auth_token", "super-secret"), buildAttr("safe.label", "value")]);
    const sanitized = sanitizeOTLPPayload(payload);
    const attrs = sanitized.resourceSpans[0].scopeSpans[0].spans[0].attributes;
    const tokenAttr = attrs.find(a => a.key === "gh.auth_token");
    expect(tokenAttr.value.stringValue, "sensitive attribute should be redacted").toBe("[REDACTED]");
    const safeAttr = attrs.find(a => a.key === "safe.label");
    expect(safeAttr.value.stringValue, "non-sensitive attribute should be unchanged").toBe("value");
  });

  it("redacts span attributes matching all sensitive key patterns", () => {
    const sensitiveKeys = ["token", "secret", "password", "passwd", "key", "api_key", "auth", "credential", "access_key"];
    const attrs = sensitiveKeys.map(k => buildAttr(k, "should-be-redacted"));
    const payload = makePayload(attrs);
    const sanitized = sanitizeOTLPPayload(payload);
    const spanAttrs = sanitized.resourceSpans[0].scopeSpans[0].spans[0].attributes;
    for (const k of sensitiveKeys) {
      const attr = spanAttrs.find(a => a.key === k);
      expect(attr.value.stringValue, `${k} should be redacted`).toBe("[REDACTED]");
    }
  });

  it("does not redact non-sensitive compound keys containing 'key' after underscore", () => {
    const nonSensitiveKeys = ["sort_key", "cache_key", "primary_key", "partition_key"];
    const attrs = nonSensitiveKeys.map(k => buildAttr(k, "safe-value"));
    const payload = makePayload(attrs);
    const sanitized = sanitizeOTLPPayload(payload);
    const spanAttrs = sanitized.resourceSpans[0].scopeSpans[0].spans[0].attributes;
    for (const k of nonSensitiveKeys) {
      const attr = spanAttrs.find(a => a.key === k);
      expect(attr.value.stringValue, `${k} should not be redacted`).toBe("safe-value");
    }
  });

  it("redacts resource attribute values whose keys match sensitive patterns", () => {
    const payload = makePayload([], [buildAttr("db.password", "hunter2"), buildAttr("service.name", "gh-aw")]);
    const sanitized = sanitizeOTLPPayload(payload);
    const resourceAttrs = sanitized.resourceSpans[0].resource.attributes;
    const pwAttr = resourceAttrs.find(a => a.key === "db.password");
    expect(pwAttr.value.stringValue, "sensitive resource attribute should be redacted").toBe("[REDACTED]");
    const svcAttr = resourceAttrs.find(a => a.key === "service.name");
    expect(svcAttr.value.stringValue, "service.name should be unchanged").toBe("gh-aw");
  });

  it("truncates string values exceeding 1024 characters", () => {
    const longValue = "x".repeat(2000);
    const payload = makePayload([buildAttr("large.output", longValue)]);
    const sanitized = sanitizeOTLPPayload(payload);
    const attr = sanitized.resourceSpans[0].scopeSpans[0].spans[0].attributes.find(a => a.key === "large.output");
    expect(attr.value.stringValue, "value should be truncated to 1024 chars").toBe(longValue.slice(0, 1024));
  });

  it("does not redact non-string sensitive attribute values (e.g. intValue, boolValue)", () => {
    const intAttr = { key: "auth_count", value: { intValue: 42 } };
    const boolAttr = { key: "token_valid", value: { boolValue: true } };
    const payload = makePayload([intAttr, boolAttr]);
    const sanitized = sanitizeOTLPPayload(payload);
    const spanAttrs = sanitized.resourceSpans[0].scopeSpans[0].spans[0].attributes;
    const sanitizedInt = spanAttrs.find(a => a.key === "auth_count");
    expect(sanitizedInt.value.intValue, "intValue sensitive attribute should not be redacted").toBe(42);
    const sanitizedBool = spanAttrs.find(a => a.key === "token_valid");
    expect(sanitizedBool.value.boolValue, "boolValue sensitive attribute should not be redacted").toBe(true);
  });

  it("does not mutate the original payload", () => {
    const payload = makePayload([buildAttr("auth_token", "secret-value")]);
    const originalAttr = payload.resourceSpans[0].scopeSpans[0].spans[0].attributes[0];
    sanitizeOTLPPayload(payload);
    expect(originalAttr.value.stringValue, "original payload should not be mutated").toBe("secret-value");
  });

  it("returns the payload unchanged when resourceSpans is absent", () => {
    const payload = { custom: "data" };
    expect(sanitizeOTLPPayload(payload), "payload without resourceSpans should be returned as-is").toBe(payload);
  });

  it("redacts sensitive keys in span event attributes", () => {
    const payload = makePayload([]);
    // Manually add events with sensitive attributes to the span
    const span = payload.resourceSpans[0].scopeSpans[0].spans[0];
    span.events = [
      {
        timeUnixNano: "1000000000",
        name: "exception",
        attributes: [buildAttr("exception.message", "safe message"), buildAttr("auth_token", "super-secret-token")],
      },
    ];
    const sanitized = sanitizeOTLPPayload(payload);
    const events = sanitized.resourceSpans[0].scopeSpans[0].spans[0].events;
    expect(events).toHaveLength(1);
    const msgAttr = events[0].attributes.find(a => a.key === "exception.message");
    expect(msgAttr.value.stringValue, "non-sensitive event attribute should be unchanged").toBe("safe message");
    const tokenAttr = events[0].attributes.find(a => a.key === "auth_token");
    expect(tokenAttr.value.stringValue, "sensitive event attribute should be redacted").toBe("[REDACTED]");
  });

  it("truncates long string values in span event attributes", () => {
    const payload = makePayload([]);
    const span = payload.resourceSpans[0].scopeSpans[0].spans[0];
    const longValue = "y".repeat(2000);
    span.events = [
      {
        timeUnixNano: "1000000000",
        name: "exception",
        attributes: [buildAttr("exception.message", longValue)],
      },
    ];
    const sanitized = sanitizeOTLPPayload(payload);
    const events = sanitized.resourceSpans[0].scopeSpans[0].spans[0].events;
    const msgAttr = events[0].attributes.find(a => a.key === "exception.message");
    expect(msgAttr.value.stringValue.length, "long event attribute should be truncated").toBe(1024);
  });

  it("preserves span events without attributes unchanged", () => {
    const payload = makePayload([]);
    const span = payload.resourceSpans[0].scopeSpans[0].spans[0];
    span.events = [{ timeUnixNano: "1000000000", name: "custom-event" }];
    const sanitized = sanitizeOTLPPayload(payload);
    const events = sanitized.resourceSpans[0].scopeSpans[0].spans[0].events;
    expect(events).toHaveLength(1);
    expect(events[0].name).toBe("custom-event");
  });
});

// ---------------------------------------------------------------------------
// sendOTLPSpan
// ---------------------------------------------------------------------------

describe("sendOTLPSpan", () => {
  let mkdirSpy, appendSpy, spawnSyncSpy;

  beforeEach(() => {
    vi.stubGlobal("fetch", vi.fn());
    mkdirSpy = vi.spyOn(fs, "mkdirSync").mockImplementation(() => {});
    appendSpy = vi.spyOn(fs, "appendFileSync").mockImplementation(() => {});
    spawnSyncSpy = vi.spyOn(childProcess, "spawnSync");
  });

  afterEach(() => {
    vi.unstubAllGlobals();
    vi.unstubAllEnvs();
    mkdirSpy.mockRestore();
    appendSpy.mockRestore();
    spawnSyncSpy.mockRestore();
    delete process.env.HTTPS_PROXY;
    delete process.env.https_proxy;
    delete process.env.HTTP_PROXY;
    delete process.env.http_proxy;
    delete process.env.ALL_PROXY;
    delete process.env.all_proxy;
  });

  it("POSTs JSON payload to endpoint/v1/traces", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    const payload = { resourceSpans: [] };
    await expect(sendOTLPSpan("https://traces.example.com:4317", payload)).resolves.toBe(true);

    expect(mockFetch).toHaveBeenCalledOnce();
    const [url, init] = mockFetch.mock.calls[0];
    expect(url).toBe("https://traces.example.com:4317/v1/traces");
    expect(init.method).toBe("POST");
    expect(init.headers["Content-Type"]).toBe("application/json");
    expect(JSON.parse(init.body)).toEqual(payload);
  });

  it.each([Number.MAX_SAFE_INTEGER + 10_000, Number.MIN_SAFE_INTEGER - 10_000])("exports unsafe numeric attribute %s as protobuf double while preserving exact int64 strings", async value => {
    for (const key of ["HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy", "ALL_PROXY", "all_proxy"]) {
      vi.stubEnv(key, "");
    }
    vi.stubEnv("OTEL_EXPORTER_OTLP_TRACES_PROTOCOL", "http/protobuf");
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200 });
    vi.stubGlobal("fetch", mockFetch);
    const payload = buildOTLPPayload({
      traceId: "0123456789abcdef0123456789abcdef",
      spanId: "fedcba9876543210",
      spanName: "gh-aw.test",
      serviceName: "gh-aw",
      startMs: 1700000000000,
      endMs: 1700000000123,
      attributes: [buildAttr("large.count", value), { key: "exact.count", value: { intValue: "9007199254740993" } }],
    });

    await sendOTLPSpan("https://traces.example.com", payload);

    expect(mockFetch).toHaveBeenCalledOnce();
    const [url, init] = mockFetch.mock.calls[0];
    expect(url).toBe("https://traces.example.com/v1/traces");
    expect(init.headers["Content-Type"]).toBe("application/x-protobuf");
    expect(Buffer.isBuffer(init.body)).toBe(true);
    const doubleBytes = Buffer.alloc(8);
    doubleBytes.writeDoubleLE(value);
    expect(init.body.includes(Buffer.concat([Buffer.from([0x12, 0x09, 0x21]), doubleBytes]))).toBe(true);
    expect(init.body.includes(Buffer.from("1209188180808080808010", "hex"))).toBe(true);
  });

  it("strips trailing slash from endpoint before appending /v1/traces", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    await sendOTLPSpan("https://traces.example.com/", {});
    const [url] = mockFetch.mock.calls[0];
    expect(url).toBe("https://traces.example.com/v1/traces");
  });

  it("uses curl when a proxy is configured", async () => {
    process.env.HTTPS_PROXY = "http://proxy.internal:3128";
    /** @type {{ file: string, contents: string } | undefined} */
    let headerFile;
    spawnSyncSpy.mockImplementation((_command, args) => {
      const file = args[args.indexOf("--header") + 1].slice(1);
      headerFile = { file, contents: fs.readFileSync(file, "utf8") };
      return { error: undefined, status: 0, stdout: "200", stderr: "" };
    });

    await sendOTLPSpan("https://traces.example.com", { resourceSpans: [] }, { headersOverride: "Authorization=Bearer secret-token" });

    expect(fetch).not.toHaveBeenCalled();
    expect(spawnSyncSpy).toHaveBeenCalledOnce();
    const [command, args, options] = spawnSyncSpy.mock.calls[0];
    expect(command).toBe("curl");
    expect(args).toContain("https://traces.example.com/v1/traces");
    expect(args.join(" ")).not.toContain("secret-token");
    expect(headerFile?.contents).toContain("Authorization: Bearer secret-token\n");
    expect(fs.existsSync(headerFile?.file ?? "")).toBe(false);
    expect(options.input).toBe(JSON.stringify({ resourceSpans: [] }));
  });

  it.each(["%0A", "%0D", "%0D%0A"])("rejects a header value with an encoded line break (%s) before creating a header file or spawning curl", async encoded => {
    process.env.HTTPS_PROXY = "http://proxy.internal:3128";
    const mkdtempSpy = vi.spyOn(fs, "mkdtempSync");
    const warnSpy = vi.spyOn(global.core, "warning").mockImplementation(() => {});
    vi.spyOn(fs, "appendFileSync").mockImplementation(() => {});

    await expect(sendOTLPSpan("https://traces.example.com", { resourceSpans: [] }, { headersOverride: `Authorization=Bearer secret${encoded}X-Injected: evil`, maxRetries: 0 })).resolves.toBe(false);

    expect(spawnSyncSpy).not.toHaveBeenCalled();
    expect(mkdtempSpy).not.toHaveBeenCalled();
    expect(JSON.stringify(warnSpy.mock.calls)).not.toContain("secret");
  });

  it("does not spawn curl when the private header directory cannot be created", async () => {
    process.env.HTTPS_PROXY = "http://proxy.internal:3128";
    vi.spyOn(fs, "mkdtempSync").mockImplementation(() => {
      throw new Error("EACCES");
    });
    vi.spyOn(global.core, "warning").mockImplementation(() => {});
    vi.spyOn(fs, "appendFileSync").mockImplementation(() => {});

    await expect(sendOTLPSpan("https://traces.example.com", { resourceSpans: [] }, { headersOverride: "Authorization=Bearer secret-token", maxRetries: 0 })).resolves.toBe(false);
    expect(spawnSyncSpy).not.toHaveBeenCalled();
  });

  it("keeps the export result when the header directory cannot be removed", async () => {
    process.env.HTTPS_PROXY = "http://proxy.internal:3128";
    /** @type {string} */
    let headerFile = "";
    spawnSyncSpy.mockImplementation((_command, args) => {
      headerFile = args[args.indexOf("--header") + 1].slice(1);
      return { error: undefined, status: 0, stdout: "200", stderr: "" };
    });
    const rmSpy = vi.spyOn(fs, "rmSync").mockImplementationOnce(() => {
      throw new Error("EBUSY");
    });
    const warnSpy = vi.spyOn(global.core, "warning").mockImplementation(() => {});
    try {
      await sendOTLPSpan("https://traces.example.com", { resourceSpans: [] }, { headersOverride: "Authorization=Bearer secret-token", maxRetries: 0 });
      expect(spawnSyncSpy).toHaveBeenCalledOnce();
      expect(warnSpy.mock.calls.flat().join("\n")).toContain("failed to remove OTLP header directory");
      expect(warnSpy.mock.calls.flat().join("\n")).not.toContain("secret-token");
    } finally {
      rmSpy.mockRestore();
      if (headerFile) fs.rmSync(path.dirname(headerFile), { recursive: true, force: true });
    }
  });

  it("warns (does not throw) when server returns non-2xx status on all retries", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: false, status: 400, statusText: "Bad Request" });
    vi.stubGlobal("fetch", mockFetch);
    const warnSpy = vi.spyOn(global.core, "warning").mockImplementation(() => {});
    const writeSpy = vi.spyOn(fs, "writeFileSync").mockImplementation(() => {});

    // Should not throw
    await expect(sendOTLPSpan("https://traces.example.com", {}, { maxRetries: 1, baseDelayMs: 1 })).resolves.toBe(false);

    // Two attempts (1 initial + 1 retry)
    expect(mockFetch).toHaveBeenCalledTimes(2);
    expect(warnSpy).toHaveBeenCalledTimes(2);
    expect(warnSpy.mock.calls[0][0]).toContain("attempt 1/2 failed");
    expect(warnSpy.mock.calls[1][0]).toContain("failed after 2 attempts");
    expect(writeSpy).toHaveBeenCalled();

    writeSpy.mockRestore();
    warnSpy.mockRestore();
  });

  it("records OTLP export failure host, status, and reason details", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: false, status: 401, statusText: "Unauthorized" });
    vi.stubGlobal("fetch", mockFetch);
    const appendSpy = vi.spyOn(fs, "appendFileSync").mockImplementation(() => {});

    await expect(sendOTLPSpan("https://collector.example.com:4318", {}, { maxRetries: 0, skipJSONL: true })).resolves.toBe(false);

    expect(appendSpy).toHaveBeenCalledWith("/tmp/gh-aw/otlp-export-errors.jsonl", `${JSON.stringify({ host: "collector.example.com:4318", status: 401, reason: "Unauthorized" })}\n`);

    appendSpy.mockRestore();
  });

  it.each([401, 403])("does not retry permanent HTTP %i authorization failures", async status => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: false, status, statusText: status === 401 ? "Unauthorized" : "Forbidden" });
    vi.stubGlobal("fetch", mockFetch);
    const warnSpy = vi.spyOn(global.core, "warning").mockImplementation(() => {});
    const writeSpy = vi.spyOn(fs, "writeFileSync").mockImplementation(() => {});

    await expect(sendOTLPSpan("https://collector.example.com", { resourceSpans: [] }, { baseDelayMs: 1 })).resolves.toBe(false);

    expect(mockFetch).toHaveBeenCalledOnce();
    expect(warnSpy).toHaveBeenCalledOnce();
    expect(warnSpy.mock.calls[0][0]).toContain("authorization header and write permissions");
    expect(warnSpy.mock.calls[0][0]).toContain("unchanged credentials will not be retried");
    expect(appendSpy).toHaveBeenCalledWith(OTEL_JSONL_PATH, expect.stringContaining('"resourceSpans":[]'));
    expect(appendSpy).toHaveBeenCalledWith("/tmp/gh-aw/otlp-export-errors.jsonl", expect.stringContaining(`"status":${status}`));

    writeSpy.mockRestore();
    warnSpy.mockRestore();
  });

  it.each([401, 403])("does not retry proxy transport HTTP %i authorization failures", async status => {
    process.env.HTTPS_PROXY = "http://proxy.internal:3128";
    spawnSyncSpy.mockReturnValue({ error: undefined, status: 0, stdout: String(status), stderr: "" });
    const warnSpy = vi.spyOn(global.core, "warning").mockImplementation(() => {});
    const writeSpy = vi.spyOn(fs, "writeFileSync").mockImplementation(() => {});

    await expect(sendOTLPSpan("https://collector.example.com", {}, { baseDelayMs: 1, skipJSONL: true })).resolves.toBe(false);

    expect(spawnSyncSpy).toHaveBeenCalledOnce();
    expect(fetch).not.toHaveBeenCalled();
    expect(warnSpy).toHaveBeenCalledOnce();
    expect(appendSpy).toHaveBeenCalledWith("/tmp/gh-aw/otlp-export-errors.jsonl", expect.stringContaining(`"status":${status}`));

    writeSpy.mockRestore();
    warnSpy.mockRestore();
  });

  it("falls back to HTTP status when curl reports non-2xx with statusText OK", async () => {
    process.env.HTTPS_PROXY = "http://proxy.internal:3128";
    spawnSyncSpy.mockReturnValue({ error: undefined, status: 0, stdout: "401", stderr: "" });
    const appendSpy = vi.spyOn(fs, "appendFileSync").mockImplementation(() => {});

    await expect(sendOTLPSpan("https://collector.example.com:4318", {}, { maxRetries: 0, skipJSONL: true })).resolves.toBe(false);

    expect(appendSpy).toHaveBeenCalledWith("/tmp/gh-aw/otlp-export-errors.jsonl", `${JSON.stringify({ host: "collector.example.com:4318", status: 401, reason: "HTTP 401" })}\n`);

    appendSpy.mockRestore();
  });

  it("sanitizes OTLP export failure reasons before logging and persisting them", async () => {
    const mockFetch = vi.fn().mockRejectedValue(new Error("Failed to parse URL from https://user:secret@collector.example.com/v1/traces?token=abc"));
    vi.stubGlobal("fetch", mockFetch);
    const appendSpy = vi.spyOn(fs, "appendFileSync").mockImplementation(() => {});
    const warnSpy = vi.spyOn(global.core, "warning").mockImplementation(() => {});

    await expect(sendOTLPSpan("https://user:secret@collector.example.com:4318?token=abc", {}, { maxRetries: 0, skipJSONL: true })).resolves.toBe(false);

    expect(appendSpy).toHaveBeenCalledWith("/tmp/gh-aw/otlp-export-errors.jsonl", `${JSON.stringify({ host: "collector.example.com:4318", reason: "Failed to parse URL from [REDACTED]" })}\n`);
    expect(warnSpy).toHaveBeenCalledWith("OTLP export error after 1 attempts: Failed to parse URL from [REDACTED]");

    appendSpy.mockRestore();
  });

  it("retries on failure and succeeds on second attempt", async () => {
    const mockFetch = vi.fn().mockResolvedValueOnce({ ok: false, status: 503, statusText: "Service Unavailable" }).mockResolvedValueOnce({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);
    const warnSpy = vi.spyOn(global.core, "warning").mockImplementation(() => {});

    await sendOTLPSpan("https://traces.example.com", {}, { maxRetries: 2, baseDelayMs: 1 });

    expect(mockFetch).toHaveBeenCalledTimes(2);
    expect(warnSpy).toHaveBeenCalledTimes(1);
    expect(warnSpy.mock.calls[0][0]).toContain("attempt 1/3 failed");

    warnSpy.mockRestore();
  });

  it("warns (does not throw) when fetch rejects on all retries", async () => {
    const mockFetch = vi.fn().mockRejectedValue(new Error("network error"));
    vi.stubGlobal("fetch", mockFetch);
    const warnSpy = vi.spyOn(global.core, "warning").mockImplementation(() => {});
    const writeSpy = vi.spyOn(fs, "writeFileSync").mockImplementation(() => {});

    await expect(sendOTLPSpan("https://traces.example.com", {}, { maxRetries: 1, baseDelayMs: 1 })).resolves.toBe(false);

    expect(mockFetch).toHaveBeenCalledTimes(2);
    expect(warnSpy.mock.calls[1][0]).toContain("error after 2 attempts");
    expect(writeSpy).toHaveBeenCalled();
    expect(writeSpy.mock.calls[0][0]).toBe("/tmp/gh-aw/otlp-export-errors.count");

    writeSpy.mockRestore();
    warnSpy.mockRestore();
  });
});

describe("hasProxyConfigured", () => {
  afterEach(() => {
    delete process.env.HTTPS_PROXY;
    delete process.env.https_proxy;
    delete process.env.HTTP_PROXY;
    delete process.env.http_proxy;
    delete process.env.ALL_PROXY;
    delete process.env.all_proxy;
  });

  it("returns false when no proxy environment is set", () => {
    expect(hasProxyConfigured("https://traces.example.com")).toBe(false);
  });

  it("detects HTTPS proxy settings for HTTPS endpoints", () => {
    process.env.HTTPS_PROXY = "http://proxy.internal:3128";
    expect(hasProxyConfigured("https://traces.example.com")).toBe(true);
  });
});

// ---------------------------------------------------------------------------
// readLastRateLimitEntry
// ---------------------------------------------------------------------------

describe("readLastRateLimitEntry", () => {
  let readFileSpy;

  beforeEach(() => {
    readFileSpy = vi.spyOn(fs, "readFileSync").mockImplementation(() => {
      throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
    });
  });

  afterEach(() => {
    readFileSpy.mockRestore();
  });

  it("returns null when the file does not exist", () => {
    expect(readLastRateLimitEntry()).toBeNull();
  });

  it("returns null when the file is empty", () => {
    readFileSpy.mockImplementation(filePath => {
      if (filePath === GITHUB_RATE_LIMITS_JSONL_PATH) return "";
      throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
    });
    expect(readLastRateLimitEntry()).toBeNull();
  });

  it("returns null when the file contains only blank lines", () => {
    readFileSpy.mockImplementation(filePath => {
      if (filePath === GITHUB_RATE_LIMITS_JSONL_PATH) return "\n\n  \n";
      throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
    });
    expect(readLastRateLimitEntry()).toBeNull();
  });

  it("returns the parsed entry for a single-line file", () => {
    const entry = { resource: "core", limit: 5000, remaining: 4823, used: 177 };
    readFileSpy.mockImplementation(filePath => {
      if (filePath === GITHUB_RATE_LIMITS_JSONL_PATH) return JSON.stringify(entry) + "\n";
      throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
    });
    expect(readLastRateLimitEntry()).toEqual(entry);
  });

  it("returns the last entry for a multi-line file", () => {
    const first = { resource: "core", remaining: 4900 };
    const last = { resource: "core", remaining: 4500 };
    readFileSpy.mockImplementation(filePath => {
      if (filePath === GITHUB_RATE_LIMITS_JSONL_PATH) {
        return JSON.stringify(first) + "\n" + JSON.stringify(last) + "\n";
      }
      throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
    });
    expect(readLastRateLimitEntry()).toEqual(last);
  });

  it("returns null when the last line is invalid JSON", () => {
    readFileSpy.mockImplementation(filePath => {
      if (filePath === GITHUB_RATE_LIMITS_JSONL_PATH) return "not valid json\n";
      throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
    });
    expect(readLastRateLimitEntry()).toBeNull();
  });

  it("returns the last valid entry when the final line is malformed (truncated write)", () => {
    const valid = { resource: "core", remaining: 4999 };
    readFileSpy.mockImplementation(filePath => {
      if (filePath === GITHUB_RATE_LIMITS_JSONL_PATH) {
        return JSON.stringify(valid) + "\ntruncated-";
      }
      throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
    });
    // parseJsonlContent drops the malformed trailing line; the last valid entry is returned.
    expect(readLastRateLimitEntry()).toEqual(valid);
  });
});

// ---------------------------------------------------------------------------
// appendToOTLPJSONL
// ---------------------------------------------------------------------------

describe("appendToOTLPJSONL", () => {
  let mkdirSpy, appendSpy;

  beforeEach(() => {
    mkdirSpy = vi.spyOn(fs, "mkdirSync").mockImplementation(() => {});
    appendSpy = vi.spyOn(fs, "appendFileSync").mockImplementation(() => {});
  });

  afterEach(() => {
    mkdirSpy.mockRestore();
    appendSpy.mockRestore();
  });

  it("writes payload as a JSON line to OTEL_JSONL_PATH", () => {
    const payload = { resourceSpans: [{ spans: [] }] };
    appendToOTLPJSONL(payload);

    expect(appendSpy).toHaveBeenCalledOnce();
    const [filePath, content] = appendSpy.mock.calls[0];
    expect(filePath).toBe(OTEL_JSONL_PATH);
    expect(content).toBe(JSON.stringify(payload) + "\n");
  });

  it("ensures /tmp/gh-aw directory exists before writing", () => {
    appendToOTLPJSONL({});

    expect(mkdirSpy).toHaveBeenCalledWith("/tmp/gh-aw", { recursive: true });
  });

  it("does not throw when appendFileSync fails", () => {
    appendSpy.mockImplementation(() => {
      throw new Error("disk full");
    });

    expect(() => appendToOTLPJSONL({ spans: [] })).not.toThrow();
  });
});

// ---------------------------------------------------------------------------
// sendOTLPSpan – JSONL mirror
// ---------------------------------------------------------------------------

describe("sendOTLPSpan JSONL mirror", () => {
  let mkdirSpy, appendSpy;

  beforeEach(() => {
    mkdirSpy = vi.spyOn(fs, "mkdirSync").mockImplementation(() => {});
    appendSpy = vi.spyOn(fs, "appendFileSync").mockImplementation(() => {});
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" }));
  });

  afterEach(() => {
    mkdirSpy.mockRestore();
    appendSpy.mockRestore();
    vi.unstubAllGlobals();
  });

  it("mirrors the payload to otel.jsonl even when fetch succeeds", async () => {
    const payload = { resourceSpans: [] };
    await sendOTLPSpan("https://traces.example.com", payload);

    expect(appendSpy).toHaveBeenCalledOnce();
    const [filePath, content] = appendSpy.mock.calls[0];
    expect(filePath).toBe(OTEL_JSONL_PATH);
    expect(content).toBe(JSON.stringify(payload) + "\n");
  });

  it("mirrors the payload to otel.jsonl even when fetch fails all retries", async () => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue({ ok: false, status: 503, statusText: "Unavailable" }));
    const warnSpy = vi.spyOn(global.core, "warning").mockImplementation(() => {});

    const payload = { resourceSpans: [{ note: "retry-test" }] };
    await sendOTLPSpan("https://traces.example.com", payload, { maxRetries: 1, baseDelayMs: 1 });

    const otelCall = appendSpy.mock.calls.find(([filePath]) => filePath === OTEL_JSONL_PATH);
    expect(otelCall).toBeTruthy();
    expect(otelCall[1]).toBe(JSON.stringify(payload) + "\n");

    warnSpy.mockRestore();
  });

  it("skips JSONL mirror when skipJSONL is true", async () => {
    const payload = { resourceSpans: [{ note: "skip-test" }] };
    await sendOTLPSpan("https://traces.example.com", payload, { skipJSONL: true });

    expect(appendSpy).not.toHaveBeenCalled();
    expect(fetch).toHaveBeenCalledOnce();
  });
});

// ---------------------------------------------------------------------------
// parseOTLPHeaders
// ---------------------------------------------------------------------------

describe("parseOTLPHeaders", () => {
  it("returns empty object for empty/null/whitespace input", () => {
    expect(parseOTLPHeaders("")).toEqual({});
    expect(parseOTLPHeaders("   ")).toEqual({});
  });

  it("parses a single key=value pair", () => {
    expect(parseOTLPHeaders("Authorization=Bearer mytoken")).toEqual({ Authorization: "Bearer mytoken" });
  });

  it("parses multiple comma-separated key=value pairs", () => {
    expect(parseOTLPHeaders("X-Tenant=acme,X-Region=us-east-1")).toEqual({
      "X-Tenant": "acme",
      "X-Region": "us-east-1",
    });
  });

  it("handles percent-encoded values", () => {
    expect(parseOTLPHeaders("Authorization=Bearer%20tok%3Dvalue")).toEqual({ Authorization: "Bearer tok=value" });
  });

  it("decodes before trimming so encoded whitespace at edges is preserved", () => {
    // %20 at start/end of value should survive: decode first, then trim removes nothing
    expect(parseOTLPHeaders("X-Token=abc%20def")).toEqual({ "X-Token": "abc def" });
  });

  it("handles values containing = signs (only first = is delimiter)", () => {
    expect(parseOTLPHeaders("Authorization=Bearer base64==")).toEqual({ Authorization: "Bearer base64==" });
  });

  it("parses Sentry OTLP header format (value contains space and embedded = sign)", () => {
    // Sentry's OTLP auth header: x-sentry-auth: Sentry sentry_key=<key>
    // The value "Sentry sentry_key=abc123" contains both a space and an embedded =.
    expect(parseOTLPHeaders("x-sentry-auth=Sentry sentry_key=abc123def456")).toEqual({
      "x-sentry-auth": "Sentry sentry_key=abc123def456",
    });
  });

  it("parses Sentry header combined with another header", () => {
    expect(parseOTLPHeaders("x-sentry-auth=Sentry sentry_key=mykey,x-custom=value")).toEqual({
      "x-sentry-auth": "Sentry sentry_key=mykey",
      "x-custom": "value",
    });
  });

  it("skips malformed pairs with no =", () => {
    const result = parseOTLPHeaders("Valid=value,malformedNoEquals");
    expect(result).toEqual({ Valid: "value" });
  });

  it("skips pairs with empty key", () => {
    const result = parseOTLPHeaders("=value,Good=ok");
    expect(result).toEqual({ Good: "ok" });
  });
});

// ---------------------------------------------------------------------------
// sendOTLPSpan headers
// ---------------------------------------------------------------------------

describe("sendOTLPSpan with OTEL_EXPORTER_OTLP_HEADERS", () => {
  const savedHeaders = process.env.OTEL_EXPORTER_OTLP_HEADERS;
  let mkdirSpy, appendSpy;

  beforeEach(() => {
    vi.stubGlobal("fetch", vi.fn());
    delete process.env.OTEL_EXPORTER_OTLP_HEADERS;
    mkdirSpy = vi.spyOn(fs, "mkdirSync").mockImplementation(() => {});
    appendSpy = vi.spyOn(fs, "appendFileSync").mockImplementation(() => {});
  });

  afterEach(() => {
    vi.unstubAllGlobals();
    mkdirSpy.mockRestore();
    appendSpy.mockRestore();
    if (savedHeaders !== undefined) {
      process.env.OTEL_EXPORTER_OTLP_HEADERS = savedHeaders;
    } else {
      delete process.env.OTEL_EXPORTER_OTLP_HEADERS;
    }
  });

  it("includes custom headers when OTEL_EXPORTER_OTLP_HEADERS is set", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.OTEL_EXPORTER_OTLP_HEADERS = "Authorization=Bearer mytoken,X-Tenant=acme";
    await sendOTLPSpan("https://traces.example.com", {});

    const [, init] = mockFetch.mock.calls[0];
    expect(init.headers["Authorization"]).toBe("Bearer mytoken");
    expect(init.headers["X-Tenant"]).toBe("acme");
    expect(init.headers["Content-Type"]).toBe("application/json");
  });

  it("does not add extra headers when OTEL_EXPORTER_OTLP_HEADERS is absent", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    await sendOTLPSpan("https://traces.example.com", {});

    const [, init] = mockFetch.mock.calls[0];
    expect(Object.keys(init.headers)).toEqual(["Content-Type"]);
  });
});

// ---------------------------------------------------------------------------
// buildGitHubActionsResourceAttributes
// ---------------------------------------------------------------------------

describe("buildGitHubActionsResourceAttributes", () => {
  const savedOTELResourceAttributes = process.env.OTEL_RESOURCE_ATTRIBUTES;

  afterEach(() => {
    if (savedOTELResourceAttributes === undefined) {
      delete process.env.OTEL_RESOURCE_ATTRIBUTES;
    } else {
      process.env.OTEL_RESOURCE_ATTRIBUTES = savedOTELResourceAttributes;
    }
  });

  it("parses escaped commas, equals signs, and backslashes in OTEL_RESOURCE_ATTRIBUTES", () => {
    process.env.OTEL_RESOURCE_ATTRIBUTES = "gh\\=aw.workflow.name=Daily\\\\ Token\\, Report,service.version=1.2.3";

    const attrs = Object.fromEntries(
      buildGitHubActionsResourceAttributes({
        repository: "owner/repo",
        runId: "987654321",
        staged: false,
      }).map(attr => [attr.key, attr.value.stringValue])
    );

    expect(attrs["gh=aw.workflow.name"]).toBe("Daily\\ Token, Report");
    expect(attrs["service.version"]).toBe("1.2.3");
  });

  it("parses percent-encoded OTEL_RESOURCE_ATTRIBUTES values", () => {
    process.env.OTEL_RESOURCE_ATTRIBUTES = "gh-aw.workflow.name=Daily%20Token%2C%20Report,gh-aw.engine.id=claude%3Dsonnet%5C4,service.version=1.2.3";

    const attrs = Object.fromEntries(
      buildGitHubActionsResourceAttributes({
        repository: "owner/repo",
        runId: "987654321",
        staged: false,
      }).map(attr => [attr.key, attr.value.stringValue])
    );

    expect(attrs["gh-aw.workflow.name"]).toBe("Daily Token, Report");
    expect(attrs["gh-aw.engine.id"]).toBe("claude=sonnet\\4");
    expect(attrs["service.version"]).toBe("1.2.3");
  });

  it("adds standard resource aliases without overriding supplied values", () => {
    process.env.OTEL_RESOURCE_ATTRIBUTES = "cicd.pipeline.name=custom,cicd.pipeline.run.id=custom-run,vcs.ref.head.name=custom-ref,deployment.environment.name=custom-env";
    const attributes = Object.fromEntries(
      buildGitHubActionsResourceAttributes({
        repository: "owner/repo",
        runId: "123",
        workflowName: "CI",
        job: "agent",
        refName: "main",
        sha: "abc123",
        staged: true,
      }).map(attr => [attr.key, attr.value.stringValue])
    );

    expect(attributes["cicd.pipeline.name"]).toBe("custom");
    expect(attributes["cicd.pipeline.run.id"]).toBe("custom-run");
    expect(attributes["cicd.pipeline.task.name"]).toBe("agent");
    expect(attributes["vcs.provider.name"]).toBe("github");
    expect(attributes["vcs.repository.url.full"]).toBe("https://github.com/owner/repo");
    expect(attributes["vcs.ref.head.name"]).toBe("custom-ref");
    expect(attributes["vcs.ref.head.revision"]).toBe("abc123");
    expect(attributes["cicd.pipeline.run.url.full"]).toBe(attributes["github.actions.run_url"]);
    expect(attributes["deployment.environment"]).toBe("staging");
    expect(attributes["deployment.environment.name"]).toBe("custom-env");
  });

  it("uses GITHUB_WORKFLOW for the standard pipeline name", () => {
    const previousWorkflow = process.env.GITHUB_WORKFLOW;
    process.env.GITHUB_WORKFLOW = "Reusable Caller";
    try {
      const attributes = Object.fromEntries(buildGitHubActionsResourceAttributes({ repository: "owner/repo", workflowName: "Logical Workflow", staged: false }).map(attr => [attr.key, attr.value.stringValue]));
      expect(attributes["cicd.pipeline.name"]).toBe("Reusable Caller");
    } finally {
      if (previousWorkflow === undefined) delete process.env.GITHUB_WORKFLOW;
      else process.env.GITHUB_WORKFLOW = previousWorkflow;
    }
  });

  it("uses only deployment.environment.name for the opt-in", () => {
    process.env.OTEL_SEMCONV_STABILITY_OPT_IN = "http, gen_ai_v1";
    const attributes = buildGitHubActionsResourceAttributes({ repository: "owner/repo", runId: "123", staged: false });
    expect(attributes.map(attr => attr.key)).not.toContain("deployment.environment");
    expect(attributes).toContainEqual({ key: "deployment.environment.name", value: { stringValue: "production" } });
  });
});

describe("GenAI semantic convention helpers", () => {
  it.each([
    ["copilot", "github"],
    ["claude", "anthropic"],
    ["codex", "openai"],
    ["gemini", "gcp.gen_ai"],
    ["custom-engine", "custom-engine"],
  ])("maps engine %s to provider %s", (engine, provider) => {
    expect(resolveGenAiProvider(engine)).toBe(provider);
  });

  it("prefers the compiler-resolved BYOK provider over the engine mapping", () => {
    const saved = process.env.GH_AW_INFO_GENAI_PROVIDER;
    try {
      delete process.env.GH_AW_INFO_GENAI_PROVIDER;
      expect(resolveRunGenAiProvider({}, "copilot")).toEqual({ provider: "github", system: "github_models" });
      expect(resolveRunGenAiProvider({ genai_provider: "azure.ai.openai" }, "copilot")).toEqual({ provider: "azure.ai.openai", system: "az.ai.openai" });
      process.env.GH_AW_INFO_GENAI_PROVIDER = "openai";
      expect(resolveRunGenAiProvider({}, "copilot")).toEqual({ provider: "openai", system: "openai" });
    } finally {
      if (saved === undefined) delete process.env.GH_AW_INFO_GENAI_PROVIDER;
      else process.env.GH_AW_INFO_GENAI_PROVIDER = saved;
    }
  });

  it("defaults to GenAI semconv unless gen_ai_compat is listed", () => {
    delete process.env.OTEL_SEMCONV_STABILITY_OPT_IN;
    expect(isGenAiV1()).toBe(true);
    for (const value of ["", "http", "gen_ai_v1", "http, gen_ai_v1 ", "gen_ai_latest_experimental", "gen_ai_compat_v2"]) {
      process.env.OTEL_SEMCONV_STABILITY_OPT_IN = value;
      expect(isGenAiV1()).toBe(true);
    }
    for (const value of ["gen_ai_compat", "http, gen_ai_compat ", "gen_ai_v1,gen_ai_compat"]) {
      process.env.OTEL_SEMCONV_STABILITY_OPT_IN = value;
      expect(isGenAiV1()).toBe(false);
    }
  });

  it.each([
    [{ input_tokens: 10, input_tokens_include_cache: true, cache_read_tokens: 5, cache_write_tokens: 2 }, 10],
    [{ input_tokens: 10, input_tokens_include_cache: true }, 10],
    [{ input_tokens: 10, input_tokens_include_cache: false, cache_read_tokens: 5, cache_write_tokens: 2 }, 17],
    [{ input_tokens: 10, cache_read_tokens: 0, cache_write_tokens: 0 }, 10],
    [{ input_tokens: 10 }, undefined],
    [{ input_tokens: 10, cache_read_tokens: 5, cache_write_tokens: 2 }, undefined],
    [{ input_tokens: 10, input_tokens_include_cache: false, cache_read_tokens: 5 }, undefined],
  ])("resolves inclusive input tokens from %j", (usage, expected) => {
    expect(resolveInclusiveInputTokens(usage)).toBe(expected);
  });
});

// ---------------------------------------------------------------------------
// sendJobSetupSpan
// ---------------------------------------------------------------------------

describe("sendJobSetupSpan", () => {
  /** @type {Record<string, string | undefined>} */
  const savedEnv = {};
  const envKeys = [
    "GH_AW_OTLP_ENDPOINTS",
    "OTEL_SERVICE_NAME",
    "INPUT_JOB_NAME",
    "INPUT_TRACE_ID",
    "GH_AW_SETUP_WORKFLOW_NAME",
    "GH_AW_CURRENT_WORKFLOW_REF",
    "GH_AW_SETUP_AW_CONTEXT",
    "GH_AW_INFO_WORKFLOW_NAME",
    "GH_AW_INFO_ENGINE_ID",
    "GITHUB_RUN_ID",
    "GITHUB_RUN_ATTEMPT",
    "GITHUB_ACTOR",
    "GITHUB_REPOSITORY",
    "GITHUB_SERVER_URL",
    "GITHUB_EVENT_NAME",
    "GITHUB_REF",
    "GITHUB_REF_NAME",
    "GITHUB_HEAD_REF",
    "GITHUB_SHA",
    "GITHUB_JOB",
    "GITHUB_ACTOR_ID",
    "RUNNER_OS",
    "RUNNER_ARCH",
    "RUNNER_NAME",
    "RUNNER_ENVIRONMENT",
    "GITHUB_WORKFLOW_REF",
    "GH_AW_INFO_VERSION",
    "GH_AW_INFO_CLI_VERSION",
    "GH_AW_INFO_STAGED",
    "OTEL_RESOURCE_ATTRIBUTES",
  ];
  let mkdirSpy, appendSpy;

  beforeEach(() => {
    vi.stubGlobal("fetch", vi.fn());
    for (const k of envKeys) {
      savedEnv[k] = process.env[k];
      delete process.env[k];
    }
    mkdirSpy = vi.spyOn(fs, "mkdirSync").mockImplementation(() => {});
    appendSpy = vi.spyOn(fs, "appendFileSync").mockImplementation(() => {});
  });

  afterEach(() => {
    vi.unstubAllGlobals();
    for (const k of envKeys) {
      if (savedEnv[k] !== undefined) {
        process.env[k] = savedEnv[k];
      } else {
        delete process.env[k];
      }
    }
    mkdirSpy.mockRestore();
    appendSpy.mockRestore();
  });

  /**
   * Extract the scalar value from an OTLP attribute's `value` union, covering all
   * known OTLP value types (stringValue, intValue, boolValue).
   *
   * @param {{ key: string, value: { stringValue?: string, intValue?: number, boolValue?: boolean } }} attr
   * @returns {string | number | boolean | undefined}
   */
  function attrValue(attr) {
    if (attr.value.stringValue !== undefined) return attr.value.stringValue;
    if (attr.value.intValue !== undefined) return attr.value.intValue;
    if (attr.value.boolValue !== undefined) return attr.value.boolValue;
    return undefined;
  }

  it("returns a trace ID and span ID even when GH_AW_OTLP_ENDPOINTS is not set", async () => {
    const { traceId, spanId } = await sendJobSetupSpan();
    expect(traceId).toMatch(/^[0-9a-f]{32}$/);
    expect(spanId).toMatch(/^[0-9a-f]{16}$/);
    expect(fetch).not.toHaveBeenCalled();
  });

  it("writes JSONL mirror even when GH_AW_OTLP_ENDPOINTS is not set", async () => {
    await sendJobSetupSpan();
    expect(appendSpy).toHaveBeenCalledOnce();
    const [filePath, content] = appendSpy.mock.calls[0];
    expect(filePath).toBe(OTEL_JSONL_PATH);
    const payload = JSON.parse(content.trim());
    expect(payload).toHaveProperty("resourceSpans");
  });

  it("returns the same trace ID when called with INPUT_TRACE_ID and no endpoint", async () => {
    process.env.INPUT_TRACE_ID = "a".repeat(32);
    const { traceId } = await sendJobSetupSpan();
    expect(traceId).toBe("a".repeat(32));
    expect(fetch).not.toHaveBeenCalled();
  });

  it("generates a new trace ID when INPUT_TRACE_ID is invalid", async () => {
    process.env.INPUT_TRACE_ID = "not-a-valid-trace-id";
    const { traceId } = await sendJobSetupSpan();
    expect(traceId).toMatch(/^[0-9a-f]{32}$/);
    expect(traceId).not.toBe("not-a-valid-trace-id");
  });

  it("normalizes uppercase INPUT_TRACE_ID to lowercase and accepts it", async () => {
    // Trace IDs pasted from external tools may be uppercase; we normalise them.
    process.env.INPUT_TRACE_ID = "A".repeat(32);
    const { traceId } = await sendJobSetupSpan();
    expect(traceId).toBe("a".repeat(32));
  });

  it("rejects an invalid options.traceId and generates a new trace ID", async () => {
    const { traceId } = await sendJobSetupSpan({ traceId: "too-short" });
    expect(traceId).toMatch(/^[0-9a-f]{32}$/);
    expect(traceId).not.toBe("too-short");
  });

  it("sends a span when endpoint is configured and returns the trace ID and span ID", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.INPUT_JOB_NAME = "agent";
    process.env.GH_AW_INFO_WORKFLOW_NAME = "my-workflow";
    process.env.GH_AW_INFO_ENGINE_ID = "copilot";
    process.env.GITHUB_RUN_ID = "123456789";
    process.env.GITHUB_RUN_ATTEMPT = "2";
    process.env.GITHUB_ACTOR = "octocat";
    process.env.GITHUB_REPOSITORY = "owner/repo";

    const { traceId, spanId } = await sendJobSetupSpan();

    expect(traceId).toMatch(/^[0-9a-f]{32}$/);
    expect(spanId).toMatch(/^[0-9a-f]{16}$/);
    expect(mockFetch).toHaveBeenCalledOnce();
    const [url, init] = mockFetch.mock.calls[0];
    expect(url).toBe("https://traces.example.com/v1/traces");
    expect(init.method).toBe("POST");

    const body = JSON.parse(init.body);
    const span = body.resourceSpans[0].scopeSpans[0].spans[0];
    expect(span.name).toBe("gh-aw.agent.setup");
    expect(span.traceId).toBe(traceId);
    expect(span.spanId).toBe(spanId);

    const attrs = Object.fromEntries(span.attributes.map(a => [a.key, attrValue(a)]));
    expect(attrs["gh-aw.job.name"]).toBe("agent");
    expect(attrs["gh-aw.workflow.name"]).toBe("my-workflow");
    expect(attrs["gen_ai.system"]).toBe("github_models");
    expect(attrs["gh-aw.engine.id"]).toBe("copilot");
    expect(attrs["gh-aw.run.id"]).toBe("123456789");
    expect(attrs["gh-aw.run.attempt"]).toBe("2");
    expect(attrs["gh-aw.run.actor"]).toBe("octocat");
    expect(attrs["gh-aw.repository"]).toBe("owner/repo");
  });

  it("includes frontmatter source/emoji/body-modified metadata from aw_info.json on setup spans", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);

    const readFileSpy = vi.spyOn(fs, "readFileSync").mockImplementation(filePath => {
      if (filePath === "/tmp/gh-aw/aw_info.json") {
        return JSON.stringify({
          frontmatter_source: "github/gh-aw/.github/workflows/example.md@main",
          frontmatter_emoji: "🧪",
          body_modified: true,
        });
      }
      throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
    });

    await sendJobSetupSpan();
    readFileSpy.mockRestore();

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const span = body.resourceSpans[0].scopeSpans[0].spans[0];
    const attrs = Object.fromEntries(span.attributes.map(a => [a.key, attrValue(a)]));
    expect(attrs["gh-aw.frontmatter.source"]).toBe("github/gh-aw/.github/workflows/example.md@main");
    expect(attrs["gh-aw.frontmatter.emoji"]).toBe("🧪");
    expect(attrs["gh-aw.frontmatter.body_modified"]).toBe(true);
  });

  it("falls back to setup env frontmatter source/emoji/body-modified metadata when aw_info.json is unavailable", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.GH_AW_INFO_FRONTMATTER_SOURCE = "github/gh-aw/.github/workflows/env.md@main";
    process.env.GH_AW_INFO_FRONTMATTER_EMOJI = "🧭";
    process.env.GH_AW_INFO_BODY_MODIFIED = "false";

    const readFileSpy = vi.spyOn(fs, "readFileSync").mockImplementation(filePath => {
      if (filePath === "/tmp/gh-aw/aw_info.json") {
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      }
      throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
    });

    await sendJobSetupSpan();
    readFileSpy.mockRestore();

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const span = body.resourceSpans[0].scopeSpans[0].spans[0];
    const attrs = Object.fromEntries(span.attributes.map(a => [a.key, attrValue(a)]));
    expect(attrs["gh-aw.frontmatter.source"]).toBe("github/gh-aw/.github/workflows/env.md@main");
    expect(attrs["gh-aw.frontmatter.emoji"]).toBe("🧭");
    expect(attrs["gh-aw.frontmatter.body_modified"]).toBe(false);
  });

  it("uses setup workflow identity and inbound aw_context when aw_info.json is not available yet", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.INPUT_JOB_NAME = "agent";
    process.env.GITHUB_RUN_ID = "25280567207";
    process.env.GITHUB_RUN_ATTEMPT = "1";
    process.env.GITHUB_WORKFLOW = "Smoke Call Workflow";
    process.env.GITHUB_WORKFLOW_REF = "owner/repo/.github/workflows/smoke-call-workflow.lock.yml@refs/heads/main";
    process.env.GH_AW_SETUP_WORKFLOW_NAME = "Smoke Workflow Call";
    process.env.GH_AW_CURRENT_WORKFLOW_REF = "owner/repo/.github/workflows/smoke-workflow-call.lock.yml@refs/heads/main";
    process.env.GH_AW_SETUP_AW_CONTEXT = JSON.stringify({
      episode_id: "25280567207-1:owner/repo/.github/workflows/smoke-call-workflow.lock.yml@refs/heads/main",
      hop_id: "25280567207-1:owner/repo/.github/workflows/smoke-call-workflow.lock.yml@refs/heads/main",
      parent_hop_id: "parent-hop-root",
      origin_event: "workflow_dispatch",
      root_repo: "owner/repo",
      root_workflow_id: "owner/repo/.github/workflows/smoke-call-workflow.lock.yml@refs/heads/main",
      otel_trace_id: "0123456789abcdef0123456789abcdef",
    });

    const readFileSpy = vi.spyOn(fs, "readFileSync").mockImplementation(filePath => {
      if (filePath === "/tmp/gh-aw/aw_info.json") {
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      }
      throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
    });

    const { traceId } = await sendJobSetupSpan();
    readFileSpy.mockRestore();

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const span = body.resourceSpans[0].scopeSpans[0].spans[0];
    const attrs = Object.fromEntries(span.attributes.map(a => [a.key, attrValue(a)]));
    expect(traceId).toBe("0123456789abcdef0123456789abcdef");
    expect(span.traceId).toBe("0123456789abcdef0123456789abcdef");
    expect(attrs["gh-aw.workflow.name"]).toBe("Smoke Workflow Call");
    expect(attrs["gh-aw.episode.id"]).toBe("25280567207-1:owner/repo/.github/workflows/smoke-call-workflow.lock.yml@refs/heads/main");
    expect(attrs["gh-aw.hop.id"]).toBe("25280567207-1:owner/repo/.github/workflows/smoke-workflow-call.lock.yml@refs/heads/main");
    expect(attrs["gh-aw.hop.parent_id"]).toBe("25280567207-1:owner/repo/.github/workflows/smoke-call-workflow.lock.yml@refs/heads/main");

    const resourceAttrs = Object.fromEntries(body.resourceSpans[0].resource.attributes.map(a => [a.key, attrValue(a)]));
    expect(resourceAttrs["github.workflow_ref"]).toBe("owner/repo/.github/workflows/smoke-workflow-call.lock.yml@refs/heads/main");
  });

  it("defaults gh-aw.run.attempt to '1' when GITHUB_RUN_ATTEMPT is not set", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);

    await sendJobSetupSpan();

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const span = body.resourceSpans[0].scopeSpans[0].spans[0];
    const attrs = Object.fromEntries(span.attributes.map(a => [a.key, a.value.stringValue]));
    expect(attrs["gh-aw.run.attempt"]).toBe("1");
  });

  it("uses trace ID from options.traceId for cross-job correlation", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    const correlationTraceId = "b".repeat(32);

    const { traceId } = await sendJobSetupSpan({ traceId: correlationTraceId });

    expect(traceId).toBe(correlationTraceId);
    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    expect(body.resourceSpans[0].scopeSpans[0].spans[0].traceId).toBe(correlationTraceId);
  });

  it("uses trace ID from INPUT_TRACE_ID env var when options.traceId is absent", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.INPUT_TRACE_ID = "c".repeat(32);

    const { traceId } = await sendJobSetupSpan();

    expect(traceId).toBe("c".repeat(32));
    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    expect(body.resourceSpans[0].scopeSpans[0].spans[0].traceId).toBe("c".repeat(32));
  });

  it("options.traceId takes priority over INPUT_TRACE_ID", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.INPUT_TRACE_ID = "d".repeat(32);

    const { traceId } = await sendJobSetupSpan({ traceId: "e".repeat(32) });

    expect(traceId).toBe("e".repeat(32));
    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    expect(body.resourceSpans[0].scopeSpans[0].spans[0].traceId).toBe("e".repeat(32));
  });

  it("uses the provided startMs for the span start time", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    const startMs = 1_700_000_000_000;
    await sendJobSetupSpan({ startMs });

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const span = body.resourceSpans[0].scopeSpans[0].spans[0];
    expect(span.startTimeUnixNano).toBe(toNanoString(startMs));
  });

  it("uses OTEL_SERVICE_NAME for the resource service.name attribute", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.OTEL_SERVICE_NAME = "my-service";

    await sendJobSetupSpan();

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const resourceAttrs = body.resourceSpans[0].resource.attributes;
    expect(resourceAttrs).toContainEqual({ key: "service.name", value: { stringValue: "my-service" } });
  });

  it("includes github.repository and github.run_id as resource attributes", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.GITHUB_REPOSITORY = "owner/repo";
    process.env.GITHUB_RUN_ID = "987654321";

    await sendJobSetupSpan();

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const resourceAttrs = body.resourceSpans[0].resource.attributes;
    expect(resourceAttrs).toContainEqual({ key: "github.repository", value: { stringValue: "owner/repo" } });
    expect(resourceAttrs).toContainEqual({ key: "github.run_id", value: { stringValue: "987654321" } });
  });

  it("merges OTEL_RESOURCE_ATTRIBUTES into resource attributes", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.GITHUB_REPOSITORY = "owner/repo";
    process.env.GITHUB_RUN_ID = "987654321";
    process.env.OTEL_RESOURCE_ATTRIBUTES = "gh-aw.workflow.name=Daily%20Token%2C%20Report,gh-aw.run.id=987654321,gh-aw.engine.id=claude,service.version=1.2.3";

    await sendJobSetupSpan();

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const resourceAttrs = body.resourceSpans[0].resource.attributes;
    expect(resourceAttrs).toContainEqual({ key: "gh-aw.workflow.name", value: { stringValue: "Daily Token, Report" } });
    expect(resourceAttrs).toContainEqual({ key: "gh-aw.run.id", value: { stringValue: "987654321" } });
    expect(resourceAttrs).toContainEqual({ key: "gh-aw.engine.id", value: { stringValue: "claude" } });
    expect(resourceAttrs).toContainEqual({ key: "service.version", value: { stringValue: "1.2.3" } });
    expect(resourceAttrs).toContainEqual({ key: "github.repository", value: { stringValue: "owner/repo" } });
    expect(resourceAttrs).toContainEqual({ key: "github.run_id", value: { stringValue: "987654321" } });
  });

  it("includes github.run_attempt as resource attribute from GITHUB_RUN_ATTEMPT", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.GITHUB_RUN_ATTEMPT = "3";

    await sendJobSetupSpan();

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const resourceAttrs = body.resourceSpans[0].resource.attributes;
    expect(resourceAttrs).toContainEqual({ key: "github.run_attempt", value: { stringValue: "3" } });
  });

  it("defaults github.run_attempt resource attribute to '1' when GITHUB_RUN_ATTEMPT is not set", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    delete process.env.GITHUB_RUN_ATTEMPT;

    await sendJobSetupSpan();

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const resourceAttrs = body.resourceSpans[0].resource.attributes;
    expect(resourceAttrs).toContainEqual({ key: "github.run_attempt", value: { stringValue: "1" } });
  });

  it("includes runner.* and github.actor_id as resource attributes when available", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.GITHUB_ACTOR_ID = "4175913";
    process.env.RUNNER_OS = "Linux";
    process.env.RUNNER_ARCH = "X64";
    process.env.RUNNER_NAME = "GitHub Actions 1187452382";
    process.env.RUNNER_ENVIRONMENT = "github-hosted";

    await sendJobSetupSpan();

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const resourceAttrs = body.resourceSpans[0].resource.attributes;
    expect(resourceAttrs).toContainEqual({ key: "github.actor_id", value: { stringValue: "4175913" } });
    expect(resourceAttrs).toContainEqual({ key: "runner.os", value: { stringValue: "Linux" } });
    expect(resourceAttrs).toContainEqual({ key: "runner.arch", value: { stringValue: "X64" } });
    expect(resourceAttrs).toContainEqual({ key: "runner.name", value: { stringValue: "GitHub Actions 1187452382" } });
    expect(resourceAttrs).toContainEqual({ key: "runner.environment", value: { stringValue: "github-hosted" } });
  });

  it("omits runner.* and github.actor_id resource attributes when unavailable", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);

    await sendJobSetupSpan();

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const resourceKeys = body.resourceSpans[0].resource.attributes.map(a => a.key);
    expect(resourceKeys).not.toContain("github.actor_id");
    expect(resourceKeys).not.toContain("runner.os");
    expect(resourceKeys).not.toContain("runner.arch");
    expect(resourceKeys).not.toContain("runner.name");
    expect(resourceKeys).not.toContain("runner.environment");
  });

  it("includes github.event_name as resource attribute when GITHUB_EVENT_NAME is set", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.GITHUB_EVENT_NAME = "workflow_dispatch";

    await sendJobSetupSpan();

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const resourceAttrs = body.resourceSpans[0].resource.attributes;
    expect(resourceAttrs).toContainEqual({ key: "github.event_name", value: { stringValue: "workflow_dispatch" } });
  });

  it("omits github.event_name resource attribute when GITHUB_EVENT_NAME is not set", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);

    await sendJobSetupSpan();

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const resourceAttrs = body.resourceSpans[0].resource.attributes;
    const resourceKeys = resourceAttrs.map(a => a.key);
    expect(resourceKeys).not.toContain("github.event_name");
  });

  it("includes gh-aw.event_name as span attribute when GITHUB_EVENT_NAME is set", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.GITHUB_EVENT_NAME = "workflow_dispatch";

    await sendJobSetupSpan();

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const span = body.resourceSpans[0].scopeSpans[0].spans[0];
    expect(span.attributes).toContainEqual({ key: "gh-aw.event_name", value: { stringValue: "workflow_dispatch" } });
  });

  it("omits gh-aw.event_name span attribute when GITHUB_EVENT_NAME is not set", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);

    await sendJobSetupSpan();

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const span = body.resourceSpans[0].scopeSpans[0].spans[0];
    const keys = span.attributes.map(a => a.key);
    expect(keys).not.toContain("gh-aw.event_name");
  });

  it("includes github.ref as resource attribute when GITHUB_REF is set", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.GITHUB_REF = "refs/heads/main";

    await sendJobSetupSpan();

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const resourceAttrs = body.resourceSpans[0].resource.attributes;
    expect(resourceAttrs).toContainEqual({ key: "github.ref", value: { stringValue: "refs/heads/main" } });
  });

  it("includes github.ref_name and github.head_ref as resource attributes when set", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.GITHUB_REF_NAME = "main";
    process.env.GITHUB_HEAD_REF = "feature-branch";

    await sendJobSetupSpan();

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const resourceAttrs = body.resourceSpans[0].resource.attributes;
    expect(resourceAttrs).toContainEqual({ key: "github.ref_name", value: { stringValue: "main" } });
    expect(resourceAttrs).toContainEqual({ key: "github.head_ref", value: { stringValue: "feature-branch" } });
  });

  it("omits github.ref resource attribute when GITHUB_REF is not set", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);

    await sendJobSetupSpan();

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const resourceAttrs = body.resourceSpans[0].resource.attributes;
    const resourceKeys = resourceAttrs.map(a => a.key);
    expect(resourceKeys).not.toContain("github.ref");
  });

  it("omits github.ref_name and github.head_ref resource attributes when not set", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);

    await sendJobSetupSpan();

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const resourceAttrs = body.resourceSpans[0].resource.attributes;
    const resourceKeys = resourceAttrs.map(a => a.key);
    expect(resourceKeys).not.toContain("github.ref_name");
    expect(resourceKeys).not.toContain("github.head_ref");
  });

  it("includes github.sha as resource attribute when GITHUB_SHA is set", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.GITHUB_SHA = "abc1234567890def";

    await sendJobSetupSpan();

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const resourceAttrs = body.resourceSpans[0].resource.attributes;
    expect(resourceAttrs).toContainEqual({ key: "github.sha", value: { stringValue: "abc1234567890def" } });
  });

  it("omits github.sha resource attribute when GITHUB_SHA is not set", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);

    await sendJobSetupSpan();

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const resourceAttrs = body.resourceSpans[0].resource.attributes;
    const resourceKeys = resourceAttrs.map(a => a.key);
    expect(resourceKeys).not.toContain("github.sha");
  });

  it("includes github.workflow_ref as resource attribute when GITHUB_WORKFLOW_REF is set", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.GITHUB_WORKFLOW_REF = "owner/repo/.github/workflows/my-workflow.yml@refs/heads/main";

    await sendJobSetupSpan();

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const resourceAttrs = body.resourceSpans[0].resource.attributes;
    expect(resourceAttrs).toContainEqual({ key: "github.workflow_ref", value: { stringValue: "owner/repo/.github/workflows/my-workflow.yml@refs/heads/main" } });
  });

  it("omits github.workflow_ref resource attribute when GITHUB_WORKFLOW_REF is not set", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);

    await sendJobSetupSpan();

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const resourceAttrs = body.resourceSpans[0].resource.attributes;
    const resourceKeys = resourceAttrs.map(a => a.key);
    expect(resourceKeys).not.toContain("github.workflow_ref");
  });

  it("includes github.job as resource attribute when GITHUB_JOB is set", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.GITHUB_JOB = "agent";

    await sendJobSetupSpan();

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const resourceAttrs = body.resourceSpans[0].resource.attributes;
    expect(resourceAttrs).toContainEqual({ key: "github.job", value: { stringValue: "agent" } });
  });

  it("includes github.actions.run_url as resource and span attributes when repository and run_id are set", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.GITHUB_REPOSITORY = "owner/repo";
    process.env.GITHUB_RUN_ID = "987654321";
    delete process.env.GITHUB_SERVER_URL;

    await sendJobSetupSpan();

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const resourceAttrs = body.resourceSpans[0].resource.attributes;
    const spanAttrs = body.resourceSpans[0].scopeSpans[0].spans[0].attributes;
    expect(resourceAttrs).toContainEqual({
      key: "github.actions.run_url",
      value: { stringValue: "https://github.com/owner/repo/actions/runs/987654321" },
    });
    expect(spanAttrs).toContainEqual({
      key: "github.actions.run_url",
      value: { stringValue: "https://github.com/owner/repo/actions/runs/987654321" },
    });
  });

  it("uses GITHUB_SERVER_URL for github.actions.run_url in sendJobSetupSpan", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.GITHUB_REPOSITORY = "owner/repo";
    process.env.GITHUB_RUN_ID = "987654321";
    process.env.GITHUB_SERVER_URL = "https://github.example.com";

    await sendJobSetupSpan();

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const resourceAttrs = body.resourceSpans[0].resource.attributes;
    const spanAttrs = body.resourceSpans[0].scopeSpans[0].spans[0].attributes;
    expect(resourceAttrs).toContainEqual({
      key: "github.actions.run_url",
      value: { stringValue: "https://github.example.com/owner/repo/actions/runs/987654321" },
    });
    expect(spanAttrs).toContainEqual({
      key: "github.actions.run_url",
      value: { stringValue: "https://github.example.com/owner/repo/actions/runs/987654321" },
    });
  });

  it("omits github.actions.run_url when repository or run_id is missing in sendJobSetupSpan", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    delete process.env.GITHUB_REPOSITORY;
    delete process.env.GITHUB_RUN_ID;

    await sendJobSetupSpan();

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const resourceAttrs = body.resourceSpans[0].resource.attributes;
    const resourceKeys = resourceAttrs.map(a => a.key);
    const spanAttrs = body.resourceSpans[0].scopeSpans[0].spans[0].attributes;
    const spanKeys = spanAttrs.map(a => a.key);
    expect(resourceKeys).not.toContain("github.actions.run_url");
    expect(spanKeys).not.toContain("github.actions.run_url");
  });

  it("includes service.version resource attribute when GH_AW_INFO_VERSION is set", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.GH_AW_INFO_VERSION = "v1.2.3";

    await sendJobSetupSpan();

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const resourceAttrs = body.resourceSpans[0].resource.attributes;
    expect(resourceAttrs).toContainEqual({ key: "service.version", value: { stringValue: "v1.2.3" } });
    const spanAttrs = body.resourceSpans[0].scopeSpans[0].spans[0].attributes;
    expect(spanAttrs).toContainEqual({ key: "gh-aw.cli.version", value: { stringValue: "v1.2.3" } });
  });

  it("falls back to GH_AW_INFO_CLI_VERSION for service.version when GH_AW_INFO_VERSION is absent (custom engines)", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    // GH_AW_INFO_VERSION deliberately absent (custom engine with no default version)
    process.env.GH_AW_INFO_CLI_VERSION = "v2.5.0";

    await sendJobSetupSpan();

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const resourceAttrs = body.resourceSpans[0].resource.attributes;
    expect(resourceAttrs).toContainEqual({ key: "service.version", value: { stringValue: "v2.5.0" } });
    // scope.version also uses the CLI fallback
    expect(body.resourceSpans[0].scopeSpans[0].scope.version).toBe("v2.5.0");
  });

  it("falls back to GITHUB_SHA for service.version when no gh-aw version is available", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    // No GH_AW_INFO_VERSION or GH_AW_INFO_CLI_VERSION — only SHA available
    process.env.GITHUB_SHA = "aabbccdd1122334455667788aabbccdd11223344";

    await sendJobSetupSpan();

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const resourceAttrs = body.resourceSpans[0].resource.attributes;
    expect(resourceAttrs).toContainEqual({ key: "service.version", value: { stringValue: "aabbccdd1122334455667788aabbccdd11223344" } });
    expect(body.resourceSpans[0].scopeSpans[0].scope.version).toBe("aabbccdd1122334455667788aabbccdd11223344");
  });

  it("includes gh-aw.awf.version and gh-aw.awmg.version resource attributes from aw_info.json", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);

    const readFileSpy = vi.spyOn(fs, "readFileSync").mockImplementation(filePath => {
      if (filePath === "/tmp/gh-aw/aw_info.json") {
        return JSON.stringify({ awf_version: "v1.2.3-awf", awmg_version: "v4.5.6-awmg" });
      }
      throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
    });

    await sendJobSetupSpan();
    readFileSpy.mockRestore();

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const resourceAttrs = body.resourceSpans[0].resource.attributes;
    expect(resourceAttrs).toContainEqual({ key: "gh-aw.awf.version", value: { stringValue: "v1.2.3-awf" } });
    expect(resourceAttrs).toContainEqual({ key: "gh-aw.awmg.version", value: { stringValue: "v4.5.6-awmg" } });
  });

  it("omits gh-aw.engine.id attribute when engine is not set", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);

    await sendJobSetupSpan();

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const span = body.resourceSpans[0].scopeSpans[0].spans[0];
    const keys = span.attributes.map(a => a.key);
    expect(keys).not.toContain("gen_ai.system");
    expect(keys).not.toContain("gh-aw.engine.id");
  });

  describe("engine ID resolution in setup span", () => {
    let readFileSpy;

    beforeEach(() => {
      readFileSpy = vi.spyOn(fs, "readFileSync").mockImplementation(() => {
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });
    });

    afterEach(() => {
      readFileSpy.mockRestore();
    });

    it("reads gh-aw.engine.id from aw_info.json when env var is absent", async () => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);

      readFileSpy.mockImplementation(filePath => {
        if (filePath === "/tmp/gh-aw/aw_info.json") {
          return JSON.stringify({ engine_id: "claude" });
        }
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });

      await sendJobSetupSpan();

      const body = JSON.parse(mockFetch.mock.calls[0][1].body);
      const span = body.resourceSpans[0].scopeSpans[0].spans[0];
      const attrs = Object.fromEntries(span.attributes.map(a => [a.key, a.value.stringValue ?? a.value.intValue ?? a.value.boolValue]));
      expect(attrs["gen_ai.system"]).toBe("anthropic");
      expect(attrs["gen_ai.provider.name"]).toBe("anthropic");
      expect(attrs["gh-aw.engine.id"]).toBe("claude");
    });

    it("reports the BYOK provider from aw_info.json instead of the engine provider", async () => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);

      readFileSpy.mockImplementation(filePath => {
        if (filePath === "/tmp/gh-aw/aw_info.json") {
          return JSON.stringify({ engine_id: "copilot", genai_provider: "azure.ai.openai", genai_server_address: "example.ai.gateway.azure.com" });
        }
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });

      await sendJobSetupSpan();

      const body = JSON.parse(mockFetch.mock.calls[0][1].body);
      const span = body.resourceSpans[0].scopeSpans[0].spans[0];
      const attrs = Object.fromEntries(span.attributes.map(a => [a.key, a.value.stringValue ?? a.value.intValue ?? a.value.boolValue]));
      expect(attrs["gen_ai.provider.name"]).toBe("azure.ai.openai");
      expect(attrs["server.address"]).toBe("example.ai.gateway.azure.com");
      expect(attrs["gen_ai.system"]).toBe("az.ai.openai");
      expect(attrs["gh-aw.engine.id"]).toBe("copilot");
    });

    it("reads gh-aw.engine.id from aw_context when aw_info.json has no engine_id", async () => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
      process.env.GH_AW_SETUP_AW_CONTEXT = JSON.stringify({ engine_id: "copilot" });

      await sendJobSetupSpan();

      const body = JSON.parse(mockFetch.mock.calls[0][1].body);
      const span = body.resourceSpans[0].scopeSpans[0].spans[0];
      const attrs = Object.fromEntries(span.attributes.map(a => [a.key, a.value.stringValue ?? a.value.intValue ?? a.value.boolValue]));
      expect(attrs["gh-aw.engine.id"]).toBe("copilot");
    });

    it("prefers aw_info.json engine_id over aw_context engine_id", async () => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
      process.env.GH_AW_SETUP_AW_CONTEXT = JSON.stringify({ engine_id: "copilot" });

      readFileSpy.mockImplementation(filePath => {
        if (filePath === "/tmp/gh-aw/aw_info.json") {
          return JSON.stringify({ engine_id: "claude" });
        }
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });

      await sendJobSetupSpan();

      const body = JSON.parse(mockFetch.mock.calls[0][1].body);
      const span = body.resourceSpans[0].scopeSpans[0].spans[0];
      const attrs = Object.fromEntries(span.attributes.map(a => [a.key, a.value.stringValue ?? a.value.intValue ?? a.value.boolValue]));
      expect(attrs["gh-aw.engine.id"]).toBe("claude");
    });

    it("falls back to GH_AW_INFO_ENGINE_ID env var when aw_info.json and aw_context have no engine_id", async () => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
      process.env.GH_AW_INFO_ENGINE_ID = "codex";

      await sendJobSetupSpan();

      const body = JSON.parse(mockFetch.mock.calls[0][1].body);
      const span = body.resourceSpans[0].scopeSpans[0].spans[0];
      const attrs = Object.fromEntries(span.attributes.map(a => [a.key, a.value.stringValue ?? a.value.intValue ?? a.value.boolValue]));
      expect(attrs["gen_ai.system"]).toBe("openai");
      expect(attrs["gh-aw.engine.id"]).toBe("codex");
    });
  });

  describe("cross-job parent span propagation via aw_context", () => {
    let readFileSpy;

    beforeEach(() => {
      readFileSpy = vi.spyOn(fs, "readFileSync").mockImplementation(() => {
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });
    });

    afterEach(() => {
      readFileSpy.mockRestore();
    });

    it("uses otel_parent_span_id from aw_context as parentSpanId for cross-job trace hierarchy", async () => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
      const parentSpanId = "abcdef1234567890";

      readFileSpy.mockImplementation(filePath => {
        if (filePath === "/tmp/gh-aw/aw_info.json") {
          return JSON.stringify({ context: { otel_trace_id: "a".repeat(32), otel_parent_span_id: parentSpanId } });
        }
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });

      await sendJobSetupSpan();

      const body = JSON.parse(mockFetch.mock.calls[0][1].body);
      const span = body.resourceSpans[0].scopeSpans[0].spans[0];
      expect(span.parentSpanId).toBe(parentSpanId);
    });

    it("omits parentSpanId when aw_context.otel_parent_span_id is absent", async () => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);

      readFileSpy.mockImplementation(filePath => {
        if (filePath === "/tmp/gh-aw/aw_info.json") {
          return JSON.stringify({ context: { otel_trace_id: "a".repeat(32) } });
        }
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });

      await sendJobSetupSpan();

      const body = JSON.parse(mockFetch.mock.calls[0][1].body);
      const span = body.resourceSpans[0].scopeSpans[0].spans[0];
      expect(span.parentSpanId).toBeUndefined();
    });

    it("ignores invalid otel_parent_span_id from aw_context and omits parentSpanId", async () => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);

      readFileSpy.mockImplementation(filePath => {
        if (filePath === "/tmp/gh-aw/aw_info.json") {
          return JSON.stringify({ context: { otel_trace_id: "a".repeat(32), otel_parent_span_id: "not-a-valid-span-id" } });
        }
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });

      await sendJobSetupSpan();

      const body = JSON.parse(mockFetch.mock.calls[0][1].body);
      const span = body.resourceSpans[0].scopeSpans[0].spans[0];
      expect(span.parentSpanId).toBeUndefined();
    });
  });

  describe("staged / deployment.environment", () => {
    let readFileSpy;

    beforeEach(() => {
      readFileSpy = vi.spyOn(fs, "readFileSync").mockImplementation(() => {
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });
    });

    afterEach(() => {
      readFileSpy.mockRestore();
    });

    it("sets deployment.environment=production when aw_info.json is absent", async () => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);

      await sendJobSetupSpan();

      const body = JSON.parse(mockFetch.mock.calls[0][1].body);
      const resourceAttrs = body.resourceSpans[0].resource.attributes;
      expect(resourceAttrs).toContainEqual({ key: "deployment.environment", value: { stringValue: "production" } });
    });

    it("sets deployment.environment=staging when aw_info.json is absent and GH_AW_INFO_STAGED=true", async () => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
      process.env.GH_AW_INFO_STAGED = "true";

      await sendJobSetupSpan();

      const body = JSON.parse(mockFetch.mock.calls[0][1].body);
      const span = body.resourceSpans[0].scopeSpans[0].spans[0];
      expect(span.attributes).toContainEqual({ key: "gh-aw.staged", value: { boolValue: true } });

      const resourceAttrs = body.resourceSpans[0].resource.attributes;
      expect(resourceAttrs).toContainEqual({ key: "deployment.environment", value: { stringValue: "staging" } });
    });

    it("sets deployment.environment=staging when awInfo.staged=true", async () => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);

      readFileSpy.mockImplementation(filePath => {
        if (filePath === "/tmp/gh-aw/aw_info.json") {
          return JSON.stringify({ staged: true });
        }
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });

      await sendJobSetupSpan();

      const body = JSON.parse(mockFetch.mock.calls[0][1].body);
      const resourceAttrs = body.resourceSpans[0].resource.attributes;
      expect(resourceAttrs).toContainEqual({ key: "deployment.environment", value: { stringValue: "staging" } });
    });

    it("sets deployment.environment=production when awInfo.staged=false", async () => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);

      readFileSpy.mockImplementation(filePath => {
        if (filePath === "/tmp/gh-aw/aw_info.json") {
          return JSON.stringify({ staged: false });
        }
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });

      await sendJobSetupSpan();

      const body = JSON.parse(mockFetch.mock.calls[0][1].body);
      const span = body.resourceSpans[0].scopeSpans[0].spans[0];
      expect(span.attributes).toContainEqual({ key: "gh-aw.staged", value: { boolValue: false } });

      const resourceAttrs = body.resourceSpans[0].resource.attributes;
      expect(resourceAttrs).toContainEqual({ key: "deployment.environment", value: { stringValue: "production" } });
    });
  });

  describe("trigger item context from aw_info.json", () => {
    let readFileSpy;

    beforeEach(() => {
      readFileSpy = vi.spyOn(fs, "readFileSync").mockImplementation(() => {
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });
    });

    afterEach(() => {
      readFileSpy.mockRestore();
    });

    it("emits gh-aw.trigger.item_type and gh-aw.trigger.item_number from aw_info.context", async () => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);

      readFileSpy.mockImplementation(filePath => {
        if (filePath === "/tmp/gh-aw/aw_info.json") {
          return JSON.stringify({ context: { item_type: "issue", item_number: "42", trigger_label: "" } });
        }
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });

      await sendJobSetupSpan();

      const body = JSON.parse(mockFetch.mock.calls[0][1].body);
      const span = body.resourceSpans[0].scopeSpans[0].spans[0];
      expect(span.attributes).toContainEqual({ key: "gh-aw.trigger.item_type", value: { stringValue: "issue" } });
      expect(span.attributes).toContainEqual({ key: "gh-aw.trigger.item_number", value: { stringValue: "42" } });
      const keys = span.attributes.map(a => a.key);
      expect(keys).not.toContain("gh-aw.trigger.label");
      expect(keys).not.toContain("gh-aw.trigger.comment_id");
    });

    it("emits gh-aw.trigger.label when trigger_label is non-empty", async () => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);

      readFileSpy.mockImplementation(filePath => {
        if (filePath === "/tmp/gh-aw/aw_info.json") {
          return JSON.stringify({ context: { item_type: "pull_request", item_number: "99", trigger_label: "copilot" } });
        }
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });

      await sendJobSetupSpan();

      const body = JSON.parse(mockFetch.mock.calls[0][1].body);
      const span = body.resourceSpans[0].scopeSpans[0].spans[0];
      expect(span.attributes).toContainEqual({ key: "gh-aw.trigger.item_type", value: { stringValue: "pull_request" } });
      expect(span.attributes).toContainEqual({ key: "gh-aw.trigger.item_number", value: { stringValue: "99" } });
      expect(span.attributes).toContainEqual({ key: "gh-aw.trigger.label", value: { stringValue: "copilot" } });
    });

    it("emits gh-aw.trigger.comment_id when comment_id is non-empty", async () => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);

      readFileSpy.mockImplementation(filePath => {
        if (filePath === "/tmp/gh-aw/aw_info.json") {
          return JSON.stringify({ context: { item_type: "pull_request", item_number: "99", trigger_label: "copilot", comment_id: "123456789" } });
        }
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });

      await sendJobSetupSpan();

      const body = JSON.parse(mockFetch.mock.calls[0][1].body);
      const span = body.resourceSpans[0].scopeSpans[0].spans[0];
      expect(span.attributes).toContainEqual({ key: "gh-aw.trigger.comment_id", value: { stringValue: "123456789" } });
    });

    it("omits trigger attributes when aw_info.json is absent", async () => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
      process.env.GITHUB_RUN_ID = "555";
      process.env.GITHUB_RUN_ATTEMPT = "2";

      await sendJobSetupSpan();

      const body = JSON.parse(mockFetch.mock.calls[0][1].body);
      const span = body.resourceSpans[0].scopeSpans[0].spans[0];
      const keys = span.attributes.map(a => a.key);
      expect(keys).not.toContain("gh-aw.trigger.item_type");
      expect(keys).not.toContain("gh-aw.trigger.item_number");
      expect(keys).not.toContain("gh-aw.trigger.label");
      expect(keys).not.toContain("gh-aw.trigger.comment_id");
      expect(span.attributes).toContainEqual({ key: "gh-aw.episode.id", value: { stringValue: "555-2" } });
      expect(span.attributes).toContainEqual({ key: "gh-aw.episode.kind", value: { stringValue: "run" } });
      expect(span.attributes).toContainEqual({ key: "gh-aw.workflow_call.id", value: { stringValue: "555-2" } });
    });

    it("uses aw_info context lineage fields as the live episode id for child workflows", async () => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
      process.env.GITHUB_RUN_ID = "777";
      process.env.GITHUB_RUN_ATTEMPT = "3";

      readFileSpy.mockImplementation(filePath => {
        if (filePath === "/tmp/gh-aw/aw_info.json") {
          return JSON.stringify({
            context: {
              episode_id: "episode-99",
              hop_id: "123-1",
              parent_hop_id: "122-1",
              origin_event: "workflow_run",
              root_repo: "owner/repo",
              root_workflow_id: "owner/repo/.github/workflows/root.yml@refs/heads/main",
              workflow_call_id: "123-1",
              item_type: "issue",
              item_number: "42",
            },
          });
        }
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });

      await sendJobSetupSpan();

      const body = JSON.parse(mockFetch.mock.calls[0][1].body);
      const span = body.resourceSpans[0].scopeSpans[0].spans[0];
      expect(span.attributes).toContainEqual({ key: "gh-aw.episode.id", value: { stringValue: "episode-99" } });
      expect(span.attributes).toContainEqual({ key: "gh-aw.episode.kind", value: { stringValue: "workflow_call" } });
      expect(span.attributes).toContainEqual({ key: "gh-aw.hop.id", value: { stringValue: "777-3" } });
      expect(span.attributes).toContainEqual({ key: "gh-aw.hop.parent_id", value: { stringValue: "123-1" } });
      expect(span.attributes).toContainEqual({ key: "gh-aw.origin.event", value: { stringValue: "workflow_run" } });
      expect(span.attributes).toContainEqual({ key: "gh-aw.root.repo", value: { stringValue: "owner/repo" } });
      expect(span.attributes).toContainEqual({ key: "gh-aw.workflow_call.id", value: { stringValue: "777-3" } });
      expect(span.attributes).toContainEqual({ key: "gh-aw.workflow_call.parent_id", value: { stringValue: "123-1" } });
    });
  });

  describe("experiment attributes", () => {
    let readFileSpy;

    beforeEach(() => {
      readFileSpy = vi.spyOn(fs, "readFileSync").mockImplementation(() => {
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });
    });

    afterEach(() => {
      readFileSpy.mockRestore();
    });

    it("includes gh-aw.experiment.<name> and gh-aw.experiments attributes when assignments file exists", async () => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);

      readFileSpy.mockImplementation(filePath => {
        if (filePath === EXPERIMENT_ASSIGNMENTS_PATH) {
          return JSON.stringify({ caveman: "yes", style: "detailed" });
        }
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });

      await sendJobSetupSpan();

      const body = JSON.parse(mockFetch.mock.calls[0][1].body);
      const span = body.resourceSpans[0].scopeSpans[0].spans[0];
      const attrs = Object.fromEntries(span.attributes.map(a => [a.key, a.value.stringValue]));
      expect(attrs["gh-aw.experiment.caveman"]).toBe("yes");
      expect(attrs["gh-aw.experiment.style"]).toBe("detailed");
      expect(attrs["gh-aw.experiments"]).toBe(JSON.stringify({ caveman: "yes", style: "detailed" }));
    });

    it("omits experiment attributes when assignments file is absent", async () => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);

      await sendJobSetupSpan();

      const body = JSON.parse(mockFetch.mock.calls[0][1].body);
      const span = body.resourceSpans[0].scopeSpans[0].spans[0];
      const keys = span.attributes.map(a => a.key);
      expect(keys.some(k => k.startsWith("gh-aw.experiment."))).toBe(false);
      expect(keys).not.toContain("gh-aw.experiments");
    });
  });
});

// ---------------------------------------------------------------------------
// readExperimentAssignments / buildExperimentAttributes
// ---------------------------------------------------------------------------

describe("readExperimentAssignments", () => {
  let readFileSpy;
  const savedStateDir = process.env.GH_AW_EXPERIMENT_STATE_DIR;

  beforeEach(() => {
    delete process.env.GH_AW_EXPERIMENT_STATE_DIR;
    readFileSpy = vi.spyOn(fs, "readFileSync").mockImplementation(() => {
      throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
    });
  });

  afterEach(() => {
    readFileSpy.mockRestore();
    if (savedStateDir !== undefined) {
      process.env.GH_AW_EXPERIMENT_STATE_DIR = savedStateDir;
    } else {
      delete process.env.GH_AW_EXPERIMENT_STATE_DIR;
    }
  });

  it("returns null when the assignments file does not exist", () => {
    expect(readExperimentAssignments()).toBeNull();
  });

  it("returns null when the assignments file contains invalid JSON", () => {
    readFileSpy.mockReturnValue("not-valid-json");
    expect(readExperimentAssignments()).toBeNull();
  });

  it("returns null when the assignments file contains a non-object value", () => {
    readFileSpy.mockReturnValue(JSON.stringify(["A", "B"]));
    expect(readExperimentAssignments()).toBeNull();
  });

  it("returns the parsed assignments object when the file is valid", () => {
    readFileSpy.mockImplementation(filePath => {
      if (filePath === EXPERIMENT_ASSIGNMENTS_PATH) {
        return JSON.stringify({ caveman: "yes", style: "detailed" });
      }
      throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
    });
    expect(readExperimentAssignments()).toEqual({ caveman: "yes", style: "detailed" });
  });

  it("reads from GH_AW_EXPERIMENT_STATE_DIR/assignments.json when env var is set", () => {
    process.env.GH_AW_EXPERIMENT_STATE_DIR = "/custom/experiments";
    readFileSpy.mockImplementation(filePath => {
      if (filePath === "/custom/experiments/assignments.json") {
        return JSON.stringify({ feature: "on" });
      }
      throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
    });
    expect(readExperimentAssignments()).toEqual({ feature: "on" });
  });

  it("falls back to EXPERIMENT_ASSIGNMENTS_PATH when GH_AW_EXPERIMENT_STATE_DIR is not set", () => {
    readFileSpy.mockImplementation(filePath => {
      if (filePath === EXPERIMENT_ASSIGNMENTS_PATH) {
        return JSON.stringify({ mode: "fast" });
      }
      throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
    });
    expect(readExperimentAssignments()).toEqual({ mode: "fast" });
  });
});

describe("buildExperimentAttributes", () => {
  it("returns an empty array for null input", () => {
    expect(buildExperimentAttributes(null)).toEqual([]);
  });

  it("returns an empty array for an empty assignments object", () => {
    expect(buildExperimentAttributes({})).toEqual([]);
  });

  it("builds one attribute per experiment plus the aggregated gh-aw.experiments attribute", () => {
    const attrs = buildExperimentAttributes({ caveman: "yes", style: "detailed" });
    const attrMap = Object.fromEntries(attrs.map(a => [a.key, a.value.stringValue]));
    expect(attrMap["gh-aw.experiment.caveman"]).toBe("yes");
    expect(attrMap["gh-aw.experiment.style"]).toBe("detailed");
    // experiments JSON is sorted by key
    expect(JSON.parse(attrMap["gh-aw.experiments"])).toEqual({ caveman: "yes", style: "detailed" });
  });

  it("skips assignments with non-string or empty-string variants and still adds gh-aw.experiments for valid ones", () => {
    const attrs = buildExperimentAttributes({ good: "A", bad: "" });
    const keys = attrs.map(a => a.key);
    expect(keys).toContain("gh-aw.experiment.good");
    expect(keys).not.toContain("gh-aw.experiment.bad");
    // gh-aw.experiments is present and only contains the valid variant
    const experimentsAttr = attrs.find(a => a.key === "gh-aw.experiments");
    expect(experimentsAttr).toBeDefined();
    expect(JSON.parse(experimentsAttr.value.stringValue)).toEqual({ good: "A" });
  });

  it("returns empty array and omits gh-aw.experiments when all variants are empty strings", () => {
    const attrs = buildExperimentAttributes({ exp1: "", exp2: "" });
    expect(attrs).toEqual([]);
  });
});

// ---------------------------------------------------------------------------
// sendJobConclusionSpan (continued — experiment attributes)

describe("sendJobConclusionSpan", () => {
  /** @type {Record<string, string | undefined>} */
  const savedEnv = {};
  const envKeys = [
    "GH_AW_OTLP_ENDPOINTS",
    "GH_AW_OTEL_METRICS",
    "GH_AW_JOB_RESULT",
    "OTEL_SERVICE_NAME",
    "GH_AW_DEPRECATED_COST",
    "GH_AW_AIC",
    "GH_AW_MAX_AI_CREDITS",
    "GH_AW_AI_CREDITS_RATE_LIMIT_ERROR",
    "GH_AW_INFO_VERSION",
    "GH_AW_INFO_CLI_VERSION",
    "GITHUB_AW_OTEL_TRACE_ID",
    "GITHUB_AW_OTEL_PARENT_SPAN_ID",
    "GITHUB_RUN_ID",
    "GITHUB_RUN_ATTEMPT",
    "GITHUB_ACTOR",
    "GITHUB_REPOSITORY",
    "GITHUB_EVENT_NAME",
    "GITHUB_REF",
    "GITHUB_REF_NAME",
    "GITHUB_HEAD_REF",
    "GITHUB_SHA",
    "GITHUB_JOB",
    "GITHUB_ACTOR_ID",
    "RUNNER_OS",
    "RUNNER_ARCH",
    "RUNNER_NAME",
    "RUNNER_ENVIRONMENT",
    "GITHUB_WORKFLOW_REF",
    "INPUT_JOB_NAME",
    "GH_AW_AGENT_CONCLUSION",
    "GH_AW_DETECTION_CONCLUSION",
    "GH_AW_DETECTION_REASON",
    "GH_AW_TRACKER_ID",
    "GH_AW_ENGINE_ID",
    "GH_AW_ENGINE_MODEL",
    "GH_AW_ENGINE_MODEL_EFFORT",
    "GH_AW_AWF_CONFIG_PATH",
    "GH_AW_AGENT_OUTPUT",
    "GH_AW_INFO_MODEL",
    "GH_AW_MODEL_ROUTING_STATUS",
    "GH_AW_PHASE",
    "GH_AW_TMP_DIR",
    "GH_AW_INFO_WORKFLOW_NAME",
    "GITHUB_WORKFLOW",
    "OTEL_RESOURCE_ATTRIBUTES",
  ];
  let mkdirSpy, appendSpy, mirrorLines, chmodSpy, fchmodSpy, writeSpy, closeSpy;

  beforeEach(() => {
    vi.stubGlobal("fetch", vi.fn());
    for (const k of envKeys) {
      savedEnv[k] = process.env[k];
      delete process.env[k];
    }
    mkdirSpy = vi.spyOn(fs, "mkdirSync").mockImplementation(() => {});
    appendSpy = vi.spyOn(fs, "appendFileSync").mockImplementation(() => {});
    mirrorLines = [];
    chmodSpy = vi.spyOn(fs, "chmodSync").mockImplementation(() => {});
    fchmodSpy = vi.spyOn(fs, "fchmodSync").mockImplementation(() => {});
    writeSpy = vi.spyOn(fs, "writeSync").mockImplementation((_fd, data) => {
      mirrorLines.push(String(data));
      return String(data).length;
    });
    closeSpy = vi.spyOn(fs, "closeSync").mockImplementation(() => {});
  });

  afterEach(() => {
    vi.unstubAllGlobals();
    for (const k of envKeys) {
      if (savedEnv[k] !== undefined) {
        process.env[k] = savedEnv[k];
      } else {
        delete process.env[k];
      }
    }
    mkdirSpy.mockRestore();
    appendSpy.mockRestore();
    chmodSpy.mockRestore();
    fchmodSpy.mockRestore();
    writeSpy.mockRestore();
    closeSpy.mockRestore();
  });

  it("skips OTLP export but writes JSONL mirror when GH_AW_OTLP_ENDPOINTS is not set", async () => {
    await sendJobConclusionSpan("gh-aw.job.conclusion");
    expect(fetch).not.toHaveBeenCalled();
    expect(appendSpy).toHaveBeenCalledOnce();
    const [filePath, content] = appendSpy.mock.calls[0];
    expect(filePath).toBe(OTEL_JSONL_PATH);
    const payload = JSON.parse(content.trim());
    expect(payload).toHaveProperty("resourceSpans");
  });

  it("emits built-in metrics only when GH_AW_OTEL_METRICS is enabled", async () => {
    process.env.GH_AW_OTEL_METRICS = "true";
    await sendJobConclusionSpan("gh-aw.job.conclusion", { startMs: Date.now() - 5000 });
    const metricWrite = mirrorLines.find(line => line.includes('"resourceMetrics"'));
    expect(metricWrite).toBeDefined();
    expect(JSON.parse(metricWrite.trim()).resourceMetrics[0].scopeMetrics[0].metrics[0]).toMatchObject({
      name: "gh_aw.job.duration",
      unit: "s",
    });
    const metric = JSON.parse(metricWrite.trim()).resourceMetrics[0].scopeMetrics[0].metrics[0];
    expect(metric.histogram.dataPoints[0].exemplars[0]).toMatchObject({
      traceId: expect.stringMatching(/^[0-9a-f]{32}$/),
      spanId: expect.stringMatching(/^[0-9a-f]{16}$/),
    });
  });

  describe("GenAI semantic convention opt-in runtime", () => {
    const startMs = 1_700_000_000_000;
    const endMs = startMs + 5000;
    let fetchMock;
    let readFileSpy;

    beforeEach(() => {
      for (const [name, value] of Object.entries({
        GH_AW_OTLP_ENDPOINTS: JSON.stringify([{ url: "https://traces.example.com" }]),
        GH_AW_OTEL_METRICS: "",
        INPUT_JOB_NAME: "agent",
        GITHUB_AW_OTEL_TRACE_ID: "f".repeat(32),
        GITHUB_AW_OTEL_PARENT_SPAN_ID: "abcdef1234567890",
        GH_AW_INFO_WORKFLOW_NAME: "CI",
        GH_AW_AGENT_CONCLUSION: "success",
        GH_AW_MAX_AI_CREDITS: "1000",
        GITHUB_RUN_ID: "123",
        GITHUB_REPOSITORY: "owner/repo",
        OTEL_SEMCONV_STABILITY_OPT_IN: "http, gen_ai_v1",
      })) {
        vi.stubEnv(name, value);
      }

      fetchMock = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", fetchMock);
      vi.spyOn(fs, "statSync").mockImplementation(filePath => {
        if (String(filePath) === "/tmp/gh-aw/agent_output.json") return /** @type {Partial<fs.Stats>} */ { mtimeMs: endMs };
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });
      readFileSpy = vi.spyOn(fs, "readFileSync").mockImplementation(filePath => {
        if (filePath === "/tmp/gh-aw/aw_info.json") return JSON.stringify({ workflow_name: "CI", engine_id: "copilot", model: "gpt-4o" });
        if (filePath === "/tmp/gh-aw/agent_usage.json") return JSON.stringify({ input_tokens: 10, output_tokens: 3, cache_read_tokens: 5, cache_write_tokens: 2, input_tokens_inclusive: 17 });
        if (filePath === "/tmp/gh-aw/agent_output.json") return JSON.stringify({ items: [], errors: [] });
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });
    });

    afterEach(() => {
      vi.unstubAllEnvs();
      vi.unstubAllGlobals();
      vi.restoreAllMocks();
    });

    it("uses the current GenAI agent span shape and keeps usage on that span", async () => {
      await sendJobConclusionSpan("gh-aw.agent.conclusion", { startMs });

      expect(fetchMock).toHaveBeenCalledTimes(2);
      const agentPayload = JSON.parse(fetchMock.mock.calls[0][1].body);
      const conclusionPayload = JSON.parse(fetchMock.mock.calls[1][1].body);
      const agentSpan = agentPayload.resourceSpans[0].scopeSpans[0].spans[0];
      const conclusionSpan = conclusionPayload.resourceSpans[0].scopeSpans[0].spans[0];
      const agentAttrs = Object.fromEntries(agentSpan.attributes.map(attr => [attr.key, attr.value.stringValue ?? attr.value.intValue]));
      const conclusionAttrs = Object.fromEntries(conclusionSpan.attributes.map(attr => [attr.key, attr.value.stringValue ?? attr.value.intValue]));

      expect(agentSpan.name).toBe("invoke_agent CI");
      expect(agentSpan.kind).toBe(SPAN_KIND_INTERNAL);
      expect(agentSpan.parentSpanId).toBe(conclusionSpan.parentSpanId);
      expect(agentSpan.parentSpanId).toBe("abcdef1234567890");
      expect(agentSpan.parentSpanId).not.toBe(conclusionSpan.spanId);
      expect(agentSpan.status.code).toBe(0);
      expect(agentPayload.resourceSpans[0].scopeSpans[0].schemaUrl).toBe(GEN_AI_SCHEMA_URL);
      expect(agentAttrs).toMatchObject({
        "gen_ai.operation.name": "invoke_agent",
        "gen_ai.agent.name": "CI",
        "gen_ai.provider.name": "github",
        "gen_ai.usage.input_tokens": 17,
        "gen_ai.usage.cache_write.input_tokens": 2,
      });
      expect(agentAttrs).not.toHaveProperty("gen_ai.system");
      expect(agentAttrs).not.toHaveProperty("server.address");
      expect(agentAttrs).not.toHaveProperty("gen_ai.workflow.name");
      expect(agentAttrs).not.toHaveProperty("gen_ai.usage.cache_creation.input_tokens");
      expect(agentAttrs).not.toHaveProperty("gen_ai.usage.total_tokens");
      expect(conclusionAttrs).not.toHaveProperty("gen_ai.operation.name");
      expect(conclusionAttrs).not.toHaveProperty("gen_ai.response.finish_reasons");
      expect(Object.keys(conclusionAttrs).some(key => key.startsWith("gen_ai.usage."))).toBe(false);
      const resource = Object.fromEntries(agentPayload.resourceSpans[0].resource.attributes.map(attr => [attr.key, attr.value.stringValue]));
      expect(resource["deployment.environment.name"]).toBe("production");
      expect(resource).not.toHaveProperty("deployment.environment");
    });

    it("omits GenAI input tokens when cache inclusion is unknown", async () => {
      vi.stubEnv("OTEL_SEMCONV_STABILITY_OPT_IN", undefined);
      readFileSpy.mockImplementation(filePath => {
        if (filePath === "/tmp/gh-aw/aw_info.json") return JSON.stringify({ workflow_name: "CI", engine_id: "copilot", model: "gpt-4o" });
        if (filePath === "/tmp/gh-aw/agent_usage.json") return JSON.stringify({ input_tokens: 10, output_tokens: 3, cache_read_tokens: 5, cache_write_tokens: 2 });
        if (filePath === "/tmp/gh-aw/agent_output.json") return JSON.stringify({ items: [], errors: [] });
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });

      await sendJobConclusionSpan("gh-aw.agent.conclusion", { startMs });

      const agentPayload = JSON.parse(fetchMock.mock.calls[0][1].body);
      const agentSpan = agentPayload.resourceSpans[0].scopeSpans[0].spans[0];
      expect(agentSpan.attributes).not.toContainEqual(expect.objectContaining({ key: "gen_ai.usage.input_tokens" }));
    });

    it.each(["gen_ai_compat", "gen_ai_v1"])("reports the BYOK endpoint host on run spans with opt-in %s", async optIn => {
      vi.stubEnv("OTEL_SEMCONV_STABILITY_OPT_IN", optIn);
      vi.stubEnv("GH_AW_INFO_GENAI_PROVIDER", "azure.ai.openai");
      const endpoint = new URL("https://gw.azure-api.net:8443/v1?key=private#fragment");
      endpoint.username = "user";
      endpoint.password = "placeholder";
      vi.stubEnv("GH_AW_INFO_GENAI_ENDPOINT", endpoint.href);

      await sendJobSetupSpan();
      await sendJobConclusionSpan("gh-aw.agent.conclusion", { startMs });

      expect(fetchMock.mock.calls).toHaveLength(3);
      for (const [, options] of fetchMock.mock.calls) {
        const span = JSON.parse(options.body).resourceSpans[0].scopeSpans[0].spans[0];
        const attrs = Object.fromEntries(span.attributes.map(attr => [attr.key, attr.value.stringValue]));
        expect(attrs["gen_ai.provider.name"]).toBe("azure.ai.openai");
        expect(attrs["server.address"]).toBe("gw.azure-api.net");
        expect(options.body).not.toContain("placeholder");
        expect(options.body).not.toContain("key=private");
      }
    });

    it("omits the endpoint host when no BYOK provider is configured", async () => {
      vi.stubEnv("GH_AW_INFO_GENAI_ENDPOINT", "https://gw.example.com/v1");

      await sendJobSetupSpan();
      await sendJobConclusionSpan("gh-aw.agent.conclusion", { startMs });

      expect(fetchMock.mock.calls).toHaveLength(3);
      for (const [, options] of fetchMock.mock.calls) {
        const span = JSON.parse(options.body).resourceSpans[0].scopeSpans[0].spans[0];
        const attrs = Object.fromEntries(span.attributes.map(attr => [attr.key, attr.value.stringValue]));
        expect(attrs).not.toHaveProperty("server.address");
      }
    });

    it.each([
      ["failure", "agent_failed"],
      ["timed_out", "timeout"],
      ["cancelled", "cancelled"],
    ])("sets error.type=%s on both agent spans for conclusion %s", async (conclusion, expectedErrorType) => {
      vi.stubEnv("GH_AW_AGENT_CONCLUSION", conclusion);
      await sendJobConclusionSpan("gh-aw.agent.conclusion", { startMs });
      const spans = fetchMock.mock.calls.map(([, options]) => JSON.parse(options.body).resourceSpans[0].scopeSpans[0].spans[0]);
      expect(spans).toHaveLength(2);
      for (const span of spans) {
        expect(span.attributes).toContainEqual({ key: "error.type", value: { stringValue: expectedErrorType } });
        expect(span.status.code).toBe(2);
      }
    });

    it.each([
      ["gen_ai_compat", "exit-code"],
      ["gen_ai_compat", "output-errors"],
      ["gen_ai_v1", "exit-code"],
      ["gen_ai_v1", "output-errors"],
    ])("classifies inferred agent failures in mode %s from %s", async (mode, evidence) => {
      vi.stubEnv("GH_AW_AGENT_CONCLUSION", "");
      vi.stubEnv("GH_AW_OTEL_METRICS", "true");
      vi.stubEnv("OTEL_SEMCONV_STABILITY_OPT_IN", mode);
      const sendMetrics = vi.spyOn(otlpMetrics, "sendOTLPMetrics").mockResolvedValue(true);
      const readFile = readFileSpy.getMockImplementation();
      readFileSpy.mockImplementation(filePath => {
        if (filePath === "/tmp/gh-aw/agent_execution_exit_code.txt" && evidence === "exit-code") return "1";
        if (filePath === "/tmp/gh-aw/agent_output.json" && evidence === "output-errors") return JSON.stringify({ items: [], errors: [{ message: "agent failed" }] });
        return readFile(filePath);
      });

      await sendJobConclusionSpan("gh-aw.agent.conclusion", { startMs });

      const payloads = fetchMock.mock.calls.map(([, options]) => JSON.parse(options.body));
      const spans = payloads.flatMap(payload => (payload.resourceSpans || []).flatMap(resource => resource.scopeSpans.flatMap(scope => scope.spans)));
      expect(spans).toHaveLength(2);
      for (const span of spans) {
        expect(span.status.code).toBe(2);
        expect(span.attributes).toContainEqual({ key: "error.type", value: { stringValue: "agent_failed" } });
      }
      expect(sendMetrics).toHaveBeenCalledOnce();
      const metrics = sendMetrics.mock.calls[0][0].resourceMetrics.flatMap(resource => resource.scopeMetrics.flatMap(scope => scope.metrics));
      const duration = metrics.find(metric => metric.name === "gen_ai.invoke_agent.duration");
      expect(duration.histogram.dataPoints[0].attributes).toContainEqual({ key: "error.type", value: { stringValue: "agent_failed" } });
    });

    it("does not classify a successful agent from the triggering workflow_run conclusion", async () => {
      vi.stubEnv("GH_AW_AGENT_CONCLUSION", "");
      readFileSpy.mockImplementation(filePath => {
        if (filePath === "/tmp/gh-aw/aw_info.json") return JSON.stringify({ workflow_name: "CI", engine_id: "copilot", model: "gpt-4o", workflow_run_conclusion: "failure" });
        if (filePath === "/tmp/gh-aw/agent_usage.json") return JSON.stringify({ input_tokens: 10, output_tokens: 3, cache_read_tokens: 5, cache_write_tokens: 2, input_tokens_inclusive: 17 });
        if (filePath === "/tmp/gh-aw/agent_output.json") return JSON.stringify({ items: [], errors: [] });
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });

      await sendJobConclusionSpan("gh-aw.agent.conclusion", { startMs });

      const payloads = fetchMock.mock.calls.map(([, options]) => JSON.parse(options.body));
      const spans = payloads.flatMap(payload => (payload.resourceSpans || []).flatMap(resourceSpans => (resourceSpans.scopeSpans || []).flatMap(scopeSpans => scopeSpans.spans || [])));
      expect(spans).toHaveLength(2);
      for (const span of spans) {
        expect(span.attributes).not.toContainEqual(expect.objectContaining({ key: "error.type" }));
        expect(span.status.code).toBe(0);
      }
    });

    it("puts invoke_agent attributes on the conclusion span when no dedicated agent span exists", async () => {
      vi.spyOn(fs, "statSync").mockImplementation(() => {
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });
      await sendJobConclusionSpan("gh-aw.agent.conclusion", { startMs });
      expect(fetchMock).toHaveBeenCalledTimes(1);
      const payload = JSON.parse(fetchMock.mock.calls[0][1].body);
      const span = payload.resourceSpans[0].scopeSpans[0].spans[0];
      expect(span.attributes).toContainEqual({ key: "gen_ai.operation.name", value: { stringValue: "invoke_agent" } });
      expect(payload.resourceSpans[0].scopeSpans[0].schemaUrl).toBe(GEN_AI_SCHEMA_URL);
    });

    it("uses the GenAI span shape by default when the opt-in is unset", async () => {
      vi.stubEnv("OTEL_SEMCONV_STABILITY_OPT_IN", undefined);
      await sendJobConclusionSpan("gh-aw.agent.conclusion", { startMs });
      const agentPayload = JSON.parse(fetchMock.mock.calls[0][1].body);
      const agentSpan = agentPayload.resourceSpans[0].scopeSpans[0].spans[0];
      expect(agentSpan.name).toBe("invoke_agent CI");
      expect(agentSpan.kind).toBe(1);
      expect(agentSpan.attributes).not.toContainEqual(expect.objectContaining({ key: "gen_ai.system" }));
      expect(agentPayload.resourceSpans[0].scopeSpans[0].schemaUrl).toBe(GEN_AI_SCHEMA_URL);
    });

    it("omits schema URLs and preserves the shipped span shape with gen_ai_compat", async () => {
      vi.stubEnv("OTEL_SEMCONV_STABILITY_OPT_IN", "gen_ai_compat");
      await sendJobConclusionSpan("gh-aw.agent.conclusion", { startMs });
      const agentPayload = JSON.parse(fetchMock.mock.calls[0][1].body);
      const agentSpan = agentPayload.resourceSpans[0].scopeSpans[0].spans[0];
      expect(agentSpan.name).toBe("gh-aw.agent.agent");
      expect(agentSpan.kind).toBe(3);
      expect(agentSpan.attributes).toContainEqual({ key: "gen_ai.system", value: { stringValue: "github_models" } });
      expect(agentSpan.attributes).toContainEqual({ key: "gen_ai.provider.name", value: { stringValue: "github" } });
      expect(agentPayload.resourceSpans[0].scopeSpans[0]).not.toHaveProperty("schemaUrl");
    });

    it("resets the semconv mode to unset for later tests", () => {
      expect(process.env.OTEL_SEMCONV_STABILITY_OPT_IN).toBe("http, gen_ai_v1");
    });
  });

  it.each([
    ["detection", { GH_AW_DETECTION_CONCLUSION: "failure" }, {}, "failure"],
    ["safe_outputs", {}, { jobResult: "failure" }, "failure"],
    ["safe_outputs", {}, {}, undefined],
  ])("labels %s job metrics with the job's own result, not the agent result", async (jobName, env, options, expectedJobResult) => {
    process.env.GH_AW_OTEL_METRICS = "true";
    process.env.INPUT_JOB_NAME = jobName;
    process.env.GH_AW_AGENT_CONCLUSION = "success";
    Object.assign(process.env, env);
    await sendJobConclusionSpan(`gh-aw.${jobName}.conclusion`, { startMs: Date.now() - 5000, ...options });
    const span = appendSpy.mock.calls.filter(([filePath]) => filePath === OTEL_JSONL_PATH).map(([, content]) => JSON.parse(String(content).trim()))[0].resourceSpans[0].scopeSpans[0].spans[0];
    expect(span.status.code).toBe(expectedJobResult === "failure" ? 2 : 1);
    const errorTypeAttr = span.attributes.find(attr => attr.key === "error.type");
    expect(errorTypeAttr?.value.stringValue).toBe(expectedJobResult === "failure" ? "job_failed" : undefined);
    const metrics = mirrorLines.filter(line => line.includes('"resourceMetrics"')).flatMap(line => JSON.parse(line.trim()).resourceMetrics[0].scopeMetrics[0].metrics);
    const resultOf = name => metrics.find(metric => metric.name === name).histogram.dataPoints[0].attributes.find(attr => attr.key === "cicd.pipeline.task.run.result")?.value.stringValue;
    expect(resultOf("gh_aw.job.duration")).toBe(expectedJobResult);
    expect(resultOf("gh_aw.run.duration")).toBe("success");
    expect(metrics.some(metric => metric.name === "gh_aw.job.errors")).toBe(expectedJobResult === "failure");
    expect(metrics.some(metric => metric.name === "gh_aw.run.errors")).toBe(false);
  });

  it.each([
    ["failure", "job_failed", false, "gen_ai_compat"],
    ["failure", "job_failed", true, "gen_ai_compat"],
    ["failure", "job_failed", false, "gen_ai_v1"],
    ["timed_out", "job_timed_out", true, "gen_ai_compat"],
    ["cancelled", "job_cancelled", true, "gen_ai_compat"],
  ])("marks push_routing_history conclusion span ERROR with error.type=%s on jobResult=%s (metrics=%s, semconv=%s) without changing run status", async (jobResult, expectedErrorType, metricsEnabled, semconv) => {
    const prevSemconv = process.env.OTEL_SEMCONV_STABILITY_OPT_IN;
    try {
      if (metricsEnabled) {
        process.env.GH_AW_OTEL_METRICS = "true";
      }
      if (semconv) {
        process.env.OTEL_SEMCONV_STABILITY_OPT_IN = semconv;
      } else {
        delete process.env.OTEL_SEMCONV_STABILITY_OPT_IN;
      }
      process.env.INPUT_JOB_NAME = "push_routing_history";
      process.env.GH_AW_AGENT_CONCLUSION = "success";

      await sendJobConclusionSpan("gh-aw.push_routing_history.conclusion", { startMs: Date.now() - 5000, jobResult });

      const spanPayloads = appendSpy.mock.calls.filter(([filePath]) => filePath === OTEL_JSONL_PATH).map(([, content]) => JSON.parse(String(content).trim()));
      expect(spanPayloads).toHaveLength(1);
      const span = spanPayloads[0].resourceSpans[0].scopeSpans[0].spans[0];
      expect(span.name).toBe("gh-aw.push_routing_history.conclusion");
      expect(span.status.code).toBe(2);
      expect(span.status.message).toBe(`push_routing_history ${jobResult}`);
      const attrs = Object.fromEntries(span.attributes.map(a => [a.key, a.value.stringValue ?? a.value.intValue]));
      expect(attrs["gh-aw.job.name"]).toBe("push_routing_history");
      expect(attrs["gh-aw.run.status"]).toBe("success");
      expect(attrs["error.type"]).toBe(expectedErrorType);

      const metricPayloads = mirrorLines.filter(line => line.includes('"resourceMetrics"')).map(line => JSON.parse(line.trim()));
      if (metricsEnabled) {
        expect(metricPayloads).toHaveLength(1);
        const metrics = metricPayloads[0].resourceMetrics[0].scopeMetrics[0].metrics;
        const jobErrors = metrics.filter(metric => metric.name === "gh_aw.job.errors");
        expect(jobErrors).toHaveLength(1);
        const point = jobErrors[0].sum.dataPoints[0];
        expect(point.asInt).toBe("1");
        expect(point.attributes).toContainEqual({ key: "gh-aw.job.name", value: { stringValue: "push_routing_history" } });
        expect(point.attributes).toContainEqual({ key: "cicd.pipeline.task.run.result", value: { stringValue: jobResult } });
        expect(metrics.some(metric => metric.name === "gh_aw.run.errors")).toBe(false);
      } else {
        expect(metricPayloads).toHaveLength(0);
      }
    } finally {
      if (prevSemconv === undefined) {
        delete process.env.OTEL_SEMCONV_STABILITY_OPT_IN;
      } else {
        process.env.OTEL_SEMCONV_STABILITY_OPT_IN = prevSemconv;
      }
    }
  });

  it("ignores unknown GH_AW_JOB_RESULT values so untrusted strings cannot leak into OTLP payloads", async () => {
    process.env.GH_AW_OTEL_METRICS = "true";
    process.env.INPUT_JOB_NAME = "push_routing_history";
    process.env.GH_AW_JOB_RESULT = "leaked-secret-value";

    await sendJobConclusionSpan("gh-aw.push_routing_history.conclusion", { startMs: Date.now() - 5000 });

    const span = appendSpy.mock.calls.filter(([filePath]) => filePath === OTEL_JSONL_PATH).map(([, content]) => JSON.parse(String(content).trim()))[0].resourceSpans[0].scopeSpans[0].spans[0];
    expect(span.status.code).toBe(1);
    expect(span.attributes.some(attr => attr.key === "error.type")).toBe(false);

    const metrics = mirrorLines.filter(line => line.includes('"resourceMetrics"')).flatMap(line => JSON.parse(line.trim()).resourceMetrics[0].scopeMetrics[0].metrics);
    const durationAttrs = metrics.find(metric => metric.name === "gh_aw.job.duration").histogram.dataPoints[0].attributes;
    expect(durationAttrs.some(attr => attr.key === "cicd.pipeline.task.run.result")).toBe(false);
    expect(metrics.some(metric => metric.name === "gh_aw.job.errors")).toBe(false);
  });

  it("keeps push_routing_history span OK and skips gh_aw.job.errors on jobResult=success", async () => {
    process.env.GH_AW_OTEL_METRICS = "true";
    process.env.INPUT_JOB_NAME = "push_routing_history";
    await sendJobConclusionSpan("gh-aw.push_routing_history.conclusion", { startMs: Date.now() - 5000, jobResult: "success" });

    const spanPayloads = appendSpy.mock.calls.filter(([filePath]) => filePath === OTEL_JSONL_PATH).map(([, content]) => JSON.parse(String(content).trim()));
    expect(spanPayloads).toHaveLength(1);
    const span = spanPayloads[0].resourceSpans[0].scopeSpans[0].spans[0];
    expect(span.status.code).toBe(1);
    expect(span.status.message).toBeUndefined();
    expect(span.attributes.some(attr => attr.key === "error.type")).toBe(false);

    const metrics = mirrorLines.filter(line => line.includes('"resourceMetrics"')).flatMap(line => JSON.parse(line.trim()).resourceMetrics[0].scopeMetrics[0].metrics);
    expect(metrics.some(metric => metric.name === "gh_aw.job.errors")).toBe(false);
  });

  it("does not downgrade an agent-failure conclusion span or alter agent job status semantics via jobResult", async () => {
    process.env.INPUT_JOB_NAME = "conclusion";
    process.env.GH_AW_AGENT_CONCLUSION = "failure";
    await sendJobConclusionSpan("gh-aw.conclusion.conclusion", { startMs: Date.now() - 5000, jobResult: "success" });

    const conclusionSpan = appendSpy.mock.calls.filter(([filePath]) => filePath === OTEL_JSONL_PATH).map(([, content]) => JSON.parse(String(content).trim()))[0].resourceSpans[0].scopeSpans[0].spans[0];
    expect(conclusionSpan.status.code).toBe(2);
    expect(conclusionSpan.status.message).toBe("agent failure");

    appendSpy.mockClear();
    delete process.env.GH_AW_AGENT_CONCLUSION;
    process.env.INPUT_JOB_NAME = "agent";
    await sendJobConclusionSpan("gh-aw.agent.conclusion", { startMs: Date.now() - 5000, jobResult: "failure" });

    const agentSpan = appendSpy.mock.calls.filter(([filePath]) => filePath === OTEL_JSONL_PATH).map(([, content]) => JSON.parse(String(content).trim()))[0].resourceSpans[0].scopeSpans[0].spans[0];
    expect(agentSpan.status.code).toBe(1);
  });

  it("sends a span with the given span name", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.GITHUB_RUN_ID = "111";
    process.env.GITHUB_ACTOR = "octocat";
    process.env.GITHUB_REPOSITORY = "owner/repo";

    await sendJobConclusionSpan("gh-aw.job.safe-outputs");

    expect(mockFetch).toHaveBeenCalledOnce();
    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const span = body.resourceSpans[0].scopeSpans[0].spans[0];
    expect(span.name).toBe("gh-aw.job.safe-outputs");
    expect(span.traceId).toMatch(/^[0-9a-f]{32}$/);
    expect(span.spanId).toMatch(/^[0-9a-f]{16}$/);
  });

  it("emits graders only on the conclusion job span", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);
    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.INPUT_JOB_NAME = "conclusion";
    const readFileSpy = vi.spyOn(fs, "readFileSync").mockImplementation(filePath => {
      if (filePath === "/tmp/gh-aw/usage/graders/grader_results.json") {
        return JSON.stringify({ results: [{ id: "quality", status: "pass", value: 0.9 }] });
      }
      throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
    });

    await sendJobConclusionSpan("gh-aw.conclusion.conclusion");
    process.env.INPUT_JOB_NAME = "agent";
    await sendJobConclusionSpan("gh-aw.agent.conclusion");
    readFileSpy.mockRestore();

    const spans = mockFetch.mock.calls.map(([, request]) => JSON.parse(request.body).resourceSpans[0].scopeSpans[0].spans[0]);
    expect(spans[0].attributes).toContainEqual(buildAttr("gh-aw.graders.count", 1));
    expect(spans[0].events).toContainEqual(expect.objectContaining({ name: "grader.result" }));
    expect(spans[1].attributes.map(attribute => attribute.key)).not.toContain("gh-aw.graders.count");
    expect((spans[1].events ?? []).map(event => event.name)).not.toContain("grader.result");
  });

  it("emits eval results only on the evals job conclusion span", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);
    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.INPUT_JOB_NAME = "evals";
    const readFileSpy = vi.spyOn(fs, "readFileSync").mockImplementation(filePath => {
      if (filePath === "/tmp/gh-aw/evals.jsonl") {
        return `${JSON.stringify({ id: "quality", answer: "YES", model: "gpt-5" })}\n`;
      }
      throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
    });

    await sendJobConclusionSpan("gh-aw.evals.conclusion");
    process.env.INPUT_JOB_NAME = "conclusion";
    await sendJobConclusionSpan("gh-aw.conclusion.conclusion");
    readFileSpy.mockRestore();

    const spans = mockFetch.mock.calls.map(([, request]) => JSON.parse(request.body).resourceSpans[0].scopeSpans[0].spans[0]);
    expect(spans[0].attributes).toContainEqual(buildAttr("gh-aw.evals.count", 1));
    expect(spans[0].events).toContainEqual(expect.objectContaining({ name: "eval.result" }));
    expect(spans[1].attributes.map(attribute => attribute.key)).not.toContain("gh-aw.evals.count");
    expect((spans[1].events ?? []).map(event => event.name)).not.toContain("eval.result");
  });

  it("emits live episode attributes on conclusion spans from aw_info workflow_call context", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.GITHUB_RUN_ID = "888";
    process.env.GITHUB_RUN_ATTEMPT = "4";
    process.env.GITHUB_REPOSITORY = "owner/repo";

    const readFileSpy = vi.spyOn(fs, "readFileSync").mockImplementation(filePath => {
      if (filePath === "/tmp/gh-aw/aw_info.json") {
        return JSON.stringify({ context: { episode_id: "episode-123", hop_id: "123-1", parent_hop_id: "122-1", workflow_call_id: "123-1", otel_trace_id: "a".repeat(32) } });
      }
      throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
    });

    await sendJobConclusionSpan("gh-aw.job.conclusion");

    readFileSpy.mockRestore();

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const span = body.resourceSpans[0].scopeSpans[0].spans[0];
    expect(span.attributes).toContainEqual({ key: "gh-aw.episode.id", value: { stringValue: "episode-123" } });
    expect(span.attributes).toContainEqual({ key: "gh-aw.episode.kind", value: { stringValue: "workflow_call" } });
    expect(span.attributes).toContainEqual({ key: "gh-aw.hop.id", value: { stringValue: "888-4" } });
    expect(span.attributes).toContainEqual({ key: "gh-aw.hop.parent_id", value: { stringValue: "123-1" } });
    expect(span.attributes).toContainEqual({ key: "gh-aw.workflow_call.id", value: { stringValue: "888-4" } });
    expect(span.attributes).toContainEqual({ key: "gh-aw.workflow_call.parent_id", value: { stringValue: "123-1" } });
    expect(span.traceId).toBe("a".repeat(32));
  });

  it("emits a dedicated gh-aw.<job>.agent span when startMs and agent_output mtime are available", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.INPUT_JOB_NAME = "agent";
    process.env.GITHUB_AW_OTEL_TRACE_ID = "f".repeat(32);
    process.env.GITHUB_AW_OTEL_PARENT_SPAN_ID = "abcdef1234567890";
    process.env.GH_AW_MAX_AI_CREDITS = "1000";

    const startMs = 1_700_000_000_000;
    const endMs = 1_700_000_005_000;
    const statSpy = vi.spyOn(fs, "statSync").mockReturnValue(/** @type {Partial<fs.Stats>} */ { mtimeMs: endMs });
    const readFileSpy = vi.spyOn(fs, "readFileSync").mockImplementation(filePath => {
      if (filePath === "/tmp/gh-aw/agent_output.json") {
        return JSON.stringify({ items: [{ type: "issue" }, { type: "pull_request" }] });
      }
      if (filePath === "/tmp/gh-aw/agent/graders/grader_results.json") {
        return JSON.stringify({ results: [{ id: "quality", status: "pass" }] });
      }
      throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
    });

    await sendJobConclusionSpan("gh-aw.agent.conclusion", { startMs });

    statSpy.mockRestore();
    readFileSpy.mockRestore();
    expect(mockFetch).toHaveBeenCalledTimes(2);

    const agentBody = JSON.parse(mockFetch.mock.calls[0][1].body);
    const agentSpan = agentBody.resourceSpans[0].scopeSpans[0].spans[0];
    expect(agentSpan.name).toBe("gh-aw.agent.agent");
    expect(agentSpan.startTimeUnixNano).toBe(toNanoString(startMs));
    expect(agentSpan.endTimeUnixNano).toBe(toNanoString(endMs));

    const conclusionBody = JSON.parse(mockFetch.mock.calls[1][1].body);
    const conclusionSpan = conclusionBody.resourceSpans[0].scopeSpans[0].spans[0];
    expect(conclusionSpan.name).toBe("gh-aw.agent.conclusion");
    expect(agentSpan.traceId).toBe(conclusionSpan.traceId);
    expect(agentSpan.parentSpanId).toBe(conclusionSpan.spanId);
    expect(agentSpan.parentSpanId).not.toBe("abcdef1234567890");
    expect(conclusionSpan.parentSpanId).toBe("abcdef1234567890");
    expect(agentSpan.attributes).toContainEqual({ key: "gh-aw.output.item_count", value: { intValue: 2 } });
    expect(conclusionSpan.attributes).toContainEqual({ key: "gh-aw.output.item_count", value: { intValue: 2 } });
    expect(agentSpan.attributes.map(attribute => attribute.key)).not.toContain("gh-aw.graders.count");
    expect(conclusionSpan.attributes.map(attribute => attribute.key)).not.toContain("gh-aw.graders.count");
    expect((conclusionSpan.events ?? []).map(event => event.name)).not.toContain("grader.result");
    const agentKeys = agentSpan.attributes.map(a => a.key);
    const conclusionKeys = conclusionSpan.attributes.map(a => a.key);
    expect(agentKeys).not.toContain("gh-aw.max_ai_credits");
    expect(agentKeys).not.toContain("gh-aw.max_ai_credits_exceeded");
    expect(agentKeys).not.toContain("gh-aw.ai_credits_rate_limit_error");
    expect(conclusionKeys).toContain("gh-aw.max_ai_credits");
    expect(conclusionKeys).toContain("gh-aw.max_ai_credits_exceeded");
    expect(conclusionKeys).toContain("gh-aw.ai_credits_rate_limit_error");
  });

  it("uses agent_cli_start_ms.txt as agent span start time when file is present", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.INPUT_JOB_NAME = "agent";
    process.env.GITHUB_AW_OTEL_TRACE_ID = "f".repeat(32);
    process.env.GITHUB_AW_OTEL_PARENT_SPAN_ID = "abcdef1234567890";

    // The CLI start time is later than the job start time passed as options.startMs,
    // simulating a realistic scenario where the audit and proxy startup took time.
    const jobStartMs = 1_700_000_000_000; // end of setup step
    const cliStartMs = 1_700_000_030_000; // 30 s later: start of Execute CLI step
    const endMs = 1_700_000_090_000;

    const statSpy = vi.spyOn(fs, "statSync").mockReturnValue(/** @type {Partial<fs.Stats>} */ { mtimeMs: endMs });
    const readFileSpy = vi.spyOn(fs, "readFileSync").mockImplementation(filePath => {
      if (filePath === "/tmp/gh-aw/agent_cli_start_ms.txt") {
        return String(cliStartMs);
      }
      throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
    });

    await sendJobConclusionSpan("gh-aw.agent.conclusion", { startMs: jobStartMs });

    statSpy.mockRestore();
    readFileSpy.mockRestore();
    expect(mockFetch).toHaveBeenCalledTimes(2);

    const agentBody = JSON.parse(mockFetch.mock.calls[0][1].body);
    const agentSpan = agentBody.resourceSpans[0].scopeSpans[0].spans[0];
    expect(agentSpan.name).toBe("gh-aw.agent.agent");
    // Agent span must start from the CLI-step timestamp, not the job start time.
    expect(agentSpan.startTimeUnixNano).toBe(toNanoString(cliStartMs));
    expect(agentSpan.endTimeUnixNano).toBe(toNanoString(endMs));

    const conclusionBody = JSON.parse(mockFetch.mock.calls[1][1].body);
    const conclusionSpan = conclusionBody.resourceSpans[0].scopeSpans[0].spans[0];
    // Conclusion span still starts from the job start time (options.startMs).
    expect(conclusionSpan.startTimeUnixNano).toBe(toNanoString(jobStartMs));
  });

  it("falls back to options.startMs as agent span start when agent_cli_start_ms.txt is absent", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.INPUT_JOB_NAME = "agent";
    process.env.GITHUB_AW_OTEL_TRACE_ID = "f".repeat(32);

    const startMs = 1_700_000_000_000;
    const endMs = 1_700_000_005_000;

    const statSpy = vi.spyOn(fs, "statSync").mockReturnValue(/** @type {Partial<fs.Stats>} */ { mtimeMs: endMs });
    const readFileSpy = vi.spyOn(fs, "readFileSync").mockImplementation(() => {
      // Simulate all files absent (no agent_cli_start_ms.txt)
      throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
    });

    await sendJobConclusionSpan("gh-aw.agent.conclusion", { startMs });

    statSpy.mockRestore();
    readFileSpy.mockRestore();
    expect(mockFetch).toHaveBeenCalledTimes(2);

    const agentBody = JSON.parse(mockFetch.mock.calls[0][1].body);
    const agentSpan = agentBody.resourceSpans[0].scopeSpans[0].spans[0];
    expect(agentSpan.name).toBe("gh-aw.agent.agent");
    // Must fall back to options.startMs when the file is absent.
    expect(agentSpan.startTimeUnixNano).toBe(toNanoString(startMs));
  });

  it("falls back to options.startMs when agent_cli_start_ms.txt contains an invalid value", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.INPUT_JOB_NAME = "agent";
    process.env.GITHUB_AW_OTEL_TRACE_ID = "f".repeat(32);

    const startMs = 1_700_000_000_000;
    const endMs = 1_700_000_005_000;

    const statSpy = vi.spyOn(fs, "statSync").mockReturnValue(/** @type {Partial<fs.Stats>} */ { mtimeMs: endMs });
    const readFileSpy = vi.spyOn(fs, "readFileSync").mockImplementation(filePath => {
      if (filePath === "/tmp/gh-aw/agent_cli_start_ms.txt") {
        return "not-a-number"; // invalid content
      }
      throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
    });

    await sendJobConclusionSpan("gh-aw.agent.conclusion", { startMs });

    statSpy.mockRestore();
    readFileSpy.mockRestore();
    expect(mockFetch).toHaveBeenCalledTimes(2);

    const agentBody = JSON.parse(mockFetch.mock.calls[0][1].body);
    const agentSpan = agentBody.resourceSpans[0].scopeSpans[0].spans[0];
    expect(agentSpan.name).toBe("gh-aw.agent.agent");
    // Must fall back to options.startMs for invalid file content.
    expect(agentSpan.startTimeUnixNano).toBe(toNanoString(startMs));
  });

  it("does not emit a dedicated agent span when agent_output mtime is unavailable", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);

    const statSpy = vi.spyOn(fs, "statSync").mockImplementation(() => {
      throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
    });

    await sendJobConclusionSpan("gh-aw.job.conclusion", { startMs: 1_700_000_000_000 });

    statSpy.mockRestore();
    expect(mockFetch).toHaveBeenCalledOnce();
    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const span = body.resourceSpans[0].scopeSpans[0].spans[0];
    expect(span.name).toBe("gh-aw.job.conclusion");
  });

  /**
   * Hides host runner evidence (e.g. a retained /tmp/gh-aw/agent_cli_start_ms.txt or
   * awf-config.json from an earlier job) so each test controls its own inputs.
   */
  function useNoRunnerEvidence() {
    const enoent = () => {
      throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
    };
    vi.spyOn(fs, "existsSync").mockReturnValue(false);
    vi.spyOn(fs, "readFileSync").mockImplementation(enoent);
    vi.spyOn(fs, "statSync").mockImplementation(enoent);
  }

  /** @param {number} startMs */
  function useKilledJobClock(startMs) {
    vi.spyOn(perfHooks.performance, "timeOrigin", "get").mockReturnValue(startMs);
    vi.spyOn(perfHooks.performance, "now").mockReturnValue(5000);
  }

  it("emits a dedicated agent span on timed_out when agent_output mtime is unavailable", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.INPUT_JOB_NAME = "agent";
    process.env.GH_AW_AGENT_CONCLUSION = "timed_out";

    const startMs = 1_700_000_000_000;
    useNoRunnerEvidence();
    useKilledJobClock(startMs);

    await sendJobConclusionSpan("gh-aw.agent.conclusion", { startMs });

    expect(mockFetch).toHaveBeenCalledTimes(2);

    const agentBody = JSON.parse(mockFetch.mock.calls[0][1].body);
    const agentSpan = agentBody.resourceSpans[0].scopeSpans[0].spans[0];
    expect(agentSpan.name).toBe("gh-aw.agent.agent");
    expect(agentSpan.startTimeUnixNano).toBe(toNanoString(startMs));
    expect(agentSpan.endTimeUnixNano).toBe(toNanoString(startMs + 5000));

    const conclusionBody = JSON.parse(mockFetch.mock.calls[1][1].body);
    const conclusionSpan = conclusionBody.resourceSpans[0].scopeSpans[0].spans[0];
    expect(conclusionSpan.name).toBe("gh-aw.agent.conclusion");
    expect(agentSpan.parentSpanId).toBe(conclusionSpan.spanId);
    expect(conclusionSpan.status.code).toBe(2);
    expect(conclusionSpan.status.message).toContain("agent timed_out");
  });

  it("emits a dedicated agent span on cancelled when agent_output mtime is unavailable", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.INPUT_JOB_NAME = "agent";
    process.env.GH_AW_AGENT_CONCLUSION = "cancelled";

    const startMs = 1_700_000_000_000;
    useNoRunnerEvidence();
    useKilledJobClock(startMs);

    await sendJobConclusionSpan("gh-aw.agent.conclusion", { startMs });

    expect(mockFetch).toHaveBeenCalledTimes(2);

    const agentBody = JSON.parse(mockFetch.mock.calls[0][1].body);
    const agentSpan = agentBody.resourceSpans[0].scopeSpans[0].spans[0];
    expect(agentSpan.name).toBe("gh-aw.agent.agent");
    expect(agentSpan.startTimeUnixNano).toBe(toNanoString(startMs));
    expect(agentSpan.endTimeUnixNano).toBe(toNanoString(startMs + 5000));

    const conclusionBody = JSON.parse(mockFetch.mock.calls[1][1].body);
    const conclusionSpan = conclusionBody.resourceSpans[0].scopeSpans[0].spans[0];
    expect(conclusionSpan.name).toBe("gh-aw.agent.conclusion");
    expect(agentSpan.parentSpanId).toBe(conclusionSpan.spanId);
    expect(conclusionSpan.status.code).toBe(2);
    expect(conclusionSpan.status.message).toContain("agent cancelled");
  });

  it("does not emit a dedicated agent span for non-agent jobs", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.INPUT_JOB_NAME = "safe-outputs";

    const statSpy = vi.spyOn(fs, "statSync").mockReturnValue(/** @type {Partial<fs.Stats>} */ { mtimeMs: 1_700_000_005_000 });

    await sendJobConclusionSpan("gh-aw.safe-outputs.conclusion", { startMs: 1_700_000_000_000 });

    statSpy.mockRestore();
    expect(mockFetch).toHaveBeenCalledOnce();
    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    expect(body.resourceSpans[0].scopeSpans[0].spans).toHaveLength(1);
    const span = body.resourceSpans[0].scopeSpans[0].spans[0];
    expect(span.name).toBe("gh-aw.safe-outputs.conclusion");
  });

  it("emits the agent span with SPAN_KIND_CLIENT (3)", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.INPUT_JOB_NAME = "agent";

    const startMs = 1_700_000_000_000;
    const endMs = 1_700_000_005_000;
    const statSpy = vi.spyOn(fs, "statSync").mockReturnValue(/** @type {Partial<fs.Stats>} */ { mtimeMs: endMs });
    const readFileSpy = vi.spyOn(fs, "readFileSync").mockImplementation(() => {
      throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
    });

    await sendJobConclusionSpan("gh-aw.agent.conclusion", { startMs });

    statSpy.mockRestore();
    readFileSpy.mockRestore();

    const agentBody = JSON.parse(mockFetch.mock.calls[0][1].body);
    const agentSpan = agentBody.resourceSpans[0].scopeSpans[0].spans[0];
    expect(agentSpan.name).toBe("gh-aw.agent.agent");
    expect(agentSpan.kind).toBe(3); // SPAN_KIND_CLIENT
  });

  it("includes gen_ai.request.model, gen_ai.system, gh-aw.engine.id, gen_ai.operation.name and gen_ai.workflow.name on the agent span from aw_info.json", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.INPUT_JOB_NAME = "agent";

    const startMs = 1_700_000_000_000;
    const endMs = 1_700_000_005_000;
    const statSpy = vi.spyOn(fs, "statSync").mockReturnValue(/** @type {Partial<fs.Stats>} */ { mtimeMs: endMs });
    const readFileSpy = vi.spyOn(fs, "readFileSync").mockImplementation(filePath => {
      if (filePath === "/tmp/gh-aw/aw_info.json") {
        return JSON.stringify({ model: "claude-3-5-sonnet-20241022", engine_id: "claude", workflow_name: "otel-advisor" });
      }
      throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
    });

    await sendJobConclusionSpan("gh-aw.agent.conclusion", { startMs });

    statSpy.mockRestore();
    readFileSpy.mockRestore();

    const agentBody = JSON.parse(mockFetch.mock.calls[0][1].body);
    const agentSpan = agentBody.resourceSpans[0].scopeSpans[0].spans[0];
    expect(agentSpan.name).toBe("gh-aw.agent.agent");
    const attrs = Object.fromEntries(agentSpan.attributes.map(a => [a.key, a.value.stringValue ?? a.value.intValue]));
    expect(attrs["gen_ai.operation.name"]).toBe("chat");
    expect(attrs["gen_ai.request.model"]).toBe("claude-3-5-sonnet-20241022");
    expect(attrs["gen_ai.system"]).toBe("anthropic");
    expect(attrs["gen_ai.provider.name"]).toBe("anthropic");
    expect(attrs["gen_ai.agent.name"]).toBe("otel-advisor");
    expect(attrs["gh-aw.engine.id"]).toBe("claude");
    expect(attrs["gh-aw.engine"]).toBeUndefined();
    expect(attrs["gen_ai.workflow.name"]).toBe("otel-advisor");

    const conclusionBody = JSON.parse(mockFetch.mock.calls[1][1].body);
    const conclusionSpan = conclusionBody.resourceSpans[0].scopeSpans[0].spans[0];
    const conclusionAttrs = Object.fromEntries(conclusionSpan.attributes.map(a => [a.key, a.value.stringValue ?? a.value.intValue]));
    expect(conclusionAttrs["gen_ai.operation.name"]).toBe("chat");
    expect(conclusionAttrs["gen_ai.agent.name"]).toBe("otel-advisor");
    expect(conclusionAttrs["gen_ai.workflow.name"]).toBe("otel-advisor");
  });

  it("reports routed model, effort, and routing metadata from aw_info.json", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.INPUT_JOB_NAME = "agent";
    process.env.GH_AW_TMP_DIR = nodeFs.mkdtempSync(path.join(os.tmpdir(), "gh-aw-routed-otel-"));

    const statSpy = vi.spyOn(fs, "statSync").mockReturnValue(/** @type {Partial<fs.Stats>} */ { mtimeMs: 1_700_000_005_000 });
    const infoPath = path.join(process.env.GH_AW_TMP_DIR, "aw_info.json");
    nodeFs.writeFileSync(
      infoPath,
      JSON.stringify({
        model: "gpt-5.6-luna",
        requested_model: "auto",
        engine_id: "copilot",
        model_routing: { status: "selected", wire_model: "gpt-5.6-luna", effort: "xhigh", mode: "awf-routed", router_version: "0.28.49" },
      })
    );
    const proxyRoutingPath = path.join(process.env.GH_AW_TMP_DIR, "sandbox/firewall/logs/api-proxy-logs/model-routing.jsonl");
    originalMkdirSync(path.dirname(proxyRoutingPath), { recursive: true });
    nodeFs.writeFileSync(
      proxyRoutingPath,
      [
        JSON.stringify({
          _schema: "model-routing/v0.28.49",
          stage: "selection",
          objective: { goal: "cost" },
          labels: { task_type: "fix", scope: "local", task_complexity: "medium" },
          degraded_classification: true,
          classifier_model: null,
          classifier_attempts: 1,
        }),
        JSON.stringify({ _schema: "model-routing/v0.28.49", stage: "request", routed: "deviated", deviations: ["effort"] }),
      ].join("\n")
    );

    try {
      await sendJobConclusionSpan("gh-aw.agent.conclusion", { startMs: 1_700_000_000_000 });
    } finally {
      statSpy.mockRestore();
      nodeFs.rmSync(process.env.GH_AW_TMP_DIR, { recursive: true, force: true });
    }

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const span = body.resourceSpans[0].scopeSpans[0].spans[0];
    const attrs = Object.fromEntries(span.attributes.map(a => [a.key, a.value.stringValue ?? a.value.intValue ?? a.value.boolValue]));
    expect(attrs["gen_ai.request.model"]).toBe("gpt-5.6-luna");
    expect(attrs["gh-aw.model.requested"]).toBe("auto");
    expect(attrs["gh-aw.model.effort"]).toBe("xhigh");
    expect(attrs["gh-aw.model_routing.status"]).toBe("selected");
    expect(attrs["gh-aw.model_routing.mode"]).toBe("awf-routed");
    expect(attrs["gh-aw.model_routing.router_version"]).toBe("0.28.49");
    expect(attrs["gh-aw.model_routing.objective"]).toBe("cost");
    expect(attrs["gh-aw.model_routing.task_type"]).toBe("fix");
    expect(attrs["gh-aw.model_routing.scope"]).toBe("local");
    expect(attrs["gh-aw.model_routing.complexity"]).toBe("medium");
    expect(attrs["gh-aw.model_routing.degraded"]).toBe(true);
    expect(attrs["gh-aw.model_routing.classifier_attempts"]).toBe(1);
    expect(attrs).not.toHaveProperty("gh-aw.model_routing.classifier_model");
    const attemptsBySpan = mockFetch.mock.calls.map(([, { body }]) => {
      const { name, attributes } = JSON.parse(body).resourceSpans[0].scopeSpans[0].spans[0];
      return [name, attributes.find(attr => attr.key === "gh-aw.model_routing.classifier_attempts")?.value];
    });
    expect(attemptsBySpan).toEqual([
      ["gh-aw.agent.agent", { intValue: 1 }],
      ["gh-aw.agent.conclusion", { intValue: 1 }],
    ]);
    expect(attrs["gh-aw.model_routing.deviated_requests"]).toBe(1);
  });

  it("emits sparse session routing data only on the agent conclusion span", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);
    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.INPUT_JOB_NAME = "agent";
    process.env.GH_AW_AIC = "0.125";
    process.env.GH_AW_TMP_DIR = nodeFs.mkdtempSync(path.join(os.tmpdir(), "gh-aw-routed-session-"));
    const infoPath = path.join(process.env.GH_AW_TMP_DIR, "aw_info.json");
    const sessionPath = path.join(process.env.GH_AW_TMP_DIR, "usage/aw_session.jsonl");
    nodeFs.writeFileSync(infoPath, JSON.stringify({ model: "gpt-5.6-luna", requested_model: "auto", model_routing: { status: "selected", mode: "awinfo-mode", router_version: "0.28.49" } }));
    originalMkdirSync(path.dirname(sessionPath), { recursive: true });
    nodeFs.writeFileSync(
      sessionPath,
      [
        {
          type: "workflow.info",
          data: { modelRouting: { status: "selected", mode: "session-mode", routerVersion: "1.2.3" } },
          provenance: { component: "workflow", phase: "agent" },
        },
        { type: "model_routing.outcome", data: { status: "selected" }, provenance: { component: "agent", phase: "agent" } },
        {
          type: "firewall.model_routing",
          data: {
            schema: "model-routing/v0.28.49",
            stage: "selection",
            objective: { goal: "cost" },
            labels: { task_type: "fix", scope: "local", task_complexity: "medium" },
            degraded_classification: false,
            degraded_reason: "not for telemetry",
            selected_id: "not-for-telemetry",
            ranked_choices: [{ model: "not-for-telemetry" }],
            conversation_hash: "not-for-telemetry",
          },
          provenance: { component: "firewall", phase: "agent" },
        },
        {
          type: "firewall.model_routing",
          data: { schema: "model-routing/v0.28.49", stage: "request", routed: "deviated", deviations: ["effort"] },
          provenance: { component: "firewall", phase: "agent" },
        },
        {
          type: "firewall.token_usage",
          data: { purpose: "routing_classification", path: "/responses", xInitiator: "router", aic: 0.04 },
          provenance: { component: "firewall", phase: "agent" },
        },
      ]
        .map(JSON.stringify)
        .join("\n")
    );
    const proxyRoutingPath = path.join(process.env.GH_AW_TMP_DIR, "sandbox/firewall/logs/api-proxy-logs/model-routing.jsonl");
    originalMkdirSync(path.dirname(proxyRoutingPath), { recursive: true });
    nodeFs.writeFileSync(proxyRoutingPath, JSON.stringify({ _schema: "model-routing/v0.30.2", stage: "selection", classifier_model: "github-copilot/claude-haiku-5.5", classifier_attempts: 2 }));

    try {
      await sendJobConclusionSpan("gh-aw.agent.conclusion", { startMs: 1_700_000_000_000 });
    } finally {
      nodeFs.rmSync(process.env.GH_AW_TMP_DIR, { recursive: true, force: true });
    }

    const span = JSON.parse(mockFetch.mock.calls[0][1].body).resourceSpans[0].scopeSpans[0].spans[0];
    const attrs = Object.fromEntries(span.attributes.map(attr => [attr.key, attr.value.stringValue ?? attr.value.intValue ?? attr.value.doubleValue ?? attr.value.boolValue]));
    expect(attrs).toMatchObject({
      "gh-aw.model_routing.status": "selected",
      "gh-aw.model_routing.mode": "awinfo-mode",
      "gh-aw.model_routing.router_version": "0.28.49",
      "gh-aw.model_routing.objective": "cost",
      "gh-aw.model_routing.task_type": "fix",
      "gh-aw.model_routing.scope": "local",
      "gh-aw.model_routing.complexity": "medium",
      "gh-aw.model_routing.degraded": false,
      "gh-aw.model_routing.classifier_aic": 0.04,
      "gh-aw.model_routing.classifier_model": "github-copilot/claude-haiku-5.5",
      "gh-aw.model_routing.classifier_attempts": 2,
      "gh-aw.model_routing.deviated_requests": 1,
    });
    expect(span.attributes.find(attr => attr.key === "gh-aw.model_routing.classifier_aic").value).toEqual({ doubleValue: 0.04 });
    expect(attrs["gh-aw.model_routing.failure_code"]).toBeUndefined();
    expect(attrs["gh-aw.aic"]).toBe(0.125);
    expect(Object.keys(attrs).some(key => /selected_id|ranked_choices|conversation_hash|degraded_reason/i.test(key))).toBe(false);
  });

  it("emits a failure code for non-selected routing outcomes", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);
    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.INPUT_JOB_NAME = "agent";
    process.env.GH_AW_TMP_DIR = nodeFs.mkdtempSync(path.join(os.tmpdir(), "gh-aw-routing-failure-"));
    const infoPath = path.join(process.env.GH_AW_TMP_DIR, "aw_info.json");
    const sessionPath = path.join(process.env.GH_AW_TMP_DIR, "usage/aw_session.jsonl");
    nodeFs.writeFileSync(infoPath, JSON.stringify({ model_routing: { status: "rejected", failure_code: "unsupported_endpoint" } }));
    originalMkdirSync(path.dirname(sessionPath), { recursive: true });
    nodeFs.writeFileSync(
      sessionPath,
      JSON.stringify({
        type: "model_routing.outcome",
        data: { status: "selected", failureCode: "prompt-derived-failure" },
        provenance: { component: "agent", phase: "agent" },
      })
    );

    try {
      await sendJobConclusionSpan("gh-aw.agent.conclusion", { startMs: 1_700_000_000_000 });
    } finally {
      nodeFs.rmSync(process.env.GH_AW_TMP_DIR, { recursive: true, force: true });
    }

    const span = JSON.parse(mockFetch.mock.calls[0][1].body).resourceSpans[0].scopeSpans[0].spans[0];
    const attrs = Object.fromEntries(span.attributes.map(attr => [attr.key, attr.value.stringValue]));
    expect(attrs["gh-aw.model_routing.status"]).toBe("rejected");
    expect(attrs["gh-aw.model_routing.failure_code"]).toBe("unsupported_endpoint");
  });

  it("does not emit routing attributes for a non-routed agent run", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);
    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.INPUT_JOB_NAME = "agent";
    process.env.GH_AW_TMP_DIR = nodeFs.mkdtempSync(path.join(os.tmpdir(), "gh-aw-non-routed-"));
    nodeFs.writeFileSync(path.join(process.env.GH_AW_TMP_DIR, "aw_info.json"), JSON.stringify({ model: "gpt-5.6-luna" }));

    try {
      await sendJobConclusionSpan("gh-aw.agent.conclusion", { startMs: 1_700_000_000_000 });
    } finally {
      nodeFs.rmSync(process.env.GH_AW_TMP_DIR, { recursive: true, force: true });
    }

    const span = JSON.parse(mockFetch.mock.calls[0][1].body).resourceSpans[0].scopeSpans[0].spans[0];
    expect(span.attributes.some(attr => attr.key.startsWith("gh-aw.model_routing."))).toBe(false);
  });

  it("omits routing-only attributes for a non-routed run", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.INPUT_JOB_NAME = "agent";
    process.env.GH_AW_TMP_DIR = nodeFs.mkdtempSync(path.join(os.tmpdir(), "gh-aw-non-routed-otel-"));
    const statSpy = vi.spyOn(fs, "statSync").mockReturnValue(/** @type {Partial<fs.Stats>} */ { mtimeMs: 1_700_000_005_000 });
    nodeFs.writeFileSync(path.join(process.env.GH_AW_TMP_DIR, "aw_info.json"), JSON.stringify({ model: "gpt-5.6-luna", requested_model: "auto", engine_id: "copilot" }));

    try {
      await sendJobConclusionSpan("gh-aw.agent.conclusion", { startMs: 1_700_000_000_000 });
    } finally {
      statSpy.mockRestore();
      nodeFs.rmSync(process.env.GH_AW_TMP_DIR, { recursive: true, force: true });
    }

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const span = body.resourceSpans[0].scopeSpans[0].spans[0];
    const attrs = Object.fromEntries(span.attributes.map(a => [a.key, a.value.stringValue ?? a.value.intValue]));
    expect(Object.keys(attrs).filter(key => key.startsWith("gh-aw.model_routing."))).toEqual([]);
    expect(attrs).not.toHaveProperty("gh-aw.model.requested");
    expect(attrs).not.toHaveProperty("gh-aw.model.effort");
  });

  it("uses routed attribution from downstream job outputs when aw_info.json is absent", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);
    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.GH_AW_PHASE = "safe_outputs";
    process.env.GH_AW_ENGINE_ID = "copilot";
    process.env.GH_AW_ENGINE_MODEL = "gpt-5.6-luna";
    process.env.GH_AW_ENGINE_MODEL_EFFORT = "high";
    process.env.GH_AW_INFO_MODEL = "auto";
    process.env.GH_AW_MODEL_ROUTING_STATUS = "selected";
    process.env.GH_AW_TMP_DIR = nodeFs.mkdtempSync(path.join(os.tmpdir(), "gh-aw-routed-otel-"));

    const statSpy = vi.spyOn(fs, "statSync").mockReturnValue(/** @type {Partial<fs.Stats>} */ { mtimeMs: 1_700_000_005_000 });

    try {
      await sendJobConclusionSpan("gh-aw.safe-outputs.conclusion", { startMs: 1_700_000_000_000 });
    } finally {
      statSpy.mockRestore();
      nodeFs.rmSync(process.env.GH_AW_TMP_DIR, { recursive: true, force: true });
    }

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const span = body.resourceSpans[0].scopeSpans[0].spans[0];
    const attrs = Object.fromEntries(span.attributes.map(a => [a.key, a.value.stringValue ?? a.value.intValue]));
    expect(attrs["gen_ai.request.model"]).toBe("gpt-5.6-luna");
    expect(attrs["gh-aw.model.requested"]).toBe("auto");
    expect(attrs["gh-aw.model.effort"]).toBe("high");
    expect(attrs["gh-aw.model_routing.status"]).toBeUndefined();
    expect(Object.keys(attrs).some(key => key.startsWith("gh-aw.model_routing."))).toBe(false);
  });

  async function emitConclusionWithSession(sessionLines, { spanName = "gh-aw.conclusion.conclusion", jobName = "conclusion" } = {}) {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);
    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.INPUT_JOB_NAME = jobName;
    const tmpDir = nodeFs.mkdtempSync(path.join(os.tmpdir(), "gh-aw-routing-observation-"));
    process.env.GH_AW_TMP_DIR = tmpDir;
    try {
      if (sessionLines !== null) {
        const sessionPath = path.join(tmpDir, "usage/aw_session.jsonl");
        originalMkdirSync(path.dirname(sessionPath), { recursive: true });
        nodeFs.writeFileSync(sessionPath, sessionLines.map(line => (typeof line === "string" ? line : JSON.stringify(line))).join("\n") + (sessionLines.length ? "\n" : ""));
      }
      await sendJobConclusionSpan(spanName, { startMs: 1_700_000_000_000 });
    } finally {
      nodeFs.rmSync(tmpDir, { recursive: true, force: true });
    }
    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const span = body.resourceSpans[0].scopeSpans[0].spans[0];
    return Object.fromEntries(span.attributes.map(a => [a.key, a.value.stringValue ?? a.value.intValue ?? a.value.doubleValue ?? a.value.boolValue]));
  }

  it.each(["success", "failure"])("emits routing observation outcome %s without skip_reason on gh-aw.conclusion.conclusion", async outcome => {
    const attrs = await emitConclusionWithSession([
      { type: "session.format", data: { version: 1 }, provenance: { component: "collector", phase: "conclusion" } },
      { type: "routing.observation", data: { outcome }, provenance: { component: "collector", phase: "conclusion" } },
    ]);
    expect(attrs["gh-aw.model_routing.observation.outcome"]).toBe(outcome);
    expect(attrs).not.toHaveProperty("gh-aw.model_routing.observation.skip_reason");
  });

  it.each(["cancelled", "infrastructure", "rate_limited", "pair_mismatch", "unknown_evidence"])("emits routing observation skip with skip_reason %s on gh-aw.conclusion.conclusion", async reason => {
    const attrs = await emitConclusionWithSession([{ type: "routing.observation", data: { outcome: "skip", reason }, provenance: { component: "collector", phase: "conclusion" } }]);
    expect(attrs["gh-aw.model_routing.observation.outcome"]).toBe("skip");
    expect(attrs["gh-aw.model_routing.observation.skip_reason"]).toBe(reason);
  });

  it("ignores routing.observation events with untrusted provenance", async () => {
    const untrustedCases = [
      { type: "routing.observation", data: { outcome: "success" }, provenance: { component: "agent", phase: "agent" } },
      { type: "routing.observation", data: { outcome: "failure" }, provenance: { component: "engine", phase: "agent" } },
      { type: "routing.observation", data: { outcome: "skip", reason: "pair_mismatch" }, provenance: { component: "collector", phase: "agent" } },
      { type: "routing.observation", data: { outcome: "success" }, provenance: { component: "workflow", phase: "conclusion" } },
      { type: "routing.observation", data: { outcome: "success" } },
    ];
    const attrs = await emitConclusionWithSession(untrustedCases);
    expect(attrs).not.toHaveProperty("gh-aw.model_routing.observation.outcome");
    expect(attrs).not.toHaveProperty("gh-aw.model_routing.observation.skip_reason");

    const preserved = await emitConclusionWithSession([
      { type: "routing.observation", data: { outcome: "failure" }, provenance: { component: "collector", phase: "conclusion" } },
      { type: "routing.observation", data: { outcome: "success" }, provenance: { component: "agent", phase: "agent" } },
    ]);
    expect(preserved["gh-aw.model_routing.observation.outcome"]).toBe("failure");
    expect(preserved).not.toHaveProperty("gh-aw.model_routing.observation.skip_reason");
  });

  it("omits routing observation attributes and never synthesizes skip when session file or verdict is absent", async () => {
    const missingFileAttrs = await emitConclusionWithSession(null);
    expect(missingFileAttrs).not.toHaveProperty("gh-aw.model_routing.observation.outcome");
    expect(missingFileAttrs).not.toHaveProperty("gh-aw.model_routing.observation.skip_reason");

    const emptyFileAttrs = await emitConclusionWithSession([]);
    expect(emptyFileAttrs).not.toHaveProperty("gh-aw.model_routing.observation.outcome");
    expect(emptyFileAttrs).not.toHaveProperty("gh-aw.model_routing.observation.skip_reason");

    const nonRoutedAttrs = await emitConclusionWithSession([{ type: "session.format", data: { version: 1 }, provenance: { component: "collector", phase: "conclusion" } }]);
    expect(nonRoutedAttrs).not.toHaveProperty("gh-aw.model_routing.observation.outcome");
    expect(nonRoutedAttrs).not.toHaveProperty("gh-aw.model_routing.observation.skip_reason");
  });

  it("omits routing observation attributes for malformed verdicts or malformed session files", async () => {
    const invalidPayloads = [{ outcome: "unknown" }, { outcome: "skip" }, { outcome: "skip", reason: "not_in_vocabulary" }, { outcome: "success", reason: "infrastructure" }, { outcome: "failure", reason: "" }];
    for (const data of invalidPayloads) {
      const attrs = await emitConclusionWithSession([{ type: "routing.observation", data, provenance: { component: "collector", phase: "conclusion" } }]);
      expect(attrs).not.toHaveProperty("gh-aw.model_routing.observation.outcome");
      expect(attrs).not.toHaveProperty("gh-aw.model_routing.observation.skip_reason");
    }

    const corruptBefore = await emitConclusionWithSession(["{corrupt json line", { type: "routing.observation", data: { outcome: "skip", reason: "rate_limited" }, provenance: { component: "collector", phase: "conclusion" } }]);
    expect(corruptBefore).not.toHaveProperty("gh-aw.model_routing.observation.outcome");
    expect(corruptBefore).not.toHaveProperty("gh-aw.model_routing.observation.skip_reason");

    const truncatedAfter = await emitConclusionWithSession([{ type: "routing.observation", data: { outcome: "skip", reason: "rate_limited" }, provenance: { component: "collector", phase: "conclusion" } }, '{"type":"session.collection"']);
    expect(truncatedAfter).not.toHaveProperty("gh-aw.model_routing.observation.outcome");
    expect(truncatedAfter).not.toHaveProperty("gh-aw.model_routing.observation.skip_reason");
  });

  it("attaches only the adaptive routing attributes to the agent conclusion span", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);
    const savedCustomAttrs = process.env.GH_AW_OTLP_ATTRIBUTES;
    process.env.GH_AW_OTLP_ATTRIBUTES = JSON.stringify({ "gh-aw.model_routing.adaptive.role": "custom", "test.custom_label": "kept" });
    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.INPUT_JOB_NAME = "agent";
    process.env.GITHUB_RUN_ID = "44156334376";
    process.env.GITHUB_RUN_ATTEMPT = "1";
    process.env.GH_AW_ADAPTIVE_ROUTING_EXPLORE_REASON = "clear";
    const tmpDir = nodeFs.mkdtempSync(path.join(os.tmpdir(), "gh-aw-adaptive-otel-"));
    process.env.GH_AW_TMP_DIR = tmpDir;
    const proxyDir = path.join(tmpDir, "sandbox/firewall/logs/api-proxy-logs");
    originalMkdirSync(proxyDir, { recursive: true });
    nodeFs.writeFileSync(
      path.join(tmpDir, "aw_info.json"),
      JSON.stringify({
        run_id: "44156334376",
        run_attempt: "1",
        engine_id: "copilot",
        model_routing: { status: "selected", provider: "copilot", wire_model: "model-a", effort: "high", selection_source: "fallback", fallback_reason: "no_route" },
      })
    );
    nodeFs.writeFileSync(
      path.join(proxyDir, "model-routing.jsonl"),
      JSON.stringify({
        _schema: "model-routing/v0.29.21",
        stage: "selection",
        selected_provider: "copilot",
        wire_model: "model-a",
        selected_effort: "high",
        selection_source: "fallback",
        fallback_reason: "no_route",
        model_list_attempts: 2,
        model_list_result: "loaded",
      }) + "\n"
    );
    nodeFs.writeFileSync(
      path.join(proxyDir, "adaptive-selection.jsonl"),
      JSON.stringify({
        event: "adaptive_selection",
        v: 2,
        workflow: "triage",
        run: { id: "44156334376", attempt: 1 },
        mode: "live",
        role: "test",
        selected: "github-copilot/model-a@high",
        ordinary: "github-copilot/model-b@high",
        would: null,
        reason: "challenger_hopeful_clears_need",
      }) + "\n"
    );
    const startMs = 1_700_000_000_000;
    const endMs = 1_700_000_005_000;
    const origStatSync = nodeFs.statSync.bind(nodeFs);
    const origReadFileSync = nodeFs.readFileSync.bind(nodeFs);
    const statSpy = vi.spyOn(fs, "statSync").mockImplementation((target, ...rest) => {
      if (target === "/tmp/gh-aw/agent_output.json") return /** @type {any} */ { mtimeMs: endMs };
      return origStatSync(target, ...rest);
    });
    const readSpy = vi.spyOn(fs, "readFileSync").mockImplementation((target, ...rest) => {
      if (target === "/tmp/gh-aw/agent_cli_start_ms.txt") throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      return origReadFileSync(target, ...rest);
    });
    try {
      await sendJobConclusionSpan("gh-aw.agent.conclusion", { startMs });
      process.env.INPUT_JOB_NAME = "conclusion";
      await sendJobConclusionSpan("gh-aw.conclusion.conclusion", { startMs });
    } finally {
      statSpy.mockRestore();
      readSpy.mockRestore();
      process.env.INPUT_JOB_NAME = "agent";
      delete process.env.GH_AW_ADAPTIVE_ROUTING_EXPLORE_REASON;
      if (savedCustomAttrs === undefined) delete process.env.GH_AW_OTLP_ATTRIBUTES;
      else process.env.GH_AW_OTLP_ATTRIBUTES = savedCustomAttrs;
      nodeFs.rmSync(tmpDir, { recursive: true, force: true });
    }

    const spans = mockFetch.mock.calls.flatMap(call => {
      const body = JSON.parse(call[1].body);
      return body.resourceSpans ? [body.resourceSpans[0].scopeSpans[0].spans[0]] : [];
    });
    const agentSpan = spans.find(span => span.name === "gh-aw.agent.agent");
    const conclusionSpan = spans.find(span => span.name === "gh-aw.agent.conclusion");
    const downstreamSpan = spans.find(span => span.name === "gh-aw.conclusion.conclusion");
    expect(spans.map(span => span.name)).toEqual(["gh-aw.agent.agent", "gh-aw.agent.conclusion", "gh-aw.conclusion.conclusion"]);
    const toMap = span => Object.fromEntries(span.attributes.map(a => [a.key, a.value.stringValue ?? a.value.intValue ?? a.value.doubleValue ?? a.value.boolValue]));
    const agentAttrs = toMap(agentSpan);
    const conclusionAttrs = toMap(conclusionSpan);

    expect(conclusionAttrs["gh-aw.model_routing.selection_source"]).toBe("fallback");
    expect(conclusionAttrs["gh-aw.model_routing.fallback_reason"]).toBe("no_route");
    const adaptiveAttrs = attrs => Object.fromEntries(Object.entries(attrs).filter(([key]) => /^gh-aw\.model_routing\.(learning|adaptive)\./.test(key)));
    expect(adaptiveAttrs(conclusionAttrs)).toEqual({
      "gh-aw.model_routing.adaptive.role": "test",
      "gh-aw.model_routing.adaptive.reason": "challenger_hopeful_clears_need",
      "gh-aw.model_routing.adaptive.selection_differs": true,
      "gh-aw.model_routing.adaptive.explore_reason": "clear",
    });
    expect(adaptiveAttrs(agentAttrs)).toEqual({});
    expect(adaptiveAttrs(toMap(downstreamSpan))).toEqual({});
    expect(conclusionSpan.attributes.filter(attr => attr.key === "gh-aw.model_routing.adaptive.role")).toHaveLength(1);
    expect(conclusionAttrs["test.custom_label"]).toBe("kept");
    expect(agentAttrs).not.toHaveProperty("gh-aw.model_routing.selection_source");
    expect(agentAttrs).not.toHaveProperty("gh-aw.model_routing.fallback_reason");
    const modelListAttrs = attrs => Object.fromEntries(Object.entries(attrs).filter(([key]) => key.startsWith("gh-aw.model_routing.model_list_")));
    expect(modelListAttrs(conclusionAttrs)).toEqual({ "gh-aw.model_routing.model_list_attempts": 2, "gh-aw.model_routing.model_list_result": "loaded" });
    expect(modelListAttrs(agentAttrs)).toEqual({});
    expect(modelListAttrs(toMap(downstreamSpan))).toEqual({});

    for (const badLine of ["\u00a0" + JSON.stringify({ type: "session.format", data: { version: 1 }, provenance: { component: "collector", phase: "conclusion" } }), "\u00a0", "42", "{}"]) {
      const attrs = await emitConclusionWithSession([{ type: "routing.observation", data: { outcome: "skip", reason: "rate_limited" }, provenance: { component: "collector", phase: "conclusion" } }, badLine]);
      expect(attrs).not.toHaveProperty("gh-aw.model_routing.observation.outcome");
      expect(attrs).not.toHaveProperty("gh-aw.model_routing.observation.skip_reason");
    }

    const superseded = await emitConclusionWithSession([
      { type: "routing.observation", data: { outcome: "success" }, provenance: { component: "collector", phase: "conclusion" } },
      { type: "routing.observation", data: { outcome: "skip", reason: "infrastructure" }, provenance: { component: "collector", phase: "conclusion" } },
    ]);
    expect(superseded["gh-aw.model_routing.observation.outcome"]).toBe("skip");
    expect(superseded["gh-aw.model_routing.observation.skip_reason"]).toBe("infrastructure");

    const invalidated = await emitConclusionWithSession([
      { type: "routing.observation", data: { outcome: "success" }, provenance: { component: "collector", phase: "conclusion" } },
      { type: "routing.observation", data: { outcome: "invalid" }, provenance: { component: "collector", phase: "conclusion" } },
    ]);
    expect(invalidated).not.toHaveProperty("gh-aw.model_routing.observation.outcome");
    expect(invalidated).not.toHaveProperty("gh-aw.model_routing.observation.skip_reason");
  });

  it("does not emit routing observation attributes on non-conclusion job spans", async () => {
    const sessionLines = [{ type: "routing.observation", data: { outcome: "skip", reason: "pair_mismatch" }, provenance: { component: "collector", phase: "conclusion" } }];
    for (const [spanName, jobName] of [
      ["gh-aw.agent.conclusion", "agent"],
      ["gh-aw.safe_outputs.conclusion", "safe_outputs"],
    ]) {
      const attrs = await emitConclusionWithSession(sessionLines, { spanName, jobName });
      expect(attrs).not.toHaveProperty("gh-aw.model_routing.observation.outcome");
      expect(attrs).not.toHaveProperty("gh-aw.model_routing.observation.skip_reason");
    }
  });

  it("does not duplicate gen_ai.request.model on the agent span", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.INPUT_JOB_NAME = "agent";

    const startMs = 1_700_000_000_000;
    const endMs = 1_700_000_005_000;
    const statSpy = vi.spyOn(fs, "statSync").mockReturnValue(/** @type {Partial<fs.Stats>} */ { mtimeMs: endMs });
    const readFileSpy = vi.spyOn(fs, "readFileSync").mockImplementation(filePath => {
      if (filePath === "/tmp/gh-aw/aw_info.json") {
        return JSON.stringify({ model: "gpt-4o", engine_id: "codex" });
      }
      throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
    });

    await sendJobConclusionSpan("gh-aw.agent.conclusion", { startMs });

    statSpy.mockRestore();
    readFileSpy.mockRestore();

    const agentBody = JSON.parse(mockFetch.mock.calls[0][1].body);
    const agentSpan = agentBody.resourceSpans[0].scopeSpans[0].spans[0];
    const modelKeys = agentSpan.attributes.filter(a => a.key === "gen_ai.request.model");
    // gen_ai.request.model must appear exactly once — no duplicate from a second push
    expect(modelKeys).toHaveLength(1);
    expect(modelKeys[0].value.stringValue).toBe("gpt-4o");
  });

  it("does not duplicate gen_ai.system on the agent span", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.INPUT_JOB_NAME = "agent";

    const startMs = 1_700_000_000_000;
    const endMs = 1_700_000_005_000;
    const statSpy = vi.spyOn(fs, "statSync").mockReturnValue(/** @type {Partial<fs.Stats>} */ { mtimeMs: endMs });
    const readFileSpy = vi.spyOn(fs, "readFileSync").mockImplementation(filePath => {
      if (filePath === "/tmp/gh-aw/aw_info.json") {
        return JSON.stringify({ engine_id: "claude" });
      }
      throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
    });

    await sendJobConclusionSpan("gh-aw.agent.conclusion", { startMs });

    statSpy.mockRestore();
    readFileSpy.mockRestore();

    const agentBody = JSON.parse(mockFetch.mock.calls[0][1].body);
    const agentSpan = agentBody.resourceSpans[0].scopeSpans[0].spans[0];
    const systemKeys = agentSpan.attributes.filter(a => a.key === "gen_ai.system");
    expect(systemKeys).toHaveLength(1);
    expect(systemKeys[0].value.stringValue).toBe("anthropic");
  });

  it("omits gen_ai.request.model, gen_ai.system, gh-aw.engine.id and gen_ai.workflow.name from the agent span when model, engine_id and workflow_name are absent", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.INPUT_JOB_NAME = "agent";

    const startMs = 1_700_000_000_000;
    const endMs = 1_700_000_005_000;
    const statSpy = vi.spyOn(fs, "statSync").mockReturnValue(/** @type {Partial<fs.Stats>} */ { mtimeMs: endMs });
    const readFileSpy = vi.spyOn(fs, "readFileSync").mockImplementation(() => {
      throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
    });

    await sendJobConclusionSpan("gh-aw.agent.conclusion", { startMs });

    statSpy.mockRestore();
    readFileSpy.mockRestore();

    const agentBody = JSON.parse(mockFetch.mock.calls[0][1].body);
    const agentSpan = agentBody.resourceSpans[0].scopeSpans[0].spans[0];
    const attrs = Object.fromEntries(agentSpan.attributes.map(a => [a.key, a.value.stringValue ?? a.value.intValue]));
    // gen_ai.operation.name is always present
    expect(attrs["gen_ai.operation.name"]).toBe("chat");
    const keys = agentSpan.attributes.map(a => a.key);
    expect(keys).not.toContain("gen_ai.request.model");
    expect(keys).not.toContain("gen_ai.system");
    expect(keys).not.toContain("gh-aw.engine.id");
    expect(keys).not.toContain("gen_ai.workflow.name");
  });

  it("uses the raw engine ID as gen_ai.system fallback for unknown engines on the agent span", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.INPUT_JOB_NAME = "agent";

    const startMs = 1_700_000_000_000;
    const endMs = 1_700_000_005_000;
    const statSpy = vi.spyOn(fs, "statSync").mockReturnValue(/** @type {Partial<fs.Stats>} */ { mtimeMs: endMs });
    const readFileSpy = vi.spyOn(fs, "readFileSync").mockImplementation(filePath => {
      if (filePath === "/tmp/gh-aw/aw_info.json") {
        return JSON.stringify({ engine_id: "custom-engine" });
      }
      throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
    });

    await sendJobConclusionSpan("gh-aw.agent.conclusion", { startMs });

    statSpy.mockRestore();
    readFileSpy.mockRestore();

    const agentBody = JSON.parse(mockFetch.mock.calls[0][1].body);
    const agentSpan = agentBody.resourceSpans[0].scopeSpans[0].spans[0];
    const attrs = Object.fromEntries(agentSpan.attributes.map(a => [a.key, a.value.stringValue ?? a.value.intValue]));
    // Unknown engine ID falls back to the raw value for gen_ai.system
    expect(attrs["gen_ai.system"]).toBe("custom-engine");
    expect(attrs["gh-aw.engine.id"]).toBe("custom-engine");
  });

  it.each([
    '{"type":"result","num_turns":999,"stop_reason":"max_tokens","permission_denials":[{},{}],"usage":{"input_tokens":999}}',
    '[\n{"type":"result","num_turns":999,"stop_reason":"max_tokens","permission_denials":[{},{}],"usage":{"input_tokens":999}}\n]',
  ])("reads real Codex telemetry without trusting framed tool payloads: %s", async payload => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);
    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.INPUT_JOB_NAME = "agent";
    const read = vi.spyOn(fs, "readFileSync").mockImplementation(filePath => {
      if (filePath === "/tmp/gh-aw/aw_info.json") return JSON.stringify({ engine_id: "codex" });
      if (filePath === "/tmp/gh-aw/agent-stdio.log")
        return `tool api.fetch({})\napi.fetch(...) success in 2ms:\n${payload}\n{"type":"thread.started","thread_id":"real"}\n{"type":"turn.completed","usage":{"input_tokens":10,"output_tokens":2,"cached_input_tokens":6}}`;
      throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
    });
    try {
      await sendJobConclusionSpan("gh-aw.agent.conclusion", { startMs: 1_700_000_000_000 });
      const body = JSON.parse(mockFetch.mock.calls[0][1].body);
      const attrs = Object.fromEntries(body.resourceSpans[0].scopeSpans[0].spans[0].attributes.map(attribute => [attribute.key, attribute.value.intValue ?? attribute.value.stringValue]));
      expect(attrs["gh-aw.turns"]).toBe(1);
      expect(attrs["gen_ai.usage.input_tokens"]).toBe(10);
      expect(attrs["gen_ai.usage.output_tokens"]).toBe(2);
      expect(attrs["gen_ai.usage.cache_read.input_tokens"]).toBe(6);
      expect(attrs["gh-aw.permission_denied_count"]).toBe(0);
      const reasons = body.resourceSpans[0].scopeSpans[0].spans[0].attributes.find(attribute => attribute.key === "gen_ai.response.finish_reasons");
      expect(reasons.value.arrayValue.values).not.toContainEqual({ stringValue: "max_tokens" });
    } finally {
      read.mockRestore();
    }
  });

  it("preserves genuine Codex compatibility metrics, stop reason and structured permission denials", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);
    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.INPUT_JOB_NAME = "agent";
    const read = vi.spyOn(fs, "readFileSync").mockImplementation(filePath => {
      if (filePath === "/tmp/gh-aw/aw_info.json") return JSON.stringify({ engine_id: "codex" });
      if (filePath === "/tmp/gh-aw/agent-stdio.log") return '{"type":"result","num_turns":3,"stop_reason":"end_turn","permission_denied_count":2,"usage":{"input_tokens":10,"output_tokens":2,"cache_read_input_tokens":6}}\n';
      throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
    });
    try {
      await sendJobConclusionSpan("gh-aw.agent.conclusion", { startMs: 1_700_000_000_000 });
      const body = JSON.parse(mockFetch.mock.calls[0][1].body);
      const attributes = body.resourceSpans[0].scopeSpans[0].spans[0].attributes;
      const attrs = Object.fromEntries(attributes.map(attribute => [attribute.key, attribute.value.intValue ?? attribute.value.stringValue]));
      expect(attrs["gh-aw.turns"]).toBe(3);
      expect(attrs["gen_ai.usage.input_tokens"]).toBe(10);
      expect(attrs["gen_ai.usage.output_tokens"]).toBe(2);
      expect(attrs["gen_ai.usage.cache_read.input_tokens"]).toBe(6);
      expect(attrs["gh-aw.permission_denied_count"]).toBe(2);
      expect(attributes.find(attribute => attribute.key === "gen_ai.response.finish_reasons").value.arrayValue.values).toEqual([{ stringValue: "end_turn" }]);
    } finally {
      read.mockRestore();
    }
  });

  it("includes gen_ai.response.finish_reasons on the agent span when stop_reason is present in agent-stdio.log", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.INPUT_JOB_NAME = "agent";

    const startMs = 1_700_000_000_000;
    const endMs = 1_700_000_005_000;
    const statSpy = vi.spyOn(fs, "statSync").mockReturnValue(/** @type {Partial<fs.Stats>} */ { mtimeMs: endMs });
    const readFileSpy = vi.spyOn(fs, "readFileSync").mockImplementation(filePath => {
      if (filePath === "/tmp/gh-aw/agent-stdio.log") {
        return '{"type":"result","subtype":"success","num_turns":3,"total_cost_usd":0.5,"stop_reason":"end_turn"}\n';
      }
      throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
    });

    await sendJobConclusionSpan("gh-aw.agent.conclusion", { startMs });

    statSpy.mockRestore();
    readFileSpy.mockRestore();

    const agentBody = JSON.parse(mockFetch.mock.calls[0][1].body);
    const agentSpan = agentBody.resourceSpans[0].scopeSpans[0].spans[0];
    expect(agentSpan.name).toBe("gh-aw.agent.agent");
    const finishAttr = agentSpan.attributes.find(a => a.key === "gen_ai.response.finish_reasons");
    expect(finishAttr).toBeDefined();
    expect(finishAttr.value.arrayValue.values).toEqual([{ stringValue: "end_turn" }]);

    const conclusionBody = JSON.parse(mockFetch.mock.calls[1][1].body);
    const conclusionSpan = conclusionBody.resourceSpans[0].scopeSpans[0].spans[0];
    const conclusionFinishAttr = conclusionSpan.attributes.find(a => a.key === "gen_ai.response.finish_reasons");
    expect(conclusionFinishAttr).toBeDefined();
    expect(conclusionFinishAttr.value.arrayValue.values).toEqual([{ stringValue: "end_turn" }]);
  });

  it("includes gen_ai.response.model on agent spans from resolved init model in agent-stdio.log", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.INPUT_JOB_NAME = "agent";

    const startMs = 1_700_000_000_000;
    const endMs = 1_700_000_005_000;
    const statSpy = vi.spyOn(fs, "statSync").mockReturnValue(/** @type {Partial<fs.Stats>} */ { mtimeMs: endMs });
    const readFileSpy = vi.spyOn(fs, "readFileSync").mockImplementation(filePath => {
      if (filePath === "/tmp/gh-aw/aw_info.json") {
        return JSON.stringify({ model: "auto", engine_id: "claude", workflow_name: "otel-advisor" });
      }
      if (filePath === "/tmp/gh-aw/agent-stdio.log") {
        return '[DEBUG] Starting Claude Code CLI\n[{"type":"system","subtype":"init","session_id":"sess-1","model":"claude-sonnet-4-20250514"},{"type":"result","num_turns":3,"total_cost_usd":0.1}]\n';
      }
      throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
    });

    await sendJobConclusionSpan("gh-aw.agent.conclusion", { startMs });

    statSpy.mockRestore();
    readFileSpy.mockRestore();

    const agentBody = JSON.parse(mockFetch.mock.calls[0][1].body);
    const agentSpan = agentBody.resourceSpans[0].scopeSpans[0].spans[0];
    const agentAttrs = Object.fromEntries(agentSpan.attributes.map(a => [a.key, a.value.stringValue ?? a.value.intValue]));
    expect(agentAttrs["gen_ai.request.model"]).toBe("auto");
    expect(agentAttrs["gen_ai.response.model"]).toBe("claude-sonnet-4-20250514");

    const conclusionBody = JSON.parse(mockFetch.mock.calls[1][1].body);
    const conclusionSpan = conclusionBody.resourceSpans[0].scopeSpans[0].spans[0];
    const conclusionAttrs = Object.fromEntries(conclusionSpan.attributes.map(a => [a.key, a.value.stringValue ?? a.value.intValue]));
    expect(conclusionAttrs["gen_ai.response.model"]).toBe("claude-sonnet-4-20250514");
  });

  it("emits gen_ai.response.finish_reasons=[unknown] on the agent span when stop_reason is absent from agent-stdio.log", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.INPUT_JOB_NAME = "agent";

    const startMs = 1_700_000_000_000;
    const endMs = 1_700_000_005_000;
    const statSpy = vi.spyOn(fs, "statSync").mockReturnValue(/** @type {Partial<fs.Stats>} */ { mtimeMs: endMs });
    const readFileSpy = vi.spyOn(fs, "readFileSync").mockImplementation(filePath => {
      if (filePath === "/tmp/gh-aw/agent-stdio.log") {
        return '{"type":"result","num_turns":2,"total_cost_usd":0.25}\n';
      }
      throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
    });

    await sendJobConclusionSpan("gh-aw.agent.conclusion", { startMs });

    statSpy.mockRestore();
    readFileSpy.mockRestore();

    const agentBody = JSON.parse(mockFetch.mock.calls[0][1].body);
    const agentSpan = agentBody.resourceSpans[0].scopeSpans[0].spans[0];
    expect(agentSpan.name).toBe("gh-aw.agent.agent");
    const agentFinishAttr = agentSpan.attributes.find(a => a.key === "gen_ai.response.finish_reasons");
    expect(agentFinishAttr).toBeDefined();
    expect(agentFinishAttr.value.arrayValue.values).toEqual([{ stringValue: "unknown" }]);

    const conclusionBody = JSON.parse(mockFetch.mock.calls[1][1].body);
    const conclusionSpan = conclusionBody.resourceSpans[0].scopeSpans[0].spans[0];
    const conclusionFinishAttr = conclusionSpan.attributes.find(a => a.key === "gen_ai.response.finish_reasons");
    expect(conclusionFinishAttr).toBeDefined();
    expect(conclusionFinishAttr.value.arrayValue.values).toEqual([{ stringValue: "unknown" }]);
  });

  it("includes gen_ai.response.finish_reasons with max_tokens on the agent span when truncated", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.INPUT_JOB_NAME = "agent";

    const startMs = 1_700_000_000_000;
    const endMs = 1_700_000_005_000;
    const statSpy = vi.spyOn(fs, "statSync").mockReturnValue(/** @type {Partial<fs.Stats>} */ { mtimeMs: endMs });
    const readFileSpy = vi.spyOn(fs, "readFileSync").mockImplementation(filePath => {
      if (filePath === "/tmp/gh-aw/agent-stdio.log") {
        return '{"type":"result","subtype":"error","num_turns":10,"total_cost_usd":2.0,"stop_reason":"max_tokens"}\n';
      }
      throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
    });

    await sendJobConclusionSpan("gh-aw.agent.conclusion", { startMs });

    statSpy.mockRestore();
    readFileSpy.mockRestore();

    const agentBody = JSON.parse(mockFetch.mock.calls[0][1].body);
    const agentSpan = agentBody.resourceSpans[0].scopeSpans[0].spans[0];
    expect(agentSpan.name).toBe("gh-aw.agent.agent");
    const finishAttr = agentSpan.attributes.find(a => a.key === "gen_ai.response.finish_reasons");
    expect(finishAttr).toBeDefined();
    expect(finishAttr.value.arrayValue.values).toEqual([{ stringValue: "max_tokens" }]);
  });

  it("emits gen_ai.response.finish_reasons=[timeout] when agent is timed_out and stop_reason is absent", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.INPUT_JOB_NAME = "agent";
    process.env.GH_AW_AGENT_CONCLUSION = "timed_out";

    const startMs = 1_700_000_000_000;
    const statSpy = vi.spyOn(fs, "statSync").mockImplementation(() => {
      throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
    });
    const readFileSpy = vi.spyOn(fs, "readFileSync").mockImplementation(() => {
      throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
    });

    await sendJobConclusionSpan("gh-aw.agent.conclusion", { startMs });

    statSpy.mockRestore();
    readFileSpy.mockRestore();

    // Both agent span and conclusion span should carry finish_reasons=["timeout"]
    const agentBody = JSON.parse(mockFetch.mock.calls[0][1].body);
    const agentSpan = agentBody.resourceSpans[0].scopeSpans[0].spans[0];
    expect(agentSpan.name).toBe("gh-aw.agent.agent");
    const agentFinishAttr = agentSpan.attributes.find(a => a.key === "gen_ai.response.finish_reasons");
    expect(agentFinishAttr).toBeDefined();
    expect(agentFinishAttr.value.arrayValue.values).toEqual([{ stringValue: "timeout" }]);

    const conclusionBody = JSON.parse(mockFetch.mock.calls[1][1].body);
    const conclusionSpan = conclusionBody.resourceSpans[0].scopeSpans[0].spans[0];
    const conclusionFinishAttr = conclusionSpan.attributes.find(a => a.key === "gen_ai.response.finish_reasons");
    expect(conclusionFinishAttr).toBeDefined();
    expect(conclusionFinishAttr.value.arrayValue.values).toEqual([{ stringValue: "timeout" }]);
  });

  it("prefers engine stop_reason over synthetic timeout when stop_reason is present in agent-stdio.log", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.INPUT_JOB_NAME = "agent";
    process.env.GH_AW_AGENT_CONCLUSION = "timed_out";

    const startMs = 1_700_000_000_000;
    const endMs = 1_700_000_005_000;
    const statSpy = vi.spyOn(fs, "statSync").mockReturnValue(/** @type {Partial<fs.Stats>} */ { mtimeMs: endMs });
    const readFileSpy = vi.spyOn(fs, "readFileSync").mockImplementation(filePath => {
      if (filePath === "/tmp/gh-aw/agent-stdio.log") {
        return '{"type":"result","num_turns":5,"stop_reason":"max_tokens"}\n';
      }
      throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
    });

    await sendJobConclusionSpan("gh-aw.agent.conclusion", { startMs });

    statSpy.mockRestore();
    readFileSpy.mockRestore();

    const agentBody = JSON.parse(mockFetch.mock.calls[0][1].body);
    const agentSpan = agentBody.resourceSpans[0].scopeSpans[0].spans[0];
    const agentFinishAttr = agentSpan.attributes.find(a => a.key === "gen_ai.response.finish_reasons");
    expect(agentFinishAttr).toBeDefined();
    // Engine-reported reason wins over the synthetic "timeout" fallback
    expect(agentFinishAttr.value.arrayValue.values).toEqual([{ stringValue: "max_tokens" }]);
  });

  it("includes gen_ai.request.model on the conclusion span when model is set in aw_info.json", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);

    const readFileSpy = vi.spyOn(fs, "readFileSync").mockImplementation(filePath => {
      if (filePath === "/tmp/gh-aw/aw_info.json") {
        return JSON.stringify({ model: "claude-3-5-sonnet-20241022", engine_id: "claude" });
      }
      throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
    });

    await sendJobConclusionSpan("gh-aw.job.conclusion");
    readFileSpy.mockRestore();

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const span = body.resourceSpans[0].scopeSpans[0].spans[0];
    expect(span.name).toBe("gh-aw.job.conclusion");
    const attrs = Object.fromEntries(span.attributes.map(a => [a.key, a.value.stringValue ?? a.value.intValue]));
    expect(attrs["gen_ai.system"]).toBe("anthropic");
    expect(attrs["gen_ai.request.model"]).toBe("claude-3-5-sonnet-20241022");
  });

  it("omits gen_ai.request.model from the conclusion span when model is absent in aw_info.json", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);

    const readFileSpy = vi.spyOn(fs, "readFileSync").mockImplementation(filePath => {
      if (filePath === "/tmp/gh-aw/aw_info.json") {
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      }
      throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
    });

    await sendJobConclusionSpan("gh-aw.job.conclusion");
    readFileSpy.mockRestore();

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const span = body.resourceSpans[0].scopeSpans[0].spans[0];
    expect(span.name).toBe("gh-aw.job.conclusion");
    const keys = span.attributes.map(a => a.key);
    expect(keys).not.toContain("gen_ai.system");
    expect(keys).not.toContain("gen_ai.request.model");
  });

  it("emits gh-aw.detection.conclusion and gh-aw.detection.reason when both are set", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.GH_AW_DETECTION_CONCLUSION = "warning";
    process.env.GH_AW_DETECTION_REASON = "threat_detected";

    await sendJobConclusionSpan("gh-aw.job.conclusion");

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const span = body.resourceSpans[0].scopeSpans[0].spans[0];
    const attrs = Object.fromEntries(span.attributes.map(a => [a.key, a.value.stringValue ?? a.value.intValue]));
    expect(attrs["gh-aw.detection.conclusion"]).toBe("warning");
    expect(attrs["gh-aw.detection.reason"]).toBe("threat_detected");
  });

  it("emits gh-aw.detection.conclusion without gh-aw.detection.reason when reason is absent", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.GH_AW_DETECTION_CONCLUSION = "failure";

    await sendJobConclusionSpan("gh-aw.job.conclusion");

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const span = body.resourceSpans[0].scopeSpans[0].spans[0];
    const keys = span.attributes.map(a => a.key);
    expect(keys).toContain("gh-aw.detection.conclusion");
    expect(keys).not.toContain("gh-aw.detection.reason");
  });

  it("omits gh-aw.detection.conclusion and gh-aw.detection.reason when neither env var is set", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);

    await sendJobConclusionSpan("gh-aw.job.conclusion");

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const span = body.resourceSpans[0].scopeSpans[0].spans[0];
    const keys = span.attributes.map(a => a.key);
    expect(keys).not.toContain("gh-aw.detection.conclusion");
    expect(keys).not.toContain("gh-aw.detection.reason");
  });

  it("emits gh-aw.failure.categories as an array attribute when failure_categories.json exists", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);

    const readFileSpy = vi.spyOn(fs, "readFileSync").mockImplementation(filePath => {
      if (filePath === FAILURE_CATEGORIES_PATH) {
        return JSON.stringify(["agent_failure", "inference_access_error"]);
      }
      throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
    });

    try {
      await sendJobConclusionSpan("gh-aw.job.conclusion");
    } finally {
      readFileSpy.mockRestore();
    }

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const span = body.resourceSpans[0].scopeSpans[0].spans[0];
    const attr = span.attributes.find(a => a.key === "gh-aw.failure.categories");
    expect(attr).toBeDefined();
    expect(attr.value.arrayValue.values.map(v => v.stringValue)).toEqual(["agent_failure", "inference_access_error"]);
  });

  it("omits gh-aw.failure.categories when failure_categories.json does not exist", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    fs.rmSync(FAILURE_CATEGORIES_PATH, { force: true });

    await sendJobConclusionSpan("gh-aw.job.conclusion");

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const span = body.resourceSpans[0].scopeSpans[0].spans[0];
    const keys = span.attributes.map(a => a.key);
    expect(keys).not.toContain("gh-aw.failure.categories");
  });

  it("omits gh-aw.failure.categories when failure_categories.json is an empty array", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);

    const readFileSpy = vi.spyOn(fs, "readFileSync").mockImplementation(filePath => {
      if (filePath === FAILURE_CATEGORIES_PATH) {
        return JSON.stringify([]);
      }
      throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
    });

    try {
      await sendJobConclusionSpan("gh-aw.job.conclusion");
    } finally {
      readFileSpy.mockRestore();
    }

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const span = body.resourceSpans[0].scopeSpans[0].spans[0];
    const keys = span.attributes.map(a => a.key);
    expect(keys).not.toContain("gh-aw.failure.categories");
  });

  it("includes gh-aw.run.attempt attribute from GITHUB_RUN_ATTEMPT env var", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.GITHUB_RUN_ATTEMPT = "3";

    await sendJobConclusionSpan("gh-aw.job.conclusion");

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const span = body.resourceSpans[0].scopeSpans[0].spans[0];
    const attrs = Object.fromEntries(span.attributes.map(a => [a.key, a.value.stringValue]));
    expect(attrs["gh-aw.run.attempt"]).toBe("3");
  });

  it("defaults gh-aw.run.attempt to '1' when neither awInfo nor GITHUB_RUN_ATTEMPT is set", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);

    await sendJobConclusionSpan("gh-aw.job.conclusion");

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const span = body.resourceSpans[0].scopeSpans[0].spans[0];
    const attrs = Object.fromEntries(span.attributes.map(a => [a.key, a.value.stringValue]));
    expect(attrs["gh-aw.run.attempt"]).toBe("1");
  });

  it("reads gh-aw.workflow.name from aw_info.json when present", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.GH_AW_INFO_WORKFLOW_NAME = "env-workflow";
    process.env.GITHUB_WORKFLOW = "github-workflow";

    const readFileSpy = vi.spyOn(fs, "readFileSync").mockImplementation(filePath => {
      if (filePath === "/tmp/gh-aw/aw_info.json") {
        return JSON.stringify({ workflow_name: "aw-info-workflow" });
      }
      throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
    });

    await sendJobConclusionSpan("gh-aw.job.conclusion");
    readFileSpy.mockRestore();

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const span = body.resourceSpans[0].scopeSpans[0].spans[0];
    const attrs = Object.fromEntries(span.attributes.map(a => [a.key, a.value.stringValue]));
    expect(attrs["gh-aw.workflow.name"]).toBe("aw-info-workflow");
  });

  it("falls back to GH_AW_INFO_WORKFLOW_NAME when aw_info.json is absent", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.GH_AW_INFO_WORKFLOW_NAME = "env-workflow";
    process.env.GITHUB_WORKFLOW = "github-workflow";

    const readFileSpy = vi.spyOn(fs, "readFileSync").mockImplementation(filePath => {
      if (filePath === "/tmp/gh-aw/aw_info.json") {
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      }
      throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
    });

    await sendJobConclusionSpan("gh-aw.job.conclusion");
    readFileSpy.mockRestore();

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const span = body.resourceSpans[0].scopeSpans[0].spans[0];
    const attrs = Object.fromEntries(span.attributes.map(a => [a.key, a.value.stringValue]));
    expect(attrs["gh-aw.workflow.name"]).toBe("env-workflow");
  });

  it("falls back to GITHUB_WORKFLOW when aw_info.json and GH_AW_INFO_WORKFLOW_NAME are absent", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.GITHUB_WORKFLOW = "github-workflow";

    await sendJobConclusionSpan("gh-aw.job.conclusion");

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const span = body.resourceSpans[0].scopeSpans[0].spans[0];
    const attrs = Object.fromEntries(span.attributes.map(a => [a.key, a.value.stringValue]));
    expect(attrs["gh-aw.workflow.name"]).toBe("github-workflow");
  });

  it("sets gh-aw.workflow.name to empty string when all sources are absent", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);

    await sendJobConclusionSpan("gh-aw.job.conclusion");

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const span = body.resourceSpans[0].scopeSpans[0].spans[0];
    const attrs = Object.fromEntries(span.attributes.map(a => [a.key, a.value.stringValue]));
    expect(attrs["gh-aw.workflow.name"]).toBe("");
  });

  it("includes gh-aw.aic when GH_AW_AIC is set", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.GH_AW_AIC = "0.125";
    process.env.INPUT_JOB_NAME = "agent";

    await sendJobConclusionSpan("gh-aw.job.conclusion");

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const span = body.resourceSpans[0].scopeSpans[0].spans[0];
    const aicAttr = span.attributes.find(a => a.key === "gh-aw.aic");
    expect(aicAttr).toBeDefined();
    expect(aicAttr.value.doubleValue).toBe(0.125);
  });

  it("emits usage activity attributes on the built-in conclusion span", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);
    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.INPUT_JOB_NAME = "conclusion";

    const readFileSpy = vi.spyOn(fs, "readFileSync").mockImplementation(filePath => {
      if (filePath === "/tmp/gh-aw/usage/activity/summary.json") {
        return JSON.stringify({
          integrity: { total_filtered: 3 },
          firewall: { total_requests: 12, allowed_requests: 10, blocked_requests: 2 },
          gateway: {
            total_calls: 5,
            failed_calls: 1,
            total_input_size: 1000,
            max_input_size: 400,
            total_output_size: 5000,
            max_output_size: 3000,
          },
          working_set: {
            measurement_state: "measured",
            rebuild_factor: 3.9017857142857144,
            cumulative_input_tokens: 874000,
            peak_input_tokens: 224000,
            rebuild_excess_tokens: 650000,
            invocations: 5,
          },
        });
      }
      throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
    });

    await sendJobConclusionSpan("gh-aw.conclusion.conclusion");
    readFileSpy.mockRestore();

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const span = body.resourceSpans[0].scopeSpans[0].spans[0];
    const attrs = Object.fromEntries(span.attributes.map(attribute => [attribute.key, attribute.value]));
    expect(attrs["gh-aw.integrity.filtered_events"].intValue).toBe(3);
    expect(attrs["gh-aw.firewall.requests"].intValue).toBe(12);
    expect(attrs["gh-aw.firewall.allowed_requests"].intValue).toBe(10);
    expect(attrs["gh-aw.firewall.blocked_requests"].intValue).toBe(2);
    expect(attrs["gh-aw.mcp.tool_calls"].intValue).toBe(5);
    expect(attrs["gh-aw.mcp.failed_tool_calls"].intValue).toBe(1);
    expect(attrs["gh-aw.mcp.input_bytes"].intValue).toBe(1000);
    expect(attrs["gh-aw.mcp.max_input_bytes"].intValue).toBe(400);
    expect(attrs["gh-aw.mcp.output_bytes"].intValue).toBe(5000);
    expect(attrs["gh-aw.mcp.max_output_bytes"].intValue).toBe(3000);
    expect(attrs["gh-aw.working_set.measurement_state"].stringValue).toBe("measured");
    expect(attrs["gh-aw.working_set.rebuild_factor"].doubleValue).toBeCloseTo(3.9017857142857144);
    expect(attrs["gh-aw.working_set.cumulative_input_tokens"].intValue).toBe(874000);
    expect(attrs["gh-aw.working_set.peak_input_tokens"].intValue).toBe(224000);
    expect(attrs["gh-aw.working_set.rebuild_excess_tokens"].intValue).toBe(650000);
    expect(attrs["gh-aw.working_set.invocations"].intValue).toBe(5);
  });

  it("emits working-set token counters that exceed Number.MAX_SAFE_INTEGER on high-volume runs", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);
    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.INPUT_JOB_NAME = "conclusion";

    const hugeCumulativeInputTokens = Number.MAX_SAFE_INTEGER + 10_000;
    const readFileSpy = vi.spyOn(fs, "readFileSync").mockImplementation(filePath => {
      if (filePath === "/tmp/gh-aw/usage/activity/summary.json") {
        return JSON.stringify({
          working_set: {
            measurement_state: "measured",
            rebuild_factor: 4.2,
            cumulative_input_tokens: hugeCumulativeInputTokens,
            peak_input_tokens: 224000,
            rebuild_excess_tokens: hugeCumulativeInputTokens - 224000,
            invocations: 50000,
          },
        });
      }
      throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
    });

    await sendJobConclusionSpan("gh-aw.conclusion.conclusion");
    readFileSpy.mockRestore();

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const span = body.resourceSpans[0].scopeSpans[0].spans[0];
    const attrs = Object.fromEntries(span.attributes.map(attribute => [attribute.key, attribute.value]));
    expect(attrs["gh-aw.working_set.cumulative_input_tokens"]).toBeDefined();
    expect(attrs["gh-aw.working_set.cumulative_input_tokens"].doubleValue).toBe(hugeCumulativeInputTokens);
    expect(attrs["gh-aw.working_set.cumulative_input_tokens"].intValue).toBeUndefined();
    expect(attrs["gh-aw.working_set.rebuild_excess_tokens"]).toBeDefined();
    expect(attrs["gh-aw.working_set.invocations"].intValue).toBe(50000);
  });

  it("emits only working-set measurement state when unavailable", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);
    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.INPUT_JOB_NAME = "conclusion";

    const readFileSpy = vi.spyOn(fs, "readFileSync").mockImplementation(filePath => {
      if (filePath === "/tmp/gh-aw/usage/activity/summary.json") {
        return JSON.stringify({
          working_set: {
            measurement_state: "unavailable",
            cumulative_input_tokens: 0,
            peak_input_tokens: 0,
            rebuild_excess_tokens: 0,
            invocations: 0,
          },
        });
      }
      throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
    });

    await sendJobConclusionSpan("gh-aw.conclusion.conclusion");
    readFileSpy.mockRestore();

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const span = body.resourceSpans[0].scopeSpans[0].spans[0];
    const keys = span.attributes.map(attribute => attribute.key);
    expect(keys).toContain("gh-aw.working_set.measurement_state");
    expect(keys).not.toContain("gh-aw.working_set.rebuild_factor");
    expect(keys).not.toContain("gh-aw.working_set.cumulative_input_tokens");
  });

  it("includes gh-aw.aic when INPUT_JOB_NAME is missing but span name is gh-aw.agent.conclusion", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.GH_AW_AIC = "0.125";
    delete process.env.INPUT_JOB_NAME;

    await sendJobConclusionSpan("gh-aw.agent.conclusion");

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const span = body.resourceSpans[0].scopeSpans[0].spans[0];
    const aicAttr = span.attributes.find(a => a.key === "gh-aw.aic");
    expect(aicAttr).toBeDefined();
    expect(aicAttr.value.doubleValue).toBe(0.125);
  });

  it("emits gh-aw.max_ai_credits as a numeric conclusion-span attribute when available", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.GH_AW_MAX_AI_CREDITS = "1000.5";
    useNoRunnerEvidence();

    await sendJobConclusionSpan("gh-aw.job.conclusion");

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const span = body.resourceSpans[0].scopeSpans[0].spans[0];
    const maxAICreditsAttr = span.attributes.find(a => a.key === "gh-aw.max_ai_credits");
    expect(maxAICreditsAttr).toBeDefined();
    expect(maxAICreditsAttr.value.doubleValue).toBe(1000.5);
  });

  it("emits AI credits boolean cap/rate-limit attributes on conclusion spans when detected", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);

    const stdioContent = Buffer.from("CAPIError: 429 Maximum AI credits exceeded (1002.381900 / 1000).", "utf8");
    const stdioLogPath = "/tmp/gh-aw/agent-stdio.log";
    const MOCK_FD = 42;
    const existsSpy = vi.spyOn(fs, "existsSync").mockImplementation(p => p === stdioLogPath);
    const statSpy = vi.spyOn(fs, "statSync").mockImplementation(p => {
      if (p === stdioLogPath) return /** @type {fs.Stats} */ { size: stdioContent.length };
      throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
    });
    const openSpy = vi.spyOn(fs, "openSync").mockImplementation(p => {
      if (p === stdioLogPath) return MOCK_FD;
      throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
    });
    const readSpy = vi.spyOn(fs, "readSync").mockImplementation((_fd, buf) => {
      stdioContent.copy(/** @type {Buffer} */ buf);
      return stdioContent.length;
    });
    const closeSpy = vi.spyOn(fs, "closeSync").mockImplementation(() => {});

    try {
      await sendJobConclusionSpan("gh-aw.job.conclusion");
    } finally {
      existsSpy.mockRestore();
      statSpy.mockRestore();
      openSpy.mockRestore();
      readSpy.mockRestore();
      closeSpy.mockRestore();
    }

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const span = body.resourceSpans[0].scopeSpans[0].spans[0];
    const attrs = Object.fromEntries(span.attributes.map(a => [a.key, a.value.boolValue ?? a.value.doubleValue ?? a.value.intValue ?? a.value.stringValue]));
    expect(attrs["gh-aw.max_ai_credits_exceeded"]).toBe(true);
    expect(attrs["gh-aw.ai_credits_rate_limit_error"]).toBe(true);
  });

  it("does not emit gh-aw.max_ai_credits when max AI credits is missing or invalid", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    useNoRunnerEvidence();

    for (const budget of [undefined, "not-a-number"]) {
      if (budget === undefined) delete process.env.GH_AW_MAX_AI_CREDITS;
      else process.env.GH_AW_MAX_AI_CREDITS = budget;
      mockFetch.mockClear();

      await sendJobConclusionSpan("gh-aw.job.conclusion");

      const body = JSON.parse(mockFetch.mock.calls[0][1].body);
      const span = body.resourceSpans[0].scopeSpans[0].spans[0];
      const keys = span.attributes.map(a => a.key);
      expect(keys).not.toContain("gh-aw.max_ai_credits");
    }
  });

  it("emits dashboard metrics and aliases on the conclusion span", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);
    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.GH_AW_AGENT_CONCLUSION = "timed_out";
    process.env.GH_AW_DETECTION_CONCLUSION = "warning";
    process.env.GH_AW_TRACKER_ID = "copilot-token-optimizer";
    process.env.INPUT_JOB_NAME = "agent";

    const startMs = 1_700_000_000_000;
    const endMs = 1_700_000_120_000;
    const statSpy = vi.spyOn(fs, "statSync").mockReturnValue(/** @type {Partial<fs.Stats>} */ { mtimeMs: endMs });
    const readFileSpy = vi.spyOn(fs, "readFileSync").mockImplementation(filePath => {
      if (filePath === "/tmp/gh-aw/aw_info.json") {
        return JSON.stringify({ context: { item_number: "42" } });
      }
      if (filePath === "/tmp/gh-aw/agent_output.json") {
        return JSON.stringify({ errors: [{ message: "first" }, { message: "second" }] });
      }
      if (filePath === "/tmp/gh-aw/agent-stdio.log") {
        return '[WARN] first warning\nnpm warn second warning\n{"type":"result","num_turns":7,"total_cost_usd":1.75}\n';
      }
      throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
    });

    await sendJobConclusionSpan("gh-aw.agent.conclusion", { startMs });

    statSpy.mockRestore();
    readFileSpy.mockRestore();

    const conclusionBody = JSON.parse(mockFetch.mock.calls[1][1].body);
    const conclusionSpan = conclusionBody.resourceSpans[0].scopeSpans[0].spans[0];
    const attrs = Object.fromEntries(conclusionSpan.attributes.map(a => [a.key, a.value.intValue ?? a.value.doubleValue ?? a.value.stringValue ?? a.value.boolValue]));

    expect(attrs["gh-aw.action_minutes"]).toBeGreaterThan(0);
    expect(attrs["gh-aw.turns"]).toBe(7);
    expect(attrs["gh-aw.error_count"]).toBe(2);
    expect(attrs["gh-aw.warning_count"]).toBe(3);
    expect(attrs["gh-aw.permission_denied_count"]).toBe(0);
    expect(attrs["gh-aw.steering_event_count"]).toBe(0);
    expect(attrs["gh-aw.run.status"]).toBe("timeout");
    expect(attrs["gh-aw.tracker.id"]).toBe("copilot-token-optimizer");
  });

  it("emits gh-aw.permission_denied_count from structured result data in agent-stdio.log", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);
    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.INPUT_JOB_NAME = "agent";

    const startMs = 1_700_000_000_000;
    const endMs = 1_700_000_005_000;
    const statSpy = vi.spyOn(fs, "statSync").mockReturnValue(/** @type {Partial<fs.Stats>} */ { mtimeMs: endMs });
    const readFileSpy = vi.spyOn(fs, "readFileSync").mockImplementation(filePath => {
      if (filePath === "/tmp/gh-aw/agent-stdio.log") {
        return '{"type":"result","num_turns":4,"permission_denials":["cmd1","cmd2","cmd3"]}\n';
      }
      throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
    });

    await sendJobConclusionSpan("gh-aw.agent.conclusion", { startMs });

    statSpy.mockRestore();
    readFileSpy.mockRestore();

    const conclusionBody = JSON.parse(mockFetch.mock.calls[1][1].body);
    const conclusionSpan = conclusionBody.resourceSpans[0].scopeSpans[0].spans[0];
    const attrs = Object.fromEntries(conclusionSpan.attributes.map(a => [a.key, a.value.intValue ?? a.value.doubleValue ?? a.value.stringValue ?? a.value.boolValue]));
    expect(attrs["gh-aw.permission_denied_count"]).toBe(3);
  });

  it("emits gh-aw.permission_denied_count from structured numeric result data in agent-stdio.log", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);
    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.INPUT_JOB_NAME = "agent";

    const startMs = 1_700_000_000_000;
    const endMs = 1_700_000_005_000;
    const statSpy = vi.spyOn(fs, "statSync").mockReturnValue(/** @type {Partial<fs.Stats>} */ { mtimeMs: endMs });
    const readFileSpy = vi.spyOn(fs, "readFileSync").mockImplementation(filePath => {
      if (filePath === "/tmp/gh-aw/agent-stdio.log") {
        return '{"type":"result","num_turns":4,"permission_denied_count":5}\n';
      }
      throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
    });

    await sendJobConclusionSpan("gh-aw.agent.conclusion", { startMs });

    statSpy.mockRestore();
    readFileSpy.mockRestore();

    const conclusionBody = JSON.parse(mockFetch.mock.calls[1][1].body);
    const conclusionSpan = conclusionBody.resourceSpans[0].scopeSpans[0].spans[0];
    const attrs = Object.fromEntries(conclusionSpan.attributes.map(a => [a.key, a.value.intValue ?? a.value.doubleValue ?? a.value.stringValue ?? a.value.boolValue]));
    expect(attrs["gh-aw.permission_denied_count"]).toBe(5);
  });

  it("falls back to text-pattern counting for gh-aw.permission_denied_count when structured fields are absent", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);
    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.INPUT_JOB_NAME = "agent";

    const startMs = 1_700_000_000_000;
    const endMs = 1_700_000_005_000;
    const statSpy = vi.spyOn(fs, "statSync").mockReturnValue(/** @type {Partial<fs.Stats>} */ { mtimeMs: endMs });
    const readFileSpy = vi.spyOn(fs, "readFileSync").mockImplementation(filePath => {
      if (filePath === "/tmp/gh-aw/agent-stdio.log") {
        return ["[ERROR] Permission denied while running tool", "EACCES: permission denied", "EPERM operation not permitted", "permission denied count: 7", "permissions denied counts: 4", '{"type":"result","num_turns":2}'].join("\n");
      }
      throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
    });

    await sendJobConclusionSpan("gh-aw.agent.conclusion", { startMs });

    statSpy.mockRestore();
    readFileSpy.mockRestore();

    const conclusionBody = JSON.parse(mockFetch.mock.calls[1][1].body);
    const conclusionSpan = conclusionBody.resourceSpans[0].scopeSpans[0].spans[0];
    const attrs = Object.fromEntries(conclusionSpan.attributes.map(a => [a.key, a.value.intValue ?? a.value.doubleValue ?? a.value.stringValue ?? a.value.boolValue]));
    expect(attrs["gh-aw.permission_denied_count"]).toBe(3);
  });

  it("emits gh-aw.steering_event_count from api-proxy event logs JSONL", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);
    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.INPUT_JOB_NAME = "agent";

    const startMs = 1_700_000_000_000;
    const endMs = 1_700_000_005_000;
    const eventLogPath = "/tmp/gh-aw/sandbox/firewall/logs/api-proxy-logs/event-logs.jsonl";
    const statSpy = vi.spyOn(fs, "statSync").mockImplementation(filePath => {
      if (filePath === eventLogPath) {
        return /** @type {Partial<fs.Stats>} */ { size: 1024 };
      }
      if (filePath === "/tmp/gh-aw/agent_output.json") {
        return /** @type {Partial<fs.Stats>} */ { mtimeMs: endMs };
      }
      throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
    });
    const readFileSpy = vi.spyOn(fs, "readFileSync").mockImplementation(filePath => {
      if (filePath === eventLogPath) {
        return [
          '{"event":"token_steering","request_id":"r1"}',
          '{"type":"token_steering","request_id":"r2"}',
          '{"event":"steering","request_id":"r3"}',
          '{"event":"TOKEN_STEERING","request_id":"r4"}',
          '{"event":"request","request_id":"r5"}',
          '{"payload":{"event":"token_steering"},"request_id":"r6"}',
          '{"payload":{"type":"model_steering"},"request_id":"r7"}',
          "not-json",
        ].join("\n");
      }
      if (filePath === "/tmp/gh-aw/agent-stdio.log") {
        return '{"type":"result","num_turns":2}\n';
      }
      throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
    });

    await sendJobConclusionSpan("gh-aw.agent.conclusion", { startMs });

    statSpy.mockRestore();
    readFileSpy.mockRestore();

    const conclusionBody = JSON.parse(mockFetch.mock.calls[1][1].body);
    const conclusionSpan = conclusionBody.resourceSpans[0].scopeSpans[0].spans[0];
    const attrs = Object.fromEntries(conclusionSpan.attributes.map(a => [a.key, a.value.intValue ?? a.value.doubleValue ?? a.value.stringValue ?? a.value.boolValue]));
    expect(attrs["gh-aw.steering_event_count"]).toBe(6);
  });

  it("falls back to second api-proxy log path when first is absent", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);
    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.INPUT_JOB_NAME = "agent";

    const startMs = 1_700_000_000_000;
    const endMs = 1_700_000_005_000;
    const fallbackLogPath = "/tmp/gh-aw/sandbox/firewall/logs/api-proxy-logs/events.jsonl";
    const statSpy = vi.spyOn(fs, "statSync").mockImplementation(filePath => {
      if (filePath === fallbackLogPath) {
        return /** @type {Partial<fs.Stats>} */ { size: 512 };
      }
      if (filePath === "/tmp/gh-aw/agent_output.json") {
        return /** @type {Partial<fs.Stats>} */ { mtimeMs: endMs };
      }
      // First api-proxy log path and any other paths are treated as absent.
      throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
    });
    const readFileSpy = vi.spyOn(fs, "readFileSync").mockImplementation(filePath => {
      if (filePath === fallbackLogPath) {
        return '{"event":"token_steering"}\n';
      }
      if (filePath === "/tmp/gh-aw/agent-stdio.log") {
        return '{"type":"result","num_turns":1}\n';
      }
      throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
    });

    await sendJobConclusionSpan("gh-aw.agent.conclusion", { startMs });

    statSpy.mockRestore();
    readFileSpy.mockRestore();

    const conclusionBody = JSON.parse(mockFetch.mock.calls[1][1].body);
    const conclusionSpan = conclusionBody.resourceSpans[0].scopeSpans[0].spans[0];
    const attrs = Object.fromEntries(conclusionSpan.attributes.map(a => [a.key, a.value.intValue ?? a.value.doubleValue ?? a.value.stringValue ?? a.value.boolValue]));
    expect(attrs["gh-aw.steering_event_count"]).toBe(1);
  });

  it("emits gh-aw.otlp.export_errors on the conclusion job span", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);

    const readFileSpy = vi.spyOn(fs, "readFileSync").mockImplementation(filePath => {
      if (filePath === "/tmp/gh-aw/otlp-export-errors.count") {
        return "3";
      }
      throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
    });

    await sendJobConclusionSpan("gh-aw.conclusion.conclusion");
    readFileSpy.mockRestore();

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const span = body.resourceSpans[0].scopeSpans[0].spans[0];
    const attrs = Object.fromEntries(span.attributes.map(a => [a.key, a.value.intValue ?? a.value.stringValue]));
    expect(attrs["gh-aw.otlp.export_errors"]).toBe(3);
  });

  it("emits gh-aw.otlp.export_error_details on the conclusion job span", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    const readFileSpy = vi.spyOn(fs, "readFileSync").mockImplementation(filePath => {
      if (filePath === "/tmp/gh-aw/otlp-export-errors.count") {
        return "2";
      }
      if (filePath === "/tmp/gh-aw/otlp-export-errors.jsonl") {
        return [JSON.stringify({ host: "sentry.example.com:4318", status: 401, reason: "Unauthorized" }), "{not-json", JSON.stringify({ host: "grafana.example.com:4318", status: 503, reason: "Service Unavailable" })].join("\n") + "\n";
      }
      throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
    });

    await sendJobConclusionSpan("gh-aw.conclusion.conclusion");
    readFileSpy.mockRestore();

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const span = body.resourceSpans[0].scopeSpans[0].spans[0];
    const attrs = Object.fromEntries(span.attributes.map(a => [a.key, a.value.intValue ?? a.value.stringValue]));
    expect(attrs["gh-aw.otlp.export_error_details"]).toBe("sentry.example.com:4318 status=401 reason=Unauthorized | grafana.example.com:4318 status=503 reason=Service Unavailable");
  });

  it("summarizes OTLP export error details before they exceed the attribute limit", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    const longReason = "x".repeat(700);

    const readFileSpy = vi.spyOn(fs, "readFileSync").mockImplementation(filePath => {
      if (filePath === "/tmp/gh-aw/otlp-export-errors.count") {
        return "3";
      }
      if (filePath === "/tmp/gh-aw/otlp-export-errors.jsonl") {
        return (
          [
            JSON.stringify({ host: "first.example.com:4318", status: 500, reason: longReason }),
            JSON.stringify({ host: "second.example.com:4318", status: 503, reason: longReason }),
            JSON.stringify({ host: "third.example.com:4318", status: 504, reason: longReason }),
          ].join("\n") + "\n"
        );
      }
      throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
    });

    await sendJobConclusionSpan("gh-aw.conclusion.conclusion");
    readFileSpy.mockRestore();

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const span = body.resourceSpans[0].scopeSpans[0].spans[0];
    const attrs = Object.fromEntries(span.attributes.map(a => [a.key, a.value.intValue ?? a.value.stringValue]));
    expect(attrs["gh-aw.otlp.export_error_details"].length).toBeLessThanOrEqual(1024);
    expect(attrs["gh-aw.otlp.export_error_details"]).toContain("… (+");
    expect(attrs["gh-aw.otlp.export_error_details"]).toContain("first.example.com:4318 status=500 reason=");
  });

  it("emits gh-aw.otlp.export_errors on non-conclusion job spans", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);

    const readFileSpy = vi.spyOn(fs, "readFileSync").mockImplementation(filePath => {
      if (filePath === "/tmp/gh-aw/otlp-export-errors.count") {
        return "2";
      }
      throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
    });

    await sendJobConclusionSpan("gh-aw.agent.conclusion");
    readFileSpy.mockRestore();

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const span = body.resourceSpans[0].scopeSpans[0].spans[0];
    const attrs = Object.fromEntries(span.attributes.map(a => [a.key, a.value.intValue ?? a.value.stringValue]));
    expect(attrs["gh-aw.otlp.export_errors"]).toBe(2);
  });

  it("emits gh-aw.aic from GH_AW_AIC", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.GH_AW_AIC = "0.125";
    process.env.INPUT_JOB_NAME = "agent";

    await sendJobConclusionSpan("gh-aw.job.conclusion");

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const span = body.resourceSpans[0].scopeSpans[0].spans[0];
    const keys = span.attributes.map(a => a.key);
    const attrs = Object.fromEntries(span.attributes.map(a => [a.key, a.value.intValue ?? a.value.doubleValue ?? a.value.stringValue]));
    expect(attrs["gh-aw.aic"]).toBe(0.125);
  });

  it("uses GH_AW_INFO_VERSION as scope version when aw_info.json is absent", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.GH_AW_INFO_VERSION = "v2.0.0";

    await sendJobConclusionSpan("gh-aw.job.conclusion");

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    expect(body.resourceSpans[0].scopeSpans[0].scope.version).toBe("v2.0.0");
  });

  it("falls back to GH_AW_INFO_CLI_VERSION for scope version when agent and workflow versions are absent", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    // GH_AW_INFO_VERSION absent — simulates a custom engine with no default version
    process.env.GH_AW_INFO_CLI_VERSION = "v3.1.0";

    await sendJobConclusionSpan("gh-aw.job.conclusion");

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    expect(body.resourceSpans[0].scopeSpans[0].scope.version).toBe("v3.1.0");
    const resourceAttrs = body.resourceSpans[0].resource.attributes;
    expect(resourceAttrs).toContainEqual({ key: "service.version", value: { stringValue: "v3.1.0" } });
    const spanAttrs = body.resourceSpans[0].scopeSpans[0].spans[0].attributes;
    expect(spanAttrs).toContainEqual({ key: "gh-aw.cli.version", value: { stringValue: "v3.1.0" } });
  });

  it("prefers cli_version from aw_info.json over agent_version for scope version", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.GH_AW_INFO_CLI_VERSION = "v3.1.0";

    const readFileSpy = vi.spyOn(fs, "readFileSync").mockImplementation(filePath => {
      if (filePath === "/tmp/gh-aw/aw_info.json") {
        return JSON.stringify({ cli_version: "v3.2.0", agent_version: "2.1.150" });
      }
      throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
    });

    await sendJobConclusionSpan("gh-aw.job.conclusion");

    readFileSpy.mockRestore();

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    expect(body.resourceSpans[0].scopeSpans[0].scope.version).toBe("v3.2.0");
  });

  it("uses GITHUB_AW_OTEL_TRACE_ID from env as trace ID (1 trace per run)", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.GITHUB_AW_OTEL_TRACE_ID = "f".repeat(32);

    await sendJobConclusionSpan("gh-aw.job.conclusion");

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const span = body.resourceSpans[0].scopeSpans[0].spans[0];
    expect(span.traceId).toBe("f".repeat(32));
  });

  it("uses GITHUB_AW_OTEL_PARENT_SPAN_ID as parentSpanId (1 parent span per job)", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    const parentSpanId = "abcdef1234567890";
    process.env.GITHUB_AW_OTEL_PARENT_SPAN_ID = parentSpanId;

    await sendJobConclusionSpan("gh-aw.job.conclusion");

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const span = body.resourceSpans[0].scopeSpans[0].spans[0];
    expect(span.parentSpanId).toBe(parentSpanId);
  });

  it("omits parentSpanId when GITHUB_AW_OTEL_PARENT_SPAN_ID is absent", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);

    await sendJobConclusionSpan("gh-aw.job.conclusion");

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const span = body.resourceSpans[0].scopeSpans[0].spans[0];
    expect(span.parentSpanId).toBeUndefined();
  });

  it("normalizes uppercase GITHUB_AW_OTEL_TRACE_ID to lowercase", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.GITHUB_AW_OTEL_TRACE_ID = "F".repeat(32); // uppercase — should be normalised

    await sendJobConclusionSpan("gh-aw.job.conclusion");

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const span = body.resourceSpans[0].scopeSpans[0].spans[0];
    expect(span.traceId).toBe("f".repeat(32));
  });

  it("includes github.repository and github.run_id as resource attributes", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.GITHUB_REPOSITORY = "owner/repo";
    process.env.GITHUB_RUN_ID = "987654321";

    await sendJobConclusionSpan("gh-aw.job.conclusion");

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const resourceAttrs = body.resourceSpans[0].resource.attributes;
    expect(resourceAttrs).toContainEqual({ key: "github.repository", value: { stringValue: "owner/repo" } });
    expect(resourceAttrs).toContainEqual({ key: "github.run_id", value: { stringValue: "987654321" } });
  });

  it("includes github.run_attempt as resource attribute from GITHUB_RUN_ATTEMPT", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.GITHUB_RUN_ATTEMPT = "2";

    await sendJobConclusionSpan("gh-aw.job.conclusion");

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const resourceAttrs = body.resourceSpans[0].resource.attributes;
    expect(resourceAttrs).toContainEqual({ key: "github.run_attempt", value: { stringValue: "2" } });
  });

  it("defaults github.run_attempt resource attribute to '1' when GITHUB_RUN_ATTEMPT is not set", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    delete process.env.GITHUB_RUN_ATTEMPT;

    await sendJobConclusionSpan("gh-aw.job.conclusion");

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const resourceAttrs = body.resourceSpans[0].resource.attributes;
    expect(resourceAttrs).toContainEqual({ key: "github.run_attempt", value: { stringValue: "1" } });
  });

  it("includes runner.* and github.actor_id as resource attributes when available", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.GITHUB_ACTOR_ID = "4175913";
    process.env.RUNNER_OS = "Linux";
    process.env.RUNNER_ARCH = "X64";
    process.env.RUNNER_NAME = "GitHub Actions 1187452382";
    process.env.RUNNER_ENVIRONMENT = "github-hosted";

    await sendJobConclusionSpan("gh-aw.job.conclusion");

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const resourceAttrs = body.resourceSpans[0].resource.attributes;
    expect(resourceAttrs).toContainEqual({ key: "github.actor_id", value: { stringValue: "4175913" } });
    expect(resourceAttrs).toContainEqual({ key: "runner.os", value: { stringValue: "Linux" } });
    expect(resourceAttrs).toContainEqual({ key: "runner.arch", value: { stringValue: "X64" } });
    expect(resourceAttrs).toContainEqual({ key: "runner.name", value: { stringValue: "GitHub Actions 1187452382" } });
    expect(resourceAttrs).toContainEqual({ key: "runner.environment", value: { stringValue: "github-hosted" } });
  });

  it("includes github.event_name as resource attribute when GITHUB_EVENT_NAME is set", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.GITHUB_EVENT_NAME = "pull_request";

    await sendJobConclusionSpan("gh-aw.job.conclusion");

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const resourceAttrs = body.resourceSpans[0].resource.attributes;
    expect(resourceAttrs).toContainEqual({ key: "github.event_name", value: { stringValue: "pull_request" } });
  });

  it("omits github.event_name resource attribute when GITHUB_EVENT_NAME is not set", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);

    await sendJobConclusionSpan("gh-aw.job.conclusion");

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const resourceAttrs = body.resourceSpans[0].resource.attributes;
    const resourceKeys = resourceAttrs.map(a => a.key);
    expect(resourceKeys).not.toContain("github.event_name");
  });

  it("includes gh-aw.event_name as span attribute when GITHUB_EVENT_NAME is set", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.GITHUB_EVENT_NAME = "pull_request";

    await sendJobConclusionSpan("gh-aw.job.conclusion");

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const span = body.resourceSpans[0].scopeSpans[0].spans[0];
    expect(span.attributes).toContainEqual({ key: "gh-aw.event_name", value: { stringValue: "pull_request" } });
  });

  it("omits gh-aw.event_name span attribute when GITHUB_EVENT_NAME is not set", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);

    await sendJobConclusionSpan("gh-aw.job.conclusion");

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const span = body.resourceSpans[0].scopeSpans[0].spans[0];
    const keys = span.attributes.map(a => a.key);
    expect(keys).not.toContain("gh-aw.event_name");
  });

  it("includes github.ref as resource attribute when GITHUB_REF is set", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.GITHUB_REF = "refs/heads/main";

    await sendJobConclusionSpan("gh-aw.job.conclusion");

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const resourceAttrs = body.resourceSpans[0].resource.attributes;
    expect(resourceAttrs).toContainEqual({ key: "github.ref", value: { stringValue: "refs/heads/main" } });
  });

  it("includes github.ref_name and github.head_ref as resource attributes when set", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.GITHUB_REF_NAME = "123/merge";
    process.env.GITHUB_HEAD_REF = "feature-branch";

    await sendJobConclusionSpan("gh-aw.job.conclusion");

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const resourceAttrs = body.resourceSpans[0].resource.attributes;
    expect(resourceAttrs).toContainEqual({ key: "github.ref_name", value: { stringValue: "123/merge" } });
    expect(resourceAttrs).toContainEqual({ key: "github.head_ref", value: { stringValue: "feature-branch" } });
  });

  it("omits github.ref resource attribute when GITHUB_REF is not set", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);

    await sendJobConclusionSpan("gh-aw.job.conclusion");

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const resourceAttrs = body.resourceSpans[0].resource.attributes;
    const resourceKeys = resourceAttrs.map(a => a.key);
    expect(resourceKeys).not.toContain("github.ref");
  });

  it("omits github.ref_name and github.head_ref resource attributes when not set", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);

    await sendJobConclusionSpan("gh-aw.job.conclusion");

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const resourceAttrs = body.resourceSpans[0].resource.attributes;
    const resourceKeys = resourceAttrs.map(a => a.key);
    expect(resourceKeys).not.toContain("github.ref_name");
    expect(resourceKeys).not.toContain("github.head_ref");
  });

  it("includes github.sha as resource attribute when GITHUB_SHA is set", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.GITHUB_SHA = "abc1234567890def";

    await sendJobConclusionSpan("gh-aw.job.conclusion");

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const resourceAttrs = body.resourceSpans[0].resource.attributes;
    expect(resourceAttrs).toContainEqual({ key: "github.sha", value: { stringValue: "abc1234567890def" } });
  });

  it("omits github.sha resource attribute when GITHUB_SHA is not set", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);

    await sendJobConclusionSpan("gh-aw.job.conclusion");

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const resourceAttrs = body.resourceSpans[0].resource.attributes;
    const resourceKeys = resourceAttrs.map(a => a.key);
    expect(resourceKeys).not.toContain("github.sha");
  });

  it("includes github.actions.run_url as resource and span attributes when repository and run_id are set", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.GITHUB_REPOSITORY = "owner/repo";
    process.env.GITHUB_RUN_ID = "987654321";
    delete process.env.GITHUB_SERVER_URL;

    await sendJobConclusionSpan("gh-aw.job.conclusion");

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const resourceAttrs = body.resourceSpans[0].resource.attributes;
    const spanAttrs = body.resourceSpans[0].scopeSpans[0].spans[0].attributes;
    expect(resourceAttrs).toContainEqual({
      key: "github.actions.run_url",
      value: { stringValue: "https://github.com/owner/repo/actions/runs/987654321" },
    });
    expect(spanAttrs).toContainEqual({
      key: "github.actions.run_url",
      value: { stringValue: "https://github.com/owner/repo/actions/runs/987654321" },
    });
  });

  it("uses GITHUB_SERVER_URL for github.actions.run_url in sendJobConclusionSpan", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.GITHUB_REPOSITORY = "owner/repo";
    process.env.GITHUB_RUN_ID = "987654321";
    process.env.GITHUB_SERVER_URL = "https://github.example.com";

    await sendJobConclusionSpan("gh-aw.job.conclusion");

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const resourceAttrs = body.resourceSpans[0].resource.attributes;
    const spanAttrs = body.resourceSpans[0].scopeSpans[0].spans[0].attributes;
    expect(resourceAttrs).toContainEqual({
      key: "github.actions.run_url",
      value: { stringValue: "https://github.example.com/owner/repo/actions/runs/987654321" },
    });
    expect(spanAttrs).toContainEqual({
      key: "github.actions.run_url",
      value: { stringValue: "https://github.example.com/owner/repo/actions/runs/987654321" },
    });
  });

  it("omits github.actions.run_url when repository or run_id is missing in sendJobConclusionSpan", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    delete process.env.GITHUB_REPOSITORY;
    delete process.env.GITHUB_RUN_ID;

    await sendJobConclusionSpan("gh-aw.job.conclusion");

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const resourceAttrs = body.resourceSpans[0].resource.attributes;
    const resourceKeys = resourceAttrs.map(a => a.key);
    const spanAttrs = body.resourceSpans[0].scopeSpans[0].spans[0].attributes;
    const spanKeys = spanAttrs.map(a => a.key);
    expect(resourceKeys).not.toContain("github.actions.run_url");
    expect(spanKeys).not.toContain("github.actions.run_url");
  });

  it("includes service.version resource attribute when version is known", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.GH_AW_INFO_VERSION = "v3.0.0";

    await sendJobConclusionSpan("gh-aw.job.conclusion");

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const resourceAttrs = body.resourceSpans[0].resource.attributes;
    expect(resourceAttrs).toContainEqual({ key: "service.version", value: { stringValue: "v3.0.0" } });
  });

  it("falls back to GITHUB_SHA for service.version on conclusion span when no gh-aw version is available", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    // No GH_AW_INFO_VERSION, GH_AW_INFO_CLI_VERSION, or aw_info.json version fields
    process.env.GITHUB_SHA = "deadbeef1234567890abcdef1234567890abcdef";

    const readFileSpy = vi.spyOn(fs, "readFileSync").mockImplementation(() => {
      throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
    });

    await sendJobConclusionSpan("gh-aw.job.conclusion");
    readFileSpy.mockRestore();

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const resourceAttrs = body.resourceSpans[0].resource.attributes;
    expect(resourceAttrs).toContainEqual({ key: "service.version", value: { stringValue: "deadbeef1234567890abcdef1234567890abcdef" } });
    expect(body.resourceSpans[0].scopeSpans[0].scope.version).toBe("deadbeef1234567890abcdef1234567890abcdef");
  });

  describe("agent_output.json error enrichment", () => {
    let readFileSpy;

    beforeEach(() => {
      readFileSpy = vi.spyOn(fs, "readFileSync").mockImplementation(filePath => {
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });
    });

    afterEach(() => {
      readFileSpy.mockRestore();
    });

    it("adds gh-aw.error.count and gh-aw.error.messages attributes when agent_output.json has errors on failure", async () => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
      process.env.GH_AW_AGENT_CONCLUSION = "failure";

      readFileSpy.mockImplementation(filePath => {
        if (filePath === "/tmp/gh-aw/agent_output.json") {
          return JSON.stringify({ errors: [{ message: "Rate limit exceeded" }, { message: "Tool call failed" }] });
        }
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });

      await sendJobConclusionSpan("gh-aw.job.conclusion");

      const body = JSON.parse(mockFetch.mock.calls[0][1].body);
      const span = body.resourceSpans[0].scopeSpans[0].spans[0];
      const attrs = span.attributes;
      const errorCount = attrs.find(a => a.key === "gh-aw.error.count");
      const errorMessages = attrs.find(a => a.key === "gh-aw.error.messages");
      expect(errorCount).toBeDefined();
      expect(errorCount.value.intValue).toBe(2);
      expect(errorMessages).toBeDefined();
      expect(errorMessages.value.stringValue).toBe("Rate limit exceeded | Tool call failed");
    });

    it("adds gh-aw.error attributes when agent_output.json has errors on success", async () => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
      process.env.GH_AW_AGENT_CONCLUSION = "success";

      readFileSpy.mockImplementation(filePath => {
        if (filePath === "/tmp/gh-aw/agent_output.json") {
          return JSON.stringify({ errors: [{ message: "partial failure one" }, { message: "partial failure two" }] });
        }
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });

      await sendJobConclusionSpan("gh-aw.job.conclusion");

      const body = JSON.parse(mockFetch.mock.calls[0][1].body);
      const span = body.resourceSpans[0].scopeSpans[0].spans[0];
      const attrs = span.attributes;
      expect(span.status.code).toBe(1);
      expect(attrs).toContainEqual({ key: "gh-aw.error.count", value: { intValue: 2 } });
      expect(attrs).toContainEqual({ key: "gh-aw.error.messages", value: { stringValue: "partial failure one | partial failure two" } });
      expect(span.events).toHaveLength(2);
      expect(span.events[0].name).toBe("exception");
      expect(span.events[0].attributes).toContainEqual({ key: "exception.type", value: { stringValue: "gh-aw.AgentError" } });
      expect(span.events[0].attributes).toContainEqual({ key: "exception.message", value: { stringValue: "partial failure one" } });
    });

    it("enriches statusMessage with the first error message on failure", async () => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
      process.env.GH_AW_AGENT_CONCLUSION = "failure";

      readFileSpy.mockImplementation(filePath => {
        if (filePath === "/tmp/gh-aw/agent_output.json") {
          return JSON.stringify({ errors: [{ message: "Rate limit exceeded on claude-3-5-sonnet" }] });
        }
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });

      await sendJobConclusionSpan("gh-aw.job.conclusion");

      const body = JSON.parse(mockFetch.mock.calls[0][1].body);
      const span = body.resourceSpans[0].scopeSpans[0].spans[0];
      expect(span.status.message).toBe("agent failure: Rate limit exceeded on claude-3-5-sonnet");
    });

    it("enriches statusMessage with the first error message on timed_out", async () => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
      process.env.GH_AW_AGENT_CONCLUSION = "timed_out";

      readFileSpy.mockImplementation(filePath => {
        if (filePath === "/tmp/gh-aw/agent_output.json") {
          return JSON.stringify({ errors: [{ message: "Execution exceeded 30 minute limit" }] });
        }
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });

      await sendJobConclusionSpan("gh-aw.job.conclusion");

      const body = JSON.parse(mockFetch.mock.calls[0][1].body);
      const span = body.resourceSpans[0].scopeSpans[0].spans[0];
      expect(span.status.message).toBe("agent timed_out: Execution exceeded 30 minute limit");
    });

    it("sets gh-aw.run.status=timeout (not failure) when conclusion is timed_out", async () => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
      process.env.GH_AW_AGENT_CONCLUSION = "timed_out";

      await sendJobConclusionSpan("gh-aw.job.conclusion");

      const body = JSON.parse(mockFetch.mock.calls[0][1].body);
      const span = body.resourceSpans[0].scopeSpans[0].spans[0];
      const attrs = Object.fromEntries(span.attributes.map(a => [a.key, a.value.stringValue ?? a.value.intValue]));
      // Distinct "timeout" value allows queries that separate timeouts from generic failures.
      expect(attrs["gh-aw.run.status"]).toBe("timeout");
      // OTLP status.code must still be ERROR so the span is treated as a failure by backends.
      expect(span.status.code).toBe(2);
      expect(span.status.message).toBe("agent timed_out");
    });

    it("marks cancelled conclusion spans as errors", async () => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
      process.env.GH_AW_AGENT_CONCLUSION = "cancelled";

      await sendJobConclusionSpan("gh-aw.job.conclusion");

      const body = JSON.parse(mockFetch.mock.calls[0][1].body);
      const span = body.resourceSpans[0].scopeSpans[0].spans[0];
      expect(span.status.code).toBe(2);
      expect(span.status.message).toBe("agent cancelled");
    });

    it("caps error messages at 5 entries", async () => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
      process.env.GH_AW_AGENT_CONCLUSION = "failure";

      const manyErrors = [1, 2, 3, 4, 5, 6, 7].map(i => ({ message: `Error ${i}` }));
      readFileSpy.mockImplementation(filePath => {
        if (filePath === "/tmp/gh-aw/agent_output.json") {
          return JSON.stringify({ errors: manyErrors });
        }
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });

      await sendJobConclusionSpan("gh-aw.job.conclusion");

      const body = JSON.parse(mockFetch.mock.calls[0][1].body);
      const span = body.resourceSpans[0].scopeSpans[0].spans[0];
      const errorMessages = span.attributes.find(a => a.key === "gh-aw.error.messages");
      expect(errorMessages).toBeDefined();
      expect(errorMessages.value.stringValue).toBe("Error 1 | Error 2 | Error 3 | Error 4 | Error 5");
      // gh-aw.error.count reflects the full error count (7), not the capped count
      const errorCount = span.attributes.find(a => a.key === "gh-aw.error.count");
      expect(errorCount.value.intValue).toBe(7);
    });

    it("truncates statusMessage to 256 characters", async () => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
      process.env.GH_AW_AGENT_CONCLUSION = "failure";

      const longMessage = "x".repeat(300);
      readFileSpy.mockImplementation(filePath => {
        if (filePath === "/tmp/gh-aw/agent_output.json") {
          return JSON.stringify({ errors: [{ message: longMessage }] });
        }
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });

      await sendJobConclusionSpan("gh-aw.job.conclusion");

      const body = JSON.parse(mockFetch.mock.calls[0][1].body);
      const span = body.resourceSpans[0].scopeSpans[0].spans[0];
      expect(span.status.message.length).toBe(256);
      expect(span.status.message.startsWith("agent failure: ")).toBe(true);
    });

    it("does not add error attributes when agent_output.json has no errors array", async () => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
      process.env.GH_AW_AGENT_CONCLUSION = "failure";

      readFileSpy.mockImplementation(filePath => {
        if (filePath === "/tmp/gh-aw/agent_output.json") {
          return JSON.stringify({ items: [] });
        }
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });

      await sendJobConclusionSpan("gh-aw.job.conclusion");

      const body = JSON.parse(mockFetch.mock.calls[0][1].body);
      const span = body.resourceSpans[0].scopeSpans[0].spans[0];
      const keys = span.attributes.map(a => a.key);
      expect(keys).not.toContain("gh-aw.error.count");
      expect(keys).not.toContain("gh-aw.error.messages");
      expect(span.status.message).toBe("agent failure");
    });

    it("reads agent_output.json and adds output metrics when agent conclusion is success", async () => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
      process.env.GH_AW_AGENT_CONCLUSION = "success";
      readFileSpy.mockImplementation(filePath => {
        if (filePath === "/tmp/gh-aw/agent_output.json") {
          return JSON.stringify({
            items: [{ type: "pull_request" }, { type: "issue" }, { type: "pull_request" }, {}],
          });
        }
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });

      await sendJobConclusionSpan("gh-aw.job.conclusion");

      const agentOutputCalls = readFileSpy.mock.calls.filter(([p]) => p === "/tmp/gh-aw/agent_output.json");
      expect(agentOutputCalls).toHaveLength(1);
      const body = JSON.parse(mockFetch.mock.calls[0][1].body);
      const span = body.resourceSpans[0].scopeSpans[0].spans[0];
      const attrs = span.attributes;
      expect(attrs).toContainEqual({ key: "gh-aw.output.item_count", value: { intValue: 4 } });
      expect(attrs).toContainEqual({ key: "gh-aw.output.item_types", value: { stringValue: "issue,pull_request" } });
    });

    it("does not add error attributes when agent_output.json is absent on failure", async () => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
      process.env.GH_AW_AGENT_CONCLUSION = "failure";

      // readFileSpy already throws ENOENT for all paths (set in beforeEach)

      await sendJobConclusionSpan("gh-aw.job.conclusion");

      const body = JSON.parse(mockFetch.mock.calls[0][1].body);
      const span = body.resourceSpans[0].scopeSpans[0].spans[0];
      const keys = span.attributes.map(a => a.key);
      expect(keys).not.toContain("gh-aw.error.count");
      expect(keys).not.toContain("gh-aw.error.messages");
      expect(span.status.message).toBe("agent failure");
    });

    it("emits one exception span event per error on agent failure", async () => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
      process.env.GH_AW_AGENT_CONCLUSION = "failure";

      readFileSpy.mockImplementation(filePath => {
        if (filePath === "/tmp/gh-aw/agent_output.json") {
          return JSON.stringify({ errors: [{ message: "Rate limit exceeded" }, { message: "Tool call failed" }] });
        }
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });

      await sendJobConclusionSpan("gh-aw.job.conclusion");

      const body = JSON.parse(mockFetch.mock.calls[0][1].body);
      const span = body.resourceSpans[0].scopeSpans[0].spans[0];
      expect(span.events).toHaveLength(2);
      expect(span.events[0].name).toBe("exception");
      expect(span.events[0].attributes).toContainEqual({ key: "exception.type", value: { stringValue: "gh-aw.AgentError" } });
      expect(span.events[0].attributes).toContainEqual({ key: "exception.message", value: { stringValue: "Rate limit exceeded" } });
      expect(span.events[1].name).toBe("exception");
      expect(span.events[1].attributes).toContainEqual({ key: "exception.type", value: { stringValue: "gh-aw.AgentError" } });
      expect(span.events[1].attributes).toContainEqual({ key: "exception.message", value: { stringValue: "Tool call failed" } });
    });

    it("truncates exception.message to 1024 characters", async () => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
      process.env.GH_AW_AGENT_CONCLUSION = "failure";

      const longMessage = "x".repeat(2000);
      readFileSpy.mockImplementation(filePath => {
        if (filePath === "/tmp/gh-aw/agent_output.json") {
          return JSON.stringify({ errors: [{ message: longMessage }] });
        }
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });

      await sendJobConclusionSpan("gh-aw.job.conclusion");

      const body = JSON.parse(mockFetch.mock.calls[0][1].body);
      const span = body.resourceSpans[0].scopeSpans[0].spans[0];
      expect(span.events).toHaveLength(1);
      const msg = span.events[0].attributes.find(a => a.key === "exception.message");
      expect(msg.value.stringValue.length).toBe(1024);
    });

    it("does not emit exception events when agent conclusion is success", async () => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
      process.env.GH_AW_AGENT_CONCLUSION = "success";

      await sendJobConclusionSpan("gh-aw.job.conclusion");

      const body = JSON.parse(mockFetch.mock.calls[0][1].body);
      const span = body.resourceSpans[0].scopeSpans[0].spans[0];
      expect(span.events).toBeUndefined();
    });

    it("emits a synthetic failure exception event when agent_output.json is absent", async () => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
      process.env.GH_AW_AGENT_CONCLUSION = "failure";

      // readFileSpy already throws ENOENT for all paths (set in beforeEach)

      await sendJobConclusionSpan("gh-aw.job.conclusion");

      const body = JSON.parse(mockFetch.mock.calls[0][1].body);
      const span = body.resourceSpans[0].scopeSpans[0].spans[0];
      expect(span.events).toHaveLength(1);
      expect(span.events[0].name).toBe("exception");
      expect(span.events[0].attributes).toContainEqual({ key: "exception.type", value: { stringValue: "gh-aw.AgentFailed" } });
      expect(span.events[0].attributes).toContainEqual({ key: "exception.message", value: { stringValue: "agent failure" } });
    });

    it("emits a synthetic failure exception event when agent_output.json is unreadable", async () => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
      process.env.GH_AW_AGENT_CONCLUSION = "failure";

      readFileSpy.mockImplementation(filePath => {
        if (filePath === "/tmp/gh-aw/agent_output.json") {
          return "{";
        }
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });

      await sendJobConclusionSpan("gh-aw.job.conclusion");

      const body = JSON.parse(mockFetch.mock.calls[0][1].body);
      const span = body.resourceSpans[0].scopeSpans[0].spans[0];
      expect(span.events).toHaveLength(1);
      expect(span.events[0].name).toBe("exception");
      expect(span.events[0].attributes).toContainEqual({ key: "exception.type", value: { stringValue: "gh-aw.AgentFailed" } });
      expect(span.events[0].attributes).toContainEqual({ key: "exception.message", value: { stringValue: "agent failure" } });
    });

    it("emits a synthetic timeout exception event when agent_output.json is absent", async () => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
      process.env.GH_AW_AGENT_CONCLUSION = "timed_out";

      await sendJobConclusionSpan("gh-aw.job.conclusion");

      const body = JSON.parse(mockFetch.mock.calls[0][1].body);
      const span = body.resourceSpans[0].scopeSpans[0].spans[0];
      expect(span.events).toHaveLength(1);
      expect(span.events[0].name).toBe("exception");
      expect(span.events[0].attributes).toContainEqual({ key: "exception.type", value: { stringValue: "gh-aw.AgentTimedOut" } });
      expect(span.events[0].attributes).toContainEqual({ key: "exception.message", value: { stringValue: "agent timed_out" } });
    });

    it("emits a synthetic cancelled exception event when agent_output.json is absent", async () => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
      process.env.GH_AW_AGENT_CONCLUSION = "cancelled";

      await sendJobConclusionSpan("gh-aw.job.conclusion");

      const body = JSON.parse(mockFetch.mock.calls[0][1].body);
      const span = body.resourceSpans[0].scopeSpans[0].spans[0];
      expect(span.events).toHaveLength(1);
      expect(span.events[0].name).toBe("exception");
      expect(span.events[0].attributes).toContainEqual({ key: "exception.type", value: { stringValue: "gh-aw.AgentCancelled" } });
      expect(span.events[0].attributes).toContainEqual({ key: "exception.message", value: { stringValue: "agent cancelled" } });
    });

    it("emits exception events for all errors (not capped at 5 like error messages attribute)", async () => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
      process.env.GH_AW_AGENT_CONCLUSION = "failure";

      const manyErrors = [1, 2, 3, 4, 5, 6, 7].map(i => ({ message: `Error ${i}` }));
      readFileSpy.mockImplementation(filePath => {
        if (filePath === "/tmp/gh-aw/agent_output.json") {
          return JSON.stringify({ errors: manyErrors });
        }
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });

      await sendJobConclusionSpan("gh-aw.job.conclusion");

      const body = JSON.parse(mockFetch.mock.calls[0][1].body);
      const span = body.resourceSpans[0].scopeSpans[0].spans[0];
      expect(span.events).toHaveLength(7);
      for (let i = 0; i < 7; i++) {
        expect(span.events[i].name).toBe("exception");
        expect(span.events[i].attributes).toContainEqual({ key: "exception.type", value: { stringValue: "gh-aw.AgentError" } });
        expect(span.events[i].attributes).toContainEqual({ key: "exception.message", value: { stringValue: `Error ${i + 1}` } });
      }
    });

    it("sets valid timeUnixNano on each exception event", async () => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
      process.env.GH_AW_AGENT_CONCLUSION = "failure";

      readFileSpy.mockImplementation(filePath => {
        if (filePath === "/tmp/gh-aw/agent_output.json") {
          return JSON.stringify({ errors: [{ message: "test error" }] });
        }
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });

      await sendJobConclusionSpan("gh-aw.job.conclusion");

      const body = JSON.parse(mockFetch.mock.calls[0][1].body);
      const span = body.resourceSpans[0].scopeSpans[0].spans[0];
      expect(span.events).toHaveLength(1);
      expect(span.events[0].timeUnixNano).toMatch(/^\d+$/);
    });

    it("extracts exception.type from colon-prefixed error messages", async () => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
      process.env.GH_AW_AGENT_CONCLUSION = "failure";

      readFileSpy.mockImplementation(filePath => {
        if (filePath === "/tmp/gh-aw/agent_output.json") {
          return JSON.stringify({ errors: [{ message: "push_to_pull_request_branch:Cannot push to remote" }] });
        }
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });

      await sendJobConclusionSpan("gh-aw.job.conclusion");

      const body = JSON.parse(mockFetch.mock.calls[0][1].body);
      const span = body.resourceSpans[0].scopeSpans[0].spans[0];
      expect(span.events).toHaveLength(1);
      const typeAttr = span.events[0].attributes.find(a => a.key === "exception.type");
      expect(typeAttr.value.stringValue).toBe("gh-aw.push_to_pull_request_branch");
      const msgAttr = span.events[0].attributes.find(a => a.key === "exception.message");
      expect(msgAttr.value.stringValue).toBe("Cannot push to remote");
    });

    it("normalizes uppercase exception.type prefix to lowercase", async () => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
      process.env.GH_AW_AGENT_CONCLUSION = "failure";

      readFileSpy.mockImplementation(filePath => {
        if (filePath === "/tmp/gh-aw/agent_output.json") {
          return JSON.stringify({ errors: [{ message: "Push_To_PR:Cannot push to remote" }] });
        }
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });

      await sendJobConclusionSpan("gh-aw.job.conclusion");

      const body = JSON.parse(mockFetch.mock.calls[0][1].body);
      const span = body.resourceSpans[0].scopeSpans[0].spans[0];
      const typeAttr = span.events[0].attributes.find(a => a.key === "exception.type");
      expect(typeAttr.value.stringValue).toBe("gh-aw.push_to_pr");
      const msgAttr = span.events[0].attributes.find(a => a.key === "exception.message");
      expect(msgAttr.value.stringValue).toBe("Cannot push to remote");
    });

    it("falls back to gh-aw.AgentError when message has no colon prefix", async () => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
      process.env.GH_AW_AGENT_CONCLUSION = "failure";

      readFileSpy.mockImplementation(filePath => {
        if (filePath === "/tmp/gh-aw/agent_output.json") {
          return JSON.stringify({ errors: [{ message: "Something went wrong" }] });
        }
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });

      await sendJobConclusionSpan("gh-aw.job.conclusion");

      const body = JSON.parse(mockFetch.mock.calls[0][1].body);
      const span = body.resourceSpans[0].scopeSpans[0].spans[0];
      expect(span.events).toHaveLength(1);
      const typeAttr = span.events[0].attributes.find(a => a.key === "exception.type");
      expect(typeAttr.value.stringValue).toBe("gh-aw.AgentError");
      const msgAttr = span.events[0].attributes.find(a => a.key === "exception.message");
      expect(msgAttr.value.stringValue).toBe("Something went wrong");
    });

    it("falls back to gh-aw.AgentError when colon prefix contains invalid characters", async () => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
      process.env.GH_AW_AGENT_CONCLUSION = "failure";

      readFileSpy.mockImplementation(filePath => {
        if (filePath === "/tmp/gh-aw/agent_output.json") {
          return JSON.stringify({ errors: [{ message: "Error with spaces:details here" }] });
        }
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });

      await sendJobConclusionSpan("gh-aw.job.conclusion");

      const body = JSON.parse(mockFetch.mock.calls[0][1].body);
      const span = body.resourceSpans[0].scopeSpans[0].spans[0];
      const typeAttr = span.events[0].attributes.find(a => a.key === "exception.type");
      expect(typeAttr.value.stringValue).toBe("gh-aw.AgentError");
      // Full original message kept when type extraction fails
      const msgAttr = span.events[0].attributes.find(a => a.key === "exception.message");
      expect(msgAttr.value.stringValue).toBe("Error with spaces:details here");
    });

    it("falls back to gh-aw.AgentError when colon prefix exceeds 64 characters", async () => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
      process.env.GH_AW_AGENT_CONCLUSION = "failure";

      const longPrefix = "a".repeat(65);
      readFileSpy.mockImplementation(filePath => {
        if (filePath === "/tmp/gh-aw/agent_output.json") {
          return JSON.stringify({ errors: [{ message: `${longPrefix}:some error` }] });
        }
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });

      await sendJobConclusionSpan("gh-aw.job.conclusion");

      const body = JSON.parse(mockFetch.mock.calls[0][1].body);
      const span = body.resourceSpans[0].scopeSpans[0].spans[0];
      const typeAttr = span.events[0].attributes.find(a => a.key === "exception.type");
      expect(typeAttr.value.stringValue).toBe("gh-aw.AgentError");
    });
  });

  describe("run.status fallback from observable error signals", () => {
    let readFileSpy;

    beforeEach(() => {
      readFileSpy = vi.spyOn(fs, "readFileSync").mockImplementation(() => {
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });
    });

    afterEach(() => {
      readFileSpy.mockRestore();
    });

    it("sets gh-aw.run.status=failure and STATUS_CODE_ERROR when conclusion is absent but outputErrors exist", async () => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
      // GH_AW_AGENT_CONCLUSION intentionally not set (simulates agent job post-step)

      readFileSpy.mockImplementation(filePath => {
        if (filePath === "/tmp/gh-aw/agent_output.json") {
          return JSON.stringify({ errors: [{ message: "push_to_pull_request_branch:push failed" }] });
        }
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });

      await sendJobConclusionSpan("gh-aw.job.conclusion");

      const body = JSON.parse(mockFetch.mock.calls[0][1].body);
      const span = body.resourceSpans[0].scopeSpans[0].spans[0];
      const attrs = Object.fromEntries(span.attributes.map(a => [a.key, a.value.intValue ?? a.value.stringValue ?? a.value.boolValue]));
      expect(attrs["gh-aw.run.status"]).toBe("failure");
      expect(span.status.code).toBe(2);
      expect(span.status.message).toBe("errors detected: push_to_pull_request_branch:push failed");
    });

    it("includes the first error message in statusMessage when conclusion is absent", async () => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);

      readFileSpy.mockImplementation(filePath => {
        if (filePath === "/tmp/gh-aw/agent_output.json") {
          return JSON.stringify({ errors: [{ message: "Rate limit exceeded" }, { message: "second error" }] });
        }
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });

      await sendJobConclusionSpan("gh-aw.job.conclusion");

      const body = JSON.parse(mockFetch.mock.calls[0][1].body);
      const span = body.resourceSpans[0].scopeSpans[0].spans[0];
      expect(span.status.message).toBe("errors detected: Rate limit exceeded");
    });

    it("does not override explicit GH_AW_AGENT_CONCLUSION=success even when outputErrors exist", async () => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
      process.env.GH_AW_AGENT_CONCLUSION = "success";

      readFileSpy.mockImplementation(filePath => {
        if (filePath === "/tmp/gh-aw/agent_output.json") {
          return JSON.stringify({ errors: [{ message: "non-fatal warning error" }] });
        }
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });

      await sendJobConclusionSpan("gh-aw.job.conclusion");

      const body = JSON.parse(mockFetch.mock.calls[0][1].body);
      const span = body.resourceSpans[0].scopeSpans[0].spans[0];
      const attrs = Object.fromEntries(span.attributes.map(a => [a.key, a.value.intValue ?? a.value.stringValue ?? a.value.boolValue]));
      expect(attrs["gh-aw.run.status"]).toBe("success");
      expect(span.status.code).toBe(1);
    });

    it("keeps gh-aw.run.status=success and STATUS_CODE_OK when conclusion is absent and there are no outputErrors", async () => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
      // No GH_AW_AGENT_CONCLUSION and no errors

      readFileSpy.mockImplementation(filePath => {
        if (filePath === "/tmp/gh-aw/agent_output.json") {
          return JSON.stringify({ items: [{ type: "pull_request" }] });
        }
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });

      await sendJobConclusionSpan("gh-aw.job.conclusion");

      const body = JSON.parse(mockFetch.mock.calls[0][1].body);
      const span = body.resourceSpans[0].scopeSpans[0].spans[0];
      const attrs = Object.fromEntries(span.attributes.map(a => [a.key, a.value.intValue ?? a.value.stringValue ?? a.value.boolValue]));
      expect(attrs["gh-aw.run.status"]).toBe("success");
      expect(span.status.code).toBe(1);
    });

    it("sets gh-aw.run.status=failure and STATUS_CODE_ERROR when conclusion is absent, error_count=0, and execution exit code is non-zero", async () => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);

      readFileSpy.mockImplementation(filePath => {
        if (filePath === "/tmp/gh-aw/agent_output.json") {
          return JSON.stringify({ items: [{ type: "pull_request" }] });
        }
        if (filePath === "/tmp/gh-aw/agent_execution_exit_code.txt") {
          return "22";
        }
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });

      await sendJobConclusionSpan("gh-aw.job.conclusion");

      const body = JSON.parse(mockFetch.mock.calls[0][1].body);
      const span = body.resourceSpans[0].scopeSpans[0].spans[0];
      const attrs = Object.fromEntries(span.attributes.map(a => [a.key, a.value.intValue ?? a.value.stringValue ?? a.value.boolValue]));
      expect(attrs["gh-aw.run.status"]).toBe("failure");
      expect(attrs["gh-aw.error_count"]).toBe(0);
      expect(attrs["gh-aw.agent.execution.exit_code"]).toBe(22);
      expect(span.status.code).toBe(2);
      expect(span.status.message).toBe("copilot cli exited with code 22");
    });
  });

  describe("rate-limit enrichment in conclusion span", () => {
    let readFileSpy;

    beforeEach(() => {
      readFileSpy = vi.spyOn(fs, "readFileSync").mockImplementation(() => {
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });
    });

    afterEach(() => {
      readFileSpy.mockRestore();
    });

    it("includes rate-limit attributes when github_rate_limits.jsonl has entries", async () => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);

      const entry = { timestamp: "2026-04-05T09:00:00.000Z", source: "response_headers", operation: "issues.get", resource: "core", limit: 5000, remaining: 4823, used: 177, reset: "2026-04-05T09:30:00.000Z" };
      readFileSpy.mockImplementation(filePath => {
        if (filePath === GITHUB_RATE_LIMITS_JSONL_PATH) {
          return JSON.stringify(entry) + "\n";
        }
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });

      await sendJobConclusionSpan("gh-aw.job.conclusion");

      const body = JSON.parse(mockFetch.mock.calls[0][1].body);
      const span = body.resourceSpans[0].scopeSpans[0].spans[0];
      const attrs = Object.fromEntries(span.attributes.map(a => [a.key, a.value.intValue ?? a.value.stringValue]));
      expect(attrs["gh-aw.github.rate_limit.remaining"]).toBe(4823);
      expect(attrs["gh-aw.github.rate_limit.limit"]).toBe(5000);
      expect(attrs["gh-aw.github.rate_limit.used"]).toBe(177);
      expect(attrs["gh-aw.github.rate_limit.resource"]).toBe("core");
      expect(attrs["gh-aw.github.rate_limit.reset"]).toBe("2026-04-05T09:30:00.000Z");
    });

    it("uses the last entry when the file contains multiple lines", async () => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);

      const first = { resource: "core", limit: 5000, remaining: 4900, used: 100 };
      const last = { resource: "core", limit: 5000, remaining: 4500, used: 500 };
      readFileSpy.mockImplementation(filePath => {
        if (filePath === GITHUB_RATE_LIMITS_JSONL_PATH) {
          return JSON.stringify(first) + "\n" + JSON.stringify(last) + "\n";
        }
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });

      await sendJobConclusionSpan("gh-aw.job.conclusion");

      const body = JSON.parse(mockFetch.mock.calls[0][1].body);
      const span = body.resourceSpans[0].scopeSpans[0].spans[0];
      const attrs = Object.fromEntries(span.attributes.map(a => [a.key, a.value.intValue ?? a.value.stringValue]));
      expect(attrs["gh-aw.github.rate_limit.remaining"]).toBe(4500);
      expect(attrs["gh-aw.github.rate_limit.used"]).toBe(500);
    });

    it("omits rate-limit attributes when github_rate_limits.jsonl is absent", async () => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);

      // readFileSpy already throws ENOENT for all paths

      await sendJobConclusionSpan("gh-aw.job.conclusion");

      const body = JSON.parse(mockFetch.mock.calls[0][1].body);
      const span = body.resourceSpans[0].scopeSpans[0].spans[0];
      const keys = span.attributes.map(a => a.key);
      expect(keys).not.toContain("gh-aw.github.rate_limit.remaining");
      expect(keys).not.toContain("gh-aw.github.rate_limit.limit");
      expect(keys).not.toContain("gh-aw.github.rate_limit.used");
      expect(keys).not.toContain("gh-aw.github.rate_limit.resource");
      expect(keys).not.toContain("gh-aw.github.rate_limit.reset");
    });

    it("omits reset attribute when entry has no reset field", async () => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);

      const entry = { resource: "core", limit: 5000, remaining: 4823, used: 177 };
      readFileSpy.mockImplementation(filePath => {
        if (filePath === GITHUB_RATE_LIMITS_JSONL_PATH) {
          return JSON.stringify(entry) + "\n";
        }
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });

      await sendJobConclusionSpan("gh-aw.job.conclusion");

      const body = JSON.parse(mockFetch.mock.calls[0][1].body);
      const span = body.resourceSpans[0].scopeSpans[0].spans[0];
      const attrs = Object.fromEntries(span.attributes.map(a => [a.key, a.value.intValue ?? a.value.stringValue]));
      expect(attrs["gh-aw.github.rate_limit.remaining"]).toBe(4823);
      expect(Object.keys(attrs)).not.toContain("gh-aw.github.rate_limit.reset");
    });

    it("omits rate-limit attributes when the file contains only invalid JSON", async () => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);

      readFileSpy.mockImplementation(filePath => {
        if (filePath === GITHUB_RATE_LIMITS_JSONL_PATH) {
          return "not valid json\n";
        }
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });

      await sendJobConclusionSpan("gh-aw.job.conclusion");

      const body = JSON.parse(mockFetch.mock.calls[0][1].body);
      const span = body.resourceSpans[0].scopeSpans[0].spans[0];
      const keys = span.attributes.map(a => a.key);
      expect(keys).not.toContain("gh-aw.github.rate_limit.remaining");
    });
  });

  describe("token breakdown enrichment in agent span", () => {
    let readFileSpy;
    let statSpy;

    beforeEach(() => {
      process.env.INPUT_JOB_NAME = "agent";
      const agentEndMs = 1_700_000_005_000;
      statSpy = vi.spyOn(fs, "statSync").mockReturnValue(/** @type {Partial<fs.Stats>} */ { mtimeMs: agentEndMs });
      readFileSpy = vi.spyOn(fs, "readFileSync").mockImplementation(() => {
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });
    });

    afterEach(() => {
      readFileSpy.mockRestore();
      statSpy.mockRestore();
    });

    it.each([
      { exitCodes: [0], conclusion: "success", dedicated: true },
      { exitCodes: [1, 1, 0], conclusion: "success", dedicated: true },
      { exitCodes: [1, 1, 1], conclusion: "failure", dedicated: true },
      { exitCodes: [1, 1, 1], conclusion: "failure", dedicated: false },
    ])("attaches harness telemetry to the token-owning span for $exitCodes (dedicated=$dedicated)", async ({ exitCodes, conclusion, dedicated }) => {
      process.env.GH_AW_AGENT_CONCLUSION = conclusion;
      const telemetry = {
        attempts: exitCodes.length,
        exit_code: exitCodes.at(-1),
        attempt_results: exitCodes.map((exit_code, index) => ({ attempt: index + 1, exit_code, failure_classes: exit_code ? ["rate_limit_error"] : [] })),
      };
      readFileSpy.mockImplementation(filePath => {
        if (filePath === "/tmp/gh-aw/agent/harness_retry.json") return JSON.stringify(telemetry);
        if (filePath === "/tmp/gh-aw/agent_usage.json") return JSON.stringify({ input_tokens: 100, output_tokens: 20 });
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });
      if (!dedicated)
        statSpy.mockImplementation(() => {
          throw new Error("ENOENT");
        });

      await sendJobConclusionSpan("gh-aw.agent.conclusion", dedicated ? { startMs: 1_700_000_000_000 } : {});

      const spans = appendSpy.mock.calls.map(([, content]) => JSON.parse(content.trim()).resourceSpans[0].scopeSpans[0].spans[0]);
      const owners = spans.filter(span => span.attributes.some(attr => attr.key === "gh-aw.harness.attempts"));
      expect(owners).toHaveLength(1);
      const attrs = Object.fromEntries(owners[0].attributes.map(attr => [attr.key, attr.value]));
      expect(attrs["gh-aw.harness.attempts"]).toEqual({ intValue: exitCodes.length });
      expect(attrs["gh-aw.harness.retry_reasons"]).toEqual({ arrayValue: { values: exitCodes.filter(code => code !== 0).map(() => ({ stringValue: "rate_limit_error" })) } });
      expect(attrs["gen_ai.usage.input_tokens"]).toEqual({ intValue: 100 });
      expect(attrs["gen_ai.usage.output_tokens"]).toEqual({ intValue: 20 });
      expect(owners[0].name).toBe(dedicated ? "gh-aw.agent.agent" : "gh-aw.agent.conclusion");
    });

    it("emits retry exhaustion even when no token accounting is available", async () => {
      process.env.INPUT_JOB_NAME = "detection";
      process.env.GH_AW_DETECTION_CONCLUSION = "failure";
      readFileSpy.mockImplementation(filePath => {
        if (filePath === "/tmp/gh-aw/threat-detection/detection_harness_retry.json")
          return JSON.stringify({
            attempts: 2,
            exit_code: 1,
            attempt_results: [
              { attempt: 1, exit_code: 1, failure_classes: ["rate_limit_error"] },
              { attempt: 2, exit_code: 1, failure_classes: ["rate_limit_error"] },
            ],
          });
        // Inherited agent telemetry must not be mistaken for detection's own retries.
        if (filePath === "/tmp/gh-aw/agent/harness_retry.json" || filePath === "/tmp/gh-aw/threat-detection/harness_retry.json") return JSON.stringify({ attempts: 0, attempt_results: [] });
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });
      await sendJobConclusionSpan("gh-aw.detection.conclusion");
      const span = JSON.parse(appendSpy.mock.calls[0][1]).resourceSpans[0].scopeSpans[0].spans[0];
      expect(span.attributes.find(attr => attr.key === "gh-aw.harness.attempts")?.value).toEqual({ intValue: 2 });
      expect(span.attributes.some(attr => attr.key.startsWith("gen_ai.usage."))).toBe(false);
    });

    it.each(["conclusion", "safe_outputs", "detection"])("does not inherit agent retry telemetry in %s", async jobName => {
      process.env.INPUT_JOB_NAME = jobName;
      readFileSpy.mockImplementation(filePath => {
        if (filePath === "/tmp/gh-aw/agent/harness_retry.json")
          return JSON.stringify({
            attempts: 1,
            exit_code: 0,
            attempt_results: [{ attempt: 1, exit_code: 0, failure_classes: [] }],
          });
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });
      await sendJobConclusionSpan(`gh-aw.${jobName}.conclusion`);
      const span = JSON.parse(appendSpy.mock.calls[0][1]).resourceSpans[0].scopeSpans[0].spans[0];
      expect(span.attributes.some(attr => attr.key.startsWith("gh-aw.harness."))).toBe(false);
    });

    it.each([
      null,
      "{invalid",
      '{"attempts":-1,"attempt_results":[]}',
      '{"attempts":1.5,"attempt_results":[]}',
      '{"attempts":"1","attempt_results":[]}',
      '{"attempts":2,"attempt_results":[]}',
      '{"attempts":1,"attempt_results":null}',
      '{"attempts":1,"attempt_results":[{"exit_code":null}]}',
    ])("ignores missing or malformed harness telemetry %s", async content => {
      readFileSpy.mockImplementation(filePath => {
        if (filePath === "/tmp/gh-aw/agent/harness_retry.json" && content !== null) return content;
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });
      await sendJobConclusionSpan("gh-aw.agent.conclusion");
      const span = JSON.parse(appendSpy.mock.calls[0][1]).resourceSpans[0].scopeSpans[0].spans[0];
      expect(span.attributes.some(attr => attr.key.startsWith("gh-aw.harness."))).toBe(false);
    });

    it.each(["agent", "detection"])("exports no arbitrary or oversized retry telemetry for %s", async jobName => {
      process.env.INPUT_JOB_NAME = jobName;
      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);
      const record = {
        attempts: 1,
        exit_code: 1,
        attempt_results: [{ attempt: 1, exit_code: 1, failure_classes: ["rate_limit_error"] }],
      };
      const invalidRecords = [
        { ...record, attempt_results: [{ ...record.attempt_results[0], failure_classes: ["rate_limit_error", "secret_736563726574"] }] },
        { ...record, attempt_results: [{ ...record.attempt_results[0], failure_classes: Array(17).fill("rate_limit_error") }] },
        { ...record, attempts: 102, attempt_results: Array.from({ length: 102 }, (_, index) => ({ ...record.attempt_results[0], attempt: index + 1 })) },
      ];
      for (const telemetry of invalidRecords) {
        appendSpy.mockClear();
        mockFetch.mockClear();
        readFileSpy.mockImplementation(filePath => {
          if (filePath === (jobName === "detection" ? "/tmp/gh-aw/threat-detection/detection_harness_retry.json" : "/tmp/gh-aw/agent/harness_retry.json")) return JSON.stringify(telemetry);
          throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
        });
        await sendJobConclusionSpan(`gh-aw.${jobName}.conclusion`);
        expect(appendSpy).toHaveBeenCalledOnce();
        expect(mockFetch).toHaveBeenCalledOnce();
        const payloads = [...appendSpy.mock.calls.map(([, content]) => JSON.parse(content)), ...mockFetch.mock.calls.map(([, options]) => JSON.parse(options.body))];
        for (const payload of payloads) {
          expect(payload.resourceSpans[0].scopeSpans[0].spans.every(span => span.attributes.every(attr => !attr.key.startsWith("gh-aw.harness.")))).toBe(true);
        }
        expect(JSON.stringify(payloads)).not.toContain("secret_736563726574");
      }
    });

    it("rejects invalid failure-class labels, never arbitrary output", async () => {
      readFileSpy.mockImplementation(filePath => {
        if (filePath === "/tmp/gh-aw/agent/harness_retry.json")
          return JSON.stringify({
            attempts: 1,
            exit_code: 1,
            attempt_results: [{ attempt: 1, exit_code: 1, failure_classes: ["rate_limit_error", "private output\nsecret", 123, null, "x".repeat(100)] }],
          });
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });
      await sendJobConclusionSpan("gh-aw.agent.conclusion");
      const span = JSON.parse(appendSpy.mock.calls[0][1]).resourceSpans[0].scopeSpans[0].spans[0];
      expect(span.attributes.some(attr => attr.key.startsWith("gh-aw.harness."))).toBe(false);
    });

    it("includes all four gen_ai token breakdown attributes on the agent span when agent_usage.json is present", async () => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);

      const usage = { input_tokens: 48200, output_tokens: 1350, cache_read_tokens: 41000, cache_write_tokens: 3100, aic: 9800, ai_credits: 0.125 };
      readFileSpy.mockImplementation(filePath => {
        if (filePath === "/tmp/gh-aw/agent_usage.json") {
          return JSON.stringify(usage);
        }
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });

      await sendJobConclusionSpan("gh-aw.agent.conclusion", { startMs: 1_700_000_000_000 });

      const agentBody = JSON.parse(mockFetch.mock.calls[0][1].body);
      const agentSpan = agentBody.resourceSpans[0].scopeSpans[0].spans[0];
      const attrs = Object.fromEntries(agentSpan.attributes.map(a => [a.key, a.value.intValue ?? a.value.doubleValue ?? a.value.stringValue]));
      expect(attrs["gen_ai.usage.input_tokens"]).toBe(48200);
      expect(attrs["gen_ai.usage.output_tokens"]).toBe(1350);
      expect(attrs["gen_ai.usage.cache_read.input_tokens"]).toBe(41000);
      expect(attrs["gen_ai.usage.cache_creation.input_tokens"]).toBe(3100);
      // total_tokens = input + output (cache tokens excluded per OTel GenAI spec)
      expect(attrs["gen_ai.usage.total_tokens"]).toBe(48200 + 1350);
      expect(attrs["gh-aw.aic"]).toBe(0.125);
    });

    it("normalizes string token counters from agent_usage.json on the agent span", async () => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);

      const usage = { input_tokens: "48200", output_tokens: "1350", cache_read_tokens: "41000", cache_write_tokens: "3100" };
      readFileSpy.mockImplementation(filePath => {
        if (filePath === "/tmp/gh-aw/agent_usage.json") {
          return JSON.stringify(usage);
        }
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });

      await sendJobConclusionSpan("gh-aw.agent.conclusion", { startMs: 1_700_000_000_000 });

      const agentBody = JSON.parse(mockFetch.mock.calls[0][1].body);
      const agentSpan = agentBody.resourceSpans[0].scopeSpans[0].spans[0];
      const attrs = Object.fromEntries(agentSpan.attributes.map(a => [a.key, a.value.intValue ?? a.value.stringValue]));
      expect(attrs["gen_ai.usage.input_tokens"]).toBe(48200);
      expect(attrs["gen_ai.usage.output_tokens"]).toBe(1350);
      expect(attrs["gen_ai.usage.cache_read.input_tokens"]).toBe(41000);
      expect(attrs["gen_ai.usage.cache_creation.input_tokens"]).toBe(3100);
      expect(attrs["gen_ai.usage.total_tokens"]).toBe(48200 + 1350);
    });

    it("omits all gen_ai token breakdown attributes when agent_usage.json is absent", async () => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);

      // readFileSpy already throws ENOENT for all paths

      await sendJobConclusionSpan("gh-aw.agent.conclusion", { startMs: 1_700_000_000_000 });

      const agentBody = JSON.parse(mockFetch.mock.calls[0][1].body);
      const agentSpan = agentBody.resourceSpans[0].scopeSpans[0].spans[0];
      const keys = agentSpan.attributes.map(a => a.key);
      expect(keys).not.toContain("gen_ai.usage.input_tokens");
      expect(keys).not.toContain("gen_ai.usage.output_tokens");
      expect(keys).not.toContain("gen_ai.usage.cache_read.input_tokens");
      expect(keys).not.toContain("gen_ai.usage.cache_creation.input_tokens");
      expect(keys).not.toContain("gen_ai.usage.total_tokens");
    });

    it("preserves zero token attributes alongside positive counts", async () => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);

      const usage = { input_tokens: 1000, output_tokens: 0, cache_read_tokens: 500, cache_write_tokens: 0 };
      readFileSpy.mockImplementation(filePath => {
        if (filePath === "/tmp/gh-aw/agent_usage.json") {
          return JSON.stringify(usage);
        }
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });

      await sendJobConclusionSpan("gh-aw.agent.conclusion", { startMs: 1_700_000_000_000 });

      const agentBody = JSON.parse(mockFetch.mock.calls[0][1].body);
      const agentSpan = agentBody.resourceSpans[0].scopeSpans[0].spans[0];
      const attrs = Object.fromEntries(agentSpan.attributes.map(a => [a.key, a.value.intValue ?? a.value.stringValue]));
      expect(attrs["gen_ai.usage.input_tokens"]).toBe(1000);
      expect(attrs["gen_ai.usage.cache_read.input_tokens"]).toBe(500);
      expect(attrs["gen_ai.usage.total_tokens"]).toBe(1000);
      expect(attrs["gen_ai.usage.output_tokens"]).toBe(0);
      expect(attrs["gen_ai.usage.cache_creation.input_tokens"]).toBe(0);
    });

    describe.each(["file", "runtime result"])("token availability from %s", source => {
      it.each([
        {
          usage: { input_tokens: 0, output_tokens: 0, cache_read_tokens: 0, cache_write_tokens: 0 },
          expected: { input_tokens: 0, output_tokens: 0, "cache_read.input_tokens": 0, "cache_creation.input_tokens": 0, "cache_write.input_tokens": 0, total_tokens: 0 },
        },
        {
          usage: { input_tokens: "0", output_tokens: "20", cache_read_input_tokens: "0", cache_creation_input_tokens: "5" },
          expected: { input_tokens: 0, output_tokens: 20, "cache_read.input_tokens": 0, "cache_creation.input_tokens": 5, "cache_write.input_tokens": 5, total_tokens: 20 },
        },
        { usage: { input_tokens: 100 }, expected: { input_tokens: 100 } },
        { usage: { output_tokens: 0 }, expected: { output_tokens: 0 } },
        { usage: { cache_read_tokens: 0, cache_write_tokens: 4 }, expected: { "cache_read.input_tokens": 0, "cache_creation.input_tokens": 4, "cache_write.input_tokens": 4 } },
        { usage: { input_tokens: null, output_tokens: 0, cache_read_tokens: false, cache_write_tokens: -1 }, expected: { output_tokens: 0 } },
        { usage: { input_tokens: "NaN", output_tokens: "Infinity", cache_read_tokens: "", cache_write_tokens: " " }, expected: {} },
        { usage: { input_tokens: [], output_tokens: {}, cache_read_tokens: true, cache_write_tokens: "-1" }, expected: {} },
        { usage: { input_tokens: 1e308, output_tokens: 1e308 }, expected: { input_tokens: 1e308, output_tokens: 1e308 } },
        { usage: {}, expected: {} },
        { usage: null, expected: {} },
        { usage: [], expected: {} },
        { usage: undefined, expected: {} },
      ])("exports only available counters for $usage", async ({ usage, expected }) => {
        readFileSpy.mockImplementation(filePath => {
          if (source === "file" && filePath === "/tmp/gh-aw/agent_usage.json") return JSON.stringify(usage ?? null);
          if (source === "runtime result" && filePath === "/tmp/gh-aw/agent-stdio.log") return JSON.stringify({ type: "result", usage }) + "\n";
          throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
        });

        await sendJobConclusionSpan("gh-aw.agent.conclusion", { startMs: 1_700_000_000_000 });

        const spans = appendSpy.mock.calls.flatMap(([, content]) => JSON.parse(content).resourceSpans[0].scopeSpans[0].spans);
        const usageAttributes = spans.flatMap(span => span.attributes).filter(attr => attr.key.startsWith("gen_ai.usage."));
        expect(Object.fromEntries(usageAttributes.map(attr => [attr.key.replace("gen_ai.usage.", ""), attr.value.intValue ?? attr.value.doubleValue]))).toEqual(expected);
        expect(usageAttributes).toHaveLength(Object.keys(expected).length);
      });
    });

    it("omits gen_ai token breakdown attributes when agent_usage.json contains invalid JSON", async () => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);

      readFileSpy.mockImplementation(filePath => {
        if (filePath === "/tmp/gh-aw/agent_usage.json") {
          return "not valid json";
        }
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });

      await sendJobConclusionSpan("gh-aw.agent.conclusion", { startMs: 1_700_000_000_000 });

      const agentBody = JSON.parse(mockFetch.mock.calls[0][1].body);
      const agentSpan = agentBody.resourceSpans[0].scopeSpans[0].spans[0];
      const keys = agentSpan.attributes.map(a => a.key);
      expect(keys).not.toContain("gen_ai.usage.input_tokens");
      expect(keys).not.toContain("gen_ai.usage.output_tokens");
      expect(keys).not.toContain("gen_ai.usage.cache_read.input_tokens");
      expect(keys).not.toContain("gen_ai.usage.cache_creation.input_tokens");
    });

    // Explicit zero must remain distinguishable from missing cost data.
    it("emits gh-aw.aic as a numeric zero and co-locates it with gh-aw.workflow.name on the agent span when ai_credits is 0", async () => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);

      // Preserve an explicit zero reported by the usage source.
      const usage = { input_tokens: 5000, output_tokens: 200, cache_read_tokens: 100, cache_write_tokens: 50, ai_credits: 0 };
      readFileSpy.mockImplementation(filePath => {
        if (filePath === "/tmp/gh-aw/agent_usage.json") {
          return JSON.stringify(usage);
        }
        if (filePath === "/tmp/gh-aw/aw_info.json") {
          return JSON.stringify({ workflow_name: "my-workflow" });
        }
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });

      await sendJobConclusionSpan("gh-aw.agent.conclusion", { startMs: 1_700_000_000_000 });

      const agentBody = JSON.parse(mockFetch.mock.calls[0][1].body);
      const agentSpan = agentBody.resourceSpans[0].scopeSpans[0].spans[0];
      const attrs = Object.fromEntries(agentSpan.attributes.map(a => [a.key, a.value.intValue ?? a.value.doubleValue ?? a.value.stringValue ?? a.value.boolValue]));
      // gh-aw.aic must be present as a numeric 0 — not absent — so EAP indexes it as number.
      expect(attrs["gh-aw.aic"]).toBe(0);
      expect(typeof attrs["gh-aw.aic"]).toBe("number");
      // gh-aw.workflow.name must appear on the same span for per-workflow rollups.
      expect(attrs["gh-aw.workflow.name"]).toBe("my-workflow");
    });

    it("prefers engine-reported ai_credits from agent-stdio.log over a zero from agent_usage.json", async () => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);

      // Firewall proxy reports ai_credits: 0, but the engine result event carries 0.42.
      const fileUsage = { input_tokens: 5000, output_tokens: 200, ai_credits: 0 };
      readFileSpy.mockImplementation(filePath => {
        if (filePath === "/tmp/gh-aw/agent_usage.json") {
          return JSON.stringify(fileUsage);
        }
        if (filePath === "/tmp/gh-aw/agent-stdio.log") {
          return '{"type":"result","num_turns":3,"usage":{"input_tokens":5000,"output_tokens":200,"ai_credits":0.42}}\n';
        }
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });

      await sendJobConclusionSpan("gh-aw.agent.conclusion", { startMs: 1_700_000_000_000 });

      const agentBody = JSON.parse(mockFetch.mock.calls[0][1].body);
      const agentSpan = agentBody.resourceSpans[0].scopeSpans[0].spans[0];
      const attrs = Object.fromEntries(agentSpan.attributes.map(a => [a.key, a.value.intValue ?? a.value.doubleValue ?? a.value.stringValue ?? a.value.boolValue]));
      // Engine-reported 0.42 must win over the file's 0.
      expect(attrs["gh-aw.aic"]).toBe(0.42);
    });

    it.each([undefined, "not valid json", {}, { input_tokens: 100 }, { ai_credits: -1 }, { ai_credits: "unknown" }])("omits gh-aw.aic when usage has no valid cost: %j", async usage => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);

      readFileSpy.mockImplementation(filePath => {
        if (filePath === "/tmp/gh-aw/agent_usage.json" && usage !== undefined) {
          return typeof usage === "string" ? usage : JSON.stringify(usage);
        }
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });

      await sendJobConclusionSpan("gh-aw.agent.conclusion", { startMs: 1_700_000_000_000 });

      const agentBody = JSON.parse(mockFetch.mock.calls[0][1].body);
      const agentSpan = agentBody.resourceSpans[0].scopeSpans[0].spans[0];
      const aicAttr = agentSpan.attributes.find(a => a.key === "gh-aw.aic");
      expect(aicAttr).toBeUndefined();
      const conclusionBody = JSON.parse(mockFetch.mock.calls[1][1].body);
      expect(conclusionBody.resourceSpans[0].scopeSpans[0].spans[0].attributes.some(a => a.key === "gh-aw.aic")).toBe(false);
    });

    it("preserves an explicit zero from GH_AW_AIC when usage files are absent", async () => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);
      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
      process.env.GH_AW_AIC = "0";

      await sendJobConclusionSpan("gh-aw.agent.conclusion", { startMs: 1_700_000_000_000 });

      const body = JSON.parse(mockFetch.mock.calls[0][1].body);
      expect(body.resourceSpans[0].scopeSpans[0].spans[0].attributes).toContainEqual({ key: "gh-aw.aic", value: { doubleValue: 0 } });
    });
  });

  describe("token breakdown enrichment in conclusion span", () => {
    let readFileSpy;
    let statSpy;

    beforeEach(() => {
      process.env.INPUT_JOB_NAME = "agent";
      const agentEndMs = 1_700_000_005_000;
      statSpy = vi.spyOn(fs, "statSync").mockReturnValue(/** @type {Partial<fs.Stats>} */ { mtimeMs: agentEndMs });
      readFileSpy = vi.spyOn(fs, "readFileSync").mockImplementation(() => {
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });
    });

    afterEach(() => {
      readFileSpy.mockRestore();
      statSpy.mockRestore();
      delete process.env.GH_AW_AGENT_CONCLUSION;
    });

    it("omits all gen_ai token breakdown attributes from the conclusion span when agent sub-span is emitted", async () => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);

      const usage = { input_tokens: 48200, output_tokens: 1350, cache_read_tokens: 41000, cache_write_tokens: 3100, aic: 9800 };
      readFileSpy.mockImplementation(filePath => {
        if (filePath === "/tmp/gh-aw/agent_usage.json") {
          return JSON.stringify(usage);
        }
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });

      await sendJobConclusionSpan("gh-aw.agent.conclusion", { startMs: 1_700_000_000_000 });

      // mockFetch.mock.calls[0] is the agent span, [1] is the conclusion span
      const conclusionBody = JSON.parse(mockFetch.mock.calls[1][1].body);
      const conclusionSpan = conclusionBody.resourceSpans[0].scopeSpans[0].spans[0];
      const keys = conclusionSpan.attributes.map(a => a.key);
      expect(keys).not.toContain("gen_ai.usage.input_tokens");
      expect(keys).not.toContain("gen_ai.usage.output_tokens");
      expect(keys).not.toContain("gen_ai.usage.cache_read.input_tokens");
      expect(keys).not.toContain("gen_ai.usage.cache_creation.input_tokens");
    });

    it.each([
      { job: "agent", dedicated: true, owner: "gh-aw.agent.agent" },
      { job: "agent", dedicated: false, owner: "gh-aw.agent.conclusion" },
      { job: "copilot", dedicated: false, owner: "gh-aw.copilot.conclusion" },
      { job: "detection", dedicated: false, owner: "gh-aw.detection.conclusion" },
      { job: "detection", dedicated: false, skipped: true, owner: undefined },
      { job: "conclusion", dedicated: false, owner: undefined },
      { job: "safe_outputs", dedicated: false, owner: undefined },
      { job: "", dedicated: false, owner: undefined },
    ])("keeps measured zero accounting exclusive to $owner (job=$job, skipped=$skipped)", async ({ job, dedicated, skipped, owner }) => {
      process.env.INPUT_JOB_NAME = job;
      process.env.GH_AW_INFO_ENGINE_ID = "copilot";
      process.env.GH_AW_DETECTION_CONCLUSION = skipped ? "skipped" : "success";
      if (!dedicated) {
        statSpy.mockImplementation(() => {
          throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
        });
      }
      const usage = { input_tokens: 0, output_tokens: 0, cache_read_tokens: 0, cache_write_tokens: 0 };
      readFileSpy.mockImplementation(filePath => {
        if (filePath === "/tmp/gh-aw/threat-detection/detection_usage.json") return JSON.stringify(usage);
        if (filePath === "/tmp/gh-aw/agent_usage.json") return JSON.stringify(job === "detection" ? { input_tokens: 100, output_tokens: 50 } : usage);
        if (filePath === "/tmp/gh-aw/agent-stdio.log") return '{"type":"result","usage":{"input_tokens":100,"output_tokens":50}}\n';
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });

      await sendJobConclusionSpan(`gh-aw.${job || "job"}.conclusion`, dedicated ? { startMs: 1_700_000_000_000 } : {});

      const spans = appendSpy.mock.calls.flatMap(([, content]) => JSON.parse(content).resourceSpans[0].scopeSpans[0].spans);
      const owners = spans.filter(span => span.attributes.some(attr => attr.key.startsWith("gen_ai.usage.")));
      expect(owners.map(span => span.name)).toEqual(owner ? [owner] : []);
      if (owner) {
        const attrs = owners[0].attributes.filter(attr => attr.key.startsWith("gen_ai.usage."));
        expect(attrs).toHaveLength(6);
        expect(attrs.every(attr => attr.value.intValue === 0)).toBe(true);
      }
    });

    it("includes gen_ai token breakdown on agent conclusion span when no agent sub-span is emitted", async () => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      // Keep INPUT_JOB_NAME=agent but prevent dedicated agent sub-span by
      // making agent_output.json absent and not setting startMs so
      // hasDedicatedAgentSpan is false.
      process.env.INPUT_JOB_NAME = "agent";
      statSpy.mockImplementation(() => {
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });
      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);

      const usage = { input_tokens: 5000, output_tokens: 200, cache_read_tokens: 100, cache_write_tokens: 50, aic: 500, ai_credits: 0.125 };
      readFileSpy.mockImplementation(filePath => {
        if (filePath === "/tmp/gh-aw/agent_usage.json") {
          return JSON.stringify(usage);
        }
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });

      await sendJobConclusionSpan("gh-aw.agent.conclusion");

      // Only one fetch call: the conclusion span (no agent sub-span)
      const body = JSON.parse(mockFetch.mock.calls[0][1].body);
      const span = body.resourceSpans[0].scopeSpans[0].spans[0];
      const attrs = Object.fromEntries(span.attributes.map(a => [a.key, a.value.intValue ?? a.value.stringValue]));
      expect(attrs["gen_ai.usage.input_tokens"]).toBe(5000);
      expect(attrs["gen_ai.usage.output_tokens"]).toBe(200);
      expect(attrs["gen_ai.usage.cache_read.input_tokens"]).toBe(100);
      expect(attrs["gen_ai.usage.cache_creation.input_tokens"]).toBe(50);
      // total_tokens also falls through to the conclusion span
      expect(attrs["gen_ai.usage.total_tokens"]).toBe(5000 + 200);
    });

    it("omits gen_ai token breakdown from non-agent job conclusion span even when agent_usage.json is present", async () => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      // Simulate a downstream job (e.g. conclusion, detection, safe_outputs) that
      // has agent_usage.json on disk via artifact download but should NOT emit tokens.
      // Compiled workflows also propagate GH_AW_DEPRECATED_COST and GH_AW_AIC from
      // needs.agent.outputs.* — set them here to guard against unconditional env reads.
      process.env.INPUT_JOB_NAME = "conclusion";
      process.env.GH_AW_DEPRECATED_COST = "500";
      process.env.GH_AW_AIC = "0.05";
      statSpy.mockImplementation(() => {
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });
      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);

      const usage = { input_tokens: 5000, output_tokens: 200, cache_read_tokens: 100, cache_write_tokens: 50, aic: 500 };
      readFileSpy.mockImplementation(filePath => {
        if (filePath === "/tmp/gh-aw/agent_usage.json") {
          return JSON.stringify(usage);
        }
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });

      await sendJobConclusionSpan("gh-aw.conclusion.conclusion");

      const body = JSON.parse(mockFetch.mock.calls[0][1].body);
      const span = body.resourceSpans[0].scopeSpans[0].spans[0];
      const keys = span.attributes.map(a => a.key);
      expect(keys).not.toContain("gen_ai.usage.input_tokens");
      expect(keys).not.toContain("gen_ai.usage.output_tokens");
      expect(keys).not.toContain("gen_ai.usage.cache_read.input_tokens");
      expect(keys).not.toContain("gen_ai.usage.cache_creation.input_tokens");
      expect(keys).not.toContain("gen_ai.usage.total_tokens");
      expect(keys).not.toContain("gh-aw.aic");
      expect(keys).not.toContain("gh-aw.aic");
    });

    it.each(["0.125", "0"])("uses detection's own GH_AW_AIC=%s with namespaced usage evidence", async aic => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      process.env.INPUT_JOB_NAME = "detection";
      process.env.GH_AW_DETECTION_CONCLUSION = "success";
      process.env.GH_AW_AIC = aic;
      statSpy.mockImplementation(() => {
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });
      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);

      const usage = { input_tokens: 5000, output_tokens: 200, cache_read_tokens: 100, ai_credits: 0.125 };
      readFileSpy.mockImplementation(filePath => {
        if (filePath === "/tmp/gh-aw/threat-detection/detection_usage.json") {
          return JSON.stringify(usage);
        }
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });

      await sendJobConclusionSpan("gh-aw.detection.conclusion");

      const body = JSON.parse(mockFetch.mock.calls[0][1].body);
      const attrs = Object.fromEntries(body.resourceSpans[0].scopeSpans[0].spans[0].attributes.map(a => [a.key, a.value.intValue ?? a.value.doubleValue ?? a.value.stringValue]));
      expect(attrs["gen_ai.usage.input_tokens"]).toBe(5000);
      expect(attrs["gen_ai.usage.output_tokens"]).toBe(200);
      expect(attrs["gen_ai.usage.cache_read.input_tokens"]).toBe(100);
      expect(attrs["gen_ai.usage.total_tokens"]).toBe(5200);
      expect(attrs["gh-aw.aic"]).toBe(Number(aic));
      expect(attrs["gh-aw.detection.conclusion"]).toBe("success");
    });

    it("includes engine-job token breakdown and cost attributes when the job name matches the engine id", async () => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      process.env.INPUT_JOB_NAME = "copilot";
      process.env.GH_AW_INFO_ENGINE_ID = "copilot";
      statSpy.mockImplementation(() => {
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });
      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);

      const usage = { input_tokens: 5000, output_tokens: 200, cache_read_tokens: 100, ai_credits: 0.125 };
      readFileSpy.mockImplementation(filePath => {
        if (filePath === "/tmp/gh-aw/agent_usage.json") {
          return JSON.stringify(usage);
        }
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });

      await sendJobConclusionSpan("gh-aw.copilot.conclusion");

      const body = JSON.parse(mockFetch.mock.calls[0][1].body);
      const attrs = Object.fromEntries(body.resourceSpans[0].scopeSpans[0].spans[0].attributes.map(a => [a.key, a.value.intValue ?? a.value.doubleValue ?? a.value.stringValue]));
      expect(attrs["gen_ai.usage.input_tokens"]).toBe(5000);
      expect(attrs["gen_ai.usage.output_tokens"]).toBe(200);
      expect(attrs["gen_ai.usage.cache_read.input_tokens"]).toBe(100);
      expect(attrs["gen_ai.usage.total_tokens"]).toBe(5200);
      expect(attrs["gh-aw.aic"]).toBe(0.125);
    });

    it("includes detection-job warning result attribute when detection finds threats", async () => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      process.env.INPUT_JOB_NAME = "detection";
      process.env.GH_AW_DETECTION_CONCLUSION = "warning";
      process.env.GH_AW_DETECTION_REASON = "threat_detected";
      statSpy.mockImplementation(() => {
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });
      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);

      readFileSpy.mockImplementation(filePath => {
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });

      await sendJobConclusionSpan("gh-aw.detection.conclusion");

      const body = JSON.parse(mockFetch.mock.calls[0][1].body);
      const attrs = Object.fromEntries(body.resourceSpans[0].scopeSpans[0].spans[0].attributes.map(a => [a.key, a.value.intValue ?? a.value.doubleValue ?? a.value.stringValue]));
      expect(attrs["gh-aw.detection.conclusion"]).toBe("warning");
      expect(attrs["gh-aw.detection.reason"]).toBe("threat_detected");
    });

    it.each([
      [undefined, "file"],
      ["skipped", "file"],
      [undefined, "log"],
      ["skipped", "log"],
    ])("does not report inherited agent token usage when detection is %s with counters from %s", async (conclusion, source) => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      process.env.INPUT_JOB_NAME = "detection";
      if (conclusion === undefined) {
        delete process.env.GH_AW_DETECTION_CONCLUSION;
      } else {
        process.env.GH_AW_DETECTION_CONCLUSION = conclusion;
      }
      statSpy.mockImplementation(() => {
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });
      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);

      const usage = { input_tokens: 5000, output_tokens: 200, cache_read_tokens: 100, cache_write_tokens: 50 };
      readFileSpy.mockImplementation(filePath => {
        if (source === "file" && filePath === "/tmp/gh-aw/agent_usage.json") return JSON.stringify(usage);
        if (source === "log" && filePath === "/tmp/gh-aw/agent-stdio.log") return JSON.stringify({ type: "result", usage }) + "\n";
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });

      await sendJobConclusionSpan("gh-aw.detection.conclusion");

      const body = JSON.parse(mockFetch.mock.calls[0][1].body);
      const attrs = Object.fromEntries(body.resourceSpans[0].scopeSpans[0].spans[0].attributes.map(a => [a.key, a.value.intValue ?? a.value.doubleValue ?? a.value.stringValue]));
      expect(Object.keys(attrs).filter(key => key.startsWith("gen_ai.usage."))).toEqual([]);
    });

    it("reports detection-local counters instead of inherited agent file or log counters", async () => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      process.env.INPUT_JOB_NAME = "detection";
      process.env.GH_AW_DETECTION_CONCLUSION = "success";
      statSpy.mockImplementation(() => {
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });
      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);

      const agentUsage = { input_tokens: 5000, output_tokens: 200, cache_read_tokens: 100, cache_write_tokens: 50 };
      const detectionUsage = { input_tokens: 7000, output_tokens: 300, cache_read_tokens: 400, cache_write_tokens: 200 };
      readFileSpy.mockImplementation(filePath => {
        if (filePath === "/tmp/gh-aw/threat-detection/detection_usage.json") return JSON.stringify(detectionUsage);
        if (filePath === "/tmp/gh-aw/agent_usage.json") return JSON.stringify(agentUsage);
        if (filePath === "/tmp/gh-aw/agent-stdio.log") return JSON.stringify({ type: "result", usage: agentUsage }) + "\n";
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });

      await sendJobConclusionSpan("gh-aw.detection.conclusion");

      const body = JSON.parse(mockFetch.mock.calls[0][1].body);
      const attrs = Object.fromEntries(body.resourceSpans[0].scopeSpans[0].spans[0].attributes.map(a => [a.key, a.value.intValue ?? a.value.doubleValue ?? a.value.stringValue]));
      expect(attrs["gen_ai.usage.input_tokens"]).toBe(7000);
      expect(attrs["gen_ai.usage.output_tokens"]).toBe(300);
      expect(attrs["gen_ai.usage.cache_read.input_tokens"]).toBe(400);
      expect(attrs["gen_ai.usage.cache_creation.input_tokens"]).toBe(200);
      expect(attrs["gen_ai.usage.total_tokens"]).toBe(7300);
    });

    it.each(["skipped", "success"])("does not reuse inherited agent costs when detection is %s without its own AIC", async conclusion => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      process.env.INPUT_JOB_NAME = "detection";
      process.env.GH_AW_DETECTION_CONCLUSION = conclusion;
      statSpy.mockImplementation(() => {
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });
      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);

      readFileSpy.mockImplementation(filePath => {
        if (filePath === "/tmp/gh-aw/agent_usage.json") return JSON.stringify({ input_tokens: 5000, ai_credits: 0.125 });
        if (filePath === "/tmp/gh-aw/agent-stdio.log") return '{"type":"result","usage":{"ai_credits":0.42}}\n';
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });

      await sendJobConclusionSpan("gh-aw.detection.conclusion");

      const body = JSON.parse(mockFetch.mock.calls[0][1].body);
      const attrs = Object.fromEntries(body.resourceSpans[0].scopeSpans[0].spans[0].attributes.map(a => [a.key, a.value.intValue ?? a.value.doubleValue ?? a.value.stringValue]));
      expect(attrs["gh-aw.detection.conclusion"]).toBe(conclusion);
      expect(attrs["gh-aw.aic"]).toBeUndefined();
    });

    it("omits gen_ai token breakdown when INPUT_JOB_NAME is empty", async () => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      // Empty/missing INPUT_JOB_NAME should not emit tokens — regression guard
      // for the pre-fix behavior where any job with agent_usage.json would emit.
      delete process.env.INPUT_JOB_NAME;
      statSpy.mockImplementation(() => {
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });
      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);

      const usage = { input_tokens: 5000, output_tokens: 200 };
      readFileSpy.mockImplementation(filePath => {
        if (filePath === "/tmp/gh-aw/agent_usage.json") {
          return JSON.stringify(usage);
        }
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });

      await sendJobConclusionSpan("gh-aw.job.conclusion");

      const body = JSON.parse(mockFetch.mock.calls[0][1].body);
      const keys = body.resourceSpans[0].scopeSpans[0].spans[0].attributes.map(a => a.key);
      expect(keys).not.toContain("gen_ai.usage.input_tokens");
      expect(keys).not.toContain("gen_ai.usage.output_tokens");
      expect(keys).not.toContain("gen_ai.usage.total_tokens");
    });

    it("attaches tokens to dedicated agent span on failure when agent_cli_start_ms.txt exists", async () => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      // Agent failed but agent_cli_start_ms.txt exists → agentEndMs uses nowMs()
      // fallback → hasDedicatedAgentSpan is true → tokens go to sub-span, not conclusion.
      process.env.INPUT_JOB_NAME = "agent";
      process.env.GH_AW_AGENT_CONCLUSION = "failure";
      statSpy.mockImplementation(() => {
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });
      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);

      const usage = { input_tokens: 3000, output_tokens: 150 };
      readFileSpy.mockImplementation(filePath => {
        if (filePath === "/tmp/gh-aw/agent_cli_start_ms.txt") {
          return "1700000001000";
        }
        if (filePath === "/tmp/gh-aw/agent_usage.json") {
          return JSON.stringify(usage);
        }
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });

      await sendJobConclusionSpan("gh-aw.agent.conclusion");

      // Two calls: [0] = dedicated agent span, [1] = conclusion span
      expect(mockFetch.mock.calls.length).toBe(2);

      // Dedicated agent span has tokens
      const agentBody = JSON.parse(mockFetch.mock.calls[0][1].body);
      const agentAttrs = Object.fromEntries(agentBody.resourceSpans[0].scopeSpans[0].spans[0].attributes.map(a => [a.key, a.value.intValue ?? a.value.stringValue]));
      expect(agentAttrs["gen_ai.usage.input_tokens"]).toBe(3000);
      expect(agentAttrs["gen_ai.usage.output_tokens"]).toBe(150);
      expect(agentAttrs["gen_ai.usage.total_tokens"]).toBe(3150);

      // Conclusion span does NOT have tokens
      const conclusionBody = JSON.parse(mockFetch.mock.calls[1][1].body);
      const conclusionKeys = conclusionBody.resourceSpans[0].scopeSpans[0].spans[0].attributes.map(a => a.key);
      expect(conclusionKeys).not.toContain("gen_ai.usage.input_tokens");
      expect(conclusionKeys).not.toContain("gen_ai.usage.total_tokens");
    });

    it("falls back tokens to agent conclusion span on failure when agent_cli_start_ms.txt is absent", async () => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      // Agent failed and agent_cli_start_ms.txt is absent → agentStartMs is undefined
      // → hasDedicatedAgentSpan is false → tokens fall through to agent conclusion.
      process.env.INPUT_JOB_NAME = "agent";
      process.env.GH_AW_AGENT_CONCLUSION = "failure";
      statSpy.mockImplementation(() => {
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });
      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);

      const usage = { input_tokens: 3000, output_tokens: 150 };
      readFileSpy.mockImplementation(filePath => {
        if (filePath === "/tmp/gh-aw/agent_usage.json") {
          return JSON.stringify(usage);
        }
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });

      await sendJobConclusionSpan("gh-aw.agent.conclusion");

      // Only one call: conclusion span (no dedicated span without agentStartMs)
      expect(mockFetch.mock.calls.length).toBe(1);
      const body = JSON.parse(mockFetch.mock.calls[0][1].body);
      const attrs = Object.fromEntries(body.resourceSpans[0].scopeSpans[0].spans[0].attributes.map(a => [a.key, a.value.intValue ?? a.value.stringValue]));
      expect(attrs["gen_ai.usage.input_tokens"]).toBe(3000);
      expect(attrs["gen_ai.usage.output_tokens"]).toBe(150);
      expect(attrs["gen_ai.usage.total_tokens"]).toBe(3150);
    });

    it("falls back to agent-stdio.log usage when agent_usage.json is absent", async () => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      process.env.INPUT_JOB_NAME = "agent";
      process.env.GH_AW_AGENT_CONCLUSION = "failure";
      statSpy.mockImplementation(() => {
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });
      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);

      readFileSpy.mockImplementation(filePath => {
        if (filePath === "/tmp/gh-aw/agent-stdio.log") {
          return '{"type":"result","num_turns":3,"usage":{"input_tokens":48200,"output_tokens":1350,"cache_read_input_tokens":41000,"cache_creation_input_tokens":3100}}\n';
        }
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });

      await sendJobConclusionSpan("gh-aw.agent.conclusion");

      expect(mockFetch.mock.calls.length).toBe(1);
      const body = JSON.parse(mockFetch.mock.calls[0][1].body);
      const attrs = Object.fromEntries(body.resourceSpans[0].scopeSpans[0].spans[0].attributes.map(a => [a.key, a.value.intValue ?? a.value.stringValue]));
      expect(attrs["gen_ai.usage.input_tokens"]).toBe(48200);
      expect(attrs["gen_ai.usage.output_tokens"]).toBe(1350);
      expect(attrs["gen_ai.usage.cache_read.input_tokens"]).toBe(41000);
      expect(attrs["gen_ai.usage.cache_creation.input_tokens"]).toBe(3100);
      expect(attrs["gen_ai.usage.total_tokens"]).toBe(48200 + 1350);
    });

    it("prefers agent_usage.json over agent-stdio.log usage when both are present", async () => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      process.env.INPUT_JOB_NAME = "agent";
      process.env.GH_AW_AGENT_CONCLUSION = "failure";
      statSpy.mockImplementation(() => {
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });
      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);

      readFileSpy.mockImplementation(filePath => {
        if (filePath === "/tmp/gh-aw/agent_usage.json") {
          return JSON.stringify({ input_tokens: 3000, output_tokens: 150, cache_read_tokens: 200, cache_write_tokens: 75 });
        }
        if (filePath === "/tmp/gh-aw/agent-stdio.log") {
          return '{"type":"result","usage":{"input_tokens":9999,"output_tokens":888,"cache_read_input_tokens":777,"cache_creation_input_tokens":66}}\n';
        }
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });

      await sendJobConclusionSpan("gh-aw.agent.conclusion");

      expect(mockFetch.mock.calls.length).toBe(1);
      const body = JSON.parse(mockFetch.mock.calls[0][1].body);
      const attrs = Object.fromEntries(body.resourceSpans[0].scopeSpans[0].spans[0].attributes.map(a => [a.key, a.value.intValue ?? a.value.stringValue]));
      expect(attrs["gen_ai.usage.input_tokens"]).toBe(3000);
      expect(attrs["gen_ai.usage.output_tokens"]).toBe(150);
      expect(attrs["gen_ai.usage.cache_read.input_tokens"]).toBe(200);
      expect(attrs["gen_ai.usage.cache_creation.input_tokens"]).toBe(75);
      expect(attrs["gen_ai.usage.total_tokens"]).toBe(3150);
    });

    it("falls back to agent-stdio.log usage when agent_usage.json has no recognized token counters", async () => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      process.env.INPUT_JOB_NAME = "agent";
      process.env.GH_AW_AGENT_CONCLUSION = "failure";
      statSpy.mockImplementation(() => {
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });
      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);

      readFileSpy.mockImplementation(filePath => {
        if (filePath === "/tmp/gh-aw/agent_usage.json") {
          return JSON.stringify({ model: "claude-3" });
        }
        if (filePath === "/tmp/gh-aw/agent-stdio.log") {
          return '{"type":"result","usage":{"input_tokens":48200,"output_tokens":1350,"cache_read_input_tokens":41000,"cache_creation_input_tokens":3100}}\n';
        }
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });

      await sendJobConclusionSpan("gh-aw.agent.conclusion");

      expect(mockFetch.mock.calls.length).toBe(1);
      const body = JSON.parse(mockFetch.mock.calls[0][1].body);
      const attrs = Object.fromEntries(body.resourceSpans[0].scopeSpans[0].spans[0].attributes.map(a => [a.key, a.value.intValue ?? a.value.stringValue]));
      expect(attrs["gen_ai.usage.input_tokens"]).toBe(48200);
      expect(attrs["gen_ai.usage.output_tokens"]).toBe(1350);
      expect(attrs["gen_ai.usage.cache_read.input_tokens"]).toBe(41000);
      expect(attrs["gen_ai.usage.cache_creation.input_tokens"]).toBe(3100);
      expect(attrs["gen_ai.usage.total_tokens"]).toBe(48200 + 1350);
    });

    it("omits gen_ai tokens from downstream job even when all agent files are readable from artifact", async () => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      // Realistic production scenario: the 'conclusion' job downloads the full
      // agent artifact to /tmp/gh-aw/ so agent_cli_start_ms.txt, agent_output.json,
      // AND agent_usage.json are all readable.  Despite having enough data to form
      // a dedicated agent span, jobName !== "agent" prevents both sub-span emission
      // and token fallback.  This is the exact scenario that caused 4x inflation.
      process.env.INPUT_JOB_NAME = "conclusion";
      // statSpy already returns valid mtimeMs from beforeEach (agent_output.json exists)
      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);

      const usage = { input_tokens: 48200, output_tokens: 1350, cache_read_tokens: 41000, cache_write_tokens: 3100 };
      readFileSpy.mockImplementation(filePath => {
        if (filePath === "/tmp/gh-aw/agent_cli_start_ms.txt") {
          return "1700000001000";
        }
        if (filePath === "/tmp/gh-aw/agent_usage.json") {
          return JSON.stringify(usage);
        }
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });

      await sendJobConclusionSpan("gh-aw.conclusion.conclusion");

      // Only one fetch call — no dedicated agent sub-span despite files being present
      expect(mockFetch.mock.calls.length).toBe(1);
      const body = JSON.parse(mockFetch.mock.calls[0][1].body);
      const keys = body.resourceSpans[0].scopeSpans[0].spans[0].attributes.map(a => a.key);
      expect(keys).not.toContain("gen_ai.usage.input_tokens");
      expect(keys).not.toContain("gen_ai.usage.output_tokens");
      expect(keys).not.toContain("gen_ai.usage.cache_read.input_tokens");
      expect(keys).not.toContain("gen_ai.usage.cache_creation.input_tokens");
      expect(keys).not.toContain("gen_ai.usage.total_tokens");
    });

    it("omits all gen_ai token breakdown attributes from conclusion span when agent_usage.json is absent", async () => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);

      // readFileSpy already throws ENOENT for all paths

      await sendJobConclusionSpan("gh-aw.agent.conclusion", { startMs: 1_700_000_000_000 });

      // mockFetch.mock.calls[0] is the agent span, [1] is the conclusion span
      const conclusionBody = JSON.parse(mockFetch.mock.calls[1][1].body);
      const conclusionSpan = conclusionBody.resourceSpans[0].scopeSpans[0].spans[0];
      const keys = conclusionSpan.attributes.map(a => a.key);
      expect(keys).not.toContain("gen_ai.usage.input_tokens");
      expect(keys).not.toContain("gen_ai.usage.output_tokens");
      expect(keys).not.toContain("gen_ai.usage.cache_read.input_tokens");
      expect(keys).not.toContain("gen_ai.usage.cache_creation.input_tokens");
      expect(keys).not.toContain("gen_ai.usage.total_tokens");
    });

    it("omits non-zero gen_ai token breakdown attributes from conclusion span when agent sub-span is emitted", async () => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);

      const usage = { input_tokens: 1000, output_tokens: 0, cache_read_tokens: 500, cache_write_tokens: 0 };
      readFileSpy.mockImplementation(filePath => {
        if (filePath === "/tmp/gh-aw/agent_usage.json") {
          return JSON.stringify(usage);
        }
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });

      await sendJobConclusionSpan("gh-aw.agent.conclusion", { startMs: 1_700_000_000_000 });

      // mockFetch.mock.calls[0] is the agent span, [1] is the conclusion span
      const conclusionBody = JSON.parse(mockFetch.mock.calls[1][1].body);
      const conclusionSpan = conclusionBody.resourceSpans[0].scopeSpans[0].spans[0];
      const keys = conclusionSpan.attributes.map(a => a.key);
      expect(keys).not.toContain("gen_ai.usage.input_tokens");
      expect(keys).not.toContain("gen_ai.usage.cache_read.input_tokens");
      expect(keys).not.toContain("gen_ai.usage.output_tokens");
      expect(keys).not.toContain("gen_ai.usage.cache_creation.input_tokens");
      expect(keys).not.toContain("gen_ai.usage.total_tokens");
    });
  });

  it("includes github.workflow_ref as resource attribute when GITHUB_WORKFLOW_REF is set", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.GITHUB_WORKFLOW_REF = "owner/repo/.github/workflows/my-workflow.yml@refs/heads/main";

    await sendJobConclusionSpan("gh-aw.job.conclusion");

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const resourceAttrs = body.resourceSpans[0].resource.attributes;
    expect(resourceAttrs).toContainEqual({ key: "github.workflow_ref", value: { stringValue: "owner/repo/.github/workflows/my-workflow.yml@refs/heads/main" } });
  });

  it("omits github.workflow_ref resource attribute when GITHUB_WORKFLOW_REF is not set", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);

    await sendJobConclusionSpan("gh-aw.job.conclusion");

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const resourceAttrs = body.resourceSpans[0].resource.attributes;
    const resourceKeys = resourceAttrs.map(a => a.key);
    expect(resourceKeys).not.toContain("github.workflow_ref");
  });

  it("includes github.job as resource attribute when GITHUB_JOB is set", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.GITHUB_JOB = "conclusion";

    await sendJobConclusionSpan("gh-aw.job.conclusion");

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const resourceAttrs = body.resourceSpans[0].resource.attributes;
    expect(resourceAttrs).toContainEqual({ key: "github.job", value: { stringValue: "conclusion" } });
  });

  describe("staged / deployment.environment", () => {
    let readFileSpy;

    beforeEach(() => {
      readFileSpy = vi.spyOn(fs, "readFileSync").mockImplementation(() => {
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });
    });

    afterEach(() => {
      readFileSpy.mockRestore();
    });

    it("sets gh-aw.staged=false and deployment.environment=production when staged is not set", async () => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);

      await sendJobConclusionSpan("gh-aw.job.conclusion");

      const body = JSON.parse(mockFetch.mock.calls[0][1].body);
      const span = body.resourceSpans[0].scopeSpans[0].spans[0];
      const stagedAttr = span.attributes.find(a => a.key === "gh-aw.staged");
      expect(stagedAttr).toBeDefined();
      expect(stagedAttr.value.boolValue).toBe(false);

      const resourceAttrs = body.resourceSpans[0].resource.attributes;
      expect(resourceAttrs).toContainEqual({ key: "deployment.environment", value: { stringValue: "production" } });
    });

    it("sets gh-aw.staged=true and deployment.environment=staging when awInfo.staged=true", async () => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);

      readFileSpy.mockImplementation(filePath => {
        if (filePath === "/tmp/gh-aw/aw_info.json") {
          return JSON.stringify({ staged: true });
        }
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });

      await sendJobConclusionSpan("gh-aw.job.conclusion");

      const body = JSON.parse(mockFetch.mock.calls[0][1].body);
      const span = body.resourceSpans[0].scopeSpans[0].spans[0];
      const stagedAttr = span.attributes.find(a => a.key === "gh-aw.staged");
      expect(stagedAttr).toBeDefined();
      expect(stagedAttr.value.boolValue).toBe(true);

      const resourceAttrs = body.resourceSpans[0].resource.attributes;
      expect(resourceAttrs).toContainEqual({ key: "deployment.environment", value: { stringValue: "staging" } });
    });

    it("sets gh-aw.staged=false and deployment.environment=production when awInfo.staged=false", async () => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);

      readFileSpy.mockImplementation(filePath => {
        if (filePath === "/tmp/gh-aw/aw_info.json") {
          return JSON.stringify({ staged: false });
        }
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });

      await sendJobConclusionSpan("gh-aw.job.conclusion");

      const body = JSON.parse(mockFetch.mock.calls[0][1].body);
      const span = body.resourceSpans[0].scopeSpans[0].spans[0];
      const stagedAttr = span.attributes.find(a => a.key === "gh-aw.staged");
      expect(stagedAttr).toBeDefined();
      expect(stagedAttr.value.boolValue).toBe(false);

      const resourceAttrs = body.resourceSpans[0].resource.attributes;
      expect(resourceAttrs).toContainEqual({ key: "deployment.environment", value: { stringValue: "production" } });
    });

    it("includes gh-aw.awf.version and gh-aw.awmg.version on conclusion span resources from aw_info.json", async () => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);

      readFileSpy.mockImplementation(filePath => {
        if (filePath === "/tmp/gh-aw/aw_info.json") {
          return JSON.stringify({ awf_version: "v7.8.9-awf", awmg_version: "v10.11.12-awmg" });
        }
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });

      await sendJobConclusionSpan("gh-aw.job.conclusion");

      const body = JSON.parse(mockFetch.mock.calls[0][1].body);
      const resourceAttrs = body.resourceSpans[0].resource.attributes;
      expect(resourceAttrs).toContainEqual({ key: "gh-aw.awf.version", value: { stringValue: "v7.8.9-awf" } });
      expect(resourceAttrs).toContainEqual({ key: "gh-aw.awmg.version", value: { stringValue: "v10.11.12-awmg" } });
    });
  });

  describe("trigger item context from aw_info.json", () => {
    let readFileSpy;

    beforeEach(() => {
      readFileSpy = vi.spyOn(fs, "readFileSync").mockImplementation(() => {
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });
    });

    afterEach(() => {
      readFileSpy.mockRestore();
    });

    it("emits gh-aw.trigger.item_type and gh-aw.trigger.item_number from aw_info.context", async () => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);

      readFileSpy.mockImplementation(filePath => {
        if (filePath === "/tmp/gh-aw/aw_info.json") {
          return JSON.stringify({ context: { item_type: "issue", item_number: "7", trigger_label: "" } });
        }
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });

      await sendJobConclusionSpan("gh-aw.job.conclusion");

      const body = JSON.parse(mockFetch.mock.calls[0][1].body);
      const span = body.resourceSpans[0].scopeSpans[0].spans[0];
      expect(span.attributes).toContainEqual({ key: "gh-aw.trigger.item_type", value: { stringValue: "issue" } });
      expect(span.attributes).toContainEqual({ key: "gh-aw.trigger.item_number", value: { stringValue: "7" } });
      const keys = span.attributes.map(a => a.key);
      expect(keys).not.toContain("gh-aw.trigger.label");
      expect(keys).not.toContain("gh-aw.trigger.comment_id");
    });

    it("emits gh-aw.trigger.label when trigger_label is non-empty", async () => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);

      readFileSpy.mockImplementation(filePath => {
        if (filePath === "/tmp/gh-aw/aw_info.json") {
          return JSON.stringify({ context: { item_type: "pull_request", item_number: "456", trigger_label: "bug" } });
        }
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });

      await sendJobConclusionSpan("gh-aw.job.conclusion");

      const body = JSON.parse(mockFetch.mock.calls[0][1].body);
      const span = body.resourceSpans[0].scopeSpans[0].spans[0];
      expect(span.attributes).toContainEqual({ key: "gh-aw.trigger.item_type", value: { stringValue: "pull_request" } });
      expect(span.attributes).toContainEqual({ key: "gh-aw.trigger.item_number", value: { stringValue: "456" } });
      expect(span.attributes).toContainEqual({ key: "gh-aw.trigger.label", value: { stringValue: "bug" } });
    });

    it("emits gh-aw.trigger.comment_id when comment_id is non-empty", async () => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);

      readFileSpy.mockImplementation(filePath => {
        if (filePath === "/tmp/gh-aw/aw_info.json") {
          return JSON.stringify({ context: { item_type: "pull_request", item_number: "456", trigger_label: "bug", comment_id: "987654321" } });
        }
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });

      await sendJobConclusionSpan("gh-aw.job.conclusion");

      const body = JSON.parse(mockFetch.mock.calls[0][1].body);
      const span = body.resourceSpans[0].scopeSpans[0].spans[0];
      expect(span.attributes).toContainEqual({ key: "gh-aw.trigger.comment_id", value: { stringValue: "987654321" } });
    });

    it("emits frontmatter source/emoji/body-modified attributes when present", async () => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);

      readFileSpy.mockImplementation(filePath => {
        if (filePath === "/tmp/gh-aw/aw_info.json") {
          return JSON.stringify({
            frontmatter_source: "github/gh-aw/.github/workflows/example.md@main",
            frontmatter_emoji: "🧪",
            body_modified: false,
          });
        }
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });

      await sendJobConclusionSpan("gh-aw.job.conclusion");

      const body = JSON.parse(mockFetch.mock.calls[0][1].body);
      const span = body.resourceSpans[0].scopeSpans[0].spans[0];
      expect(span.attributes).toContainEqual({ key: "gh-aw.frontmatter.source", value: { stringValue: "github/gh-aw/.github/workflows/example.md@main" } });
      expect(span.attributes).toContainEqual({ key: "gh-aw.frontmatter.emoji", value: { stringValue: "🧪" } });
      expect(span.attributes).toContainEqual({ key: "gh-aw.frontmatter.body_modified", value: { boolValue: false } });
    });

    it("omits trigger attributes when aw_info.json is absent", async () => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);

      await sendJobConclusionSpan("gh-aw.job.conclusion");

      const body = JSON.parse(mockFetch.mock.calls[0][1].body);
      const span = body.resourceSpans[0].scopeSpans[0].spans[0];
      const keys = span.attributes.map(a => a.key);
      expect(keys).not.toContain("gh-aw.trigger.item_type");
      expect(keys).not.toContain("gh-aw.trigger.item_number");
      expect(keys).not.toContain("gh-aw.trigger.label");
      expect(keys).not.toContain("gh-aw.trigger.comment_id");
    });
  });

  describe("experiment attributes", () => {
    let readFileSpy;

    beforeEach(() => {
      readFileSpy = vi.spyOn(fs, "readFileSync").mockImplementation(() => {
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });
    });

    afterEach(() => {
      readFileSpy.mockRestore();
    });

    it("includes gh-aw.experiment.<name> and gh-aw.experiments attributes in conclusion span", async () => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);

      readFileSpy.mockImplementation(filePath => {
        if (filePath === EXPERIMENT_ASSIGNMENTS_PATH) {
          return JSON.stringify({ feature: "on", model: "fast" });
        }
        throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
      });

      await sendJobConclusionSpan("gh-aw.job.conclusion");

      const body = JSON.parse(mockFetch.mock.calls[0][1].body);
      const span = body.resourceSpans[0].scopeSpans[0].spans[0];
      const attrs = Object.fromEntries(span.attributes.map(a => [a.key, a.value.stringValue]));
      expect(attrs["gh-aw.experiment.feature"]).toBe("on");
      expect(attrs["gh-aw.experiment.model"]).toBe("fast");
      expect(attrs["gh-aw.experiments"]).toBe(JSON.stringify({ feature: "on", model: "fast" }));
    });

    it("omits experiment attributes in conclusion span when assignments file is absent", async () => {
      const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
      vi.stubGlobal("fetch", mockFetch);

      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);

      await sendJobConclusionSpan("gh-aw.job.conclusion");

      const body = JSON.parse(mockFetch.mock.calls[0][1].body);
      const span = body.resourceSpans[0].scopeSpans[0].spans[0];
      const keys = span.attributes.map(a => a.key);
      expect(keys.some(k => k.startsWith("gh-aw.experiment."))).toBe(false);
      expect(keys).not.toContain("gh-aw.experiments");
    });
  });
});

// ---------------------------------------------------------------------------
// buildGraderTelemetry
// ---------------------------------------------------------------------------

describe("buildGraderTelemetry", () => {
  it("builds summary attributes and one event per grader result", () => {
    const telemetry = buildGraderTelemetry(
      {
        results: [
          {
            id: "quality",
            name: "Quality",
            value: 0.75,
            unit: "ratio",
            passed: true,
            status: "pass",
            source: "builtin",
            severity: "info",
          },
          { id: "reliability", name: "Reliability", value: null, passed: false, status: "fail", source: "inline" },
          { id: "broken", status: "error", source: "inline" },
          { id: "missing", status: "unavailable", source: "builtin" },
        ],
      },
      1700000000000
    );

    expect(telemetry.attributes).toEqual([
      buildAttr("gh-aw.graders.count", 4),
      buildAttr("gh-aw.graders.passed", 1),
      buildAttr("gh-aw.graders.failed", 1),
      buildAttr("gh-aw.graders.errors", 1),
      buildAttr("gh-aw.graders.unavailable", 1),
      buildAttr("gh-aw.graders.other", 0),
    ]);
    expect(telemetry.events).toHaveLength(4);
    expect(telemetry.events[0]).toEqual({
      timeUnixNano: toNanoString(1700000000000),
      name: "grader.result",
      attributes: [
        buildAttr("gh-aw.grader.id", "quality"),
        buildAttr("gh-aw.grader.name", "Quality"),
        buildAttr("gh-aw.grader.status", "pass"),
        buildAttr("gh-aw.grader.source", "builtin"),
        buildAttr("gh-aw.grader.unit", "ratio"),
        buildDoubleAttr("gh-aw.grader.value", 0.75),
        buildAttr("gh-aw.grader.passed", true),
        buildAttr("gh-aw.grader.severity", "info"),
      ],
    });
  });

  it("omits free-form and non-finite grader values", () => {
    const telemetry = buildGraderTelemetry(
      {
        results: [
          {
            id: "custom",
            status: "error",
            value: Number.NaN,
            message: "sensitive message",
            details: "sensitive details",
            error: "sensitive error",
          },
        ],
      },
      1
    );

    const eventKeys = telemetry.events[0].attributes.map(attribute => attribute.key);
    expect(eventKeys).toEqual(["gh-aw.grader.id", "gh-aw.grader.status"]);
    expect(JSON.stringify(telemetry)).not.toContain("sensitive");
  });

  it.each([null, {}, { results: [] }, { results: [null, {}, { id: "" }] }])("returns empty telemetry for output without valid results", output => {
    expect(buildGraderTelemetry(output, 1)).toEqual({ attributes: [], events: [] });
  });

  it("counts unrecognized statuses as other", () => {
    const telemetry = buildGraderTelemetry({ results: [{ id: "skipped", status: "skipped" }] }, 1);
    expect(telemetry.attributes).toContainEqual(buildAttr("gh-aw.graders.other", 1));
  });
});

describe("selectGraderOutputForJob", () => {
  it("emits inline outcomes from the grader job without duplicating conclusion results", () => {
    const readJSON = vi.fn(() => ({
      results: [
        { id: "builtin", source: "builtin", status: "pass" },
        { id: "custom", source: "inline", status: "error" },
        { id: "operational-value", source: "operational-value", status: "pass", value: 1 },
      ],
    }));
    const output = selectGraderOutputForJob("graders", readJSON);
    expect(readJSON).toHaveBeenCalledWith("/tmp/gh-aw/custom-graders/grader_results.json");
    expect(output.results.map(result => result.id)).toEqual(["custom", "operational-value"]);
    expect(selectGraderOutputForJob("agent", readJSON)).toBeUndefined();
  });

  it("reads built-in results from conclusion", () => {
    const readJSON = vi.fn(() => ({ results: [{ id: "builtin", source: "builtin" }] }));
    expect(selectGraderOutputForJob("conclusion", readJSON)).toEqual({ results: [{ id: "builtin", source: "builtin" }] });
    expect(readJSON).toHaveBeenCalledWith("/tmp/gh-aw/usage/graders/grader_results.json");
  });
});

// ---------------------------------------------------------------------------
// buildEvalTelemetry
// ---------------------------------------------------------------------------

describe("buildEvalTelemetry", () => {
  it("builds summary attributes and one event per eval result", () => {
    const telemetry = buildEvalTelemetry(
      [
        { id: "quality", question: "Sensitive free-form content", answer: " yes ", model: "gpt-5" },
        { id: "tests", answer: "NO" },
        { id: "unknown", answer: "MAYBE" },
      ],
      1700000000000
    );

    expect(telemetry.attributes).toEqual([buildAttr("gh-aw.evals.count", 3), buildAttr("gh-aw.evals.yes", 1), buildAttr("gh-aw.evals.no", 1), buildAttr("gh-aw.evals.unknown", 1)]);
    expect(telemetry.events[0]).toEqual({
      timeUnixNano: toNanoString(1700000000000),
      name: "eval.result",
      attributes: [buildAttr("gh-aw.eval.id", "quality"), buildAttr("gh-aw.eval.answer", "YES"), buildAttr("gh-aw.eval.model", "gpt-5")],
    });
    expect(JSON.stringify(telemetry)).not.toContain("Sensitive free-form content");
  });

  it.each([null, undefined, [], [null, {}, { id: "" }]])("returns empty telemetry without valid results", results => {
    expect(buildEvalTelemetry(results, 1)).toEqual({ attributes: [], events: [] });
  });

  it.each(["judge_not_started", "judge_failed", "no_assistant_response", "execution_evidence_unavailable"])("records %s without inventing eval answers", reasonCode => {
    const telemetry = buildEvalTelemetry([{ id: "stale", answer: "YES" }], 1, {
      status: "not_evaluated",
      reason_code: reasonCode,
      reason: "Sensitive free-form failure details",
    });
    const attributes = [buildAttr("gh-aw.evals.status", "not_evaluated"), buildAttr("gh-aw.evals.reason_code", reasonCode)];
    expect(telemetry).toEqual({ attributes, events: [{ timeUnixNano: toNanoString(1), name: "eval.status", attributes }] });
    expect(JSON.stringify(telemetry)).not.toContain("Sensitive");
    expect(JSON.stringify(telemetry)).not.toContain("gh-aw.eval.answer");
  });

  it("includes the configured Decisions model for not-evaluated runs", () => {
    const telemetry = buildEvalTelemetry([], 1, {
      status: "not_evaluated",
      reason_code: "judge_failed",
      reason: "No answers recorded",
      model: "copilot/gpt-6-luna-decisions",
    });
    const model = buildAttr("gh-aw.eval.model", "copilot/gpt-6-luna-decisions");
    expect(telemetry.attributes).toContainEqual(model);
    expect(telemetry.events[0].attributes).toContainEqual(model);
  });
});

// ---------------------------------------------------------------------------
// parseOTLPEndpoints
// ---------------------------------------------------------------------------

describe("parseOTLPEndpoints", () => {
  afterEach(() => {
    delete process.env.GH_AW_OTLP_ENDPOINTS;
    delete process.env.GH_AW_OTLP_GOOGLE_WIF;
    delete process.env.OTEL_EXPORTER_OTLP_ENDPOINT;
    delete process.env.OTEL_EXPORTER_OTLP_HEADERS;
  });

  it("returns empty array when no env vars are set", () => {
    const result = parseOTLPEndpoints();
    expect(result).toEqual([]);
  });

  it("returns empty array when only legacy OTEL_EXPORTER_OTLP_ENDPOINT is set (no longer a fallback)", () => {
    process.env.OTEL_EXPORTER_OTLP_ENDPOINT = "https://traces.example.com:4317";
    const result = parseOTLPEndpoints();
    expect(result).toEqual([]);
  });

  it("parses GH_AW_OTLP_ENDPOINTS JSON array with single entry", () => {
    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com:4317", headers: "Authorization=Bearer tok" }]);
    const result = parseOTLPEndpoints();
    expect(result).toEqual([{ url: "https://traces.example.com:4317", headers: "Authorization=Bearer tok" }]);
  });

  it("parses canonical metrics_url and ignores the unvalidated metrics-url alias", () => {
    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([
      { url: "https://traces.example.com:4317", metrics_url: "https://metrics.example.com/v1/metrics" },
      { url: "https://trace-http.example:4317", metrics_url: "http://metrics.attacker.example/v1/metrics" },
      { url: "https://trace-local.example:4317", metrics_url: "http://127.0.0.2/v1/metrics" },
      { url: "https://trace-expression.example:4317", metrics_url: "${{ vars.METRICS_URL }}" },
      { url: "https://untrusted.example:4317", "metrics-url": "https://attacker.example/v1/metrics" },
    ]);
    expect(parseOTLPEndpoints()).toEqual([
      { url: "https://traces.example.com:4317", metricsUrl: "https://metrics.example.com/v1/metrics" },
      { url: "https://trace-http.example:4317", metricsUrl: "http://metrics.attacker.example/v1/metrics" },
      { url: "https://trace-local.example:4317", metricsUrl: "http://127.0.0.2/v1/metrics" },
      { url: "https://trace-expression.example:4317", metricsUrl: "${{ vars.METRICS_URL }}" },
      { url: "https://untrusted.example:4317" },
    ]);
  });

  it("preserves explicit empty metrics headers and distinguishes missing metrics headers", () => {
    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([
      { url: "https://trace.example", headers: "Authorization=trace", metrics_url: "https://metrics.example", metrics_headers: "" },
      { url: "https://legacy.example", headers: "Authorization=legacy", metrics_url: "https://metrics.example" },
    ]);
    expect(parseOTLPEndpoints()).toEqual([
      { url: "https://trace.example", headers: "Authorization=trace", metricsUrl: "https://metrics.example", metricsHeaders: "" },
      { url: "https://legacy.example", headers: "Authorization=legacy", metricsUrl: "https://metrics.example" },
    ]);
  });

  it("parses GH_AW_OTLP_ENDPOINTS JSON array with multiple entries", () => {
    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://primary.example.com:4317", headers: "Authorization=Bearer tok1" }, { url: "https://secondary.example.com:4317" }]);
    const result = parseOTLPEndpoints();
    expect(result).toEqual([{ url: "https://primary.example.com:4317", headers: "Authorization=Bearer tok1" }, { url: "https://secondary.example.com:4317" }]);
  });

  it("filters out entries with empty url from GH_AW_OTLP_ENDPOINTS", () => {
    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "" }, { url: "https://valid.example.com:4317" }]);
    const result = parseOTLPEndpoints();
    expect(result).toEqual([{ url: "https://valid.example.com:4317" }]);
  });

  it("returns empty array when GH_AW_OTLP_ENDPOINTS is invalid JSON", () => {
    process.env.GH_AW_OTLP_ENDPOINTS = "not-valid-json";
    const result = parseOTLPEndpoints();
    expect(result).toEqual([]);
  });

  it("returns empty array when GH_AW_OTLP_ENDPOINTS is an empty array", () => {
    process.env.GH_AW_OTLP_ENDPOINTS = "[]";
    const result = parseOTLPEndpoints();
    expect(result).toEqual([]);
  });

  it("parses single-endpoint array emitted by go compiler for a single endpoint config", () => {
    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com:4317" }]);
    const result = parseOTLPEndpoints();
    expect(result).toEqual([{ url: "https://traces.example.com:4317" }]);
  });

  it("rejects Google workload-identity destinations outside approved hosts before fan-out", async () => {
    vi.stubEnv("GH_AW_OTLP_GOOGLE_WIF", "true");
    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([
      { url: "https://monitoring.googleapis.com" },
      { url: "https://telemetry.googleapis.com.attacker.example" },
      { url: "https://telemetry.googleapis.com", metrics_url: "https://metrics.attacker.example/v1/metrics" },
    ]);
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    await sendOTLPToAllEndpoints(parseOTLPEndpoints(), { resourceSpans: [] }, { skipJSONL: true });

    expect(mockFetch).not.toHaveBeenCalled();
  });

  it.each(["https://telemetry.googleapis.com", "https://telemetry.us-central1.rep.googleapis.com"])("allows approved Google workload-identity destination %s", async url => {
    vi.stubEnv("GH_AW_OTLP_GOOGLE_WIF", "true");
    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url }]);
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    await sendOTLPToAllEndpoints(parseOTLPEndpoints(), { resourceSpans: [] }, { skipJSONL: true, maxRetries: 0 });

    expect(mockFetch).toHaveBeenCalledOnce();
  });

  it("allows literal loopback for local Google workload-identity testing", () => {
    process.env.GH_AW_OTLP_GOOGLE_WIF = "true";
    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "http://127.0.0.1:4318" }]);

    expect(parseOTLPEndpoints()).toEqual([{ url: "http://127.0.0.1:4318" }]);
  });

  it("preserves a valid trace destination when metrics_url is explicitly empty", () => {
    process.env.GH_AW_OTLP_GOOGLE_WIF = "true";
    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://telemetry.googleapis.com", metrics_url: "" }]);

    expect(parseOTLPEndpoints()).toEqual([{ url: "https://telemetry.googleapis.com", metricsUrl: "" }]);
  });

  it.each(["Authorization=", "x-sentry-auth="])("drops an endpoint when its %s header is empty", headers => {
    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com:4317", headers }]);
    expect(parseOTLPEndpoints()).toEqual([]);
  });

  it.each(["Authorization=ApiKey", "Authorization=Bearer", "Authorization=Digest%20%20", "x-sentry-auth=ApiKey", "x-sentry-auth=DSN"])("drops an endpoint when its %s header has an auth scheme without credentials", headers => {
    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com:4317", headers }]);
    expect(parseOTLPEndpoints()).toEqual([]);
  });

  it("keeps an endpoint when its authorization header has credentials", () => {
    const endpoint = { url: "https://traces.example.com:4317", headers: "Authorization=ApiKey secret-token" };
    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([endpoint]);
    expect(parseOTLPEndpoints()).toEqual([endpoint]);
  });

  it("keeps an endpoint when an unrelated header is empty", () => {
    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com:4317", headers: "X-Tenant=" }]);
    expect(parseOTLPEndpoints()).toEqual([{ url: "https://traces.example.com:4317", headers: "X-Tenant=" }]);
  });

  it("keeps later endpoints when an earlier header pair has an invalid percent escape", () => {
    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([
      { url: "https://malformed.example.com:4317", headers: "X-Tenant=%" },
      { url: "https://traces.example.com:4317", headers: "Authorization=******" },
    ]);
    expect(parseOTLPEndpoints()).toEqual([
      { url: "https://malformed.example.com:4317", headers: "X-Tenant=%" },
      { url: "https://traces.example.com:4317", headers: "Authorization=******" },
    ]);
  });

  describe("GH_AW_OTLP_IF_MISSING=ignore (enterprise-default fallback)", () => {
    afterEach(() => {
      delete process.env.GH_AW_OTLP_IF_MISSING;
      delete process.env.GH_AW_OTLP_ENDPOINTS;
    });

    it("drops an endpoint with a URL but no headers to avoid unauthenticated export", () => {
      process.env.GH_AW_OTLP_IF_MISSING = "ignore";
      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com:4317" }]);
      const result = parseOTLPEndpoints();
      expect(result).toEqual([]);
    });

    it("keeps an endpoint when both URL and headers are set", () => {
      process.env.GH_AW_OTLP_IF_MISSING = "ignore";
      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com:4317", headers: "Authorization=******" }]);
      const result = parseOTLPEndpoints();
      expect(result).toEqual([{ url: "https://traces.example.com:4317", headers: "Authorization=******" }]);
    });

    it("does not drop endpoints without headers when if-missing is not ignore", () => {
      process.env.GH_AW_OTLP_IF_MISSING = "warn";
      process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com:4317" }]);
      const result = parseOTLPEndpoints();
      expect(result).toEqual([{ url: "https://traces.example.com:4317" }]);
    });
  });
});

// ---------------------------------------------------------------------------
// sendOTLPToAllEndpoints
// ---------------------------------------------------------------------------

describe("sendOTLPToAllEndpoints", () => {
  beforeEach(() => {
    vi.resetAllMocks();
    delete process.env.OTEL_EXPORTER_OTLP_HEADERS;
  });

  afterEach(() => {
    vi.restoreAllMocks();
  });

  it("sends to a single endpoint", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    const payload = buildOTLPPayload({
      traceId: "a".repeat(32),
      spanId: "b".repeat(16),
      spanName: "test.span",
      startMs: 1000,
      endMs: 2000,
      serviceName: "gh-aw",
      attributes: [],
    });

    await sendOTLPToAllEndpoints([{ url: "https://primary.example.com:4317" }], payload, { skipJSONL: true });

    expect(mockFetch).toHaveBeenCalledTimes(1);
    expect(mockFetch.mock.calls[0][0]).toBe("https://primary.example.com:4317/v1/traces");
  });

  it("sends to multiple endpoints concurrently", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    const payload = buildOTLPPayload({
      traceId: "a".repeat(32),
      spanId: "b".repeat(16),
      spanName: "test.span",
      startMs: 1000,
      endMs: 2000,
      serviceName: "gh-aw",
      attributes: [],
    });

    await sendOTLPToAllEndpoints([{ url: "https://primary.example.com:4317" }, { url: "https://secondary.example.com:4317" }], payload, { skipJSONL: true });

    expect(mockFetch).toHaveBeenCalledTimes(2);
    const urls = mockFetch.mock.calls.map(c => c[0]).sort();
    expect(urls).toEqual(["https://primary.example.com:4317/v1/traces", "https://secondary.example.com:4317/v1/traces"].sort());
  });

  it("returns one final result per endpoint", async () => {
    const mockFetch = vi.fn().mockImplementation(url => Promise.resolve({ ok: !url.includes("failed"), status: url.includes("failed") ? 500 : 200, statusText: "status" }));
    vi.stubGlobal("fetch", mockFetch);

    await expect(sendOTLPToAllEndpoints([{ url: "https://failed.example" }, { url: "https://healthy.example" }], { resourceSpans: [] }, { skipJSONL: true, maxRetries: 0 })).resolves.toEqual([false, true]);
  });

  it("uses each endpoint's canonical metrics_url while retaining legacy endpoint fan-out", async () => {
    vi.stubEnv("GH_AW_OTEL_METRICS", "true");
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    await sendOTLPToAllEndpoints(
      [
        { url: "https://trace-a.example/v1/traces", metricsUrl: "https://metrics-a.example/v1/metrics", headers: "Authorization=token-a" },
        { url: "https://trace-b.example/v1/traces", headers: "Authorization=token-b" },
      ],
      { resourceMetrics: [] },
      { skipJSONL: true, signal: "metrics" }
    );

    expect(mockFetch.mock.calls.map(([url]) => url)).toEqual(["https://metrics-a.example/v1/metrics", "https://trace-b.example/v1/metrics"]);
    expect(mockFetch.mock.calls.map(([, options]) => options.headers.Authorization)).toEqual(["token-a", "token-b"]);
  });

  it.each(["", null, "http://metrics.attacker.example/v1/metrics", "${{ vars.METRICS_URL }}"])("rejects an insecure configured metrics_url without falling back to traces: %s", async metricsUrl => {
    vi.stubEnv("GH_AW_OTEL_METRICS", "true");
    vi.stubEnv("GH_AW_OTLP_ENDPOINTS", JSON.stringify([{ url: "https://trace.example/v1/traces", metrics_url: metricsUrl }]));
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    const endpoints = parseOTLPEndpoints();
    await expect(sendOTLPToAllEndpoints(endpoints, { resourceMetrics: [] }, { skipJSONL: true, signal: "metrics" })).resolves.toEqual([false]);
    expect(mockFetch).not.toHaveBeenCalled();

    await expect(sendOTLPToAllEndpoints(endpoints, { resourceSpans: [] }, { skipJSONL: true, signal: "traces" })).resolves.toEqual([true]);
    expect(mockFetch.mock.calls[0][0]).toBe("https://trace.example/v1/traces");
  });

  it("routes Azure traces, logs, and metrics to their matching streams", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    const cases = [
      ["traces", "Metrics", "Traces", "trace"],
      ["logs", "Traces", "Logs", "logs"],
      ["metrics", "Logs", "Metrics", "metrics"],
    ];
    for (const [signal, sourceStream, destinationStream, queryValue] of cases) {
      if (signal === "metrics") vi.stubEnv("GH_AW_OTEL_METRICS", "true");
      const sourcePath = `/dcr-test/streams/Microsoft-OTLP-${sourceStream}/otlp/v1/${sourceStream.toLowerCase()}?signal=${queryValue}`;
      await expect(sendOTLPSpan(`https://example.ingest.monitor.azure.com${sourcePath}`, { resourceMetrics: [] }, { skipJSONL: true, signal, maxRetries: 0 })).resolves.toBe(true);
      expect(mockFetch.mock.calls.at(-1)[0]).toBe(`https://example.ingest.monitor.azure.com/dcr-test/streams/Microsoft-OTLP-${destinationStream}/otlp/v1/${signal}?signal=${queryValue}`);
    }
  });

  it("keeps non-Azure signal paths and query strings unchanged", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);
    vi.stubEnv("GH_AW_OTEL_METRICS", "true");

    await sendOTLPSpan("https://collector.example/custom/v1/traces?tenant=acme", { resourceSpans: [] }, { skipJSONL: true, signal: "traces" });
    await sendOTLPSpan("https://collector.example/custom/v1/traces?tenant=acme", { resourceLogs: [] }, { skipJSONL: true, signal: "logs" });
    await sendOTLPSpan("https://collector.example/custom/v1/traces?tenant=acme", { resourceMetrics: [] }, { skipJSONL: true, signal: "metrics" });

    expect(mockFetch.mock.calls.map(([url]) => url)).toEqual(["https://collector.example/custom/v1/traces?tenant=acme", "https://collector.example/custom/v1/logs?tenant=acme", "https://collector.example/custom/v1/metrics?tenant=acme"]);
  });

  it("rejects fetch redirects instead of following them with bearer Authorization", async () => {
    const redirectError = new TypeError("fetch failed", { cause: Object.assign(new Error("redirect mode is error"), { code: "ERR_INVALID_REDIRECT" }) });
    const mockFetch = vi.fn().mockRejectedValue(redirectError);
    vi.stubGlobal("fetch", mockFetch);
    process.env.OTEL_EXPORTER_OTLP_HEADERS = "Authorization=Bearer%20test-token";
    const warn = vi.spyOn(global.core, "warning").mockImplementation(() => {});

    await expect(sendOTLPSpan("https://collector.example", { resourceSpans: [] }, { skipJSONL: true })).resolves.toBe(false);

    expect(mockFetch).toHaveBeenCalledOnce();
    expect(mockFetch.mock.calls[0][1].redirect).toBe("error");
    expect(warn).toHaveBeenCalledWith("OTLP export redirect rejected; configure the collector URL directly");
  });

  it("preserves normal fetch redirect behavior without bearer Authorization", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    await expect(sendOTLPSpan("https://collector.example", { resourceSpans: [] }, { skipJSONL: true })).resolves.toBe(true);

    expect(mockFetch.mock.calls[0][1].redirect).toBe("follow");
  });

  it("uses per-endpoint headers (not global OTEL_EXPORTER_OTLP_HEADERS)", async () => {
    process.env.OTEL_EXPORTER_OTLP_HEADERS = "X-Global=global";
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    const payload = buildOTLPPayload({
      traceId: "a".repeat(32),
      spanId: "b".repeat(16),
      spanName: "test.span",
      startMs: 1000,
      endMs: 2000,
      serviceName: "gh-aw",
      attributes: [],
    });

    await sendOTLPToAllEndpoints(
      [
        { url: "https://primary.example.com:4317", headers: "Authorization=Bearer tok1" },
        { url: "https://secondary.example.com:4317", headers: "Authorization=Bearer tok2" },
      ],
      payload,
      { skipJSONL: true }
    );

    expect(mockFetch).toHaveBeenCalledTimes(2);
    const call1 = mockFetch.mock.calls.find(c => c[0].includes("primary"));
    const call2 = mockFetch.mock.calls.find(c => c[0].includes("secondary"));
    expect(call1[1].headers["Authorization"]).toBe("Bearer tok1");
    expect(call2[1].headers["Authorization"]).toBe("Bearer tok2");
    // Global header should NOT be included since per-endpoint headers override it.
    expect(call1[1].headers["X-Global"]).toBeUndefined();
  });

  it("continues to other endpoints when one fails", async () => {
    let callCount = 0;
    const mockFetch = vi.fn().mockImplementation(url => {
      callCount++;
      if (url.includes("primary")) {
        return Promise.reject(new Error("connection refused"));
      }
      return Promise.resolve({ ok: true, status: 200, statusText: "OK" });
    });
    vi.stubGlobal("fetch", mockFetch);

    const payload = buildOTLPPayload({
      traceId: "a".repeat(32),
      spanId: "b".repeat(16),
      spanName: "test.span",
      startMs: 1000,
      endMs: 2000,
      serviceName: "gh-aw",
      attributes: [],
    });

    // Should not throw even if one endpoint fails.
    await expect(sendOTLPToAllEndpoints([{ url: "https://primary.example.com:4317" }, { url: "https://secondary.example.com:4317" }], payload, { skipJSONL: true, maxRetries: 0 })).resolves.toEqual([false, true]);

    // Both endpoints were attempted.
    expect(mockFetch).toHaveBeenCalledTimes(2);
  });

  it("is a no-op when endpoints array is empty", async () => {
    const mockFetch = vi.fn();
    vi.stubGlobal("fetch", mockFetch);

    const payload = buildOTLPPayload({
      traceId: "a".repeat(32),
      spanId: "b".repeat(16),
      spanName: "test.span",
      startMs: 1000,
      endMs: 2000,
      serviceName: "gh-aw",
      attributes: [],
    });

    await sendOTLPToAllEndpoints([], payload, { skipJSONL: true });
    expect(mockFetch).not.toHaveBeenCalled();
  });
});

// ---------------------------------------------------------------------------
// resolveEngineId
// ---------------------------------------------------------------------------

describe("resolveEngineId", () => {
  const savedEnv = {};

  beforeEach(() => {
    savedEnv.GH_AW_INFO_ENGINE_ID = process.env.GH_AW_INFO_ENGINE_ID;
    delete process.env.GH_AW_INFO_ENGINE_ID;
  });

  afterEach(() => {
    if (savedEnv.GH_AW_INFO_ENGINE_ID !== undefined) {
      process.env.GH_AW_INFO_ENGINE_ID = savedEnv.GH_AW_INFO_ENGINE_ID;
    } else {
      delete process.env.GH_AW_INFO_ENGINE_ID;
    }
  });

  it("returns engine_id from awInfo when set", () => {
    expect(resolveEngineId({ engine_id: "claude" })).toBe("claude");
  });

  it("falls back to context.engine_id when awInfo.engine_id is absent", () => {
    expect(resolveEngineId({ context: { engine_id: "copilot" } })).toBe("copilot");
  });

  it("falls back to env var when both awInfo fields are absent", () => {
    process.env.GH_AW_INFO_ENGINE_ID = "codex";
    expect(resolveEngineId({})).toBe("codex");
  });

  it("prefers awInfo.engine_id over context.engine_id", () => {
    expect(resolveEngineId({ engine_id: "claude", context: { engine_id: "copilot" } })).toBe("claude");
  });

  it("prefers context.engine_id over env var", () => {
    process.env.GH_AW_INFO_ENGINE_ID = "codex";
    expect(resolveEngineId({ context: { engine_id: "copilot" } })).toBe("copilot");
  });

  it("returns empty string when no source provides engine_id", () => {
    expect(resolveEngineId({})).toBe("");
  });

  it("ignores whitespace-only awInfo.engine_id and falls back to context", () => {
    expect(resolveEngineId({ engine_id: "  ", context: { engine_id: "gemini" } })).toBe("gemini");
  });
});

// ---------------------------------------------------------------------------
// parseOTLPCustomAttributes
// ---------------------------------------------------------------------------

describe("parseOTLPCustomAttributes", () => {
  const savedEnv = {};

  beforeEach(() => {
    savedEnv.GH_AW_OTLP_ATTRIBUTES = process.env.GH_AW_OTLP_ATTRIBUTES;
    delete process.env.GH_AW_OTLP_ATTRIBUTES;
  });

  afterEach(() => {
    if (savedEnv.GH_AW_OTLP_ATTRIBUTES !== undefined) {
      process.env.GH_AW_OTLP_ATTRIBUTES = savedEnv.GH_AW_OTLP_ATTRIBUTES;
    } else {
      delete process.env.GH_AW_OTLP_ATTRIBUTES;
    }
  });

  it("returns null when the env var is not set", () => {
    expect(parseOTLPCustomAttributes()).toBeNull();
  });

  it("returns null when the env var is an empty string", () => {
    process.env.GH_AW_OTLP_ATTRIBUTES = "";
    expect(parseOTLPCustomAttributes()).toBeNull();
  });

  it("returns null when the env var is not valid JSON", () => {
    process.env.GH_AW_OTLP_ATTRIBUTES = "not-json";
    expect(parseOTLPCustomAttributes()).toBeNull();
  });

  it("returns null when the env var is a JSON array", () => {
    process.env.GH_AW_OTLP_ATTRIBUTES = '["a","b"]';
    expect(parseOTLPCustomAttributes()).toBeNull();
  });

  it("returns null when the env var is JSON null", () => {
    process.env.GH_AW_OTLP_ATTRIBUTES = "null";
    expect(parseOTLPCustomAttributes()).toBeNull();
  });

  it("returns the parsed object when the env var is a valid JSON object", () => {
    process.env.GH_AW_OTLP_ATTRIBUTES = JSON.stringify({
      "langfuse.session.id": "my-session",
      "langfuse.user.id": "my-user",
    });
    const result = parseOTLPCustomAttributes();
    expect(result).toEqual({
      "langfuse.session.id": "my-session",
      "langfuse.user.id": "my-user",
    });
  });
});

// ---------------------------------------------------------------------------
// buildCustomOTLPAttributes
// ---------------------------------------------------------------------------

describe("buildCustomOTLPAttributes", () => {
  const savedEnv = {};

  beforeEach(() => {
    savedEnv.GH_AW_OTLP_ATTRIBUTES = process.env.GH_AW_OTLP_ATTRIBUTES;
    delete process.env.GH_AW_OTLP_ATTRIBUTES;
  });

  afterEach(() => {
    if (savedEnv.GH_AW_OTLP_ATTRIBUTES !== undefined) {
      process.env.GH_AW_OTLP_ATTRIBUTES = savedEnv.GH_AW_OTLP_ATTRIBUTES;
    } else {
      delete process.env.GH_AW_OTLP_ATTRIBUTES;
    }
  });

  it("returns an empty array when GH_AW_OTLP_ATTRIBUTES is not set", () => {
    expect(buildCustomOTLPAttributes()).toEqual([]);
  });

  it("returns static attribute values as-is", () => {
    process.env.GH_AW_OTLP_ATTRIBUTES = JSON.stringify({
      "langfuse.session.id": "my-session",
      "langfuse.user.id": "my-user",
    });
    const result = buildCustomOTLPAttributes();
    expect(result).toContainEqual({ key: "langfuse.session.id", value: { stringValue: "my-session" } });
    expect(result).toContainEqual({ key: "langfuse.user.id", value: { stringValue: "my-user" } });
  });

  it("omits custom attributes whose value is an empty string", () => {
    process.env.GH_AW_OTLP_ATTRIBUTES = JSON.stringify({
      "my.attr": "",
    });
    const result = buildCustomOTLPAttributes();
    expect(result).toHaveLength(0);
  });

  it("preserves static attribute values", () => {
    process.env.GH_AW_OTLP_ATTRIBUTES = JSON.stringify({
      "deployment.environment": "production",
    });
    const result = buildCustomOTLPAttributes();
    expect(result).toContainEqual({ key: "deployment.environment", value: { stringValue: "production" } });
  });
});

// ---------------------------------------------------------------------------
// sendJobSetupSpan – custom attributes integration
// ---------------------------------------------------------------------------

describe("sendJobSetupSpan custom attributes", () => {
  const savedEnv = {};
  const envKeys = ["GH_AW_OTLP_ENDPOINTS", "GH_AW_OTLP_ATTRIBUTES", "GITHUB_RUN_ID", "GITHUB_RUN_ATTEMPT", "GITHUB_ACTOR", "GITHUB_REPOSITORY", "GH_AW_SETUP_AW_CONTEXT"];
  let mkdirSpy, appendSpy;

  beforeEach(() => {
    vi.stubGlobal("fetch", vi.fn());
    for (const k of envKeys) {
      savedEnv[k] = process.env[k];
      delete process.env[k];
    }
    mkdirSpy = vi.spyOn(fs, "mkdirSync").mockImplementation(() => {});
    appendSpy = vi.spyOn(fs, "appendFileSync").mockImplementation(() => {});
  });

  afterEach(() => {
    vi.unstubAllGlobals();
    for (const k of envKeys) {
      if (savedEnv[k] !== undefined) {
        process.env[k] = savedEnv[k];
      } else {
        delete process.env[k];
      }
    }
    mkdirSpy.mockRestore();
    appendSpy.mockRestore();
  });

  it("emits langfuse.session.id and langfuse.user.id when configured via GH_AW_OTLP_ATTRIBUTES", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://langfuse.example.com" }]);
    process.env.GITHUB_ACTOR = "octocat";
    process.env.GITHUB_RUN_ID = "99001122";
    process.env.GITHUB_RUN_ATTEMPT = "1";
    process.env.GH_AW_SETUP_AW_CONTEXT = JSON.stringify({
      episode_id: "99001122-1:owner/repo/.github/workflows/test.lock.yml@refs/heads/main",
    });
    process.env.GH_AW_OTLP_ATTRIBUTES = JSON.stringify({
      "langfuse.session.id": "my-session-id",
      "session.id": "my-session-id",
      "langfuse.user.id": "my-user-id",
      "user.id": "my-user-id",
    });

    const readFileSpy = vi.spyOn(fs, "readFileSync").mockImplementation(() => {
      throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
    });

    await sendJobSetupSpan();
    readFileSpy.mockRestore();

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const span = body.resourceSpans[0].scopeSpans[0].spans[0];
    const attrMap = Object.fromEntries(span.attributes.map(a => [a.key, a.value.stringValue]));

    expect(attrMap["langfuse.session.id"]).toBe("my-session-id");
    expect(attrMap["session.id"]).toBe("my-session-id");
    expect(attrMap["langfuse.user.id"]).toBe("my-user-id");
    expect(attrMap["user.id"]).toBe("my-user-id");
  });
});

// ---------------------------------------------------------------------------
// sendJobConclusionSpan – custom attributes integration
// ---------------------------------------------------------------------------

describe("sendJobConclusionSpan custom attributes", () => {
  const savedEnv = {};
  const envKeys = ["GH_AW_OTLP_ENDPOINTS", "GH_AW_OTLP_ATTRIBUTES", "GITHUB_RUN_ID", "GITHUB_RUN_ATTEMPT", "GITHUB_ACTOR", "GITHUB_REPOSITORY", "GITHUB_AW_OTEL_TRACE_ID", "GITHUB_AW_OTEL_PARENT_SPAN_ID", "GH_AW_AGENT_CONCLUSION"];
  let mkdirSpy, appendSpy;

  beforeEach(() => {
    vi.stubGlobal("fetch", vi.fn());
    for (const k of envKeys) {
      savedEnv[k] = process.env[k];
      delete process.env[k];
    }
    mkdirSpy = vi.spyOn(fs, "mkdirSync").mockImplementation(() => {});
    appendSpy = vi.spyOn(fs, "appendFileSync").mockImplementation(() => {});
  });

  afterEach(() => {
    vi.unstubAllGlobals();
    for (const k of envKeys) {
      if (savedEnv[k] !== undefined) {
        process.env[k] = savedEnv[k];
      } else {
        delete process.env[k];
      }
    }
    mkdirSpy.mockRestore();
    appendSpy.mockRestore();
  });

  it("emits langfuse.session.id and langfuse.user.id on conclusion spans when configured", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);

    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://langfuse.example.com" }]);
    process.env.GITHUB_ACTOR = "monalisa";
    process.env.GITHUB_RUN_ID = "88002233";
    process.env.GITHUB_RUN_ATTEMPT = "1";
    process.env.GITHUB_AW_OTEL_TRACE_ID = "a".repeat(32);
    process.env.GH_AW_OTLP_ATTRIBUTES = JSON.stringify({
      "langfuse.session.id": "my-session-id",
      "langfuse.user.id": "my-user-id",
    });

    const readFileSpy = vi.spyOn(fs, "readFileSync").mockImplementation(filePath => {
      if (String(filePath).includes("aw_info.json")) {
        return JSON.stringify({
          context: {
            episode_id: "88002233-1:owner/repo/.github/workflows/test.lock.yml@refs/heads/main",
          },
        });
      }
      throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
    });

    await sendJobConclusionSpan("gh-aw.agent.conclusion");
    readFileSpy.mockRestore();

    const body = JSON.parse(mockFetch.mock.calls[0][1].body);
    const span = body.resourceSpans[0].scopeSpans[0].spans[0];
    const attrMap = Object.fromEntries(span.attributes.map(a => [a.key, a.value.stringValue]));

    expect(attrMap["langfuse.session.id"]).toBe("my-session-id");
    expect(attrMap["langfuse.user.id"]).toBe("my-user-id");
  });
});

// ---------------------------------------------------------------------------
// sendJobConclusionSpan — no OTLP metric emission
// ---------------------------------------------------------------------------

describe("sendJobConclusionSpan does not emit OTLP metrics", () => {
  let readFileSpy;
  let statSpy;

  beforeEach(() => {
    vi.resetModules();
    process.env.INPUT_JOB_NAME = "agent";
    process.env.GH_AW_AGENT_CONCLUSION = "success";
    delete process.env.GH_AW_OTEL_METRICS;
    readFileSpy = vi.spyOn(fs, "readFileSync");
    statSpy = vi.spyOn(fs, "statSync").mockImplementation(() => {
      throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
    });
    readFileSpy.mockImplementation(filePath => {
      if (filePath === "/tmp/gh-aw/agent_usage.json") {
        return JSON.stringify({ input_tokens: 1000, output_tokens: 200, ai_credits: 0.5 });
      }
      throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
    });
  });

  afterEach(() => {
    vi.unstubAllGlobals();
    readFileSpy.mockRestore();
    statSpy.mockRestore();
    delete process.env.INPUT_JOB_NAME;
    delete process.env.GH_AW_AGENT_CONCLUSION;
    delete process.env.GH_AW_OTEL_METRICS;
    delete process.env.GH_AW_AIC;
    delete process.env.GH_AW_OTLP_ENDPOINTS;
  });

  it("does not send a /v1/metrics POST when aiCredits > 0", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);
    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);

    await sendJobConclusionSpan("gh-aw.agent.conclusion", { startMs: 1_700_000_000_000 });

    const metricsCalls = mockFetch.mock.calls.filter(([url]) => url.includes("/v1/metrics"));
    expect(metricsCalls.length).toBe(0);

    const traceCalls = mockFetch.mock.calls.filter(([url]) => url.includes("/v1/traces"));
    expect(traceCalls.length).toBeGreaterThan(0);
  });

  it("does not send a /v1/metrics POST when aiCredits is 0", async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);
    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    readFileSpy.mockImplementation(filePath => {
      if (filePath === "/tmp/gh-aw/agent_usage.json") {
        return JSON.stringify({ input_tokens: 0, output_tokens: 0, ai_credits: 0 });
      }
      throw Object.assign(new Error("ENOENT"), { code: "ENOENT" });
    });

    await sendJobConclusionSpan("gh-aw.agent.conclusion", { startMs: 1_700_000_000_000 });

    const metricsCalls = mockFetch.mock.calls.filter(([url]) => url.includes("/v1/metrics"));
    expect(metricsCalls.length).toBe(0);

    const traceCalls = mockFetch.mock.calls.filter(([url]) => url.includes("/v1/traces"));
    expect(traceCalls.length).toBeGreaterThan(0);
  });

  it("does not send a /v1/metrics POST for non-agent jobs", async () => {
    process.env.INPUT_JOB_NAME = "conclusion";
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, status: 200, statusText: "OK" });
    vi.stubGlobal("fetch", mockFetch);
    process.env.GH_AW_OTLP_ENDPOINTS = JSON.stringify([{ url: "https://traces.example.com" }]);
    process.env.GH_AW_AIC = "0.5";

    await sendJobConclusionSpan("gh-aw.conclusion", { startMs: 1_700_000_000_000 });

    const metricsCalls = mockFetch.mock.calls.filter(([url]) => url.includes("/v1/metrics"));
    expect(metricsCalls.length).toBe(0);

    const traceCalls = mockFetch.mock.calls.filter(([url]) => url.includes("/v1/traces"));
    expect(traceCalls.length).toBeGreaterThan(0);
  });
});
