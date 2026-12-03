// @ts-check
/// <reference types="@actions/github-script" />

const { parseRequiredPermissions, parseAllowedBots, canonicalizeBotIdentifier, checkRepositoryPermission, checkBotStatus, isAllowedBot, getAccountType, isConfusedDeputyAttack } = require("./check_permissions_utils.cjs");
const { writeDenialSummary } = require("./pre_activation_summary.cjs");
const { getErrorMessage } = require("./error_helpers.cjs");
const { withRetry, isTransientError } = require("./error_recovery.cjs");

function isCopilotPullRequestActor(eventName, actor) {
  if (eventName !== "pull_request" && eventName !== "pull_request_target") {
    return false;
  }
  const canonicalActor = canonicalizeBotIdentifier(actor);
  const copilotBotNames = process.env.GH_AW_COPILOT_BOT_NAMES?.split(",").filter(Boolean) ?? [];
  return copilotBotNames.some(name => canonicalizeBotIdentifier(name) === canonicalActor);
}

/**
 * Attempt to authorize the actor via the bots allowlist.
 *
 * Returns `{ handled: true }` when a final authorization decision was reached (either
 * `authorized_bot` or `bot_not_active`) and outputs/summary have already been set.
 * Returns `{ handled: false }` when the actor is not in the allowlist, when the
 * allowlist is empty, or when the bot-status check failed entirely — in all of these
 * cases the caller should fall through to the standard repository roles check.
 *
 * @param {string} actorToValidate
 * @param {string[]} allowedBots
 * @param {string} owner
 * @param {string} repo
 * @param {{ installationCheckOptional?: boolean, accountType?: string }} [options] - When `installationCheckOptional`
 *   is true, an allowlisted bot is authorized even if the collaborator lookup does not report it
 *   as installed. This is used for `repository_dispatch`, where GitHub App identities are not
 *   listed as collaborators but sending the event already requires `contents: write` access.
 *   `accountType` is a previously resolved account type for the actor; when omitted it is resolved here.
 * @returns {Promise<{ handled: boolean }>}
 */
async function checkBotAllowlistAuthorization(actorToValidate, allowedBots, owner, repo, options = {}) {
  if (allowedBots.length === 0 || !isAllowedBot(actorToValidate, allowedBots)) {
    return { handled: false };
  }

  core.info(`Actor '${actorToValidate}' matched the allowed bots list: ${allowedBots.join(", ")}`);

  const accountType = options.accountType ?? (await getAccountType(actorToValidate, context.payload));
  if (accountType !== "Bot") {
    core.info(`Actor '${actorToValidate}' is not a Bot account; the bots allowlist does not apply`);
    return { handled: false };
  }

  const botStatus = await checkBotStatus(actorToValidate, owner, repo);

  if (botStatus.isBot && botStatus.isActive) {
    core.info(`✅ Bot '${actorToValidate}' is active on the repository and authorized`);
    core.setOutput("is_team_member", "true");
    core.setOutput("result", "authorized_bot");
    core.setOutput("user_permission", "bot");
    return { handled: true };
  } else if (botStatus.isBot && !botStatus.isActive) {
    // Only bypass when the lookup conclusively reported "not a collaborator" (no error field).
    // Transient failures (5xx, rate limiting) set `error` and must not grant authorization.
    if (options.installationCheckOptional && botStatus.error === undefined) {
      core.info(`✅ Bot '${actorToValidate}' is allowlisted and is not listed as a collaborator; authorizing because this event already requires write access to the repository`);
      core.setOutput("is_team_member", "true");
      core.setOutput("result", "authorized_bot");
      core.setOutput("user_permission", "bot");
      return { handled: true };
    }
    const errorMessage = `Access denied: Bot '${actorToValidate}' is not active/installed on this repository`;
    core.warning(`Bot '${actorToValidate}' is in the allowed list but not active/installed on ${owner}/${repo}`);
    core.setOutput("is_team_member", "false");
    core.setOutput("result", "bot_not_active");
    core.setOutput("user_permission", "bot");
    core.setOutput("error_message", errorMessage);
    await writeDenialSummary(errorMessage, "The bot is in the allowed list but is not installed or active on this repository. Install the GitHub App and try again.");
    return { handled: true };
  } else {
    core.info(`Actor '${actorToValidate}' is in allowed bots list but bot status check failed`);
    return { handled: false };
  }
}

