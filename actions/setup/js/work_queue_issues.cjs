// @ts-check
"use strict";

// Issue projection and trusted Issue events (ports issues.go, issue_api.go and
// issue_events.go). Work becomes task Issues ("cards") with lifecycle
// comments, each issue-mode pool gets a board Issue, and every Issue mutation
// is recorded by its own tracker_link commit. A closed tracking Issue cancels
// its Work; a writer's comment steers it.

const { plainError, queueError, MAX_SAFE_INTEGER } = require("./work_queue_codec.cjs");
const { scalarText, memberInt, memberString, plainObject } = require("./work_queue_validate.cjs");
const { DEFAULT_BRANCH, LIMITS: PROTOCOL_LIMITS } = require("./work_queue_schema.cjs");
const { ENUMS, LIMITS } = require("./work_queue_runtime_schema.cjs");
const { attemptsOf, rest, graphql, httpStatus } = require("./work_queue_runtime.cjs");
const { maxAttemptsFor } = require("./work_queue_plan.cjs");
const { eligibleWork, fifoCompare } = require("./work_queue_selection.cjs");
const { dependencyStatus, pendingWork, validateSteerMessage } = require("./work_queue_graph.cjs");
const { resolveRepositoryRole, matchRepositoryRole } = require("./check_permissions_utils.cjs");
const messages = require("./work_queue_issue_messages.cjs");

/**
 * @typedef {Record<string, any>} Wire
 * @typedef {import("./work_queue_runtime.cjs").Policy} Policy
 * @typedef {import("./work_queue_issue_messages.cjs").EndedAttempt} EndedAttempt
 * @typedef {{created: number, commented: number, closed: number, updated: number, warnings: string[]}} IssueProjection
 * @typedef {{id: string, body: string, author: string}} IssueComment
 * @typedef {ReturnType<typeof issueAPI>} IssueAPI
 * @typedef {{status: string, committed: boolean}} EventResult
 */

/** The planning-status category of each Work state. @type {Readonly<Record<string, string>>} */
const STATUS_CATEGORY = Object.freeze({ available: "planned", claimed: "started", completed: "completed", cancelled: "not_planned" });
const CLOSED_REASON = "tracker_closed";

/** A failure as JavaScript reports it: an API error is the Octokit message of its response. @param {any} error @returns {string} */
function issueErrorMessage(error) {
  if (httpStatus(error) !== undefined && error.cause instanceof Error) return error.cause.message;
  return error instanceof Error ? error.message : String(error);
}

// The REST Issue as the projector reads it.
/** @param {Wire} issue */
const issueId = issue => scalarText(issue.id);
/** @param {Wire} issue */
const issueBody = issue => (typeof issue.body === "string" ? issue.body : "");
/** @param {Wire} issue */
const authorId = issue => (plainObject(issue.user) ? scalarText(issue.user.id) : "");
/** @param {unknown} pullRequest */
const isPull = pullRequest => pullRequest !== undefined && pullRequest !== null && pullRequest !== false;
/** @param {Wire} issue */
const hasStatus = issue => plainObject(issue.status);
/** @param {Wire} issue */
const statusCategory = issue => (hasStatus(issue) && typeof issue.status.category === "string" ? issue.status.category : "");
/** @param {Wire} issue @returns {string[]} */
const labelNames = issue => (Array.isArray(issue.labels) ? issue.labels.map(label => (typeof label === "string" ? label : typeof label?.name === "string" ? label.name : "")) : []);

