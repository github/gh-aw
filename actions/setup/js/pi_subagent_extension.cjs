// @ts-check
"use strict";

const { JsonlParser } = require("./jsonl_helpers.cjs");
const fs = require("node:fs");
const path = require("node:path");
const os = require("node:os");
const { randomUUID } = require("node:crypto");
const { spawn } = require("node:child_process");
const { getErrorMessage } = require("./error_helpers.cjs");
const { sanitizeProviderErrorMessage } = require("./pi_provider_error.cjs");
const { readWorkflowSkillArgs } = require("./pi_workflow_skills.cjs");
const { FILE_RUNTIME_DIR, PI_NATIVE_SKILLS_ISOLATION, nativeSkillPaths } = require("./system_prompt_skills.cjs");
const { isPiBashAllowed } = require("./pi_tool_policy.cjs");
const { resolvePiExecutable } = require("./pi_runtime.cjs");
const { piChildContextBoundary } = require("./pi_context.cjs");
const maxPendingRecordLength = 16 * 1024 * 1024; // UTF-16 code units, including the record terminator.

function usesLazyNativeSkills() {
  return process.env.GH_AW_SYSTEM_PROMPT_MODE === "lazy" && process.env.GH_AW_SYSTEM_PROMPT_ISOLATION === PI_NATIVE_SKILLS_ISOLATION;
}

/** @param {string[]} patterns @param {string} name */
function matchesTool(patterns, name) {
  return patterns.some(pattern => new RegExp(`^${pattern.replace(/[.+?^${}()|[\]\\]/g, "\\$&").replace(/\*+/g, ".*")}$`).test(name));
}

/** @param {{name: string, tools: string[]}} agent @param {string[]} inherited */
function requireGuidanceReader(agent, inherited) {
  // The managed child arguments contain compiler-generated Pi exclusions. Pi uses the last list.
  const excludeIndex = Math.max(inherited.lastIndexOf("--exclude-tools"), inherited.lastIndexOf("-xt"));
  const excluded = excludeIndex < 0 ? [] : (inherited[excludeIndex + 1] ?? "").split(",").map(name => name.trim());
  const hasTool = name => matchesTool(agent.tools, name) && !matchesTool(excluded, name);
  if (hasTool("read")) return;
  if (hasTool("bash")) {
    const { bash } = JSON.parse(process.env.GH_AW_PI_TOOL_POLICY || "{}");
    if (bash !== false && (!Array.isArray(bash) || (bash.length > 0 && nativeSkillPaths(process.env).every(file => isPiBashAllowed(`cat ${file}`, bash))))) return;
  }
  throw new Error(`Pi sub-agent "${agent.name}" cannot load lazy AW guidance: include "read" in its tools or allow "bash" to read the AW skill files.`);
}

function getErrorCode(error) {
  if (!error || typeof error !== "object" || !("code" in error)) return "";
  return typeof error.code === "string" ? error.code : "";
}

