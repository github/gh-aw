// @ts-check
"use strict";

const SHELL_BLANK_RE = /^[ \t]$/;

function trimShellWhitespace(value) {
  return value.replace(/^(?:[ \t]|\r?\n)+|(?:[ \t]|\r?\n)+$/g, "");
}

function skipLineContinuations(commandText, index) {
  while (commandText[index] === "\\" && commandText[index + 1] === "\n") {
    index += 2;
  }
  return index;
}

function findShellExpansionOpener(commandText, dollarIndex) {
  const openerIndex = skipLineContinuations(commandText, dollarIndex + 1);
  return ["{", "(", "'"].includes(commandText[openerIndex]) ? openerIndex : -1;
}

function findSafeParameterExpansionEnd(commandText, dollarIndex, depth = 0, insideDoubleQuotes = false) {
  if (depth >= 256) return -1;

  const openerIndex = skipLineContinuations(commandText, dollarIndex + 1);
  if (openerIndex !== dollarIndex + 1 || commandText[openerIndex] !== "{") return -1;

  let i = openerIndex + 1;
  if (!/[A-Za-z_]/.test(commandText[i] || "")) return -1;
  i++;
  while (i < commandText.length && /[A-Za-z0-9_]/.test(commandText[i])) i++;

  if (commandText[i] === "}") return i + 1;

  let operatorLength = 0;
  if (commandText[i] === ":" && ["-", "+"].includes(commandText[i + 1])) {
    operatorLength = 2;
  } else if (["-", "+"].includes(commandText[i])) {
    operatorLength = 1;
  }
  if (operatorLength === 0) return -1;
  i += operatorLength;

  while (i < commandText.length) {
    const ch = commandText[i];
    if (ch === "\\") {
      if (i + 1 >= commandText.length) return -1;
      i += 2;
      continue;
    }
    if (ch === "}") return i + 1;
    if (ch === "$") {
      if (commandText[i + 1] !== "{") return -1;
      const nestedEnd = findSafeParameterExpansionEnd(commandText, i, depth + 1, insideDoubleQuotes);
      if (nestedEnd < 0) return -1;
      i = nestedEnd;
      continue;
    }
    if (ch === "'" && !insideDoubleQuotes) {
      const end = commandText.indexOf("'", i + 1);
      if (end < 0) return -1;
      i = end + 1;
      continue;
    }
    if (ch === "`" || ch === "'" || ch === '"' || ch === "(" || ch === ")") return -1;
    i++;
  }

  return -1;
}

/**
 * bash_command_parser.cjs
 *
 * Dedicated bash command parser for permission checking in the Copilot SDK driver.
 *
 * Provides utilities to:
 *   - Split a shell command text on pipeline operators (&&, ||, |, |&, ;, &)
 *   - Extract the executable command name from a shell segment
 *   - Extract all command names from a complex piped/chained command
 *
 * This parser enables the permission checker to handle chained shell commands such as
 *   ls /tmp && cat file.json 2>/dev/null || echo "not found"
 * by extracting individual command names and verifying each one against the allow-list.
 *
 * The parser uses a lightweight state machine that respects single-quoted and
 * double-quoted strings so that operators embedded inside quotes are not treated
 * as pipeline separators.  Subshell expressions $(...) are also skipped as a unit.
 *
 * Security invariant: when parsing is ambiguous or no command names can be extracted
 * the caller receives an empty array and the permission checker falls back to denying
 * the request, ensuring a safe default.
 */

/**
 * Find the end of a quoted word, rejecting nested syntax this parser cannot
 * safely distinguish from the surrounding quote.
 *
 * @param {string} commandText
 * @param {number} start
 * @param {boolean} [forPermissionCheck=false]
 * @returns {number} Exclusive end offset, or -1 for unsupported/unclosed quoting.
 */