/** The Issue calls of one repository. @param {any} client @param {string} owner @param {string} repo */
function issueAPI(client, owner, repo) {
  const base = `/repos/${encodeURIComponent(owner)}/${encodeURIComponent(repo)}`;
  /** @param {number} number @param {Record<string, unknown>} fields @param {boolean} [apiVersion] @returns {Promise<Wire>} */
  const update = (number, fields, apiVersion = false) => rest(client, "PATCH", `${base}/issues/${number}`, { body: fields, apiVersion });
  /** @param {string} route @param {Record<string, number | string>} query @returns {Promise<Wire[]>} */
  const list = (route, query) => rest(client, "GET", `${base}${route}`, { query: Object.fromEntries(Object.entries(query).map(([key, value]) => [key, String(value)])) });
  return {
    /** The native repository ID. */
    repositoryID: async () => scalarText((await rest(client, "GET", base)).id),
    /** The numeric account ID of the token's principal (GraphQL viewer). */
    async writerID() {
      const data = await graphql(client, "query { viewer { databaseId } }");
      const text = String(data?.viewer?.databaseId ?? "");
      if (!/^[1-9][0-9]*$/.test(text) || Number(text) > MAX_SAFE_INTEGER) throw plainError("projector identity is unverified");
      return text;
    },
    /** @param {string} title @param {string} body @param {string[]} labels @returns {Promise<Wire>} */
    create: (title, body, labels) => rest(client, "POST", `${base}/issues`, { body: { title, labels, body } }),
    update,
    /** @param {number} number @returns {Promise<Wire>} */
    get: number => rest(client, "GET", `${base}/issues/${number}`),
    /** Closes an Issue, with state_reason when reason is set. @param {number} number @param {string} reason */
    close: (number, reason) => update(number, reason ? { state: "closed", state_reason: reason } : { state: "closed" }),
    /** @param {number} number @param {string[]} labels */
    addLabels: (number, labels) => rest(client, "POST", `${base}/issues/${number}/labels`, { body: { labels } }),
    /** The IDs of the Issues an Issue is blocked by. @param {number} number */
    blockedBy: async number => (await list(`/issues/${number}/dependencies/blocked_by`, { per_page: LIMITS.issuePageSize })).map(item => scalarText(item.id)),
    /** @param {number} number @param {string} blockerId */
    addBlockedBy: (number, blockerId) => rest(client, "POST", `${base}/issues/${number}/dependencies/blocked_by`, { body: { issue_id: Number(blockerId) } }),
    /** Posts a comment. @param {number} number @param {string} body @returns {Promise<IssueComment>} */
    comment: async (number, body) => ({ id: scalarText((await rest(client, "POST", `${base}/issues/${number}/comments`, { body: { body } })).id), body, author: "" }),
    /** The last issueRecentComments comments of an Issue with total comments. @param {number} number @param {number} total @returns {Promise<IssueComment[]>} */
    async recentComments(number, total) {
      const size = LIMITS.issueRecentComments;
      const last = Math.ceil(total / size);
      const comments = [];
      for (const page of !total ? [] : total % size !== 0 && last > 1 ? [last - 1, last] : [last]) {
        for (const item of await list(`/issues/${number}/comments`, { per_page: size, page })) {
          comments.push({ id: scalarText(item.id), body: typeof item.body === "string" ? item.body : "", author: plainObject(item.user) ? scalarText(item.user.id) : "" });
        }
      }
      return comments.slice(Math.max(0, comments.length - size));
    },
    /** Open non-PR Issues carrying label (bounded pages). @param {string} label */
    async listLabelledOpen(label) {
      const issues = [];
      for (let page = 1; page <= LIMITS.issueLabelledPages; page++) {
        const data = await list("/issues", { labels: label, state: "open", per_page: LIMITS.issuePageSize, page });
        issues.push(...data.filter(issue => !isPull(issue.pull_request)));
        if (data.length < LIMITS.issuePageSize) break;
      }
      return issues;
    },
    /** Each planning-status category's first non-Draft status name. @returns {Promise<Record<string, string>>} */
    async statusNames() {
      const statuses = await rest(client, "GET", `${base}/planning-statuses`, { apiVersion: true }).catch(error => {
        throw httpStatus(error) === 404 ? plainError("ERR_API: Native issue planning statuses are unavailable for this repository (public preview)") : error;
      });
      if (!Array.isArray(statuses)) throw plainError("ERR_API: Invalid planning-statuses response; native issue statuses are unavailable");
      /** @type {Record<string, string>} */
      const names = {};
      for (const { name, category } of statuses.filter(plainObject)) {
        if (typeof name === "string" && typeof category === "string" && name.trim().toLowerCase() !== "draft" && !Object.hasOwn(names, category)) names[category] = name;
      }
      return names;
    },
    /** @param {number} number @param {string} name */
    setStatus: (number, name) => update(number, { status: name }, true),
    /** @param {string} commentId @param {string} content */
    react: (commentId, content) => rest(client, "POST", `${base}/issues/comments/${commentId}/reactions`, { body: { content } }),
    /** A collaborator's resolved repository role. @param {string} username */
    permission: async username => resolveRepositoryRole(await rest(client, "GET", `${base}/collaborators/${encodeURIComponent(username)}/permission`)),
  };
}

/** @param {string} a @param {string} b */
const compareText = (a, b) => (a < b ? -1 : a > b ? 1 : 0);
/** @param {string} a @param {string} b */
const compareRun = (a, b) => a.length - b.length || compareText(a, b);

/** Per Work, its cancelled Claims in attempt order, numbered back from the Work's attempts. @param {any} state Projection @returns {Map<string, EndedAttempt[]>} */
function endedAttempts(state) {
  /** @type {Map<string, Array<{claim: Wire, dispatch: Wire}>>} */
  const groups = new Map();
  for (const claim of Object.values(state.claims).filter(claim => claim.state === "cancelled")) {
    groups.set(claim.work_id, [...(groups.get(claim.work_id) ?? []), { claim, dispatch: state.dispatches[claim.dispatch_id] }]);
  }
  /** @type {Map<string, EndedAttempt[]>} */
  const result = new Map();
  for (const [workId, group] of groups) {
    group.sort(
      ({ claim: lc, dispatch: ld }, { claim: rc, dispatch: rd }) =>
        (lc.attempt ?? 0) - (rc.attempt ?? 0) ||
        compareRun(ld.reserved_by.run_id, rd.reserved_by.run_id) ||
        ld.reserved_by.run_attempt - rd.reserved_by.run_attempt ||
        (ld.launch ? 1 : 0) - (rd.launch ? 1 : 0) ||
        (ld.launch && rd.launch ? compareRun(ld.launch.run_id, rd.launch.run_id) : 0) ||
        compareText(lc.claim_id, rc.claim_id)
    );
    const first = state.works[workId].attempts - group.length + 1;
    result.set(
      workId,
      group.map(({ claim, dispatch }, index) => ({
        number: first + index,
        reason: claim.cancellation_reason ?? "",
        ...(claim.cancellation_message ? { message: claim.cancellation_message } : {}),
        ...(dispatch.run ? { run: { run_id: dispatch.run.run_id, run_attempt: dispatch.run.run_attempt } } : dispatch.launch ? { run: { run_id: dispatch.launch.run_id } } : {}),
      }))
    );
  }
  return result;
}

