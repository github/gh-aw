"use strict";

const assert = require("node:assert/strict");
const { execFileSync, spawnSync } = require("node:child_process");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const { test } = require("node:test");
const { classify, connection, discoverStateRoots, main, orderCandidates, pushDelete } = require("./delete-old-copilot-branches.cjs");

const root = path.join(__dirname, "..");
const cleanupScript = path.join(root, "scripts/delete-old-copilot-branches.sh");
const maintenance = fs.readFileSync(path.join(root, ".github/workflows/copilot-maintenance.yml"), "utf8");
const upgrade = fs.readFileSync(path.join(root, ".github/workflows/upgrade-test.yml"), "utf8");
const now = 2000000000;
const hostileRefs = ["copilot/$(touch${IFS}injected)", "copilot/x;touch${IFS}injected;#", "copilot/quote'\"branch", "copilot/HEAD-old"];

function step(source, name) {
  const section = source.split(`- name: ${name}\n`)[1]?.split(/\n      - name:/)[0];
  assert.ok(section, `Missing step: ${name}`);
  const match = section.match(/^        run: \|\n((?:          .*\n|\n)+)/m);
  assert.ok(match, `Missing run block: ${name}`);
  return { section, run: match[1].replace(/^          /gm, "") };
}

function harness(t, fixture = {}) {
  const directory = fs.mkdtempSync(path.join(os.tmpdir(), "gh-aw-maintenance-"));
  t.after(() => fs.rmSync(directory, { recursive: true, force: true }));
  const bin = path.join(directory, "bin");
  fs.mkdirSync(bin);
  fs.mkdirSync(path.join(directory, "scripts"));
  fs.symlinkSync(cleanupScript, path.join(directory, "scripts/delete-old-copilot-branches.sh"));
  fs.writeFileSync(path.join(directory, "fixture.json"), JSON.stringify({ now, branches: [], releases: [], ...fixture }));
  const mock = `#!${process.execPath}
const fs = require("node:fs");
const path = require("node:path");
const { execFileSync } = require("node:child_process");
const fixture = JSON.parse(fs.readFileSync(process.env.FIXTURE, "utf8"));
const tool = path.basename(process.argv[1]);
const args = process.argv.slice(2);
fs.appendFileSync(process.env.CALLS, JSON.stringify([tool, ...args]) + "\\n");
if (tool === "date" && args.join(" ") === "+%s") {
  console.log(fixture.now);
} else if (tool === "git" && args[0] === "fetch") {
  process.exit(fixture.fetchFailure ? 1 : 0);
} else if (tool === "git" && args[0] === "for-each-ref") {
  if (fixture.listFailure) process.exit(1);
  if (args[1] !== "--format=%(refname:strip=3)" || args[2] !== "refs/remotes/origin/copilot/") process.exit(2);
  for (const branch of fixture.branches) console.log(branch.name);
} else if (tool === "git" && args[0] === "log") {
  const branch = fixture.branches.find(branch => "origin/" + branch.name === args[3]);
  if (!branch || branch.date === null) process.exit(1);
  console.log(branch.date);
} else if (tool === "git" && (args[0] === "push" || args[0] === "check-ref-format")) {
  process.exit(fixture.pushFailure ? 1 : 0);
} else if (tool === "gh" && args[0] === "auth") {
  process.exit(0);
} else if (tool === "gh" && args[0] === "pr" && args[1] === "list") {
  if (fixture.prFailure) process.exit(1);
  const branch = fixture.branches.find(branch => branch.name === args[args.indexOf("--head") + 1]);
  if (!branch) process.exit(2);
  console.log(JSON.stringify(branch.state ? [{ number: 1, state: branch.state, headRefName: branch.name }] : []));
} else if (tool === "gh" && args[0] === "api") {
  if (fixture.apiFailure) process.exit(1);
  const endpoint = args[args.length - 1];
  const result = args[1] === "graphql" && fixture.graphql ? fixture.graphql
    : endpoint.includes("/rules/branches/") && fixture.rulePages ? fixture.rulePages
    : endpoint.includes("/branches/") && fixture.branchProtection ? { protection: fixture.branchProtection }
    : fixture.releases;
  const json = JSON.stringify(result);
  const jq = args.indexOf("--jq");
  process.stdout.write(jq === -1 ? json : execFileSync("jq", ["-r", args[jq + 1]], { input: json }));
} else {
  console.error("Unexpected mocked command", tool, args);
  process.exit(2);
}
`;
  for (const tool of ["git", "gh", "date"]) {
    fs.writeFileSync(path.join(bin, tool), mock, { mode: 0o755 });
  }
  const callsFile = path.join(directory, "calls.jsonl");
  const output = path.join(directory, "output");
  fs.writeFileSync(output, "");
  const env = {
    ...process.env,
    PATH: `${bin}${path.delimiter}${process.env.PATH}`,
    FIXTURE: path.join(directory, "fixture.json"),
    CALLS: callsFile,
    GITHUB_OUTPUT: output,
    MAX_BRANCHES: "0",
  };
  return {
    directory,
    run: (script, extraEnv = {}) => spawnSync("bash", ["--noprofile", "--norc", "-e", "-o", "pipefail", "-c", script], { cwd: directory, env: { ...env, ...extraEnv }, encoding: "utf8", timeout: 10000 }),
    cleanup: (args = [], extraEnv = {}) => spawnSync("bash", [cleanupScript, ...args], { cwd: directory, env: { ...env, ...extraEnv }, encoding: "utf8", timeout: 10000 }),
    calls: () =>
      fs.existsSync(callsFile)
        ? fs
            .readFileSync(callsFile, "utf8")
            .trim()
            .split("\n")
            .map(line => JSON.parse(line))
        : [],
    output: () => fs.readFileSync(output, "utf8"),
    assertNoSideEffects: () => assert.equal(fs.existsSync(path.join(directory, "injected")), false),
  };
}

