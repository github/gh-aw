// @ts-check
"use strict";

// Step summaries of the work queue: the conclusion activity summary
// (main("summary")) and one entry per committed queue update. Only metadata of
// a validated projection is rendered, never Work payloads or receipts.

const { plainError, sortedKeys } = require("./work_queue_codec.cjs");
const { DECIMAL_PATTERN, scalarText } = require("./work_queue_validate.cjs");
const { ENUMS, LIMITS, PATTERNS } = require("./work_queue_runtime_schema.cjs");
const { DEFAULT_BRANCH } = require("./work_queue_schema.cjs");
const { fifoCompare } = require("./work_queue_selection.cjs");
const { pendingWork } = require("./work_queue_graph.cjs");
const { expectedGitHubHost } = require("./work_queue_host.cjs");
const { redactArtifactContent } = require("./redact_secrets.cjs");
const { collectAddMaskedValues } = require("./add_mask_redaction.cjs");

/** @typedef {import("./work_queue_projection.cjs").Projection} Projection */
/** @typedef {Record<string, any>} WireRecord */

const MAX_ROWS = LIMITS.summaryRows;
const MAX_BYTES = LIMITS.summaryBytes;
const MAX_UPDATES = LIMITS.updateSummaries;
const UPDATES_HEADING = "### Work queue updates\n\nEach entry below is one change this step saved to the work queue, oldest first. Expand an entry to see the tasks it touched and where the change is recorded.\n\n";
const UPDATES_CAPPED = "Later work queue changes in this step are not shown here; the ledger history has every change.\n\n";
const BRANCH_PATTERN = PATTERNS.summaryBranch;
const HOST_PATTERN = PATTERNS.summaryHost;
const CONTROL_PATTERN = /[\u0000-\u001f\u007f-\u009f\u061c\u200b-\u200f\u2028-\u202e\u2060-\u2069\ufeff]/gu;
const STATE_PATTERN = new RegExp(PATTERNS.summaryState.source, "g");
/** @type {Record<string, string>} */
const ESCAPES = { "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;", "`": "&#96;", "|": "&#124;" };
const OPERATION_KINDS = ENUMS.SummaryOperationKind;
/** @type {Record<string, string>} */
const STATUS = { available: "Pending", claimed: "Running", completed: "Completed", cancelled: "Cancelled" };

/** Cancellation and release reasons in task words (summaries and Issue comments). */
const reasonPhrases = Object.freeze({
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
});

/** @param {string} reason @returns {string | undefined} */
const phraseOf = reason => (Object.hasOwn(reasonPhrases, reason) ? /** @type {Record<string, string>} */ reasonPhrases[reason] : undefined);

/** @param {string} format task headline with "%s" */
const taskHeadline = format => (/** @type {string} */ task) => format.replace("%s", task);

/** Singular (task, operation) and plural (count) titles per operation kind. */
/** @type {Record<string, [(task: string, operation: WireRecord) => string, string]>} */
const HEADLINES = {
  Work: [taskHeadline("task %s added"), "tasks added"],
  Observation: [() => "dependency check recorded", "dependency checks recorded"],
  Claim: [taskHeadline("task %s handed to a worker"), "tasks handed to workers"],
  Dispatch: [taskHeadline("worker run started for task %s"), "worker runs started"],
  Bound: [taskHeadline("worker run picked up task %s"), "worker runs picked up their tasks"],
  Completion: [taskHeadline("task %s completed"), "tasks completed"],
  ClaimCancellation: [taskHeadline("attempt at task %s ended early"), "attempts ended early"],
  Release: [taskHeadline("task %s taken back from its worker"), "tasks taken back from their workers"],
  WorkCancellation: [(task, operation) => (typeof operation.reason === "string" && phraseOf(operation.reason) ? `task ${task} cancelled: ${phraseOf(operation.reason)}` : `task ${task} cancelled`), "tasks cancelled"],
  TrackerLink: [taskHeadline("tracking issue linked to task %s"), "tracking issues linked"],
  TrackerUpdate: [taskHeadline("tracking comment recorded for task %s"), "tracking comments recorded"],
  WorkSteer: [taskHeadline("maintainer instruction recorded for task %s"), "maintainer instructions recorded"],
};
/** @type {[(task: string, operation: WireRecord) => string, string]} */
const UNKNOWN_HEADLINE = [() => "ledger change recorded", "ledger changes recorded"];

