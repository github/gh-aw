// @ts-check
"use strict";

/** @param {unknown} model @returns {model is string} */
function isValidAWFWireModel(model) {
  return typeof model === "string" && model.length <= 128 && /^[A-Za-z0-9._/:@-]+$/.test(model);
}

module.exports = { isValidAWFWireModel };
