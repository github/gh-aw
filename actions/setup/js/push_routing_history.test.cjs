import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { execFileSync } from "node:child_process";
import { writeUnifiedSession } from "./unified_session.cjs";

const req = require;
const fixtures = req("./fixtures/routing_analytics_runs.cjs");
const { readJsonlFile } = req("./jsonl_helpers.cjs");
const { applyRun, emptyState, trimRuns } = req("./routing_history.cjs");
const { formatRunSummary, ineligibility, listRuns, main, readConfig, readHistory, runCost, sessionEvidence } = req("./push_routing_history.cjs");

const BRANCH = "memory/adaptive-routing/triage";
const GENERATION = `${"a".repeat(64)}:${"b".repeat(64)}`;
const PAIR = "github-copilot/model-a@high";

let root;
beforeEach(() => {
  root = fs.mkdtempSync(path.join(os.tmpdir(), "routing-history-writer-"));
  global.core = { info: vi.fn(), warning: vi.fn(), debug: vi.fn(), error: vi.fn(), setFailed: vi.fn(), summary: { addRaw: vi.fn().mockReturnThis(), write: vi.fn() } };
});
afterEach(() => {
  vi.useRealTimers();
  delete global.core;
  fs.rmSync(root, { recursive: true, force: true });
});

const git = (cwd, ...args) => execFileSync("git", args, { cwd, encoding: "utf8", stdio: ["ignore", "pipe", "pipe"] }).trim();

function bareRemote() {
  const dir = path.join(root, "remote.git");
  execFileSync("git", ["init", "--quiet", "--bare", dir]);
  git(dir, "config", "user.name", "remote");
  git(dir, "config", "user.email", "remote@example.com");
  return dir;
}

const remoteHead = remote =>
  execFileSync("git", ["ls-remote", remote, `refs/heads/${BRANCH}`], { encoding: "utf8" })
    .trim()
    .split(/\s+/)[0] || "";
const remoteFile = (remote, file) => git(remote, "show", `${BRANCH}:${file}`);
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

