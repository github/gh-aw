"use strict";

// Compares whether GitHub verifies commits created through the REST Git API and
// GraphQL createCommitOnBranch for each supported publishing credential class.
//
// Run only against an authorized, disposable test repository:
//   SIGNING_PROBE_REPO=owner/repo \
//   SIGNING_PROBE_TOKEN_GITHUB_APP_INSTALLATION=... \
//   SIGNING_PROBE_TOKEN_GITHUB_ACTIONS=... \
//   SIGNING_PROBE_TOKEN_FINE_GRAINED_PAT=... \
//   SIGNING_PROBE_TOKEN_CLASSIC_PAT=... \
//   node scripts/probe-commit-signing.cjs
//
// Output is one JSON line per credential class and API containing only
// credential_class, api, verified and a sanitized reason. Tokens, SHAs, author
// identities and raw API errors are never printed.

const { randomUUID } = require("node:crypto");

const CREDENTIAL_CLASSES = ["github_app_installation", "github_actions", "fine_grained_pat", "classic_pat"];
const VERIFICATION_REASONS = new Set([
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
]);

function sanitizeReason(reason) {
  if (typeof reason !== "string") return "missing";
  return VERIFICATION_REASONS.has(reason) ? reason : "unrecognized";
}

class RequestFailed extends Error {
  constructor(status) {
    super(`request_failed:${Number.isInteger(status) ? status : "network"}`);
  }
}

function client(token, apiUrl, graphqlUrl) {
  const headers = { Authorization: "Bearer " + token, Accept: "application/vnd.github+json", "X-GitHub-Api-Version": "2022-11-28" };
  async function requestUrl(method, url, body) {
    let res;
    try {
      res = await fetch(url, { method, headers, body: body === undefined ? undefined : JSON.stringify(body) });
    } catch {
      throw new RequestFailed(undefined);
    }
    if (!res.ok) throw new RequestFailed(res.status);
    return res.status === 204 ? undefined : res.json();
  }
  async function request(method, path, body) {
    return requestUrl(method, `${apiUrl}${path}`, body);
  }
  async function graphql(query, variables) {
    const data = await requestUrl("POST", graphqlUrl, { query, variables });
    if (data.errors) throw new RequestFailed(200);
    return data.data;
  }
  return { request, graphql };
}

async function probeRest(api, repo, head, label) {
  const parent = await api.request("GET", `/repos/${repo}/git/commits/${head}`);
  const blob = await api.request("POST", `/repos/${repo}/git/blobs`, { content: `${label} rest\n`, encoding: "utf-8" });
  const tree = await api.request("POST", `/repos/${repo}/git/trees`, { base_tree: parent.tree.sha, tree: [{ path: `signing-probe/${label}.txt`, mode: "100644", type: "blob", sha: blob.sha }] });
  // The commit is never referenced by a ref, so it is not published.
  const commit = await api.request("POST", `/repos/${repo}/git/commits`, { message: `signing probe (${label}, rest)`, tree: tree.sha, parents: [head] });
  return commit.verification;
}

async function probeGraphql(api, repo, head, label) {
  const branch = `signing-probe/${label}-${randomUUID()}`;
  try {
    await api.request("POST", `/repos/${repo}/git/refs`, { ref: `refs/heads/${branch}`, sha: head });
    const data = await api.graphql("mutation($input: CreateCommitOnBranchInput!) { createCommitOnBranch(input: $input) { commit { oid } } }", {
      input: {
        branch: { repositoryNameWithOwner: repo, branchName: branch },
        message: { headline: `signing probe (${label}, graphql)` },
        fileChanges: { additions: [{ path: `signing-probe/${label}.txt`, contents: Buffer.from(`${label} graphql\n`).toString("base64") }] },
        expectedHeadOid: head,
      },
    });
    const commit = await api.request("GET", `/repos/${repo}/git/commits/${data.createCommitOnBranch.commit.oid}`);
    return commit.verification;
  } finally {
    await api.request("DELETE", `/repos/${repo}/git/refs/heads/${branch}`).catch(err => {
      const reason = err instanceof RequestFailed ? err.message : "request_failed:network";
      console.error(`Temporary branch cleanup failed (${reason}); a remote ref may remain.`);
      process.exitCode = 1;
    });
  }
}

async function main() {
  const repo = process.env.SIGNING_PROBE_REPO || "";
  if (!/^[A-Za-z0-9_.-]+\/[A-Za-z0-9_.-]+$/.test(repo)) {
    console.error("SIGNING_PROBE_REPO must be owner/repo for an authorized test repository");
    process.exitCode = 2;
    return;
  }
  const apiUrl = (process.env.GITHUB_API_URL || "https://api.github.com").replace(/\/+$/, "");
  const graphqlUrl = process.env.GITHUB_GRAPHQL_URL || (apiUrl === "https://api.github.com" ? "https://api.github.com/graphql" : new URL("/api/graphql", apiUrl).href);
  let probed = 0;
  for (const credentialClass of CREDENTIAL_CLASSES) {
    const token = process.env[`SIGNING_PROBE_TOKEN_${credentialClass.toUpperCase()}`];
    if (!token) continue;
    probed++;
    const api = client(token, apiUrl, graphqlUrl);
    for (const [name, probe] of [
      ["rest", probeRest],
      ["graphql", probeGraphql],
    ]) {
      let verified = null;
      let reason;
      try {
        const info = await api.request("GET", `/repos/${repo}`);
        const ref = await api.request("GET", `/repos/${repo}/git/ref/heads/${encodeURIComponent(info.default_branch)}`);
        const verification = await probe(api, repo, ref.object.sha, credentialClass);
        verified = verification?.verified === true;
        reason = sanitizeReason(verification?.reason);
      } catch (err) {
        reason = err instanceof RequestFailed ? err.message : "probe_error";
      }
      console.log(JSON.stringify({ credential_class: credentialClass, api: name, verified, reason }));
    }
  }
  if (probed === 0) {
    console.error(`No credentials provided; set any of ${CREDENTIAL_CLASSES.map(c => `SIGNING_PROBE_TOKEN_${c.toUpperCase()}`).join(", ")}`);
    process.exitCode = 2;
  }
}

if (require.main === module) main();

module.exports = { sanitizeReason, CREDENTIAL_CLASSES, client, probeGraphql, main };
