import { afterEach, beforeEach, expect, it } from "vitest";
import fs from "node:fs";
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
  () => fs.writeFileSync(output, JSON.stringify(clean).replace('"reasons":[]', '"reasons":["private"],"reasons":[]')),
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
  expect(() => validateResults(dir)).toThrow();
});
