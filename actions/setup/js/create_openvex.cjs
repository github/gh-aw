// @ts-check
/// <reference types="@actions/github-script" />

const crypto = require("crypto");
const { createAuthenticatedGitHubClient } = require("./handler_auth.cjs");
const { sanitizeTitle } = require("./sanitize_title.cjs");
const { sanitizeContent } = require("./sanitize_content.cjs");
const { redactDiagnosticText } = require("./diagnostic_sanitization.cjs");
const { buildIssueBodyReport } = require("./issue_body.cjs");
const { renderSizedReport } = require("./report_size.cjs");
const { parseBoolTemplatable } = require("./templatable.cjs");
const { validateValueAgainstSchema } = require("./schema-validation.cjs");
const { isStagedMode } = require("./safe_output_helpers.cjs");
const { previewSecurityAdvisory } = require("./security_advisory_preview.cjs");
const { ERR_API, ERR_CONFIG, ERR_VALIDATION } = require("./error_codes.cjs");
const tools = require("./safe_outputs_tools.json");

const OPENVEX_CONTEXT = "https://openvex.dev/ns/v0.2.0";
const JUSTIFICATIONS = new Set(["component_not_present", "vulnerable_code_not_present", "vulnerable_code_not_in_execute_path", "vulnerable_code_cannot_be_controlled_by_adversary", "inline_mitigations_already_exist"]);
const SENSITIVE_CONTENT_PATTERNS = [
  /\b(?:embargoed|under embargo|confidential|internal[- ]only|do not disclose|not for public release)\b/i,
  /\b(?:github_pat_[A-Za-z0-9_]{20,}|gh[pousr]_[A-Za-z0-9]{20,})\b/,
  /\bAKIA[0-9A-Z]{16}\b/,
  /-----BEGIN (?:RSA |EC |OPENSSH )?PRIVATE KEY-----/,
  /\bBearer\s+[A-Za-z0-9._~+/-]{20,}={0,2}/i,
];
const tool = tools.find(tool => tool.name === "create_openvex");
if (!tool) throw new Error(`${ERR_CONFIG}: Missing create_openvex tool schema`);
const inputSchema = tool.inputSchema;

