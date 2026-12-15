// @ts-check
"use strict";

const { redactArtifactContent } = require("./redact_secrets.cjs");
const { expectedGitHubHost } = require("./work_queue_host.cjs");

const MAX_SUMMARY_ROWS = 32;
const MAX_SUMMARY_BYTES = 32 * 1024;
const MAX_UPDATE_SUMMARIES = 8;
const updateCounts = new WeakMap();

const UPDATES_HEADING = "### Work queue updates\n\nEach entry below is one change this step saved to the work queue, oldest first. Expand an entry to see the tasks it touched and where the change is recorded.\n\n";
const UPDATES_CAPPED = "Later work queue changes in this step are not shown here; the ledger history has every change.\n\n";

// URLs are interpolated unescaped, so every URL part must match one of these.
const REPOSITORY = /^[A-Za-z0-9_.-]+\/[A-Za-z0-9_.-]+$/;
const DECIMAL = /^[1-9][0-9]*$/;
const GIT_SHA = /^(?:[0-9a-f]{40}|[0-9a-f]{64})$/;
const BRANCH = /^[A-Za-z0-9._/-]+$/;
const HOST = /^(?:[a-z0-9.-]+|\[[0-9a-f:.]+\])$/;

// Task status words of the step summary.
const STATUS = { available: "Pending", claimed: "Running", completed: "Completed", cancelled: "Cancelled" };

const REASONS = {
  attempts_exhausted: "it used all of its attempts",
  tracker_closed: "its tracking issue was closed",
  worker_contract_obsolete: "its worker definition changed, so the task is obsolete",
  operator: "a maintainer or operator requested it",
  deadline_exceeded: "its deadline passed",
  dependency_failed: "a task it depends on was cancelled",
  worker_failed: "the worker did not report the task completed",
  worker_terminated: "the worker run was stopped",
  launch_failed: "the worker run could not be started",
  run_terminal: "the worker run ended without finishing it",
  run_missing: "the worker run could not be found",
};

/** Per operation kind: [singular title given the task name, plural title given the count]. */
const HEADLINES = {
  Work: [task => `task ${task} added`, count => `${count} tasks added`],
  Observation: [() => "dependency check recorded", count => `${count} dependency checks recorded`],
  Claim: [task => `task ${task} handed to a worker`, count => `${count} tasks handed to workers`],
  Dispatch: [task => `worker run started for task ${task}`, count => `${count} worker runs started`],
  Bound: [task => `worker run picked up task ${task}`, count => `${count} worker runs picked up their tasks`],
  Completion: [task => `task ${task} completed`, count => `${count} tasks completed`],
  ClaimCancellation: [task => `attempt at task ${task} ended early`, count => `${count} attempts ended early`],
  Release: [task => `task ${task} taken back from its worker`, count => `${count} tasks taken back from their workers`],
  WorkCancellation: [(task, operation) => `task ${task} cancelled${own(REASONS, operation.reason) ? `: ${REASONS[operation.reason]}` : ""}`, count => `${count} tasks cancelled`],
  TrackerLink: [task => `tracking issue linked to task ${task}`, count => `${count} tracking issues linked`],
  TrackerUpdate: [task => `tracking comment recorded for task ${task}`, count => `${count} tracking comments recorded`],
  WorkSteer: [task => `maintainer instruction recorded for task ${task}`, count => `${count} maintainer instructions recorded`],
};
const UNKNOWN_HEADLINE = [() => "ledger change recorded", count => `${count} ledger changes recorded`];

/** @typedef {{summary?: {addRaw(content: string): {write(): Promise<unknown>}}, warning?: (message: string) => void}} SummaryCore */

/**
 * @param {Record<string, any>} table
 * @param {unknown} key
 */
function own(table, key) {
  return typeof key === "string" && Object.hasOwn(table, key) ? table[key] : undefined;
}

/** Redacted, control-stripped, truncated, HTML-escaped display text. */
function text(value, limit = 48) {
  let content = redactArtifactContent(String(value), [], [], { decodedText: true, replacement: "[redacted]" }).content;
  content = content.replace(/[\u0000-\u001f\u007f-\u009f\u061c\u200b-\u200f\u2028-\u202e\u2060-\u2069\ufeff]/g, " ");
  const characters = [...content];
  if (characters.length > limit) content = characters.slice(0, limit).join("") + "...";
  return content.replace(/[&<>"'`|]/g, character => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;", "`": "&#96;", "|": "&#124;" })[character]);
}

function code(value, limit = 48) {
  return `<code>${text(value, limit)}</code>`;
}

