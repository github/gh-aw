// @ts-check
"use strict";

const fs = require("node:fs");
const path = require("node:path");
const { debuglog, parseArgs } = require("node:util");
const { renderSystemPrompt, resolveMode } = require("../system_prompt.cjs");
const { writeBundle } = require("../system_prompt_skills.cjs");
const { estimateTokens } = require("../estimate_tokens.cjs");
const { getErrorMessage } = require("../error_helpers.cjs");
const debug = debuglog("gh-aw-system-prompt");

/** @param {string} file @param {"features" | "environment"} kind */
function readFixture(file, kind) {
  try {
    return JSON.parse(fs.readFileSync(file, "utf8"));
  } catch (cause) {
    throw new Error(`Cannot read the system prompt ${kind} fixture as JSON`, { cause });
  }
}

function main() {
  const { values } = parseArgs({
    options: { features: { type: "string" }, env: { type: "string" }, mode: { type: "string", default: "compare" }, out: { type: "string" }, load: { type: "string", multiple: true } },
  });
  if (!values.features || !values.env || !values.out) {
    throw new Error("Usage: render_system_prompt.cjs --features FILE --env FILE --out NEW_DIRECTORY [--mode eager|lazy|compare] [--load aw-SKILL]");
  }
  const features = readFixture(values.features, "features");
  const env = readFixture(values.env, "environment");
  if (!env || typeof env !== "object" || Array.isArray(env) || Object.values(env).some(value => typeof value !== "string")) throw new Error("Environment fixture must be an object of strings");
  const promptsDir = path.resolve(__dirname, "../../md");
  const modes = values.mode === "compare" ? /** @type {const} */ ["eager", "lazy"] : [resolveMode(values.mode, debug)];
  const rendered = modes.map(mode => renderSystemPrompt(features, env, { mode, promptsDir, debug }));
  const lazy = rendered.find(result => result.mode === "lazy");
  const eager = rendered.find(result => result.mode === "eager");
  const loads = new Set(values.load);
  for (const name of loads) {
    if (!lazy?.skills.some(skill => skill.name === name)) throw new Error("Requested skill is not in the lazy inventory");
  }
  fs.mkdirSync(values.out);
  for (const result of rendered) writeBundle(path.join(values.out, result.mode), result);
  if (lazy && eager) {
    const discovery = lazy.skills.map(skill => `${skill.metadata}${skill.name}/SKILL.md`).join("\n");
    const discoveryTokens = estimateTokens(discovery);
    const ambient = lazy.estimate + discoveryTokens;
    const reduction = eager.estimate - ambient;
    const comparison = {
      measurement: "Estimated (four characters per token). Discovery proxy includes skill metadata and relative paths, not actual engine serialization or tool schemas.",
      eagerTokens: eager.estimate,
      lazyRoutingTokens: lazy.estimate,
      lazyDiscoveryTokens: discoveryTokens,
      lazyInitialTokens: ambient,
      lazyRoutingWords: lazy.content.trim().split(/\s+/).length,
      initialReductionTokens: reduction,
      initialReductionPercent: (100 * reduction) / eager.estimate,
      initialPlusSelectedSkillTokens: ambient + lazy.skills.filter(skill => loads.has(skill.name)).reduce((total, skill) => total + estimateTokens(skill.content), 0),
      skills: lazy.skills.map(skill => ({
        name: skill.name,
        selectedForLoadEstimate: loads.has(skill.name),
        routeTokens: estimateTokens(skill.route),
        fullTokens: estimateTokens(skill.content),
        discoveryTokens: estimateTokens(`${skill.metadata}${skill.name}/SKILL.md`),
        templates: skill.templates,
      })),
      selected: lazy.selected,
      unresolved: lazy.unresolved,
      duplicates: lazy.duplicates,
    };
    fs.writeFileSync(path.join(values.out, "comparison.json"), JSON.stringify(comparison, null, 2) + "\n");
    fs.writeFileSync(
      path.join(values.out, "comparison.md"),
      [
        "# Estimated AW instructional context",
        "",
        comparison.measurement,
        "",
        `Eager: ${comparison.eagerTokens}; lazy: ${ambient} (${lazy.estimate} routing + ${discoveryTokens} discovery); reduction: ${comparison.initialReductionPercent.toFixed(1)}%.`,
        `Initial plus selected skills: ${comparison.initialPlusSelectedSkillTokens} tokens.`,
        "",
      ].join("\n")
    );
  }
  const unresolved = [...new Set(rendered.flatMap(result => result.unresolved))];
  if (unresolved.length) throw new Error(`Unresolved AW system template variables (${unresolved.length}); check packaged prompt resources`);
}

try {
  main();
} catch (error) {
  console.error(getErrorMessage(error));
  process.exitCode = 1;
}