const sha = "a".repeat(40);
const day = 86400 * 1000;
const today = Date.now();
const date = days => new Date(today - days * day).toISOString();
function branch(name, state = "MERGED", age = 40, tip = sha) {
  const prs = state
    ? [
        {
          number: 42,
          state,
          headRefName: name,
          headRefOid: tip,
          headRepository: { nameWithOwner: "github/gh-aw" },
          mergedAt: state === "MERGED" ? date(age) : null,
          closedAt: state === "CLOSED" ? date(age) : null,
        },
      ]
    : [];
  return { name, target: { oid: sha, committedDate: date(age) }, associatedPullRequests: { totalCount: prs.length, nodes: prs } };
}
const workflowTree = "c".repeat(40);
const roots = {
  names: new Set(["master", "work-queue", "custom-state"]),
  prefixes: new Set(["memory/", "assets/", "evals/", "experiments/", "ledgers/", "gh-aw-issue-projection/", "daily/", "custom-assets/"]),
};
const eligible = (item, open = new Set()) => classify(item, "main", open, "github/gh-aw", today, roots);

test("classifies all branches while preserving open PRs, state roots and incomplete histories", () => {
  assert.equal(eligible(branch("docs/merged", "MERGED", 7)).reason, "merged");
  assert.equal(eligible(branch("docs/recent-merge", "MERGED", 6)), null);
  assert.equal(eligible(branch("docs/new-commit", "MERGED", 40, "b".repeat(40))).reason, "other");
  assert.equal(eligible(branch("copilot/closed", "CLOSED", 1)).reason, "closed");
  assert.equal(eligible(branch("copilot/no-pr", null, 1)).reason, "no PR");
  assert.equal(eligible(branch("linter-miner/closed", "CLOSED", 30)).reason, "closed");
  assert.equal(eligible(branch("human/no-pr", null, 1)).reason, "no PR");
  assert.equal(eligible(branch("human/closed", "CLOSED", 1, "b".repeat(40))).reason, "closed");
  for (const name of ["main", "master", "work-queue", "custom-state", "memory/x", "assets/x", "evals/x", "experiments/x", "ledgers/x", "gh-aw-issue-projection/x", "daily/x", "custom-assets/x"]) {
    assert.equal(eligible(branch(name, "MERGED", 100)), null, name);
  }
  const truncated = branch("docs/truncated");
  truncated.associatedPullRequests.totalCount++;
  assert.equal(eligible(truncated), null);
  assert.equal(eligible(branch("docs/open", "OPEN")), null);
  assert.equal(eligible(branch("docs/base"), new Set(["docs/base"])), null);
  const missingHead = branch("docs/missing-head");
  missingHead.associatedPullRequests.nodes[0].headRepository = null;
  assert.equal(eligible(missingHead), null);
});

function servicesFor(branches, options = {}) {
  const deleted = [];
  let openChecks = 0;
  const protectedChecks = new Map();
  const services = {
    repositoryInfo: () => ({ defaultBranch: "main" }),
    checkoutTree: () => workflowTree,
    discoverStateRoots: () => roots,
    initialInventory: () => ({ branches: branches.slice(0, 100), workflowsTree: options.initialTree || workflowTree }),
    inventory: () => ({ branches, workflowsTree: options.inventoryTree || workflowTree }),
    openRefs: () => ({
      refs: new Set(++openChecks > 1 ? options.newlyOpen || [] : options.initialOpen || []),
      workflowsTree: openChecks > 1 && options.changedTree ? "d".repeat(40) : workflowTree,
    }),
    loadPriorObservations: ({ now: observedNow }) => {
      if (!options.priorAgeDays) return null;
      const entries = branches
        .map(item => classify(item, "main", new Set(), "github/gh-aw", observedNow, roots))
        .filter(item => item && item.reason !== "merged")
        .map(item => [item.name, { name: item.name, sha: item.sha, fingerprint: item.fingerprint, firstObservedAt: observedNow - options.priorAgeDays * day }]);
      return { observedAt: observedNow - day, branches: new Map(entries) };
    },
    deletionProtected: (_, __, name) => {
      protectedChecks.set(name, (protectedChecks.get(name) || 0) + 1);
      return (options.protected || []).includes(name) || ((options.newlyProtected || []).includes(name) && protectedChecks.get(name) > 1);
    },
    ref: (_, __, name) => options.changed?.[name] || branches.find(item => item.name === name),
    pushDelete: candidate => {
      if (options.beforePush) options.beforePush(candidate);
      deleted.push(candidate.name);
    },
  };
  return { services, deleted };
}

