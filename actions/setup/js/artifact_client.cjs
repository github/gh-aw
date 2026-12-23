// @ts-check
/// <reference types="@actions/github-script" />

/**
 * @safe-outputs-exempt SEC-004: "body" references are HTTP transport payloads
 * (Twirp RPC request JSON bodies and artifact upload stream bodies), not
 * user-authored issue/PR/comment bodies.
 */

const crypto = require("crypto");
const fs = require("fs");
const os = require("os");
const path = require("path");
const { Readable } = require("stream");
const { pipeline } = require("stream/promises");
const { spawn, spawnSync } = require("child_process");
const { once } = require("events");

const { getErrorMessage } = require("./error_helpers.cjs");
const { getSetupTimeoutMs } = require("./child_process_timeouts.cjs");
const { API_READ_OPERATIONS, apiError, isTransientError } = require("./daily_aic_api_budget.cjs");

const DEFAULT_RETRY_ATTEMPTS = 5;
const RETRY_DELAY_MS = 5000;
const RESULTS_SCOPE_PREFIX = "Actions.Results:";
const TWIRP_ARTIFACT_SERVICE = "github.actions.results.api.v1.ArtifactService";
const MAX_ARTIFACTS = 1000;
const PAGE_SIZE = 100;
const MAX_ARCHIVE_ENTRIES = 10000;
const MAX_ARCHIVE_UNCOMPRESSED_BYTES = 1024 * 1024 * 1024;
// Allow ZIP headers and compression overhead even for incompressible checkpoints.
const MAX_DOWNLOAD_BYTES = MAX_ARCHIVE_UNCOMPRESSED_BYTES + 64 * 1024 * 1024;
const FETCH_TIMEOUT_MS = getSetupTimeoutMs("artifactFetch");
const FETCH_TRANSFER_TIMEOUT_MS = getSetupTimeoutMs("artifactTransfer");
const ARCHIVE_COMMAND_TIMEOUT_MS = getSetupTimeoutMs("artifactArchive");
const ARCHIVE_PROBE_TIMEOUT_MS = getSetupTimeoutMs("artifactArchiveProbe");

function sleep(ms) {
  return new Promise(resolve => setTimeout(resolve, ms));
}

async function readResponseText(response, context) {
  try {
    return await response.text();
  } catch (error) {
    throw new Error(`failed to read ${context} response body: ${getErrorMessage(error)}`, { cause: error });
  }
}

async function readResponseJSON(response, context) {
  try {
    return await response.json();
  } catch (error) {
    throw new Error(`failed to parse ${context} response body: ${getErrorMessage(error)}`, { cause: error });
  }
}

function makeTempDir(prefix) {
  try {
    return fs.mkdtempSync(path.join(os.tmpdir(), prefix));
  } catch (error) {
    throw new Error(`failed to create temporary directory for ${prefix}: ${getErrorMessage(error)}`, { cause: error });
  }
}

function parseURL(url, base, errorMessage) {
  try {
    return base === undefined ? new URL(url) : new URL(url, base);
  } catch {
    throw new Error(errorMessage);
  }
}

function decodeJWTPayload(token) {
  const parts = String(token || "").split(".");
  if (parts.length < 2 || !parts[1]) {
    throw new Error("failed to decode ACTIONS_RUNTIME_TOKEN payload");
  }
  const payload = parts[1].replace(/-/g, "+").replace(/_/g, "/");
  const padded = payload + "=".repeat((4 - (payload.length % 4 || 4)) % 4);
  let parsed;
  try {
    parsed = JSON.parse(Buffer.from(padded, "base64").toString("utf8"));
  } catch (err) {
    throw new Error("Failed to parse JWT payload: " + getErrorMessage(err), { cause: err });
  }
  return parsed;
}

function getBackendIdsFromRuntimeToken() {
  const token = process.env.ACTIONS_RUNTIME_TOKEN || "";
  if (!token) {
    throw new Error("ACTIONS_RUNTIME_TOKEN is required for artifact upload");
  }
  const payload = decodeJWTPayload(token);
  const scope = String(payload?.scp || "");
  for (const part of scope.split(" ")) {
    if (!part.startsWith(RESULTS_SCOPE_PREFIX)) continue;
    const ids = part.split(":");
    if (ids.length !== 3 || !ids[1] || !ids[2]) {
      break;
    }
    return {
      workflowRunBackendId: ids[1],
      workflowJobRunBackendId: ids[2],
    };
  }
  throw new Error("failed to parse Actions.Results backend IDs from ACTIONS_RUNTIME_TOKEN");
}

