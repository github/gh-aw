import { afterEach, beforeEach, expect, it } from "vitest";
import fs from "node:fs";
import { spawnSync } from "node:child_process";
import os from "node:os";
import path from "node:path";

const { validateResults } = require("./validate_threat_detection_results.cjs");
const clean = { prompt_injection: false, secret_leak: false, malicious_patch: false, reasons: [], warnings: [] };
let dir, output, full;
function write(file, value) {
  fs.writeFileSync(file, JSON.stringify(value));
}
beforeEach(() => {
  dir = fs.mkdtempSync(path.join(os.tmpdir(), "verdict-pair-"));
  output = path.join(dir, "detection_result.json");
  full = path.join(dir, "detection_result_full.json");
  write(output, clean);
  write(full, clean);
});
afterEach(() => fs.rmSync(dir, { recursive: true, force: true }));

it("accepts clean and finding pairs with private reasons", () => {
  validateResults(dir);
  const finding = { ...clean, secret_leak: true };
  write(full, { ...finding, reasons: ["private evidence"] });
  write(output, finding);
  validateResults(dir);
  expect(JSON.parse(fs.readFileSync(full, "utf8")).reasons).toEqual(["private evidence"]);
});

it("publishes an eligible candidate on the host and validates that exact pair", () => {
  const { publishCandidate } = require("./publish_threat_detection.cjs");
  const artifacts = path.join(dir, "inputs");
  fs.mkdirSync(path.join(artifacts, "aw-prompts"), { recursive: true });
  fs.writeFileSync(path.join(artifacts, "aw-prompts/prompt.txt"), "Static prompt");
  write(path.join(artifacts, "agent_output.json"), { items: [{ body: "sample" }] });
  const candidate = path.join(dir, "report.json");
  write(candidate, { ...clean, secret_leak: true, reasons: ["private evidence"], warnings: [{ field: "private", code: "unused", message: "untrusted warning" }] });
  publishCandidate(candidate, artifacts, output);
  validateResults(dir);
  const publicText = fs.readFileSync(output, "utf8");
  expect(JSON.parse(publicText).secret_leak).toBe(true);
  expect(publicText).not.toMatch(/private evidence|untrusted warning/);
  expect(JSON.parse(fs.readFileSync(full, "utf8")).reasons).toEqual(["private evidence"]);
});

it.each([
  ["true", 0, "warning"],
  ["false", 1, "failure"],
])("applies continue-on-error=%s to an engine outage with no verdict", (policy, code, conclusion) => {
  fs.unlinkSync(full);
  fs.unlinkSync(output);
  fs.writeFileSync(path.join(dir, "detection.log"), "THREAT_DETECTION_STATUS: reason=engine_error exit=2\n");
  const commandFile = path.join(dir, "step-output");
  fs.writeFileSync(commandFile, "");
  const env = { ...process.env, GITHUB_OUTPUT: commandFile, GITHUB_ENV: "", DETECTION_AGENTIC_EXECUTION_OUTCOME: "failure", RUN_DETECTION: "true", GH_AW_DETECTION_CONTINUE_ON_ERROR: policy };
  const validate = spawnSync(process.execPath, [require.resolve("./validate_threat_detection_results.cjs"), dir], { env });
  expect(validate.status).toBe(0);
  expect(fs.readFileSync(commandFile, "utf8")).toBe("");
  const finish = spawnSync(process.execPath, [require.resolve("./conclude_threat_detection.cjs"), output], { env: { ...env, DETECTION_VALIDATION_OUTCOME: "success" } });
  expect(finish.status).toBe(code);
  expect(fs.readFileSync(commandFile, "utf8")).toContain(`conclusion=${conclusion}\n`);
  expect(fs.readFileSync(commandFile, "utf8")).toContain("reason=agent_failure");
  expect(() => validateResults(dir, "success")).toThrow();
});

it("accepts a valid finding even when the engine exits nonzero", () => {
  write(output, { ...clean, prompt_injection: true });
  write(full, { ...clean, prompt_injection: true, reasons: ["finding"] });
  const commandFile = path.join(dir, "step-output");
  const validate = spawnSync(process.execPath, [require.resolve("./validate_threat_detection_results.cjs"), dir], {
    env: { ...process.env, DETECTION_AGENTIC_EXECUTION_OUTCOME: "failure", GITHUB_OUTPUT: commandFile },
  });
  expect(validate.status).toBe(0);
  expect(fs.readFileSync(commandFile, "utf8")).toBe("valid=true\n");
});

it.each([
  () => fs.writeFileSync(output, JSON.stringify(clean).replace('"reasons":[]', '"reasons":["private"],"reasons":[]')),
  () => {
    fs.unlinkSync(full);
    fs.unlinkSync(output);
    fs.symlinkSync(full, output);
  },
  () => fs.unlinkSync(full),
  () => fs.unlinkSync(output),
  () => fs.writeFileSync(full, "{"),
  () => write(output, { ...clean, reasons: ["private evidence"] }),
  () => write(full, { ...clean, prompt_injection: true, reasons: ["finding"] }),
  () => write(output, { ...clean, extra: "data" }),
  () => write(full, { ...clean, warnings: [{ field: "patch", code: "ERR", message: "warning" }] }),
  () => {
    write(full, { ...clean, secret_leak: true });
    write(output, { ...clean, secret_leak: true });
  },
  () => {
    fs.unlinkSync(output);
    fs.symlinkSync(full, output);
  },
  () => {
    fs.unlinkSync(output);
    fs.linkSync(full, output);
  },
])("rejects invalid report pairs", corrupt => {
  corrupt();
  expect(() => validateResults(dir, "failure")).toThrow();
});
