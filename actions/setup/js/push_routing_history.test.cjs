import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { execFileSync } from "node:child_process";
import { writeUnifiedSession } from "./unified_session.cjs";

const req = require;
const fixtures = req("./fixtures/routing_analytics_runs.cjs");
const { readJsonlFile } = req("./jsonl_helpers.cjs");
const { sessionEvidence: extractSessionEvidence } = req("./routing_evidence.cjs");
const { BOUNDS, applyRun, emptyState, trimRuns } = req("./routing_history.cjs");
const { annotateRecordedLines, collectTransitionAnomalies, formatRunSummary, ineligibility, isReadOnlyTokenWriteError, listRuns, main, readConfig, readHistory, verifyTrustMain } = req("./push_routing_history.cjs");
const sessionEvidence = (events, subAgentModels) => extractSessionEvidence(events, { subAgentModels, warn: global.core.warning });

const BRANCH = "memory/adaptive-routing/triage";
const GENERATION = `${"a".repeat(64)}:${"b".repeat(64)}`;
const PAIR = "github-copilot/model-a@high";
const observations = { access: "YES", prereq: "NO", policy: "UNKNOWN", delivery: "UNAVAILABLE", recovered: "NO", gap: "YES", progress: "YES", limit: "NO", noop: "NO" };
const MALFORMED_CHARGE_WINDOW = { runs: "bad", charged: [99, 100] };

let root;
let summaryDir;
beforeEach(() => {
  root = fs.mkdtempSync(path.join(os.tmpdir(), "routing-history-writer-"));
  global.core = { info: vi.fn(), warning: vi.fn(), debug: vi.fn(), error: vi.fn(), setFailed: vi.fn(), setOutput: vi.fn(), summary: { addRaw: vi.fn().mockReturnThis(), write: vi.fn() } };
});
afterEach(() => {
  vi.useRealTimers();
  delete global.core;
  fs.rmSync(root, { recursive: true, force: true });
  if (summaryDir) {
    fs.rmSync(summaryDir, { recursive: true, force: true });
    summaryDir = undefined;
  }
});

const git = (cwd, ...args) => execFileSync("git", args, { cwd, encoding: "utf8", stdio: ["ignore", "pipe", "pipe"] }).trim();
const bareGit = (dir, ...args) => git(dir, "--git-dir", dir, ...args);

function bareRemote() {
  const dir = fs.mkdtempSync(path.join(root, "remote-"));
  execFileSync("git", ["init", "--quiet", "--bare", dir]);
  bareGit(dir, "config", "user.name", "remote");
  bareGit(dir, "config", "user.email", "remote@example.com");
  return dir;
}

const remoteHead = remote =>
  execFileSync("git", ["ls-remote", remote, `refs/heads/${BRANCH}`], { encoding: "utf8" })
    .trim()
    .split(/\s+/)[0] || "";
const remoteFile = (remote, file) => bareGit(remote, "show", `${BRANCH}:${file}`);
const remoteState = remote => JSON.parse(remoteFile(remote, "state.json"));
const remoteRuns = remote =>
  remoteFile(remote, "runs.jsonl")
    .split("\n")
    .map(line => JSON.parse(line));

/**
 * GraphQL's createCommitOnBranch, reduced to what the save loop relies on: the commit lands only
 * while the branch is still at the expected head.
 */
function signedPush(remote, { lose = 0, fail = false } = {}) {
  const pushes = [];
  const push = async ({ branch, baseRef, cwd }) => {
    const head = remoteHead(remote);
    if (fail || head !== baseRef) throw new Error(`ERR_API: expected head ${baseRef} but ${branch} is at ${head || "nothing"}`);
    execFileSync("git", ["push", "--quiet", `--force-with-lease=refs/heads/${branch}:${baseRef}`, remote, `HEAD:refs/heads/${branch}`], { cwd, stdio: "pipe" });
    pushes.push(git(cwd, "rev-parse", "HEAD"));
    // The commit landed, but the response never arrived.
    if (pushes.length <= lose) throw new Error("ERR_API: connection reset");
    return pushes.at(-1);
  };
  return Object.assign(push, { pushes });
}

const lsRemote = async (command, args, options) => ({ stdout: execFileSync(command, args, { cwd: options.cwd, encoding: "utf8" }), stderr: "", exitCode: 0 });

const runCreatedAt = number => new Date(Date.parse("2026-11-01T00:00:00Z") + number * 60_000).toISOString().replace(/\.\d{3}Z$/, "Z");

function paginationRun(number, overrides = {}) {
  return { id: 9000 + number, run_number: number, created_at: runCreatedAt(number), status: "completed", conclusion: "success", head_branch: "main", event: "schedule", run_attempt: 1, ...overrides };
}

function reconcilePagination(githubClient, floor, runNumber) {
  return listRuns({
    githubClient,
    owner: "octo",
    repo: "repo",
    workflowFile: "triage.lock.yml",
    defaultBranch: "main",
    runId: String(9000 + runNumber),
    runNumber,
    state: { ...emptyState("triage"), generation: { hash: GENERATION, since_run: 1 }, last_run: floor, reconciled_through: floor, unresolved_runs: [] },
    runs: [],
    generation: GENERATION,
  });
}

function fakeGitHub(remote, { runs = [], jobs = {}, attempts = {}, listWorkflowRuns } = {}) {
  const calls = { jobs: [], jobParams: [], attempts: [], attemptParams: [], lists: [], contents: [], runs: [] };
  const client = {
    calls,
    rest: {
      repos: {
        get: async () => ({ data: { default_branch: "main" } }),
        getContent: async ({ path: filePath, ref }) => {
          calls.contents.push({ path: filePath, ref });
          throw Object.assign(new Error("Not Found"), { status: 404 });
        },
      },
      git: {
        createCommit: async ({ message, tree, parents }) => ({ data: { sha: bareGit(remote, "commit-tree", tree, "-m", message, ...parents.flatMap(parent => ["-p", parent])), verification: { verified: true } } }),
        createRef: async ({ ref, sha }) => {
          try {
            bareGit(remote, "update-ref", ref, sha, "0".repeat(40));
          } catch {
            throw Object.assign(new Error("Reference already exists"), { status: 422 });
          }
          return { data: { ref } };
        },
      },
      actions: {
        listWorkflowRuns: async params => {
          calls.lists.push(params);
          if (listWorkflowRuns) return listWorkflowRuns(params);
          expect(params).not.toHaveProperty("branch");
          expect(params).not.toHaveProperty("event");
          expect(params).not.toHaveProperty("created");
          const { page = 1, per_page = 100 } = params;
          const start = (page - 1) * per_page;
          return { data: { total_count: runs.length, workflow_runs: runs.slice(start, start + per_page) } };
        },
        getWorkflowRun: async ({ run_id }) => {
          calls.runs.push(run_id);
          throw new Error(`Unexpected getWorkflowRun(${run_id}) call`);
        },
        getWorkflowRunAttempt: async params => {
          calls.attempts.push(params.run_id);
          calls.attemptParams.push(params);
          return { data: attempts[params.run_id] };
        },
        listJobsForWorkflowRunAttempt: async ({ run_id }) => ({ data: { jobs: jobs[run_id] || [] } }),
      },
    },
    paginate: async (method, params, mapPage) => {
      calls.jobs.push(params.run_id);
      calls.jobParams.push(params);
      const jobs = (await method(params)).data.jobs;
      return mapPage ? mapPage({ data: jobs, headers: {} }) : jobs;
    },
  };
  return client;
}

const ordinaryReceipt = (id, { generation = GENERATION, scope = "copilot/cost/shared", pair = PAIR } = {}) => ({
  event: "adaptive_selection",
  v: 2,
  workflow: "triage",
  run: { id: String(id), attempt: 1 },
  generation,
  mode: "live",
  scope,
  role: "ordinary",
  selected: pair,
  ordinary: pair,
  incumbent: { before: null, after: null },
});

/** A routed run's session: AW-1's verdict and AWF's selection, request and usage records. */
function sessionFile(name, outcome, { number, generation, engine = "copilot" }) {
  const firewall = (type, data) => ({ type, data, provenance: { component: "firewall", phase: "agent" } });
  const receipt = firewall("firewall.adaptive_routing", ordinaryReceipt(9000 + number, { generation, scope: `${engine}/cost/shared` }));
  receipt.provenance.path = "sandbox/firewall/logs/api-proxy-logs/adaptive-selection.jsonl";
  const events = [
    firewall("firewall.model_routing", { stage: "selection", selectedProvider: "copilot", wireModel: "model-a", selectedEffort: "high" }),
    firewall("firewall.model_routing", { stage: "request", requestId: "r1", routed: "as_selected", requestedModel: "model-a" }),
    firewall("firewall.token_usage", { requestId: "r1", provider: "copilot", aic: 2, usage: { inputTokens: 100, cacheReadInputTokens: 900, cacheCreationInputTokens: 0, outputTokens: 50 } }),
    receipt,
  ];
  if (outcome) events.unshift({ type: "routing.observation", data: outcome === "skip" ? { outcome, reason: "infrastructure" } : { outcome }, provenance: { component: "collector", phase: "conclusion" } });
  if (outcome === "failure") events.push({ type: "eval.result", data: { id: "routing_environment", answer: "NO" }, provenance: { component: "eval", phase: "evals" } });
  const file = path.join(root, `${name}.jsonl`);
  fs.writeFileSync(file, events.map(event => `${JSON.stringify(event)}\n`).join(""));
  return file;
}

/** One run's push_routing_history job. */
function save(remote, number, outcome, options = {}) {
  const {
    github = fakeGitHub(remote, { runs: Array.from({ length: number }, (_, i) => paginationRun(number - i)) }),
    push = signedPush(remote),
    attempt = "1",
    ref = "refs/heads/main",
    sleepFn = async () => {},
    session,
    generation = GENERATION,
    engine = "copilot",
    exploreAllowed,
  } = options;
  const workspaceDir = fs.mkdtempSync(path.join(root, `run-${number}-`));
  return main({
    github,
    context: { repo: { owner: "octo", repo: "demo" }, runId: 9000 + number, runNumber: number, payload: { repository: { default_branch: "main" } } },
    env: {
      GH_AW_ROUTING_WORKFLOW: "triage",
      GH_AW_ROUTING_GENERATION: generation,
      GH_AW_ROUTING_ENGINE: engine,
      GH_AW_ROUTING_GOAL: "cost",
      GH_AW_ROUTING_LEVEL: "",
      GH_AW_ROUTING_SESSION_FILE: session ?? sessionFile(`session-${number}`, outcome, { number, generation, engine }),
      ...(exploreAllowed === undefined ? {} : { GH_AW_ROUTING_EXPLORE_ALLOWED: String(exploreAllowed), GH_AW_ROUTING_EXPLORE_REASON: "clear" }),
      GITHUB_RUN_ATTEMPT: attempt,
      GITHUB_WORKFLOW_REF: `octo/demo/.github/workflows/triage.lock.yml@${ref}`,
      GH_TOKEN: "test-token",
      GITHUB_SERVER_URL: "https://github.com",
    },
    workspaceDir,
    remoteUrl: remote,
    pushSignedCommitsFn: push,
    execGetExecOutput: lsRemote,
    sleepFn,
  });
}

function seedHistory(remote, state, runs) {
  const dir = fs.mkdtempSync(path.join(root, "seed-"));
  execFileSync("git", ["init", "--quiet", dir]);
  git(dir, "config", "user.name", "seed");
  git(dir, "config", "user.email", "seed@example.com");
  fs.writeFileSync(path.join(dir, "state.json"), `${JSON.stringify(state)}\n`);
  fs.writeFileSync(path.join(dir, "runs.jsonl"), runs.map(line => `${JSON.stringify(line)}\n`).join(""));
  git(dir, "add", "--", "state.json", "runs.jsonl");
  git(dir, "commit", "-m", "Seed history");
  git(dir, "push", "--quiet", remote, `HEAD:refs/heads/${BRANCH}`);
}

describe("push_routing_history evidence", () => {
  /**
   * Write the run's unified session the way the conclusion job does, from AW-1's fixtures.
   * `includeCache` adds the flag AWF's meter uses to every token usage record.
   */
  function fixtureSession(id, { includeCache } = {}) {
    const dir = path.join(root, id);
    fs.cpSync(fixtures.runDir(id), dir, { recursive: true, filter: file => path.basename(file) !== "aw_session.jsonl" });
    if (includeCache !== undefined) {
      const log = path.join(dir, "sandbox/firewall/logs/api-proxy-logs/token-usage.jsonl");
      const records = [...readJsonlFile(log, { strict: true })].map(record => ({ ...record, input_tokens_include_cache: includeCache }));
      fs.writeFileSync(log, records.map(record => `${JSON.stringify(record)}\n`).join(""));
    }
    if (!fs.existsSync(path.join(dir, "agent_output.json"))) fs.writeFileSync(path.join(dir, "agent_output.json"), JSON.stringify({ items: [{ type: "create_issue" }], errors: [] }));
    const outputPath = path.join(dir, "usage/aw_session.jsonl");
    const jobResults = JSON.stringify({ activation: { result: "success" }, agent: { result: "success" } });
    writeUnifiedSession({ rootDir: dir, outputPath, warn: () => {}, dailyAIC: {}, admission: {}, jobDurations: {}, jobResults, routingObservation: true });
    return [...readJsonlFile(outputPath, { strict: true })];
  }

  it("derives run 39508154330's pair and cost from AWF's agent records, leaving its sub-agent out of the model's share", () => {
    const events = fixtureSession("39508154330");
    expect(sessionEvidence(events, fixtures.awInfo("39508154330").sub_agent_models)).toEqual({
      observation: { outcome: "success" },
      pair: "github-copilot/gpt-5.6-luna@max",
      cost: { credits: 3.180764, model_credits: 0.652539, tokens: [12, 56302, 19159, 506, null] },
    });
    const overlapping = [...fixtures.awInfo("39508154330").sub_agent_models, { model: "luna", patterns: ["*luna*"] }];
    expect(sessionEvidence(events, overlapping).cost).toEqual({ credits: 3.180764, model_credits: 0.652539, tokens: [12, 56302, 19159, 506, null] });
  });

  it("replaces dynamically bound sub-agent declarations in sessionEvidence only when backed by protected proxy subagent_selection records", () => {
    const baseEvents = fixtureSession("39508154330");
    const dynamicDeclaration = [{ name: "haiku-whoami", model: "router/economy" }];
    // Without protected proxy subagent_selection evidence, the sub-agent's claude-haiku-4.5 call
    // appears as a deviated primary request.
    expect(sessionEvidence(baseEvents, dynamicDeclaration).actualPair).toBe("github-copilot/claude-haiku-4.5@none");

    // An uncorroborated agent/model-resolution.json record or agent-writable firewall-audit-logs
    // record must not alter history-push attribution.
    const untrustedResolution = {
      type: "model.resolution",
      data: { engine: "copilot", role: "haiku-whoami", configured_model: "router/economy", resolved_model: "claude-haiku-4.5", provider: "copilot", status: "resolved", cause: null, selection_source: "router" },
      provenance: { component: "model_resolution", phase: "agent", path: "agent/model-resolution.json", index: 0 },
    };
    const untrustedFirewallSelection = {
      type: "firewall.model_routing",
      data: { stage: "subagent_selection", role: "haiku-whoami", provider: "copilot", wireModel: "claude-haiku-4.5", effort: "medium", selectionSource: "router" },
      provenance: { component: "firewall", phase: "agent", path: "sandbox/firewall-audit-logs/api-proxy-logs/model-routing.jsonl", index: 99 },
    };
    expect(sessionEvidence([...baseEvents, untrustedResolution, untrustedFirewallSelection], dynamicDeclaration).actualPair).toBe("github-copilot/claude-haiku-4.5@none");

    // A protected proxy-written subagent_selection replaces the compile-time pattern so the
    // distinct-model sub-agent traffic attributes cleanly without reporting an actualPair deviation.
    const protectedFirewallSelection = {
      type: "firewall.model_routing",
      data: { stage: "subagent_selection", role: "haiku-whoami", provider: "copilot", wireModel: "claude-haiku-4.5", effort: "medium", selectionSource: "router" },
      provenance: { component: "firewall", phase: "agent", path: "sandbox/firewall/logs/api-proxy-logs/model-routing.jsonl", index: 99 },
    };
    expect(sessionEvidence([...baseEvents, protectedFirewallSelection], dynamicDeclaration).actualPair).toBeUndefined();
    const missingProvider = baseEvents.map(event =>
      event.type === "firewall.model_routing" && event.data.stage === "request" && event.data.requestedModel === "claude-haiku-4.5" ? { ...event, data: { ...event.data, provider: undefined } } : event
    );
    expect(sessionEvidence([...missingProvider, protectedFirewallSelection], dynamicDeclaration).actualPair).toBeUndefined();
    const incomplete = {
      type: "session.collection_warning",
      data: { path: protectedFirewallSelection.provenance.path, code: "invalid_jsonl" },
      provenance: { component: "collector", phase: "conclusion" },
    };
    expect(sessionEvidence([...baseEvents, protectedFirewallSelection, incomplete], dynamicDeclaration).actualPair).toBe("github-copilot/claude-haiku-4.5@none");

    // Provider mismatch does not excuse a request made on a different provider.
    const wrongProviderSelection = {
      ...protectedFirewallSelection,
      data: { ...protectedFirewallSelection.data, provider: "anthropic" },
    };
    expect(sessionEvidence([...baseEvents, wrongProviderSelection], dynamicDeclaration).actualPair).toBe("github-copilot/claude-haiku-4.5@none");
  });

  it("derives run 39147795806's pair and cost, counting only new input where its records' input includes the cache", () => {
    // Its later requests log input that includes the cache read, such as 23,799 with 23,194 cached.
    expect(sessionEvidence(fixtureSession("39147795806"))).toEqual({
      observation: { outcome: "success" },
      pair: "github-copilot/gpt-5.6-luna@max",
      cost: { credits: 0.713574, model_credits: 0.713574, tokens: [24093, 70857, 0, 750, null] },
    });
    expect(sessionEvidence(fixtureSession("39147795806", { includeCache: false })).cost.tokens).toEqual([94950, 70857, 0, 750, null]);
  });

  it("counts input without cache as AWF's meter does, using record.provider for Anthropic and OpenAI and the heuristic for Copilot", () => {
    const firewall = (type, data) => ({ type, data, provenance: { component: "firewall", phase: "agent" } });
    const tokensFor = (provider, ...usages) =>
      sessionEvidence([
        firewall("firewall.model_routing", { stage: "selection", selectedProvider: provider || "copilot", wireModel: "model-a", selectedEffort: "high" }),
        ...usages.flatMap((usage, index) => [
          firewall("firewall.model_routing", { stage: "request", requestId: `r${index}`, routed: "as_selected", requestedModel: "model-a" }),
          firewall("firewall.token_usage", { requestId: `r${index}`, ...(provider !== undefined ? { provider } : {}), aic: 1, usage }),
        ]),
      ]).cost.tokens;
    const uncached = { inputTokens: 23197, cacheReadInputTokens: 0, cacheCreationInputTokens: 0, outputTokens: 400 };
    // Input that covers the cache can include it; input smaller than the cache cannot.
    const covering = { inputTokens: 23799, cacheReadInputTokens: 23194, cacheCreationInputTokens: 0, outputTokens: 45 };
    const smaller = { inputTokens: 382, cacheReadInputTokens: 19712, cacheCreationInputTokens: 0, outputTokens: 69 };
    const coldAnthropic = { inputTokens: 20000, cacheReadInputTokens: 0, cacheCreationInputTokens: 15000, outputTokens: 300 };

    // Copilot (and other/missing providers) keep the input >= cached heuristic unless the flag is set.
    expect(tokensFor("copilot", uncached, covering, smaller)).toEqual([24184, 42906, 0, 514, null]);
    expect(tokensFor("copilot", { ...covering, inputTokensIncludeCache: false })).toEqual([23799, 23194, 0, 45, null]);
    expect(tokensFor("copilot", { ...smaller, inputTokensIncludeCache: true })).toEqual([0, 19712, 0, 69, null]);
    expect(tokensFor("gemini", covering, smaller)).toEqual([987, 42906, 0, 114, null]);
    expect(tokensFor(undefined, covering, smaller)).toEqual([987, 42906, 0, 114, null]);

    // Anthropic input tokens are additive even when input >= cacheWrite, unless AWF explicitly sets the flag.
    expect(tokensFor("anthropic", coldAnthropic)).toEqual([20000, 0, 15000, 300, null]);
    expect(tokensFor("anthropic", { ...coldAnthropic, inputTokensIncludeCache: true })).toEqual([5000, 0, 15000, 300, null]);

    // OpenAI input tokens include cached tokens (clamped at 0 when smaller), unless AWF explicitly sets the flag.
    expect(tokensFor("openai", covering)).toEqual([605, 23194, 0, 45, null]);
    expect(tokensFor("openai", smaller)).toEqual([0, 19712, 0, 69, null]);
    expect(tokensFor("openai", { ...covering, inputTokensIncludeCache: false })).toEqual([23799, 23194, 0, 45, null]);
  });

  it("has no verdict for a run AWF did not route, preserves explicit skip reasons without a pair, and converts unpaired non-skip verdicts to unknown_evidence", () => {
    expect(sessionEvidence([]).observation).toBeNull();
    const verdictOnly = [{ type: "routing.observation", data: { outcome: "success" }, provenance: { component: "collector", phase: "conclusion" } }];
    expect(sessionEvidence(verdictOnly)).toMatchObject({ observation: { outcome: "skip", reason: "unknown_evidence" }, pair: null });

    const infraWithoutWireModel = [
      { type: "firewall.model_routing", data: { stage: "selection", selectedProvider: "copilot", selectedEffort: "high" }, provenance: { component: "firewall", phase: "agent" } },
      { type: "routing.observation", data: { outcome: "skip", reason: "infrastructure" }, provenance: { component: "collector", phase: "conclusion" } },
    ];
    expect(sessionEvidence(infraWithoutWireModel)).toMatchObject({ observation: { outcome: "skip", reason: "infrastructure" }, pair: null });
  });

  it("names a provider it does not rename exactly as AWF wrote it, even one that matches an object property", () => {
    const selection = provider => [{ type: "firewall.model_routing", data: { stage: "selection", selectedProvider: provider, wireModel: "model-a", selectedEffort: "high" }, provenance: { component: "firewall", phase: "agent" } }];
    expect(sessionEvidence(selection("copilot")).pair).toBe("github-copilot/model-a@high");
    expect(sessionEvidence(selection("constructor")).pair).toBe("constructor/model-a@high");
  });

  it("takes the verdict only from the conclusion job's collector", () => {
    const routed = [
      { type: "firewall.model_routing", data: { stage: "selection", selectedProvider: "copilot", wireModel: "model-a", selectedEffort: "high" }, provenance: { component: "firewall", phase: "agent" } },
      { type: "routing.observation", data: { outcome: "failure" }, provenance: { component: "collector", phase: "conclusion" } },
    ];
    expect(sessionEvidence(routed).observation).toEqual({ outcome: "failure" });
    // A verdict from any other source cannot replace it or stand in for a missing one.
    const forged = { type: "routing.observation", data: { outcome: "success" }, provenance: { component: "engine", phase: "agent" } };
    expect(sessionEvidence([...routed, forged]).observation).toEqual({ outcome: "failure" });
    expect(sessionEvidence([routed[0], forged]).observation).toBeNull();
  });

  it("treats a request without a price or a count as an unknown cost, not a free one", () => {
    const firewall = (type, data) => ({ type, data, provenance: { component: "firewall", phase: "agent" } });
    const events = [
      firewall("firewall.model_routing", { stage: "selection", selectedProvider: "anthropic", wireModel: "model-b", selectedEffort: null }),
      firewall("firewall.model_routing", { stage: "request", requestId: "r1", routed: "as_selected", requestedModel: "model-b" }),
      firewall("firewall.token_usage", { requestId: "r1", provider: "anthropic", usage: { inputTokens: 1, outputTokens: 2 } }),
    ];
    expect(sessionEvidence(events)).toEqual({ observation: null, pair: "anthropic/model-b@none", cost: { credits: null, model_credits: null, tokens: null } });
  });

  it("emits null model_credits when an unpriced sub-agent makes total credits null, while preserving main tokens", () => {
    const firewall = (type, data) => ({ type, data, provenance: { component: "firewall", phase: "agent" } });
    const events = [
      firewall("firewall.model_routing", { stage: "selection", selectedProvider: "copilot", wireModel: "model-a", selectedEffort: "high" }),
      firewall("firewall.model_routing", { stage: "request", requestId: "r-main", routed: "as_selected", requestedModel: "model-a" }),
      firewall("firewall.model_routing", { stage: "request", requestId: "r-sub", routed: "deviated", requestedModel: "sub-model" }),
      firewall("firewall.token_usage", { requestId: "r-main", provider: "copilot", aic: 30, usage: { inputTokens: 1000, cacheReadInputTokens: 400, cacheCreationInputTokens: 0, outputTokens: 200 } }),
      firewall("firewall.token_usage", { requestId: "r-sub", provider: "copilot", usage: { inputTokens: 500, cacheReadInputTokens: 0, cacheCreationInputTokens: 0, outputTokens: 100 } }),
    ];
    expect(sessionEvidence(events, [{ model: "sub-model" }]).cost).toEqual({
      credits: null,
      model_credits: null,
      tokens: [600, 400, 0, 200, null],
    });
  });

  it("does not publish partial selected-pair costs when a completed request has no token usage", () => {
    const firewall = (type, data) => ({ type, data, provenance: { component: "firewall", phase: "agent" } });
    const selected = { stage: "request", routed: "as_selected", provider: "copilot", requestedModel: "model-a" };
    const events = [
      firewall("firewall.model_routing", { ...selected, requestId: "r-priced", outcome: "completed", status: 200 }),
      firewall("firewall.token_usage", { requestId: "r-priced", provider: "copilot", model: "model-a", aic: 1, usage: { inputTokens: 100, cacheReadInputTokens: 0, cacheCreationInputTokens: 0, outputTokens: 20 } }),
    ];
    const evidenceWithRoute = data => sessionEvidence([...events, firewall("firewall.model_routing", { ...selected, requestId: "r-unpriced", ...data })], [{ model: "model-a" }]).cost;
    expect(evidenceWithRoute({ outcome: "completed", status: 200 })).toEqual({ credits: null, model_credits: null, tokens: null });
    expect(evidenceWithRoute({ outcome: "completed" })).toEqual({ credits: null, model_credits: null, tokens: null });
    expect(evidenceWithRoute({ outcome: "failed", status: 400 })).toEqual({ credits: 1, model_credits: 1, tokens: [100, 0, 0, 20, null] });
    expect(evidenceWithRoute({ outcome: "completed", routed: "deviated", requestedModel: "sub-model" })).toEqual({ credits: null, model_credits: null, tokens: [100, 0, 0, 20, null] });
  });

  it("keeps total spend but not selected-pair costs when a priced request has ambiguous or fallback routing, while accepting echoed model-name formatting", () => {
    const firewall = (type, data) => ({ type, data, provenance: { component: "firewall", phase: "agent" } });
    const selected = { stage: "request", routed: "as_selected", provider: "anthropic", requestedModel: "claude-haiku-5.5" };
    const route = (requestId, data = {}) => firewall("firewall.model_routing", { ...selected, requestId, ...data });
    const usage = (requestId, data = {}) =>
      firewall("firewall.token_usage", { requestId, provider: "anthropic", model: "claude-haiku-5-5", aic: 1, usage: { inputTokens: 100, cacheReadInputTokens: 0, cacheCreationInputTokens: 0, outputTokens: 20 }, ...data });
    const events = [route("clean"), usage("clean"), usage("uncertain")];
    const cost = (...routes) => sessionEvidence([...events, ...routes]).cost;
    const unknownSelected = { credits: 2, model_credits: null, tokens: null };
    expect(cost(route("uncertain"))).toEqual({ credits: 2, model_credits: 2, tokens: [200, 0, 0, 40, null] });
    expect(cost()).toEqual(unknownSelected);
    expect(sessionEvidence([route("clean"), usage("clean"), usage(undefined, { modelFallback: {} })]).cost).toEqual(unknownSelected);
    expect(cost(route("uncertain"), route("uncertain", { requestedEffort: "low" }))).toEqual(unknownSelected);
    expect(cost(route("uncertain", { model_fallback: { model: "claude-haiku-4.5" } }))).toEqual(unknownSelected);
    expect(cost(route("uncertain", { modelFallback: { model: "claude-haiku-4.5" } }))).toEqual(unknownSelected);
    expect(sessionEvidence([route("clean"), usage("clean", { modelFallback: { model: "claude-haiku-4.5" } })]).cost).toEqual({ credits: 1, model_credits: null, tokens: null });
    expect(sessionEvidence([route("clean"), usage("clean", { provider: "openai" })]).cost).toEqual({ credits: 1, model_credits: null, tokens: null });
  });
});