function validatePurl(value) {
  if (typeof value !== "string" || Array.from(value).length > 2048 || /[\s\u0000-\u001f\u007f]/.test(value)) return false;
  const match = /^pkg:[a-z0-9.+-]+\/([^?#]+)(?:\?[^#]*)?(?:#.*)?$/.exec(value);
  if (!match) return false;
  const pathSegments = match[1].split("/");
  const packageSegment = pathSegments.at(-1) || "";
  const versionDelimiter = packageSegment.lastIndexOf("@");
  const packageName = versionDelimiter < 0 ? packageSegment : packageSegment.slice(0, versionDelimiter);
  if (!packageName || pathSegments.some(segment => !segment) || (versionDelimiter >= 0 && !packageSegment.slice(versionDelimiter + 1))) return false;
  try {
    decodeURIComponent(value);
    return true;
  } catch {
    return false;
  }
}

function validateStatement(message) {
  if (typeof message !== "object" || message === null || Array.isArray(message)) {
    throw new Error(`${ERR_VALIDATION}: create_openvex input must be an object`);
  }
  const payload = Object.fromEntries(
    Object.keys(inputSchema.properties)
      .filter(key => message[key] !== undefined)
      .map(key => [key, message[key]])
  );
  const schemaError = validateValueAgainstSchema(payload, inputSchema, { includeReceived: false });
  if (schemaError) throw new Error(`${ERR_VALIDATION}: create_openvex ${schemaError.path} ${schemaError.message}`);
  payload.vulnerability = sanitizeContent(payload.vulnerability).trim();
  if (!payload.vulnerability || payload.vulnerability.length > 256 || /[\u0000-\u001f\u007f]/.test(payload.vulnerability)) {
    throw new Error(`${ERR_VALIDATION}: create_openvex vulnerability must be a non-empty identifier without control characters`);
  }
  if (!validatePurl(payload.product)) {
    throw new Error(`${ERR_VALIDATION}: create_openvex product must be a valid Package URL beginning with pkg:`);
  }
  for (const field of ["impact_statement", "action_statement", "status_notes"]) {
    if (payload[field] !== undefined) {
      payload[field] = sanitizeContent(payload[field]).trim();
      if (!payload[field] || payload[field].length > 4096) {
        throw new Error(`${ERR_VALIDATION}: create_openvex ${field} is empty or exceeds 4096 characters after sanitization`);
      }
      if (SENSITIVE_CONTENT_PATTERNS.some(pattern => pattern.test(payload[field])) || redactDiagnosticText(payload[field]) !== payload[field]) {
        throw new Error(`${ERR_VALIDATION}: create_openvex statement contains a sensitive disclosure marker or credential-like value`);
      }
    }
  }
  if (payload.status === "not_affected" && (!JUSTIFICATIONS.has(payload.justification) || !payload.impact_statement)) {
    throw new Error(`${ERR_VALIDATION}: create_openvex not_affected requires a machine-readable justification and an impact_statement with supporting evidence`);
  }
  if (payload.status === "affected" && !payload.action_statement) {
    throw new Error(`${ERR_VALIDATION}: create_openvex affected requires an action_statement describing mitigation or remediation`);
  }
  if (payload.justification && payload.status !== "not_affected") {
    throw new Error(`${ERR_VALIDATION}: create_openvex justification is only valid with not_affected`);
  }
  return payload;
}

function buildDocument(payload, repo, serverUrl, filePath, timestamp) {
  const serverBase = `${serverUrl.replace(/\/+$/, "")}/`;
  const repositoryUrl = resolveHttpsUrl(`${repo.owner}/${repo.repo}/`, serverBase);
  const authorUrl = resolveHttpsUrl(`${repo.owner}/`, serverBase);
  const documentUrl = resolveHttpsUrl(filePath, repositoryUrl);
  const statement = {
    vulnerability: { name: payload.vulnerability },
    products: [{ "@id": payload.product }],
    status: payload.status,
  };
  for (const field of ["justification", "impact_statement", "action_statement", "status_notes"]) {
    if (payload[field] !== undefined) statement[field] = payload[field];
  }
  return {
    "@context": OPENVEX_CONTEXT,
    "@id": documentUrl,
    author: authorUrl,
    timestamp,
    version: 1,
    tooling: "gh-aw OpenVEX safe output; AI-assisted draft requiring maintainer review.",
    statements: [statement],
  };
}

function resolveHttpsUrl(value, base) {
  try {
    const url = new URL(value, base);
    if (url.protocol !== "https:" || !url.hostname) throw new TypeError("URL must be absolute HTTPS");
    return url.toString();
  } catch (error) {
    throw new Error(`${ERR_VALIDATION}: could not construct an HTTPS URL for the OpenVEX document`, { cause: error });
  }
}

function safeSlug(value) {
  return (
    value
      .toLowerCase()
      .replace(/[^a-z0-9._-]+/g, "-")
      .replace(/\.{2,}/g, ".")
      .replace(/^[.-]+|[.-]+$/g, "")
      .slice(0, 80) || "vulnerability"
  );
}

function statusCode(error) {
  return typeof error === "object" && error !== null && "status" in error ? error.status : "unknown";
}

function buildProposal(message) {
  const payload = validateStatement(message);
  const timestamp = new Date().toISOString();
  const filePath = `vex/${safeSlug(payload.vulnerability)}-${timestamp.replace(/[-:.]/g, "")}-${crypto.randomBytes(6).toString("hex")}.json`;
  const serverUrl = process.env.GITHUB_SERVER_URL || "https://github.com";
  const document = buildDocument(payload, context.repo, serverUrl, filePath, timestamp);
  return { payload, filePath, document };
}

function buildPreviewRequest(filePath, document) {
  return {
    repository: `${context.repo.owner}/${context.repo.repo}`,
    base: context.payload.repository?.default_branch || "(repository default branch)",
    path: filePath,
    document,
    draft: true,
  };
}

async function previewOpenVEX(filePath, document) {
  await previewSecurityAdvisory("OpenVEX Draft Pull Request", "This OpenVEX 0.2.0 statement would be submitted in a draft pull request. A maintainer must review and merge it before publication.", buildPreviewRequest(filePath, document));
  return { success: true, staged: true };
}

function buildPullRequestBody(filePath, config) {
  const report = buildIssueBodyReport(
    "OpenVEX statement proposal",
    [
      {
        type: "heading",
        level: 2,
        agentTainted: false,
        children: [{ type: "text", value: "OpenVEX statement proposal", agentTainted: false }],
      },
      {
        type: "paragraph",
        agentTainted: false,
        children: [
          {
            type: "text",
            value: "This draft contains an AI-assisted OpenVEX 0.2.0 statement. A maintainer must verify the supporting evidence and approve the change before merging. The statement is not published until merged.",
            agentTainted: false,
          },
        ],
      },
      {
        type: "paragraph",
        agentTainted: false,
        children: [
          { type: "text", value: "Document: ", agentTainted: false },
          { type: "code", value: filePath, agentTainted: false },
        ],
      },
    ],
    {
      repo: context.repo,
      footer: parseBoolTemplatable(config.footer, true),
      bodyFooter: config.body_footer,
      itemType: "pull_request",
      workflowIdMarker: false,
    }
  );
  return renderSizedReport(report, 65000).body;
}

/** @type {import("./types/handler-factory").HandlerFactoryFunction} */
async function main(config = {}) {
  const isUnlimited = config.max_unlimited === true;
  const configuredMax = Number(config.max ?? 1);
  if (!Number.isSafeInteger(configuredMax) || configuredMax < 1 || configuredMax > 10) {
    throw new Error(`${ERR_CONFIG}: create_openvex max must be an integer from 1 to 10`);
  }
  const staged = isStagedMode(config);
  const githubClient = staged ? null : await createAuthenticatedGitHubClient(config);
  const max = isUnlimited ? Infinity : configuredMax;
  let processedCount = 0;

  const handleCreateOpenVEX = async function (message) {
    if (processedCount >= max) {
      return { success: false, skipped: true, reasonCode: "MAX_COUNT_REACHED", error: `Max count of ${max} reached` };
    }
    const { payload, filePath, document } = buildProposal(message);
    processedCount++;

    if (staged) {
      return previewOpenVEX(filePath, document);
    }

    let branchName;
    let branchAttempted = false;
    try {
      const owner = context.repo.owner;
      const repo = context.repo.repo;
      const { data: repository } = await githubClient.rest.repos.get({ owner, repo });
      if (typeof repository.default_branch !== "string" || !repository.default_branch) {
        throw new Error(`${ERR_API}: GitHub did not return a default branch`);
      }
      const base = repository.default_branch;
      const { data: baseRef } = await githubClient.rest.git.getRef({ owner, repo, ref: `heads/${base}` });
      const baseSha = baseRef.object.sha;
      const { data: baseCommit } = await githubClient.rest.git.getCommit({ owner, repo, commit_sha: baseSha });
      const { data: blob } = await githubClient.rest.git.createBlob({
        owner,
        repo,
        content: `${JSON.stringify(document, null, 2)}\n`,
        encoding: "utf-8",
      });
      const { data: tree } = await githubClient.rest.git.createTree({
        owner,
        repo,
        base_tree: baseCommit.tree.sha,
        tree: [{ path: filePath, mode: "100644", type: "blob", sha: blob.sha }],
      });
      const { data: commit } = await githubClient.rest.git.createCommit({
        owner,
        repo,
        message: "Add maintainer-reviewed OpenVEX statement",
        tree: tree.sha,
        parents: [baseSha],
      });
      branchName = `gh-aw/openvex/${safeSlug(payload.vulnerability)}-${crypto.randomBytes(6).toString("hex")}`;
      branchAttempted = true;
      await githubClient.rest.git.createRef({ owner, repo, ref: `refs/heads/${branchName}`, sha: commit.sha });
      const { data: pullRequest } = await githubClient.rest.pulls.create({
        owner,
        repo,
        title: sanitizeTitle(`OpenVEX draft: ${payload.vulnerability}`, "", 128),
        body: buildPullRequestBody(filePath, config),
        head: branchName,
        base,
        draft: true,
      });
      if (pullRequest.draft !== true || !Number.isSafeInteger(pullRequest.number) || typeof pullRequest.html_url !== "string") {
        throw new Error(`${ERR_API}: GitHub did not return a draft pull request`);
      }
      core.info(`Created draft OpenVEX pull request #${pullRequest.number}`);
      return { success: true, pull_request_number: pullRequest.number, url: pullRequest.html_url };
    } catch (error) {
      const remainingBranch = branchAttempted ? ` The generated branch ${branchName} may need cleanup.` : "";
      const errorMessage = `${ERR_API}: Failed to create the OpenVEX draft pull request (HTTP ${statusCode(error)}). Verify the token has contents: write and pull-requests: write permissions.${remainingBranch}`;
      core.error(errorMessage);
      return { success: false, error: errorMessage };
    }
  };
  handleCreateOpenVEX.validatePreview = async message => {
    if (processedCount >= max) {
      return { success: false, skipped: true, reasonCode: "MAX_COUNT_REACHED", error: `Max count of ${max} reached` };
    }
    const { filePath, document } = buildProposal(message);
    processedCount++;
    return previewOpenVEX(filePath, document);
  };
  return handleCreateOpenVEX;
}

module.exports = { main, buildDocument, validateStatement };
