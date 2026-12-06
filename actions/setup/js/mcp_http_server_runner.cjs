// @ts-check
/// <reference types="@actions/github-script" />

/**
 * Shared HTTP MCP Server Runner
 *
 * This module provides the common HTTP server lifecycle implementation shared
 * between mcp_scripts_mcp_server_http.cjs and safe_outputs_mcp_server_http.cjs.
 *
 * It handles:
 * - Rejection of requests carrying an Origin header
 * - GET /health endpoint
 * - API key authentication and bounded request body reads
 * - POST body parsing and JSON-RPC request routing
 * - Per-request error handling
 * - Bind error handling (EADDRINUSE, EACCES)
 * - Graceful shutdown on SIGINT / SIGTERM
 *
 * @module mcp_http_server_runner
 */

const http = require("http");
const net = require("net");
const os = require("os");
const { timingSafeEqual } = require("crypto");
const { createLogger } = require("./mcp_logger.cjs");
const { ERR_CONFIG } = require("./error_codes.cjs");

const MAX_REQUEST_BODY_BYTES = 1024 * 1024;
const REQUEST_BODY_TIMEOUT_MS = 30_000;

/**
 * @param {unknown} apiKey
 * @param {string} credentialName
 * @returns {string}
 */
function requireHttpApiKey(apiKey, credentialName) {
  if (typeof apiKey !== "string" || !apiKey.trim()) {
    throw new Error(`${ERR_CONFIG}: ${credentialName} must be set to a non-empty API key for HTTP MCP requests`);
  }
  return apiKey;
}

const LOOPBACK_HOST = "127.0.0.1";
const DOCKER_BRIDGE_INTERFACE = "docker0";

/**
 * Bridged clients resolve host.docker.internal to Docker's host-gateway. Listen
 * there and on loopback, never on LAN/public interfaces.
 * @param {NodeJS.Dict<os.NetworkInterfaceInfo[]>} [interfaces]
 * @param {string} [bridgeGateway]
 * @returns {string[]}
 */
function resolveListenHosts(interfaces = os.networkInterfaces(), bridgeGateway = process.env.GH_AW_MCP_SCRIPTS_DOCKER_GATEWAY) {
  if (bridgeGateway !== undefined) {
    if (!net.isIPv4(bridgeGateway) || bridgeGateway.startsWith("127.") || bridgeGateway === "0.0.0.0") {
      throw new Error(`${ERR_CONFIG}: Docker bridge gateway must be a non-loopback, concrete IPv4 address`);
    }
    return [LOOPBACK_HOST, bridgeGateway];
  }

  const bridgeHosts = (interfaces[DOCKER_BRIDGE_INTERFACE] || []).filter(info => info.family === "IPv4" && !info.internal).map(info => info.address);
  return [LOOPBACK_HOST, ...new Set(bridgeHosts.filter(host => host !== LOOPBACK_HOST))];
}

class RequestBodyError extends Error {
  /** @param {number} statusCode @param {string} message */
  constructor(statusCode, message) {
    super(message);
    this.statusCode = statusCode;
  }
}

/**
 * Bound the complete upload, not tool execution or idle gateway connections.
 * @param {http.IncomingMessage} req
 * @returns {Promise<Buffer>}
 */
function readRequestBody(req) {
  return new Promise((resolve, reject) => {
    /** @type {Buffer[]} */
    const chunks = [];
    let bytes = 0;
    const timer = setTimeout(() => fail(new RequestBodyError(408, "Request body timeout")), REQUEST_BODY_TIMEOUT_MS);
    function cleanup() {
      clearTimeout(timer);
      req.removeListener("data", onData);
      req.removeListener("end", onEnd);
      req.removeListener("error", onError);
      req.removeListener("aborted", onAborted);
    }
    /** @param {RequestBodyError} error */
    function fail(error) {
      cleanup();
      chunks.length = 0;
      req.pause();
      reject(error);
    }
    /** @param {Buffer} chunk */
    function onData(chunk) {
      bytes += chunk.length;
      if (bytes > MAX_REQUEST_BODY_BYTES) {
        fail(new RequestBodyError(413, "Request body too large"));
        return;
      }
      chunks.push(chunk);
    }
    function onEnd() {
      cleanup();
      resolve(Buffer.concat(chunks, bytes));
    }
    function onError() {
      fail(new RequestBodyError(400, "Failed to read request body"));
    }
    function onAborted() {
      fail(new RequestBodyError(400, "Request body aborted"));
    }
    req.on("data", onData);
    req.once("end", onEnd);
    req.once("error", onError);
    req.once("aborted", onAborted);
  });
}

