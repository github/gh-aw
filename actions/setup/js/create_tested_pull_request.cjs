// @ts-check
/// <reference types="@actions/github-script" />

const { isDeepStrictEqual } = require("util");
const { prepareTestedCandidate } = require("./tested_candidate.cjs");
const { validateTestProposal, readTestProposal } = require("./tested_candidate_proposal.cjs");
const { pushTestedCandidate, assertTestedBranch } = require("./push_signed_commits.cjs");
const { isStagedMode } = require("./safe_output_helpers.cjs");
const { sanitizeTitle } = require("./sanitize_title.cjs");
const { sanitizeContent } = require("./sanitize_content.cjs");
const { removeDuplicateTitleFromDescription } = require("./remove_duplicate_title.cjs");
const { getOrGenerateTemporaryId } = require("./temporary_id.cjs");
const { buildIssueBodyReport } = require("./issue_body.cjs");
const { renderSizedReport } = require("./report_size.cjs");
const { resolveDefaultMentions } = require("./resolve_mentions_from_payload.cjs");
const { parseBoolTemplatable, parseIntTemplatable } = require("./templatable.cjs");
const { getEffectiveDetectionConclusion } = require("./threat_detection_warning.cjs");
const { withExecutionTrace } = require("./safe_output_trace.cjs");

function validateTestedConfig(config) {
  const policy = config.tested_candidate;
  if (!policy || Object.keys(policy).sort().join(",") !== "command,image" || typeof policy.image !== "string" || !Array.isArray(policy.command) || !policy.command.length || !policy.command.every(arg => typeof arg === "string")) {
    throw new Error("Invalid tested_candidate policy");
  }
  const unsupported = [
    "base_branch",
    "branch_prefix",
    "title_prefix",
    "allowed_branches",
    "allowed_base_branches",
    "allowed_repos",
    "target-repo",
    "head-repo",
    "github-token",
    "head-github-token",
    "labels",
    "assignees",
    "reviewers",
    "team_reviewers",
    "fallback_labels",
    "checkout_mapping",
    "initial_commit",
  ];
  if (unsupported.some(key => config[key] != null) || ![undefined, 1, "1"].includes(config.max) || ![undefined, "bundle"].includes(config.patch_format)) {
    throw new Error("Unsupported tested_candidate publisher configuration");
  }
  for (const key of ["allow_empty", "fallback_as_issue", "stacked", "auto_merge", "close_older_pull_requests", "recreate_ref"]) {
    if (![undefined, false, "false"].includes(config[key])) throw new Error(`Tested publication cannot enable ${key}`);
  }
  for (const key of ["signed_commits", "draft"]) {
    if (![undefined, true, "true"].includes(config[key])) throw new Error(`Tested publication requires ${key}`);
  }
}

