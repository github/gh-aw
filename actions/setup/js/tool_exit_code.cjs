// @ts-check
"use strict";

/** @param {unknown} exitCode @returns {boolean} */
function isNonzeroToolExitCode(exitCode) {
  return typeof exitCode === "number" && exitCode !== 0;
}

module.exports = { isNonzeroToolExitCode };
