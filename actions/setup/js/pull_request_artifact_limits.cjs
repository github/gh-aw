// @ts-check

const { ERR_VALIDATION } = require("./error_codes.cjs");
const { isWellFormedUnicodeString } = require("./service_correlation.cjs");

const MAX_CONTENT_BYTES = 32 * 1024;
const MAX_ATTACHMENT_BYTES = 32 * 1024;
const MAX_ATTACHMENTS = 3;
const MAX_MESSAGE_BYTES = 64 * 1024;
const PNG_NAME = /^[A-Za-z0-9][A-Za-z0-9_-]{0,95}\.png$/;
const PNG_SIGNATURE = Buffer.from("89504e470d0a1a0a", "hex");

function isAllowedArtifactType(type = "generic", allowed = ["generic", "embedded_html"]) {
  return (type === "generic" || type === "embedded_html") && Array.isArray(allowed) && allowed.includes(type);
}

/** @param {unknown} content */
function validateArtifactContent(content) {
  if (typeof content !== "string" || !content.trim() || content.includes("\0") || Buffer.byteLength(content) > MAX_CONTENT_BYTES || !isWellFormedUnicodeString(content)) {
    throw new Error(`${ERR_VALIDATION}: content must be non-empty UTF-8 text of at most 32 KiB`);
  }
}

/**
 * Validate the wire representation, not the agent's local file references.
 * @param {unknown} attachments
 * @returns {Map<string, Buffer>}
 */
function validateArtifactAttachments(attachments = []) {
  if (!Array.isArray(attachments) || attachments.length > MAX_ATTACHMENTS) throw new Error(`${ERR_VALIDATION}: expected at most three PNG attachments`);
  const images = new Map();
  let remaining = MAX_ATTACHMENT_BYTES;
  for (const item of attachments) {
    const { name, data } = item ?? {};
    if (typeof name !== "string" || !PNG_NAME.test(name) || images.has(name) || typeof data !== "string" || Object.keys(item).length !== 2 || data.length > Math.ceil(remaining / 3) * 4) {
      throw new Error(`${ERR_VALIDATION}: expected distinct named PNG attachments totaling at most 32 KiB`);
    }
    const bytes = Buffer.from(data, "base64");
    remaining -= bytes.length;
    if (remaining < 0 || bytes.toString("base64") !== data || !bytes.subarray(0, PNG_SIGNATURE.length).equals(PNG_SIGNATURE)) {
      throw new Error(`${ERR_VALIDATION}: expected base64 PNG data totaling at most 32 KiB`);
    }
    images.set(name, bytes);
  }
  return images;
}

/** @param {object} message */
function validateArtifactMessageSize(message) {
  if (Buffer.byteLength(JSON.stringify(message)) + 1 > MAX_MESSAGE_BYTES) throw new Error(`${ERR_VALIDATION}: serialized artifact including attachments must fit within 64 KiB`);
}

module.exports = { MAX_CONTENT_BYTES, MAX_ATTACHMENT_BYTES, MAX_ATTACHMENTS, MAX_MESSAGE_BYTES, PNG_NAME, isAllowedArtifactType, validateArtifactContent, validateArtifactAttachments, validateArtifactMessageSize };