/** @param {any} agent @param {string} promptPath */
function subagentArgs(agent, promptPath) {
  const lazyNativeSkills = usesLazyNativeSkills();
  let inherited;
  let lazyArgs;
  try {
    inherited = JSON.parse(process.env.GH_AW_PI_SUBAGENT_ARGS || '["--print","--mode","json","--no-session","--no-approve"]');
    lazyArgs = lazyNativeSkills ? JSON.parse(process.env.GH_AW_PI_LAZY_SUBAGENT_ARGS || "[]") : [];
  } catch (error) {
    throw new Error("Cannot parse Pi sub-agent arguments", { cause: error });
  }
  if (!Array.isArray(inherited) || !Array.isArray(lazyArgs) || [...inherited, ...lazyArgs].some(arg => typeof arg !== "string")) throw new Error("Invalid Pi sub-agent arguments");
  let allowed;
  const excluded = [];
  for (let i = 0; i < inherited.length; i++) {
    if (inherited[i] === "--tools" || inherited[i] === "-t") allowed = inherited[++i].split(",").map(name => name.trim());
    else if (inherited[i] === "--exclude-tools" || inherited[i] === "-xt") excluded.push(...inherited[++i].split(",").map(name => name.trim()));
  }
  let tools = agent.tools;
  if (tools && allowed) {
    tools = [
      ...new Set([
        ...tools.filter(name => allowed.includes(name) || allowed.includes("*") || (!name.includes("*") && matchesTool(allowed, name))),
        ...allowed.filter(name => tools.includes("*") || (!name.includes("*") && matchesTool(tools, name))),
      ]),
    ];
    if (!tools.length) throw new Error(`Pi sub-agent "${agent.name}" has no tools permitted by the parent`);
  }
  if (lazyNativeSkills && (tools || allowed)) requireGuidanceReader({ ...agent, tools: tools || allowed }, ["--exclude-tools", excluded.join(",")]);
  const args = [...inherited, ...lazyArgs, ...readWorkflowSkillArgs(), "--no-extensions", "--model", agent.model];
  const actionsDir = process.env.RUNNER_TEMP ? path.join(process.env.RUNNER_TEMP, "gh-aw/actions") : __dirname;
  for (const file of ["pi_provider.cjs", "pi_steering_extension.cjs", "pi_tool_policy.cjs"]) args.push("--extension", path.join(actionsDir, file));
  for (const builtin of ["mcp", "codemode", "tool-search"]) args.push("--extension", `builtin:${builtin}`);
  if (tools) args.push("--tools", tools.join(","));
  if (excluded.length) args.push("--exclude-tools", [...new Set(excluded)].join(","));
  if (agent.thinking) args.push("--thinking", agent.thinking);
  if (lazyNativeSkills) args.push("--append-system-prompt", path.join(FILE_RUNTIME_DIR, "system-prompt.md"));
  args.push("--append-system-prompt", promptPath);
  return args;
}

