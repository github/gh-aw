"use strict";

const crypto = require("node:crypto");
const { execFileSync } = require("node:child_process");
const fs = require("node:fs");
const path = require("node:path");

const VERSION = 1;
const TRACKING_LABEL = "agentic-workflows";
const MAX_PREFETCH_BYTES = 8 * 1024 * 1024;
const MAX_RECORD_BYTES = 2048;
const MAX_SIGNATURE_BYTES = 128;
const MAX_LOG_BYTES = 32 * 1024 * 1024;
const MAX_API_PAGE_BYTES = 5 * 1024 * 1024;
const API_TIMEOUT_MS = 15_000;
const MAX_ISSUE_PAGES = 1000;
const MAX_INVENTORY_AGE_MS = 5 * 60 * 1000;
const PAGE_SIZE = 100;
const MAX_LOG_TAIL_LINES = 50;
const FAILURE_CONCLUSIONS = new Set(["failure", "timed_out", "startup_failure"]);
const ERROR_CODES = new Set(["ETIMEDOUT", "ERESOLVE", "EAI_AGAIN", "ECONNRESET"]);
const FAULT_MARKER = /\b(?:error|panic|exception|traceback|fatal|abort|segfault|coredump)\b|(?:process|command).*(?:failed|exit code)|(?:exit code|non-zero exit)/i;
const ALLOWED_RECORD_KEYS = ["version", "repository", "tracking_destination", "workflow_path", "source_run_id", "source_attempt", "job_id", "step", "error_code"];
const NPM_STEP_NAMES = new Map([
  ["npm ci", "npm-install"],
  ["npm install", "npm-install"],
  ["install dependencies", "npm-install"],
  ["install npm dependencies", "npm-install"],
]);

class RecoveryError extends Error {
  constructor(reason) {
    super(reason);
    this.name = "RecoveryError";
    this.reason = reason;
  }
}

function fail(reason) {
  throw new RecoveryError(reason);
}

function incomplete(reason) {
  return { decision: "incomplete", reason };
}

function headlineOnlyRecovery() {
  return incomplete("a headline is not authorized source evidence");
}

function assertRepository(repository) {
  if (!isValidRepository(repository)) {
    fail("repository must be OWNER/REPO");
  }
}

function isValidRepository(repository) {
  if (typeof repository !== "string" || !/^[A-Za-z0-9_.-]+\/[A-Za-z0-9_.-]+$/.test(repository)) return false;
  return repository.split("/").every(segment => segment !== "." && segment !== "..");
}

function positiveInteger(value, name) {
  const parsed = typeof value === "number" ? value : Number(value);
  if (!Number.isSafeInteger(parsed) || parsed <= 0) fail(`${name} must be an explicit positive integer`);
  return parsed;
}

function normalizeWorkflowPath(value) {
  return typeof value === "string" ? value.split("@", 1)[0] : "";
}

function isWorkflowPath(value) {
  return /^\.github\/workflows\/[A-Za-z0-9_.-]+\.lock\.yml$/.test(value);
}

function normalizeNpmStep(value) {
  if (typeof value !== "string") return null;
  return NPM_STEP_NAMES.get(value.trim().toLowerCase().replace(/\s+/g, " ")) || null;
}

function captureErrorWindow(logText) {
  const lines = logText.split(/\r?\n/);
  let markerIndex = null;
  for (let index = lines.length - 1; index >= 0; index -= 1) {
    if (FAULT_MARKER.test(lines[index])) {
      markerIndex = index;
      break;
    }
  }

  let capturedLines;
  if (markerIndex === null) {
    capturedLines = lines.slice(-MAX_LOG_TAIL_LINES);
  } else {
    const start = Math.max(0, Math.min(markerIndex - Math.floor(MAX_LOG_TAIL_LINES / 2), lines.length - MAX_LOG_TAIL_LINES));
    const end = Math.min(lines.length, start + MAX_LOG_TAIL_LINES);
    capturedLines = lines.slice(start, end);
  }

  return {
    capturedLines,
    hasFaultMarker: capturedLines.some(line => FAULT_MARKER.test(line)),
  };
}

function splitGhLogLine(line) {
  const firstTab = line.indexOf("\t");
  if (firstTab < 0) return null;
  const secondTab = line.indexOf("\t", firstTab + 1);
  if (secondTab < 0) return null;
  return {
    jobName: line.slice(0, firstTab),
    stepName: line.slice(firstTab + 1, secondTab),
    message: line.slice(secondTab + 1),
  };
}

function uniqueErrorCodes(text) {
  return [...new Set(text.match(/\b(?:ETIMEDOUT|ERESOLVE|EAI_AGAIN|ECONNRESET)\b/gi) || [])].map(code => code.toUpperCase());
}

