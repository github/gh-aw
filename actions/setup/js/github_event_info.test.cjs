import { describe, expect, it } from "vitest";

const { projectGithubEvent, sanitizeGithubEventInfo } = require("./github_event_info.cjs");

describe("github_event_info.cjs", () => {
  it("preserves bounded URL strings and remains stable when sanitized again", () => {
    const url = `https://example.com/${"é".repeat(60)}`;
    const projected = projectGithubEvent("issues", { issue: { number: 1, html_url: url } });

    expect(projected.issue.url).toBe(url);
    expect(sanitizeGithubEventInfo(projected)).toEqual(projected);
  });

  it("preserves connector URL identities without adding a trailing slash", () => {
    const projected = projectGithubEvent(
      "repository_dispatch",
      {},
      {
        webhook: {
          event: "issue",
          deliveries: [],
        },
        items: [{ source: "https://api.linear.app" }],
      }
    );

    expect(projected.webhook.items[0].source).toBe("https://api.linear.app");
  });

  it("rejects controls without trimming valid delivery IDs before deduplication", () => {
    const projected = projectGithubEvent(
      "repository_dispatch",
      {},
      {
        webhook: {
          event: "issue",
          deliveries: [{ delivery_id: "octocat\n" }, { delivery_id: "octocat" }, { delivery_id: " a" }, { delivery_id: "a" }],
        },
      }
    );

    expect(projected.webhook.deliveryIds).toEqual(["octocat", " a", "a"]);
  });

  it("canonicalizes dispatch keys on re-sanitization", () => {
    const projected = sanitizeGithubEventInfo({ dispatch: { inputs: ["z", "aw_context", "a"] } });

    expect(projected.dispatch.inputs).toEqual(["a", "z"]);
    expect(sanitizeGithubEventInfo(projected)).toEqual(projected);
  });
});
