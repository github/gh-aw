import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { summary as actionsSummary } from "@actions/core";
import fs from "fs";
import os from "os";
import path from "path";
import { createRequire } from "module";

const req = createRequire(import.meta.url);
const { main } = req("./generate_usage_artifacts.cjs");
const { writeDetectionUsageResult } = req("./generate_usage_activity_summary.cjs");
const { main: generateUnifiedSession } = req("./unified_session.cjs");
const { generateCopilotCliStyleSummary } = req("./log_parser_shared.cjs");

describe("generate_usage_artifacts.cjs", () => {
  let tempDirectory;
  let previousEnv;
  let previousCore;

  beforeEach(() => {
    previousEnv = { ...process.env };
    previousCore = global.core;
    delete process.env.GH_AW_UAS_FILE_NAME;
  });

  afterEach(() => {
    process.env = previousEnv;
    global.core = previousCore;
    vi.restoreAllMocks();
    if (tempDirectory) {
      fs.rmSync(tempDirectory, { recursive: true, force: true });
      tempDirectory = undefined;
    }
  });

  it("renders the persisted unified session after the preceding generator finishes assembling its inputs", async () => {
    tempDirectory = fs.mkdtempSync(path.join(os.tmpdir(), "usage-artifacts-"));
    const usageDirectory = path.join(tempDirectory, "usage");
    const sessionPath = path.join(usageDirectory, "aw_session.jsonl");
    const summaryPath = path.join(tempDirectory, "step-summary.md");
    const detectionDirectory = path.join(tempDirectory, "threat-detection");
    process.env.RUNNER_TEMP = tempDirectory;
    process.env.GH_AW_UAS_FILE_NAME = "call-123-uas.jsonl";
    process.env.GITHUB_STEP_SUMMARY = summaryPath;
    process.env.GH_AW_SECRET_NAMES = "ASSEMBLY_TEST";
    process.env.SECRET_ASSEMBLY_TEST = "assembly-secret-fixture";
    process.env.GH_AW_JOB_RESULTS = JSON.stringify({ agent: { result: "failure", outputs: { private: "PRIVATE_JOB_OUTPUT" } } });
    process.env.GH_AW_JOB_DURATIONS = JSON.stringify({ agent: 1234 });
    process.env.GH_AW_DETECTION_JOB_RESULT = "success";
    process.env.GH_AW_DETECTION_CONCLUSION = "warning";
    process.env.GH_AW_DETECTION_REASON = "threat_detected";
    fs.writeFileSync(path.join(tempDirectory, "agent-session.jsonl"), JSON.stringify({ type: "assistant.message", data: { content: "Finished assembly-secret-fixture" } }) + "\n");
    fs.mkdirSync(detectionDirectory);
    fs.writeFileSync(path.join(detectionDirectory, "detection.log"), 'THREAT_DETECTION_RESULT:{"prompt_injection":true,"secret_leak":false,"malicious_patch":false,"reasons":["PRIVATE_DETECTOR_REASON"]}\n');

    const core = {
      setOutput: vi.fn(),
      summary: new actionsSummary.constructor(),
      info: vi.fn(message => {
        if (!message.startsWith("=== Unified session ===")) return;
        const persisted = fs.readFileSync(sessionPath, "utf8");
        expect(persisted).not.toContain("assembly-secret-fixture");
        expect(persisted).not.toContain("PRIVATE_DETECTOR_REASON");
        const events = persisted.trim().split("\n").map(JSON.parse);
        expect(events[0].type).toBe("session.format");
        expect(events.filter(event => event.type === "detection.result")).toEqual([
          {
            type: "detection.result",
            data: { jobResult: "success", conclusion: "warning", reason: "threat_detected", promptInjection: true, secretLeak: false, maliciousPatch: false },
            provenance: { component: "detection", phase: "detection", path: "usage/detection/detection_result.json", index: 0 },
          },
        ]);
        expect(events.some(event => event.type === "session.collection")).toBe(true);
        expect(fs.existsSync(`${sessionPath}.tmp`)).toBe(false);
      }),
      warning: vi.fn(message => {
        throw new Error(message);
      }),
    };
    global.core = core;
    await main({
      core,
      usageDirectory,
      generateSummary: async () => {
        await Promise.resolve();
        writeDetectionUsageResult(detectionDirectory, path.join(usageDirectory, "detection", "detection_result.json"));
      },
      generateSession: options => generateUnifiedSession({ ...options, rootDir: tempDirectory }),
    });

    expect(core.setOutput).toHaveBeenCalledExactlyOnceWith("uas_path", expect.any(String));
    const [, downloadPath] = core.setOutput.mock.calls[0];
    expect(path.basename(downloadPath)).toBe("call-123-uas.jsonl");
    expect(fs.readFileSync(downloadPath)).toEqual(fs.readFileSync(sessionPath));
    const events = fs.readFileSync(sessionPath, "utf8").trim().split("\n").map(JSON.parse);
    const summary = fs.readFileSync(summaryPath, "utf8");
    expect(summary.startsWith(`\n${generateCopilotCliStyleSummary(events)}\n`)).toBe(true);
    const graderSummary = summary.slice(summary.indexOf("<h3>Grader results</h3>"));
    const [visible, unavailable] = graderSummary.split(/<details><summary>Unavailable grader results \(\d+\)<\/summary>/);
    expect(visible).toContain("<h3>Grader results</h3>");
    expect(visible).toContain("<table><tr><th>Status</th><th>Grader</th><th>Source</th><th>Value</th><th>Unit</th></tr>");
    expect(visible).toContain("<td>Tool Failure Count</td>");
    expect(visible).not.toContain("<td>Tool Success Rate</td>");
    expect(visible).not.toContain("<td>Peak Context Tokens</td>");
    expect(unavailable).toContain("<td>Unavailable</td><td>Tool Success Rate</td>");
    expect(unavailable).toContain("<td>Unavailable</td><td>Trajectory Efficiency</td>");
    expect(unavailable).toContain("<td>Unavailable</td><td>Peak Context Tokens</td>");
    expect(unavailable.trimEnd()).toMatch(/<\/table>\n<\/details>$/);
    expect(summary).toContain("### Conversation");
    expect(summary).toContain("detection.result jobResult=success conclusion=warning");
    expect(summary).toContain("workflow.job_result jobId=agent result=failure durationMs=1234");
    expect(summary).not.toContain("PRIVATE_JOB_OUTPUT");
    expect(summary).not.toContain("assembly-secret-fixture");
    expect(summary.match(/<summary>Unified session<\/summary>/g)).toHaveLength(1);
    expect(core.info).toHaveBeenCalledWith(expect.stringContaining("=== Unified session ==="));
    expect(core.warning).not.toHaveBeenCalled();
    const graderOutput = JSON.parse(fs.readFileSync(path.join(usageDirectory, "graders", "grader_results.json"), "utf8"));
    expect(graderOutput.results).toContainEqual(expect.objectContaining({ id: "peak-context-tokens", status: "unavailable", value: null }));
    expect(graderOutput.results).toContainEqual(expect.objectContaining({ id: "tool-success-rate", status: "unavailable", value: null, message: "no tool calls recorded" }));
    expect(graderOutput.results).toContainEqual(expect.objectContaining({ id: "trajectory-efficiency", status: "unavailable", value: null, message: "no tool calls recorded" }));
    expect(graderOutput.results.some(result => result.id === "trajectory-ndtw")).toBe(false);
    expect(events.some(event => event.type === "grader.result" && event.provenance.phase === "conclusion")).toBe(true);
  });

  it("warns on generator failures and still lists usage files", async () => {
    tempDirectory = fs.mkdtempSync(path.join(os.tmpdir(), "usage-artifacts-"));
    fs.mkdirSync(path.join(tempDirectory, "nested"));
    fs.writeFileSync(path.join(tempDirectory, "nested", "session.jsonl"), "");
    fs.writeFileSync(path.join(tempDirectory, "summary.json"), "");

    process.env.RUNNER_TEMP = tempDirectory;
    process.env.GH_AW_UAS_FILE_NAME = "uas.jsonl";
    fs.writeFileSync(path.join(tempDirectory, "aw_session.jsonl"), "stale session");
    const core = { info: vi.fn(), warning: vi.fn(), setOutput: vi.fn() };
    const generateSummary = vi.fn().mockRejectedValue(new Error("summary failed"));
    const generateSession = vi.fn().mockRejectedValue("session failed");

    await main({
      core,
      generateSummary,
      generateSession,
      usageDirectory: tempDirectory,
    });

    expect(generateSummary).toHaveBeenCalledOnce();
    expect(generateSession).toHaveBeenCalledOnce();
    expect(core.warning).toHaveBeenCalledWith("Unable to generate usage activity summary: summary failed");
    expect(core.warning).toHaveBeenCalledWith("Unable to generate unified session: session failed");
    expect(core.setOutput).not.toHaveBeenCalled();
    expect(core.info.mock.calls.map(([file]) => file)).toEqual([path.join(tempDirectory, "aw_session.jsonl"), path.join(tempDirectory, "nested", "session.jsonl"), path.join(tempDirectory, "summary.json")]);
  });

  it("stages the hash-prefixed fallback session artifact", async () => {
    tempDirectory = fs.mkdtempSync(path.join(os.tmpdir(), "usage-artifacts-"));
    const usageDirectory = path.join(tempDirectory, "usage");
    const sessionPath = path.join(usageDirectory, "aw_session.jsonl");
    fs.mkdirSync(usageDirectory);
    fs.writeFileSync(sessionPath, "redacted session");
    process.env.RUNNER_TEMP = tempDirectory;
    process.env.GH_AW_UAS_FILE_NAME = "deadbeef-uas.jsonl";
    const core = { info: vi.fn(), warning: vi.fn(), setOutput: vi.fn() };

    await main({
      core,
      usageDirectory,
      generateSummary: vi.fn(),
      generateSession: ({ onSessionWritten }) => onSessionWritten(sessionPath),
    });

    expect(path.basename(core.setOutput.mock.calls[0][1])).toBe("deadbeef-uas.jsonl");
    expect(core.warning).not.toHaveBeenCalled();
  });

  it.each([
    ["a symlinked source", "uas.jsonl", true, "source must be a regular file"],
    ["a path outside the staging directory", "../uas.jsonl", false, "Invalid unified session artifact filename"],
  ])("does not publish %s", async (_name, fileName, symlink, warning) => {
    tempDirectory = fs.mkdtempSync(path.join(os.tmpdir(), "usage-artifacts-"));
    const usageDirectory = path.join(tempDirectory, "usage");
    fs.mkdirSync(usageDirectory);
    const sessionPath = path.join(usageDirectory, "aw_session.jsonl");
    const outside = path.join(tempDirectory, "outside.jsonl");
    fs.writeFileSync(outside, "not a redacted session");
    if (symlink) fs.symlinkSync(outside, sessionPath);
    else fs.writeFileSync(sessionPath, "session");
    process.env.RUNNER_TEMP = tempDirectory;
    process.env.GH_AW_UAS_FILE_NAME = fileName;
    const core = { info: vi.fn(), warning: vi.fn(), setOutput: vi.fn() };
    await main({
      core,
      usageDirectory,
      generateSummary: vi.fn(),
      generateSession: ({ onSessionWritten }) => onSessionWritten(sessionPath),
    });
    expect(core.setOutput).not.toHaveBeenCalled();
    expect(core.warning).toHaveBeenCalledWith(expect.stringContaining(warning));
  });

  it("reports a contextual error when the usage directory cannot be read", async () => {
    tempDirectory = fs.mkdtempSync(path.join(os.tmpdir(), "usage-artifacts-"));
    const missingDirectory = path.join(tempDirectory, "missing");

    await expect(
      main({
        core: { info: vi.fn(), warning: vi.fn() },
        generateSummary: vi.fn(),
        generateSession: vi.fn(),
        usageDirectory: missingDirectory,
      })
    ).rejects.toThrow(`Failed to read usage artifact directory ${missingDirectory}`);
  });
});
