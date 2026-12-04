import { RuleTester } from "eslint";
import * as tsParser from "@typescript-eslint/parser";
import { describe, expect, it } from "vitest";
import { noMapParseIntCallbackRule } from "./no-map-parseint-callback";

const ruleTester = new RuleTester({ languageOptions: { ecmaVersion: 2022, sourceType: "commonjs" } });

describe("no-map-parseint-callback", () => {
  it("uses the correct docs URL", () => {
    expect(noMapParseIntCallbackRule.meta.docs.url).toBe("https://github.com/github/gh-aw/tree/main/eslint-factory#no-map-parseint-callback");
  });

  it("provides suggestions", () => {
    expect(noMapParseIntCallbackRule.meta.hasSuggestions).toBe(true);
  });

  it("accepts no options", () => {
    expect(noMapParseIntCallbackRule.meta.schema).toEqual([]);
  });

  it("validates map(parseInt) usage", () => {
    ruleTester.run("no-map-parseint-callback", noMapParseIntCallbackRule, {
      valid: [
        `parts.map(Number);`,
        `parts.map(v => parseInt(v, 10));`,
        `parts.map(parseFloat);`,
        `function f(parseInt) { return a.map(parseInt); }`,
        { code: `import { parseInt } from "x"; a.map(parseInt);`, languageOptions: { sourceType: "module" } },
        `a.forEach(parseInt);`,
      ],
      invalid: [
        {
          code: `parts.map(parseInt);`,
          errors: [
            {
              message:
                "Do not pass parseInt directly to .map(): the index becomes the radix, so ['1', '2', '3'].map(parseInt) returns [1, NaN, NaN]. Use a callback with radix 10. Number converts the whole string instead: Number('') is 0, Number('12px') is NaN, and Number('0x10') is 16, unlike parseInt with radix 10.",
              suggestions: [{ messageId: "wrapWithExplicitRadix", output: `parts.map(value => parseInt(value, 10));` }],
            },
          ],
        },
        {
          code: `a?.map(parseInt);`,
          errors: [
            {
              messageId: "noMapParseInt",
              suggestions: [{ messageId: "wrapWithExplicitRadix", output: `a?.map(value => parseInt(value, 10));` }],
            },
          ],
        },
        {
          code: `parts.map(Number.parseInt);`,
          errors: [
            {
              messageId: "noMapParseInt",
              suggestions: [{ messageId: "wrapWithExplicitRadix", output: `parts.map(value => Number.parseInt(value, 10));` }],
            },
          ],
        },
        {
          code: `a.map(parseInt, thisArg);`,
          errors: [
            {
              messageId: "noMapParseInt",
              suggestions: [{ messageId: "wrapWithExplicitRadix", output: `a.map(value => parseInt(value, 10), thisArg);` }],
            },
          ],
        },
        {
          code: `const value = 42; a.map(parseInt);`,
          errors: [
            {
              messageId: "noMapParseInt",
              suggestions: [{ messageId: "wrapWithExplicitRadix", output: `const value = 42; a.map(value => parseInt(value, 10));` }],
            },
          ],
        },
        {
          code: `a.map(parseInt, getThisArg(), extra);`,
          errors: [
            {
              messageId: "noMapParseInt",
              suggestions: [{ messageId: "wrapWithExplicitRadix", output: `a.map(value => parseInt(value, 10), getThisArg(), extra);` }],
            },
          ],
        },
      ],
    });
  });

  it("suggests an explicit radix for TypeScript generic map calls", () => {
    const tsRuleTester = new RuleTester({ languageOptions: { parser: tsParser, ecmaVersion: 2022, sourceType: "module" } });
    tsRuleTester.run("no-map-parseint-callback", noMapParseIntCallbackRule, {
      valid: [`arr.map<number>(value => parseInt(value, 10));`],
      invalid: [
        {
          code: `arr.map<number>(parseInt);`,
          errors: [
            {
              messageId: "noMapParseInt",
              suggestions: [{ messageId: "wrapWithExplicitRadix", output: `arr.map<number>(value => parseInt(value, 10));` }],
            },
          ],
        },
      ],
    });
  });
});