describe("push_routing_history configuration", () => {
  it("records only first attempts whose definition comes from the default branch", () => {
    const ref = branch => `octo/demo/.github/workflows/triage.lock.yml@${branch}`;
    expect(ineligibility({ attempt: 1, workflowRef: ref("refs/heads/main"), defaultBranch: "main" })).toBe("");
    expect(ineligibility({ attempt: 2, workflowRef: ref("refs/heads/main"), defaultBranch: "main" })).toMatch(/re-run/);
    expect(ineligibility({ attempt: 1, workflowRef: ref("refs/pull/7/merge"), defaultBranch: "main" })).toMatch(/refs\/pull\/7\/merge/);
    expect(ineligibility({ attempt: 1, workflowRef: ref("refs/heads/feature"), defaultBranch: "main" })).toMatch(/not the default branch/);
    expect(ineligibility({ attempt: 1, workflowRef: ref("refs/heads/main"), defaultBranch: "main", eventName: "pull_request" })).toMatch(/not eligible/);
    expect(ineligibility({ attempt: 1, workflowRef: ref("refs/heads/main"), defaultBranch: "main", eventName: "pull_request_target" })).toBe("");
  });

  it("builds the scope from the compiled engine, goal and level, sharing records unless the level is chosen at run time", () => {
    const env = { GH_AW_ROUTING_WORKFLOW: "triage", GH_AW_ROUTING_GENERATION: GENERATION, GH_AW_ROUTING_ENGINE: "claude", GH_AW_ROUTING_GOAL: "cost" };
    expect(readConfig(env)).toMatchObject({ scope: "claude/cost/shared", branch: "memory/adaptive-routing/triage" });
    expect(readConfig({ ...env, GH_AW_ROUTING_LEVEL: "robust" }).scope).toBe("claude/cost/robust");
    expect(readConfig({ ...env, GH_AW_ROUTING_LEVEL: "auto" }).scope).toBe("claude/cost/shared");
    expect(readConfig({ ...env, GH_AW_ROUTING_EXPLORE_ALLOWED: "true", GH_AW_ROUTING_EXPLORE_REASON: "clear" })).toMatchObject({
      prepare: { explore_allowed: true },
      exploreReason: "clear",
    });
    expect(() => readConfig({ ...env, GH_AW_ROUTING_WORKFLOW: "../main" })).toThrow(/workflow ID/);
  });
});

