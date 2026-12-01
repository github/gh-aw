// Shared guard for the smoke programs (.github/workflows/smoke-program*.md).
import { execFileSync } from "node:child_process";

// gh-aw-owned credentials that the agent sandbox must never receive, even empty. Model
// credential names are not checked: AWF hands the sandbox placeholder values for them.
const FORBIDDEN = ["GH_AW_WORK_QUEUE_TOKEN", "GH_AW_GITHUB_TOKEN", "GH_AW_GITHUB_MCP_SERVER_TOKEN", "GITHUB_MCP_SERVER_TOKEN"];

export function assertProgramSandbox(): void {
  const leaked = FORBIDDEN.filter(name => process.env[name] !== undefined);
  if (leaked.length > 0) throw new Error(`Program received credentials: ${leaked.join(", ")}`);
  if (!process.env.GH_AW_PROGRAM) throw new Error("GH_AW_PROGRAM is not set");
  execFileSync("safeoutputs", ["--help"], { stdio: ["ignore", "ignore", "inherit"] });
}