/** The first unmet dependency of work, or undefined. @param {any} state Projection @param {Wire} work @returns {import("./work_queue_issue_messages.cjs").Blocker | undefined} */
function dependencyBlocker(state, work) {
  for (const edge of work.depends_on) {
    const { ready, reason } = dependencyStatus(state, { depends_on: [edge] });
    if (!ready) return edge.kind === "work" ? { reason, work_id: edge.work_id } : { reason, resource: edge.resource, condition: edge.condition };
  }
  return undefined;
}

/** @param {Wire} work */
const terminal = work => work.state === "completed" || work.state === "cancelled";
/** @param {Wire} work */
const closeReason = work => (work.state === "completed" ? "completed" : "not_planned");

/**
 * Projects the queue onto Issues after a publication (best effort: every
 * failure becomes a warning). state is the published projection, or null to
 * load the queue as the projector.
 * @param {any} runtime
 * @param {any} client
 * @param {Policy | null} policy
 * @param {any} state Projection or null
 * @returns {Promise<IssueProjection>}
 */
async function projectQueueIssues(runtime, client, policy, state) {
  /** @type {IssueProjection} */
  const result = { created: 0, commented: 0, closed: 0, updated: 0, warnings: [] };
  /** @param {string} text */
  const warn = text => {
    result.warnings.push(text);
    runtime.core.warning(text);
  };
  if (policy && policy.issues) {
    try {
      await new IssueProjector(runtime, client, policy, policy.issues, result, warn).run(state);
    } catch (error) {
      warn(`Work queue Issue projection failed: ${issueErrorMessage(error)}`);
    }
  }
  return result;
}

/** One projection pass. */
class IssueProjector {
  /** @param {any} runtime @param {any} client @param {Policy} policy @param {{label: string, title_prefix: string}} config @param {IssueProjection} result @param {(text: string) => void} warn */
  constructor(runtime, client, policy, config, result, warn) {
    const { owner, repo } = runtime.repository();
    this.runtime = runtime;
    this.policy = policy;
    this.config = config;
    this.result = result;
    this.warn = warn;
    this.api = issueAPI(client, owner, repo);
    this.repository = `${owner}/${repo}`;
    this.queue = runtime.queue("projector");
    this.attempts = attemptsOf(policy);
    /** @type {any} the current Projection */ this.current = null;
    // Replacements of current; positions and ended attempts are recomputed per version.
    this.version = 0;
    this.indexed = -1;
    /** @type {Map<string, number>} */ this.positions = new Map();
    /** @type {Map<string, EndedAttempt[]>} */ this.ended = new Map();
    /** @type {Promise<string | null> | undefined} */ this.self = undefined;
    /** @type {Promise<Record<string, string>> | undefined} */ this.names = undefined;
    this.repoID = "";
    /** @type {Map<string, Wire>} */ this.boards = new Map();
    /** @type {Set<string>} */ this.written = new Set();
    // Set when the dependency API is unavailable to the token; stops dependency writes for the run.
    this.blockersOff = false;
  }

  /** Publishes one tracker_link operation unless absent no longer holds. @param {Wire} operation @param {(latest: any) => boolean} absent */
  async link(operation, absent) {
    this.current = (await this.queue.queueStore.publish(this.runtime.actor("projector"), "tracker_link", { operations: [operation] }, (/** @type {any} */ latest) => (absent(latest) ? [operation] : []))).state;
    this.version++;
  }

  /** Whether author is the token's own principal; an unverifiable principal reuses nothing. @param {string} author */
  async byProjector(author) {
    this.self ??= this.api.writerID().catch(error => {
      this.warn(`Work queue projector identity is unverified; marked Issues and comments are not reused: ${issueErrorMessage(error)}`);
      return null;
    });
    const self = await this.self;
    return self !== null && author !== "" && author === self;
  }

  /** Whether an Issue may be rewritten in place: authored by a bot or by the projector. @param {Wire} issue */
  async automated(issue) {
    return issue.user?.type === "Bot" || (await this.byProjector(authorId(issue)));
  }

  async localRepoID() {
    this.repoID ||= await this.api.repositoryID();
    return this.repoID;
  }

