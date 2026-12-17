// Vitest global setup of actions/setup/js: the work queue client
// (work_queue_client.cjs) runs the gh-aw binary. Build it once from this
// checkout unless GH_AW_WORK_QUEUE_CLI already names one (CI downloads a
// prebuilt binary). It lives outside actions/ so no action script builds Go.
import { execFileSync } from "node:child_process";
import path from "node:path";
import { fileURLToPath } from "node:url";

export default function setup() {
  if (process.env.GH_AW_WORK_QUEUE_CLI) return;
  const repoRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
  const binary = path.join(repoRoot, "actions", "setup", "js", ".cache", "gh-aw");
  execFileSync("go", ["build", "-o", binary, "./cmd/gh-aw"], { cwd: repoRoot, env: { ...process.env, CGO_ENABLED: "0" }, stdio: "inherit" });
  process.env.GH_AW_WORK_QUEUE_CLI = binary;
}