/** @param {import("./types/handler-factory").HandlerConfig} config */
function createTestedPullRequestHandler(config) {
  validateTestedConfig(config);
  let used = false;
  return withExecutionTrace({ success: "done", failure: "fail", error: "thrw" })(async (trace, message) => {
    trace("test");
    if (used) throw new Error("Tested publication allows exactly one pull request");
    used = true;
    const { repository, branch } = validateTestProposal(message, process.env);
    const baseBranch = process.env.GITHUB_REF_NAME;
    const runId = process.env.GITHUB_RUN_ID;
    const runAttempt = process.env.GITHUB_RUN_ATTEMPT;
    const cwd = process.env.GITHUB_WORKSPACE;
    const artifactDir = process.env.GH_AW_TEST_ARTIFACT_DIR;
    if (
      !["push", "workflow_dispatch"].includes(process.env.GITHUB_EVENT_NAME || "") ||
      !baseBranch ||
      !process.env.GITHUB_SHA ||
      process.env.GITHUB_REF !== `refs/heads/${baseBranch}` ||
      !cwd ||
      !artifactDir ||
      !runId ||
      !runAttempt ||
      !/^[1-9]\d*$/.test(runId) ||
      !/^[1-9]\d*$/.test(runAttempt)
    ) {
      throw new Error("Missing direct branch or tested run context");
    }
    if (readTestProposal(process.env).branch !== branch) throw new Error("Tested publication proposal mismatch");
    if (!process.env.GH_AW_TESTED_CANDIDATE_EVIDENCE) throw new Error("Missing tested candidate evidence from the prerequisite job");
    let expected;
    try {
      expected = JSON.parse(process.env.GH_AW_TESTED_CANDIDATE_EVIDENCE);
    } catch (error) {
      throw new Error("Expected JSON evidence from the tested candidate prerequisite job", { cause: error });
    }
    const { evidence } = await prepareTestedCandidate({ cwd, artifactDir, repository, base: process.env.GITHUB_SHA, branch: message.branch, policy: config.tested_candidate, runId, runAttempt, config });
    if (!isDeepStrictEqual(expected, evidence)) throw new Error("Tested candidate evidence mismatch");
    if (typeof message.title !== "string" || typeof message.body !== "string") throw new Error("Tested publication requires a title and body");
    const title = sanitizeTitle(message.title.trim());
    if (!title) throw new Error("Tested publication requires a nonempty title");
    const { temporaryId, error } = getOrGenerateTemporaryId(message, "pull request");
    if (error) throw new Error(error);
    // Never turn a warning that requires independent review into an ordinary PR.
    if (["warning", "failure"].includes(getEffectiveDetectionConclusion(process.env.GH_AW_DETECTION_CONCLUSION, process.env.GH_AW_DETECTION_REASON))) {
      throw new Error("Tested publication refused by threat detection");
    }
    if (isStagedMode(config)) {
      await core.summary.addRaw("## 🎭 Staged Mode: Tested draft pull request preview\n\nThe tested candidate matched. No branch or pull request was created.").write();
      return { success: true, staged: true };
    }
    const [owner, repo] = repository.split("/");
    const repoParts = { owner, repo };
    // No untrusted destinations, head credentials, or checkout token. Only
    // the workflow repository and the existing scoped safe-output API client.
    const githubClient = github;
    const allowedMentions = config.allowedMentionAliases ?? (config.mentions != null ? await resolveDefaultMentions(context, githubClient, core, config.mentions, repository) : []);
    const cleanBody = sanitizeContent(removeDuplicateTitleFromDescription(message.title, message.body), { allowedAliases: allowedMentions, maxMentions: parseIntTemplatable(config.mentions?.max, 50) });
    const { body } = renderSizedReport(buildIssueBodyReport(title, cleanBody, { repo: repoParts, itemType: "pull_request", allowedMentions, footer: parseBoolTemplatable(config.footer, true) }));
    // Do not mint another head on a rerun after a partial publication.
    const head = config.preserve_branch_name === true ? branch : `gh-aw-tested-${runId}`;
    // pulls.create accepts a branch, not a commit precondition. The trusted
    // reader step confirms that GitHub prevents updates and deletes on this head.
    const signed = await pushTestedCandidate({ githubClient, repoParts, cwd, evidence, baseBranch, branch: head, message: title, protectedHead: process.env.GH_AW_PROTECTED_TESTED_HEAD });
    await assertTestedBranch(githubClient.rest.git, repoParts, baseBranch, evidence.base_commit);
    await assertTestedBranch(githubClient.rest.git, repoParts, head, signed);
    const { data: pr } = await githubClient.rest.pulls.create({ ...repoParts, title, body, head, base: baseBranch, draft: true });
    if (pr.head?.sha !== signed || pr.base?.sha !== evidence.base_commit) throw new Error("Pull request response does not confirm the tested revision");
    return {
      success: true,
      number: pr.number,
      id: pr.id,
      url: pr.html_url,
      metadata: { node_id: pr.node_id },
      managedBody: body,
      temporaryId,
      repo: repository,
      head_repo: repository,
      branch_name: head,
      commit_sha: signed,
      head_sha: signed,
      revision_status: "confirmed",
    };
  });
}

module.exports = { createTestedPullRequestHandler };
