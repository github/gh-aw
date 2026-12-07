import { RuleTester } from "eslint";
import { describe, it } from "vitest";
import { noDirectGitExecFileSyncRule } from "./no-direct-git-execfilesync";

describe("no-direct-git-execfilesync", () => {
  it("reports direct Git execFileSync calls and permits non-Git commands", () => {
    const ruleTester = new RuleTester({
      languageOptions: { ecmaVersion: "latest", sourceType: "commonjs" },
    });

    ruleTester.run("no-direct-git-execfilesync", noDirectGitExecFileSyncRule, {
      valid: [
        `const { execFileSync } = require("child_process"); execFileSync("curl", ["--version"]);`,
        `const { execFileSync } = require("child_process"); execFileSync("/usr/bin/curl", ["--version"]);`,
        `const execFileSync = () => {}; execFileSync("git", ["status"]);`,
        `const { execFileSync } = require("child_process"); let command = "git"; command = "curl"; execFileSync(command, ["status"]);`,
        { code: `const { execFileSync } = require("child_process"); execFileSync("git", ["status"]);`, filename: "/repo/actions/setup/js/git_helpers.cjs" },
      ],
      invalid: [
        {
          code: `const { execFileSync } = require("child_process"); execFileSync("/usr/bin/git", ["status"]);`,
          errors: [{ messageId: "useGitHelper" }],
        },
        {
          code: `const childProcess = require("node:child_process"); childProcess.execFileSync("git", ["status"]);`,
          errors: [{ messageId: "useGitHelper" }],
        },
        {
          code: `const { execFileSync: runFile } = require("child_process"); runFile("git", ["status"]);`,
          errors: [{ messageId: "useGitHelper" }],
        },
        {
          code: `const { execFileSync } = require("child_process"); const command = "/usr/bin/git"; execFileSync(command, ["status"]);`,
          errors: [{ messageId: "useGitHelper" }],
        },
      ],
    });
  });

  it("resolves ESM imports and inline require calls", () => {
    const ruleTester = new RuleTester({
      languageOptions: { ecmaVersion: "latest", sourceType: "module" },
    });

    ruleTester.run("no-direct-git-execfilesync", noDirectGitExecFileSyncRule, {
      valid: [],
      invalid: [
        {
          code: `import { execFileSync as runFile } from "node:child_process"; runFile("/usr/bin/git", ["status"]);`,
          errors: [{ messageId: "useGitHelper" }],
        },
        {
          code: `require("child_process").execFileSync("/usr/bin/git", ["status"]);`,
          errors: [{ messageId: "useGitHelper" }],
        },
      ],
    });
  });
});
