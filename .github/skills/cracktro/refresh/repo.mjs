// Resolves the GitHub repository (owner/name) that cracktro refresh scripts measure from context, never a
// hard-coded slug: $REPO, $GH_REPO ([HOST/]OWNER/REPO), $GITHUB_REPOSITORY, `gh repo view` in this checkout,
// then the `origin` remote URL. Shell scripts use the twin repo.sh. Usage: import { repo } from "./repo.mjs"; const REPO = repo();
import { execFileSync } from "node:child_process";
import { fileURLToPath } from "node:url";

const SLUG = /^[\w.-]+\/[\w.-]+$/;
const CWD = fileURLToPath(new URL(".", import.meta.url));

const tryRun = (cmd, args) => {
  try {
    return execFileSync(cmd, args, { cwd: CWD, encoding: "utf8", stdio: ["ignore", "pipe", "ignore"] }).trim();
  } catch {
    return "";
  }
};

// owner/name from an https, ssh or scp-style git remote URL; "" when it is not a two-segment repository path.
export const parseRemote = url => {
  const m = /^(?:[a-z+]+:\/\/(?:[^@/]+@)?[^/]+\/|[^@:/]+@[^:]+:)(.+)$/i.exec((url || "").trim());
  const path = m ? m[1].replace(/\/+$/, "").replace(/\.git$/, "") : "";
  return SLUG.test(path) ? path : "";
};

// owner/name from an env value: OWNER/REPO, or HOST/OWNER/REPO as gh accepts in GH_REPO.
const fromEnv = v => {
  const s = (v || "").trim().replace(/^[^/]+\/([^/]+\/[^/]+)$/, "$1");
  return SLUG.test(s) ? s : "";
};

export const resolveRepo = (env = process.env, run = tryRun) => {
  const r =
    fromEnv(env.REPO) ||
    fromEnv(env.GH_REPO) ||
    fromEnv(env.GITHUB_REPOSITORY) ||
    fromEnv(run("gh", ["repo", "view", "--json", "nameWithOwner", "--jq", ".nameWithOwner"])) ||
    parseRemote(run("git", ["remote", "get-url", "origin"]));
  if (!r) throw new Error("cracktro: cannot resolve the repository; set REPO=owner/name or run inside a GitHub checkout");
  return r;
};

// Memoized resolveRepo(); call it only on paths that need the GitHub repository, so importing this module has no side effects.
let cached;
export const repo = () => (cached ??= resolveRepo());
