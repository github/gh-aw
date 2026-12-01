// @ts-check
"use strict";

/**
 * Shared provider-name registry and canonical normalizer for setup scripts.
 *
 * Kept dependency-free (no shim.cjs) so pure log/session parsers such as
 * resolve_model_alias.cjs can normalize providers without initializing GitHub
 * Actions globals. Re-exported by awf_reflect.cjs.
 */

const REFLECT_PROVIDER_ALIASES = Object.freeze({
  // Keep GitHub/OpenAI/Anthropic aliases aligned with pkg/workflow/llm_provider.go (llmProviderAliases).
  github: new Set(["github", "copilot", "github-copilot", "github_models"]),
  openai: new Set(["openai", "codex"]),
  anthropic: new Set(["anthropic"]),
  gemini: new Set(["gemini", "google"]),
});

// Model and selector code calls GitHub Copilot "copilot"; REFLECT_PROVIDER_ALIASES keeps
// the "github" key for workflow harnesses that index by GH_AW_LLM_PROVIDER.
const CANONICAL_PROVIDER_BY_REFLECT_KEY = Object.freeze({
  github: "copilot",
});

/**
 * Normalize provider IDs used in reflect/provider resolution.
 *
 * @param {unknown} provider
 * @param {string} [fallback]
 * @returns {string}
 */
function normalizeReflectProviderName(provider, fallback = "") {
  const normalized = String(provider || "")
    .toLowerCase()
    .trim();
  return normalized || fallback;
}

/**
 * Find the /reflect alias entry containing a normalized provider name, or null when unknown.
 *
 * @param {string} normalized
 * @returns {[string, Set<string>] | null}
 */
function findReflectProviderEntry(normalized) {
  if (!normalized) return null;
  for (const entry of Object.entries(REFLECT_PROVIDER_ALIASES)) {
    if (entry[1].has(normalized)) return entry;
  }
  return null;
}

/**
 * Normalize a provider name into the canonical provider ID used for model and selector work
 * ("copilot", "openai", "anthropic", "gemini", or the lower-cased trimmed raw name).
 *
 * @param {unknown} provider
 * @param {string} [fallback]
 * @returns {string}
 */
function canonicalProviderName(provider, fallback = "") {
  const normalized = normalizeReflectProviderName(provider) || normalizeReflectProviderName(fallback);
  if (!normalized) return "";
  const match = findReflectProviderEntry(normalized);
  return match ? CANONICAL_PROVIDER_BY_REFLECT_KEY[match[0]] || match[0] : normalized;
}

/**
 * Return the /reflect alias set for any spelling of a known provider, or null when unknown.
 *
 * @param {unknown} provider
 * @returns {Set<string> | null}
 */
function reflectProviderAliases(provider) {
  return findReflectProviderEntry(normalizeReflectProviderName(provider))?.[1] || null;
}

module.exports = {
  REFLECT_PROVIDER_ALIASES,
  canonicalProviderName,
  normalizeReflectProviderName,
  reflectProviderAliases,
};