  /** The trackers of the local task Issues of work's pending Work predecessors, or [] when the card already shows that many blockers or has no dependency summary. @param {Wire} issue @param {Wire} work @returns {Promise<Wire[]>} */
  async missingBlockers(issue, work) {
    const summary = issue.issue_dependencies_summary;
    const repoID = this.blockersOff || !plainObject(summary) ? "" : await this.localRepoID().catch(() => "");
    if (repoID === "") return [];
    const trackers = work.depends_on
      .map((/** @type {Wire} */ edge) => (edge.kind === "work" ? this.current.works[edge.work_id] : undefined))
      .filter((/** @type {Wire | undefined} */ blocker) => blocker && pendingWork(blocker.state) && blocker.tracker?.kind === "issue" && blocker.tracker.repository_id === repoID)
      .map((/** @type {Wire} */ blocker) => blocker.tracker);
    return (memberInt(summary, "blocked_by") ?? 0) >= trackers.length ? [] : trackers;
  }

  /**
   * Marks a card as blocked by those of blockers it is not yet blocked by; a
   * link is written only when GitHub's Issue of the tracker number has the tracker's ID.
   * @param {Wire} issue
   * @param {Wire[]} blockers
   * @returns {Promise<boolean>} whether it wrote
   */
  async syncBlockers(issue, blockers) {
    if (blockers.length === 0) return false;
    const linked = await this.api.blockedBy(issue.number).catch(error => this.blockersFailed(error));
    let wrote = false;
    for (const tracker of blockers) {
      const number = Number(tracker.number);
      if (linked.includes(tracker.resource_id) || !Number.isSafeInteger(number)) continue;
      const blocker = await this.api.get(number);
      if (issueId(blocker) !== tracker.resource_id || isPull(blocker.pull_request)) continue;
      await this.api.addBlockedBy(issue.number, tracker.resource_id).catch(error => this.blockersFailed(error));
      wrote = true;
    }
    return wrote;
  }

  /** @param {unknown} error @returns {never} */
  blockersFailed(error) {
    this.blockersOff ||= [403, 404, 410].includes(httpStatus(error) ?? 0);
    throw error;
  }

  /** Moves a card to the status category of its Work. @param {Wire} issue @param {Wire} work @returns {Promise<boolean>} whether it wrote */
  async syncStatus(issue, work) {
    const category = STATUS_CATEGORY[work.state];
    if (!hasStatus(issue) || statusCategory(issue) === category) return false;
    this.names ??= this.api.statusNames().catch(error => {
      this.warn(`Work queue Issue statuses could not be read: ${issueErrorMessage(error)}`);
      return {};
    });
    const name = (await this.names)[category] ?? "";
    if (name !== "") await this.api.setStatus(issue.number, name);
    return name !== "";
  }

  /** @param {string} pool */
  projectPool(pool) {
    return this.policy.pools[pool]?.mode === "project";
  }

  /** @param {string} pool */
  poolLabel(pool) {
    return `${this.config.label}:${pool}`;
  }

  /** @param {Wire} issue @param {string} pool */
  lacksPoolLabel(issue, pool) {
    return this.projectPool(pool) && !labelNames(issue).includes(this.poolLabel(pool));
  }

  /** @param {Wire} issue @param {Wire} work */
  async labelCard(issue, work) {
    if (this.lacksPoolLabel(issue, work.pool)) await this.api.addLabels(issue.number, [this.poolLabel(work.pool)]);
  }

  /**
   * Comments once per marker (among the projector's recent comments) on the exact Issue resourceId.
   * @param {number} number
   * @param {string} resourceId
   * @param {string} marker
   * @param {() => any[]} blocks
   * @returns {Promise<{comment: IssueComment, issue: Wire}>}
   */
  async commentOnce(number, resourceId, marker, blocks) {
    const issue = await this.api.get(number);
    if (issueId(issue) !== resourceId) throw plainError(`Issue #${number} is not Issue ${resourceId}`);
    for (const comment of await this.api.recentComments(number, issue.comments)) {
      if (comment.body.includes(marker) && (await this.byProjector(comment.author))) return { comment, issue };
    }
    const comment = await this.api.comment(number, messages.renderComment(blocks()));
    this.result.commented++;
    return { comment, issue };
  }

  /** Comments once and closes a marked Issue. @param {Wire} issue @param {string} marker @param {() => any[]} blocks @param {string} reason */
  async closeWithComment(issue, marker, blocks, reason) {
    await this.commentOnce(issue.number, issueId(issue), marker, blocks);
    await this.api.close(issue.number, reason);
    this.result.closed++;
  }

  /** @param {Wire} issue @param {Wire} work */
  closeDuplicate(issue, work) {
    return this.closeWithComment(issue, messages.commentMarker(work.work_id, "duplicate"), () => messages.duplicateComment(work.work_id, work.tracker.number), "not_planned");
  }

  /** @param {Wire | undefined} work @returns {string | undefined} */
  localIssue(work) {
    return work?.tracker?.kind === "issue" && work.tracker.repository === this.repository ? work.tracker.number : undefined;
  }

