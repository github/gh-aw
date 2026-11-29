"use strict";

const { test } = require("node:test");
const assert = require("node:assert/strict");
const { sanitizeReason, client, probeGraphql, main } = require("./probe-commit-signing.cjs");

test("verification reasons are restricted to documented values", () => {
  for (const reason of [
    "expired_key",
    "not_signing_key",
    "gpgverify_error",
    "gpgverify_unavailable",
    "unsigned",
    "unknown_signature_type",
    "no_user",
    "unverified_email",
    "bad_email",
    "unknown_key",
    "malformed_signature",
    "invalid",
    "valid",
  ]) {
    assert.equal(sanitizeReason(reason), reason);
  }
  for (const reason of ["ghp_" + "a".repeat(36), "a".repeat(40), "other_reason", "secret\nvalue"]) {
    assert.equal(sanitizeReason(reason), "unrecognized");
  }
  assert.equal(sanitizeReason(undefined), "missing");
});

test("GraphQL uses the configured endpoint independently of REST", async t => {
  const urls = [];
  t.mock.method(globalThis, "fetch", async url => {
    urls.push(url);
    return { ok: true, status: 200, json: async () => ({ data: {} }) };
  });
  const api = client("test", "https://enterprise.example/api/v3", "https://enterprise.example/custom/graphql");
  await api.request("GET", "/repos/a/b");
  await api.graphql("query { viewer { login } }", {});
  assert.deepEqual(urls, ["https://enterprise.example/api/v3/repos/a/b", "https://enterprise.example/custom/graphql"]);
});

test("an uncertain branch creation still attempts cleanup", async t => {
  const calls = [];
  const api = {
    request: async (method, path, body) => {
      calls.push({ method, path, body });
      if (method === "POST") throw new Error("response lost");
    },
    graphql: async () => assert.fail("must not reach GraphQL"),
  };
  await assert.rejects(probeGraphql(api, "owner/repo", "head", "github_actions"), /response lost/);
  assert.equal(calls.length, 2);
  assert.match(calls[0].body.ref, /^refs\/heads\/signing-probe\/github_actions-[0-9a-f-]{36}$/);
  assert.equal(calls[1].method, "DELETE");
  assert.equal(calls[1].path, `/repos/owner/repo/git/refs/heads/${calls[0].body.ref.slice("refs/heads/".length)}`);
});

test("cleanup failure preserves the signing result and reports a sanitized failure", async t => {
  const oldExitCode = process.exitCode;
  t.after(() => {
    process.exitCode = oldExitCode;
  });
  const errors = [];
  t.mock.method(console, "error", message => errors.push(message));
  const api = {
    request: async method => {
      if (method === "DELETE") throw new Error("private response");
      if (method === "GET") return { verification: { verified: true, reason: "valid" } };
    },
    graphql: async () => ({ createCommitOnBranch: { commit: { oid: "head" } } }),
  };
  assert.deepEqual(await probeGraphql(api, "owner/repo", "head", "github_actions"), { verified: true, reason: "valid" });
  assert.equal(process.exitCode, 1);
  assert.deepEqual(errors, ["Temporary branch cleanup failed (request_failed:network); a remote ref may remain."]);
});

test("cleanup failure does not replace the original probe error", async t => {
  const oldExitCode = process.exitCode;
  t.after(() => {
    process.exitCode = oldExitCode;
  });
  t.mock.method(console, "error", () => {});
  const api = {
    request: async method => {
      if (method === "DELETE") throw new Error("private cleanup response");
    },
    graphql: async () => {
      throw new Error("original probe error");
    },
  };
  await assert.rejects(probeGraphql(api, "owner/repo", "head", "github_actions"), /original probe error/);
  assert.equal(process.exitCode, 1);
});

for (const [apiUrl, configuredGraphqlUrl, expectedGraphqlUrl] of [
  ["https://enterprise.example/api/v3", undefined, "https://enterprise.example/api/graphql"],
  ["https://enterprise.example/api/v3", "https://enterprise.example/custom/graphql", "https://enterprise.example/custom/graphql"],
  [undefined, undefined, "https://api.github.com/graphql"],
])
  test(`main uses ${expectedGraphqlUrl} and retains results after cleanup failure`, async t => {
    const oldEnv = { ...process.env };
    const oldExitCode = process.exitCode;
    t.after(() => {
      process.env = oldEnv;
      process.exitCode = oldExitCode;
    });
    for (const key of Object.keys(process.env)) if (key.startsWith("SIGNING_PROBE_TOKEN_")) delete process.env[key];
    process.env.SIGNING_PROBE_REPO = "owner/repo";
    process.env.SIGNING_PROBE_TOKEN_GITHUB_ACTIONS = "test";
    if (apiUrl) process.env.GITHUB_API_URL = apiUrl;
    else delete process.env.GITHUB_API_URL;
    if (configuredGraphqlUrl) process.env.GITHUB_GRAPHQL_URL = configuredGraphqlUrl;
    else delete process.env.GITHUB_GRAPHQL_URL;
    const urls = [];
    const results = [];
    const errors = [];
    t.mock.method(console, "log", line => results.push(JSON.parse(line)));
    t.mock.method(console, "error", line => errors.push(line));
    t.mock.method(globalThis, "fetch", async (url, options) => {
      urls.push(url);
      let data;
      if (url.endsWith("/repos/owner/repo")) data = { default_branch: "main" };
      else if (url.includes("/git/ref/heads/")) data = { object: { sha: "head" } };
      else if (url.endsWith("/git/commits/head")) data = { tree: { sha: "tree" }, verification: { verified: true, reason: "valid" } };
      else if (url.endsWith("/git/blobs")) data = { sha: "blob" };
      else if (url.endsWith("/git/trees")) data = { sha: "tree" };
      else if (url.endsWith("/git/commits")) data = { verification: { verified: false, reason: "ghp_" + "a".repeat(36) } };
      else if (url.endsWith("/git/refs") && options.method === "POST") data = {};
      else if (url === expectedGraphqlUrl) data = { data: { createCommitOnBranch: { commit: { oid: "head" } } } };
      else if (options.method === "DELETE") return { ok: false, status: 403 };
      else assert.fail(`unexpected URL ${url}`);
      return { ok: true, status: 200, json: async () => data };
    });
    await main();
    assert.ok(urls.includes(expectedGraphqlUrl));
    assert.deepEqual(
      results.map(({ api, verified, reason }) => ({ api, verified, reason })),
      [
        { api: "rest", verified: false, reason: "unrecognized" },
        { api: "graphql", verified: true, reason: "valid" },
      ]
    );
    assert.deepEqual(errors, ["Temporary branch cleanup failed (request_failed:403); a remote ref may remain."]);
    assert.equal(process.exitCode, 1);
  });
