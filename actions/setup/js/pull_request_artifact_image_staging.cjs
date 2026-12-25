// @ts-check
"use strict";

const fs = require("node:fs");
const path = require("node:path");
const crypto = require("node:crypto");
const { MAX_ATTACHMENT_BYTES, PNG_NAME } = require("./pull_request_artifact_limits.cjs");
const { getErrorMessage } = require("./error_helpers.cjs");
const { readGuardedFile, replaceGuardedFile, writeGuardedFile } = require("./symlink_guard.cjs");

const ARTIFACT_DIR = "pr-artifact-images";
const MANIFEST_NAME = "manifest.json";
const REF_PREFIX = "aw_pr_image_";
const MANIFEST_MAX_BYTES = 1024 * 1024;
const IMAGE_REFERENCE_FIELDS = ["_issue_pr_image_ref", "_issue_pr_image_sha256", "_issue_pr_image_bytes"];

function stagingDirFromEnv() {
  return process.env.GH_AW_PR_ARTIFACT_IMAGES_DIR || path.join(process.env.RUNNER_TEMP || "/tmp", "gh-aw", "safeoutputs", ARTIFACT_DIR);
}

/** @param {any} attachment */
function hasReference(attachment) {
  return attachment !== null && typeof attachment === "object" && Object.hasOwn(attachment, "_issue_pr_image_ref");
}

/** @param {Record<string, any>[]} items */
function hasPullRequestImageReferences(items) {
  return items.some(item => {
    const artifacts = item?.type === "create_pull_request_artifact" ? [item] : item?.type === "create_pull_request" && Array.isArray(item.artifacts) ? item.artifacts : [];
    return artifacts.some(artifact => Array.isArray(artifact?.attachments) && artifact.attachments.some(hasReference));
  });
}

/**
 * Replace only validated PR PNG bytes with references to content-addressed image files.
 * The report body and all other safe-output fields remain in the output stream.
 * @param {Record<string, any>[]} items
 * @param {string} [dir]
 * @param {string} [rawOutputFile]
 */
function stagePullRequestArtifactImages(items, dir = stagingDirFromEnv(), rawOutputFile) {
  /** @type {Record<string, {sha256:string, bytes:number}>} */
  const records = {};
  let staged = false;

  function stageArtifact(artifact) {
    if (!artifact || typeof artifact !== "object" || !Object.hasOwn(artifact, "attachments")) return;
    if (!Array.isArray(artifact.attachments)) {
      throw new Error("PR artifact image staging requires a valid PNG attachments array");
    }
    let remaining = MAX_ATTACHMENT_BYTES;
    const names = new Set();
    artifact.attachments = artifact.attachments.map(attachment => {
      if (
        !attachment ||
        typeof attachment !== "object" ||
        Array.isArray(attachment) ||
        typeof attachment.name !== "string" ||
        !PNG_NAME.test(attachment.name) ||
        names.has(attachment.name) ||
        typeof attachment.data !== "string" ||
        Object.keys(attachment).length !== 2 ||
        IMAGE_REFERENCE_FIELDS.some(field => Object.hasOwn(attachment, field))
      ) {
        throw new Error("PR artifact image staging requires distinct named PNG attachments with base64 data");
      }
      names.add(attachment.name);
      if (attachment.data.length > Math.ceil(MAX_ATTACHMENT_BYTES / 3) * 4) {
        throw new Error(`PR artifact images exceed the ${MAX_ATTACHMENT_BYTES}-byte combined limit`);
      }
      const bytes = Buffer.from(attachment.data, "base64");
      if (!bytes.length || bytes.toString("base64") !== attachment.data || !bytes.subarray(0, 8).equals(Buffer.from("89504e470d0a1a0a", "hex"))) {
        throw new Error("PR artifact image staging requires valid base64 PNG data");
      }
      remaining -= bytes.length;
      if (remaining < 0) throw new Error(`PR artifact images exceed the ${MAX_ATTACHMENT_BYTES}-byte combined limit`);

      const sha256 = crypto.createHash("sha256").update(bytes).digest("hex");
      const ref = REF_PREFIX + crypto.randomBytes(12).toString("hex");
      records[ref] = { sha256, bytes: bytes.length };
      if (!Object.values(records).some(record => record.sha256 === sha256 && record !== records[ref])) {
        writeGuardedFile(path.join(dir, "images", `${sha256}.png`), bytes, { mode: 0o600, directoryMode: 0o700 });
      }
      staged = true;
      return { name: attachment.name, _issue_pr_image_ref: ref, _issue_pr_image_sha256: sha256, _issue_pr_image_bytes: bytes.length };
    });
  }

  for (const item of items) {
    if (item?.type === "create_pull_request_artifact") {
      stageArtifact(item);
    } else if (item?.type === "create_pull_request" && Array.isArray(item.artifacts)) {
      for (const artifact of item.artifacts) stageArtifact(artifact);
    }
  }

  if (staged) {
    writeGuardedFile(path.join(dir, MANIFEST_NAME), Buffer.from(JSON.stringify({ version: 1, records }), "utf8"), { mode: 0o600, directoryMode: 0o700 });
  }
  if (rawOutputFile) {
    replaceGuardedFile(rawOutputFile, items.map(item => JSON.stringify(item)).join("\n") + (items.length ? "\n" : ""), { mode: 0o600, directoryMode: 0o700 });
  }
  return staged;
}

