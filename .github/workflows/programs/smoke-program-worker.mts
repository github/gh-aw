// Smoke worker for the experimental program engine (.github/workflows/smoke-program-worker.md).
// Squares or cubes the assigned task's value and finishes its Claim through the WorkQueue SDK.
import { execFileSync } from "node:child_process";
import { WorkQueue } from "gh-aw/workqueue";
import { assertProgramSandbox } from "./smoke-sandbox.mts";

assertProgramSandbox();
const wq = new WorkQueue();
const { work_id: workId, work } = wq.claim();
const { task, value } = work;
if (work.effect_contract?.kind !== "none" || !Number.isInteger(value) || (task !== "square" && task !== "cube")) {
  wq.finish("failed");
  throw new Error(`Smoke Work ${workId} has an invalid payload; staged a failed finish`);
}
const result = task === "square" ? value ** 2 : value ** 3;
const message = `Program smoke result: work=${workId} task=${task} value=${value} result=${result}`;
// The safeoutputs CLI exits non-zero on any error, so a failed noop never reaches finish().
execFileSync("safeoutputs", ["noop", JSON.stringify({ message })], { stdio: ["ignore", "inherit", "inherit"] });
wq.finish();
console.log(message);
