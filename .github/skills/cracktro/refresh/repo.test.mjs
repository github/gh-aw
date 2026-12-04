import { test } from "node:test";
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { fileURLToPath } from "node:url";

process.env.REPO = "octo/deck";
const { parseRemote, resolveRepo, repo } = await import("./repo.mjs");
const SH = fileURLToPath(new URL("./repo.sh", import.meta.url));

const stub = out => cmd => out[cmd] || "";

test("parseRemote reads https, ssh and scp-style remotes", () => {
  assert.equal(parseRemote("https://github.com/octo/deck.git"), "octo/deck");
  assert.equal(parseRemote("https://x-access-token:abc@github.com/octo/deck"), "octo/deck");
  assert.equal(parseRemote("ssh://git@github.com/octo/my.deck.git"), "octo/my.deck");
  assert.equal(parseRemote("git@ghe.example.com:octo/deck.git"), "octo/deck");
  assert.equal(parseRemote("https://github.com/octo/deck.git/"), "octo/deck");
  assert.equal(parseRemote("https://github.com/octo"), "");
  assert.equal(parseRemote(""), "");
});

test("resolveRepo prefers env, then gh, then origin", () => {
  const run = stub({ gh: "gh/view", git: "git@github.com:origin/remote.git" });
  assert.equal(resolveRepo({ REPO: "a/b", GH_REPO: "c/d" }, run), "a/b");
  assert.equal(resolveRepo({ GH_REPO: "ghe.example.com/c/d", GITHUB_REPOSITORY: "e/f" }, run), "c/d");
  assert.equal(resolveRepo({ GITHUB_REPOSITORY: "e/f" }, run), "e/f");
  assert.equal(resolveRepo({}, run), "gh/view");
  assert.equal(resolveRepo({}, stub({ git: "git@github.com:origin/remote.git" })), "origin/remote");
  assert.throws(() => resolveRepo({}, stub({})), /cannot resolve the repository/);
  // the working directory's checkout (gh, then origin) wins over the skill's install location
  assert.equal(resolveRepo({}, [stub({ git: "https://github.com/user/talk.git" }), stub({ gh: "skill/source" })]), "user/talk");
  assert.equal(resolveRepo({}, [stub({}), stub({ gh: "skill/source" })]), "skill/source");
});

test("repo() and repo.sh honour the REPO override", () => {
  assert.equal(repo(), "octo/deck");
  const out = execFileSync("bash", ["-c", `. "${SH}"; echo "$REPO"`], {
    env: { ...process.env, REPO: "", GH_REPO: "ghe.example.com/c/d" },
    encoding: "utf8",
  });
  assert.equal(out.trim(), "c/d");
});
