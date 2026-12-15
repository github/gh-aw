// @ts-check
"use strict";

const { loadQueue, maxAttempts, publishRequest } = require("./work_queue_binding.cjs");
const { readWorkQueuePolicyEnv } = require("./work_queue_policy.cjs");
const { eligibleWork, fifoCompare } = require("./work_queue_scheduler.cjs");
const { dependencyStatus } = require("./work_queue_graph.cjs");
const { WORK_QUEUE_BRANCH } = require("./work_queue_store.cjs");
const { addComment, addLabels, closeIssue, createIssue, getIssue, issueResource, listLabelledOpenIssues, recentComments, repositoryId, setIssueStatus, statusNames, updateIssue, writeBoard, writerId } = require("./work_queue_issue_api.cjs");
const {
  BOARD_LABEL,
  boardContent,
  cardDigest,
  claimComment,
  commentMarker,
  duplicateComment,
  issueBody,
  issueTitle,
  markedBoardPool,
  markedWorkId,
  orphanComment,
  renderedDigest,
  terminalComment,
  workQueueFooter,
} = require("./work_queue_issue_messages.cjs");

// Work items projected per invocation; the rest wait for the next projection.
const MAX_PROJECTED_WORK = 50;
// Status category of a task card per Work state, in repositories with issue statuses.
/** @type {Record<string, string>} */
const STATUS_CATEGORY = { available: "planned", claimed: "started", completed: "completed", cancelled: "not_planned" };

/** @param {unknown} error */
function message(error) {
  return error instanceof Error ? error.message : String(error);
}

/**
 * Ended attempts per Work: its cancelled Claims in attempt order. A Claim records the attempt it was
 * reserved for; one restored from a checkpoint that predates that field is older than every Claim
 * that has it, and is ordered by Actions run IDs: the dispatcher run attempt that reserved it, an
 * unlaunched Claim before a launched one of the same dispatcher attempt, then the launched run.
 * Numbers count back from `work.attempts`, so the newest is always right.
 * @param {any} state
 * @returns {Map<string, import("./work_queue_issue_messages.cjs").EndedAttempt[]>}
 */
function endedAttempts(state) {
  /** @type {Map<string, Array<{claim: any, dispatch: any}>>} */
  const groups = new Map();
  for (const claim of state.claims.values()) {
    if (claim.state !== "cancelled") continue;
    const group = groups.get(claim.work_id) ?? [];
    group.push({ claim, dispatch: state.dispatches.get(claim.dispatch_id) });
    groups.set(claim.work_id, group);
  }
  /** @param {string} a @param {string} b */
  const compareRun = (a, b) => (BigInt(a) < BigInt(b) ? -1 : BigInt(a) > BigInt(b) ? 1 : 0);
  /** @type {Map<string, import("./work_queue_issue_messages.cjs").EndedAttempt[]>} */
  const ended = new Map();
  for (const [workId, group] of groups) {
    group.sort(
      (left, right) =>
        (left.claim.attempt ?? 0) - (right.claim.attempt ?? 0) ||
        compareRun(left.dispatch.reserved_by.run_id, right.dispatch.reserved_by.run_id) ||
        left.dispatch.reserved_by.run_attempt - right.dispatch.reserved_by.run_attempt ||
        (left.dispatch.launch ? 1 : 0) - (right.dispatch.launch ? 1 : 0) ||
        (left.dispatch.launch && right.dispatch.launch ? compareRun(left.dispatch.launch.run_id, right.dispatch.launch.run_id) : 0) ||
        (left.claim.claim_id < right.claim.claim_id ? -1 : left.claim.claim_id > right.claim.claim_id ? 1 : 0)
    );
    const attempts = state.works.get(workId).attempts;
    ended.set(
      workId,
      group.map(({ claim, dispatch }, index) => {
        const run = dispatch.run ?? (dispatch.launch ? { run_id: dispatch.launch.run_id } : undefined);
        return { number: attempts - group.length + index + 1, reason: claim.cancellation_reason, ...(claim.cancellation_message === undefined ? {} : { message: claim.cancellation_message }), ...(run ? { run } : {}) };
      })
    );
  }
  return ended;
}