function stateEnv(t, extra = {}) {
  const directory = fs.mkdtempSync(path.join(os.tmpdir(), "gh-aw-branch-state-"));
  t.after(() => fs.rmSync(directory, { recursive: true, force: true }));
  return { GITHUB_REPOSITORY: "github/gh-aw", BRANCH_GC_STATE_FILE: path.join(directory, "observations.json"), ...extra };
}

test("cleanup previews safely and prioritizes merged PRs under the cap", t => {
  const branches = [branch("docs/merged", "MERGED", 40), branch("human/closed", "CLOSED", 30), branch("human/no-pr", null, 100), branch("docs/blocked", "CLOSED", 40)];
  const fixture = servicesFor(branches, { protected: ["docs/blocked"], priorAgeDays: 15 });
  const env = stateEnv(t, { MAX_BRANCHES: "1" });
  main([], env, fixture.services);
  assert.deepEqual(fixture.deleted, []);
  main(["--delete"], env, fixture.services);
  assert.deepEqual(fixture.deleted, ["docs/merged"]);
  const remaining = JSON.parse(fs.readFileSync(env.BRANCH_GC_STATE_FILE, "utf8")).branches.map(entry => entry.name);
  assert.ok(remaining.includes("human/closed"));
  assert.ok(remaining.includes("human/no-pr"));
});

test("scheduled cleanup collects closed and no-PR branches outside automation prefixes", t => {
  const branches = [branch("human/closed", "CLOSED", 50), branch("human/no-pr", null, 1), branch("docs/merged", "MERGED", 10), branch("work-queue", null, 100)];
  const fixture = servicesFor(branches, { priorAgeDays: 15 });
  main(["--delete"], stateEnv(t), fixture.services);
  assert.deepEqual(fixture.deleted, ["docs/merged", "human/closed", "human/no-pr"]);
});

test("merged cleanup starts before the full inventory and observation-based passes", t => {
  const branches = [branch("human/closed", "CLOSED", 30), branch("human/no-pr", null, 30), branch("docs/merged", "MERGED", 30)];
  const events = [];
  const fixture = servicesFor(branches, { priorAgeDays: 15, beforePush: candidate => events.push(`delete:${candidate.name}`) });
  const inventory = fixture.services.inventory;
  fixture.services.inventory = (...args) => {
    events.push("full inventory");
    return inventory(...args);
  };
  const load = fixture.services.loadPriorObservations;
  fixture.services.loadPriorObservations = args => {
    events.push("load observations");
    return load(args);
  };
  main(["--delete"], stateEnv(t), fixture.services);
  assert.deepEqual(events, ["delete:docs/merged", "full inventory", "load observations", "delete:human/closed", "delete:human/no-pr"]);
});

test("full inventory still cleans merged branches outside the first page", t => {
  const branches = [...Array.from({ length: 100 }, (_, i) => branch(`memory/state-${i}`, null, 30)), branch("docs/later", "MERGED", 30)];
  const fixture = servicesFor(branches);
  main(["--delete"], stateEnv(t), fixture.services);
  assert.deepEqual(fixture.deleted, ["docs/later"]);
});

test("an incomplete full inventory stops cleanup after the fast pass", t => {
  const fixture = servicesFor([branch("docs/merged", "MERGED", 30)]);
  fixture.services.inventory = () => {
    throw new Error("inventory incomplete");
  };
  assert.throws(() => main(["--delete"], stateEnv(t), fixture.services), /inventory incomplete/);
  assert.deepEqual(fixture.deleted, ["docs/merged"]);
});

test("invalid observations stop the deferred pass after merged cleanup", t => {
  const fixture = servicesFor([branch("docs/merged", "MERGED", 30), branch("human/closed", "CLOSED", 30)]);
  fixture.services.loadPriorObservations = () => {
    throw new Error("invalid observations");
  };
  const env = stateEnv(t);
  assert.throws(() => main(["--delete"], env, fixture.services), /invalid observations/);
  assert.deepEqual(fixture.deleted, ["docs/merged"]);
  assert.equal(fs.existsSync(env.BRANCH_GC_STATE_FILE), false);
});

test("merged cleanup still rechecks open PRs, branch tips and deletion rules", t => {
  const branches = [branch("docs/opened", "MERGED", 30), branch("docs/changed", "MERGED", 30), branch("docs/protected", "MERGED", 30), branch("docs/safe", "MERGED", 30)];
  const changed = branch("docs/changed", "MERGED", 30);
  changed.target.oid = "b".repeat(40);
  const fixture = servicesFor(branches, { newlyOpen: ["docs/opened"], changed: { "docs/changed": changed }, newlyProtected: ["docs/protected"] });
  main(["--delete"], stateEnv(t), fixture.services);
  assert.deepEqual(fixture.deleted, ["docs/safe"]);
});

