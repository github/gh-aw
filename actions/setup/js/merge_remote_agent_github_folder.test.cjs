// @ts-check
import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import fs from "fs";
import os from "os";
import path from "path";
import { createRequire } from "node:module";

const { getAllFiles, mergeGithubFolder } = createRequire(import.meta.url)("./merge_remote_agent_github_folder.cjs");
const READ_BUFFER_SIZE_FOR_TEST = 64 * 1024 * 3;

describe.skipIf(process.platform !== "linux")("merge_remote_agent_github_folder.cjs symlink handling", () => {
  let root;
  let source;
  let dest;
  let secret;

  beforeEach(() => {
    root = fs.mkdtempSync(path.join(os.tmpdir(), "merge-remote-"));
    source = path.join(root, "remote", ".github");
    dest = path.join(root, "workspace", ".github");
    secret = path.join(root, "secret.txt");
    fs.mkdirSync(path.join(source, "skills", "real"), { recursive: true });
    fs.mkdirSync(dest, { recursive: true });
    fs.mkdirSync(path.join(root, "outside"), { recursive: true });
    fs.writeFileSync(secret, "host secret");
    fs.writeFileSync(path.join(root, "outside", "leak.md"), "outside dir");
    fs.writeFileSync(path.join(source, "skills", "real", "SKILL.md"), "skill");
    fs.symlinkSync(secret, path.join(source, "skills", "leak.md"));
    fs.symlinkSync(path.join(root, "outside"), path.join(source, "skills", "linked-dir"), "dir");
    vi.spyOn(global.core, "warning").mockImplementation(() => {});
    vi.spyOn(global.core, "info").mockImplementation(() => {});
  });

  afterEach(() => {
    vi.restoreAllMocks();
    fs.rmSync(root, { recursive: true, force: true });
  });

  it("does not traverse or list symlinked files and directories", () => {
    expect(getAllFiles(source)).toEqual([path.join("skills", "real", "SKILL.md")]);
  });

  it("copies only regular files and never dereferences symlinks", () => {
    const result = mergeGithubFolder(source, dest);

    expect(result).toEqual({ merged: 1, conflicts: [] });
    expect(fs.readFileSync(path.join(dest, "skills", "real", "SKILL.md"), "utf8")).toBe("skill");
    expect(fs.existsSync(path.join(dest, "skills", "leak.md"))).toBe(false);
    expect(fs.existsSync(path.join(dest, "skills", "linked-dir"))).toBe(false);
  });

  it("treats a destination symlink as a conflict instead of reading through it", () => {
    fs.mkdirSync(path.join(dest, "skills", "real"), { recursive: true });
    fs.symlinkSync(secret, path.join(dest, "skills", "real", "SKILL.md"));

    expect(() => mergeGithubFolder(source, dest)).toThrow();
    expect(fs.readFileSync(secret, "utf8")).toBe("host secret");
  });

  it("rejects a symlinked source root", () => {
    const realSource = `${source}-real`;
    fs.renameSync(source, realSource);
    fs.symlinkSync(realSource, source, "dir");

    expect(() => getAllFiles(source)).toThrow();
  });

  it("rejects a symlinked destination directory without writing outside the workspace", () => {
    fs.symlinkSync(path.join(root, "outside"), path.join(dest, "skills"), "dir");

    expect(() => mergeGithubFolder(source, dest)).toThrow();
    expect(fs.existsSync(path.join(root, "outside", "real", "SKILL.md"))).toBe(false);
  });

  it("streams large files and preserves executable permissions", () => {
    const sourceFile = path.join(source, "skills", "real", "SKILL.md");
    const content = Buffer.alloc(READ_BUFFER_SIZE_FOR_TEST, 0x61);
    fs.writeFileSync(sourceFile, content);
    fs.chmodSync(sourceFile, 0o755);

    const result = mergeGithubFolder(source, dest);
    const destFile = path.join(dest, "skills", "real", "SKILL.md");

    expect(result).toEqual({ merged: 1, conflicts: [] });
    expect(fs.readFileSync(destFile)).toEqual(content);
    expect(fs.statSync(destFile).mode & 0o777).toBe(0o755);
  });

  it("removes incomplete temporary copies when writing fails", () => {
    const sourceFile = path.join(source, "skills", "real", "SKILL.md");
    fs.writeFileSync(sourceFile, Buffer.alloc(128 * 1024, 0x62));
    const write = vi.spyOn(fs, "writeSync").mockImplementation(() => {
      throw new Error("simulated write failure");
    });

    expect(() => mergeGithubFolder(source, dest)).toThrow("simulated write failure");
    write.mockRestore();
    expect(fs.readdirSync(path.join(dest, "skills", "real"))).toEqual([]);
  });
});
