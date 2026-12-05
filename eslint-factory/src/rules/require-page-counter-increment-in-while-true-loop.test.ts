import { RuleTester } from "eslint";
import * as tsParser from "@typescript-eslint/parser";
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
        `let page = 1; while (true) { class Result { page = 1; pageMethod() {} } if (done) break; }`,
        `let page = 1; function reset() { page = 2; } reset(); while (true) { api({ page }); if (done) break; }`,
        `function reset() { page = 2; } let page = 1; reset(); while (true) { api({ page }); if (done) break; }`,
        `let page = 1; (() => { page = 2; })(); while (true) { api({ page }); if (done) break; }`,
        `let state = 0; while (true) { if (state === 0) state = 1; if (state === 1) break; }`,
        Array.from({ length: 200 }, (_, i) => `let page${i} = 1; while (true) { api(page${i}); if (done) break; page${i}++; }`).join("\n"),
        { code: `let page = 1; while (true) { class Result { page: number = 1; pageMethod(): void {} } if (done) break; }`, languageOptions: { parser: tsParser } },
      ],
      invalid: [
        ...[
          `let page = 1; function reset() { page = 2; } while (true) { api({ page }); if (done) break; }`,
          `let page = 1; while (true) { class Result { [page] = 1; } if (done) break; }`,
          `let page = 1; while (true) { api(page); if (done) break; const increment = () => { page++; }; }`,
        ].map(code => ({
          code,
          errors: [{ messageId: "requirePageCounterIncrement" as const, data: { name: "page", line: 1 }, suggestions: 1 }],
        })),
        ...[
          `let page = 1; while (true) { api({ page }); if (done) break; }`,
          `let page = 1; while (true) { api({ page }); if (done) { break; } }`,
          `let page = 1; while (true) { api({ page }); if (done) break; page = 1; }`,
          `let page = 1; while (true) { api({ page }); if (done) break; page -= 1; }`,
          `let page = 1; while (true) { api({ page }); if (done) break; page += 0; }`,
          `let page = 1; while (true) { api({ page }); if (done) break; page += -1; }`,
          `let page = 1; while (true) { api({ page }); if (done) break; page--; }`,
          `let page = 1; while (true) { api({ page }); if (done) break; page = page - 1; }`,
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
          code: `async function f() { let page = 1; while (true) { const { data } = await api({ page }); if (data.length === 0) return out; } }`,
          errors: [{ messageId: "requirePageCounterIncrement", data: { name: "page", line: 1 }, suggestions: 1 }],
        },
        {
          code: `let page = 1; while (true) { const { data } = api({ page }); if (data.length === 0) throw new Error("done"); }`,
          errors: [{ messageId: "requirePageCounterIncrement", data: { name: "page", line: 1 }, suggestions: 1 }],
        },
        {
          code: `let page = 1; core.info("start"); if (verbose) log(); while (true) { api({ page }); if (done) break; }`,
          errors: [{ messageId: "requirePageCounterIncrement", data: { name: "page", line: 1 }, suggestions: 1 }],
        },
        {
          code: `var page = 1; while (true) { api({ page }); if (done) break; }`,
          errors: [{ messageId: "requirePageCounterIncrement", data: { name: "page", line: 1 }, suggestions: 1 }],
        },
        {
          code: `let page = 1, other = foo(); while (true) { api({ page, other }); if (done) break; }`,
          errors: [{ messageId: "requirePageCounterIncrement", data: { name: "page", line: 1 }, suggestions: 1 }],
        },
        {
          code: `let page = 1; outer: while (true) { api({ page }); for (const item of items) { if (item) break outer; } }`,
          errors: [{ messageId: "requirePageCounterIncrement", data: { name: "page", line: 1 }, suggestions: 0 }],
        },
        {
          code: `let page = 1; while (true) { api({ page }); for (const item of items) { if (item) break; } if (done) break; }`,
          errors: [{ messageId: "requirePageCounterIncrement", data: { name: "page", line: 1 }, suggestions: 1 }],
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