describe("push_routing_history saves", () => {
  it.each([
    ["success", { quality: "NO" }, "Routing judge: quality NO (counted as a failure)."],
    ["failure", { environment: "YES", errors: ["invocation_cap_exceeded", "transport_wedge"] }, "Routing grade: environment YES (invocation_cap_exceeded, transport_wedge)."],
    ["skip", {}, null],
  ])("keeps only the trusted judge evidence matching a %s verdict", async (outcome, expected, summary) => {
    const remote = bareRemote();
    const session = sessionFile("judged", outcome, { number: 1 });
    const result = (id, answer, values, component = "eval", phase = "evals") => ({ type: "eval.result", data: { id, answer, runId: "9001", observations: values }, provenance: { component, phase } });
    const failureObservations = { ...observations, prereq: "YES" };
    const execution = (categories, phase) => ({ type: "agent.execution", data: { categories, errorTypes: [], errorCodes: [] }, provenance: { component: "execution", phase } });
    const events = [
      result("routing_quality", "YES", failureObservations),
      result("routing_quality", "NO", { ...observations, details: "PRIVATE TRACE" }),
      result("routing_quality", "YES", failureObservations, "agent"),
      result("routing_environment", "YES", failureObservations),
      result("routing_environment", "NO", observations, "eval", "agent"),
      result("routing_environment", "invalid"),
      result("progress", "NO", observations),
      execution(["invocation_cap_exceeded", "transport_wedge", "UNTRUSTED DIAGNOSTIC"], "agent"),
      execution(["model_policy_violation"], "evals"),
    ];
    fs.appendFileSync(session, events.map(event => JSON.stringify(event)).join("\n") + "\n");
    await save(remote, 1, outcome, { session });
    const [line] = remoteRuns(remote);
    const { quality, environment, errors } = line;
    expect({ ...(quality ? { quality } : {}), ...(environment ? { environment } : {}), ...(errors ? { errors } : {}) }).toEqual(expected);
    if (outcome === "success") {
      const scope = remoteState(remote).scopes["copilot/cost/shared"];
      expect(line).toMatchObject({ counted: true, note: null });
      expect(scope.pairs[PAIR].history.at(-1)[2]).toBe(false);
      expect(scope.pairs[PAIR].summary.last_ok).toBe(false);
      expect(scope.seq).toBe(1);
    } else if (outcome === "failure") {
      const state = remoteState(remote);
      expect(line).toMatchObject({ counted: false, note: "environment_failure", environment: "YES", errors: ["invocation_cap_exceeded", "transport_wedge"] });
      expect(state.scopes["copilot/cost/shared"]).toBeUndefined();
    }
    const rendered = global.core.summary.addRaw.mock.calls.at(-1)[0];
    if (summary) {
      expect(rendered).toContain(summary);
      expect(line.observations).toEqual(outcome === "success" ? observations : failureObservations);
      for (const [name, answer] of Object.entries(line.observations)) expect(rendered.split(`${name}: ${answer}`)).toHaveLength(2);
      expect(rendered).not.toContain("PRIVATE TRACE");
      expect(remoteFile(remote, "state.json")).not.toContain("observations");
    } else {
      expect(line).not.toHaveProperty("observations");
      expect(rendered).not.toContain("Routing judge:");
      expect(rendered).not.toContain("Observations");
    }
    if (outcome === "failure") expect(rendered).toContain("not counted (environment_failure)");
  });

  it.each([
    [8, { limitAnswer: "YES" }, "credits"],
    [7.99, { limitAnswer: "YES" }, "other"],
    [9, { limitAnswer: "UNAVAILABLE" }, null],
    [9, { recordedLimit: "other" }, "other"],
    [1, { recordedLimit: "credits" }, "credits"],
    [9, { limitAnswer: "YES", runId: "9002" }, null],
  ])("saves the limit for %s credits and %j", async (aic, fields, limit) => {
    const remote = bareRemote();
    const session = sessionFile("failure", "failure", { number: 1, generation: GENERATION });
    const events = fs.readFileSync(session, "utf8").trim().split("\n").map(JSON.parse);
    events.find(event => event.type === "firewall.token_usage").data.aic = aic;
    Object.assign(events.at(-1).data, { runId: "9001", ...fields });
    events.push({ type: "model.config", data: { maxAiCredits: 10 }, provenance: { component: "workflow", phase: "activation" } });
    fs.writeFileSync(session, events.map(event => JSON.stringify(event)).join("\n") + "\n");
    await save(remote, 1, "failure", { session });
    expect(remoteRuns(remote)[0]).toMatchObject({ counted: true, limit });
    expect(remoteState(remote).scopes["copilot/cost/shared"].last_failure).toMatchObject({ pair: PAIR, limit, repeated: false });
    expect(global.core.summary.addRaw).toHaveBeenCalledWith(expect.stringContaining(`Last failure: \`${PAIR}\`, limit: ${limit ?? "none"}, repeated: no`));
  });

  it("does not borrow observations from another run, attempt or superseded answer", () => {
    const run = { id: "9001", attempt: 1 };
    const result = { type: "eval.result", data: { id: "routing_environment", answer: "YES", runId: run.id, observations }, provenance: { component: "eval", phase: "evals" } };
    const evidence = (...events) => extractSessionEvidence([{ type: "routing.observation", data: { outcome: "failure" }, provenance: { component: "collector", phase: "conclusion" } }, ...events], { run, warn: global.core.warning });
    expect(evidence(result).observations).toEqual(observations);
    const otherAttempt = { type: "workflow.info", data: { runId: run.id, runAttempt: 2 }, provenance: { component: "workflow", phase: "activation" } };
    const legacy = { ...result, data: { ...result.data, observations: undefined } };
    for (const saved of [evidence({ ...result, data: { ...result.data, runId: "9002" } }), evidence(otherAttempt, result), evidence(result, otherAttempt), evidence(result, legacy)]) {
      expect(saved).not.toHaveProperty("observations");
      expect(saved).toMatchObject({ environment: "YES", observation: { outcome: "failure" } });
    }
  });

  it("creates the branch on the first write and records the run", async () => {
    const remote = bareRemote();
    await save(remote, 1, "success");
    expect(global.core.setFailed).not.toHaveBeenCalled();
    expect(remoteRuns(remote)).toEqual([expect.objectContaining({ run: "9001", number: 1, attempt: 1, mode: "live", role: "ordinary", pair: PAIR, outcome: "success", credits: 2, counted: true, note: null })]);
    const state = remoteState(remote);
    expect(state).toMatchObject({ v: 3, workflow: "triage", generation: { hash: GENERATION, since_run: 1 }, last_run: 1 });
    expect(state.scopes["copilot/cost/shared"].seq).toBe(1);
    expect(state.scopes["copilot/cost/shared"].pairs[PAIR].history).toEqual([[1, expect.any(String), true, 2, 2, [100, 900, 0, 50, null]]]);
    // The branch starts from its own root commit, not from the repository's history.
    expect(bareGit(remote, "rev-list", "--count", BRANCH)).toBe("2");
  });

  it("sets reconciled_through = runNumber on first write with 0 listWorkflowRuns and 0 getContent calls, even on an established workflow", async () => {
    const remote = bareRemote();
    const runs = Array.from({ length: 5000 }, (_, i) => paginationRun(5000 - i, { conclusion: i === 1 ? "failure" : "success", head_sha: "rev-1" }));
    const github = fakeGitHub(remote, { runs });
    await save(remote, 5000, "success", { github });
    expect(github.calls.lists).toEqual([]);
    expect(github.calls.contents).toEqual([]);
    expect(github.calls.jobs).toEqual([]);
    expect(remoteState(remote)).toMatchObject({ last_run: 5000, reconciled_through: 5000, unresolved_runs: [], unexplained: 0 });
    expect(remoteState(remote)).not.toHaveProperty("first_write_run");
  });

  it("short-circuits sequential runs (runNumber <= floor + 1, empty unresolved_runs) with 0 listWorkflowRuns calls", async () => {
    const remote = bareRemote();
    await save(remote, 50, "success");
    const github = fakeGitHub(remote, {
      listWorkflowRuns: async () => {
        throw new Error("should not list on sequential run");
      },
    });
    await save(remote, 51, "success", { github });
    expect(github.calls.lists).toEqual([]);
    expect(github.calls.jobs).toEqual([]);
    expect(remoteState(remote)).toMatchObject({ last_run: 51, reconciled_through: 51, unresolved_runs: [], unexplained: 0 });
  });

  it("resumes established reconciliation after a listing outage during a workflow edit", async () => {
    const remote = bareRemote();
    await save(remote, 1, "success");
    const generation = `${"c".repeat(64)}:${"d".repeat(64)}`;
    await save(remote, 3, "success", {
      generation,
      github: fakeGitHub(remote, {
        listWorkflowRuns: async () => {
          throw new Error("Actions unavailable");
        },
      }),
    });
    const runs = [paginationRun(3), paginationRun(2, { event: "pull_request_target", head_branch: "feature", conclusion: "failure" }), paginationRun(1)];
    const jobs = [
      { name: "agent", started_at: runCreatedAt(2), conclusion: "success" },
      { name: "push_routing_history", conclusion: "failure" },
    ];
    const github = fakeGitHub(remote, { runs, jobs: { 9002: jobs } });
    await save(remote, 4, "success", { github, generation });
    expect(github.calls.lists).toHaveLength(1);
    expect(remoteState(remote)).toMatchObject({ reconciled_through: 4, unexplained: 1 });
    expect(
      remoteRuns(remote)
        .filter(row => row.note === "unsaved")
        .map(row => row.number)
    ).toEqual([2]);
  });

  it("lands two saves that read the same state, re-applying the later one to the newer file", async () => {
    const remote = bareRemote();
    vi.useFakeTimers({ toFake: ["Date"] });
    vi.setSystemTime(new Date("2026-11-24T09:00:00Z"));
    for (let number = 31; number <= 40; number++) await save(remote, number, number === 35 ? "failure" : "success");
    const before = remoteFile(remote, "runs.jsonl");
    vi.setSystemTime(new Date("2026-11-24T10:00:00Z"));
    const later = async () => vi.setSystemTime(new Date("2026-11-24T10:00:05Z"));
    await Promise.all([save(remote, 41, "success", { sleepFn: later }), save(remote, 42, "failure", { sleepFn: later })]);

    expect(global.core.setFailed).not.toHaveBeenCalled();
    const history = remoteState(remote).scopes["copilot/cost/shared"].pairs[PAIR].history;
    expect(history).toHaveLength(12);
    expect(history.filter(entry => entry[2])).toHaveLength(10);
    const runs = remoteRuns(remote);
    expect(runs.map(line => line.number)).toEqual([31, 32, 33, 34, 35, 36, 37, 38, 39, 40, 41, 42]);
    // Earlier lines never change, and each line's time is the attempt that committed it.
    expect(remoteFile(remote, "runs.jsonl").startsWith(before)).toBe(true);
    expect(runs.slice(-2).map(line => line.at)).toEqual(["2026-11-24T10:00:00Z", "2026-11-24T10:00:05Z"]);
  });

  it("does not count a run twice when its save landed but the acknowledgment was lost", async () => {
    const remote = bareRemote();
    await save(remote, 1, "success");
    const push = signedPush(remote, { lose: 1 });
    await save(remote, 2, "success", { push });
    expect(push.pushes).toHaveLength(1);
    expect(global.core.setFailed).not.toHaveBeenCalled();
    expect(remoteRuns(remote).map(line => line.number)).toEqual([1, 2]);
    expect(remoteState(remote).scopes["copilot/cost/shared"].seq).toBe(2);
  });

  it("resolves a race to create the branch", async () => {
    const remote = bareRemote();
    await Promise.all([save(remote, 1, "success"), save(remote, 2, "failure")]);
    expect(global.core.setFailed).not.toHaveBeenCalled();
    expect(
      remoteRuns(remote)
        .map(line => line.number)
        .sort()
    ).toEqual([1, 2]);
    expect(remoteState(remote).scopes["copilot/cost/shared"].seq).toBe(2);
  });

  it("fails the job with a summary when every attempt finds the branch moved", async () => {
    const remote = bareRemote();
    await save(remote, 1, "success");
    await save(remote, 2, "success", { push: signedPush(remote, { fail: true }) });
    expect(global.core.setFailed).toHaveBeenCalledWith(expect.stringMatching(/Failed to push changes after 11 attempts/));
    expect(remoteRuns(remote).map(line => line.number)).toEqual([1]);
  });

  it("records a failed run, a skipped verdict and a run without a verdict, counting only the failure", async () => {
    const remote = bareRemote();
    await save(remote, 1, "failure");
    await save(remote, 2, "skip");
    await save(remote, 3, null);
    expect(remoteRuns(remote).map(({ number, outcome, counted, note }) => ({ number, outcome, counted, note }))).toEqual([
      { number: 1, outcome: "failure", counted: true, note: null },
      { number: 2, outcome: "skip", counted: false, note: "infrastructure" },
      { number: 3, outcome: null, counted: false, note: "no_agent" },
    ]);
    expect(remoteState(remote)).toMatchObject({ last_run: 3 });
    expect(remoteState(remote).scopes["copilot/cost/shared"].seq).toBe(1);
  });

  it("fails without a usage artifact, so a later save charges the run", async () => {
    const remote = bareRemote();
    await expect(save(remote, 1, "success", { session: path.join(root, "missing.jsonl") })).rejects.toThrow(/usage artifact/);
    expect(remoteHead(remote)).toBe("");
  });

  it("skips re-runs and definitions outside the default branch without writing", async () => {
    const remote = bareRemote();
    await save(remote, 1, "success", { attempt: "2" });
    await save(remote, 2, "success", { ref: "refs/pull/3/merge" });
    expect(remoteHead(remote)).toBe("");
  });

  it("charges completed runs whose save never landed, after the fences, looking up only what it must", async () => {
    const remote = bareRemote();
    await save(remote, 50, "success");
    const run = (number, conclusion, extra = {}) => ({ id: 9000 + number, run_number: number, status: "completed", conclusion, head_branch: "main", event: "schedule", run_attempt: 1, ...extra });
    const github = fakeGitHub(remote, {
      runs: [
        run(55, "success", { run_attempt: 2 }),
        run(54, "failure", { event: "pull_request" }),
        run(53, null, { status: "in_progress" }),
        run(52, "failure"),
        run(51, "cancelled"),
        run(50, "success"),
        run(49, "failure"),
        run(48, "skipped"),
      ],
      attempts: { 9055: { conclusion: "failure" } },
      jobs: {
        9055: [
          { name: "agent", conclusion: "failure", started_at: "2026-11-24T09:00:00Z" },
          { name: "push_routing_history", conclusion: "failure", started_at: "2026-11-24T09:10:00Z" },
        ],
        9052: [
          { name: "agent", conclusion: "skipped", started_at: null },
          { name: "push_routing_history", conclusion: "skipped", started_at: null },
        ],
        9051: [
          { name: "agent", conclusion: "cancelled", started_at: "2026-11-24T09:00:00Z" },
          { name: "push_routing_history", conclusion: "failure", started_at: "2026-11-24T09:10:00Z" },
        ],
      },
    });
    await save(remote, 56, "success", { github });

    expect(remoteRuns(remote).map(({ number, note, counted }) => ({ number, note, counted }))).toEqual([
      { number: 50, note: null, counted: true },
      { number: 51, note: "unsaved", counted: false },
      { number: 52, note: "no_agent", counted: false },
      { number: 55, note: "unsaved", counted: false },
      { number: 56, note: null, counted: true },
    ]);
    expect(remoteState(remote).unexplained).toBe(2);
    // A re-run is judged by its first attempt; runs before the generation, successes and pull requests are not looked up.
    expect(github.calls.attempts).toEqual([9055]);
    expect(github.calls.jobs.sort()).toEqual([9051, 9052, 9055]);
  });

  it("does not look up runs from before the workflow opted in", async () => {
    const remote = bareRemote();
    const github = fakeGitHub(remote, { runs: [{ id: 9004, run_number: 4, status: "completed", conclusion: "failure", head_branch: "main", event: "schedule", run_attempt: 1 }] });
    await save(remote, 5, "success", { github });
    expect(github.calls.jobs).toEqual([]);
    expect(remoteRuns(remote).map(line => line.number)).toEqual([5]);
  });

  it("does not charge failed or cancelled runs compiled without the history job, such as dry runs", async () => {
    const remote = bareRemote();
    await save(remote, 50, "success");
    const run = (number, conclusion = "failure") => ({ id: 9000 + number, run_number: number, status: "completed", conclusion, head_branch: "main", event: "schedule", run_attempt: 1 });
    const agent = { name: "agent", conclusion: "failure", started_at: "2026-11-24T09:00:00Z" };
    const github = fakeGitHub(remote, {
      runs: [run(52, "cancelled"), run(51, "failure")],
      // Run 51 ran while adaptive routing was off; run 52 came from a dry-run compilation, which omits push_routing_history.
      jobs: { 9051: [agent], 9052: [{ name: "agent", conclusion: "cancelled", started_at: "2026-11-24T09:00:00Z" }] },
    });
    await save(remote, 53, "success", { github });
    expect(remoteRuns(remote).map(line => line.number)).toEqual([50, 53]);
    expect(remoteState(remote).unexplained).toBe(0);
  });

  it("charges real cancelled runs whose agent started when push_routing_history ended cancelled or skipped", async () => {
    const remote = bareRemote();
    await save(remote, 50, "success");
    const run = (number, conclusion = "cancelled") => ({ id: 9000 + number, run_number: number, status: "completed", conclusion, head_branch: "main", event: "schedule", run_attempt: 1 });
    const agent = { name: "agent", conclusion: "cancelled", started_at: "2026-11-24T09:00:00Z" };
    const github = fakeGitHub(remote, {
      runs: [run(52), run(51)],
      jobs: {
        9051: [agent, { name: "push_routing_history", conclusion: "cancelled", started_at: "2026-11-24T09:10:00Z" }],
        9052: [agent, { name: "push_routing_history", conclusion: "skipped", started_at: null }],
      },
    });
    await save(remote, 53, "success", { github });
    expect(remoteRuns(remote).map(({ number, note, counted }) => ({ number, note, counted }))).toEqual([
      { number: 50, note: null, counted: true },
      { number: 51, note: "unsaved", counted: false },
      { number: 52, note: "unsaved", counted: false },
      { number: 53, note: null, counted: true },
    ]);
    expect(remoteState(remote).unexplained).toBe(2);
  });

  it("records zero-job startup failures as no_agent without charging unexplained, while ignoring pre-opt-in runs", async () => {
    const remote = bareRemote();
    const initialRuns = Array.from({ length: 50 }, (_, i) => paginationRun(50 - i, { conclusion: i === 1 ? "startup_failure" : "success" }));
    await save(remote, 50, "success", { github: fakeGitHub(remote, { runs: initialRuns }) });
    expect(remoteState(remote)).toMatchObject({ reconciled_through: 50, unexplained: 0 });
    expect(remoteRuns(remote).map(row => row.number)).toEqual([50]);
    const run = (number, conclusion = "failure") => ({ id: 9000 + number, run_number: number, status: "completed", conclusion, head_branch: "main", event: "schedule", run_attempt: 1 });
    const agent = { name: "agent", conclusion: "failure", started_at: "2026-11-24T09:00:00Z" };
    const runs = [run(53, "startup_failure"), run(52, "failure"), run(51, "failure")];
    const jobs = { 9051: [agent], 9052: [], 9053: [] };
    const github = fakeGitHub(remote, { runs, jobs });
    await save(remote, 54, "success", { github });

    expect(remoteRuns(remote).map(({ number, attempt, outcome, note, counted }) => ({ number, attempt, outcome, note, counted }))).toEqual([
      { number: 50, attempt: 1, outcome: "success", note: null, counted: true },
      { number: 52, attempt: 1, outcome: null, note: "no_agent", counted: false },
      { number: 53, attempt: 1, outcome: null, note: "no_agent", counted: false },
      { number: 54, attempt: 1, outcome: "success", note: null, counted: true },
    ]);
    expect(remoteState(remote).unexplained).toBe(0);

    // Once reconciled at #54, subsequent saves do not re-query any of #51..#53's jobs.
    const nextGitHub = fakeGitHub(remote, { runs, jobs });
    await save(remote, 55, "success", { github: nextGitHub });
    expect(nextGitHub.calls.jobs).toEqual([]);
  });

  it("charges a failed save from a pull_request_target run, and never a run whose history job succeeded", async () => {
    const remote = bareRemote();
    await save(remote, 50, "success");
    const run = (number, extra = {}) => ({ id: 9000 + number, run_number: number, status: "completed", conclusion: "failure", head_branch: "main", event: "schedule", run_attempt: 1, ...extra });
    const agent = { name: "agent", conclusion: "failure", started_at: "2026-11-24T09:00:00Z" };
    const writer = conclusion => ({ name: "push_routing_history", conclusion, started_at: "2026-11-24T09:10:00Z" });
    const github = fakeGitHub(remote, {
      runs: [
        // Listed under the pull request's branch, but run from the default branch's definition.
        run(53, { event: "pull_request_target", head_branch: "fix-typo" }),
        // A pull request into another branch, whose history job declined to record it.
        run(52, { event: "pull_request_target", head_branch: "release-notes" }),
        // Saved long ago, its line since trimmed from runs.jsonl.
        run(51),
      ],
      jobs: { 9053: [agent, writer("failure")], 9052: [agent, writer("success")], 9051: [agent, writer("success")] },
    });
    await save(remote, 54, "success", { github });
    expect(github.calls.lists).toHaveLength(1);
    expect(github.calls.lists[0]).not.toHaveProperty("branch");
    expect(github.calls.lists[0]).not.toHaveProperty("event");
    expect(remoteRuns(remote).map(({ number, note }) => ({ number, note }))).toEqual([
      { number: 50, note: null },
      { number: 53, note: "unsaved" },
      { number: 54, note: null },
    ]);
    expect(remoteState(remote).unexplained).toBe(1);
    expect(remoteState(remote).reconciled_through).toBe(54);
    expect(remoteState(remote).unresolved_runs).toEqual([]);
  });

  it("neither re-charges nor re-queries an evicted pull_request_target run past the 500-line retention window", async () => {
    const remote = bareRemote();
    const state = {
      ...emptyState("triage"),
      generation: { hash: GENERATION, since_run: 1 },
      last_run: 555,
      reconciled_through: 555,
      unresolved_runs: [],
      unexplained: 1,
    };
    // Simulate runs.jsonl after #50 aged out of the 500-line window (retaining #56..#555).
    const runs = Array.from({ length: 500 }, (_, i) => ({
      run: String(9056 + i),
      number: 56 + i,
      attempt: 1,
      at: "2026-11-24T09:00:00Z",
      generation: GENERATION,
      scope: "copilot/cost/shared",
      mode: "observe",
      role: "observe",
      pair: PAIR,
      outcome: "success",
      credits: 2,
      counted: true,
      note: null,
    }));
    seedHistory(remote, state, runs);
    const agent = { name: "agent", conclusion: "failure", started_at: "2026-11-24T08:00:00Z" };
    const writer = conclusion => ({ name: "push_routing_history", conclusion, started_at: "2026-11-24T08:10:00Z" });
    const github = fakeGitHub(remote, {
      runs: [
        // Both older pull_request_target runs remain on the 100-run pull_request_target page.
        { id: 9050, run_number: 50, status: "completed", conclusion: "failure", head_branch: "pr-50", event: "pull_request_target", run_attempt: 1 },
        { id: 9049, run_number: 49, status: "completed", conclusion: "failure", head_branch: "pr-49", event: "pull_request_target", run_attempt: 1 },
        { id: 9555, run_number: 555, status: "completed", conclusion: "success", head_branch: "main", event: "schedule", run_attempt: 1 },
      ],
      jobs: { 9050: [agent, writer("failure")], 9049: [agent, writer("success")] },
    });

    await save(remote, 556, "success", { github });
    expect(github.calls.jobs).toEqual([]);
    expect(remoteState(remote).unexplained).toBe(0);
    expect(remoteState(remote).reconciled_through).toBe(556);
    expect(remoteRuns(remote).filter(line => line.number === 50)).toEqual([]);
    expect(remoteRuns(remote).at(-1)).toMatchObject({ number: 556, counted: true, note: null });
  });

  it("refreshes listRuns on a same-generation reapply conflict and charges a run that failed in between", async () => {
    const remote = bareRemote();
    await save(remote, 100, "success");
    const agent = { name: "agent", conclusion: "failure", started_at: "2026-11-24T09:00:00Z" };
    const writer = conclusion => ({ name: "push_routing_history", conclusion, started_at: "2026-11-24T09:10:00Z" });
    const run101 = { id: 9101, run_number: 101, status: "in_progress", conclusion: null, head_branch: "main", event: "schedule", run_attempt: 1 };
    const apiRuns = [run101, { id: 9100, run_number: 100, status: "completed", conclusion: "success", head_branch: "main", event: "schedule", run_attempt: 1 }];
    const github = fakeGitHub(remote, { runs: apiRuns, jobs: { 9101: [agent, writer("failure")] } });

    const basePush = signedPush(remote);
    let intercepted = false;
    const conflictingPush = async args => {
      if (!intercepted) {
        intercepted = true;
        // Another run (#103) saves first while #101 is still active, then #101 finishes and fails its save.
        await save(remote, 103, "success", {
          github: fakeGitHub(remote, {
            runs: [{ id: 9102, run_number: 102, status: "in_progress", conclusion: null, head_branch: "main", event: "schedule", run_attempt: 1 }, { ...run101 }],
          }),
        });
        run101.status = "completed";
        run101.conclusion = "failure";
      }
      return basePush(args);
    };

    const session = sessionFile("retry", "success", { number: 102 });
    const result = { type: "eval.result", data: { id: "routing_quality", answer: "YES", runId: "9102", observations }, provenance: { component: "eval", phase: "evals" } };
    fs.appendFileSync(session, `${JSON.stringify(result)}\n`);
    await save(remote, 102, "success", { github, push: conflictingPush, session });
    expect(github.calls.lists.length).toBe(2);
    expect(remoteRuns(remote).filter(line => line.observations)).toEqual([expect.objectContaining({ number: 102, quality: "YES", observations })]);
    expect(global.core.summary.addRaw.mock.calls.filter(([text]) => text.includes("progress: YES"))).toHaveLength(1);
    expect(remoteRuns(remote).map(({ number, note }) => ({ number, note }))).toEqual([
      { number: 100, note: null },
      { number: 103, note: null },
      { number: 101, note: "unsaved" },
      { number: 102, note: null },
    ]);
    expect(remoteState(remote)).toMatchObject({ unexplained: 1, last_run: 103, reconciled_through: 103, unresolved_runs: [] });
  });

  it("refreshes listRuns on a generation-change conflict and charges a failed save on the new generation within 2 listing calls", async () => {
    const remote = bareRemote();
    const NEW_GENERATION = `${"c".repeat(64)}:${"d".repeat(64)}`;
    await save(remote, 99, "success", { generation: GENERATION });
    const agent = { name: "agent", conclusion: "failure", started_at: "2026-11-24T09:00:00Z" };
    const writer = conclusion => ({ name: "push_routing_history", conclusion, started_at: "2026-11-24T09:10:00Z" });
    const apiRuns = [{ id: 9099, run_number: 99, status: "completed", conclusion: "success", head_branch: "main", event: "schedule", run_attempt: 1 }];
    const github = fakeGitHub(remote, { runs: apiRuns, jobs: { 9101: [agent, writer("failure")] } });

    const basePush = signedPush(remote);
    let intercepted = false;
    const conflictingPush = async args => {
      if (!intercepted) {
        intercepted = true;
        // Run #100 starts NEW_GENERATION first, and #101 fails its save before #102 retries.
        await save(remote, 100, "success", { generation: NEW_GENERATION });
        apiRuns.unshift({ id: 9101, run_number: 101, status: "completed", conclusion: "failure", head_branch: "main", event: "schedule", run_attempt: 1 });
        apiRuns.unshift({ id: 9100, run_number: 100, status: "completed", conclusion: "success", head_branch: "main", event: "schedule", run_attempt: 1 });
      }
      return basePush(args);
    };

    await save(remote, 102, "success", { generation: NEW_GENERATION, github, push: conflictingPush });
    expect(github.calls.lists.length).toBe(2);
    expect(remoteRuns(remote).map(({ number, note }) => ({ number, note }))).toEqual([
      { number: 99, note: null },
      { number: 100, note: null },
      { number: 101, note: "unsaved" },
      { number: 102, note: null },
    ]);
    expect(remoteState(remote)).toMatchObject({
      generation: { hash: NEW_GENERATION, since_run: 100 },
      unexplained: 1,
      reconciled_through: 102,
      unresolved_runs: [],
    });
  });

  it("enforces the 2-call listWorkflowRuns ceiling across reapply push-conflict retries", async () => {
    const remote = bareRemote();
    await save(remote, 100, "success");
    // 150 runs (#250..#100) force attempt 1 to spend both listing calls (page 1 + page 2).
    const runs = Array.from({ length: 151 }, (_, i) => paginationRun(250 - i));
    const github = fakeGitHub(remote, { runs });

    const basePush = signedPush(remote);
    let intercepted = false;
    const conflictingPush = async args => {
      if (!intercepted) {
        intercepted = true;
        // Another writer (#150) lands while #250 is pushing, leaving a gap (250 > 151).
        await save(remote, 150, "success", { github: fakeGitHub(remote, { runs: runs.filter(r => r.run_number <= 150) }) });
      }
      return basePush(args);
    };

    await save(remote, 250, "success", { github, push: conflictingPush });
    expect(github.calls.lists).toHaveLength(2);
    // Retry exhausted the 2-call budget: saved #250 cleanly without advancing reconciled_through past #150.
    expect(remoteState(remote)).toMatchObject({ last_run: 250, reconciled_through: 150, unresolved_runs: [] });
    expect(remoteRuns(remote).map(row => row.number)).toEqual([100, 150, 250]);
  });

  it("charges a failed save on the first run of a new generation rather than discarding it at since_run", async () => {
    const remote = bareRemote();
    const NEW_GENERATION = `${"c".repeat(64)}:${"d".repeat(64)}`;
    seedHistory(
      remote,
      {
        ...emptyState("triage"),
        generation: { hash: GENERATION, since_run: 1 },
        last_run: 99,
        reconciled_through: 99,
        unresolved_runs: [],
        unexplained: 2,
      },
      []
    );
    const agent = { name: "agent", conclusion: "failure", started_at: "2026-11-24T09:00:00Z" };
    const writer = conclusion => ({ name: "push_routing_history", conclusion, started_at: "2026-11-24T09:10:00Z" });
    const github = fakeGitHub(remote, {
      runs: [
        { id: 9100, run_number: 100, status: "completed", conclusion: "failure", head_branch: "main", event: "schedule", run_attempt: 1 },
        { id: 9099, run_number: 99, status: "completed", conclusion: "success", head_branch: "main", event: "schedule", run_attempt: 1 },
      ],
      jobs: { 9100: [agent, writer("failure")] },
    });

    await save(remote, 101, "success", { generation: NEW_GENERATION, github });
    expect(remoteRuns(remote).map(({ number, note }) => ({ number, note }))).toEqual([
      { number: 100, note: "unsaved" },
      { number: 101, note: null },
    ]);
    expect(remoteState(remote)).toMatchObject({
      generation: { hash: NEW_GENERATION, since_run: 101 },
      unexplained: 1,
      reconciled_through: 101,
      unresolved_runs: [],
    });
  });

  it("saves this run without advancing reconciled_through on a transient listRuns error or incomplete first page", async () => {
    const remote = bareRemote();
    await save(remote, 50, "success");

    // 1. Transient API failure: save #52 without advancing reconciled_through past 50.
    const failingGitHub = fakeGitHub(remote, {
      listWorkflowRuns: async () => {
        throw new Error("503 service unavailable");
      },
    });
    await save(remote, 52, "success", { github: failingGitHub });
    expect(global.core.warning).toHaveBeenCalledWith(expect.stringMatching(/503 service unavailable/));
    expect(remoteState(remote)).toMatchObject({ last_run: 52, reconciled_through: 50, unresolved_runs: [] });

    // 2. Truncated listing (total_count exceeds returned pages, leaving a gap #51..#60): save #160 without advancing reconciled_through.
    const fullPageRuns = Array.from({ length: 100 }, (_, i) => ({
      id: 9061 + i,
      run_number: 61 + i,
      status: "completed",
      conclusion: "success",
      head_branch: "main",
      event: "schedule",
      run_attempt: 1,
    }));
    const incompleteGitHub = fakeGitHub(remote, {
      listWorkflowRuns: async ({ page = 1 }) => {
        if (page === 1) return { data: { total_count: 160, workflow_runs: fullPageRuns } };
        return { data: { total_count: 160, workflow_runs: [] } };
      },
    });
    await save(remote, 160, "success", { github: incompleteGitHub });
    expect(incompleteGitHub.calls.lists.length).toBeLessThanOrEqual(2);
    expect(remoteState(remote)).toMatchObject({ last_run: 160, reconciled_through: 50, unresolved_runs: [] });
  });

  it("paginates across 2 unfiltered pages to recover reconciliation coverage instead of stalling", async () => {
    const remote = bareRemote();
    await save(remote, 100, "success");
    const agent = { name: "agent", conclusion: "failure", started_at: "2026-11-24T09:00:00Z" };
    const writer = conclusion => ({ name: "push_routing_history", conclusion, started_at: "2026-11-24T09:10:00Z" });
    // Complete newest-first history across 2 pages (#201 down to #100), with #200 failed and #199 an ineligible feature-branch PR.
    const runs = Array.from({ length: 102 }, (_, i) => {
      const number = 201 - i;
      return paginationRun(number, {
        conclusion: number === 200 ? "failure" : "success",
        ...(number === 199 ? { head_branch: "feature-pr", event: "pull_request" } : {}),
      });
    });
    const github = fakeGitHub(remote, { runs, jobs: { 9200: [agent, writer("failure")] } });

    await save(remote, 201, "success", { github });
    expect(github.calls.lists).toHaveLength(2);
    expect(remoteState(remote)).toMatchObject({ last_run: 201, reconciled_through: 201, unresolved_runs: [], unexplained: 1 });
    expect(remoteRuns(remote).map(({ number, note }) => ({ number, note }))).toEqual([
      { number: 100, note: null },
      { number: 200, note: "unsaved" },
      { number: 201, note: null },
    ]);
  });

  it.each([
    ["a reset with explicit coverage", { reconciled_through: 100, unresolved_runs: [] }],
    ["resetting an empty v3 branch", {}],
  ])("charges a missing save after %s before any v3 run has set the generation", async (_reset, coverage) => {
    const remote = bareRemote();
    seedHistory(remote, { ...emptyState("triage"), reset_after_run: 100, ...coverage }, []);
    const github = fakeGitHub(remote, {
      runs: [paginationRun(101, { conclusion: "failure" })],
      jobs: {
        9101: [
          { name: "agent", conclusion: "failure", started_at: "2026-11-24T09:00:00Z" },
          { name: "push_routing_history", conclusion: "failure", started_at: "2026-11-24T09:10:00Z" },
        ],
      },
    });

    await save(remote, 102, "success", { github });

    expect(remoteState(remote)).toMatchObject({ reconciled_through: 102, unresolved_runs: [], unexplained: 1 });
    expect(remoteRuns(remote)).toMatchObject([
      { number: 101, note: "unsaved" },
      { number: 102, note: null },
    ]);
  });

  it("tracks in-progress runs in unresolved_runs until they complete and reconciles them once finished", async () => {
    const remote = bareRemote();
    await save(remote, 50, "success");
    const agent = { name: "agent", conclusion: "failure", started_at: "2026-11-24T09:00:00Z" };
    const writer = conclusion => ({ name: "push_routing_history", conclusion, started_at: "2026-11-24T09:10:00Z" });
    const run51 = { id: 9051, run_number: 51, status: "in_progress", conclusion: null, head_branch: "main", event: "schedule", run_attempt: 1 };

    await save(remote, 52, "success", { github: fakeGitHub(remote, { runs: [run51] }) });
    expect(remoteState(remote)).toMatchObject({ last_run: 52, reconciled_through: 52, unresolved_runs: [51], unexplained: 0 });

    // Once #51 completes with a failed save, #53 charges #51 and clears unresolved_runs.
    run51.status = "completed";
    run51.conclusion = "failure";
    await save(remote, 53, "success", { github: fakeGitHub(remote, { runs: [run51], jobs: { 9051: [agent, writer("failure")] } }) });
    expect(remoteRuns(remote).map(({ number, note }) => ({ number, note }))).toEqual([
      { number: 50, note: null },
      { number: 52, note: null },
      { number: 51, note: "unsaved" },
      { number: 53, note: null },
    ]);
    expect(remoteState(remote)).toMatchObject({ last_run: 53, reconciled_through: 53, unresolved_runs: [], unexplained: 1 });
  });

  it("defers runs above reconciled_through on an incomplete scan so they cannot be double-charged after eviction", async () => {
    const remote = bareRemote();
    await save(remote, 50, "success");
    const agent = { name: "agent", conclusion: "failure", started_at: "2026-11-24T09:00:00Z" };
    const writer = conclusion => ({ name: "push_routing_history", conclusion, started_at: "2026-11-24T09:10:00Z" });
    const page1 = [
      { id: 9660, run_number: 660, status: "completed", conclusion: "failure", head_branch: "pr-660", event: "pull_request_target", run_attempt: 1, created_at: runCreatedAt(660) },
      ...Array.from({ length: 99 }, (_, i) => paginationRun(659 - i)),
    ];
    const github = fakeGitHub(remote, {
      jobs: { 9660: [agent, writer("failure")] },
      listWorkflowRuns: async ({ page = 1 }) => {
        if (page === 1) return { data: { total_count: 660, workflow_runs: page1 } };
        return { data: { total_count: 660, workflow_runs: [] } };
      },
    });

    await save(remote, 661, "success", { github });
    expect(github.calls.lists).toHaveLength(2);
    expect(github.calls.jobs).toEqual([]);
    expect(remoteState(remote)).toMatchObject({ last_run: 661, reconciled_through: 50, unexplained: 0 });
    expect(remoteRuns(remote).filter(line => line.number === 660)).toEqual([]);
  });

  it("fails closed in at most 2 listing calls when the gap from reconciled_through exceeds 200 runs", async () => {
    const remote = bareRemote();
    await save(remote, 1, "success");
    const runs = Array.from({ length: 300 }, (_, i) => paginationRun(300 - i, { conclusion: 300 - i === 299 ? "failure" : "success" }));
    const github = fakeGitHub(remote, { runs });

    await save(remote, 300, "success", { github });
    expect(github.calls.lists).toHaveLength(2);
    expect(github.calls.jobs).toEqual([]);
    expect(remoteState(remote)).toMatchObject({ last_run: 300, reconciled_through: 1, unresolved_runs: [], unexplained: 0 });
  });

  it("does not trust pull_request_target head_sha to suppress an unsaved failure straddling since_run", async () => {
    const remote = bareRemote();
    const NEW_GENERATION = `${"c".repeat(64)}:${"d".repeat(64)}`;
    seedHistory(
      remote,
      {
        ...emptyState("triage"),
        generation: { hash: NEW_GENERATION, since_run: 101 },
        last_run: 101,
        reconciled_through: 101,
        unresolved_runs: [100],
        unexplained: 0,
      },
      []
    );
    const agent = { name: "agent", conclusion: "failure", started_at: "2026-11-24T09:00:00Z" };
    const writer = conclusion => ({ name: "push_routing_history", conclusion, started_at: "2026-11-24T09:10:00Z" });
    const github = fakeGitHub(remote, {
      runs: [
        { id: 9101, run_number: 101, status: "completed", conclusion: "success", head_branch: "main", event: "schedule", run_attempt: 1 },
        // PR head still has the old generation lockfile, while pull_request_target actually executed NEW_GENERATION from main.
        { id: 9100, run_number: 100, status: "completed", conclusion: "failure", head_branch: "fork-pr", event: "pull_request_target", run_attempt: 1, head_sha: "sha-pr-head" },
      ],
      jobs: { 9100: [agent, writer("failure")] },
    });

    await save(remote, 102, "success", { generation: NEW_GENERATION, github });
    expect(github.calls.contents).toEqual([]);
    expect(remoteRuns(remote).map(({ number, note }) => ({ number, note }))).toEqual([
      { number: 100, note: "unsaved" },
      { number: 102, note: null },
    ]);
    const finalState = remoteState(remote);
    expect(finalState).toMatchObject({ unexplained: 1, reconciled_through: 102, unresolved_runs: [] });
  });

  it("never skips unverified evicted runs when upgrading a legacy state lacking reconciled_through", async () => {
    const remote = bareRemote();
    const writtenRuns = Array.from({ length: 500 }, (_, i) => ({
      run: String(9003 + i),
      number: 3 + i,
      attempt: 1,
      at: "2026-11-24T09:00:00Z",
      generation: GENERATION,
      scope: "copilot/cost/shared",
      mode: "observe",
      role: "observe",
      pair: PAIR,
      outcome: "success",
      credits: 2,
      counted: true,
      note: null,
    }));
    seedHistory(
      remote,
      {
        ...emptyState("triage"),
        generation: { hash: GENERATION, since_run: 1 },
        last_run: 502,
        unexplained: 1,
      },
      writtenRuns
    );
    const agent = { name: "agent", conclusion: "failure", started_at: "2026-11-24T09:00:00Z" };
    const writer = conclusion => ({ name: "push_routing_history", conclusion, started_at: "2026-11-24T09:10:00Z" });
    const apiRuns = Array.from({ length: 502 }, (_, i) => {
      const number = 502 - i;
      return {
        id: 9000 + number,
        run_number: number,
        status: "completed",
        conclusion: number === 2 ? "failure" : "success",
        head_branch: number % 2 === 0 ? "pr-branch" : "main",
        event: number % 2 === 0 ? "pull_request_target" : "schedule",
        run_attempt: 1,
      };
    });
    const github = fakeGitHub(remote, { runs: apiRuns, jobs: { 9002: [agent, writer("failure")] } });

    await save(remote, 503, "success", { github });
    // Bounded 2-page scan covers #502..#303 and cannot verify evicted #1..#2, so reconciled_through stays at
    // reset_after_run (0) and exploration stays paused until gh aw routing reset.
    expect(github.calls.lists).toHaveLength(2);
    expect(github.calls.jobs).toEqual([]);
    expect(remoteState(remote)).toMatchObject({
      last_run: 503,
      reconciled_through: 0,
      unexplained: 0,
      unexplained_window: { runs: [503], charged: [] },
      unresolved_runs: [],
    });
    expect(remoteRuns(remote).filter(line => line.number === 2)).toEqual([]);
  });

  it("reconciles an unsaved run below since_run on a legacy state lacking reconciled_through instead of trusting since_run", async () => {
    const remote = bareRemote();
    seedHistory(
      remote,
      {
        ...emptyState("triage"),
        generation: { hash: GENERATION, since_run: 100 },
        last_run: 100,
        unexplained: 0,
      },
      []
    );
    const agent = { name: "agent", conclusion: "failure", started_at: "2026-11-24T09:00:00Z" };
    const writer = conclusion => ({ name: "push_routing_history", conclusion, started_at: "2026-11-24T09:10:00Z" });
    const github = fakeGitHub(remote, {
      runs: Array.from({ length: 100 }, (_, i) => {
        const number = 100 - i;
        return paginationRun(number, { conclusion: number === 99 ? "failure" : "success", head_sha: "sha-current" });
      }),
      jobs: { 9099: [agent, writer("failure")] },
    });

    await save(remote, 101, "success", { github });
    expect(github.calls.lists).toHaveLength(1);
    expect(github.calls.contents).toEqual([]);
    expect(remoteState(remote)).toMatchObject({ last_run: 101, reconciled_through: 101, unresolved_runs: [], unexplained: 1 });
    expect(remoteRuns(remote)).toMatchObject([
      { number: 99, generation: null, unexplained: true, note: "unsaved" },
      { number: 101, generation: GENERATION, unexplained: false, note: null },
    ]);
  });

  it("reconciles earlier clean and unsaved runs with zero workflow-definition file lookups", async () => {
    const remote = bareRemote();
    const agent = { name: "agent", conclusion: "failure", started_at: "2026-11-24T09:00:00Z" };
    const writer = conclusion => ({ name: "push_routing_history", conclusion, started_at: "2026-11-24T09:10:00Z" });
    const github = fakeGitHub(remote, {
      runs: [...Array.from({ length: 20 }, (_, i) => paginationRun(120 - i, { conclusion: i === 5 ? "failure" : "skipped", head_sha: `sha-${120 - i}` }))],
      jobs: { 9115: [agent, writer("failure")] },
    });
    const { listing, reconciliation } = await listRuns({
      githubClient: github,
      owner: "octo",
      repo: "repo",
      workflowFile: "triage.lock.yml",
      defaultBranch: "main",
      runId: "9121",
      runNumber: 121,
      state: {
        ...emptyState("triage"),
        generation: { hash: GENERATION, since_run: 1 },
        last_run: 100,
        reconciled_through: 100,
        unresolved_runs: [],
        unexplained: 0,
      },
      runs: [],
      generation: GENERATION,
    });
    expect(github.calls.contents).toEqual([]);
    expect(reconciliation).toMatchObject({ verified: true, unresolved: [] });
    expect(listing).toHaveLength(20);
    expect(listing.find(item => item.number === 115)).toEqual({ id: "9115", number: 115, conclusion: "failure", agent_ran: true });
    expect(listing.every(item => item.generation === undefined)).toBe(true);
  });

  it.each([false, true])("reports charge recovery without promising coverage recovery across edits (workflow edit: %s)", async edited => {
    const remote = bareRemote();
    seedHistory(
      remote,
      {
        ...emptyState("triage"),
        generation: { hash: GENERATION, since_run: 1 },
        last_run: 300,
        reconciled_through: 0,
        unexplained: 3,
        // A legacy 50-entry window: only #291 and #292 fall in the newest 10, and the save trims to 10.
        unexplained_window: { runs: Array.from({ length: 50 }, (_, i) => 251 + i), charged: [251, 291, 292] },
      },
      []
    );
    await save(remote, 301, "success", { generation: edited ? `${"c".repeat(64)}:${"d".repeat(64)}` : GENERATION });
    expect(remoteState(remote)).toMatchObject({ unexplained: 1, reconciled_through: 0, unexplained_window: { runs: Array.from({ length: 10 }, (_, i) => 292 + i), charged: [292] } });
    const summary = global.core.summary.addRaw.mock.calls.map(([text]) => text).join("\n");
    expect(summary).toContain("reconciliation_unverified");
    expect(summary).not.toContain("exploration resumed");
    expect(summary).toContain("unexplained-run pause cleared");
  });

  it("ages the window using eligible clean runs and unsaved agent runs without definition lookups", async () => {
    const remote = bareRemote();
    // Seed 10 runs #41..#50 with 2 charges (#44 and #47), so exploration is paused.
    seedHistory(
      remote,
      {
        ...emptyState("triage"),
        generation: { hash: GENERATION, since_run: 1 },
        last_run: 50,
        reconciled_through: 50,
        unresolved_runs: [],
        unexplained: 2,
        unexplained_window: {
          runs: Array.from({ length: 10 }, (_, i) => 41 + i),
          charged: [44, 47],
        },
      },
      []
    );
    const agent = { name: "agent", conclusion: "failure", started_at: "2026-11-24T09:00:00Z" };
    const writer = conclusion => ({ name: "push_routing_history", conclusion, started_at: "2026-11-24T09:10:00Z" });
    const github = fakeGitHub(remote, {
      runs: [
        paginationRun(59, { event: "pull_request_target", head_branch: "feature", conclusion: "cancelled", pull_requests: [{ base: { ref: "main" } }] }),
        paginationRun(58, { event: "pull_request_target", head_branch: "feature", conclusion: "failure", pull_requests: [{ base: { ref: "release" } }] }),
        paginationRun(57, { event: "pull_request_target", head_branch: "fork-pr", conclusion: "cancelled", pull_requests: [] }),
        paginationRun(56, { event: "pull_request_target", head_branch: "feature", conclusion: "skipped", pull_requests: [{ base: { ref: "release" } }] }),
        paginationRun(55, { event: "pull_request_target", head_branch: "fork-pr", conclusion: "success", pull_requests: [] }),
        paginationRun(54, { event: "pull_request_target", head_branch: "feature", conclusion: "neutral", pull_requests: [{ base: { ref: "main" } }] }),
        paginationRun(53, { conclusion: "skipped", head_sha: "sha-current" }),
        paginationRun(52, { conclusion: "skipped", head_sha: "sha-old" }),
        paginationRun(51, { event: "pull_request_target", head_branch: "fork-pr", conclusion: "failure", head_sha: "sha-pr" }),
        paginationRun(50, { head_sha: "sha-current" }),
      ],
      jobs: { 9051: [agent, writer("failure")] },
    });

    await save(remote, 60, "success", { github });
    expect(github.calls.contents).toEqual([]);
    expect(github.calls.jobs).toEqual([9051, 9057, 9058, 9059]);
    // #55..#58 cover their positions without aging out #47.
    const state = remoteState(remote);
    expect(state.reconciled_through).toBe(60);
    expect(state.unexplained_window).toEqual({
      runs: [...Array.from({ length: 8 }, (_, i) => 47 + i), 59, 60],
      charged: [47, 51],
    });
    expect(state.unexplained_window).not.toHaveProperty("unverified");
    expect(state.unexplained).toBe(2);
    expect(remoteRuns(remote)).toMatchObject([
      { number: 51, generation: null, unexplained: true, note: "unsaved" },
      { number: 59, generation: null, unexplained: false, note: "no_agent" },
      { number: 60, generation: GENERATION, unexplained: false, note: null },
    ]);
  });

  it("keeps aged-out unresolved_runs unresolved with 0 getWorkflowRun calls", async () => {
    const remote = bareRemote();
    seedHistory(
      remote,
      {
        ...emptyState("triage"),
        generation: { hash: GENERATION, since_run: 1 },
        last_run: 900,
        reconciled_through: 900,
        unresolved_runs: [2],
        unexplained: 0,
      },
      []
    );
    // Pages 1-2 cover only #900..#701; aged-out #2 stays in unresolved_runs with 0 getWorkflowRun calls.
    const runs = Array.from({ length: 300 }, (_, i) => paginationRun(900 - i));
    const github = fakeGitHub(remote, { runs });

    await save(remote, 901, "success", { github });
    expect(github.calls.lists).toHaveLength(2);
    expect(github.calls.runs).toEqual([]);
    expect(github.calls.jobs).toEqual([]);
    const finalState = remoteState(remote);
    expect(finalState).toMatchObject({ reconciled_through: 901, unresolved_runs: [2], unexplained: 0 });
  });

  it("charges a retained pre-edit failed save uniformly as unsaved with zero definition lookups", async () => {
    const remote = bareRemote();
    const NEW_GENERATION = `${"c".repeat(64)}:${"d".repeat(64)}`;
    seedHistory(
      remote,
      {
        ...emptyState("triage"),
        generation: { hash: NEW_GENERATION, since_run: 101 },
        last_run: 101,
        reconciled_through: 101,
        unresolved_runs: [99],
        unexplained: 0,
        unexplained_window: { runs: [101], charged: [] },
      },
      []
    );
    const agent = { name: "agent", conclusion: "failure", started_at: "2026-11-24T09:00:00Z" };
    const writer = conclusion => ({ name: "push_routing_history", conclusion, started_at: "2026-11-24T09:10:00Z" });
    const github = fakeGitHub(remote, {
      runs: [
        { id: 9101, run_number: 101, status: "completed", conclusion: "success", head_branch: "main", event: "schedule", run_attempt: 1, head_sha: "sha-gen2" },
        { id: 9099, run_number: 99, status: "completed", conclusion: "failure", head_branch: "main", event: "schedule", run_attempt: 1, head_sha: "sha-gen1" },
      ],
      jobs: { 9099: [agent, writer("failure")] },
    });

    await save(remote, 102, "success", { generation: NEW_GENERATION, github });
    expect(github.calls.contents).toEqual([]);
    expect(remoteRuns(remote).map(({ number, note, generation, unexplained }) => ({ number, note, generation, unexplained }))).toEqual([
      { number: 99, note: "unsaved", generation: null, unexplained: true },
      { number: 102, note: null, generation: NEW_GENERATION, unexplained: false },
    ]);
    expect(remoteState(remote)).toMatchObject({
      unexplained: 1,
      unexplained_window: { runs: [99, 101, 102], charged: [99] },
      reconciled_through: 102,
      unresolved_runs: [],
    });
  });

  it("bootstraps legacy state without reconciled_through from its fence so unverified overlapping failures are still reconciled", async () => {
    const remote = bareRemote();
    const writtenRuns = Array.from({ length: 98 }, (_, i) => ({
      run: String(9001 + i),
      number: 1 + i,
      attempt: 1,
      at: "2026-11-24T09:00:00Z",
      generation: GENERATION,
      scope: "copilot/cost/shared",
      mode: "observe",
      role: "observe",
      pair: PAIR,
      outcome: "success",
      credits: 2,
      counted: true,
      note: null,
    }));
    writtenRuns.push({
      run: "9100",
      number: 100,
      attempt: 1,
      at: "2026-11-24T09:05:00Z",
      generation: GENERATION,
      scope: "copilot/cost/shared",
      mode: "observe",
      role: "observe",
      pair: PAIR,
      outcome: "success",
      credits: 2,
      counted: true,
      note: null,
    });
    seedHistory(
      remote,
      {
        ...emptyState("triage"),
        generation: { hash: GENERATION, since_run: 1 },
        last_run: 100,
      },
      writtenRuns
    );
    const agent = { name: "agent", conclusion: "failure", started_at: "2026-11-24T09:00:00Z" };
    const writer = conclusion => ({ name: "push_routing_history", conclusion, started_at: "2026-11-24T09:10:00Z" });
    const apiRuns = Array.from({ length: 100 }, (_, i) => {
      const number = 100 - i;
      return {
        id: 9000 + number,
        run_number: number,
        status: "completed",
        conclusion: number === 99 ? "failure" : "success",
        head_branch: "main",
        event: "schedule",
        run_attempt: 1,
      };
    });
    const github = fakeGitHub(remote, { runs: apiRuns, jobs: { 9099: [agent, writer("failure")] } });

    await save(remote, 101, "success", { github });
    expect(github.calls.jobs).toEqual([9099]);
    expect(remoteState(remote)).toMatchObject({ last_run: 101, reconciled_through: 101, unresolved_runs: [], unexplained: 1 });
    expect(
      remoteRuns(remote)
        .slice(-2)
        .map(({ number, note }) => ({ number, note }))
    ).toEqual([
      { number: 99, note: "unsaved" },
      { number: 101, note: null },
    ]);
  });

  it("does not let a delayed older-generation writer consume a new generation's first failed save", async () => {
    const remote = bareRemote();
    const NEW_GENERATION = `${"c".repeat(64)}:${"d".repeat(64)}`;
    await save(remote, 98, "success", { generation: GENERATION });
    const agent = { name: "agent", conclusion: "failure", started_at: "2026-11-24T09:00:00Z" };
    const writer = conclusion => ({ name: "push_routing_history", conclusion, started_at: "2026-11-24T09:10:00Z" });
    const run100 = { id: 9100, run_number: 100, status: "completed", conclusion: "failure", head_branch: "main", event: "schedule", run_attempt: 1 };

    // #99 (old generation) finishes after #100 (new generation) failed: must ignore #100.
    const gh99 = fakeGitHub(remote, {
      runs: [run100, { id: 9098, run_number: 98, status: "completed", conclusion: "success", head_branch: "main", event: "schedule", run_attempt: 1 }],
      jobs: { 9100: [agent, writer("failure")] },
    });
    await save(remote, 99, "success", { generation: GENERATION, github: gh99 });
    expect(gh99.calls.jobs).toEqual([]);
    expect(remoteState(remote)).toMatchObject({ generation: { hash: GENERATION, since_run: 98 }, reconciled_through: 99, unexplained: 0 });

    // #101 (new generation) then transitions generation and charges #100 to NEW_GENERATION.
    const gh101 = fakeGitHub(remote, {
      runs: [run100, { id: 9099, run_number: 99, status: "completed", conclusion: "success", head_branch: "main", event: "schedule", run_attempt: 1 }],
      jobs: { 9100: [agent, writer("failure")] },
    });
    await save(remote, 101, "success", { generation: NEW_GENERATION, github: gh101 });
    expect(remoteRuns(remote).map(({ number, note }) => ({ number, note }))).toEqual([
      { number: 98, note: null },
      { number: 99, note: null },
      { number: 100, note: "unsaved" },
      { number: 101, note: null },
    ]);
    expect(remoteState(remote)).toMatchObject({ generation: { hash: NEW_GENERATION, since_run: 101 }, reconciled_through: 101, unexplained: 1 });
  });

  it("tracks uncorroborated gaps in unresolved_runs without stalling later failure accounting, and retains transiently absent unresolved runs", async () => {
    const remote = bareRemote();
    await save(remote, 100, "success");
    const agent = { name: "agent", conclusion: "failure", started_at: "2026-11-24T09:00:00Z" };
    const writer = conclusion => ({ name: "push_routing_history", conclusion, started_at: "2026-11-24T09:10:00Z" });
    const run100 = { id: 9100, run_number: 100, status: "completed", conclusion: "success", head_branch: "main", event: "schedule", run_attempt: 1 };
    const run102 = { id: 9102, run_number: 102, status: "completed", conclusion: "success", head_branch: "main", event: "schedule", run_attempt: 1 };

    // 1. Listing omits #101 between #100 and #102: record #101 as unresolved rather than marking it reconciled or stalling.
    await save(remote, 102, "success", { github: fakeGitHub(remote, { runs: [run102, run100] }) });
    expect(remoteState(remote)).toMatchObject({ last_run: 102, reconciled_through: 102, unresolved_runs: [101], unexplained: 0 });

    // 2. When #101 reappears as a failed save on #103, #101 is charged and cleared from unresolved_runs.
    const run101 = { id: 9101, run_number: 101, status: "completed", conclusion: "failure", head_branch: "main", event: "schedule", run_attempt: 1 };
    await save(remote, 103, "success", { github: fakeGitHub(remote, { runs: [run102, run101, run100], jobs: { 9101: [agent, writer("failure")] } }) });
    expect(remoteState(remote)).toMatchObject({ last_run: 103, reconciled_through: 103, unresolved_runs: [], unexplained: 1 });

    // 3. Track #104 as unresolved while #105 saves, then transiently omit #104 on #106: #104 must stay unresolved.
    const run104 = { id: 9104, run_number: 104, status: "in_progress", conclusion: null, head_branch: "main", event: "schedule", run_attempt: 1 };
    await save(remote, 105, "success", { github: fakeGitHub(remote, { runs: [run104] }) });
    expect(remoteState(remote)).toMatchObject({ reconciled_through: 105, unresolved_runs: [104] });

    const run105 = { id: 9105, run_number: 105, status: "completed", conclusion: "success", head_branch: "main", event: "schedule", run_attempt: 1 };
    const gh106 = fakeGitHub(remote, { runs: [run105] });
    await save(remote, 106, "success", { github: gh106 });
    expect(remoteState(remote)).toMatchObject({ reconciled_through: 106, unresolved_runs: [104], unexplained: 1 });

    // 4. Once #104 reappears completed as a failed save on #107, it is charged and removed from unresolved_runs.
    run104.status = "completed";
    run104.conclusion = "failure";
    const run106 = { id: 9106, run_number: 106, status: "completed", conclusion: "success", head_branch: "main", event: "schedule", run_attempt: 1 };
    await save(remote, 107, "success", { github: fakeGitHub(remote, { runs: [run106, run105, run104], jobs: { 9104: [agent, writer("failure")] } }) });
    expect(remoteState(remote)).toMatchObject({ reconciled_through: 107, unresolved_runs: [], unexplained: 2 });
  });

  it("reaches a floor on page 2 of a 5,000-run workflow in 2 calls and fails closed beyond 200 runs or on truncated pages", async () => {
    const remote = bareRemote();
    const agent = { name: "agent", conclusion: "failure", started_at: "2026-11-24T09:00:00Z" };
    const writer = conclusion => ({ name: "push_routing_history", conclusion, started_at: "2026-11-24T09:10:00Z" });
    const runs = Array.from({ length: 5000 }, (_, i) => {
      const number = 5000 - i;
      return paginationRun(number, { conclusion: number === 4880 ? "failure" : "success" });
    });

    // 1. Floor is 150 runs behind (#4850, on page 2): reconciled in 2 unfiltered calls.
    seedHistory(
      remote,
      {
        ...emptyState("triage"),
        generation: { hash: GENERATION, since_run: 1 },
        last_run: 4850,
        reconciled_through: 4850,
        unresolved_runs: [],
        unexplained: 0,
      },
      []
    );
    const githubPage2 = fakeGitHub(remote, { runs, jobs: { 13880: [agent, writer("failure")] } });
    await save(remote, 5000, "success", { github: githubPage2 });

    expect(githubPage2.calls.lists).toHaveLength(2);
    // #4880 is recorded as unsaved in runs.jsonl, while the 120 newer clean runs (#4881..#5000)
    // displace it from the 10-run sliding window (#4991..#5000) so unexplained stays 0.
    expect(remoteState(remote)).toMatchObject({
      last_run: 5000,
      reconciled_through: 5000,
      unresolved_runs: [],
      unexplained: 0,
      unexplained_window: { runs: Array.from({ length: 10 }, (_, i) => 4991 + i), charged: [] },
    });
    expect(remoteRuns(remote).filter(line => line.number === 4880)).toEqual([expect.objectContaining({ number: 4880, note: "unsaved", unexplained: false })]);

    // 1b. Exact 2-page boundary (floor #4801 on the oldest edge of page 2, all 198 intervening runs
    //     #4802..#4999 visible across pages 1-2): reconciles and charges #4900 in 2 calls.
    const edgeRuns = Array.from({ length: 5000 }, (_, i) => {
      const number = 5000 - i;
      return paginationRun(number, { conclusion: number === 4900 ? "failure" : "success" });
    });
    const edgeGh = fakeGitHub(null, { runs: edgeRuns, jobs: { 13900: [agent, writer("failure")] } });
    const edgeRes = await reconcilePagination(edgeGh, 4801, 5000);
    expect(edgeGh.calls.lists).toHaveLength(2);
    expect(edgeRes.reconciliation).toMatchObject({ verified: true, unresolved: [] });
    expect(edgeRes.listing.filter(item => item.conclusion !== "success")).toEqual([expect.objectContaining({ number: 4900, conclusion: "failure", agent_ran: true })]);

    // 2. Floor is >200 runs behind (#4150): fails closed in 2 calls without scanning past page 2.
    const githubDeep = fakeGitHub(remote, { runs });
    const deepRes = await reconcilePagination(githubDeep, 4150, 5000);
    expect(githubDeep.calls.lists).toHaveLength(2);
    expect(deepRes.reconciliation.verified).toBe(false);

    // 3. Truncated page 2 or missing total_count fails closed in at most 2 calls.
    const truncatedPageGitHub = fakeGitHub(remote, {
      listWorkflowRuns: async ({ page = 1, per_page = 100 }) => {
        const start = (page - 1) * per_page;
        const slice = runs.slice(start, start + per_page);
        const batch = page === 2 ? slice.filter(run => run.run_number !== 4880) : slice;
        return { data: { total_count: runs.length, workflow_runs: batch } };
      },
    });
    const truncatedResult = await reconcilePagination(truncatedPageGitHub, 4850, 5000);
    expect(truncatedPageGitHub.calls.lists).toHaveLength(2);
    expect(truncatedResult.reconciliation.verified).toBe(false);

    const noCountGitHub = fakeGitHub(remote, {
      listWorkflowRuns: async ({ page = 1 }) => ({ data: { workflow_runs: page === 1 ? runs.slice(0, 99) : runs.slice(99, 199) } }),
    });
    const noCountResult = await reconcilePagination(noCountGitHub, 4850, 5000);
    expect(noCountResult.reconciliation.verified).toBe(false);
  });

  it("treats old missing run numbers as deleted when bracketed by one atomic page, retains recent gaps, and does NOT expire old gaps straddling the page 1/2 boundary", async () => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date("2026-11-25T10:10:00Z"));
    const remote = bareRemote();
    await save(remote, 100, "success");

    // #101 is missing with higher neighbour #102 created 10 minutes ago (> 5m): confirmed deleted on page 1.
    // #103 is missing with higher neighbour #104 created 2 minutes ago (<= 5m): recent gap, retained in unresolved_runs.
    const runsAt104 = [paginationRun(104, { created_at: "2026-11-25T10:08:00Z" }), paginationRun(102, { created_at: "2026-11-25T10:00:00Z" }), paginationRun(100, { created_at: "2026-11-25T09:50:00Z" })];
    await save(remote, 104, "success", { github: fakeGitHub(remote, { runs: runsAt104 }) });
    expect(remoteState(remote)).toMatchObject({ last_run: 104, reconciled_through: 104, unresolved_runs: [103], unexplained: 0 });

    // Advance past the 5-minute window (now #104 is 7 minutes old): #103 is still absent across both sides on page 1 and expires.
    vi.setSystemTime(new Date("2026-11-25T10:15:00Z"));
    const runsAt105 = [paginationRun(105, { created_at: "2026-11-25T10:14:00Z" }), ...runsAt104];
    await save(remote, 105, "success", { github: fakeGitHub(remote, { runs: runsAt105 }) });
    expect(remoteState(remote)).toMatchObject({ last_run: 105, reconciled_through: 105, unresolved_runs: [], unexplained: 0 });

    // Old (>5m) gap straddling the page 1 / page 2 boundary (#101 missing between page 1's bottom #102
    // and page 2's top #100): neither atomic page brackets both sides, so #101 MUST stay in unresolved_runs.
    vi.setSystemTime(new Date("2026-11-25T16:00:00Z"));
    const baseMs = Date.parse("2026-11-25T00:00:00Z");
    const boundaryRuns = [];
    for (let number = 201; number >= 1; number--) {
      if (number === 101) continue;
      boundaryRuns.push(paginationRun(number, { created_at: new Date(baseMs + number * 60_000).toISOString().replace(/\.\d{3}Z$/, "Z") }));
    }
    const boundaryGh = fakeGitHub(null, { runs: boundaryRuns });
    const boundaryRes = await reconcilePagination(boundaryGh, 90, 201);
    expect(boundaryGh.calls.lists).toHaveLength(2);
    expect(boundaryRes.reconciliation.verified).toBe(true);
    expect(boundaryRes.reconciliation.unresolved).toEqual([101]);
  });

  it("does not expire an unresolved run on a one-sided short page and charges it once it reappears", async () => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date("2026-11-25T16:00:00Z"));
    const oneSidedRemote = bareRemote();
    seedHistory(
      oneSidedRemote,
      {
        ...emptyState("triage"),
        generation: { hash: GENERATION, since_run: 1 },
        last_run: 12,
        reconciled_through: 12,
        unresolved_runs: [10],
        unexplained: 0,
      },
      []
    );
    const agent = { name: "agent", conclusion: "failure", started_at: "2026-11-25T15:00:00Z" };
    const writer = conclusion => ({ name: "push_routing_history", conclusion, started_at: "2026-11-25T15:05:00Z" });
    const shortOldRuns = [paginationRun(13, { created_at: "2026-11-25T15:50:00Z" }), paginationRun(12, { created_at: "2026-11-25T15:40:00Z" }), paginationRun(11, { created_at: "2026-11-25T15:30:00Z" })];
    await save(oneSidedRemote, 13, "success", { github: fakeGitHub(oneSidedRemote, { runs: shortOldRuns }) });
    expect(remoteState(oneSidedRemote)).toMatchObject({ reconciled_through: 13, unresolved_runs: [10], unexplained: 0 });

    const reappearedRuns = [paginationRun(14, { created_at: "2026-11-25T15:55:00Z" }), ...shortOldRuns, paginationRun(10, { created_at: "2026-11-25T15:20:00Z", conclusion: "failure" })];
    await save(oneSidedRemote, 14, "success", {
      github: fakeGitHub(oneSidedRemote, { runs: reappearedRuns, jobs: { 9010: [agent, writer("failure")] } }),
    });
    expect(remoteState(oneSidedRemote)).toMatchObject({ reconciled_through: 14, unresolved_runs: [], unexplained: 1 });
    expect(remoteRuns(oneSidedRemote).filter(line => line.note === "unsaved")).toMatchObject([{ number: 10 }]);
  });

  it("reconciles and charges a failed first attempt immediately while a re-run is still in progress", async () => {
    const remote = bareRemote();
    await save(remote, 50, "success");
    const agent = { name: "agent", conclusion: "failure", started_at: "2026-11-24T09:00:00Z" };
    const writer = conclusion => ({ name: "push_routing_history", conclusion, started_at: "2026-11-24T09:10:00Z" });
    const run51 = { id: 9051, run_number: 51, status: "in_progress", conclusion: null, head_branch: "main", event: "schedule", run_attempt: 2 };
    const github = fakeGitHub(remote, {
      runs: [run51, { id: 9050, run_number: 50, status: "completed", conclusion: "success", head_branch: "main", event: "schedule", run_attempt: 1 }],
      attempts: { 9051: { status: "completed", conclusion: "failure" } },
      jobs: { 9051: [agent, writer("failure")] },
    });

    await save(remote, 52, "success", { github });
    expect(github.calls.attempts).toEqual([9051]);
    expect(github.calls.attemptParams).toEqual([expect.objectContaining({ run_id: 9051, attempt_number: 1 })]);
    expect(github.calls.jobs).toEqual([9051]);
    expect(github.calls.jobParams).toEqual([expect.objectContaining({ run_id: 9051, attempt_number: 1 })]);
    expect(remoteRuns(remote).map(({ number, attempt, note }) => ({ number, attempt, note }))).toEqual([
      { number: 50, attempt: 1, note: null },
      { number: 51, attempt: 1, note: "unsaved" },
      { number: 52, attempt: 1, note: null },
    ]);
    expect(remoteState(remote)).toMatchObject({ last_run: 52, reconciled_through: 52, unresolved_runs: [], unexplained: 1 });

    // A later save while attempt 2 is still running (or once it succeeds) does not re-query or double-charge #51.
    const nextGitHub = fakeGitHub(remote, {
      runs: [
        { id: 9052, run_number: 52, status: "completed", conclusion: "success", head_branch: "main", event: "schedule", run_attempt: 1 },
        { ...run51, status: "completed", conclusion: "success" },
      ],
      attempts: { 9051: { status: "completed", conclusion: "failure" } },
      jobs: { 9051: [agent, writer("failure")] },
    });
    await save(remote, 53, "success", { github: nextGitHub });
    expect(nextGitHub.calls.attempts).toEqual([]);
    expect(nextGitHub.calls.jobs).toEqual([]);
    expect(remoteState(remote)).toMatchObject({ last_run: 53, reconciled_through: 53, unresolved_runs: [], unexplained: 1 });
  });

  it("handles active re-runs for tracked unresolved runs, saved first attempts, and incomplete first attempts", async () => {
    const remote = bareRemote();
    await save(remote, 50, "success");
    const agent = { name: "agent", conclusion: "failure", started_at: "2026-11-24T09:00:00Z" };
    const writer = conclusion => ({ name: "push_routing_history", conclusion, started_at: "2026-11-24T09:10:00Z" });

    // #51 starts as an in-progress attempt 1 and is tracked in unresolved_runs by #52.
    const run51 = { id: 9051, run_number: 51, status: "in_progress", conclusion: null, head_branch: "main", event: "schedule", run_attempt: 1 };
    await save(remote, 52, "success", { github: fakeGitHub(remote, { runs: [run51] }) });
    expect(remoteState(remote)).toMatchObject({ reconciled_through: 52, unresolved_runs: [51], unexplained: 0 });

    // Before #55 saves:
    // - #51 failed attempt 1 and is now re-running (attempt 2 in_progress): must reconcile and clear from unresolved_runs.
    // - #53 succeeded attempt 1 and is re-running (attempt 2 in_progress): must reconcile without querying jobs or marking unresolved.
    // - #54 reports run_attempt 2 in_progress, but attempt 1 itself is not yet completed: must stay in unresolved_runs without querying jobs.
    const github = fakeGitHub(remote, {
      runs: [
        { id: 9054, run_number: 54, status: "in_progress", conclusion: null, head_branch: "main", event: "schedule", run_attempt: 2 },
        { id: 9053, run_number: 53, status: "in_progress", conclusion: null, head_branch: "main", event: "schedule", run_attempt: 2 },
        { id: 9052, run_number: 52, status: "completed", conclusion: "success", head_branch: "main", event: "schedule", run_attempt: 1 },
        { id: 9051, run_number: 51, status: "in_progress", conclusion: null, head_branch: "main", event: "schedule", run_attempt: 2 },
      ],
      attempts: {
        9051: { status: "completed", conclusion: "failure" },
        9053: { status: "completed", conclusion: "success" },
        9054: { status: "in_progress", conclusion: null },
      },
      jobs: { 9051: [agent, writer("failure")] },
    });

    await save(remote, 55, "success", { github });
    expect(github.calls.attempts).toEqual([9051, 9053, 9054]);
    expect(github.calls.jobs).toEqual([9051]);
    expect(remoteRuns(remote).map(({ number, note }) => ({ number, note }))).toEqual([
      { number: 50, note: null },
      { number: 52, note: null },
      { number: 51, note: "unsaved" },
      { number: 55, note: null },
    ]);
    expect(remoteState(remote)).toMatchObject({
      last_run: 55,
      reconciled_through: 55,
      unresolved_runs: [54],
      unexplained: 1,
    });
    expect(remoteState(remote)).not.toHaveProperty("unresolved_run_ids");
  });

  it("retains an active re-run as unresolved without discarding unrelated reconciliation when attempt-1 or job lookup fails transiently", async () => {
    const remote = bareRemote();
    await save(remote, 50, "success");
    const agent = { name: "agent", conclusion: "failure", started_at: "2026-11-24T09:00:00Z" };
    const writer = conclusion => ({ name: "push_routing_history", conclusion, started_at: "2026-11-24T09:10:00Z" });
    const run50 = { id: 9050, run_number: 50, status: "completed", conclusion: "success", head_branch: "main", event: "schedule", run_attempt: 1 };
    const run51 = { id: 9051, run_number: 51, status: "completed", conclusion: "failure", head_branch: "main", event: "schedule", run_attempt: 1 };
    const run52 = { id: 9052, run_number: 52, status: "in_progress", conclusion: null, head_branch: "main", event: "schedule", run_attempt: 2 };

    // 1. Attempt-1 lookup for active re-run #52 fails with 503: #51 must still be charged while #52 stays unresolved.
    const gh53 = fakeGitHub(remote, { runs: [run52, run51, run50], jobs: { 9051: [agent, writer("failure")] } });
    gh53.rest.actions.getWorkflowRunAttempt = async () => {
      throw Object.assign(new Error("503 service unavailable"), { status: 503 });
    };
    await save(remote, 53, "success", { github: gh53 });
    expect(remoteRuns(remote).map(({ number, note }) => ({ number, note }))).toEqual([
      { number: 50, note: null },
      { number: 51, note: "unsaved" },
      { number: 53, note: null },
    ]);
    expect(remoteState(remote)).toMatchObject({
      last_run: 53,
      reconciled_through: 53,
      unresolved_runs: [52],
      unexplained: 1,
    });

    // 2. Attempt-1 lookup succeeds, but attempt-1 jobs lookup fails with 503: #52 remains unresolved for retry.
    const run53 = { id: 9053, run_number: 53, status: "completed", conclusion: "success", head_branch: "main", event: "schedule", run_attempt: 1 };
    const gh54 = fakeGitHub(remote, {
      runs: [run53, run52, run51, run50],
      attempts: { 9052: { status: "completed", conclusion: "failure" } },
    });
    gh54.paginate = async () => {
      throw Object.assign(new Error("503 service unavailable"), { status: 503 });
    };
    await save(remote, 54, "success", { github: gh54 });
    expect(remoteState(remote)).toMatchObject({
      last_run: 54,
      reconciled_through: 54,
      unresolved_runs: [52],
      unexplained: 1,
    });

    // 3. Once both lookups succeed, #52 is charged as unsaved and cleared from unresolved_runs.
    const run54 = { id: 9054, run_number: 54, status: "completed", conclusion: "success", head_branch: "main", event: "schedule", run_attempt: 1 };
    const gh55 = fakeGitHub(remote, {
      runs: [run54, run53, run52, run51, run50],
      attempts: { 9052: { status: "completed", conclusion: "failure" } },
      jobs: { 9052: [agent, writer("failure")] },
    });
    await save(remote, 55, "success", { github: gh55 });
    expect(remoteRuns(remote).map(({ number, note }) => ({ number, note }))).toEqual([
      { number: 50, note: null },
      { number: 51, note: "unsaved" },
      { number: 53, note: null },
      { number: 54, note: null },
      { number: 52, note: "unsaved" },
      { number: 55, note: null },
    ]);
    const finalState = remoteState(remote);
    expect(finalState).toMatchObject({ last_run: 55, reconciled_through: 55, unresolved_runs: [], unexplained: 2 });
    expect(finalState.unresolved_run_ids).toBeUndefined();
  });

  const PR_EXEC_SHA = "a".repeat(40);
  const PR_BLOB_SHA = "b".repeat(40);
  const PR_CHANGED_BLOB_SHA = "c".repeat(40);
  const PR_PAYLOAD = {
    repository: { id: 10, default_branch: "main" },
    sender: { login: "alice", type: "User" },
    pull_request: { base: { ref: "main" }, head: { repo: { id: 10 } }, user: { login: "alice", type: "User" } },
  };
  const prContext = number => ({
    repo: { owner: "octo", repo: "demo" },
    runId: 9000 + number,
    runNumber: number,
    eventName: "pull_request",
    sha: PR_EXEC_SHA,
    actor: "alice",
    payload: PR_PAYLOAD,
  });
  const prEnv = (session, extra = {}) => ({
    GH_AW_ROUTING_WORKFLOW: "triage",
    GH_AW_ROUTING_GENERATION: GENERATION,
    GH_AW_ROUTING_ENGINE: "copilot",
    GH_AW_ROUTING_GOAL: "cost",
    GH_AW_ROUTING_LEVEL: "",
    GH_AW_ROUTING_SESSION_FILE: session,
    GH_AW_ROUTING_EXPLORE_ALLOWED: "false",
    GH_AW_ROUTING_EXPLORE_REASON: "listing_incomplete",
    GH_AW_ROUTING_PR_TRUSTED: "true",
    GITHUB_EVENT_NAME: "pull_request",
    GITHUB_RUN_ATTEMPT: "1",
    GITHUB_WORKFLOW_REF: "octo/demo/.github/workflows/triage.lock.yml@refs/pull/7/merge",
    GITHUB_WORKFLOW_SHA: PR_EXEC_SHA,
    GITHUB_ACTOR: "alice",
    GH_TOKEN: "test-token",
    GITHUB_SERVER_URL: "https://github.com",
    ...extra,
  });
  const makePrLockClient = (remote, execBlob = PR_BLOB_SHA, defaultBlob = PR_BLOB_SHA, overrides = {}) => {
    const gh = fakeGitHub(remote, overrides);
    gh.rest.repos.getContent = async ({ path: filePath, ref }) => {
      gh.calls.contents.push({ path: filePath, ref });
      if (filePath === ".github/workflows/triage.lock.yml") {
        if (ref === PR_EXEC_SHA) return { data: { type: "file", sha: execBlob } };
        if (ref === "refs/heads/main") return { data: { type: "file", sha: typeof defaultBlob === "function" ? defaultBlob() : defaultBlob } };
      }
      throw Object.assign(new Error("Not Found"), { status: 404 });
    };
    return gh;
  };
  const savePR = (remote, number, label, { github = makePrLockClient(remote), env: extraEnv = {}, push = signedPush(remote) } = {}) =>
    main({
      github,
      context: prContext(number),
      env: prEnv(sessionFile(`pr-${number}-${label}`, "success", { number, generation: extraEnv.GH_AW_ROUTING_GENERATION }), extraEnv),
      workspaceDir: fs.mkdtempSync(path.join(root, `pr-${number}-${label}-`)),
      remoteUrl: remote,
      pushSignedCommitsFn: push,
      execGetExecOutput: lsRemote,
      sleepFn: async () => {},
    });

  it("verifies pull_request trust before download, enforces prepare trust in save, and reconciles pull_request runs without false unsaved strikes", async () => {
    // 1. Pre-download verifyTrustMain rejects denied/missing prepare trust without API calls, rejects mid-run lockfile changes, and accepts matching lockfiles.
    const noApiGh = { rest: { repos: { getContent: vi.fn() } } };
    await verifyTrustMain({ github: noApiGh, context: prContext(1), env: prEnv("", { GH_AW_ROUTING_PR_TRUSTED: "false" }) });
    expect(global.core.setOutput).toHaveBeenLastCalledWith("verified", "false");
    await verifyTrustMain({ github: noApiGh, context: prContext(1), env: prEnv("", { GH_AW_ROUTING_PR_TRUSTED: "" }) });
    expect(global.core.setOutput).toHaveBeenLastCalledWith("verified", "false");
    expect(noApiGh.rest.repos.getContent).not.toHaveBeenCalled();

    const remote = bareRemote();
    await verifyTrustMain({ github: makePrLockClient(remote, PR_BLOB_SHA, PR_CHANGED_BLOB_SHA), context: prContext(1), env: prEnv("") });
    expect(global.core.setOutput).toHaveBeenLastCalledWith("verified", "false");
    await verifyTrustMain({ github: makePrLockClient(remote), context: prContext(1), env: prEnv("") });
    expect(global.core.setOutput).toHaveBeenLastCalledWith("verified", "true");

    // 2. A trusted PR records an ordinary outcome even when exploration is denied.
    await savePR(remote, 50, "ok");
    expect(remoteRuns(remote).map(({ number, outcome, counted }) => ({ number, outcome, counted }))).toEqual([{ number: 50, outcome: "success", counted: true }]);

    // 3. Mid-run lockfile mismatch, denied/omitted prepare trust, default-branch switch, or mid-backoff
    //    lockfile update during push retry all exit cleanly without writing or resetting generations.
    const newGen = `${"e".repeat(64)}:${"f".repeat(64)}`;
    for (const [label, github, env] of [
      ["mismatch", makePrLockClient(remote, PR_BLOB_SHA, PR_CHANGED_BLOB_SHA), { GH_AW_ROUTING_GENERATION: newGen }],
      ["denied", makePrLockClient(remote), { GH_AW_ROUTING_PR_TRUSTED: "false", GH_AW_ROUTING_GENERATION: newGen }],
      ["omitted", makePrLockClient(remote), { GH_AW_ROUTING_PR_TRUSTED: "", GH_AW_ROUTING_GENERATION: newGen }],
    ]) {
      await savePR(remote, 51, label, { github, env });
    }
    const switchedGh = makePrLockClient(remote);
    switchedGh.rest.repos.get = async () => ({ data: { default_branch: "stable" } });
    await verifyTrustMain({ github: switchedGh, context: prContext(51), env: prEnv("") });
    expect(global.core.setOutput).toHaveBeenLastCalledWith("verified", "false");

    let liveDefaultBlob = PR_BLOB_SHA;
    const innerPush = signedPush(remote);
    let pushCalls = 0;
    await savePR(remote, 51, "retry", {
      github: makePrLockClient(remote, PR_BLOB_SHA, () => liveDefaultBlob),
      env: { GH_AW_ROUTING_GENERATION: newGen },
      push: async pushOpts => {
        pushCalls += 1;
        if (pushCalls === 1) {
          // Simulate default-branch lockfile update arriving during push retry backoff.
          liveDefaultBlob = PR_CHANGED_BLOB_SHA;
          throw new Error("ERR_API: transient push failure");
        }
        return innerPush(pushOpts);
      },
    });
    expect(pushCalls).toBe(1);
    expect(global.core.setFailed).not.toHaveBeenCalled();
    expect(remoteState(remote).generation).toEqual({ hash: GENERATION, since_run: 50 });
    expect(remoteRuns(remote).map(line => line.number)).toEqual([50]);

    // 4. Reconciliation excludes fork/bot/non-default-base PRs from job lookups, treats skipped
    //    push_routing_history on pull_request runs as settled, and still charges real writer failures.
    const sameRepo = { repository: { id: 10, full_name: "octo/demo" }, head_repository: { id: 10, full_name: "octo/demo" }, actor: { login: "alice", type: "User" } };
    const forkRepo = { repository: { id: 10, full_name: "octo/demo" }, head_repository: { id: 99, full_name: "forker/demo" }, actor: { login: "bob", type: "User" } };
    const agent = { name: "agent", conclusion: "failure", started_at: "2026-11-24T09:00:00Z" };
    const writer = conclusion => ({ name: "push_routing_history", conclusion, started_at: conclusion === "skipped" ? null : "2026-11-24T09:10:00Z" });
    const recGh = makePrLockClient(remote, PR_BLOB_SHA, PR_BLOB_SHA, {
      runs: [
        // #57: same-repo PR with empty pull_requests and failed agent, but skipped writer (e.g. edited lockfile) -> settled.
        paginationRun(57, { event: "pull_request", head_branch: "edit-lock", conclusion: "failure", ...sameRepo, pull_requests: [] }),
        // #56: same-repo PR whose writer failed -> charged as unsaved.
        paginationRun(56, { event: "pull_request", head_branch: "code-change", conclusion: "failure", ...sameRepo, pull_requests: [{ base: { ref: "main" } }] }),
        // #55: non-default-base PR -> excluded from run-list metadata (0 job lookups).
        paginationRun(55, { event: "pull_request", head_branch: "backport", conclusion: "failure", ...sameRepo, pull_requests: [{ base: { ref: "release" } }] }),
        // #54: non-[bot] Bot-type PR (e.g. Copilot) -> excluded from run-list metadata (0 job lookups).
        paginationRun(54, { event: "pull_request", head_branch: "copilot/fix", conclusion: "failure", ...sameRepo, actor: { login: "Copilot", type: "Bot" } }),
        // #53: Dependabot PR -> excluded from run-list metadata (0 job lookups).
        paginationRun(53, { event: "pull_request", head_branch: "dependabot/npm", conclusion: "failure", ...sameRepo, actor: { login: "dependabot[bot]" } }),
        // #52: fork PR -> excluded from run-list metadata (0 job lookups).
        paginationRun(52, { event: "pull_request", head_branch: "fork-branch", conclusion: "failure", ...forkRepo }),
        // #51: uncharged PR with no agent_ran and empty pull_requests -> does not advance window.
        paginationRun(51, { event: "pull_request", head_branch: "old-pr", conclusion: "success", ...sameRepo, pull_requests: [] }),
        paginationRun(50, { event: "pull_request", head_branch: "feat", conclusion: "success", ...sameRepo }),
      ],
      jobs: {
        9057: [agent, writer("skipped")],
        9056: [agent, writer("failure")],
      },
    });
    await savePR(remote, 58, "reconcile", { github: recGh });
    expect(recGh.calls.jobs).toEqual([9056, 9057]);
    expect(remoteRuns(remote).map(({ number, note }) => ({ number, note }))).toEqual([
      { number: 50, note: null },
      { number: 56, note: "unsaved" },
      { number: 58, note: null },
    ]);
    expect(remoteState(remote)).toMatchObject({ reconciled_through: 58, unresolved_runs: [], unexplained: 1 });
    expect(remoteState(remote).unexplained_window.runs).not.toContain(51);
  });

  it("does not initialize pull_request history if the lockfile changes after entering the writer", async () => {
    const remote = bareRemote();
    const defaultBlob = vi.fn().mockReturnValueOnce(PR_BLOB_SHA).mockReturnValue(PR_CHANGED_BLOB_SHA);
    const github = makePrLockClient(remote, PR_BLOB_SHA, defaultBlob);
    const createCommit = vi.spyOn(github.rest.git, "createCommit");
    const createRef = vi.spyOn(github.rest.git, "createRef");

    await savePR(remote, 1, "changed-before-init", { github });

    expect(createCommit).not.toHaveBeenCalled();
    expect(createRef).not.toHaveBeenCalled();
    expect(remoteHead(remote)).toBe("");
  });

  it("does not make the first pull_request push if the lockfile changes after entering the writer", async () => {
    const remote = bareRemote();
    await savePR(remote, 50, "ok");
    const head = remoteHead(remote);
    const defaultBlob = vi.fn().mockReturnValueOnce(PR_BLOB_SHA).mockReturnValue(PR_CHANGED_BLOB_SHA);
    const push = vi.fn(signedPush(remote));

    await savePR(remote, 51, "changed-before-push", {
      github: makePrLockClient(remote, PR_BLOB_SHA, defaultBlob),
      push,
    });

    expect(push).not.toHaveBeenCalled();
    expect(remoteHead(remote)).toBe(head);
    expect(global.core.setFailed).not.toHaveBeenCalled();
  });

  it("soft-fails pull_request history writes on read-only GITHUB_TOKEN errors without masking other 403s or non-PR failures", async () => {
    const restReadOnly = Object.assign(new Error("Resource not accessible by integration"), { status: 403 });
    const graphqlReadOnly = Object.assign(new Error("Request failed"), { errors: [{ type: "FORBIDDEN", message: "Resource not accessible by integration" }] });
    const wrappedGraphqlReadOnly = new Error("ERR_API: pushSignedCommits: signed commit push failed: Resource not accessible by integration", { cause: graphqlReadOnly });
    const rateLimit403 = Object.assign(new Error("API rate limit exceeded"), { status: 403 });
    const branchProtection403 = Object.assign(new Error("Protected branch update failed"), { status: 403 });
    const rulesetForbidden = Object.assign(new Error("Repository rule violations found"), { errors: [{ type: "FORBIDDEN", message: "Repository rule violations found" }] });
    const server502 = Object.assign(new Error("Resource not accessible by integration"), { status: 502 });

    expect(isReadOnlyTokenWriteError(restReadOnly)).toBe(true);
    expect(isReadOnlyTokenWriteError(graphqlReadOnly)).toBe(true);
    expect(isReadOnlyTokenWriteError(wrappedGraphqlReadOnly)).toBe(true);
    expect(isReadOnlyTokenWriteError(rateLimit403)).toBe(false);
    expect(isReadOnlyTokenWriteError(branchProtection403)).toBe(false);
    expect(isReadOnlyTokenWriteError(rulesetForbidden)).toBe(false);
    expect(isReadOnlyTokenWriteError(server502)).toBe(false);

    // 1. Read-only 403 while creating the history branch in checkoutHistoryBranch exits cleanly with a warning.
    {
      const emptyRemote = bareRemote();
      const gh = makePrLockClient(emptyRemote);
      gh.rest.git.createCommit = async () => {
        throw restReadOnly;
      };
      await savePR(emptyRemote, 1, "ro-init", { github: gh });
      expect(global.core.warning).toHaveBeenCalledWith(expect.stringMatching(/GITHUB_TOKEN lacks write permission/));
      expect(global.core.setFailed).not.toHaveBeenCalled();
      expect(remoteHead(emptyRemote)).toBe("");
    }

    // 2. Read-only GraphQL FORBIDDEN (wrapped in cause) during pushSignedCommits exits cleanly with zero retries and no misleading log.
    {
      const remote = bareRemote();
      await save(remote, 1, "success");
      global.core.info.mockClear();
      global.core.warning.mockClear();
      global.core.setFailed.mockClear();
      let pushCalls = 0;
      await savePR(remote, 2, "ro-push", {
        push: async () => {
          pushCalls += 1;
          throw wrappedGraphqlReadOnly;
        },
      });
      expect(pushCalls).toBe(1);
      expect(global.core.warning).toHaveBeenCalledWith(expect.stringMatching(/GITHUB_TOKEN lacks write permission/));
      expect(global.core.setFailed).not.toHaveBeenCalled();
      expect(global.core.info).not.toHaveBeenCalledWith(expect.stringMatching(/already in the routing history/));
      expect(remoteRuns(remote).map(line => line.number)).toEqual([1]);
    }

    // 3. Rate-limit 403 and branch-protection 403 on pull_request still fail normally.
    for (const [label, err] of [
      ["rate-limit", rateLimit403],
      ["branch-protection", branchProtection403],
    ]) {
      const remote = bareRemote();
      await save(remote, 1, "success");
      global.core.setFailed.mockClear();
      let pushCalls = 0;
      await savePR(remote, 2, label, {
        push: async () => {
          pushCalls += 1;
          throw err;
        },
      });
      expect(pushCalls).toBeGreaterThan(1);
      expect(global.core.setFailed).toHaveBeenCalled();
    }

    // 4. Read-only 403 on a non-pull_request run still fails hard (both on branch creation and on push).
    {
      const emptyRemote = bareRemote();
      const gh = fakeGitHub(emptyRemote);
      gh.rest.git.createCommit = async () => {
        throw restReadOnly;
      };
      await expect(save(emptyRemote, 1, "success", { github: gh })).rejects.toThrow(/Resource not accessible by integration/);
    }
    {
      const remote = bareRemote();
      await save(remote, 1, "success");
      global.core.setFailed.mockClear();
      await save(remote, 2, "success", {
        push: async () => {
          throw restReadOnly;
        },
      });
      expect(global.core.setFailed).toHaveBeenCalled();
    }
  });
});