/** What an operation of a fixed text, or of a reason (prefix, suffix), did. */
/** @type {Record<string, string>} */
const HAPPENED = {
  Dispatch: "Worker run started.",
  Bound: "The worker run picked up the task.",
  Completion: "Completed by its worker run.",
  WorkSteer: "Maintainer instruction recorded. The worker receives it with its next attempt.",
};
/** @type {Record<string, [string, string]>} */
const HAPPENED_REASON = { ClaimCancellation: ["The attempt ended without completing the task", "."], Release: ["Taken back from its worker run", "."], WorkCancellation: ["Cancelled", ". It will not run again."] };

/**
 * Display text without credentials or the values its `::add-mask::` lines
 * register, control-stripped, truncated (code points) and HTML-escaped.
 * @param {string} value @param {number} limit
 */
function summaryText(value, limit) {
  const redacted = value === "" ? "" : redactArtifactContent(value, [], collectAddMaskedValues(value), { decodedText: true, replacement: "[redacted]" }).content;
  const points = [...redacted.replace(CONTROL_PATTERN, " ")];
  const content = points.length > limit ? points.slice(0, limit).join("") + "..." : points.join("");
  return content.replace(/[&<>"'`|]/g, char => ESCAPES[char]);
}

/** @param {string} value @param {number} limit */
const summaryCode = (value, limit) => `<code>${summaryText(value, limit)}</code>`;
/** @param {string} url @param {string} label */
const summaryLink = (url, label) => (url === "" ? label : `<a href="${url}">${label}</a>`);

/** The first count UTF-8 bytes of text (Go byte slicing). @param {string} text @param {number} count */
function firstUnits(text, count) {
  const bytes = Buffer.from(text, "utf8");
  return bytes.length <= count ? text : bytes.subarray(0, count).toString("utf8");
}

/** @param {unknown} value */
const text = value => (typeof value === "string" ? value : "");

/** The keys of a checkpoint state field in restore order when the ledger starts with a Checkpoint. @param {Projection} state @param {string} field @returns {string[]} */
function checkpointRestoredKeys(state, field) {
  const operation = state.transactions[0]?.operations?.[0];
  const records = operation?.kind === "Checkpoint" ? operation.state?.[field] : undefined;
  return records && typeof records === "object" && !Array.isArray(records) ? sortedKeys(records) : [];
}

/** Work in ledger insertion order: the checkpoint's in key order, then by position. @param {Projection} state @returns {WireRecord[]} */
function orderedWorks(state) {
  const restored = checkpointRestoredKeys(state, "works").filter(id => state.works[id]);
  const seen = new Set(restored);
  const rest = Object.values(state.works).filter(work => !seen.has(work.work_id));
  return [...restored.map(id => state.works[id]), ...rest.sort((a, b) => fifoCompare(a.position, b.position))];
}

/** One projection rendered against one server base. */
class SummaryView {
  /** @param {Projection} state @param {string} base */
  constructor(state, base) {
    this.state = state;
    this.base = base;
  }

  /** @param {string} path */
  repoURL(path) {
    return this.base === "" || !PATTERNS.canonicalRepository.test(this.state.repository) ? "" : `${this.base}/${this.state.repository}/${path}`;
  }

  /** @param {string} runID @param {number} attempt */
  runURL(runID, attempt) {
    return DECIMAL_PATTERN.test(runID) ? this.repoURL(`actions/runs/${runID}${attempt >= 1 ? `/attempts/${attempt}` : ""}`) : "";
  }

  /** @param {unknown} kind @param {unknown} repository @param {unknown} number */
  resourceURL(kind, repository, number) {
    if (this.base === "" || (kind !== "issue" && kind !== "pull_request") || !PATTERNS.canonicalRepository.test(text(repository)) || !DECIMAL_PATTERN.test(text(number))) {
      return "";
    }
    return `${this.base}/${repository}/${kind === "pull_request" ? "pull" : "issues"}/${number}`;
  }

  /** @param {WireRecord | undefined} tracker @param {string} id */
  commentURL(tracker, id) {
    if (!tracker || tracker.kind !== "issue" || !DECIMAL_PATTERN.test(id)) {
      return "";
    }
    const issue = this.resourceURL(tracker.kind, tracker.repository, tracker.number);
    return issue === "" ? "" : `${issue}#issuecomment-${id}`;
  }

  /** @param {string} sha */
  commitURL(sha) {
    return PATTERNS.gitRevision.test(sha) ? this.repoURL(`commit/${sha}`) : "";
  }

  /** @param {string} branch */
  historyURL(branch) {
    return BRANCH_PATTERN.test(branch) ? this.repoURL(`commits/${branch}`) : "";
  }

  /** The Work of a Dispatch's Claim. @param {unknown} dispatchID */
  dispatchWork(dispatchID) {
    const dispatch = this.state.dispatches[text(dispatchID)];
    const claim = dispatch && this.state.claims[dispatch.claims[0]];
    return claim ? this.state.works[claim.work_id] : undefined;
  }

  /** The Work an operation concerns: named directly, or through its Dispatch's Claim. @param {WireRecord} operation */
  workOf(operation) {
    return Object.hasOwn(operation, "work_id") ? this.state.works[text(operation.work_id)] : this.dispatchWork(operation.dispatch_id);
  }

  /** Updated Work first, then other pending Work, then the rest; at most MAX_ROWS. @param {WireRecord[]} works @param {WireRecord[]} operations */
  focusedWorks(works, operations) {
    /** @type {WireRecord[]} */
    const order = [];
    const ids = new Set();
    /** @param {WireRecord | undefined} work */
    const select = work => {
      if (work && order.length < MAX_ROWS && !ids.has(work.work_id)) {
        ids.add(work.work_id);
        order.push(work);
      }
    };
    for (const operation of operations) {
      if (typeof operation.work_id === "string" && operation.work_id !== "") {
        select(this.state.works[operation.work_id]);
      }
      if (typeof operation.dispatch_id === "string" && operation.dispatch_id !== "") {
        select(this.dispatchWork(operation.dispatch_id));
      }
    }
    works.filter(work => pendingWork(work.state)).forEach(select);
    works.forEach(select);
    return { order, ids };
  }

  /** @param {WireRecord | undefined} work @param {WireRecord} operation */
  taskName(work, operation) {
    const id = work ? work.work_id : operation.work_id != null ? scalarText(operation.work_id) : "unknown";
    const short = summaryText(firstUnits(id, 8), 8);
    return issueNumber(work) ? `#${work?.tracker.number} (${short})` : short;
  }

  /** @param {WireRecord | undefined} work */
  trackerLink(work) {
    return issueNumber(work) ? summaryLink(this.resourceURL("issue", work?.tracker.repository, work?.tracker.number), `#${work?.tracker.number}`) : "";
  }

  /** @param {WireRecord[]} operations */
  headline(operations) {
    /** @type {Map<string, WireRecord[]>} */
    const groups = new Map();
    for (const operation of operations) {
      const kind = scalarText(operation.kind);
      groups.set(kind, [...(groups.get(kind) ?? []), operation]);
    }
    if (groups.size === 0) {
      return "Work queue updated";
    }
    const title = [...groups]
      .map(([kind, group]) => {
        const [singular, plural] = Object.hasOwn(HEADLINES, kind) ? HEADLINES[kind] : UNKNOWN_HEADLINE;
        return group.length === 1 ? singular(this.taskName(this.workOf(group[0]), group[0]), group[0]) : `${group.length} ${plural}`;
      })
      .join("; ");
    return title[0].toUpperCase() + title.slice(1);
  }

  /** What one operation did, in task words. @param {WireRecord | null} commit @param {WireRecord} operation @param {WireRecord | undefined} work */
  happened(commit, operation, work) {
    const kind = operation.kind;
    if (Object.hasOwn(HAPPENED, kind)) {
      return HAPPENED[kind];
    }
    if (Object.hasOwn(HAPPENED_REASON, kind)) {
      return HAPPENED_REASON[kind][0] + reasonText(operation) + HAPPENED_REASON[kind][1];
    }
    switch (kind) {
      case "Work":
        return `Added to the queue${commit?.request.kind === "finish" ? " as a follow-up task" : ""} in pool ${summaryCode(scalarText(operation.pool), 48)}. It waits for a dispatcher to hand it to a worker.`;
      case "Observation": {
        const resource = operation.resource && typeof operation.resource === "object" ? operation.resource : {};
        const label = `${summaryText(scalarText(resource.repository), 48)}#${summaryText(scalarText(resource.number), 48)}`;
        return `Dependency checked: ${summaryLink(this.resourceURL(resource.kind, resource.repository, resource.number), label)} is ${summaryCode(scalarText(operation.state), 48)} for condition ${summaryCode(scalarText(operation.condition), 48)}.`;
      }
      case "Claim":
        return `Handed to a worker as attempt ${(work ? work.attempts : 0) + 1}. Its worker run is being started.`;
      case "TrackerLink":
        return operation.tracker?.kind === "issue" ? "Linked to its tracking issue. Comment on the issue to steer the task; close the issue to cancel it." : "Linked to its project card.";
      case "TrackerUpdate":
        return work?.tracker?.kind === "issue" ? "Status comment recorded on its tracking issue." : "Tracker update recorded.";
    }
    return `Ledger operation ${summaryCode(scalarText(kind), 48)} recorded.`;
  }

  /** @param {WireRecord} operation @param {WireRecord | undefined} work */
  provenance(operation, work) {
    const links = [];
    if (work?.subject) {
      const { kind, repository, number } = work.subject;
      links.push(summaryLink(this.resourceURL(kind, repository, number), `about ${summaryText(repository, 48)}#${summaryText(number, 48)}`));
    }
    const creator = work && operation.kind !== "Work" ? this.state.work_creators[work.work_id] : undefined;
    if (creator && creator.run_id) {
      links.push(summaryLink(this.runURL(creator.run_id, creator.run_attempt ?? 0), `added by run ${summaryText(creator.run_id, 48)}`));
    }
    let dispatchID = operation.dispatch_id;
    if (typeof dispatchID !== "string") {
      const claimID = typeof operation.claim_id === "string" ? operation.claim_id : (work?.claim_id ?? "");
      dispatchID = this.state.claims[claimID]?.dispatch_id;
    }
    const dispatch = this.state.dispatches[text(dispatchID)];
    if (dispatch) {
      const runID = dispatch.run ? dispatch.run.run_id : (dispatch.launch?.run_id ?? "");
      if (runID) {
        links.push(summaryLink(this.runURL(runID, dispatch.run ? dispatch.run.run_attempt : 0), `worker run ${summaryText(runID, 48)}`));
      }
    }
    if (operation.kind === "Dispatch" && operation.revision != null) {
      const revision = scalarText(operation.revision);
      links.push(summaryLink(this.commitURL(revision), `worker code ${summaryText(firstUnits(revision, 7), 7)}`));
    }
    const comment = operation.kind === "TrackerUpdate" ? operation.update_id : operation.kind === "WorkSteer" ? operation.comment_id : null;
    if (comment != null) {
      links.push(summaryLink(this.commentURL(work?.tracker, scalarText(comment)), "comment"));
    }
    return links.length === 0 ? "none" : links.join(" · ");
  }

  /** @param {WireRecord | null} commit @param {WireRecord} operation */
  changeRow(commit, operation) {
    const work = this.workOf(operation);
    let task = "n/a";
    let status = "n/a";
    if (work) {
      const link = this.trackerLink(work);
      task = [...(link ? [link] : []), summaryCode(firstUnits(work.work_id, 8), 8), summaryCode(work.node_key, 32)].join(" · ");
      status = statusNow(work);
    }
    return `| ${task} | ${this.happened(commit, operation, work)} | ${status} | ${this.provenance(operation, work)} |`;
  }

  /** @param {WireRecord | null} commit @param {string} sha @param {string} branch */
  recordedBullets(commit, sha, branch) {
    const bullets = [];
    if (PATTERNS.gitRevision.test(sha)) {
      const history = this.historyURL(branch);
      bullets.push(
        `- ${commit ? "Ledger entry" : "Latest ledger entry"} ${summaryLink(this.commitURL(sha), summaryCode(sha.slice(0, 7), 48))}` +
          (branch !== "" ? ` on branch ${summaryCode(branch, 48)}` : "") +
          (history !== "" ? ` (${summaryLink(history, "history")})` : "") +
          (commit ? ": the Git commit that saved this change." : ": the Git commit this view was read from.")
      );
    }
    if (commit) {
      const actor = commit.actor;
      const attempt = actor.run_attempt ?? 0;
      bullets.push(
        `- Saved by the ${summaryCode(text(actor.role), 48)} role` +
          (actor.workflow ? ` of ${summaryCode(actor.workflow, 96)}` : "") +
          (actor.run_id ? ` in ${summaryLink(this.runURL(actor.run_id, attempt), `run ${summaryText(actor.run_id, 48)}, attempt ${attempt}`)}` : "") +
          "."
      );
      const recorded = Math.abs(commit.at) <= 8640000000000000 ? `, recorded ${summaryCode(new Date(commit.at).toISOString().slice(0, 19) + "Z", 48)}` : "";
      bullets.push(`- Queue commit ${summaryCode(commit.id, 24)}, request ${summaryCode(commit.request.kind, 48)}${recorded}.`);
    }
    return bullets;
  }
}

/** @param {WireRecord | undefined} work */
function issueNumber(work) {
  return !!work?.tracker && work.tracker.kind === "issue" && DECIMAL_PATTERN.test(text(work.tracker.number));
}

/** @param {WireRecord} work */
function summaryDependencies(work) {
  const edges = work.depends_on ?? [];
  const shown = edges.slice(0, 4).map((/** @type {WireRecord} */ edge) => (edge.kind === "work" ? summaryCode(edge.work_id, 16) : `${summaryCode(edge.kind, 48)} gate`));
  return edges.length === 0 ? "none" : [...shown, ...(edges.length > 4 ? [`(+${edges.length - 4} more)`] : [])].join(", ");
}

/** @param {WireRecord} work */
function statusNow(work) {
  if (work.state === "claimed") {
    return `Running (attempt ${work.attempts + 1})`;
  }
  if (work.state === "cancelled" && work.cancellation_reason) {
    return `Cancelled (${summaryCode(work.cancellation_reason, 48)})`;
  }
  return Object.hasOwn(STATUS, work.state) ? STATUS[work.state] : summaryCode(work.state, 48);
}

/** @param {WireRecord[]} works */
function queueCounts(works) {
  /** @param {string} state */
  const count = state => works.filter(work => work.state === state).length;
  return `${count("available")} pending, ${count("claimed")} running, ${count("completed")} completed, ${count("cancelled")} cancelled`;
}

/** @param {WireRecord} operation */
function reasonText(operation) {
  const reason = scalarText(operation.reason);
  const phrase = phraseOf(reason);
  return !Object.hasOwn(operation, "reason") ? "" : phrase ? `: ${phrase} (${summaryCode(reason, 48)})` : ` (${summaryCode(reason, 48)})`;
}

/** The trusted GitHub server, or "" when every link degrades to its label. @param {string} serverURL */
function summaryServerBase(serverURL) {
  try {
    const host = expectedGitHubHost(serverURL);
    return HOST_PATTERN.test(host) ? `https://${host}` : "";
  } catch {
    return "";
  }
}

/**
 * The step-summary view of state, focused on commit when non-null; sha and
 * branch name the queue branch commit it was read from or saved as.
 * @param {Projection} state @param {WireRecord | null} commit @param {string} sha @param {string} branch @param {string} serverURL GITHUB_SERVER_URL
 * @returns {string}
 */
function renderWorkQueue(state, commit, sha, branch, serverURL) {
  const view = new SummaryView(state, summaryServerBase(serverURL));
  /** @type {WireRecord[]} */
  const operations = commit ? commit.operations : [];
  const works = orderedWorks(state);
  const workCount = works.length;
  const focused = view.focusedWorks(works, operations);
  const active = state.dispatchOrder.map(id => state.dispatches[id]).filter(dispatch => dispatch.state !== "closed");
  const unbound = active.filter(dispatch => dispatch.state !== "bound").length;
  const open = Object.values(state.claims).filter(claim => claim.state === "open").length;
  const summaryLine = commit ? view.headline(operations) : workCount > 0 ? `Work queue now: ${queueCounts(works)}` : "Work queue now: no tasks";
  const head = ["<details>", `<summary>${summaryLine}</summary>`, ""];
  const changesHeader = operations.length > 0 ? ["**What changed**", "", "| Task | What happened | Status now | Links |", "| --- | --- | --- | --- |"] : [];
  const bullets = view.recordedBullets(commit, sha, branch);
  const recorded = bullets.length > 0 ? ["**Where this is recorded**", "", ...bullets, ""] : [];
  const tasks = workCount === 1 ? "1 task" : `${workCount} tasks`;
  const queueLine = commit ? [`**Queue after this change:** ${workCount > 0 ? `${tasks}: ${queueCounts(works)}.` : "no tasks."}`, ""] : [];
  const ledgerHead = [
    "<details>",
    "<summary>Ledger details</summary>",
    "",
    "Ledger terms: a Work node is a task, a Claim is one attempt at it, a Dispatch is one worker run launched for it.",
    "",
    `${workCount} Work nodes; ${open} open Claims; ${active.length} active Dispatches (${unbound} not yet bound to a run).`,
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
  let bytes = Buffer.byteLength([...head, ...changesHeader, ...recorded, ...queueLine, ...ledgerHead, ...claimHeader].join("\n"));
  /** Appends line when it fits the byte budget. @param {string[]} target @param {string} line */
  const row = (target, line) => {
    const length = Buffer.byteLength(line) + 1;
    if (bytes + length > MAX_BYTES - 2048) {
      return false;
    }
    target.push(line);
    bytes += length;
    return true;
  };
  /** @type {string[]} */
  const changeRows = [];
  for (const operation of operations) {
    if (changeRows.length >= MAX_ROWS || !row(changeRows, view.changeRow(commit, operation))) {
      break;
    }
  }
  /** @type {string[]} */
  const workRows = [];
  for (const work of focused.order) {
    const tracker = view.trackerLink(work);
    const line = `| ${tracker ? `${tracker} ` : ""}${summaryCode(work.work_id, 16)} / ${summaryCode(work.node_key, 48)} | ${summaryCode(work.worker_profile, 48)} | ${work.priority} | ${summaryCode(work.pool, 48)} | ${summaryCode(work.state, 48)} | ${work.attempts} | ${summaryDependencies(work)} |`;
    if (!row(workRows, line)) {
      break;
    }
  }
  const claims = require("./work_queue_reconcile.cjs").orderedClaims(state);
  /** @type {string[]} */
  const claimRows = [];
  let done = false;
  for (const current of [true, false]) {
    for (const isFocused of [true, false]) {
      for (const claim of claims) {
        if (done || (state.works[claim.work_id].claim_id === claim.claim_id) !== current || focused.ids.has(claim.work_id) !== isFocused) {
          continue;
        }
        if (claimRows.length >= MAX_ROWS) {
          done = true;
          continue;
        }
        const dispatch = state.dispatches[claim.dispatch_id];
        const run = dispatch.run ? summaryLink(view.runURL(dispatch.run.run_id, dispatch.run.run_attempt), `${summaryCode(dispatch.run.run_id, 48)} attempt ${dispatch.run.run_attempt}`) : "none";
        const line = `| ${summaryCode(claim.dispatch_id, 16)} / ${summaryCode(claim.handle, 48)} | ${summaryCode(claim.claim_id, 16)} | ${summaryCode(claim.work_id, 16)} | ${summaryCode(claim.state, 48)} | ${summaryCode(dispatch.state, 48)} | ${run} |`;
        if (!row(claimRows, line)) {
          done = true;
        }
      }
    }
  }
  const changes = changesHeader.length > 0 ? [...changesHeader, ...changeRows, ...(changeRows.length < operations.length ? ["", `Showing ${changeRows.length} of ${operations.length} changes.`] : []), ""] : [];
  const claimCount = Object.keys(state.claims).length;
  return [
    ...head,
    ...changes,
    ...recorded,
    ...queueLine,
    ...ledgerHead,
    ...(workRows.length > 0 ? workRows : ["| No Work nodes shown | | | | | | |"]),
    "",
    `Showing ${workRows.length} of ${workCount} Work nodes.`,
    "",
    ...claimHeader,
    ...(claimRows.length > 0 ? claimRows : ["| No Claims shown | | | | | |"]),
    "",
    `Showing ${claimRows.length} of ${claimCount} Claims.`,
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

/** @param {string} label @param {string[]} before @param {string[]} after */
function summaryStateTable(label, before, after) {
  const states = sortedKeys(Object.fromEntries([...before, ...after].map(state => [state, true])));
  /** @param {string[]} values @param {string} state */
  const count = (values, state) => values.filter(value => value === state).length;
  return [`| ${label} state | At activation | At conclusion |`, "| --- | ---: | ---: |", ...states.map(state => `| ${state.replace(STATE_PATTERN, "")} | ${count(before, state)} | ${count(after, state)} |`)];
}

/** @param {Record<string, WireRecord>} records */
const statesOf = records => Object.values(records).map(record => record.state);

/** The queue activity since the activation snapshot. @param {{envelope: WireRecord, projection: Projection}} snapshot @param {Projection} current */
function renderActivitySummary(snapshot, current) {
  const before = snapshot.projection;
  /** @type {Record<string, number>} */
  const kinds = {};
  let added = 0;
  for (const commit of current.transactions) {
    if (before.requests.has(commit.request.id)) {
      continue;
    }
    added++;
    for (const operation of commit.operations) {
      const kind = scalarText(operation.kind);
      kinds[kind] = (kinds[kind] ?? 0) + 1;
    }
  }
  const open = Object.values(current.dispatches).filter(dispatch => dispatch.state !== "closed");
  const unbound = open.filter(dispatch => dispatch.state !== "bound").length;
  const lines = [
    "### Work queue activity",
    "",
    `${Object.keys(current.works).length} Work nodes; ${added} new commits since activation; ${open.length} open dispatches (${unbound} not yet bound to a run).`,
    "",
    "<details>",
    "<summary>Show queue decisions and Claim outcomes</summary>",
    "",
    "The activation view is immutable and may be stale. Conclusion reads the shared ledger; concurrent runs may account for some changes. Staged intents are not commits.",
    "",
    ...summaryStateTable("Work", statesOf(before.works), statesOf(current.works)),
    "",
    ...summaryStateTable("Claim", statesOf(before.claims), statesOf(current.claims)),
    "",
    "| Activity since activation | Operations |",
    "| --- | ---: |",
    ...OPERATION_KINDS.map(kind => `| ${kind} | ${kinds[kind] ?? 0} |`),
    "",
  ];
  const { worker, role } = snapshot.envelope;
  if (worker) {
    const members = Array.isArray(worker.claims) ? worker.claims : [];
    const states = members.map((/** @type {WireRecord} */ member) => current.claims[String(member?.claim_id)]?.state);
    const completed = states.filter((/** @type {unknown} */ state) => state === "completed").length;
    const cancelled = states.filter((/** @type {unknown} */ state) => state === "cancelled").length;
    const dispatch = current.dispatches[String(worker.dispatch_id)];
    lines.push(`Assigned dispatch: ${completed} completed, ${cancelled} cancelled, ${members.length - completed - cancelled} open Claims; dispatch **${dispatch ? dispatch.state : "unknown"}**.`);
  } else if (role === "observer") {
    lines.push("This run is a read-only queue observer.");
  } else if (role === "worker") {
    lines.push("This worker's assignment was already settled at activation; it held no open Claim.");
  } else {
    lines.push("This run has no worker assignment.");
  }
  lines.push("", "</details>", "", "", "");
  return lines.join("\n");
}

/** Appends markdown to the step summary. @param {any} runtime @param {string} markdown */
async function writeSummary(runtime, markdown) {
  await runtime.core.summary.addRaw(markdown).write();
}

/** @type {WeakMap<object, number>} */
const updateCounts = new WeakMap();

/**
 * Appends the summary of one committed queue update: a heading before the
 * first, at most eight entries, then a capping note. Failures only warn.
 * @param {any} runtime @param {Projection} state @param {WireRecord} commit @param {string} sha @param {string} branch
 */
async function writeUpdateSummary(runtime, state, commit, sha, branch) {
  const count = updateCounts.get(runtime) ?? 0;
  if (count > MAX_UPDATES) {
    return;
  }
  updateCounts.set(runtime, count + 1);
  let markdown = UPDATES_CAPPED;
  if (count < MAX_UPDATES) {
    markdown = renderWorkQueue(state, commit, sha, branch, runtime.env.GITHUB_SERVER_URL ?? "");
    if (count === 0) {
      markdown = UPDATES_HEADING + markdown;
    }
  }
  try {
    await writeSummary(runtime, markdown);
  } catch {
    runtime.core.warning("Queue update committed, but its step summary could not be written. Publication and Claim accounting are unchanged.");
  }
}

/** main("summary", {snapshot}): queue activity since the activation snapshot. @param {any} runtime @param {{snapshot?: string}} options */
async function runSummaryStep(runtime, { snapshot: path = "" } = {}) {
  try {
    const snapshot = require("./work_queue_snapshot.cjs").loadActivationSnapshot(runtime.env, path);
    const { head, state } = await runtime.queue("observer").read();
    const latest = state.transactions.length === 0 ? { ...state, repository: "" } : state;
    await writeSummary(runtime, renderActivitySummary(snapshot, latest) + renderWorkQueue(latest, null, head, DEFAULT_BRANCH, runtime.env.GITHUB_SERVER_URL ?? ""));
  } catch {
    runtime.core.warning("Work queue activity is unavailable; the snapshot or the ledger could not be read.");
    await writeSummary(runtime, "### Work queue activity\n\n<details>\n<summary>Show queue activity</summary>\n\nActivity is unavailable; no queue state is inferred from an unreadable ledger.\n\n</details>\n\n\n");
    throw plainError("Failed to summarize work queue activity");
  }
}

module.exports = { reasonPhrases, checkpointRestoredKeys, renderWorkQueue, renderActivitySummary, writeUpdateSummary, runSummaryStep };
