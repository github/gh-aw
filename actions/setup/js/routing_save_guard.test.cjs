import { describe, expect, it } from "vitest";

const req = require;
const { checkRoutingSaveCoverage, epochSeconds, isBotAccount, isDefaultBranchWorkflowRef, isEligibleRun, oldestCreatedSecond, runCreatedSecond, settledMinRunNumber, verifyPullRequestTrust, workflowPathFromRef, workflowRefTarget } =
  req("./routing_save_guard.cjs");

const run = (run_number, overrides = {}) => ({ run_number, event: "push", head_branch: "main", status: "completed", conclusion: "success", ...overrides });
const running = { status: "in_progress", conclusion: null };
const failure = { conclusion: "failure" };
const through = (n, unresolved_runs = []) => ({ last_run: n, reconciled_through: n, reset_after_run: 0, unresolved_runs });
const check = (state, runs, extra = {}) => checkRoutingSaveCoverage({ state, runNumber: 11, defaultBranch: "main", runs, pagesVerified: true, reachesStart: false, ...extra });
const clear = { hasUnsaved: false, listingIncomplete: false };

describe("live routing save coverage", () => {
  const delayed = [run(12, failure), run(11, running), run(10)];

  it("checks a higher-numbered run that finished before this decision, until it is reconciled", () => {
    expect(check(through(10), delayed)).toEqual({ ...clear, hasUnsaved: true });
    expect(check(through(12, [11]), delayed)).toEqual(clear);
    expect(check(through(12, [12]), delayed)).toEqual({ ...clear, hasUnsaved: true });
  });

  it("retains a completion visible on a later page even if the first page still showed it running", () => {
    expect(check(through(10), [run(12, running), ...delayed])).toEqual({ ...clear, hasUnsaved: true });
  });

  it("requires the tracked run itself, not just an older page boundary", () => {
    const state = through(12, [9]);
    expect(check(state, [run(12), run(8)], { reachesStart: true })).toEqual({ ...clear, listingIncomplete: true });
    expect(check({ ...state, reset_after_run: 9 }, [run(12), run(8)])).toEqual(clear);
    expect(check(state, [run(13, failure), run(8)])).toEqual({ hasUnsaved: true, listingIncomplete: true });
  });

  it("cannot infer page completeness from a low run number, including on a known new history", () => {
    for (const state of [through(10), null]) {
      expect(check(state, [run(11, running), run(10)], { pagesVerified: false })).toEqual({ ...clear, listingIncomplete: true });
    }
    expect(check(through(10), delayed, { pagesVerified: false })).toEqual({ hasUnsaved: true, listingIncomplete: true });
  });

  it.each([{}, "11", [9, null]])("withholds a test on malformed unresolved history (%j)", holes => {
    expect(check({ ...through(10), unresolved_runs: holes }, delayed)).toEqual({ ...clear, listingIncomplete: true });
  });

  it("does not use legacy last_run as verified coverage or mistake it for new history", () => {
    expect(check({ last_run: 12, reset_after_run: 0 }, delayed, { reachesStart: true })).toEqual({ ...clear, listingIncomplete: true });
    expect(check(null, [run(11, running)], { reachesStart: true })).toEqual(clear);
    expect(check({ ...through(0), last_run: 12 }, [run(11, running)])).toEqual({ ...clear, listingIncomplete: true });
    expect(check({ ...through(0), last_run: 10 }, [run(11, running), run(10)], { reachesStart: true })).toEqual({ ...clear, listingIncomplete: true });
  });

  it("requires the writer to catch up after a reset even if Actions returns a complete short listing", () => {
    const state = { ...through(100), reset_after_run: 100, last_run: 351 };
    const listing = [run(352, running), run(351)];
    const options = { runNumber: 352, reachesStart: true };
    expect(check(state, listing, options)).toEqual({ ...clear, listingIncomplete: true });
    expect(check({ ...state, reconciled_through: 351 }, listing, options)).toEqual(clear);
  });

  it.each([
    ["failure", true],
    [null, true],
    ["success", false],
  ])("checks attempt one (%s) while a re-run is active, on either listing", (first_attempt_conclusion, hasUnsaved) => {
    const rerun = run(10, { ...running, run_attempt: 2, first_attempt_conclusion });
    expect(check(through(9), [rerun, run(9)])).toEqual({ ...clear, hasUnsaved });
    expect(check(through(9), [run(9)], { activeRuns: [rerun] })).toEqual({ ...clear, hasUnsaved });
  });

  it("ignores an active first attempt and ineligible failures, but checks pull_request_target on a topic branch", () => {
    const runs = [run(14, running), run(13, { ...failure, event: "pull_request" }), run(12, { ...failure, head_branch: "topic" }), run(10)];
    expect(check(through(10), runs)).toEqual(clear);
    expect(check(through(10), [run(15, { ...failure, event: "pull_request_target", head_branch: "topic" }), ...runs])).toEqual({ ...clear, hasUnsaved: true });
  });

  it("combines first-attempt conclusions by run without letting a success erase an observed failure", () => {
    const rerun = run(10, { ...running, run_attempt: 2 });
    const success = { ...rerun, first_attempt_conclusion: "success" };
    expect(check(through(9), [rerun, run(9)], { activeRuns: [success] })).toEqual(clear);
    expect(check(through(9), [success, run(9)], { activeRuns: [rerun] })).toEqual(clear);
    expect(check(through(9), [success, run(9)], { activeRuns: [{ ...rerun, first_attempt_conclusion: "failure" }] })).toEqual({ ...clear, hasUnsaved: true });
  });
});