function deriveSignature(logText, job, step) {
  const window = captureErrorWindow(logText);
  if (!window.hasFaultMarker) fail("log capture is unreliable: the prefetch fault marker is absent");

  const rows = logText.split(/\r?\n/).map(splitGhLogLine).filter(Boolean);
  const stepRows = rows.filter(row => row.jobName === job.name && row.stepName === step.name);
  if (stepRows.length === 0) fail("log lines cannot be associated with the failed npm step");

  const stepCodes = uniqueErrorCodes(stepRows.map(row => row.message).join("\n"));
  if (stepCodes.length !== 1) fail("the failed npm step does not have one unambiguous supported error code");
  const allJobCodes = uniqueErrorCodes(rows.map(row => row.message).join("\n"));
  const allLogCodes = uniqueErrorCodes(logText);
  if ([...allJobCodes, ...allLogCodes].some(code => code !== stepCodes[0])) {
    fail("conflicting supported error codes appear in other job steps");
  }

  const windowRows = window.capturedLines.map(splitGhLogLine).filter(Boolean);
  const windowCodes = uniqueErrorCodes(window.capturedLines.join("\n"));
  const windowStepCodes = uniqueErrorCodes(
    windowRows
      .filter(row => row.jobName === job.name && row.stepName === step.name)
      .map(row => row.message)
      .join("\n")
  );
  if (windowCodes.length !== 1 || windowStepCodes.length !== 1 || windowCodes[0] !== stepCodes[0] || windowStepCodes[0] !== stepCodes[0]) {
    fail("the captured window crosses step boundaries or contains conflicting error codes");
  }

  if (!ERROR_CODES.has(stepCodes[0])) fail("the failed npm step has an unsupported error code");
  return { errorCode: stepCodes[0], window };
}

function normalizeIds(ids) {
  assertRepository(ids.repository);
  return {
    repository: ids.repository,
    runId: positiveInteger(ids.runId, "source run ID"),
    attempt: positiveInteger(ids.attempt, "source attempt"),
    jobId: positiveInteger(ids.jobId, "job ID"),
  };
}

async function verifySource(idsInput, api) {
  const ids = normalizeIds(idsInput);
  const run = await api.getRun(ids.repository, ids.runId);
  if (!run || Number(run.id) !== ids.runId) fail("source run API response did not confirm the requested run");
  if (run.repository?.full_name !== ids.repository) fail("source run belongs to a different repository");
  if (!Number.isSafeInteger(run.run_attempt) || run.run_attempt !== ids.attempt) {
    fail("source attempt is not the current attempt; provide fresh evidence for a rerun");
  }
  if (String(run.status || "").toLowerCase() !== "completed") fail("source run is not complete");
  if (!FAILURE_CONCLUSIONS.has(String(run.conclusion || "").toLowerCase())) {
    fail("source run is not a failed run");
  }

  const workflowPath = normalizeWorkflowPath(run.path);
  if (!isWorkflowPath(workflowPath)) fail("source run does not identify an agentic workflow lock path");

  const jobs = await api.getJobs(ids.repository, ids.runId, ids.attempt);
  if (!Array.isArray(jobs)) fail("attempt-specific job inventory is incomplete");
  const matchingJobs = jobs.filter(job => Number(job.id) === ids.jobId);
  if (matchingJobs.length !== 1) fail("job does not belong uniquely to the explicit source attempt");
  const job = matchingJobs[0];
  if (job.run_id != null && Number(job.run_id) !== ids.runId) fail("job API response belongs to a different run");
  if (job.run_attempt != null && Number(job.run_attempt) !== ids.attempt) {
    fail("job API response belongs to a different attempt");
  }
  if (!job.name || !FAILURE_CONCLUSIONS.has(String(job.conclusion || "").toLowerCase())) {
    fail("source job is not confirmed as failed");
  }

  const failedSteps = (Array.isArray(job.steps) ? job.steps : []).filter(step => FAILURE_CONCLUSIONS.has(String(step.conclusion || "").toLowerCase()));
  const npmFailedSteps = failedSteps.filter(step => normalizeNpmStep(step.name) === "npm-install");
  if (npmFailedSteps.length !== 1) fail("source job does not have exactly one failed npm install step");
  const step = npmFailedSteps[0];
  return { ...ids, run, workflowPath, job, step };
}

function recordFromSource(source, errorCode) {
  return {
    version: VERSION,
    repository: source.repository,
    tracking_destination: TRACKING_LABEL,
    workflow_path: source.workflowPath,
    source_run_id: source.runId,
    source_attempt: source.attempt,
    job_id: source.jobId,
    step: "npm-install",
    error_code: errorCode,
  };
}

function validatePrefetch(payload, source, logText, record) {
  if (!payload || payload.repository !== source.repository) fail("prefetch repository does not match the authorized source");
  if (!Array.isArray(payload.failed_run_ids) || !payload.failed_run_ids.some(id => Number(id) === source.runId)) {
    fail("prefetch does not list the explicitly selected failed run");
  }
  if (!Array.isArray(payload.failures)) fail("prefetch failures array is missing");
  const failures = payload.failures.filter(failure => Number(failure.run_id) === source.runId);
  if (failures.length !== 1) fail("prefetch does not contain one unique entry for the selected run");
  const failure = failures[0];
  if (normalizeWorkflowPath(failure.workflow_path) !== source.workflowPath) {
    fail("prefetch workflow path does not match the authorized source workflow");
  }
  if (!FAILURE_CONCLUSIONS.has(String(failure.conclusion || "").toLowerCase())) {
    fail("prefetch does not identify a failed source run");
  }

  const failedSteps = Array.isArray(failure.failed_steps) ? failure.failed_steps : [];
  const selectedSteps = failedSteps.filter(item => Number(item.job_id) === source.jobId && item.step_name === source.step.name && normalizeNpmStep(item.step_name) === "npm-install");
  if (selectedSteps.length !== 1 || selectedSteps[0].step_name !== source.step.name) {
    fail("prefetch failed step does not match the authorized source job step");
  }

  const logs = Array.isArray(failure.truncated_error_logs) ? failure.truncated_error_logs : [];
  const selectedLogs = logs.filter(item => Number(item.job_id) === source.jobId);
  if (selectedLogs.length !== 1) fail("prefetch does not contain one unique log window for the selected job");
  const prefetchLog = selectedLogs[0];
  if (prefetchLog.capture_likely_missed_fault !== false) {
    fail("prefetch marks its error capture unreliable");
  }
  if (prefetchLog.job_name !== source.job.name) fail("prefetch job name does not match the authorized source job");

  const liveWindow = captureErrorWindow(logText);
  const expectedTail = liveWindow.capturedLines.join("\n");
  if (!liveWindow.hasFaultMarker || prefetchLog.tail_lines !== expectedTail || prefetchLog.line_count !== liveWindow.capturedLines.length) {
    fail("prefetch window does not exactly match the fresh authorized job log capture");
  }
  const liveSignature = deriveSignature(logText, source.job, source.step);
  if (liveSignature.errorCode !== record.error_code) fail("prefetch signature does not match the failed npm step");
}

