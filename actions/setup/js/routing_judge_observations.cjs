// @ts-check
"use strict";

/** @param {unknown} value */
function routingFailureStreak(value) {
  if (!value || typeof value !== "object" || !("failures" in value && "excused" in value && "models" in value)) return;
  const { failures, excused, models } = value;
  if (typeof failures !== "number" || !Number.isInteger(failures) || failures < 3 || failures > 20) return;
  if (typeof excused !== "number" || !Number.isInteger(excused) || excused < 0 || excused > failures) return;
  if (!Array.isArray(models) || !models.length || models.length > failures || new Set(models).size !== models.length) return;
  if (!models.every(model => typeof model === "string" && /^[a-z0-9][a-z0-9._:-]{0,127}$/.test(model))) return;
  return { failures, excused, models };
}

module.exports = { routingFailureStreak };
