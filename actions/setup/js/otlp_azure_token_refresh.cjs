// @ts-check
"use strict";
require("./shim.cjs");

/**
 * otlp_azure_token_refresh.cjs
 *
 * Refreshes the Azure Monitor (Entra) access token used for OTLP export with
 * `observability.otlp.workload-identity.provider: azure`.
 *
 * The exchange step mints one token per job and exports non-secret refresh
 * metadata in GH_AW_OTLP_AZURE_REFRESH. Before each export, the bearer token in
 * the endpoint headers is replaced with a fresh one when it is within
 * REFRESH_SKEW_MS of expiry, and a 401 triggers one forced refresh.
 *
 * Only tokens minted by gh-aw are managed: user-supplied Authorization headers
 * are never touched. Refresh requires ACTIONS_ID_TOKEN_REQUEST_URL/TOKEN (the
 * job's `id-token: write` permission); without them, such as inside the agent
 * sandbox, the current token is used unchanged. Failures never throw; telemetry
 * is dropped instead of failing the workflow. Tokens are never logged.
 */

const crypto = require("crypto");
const { maskSecret } = require("./actions_secret_masking.cjs");
const { parseOTLPHeaders } = require("./otlp_header_helpers.cjs");

// Matches the default refresh offset of the Azure SDKs for .NET, Python and Go.
// Entra access tokens live at least 10 minutes (default 60-90), so the window
// never covers more than half a token's lifetime.
const REFRESH_SKEW_MS = 5 * 60 * 1000;
// Matches the Azure.Core (.NET) token refresh retry delay.
const FAILURE_COOLDOWN_MS = 30 * 1000;
const BEARER = /^\s*bearer\s+([A-Za-z0-9._~+/-]+=*)\s*$/i;
const HEX_SHA256 = /^[0-9a-f]{64}$/;

/**
 * @typedef {{ tenant: string, client: string, cloud: string, audience: string, expires_on: number, token_sha256: string }} RefreshMetadata
 */

/** @type {{ token: string, expiresOnMs: number, managed: Set<string>, inflight: Promise<boolean> | null, lastFailureMs: number, warned: boolean }} */
let state = newState();

function newState() {
  return { token: "", expiresOnMs: 0, managed: new Set(), inflight: null, lastFailureMs: 0, warned: false };
}

/** @param {string} value */
function sha256(value) {
  return crypto.createHash("sha256").update(value).digest("hex");
}

/**
 * @param {NodeJS.ProcessEnv} [env]
 * @returns {RefreshMetadata | null}
 */
function readRefreshMetadata(env = process.env) {
  const raw = env.GH_AW_OTLP_AZURE_REFRESH;
  if (!raw) return null;
  try {
    const parsed = JSON.parse(raw);
    if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) return null;
    for (const key of ["tenant", "client", "cloud", "audience", "token_sha256"]) {
      if (typeof parsed[key] !== "string") return null;
    }
    if (!HEX_SHA256.test(parsed.token_sha256)) return null;
    const expiresOn = Number(parsed.expires_on);
    return { ...parsed, expires_on: Number.isSafeInteger(expiresOn) && expiresOn > 0 ? expiresOn : 0 };
  } catch {
    return null;
  }
}

/**
 * @param {string} rawHeaders
 * @returns {string}
 */
function bearerToken(rawHeaders) {
  const headers = parseOTLPHeaders(rawHeaders);
  for (const [key, value] of Object.entries(headers)) {
    if (key.toLowerCase() !== "authorization") continue;
    return value.match(BEARER)?.[1] || "";
  }
  return "";
}

/**
 * Replace the bearer token only in Authorization pairs whose decoded value carries
 * `current`, re-serializing just those pairs. Other headers are left byte-for-byte.
 * @param {string} rawHeaders
 * @param {string} current - decoded token to replace
 * @param {string} next - replacement token (bearer token characters only)
 * @returns {string}
 */