test("the first run only deletes previously merged tips and starts observing other branches", t => {
  const branches = [branch("human/closed", "CLOSED", 50), branch("human/no-pr", null, 100), branch("docs/merged", "MERGED", 10)];
  const fixture = servicesFor(branches);
  const env = stateEnv(t);
  main(["--delete"], env, fixture.services);
  assert.deepEqual(fixture.deleted, ["docs/merged"]);
  assert.deepEqual(
    JSON.parse(fs.readFileSync(env.BRANCH_GC_STATE_FILE, "utf8")).branches.map(entry => entry.name),
    ["human/closed", "human/no-pr"]
  );
});

test("manual observation override can collect without prior observations while retaining safety exclusions", t => {
  const branches = [
    branch("human/closed", "CLOSED", 1),
    branch("human/no-pr", null, 0),
    branch("human/recent-merge", "MERGED", 1),
    branch("main", "CLOSED", 1),
    branch("work-queue", null, 100),
    branch("memory/state", null, 100),
    branch("docs/open", "OPEN", 1),
    branch("docs/protected", "CLOSED", 1),
    branch("docs/newly-open", "CLOSED", 1),
    branch("docs/newly-protected", "CLOSED", 1),
    branch("docs/changed", "CLOSED", 1),
  ];
  const changed = branch("docs/changed", "CLOSED", 1);
  changed.target.oid = "b".repeat(40);
  const fixture = servicesFor(branches, {
    protected: ["docs/protected"],
    newlyOpen: ["docs/newly-open"],
    newlyProtected: ["docs/newly-protected"],
    changed: { "docs/changed": changed },
  });
  const env = stateEnv(t, { BRANCH_GC_OBSERVATION_DAYS: "0", GITHUB_EVENT_NAME: "workflow_dispatch" });
  main(["--delete"], env, fixture.services);
  assert.deepEqual(fixture.deleted, ["human/closed", "human/no-pr"]);

  const capped = servicesFor(branches.slice(0, 2));
  main(["--delete"], stateEnv(t, { BRANCH_GC_OBSERVATION_DAYS: "0", MAX_BRANCHES: "1" }), capped.services);
  assert.deepEqual(capped.deleted, ["human/closed"]);
});

test("manual nonzero observation overrides require the specified period", t => {
  const branches = [branch("human/closed", "CLOSED", 30)];
  const before = servicesFor(branches, { priorAgeDays: 2 });
  main(["--delete"], stateEnv(t, { BRANCH_GC_OBSERVATION_DAYS: "3" }), before.services);
  assert.deepEqual(before.deleted, []);
  const ready = servicesFor(branches, { priorAgeDays: 3 });
  main(["--delete"], stateEnv(t, { BRANCH_GC_OBSERVATION_DAYS: "3" }), ready.services);
  assert.deepEqual(ready.deleted, ["human/closed"]);
});

test("scheduled cleanup cannot override the default observation period", t => {
  const branches = [branch("human/closed", "CLOSED", 30)];
  const fixture = servicesFor(branches, { priorAgeDays: 3 });
  main(["--delete"], stateEnv(t, { GITHUB_EVENT_NAME: "schedule" }), fixture.services);
  assert.deepEqual(fixture.deleted, []);
  assert.throws(() => main([], stateEnv(t, { GITHUB_EVENT_NAME: "schedule", BRANCH_GC_OBSERVATION_DAYS: "0" }), fixture.services), /Scheduled cleanup/);
  assert.deepEqual(fixture.deleted, []);
});

test("a newly closed PR cannot inherit an older no-PR observation", t => {
  const closed = branch("human/topic", "CLOSED", 1);
  const before = eligible(branch("human/topic", null, 100));
  const fixture = servicesFor([closed]);
  fixture.services.loadPriorObservations = ({ now: observedNow }) => ({
    observedAt: observedNow - day,
    branches: new Map([[before.name, { name: before.name, sha: before.sha, fingerprint: before.fingerprint, firstObservedAt: observedNow - 20 * day }]]),
  });
  const env = stateEnv(t);
  main(["--delete"], env, fixture.services);
  assert.deepEqual(fixture.deleted, []);
  const [entry] = JSON.parse(fs.readFileSync(env.BRANCH_GC_STATE_FILE, "utf8")).branches;
  assert.ok(entry.firstObservedAt > today - day);
});

test("deletion rechecks open PRs, branch tips, PR state and deletion rules", t => {
  const branches = [branch("docs/opened", "CLOSED"), branch("docs/changed", "CLOSED"), branch("docs/reopened", "CLOSED"), branch("docs/protected", "CLOSED"), branch("docs/safe", "CLOSED")];
  const changed = branch("docs/changed", "CLOSED");
  changed.target.oid = "b".repeat(40);
  const reopened = branch("docs/reopened", "OPEN");
  const fixture = servicesFor(branches, { priorAgeDays: 15, newlyOpen: ["docs/opened"], changed: { "docs/changed": changed, "docs/reopened": reopened }, newlyProtected: ["docs/protected"] });
  main(["--delete"], stateEnv(t), fixture.services);
  assert.deepEqual(fixture.deleted, ["docs/safe"]);
});

