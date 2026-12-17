// @ts-check
import { describe, expect, it, vi } from "vitest";
import { createRequire } from "node:module";

const require = createRequire(import.meta.url);
const { withClaimExecution } = require("./work_queue_claim_scope.cjs");
const { claimGraphqlRequestState, wrapClaimEffectClient } = require("./work_queue_effect_client.cjs");

const assignment = {
  dispatch_id: "d",
  claims: [{ handle: "h1", claim_id: "c1", work_id: "w1", work: {}, result_refs: [] }],
};
const query = "mutation($input: CreateCommitOnBranchInput!) { createCommitOnBranch(input: $input) { commit { oid } } }";
const variables = {
  input: {
    branch: { repositoryNameWithOwner: "owner/repo", branchName: "feature" },
    expectedHeadOid: "a".repeat(40),
    fileChanges: { additions: [{ path: "README.md", contents: "Y29udGVudA==" }], deletions: [] },
    message: { headline: "Publish change" },
  },
};

function client(graphql) {
  return {
    graphql,
    rest: {
      repos: {
        get: vi.fn(async () => ({ data: { id: 7, full_name: "owner/repo" } })),
      },
    },
  };
}

describe("Claim GraphQL mutation dispatch classification", () => {
  it("does not record a mutation rejected before dispatch", async () => {
    const graphql = vi.fn();
    const authorize = vi.fn(async request => ({ claim_handle: request.claim_handle, authorized: false, state: "unbound" }));
    const effects = [];

    let request;
    await withClaimExecution({ assignment, claim_handle: "h1", authorize, effects }, async () => {
      const wrapped = wrapClaimEffectClient(client(graphql), { claim_handle: "h1", authorize });
      request = wrapped.graphql(query, variables);
      await expect(request).rejects.toThrow(/not open/);
    });

    expect(graphql).not.toHaveBeenCalled();
    expect(effects).toEqual([]);
    expect(claimGraphqlRequestState(request)).toEqual({ dispatch_state: "pre_dispatch" });
  });

  it("binds dispatch classification to each exact concurrent mutation request", async () => {
    const graphql = vi.fn(async (_query, { input }) => {
      throw new Error(input.expectedHeadOid);
    });
    const authorize = vi.fn(async request => ({ claim_handle: request.claim_handle, authorized: true }));
    const effects = [];

    let requests = [];
    await withClaimExecution({ assignment, claim_handle: "h1", authorize, effects }, async () => {
      const wrapped = wrapClaimEffectClient(client(graphql), { claim_handle: "h1", authorize });
      requests = [wrapped.graphql(query, variables), wrapped.graphql(query, { input: { ...variables.input, expectedHeadOid: "b".repeat(40) } })];
      await expect(Promise.allSettled(requests)).resolves.toHaveLength(2);
    });

    expect(effects).toHaveLength(2);
    expect(effects).toContainEqual(
      expect.objectContaining({
        kind: "graphql",
        operation: "createCommitOnBranch",
        branch_name: "feature",
        expected_head_oid: "a".repeat(40),
        outcome: "unknown",
      })
    );
    const first = claimGraphqlRequestState(requests[0]);
    const second = claimGraphqlRequestState(requests[1]);
    expect(first).toMatchObject({ dispatch_state: "dispatched" });
    expect(second).not.toBe(first);
    expect(second).toMatchObject({ dispatch_state: "dispatched" });
  });

  it("tracks dispatch even without a Claim effects inventory", async () => {
    const graphql = vi.fn().mockRejectedValue(new Error("connection reset"));
    const authorize = vi.fn(async request => ({ claim_handle: request.claim_handle, authorized: true }));
    let request;

    await withClaimExecution({ assignment, claim_handle: "h1", authorize }, async () => {
      request = wrapClaimEffectClient(client(graphql), { claim_handle: "h1", authorize }).graphql(query, variables);
      await expect(request).rejects.toThrow("connection reset");
    });

    expect(graphql).toHaveBeenCalledOnce();
    expect(claimGraphqlRequestState(request)).toEqual({ dispatch_state: "dispatched" });
  });
});
