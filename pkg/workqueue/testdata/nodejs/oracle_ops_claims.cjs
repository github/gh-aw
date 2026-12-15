// Differential oracle ops of the Claim scope, effect gate, adapters and memory.
"use strict";

const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const Module = require("node:module");

// Environment variables a case may set; every other one of these is cleared.
const CASE_ENV = [
  "GITHUB_SERVER_URL",
  "GITHUB_API_URL",
  "GITHUB_EVENT_PATH",
  "GH_AW_WORK_QUEUE_ENABLED",
  "GH_AW_WORK_QUEUE_ROLE",
  "GH_AW_WORK_QUEUE_SNAPSHOT",
  "GH_AW_CLAIM_ASSIGNMENT",
  "GH_AW_SAFE_OUTPUTS_STAGED",
];

module.exports = ({ root, load }) => {
  /** Load a module's unexported functions by compiling it with an extra export. */
  const internals = (name, names) => {
    const filename = path.join(root, name);
    const child = new Module(filename, module);
    child.filename = filename;
    child.paths = Module._nodeModulePaths(root);
    child._compile(`${fs.readFileSync(filename, "utf8")}\nmodule.exports.__internals = { ${names.join(", ")} };`, filename);
    return child.exports.__internals;
  };
  const effectClient = internals("work_queue_effect_client.cjs", ["repositoryFromRoute", "mutationArguments", "effectLine"]);

  const withEnv = (input, fn) => {
    const saved = Object.fromEntries(CASE_ENV.map(key => [key, process.env[key]]));
    const savedContext = global.context;
    for (const key of CASE_ENV) delete process.env[key];
    Object.assign(process.env, input?.env ?? {});
    let directory;
    try {
      directory = fs.mkdtempSync(path.join(os.tmpdir(), "wq-claims-"));
      process.env.GH_AW_WORK_QUEUE_SNAPSHOT = path.join(directory, typeof input?.snapshot === "string" ? "snapshot.json" : "absent.json");
      if (typeof input?.snapshot === "string") fs.writeFileSync(process.env.GH_AW_WORK_QUEUE_SNAPSHOT, input.snapshot);
      if (input?.event) global.context = { payload: input.event };
      else delete global.context;
      return fn();
    } finally {
      for (const key of CASE_ENV) {
        if (saved[key] === undefined) delete process.env[key];
        else process.env[key] = saved[key];
      }
      global.context = savedContext;
      if (directory) fs.rmSync(directory, { recursive: true, force: true });
    }
  };

  const scope = () => load("work_queue_claim_scope.cjs");

  return {
    normalizeAssignment: input => scope().normalizeAssignment(input.value),
    normalizeClaimScope: input => scope().normalizeClaimScope(input.message, input.assignment),
    claimContext: input =>
      withEnv(input, () => {
        const context = scope().readClaimScopeContext();
        if (!context) return { scope: null };
        const { snapshot, assignment } = context;
        const result = {
          role: snapshot.role,
          assignment,
          snapshot: { sha: snapshot.sha, empty_log: snapshot.transactionLog === "", worker_null: snapshot.worker === null, ...(snapshot.visible_work_ids ? { visible_work_ids: snapshot.visible_work_ids } : {}) },
        };
        if (!assignment) return result;
        const identity = scope().claimIdentity(assignment.claims[0].handle, assignment);
        result.identity = identity;
        result.namespace = scope().claimNamespace(identity);
        if (snapshot.transactionLog) {
          try {
            const work = load("work_queue_replay.cjs").replayTransactionLog(snapshot.transactionLog).works.get(identity.work_id);
            if (work) result.work = { node_key: work.node_key, graph_id: work.graph_id, pool: work.pool };
          } catch {
            // The parent node key is presentation only.
          }
        }
        return result;
      }),
    normalizeRuntimeMessage: input => withEnv(input, () => scope().normalizeRuntimeMessage(input.message)),
    repositoryFromRoute: input => withEnv(input, () => effectClient.repositoryFromRoute(input.route, input.params)),
    mutationArguments: input => effectClient.mutationArguments(input.query, input.variables),
    effectLine: input => load("work_queue_codec.cjs").canonical(effectClient.effectLine(input.effect)),
    graphEffectIdentity: input => load("work_queue_effect_client.cjs").graphEffectIdentity(input.query, input.variables, input.response),
    validateEffectResource: input => withEnv(input, () => load("work_queue_resource_scope.cjs").validateEffectResource(input.resource)),
    canonicalResourceTarget: input => withEnv(input, () => load("work_queue_effect_resource.cjs").canonicalResourceTarget(input.resource)),
    gitPushRepository: input => withEnv(input, () => load("work_queue_git_effects.cjs").gitPushRepository(input.url)),
    prepareMemorySnapshot: input => withEnv(input, () => load("work_queue_memory.cjs").prepareMemorySnapshot(input.message, input.config, input.assignment === undefined ? {} : { assignment: input.assignment })),
    validateAdapter: input => (load("work_queue_claim_adapters.cjs").validateAdapter(input.adapter), true),
  };
};
