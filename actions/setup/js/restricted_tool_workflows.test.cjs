import { readFileSync } from "node:fs";
import { createRequire } from "node:module";
import { resolve } from "node:path";
import { describe, expect, it } from "vitest";
import { readDocumentMetadata } from "../../../scripts/markdown_metadata_test_adapter.cjs";

const require = createRequire(import.meta.url);
const { buildCopilotSDKPermissionHandler } = require("./copilot_sdk_permissions.cjs");
const { renderPrompt } = require("./create_prompt.cjs");
const root = resolve(import.meta.dirname, "../../..");
const readWorkflow = name => {
  const source = readFileSync(resolve(root, `.github/workflows/${name}.md`), "utf8");
  const [, frontmatter, prompt] = source.match(/^---\r?\n([\s\S]*?)\r?\n---\r?\n([\s\S]*)$/);
  const workflow = readDocumentMetadata(frontmatter, { version: "1.2", uniqueKeys: true }).value;
  const lockText = readFileSync(resolve(root, `.github/workflows/${name}.lock.yml`), "utf8");
  const lock = readDocumentMetadata(lockText, { version: "1.2", uniqueKeys: true }).value;
  const sdkConfig = lock.jobs.agent.steps.find(step => step.env?.GH_AW_COPILOT_SDK_TOOL_CONFIG)?.env.GH_AW_COPILOT_SDK_TOOL_CONFIG;
  const config = sdkConfig && JSON.parse(sdkConfig);
  const handler = config && buildCopilotSDKPermissionHandler(config.permissions, () => ({ kind: "approve-once" }));
  const permission = command => handler({ kind: "shell", fullCommandText: command, commands: [{ identifier: command }] }).kind;
  const claudeAllowedTools = lockText.match(/--allowed-tools '\\''([^']*)'/)?.[1].split(",");
  return { workflow, prompt, config, permission, claudeAllowedTools, lock };
};