  /** The card view of work in the current projection. @param {Wire} work */
  viewOf(work) {
    const state = this.current;
    if (this.indexed !== this.version) {
      this.indexed = this.version;
      this.positions = new Map();
      for (const pool of new Set(Object.values(state.works).map((/** @type {Wire} */ item) => item.pool))) {
        eligibleWork(state, pool).forEach((item, index) => this.positions.set(item.work_id, index + 1));
      }
      this.ended = endedAttempts(state);
    }
    /** @type {import("./work_queue_issue_messages.cjs").CardView} */
    const view = { repository: this.repository, branch: DEFAULT_BRANCH, position: this.positions.get(work.work_id) ?? 0, maxAttempts: maxAttemptsFor(this.attempts, work.pool), attempts: this.ended.get(work.work_id) };
    view.board = this.boards.get(work.pool)?.number;
    if (this.projectPool(work.pool)) view.poolLabel = this.poolLabel(work.pool);
    if (work.state === "available") {
      view.blocker = dependencyBlocker(state, work);
      if (view.blocker?.work_id !== undefined) view.blocker.issue = this.localIssue(state.works[view.blocker.work_id]);
    }
    for (const edge of work.depends_on.filter((/** @type {Wire} */ edge) => edge.kind === "work")) {
      const parent = state.works[edge.work_id];
      (view.blockedBy ??= []).push(parent ? { work_id: edge.work_id, issue: this.localIssue(parent), state: parent.state } : { work_id: edge.work_id });
    }
    if (work.node_key.startsWith(messages.CONTINUATION_PREFIX)) {
      view.parentIssue = this.localIssue(state.works[work.node_key.slice(messages.CONTINUATION_PREFIX.length)]);
    }
    const claim = work.state === "claimed" ? state.claims[work.claim_id] : undefined;
    const dispatch = claim?.state === "open" ? state.dispatches[claim.dispatch_id] : undefined;
    if (dispatch?.state === "bound" && dispatch.run) view.run = { run_id: dispatch.run.run_id, run_attempt: dispatch.run.run_attempt };
    if (Object.hasOwn(state.work_creators, work.work_id)) view.creator = state.work_creators[work.work_id];
    return view;
  }

  /** Creates (number 0) or rewrites a card with extra fields. @param {number} number @param {Wire} work @param {Record<string, string>} [fields] */
  writeCard(number, work, fields) {
    const { title, body } = messages.renderCard(work, this.viewOf(work), this.config);
    if (number === 0) return this.api.create(title, body, this.projectPool(work.pool) ? [this.config.label, this.poolLabel(work.pool)] : [this.config.label]);
    return this.api.update(number, { title, body, ...fields });
  }

  /** Creates (number 0) or rewrites a pool's board unless it is current. @param {string} pool @param {number} number */
  async publishBoard(pool, number) {
    const content = messages.boardContent(this.current, pool, this.config, this.repository, DEFAULT_BRANCH);
    const board = this.boards.get(pool);
    if (board && messages.renderedDigest(issueBody(board)) === content.digest && board.title === content.title) return;
    const { title, body } = messages.renderBoard(content);
    this.boards.set(pool, await (number === 0 ? this.api.create(title, body, [this.config.label, messages.BOARD_LABEL]) : this.api.update(number, { title, body })));
    this.result[number === 0 ? "created" : "updated"]++;
  }

  /** The lifecycle task of work, or null when it has none. @param {Wire} work @param {Map<string, Wire>} marked @returns {(() => Promise<void>) | null} */
  projection(work, marked) {
    if (!work.tracker) return pendingWork(work.state) ? () => this.createCard(work, marked) : null;
    const number = Number(work.tracker.number) || 0;
    const resourceId = work.tracker.resource_id;
    if (work.state === "claimed") {
      const claim = this.current.claims[work.claim_id];
      const dispatch = claim?.state === "open" && !claim.tracker_update ? this.current.dispatches[claim.dispatch_id] : undefined;
      if (dispatch?.state !== "bound") return null;
      return async () => {
        const blocks = () => messages.claimComment(work, claim, dispatch, this.repository, maxAttemptsFor(this.attempts, work.pool));
        const { comment } = await this.commentOnce(number, resourceId, messages.commentMarker(work.work_id, `claim-${claim.claim_id}`), blocks);
        await this.link({ kind: "TrackerUpdate", work_id: work.work_id, update_id: comment.id, claim_id: claim.claim_id }, latest => !latest.claims[claim.claim_id]?.tracker_update);
      };
    }
    return terminal(work) && !work.tracker_update ? () => this.closeTracker(work, number, resourceId) : null;
  }

  /** Creates (or recovers) the card of untracked Work and links it. @param {Wire} work @param {Map<string, Wire>} marked */
  async createCard(work, marked) {
    const repositoryId = await this.localRepoID();
    let issue = marked.get(work.work_id);
    if (!issue) {
      issue = await this.writeCard(0, work);
      this.result.created++;
      this.written.add(work.work_id);
    }
    const tracker = { kind: "issue", host: this.runtime.host(), repository: this.repository, repository_id: repositoryId, resource_id: issueId(issue), number: String(issue.number) };
    await this.link({ kind: "TrackerLink", work_id: work.work_id, tracker }, latest => !latest.works[work.work_id]?.tracker);
    const linked = this.current.works[work.work_id];
    if (linked?.tracker && linked.tracker.resource_id !== issueId(issue)) return this.closeDuplicate(issue, linked);
    await this.syncStatus(issue, work);
    await this.labelCard(issue, work);
    await this.syncBlockers(issue, await this.missingBlockers(issue, work));
  }

