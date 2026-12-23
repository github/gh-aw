#!/usr/bin/env node
"use strict";

// Per-language LSP integration CI driver.
//
// Every job compiles a fixture workflow with the real gh-aw compiler and
// replays the rendered steps (pinned installs, structural capture/analysis,
// read-only MCP container) instead of re-describing them, so CI exercises the
// shipped configuration. Missing provisioning is always a failure.

const { execFileSync, spawn, spawnSync } = require("node:child_process");
const { createHash } = require("node:crypto");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const { emitLspDiagnostic, isLspDiagnosticMessage, LSP_DIAGNOSTICS_NAMESPACE, MAX_LSP_DIAGNOSTICS } = require("../actions/setup/js/lsp_client.cjs");
const { debugEnabled } = require("../actions/setup/js/mcp_logger.cjs");
const { LSP_WARMUP_ID, LSP_STALE_ID, LSP_INITIALIZING } = require("../actions/setup/js/lsp_mcp_common.cjs");

const ROOT = path.resolve(__dirname, "..");
const SETUP = path.join(ROOT, "actions", "setup");
const DEFAULT_SHELL = "bash -e {0}";

const SHARED_PATHS = [
  /^actions\/setup\/js\/lsp_(client|structural_diff|structural_analysis|snapshot_capture)\.cjs$/,
  /^actions\/setup\/js\/(structural_diff_limits|symlink_guard)\.cjs$/,
  /^actions\/setup\/js\/lsp_structural_diff\.integration\.test\.cjs$/,
  /^actions\/setup\/js\/fixtures\/lsp_/,
  /^actions\/setup\/js\/(package\.json|package-lock\.json|vitest\.config\.mjs)$/,
  /^pkg\/workflow\/(lsp_(config|manager|pins|validation|analysis_setup)|compiler_lsp_structural_diffs|runner_temp_safety)\.go$/,
  /^pkg\/constants\/version_constants\.go$/,
  /^scripts\/lsp-integration(\.test)?\.cjs$/,
  /^\.github\/workflows\/cgo\.yml$/,
];
const MCP_PATHS = [
  /^actions\/setup\/js\/(?:lsp_mcp_(?:server|common|snapshot)|lsp_refactor|check_mcp_servers|mcp_logger|error_helpers)\.cjs$/,
  /^actions\/setup\/js\/(?:lsp_mcp_server|lsp_refactor)\.test\.cjs$/,
  /^pkg\/workflow\/(?:lsp_mcp|mcp_setup_gateway)\.go$/,
];
const DOCUMENT_MCP_PATHS = [...MCP_PATHS, /^pkg\/workflow\/lsp_mcp_backends\.go$/, /^actions\/setup\/js\/lsp_mcp_backends\.test\.cjs$/];
const TYPESCRIPT_PATHS = [
  /^actions\/setup\/js\/lsp_mcp_typescript\.cjs$/,
  /^pkg\/workflow\/lsp_typescript\.go$/,
  /^actions\/setup\/typescript_lsp\.go$/,
  /^actions\/setup\/typescript-lsp\//,
  /^actions\/setup\/sh\/(install_typescript_lsp|release_integrity)\.sh$/,
  /^scripts\/update-typescript-lsp\.sh$/,
];

// The replay modes mirror the compiler's enabled consumers.
const LANGUAGES = {
  go: {
    structural: true,
    mcp: true,
    prefixes: ["go: ", "go mcp: "],
    paths: [...MCP_PATHS, /^actions\/setup\/js\/lsp_mcp_go\.cjs$/],
    variable: "GH_AW_TEST_GOPLS",
    binary: "gopls",
  },
  typescript: {
    structural: true,
    mcp: true,
    prefixes: ["typescript: ", "typescript mcp: "],
    paths: [...MCP_PATHS, ...TYPESCRIPT_PATHS],
    variable: "GH_AW_TEST_TYPESCRIPT_LSP",
    binary: "typescript-language-server",
  },
  javascript: {
    structural: true,
    mcp: true,
    prefixes: ["javascript: ", "javascript mcp: "],
    paths: [...MCP_PATHS, ...TYPESCRIPT_PATHS],
    variable: "GH_AW_TEST_TYPESCRIPT_LSP",
    binary: "typescript-language-server",
  },
  python: {
    structural: true,
    mcp: true,
    prefixes: ["sample.py: ", "sample.pyi: ", "python mcp: "],
    paths: [...MCP_PATHS, /^actions\/setup\/js\/lsp_mcp_python(?:_guard|\.test)?\.cjs$/, /^pkg\/workflow\/lsp_mcp_python\.go$/],
    variable: "GH_AW_TEST_PYRIGHT_LSP",
    binary: "pyright-langserver",
  },
  yaml: {
    structural: true,
    mcp: true,
    prefixes: ["yaml: ", "yaml mcp: "],
    paths: [
      ...DOCUMENT_MCP_PATHS,
      /^actions\/setup\/js\/lsp_mcp_yaml\.cjs$/,
      /^actions\/setup\/yaml_lsp\.go$/,
      /^actions\/setup\/yaml-lsp\//,
      /^actions\/setup\/sh\/(install_yaml_lsp|release_integrity)\.sh$/,
      /^scripts\/update-yaml-lsp\.sh$/,
    ],
    variable: "GH_AW_TEST_YAML_LSP",
    binary: "yaml-language-server",
  },
  markdown: {
    structural: true,
    mcp: true,
    prefixes: ["markdown: ", "markdown mcp: "],
    paths: [...DOCUMENT_MCP_PATHS, /^actions\/setup\/js\/lsp_mcp_markdown\.cjs$/, /^pkg\/workflow\/lsp_markdown\.go$/],
    variable: "GH_AW_TEST_MARKSMAN",
    binary: "marksman",
  },
  java: {
    structural: false,
    mcp: true,
    prefixes: ["java: "],
    paths: [...MCP_PATHS, /^pkg\/workflow\/lsp_(?:mcp_)?java\.go$/, /^actions\/setup\/js\/lsp_mcp_java(?:\.test)?\.cjs$/, /^actions\/setup\/sh\/(install_java_lsp|run_java_lsp|release_integrity)\.sh$/],
    variable: "GH_AW_TEST_JAVA_LSP",
    binary: "gh-aw-jdtls",
  },
  rust: {
    structural: false,
    mcp: true,
    prefixes: ["rust: "],
    paths: [...MCP_PATHS, /^pkg\/workflow\/lsp_mcp_rust\.go$/, /^actions\/setup\/js\/lsp_mcp_rust(?:\.test)?\.cjs$/, /^actions\/setup\/sh\/install_rust_lsp\.sh$/],
    variable: "GH_AW_TEST_RUST_ANALYZER",
    binary: "rust-analyzer",
  },
  csharp: {
    structural: true,
    mcp: true,
    prefixes: [],
    paths: [...MCP_PATHS, /^actions\/setup\/js\/lsp_mcp_csharp(?:\.test)?\.cjs$/, /^pkg\/workflow\/lsp_mcp_csharp\.go$/],
  },
};
const ALL = Object.keys(LANGUAGES);