async function readSourceEvidence(ids, api) {
  const source = await verifySource(ids, api);
  const logResult = await api.getJobLog(source.repository, source.runId, source.attempt, source.jobId);
  if (!logResult || logResult.available !== true || typeof logResult.text !== "string") {
    fail("authorized source job logs are unavailable for a fresh read");
  }
  if (Buffer.byteLength(logResult.text, "utf8") > MAX_LOG_BYTES) fail("source job log exceeds the bounded read limit");
  const { errorCode } = deriveSignature(logResult.text, source.job, source.step);
  return { source, logText: logResult.text, record: recordFromSource(source, errorCode) };
}

function getHmacKey(value = process.env.AW_RECOVERY_HMAC_KEY) {
  if (typeof value !== "string" || !/^[A-Za-z0-9+/]{43}=$/.test(value)) {
    fail("AW_RECOVERY_HMAC_KEY must be a privately provisioned base64 key of exactly 32 bytes");
  }
  const key = Buffer.from(value, "base64");
  if (key.length !== 32 || key.toString("base64") !== value) {
    fail("AW_RECOVERY_HMAC_KEY must be a privately provisioned base64 key of exactly 32 bytes");
  }
  return key;
}

function serializeRecord(record) {
  if (!record || Object.keys(record).length !== ALLOWED_RECORD_KEYS.length) {
    fail("handoff record contains an unsupported field set");
  }
  if (!ALLOWED_RECORD_KEYS.every((key, index) => Object.keys(record)[index] === key)) {
    fail("handoff record fields are not in the canonical versioned order");
  }
  if (
    record.version !== VERSION ||
    !isValidRepository(record.repository) ||
    record.tracking_destination !== TRACKING_LABEL ||
    !isWorkflowPath(record.workflow_path) ||
    !Number.isSafeInteger(record.source_run_id) ||
    record.source_run_id <= 0 ||
    !Number.isSafeInteger(record.source_attempt) ||
    record.source_attempt <= 0 ||
    !Number.isSafeInteger(record.job_id) ||
    record.job_id <= 0 ||
    record.step !== "npm-install" ||
    !ERROR_CODES.has(record.error_code)
  ) {
    fail("handoff record fields are malformed or unsupported");
  }
  return Buffer.from(`${JSON.stringify(record)}\n`, "utf8");
}

function signRecord(record, key) {
  const bytes = serializeRecord(record);
  return {
    bytes,
    signature: `${crypto.createHmac("sha256", key).update(bytes).digest("hex")}\n`,
  };
}

function verifyRecordBytes(recordBytes, signatureText, key) {
  if (!Buffer.isBuffer(recordBytes) || recordBytes.length > MAX_RECORD_BYTES) {
    fail("handoff record exceeds the size limit");
  }
  if (typeof signatureText !== "string" || Buffer.byteLength(signatureText, "utf8") > MAX_SIGNATURE_BYTES) {
    fail("detached signature exceeds the size limit");
  }
  let parsed;
  try {
    parsed = JSON.parse(new TextDecoder("utf-8", { fatal: true }).decode(recordBytes));
  } catch {
    fail("handoff record is not valid UTF-8 JSON");
  }
  const canonicalBytes = serializeRecord(parsed);
  if (!canonicalBytes.equals(recordBytes)) fail("handoff record is not canonical JSON");
  if (!/^[a-f0-9]{64}\n?$/.test(signatureText)) fail("detached signature is malformed");
  const expected = crypto.createHmac("sha256", key).update(recordBytes).digest();
  const supplied = Buffer.from(signatureText.trim(), "hex");
  if (supplied.length !== expected.length || !crypto.timingSafeEqual(supplied, expected)) {
    fail("detached record authentication failed");
  }
  return parsed;
}

function secureFileStat(filePath, maxBytes, requirePrivate) {
  let stat;
  try {
    stat = fs.lstatSync(filePath);
  } catch {
    fail("private handoff file is unavailable");
  }
  if (!stat.isFile() || stat.isSymbolicLink() || stat.nlink !== 1 || stat.size > maxBytes) {
    fail("private handoff file is not a bounded regular file");
  }
  if (requirePrivate && (stat.mode & 0o077) !== 0) fail("private handoff file permissions must be 0600 or stricter");
  return stat;
}

function secureParentDirectory(filePath) {
  const parent = path.dirname(path.resolve(filePath));
  let stat;
  try {
    stat = fs.lstatSync(parent);
  } catch {
    fail("private handoff directory does not exist");
  }
  if (!stat.isDirectory() || stat.isSymbolicLink() || (stat.mode & 0o077) !== 0) {
    fail("private handoff directory must be a non-symlink directory with mode 0700 or stricter");
  }
}

