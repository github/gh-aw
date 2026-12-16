// @ts-check
"use strict";

// Trusted continuation admission authorizer: prepares and authorizes
// `request_continuation:admit` (executor `queue`) under the global safe-output
// authorization, and records its outcome. The Go finish step runs it as
//   node continuation_admission_authorizer.cjs authorize|expire|record
// with one JSON request on stdin and one JSON response on stdout:
//   {"ok":true,"result":…} or {"ok":false,"error":{"code","message"}}.
// Workflow commands (e.g. masks) go to stderr, which the caller forwards to the step log.
const fs = require("fs");
const path = require("path");
const crypto = require("crypto");
const { ERR_VALIDATION } = require("./error_codes.cjs");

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
 * successor in this process. Returns the allowed decision and the bound digest.
 * @param {{requirement: any, inputs: any, handlerConfig: Record<string, any>, config: {route: string, maxDepth: number}, core?: any, env?: NodeJS.ProcessEnv,
 *   authorization?: {evidencePath?: string, fetchImpl?: typeof fetch, now?: () => number, wallNow?: () => number}}} options
 */
async function authorizeAdmission({ requirement, inputs, handlerConfig, config, core: coreApi, env = process.env, authorization = {} }) {
  const protocol = authorizationProtocol();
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
  const decision = await protocol.authorizePreparedInvocation({ core: coreApi, requirement, invocation, evidencePath, env, ...pick(authorization, ["fetchImpl", "now", "wallNow"]) });
  return { decision, digest: protocol.canonicalDigest(inputs), evidencePath };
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

/** A minimal github-script `core` whose workflow commands go to stderr. */
const stderrCore = {
  debug: message => process.stderr.write(`::debug::${message}\n`),
  info: message => process.stderr.write(`${message}\n`),
  warning: message => process.stderr.write(`::warning::${message}\n`),
  setSecret: value => process.stderr.write(`::add-mask::${value}\n`),
};

async function run(command, request) {
  if (command === "authorize") {
    const protocol = authorizationProtocol();
    const start = Date.now();
    const result = await authorizeAdmission({ requirement: request.requirement, inputs: request.inputs, handlerConfig: request.handlerConfig ?? {}, config: request.config, core: stderrCore });
    const remaining = Math.min(protocol.TOTAL_TIMEOUT_MS - (Date.now() - start), Date.parse(result.decision.expires_at) - Date.now() - protocol.MIN_VALIDITY_MS);
    return { ...result, remaining_validity_ms: Math.max(0, Math.floor(remaining)) };
  }
  if (command === "expire") return expireAdmission({ evidencePath: request.evidencePath, decision: request.decision });
  if (command === "record") return recordAuthorizationOutcome({ evidencePath: request.evidencePath, decision: request.decision, operationStatus: request.operationStatus, core: stderrCore });
  throw new Error(`${ERR_VALIDATION}: unknown continuation authorizer command ${command}`);
}

if (require.main === module) {
  run(process.argv[2], JSON.parse(fs.readFileSync(0, "utf8")))
    .then(result => process.stdout.write(JSON.stringify({ ok: true, result }) + "\n"))
    .catch(error => process.stdout.write(JSON.stringify({ ok: false, error: { code: error?.reason_code ?? error?.code ?? "continuation_authorization_failed", message: error instanceof Error ? error.message : String(error) } }) + "\n"));
}

module.exports = { ADMIT, authorizationProtocol, authorizeAdmission, expireAdmission, recordAuthorizationOutcome };
