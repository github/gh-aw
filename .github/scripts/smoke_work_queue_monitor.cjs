"use strict";

// Judges the latest settled maintenance dispatcher tick for the smoke pool by the Claims it
// granted. The smoke dispatcher workflow only admits Work; the generated
// work_queue_dispatch_smoke_work_queue job in agentics-maintenance.yml claims it, FIFO, so
// ownership comes from that tick's own dispatch_next grant, and terminal state from each
// granted Claim (never from the Work, which a retry can reuse). A tick that grants nothing
// commits nothing, and a smoke dispatcher run that finds the pool busy admits nothing. The
// monitor therefore examines revision-anchored gate checks for ready Work and free capacity.

// Same revision as the queue logger, so both apply one request-ID redaction rule.
const { getGitHubRequestId, ownValue, validGitHubRequestId } = require("../../actions/setup/js/work_queue_logging.cjs");

const POOL = "smoke-work-queue";
const DISPATCHER_WORKFLOW = ".github/workflows/agentics-maintenance.yml";
const WORKER_WORKFLOW = ".github/workflows/smoke-work-queue-worker.lock.yml";
// The Actions workflow runs API accepts the workflow filename as its identifier.
const ADMISSION_WORKFLOW = "smoke-work-queue-dispatcher.lock.yml";
const JOBS_ROUTE = "GET /repos/{owner}/{repo}/actions/runs/{run_id}/attempts/{attempt_number}/jobs";
const JOB_LOG_ROUTE = "GET /repos/{owner}/{repo}/actions/jobs/{job_id}/logs";
// Completed scheduled smoke dispatcher runs read, newest first.
const GATE_RUN_WINDOW = 10;
const STALLED_CHECKS = 2;
const MAX_GATE_LOG_BYTES = 1024 * 1024;
const GATE_OUTPUT = /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d{1,9})?Z SMOKE_QUEUE_GATE_V1 (\{[^\r\n]*\})\r?$/;
const { eligibleWork } = require("../../actions/setup/js/work_queue_scheduler.cjs");
const ACTIVE_RUN_STATES = new Set(["queued", "in_progress", "waiting", "pending", "requested"]);
const UNBOUND_DISPATCH_STATES = new Set(["reserved", "started"]);
const MAX_CANDIDATES = 6;
const MAX_ARCHIVED_SEGMENTS = 6;
const LEDGER_PATH = "work-queue.jsonl";
const FULL_SHA = /^(?:[0-9a-f]{40}|[0-9a-f]{64})$/;

// Only this module's own ledger inconsistencies carry the tag; a caught dependency
// error claiming `evidence: true` takes the redacted read-error path.
const EVIDENCE = Symbol("smoke-monitor-evidence");

/** A ledger inconsistency, reported without its details. */
function evidenceFailure(code) {
  return Object.assign(new Error(), { code, [EVIDENCE]: true });
}

/** Allowlisted summary of a failed read; messages, headers and bodies are withheld. */
function safeError(operation, error) {
  if (error instanceof Error && Object.hasOwn(error, EVIDENCE)) {
    return { operation, status: null, code: error.code, category: "evidence", short_message: "Ledger evidence is missing or inconsistent.", correlation_id: null };
  }
  const status = Number.isInteger(error?.status) ? error.status : Number.isInteger(error?.response?.status) ? error.response.status : null;
  const rawCode = error?.code;
  const code = typeof rawCode === "string" && /^[A-Z0-9_]{1,32}$/.test(rawCode) ? rawCode : null;
  const correlation_id = getGitHubRequestId(error) ?? validGitHubRequestId(ownValue(ownValue(error, "request"), "requestId")) ?? null;
  return {
    operation,
    status,
    code,
    category: status == null ? (code ? "transport" : "unavailable") : `http_${Math.floor(status / 100)}xx`,
    short_message: "Read failed; response details withheld.",
    correlation_id,
  };
}

async function readGateLog(github, owner, repo, jobId) {
  const { data } = await github.request(JOB_LOG_ROUTE, { owner, repo, job_id: jobId, request: { parseSuccessResponseBody: false, signal: AbortSignal.timeout(15000) } });
  if (!data || typeof data.getReader !== "function") throw evidenceFailure("GATE_LOG_INVALID");
  const reader = data.getReader();
  const chunks = [];
  let bytes = 0;
  try {
    for (let count = 0; count < 4096; count++) {
      const { done, value } = await reader.read();
      if (done) return Buffer.concat(chunks).toString("utf8");
      if (!(value instanceof Uint8Array)) throw evidenceFailure("GATE_LOG_INVALID");
      bytes += value.byteLength;
      if (bytes > MAX_GATE_LOG_BYTES) throw evidenceFailure("GATE_LOG_INVALID");
      chunks.push(Buffer.from(value));
    }
    throw evidenceFailure("GATE_LOG_INVALID");
  } finally {
    await reader.cancel().catch(() => {});
  }
}

