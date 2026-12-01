"use strict";

const assert = require("node:assert/strict");
const { test } = require("node:test");
const { OSV_QUERY_BATCH, parseModules, selectedDependencies, scan } = require("./go-osv-scan.cjs");

test("scans all selected modules, including transitives and effective replacements", () => {
  const modules = [
    { Path: "example.com/main", Main: true },
    { Path: "example.com/direct", Version: "v1.0.0", Dir: 'path with "quotes" and {braces}' },
    { Path: "example.com/indirect", Version: "v2.0.0", Indirect: true, Replace: { Path: "example.com/fork", Version: "v2.2.0" } },
    { Path: "example.com/transitive", Version: "v3.0.0" },
  ];
  const stream = modules.map(module => JSON.stringify(module, null, 2)).join("\n");
  const { module, dependencies } = selectedDependencies(parseModules(stream));

  assert.equal(module, "example.com/main");
  assert.deepEqual(dependencies, [
    { path: "example.com/direct", version: "v1.0.0", effective_path: "example.com/direct", effective_version: "v1.0.0", replaced: false },
    { path: "example.com/indirect", version: "v2.0.0", effective_path: "example.com/fork", effective_version: "v2.2.0", replaced: true },
    { path: "example.com/transitive", version: "v3.0.0", effective_path: "example.com/transitive", effective_version: "v3.0.0", replaced: false },
  ]);
  assert.throws(() => selectedDependencies([modules[0], { Path: "example.com/direct", Version: "v1.0.0", Replace: { Path: "../local" } }]), /local replacement/);
  assert.throws(() => parseModules(`${stream.slice(0, -1)}`), /Invalid Go module JSON stream/);
  assert.throws(() => parseModules(" \n "), /Incomplete Go module JSON stream/);
});

test("follows per-package OSV page tokens without losing or misattributing findings", async () => {
  const { dependencies } = selectedDependencies([
    { Path: "example.com/main", Main: true },
    { Path: "example.com/first", Version: "v1.0.0" },
    { Path: "example.com/second", Version: "v2.0.0" },
    { Path: "example.com/clean", Version: "v3.0.0" },
  ]);
  const calls = [];
  const request = async (url, options) => {
    assert.equal(url, OSV_QUERY_BATCH);
    assert.equal(options.method, "POST");
    calls.push(JSON.parse(options.body).queries);
    const results = calls.length === 1 ? [{ vulns: [{ id: "GO-2026-1" }], next_page_token: "next" }, { vulns: [{ id: "GHSA-2" }] }, {}] : [{ vulns: [{ id: "GO-2026-1" }, { id: "GO-2026-3" }] }];
    return { ok: true, json: async () => ({ results }) };
  };

  const findings = await scan(dependencies, request);
  assert.deepEqual(
    findings.map(({ path, advisories }) => ({ path, advisories })),
    [
      { path: "example.com/first", advisories: ["GO-2026-1", "GO-2026-3"] },
      { path: "example.com/second", advisories: ["GHSA-2"] },
    ]
  );
  assert.equal(calls.length, 2);
  assert.deepEqual(calls[1], [
    {
      package: { ecosystem: "Go", name: "example.com/first" },
      version: "v1.0.0",
      page_token: "next",
    },
  ]);
});

test("fails closed on HTTP errors, incomplete results, and repeated pagination tokens", async () => {
  const { dependencies } = selectedDependencies([
    { Path: "example.com/main", Main: true },
    { Path: "example.com/a", Version: "v1.0.0" },
  ]);
  await assert.rejects(
    scan(dependencies, async () => ({ ok: false, status: 503 })),
    /HTTP 503/
  );
  await assert.rejects(
    scan(dependencies, async () => ({ ok: true, json: async () => ({ results: [] }) })),
    /incomplete result set/
  );
  await assert.rejects(
    scan(dependencies, async () => ({
      ok: true,
      json: async () => ({ results: [{ next_page_token: "same" }] }),
    })),
    /repeated page token/
  );
  await assert.rejects(
    scan(dependencies, async () => ({
      ok: true,
      json: async () => ({ results: [{ error: "unavailable" }] }),
    })),
    /invalid result/
  );
});

test("an empty go.mod needs no OSV request", async () => {
  const { dependencies } = selectedDependencies([{ Path: "example.com/main", Main: true }]);
  assert.deepEqual(await scan(dependencies, () => assert.fail("unexpected request")), []);
});