test("cleanup fails closed on changed configuration and leaves no state for a failed delete", t => {
  const branches = [branch("human/closed", "CLOSED", 40)];
  const wrongTree = servicesFor(branches, { priorAgeDays: 15, inventoryTree: "d".repeat(40) });
  assert.throws(() => main(["--delete"], stateEnv(t), wrongTree.services), /configuration changed/);
  assert.deepEqual(wrongTree.deleted, []);
  const treeChanged = servicesFor(branches, { priorAgeDays: 15, changedTree: true });
  assert.throws(() => main(["--delete"], stateEnv(t), treeChanged.services), /configuration changed/);
  assert.deepEqual(treeChanged.deleted, []);
  const env = stateEnv(t);
  const pushFailed = servicesFor(branches, {
    priorAgeDays: 15,
    beforePush: () => {
      assert.deepEqual(JSON.parse(fs.readFileSync(env.BRANCH_GC_STATE_FILE, "utf8")).branches, []);
      throw new Error("push failed");
    },
  });
  assert.throws(() => main(["--delete"], env, pushFailed.services), /push failed/);
});

test("cleanup rejects invalid limits and surfaces API errors", t => {
  const fixture = servicesFor([]);
  for (const limit of ["0", "-1", "3.5", "NaN", "1001"]) {
    assert.throws(() => main([], { GITHUB_REPOSITORY: "github/gh-aw", MAX_BRANCHES: limit }, fixture.services), /MAX_BRANCHES/);
  }
  for (const days of ["-1", "3.5", "NaN", "1e2", " ", "9007199254740991"]) {
    assert.throws(() => main([], { GITHUB_REPOSITORY: "github/gh-aw", BRANCH_GC_OBSERVATION_DAYS: days }, fixture.services), /BRANCH_GC_OBSERVATION_DAYS/);
  }
  const corrupt = servicesFor([branch("human/closed", "CLOSED", 1)]);
  corrupt.services.loadPriorObservations = () => {
    throw new Error("invalid observations");
  };
  assert.throws(() => main(["--delete"], stateEnv(t, { BRANCH_GC_OBSERVATION_DAYS: "0" }), corrupt.services), /invalid observations/);
  assert.deepEqual(corrupt.deleted, []);
  fixture.services.inventory = () => {
    throw new Error("API failed");
  };
  assert.throws(() => main(["--delete"], stateEnv(t), fixture.services), /API failed/);
  const ruleFailure = servicesFor([branch("docs/merged")]);
  ruleFailure.services.deletionProtected = () => {
    throw new Error("rule lookup failed");
  };
  assert.throws(() => main(["--delete"], stateEnv(t), ruleFailure.services), /rule lookup failed/);
  assert.deepEqual(ruleFailure.deleted, []);
});

test("inventory pagination rejects missing pages, duplicates and changed workflow trees", () => {
  const page = (names, more, total = 2, tree = workflowTree) => ({
    defaultBranchRef: { name: "main" },
    object: { oid: tree, __typename: "Tree" },
    refs: { totalCount: total, nodes: names.map(name => ({ name })), pageInfo: { hasNextPage: more } },
  });
  assert.deepEqual(
    connection([page(["one"], true), page(["two"], false)], "refs", "main", item => item.name).nodes.map(item => item.name),
    ["one", "two"]
  );
  assert.equal(connection([page(["one"], true), page(["two"], false, 3)], "refs", "main", item => item.name).nodes.length, 2);
  assert.throws(() => connection([page(["one"], false)], "refs", "main", item => item.name), /incomplete/);
  assert.throws(() => connection([page(["one"], true), page(["one"], false)], "refs", "main", item => item.name), /duplicates/);
  assert.throws(() => connection([page(["one"], true), page(["two"], false, 2, "d".repeat(40))], "refs", "main", item => item.name), /changed/);
});

test("initial inventory reads only the first complete branch page", t => {
  const page = {
    defaultBranchRef: { name: "main" },
    object: { oid: workflowTree, __typename: "Tree" },
    refs: { totalCount: 1, nodes: [branch("docs/merged")], pageInfo: { hasNextPage: false, endCursor: "cursor" } },
  };
  const fixture = harness(t, { graphql: { data: { repository: page } } });
  const run = fixture.run(`node -e 'console.log(JSON.stringify(require(process.argv[1]).initialInventory("github", "gh-aw", "main")))' "$SCRIPT"`, {
    SCRIPT: path.join(root, "scripts/delete-old-copilot-branches.cjs"),
  });
  assert.equal(run.status, 0, run.stderr);
  assert.equal(JSON.parse(run.stdout).branches[0].name, "docs/merged");
  assert.equal(fixture.calls().length, 1);
  assert.ok(!fixture.calls()[0].includes("--paginate"));

  page.refs = { totalCount: 101, nodes: [branch("docs/merged")], pageInfo: { hasNextPage: true, endCursor: "cursor" } };
  const malformed = harness(t, { graphql: { data: { repository: page } } });
  const failed = malformed.run(`node -e 'require(process.argv[1]).initialInventory("github", "gh-aw", "main")' "$SCRIPT"`, {
    SCRIPT: path.join(root, "scripts/delete-old-copilot-branches.cjs"),
  });
  assert.notEqual(failed.status, 0);
  assert.match(failed.stderr, /Initial branch inventory is incomplete/);
});

