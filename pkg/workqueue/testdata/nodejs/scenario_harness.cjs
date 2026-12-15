// Scenario harness: runs one JavaScript work queue job step against the Go fake
// GitHub. Usage: node scenario_harness.cjs <abs path of actions/setup/js>
// stdin {"entry","options","env","now","api":"http://127.0.0.1:port","uuids":[…]}.
// The step's process env is exactly "env"; @actions/core writes GITHUB_OUTPUT and
// GITHUB_STEP_SUMMARY files the Go test reads afterwards. The process exit code is the step's.
"use strict";

const fs = require("node:fs");
const path = require("node:path");
const crypto = require("node:crypto");

const root = process.argv[2];
const input = JSON.parse(fs.readFileSync(0, "utf8"));

// The step sees only the scenario environment (plus what Node itself needs).
for (const key of Object.keys(process.env)) if (!["PATH", "HOME", "SYSTEMROOT"].includes(key)) delete process.env[key];
Object.assign(process.env, input.env);

const realNow = Date.now;
Date.now = () => input.now;
let uuid = 0;
crypto.randomUUID = () => input.uuids[uuid++] ?? `00000000-0000-4000-8000-${String(900000000000 + uuid).padStart(12, "0")}`;

const load = name => require(path.join(root, name));
const core = require(path.join(root, "node_modules/@actions/core"));
const github = require(path.join(root, "node_modules/@actions/github"));
const { registerQueueLedgerClient } = load("work_queue_git_transport.cjs");

/** Branch refs advertised before the step (the Git transport's ls-remote). */
let advertised = new Map();

/**
 * A real Octokit whose requests reach the fake GitHub; it is also the queue ledger
 * client, with the Git transport's Claim-branch pruning over the fake's leased deletion.
 */
function fakeOctokit(token) {
  const client = github.getOctokit(token || "scenario-token", {
    request: {
      fetch: (url, options) => fetch(String(url).replace(/^https:\/\/[^/]+(\/api\/v3)?/, input.api), options),
    },
  });
  const branch = "work-queue";
  client.claimRefMatches = (ref, expected, prefix) =>
    ref !== "refs/heads/main" &&
    ref !== `refs/heads/${branch}` &&
    typeof prefix === "string" &&
    /^[A-Za-z0-9_-]+(?:\/[A-Za-z0-9_-]+)*$/.test(prefix) &&
    ref.startsWith(`refs/heads/${prefix}/claims/`) &&
    /^[a-f0-9]{64}$/.test(ref.slice(`refs/heads/${prefix}/claims/`.length)) &&
    /^(?:[0-9a-f]{40}|[0-9a-f]{64})$/.test(expected) &&
    advertised.get(ref) === expected;
  client.pruneClaimRef = async (ref, expected, prefix) => {
    if (!client.claimRefMatches(ref, expected, prefix)) return false;
    const [owner, repo] = process.env.GITHUB_REPOSITORY.split("/");
    await client.request(`DELETE /repos/{owner}/{repo}/git/${ref}?sha=${expected}`, { owner, repo });
    advertised.delete(ref);
    return true;
  };
  registerQueueLedgerClient(client, client);
  return client;
}

/** A Claim library failure as both sides report it. */
function claimFailure(error) {
  return {
    ok: false,
    code: typeof error?.code === "string" ? error.code : null,
    message: Number.isInteger(error?.status) ? `HTTP ${error.status}` : error?.message,
    ...(error?.state === undefined ? {} : { state: error.state }),
    ...(error?.suppressed === undefined ? {} : { suppressed: error.suppressed }),
  };
}

/** Runs fn inside the snapshot Claim's execution; output "result", effects appended to the effects file. */
async function claimScenario(fn, options) {
  const scope = load("work_queue_claim_scope.cjs");
  const { assignment } = scope.readClaimScopeContext();
  const effects = [];
  let result;
  try {
    result = await scope.withClaimExecution({ assignment, claim_handle: assignment.claims[0].handle, effects, ...(options.staged ? { staged: true } : {}) }, () =>
      scope.withClaimOutputType(options.output_type, () => fn(scope))
    );
  } catch (error) {
    result = claimFailure(error);
  }
  core.setOutput("result", load("work_queue_codec.cjs").canonical(result));
  load("work_queue_effect_client.cjs").appendClaimEffects(effects);
}