function findShellQuoteEnd(commandText, start, forPermissionCheck = false) {
  const quote = commandText[start];
  let parameterDepth = 0;
  for (let i = start + 1; i < commandText.length; i++) {
    const ch = commandText[i];
    if (quote === '"') {
      if (ch === "\\") {
        i++;
        continue;
      }
      if (ch === "`") return -1;
      if (ch === "$") {
        const arithmeticIndex = skipLineContinuations(commandText, i + 1);
        if (forPermissionCheck && commandText[arithmeticIndex] === "[") return -1;
        const openerIndex = findShellExpansionOpener(commandText, i);
        if (openerIndex > i + 1) return -1;
        if (openerIndex === i + 1 && (commandText[openerIndex] === "(" || commandText[openerIndex] === "'")) return -1;
        if (openerIndex === i + 1 && commandText[openerIndex] === "{") {
          if (forPermissionCheck) {
            const end = findSafeParameterExpansionEnd(commandText, i, 0, true);
            if (end < 0) return -1;
            i = end - 1;
            continue;
          }
          parameterDepth++;
          i = openerIndex;
          continue;
        }
      }
      if (ch === "}" && parameterDepth > 0) {
        parameterDepth--;
        continue;
      }
      if (parameterDepth > 0 && (ch === "'" || ch === '"')) return -1;
    }
    if (ch === quote) return i + 1;
  }
  return -1;
}

/**
 * Split a shell command text into individual pipeline segments.
 * Splits on the following shell operators: &&, ||, |, |&, ;, & and newlines.
 *
 * The split respects:
 *   - Single-quoted strings (no escaping inside)
 *   - Double-quoted strings (backslash-escape aware)
 *   - Unquoted backslash escapes and shell comments (terminated by LF, not bare CR)
 *   - $(...) subshell expressions (balanced parentheses)
 *
 * Operators embedded inside any of these constructs are not treated as separators.
 * Unsupported nested quoting, unquoted grouping/glob parentheses, and unclosed
 * constructs fail closed.
 *
 * @param {string} commandText - Raw bash command text that may contain pipeline operators
 * @param {boolean} [forPermissionCheck=false] - Reject command substitutions and here-documents rather than skipping or misparsing executable content
 * @returns {string[]} Non-empty trimmed segments (operators removed)
 */
