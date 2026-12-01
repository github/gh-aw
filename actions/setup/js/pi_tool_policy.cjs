// @ts-check
"use strict";

const { splitOnPipelineOperators, extractCommandName, skipRestrictedAssignmentWords, getRestrictedAssignmentNames } = require("./bash_command_parser.cjs");
const { parseMaxToolCalls } = require("./copilot_sdk_tool_budget.cjs");
const fs = require("node:fs");
const path = require("node:path");
const { getErrorMessage } = require("./error_helpers.cjs");

const EXECUTION_SENSITIVE_ASSIGNMENT_RE =
  /^(?:PATH|BASH_ENV|ENV|GIT_[A-Za-z0-9_]+|LD_[A-Za-z0-9_]+|DYLD_[A-Za-z0-9_]+|NODE_OPTIONS|NODE_PATH|PYTHONPATH|PYTHONHOME|PYTHONSTARTUP|PERL5OPT|PERL5LIB|RUBYOPT|RUBYLIB|JAVA_TOOL_OPTIONS|JDK_JAVA_OPTIONS|_JAVA_OPTIONS|PAGER|MANPAGER|LESSOPEN|LESSCLOSE|EDITOR|VISUAL)$/;

/** @param {string} kind @param {number} count @param {number|undefined} limit @returns {number} */
function reservePiBudget(kind, count, limit) {
  const root = process.env.GH_AW_PI_TOOL_BUDGET_DIR;
  if (!root || limit === undefined) return count + 1;
  const dir = path.join(root, kind);
  try {
    fs.mkdirSync(dir, { recursive: true });
  } catch (error) {
    throw new Error(`Cannot initialize shared Pi ${kind} budget: ${getErrorMessage(error)}`, { cause: error });
  }
  // Exclusive creation reserves a slot atomically across the parent and all child processes.
  for (let next = count + 1; next <= limit; next++) {
    try {
      const fd = fs.openSync(path.join(dir, String(next)), "wx", 0o600);
      fs.closeSync(fd);
      return next;
    } catch (error) {
      if (!(error instanceof Error) || !("code" in error) || error.code !== "EEXIST") throw error;
    }
  }
  return limit + 1;
}

/**
 * Replaces the contents of literal quoted strings with inert placeholders so
 * JSON arguments such as `safeoutputs add_comment '{"body":"(x)"}'` are not
 * mistaken for shell syntax. Returns null for unterminated quotes or double
 * quotes containing expansions or escapes.
 * @param {string} command @returns {string|null}
 */
function maskQuotedLiterals(command) {
  let masked = "";
  for (let i = 0; i < command.length; i++) {
    const quote = command[i];
    if (quote !== "'" && quote !== '"') {
      masked += quote;
      continue;
    }
    const end = command.indexOf(quote, i + 1);
    if (end < 0) return null;
    const literal = command.slice(i + 1, end);
    if (quote === '"' && /[$`\\]/.test(literal)) return null;
    masked += quote + "_".repeat(literal.length) + quote;
    i = end;
  }
  return masked;
}

/**
 * Resolves the executable Bash would run for a restricted pipeline segment.
 * Leading `NAME=value` words are split with Bash quoting rules, and a word after
 * them is always the command name (reserved words lose their meaning there).
 * @param {string} segment @returns {string|null}
 */
function resolvePiExecutable(segment) {
  const assignmentNames = getRestrictedAssignmentNames(segment);
  if (!assignmentNames || assignmentNames.some(name => EXECUTION_SENSITIVE_ASSIGNMENT_RE.test(name))) return null;
  const commandText = skipRestrictedAssignmentWords(segment);
  if (!commandText) return null;
  const executable = extractCommandName(commandText);
  if (!executable || commandText === segment) return executable;
  return commandText.split(/[ \t\n]/, 1)[0] === executable ? executable : null;
}

/** @param {unknown} command @param {unknown} allowed @returns {boolean} */
function isPiBashAllowed(command, allowed) {
  if (allowed === false || (Array.isArray(allowed) && allowed.length === 0)) return false;
  if (!Array.isArray(allowed) || allowed.includes("*") || allowed.includes(":*")) return true;
  if (typeof command !== "string" || !command.trim()) return false;
  // Dynamic expansions, redirections, grouping, comments, and background execution
  // outside literal quotes are deliberately refused rather than attempting to infer
  // their executable scope.
  const unquoted = maskQuotedLiterals(command);
  if (unquoted === null || /[$`\\()<>{}#]/.test(unquoted) || /(^|[^&])&([^&]|$)/.test(unquoted)) return false;
  const segments = splitOnPipelineOperators(command, true);
  return (
    segments.length > 0 &&
    segments.every(segment => {
      const executable = resolvePiExecutable(segment);
      if (!executable) return false;
      return allowed.some(pattern => {
        if (typeof pattern !== "string") return false;
        const wildcard = /(?::\*| \*)$/.test(pattern);
        const prefix = pattern.replace(/(?::\*| \*)$/, "").trim();
        if (segment === prefix) return true;
        if (!prefix.includes(" ") && !wildcard) return executable === prefix;
        return wildcard && segment.startsWith(prefix + " ") && extractCommandName(prefix) === executable;
      });
    })
  );
}

/** @param {any} pi */
function piToolPolicy(pi) {
  const policy = JSON.parse(process.env.GH_AW_PI_TOOL_POLICY || "{}");
  const limit = process.env.GH_AW_MAX_TOOL_CALLS ? parseMaxToolCalls(process.env.GH_AW_MAX_TOOL_CALLS) : undefined;
  const denialLimit = process.env.GH_AW_MAX_TOOL_DENIALS ? parseMaxToolCalls(process.env.GH_AW_MAX_TOOL_DENIALS) : undefined;
  let callCount = 0;
  let denialCount = 0;
  pi.on("tool_call", (event, ctx) => {
    try {
      callCount = reservePiBudget("calls", callCount, limit);
      let reason;
      if (limit !== undefined && callCount > limit) reason = `Workflow tool-call budget exhausted (${limit} calls)`;
      else if (process.env.GH_AW_PI_SUBAGENT_CHILD === "1" && /(?:^|[^a-z0-9])(?:noop|request_continuation|report_incomplete|create_report_incomplete_issue)$/i.test(event.toolName || ""))
        reason = "Workflow-completion reporting is owned by the parent agent";
      else if (event.toolName === "bash" && !isPiBashAllowed(event.input?.command, policy.bash)) reason = "Command is outside the workflow tools.bash allowlist";
      else if (policy.edit === false && ["edit", "write"].includes(event.toolName)) reason = "File editing is disabled by the workflow";
      if (!reason) return;
      denialCount = reservePiBudget("denials", denialCount, denialLimit);
      process.stderr.write(`[gh-aw/pi-tool-policy] denied tool=${event.toolName} calls=${callCount} reason=${reason}\n`);
      if (denialLimit !== undefined && denialCount >= denialLimit) {
        ctx.abort();
        process.exitCode = 1;
      }
      return { block: true, reason };
    } catch (error) {
      const reason = `Cannot enforce shared Pi tool budget: ${getErrorMessage(error)}`;
      process.stderr.write(`[gh-aw/pi-tool-policy] denied tool=${event.toolName} reason=${reason}\n`);
      ctx.abort();
      process.exitCode = 1;
      return { block: true, reason };
    }
  });
}

module.exports = Object.assign(piToolPolicy, { isPiBashAllowed, reservePiBudget });
