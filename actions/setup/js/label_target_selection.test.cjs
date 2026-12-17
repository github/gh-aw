// @ts-check
import { describe, it, expect, beforeEach } from "vitest";
const { main: addLabelsMain } = require("./add_labels.cjs");
const { main: removeLabelsMain } = require("./remove_labels.cjs");
const { main: replaceLabelMain } = require("./replace_label.cjs");

const REPO_LABELS = ["bug", "done"];

/** Each handler's label payload and the mutation it performs for a single successful selection. */
const HANDLERS = {
  add_labels: {
    main: addLabelsMain,
    fields: { labels: ["bug"] },
    mutation: issueNumber => `add:${issueNumber}:bug`,
  },
  remove_labels: {
    main: removeLabelsMain,
    fields: { labels: ["bug"] },
    mutation: issueNumber => `remove:${issueNumber}:bug`,
  },
  replace_label: {
    main: replaceLabelMain,
    fields: { label_to_remove: "bug", label_to_add: "done" },
    mutation: issueNumber => `graphql:I_${issueNumber}`,
  },
};

/**
 * Rows shared by every label handler. `expect` describes the outcome:
 * - `{ number }` the handler selects that item and performs exactly one mutation
 * - `{ skipped: true }` or `{ deferred: true }` or `{ error }` the handler performs no mutation
 */
const SELECTION_CASES = [
  { name: "fixed number ignores message aliases", target: "15", message: { item_number: 99 }, expect: { number: 15 } },
  { name: "fixed number ignores pr_number alias", target: "15", message: { pr_number: 13 }, expect: { number: 15 } },
  { name: "fixed non-numeric target fails", target: "abc", message: {}, expect: { error: "Invalid issue/PR number" } },
  { name: "triggering issue ignores message aliases", target: "triggering", message: { item_number: 99 }, expect: { number: 9 } },
  {
    name: "triggering pull request uses the pull request number",
    target: "triggering",
    message: { item_number: 99 },
    event: { eventName: "pull_request", payload: { pull_request: { number: 17 } } },
    expect: { number: 17 },
  },
  { name: "triggering outside issue or pull request context is skipped", target: "triggering", message: {}, event: { eventName: "push", payload: {} }, expect: { skipped: true } },
  { name: "wildcard uses item_number", target: "*", message: { item_number: 11 }, expect: { number: 11 } },
  { name: "wildcard uses issue_number", target: "*", message: { issue_number: 12 }, expect: { number: 12 } },
  { name: "wildcard uses pr_number", target: "*", message: { pr_number: 13 }, expect: { number: 13 } },
  { name: "wildcard uses pull_number", target: "*", message: { pull_number: 14 }, expect: { number: 14 } },
  {
    name: "wildcard alias precedence prefers item_number over every other alias",
    target: "*",
    message: { pull_number: 14, pr_number: 13, issue_number: 12, item_number: 11 },
    expect: { number: 11 },
  },
  { name: "wildcard alias precedence prefers issue_number over pr_number", target: "*", message: { pull_number: 14, pr_number: 13, issue_number: 12 }, expect: { number: 12 } },
  { name: "wildcard alias precedence skips null aliases", target: "*", message: { item_number: null, pr_number: 13, pull_number: 14 }, expect: { number: 13 } },
  { name: "wildcard without an alias falls back to the triggering item", target: "*", message: {}, expect: { number: 9 } },
  {
    name: "wildcard resolves a temporary ID alias",
    target: "*",
    message: { pr_number: "aw_ready" },
    resolvedTemporaryIds: { aw_ready: { repo: "test-owner/test-repo", number: 21 } },
    expect: { number: 21 },
  },
  { name: "wildcard defers an unresolved temporary ID alias", target: "*", message: { issue_number: "aw_later" }, expect: { deferred: true } },
  { name: "wildcard rejects an invalid explicit alias", target: "*", message: { item_number: 0 }, expect: { error: "Invalid item number" } },
];

describe("label target selection across add_labels, remove_labels and replace_label", () => {
  let mockCore;
  let mockGithub;
  /** @type {string[]} */
  let targets;
  /** @type {string[]} */
  let mutations;

  beforeEach(() => {
    mockCore = {
      info: () => {},
      warning: () => {},
      error: () => {},
      debug: () => {},
    };
    targets = [];
    mutations = [];
    mockGithub = {
      graphql: async (/** @type {string} */ query, /** @type {any} */ variables) => {
        if (query.includes("repository(owner")) {
          return {
            repository: {
              labels: {
                nodes: REPO_LABELS.map(name => ({ id: `label-${name}`, name })),
                pageInfo: { hasNextPage: false, endCursor: null },
              },
            },
          };
        }
        const issueNumber = Number(String(variables.labelableId).replace(/^I_/, ""));
        targets.push(String(issueNumber));
        mutations.push(`graphql:${variables.labelableId}`);
        const result = { labelable: { labels: { nodes: [{ name: "done" }] } } };
        return {
          ...(query.includes("removeLabelsFromLabelable") ? { removeLabelsFromLabelable: result } : {}),
          ...(query.includes("addLabelsToLabelable") ? { addLabelsToLabelable: result } : {}),
        };
      },
      rest: {
        issues: {
          get: async (/** @type {{issue_number: number}} */ { issue_number }) => {
            targets.push(String(issue_number));
            return { data: { node_id: `I_${issue_number}`, title: "Test issue title", labels: [{ name: "bug" }] } };
          },
          addLabels: async (/** @type {{issue_number: number, labels: string[]}} */ { issue_number, labels }) => {
            targets.push(String(issue_number));
            mutations.push(`add:${issue_number}:${labels.join(",")}`);
            return { data: [] };
          },
          removeLabel: async (/** @type {{issue_number: number, name: string}} */ { issue_number, name }) => {
            targets.push(String(issue_number));
            mutations.push(`remove:${issue_number}:${name}`);
            return {};
          },
        },
      },
    };
    global.core = mockCore;
    global.github = mockGithub;
  });

  for (const [type, handler] of Object.entries(HANDLERS)) {
    describe(type, () => {
      for (const testCase of SELECTION_CASES) {
        it(testCase.name, async () => {
          const context = {
            eventName: testCase.event?.eventName ?? "issues",
            repo: { owner: "test-owner", repo: "test-repo" },
            payload: testCase.event ? testCase.event.payload : { issue: { number: 9 } },
          };
          global.context = /** @type {any} */ context;
          const processor = await handler.main({ target: testCase.target });
          const result = await processor({ ...handler.fields, ...testCase.message }, testCase.resolvedTemporaryIds ?? {});

          if ("number" in testCase.expect) {
            const number = /** @type {number} */ testCase.expect.number;
            expect(result).toMatchObject({ success: true, number });
            expect([...new Set(targets)]).toEqual([String(number)]);
            expect(mutations).toEqual([handler.mutation(number)]);
          } else {
            expect(targets).toEqual([]);
            expect(mutations).toEqual([]);
            if (testCase.expect.skipped) {
              expect(result).toMatchObject({ success: false, skipped: true });
            } else if (testCase.expect.deferred) {
              expect(result).toMatchObject({ success: false, deferred: true });
            } else {
              expect(result).toMatchObject({ success: false, error: expect.stringContaining(testCase.expect.error) });
            }
          }
        });
      }
    });
  }
});
