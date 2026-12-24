// @ts-check
/// <reference types="@actions/github-script" />

const { createHash, randomUUID } = require("node:crypto");
const { crc32 } = require("node:zlib");
const { GITHUB_API_VERSION } = require("./constants.cjs");
const { getErrorStatus, getErrorMessage } = require("./error_helpers.cjs");
const { createAuthenticatedGitHubClient } = require("./handler_auth.cjs");
const { resolveInvocationContext } = require("./invocation_context_helpers.cjs");
const { sanitizeIssueArtifacts } = require("./issue_artifacts.cjs");
const { artifactLimits, isAllowedArtifactType, validateArtifactContent, validateArtifactAttachments, validateArtifactMessageSize } = require("./pull_request_artifact_limits.cjs");
const { transformMarkdownLinkDestinations } = require("./report_markdown.cjs");
const { containsSensitiveContent, collectEnvironmentSecretValues } = require("./redact_secrets.cjs");
const { isExactRepoSlug, isSideRepoTarget } = require("./repo_helpers.cjs");
const { isStagedMode, resolveTarget } = require("./safe_output_helpers.cjs");
const { logStagedPreviewInfo } = require("./staged_preview.cjs");
const { rehydratePullRequestItemFromDisk } = require("./pull_request_artifact_image_staging.cjs");

const headers = { accept: "application/vnd.github+json", "X-GitHub-Api-Version": GITHUB_API_VERSION };

// Keep only the critical PNG chunks and palette transparency. In particular,
// never publish embedded text, EXIF, profiles, or trailing file data.
/** @param {Buffer} bytes */
function screenshot(bytes) {
  const parts = [bytes.subarray(0, 8)];
  let pixels = false;
  for (let start = 8; start + 12 <= bytes.length;) {
    const length = bytes.readUInt32BE(start);
    const end = start + 12 + length;
    const kind = bytes.toString("latin1", start + 4, start + 8);
    if (end > bytes.length || crc32(bytes.subarray(start + 4, end - 4)) !== bytes.readUInt32BE(end - 4)) return null;
    if ((start === 8) !== (kind === "IHDR")) return null;
    if (kind === "IHDR") {
      if (length !== 13) return null;
      const area = bytes.readUInt32BE(start + 8) * bytes.readUInt32BE(start + 12);
      if (!area || area > 16777216) return null;
    }
    if (kind === "IDAT" && length) pixels = true;
    if (["IHDR", "IDAT", "PLTE", "tRNS", "IEND"].includes(kind)) parts.push(bytes.subarray(start, end));
    else if (!/^[a-z][a-zA-Z]{3}$/.test(kind)) return null;
    if (kind === "IEND") return pixels && !length && end === bytes.length ? Buffer.concat(parts) : null;
    start = end;
  }
  return null;
}

function prepareImages(attachments, body, secrets, limits) {
  const images = validateArtifactAttachments(attachments, limits);
  if (!images.size) return images;
  const referenced = new Set();
  transformMarkdownLinkDestinations(body, (destination, image) => {
    if (image) referenced.add(destination);
    return destination;
  });
  for (const [name, raw] of images) {
    if (!referenced.has(name) || containsSensitiveContent(name, secrets) || containsSensitiveContent(raw.toString("latin1"), secrets)) return null;
    const png = screenshot(raw);
    if (!png) return null;
    images.set(name, png);
  }
  return images;
}

// The preview uses a separate, single-file grant for Actions uploads, not
// multipart PUT. Never accept an upload origin from the request or response.
async function uploadImage(client, repositoryId, pullNumber, name, bytes) {
  const contentType = "image/png";
  const { data } = await client.request("POST /repositories/{repository_id}/pulls/{pull_number}/artifacts/attachment-uploads", {
    repository_id: repositoryId,
    pull_number: pullNumber,
    name,
    content_type: contentType,
    size: bytes.length,
    headers,
  });
  if (typeof data?.upload_token !== "string" || !data.upload_token) return null;
  core.setSecret(data.upload_token);
  const query = new URLSearchParams({ repository_id: String(repositoryId), name, content_type: contentType, upload_token: data.upload_token });
  core.setSecret(query.toString());
  const uploaded = await client.request(`POST https://uploads.github.com/user-attachments/assets?${query}`, {
    data: bytes,
    headers: { ...headers, "content-type": "application/octet-stream", "content-length": bytes.length },
    request: { redirect: "error" },
  });
  const url = uploaded.data?.url;
  return typeof url === "string" && /^https:\/\/github\.com\/user-attachments\/assets\/[a-f0-9-]+$/i.test(url) ? url : null;
}

