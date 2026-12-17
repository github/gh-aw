// @ts-check
"use strict";

const SESSION_PLACEHOLDER = "{{SESSION_DATA}}";

/** @param {string} html @param {(text: string) => {content: string, redactionCount: number}} redact @param {boolean} [installedTemplate] */
function redactPiSessionHTML(html, redact, installedTemplate = false) {
  let redactionCount = 0;
  let matched = false;
  const content = html.replace(/(<[^>]*\bid\s*=\s*["']session-data["'][^>]*>)([\s\S]*?)(<\/[^>]+>)/gi, (whole, open, payload, close) => {
    matched = true;
    const isScript = /^<script\b/i.test(open) && /^<\/script\s*>$/i.test(close);
    const sourceOpen = open.replace(/^<[^/\s>]+/, "<script");
    const sourceClose = close.replace(/^<\/[^/\s>]+/, "</script");
    let redactedTag = false;
    if (installedTemplate && (sourceOpen !== open || sourceClose !== close)) {
      const redactedOpen = redact(sourceOpen);
      const redactedClose = redact(sourceClose);
      redactedTag = redactedOpen.content === open && redactedClose.content === close && (redactedOpen.redactionCount > 0 || redactedClose.redactionCount > 0);
    }
    if (!isScript && !redactedTag) throw new Error("Pi session export has a malformed session-data element");
    const encoded = payload.trim();
    const redactedPlaceholder = redact(SESSION_PLACEHOLDER);
    if (encoded === SESSION_PLACEHOLDER || (redactedPlaceholder.redactionCount > 0 && encoded === redactedPlaceholder.content)) return whole;
    if (!/^(?:[A-Za-z0-9+/]{4})*(?:[A-Za-z0-9+/]{2}==|[A-Za-z0-9+/]{3}=)?$/.test(encoded) || !encoded) throw new Error("Pi session export contains invalid base64 data");
    const bytes = Buffer.from(encoded, "base64");
    const decoded = bytes.toString("utf8");
    if (!Buffer.from(decoded, "utf8").equals(bytes)) throw new Error("Pi session export contains invalid UTF-8 data");
    const session = JSON.parse(decoded);
    const sanitize = value => {
      if (typeof value === "string") {
        const result = redact(value);
        redactionCount += result.redactionCount;
        return result.content;
      }
      if (Array.isArray(value)) return value.map(sanitize);
      if (value && typeof value === "object") return Object.fromEntries(Object.entries(value).map(([key, item]) => [sanitize(key), sanitize(item)]));
      return value;
    };
    return open + Buffer.from(JSON.stringify(sanitize(session)), "utf8").toString("base64") + close;
  });
  if (!matched && /\bid\s*=\s*["']session-data["']/i.test(html)) throw new Error("Pi session export has a malformed session-data element");
  return { content, redactionCount };
}

module.exports = { redactPiSessionHTML };
