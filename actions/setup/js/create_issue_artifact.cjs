// @ts-check
/// <reference types="@actions/github-script" />

const { ERR_API, ERR_VALIDATION } = require("./error_codes.cjs");
const { getErrorMessage, getErrorStatus } = require("./error_helpers.cjs");
const { createAuthenticatedGitHubClient } = require("./handler_auth.cjs");
const { createIssueArtifact, normalizeIssueArtifacts, resolveCreateIssueArtifactMax, sanitizeIssueArtifacts } = require("./issue_artifacts.cjs");
const { resolveAndValidateRepo, resolveTargetRepoConfig } = require("./repo_helpers.cjs");
const { resolveAllowedMentionsFromPayload } = require("./resolve_mentions_from_payload.cjs");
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
    const { resolved, wasTemporaryId } = resolveIssueNumber(message.issue_number, loadTemporaryIdMapFromResolved(resolvedTemporaryIds));
    if (wasTemporaryId && resolved && resolved.producerType !== "create_issue") {
      return { success: false, error: `${ERR_VALIDATION}: Temporary ID must refer to an issue created in this run` };
    }
    if (wasTemporaryId && resolved?.repo && resolved.repo.toLowerCase() !== repo.toLowerCase()) {
      return { success: false, error: `${ERR_VALIDATION}: Temporary issue target belongs to a different repository than ${repo}` };
    }
  }
  const resolved = resolveNumber({ issue_number: message.issue_number }, target, { ...(global.context || {}), repo: repoParts }, resolvedTemporaryIds);
  if (!resolved.success) return { success: false, error: resolved.error, deferred: resolved.deferred, skipped: resolved.shouldFail === false };
  if (!Number.isSafeInteger(resolved.number) || resolved.number < 1) return { success: false, error: `${ERR_VALIDATION}: Invalid issue number for ${HANDLER_TYPE}` };
  return { success: true, repo, repoParts, number: resolved.number };
}

/** @type {import("./types/handler-factory").HandlerFactoryFunction} */
async function main(config = {}) {
  const staged = isStagedMode(config);
  const max = resolveCreateIssueArtifactMax(config.max);
  let count = 0;
  let pending = 0;
  core.debug(`create_issue_artifact: initialized (staged=${staged}, max=${max})`);

  const reserve = () => {
    if (count + pending >= max) {
      core.debug(`create_issue_artifact: limit reached (completed=${count}, pending=${pending}, max=${max})`);
      return false;
    }
    pending++;
    return true;
  };
  const release = consume => {
    pending--;
    if (consume) count++;
  };
  const prepare = async (message, resolvedTemporaryIds) => {
    const target = currentSafeOutputInvocation()?.issueArtifactTarget ?? resolveIssueArtifactTarget(message, config, resolvedTemporaryIds);
    if (!target.success) {
      core.debug(`create_issue_artifact: target unresolved (deferred=${!!target.deferred}, skipped=${!!target.skipped})`);
      return target;
    }
    const { repo: slug, repoParts, number: issueNumber } = target;
    core.debug("create_issue_artifact: target resolved");

    let artifact;
    try {
      const normalized = normalizeIssueArtifacts([message.artifact], 1, config.max_size, HANDLER_TYPE, config.allowed_types);
      const allowedAliases = await resolveAllowedMentionsFromPayload(global.context, global.github, global.core, config.mentions ?? {}, undefined, repoParts);
      const sanitized = sanitizeIssueArtifacts(normalized, {
        allowedAliases,
        maxMentions: parseIntTemplatable(config.mentions?.max, 50),
        maxBotMentions: parseIntTemplatable(config.max_bot_mentions, 10),
      });
      [artifact] = normalizeIssueArtifacts(sanitized, 1, config.max_size, HANDLER_TYPE, config.allowed_types);
    } catch (error) {
      core.debug("create_issue_artifact: artifact preparation failed");
      return { success: false, error: getErrorMessage(error) };
    }
    core.debug("create_issue_artifact: artifact prepared");
    return { success: true, repo: slug, repoParts, number: issueNumber, artifact };
  };
  const prepareSafely = async (message, resolvedTemporaryIds) => {
    try {
      return await prepare(message, resolvedTemporaryIds);
    } catch (error) {
      core.debug("create_issue_artifact: target preparation failed");
      return { success: false, error: getErrorMessage(error) };
    }
  };

  const handler = async (message, resolvedTemporaryIds) => {
    if (!reserve()) return { success: false, error: `${ERR_VALIDATION}: create_issue_artifact limit of ${max} per run reached` };
    const prepared = await prepareSafely(message, resolvedTemporaryIds);
    if (!prepared.success) {
      release(false);
      return prepared;
    }
    const { repo: slug, repoParts, number: issueNumber, artifact } = prepared;
    if (staged) {
      release(true);
      core.debug("create_issue_artifact: staged; publication skipped");
      logStagedPreviewInfo(`Would attach an issue artifact to ${slug}#${issueNumber}`);
      return { success: true, staged: true, target: { repo: slug, number: issueNumber } };
    }

    const { owner, repo } = repoParts;
    let client;
    try {
      client = await createAuthenticatedGitHubClient(config);
      core.debug("create_issue_artifact: verifying issue");
      const { data: issue } = await client.rest.issues.get({ owner, repo, issue_number: issueNumber });
      if (!issue || issue.number !== issueNumber || issue.pull_request) {
        release(false);
        core.debug("create_issue_artifact: issue verification rejected target");
        return { success: false, error: `${ERR_VALIDATION}: ${slug}#${issueNumber} is not a verified issue` };
      }
    } catch (error) {
      release(false);
      core.debug(`create_issue_artifact: issue verification failed (status=${getErrorStatus(error) ?? "unknown"})`);
      return { success: false, error: `${ERR_API}: Could not verify issue ${slug}#${issueNumber}: ${getErrorMessage(error)}` };
    }
    release(true);
    core.debug("create_issue_artifact: issue verified; publishing artifact");

    try {
      const created = await createIssueArtifact(client, owner, repo, issueNumber, artifact);
      core.debug("create_issue_artifact: publication confirmed");
      return { success: true, repo: slug, number: created.number, url: created.url, target: { repo: slug, number: issueNumber } };
    } catch (error) {
      const status = getErrorStatus(error);
      const definitiveRejection = typeof status === "number" && Number.isInteger(status) && status >= 400 && status < 500;
      core.debug(`create_issue_artifact: publication ${definitiveRejection ? "rejected" : "unconfirmed"} (status=${status ?? "unknown"})`);
      return {
        success: false,
        ...(!definitiveRejection ? { operation_outcome: "indeterminate" } : {}),
        error: `${ERR_API}: Could not ${definitiveRejection ? "create" : "confirm"} artifact on ${slug}#${issueNumber}: ${getErrorMessage(error)}`,
      };
    }
  };

  handler.validatePreview = async (message, resolvedTemporaryIds) => {
    if (!reserve()) return { success: false, error: `${ERR_VALIDATION}: create_issue_artifact limit of ${max} per run reached` };
    const prepared = await prepareSafely(message, resolvedTemporaryIds);
    release(prepared.success);
    core.debug(`create_issue_artifact: preview validation ${prepared.success ? "passed" : "failed"}`);
    return prepared.success ? { success: true, staged: true, target: { repo: prepared.repo, number: prepared.number } } : prepared;
  };

  return handler;
}

module.exports = { main, resolveIssueArtifactTarget };