describe("routing history under concurrent writers", () => {
  it("counts each of 100 concurrent runs exactly once when every writer re-applies to the newest files", () => {
    // Each writer reads the branch, applies its run and commits only if the branch has not moved; otherwise it re-reads and re-applies.
    let random = 7;
    const next = () => (random = (random * 1103515245 + 12345) % 2147483648) / 2147483648;
    let branch = { state: emptyState("triage"), runs: [] };
    const writers = Array.from({ length: 100 }, (_, index) => ({ number: index + 1, read: null }));
    const pending = new Set(writers);
    for (const writer of writers) writer.read = branch;
    while (pending.size > 0) {
      const ready = [...pending];
      const writer = ready[Math.floor(next() * ready.length)];
      const run = {
        workflow: "triage",
        run: { id: String(writer.number), number: writer.number, attempt: 1 },
        at: new Date(Date.UTC(2026, 10, 24, 10, 0, writer.number)).toISOString().replace(/\.\d{3}Z$/, "Z"),
        generation: "g1",
        scope: "copilot/cost/shared",
        observation: { outcome: "success" },
        pair: PAIR,
        cost: { credits: 1, model_credits: 1, tokens: null },
        receipt: ordinaryReceipt(writer.number, { generation: "g1" }),
      };
      const result = applyRun(writer.read.state, writer.read.runs, run);
      if (writer.read === branch) {
        branch = { state: result.state, runs: trimRuns([...branch.runs, ...result.lines]) };
        pending.delete(writer);
      } else {
        writer.read = branch;
      }
      // Other writers keep reading whatever head they last saw.
      if (next() < 0.3) for (const other of pending) other.read = branch;
    }
    expect(branch.runs.map(line => line.run).sort((a, b) => a - b)).toEqual(writers.map(writer => String(writer.number)));
    expect(branch.runs.every(line => line.counted)).toBe(true);
    expect(branch.state.scopes["copilot/cost/shared"].seq).toBe(100);
    // The pair keeps its newest 50 outcomes.
    expect(branch.state.scopes["copilot/cost/shared"].pairs[PAIR].history.map(entry => entry[0])).toEqual(Array.from({ length: 50 }, (_, index) => index + 51));
  });
});

