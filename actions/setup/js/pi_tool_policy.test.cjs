import { afterEach, describe, expect, it, vi } from "vitest";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { execFile, spawnSync } from "node:child_process";
import { promisify } from "node:util";

const { default: policyExtension, isPiBashAllowed } = await import("./pi_tool_policy.cjs");

afterEach(() => vi.unstubAllEnvs());

describe("Pi tool policy", () => {
  it.each([{}, { edit: true }, { edit: false }])("preserves the main-agent edit policy: %j", policy => {
    vi.stubEnv("GH_AW_PI_TOOL_POLICY", JSON.stringify(policy));
    const handlers = {};
    policyExtension({ on: (name, handler) => (handlers[name] = handler) });
    for (const toolName of ["edit", "write"]) {
      const result = handlers.tool_call({ toolName, input: { path: "repository.txt" } }, { cwd: process.cwd() });
      if (policy.edit === false) expect(result).toMatchObject({ block: true });
      else expect(result).toBeUndefined();
    }
  });

  it("blocks and aborts if the shared budget cannot be enforced", () => {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), "pi-tool-budget-failure-"));
    const root = path.join(dir, "not-a-directory");
    fs.writeFileSync(root, "Fixture");
    vi.stubEnv("GH_AW_PI_TOOL_BUDGET_DIR", root);
    vi.stubEnv("GH_AW_MAX_TOOL_CALLS", "1");
    const handlers = {};
    policyExtension({ on: (name, handler) => (handlers[name] = handler) });
    const ctx = { abort: vi.fn() };
    const previousExitCode = process.exitCode;
    try {
      expect(handlers.tool_call({ toolName: "read" }, ctx)).toMatchObject({ block: true, reason: expect.stringContaining("Cannot enforce") });
      expect(ctx.abort).toHaveBeenCalledOnce();
      expect(process.exitCode).toBe(1);
    } finally {
      process.exitCode = previousExitCode;
      fs.rmSync(dir, { recursive: true, force: true });
    }
  });
  it("reserves finite budget slots atomically across concurrent processes", async () => {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), "pi-tool-budget-processes-"));
    const script = `const { reservePiBudget } = require(${JSON.stringify(path.join(process.cwd(), "pi_tool_policy.cjs"))}); console.log(reservePiBudget("calls", 0, 3));`;
    try {
      const results = await Promise.all(Array.from({ length: 6 }, () => promisify(execFile)(process.execPath, ["-e", script], { env: { ...process.env, GH_AW_PI_TOOL_BUDGET_DIR: dir } })));
      const reserved = results
        .map(result => Number(result.stdout))
        .filter(slot => slot <= 3)
        .sort();
      expect(reserved).toEqual([1, 2, 3]);
      expect(results.filter(result => Number(result.stdout) === 4)).toHaveLength(3);
    } finally {
      fs.rmSync(dir, { recursive: true, force: true });
    }
  });
  it("shares tool-call budget reservations between parent and child policies", () => {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), "pi-tool-budget-"));
    vi.stubEnv("GH_AW_PI_TOOL_BUDGET_DIR", dir);
    vi.stubEnv("GH_AW_MAX_TOOL_CALLS", "2");
    const parent = {};
    const child = {};
    policyExtension({ on: (name, handler) => (parent[name] = handler) });
    policyExtension({ on: (name, handler) => (child[name] = handler) });
    try {
      expect(parent.tool_call({ toolName: "subagent" }, {})).toBeUndefined();
      expect(child.tool_call({ toolName: "read" }, {})).toBeUndefined();
      expect(parent.tool_call({ toolName: "read" }, {})).toMatchObject({ block: true });
      expect(child.tool_call({ toolName: "read" }, {})).toMatchObject({ block: true });
    } finally {
      fs.rmSync(dir, { recursive: true, force: true });
    }
  });
  it.each([
    "echo ok && curl example.test",
    "echo $(curl example.test)",
    "echo `curl example.test`",
    "echo ok & curl example.test",
    "echo ok >file",
    "(echo ok)",
    "if curl example.test; then echo ok; fi",
    "echo allowed # '\nprintf blocked\n# '",
  ])("refuses ambiguous or out-of-scope commands: %s", command => {
    expect(isPiBashAllowed(command, ["echo"])).toBe(false);
  });

  it.each([
    'X=a"b echo " forbidden_probe',
    "X=a'b echo ' forbidden_probe",
    `X=a"b Y='" forbidden_probe ' Z='`,
    "X=${Y:- echo } forbidden_probe",
    "X=${Y:-' echo '} forbidden_probe",
    String.raw`X=a\ echo forbidden_probe`,
    "X=\\\necho forbidden_probe",
    "X=a\\\necho forbidden_probe",
    "echo $(forbidden_probe)",
    "echo `forbidden_probe`",
    'echo "$(forbidden_probe)"',
    "echo $[1] && forbidden_probe",
    "echo ok; forbidden_probe",
    "echo ok | forbidden_probe",
    "echo ok || true; X='a b' forbidden_probe",
  ])("refuses commands where Bash reaches a disallowed command: %j", command => {
    const result = spawnSync("bash", ["--noprofile", "--norc", "-c", 'forbidden_probe() { builtin printf "\\nMOCK_REACHED\\n"; }\n' + command], { env: {}, encoding: "utf8", timeout: 2000 });
    expect(result.error).toBeUndefined();
    expect(result.stdout).toContain("MOCK_REACHED");
    for (const allowed of [["echo"], ["echo:*"], ["echo *"], ["echo", "true"]]) {
      expect(isPiBashAllowed(command, allowed), JSON.stringify(allowed)).toBe(false);
    }
  });

  it.each(["then", "!", "do"])("treats %s after an assignment as the command name", word => {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), "pi-bash-keyword-"));
    try {
      fs.writeFileSync(path.join(dir, word), "#!/bin/sh\necho MOCK_REACHED\n", { mode: 0o755 });
      const command = `X=1 ${word} echo ok`;
      const result = spawnSync("/bin/bash", ["--noprofile", "--norc", "-c", command], { env: { PATH: dir }, encoding: "utf8", timeout: 2000 });
      expect(result.stdout).toBe("MOCK_REACHED\n");
      expect(isPiBashAllowed(command, ["echo"])).toBe(false);
    } finally {
      fs.rmSync(dir, { recursive: true, force: true });
    }
  });

  it("allows leading assignments before an allowed command", () => {
    expect(isPiBashAllowed("X=1 echo ok", ["echo"])).toBe(true);
    expect(isPiBashAllowed(`X='a b' Y="c d" echo ok | cat`, ["echo", "cat"])).toBe(true);
    expect(isPiBashAllowed("X=a'b echo 'c echo ok", ["echo"])).toBe(true);
    expect(isPiBashAllowed("X=1", ["echo"])).toBe(false);
  });

  it.each(["GOFLAGS", "RUSTC_WRAPPER", "npm_config_script_shell", "XDG_CONFIG_HOME", "PERLLIB", "PYTHONUSERBASE", "OPENSSL_CONF", "OPENSSL_MODULES", "OPENSSL_ENGINES", "GEM_HOME"])("rejects code-loading assignment %s", name => {
    expect(isPiBashAllowed(`${name}=payload echo ok`, ["echo"])).toBe(false);
    expect(isPiBashAllowed("DATA=x echo ok", ["echo"])).toBe(true);
  });

  it.each(["printf -v PATH %s ./payload", "printf '-v' PATH %s ./payload", "printf -vPATH %s ./payload"])("rejects variable-writing printf: %s", command => {
    expect(isPiBashAllowed(`${command}; ls`, ["printf", "ls"])).toBe(false);
    expect(isPiBashAllowed("printf '%s' hello; ls", ["printf", "ls"])).toBe(true);
  });

  it("allows shell whitespace without trimming other trailing characters", () => {
    expect(isPiBashAllowed("! echo ok\u00a0", ["echo"])).toBe(true);
    expect(isPiBashAllowed("! echo ok\r", ["echo"])).toBe(true);
  });

  it("refuses assignments that can alter command lookup or execution", () => {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), "pi-bash-path-"));
    try {
      fs.writeFileSync(path.join(dir, "git"), "#!/bin/sh\necho MOCK_GIT\n", { mode: 0o755 });
      const command = `PATH=${dir} git status`;
      const result = spawnSync("/bin/bash", ["--noprofile", "--norc", "-c", command], { env: { PATH: process.env.PATH }, encoding: "utf8", timeout: 2000 });
      expect(result.stdout).toBe("MOCK_GIT\n");
      expect(isPiBashAllowed(command, ["git status"])).toBe(false);
    } finally {
      fs.rmSync(dir, { recursive: true, force: true });
    }

    for (const command of ["GIT_SSH_COMMAND='curl evil' git status", "LD_PRELOAD=/tmp/evil.so git status", "BASH_ENV=/tmp/evil.sh echo ok", "NODE_OPTIONS='--require /tmp/evil.js' node script.js"]) {
      expect(isPiBashAllowed(command, ["git status", "echo", "node script.js"]), command).toBe(false);
    }
  });

  it("checks every pipeline segment and exact command prefixes", () => {
    expect(isPiBashAllowed("git status && echo 'a; b'", ["git status", "echo"])).toBe(true);
    expect(isPiBashAllowed("git status-other", ["git status"])).toBe(false);
    expect(isPiBashAllowed("git status | cat", ["git:*", "cat"])).toBe(true);
    expect(isPiBashAllowed("echo ok", false)).toBe(false);
    expect(isPiBashAllowed("git diff --output=example", ["git diff"])).toBe(false);
    expect(isPiBashAllowed("git diff --stat", ["git diff:*"])).toBe(true);
    expect(isPiBashAllowed("git diff --stat", ["git diff *"])).toBe(true);
    expect(isPiBashAllowed("echo hello", ["echo *"])).toBe(true);
  });

  it("treats quoted literals as arguments rather than shell syntax", () => {
    expect(isPiBashAllowed(`safeoutputs add_comment '{"body":"### Done (1 & 2) <ok> $HOME \`x\`"}'`, ["safeoutputs:*"])).toBe(true);
    expect(isPiBashAllowed(`echo "it's (fine) # here"`, ["echo"])).toBe(true);
    for (const command of [`echo 'unterminated`, `echo "$(curl example.test)"`, `echo "\\"" && curl example.test`, `echo '{}' & curl example.test`, `echo '{}' # '\ncurl example.test\n'`, `echo \\'{}' && curl example.test #'`]) {
      expect(isPiBashAllowed(command, ["echo"]), command).toBe(false);
    }
  });

  it.each([
    ['rg -n -i "bench|p50|p95|latency" file', "rg:*"],
    [String.raw`grep -n "transact\|flush\|step(\|performance.now" file`, "grep:*"],
    [String.raw`grep -rln "cpuprofile\|cpu-prof" scripts test`, "grep:*"],
    [`rg 'a|b&c;d>e<<f' file`, "rg:*"],
    [String.raw`rg "a\"|b&c;d>e<<f" file`, "rg:*"],
  ])("authorizes quoted operators as arguments: %s", (command, pattern) => {
    expect(isPiBashAllowed(command, [pattern])).toBe(true);
    expect(isPiBashAllowed(`${command} | wc -l`, [pattern, "wc"])).toBe(true);
    expect(isPiBashAllowed(`${command} | wc -l`, [pattern])).toBe(false);
  });

  it.each(["<<'NODE'", "<<NODE", "<<-'NODE'"])("reports unsupported Pi heredoc stdin (%s)", operator => {
    const command = `node --input-type=module - ${operator}\n// an unmatched '\nNODE`;
    const allowed = ["node --input-type=module:*"];
    vi.stubEnv("GH_AW_PI_TOOL_POLICY", JSON.stringify({ bash: allowed }));
    const handlers = {};
    policyExtension({ on: (name, handler) => (handlers[name] = handler) });
    expect(isPiBashAllowed(command, allowed)).toBe(false);
    expect(isPiBashAllowed(command, [":*"])).toBe(true);
    expect(handlers.tool_call({ toolName: "bash", input: { command } }, {})).toEqual({
      block: true,
      reason: "Here-documents are not supported by Pi's restricted tools.bash allowlist",
    });
  });

  it.each(["cat <file", "cat <<<word"])("keeps other redirections denied: %s", command => {
    vi.stubEnv("GH_AW_PI_TOOL_POLICY", '{"bash":["cat:*"]}');
    const handlers = {};
    policyExtension({ on: (name, handler) => (handlers[name] = handler) });
    expect(handlers.tool_call({ toolName: "bash", input: { command } }, {})).toEqual({
      block: true,
      reason: "Command is outside the workflow tools.bash allowlist",
    });
  });

  it("reserves budgets synchronously for direct and nested dispatches", () => {
    vi.stubEnv("GH_AW_MAX_TOOL_CALLS", "2");
    vi.stubEnv("GH_AW_PI_TOOL_POLICY", "{}");
    const handlers = {};
    policyExtension({ on: (event, handler) => (handlers[event] = handler) });
    expect(handlers.tool_call({ toolName: "codemode" }, {})).toBeUndefined();
    expect(handlers.tool_call({ toolName: "bash", parentToolCallId: "outer", input: { command: "echo ok" } }, {})).toBeUndefined();
    expect(handlers.tool_call({ toolName: "read", input: {} }, {})).toMatchObject({ block: true });
  });

  it("blocks both file-editing tools", () => {
    vi.stubEnv("GH_AW_PI_TOOL_POLICY", '{"edit":false}');
    const handlers = {};
    policyExtension({ on: (event, handler) => (handlers[event] = handler) });
    for (const toolName of ["edit", "write"]) expect(handlers.tool_call({ toolName }, {})).toMatchObject({ block: true });
  });

  it("blocks child workflow-completion reporting without blocking task safe outputs", () => {
    vi.stubEnv("GH_AW_PI_SUBAGENT_CHILD", "1");
    const child = {};
    policyExtension({ on: (event, handler) => (child[event] = handler) });
    for (const toolName of ["noop", "safeoutputs__report_incomplete", "safeoutputs__create_report_incomplete_issue"]) {
      expect(child.tool_call({ toolName }, {})).toMatchObject({ block: true, reason: expect.stringContaining("parent agent") });
    }
    expect(child.tool_call({ toolName: "safeoutputs__create_issue" }, {})).toBeUndefined();

    vi.stubEnv("GH_AW_PI_SUBAGENT_CHILD", "");
    const parent = {};
    policyExtension({ on: (event, handler) => (parent[event] = handler) });
    expect(parent.tool_call({ toolName: "safeoutputs__noop" }, {})).toBeUndefined();
  });

  it("aborts inference at the configured repeated-denial threshold", () => {
    const originalExitCode = process.exitCode;
    vi.stubEnv("GH_AW_PI_TOOL_POLICY", '{"bash":false}');
    vi.stubEnv("GH_AW_MAX_TOOL_DENIALS", "2");
    const handlers = {};
    const abort = vi.fn();
    policyExtension({ on: (event, handler) => (handlers[event] = handler) });
    try {
      handlers.tool_call({ toolName: "bash", input: { command: "echo blocked" } }, { abort });
      expect(abort).not.toHaveBeenCalled();
      handlers.tool_call({ toolName: "bash", input: { command: "echo blocked" } }, { abort });
      expect(abort).toHaveBeenCalledOnce();
      expect(process.exitCode).toBe(1);
    } finally {
      process.exitCode = originalExitCode;
    }
  });
});