function readPrivateText(filePath, maxBytes, requirePrivate) {
  secureParentDirectory(filePath);
  const before = secureFileStat(filePath, maxBytes, requirePrivate);
  let descriptor;
  let bytes;
  try {
    descriptor = fs.openSync(filePath, fs.constants.O_RDONLY | (fs.constants.O_NOFOLLOW || 0));
    const opened = fs.fstatSync(descriptor);
    if (!opened.isFile() || opened.dev !== before.dev || opened.ino !== before.ino || opened.nlink !== 1 || opened.size > maxBytes || (requirePrivate && (opened.mode & 0o077) !== 0)) {
      fail("private handoff file changed during open");
    }
    bytes = fs.readFileSync(descriptor);
    const after = fs.fstatSync(descriptor);
    if (after.dev !== opened.dev || after.ino !== opened.ino || after.size !== opened.size) {
      fail("private handoff file changed during read");
    }
  } catch {
    if (descriptor != null) {
      try {
        fs.closeSync(descriptor);
      } catch {
        // The descriptor may already be closed by the runtime.
      }
    }
    fail("private handoff file could not be read securely");
  }
  try {
    fs.closeSync(descriptor);
  } catch {
    fail("private handoff file could not be closed");
  }
  if (bytes.length !== before.size) fail("private handoff file changed during read");
  try {
    return new TextDecoder("utf-8", { fatal: true }).decode(bytes);
  } catch {
    fail("private handoff file is not valid UTF-8");
  }
}

function readPrefetchFile(filePath) {
  const before = secureFileStat(filePath, MAX_PREFETCH_BYTES, false);
  let descriptor;
  let content;
  try {
    descriptor = fs.openSync(filePath, fs.constants.O_RDONLY | (fs.constants.O_NOFOLLOW || 0));
    const opened = fs.fstatSync(descriptor);
    if (!opened.isFile() || opened.dev !== before.dev || opened.ino !== before.ino || opened.size > MAX_PREFETCH_BYTES) {
      fail("AW investigator prefetch changed during open");
    }
    content = fs.readFileSync(descriptor);
    const after = fs.fstatSync(descriptor);
    if (after.dev !== opened.dev || after.ino !== opened.ino || after.size !== opened.size) {
      fail("AW investigator prefetch changed during read");
    }
  } catch {
    if (descriptor != null) {
      try {
        fs.closeSync(descriptor);
      } catch {
        // The descriptor may already be closed by the runtime.
      }
    }
    fail("AW investigator prefetch is unavailable or changed during read");
  }
  try {
    fs.closeSync(descriptor);
  } catch {
    fail("AW investigator prefetch could not be closed");
  }
  try {
    if (content.length !== before.size) fail("AW investigator prefetch changed during read");
    return JSON.parse(new TextDecoder("utf-8", { fatal: true }).decode(content));
  } catch {
    fail("AW investigator prefetch is malformed");
  }
}

function ensureNewPrivateFile(filePath) {
  secureParentDirectory(filePath);
  if (fs.existsSync(filePath)) fail("refusing to overwrite an existing handoff file");
}

function writeHandoff(record, recordPath, signaturePath, key) {
  if (path.resolve(recordPath) === path.resolve(signaturePath)) fail("record and signature must be separate files");
  const signed = signRecord(record, key);
  ensureNewPrivateFile(recordPath);
  ensureNewPrivateFile(signaturePath);
  let recordCreated = false;
  let signatureCreated = false;
  try {
    fs.writeFileSync(recordPath, signed.bytes, { flag: "wx", mode: 0o600 });
    recordCreated = true;
    fs.writeFileSync(signaturePath, signed.signature, { flag: "wx", mode: 0o600 });
    signatureCreated = true;
    secureFileStat(recordPath, MAX_RECORD_BYTES, true);
    secureFileStat(signaturePath, MAX_SIGNATURE_BYTES, true);
  } catch {
    if (signatureCreated) {
      try {
        fs.unlinkSync(signaturePath);
      } catch {
        // Leave cleanup to the operator if the filesystem refuses removal.
      }
    }
    if (recordCreated) {
      try {
        fs.unlinkSync(recordPath);
      } catch {
        // Leave cleanup to the operator if the filesystem refuses removal.
      }
    }
    fail("private handoff could not be written securely");
  }
}

function readHandoff(recordPath, signaturePath, key) {
  const recordText = readPrivateText(recordPath, MAX_RECORD_BYTES, true);
  const signatureText = readPrivateText(signaturePath, MAX_SIGNATURE_BYTES, true);
  return verifyRecordBytes(Buffer.from(recordText, "utf8"), signatureText, key);
}

function unquoteMarkdown(value) {
  return value
    .trim()
    .replace(/^`(.*)`$/, "$1")
    .replace(/^"(.*)"$/, "$1")
    .trim();
}