describe("shared save-guard timestamp and workflow-ref helpers", () => {
  it("converts whole-second timestamps, computes oldest second, and settles runs strictly above the oldest second", () => {
    expect(epochSeconds("2026-11-25T10:00:00.999Z")).toBe(1795600800);
    expect(runCreatedSecond({ created_at: "2026-11-25T10:00:00.999Z" })).toBe(1795600800);
    expect(runCreatedSecond({ created_at: "not-a-date" })).toBeNull();
    expect(runCreatedSecond({})).toBeNull();

    const runs = [
      { run_number: 12, created_at: "2026-11-25T10:00:02.100Z" },
      { run_number: 11, created_at: "2026-11-25T10:00:01.900Z" },
      { run_number: 10, created_at: "2026-11-25T10:00:01.100Z" },
    ];
    expect(oldestCreatedSecond([])).toBe(Infinity);
    expect(oldestCreatedSecond(runs)).toBe(1795600801);
    expect(oldestCreatedSecond([...runs, { run_number: 9 }])).toBeNaN();
    expect(settledMinRunNumber(runs)).toBe(12);
    expect(settledMinRunNumber([...runs, { run_number: 9 }])).toBe(Infinity);
  });

  it("extracts workflow ref targets and checks default-branch workflow refs", () => {
    expect(workflowRefTarget("octo/repo/.github/workflows/triage.lock.yml@refs/heads/main")).toBe("refs/heads/main");
    expect(workflowRefTarget("octo/repo@org/.github/workflows/triage.lock.yml@refs/heads/main")).toBe("refs/heads/main");
    expect(workflowRefTarget("refs/heads/main")).toBe("refs/heads/main");
    expect(workflowRefTarget("")).toBe("");

    expect(isDefaultBranchWorkflowRef("octo/repo/.github/workflows/triage.lock.yml@refs/heads/main", "main")).toBe(true);
    expect(isDefaultBranchWorkflowRef("octo/repo/.github/workflows/triage.lock.yml@refs/heads/feature", "main")).toBe(false);
    expect(isDefaultBranchWorkflowRef("octo/repo/.github/workflows/triage.lock.yml@refs/pull/7/merge", "main")).toBe(false);
    expect(isDefaultBranchWorkflowRef("octo/repo/.github/workflows/triage.lock.yml@refs/heads/main", "")).toBe(false);
    expect(isDefaultBranchWorkflowRef("", "main")).toBe(false);
  });

  it("ignores fork, bot, and non-default-base pull_request failures while flagging same-repo default-base pull_request failures", () => {
    const sameRepo = { repository: { id: 1, full_name: "octo/repo" }, head_repository: { id: 1, full_name: "octo/repo" }, actor: { login: "alice", type: "User" } };
    const fork = { repository: { id: 1, full_name: "octo/repo" }, head_repository: { id: 2, full_name: "forker/repo" }, actor: { login: "bob", type: "User" } };
    const dependabot = { ...sameRepo, actor: { login: "dependabot[bot]" } };
    const copilotBot = { ...sameRepo, actor: { login: "Copilot", type: "Bot" } };
    const releaseBase = { ...sameRepo, pull_requests: [{ base: { ref: "release" } }] };
    const ignoredRuns = [
      run(14, { ...failure, event: "pull_request", head_branch: "fork-pr", ...fork }),
      run(13, { ...failure, event: "pull_request", head_branch: "dependabot/npm", ...dependabot }),
      run(12, { ...failure, event: "pull_request", head_branch: "copilot/fix", ...copilotBot }),
      run(11, { ...failure, event: "pull_request", head_branch: "backport", ...releaseBase }),
      run(10),
    ];
    expect(check(through(10), ignoredRuns)).toEqual(clear);
    expect(check(through(10), [run(15, { ...failure, event: "pull_request", head_branch: "feat", ...sameRepo, pull_requests: [{ base: { ref: "main" } }] }), ...ignoredRuns])).toEqual({
      ...clear,
      hasUnsaved: true,
    });
    expect(check(through(10), [run(15, { ...failure, event: "pull_request", head_branch: "feat", ...sameRepo, pull_requests: [] }), ...ignoredRuns])).toEqual({
      ...clear,
      hasUnsaved: true,
    });
  });

  it("classifies pull_request run-list metadata and verifies pull_request lockfile trust", async () => {
    expect(isBotAccount({ login: "Copilot", type: "Bot" })).toBe(true);
    expect(isBotAccount({ login: "Copilot", type: "bot" })).toBe(true);
    expect(isBotAccount({ login: "dependabot[bot]" })).toBe(true);
    expect(isBotAccount(null, "renovate[bot]")).toBe(true);
    expect(isBotAccount({ login: "alice", type: "User" }, "alice")).toBe(false);

    const sameRepo = { repository: { id: 10, full_name: "octo/repo" }, head_repository: { id: 10, full_name: "octo/repo" }, actor: { login: "alice", type: "User" } };
    expect(isEligibleRun({ event: "pull_request", head_branch: "feat", ...sameRepo }, "main")).toBe(true);
    expect(isEligibleRun({ event: "pull_request", head_branch: "feat", ...sameRepo, pull_requests: [{ base: { ref: "main" } }] }, "main")).toBe(true);
    expect(isEligibleRun({ event: "pull_request", head_branch: "feat", ...sameRepo, pull_requests: [{ base: { ref: "release" } }] }, "main")).toBe(false);
    expect(isEligibleRun({ event: "pull_request", head_branch: "feat", ...sameRepo, actor: { login: "dependabot[bot]" } }, "main")).toBe(false);
    expect(isEligibleRun({ event: "pull_request", head_branch: "feat", ...sameRepo, actor: { login: "Copilot", type: "Bot" } }, "main")).toBe(false);
    const botRerun = run(10, { event: "pull_request", head_branch: "feat", ...sameRepo, run_attempt: 2, first_attempt_conclusion: "failure", triggering_actor: { login: "Copilot", type: "Bot" } });
    expect(isEligibleRun(botRerun, "main")).toBe(true);
    const humanRerun = run(10, { ...botRerun, actor: { login: "Copilot", type: "Bot" }, triggering_actor: sameRepo.actor });
    expect(isEligibleRun(humanRerun, "main")).toBe(false);
    expect(check(through(9), [botRerun, run(9)])).toEqual({ ...clear, hasUnsaved: true });
    expect(check(through(9), [humanRerun, run(9)])).toEqual(clear);
    expect(isEligibleRun({ event: "pull_request", head_branch: "feat", repository: { id: 10 }, head_repository: { id: 11 } }, "main")).toBe(false);
    expect(isEligibleRun({ event: "pull_request", head_branch: "feat", repository: { id: 10 }, head_repository: null }, "main")).toBe(false);
    expect(isEligibleRun({ event: "pull_request_review", head_branch: "feat", ...sameRepo }, "main")).toBe(false);
    expect(isEligibleRun({ event: "pull_request_review_comment", head_branch: "feat", ...sameRepo }, "main")).toBe(false);

    expect(workflowPathFromRef("octo/repo/.github/workflows/triage.lock.yml@refs/pull/7/merge", "octo", "repo")).toBe(".github/workflows/triage.lock.yml");
    expect(workflowPathFromRef("other/repo/.github/workflows/triage.lock.yml@refs/pull/7/merge", "octo", "repo")).toBeNull();
    expect(workflowPathFromRef("octo/repo/.github/workflows/../evil.yml@refs/pull/7/merge", "octo", "repo")).toBeNull();

    const execSha = "a".repeat(40);
    const blobSha = "b".repeat(40);
    const otherBlobSha = "c".repeat(40);
    const basePayload = {
      repository: { id: 10, default_branch: "main" },
      sender: { login: "alice", type: "User" },
      pull_request: { base: { ref: "main" }, head: { repo: { id: 10 } }, user: { login: "alice", type: "User" } },
    };
    const makeClient = (execBlob, defaultBlob, liveDefaultBranch = "main") => ({
      rest: {
        repos: {
          get: async () => ({ data: { default_branch: liveDefaultBranch } }),
          getContent: async ({ ref }) => {
            if (ref === execSha) return { data: { type: "file", sha: execBlob } };
            if (ref === `refs/heads/${liveDefaultBranch}`) return { data: { type: "file", sha: defaultBlob } };
            throw Object.assign(new Error("Not Found"), { status: 404 });
          },
        },
      },
    });
    const makeReq = ({ payload = basePayload, attempt = "1", actor = "alice", githubClient }) => ({
      githubClient,
      ctx: { repo: { owner: "octo", repo: "repo" }, sha: execSha, actor, payload },
      env: {
        GITHUB_RUN_ATTEMPT: attempt,
        GITHUB_WORKFLOW_REF: "octo/repo/.github/workflows/triage.lock.yml@refs/pull/7/merge",
        GITHUB_WORKFLOW_SHA: execSha,
        GITHUB_ACTOR: actor,
      },
    });

    expect(await verifyPullRequestTrust(makeReq({ githubClient: makeClient(blobSha, blobSha) }))).toEqual({
      trusted: true,
      defaultBranch: "main",
      workflowPath: ".github/workflows/triage.lock.yml",
      blobSha,
    });
    // Live default-branch switch (main -> stable) rejects PR even when stale event payload still says main.
    expect(await verifyPullRequestTrust(makeReq({ githubClient: makeClient(blobSha, blobSha, "stable") }))).toMatchObject({
      trusted: false,
      reason: "untrusted_pull_request",
    });
    expect(await verifyPullRequestTrust(makeReq({ githubClient: makeClient(blobSha, otherBlobSha) }))).toMatchObject({
      trusted: false,
      reason: "lockfile_mismatch",
    });
    expect(
      await verifyPullRequestTrust(
        makeReq({
          githubClient: {
            rest: {
              repos: {
                get: async () => ({ data: { default_branch: "main" } }),
                getContent: async () => Promise.reject(new Error("502 Bad Gateway")),
              },
            },
          },
        })
      )
    ).toMatchObject({ trusted: false, reason: "lockfile_verification_failed" });
    expect(
      await verifyPullRequestTrust(
        makeReq({
          githubClient: { rest: { repos: { get: async () => Promise.reject(new Error("503 Unavailable")) } } },
        })
      )
    ).toMatchObject({ trusted: false, reason: "lockfile_verification_failed" });
    expect(await verifyPullRequestTrust(makeReq({ attempt: "2", githubClient: makeClient(blobSha, blobSha) }))).toMatchObject({
      trusted: false,
      reason: "rerun",
    });
    expect(
      await verifyPullRequestTrust(
        makeReq({
          payload: { ...basePayload, pull_request: { ...basePayload.pull_request, head: { repo: { id: 99 } } } },
          githubClient: makeClient(blobSha, blobSha),
        })
      )
    ).toMatchObject({ trusted: false, reason: "untrusted_pull_request" });
    // Rejects both [bot]-suffix logins without type and non-[bot] logins with type: "Bot" (sender or author).
    expect(
      await verifyPullRequestTrust(
        makeReq({
          payload: { ...basePayload, pull_request: { ...basePayload.pull_request, user: { login: "dependabot[bot]" } } },
          githubClient: makeClient(blobSha, blobSha),
        })
      )
    ).toMatchObject({ trusted: false, reason: "untrusted_pull_request" });
    expect(
      await verifyPullRequestTrust(
        makeReq({
          payload: { ...basePayload, pull_request: { ...basePayload.pull_request, user: { login: "Copilot", type: "Bot" } } },
          githubClient: makeClient(blobSha, blobSha),
        })
      )
    ).toMatchObject({ trusted: false, reason: "untrusted_pull_request" });
    expect(
      await verifyPullRequestTrust(
        makeReq({
          actor: "Copilot",
          payload: { ...basePayload, sender: { login: "Copilot", type: "Bot" } },
          githubClient: makeClient(blobSha, blobSha),
        })
      )
    ).toMatchObject({ trusted: false, reason: "untrusted_pull_request" });
    expect(
      await verifyPullRequestTrust(
        makeReq({
          payload: { ...basePayload, pull_request: { ...basePayload.pull_request, base: { ref: "release" } } },
          githubClient: makeClient(blobSha, blobSha),
        })
      )
    ).toMatchObject({ trusted: false, reason: "untrusted_pull_request" });
  });
});
