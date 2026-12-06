"use strict";

const assert = require("node:assert/strict");
const { execFileSync, spawnSync } = require("node:child_process");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const { test } = require("node:test");
const { classify, main, pushDelete } = require("./delete-old-copilot-branches.cjs");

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
  const json = JSON.stringify(fixture.releases);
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
const eligible = item => classify(item, "main", new Set(), "github/gh-aw", today);

test("cleanup requires matching head, age, complete PR history and preserves state branches", () => {
  assert.equal(eligible(branch("docs/merged", "MERGED", 7)).reason, "merged");
  assert.equal(eligible(branch("docs/recent-merge", "MERGED", 6)), null);
  assert.equal(eligible(branch("docs/new-commit", "MERGED", 40, "b".repeat(40))), null);
  assert.equal(eligible(branch("copilot/closed", "CLOSED", 30)).reason, "closed");
  assert.equal(eligible(branch("copilot/closed", "CLOSED", 29)), null);
  assert.equal(eligible(branch("copilot/no-pr", null, 90)).reason, "no PR");
  assert.equal(eligible(branch("copilot/no-pr", null, 89)), null);
  assert.equal(eligible(branch("linter-miner/closed", "CLOSED", 30)).reason, "closed");
  assert.equal(eligible(branch("linter-miner/no-pr", null, 90)).reason, "no PR");
  assert.equal(eligible(branch("human/no-pr", null, 100)), null);
  assert.equal(eligible(branch("human/closed", "CLOSED", 100)), null);
  assert.equal(eligible(branch("memory/merged", "MERGED", 100)), null);
  assert.equal(eligible(branch("assets/merged", "MERGED", 100)), null);
  assert.equal(eligible(branch("evals/merged", "MERGED", 100)), null);
  assert.equal(eligible(branch("experiments/merged", "MERGED", 100)), null);
  assert.equal(eligible(branch("ledgers/merged", "MERGED", 100)), null);
  assert.equal(eligible(branch("gh-aw-issue-projection/merged", "MERGED", 100)), null);
  assert.equal(eligible(branch("daily/daily-code-metrics", "MERGED", 100)), null);
  assert.equal(eligible(branch("master", "MERGED", 100)), null);
  assert.equal(eligible(branch("main", "MERGED", 100)), null);
  const truncated = branch("docs/truncated");
  truncated.associatedPullRequests.totalCount++;
  assert.equal(eligible(truncated), null);
  const open = branch("docs/open");
  open.associatedPullRequests.nodes.push({ state: "OPEN", headRefName: open.name, headRepository: { nameWithOwner: "github/gh-aw" } });
  open.associatedPullRequests.totalCount++;
  assert.equal(eligible(open), null);
  assert.equal(classify(branch("docs/base"), "main", new Set(["docs/base"]), "github/gh-aw", today), null);
});

function servicesFor(branches, options = {}) {
  const deleted = [];
  let openChecks = 0;
  const services = {
    inventory: () => ({ defaultBranch: "main", branches }),
    openRefs: () => new Set(++openChecks > 1 ? options.newlyOpen || [] : []),
    deletionProtected: (_, __, name) => (options.protected || []).includes(name),
    ref: (_, __, name) => options.changed?.[name] || branches.find(item => item.name === name),
    pushDelete: candidate => {
      deleted.push(candidate.name);
    },
  };
  return { services, deleted };
}

test("cleanup previews without deleting, and deletes oldest eligible branches up to the cap", () => {
  const branches = [branch("docs/new", "MERGED", 10), branch("docs/old", "MERGED", 30), branch("docs/blocked", "MERGED", 40)];
  const fixture = servicesFor(branches, { protected: ["docs/blocked"] });
  const env = { GITHUB_REPOSITORY: "github/gh-aw", MAX_BRANCHES: "1" };
  main([], env, fixture.services);
  assert.deepEqual(fixture.deleted, []);
  main(["--delete"], env, fixture.services);
  assert.deepEqual(fixture.deleted, ["docs/old"]);
});