/** @param {any} agent @param {string} task @param {any} ctx @param {AbortSignal|undefined} signal @param {typeof spawn} [launch] @param {string} [executable] @param {string} [parentToolCallId] */
async function runPiSubagent(agent, task, ctx, signal, launch = spawn, executable, parentToolCallId) {
  if (signal?.aborted) throw new Error("Pi sub-agent was aborted before dispatch");
  const minutes = Number(process.env.GH_AW_TIMEOUT_MINUTES || "30");
  if (!Number.isFinite(minutes) || minutes <= 0) throw new Error("GH_AW_TIMEOUT_MINUTES must be positive");
  const invocationId = randomUUID();
  let resultEmitted = false;
  const emitResult = (outcome, error = "", errorCode = "") => {
    if (resultEmitted) return;
    resultEmitted = true;
    process.stdout.write(
      JSON.stringify({
        type: "gh_aw_subagent_result",
        timestamp: new Date().toISOString(),
        invocation_id: invocationId,
        agent: agent.name,
        outcome,
        ...(error ? { error: sanitizeProviderErrorMessage(error).slice(0, 300) } : {}),
        ...(errorCode ? { error_code: errorCode } : {}),
      }) + "\n"
    );
  };
  let dir;
  try {
    dir = fs.mkdtempSync(path.join(os.tmpdir(), "gh-aw-pi-subagent-"));
    const promptPath = path.join(dir, "system.txt");
    const systemPath = usesLazyNativeSkills() ? undefined : process.env.GH_AW_PI_SYSTEM_PROMPT;
    const system = systemPath ? fs.readFileSync(systemPath, "utf8") + "\n\n" : "";
    const delegationScope =
      "You are a delegated sub-agent, not the workflow's main agent. Complete only the delegated task and return your answer to the parent, following the declared agent's output format exactly. " +
      "The parent is responsible for finalizing the workflow and its required safe-output reporting. Do not emit noop safe outputs or workflow-completion reports for this child session. " +
      "Safe-output actions required to perform the delegated task remain permitted.";
    fs.writeFileSync(promptPath, system + agent.prompt + "\n\n" + delegationScope, { mode: 0o600 });
    process.stdout.write(
      JSON.stringify({
        type: "gh_aw_subagent_dispatch",
        timestamp: new Date().toISOString(),
        invocation_id: invocationId,
        agent: agent.name,
        requested_model: agent.declaredModel || agent.modelId,
        resolved_model: agent.modelId,
        parentToolCallId,
      }) + "\n"
    );
    return await new Promise((resolve, reject) => {
      const child = launch(executable || resolvePiExecutable(), subagentArgs(agent, promptPath), {
        cwd: ctx.cwd,
        shell: false,
        stdio: ["pipe", "pipe", "pipe"],
        env: { ...process.env, GH_AW_PI_MODEL: agent.model, GH_AW_PI_SUBAGENT_CHILD: "1", GH_AW_PI_SUBAGENT_NAME: agent.name },
      });
      if (!child.stdout || !child.stderr || !child.stdin) {
        child.kill("SIGTERM");
        reject(new Error("Pi sub-agent requires piped input and output"));
        return;
      }
      const parser = new JsonlParser({ maxPendingRecordLength });
      let stderr = "";
      let output = "";
      let failure = "";
      let framingFailed = false;
      let killTimer;
      const terminate = () => {
        child.kill("SIGTERM");
        killTimer ??= setTimeout(() => child.kill("SIGKILL"), 5000);
        killTimer.unref();
      };
      child.stdout.setEncoding("utf8");
      child.stderr.setEncoding("utf8");
      const consume = entry => {
        if (entry.type === "invalid") {
          if (entry.reason === "blank") return;
          failure ||= "Pi sub-agent emitted an invalid JSON event";
          return;
        }
        const event = entry.value;
        if (!event || typeof event !== "object" || Array.isArray(event)) {
          failure ||= "Pi sub-agent emitted an invalid JSON event";
          return;
        }
        if (event.type === "extension_error") failure = event.error ? getErrorMessage(event.error) : "Pi sub-agent extension failed";
        const assistantEnd = event.type === "message_end" && event.message?.role === "assistant";
        if (assistantEnd) {
          if (typeof event.message.errorMessage === "string") event.message.errorMessage = sanitizeProviderErrorMessage(event.message.errorMessage);
          output = (Array.isArray(event.message.content) ? event.message.content : [])
            .filter(part => part?.type === "text" && typeof part.text === "string")
            .map(part => part.text)
            .join("\n");
          if (["error", "aborted"].includes(event.message.stopReason))
            failure = typeof event.message.errorMessage === "string" && event.message.errorMessage ? event.message.errorMessage : `Pi sub-agent ended with ${event.message.stopReason}`;
        }
        const observation = assistantEnd ? event : piChildContextBoundary(event);
        if (observation) process.stdout.write(JSON.stringify({ type: "gh_aw_subagent_event", timestamp: new Date().toISOString(), invocation_id: invocationId, agent: agent.name, event: observation }) + "\n");
      };
      const consumeEvents = events => {
        if (framingFailed) return;
        try {
          for (const event of events) consume(event);
        } catch (error) {
          if (!(error instanceof RangeError) || error.message !== "JSONL record exceeds maxPendingRecordLength") throw error;
          framingFailed = true;
          failure = `Pi sub-agent output exceeds the pending JSONL record limit (${maxPendingRecordLength} UTF-16 code units)`;
          terminate();
        }
      };
      child.stdout.on("data", data => consumeEvents(parser.push(data)));
      child.stderr.on("data", data => {
        stderr = (stderr + data.toString()).slice(-16384);
      });
      const abort = () => {
        failure = "Pi sub-agent was aborted";
        terminate();
      };
      const timeout = setTimeout(() => {
        failure = `Pi sub-agent exceeded the workflow timeout (${minutes} minutes)`;
        terminate();
      }, minutes * 60000);
      timeout.unref();
      signal?.addEventListener("abort", abort, { once: true });
      child.on("error", error => {
        clearTimeout(timeout);
        clearTimeout(killTimer);
        signal?.removeEventListener("abort", abort);
        emitResult("failed", getErrorMessage(error), getErrorCode(error));
        reject(new Error(`Cannot launch Pi sub-agent "${agent.name}": ${getErrorMessage(error)}`, { cause: error }));
      });
      child.on("close", (code, terminationSignal) => {
        clearTimeout(timeout);
        clearTimeout(killTimer);
        signal?.removeEventListener("abort", abort);
        consumeEvents(parser.finish());
        if (code !== 0 || terminationSignal || failure || !output.trim()) {
          const error = sanitizeProviderErrorMessage(failure || stderr || `Pi sub-agent exited ${code ?? terminationSignal} without an answer`);
          emitResult("failed", error);
          reject(new Error(error));
        } else {
          emitResult("completed");
          const text = output.length > 64000 ? output.slice(0, 64000) + "\n[Sub-agent output truncated at 64000 characters]" : output;
          resolve({ content: [{ type: "text", text }], details: { agent: agent.name, requestedModel: agent.declaredModel, model: agent.modelId } });
        }
      });
      child.stdin.on("error", error => {
        if (!("code" in error) || error.code !== "EPIPE") failure = getErrorMessage(error);
      });
      child.stdin.end(task);
      if (signal?.aborted) abort();
    });
  } catch (error) {
    emitResult("failed", getErrorMessage(error), getErrorCode(error));
    throw new Error(`Pi sub-agent "${agent.name}" failed: ${getErrorMessage(error)}`, { cause: error });
  } finally {
    if (dir) {
      try {
        fs.rmSync(dir, { recursive: true });
      } catch (error) {
        throw new Error("Cannot clean up Pi sub-agent prompt directory", { cause: error });
      }
    }
  }
}

