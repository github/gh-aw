// Job-specific context only: inference still uses the main Gemini/Agy harnesses.
const fs = require("node:fs");
const path = require("node:path");

function prepareGoogleDetector(engine, env, workspace) {
  const home = fs.mkdtempSync(path.join(workspace, "home-"));
  env.HOME = home;
  env.GEMINI_CLI_HOME = home;
  env.XDG_CONFIG_HOME = path.join(home, ".config");
  env.XDG_CACHE_HOME = path.join(home, ".cache");
  for (const key of ["GH_AW_MCP_CONFIG", "GH_AW_DURABLE_SESSION_DIR", "GH_AW_DURABLE_STORAGE", "GEMINI_SYSTEM_MD", "GEMINI_CLI_SYSTEM_SETTINGS_PATH", "GEMINI_CLI_SYSTEM_DEFAULTS_PATH"]) delete env[key];
  if (engine === "gemini") {
    const config = JSON.parse(env.GH_AW_GEMINI_BASE_CONFIG || "{}");
    config.mcpServers = {};
    config.context = { ...config.context, fileName: [] };
    const directory = path.join(workspace, ".gemini");
    fs.mkdirSync(directory, { recursive: true, mode: 0o700 });
    fs.writeFileSync(path.join(directory, "settings.json"), JSON.stringify(config), { mode: 0o600, flag: "wx" });
    // The compiler excludes the real key; authentication belongs to AWF.
    env.GEMINI_API_KEY = "awf-proxy";
  }
}

module.exports = { prepareGoogleDetector };