function splitOnPipelineOperators(commandText, forPermissionCheck = false) {
  if (!commandText || typeof commandText !== "string") return [];

  const segments = [];
  let current = "";
  let atWordStart = true;
  let parameterDepth = 0;
  let i = 0;
  const len = commandText.length;

  while (i < len) {
    const ch = commandText[i];

    if (ch === "#" && atWordStart && parameterDepth === 0) {
      while (i < len && commandText[i] !== "\n") i++;
      continue;
    }

    if (ch === "`") return [];

    if (ch === "$") {
      const arithmeticIndex = skipLineContinuations(commandText, i + 1);
      if (forPermissionCheck && commandText[arithmeticIndex] === "[") return [];
      const openerIndex = findShellExpansionOpener(commandText, i);
      if (openerIndex > i + 1) return [];
      if (openerIndex === i + 1 && commandText[openerIndex] === "'") return [];
      if (forPermissionCheck && openerIndex !== -1 && commandText[openerIndex] === "(") return [];
      if (forPermissionCheck && openerIndex === i + 1 && commandText[openerIndex] === "{") {
        const end = findSafeParameterExpansionEnd(commandText, i);
        if (end < 0) return [];
        current += commandText.slice(i, end);
        atWordStart = false;
        i = end;
        continue;
      }
    }

    if (ch === "\\" && i + 1 < len) {
      if (commandText[i + 1] === "\n") {
        i += 2;
        // Bash deletes a line continuation, joining the surrounding text into one word.
        if (forPermissionCheck) continue;
        while (i < len && SHELL_BLANK_RE.test(commandText[i])) i++;
        if (current && !/[ \t]$/.test(current)) {
          current += " ";
        }
      } else {
        current += ch + commandText[i + 1];
        i += 2;
        atWordStart = false;
      }
      continue;
    }

    if (ch === "$" && commandText[i + 1] === "{") {
      current += "${";
      parameterDepth++;
      atWordStart = false;
      i += 2;
      continue;
    }
    if (ch === "}" && parameterDepth > 0) parameterDepth--;

    if (ch === "'" || ch === '"') {
      const end = findShellQuoteEnd(commandText, i, forPermissionCheck);
      if (end < 0) return [];
      atWordStart = false;
      current += commandText.slice(i, end);
      i = end;
      continue;
    }

    // ── $(...) subshell: skip balanced parentheses as a unit ──
    if (ch === "$" && i + 1 < len && commandText[i + 1] === "(") {
      atWordStart = false;
      current += ch;
      i++;
      let depth = 0;
      let subshellParameterDepth = 0;
      while (i < len) {
        const sc = commandText[i];
        if (sc === "#" || sc === "`") return [];
        if (sc === "$") {
          const openerIndex = findShellExpansionOpener(commandText, i);
          if (openerIndex > i + 1) return [];
          if (openerIndex === i + 1 && commandText[openerIndex] === "'") return [];
          if (openerIndex === i + 1 && commandText[openerIndex] === "{") {
            current += commandText.slice(i, openerIndex + 1);
            subshellParameterDepth++;
            i = openerIndex + 1;
            continue;
          }
        }
        if (sc === "\\" && i + 1 < len) {
          current += sc + commandText[i + 1];
          i += 2;
          continue;
        }
        if (sc === "'" || sc === '"') {
          const end = findShellQuoteEnd(commandText, i);
          if (end < 0) return [];
          if (subshellParameterDepth > 0 && /[()]/.test(commandText.slice(i, end))) return [];
          current += commandText.slice(i, end);
          i = end;
          continue;
        }
        if (sc === "}" && subshellParameterDepth > 0) subshellParameterDepth--;
        if (subshellParameterDepth > 0 && (sc === "(" || sc === ")")) return [];
        if (sc === "(") depth++;
        else if (sc === ")") {
          depth--;
          current += sc;
          i++;
          if (depth === 0) break;
          continue;
        }
        current += sc;
        i++;
      }
      if (depth !== 0 || subshellParameterDepth !== 0) return [];
      continue;
    }

    // Extended globs can contain literal hashes; their parentheses need a full lexer.
    if (ch === "(") return [];

    if (forPermissionCheck && ch === "<" && parameterDepth === 0) {
      const second = skipLineContinuations(commandText, i + 1);
      if (commandText[second] === "<") {
        const third = skipLineContinuations(commandText, second + 1);
        // Here-documents have different quoting and expansion rules. A here-string is a normal word.
        if (commandText[third] !== "<") return [];
        current += "<<<";
        atWordStart = true;
        i = third + 1;
        continue;
      }
    }

    if (parameterDepth > 0) {
      current += ch;
      i++;
      continue;
    }

    // ── Pipeline operators ──

    // Keep redirection ampersands distinct from background separators.
    if (((ch === ">" || ch === "<") && commandText[i + 1] === "&") || (ch === "&" && commandText[i + 1] === ">")) {
      current += ch + commandText[i + 1];
      atWordStart = true;
      i += 2;
      continue;
    }

    // && (AND-then)
    if (ch === "&" && i + 1 < len && commandText[i + 1] === "&") {
      segments.push(current);
      current = "";
      atWordStart = true;
      i += 2;
      while (i < len && SHELL_BLANK_RE.test(commandText[i])) i++;
      continue;
    }

    if (ch === "&") {
      segments.push(current);
      current = "";
      atWordStart = true;
      i++;
      while (i < len && SHELL_BLANK_RE.test(commandText[i])) i++;
      continue;
    }

    // || (OR-else) — must be checked before lone |
    if (ch === "|" && i + 1 < len && commandText[i + 1] === "|") {
      segments.push(current);
      current = "";
      atWordStart = true;
      i += 2;
      while (i < len && SHELL_BLANK_RE.test(commandText[i])) i++;
      continue;
    }

    // | and |& (pipe stdout, or stdout and stderr)
    if (ch === "|") {
      segments.push(current);
      current = "";
      atWordStart = true;
      i += commandText[i + 1] === "&" ? 2 : 1;
      while (i < len && SHELL_BLANK_RE.test(commandText[i])) i++;
      continue;
    }

    // ; (sequential)
    if (ch === ";") {
      segments.push(current);
      current = "";
      atWordStart = true;
      i++;
      while (i < len && SHELL_BLANK_RE.test(commandText[i])) i++;
      continue;
    }

    // Newline (sequential) — treat line breaks as command separators,
    // except when escaped as a shell line continuation ("\\" + newline).
    // Handles LF and CRLF; a bare CR remains part of the shell word.
    if (ch === "\r" && commandText[i + 1] === "\n") {
      let backslashRunLength = 0;
      for (let j = current.length - 1; j >= 0 && current[j] === "\\"; j--) {
        backslashRunLength++;
      }
      if (backslashRunLength % 2 === 1) {
        current += ch;
        i++;
        atWordStart = false;
      } else {
        i++;
      }
      continue;
    }

    if (ch === "\n") {
      let backslashRunLength = 0;
      for (let j = current.length - 1; j >= 0 && current[j] === "\\"; j--) {
        backslashRunLength++;
      }

      // Odd number of trailing backslashes means the newline is escaped.
      if (backslashRunLength % 2 === 1) {
        current = current.slice(0, -1);
        i++;
        while (i < len && SHELL_BLANK_RE.test(commandText[i])) i++;
        if (current && !/[ \t]$/.test(current)) {
          current += " ";
        }
        continue;
      }

      segments.push(current);
      current = "";
      atWordStart = true;
      i++;
      while (i < len && SHELL_BLANK_RE.test(commandText[i])) i++;
      continue;
    }

    current += ch;
    atWordStart = /[ \t&<>]/.test(ch);
    i++;
  }

  // Push the final segment
  if (parameterDepth !== 0) return [];
  if (trimShellWhitespace(current)) {
    segments.push(current);
  }

  return segments.map(trimShellWhitespace).filter(s => s.length > 0);
}