/** @param {any} pi */
function piSubagentExtension(pi) {
  if (process.env.GH_AW_PI_SUBAGENT_CHILD === "1") return;
  const manifest = path.join(process.env.PI_CODING_AGENT_DIR || "/tmp/gh-aw/pi-agent-dir", "subagents.json");
  let agents = [];
  if (fs.existsSync(manifest)) {
    try {
      agents = JSON.parse(fs.readFileSync(manifest, "utf8"));
    } catch (error) {
      throw new Error("Cannot read Pi sub-agent manifest", { cause: error });
    }
  }
  if (!Array.isArray(agents)) throw new Error("Invalid Pi sub-agent manifest");
  const useDefault = agents.length === 0 && process.env.GH_AW_CHILD_SESSIONS === "1";
  if (agents.length === 0 && !useDefault) return;
  const executable = resolvePiExecutable();
  pi.registerTool({
    name: "subagent",
    label: "Child session",
    description: useDefault
      ? "Delegate a task to an isolated Pi child session using the current model. Include the role and instructions in the task."
      : `Delegate a task to a declared agent in an isolated Pi session. Available agents: ${agents.map(agent => agent.name).join("; ")}`,
    parameters: {
      type: "object",
      properties: { agent: { type: "string", enum: useDefault ? ["default"] : agents.map(agent => agent.name) }, task: { type: "string", minLength: 1 } },
      required: ["agent", "task"],
      additionalProperties: false,
    },
    async execute(id, params, signal, _onUpdate, ctx) {
      if (
        !params ||
        typeof params !== "object" ||
        Array.isArray(params) ||
        Object.keys(params).length !== 2 ||
        !Object.hasOwn(params, "agent") ||
        !Object.hasOwn(params, "task") ||
        typeof params.agent !== "string" ||
        typeof params.task !== "string" ||
        !params.task.trim()
      )
        throw new Error("Choose a declared Pi sub-agent and provide a non-empty task");
      if (useDefault && params.agent === "default") {
        const model = ctx?.model;
        if (!model?.provider || !model?.id) throw new Error("Cannot start a Pi child session without the parent session's active model");
        return runPiSubagent({ name: "default", prompt: "", modelId: model.id, model: `${model.provider}/${model.id}` }, params.task, ctx, signal, spawn, executable, id);
      }
      const agent = agents.find(candidate => candidate.name === params.agent);
      if (!agent) throw new Error("Choose a declared Pi sub-agent and provide a non-empty task");
      return runPiSubagent(agent, params.task, ctx, signal, spawn, executable, id);
    },
  });
}

module.exports = Object.assign(piSubagentExtension, { subagentArgs, runPiSubagent });
