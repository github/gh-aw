"use strict";

const { execFileSync } = require("node:child_process");

const BRANCH_FIELDS = `
  name
  target { ... on Commit { oid committedDate } }
  associatedPullRequests(last: 20) {
    totalCount
    nodes { number state headRefName headRefOid headRepository { nameWithOwner } mergedAt closedAt }
  }
`;
const INVENTORY_QUERY = `query($owner: String!, $repo: String!, $endCursor: String) {
  repository(owner: $owner, name: $repo) {
    defaultBranchRef { name }
    refs(refPrefix: "refs/heads/", first: 100, after: $endCursor) {
      nodes { ${BRANCH_FIELDS} }
      pageInfo { hasNextPage endCursor }
    }
  }
}`;
const OPEN_PRS_QUERY = `query($owner: String!, $repo: String!, $endCursor: String) {
  repository(owner: $owner, name: $repo) {
    pullRequests(states: OPEN, first: 100, after: $endCursor) {
      nodes { headRefName headRepository { nameWithOwner } baseRefName }
      pageInfo { hasNextPage endCursor }
    }
  }
}`;
const REF_QUERY = `query($owner: String!, $repo: String!, $ref: String!) {
  repository(owner: $owner, name: $repo) { ref(qualifiedName: $ref) { ${BRANCH_FIELDS} } }
}`;

const DAY = 24 * 60 * 60 * 1000;
const STATE_PREFIXES = ["memory/", "assets/", "evals/", "experiments/", "ledgers/", "gh-aw-issue-projection/", "daily/"];
const STATE_BRANCHES = new Set(["master"]);
const AUTOMATION_PREFIXES = ["copilot/", "linter-miner/"];

function command(program, args) {
  return execFileSync(program, args, { encoding: "utf8", stdio: ["ignore", "pipe", "pipe"], maxBuffer: 64 * 1024 * 1024 });
}

function githubApi(args) {
  return JSON.parse(command("gh", ["api", ...args]));
}

function graphql(query, owner, repo, extra = [], paginate = false) {
  const args = ["graphql", ...(paginate ? ["--paginate", "--slurp"] : []), "-f", `query=${query}`, "-f", `owner=${owner}`, "-f", `repo=${repo}`, ...extra];
  const data = githubApi(args);
  const pages = paginate ? data : [data];
  if (!Array.isArray(pages) || pages.length === 0 || pages.some(page => page.errors?.length || !page.data?.repository)) {
    throw new Error("GitHub GraphQL returned incomplete repository data");
  }
  return pages.map(page => page.data.repository);
}

function inventory(owner, repo) {
  const pages = graphql(INVENTORY_QUERY, owner, repo, [], true);
  if (pages.some(page => !page.defaultBranchRef?.name || !Array.isArray(page.refs?.nodes)) || pages.at(-1).refs.pageInfo.hasNextPage) {
    throw new Error("Branch inventory is incomplete");
  }
  return { defaultBranch: pages[0].defaultBranchRef.name, branches: pages.flatMap(page => page.refs.nodes) };
}

function openRefs(owner, repo) {
  const pages = graphql(OPEN_PRS_QUERY, owner, repo, [], true);
  if (pages.some(page => !Array.isArray(page.pullRequests?.nodes)) || pages.at(-1).pullRequests.pageInfo.hasNextPage) {
    throw new Error("Open pull request inventory is incomplete");
  }
  const refs = new Set();
  for (const pr of pages.flatMap(page => page.pullRequests.nodes)) {
    if (!pr.baseRefName || !pr.headRefName) throw new Error("Open pull request is missing a branch name");
    refs.add(pr.baseRefName);
    if (pr.headRepository?.nameWithOwner === `${owner}/${repo}`) refs.add(pr.headRefName);
  }
  return refs;
}

function classify(branch, defaultBranch, open, repository, now) {
  if (!branch?.name || branch.name === defaultBranch || STATE_BRANCHES.has(branch.name) || STATE_PREFIXES.some(prefix => branch.name.startsWith(prefix)) || open.has(branch.name)) return null;
  const sha = branch.target?.oid;
  const commitTime = Date.parse(branch.target?.committedDate);
  const associated = branch.associatedPullRequests;
  if (!/^[a-f0-9]{40,64}$/.test(sha || "") || !Number.isFinite(commitTime) || !associated || !Array.isArray(associated.nodes) || !Number.isInteger(associated.totalCount) || associated.totalCount !== associated.nodes.length) return null;
  const prs = associated.nodes.filter(pr => pr.headRefName === branch.name && pr.headRepository?.nameWithOwner === repository);
  if (prs.some(pr => pr.state === "OPEN")) return null;
  const merged = prs
    .filter(pr => pr.state === "MERGED" && pr.headRefOid === sha && Number.isFinite(Date.parse(pr.mergedAt)))
    .map(pr => ({ reason: "merged", since: Math.max(commitTime, Date.parse(pr.mergedAt)), pr: pr.number }))
    .filter(candidate => now - candidate.since >= 7 * DAY);
  if (merged.length) return { ...merged.sort((a, b) => a.since - b.since)[0], name: branch.name, sha };
  if (!AUTOMATION_PREFIXES.some(prefix => branch.name.startsWith(prefix))) return null;
  const closed = prs
    .filter(pr => pr.state === "CLOSED" && pr.headRefOid === sha && Number.isFinite(Date.parse(pr.closedAt)))
    .map(pr => ({ reason: "closed", since: Math.max(commitTime, Date.parse(pr.closedAt)), pr: pr.number }))
    .filter(candidate => now - candidate.since >= 30 * DAY);
  if (closed.length) return { ...closed.sort((a, b) => a.since - b.since)[0], name: branch.name, sha };
  if (associated.totalCount === 0 && now - commitTime >= 90 * DAY) return { name: branch.name, sha, reason: "no PR", since: commitTime };
  return null;
}