function replaceBearerToken(rawHeaders, current, next) {
  return rawHeaders
    .split(",")
    .map(pair => {
      const eqIdx = pair.indexOf("=");
      if (eqIdx <= 0) return pair;
      try {
        const key = decodeURIComponent(pair.slice(0, eqIdx)).trim();
        if (key.toLowerCase() !== "authorization") return pair;
        if (decodeURIComponent(pair.slice(eqIdx + 1)).match(BEARER)?.[1] !== current) return pair;
      } catch {
        return pair;
      }
      const value = pair.slice(eqIdx + 1);
      // Keep the configured form when the token appears verbatim; otherwise it was percent-encoded.
      const verbatim = value.match(/^(\s*bearer\s+)(\S+)(\s*)$/i);
      return `${pair.slice(0, eqIdx)}=${verbatim?.[2] === current ? `${verbatim[1]}${next}${verbatim[3]}` : `Bearer%20${next}`}`;
    })
    .join(",");
}

/** @param {string} message */
function warnOnce(message) {
  if (state.warned) return;
  state.warned = true;
  core.warning(`[otlp] ${message}; continuing with the current token`);
}

/**
 * GET a URL with bounded time and response size, honoring proxies via curl.
 * Credentials are sent on stdin, never argv. Never blocks the event loop.
 * @param {string} url
 * @param {string} authorization
 * @returns {Promise<{ status: number, body: string }>}
 */
async function httpGet(url, authorization) {
  const { curlRequest, readBoundedBody } = require("./exchange_otlp_azure_workload_identity.cjs");
  if (process.env.HTTPS_PROXY || process.env.https_proxy || process.env.ALL_PROXY || process.env.all_proxy) {
    return curlRequest(url, ["--header", "@-", "--header", "Accept: application/json"], `Authorization: ${authorization}\n`);
  }
  let response;
  try {
    response = await fetch(url, { headers: { Authorization: authorization, Accept: "application/json" }, redirect: "error", credentials: "omit", cache: "no-store", signal: AbortSignal.timeout(30_000) });
  } catch (error) {
    throw new Error("request failed", { cause: error });
  }
  return { status: response.status, body: await readBoundedBody(response) };
}

/**
 * Request a GitHub Actions OIDC token for the given audience.
 * @param {string} audience
 * @returns {Promise<string>}
 */
async function requestGitHubOIDCToken(audience) {
  const requestURL = process.env.ACTIONS_ID_TOKEN_REQUEST_URL || "";
  const requestToken = process.env.ACTIONS_ID_TOKEN_REQUEST_TOKEN || "";
  if (!requestURL || !requestToken) throw new Error("GitHub OIDC request environment is unavailable in this step");
  let url;
  try {
    url = new URL(requestURL);
  } catch {
    throw new Error("ACTIONS_ID_TOKEN_REQUEST_URL is invalid");
  }
  if (url.protocol !== "https:" || url.username || url.password) throw new Error("ACTIONS_ID_TOKEN_REQUEST_URL is invalid");
  url.searchParams.set("audience", audience);
  let response;
  try {
    response = await httpGet(url.toString(), `Bearer ${requestToken}`);
  } catch {
    throw new Error("GitHub OIDC request failed");
  }
  if (response.status < 200 || response.status >= 300) throw new Error(`GitHub OIDC request returned HTTP ${response.status}`);
  let value;
  try {
    value = JSON.parse(response.body)?.value;
  } catch {
    throw new Error("GitHub OIDC response is not valid JSON");
  }
  return value;
}

/**
 * @param {RefreshMetadata} metadata
 * @returns {Promise<boolean>}
 */
