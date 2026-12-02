// @ts-check

// Shared by firewall credential context and fixed execution classifications.
const FIREWALL_AUTH_PROVIDER_HOSTS = [
  { provider: "GitHub Copilot", pattern: /^(?:[a-z0-9-]+\.)*githubcopilot\.com$/i, credential: "`COPILOT_GITHUB_TOKEN`" },
  { provider: "OpenAI Codex", pattern: /^api\.openai\.com$/i, credential: "`CODEX_API_KEY` / `OPENAI_API_KEY`" },
  { provider: "Anthropic Claude", pattern: /^api\.anthropic\.com$/i, credential: "`ANTHROPIC_API_KEY`" },
  { provider: "Google Gemini", pattern: /^generativelanguage\.googleapis\.com$/i, credential: "`GEMINI_API_KEY`" },
];

/** Match only an attributed catalogue diagnostic; never copy URLs or payloads. @param {string} line */
function isCopilotModelsAuthDiagnostic(line) {
  const match = line.match(/^\[(copilot-harness|awf-reflect)\]\s*(?:\d{4}-\d{2}-\d{2}T\S+\s+)?awf-reflect: models fetch returned 401 for (https?:\/\/\S+)/);
  if (!match) return false;
  try {
    const url = new URL(match[2]);
    if (url.pathname !== "/models" && url.pathname !== "/v1/models") return false;
    if (url.username || url.password) return false;
    const copilot = FIREWALL_AUTH_PROVIDER_HOSTS.find(entry => entry.provider === "GitHub Copilot");
    // The Copilot harness supplies provider attribution for the local API proxy.
    const proxy = match[1] === "copilot-harness" && /^(?:api-proxy|host\.docker\.internal|localhost|127(?:\.\d{1,3}){3}|10(?:\.\d{1,3}){3}|192\.168(?:\.\d{1,3}){2}|172\.(?:1[6-9]|2\d|3[01])(?:\.\d{1,3}){2})$/.test(url.hostname);
    return Boolean(copilot?.pattern.test(url.hostname) || proxy);
  } catch {
    return false;
  }
}

module.exports = { FIREWALL_AUTH_PROVIDER_HOSTS, isCopilotModelsAuthDiagnostic };
