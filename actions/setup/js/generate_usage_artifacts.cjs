const fs = require("fs");
const path = require("path");

function listFiles(directory) {
  let entries;
  try {
    entries = fs.readdirSync(directory, { withFileTypes: true });
  } catch (error) {
    throw new Error(`Failed to read usage artifact directory ${directory}: ${String(error)}`, { cause: error });
  }
  return entries
    .flatMap(entry => {
      const entryPath = path.join(directory, entry.name);
      return entry.isDirectory() ? listFiles(entryPath) : [entryPath];
    })
    .sort();
}

async function generateBestEffort(label, generate, coreModule) {
  try {
    await generate();
  } catch (error) {
    coreModule.warning(`Unable to generate ${label}: ${error instanceof Error ? error.message : String(error)}`);
  }
}

async function main({
  core: coreModule = global.core,
  generateSummary = require("./generate_usage_activity_summary.cjs").main,
  generateSession = require("./unified_session.cjs").main,
  usageDirectory = "/tmp/gh-aw/usage",
  structuralDiffs = undefined,
} = {}) {
  await generateBestEffort("usage activity summary", generateSummary, coreModule);
  const fileName = process.env.GH_AW_UAS_FILE_NAME;
  const onSessionWritten = fileName ? sessionPath => generateBestEffort("unified session download", () => coreModule.setOutput("uas_path", stageUnifiedSession(sessionPath, fileName)), coreModule) : undefined;
  await generateBestEffort("unified session", () => generateSession({ ...(structuralDiffs === undefined ? {} : { structuralDiffs }), onSessionWritten }), coreModule);
  for (const file of listFiles(usageDirectory)) {
    coreModule.info(file);
  }
}

function stageUnifiedSession(sessionPath, fileName) {
  if (!/^(?:(?:call-[1-9][0-9]*|[a-f0-9]{8})-)?uas\.jsonl$/.test(fileName)) {
    throw new Error("Invalid unified session artifact filename");
  }
  const usageDir = path.dirname(sessionPath);
  if (!fs.lstatSync(path.dirname(usageDir)).isDirectory() || !fs.lstatSync(usageDir).isDirectory() || !fs.lstatSync(sessionPath).isFile()) {
    throw new Error("Unified session artifact source must be a regular file in a non-symlinked usage directory");
  }
  const runnerTemp = process.env.RUNNER_TEMP;
  if (!runnerTemp) throw new Error("RUNNER_TEMP is required to stage the unified session artifact");
  // Raw uploads take their name from the file. Stage the redacted bytes without modifying the usage artifact.
  const stagingPrefix = path.join(runnerTemp, "gh-aw-uas-");
  try {
    const artifactPath = path.join(fs.mkdtempSync(stagingPrefix), fileName);
    fs.copyFileSync(sessionPath, artifactPath, fs.constants.COPYFILE_EXCL);
    return artifactPath;
  } catch (error) {
    throw new Error(`Cannot stage the redacted session at ${stagingPrefix}: ${error instanceof Error ? error.message : String(error)}`, { cause: error });
  }
}

module.exports = { main };
