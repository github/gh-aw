// @ts-check
"use strict";

const { collectEnvironmentSecretValues, redactDiagnosticSecrets } = require("./redact_secrets.cjs");

const MAX_PROVIDER_ERROR_LENGTH = 1000;

/**
 * Reduce provider errors to bounded, single-line diagnostics without exposing credentials.
 *
 * @param {unknown} value
 * @returns {string}
 */
function sanitizeProviderErrorMessage(value) {
  let message;
  if (value === undefined || value === null) {
    message = "";
  } else if (typeof value === "string") {
    message = value;
  } else {
    try {
      message = JSON.stringify(value);
    } catch {
      message = String(value);
    }
  }

  message = redactDiagnosticSecrets(message, collectEnvironmentSecretValues(), { replacement: "[REDACTED]" }).content.replace(/[\u0000-\u001f\u007f-\u009f]+/g, " ");
  if (message.length > MAX_PROVIDER_ERROR_LENGTH) {
    message = `${message.slice(0, MAX_PROVIDER_ERROR_LENGTH)}…`;
  }
  return message;
}

/**
 * Extract the HTTP status and response message from a Pi provider error.
 *
 * @param {unknown} value
 * @param {number|undefined} responseStatus
 * @returns {{ status?: number, message: string }}
 */
function getProviderErrorDetails(value, responseStatus) {
  const rawMessage = sanitizeProviderErrorMessage(value);
  const match = /^\s*(?:HTTP\s*)?(\d{3})(?::\s*|\s+)([\s\S]*)$/i.exec(rawMessage);
  const parsedStatus = match ? Number(match[1]) : undefined;
  return {
    ...(typeof responseStatus === "number" ? { status: responseStatus } : parsedStatus ? { status: parsedStatus } : {}),
    message: match ? match[2] : rawMessage,
  };
}

module.exports = { sanitizeProviderErrorMessage, getProviderErrorDetails };
