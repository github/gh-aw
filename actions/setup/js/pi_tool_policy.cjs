// @ts-check
"use strict";

const { splitOnPipelineOperators, extractCommandName, skipRestrictedAssignmentWords, getRestrictedAssignmentNames, isExecutionSensitiveAssignmentName, hasUnsafePrintfOption } = require("./bash_command_parser.cjs");
const { parseMaxToolCalls } = require("./copilot_sdk_tool_budget.cjs");
const fs = require("node:fs");
const path = require("node:path");
const { getErrorMessage } = require("./error_helpers.cjs");

const BASH_ALLOWLIST_DENIAL = "Command is outside the workflow tools.bash allowlist";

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
 * Rejects unsupported syntax without mistaking quoted arguments for operators.
 * Recognizes heredoc openers before scanning the body, which is not shell text.
 * @param {string} command @returns {string|null}
 */
function getPiBashSyntaxDenial(command) {
  let quote = "";
  for (let i = 0; i < command.length; i++) {
    const ch = command[i];
    if (quote) {
      if (ch === quote) {
        quote = "";
      } else if (quote === '"') {
        if (ch === "$" || ch === "`") return BASH_ALLOWLIST_DENIAL;
        if (ch === "\\") {
          const next = command[i + 1];
          // Keep line continuations out of restricted commands: they can alter
          // words that are checked separately, such as printf options.
          if (next === "\n") return BASH_ALLOWLIST_DENIAL;
          if (next === '"' || next === "\\" || next === "$" || next === "`") i++;
        }
      }
    } else if (ch === "'" || ch === '"') {
      quote = ch;
    } else if (ch === "<" && command[i + 1] === "<" && command[i + 2] !== "<") {
      return "Here-documents are not supported by Pi's restricted tools.bash allowlist";
    } else if (/[$`\\()<>{}#]/.test(ch) || (ch === "&" && command[i - 1] !== "&" && command[i + 1] !== "&")) {
      return BASH_ALLOWLIST_DENIAL;
    }
  }
  return quote ? BASH_ALLOWLIST_DENIAL : null;
}

/**
 * Resolves the executable Bash would run for a restricted pipeline segment.
 * Leading `NAME=value` words are split with Bash quoting rules, and a word after
 * them is always the command name (reserved words lose their meaning there).
 * @param {string} segment @returns {string|null}
 */
function resolvePiExecutable(segment) {
  const assignmentNames = getRestrictedAssignmentNames(segment);
  if (!assignmentNames || assignmentNames.some(isExecutionSensitiveAssignmentName)) return null;
  const commandText = skipRestrictedAssignmentWords(segment);
  if (!commandText) return null;
  const executable = extractCommandName(commandText);
  if (!executable || commandText === segment) return executable;
  return commandText.split(/[ \t\n]/, 1)[0] === executable ? executable : null;
}

/** @param {unknown} command @param {unknown} allowed @returns {string|null} */
function getPiBashDenial(command, allowed) {
  if (allowed === false || (Array.isArray(allowed) && allowed.length === 0)) return BASH_ALLOWLIST_DENIAL;
  if (!Array.isArray(allowed) || allowed.includes("*") || allowed.includes(":*")) return null;
  if (typeof command !== "string" || !command.trim()) return BASH_ALLOWLIST_DENIAL;
  const syntaxDenial = getPiBashSyntaxDenial(command);
  if (syntaxDenial) return syntaxDenial;
  const segments = splitOnPipelineOperators(command, true);
  const permitted =
    segments.length > 0 &&
    segments.every(segment => {
      if (hasUnsafePrintfOption(segment)) return false;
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
    });
  return permitted ? null : BASH_ALLOWLIST_DENIAL;
}

/** @param {unknown} command @param {unknown} allowed @returns {boolean} */
function isPiBashAllowed(command, allowed) {
  return getPiBashDenial(command, allowed) === null;
}

/** @param {unknown} file @param {unknown} allowed @param {string} cwd @returns {boolean} */
function isPiEditAllowed(file, allowed, cwd) {
  if (allowed === false) return false;
  if (!Array.isArray(allowed)) return true;
  if (typeof file !== "string" || !file) return false;
  const target = path.resolve(cwd, file);
  if (!allowed.includes(target)) return false;
  // Check every existing component, including the leaf: an allowed filename
  // must not redirect a write through a symlink into repository or host files.
  for (let part = target; ; part = path.dirname(part)) {
    try {
      if (fs.lstatSync(part).isSymbolicLink()) return false;
    } catch (error) {
      if (!(error instanceof Error) || !("code" in error) || error.code !== "ENOENT") return false;
    }
    if (part === path.dirname(part)) return true;
  }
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
      else if (event.toolName === "bash") reason = getPiBashDenial(event.input?.command, policy.bash);
      else if (["edit", "write"].includes(event.toolName) && !isPiEditAllowed(event.input?.path, policy.edit, ctx.cwd || process.cwd())) reason = "File editing is disabled for this path by the workflow";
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
