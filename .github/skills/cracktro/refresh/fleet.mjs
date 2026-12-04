#!/usr/bin/env node
// Mines the agentic workflow (AW) fleet of a GitHub owner's public repositories for an org deck, read-only (gh only,
// no secrets), and writes the deck's generated data file. Run from the repository root:
//   node .github/skills/cracktro/refresh/fleet.mjs --owner OWNER [--repos a,b] [--days 30] [--out FILE] [--var NAME]
//     [--snapshot YYYY-MM-DD] (default today, UTC; the window is the `days` whole days before it)
// Discovery: code search for compiled lock files (`gh-aw-metadata`) under each repository's root .github/workflows/
// (mirrors such as src/<repo>/.github are skipped), unless --repos names them. Per AW: front matter at the default
// branch head (pinned SHA), exact run counts by conclusion in the window, and one verbatim evidence excerpt (safe
// outputs, else triggers). `agent` = success + failure runs: the agent job ran; `skipped` runs stopped at activation.
// Without --out it prints the JSON. Clusters come from CLUSTERS below (job to be done, first match wins); edit the
// rules, never the generated file.
import { execFile } from "node:child_process";
import { writeFile } from "node:fs/promises";
import { promisify } from "node:util";
import { parseArgs } from "node:util";
import { pathToFileURL } from "node:url";

const sh = promisify(execFile);

// [id, title, test on "<file> <name> <description>", or on the safe-output kinds]
export const CLUSTERS = [
  ["ci", "CI health", /build-failure|ci-failure|ci-status|ci-postmortem|ci-quality|flake|devops-health|runtime-failure|failure-scan/],
  ["triage", "Triage and intake", /triage|labeler|duplicate|issue-check|repro|investigate|trace-regression|attention|closed-issue|tactics/],
  ["review", "Review", /review|radiator|malicious|security-scan|docs-check|artifact-audit/],
  ["improve", "Continuous improvement", /leak|fix-finder|simplifier|diet|refactor|repo-assist|autopilot|dreaming|safety-audit|state-machine|shepherd|monster|skill-runner|evaluate-tests|resource-lock|stale-reference/],
  ["upkeep", "Dependencies and upkeep", /update|deps|version|bundler|cswin32|stale|maintenance|corpus/],
  ["docs", "Docs and releases", /docs|release-notes|breaking-change|api-diff|markdown|link-checker|changelog|otel/],
  ["report", "Reports and insights", /status|insights|pulse|audit|monitor|observer|report/],
];
const BY_OUTPUT = [
  ["review", k => k.includes("create-pull-request-review-comment") || k.includes("submit-pull-request-review")],
  ["improve", k => k.includes("create-pull-request")],
  ["triage", k => k.includes("add-labels")],
  ["report", k => k.includes("create-issue") || k.includes("create-discussion")],
];
const NOT_OUTPUTS = new Set(["staged", "github-token", "threat-detection", "messages", "footer", "max-patch-size", "env", "runs-on", "mentions", "allowed-domains", "noop", "missing-tool", "missing-data", "report-incomplete", "jobs", "scripts", "app", "allowed-github-references", "concurrency-group", "id-token", "github-app", "activation-comments", "report-failure-as-issue", "steps", "needs", "dispatch-workflow", "upload-asset", "report-failed-jobs", "report-missing-tool", "report-missing-data", "max-bot-mentions", "urls", "data", "max-patch-files", "environment", "max", "target", "target-repo", "group-reports"]);
const EVENTS = /^(issues|issue_comment|pull_request|pull_request_target|pull_request_review|pull_request_review_comment|discussion|discussion_comment|push|release|workflow_run|check_run|check_suite|status|merge_group|create|delete|repository_dispatch)$/;

// The file name decides first, then name and description, then the safe outputs.
export const cluster = (file, text, outputs) => {
  const hit = [file, text].map(t => CLUSTERS.find(([, , re]) => re.test(t.toLowerCase()))).find(Boolean);
  return hit ? hit[0] : (BY_OUTPUT.find(([, f]) => f(outputs))?.[0] ?? "improve");
};

