// @ts-check
// @safe-outputs-exempt SEC-004 — body is an OAuth token exchange payload, not GitHub content.
/**
 * Exchange a GitHub OIDC assertion for an Azure Monitor ingestion token.
 *
 * GH_AW_OTLP_AZURE_TENANT_ID and GH_AW_OTLP_AZURE_CLIENT_ID are Entra UUIDs.
 * GH_AW_OTLP_AZURE_CLOUD defaults to public and determines the Monitor scope.
 * GH_AW_OTLP_WIF_AUDIENCE defaults to api://AzureADTokenExchange.
 * GH_AW_OTLP_ENDPOINTS must contain only approved destinations.
 */

const CLOUDS = {
  public: { authority: "login.microsoftonline.com", monitor: "monitor.azure.com" },
  usgovernment: { authority: "login.microsoftonline.us", monitor: "monitor.azure.us" },
  china: { authority: "login.chinacloudapi.cn", monitor: "monitor.azure.cn" },
};
const DEFAULT_AUDIENCE = "api://AzureADTokenExchange";
const UUID = /^[0-9a-f]{8}-(?:[0-9a-f]{4}-){3}[0-9a-f]{12}$/iu;
const BEARER = /^[A-Za-z0-9._~+/-]+=*$/u;
const childProcess = require("node:child_process");
const crypto = require("node:crypto");
const failure = reason => new Error(`Azure Monitor workload identity unavailable: ${reason}`);
const validToken = value => typeof value === "string" && value.length > 0 && value.length <= 16384 && BEARER.test(value);

