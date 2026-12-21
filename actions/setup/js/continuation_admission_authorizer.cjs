// @ts-check
"use strict";

// Trusted continuation admission authorizer: prepares and authorizes
// `request_continuation:admit` (executor `queue`) under the global safe-output
// authorization, and records its outcome. The work queue finish step
// (work_queue_finish.cjs) calls it in process.
const fs = require("fs");
const path = require("path");
const crypto = require("crypto");

const ADMIT = "request_continuation:admit";

/**
 * The safe-output authorization protocol, for the trusted finish step only. It masks
 * broker credentials with core.setSecret, which would corrupt an MCP server's stdout,
 * so the MCP and safe-outputs bundles must not deploy it. The non-literal path keeps
 * it out of their dependency lists; the trusted step loads it from the full actions
 * directory.
 * @returns {typeof import("./safe_output_authorization.cjs")}
 */
function authorizationProtocol() {
  return require(path.join(__dirname, "safe_output_authorization.cjs"));
}

function pick(value, keys) {
  return Object.fromEntries(keys.filter(key => value[key] !== undefined).map(key => [key, value[key]]));
}

/**
 * Prepare and authorize `request_continuation:admit` (executor `queue`) for one
 * successor in this process. Returns the allowed decision, the bound digest and
 * the milliseconds the decision stays usable (remaining_validity_ms).
 * @param {{requirement: any, inputs: any, handlerConfig: Record<string, any>, config: {route: string, maxDepth: number}, core?: any, env?: NodeJS.ProcessEnv,
 *   authorization?: {evidencePath?: string, fetchImpl?: typeof fetch, now?: () => number, wallNow?: () => number}}} options
 */
async function authorizeAdmission({ requirement, inputs, handlerConfig, config, core: coreApi, env = process.env, authorization = {} }) {
  const protocol = authorizationProtocol();
  // The protocol's clocks: a monotonic deadline clock and a wall clock for expiry.
  const now = authorization.now ?? (() => performance.now());
  const wallNow = authorization.wallNow ?? (() => Date.now());
  const start = now();
  const wallStart = wallNow();
  const caller = protocol.buildAuthorizationCaller(env);
  const invocation = protocol.prepareInvocation({
    caller,
    output: { type: "request_continuation", name: ADMIT, executor: "queue", implementation_digest: crypto.createHash("sha256").update(fs.readFileSync(__filename)).digest("hex") },
    normalizedInputs: inputs,
    batchDigest: inputs.artifact.sha256,
    recordIndex: inputs.artifact.index,
    scope: { binding: "invocation", refs: [`source-repository-id:${caller.repository_id}`, `queue-repository:${inputs.repository}`, `work:${inputs.child.work_id}`] },
    context: {
      policy_digest: protocol.canonicalDigest({ configuration: handlerConfig.request_continuation ?? {}, route: config.route, max_depth: config.maxDepth }),
      claim_id: inputs.parent.claim_id,
      delivery_id: inputs.parent.dispatch_id,
    },
  });
  const evidencePath = authorization.evidencePath || protocol.authorizationEvidencePath(env);
  fs.mkdirSync(path.dirname(evidencePath), { recursive: true, mode: 0o700 });
  const decision = await protocol.authorizePreparedInvocation({ core: coreApi, requirement, invocation, evidencePath, env, now, wallNow, ...pick(authorization, ["fetchImpl"]) });
  const elapsed = Math.max(0, now() - start);
  const currentUTC = Math.max(wallNow(), wallStart + elapsed);
  const remaining = Math.min(protocol.TOTAL_TIMEOUT_MS - elapsed, Date.parse(decision.expires_at) - currentUTC - protocol.MIN_VALIDITY_MS);
  return { decision, digest: protocol.canonicalDigest(inputs), evidencePath, remaining_validity_ms: Math.max(0, Math.floor(remaining)) };
}

/**
 * Record the operation status of an admission decision; never throws.
 * @param {{evidencePath: string, decision: any, operationStatus: string, core?: any}} options
 */
function recordAuthorizationOutcome({ evidencePath, decision, operationStatus, core: coreApi }) {
  return authorizationProtocol().recordAuthorizationOutcome({ evidencePath, authorization: decision, operationStatus, core: coreApi });
}

/**
 * Persist the invalid_validity evidence of an admission whose validity ended
 * before the finish step published its successor.
 * @param {{evidencePath: string, decision: any}} options
 */
function expireAdmission({ evidencePath, decision }) {
  const { reason_code } = authorizationProtocol().recordAuthorizationExpiry({ evidencePath, authorization: decision });
  return { reason_code };
}

module.exports = { ADMIT, authorizationProtocol, authorizeAdmission, expireAdmission, recordAuthorizationOutcome };