function rules(owner, repo, name) {
  const data = githubApi([`repos/${owner}/${repo}/rules/branches/${encodeURIComponent(name)}`]);
  if (!Array.isArray(data) || data.some(rule => typeof rule.type !== "string")) throw new Error(`Incomplete branch rules for ${name}`);
  return data;
}

function deletionProtected(owner, repo, name) {
  const branch = githubApi([`repos/${owner}/${repo}/branches/${encodeURIComponent(name)}`]);
  if (typeof branch.protection?.enabled !== "boolean") throw new Error(`Incomplete branch protection for ${name}`);
  return branch.protection.enabled || rules(owner, repo, name).some(rule => rule.type === "deletion");
}

function ref(owner, repo, name) {
  return graphql(REF_QUERY, owner, repo, ["-f", `ref=refs/heads/${name}`])[0].ref;
}

function pushDelete(candidate) {
  const fullRef = `refs/heads/${candidate.name}`;
  command("git", ["check-ref-format", fullRef]);
  command("git", ["push", `--force-with-lease=${fullRef}:${candidate.sha}`, "origin", `:${fullRef}`]);
}

function main(args = process.argv.slice(2), env = process.env, services = { inventory, openRefs, deletionProtected, ref, pushDelete }) {
  if (args.length === 1 && ["--help", "-h"].includes(args[0])) {
    console.log("Usage: delete-old-copilot-branches.sh [--delete] [--scheduled]");
    console.log("Preview by default. Delete matching merged branches after 7 days; preview closed automation branches after 30 days and automation branches without PRs after 90 days.");
    console.log("Scheduled deletion is limited to copilot/*; MAX_BRANCHES defaults to 100.");
    return;
  }
  if (args.some(arg => !["--delete", "--scheduled"].includes(arg)) || new Set(args).size !== args.length) throw new Error("Usage: delete-old-copilot-branches.sh [--delete] [--scheduled]");
  const repository = env.GITHUB_REPOSITORY || JSON.parse(command("gh", ["repo", "view", "--json", "nameWithOwner"])).nameWithOwner;
  if (!/^[A-Za-z0-9_.-]+\/[A-Za-z0-9_.-]+$/.test(repository)) throw new Error("Invalid GITHUB_REPOSITORY");
  const [owner, repo] = repository.split("/");
  const max = Number(env.MAX_BRANCHES || "100");
  if (!Number.isSafeInteger(max) || max < 1 || max > 1000) throw new Error("MAX_BRANCHES must be an integer between 1 and 1000");
  const deleting = args.includes("--delete");
  const scheduled = args.includes("--scheduled");
  const now = Date.now();
  const { defaultBranch, branches } = services.inventory(owner, repo);
  const open = services.openRefs(owner, repo);
  const candidates = branches
    .map(branch => classify(branch, defaultBranch, open, repository, now))
    .filter(Boolean)
    .sort((a, b) => a.since - b.since || a.name.localeCompare(b.name));
  console.log(`Scanned ${branches.length} branches; ${candidates.length} cleanup candidates before deletion-rule checks. Limit: ${max}.`);
  let selected = 0;
  let deleted = 0;
  let blocked = 0;
  let changed = 0;
  const staleCandidates = candidates.filter(candidate => candidate.reason !== "merged");
  for (const candidate of staleCandidates.slice(0, max)) {
    console.log(`Stale preview only: ${candidate.name} (${candidate.reason}, ${candidate.sha}); branch creation time is unknown`);
  }
  if (staleCandidates.length) console.log(`${staleCandidates.length} unmerged or no-PR candidates are preview-only.`);
  const mergedCandidates = candidates.filter(candidate => candidate.reason === "merged");
  const broaderCandidates = scheduled ? mergedCandidates.filter(candidate => !candidate.name.startsWith("copilot/")) : [];
  for (const candidate of broaderCandidates.slice(0, max)) {
    console.log(`Broader-policy preview: ${candidate.name} (${candidate.reason}, ${candidate.sha}); deletion rules not checked`);
  }
  if (broaderCandidates.length) console.log(`${broaderCandidates.length} non-Copilot candidates are preview-only on scheduled runs.`);
  for (const candidate of mergedCandidates) {
    if (scheduled && !candidate.name.startsWith("copilot/")) {
      continue;
    }
    if (selected >= max) break;
    if (services.deletionProtected(owner, repo, candidate.name)) {
      blocked++;
      console.log(`Blocked by deletion rule: ${candidate.name}`);
      continue;
    }
    selected++;
    console.log(`${deleting ? "Checking" : "Would delete"} ${candidate.name} (${candidate.reason}${candidate.pr ? ` PR #${candidate.pr}` : ""}, ${candidate.sha})`);
    if (!deleting) continue;
    const currentOpen = services.openRefs(owner, repo);
    const current = classify(services.ref(owner, repo, candidate.name), defaultBranch, currentOpen, repository, Date.now());
    if (!current || current.sha !== candidate.sha || current.reason !== candidate.reason || services.deletionProtected(owner, repo, candidate.name)) {
      changed++;
      console.log(`Skipped changed or protected branch: ${candidate.name}`);
      continue;
    }
    services.pushDelete(candidate);
    deleted++;
  }
  console.log(`Selected: ${selected}; deleted: ${deleted}; blocked: ${blocked}; changed: ${changed}; stale preview only: ${staleCandidates.length}; broader-policy preview only: ${broaderCandidates.length}.`);
}

if (require.main === module) {
  try {
    main();
  } catch (error) {
    console.error(`Branch cleanup failed: ${error.message}`);
    process.exitCode = 1;
  }
}

module.exports = { classify, main, pushDelete };
