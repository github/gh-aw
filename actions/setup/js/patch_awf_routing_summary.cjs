// @ts-check

const fs = require("fs");
const { getErrorMessage } = require("./error_helpers.cjs");

/**
 * Patch apiProxy.routing.adaptiveSummaryFile in an AWF config file.
 *
 * The summary path comes from the pre-AWF routing-learning prepare step. When it is
 * non-empty it is written into the config; when it is empty (no safe summary was
 * produced) any existing adaptiveSummaryFile is removed so AWF's
 * stageRoutingConversation never fails on a missing file. Configs without
 * apiProxy.routing are left untouched.
 *
 * @param {string} configPath - Path to the AWF config JSON file
 * @param {string} [summaryFile] - Verified routing summary path (defaults to GH_AW_ROUTING_SUMMARY_FILE)
 * @returns {boolean} True when the config file was rewritten
 */
function patchAWFRoutingSummary(configPath, summaryFile = process.env.GH_AW_ROUTING_SUMMARY_FILE) {
  if (!configPath) {
    throw new Error("AWF config path is required");
  }

  const summary = (summaryFile || "").trim();
  let config;
  try {
    config = JSON.parse(fs.readFileSync(configPath, "utf8"));
  } catch (err) {
    throw new Error(`Failed to parse AWF config file ${configPath}: ${getErrorMessage(err)}`, { cause: err });
  }

  if (!config.apiProxy || !config.apiProxy.routing) {
    return false;
  }

  if (summary) {
    config.apiProxy.routing.adaptiveSummaryFile = summary;
  } else {
    delete config.apiProxy.routing.adaptiveSummaryFile;
  }

  try {
    fs.writeFileSync(configPath, `${JSON.stringify(config)}\n`);
  } catch (err) {
    throw new Error(`Failed to write AWF config file ${configPath}: ${getErrorMessage(err)}`, { cause: err });
  }
  return true;
}

if (require.main === module) {
  try {
    patchAWFRoutingSummary(process.argv[2]);
  } catch (error) {
    throw new Error(`routing summary config patch failed: ${getErrorMessage(error)}`, { cause: error });
  }
}

module.exports = { patchAWFRoutingSummary };
