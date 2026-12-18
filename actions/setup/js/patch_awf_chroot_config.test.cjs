// @ts-check

import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
const fs = require("fs");
const os = require("os");
const path = require("path");
const { patchAWFChrootConfig } = require("./patch_awf_chroot_config.cjs");

describe("patchAWFChrootConfig", () => {
  let tempDir;
  let binariesDir;

  beforeEach(() => {
    tempDir = fs.mkdtempSync(path.join(os.tmpdir(), "patch-awf-chroot-"));
    binariesDir = fs.mkdtempSync(path.join(os.tmpdir(), "patch-awf-binaries-"));
    fs.mkdirSync(path.join(tempDir, "gh-aw"), { recursive: true });
    fs.writeFileSync(path.join(tempDir, "gh-aw", "awf-config.json"), JSON.stringify({ apiProxy: { enabled: true } }));
  });

  afterEach(() => {
    vi.restoreAllMocks();
    fs.rmSync(tempDir, { recursive: true, force: true });
    fs.rmSync(binariesDir, { recursive: true, force: true });
  });

  it.each([
    { name: "non-root", username: "runner", uid: 1001, gid: 1002, identity: { user: "runner", uid: 1001, gid: 1002 } },
    { name: "root", username: "root", uid: 0, gid: 0, identity: {} },
    { name: "zero UID", username: "root", uid: 0, gid: 1002, identity: {} },
    { name: "zero GID", username: "runner", uid: 1001, gid: 0, identity: {} },
  ])("patches both AWF config locations for $name", ({ username, uid, gid, identity }) => {
    vi.spyOn(os, "userInfo").mockReturnValue({
      username,
      uid,
      gid,
      homedir: "/home/runner",
      shell: "/bin/bash",
    });

    const output = patchAWFChrootConfig({
      runnerTemp: tempDir,
      binariesSourcePath: binariesDir,
      identityHome: "/tmp/gh-aw/home",
    });

    const expected = {
      apiProxy: { enabled: true },
      chroot: {
        binariesSourcePath: binariesDir,
        identity: {
          ...identity,
          home: "/tmp/gh-aw/home",
        },
      },
    };

    expect(output).toBe(`${JSON.stringify(expected)}\n`);
    expect(fs.readFileSync(path.join(tempDir, "gh-aw", "awf-config.json"), "utf8")).toBe(output);
    expect(fs.readFileSync(path.join(binariesDir, "awf-config.json"), "utf8")).toBe(output);
  });

  it("fails when RUNNER_TEMP is unavailable", () => {
    vi.stubEnv("RUNNER_TEMP", "");
    expect(() => patchAWFChrootConfig()).toThrow("RUNNER_TEMP is required");
  });
});
