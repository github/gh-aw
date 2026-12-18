// @ts-check

// @safe-outputs-exempt USE-001 — errors carry JSON-RPC numeric codes (-32602) per the MCP protocol, not E/ERR_ catalog codes.

const { normalizeTool } = require("./mcp_server_core.cjs");
const { normalizeBlankOptionalFields } = require("./optional_field_normalizer.cjs");
const { normalizeCreateIssueLabels } = require("./safe_output_type_validator.cjs");

/**
 * Unwrap mistakenly nested MCP arguments like { create_discussion: { ... } }.
 * Applies only when the outer object does not already carry a type.
 * @param {string} toolName
 * @param {any} args
 * @param {{ debug?: (...args: any[]) => void }} [logger]
 * @param {any} [inputSchema]
 * @returns {any}
 */
function normalizeSafeOutputToolArguments(toolName, args, logger, inputSchema) {
  if (!args || typeof args !== "object" || Array.isArray(args)) {
    return args;
  }
  let normalizedArgs = args;
  const normalizedToolName = normalizeTool(toolName);
  const candidateKeys = [...new Set([toolName, normalizedToolName, toolName.replace(/_/g, "-"), normalizedToolName.replace(/_/g, "-")])];

  for (const candidateKey of typeof args.type === "string" && args.type.trim() ? [] : candidateKeys) {
    const nestedArgs = normalizedArgs[candidateKey];
    if (nestedArgs && typeof nestedArgs === "object" && !Array.isArray(nestedArgs)) {
      const outerKeys = Object.keys(normalizedArgs);
      logger?.debug?.(`Recovered wrapped safe-output tool arguments for '${normalizedToolName}' by unwrapping key '${candidateKey}' from payload keys ${JSON.stringify(outerKeys)}`);
      const outerDependencies = Object.fromEntries(["depends-on", "depends_on"].filter(key => Object.hasOwn(normalizedArgs, key)).map(key => [key, normalizedArgs[key]]));
      if (Object.keys(outerDependencies).length && (Object.hasOwn(nestedArgs, "depends-on") || Object.hasOwn(nestedArgs, "depends_on"))) {
        throw Object.assign(new Error("Provide depends-on only once, not both inside and outside wrapped tool arguments."), { code: -32602 });
      }
      normalizedArgs = { ...nestedArgs, ...outerDependencies };
      break;
    }
  }

  if (Object.hasOwn(normalizedArgs, "depends-on") && Object.hasOwn(normalizedArgs, "depends_on")) {
    throw Object.assign(new Error("Provide depends-on only once, not together with depends_on."), { code: -32602 });
  }

  if (!inputSchema || !inputSchema.properties || typeof inputSchema.properties !== "object" || Array.isArray(inputSchema.properties)) {
    return normalizedArgs;
  }

  const parameterSynonyms = new Map();
  for (const [parameterName, parameterSchema] of Object.entries(inputSchema.properties)) {
    parameterSynonyms.set(normalizeTool(parameterName), parameterName);
    const synonyms = Array.isArray(parameterSchema?.["x-synonyms"]) ? parameterSchema["x-synonyms"] : [];
    for (const synonym of synonyms) {
      if (typeof synonym !== "string" || !synonym.trim()) {
        continue;
      }
      const normalizedSynonym = normalizeTool(synonym.trim());
      if (!parameterSynonyms.has(normalizedSynonym)) {
        parameterSynonyms.set(normalizedSynonym, parameterName);
      }
    }
  }

  const remapped = [];
  const remappedArgs = { ...normalizedArgs };
  for (const [providedName, value] of Object.entries(normalizedArgs)) {
    const mappedName = parameterSynonyms.get(normalizeTool(providedName));
    if (!mappedName || mappedName === providedName) {
      continue;
    }

    if (remappedArgs[mappedName] === undefined) {
      remappedArgs[mappedName] = value;
    }
    delete remappedArgs[providedName];
    remapped.push({ from: providedName, to: mappedName });
  }

  if (remapped.length > 0) {
    logger?.debug?.(`Recovered safe-output parameter synonyms for '${normalizedToolName}': ${JSON.stringify(remapped)}`);
  }

  if (normalizedToolName === "create_issue" && typeof remappedArgs.labels === "string") {
    remappedArgs.labels = normalizeCreateIssueLabels(remappedArgs.labels);
  }

  return normalizeBlankOptionalFields(remappedArgs, inputSchema.properties, inputSchema.required);
}

/**
 * Remove internal safe-output schema metadata before exposing schemas to LLMs.
 * @param {any} schema
 * @returns {any}
 */
function stripInternalSafeOutputSchemaMetadata(schema) {
  if (!schema || typeof schema !== "object") {
    return schema;
  }
  if (Array.isArray(schema)) {
    return schema.map(stripInternalSafeOutputSchemaMetadata);
  }

  const cleaned = {};
  for (const [key, value] of Object.entries(schema)) {
    if (key === "x-synonyms") {
      continue;
    }
    cleaned[key] = stripInternalSafeOutputSchemaMetadata(value);
  }
  return cleaned;
}

/**
 * @param {string} toolName
 * @param {any} schema
 * @returns {any}
 */
function publicSafeOutputToolSchema(toolName, schema) {
  const cleaned = stripInternalSafeOutputSchemaMetadata(schema);
  if (normalizeTool(toolName) === "noop" && cleaned?.properties?.message && cleaned.required?.includes("message")) {
    cleaned.properties.message.minLength = 1;
    cleaned.properties.body = { type: "string", minLength: 1, maxLength: cleaned.properties.message.maxLength, description: "Alias for message." };
    cleaned.required = cleaned.required.filter(name => name !== "message");
    cleaned.anyOf = [{ required: ["message"] }, { required: ["body"] }];
  }
  return cleaned;
}

module.exports = {
  normalizeSafeOutputToolArguments,
  stripInternalSafeOutputSchemaMetadata,
  publicSafeOutputToolSchema,
};
