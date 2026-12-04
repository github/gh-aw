// @ts-check
"use strict";

const { loadQueue, publishRequest } = require("./work_queue_binding.cjs");
const { readWorkQueuePolicyEnv } = require("./work_queue_policy.cjs");
const { OPERATIONS_PER_COMMIT } = require("./work_queue_limits.cjs");
const { fifoCompare } = require("./work_queue_scheduler.cjs");
const { expectedGitHubHost } = require("./work_queue_host.cjs");
const { repositoryId } = require("./work_queue_issue_api.cjs");
const { projectCardBody, projectCardTitle, workQueueFooter } = require("./work_queue_issue_messages.cjs");
const { addCard, createBoard, deleteCard, ensureColumns, findBoard, lookupItems, repositoryNodes, setCardBody, setStatus } = require("./work_queue_project_api.cjs");
const { renderSizedReport } = require("./report_size.cjs");
const { MAX_COMMENT_LENGTH } = require("./comment_limit_helpers.cjs");
const { appendReportExecutionProvenance } = require("./execution_provenance.cjs");

// Card mutations (transitions plus new cards) per pool and invocation; the rest wait.
const MAX_PROJECTED_CARDS = 50;
// Pending cards checked for removal per pool and invocation.
const MAX_REMOVAL_CHECKS = 500;
// TrackerUpdate value when the card is gone, archived, or not on the pool's board.
const UNTRACKED = "untracked";

/** @param {unknown} error */
function message(error) {
  return error instanceof Error ? error.message : String(error);
}

/** Title of a pool's board. @param {string} pool */
function projectTitle(pool) {
  return `Work queue: ${pool}`.slice(0, 256);
}

/** @param {any} work */
function cardTracked(work) {
  return work.tracker?.kind === "project_item";
}

/** @param {any} work */
function terminal(work) {
  return work.state === "completed" || work.state === "cancelled";
}

/**
 * The transition a card-tracked Work still owes, or undefined.
 * @param {any} state @param {any} work
 * @returns {{column: "running" | "done" | "cancelled", claim?: any, dispatch?: any} | undefined}
 */
function pendingTransition(state, work) {
  if (!cardTracked(work)) return undefined;
  if (work.state === "claimed") {
    const claim = state.claims.get(work.claim_id);
    const dispatch = claim && state.dispatches.get(claim.dispatch_id);
    // A reserved Dispatch has no launched run to show yet.
    if (claim?.state !== "open" || claim.tracker_update !== undefined || !dispatch || dispatch.state === "reserved") return undefined;
    return { column: "running", claim, dispatch };
  }
  if (terminal(work) && work.tracker_update === undefined) return { column: work.state === "completed" ? "done" : "cancelled" };
  return undefined;
}

/**
 * Best-effort projection of project-mode pools onto their GitHub Projects boards. Never
 * throws: every failure is a warning. `transitionsOnly` moves existing cards (Running, Done,
 * Cancelled) and never creates boards or cards or cancels Work.
 * @param {{githubClient: any, projectClient?: any, context: any, core?: any, policy: import("./work_queue_policy.cjs").PolicyEnv | null | undefined, pools?: string[], transitionsOnly?: boolean, branch?: string}} options
 * @returns {Promise<{created: number, moved: number, cancelled: number, warnings: string[]}>}
 */