test("daily rotation and reserved protection checks prevent priority groups from starving the backlog", t => {
  const candidates = Array.from({ length: 400 }, (_, i) => ({ name: `closed/${String(i).padStart(3, "0")}`, reason: "closed", since: 0 }));
  const lowerPriority = Array.from({ length: 400 }, (_, i) => ({ name: `other/${String(i).padStart(3, "0")}`, reason: "no PR", since: 0 }));
  const seen = new Set();
  for (let dayNumber = 0; dayNumber < 4; dayNumber++) {
    const ordered = orderCandidates([...candidates, { name: "merged", reason: "merged", since: 0 }], dayNumber * day);
    assert.equal(ordered[0].name, "merged");
    for (const candidate of ordered.filter(candidate => candidate.reason === "closed").slice(0, 350)) seen.add(candidate.name);
  }
  assert.equal(seen.size, candidates.length);

  const branches = [...candidates.map(candidate => branch(candidate.name, "CLOSED", 40)), ...lowerPriority.map(candidate => branch(candidate.name, null, 40))];
  const fixture = servicesFor(branches, { priorAgeDays: 15 });
  const checks = new Set();
  fixture.services.deletionProtected = (_, __, name) => {
    checks.add(name);
    return true;
  };
  t.mock.method(console, "log", () => {});
  main(["--delete"], stateEnv(t), fixture.services);
  assert.equal([...checks].filter(name => name.startsWith("closed/")).length, 280);
  assert.equal([...checks].filter(name => name.startsWith("other/")).length, 70);
  assert.deepEqual(fixture.deleted, []);
});

test("state root discovery handles configured names and prefixes and rejects ambiguous configuration", t => {
  const directory = fs.mkdtempSync(path.join(os.tmpdir(), "gh-aw-state-roots-"));
  t.after(() => fs.rmSync(directory, { recursive: true, force: true }));
  const workflows = path.join(directory, ".github/workflows");
  fs.mkdirSync(workflows, { recursive: true });
  const file = path.join(workflows, "state.yml");
  fs.writeFileSync(
    file,
    [
      "env:",
      "    GH_AW_MEMORY_BRANCH_NAME: 'custom-memory' # persistent",
      '    GH_AW_ASSETS_BRANCH: "custom--assets/${{ github.workflow }}"',
      '    GH_AW_CLAIM_ADAPTER_CONFIG: "{\\"effect-type\\":\\"git_tree\\",\\"git-tree\\":{\\"branch-prefix\\":\\"custom--memory\\"}}"',
      "jobs:",
      "  test:",
      "    steps:",
      "      - env:",
      "          BRANCH_NAME: custom-state",
      "          GH_AW_ASSETS_BRANCH: ${{ env.GH_AW_ASSETS_BRANCH }}",
      '          GH_AW_CLAIM_ADAPTER_CONFIG: \'{"effect-type":"git_tree","git-tree":{"branch-prefix":"nested--memory"}}\'',
      "        run: |",
      "          env: { BRANCH_NAME: not-a-workflow-env }",
      "      - env:",
      "          GH_AW_CLAIM_ADAPTER_CONFIG: ${{ env.GH_AW_CLAIM_ADAPTER_CONFIG }}",
      "        run: |",
      "          true",
      "",
    ].join("\n")
  );
  const configured = discoverStateRoots(directory);
  for (const name of ["master", "work-queue", "custom-memory", "custom-state"]) assert.ok(configured.names.has(name), name);
  for (const prefix of ["custom-assets/", "custom-memory/claims/", "nested-memory/claims/"]) assert.ok(configured.prefixes.has(prefix), prefix);
  assert.ok(!configured.prefixes.has("custom-memory-claims/"));
  assert.ok(!configured.names.has("not-a-workflow-env"));
  fs.writeFileSync(file, "env:\n  GH_AW_ASSETS_BRANCH: project--assets\n");
  assert.ok(discoverStateRoots(directory).names.has("project-assets"));
  fs.writeFileSync(file, "env:\n  BRANCH_NAME: *state\n");
  assert.throws(() => discoverStateRoots(directory), /Unsupported YAML alias/);
  fs.writeFileSync(file, "env:\n  GH_AW_STATE_BRANCH: |-\n    hidden-state\n");
  assert.throws(() => discoverStateRoots(directory), /Unsupported YAML alias or block scalar/);
  fs.writeFileSync(file, "env:\n  GH_AW_STATE_BRANCH: ${{ inputs.branch }}\n");
  assert.throws(() => discoverStateRoots(directory), /Cannot resolve dynamic state branch/);
  fs.writeFileSync(file, "env: {BRANCH_NAME: hidden-state}\n");
  assert.throws(() => discoverStateRoots(directory), /Unsupported environment mapping/);
});

