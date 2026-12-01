import { describe, it, expect, beforeEach, afterEach } from "vitest";
import { createRequire } from "module";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";

const require = createRequire(import.meta.url);
const { resolveProgramPath, main } = require("./program_runner.cjs");

describe("program_runner.cjs", () => {
  let workspace;
  let previousExitCode;

  beforeEach(() => {
    workspace = fs.mkdtempSync(path.join(os.tmpdir(), "program-runner-"));
    previousExitCode = process.exitCode;
  });

  afterEach(() => {
    process.exitCode = previousExitCode;
    fs.rmSync(workspace, { recursive: true, force: true });
  });

  /** @param {string} relative @param {string} source */
  const writeProgram = (relative, source = "") => {
    const file = path.join(workspace, relative);
    fs.mkdirSync(path.dirname(file), { recursive: true });
    fs.writeFileSync(file, source);
    return file;
  };
  const env = program => ({ ...process.env, GITHUB_WORKSPACE: workspace, GH_AW_PROGRAM: program });

  describe("resolveProgramPath", () => {
    it("requires GH_AW_PROGRAM and GITHUB_WORKSPACE", () => {
      expect(() => resolveProgramPath({ GITHUB_WORKSPACE: workspace })).toThrow(expect.objectContaining({ code: "program_unconfigured" }));
      expect(() => resolveProgramPath({ GH_AW_PROGRAM: "x.js" })).toThrow(expect.objectContaining({ code: "program_unconfigured" }));
    });

    it("rejects absolute paths and unsupported extensions", () => {
      const absolute = writeProgram("abs.js");
      expect(() => resolveProgramPath(env(absolute))).toThrow(expect.objectContaining({ code: "program_path_invalid" }));
      writeProgram("x.py");
      expect(() => resolveProgramPath(env("x.py"))).toThrow(expect.objectContaining({ code: "program_path_invalid" }));
    });

    it("refuses a program that resolves outside the workspace through a symlink", () => {
      const outside = fs.mkdtempSync(path.join(os.tmpdir(), "program-outside-"));
      try {
        fs.writeFileSync(path.join(outside, "program.mjs"), "");
        fs.mkdirSync(path.join(workspace, ".github/workflows"), { recursive: true });
        fs.symlinkSync(path.join(outside, "program.mjs"), path.join(workspace, ".github/workflows/program.mjs"));
        expect(() => resolveProgramPath(env(".github/workflows/program.mjs"))).toThrow(expect.objectContaining({ code: "program_path_invalid" }));
        expect(() => resolveProgramPath(env("../" + path.basename(outside) + "/program.mjs"))).toThrow(expect.objectContaining({ code: "program_path_invalid" }));
      } finally {
        fs.rmSync(outside, { recursive: true, force: true });
      }
    });

    it("rejects missing files and directories", () => {
      expect(() => resolveProgramPath(env("missing.js"))).toThrow(expect.objectContaining({ code: "program_missing" }));
      fs.mkdirSync(path.join(workspace, "dir.js"));
      expect(() => resolveProgramPath(env("dir.js"))).toThrow(expect.objectContaining({ code: "program_missing" }));
    });

    it("accepts a nested program inside the workspace", () => {
      const file = writeProgram(".github/workflows/programs/run.cjs");
      expect(resolveProgramPath(env(".github/workflows/programs/run.cjs"))).toBe(fs.realpathSync(file));
    });
  });

  describe("main", () => {
    const source = `require("node:fs").writeFileSync(require("node:path").join(process.env.GITHUB_WORKSPACE, "marker.txt"), process.argv.slice(2).join(" "));
process.exitCode = Number(process.env.PROGRAM_TEST_EXIT || 0);
`;

    it("runs the program with the inherited environment", async () => {
      writeProgram("programs/run.cjs", source);
      await main(["node"], env("programs/run.cjs"));
      expect(fs.readFileSync(path.join(workspace, "marker.txt"), "utf8")).toBe("");
      expect(process.exitCode).toBe(previousExitCode);
    });

    it("preserves the program's exit code", async () => {
      writeProgram("programs/run.cjs", source);
      await expect(main(["node"], { ...env("programs/run.cjs"), PROGRAM_TEST_EXIT: "2" })).rejects.toThrow("Program exited with code 2");
      expect(process.exitCode).toBe(2);
    });

    it("resolves gh-aw/workqueue from ES module and CommonJS programs", async () => {
      const marker = `writeFileSync(join(process.env.GITHUB_WORKSPACE, "marker.txt"), typeof WorkQueue);\n`;
      writeProgram("programs/sdk.mjs", `import { WorkQueue } from "gh-aw/workqueue";\nimport { writeFileSync } from "node:fs";\nimport { join } from "node:path";\n${marker}`);
      await main(["node"], env("programs/sdk.mjs"));
      expect(fs.readFileSync(path.join(workspace, "marker.txt"), "utf8")).toBe("function");
      fs.rmSync(path.join(workspace, "marker.txt"));
      writeProgram("programs/sdk.cjs", `const { WorkQueue } = require("gh-aw/workqueue");\nconst { writeFileSync } = require("node:fs");\nconst { join } = require("node:path");\n${marker}`);
      await main(["node"], env("programs/sdk.cjs"));
      expect(fs.readFileSync(path.join(workspace, "marker.txt"), "utf8")).toBe("function");
    });

    it("resolves no other gh-aw specifier", async () => {
      writeProgram("programs/other.mjs", `import "gh-aw/unknown";\n`);
      await expect(main(["node"], env("programs/other.mjs"))).rejects.toThrow("Program exited with code 1");
    });
  });
});