function getResultsServiceOrigin() {
  const url = process.env.ACTIONS_RESULTS_URL || "";
  if (!url) {
    throw new Error("ACTIONS_RESULTS_URL is required for artifact upload");
  }
  return parseURL(url, undefined, `ACTIONS_RESULTS_URL is not a valid URL: ${url}`).origin;
}

async function twirpRequest(method, body) {
  const runtimeToken = process.env.ACTIONS_RUNTIME_TOKEN || "";
  if (!runtimeToken) {
    throw new Error("ACTIONS_RUNTIME_TOKEN is required for artifact upload");
  }
  const resultsServiceOrigin = getResultsServiceOrigin();
  const url = parseURL(`/twirp/${TWIRP_ARTIFACT_SERVICE}/${method}`, resultsServiceOrigin, `Failed to construct twirp URL for method: ${method}`).toString();

  let lastError;
  for (let attempt = 1; attempt <= DEFAULT_RETRY_ATTEMPTS; attempt++) {
    try {
      const response = await fetch(url, {
        method: "POST",
        headers: {
          Authorization: "Bearer " + runtimeToken,
          "Content-Type": "application/json",
        },
        body: JSON.stringify(body),
        signal: AbortSignal.timeout(FETCH_TIMEOUT_MS),
      });

      if (response.ok) {
        return await readResponseJSON(response, `artifact twirp ${method}`);
      }

      const responseBody = await readResponseText(response, `artifact twirp ${method}`);
      const retryable = response.status >= 500 || response.status === 429;
      if (!retryable || attempt === DEFAULT_RETRY_ATTEMPTS) {
        throw new Error(`artifact twirp ${method} failed (${response.status}): ${responseBody || response.statusText}`);
      }
      await sleep(RETRY_DELAY_MS);
    } catch (error) {
      lastError = error;
      if (attempt === DEFAULT_RETRY_ATTEMPTS) {
        break;
      }
      await sleep(RETRY_DELAY_MS);
    }
  }

  throw lastError || new Error(`artifact twirp ${method} failed`);
}

function artifactListFilterLatest(artifacts) {
  const sorted = [...artifacts].sort((a, b) => Number(b.id || 0) - Number(a.id || 0));
  const seen = new Set();
  /** @type {any[]} */
  const latest = [];
  for (const artifact of sorted) {
    if (seen.has(artifact.name)) continue;
    seen.add(artifact.name);
    latest.push(artifact);
  }
  return latest;
}

