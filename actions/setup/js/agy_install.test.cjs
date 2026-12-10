import { afterEach, expect, it, vi } from "vitest";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
const { installAgy } = require("./agy_install.cjs");
const roots = [];
afterEach(() => {
  vi.unstubAllEnvs();
  roots.splice(0).forEach(root => fs.rmSync(root, { recursive: true, force: true }));
});

it.skipIf(process.platform === "win32")("verifies the binary without step credentials or loader options", () => {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), "agy-verification-"));
  roots.push(root);
  const binary = path.join(root, "agy");
  const capture = path.join(root, "env.json");
  fs.writeFileSync(binary, `#!${process.execPath}\nrequire("node:fs").writeFileSync(${JSON.stringify(capture)}, JSON.stringify(process.env)); console.log("1.3.6");\n`, { mode: 0o700 });
  for (const key of ["GEMINI_API_KEY", "GITHUB_TOKEN", "ACTIONS_ID_TOKEN_REQUEST_TOKEN"]) vi.stubEnv(key, "private-step-value");
  vi.stubEnv("NODE_OPTIONS", "--no-warnings");
  expect(installAgy(binary, "1.3.6", root)).toBe(binary);
  const env = JSON.parse(fs.readFileSync(capture, "utf8"));
  expect(env).toMatchObject({ PATH: process.env.PATH, HOME: root, TMPDIR: root });
  for (const key of ["GEMINI_API_KEY", "GITHUB_TOKEN", "ACTIONS_ID_TOKEN_REQUEST_TOKEN", "NODE_OPTIONS"]) expect(env).not.toHaveProperty(key);
});