function parseStructuredSignatureParagraph(paragraph) {
  const values = { workflow: [], step: [], errorCode: [] };
  let hasFields = false;
  let hasRequiredHeading = false;
  for (const rawLine of paragraph.split(/\r?\n/)) {
    const line = rawLine.trim();
    if (!line) continue;
    if (/^AW recovery signature\s*:?\s*$/i.test(line)) {
      if (hasRequiredHeading) return { hasFields, malformed: true };
      hasRequiredHeading = true;
      continue;
    }
    if (/^Failure signature\s*:?\s*$/i.test(line)) return { hasFields, malformed: true };
    const match = /^(?:[-*]\s*)?(workflow(?: path)?|failed step|step|error code)\s*:\s*(.*?)\s*$/i.exec(line);
    if (!match) return { hasFields, malformed: hasFields || /(?:\.github\/workflows\/|npm\s+(?:ci|install)|\b(?:ETIMEDOUT|ERESOLVE|EAI_AGAIN|ECONNRESET)\b)/i.test(line) };
    hasFields = true;
    const value = unquoteMarkdown(match[2]);
    if (/^workflow(?: path)?$/i.test(match[1])) values.workflow.push(value);
    else if (/^(?:failed )?step$/i.test(match[1])) values.step.push(value);
    else values.errorCode.push(value);
  }
  if (!hasFields) return { hasFields: false, malformed: hasRequiredHeading };
  if (!hasRequiredHeading) return { hasFields: true, malformed: true };
  if (values.workflow.length !== 1 || values.step.length !== 1 || values.errorCode.length !== 1) {
    return { hasFields: true, malformed: true };
  }
  const workflowPath = normalizeWorkflowPath(values.workflow[0]);
  const errorCode = values.errorCode[0].toUpperCase();
  if (!isWorkflowPath(workflowPath) || !values.step[0] || !/^[A-Z][A-Z0-9_]+$/.test(errorCode)) {
    return { hasFields: true, malformed: true };
  }
  return {
    hasFields: true,
    malformed: false,
    signature: {
      workflowPath,
      step: normalizeNpmStep(values.step[0]),
      rawStep: values.step[0],
      errorCode,
    },
  };
}

function issueEvidence(issue) {
  const body = typeof issue.body === "string" ? issue.body : "";
  const withoutComments = body.replace(/<!--[\s\S]*?-->/g, "");
  const blocks = splitIssueAssertionBlocks(withoutComments);
  const title = typeof issue.title === "string" ? issue.title : "";
  if (title.trim()) blocks.push(title);
  return blocks.map(parseIssueAssertionBlock);
}

function splitIssueAssertionBlocks(text) {
  const blocks = [];
  for (const paragraph of text.split(/\n\s*\n/)) {
    const lines = paragraph.split(/\r?\n/);
    const tableRows = lines.filter(line => /^\s*\|.*\|\s*$/.test(line));
    if (tableRows.length === 0) {
      if (paragraph.trim()) blocks.push(paragraph.trim());
      continue;
    }
    const prose = lines
      .filter(line => !/^\s*\|.*\|\s*$/.test(line))
      .join("\n")
      .trim();
    if (prose) blocks.push(prose);
    blocks.push(...tableRows.map(row => row.trim()));
  }
  return blocks;
}

function parseIssueAssertionBlock(block) {
  if (/^(?:AW recovery signature|Failure signature)\s*:?\s*$/im.test(block)) {
    const parsed = parseStructuredSignatureParagraph(block);
    return {
      malformed: parsed.malformed,
      relevant: parsed.hasFields || parsed.malformed,
      signature: parsed.signature,
      paths: parsed.signature ? [parsed.signature.workflowPath] : [],
      codes: parsed.signature ? [parsed.signature.errorCode] : [],
      hasNpmStep: parsed.signature?.step === "npm-install",
    };
  }

  const fieldLabel = /^(?:\s*(?:[-*]\s*)?(?:workflow(?: path)?|failed step|step|error code)\s*:)/im.test(block);
  const paths = [...new Set(block.match(/\.github\/workflows\/[A-Za-z0-9_.-]+\.lock\.yml/g) || [])];
  const codes = uniqueErrorCodes(block);
  const hasNpmStep = [...NPM_STEP_NAMES.keys()].some(stepName => block.toLowerCase().includes(stepName));
  const relevant = paths.length > 0 || codes.length > 0 || hasNpmStep || fieldLabel;
  if (!relevant) return { relevant: false, malformed: false, paths: [], codes: [], hasNpmStep: false };

  if (fieldLabel) return { relevant: true, malformed: true, paths, codes, hasNpmStep };
  const malformed = paths.length > 1 || codes.length > 1;
  const cells = block.startsWith("|") && block.endsWith("|") ? block.slice(1, -1).split("|").map(unquoteMarkdown) : [];
  const step = cells[1] && unquoteMarkdown(cells[1].replace(/\s*\(\s*`?npm (?:ci|install)`?\s*\)\s*$/i, ""));
  const signature =
    !malformed && cells.length === 3 && paths.length === 1 && codes.length === 1 && cells[0] === paths[0] && normalizeNpmStep(step) === "npm-install" && cells[2] === codes[0]
      ? {
          workflowPath: paths[0],
          step: "npm-install",
          errorCode: codes[0],
        }
      : null;
  return { relevant: true, malformed, signature, paths, codes, hasNpmStep };
}

function classifyIssue(issue, record) {
  const evidence = issueEvidence(issue);
  const relevantBlocks = evidence.filter(block => block.relevant);
  if (relevantBlocks.length === 0 || relevantBlocks.some(block => block.malformed)) {
    return { kind: "ambiguous" };
  }
  const scopes = relevantBlocks.filter(block => block.signature).map(block => block.signature);
  if (scopes.length === 0) return { kind: "ambiguous" };

  const incompleteBlocks = relevantBlocks.filter(block => !block.signature);
  if (incompleteBlocks.some(block => block.paths.length > 0 || block.codes.length > 0)) {
    return { kind: "ambiguous" };
  }

  const exact = scopes.filter(scope => scope.workflowPath === record.workflow_path && scope.step === "npm-install" && scope.errorCode === record.error_code);
  const different = scopes.filter(scope => !exact.includes(scope));
  if (exact.length > 0 && different.length > 0) return { kind: "ambiguous" };
  if (exact.length > 0) return { kind: "match", issue };
  return { kind: "excluded" };
}