test("manual and scheduled cleanup only preview closed and no-PR automation branches", () => {
  const branches = [branch("linter-miner/closed", "CLOSED", 50), branch("copilot/no-pr", null, 100), branch("docs/merged", "MERGED", 10)];
  const manual = servicesFor(branches);
  main(["--delete"], { GITHUB_REPOSITORY: "github/gh-aw" }, manual.services);
  assert.deepEqual(manual.deleted, ["docs/merged"]);
  const scheduled = servicesFor(branches);
  main(["--delete", "--scheduled"], { GITHUB_REPOSITORY: "github/gh-aw" }, scheduled.services);
  assert.deepEqual(scheduled.deleted, []);
});

test("scheduled deletion excludes broader policy and rechecks open PRs and changed tips", () => {
  const branches = [branch("docs/merged"), branch("copilot/opened"), branch("copilot/changed"), branch("copilot/safe")];
  const changed = branch("copilot/changed");
  changed.target.oid = "b".repeat(40);
  const fixture = servicesFor(branches, { newlyOpen: ["copilot/opened"], changed: { "copilot/changed": changed } });
  main(["--delete", "--scheduled"], { GITHUB_REPOSITORY: "github/gh-aw" }, fixture.services);
  assert.deepEqual(fixture.deleted, ["copilot/safe"]);
});

test("cleanup rejects invalid limits and surfaces API errors", () => {
  const fixture = servicesFor([]);
  for (const limit of ["0", "-1", "3.5", "NaN", "1001"]) {
    assert.throws(() => main([], { GITHUB_REPOSITORY: "github/gh-aw", MAX_BRANCHES: limit }, fixture.services), /MAX_BRANCHES/);
  }
  fixture.services.inventory = () => {
    throw new Error("API failed");
  };
  assert.throws(() => main(["--delete"], { GITHUB_REPOSITORY: "github/gh-aw" }, fixture.services), /API failed/);
  const ruleFailure = servicesFor([branch("docs/merged")]);
  ruleFailure.services.deletionProtected = () => {
    throw new Error("rule lookup failed");
  };
  assert.throws(() => main(["--delete"], { GITHUB_REPOSITORY: "github/gh-aw" }, ruleFailure.services), /rule lookup failed/);
  assert.deepEqual(ruleFailure.deleted, []);
});

test("conditional deletion passes shell-special branch names as literal git arguments", t => {
  const fixture = harness(t);
  for (const name of hostileRefs) {
    execFileSync("git", ["check-ref-format", `refs/heads/${name}`]);
    const result = fixture.run(`node -e 'require(process.argv[1]).pushDelete({name: process.argv[2], sha: process.argv[3]})' "$SCRIPT" "$REF" "$SHA"`, {
      SCRIPT: path.join(root, "scripts/delete-old-copilot-branches.cjs"),
      REF: name,
      SHA: sha,
    });
    assert.equal(result.status, 0, result.stderr);
  }
  assert.deepEqual(
    fixture.calls().filter(call => call[1] === "push"),
    hostileRefs.map(name => ["git", "push", `--force-with-lease=refs/heads/${name}:${sha}`, "origin", `:refs/heads/${name}`])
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
  const run = expected => spawnSync(process.execPath, ["-e", 'require(process.argv[1]).pushDelete({name:"feature",sha:process.argv[2]})', script, expected], { cwd: checkout, encoding: "utf8" });
  assert.notEqual(run(old).status, 0);
  assert.equal(git("ls-remote", "origin", "refs/heads/feature").split(/\s+/)[0], current);
  assert.equal(run(current).status, 0);
  assert.equal(git("ls-remote", "origin", "refs/heads/feature"), "");
});

test("maintenance workflow defaults to 100 and keeps scheduled scope narrower than manual deletion", () => {
  assert.match(maintenance, /default: 100/);
  assert.match(maintenance, /pull-requests: read/);
  const deletion = step(maintenance, "Delete selected branches");
  assert.match(deletion.section, /github.event.inputs.delete_branches == 'true' \|\| github.event_name == 'schedule'/);
  assert.match(deletion.run, /--delete --scheduled/);
  assert.match(deletion.run, /--delete\n/);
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