  /** Comments the outcome on the tracking Issue of terminal Work and closes it. @param {Wire} work @param {number} number @param {string} resourceId */
  async closeTracker(work, number, resourceId) {
    const { comment, issue } = await this.commentOnce(number, resourceId, messages.commentMarker(work.work_id, work.state), () => messages.terminalComment(work));
    const card = messages.markedWorkId(issueBody(issue)) === work.work_id && (await this.automated(issue));
    let closed = issue;
    if (card) {
      closed = await this.writeCard(number, work, { state: "closed", state_reason: closeReason(work) });
      this.written.add(work.work_id);
    } else if (issue.state === "open") {
      await this.api.close(number, closeReason(work));
    }
    if (issue.state === "open") this.result.closed++;
    await this.link({ kind: "TrackerUpdate", work_id: work.work_id, update_id: comment.id }, latest => !latest.works[work.work_id]?.tracker_update);
    if (card) {
      await this.syncStatus(closed, work);
      await this.labelCard(closed, work);
    }
  }

  /** The Work of the configured pools in FIFO order. @param {(work: Wire) => boolean} keep @returns {Wire[]} */
  sortedWorks(keep) {
    return Object.values(this.current.works)
      .filter(work => Object.hasOwn(this.policy.pools, work.pool) && keep(work))
      .sort((a, b) => fifoCompare(a.position, b.position));
  }

  /** @param {any} state Projection or null */
  async run(state) {
    this.current = state ?? (await this.queue.read()).state;
    const labelled = await this.api.listLabelledOpen(this.config.label).catch(error => {
      this.warn(`Work queue Issue listing failed: ${issueErrorMessage(error)}`);
      return [];
    });
    // Lost-link recovery and the orphan sweep consider only Issues the projector created.
    /** @type {Map<string, Wire>} */
    const marked = new Map();
    const markedIssues = [];
    for (const issue of labelled) {
      const workId = messages.markedWorkId(issueBody(issue));
      if (workId !== "" && (await this.byProjector(authorId(issue)))) {
        if (!marked.has(workId)) marked.set(workId, issue);
        markedIssues.push({ workId, issue });
      }
    }
    /** @type {Map<string, Wire>} */
    const cards = new Map();
    for (const issue of labelled) {
      const workId = messages.markedWorkId(issueBody(issue));
      const work = workId === "" || cards.has(workId) ? undefined : this.current.works[workId];
      if (work?.tracker && work.tracker.resource_id === issueId(issue) && (await this.automated(issue))) cards.set(workId, issue);
    }

    await this.collectBoards(labelled).catch(error => this.warn(`Work queue board listing failed: ${issueErrorMessage(error)}`));
    for (const pool of Object.keys(this.policy.pools).sort()) {
      if (!this.boards.has(pool) && !this.projectPool(pool) && Object.values(this.current.works).some((/** @type {Wire} */ work) => work.pool === pool)) {
        await this.publishBoard(pool, 0).catch(error => this.warn(`Work queue board for pool ${pool} could not be created: ${issueErrorMessage(error)}`));
      }
    }

    const tasks = [];
    for (const work of this.sortedWorks(work => !work.tracker || work.tracker.kind === "issue")) {
      const task = this.projection(work, marked);
      if (task && work.tracker && work.tracker.repository_id !== (await this.localRepoID())) {
        this.runtime.core.info(`Work ${work.work_id}: tracking Issue ${work.tracker.repository}#${work.tracker.number} is in another repository and is not projected`);
      } else if (task) {
        tasks.push({ work, task });
      }
    }
    for (const { work, task } of tasks.slice(0, LIMITS.issueProjected)) {
      await task().catch(error => this.warn(`Work queue Issue projection failed for Work ${work.work_id}: ${issueErrorMessage(error)}`));
    }

    // Card refresh spends what the lifecycle tasks left of the per-run budget, oldest first.
    const budget = { left: LIMITS.issueProjected - Math.min(tasks.length, LIMITS.issueProjected) };
    for (const work of this.sortedWorks(() => true)) {
      if (budget.left <= 0) break;
      const issue = cards.get(work.work_id);
      if (issue && !this.written.has(work.work_id) && pendingWork(work.state)) {
        await this.refreshCard(issue, work, budget).catch(error => this.warn(`Work queue card #${issue.number} could not be refreshed: ${issueErrorMessage(error)}`));
      }
    }

    // Boards render the latest projection, after every link this run published.
    for (const [pool, board] of [...this.boards].sort(([a], [b]) => compareText(a, b))) {
      await this.publishBoard(pool, board.number).catch(error => this.warn(`Work queue board #${board.number} could not be updated: ${issueErrorMessage(error)}`));
    }

    // Sweep the projector's orphaned, terminal unlinked, and duplicate marked Issues.
    for (const { workId, issue } of markedIssues) {
      const work = this.current.works[workId];
      /** @param {string} kind @param {Promise<void>} closing */
      const sweep = (kind, closing) => closing.catch(error => this.warn(`Work queue ${kind} Issue #${issue.number} could not be closed: ${issueErrorMessage(error)}`));
      if (!work) {
        await sweep(
          "orphaned",
          this.closeWithComment(issue, messages.commentMarker(workId, "orphaned"), () => messages.orphanComment(workId), "not_planned")
        );
      } else if (!work.tracker && terminal(work)) {
        await sweep(
          "terminal",
          this.closeWithComment(issue, messages.commentMarker(workId, work.state), () => messages.terminalComment(work), closeReason(work))
        );
      } else if (work.tracker?.kind === "issue" && work.tracker.resource_id !== issueId(issue)) {
        await sweep("duplicate", this.closeDuplicate(issue, work));
      }
    }
  }