function classifyInventory(issues, record) {
  const matches = [];
  let ambiguousCount = 0;
  for (const issue of issues) {
    const classification = classifyIssue(issue, record);
    if (classification.kind === "match") matches.push(classification.issue);
    if (classification.kind === "ambiguous") ambiguousCount += 1;
  }
  if (matches.length > 1) return incomplete("multiple open agentic-workflows issues match the same workflow signature");
  if (ambiguousCount > 0) {
    return incomplete("an open agentic-workflows issue does not explicitly establish a different workflow or signature");
  }
  if (matches.length === 1) {
    return { decision: "tracked", issue_number: matches[0].number };
  }
  return { decision: "new", reason: "complete current open inventory contains no matching issue" };
}

async function enumerateCompleteInventory(api, repository, startedAt) {
  const inventory = [];
  const allItems = [];
  const seen = new Set();
  for (let page = 1; page <= MAX_ISSUE_PAGES; page += 1) {
    const items = await api.listIssues(repository, page, PAGE_SIZE);
    if (!Array.isArray(items) || items.length > PAGE_SIZE) fail("open issue inventory page is malformed");
    for (const issue of items) {
      if (!issue || !Number.isSafeInteger(Number(issue.id)) || Number(issue.id) <= 0 || !Number.isSafeInteger(Number(issue.number)) || Number(issue.number) <= 0) {
        fail("open issue inventory contains a malformed item");
      }
      const id = Number(issue.id);
      if (seen.has(id)) fail("open issue pagination repeated an item; inventory cannot be proven complete");
      seen.add(id);
      if (String(issue.state || "") !== "open") {
        fail("open issue inventory returned a closed or malformed state");
      }
      if (!Array.isArray(issue.labels) || issue.labels.some(label => !label || typeof label.name !== "string")) {
        fail("open issue inventory is missing valid labels");
      }
      if (!issue.labels.some(label => label.name.toLowerCase() === TRACKING_LABEL)) {
        fail("open issue inventory returned an item without the requested tracking label");
      }
      if (typeof issue.title !== "string" || (issue.body != null && typeof issue.body !== "string")) {
        fail("open agentic-workflows issue has malformed text fields");
      }
      allItems.push({
        id,
        number: Number(issue.number),
        state: issue.state,
        title: issue.title,
        body: issue.body,
        labels: issue.labels.map(label => label.name).sort(),
        updated_at: issue.updated_at || null,
        is_pull_request: Boolean(issue.pull_request),
      });
      if (!issue.pull_request) inventory.push(issue);
    }
    if (Date.now() - startedAt > MAX_INVENTORY_AGE_MS) {
      fail("fresh open issue inventory exceeded the five-minute decision window");
    }
    if (items.length < PAGE_SIZE) {
      allItems.sort((left, right) => left.id - right.id);
      return {
        inventory,
        fingerprint: crypto.createHash("sha256").update(JSON.stringify(allItems)).digest("hex"),
      };
    }
  }
  fail("open issue inventory reached the pagination safety limit and is incomplete");
}

async function fetchCompleteInventory(api, repository) {
  const startedAt = Date.now();
  const first = await enumerateCompleteInventory(api, repository, startedAt);
  const second = await enumerateCompleteInventory(api, repository, startedAt);
  if (Date.now() - startedAt > MAX_INVENTORY_AGE_MS) {
    fail("stable open issue inventory exceeded the five-minute decision window");
  }
  if (first.fingerprint !== second.fingerprint) {
    fail("open issue inventory changed during repeated pagination; decision is incomplete");
  }
  return second.inventory;
}
async function decideWithFreshInventory(record, api) {
  const issues = await fetchCompleteInventory(api, record.repository);
  return classifyInventory(issues, record);
}

async function reviewPrefetch({ ids, payload, api }) {
  try {
    const evidence = await readSourceEvidence(ids, api);
    validatePrefetch(payload, evidence.source, evidence.logText, evidence.record);
    const decision = await decideWithFreshInventory(evidence.record, api);
    return { ...decision, source: evidence.record };
  } catch (error) {
    return incomplete(error instanceof RecoveryError ? error.reason : "authorized GitHub evidence could not be read");
  }
}

async function rereadSource({ ids, api }) {
  try {
    const evidence = await readSourceEvidence(ids, api);
    const decision = await decideWithFreshInventory(evidence.record, api);
    return { ...decision, source: evidence.record };
  } catch (error) {
    return incomplete(error instanceof RecoveryError ? error.reason : "authorized GitHub evidence could not be read");
  }
}

async function capturePrefetch({ ids, payload, api, key, recordPath, signaturePath }) {
  try {
    const evidence = await readSourceEvidence(ids, api);
    validatePrefetch(payload, evidence.source, evidence.logText, evidence.record);
    writeHandoff(evidence.record, recordPath, signaturePath, key);
    return { status: "captured", source: evidence.record };
  } catch (error) {
    return incomplete(error instanceof RecoveryError ? error.reason : "authorized evidence could not be authenticated");
  }
}