/** @param {string} dir */
function readManifest(dir = stagingDirFromEnv()) {
  const manifest = path.join(dir, MANIFEST_NAME);
  try {
    const value = JSON.parse(readGuardedFile(manifest, MANIFEST_MAX_BYTES).toString("utf8"));
    if (value?.version !== 1 || !value.records || typeof value.records !== "object" || Array.isArray(value.records)) throw new Error("invalid manifest");
    return value.records;
  } catch (error) {
    throw new Error(`PR artifact image manifest could not be read: ${getErrorMessage(error)}`, { cause: error });
  }
}

/** @param {Record<string, any>} attachment @param {Record<string, any>} records @param {string} dir */
function rehydrateAttachment(attachment, records, dir) {
  if (!hasReference(attachment)) return attachment;
  const ref = attachment._issue_pr_image_ref;
  if (typeof ref !== "string" || !new RegExp(`^${REF_PREFIX}[a-f0-9]{24}$`).test(ref) || !Object.hasOwn(records, ref)) {
    throw new Error("PR artifact image reference is missing or invalid");
  }
  const record = records[ref];
  if (
    !record ||
    typeof record.sha256 !== "string" ||
    !/^[a-f0-9]{64}$/.test(record.sha256) ||
    !Number.isSafeInteger(record.bytes) ||
    record.bytes < 1 ||
    attachment._issue_pr_image_sha256 !== record.sha256 ||
    attachment._issue_pr_image_bytes !== record.bytes ||
    typeof attachment.name !== "string" ||
    !PNG_NAME.test(attachment.name)
  ) {
    throw new Error("PR artifact image reference does not match its authorized digest and size");
  }
  const bytes = readGuardedFile(path.join(dir, "images", `${record.sha256}.png`), MAX_ATTACHMENT_BYTES);
  if (bytes.length !== record.bytes || crypto.createHash("sha256").update(bytes).digest("hex") !== record.sha256 || !bytes.subarray(0, 8).equals(Buffer.from("89504e470d0a1a0a", "hex"))) {
    throw new Error("PR artifact image does not match its authorized digest and size");
  }
  return { name: attachment.name, data: bytes.toString("base64") };
}

/** @param {Record<string, any>[]} items @param {string} [dir] */
function rehydratePullRequestArtifactImages(items, dir = stagingDirFromEnv()) {
  if (!hasPullRequestImageReferences(items)) return items;
  const records = readManifest(dir);
  function rehydrate(artifact) {
    if (Array.isArray(artifact?.attachments)) artifact.attachments = artifact.attachments.map(attachment => rehydrateAttachment(attachment, records, dir));
  }
  for (const item of items) {
    if (item?.type === "create_pull_request_artifact") rehydrate(item);
    else if (item?.type === "create_pull_request" && Array.isArray(item.artifacts)) item.artifacts.forEach(rehydrate);
  }
  return items;
}

/** Fail closed by removing a payload-bearing raw output after a staging error. */
function clearRawPullRequestOutput(filename) {
  if (!filename) return;
  try {
    replaceGuardedFile(filename, "", { mode: 0o600, directoryMode: 0o700 });
  } catch (error) {
    if (error instanceof Error && "code" in error && error.code === "ENOENT") return;
    throw error;
  }
}

/** @param {Record<string, any>} item @param {string} [dir] */
function rehydratePullRequestItemFromDisk(item, dir = stagingDirFromEnv()) {
  return rehydratePullRequestArtifactImages([item], dir)[0];
}

module.exports = {
  ARTIFACT_DIR,
  MANIFEST_NAME,
  hasPullRequestImageReferences,
  stagePullRequestArtifactImages,
  rehydratePullRequestArtifactImages,
  rehydratePullRequestItemFromDisk,
  readManifest,
  clearRawPullRequestOutput,
};
