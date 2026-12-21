// @ts-check
import { describe, it } from "vitest";
import fs from "node:fs";
import path from "node:path";
import { createRequire } from "node:module";

const require = createRequire(import.meta.url);
const { runScenario } = require("./work_queue_scenario.test_helpers.cjs");
const { expectGolden } = require("./work_queue_golden.test_helpers.cjs");

const SCENARIOS = path.resolve(path.dirname(require.resolve("./work_queue_step.cjs")), "../../../specs/work-queue/fixtures/scenarios");

describe("work queue scenarios", () => {
  const names = fs
    .readdirSync(SCENARIOS)
    .filter(file => file.endsWith(".json"))
    .map(file => file.slice(0, -".json".length))
    .sort();
  it.each(names)("%s equals its Go golden", { timeout: 60000 }, async name => {
    const fixture = JSON.parse(fs.readFileSync(path.join(SCENARIOS, `${name}.json`), "utf8"));
    const reports = await runScenario(fixture);
    expectGolden(
      "scenario",
      name,
      reports,
      fixture.scenario.steps.map((/** @type {{entry: string}} */ step, /** @type {number} */ index) => `${index} ${step.entry}`)
    );
  });
});
