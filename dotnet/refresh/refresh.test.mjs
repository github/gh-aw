import { test } from "node:test";
import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { cpSync, mkdtempSync, mkdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const refresh = dirname(fileURLToPath(import.meta.url));
const dotnet = dirname(refresh);
const fixture = t => {
  const dir = mkdtempSync(join(tmpdir(), "refresh-test-"));
  t.after(() => rmSync(dir, { recursive: true, force: true }));
  const bin = join(dir, "bin");
  mkdirSync(bin);
  writeFileSync(join(bin, "sleep"), "#!/bin/sh\nexit 0\n", { mode: 0o755 });
  writeFileSync(
    join(bin, "gh"),
    `#!/bin/sh
case "$2" in
  */actions/workflows/bad.lock.yml/runs*)
    if [ "$RUN_MODE" = error ]; then echo "run request denied" >&2; exit 1; fi
    printf '%s' "$RUN_RESPONSE" ;;
  */actions/workflows/*/runs*) printf '%s' '{"total":0,"ok":0,"done":0,"skip":0}' ;;
  */contents/*/bad.md)
    if [ "$SOURCE_MODE" = error ]; then echo "source request denied" >&2; exit 1; fi
    printf '%s' "$SOURCE_RESPONSE" ;;
  */contents/*/missing.md) printf '' ;;
  */contents/*) printf '%s' "$SOURCE_RESPONSE" ;;
  search/issues) printf '0' ;;
  *) printf '{}' ;;
esac
`,
    { mode: 0o755 }
  );
  return {
    dir,
    env: {
      ...process.env,
      PATH: `${bin}:${process.env.PATH}`,
      RUN_RESPONSE: '{"total":0,"ok":0,"done":0,"skip":0}',
      SOURCE_RESPONSE: "---\nname: Example\non:\n  workflow_dispatch:\nengine: copilot\n---\nBody",
    },
  };
};
const run = (command, args, env) => spawnSync(command, args, { cwd: dotnet, env, encoding: "utf8" });

test("fleet and evidence generators update the relocated deck", t => {
  const { dir, env } = fixture(t);
  const work = join(dir, "dotnet");
  const deck = join(dir, "docs/public/cracktro/dotnet/deck.js");
  mkdirSync(join(work, "data"), { recursive: true });
  mkdirSync(dirname(deck), { recursive: true });
  cpSync(join(dotnet, "data/evidence"), join(work, "data/evidence"), { recursive: true });
  writeFileSync(join(work, "data/inventory.json"), JSON.stringify({ snapshot: "2026-01-31", since: "2026-01-01", repos: [] }));
  writeFileSync(deck, "// @fleet-begin\nold fleet\n// @fleet-end\n// @evidence-begin\nold evidence\n// @evidence-end\n");

  for (const script of ["fleet.mjs", "evidence-gen.mjs"]) {
    const result = spawnSync("node", [join(refresh, script)], { cwd: work, env, encoding: "utf8" });
    assert.equal(result.status, 0, result.stderr);
  }
  const content = readFileSync(deck, "utf8");
  assert.match(content, /const FLEET = \{"snapshot":"2026-01-31"/);
  assert.match(content, /const EVIDENCE = \{"triage":/);
  assert.doesNotMatch(content, /old fleet|old evidence/);
});

test("miner rejects failed and malformed run history without replacing output", t => {
  const { dir, env } = fixture(t);
  const input = join(dir, "repos.tsv");
  const output = join(dir, "inventory.json");
  writeFileSync(input, "dotnet/example\tgood.lock.yml,bad.lock.yml\n");
  for (const [mode, response] of [
    ["error", ""],
    ["response", ""],
    ["response", "not json"],
    ["response", "null"],
    ["response", "[]"],
    ["response", "{}"],
    ["response", '{"total":0,"ok":-1,"done":0,"skip":0}'],
    ["response", '{"total":0,"ok":"0","done":0,"skip":0}'],
  ]) {
    writeFileSync(output, "previous output");
    const result = run("node", [join(refresh, "mine.mjs"), input, output, "2026-01-01"], {
      ...env,
      RUN_MODE: mode,
      RUN_RESPONSE: response,
    });
    assert.notEqual(result.status, 0, `${mode}: ${response}`);
    assert.match(result.stderr, /Failed to retrieve run history for dotnet\/example\/bad\.lock\.yml/);
    if (mode === "error") assert.match(result.stderr, /run request denied/);
    assert.equal(readFileSync(output, "utf8"), "previous output");
  }
});

test("miner preserves legitimate zero and nonzero run counts", t => {
  const { dir, env } = fixture(t);
  const input = join(dir, "repos.tsv");
  const output = join(dir, "inventory.json");
  writeFileSync(input, "dotnet/example\tgood.lock.yml,bad.lock.yml\n");
  const counts = { total: 3, ok: 1, done: 2, skip: 1 };
  const result = run("node", [join(refresh, "mine.mjs"), input, output, "2026-01-01"], {
    ...env,
    RUN_RESPONSE: JSON.stringify(counts),
  });
  assert.equal(result.status, 0, result.stderr);
  const aws = JSON.parse(readFileSync(output, "utf8")).repos[0].aws;
  assert.deepEqual(aws[0].runs, { total: 0, ok: 0, done: 0, skip: 0 });
  assert.deepEqual(aws[1].runs, counts);
  assert.equal(aws[0].hasSource, true);
});

test("parser aborts source retrieval failures without rewriting inventory", t => {
  const { dir, env } = fixture(t);
  const inventory = join(dir, "inventory.json");
  const previous = JSON.stringify({
    repos: [
      {
        repo: "dotnet/example",
        aws: [
          { id: "good", name: "Old" },
          { id: "bad", name: "Stale", hasSource: true },
        ],
      },
    ],
  });
  writeFileSync(inventory, previous);
  const result = run("python3", [join(refresh, "parse.py"), inventory], { ...env, SOURCE_MODE: "error" });
  assert.notEqual(result.status, 0);
  assert.match(result.stderr, /Failed to retrieve workflow source for dotnet\/example\/bad/);
  assert.match(result.stderr, /source request denied/);
  assert.equal(readFileSync(inventory, "utf8"), previous);
});

test("parser preserves successful parsing and missing front matter behavior", t => {
  const { dir, env } = fixture(t);
  const inventory = join(dir, "inventory.json");
  writeFileSync(
    inventory,
    JSON.stringify({
      repos: [
        {
          repo: "dotnet/example",
          aws: [
            { id: "good", name: "Old" },
            { id: "missing", name: "Old", hasSource: true },
          ],
        },
      ],
    })
  );
  const result = run("python3", [join(refresh, "parse.py"), inventory], env);
  assert.equal(result.status, 0, result.stderr);
  const aws = JSON.parse(readFileSync(inventory, "utf8")).repos[0].aws;
  assert.equal(aws[0].name, "Example");
  assert.deepEqual(aws[0].triggers, ["manual"]);
  assert.equal(aws[0].hasSource, true);
  assert.equal(aws[1].hasSource, false);
  assert.equal(aws[1].name, "Old");
});
