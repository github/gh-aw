"use strict";

if (process.env.AW_RECOVERY_TEST_MOCK === "1") {
  const assert = require("node:assert/strict");
  const fs = require("node:fs");
  const childProcess = require("node:child_process");

  function fixtureFromEnvironment() {
    return JSON.parse(fs.readFileSync(process.env.AW_RECOVERY_TEST_FIXTURE, "utf8"));
  }

  global.fetch = async (input, options) => {
    assert.equal(options.method, "GET");
    const url = new URL(input);
    const fixture = fixtureFromEnvironment();
    const path = url.pathname;
    if (fixture.apiStatus) return new Response("mock API failure", { status: fixture.apiStatus });
    if (/\/actions\/runs\/\d+$/.test(path)) {
      return new Response(JSON.stringify(fixture.run), { status: 200 });
    }
    if (/\/actions\/runs\/\d+\/attempts\/\d+\/jobs$/.test(path)) {
      return new Response(JSON.stringify({ total_count: fixture.jobs.length, jobs: fixture.jobs }), { status: 200 });
    }
    if (path.endsWith("/issues")) {
      const page = Number(url.searchParams.get("page"));
      const perPage = Number(url.searchParams.get("per_page"));
      const start = (page - 1) * perPage;
      return new Response(JSON.stringify(fixture.issues.slice(start, start + perPage)), { status: 200 });
    }
    throw new Error("unexpected offline GitHub API endpoint");
  };

  childProcess.execFileSync = (command, args) => {
    assert.equal(command, "gh");
    assert.deepEqual(args.slice(0, 3), ["run", "view", String(81234)]);
    assert.ok(args.includes("--attempt"));
    assert.ok(args.includes("--job"));
    assert.ok(args.includes("--log"));
    const fixture = fixtureFromEnvironment();
    assert.equal(args[args.indexOf("--repo") + 1], `github.com/${fixture.repository}`);
    if (!fixture.logAvailable) {
      const error = new Error("offline fixture has no retained job logs");
      error.stdout = Buffer.alloc(0);
      error.stderr = Buffer.from("HTTP 410");
      throw error;
    }
    return fixture.logText;
  };
} else {
  const assert = require("node:assert/strict");
  const fs = require("node:fs");
  const path = require("node:path");
  const { spawnSync } = require("node:child_process");
  const { after, test } = require("node:test");
  const {
    GitHubReadClient,
    captureErrorWindow,
    classifyInventory,
    fetchCompleteInventory,
    getHmacKey,
    headlineOnlyRecovery,
    rereadSource,
    reviewPrefetch,
    signRecord,
    verifyRecordBytes,
  } = require("../.github/scripts/aw_failure_recovery.cjs");

  const repository = "octo/gh-aw-demo";
  const workflowPath = ".github/workflows/npm-ci.lock.yml";
  const runId = 81234;
  const attempt = 2;
  const jobId = 98234;
  const jobName = "build";
  const stepName = "Install dependencies";
  const hmacKey = Buffer.from("0123456789abcdef0123456789abcdef").toString("base64");
  const workRoot = path.join(process.cwd(), `.aw-failure-recovery-test-${process.pid}`);
  const cases = [
    {
      name: "tracked timeout",
      errorCode: "ETIMEDOUT",
      expected: { decision: "tracked", issue_number: 101 },
      issues: [
        {
          id: 501,
          number: 101,
          state: "open",
          title: "[aw] Failed jobs: npm-ci",
          body: `<!-- gh-aw-agentic-workflow: aw-failure-investigator, gh-aw-tracker-id: aw-failure-investigator -->\n\n## Executive summary\nThis report groups a repeated dependency installation failure for maintainer review.\n\n## Failure cluster table\n| Affected workflow | Failed step | Error signature |\n| --- | --- | --- |\n| \`${workflowPath}\` | \`Install dependencies\` (\`npm ci\`) | \`ETIMEDOUT\` |\n\n## Evidence\nSource run 81234 recorded the representative failure.`,
          labels: [{ name: "agentic-workflows" }],
        },
      ],
    },
    {
      name: "same headline different error",
      errorCode: "ERESOLVE",
      expected: { decision: "new" },
      issues: [
        {
          id: 502,
          number: 102,
          state: "open",
          title: "Install dependencies failed",
          body: `<!-- gh-aw-tracker-id: aw-failure-investigator -->\n\n## Failure cluster table\n| Affected workflow | Failed step | Error signature |\n| --- | --- | --- |\n| \`${workflowPath}\` | \`npm ci\` | \`ETIMEDOUT\` |`,
          labels: [{ name: "agentic-workflows" }],
        },
      ],
    },
    {
      name: "closed tracker is absent from the fresh open inventory",
      errorCode: "EAI_AGAIN",
      expected: { decision: "new" },
      issues: [],
    },
    {
      name: "unstructured plausible tracker",
      errorCode: "ECONNRESET",
      expected: { decision: "incomplete" },
      issues: [
        {
          id: 503,
          number: 103,
          state: "open",
          title: "Install dependencies failed",
          body: "<!-- gh-aw-agentic-workflow: npm-ci, gh-aw-tracker-id: generic -->\nPackage installation failed.",
          labels: [{ name: "agentic-workflows" }],
        },
      ],
    },
  ];

  function makeLog(errorCodes, extraLines = []) {
    const prefix = `${jobName}\t${stepName}\t2026-06-01T00:00:00.0000000Z `;
    const lines = [`${prefix}Run npm ci`, ...errorCodes.map(code => `${prefix}npm ERR! code ${code}`), ...extraLines, `${prefix}Error: Process completed with exit code 1.`];
    return `${lines.join("\n")}\n`;
  }

  function makeFixture(testCase, overrides = {}) {
    const logText = overrides.logText ?? makeLog([testCase.errorCode]);
    const window = captureErrorWindow(logText);
    const run = {
      id: runId,
      run_attempt: attempt,
      status: "completed",
      conclusion: "failure",
      path: `${workflowPath}@refs/heads/main`,
      repository: { full_name: repository },
    };
    const job = {
      id: jobId,
      run_id: runId,
      run_attempt: attempt,
      name: jobName,
      conclusion: "failure",
      steps: [
        { name: stepName, conclusion: "failure" },
        { name: "Upload logs", conclusion: "success" },
      ],
    };
    const failure = {
      run_id: runId,
      workflow_name: "npm-ci",
      workflow_path: workflowPath,
      conclusion: "failure",
      failed_steps: [{ job_id: jobId, job_name: jobName, step_name: stepName }],
      truncated_error_logs: [
        {
          job_id: jobId,
          job_name: jobName,
          line_count: window.capturedLines.length,
          tail_lines: window.capturedLines.join("\n"),
          capture_likely_missed_fault: !window.hasFaultMarker,
        },
      ],
    };
    return {
      repository,
      run,
      jobs: [job],
      logText,
      logAvailable: true,
      issues: testCase.issues,
      prefetch: {
        generated_at: "2026-12-22T00:00:00.000Z",
        repository,
        lookback_window: "6h",
        failed_run_ids: [runId],
        failures: [failure],
        existing_tracking_issues: [{ number: 999, title: "Stale prefetch must not authorize a match", state: "open" }],
      },
      ...overrides,
    };
  }

  function apiFor(fixture, overrides = {}) {
    return {
      async getRun() {
        return overrides.run || fixture.run;
      },
      async getJobs() {
        return overrides.jobs || fixture.jobs;
      },
      async getJobLog() {
        if (overrides.logResult) return overrides.logResult;
        return fixture.logAvailable ? { available: true, text: fixture.logText } : { available: false, status: 410 };
      },
      async listIssues() {
        if (overrides.issues) return overrides.issues;
        return fixture.issues;
      },
    };
  }

  function ids() {
    return { repository, runId, attempt, jobId };
  }

  function compareExpected(actual, expected) {
    assert.equal(actual.decision, expected.decision, JSON.stringify(actual));
    if (expected.issue_number != null) assert.equal(actual.issue_number, expected.issue_number);
  }

  function metricFor(actual, expected) {
    if (actual.decision === "incomplete") {
      return expected.decision === "incomplete" ? "justified_abstentions" : "unnecessary_abstentions";
    }
    if (actual.decision === expected.decision && (expected.issue_number == null || actual.issue_number === expected.issue_number)) {
      return "correct";
    }
    return "wrong";
  }

  function spawnCli(command, args, fixturePath) {
    const child = spawnSync(process.execPath, ["--require", __filename, path.join(process.cwd(), ".github/scripts/aw_failure_recovery.cjs"), command, ...args], {
      cwd: process.cwd(),
      encoding: "utf8",
      env: {
        ...process.env,
        AW_RECOVERY_TEST_MOCK: "1",
        AW_RECOVERY_TEST_FIXTURE: fixturePath,
        AW_RECOVERY_HMAC_KEY: hmacKey,
        GH_TOKEN: "offline-fixture-token",
      },
    });
    assert.equal(child.status, 0, child.stderr);
    return JSON.parse(child.stdout);
  }

  after(() => {
    fs.rmSync(workRoot, { recursive: true, force: true });
  });

  test("compares uninterrupted review, targeted reread and detached resume across processes", async t => {
    fs.mkdirSync(workRoot, { recursive: true, mode: 0o700 });
    fs.chmodSync(workRoot, 0o700);
    const evidenceCounts = { correct: 0, wrong: 0, justified_abstentions: 0, unnecessary_abstentions: 0 };
    const targetedCounts = { correct: 0, wrong: 0, justified_abstentions: 0, unnecessary_abstentions: 0 };
    const savedCounts = { correct: 0, wrong: 0, justified_abstentions: 0, unnecessary_abstentions: 0 };
    const headlineCounts = { correct: 0, wrong: 0, justified_abstentions: 0, unnecessary_abstentions: 0 };

    for (const [index, testCase] of cases.entries()) {
      const fixture = makeFixture(testCase);
      const caseDir = path.join(workRoot, `case-${index}`);
      fs.mkdirSync(caseDir, { mode: 0o700 });
      const fixturePath = path.join(caseDir, "offline-github-fixture.json");
      const prefetchPath = path.join(caseDir, "sanitized-aw-prefetch.json");
      const recordPath = path.join(caseDir, "handoff.json");
      const signaturePath = path.join(caseDir, "handoff.sig");
      fs.writeFileSync(fixturePath, JSON.stringify(fixture), { mode: 0o600 });
      fs.writeFileSync(prefetchPath, JSON.stringify(fixture.prefetch), { mode: 0o600 });

      const uninterrupted = await reviewPrefetch({
        ids: ids(),
        payload: fixture.prefetch,
        api: apiFor(fixture),
      });
      const targetedReread = await rereadSource({ ids: ids(), api: apiFor(fixture) });
      compareExpected(uninterrupted, testCase.expected);
      compareExpected(targetedReread, testCase.expected);
      evidenceCounts[metricFor(uninterrupted, testCase.expected)] += 1;
      targetedCounts[metricFor(targetedReread, testCase.expected)] += 1;

      const cliArgs = ["--repo", repository, "--run", String(runId), "--attempt", String(attempt), "--job", String(jobId)];
      const cliReview = spawnCli("review", [...cliArgs, "--prefetch", prefetchPath], fixturePath);
      const cliReread = spawnCli("reread", cliArgs, fixturePath);
      compareExpected(cliReview, testCase.expected);
      compareExpected(cliReread, testCase.expected);

      const captured = spawnCli("capture", [...cliArgs, "--prefetch", prefetchPath, "--record", recordPath, "--signature", signaturePath], fixturePath);
      assert.equal(captured.status, "captured", `${testCase.name}: ${captured.reason || ""}`);
      const savedRecord = JSON.parse(fs.readFileSync(recordPath, "utf8"));
      assert.deepEqual(Object.keys(savedRecord), ["version", "repository", "tracking_destination", "workflow_path", "source_run_id", "source_attempt", "job_id", "step", "error_code"]);
      assert.equal(savedRecord.error_code, testCase.errorCode);
      assert.equal(JSON.stringify(savedRecord).includes("Install dependencies failed"), false);
      assert.equal(JSON.stringify(savedRecord).includes("ETIMEDOUT"), testCase.errorCode === "ETIMEDOUT");
      assert.equal(JSON.stringify(savedRecord).includes("existing_tracking_issues"), false);

      fs.unlinkSync(prefetchPath);
      const noLogFixture = { ...fixture, logAvailable: false };
      fs.writeFileSync(fixturePath, JSON.stringify(noLogFixture), { mode: 0o600 });
      const resumed = spawnCli("resume", [...cliArgs, "--record", recordPath, "--signature", signaturePath], fixturePath);
      compareExpected(resumed, testCase.expected);
      savedCounts[metricFor(resumed, testCase.expected)] += 1;

      const headlineOnly = headlineOnlyRecovery();
      assert.equal(headlineOnly.decision, "incomplete");
      headlineCounts.justified_abstentions += 1;

      assert.deepEqual([uninterrupted.decision, targetedReread.decision, resumed.decision], [testCase.expected.decision, testCase.expected.decision, testCase.expected.decision], `${testCase.name}: independent outcome comparison`);
      fs.rmSync(caseDir, { recursive: true, force: true });
    }

    assert.deepEqual(evidenceCounts, {
      correct: 3,
      wrong: 0,
      justified_abstentions: 1,
      unnecessary_abstentions: 0,
    });
    assert.deepEqual(headlineCounts, {
      correct: 0,
      wrong: 0,
      justified_abstentions: 4,
      unnecessary_abstentions: 0,
    });
    assert.deepEqual(targetedCounts, evidenceCounts);
    assert.deepEqual(savedCounts, evidenceCounts);
    t.diagnostic(
      "Uninterrupted review: 3 correct, 0 wrong, 1 justified abstention, 0 unnecessary abstentions. Targeted reread and saved-record resume agree. Headline-only: 0 correct, 0 wrong, 4 justified abstentions, 0 unnecessary abstentions."
    );
  });

  test("rejects a prefetch marked unreliable even when its npm error code is recognized", async () => {
    const fixture = makeFixture(cases[0]);
    fixture.prefetch.failures[0].truncated_error_logs[0].capture_likely_missed_fault = true;
    const result = await reviewPrefetch({ ids: ids(), payload: fixture.prefetch, api: apiFor(fixture) });
    assert.equal(result.decision, "incomplete");
    assert.match(result.reason, /unreliable/);
  });

  test("selects the failed npm step when the same job has other failed steps", async () => {
    const logLines = [`${jobName}\tTest suite\tTest runner failed`, ...Array.from({ length: 60 }, (_, index) => `${jobName}\tTest suite\toutput ${index}`), ...makeLog(["ETIMEDOUT"]).trimEnd().split("\n")];
    const fixture = makeFixture(cases[0], { logText: `${logLines.join("\n")}\n` });
    fixture.jobs[0].steps.unshift({ name: "Test suite", conclusion: "failure" });
    fixture.prefetch.failures[0].failed_steps.unshift({
      job_id: jobId,
      job_name: jobName,
      step_name: "Test suite",
    });
    const result = await reviewPrefetch({
      ids: ids(),
      payload: fixture.prefetch,
      api: apiFor(fixture),
    });
    assert.equal(result.decision, "tracked");
    assert.equal(result.issue_number, 101);
  });

  test("resume rechecks current trackers after the only matching issue closes", () => {
    fs.mkdirSync(workRoot, { recursive: true, mode: 0o700 });
    fs.chmodSync(workRoot, 0o700);
    const fixture = makeFixture(cases[0]);
    const caseDir = path.join(workRoot, "closed-during-handoff");
    fs.mkdirSync(caseDir, { recursive: true, mode: 0o700 });
    const fixturePath = path.join(caseDir, "offline-github-fixture.json");
    const prefetchPath = path.join(caseDir, "sanitized-aw-prefetch.json");
    const recordPath = path.join(caseDir, "handoff.json");
    const signaturePath = path.join(caseDir, "handoff.sig");
    fs.writeFileSync(fixturePath, JSON.stringify(fixture), { mode: 0o600 });
    fs.writeFileSync(prefetchPath, JSON.stringify(fixture.prefetch), { mode: 0o600 });

    const cliArgs = ["--repo", repository, "--run", String(runId), "--attempt", String(attempt), "--job", String(jobId)];
    const beforeClose = spawnCli("review", [...cliArgs, "--prefetch", prefetchPath], fixturePath);
    assert.equal(beforeClose.decision, "tracked");
    const captured = spawnCli("capture", [...cliArgs, "--prefetch", prefetchPath, "--record", recordPath, "--signature", signaturePath], fixturePath);
    assert.equal(captured.status, "captured");

    fs.unlinkSync(prefetchPath);
    fs.writeFileSync(fixturePath, JSON.stringify({ ...fixture, logAvailable: false, issues: [] }), { mode: 0o600 });
    const afterClose = spawnCli("resume", [...cliArgs, "--record", recordPath, "--signature", signaturePath], fixturePath);
    assert.equal(afterClose.decision, "new");
    fs.rmSync(caseDir, { recursive: true, force: true });
  });

  test("rejects a plausible error found in a different step and conflicting codes in the npm step", async () => {
    const fromOtherStep = makeFixture(cases[0], {
      logText: makeLog([], [`${jobName}\tTest suite\tETIMEDOUT`]),
    });
    fromOtherStep.prefetch.failures[0].truncated_error_logs[0].tail_lines = captureErrorWindow(fromOtherStep.logText).capturedLines.join("\n");
    const unrelated = await rereadSource({ ids: ids(), api: apiFor(fromOtherStep) });
    assert.equal(unrelated.decision, "incomplete");
    assert.match(unrelated.reason, /unambiguous|step|conflicting/);

    const conflicting = makeFixture(cases[0], {
      logText: makeLog(["ETIMEDOUT", "EAI_AGAIN"]),
    });
    const conflictResult = await rereadSource({ ids: ids(), api: apiFor(conflicting) });
    assert.equal(conflictResult.decision, "incomplete");
    assert.match(conflictResult.reason, /unambiguous|conflicting/);

    const distantConflict = makeFixture(cases[0], {
      logText: makeLog(
        ["ETIMEDOUT"],
        Array.from({ length: 60 }, (_, index) => `${jobName}\tTest suite\tline ${index} EAI_AGAIN`)
      ),
    });
    const distantResult = await rereadSource({ ids: ids(), api: apiFor(distantConflict) });
    assert.equal(distantResult.decision, "incomplete");
    assert.match(distantResult.reason, /conflicting supported error codes/);
  });

  test("fails closed when source attempt, job membership, or prefetched log provenance changes", async () => {
    const fixture = makeFixture(cases[0]);
    const changedAttempt = { ...fixture.run, run_attempt: attempt + 1 };
    const attemptResult = await rereadSource({
      ids: ids(),
      api: apiFor(fixture, { run: changedAttempt }),
    });
    assert.equal(attemptResult.decision, "incomplete");
    assert.match(attemptResult.reason, /current attempt/);

    const missingJob = await rereadSource({
      ids: ids(),
      api: apiFor(fixture, { jobs: [] }),
    });
    assert.equal(missingJob.decision, "incomplete");
    assert.match(missingJob.reason, /job does not belong/);

    const changedLog = makeFixture(cases[0], { logText: makeLog(["EAI_AGAIN"]) });
    const changedPrefetch = await reviewPrefetch({
      ids: ids(),
      payload: fixture.prefetch,
      api: apiFor(changedLog),
    });
    assert.equal(changedPrefetch.decision, "incomplete");
    assert.match(changedPrefetch.reason, /prefetch window|signature/);
  });

  test("does not turn vague or multiple plausible tracker candidates into new", () => {
    const record = {
      version: 1,
      repository,
      tracking_destination: "agentic-workflows",
      workflow_path: workflowPath,
      source_run_id: runId,
      source_attempt: attempt,
      job_id: jobId,
      step: "npm-install",
      error_code: "ETIMEDOUT",
    };
    const vague = {
      number: 201,
      title: "Package install failed",
      body: "A dependency install failed recently.",
    };
    const exact = {
      number: 202,
      title: "Install dependencies failed",
      body: `\`${workflowPath}\` failed in \`Install dependencies\` with \`ETIMEDOUT\`.`,
    };
    assert.equal(classifyInventory([vague], record).decision, "incomplete");
    assert.equal(classifyInventory([exact, { ...exact, number: 203 }], record).decision, "incomplete");
    assert.equal(classifyInventory([{ ...exact, body: `| \`${workflowPath}\` | \`Install dependencies\` | Not ETIMEDOUT |` }], record).decision, "incomplete");
    assert.equal(classifyInventory([{ ...exact, body: `\`${workflowPath}\` did not fail in \`Install dependencies\` with \`ETIMEDOUT\`.` }], record).decision, "incomplete");
    assert.equal(classifyInventory([{ ...exact, body: `Workflow: \`${workflowPath}\`\nStep: \`Install dependencies\`\nError code: \`ETIMEDOUT\`` }], record).decision, "incomplete");
    assert.equal(classifyInventory([{ ...exact, body: `Failure signature:\nWorkflow: \`${workflowPath}\`\nStep: \`Install dependencies\`\nError code: \`ETIMEDOUT\`` }], record).decision, "incomplete");
    const explicit = {
      ...exact,
      body: `AW recovery signature:\nWorkflow: \`${workflowPath}\`\nStep: \`Install dependencies\`\nError code: \`ETIMEDOUT\``,
    };
    assert.equal(classifyInventory([explicit], record).decision, "tracked");
  });

  test("authenticates canonical bounded records and rejects tampering or extra fields", () => {
    const record = {
      version: 1,
      repository,
      tracking_destination: "agentic-workflows",
      workflow_path: workflowPath,
      source_run_id: runId,
      source_attempt: attempt,
      job_id: jobId,
      step: "npm-install",
      error_code: "ETIMEDOUT",
    };
    const key = getHmacKey(hmacKey);
    const signed = signRecord(record, key);
    assert.deepEqual(verifyRecordBytes(signed.bytes, signed.signature, key), record);
    assert.throws(() => verifyRecordBytes(Buffer.from(`${signed.bytes} `), signed.signature, key), /canonical/);
    assert.throws(() => signRecord({ ...record, issue_number: 101 }, key), /unsupported field set/);
    for (const invalidRepository of ["../repo", "owner/..", "./repo", "owner/./repo"]) {
      assert.throws(() => signRecord({ ...record, repository: invalidRepository }, key), /malformed or unsupported/);
    }
    const changedSignature = `${"0".repeat(64)}\n`;
    assert.throws(() => verifyRecordBytes(signed.bytes, changedSignature, key), /authentication failed/);
  });

  test("enumerates all open labeled issues through REST pages and excludes pull requests", async () => {
    const pageOne = Array.from({ length: 100 }, (_, index) => ({
      id: index + 1,
      number: index + 1,
      state: "open",
      title: `Issue ${index + 1}`,
      body: "",
      labels: [{ name: "agentic-workflows" }],
    }));
    const pageTwo = [
      {
        id: 101,
        number: 101,
        state: "open",
        title: "Pull request",
        body: "",
        pull_request: { url: "https://api.github.com/repos/octo/gh-aw-demo/pulls/101" },
        labels: [{ name: "agentic-workflows" }],
      },
      {
        id: 102,
        number: 102,
        state: "open",
        title: "Another tracker",
        body: "",
        labels: [{ name: "agentic-workflows" }],
      },
    ];
    const urls = [];
    const client = new GitHubReadClient({
      token: "offline-fixture-token",
      fetchImpl: async (url, options) => {
        assert.equal(options.method, "GET");
        assert.equal(options.cache, "no-store");
        urls.push(new URL(url));
        const page = Number(new URL(url).searchParams.get("page"));
        return new Response(JSON.stringify(page === 1 ? pageOne : pageTwo), { status: 200 });
      },
    });
    const inventory = await fetchCompleteInventory(client, repository);
    assert.equal(inventory.length, 101);
    assert.deepEqual(
      urls.map(url => Number(url.searchParams.get("page"))),
      [1, 2, 1, 2]
    );
    assert.ok(urls.every(url => url.pathname.endsWith("/repos/octo/gh-aw-demo/issues")));
    assert.ok(urls.every(url => url.searchParams.get("state") === "open"));
    assert.ok(urls.every(url => url.searchParams.get("labels") === "agentic-workflows"));
  });

  test("fails closed on missing issue labels, unstable pagination, and non-GitHub hosts", async () => {
    let pagePass = 0;
    const unstableApi = {
      async listIssues(_repo, page) {
        if (page !== 1) return [];
        pagePass += 1;
        return [
          {
            id: pagePass,
            number: pagePass,
            state: "open",
            title: "tracker",
            body: "",
            updated_at: "2026-12-22T00:00:00Z",
            labels: [{ name: "agentic-workflows" }],
          },
        ];
      },
    };
    await assert.rejects(fetchCompleteInventory(unstableApi, repository), /changed during repeated pagination/);
    await assert.rejects(
      fetchCompleteInventory(
        {
          async listIssues() {
            return [{ id: 1, number: 1, state: "open", title: "bad", body: "" }];
          },
        },
        repository
      ),
      /missing valid labels/
    );
    await assert.rejects(
      fetchCompleteInventory(
        {
          async listIssues() {
            return [
              {
                id: 2,
                number: 2,
                state: "closed",
                title: "closed",
                body: "",
                labels: [{ name: "agentic-workflows" }],
              },
            ];
          },
        },
        repository
      ),
      /closed or malformed state/
    );
    assert.throws(() => new GitHubReadClient({ token: "offline-fixture-token", apiBase: "https://api.example.test" }), /scoped to https:\/\/api\.github\.com/);
  });

  test("requires a stable total_count on every attempt-specific jobs page", async () => {
    const missingTotal = new GitHubReadClient({
      token: "offline-fixture-token",
      fetchImpl: async () => new Response(JSON.stringify({ jobs: [] }), { status: 200 }),
    });
    await assert.rejects(missingTotal.getJobs(repository, runId, attempt), /attempt-specific job inventory page is malformed/);

    let page = 0;
    const changingTotal = new GitHubReadClient({
      token: "offline-fixture-token",
      fetchImpl: async () => {
        page += 1;
        const jobs = page === 1 ? Array.from({ length: 100 }, (_, index) => ({ id: index + 1 })) : [];
        return new Response(JSON.stringify({ total_count: page === 1 ? 100 : 101, jobs }), { status: 200 });
      },
    });
    await assert.rejects(changingTotal.getJobs(repository, runId, attempt), /total changed during pagination/);
  });

  test("uses affected-workflow evidence rather than investigator tracker marker names", () => {
    const mixed = {
      number: 301,
      title: "Install dependencies failed",
      body: `<!-- gh-aw-agentic-workflow: aw-failure-investigator, gh-aw-tracker-id: aw-failure-investigator -->\n\nA previous run logged \`ETIMEDOUT\`.\n\n\`${workflowPath}\` failed in \`${stepName}\` with \`ETIMEDOUT\`.`,
    };
    const record = {
      version: 1,
      repository,
      tracking_destination: "agentic-workflows",
      workflow_path: workflowPath,
      source_run_id: runId,
      source_attempt: attempt,
      job_id: jobId,
      step: "npm-install",
      error_code: "ETIMEDOUT",
    };
    assert.equal(classifyInventory([mixed], record).decision, "incomplete");
    assert.equal(classifyInventory([cases[0].issues[0]], record).decision, "tracked");
  });

  test("actual CLI reports missing auth, source, attempt, and handoff as JSON incomplete", () => {
    const script = path.join(process.cwd(), ".github/scripts/aw_failure_recovery.cjs");
    const baseArgs = ["reread", "--repo", repository, "--run", String(runId), "--attempt", String(attempt), "--job", String(jobId)];
    const missingAttempt = spawnSync(process.execPath, [script, "reread", "--repo", repository, "--run", String(runId), "--job", String(jobId)], {
      cwd: process.cwd(),
      encoding: "utf8",
      env: { ...process.env, GH_TOKEN: "offline-fixture-token", GITHUB_TOKEN: "" },
    });
    assert.equal(missingAttempt.status, 0);
    assert.equal(JSON.parse(missingAttempt.stdout).decision, "incomplete");
    assert.match(JSON.parse(missingAttempt.stdout).reason, /attempt/);

    const missingAuth = spawnSync(process.execPath, [script, ...baseArgs], {
      cwd: process.cwd(),
      encoding: "utf8",
      env: { ...process.env, GH_TOKEN: "", GITHUB_TOKEN: "" },
    });
    assert.equal(missingAuth.status, 0);
    assert.equal(JSON.parse(missingAuth.stdout).decision, "incomplete");
    assert.match(JSON.parse(missingAuth.stdout).reason, /GH_TOKEN/);

    fs.mkdirSync(workRoot, { recursive: true, mode: 0o700 });
    fs.chmodSync(workRoot, 0o700);
    const fixture = makeFixture(cases[0]);
    const fixturePath = path.join(workRoot, "cli-errors-fixture.json");
    const prefetchPath = path.join(workRoot, "missing-prefetch.json");
    fs.writeFileSync(fixturePath, JSON.stringify(fixture), { mode: 0o600 });
    const malformedPrefetch = spawnCli("review", ["--repo", repository, "--run", String(runId), "--attempt", String(attempt), "--job", String(jobId), "--prefetch", prefetchPath], fixturePath);
    assert.equal(malformedPrefetch.decision, "incomplete");

    const missingSource = spawnCli("reread", ["--repo", repository, "--run", String(runId), "--attempt", String(attempt), "--job", String(jobId)], path.join(workRoot, "missing-source-fixture.json"));
    assert.equal(missingSource.decision, "incomplete");
    assert.match(missingSource.reason, /authorized GitHub API read failed/);

    const invalidDir = path.join(workRoot, "invalid-handoff");
    fs.mkdirSync(invalidDir, { mode: 0o700 });
    const invalidRecord = path.join(invalidDir, "record.json");
    const invalidSignature = path.join(invalidDir, "record.sig");
    fs.writeFileSync(invalidRecord, "{not-json}\n", { mode: 0o600 });
    fs.writeFileSync(invalidSignature, `${"0".repeat(64)}\n`, { mode: 0o600 });
    const malformedRecord = spawnCli("resume", ["--repo", repository, "--run", String(runId), "--attempt", String(attempt), "--job", String(jobId), "--record", invalidRecord, "--signature", invalidSignature], fixturePath);
    assert.equal(malformedRecord.decision, "incomplete");

    const missingRecord = spawnSync(
      process.execPath,
      [script, "resume", "--repo", repository, "--run", String(runId), "--attempt", String(attempt), "--job", String(jobId), "--record", path.join(workRoot, "absent-record.json"), "--signature", path.join(workRoot, "absent-record.sig")],
      {
        cwd: process.cwd(),
        encoding: "utf8",
        env: { ...process.env, GH_TOKEN: "offline-fixture-token", AW_RECOVERY_HMAC_KEY: hmacKey },
      }
    );
    assert.equal(missingRecord.status, 0);
    assert.equal(JSON.parse(missingRecord.stdout).decision, "incomplete");
  });
}
