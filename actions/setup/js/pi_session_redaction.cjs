// @ts-check
"use strict";

const SESSION_PLACEHOLDER = "{{SESSION_DATA}}";

/** @param {string} payload */
function isRedactedPlaceholder(payload) {
  const seen = new Set();
  function matches(i, j) {
    const key = `${i}:${j}`;
    if (seen.has(key)) return false;
    seen.add(key);
    if (i === SESSION_PLACEHOLDER.length) return j === payload.length;
    if (SESSION_PLACEHOLDER[i] === payload[j] && matches(i + 1, j + 1)) return true;
    for (const marker of ["***REDACTED***", "***"]) {
      if (payload.slice(j, j + marker.length) === marker) {
        for (let end = i + 1; end <= SESSION_PLACEHOLDER.length; end++) {
          if (matches(end, j + marker.length)) return true;
        }
      }
    }
    return false;
  }
  return matches(0, 0);
}

/** @param {string} html @param {(text: string) => {content: string, redactionCount: number}} redact @param {boolean} [installedTemplate] */
function redactPiSessionHTML(html, redact, installedTemplate = false) {
  let redactionCount = 0;
  let matched = false;
  const content = html.replace(/(<script\b(?=[^>]*\bid\s*=\s*["']session-data["'])[^>]*>)([\s\S]*?)(<\/script\s*>)/gi, (whole, open, payload, close) => {
    matched = true;
    const encoded = payload.trim();
    // A redacted installed placeholder can contain only original characters and redaction markers.
    if (encoded === SESSION_PLACEHOLDER || (installedTemplate && isRedactedPlaceholder(encoded))) return whole;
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
