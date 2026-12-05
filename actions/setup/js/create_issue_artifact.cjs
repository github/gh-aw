// @ts-check
/// <reference types="@actions/github-script" />

const { ERR_API, ERR_VALIDATION } = require("./error_codes.cjs");
const { getErrorMessage } = require("./error_helpers.cjs");
const { createAuthenticatedGitHubClient } = require("./handler_auth.cjs");
const { createIssueArtifact, normalizeIssueArtifacts, resolveCreateIssueArtifactMax, sanitizeIssueArtifacts } = require("./issue_artifacts.cjs");
const { resolveAndValidateRepo, resolveTargetRepoConfig } = require("./repo_helpers.cjs");
const { currentSafeOutputInvocation } = require("./safe_output_execution.cjs");
const { isStagedMode } = require("./safe_output_helpers.cjs");
const { logStagedPreviewInfo } = require("./staged_preview.cjs");
const { loadTemporaryIdMapFromResolved, resolveIssueNumber } = require("./temporary_id.cjs");
const { parseIntTemplatable } = require("./templatable.cjs");
const { createStandardResolveNumber } = require("./update_handler_factory.cjs");

const HANDLER_TYPE = "create_issue_artifact";
const resolveNumber = createStandardResolveNumber({ itemType: HANDLER_TYPE, itemNumberField: "issue_number", supportsIssue: true, supportsPR: false });

function resolveIssueArtifactTarget(message, config, resolvedTemporaryIds) {
  const { defaultTargetRepo, allowedRepos } = resolveTargetRepoConfig(config);
  const destination = resolveAndValidateRepo(message, defaultTargetRepo, allowedRepos, "issue artifact");
  if (!destination.success) return { success: false, error: destination.error };
  const { repo, repoParts } = destination;
  const target = config.target || "triggering";
  if (target === "*") {
    const { resolved } = resolveIssueNumber(message.issue_number, loadTemporaryIdMapFromResolved(resolvedTemporaryIds));
    if (resolved?.repo && resolved.repo.toLowerCase() !== repo.toLowerCase()) {
      return { success: false, error: `${ERR_VALIDATION}: Temporary issue target belongs to a different repository than ${repo}` };
    }
  }
  const resolved = resolveNumber({ issue_number: message.issue_number }, target, { ...context, repo: repoParts }, resolvedTemporaryIds);
  if (!resolved.success) return { success: false, error: resolved.error, deferred: resolved.deferred, skipped: resolved.shouldFail === false };
  if (!Number.isSafeInteger(resolved.number) || resolved.number < 1) return { success: false, error: `${ERR_VALIDATION}: Invalid issue number for ${HANDLER_TYPE}` };
  return { success: true, repo, repoParts, number: resolved.number };
}

/** @type {import("./types/handler-factory").HandlerFactoryFunction} */
async function main(config = {}) {
  const staged = isStagedMode(config);
  const max = resolveCreateIssueArtifactMax(config.max);
  let count = 0;

  return async (message, resolvedTemporaryIds) => {
    if (count >= max) return { success: false, error: `${ERR_VALIDATION}: create_issue_artifact limit of ${max} per run reached` };
    const target = currentSafeOutputInvocation()?.issueArtifactTarget ?? resolveIssueArtifactTarget(message, config, resolvedTemporaryIds);
    if (!target.success) return target;
    const { repo: slug, repoParts, number: issueNumber } = target;

    let artifact;
    try {
      const normalized = normalizeIssueArtifacts([message.artifact], 1, config.max_size, HANDLER_TYPE, config.allowed_types);
      const sanitized = sanitizeIssueArtifacts(normalized, { maxMentions: parseIntTemplatable(config.mentions?.max, 50) });
      [artifact] = normalizeIssueArtifacts(sanitized, 1, config.max_size, HANDLER_TYPE, config.allowed_types);
    } catch (error) {
      return { success: false, error: getErrorMessage(error) };
    }
    count++;

    if (staged) {
      logStagedPreviewInfo(`Would attach an issue artifact to ${slug}#${issueNumber}`);
      return { success: true, staged: true, target: { repo: slug, number: issueNumber } };
    }

    const { owner, repo } = repoParts;
    let client;
    try {
      client = await createAuthenticatedGitHubClient(config);
      const { data: issue } = await client.rest.issues.get({ owner, repo, issue_number: issueNumber });
      if (!issue || issue.number !== issueNumber || issue.pull_request) {
        return { success: false, error: `${ERR_VALIDATION}: ${slug}#${issueNumber} is not a verified issue` };
      }
    } catch (error) {
      return { success: false, error: `${ERR_API}: Could not verify issue ${slug}#${issueNumber}: ${getErrorMessage(error)}` };
    }

    try {
      const created = await createIssueArtifact(client, owner, repo, issueNumber, artifact);
      return { success: true, repo: slug, number: created.number, url: created.url, target: { repo: slug, number: issueNumber } };
    } catch (error) {
      return { success: false, operation_outcome: "indeterminate", error: `${ERR_API}: Could not confirm artifact creation on ${slug}#${issueNumber}: ${getErrorMessage(error)}` };
    }
  };
}

module.exports = { main, resolveIssueArtifactTarget };
