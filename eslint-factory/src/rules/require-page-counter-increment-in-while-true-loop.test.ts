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
        `let page = 1; while (true) { const res = api({ page }); if (!res.more) break; ({ nextPage: page } = res); }`,
        `let page = 1; while (true) { const res = api({ page }); if (!res.more) break; ({ meta: { next: page = 1 } } = res); }`,
        `let page = 1; while (true) { api({ page }); if (done) break; [page] = [page + 1]; }`,
        `let page = 1; while (true) { api({ page }); if (done) break; ({ other: unused, next: page } = { other: 1, next: page + 1 }); }`,
        `let page = 1; while (true) { api({ page }); if (done) break; ({ meta: { next: page } } = { meta: { next: page + 1 } }); }`,
        `let page = 1; while (true) { api({ page }); if (done) break; [page = page + 1] = []; }`,
        `let page = 1; while (true) { api({ page }); if (done) break; [, ...page] = res; }`,
        `let page = 1; while (true) { api({ page }); if (done) break; ++page; }`,
        `let page = 1; const step = 2; while (true) { api({ page }); if (done) break; page += step; }`,
      ],
      invalid: [
        ...[
          `let page = 1; while (true) { api({ page }); if (done) break; }`,
          `let page = 1; while (true) { api({ page }); if (done) { break; } }`,
          `let page = 1; while (true) { api({ page }); if (done) break; page = 1; }`,
          `let page = 1; while (true) { api({ page }); if (done) break; page -= 1; }`,
          `let page = 1; while (true) { api({ page }); if (done) break; page += 0; }`,
          `let page = 1; while (true) { api({ page }); if (done) break; page += -1; }`,
          `let page = 1; while (true) { api({ page }); if (done) break; page--; }`,
          `let page = 1; while (true) { api({ page }); if (done) break; page = page - 1; }`,
          `let page = 1; while (true) { api({ page }); if (done) break; [page] = [1]; }`,
          `let page = 1; while (true) { api({ page }); if (done) break; ({ page } = { page: 1 }); }`,
          `let page = 1; while (true) { api({ page }); if (done) break; ({ next: page, other: unused } = { next: 1, other: page + 1 }); }`,
          `let page = 1; while (true) { api({ page }); if (done) break; ({ meta: { next: page } } = { meta: { next: 1 } }); }`,
          `let page = 1; while (true) { api({ page }); if (done) break; [page] = [page]; }`,
          `let page = 1; while (true) { api({ page }); if (done) break; [page] = [page - 1]; }`,
          `let page = 1; while (true) { api({ page }); if (done) break; [page = 1] = []; }`,
          `let page = 1; while (true) { api({ page }); if (done) break; ({ page: other } = res); }`,
          `let page = 1; while (true) { api({ page }); if (done) break; const f = () => { [page] = [page + 1]; }; }`,
        ].map(code => ({
          code,
          errors: [
            {
              messageId: "requirePageCounterIncrement" as const,
              data: { name: "page", line: 1 },
              line: 1,
              column: 36,
              suggestions: [{ messageId: "incrementPageCounter" as const, data: { name: "page" }, output: code.replace(/ }$/, " page++; }") }],
            },
          ],
        })),
        ...[
          `let page = 1; while (true) { api({ page }); if (done) break; for (page of []) {} }`,
          `let page = 1; while (true) { api({ page }); if (done) break; for (page of pages) {} }`,
          `let page = 1; while (true) { api({ page }); if (done) break; for (page in {}) {} }`,
          `let page = 1; while (true) { api({ page }); if (done) break; for (page in pages) {} }`,
          `let page = 1; while (true) { api({ page }); if (done) break; for (const page of pages) {} }`,
        ].map(code => ({
          code,
          errors: [{ messageId: "requirePageCounterIncrement" as const, data: { name: "page", line: 1 }, suggestions: [] }],
        })),
        {
          code: `let page = 1; const perPage = 100; while (true) { api({ page, perPage }); if (done) break; }`,
          errors: [
            {
              messageId: "requirePageCounterIncrement",
              data: { name: "page", line: 1 },
              line: 1,
              column: 57,
              suggestions: [
                {
                  messageId: "incrementPageCounter",
                  data: { name: "page" },
                  output: `let page = 1; const perPage = 100; while (true) { api({ page, perPage }); if (done) break; page++; }`,
                },
              ],
            },
          ],
        },
        {
          code: `\nlet cursor = 1;\nwhile (true) {\n  api({ cursor });\n  if (done) break; // stop when done\n}`,
          errors: [
            {
              messageId: "requirePageCounterIncrement",
              data: { name: "cursor", line: 2 },
              line: 4,
              column: 9,
              suggestions: [
                {
                  messageId: "incrementPageCounter",
                  data: { name: "cursor" },
                  output: `\nlet cursor = 1;\nwhile (true) {\n  api({ cursor });\n  if (done) break; // stop when done\n  cursor++;\n}`,
                },
              ],
            },
          ],
        },
        {
          code: `let page = 1; while (true) { api(page); if (done) break }`,
          errors: [
            {
              messageId: "requirePageCounterIncrement",
              data: { name: "page", line: 1 },
              line: 1,
              column: 34,
              suggestions: [
                {
                  messageId: "incrementPageCounter",
                  data: { name: "page" },
                  output: `let page = 1; while (true) { api(page); if (done) break; page++; }`,
                },
              ],
            },
          ],
        },
        ...[
          `let page = 1; while (true) { api(page); break; }`,
          `let page = 1; while (true) { api(page); if (done) break; continue; }`,
          `function f() { let page = 1; while (true) { api(page); if (done) break; return; } }`,
          `let page = 1; while (true) { api(page); if (done) break; throw error; }`,
          `let page = 1; while (true) { api(page); if (done) break; else throw error; }`,
          `let page = 1; while (true) { api(page); { break; } }`,
          `let page = 1; while (true) { api(page); { break; unreachable(); } }`,
        ].map(code => ({
          code,
          errors: [
            {
              messageId: "requirePageCounterIncrement" as const,
              data: { name: "page", line: 1 },
              line: 1,
              column: code.indexOf("page", code.indexOf("while")) + 1,
              suggestions: 0,
            },
          ],
        })),
      ],
    });
  });
});
