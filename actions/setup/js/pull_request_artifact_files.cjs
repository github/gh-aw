// @ts-check

const { isUtf8 } = require("node:buffer");
const path = require("node:path");
const { ERR_VALIDATION } = require("./error_codes.cjs");
const { readGuardedFile } = require("./symlink_guard.cjs");
const { artifactLimits, PNG_NAME, isAllowedArtifactType, maxPullRequestArtifacts, validateArtifactContent, validateArtifactAttachments, validateArtifactMessageSize } = require("./pull_request_artifact_limits.cjs");

/** @param {string} message */
function invalid(message) {
  return new Error(`${ERR_VALIDATION}: create_pull_request_artifact: ${message}`);
}

/**
 * Snapshot local inputs in the unprivileged MCP process. Never pass paths
 * to the publishing job, or offload large content to another local file.
 * @param {Record<string, any>} entry
 * @param {string} [root]
 * @param {Record<string, any>} [config]
 */
function resolvePullRequestArtifactFiles(entry, root = "/tmp/gh-aw/agent", config = {}) {
  const limits = artifactLimits(config);
  const { file, content, attachments = [], ...fields } = entry;
  if (Object.hasOwn(entry, "file") === Object.hasOwn(entry, "content")) throw invalid("provide exactly one of content or file");
  if (!Array.isArray(attachments) || attachments.length > limits.count) throw invalid(`expected at most ${limits.count} PNG attachments`);
  if (attachments.length && fields.artifact_type === "embedded_html") throw invalid("attachments require a generic Markdown report");

  /**
   * @param {unknown} name
   * @param {number} limit
   */
  function read(name, limit) {
    if (typeof name !== "string" || !/^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$/.test(name)) throw invalid("expected a basename in /tmp/gh-aw/agent/");
    if (limits.extensions && !limits.extensions.includes(path.extname(name).toLowerCase())) throw invalid("file extension not permitted by allowed-extensions");
    try {
      return readGuardedFile(path.join(root, name), limit);
    } catch {
      throw invalid(`cannot read file: use a regular file without links in /tmp/gh-aw/agent/ within the remaining ${limit} bytes`);
    }
  }

  let text = content;
  if (Object.hasOwn(entry, "file")) {
    const bytes = read(file, limits.size);
    if (!isUtf8(bytes)) throw invalid("file must contain UTF-8 text");
    text = bytes.toString("utf8");
  }
  validateArtifactContent(text, limits.size);
  let remaining = limits.bytes;
  const images = attachments.map(name => {
    if (typeof name !== "string" || !PNG_NAME.test(name)) throw invalid("attachments must be PNG basenames");
    const bytes = read(name, remaining);
    remaining -= bytes.length;
    return { name, data: bytes.toString("base64") };
  });
  validateArtifactAttachments(images, limits);
  const message = { ...fields, content: text, ...(images.length && { attachments: images }) };
  validateArtifactMessageSize(message);
  return message;
}

const INLINE_ARTIFACT_FIELDS = ["name", "artifact_type", "content", "file", "attachments"];

/**
 * Snapshot the `artifacts` of a create_pull_request call in the MCP process.
 * @param {unknown} artifacts
 * @param {Record<string, any>} [config] - create_pull_request handler config
 * @param {string} [root]
 */
function resolveCreatePullRequestArtifacts(artifacts, config = {}, root = "/tmp/gh-aw/agent") {
  const max = maxPullRequestArtifacts(config);
  const artifactPolicy = config.artifact_policy || {};
  if (!Array.isArray(artifacts)) throw new Error(`${ERR_VALIDATION}: create_pull_request: artifacts must be an array`);
  if (artifacts.length > max) {
    throw new Error(max === 0 ? `${ERR_VALIDATION}: create_pull_request: pull request artifacts are disabled by max-artifacts; omit artifacts` : `${ERR_VALIDATION}: create_pull_request: artifacts exceeds max-artifacts limit of ${max}`);
  }
  const names = new Set();
  return artifacts.map((artifact, index) => {
    if (!artifact || typeof artifact !== "object" || Array.isArray(artifact) || Object.keys(artifact).some(key => !INLINE_ARTIFACT_FIELDS.includes(key))) {
      throw new Error(`${ERR_VALIDATION}: create_pull_request: artifacts[${index}] accepts only ${INLINE_ARTIFACT_FIELDS.join(", ")}`);
    }
    if (typeof artifact.name !== "string" || !artifact.name.trim() || names.has(artifact.name)) throw new Error(`${ERR_VALIDATION}: create_pull_request: artifacts[${index}].name must be a distinct non-empty string`);
    names.add(artifact.name);
    if (!isAllowedArtifactType(artifact.artifact_type, artifactPolicy.allowed_types)) throw new Error(`${ERR_VALIDATION}: create_pull_request: artifacts[${index}].artifact_type is not allowed by the create-pull-request-artifact policy`);
    try {
      return resolvePullRequestArtifactFiles(artifact, root, artifactPolicy);
    } catch (error) {
      throw new Error(`${ERR_VALIDATION}: create_pull_request: artifacts[${index}]: ${String(error instanceof Error ? error.message : error).replace(/^(?:ERR_VALIDATION: )?(?:create_pull_request_artifact: )?/, "")}`);
    }
  });
}

module.exports = { resolvePullRequestArtifactFiles, resolveCreatePullRequestArtifacts };
