// @ts-check

/**
 * @typedef {{op: string, experiment?: string, variant?: string, args?: Condition[]}} Condition
 * @param {Condition} condition
 * @param {Record<string, string>} assignments
 * @param {Record<string, string[]>} variants
 * @returns {boolean}
 */
function evaluate(condition, assignments, variants) {
  const { op, experiment, variant, args } = condition;
  switch (op) {
    case "true":
    case "false":
      return op === "true";
    case "==":
    case "!=": {
      if (!experiment || !variant) break;
      if (!Object.hasOwn(assignments, experiment) || !Object.hasOwn(variants, experiment) || !variants[experiment].includes(assignments[experiment])) {
        throw new Error(`Missing or invalid assignment for experiments.${experiment}`);
      }
      return (assignments[experiment] === variant) === (op === "==");
    }
    case "!":
      if (args?.length === 1) return !evaluate(args[0], assignments, variants);
      break;
    case "&&":
    case "||": {
      if (!Array.isArray(args) || args.length < 2) break;
      // Check every reference even when a preceding operand determines the result.
      const results = args.map(arg => evaluate(arg, assignments, variants));
      return op === "&&" ? results.every(Boolean) : results.some(Boolean);
    }
  }
  throw new Error("Invalid compiled skill condition");
}

function main() {
  const { conditions, variants } = JSON.parse(process.env.GH_AW_SKILL_CONDITIONS || "");
  let assignments;
  try {
    assignments = JSON.parse(process.env.GH_AW_SKILL_ASSIGNMENTS || "{}");
  } catch (error) {
    throw new Error("Cannot evaluate skill enablement: invalid experiment assignment JSON", { cause: error });
  }
  const decisions = {};
  for (const [index, condition] of Object.entries(conditions)) {
    try {
      decisions[index] = evaluate(condition, assignments, variants);
    } catch (error) {
      throw new Error(`Cannot evaluate skills[${Number(index) - 1}].enabled: ${error instanceof Error ? error.message : String(error)}`, { cause: error });
    }
  }
  core.setOutput("decisions", JSON.stringify(decisions));
  for (const [index, enabled] of Object.entries(decisions)) core.setOutput(`skill_${index}`, String(enabled));
}

module.exports = { main };