function readWorkflowDispatchAwContext(payload) {
  try {
    const rawAwContext = payload?.inputs?.aw_context;
    if (typeof rawAwContext !== "string" || rawAwContext.trim() === "") {
      return null;
    }
    const parsed = JSON.parse(rawAwContext);
    if (typeof parsed !== "object" || parsed === null || Array.isArray(parsed)) {
      return null;
    }
    return parsed;
  } catch {
    return null;
  }
}

async function main() {
  const { eventName } = context;
  const actor = context.actor;
  const { owner, repo } = context.repo;
  const requiredPermissions = parseRequiredPermissions();
  const allowedBots = parseAllowedBots();
  let actorToValidate = actor;

  // workflow_dispatch is never treated as a trusted event.
  // For centralized slash-command dispatches, validate the original triggering actor.
  if (eventName === "workflow_dispatch") {
    const awContext = readWorkflowDispatchAwContext(context.payload);
    const commandName = typeof awContext?.command_name === "string" ? awContext.command_name.trim() : "";
    const triggerLabel = typeof awContext?.trigger_label === "string" ? awContext.trigger_label.trim() : "";
    const propagatedActor = typeof awContext?.actor === "string" ? awContext.actor.trim() : "";

    if ((commandName || triggerLabel) && actor === "github-actions[bot]") {
      if (!propagatedActor) {
        const errorMessage = "Access denied: workflow_dispatch aw_context.actor is required for centralized command dispatches.";
        core.warning(errorMessage);
        core.setOutput("is_team_member", "false");
        core.setOutput("result", "config_error");
        core.setOutput("error_message", errorMessage);
        await writeDenialSummary(errorMessage, "Ensure centralized command dispatches include aw_context.actor.");
        return;
      }

      actorToValidate = propagatedActor;
      core.info(`Validating centralized workflow_dispatch against originating actor '${actorToValidate}'`);

      const itemType = typeof awContext?.item_type === "string" ? awContext.item_type.trim() : "";
      const rawItemNumber = typeof awContext?.item_number === "string" ? awContext.item_number.trim() : "";
      if (itemType === "pull_request") {
        if (!/^\d+$/.test(rawItemNumber)) {
          const errorMessage = "Access denied: centralized slash-command dispatch is missing a valid pull request number.";
          core.warning(errorMessage);
          core.setOutput("is_team_member", "false");
          core.setOutput("result", "fork_pull_request");
          core.setOutput("error_message", errorMessage);
          await writeDenialSummary(errorMessage, "Dispatch metadata is incomplete. Re-run from the original PR event.");
          return;
        }
        const pullNumber = Number.parseInt(rawItemNumber, 10);
        if (!Number.isInteger(pullNumber) || pullNumber <= 0) {
          const errorMessage = "Access denied: centralized slash-command dispatch is missing a valid pull request number.";
          core.warning(errorMessage);
          core.setOutput("is_team_member", "false");
          core.setOutput("result", "fork_pull_request");
          core.setOutput("error_message", errorMessage);
          await writeDenialSummary(errorMessage, "Dispatch metadata is incomplete. Re-run from the original PR event.");
          return;
        }

        try {
          const response = await withRetry(
            () =>
              github.rest.pulls.get({
                owner,
                repo,
                pull_number: pullNumber,
              }),
            {
              maxRetries: 3,
              initialDelayMs: 2500,
              maxDelayMs: 30000,
              backoffMultiplier: 2,
              jitterMs: 0,
              shouldRetry: error => {
                const status = error?.response?.status ?? error?.status;
                return (typeof status === "number" && status >= 500) || isTransientError(error);
              },
            },
            "pull request provenance check"
          );
          const pullRequest = response?.data;
          const headRepo = pullRequest?.head?.repo?.full_name;
          const baseRepo = pullRequest?.base?.repo?.full_name;
          if (!headRepo || !baseRepo) {
            const errorMessage = "Access denied: centralized slash-command dispatch pull request repository metadata is unavailable.";
            core.warning(errorMessage);
            core.setOutput("is_team_member", "false");
            core.setOutput("result", "fork_pull_request");
            core.setOutput("error_message", errorMessage);
            await writeDenialSummary(errorMessage, "Check the pre_activation log and ensure pull request repository metadata is present.");
            return;
          }
          if (headRepo !== baseRepo) {
            const errorMessage = "Access denied: centralized slash-command dispatch from fork-based pull requests is not allowed.";
            core.warning(errorMessage);
            core.setOutput("is_team_member", "false");
            core.setOutput("result", "fork_pull_request");
            core.setOutput("error_message", errorMessage);
            await writeDenialSummary(errorMessage, "Run slash-command workflows from branches in the base repository.");
            return;
          }
        } catch (error) {
          const errorMessage = `Repository permission check failed: Unable to verify pull request provenance (${getErrorMessage(error)}).`;
          core.warning(errorMessage);
          core.setOutput("is_team_member", "false");
          core.setOutput("result", "api_error");
          core.setOutput("error_message", errorMessage);
          await writeDenialSummary(errorMessage, "Check the pre_activation log and ensure the workflow token can read pull request metadata.");
          return;
        }
      }
    }
    core.info(`Event ${eventName} requires validation`);
  }

  // skip check for other safe events
  // workflow_run is intentionally excluded due to HIGH security risks:
  // - Privilege escalation (inherits permissions from triggering workflow)
  // - Branch protection bypass (can execute on protected branches)
  // - Secret exposure (secrets available from untrusted code)
  // merge_group is safe because:
  // - Only triggered by GitHub's merge queue system (not user-initiated)
  // - Requires branch protection rules to be enabled
  // - Validates combined state of multiple PRs before merging
  const safeEvents = ["schedule", "merge_group"];
  if (safeEvents.includes(eventName)) {
    core.info(`✅ Event ${eventName} does not require validation`);
    core.setOutput("is_team_member", "true");
    core.setOutput("result", "safe_event");
    return;
  }

  if (requiredPermissions.length === 0) {
    core.warning("❌ Configuration error: Required permissions not specified. Contact repository administrator.");
    core.setOutput("is_team_member", "false");
    core.setOutput("result", "config_error");
    core.setOutput("error_message", "Configuration error: Required permissions not specified");
    await writeDenialSummary("Configuration error: Required permissions not specified.", "Contact the repository administrator to fix the workflow frontmatter configuration.");
    return;
  }

  // Allow trusted bots other than Dependabot to synchronize same-repository PRs they
  // did not open. Cross-repository PRs still require provenance validation because an
  // attacker may induce an allowlisted bot to update code from their fork.
  const isPullRequestSynchronization = (eventName === "pull_request" || eventName === "pull_request_target") && context.payload?.action === "synchronize";
  const pullRequestHeadRepository = context.payload?.pull_request?.head?.repo;
  const pullRequestBaseRepository = context.payload?.pull_request?.base?.repo;
  const hasRepositoryIds = Number.isInteger(pullRequestHeadRepository?.id) && Number.isInteger(pullRequestBaseRepository?.id);
  const isSameRepositoryPullRequest = hasRepositoryIds
    ? pullRequestHeadRepository.id === pullRequestBaseRepository.id
    : typeof pullRequestHeadRepository?.full_name === "string" && pullRequestHeadRepository.full_name.toLowerCase() === `${owner}/${repo}`.toLowerCase();
  const pullRequestAuthor = context.payload?.pull_request?.user?.login;
  let isAllowlistedBotSynchronizationMismatch = isPullRequestSynchronization && typeof pullRequestAuthor === "string" && pullRequestAuthor !== actorToValidate && isAllowedBot(actorToValidate, allowedBots);
  // The name-only mismatch exists to require provenance for bots. A confirmed User account whose
  // login matches the allowlist is not a bot, so it gets the normal roles check instead. Bots and
  // unverifiable identities keep the provenance requirement (fail closed).
  let actorAccountType;
  if (isAllowlistedBotSynchronizationMismatch) {
    actorAccountType = await getAccountType(actorToValidate, context.payload);
    if (actorAccountType === "User") {
      core.info(`Actor '${actorToValidate}' is a User account; the bots allowlist does not apply, continuing with the repository roles check`);
      isAllowlistedBotSynchronizationMismatch = false;
    }
  }
  const canAuthorizeBotBeforeConfusedDeputyCheck = isAllowlistedBotSynchronizationMismatch && isSameRepositoryPullRequest && actorToValidate !== "dependabot[bot]";
  if (isAllowlistedBotSynchronizationMismatch) {
    core.info(
      `Evaluating allowlisted bot synchronization for actor '${actorToValidate}' on ${eventName}: ` + `PR author '${pullRequestAuthor}', same repository: ${isSameRepositoryPullRequest}, Dependabot: ${actorToValidate === "dependabot[bot]"}`
    );
  }
  if (canAuthorizeBotBeforeConfusedDeputyCheck) {
    const authorPermission = await checkRepositoryPermission(pullRequestAuthor, owner, repo, requiredPermissions);
    if (authorPermission.authorized) {
      core.info(`PR author '${pullRequestAuthor}' is trusted; checking whether bot '${actorToValidate}' is active`);
      const botResult = await checkBotAllowlistAuthorization(actorToValidate, allowedBots, owner, repo, {
        installationCheckOptional: isCopilotPullRequestActor(eventName, actorToValidate),
        accountType: actorAccountType,
      });
      if (botResult.handled) {
        return;
      }
    } else {
      core.info(`PR author '${pullRequestAuthor}' is not trusted; continuing with confused-deputy validation`);
    }
  }

  // Guard against Dependabot Confused Deputy attacks.
  // An attacker can trigger @dependabot recreate (for pull_request events) or
  // @dependabot show (for issue_comment events) to make dependabot appear as the
  // actor, bypassing permission checks that rely solely on github.actor.
  // Reference: https://labs.boostsecurity.io/articles/weaponizing-dependabot-pwn-request-at-its-finest/
  if (isConfusedDeputyAttack(actorToValidate, eventName, context.payload) || isAllowlistedBotSynchronizationMismatch) {
    const errorMessage = `Access denied: Potential confused deputy attack detected. Actor '${actorToValidate}' does not match the event author. The workflow may have been triggered indirectly via a bot command.`;
    core.warning(errorMessage);
    core.setOutput("is_team_member", "false");
    core.setOutput("result", "confused_deputy");
    core.setOutput("error_message", errorMessage);
    await writeDenialSummary(errorMessage, "This can occur when a bot command (e.g. @dependabot recreate) causes a bot to appear as the actor on a PR or comment that was originally authored by a different user.");
    return;
  }

  // For all other events, preserve confused-deputy validation before bot authorization.
  // GitHub App identities are not repository collaborators, so the installation lookup used by
  // checkBotStatus reports them as inactive. On repository_dispatch the sender already needed
  // `contents: write` on this repository to post the event, so an explicitly allowlisted App is
  // authorized even when that lookup finds nothing.
  const botResult = await checkBotAllowlistAuthorization(actorToValidate, allowedBots, owner, repo, {
    installationCheckOptional: eventName === "repository_dispatch" || isCopilotPullRequestActor(eventName, actorToValidate),
    accountType: actorAccountType,
  });
  if (botResult.handled) {
    return;
  }

  // Check if the actor has the required repository permissions
  const result = await checkRepositoryPermission(actorToValidate, owner, repo, requiredPermissions);

  if (result.authorized) {
    core.setOutput("is_team_member", "true");
    core.setOutput("result", "authorized");
    core.setOutput("user_permission", result.permission);
  } else {
    // Not authorized by role or bot
    if (result.error) {
      const errorMessage = `Repository permission check failed: ${result.error}`;
      core.setOutput("is_team_member", "false");
      core.setOutput("result", "api_error");
      core.setOutput("error_message", errorMessage);
      await writeDenialSummary(errorMessage, "The permission check failed with a GitHub API error. Check the `pre_activation` job log for details.");
    } else {
      const errorMessage =
        `Access denied: User '${actorToValidate}' is not authorized. Required permissions: ${requiredPermissions.join(", ")}. ` +
        `To allow this user to run the workflow, add their role to the frontmatter. Example: roles: [${requiredPermissions.join(", ")}, ${result.permission}]`;
      core.setOutput("is_team_member", "false");
      core.setOutput("result", "insufficient_permissions");
      core.setOutput("user_permission", result.permission);
      core.setOutput("error_message", errorMessage);
      await writeDenialSummary(errorMessage, `To allow a bot or GitHub App actor, add it to \`on.bots:\` in the workflow frontmatter. ` + `To change the required roles for human actors, update \`on.roles:\` in the workflow frontmatter.`);
    }
  }
}

module.exports = { main, checkBotAllowlistAuthorization };
