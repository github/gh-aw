"use strict";

const { join, dirname } = require("node:path");

const blocked = () => {
  throw new Error("offline conformance forbids credentials and requests");
};
const diagnostic = () => {
  process.stderr.write("Connector publication diagnostic\n");
};

/**
 * Go bridge.
 * @param {{runtime: string, plan: string, capability: string, name: string, arguments: object, formatContent: boolean}} request
 */
async function prepare(request) {
  global.core = {
    debug: diagnostic,
    info: diagnostic,
    notice: diagnostic,
    warning: diagnostic,
    error: diagnostic,
    setFailed: blocked,
    setSecret: blocked,
    getIDToken: blocked,
  };
  global.fetch = async () => blocked();

  const runtime = require(request.runtime);
  const snapshot = runtime.decodePlan(request.plan);
  let args = request.arguments;
  let intent;
  let contentFormatted = false;
  if (request.capability === "safe-output") {
    const annotated = Object.values(snapshot.spec.safeOutputs[request.name].inputs || {}).some(value => value.sanitize);
    if (annotated !== request.formatContent) throw new Error("content annotation mismatch");
    if (annotated) {
      const { formatConnectorArguments } = require(join(dirname(request.runtime), "connector_content.cjs"));
      args = formatConnectorArguments(snapshot, request.name, args, { config: {} });
      contentFormatted = true;
    }
    const staged = await runtime.executeConnector(request.plan, request.capability, request.name, args, {
      staged: true,
      env: new Proxy(Object.create(null), { get: blocked, has: blocked, ownKeys: blocked }),
      fetchImpl: async () => blocked(),
    });
    if (!staged?.staged || !staged.request) throw new Error("staging did not return an intent");
    intent = staged.request;
  }
  return { arguments: args, intent, contentFormatted };
}

module.exports = { prepare };