test("deletion checks every rules page and respects classic branch protection", t => {
  const check = (fixture, name) =>
    fixture.run(`node -e 'console.log(require(process.argv[1]).deletionProtected("github", "gh-aw", process.argv[2]))' "$SCRIPT" "$REF"`, {
      SCRIPT: path.join(root, "scripts/delete-old-copilot-branches.cjs"),
      REF: name,
    });
  const rules = harness(t, { rulePages: [[{ type: "required_signatures" }], [{ type: "deletion" }]] });
  const deletedRule = check(rules, "feature/test");
  assert.equal(deletedRule.status, 0, deletedRule.stderr);
  assert.equal(deletedRule.stdout.trim(), "true");
  assert.deepEqual(rules.calls(), [["gh", "api", "--paginate", "--slurp", "repos/github/gh-aw/rules/branches/feature%2Ftest?per_page=100"]]);
  const classic = harness(t, { rulePages: [[]], branchProtection: { enabled: true } });
  const protectedBranch = check(classic, "feature/test");
  assert.equal(protectedBranch.status, 0, protectedBranch.stderr);
  assert.equal(protectedBranch.stdout.trim(), "true");
  const classicRule = harness(t, {
    rulePages: [[]],
    branchProtection: { enabled: false },
    graphql: { data: { repository: { ref: { refUpdateRule: { pattern: "feature/*" } } } } },
  });
  assert.equal(check(classicRule, "feature/test").stdout.trim(), "true");
  const missingClassicRule = harness(t, { rulePages: [[]], branchProtection: { enabled: false }, graphql: { data: { repository: { ref: {} } } } });
  assert.notEqual(check(missingClassicRule, "feature/test").status, 0);
  const malformed = harness(t, { rulePages: [{ type: "deletion" }] });
  assert.notEqual(check(malformed, "feature/test").status, 0);
});

test("conditional deletion passes shell-special branch names as literal git arguments", t => {
  const fixture = harness(t);
  const destination = "https://github.com/github/gh-aw.git";
  for (const name of hostileRefs) {
    execFileSync("git", ["check-ref-format", `refs/heads/${name}`]);
    const result = fixture.run(`node -e 'require(process.argv[1]).pushDelete({name: process.argv[2], sha: process.argv[3]}, process.argv[4])' "$SCRIPT" "$REF" "$SHA" "$DESTINATION"`, {
      SCRIPT: path.join(root, "scripts/delete-old-copilot-branches.cjs"),
      REF: name,
      SHA: sha,
      DESTINATION: destination,
    });
    assert.equal(result.status, 0, result.stderr);
  }
  assert.deepEqual(
    fixture.calls().filter(call => call[1] === "push"),
    hostileRefs.map(name => ["git", "push", `--force-with-lease=refs/heads/${name}:${sha}`, destination, `:refs/heads/${name}`])
  );
  fixture.assertNoSideEffects();
});

