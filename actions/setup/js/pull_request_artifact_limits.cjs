// @ts-check

const { ERR_VALIDATION } = require("./error_codes.cjs");
const { isWellFormedUnicodeString } = require("./service_correlation.cjs");

const MAX_CONTENT_BYTES = 32 * 1024;
const DEFAULT_MAX_AGGREGATE_ATTACHMENT_BYTES = 32 * 1024;
const MAX_ATTACHMENT_BYTES = 512 * 1024;
const MAX_AGGREGATE_ATTACHMENT_BYTES = 1024 * 1024;
const MAX_ATTACHMENTS = 3;
const MAX_MESSAGE_BYTES = 1024 * 1024;
const DEFAULT_MAX_CREATE_PULL_REQUEST_ARTIFACTS = 0;
const PNG_NAME = /^[A-Za-z0-9][A-Za-z0-9_-]{0,95}\.png$/i;
const PNG_SIGNATURE = Buffer.from("89504e470d0a1a0a", "hex");

/** @param {Record<string, any>} config */
function artifactLimits(config) {
  const { max_size: size = MAX_CONTENT_BYTES, max_attachments_size: bytes = DEFAULT_MAX_AGGREGATE_ATTACHMENT_BYTES, allowed_extensions: extensions } = config;
  if (!Number.isSafeInteger(size) || size < 1 || size > MAX_CONTENT_BYTES || !Number.isSafeInteger(bytes) || bytes < 1 || bytes > MAX_AGGREGATE_ATTACHMENT_BYTES)
    throw new Error(`${ERR_VALIDATION}: invalid PR artifact size or attachment limits`);
  if (extensions !== undefined && (!Array.isArray(extensions) || !extensions.length || extensions.some(ext => typeof ext !== "string" || !/^\.[a-z0-9][a-z0-9_-]{0,126}$/.test(ext))))
    throw new Error(`${ERR_VALIDATION}: invalid PR artifact allowed-extensions`);
  return { size, bytes, extensions, count: MAX_ATTACHMENTS };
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
 * Validate native image bytes, not the agent's local file references.
 * @param {unknown} attachments
 * @param {ReturnType<typeof artifactLimits>} limits
 * @returns {Map<string, Buffer>}
 */
function validateArtifactAttachments(attachments, limits) {
  if (!Array.isArray(attachments)) throw new Error(`${ERR_VALIDATION}: expected PNG attachments as an array`);
  if (attachments.length > limits.count) throw new Error(`${ERR_VALIDATION}: expected at most ${limits.count} PNG attachments`);
  if (attachments.length > 0 && limits.extensions && !limits.extensions.includes(".png")) {
    throw new Error(`${ERR_VALIDATION}: PNG attachments are not permitted by allowed-extensions`);
  }
  const images = new Map();
  let remaining = limits.bytes;
  for (const item of attachments) {
    const { name, data } = item ?? {};
    if (typeof name !== "string" || !PNG_NAME.test(name) || images.has(name) || !Buffer.isBuffer(data) || Object.keys(item).length !== 2 || data.length > Math.min(remaining, MAX_ATTACHMENT_BYTES)) {
      throw new Error(`${ERR_VALIDATION}: expected distinct PNG attachments of at most ${MAX_ATTACHMENT_BYTES} bytes each, totaling at most ${limits.bytes} bytes`);
    }
    const bytes = data;
    remaining -= bytes.length;
    if (remaining < 0 || bytes.length > MAX_ATTACHMENT_BYTES || !bytes.subarray(0, PNG_SIGNATURE.length).equals(PNG_SIGNATURE)) {
      throw new Error(`${ERR_VALIDATION}: expected PNG data of at most ${MAX_ATTACHMENT_BYTES} bytes each, totaling at most ${limits.bytes} bytes`);
    }
    images.set(name, bytes);
  }
  return images;
}

/**
 * Project images to the exact reference shape used by collection while retaining
 * the raw-byte budget across every artifact in the output.
 * @param {any[]} items
 */
function projectArtifactImages(items) {
  let total = 0;
  function project(artifact) {
    if (!Array.isArray(artifact?.attachments)) return artifact;
    return {
      ...artifact,
      attachments: artifact.attachments.map(item => {
        if (!item || typeof item !== "object" || typeof item.name !== "string") return item;
        const validBuffer = Buffer.isBuffer(item.data) && Object.keys(item).length === 2;
        const validReference = typeof item._issue_pr_image_ref === "string" && typeof item._issue_pr_image_sha256 === "string";
        if (!validBuffer && !validReference) return item;
        const bytes = validBuffer ? item.data.length : item._issue_pr_image_bytes;
        if (!Number.isSafeInteger(bytes) || bytes < 0) return item;
        if (bytes > MAX_ATTACHMENT_BYTES) throw new Error(`${ERR_VALIDATION}: PNG image exceeds ${MAX_ATTACHMENT_BYTES} bytes; resize or compress it and retry`);
        const remaining = MAX_AGGREGATE_ATTACHMENT_BYTES - total;
        if (bytes > remaining) {
          throw new Error(`${ERR_VALIDATION}: PNG attachment ${item.name} is ${bytes} bytes; ${remaining} bytes remain of the ${MAX_AGGREGATE_ATTACHMENT_BYTES}-byte aggregate budget. Resize or compress images and retry`);
        }
        total += bytes;
        if (validReference) return item;
        return { name: item.name, _issue_pr_image_ref: `aw_pr_image_${"0".repeat(24)}`, _issue_pr_image_sha256: "0".repeat(64), _issue_pr_image_bytes: bytes };
      }),
    };
  }
  return items.map(item => {
    const type = typeof item?.type === "string" ? item.type.replace(/-/g, "_") : "";
    if (type === "create_pull_request_artifact") return project(item);
    if (type === "create_pull_request" && Array.isArray(item.artifacts)) return { ...item, artifacts: item.artifacts.map(project) };
    return item;
  });
}

/** @param {object} message */
function validateArtifactMessageSize(message) {
  const [projected] = projectArtifactImages([{ ...message, type: "create_pull_request_artifact" }]);
  if (Buffer.byteLength(JSON.stringify(projected)) + 1 > MAX_MESSAGE_BYTES) throw new Error(`${ERR_VALIDATION}: serialized artifact metadata must fit within 1 MiB`);
}

module.exports = {
  artifactLimits,
  DEFAULT_MAX_CREATE_PULL_REQUEST_ARTIFACTS,
  MAX_ATTACHMENT_BYTES,
  MAX_AGGREGATE_ATTACHMENT_BYTES,
  MAX_MESSAGE_BYTES,
  PNG_NAME,
  isAllowedArtifactType,
  maxPullRequestArtifacts,
  validateArtifactContent,
  validateArtifactAttachments,
  validateArtifactMessageSize,
  projectArtifactImages,
};