/**
 * Best-effort Issue projection of the queue state. Never throws: every failure
 * becomes a warning. Each Issue mutation is followed by its own `tracker_link` commit.
 * Task Issues the projector created are kept as cards of their Work; each issue-mode pool
 * with Work gets one board Issue showing its graph and kanban. A `project` mode pool has no
 * board Issue: its cards also carry the pool label `<label>:<pool>`, so a GitHub Project can
 * add them and follow their issue statuses.
 * @param {{githubClient: any, context: any, core?: any, policy: import("./work_queue_policy.cjs").PolicyEnv | null | undefined, state?: any, branch?: string}} options
 * @returns {Promise<{created: number, commented: number, closed: number, updated: number, warnings: string[]}>}
 */
async function projectIssues({ githubClient, context, core: coreApi = undefined, policy, state = undefined, branch = undefined }) {
  /** @type {string[]} */
  const warnings = [];
  const result = { created: 0, commented: 0, closed: 0, updated: 0, warnings };
  /** @param {string} text */
  const warn = text => {
    result.warnings.push(text);
    coreApi?.warning(text);
  };
  if (!policy?.issues) return result;
  const config = policy.issues;
  try {
    const repo = { owner: context.repo.owner, repo: context.repo.repo };
    const repository = `${repo.owner}/${repo.repo}`;
    const ledgerBranch = branch ?? WORK_QUEUE_BRANCH;
    const workflowName = process.env.GH_AW_WORKFLOW_NAME || context.workflow || process.env.GITHUB_WORKFLOW || "Work queue";
    const queue = { githubClient, context, role: "projector", core: coreApi, ...(branch === undefined ? {} : { branch }) };
    let current = state ?? (await loadQueue({ ...queue, policy })).state;

    /** Publish one `tracker_link` operation; later views render from the published state. @param {any} operation @param {(state: any) => boolean} absent */
    const link = async (operation, absent) => {
      const published = await publishRequest({ ...queue, kind: "tracker_link", parameters: { operations: [operation] }, operationsFor: latest => (absent(latest) ? [operation] : []) });
      current = published.state;
      return published;
    };

    // Markers are editable text anyone can copy: only Issues and comments authored by the
    // token's own principal are reused. It is resolved once, and only for a marked candidate;
    // if it cannot be verified nothing is reused (a lost write may repeat, never be suppressed).
    /** @type {Promise<string | null> | undefined} */
    let self;
    /** @param {unknown} author */
    const byProjector = async author => {
      self ??= writerId(githubClient).catch(error => {
        warn(`Work queue projector identity is unverified; marked Issues and comments are not reused: ${message(error)}`);
        return null;
      });
      const id = await self;
      return id !== null && author != null && String(author) === id;
    };

    /** @type {string | undefined} */
    let repoId;
    const localRepoId = async () => (repoId ??= await repositoryId(githubClient, repo));

    /** Status names by category, read once per run; null when the lookup failed. @type {Promise<Map<string, string> | null> | undefined} */
    let names;
    /**
     * Move a card to the status category of its Work. An Issue without a status (issue statuses
     * are unavailable) is left alone, and so is any status of the right category.
     * @param {any} issue @param {any} work @returns {Promise<boolean>} whether the status was written
     */
    const syncStatus = async (issue, work) => {
      const category = STATUS_CATEGORY[work.state];
      if (!issue.status || issue.status.category === category) return false;
      names ??= statusNames(githubClient, repo).catch(error => {
        warn(`Work queue Issue statuses could not be read: ${message(error)}`);
        return null;
      });
      const name = (await names)?.get(category);
      if (!name) return false;
      await setIssueStatus(githubClient, repo, issue.number, name);
      return true;
    };

    /** @param {string} pool */
    const projectPool = pool => policy.pools[pool]?.mode === "project";
    /** @param {string} pool */
    const poolLabel = pool => `${config.label}:${pool}`;
    /** Whether a card of a project-mode pool lacks its pool label. @param {any} issue @param {string} pool */
    const lacksPoolLabel = (issue, pool) => projectPool(pool) && !(issue.labels ?? []).some((/** @type {any} */ item) => (typeof item === "string" ? item : item?.name) === poolLabel(pool));
    /** @param {any} issue @param {any} work */
    const labelCard = async (issue, work) => {
      if (lacksPoolLabel(issue, work.pool)) await addLabels(githubClient, repo, issue.number, [poolLabel(work.pool)]);
    };

    /**
     * Comment once per marker (checked on the projector's most recent comments) on the exact
     * Issue `resourceId`; returns the comment and the Issue.
     * @param {{number: number, resourceId: string}} target @param {string} marker @param {import("./report_ast.cjs").ReportBlock[]} body
     */
    const commentOnce = async ({ number, resourceId }, marker, body) => {
      const issue = await getIssue(githubClient, repo, number);
      if (String(issue.id) !== resourceId) throw new Error(`Issue #${number} is not Issue ${resourceId}`);
      for (const comment of await recentComments(githubClient, repo, number, issue.comments)) {
        if (comment.body.includes(marker) && (await byProjector(comment.author))) return { comment, issue };
      }
      const comment = await addComment(githubClient, repo, number, [...body, ...workQueueFooter(context)], workflowName);
      result.commented++;
      return { comment, issue };
    };
    /** @param {any} issue @param {any} work */
    const closeDuplicate = async (issue, work) => {
      await commentOnce({ number: issue.number, resourceId: String(issue.id) }, commentMarker(work.work_id, "duplicate"), duplicateComment(work.work_id, work.tracker.number));
      await closeIssue(githubClient, repo, issue.number, "not_planned");
      result.closed++;
    };

    let labelled = /** @type {any[]} */ [];
    try {
      labelled = await listLabelledOpenIssues(githubClient, repo, config.label);
    } catch (error) {
      warn(`Work queue Issue listing failed: ${message(error)}`);
    }
    // Lost-link recovery and the orphan sweep consider only Issues the projector created.
    /** @type {Map<string, any>} */
    const marked = new Map();
    /** @type {Array<[string, any]>} */
    const markedIssues = [];
    for (const issue of labelled) {
      const workId = markedWorkId(issue.body);
      if (workId && (await byProjector(issue.user?.id))) {
        if (!marked.has(workId)) marked.set(workId, issue);
        markedIssues.push([workId, issue]);
      }
    }

    // Cards and boards are rewritten in place, so only Issues the projector (or the Actions
    // bot whose token it may run with) authored qualify; a user-supplied tracking Issue never does.
    /** @param {any} issue */
    const automated = async issue => issue.user?.type === "Bot" || (await byProjector(issue.user?.id));
    /** @type {Map<string, any>} */
    const cards = new Map();
    for (const issue of labelled) {
      const workId = markedWorkId(issue.body);
      if (workId && !cards.has(workId) && current.works.get(workId)?.tracker?.resource_id === String(issue.id) && (await automated(issue))) cards.set(workId, issue);
    }

    const configured = Object.keys(policy.pools).sort();
    /** @type {Map<string, any>} pool -> its board Issue */
    const boards = new Map();
    try {
      const candidates = new Map(labelled.map(issue => [issue.number, issue]));
      for (const issue of await listLabelledOpenIssues(githubClient, repo, BOARD_LABEL)) candidates.set(issue.number, issue);
      for (const issue of [...candidates.values()].sort((a, b) => a.number - b.number)) {
        const pool = markedBoardPool(issue.body);
        if (!pool || !(await automated(issue))) continue;
        // Duplicates are closed, and so is the board of a pool in project mode: its GitHub Project is the board.
        if (!boards.has(pool) && !projectPool(pool)) {
          boards.set(pool, issue);
          continue;
        }
        try {
          await closeIssue(githubClient, repo, issue.number);
          result.closed++;
        } catch (error) {
          warn(`Work queue board Issue #${issue.number} could not be closed: ${message(error)}`);
        }
      }
    } catch (error) {
      warn(`Work queue board listing failed: ${message(error)}`);
    }
    /** @param {string} pool @param {number | undefined} number */
    const publishBoard = async (pool, number) => {
      const content = boardContent(current, pool, config, repository, ledgerBranch);
      const board = boards.get(pool);
      if (board && renderedDigest(board.body) === content.digest && board.title === content.title) return;
      const data = await writeBoard(githubClient, repo, { number, title: content.title, view: content.view, tail: [...content.tail, ...workQueueFooter(context)], labels: [config.label, BOARD_LABEL], workflowName });
      boards.set(pool, data);
      if (number === undefined) result.created++;
      else result.updated++;
    };
    for (const pool of configured) {
      if (boards.has(pool) || projectPool(pool) || ![...current.works.values()].some(work => work.pool === pool)) continue;
      try {
        await publishBoard(pool, undefined);
      } catch (error) {
        warn(`Work queue board for pool ${pool} could not be created: ${message(error)}`);
      }
    }

    // Card positions (dispatch order) are recomputed whenever a publication replaced the projection.
    /** @type {any} */
    let indexed;
    /** @type {Map<string, number>} */
    let positions = new Map();
    /** @type {Map<string, import("./work_queue_issue_messages.cjs").EndedAttempt[]>} */
    let ended = new Map();
    /** Local Issue number of a Work's tracker. @param {any} item */
    const localIssue = item => (item?.tracker?.kind === "issue" && item.tracker.repository === repository ? String(item.tracker.number) : undefined);
    /** @param {any} work @returns {import("./work_queue_issue_messages.cjs").CardView} */
    const viewOf = work => {
      if (indexed !== current) {
        indexed = current;
        positions = new Map();
        for (const pool of new Set([...current.works.values()].map(item => item.pool))) eligibleWork(current, pool).forEach((item, index) => positions.set(item.work_id, index + 1));
        ended = endedAttempts(current);
      }
      const claim = work.state === "claimed" ? current.claims.get(work.claim_id) : undefined;
      const dispatch = claim?.state === "open" ? current.dispatches.get(claim.dispatch_id) : undefined;
      const status = work.state === "available" ? dependencyStatus(current, work) : undefined;
      const continuation = "continuation:";
      return {
        repository,
        branch: ledgerBranch,
        board: boards.get(work.pool)?.number,
        ...(projectPool(work.pool) ? { poolLabel: poolLabel(work.pool) } : {}),
        position: positions.get(work.work_id),
        maxAttempts: maxAttempts(policy, work.pool),
        blocker:
          status && !status.ready
            ? { reason: status.reason, ...(status.work_id === undefined ? { resource: status.resource, condition: status.condition } : { work_id: status.work_id, issue: localIssue(current.works.get(status.work_id)) }) }
            : undefined,
        parentIssue: work.node_key.startsWith(continuation) ? localIssue(current.works.get(work.node_key.slice(continuation.length))) : undefined,
        run: dispatch?.state === "bound" ? dispatch.run : undefined,
        creator: current.workCreators.get(work.work_id),
        attempts: ended.get(work.work_id),
      };
    };
    /** @param {any} work @param {import("./work_queue_issue_messages.cjs").CardView} view */
    const cardBody = (work, view) => [...issueBody(work, view, config), ...workQueueFooter(context)];
    /** Work whose card this run already wrote. @type {Set<string>} */
    const written = new Set();

    /** @param {any} work @returns {(() => Promise<void>) | undefined} */
    const projection = work => {
      if (!work.tracker) {
        if (work.state !== "available" && work.state !== "claimed") return undefined;
        return async () => {
          const id = await localRepoId();
          let issue = marked.get(work.work_id);
          if (!issue) {
            const view = viewOf(work);
            issue = await createIssue(githubClient, repo, { title: issueTitle(work, config), body: cardBody(work, view), labels: projectPool(work.pool) ? [config.label, poolLabel(work.pool)] : [config.label], workflowName });
            result.created++;
            written.add(work.work_id);
          }
          const resource = issueResource(issue, repository, id);
          await link({ kind: "TrackerLink", work_id: work.work_id, tracker: resource }, latest => !latest.works.get(work.work_id)?.tracker);
          const linked = current.works.get(work.work_id);
          if (linked?.tracker && linked.tracker.resource_id !== String(issue.id)) {
            await closeDuplicate(issue, linked);
            return;
          }
          await syncStatus(issue, work);
          await labelCard(issue, work);
        };
      }
      const target = { number: Number(work.tracker.number), resourceId: work.tracker.resource_id };
      if (work.state === "claimed") {
        const claim = current.claims.get(work.claim_id);
        const dispatch = claim && current.dispatches.get(claim.dispatch_id);
        if (claim?.state !== "open" || claim.tracker_update !== undefined || dispatch?.state !== "bound") return undefined;
        return async () => {
          const { comment } = await commentOnce(target, commentMarker(work.work_id, `claim-${claim.claim_id}`), claimComment(work, claim, dispatch, repository, maxAttempts(policy, work.pool)));
          await link({ kind: "TrackerUpdate", work_id: work.work_id, update_id: String(comment.id), claim_id: claim.claim_id }, latest => latest.claims.get(claim.claim_id)?.tracker_update === undefined);
        };
      }
      if ((work.state === "completed" || work.state === "cancelled") && work.tracker_update === undefined) {
        return async () => {
          const { comment, issue } = await commentOnce(target, commentMarker(work.work_id, work.state), terminalComment(work));
          // The final card: an Issue the projector created for this Work is rewritten and closed together.
          const card = markedWorkId(issue.body) === work.work_id && (await automated(issue));
          const reason = work.state === "completed" ? "completed" : "not_planned";
          /** @type {any} */
          let closed;
          if (card) {
            const view = viewOf(work);
            closed = await updateIssue(githubClient, repo, target.number, { title: issueTitle(work, config), body: cardBody(work, view), state: "closed", stateReason: reason, workflowName });
            written.add(work.work_id);
          } else if (issue.state === "open") await closeIssue(githubClient, repo, target.number, reason);
          if (issue.state === "open") result.closed++;
          await link({ kind: "TrackerUpdate", work_id: work.work_id, update_id: String(comment.id) }, latest => latest.works.get(work.work_id)?.tracker_update === undefined);
          if (card) {
            await syncStatus(closed, work);
            await labelCard(closed, work);
          }
        };
      }
      return undefined;
    };

    const pools = new Set(configured);
    // Work linked to a project item (by an earlier project-mode runtime) has no Issue to project.
    /** @param {any} work */
    const issueTracked = work => !work.tracker || work.tracker.kind === "issue";
    const works = [...current.works.values()].filter(work => pools.has(work.pool) && issueTracked(work)).sort(fifoCompare);
    /** @type {Array<{work: any, run: () => Promise<void>}>} */
    const tasks = [];
    for (const work of works) {
      const run = projection(work);
      if (!run) continue;
      // The REST calls address this repository by Issue number, so a tracking Issue of another
      // repository is skipped (without spending the per-run budget), never resolved locally.
      if (work.tracker && work.tracker.repository_id !== (await localRepoId())) {
        coreApi?.info(`Work ${work.work_id}: tracking Issue ${work.tracker.repository}#${work.tracker.number} is in another repository and is not projected`);
        continue;
      }
      tasks.push({ work, run });
    }
    for (const task of tasks.slice(0, MAX_PROJECTED_WORK)) {
      try {
        await task.run();
      } catch (error) {
        warn(`Work queue Issue projection failed for Work ${task.work.work_id}: ${message(error)}`);
      }
    }

    // Card refresh spends what the lifecycle tasks left of the per-run budget, oldest first.
    let budget = MAX_PROJECTED_WORK - Math.min(tasks.length, MAX_PROJECTED_WORK);
    for (const work of [...current.works.values()].filter(work => pools.has(work.pool)).sort(fifoCompare)) {
      if (budget <= 0) break;
      const issue = cards.get(work.work_id);
      if (!issue || written.has(work.work_id) || (work.state !== "available" && work.state !== "claimed")) continue;
      const view = viewOf(work);
      const title = issueTitle(work, config);
      const stale = renderedDigest(issue.body) !== cardDigest(work, view, title) || issue.title !== title;
      const moved = Boolean(issue.status) && issue.status.category !== STATUS_CATEGORY[work.state];
      const unlabelled = lacksPoolLabel(issue, work.pool);
      if (!stale && !moved && !unlabelled) continue;
      budget--;
      try {
        let changed = stale;
        if (stale) await updateIssue(githubClient, repo, issue.number, { title, body: cardBody(work, view), workflowName });
        if (moved && (await syncStatus(issue, work))) changed = true;
        if (unlabelled) {
          await labelCard(issue, work);
          changed = true;
        }
        if (changed) result.updated++;
      } catch (error) {
        warn(`Work queue card #${issue.number} could not be refreshed: ${message(error)}`);
      }
    }

    // Boards render the latest projection, after every link this run published.
    for (const [pool, board] of [...boards].sort(([a], [b]) => (a < b ? -1 : a > b ? 1 : 0))) {
      try {
        await publishBoard(pool, board.number);
      } catch (error) {
        warn(`Work queue board #${board.number} could not be updated: ${message(error)}`);
      }
    }

    // Sweep the projector's orphaned, terminal unlinked, and duplicate marked Issues.
    for (const [workId, issue] of markedIssues) {
      const work = current.works.get(workId);
      if (!work) {
        try {
          await commentOnce({ number: issue.number, resourceId: String(issue.id) }, commentMarker(workId, "orphaned"), orphanComment(workId));
          await closeIssue(githubClient, repo, issue.number, "not_planned");
          result.closed++;
        } catch (error) {
          warn(`Work queue orphaned Issue #${issue.number} could not be closed: ${message(error)}`);
        }
      } else if (!work.tracker && (work.state === "completed" || work.state === "cancelled")) {
        try {
          await commentOnce({ number: issue.number, resourceId: String(issue.id) }, commentMarker(workId, work.state), terminalComment(work));
          await closeIssue(githubClient, repo, issue.number, work.state === "completed" ? "completed" : "not_planned");
          result.closed++;
        } catch (error) {
          warn(`Work queue terminal Issue #${issue.number} could not be closed: ${message(error)}`);
        }
      } else if (work.tracker?.kind === "issue" && work.tracker.resource_id !== String(issue.id)) {
        try {
          await closeDuplicate(issue, work);
        } catch (error) {
          warn(`Work queue duplicate Issue #${issue.number} could not be closed: ${message(error)}`);
        }
      }
    }
  } catch (error) {
    warn(`Work queue Issue projection failed: ${message(error)}`);
  }
  return result;
}

/** Step entry point: project with the compiled policy env. */
async function main(options = {}) {
  const coreApi = options.core || global.core;
  let policy;
  try {
    policy = readWorkQueuePolicyEnv();
  } catch (error) {
    coreApi?.warning(`Work queue Issue projection skipped: ${message(error)}`);
    return { created: 0, commented: 0, closed: 0, warnings: [message(error)] };
  }
  return projectIssues({ githubClient: options.githubClient || global.github, context: options.context || global.context, core: coreApi, policy });
}

module.exports = { MAX_PROJECTED_WORK, main, projectIssues };
