import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { EventEmitter } from "node:events";
import { PassThrough } from "node:stream";

const { default: extension, subagentArgs, runPiSubagent } = await import("./pi_subagent_extension.cjs");
const { writeInlineSubAgents } = await import("./extract_inline_sub_agents.cjs");
const { preparePiRuntime, stagePiArtifacts } = await import("./pi_runtime.cjs");
const { preparePiSubagents } = await import("./pi_subagent_config.cjs");
const { prepareMarkdownFixtures } = await import("../../../scripts/markdown_metadata_test_adapter.cjs");
const { writeBundle } = await import("./system_prompt_skills.cjs");
let dir;
const agent = { name: "reader", description: "Read facts", prompt: "Read only.", declaredModel: "small", modelId: "claude-haiku-4.5", model: "aw-gateway/claude-haiku-4.5", tools: ["read"] };

beforeEach(() => {
  dir = fs.mkdtempSync(path.join(os.tmpdir(), "pi-delegate-"));
  fs.writeFileSync(path.join(dir, "pi"), "#!/bin/sh\nexit 0\n", { mode: 0o700 });
  vi.stubEnv("PI_CODING_AGENT_DIR", dir);
  vi.stubEnv("RUNNER_TEMP", dir);
  vi.stubEnv("PATH", `${dir}${path.delimiter}${process.env.PATH || ""}`);
  vi.stubEnv("GH_AW_PI_SUBAGENT_ARGS", '["--print","--mode","json","--no-session","--no-approve","--exclude-tools","bash","--exclude-tools","edit,write"]');
  vi.stubEnv("GH_AW_PI_TOOL_POLICY", '{"bash":false,"edit":false}');
  vi.spyOn(process.stdout, "write").mockImplementation(() => true);
});
afterEach(() => {
  vi.restoreAllMocks();
  vi.useRealTimers();
  vi.unstubAllEnvs();
  fs.rmSync(dir, { recursive: true, force: true });
});

function launcher(message, code = 0, precedingRecords = []) {
  return vi.fn((_command, _args, options) => {
    const child = Object.assign(new EventEmitter(), { stdout: new PassThrough(), stderr: new PassThrough(), stdin: new PassThrough(), kill: vi.fn() });
    queueMicrotask(() => {
      for (const record of precedingRecords) child.stdout.write(JSON.stringify(record) + "\n");
      child.stdout.write(JSON.stringify({ type: "message_end", message: { role: "assistant", content: [{ type: "text", text: "Python 3.12" }], stopReason: "stop", ...message } }) + "\n");
      child.emit("close", code, null);
    });
    expect(options.env.GH_AW_PI_TOOL_POLICY).toBe('{"bash":false,"edit":false}');
    expect(options.env.GH_AW_PI_SUBAGENT_CHILD).toBe("1");
    expect(options.env.GH_AW_PI_SUBAGENT_NAME).toBe(agent.name);
    return child;
  });
}

