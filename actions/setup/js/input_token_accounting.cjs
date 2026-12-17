// @ts-check

/** @param {string} provider */
function normalizeProvider(provider) {
  const normalized = String(provider || "")
    .trim()
    .toLowerCase();
  if (normalized === "github" || normalized === "copilot" || normalized === "github_models") return "github-copilot";
  return normalized;
}

/** @param {string} provider */
function providerIncludesCacheReadsInInput(provider) {
  switch (normalizeProvider(provider)) {
    case "":
    case "openai":
    case "azure-openai":
    case "azure_openai":
    case "github-copilot":
      return true;
    default:
      return false;
  }
}

/**
 * Resolve input-token totals using the same cache semantics as AI-credit pricing.
 * @param {{provider: string, inputTokens: number|null, cacheReadTokens: number|null, cacheWriteTokens: number|null, inputTokensIncludeCache?: boolean}} usage
 * @returns {number | undefined}
 */
function computeInclusiveInputTokens({ provider, inputTokens, cacheReadTokens, cacheWriteTokens, inputTokensIncludeCache }) {
  if (inputTokens === null || !Number.isFinite(inputTokens) || inputTokens < 0) return undefined;
  if (inputTokensIncludeCache === true) return inputTokens;
  if (cacheReadTokens === null || cacheWriteTokens === null || !Number.isFinite(cacheReadTokens) || !Number.isFinite(cacheWriteTokens) || cacheReadTokens < 0 || cacheWriteTokens < 0) return undefined;
  if (inputTokensIncludeCache === false) return inputTokens + cacheReadTokens + cacheWriteTokens;
  if (providerIncludesCacheReadsInInput(provider)) return Math.max(inputTokens - cacheReadTokens, 0) + cacheReadTokens + cacheWriteTokens;
  return inputTokens + cacheReadTokens + cacheWriteTokens;
}

module.exports = { computeInclusiveInputTokens, normalizeProvider, providerIncludesCacheReadsInInput };
