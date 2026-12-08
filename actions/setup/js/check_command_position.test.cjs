import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import fs from "fs";
import path from "path";
const { ERR_CONFIG } = require("./error_codes.cjs");
const mockCore = {
    debug: vi.fn(),
    info: vi.fn(),
    notice: vi.fn(),
    warning: vi.fn(),
    error: vi.fn(),
    setFailed: vi.fn(),
    setOutput: vi.fn(),
    exportVariable: vi.fn(),
    setSecret: vi.fn(),
    getInput: vi.fn(),
    getBooleanInput: vi.fn(),
    getMultilineInput: vi.fn(),
    getState: vi.fn(),
    saveState: vi.fn(),
    startGroup: vi.fn(),
    endGroup: vi.fn(),
    group: vi.fn(),
    addPath: vi.fn(),
    setCommandEcho: vi.fn(),
    isDebug: vi.fn().mockReturnValue(!1),
    getIDToken: vi.fn(),
    toPlatformPath: vi.fn(),
    toPosixPath: vi.fn(),
    toWin32Path: vi.fn(),
    summary: { addRaw: vi.fn().mockReturnThis(), write: vi.fn().mockResolvedValue() },
  },
  mockContext = { eventName: "issues", payload: {}, runId: 12345, repo: { owner: "testowner", repo: "testrepo" } };