  /** Keeps the first automated board Issue of each issue-mode pool and closes the others. @param {Wire[]} labelled */
  async collectBoards(labelled) {
    const candidates = new Map([...labelled, ...(await this.api.listLabelledOpen(messages.BOARD_LABEL))].map(issue => [issue.number, issue]));
    for (const [, issue] of [...candidates].sort(([a], [b]) => a - b)) {
      const pool = messages.markedBoardPool(issueBody(issue));
      if (pool === "" || !(await this.automated(issue))) continue;
      if (!this.boards.has(pool) && !this.projectPool(pool)) {
        this.boards.set(pool, issue);
        continue;
      }
      try {
        await this.api.close(issue.number, "");
        this.result.closed++;
      } catch (error) {
        this.warn(`Work queue board Issue #${issue.number} could not be closed: ${issueErrorMessage(error)}`);
      }
    }
  }

  /** Rewrites a stale card, moves its status and adds its pool label. @param {Wire} issue @param {Wire} work @param {{left: number}} budget */
  async refreshCard(issue, work, budget) {
    const view = this.viewOf(work);
    const title = messages.issueTitle(work, this.config);
    const stale = messages.renderedDigest(issueBody(issue)) !== messages.cardDigest(work, view, title) || issue.title !== title;
    const moved = hasStatus(issue) && statusCategory(issue) !== STATUS_CATEGORY[work.state];
    const unlabelled = this.lacksPoolLabel(issue, work.pool);
    const blockers = await this.missingBlockers(issue, work);
    if (!stale && !moved && !unlabelled && blockers.length === 0) return;
    budget.left--;
    let changed = stale || unlabelled;
    if (stale) await this.writeCard(issue.number, work);
    if (moved) changed = (await this.syncStatus(issue, work)) || changed;
    if (unlabelled) await this.labelCard(issue, work);
    if (blockers.length > 0) changed = (await this.syncBlockers(issue, blockers)) || changed;
    if (changed) this.result.updated++;
  }
}

// Trusted Issue events: a closed tracking Issue cancels its Work, a writer's
// comment steers it, and a committed change is projected onto Issues at once.

/** The Work tracked by the native Issue id in repository. @param {any} state @param {string} repository @param {string} id @returns {Wire | undefined} */
function issueBackedWork(state, repository, id) {
  return Object.values(state.works).find(work => work.tracker?.kind === "issue" && work.tracker.resource_id === id && work.tracker.repository.toLowerCase() === repository.toLowerCase());
}

/** A payload object member, or null. @param {Wire | null} payload @param {string} key @returns {Wire | null} */
const eventObject = (payload, key) => (plainObject(payload?.[key]) ? payload?.[key] : null);

/**
 * Cancels the Work backed by a closed Issue: available Work directly, claimed
 * Work with its Dispatch released in the same commit. The live Issue is
 * re-read on every publication attempt, so a delayed or rerun close event does
 * not cancel Work whose Issue was reopened or replaced.
 * @param {any} runtime
 * @param {any} client
 * @param {Wire} payload
 * @returns {Promise<EventResult>}
 */
async function cancelClosedIssue(runtime, client, payload) {
  const issue = eventObject(payload, "issue");
  const id = scalarText(issue?.id);
  const number = issue ? memberInt(issue, "number") : null;
  if (!issue || isPull(issue.pull_request) || id === "" || number === null) throw queueError("issue_binding_invalid", "Issue closure event has no Issue");
  const { owner, repo } = runtime.repository();
  const queue = runtime.queue("producer");
  const { state } = await queue.read();
  const work = issueBackedWork(state, `${owner}/${repo}`, id);
  if (!work || !pendingWork(work.state)) {
    if (work) runtime.core.info(`Work ${work.work_id} is ${work.state}; Issue closure does not cancel it`);
    return { status: work ? work.state : "unbound", committed: false };
  }
  const api = issueAPI(client, owner, repo);
  const stillClosed = async () => {
    const live = await api.get(number);
    if (issueId(live) === id && live.state === "closed" && !isPull(live.pull_request)) return true;
    runtime.core.info(`Issue #${number} is no longer closed; Work ${work.work_id} stays ${work.state}`);
    return false;
  };
  const cancellation = { kind: "WorkCancellation", work_id: work.work_id, reason: CLOSED_REASON };
  const claimId = work.claim_id;
  const dispatchId = work.state === "claimed" ? state.claims[claimId].dispatch_id : "";
  const published =
    work.state === "available"
      ? await queue.queueStore.publish(runtime.actor("producer"), "cancel_work", { work_ids: [work.work_id], reason: CLOSED_REASON }, async (/** @type {any} */ latest) =>
          latest.works[work.work_id]?.state === "available" && (await stillClosed()) ? [cancellation] : []
        )
      : await queue.queueStore.publish(runtime.actor("reconciler"), "release", { dispatch_id: dispatchId, reason: "operator" }, async (/** @type {any} */ latest) => {
          const current = latest.works[work.work_id];
          return current?.state === "claimed" && current.claim_id === claimId && (await stillClosed())
            ? [
                { kind: "Release", dispatch_id: dispatchId, reason: "operator" },
                { ...cancellation, claim_id: claimId },
              ]
            : [];
        });
  const status = published.state.works[work.work_id]?.state ?? "unbound";
  runtime.core.info(`Work queue Issue closure: Work ${work.work_id} is ${status}`);
  return { status, committed: published.committed };
}