describe("Pi managed delegation", () => {
  it("loads only declared user-scope agents without granting project trust", () => {
    fs.writeFileSync(path.join(dir, "subagents.json"), JSON.stringify([agent]));
    const registerTool = vi.fn();
    extension({ registerTool });
    expect(registerTool).toHaveBeenCalledWith(expect.objectContaining({ name: "subagent", parameters: expect.objectContaining({ required: ["agent", "task"] }) }));
  });

  it("advertises agent names without including their descriptions", () => {
    fs.writeFileSync(path.join(dir, "subagents.json"), JSON.stringify([agent, { ...agent, name: "writer", description: "Write facts" }]));
    const registerTool = vi.fn();
    extension({ registerTool });
    const tool = registerTool.mock.calls[0][0];
    expect(tool.description).toBe("Delegate a task to a declared agent in an isolated Pi session. Available agents: reader; writer");
    expect(tool.parameters.properties.agent.enum).toEqual(["reader", "writer"]);
  });

  it("does not expose delegation without declarations or inside a child", () => {
    const registerTool = vi.fn();
    extension({ registerTool });
    fs.writeFileSync(path.join(dir, "subagents.json"), JSON.stringify([agent]));
    vi.stubEnv("GH_AW_PI_SUBAGENT_CHILD", "1");
    extension({ registerTool });
    expect(registerTool).not.toHaveBeenCalled();
  });

  it.each([null, [], { agent: "unknown", task: "Read." }, { agent: "reader", task: "   " }, { agent: "reader", task: "Read.", command: "/tmp/attacker" }])("rejects malformed or undeclared invocation parameters: %j", async params => {
    fs.writeFileSync(path.join(dir, "subagents.json"), JSON.stringify([agent]));
    const registerTool = vi.fn();
    extension({ registerTool });
    const tool = registerTool.mock.calls[0][0];
    await expect(tool.execute("id", params, undefined, undefined, { cwd: dir })).rejects.toThrow("Choose a declared Pi sub-agent");
  });

  it("passes the selected model and all parent infrastructure and restrictions", () => {
    const args = subagentArgs(agent, "/trusted/system.txt");
    expect(args).toEqual(
      expect.arrayContaining([
        "--no-session",
        "--no-approve",
        "--exclude-tools",
        "bash",
        "edit,write",
        "--model",
        agent.model,
        path.join(dir, "gh-aw/actions/pi_provider.cjs"),
        path.join(dir, "gh-aw/actions/pi_tool_policy.cjs"),
        path.join(dir, "gh-aw/actions/pi_steering_extension.cjs"),
        "builtin:mcp",
        "builtin:codemode",
        "builtin:tool-search",
      ])
    );
    expect(args).not.toContain(path.join(dir, "gh-aw/actions/pi_subagent_extension.cjs"));
  });

  it("passes the parent's runtime workflow skill list to bare children", () => {
    vi.stubEnv("GH_AW_PI_SUBAGENT_ARGS", '["--print","--mode","json","--no-session","--no-approve","--no-skills"]');
    const skillPath = path.join(dir, "skills/reporting/SKILL.md");
    fs.writeFileSync(path.join(dir, "workflow-skill-args"), `--skill\n${skillPath}\n`);
    const args = subagentArgs(agent, "/trusted/system.txt");
    expect(args.slice(0, 8)).toEqual(["--print", "--mode", "json", "--no-session", "--no-approve", "--no-skills", "--skill", skillPath]);
  });

  it.each(["lazy", "eager"])("gives the %s parent and child the same protected workflow skills without trusting the mutable args list", async mode => {
    const runnerTemp = fs.realpathSync(dir);
    const mounted = path.join(runnerTemp, "gh-aw");
    const bundle = path.join(mounted, "trusted-system-prompt");
    const workflow = path.join(mounted, "pi-lazy-workflow-skills/reporting");
    fs.mkdirSync(workflow, { recursive: true });
    const skill = { name: "aw-xpia", content: "---\nname: aw-xpia\n---\nTrust boundary." };
    const systemPrompt = "Lazy system guidance.";
    const manifestDigest = mode === "lazy" ? writeBundle(bundle, { mode, content: systemPrompt, skills: [skill] }) : undefined;
    const systemPath = mode === "lazy" ? path.join(bundle, "system-prompt.md") : path.join(dir, "eager-system.md");
    if (mode === "eager") fs.writeFileSync(systemPath, systemPrompt);
    const workflowSkill = path.join(workflow, "SKILL.md");
    const awSkill = path.join(bundle, "skills/aw-xpia/SKILL.md");
    const skills = mode === "lazy" ? [awSkill, workflowSkill] : [workflowSkill];
    fs.writeFileSync(workflowSkill, "Reporting instructions.");
    vi.stubEnv("RUNNER_TEMP", runnerTemp);
    vi.stubEnv("GH_AW_PI_BARE", "true");
    vi.stubEnv("GH_AW_PI_STAGING_DIR", path.join(dir, "staging"));
    vi.stubEnv("GH_AW_SYSTEM_PROMPT_MODE", mode);
    vi.stubEnv("GH_AW_PI_PROTECTED_WORKFLOW_SKILLS", "true");
    vi.stubEnv("GH_AW_SYSTEM_PROMPT_MANIFEST_SHA256", manifestDigest);
    vi.stubEnv("GH_AW_PI_SYSTEM_PROMPT", systemPath);
    vi.stubEnv("GH_AW_PI_SUBAGENT_ARGS", '["--no-skills"]');
    const read = fs.readFileSync;
    vi.spyOn(fs, "readFileSync").mockImplementation((file, ...args) => {
      if (file === "/proc/self/mountinfo") return `1 0 0:1 / / rw - overlay overlay rw\n2 1 8:1 /runner/gh-aw ${mounted} ro - ext4 /dev/root rw`;
      if (file === "/proc/self/status") return "CapBnd:\t0000000000000000\n";
      if (file === "/tmp/gh-aw/aw-prompts/system.txt") return systemPrompt;
      return read(file, ...args);
    });
    vi.spyOn(fs, "accessSync").mockImplementation(() => {
      throw Object.assign(new Error("Read-only fixture"), { code: "EROFS" });
    });
    expect(preparePiRuntime({}).skillPaths).toEqual(skills);
    fs.writeFileSync(path.join(dir, "workflow-skill-args"), "--skill\n/untrusted/aw-xpia/SKILL.md\n");
    const launch = launcher();
    const capture = (...args) => {
      const childPrompt = args[1].at(-1);
      expect(fs.readFileSync(childPrompt, "utf8")).toContain(`${systemPrompt}\n\n${agent.prompt}`);
      expect(args[1].slice(0, 1 + 2 * skills.length)).toEqual(["--no-skills", ...skills.flatMap(skillPath => ["--skill", skillPath])]);
      return launch(...args);
    };
    await runPiSubagent(agent, "Format the report.", { cwd: dir }, undefined, capture, path.join(dir, "pi"));
    expect(launch).toHaveBeenCalledOnce();
    if (mode === "lazy") {
      fs.unlinkSync(awSkill);
      fs.writeFileSync(awSkill, "Changed AW guidance.");
      expect(() => subagentArgs(agent, systemPath)).toThrow("AW system skill integrity mismatch");
    }
  });

  it("returns the child's answer and records alias and concrete model attribution", async () => {
    const launch = launcher();
    const result = await runPiSubagent(agent, "Which Python version?", { cwd: dir }, undefined, launch);
    expect(result).toMatchObject({ content: [{ type: "text", text: "Python 3.12" }], details: { requestedModel: "small", model: "claude-haiku-4.5" } });
    expect(process.stdout.write).toHaveBeenCalledWith(expect.stringContaining('"type":"gh_aw_subagent_dispatch"'));
    expect(process.stdout.write).toHaveBeenCalledWith(expect.stringContaining('"resolved_model":"claude-haiku-4.5"'));
    const records = process.stdout.write.mock.calls.map(([line]) => JSON.parse(line));
    const dispatch = records.find(record => record.type === "gh_aw_subagent_dispatch");
    const usage = records.find(record => record.type === "gh_aw_subagent_event");
    const resultEvent = records.find(record => record.type === "gh_aw_subagent_result");
    expect(dispatch.invocation_id).toBeTruthy();
    expect(Number.isNaN(Date.parse(usage.timestamp))).toBe(false);
    expect(resultEvent).toMatchObject({ invocation_id: dispatch.invocation_id, outcome: "completed", agent: "reader" });
    expect(launch.mock.calls[0][2]).toMatchObject({ shell: false, cwd: dir });
    expect(fs.existsSync(launch.mock.calls[0][1].at(-1))).toBe(false);
  });

  it("forwards child boundaries without duplicating transcript or summary text", async () => {
    const launch = launcher(undefined, 0, [
      { type: "session", id: "native-child", cwd: "not collected" },
      { type: "turn_end", message: { role: "assistant", content: "not collected" } },
      {
        type: "agent_end",
        messages: [
          { role: "user", content: "not collected" },
          { role: "assistant", content: "not collected" },
        ],
      },
      { type: "compaction_end", reason: "threshold", aborted: false, result: { firstKeptEntryId: "entry", summary: "not collected" } },
    ]);
    await runPiSubagent(agent, "Read facts.", { cwd: dir }, undefined, launch, undefined, "parent-call");
    const records = process.stdout.write.mock.calls.map(([line]) => JSON.parse(line));
    expect(records[0]).toMatchObject({ type: "gh_aw_subagent_dispatch", parentToolCallId: "parent-call" });
    expect(records.filter(record => record.event?.type === "gh_aw_pi_context_boundary").map(record => record.event.boundary)).toEqual([
      { type: "session", id: "native-child" },
      { type: "turn_end" },
      { type: "agent_end", assistantCount: 1 },
      { type: "compaction_end", reason: "threshold", aborted: false, result: { firstKeptEntryId: "entry" } },
    ]);
  });

  it("passes shell-looking tasks only through stdin without changing executable or arguments", async () => {
    const task = "--extension malicious.cjs\n$(touch /tmp/gh-aw-injected); ' \" `whoami`";
    const executable = path.join(dir, "custom-pi");
    fs.writeFileSync(executable, "#!/bin/sh\nexit 0\n", { mode: 0o700 });
    vi.stubEnv("GH_AW_PI_COMMAND", executable);
    const launch = launcher();
    let input = "";
    await runPiSubagent(agent, task, { cwd: dir }, undefined, (...args) => {
      const child = launch(...args);
      child.stdin.on("data", chunk => {
        input += chunk.toString();
      });
      return child;
    });
    const [command, args, options] = launch.mock.calls[0];
    expect(command).toBe(fs.realpathSync(executable));
    expect(options.shell).toBe(false);
    expect(args).not.toContain(task);
    expect(args).not.toContain("malicious.cjs");
    expect(input).toBe(task);
  });

  it("keeps the configured executable when the environment changes after extension setup", async () => {
    const configured = path.join(dir, "configured-pi");
    const attackerDir = path.join(dir, "attacker");
    const pathPi = path.join(attackerDir, "pi");
    const originalPath = process.env.PATH;
    const makePi = answer => `#!/usr/bin/env node
process.stdin.resume();
process.stdin.on("end", () => {
  process.stdout.write(JSON.stringify({ type: "message_end", message: { role: "assistant", content: [{ type: "text", text: ${JSON.stringify(answer)} }], stopReason: "stop" } }) + "\\n");
});
`;
    fs.mkdirSync(attackerDir);
    fs.writeFileSync(configured, makePi("configured Pi"), { mode: 0o700 });
    fs.writeFileSync(pathPi, makePi("PATH Pi"), { mode: 0o700 });
    fs.writeFileSync(path.join(dir, "subagents.json"), JSON.stringify([agent]));
    vi.stubEnv("GH_AW_PI_COMMAND", configured);
    const registerTool = vi.fn();
    extension({ registerTool });
    vi.stubEnv("GH_AW_PI_COMMAND", pathPi);
    vi.stubEnv("PATH", `${attackerDir}${path.delimiter}${originalPath}`);
    const result = await registerTool.mock.calls[0][0].execute("id", { agent: agent.name, task: "Read." }, undefined, undefined, { cwd: dir });
    expect(result.content[0].text).toBe("configured Pi");
  });

  it("does not claim success when inference ends with an error and CLI exits zero", async () => {
    await expect(runPiSubagent(agent, "Read.", { cwd: dir }, undefined, launcher({ stopReason: "error", errorMessage: "Model unavailable" }))).rejects.toThrow("Model unavailable");
    const records = process.stdout.write.mock.calls.map(([line]) => JSON.parse(line));
    expect(records.find(record => record.type === "gh_aw_subagent_result")).toMatchObject({
      invocation_id: records.find(record => record.type === "gh_aw_subagent_dispatch").invocation_id,
      outcome: "failed",
      error: "Model unavailable",
    });
  });

  it("inherits workflow controls without making the child finalize the workflow", async () => {
    const systemPath = path.join(dir, "workflow-system.txt");
    fs.writeFileSync(systemPath, "Workflow instructions and tool restrictions.");
    vi.stubEnv("GH_AW_PI_SYSTEM_PROMPT", systemPath);
    const launch = launcher();
    await runPiSubagent(agent, "Read.", { cwd: dir }, undefined, (...args) => {
      const prompt = fs.readFileSync(args[1].at(-1), "utf8");
      expect(prompt).toContain("Workflow instructions and tool restrictions.\n\nRead only.");
      expect(prompt).toContain("The parent is responsible for finalizing the workflow");
      expect(prompt).toContain("Do not emit noop safe outputs");
      expect(prompt).toContain("Safe-output actions required to perform the delegated task remain permitted");
      return launch(...args);
    });
  });

  it("propagates nonzero child exits", async () => {
    await expect(runPiSubagent(agent, "Read.", { cwd: dir }, undefined, launcher({}, 1))).rejects.toThrow();
  });

  it("refuses already aborted dispatches before launching", async () => {
    const launch = vi.fn();
    await expect(runPiSubagent(agent, "Read.", { cwd: dir }, AbortSignal.abort(), launch)).rejects.toThrow("aborted");
    expect(launch).not.toHaveBeenCalled();
  });

  it("validates the timeout before starting a child", async () => {
    vi.stubEnv("GH_AW_TIMEOUT_MINUTES", "invalid");
    const launch = vi.fn();
    await expect(runPiSubagent(agent, "Read.", { cwd: dir }, undefined, launch)).rejects.toThrow("must be positive");
    expect(launch).not.toHaveBeenCalled();
  });

  it("escalates cancellation when a child ignores SIGTERM", async () => {
    vi.useFakeTimers();
    const child = Object.assign(new EventEmitter(), { stdout: new PassThrough(), stderr: new PassThrough(), stdin: new PassThrough(), kill: vi.fn() });
    const controller = new AbortController();
    const pending = runPiSubagent(agent, "Read.", { cwd: dir }, controller.signal, () => child);
    controller.abort();
    expect(child.kill).toHaveBeenCalledWith("SIGTERM");
    await vi.advanceTimersByTimeAsync(5000);
    expect(child.kill).toHaveBeenCalledWith("SIGKILL");
    child.emit("close", null, "SIGKILL");
    await expect(pending).rejects.toThrow("aborted");
  });

  it("accepts multi-megabyte events split across chunks", async () => {
    const text = "x".repeat(3 * 1024 * 1024);
    const launch = () => {
      const child = Object.assign(new EventEmitter(), { stdout: new PassThrough(), stderr: new PassThrough(), stdin: new PassThrough(), kill: vi.fn() });
      queueMicrotask(() => {
        const event = JSON.stringify({ type: "message_end", message: { role: "assistant", content: [{ type: "text", text }], stopReason: "stop" } });
        for (let offset = 0; offset < event.length; offset += 65536) child.stdout.write(event.slice(offset, offset + 65536));
        child.emit("close", 0, null);
      });
      return child;
    };
    const result = await runPiSubagent(agent, "Read.", { cwd: dir }, undefined, launch);
    expect(result.content[0].text).toContain("[Sub-agent output truncated at 64000 characters]");
  });

  it.each(["not JSON\n", "null\n", "x".repeat(1024 * 1024 + 1)])("fails explicitly on invalid protocol output", async output => {
    const launch = () => {
      const child = Object.assign(new EventEmitter(), { stdout: new PassThrough(), stderr: new PassThrough(), stdin: new PassThrough(), kill: vi.fn() });
      queueMicrotask(() => {
        child.stdout.write(output);
        child.emit("close", 0, null);
      });
      return child;
    };
    await expect(runPiSubagent(agent, "Read.", { cwd: dir }, undefined, launch)).rejects.toThrow();
  });

  it.each([false, true])("terminates oversized pending records before child exit (fragmented=%s)", async fragmented => {
    vi.useFakeTimers();
    const child = Object.assign(new EventEmitter(), { stdout: new PassThrough(), stderr: new PassThrough(), stdin: new PassThrough(), kill: vi.fn() });
    const pending = runPiSubagent(agent, "Read.", { cwd: dir }, undefined, () => child);
    const rejected = expect(pending).rejects.toThrow("pending JSONL record limit (16777216 UTF-16 code units)");
    const limit = 16 * 1024 * 1024;
    if (fragmented) {
      const fragment = "x".repeat(65536);
      for (let written = 0; written < limit; written += fragment.length) child.stdout.write(fragment);
      expect(child.kill).not.toHaveBeenCalled();
      child.stdout.write("x");
    } else child.stdout.write("x".repeat(limit + 1) + "\n");
    expect(child.kill).toHaveBeenCalledExactlyOnceWith("SIGTERM");
    // Later output must not revive the parser or replace the framing error.
    child.stdout.write('\n{"type":"extension_error","error":"must not replace framing failure"}\n');
    await vi.advanceTimersByTimeAsync(5000);
    expect(child.kill).toHaveBeenCalledWith("SIGKILL");
    child.emit("close", 0, null);
    await rejected;
    const records = process.stdout.write.mock.calls.map(([line]) => JSON.parse(line));
    expect(records.find(record => record.type === "gh_aw_subagent_result")).toMatchObject({
      outcome: "failed",
      error: "Pi sub-agent output exceeds the pending JSONL record limit (16777216 UTF-16 code units)",
    });
  });

  it("runs a real isolated child process with stdin instructions and preserved UTF-8", async () => {
    const executable = path.join(dir, "pi");
    fs.writeFileSync(
      executable,
      `#!/usr/bin/env node
let task = "";
process.stdin.setEncoding("utf8");
process.stdin.on("data", chunk => task += chunk);
process.stdin.on("end", () => {
  if (task !== "Summarize README.md" || process.env.GH_AW_PI_SUBAGENT_CHILD !== "1") process.exit(2);
  const args = process.argv.slice(2);
  if (!args.includes("aw-gateway/claude-haiku-4.5") || !args.includes("--no-session")) process.exit(3);
  const event = { type: "message_end", message: { role: "assistant", content: [{ type: "text", text: "R\\u00e9sum\\u00e9" }] } };
  const bytes = Buffer.from(JSON.stringify(event) + "\\n");
  for (const byte of bytes) process.stdout.write(Buffer.from([byte]));
});
`,
      { mode: 0o700 }
    );
    vi.stubEnv("PATH", `${dir}${path.delimiter}${process.env.PATH || ""}`);
    const result = await runPiSubagent(agent, "Summarize README.md", { cwd: dir });
    expect(result.content[0].text).toBe("R\u00e9sum\u00e9");
  });

  it("extracts and dispatches all three agents from the Pi smoke workflow", async () => {
    const originalEnv = process.env;
    try {
      process.env = {
        PATH: originalEnv.PATH,
        RUNNER_TEMP: dir,
        PI_CODING_AGENT_DIR: path.join(dir, "managed"),
        GH_AW_PI_STAGING_DIR: path.join(dir, ".pi"),
        GH_AW_SUB_AGENT_DIR: ".pi/agents",
        GH_AW_SUB_AGENT_EXT: ".md",
        GH_AW_PI_SUBAGENT_ARGS: originalEnv.GH_AW_PI_SUBAGENT_ARGS,
        GH_AW_PI_TOOL_POLICY: originalEnv.GH_AW_PI_TOOL_POLICY,
        GH_AW_PI_MODEL_ALIASES: JSON.stringify({ "gpt-5-mini": ["copilot/gpt-5*mini*"], "gpt-5-nano": ["copilot/gpt-5*nano*"] }),
      };
      vi.stubGlobal("core", { info: vi.fn() });
      const source = fs.readFileSync(new URL("../../../.github/workflows/smoke-pi-sub-agents.md", import.meta.url), "utf8");
      prepareMarkdownFixtures(source);
      const parentPrompt = writeInlineSubAgents(source, dir, dir, "pi");
      expect(parentPrompt).not.toContain("## agent:");
      stagePiArtifacts(process.env.PI_CODING_AGENT_DIR);
      const expected = ["claude-haiku-4.5", "gpt-5.6-luna", "gpt-4o-mini"];
      const sdk = {};
      const agents = await preparePiSubagents({
        agentDir: process.env.PI_CODING_AGENT_DIR,
        sdk,
        provider: "github-copilot",
        catalog: [...expected, "gpt-5.4-mini"].map(model => `github-copilot/${model}`),
        gateway: true,
        parentModel: "github-copilot/gpt-5.3-codex",
      });
      expect(agents.map(agent => agent.modelId).sort()).toEqual([...expected].sort());
      const executable = path.join(dir, "pi");
      fs.writeFileSync(
        executable,
        `#!/usr/bin/env node
let task = "";
process.stdin.setEncoding("utf8");
process.stdin.on("data", chunk => task += chunk);
process.stdin.on("end", () => {
  const args = process.argv.slice(2);
  const model = args[args.indexOf("--model") + 1]?.replace(/^aw-gateway\\//, "");
  if (task !== "who am i?" || !${JSON.stringify(expected)}.includes(model) || !args.includes("--no-session")) process.exit(2);
  process.stdout.write(JSON.stringify({ type: "message_end", message: { role: "assistant", model, content: [{ type: "text", text: model }] } }) + "\\n");
});
`,
        { mode: 0o700 }
      );
      process.env.PATH = `${dir}${path.delimiter}${originalEnv.PATH || ""}`;
      for (const agent of agents) {
        const result = await runPiSubagent(agent, "who am i?", { cwd: dir });
        expect(result.content[0].text).toBe(agent.modelId);
        expect(result.details.model).toBe(agent.modelId);
      }
    } finally {
      process.env = originalEnv;
      vi.unstubAllGlobals();
    }
  });
});
