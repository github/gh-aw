// @ts-check
"use strict";

const fs = require("fs");
const { isIP } = require("net");

/**
 * Translate AWF domain rules into Copilot URL patterns. AWF includes subdomains
 * and both protocols unless restricted; Copilot requires separate approvals.
 * @param {unknown} domains
 * @param {{block?: boolean}} options
 * @returns {string[]}
 */
function domainURLPatterns(domains, { block = false } = {}) {
  if (domains === undefined) return [];
  if (!Array.isArray(domains)) throw new Error("AWF network domains must be an array");
  const patterns = new Set();
  for (const domain of domains) {
    if (typeof domain !== "string" || !domain.trim()) throw new Error("AWF network domain must be a non-empty string");
    let authority = domain.trim().toLowerCase().replace(/\/$/, "");
    const protocols = [];
    if (authority.startsWith("https://")) {
      protocols.push("https");
      authority = authority.slice(8);
    } else if (authority.startsWith("http://")) {
      protocols.push("http");
      authority = authority.slice(7);
    } else {
      protocols.push("http", "https");
    }
    // A global wildcard must never become an unrestricted URL approval.
    if (authority === "*") {
      if (block) throw new Error("Global AWF domain blocks cannot be translated to scoped Copilot URL permissions");
      throw new Error("Global AWF domain allows cannot be translated to scoped Copilot URL permissions");
    }
    let host = authority;
    let port = "";
    if (host.startsWith("[")) {
      const match = /^(\[[^\]]+\])(?::([0-9]+))?$/.exec(host);
      if (!match || isIP(match[1].slice(1, -1)) !== 6) throw new Error("Invalid AWF IPv6 domain rule");
      host = match[1];
      port = match[2] || "";
    } else if (isIP(host) === 6) {
      host = `[${host}]`;
    } else {
      const match = /^([^:]+)(?::([0-9]+))?$/.exec(host);
      if (!match) throw new Error("Invalid AWF domain rule");
      host = match[1].replace(/^\*\./, "").replace(/\.$/, "");
      port = match[2] || "";
      if (!host.split(".").every(label => /^[a-z0-9](?:[a-z0-9-]*[a-z0-9])?$/.test(label))) {
        throw new Error("Invalid AWF domain hostname");
      }
    }
    if (port && (Number(port) < 1 || Number(port) > 65535)) throw new Error("Invalid AWF domain port");
    const hosts = host.startsWith("[") || isIP(host) ? [host] : [host, `*.${host}`];
    for (const protocol of protocols) {
      for (const hostname of hosts) {
        patterns.add(`${protocol}://${hostname}${port ? `:${port}` : ""}`);
      }
    }
  }
  return [...patterns];
}

/**
 * The compiler copies the finalized config after expanding network_allowed.
 * Read it at startup, not at compilation, without changing shell permissions.
 * @param {{configPath: string, fallbackConfigPath?: string}} options
 * @returns {{allowDomains?: unknown, blockDomains?: unknown} | undefined}
 */
function readCopilotNetworkConfig({ configPath, fallbackConfigPath }) {
  let configContents;
  try {
    configContents = fs.readFileSync(configPath, "utf8");
  } catch (err) {
    const errAny = /** @type {any} */ err;
    if (!fallbackConfigPath || errAny?.code !== "ENOENT") {
      const readError = /** @type {Error} */ err;
      throw new Error(`Cannot read AWF config for Copilot URL approvals (${readError.message}); check the generated awf-config.json`);
    }
    try {
      configContents = fs.readFileSync(fallbackConfigPath, "utf8");
    } catch (fallbackErr) {
      const fallbackError = /** @type {Error} */ fallbackErr;
      throw new Error(`Cannot read AWF config for Copilot URL approvals (${fallbackError.message}); check the generated awf-config.json`);
    }
  }
  let config;
  try {
    config = JSON.parse(configContents);
  } catch (err) {
    const parseError = /** @type {Error} */ err;
    throw new Error(`Cannot parse AWF config for Copilot URL approvals (${parseError.message}); check the generated awf-config.json`);
  }
  if (!config || typeof config !== "object" || Array.isArray(config)) throw new Error("Invalid AWF config for Copilot URL approvals");
  const network = config.network;
  if (network === undefined) return undefined;
  if (!network || typeof network !== "object" || Array.isArray(network)) throw new Error("Invalid AWF network config for Copilot URL approvals");
  return network;
}

/**
 * @param {{allowDomains?: unknown, blockDomains?: unknown} | undefined} network
 * @returns {(url: unknown) => boolean}
 */
function buildCopilotURLChecker(network) {
  const allowed = domainURLPatterns(network?.allowDomains);
  const blocked = domainURLPatterns(network?.blockDomains, { block: true });
  return value => {
    if (typeof value !== "string") return false;
    let url;
    try {
      url = new URL(value);
    } catch {
      return false;
    }
    if (!["http:", "https:"].includes(url.protocol) || url.username || url.password) return false;
    const hostname = url.hostname.replace(/\.$/, "");
    const matches = /** @param {string} pattern */ pattern => {
      let rule;
      try {
        rule = new URL(pattern);
      } catch (err) {
        throw new Error("Invalid AWF domain rule for Copilot URL permissions", { cause: err });
      }
      const host = rule.hostname.replace(/^\*\./, "");
      const hostMatches = rule.hostname.startsWith("*.") ? hostname.endsWith(`.${host}`) : hostname === host;
      const port = pattern.match(/:(\d+)$/)?.[1];
      return url.protocol === rule.protocol && hostMatches && (!port || Number(url.port || (url.protocol === "https:" ? "443" : "80")) === Number(port));
    };
    if (blocked.some(matches)) return false;
    return ["localhost", "127.0.0.1", "[::1]"].includes(hostname) || allowed.some(matches);
  };
}

/**
 * @param {string[]} args
 * @param {{env?: NodeJS.ProcessEnv, sdkMode?: boolean, configPath: string, fallbackConfigPath?: string}} options
 * @returns {string[]}
 */
function addCopilotURLPermissions(args, { env = process.env, sdkMode = false, configPath, fallbackConfigPath }) {
  if (sdkMode || env.AWF_REFLECT_ENABLED !== "1") return args;
  const network = readCopilotNetworkConfig({ configPath, fallbackConfigPath });
  if (network === undefined) return args;
  const permissions = [];
  for (const pattern of domainURLPatterns(network.allowDomains)) permissions.push("--allow-url", pattern);
  for (const pattern of domainURLPatterns(network.blockDomains, { block: true })) permissions.push("--deny-url", pattern);
  // Keep any explicit CLI argument delimiter in its original role.
  const delimiter = args.indexOf("--");
  const split = delimiter < 0 ? args.length : delimiter;
  return [...args.slice(0, split), ...permissions, ...args.slice(split)];
}

module.exports = { domainURLPatterns, readCopilotNetworkConfig, buildCopilotURLChecker, addCopilotURLPermissions };
