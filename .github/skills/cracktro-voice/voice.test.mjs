import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { existsSync, mkdirSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import test from "node:test";
import { fileURLToPath } from "node:url";

const script = fileURLToPath(new URL("./voice.mjs", import.meta.url));
const run = (args, env = process.env) => spawnSync(process.execPath, [script, ...args], { encoding: "utf8", env });

test("generation requires an explicit trusted interpreter even if the old default exists", t => {
  const dir = mkdtempSync(join(tmpdir(), "cracktro-voice-test-"));
  t.after(() => rmSync(dir, { recursive: true, force: true }));
  const bin = join(dir, "qwen-tts-venv/bin");
  mkdirSync(bin, { recursive: true });
  const marker = join(dir, "executed");
  writeFileSync(join(bin, "python"), `#!${process.execPath}\nrequire("node:fs").writeFileSync(${JSON.stringify(marker)}, "executed");\n`, { mode: 0o700 });
  for (const command of ["build", "voices"]) {
    const result = run([command, "--seeds", "1"], { ...process.env, TMPDIR: dir });
    assert.equal(result.status, 1, result.stderr);
    assert.match(result.stderr, /set --python to the absolute path of a trusted/);
    assert.equal(existsSync(marker), false);
  }
});

test("generation does not resolve an explicit interpreter through PATH", () => {
  for (const command of ["build", "voices"]) {
    const result = run([command, "--python", "python3"]);
    assert.equal(result.status, 1, result.stderr);
    assert.match(result.stderr, /set --python to the absolute path of a trusted/);
  }
});

test("an absolute interpreter reaches command validation", () => {
  const result = run(["voices", "--python", process.execPath, "--personas", "unknown-persona"]);
  assert.equal(result.status, 1, result.stderr);
  assert.match(result.stderr, /unknown personas: unknown-persona/);
});

test("checking the voice track needs no Python interpreter", () => {
  const result = run(["check"]);
  assert.equal(result.status, 0, result.stderr || result.stdout);
  assert.match(result.stdout, /voice track in sync/);
});