const ENTRIES = {
  operator_submit_work: async options => {
    const { WorkQueue } = load("work_queue.cjs");
    const queue = new WorkQueue({ githubClient: global.github, repository: process.env.GITHUB_REPOSITORY });
    const result = await queue.submit(options.actor, [WorkQueue.newWork(options.work)]);
    core.setOutput("publication", JSON.stringify(result));
  },
  operator_read: async () => {
    const { WorkQueue } = load("work_queue.cjs");
    const queue = new WorkQueue({ githubClient: global.github, repository: process.env.GITHUB_REPOSITORY });
    const { state } = await queue.read();
    core.setOutput("projection", load("work_queue_codec.cjs").canonical(load("work_queue_replay.cjs").serializeProjection(state)));
  },
  operator_convert: async () => {
    const { loadQueue } = load("work_queue_binding.cjs");
    const { state } = await loadQueue({ githubClient: global.github, context: global.context, role: "administrator", core });
    core.setOutput("projection", load("work_queue_codec.cjs").canonical(load("work_queue_replay.cjs").serializeProjection(state)));
  },
  dispatch: options => load("workqueue.cjs").main(options),
  schedule: options => load("work_queue_schedule.cjs").main(options),
  backoff: () => load("check_work_queue_backoff.cjs").main(),
  snapshot: options => load("write_work_queue_snapshot.cjs").main(options),
  collect_intents: () => load("collect_work_queue_intents.cjs").main({ core }),
  controls: options => load("work_queue_control_adapter.cjs").main(options),
  finish: options => load("finish_work_queue_claim.cjs").main(options),
  terminate: options => load("reconcile_work_queue_run.cjs").main({ core, githubClient: global.github, context: global.context, ...options }),
  maintain: options => load("reconcile_work_queue_run.cjs").maintenance({ projectIssues: true, ...options }),
  issue_event: options => load("work_queue_issue_events.cjs").main(options),
  project_issues: async () => {
    const result = await load("work_queue_issues.cjs").projectIssues({ githubClient: global.github, context: global.context, core, policy: load("work_queue_policy.cjs").readWorkQueuePolicyEnv() });
    core.setOutput("projection", JSON.stringify(result));
  },
  summary: options => load("work_queue_summary.cjs").main({ core, githubClient: global.github, context: global.context, ...options }),
  prepare_claim_adapter: options => load("work_queue_prepare_claim_adapter.cjs").main(options),
  // Claim plane library calls (S14-S16): one per-Claim execution of the snapshot's Claim.
  claim_authorize: options =>
    claimScenario(async scope => {
      let proof = null;
      try {
        const message = await scope.assertClaimAuthorized(options.message, {
          effect: options.effect === true,
          ...(options.resource === undefined ? {} : { resource: options.resource }),
          requireCompletion: options.require_completion !== false,
          authorize: async request => (proof = await load("finish_work_queue_claim.cjs").authorizeWorkerClaim(request)),
        });
        return { ok: true, message, proof };
      } catch (error) {
        return { ...claimFailure(error), proof };
      }
    }, options),
  claim_effect: options =>
    claimScenario(async scope => {
      const client = load("work_queue_effect_client.cjs").wrapClaimEffectClient(global.github, { claim_handle: scope.currentClaimHandle(), ...(options.target_repository ? { targetRepository: options.target_repository } : {}) });
      const run = async () => {
        if (options.graphql) return client.graphql(options.graphql.query, options.graphql.variables);
        let target = client;
        for (const name of options.call.names) target = target[name];
        return (await target(...options.call.args)).data;
      };
      return { ok: true, value: await (options.resources ? scope.withClaimResourceEffects(options.resources, options.operations, run) : run()) };
    }, options),
  effect_execute: options =>
    claimScenario(async () => {
      const handlers = {
        github_rest: () => load("work_queue_rest_adapter.cjs").createRestEffectHandler(options.adapter, global.github),
        github_graphql: () => load("work_queue_graphql_adapter.cjs").createGraphqlEffectHandler(options.adapter, global.github),
        git_tree: () => load("work_queue_git_tree_adapter.cjs").createGitTreeEffectHandler(options.adapter, global.github),
        sarif: () => load("work_queue_code_scanning.cjs").main(options.config, global.github),
        code_coverage: () => load("work_queue_code_coverage.cjs").main(options.config, global.github),
        upload_asset: () => load("work_queue_upload_assets.cjs").main(options.config, global.github),
      };
      const handler = await handlers[options.kind]();
      return { ok: true, value: await handler(options.message) };
    }, options),
};

async function run() {
  const { Context } = require(path.join(root, "node_modules/@actions/github/lib/context"));
  global.core = core;
  global.context = new Context();
  global.github = fakeOctokit(process.env.GH_AW_WORK_QUEUE_TOKEN || process.env.GITHUB_TOKEN);
  const [owner, repo] = process.env.GITHUB_REPOSITORY.split("/");
  const refs = await global.github.request("GET /repos/{owner}/{repo}/git/matching-refs/heads/", { owner, repo });
  advertised = new Map(refs.data.map(ref => [ref.ref, ref.object.sha]));
  global.getOctokit = token => fakeOctokit(token);
  global.exec = require(path.join(root, "node_modules/@actions/exec"));
  global.io = require(path.join(root, "node_modules/@actions/io"));
  if (!Object.hasOwn(ENTRIES, input.entry)) throw new Error(`unknown scenario entry ${input.entry}`);
  const options = input.options ?? {};
  // Claim entries name step files through $DIR, the directory of RUNNER_TEMP.
  const claimEntry = ["claim_authorize", "claim_effect", "effect_execute"].includes(input.entry);
  await ENTRIES[input.entry](claimEntry ? JSON.parse(JSON.stringify(options).replaceAll("$DIR", path.dirname(process.env.RUNNER_TEMP))) : options);
}

run()
  .catch(error => {
    process.exitCode = 1;
    process.stderr.write(`${error?.stack ?? error}\n`);
  })
  .finally(() => {
    Date.now = realNow;
  });