test("conditional deletion refuses a branch that moved after inspection", t => {
  const directory = fs.mkdtempSync(path.join(os.tmpdir(), "gh-aw-lease-"));
  t.after(() => fs.rmSync(directory, { recursive: true, force: true }));
  const remote = path.join(directory, "remote.git");
  const checkout = path.join(directory, "checkout");
  execFileSync("git", ["init", "--bare", "--quiet", remote]);
  execFileSync("git", ["init", "--quiet", "-b", "feature", checkout]);
  const git = (...args) => execFileSync("git", args, { cwd: checkout, encoding: "utf8", stdio: ["ignore", "pipe", "pipe"] }).trim();
  git("remote", "add", "origin", remote);
  fs.writeFileSync(path.join(checkout, "file"), "first");
  git("add", "file");
  git("-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "--quiet", "-m", "first");
  git("push", "--quiet", "origin", "feature");
  const old = git("rev-parse", "HEAD");
  fs.writeFileSync(path.join(checkout, "file"), "second");
  git("add", "file");
  git("-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "--quiet", "-m", "second");
  git("push", "--quiet", "origin", "feature");
  const current = git("rev-parse", "HEAD");
  const script = path.join(root, "scripts/delete-old-copilot-branches.cjs");
  const run = expected =>
    spawnSync(process.execPath, ["-e", 'require(process.argv[1]).pushDelete({name:"feature",sha:process.argv[2]},process.argv[3])', script, expected, remote], {
      cwd: checkout,
      encoding: "utf8",
    });
  assert.notEqual(run(old).status, 0);
  assert.equal(git("ls-remote", "origin", "refs/heads/feature").split(/\s+/)[0], current);
  assert.equal(run(current).status, 0);
  assert.equal(git("ls-remote", "origin", "refs/heads/feature"), "");
});

test("maintenance workflow persists observations and applies the same policy on schedule", () => {
  assert.match(maintenance, /default: 100/);
  assert.match(maintenance, /observation_days:\n(?:[^\n]*\n){3}\s*default: 15/);
  assert.match(maintenance, /actions: read/);
  assert.match(maintenance, /pull-requests: read/);
  assert.match(maintenance, /github.run_attempt == 1/);
  assert.match(maintenance, /github\.ref == format\('refs\/heads\/\{0\}', github\.event\.repository\.default_branch\)/);
  const repositoryCheckout = maintenance.split("name: Checkout repository\n")[1]?.split(/\n      - name:/)[0];
  assert.ok(repositoryCheckout, "Missing authenticated repository checkout");
  assert.match(repositoryCheckout, /persist-credentials: true/);
  assert.doesNotMatch(repositoryCheckout, /path:/);
  const defaultCheckout = maintenance.split("name: Checkout default branch configuration\n")[1]?.split(/\n      - name:/)[0];
  assert.ok(defaultCheckout, "Missing default-branch checkout");
  assert.match(defaultCheckout, /ref: \$\{\{ github\.event\.repository\.default_branch \}\}/);
  assert.match(defaultCheckout, /path: \.branch-gc-default/);
  assert.match(defaultCheckout, /persist-credentials: false/);
  assert.match(defaultCheckout, /sparse-checkout-cone-mode: false/);
  assert.match(defaultCheckout, /\/\.github\/workflows\//);
  assert.match(defaultCheckout, /\/scripts\/delete-old-copilot-branches\.sh/);
  assert.match(defaultCheckout, /\/scripts\/delete-old-copilot-branches\.cjs/);
  assert.match(defaultCheckout, /\/scripts\/branch-gc-observations\.cjs/);
  assert.match(defaultCheckout, /\/actions\/setup\/js\/normalize_branch_name\.cjs/);
  assert.match(maintenance, /name: Save branch observations[\s\S]*?observations_written == 'true'/);
  const collection = step(maintenance, "Collect branches");
  assert.match(collection.section, /BRANCH_GC_STATE_FILE:/);
  assert.match(collection.section, /BRANCH_GC_DEFAULT_CHECKOUT: \$\{\{ github\.workspace \}\}\/\.branch-gc-default/);
  assert.doesNotMatch(collection.section, /working-directory:/);
  assert.match(collection.section, /BRANCH_GC_OBSERVATION_DAYS: \$\{\{ github\.event_name == 'workflow_dispatch' && github\.event\.inputs != null && format\('\{0\}', github\.event\.inputs\.observation_days\) \|\| '15' \}\}/);
  assert.match(collection.run, /\.branch-gc-default\/scripts\/delete-old-copilot-branches\.sh/);
  assert.doesNotMatch(collection.run, /(?:^|\s)\.\/scripts\/delete-old-copilot-branches\.sh/);
  assert.match(collection.run, /"\$EVENT_NAME" == "schedule" \|\| "\$DELETE_BRANCHES" == "true"/);
  assert.match(collection.run, /--delete/);
});

test("state root discovery includes roots declared by repository workflow files", () => {
  const configured = discoverStateRoots(root);
  for (const name of ["memory/daily-news", "daily/daily-code-metrics", "evals/eslintrefiner"]) assert.ok(configured.names.has(name), name);
});

test("release selection transports shell-special tags through environment data", t => {
  const selection = step(upgrade, "Find target and previous releases");
  assert.match(selection.section, /RELEASE_TAG: \$\{\{ github.event.release.tag_name \}\}/);
  assert.match(selection.section, /EVENT_NAME: \$\{\{ github.event_name \}\}/);
  assert.doesNotMatch(selection.run, /\$\{\{/);
  for (const tag of hostileRefs.slice(0, 3).map(ref => ref.replace("copilot/", "v1-"))) {
    execFileSync("git", ["check-ref-format", `refs/tags/${tag}`]);
    const fixture = harness(t, {
      releases: [
        { tag_name: tag, draft: false },
        { tag_name: "v0.9.0", draft: false },
      ],
    });
    const result = fixture.run(selection.run, { EVENT_NAME: "release", RELEASE_TAG: tag });
    assert.equal(result.status, 0, result.stderr);
    assert.equal(fixture.output(), `latest=${tag}\nprevious=v0.9.0\n`);
    assert.deepEqual(
      fixture.calls().map(call => call.slice(0, 2)),
      [["gh", "api"]]
    );
    fixture.assertNoSideEffects();
  }
});

test("scheduled upgrade selection skips drafts and includes prereleases", t => {
  const fixture = harness(t, {
    releases: [
      { tag_name: "draft", draft: true },
      { tag_name: "v1.0.0-rc.1", draft: false },
      { tag_name: "v0.9.0", draft: false },
    ],
  });
  const result = fixture.run(step(upgrade, "Find target and previous releases").run, { EVENT_NAME: "schedule", RELEASE_TAG: "" });
  assert.equal(result.status, 0, result.stderr);
  assert.equal(fixture.output(), "latest=v1.0.0-rc.1\nprevious=v0.9.0\n");
});

test("upgrade selection fails without two releases", t => {
  const fixture = harness(t, { releases: [{ tag_name: "v1.0.0", draft: false }] });
  const result = fixture.run(step(upgrade, "Find target and previous releases").run, { EVENT_NAME: "release", RELEASE_TAG: "v1.0.0" });
  assert.notEqual(result.status, 0);
  assert.equal(fixture.output(), "");
});
