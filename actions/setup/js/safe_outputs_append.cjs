// @ts-check

const { getErrorMessage } = require("./error_helpers.cjs");

const fs = require("fs");
const { ERR_SYSTEM, ERR_VALIDATION } = require("./error_codes.cjs");
const { normalizeRuntimeMessage } = require("./work_queue_client.cjs");
const { MAX_MESSAGE_BYTES, projectArtifactImages } = require("./pull_request_artifact_limits.cjs");
const { normalizeSafeOutputConfig, normalizeSafeOutputName } = require("./safe_output_names.cjs");
const { iterateJsonlEvents } = require("./jsonl_helpers.cjs");

const ARTIFACT_TYPE = "create_pull_request_artifact";

/** @param {any} entry */
function isArtifact(entry) {
  if (typeof entry?.type !== "string") return false;
  const type = entry.type.replace(/-/g, "_");
  return type === ARTIFACT_TYPE || (type === "create_pull_request" && Array.isArray(entry.artifacts) && entry.artifacts.length > 0);
}

/**
 * Account for the collector's envelope and fields it adds to output items.
 * The collector validates the final serialized envelope again after normalization.
 * @param {any[]} items
 * @param {Record<string, any>} config
 */
function projectedOutputBytes(items, config) {
  items = projectArtifactImages(items);
  return Buffer.byteLength(
    JSON.stringify({
      items: items.map(item => {
        if (typeof item?.type !== "string") return item;
        const type = normalizeSafeOutputName(item.type.replace(/-/g, "_"));
        const projected = { ...item, type };
        const typeConfig = config[type];
        if (type === "request_continuation") projected.timestamp = new Date().toISOString();
        if (type === "dispatch_workflow" && !(typeof item.workflow_name === "string" && item.workflow_name.trim()) && Array.isArray(typeConfig?.workflows) && typeConfig.workflows.length === 1) {
          const workflow = typeConfig.workflows[0];
          if (typeof workflow === "string" && workflow.trim()) projected.workflow_name = workflow.trim();
        }
        for (const [field, schema] of Object.entries(typeConfig?.inputs || {})) {
          if (projected[field] == null && schema && typeof schema === "object" && schema.default != null) projected[field] = schema.default;
        }
        return projected;
      }),
      errors: [],
    })
  );
}

function collectorConfig() {
  const configPath = process.env.GH_AW_SAFE_OUTPUTS_CONFIG_PATH || `${process.env.RUNNER_TEMP}/gh-aw/safeoutputs/config.json`;
  try {
    return normalizeSafeOutputConfig(JSON.parse(fs.readFileSync(configPath, "utf8")));
  } catch {
    return {};
  }
}

/** @param {{items: any[]}} output */
function validateCollectedArtifactOutput(output) {
  if (output.items.some(isArtifact) && Buffer.byteLength(JSON.stringify(output)) > MAX_MESSAGE_BYTES) {
    throw new Error(`${ERR_VALIDATION}: reduce the artifact size so all safe outputs fit within 1 MiB`);
  }
}

/**
 * Create an append function for the safe outputs file
 * @param {string} outputFile - Path to the output file
 * @returns {Function} A function that appends entries to the safe outputs file
 */
function createAppendFunction(outputFile) {
  /**
   * Append an entry to the safe outputs file
   *
   * CRITICAL: The output file is in JSONL (JSON Lines) format where each entry
   * MUST be a single line. JSON.stringify must be called WITHOUT formatting
   * parameters (no indentation, no pretty-printing) to ensure one JSON object per line.
   *
   * @param {Object} entry - The entry to append
   */
  return function appendSafeOutput(entry) {
    if (!outputFile) throw new Error(`${ERR_VALIDATION}: No output file configured`);
    // Normalize type to use underscores (convert any dashes to underscores)
    entry.type = entry.type.replace(/-/g, "_");
    entry = normalizeRuntimeMessage(entry);
    // CRITICAL: Use JSON.stringify WITHOUT formatting parameters for JSONL format
    // Each entry must be on a single line, followed by a newline character
    const jsonLine = JSON.stringify(entry) + "\n";
    try {
      if (fs.constants.O_NOFOLLOW === undefined) {
        throw new Error(`${ERR_SYSTEM}: O_NOFOLLOW is not available on this platform; cannot append safe outputs safely`);
      }
      const flags = fs.constants.O_RDWR | fs.constants.O_APPEND | fs.constants.O_CREAT | fs.constants.O_NOFOLLOW;
      const fd = fs.openSync(outputFile, flags, 0o600);
      try {
        const content = fs.readFileSync(fd, "utf8");
        const items = [];
        let invalid = false;
        for (const event of iterateJsonlEvents(content)) {
          if (event.type === "json") items.push(event.value);
          else if (event.reason !== "blank") invalid = true;
        }
        if (isArtifact(entry) || items.some(isArtifact)) {
          if (invalid || projectedOutputBytes([...items, entry], collectorConfig()) > MAX_MESSAGE_BYTES) {
            throw new Error(`${ERR_VALIDATION}: reduce the artifact size so all safe outputs fit within 1 MiB`);
          }
        }
        fs.fchmodSync(fd, 0o600);
        fs.writeFileSync(fd, jsonLine, "utf8");
      } finally {
        fs.closeSync(fd);
      }
    } catch (error) {
      throw new Error(`${ERR_SYSTEM}: Failed to write to output file: ${getErrorMessage(error)}`, { cause: error });
    }
  };
}

module.exports = { createAppendFunction, validateCollectedArtifactOutput };
