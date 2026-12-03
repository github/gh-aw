// @ts-check
import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import fs from "fs";
import os from "os";
import path from "path";
import { createRequire } from "node:module";

const { getAllFiles, mergeGithubFolder } = createRequire(import.meta.url)("./merge_remote_agent_github_folder.cjs");

describe("merge_remote_agent_github_folder.cjs symlink handling", () => {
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
});
