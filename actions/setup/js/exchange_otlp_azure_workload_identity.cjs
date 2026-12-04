// @ts-check
// @safe-outputs-exempt SEC-004 — body is an OAuth token exchange payload, not GitHub content.
/**
 * Exchange a GitHub OIDC assertion for an Azure Monitor ingestion token.
 *
 * GH_AW_OTLP_AZURE_TENANT_ID and GH_AW_OTLP_AZURE_CLIENT_ID are Entra UUIDs.
 * GH_AW_OTLP_AZURE_CLOUD defaults to public; GH_AW_OTLP_AZURE_SCOPE, when
 * supplied, must equal the selected cloud's Monitor scope.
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
const failure = () => new Error("Azure Monitor workload identity unavailable; check cloud, endpoints, federation, and job OIDC permission");
const validToken = value => typeof value === "string" && value.length > 0 && value.length <= 16384 && BEARER.test(value);

/** @param {unknown} value @param {string} monitor */
function validateEndpoint(value, monitor) {
  if (typeof value !== "string" || value.length > 8192 || /[\s\\#\x00-\x1f\x7f]/u.test(value)) throw failure();
  let url;
  try {
    url = new URL(value);
  } catch {
    throw failure();
  }
  if (url.username || url.password || url.hash) throw failure();
  // Do not accept URL parser aliases such as 127.1, hexadecimal IPs, or empty
  // userinfo: the original authority must spell out the permitted host.
  const authority = value.match(/^https?:\/\/([^/?#]+)/iu)?.[1];
  if (!authority || authority.includes("@")) throw failure();
  const loopback = /^(?:localhost|127\.0\.0\.1|\[::1\])(?::[0-9]+)?$/iu.test(authority);
  if (loopback && (url.protocol === "http:" || url.protocol === "https:")) return;
  const suffix = `.ingest.${monitor}`;
  if (url.protocol !== "https:" || url.port || !url.hostname.endsWith(suffix)) throw failure();
  const prefix = url.hostname.slice(0, -suffix.length);
  if (!prefix || !prefix.split(".").every(label => /^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$/u.test(label))) throw failure();
  if (!/^[a-z0-9.-]+(?::443)?$/iu.test(authority)) throw failure();
}

function configuration(env) {
  const cloud = (env.GH_AW_OTLP_AZURE_CLOUD || "").trim().toLowerCase() || "public";
  if (!Object.hasOwn(CLOUDS, cloud)) throw failure();
  const { authority, monitor } = CLOUDS[cloud];
  const tenant = env.GH_AW_OTLP_AZURE_TENANT_ID;
  const client = env.GH_AW_OTLP_AZURE_CLIENT_ID;
  const scope = `https://${monitor}/.default`;
  const configuredScope = (env.GH_AW_OTLP_AZURE_SCOPE || "").trim();
  const audience = env.GH_AW_OTLP_WIF_AUDIENCE || DEFAULT_AUDIENCE;
  if (!UUID.test(tenant || "") || !UUID.test(client || "") || (configuredScope && configuredScope.toLowerCase() !== scope)) throw failure();
  if (audience.length > 2048 || /[\s\x00-\x1f\x7f]/u.test(audience)) throw failure();
  let endpoints;
  try {
    endpoints = JSON.parse(env.GH_AW_OTLP_ENDPOINTS || "");
  } catch {
    throw failure();
  }
  if (!Array.isArray(endpoints) || endpoints.length === 0) throw failure();
  for (const endpoint of endpoints) {
    if (!endpoint || typeof endpoint !== "object" || Array.isArray(endpoint)) throw failure();
    validateEndpoint(endpoint.url, monitor);
    if (Object.hasOwn(endpoint, "metrics_url")) validateEndpoint(endpoint.metrics_url, monitor);
  }
  /** @type {Array<[string, string[]]>} */
  const overrides = [
    ["OTEL_EXPORTER_OTLP_ENDPOINT", [endpoints[0].url]],
    ["OTEL_EXPORTER_OTLP_TRACES_ENDPOINT", endpoints.map(endpoint => endpoint.url)],
    ["OTEL_EXPORTER_OTLP_LOGS_ENDPOINT", endpoints.map(endpoint => endpoint.url)],
    ["OTEL_EXPORTER_OTLP_METRICS_ENDPOINT", endpoints.flatMap(endpoint => [endpoint.url, endpoint.metrics_url])],
    ["GH_AW_OTLP_METRICS_ENDPOINT", endpoints.flatMap(endpoint => [endpoint.url, endpoint.metrics_url])],
  ];
  for (const [name, allowed] of overrides) {
    const value = env[name];
    if (!value) continue;
    validateEndpoint(value, monitor);
    if (!allowed.includes(value)) throw failure();
  }
  return { authority, tenant, client, scope, audience };
}

async function main() {
  const { authority, tenant, client, scope, audience } = configuration(process.env);
  let assertion;
  try {
    assertion = await core.getIDToken(audience);
  } catch {
    throw failure();
  }
  if (!validToken(assertion)) throw failure();
  core.setSecret(assertion);

  let response;
  try {
    response = await fetch(`https://${authority}/${tenant}/oauth2/v2.0/token`, {
      method: "POST",
      body: new URLSearchParams({
        client_id: client,
        scope,
        grant_type: "client_credentials",
        client_assertion_type: "urn:ietf:params:oauth:client-assertion-type:jwt-bearer",
        client_assertion: assertion,
      }),
      redirect: "error",
      credentials: "omit",
      cache: "no-store",
      signal: AbortSignal.timeout(30_000),
    });
    if (!response.ok || response.redirected || !response.body) throw failure();
    const chunks = [];
    let size = 0;
    for await (const chunk of response.body) {
      size += chunk.length;
      if (size > 64 * 1024) throw failure();
      chunks.push(chunk);
    }
    const result = JSON.parse(Buffer.concat(chunks).toString("utf8"));
    if (!validToken(result?.access_token)) throw failure();
    core.setSecret(result.access_token);
    if (typeof result.token_type !== "string" || result.token_type.toLowerCase() !== "bearer") throw failure();
    core.setOutput("token", result.access_token);
    return result.access_token;
  } catch {
    throw failure();
  }
}

if (typeof module !== "undefined" && module.exports) {
  module.exports = { main };
}
