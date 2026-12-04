import { Linter, RuleTester } from "eslint";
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

  it("explains the radix and Number conversion differences", () => {
    const linter = new Linter();
    const [diagnostic] = linter.verify("parts.map(parseInt);", {
      plugins: { test: { rules: { "no-map-parseint-callback": noMapParseIntCallbackRule } } },
      rules: { "test/no-map-parseint-callback": "error" },
    });

    expect(diagnostic.message).toContain("index becomes the radix");
    expect(diagnostic.message).toContain("[1, NaN, NaN]");
    expect(diagnostic.message).toContain("Number('') is 0");
    expect(diagnostic.message).toContain("Number('12px') is NaN");
    expect(diagnostic.message).toContain("Number('0x10') is 16");
    expect(diagnostic.message).toContain("unlike parseInt with radix 10");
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
              messageId: "noMapParseInt",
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