function valid(pattern, value) {
  return (typeof value === "string" || typeof value === "number") && pattern.test(String(value));
}

/** The configured GitHub server, or undefined when it cannot be trusted: every link then degrades to its label. */
function serverBase() {
  try {
    const host = expectedGitHubHost();
    return HOST.test(host) ? "https://" + host : undefined;
  } catch {
    return undefined;
  }
}

/** `label` is escaped HTML; `url` comes only from the builders below. */
function link(url, label) {
  return url ? `<a href="${url}">${label}</a>` : label;
}

function runUrl(base, repository, run) {
  if (!base || !valid(REPOSITORY, repository) || !valid(DECIMAL, run?.run_id)) return undefined;
  const attempt = Number.isSafeInteger(run.run_attempt) && run.run_attempt >= 1 ? `/attempts/${run.run_attempt}` : "";
  return `${base}/${repository}/actions/runs/${run.run_id}${attempt}`;
}

function resourceUrl(base, resource) {
  if (!base || (resource?.kind !== "issue" && resource?.kind !== "pull_request") || !valid(REPOSITORY, resource.repository) || !valid(DECIMAL, resource.number)) return undefined;
  return `${base}/${resource.repository}/${resource.kind === "pull_request" ? "pull" : "issues"}/${resource.number}`;
}

function commentUrl(base, tracker, id) {
  if (tracker?.kind !== "issue" || !valid(DECIMAL, id)) return undefined;
  const issue = resourceUrl(base, tracker);
  return issue && `${issue}#issuecomment-${id}`;
}

function commitUrl(base, repository, sha) {
  return base && valid(REPOSITORY, repository) && valid(GIT_SHA, sha) ? `${base}/${repository}/commit/${sha}` : undefined;
}

function historyUrl(base, repository, branch) {
  return base && valid(REPOSITORY, repository) && valid(BRANCH, branch) ? `${base}/${repository}/commits/${branch}` : undefined;
}

function focusedWorks(state, commit) {
  const selected = new Map();
  const select = id => {
    if (selected.size < MAX_SUMMARY_ROWS && state.works.has(id)) selected.set(id, state.works.get(id));
  };
  for (const operation of commit?.operations || []) {
    if (selected.size >= MAX_SUMMARY_ROWS) break;
    if (operation.work_id) select(operation.work_id);
    if (operation.dispatch_id) {
      const dispatch = state.dispatches.get(operation.dispatch_id);
      if (dispatch) for (const id of dispatch.claims) select(state.claims.get(id)?.work_id);
    }
  }
  for (const work of state.works.values()) {
    if (selected.size >= MAX_SUMMARY_ROWS) break;
    if (work.state === "available" || work.state === "claimed") select(work.work_id);
  }
  for (const work of state.works.values()) {
    if (selected.size >= MAX_SUMMARY_ROWS) break;
    select(work.work_id);
  }
  return selected;
}

function dependencies(work) {
  if (!work.depends_on.length) return "none";
  const shown = work.depends_on.slice(0, 4).map(edge => (edge.kind === "work" ? code(edge.work_id, 16) : `${code(edge.kind)} gate`));
  if (work.depends_on.length > shown.length) shown.push(`(+${work.depends_on.length - shown.length} more)`);
  return shown.join(", ");
}

/** The Work an operation concerns: named directly, or through the Claim of its Dispatch. */
function workOf(state, operation) {
  const id = operation.work_id ?? state.claims.get(state.dispatches.get(operation.dispatch_id)?.claims[0])?.work_id;
  return id === undefined ? undefined : state.works.get(id);
}

/** Plain task name: `#8 (3f9a1c2e)` with an Issue tracker, else the short Work ID. */
function taskName(work, operation) {
  const short = text(String(work?.work_id ?? operation.work_id ?? "unknown").slice(0, 8), 8);
  return work?.tracker?.kind === "issue" && valid(DECIMAL, work.tracker.number) ? `#${work.tracker.number} (${short})` : short;
}

function trackerLink(base, work) {
  if (work?.tracker?.kind !== "issue" || !valid(DECIMAL, work.tracker.number)) return undefined;
  return link(resourceUrl(base, work.tracker), `#${work.tracker.number}`);
}

function statusNow(work) {
  if (work.state === "claimed") return `Running (attempt ${work.attempts + 1})`;
  if (work.state === "cancelled" && work.cancellation_reason !== undefined) return `Cancelled (${code(work.cancellation_reason)})`;
  return own(STATUS, work.state) ?? code(work.state);
}

