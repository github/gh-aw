// Smoke producer for the experimental program engine (.github/workflows/smoke-program.md).
// Dispatches one of two tasks to the smoke worker through the WorkQueue SDK.
import { WorkQueue } from "gh-aw/workqueue";
import { assertProgramSandbox } from "./smoke-sandbox.mts";

// effect_contract kind "none" forbids the Claim any resource write.
const tasks = [
  { task: "square", value: 3, effect_contract: { kind: "none" } },
  { task: "cube", value: 3, effect_contract: { kind: "none" } },
];

function getRandomInt(min: number, max: number): number {
  return Math.floor(Math.random() * (max - min + 1)) + min;
}

assertProgramSandbox();
const wq = new WorkQueue({ pool: "program-smoke", worker: "smoke-program-worker" });
const work = wq.dispatch(tasks[getRandomInt(0, tasks.length - 1)]);
console.log(`Program smoke staged: graph=${work.graph_id} node=${work.node_key} task=${work.payload.task} runtime=${process.version}`);