async function projectCards({ githubClient, projectClient = undefined, context, core: coreApi = undefined, policy, pools = undefined, transitionsOnly = false, branch = undefined }) {
  /** @type {string[]} */
  const warnings = [];
  /** @type {string[]} */
  const synced = [];
  const result = { created: 0, moved: 0, cancelled: 0, warnings };
  /** @param {string} text */
  const warn = text => {
    warnings.push(text);
    coreApi?.warning(text);
  };
  try {
    const repo = { owner: context.repo.owner, repo: context.repo.repo };
    const repository = `${repo.owner}/${repo.repo}`;
    const workflowName = process.env.GH_AW_WORKFLOW_NAME || context.workflow || process.env.GITHUB_WORKFLOW || "Work queue";
    const queue = { githubClient, context, core: coreApi, ...(branch === undefined ? {} : { branch }) };
    const current = (await loadQueue({ ...queue, role: "projector", ...(policy ? { policy } : {}) })).state;

    /** @type {Map<string, any[]>} */
    const byPool = new Map();
    for (const work of [...current.works.values()].sort(fifoCompare)) {
      const group = byPool.get(work.pool);
      if (group) group.push(work);
      else byPool.set(work.pool, [work]);
    }
    const selected = transitionsOnly ? [...byPool].filter(([, works]) => works.some(work => pendingTransition(current, work))).map(([pool]) => pool) : (pools ?? []).filter(pool => policy?.pools?.[pool]?.mode === "project");
    if (!selected.length) return result;

    if (!projectClient) {
      const token = process.env.GH_AW_PROJECT_GITHUB_TOKEN;
      if (!token) {
        warn("Work queue project projection skipped: GH_AW_PROJECT_GITHUB_TOKEN is not set");
        return result;
      }
      projectClient = global.getOctokit(token);
    }

    /** @type {string | undefined} */
    let repoId;
    const localRepoId = async () => (repoId ??= await repositoryId(githubClient, repo));
    /** @param {any} operation @param {(state: any) => boolean} absent */
    const link = (operation, absent) => publishRequest({ ...queue, role: "projector", kind: "tracker_link", parameters: { operations: [operation] }, operationsFor: latest => (absent(latest) ? [operation] : []) });
    /** @param {import("./report_ast.cjs").ReportBlock[]} blocks */
    const render = blocks => renderSizedReport(appendReportExecutionProvenance({ type: "report", title: "Work queue status", children: [...blocks, ...workQueueFooter(context)] }, workflowName, ""), MAX_COMMENT_LENGTH).body;

    for (const pool of selected) {
      const works = byPool.get(pool) ?? [];
      /** @type {import("./work_queue_project_api.cjs").Board | null} */
      let board;
      try {
        board = await findBoard(projectClient, repo, projectTitle(pool));
        if (!board && !transitionsOnly) {
          const nodes = await repositoryNodes(githubClient, repo);
          const created = await createBoard(projectClient, { ...nodes, title: projectTitle(pool) });
          if (created.warning) warn(created.warning);
          board = created.board;
        }
        if (board && !transitionsOnly) board = await ensureColumns(projectClient, board);
      } catch (error) {
        warn(`Work queue project board for pool ${pool} is unavailable: ${message(error)}`);
        continue;
      }
      if (!board) {
        warn(`Work queue project board "${projectTitle(pool)}" was not found; its cards are moved by the pool's dispatcher`);
        continue;
      }
      const { pending, running, done, cancelled } = board.columns;
      if (!board.canUpdate || !board.fieldId || !pending || !running || !done || !cancelled) {
        warn(`Work queue project #${board.number} for pool ${pool} is not writable or lacks its Status columns; skipped`);
        continue;
      }
      const target = board;
      synced.push(`#${target.number} ${pool}`);
      const options = { running, done, cancelled };
      /** @param {any} work */
      const onBoard = work => cardTracked(work) && work.tracker.number === String(target.number);

      const transitions = works
        .flatMap(work => {
          const transition = pendingTransition(current, work);
          return transition ? [{ work, transition }] : [];
        })
        .slice(0, MAX_PROJECTED_CARDS);
      const removable = transitionsOnly ? [] : works.filter(work => work.state === "available" && onBoard(work)).slice(0, MAX_REMOVAL_CHECKS);
      /** @type {Map<string, import("./work_queue_project_api.cjs").BoardItem | null>} */
      let items;
      try {
        items = await lookupItems(projectClient, [...new Set([...removable, ...transitions.map(entry => entry.work).filter(onBoard)].map(work => work.tracker.resource_id))]);
      } catch (error) {
        warn(`Work queue project #${board.number} items could not be read: ${message(error)}`);
        continue;
      }
      /** @param {any} work */
      const usable = work => {
        const item = onBoard(work) ? items.get(work.tracker.resource_id) : undefined;
        return item && !item.isArchived && item.projectId === target.id ? item : undefined;
      };

      // Removal: a deleted card of available Work cancels it (archived or foreign cards never do).
      const removed = removable.filter(work => items.get(work.tracker.resource_id) === null).map(work => work.work_id);
      for (let start = 0; start < removed.length; start += OPERATIONS_PER_COMMIT) {
        const ids = removed.slice(start, start + OPERATIONS_PER_COMMIT);
        try {
          const published = await publishRequest({
            ...queue,
            role: "producer",
            kind: "cancel_work",
            parameters: { work_ids: ids, reason: "tracker_closed" },
            operationsFor: latest => ids.filter(id => latest.works.get(id)?.state === "available").map(work_id => ({ kind: "WorkCancellation", work_id, reason: "tracker_closed" })),
          });
          if (published.committed) result.cancelled += published.commit?.operations.length ?? 0;
        } catch (error) {
          warn(`Work queue project projection could not cancel Work whose card was removed: ${message(error)}`);
        }
      }

      // Running and terminal moves; each records the option it reached, or "untracked".
      for (const { work, transition } of transitions) {
        const { column, claim, dispatch } = transition;
        try {
          const item = usable(work);
          const optionId = options[column];
          if (item) {
            await setStatus(projectClient, target, item.id, optionId);
            const run = dispatch ? (dispatch.state === "bound" && dispatch.run ? dispatch.run : dispatch.launch) : undefined;
            if (item.draftId) await setCardBody(projectClient, item.draftId, render(projectCardBody(work, repository, run ? { run } : {})));
            result.moved++;
          }
          const update = item ? optionId : UNTRACKED;
          if (claim) await link({ kind: "TrackerUpdate", work_id: work.work_id, update_id: update, claim_id: claim.claim_id }, latest => latest.claims.get(claim.claim_id)?.tracker_update === undefined);
          else await link({ kind: "TrackerUpdate", work_id: work.work_id, update_id: update }, latest => latest.works.get(work.work_id)?.tracker_update === undefined);
        } catch (error) {
          warn(`Work queue project projection failed for Work ${work.work_id}: ${message(error)}`);
        }
      }
      if (transitionsOnly) continue;

      // New cards for pending Work without a tracker.
      const untracked = works.filter(work => (work.state === "available" || work.state === "claimed") && !work.tracker).slice(0, Math.max(0, MAX_PROJECTED_CARDS - transitions.length));
      for (const work of untracked) {
        try {
          const item = await addCard(projectClient, target, { title: projectCardTitle(work), body: render(projectCardBody(work, repository)) });
          result.created++;
          await setStatus(projectClient, target, item.id, pending);
          const tracker = { kind: "project_item", host: expectedGitHubHost(), repository, repository_id: await localRepoId(), resource_id: item.id, number: String(target.number) };
          const published = await link({ kind: "TrackerLink", work_id: work.work_id, tracker }, latest => !latest.works.get(work.work_id)?.tracker);
          // Another writer linked this Work first: the new card is a duplicate.
          if (published.state.works.get(work.work_id)?.tracker?.resource_id !== item.id) await deleteCard(projectClient, target, item.id);
        } catch (error) {
          warn(`Work queue project projection failed for Work ${work.work_id}: ${message(error)}`);
        }
      }
    }
    if (synced.length) coreApi?.info?.(`Work queue project boards ${synced.join(", ")}: ${result.created} created, ${result.moved} moved, ${result.cancelled} cancelled`);
  } catch (error) {
    warn(`Work queue project projection failed: ${message(error)}`);
  }
  return result;
}

/** Step entry point: project with the compiled policy env. */
async function main(options = {}) {
  const coreApi = options.core || global.core;
  /** @type {import("./work_queue_policy.cjs").PolicyEnv | null} */
  let policy;
  try {
    policy = readWorkQueuePolicyEnv();
  } catch (error) {
    coreApi?.warning(`Work queue project projection skipped: ${message(error)}`);
    return { created: 0, moved: 0, cancelled: 0, warnings: [] };
  }
  const pools = Object.keys(policy?.pools ?? {});
  return projectCards({ githubClient: options.githubClient || global.github, context: options.context || global.context, core: coreApi, policy, pools });
}

module.exports = { MAX_PROJECTED_CARDS, MAX_REMOVAL_CHECKS, UNTRACKED, main, projectCards, projectTitle };