function parseFilenameFromContentDisposition(contentDisposition) {
  if (!contentDisposition) return "artifact";
  const filenameStar = contentDisposition.match(/filename\*\s*=\s*UTF-8''([^;\r\n]*)/i);
  const filenamePlain = contentDisposition.match(/(?<!\*)filename\s*=\s*['"]?([^;\r\n"']*)['"]?/i);
  const raw = filenameStar?.[1] || filenamePlain?.[1];
  if (!raw) return "artifact";
  return path.basename(decodeURIComponent(raw.trim())) || "artifact";
}

function isZipResponse(url, contentType) {
  const mime = String(contentType || "")
    .split(";", 1)[0]
    .trim()
    .toLowerCase();
  if (mime === "application/zip" || mime === "application/x-zip-compressed" || mime === "application/zip-compressed") {
    return true;
  }
  try {
    return parseURL(url, undefined, `Invalid URL for zip detection: ${url}`).pathname.toLowerCase().endsWith(".zip");
  } catch {
    return false;
  }
}

async function streamToFile(response, filePath) {
  const nodeStream = Readable.fromWeb(response.body);
  const hash = crypto.createHash("sha256");
  await pipeline(
    nodeStream,
    async function* (source) {
      let bytes = 0;
      for await (const chunk of source) {
        bytes += chunk.length;
        if (bytes > MAX_DOWNLOAD_BYTES) throw new Error("artifact download is too large");
        hash.update(chunk);
        yield chunk;
      }
    },
    fs.createWriteStream(filePath)
  );
  return hash.digest("hex");
}

function ensureZipAvailable() {
  const result = spawnSync("zip", ["-v"], { stdio: "ignore", timeout: ARCHIVE_PROBE_TIMEOUT_MS });
  if (result.error) {
    throw result.error;
  }
  if (result.status !== 0) {
    throw new Error("zip command is required to upload artifacts (for example: apt-get install zip)");
  }
}

function ensureUnzipAvailable() {
  const result = spawnSync("unzip", ["-v"], { stdio: "ignore", timeout: ARCHIVE_PROBE_TIMEOUT_MS });
  if (result.error) {
    throw result.error;
  }
  if (result.status !== 0) {
    throw new Error("unzip command is required to download artifacts (for example: apt-get install unzip)");
  }
}

/**
 * Rejects archives whose central directory declares too many entries or too much
 * uncompressed data, before anything is extracted to disk.
 * @param {string} archivePath
 */
async function validateArchiveLimits(archivePath) {
  const result = spawnSync("unzip", ["-Z", "-t", archivePath], { encoding: "utf8", timeout: ARCHIVE_COMMAND_TIMEOUT_MS });
  if (result.error) {
    throw result.error;
  }
  if (result.status !== 0) {
    throw new Error(`unable to inspect artifact archive: ${result.stderr || result.stdout || "unknown error"}`);
  }
  const totals = /^(\d+) files?, (\d+) bytes uncompressed/.exec(result.stdout || "");
  if (!totals) {
    throw new Error("unable to inspect artifact archive: unrecognized archive summary");
  }
  const entries = Number(totals[1]);
  const uncompressedBytes = Number(totals[2]);
  if (entries > MAX_ARCHIVE_ENTRIES) {
    throw new Error(`artifact archive has too many entries (${entries} > ${MAX_ARCHIVE_ENTRIES})`);
  }
  if (uncompressedBytes > MAX_ARCHIVE_UNCOMPRESSED_BYTES) {
    throw new Error(`artifact archive is too large when uncompressed (${uncompressedBytes} > ${MAX_ARCHIVE_UNCOMPRESSED_BYTES} bytes)`);
  }

  const listing = spawnSync("unzip", ["-Z", "-1", archivePath], { encoding: "utf8", timeout: ARCHIVE_COMMAND_TIMEOUT_MS, maxBuffer: 16 * 1024 * 1024 });
  if (listing.error) throw listing.error;
  const names = listing.stdout.replace(/\n$/, "").split("\n");
  if (listing.status !== 0 || names.length !== entries) throw new Error("unable to list artifact archive");
  const objects = new Set();
  for (const name of names) {
    // Info-ZIP displays control characters with carets and may translate DOS separators.
    if (name.includes("^") || name.includes("\\")) throw new Error("ambiguous artifact archive path");
    let prefix = "";
    for (const part of name.split("/")) {
      if (!part) continue;
      prefix += `/${part}`;
      objects.add(prefix);
      if (objects.size > MAX_ARCHIVE_ENTRIES) throw new Error("artifact archive has too many filesystem objects");
    }
  }

  // Check the actual output of the same decoder against the private temporary
  // archive before allowing unzip to write anything to the destination.
  const probe = spawn("unzip", ["-p", archivePath], { stdio: ["ignore", "pipe", "ignore"], timeout: ARCHIVE_COMMAND_TIMEOUT_MS });
  let bytes = 0;
  probe.stdout.on("data", chunk => {
    bytes += chunk.length;
    if (bytes > uncompressedBytes) probe.kill();
  });
  const [status] = await once(probe, "close");
  if (bytes !== uncompressedBytes) throw new Error("artifact archive uncompressed size mismatch");
  if (status !== 0) throw new Error("unable to verify artifact archive");
}

function validateUploadFiles(files, rootDirectory) {
  const relativeFiles = files.map(file => path.relative(rootDirectory, file));
  const isOutside = rel => !rel || rel === ".." || rel.startsWith(`..${path.sep}`) || path.isAbsolute(rel);
  const invalidIndex = relativeFiles.findIndex(isOutside);
  if (invalidIndex !== -1) {
    throw new Error(`all upload artifact files must be under rootDirectory (invalid path: ${files[invalidIndex]})`);
  }
  const resolvePath = file => {
    try {
      return fs.realpathSync.native(file);
    } catch (error) {
      throw new Error(`Failed to resolve upload artifact path ${file}: ${getErrorMessage(error)}`, { cause: error });
    }
  };
  const realRoot = resolvePath(rootDirectory);
  for (const file of files) {
    if (isOutside(path.relative(realRoot, resolvePath(file)))) {
      throw new Error(`all upload artifact files must be under rootDirectory (invalid path: ${file})`);
    }
  }
  return relativeFiles;
}

function rejectArchiveSymlinks(files) {
  const pending = [...files];
  while (pending.length > 0) {
    const file = pending.pop();
    if (file === undefined) break;
    const stat = fs.lstatSync(file);
    if (stat.isSymbolicLink()) {
      throw new Error(`upload artifact archives must not contain symlinks (invalid path: ${file})`);
    }
    if (stat.isDirectory()) {
      for (const entry of fs.readdirSync(file)) {
        pending.push(path.join(file, entry));
      }
    }
  }
}

function createZipFromFiles(relativeFiles, rootDirectory, outputPath) {
  const leadingDashFilename = relativeFiles.find(rel => path.basename(rel).startsWith("-"));
  if (leadingDashFilename) {
    throw new Error(`upload artifact files must not have leading-dash filenames (invalid path: ${leadingDashFilename})`);
  }
  ensureZipAvailable();
  const result = spawnSync("zip", ["-q", "-r", "-y", outputPath, ...relativeFiles.map(file => `./${file}`)], {
    cwd: rootDirectory,
    encoding: "utf8",
    timeout: ARCHIVE_COMMAND_TIMEOUT_MS,
  });
  if (result.error) {
    throw result.error;
  }
  if (result.status !== 0) {
    throw new Error(`zip command failed: ${result.stderr || result.stdout || "unknown error"}`);
  }
}

async function uploadFileToSignedURL(filePath, signedUploadURL, contentType) {
  let stats;
  try {
    stats = fs.statSync(filePath);
  } catch (err) {
    throw new Error(`Failed to read file metadata for ${filePath}: ${getErrorMessage(err)}`, { cause: err });
  }
  let response;
  try {
    response = await fetch(signedUploadURL, {
      method: "PUT",
      headers: {
        "Content-Type": contentType,
        "Content-Length": String(stats.size),
        "x-ms-blob-type": "BlockBlob",
      },
      body: fs.createReadStream(filePath),
      duplex: "half",
      signal: AbortSignal.timeout(FETCH_TRANSFER_TIMEOUT_MS),
    });
  } catch (err) {
    throw new Error(`artifact blob upload failed: ${getErrorMessage(err)}`, { cause: err });
  }
  if (!response.ok) {
    const body = await readResponseText(response, "artifact blob upload");
    throw new Error(`artifact blob upload failed (${response.status}): ${body || response.statusText}`);
  }
  return stats.size;
}

async function hashFile(filePath) {
  const hash = crypto.createHash("sha256");
  const nodeStream = fs.createReadStream(filePath);
  await pipeline(nodeStream, async function* (source) {
    for await (const chunk of source) {
      hash.update(chunk);
    }
  });
  return hash.digest("hex");
}

function formatRetentionTimestamp(retentionDays) {
  if (!Number.isFinite(retentionDays) || retentionDays <= 0) {
    return "";
  }
  return new Date(Date.now() + retentionDays * 24 * 60 * 60 * 1000).toISOString();
}

class DefaultArtifactClient {
  constructor(options = {}) {
    this.onResponse = options.onResponse;
    this.request = options.request || (operation => operation());
  }

  async listArtifacts(options = {}) {
    const findBy = options.findBy;
    if (!findBy?.token || !findBy?.repositoryOwner || !findBy?.repositoryName || !findBy?.workflowRunId) {
      throw new Error("listArtifacts requires findBy.token, findBy.repositoryOwner, findBy.repositoryName, and findBy.workflowRunId");
    }

    const serverUrl = process.env.GITHUB_API_URL || "https://api.github.com";
    /** @type {Array<{id:number,name:string,size:number,createdAt?:Date,digest?:string,expired?:boolean}>} */
    const artifacts = [];

    let page = 1;
    const maxPages = Math.ceil(MAX_ARTIFACTS / PAGE_SIZE);
    for (; page <= maxPages; page++) {
      const url = parseURL(`/repos/${findBy.repositoryOwner}/${findBy.repositoryName}/actions/runs/${findBy.workflowRunId}/artifacts`, serverUrl, `Failed to construct artifacts URL for run ${findBy.workflowRunId}`);
      url.searchParams.set("per_page", String(PAGE_SIZE));
      url.searchParams.set("page", String(page));
      /** @type {any} */
      let payload;
      try {
        await this.request(
          async () => {
            const fetched = await fetch(url.toString(), {
              headers: {
                Authorization: "Bearer " + findBy.token,
                Accept: "application/vnd.github+json",
                "User-Agent": "gh-aw-artifact-client",
              },
              signal: AbortSignal.timeout(FETCH_TIMEOUT_MS),
            });
            this.onResponse?.(fetched);
            if (fetched.ok) {
              try {
                payload = await readResponseJSON(fetched, "list artifacts");
              } catch (error) {
                Object.assign(error, { response: fetched });
                throw error;
              }
            } else {
              throw apiError(fetched.status, fetched.headers, `failed to list artifacts (${fetched.status})`);
            }
            return fetched;
          },
          true,
          API_READ_OPERATIONS.ARTIFACT_LIST
        );
      } catch (err) {
        if (err?.response) throw err;
        throw new Error(`failed to list artifacts: ${getErrorMessage(err)}`, { cause: err });
      }
      const pageArtifacts = Array.isArray(payload?.artifacts) ? payload.artifacts : [];
      for (const item of pageArtifacts) {
        artifacts.push({
          id: Number(item.id),
          name: String(item.name || ""),
          size: Number(item.size_in_bytes || 0),
          createdAt: item.created_at ? new Date(item.created_at) : undefined,
          digest: typeof item.digest === "string" ? item.digest : undefined,
          expired: item.expired === true,
        });
      }
      if (pageArtifacts.length < PAGE_SIZE) {
        break;
      }
    }

    return {
      artifacts: options.latest ? artifactListFilterLatest(artifacts) : artifacts,
    };
  }

  async downloadArtifact(artifactId, options = {}) {
    const findBy = options.findBy;
    if (!findBy?.token || !findBy?.repositoryOwner || !findBy?.repositoryName) {
      throw new Error("downloadArtifact requires findBy.token, findBy.repositoryOwner, and findBy.repositoryName");
    }

    const destination = options.path || process.env.GITHUB_WORKSPACE || process.cwd();
    try {
      fs.mkdirSync(destination, { recursive: true });
    } catch (err) {
      throw new Error(`Failed to create directory ${destination}: ${getErrorMessage(err)}`, { cause: err });
    }

    const apiUrl = parseURL(
      `/repos/${findBy.repositoryOwner}/${findBy.repositoryName}/actions/artifacts/${artifactId}/zip`,
      process.env.GITHUB_API_URL || "https://api.github.com",
      `Failed to construct download URL for artifact ${artifactId}`
    );
    let redirectResponse;
    try {
      redirectResponse = await this.request(
        async () => {
          const fetched = await fetch(apiUrl.toString(), {
            headers: {
              Authorization: "Bearer " + findBy.token,
              Accept: "application/vnd.github+json",
              "User-Agent": "gh-aw-artifact-client",
            },
            redirect: "manual",
            signal: AbortSignal.timeout(FETCH_TIMEOUT_MS),
          });
          if (![301, 302, 303, 307, 308].includes(fetched.status)) {
            throw apiError(fetched.status, fetched.headers, `unable to download artifact: unexpected status ${fetched.status}`);
          }
          return fetched;
        },
        true,
        API_READ_OPERATIONS.ARTIFACT_REDIRECT
      );
    } catch (err) {
      if (err?.response) throw err;
      throw new Error(`unable to download artifact: ${getErrorMessage(err)}`, { cause: err });
    }
    this.onResponse?.(redirectResponse);
    const location = redirectResponse.headers.get("location");
    if (!location) {
      throw new Error("unable to download artifact: missing redirect location");
    }

    let digest;
    const tempDownloadDir = makeTempDir("gh-aw-artifact-download-");
    const tempFile = path.join(tempDownloadDir, "artifact");
    try {
      let blobResponse;
      try {
        blobResponse = await this.request(
          async () => {
            const fetched = await fetch(location, { signal: AbortSignal.timeout(FETCH_TRANSFER_TIMEOUT_MS) });
            if (!fetched.ok) throw apiError(fetched.status, fetched.headers, `artifact blob download failed (${fetched.status})`);
            digest = await streamToFile(fetched, tempFile);
            return fetched;
          },
          false,
          API_READ_OPERATIONS.ARTIFACT_DOWNLOAD
        );
      } catch (err) {
        if (err?.response) throw err;
        throw new Error(`artifact blob download failed: ${getErrorMessage(err)}`, { cause: err });
      }
      const contentType = blobResponse.headers.get("content-type") || "";
      if (isZipResponse(location, contentType) && !options.skipDecompress) {
        ensureUnzipAvailable();
        await validateArchiveLimits(tempFile);
        const unzipResult = spawnSync("unzip", ["-q", tempFile, "-d", destination], { encoding: "utf8", timeout: ARCHIVE_COMMAND_TIMEOUT_MS });
        if (unzipResult.error) {
          throw unzipResult.error;
        }
        if (unzipResult.status !== 0) {
          throw new Error(`unzip failed: ${unzipResult.stderr || unzipResult.stdout || "unknown error"}`);
        }
      } else {
        const fileName = parseFilenameFromContentDisposition(blobResponse.headers.get("content-disposition") || "");
        fs.copyFileSync(tempFile, path.join(destination, fileName));
      }
    } finally {
      try {
        fs.rmSync(tempDownloadDir, { recursive: true, force: true });
      } catch {
        // Ignore cleanup errors — best effort only.
      }
    }

    const computed = digest ? `sha256:${digest}` : "";
    return {
      downloadPath: destination,
      digestMismatch: !!(computed && options.expectedHash && options.expectedHash !== computed),
    };
  }

  async uploadArtifact(name, files, rootDirectory, options = {}) {
    if (!Array.isArray(files) || files.length === 0) {
      throw new Error("uploadArtifact requires at least one file");
    }

    let artifactName = String(name || "").trim();
    let uploadPath = "";
    let contentType = "application/zip";
    let tmpDir = "";

    if (options.skipArchive) {
      if (files.length !== 1) {
        throw new Error("skipArchive option is only supported when uploading a single file");
      }
    }
    rootDirectory = path.resolve(rootDirectory);
    files = files.map(file => path.resolve(file));
    const relativeFiles = validateUploadFiles(files, rootDirectory);

    if (options.skipArchive) {
      uploadPath = files[0];
      contentType = "application/octet-stream";
    } else {
      rejectArchiveSymlinks(files);
      tmpDir = makeTempDir("gh-aw-artifact-upload-");
      uploadPath = path.join(tmpDir, `${artifactName || "artifact"}.zip`);
    }

    try {
      if (!options.skipArchive) {
        createZipFromFiles(relativeFiles, rootDirectory, uploadPath);
      }
      const { workflowRunBackendId, workflowJobRunBackendId } = getBackendIdsFromRuntimeToken();
      const createRequest = {
        workflowRunBackendId,
        workflowJobRunBackendId,
        name: artifactName,
        version: 7,
        mimeType: contentType,
      };
      const expiresAt = formatRetentionTimestamp(options.retentionDays);
      if (expiresAt) {
        createRequest.expiresAt = expiresAt;
      }

      /** @type {any} */
      const createResponse = await twirpRequest("CreateArtifact", createRequest);
      const signedUploadUrl = createResponse?.signedUploadUrl || createResponse?.signed_upload_url;
      if (!createResponse?.ok || !signedUploadUrl) {
        throw new Error("CreateArtifact returned an invalid response");
      }

      const uploadSize = await uploadFileToSignedURL(uploadPath, signedUploadUrl, contentType);
      const sha256 = await hashFile(uploadPath);

      const finalizeRequest = {
        workflowRunBackendId,
        workflowJobRunBackendId,
        name: artifactName,
        size: String(uploadSize),
        hash: `sha256:${sha256}`,
      };
      /** @type {any} */
      const finalizeResponse = await twirpRequest("FinalizeArtifact", finalizeRequest);
      if (!finalizeResponse?.ok) {
        throw new Error("FinalizeArtifact returned an invalid response");
      }

      return {
        id: Number(finalizeResponse.artifactId ?? finalizeResponse.artifact_id ?? 0) || undefined,
        size: uploadSize,
        digest: sha256,
      };
    } finally {
      if (tmpDir) {
        try {
          fs.rmSync(tmpDir, { recursive: true, force: true });
        } catch {
          // Ignore cleanup errors — best effort only.
        }
      }
    }
  }
}

module.exports = {
  DefaultArtifactClient,
};
