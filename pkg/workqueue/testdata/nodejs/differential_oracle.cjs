// Differential oracle: runs the JavaScript work queue implementation on Go-supplied
// cases. Usage: node differential_oracle.cjs <abs path of actions/setup/js>
// stdin {"cases":[{"op","input"}]}; stdout one canonical JSON line per case:
// {"ok":true,"value":…} or {"ok":false,"code":"…"}.
"use strict";

const fs = require("node:fs");
const path = require("node:path");

const root = process.argv[2];
const load = name => require(path.join(root, name));
const { canonical, identity, parseStrictJSON } = load("work_queue_codec.cjs");
const { decimal } = load("work_queue_policy.cjs");
const { checkpointCommit, replayTransactions, serializeProjection, serializeTransactionLog, validateOperation } = load("work_queue_replay.cjs");
const { planDispatch } = load("work_queue_scheduler.cjs");
const { renderPool } = load("work_queue_render.cjs");

/** @type {Record<string, (input: any) => any>} */
const OPS = {
  // replayCommand of the former work_queue_conformance_checks.cjs.
  replay(input) {
    try {
      const state = replayTransactions(input.transactions);
      const output = { state: serializeProjection(state), canonical: serializeTransactionLog(input.transactions) };
      if (input.parameters) output.decision = planDispatch(state, input.parameters, input.request_id);
      if (input.checkpoint) output.checkpoint = checkpointCommit(state, input.checkpoint, 1);
      return output;
    } catch (error) {
      if (typeof error?.code !== "string") throw error;
      return { error: error.code };
    }
  },
  renderPool: input => renderPool(replayTransactions(input.transactions), input.pool),
  canonical: input => canonical(parseStrictJSON(input.text)),
  canonicalTyped(input) {
    const value = Number(input.literal);
    const containers = { root: value, object: { value }, array: [value], nested: { payload: { numbers: [value], sentinel: "9007199254740993" } } };
    return canonical(containers[input.container]);
  },
  identity: input => identity(input.value, "identity"),
  validateOperation: input => (validateOperation(input.operation), true),
  decimal: input => decimal(input.value, "native ID", "ledger_invalid"),
};

// Each component's ops live in oracle_ops_<component>.cjs: module.exports = ({ root, load }) => ({ op: input => … }).
for (const file of fs
  .readdirSync(__dirname)
  .filter(name => /^oracle_ops_[a-z_]+\.cjs$/.test(name))
  .sort()) {
  for (const [op, fn] of Object.entries(require(path.join(__dirname, file))({ root, load }))) {
    if (Object.hasOwn(OPS, op)) throw new Error(`duplicate oracle op ${op} in ${file}`);
    OPS[op] = fn;
  }
}

const realNow = Date.now;
const request = JSON.parse(fs.readFileSync(0, "utf8"));
const lines = [];
for (const { op, input } of request.cases) {
  if (!Object.hasOwn(OPS, op)) throw new Error(`unknown oracle op ${op}`);
  Date.now = input && typeof input === "object" && Number.isSafeInteger(input.now) ? () => input.now : realNow;
  try {
    lines.push(canonical({ ok: true, value: OPS[op](input) }));
  } catch (error) {
    const code = typeof error?.code === "string" ? error.code : `${error?.name ?? "Error"}: ${error?.message ?? String(error)}`;
    lines.push(canonical({ ok: false, code }));
  } finally {
    Date.now = realNow;
  }
}
process.stdout.write(lines.join("\n") + (lines.length ? "\n" : ""));