function classify(error) {
  const status = getErrorStatus(error);
  const response = error?.response?.headers;
  if (status === 429 || (status === 403 && (response?.["retry-after"] || response?.["x-ratelimit-remaining"] === "0"))) return "rate_limited";
  if (status === 401 || status === 403) return "unauthorized";
  if (status === 404 || status === 410) return "not_found_or_preview_unavailable";
  if (status === 409) return "conflict";
  if (status === 400 || status === 422) return "rejected";
  return "api_unavailable";
}

function fingerprint(body) {
  return { size_bytes: Buffer.byteLength(body), sha256: createHash("sha256").update(body).digest("hex") };
}

/**
 * Publish one PR artifact. With `inline`, publish on an explicit PR and head
 * (e.g. a pull request created earlier in the same handler) using its client.
 * @param {Record<string, any>} message
 * @param {boolean} staged
 * @param {Record<string, any>} config
 * @param {{ pullNumber: number, headSha: string, client?: any }} [inline]
 */
async function publishPullRequestArtifact(message, staged, config, inline) {
  try {
    rehydratePullRequestItemFromDisk(message);
  } catch (error) {
    return { success: false, error: getErrorMessage(error) };
  }
  const { owner, repo } = context.repo;
  const repository = `${owner}/${repo}`;
  /** @type {Record<string, string | number>} */
  const artifact = {};
  function fail(errorClass, reason, uncertain = false) {
    const error = `create_pull_request_artifact: ${errorClass}: ${reason}`;
    Object.assign(artifact, { outcome: uncertain ? "indeterminate" : "failed", error_class: errorClass });
    core.warning(`${error} ${JSON.stringify(artifact)}`);
    return { success: false, error, artifact, ...(uncertain ? { operation_outcome: "indeterminate" } : {}) };
  }
  if (!isExactRepoSlug(context.repo) || ["..", "."].includes(repo) || isSideRepoTarget(repository) || (message.repo !== undefined && message.repo !== repository)) return fail("invalid_target", "Only the workflow repository is supported");
  artifact.repository = repository;
  if (process.env.GITHUB_SERVER_URL && process.env.GITHUB_SERVER_URL !== "https://github.com") return fail("unsupported_host", "PR artifacts require GitHub.com");
  let pullNumber;
  if (inline) {
    pullNumber = inline.pullNumber;
    if (!Number.isSafeInteger(pullNumber) || pullNumber < 1) return fail("invalid_target", "Expected the created pull request");
  } else {
    const number = message.pull_request_number;
    if (number !== undefined && (!Number.isSafeInteger(number) || number < 1)) return fail("invalid_target", "Expected a positive pull_request_number");
    const target = resolveTarget({ targetConfig: config.target || "triggering", item: { pull_request_number: number }, context, itemType: "create_pull_request_artifact" });
    if (!target.success) {
      if (target.shouldFail === false) return { success: false, skipped: true, reason: target.error, artifact: { ...artifact, outcome: "skipped" } };
      return fail("invalid_target", "Expected the configured pull request");
    }
    if (!Number.isSafeInteger(target.number) || !target.number || target.number < 1 || (number !== undefined && number !== target.number)) return fail("invalid_target", "Expected the configured pull request");
    pullNumber = target.number;
  }
  artifact.pull_request_number = pullNumber;
  const { eventPayload, eventRepo, workflowRepo } = resolveInvocationContext(context);
  if ([eventRepo, workflowRepo].some(source => `${source.owner}/${source.repo}`.toLowerCase() !== repository.toLowerCase())) return fail("invalid_target", "Cross-repository artifact publication is not supported");
  const pr = eventPayload.pull_request;
  const oid = inline ? inline.headSha : ((pr?.number === pullNumber ? pr.head?.sha : undefined) ?? message.head_sha);
  if (typeof oid !== "string" || !/^[0-9a-f]{40}([0-9a-f]{24})?$/.test(oid) || (message.head_sha !== undefined && message.head_sha !== oid)) return fail("invalid_commit", "Supply the evaluated head_sha; it must match the event head");
  artifact.commit_oid = oid;
  const { name, artifact_type: type = "generic", content, attachments = [] } = message;
  const secrets = collectEnvironmentSecretValues();
  if (typeof name !== "string" || name.length > 462 || Array.from(name).length > 231 || !/^[\p{L}\p{N}](?:[\p{L}\p{N}\p{M} ._-]*[\p{L}\p{N}\p{M}])?$/u.test(name) || /^\d+$/.test(name) || containsSensitiveContent(name, secrets))
    return fail("invalid_name", "Use a stable, nonnumeric artifact name of at most 231 characters");
  artifact.name = name;
  if (!isAllowedArtifactType(type, config.allowed_types)) return fail("invalid_type", "Artifact type not allowed");
  artifact.artifact_type = type;
  if (message.file !== undefined) return fail("invalid_content", "Files must be resolved by the MCP backend");
  let limits;
  try {
    limits = artifactLimits(config);
  } catch {
    return fail("limit", "Invalid artifact size, extension or attachment configuration");
  }
  try {
    validateArtifactMessageSize(message);
    validateArtifactContent(content, limits.size);
  } catch {
    return fail("invalid_content", `Expected nonblank UTF-8 up to ${limits.size} bytes and serialized input up to 1 MiB`);
  }
  if (containsSensitiveContent(content, secrets)) return fail("sensitive_content", "Remove sensitive data from the report");
  // The public API does not promise a particular iframe sandbox. Allow
  // declarative interaction only; reject active markup even inside backticks.
  const unsafeHTML = text => text.replace(/<\/?(?:details|summary|h[1-6]|p|pre|code|b|em|i|strong|ul|ol|li|table|thead|tbody|tr|td|th|br|hr|span|mark)>/gi, "").includes("<");
  if (type === "embedded_html" && (!Array.isArray(attachments) || attachments.length || unsafeHTML(content))) return fail("unsafe_html", "Use attribute-free report markup and details/summary; no scripts, resources or attachments");
  let body;
  try {
    // Protect escaped angle brackets from the sanitizer's entity decoding;
    // restore them only as inert HTML entities after all sanitization.
    const marker = `AWANGLE${randomUUID().replace(/-/g, "")}`;
    const escapedAngles = [];
    const protectedContent =
      type === "embedded_html"
        ? content.replace(/&(?:amp;)?(?:lt|gt);|&#(?:0*(?:60|62)|x0*(?:3c|3e));/gi, match => {
            escapedAngles.push(match);
            return `${marker}X${escapedAngles.length - 1}END`;
          })
        : content;
    [{ body }] = sanitizeIssueArtifacts([{ name, type, body: protectedContent }], { maxMentions: 0, maxBotMentions: 0 });
    body = body.replace(new RegExp(`${marker}X(\\d+)END`, "g"), (_, index) => escapedAngles[Number(index)]);
  } catch {
    return fail("invalid_content", "Report failed sanitization");
  }
  if (Buffer.byteLength(body) > limits.size || containsSensitiveContent(body, secrets) || (type === "embedded_html" && unsafeHTML(body))) return fail("invalid_content", "Sanitized report exceeds limits or contains unsafe data");
  Object.assign(artifact, fingerprint(body));
  let images;
  try {
    images = prepareImages(attachments, body, secrets, limits);
  } catch {
    return fail("invalid_attachment", `Expected at most ${limits.count} distinct PNG screenshots totaling at most ${limits.bytes} bytes`);
  }
  if (!images) return fail("invalid_attachment", "Use valid PNG screenshots referenced in Markdown images");
  const targetInfo = { repo: repository, number: pullNumber };
  if (staged) {
    artifact.outcome = "staged";
    logStagedPreviewInfo(`Would publish PR artifact ${JSON.stringify(artifact)}`);
    return { success: true, staged: true, target: targetInfo, artifact };
  }
  let writing = false;
  try {
    const client = inline?.client ?? (await createAuthenticatedGitHubClient(config));
    const readHead = async () => (await client.rest.pulls.get({ owner, repo, pull_number: pullNumber })).data;
    const sameRepo = current => {
      const base = current?.base?.repo?.full_name;
      const head = current?.head?.repo?.full_name;
      return typeof base === "string" && typeof head === "string" && base.toLowerCase() === repository.toLowerCase() && head.toLowerCase() === base.toLowerCase();
    };
    const current = await readHead();
    if (current.number !== pullNumber || current.head?.sha !== oid) return fail("stale_head", "Re-evaluate the current PR head");
    if (!sameRepo(current)) return fail("invalid_target", "PR head and base must be in the workflow repository");
    if (images.size) {
      const base = current.base?.repo;
      if (base?.full_name?.toLowerCase() !== repository.toLowerCase() || !Number.isSafeInteger(base.id) || base.id < 1) return fail("invalid_target", "Could not verify attachment repository");
      const urls = new Map();
      for (const [filename, bytes] of images) {
        const url = await uploadImage(client, base.id, pullNumber, filename, bytes);
        if (!url) return fail("upload_failed", "Invalid GitHub attachment response");
        urls.set(filename, url);
      }
      body = transformMarkdownLinkDestinations(body, (destination, image) => (image ? (urls.get(destination) ?? destination) : destination));
      Object.assign(artifact, fingerprint(body));
      if (Buffer.byteLength(body) > limits.size) return fail("invalid_content", `Report with attachment links exceeds ${limits.size} bytes`);
      const refreshed = await readHead();
      if (refreshed.number !== pullNumber || refreshed.head?.sha !== oid) return fail("stale_head", "PR changed during upload; re-evaluate the current head");
      if (!sameRepo(refreshed)) return fail("invalid_target", "PR head and base must be in the workflow repository");
    }
    // PUT by name is scoped to the caller. Never replay an ambiguous write:
    // another PUT could create an extra version.
    writing = true;
    const { data, status } = await client.request("PUT /repos/{owner}/{repo}/pulls/{pull_number}/artifacts/{identifier}", {
      owner,
      repo,
      pull_number: pullNumber,
      identifier: name,
      type,
      body,
      commit_oid: oid,
      headers,
      request: { retries: 0, redirect: "error" },
    });
    if (![200, 201].includes(status) || !Number.isSafeInteger(data?.number) || data.number < 1 || data.name !== name || data.type !== type || data.commit_oid !== oid)
      return fail("invalid_response", "Check the PR Artifacts tab before retrying", true);
    Object.assign(artifact, { identifier: data.number, outcome: status === 201 ? "created" : "versioned" });
    core.info(`PR artifact ${JSON.stringify(artifact)}`);
    return { success: true, artifact, target: targetInfo, url: `https://github.com/${repository}/pull/${pullNumber}/artifacts/${data.number}` };
  } catch (error) {
    const kind = classify(error);
    const uncertain = writing && kind === "api_unavailable";
    return fail(
      kind,
      uncertain ? "Check the PR Artifacts tab before retrying" : kind === "rate_limited" ? "Wait for GitHub's rate limit to reset before rerunning" : "Check PR access, preview availability and immutable artifact type",
      uncertain
    );
  }
}

/** @type {import("./types/handler-factory").HandlerFactoryFunction} */
async function main(config = {}) {
  const max = Number(config.max ?? 1);
  let attempts = 0;

  async function publish(message, staged) {
    if (!Number.isSafeInteger(max) || max < 1 || max > 5 || ++attempts > max) {
      const error = "create_pull_request_artifact: limit: Invalid or exhausted per-run artifact limit";
      const artifact = { outcome: "failed", error_class: "limit" };
      core.warning(`${error} ${JSON.stringify(artifact)}`);
      return { success: false, error, artifact };
    }
    return publishPullRequestArtifact(message, staged, config);
  }
  const handler = message => publish(message, isStagedMode(config));
  handler.validatePreview = message => publish(message, true);
  return handler;
}

module.exports = { main, publishPullRequestArtifact };