async function refresh(metadata) {
  const exchange = require("./exchange_otlp_azure_workload_identity.cjs");
  try {
    const config = exchange.configuration({
      ...process.env,
      GH_AW_OTLP_AZURE_TENANT_ID: metadata.tenant,
      GH_AW_OTLP_AZURE_CLIENT_ID: metadata.client,
      GH_AW_OTLP_AZURE_CLOUD: metadata.cloud,
      GH_AW_OTLP_WIF_AUDIENCE: metadata.audience,
    });
    if (!config) throw new Error("no Azure Monitor destination is configured");
    const assertion = await requestGitHubOIDCToken(config.audience);
    if (!exchange.validToken(assertion)) throw new Error("GitHub OIDC assertion is invalid");
    maskSecret(assertion);
    const { accessToken, expiresOn } = await exchange.requestAccessToken(config, assertion, maskSecret);
    state.token = accessToken;
    state.expiresOnMs = expiresOn * 1000;
    state.managed.add(sha256(accessToken));
    state.lastFailureMs = 0;
    core.debug("[otlp] refreshed Azure Monitor access token");
    return true;
  } catch (error) {
    state.lastFailureMs = Date.now();
    const reason = error instanceof Error ? error.message.replace(/[\r\n]+/g, " ").slice(0, 300) : "unknown error";
    warnOnce(`Azure Monitor token refresh failed: ${reason}`);
    return false;
  }
}

/**
 * Run at most one refresh at a time; concurrent callers share the result.
 * @param {RefreshMetadata} metadata
 * @returns {Promise<boolean>}
 */
function refreshSingleFlight(metadata) {
  if (state.inflight) {
    core.debug("[otlp] waiting for an in-flight Azure Monitor token refresh");
    return state.inflight;
  }
  if (state.lastFailureMs && Date.now() - state.lastFailureMs < FAILURE_COOLDOWN_MS) {
    core.debug("[otlp] Azure Monitor token refresh is in cooldown");
    return Promise.resolve(false);
  }
  core.debug("[otlp] refreshing Azure Monitor access token");
  state.inflight = refresh(metadata).finally(() => {
    state.inflight = null;
  });
  return state.inflight;
}

/**
 * Return OTLP headers whose gh-aw-managed Azure bearer token is fresh.
 * Headers without a managed token are returned unchanged. Never throws.
 *
 * @param {string} rawHeaders - OTLP header string (key=value pairs separated by commas)
 * @param {{ forceRefresh?: boolean }} [options] - forceRefresh: the server rejected the token (HTTP 401)
 * @returns {Promise<{ headers: string, managed: boolean }>}
 */
async function resolveOTLPAuthorizationHeaders(rawHeaders, { forceRefresh = false } = {}) {
  const unchanged = { headers: rawHeaders, managed: false };
  try {
    if (!rawHeaders) return unchanged;
    const metadata = readRefreshMetadata();
    if (!metadata) return unchanged;
    const current = bearerToken(rawHeaders);
    if (!current) return unchanged;
    const currentHash = sha256(current);
    if (currentHash === metadata.token_sha256 && !state.managed.has(currentHash)) {
      state.managed.add(currentHash);
      if (!state.token) {
        state.token = current;
        state.expiresOnMs = metadata.expires_on * 1000;
      }
    }
    if (!state.managed.has(currentHash)) return unchanged;

    const stale = () => state.expiresOnMs > 0 && Date.now() >= state.expiresOnMs - REFRESH_SKEW_MS;
    // On 401, refresh unless a concurrent export already replaced the rejected token.
    const needsRefresh = forceRefresh ? state.token === current || stale() : stale();
    if (needsRefresh) core.debug(forceRefresh ? "[otlp] refreshing after Azure Monitor authorization failure" : "[otlp] Azure Monitor access token is near expiry");
    if (needsRefresh) await refreshSingleFlight(metadata);
    const headers = state.token && state.token !== current ? replaceBearerToken(rawHeaders, current, state.token) : rawHeaders;
    return { headers, managed: true };
  } catch {
    return unchanged;
  }
}

function resetForTests() {
  state = newState();
}

module.exports = { resolveOTLPAuthorizationHeaders, readRefreshMetadata, requestGitHubOIDCToken, REFRESH_SKEW_MS, FAILURE_COOLDOWN_MS, resetForTests };