/**
 * Clause keywords can prefix an executable command in the same segment
 * (for example: "then cat file", "do git log"). These are skipped and
 * scanning continues to find the command token.
 */
const CLAUSE_KEYWORDS = new Set(["then", "else", "elif", "do"]);

/**
 * Structural shell keywords never represent an executable command token
 * for permission matching in this parser. They introduce/close control
 * structures and are treated as non-command segment starts.
 */
const STRUCTURE_KEYWORDS = new Set(["if", "fi", "for", "done", "while", "until", "case", "esac", "select", "in", "function", "time", "coproc"]);

const SHELL_KEYWORDS = new Set([...CLAUSE_KEYWORDS, ...STRUCTURE_KEYWORDS]);

// IDENTIFIER=VALUE where VALUE is one of:
// - "(...)" double-quoted text (supports escapes like \")
// - '(...)' single-quoted text
// - an unquoted non-space token
const ENV_ASSIGNMENT_PREFIX_RE = /^[A-Za-z_][A-Za-z0-9_]*=(?:"(?:\\.|[^"\\])*"|'[^']*'|[^ \t\n]*)[ \t]*/;

/**
 * Find the end of the leading assignment word in a restricted segment using Bash
 * quoting, escaping and `${...}` rules. Fails closed on syntax that can end or
 * extend the word differently in Bash, such as redirections.
 *
 * @param {string} segment
 * @returns {number} Exclusive end offset, or -1 when the word cannot be modelled.
 */
