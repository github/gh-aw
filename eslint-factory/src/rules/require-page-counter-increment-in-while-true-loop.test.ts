import { RuleTester } from "eslint";
import { describe, expect, it } from "vitest";
import { requirePageCounterIncrementInWhileTrueLoopRule } from "./require-page-counter-increment-in-while-true-loop";

const ruleTester = new RuleTester({
  languageOptions: {
    ecmaVersion: 2022,
    sourceType: "commonjs",
  },
});

describe("require-page-counter-increment-in-while-true-loop", () => {
  it("uses the correct docs URL", () => {
    expect(requirePageCounterIncrementInWhileTrueLoopRule.meta.docs.url).toBe("https://github.com/github/gh-aw/tree/main/eslint-factory#require-page-counter-increment-in-while-true-loop");
  });

  it("requires used page counters in terminating while true loops to advance", () => {
    ruleTester.run("require-page-counter-increment-in-while-true-loop", requirePageCounterIncrementInWhileTrueLoopRule, {
      valid: [
        `let page = 1; while (true) { api({ page }); if (done) break; page++; }`,
        `let page = 1; while (true) { api({ page }); if (done) break; page += 1; }`,
        `let page = 1; while (true) { api({ page }); if (done) break; page = page + 1; }`,
        `let page = 1; while (true) { api({ page }); }`,
        `let page = 1; while (true) { api({ currentPage: 1 }); break; }`,
        `let page = 1; while (true) { const page = 1; api({ page: 1 }); break; }`,
        `let page = 1; const perPage = 100; while (true) { api({ page, perPage }); if (done) break; page++; }`,
        `const perPage = 100; let page = 1; while (true) { api({ page, perPage }); if (done) break; page++; }`,
        `let page = 1; while (true) { api({ page }); for (const item of items) { if (item) break; } page++; }`,
        `let page = 1; while (true) { api({ page }); switch (kind) { case 1: break; } page++; }`,
        `let page = 1; while (true) { api({ page }); for (const item of items) { if (item) break; } }`,
        `let page = 1; while (true) { api({ page }); switch (kind) { case 1: break; } }`,
        `let page = 1; while (true) { api({ page }); inner: for (;;) { break inner; } }`,
        `let page = 1; while (true) { api({ page }); items.forEach(() => { return; }); }`,
        `let page = 1; while (true) { api({ page }); try { throw new Error("x"); } catch {} }`,
        `async function f() { let page = 1; while (true) { const { data } = await api({ page }); if (data.length === 0) return out; page++; } }`,
        `let page = 1; page = 2; while (true) { api({ page }); if (done) break; }`,
        `const page = 1; while (true) { api({ page }); if (done) break; }`,
        `let page = 1; function f() { while (true) { api({ page }); if (done) break; } }`,
      ],
      invalid: [
        {
          code: `let page = 1; while (true) { api({ page }); if (done) break; }`,
          errors: [{ messageId: "requirePageCounterIncrement", data: { name: "page" } }],
        },
        {
          code: `let page = 1; while (true) { api({ page }); if (done) { break; } }`,
          errors: [{ messageId: "requirePageCounterIncrement", data: { name: "page" } }],
        },
        {
          code: `let page = 1; while (true) { api({ page }); if (done) break; page = 1; }`,
          errors: [{ messageId: "requirePageCounterIncrement", data: { name: "page" } }],
        },
        {
          code: `let page = 1; while (true) { api({ page }); if (done) break; page -= 1; }`,
          errors: [{ messageId: "requirePageCounterIncrement", data: { name: "page" } }],
        },
        {
          code: `let page = 1; while (true) { api({ page }); if (done) break; page += 0; }`,
          errors: [{ messageId: "requirePageCounterIncrement", data: { name: "page" } }],
        },
        {
          code: `let page = 1; while (true) { api({ page }); if (done) break; page += -1; }`,
          errors: [{ messageId: "requirePageCounterIncrement", data: { name: "page" } }],
        },
        {
          code: `let page = 1; while (true) { api({ page }); if (done) break; page--; }`,
          errors: [{ messageId: "requirePageCounterIncrement", data: { name: "page" } }],
        },
        {
          code: `let page = 1; while (true) { api({ page }); if (done) break; page = page - 1; }`,
          errors: [{ messageId: "requirePageCounterIncrement", data: { name: "page" } }],
        },
        {
          code: `let page = 1; const perPage = 100; while (true) { api({ page, perPage }); if (done) break; }`,
          errors: [{ messageId: "requirePageCounterIncrement", data: { name: "page" } }],
        },
        {
          code: `async function f() { let page = 1; while (true) { const { data } = await api({ page }); if (data.length === 0) return out; } }`,
          errors: [{ messageId: "requirePageCounterIncrement", data: { name: "page" } }],
        },
        {
          code: `let page = 1; while (true) { const { data } = api({ page }); if (data.length === 0) throw new Error("done"); }`,
          errors: [{ messageId: "requirePageCounterIncrement", data: { name: "page" } }],
        },
        {
          code: `let page = 1; core.info("start"); if (verbose) log(); while (true) { api({ page }); if (done) break; }`,
          errors: [{ messageId: "requirePageCounterIncrement", data: { name: "page" } }],
        },
        {
          code: `var page = 1; while (true) { api({ page }); if (done) break; }`,
          errors: [{ messageId: "requirePageCounterIncrement", data: { name: "page" } }],
        },
        {
          code: `let page = 1, other = foo(); while (true) { api({ page, other }); if (done) break; }`,
          errors: [{ messageId: "requirePageCounterIncrement", data: { name: "page" } }],
        },
        {
          code: `let page = 1; outer: while (true) { api({ page }); for (const item of items) { if (item) break outer; } }`,
          errors: [{ messageId: "requirePageCounterIncrement", data: { name: "page" } }],
        },
        {
          code: `let page = 1; while (true) { api({ page }); for (const item of items) { if (item) break; } if (done) break; }`,
          errors: [{ messageId: "requirePageCounterIncrement", data: { name: "page" } }],
        },
      ],
    });
  });
});
