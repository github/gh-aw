// Job-specific context only: inference still uses the main Gemini/Agy harnesses.
const fs = require("node:fs");
const path = require("node:path");

function prepareGoogleDetector(engine, env, workspace, artifactsDir, sink) {
  const home = fs.mkdtempSync(path.join(workspace, "home-"));
  env.HOME = home;
  env.GEMINI_CLI_HOME = home;
  env.XDG_CONFIG_HOME = path.join(home, ".config");
  env.XDG_CACHE_HOME = path.join(home, ".cache");
  // Keep an explicitly staged telemetry destination (including ARC/DinD), but
  // do not fall back to the read-only host evidence tree inside detection.
  env.GH_AW_HARNESS_TELEMETRY_DIR ||= workspace;
  for (const key of ["GH_AW_MCP_CONFIG", "GH_AW_DURABLE_SESSION_DIR", "GH_AW_DURABLE_STORAGE", "GEMINI_SYSTEM_MD", "GEMINI_CLI_SYSTEM_SETTINGS_PATH", "GEMINI_CLI_SYSTEM_DEFAULTS_PATH"]) delete env[key];
  if (engine === "gemini") {
    const config = JSON.parse(env.GH_AW_GEMINI_BASE_CONFIG || "{}");
    config.mcpServers = {};
    // Match AWF's minimal auth pin after discarding inherited system settings.
    // Gemini otherwise infers unsupported gateway auth from the proxy URL.
    // Vertex and Google-account modes select their own authentication first.
    if (env.GOOGLE_GENAI_USE_VERTEXAI !== "true" && env.GOOGLE_GENAI_USE_GCA !== "true") {
      config.security = { ...config.security, auth: { selectedType: "gemini-api-key" } };
    }
    // The working directory is already a root. Only expose the resolved input
    // and candidate directories; the reporting shim lives outside these roots.
    config.context = { ...config.context, fileName: [], includeDirectories: [...new Set([artifactsDir, sink && path.dirname(sink)].filter(Boolean))] };
    const directory = path.join(workspace, ".gemini");
    fs.mkdirSync(directory, { recursive: true, mode: 0o700 });
    fs.writeFileSync(path.join(directory, "settings.json"), JSON.stringify(config), { mode: 0o600, flag: "wx" });
    // The compiler excludes the real key; authentication belongs to AWF.
    env.GEMINI_API_KEY = "awf-proxy";
    if (!env.GH_AW_GEMINI_PROXY_URL) throw new Error("Gemini detection requires the compiled AWF proxy URL");
    env.GEMINI_API_BASE_URL = env.GH_AW_GEMINI_PROXY_URL;
  }
}

module.exports = { prepareGoogleDetector };