((global.core = mockCore),
  (global.context = mockContext),
  describe("check_command_position.cjs", () => {
    let checkCommandPositionScript, originalEnv;
    (beforeEach(() => {
      (vi.clearAllMocks(), (originalEnv = { GH_AW_COMMANDS: process.env.GH_AW_COMMANDS, GH_AW_COMMAND_CENTRALIZED: process.env.GH_AW_COMMAND_CENTRALIZED }));
      delete process.env.GH_AW_COMMAND_CENTRALIZED;
      const scriptPath = path.join(__dirname, "check_command_position.cjs");
      ((checkCommandPositionScript = fs.readFileSync(scriptPath, "utf8")), (mockContext.eventName = "issues"), (mockContext.payload = {}));
    }),
      afterEach(() => {
        void 0 !== originalEnv.GH_AW_COMMANDS ? (process.env.GH_AW_COMMANDS = originalEnv.GH_AW_COMMANDS) : delete process.env.GH_AW_COMMANDS;
        void 0 !== originalEnv.GH_AW_COMMAND_CENTRALIZED ? (process.env.GH_AW_COMMAND_CENTRALIZED = originalEnv.GH_AW_COMMAND_CENTRALIZED) : delete process.env.GH_AW_COMMAND_CENTRALIZED;
      }),
      it("should fail when GH_AW_COMMANDS is not set", async () => {
        (delete process.env.GH_AW_COMMANDS,
          await eval(`(async () => { ${checkCommandPositionScript}; await main(); })()`),
          expect(mockCore.setFailed).toHaveBeenCalledWith(`${ERR_CONFIG}: Configuration error: GH_AW_COMMANDS not specified.`));
      }),
      it("should pass when command is the first word in issue body", async () => {
        ((process.env.GH_AW_COMMANDS = JSON.stringify(["test-bot"])),
          (mockContext.eventName = "issues"),
          (mockContext.payload = { issue: { body: "/test-bot please help with this issue" } }),
          await eval(`(async () => { ${checkCommandPositionScript}; await main(); })()`),
          expect(mockCore.setOutput).toHaveBeenCalledWith("command_position_ok", "true"),
          expect(mockCore.info).toHaveBeenCalledWith(expect.stringContaining("matched at the start")));
      }),
      it("should fail when command is not the first word in issue body", async () => {
        ((process.env.GH_AW_COMMANDS = JSON.stringify(["test-bot"])),
          (mockContext.eventName = "issues"),
          (mockContext.payload = { issue: { body: "Please help with /test-bot this issue" } }),
          await eval(`(async () => { ${checkCommandPositionScript}; await main(); })()`),
          expect(mockCore.setOutput).toHaveBeenCalledWith("command_position_ok", "false"),
          expect(mockCore.warning).toHaveBeenCalledWith(expect.stringContaining("None of the commands")));
      }),
      it("should fail when command has leading whitespace", async () => {
        ((process.env.GH_AW_COMMANDS = JSON.stringify(["helper"])),
          (mockContext.eventName = "issue_comment"),
          (mockContext.payload = { comment: { body: "  \n  /helper analyze this code" } }),
          await eval(`(async () => { ${checkCommandPositionScript}; await main(); })()`),
          expect(mockCore.setOutput).toHaveBeenCalledWith("command_position_ok", "false"),
          expect(mockCore.warning).toHaveBeenCalledWith(expect.stringContaining("None of the commands")));
      }),
      it.each(["true", "false"])("should allow manual workflow_dispatch with centralized=%s", async centralized => {
        process.env.GH_AW_COMMAND_CENTRALIZED = centralized;
        ((process.env.GH_AW_COMMANDS = JSON.stringify(["test-bot"])),
          (mockContext.eventName = "workflow_dispatch"),
          (mockContext.payload = {}),
          await eval(`(async () => { ${checkCommandPositionScript}; await main(); })()`),
          expect(mockCore.setOutput).toHaveBeenCalledWith("command_position_ok", "true"),
          expect(mockCore.info).toHaveBeenCalledWith(expect.stringContaining("without aw_context.command_name")));
      }),
      it.each(["true", "false"])("should resolve command from workflow_dispatch aw_context with centralized=%s", async centralized => {
        process.env.GH_AW_COMMAND_CENTRALIZED = centralized;
        process.env.GH_AW_COMMANDS = JSON.stringify(["test-bot"]);
        mockContext.eventName = "workflow_dispatch";
        mockContext.payload = {
          inputs: {
            aw_context: JSON.stringify({ command_name: "test-bot" }),
          },
        };
        await eval(`(async () => { ${checkCommandPositionScript}; await main(); })()`);
        expect(mockCore.setOutput).toHaveBeenCalledWith("command_position_ok", "true");
        expect(mockCore.setOutput).toHaveBeenCalledWith("matched_command", "test-bot");
      }),
      it.each(["true", "false"])("should resolve wildcard command from workflow_dispatch aw_context with centralized=%s", async centralized => {
        process.env.GH_AW_COMMAND_CENTRALIZED = centralized;
        process.env.GH_AW_COMMANDS = JSON.stringify(["smoke*"]);
        mockContext.eventName = "workflow_dispatch";
        mockContext.payload = {
          inputs: {
            aw_context: JSON.stringify({ command_name: "smoke-copilot-sdk" }),
          },
        };
        await eval(`(async () => { ${checkCommandPositionScript}; await main(); })()`);
        expect(mockCore.setOutput).toHaveBeenCalledWith("command_position_ok", "true");
        expect(mockCore.setOutput).toHaveBeenCalledWith("matched_command", "smoke-copilot-sdk");
      }),
      it.each(["true", "false"])("should reject unconfigured workflow_dispatch commands with centralized=%s", async centralized => {
        process.env.GH_AW_COMMAND_CENTRALIZED = centralized;
        process.env.GH_AW_COMMANDS = JSON.stringify(["review-bot"]);
        mockContext.eventName = "workflow_dispatch";
        mockContext.payload = { inputs: { aw_context: JSON.stringify({ command_name: "other-bot" }) } };
        await eval(`(async () => { ${checkCommandPositionScript}; await main(); })()`);
        expect(mockCore.setOutput).toHaveBeenCalledWith("command_position_ok", "false");
        expect(mockCore.setOutput).toHaveBeenCalledWith("matched_command", "");
      }),
      it.each([
        ["pull_request", { action: "opened", pull_request: { body: "PR body without command" } }],
        ["pull_request", { action: "synchronize", pull_request: { body: "/review-bot should not be matched" } }],
        ["push", {}],
        ["schedule", {}],
      ])("should skip command matching for centralized %s events with payload %j", async (eventName, payload) => {
        process.env.GH_AW_COMMAND_CENTRALIZED = "true";
        process.env.GH_AW_COMMANDS = JSON.stringify(["review-bot"]);
        mockContext.eventName = eventName;
        mockContext.payload = payload;
        await eval(`(async () => { ${checkCommandPositionScript}; await main(); })()`);
        expect(mockCore.setOutput).toHaveBeenCalledWith("command_position_ok", "true");
        expect(mockCore.setOutput).toHaveBeenCalledWith("matched_command", "");
        expect(mockCore.warning).not.toHaveBeenCalled();
        expect(mockCore.setFailed).not.toHaveBeenCalled();
      }),
      it.each(["issue_comment", "pull_request_review_comment", "discussion_comment"])("should require a command for centralized %s events", async eventName => {
        process.env.GH_AW_COMMAND_CENTRALIZED = "true";
        process.env.GH_AW_COMMANDS = JSON.stringify(["review-bot"]);
        mockContext.eventName = eventName;
        mockContext.payload = { comment: { body: "Comment without command" } };
        await eval(`(async () => { ${checkCommandPositionScript}; await main(); })()`);
        expect(mockCore.setOutput).toHaveBeenCalledWith("command_position_ok", "false");
        expect(mockCore.setOutput).toHaveBeenCalledWith("matched_command", "");
        mockCore.setOutput.mockClear();
        mockContext.payload.comment.body = "/review-bot please review";
        await eval(`(async () => { ${checkCommandPositionScript}; await main(); })()`);
        expect(mockCore.setOutput).toHaveBeenCalledWith("command_position_ok", "true");
        expect(mockCore.setOutput).toHaveBeenCalledWith("matched_command", "review-bot");
      }),
      it.each([
        ["issues", { issue: { body: "Issue body without command" } }],
        ["pull_request_review", { action: "edited", review: { body: "Review without command" } }],
        ["discussion", { discussion: { body: "Discussion without command" } }],
      ])("should require a command for centralized %s events", async (eventName, payload) => {
        process.env.GH_AW_COMMAND_CENTRALIZED = "true";
        process.env.GH_AW_COMMANDS = JSON.stringify(["review-bot"]);
        mockContext.eventName = eventName;
        mockContext.payload = payload;
        await eval(`(async () => { ${checkCommandPositionScript}; await main(); })()`);
        expect(mockCore.setOutput).toHaveBeenCalledWith("command_position_ok", "false");
        expect(mockCore.setOutput).toHaveBeenCalledWith("matched_command", "");
      }),
      it.each([undefined, "false"])("should reject pull_request opened without a command with centralized=%s", async centralized => {
        if (centralized !== undefined) process.env.GH_AW_COMMAND_CENTRALIZED = centralized;
        process.env.GH_AW_COMMANDS = JSON.stringify(["review-bot"]);
        mockContext.eventName = "pull_request";
        mockContext.payload = { action: "opened", pull_request: { body: "PR body without command" } };
        await eval(`(async () => { ${checkCommandPositionScript}; await main(); })()`);
        expect(mockCore.setOutput).toHaveBeenCalledWith("command_position_ok", "false");
        expect(mockCore.setOutput).toHaveBeenCalledWith("matched_command", "");
      }),
      it("should handle pull_request event with command at start", async () => {
        ((process.env.GH_AW_COMMANDS = JSON.stringify(["review-bot"])),
          (mockContext.eventName = "pull_request"),
          (mockContext.payload = { pull_request: { body: "/review-bot please review my changes" } }),
          await eval(`(async () => { ${checkCommandPositionScript}; await main(); })()`),
          expect(mockCore.setOutput).toHaveBeenCalledWith("command_position_ok", "true"));
      }),
      it("should pass when text is empty", async () => {
        ((process.env.GH_AW_COMMANDS = JSON.stringify(["test-bot"])),
          (mockContext.eventName = "issues"),
          (mockContext.payload = { issue: { body: "" } }),
          await eval(`(async () => { ${checkCommandPositionScript}; await main(); })()`),
          expect(mockCore.setOutput).toHaveBeenCalledWith("command_position_ok", "false"),
          expect(mockCore.warning).toHaveBeenCalledWith(expect.stringContaining("None of the commands")));
      }),
      it("should pass when text does not contain the command", async () => {
        ((process.env.GH_AW_COMMANDS = JSON.stringify(["test-bot"])),
          (mockContext.eventName = "issues"),
          (mockContext.payload = { issue: { body: "This is a regular issue without any command" } }),
          await eval(`(async () => { ${checkCommandPositionScript}; await main(); })()`),
          expect(mockCore.setOutput).toHaveBeenCalledWith("command_position_ok", "false"),
          expect(mockCore.warning).toHaveBeenCalledWith(expect.stringContaining("None of the commands")));
      }),
      it("should handle discussion events", async () => {
        ((process.env.GH_AW_COMMANDS = JSON.stringify(["discuss-bot"])),
          (mockContext.eventName = "discussion"),
          (mockContext.payload = { discussion: { body: "/discuss-bot help needed here" } }),
          await eval(`(async () => { ${checkCommandPositionScript}; await main(); })()`),
          expect(mockCore.setOutput).toHaveBeenCalledWith("command_position_ok", "true"));
      }),
      it("should handle discussion_comment events", async () => {
        ((process.env.GH_AW_COMMANDS = JSON.stringify(["discuss-bot"])),
          (mockContext.eventName = "discussion_comment"),
          (mockContext.payload = { comment: { body: "/discuss-bot analyze this" } }),
          await eval(`(async () => { ${checkCommandPositionScript}; await main(); })()`),
          expect(mockCore.setOutput).toHaveBeenCalledWith("command_position_ok", "true"));
      }),
      it("should match wildcard command at the start of text", async () => {
        ((process.env.GH_AW_COMMANDS = JSON.stringify(["smoke*"])),
          (mockContext.eventName = "issue_comment"),
          (mockContext.payload = { comment: { body: "/smoke-copilot-sdk run tests" } }),
          await eval(`(async () => { ${checkCommandPositionScript}; await main(); })()`),
          expect(mockCore.setOutput).toHaveBeenCalledWith("command_position_ok", "true"),
          expect(mockCore.setOutput).toHaveBeenCalledWith("matched_command", "smoke-copilot-sdk"));
      }),
      it("should reject command followed by punctuation", async () => {
        ((process.env.GH_AW_COMMANDS = JSON.stringify(["review"])),
          (mockContext.eventName = "issue_comment"),
          (mockContext.payload = { comment: { body: "/review:" } }),
          await eval(`(async () => { ${checkCommandPositionScript}; await main(); })()`),
          expect(mockCore.setOutput).toHaveBeenCalledWith("command_position_ok", "false"),
          expect(mockCore.setOutput).toHaveBeenCalledWith("matched_command", ""));
      }),
      it("should pass for bot comment with attribution metadata after newline", async () => {
        ((process.env.GH_AW_COMMANDS = JSON.stringify(["deploy"])),
          (mockContext.eventName = "issue_comment"),
          (mockContext.payload = {
            comment: { body: "/deploy\n> Generated by [Workflow Name](https://example.com)\n<!-- gh-aw-agentic-workflow: {} -->" },
          }),
          await eval(`(async () => { ${checkCommandPositionScript}; await main(); })()`),
          expect(mockCore.setOutput).toHaveBeenCalledWith("command_position_ok", "true"),
          expect(mockCore.setOutput).toHaveBeenCalledWith("matched_command", "deploy"),
          expect(mockCore.info).toHaveBeenCalledWith(expect.stringContaining("matched at the start")));
      }),
      it("should pass for bot comment with command and newline as full first line", async () => {
        ((process.env.GH_AW_COMMANDS = JSON.stringify(["analyze"])),
          (mockContext.eventName = "issue_comment"),
          (mockContext.payload = { comment: { body: "/analyze\nSome other text on next line" } }),
          await eval(`(async () => { ${checkCommandPositionScript}; await main(); })()`),
          expect(mockCore.setOutput).toHaveBeenCalledWith("command_position_ok", "true"),
          expect(mockCore.setOutput).toHaveBeenCalledWith("matched_command", "analyze"));
      }),
      it("should pass for labeled issues event (label-command trigger)", async () => {
        process.env.GH_AW_COMMANDS = JSON.stringify(["cloclo"]);
        mockContext.eventName = "issues";
        mockContext.payload = { action: "labeled", label: { name: "cloclo" }, issue: { body: "This is a regular issue body" } };
        await eval(`(async () => { ${checkCommandPositionScript}; await main(); })()`);
        expect(mockCore.setOutput).toHaveBeenCalledWith("command_position_ok", "true");
        expect(mockCore.info).toHaveBeenCalledWith(expect.stringContaining("does not require command position check"));
      }),
      it("should pass for labeled pull_request event (label-command trigger)", async () => {
        process.env.GH_AW_COMMANDS = JSON.stringify(["cloclo"]);
        mockContext.eventName = "pull_request";
        mockContext.payload = { action: "labeled", label: { name: "cloclo" }, pull_request: { body: "PR body without command" } };
        await eval(`(async () => { ${checkCommandPositionScript}; await main(); })()`);
        expect(mockCore.setOutput).toHaveBeenCalledWith("command_position_ok", "true");
        expect(mockCore.info).toHaveBeenCalledWith(expect.stringContaining("does not require command position check"));
      }),
      it("should pass for labeled discussion event (label-command trigger)", async () => {
        process.env.GH_AW_COMMANDS = JSON.stringify(["cloclo"]);
        mockContext.eventName = "discussion";
        mockContext.payload = { action: "labeled", label: { name: "cloclo" }, discussion: { body: "Discussion body without command" } };
        await eval(`(async () => { ${checkCommandPositionScript}; await main(); })()`);
        expect(mockCore.setOutput).toHaveBeenCalledWith("command_position_ok", "true");
        expect(mockCore.info).toHaveBeenCalledWith(expect.stringContaining("does not require command position check"));
      }),
      it("should pass pull_request ready_for_review for pull_request_reviewer workflows", async () => {
        process.env.GH_AW_COMMANDS = JSON.stringify(["review"]);
        mockContext.eventName = "pull_request";
        mockContext.payload = { action: "ready_for_review", pull_request: { body: "PR body without slash command" } };
        await eval(`(async () => { ${checkCommandPositionScript}; await main(); })()`);
        expect(mockCore.setOutput).toHaveBeenCalledWith("command_position_ok", "true");
        expect(mockCore.setOutput).toHaveBeenCalledWith("matched_command", "");
      }),
      it("should pass pull_request review_requested for pull_request_reviewer workflows", async () => {
        process.env.GH_AW_COMMANDS = JSON.stringify(["review"]);
        mockContext.eventName = "pull_request";
        mockContext.payload = { action: "review_requested", pull_request: { body: "PR body without slash command" } };
        await eval(`(async () => { ${checkCommandPositionScript}; await main(); })()`);
        expect(mockCore.setOutput).toHaveBeenCalledWith("command_position_ok", "true");
        expect(mockCore.setOutput).toHaveBeenCalledWith("matched_command", "");
      }),
      it("should pass pull_request_review submitted for pull_request_reviewer workflows", async () => {
        process.env.GH_AW_COMMANDS = JSON.stringify(["review"]);
        mockContext.eventName = "pull_request_review";
        mockContext.payload = { action: "submitted", review: { body: "Looks good to me" } };
        await eval(`(async () => { ${checkCommandPositionScript}; await main(); })()`);
        expect(mockCore.setOutput).toHaveBeenCalledWith("command_position_ok", "true");
        expect(mockCore.setOutput).toHaveBeenCalledWith("matched_command", "");
      }));
  }));