/**
 * Start an HTTP server that routes MCP protocol requests to the given transport.
 *
 * @param {Object} options - Runner options
 * @param {any} options.transport - Connected MCPHTTPTransport instance
 * @param {number} options.port - Port to listen on
 * @param {Function} options.getHealthPayload - Zero-argument function that returns the JSON object for GET /health responses
 * @param {Object} options.logger - Logger instance (from mcp_logger.cjs createLogger)
 * @param {string} options.serverLabel - Human-readable label used in log messages (e.g. "MCP Scripts")
 * @param {string} options.apiKey - Required API key, sent verbatim in the Authorization header by the gateway
 * @param {Function} [options.configureServer] - Optional callback called with the http.Server instance before listen, useful for setting timeouts
 * @param {string[]} [options.listenHosts] - Addresses to bind; defaults to loopback plus the Docker bridge gateway
 * @returns {Promise<http.Server>} The started HTTP server
 */
async function runHttpServer(options) {
  const { transport, port, getHealthPayload, logger, serverLabel, configureServer } = options;
  const hosts = options.listenHosts ?? resolveListenHosts();
  if (!Array.isArray(hosts) || hosts.length === 0 || hosts.some(host => typeof host !== "string" || !net.isIPv4(host) || host === "0.0.0.0")) {
    throw new Error(`${ERR_CONFIG}: ${serverLabel} listen hosts must be concrete IPv4 addresses`);
  }
  const [primaryHost, ...bridgeHosts] = hosts;
  const expectedKey = Buffer.from(requireHttpApiKey(options.apiKey, `${serverLabel} API key`));

  /** @type {http.RequestListener} */
  const handleRequest = async (req, res) => {
    req.on("error", error => logger.debugError("HTTP request stream error: ", error));
    /** @param {number} statusCode @param {string} message */
    function rejectRequest(statusCode, message) {
      // Flush the error response, then close rather than draining an unbounded upload.
      req.pause();
      res.once("finish", () => req.destroy());
      res.writeHead(statusCode, { "Content-Type": "application/json", Connection: "close" });
      res.end(JSON.stringify({ error: message }));
    }

    // The default gateway configuration and runner health checks do not set Origin.
    if (req.headers.origin !== undefined) {
      rejectRequest(403, "Origin header not permitted on this endpoint");
      return;
    }

    // Handle GET /health endpoint for health checks
    if (req.method === "GET" && req.url === "/health") {
      res.writeHead(200, { "Content-Type": "application/json" });
      res.end(JSON.stringify(getHealthPayload()));
      return;
    }

    // Only handle POST requests for MCP protocol
    if (req.method !== "POST") {
      res.writeHead(405, { "Content-Type": "application/json" });
      res.end(JSON.stringify({ error: "Method not allowed" }));
      return;
    }

    const suppliedKey = Buffer.from(req.headers.authorization || "");
    if (suppliedKey.length !== expectedKey.length || !timingSafeEqual(suppliedKey, expectedKey)) {
      rejectRequest(401, "Unauthorized");
      return;
    }

    const contentLength = req.headers["content-length"];
    if (contentLength !== undefined) {
      if (!/^\d+$/.test(contentLength) || !Number.isSafeInteger(Number(contentLength))) {
        rejectRequest(400, "Invalid Content-Length");
        return;
      }
      if (Number(contentLength) > MAX_REQUEST_BODY_BYTES) {
        rejectRequest(413, "Request body too large");
        return;
      }
    }

    try {
      // Parse request body for POST requests
      /** @type {any} */
      let body = null;
      const bodyStr = (await readRequestBody(req)).toString();
      try {
        body = bodyStr ? JSON.parse(bodyStr) : null;
      } catch (parseError) {
        res.writeHead(400, { "Content-Type": "application/json" });
        res.end(
          JSON.stringify({
            jsonrpc: "2.0",
            error: {
              code: -32700,
              message: "Parse error: Invalid JSON in request body",
            },
            id: null,
          })
        );
        return;
      }

      // Let the transport handle the request
      await transport.handleRequest(req, res, body);
    } catch (error) {
      // Log the full error with stack trace on the server for debugging
      logger.debugError("Error handling request: ", error);

      if (error instanceof RequestBodyError) {
        if (!res.headersSent && !res.destroyed) {
          rejectRequest(error.statusCode, error.message);
        }
      } else if (!res.headersSent) {
        res.writeHead(500, { "Content-Type": "application/json" });
        res.end(
          JSON.stringify({
            jsonrpc: "2.0",
            error: {
              code: -32603,
              message: "Internal server error",
            },
            id: null,
          })
        );
      }
    }
  };
  const httpServer = http.createServer(handleRequest);

  /** @param {http.Server} server */
  function configure(server) {
    // Allow callers to configure the server before binding (e.g. set timeouts)
    if (configureServer) {
      configureServer(server);
    }
    // Callers may keep idle connections alive, but cannot disable upload limits.
    server.headersTimeout = REQUEST_BODY_TIMEOUT_MS;
    server.requestTimeout = REQUEST_BODY_TIMEOUT_MS;
  }
  configure(httpServer);

  /** @type {http.Server[]} */
  const bridgeServers = [];
  logger.debug(`Attempting to bind to ${primaryHost}:${port}...`);
  httpServer.listen(port, primaryHost, () => {
    const address = httpServer.address();
    const boundPort = address && typeof address === "object" ? address.port : port;
    // Bridged gateways reach this server via host.docker.internal (host-gateway).
    for (const host of bridgeHosts) {
      const bridgeServer = http.createServer(handleRequest);
      configure(bridgeServer);
      bridgeServer.on("error", handleBindError);
      bridgeServer.listen(boundPort, host, () => logger.debug(`HTTP server also listening on http://${host}:${boundPort}`));
      bridgeServers.push(bridgeServer);
    }
    logger.debug(`=== ${serverLabel} HTTP Server Started Successfully ===`);
    logger.debug(`HTTP server listening on http://${primaryHost}:${boundPort}`);
    logger.debug(`MCP endpoint: POST http://${primaryHost}:${boundPort}/`);
    logger.debug(`Server is ready to accept requests`);
  });

  // Handle bind errors
  httpServer.on("error", handleBindError);
  /** @param {Error} error */
  function handleBindError(error) {
    /** @type {NodeJS.ErrnoException} */
    const errnoError = error;
    if (errnoError.code === "EADDRINUSE") {
      logger.debugError(`ERROR: Port ${port} is already in use. `, error);
    } else if (errnoError.code === "EACCES") {
      logger.debugError(`ERROR: Permission denied to bind to port ${port}. `, error);
    } else {
      logger.debugError(`ERROR: Failed to start HTTP server: `, error);
    }
    process.exit(1);
  }

  // Handle shutdown gracefully
  function shutdown() {
    logger.debug("Received shutdown signal, shutting down...");
    httpServer.close(() => {
      logger.debug("HTTP server closed");
      process.exit(0);
    });
  }
  process.once("SIGINT", shutdown);
  process.once("SIGTERM", shutdown);
  httpServer.once("close", () => {
    for (const bridgeServer of bridgeServers) {
      bridgeServer.close();
    }
    process.removeListener("SIGINT", shutdown);
    process.removeListener("SIGTERM", shutdown);
  });

  return httpServer;
}