// Minimal front matter reader: top-level keys with their line ranges, and the direct children of a block key.
export const frontMatter = text => {
  const lines = text.replace(/\r\n/g, "\n").split("\n");
  if (lines[0].trim() !== "---") return null;
  const end = lines.indexOf("---", 1);
  if (end < 0) return null;
  const keys = {};
  let cur = null;
  for (let i = 1; i < end; i++) {
    const m = /^([A-Za-z0-9_"'-]+):\s*(.*?)\s*$/.exec(lines[i]);
    if (m) {
      cur = { key: m[1].replace(/["']/g, ""), value: m[2].replace(/\s+#.*$/, ""), from: i + 1, to: i + 1, kids: [] };
      keys[cur.key] = cur;
    } else if (cur && (/^\s/.test(lines[i]) || !lines[i].trim())) {
      if (lines[i].trim()) cur.to = i + 1;
      const k = /^(\s+)([A-Za-z0-9_"'-]+):\s*(.*?)\s*$/.exec(lines[i]);
      if (k && (cur.indent ??= k[1].length) === k[1].length) cur.kids.push({ key: k[2].replace(/["']/g, ""), value: k[3].replace(/\s+#.*$/, ""), line: i + 1 });
    }
  }
  return { keys, lines, end: end + 1 };
};

const unq = s => (s || "").replace(/^["'>|-]+\s*|["']$/g, "").trim();

export const describe = (file, text) => {
  const fm = frontMatter(text);
  if (!fm) return null;
  const k = fm.keys;
  const block = key => (k[key] ? fm.lines.slice(k[key].from, k[key].to).join(" ") : "");
  const on = k.on || k['"on"'] || k.true;
  const kids = on ? on.kids.map(x => x.key) : [];
  const onValue = on ? on.value : "";
  const triggers = [...new Set([...kids, ...(onValue ? onValue.replace(/[[\]]/g, "").split(/[\s,]+/).filter(Boolean) : [])])];
  const schedule = on?.kids.find(x => x.key === "schedule");
  const kind = triggers.some(t => /^(slash_command|command)$/.test(t))
    ? "command"
    : triggers.some(t => t === "label_command") || /labeled/.test(block("on"))
      ? "label"
      : schedule || triggers.includes("schedule")
        ? "schedule"
        : triggers.some(t => EVENTS.test(t))
          ? "event"
          : triggers.includes("workflow_call")
            ? "called"
            : "dispatch";
  const cron = schedule ? unq(schedule.value) || (/cron:\s*["']?([^"'\n#]+)/.exec(fm.lines.slice(on.from, on.to).join("\n"))?.[1] ?? "").trim() || "scheduled" : "";
  const engine = k.engine ? unq(k.engine.value) || unq(k.engine.kids.find(x => x.key === "id")?.value) || "copilot" : "copilot";
  const outputs = (k["safe-outputs"]?.kids || []).map(x => x.key).filter(x => !NOT_OUTPUTS.has(x));
  if (k["safe-outputs"]?.kids.some(x => x.key === "jobs")) outputs.push("custom-jobs");
  const tools = (k.tools?.kids || []).map(x => x.key);
  const name = unq(k.name?.value) || file.replace(/(\.agent)?\.md$/, "");
  const description = (unq(k.description?.value) || unq(fm.lines.slice(k.description?.from ?? 0, k.description?.to ?? 0).join(" "))).replace(/\s+/g, " ");
  // Evidence: the safe-outputs block (else the on: block), 3 to 10 verbatim lines from its key.
  const src = k["safe-outputs"]?.kids.length ? k["safe-outputs"] : on;
  let ev = null;
  if (src) {
    const first = src.from,
      last = Math.max(first + 2, Math.min(src.to, first + 9));
    const lines = fm.lines.slice(first - 1, last);
    const mark = (src === on ? on.kids : k["safe-outputs"].kids).filter(x => !NOT_OUTPUTS.has(x.key) && x.line <= last).slice(0, 4).map(x => x.line);
    ev = { first, lines, mark: mark.length ? mark : [first] };
  }
  return { name, description, kind, triggers, cron, engine, outputs, tools, imports: (k.imports?.kids.length || 0) + (fm.lines.slice(k.imports?.from ?? 0, k.imports?.to ?? 0).filter(l => /^\s*-\s/.test(l)).length || 0), network: !!k.network, permissions: (k.permissions?.kids || []).map(x => `${x.key}: ${x.value}`), source: unq(k.source?.value), ev };
};

const gh = async (args, { json = true } = {}) => {
  for (let attempt = 0; ; attempt++) {
    try {
      const { stdout } = await sh("gh", args, { maxBuffer: 1 << 26 });
      return json ? JSON.parse(stdout) : stdout;
    } catch (e) {
      if (attempt >= 2 || /HTTP 404/.test(String(e.stderr || e.message))) throw e;
      await new Promise(r => setTimeout(r, 2000 * (attempt + 1)));
    }
  }
};

const pool = async (items, n, fn) => {
  const out = new Array(items.length);
  let i = 0;
  await Promise.all(
    Array.from({ length: n }, async () => {
      while (i < items.length) {
        const j = i++;
        out[j] = await fn(items[j], j);
      }
    })
  );
  return out;
};

const day = d => d.toISOString().slice(0, 10);

// The runs API caps a filtered total_count at CAP: halve the window until each part is under it.
const CAP = 2500;
const count = async (full, lock, a, b, status) => {
  const args = ["api", "-X", "GET", `repos/${full}/actions/workflows/${lock}/runs`, "-f", `created=${a.toISOString()}..${new Date(b - 1000).toISOString()}`, "-f", "per_page=1", "--jq", ".total_count"];
  if (status) args.push("-f", `status=${status}`);
  const n = Number((await gh(args, { json: false })).trim());
  if (n < CAP || b - a <= 36e5) return n;
  const mid = new Date(a.getTime() + Math.floor((b - a) / 2));
  return (await count(full, lock, a, mid, status)) + (await count(full, lock, mid, b, status));
};

// Exact runs in [since, until): all, success, failure (incl. timed out), cancelled, skipped (activation gate said no).
export const counts = async (full, lock, since, until) => {
  try {
    const [runs, success, failure, timedOut, cancelled, skipped] = await Promise.all([undefined, "success", "failure", "timed_out", "cancelled", "skipped"].map(s => count(full, lock, since, until, s)));
    return { runs, success, failure: failure + timedOut, cancelled, skipped, agent: success + failure + timedOut };
  } catch {
    return { runs: 0, success: 0, failure: 0, cancelled: 0, skipped: 0, agent: 0 }; // lock not registered as a workflow yet
  }
};

export const discover = async owner => {
  const found = new Set();
  for (const q of [`org:${owner} gh-aw-metadata path:.github/workflows`, `org:${owner} safe-outputs path:.github/workflows`]) {
    for (let page = 1; page <= 3; page++) {
      const r = await gh(["api", "-X", "GET", "search/code", "-f", `q=${q}`, "-f", "per_page=100", "-f", `page=${page}`]);
      for (const it of r.items) if (/^\.github\/workflows\/[^/]+$/.test(it.path)) found.add(it.repository.full_name);
      if (r.items.length < 100) break;
    }
  }
  return [...found].sort();
};

export const mine = async ({ owner, repos, days = 30, now = new Date() }) => {
  const until = new Date(Date.UTC(now.getUTCFullYear(), now.getUTCMonth(), now.getUTCDate()));
  const since = new Date(until - days * 864e5);
  const list = repos?.length ? repos : await discover(owner);
  const out = [];
  for (const full of list) {
    const meta = await gh(["api", `repos/${full}`]);
    if (meta.private || meta.visibility !== "public" || meta.archived) continue;
    const sha = (await gh(["api", `repos/${full}/commits/${meta.default_branch}`, "--jq", ".sha"], { json: false })).trim();
    const dir = await gh(["api", `repos/${full}/contents/.github/workflows?ref=${sha}`]);
    const names = new Set(dir.map(f => f.name));
    const files = dir.map(f => f.name).filter(n => n.endsWith(".md") && names.has(n.replace(/\.md$/, ".lock.yml")));
    const merged = (await gh(["api", "-X", "GET", "search/issues", "-f", `q=repo:${full} is:pr is:merged merged:${day(since)}..${day(new Date(until - 864e5))}`, "-f", "per_page=1", "--jq", ".total_count"], { json: false })).trim();
    const workflows = (
      await pool(files, 4, async file => {
        const text = await gh(["api", "-H", "Accept: application/vnd.github.raw", `repos/${full}/contents/.github/workflows/${file}?ref=${sha}`], { json: false });
        const d = describe(file, text);
        if (!d) return null;
        const lock = file.replace(/\.md$/, ".lock.yml");
        const runs = await counts(full, lock, since, until);
        const id = file.replace(/(\.agent)?\.md$/, "");
        const ev = d.ev && {
          kind: "yaml",
          title: `${d.name}: ${d.ev.lines.some(l => /^safe-outputs:/.test(l)) ? "safe outputs" : "triggers"}`,
          file: `.github/workflows/${file}`,
          first: d.ev.first,
          lines: d.ev.lines,
          mark: d.ev.mark,
          href: `https://github.com/${full}/blob/${sha}/.github/workflows/${file}?plain=1#L${d.ev.first}-L${d.ev.first + d.ev.lines.length - 1}`,
        };
        delete d.ev;
        return {
          id,
          file,
          ...d,
          cluster: cluster(file, `${d.name} ${d.description}`, d.outputs),
          ...runs,
          evidence: ev,
        };
      })
    ).filter(Boolean);
    out.push({ repo: full, description: meta.description || "", language: meta.language || "", stars: meta.stargazers_count, merged: Number(merged), workflows });
  }
  return scrub({ owner, window: { since: day(since), until: day(new Date(until - 864e5)), days }, snapshot: day(now), clusters: CLUSTERS.map(([id, title]) => ({ id, title })), repos: out });
};

// Public-content pass over mined data (content-rules.md): descriptions keep link text but lose URLs, and `source`
// keeps its upstream path without the pinned ref; the only commit SHAs left are inside evidence permalinks.
// Evidence `lines` stay verbatim (they are the pinned excerpt). Idempotent.
const plain = t =>
  String(t || "")
    .replace(/\[([^\]]*)\]\([^)]*\)/g, "$1")
    .replace(/\(?https?:\/\/[^\s)]+\)?/g, "")
    .replace(/\s+([,.;:])(?=\s|$)/g, "$1")
    .replace(/\s+/g, " ")
    .trim();
export const scrub = data => ({
  ...data,
  repos: data.repos.map(({ sha, ...r }) => ({
    ...r,
    description: plain(r.description),
    workflows: r.workflows.map(w => ({ ...w, description: plain(w.description), ...(w.source && { source: w.source.replace(/@.*$/, "") }) })),
  })),
});

const isMain = process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href;
if (isMain) {
  const { values: o } = parseArgs({ options: { owner: { type: "string" }, repos: { type: "string" }, days: { type: "string" }, out: { type: "string" }, var: { type: "string" }, snapshot: { type: "string" } } });
  if (!o.owner && !o.repos) {
    console.error("usage: fleet.mjs --owner OWNER [--repos owner/a,owner/b] [--days 30] [--out FILE] [--var NAME] [--snapshot YYYY-MM-DD]");
    process.exit(2);
  }
  const repos = o.repos ? o.repos.split(",").map(s => s.trim()).filter(Boolean) : null;
  const data = await mine({ owner: o.owner || repos[0].split("/")[0], repos, days: Number(o.days || 30), now: o.snapshot ? new Date(`${o.snapshot}T12:00:00Z`) : new Date() });
  const json = JSON.stringify(data, null, 1);
  if (!o.out) console.log(json);
  else {
    const v = o.var || "CracktroFleet";
    await writeFile(o.out, `// Generated by .github/skills/cracktro/refresh/fleet.mjs (read-only GitHub queries); do not edit. Rerun to refresh.\nwindow.${v} = ${json};\n`);
    const n = data.repos.reduce((a, r) => a + r.workflows.length, 0);
    console.error(`fleet: ${data.repos.length} repositories, ${n} agentic workflows, window ${data.window.since}..${data.window.until} -> ${o.out}`);
  }
}