// The Rust acceptance gate runs the compiler's pinned release archive in the production sandbox.
function rustArchive() {
  const file = path.join(ROOT, "pkg/workflow/lsp_mcp_rust.go");
  const source = fs.readFileSync(file, "utf8");
  const version = /\brustLSPVersion\s*=\s*"(\d{4}-\d{2}-\d{2})"/.exec(source)?.[1];
  const sha256 = /\brustLSPSHA256\s*=\s*"([a-f0-9]{64})"/.exec(source)?.[1];
  if (!version || !sha256) throw new Error(`Could not locate the pinned rust-analyzer release in ${file}`);
  return { url: `https://github.com/rust-lang/rust-analyzer/releases/download/${version}/rust-analyzer-x86_64-unknown-linux-gnu.gz`, sha256 };
}

/** @param {string[]} files */
function selectLanguages(files) {
  const selected = new Set();
  for (const file of files) {
    if (file.endsWith("_test.go")) continue;
    if (SHARED_PATHS.some(rule => rule.test(file))) return [...ALL];
    for (const [language, { paths }] of Object.entries(LANGUAGES)) {
      if (paths.some(rule => rule.test(file))) selected.add(language);
    }
  }
  return ALL.filter(language => selected.has(language));
}

/** @param {NodeJS.ProcessEnv} env @param {(args: string[]) => string} git */
function selectForEvent(env, git) {
  if (env.GITHUB_EVENT_NAME !== "pull_request") return [...ALL];
  try {
    return selectLanguages(git(["diff", "--name-only", "HEAD^", "HEAD"]).split("\n").filter(Boolean));
  } catch {
    // An unknown change set must not silently drop coverage.
    return [...ALL];
  }
}

// ---------------------------------------------------------------------------
// Strict reader for the compiler's deterministic step rendering. Anything the
// replay does not understand fails closed instead of being skipped.

