// @ts-check
"use strict";

// GitHub host checks of work queue resources. Mirrors pkg/workqueue/protocol/host.go.

const { plainError, queueError } = require("./work_queue_codec.cjs");

const RESOURCE_HOST_PATTERN = /^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?)*$/;

/**
 * Parses an https URL with no credentials, port, query or fragment whose
 * lowercased host is a valid DNS name, or returns null. The host keeps its
 * original case; callers lowercase it.
 * @param {string} raw
 * @returns {{hostname: string, path: string} | null}
 */
function httpsAuthority(raw) {
  // Go url.Parse rejects ASCII control characters; ? and # are never allowed.
  if (typeof raw !== "string" || /[\x00-\x1f\x7f?#]/.test(raw) || !/^https:\/\//i.test(raw)) {
    return null;
  }
  const rest = raw.slice("https://".length);
  const slash = rest.indexOf("/");
  const authority = slash < 0 ? rest : rest.slice(0, slash);
  const path = slash < 0 ? "" : rest.slice(slash);
  // Go url.Parse rejects a malformed percent escape in the path.
  if (/%(?![0-9a-fA-F]{2})/.test(path)) {
    return null;
  }
  if (authority === "" || !RESOURCE_HOST_PATTERN.test(authority.toLowerCase())) {
    return null;
  }
  return { hostname: authority, path };
}

/**
 * The host of serverURL (default https://github.com), which must be a bare https origin.
 * @param {string} serverURL
 * @returns {string}
 */
function expectedGitHubHost(serverURL) {
  const server = httpsAuthority(serverURL || "https://github.com");
  if (!server || (server.path !== "" && server.path !== "/")) {
    throw plainError("Work queue requires a valid GITHUB_SERVER_URL");
  }
  return server.hostname.toLowerCase();
}

/**
 * Whether apiURL is served by the GitHub host of serverURL (the host itself or api.<host>).
 * @param {string} serverURL
 * @param {string} apiURL
 * @returns {boolean}
 */
function trustedGitHubAPIURL(serverURL, apiURL) {
  const host = expectedGitHubHost(serverURL);
  const api = httpsAuthority(apiURL);
  if (!api) {
    throw plainError("Work queue requires a valid GITHUB_API_URL");
  }
  const apiHost = api.hostname.toLowerCase();
  return apiHost === host || apiHost === `api.${host}`;
}

/**
 * The GitHub host of this process's GITHUB_SERVER_URL.
 * @returns {string}
 */
function expectedResourceHost() {
  try {
    return expectedGitHubHost(process.env.GITHUB_SERVER_URL || "");
  } catch {
    throw queueError("resource_invalid", "invalid GITHUB_SERVER_URL");
  }
}

module.exports = { RESOURCE_HOST_PATTERN, httpsAuthority, expectedGitHubHost, trustedGitHubAPIURL, expectedResourceHost };
