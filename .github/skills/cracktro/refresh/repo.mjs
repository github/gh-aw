// Resolves the GitHub repository (owner/name) that cracktro refresh scripts measure from context, never a
// hard-coded slug: $REPO, $GH_REPO ([HOST/]OWNER/REPO), $GITHUB_REPOSITORY, `gh repo view` in the current checkout,
// then the `origin` remote URL. gh and git run in the working directory (the user's checkout, wherever the skill is
// installed), else beside this file. Shell scripts use the twin repo.sh. Usage: import { repo } from "./repo.mjs"; const REPO = repo();
import { execFileSync } from "node:child_process";
import { fileURLToPath } from "node:url";

const SLUG = /^[\w.-]+\/[\w.-]+$/;
const HERE = fileURLToPath(new URL(".", import.meta.url));

const runIn = (cwd, cmd, args) => {
  try {
    return execFileSync(cmd, args, { cwd, encoding: "utf8", stdio: ["ignore", "pipe", "ignore"] }).trim();
  } catch {
    return "";
  }
};
const inCwd = (cmd, args) => runIn(process.cwd(), cmd, args);
const inHere = (cmd, args) => runIn(HERE, cmd, args);

// Root of the checkout the scripts read and write: `git rev-parse --show-toplevel` from the working directory, else the
// working directory itself. Never derived from this file's location, which differs per install (`gh skill install`).
export const repoRoot = (run = inCwd) => run("git", ["rev-parse", "--show-toplevel"]) || process.cwd();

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

// `runs` are command runners tried in order (working directory, then beside this file); each tries gh, then origin.
export const resolveRepo = (env = process.env, runs = [inCwd, inHere]) => {
  const fromCheckout = run =>
    fromEnv(run("gh", ["repo", "view", "--json", "nameWithOwner", "--jq", ".nameWithOwner"])) || parseRemote(run("git", ["remote", "get-url", "origin"]));
  let r = fromEnv(env.REPO) || fromEnv(env.GH_REPO) || fromEnv(env.GITHUB_REPOSITORY);
  for (const run of [runs].flat()) r ||= fromCheckout(run);
  if (!r) throw new Error("cracktro: cannot resolve the repository; set REPO=owner/name or run inside a GitHub checkout");
  return r;
};

// Memoized resolveRepo(); call it only on paths that need the GitHub repository, so importing this module has no side effects.
let cached;
export const repo = () => (cached ??= resolveRepo());
