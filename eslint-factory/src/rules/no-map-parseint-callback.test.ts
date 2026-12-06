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
        `function f(Number) { return a.map(Number.parseInt); }`,
        `function f(parseInt) { return a.flatMap(parseInt); }`,
        `function f(parseInt) { return Array.from(a, parseInt); }`,
        `function f(self) { return a.map(self?.parseInt); }`,
        `function f(Number, globalThis, window, self) { a.map(Number.parseInt); a.flatMap(globalThis.parseInt); a.map(window.parseInt); a.map(self.parseInt); }`,
        `function f(Number, global) { a.map(Number["parseInt"]); a.map(global.parseInt); }`,
        `function f(Array) { return Array.from(a, parseInt); }`,
        `const Array = { from(value, mapper) { return mapper(value); } }; Array.from(a, parseInt);`,
        `Array.from(a);`,
        `Array.from(a, Number);`,
        `Array.from(a, v => parseInt(v, 10));`,
        `Array.from(...args, parseInt);`,
        `other.from(a, parseInt);`,
        `a[method](parseInt);`,
        "a[`m${method}`](parseInt);",
        "Array[`fr${suffix}`](a, parseInt);",
        "a.map(window[`parse${suffix}`]);",
        "function f(Array, window) { Array[`from`](a, parseInt); a[`map`](window[`parseInt`]); }",
        { code: `import { parseInt } from "x"; a.map(parseInt);`, languageOptions: { sourceType: "module" } },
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
        ...[
          [`parts.flatMap(parseInt);`, `parts.flatMap(value => parseInt(value, 10));`],
          [`a.forEach(parseInt);`, `a.forEach(value => parseInt(value, 10));`],
          [`Array.from(parts, parseInt);`, `Array.from(parts, value => parseInt(value, 10));`],
          [`Array.from(parts, Number.parseInt);`, `Array.from(parts, value => Number.parseInt(value, 10));`],
          [`Array.from(parts, Number.parseInt, thisArg);`, `Array.from(parts, value => Number.parseInt(value, 10), thisArg);`],
          [`Array["from"](parts, globalThis.parseInt);`, `Array["from"](parts, value => globalThis.parseInt(value, 10));`],
          [`parts.map(globalThis.parseInt);`, `parts.map(value => globalThis.parseInt(value, 10));`],
          [`parts.map(global.parseInt);`, `parts.map(value => global.parseInt(value, 10));`],
          [`parts.map(Number["parseInt"]);`, `parts.map(value => Number["parseInt"](value, 10));`],
          [`parts.map(window.parseInt);`, `parts.map(value => window.parseInt(value, 10));`],
          [`parts.map(self.parseInt);`, `parts.map(value => self.parseInt(value, 10));`],
          [`parts.map(Number?.parseInt);`, `parts.map(value => Number?.parseInt(value, 10));`],
          [`parts.map(globalThis?.parseInt);`, `parts.map(value => globalThis?.parseInt(value, 10));`],
          [`parts.map(window?.parseInt);`, `parts.map(value => window?.parseInt(value, 10));`],
          [`parts.map(self?.parseInt);`, `parts.map(value => self?.parseInt(value, 10));`],
          [`parts.flatMap(self["parseInt"]);`, `parts.flatMap(value => self["parseInt"](value, 10));`],
          [`Array.from(parts, self.parseInt);`, `Array.from(parts, value => self.parseInt(value, 10));`],
          [`parts["map"](parseInt);`, `parts["map"](value => parseInt(value, 10));`],
          [`parts.map?.(parseInt);`, `parts.map?.(value => parseInt(value, 10));`],
          [`parts?.["map"]?.(self.parseInt);`, `parts?.["map"]?.(value => self.parseInt(value, 10));`],
          [`parts["flatMap"](Number["parseInt"], thisArg);`, `parts["flatMap"](value => Number["parseInt"](value, 10), thisArg);`],
          ["parts[`map`](parseInt);", "parts[`map`](value => parseInt(value, 10));"],
          ["parts[`flatMap`](Number[`parseInt`], thisArg);", "parts[`flatMap`](value => Number[`parseInt`](value, 10), thisArg);"],
          ["Array[`from`](parts, globalThis[`parseInt`], thisArg);", "Array[`from`](parts, value => globalThis[`parseInt`](value, 10), thisArg);"],
          ["parts.map(window[`parseInt`]);", "parts.map(value => window[`parseInt`](value, 10));"],
          ["parts[`m\\u0061p`](parseInt);", "parts[`m\\u0061p`](value => parseInt(value, 10));"],
        ].map(([code, output]) => ({
          code,
          errors: [{ messageId: "noMapParseInt" as const, suggestions: [{ messageId: "wrapWithExplicitRadix" as const, output }] }],
        })),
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
              suggestions: [{ messageId: "wrapWithExplicitRadix", output: `const value = 42; a.map(value1 => parseInt(value1, 10));` }],
            },
          ],
        },
        {
          code: `const value = 42; function f(value1) { let value2; return a.map?.(global.parseInt); }`,
          errors: [
            {
              messageId: "noMapParseInt",
              suggestions: [{ messageId: "wrapWithExplicitRadix", output: `const value = 42; function f(value1) { let value2; return a.map?.(value3 => global.parseInt(value3, 10)); }` }],
            },
          ],
        },
        {
          code: `a.map(parseInt);`,
          languageOptions: { globals: { value: "readonly" } },
          errors: [
            {
              messageId: "noMapParseInt",
              suggestions: [{ messageId: "wrapWithExplicitRadix", output: `a.map(value1 => parseInt(value1, 10));` }],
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

  it("flags predicate and forEach callbacks because they pass the index as radix, but skips reducers with different argument order", () => {
    const methods = ["filter", "some", "every", "find", "findIndex", "forEach"];
    ruleTester.run("no-map-parseint-callback", noMapParseIntCallbackRule, {
      valid: [
        `a.reduce(parseInt);`,
        `a.reduceRight(Number.parseInt);`,
        ...methods.flatMap(method => [`a.${method}(value => parseInt(value, 10));`, `function f(parseInt) { a.${method}(parseInt); }`, `function f(Number) { a.${method}(Number.parseInt); }`, `a.${method}();`]),
      ],
      invalid: methods.flatMap(method =>
        ["parseInt", "Number.parseInt"].flatMap(callback =>
          [`.${method}`, `["${method}"]`, `?.${method}`].map(access => ({
            code: `a${access}(${callback}, thisArg);`,
            errors: [
              {
                messageId: "noMapParseInt" as const,
                suggestions: [
                  {
                    messageId: "wrapWithExplicitRadix" as const,
                    output: `a${access}(value => ${callback}(value, 10), thisArg);`,
                  },
                ],
              },
            ],
          }))
        )
      ),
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