/**
 * Log detailed startup error information and re-throw.
 *
 * @param {unknown} error - The caught error
 * @param {string} namespace - Logger namespace for the error logger (e.g. "mcp-scripts-startup-error")
 * @param {Object} context - Key/value pairs to include in log output
 * @returns {never}
 */
function logStartupError(error, namespace, context) {
  const errorLogger = createLogger(namespace);
  errorLogger.debugError("FATAL ERROR: Failed to start HTTP Server: ", error);
  if (error && typeof error === "object") {
    if ("constructor" in error && /** @type {any} */ error.constructor) {
      errorLogger.debug(`Error type: ${/** @type {any} */ error.constructor.name}`);
    }
    if ("message" in error) {
      errorLogger.debug(`Error message: ${/** @type {any} */ error.message}`);
    }
    if ("stack" in error && /** @type {any} */ error.stack) {
      errorLogger.debug(`Stack trace:\n${/** @type {any} */ error.stack}`);
    }
    if ("code" in error && /** @type {any} */ error.code) {
      errorLogger.debug(`Error code: ${/** @type {any} */ error.code}`);
    }
  }
  for (const [key, value] of Object.entries(context)) {
    errorLogger.debug(`${key}: ${value}`);
  }
  throw error;
}

module.exports = {
  runHttpServer,
  resolveListenHosts,
  logStartupError,
  requireHttpApiKey,
  MAX_REQUEST_BODY_BYTES,
  REQUEST_BODY_TIMEOUT_MS,
};