describe("restricted workflow operation contracts", () => {
  it("starts and stops the docs server inside the sandbox with consistent assembled guidance", () => {
    const { workflow, prompt, config, lock } = readWorkflow("docs-noob-tester");
    const promptEnv = Object.values(lock.jobs)
      .flatMap(job => job.steps || [])
      .find(step => step.env?.GH_AW_PROMPT_CONFIG).env;
    const assembled = renderPrompt(JSON.parse(promptEnv.GH_AW_PROMPT_CONFIG), { ...promptEnv, GITHUB_WORKSPACE: root }, resolve(root, "actions/setup/md"));
    const handler = buildCopilotSDKPermissionHandler(config.permissions, () => ({ kind: "approve-once" }), { network: { allowDomains: [] } });
    const withoutWebFetch = buildCopilotSDKPermissionHandler({ allowedTools: config.permissions.allowedTools.filter(tool => tool !== "web-fetch") }, () => ({ kind: "approve-once" }));
    expect(config.capabilities.webFetch).toBe(false);
    expect(config.permissions.allowedTools).toContain("web-fetch");
    expect(workflow.imports).not.toContain("shared/docs-server-lifecycle.md");
    const setup = workflow["pre-agent-steps"];
    expect(setup.find(step => step.name === "Install docs dependencies").run).toContain("npm ci");
    expect(setup.some(step => /Start docs server|Wait for server readiness|Write server URL/.test(step.name))).toBe(false);
    for (const text of [prompt, assembled]) {
      expect(text).toContain("npm run dev -- --host 127.0.0.1 --port 4321");
      expect(text).toContain("**inside this sandbox**");
      expect(text).toContain("--retry-max-time 135 http://localhost:4321/gh-aw/");
      expect(text).toContain("using the process/session handle retained at startup");
      expect(text).toContain("Never signal a PID read from a runner-created file");
      expect(text).not.toContain("kill $(cat");
      expect(text).not.toContain("--host 0.0.0.0");
      expect(text).not.toContain("Do not install dependencies or start/restart");
      expect(text).not.toContain("The workflow started the documentation server");
    }
    expect(assembled).toContain("<playwright-awf-policy>");
    expect(assembled).toContain("start its server **inside this");
    expect(handler({ kind: "url", url: "https://unlisted.example.test/" }).kind).toBe("reject");
    for (const page of ["", "setup/quick-start/", "setup/cli/"]) {
      const url = `http://localhost:4321/gh-aw/${page}`;
      expect(prompt).toContain(url);
      expect(handler({ kind: "url", url }).kind).toBe("approve-once");
      expect(withoutWebFetch({ kind: "url", url }).kind).toBe("reject");
    }
  });

  it("checks editor URLs using standalone permitted curl calls", () => {
    const { workflow, prompt, config, permission } = readWorkflow("weekly-editors-health-check");
    expect(workflow.tools.bash).toEqual(["curl:*", "cat:*"]);
    expect(config.permissions.allowedTools).not.toContain("shell");
    expect(config.permissions.allowedTools).toContain("shell(curl:*)");
    expect(permission("cat docs/src/content/docs/reference/editors.mdx")).toBe("approve-once");
    expect(permission("curl -sS -o /dev/null -w '%{http_code}' --max-time 30 'https://github.github.com/gh-aw/editor/'")).toBe("approve-once");
    expect(permission('for u in https://github.github.com/gh-aw/editor/; do echo "$u -> $(curl -sS -o /dev/null -w \'%{http_code}\' --max-time 30 "$u" 2>&1)"; done')).toBe("reject");
    expect(permission("python3 -c 'print(1)'")).toBe("reject");
    expect(prompt).toContain("make a separate shell tool call containing only");
    expect(prompt).toContain("Do not combine checks in a shell loop, pipeline, command substitution, or other compound command");
    expect(prompt).toContain("mark that editor's reachability as unknown (permission denied)");
    expect(prompt).toContain("Do not retry command variants or treat the denial as an unreachable URL");
    expect(prompt).toContain("continue checking the remaining editors");
    expect(prompt).toContain("After all editor checks, call `report_incomplete` once");
  });

  it("allows focused Formal validation without granting arbitrary Go or Git commands", () => {
    const { workflow, prompt, config, permission } = readWorkflow("daily-formal-spec-verifier");
    expect(workflow.tools.bash).toContain("go test:*");
    expect(workflow.tools.bash).toContain("gofmt -w:*");
    expect(workflow.sandbox.agent.mounts).toContain("/opt/gh-aw/formal-check:/opt/gh-aw/formal-check:ro");
    expect(config.permissions.allowedTools).toContain("read");
    const handler = buildCopilotSDKPermissionHandler(config.permissions, () => ({ kind: "approve-once" }));
    expect(handler({ kind: "read", path: "/tmp/gh-aw/agent/formal-spec-verifier/replace-label-spec/sany-example/evidence.json" }).kind).toBe("approve-once");
    expect(workflow.tools.bash).not.toContain("cat /tmp/gh-aw/agent/formal-spec-verifier/*");
    expect(prompt).toContain("Built-in file inspection on the exact `evidence.json` path printed by the helper");
    expect(prompt).toContain("not a shell glob over slug directories");
    expect(prompt).toMatch(/Raw logs\s+are not persisted/);
    for (const command of [
      "go test ./pkg/workflow -run '^TestReplaceLabel' -count=1",
      "gofmt -w pkg/workflow/replace_label_formal_test.go",
      'find specs -type f -name "*.md" | sort',
      'gh pr list --state open --search "replace-label formal" --json number,title',
      "cat /tmp/gh-aw/repo-memory/default/formal-spec-verifier/notes-index.json",
      "node /opt/gh-aw/formal-check/formal_spec_check.cjs sany specs/replace-label-spec.md Model.tla",
      "node /opt/gh-aw/formal-check/formal_spec_check.cjs tlc specs/replace-label-spec.md Model.tla Model.cfg",
      "node /opt/gh-aw/formal-check/formal_spec_check.cjs koka specs/replace-label-spec.md main.kk",
    ]) {
      expect(permission(command), command).toBe("approve-once");
    }
    for (const command of [
      "go version",
      "go run ./cmd/gh-aw",
      "git log --oneline -5 -- specs/replace-label-spec.md",
      "go test ./pkg/workflow; python3 -c 'print(1)'",
      "gofmt -w pkg/workflow/replace_label_formal_test.go && go version",
      "node -e 'console.log(1)'",
      "node .github/scripts/formal_spec_check.cjs sany specs/replace-label-spec.md Model.tla",
      "cd specs/formal/replace-label-spec",
      "timeout 2m /tmp/gh-aw/agent/koka/bin/koka main.kk",
    ]) {
      expect(permission(command), command).toBe("reject");
    }
  });

  it("reads prepared Delight help without granting agent binary execution", () => {
    const { workflow, prompt, claudeAllowedTools } = readWorkflow("delight");
    expect(workflow.engine.id).toBe("claude");
    expect(workflow.tools.bash).not.toContain("./gh-aw * --help");
    expect(claudeAllowedTools).toContain("Bash(cat /tmp/gh-aw/agent/help-output/*)");
    expect(claudeAllowedTools).toContain("Bash(cat /tmp/gh-aw/agent/*)");
    for (const file of ["main", "compile", "run"]) {
      expect(prompt).toContain(`cat /tmp/gh-aw/agent/help-output/${file}.txt`);
    }
    for (const tool of claudeAllowedTools.filter(tool => tool.startsWith("Bash"))) {
      expect(tool, tool).not.toMatch(/^Bash(?:\(\*?\))?$|^Bash\((?:\.\/gh-aw|gh-aw|which|cd|python3?|go|git|bash|sh)\b/);
    }
  });

  it("daily-formal-spec-verifier preserves limits and tells agents how to recover from the first denial", () => {
    const { workflow, prompt, config } = readWorkflow("daily-formal-spec-verifier");
    expect(workflow["max-tool-denials"]).toBe(3);
    expect(workflow.strict).toBe(true);
    expect(config.capabilities.dynamicWorkflows).toBe(false);
    expect(config.permissions.allowedTools).not.toContain("shell");
    expect(config.permissions.allowedTools).not.toContain("workflow");
    expect(config.permissions.allowedTools).not.toContain("shell(git:*)");
    expect(config.permissions.allowedTools).not.toContain("shell(go:*)");
    expect(config.permissions.allowedTools).not.toContain("shell(python3)");
    expect(prompt).toContain("On the first tool denial");
    expect(prompt).toContain("one standalone command per call");
    expect(prompt).toContain("not a GitHub authentication error");
    expect(prompt).toContain("report_incomplete");
  });

  it("delight keeps a restricted Claude tool set and tells agents how to recover from the first denial", () => {
    const { workflow, prompt, claudeAllowedTools } = readWorkflow("delight");
    expect(workflow.strict).toBe(true);
    expect(claudeAllowedTools).not.toContain("Bash");
    expect(claudeAllowedTools.filter(tool => /^Bash\((?:git|go|python3?)\b/.test(tool))).toEqual([]);
    expect(prompt).toContain("On the first tool denial");
    expect(prompt).toContain("one standalone command per call");
    expect(prompt).toContain("not a GitHub authentication error");
    expect(prompt).toContain("report_incomplete");
  });

  it("uses the actual restored memory directory throughout Delight setup and persistence", () => {
    const { workflow, prompt } = readWorkflow("delight");
    const setup = workflow["pre-agent-steps"].find(step => step.name === "Sample files and load memory").run;
    expect(setup).toContain("memory_dir=/tmp/gh-aw/repo-memory/default");
    expect(setup).toContain('findings_files=("$memory_dir"/findings-????-??-??.json)');
    expect(setup).toContain('cat "$memory_dir/improvements.json"');
    expect(setup).not.toContain("improvement-themes.json");
    expect(prompt).toContain("cat /tmp/gh-aw/agent/improvements.json");
    expect(setup).not.toContain("cat memory/delight/");
    expect(prompt).not.toContain("cat > memory/delight/");
    expect(prompt).toContain("/tmp/gh-aw/repo-memory/default/findings-<YYYY-MM-DD>.json");
    expect(prompt).toContain("/tmp/gh-aw/repo-memory/default/improvements.json");
    expect(prompt).toContain("built-in edit tools");
    expect(prompt).toMatch(/Do not use `cd`, shell\s+redirection, or Python/);
  });
});
