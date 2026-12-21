// @ts-check
"use strict";

// Golden expectations shared with Go: specs/work-queue/fixtures/golden/<family>/<name>.jsonl
// (pkg/workqueue/differential_test.go). A result line longer than 2,048 bytes
// is stored as {"bytes":N,"sha256":…}.

const { readFileSync } = require("node:fs");
const path = require("node:path");
const { canonicalValue, errorCode, sha256Text } = require("./work_queue_codec.cjs");

const GOLDEN_DIR = path.join(__dirname, "..", "..", "..", "specs", "work-queue", "fixtures", "golden");
/** Bounds a golden line stored verbatim (Go goldenInlineBytes). */
const GOLDEN_INLINE_BYTES = 2048;

/**
 * The stored form of one result line (Go goldenLine).
 * @param {string} line
 * @returns {string}
 */
function goldenLine(line) {
  const bytes = Buffer.byteLength(line, "utf8");
  return bytes <= GOLDEN_INLINE_BYTES ? line : `{"bytes":${bytes},"sha256":"${sha256Text(line)}"}`;
}

/**
 * The lines of golden <family>/<name>.jsonl; [] for an empty file.
 * @param {string} family
 * @param {string} name
 * @returns {string[]}
 */
function goldenLines(family, name) {
  const data = readFileSync(path.join(GOLDEN_DIR, family, `${name}.jsonl`), "utf8");
  const text = data.endsWith("\n") ? data.slice(0, -1) : data;
  return text === "" ? [] : text.split("\n");
}

/**
 * The comparison key of a failure: the protocol code, else the message (Go errorKey).
 * @param {unknown} error
 * @returns {string}
 */
function errorKey(error) {
  return errorCode(error) || (error instanceof Error ? error.message : String(error));
}

/**
 * A result rendered as a golden line (Go oracleResult): {ok:true,value} or {ok:false,code}.
 * @param {unknown} value
 * @param {unknown} [error] a failure; undefined for success
 * @returns {string}
 */
function resultLine(value, error) {
  return canonicalValue(error === undefined ? { ok: true, value: value === undefined ? null : value } : { ok: false, code: errorKey(error) });
}

/**
 * The golden line of calling fn.
 * @param {() => unknown} fn
 * @returns {string}
 */
function oracleResult(fn) {
  let value;
  try {
    value = fn();
  } catch (error) {
    return resultLine(undefined, error);
  }
  return resultLine(value);
}

/**
 * The golden line of awaiting fn.
 * @param {() => Promise<unknown>} fn
 * @returns {Promise<string>}
 */
async function oracleResultAsync(fn) {
  let value;
  try {
    value = await fn();
  } catch (error) {
    return resultLine(undefined, error);
  }
  return resultLine(value);
}

/**
 * Whether a result line equals its golden expectation (Go oracleMatches).
 * @param {string} expected
 * @param {string} actual
 * @returns {boolean}
 */
function goldenMatches(expected, actual) {
  return expected === actual || goldenLine(actual) === expected;
}

/**
 * Asserts the result lines equal golden <family>/<name>.jsonl, reporting up to
 * 50 mismatches with the label of each case (Go requireOracle).
 * @param {string} family
 * @param {string} name
 * @param {string[]} lines
 * @param {string[]} [labels]
 */
function expectGolden(family, name, lines, labels = []) {
  const expected = goldenLines(family, name);
  if (lines.length !== expected.length) {
    throw new Error(`golden ${family}/${name}.jsonl has ${expected.length} cases, got ${lines.length}`);
  }
  const report = [];
  let mismatches = 0;
  for (let index = 0; index < expected.length; index++) {
    if (goldenMatches(expected[index], lines[index])) {
      continue;
    }
    mismatches++;
    if (mismatches <= 50) {
      const actual = lines[index];
      let start = 0;
      while (start < actual.length && start < expected[index].length && actual[start] === expected[index][start]) {
        start++;
      }
      start = Math.max(0, start - 120);
      report.push(`case ${index} (${labels[index] ?? ""}) differs at ${start}\n js: …${actual.slice(start, start + 400)}\n golden: …${expected[index].slice(start, start + 400)}`);
    }
  }
  if (mismatches > 0) {
    throw new Error(`${mismatches} of ${expected.length} cases of golden ${family}/${name}.jsonl differ\n${report.join("\n")}`);
  }
}

module.exports = { GOLDEN_DIR, goldenLine, goldenLines, errorKey, resultLine, oracleResult, oracleResultAsync, goldenMatches, expectGolden };
