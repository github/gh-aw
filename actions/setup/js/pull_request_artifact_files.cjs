// @ts-check

const { isUtf8 } = require("node:buffer");
const path = require("node:path");
const { ERR_VALIDATION } = require("./error_codes.cjs");
const { readGuardedFile } = require("./symlink_guard.cjs");
const { MAX_CONTENT_BYTES, MAX_ATTACHMENT_BYTES, MAX_ATTACHMENTS, PNG_NAME, validateArtifactContent, validateArtifactAttachments, validateArtifactMessageSize } = require("./pull_request_artifact_limits.cjs");

/** @param {string} message */
function invalid(message) {
  return new Error(`${ERR_VALIDATION}: create_pull_request_artifact: ${message}`);
}

/**
 * Snapshot local inputs in the unprivileged MCP process. Never pass paths
 * to the publishing job, or offload large content to another local file.
 * @param {Record<string, any>} entry
 * @param {string} [root]
 */
function resolvePullRequestArtifactFiles(entry, root = "/tmp/gh-aw/agent") {
  const { file, content, attachments = [], ...fields } = entry;
  if (Object.hasOwn(entry, "file") === Object.hasOwn(entry, "content")) throw invalid("provide exactly one of content or file");
  if (!Array.isArray(attachments) || attachments.length > MAX_ATTACHMENTS) throw invalid("attachments must be an array of up to three PNG basenames");
  if (attachments.length && fields.artifact_type === "embedded_html") throw invalid("attachments require a generic Markdown report");

  /**
   * @param {unknown} name
   * @param {number} limit
   */
  function read(name, limit) {
    if (typeof name !== "string" || !/^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$/.test(name)) throw invalid("expected a basename in /tmp/gh-aw/agent/");
    try {
      return readGuardedFile(path.join(root, name), limit);
    } catch {
      throw invalid("cannot read file: use regular files without links in /tmp/gh-aw/agent/ within the 32 KiB content and 32 KiB total attachment limits");
    }
  }

  let text = content;
  if (Object.hasOwn(entry, "file")) {
    const bytes = read(file, MAX_CONTENT_BYTES);
    if (!isUtf8(bytes)) throw invalid("file must contain UTF-8 text");
    text = bytes.toString("utf8");
  }
  validateArtifactContent(text);
  let remaining = MAX_ATTACHMENT_BYTES;
  const images = attachments.map(name => {
    if (typeof name !== "string" || !PNG_NAME.test(name)) throw invalid("attachments must be PNG basenames");
    const bytes = read(name, remaining);
    remaining -= bytes.length;
    return { name, data: bytes.toString("base64") };
  });
  validateArtifactAttachments(images);
  const message = { ...fields, content: text, ...(images.length && { attachments: images }) };
  validateArtifactMessageSize(message);
  return message;
}

module.exports = { resolvePullRequestArtifactFiles };
