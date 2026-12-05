// @ts-check
"use strict";

const fs = require("node:fs");
const path = require("node:path");
const { parseStrictJSON } = require("./work_queue_codec.cjs");

const MAX_PROPOSAL_BYTES = 8 * 1024 * 1024;
const FIELDS = new Set(["type", "title", "body", "branch", "repo", "head_repo", "base", "base_branch", "base_commit", "temporary_id", "output_id", "draft"]);

function check(condition) {
  if (!condition) throw new Error("Unsupported tested candidate proposal");
}

function validBranch(branch) {
  return typeof branch === "string" && /^[a-zA-Z0-9_][a-zA-Z0-9._/-]{0,127}$/.test(branch) && !/\s|\.\.|\/\.|\/\/|\.lock(?:\/|$)|[./]$/.test(branch) && branch !== "HEAD" && !branch.startsWith("refs/");
}

function validateTestProposal(item, env) {
  const { GITHUB_REPOSITORY: repository, GITHUB_REF: ref, GITHUB_SHA: base } = env;
  check(typeof repository === "string" && /^[a-zA-Z0-9_.-]+\/[a-zA-Z0-9_.-]+$/.test(repository) && !/\s/.test(repository));
  check(typeof base === "string" && base.length === 40 && /^[0-9a-f]{40}$/.test(base));
  check(typeof ref === "string" && ref.startsWith("refs/heads/"));
  const baseBranch = ref.slice("refs/heads/".length);
  check(validBranch(baseBranch) && (!env.GITHUB_REF_TYPE || env.GITHUB_REF_TYPE === "branch") && (!env.GITHUB_REF_NAME || env.GITHUB_REF_NAME === baseBranch));
  check(!env.GITHUB_BASE_REF && !env.GITHUB_HEAD_REF && ["push", "workflow_dispatch"].includes(env.GITHUB_EVENT_NAME));
  check(item && typeof item === "object" && Object.keys(item).every(key => FIELDS.has(key)));
  check(!Object.hasOwn(item, "type") || item.type === "create_pull_request");
  check(validBranch(item.branch) && item.branch !== baseBranch);
  for (const field of ["repo", "head_repo"]) check(!Object.hasOwn(item, field) || item[field] === repository);
  for (const field of ["base", "base_branch"]) check(!Object.hasOwn(item, field) || item[field] === baseBranch);
  check(!Object.hasOwn(item, "base_commit") || item.base_commit === base);
  return { repository, base, branch: item.branch };
}

function readTestProposal(env, file = path.join(env.GH_AW_TEST_ARTIFACT_DIR, "agent_output.json")) {
  const fd = fs.openSync(file, fs.constants.O_RDONLY | fs.constants.O_NOFOLLOW | fs.constants.O_NONBLOCK);
  try {
    const stat = fs.fstatSync(fd);
    check(stat.isFile() && stat.size > 0 && stat.size <= MAX_PROPOSAL_BYTES);
    const data = Buffer.alloc(stat.size);
    check(fs.readSync(fd, data) === data.length);
    const { items, errors } = parseStrictJSON(new TextDecoder("utf-8", { fatal: true }).decode(data), { maxBytes: MAX_PROPOSAL_BYTES });
    // The collector may have discarded an excess proposal before writing items.
    check(errors === undefined || (Array.isArray(errors) && errors.length === 0));
    check(Array.isArray(items));
    // The collector emits canonical `type` records. Do not count a malformed
    // or alternate-spelling PR as some unrelated safe output.
    check(items.every(item => typeof item?.type === "string" && item.type !== "create-pull-request" && ![item.tool, item.name].some(value => value === "create_pull_request" || value === "create-pull-request")));
    const proposals = items.filter(item => item?.type === "create_pull_request");
    check(proposals.length === 1);
    return validateTestProposal(proposals[0], env);
  } finally {
    fs.closeSync(fd);
  }
}

module.exports = { readTestProposal, validateTestProposal };