function queueCounts(state) {
  const counts = { available: 0, claimed: 0, completed: 0, cancelled: 0 };
  for (const work of state.works.values()) if (Object.hasOwn(counts, work.state)) counts[work.state]++;
  return `${counts.available} pending, ${counts.claimed} running, ${counts.completed} completed, ${counts.cancelled} cancelled`;
}

function headline(state, commit) {
  const groups = new Map();
  for (const operation of commit.operations) {
    const group = groups.get(operation.kind);
    if (group) group.push(operation);
    else groups.set(operation.kind, [operation]);
  }
  if (!groups.size) return "Work queue updated";
  const parts = [];
  for (const [kind, operations] of groups) {
    const [singular, plural] = own(HEADLINES, kind) ?? UNKNOWN_HEADLINE;
    parts.push(operations.length === 1 ? singular(taskName(workOf(state, operations[0]), operations[0]), operations[0]) : plural(operations.length));
  }
  const title = parts.join("; ");
  return title[0].toUpperCase() + title.slice(1);
}

function reasonText(reason) {
  if (reason === undefined) return "";
  const phrase = own(REASONS, reason);
  return phrase ? `: ${phrase} (${code(reason)})` : ` (${code(reason)})`;
}

/** What one operation did, in task words; never Work payloads, Completion effects or steering text. */
function happened(base, commit, operation, work) {
  switch (operation.kind) {
    case "Work":
      return `Added to the queue${commit.request.kind === "finish" ? " as a follow-up task" : ""} in pool ${code(operation.pool)}. It waits for a dispatcher to hand it to a worker.`;
    case "Observation": {
      const resource = operation.resource;
      return `Dependency checked: ${link(resourceUrl(base, resource), `${text(resource?.repository)}#${text(resource?.number)}`)} is ${code(operation.state)} for condition ${code(operation.condition)}.`;
    }
    case "Claim":
      return `Handed to a worker as attempt ${(work?.attempts ?? 0) + 1}. Its worker run is being started.`;
    case "Dispatch":
      return "Worker run started.";
    case "Bound":
      return "The worker run picked up the task.";
    case "Completion":
      return "Completed by its worker run.";
    case "ClaimCancellation":
      return `The attempt ended without completing the task${reasonText(operation.reason)}.`;
    case "Release":
      return `Taken back from its worker run${reasonText(operation.reason)}.`;
    case "WorkCancellation":
      return `Cancelled${reasonText(operation.reason)}. It will not run again.`;
    case "TrackerLink":
      return operation.tracker?.kind === "issue" ? "Linked to its tracking issue. Comment on the issue to steer the task; close the issue to cancel it." : "Linked to its project card.";
    case "TrackerUpdate":
      return work?.tracker?.kind === "issue" ? "Status comment recorded on its tracking issue." : "Tracker update recorded.";
    case "WorkSteer":
      return "Maintainer instruction recorded. The worker receives it with its next attempt.";
    default:
      return `Ledger operation ${code(operation.kind)} recorded.`;
  }
}

function provenance(state, base, operation, work) {
  const links = [];
  const add = (url, label) => {
    links.push(link(url, label));
  };
  if (work?.subject) add(resourceUrl(base, work.subject), `about ${text(work.subject.repository)}#${text(work.subject.number)}`);
  if (work && operation.kind !== "Work") {
    const creator = state.workCreators.get(work.work_id);
    if (creator?.run_id != null) add(runUrl(base, state.repository, creator), `added by run ${text(creator.run_id)}`);
  }
  const dispatch = state.dispatches.get(operation.dispatch_id ?? state.claims.get(operation.claim_id ?? work?.claim_id)?.dispatch_id);
  const run = dispatch?.run ?? (dispatch?.launch ? { run_id: dispatch.launch.run_id } : undefined);
  if (run?.run_id != null) add(runUrl(base, state.repository, run), `worker run ${text(run.run_id)}`);
  if (operation.kind === "Dispatch" && operation.revision != null) add(commitUrl(base, state.repository, operation.revision), `worker code ${text(String(operation.revision).slice(0, 7), 7)}`);
  if (operation.kind === "TrackerUpdate" && operation.update_id != null) add(commentUrl(base, work?.tracker, operation.update_id), "comment");
  if (operation.kind === "WorkSteer" && operation.comment_id != null) add(commentUrl(base, work?.tracker, operation.comment_id), "comment");
  return links.length ? links.join(" · ") : "none";
}

