"use strict";

const fs = require("node:fs");
const path = require("node:path");
const { execFileSync } = require("node:child_process");
const { createHash } = require("node:crypto");
const { DAY, DEFAULT_OBSERVATION_DAYS, loadPriorObservations, observe, writeObservations } = require("./branch-gc-observations.cjs");
const { normalizeBranchName } = require("../actions/setup/js/normalize_branch_name.cjs");

const BRANCH_FIELDS = `
  name
  target { ... on Commit { oid committedDate } }
  associatedPullRequests(last: 20) {
    totalCount
    nodes { number state headRefName headRefOid headRepository { nameWithOwner } mergedAt closedAt }
  }
`;
const INVENTORY_QUERY = `query($owner: String!, $repo: String!, $tree: String!, $endCursor: String) {
  repository(owner: $owner, name: $repo) {
    defaultBranchRef { name }
    object(expression: $tree) { oid __typename }
    refs(refPrefix: "refs/heads/", first: 100, after: $endCursor) {
      totalCount
      nodes { ${BRANCH_FIELDS} }
      pageInfo { hasNextPage endCursor }
    }
  }
}`;
const OPEN_PRS_QUERY = `query($owner: String!, $repo: String!, $tree: String!, $endCursor: String) {
  repository(owner: $owner, name: $repo) {
    defaultBranchRef { name }
    object(expression: $tree) { oid __typename }
    pullRequests(states: OPEN, first: 100, after: $endCursor) {
      totalCount
      nodes { number headRefName headRepository { nameWithOwner } baseRefName }
      pageInfo { hasNextPage endCursor }
    }
  }
}`;
const REF_QUERY = `query($owner: String!, $repo: String!, $ref: String!) {
  repository(owner: $owner, name: $repo) { ref(qualifiedName: $ref) { ${BRANCH_FIELDS} } }
}`;
const PROTECTION_QUERY = `query($owner: String!, $repo: String!, $ref: String!) {
  repository(owner: $owner, name: $repo) { ref(qualifiedName: $ref) { refUpdateRule { pattern } } }
}`;

const STATE_PREFIXES = ["memory/", "assets/", "evals/", "experiments/", "ledgers/", "gh-aw-issue-projection/", "daily/"];
const STATE_BRANCHES = new Set(["master", "work-queue"]);
const STATE_VARIABLES = new Set(["BRANCH_NAME", "GH_AW_MEMORY_BRANCH_NAME", "GH_AW_STATE_BRANCH", "GH_AW_EXPERIMENT_BRANCH", "GH_AW_ASSETS_BRANCH", "GH_AW_CLAIM_ADAPTER_CONFIG"]);
const MAX_PROTECTION_CHECKS = 350;
const DAILY_ROTATION = 200;
const MERGED_PROTECTION_CHECK_LIMIT = Math.floor(MAX_PROTECTION_CHECKS / 2);
const CLOSED_PROTECTION_CHECK_LIMIT = Math.floor(MAX_PROTECTION_CHECKS * 0.8);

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

function repositoryInfo(owner, repo) {
  const data = githubApi([`repos/${owner}/${repo}`]);
  if (typeof data.default_branch !== "string" || !data.default_branch) throw new Error("Repository default branch is missing");
  let cloneUrl;
  try {
    cloneUrl = new URL(data.clone_url);
  } catch {
    throw new Error("Repository clone URL is missing or invalid");
  }
  if (cloneUrl.protocol !== "https:" || cloneUrl.username || cloneUrl.password || cloneUrl.search || cloneUrl.hash || cloneUrl.pathname.replace(/\/$/, "") !== `/${owner}/${repo}.git`) {
    throw new Error("Repository clone URL does not match the inspected repository");
  }
  return { defaultBranch: data.default_branch, cloneUrl: data.clone_url };
}