function fakeGitHub(remote, { runs = [], jobs = {}, attempts = {}, contents = {}, listWorkflowRuns } = {}) {
  const calls = { jobs: [], jobParams: [], attempts: [], attemptParams: [], lists: [], contents: [], runs: [] };
  const client = {
    calls,
    rest: {
      repos: {
        get: async () => ({ data: { default_branch: "main" } }),
        getContent: async ({ path: filePath, ref }) => {
          calls.contents.push({ path: filePath, ref });
          const text = contents[`${ref}:${filePath}`] ?? contents[ref];
          if (text === undefined) throw Object.assign(new Error("Not Found"), { status: 404 });
          return { data: { content: Buffer.from(text, "utf8").toString("base64"), encoding: "base64" } };
        },
      },
      git: {
        createCommit: async ({ message, tree, parents }) => ({ data: { sha: git(remote, "commit-tree", tree, "-m", message, ...parents.flatMap(parent => ["-p", parent])), verification: { verified: true } } }),
        createRef: async ({ ref, sha }) => {
          try {
            git(remote, "update-ref", ref, sha, "0".repeat(40));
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

/** A routed run's session: AW-1's verdict and AWF's selection, request and usage records. */
function sessionFile(name, outcome, { model = "model-a", aic = 2 } = {}) {
  const firewall = (type, data) => ({ type, data, provenance: { component: "firewall", phase: "agent" } });
  const events = [
    firewall("firewall.model_routing", { stage: "selection", selectedProvider: "copilot", wireModel: model, selectedEffort: "high" }),
    firewall("firewall.model_routing", { stage: "request", requestId: "r1", routed: "as_selected", requestedModel: model }),
    firewall("firewall.token_usage", { requestId: "r1", provider: "copilot", aic, usage: { inputTokens: 100, cacheReadInputTokens: 900, cacheCreationInputTokens: 0, outputTokens: 50 } }),
  ];
  if (outcome) events.unshift({ type: "routing.observation", data: outcome === "skip" ? { outcome, reason: "infrastructure" } : { outcome }, provenance: { component: "collector", phase: "conclusion" } });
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
    mode = "observe",
    exploreAllowed,
  } = options;
  const workspaceDir = fs.mkdtempSync(path.join(root, `run-${number}-`));
  return main({
    github,
    context: { repo: { owner: "octo", repo: "demo" }, runId: 9000 + number, runNumber: number, payload: { repository: { default_branch: "main" } } },
    env: {
      GH_AW_ROUTING_WORKFLOW: "triage",
      GH_AW_ROUTING_GENERATION: generation,
      GH_AW_ROUTING_MODE: mode,
      GH_AW_ROUTING_ENGINE: "copilot",
      GH_AW_ROUTING_GOAL: "cost",
      GH_AW_ROUTING_LEVEL: "",
      GH_AW_ROUTING_SESSION_FILE: session ?? sessionFile(`session-${number}`, outcome),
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

  it("has no verdict for a run AWF did not route, and no pair to count a verdict for without a selection", () => {
    expect(sessionEvidence([]).observation).toBeNull();
    const verdictOnly = [{ type: "routing.observation", data: { outcome: "success" }, provenance: { component: "collector", phase: "conclusion" } }];
    expect(sessionEvidence(verdictOnly)).toMatchObject({ observation: { outcome: "skip", reason: "unknown_evidence" }, pair: null });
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
    const routing = [
      { stage: "selection", selectedProvider: "copilot", wireModel: "model-a", selectedEffort: "high" },
      { stage: "request", request_id: "r-main", routed: "as_selected", requested_model: "model-a" },
      { stage: "request", request_id: "r-sub", routed: "deviated", requested_model: "sub-model" },
    ];
    const usage = [
      { requestId: "r-main", provider: "copilot", aic: 30, usage: { inputTokens: 1000, cacheReadInputTokens: 400, cacheCreationInputTokens: 0, outputTokens: 200 } },
      { requestId: "r-sub", provider: "copilot", usage: { inputTokens: 500, cacheReadInputTokens: 0, cacheCreationInputTokens: 0, outputTokens: 100 } },
    ];
    expect(runCost(usage, routing, ["sub-model"])).toEqual({
      credits: null,
      model_credits: null,
      tokens: [600, 400, 0, 200, null],
    });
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
    const env = { GH_AW_ROUTING_WORKFLOW: "triage", GH_AW_ROUTING_GENERATION: GENERATION, GH_AW_ROUTING_MODE: "observe", GH_AW_ROUTING_ENGINE: "claude", GH_AW_ROUTING_GOAL: "cost" };
    expect(readConfig(env)).toMatchObject({ scope: "claude/cost/shared", branch: "memory/adaptive-routing/triage" });
    expect(readConfig({ ...env, GH_AW_ROUTING_LEVEL: "robust" }).scope).toBe("claude/cost/robust");
    expect(readConfig({ ...env, GH_AW_ROUTING_LEVEL: "auto" }).scope).toBe("claude/cost/shared");
    expect(readConfig({ ...env, GH_AW_ROUTING_MODE: "live", GH_AW_ROUTING_EXPLORE_ALLOWED: "true", GH_AW_ROUTING_EXPLORE_REASON: "clear" })).toMatchObject({
      mode: "live",
      prepare: { explore_allowed: true },
      exploreReason: "clear",
    });
    expect(() => readConfig({ ...env, GH_AW_ROUTING_MODE: "shadow" })).toThrow(/observe or live/);
    expect(() => readConfig({ ...env, GH_AW_ROUTING_WORKFLOW: "../main" })).toThrow(/workflow ID/);
  });
});

describe("push_routing_history saves", () => {
  it.each([
    ["success", { quality: "NO" }, "Routing judge: quality NO (counted as a failure)."],
    ["failure", { environment: "YES", errors: ["invocation_cap_exceeded", "transport_wedge"] }, "Routing judge: environment YES (invocation_cap_exceeded, transport_wedge)."],
    ["skip", {}, null],
  ])("keeps only the trusted judge evidence matching a %s verdict", async (outcome, expected, summary) => {
    const remote = bareRemote();
    const session = sessionFile("judged", outcome);
    const result = (id, answer, component = "eval", phase = "evals") => ({ type: "eval.result", data: { id, answer }, provenance: { component, phase } });
    const execution = (categories, phase) => ({ type: "agent.execution", data: { categories, errorTypes: [], errorCodes: [] }, provenance: { component: "execution", phase } });
    const events = [
      result("routing_quality", "YES"),
      result("routing_quality", "NO"),
      result("routing_quality", "YES", "agent"),
      result("routing_environment", "YES"),
      result("routing_environment", "NO", "eval", "agent"),
      result("routing_environment", "invalid"),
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
    if (summary) expect(rendered).toContain(summary);
    else expect(rendered).not.toContain("Routing judge:");
    if (outcome === "failure") expect(rendered).toContain("not counted (environment_failure)");
  });

  it("creates the branch on the first write and records the run", async () => {
    const remote = bareRemote();
    await save(remote, 1, "success");
    expect(global.core.setFailed).not.toHaveBeenCalled();
    expect(remoteRuns(remote)).toEqual([expect.objectContaining({ run: "9001", number: 1, attempt: 1, mode: "observe", role: "observe", pair: PAIR, outcome: "success", credits: 2, counted: true, note: null })]);
    const state = remoteState(remote);
    expect(state).toMatchObject({ v: 3, workflow: "triage", generation: { hash: GENERATION, since_run: 1 }, last_run: 1 });
    expect(state.scopes["copilot/cost/shared"].seq).toBe(1);
    expect(state.scopes["copilot/cost/shared"].pairs[PAIR].history).toEqual([[1, expect.any(String), true, 2, 2, [100, 900, 0, 50, null]]]);
    // The branch starts from its own root commit, not from the repository's history.
    expect(git(remote, "rev-list", "--count", BRANCH)).toBe("2");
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

  it("records a failed run, a skipped verdict and a run whose agent never reached the model, counting only the failure", async () => {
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

    await save(remote, 102, "success", { github, push: conflictingPush });
    expect(github.calls.lists.length).toBe(2);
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
    ["an explicit v2 reset", { reconciled_through: 100, unresolved_runs: [] }],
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
        unresolved_run_ids: { "100": "9100" },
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
      contents: { "sha-pr-head:.github/workflows/triage.lock.yml": `env:\n  GH_AW_ROUTING_GENERATION: "${GENERATION}"\n` },
    });

    await save(remote, 102, "success", { generation: NEW_GENERATION, github });
    expect(github.calls.contents).toEqual([]);
    expect(remoteRuns(remote).map(({ number, note }) => ({ number, note }))).toEqual([
      { number: 100, note: "unsaved" },
      { number: 102, note: null },
    ]);
    const finalState = remoteState(remote);
    expect(finalState).toMatchObject({ unexplained: 1, reconciled_through: 102, unresolved_runs: [] });
    expect(finalState).not.toHaveProperty("unresolved_run_ids");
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
      contents: {
        "sha-current:.github/workflows/triage.lock.yml": `env:\n  GH_AW_ROUTING_GENERATION: "${GENERATION}"\n`,
      },
    });

    await save(remote, 101, "success", { github });
    expect(github.calls.lists).toHaveLength(1);
    expect(remoteState(remote)).toMatchObject({ last_run: 101, reconciled_through: 101, unresolved_runs: [], unexplained: 1 });
    expect(remoteRuns(remote)).toMatchObject([
      { number: 99, generation: GENERATION, unexplained: true, note: "unsaved" },
      { number: 101, generation: GENERATION, unexplained: false, note: null },
    ]);
  });

  it("skips definition reads for clean runs already older than a full 50-run window", async () => {
    const remote = bareRemote();
    const fullRuns = Array.from({ length: 50 }, (_, i) => 101 + i);
    const github = fakeGitHub(remote, {
      runs: [paginationRun(151, { conclusion: "skipped", head_sha: "sha-new" }), ...Array.from({ length: 20 }, (_, i) => paginationRun(50 - i, { conclusion: "skipped", head_sha: `sha-old-${i}` }))],
      contents: {
        "sha-new:.github/workflows/triage.lock.yml": `env:\n  GH_AW_ROUTING_GENERATION: "${GENERATION}"\n`,
      },
    });
    const { listing } = await listRuns({
      githubClient: github,
      owner: "octo",
      repo: "repo",
      workflowFile: "triage.lock.yml",
      workflowPath: ".github/workflows/triage.lock.yml",
      defaultBranch: "main",
      runId: "9152",
      runNumber: 152,
      state: {
        ...emptyState("triage"),
        generation: { hash: GENERATION, since_run: 1 },
        last_run: 150,
        reconciled_through: 150,
        unresolved_runs: Array.from({ length: 20 }, (_, i) => 31 + i),
        unexplained: 0,
        unexplained_window: { runs: fullRuns, charged: [] },
      },
      runs: [],
      generation: GENERATION,
    });
    // Only #151 triggered a getContent read; all 20 clean runs below cutoff 101 were skipped.
    expect(github.calls.contents).toEqual([{ path: ".github/workflows/triage.lock.yml", ref: "sha-new" }]);
    expect(listing.find(item => item.number === 151)?.generation).toBe(GENERATION);
  });

  it("defers non-saved runs in unresolved_runs when definition lookup budget is exhausted instead of charging them as unverified", async () => {
    const remote = bareRemote();
    const agent = { name: "agent", conclusion: "failure", started_at: "2026-11-24T09:00:00Z" };
    const writer = conclusion => ({ name: "push_routing_history", conclusion, started_at: "2026-11-24T09:10:00Z" });
    const github = fakeGitHub(remote, {
      runs: [paginationRun(52, { conclusion: "failure", head_sha: "sha-52" }), paginationRun(51, { conclusion: "success", head_sha: "sha-51" })],
      jobs: { 9052: [agent, writer("failure")] },
    });
    const { listing, reconciliation } = await listRuns({
      githubClient: github,
      owner: "octo",
      repo: "repo",
      workflowFile: "triage.lock.yml",
      workflowPath: ".github/workflows/triage.lock.yml",
      defaultBranch: "main",
      runId: "9053",
      runNumber: 53,
      state: {
        ...emptyState("triage"),
        generation: { hash: GENERATION, since_run: 1 },
        last_run: 50,
        reconciled_through: 50,
        unresolved_runs: [],
        unexplained: 0,
      },
      runs: [],
      generation: GENERATION,
      definitionBudget: { remaining: 0 },
    });
    expect(github.calls.contents).toEqual([]);
    expect(listing.some(item => item.number === 52)).toBe(false);
    expect(reconciliation.unresolved).toContain(52);
  });

  it("does not turn clean runs skipped by the definition budget into save-coverage obligations", async () => {
    const contents = Object.fromEntries(Array.from({ length: 50 }, (_, i) => [`sha-${101 + i}:.github/workflows/triage.lock.yml`, `env:\n  GH_AW_ROUTING_GENERATION: "${GENERATION}"\n`]));
    const github = fakeGitHub(null, { runs: Array.from({ length: 50 }, (_, i) => paginationRun(150 - i, { conclusion: "skipped", head_sha: `sha-${150 - i}` })), contents });
    const state = {
      ...emptyState("triage"),
      generation: { hash: GENERATION, since_run: 1 },
      last_run: 100,
      reconciled_through: 100,
      unexplained: 2,
      unexplained_window: { runs: [99, 100], charged: [99, 100] },
    };
    const evidence = await listRuns({
      githubClient: github,
      owner: "octo",
      repo: "repo",
      workflowFile: "triage.lock.yml",
      workflowPath: ".github/workflows/triage.lock.yml",
      defaultBranch: "main",
      runId: "9151",
      runNumber: 151,
      state,
      runs: [],
      generation: GENERATION,
    });
    expect(evidence.reconciliation).toMatchObject({ verified: true, unresolved: [] });
    expect(evidence.listing.filter(run => run.generation === GENERATION)).toHaveLength(16);
    expect(github.calls.contents).toHaveLength(16);
  });

  it("retries a missing save after a temporary definition read failure without deferring clean saves", async () => {
    const github = fakeGitHub(null, {
      runs: [paginationRun(53, { head_sha: "missing" }), paginationRun(52, { head_sha: "shared", conclusion: "failure" }), paginationRun(51, { head_sha: "shared" })],
      jobs: {
        9052: [
          { name: "agent", started_at: runCreatedAt(52), conclusion: "failure" },
          { name: "push_routing_history", conclusion: "failure" },
        ],
      },
      contents: { shared: `env:\n  GH_AW_ROUTING_GENERATION: "${GENERATION}"\n` },
    });
    const getContent = github.rest.repos.getContent;
    const failedRead = vi.fn(async () => {
      throw Object.assign(new Error("Service unavailable"), { status: 503 });
    });
    github.rest.repos.getContent = args => (args.ref === "shared" ? failedRead() : getContent(args));
    const options = {
      githubClient: github,
      owner: "octo",
      repo: "repo",
      workflowFile: "triage.lock.yml",
      workflowPath: ".github/workflows/triage.lock.yml",
      defaultBranch: "main",
      runId: "9054",
      runNumber: 54,
      state: { ...emptyState("triage"), generation: { hash: GENERATION, since_run: 1 }, last_run: 50, reconciled_through: 50 },
      runs: [],
      generation: GENERATION,
    };
    const first = await listRuns(options);
    expect(failedRead).toHaveBeenCalledOnce();
    expect(first.reconciliation.unresolved).toEqual([52]);
    expect(first.listing).toEqual([
      { id: "9051", number: 51, conclusion: "success" },
      { id: "9053", number: 53, conclusion: "success" },
    ]);

    github.rest.repos.getContent = getContent;
    const retried = await listRuns({ ...options, runId: "9055", runNumber: 55, state: { ...options.state, reconciled_through: 54, unresolved_runs: first.reconciliation.unresolved } });
    expect(retried.reconciliation).toMatchObject({ unresolved: [], resolved: [52] });
    expect(retried.listing).toMatchObject([{ number: 52, generation: GENERATION, agent_ran: true }]);
    expect(github.calls.contents.map(call => call.ref)).toEqual(["missing", "shared"]);
  });

  it.each([false, true])("reports charge recovery without promising coverage recovery (workflow edit: %s)", async edited => {
    const remote = bareRemote();
    seedHistory(
      remote,
      {
        ...emptyState("triage"),
        generation: { hash: GENERATION, since_run: 1 },
        last_run: 300,
        reconciled_through: 0,
        unexplained: 2,
        unexplained_window: { runs: Array.from({ length: 50 }, (_, i) => 251 + i), charged: [251, 252] },
      },
      []
    );
    await save(remote, 301, "success", { generation: edited ? `${"c".repeat(64)}:${"d".repeat(64)}` : GENERATION });
    expect(remoteState(remote)).toMatchObject({ unexplained: edited ? 0 : 1, reconciled_through: 0 });
    const summary = global.core.summary.addRaw.mock.calls.map(([text]) => text).join("\n");
    expect(summary).toContain("reconciliation_unverified");
    expect(summary).not.toContain("exploration resumed");
    if (!edited) expect(summary).toContain("unexplained-run pause cleared");
  });

  it("verifies reconciled default-branch run definitions for sliding-window aging while keeping pull_request_target unsaved charges unverified", async () => {
    const remote = bareRemote();
    const OLD_GEN = `${"e".repeat(64)}:${"f".repeat(64)}`;
    // Seed 49 verified runs #2..#50 with 2 charges (#2 and #30), so exploration is paused.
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
          runs: Array.from({ length: 49 }, (_, i) => 2 + i),
          charged: [2, 30],
        },
      },
      []
    );
    const agent = { name: "agent", conclusion: "failure", started_at: "2026-11-24T09:00:00Z" };
    const writer = conclusion => ({ name: "push_routing_history", conclusion, started_at: "2026-11-24T09:10:00Z" });
    const github = fakeGitHub(remote, {
      runs: [
        // #53: verified current-definition clean skipped run -> advances window.
        paginationRun(53, { conclusion: "skipped", head_sha: "sha-current" }),
        // #52: older-definition clean run -> settles coverage without aging window.
        paginationRun(52, { conclusion: "skipped", head_sha: "sha-old" }),
        // #51: pull_request_target unsaved run -> unverified conservative charge without aging window.
        paginationRun(51, { event: "pull_request_target", head_branch: "fork-pr", conclusion: "failure", head_sha: "sha-pr" }),
        paginationRun(50, { head_sha: "sha-current" }),
      ],
      jobs: { 9051: [agent, writer("failure")] },
      contents: {
        "sha-current:.github/workflows/triage.lock.yml": `env:\n  GH_AW_ROUTING_GENERATION: "${GENERATION}"\n`,
        "sha-old:.github/workflows/triage.lock.yml": `env:\n  GH_AW_ROUTING_GENERATION: "${OLD_GEN}"\n`,
        "sha-pr:.github/workflows/triage.lock.yml": `env:\n  GH_AW_ROUTING_GENERATION: "${GENERATION}"\n`,
      },
    });

    await save(remote, 54, "success", { github });
    // Never reads pull_request_target head_sha ("sha-pr").
    expect(github.calls.contents.map(c => c.ref)).not.toContain("sha-pr");
    // Verified #53 + own #54 bring verified count from 49 -> 50 (#3..#50, #53, #54), displacing #2!
    // Unverified #51 stays in unverified, so unexplained is 2 (#30 + unverified #51).
    const state = remoteState(remote);
    expect(state.reconciled_through).toBe(54);
    expect(state.unexplained_window.runs).toHaveLength(50);
    expect(state.unexplained_window.runs[0]).toBe(3);
    expect(state.unexplained_window.runs.slice(-2)).toEqual([53, 54]);
    expect(state.unexplained_window.charged).toEqual([30]);
    expect(state.unexplained_window.unverified).toEqual([51]);
    expect(state.unexplained).toBe(2);
    expect(remoteRuns(remote)).toMatchObject([
      { number: 51, generation: null, unexplained: true, note: "unsaved" },
      { number: 54, generation: GENERATION, unexplained: false, note: null },
    ]);
  });

  it("keeps aged-out unresolved_runs unresolved with 0 getWorkflowRun calls and strips legacy ID/cursor/first_write fields", async () => {
    const remote = bareRemote();
    seedHistory(
      remote,
      {
        ...emptyState("triage"),
        generation: { hash: GENERATION, since_run: 1 },
        last_run: 900,
        first_write_run: 12,
        reconciled_through: 900,
        unresolved_runs: [2],
        unresolved_run_ids: { "2": "9002" },
        unresolved_lookup_cursor: 2,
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
    expect(finalState).not.toHaveProperty("first_write_run");
    expect(finalState).not.toHaveProperty("unresolved_run_ids");
    expect(finalState).not.toHaveProperty("unresolved_lookup_cursor");
  });

  it("resolves a retained older-generation failed save without charging it to the new generation", async () => {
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
      contents: {
        "sha-gen1:.github/workflows/triage.lock.yml": `env:\n  GH_AW_ROUTING_GENERATION: "${GENERATION}"\n`,
      },
    });

    await save(remote, 102, "success", { generation: NEW_GENERATION, github });
    expect(remoteRuns(remote).map(({ number, note, generation }) => ({ number, note, generation }))).toEqual([
      { number: 99, note: "older_definition", generation: GENERATION },
      { number: 102, note: null, generation: NEW_GENERATION },
    ]);
    expect(remoteState(remote)).toMatchObject({ unexplained: 0, reconciled_through: 102, unresolved_runs: [] });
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
    expect(remoteState(remote)).toMatchObject({ last_run: 5000, reconciled_through: 5000, unresolved_runs: [], unexplained: 1 });
    expect(remoteRuns(remote).filter(line => line.number === 4880)).toEqual([expect.objectContaining({ number: 4880, note: "unsaved" })]);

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
        mode: "observe",
        scope: "copilot/cost/shared",
        observation: { outcome: "success" },
        pair: PAIR,
        cost: { credits: 1, model_credits: 1, tokens: null },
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
      expectedLine: { outcome: "failure", counted: true, note: null },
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
  ])("produces identical observe-mode verdicts and runs.jsonl rows for $name", async scenario => {
    const { fullSessionPath, fallbackSessionPath, fullEvents, fallbackEvents, subAgentModels } = buildParitySessions(scenario);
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
          GH_AW_ROUTING_MODE: "observe",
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
        expectedLine: { mode: "live", role: "test", outcome: "failure", counted: true, note: null },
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
          mode: "live",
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
      mode: "live",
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

  it("extracts firewall.routing_learning receipts from unified sessions and formats live run summaries", () => {
    const events = [
      {
        type: "firewall.model_routing",
        data: { stage: "selection", selectedProvider: "copilot", wireModel: "model-a", selectedEffort: "high", selectionSource: "router" },
        provenance: { component: "firewall", phase: "agent" },
      },
      {
        type: "firewall.model_routing",
        data: { stage: "request", requestId: "r1", routed: "as_selected", requestedModel: "model-a" },
        provenance: { component: "firewall", phase: "agent" },
      },
      {
        type: "firewall.token_usage",
        data: { requestId: "r1", provider: "copilot", aic: 15.3, usage: { inputTokens: 100, cacheReadInputTokens: 0, cacheCreationInputTokens: 0, outputTokens: 20 } },
        provenance: { component: "firewall", phase: "agent" },
      },
      {
        type: "firewall.routing_learning",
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
    const summary = formatRunSummary({
      runId: "9042",
      branch: BRANCH,
      mode: "live",
      own: { pair: "github-copilot/model-a@high", outcome: "success", counted: true, note: null },
      evidence: ev,
      config: { exploreReason: "clear" },
      anomalies: ["incumbent switched github-copilot/model-b@high -> github-copilot/model-a@high"],
    });
    expect(summary).toContain("ordinary: `github-copilot/model-b@high`");
    expect(summary).toContain("selected: `github-copilot/model-a@high`");
    expect(summary).toContain("actual: `github-copilot/model-a@high`");
    expect(summary).toContain("estimated 12 credits at selection");
    expect(summary).toContain("15.3 actually spent");
    expect(summary).toContain("Transitions and anomalies:");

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
        type: "firewall.routing_learning",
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
      mode: "live",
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
      mode: "live",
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
    expect(sessionEvidence(unservedDevEvents).servedMain).toBeUndefined();
    const unknownActualSummary = formatRunSummary({
      runId: "9042",
      branch: BRANCH,
      mode: "live",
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
        GH_AW_ROUTING_MODE: "live",
        GH_AW_ROUTING_ENGINE: "copilot",
        GH_AW_ROUTING_GOAL: "cost",
        GH_AW_ROUTING_ENABLED: "false",
      },
    });
    expect(githubClient.rest.git.createCommit).not.toHaveBeenCalled();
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

  it("restarts an un-upgraded v2 branch cleanly as v3, clears old runs.jsonl, and fences out-of-order lower runs on push-conflict retry", async () => {
    const remote = bareRemote();
    const seedDir = fs.mkdtempSync(path.join(root, "seed-v2-"));
    git(seedDir, "init");
    git(seedDir, "remote", "add", "origin", remote);
    git(seedDir, "checkout", "-b", BRANCH);
    const v2State = {
      v: 2,
      workflow: "triage",
      seq: 20,
      generation: { hash: GENERATION, since_run: 1 },
      reset_after_run: 0,
      last_run: 100,
      reconciled_through: 100,
      unresolved_runs: [],
      unexplained: 2,
      scopes: {
        "copilot/cost/shared": {
          incumbent: "github-copilot/model-b@high",
          last_role: "serve",
          last_success_seq: 20,
          pairs: {
            "github-copilot/model-b@high": {
              history: [[20, "2026-11-20T00:00:00Z", true, 20, 20, null]],
              credits: 20,
              model_credits: 20,
              bills: 1,
              streak: 0,
              tests: 0,
              suspended: null,
              seen: "2026-11-20T00:00:00Z",
              summary: { runs: 1, rate: 0.916, hopeful: 0.999 },
            },
          },
        },
      },
      updated: { run: "9100", at: "2026-11-20T00:00:00Z" },
    };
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
    fs.writeFileSync(path.join(seedDir, "state.json"), `${JSON.stringify(v2State)}\n`);
    fs.writeFileSync(path.join(seedDir, "runs.jsonl"), `${JSON.stringify(oldV2Run)}\n`);
    git(seedDir, "add", "state.json", "runs.jsonl");
    git(seedDir, "-c", "user.name=test", "-c", "user.email=test@example.com", "commit", "-m", "Seed v2 history");
    git(seedDir, "push", "origin", BRANCH);

    const makeLiveSession = (runNum, outcome, { quality = null, before = null, after = PAIR, role = "serve" } = {}) => {
      const file = path.join(root, `live-v3-${runNum}.jsonl`);
      const events = [
        { type: "firewall.model_routing", data: { stage: "selection", selectedProvider: "copilot", wireModel: "model-a", selectedEffort: "high" }, provenance: { component: "firewall", phase: "agent" } },
        {
          type: "firewall.routing_learning",
          data: {
            v: 2,
            workflow: "triage",
            run: { id: String(9000 + runNum), attempt: 1 },
            generation: GENERATION,
            mode: "live",
            scope: "copilot/cost/shared",
            role,
            selected: PAIR,
            ordinary: PAIR,
            would: null,
            incumbent: { before, after },
            reason: "incumbent_chosen",
          },
          provenance: { component: "firewall", phase: "agent", path: "sandbox/firewall/logs/api-proxy-logs/adaptive-selection.jsonl" },
        },
        { type: "routing.observation", data: { outcome }, provenance: { component: "collector", phase: "conclusion" } },
      ];
      if (quality) {
        events.push({ type: "eval.result", data: { id: "routing_quality", answer: quality }, provenance: { component: "eval", phase: "evals" } });
      }
      fs.writeFileSync(file, events.map(e => `${JSON.stringify(e)}\n`).join(""));
      return file;
    };

    // Simulate run #101 racing against run #102 on the v2 branch: #102 lands first (with a quality NO loss)
    // and anchors v3 at #102 with reset_after_run: 101; #101 hits a push conflict, retries against v3,
    // and is cleanly fenced off as before_reset without entering scopes or altering reconciled_through.
    const session101 = makeLiveSession(101, "success");
    const session102 = makeLiveSession(102, "success", { quality: "NO" });
    let injected102 = false;
    const realPush = signedPush(remote);
    const racingPush = async opts => {
      if (!injected102) {
        injected102 = true;
        await save(remote, 102, "success", { github: fakeGitHub(remote), mode: "live", exploreAllowed: false, session: session102 });
        throw new Error("422 Reference cannot be updated (push conflict)");
      }
      return realPush(opts);
    };

    await main({
      github: fakeGitHub(remote),
      pushSignedCommitsFn: racingPush,
      execGetExecOutput: lsRemote,
      sleepFn: async () => {},
      workspaceDir: fs.mkdtempSync(path.join(root, "ws-101-")),
      context: { repo: { owner: "octo", repo: "demo" }, runId: 9101, runNumber: 101, payload: { repository: { default_branch: "main" } } },
      env: {
        GH_AW_ROUTING_WORKFLOW: "triage",
        GH_AW_ROUTING_GENERATION: GENERATION,
        GH_AW_ROUTING_MODE: "live",
        GH_AW_ROUTING_ENGINE: "copilot",
        GH_AW_ROUTING_GOAL: "cost",
        GH_AW_ROUTING_SESSION_FILE: session101,
        GH_AW_ROUTING_EXPLORE_ALLOWED: "false",
        GH_AW_ROUTING_EXPLORE_REASON: "listing_incomplete",
        GITHUB_WORKFLOW_REF: "octo/demo/.github/workflows/triage.lock.yml@refs/heads/main",
        GH_TOKEN: "test-token",
        GITHUB_SERVER_URL: "https://github.com",
      },
      remoteUrl: remote,
    });

    const finalState = remoteState(remote);
    const finalRuns = remoteRuns(remote);
    expect(finalState).toMatchObject({
      v: 3,
      workflow: "triage",
      generation: { hash: GENERATION, since_run: 102 },
      reset_after_run: 101,
      last_run: 102,
      reconciled_through: 102,
      unresolved_runs: [],
      unexplained: 0,
    });
    // Anchor run #102 had quality NO -> counted as failure (last_ok: false), so write-time guard kept incumbent null.
    expect(finalState.scopes["copilot/cost/shared"].incumbent).toBeNull();
    expect(finalState.scopes["copilot/cost/shared"].seq).toBe(1);
    expect(finalState.scopes["copilot/cost/shared"].pairs[PAIR].summary.last_ok).toBe(false);
    expect(finalState.scopes["copilot/cost/shared"].pairs[PAIR].history).toHaveLength(1);
    // Old v2 run #100 was cleared; only #102 (counted) and #101 (before_reset) remain.
    expect(finalRuns.map(r => ({ number: r.number, counted: r.counted, note: r.note }))).toEqual([
      { number: 102, counted: true, note: null },
      { number: 101, counted: false, note: "before_reset" },
    ]);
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
          { type: "firewall.routing_learning", data: receipt, provenance: { component: "firewall", phase: "agent", path: "sandbox/firewall/logs/api-proxy-logs/adaptive-selection.jsonl" } },
          { type: "routing.observation", data: { outcome }, provenance: { component: "collector", phase: "conclusion" } },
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
    await save(remote, 1, "success", { github: fakeGitHub(remote), mode: "live", exploreAllowed: true, session: mkSession(1, "model-b", "success", mkReceipt(1, MODEL_B, "serve", null, MODEL_B)) });
    await save(remote, 2, "success", { github: fakeGitHub(remote), mode: "live", exploreAllowed: true, session: mkSession(2, "model-a", "success", mkReceipt(2, PAIR, "test", MODEL_B, MODEL_B)) });

    // Run #4 proposes promoting model-a (skip outcome), but #3 (failing test on model-a) lands first and forces a retry.
    const session3 = mkSession(3, "model-a", "failure", mkReceipt(3, PAIR, "test", MODEL_B, MODEL_B));
    const session4 = mkSession(4, "model-a", "skip", mkReceipt(4, PAIR, "serve", MODEL_B, PAIR));
    let injected3 = false;
    const realPush = signedPush(remote);
    const racingPush = async opts => {
      if (!injected3) {
        injected3 = true;
        await save(remote, 3, "failure", { github: fakeGitHub(remote), mode: "live", exploreAllowed: true, session: session3 });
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
        GH_AW_ROUTING_MODE: "live",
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
    await save(remote, 1, null, { github: fakeGitHub(remote), mode: "live", exploreAllowed: true, session: writeSession(1, [preSelectionFailure]) });
    await save(remote, 2, null, {
      github: fakeGitHub(remote),
      mode: "live",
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
});