function changeRow(state, base, commit, operation) {
  const work = workOf(state, operation);
  const task = work ? [trackerLink(base, work), code(String(work.work_id).slice(0, 8), 8), code(work.node_key, 32)].filter(Boolean).join(" · ") : "n/a";
  return `| ${task} | ${happened(base, commit, operation, work)} | ${work ? statusNow(work) : "n/a"} | ${provenance(state, base, operation, work)} |`;
}

function recordedBullets(state, base, commit, ledger) {
  const bullets = [];
  if (valid(GIT_SHA, ledger.sha)) {
    const sha = /** @type {string} */ ledger.sha;
    const history = historyUrl(base, state.repository, ledger.branch);
    bullets.push(
      `- ${commit ? "Ledger entry" : "Latest ledger entry"} ${link(commitUrl(base, state.repository, sha), code(sha.slice(0, 7)))}` +
        (ledger.branch ? ` on branch ${code(ledger.branch)}` : "") +
        (history ? ` (${link(history, "history")})` : "") +
        (commit ? ": the Git commit that saved this change." : ": the Git commit this view was read from.")
    );
  }
  const actor = commit?.actor;
  if (actor) {
    let saved = `- Saved by the ${code(actor.role)} role`;
    if (actor.workflow) saved += ` of ${code(actor.workflow, 96)}`;
    if (actor.run_id !== undefined) {
      const attempt = Number.isSafeInteger(actor.run_attempt) ? `, attempt ${actor.run_attempt}` : "";
      saved += ` in ${link(runUrl(base, state.repository, actor), `run ${text(actor.run_id)}${attempt}`)}`;
    }
    bullets.push(saved + ".");
  }
  if (commit) {
    const at = Number.isSafeInteger(commit.at) ? new Date(/** @type {number} */ commit.at) : undefined;
    const recorded = at && !Number.isNaN(at.getTime()) ? `, recorded ${code(at.toISOString().slice(0, 19) + "Z")}` : "";
    bullets.push(`- Queue commit ${code(commit.id, 24)}, request ${code(commit.request.kind)}${recorded}.`);
  }
  return bullets;
}

/**
 * Render only metadata from a validated projection, never Work payloads or receipts.
 * @param {{request: {kind: string}, id: string, actor?: {role: string, workflow?: string, run_id?: string, run_attempt?: number}, at?: number, operations: Array<Record<string, any>>} | undefined} [commit]
 * @param {{sha?: string | null, branch?: string}} [ledger] the queue branch commit the state was read from or saved as
 */
