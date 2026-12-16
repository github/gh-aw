// Store slice oracle ops: v3/v5 conversion, policy reading, actor context and
// control error classification.
"use strict";

module.exports = ({ root, load }) => {
  const path = require("node:path");
  const { convertV3Contents } = load("work_queue_convert_v3.cjs");
  const { convertV5Contents } = load("work_queue_convert_v5.cjs");
  const { actorFromContext, readWorkQueuePolicyEnv, validatePolicyEnv } = load("work_queue_policy.cjs");
  const { readWorkQueuePolicyConfig } = load("work_queue_policy_config.cjs");
  const { parseStrictJSON } = load("strict_json.cjs");
  const { queueControlErrorCode } = load("work_queue_control_errors.cjs");
  const { Context } = require(path.join(root, "node_modules/@actions/github/lib/context"));

  /** Runs fn with process.env replaced by env. */
  function withEnv(env, fn) {
    const saved = { ...process.env };
    for (const key of Object.keys(process.env)) delete process.env[key];
    Object.assign(process.env, env);
    try {
      return fn();
    } finally {
      for (const key of Object.keys(process.env)) delete process.env[key];
      Object.assign(process.env, saved);
    }
  }

  /** A thrown error built from a serializable description. */
  function describedError(description) {
    if (description.graphql_types) return Object.assign(new Error(description.message ?? "GraphQL request failed"), { errors: description.graphql_types.map(type => ({ type, message: "x" })) });
    const error = new Error(description.message ?? "");
    if (description.code !== undefined) error.code = description.code;
    if (description.transport) return Object.assign(error, { status: 500, request: { method: "GET" } });
    if (description.status !== undefined) {
      error.status = description.status;
      error.request = { method: "GET" };
      error.response = { status: description.status, headers: description.headers ?? {}, data: description.data_message === undefined ? {} : { message: description.data_message } };
    }
    return error;
  }

  return {
    convertV3Contents(input) {
      const warnings = [];
      const { content, commits } = convertV3Contents(input.contents, input.actor, input.policy, message => warnings.push(message), input.at);
      return { content, commits: commits.length, warnings };
    },
    convertV5Contents: input => convertV5Contents(input.contents, input.actor, input.at),
    validatePolicyEnv: input => (validatePolicyEnv(parseStrictJSON(input.text)), true),
    readPolicyConfig: input => readWorkQueuePolicyConfig(input.env),
    readPolicyEnv: input => readWorkQueuePolicyEnv(input.env) !== null,
    actorFromContext: input => withEnv(input.env, () => actorFromContext(new Context(), input.role)),
    queueControlErrorCode: input => queueControlErrorCode(describedError(input)),
  };
};