/** Records a writer's comment on a tracking Issue as a WorkSteer of its Work; reactions acknowledge it (eyes recorded, confused rejected). @param {any} runtime @param {any} client @param {Wire} payload @returns {Promise<EventResult>} */
async function steerIssueWork(runtime, client, payload) {
  const issue = eventObject(payload, "issue");
  const comment = eventObject(payload, "comment");
  const user = eventObject(comment, "user");
  const message = comment ? memberString(comment, "body").replace(/\r\n?/g, "\n").trim() : "";
  if (!issue || isPull(issue.pull_request) || !comment || user?.type === "Bot" || message === "") return { status: "ignored", committed: false };
  const { owner, repo } = runtime.repository();
  const queue = runtime.queue("projector");
  const work = issueBackedWork((await queue.read()).state, `${owner}/${repo}`, scalarText(issue.id));
  if (!work) return { status: "unbound", committed: false };
  const api = issueAPI(client, owner, repo);
  const commentId = scalarText(comment.id);
  // Any permission lookup failure denies.
  const role = await api.permission(scalarText(user?.login)).catch(() => null);
  if (!role || !matchRepositoryRole(role, [...ENUMS.IssueSteeringRole])) {
    runtime.core.info(`Comment ${commentId} on Issue #${scalarText(issue.number)} is not from a writer; Work ${work.work_id} is not steered`);
    return { status: "unauthorized", committed: false };
  }
  /** @param {string} content */
  const react = content => api.react(commentId, content).catch(error => runtime.core.warning(`Work queue steering reaction failed: ${issueErrorMessage(error)}`));
  /** @param {string} reason @returns {Promise<EventResult>} */
  const rejected = async reason => {
    runtime.core.info(`Comment ${commentId} does not steer Work ${work.work_id}: ${reason}`);
    await react("confused");
    return { status: "rejected", committed: false };
  };
  try {
    validateSteerMessage(message);
  } catch (error) {
    return rejected(issueErrorMessage(error));
  }
  if (terminal(work)) return rejected(`Work is ${work.state}`);
  const operation = { kind: "WorkSteer", work_id: work.work_id, comment_id: commentId, message };
  /** @param {Wire} current */
  const recorded = current => (current.steering ?? []).some((/** @type {Wire} */ entry) => entry.comment_id === commentId);
  const limit = PROTOCOL_LIMITS.steerMessages;
  const published = await queue.queueStore.publish(runtime.actor("projector"), "tracker_link", { operations: [operation] }, (/** @type {any} */ latest) => {
    const current = latest.works[work.work_id];
    return !current || terminal(current) || recorded(current) || (current.steering ?? []).length >= limit ? [] : [operation];
  });
  const current = published.state.works[work.work_id];
  if (!current || !recorded(current)) return rejected(`Work is ${current ? current.state : "gone"} or holds ${limit} steering messages`);
  await react("eyes");
  runtime.core.info(`Work queue steering: comment ${commentId} recorded on Work ${work.work_id}`);
  return { status: "steered", committed: published.committed };
}

/** Step `issue-event`: routes a trusted Issue event (closed → cancel, comment → steer) and projects a committed change onto Issues. @param {any} runtime */
async function handleIssueEvent(runtime) {
  const payload = runtime.event();
  const eventName = runtime.env.GITHUB_EVENT_NAME;
  const handler = eventName === "issues" && payload.action === "closed" ? cancelClosedIssue : eventName === "issue_comment" && payload.action === "created" ? steerIssueWork : null;
  if (!handler || !(await handler(runtime, runtime.github("queue"), payload)).committed) return;
  let policy;
  try {
    policy = runtime.policy();
  } catch (error) {
    runtime.core.warning(`Work queue Issue projection skipped: ${issueErrorMessage(error)}`);
    return;
  }
  await projectQueueIssues(runtime, runtime.github("projector"), policy, null);
}

module.exports = { issueErrorMessage, projectQueueIssues, handleIssueEvent };
