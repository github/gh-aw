// Outcome evidence miner for Show evidence panels (refresh/evidence.md "Mine outcomes"). For one agentic workflow id
// it finds GitHub items the workflow generated (issue, pull request, issue or pull request comment, pull request
// review comment, discussion or discussion comment) that led to an outcome: first from execution evidence (`gh aw
// logs <id> --adoption` reads recent runs' safe-output manifests, which name every object a run delivered), then from
// a search for the `workflow_id: <id>` marker gh-aw writes into every body (older runs whose artifacts expired). It
// ranks them and picks a short verbatim excerpt of the item's body that is safe
// to publish (no URLs, handles, people, SHAs or markup). Reads only public data with `gh`; caches under $TMPDIR.
import { execFile } from "node:child_process";
import { chmodSync, lstatSync, mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { promisify } from "node:util";

const sh = promisify(execFile);
// Owner-only cache directory, created on first use: a shared temporary directory could be pre-created or planted by
// another user, so refuse one we do not own or that others can write, and never follow symlinked cache files.
let cacheDir;
const CACHE = () => {
  if (cacheDir) return cacheDir;
  const dir = join(process.env.TMPDIR || tmpdir(), "cracktro-outcomes");
  mkdirSync(dir, { recursive: true, mode: 0o700 });
  const st = lstatSync(dir);
  if (!st.isDirectory() || (process.getuid && st.uid !== process.getuid()) || st.mode & 0o022) throw new Error(`${dir}: cache must be a directory you own that others cannot write; delete it to refresh`);
  chmodSync(dir, 0o700);
  return (cacheDir = dir);
};
const noLink = file => {
  if (lstatSync(file, { throwIfNoEntry: false })?.isSymbolicLink()) throw new Error(`${file}: refusing a symlinked cache file`);
  return file;
};
const readCache = file => JSON.parse(readFileSync(noLink(file), "utf8"));
const writeCache = (file, data) => writeFileSync(noLink(file), JSON.stringify(data), { mode: 0o600 });
const sleep = ms => new Promise(r => setTimeout(r, ms));
let lastSearch = 0;

// One cached GraphQL call; searches are spaced ~2.2 s apart to stay under the search rate limit.
const graphql = async (key, query, vars, search = false) => {
  const file = join(CACHE(), `${key.replace(/[^\w.-]+/g, "_")}.json`);
  try {
    return readCache(file);
  } catch {}
  if (search) {
    const wait = lastSearch + 2200 - Date.now();
    if (wait > 0) await sleep(wait);
    lastSearch = Date.now();
  }
  const args = ["api", "graphql", "-f", `query=${query}`];
  for (const [k, v] of Object.entries(vars)) args.push(typeof v === "number" ? "-F" : "-f", `${k}=${v}`);
  const { stdout } = await sh("gh", args, { maxBuffer: 1 << 27 });
  const data = JSON.parse(stdout).data;
  writeCache(file, data);
  return data;
};

const COMMENT = "databaseId url body isMinimized createdAt author { login __typename }";
const ITEM = `__typename
  ... on Issue { number title url body state stateReason closedAt author { login __typename }
    closedByPullRequestsReferences(first: 5, includeClosedPrs: false) { nodes { number merged author { login } } }
    timelineItems(itemTypes: [CLOSED_EVENT], last: 1) { nodes { ... on ClosedEvent { actor { login __typename } closer { __typename ... on PullRequest { number merged author { login } } } } } }
    comments(last: 30) { nodes { ${COMMENT} } } }
  ... on PullRequest { number title url body state merged mergedAt author { login __typename }
    comments(last: 30) { nodes { ${COMMENT} } }
    reviewThreads(first: 60) { nodes { isResolved comments(first: 1) { nodes { ${COMMENT} pullRequestReview { body } } } } } }`;
const ITEMS = `query($q: String!) { search(type: ISSUE, query: $q, first: 50) { nodes { ${ITEM} } } }`;
const DISCUSSION = `number title url body closed stateReason isAnswered upvoteCount author { login __typename }
  comments(first: 40) { nodes { ${COMMENT} isAnswer upvoteCount replies(first: 20) { nodes { author { login __typename } } } } }`;
const DISCUSSIONS = `query($q: String!) { search(type: DISCUSSION, query: $q, first: 30) { nodes { ... on Discussion { ${DISCUSSION} } } } }`;
const ONE = `query($o: String!, $r: String!, $n: Int!) { repository(owner: $o, name: $r) { issueOrPullRequest(number: $n) { ${ITEM} } } }`;
const ONE_DISCUSSION = `query($o: String!, $r: String!, $n: Int!) { repository(owner: $o, name: $r) { discussion(number: $n) { ${DISCUSSION} } } }`;
// Recent merged pull requests: review threads a reviewer workflow opened (the marker sits in the review body).
const REVIEWS = `query($q: String!, $after: String) { search(type: ISSUE, query: $q, first: 25, after: $after) { pageInfo { hasNextPage endCursor } nodes {
  ... on PullRequest { number title merged
    reviewThreads(first: 60) { nodes { isResolved comments(first: 1) { nodes { ${COMMENT} pullRequestReview { body } } } } } }
} } }`;

const human = a => a && a.__typename !== "Bot" && !/\[bot\]$|^(?:github-actions|copilot|copilot-swe-agent)$/i.test(a.login || "");
const copilot = a => /^(?:copilot|copilot-swe-agent)(?:\[bot\])?$/i.test(a?.login || "");
const esc = s => s.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
const firstId = body => /(?:workflow_id|gh-aw-workflow-id):\s*([\w.-]+)/.exec(body)?.[1];
export const marker = id => new RegExp(`(?:workflow_id|gh-aw-workflow-id):\\s*${esc(id)}(?=[\\s,]|-->|$)`);
const NOISE = /^\[(?:wip|aw)\]|: work in progress$|^\s*(?:smoke|\[smoke)|: completed$|reported incomplete result|failed$/i;

// Issue outcome: closed as completed by a merged pull request (Copilot or not) or by a person; bot closes do not count.
const issueOutcome = it => {
  if (it.state !== "CLOSED" || it.stateReason !== "COMPLETED") return null;
  const ev = it.timelineItems?.nodes?.[0];
  const prs = [...(it.closedByPullRequestsReferences?.nodes || []), ev?.closer?.__typename === "PullRequest" ? ev.closer : null].filter(p => p?.merged);
  const pr = prs.find(p => copilot(p.author)) || prs[0];
  if (pr)
    return copilot(pr.author)
      ? { score: 5, outcome: `Fixed by Copilot · PR #${pr.number} merged`, says: `Copilot fixed it in a merged pull request (#${pr.number})`, of: `Copilot later fixed the issue in a merged pull request (#${pr.number})` }
      : { score: 4, outcome: `Fixed · PR #${pr.number} merged`, says: `a merged pull request (#${pr.number}) fixed it`, of: `a merged pull request (#${pr.number}) later fixed the issue` };
  if (human(ev?.actor)) return { score: 3, outcome: "Closed as completed", says: "a maintainer closed it as completed", of: "a maintainer later closed the issue as completed" };
  return null;
};

// Execution evidence: `gh aw logs <id> --adoption` over the last `runs` runs (GH_AW names a gh-aw binary; default
// `gh aw`). Maps each object those runs created and that was not rejected to its run; empty when unavailable. Only
// creating safe outputs attribute authorship: pushes, updates, statuses and labels touch objects others opened.
const CREATES = new Set(["create_issue", "create_pull_request_fallback_issue", "create_pull_request", "add_comment", "create_pull_request_review_comment", "create_discussion"]);
export const delivered = async (repo, id, runs) => {
  if (!runs) return new Map();
  const file = join(CACHE(), `adoption-${repo}-${id}-${runs}.json`.replace(/[^\w.-]+/g, "_"));
  let data;
  try {
    data = readCache(file);
  } catch {
    const [bin, ...pre] = process.env.GH_AW ? [process.env.GH_AW] : ["gh", "aw"];
    const args = [...pre, "logs", id, "--adoption", "--json", "--artifacts", "delivery", "-c", String(runs), "--repo", repo, "--output", join(CACHE(), "logs")];
    // A non-zero exit can come from unrelated post-processing (session export) after a complete JSON report.
    try {
      data = JSON.parse(
        await sh(bin, args, { maxBuffer: 1 << 28 }).then(
          r => r.stdout,
          e => e.stdout || Promise.reject(e)
        )
      );
    } catch (e) {
      console.error(`${id}: gh aw logs --adoption unavailable (${String(e.message).split("\n")[0]}); marker search only`);
      return new Map();
    }
    writeCache(file, { adoption: (data.adoption || []).map(a => ({ run_id: a.run_id, items: a.items })) });
  }
  const out = new Map();
  for (const a of data.adoption || [])
    for (const i of a.items || []) if (i.object_url && CREATES.has(i.type) && i.adoption_status !== "rejected" && !out.has(i.object_url)) out.set(i.object_url, { run: a.run_id, type: i.type, acceptance: i.adoption?.acceptance_kind });
  return out;
};
const ITEM_URL = /^https:\/\/github\.com\/([\w.-]+)\/([\w.-]+)\/(issues|pull|discussions)\/(\d+)/;

// A comment inherits its parent's outcome only when it was posted before the issue closed or the pull request merged.
const before = (c, at) => Boolean(at) && Date.parse(c.createdAt) < Date.parse(at);

const NOUN = { issue: "issue", pull: "pull request", comment: "comment", review: "review comment", discussion: "discussion" };
const VERB = { issue: "opened", pull: "opened", comment: "posted", review: "left", discussion: "started" };

// Candidate generated items with outcomes for one workflow id.
export const candidates = async (repo, id, kinds, runs = 0) => {
  const want = new Set(kinds),
    out = [],
    ev = await delivered(repo, id, runs);
  // The workflow must have authored the item. A run's execution evidence proves it; otherwise items opened by a
  // person, by Copilot or by another workflow that this workflow only appended to (PR Sous Chef adds sections to pull
  // request bodies) do not count, so the item's first marker must be this workflow's.
  const add = (kind, o, href, number, title, body, outcome, author = o.author) => {
    const run = ev.get(href)?.run;
    if (!want.has(kind) || !outcome || !body || NOISE.test(title || "")) return;
    if (!run && (firstId(body) !== id || human(author) || copilot(author))) return;
    out.push({ kind, href, number, title, body, ...outcome, run, name: workflowName(body) || id });
  };
  // Run-tracking ("work in progress") and failure-report ("[aw]") issues swamp plain marker searches: query by outcome.
  const base = `repo:${repo} "workflow_id: ${id}" NOT "work in progress"`,
    queries = { issues: `${base} is:issue is:closed reason:completed`, pulls: `${base} is:pr is:merged`, comments: `${base} in:comments -in:body` };
  // Delivered objects' parents go first so their attributed entries win the href dedupe below.
  const items = [],
    ds = [],
    parents = new Set();
  for (const url of ev.keys()) {
    const m = ITEM_URL.exec(url);
    if (!m || `${m[1]}/${m[2]}`.toLowerCase() !== repo.toLowerCase() || parents.has(`${m[3]}/${m[4]}`)) continue;
    parents.add(`${m[3]}/${m[4]}`);
    const vars = { o: m[1], r: m[2], n: Number(m[4]) };
    if (m[3] === "discussions") {
      if (want.has("discussion")) ds.push((await graphql(`discussion-${repo}-${m[4]}`, ONE_DISCUSSION, vars)).repository?.discussion);
    } else items.push((await graphql(`item-${repo}-${m[4]}`, ONE, vars)).repository?.issueOrPullRequest);
  }
  for (const [k, q] of Object.entries(queries)) {
    if (k === "issues" && !want.has("issue") && !want.has("comment")) continue;
    if (k === "pulls" && !want.has("pull") && !want.has("comment") && !want.has("review")) continue;
    if (k === "comments" && !want.has("comment")) continue;
    items.push(...(await graphql(`items-${k}-${repo}-${id}`, ITEMS, { q }, true)).search.nodes);
  }
  for (const it of items) {
    if (!it) continue;
    if (it.__typename === "Issue") {
      const oc = issueOutcome(it);
      add("issue", it, it.url, it.number, it.title, it.body, oc);
      for (const c of it.comments.nodes) if (!c.isMinimized && oc && before(c, it.closedAt)) add("comment", it, c.url, it.number, it.title, c.body, { ...oc, says: oc.of }, c.author);
    } else if (it.__typename === "PullRequest") {
      if (it.merged) add("pull", it, it.url, it.number, it.title, it.body, { score: 4, outcome: "Merged", says: "a maintainer merged it" });
      for (const c of it.comments.nodes)
        if (!c.isMinimized && it.merged && before(c, it.mergedAt)) add("comment", it, c.url, it.number, it.title, c.body, { score: 2, outcome: "On a merged pull request", says: "the pull request merged afterwards" }, c.author);
      for (const t of it.reviewThreads.nodes) reviewThread(t, it, add);
    }
  }
  if (want.has("review")) for (const pr of await recentReviews(repo)) for (const t of pr.reviewThreads.nodes) reviewThread(t, pr, add);
  if (want.has("discussion")) {
    ds.push(...(await graphql(`discussions-${repo}-${id}`, DISCUSSIONS, { q: `repo:${repo} "workflow_id: ${id}"` }, true)).search.nodes);
    for (const d of ds) {
      if (!d?.number) continue;
      const replies = d.comments.nodes.filter(c => human(c.author)).length;
      const oc = d.isAnswered
        ? { score: 4, outcome: "Answered", says: "the discussion was answered" }
        : d.closed && d.stateReason === "RESOLVED"
          ? { score: 3, outcome: "Closed as resolved", says: "a maintainer closed it as resolved" }
          : replies
            ? { score: 1, outcome: `${replies} maintainer ${replies === 1 ? "reply" : "replies"}`, says: "maintainers replied to it" }
            : null;
      add("discussion", d, d.url, d.number, d.title, d.body, oc, d.author);
      for (const c of d.comments.nodes) {
        if (c.isMinimized) continue;
        const hr = c.replies.nodes.filter(r => human(r.author)).length;
        const co = c.isAnswer ? { score: 4, outcome: "Marked as the answer", says: "it was marked as the answer" } : hr ? { score: 1, outcome: `${hr} maintainer ${hr === 1 ? "reply" : "replies"}`, says: "maintainers replied to it" } : null;
        add("discussion", d, c.url, d.number, d.title, c.body, co, c.author);
      }
    }
  }
  const seen = new Set();
  return out.filter(c => !seen.has(c.href) && seen.add(c.href));
};

const reviewThread = (t, pr, add) => {
  const c = t.comments.nodes[0];
  if (!c || !t.isResolved || c.isMinimized || human(c.author)) return;
  // the marker is in the comment or in the review that carries it; add() tests the comment body, so pass the review marker along
  const body = mkJoin(c.body, c.pullRequestReview?.body);
  add(
    "review",
    pr,
    c.url,
    pr.number,
    pr.title,
    body,
    pr.merged ? { score: 4, outcome: "Resolved · PR merged", says: "the thread was resolved and the pull request merged" } : { score: 3, outcome: "Resolved", says: "the thread was resolved" },
    c.author
  );
};
// Keeps the comment's own lines first (the excerpt is taken from them) and appends the review's marker line.
const REVIEW_SPLIT = "\n\u0000review\u0000\n";
const mkJoin = (comment, review) => (review ? `${comment}${REVIEW_SPLIT}${review}` : comment);
export const ownBody = body => body.split(REVIEW_SPLIT)[0];

const reviewCache = new Map();
const recentReviews = async repo => {
  if (reviewCache.has(repo)) return reviewCache.get(repo);
  const prs = [];
  reviewCache.set(repo, prs);
  let after = "";
  for (let page = 0; page < 4; page++) {
    const data = await graphql(`reviews-${repo}-${page}`, REVIEWS, { q: `repo:${repo} is:pr is:merged sort:updated-desc`, ...(after && { after }) }, true);
    prs.push(...data.search.nodes.filter(n => n?.number));
    if (!data.search.pageInfo.hasNextPage) break;
    after = data.search.pageInfo.endCursor;
  }
  return prs;
};

const workflowName = body => /gh-aw-agentic-workflow:\s*([^,]+?)\s*,/.exec(body)?.[1] || /Generated by \[([^\]]+)\]/.exec(body)?.[1] || "";

// Public-safety rules for excerpt lines and labels (content-rules.md; docs/tests/talk.spec.ts URL and slug checks).
export const safe = (line, logins) =>
  line.length <= 700 &&
  !/https?:\/\/|www\.|@[\w-]|\b[0-9a-f]{40}\b|<[a-z!/]|&(?:lt|gt|amp|quot|#\d+);|!\[|\bwho:\s|^\s*\||^\s*```|\u0000/i.test(line) &&
  !/(?<![.\w])github(?:next)?\/(?!squad\b)[\w.-]+/i.test(line) &&
  !logins.some(l => new RegExp(`(?<![\\w-])${esc(l)}(?![\\w-])`, "i").test(line));

const FOOTER = /^\s*>\s*.*Generated by|<!--\s*gh-aw|^\s*>\s*\[!(?:NOTE|TIP)\]\s*$/i;
const STRUCT = /^\s*(?:#{1,6}\s|[-*+]\s|\d+\.\s)|\*\*[^*]+\*\*/;

// Best 1-8 line verbatim window of the body (1-based `first`) with one marked line, preferring prose near the top;
// null when nothing is safe. A one- or two-line window must be a real paragraph (review comments often are).
export const excerpt = (body, logins) => {
  const lines = ownBody(body).replace(/\r\n/g, "\n").replace(/\n$/, "").split("\n");
  let end = lines.findIndex(l => FOOTER.test(l));
  if (end < 0) end = lines.length;
  let fence = false;
  const ok = lines.map(l => {
    if (/^\s*(?:```|~~~)/.test(l)) return ((fence = !fence), false);
    return !fence && safe(l, logins);
  });
  const prose = l => (l.match(/[A-Za-z]{2,}/g) || []).length >= 5 && !/^\s*[\w-]+:\s|^\s*(?:\/\/|#!|\$ )|[;{}]\s*$/.test(l);
  let best = null;
  for (let len = 8; len >= 1; len--)
    for (let i = 0; i + len <= end; i++) {
      const w = lines.slice(i, i + len);
      if (!w[0].trim() || !w[len - 1].trim() || (len > 1 && /^\s*#/.test(w[len - 1])) || w.some((l, k) => !l.trim() && !w[k + 1]?.trim()) || !ok.slice(i, i + len).every(Boolean)) continue;
      const text = w.filter(l => l.trim()),
        words = text.join(" ").split(/\s+/).length,
        long = w.some(l => l.length > 140);
      if (words < 14 || (text.length < 3 && words < 25) || (long && len > 3)) continue;
      const score = Math.min(text.length, 6) * 2 + text.filter(prose).length * 1.5 + (w.some(l => STRUCT.test(l)) ? 3 : 0) + Math.min(words, 90) / 15 - i * 0.04;
      if (!best || score > best.score) best = { score, first: i + 1, lines: w };
    }
  if (!best) return null;
  const pick = best.lines.findIndex(l => /\*\*[^*]+\*\*/.test(l) && !/^\s*#/.test(l));
  const k = pick >= 0 ? pick : best.lines.findIndex(l => prose(l) && !/^\s*#/.test(l));
  return {
    first: best.first,
    lines: best.lines,
    mark: [
      best.first +
        Math.max(
          k,
          best.lines.findIndex(l => l.trim())
        ),
    ],
    quality: best.score,
  };
};

const loginCache = new Map();
// Logins of the repository's people (contributors, minus bots) that an excerpt must never name.
export const peopleLogins = async repo => {
  if (loginCache.has(repo)) return loginCache.get(repo);
  const file = join(CACHE(), `logins-${repo.replace(/\W+/g, "_")}.json`);
  let logins;
  try {
    logins = readCache(file);
  } catch {
    const { stdout } = await sh("gh", ["api", `repos/${repo}/contributors?per_page=100`, "--paginate", "--jq", '.[] | select(.type == "User") | .login'], { maxBuffer: 1 << 24 });
    logins = stdout.split("\n").filter(l => l.length >= 3 && !/\[bot\]$|^copilot/i.test(l));
    writeCache(file, logins);
  }
  loginCache.set(repo, logins);
  return logins;
};

// Ranked outcome evidence for one workflow: [{ kind, href, number, title, outcome, note, first, lines, mark, quality, run, score }].
// Sorted by outcome `score`, then excerpt `quality`; `runs` > 0 adds execution evidence from that many recent runs,
// and an attributed item gets a +1 quality bonus among equal outcomes.
export const mine = async (repo, id, kinds = Object.keys(NOUN), runs = 0) => {
  const logins = await peopleLogins(repo);
  const ranked = [];
  for (const c of await candidates(repo, id, kinds, runs)) {
    const ex = excerpt(c.body, logins);
    if (!ex) continue;
    let title = c.title && safe(c.title, logins) ? c.title.replace(/\s+/g, " ").trim() : "";
    if (title.length > 90) title = `${title.slice(0, 89).replace(/\s+\S*$/, "")}…`;
    const label =
      c.kind === "comment"
        ? `Comment on #${c.number}`
        : c.kind === "review"
          ? `Review comment on PR #${c.number}`
          : c.kind === "discussion"
            ? /#discussioncomment-/.test(c.href)
              ? `Discussion comment on #${c.number}`
              : `Discussion #${c.number}`
            : `${c.kind === "pull" ? "PR" : "Issue"} #${c.number}`;
    ranked.push({
      kind: c.kind,
      href: c.href,
      number: c.number,
      file: title ? `${label} · ${title}` : label,
      outcome: c.outcome,
      note: `${c.name} ${VERB[c.kind]} this ${NOUN[c.kind]}; ${c.says}.`,
      ...ex,
      run: c.run,
      score: c.score,
    });
  }
  const tie = c => c.quality + (c.run ? 1 : 0);
  return ranked.sort((a, b) => b.score - a.score || tie(b) - tie(a));
};