function connection(pages, key, defaultBranch, identity) {
  const tree = pages[0].object;
  if (
    tree?.__typename !== "Tree" ||
    !/^[a-f0-9]{40,64}$/.test(tree.oid || "") ||
    pages.some(
      (page, index) =>
        page.defaultBranchRef?.name !== defaultBranch ||
        page.object?.oid !== tree.oid ||
        page.object?.__typename !== "Tree" ||
        !Number.isSafeInteger(page[key]?.totalCount) ||
        page[key].totalCount < 0 ||
        !Array.isArray(page[key]?.nodes) ||
        page[key]?.pageInfo?.hasNextPage !== index < pages.length - 1
    )
  ) {
    throw new Error(`${key} inventory or workflow configuration changed during pagination`);
  }
  const nodes = pages.flatMap(page => page[key].nodes);
  const counts = pages.map(page => page[key].totalCount);
  const identities = nodes.map(identity);
  if ((key !== "refs" && new Set(counts).size !== 1) || nodes.length < Math.min(...counts) || nodes.length > Math.max(...counts) || identities.some(id => !id) || new Set(identities).size !== nodes.length) {
    throw new Error(`${key} inventory is incomplete or contains duplicates`);
  }
  if (new Set(counts).size !== 1) console.log(`Branch count changed during inventory (${Math.min(...counts)}–${Math.max(...counts)}); unseen branches will be reconsidered on the next run.`);
  return { nodes, workflowsTree: tree.oid };
}

function initialInventory(owner, repo, defaultBranch) {
  const [page] = graphql(INVENTORY_QUERY, owner, repo, ["-f", `tree=${defaultBranch}:.github/workflows`]);
  const { object: tree, refs } = page;
  if (
    page.defaultBranchRef?.name !== defaultBranch ||
    tree?.__typename !== "Tree" ||
    !/^[a-f0-9]{40,64}$/.test(tree.oid || "") ||
    !Number.isSafeInteger(refs?.totalCount) ||
    !Array.isArray(refs?.nodes) ||
    typeof refs?.pageInfo?.hasNextPage !== "boolean" ||
    refs.nodes.length > 100 ||
    refs.totalCount < refs.nodes.length ||
    (refs.pageInfo.hasNextPage && (refs.nodes.length !== 100 || refs.totalCount <= refs.nodes.length || !refs.pageInfo.endCursor)) ||
    (!refs.pageInfo.hasNextPage && refs.totalCount !== refs.nodes.length) ||
    refs.nodes.some(branch => typeof branch?.name !== "string" || !branch.name) ||
    new Set(refs.nodes.map(branch => branch.name)).size !== refs.nodes.length
  ) {
    throw new Error("Initial branch inventory is incomplete or workflow configuration changed");
  }
  return { branches: refs.nodes, workflowsTree: tree.oid };
}

function inventory(owner, repo, defaultBranch) {
  const pages = graphql(INVENTORY_QUERY, owner, repo, ["-f", `tree=${defaultBranch}:.github/workflows`], true);
  const result = connection(pages, "refs", defaultBranch, branch => branch?.name);
  return { branches: result.nodes, workflowsTree: result.workflowsTree };
}

function openRefs(owner, repo, defaultBranch) {
  const pages = graphql(OPEN_PRS_QUERY, owner, repo, ["-f", `tree=${defaultBranch}:.github/workflows`], true);
  const result = connection(pages, "pullRequests", defaultBranch, pr => pr?.number);
  const refs = new Set();
  for (const pr of result.nodes) {
    if (!pr.baseRefName || !pr.headRefName) throw new Error("Open pull request is missing a branch name");
    refs.add(pr.baseRefName);
    if (pr.headRepository?.nameWithOwner === `${owner}/${repo}`) refs.add(pr.headRefName);
  }
  return { refs, workflowsTree: result.workflowsTree };
}

function checkoutTree(checkout) {
  if (!checkout) throw new Error("BRANCH_GC_DEFAULT_CHECKOUT is required");
  return command("git", ["-C", checkout, "rev-parse", "HEAD:.github/workflows"]).trim();
}

function yamlScalar(raw) {
  const value = raw.trim();
  if (!value || value === '""' || value === "''") return "";
  if (value.startsWith('"')) {
    const match = /^("(?:[^"\\]|\\.)*")(?:\s+#.*)?$/.exec(value);
    if (!match) throw new Error("Unsupported quoted branch value");
    return JSON.parse(match[1]);
  }
  if (value.startsWith("'")) {
    const match = /^'((?:[^']|'')*)'(?:\s+#.*)?$/.exec(value);
    if (!match) throw new Error("Unsupported quoted branch value");
    return match[1].replace(/''/g, "'");
  }
  return value.replace(/\s+#.*$/, "").trim();
}