/** @param {unknown} value @param {string} monitor @param {string} setting */
function validateEndpoint(value, monitor, setting) {
  const invalid = () => failure(`${setting} must be an HTTPS Azure Monitor ingestion URL or HTTP(S) loopback URL`);
  if (typeof value !== "string" || value.length > 8192 || /[\s\\#\x00-\x1f\x7f]/u.test(value)) throw invalid();
  let url;
  try {
    url = new URL(value);
  } catch {
    throw invalid();
  }
  if (url.username || url.password || url.hash) throw invalid();
  // Do not accept URL parser aliases such as 127.1, hexadecimal IPs, or empty
  // userinfo: the original authority must spell out the permitted host.
  const authority = value.match(/^https?:\/\/([^/?#]+)/iu)?.[1];
  if (!authority || authority.includes("@")) throw invalid();
  const loopback = /^(?:localhost|127\.0\.0\.1|\[::1\])(?::[0-9]+)?$/iu.test(authority);
  if (loopback && (url.protocol === "http:" || url.protocol === "https:")) return;
  const suffix = `.ingest.${monitor}`;
  if (url.protocol !== "https:" || url.port || !url.hostname.endsWith(suffix)) throw invalid();
  const prefix = url.hostname.slice(0, -suffix.length);
  if (!prefix || !prefix.split(".").every(label => /^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$/u.test(label))) throw invalid();
  if (!/^[a-z0-9.-]+(?::443)?$/iu.test(authority)) throw invalid();
}

function azureLogsURL(endpoint) {
  const query = endpoint.indexOf("?");
  const base = (query < 0 ? endpoint : endpoint.slice(0, query)).replace(/\/+$/, "").replace(/\/v1\/(?:traces|logs|metrics)$/, "");
  const suffix = query < 0 ? "" : endpoint.slice(query);
  if (!/\/streams\/Microsoft-OTLP-(?:Traces|Logs|Metrics)\/otlp$/.test(base)) return null;
  return base.replace(/\/streams\/Microsoft-OTLP-(?:Traces|Logs|Metrics)\/otlp$/, "/streams/Microsoft-OTLP-Logs/otlp/v1/logs") + suffix;
}

function configuration(env) {
  const cloud = (env.GH_AW_OTLP_AZURE_CLOUD || "").trim().toLowerCase() || "public";
  if (!Object.hasOwn(CLOUDS, cloud)) throw failure("GH_AW_OTLP_AZURE_CLOUD must be public, usgovernment, or china");
  const { authority, monitor } = CLOUDS[cloud];
  const tenant = env.GH_AW_OTLP_AZURE_TENANT_ID;
  const client = env.GH_AW_OTLP_AZURE_CLIENT_ID;
  const scope = `https://${monitor}/.default`;
  const audience = env.GH_AW_OTLP_WIF_AUDIENCE || DEFAULT_AUDIENCE;
  const ignoreMissing = (env.GH_AW_OTLP_IF_MISSING || "").trim().toLowerCase() === "ignore";
  let endpoints;
  try {
    endpoints = JSON.parse(env.GH_AW_OTLP_ENDPOINTS || (ignoreMissing ? "[]" : ""));
  } catch {
    throw failure("GH_AW_OTLP_ENDPOINTS must be a JSON array");
  }
  if (!Array.isArray(endpoints)) throw failure("GH_AW_OTLP_ENDPOINTS must be a JSON array");
  const configured = [];
  for (const [index, endpoint] of endpoints.entries()) {
    const setting = `GH_AW_OTLP_ENDPOINTS[${index}]`;
    if (!endpoint || typeof endpoint !== "object" || Array.isArray(endpoint)) throw failure(`${setting} must be an object`);
    const missing = typeof endpoint.url === "string" && !endpoint.url.trim();
    if (missing && ignoreMissing) {
      if (Object.hasOwn(endpoint, "metrics_url") && endpoint.metrics_url !== "") validateEndpoint(endpoint.metrics_url, monitor, `${setting}.metrics_url`);
      continue;
    }
    validateEndpoint(endpoint.url, monitor, `${setting}.url`);
    if (Object.hasOwn(endpoint, "metrics_url") && endpoint.metrics_url !== "") validateEndpoint(endpoint.metrics_url, monitor, `${setting}.metrics_url`);
    configured.push(endpoint);
  }
  /** @type {Array<[string, string[]]>} */
  const overrides = [
    ["OTEL_EXPORTER_OTLP_ENDPOINT", configured.slice(0, 1).map(endpoint => endpoint.url)],
    ["OTEL_EXPORTER_OTLP_TRACES_ENDPOINT", configured.map(endpoint => endpoint.url)],
    ["OTEL_EXPORTER_OTLP_LOGS_ENDPOINT", configured.flatMap(endpoint => [endpoint.url, azureLogsURL(endpoint.url)])],
    ["OTEL_EXPORTER_OTLP_METRICS_ENDPOINT", configured.flatMap(endpoint => [endpoint.url, endpoint.metrics_url])],
    ["GH_AW_OTLP_METRICS_ENDPOINT", configured.flatMap(endpoint => [endpoint.url, endpoint.metrics_url])],
  ];
  for (const [name, allowed] of overrides) {
    const value = env[name];
    if (!value) continue;
    validateEndpoint(value, monitor, name);
    if (!allowed.includes(value)) throw failure(`${name} does not match a configured destination`);
  }
  if (configured.length === 0) {
    if (ignoreMissing) return null;
    throw failure("GH_AW_OTLP_ENDPOINTS has no destination");
  }
  if (!UUID.test(tenant || "")) throw failure("GH_AW_OTLP_AZURE_TENANT_ID must be a UUID");
  if (!UUID.test(client || "")) throw failure("GH_AW_OTLP_AZURE_CLIENT_ID must be a UUID");
  if (audience.length > 2048 || /[\s\x00-\x1f\x7f]/u.test(audience)) throw failure("GH_AW_OTLP_WIF_AUDIENCE is invalid");
  return { cloud, authority, tenant, client, scope, audience };
}

async function exchange(url, body) {
  if (process.env.HTTPS_PROXY || process.env.https_proxy || process.env.ALL_PROXY || process.env.all_proxy) {
    // curl honors NO_PROXY and reads credentials only from stdin. Never load curlrc or follow redirects.
    const result = childProcess.spawnSync(
      "curl",
      [
        "--disable",
        "--silent",
        "--show-error",
        "--proto",
        "=https",
        "--max-time",
        "30",
        "--max-filesize",
        "65536",
        "--request",
        "POST",
        "--header",
        "Content-Type: application/x-www-form-urlencoded",
        "--data-binary",
        "@-",
        "--write-out",
        "\n%{http_code}",
        "--",
        url,
      ],
      {
        input: body.toString(),
        encoding: "utf8",
        maxBuffer: 65536 + 4,
        timeout: 31_000,
      }
    );
    if (result.error || result.status !== 0 || !/\n[1-5]\d{2}$/.test(result.stdout || "")) throw failure("Entra request failed; check connectivity and proxy settings");
    const status = Number(result.stdout.slice(-3));
    if (status < 200 || status >= 300) throw failure(`Entra returned HTTP ${status}`);
    const responseBody = result.stdout.slice(0, -4);
    if (Buffer.byteLength(responseBody) > 65536) throw failure("Entra response exceeded the size limit");
    return responseBody;
  }
  let response;
  try {
    response = await fetch(url, { method: "POST", body, redirect: "error", credentials: "omit", cache: "no-store", signal: AbortSignal.timeout(30_000) });
  } catch {
    throw failure("Entra request failed; check connectivity and proxy settings");
  }
  if (response.redirected) throw failure("Entra redirect refused");
  if (!response.ok) throw failure(`Entra returned HTTP ${Number.isInteger(response.status) && response.status >= 100 && response.status <= 599 ? response.status : "error"}`);
  if (!response.body) throw failure("Entra response body is missing");
  const chunks = [];
  let size = 0;
  try {
    for await (const chunk of response.body) {
      size += chunk.length;
      if (size > 65536) throw failure("Entra response exceeded the size limit");
      chunks.push(chunk);
    }
  } catch (error) {
    if (size > 65536) throw failure("Entra response exceeded the size limit");
    throw failure("Entra response could not be read");
  }
  return Buffer.concat(chunks).toString("utf8");
}

/**
 * Exchange a GitHub OIDC assertion for an Entra access token.
 * @param {{ authority: string, tenant: string, client: string, scope: string }} config
 * @param {string} assertion
 * @param {(secret: string) => void} mask - Called with the access token before it is returned.
 * @returns {Promise<{ accessToken: string, expiresOn: number }>} expiresOn is epoch seconds, or 0 when unknown.
 */
async function requestAccessToken(config, assertion, mask) {
  const { authority, tenant, client, scope } = config;
  const body = new URLSearchParams({
    client_id: client,
    scope,
    grant_type: "client_credentials",
    client_assertion_type: "urn:ietf:params:oauth:client-assertion-type:jwt-bearer",
    client_assertion: assertion,
  });
  const responseBody = await exchange(`https://${authority}/${tenant}/oauth2/v2.0/token`, body);
  let result;
  try {
    result = JSON.parse(responseBody);
  } catch {
    throw failure("Entra response is not valid JSON");
  }
  if (!validToken(result?.access_token)) throw failure("Entra response has an invalid access token");
  mask(result.access_token);
  if (typeof result.token_type !== "string" || result.token_type.toLowerCase() !== "bearer") throw failure("Entra response has an invalid token type");
  const expiresIn = Number(result.expires_in);
  const expiresOn = Number.isFinite(expiresIn) && expiresIn > 0 && expiresIn <= 86400 ? Math.floor(Date.now() / 1000) + Math.floor(expiresIn) : 0;
  return { accessToken: result.access_token, expiresOn };
}

async function main() {
  const config = configuration(process.env);
  if (!config) return;
  let assertion;
  try {
    assertion = await core.getIDToken(config.audience);
  } catch {
    throw failure("GitHub OIDC assertion request failed; check federation and job id-token permission");
  }
  if (!validToken(assertion)) throw failure("GitHub OIDC assertion is invalid");
  core.setSecret(assertion);

  const { accessToken, expiresOn } = await requestAccessToken(config, assertion, secret => core.setSecret(secret));
  core.setOutput("token", accessToken);
  // Non-secret metadata lets later exporters in this job refresh the token before it expires.
  if (typeof core.exportVariable === "function") {
    const tokenSha256 = crypto.createHash("sha256").update(accessToken).digest("hex");
    core.exportVariable("GH_AW_OTLP_AZURE_REFRESH", JSON.stringify({ tenant: config.tenant, client: config.client, cloud: config.cloud, audience: config.audience, expires_on: expiresOn, token_sha256: tokenSha256 }));
  }
  return accessToken;
}

if (typeof module !== "undefined" && module.exports) {
  module.exports = { main, exchange, configuration, requestAccessToken, validToken, failure };
}
