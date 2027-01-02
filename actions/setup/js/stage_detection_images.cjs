// @ts-check
"use strict";

const path = require("node:path");
const { MAX_MESSAGE_BYTES } = require("./pull_request_artifact_limits.cjs");
const { readGuardedFile, writeGuardedFile } = require("./symlink_guard.cjs");
const { MANIFEST_NAME, verifiedPullRequestArtifactImages } = require("./pull_request_artifact_image_staging.cjs");

function stageDetectionImages(output, source, destination) {
  const parsed = JSON.parse(readGuardedFile(output, MAX_MESSAGE_BYTES).toString("utf8"));
  if (!Array.isArray(parsed?.items)) throw new Error("Image detection requires a valid agent output");
  const images = verifiedPullRequestArtifactImages(parsed.items, source);
  if (!images.length) throw new Error("Image detection was requested but no staged image references were found");
  const manifest = readGuardedFile(path.join(source, MANIFEST_NAME), 1024 * 1024);
  writeGuardedFile(path.join(destination, MANIFEST_NAME), manifest, { mode: 0o600, directoryMode: 0o700 });
  for (const image of images) {
    writeGuardedFile(path.join(destination, "images", `${image.sha256}.png`), image.bytes, { mode: 0o600, directoryMode: 0o700 });
  }
}

if (require.main === module) {
  try {
    if (process.argv.length !== 5) throw new Error("Expected output, image source, and detection destination");
    stageDetectionImages(...process.argv.slice(2));
  } catch (error) {
    console.error(`Unable to stage PR images for threat detection: ${error.message}`);
    process.exitCode = 1;
  }
}

module.exports = { stageDetectionImages };