describe("routing history writer parity between full agent artifact and fallback-only recovery", () => {
  const { persistUpstreamErrorFallback } = req("./parse_token_usage.cjs");
  const { persistRoutingRefusalIndicator } = req("./log_parser_bootstrap.cjs");
  const PROXY_LOGS = "sandbox/firewall/logs/api-proxy-logs";
  const LAYOUTS = ["sandbox/firewall/logs/api-proxy-logs", "sandbox/firewall/audit/api-proxy-logs", "sandbox/firewall-audit-logs/api-proxy-logs"];

  /**
   * Read the first adaptive-selection receipt across the three firewall log layouts,
   * matching the precedence used for token-usage and model-routing logs.
   * @param {string} dir
   */
  function readAdaptiveReceipt(dir) {
    for (const layout of LAYOUTS) {
      const file = path.join(dir, layout, "adaptive-selection.jsonl");
      if (fs.existsSync(file)) return [...readJsonlFile(file, { strict: true })][0] ?? null;
    }
    return null;
  }

  /**
   * Prepare paired full-artifact and fallback-only run directories from the real routed fixture,
   * then publish `usage/aw_session.jsonl` for each so both can be fed to the routing history writer.
   */
  function buildParitySessions({ layout = PROXY_LOGS, agentResult = "failure", agentOutput, upstreamError, sessionEvents = [], agentExecution, receipt }) {
    const source = fixtures.runDir(fixtures.RUNS.routed.id);
    const awInfo = fixtures.awInfo(fixtures.RUNS.routed.id);
    const subAgentModels = awInfo.sub_agent_models;
    const fullDir = fs.mkdtempSync(path.join(root, "full-"));
    const fallbackDir = fs.mkdtempSync(path.join(root, "fallback-"));
    for (const dir of [fullDir, fallbackDir]) {
      fs.writeFileSync(path.join(dir, "aw_info.json"), JSON.stringify(awInfo));
      fs.writeFileSync(path.join(dir, "agent_output.json"), JSON.stringify(agentOutput));
      fs.mkdirSync(path.join(dir, layout), { recursive: true });
      for (const name of ["token-usage.jsonl", "model-routing.jsonl"]) {
        fs.copyFileSync(path.join(source, PROXY_LOGS, name), path.join(dir, layout, name));
      }
      if (receipt) {
        fs.writeFileSync(path.join(dir, layout, "adaptive-selection.jsonl"), JSON.stringify(receipt) + "\n");
      }
    }
    if (upstreamError) {
      fs.writeFileSync(path.join(fullDir, layout, "upstream-errors.jsonl"), JSON.stringify(upstreamError) + "\n");
    }
    if (sessionEvents.length > 0) {
      fs.writeFileSync(path.join(fullDir, "agent-session.jsonl"), sessionEvents.map(e => JSON.stringify(e)).join("\n") + "\n");
    }
    if (agentExecution) {
      fs.writeFileSync(path.join(fullDir, "agent-errors.jsonl"), JSON.stringify({ type: "agent.execution", data: agentExecution }) + "\n");
    }
    persistUpstreamErrorFallback(fullDir);
    persistRoutingRefusalIndicator(fullDir, sessionEvents);
    for (const rel of ["agent-errors.jsonl", "agent/upstream-errors-fallback.jsonl", "agent/routing-refusal.json"]) {
      const src = path.join(fullDir, rel);
      if (fs.existsSync(src)) {
        fs.mkdirSync(path.join(fallbackDir, path.dirname(rel)), { recursive: true });
        fs.copyFileSync(src, path.join(fallbackDir, rel));
      }
    }
    const jobResults = JSON.stringify({ activation: { result: "success" }, agent: { result: agentResult } });
    const fullSessionPath = path.join(fullDir, "usage/aw_session.jsonl");
    const fallbackSessionPath = path.join(fallbackDir, "usage/aw_session.jsonl");
    writeUnifiedSession({ rootDir: fullDir, outputPath: fullSessionPath, warn: () => {}, dailyAIC: {}, admission: {}, jobDurations: {}, jobResults, routingObservation: true });
    writeUnifiedSession({ rootDir: fallbackDir, outputPath: fallbackSessionPath, warn: () => {}, dailyAIC: {}, admission: {}, jobDurations: {}, jobResults, routingObservation: true });
    const fullEvents = [...readJsonlFile(fullSessionPath, { strict: true })];
    const fallbackEvents = [...readJsonlFile(fallbackSessionPath, { strict: true })];
    return { fullDir, fallbackDir, fullSessionPath, fallbackSessionPath, fullEvents, fallbackEvents, subAgentModels };
  }

  const mainRequest = [...readJsonlFile(path.join(fixtures.runDir(fixtures.RUNS.routed.id), PROXY_LOGS, "token-usage.jsonl"), { strict: true })].find(record => !record.purpose && record.model === "gpt-5.6-luna").request_id;

  it.each(["complete", "malformed errors", "outage"])("grades an exit-1 cutoff from the full session unless an outage takes precedence (%s)", async scenario => {
    const outage = scenario === "outage";
    const pair = "github-copilot/gpt-5.6-luna@max";
    const { fullDir, fullSessionPath, fallbackEvents } = buildParitySessions({
      receipt: ordinaryReceipt(9001, { pair }),
      agentExecution: { categories: [], errorTypes: [], errorCodes: [], exitCode: 1 },
      agentOutput: { items: [{ type: "report_incomplete", reason: "engine_driver_failure" }], errors: [], collectorFailureCause: "driver_crash", collectorDriverExitCode: 1 },
      sessionEvents: [
        { type: "context.inference", data: { callId: "b", agentId: "main", purpose: "task", usage: { outputTokens: 16000 } } },
        { type: "assistant.message", data: { apiCallId: "b", content: "" } },
      ],
      upstreamError: outage ? { event: "UPSTREAM_ERROR_RESPONSE", request_id: mainRequest, status: 503 } : undefined,
    });
    if (!outage) expect(sessionEvidence(fallbackEvents).observation).toEqual({ outcome: "skip", reason: "unknown_evidence" });
    if (scenario === "malformed errors") fs.appendFileSync(path.join(fullDir, "agent-errors.jsonl"), "{invalid\n");
    fs.mkdirSync(path.join(fullDir, "evals"), { recursive: true });
    fs.writeFileSync(path.join(fullDir, "evals/evals.jsonl"), JSON.stringify({ id: "routing_environment", answer: "NO", runid: "9001", run_attempt: 1 }) + "\n");
    const jobResults = JSON.stringify({ agent: { result: "failure" } });
    writeUnifiedSession({ rootDir: fullDir, outputPath: fullSessionPath, jobResults, executionIdentity: { runId: "9001", runAttempt: 1 }, routingObservation: true });
    const remote = bareRemote();
    await save(remote, 1, null, { session: fullSessionPath });
    const expected = outage ? { outcome: "skip", counted: false, note: "infrastructure" } : { outcome: "failure", counted: true, note: null, environment: "NO" };
    expect(remoteRuns(remote)).toMatchObject([{ pair, unexplained: false, ...expected }]);
  });

  it.each([
    {
      name: "report_incomplete with AWF-only HTTP 429",
      agentResult: "failure",
      agentOutput: { items: [{ type: "report_incomplete" }], errors: [] },
      upstreamError: { event: "UPSTREAM_ERROR_RESPONSE", request_id: mainRequest, status: 429, response_body: "Too Many Requests" },
      expectedObservation: { outcome: "skip", reason: "rate_limited" },
      expectedLine: { outcome: "skip", counted: false, note: "rate_limited" },
    },
    {
      name: "failed agent with no terminal output and AWF-only HTTP 503",
      agentResult: "failure",
      agentOutput: { items: [], errors: [] },
      upstreamError: { event: "UPSTREAM_ERROR_RESPONSE", request_id: mainRequest, status: 503, response_body: "Service Unavailable" },
      expectedObservation: { outcome: "skip", reason: "infrastructure" },
      expectedLine: { outcome: "skip", counted: false, note: "infrastructure" },
    },
    {
      name: "failed agent with no terminal output and main-agent assistant.refusal",
      agentResult: "failure",
      agentOutput: { items: [], errors: [] },
      sessionEvents: [{ type: "assistant.refusal", data: { reason: "content_filter", content: "Refused" } }],
      expectedObservation: { outcome: "failure" },
      expectedLine: { outcome: "failure", counted: false, note: "no_verdict" },
    },
    {
      name: "failed agent with agentic_engine_timeout in agent-errors.jsonl",
      agentResult: "failure",
      agentOutput: { items: [], errors: [] },
      agentExecution: { categories: ["agentic_engine_timeout"], errorCodes: [], errorTypes: [], exitCode: 124 },
      expectedObservation: { outcome: "skip", reason: "infrastructure" },
      expectedLine: { outcome: "skip", counted: false, note: "infrastructure" },
    },
    {
      name: "successful routed run",
      agentResult: "success",
      agentOutput: { items: [{ type: "create_issue" }], errors: [] },
      expectedObservation: { outcome: "success" },
      expectedLine: { outcome: "success", counted: true, note: null },
    },
  ])("produces identical verdicts and runs.jsonl rows for $name", async scenario => {
    const receipt = ordinaryReceipt(9042, { pair: "github-copilot/gpt-5.6-luna@max" });
    const { fullSessionPath, fallbackSessionPath, fullEvents, fallbackEvents, subAgentModels } = buildParitySessions({ ...scenario, receipt });
    const fullEvidence = sessionEvidence(fullEvents, subAgentModels);
    const fallbackEvidence = sessionEvidence(fallbackEvents, subAgentModels);
    expect(fullEvidence.observation).toEqual(scenario.expectedObservation);
    expect(fallbackEvidence.observation).toEqual(fullEvidence.observation);
    expect(fallbackEvidence.pair).toBe(fullEvidence.pair);
    expect(fallbackEvidence.cost).toEqual(fullEvidence.cost);

    const runWriter = async sessionFile => {
      const remote = bareRemote();
      const workspaceDir = fs.mkdtempSync(path.join(root, "writer-ws-"));
      await main({
        env: {
          GH_AW_ROUTING_WORKFLOW: "triage",
          GH_AW_ROUTING_GENERATION: GENERATION,
          GH_AW_ROUTING_ENGINE: "copilot",
          GH_AW_ROUTING_GOAL: "cost",
          GH_AW_ROUTING_LEVEL: "",
          GH_AW_ROUTING_SESSION_FILE: sessionFile,
          GH_AW_INFO_SUB_AGENT_MODELS: JSON.stringify(subAgentModels),
          GITHUB_RUN_ATTEMPT: "1",
          GITHUB_WORKFLOW_REF: "octo/demo/.github/workflows/triage.lock.yml@refs/heads/main",
          GH_TOKEN: "test-token",
          GITHUB_SERVER_URL: "https://github.com",
        },
        context: { repo: { owner: "octo", repo: "demo" }, runId: 9042, runNumber: 42, payload: { repository: { default_branch: "main" } } },
        github: fakeGitHub(remote, { runs: [paginationRun(42)] }),
        workspaceDir,
        remoteUrl: remote,
        pushSignedCommitsFn: signedPush(remote),
        execGetExecOutput: lsRemote,
        sleepFn: async () => {},
      });
      return remoteRuns(remote);
    };

    vi.useFakeTimers({ toFake: ["Date"] });
    vi.setSystemTime(new Date("2026-11-25T10:00:00Z"));
    const fullRows = await runWriter(fullSessionPath);
    const fallbackRows = await runWriter(fallbackSessionPath);
    expect(fullRows).toHaveLength(1);
    expect(fullRows[0]).toMatchObject(scenario.expectedLine);
    expect(fallbackRows).toEqual(fullRows);
  });

  // Live-mode receipt projection into usage/aw_session.jsonl lands in AW-3; this verifies
  // that fallback archive preservation of adaptive-selection.jsonl across all three firewall
  // layouts feeds identical observations and bound receipts into the routing_history reducer.
  it.each(LAYOUTS)("preserves adaptive-selection.jsonl in fallback recovery for live-mode reducer parity across %s", layout => {
    const boundReceipt = {
      event: "adaptive_selection",
      v: 2,
      workflow: "triage",
      run: { id: "9042", attempt: 1 },
      generation: GENERATION,
      mode: "live",
      scope: "copilot/cost/shared",
      role: "test",
      selected: "github-copilot/gpt-5.6-luna@max",
      incumbent: { before: PAIR, after: PAIR },
    };
    const scenarios = [
      {
        agentResult: "success",
        agentOutput: { items: [{ type: "create_issue" }], errors: [] },
        expectedLine: { mode: "live", role: "test", outcome: "success", counted: true, note: null },
      },
      {
        agentResult: "failure",
        agentOutput: { items: [{ type: "report_incomplete" }], errors: [] },
        upstreamError: { event: "UPSTREAM_ERROR_RESPONSE", request_id: mainRequest, status: 429, response_body: "Too Many Requests" },
        expectedLine: { mode: "live", role: "test", outcome: "skip", counted: false, note: "rate_limited" },
      },
      {
        agentResult: "failure",
        agentOutput: { items: [], errors: [] },
        sessionEvents: [{ type: "assistant.refusal", data: { reason: "content_filter", content: "Refused" } }],
        expectedLine: { mode: "live", role: "test", outcome: "failure", counted: false, note: "no_verdict" },
      },
    ];

    for (const scenario of scenarios) {
      const { fullDir, fallbackDir, fullEvents, fallbackEvents, subAgentModels } = buildParitySessions({ ...scenario, layout, receipt: boundReceipt });
      const applyFor = (dir, events) => {
        const ev = sessionEvidence(events, subAgentModels);
        return applyRun(emptyState("triage"), [], {
          workflow: "triage",
          run: { id: "9042", number: 42, attempt: 1 },
          at: "2026-11-27T12:00:00Z",
          generation: GENERATION,
          scope: "copilot/cost/shared",
          observation: ev.observation,
          pair: ev.pair,
          cost: ev.cost,
          receipt: readAdaptiveReceipt(dir),
          prepare: { explore_allowed: true },
        });
      };
      const fullResult = applyFor(fullDir, fullEvents);
      const fallbackResult = applyFor(fallbackDir, fallbackEvents);
      expect(fullResult.lines).toHaveLength(1);
      expect(fullResult.lines[0]).toMatchObject(scenario.expectedLine);
      expect(fallbackResult.lines).toEqual(fullResult.lines);
      expect(fallbackResult.state).toEqual(fullResult.state);
    }

    // Confirm omitting adaptive-selection.jsonl reproduces receipt_missing and unexplained +1.
    const { fallbackDir, fallbackEvents, subAgentModels } = buildParitySessions({
      layout,
      agentResult: "success",
      agentOutput: { items: [{ type: "create_issue" }], errors: [] },
    });
    const ev = sessionEvidence(fallbackEvents, subAgentModels);
    const missing = applyRun(emptyState("triage"), [], {
      workflow: "triage",
      run: { id: "9042", number: 42, attempt: 1 },
      at: "2026-11-27T12:00:00Z",
      generation: GENERATION,
      scope: "copilot/cost/shared",
      observation: ev.observation,
      pair: ev.pair,
      cost: ev.cost,
      receipt: readAdaptiveReceipt(fallbackDir),
      prepare: { explore_allowed: true },
    });
    expect(missing.lines[0]).toMatchObject({ counted: false, note: "receipt_missing" });
    expect(missing.state.unexplained).toBe(1);
  });

  it.each(["firewall.adaptive_routing", "firewall.routing_learning"])("reads a bounded %s receipt only from protected logs", type => {
    const receipt = {
      type,
      data: { role: "serve", exploreAllowed: false, reason: "not an identifier", detail: "omitted", concurrency: { turn: false, inFlight: 0, capacity: 0, detail: "omitted" } },
      provenance: { component: "firewall", phase: "agent", path: "sandbox/firewall/logs/api-proxy-logs/adaptive-selection.jsonl" },
    };
    expect(sessionEvidence([receipt]).receipt).toEqual({ role: "serve", exploreAllowed: false, explore_allowed: false, concurrency: { turn: false, in_flight: 0, capacity: 0 } });
    expect(sessionEvidence([{ ...receipt, provenance: { ...receipt.provenance, path: "sandbox/firewall-audit-logs/api-proxy-logs/adaptive-selection.jsonl" } }]).receipt).toBeUndefined();
  });

  it("extracts firewall.adaptive_routing receipts from unified sessions and formats live run summaries", () => {
    const events = [
      {
        type: "firewall.model_routing",
        data: { stage: "selection", selectedProvider: "copilot", wireModel: "model-a", selectedEffort: "high", selectionSource: "router" },
        provenance: { component: "firewall", phase: "agent" },
      },
      {
        type: "firewall.model_routing",
        data: { stage: "request", requestId: "r1", routed: "as_selected", requestedModel: "model-a", provider: "copilot" },
        provenance: { component: "firewall", phase: "agent" },
      },
      {
        type: "firewall.token_usage",
        data: { requestId: "r1", provider: "copilot", aic: 15.3, usage: { inputTokens: 100, cacheReadInputTokens: 0, cacheCreationInputTokens: 0, outputTokens: 20 } },
        provenance: { component: "firewall", phase: "agent" },
      },
      {
        type: "firewall.adaptive_routing",
        data: {
          v: 2,
          workflow: "triage",
          run: { id: "9042", attempt: 1 },
          generation: GENERATION,
          mode: "live",
          scope: "copilot/cost/shared",
          role: "test",
          exploreAllowed: true,
          selected: "github-copilot/model-a@high",
          ordinary: "github-copilot/model-b@high",
          would: null,
          incumbent: { before: "github-copilot/model-b@high", after: "github-copilot/model-b@high" },
          costs: {
            "github-copilot/model-b@high": { credits: 28, basis: "measured" },
            "github-copilot/model-a@high": { credits: 12, basis: "estimated" },
          },
          concurrency: { turn: true, in_flight: 0, capacity: 1 },
          reason: "challenger_hopeful_clears_need",
        },
        provenance: { component: "firewall", phase: "agent", path: "sandbox/firewall/logs/api-proxy-logs/adaptive-selection.jsonl" },
      },
      {
        type: "routing.observation",
        data: { outcome: "success" },
        provenance: { component: "collector", phase: "conclusion" },
      },
    ];
    const ev = sessionEvidence(events);
    expect(ev.receipt).toMatchObject({ role: "test", explore_allowed: true, reason: "challenger_hopeful_clears_need" });
    const summaryInfo = {
      runId: "9042",
      branch: BRANCH,
      own: { pair: "github-copilot/model-a@high", outcome: "success", counted: true, note: null },
      evidence: ev,
      config: { exploreReason: "clear" },
      anomalies: ["incumbent switched github-copilot/model-b@high -> github-copilot/model-a@high"],
    };
    const summary = formatRunSummary(summaryInfo);
    expect(summary).toContain("ordinary: `github-copilot/model-b@high`");
    expect(summary).toContain("selected: `github-copilot/model-a@high`");
    expect(summary).toContain("actual: `github-copilot/model-a@high`");
    expect(summary).toContain("estimated 12 credits at selection");
    expect(summary).toContain("15.3 actually spent");
    expect(summary).toContain("Transitions and anomalies:");

    const overlappingSummary = (input, extra = []) => formatRunSummary({ ...summaryInfo, evidence: sessionEvidence([...input, ...extra], [{ model: "small", patterns: ["model-*"] }]) });
    const [selection, request, usage, receipt, verdict] = events;
    expect(overlappingSummary(events)).toContain("actual: `github-copilot/model-a@high`");
    expect(overlappingSummary([selection, request, receipt, verdict])).toContain("actual: unknown");
    expect(overlappingSummary(events, [{ ...request, data: { ...request.data, requestedEffort: "low" } }])).toContain("actual: unknown");
    expect(overlappingSummary([selection, { ...request, data: { ...request.data, status: 400, errorSource: "awf" } }, usage, receipt, verdict])).toContain("actual: unknown");
    expect(overlappingSummary(events, [{ ...usage, data: { ...usage.data, status: 429 } }])).toContain("actual: unknown");
    expect(overlappingSummary(events, [{ ...usage, data: { ...usage.data, model: "model-b", status: 200 } }])).toContain("actual: `github-copilot/model-a@high`");
    expect(overlappingSummary(events, [{ ...usage, data: { ...usage.data, modelFallback: { model: "model-b", reason: "model_not_supported" }, status: 200 } }])).toContain("actual: unknown");
    expect(overlappingSummary([selection, { ...request, data: { ...request.data, modelFallback: { model: "model-b", reason: "model_not_supported" } } }, usage, receipt, verdict])).toContain("actual: unknown");
    expect(overlappingSummary(events, [{ ...usage, data: { ...usage.data, provider: "anthropic", status: 200 } }])).toContain("actual: unknown");

    const secondRequest = { ...request, data: { ...request.data, requestId: "r2" } };
    const secondUsage = { ...usage, data: { ...usage.data, requestId: "r2" } };
    expect(overlappingSummary(events, [secondRequest, secondUsage])).toContain("actual: `github-copilot/model-a@high`");
    expect(overlappingSummary(events, [{ ...secondRequest, data: { ...secondRequest.data, modelFallback: {} } }])).toContain("actual: unknown");
    expect(overlappingSummary(events, [secondRequest, { ...secondRequest, data: { ...secondRequest.data, modelFallback: {} } }])).toContain("actual: unknown");
    expect(overlappingSummary(events, [{ ...secondUsage, data: { ...secondUsage.data, requestId: undefined, modelFallback: {} } }])).toContain("actual: unknown");
    expect(overlappingSummary(events, [secondRequest, { ...secondUsage, data: { ...secondUsage.data, modelFallback: {} } }])).toContain("actual: unknown");
    expect(overlappingSummary(events, [secondRequest, { ...secondUsage, data: { ...secondUsage.data, provider: "anthropic" } }])).toContain("actual: unknown");

    // Rejects spoofed receipt from agent-writable sandbox/firewall-audit-logs and displays actual pair & bill on pair_mismatch with empty costs.
    const mismatchEvents = [
      { type: "firewall.model_routing", data: { stage: "selection", selectedProvider: "copilot", wireModel: "model-a", selectedEffort: "high" }, provenance: { component: "firewall", phase: "agent" } },
      {
        type: "firewall.model_routing",
        data: { stage: "request", requestId: "r1", provider: "copilot", routed: "deviated", deviations: ["model"], requestedModel: "model-b", requestedEffort: "low" },
        provenance: { component: "firewall", phase: "agent" },
      },
      {
        type: "firewall.token_usage",
        data: { requestId: "r1", provider: "copilot", aic: 15.3, usage: { inputTokens: 100, cacheReadInputTokens: 0, cacheCreationInputTokens: 0, outputTokens: 20 } },
        provenance: { component: "firewall", phase: "agent" },
      },
      {
        type: "firewall.adaptive_routing",
        data: { v: 2, workflow: "triage", run: { id: "9042", attempt: 1 }, mode: "live", role: "test", selected: "github-copilot/model-a@high" },
        provenance: { component: "firewall", phase: "agent", path: "sandbox/firewall-audit-logs/api-proxy-logs/adaptive-selection.jsonl" },
      },
      { type: "routing.observation", data: { outcome: "skip", reason: "pair_mismatch" }, provenance: { component: "collector", phase: "conclusion" } },
    ];
    const mismatchEv = sessionEvidence(mismatchEvents);
    expect(mismatchEv.receipt).toBeUndefined();
    expect(mismatchEv.actualPair).toBe("github-copilot/model-b@low");
    const mismatchSummary = formatRunSummary({
      runId: "9042",
      branch: BRANCH,
      own: { pair: "github-copilot/model-a@high", outcome: "skip", counted: false, note: "pair_mismatch" },
      evidence: { ...mismatchEv, receipt: { ordinary: "github-copilot/model-a@high", selected: "github-copilot/model-a@high", role: "ordinary", reason: "router_fallback", costs: {} } },
      config: { exploreReason: "clear" },
      anomalies: [],
    });
    expect(mismatchSummary).toContain("actual: `github-copilot/model-b@low`");
    expect(mismatchSummary).toContain("Actual bill: 15.3 actually spent.");

    const noReceiptSummary = formatRunSummary({
      runId: "9042",
      branch: BRANCH,
      own: { pair: "github-copilot/model-a@high", outcome: "success", counted: false, note: "receipt_missing" },
      evidence: { observation: { outcome: "success" }, pair: "github-copilot/model-a@high", cost: { credits: 4.5, model_credits: 4.5, tokens: null } },
      config: { exploreReason: "state_unreadable" },
      anomalies: [],
    });
    expect(noReceiptSummary).toContain("Prepare exploration: `state_unreadable`.");
    expect(noReceiptSummary).toContain("Actual bill: 4.5 actually spent.");

    // A guard-rejected deviated request (no token_usage entry) followed by a served selected request
    // must NOT be reported as the actual model that ran.
    const rejectedDevEvents = [
      { type: "firewall.model_routing", data: { stage: "selection", selectedProvider: "copilot", wireModel: "model-a", selectedEffort: "high" }, provenance: { component: "firewall", phase: "agent" } },
      {
        type: "firewall.model_routing",
        data: { stage: "request", requestId: "r-rej", provider: "copilot", routed: "deviated", deviations: ["model"], requestedModel: "model-b", requestedEffort: "low" },
        provenance: { component: "firewall", phase: "agent" },
      },
      {
        type: "firewall.model_routing",
        data: { stage: "request", requestId: "r-ok", provider: "copilot", routed: "as_selected", requestedModel: "model-a", requestedEffort: "high" },
        provenance: { component: "firewall", phase: "agent" },
      },
      {
        type: "firewall.token_usage",
        data: { requestId: "r-ok", provider: "copilot", aic: 9.0, usage: { inputTokens: 100, cacheReadInputTokens: 0, cacheCreationInputTokens: 0, outputTokens: 20 } },
        provenance: { component: "firewall", phase: "agent" },
      },
      { type: "routing.observation", data: { outcome: "success" }, provenance: { component: "collector", phase: "conclusion" } },
    ];
    expect(sessionEvidence(rejectedDevEvents).actualPair).toBeUndefined();

    // A deviated request with no matching token_usage (empty usage) must NOT be reported as served.
    const unservedDevEvents = [
      { type: "firewall.model_routing", data: { stage: "selection", selectedProvider: "copilot", wireModel: "model-a", selectedEffort: "high" }, provenance: { component: "firewall", phase: "agent" } },
      {
        type: "firewall.model_routing",
        data: { stage: "request", requestId: "r-unserved", provider: "copilot", routed: "deviated", deviations: ["model"], requestedModel: "model-b", requestedEffort: "low" },
        provenance: { component: "firewall", phase: "agent" },
      },
      { type: "routing.observation", data: { outcome: "skip", reason: "pair_mismatch" }, provenance: { component: "collector", phase: "conclusion" } },
    ];
    expect(sessionEvidence(unservedDevEvents).actualPair).toBeUndefined();
    expect(sessionEvidence(unservedDevEvents).servedSelected).toBeUndefined();
    const unknownActualSummary = formatRunSummary({
      runId: "9042",
      branch: BRANCH,
      own: { pair: "github-copilot/model-a@high", outcome: "skip", counted: false, note: "pair_mismatch" },
      evidence: { ...sessionEvidence(unservedDevEvents), receipt: { ordinary: "github-copilot/model-a@high", selected: "github-copilot/model-a@high", role: "serve", reason: "no_challenger", costs: {} } },
      config: { exploreReason: "clear" },
      anomalies: [],
    });
    expect(unknownActualSummary).toContain("actual: unknown");

    // A local AWF effort rejection (outcome: "failed", status: 400, errorSource: "awf") with no usage
    // records must NOT be reported as the actual model that ran.
    const localFailEvents = [
      { type: "firewall.model_routing", data: { stage: "selection", selectedProvider: "copilot", wireModel: "model-a", selectedEffort: "low" }, provenance: { component: "firewall", phase: "agent" } },
      {
        type: "firewall.model_routing",
        data: { stage: "request", requestId: "r-local", provider: "copilot", routed: "deviated", deviations: ["effort"], requestedModel: "model-a", requestedEffort: "high", outcome: "failed", status: 400, errorSource: "awf" },
        provenance: { component: "firewall", phase: "agent" },
      },
      { type: "routing.observation", data: { outcome: "skip", reason: "pair_mismatch" }, provenance: { component: "collector", phase: "conclusion" } },
    ];
    expect(sessionEvidence(localFailEvents).actualPair).toBeUndefined();
  });

  it("returns cleanly without writing when GH_AW_ROUTING_ENABLED=false", async () => {
    const githubClient = { rest: { repos: { get: vi.fn() }, git: { createCommit: vi.fn() } } };
    await main({
      github: githubClient,
      context: { repo: { owner: "octo", repo: "demo" }, runId: 9042, runNumber: 42, payload: { repository: { default_branch: "main" } } },
      env: {
        GH_AW_ROUTING_WORKFLOW: "triage",
        GH_AW_ROUTING_GENERATION: GENERATION,
        GH_AW_ROUTING_ENGINE: "copilot",
        GH_AW_ROUTING_GOAL: "cost",
        GH_AW_ROUTING_ENABLED: "false",
      },
    });
    expect(githubClient.rest.git.createCommit).not.toHaveBeenCalled();
  });

  it("rejects a malformed v3 envelope without recommending a reset", () => {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), "aw3-badstate-"));
    try {
      fs.writeFileSync(path.join(dir, "state.json"), JSON.stringify({ ...emptyState("triage"), scopes: [] }));
      expect(() => readHistory(dir, "triage")).toThrow(/invalid v3 state\.json for triage; inspect the routing history branch or restore a known-good state$/);
    } finally {
      fs.rmSync(dir, { recursive: true, force: true });
    }
  });

  it("rejects a persisted state.json with a malformed generation hash", () => {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), "aw3-badgen-"));
    try {
      fs.writeFileSync(path.join(dir, "state.json"), JSON.stringify({ ...emptyState("triage"), generation: { hash: "", since_run: 1 }, unexplained: 2 }));
      expect(() => readHistory(dir, "triage")).toThrow(/invalid generation fence/i);
    } finally {
      fs.rmSync(dir, { recursive: true, force: true });
    }
  });

  it("rejects v2 history on initial read without mutating the branch", async () => {
    const remote = bareRemote();
    const v2State = { v: 2, workflow: "triage", scopes: {} };
    const oldV2Run = {
      run: "9100",
      number: 100,
      attempt: 1,
      at: "2026-11-20T00:00:00Z",
      generation: GENERATION,
      scope: "copilot/cost/shared",
      mode: "live",
      role: "serve",
      pair: "github-copilot/model-b@high",
      outcome: "success",
      credits: 20,
      counted: true,
      note: null,
    };
    seedHistory(remote, v2State, [oldV2Run]);
    const headBefore = remoteHead(remote);
    const push = vi.fn();
    await expect(save(remote, 101, "success", { github: fakeGitHub(remote), exploreAllowed: false, push })).rejects.toThrow(
      /unsupported routing history version 2 \(expected v3\) for triage; inspect the routing history branch or update gh aw/
    );
    expect(push).not.toHaveBeenCalled();
    expect(remoteHead(remote)).toBe(headBefore);
    expect(remoteState(remote)).toEqual(v2State);
    expect(remoteRuns(remote)).toEqual([oldV2Run]);
  });

  it.each([
    {
      label: "retired unexplained_window.unverified",
      window: { runs: [98, 99, 100], charged: [99], unverified: [97] },
      error: /retired unexplained_window\.unverified; invalid v3 state\.json for triage; inspect the routing history branch or restore a known-good state$/,
    },
    {
      label: "a malformed charge window",
      window: MALFORMED_CHARGE_WINDOW,
      error: /invalid unexplained_window; invalid v3 state\.json for triage; inspect the routing history branch or restore a known-good state$/,
    },
  ])("rejects $label on initial read without mutating the branch", async ({ window, error }) => {
    const remote = bareRemote();
    const invalidState = {
      ...emptyState("triage"),
      generation: { hash: GENERATION, since_run: 1 },
      last_run: 100,
      reconciled_through: 100,
      unresolved_runs: [],
      unexplained: 2,
      unexplained_window: window,
    };
    seedHistory(remote, invalidState, []);
    const headBefore = remoteHead(remote);
    const push = vi.fn(signedPush(remote));
    await expect(save(remote, 101, "success", { github: fakeGitHub(remote), exploreAllowed: false, push })).rejects.toThrow(error);
    expect(push).not.toHaveBeenCalled();
    expect(remoteHead(remote)).toBe(headBefore);
    expect(remoteState(remote)).toEqual(invalidState);
  });

  it.each([
    ["over the 50-entry read bound", { unexplained_window: { runs: Array.from({ length: 51 }, (_, i) => 50 + i), charged: [] } }],
    ["duplicate run numbers", { unexplained_window: { runs: [98, 99, 99, 100], charged: [] } }],
    ["a charge outside the window", { unexplained_window: { runs: [99, 100], charged: [97] } }],
    ["a non-integer reset fence", { reset_after_run: "9", unexplained_window: { runs: [99, 100], charged: [] } }],
  ])("fails closed on a persisted unexplained_window with %s without mutating the branch", async (_name, patch) => {
    const remote = bareRemote();
    const badState = { ...emptyState("triage"), generation: { hash: GENERATION, since_run: 1 }, last_run: 100, reconciled_through: 100, unresolved_runs: [], unexplained: 0, ...patch };
    seedHistory(remote, badState, []);
    const headBefore = remoteHead(remote);
    const push = vi.fn();
    await expect(save(remote, 101, "success", { github: fakeGitHub(remote), exploreAllowed: false, push })).rejects.toThrow(/invalid unexplained_window; invalid v3 state\.json for triage/);
    expect(push).not.toHaveBeenCalled();
    expect(remoteHead(remote)).toBe(headBefore);
    expect(remoteState(remote)).toEqual(badState);
  });

  it.each([
    {
      label: "v2 history",
      state: { v: 2, workflow: "triage", scopes: {} },
      error: "unsupported routing history version 2 (expected v3) for triage; inspect the routing history branch or update gh aw",
    },
    {
      label: "a malformed charge window",
      state: { ...emptyState("triage"), generation: { hash: GENERATION, since_run: 1 }, last_run: 100, unexplained: 2, unexplained_window: MALFORMED_CHARGE_WINDOW },
      error: "invalid unexplained_window; invalid v3 state.json for triage; inspect the routing history branch or restore a known-good state",
    },
  ])("rejects $label during push-conflict retry without overwriting it", async ({ state, error }) => {
    const remote = bareRemote();
    const previousRun = {
      run: "9100",
      number: 100,
      attempt: 1,
      at: "2026-11-20T00:00:00Z",
      generation: GENERATION,
      scope: "copilot/cost/shared",
      mode: "live",
      role: "serve",
      pair: "github-copilot/model-b@high",
      outcome: "success",
      credits: 20,
      counted: true,
      note: null,
    };
    let conflictingHead = "";
    const conflictPush = vi.fn(signedPush(remote)).mockImplementationOnce(async () => {
      const dir = fs.mkdtempSync(path.join(root, "invalid-state-race-"));
      execFileSync("git", ["clone", "--quiet", "--branch", BRANCH, remote, dir]);
      git(dir, "config", "user.name", "seed");
      git(dir, "config", "user.email", "seed@example.com");
      fs.writeFileSync(path.join(dir, "state.json"), `${JSON.stringify(state)}\n`);
      fs.writeFileSync(path.join(dir, "runs.jsonl"), `${JSON.stringify(previousRun)}\n`);
      git(dir, "add", "--", "state.json", "runs.jsonl");
      git(dir, "commit", "-m", "Land invalid history");
      git(dir, "push", "--quiet", remote, `HEAD:refs/heads/${BRANCH}`);
      conflictingHead = remoteHead(remote);
      throw new Error("422 Reference cannot be updated (push conflict)");
    });
    global.core.setFailed.mockClear();
    await save(remote, 101, "success", { github: fakeGitHub(remote), exploreAllowed: false, push: conflictPush });
    expect(conflictPush).toHaveBeenCalledTimes(1);
    expect(global.core.setFailed).toHaveBeenCalledWith(expect.stringContaining(error));
    expect(global.core.setFailed.mock.calls[0][0]).not.toContain("gh aw routing reset");
    expect(remoteHead(remote)).toBe(conflictingHead);
    expect(remoteState(remote)).toEqual(state);
    expect(remoteRuns(remote)).toEqual([previousRun]);
  });

  it("rechecks last_ok after a push-conflict retry before persisting an incumbent promotion", async () => {
    const remote = bareRemote();
    const MODEL_B = "github-copilot/model-b@high";
    const mkSession = (runNum, model, outcome, receipt) => {
      const file = path.join(root, `retry-lastok-${runNum}.jsonl`);
      fs.writeFileSync(
        file,
        [
          { type: "firewall.model_routing", data: { stage: "selection", selectedProvider: "copilot", wireModel: model, selectedEffort: "high" }, provenance: { component: "firewall", phase: "agent" } },
          { type: "firewall.adaptive_routing", data: receipt, provenance: { component: "firewall", phase: "agent", path: "sandbox/firewall/logs/api-proxy-logs/adaptive-selection.jsonl" } },
          { type: "routing.observation", data: { outcome }, provenance: { component: "collector", phase: "conclusion" } },
          ...(outcome === "failure" ? [{ type: "eval.result", data: { id: "routing_environment", answer: "NO" }, provenance: { component: "eval", phase: "evals" } }] : []),
        ]
          .map(e => `${JSON.stringify(e)}\n`)
          .join("")
      );
      return file;
    };
    const mkReceipt = (runNum, selected, role, before, after) => ({
      v: 2,
      workflow: "triage",
      run: { id: String(9000 + runNum), attempt: 1 },
      generation: GENERATION,
      mode: "live",
      scope: "copilot/cost/shared",
      role,
      selected,
      ordinary: MODEL_B,
      would: null,
      incumbent: { before, after },
      reason: "incumbent_switched",
    });

    // Seed #1 (model-b incumbent) and #2 (model-a passing test, tests=1).
    await save(remote, 1, "success", { github: fakeGitHub(remote), exploreAllowed: true, session: mkSession(1, "model-b", "success", mkReceipt(1, MODEL_B, "serve", null, MODEL_B)) });
    await save(remote, 2, "success", { github: fakeGitHub(remote), exploreAllowed: true, session: mkSession(2, "model-a", "success", mkReceipt(2, PAIR, "test", MODEL_B, MODEL_B)) });

    // Run #4 proposes promoting model-a (skip outcome), but #3 (failing test on model-a) lands first and forces a retry.
    const session3 = mkSession(3, "model-a", "failure", mkReceipt(3, PAIR, "test", MODEL_B, MODEL_B));
    const session4 = mkSession(4, "model-a", "skip", mkReceipt(4, PAIR, "serve", MODEL_B, PAIR));
    let injected3 = false;
    const realPush = signedPush(remote);
    const racingPush = async opts => {
      if (!injected3) {
        injected3 = true;
        await save(remote, 3, "failure", { github: fakeGitHub(remote), exploreAllowed: true, session: session3 });
        throw new Error("422 Reference cannot be updated (push conflict)");
      }
      return realPush(opts);
    };

    await main({
      github: fakeGitHub(remote),
      pushSignedCommitsFn: racingPush,
      execGetExecOutput: lsRemote,
      sleepFn: async () => {},
      workspaceDir: fs.mkdtempSync(path.join(root, "ws-4-")),
      context: { repo: { owner: "octo", repo: "demo" }, runId: 9004, runNumber: 4, payload: { repository: { default_branch: "main" } } },
      env: {
        GH_AW_ROUTING_WORKFLOW: "triage",
        GH_AW_ROUTING_GENERATION: GENERATION,
        GH_AW_ROUTING_ENGINE: "copilot",
        GH_AW_ROUTING_GOAL: "cost",
        GH_AW_ROUTING_SESSION_FILE: session4,
        GH_AW_ROUTING_EXPLORE_ALLOWED: "true",
        GH_AW_ROUTING_EXPLORE_REASON: "clear",
        GITHUB_WORKFLOW_REF: "octo/demo/.github/workflows/triage.lock.yml@refs/heads/main",
        GH_TOKEN: "test-token",
        GITHUB_SERVER_URL: "https://github.com",
      },
      remoteUrl: remote,
    });

    const scope = remoteState(remote).scopes["copilot/cost/shared"];
    expect(scope.incumbent).toBe(MODEL_B);
    expect(scope.pairs[PAIR].tests).toBe(2);
    expect(scope.pairs[PAIR].summary.last_ok).toBe(false);
  });

  it("identifies proven pre-selection routing failures in sessionEvidence while excluding untrusted, malformed, or post-selection activity", () => {
    const routingPath = "sandbox/firewall/logs/api-proxy-logs/model-routing.jsonl";
    const usagePath = "sandbox/firewall/logs/api-proxy-logs/token-usage.jsonl";
    const receiptPath = "sandbox/firewall/logs/api-proxy-logs/adaptive-selection.jsonl";
    const legacyRoutingPath = "sandbox/firewall-audit-logs/api-proxy-logs/model-routing.jsonl";
    const legacyUsagePath = "sandbox/firewall-audit-logs/api-proxy-logs/token-usage.jsonl";

    const failureEvent = {
      type: "firewall.model_routing",
      data: { stage: "failure", code: "provider_unavailable" },
      provenance: { component: "firewall", phase: "agent", path: routingPath },
    };
    expect(sessionEvidence([failureEvent]).preSelectionFailure).toBe(true);

    // Classifier-only token usage on protected paths (by direct purpose or matching classifier request) still qualifies.
    const withDirectClassifierUsage = [failureEvent, { type: "firewall.token_usage", data: { requestId: "cls-1", purpose: "routing_classification", aic: 0.01 }, provenance: { component: "firewall", phase: "agent", path: usagePath } }];
    expect(sessionEvidence(withDirectClassifierUsage).preSelectionFailure).toBe(true);

    const withLinkedClassifierUsage = [
      { type: "firewall.model_routing", data: { stage: "classification", purpose: "routing_classification", attempt: 1 }, provenance: { component: "firewall", phase: "agent", path: routingPath } },
      { type: "firewall.model_routing", data: { stage: "request", requestId: "cls-2", purpose: "routing_classification" }, provenance: { component: "firewall", phase: "agent", path: routingPath } },
      { type: "firewall.token_usage", data: { requestId: "cls-2", aic: 0.01 }, provenance: { component: "firewall", phase: "agent", path: usagePath } },
      failureEvent,
    ];
    expect(sessionEvidence(withLinkedClassifierUsage).preSelectionFailure).toBe(true);
    expect(
      sessionEvidence([...withLinkedClassifierUsage, { type: "firewall.token_usage", data: { requestId: "cls-2", purpose: "agent", aic: 0.01 }, provenance: { component: "firewall", phase: "agent", path: usagePath } }]).preSelectionFailure
    ).toBeUndefined();

    // Legacy agent-writable firewall logs cannot prove pre-selection failure or excuse classifier usage.
    expect(sessionEvidence([{ type: "firewall.model_routing", data: { stage: "failure", code: "provider_unavailable" }, provenance: { component: "firewall", phase: "agent", path: legacyRoutingPath } }]).preSelectionFailure).toBeUndefined();
    expect(
      sessionEvidence([failureEvent, { type: "firewall.token_usage", data: { requestId: "cls-1", purpose: "routing_classification", aic: 0.01 }, provenance: { component: "firewall", phase: "agent", path: legacyUsagePath } }])
        .preSelectionFailure
    ).toBeUndefined();

    const warning = data => ({ type: "session.collection_warning", data, provenance: { component: "collector", phase: "conclusion" } });
    expect(sessionEvidence([failureEvent, warning({ path: receiptPath, code: "malformed_jsonl", line: 1 })]).preSelectionFailure).toBeUndefined();
    expect(sessionEvidence([failureEvent, warning({ code: "malformed_jsonl" })]).preSelectionFailure).toBeUndefined();
    expect(sessionEvidence([failureEvent, warning({ path: "sandbox/firewall/audit", code: "symlink_not_read" })]).preSelectionFailure).toBeUndefined();
    expect(sessionEvidence([failureEvent, warning({ path: "agent-session.jsonl", code: "malformed_jsonl", line: 1 })]).preSelectionFailure).toBe(true);

    // Post-selection primary-phase failure does not qualify as pre-selection, even when it is the only routing record.
    expect(
      sessionEvidence([{ type: "firewall.model_routing", data: { stage: "failure", phase: "primary", code: "provider_unavailable" }, provenance: { component: "firewall", phase: "agent", path: routingPath } }]).preSelectionFailure
    ).toBeUndefined();

    // A selection, unknown routing stage, non-classifier activity, or receipt disqualifies it.
    expect(
      sessionEvidence([
        failureEvent,
        { type: "firewall.model_routing", data: { stage: "selection", selectedProvider: "copilot", wireModel: "model-a", selectedEffort: "high" }, provenance: { component: "firewall", phase: "agent", path: routingPath } },
      ]).preSelectionFailure
    ).toBeUndefined();
    expect(sessionEvidence([failureEvent, { ...failureEvent, data: { stage: "dispatch", purpose: "routing_classification" } }]).preSelectionFailure).toBeUndefined();

    expect(sessionEvidence([failureEvent, { type: "firewall.token_usage", data: { requestId: "req-1", aic: 0.5 }, provenance: { component: "firewall", phase: "agent", path: usagePath } }]).preSelectionFailure).toBeUndefined();

    expect(
      sessionEvidence([
        failureEvent,
        { type: "firewall.model_routing", data: { stage: "request", requestId: "req-1", routed: "as_selected", requestedModel: "model-a" }, provenance: { component: "firewall", phase: "agent", path: routingPath } },
      ]).preSelectionFailure
    ).toBeUndefined();

    expect(
      sessionEvidence([
        failureEvent,
        {
          type: "firewall.routing_learning",
          data: { role: "serve", selected: PAIR },
          provenance: { component: "firewall", phase: "agent", path: receiptPath },
        },
      ]).preSelectionFailure
    ).toBeUndefined();
    for (const path of [receiptPath, routingPath, usagePath]) {
      const unrecognized = { type: "firewall.event", data: {}, provenance: { component: "firewall", phase: "agent", path } };
      expect(sessionEvidence([failureEvent, unrecognized]).preSelectionFailure, path).toBeUndefined();
    }

    expect(
      sessionEvidence([
        {
          type: "firewall.model_routing",
          data: { stage: "failure", code: "provider_unavailable" },
          provenance: { component: "firewall", phase: "detection", path: routingPath },
        },
      ]).preSelectionFailure
    ).toBeUndefined();
  });

  it("does not increment unexplained or create an empty scope for live pre-selection routing failures", async () => {
    const remote = bareRemote();
    const writeSession = (number, events) => {
      const file = path.join(root, `preselect-${number}.jsonl`);
      fs.writeFileSync(file, events.map(event => `${JSON.stringify(event)}\n`).join(""));
      return file;
    };
    const routingPath = "sandbox/firewall/logs/api-proxy-logs/model-routing.jsonl";
    const usagePath = "sandbox/firewall/logs/api-proxy-logs/token-usage.jsonl";
    const preSelectionFailure = {
      type: "firewall.model_routing",
      data: { stage: "failure", code: "provider_unavailable" },
      provenance: { component: "firewall", phase: "agent", path: routingPath },
    };

    // Two startup failures (zero usage, then classifier-only usage) leave unexplained at 0 and create no scope.
    await save(remote, 1, null, { github: fakeGitHub(remote), exploreAllowed: true, session: writeSession(1, [preSelectionFailure]) });
    await save(remote, 2, null, {
      github: fakeGitHub(remote),
      exploreAllowed: true,
      session: writeSession(2, [{ type: "firewall.token_usage", data: { requestId: "cls-1", purpose: "routing_classification", aic: 0.01 }, provenance: { component: "firewall", phase: "agent", path: usagePath } }, preSelectionFailure]),
    });
    expect(remoteState(remote).unexplained).toBe(0);
    expect(remoteState(remote).scopes).toEqual({});
    expect(remoteRuns(remote)).toMatchObject([
      { run: "9001", note: "no_agent", counted: false },
      { run: "9002", note: "no_agent", counted: false },
    ]);
  });

  it.each([
    [{ outcome: "skip", reason: "infrastructure" }, "infrastructure"],
    [{ outcome: "failure" }, "environment_failure"],
  ])("does not charge unexplained for %j with missing wireModel and note %s", async (observation, note) => {
    const remote = bareRemote();
    const file = path.join(root, "infra-missing-wire-model.jsonl");
    const events = [
      {
        type: "firewall.model_routing",
        data: { stage: "selection", selectedProvider: "copilot", selectedEffort: "high" },
        provenance: { component: "firewall", phase: "agent", path: "sandbox/firewall/logs/api-proxy-logs/model-routing.jsonl" },
      },
      { type: "routing.observation", data: observation, provenance: { component: "collector", phase: "conclusion" } },
    ];
    if (observation.outcome === "failure") {
      events.push({ type: "eval.result", data: { id: "routing_environment", answer: "YES" }, provenance: { component: "eval", phase: "evals" } });
    }
    fs.writeFileSync(file, events.map(event => `${JSON.stringify(event)}\n`).join(""));

    await save(remote, 1, null, { github: fakeGitHub(remote), exploreAllowed: false, session: file });
    expect(remoteState(remote).unexplained).toBe(0);
    expect(remoteRuns(remote)).toMatchObject([{ run: "9001", note, counted: false, unexplained: false }]);
  });

  it("counts a confirmed threat failure as a model loss even when routing_environment is YES, and rejects untrusted threat events", async () => {
    const remote = bareRemote();
    const session = sessionFile("threat-env-yes", "failure", { number: 1 });
    const events = [
      {
        type: "detection.result",
        data: { jobResult: "failure", conclusion: "failure", reason: "threat_detected", promptInjection: true },
        provenance: { component: "detection", phase: "detection", path: "usage/detection/detection_result.json", index: 0 },
      },
      { type: "eval.result", data: { id: "routing_environment", answer: "YES" }, provenance: { component: "eval", phase: "evals" } },
    ];
    fs.appendFileSync(session, events.map(event => `${JSON.stringify(event)}\n`).join(""));

    await save(remote, 1, "failure", { session });
    expect(remoteRuns(remote)).toMatchObject([{ run: "9001", outcome: "failure", counted: true, unexplained: false, note: null, environment: "YES" }]);
    expect(remoteState(remote).scopes["copilot/cost/shared"].pairs[PAIR].summary.last_ok).toBe(false);
    expect(remoteState(remote).unexplained).toBe(0);

    // Fallback detection file with a boolean threat flag also prevents environment excusal.
    const fallbackFlagSession = sessionFile("threat-fallback-flag", "failure", { number: 2 });
    fs.appendFileSync(
      fallbackFlagSession,
      [
        {
          type: "detection.result",
          data: { secretLeak: true },
          provenance: { component: "detection", phase: "detection", path: "threat-detection/detection_result.json", index: 0 },
        },
        { type: "eval.result", data: { id: "routing_environment", answer: "YES" }, provenance: { component: "eval", phase: "evals" } },
      ]
        .map(event => `${JSON.stringify(event)}\n`)
        .join("")
    );
    await save(remote, 2, "failure", { session: fallbackFlagSession });
    expect(remoteRuns(remote).at(-1)).toMatchObject({ run: "9002", outcome: "failure", counted: true, note: null, environment: "YES" });

    // Spoofed agent detection event and untrusted fallback reason do not block normal environment_failure excusal.
    const untrustedSession = sessionFile("threat-untrusted", "failure", { number: 3 });
    fs.appendFileSync(
      untrustedSession,
      [
        {
          type: "detection.result",
          data: { reason: "threat_detected", promptInjection: true },
          provenance: { component: "agent", phase: "agent", path: "agent-session.jsonl", index: 0 },
        },
        {
          type: "detection.result",
          data: { reason: "threat_detected", promptInjection: false, secretLeak: false, maliciousPatch: false },
          provenance: { component: "detection", phase: "detection", path: "threat-detection/detection_result.json", index: 0 },
        },
        { type: "eval.result", data: { id: "routing_environment", answer: "YES" }, provenance: { component: "eval", phase: "evals" } },
      ]
        .map(event => `${JSON.stringify(event)}\n`)
        .join("")
    );
    await save(remote, 3, "failure", { session: untrustedSession });
    expect(remoteRuns(remote).at(-1)).toMatchObject({ run: "9003", outcome: "failure", counted: false, note: "environment_failure", environment: "YES" });
  });

  it("degrades an unpaired confirmed threat failure to unknown_evidence instead of excusing it with environment YES", async () => {
    const remote = bareRemote();
    const file = path.join(root, "threat-missing-wire-model.jsonl");
    const events = [
      {
        type: "firewall.model_routing",
        data: { stage: "selection", selectedProvider: "copilot", selectedEffort: "high" },
        provenance: { component: "firewall", phase: "agent", path: "sandbox/firewall/logs/api-proxy-logs/model-routing.jsonl" },
      },
      {
        type: "detection.result",
        data: { jobResult: "failure", conclusion: "failure", reason: "threat_detected" },
        provenance: { component: "detection", phase: "detection", path: "usage/detection/detection_result.json", index: 0 },
      },
      { type: "routing.observation", data: { outcome: "failure" }, provenance: { component: "collector", phase: "conclusion" } },
      { type: "eval.result", data: { id: "routing_environment", answer: "YES" }, provenance: { component: "eval", phase: "evals" } },
    ];
    fs.writeFileSync(file, events.map(event => `${JSON.stringify(event)}\n`).join(""));

    await save(remote, 1, null, { github: fakeGitHub(remote), exploreAllowed: false, session: file });
    expect(remoteState(remote).unexplained).toBe(1);
    expect(remoteRuns(remote)).toMatchObject([{ run: "9001", pair: null, outcome: "skip", note: "unknown_evidence", counted: false, unexplained: true }]);
  });

  it("counts a serialized confirmed threat finding end-to-end through writeUnifiedSession even when routing_environment is YES", async () => {
    const remote = bareRemote();
    const dir = path.join(root, "serialized-threat-e2e");
    const fixturePair = "github-copilot/gpt-5.6-luna@max";
    fs.cpSync(fixtures.runDir("39147795806"), dir, { recursive: true, filter: file => path.basename(file) !== "aw_session.jsonl" });
    fs.writeFileSync(path.join(dir, "agent_output.json"), JSON.stringify({ items: [{ type: "create_issue" }], errors: [] }));
    fs.writeFileSync(path.join(dir, "sandbox/firewall/logs/api-proxy-logs/adaptive-selection.jsonl"), `${JSON.stringify(ordinaryReceipt(9001, { pair: fixturePair }))}\n`);
    fs.mkdirSync(path.join(dir, "usage/detection"), { recursive: true });
    fs.writeFileSync(path.join(dir, "usage/detection/detection_result.json"), JSON.stringify({ job_result: "failure", conclusion: "failure", reason: "threat_detected", prompt_injection: true }));
    fs.mkdirSync(path.join(dir, "evals"), { recursive: true });
    fs.writeFileSync(path.join(dir, "evals/evals.jsonl"), `${JSON.stringify({ id: "routing_environment", answer: "YES", runid: "9001" })}\n`);
    const outputPath = path.join(dir, "usage/aw_session.jsonl");
    const jobResults = JSON.stringify({ activation: { result: "success" }, agent: { result: "success" }, safe_outputs: { result: "skipped" } });
    writeUnifiedSession({ rootDir: dir, outputPath, warn: () => {}, dailyAIC: {}, admission: {}, jobDurations: {}, jobResults, executionIdentity: { runId: "9001", runAttempt: 1 }, routingObservation: true });

    await save(remote, 1, null, { session: outputPath });
    expect(remoteRuns(remote)).toMatchObject([{ run: "9001", pair: fixturePair, outcome: "failure", counted: true, unexplained: false, note: null, environment: "YES" }]);
    expect(remoteState(remote).scopes["copilot/cost/shared"].pairs[fixturePair].summary.last_ok).toBe(false);
    expect(remoteState(remote).unexplained).toBe(0);
  });
});