async function resumeHandoff({ ids: idsInput, recordPath, signaturePath, api, key }) {
  try {
    const record = readHandoff(recordPath, signaturePath, key);
    const ids = normalizeIds(idsInput);
    if (ids.repository !== record.repository || ids.runId !== record.source_run_id || ids.attempt !== record.source_attempt || ids.jobId !== record.job_id) {
      fail("explicit resume source does not match the authenticated record");
    }
    const source = await verifySource(ids, api);
    if (source.workflowPath !== record.workflow_path) fail("current source workflow does not match the authenticated record");
    if (normalizeNpmStep(source.step.name) !== record.step) fail("current failed step does not match the authenticated record");

    const logResult = await api.getJobLog(ids.repository, ids.runId, ids.attempt, ids.jobId);
    if (logResult?.available === true && typeof logResult.text === "string") {
      if (Buffer.byteLength(logResult.text, "utf8") > MAX_LOG_BYTES) fail("source job log exceeds the bounded read limit");
      const fresh = deriveSignature(logResult.text, source.job, source.step);
      if (fresh.errorCode !== record.error_code) fail("fresh source log conflicts with the authenticated observation");
    } else if (!(logResult?.available === false && [404, 410].includes(logResult.status))) {
      fail("source job log could not be verified and is not confirmed unavailable");
    }

    const decision = await decideWithFreshInventory(record, api);
    return { ...decision, source: record };
  } catch (error) {
    return incomplete(error instanceof RecoveryError ? error.reason : "authenticated source evidence could not be revalidated");
  }
}

class GitHubReadClient {
  constructor({ token, apiBase = process.env.GITHUB_API_URL || "https://api.github.com", fetchImpl = globalThis.fetch } = {}) {
    if (!token) fail("set GH_TOKEN or GITHUB_TOKEN with authorized read access");
    if (typeof fetchImpl !== "function") fail("this Node.js runtime does not provide fetch");
    if (process.env.GH_HOST && process.env.GH_HOST.toLowerCase() !== "github.com") {
      fail("read-only recovery is scoped to github.com; GH_HOST must be unset or github.com");
    }
    let parsed;
    try {
      parsed = new URL(apiBase);
    } catch {
      fail("GitHub API base URL is invalid");
    }
    if (parsed.origin !== "https://api.github.com" || parsed.pathname !== "/" || parsed.search || parsed.hash || parsed.username || parsed.password) {
      fail("read-only recovery is scoped to https://api.github.com and rejects alternate API hosts");
    }
    this.token = token;
    this.base = `${parsed.toString().replace(/\/+$/, "")}/`;
    this.fetchImpl = fetchImpl;
  }

  async requestJson(relativePath, params = {}) {
    const url = new URL(relativePath, this.base);
    for (const [name, value] of Object.entries(params)) url.searchParams.set(name, String(value));
    let response;
    try {
      response = await this.fetchImpl(url, {
        method: "GET",
        redirect: "error",
        cache: "no-store",
        signal: AbortSignal.timeout(API_TIMEOUT_MS),
        headers: {
          Accept: "application/vnd.github+json",
          Authorization: "Bearer " + this.token,
          "X-GitHub-Api-Version": "2022-11-28",
          "Cache-Control": "no-cache",
        },
      });
    } catch {
      fail("authorized GitHub API read failed");
    }
    if (!response.ok) fail(`authorized GitHub API read failed with HTTP ${response.status}`);
    try {
      const declaredLength = Number(response.headers.get("content-length"));
      if (Number.isFinite(declaredLength) && declaredLength > MAX_API_PAGE_BYTES) {
        fail("authorized GitHub API response exceeds the page size limit");
      }
      const reader = response.body?.getReader();
      if (!reader) fail("authorized GitHub API response body is unavailable");
      const chunks = [];
      let totalBytes = 0;
      while (true) {
        const { done, value } = await reader.read();
        if (done) break;
        totalBytes += value.byteLength;
        if (totalBytes > MAX_API_PAGE_BYTES) {
          await reader.cancel();
          fail("authorized GitHub API response exceeds the page size limit");
        }
        chunks.push(Buffer.from(value));
      }
      const text = new TextDecoder("utf-8", { fatal: true }).decode(Buffer.concat(chunks));
      return JSON.parse(text);
    } catch {
      fail("authorized GitHub API response was oversized, timed out, or malformed");
    }
  }

  async getRun(repository, runId) {
    return this.requestJson(`repos/${repository}/actions/runs/${runId}`);
  }

  async getJobs(repository, runId, attempt) {
    const jobs = [];
    const seenIds = new Set();
    let expectedTotal = null;
    for (let page = 1; page <= MAX_ISSUE_PAGES; page += 1) {
      const result = await this.requestJson(`repos/${repository}/actions/runs/${runId}/attempts/${attempt}/jobs`, { per_page: PAGE_SIZE, page });
      if (!result || !Array.isArray(result.jobs) || result.jobs.length > PAGE_SIZE || !Number.isSafeInteger(result.total_count) || result.total_count < 0) {
        fail("attempt-specific job inventory page is malformed");
      }
      if (expectedTotal === null) expectedTotal = result.total_count;
      if (result.total_count !== expectedTotal) fail("attempt-specific job inventory total changed during pagination");
      for (const job of result.jobs) {
        if (!job || !Number.isSafeInteger(Number(job.id)) || Number(job.id) <= 0 || seenIds.has(Number(job.id))) {
          fail("attempt-specific job inventory contains a malformed or duplicate job");
        }
        seenIds.add(Number(job.id));
      }
      jobs.push(...result.jobs);
      if (result.jobs.length < PAGE_SIZE) {
        if (result.total_count !== jobs.length) {
          fail("attempt-specific job inventory pagination is incomplete");
        }
        return jobs;
      }
    }
    fail("attempt-specific job inventory reached the pagination safety limit");
  }

