// Smoke program for the experimental program engine (.github/workflows/smoke-program.md).
// Uses Node built-ins only; gh-aw is reached through the safeoutputs CLI on PATH.
import { execFileSync } from "node:child_process";

// gh-aw-owned credentials that the agent sandbox must never receive. Model credential
// names are not checked: AWF hands the sandbox placeholder values for them.
const forbidden: string[] = ["GH_AW_WORK_QUEUE_TOKEN", "GH_AW_GITHUB_TOKEN", "GH_AW_GITHUB_MCP_SERVER_TOKEN", "GITHUB_MCP_SERVER_TOKEN"];
const leaked = forbidden.filter(name => process.env[name] !== undefined);
if (leaked.length > 0) throw new Error(`Program received credentials: ${leaked.join(", ")}`);
if (!process.env.GH_AW_PROGRAM) throw new Error("GH_AW_PROGRAM is not set");

execFileSync("safeoutputs", ["--help"], { stdio: ["ignore", "ignore", "inherit"] });

const message = `Program smoke completed: node ${process.version}`;
const response = execFileSync("safeoutputs", ["noop", JSON.stringify({ message }), "--json"], {
  encoding: "utf8",
  stdio: ["ignore", "pipe", "inherit"],
});
const body = JSON.parse(response) as { error?: unknown; result?: { isError?: boolean } };
if (body.error || body.result?.isError) throw new Error(`safeoutputs noop failed: ${response}`);
console.log(message);