const STEP_KEYS = new Set(["name", "id", "if", "uses", "shell", "run", "env", "with", "continue-on-error", "timeout-minutes", "working-directory"]);
const MAP_KEYS = new Set(["env", "with"]);
const BLOCK = /^\|(-?)\s*(#.*)?$/;

/** @param {string} raw */
function decodeScalar(raw) {
  const value = raw.trim();
  if (value.startsWith('"')) {
    if (!value.endsWith('"') || value.length < 2) throw new Error(`Unterminated quoted scalar: ${value}`);
    return JSON.parse(value);
  }
  if (value.startsWith("'")) {
    if (!value.endsWith("'") || value.length < 2) throw new Error(`Unterminated quoted scalar: ${value}`);
    return value.slice(1, -1).replace(/''/g, "'");
  }
  if (/^[[{&*!|>]/.test(value)) throw new Error(`Unsupported YAML scalar: ${value}`);
  return value.replace(/\s+#.*$/, "");
}

/** @param {string[]} lines @param {number} start @param {number} indent */
function readBlock(lines, start, indent, strip = false) {
  const body = [];
  let index = start;
  for (; index < lines.length; index++) {
    const line = lines[index];
    if (line.trim() && line.length - line.trimStart().length < indent) break;
    body.push(line.slice(indent));
  }
  while (body.length && !body[body.length - 1].trim()) body.pop();
  return { value: body.join("\n") + (strip ? "" : "\n"), next: index };
}

/** @param {string} lock @param {string} job */
function jobLines(lock, job) {
  const lines = lock.split("\n");
  const start = lines.indexOf(`  ${job}:`);
  if (start === -1) throw new Error(`Compiled workflow has no ${job} job`);
  let end = start + 1;
  while (end < lines.length && !/^ {2}\S/.test(lines[end]) && !/^\S/.test(lines[end])) end++;
  return lines.slice(start + 1, end);
}

/** @param {string} lock @param {string} job */
function parseJobEnv(lock, job) {
  const lines = jobLines(lock, job);
  const start = lines.indexOf("    env:");
  /** @type {Record<string, string>} */
  const env = {};
  if (start === -1) return env;
  for (let index = start + 1; index < lines.length && /^ {6}\S/.test(lines[index]); index++) {
    const match = /^ {6}([A-Za-z_][A-Za-z0-9_]*): ?(.*)$/.exec(lines[index]);
    if (!match) throw new Error(`Unsupported job env line: ${lines[index]}`);
    env[match[1]] = decodeScalar(match[2]);
  }
  return env;
}

/**
 * @typedef {{name: string, id?: string, if?: string, uses?: string, shell?: string, run?: string, env: Record<string,string>, with: Record<string,string>}} Step
 * @param {string} lock @param {string} job @returns {Step[]}
 */
function parseSteps(lock, job) {
  const lines = jobLines(lock, job);
  let index = lines.indexOf("    steps:");
  if (index === -1) throw new Error(`Compiled ${job} job has no steps`);
  index++;
  /** @type {Step[]} */
  const steps = [];
  while (index < lines.length) {
    const line = lines[index];
    if (!line.trim() || /^\s*#/.test(line)) {
      index++;
      continue;
    }
    if (!line.startsWith("      - ")) throw new Error(`Unexpected step line: ${line}`);
    /** @type {any} */
    const step = { env: {}, with: {} };
    lines[index] = "        " + line.slice(8);
    while (index < lines.length && (lines[index].startsWith("        ") || !lines[index].trim())) {
      const current = lines[index];
      if (!current.trim() || /^\s*#/.test(current)) {
        index++;
        continue;
      }
      const match = /^ {8}([a-z-]+):(?: (.*))?$/.exec(current);
      if (!match || !STEP_KEYS.has(match[1])) throw new Error(`Unsupported step key: ${current}`);
      const [, key, rest = ""] = match;
      if (MAP_KEYS.has(key)) {
        if (rest.trim()) throw new Error(`Unsupported inline mapping for ${key}`);
        index++;
        while (index < lines.length && /^ {10}\S/.test(lines[index])) {
          const entry = /^ {10}([A-Za-z_][A-Za-z0-9_-]*):(?: (.*))?$/.exec(lines[index]);
          if (!entry) throw new Error(`Unsupported ${key} entry: ${lines[index]}`);
          if (BLOCK.test(entry[2] ?? "")) {
            const block = readBlock(lines, index + 1, 12, BLOCK.exec(entry[2] ?? "")?.[1] === "-");
            step[key][entry[1]] = block.value;
            index = block.next;
          } else {
            step[key][entry[1]] = decodeScalar(entry[2] ?? "");
            index++;
          }
        }
        continue;
      }
      if (BLOCK.test(rest)) {
        const block = readBlock(lines, index + 1, 10, BLOCK.exec(rest)?.[1] === "-");
        step[key] = block.value;
        index = block.next;
        continue;
      }
      step[key] = decodeScalar(rest);
      index++;
    }
    if (!step.name) throw new Error("Compiled step has no name");
    steps.push(step);
  }
  return steps;
}

/** @param {string} lock @param {string} server */
function extractMcpServer(lock, server) {
  const marker = `"${server}": {`;
  const start = lock.indexOf(marker);
  if (start === -1) throw new Error(`Compiled workflow has no ${server} MCP server`);
  let depth = 0;
  let quoted = false;
  for (let index = start + marker.length - 1; index < lock.length; index++) {
    const char = lock[index];
    if (quoted) {
      if (char === "\\") index++;
      else if (char === '"') quoted = false;
    } else if (char === '"') quoted = true;
    else if (char === "{") depth++;
    else if (char === "}" && --depth === 0) {
      // The gateway heredoc escapes `$` so the shell leaves gateway variables intact.
      return JSON.parse(lock.slice(start + marker.length - 1, index + 1).replace(/\\\$\{/g, "${"));
    }
  }
  throw new Error(`Unterminated ${server} MCP server configuration`);
}

// ---------------------------------------------------------------------------
// Fixtures and replay.

/** @param {...string} parts */
function stateDir(...parts) {
  if (!process.getuid) throw new Error("Private LSP integration state requires POSIX directory permissions");
  const uid = process.getuid();
  const requested = path.resolve(process.env.GH_AW_LSP_INTEGRATION_STATE || path.join(process.env.RUNNER_TEMP || os.tmpdir(), "lsp-integration"));
  // Resolve platform aliases such as macOS /var, but never follow the state directory itself.
  let parent = path.dirname(requested);
  while (!fs.lstatSync(parent, { throwIfNoEntry: false })) parent = path.dirname(parent);
  const base = path.join(fs.realpathSync(parent), path.relative(parent, requested));
  const parents = [];
  for (let dir = path.dirname(base); dir !== path.dirname(dir); dir = path.dirname(dir)) parents.unshift(dir);
  for (const dir of parents) {
    fs.mkdirSync(dir, { recursive: true, mode: 0o700 });
    const stat = fs.lstatSync(dir);
    // A sticky parent such as /tmp allows creation but protects our directory entry.
    if (!stat.isDirectory() || (stat.uid !== uid && stat.uid !== 0) || (stat.mode & 0o022 && !(stat.mode & 0o1000))) {
      throw new Error(`Unsafe LSP integration state parent: ${dir}`);
    }
  }
  let dir = base;
  for (const part of ["", ...parts]) {
    dir = path.join(dir, part);
    fs.mkdirSync(dir, { recursive: true, mode: 0o700 });
    const stat = fs.lstatSync(dir);
    if (!stat.isDirectory() || stat.uid !== uid || (stat.mode & 0o077) !== 0) {
      throw new Error(`LSP integration state requires a private directory: ${dir}. Start with a fresh empty directory, not previously shared files.`);
    }
  }
  return dir;
}

/** @param {string} prefix */
function freshDir(prefix) {
  const dir = fs.mkdtempSync(path.join(stateDir("work"), `${prefix}-`));
  // Isolated containers run as an unprivileged user and need to traverse these trees.
  fs.chmodSync(dir, 0o755);
  return dir;
}

function ghAwBinary() {
  if (process.env.GH_AW_BIN) return process.env.GH_AW_BIN;
  const binary = path.join(stateDir(), "gh-aw");
  if (!fs.existsSync(binary)) execFileSync("go", ["build", "-o", binary, "./cmd/gh-aw"], { cwd: ROOT, stdio: "inherit" });
  return binary;
}

/** @param {string} language @param {"agent"|"structural"|"mcp"} mode */
function compileFixture(language, mode) {
  const workflows = stateDir("fixtures", ".github", "workflows");
  const dir = path.dirname(path.dirname(workflows));
  const name = `${mode}-${language}`;
  const lock = path.join(workflows, `${name}.lock.yml`);
  if (fs.existsSync(lock)) return fs.readFileSync(lock, "utf8");
  if (!fs.existsSync(path.join(dir, ".git"))) execFileSync("git", ["init", "-q"], { cwd: dir });
  const options = { agent: "", structural: "    agent: false\n    structural-diffs: true\n", mcp: "    agent: false\n    mcp: true\n" }[mode];
  const source = `---\non: workflow_dispatch\nstrict: false\nengine: copilot\npermissions:\n  copilot-requests: write\ntools:\n  lsp:\n    languages: [${language}]\n${options}---\nLSP integration fixture.\n`;
  fs.writeFileSync(path.join(workflows, `${name}.md`), source, { mode: 0o600 });
  execFileSync(ghAwBinary(), ["compile", name], { cwd: dir, stdio: ["ignore", "ignore", "inherit"] });
  return fs.readFileSync(lock, "utf8");
}

/** Mirrors actions/setup/setup.sh for the files LSP steps consume. @param {string} runnerTemp */
function stageActions(runnerTemp) {
  const destination = path.join(runnerTemp, "gh-aw", "actions");
  fs.mkdirSync(destination, { recursive: true });
  for (const file of fs.readdirSync(path.join(SETUP, "js"))) {
    if ((file.endsWith(".cjs") && !file.endsWith(".test.cjs")) || (file.endsWith(".json") && !file.startsWith("package"))) {
      fs.copyFileSync(path.join(SETUP, "js", file), path.join(destination, file));
    }
  }
  for (const file of fs.readdirSync(path.join(SETUP, "sh"))) {
    if (file.endsWith(".sh")) {
      fs.copyFileSync(path.join(SETUP, "sh", file), path.join(destination, file));
      fs.chmodSync(path.join(destination, file), 0o755);
    }
  }
  for (const project of ["typescript-lsp", "yaml-lsp"]) {
    fs.mkdirSync(path.join(destination, project), { recursive: true });
    for (const file of ["package.json", "package-lock.json"]) fs.copyFileSync(path.join(SETUP, project, file), path.join(destination, project, file));
  }
}

/** @param {string} shell @param {string} script */
function shellCommand(shell, script) {
  const resolved = { bash: "bash --noprofile --norc -eo pipefail {0}", sh: "sh -e {0}" }[shell] ?? shell;
  const parts = resolved.split(/\s+/).filter(Boolean);
  const args = parts.slice(1).map(part => (part === "{0}" ? script : part));
  if (!parts.includes("{0}")) args.push(script);
  return { command: parts[0], args };
}

/** @param {string} file */
function readCommandFile(file) {
  if (!fs.existsSync(file)) return [];
  const lines = fs.readFileSync(file, "utf8").split("\n");
  /** @type {[string, string][]} */
  const entries = [];
  for (let index = 0; index < lines.length; index++) {
    const line = lines[index];
    if (!line) continue;
    const heredoc = /^([^=<]+)<<(.+)$/.exec(line);
    if (heredoc) {
      const value = [];
      for (index++; index < lines.length && lines[index] !== heredoc[2]; index++) value.push(lines[index]);
      entries.push([heredoc[1], value.join("\n")]);
    } else {
      const separator = line.indexOf("=");
      if (separator === -1) throw new Error(`Invalid command file line: ${line}`);
      entries.push([line.slice(0, separator), line.slice(separator + 1)]);
    }
  }
  return entries;
}

/** @param {Record<string, string|undefined>} env @param {string} binary */
function which(env, binary) {
  for (const dir of (env.PATH || "").split(path.delimiter)) {
    const candidate = path.join(dir, binary);
    try {
      fs.accessSync(candidate, fs.constants.X_OK);
      return candidate;
    } catch {}
  }
  return "";
}

/** @param {Record<string, string|undefined>} env @param {string} command @param {string[]} args */
function capture(env, command, args) {
  return execFileSync(command, args, { env, encoding: "utf8", stdio: ["ignore", "pipe", "inherit"] }).trim();
}

const SETUP_ACTIONS = {
  "actions/setup-go": { tool: "go", input: "go-version", version: ["env", "GOVERSION"], prefix: /^go/ },
  "actions/setup-node": { tool: "node", input: "node-version", version: ["--version"], prefix: /^v/ },
};

/**
 * Stands in for a compiled setup action: the CI job installs the same toolchain, so verify the
 * version matches and return its bin directory to prepend, as the action's GITHUB_PATH would.
 * @param {Step} step
 */
function setupActionPath(step) {
  const setup = SETUP_ACTIONS[/** @type {keyof typeof SETUP_ACTIONS} */ (step.uses || "").split("@")[0]];
  if (!setup) return "";
  const binary = which(process.env, setup.tool);
  if (!binary) throw new Error(`${step.name}: ${setup.tool} is not installed on the runner`);
  const actual = capture(process.env, binary, setup.version).replace(setup.prefix, "");
  const expected = step.with[setup.input];
  if (!expected || (actual !== expected && !actual.startsWith(`${expected}.`))) throw new Error(`${step.name}: runner ${setup.tool} ${actual} does not match compiled ${setup.input} ${expected}`);
  return path.dirname(binary);
}

/** @param {Record<string, string>} values @param {string} context */
function rejectExpressions(values, context) {
  for (const [key, value] of Object.entries(values)) {
    if (value.includes("${{")) throw new Error(`${context}: ${key} depends on a GitHub expression the replay cannot evaluate`);
  }
}

/**
 * Runs compiled steps in order, honouring GITHUB_ENV and GITHUB_PATH like the runner.
 * @param {Step[]} steps @param {{runnerTemp: string, workspace: string, env?: Record<string,string>, skip?: Set<string>}} options
 */
function replay(steps, { runnerTemp, workspace, env: base = {}, skip = new Set() }) {
  /** @type {Record<string, string|undefined>} */
  const env = { ...process.env, ...base, RUNNER_TEMP: runnerTemp, GITHUB_WORKSPACE: workspace };
  const scratch = fs.mkdtempSync(path.join(stateDir("work"), "steps-"));
  steps.forEach((step, index) => {
    if (skip.has(step.name)) return;
    const stepEnv = { ...env, ...step.env };
    const files = { GITHUB_ENV: path.join(scratch, `${index}.env`), GITHUB_PATH: path.join(scratch, `${index}.path`), GITHUB_OUTPUT: path.join(scratch, `${index}.out`) };
    console.log(`::group::Replay compiled step: ${step.name}`);
    try {
      rejectExpressions(step.env, step.name);
      if (step.run !== undefined) {
        rejectExpressions({ run: step.run }, step.name);
        const script = path.join(scratch, `${index}.sh`);
        fs.writeFileSync(script, step.run);
        const { command, args } = shellCommand(step.shell || DEFAULT_SHELL, script);
        const result = spawnSync(command, args, { cwd: path.resolve(workspace, step["working-directory"] || "."), env: { ...stepEnv, ...files }, stdio: "inherit" });
        if (result.status !== 0) throw new Error(`Compiled step "${step.name}" failed with ${result.status ?? result.signal}`);
      } else if (step.uses?.startsWith("actions/github-script@")) {
        rejectExpressions(step.with, step.name);
        runGitHubScript(step.with.script, { ...stepEnv, ...files }, workspace);
      } else {
        const bin = setupActionPath(step);
        if (!bin) throw new Error(`Compiled step "${step.name}" uses ${step.uses}, which the LSP replay does not support`);
        fs.writeFileSync(files.GITHUB_PATH, `${bin}\n`);
      }
    } finally {
      console.log("::endgroup::");
    }
    for (const [key, value] of readCommandFile(files.GITHUB_ENV)) env[key] = value;
    if (fs.existsSync(files.GITHUB_PATH)) {
      for (const dir of fs.readFileSync(files.GITHUB_PATH, "utf8").split("\n").filter(Boolean).reverse()) env.PATH = `${dir}${path.delimiter}${env.PATH}`;
    }
  });
  return env;
}

/** Executes a github-script body inside the same AsyncFunction wrapper the action uses. @param {string} script @param {Record<string,string|undefined>} env @param {string} cwd */
function runGitHubScript(script, env, cwd) {
  const runner = `
const AsyncFunction = Object.getPrototypeOf(async function () {}).constructor;
const core = {
  info: message => console.log(message),
  debug: () => {},
  warning: message => console.log("::warning::" + message),
  error: message => console.log("::error::" + message),
  setFailed: message => { console.log("::error::" + message); process.exitCode = 1; },
  setOutput: () => {},
  exportVariable: (name, value) => require("node:fs").appendFileSync(process.env.GITHUB_ENV, name + "=" + value + "\\n"),
};
new AsyncFunction("require", "core", "github", "context", "exec", "io", "getOctokit", process.env.GH_AW_REPLAY_SCRIPT)(require, core, {}, {}, {}, {}, () => {})
  .catch(error => { console.error(error); process.exitCode = 1; });
`;
  const result = spawnSync(process.execPath, ["-e", runner], { cwd, env: { ...env, GH_AW_REPLAY_SCRIPT: script }, stdio: "inherit" });
  if (result.status !== 0) throw new Error("Compiled github-script step failed");
}

/** @param {Step[]} steps @param {string[]} names */
function pick(steps, names) {
  return names.map(name => {
    const step = steps.find(candidate => candidate.name === name);
    if (!step) throw new Error(`Compiled workflow is missing step "${name}"`);
    return step;
  });
}

/** @param {string} key @param {string} value */
function exportValue(key, value) {
  console.log(`${key}=${value}`);
  if (process.env.GITHUB_ENV) fs.appendFileSync(process.env.GITHUB_ENV, `${key}=${value}\n`);
}

// ---------------------------------------------------------------------------
// Commands.

/** @param {string} language */
function requireLanguage(language) {
  if (!Object.hasOwn(LANGUAGES, language)) throw new Error(`Unknown LSP language: ${language}. Expected one of ${ALL.join(", ")}`);
  return LANGUAGES[language];
}

/** Emits the toolchain versions the compiler pins, for the job's setup actions. @param {string} language */
function plan(language) {
  const { structural, mcp, prefixes } = requireLanguage(language);
  const steps = [
    ...(prefixes.length ? parseSteps(compileFixture(language, "agent"), "agent") : []),
    ...(structural ? parseSteps(compileFixture(language, "structural"), "structural_diffs") : []),
    ...(mcp ? parseSteps(compileFixture(language, "mcp"), "agent") : []),
  ];
  /** @type {Record<string, Set<string>>} */
  const versions = { "go-version": new Set(), "node-version": new Set() };
  for (const step of steps) {
    for (const key of Object.keys(versions)) {
      if (step.uses && step.with[key]) versions[key].add(step.with[key]);
    }
  }
  const output = [];
  for (const [key, values] of Object.entries(versions)) {
    if (values.size > 1) throw new Error(`Compiled ${language} fixtures disagree on ${key}: ${[...values].join(", ")}`);
    output.push(`${key}=${[...values][0] ?? ""}`);
  }
  console.log(output.join("\n"));
  if (process.env.GITHUB_OUTPUT) fs.appendFileSync(process.env.GITHUB_OUTPUT, output.join("\n") + "\n");
}

const AGENT_INSTALL = /^(Setup (Go|Node\.js)|Capture GOROOT for AWF chroot mode|Install .* LSP dependencies)$/;

/** Replays the agent job's rendered installs and exports the provisioned server. @param {string} language */
async function provision(language) {
  const config = requireLanguage(language);
  if (!config.prefixes.length) throw new Error(`${language} is MCP-only; use the mcp replay to provision and test it`);
  const steps = parseSteps(compileFixture(language, "agent"), "agent").filter(step => AGENT_INSTALL.test(step.name));
  if (!steps.some(step => step.name.startsWith("Install "))) throw new Error(`Compiled ${language} agent job has no LSP install step`);
  const runnerTemp = freshDir(`agent-${language}`);
  stageActions(runnerTemp);
  const env = replay(steps, { runnerTemp, workspace: freshDir(`workspace-${language}`) });

  if (language === "rust") {
    // The PATH entry can be a rustup proxy; test the installed toolchain binary.
    const binary = capture(env, "rustup", ["which", "rust-analyzer"]);
    if (!binary || !fs.existsSync(binary)) throw new Error("rustup did not provision rust-analyzer");
    exportValue(config.variable, binary);
    const pinned = rustArchive();
    const archive = path.join(stateDir(), "rust-analyzer.gz");
    execFileSync("curl", ["--disable", "--proto", "=https", "--proto-redir", "=https", "-fsSL", "--max-time", "120", pinned.url, "-o", archive], { stdio: "inherit" });
    const digest = createHash("sha256").update(fs.readFileSync(archive)).digest("hex");
    if (digest !== pinned.sha256) throw new Error(`rust-analyzer archive digest mismatch: ${digest}`);
    pullIsolatedImage();
    exportValue("GH_AW_TEST_RUST_ANALYZER_ARCHIVE", archive);
    return;
  }

  const candidates = {
    typescript: path.join(runnerTemp, "gh-aw/engine-cli/typescript-lsp/node_modules/.bin/typescript-language-server"),
    javascript: path.join(runnerTemp, "gh-aw/engine-cli/typescript-lsp/node_modules/.bin/typescript-language-server"),
    markdown: path.join(runnerTemp, "gh-aw/engine-cli/markdown-lsp/bin/marksman"),
  };
  let binary = candidates[/** @type {keyof typeof candidates} */ language] || which(env, config.binary);
  if (!binary && language === "go") binary = path.join(capture(env, "go", ["env", "GOPATH"]), "bin", "gopls");
  if (!binary || !fs.existsSync(binary)) throw new Error(`Compiled ${language} install did not provision ${config.binary}`);
  exportValue(config.variable, binary);
  if (language === "typescript" || language === "javascript") exportValue("GH_AW_TEST_TYPESCRIPT_LSP_MODULES", path.join(runnerTemp, "gh-aw/engine-cli/typescript-lsp/node_modules"));
  if (language === "go") exportValue("GH_AW_TEST_GO_ROOT", capture(env, "go", ["env", "GOROOT"]));
  if (language === "yaml") {
    // The MCP backend runs the locked yaml-language-server project, not the agent's global install.
    const lock = compileFixture(language, "mcp");
    replay(pick(parseSteps(lock, "agent"), ["Setup Node.js", "Install YAML LSP for LSP MCP"]), { runnerTemp, workspace: freshDir("workspace-yaml-mcp") });
    exportValue("GH_AW_TEST_YAML_LSP_MODULES", path.join(runnerTemp, "gh-aw/lsp-mcp/yaml/node_modules"));
  }
}

function pullIsolatedImage() {
  const compiler = fs.readFileSync(path.join(ROOT, "pkg/workflow/lsp_mcp.go"), "utf8");
  const image = /\bisolatedLSPImage\s*=\s*"([^"]+@sha256:[a-f0-9]{64})"/.exec(compiler)?.[1];
  if (!image) throw new Error("Could not locate the pinned isolated LSP image");
  execFileSync("docker", ["pull", image], { stdio: "inherit" });
  return image;
}

/**
 * Requires every language test to pass; a skipped test means provisioning drifted.
 * @param {{testResults: {assertionResults: {title: string, fullName?: string, status: string}[]}[]}} report
 * @param {string[]} prefixes
 */
function assertReport(report, prefixes) {
  const results = report.testResults.flatMap(file => file.assertionResults);
  const failures = [];
  for (const prefix of prefixes) {
    const matching = results.filter(result => result.title.startsWith(prefix));
    if (!matching.length) failures.push(`no tests matched "${prefix}"`);
    for (const result of matching) {
      if (result.status !== "passed") failures.push(`${result.title}: ${result.status}`);
    }
  }
  if (failures.length) throw new Error(`LSP integration tests did not all pass:\n- ${failures.join("\n- ")}`);
  return results.filter(result => prefixes.some(prefix => result.title.startsWith(prefix))).length;
}

/** @param {string} value */
const escapeRegExp = value => value.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");

/**
 * Vitest matches -t against the full name, which prefixes describe titles separated by spaces.
 * @param {readonly string[]} prefixes
 */
const testNamePattern = prefixes => `(?:^|\\s)(?:${prefixes.map(escapeRegExp).join("|")})`;

/** @param {string} language */
function run(language) {
  const { prefixes } = requireLanguage(language);
  if (!prefixes.length) throw new Error(`${language} is MCP-only; use the mcp replay to provision and test it`);
  const output = path.join(freshDir(`vitest-${language}`), "report.json");
  const pattern = testNamePattern(prefixes);
  const cwd = path.join(SETUP, "js");
  const vitest = path.join(cwd, "node_modules", ".bin", "vitest");
  const result = spawnSync(
    vitest,
    [
      "run",
      "--no-file-parallelism",
      "lsp_structural_diff.integration.test.cjs",
      "lsp_mcp_server.test.cjs",
      "lsp_mcp_backends.test.cjs",
      "lsp_refactor.test.cjs",
      "-t",
      pattern,
      "--reporter=default",
      "--reporter=json",
      `--outputFile.json=${output}`,
    ],
    {
      cwd,
      env: { ...process.env, GH_AW_LSP_INTEGRATION_REQUIRED: language },
      stdio: "inherit",
    }
  );
  if (!fs.existsSync(output)) throw new Error(`vitest did not produce a report (exit ${result.status})`);
  const count = assertReport(JSON.parse(fs.readFileSync(output, "utf8")), prefixes);
  if (result.status !== 0) throw new Error(`vitest exited with ${result.status}`);
  console.log(`${language}: ${count} real-server integration test(s) passed`);
}

/** Source edits that add one symbol. */
const STRUCTURAL_FIXTURES = {
  go: { file: "sample.go", before: "package sample\n\nfunc keep(value int) int {\n\treturn value + 1\n}\n", after: "\nfunc addedSymbol(value int) int {\n\treturn keep(value) * 2\n}\n" },
  typescript: { file: "sample.ts", before: "export function keep(value: number): number {\n  return value + 1;\n}\n", after: "\nexport function addedSymbol(value: number): number {\n  return keep(value) * 2;\n}\n" },
  javascript: { file: "sample.js", before: "export function keep(value) {\n  return value + 1;\n}\n", after: "\nexport function addedSymbol(value) {\n  return keep(value) * 2;\n}\n" },
  python: { file: "sample.py", before: "def keep(value: int) -> int:\n    return value + 1\n", after: "\ndef added_symbol(value: int) -> int:\n    return keep(value) * 2\n" },
  yaml: { file: "sample.yaml", before: "keep:\n  value: 1\n", after: "addedSymbol:\n  value: 2\n" },
  markdown: { file: "sample.md", before: "# Keep\n\nText.\n", after: "\n## Added symbol\n\nMore text.\n" },
  csharp: { file: "Sample.cs", before: "public class Keep {}\n", after: "\npublic class AddedSymbol {}\n" },
};

const UNSUPPORTED_STRUCTURAL_FEATURES = {
  go: ["semanticTokens"],
  python: ["semanticTokens", "selectionRanges"],
  yaml: ["semanticTokens", "references"],
  markdown: ["selectionRanges"],
  csharp: ["semanticTokens", "references"],
};

/** @param {string} workspace @param {Record<string, string>} files */
function commitWorkspace(workspace, files) {
  for (const [name, text] of Object.entries(files)) {
    fs.mkdirSync(path.dirname(path.join(workspace, name)), { recursive: true, mode: 0o755 });
    fs.writeFileSync(path.join(workspace, name), text, { mode: 0o644 });
  }
  const git = (/** @type {string[]} */ ...args) => execFileSync("git", ["-c", "user.name=ci", "-c", "user.email=ci@example.com", "-c", "commit.gpgsign=false", ...args], { cwd: workspace, stdio: "ignore" });
  git("init", "-q");
  git("add", ".");
  git("commit", "-qm", "fixture");
}

/** @param {any} report @param {string} [language] */
function assertStructuralReport(report, language) {
  const failures = [];
  const unsupported = UNSUPPORTED_STRUCTURAL_FEATURES[language] ?? [];
  const expectedStatus = unsupported.length ? "partial" : "complete";
  if (report.status !== expectedStatus) failures.push(`status is ${report.status}, expected ${expectedStatus}`);
  for (const feature of ["symbols", "semanticTokens", "selectionRanges", "references"]) {
    const expected = unsupported.includes(feature) ? "unsupported" : "available";
    const coverage = report.coverage?.[feature];
    if (coverage?.[expected] !== 2 || Object.entries(coverage).some(([status, count]) => status !== expected && count !== 0)) {
      failures.push(`${feature} must be ${expected} on both snapshots`);
    }
  }
  if (!(report.summary?.structuralFiles >= 1)) failures.push("no structural files were reported");
  const observation = report.observations?.find((/** @type {any} */ item) => item.mode === "structural");
  if (!observation) failures.push("no structural observation");
  else if (!observation.edits?.some((/** @type {any} */ edit) => edit.operation === "added" && edit.evidence?.includes("symbols"))) failures.push("no symbol-backed added edit");
  if (failures.length) throw new Error(`Structural diff report is not acceptable:\n- ${failures.join("\n- ")}\n${JSON.stringify(report, null, 2).slice(0, 4000)}`);
}

/** Replays capture → isolated offline analysis exactly as compiled. @param {string} language */
function structural(language) {
  if (!requireLanguage(language).structural) throw new Error(`${language} has no structural backend on this branch`);
  const fixture = STRUCTURAL_FIXTURES[/** @type {keyof typeof STRUCTURAL_FIXTURES} */ language];
  const lock = compileFixture(language, "structural");
  const runnerTemp = freshDir(`structural-${language}`);
  const workspace = freshDir(`structural-workspace-${language}`);
  stageActions(runnerTemp);
  commitWorkspace(workspace, { [fixture.file]: fixture.before });

  const agent = parseSteps(lock, "agent");
  const [before, after] = pick(agent, ["Capture structural diff snapshots (before)", "Capture structural diff snapshots (after)"]);
  replay([before], { runnerTemp, workspace });
  fs.appendFileSync(path.join(workspace, fixture.file), fixture.after);
  replay([after], { runnerTemp, workspace });

  // Stand in for the artifact hand-off between the agent and analysis jobs.
  const input = path.join(runnerTemp, "gh-aw-lsp-input");
  fs.mkdirSync(input, { recursive: true });
  fs.copyFileSync(path.join(runnerTemp, "gh-aw/structural-diff-input/snapshots.json"), path.join(input, "snapshots.json"));

  const handled = new Set(["Checkout actions folder", "Setup Scripts", "Download structural diff snapshots", "Upload structural diff evidence"]);
  const steps = parseSteps(lock, "structural_diffs");
  pick(steps, [...handled, "Analyze structural changes offline"]);
  replay(steps, { runnerTemp, workspace, env: parseJobEnv(lock, "structural_diffs"), skip: handled });

  const report = JSON.parse(fs.readFileSync(path.join(runnerTemp, "gh-aw-lsp-result/structural-diffs.json"), "utf8"));
  assertStructuralReport(report, language);
  console.log(`${language}: structural analysis ${report.status} with ${report.summary.structuralFiles} structural file(s)`);
}

/** @param {string} path @param {number} line @param {number} start @param {number} end */
const reference = (path, line, start, end) => ({ path, range: { start: { line, character: start }, end: { line, character: end } } });

const TYPESCRIPT_MCP = /** @param {string} extension */ extension => ({
  files: {
    [`${extension === "ts" ? "tsconfig" : "jsconfig"}.json`]: '{"include":["src"]}',
    [`src/a.${extension}`]: `export class Greeter {\n  greet(name${extension === "ts" ? ": string" : ""}) { return name; }\n}\n`,
    [`src/b.${extension}`]: 'import { Greeter } from "./a";\nnew Greeter().greet("x");\n',
  },
  install: ["Setup Node.js", "Install TypeScript LSP dependencies"],
  list: [`src/a.${extension}`, ["Greeter", "greet"]],
  find: { args: { query: "greet", kind: 6 }, symbol: [`src/a.${extension}`, { line: 1, character: 2 }], references: [reference(`src/b.${extension}`, 1, 14, 19)] },
});

/**
 * Expected answers mirror the pinned-server unit tests in lsp_mcp_server.test.cjs and
 * lsp_mcp_backends.test.cjs, here served through the compiled container instead.
 * @type {Record<string, {files: Record<string,string>, install: string[], list: [string, string[]], find?: {args: Record<string, unknown>, symbol: [string, {line: number, character: number}], references?: unknown[]}, workspaceCheck?: {query: string, path: string, name: string, referencePath: string}}>}
 */
const MCP_FIXTURES = {
  go: {
    files: {
      "go.mod": "module example.com/demo\n\ngo 1.21\n",
      "greet/greet.go": "package greet\n\ntype Greeter struct{}\n\nfunc (Greeter) Greet(name string) string { return name }\n",
      "main.go": 'package main\n\nimport "example.com/demo/greet"\n\nfunc main() { greet.Greeter{}.Greet("x") }\n',
    },
    install: ["Setup Go", "Capture GOROOT for AWF chroot mode", "Install pinned gopls for LSP MCP"],
    list: ["greet/greet.go", ["Greeter", "(Greeter).Greet"]],
    find: { args: { query: "Greet", kind: 6 }, symbol: ["greet/greet.go", { line: 4, character: 15 }], references: [reference("main.go", 4, 30, 35)] },
  },
  typescript: TYPESCRIPT_MCP("ts"),
  javascript: TYPESCRIPT_MCP("js"),
  python: {
    files: {
      "api.py": "class Greeter:\n    def greet(self, name: str) -> str:\n        return name\n",
      "usage.py": 'from api import Greeter\ninstance = Greeter()\ninstance.greet("Ada")\n',
    },
    install: ["Setup Node.js", "Install Python LSP MCP dependencies"],
    list: ["api.py", ["Greeter", "greet", "name"]],
    find: { args: { query: "greet", path: "api.py", kind: 6 }, symbol: ["api.py", { line: 1, character: 8 }], references: [reference("usage.py", 2, 9, 14)] },
  },
  java: {
    files: {
      "src/example/Greeter.java": "package example;\n\npublic class Greeter {}\n",
      "src/example/Usage.java": "package example;\n\nclass Usage { Greeter greeter; }\n",
    },
    install: ["Install Java language server for LSP MCP"],
    list: ["src/example/Greeter.java", ["example", "Greeter"]],
    get: "Greeter",
    workspaceCheck: { query: "Greeter", path: "src/example/Greeter.java", name: "Greeter", referencePath: "src/example/Usage.java" },
  },
  rust: {
    files: {
      "src/lib.rs": "mod shapes;\npub fn area() -> u32 { shapes::square(2) }\n",
      "src/shapes.rs": "pub fn square(side: u32) -> u32 { side * side }\n",
    },
    install: ["Install pinned read-only Rust LSP"],
    list: ["src/shapes.rs", ["square"]],
    workspaceCheck: { query: "square", path: "src/shapes.rs", name: "square", referencePath: "src/lib.rs" },
  },
  csharp: {
    files: {
      "Greeter.cs": "public class Greeter {}\n",
      "Usage.cs": "internal class Usage { private Greeter? greeter; }\n",
    },
    install: ["Install pinned Roslyn C# language server for LSP MCP"],
    list: ["Greeter.cs", ["Greeter"]],
    workspaceCheck: { query: "Greeter", path: "Greeter.cs", name: "Greeter", referencePath: "Usage.cs" },
  },
  markdown: {
    files: {
      "README.md": "# Project Title\n\nSee [setup](docs/setup.md#install-steps).\n\n## Usage\n\nRefer to [the usage](#usage) section.\n",
      "docs/setup.md": "# Setup\n\n## Install Steps\n\nBack to [readme](../README.md#usage).\n",
    },
    install: ["Install Markdown LSP for LSP MCP"],
    list: ["README.md", ["Project Title", "Usage"]],
    find: { args: { query: "Install" }, symbol: ["docs/setup.md", { line: 2, character: 3 }], references: [reference("README.md", 2, 4, 40)] },
  },
  yaml: {
    // yaml-language-server 1.15.0 has no workspace symbols, so only document symbols are served.
    files: { "config.yaml": "server:\n  host: localhost\n  port: 80\nname: demo\n" },
    install: ["Setup Node.js", "Install YAML LSP for LSP MCP"],
    list: ["config.yaml", ["server", "host", "port", "name"]],
  },
};

/** @param {{container: string, entrypoint: string, entrypointArgs: string[], mounts: string[], args: string[]}} server @param {Record<string,string>} variables @param {boolean} diagnostics */
function dockerArgs(server, variables, diagnostics = false) {
  /** @param {string} value */
  const expand = value =>
    value.replace(/\$\{([A-Z_][A-Z0-9_]*)\}/g, (_, name) => {
      if (!Object.hasOwn(variables, name)) throw new Error(`Unresolved gateway variable ${name}`);
      return variables[name];
    });
  return [
    "run",
    "--rm",
    "-i",
    ...(diagnostics ? ["--env", `DEBUG=${LSP_DIAGNOSTICS_NAMESPACE}`] : []),
    ...server.args.map(expand),
    ...server.mounts.flatMap(mount => ["-v", expand(mount)]),
    "--entrypoint",
    server.entrypoint,
    server.container,
    ...server.entrypointArgs.map(expand),
  ];
}

/** @param {import("node:stream").Readable} input @param {NodeJS.WritableStream} output */
function forwardLspDiagnostics(input, output = process.stdout) {
  let line = "";
  let dropping = false;
  let emitted = 0;
  input.on("data", (/** @type {Buffer} */ chunk) => {
    for (let start = 0; start < chunk.length && emitted < MAX_LSP_DIAGNOSTICS;) {
      const newline = chunk.indexOf(10, start);
      const end = newline === -1 ? chunk.length : newline;
      // Forward only complete MCP logger records to the Actions step log.
      if (!dropping && line.length + end - start <= 160) line += chunk.toString("latin1", start, end);
      else dropping = true;
      if (newline === -1) break;
      const message = !dropping && /^\[\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}\.\d{3}Z\] \[lsp:workspace\] ([\s\S]+)$/u.exec(line)?.[1];
      if (message && isLspDiagnosticMessage(message)) {
        output.write(line + "\n");
        emitted++;
      }
      line = "";
      dropping = false;
      start = end + 1;
    }
  });
}

/** Minimal line-delimited JSON-RPC client for the stdio MCP server. @param {import("node:child_process").ChildProcessWithoutNullStreams} child */
function rpcClient(child, diagnostics = false) {
  let buffer = "";
  let nextId = 1;
  /** @type {Map<number, (value: any) => void>} */
  const pending = new Map();
  const failResponse = Symbol("invalid MCP response");
  child.stdout.setEncoding("utf8");
  child.stdout.on("data", chunk => {
    buffer += chunk;
    for (let index = buffer.indexOf("\n"); index !== -1; index = buffer.indexOf("\n")) {
      const line = buffer.slice(0, index);
      buffer = buffer.slice(index + 1);
      if (!line.trim()) continue;
      let message;
      try {
        message = JSON.parse(line);
        if (diagnostics && (!message || typeof message !== "object")) throw new Error("Invalid MCP response");
      } catch (error) {
        if (!diagnostics) throw error;
        for (const finish of pending.values()) finish(failResponse);
        pending.clear();
        return;
      }
      pending.get(message.id)?.(message);
      pending.delete(message.id);
    }
  });
  /** @param {string} method @param {unknown} params */
  return (method, params) =>
    new Promise((resolve, reject) => {
      const id = nextId++;
      const timer = setTimeout(() => reject(new Error(`MCP ${method} timed out`)), 60000);
      pending.set(id, message => {
        clearTimeout(timer);
        if (message === failResponse) reject(new Error(`MCP ${method} returned an invalid response`));
        else if (message.error) reject(new Error(diagnostics ? `MCP ${method} failed` : `MCP ${method} failed: ${JSON.stringify(message.error)}`));
        else resolve(message.result);
      });
      child.stdin.write(JSON.stringify({ jsonrpc: "2.0", id, method, params }) + "\n");
    });
}

/** @param {(method: string, params: unknown) => Promise<any>} request @param {string} name @param {unknown} args */
async function callTool(request, name, args, diagnostics = false) {
  const deadline = Date.now() + 120000;
  for (;;) {
    const result = await request("tools/call", { name, arguments: args });
    const text = result.content?.[0]?.text ?? "";
    if (!result.isError) {
      try {
        return JSON.parse(text);
      } catch (error) {
        if (diagnostics) throw new Error(`MCP ${name} returned invalid JSON`);
        throw error;
      }
    }
    if (text !== LSP_INITIALIZING || Date.now() >= deadline) throw new Error(diagnostics ? `MCP ${name} failed` : `MCP ${name} failed: ${text}`);
    await new Promise(resolve => setTimeout(resolve, 250));
  }
}

/** @param {unknown} actual @param {unknown} expected @param {string} label */
function assertEqual(actual, expected, label, diagnostics = false) {
  if (JSON.stringify(actual) !== JSON.stringify(expected)) throw new Error(diagnostics ? `${label}: unexpected result` : `${label}: expected ${JSON.stringify(expected)}, got ${JSON.stringify(actual)}`);
}

/** @param {ReturnType<typeof rpcClient>} request @param {string} language @param {string[]} expectedTools */
async function checkMcpReplay(request, language, expectedTools, diagnostics = false) {
  const fixture = MCP_FIXTURES[language];
  const tool = (/** @type {string} */ name, /** @type {unknown} */ args) => callTool(request, name, args, diagnostics);
  const checkEqual = (/** @type {unknown} */ actual, /** @type {unknown} */ expected, /** @type {string} */ label) => assertEqual(actual, expected, label, diagnostics);
  await request("initialize", { protocolVersion: "2025-06-18", capabilities: {}, clientInfo: { name: "lsp-integration", version: "1.0.0" } });
  const tools = await request("tools/list", {});
  checkEqual(tools.tools.map((/** @type {{name: string}} */ entry) => entry.name).sort(), [...expectedTools].sort(), "tools/list");
  const warmed = await request("tools/call", { name: "get_symbol", arguments: { id: LSP_WARMUP_ID } });
  if (warmed?.isError !== true || warmed.content?.[0]?.text !== LSP_STALE_ID) throw new Error("MCP LSP warm-up was not acknowledged");
  const listed = await tool("list_symbols", { path: fixture.list[0] });
  checkEqual(
    listed.symbols.map((/** @type {{name: string}} */ symbol) => symbol.name),
    fixture.list[1],
    "list_symbols"
  );
  const listedSymbol = listed.symbols.find((/** @type {{name: string}} */ symbol) => symbol.name === (fixture.get ?? fixture.list[1][0]));
  checkEqual((await tool("get_symbol", { id: listedSymbol.id })).symbol, listedSymbol, "get_symbol");
  if (fixture.find) {
    const { symbols } = await tool("find_symbol", fixture.find.args);
    checkEqual(
      symbols.map((/** @type {any} */ symbol) => [symbol.path, symbol.selectionRange.start]),
      [fixture.find.symbol],
      "find_symbol"
    );
    if (fixture.find.references) {
      const { references } = await tool("find_references", { id: symbols[0].id });
      checkEqual(references, fixture.find.references, "find_references");
    }
  }
  if (fixture.workspaceCheck) {
    const check = fixture.workspaceCheck;
    const { symbols, unavailable } = await tool("find_symbol", { query: check.query });
    if (unavailable?.length) throw new Error(diagnostics ? "find_symbol reported backend unavailable" : `find_symbol reported backend unavailable: ${JSON.stringify(unavailable)}`);
    const matches = symbols.filter((/** @type {{path: string, name: string}} */ symbol) => symbol.path === check.path && symbol.name.endsWith(check.name));
    checkEqual(matches.length, 1, diagnostics ? "find_symbol" : `find_symbol ${check.path}:${check.name}`);
    const { references } = await tool("find_references", { id: matches[0].id });
    checkEqual(
      references.map((/** @type {{path: string}} */ item) => item.path),
      [check.referencePath],
      "find_references paths"
    );
  }
}

/** Replays the compiled snapshot/install steps and drives the rendered MCP container. @param {string} language */
async function mcp(language) {
  if (!requireLanguage(language).mcp) throw new Error(`${language} has no MCP backend on this branch`);
  const fixture = MCP_FIXTURES[language];
  const lock = compileFixture(language, "mcp");
  const runnerTemp = freshDir(`mcp-${language}`);
  const workspace = freshDir(`mcp-workspace-${language}`);
  stageActions(runnerTemp);
  commitWorkspace(workspace, fixture.files);
  const environment = replay(pick(parseSteps(lock, "agent"), [...fixture.install, "Snapshot source for LSP MCP"]), { runnerTemp, workspace });

  const server = extractMcpServer(lock, "lsp");
  const diagnostics = debugEnabled(LSP_DIAGNOSTICS_NAMESPACE);
  execFileSync("docker", ["pull", server.container], { stdio: "inherit" });
  const child = spawn(
    "docker",
    dockerArgs(
      server,
      { GH_AW_MCP_ENV_RUNNER_TEMP: runnerTemp, GH_AW_MCP_ENV_GITHUB_WORKSPACE: workspace, GH_AW_MCP_ENV_GH_AW_LSP_MCP_UID: environment.GH_AW_LSP_MCP_UID, GH_AW_MCP_ENV_GH_AW_LSP_MCP_GID: environment.GH_AW_LSP_MCP_GID },
      diagnostics
    ),
    { stdio: ["pipe", "pipe", diagnostics ? "pipe" : "inherit"] }
  );
  if (child.stderr) forwardLspDiagnostics(child.stderr);
  const exited = new Promise(resolve => {
    child.once("close", (code, signal) => {
      if (signal || code) emitLspDiagnostic("container", signal ? "signaled" : code === 137 ? "exit_137" : "exit_nonzero");
      resolve(undefined);
    });
  });
  try {
    await checkMcpReplay(rpcClient(child, diagnostics), language, server.tools, diagnostics);
    console.log(`${language}: LSP MCP container answered compiled symbol queries`);
  } finally {
    child.stdin.end();
    const timer = setTimeout(() => child.kill("SIGKILL"), 10000);
    await exited;
    clearTimeout(timer);
  }
}

async function main() {
  const [command, language] = process.argv.slice(2);
  switch (command) {
    case "select": {
      const languages = selectForEvent(process.env, args => execFileSync("git", args, { cwd: ROOT, encoding: "utf8" }));
      console.log(`LSP integration languages: ${languages.join(", ") || "(none)"}`);
      if (process.env.GITHUB_OUTPUT) fs.appendFileSync(process.env.GITHUB_OUTPUT, `lsp-languages=${JSON.stringify(languages)}\n`);
      return;
    }
    case "plan":
      return plan(language);
    case "provision":
      return provision(language);
    case "run":
      return run(language);
    case "structural":
      return structural(language);
    case "mcp":
      return mcp(language);
    default:
      throw new Error("Usage: lsp-integration.cjs <select|plan|provision|run|structural|mcp> [language]");
  }
}

if (require.main === module) {
  main().catch(error => {
    console.error(`::error::${error instanceof Error ? error.message : String(error)}`);
    process.exitCode = 1;
  });
}

module.exports = {
  LANGUAGES,
  assertReport,
  assertStructuralReport,
  checkMcpReplay,
  decodeScalar,
  dockerArgs,
  extractMcpServer,
  forwardLspDiagnostics,
  parseJobEnv,
  parseSteps,
  readCommandFile,
  rpcClient,
  selectForEvent,
  selectLanguages,
  shellCommand,
  stateDir,
  testNamePattern,
};