function findRestrictedAssignmentWordEnd(segment) {
  let i = 0;
  while (i < segment.length) {
    const ch = segment[i];
    if (ch === " " || ch === "\t" || ch === "\n") return i;
    if (ch === "\\") {
      if (i + 1 >= segment.length) return -1;
      i += 2;
      continue;
    }
    if (ch === "'" || ch === '"') {
      const end = findShellQuoteEnd(segment, i, true);
      if (end < 0) return -1;
      i = end;
      continue;
    }
    if (ch === "$" && segment[i + 1] === "{") {
      const end = findSafeParameterExpansionEnd(segment, i);
      if (end < 0) return -1;
      i = end;
      continue;
    }
    if (ch === "$" && !/[A-Za-z0-9_]/.test(segment[i + 1] || "")) return -1;
    if (/[`()<>&|;]/.test(ch)) return -1;
    i++;
  }
  return i;
}

/** @param {string} segment @returns {{names: string[], remaining: string} | null} */
function parseRestrictedAssignmentWords(segment) {
  if (typeof segment !== "string") return null;
  let remaining = trimShellWhitespace(segment);
  const names = [];
  while (/^[A-Za-z_][A-Za-z0-9_]*=/.test(remaining)) {
    const end = findRestrictedAssignmentWordEnd(remaining);
    if (end < 0) return null;
    names.push(remaining.slice(0, remaining.indexOf("=")));
    remaining = trimShellWhitespace(remaining.slice(end));
  }
  return { names, remaining };
}

/**
 * Skip leading `NAME=value` words in a segment accepted by restricted
 * `splitOnPipelineOperators`, splitting words as Bash does.
 *
 * @param {string} segment
 * @returns {string | null} Text after the assignments, or null when an assignment cannot be modelled.
 */
function skipRestrictedAssignmentWords(segment) {
  return parseRestrictedAssignmentWords(segment)?.remaining ?? null;
}

/**
 * Extract names of leading assignments accepted by restricted
 * `splitOnPipelineOperators`.
 *
 * @param {string} segment
 * @returns {string[] | null} Assignment names, or null when an assignment cannot be modelled.
 */
function getRestrictedAssignmentNames(segment) {
  return parseRestrictedAssignmentWords(segment)?.names ?? null;
}

/**
 * Extract the executable command name from a single shell command segment.
 *
 * Skips:
 *   - Leading env-var assignments: VAR=value (any number of them)
 *   - Shell negation operator: !
 *   - Shell grouping braces: { }
 *   - Redirection words that begin with < > or a digit followed by < > &
 *   - Shell flow-control keywords (then, else, fi, do, done, …)
 *
 * Returns null when no executable command name can be determined.
 *
 * @param {string} segment - A single shell segment containing no pipeline operators
 * @returns {string | null} The command name, or null if not extractable
 */
function extractCommandName(segment) {
  if (!segment || typeof segment !== "string") return null;

  let remaining = trimShellWhitespace(segment);
  if (!remaining) return null;

  // Skip leading env-var assignments: IDENTIFIER=anything  (repeat)
  for (;;) {
    const m = remaining.match(ENV_ASSIGNMENT_PREFIX_RE);
    if (!m) break;
    remaining = trimShellWhitespace(remaining.slice(m[0].length));
  }

  if (!remaining) return null;

  for (;;) {
    // Get the first word
    const wordMatch = remaining.match(/^([^ \t\n]+)/);
    if (!wordMatch) return null;

    const word = wordMatch[1];

    // Redirection operators (<, >, 2>, 2>&1, …)
    if (/^[<>]/.test(word) || /^\d+[<>&]/.test(word)) {
      return null;
    }

    // Shell negation / grouping — skip and continue scanning
    if (word === "!" || word === "{" || word === "}") {
      remaining = trimShellWhitespace(remaining.slice(word.length));
      if (!remaining) return null;
      continue;
    }

    // Flow-control keywords are not executable commands
    if (SHELL_KEYWORDS.has(word)) {
      if (CLAUSE_KEYWORDS.has(word)) {
        remaining = trimShellWhitespace(remaining.slice(word.length));
        if (!remaining) return null;
        continue;
      }
      return null;
    }

    return word;
  }
}

/**
 * Extract all unique command names from a bash pipeline or command sequence.
 *
 * Splits the text on &&, ||, |, |&, ;, and & and extracts the executable command name
 * from each resulting segment.  Returns a deduplicated array preserving
 * first-occurrence order.
 *
 * Returns an empty array when the text is empty, unparseable, or yields no
 * recognisable command names.  Callers should treat an empty result as
 * "unable to determine commands" and fall back to a safe default (deny).
 *
 * @param {string} commandText - Raw bash command text (may include pipeline operators)
 * @returns {string[]} Deduplicated array of command names in first-occurrence order
 */
function extractCommandNamesFromPipeline(commandText) {
  if (!commandText || typeof commandText !== "string") return [];

  const text = trimShellWhitespace(commandText);
  if (!text) return [];

  const segments = splitOnPipelineOperators(text);
  const seen = new Set();
  const names = [];

  for (const segment of segments) {
    const name = extractCommandName(segment);
    if (name && !seen.has(name)) {
      seen.add(name);
      names.push(name);
    }
  }

  return names;
}

// Shell variables whose assignment changes which executable runs, how the shell or
// a common tool resolves and loads code, or how later words are split. Names ending
// in PATH are included wholesale (PATH, CDPATH, MANPATH, CLASSPATH, GOPATH, ...).
const EXECUTION_SENSITIVE_ASSIGNMENT_RE =
  /^(?:[A-Za-z0-9_]*PATH|BASH_[A-Za-z0-9_]*|BASHOPTS|SHELLOPTS|ENV|IFS|PS4|PROMPT_COMMAND|GLOBIGNORE|HOME|GIT_[A-Za-z0-9_]+|LD_[A-Za-z0-9_]+|DYLD_[A-Za-z0-9_]+|NODE_OPTIONS|PYTHONHOME|PYTHONSTARTUP|PYTHONUSERBASE|PERL5OPT|PERL5LIB|PERLLIB|RUBYOPT|RUBYLIB|JAVA_TOOL_OPTIONS|JDK_JAVA_OPTIONS|_JAVA_OPTIONS|GOFLAGS|RUSTC_WRAPPER|RUSTC_WORKSPACE_WRAPPER|npm_config_script_shell|XDG_CONFIG_HOME|OPENSSL_CONF|OPENSSL_MODULES|OPENSSL_ENGINES|GEM_HOME|GEM_PATH|PAGER|MANPAGER|LESSOPEN|LESSCLOSE|EDITOR|VISUAL)$/;

/**
 * @param {string} name - Shell variable name
 * @returns {boolean} True when assigning the variable can redirect command execution
 */
function isExecutionSensitiveAssignmentName(name) {
  return EXECUTION_SENSITIVE_ASSIGNMENT_RE.test(name);
}

/**
 * Fail closed on printf's variable-writing option and dynamic option words.
 * @param {string} segment
 * @returns {boolean}
 */
function hasUnsafePrintfOption(segment) {
  const command = skipRestrictedAssignmentWords(segment);
  if (!command) return false;
  const keyword = command.match(/^(?:if|while|until|time|coproc)\b[ \t\n]+(.*)$/s);
  if (keyword) return hasUnsafePrintfOption(keyword[1]);
  if (extractCommandName(command) !== "printf") return false;
  const start = command.indexOf("printf") + "printf".length;
  const text = command.slice(start).replace(/^[ \t\n]+/, "");
  let word = "";
  let quote = "";
  for (let i = 0; i < text.length; i++) {
    const ch = text[i];
    if (!quote && /[ \t\n]/.test(ch)) break;
    if (ch === "'" && quote !== '"') {
      quote = quote === "'" ? "" : "'";
    } else if (ch === '"' && quote !== "'") {
      quote = quote === '"' ? "" : '"';
    } else if (ch === "\\" && quote !== "'") {
      if (++i >= text.length) return true;
      word += text[i];
    } else if ((ch === "$" || ch === "`") && quote !== "'") {
      return true;
    } else if (!quote && /[<>*?[\]~{}]/.test(ch)) {
      return true;
    } else {
      word += ch;
    }
  }
  return quote !== "" || word.startsWith("-v");
}

module.exports = {
  isExecutionSensitiveAssignmentName,
  hasUnsafePrintfOption,
  splitOnPipelineOperators,
  extractCommandName,
  extractCommandNamesFromPipeline,
  skipRestrictedAssignmentWords,
  getRestrictedAssignmentNames,
};