function isCheckpoint(commit) {
  return commit?.operations?.[0]?.kind === "Checkpoint";
}

const runKey = (runId, attempt) => `${runId}/${attempt}`;

// The fail-once smoke Work fails its first attempt by design; only that one worker_failed Claim is healthy.
function plannedFailure(claim, works, claims) {
  if (claim.state !== "cancelled" || claim.cancellation_reason !== "worker_failed") return false;
  if (works.get(claim.work_id)?.payload?.smoke_mode !== "fail-once") return false;
  let failures = 0;
  for (const other of claims.values()) if (other.work_id === claim.work_id && other.state === "cancelled" && other.cancellation_reason === "worker_failed") failures++;
  return failures === 1;
}

/**
 * @param {{github: any, context: any, core: any, loadSnapshot: () => {sha: string | null, projection: any}, readStateAtSHA: (sha: string) => Promise<any>}} options
 */
async function collectSmokeCycle({ github, context, core, loadSnapshot, readStateAtSHA }) {
  const { owner, repo } = context.repo;
  const repository = `${owner}/${repo}`;
  const serverUrl = context.serverUrl || "https://github.com";
  const report = { dispatcher_runs: [], dispatcher: null, queue: { available: false, claims: [] }, workers: [], busy_checks_since_grant: 0, blocked_checks_since_grant: 0, blocked_workers: [], stalled: false, errors: [], healthy: false };
  const recordError = (errors, operation, error) => {
    const summary = safeError(operation, error);
    errors.push(summary);
    core.warning(`Smoke monitor ${operation} failed (${summary.category}${summary.status == null ? "" : ` ${summary.status}`})`);
  };

  let snapshot = null;
  try {
    const loaded = loadSnapshot();
    snapshot = { sha: loaded.sha, projection: loaded.projection };
    report.queue.available = true;
  } catch (error) {
    recordError(report.errors, "work_queue_snapshot", error);
  }

  // Ledger segments, newest first: the activation snapshot, then each log a checkpoint folded.
  const segments = snapshot ? [{ sha: snapshot.sha, projection: snapshot.projection }] : [];

  /** Claims a maintenance tick granted in the smoke pool; empty for any other commit. */
  const grantedClaims = ({ actor, request, operations }) => {
    if (request.kind !== "dispatch_next" || request.parameters.pool !== POOL) return [];
    if (actor.role !== "dispatcher" || actor.repository !== repository || actor.workflow !== DISPATCHER_WORKFLOW) return [];
    return operations.filter(operation => operation.kind === "Claim");
  };

  // Maintenance ticks that granted smoke Claims, newest first, discovered one segment at a time;
  // each grant remembers the segment that holds it.
  const candidates = [];
  const grants = new Map();
  const indexGrants = segment => {
    const found = [];
    for (const commit of segments[segment].projection.transactions) {
      const claims = grantedClaims(commit);
      if (claims.length === 0) continue;
      const { actor, request } = commit;
      const key = runKey(actor.run_id, actor.run_attempt);
      if (!grants.has(key)) {
        grants.set(key, []);
        found.push({ run_id: actor.run_id, run_attempt: actor.run_attempt });
      }
      grants.get(key).push({ commit_id: commit.id, request_id: request.id, segment, claims });
    }
    candidates.push(...found.reverse());
  };
  if (snapshot) indexGrants(0);

  /** The prior Git tip of the checkpoint commit that starts a segment. */
  const parentOf = async segment => {
    if (typeof segment.sha !== "string" || !FULL_SHA.test(segment.sha)) throw evidenceFailure("HISTORY_UNANCHORED");
    const listed = (await github.rest.repos.listCommits({ owner, repo, sha: segment.sha, path: LEDGER_PATH, per_page: 1, page: segment.projection.transactions.length })).data;
    const parents = Array.isArray(listed) && listed.length === 1 ? listed[0].parents : null;
    if (!Array.isArray(parents) || parents.length !== 1 || typeof parents[0]?.sha !== "string" || !FULL_SHA.test(parents[0].sha)) throw evidenceFailure("HISTORY_UNANCHORED");
    return parents[0].sha;
  };

  // A checkpoint folds earlier grants into Claims that no longer name their actor; walk Git
  // history from the captured SHA, one archived segment at a time, to recover older ticks only
  // when every newer one is still running. A listed commit that is not the checkpoint's real
  // parent fails the prior_tip anchor below. Returns false at the start of the ledger.
  const walkHistory = async () => {
    const segment = segments[segments.length - 1];
    const first = segment.projection.transactions[0];
    if (!isCheckpoint(first)) return false;
    if (segments.length > MAX_ARCHIVED_SEGMENTS) throw evidenceFailure("HISTORY_EXHAUSTED");
    const parent = await parentOf(segment);
    const projection = await readStateAtSHA(parent);
    if (projection.repository !== snapshot.projection.repository || projection.tip !== first.operations[0].prior_tip) throw evidenceFailure("HISTORY_UNANCHORED");
    segments.push({ sha: parent, projection });
    indexGrants(segments.length - 1);
    return true;
  };

  // A checkpoint prunes terminal Work with its Claims and Dispatches. The newest segment still
  // holding a granted Claim has its latest state; the grant's own segment always holds it.
  const recordsOf = (claimId, through) => {
    for (let index = 0; index <= through; index++) {
      const { claims, dispatches, works } = segments[index].projection;
      const claim = claims.get(claimId);
      if (claim) return { claim, dispatch: dispatches.get(claim.dispatch_id), pruned: index > 0, planned: plannedFailure(claim, works, claims) };
    }
    return { claim: undefined, dispatch: undefined, pruned: false, planned: false };
  };

  // One run attempt as the attempts API reports it; never the run's latest attempt.
  const attempts = new Map();
  const readAttempt = async ({ run_id, run_attempt }, operation, errors) => {
    const key = runKey(run_id, run_attempt);
    if (!attempts.has(key)) {
      let entry;
      try {
        const { data } = await github.request("GET /repos/{owner}/{repo}/actions/runs/{run_id}/attempts/{attempt_number}", { owner, repo, run_id: Number(run_id), attempt_number: run_attempt });
        if (String(data?.id) !== run_id || data.run_attempt !== run_attempt) throw evidenceFailure("RUN_ATTEMPT_MISMATCH");
        entry = { run: { id: run_id, run_attempt, url: data.html_url, status: data.status, conclusion: data.conclusion }, error: null };
      } catch (error) {
        entry = { run: { id: run_id, run_attempt, url: `${serverUrl}/${repository}/actions/runs/${run_id}/attempts/${run_attempt}`, status: "unavailable", conclusion: null }, error };
      }
      attempts.set(key, entry);
    }
    const entry = attempts.get(key);
    if (entry.error) recordError(errors, operation, entry.error);
    return entry.run;
  };

  // Claim states and bindings come from the newest ledger segment holding the granted Claim.
  const evaluate = async (candidate, errors) => {
    const result = { claims: [], workers: [], errors, grantCount: 0, distinct: 0, inFlight: false };
    const granted = grants.get(runKey(candidate.run_id, candidate.run_attempt)).flatMap(grant => grant.claims.map(operation => ({ grant, operation })));
    result.grantCount = granted.length;
    const seen = new Set();
    const workers = new Map();
    for (const { grant, operation } of granted) {
      const { claim, dispatch, pruned, planned } = recordsOf(operation.claim_id, grant.segment);
      result.claims.push({
        claim_id_prefix: operation.claim_id.slice(0, 12),
        work_id_prefix: operation.work_id.slice(0, 12),
        state: claim?.state ?? null,
        dispatch_state: dispatch?.state ?? null,
        cancellation_reason: claim?.cancellation_reason ?? null,
        planned_failure: planned,
        run_id: dispatch?.run?.run_id ?? null,
        run_attempt: dispatch?.run?.run_attempt ?? null,
      });
      if (seen.has(operation.claim_id)) {
        recordError(result.errors, "match_claim_records", evidenceFailure("CLAIM_DUPLICATE"));
        continue;
      }
      seen.add(operation.claim_id);
      if (!claim || !dispatch) {
        recordError(result.errors, "match_claim_records", evidenceFailure("CLAIM_RECORD_MISSING"));
        continue;
      }
      const consistent =
        claim.work_id === operation.work_id &&
        claim.dispatch_id === operation.dispatch_id &&
        claim.commit_id === grant.commit_id &&
        claim.request_id === grant.request_id &&
        dispatch.dispatch_id === operation.dispatch_id &&
        dispatch.commit_id === grant.commit_id &&
        dispatch.claims.includes(operation.claim_id) &&
        dispatch.pool === POOL &&
        dispatch.workflow === WORKER_WORKFLOW;
      // Only terminal Work is pruned, so a Claim absent from the snapshot must be settled.
      if (!consistent || (pruned && (claim.state === "open" || dispatch.state !== "closed"))) {
        recordError(result.errors, "match_claim_records", evidenceFailure("CLAIM_RECORD_CONFLICT"));
        continue;
      }
      if (dispatch.run) {
        const worker = await readAttempt(dispatch.run, "read_bound_worker_run", result.errors);
        workers.set(runKey(worker.id, worker.run_attempt), worker);
        if (ACTIVE_RUN_STATES.has(worker.status)) result.inFlight = true;
      } else if (claim.state === "open" && UNBOUND_DISPATCH_STATES.has(dispatch.state)) {
        result.inFlight = true;
      }
    }
    result.distinct = seen.size;
    result.workers = [...workers.values()];
    return result;
  };

  // Newest first; a settled tick is selected unless it succeeded with sound evidence of workers
  // still running, which yields to an older tick. An unreadable tick run is selected as is.
  let selected = null;
  let evidence = null;
  for (let index = 0; snapshot && !selected && index < MAX_CANDIDATES; index++) {
    try {
      while (index >= candidates.length && (await walkHistory()));
    } catch (error) {
      recordError(report.errors, "read_claim_history", error);
      break;
    }
    if (index >= candidates.length) break;
    const errors = [];
    const run = await readAttempt(candidates[index], "read_dispatcher_run", errors);
    report.dispatcher_runs.push(run);
    if (errors.length === 0 && run.status !== "completed") continue;
    const result = await evaluate(candidates[index], errors);
    if (run.conclusion === "success" && result.errors.length === 0 && result.inFlight) continue;
    selected = run;
    evidence = result;
  }

  // Compare the actual Git revisions read by the gates, not run or job creation order.
  if (candidates.length > 0) {
    try {
      const grant = candidates[0];
      const runGrants = grants.get(runKey(grant.run_id, grant.run_attempt));
      const newestSegment = Math.min(...runGrants.map(item => item.segment));
      const lastGrant = runGrants.filter(item => item.segment === newestSegment).at(-1);
      let grantSHA;
      const readGrantSHA = async () => {
        if (grantSHA) return grantSHA;
        const segment = segments[lastGrant.segment];
        const index = segment.projection.transactions.findIndex(transaction => transaction.id === lastGrant.commit_id);
        if (index < 0 || !FULL_SHA.test(segment.sha || "") || !FULL_SHA.test(snapshot.sha || "")) throw evidenceFailure("HISTORY_UNANCHORED");
        const commits = (await github.rest.repos.listCommits({ owner, repo, sha: segment.sha, path: LEDGER_PATH, per_page: 1, page: segment.projection.transactions.length - index })).data;
        grantSHA = commits?.length === 1 ? commits[0].sha : null;
        if (!FULL_SHA.test(grantSHA || "") || (await readStateAtSHA(grantSHA)).tip !== lastGrant.commit_id) throw evidenceFailure("HISTORY_UNANCHORED");
        return grantSHA;
      };
      const relation = async (base, head) => {
        if (base === head) return "identical";
        const status = (await github.rest.repos.compareCommitsWithBasehead({ owner, repo, basehead: `${base}...${head}`, per_page: 1 })).data?.status;
        if (!["identical", "ahead", "behind", "diverged"].includes(status)) throw evidenceFailure("HISTORY_UNANCHORED");
        return status;
      };
      const { data } = await github.rest.actions.listWorkflowRuns({ owner, repo, workflow_id: ADMISSION_WORKFLOW, event: "schedule", status: "completed", per_page: GATE_RUN_WINDOW });
      if (!Array.isArray(data?.workflow_runs) || data.workflow_runs.length > GATE_RUN_WINDOW) throw evidenceFailure("GATE_RUNS_INVALID");
      for (const run of data.workflow_runs) {
        const jobsData = (await github.request(JOBS_ROUTE, { owner, repo, run_id: Number(run.id), attempt_number: 1, per_page: 100 })).data;
        if (!Array.isArray(jobsData?.jobs) || jobsData.jobs.length > 100 || jobsData.total_count > 100 || (Number.isSafeInteger(jobsData.total_count) && jobsData.total_count !== jobsData.jobs.length))
          throw evidenceFailure("GATE_JOBS_INVALID");
        const gates = jobsData.jobs.filter(job => job.name === "pre_activation");
        const activations = jobsData.jobs.filter(job => job.name === "activation");
        if (gates.length > 1 || activations.length > 1) throw evidenceFailure("GATE_JOBS_INVALID");
        if (gates.length === 0 || activations.length === 0) continue;
        const [gate] = gates;
        if (gate.conclusion !== "success" || activations[0].conclusion !== "skipped") continue;
        const text = await readGateLog(github, owner, repo, gate.id);
        const markers = text
          .split("\n")
          .map(line => GATE_OUTPUT.exec(line))
          .filter(Boolean);
        if (markers.length !== 1) throw evidenceFailure("GATE_EVIDENCE_MISSING");
        let observed;
        try {
          observed = JSON.parse(markers[0][1]);
        } catch {
          throw evidenceFailure("GATE_EVIDENCE_INVALID");
        }
        if (
          !FULL_SHA.test(observed?.sha || "") ||
          !Number.isSafeInteger(observed.ready) ||
          observed.ready < 0 ||
          !Number.isSafeInteger(observed.occupied) ||
          observed.occupied < 0 ||
          !Number.isSafeInteger(observed.concurrency) ||
          observed.concurrency < 1 ||
          observed.concurrency > 4096
        )
          throw evidenceFailure("GATE_EVIDENCE_INVALID");
        const inSnapshot = await relation(observed.sha, snapshot.sha);
        if (inSnapshot === "behind") continue; // Gate read a later revision than this activation.
        if (!["identical", "ahead"].includes(inSnapshot)) throw evidenceFailure("HISTORY_UNANCHORED");
        const afterGrant = await relation(await readGrantSHA(), observed.sha);
        if (afterGrant === "behind") continue;
        if (!["identical", "ahead"].includes(afterGrant)) throw evidenceFailure("HISTORY_UNANCHORED");
        const state = await readStateAtSHA(observed.sha);
        const ready = eligibleWork(state, POOL, { "smoke-work-queue-worker": true }).length;
        let occupied = 0;
        for (const claim of state.claims.values()) if (claim.state === "open" && state.works.get(claim.work_id)?.pool === POOL) occupied++;
        if (ready !== observed.ready || occupied !== observed.occupied) throw evidenceFailure("GATE_EVIDENCE_CONFLICT");
        if (ready > 0 && occupied < observed.concurrency) report.busy_checks_since_grant++;
        else if (occupied >= observed.concurrency) report.blocked_checks_since_grant++;
      }
    } catch (error) {
      recordError(report.errors, "read_gate_checks", error);
    }
  }
  report.stalled = report.busy_checks_since_grant >= STALLED_CHECKS;

  // Full capacity is a separate observation, not evidence that dispatch or a worker failed.
  if (report.blocked_checks_since_grant > 0) {
    try {
      const open = [...snapshot.projection.claims.values()].filter(claim => claim.state === "open" && snapshot.projection.works.get(claim.work_id)?.pool === POOL);
      if (open.length > 128) throw evidenceFailure("BLOCKED_WORKERS_LIMIT");
      for (const claim of open) {
        const dispatch = snapshot.projection.dispatches.get(claim.dispatch_id);
        if (!dispatch) throw evidenceFailure("CLAIM_RECORD_MISSING");
        const worker = dispatch.run ? await readAttempt(dispatch.run, "read_blocked_worker_run", report.errors) : null;
        report.blocked_workers.push({ claim_id_prefix: claim.claim_id.slice(0, 12), dispatch_state: dispatch.state, launch_run_id: dispatch.launch?.run_id ?? null, worker });
      }
    } catch (error) {
      recordError(report.errors, "read_blocked_workers", error);
    }
  }

  if (selected) {
    report.dispatcher = { id: selected.id, run_attempt: selected.run_attempt, url: selected.url, conclusion: selected.conclusion };
    report.queue.claims = evidence.claims;
    report.workers = evidence.workers;
    report.errors.push(...evidence.errors);
    const workerOf = new Map(evidence.workers.map(worker => [runKey(worker.id, worker.run_attempt), worker]));
    const runIds = new Set(evidence.claims.map(claim => claim.run_id).filter(Boolean));
    // A tick grants up to the pool concurrency; each Claim needs its own successful worker.
    report.healthy =
      selected.conclusion === "success" &&
      report.queue.available &&
      report.errors.length === 0 &&
      !report.stalled &&
      evidence.grantCount > 0 &&
      evidence.distinct === evidence.grantCount &&
      runIds.size === evidence.grantCount &&
      evidence.claims.every(claim => {
        const worker = claim.run_id ? workerOf.get(runKey(claim.run_id, claim.run_attempt)) : undefined;
        return (claim.state === "completed" || claim.planned_failure) && worker?.status === "completed" && worker.conclusion === "success";
      });
  }
  return report;
}

module.exports = { collectSmokeCycle };
