// Differential oracle ops of the Issue projection renderer (D7): titles, card,
// board and comment bodies, the footer and execution provenance. Each op runs
// with exactly input.env as process.env (plus PATH) and restores it afterwards.
"use strict";

module.exports = ({ load }) => {
  const messages = load("work_queue_issue_messages.cjs");
  const { buildIssueReport, renderIssueParameters } = load("issue_report.cjs");
  const { renderSizedReport } = load("report_size.cjs");
  const { appendReportExecutionProvenance } = load("execution_provenance.cjs");
  const { replayTransactions } = load("work_queue_replay.cjs");

  /** Run fn with process.env replaced by env. @template T @param {Record<string, string>} env @param {() => T} fn @returns {T} */
  function withEnv(env, fn) {
    const saved = { ...process.env };
    for (const key of Object.keys(process.env)) if (key !== "PATH") delete process.env[key];
    Object.assign(process.env, env ?? {});
    try {
      return fn();
    } finally {
      for (const key of Object.keys(process.env)) delete process.env[key];
      Object.assign(process.env, saved);
    }
  }

  /** The @actions/github context fields workQueueFooter reads. */
  function contextOf(input) {
    const context = input.context ?? {};
    return {
      workflow: context.workflow,
      serverUrl: context.serverUrl,
      runId: context.runId === "" || context.runId === undefined ? NaN : Number(context.runId),
      runAttempt: context.runAttempt === "" || context.runAttempt === undefined ? NaN : Number(context.runAttempt),
      repo: { owner: context.owner, repo: context.repo },
    };
  }

  const workflowName = () => process.env.GH_AW_WORKFLOW_NAME || process.env.GITHUB_WORKFLOW || "Work queue";

  /** addComment's rendering. */
  function commentBody(input, blocks) {
    const report = appendReportExecutionProvenance({ type: "report", title: "Work queue status", children: [...blocks, ...messages.workQueueFooter(contextOf(input))] }, workflowName(), "");
    return renderSizedReport(report, 65536).body;
  }

  return {
    issueTitle: input => withEnv(input.env, () => messages.issueTitle(input.work, input.config)),
    cardBody: input =>
      withEnv(input.env, () => {
        const title = messages.issueTitle(input.work, input.config);
        const body = [...messages.issueBody(input.work, input.view, input.config), ...messages.workQueueFooter(contextOf(input))];
        const report = appendReportExecutionProvenance(buildIssueReport(title, body, { agentTainted: false }), workflowName(), "");
        const rendered = renderIssueParameters({ title }, report);
        return { digest: messages.cardDigest(input.work, input.view, title), title: rendered.title, body: rendered.body };
      }),
    boardBody: input =>
      withEnv(input.env, () => {
        const state = replayTransactions(input.transactions);
        const content = messages.boardContent(state, input.pool, input.config, input.repository, input.branch);
        const imported = buildIssueReport(content.title, content.view, { agentTainted: false });
        const report = appendReportExecutionProvenance({ ...imported, children: [...imported.children, ...content.tail, ...messages.workQueueFooter(contextOf(input))] }, workflowName(), "");
        const rendered = renderIssueParameters({ title: content.title }, report);
        return { digest: content.digest, title: rendered.title, body: rendered.body };
      }),
    issueComment: input =>
      withEnv(input.env, () => {
        switch (input.kind) {
          case "claim": {
            const state = replayTransactions(input.transactions);
            const work = state.works.get(input.work_id);
            const claim = state.claims.get(work.claim_id);
            return commentBody(input, messages.claimComment(work, claim, state.dispatches.get(claim.dispatch_id), input.repository, input.max_attempts));
          }
          case "terminal":
            return commentBody(input, messages.terminalComment(input.work));
          case "orphan":
            return commentBody(input, messages.orphanComment(input.work_id));
          case "duplicate":
            return commentBody(input, messages.duplicateComment(input.work_id, input.card));
          default:
            return commentBody(input, []);
        }
      }),
  };
};