describe("reconciliation phase boundaries and pure post-reducer annotation", () => {
  it("enforces the strict millisecond 5-minute deleted-gap boundary, same-second page edges, and gap ceiling clamp through listRuns", async () => {
    vi.useFakeTimers();
    const higherCreated = "2026-11-25T10:00:00.500Z";
    const higherMs = Date.parse(higherCreated);
    const fiveMinMs = 5 * 60 * 1000;

    // 100-run non-start page 1: #103 is missing between #104 (higherCreated) and #102; #101 is missing
    // between #102 and bottom edge #100 (oldest second on a non-start page).
    const page1 = [
      paginationRun(105, { created_at: "2026-11-25T10:04:00.000Z" }),
      paginationRun(104, { created_at: higherCreated }),
      paginationRun(102, { created_at: "2026-11-25T09:59:00.000Z" }),
      paginationRun(100, { created_at: "2026-11-25T09:58:00.000Z" }),
    ];
    for (let n = 99; n >= 4; n--) page1.push(paginationRun(n, { created_at: "2026-11-25T09:58:00.000Z" }));
    const nonStartListing = [...page1, paginationRun(3, { created_at: "2026-11-25T09:57:00.000Z" })];

    // Just below, exactly at, and 1ms above the 5-minute threshold (all in the same whole second 10:05:00).
    for (const [deltaMs, expectedUnresolved] of [
      [fiveMinMs - 1, [101, 103]],
      [fiveMinMs, [101, 103]],
      [fiveMinMs + 1, [101]],
    ]) {
      vi.setSystemTime(new Date(higherMs + deltaMs));
      const res = await reconcilePagination(fakeGitHub(null, { runs: nonStartListing }), 100, 105);
      expect(res.reconciliation.verified).toBe(true);
      expect(res.reconciliation.unresolved).toEqual(expectedUnresolved);
    }

    // Reaching workflow start makes the bottom edge safe so #101 is confirmed deleted too.
    vi.setSystemTime(new Date(higherMs + fiveMinMs + 1));
    const startListing = [
      paginationRun(105, { created_at: "2026-11-25T10:04:00.000Z" }),
      paginationRun(104, { created_at: higherCreated }),
      paginationRun(102, { created_at: "2026-11-25T09:59:00.000Z" }),
      paginationRun(100, { created_at: "2026-11-25T09:58:00.000Z" }),
    ];
    const startRes = await reconcilePagination(fakeGitHub(null, { runs: startListing }), 100, 105);
    expect(startRes.reconciliation.unresolved).toEqual([]);

    // On page 2, a higher neighbour (#104) tied with page 2's newest second cannot confirm #103 deleted.
    const page2TiedTop = [];
    for (let n = 204; n >= 105; n--) page2TiedTop.push(paginationRun(n, { created_at: new Date(higherMs + (n - 104) * 60_000).toISOString().replace(/\.\d{3}Z$/, "Z") }));
    page2TiedTop.push(paginationRun(104, { created_at: higherCreated }));
    page2TiedTop.push(paginationRun(102, { created_at: "2026-11-25T09:59:00.000Z" }));
    page2TiedTop.push(paginationRun(100, { created_at: "2026-11-25T09:58:00.000Z" }));
    vi.setSystemTime(new Date(higherMs + 200 * 60_000));
    const page2Res = await reconcilePagination(fakeGitHub(null, { runs: page2TiedTop }), 100, 204);
    expect(page2Res.reconciliation.verified).toBe(true);
    expect(page2Res.reconciliation.unresolved).toEqual([103]);

    // Oversized recent gap starting after floor clamps reconciliation ceiling to the last covered run before overflow.
    vi.setSystemTime(new Date("2026-11-25T10:15:00.000Z"));
    const clampedRes = await listRuns({
      githubClient: fakeGitHub(null, {
        runs: [
          paginationRun(300, { created_at: "2026-11-25T10:14:00Z" }),
          paginationRun(12, { created_at: "2026-11-25T10:13:00Z" }),
          paginationRun(11, { created_at: "2026-11-25T10:12:00Z" }),
          paginationRun(10, { created_at: "2026-11-25T10:11:00Z" }),
        ],
      }),
      owner: "octo",
      repo: "repo",
      workflowFile: "triage.lock.yml",
      defaultBranch: "main",
      runId: "9300",
      runNumber: 300,
      state: { ...emptyState("triage"), generation: { hash: GENERATION, since_run: 1 }, last_run: 10, reconciled_through: 10, unresolved_runs: [] },
      runs: [],
      generation: GENERATION,
    });
    expect(clampedRes.reconciliation).toEqual({ verified: true, ceiling: 12, unresolved: [], resolved: [] });
  });

  it("annotates own run lines with bound receipt and judge fields without mutating inputs", () => {
    const baseEvidence = (overrides = {}) => ({
      workflow: "triage",
      run: { id: "9042", number: 42, attempt: 1 },
      at: "2026-11-25T10:00:00Z",
      generation: GENERATION,
      scope: "copilot/cost/shared",
      observation: { outcome: "success" },
      pair: PAIR,
      receipt: null,
      quality: null,
      environment: null,
      ...overrides,
    });
    const baseLine = (overrides = {}) => ({
      run: "9042",
      number: 42,
      attempt: 1,
      at: "2026-11-25T10:00:00Z",
      generation: GENERATION,
      scope: "copilot/cost/shared",
      mode: "live",
      role: "test",
      pair: PAIR,
      outcome: "success",
      credits: 12,
      counted: true,
      unexplained: false,
      note: null,
      ...overrides,
    });

    // Bound live receipt + quality on success: returns new array & object without mutating original.
    const originalLine = baseLine();
    const otherLine = baseLine({ run: "9041", number: 41, note: "unsaved", outcome: null, counted: false });
    const inputLines = [otherLine, originalLine];
    const liveReceipt = {
      v: 2,
      workflow: "triage",
      run: { id: "9042", attempt: 1 },
      generation: GENERATION,
      mode: "live",
      scope: "copilot/cost/shared",
      role: "test",
      selected: PAIR,
      incumbent: { before: null, after: null },
      reason: "challenger_hopeful_clears_need",
      concurrency: { turn: true, in_flight: 0, capacity: 1 },
    };
    const annotatedLive = annotateRecordedLines({
      lines: inputLines,
      runEvidence: baseEvidence({ receipt: liveReceipt, quality: "YES", environment: "NO" }),
      errors: ["timeout"],
    });
    expect(annotatedLive).not.toBe(inputLines);
    expect(annotatedLive[0]).toBe(otherLine);
    expect(annotatedLive[1]).not.toBe(originalLine);
    expect(originalLine).not.toHaveProperty("reason");
    expect(originalLine).not.toHaveProperty("quality");
    expect(annotatedLive[1]).toMatchObject({ reason: "challenger_hopeful_clears_need", capacity: 1, quality: "YES" });
    expect(annotatedLive[1]).not.toHaveProperty("environment");
    expect(annotatedLive[1]).not.toHaveProperty("errors");
    expect(Object.keys(annotatedLive[1]).slice(-3)).toEqual(["reason", "capacity", "quality"]);

    const failureReceipt = { ...ordinaryReceipt("9042"), reason: "router_fallback", concurrency: { capacity: 0 } };
    const annotatedFailure = annotateRecordedLines({
      lines: [baseLine({ role: "ordinary", outcome: "failure" })],
      runEvidence: baseEvidence({ receipt: failureReceipt, quality: "NO", environment: "YES" }),
      errors: ["network"],
    });
    expect(annotatedFailure[0]).toMatchObject({ reason: "router_fallback", capacity: 0, environment: "YES", errors: ["network"] });
    expect(annotatedFailure[0]).not.toHaveProperty("quality");
    expect(Object.keys(annotatedFailure[0]).slice(-4)).toEqual(["reason", "capacity", "environment", "errors"]);

    // Fenced lines (before_reset, older_definition) and unbound receipts are not annotated.
    for (const note of ["before_reset", "older_definition"]) {
      const fenced = annotateRecordedLines({
        lines: [baseLine({ note })],
        runEvidence: baseEvidence({ receipt: liveReceipt, quality: "YES" }),
      });
      expect(fenced[0]).not.toHaveProperty("reason");
      expect(fenced[0]).not.toHaveProperty("quality");
    }
    const unbound = annotateRecordedLines({
      lines: [baseLine()],
      runEvidence: baseEvidence({ receipt: { ...liveReceipt, run: { id: "9999", attempt: 1 } } }),
    });
    expect(unbound[0]).not.toHaveProperty("reason");
    expect(unbound[0]).not.toHaveProperty("capacity");
  });

  it("annotates the own run line before 512 KiB byte pruning and writes exact raw JSONL bytes", async () => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date("2026-11-25T10:00:00Z"));
    const remote = bareRemote();
    const expectedUnannotated = {
      run: "9003",
      number: 3,
      attempt: 1,
      at: "2026-11-25T10:00:00Z",
      generation: GENERATION,
      scope: "copilot/cost/shared",
      mode: "live",
      role: "test",
      pair: PAIR,
      outcome: "success",
      credits: 2,
      counted: true,
      unexplained: false,
      note: null,
    };
    const expectedAnnotated = { ...expectedUnannotated, reason: "challenger_hopeful_clears_need", capacity: 1, quality: "YES" };
    const unannotatedBytes = Buffer.byteLength(JSON.stringify(expectedUnannotated), "utf8") + 1;
    const annotatedBytes = Buffer.byteLength(JSON.stringify(expectedAnnotated), "utf8") + 1;
    expect(annotatedBytes).toBeGreaterThan(unannotatedBytes);

    const row1 = { ...expectedUnannotated, run: "9001", number: 1 };
    const row1Bytes = Buffer.byteLength(JSON.stringify(row1), "utf8") + 1;
    const row2Base = { ...expectedUnannotated, run: "9002", number: 2, note: "" };
    const row2BaseBytes = Buffer.byteLength(JSON.stringify(row2Base), "utf8") + 1;
    // Pad row 2 so [row1, row2, unannotated row3] fits within 512 KiB, while [row1, row2, annotated row3] exceeds it.
    const padLen = BOUNDS.runs_bytes - row1Bytes - row2BaseBytes - unannotatedBytes;
    const row2 = { ...row2Base, note: "x".repeat(padLen) };
    const row2Bytes = Buffer.byteLength(JSON.stringify(row2), "utf8") + 1;
    expect(row1Bytes + row2Bytes + unannotatedBytes).toBe(BOUNDS.runs_bytes);
    expect(row1Bytes + row2Bytes + annotatedBytes).toBeGreaterThan(BOUNDS.runs_bytes);

    seedHistory(remote, { ...emptyState("triage"), generation: { hash: GENERATION, since_run: 1 }, last_run: 2, reconciled_through: 2, unresolved_runs: [] }, [row1, row2]);

    const file = path.join(root, "byte-cap-annotated.jsonl");
    fs.writeFileSync(
      file,
      [
        { type: "firewall.model_routing", data: { stage: "selection", selectedProvider: "copilot", wireModel: "model-a", selectedEffort: "high" }, provenance: { component: "firewall", phase: "agent" } },
        { type: "firewall.model_routing", data: { stage: "request", requestId: "r1", routed: "as_selected", requestedModel: "model-a" }, provenance: { component: "firewall", phase: "agent" } },
        {
          type: "firewall.token_usage",
          data: { requestId: "r1", provider: "copilot", aic: 2, usage: { inputTokens: 100, cacheReadInputTokens: 900, cacheCreationInputTokens: 0, outputTokens: 50 } },
          provenance: { component: "firewall", phase: "agent" },
        },
        {
          type: "firewall.routing_learning",
          data: {
            v: 2,
            workflow: "triage",
            run: { id: "9003", attempt: 1 },
            generation: GENERATION,
            mode: "live",
            scope: "copilot/cost/shared",
            role: "test",
            selected: PAIR,
            ordinary: PAIR,
            would: null,
            incumbent: { before: null, after: null },
            concurrency: { turn: true, in_flight: 0, capacity: 1 },
            reason: "challenger_hopeful_clears_need",
          },
          provenance: { component: "firewall", phase: "agent", path: "sandbox/firewall/logs/api-proxy-logs/adaptive-selection.jsonl" },
        },
        { type: "routing.observation", data: { outcome: "success" }, provenance: { component: "collector", phase: "conclusion" } },
        { type: "eval.result", data: { id: "routing_quality", answer: "YES" }, provenance: { component: "eval", phase: "evals" } },
      ]
        .map(e => `${JSON.stringify(e)}\n`)
        .join("")
    );

    await save(remote, 3, "success", { github: fakeGitHub(remote), exploreAllowed: true, session: file });
    const rawRuns = remoteFile(remote, "runs.jsonl");
    expect(Buffer.byteLength(`${rawRuns}\n`, "utf8")).toBeLessThanOrEqual(BOUNDS.runs_bytes);
    const rawLines = rawRuns.split("\n");
    expect(rawLines).toHaveLength(2);
    expect(JSON.parse(rawLines[0]).run).toBe("9002");
    expect(rawLines[1]).toBe(JSON.stringify(expectedAnnotated));
  });

  it("collects reconciliation, unexplained pause transitions, and incumbent switch anomalies purely", () => {
    const scope = "copilot/cost/shared";
    const mkState = (unexplained, incumbent) => ({
      ...emptyState("triage"),
      unexplained,
      scopes: incumbent !== undefined ? { [scope]: { incumbent, seq: 1, pairs: {} } } : {},
    });
    const modelB = "github-copilot/model-b@high";

    expect(
      collectTransitionAnomalies({
        prevState: mkState(1, PAIR),
        nextState: mkState(2, modelB),
        lines: [
          { note: "unsaved", unexplained: true },
          { note: "unsaved", unexplained: false },
          { note: "unsaved", unexplained: true },
        ],
        reconciliation: { verified: false },
        scope,
      })
    ).toEqual(["reconciliation_unverified", "charged 2 unsaved run(s)", "unexplained reached 2 (exploration paused)", `incumbent switched ${PAIR} -> ${modelB}`]);

    // Clearing the unexplained pause and initial incumbent assignment (null -> pair does not count as switch).
    expect(
      collectTransitionAnomalies({
        prevState: mkState(2, null),
        nextState: mkState(1, PAIR),
        lines: [],
        reconciliation: { verified: true },
        scope,
      })
    ).toEqual(["unexplained dropped to 1 (unexplained-run pause cleared; exploration still requires verified save coverage)"]);
  });

  it("preserves an observe history row when preparing and recording an active Pi run", async () => {
    const { main: prepareMain } = req("./prepare_routing_history.cjs");
    const { patchAWFRoutingSummary } = req("./patch_awf_routing_summary.cjs");
    const remote = bareRemote();
    seedHistory(
      remote,
      {
        ...emptyState("triage"),
        generation: { hash: GENERATION, since_run: 1 },
        last_run: 1,
        reconciled_through: 1,
        unresolved_runs: [],
        scopes: {
          "pi/cost/shared": {
            incumbent: PAIR,
            seq: 1,
            pairs: {
              [PAIR]: {
                history: [[1, "2026-11-27T09:00:00Z", true, 10, 10, [100, 900, 0, 50, null]]],
                credits: 10,
                model_credits: 10,
                bills: 1,
                tests: 0,
                seen: "2026-11-27T09:00:00Z",
                summary: { runs: 1, rate: 0.75, hopeful: 0.9, last_ok: true },
              },
            },
          },
        },
      },
      [
        {
          run: "9001",
          number: 1,
          attempt: 1,
          at: "2026-11-27T09:00:00Z",
          generation: GENERATION,
          scope: "pi/cost/shared",
          mode: "observe",
          role: "observe",
          pair: PAIR,
          outcome: "success",
          credits: 10,
          counted: true,
          unexplained: false,
          note: null,
        },
      ]
    );
    const priorRunLine = remoteFile(remote, "runs.jsonl");

    summaryDir = fs.mkdtempSync(path.join(os.userInfo().homedir, "routing-history-summary-"));
    const summaryFile = path.join(summaryDir, "awf-adaptive-routing-summary.json");
    const awfConfigPath = path.join(root, "awf-config.json");
    const outputs = {};
    global.core.setOutput = vi.fn((k, v) => {
      outputs[k] = v;
    });
    global.core.exportVariable = vi.fn();

    const prepGitHub = {
      rest: {
        repos: {
          getContent: async ({ path: filePath }) => ({
            data: { sha: "abc123", encoding: "base64", content: Buffer.from(remoteFile(remote, filePath), "utf8").toString("base64") },
          }),
        },
        actions: {
          listWorkflowRuns: async () => ({
            data: {
              total_count: 2,
              workflow_runs: [paginationRun(2, { status: "in_progress", conclusion: null, created_at: "2026-11-27T09:59:00Z" }), paginationRun(1, { created_at: "2026-11-27T09:00:00Z" })],
            },
          }),
        },
      },
    };

    await prepareMain({
      github: prepGitHub,
      context: { repo: { owner: "octo", repo: "demo" }, runId: 9002, runNumber: 2, payload: { repository: { default_branch: "main" } } },
      env: {
        GH_AW_ROUTING_WORKFLOW: "triage",
        GH_AW_ROUTING_GENERATION: GENERATION,
        GH_AW_ROUTING_ENGINE: "pi",
        GH_AW_ROUTING_GOAL: "cost",
        GH_AW_ROUTING_LEVEL: "balanced",
        GH_AW_ROUTING_CONCURRENCY_MODE: "queued",
        GH_AW_ROUTING_MAX_RUN_TIME_MINUTES: "120",
        GH_AW_ROUTING_SUMMARY_FILE: summaryFile,
        GITHUB_RUN_ATTEMPT: "1",
        GITHUB_WORKFLOW_REF: "octo/demo/.github/workflows/triage.lock.yml@refs/heads/main",
      },
      now: () => new Date("2026-11-27T10:00:00Z"),
    });

    expect(outputs.adaptive_routing_explore_allowed).toBe("true");
    expect(outputs.adaptive_routing_summary_file).toBe(summaryFile);

    fs.writeFileSync(awfConfigPath, JSON.stringify({ apiProxy: { routing: { adaptiveSummaryFile: "/stale" } } }));
    expect(patchAWFRoutingSummary(awfConfigPath, outputs.adaptive_routing_summary_file)).toBe(true);
    const patchedSummaryPath = JSON.parse(fs.readFileSync(awfConfigPath, "utf8")).apiProxy.routing.adaptiveSummaryFile;
    expect(patchedSummaryPath).toBe(outputs.adaptive_routing_summary_file);

    // Read the summary back through the patched host AWF config, then collect raw firewall and
    // judge artifacts through unified_session.cjs as conclusion does on a live Pi challenger test.
    const summary = JSON.parse(fs.readFileSync(patchedSummaryPath, "utf8"));
    expect(summary).toMatchObject({ v: 2, workflow: "triage", generation: GENERATION, mode: "live", scope: "pi/cost/shared", incumbent: PAIR });
    expect(summary.explore).toMatchObject({ allowed: true, reason: "clear" });

    const CHALLENGER = "github-copilot/model-b@high";
    const runDir = fs.mkdtempSync(path.join(root, "pi-live-run-"));
    const proxyDir = path.join(runDir, "sandbox/firewall/logs/api-proxy-logs");
    fs.mkdirSync(proxyDir, { recursive: true });
    fs.mkdirSync(path.join(runDir, "evals"), { recursive: true });
    fs.writeFileSync(path.join(runDir, "aw_info.json"), JSON.stringify({ engine_id: "pi", run_id: "9002", run_attempt: "1" }));
    fs.writeFileSync(path.join(runDir, "agent_output.json"), JSON.stringify({ items: [{ type: "add_comment" }], errors: [] }));
    fs.writeFileSync(
      path.join(proxyDir, "model-routing.jsonl"),
      [
        { event: "model_routing", stage: "selection", selected_provider: "copilot", wire_model: "model-b", selected_effort: "high", endpoint: "/responses" },
        { event: "model_routing", stage: "request", request_id: "r1", provider: "copilot", routed: "as_selected", requested_model: "model-b", requested_effort: "high", outcome: "completed", status: 200 },
      ]
        .map(e => `${JSON.stringify(e)}\n`)
        .join("")
    );
    fs.writeFileSync(
      path.join(proxyDir, "token-usage.jsonl"),
      `${JSON.stringify({ event: "token_usage", request_id: "r1", provider: "copilot", model: "model-b", status: 200, input_tokens: 120, cache_read_tokens: 800, cache_write_tokens: 0, output_tokens: 60, ai_credits_this_response: 3 })}\n`
    );
    fs.writeFileSync(
      path.join(proxyDir, "adaptive-selection.jsonl"),
      `${JSON.stringify({
        event: "adaptive_selection",
        v: 2,
        workflow: summary.workflow,
        run: { id: "9002", attempt: 1 },
        generation: summary.generation,
        mode: summary.mode,
        scope: summary.scope,
        role: "test",
        explore_allowed: summary.explore.allowed,
        selected: CHALLENGER,
        ordinary: PAIR,
        would: null,
        incumbent: { before: summary.incumbent, after: summary.incumbent },
        concurrency: { turn: summary.explore.turn, in_flight: summary.explore.in_flight, capacity: 1 },
        reason: "challenger_hopeful_clears_need",
      })}\n`
    );
    const judged = { id: "routing_quality", answer: "YES", runid: "9002", run_attempt: "1", observations };
    const otherAttempt = { ...judged, run_attempt: "2", answer: "NO", observations: { ...observations, progress: "NO" } };
    fs.writeFileSync(path.join(runDir, "evals/evals.jsonl"), `${JSON.stringify(judged)}\n${JSON.stringify(otherAttempt)}\n`);

    const session = path.join(runDir, "usage/aw_session.jsonl");
    writeUnifiedSession({
      rootDir: runDir,
      outputPath: session,
      warn: () => {},
      dailyAIC: {},
      admission: {},
      jobDurations: {},
      jobResults: JSON.stringify({ activation: { result: "success" }, agent: { result: "success" } }),
      routingObservation: true,
    });

    await save(remote, 2, "success", { engine: "pi", exploreAllowed: true, session });

    const state = JSON.parse(remoteFile(remote, "state.json"));
    expect(state.v).toBe(3);
    expect(state.generation).toEqual({ hash: GENERATION, since_run: 1 });
    expect(Object.keys(state.scopes)).toEqual(["pi/cost/shared"]);
    expect(state.scopes["pi/cost/shared"].incumbent).toBe(PAIR);
    expect(state.scopes["pi/cost/shared"].pairs[CHALLENGER]).toMatchObject({ tests: 1, credits: 3, summary: { runs: 1, last_ok: true } });
    const runLines = remoteFile(remote, "runs.jsonl").split("\n");
    expect(runLines).toHaveLength(2);
    expect(runLines[0]).toBe(priorRunLine);
    expect(JSON.parse(runLines[1])).toMatchObject({ scope: "pi/cost/shared", mode: "live", role: "test", pair: CHALLENGER, outcome: "success", credits: 3, counted: true, quality: "YES", observations, unexplained: false });
  });
});
