// @ts-check
/// <reference types="@actions/github-script" />

const crypto = require("crypto");
const { createAuthenticatedGitHubClient } = require("./handler_auth.cjs");
const { sanitizeTitle } = require("./sanitize_title.cjs");
const { sanitizeContent } = require("./sanitize_content.cjs");
const { buildWorkflowRunUrl } = require("./workflow_metadata_helpers.cjs");
const { validateValueAgainstSchema } = require("./schema-validation.cjs");
const { isStagedMode } = require("./safe_output_helpers.cjs");
const { previewSecurityAdvisory } = require("./security_advisory_preview.cjs");
const { ERR_API, ERR_CONFIG, ERR_VALIDATION } = require("./error_codes.cjs");
const tools = require("./safe_outputs_tools.json");

const OPENVEX_CONTEXT = "https://openvex.dev/ns/v0.2.0";
const JUSTIFICATIONS = new Set(["component_not_present", "vulnerable_code_not_present", "vulnerable_code_not_in_execute_path", "vulnerable_code_cannot_be_controlled_by_adversary", "inline_mitigations_already_exist"]);
const tool = tools.find(tool => tool.name === "create_openvex");
if (!tool) throw new Error(`${ERR_CONFIG}: Missing create_openvex tool schema`);
const inputSchema = tool.inputSchema;

function validatePurl(value) {
  if (typeof value !== "string" || /[\u0000-\u001f\u007f]/.test(value)) return false;
  const match = /^pkg:[a-z0-9.+-]+\/([^?#]+)(?:\?[^#]*)?(?:#.*)?$/.exec(value);
  if (!match) return false;
  const pathSegments = match[1].split("/");
  const packageSegment = pathSegments.at(-1) || "";
  const versionDelimiter = packageSegment.lastIndexOf("@");
  const packageName = versionDelimiter < 0 ? packageSegment : packageSegment.slice(0, versionDelimiter);
  if (!packageName || pathSegments.some(segment => !segment) || (versionDelimiter >= 0 && !packageSegment.slice(versionDelimiter + 1))) return false;
  try {
    decodeURIComponent(match[1]);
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
      .replace(/^[.-]+|[.-]+$/g, "")
      .slice(0, 80) || "vulnerability"
  );
}

function validateDocument(document) {
  if (
    document["@context"] !== OPENVEX_CONTEXT ||
    !isAbsoluteHttpsUrl(document["@id"]) ||
    !isAbsoluteHttpsUrl(document.author) ||
    !Number.isFinite(Date.parse(document.timestamp)) ||
    new Date(document.timestamp).toISOString() !== document.timestamp ||
    !Number.isInteger(document.version) ||
    document.version < 1 ||
    typeof document.tooling !== "string" ||
    !Array.isArray(document.statements) ||
    document.statements.length !== 1
  ) {
    throw new Error(`${ERR_VALIDATION}: generated OpenVEX document does not satisfy the required OpenVEX 0.2.0 document fields`);
  }
  const statement = document.statements[0];
  if (
    typeof statement.vulnerability?.name !== "string" ||
    !statement.vulnerability.name.trim() ||
    !Array.isArray(statement.products) ||
    statement.products.length !== 1 ||
    !validatePurl(statement.products[0]?.["@id"]) ||
    !["not_affected", "affected", "fixed", "under_investigation"].includes(statement.status) ||
    (statement.status === "not_affected" && (!JUSTIFICATIONS.has(statement.justification) || !statement.impact_statement)) ||
    (statement.status === "affected" && !statement.action_statement)
  ) {
    throw new Error(`${ERR_VALIDATION}: generated OpenVEX statement does not satisfy OpenVEX 0.2.0 requirements`);
  }
}

function isAbsoluteHttpsUrl(value) {
  try {
    return new URL(value).protocol === "https:";
  } catch {
    return false;
  }
}

function statusCode(error) {
  return typeof error === "object" && error !== null && "status" in error ? error.status : "unknown";
}

/** @type {import("./types/handler-factory").HandlerFactoryFunction} */
async function main(config = {}) {
  const staged = isStagedMode(config);
  const githubClient = staged ? null : await createAuthenticatedGitHubClient(config);
  const configuredMax = Number(config.max ?? 1);
  if (!Number.isSafeInteger(configuredMax) || (configuredMax !== -1 && configuredMax < 1)) {
    throw new Error(`${ERR_CONFIG}: create_openvex max must be a positive integer or -1`);
  }
  const max = configuredMax === -1 ? Infinity : configuredMax;
  let processedCount = 0;

  return async function handleCreateOpenVEX(message) {
    if (processedCount >= max) {
      return { success: false, skipped: true, reasonCode: "MAX_COUNT_REACHED", error: `Max count of ${max} reached` };
    }
    const payload = validateStatement(message);
    const timestamp = new Date().toISOString();
    const filePath = `vex/${safeSlug(payload.vulnerability)}-${timestamp.replace(/[-:.]/g, "")}-${crypto.randomBytes(6).toString("hex")}.json`;
    const serverUrl = process.env.GITHUB_SERVER_URL || "https://github.com";
    const document = buildDocument(payload, context.repo, serverUrl, filePath, timestamp);
    validateDocument(document);
    const request = {
      repository: `${context.repo.owner}/${context.repo.repo}`,
      base: context.payload.repository?.default_branch || "(repository default branch)",
      path: filePath,
      document,
      draft: true,
    };
    processedCount++;

    if (staged) {
      await previewSecurityAdvisory("OpenVEX Draft Pull Request", "This OpenVEX 0.2.0 statement would be submitted in a draft pull request. A maintainer must review and merge it before publication.", request);
      return { success: true, staged: true };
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
        body: `## OpenVEX statement proposal\n\nThis draft contains an AI-assisted OpenVEX 0.2.0 statement. A maintainer must verify the supporting evidence and approve the change before merging. The statement is not published until merged.\n\nDocument: \`${filePath}\`\n\n> AI generated by [workflow run](${buildWorkflowRunUrl(context, context.repo)})`,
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
}

module.exports = { main, buildDocument, validateDocument, validateStatement };
