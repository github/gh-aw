// @ts-check
import { describe, it, expect } from "vitest";
import { createRequire } from "module";

const require = createRequire(import.meta.url);
const { parseBackoffConfig, backoffLevel, cronFiresWithin } = require("./work_queue_backoff.cjs");
const { expectGolden, oracleResult } = require("./work_queue_golden.test_helpers.cjs");

describe("work_queue_backoff goldens", () => {
  it("backoffLevel", () => {
    const configs = [
      { size: 4, schedules: ["0 */2 * * *"] },
      { size: 4, step: 2, schedules: ["0 */2 * * *", "0 */4 * * *", "0 0 * * *"] },
      { size: 1, step: 1, schedules: ["0 0 * * *", "0 0 */2 * *"] },
    ];
    const cases = configs.flatMap(config => [0, 1, 3, 4, 5, 6, 8, 40].map(pending => ({ pending, config })));
    expectGolden(
      "backoffLevel",
      "cases",
      cases.map(({ pending, config }) => oracleResult(() => backoffLevel(pending, config))),
      cases.map(item => JSON.stringify(item))
    );
  });

  it("parseBackoffConfig", () => {
    const raws = [
      "",
      "x",
      "[]",
      `{"size":4,"schedules":["0 */2 * * *"]}`,
      `{"size":4,"step":3,"schedules":["0 */2 * * *","5 1/3 * 2 *"]}`,
      `{"schedules":["0 0 * * *"]}`,
      `{"size":0,"schedules":["0 0 * * *"]}`,
      `{"size":4097,"schedules":["0 0 * * *"]}`,
      `{"size":"4","schedules":["0 0 * * *"]}`,
      `{"size":4,"step":0,"schedules":["0 0 * * *"]}`,
      `{"size":4,"schedules":[]}`,
      `{"size":4,"schedules":"0 0 * * *"}`,
      `{"size":4,"schedules":["0 0 * *"]}`,
      `{"size":4,"schedules":["0 0 * * 1"]}`,
      `{"size":4,"schedules":["1-5 0 * * *"]}`,
      `{"size":4,"schedules":[${Array(17).fill(`"0 0 * * *"`).join(",")}]}`,
      `{"size":4,"schedules":["0 0 * * *"],"extra":true}`,
    ];
    expectGolden(
      "parseBackoffConfig",
      "cases",
      raws.map(raw => oracleResult(() => parseBackoffConfig({ GH_AW_WORK_QUEUE_BACKOFF: raw }))),
      raws
    );
  });

  it("cronFiresWithin", () => {
    const hour = 3600000;
    const day = 24 * hour;
    const base = 1767225600000; // 2026-01-01T00:00:00Z
    const windows = [
      [base, base + hour],
      [base - 1, base],
      [base, base + 59999],
      [base + 1, base + 2 * hour],
      [base, base + 3 * day],
      [base, base + 40 * day],
      [base, base + 400 * day],
      [base + day, base],
      [-day, 0],
    ];
    const crons = ["0 */2 * * *", "30 1 * * *", "0 0 */2 * *", "15 3 1 2 *", "0 0 29 2 *", "*/7 */5 * * *", "59 23 31 12 *"];
    const cases = crons.flatMap(cron => windows.map(([after, until]) => ({ cron, after, until })));
    for (const cron of ["* * * *", "0 0 * * 1", "60 0 * * *", "0 24 * * *", "0 0 0 * *", "0 0 * 13 *", "0 0 * 0 *", "*/0 0 * * *", "1-5 0 * * *", "0 0 * * * *", "99999999999999999999 0 * * *", "0/99999999999999999999 0 * * *"]) {
      cases.push({ cron, after: base, until: base + day });
    }
    expectGolden(
      "cronFiresWithin",
      "cases",
      cases.map(({ cron, after, until }) => oracleResult(() => cronFiresWithin(cron, after, until))),
      cases.map(item => JSON.stringify(item))
    );
  });

  it("never fires in a NaN window", () => {
    expect(cronFiresWithin("* * * * *", Number.NaN, 1767225600000)).toBe(false);
    expect(cronFiresWithin("* * * * *", 0, Number.NaN)).toBe(false);
  });
});