  async getJobLog(repository, runId, attempt, jobId) {
    const token = this.token;
    let text;
    try {
      text = execFileSync("gh", ["run", "view", String(runId), "--attempt", String(attempt), "--job", String(jobId), "--log", "--repo", `github.com/${repository}`], {
        encoding: "utf8",
        timeout: 60_000,
        maxBuffer: MAX_LOG_BYTES,
        env: { ...process.env, GH_TOKEN: token },
        stdio: ["ignore", "pipe", "pipe"],
      });
    } catch (error) {
      const diagnostic = `${error?.stdout || ""}\n${error?.stderr || ""}`;
      const missing = /\bHTTP\s+(404|410)\b/i.exec(diagnostic);
      if (missing) return { available: false, status: Number(missing[1]) };
      fail("authorized attempt-specific job log read failed");
    }
    return { available: true, text };
  }

  async listIssues(repository, page, perPage) {
    const result = await this.requestJson(`repos/${repository}/issues`, {
      state: "open",
      labels: TRACKING_LABEL,
      sort: "created",
      direction: "asc",
      per_page: perPage,
      page,
    });
    if (!Array.isArray(result)) fail("open agentic-workflows issue inventory is malformed");
    return result;
  }
}

function parseOptions(argv) {
  const options = {};
  while (argv.length > 0) {
    const flag = argv.shift();
    if (!flag.startsWith("--") || argv.length === 0) fail("invalid command-line options");
    const name = flag.slice(2);
    if (Object.prototype.hasOwnProperty.call(options, name)) fail(`duplicate option --${name}`);
    options[name] = argv.shift();
  }
  return options;
}

function requireOptions(options, names) {
  for (const name of names) {
    if (!options[name]) fail(`missing required option --${name}`);
  }
}

function readCliIds(options) {
  requireOptions(options, ["repo", "run", "attempt", "job"]);
  return {
    repository: options.repo,
    runId: positiveInteger(options.run, "source run ID"),
    attempt: positiveInteger(options.attempt, "source attempt"),
    jobId: positiveInteger(options.job, "job ID"),
  };
}

function usage() {
  return [
    "Usage:",
    "  node .github/scripts/aw_failure_recovery.cjs review --repo OWNER/REPO --run ID --attempt N --job ID --prefetch FILE",
    "  node .github/scripts/aw_failure_recovery.cjs reread --repo OWNER/REPO --run ID --attempt N --job ID",
    "  node .github/scripts/aw_failure_recovery.cjs capture --repo OWNER/REPO --run ID --attempt N --job ID --prefetch FILE --record FILE --signature FILE",
    "  node .github/scripts/aw_failure_recovery.cjs resume --repo OWNER/REPO --run ID --attempt N --job ID --record FILE --signature FILE",
  ].join("\n");
}

async function main(argv = process.argv.slice(2)) {
  const command = argv.shift();
  if (!command || command === "--help" || command === "help") {
    process.stdout.write(`${usage()}\n`);
    return 0;
  }
  try {
    const options = parseOptions(argv);
    const ids = readCliIds(options);
    const token = process.env.GH_TOKEN || process.env.GITHUB_TOKEN;
    const api = new GitHubReadClient({ token });
    let result;

    if (command === "review") {
      requireOptions(options, ["prefetch"]);
      result = await reviewPrefetch({ ids, payload: readPrefetchFile(options.prefetch), api });
    } else if (command === "reread") {
      result = await rereadSource({ ids, api });
    } else if (command === "capture") {
      requireOptions(options, ["prefetch", "record", "signature"]);
      result = await capturePrefetch({
        ids,
        payload: readPrefetchFile(options.prefetch),
        api,
        key: getHmacKey(),
        recordPath: options.record,
        signaturePath: options.signature,
      });
    } else if (command === "resume") {
      requireOptions(options, ["record", "signature"]);
      result = await resumeHandoff({
        ids,
        recordPath: options.record,
        signaturePath: options.signature,
        api,
        key: getHmacKey(),
      });
    } else {
      fail(`unknown command: ${command}`);
    }

    process.stdout.write(`${JSON.stringify(result, null, 2)}\n`);
  } catch (error) {
    process.stdout.write(`${JSON.stringify(incomplete(error instanceof RecoveryError ? error.reason : "recovery input or authorized source is unavailable"), null, 2)}\n`);
  }
  return 0;
}

if (require.main === module) {
  main().then(
    code => {
      process.exitCode = code;
    },
    () => {
      process.stdout.write(`${JSON.stringify(incomplete("recovery could not complete"))}\n`);
    }
  );
}

module.exports = {
  GitHubReadClient,
  RecoveryError,
  captureErrorWindow,
  capturePrefetch,
  classifyInventory,
  deriveSignature,
  fetchCompleteInventory,
  getHmacKey,
  headlineOnlyRecovery,
  normalizeNpmStep,
  readSourceEvidence,
  rereadSource,
  resumeHandoff,
  reviewPrefetch,
  signRecord,
  verifyRecordBytes,
  writeHandoff,
};
