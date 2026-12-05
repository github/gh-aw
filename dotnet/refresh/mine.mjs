// Read-only miner: inventories agentic workflows (.md with sibling .lock.yml) across public dotnet/* repos
// and measures a 30-day window. Usage: node refresh/mine.mjs <aw-repos.tsv> <out.json> [since=YYYY-MM-DD]
import { execFileSync } from "node:child_process";
import { readFileSync, writeFileSync } from "node:fs";
const [tsv, out, since = new Date(Date.now() - 30 * 864e5).toISOString().slice(0, 10)] = process.argv.slice(2);
const gh = (...a) => {
  try {
    return execFileSync("gh", a, { encoding: "utf8", maxBuffer: 1 << 26, stdio: ["ignore", "pipe", "ignore"] });
  } catch {
    return "";
  }
};
const json = (...a) => {
  const t = gh(...a);
  try {
    return JSON.parse(t);
  } catch {
    return null;
  }
};
const sleep = ms => execFileSync("sleep", [String(ms / 1000)]);
const fm = src => {
  const m = /^---\n([\s\S]*?)\n---/.exec(src);
  return m ? m[1] : "";
};
const block = (y, key) => {
  const m = new RegExp(`^${key}:(.*)\\n((?:[ \\t].*\\n?|\\n)*)`, "m").exec(y + "\n");
  return m ? (m[1] + "\n" + m[2]).trim() : "";
};
const keysOf = b => [...b.matchAll(/^  ([a-z][a-z0-9-]*):/gm)].map(m => m[1]);
const triggers = on => {
  const k = new Set();
  if (/schedule|cron|daily|weekly|hourly/.test(on)) k.add("schedule");
  if (/slash_command|command:/.test(on)) k.add("command");
  if (/issues|issue_comment/.test(on)) k.add("issue");
  if (/pull_request/.test(on)) k.add("pr");
  if (/workflow_run|check_run|check_suite/.test(on)) k.add("ci");
  if (/label/.test(on)) k.add("label");
  if (/workflow_dispatch/.test(on)) k.add("manual");
  return [...k];
};
const OUTPUTS = new Set([
  "create-issue",
  "create-discussion",
  "create-pull-request",
  "add-comment",
  "add-labels",
  "remove-labels",
  "update-issue",
  "close-issue",
  "update-pull-request",
  "close-pull-request",
  "merge-pull-request",
  "push-to-pull-request-branch",
  "create-pull-request-review-comment",
  "submit-pull-request-review",
  "reply-to-pull-request-review-comment",
  "resolve-pull-request-review-thread",
  "mark-pull-request-as-ready-for-review",
  "set-issue-type",
  "assign-to-agent",
  "assign-to-user",
  "dispatch-workflow",
  "create-agent-session",
  "upload-asset",
  "update-release",
  "create-code-scanning-alert",
  "link-sub-issue",
  "hide-comment",
]);
const rows = readFileSync(tsv, "utf8")
  .trim()
  .split("\n")
  .map(l => l.split("\t"));
const res = { since, snapshot: new Date().toISOString().slice(0, 10), repos: [] };
for (const [repo, locks] of rows) {
  const meta = json("api", `repos/${repo}`, "--jq", "{description,stargazers_count,language,visibility}") || {};
  const r = { repo, ...meta, aws: [] };
  for (const lock of locks.split(",")) {
    const id = lock.replace(/\.lock\.yml$/, "");
    const md = gh("api", `repos/${repo}/contents/.github/workflows/${id}.md`, "-H", "Accept: application/vnd.github.raw");
    const y = fm(md);
    const on = block(y, "on"),
      so = block(y, "safe-outputs"),
      eng = (/^engine:[ \t]*\n[ \t]+id:[ \t]*(\S+)/m.exec(y) || /^engine:[ \t]*(\S+)/m.exec(y) || [, "copilot"])[1];
    let runs;
    try {
      const response = execFileSync(
        "gh",
        [
          "api",
          `repos/${repo}/actions/workflows/${lock}/runs?created=%3E%3D${since}&per_page=100`,
          "--jq",
          '{total: .total_count, ok: [.workflow_runs[] | select(.conclusion=="success")] | length, done: [.workflow_runs[] | select(.status=="completed")] | length, skip: [.workflow_runs[] | select(.conclusion=="skipped")] | length}',
        ],
        { encoding: "utf8", maxBuffer: 1 << 26, stdio: ["ignore", "pipe", "pipe"] }
      );
      runs = JSON.parse(response);
      if (!runs || typeof runs !== "object" || Array.isArray(runs) || !["total", "ok", "done", "skip"].every(k => Number.isSafeInteger(runs[k]) && runs[k] >= 0)) {
        throw new Error("invalid run counts");
      }
    } catch (error) {
      throw new Error(`Failed to retrieve run history for ${repo}/${lock}: ${error.stderr?.trim() || error.message}`, { cause: error });
    }
    r.aws.push({
      id,
      name: (/^name:\s*(.+)$/m.exec(y) || [, id])[1].replace(/^["']|["']$/g, ""),
      description: (/^description:\s*(.+)$/m.exec(y) || [, ""])[1].replace(/^["'>|-]+|["']$/g, "").trim(),
      engine: eng.replace(/["']/g, ""),
      triggers: triggers(on),
      safe: keysOf(so).filter(k => OUTPUTS.has(k)),
      hasSource: md.length > 0,
      runs,
    });
  }
  for (const [k, q] of [
    ["prs", "is:pr"],
    ["issues", "is:issue"],
  ]) {
    sleep(2500);
    r[k] = json("api", "search/issues", "-X", "GET", "-f", `q=repo:${repo} ${q} created:>=${since} "gh-aw-workflow-id"`, "--jq", ".total_count") ?? null;
  }
  sleep(2500);
  r.mergedPrs = json("api", "search/issues", "-X", "GET", "-f", `q=repo:${repo} is:pr is:merged created:>=${since} "gh-aw-workflow-id"`, "--jq", ".total_count") ?? null;
  res.repos.push(r);
  console.error(repo, r.aws.length, r.prs, r.issues);
}
writeFileSync(out, JSON.stringify(res, null, 1));
