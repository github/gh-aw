import assert from "node:assert/strict";
import { execFileSync, spawnSync } from "node:child_process";
import { mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { test } from "node:test";
import { fileURLToPath } from "node:url";

const script = fileURLToPath(new URL("./inventory.mjs", import.meta.url));

test("inventories landed commits, deduplicates PR references, and excludes later work", t => {
  const cwd = mkdtempSync(join(tmpdir(), "release-inventory-"));
  t.after(() => rmSync(cwd, { recursive: true }));
  const git = (...args) => execFileSync("git", args, { cwd, stdio: "pipe" });
  const commit = (name, subject) => {
    writeFileSync(join(cwd, name), subject);
    git("add", name);
    git("-c", "user.name=Release Test", "-c", "user.email=test@example.com", "-c", "commit.gpgsign=false", "commit", "-m", subject);
  };

  git("init");
  commit("baseline", "Previous release (#1)");
  git("tag", "base");
  commit("feature", "Feature (#2)");
  commit("merge", "Merge pull request #3 from example/topic");
  commit("followup", "Follow-up (#3)");
  commit("direct", "Mention (#4) without a landing suffix");
  git("tag", "target");
  commit("unreleased", "Unreleased (#5)");

  const run = (...tags) => spawnSync(process.execPath, [script, ...tags], { cwd, encoding: "utf8" });
  const included = run("base", "target");
  assert.equal(included.status, 0, included.stderr);
  const { commits, changedPaths, counts } = JSON.parse(included.stdout);
  assert.deepEqual(
    commits.map(({ pullRequest }) => pullRequest),
    [null, 3, 3, 2]
  );
  assert.deepEqual(changedPaths, ["direct", "feature", "followup", "merge"]);
  assert.deepEqual(counts, { commits: 4, pullRequestReferences: 2, unlinkedCommits: 1, changedPaths: 4 });

  const reversed = run("target", "base");
  assert.notEqual(reversed.status, 0);
  assert.match(reversed.stderr, /must precede/);
  assert.notEqual(run("base", "HEAD").status, 0, "a commit-ish is not a release tag");
});
