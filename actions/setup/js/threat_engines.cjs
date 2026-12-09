// Bundled launch adapters. Imported harnesses use the common "imported" contract.
const engines = Object.freeze({
  copilot: { harness: "copilot_harness.cjs", modelEnv: "COPILOT_MODEL" },
  claude: { harness: "claude_harness.cjs", modelEnv: "ANTHROPIC_MODEL" },
  codex: { harness: "codex_harness.cjs" },
  pi: { harness: "threat_pi.cjs", modelEnv: "GH_AW_PI_MODEL" },
  gemini: { harness: "shell_harness.cjs", modelEnv: "GEMINI_MODEL" },
  agy: { harness: "agy_harness.cjs", modelEnv: "GH_AW_AGY_MODEL" },
});

function isDetectionConvention(convention) {
  return convention === "imported" || Object.hasOwn(engines, convention);
}

module.exports = { engines, isDetectionConvention };