function renderWorkQueue(state, commit = undefined, ledger = {}) {
  const base = serverBase();
  const works = focusedWorks(state, commit);
  let active = 0;
  let unbound = 0;
  let open = 0;
  for (const dispatch of state.dispatches.values()) {
    if (dispatch.state === "closed") continue;
    active++;
    if (dispatch.state !== "bound") unbound++;
  }
  for (const claim of state.claims.values()) if (claim.state === "open") open++;
  const operations = commit?.operations ?? [];
  const head = ["<details>", `<summary>${commit ? headline(state, commit) : `Work queue now: ${state.works.size ? queueCounts(state) : "no tasks"}`}</summary>`, ""];
  const changesHeader = operations.length ? ["**What changed**", "", "| Task | What happened | Status now | Links |", "| --- | --- | --- | --- |"] : [];
  const bullets = recordedBullets(state, base, commit, ledger);
  const recorded = bullets.length ? ["**Where this is recorded**", "", ...bullets, ""] : [];
  const tasks = state.works.size === 1 ? "1 task" : `${state.works.size} tasks`;
  const queueLine = commit ? [`**Queue after this change:** ${state.works.size ? `${tasks}: ${queueCounts(state)}.` : "no tasks."}`, ""] : [];
  const ledgerHead = [
    "<details>",
    "<summary>Ledger details</summary>",
    "",
    "Ledger terms: a Work node is a task, a Claim is one attempt at it, a Dispatch is one worker run launched for it.",
    "",
    `${state.works.size} Work nodes; ${open} open Claims; ${active} active Dispatches (${unbound} not yet bound to a run).`,
    "",
    "This is committed ledger state, not a scheduling grant. Available Work may still be blocked by dependencies or pool capacity.",
    "",
    "### Work nodes and Claim ownership",
    "",
    "Updated nodes are shown first, followed by other unsettled Work. Identifiers are shortened for display; table order is not scheduler order. Concurrent writers can advance the ledger after this view.",
    "",
    "| Work / node | Profile | Priority | Pool | Work state | Attempts | Predecessors |",
    "| --- | --- | ---: | --- | --- | --- | --- |",
  ];
  const claimHeader = ["| Dispatch / handle | Claim | Work | Claim state | Dispatch state | Run |", "| --- | --- | --- | --- | --- | --- |"];
  let bytes = Buffer.byteLength([...head, ...changesHeader, ...recorded, ...queueLine, ...ledgerHead, ...claimHeader].join("\n"), "utf8");
  function row(target, line) {
    const length = Buffer.byteLength(line + "\n", "utf8");
    if (bytes + length > MAX_SUMMARY_BYTES - 2048) return false;
    target.push(line);
    bytes += length;
    return true;
  }
  const changeRows = [];
  for (const operation of operations) {
    if (changeRows.length >= MAX_SUMMARY_ROWS || !row(changeRows, changeRow(state, base, commit, operation))) break;
  }
  const workRows = [];
  for (const work of works.values()) {
    const tracker = trackerLink(base, work);
    if (
      !row(
        workRows,
        `| ${tracker ? `${tracker} ` : ""}${code(work.work_id, 16)} / ${code(work.node_key)} | ${code(work.worker_profile)} | ${work.priority} | ${code(work.pool)} | ${code(work.state)} | ${work.attempts} | ${dependencies(work)} |`
      )
    )
      break;
  }
  const claimRows = [];
  const orderedClaims = function* () {
    for (const current of [true, false]) {
      for (const focused of [true, false]) {
        for (const claim of state.claims.values()) {
          if ((state.works.get(claim.work_id).claim_id === claim.claim_id) === current && works.has(claim.work_id) === focused) yield claim;
        }
      }
    }
  };
  for (const claim of orderedClaims()) {
    if (claimRows.length >= MAX_SUMMARY_ROWS) break;
    const dispatch = state.dispatches.get(claim.dispatch_id);
    const run = dispatch.run ? link(runUrl(base, state.repository, dispatch.run), `${code(dispatch.run.run_id)} attempt ${dispatch.run.run_attempt}`) : "none";
    if (!row(claimRows, `| ${code(claim.dispatch_id, 16)} / ${code(claim.handle)} | ${code(claim.claim_id, 16)} | ${code(claim.work_id, 16)} | ${code(claim.state)} | ${code(dispatch.state)} | ${run} |`)) break;
  }
  const changes = changesHeader.length ? [...changesHeader, ...changeRows, ...(changeRows.length < operations.length ? ["", `Showing ${changeRows.length} of ${operations.length} changes.`] : []), ""] : [];
  return [
    ...head,
    ...changes,
    ...recorded,
    ...queueLine,
    ...ledgerHead,
    ...(workRows.length ? workRows : ["| No Work nodes shown | | | | | | |"]),
    "",
    `Showing ${workRows.length} of ${state.works.size} Work nodes.`,
    "",
    ...claimHeader,
    ...(claimRows.length ? claimRows : ["| No Claims shown | | | | | |"]),
    "",
    `Showing ${claimRows.length} of ${state.claims.size} Claims.`,
    "",
    "A Completion records the worker's effects; cancelled Claims cannot authorize effects.",
    "",
    "</details>",
    "",
    "</details>",
    "",
    "",
    "",
  ].join("\n");
}

/**
 * Summary failures must not change a successful CAS outcome or launch fencing.
 * @param {SummaryCore | undefined} coreApi
 * @param {{sha?: string | null, branch?: string}} [ledger] the queue branch commit that saved `commit`
 */
async function writeWorkQueueUpdateSummary(coreApi, state, commit, ledger = {}) {
  if (!coreApi?.summary) return;
  const count = updateCounts.get(coreApi.summary) || 0;
  if (count > MAX_UPDATE_SUMMARIES) return;
  updateCounts.set(coreApi.summary, count + 1);
  try {
    // Render inside the guard: the ledger write already succeeded, so no summary failure may surface as a publication failure.
    const markdown = count === MAX_UPDATE_SUMMARIES ? UPDATES_CAPPED : (count === 0 ? UPDATES_HEADING : "") + renderWorkQueue(state, commit, ledger);
    await coreApi.summary.addRaw(markdown).write();
  } catch (error) {
    const warning = coreApi.warning || console.warn;
    warning("Queue update committed, but its step summary could not be written. Publication and Claim accounting are unchanged.");
  }
}

module.exports = { MAX_SUMMARY_BYTES, MAX_SUMMARY_ROWS, MAX_UPDATE_SUMMARIES, REASONS, renderWorkQueue, writeWorkQueueUpdateSummary };
