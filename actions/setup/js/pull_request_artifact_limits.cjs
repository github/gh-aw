// @ts-check

const { ERR_VALIDATION } = require("./error_codes.cjs");
const { isWellFormedUnicodeString } = require("./service_correlation.cjs");

const MAX_CONTENT_BYTES = 32 * 1024;
const MAX_ATTACHMENT_BYTES = 512 * 1024;
const MAX_ATTACHMENTS = 3;
const MAX_MESSAGE_BYTES = 1024 * 1024;
const DEFAULT_MAX_CREATE_PULL_REQUEST_ARTIFACTS = 0;
const PNG_NAME = /^[A-Za-z0-9][A-Za-z0-9_-]{0,95}\.png$/i;
const PNG_SIGNATURE = Buffer.from("89504e470d0a1a0a", "hex");

/** @param {Record<string, any>} config */
function artifactLimits(config) {
  const { max_size: size = MAX_CONTENT_BYTES, max_attachments: count = MAX_ATTACHMENTS, max_attachments_size: bytes = MAX_ATTACHMENT_BYTES, allowed_extensions: extensions } = config;
  if (!Number.isSafeInteger(size) || size < 1 || size > MAX_CONTENT_BYTES || !Number.isSafeInteger(bytes) || bytes < 1 || bytes > MAX_ATTACHMENT_BYTES || !Number.isSafeInteger(count) || count < 0 || count > MAX_ATTACHMENTS)
    throw new Error(`${ERR_VALIDATION}: invalid PR artifact size or attachment limits`);
  if (extensions !== undefined && (!Array.isArray(extensions) || !extensions.length || extensions.some(ext => typeof ext !== "string" || !/^\.[a-z0-9][a-z0-9_-]{0,126}$/.test(ext))))
    throw new Error(`${ERR_VALIDATION}: invalid PR artifact allowed-extensions`);
  return { size, bytes, count: extensions && !extensions.includes(".png") ? 0 : count, extensions };
}

/**
 * Per-pull-request artifact limit for create_pull_request; 0 disables artifacts.
 * @param {Record<string, any>} config
 */
function maxPullRequestArtifacts(config) {
  const max = config?.max_artifacts ?? DEFAULT_MAX_CREATE_PULL_REQUEST_ARTIFACTS;
  if (!Number.isSafeInteger(max) || max < 0) throw new Error(`${ERR_VALIDATION}: create_pull_request max-artifacts must be a non-negative integer`);
  return max;
}

function isAllowedArtifactType(type = "generic", allowed = ["generic", "embedded_html"]) {
  return (type === "generic" || type === "embedded_html") && Array.isArray(allowed) && allowed.includes(type);
}

/** @param {unknown} content */
function validateArtifactContent(content, size) {
  if (typeof content !== "string" || !content.trim() || content.includes("\0") || Buffer.byteLength(content) > size || !isWellFormedUnicodeString(content)) {
    throw new Error(`${ERR_VALIDATION}: content must be non-empty UTF-8 text of at most ${size} bytes`);
  }
}

/**
 * Validate the wire representation, not the agent's local file references.
 * @param {unknown} attachments
 * @param {ReturnType<typeof artifactLimits>} limits
 * @returns {Map<string, Buffer>}
 */
function validateArtifactAttachments(attachments, limits) {
  if (!Array.isArray(attachments) || attachments.length > limits.count) throw new Error(`${ERR_VALIDATION}: expected at most ${limits.count} PNG attachments`);
  const images = new Map();
  let remaining = limits.bytes;
  for (const item of attachments) {
    const { name, data } = item ?? {};
    if (typeof name !== "string" || !PNG_NAME.test(name) || images.has(name) || typeof data !== "string" || Object.keys(item).length !== 2 || data.length > Math.ceil(remaining / 3) * 4) {
      throw new Error(`${ERR_VALIDATION}: expected distinct named PNG attachments totaling at most ${limits.bytes} bytes`);
    }
    const bytes = Buffer.from(data, "base64");
    remaining -= bytes.length;
    if (remaining < 0 || bytes.toString("base64") !== data || !bytes.subarray(0, PNG_SIGNATURE.length).equals(PNG_SIGNATURE)) {
      throw new Error(`${ERR_VALIDATION}: expected base64 PNG data totaling at most ${limits.bytes} bytes`);
    }
    images.set(name, bytes);
  }
  return images;
}

/** @param {object} message */
function validateArtifactMessageSize(message) {
  if (Buffer.byteLength(JSON.stringify(message)) + 1 > MAX_MESSAGE_BYTES) throw new Error(`${ERR_VALIDATION}: serialized artifact including attachments must fit within 1 MiB`);
}

module.exports = { artifactLimits, DEFAULT_MAX_CREATE_PULL_REQUEST_ARTIFACTS, MAX_MESSAGE_BYTES, PNG_NAME, isAllowedArtifactType, maxPullRequestArtifacts, validateArtifactContent, validateArtifactAttachments, validateArtifactMessageSize };