function discoverStateRoots(checkout) {
  const directory = path.join(checkout, ".github", "workflows");
  const files = fs.readdirSync(directory).filter(file => /\.ya?ml$/.test(file));
  if (files.length === 0) throw new Error("Default-branch workflow configuration is missing");
  const names = new Set(STATE_BRANCHES);
  const prefixes = new Set(STATE_PREFIXES);
  for (const file of files) {
    const fullPath = path.join(directory, file);
    if (!fs.lstatSync(fullPath).isFile()) throw new Error(`Workflow configuration is not a regular file: ${file}`);
    const text = fs.readFileSync(fullPath, "utf8");
    let envIndent = -1;
    let childIndent = -1;
    let scalarIndent = -1;
    const values = [];
    for (const line of text.split(/\r?\n/)) {
      if (!line.trim() || line.trimStart().startsWith("#")) continue;
      const indent = line.length - line.trimStart().length;
      if (scalarIndent >= 0) {
        if (indent > scalarIndent) continue;
        scalarIndent = -1;
      }
      if (line.slice(0, indent).includes("\t")) throw new Error(`Unsupported indentation in ${file}`);
      if (envIndent >= 0 && indent <= envIndent) {
        envIndent = -1;
        childIndent = -1;
      }
      const env = /^( *)(-\s+)?(?:env|"env"|'env'):\s*(.*)$/.exec(line);
      if (env && envIndent < 0) {
        const value = env[3].replace(/\s+#.*$/, "").trim();
        if (value && value !== "{}" && value !== "null" && value !== "~") throw new Error(`Unsupported environment mapping in ${file}`);
        if (!value) envIndent = env[1].length + (env[2]?.length || 0);
        continue;
      }
      if (envIndent >= 0 && indent > envIndent) {
        if (childIndent < 0) childIndent = indent;
        const match = /^\s*(?:"([A-Z_]+)"|'([A-Z_]+)'|([A-Z_]+)):\s*(.*)$/.exec(line);
        const name = match && (match[1] || match[2] || match[3]);
        if (indent === childIndent && STATE_VARIABLES.has(name)) {
          const rawValue = match[4].trim();
          if (/^[|>](?:[+-][1-9]?|[1-9][+-]?)?(?:\s+#.*)?$/.test(rawValue) || /^\*[^\s#]+(?:\s+#.*)?$/.test(rawValue)) {
            throw new Error(`Unsupported YAML alias or block scalar for ${name} in ${file}`);
          }
          values.push({ name, value: yamlScalar(match[4]) });
        }
      }
      if (/:\s*[|>][+-]?\d?\s*(?:#.*)?$/.test(line)) scalarIndent = indent;
    }
    const hasAssetBinding = values.some(item => item.name === "GH_AW_ASSETS_BRANCH" && item.value !== "${{ env.GH_AW_ASSETS_BRANCH }}");
    const hasClaimAdapterBinding = values.some(item => item.name === "GH_AW_CLAIM_ADAPTER_CONFIG" && item.value !== "${{ env.GH_AW_CLAIM_ADAPTER_CONFIG }}");
    for (const { name, value } of values) {
      if (!value) continue;
      if (name === "GH_AW_ASSETS_BRANCH" && value === "${{ env.GH_AW_ASSETS_BRANCH }}" && hasAssetBinding) continue;
      if (name === "GH_AW_CLAIM_ADAPTER_CONFIG" && value === "${{ env.GH_AW_CLAIM_ADAPTER_CONFIG }}" && hasClaimAdapterBinding) continue;
      if (name === "GH_AW_CLAIM_ADAPTER_CONFIG") {
        let config;
        try {
          config = JSON.parse(value);
        } catch {
          throw new Error(`Cannot resolve claim adapter configuration in ${file}`);
        }
        const branchPrefix = config?.["git-tree"]?.["branch-prefix"];
        if (branchPrefix === undefined) continue;
        if (typeof branchPrefix !== "string" || !branchPrefix) throw new Error(`Cannot resolve claim adapter branch prefix in ${file}`);
        const expression = branchPrefix.indexOf("${{");
        const literalPrefix = expression < 0 ? branchPrefix : branchPrefix.slice(0, expression);
        if (!literalPrefix || /[\s$]/.test(literalPrefix)) throw new Error(`Cannot resolve claim adapter branch prefix in ${file}`);
        const normalizedPrefix = normalizeBranchName(literalPrefix);
        if (!normalizedPrefix) throw new Error(`Cannot resolve claim adapter branch prefix in ${file}`);
        prefixes.add(`${normalizedPrefix}/claims/`);
        continue;
      }
      if (name === "GH_AW_ASSETS_BRANCH") {
        const expression = value.indexOf("${{");
        const literalPrefix = expression < 0 ? value : value.slice(0, expression);
        if (expression >= 0 && !literalPrefix) throw new Error(`Cannot resolve dynamic state branch in ${file}: ${name}`);
        const normalized = normalizeBranchName(literalPrefix);
        if (!normalized) throw new Error(`Cannot resolve state branch in ${file}: ${name}`);
        if (expression >= 0) prefixes.add(normalized);
        else names.add(normalized);
        continue;
      }
      const expression = value.indexOf("${{");
      if (expression >= 0) {
        const prefix = value.slice(0, expression);
        if (!prefix || !/^[A-Za-z0-9._/-]+$/.test(prefix)) throw new Error(`Cannot resolve dynamic state branch in ${file}: ${name}`);
        prefixes.add(prefix);
      } else {
        if (/[\s$]/.test(value) || ["|", ">"].includes(value)) throw new Error(`Cannot resolve state branch in ${file}: ${name}`);
        names.add(value);
      }
    }
  }
  return { names, prefixes };
}

function classify(branch, defaultBranch, open, repository, now, roots) {
  if (!branch?.name || branch.name === defaultBranch || roots.names.has(branch.name) || [...roots.prefixes].some(prefix => branch.name.startsWith(prefix)) || open.has(branch.name)) return null;
  const sha = branch.target?.oid;
  const commitTime = Date.parse(branch.target?.committedDate);
  const associated = branch.associatedPullRequests;
  if (
    !/^[a-f0-9]{40,64}$/.test(sha || "") ||
    !Number.isFinite(commitTime) ||
    !associated ||
    !Array.isArray(associated.nodes) ||
    !Number.isInteger(associated.totalCount) ||
    associated.totalCount !== associated.nodes.length ||
    associated.nodes.some(
      pr =>
        !Number.isSafeInteger(pr?.number) ||
        pr.number < 1 ||
        !["OPEN", "CLOSED", "MERGED"].includes(pr.state) ||
        typeof pr.headRefName !== "string" ||
        !pr.headRepository?.nameWithOwner ||
        !/^[a-f0-9]{40,64}$/.test(pr.headRefOid || "") ||
        (pr.state === "CLOSED" && !Number.isFinite(Date.parse(pr.closedAt))) ||
        (pr.state === "MERGED" && !Number.isFinite(Date.parse(pr.mergedAt)))
    ) ||
    new Set(associated.nodes.map(pr => pr.number)).size !== associated.nodes.length
  ) {
    console.warn(`Skipping branch with incomplete tip or PR history: ${branch.name}`);
    return null;
  }
  const history = associated.nodes
    .map(pr => ({
      number: pr.number,
      state: pr.state,
      head: pr.headRefName,
      sha: pr.headRefOid,
      repository: pr.headRepository.nameWithOwner,
      mergedAt: pr.mergedAt,
      closedAt: pr.closedAt,
    }))
    .sort((a, b) => a.number - b.number);
  const fingerprint = createHash("sha256").update(JSON.stringify(history)).digest("hex");
  const notBefore = Math.max(0, ...associated.nodes.map(pr => Date.parse(pr.state === "MERGED" ? pr.mergedAt : pr.closedAt) || 0));
  const prs = associated.nodes.filter(pr => pr.headRefName === branch.name && pr.headRepository?.nameWithOwner === repository);
  if (prs.some(pr => pr.state === "OPEN")) return null;
  const merged = prs.filter(pr => pr.state === "MERGED" && pr.headRefOid === sha).map(pr => ({ reason: "merged", since: Math.max(commitTime, Date.parse(pr.mergedAt)), pr: pr.number }));
  const eligibleMerged = merged.filter(candidate => now - candidate.since >= 7 * DAY);
  if (eligibleMerged.length) return { ...eligibleMerged.sort((a, b) => a.since - b.since)[0], name: branch.name, sha, fingerprint };
  if (merged.length) return null;
  const closed = prs.filter(pr => pr.state === "CLOSED").sort((a, b) => Date.parse(b.closedAt) - Date.parse(a.closedAt) || a.number - b.number);
  if (closed.length) return { name: branch.name, sha, reason: "closed", pr: closed[0].number, fingerprint, notBefore };
  return { name: branch.name, sha, reason: prs.length ? "other" : "no PR", fingerprint, notBefore };
}

function rules(owner, repo, name) {
  const pages = githubApi(["--paginate", "--slurp", `repos/${owner}/${repo}/rules/branches/${encodeURIComponent(name)}?per_page=100`]);
  if (!Array.isArray(pages) || pages.length === 0 || pages.some(page => !Array.isArray(page) || page.some(rule => typeof rule?.type !== "string"))) {
    throw new Error(`Incomplete branch rules for ${name}`);
  }
  return pages.flat();
}

function deletionProtected(owner, repo, name) {
  if (rules(owner, repo, name).some(rule => rule.type === "deletion")) return true;
  const branch = githubApi([`repos/${owner}/${repo}/branches/${encodeURIComponent(name)}`]);
  if (typeof branch.protection?.enabled !== "boolean") throw new Error(`Incomplete branch protection for ${name}`);
  if (branch.protection.enabled) return true;
  const [data] = graphql(PROTECTION_QUERY, owner, repo, ["-f", `ref=refs/heads/${name}`]);
  const ref = data.ref;
  if (!ref || ref.refUpdateRule === undefined) throw new Error(`Incomplete classic branch protection check for ${name}`);
  return ref.refUpdateRule !== null;
}

function ref(owner, repo, name) {
  return graphql(REF_QUERY, owner, repo, ["-f", `ref=refs/heads/${name}`])[0].ref;
}

function pushDelete(candidate, destination) {
  if (typeof destination !== "string" || !destination) throw new Error("Inspected repository push destination is required");
  const fullRef = `refs/heads/${candidate.name}`;
  command("git", ["check-ref-format", fullRef]);
  command("git", ["push", `--force-with-lease=${fullRef}:${candidate.sha}`, destination, `:${fullRef}`]);
}

function orderCandidates(candidates, now) {
  const priority = { merged: 0, closed: 1, other: 2, "no PR": 2 };
  const ordered = [];
  for (const rank of [0, 1, 2]) {
    const group = candidates.filter(candidate => priority[candidate.reason] === rank).sort((a, b) => a.since - b.since || a.name.localeCompare(b.name));
    if (group.length) {
      // Rotate past protected branches so the API budget cannot starve the backlog.
      const start = (Math.floor(now / DAY) * DAILY_ROTATION) % group.length;
      ordered.push(...group.slice(start), ...group.slice(0, start));
    }
  }
  return ordered;
}

function main(args = process.argv.slice(2), env = process.env, overrides = {}) {
  if (args.length === 1 && ["--help", "-h"].includes(args[0])) {
    console.log("Usage: delete-old-copilot-branches.sh [--delete]");
    console.log("Preview by default. Collect merged branches after 7 days and other unchanged branches after 15 days of observations.");
    console.log("Open PR branches, configured state branches, and deletion-protected branches are excluded. MAX_BRANCHES defaults to 100.");
    console.log("For manual runs, BRANCH_GC_OBSERVATION_DAYS overrides 15; 0 skips the waiting period and can delete newly created or changed branches.");
    console.log("The seven-day minimum for matching merged tips is unchanged.");
    console.log("Merged tips are processed first. Missing or old observations restart the timer; invalid snapshots stop observation-based cleanup.");
    console.log("Protection checks are limited per run.");
    return;
  }
  if (args.some(arg => arg !== "--delete") || new Set(args).size !== args.length) throw new Error("Usage: delete-old-copilot-branches.sh [--delete]");
  const services = { repositoryInfo, initialInventory, inventory, openRefs, checkoutTree, discoverStateRoots, loadPriorObservations, deletionProtected, ref, pushDelete, ...overrides };
  const repository = env.GITHUB_REPOSITORY || JSON.parse(command("gh", ["repo", "view", "--json", "nameWithOwner"])).nameWithOwner;
  if (!/^[A-Za-z0-9_.-]+\/[A-Za-z0-9_.-]+$/.test(repository)) throw new Error("Invalid GITHUB_REPOSITORY");
  const [owner, repo] = repository.split("/");
  const max = Number(env.MAX_BRANCHES || "100");
  if (!Number.isSafeInteger(max) || max < 1 || max > 1000) throw new Error("MAX_BRANCHES must be an integer between 1 and 1000");
  const observationInput = env.BRANCH_GC_OBSERVATION_DAYS || String(DEFAULT_OBSERVATION_DAYS);
  const observationDays = Number(observationInput);
  if (!/^\d+$/.test(observationInput) || !Number.isSafeInteger(observationDays) || !Number.isSafeInteger(observationDays * DAY)) {
    throw new Error("BRANCH_GC_OBSERVATION_DAYS must be a nonnegative integer representable in milliseconds");
  }
  if (env.GITHUB_EVENT_NAME === "schedule" && observationDays !== DEFAULT_OBSERVATION_DAYS) {
    throw new Error("Scheduled cleanup must use the default 15-day observation period");
  }
  const deleting = args.includes("--delete");
  if (deleting && !env.BRANCH_GC_STATE_FILE) throw new Error("BRANCH_GC_STATE_FILE is required when deleting branches");
  if (env.GITHUB_ACTIONS === "true" && (!env.BRANCH_GC_STATE_FILE || !/^[1-9]\d*$/.test(env.GITHUB_RUN_ID || ""))) {
    throw new Error("The workflow must provide its observation state file and run ID");
  }
  const { defaultBranch, cloneUrl } = services.repositoryInfo(owner, repo);
  const checkout = env.BRANCH_GC_DEFAULT_CHECKOUT || ".";
  const workflowsTree = services.checkoutTree(checkout);
  const roots = services.discoverStateRoots(checkout);
  const { branches: initialBranches, workflowsTree: initialTree } = services.initialInventory(owner, repo, defaultBranch);
  const { refs: initialOpen, workflowsTree: initialOpenTree } = services.openRefs(owner, repo, defaultBranch);
  if (workflowsTree !== initialTree || workflowsTree !== initialOpenTree) {
    throw new Error("Default-branch workflow configuration changed; refusing branch cleanup");
  }
  const initialNow = Date.now();
  const initialMerged = orderCandidates(
    initialBranches.map(branch => classify(branch, defaultBranch, initialOpen, repository, initialNow, roots)).filter(candidate => candidate?.reason === "merged"),
    initialNow
  );
  if (observationDays !== DEFAULT_OBSERVATION_DAYS) {
    console.warn(`Operator override: ${observationDays} observation days.${observationDays === 0 ? " Newly created or changed branches may be collected immediately." : ""}`);
  }
  console.log(`Fast pass: ${initialMerged.length} merged candidates from ${initialBranches.length} branches before deletion-rule checks. Limit: ${max}.`);
  let selected = 0;
  let deleted = 0;
  let blocked = 0;
  let changed = 0;
  let protectionChecks = 0;
  const attempted = new Set();
  let observations;
  let state;
  function collect(candidates, checkLimit = MAX_PROTECTION_CHECKS) {
    for (const candidate of candidates) {
      if (selected >= max) break;
      if (protectionChecks >= checkLimit) {
        console.log("Reached the per-run branch protection check budget; remaining branches will be reconsidered on a later run.");
        break;
      }
      attempted.add(candidate.name);
      protectionChecks++;
      if (services.deletionProtected(owner, repo, candidate.name)) {
        blocked++;
        console.log(`Blocked by deletion rule: ${candidate.name}`);
        continue;
      }
      console.log(`${deleting ? "Checking" : "Would delete"} ${candidate.name} (${candidate.reason}${candidate.pr ? ` PR #${candidate.pr}` : ""}, ${candidate.sha})`);
      if (!deleting) {
        selected++;
        continue;
      }
      const currentOpen = services.openRefs(owner, repo, defaultBranch);
      if (currentOpen.workflowsTree !== workflowsTree) throw new Error("Default-branch workflow configuration changed during cleanup");
      const current = classify(services.ref(owner, repo, candidate.name), defaultBranch, currentOpen.refs, repository, Date.now(), roots);
      if (!current || current.sha !== candidate.sha || current.reason !== candidate.reason || current.fingerprint !== candidate.fingerprint) {
        if (observations?.branches.delete(candidate.name)) writeObservations(env.BRANCH_GC_STATE_FILE, state);
        changed++;
        console.log(`Skipped changed or protected branch: ${candidate.name}`);
        continue;
      }
      if (protectionChecks >= checkLimit) {
        console.log("Reached the per-run branch protection check budget; remaining branches will be reconsidered on a later run.");
        break;
      }
      protectionChecks++;
      if (services.deletionProtected(owner, repo, candidate.name)) {
        if (observations?.branches.delete(candidate.name)) writeObservations(env.BRANCH_GC_STATE_FILE, state);
        changed++;
        console.log(`Skipped changed or protected branch: ${candidate.name}`);
        continue;
      }
      if (observations?.branches.delete(candidate.name)) writeObservations(env.BRANCH_GC_STATE_FILE, state);
      selected++;
      services.pushDelete(candidate, cloneUrl);
      deleted++;
      console.log(`Deleted ${candidate.name}.`);
    }
  }
  collect(initialMerged, MERGED_PROTECTION_CHECK_LIMIT);
  console.log(`Fast pass: selected ${selected}; deleted ${deleted}; blocked ${blocked}; changed ${changed}.`);

  const { branches, workflowsTree: branchTree } = services.inventory(owner, repo, defaultBranch);
  const { refs: open, workflowsTree: openTree } = services.openRefs(owner, repo, defaultBranch);
  if (workflowsTree !== branchTree || workflowsTree !== openTree) {
    throw new Error("Default-branch workflow configuration changed during cleanup");
  }
  const now = Date.now();
  const classified = branches.map(branch => classify(branch, defaultBranch, open, repository, now, roots)).filter(Boolean);
  const merged = orderCandidates(
    classified.filter(candidate => candidate.reason === "merged" && !attempted.has(candidate.name)),
    now
  );
  console.log(`Scanned ${branches.length} branches; ${merged.length} remaining merged candidates before deletion-rule checks.`);
  collect(merged, MERGED_PROTECTION_CHECK_LIMIT);
  console.log(`Merged-PR pass: selected ${selected}; deleted ${deleted}; blocked ${blocked}; changed ${changed}.`);

  const observedNow = Date.now();
  const previous = services.loadPriorObservations({ repository, defaultBranch, now: observedNow, api: githubApi });
  observations = observe(classified, previous, observedNow, observationDays);
  state = { repository, defaultBranch, runId: env.GITHUB_RUN_ID, observedAt: observedNow, branches: observations.branches };
  if (env.BRANCH_GC_STATE_FILE) writeObservations(env.BRANCH_GC_STATE_FILE, state, env.GITHUB_OUTPUT);
  const closed = observations.ready.filter(candidate => candidate.reason === "closed");
  const remaining = observations.ready.filter(candidate => candidate.reason !== "closed");
  console.log(`${observations.branches.size} under observation; ${closed.length} closed PR and ${remaining.length} other candidates before deletion-rule checks.`);
  collect(orderCandidates(closed, observedNow), CLOSED_PROTECTION_CHECK_LIMIT);
  collect(orderCandidates(remaining, observedNow));
  console.log(`Selected: ${selected}; deleted: ${deleted}; blocked: ${blocked}; changed: ${changed}.`);
}

if (require.main === module) {
  try {
    main();
  } catch (error) {
    console.error(`Branch cleanup failed: ${error.message}`);
    process.exitCode = 1;
  }
}

module.exports = { classify, connection, deletionProtected, discoverStateRoots, initialInventory, main, orderCandidates, pushDelete };
