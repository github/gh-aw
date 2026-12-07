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
        `let page = 1; while (true) { api(page); if (done) break; if (retry) { page++; continue; } page++; }`,
        `let page = 1; while (true) { api(page); if (done) break; if (x) page++; else page += 2; }`,
        `let page = 1; while (true) { api(page); if (done) break; page++; if (retry) continue; }`,
        `let page = 1; outer: while (true) { api(page); if (done) break; for (;;) { page++; continue outer; } }`,
        `let page = 1; while (true) { api(page); if (done) break; switch (x) { case 1: page++; break; default: page += 2; } }`,
        `let page = 1; while (true) { api(page); if (done) break; for (const x of xs) { if (x) continue; } page++; }`,
        ...["page = page * 2", "page *= 2", "page = page ** 2", "page **= 2", "page = page << 1", "page <<= 1", "page = page >> 1", "page >>= 1", "page &&= next"].map(
          advance => `let page = 1; while (true) { api(page); if (done) break; ${advance}; }`
        ),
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
        `var page = 1; while (true) { api({ page }); if (done) break; page++; }`,
        `var page = 1; while (true) { const result = api(page); if (!result.next) break; var page = result.next; }`,
        `var page = 1; while (true) { var page; if (done) break; }`,
        `var page = 1; while (true) { var { page } = result; if (done) break; }`,
        `var page = 1; while (true) { const result = api(page); if (!result.next) break; var { next: page } = result; }`,
        `var page = 1; while (true) { api(page); if (done) break; var [page] = [page + 1]; }`,
        `let page = Number(start); while (true) { api({ page }); if (done) break; page++; }`,
        `let page = parseInt(start, 10); while (true) { api({ page }); if (done) break; page++; }`,
        `let page = -1; while (true) { api({ page }); if (done) break; page++; }`,
        `let page = +1; while (true) { api({ page }); if (done) break; page++; }`,
        `let page = 1; for (;;) { api({ page }); if (done) break; page++; }`,
        `let page = 1; while (1) { api({ page }); if (done) break; page++; }`,
        `let page = 1; while (0) { api({ page }); if (done) break; }`,
        `let page = 1; while (false) { api({ page }); if (done) break; }`,
        `let page = 1; for (; condition;) { api({ page }); if (done) break; }`,
        `let page = start; while (true) { api({ page }); if (done) break; }`,
        `let page = getPage(); while (true) { api({ page }); if (done) break; }`,
        `let page = Number.parseInt(start); while (true) { api({ page }); if (done) break; }`,
        `let page = +start; while (true) { api({ page }); if (done) break; }`,
        `const page = 1; while (true) { api({ page }); if (done) break; }`,
        `let page = 1; while (true) { api({ page }); for (;;) { break; } }`,
        `let page = 1; while (true) { api({ page }); while (ok) { break; } }`,
        `let page = 1; while (true) { api({ page }); do { break; } while (ok); }`,
        `let page = 1; while (true) { api({ page }); for (const item of items) { break; } }`,
        `let page = 1; while (true) { api({ page }); for (const item in items) { break; } }`,
        `let page = 1; while (true) { api({ page }); switch (x) { case 1: break; } }`,
        `let page = 1; while (true) { api({ page }); inner: { break inner; } }`,
        `let page = 1; outer: while (true) { api({ page }); switch (x) { case 1: break outer; } page++; }`,
        `let page = 1; for (;;) { api({ page }); switch (x) { case 1: break; } }`,
        `outer: while (true) { let page = 1; while (true) { api(page); break outer; } }`,
        `outer: { while (condition) { let page = 1; while (true) { api(page); break outer; } } }`,
      ],
      invalid: [
        ...[
          `let page = 1; while (true) { api(page); if (done) break; if (retry) continue; page++; }`,
          `let page = 1; while (true) { api(page); if (done) break; if (short) page++; }`,
          `let page = 1; for (;;) { api(page); if (done) break; if (retry) continue; page++; }`,
          `let page = 1; outer: while (true) { api(page); if (done) break; for (;;) { continue outer; } page++; }`,
          `let page = 1; while (true) { api(page); if (done) break; switch (x) { case 1: page++; break; default: break; } }`,
          `let page = 1; while (true) { api(page); if (done) break; x && page++; }`,
          `let page = 1; while (true) { api(page); if (done) break; if (x) { page++; } else { continue; } }`,
          `let page = 1; while (true) { api(page); if (done) break; for (const x of xs) { page++; } }`,
          `let page = 1; while (true) { api(page); if (done) break; const increment = () => page++; if (retry) continue; work(); }`,
          `let page = 1; while (true) { api(page); if (done) break; try { if (retry) continue; } finally { page++; } }`,
          `let page = 1; while (true) { api(page); if (done) break; class X { static { page++; } } }`,
        ].map(code => ({
          code,
          errors: [{ messageId: "requirePageCounterIncrement" as const, data: { name: "page", line: 1 }, suggestions: 0 }],
        })),
        ...[
          `let page = 1; while (true) { api(page); if (done) break; if (retry) continue; work(); }`,
          `let page = 1; while (true) { api(page); if (done) break; page ||= 2; }`,
          `let page = 1; while (true) { api(page); if (done) break; page ??= 2; }`,
          `let page = 1; while (true) { api(page); if (done) break; page = page || next; }`,
          `let page = 1; while (true) { api(page); if (done) break; page = page ?? next; }`,
          `let page = 1; while (true) { api(page); if (done) break; page *= 0; }`,
          `let page = 1; while (true) { api(page); if (done) break; page = page * 0; }`,
          `let page = 1; while (true) { api(page); if (done) break; page %= 1; }`,
          `let page = 1; while (true) { api(page); if (done) break; page = page % 1; }`,
          `let page = 1; while (true) { api(page); if (done) break; page &= 0; }`,
          `let page = 1; while (true) { api(page); if (done) break; page = page & 0; }`,
        ].map(code => ({
          code,
          errors: [
            {
              messageId: "requirePageCounterIncrement" as const,
              data: { name: "page", line: 1 },
              suggestions: code.includes("continue") ? [] : [{ messageId: "incrementPageCounter" as const, data: { name: "page" }, output: code.replace(/ }$/, " page++; }") }],
            },
          ],
        })),
        ...[
          `var page = 1; while (true) { api({ page }); if (done) break; }`,
          `var page = 1; while (true) { api({ page }); if (done) break; var page = 1; }`,
          `var page = 1; while (true) { api({ page }); if (done) break; var page = page - 1; }`,
          `var page = -1; while (true) { api({ page }); if (done) break; var page = -1; }`,
          `var page = +1; while (true) { api({ page }); if (done) break; var page = +1; }`,
          `var page = 1; while (true) { api({ page }); if (done) break; var { next: page } = { next: -1 }; }`,
          `var page = 1; while (true) { api({ page }); if (done) break; var [page] = [+1]; }`,
          `let page = Number(start); while (true) { api({ page }); if (done) break; }`,
          `let page = parseInt(start, 10); while (true) { api({ page }); if (done) break; }`,
          `let page = +1; while (true) { api({ page }); if (done) break; }`,
          `let page = -1; while (true) { api({ page }); if (done) break; }`,
          `let page = 1; for (;;) { api({ page }); if (done) break; }`,
          `let page = 1; while (1) { api({ page }); if (done) break; }`,
          `let page = 1; while ("yes") { api({ page }); if (done) break; }`,
          `let page = 1; outer: while (true) { api({ page }); for (;;) { if (done) break outer; } if (done) stop(); }`,
          `let page = 1; outer: for (;;) { api({ page }); switch (x) { case 1: break outer; } if (done) stop(); }`,
          `outer: { let page = 1; while (true) { api({ page }); if (done) break outer; } }`,
          `let page = 1; while (true) { api({ page }); switch (x) { case 1: break; } if (done) break; }`,
        ].map(code => ({
          code,
          errors: [
            {
              messageId: "requirePageCounterIncrement" as const,
              data: { name: "page", line: 1 },
              suggestions: [{ messageId: "incrementPageCounter" as const, data: { name: "page" }, output: code.replace(/ }( }|)$/, " page++; }$1") }],
            },
          ],
        })),
        ...[
          `let page = 1; while (true) { api({ page }); if (done) break; }`,
          `let page = 1; while (true) { api({ page }); if (done) { break; } }`,
          `let page = 1; while (true) { api({ page }); if (done) break; page = 1; }`,
          `let page = 1; while (true) { api({ page }); if (done) break; page = -1; }`,
          `let page = 1; while (true) { api({ page }); if (done) break; page = +1; }`,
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
          code: `var page = 1; while (true) { var page; api(page); if (done) break; }`,
          errors: [
            {
              messageId: "requirePageCounterIncrement",
              data: { name: "page", line: 1 },
              column: 44,
              suggestions: [{ messageId: "incrementPageCounter", data: { name: "page" }, output: `var page = 1; while (true) { var page; api(page); if (done) break; page++; }` }],
            },
          ],
        },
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
