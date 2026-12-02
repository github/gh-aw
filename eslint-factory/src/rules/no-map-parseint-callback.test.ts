import { RuleTester } from "eslint";
import { describe, expect, it } from "vitest";
import { noMapParseIntCallbackRule } from "./no-map-parseint-callback";

const ruleTester = new RuleTester({ languageOptions: { ecmaVersion: 2022, sourceType: "commonjs" } });

describe("no-map-parseint-callback", () => {
  it("uses the correct docs URL", () => {
    expect(noMapParseIntCallbackRule.meta.docs.url).toBe("https://github.com/github/gh-aw/tree/main/eslint-factory#no-map-parseint-callback");
  });

  it("validates mapping callbacks", () => {
    ruleTester.run("no-map-parseint-callback", noMapParseIntCallbackRule, {
      valid: [
        `parts.map(Number);`,
        `parts.map(v => parseInt(v, 10));`,
        `parts.flatMap(v => parseInt(v, 10));`,
        `Array.from(parts, Number);`,
        `parts.map(parseFloat);`,
        `function f(parseInt) { return a.map(parseInt); }`,
        `function f(Number) { return a.map(Number.parseInt); }`,
        `function f(globalThis) { return a.flatMap(globalThis.parseInt); }`,
        `function f(window) { return Array.from(a, window.parseInt); }`,
        `function f(Array) { return Array.from(a, parseInt); }`,
        `other.from(a, parseInt);`,
        `Array.from(...args, parseInt);`,
        `Array.from(parseInt);`,
        `a.forEach(parseInt);`,
        `a.filter(parseInt);`,
        `a.some(parseInt);`,
        `a.every(parseInt);`,
        `a.find(parseInt);`,
      ],
      invalid: [
        { code: `parts.map(parseInt);`, errors: [{ messageId: "noMapParseInt" }] },
        { code: `parts.map(Number.parseInt);`, errors: [{ messageId: "noMapParseInt" }] },
        { code: `s.split(".").map(parseInt, null);`, errors: [{ messageId: "noMapParseInt" }] },
        { code: `parts.flatMap(parseInt);`, errors: [{ messageId: "noMapParseInt" }] },
        { code: `parts.flatMap(Number.parseInt);`, errors: [{ messageId: "noMapParseInt" }] },
        { code: `Array.from(parts, parseInt);`, errors: [{ messageId: "noMapParseInt" }] },
        { code: `Array.from(parts, Number.parseInt, null);`, errors: [{ messageId: "noMapParseInt" }] },
        { code: `parts.map(globalThis.parseInt);`, errors: [{ messageId: "noMapParseInt" }] },
        { code: `parts.flatMap(window.parseInt);`, errors: [{ messageId: "noMapParseInt" }] },
        { code: `Array.from(parts, globalThis["parseInt"]);`, errors: [{ messageId: "noMapParseInt" }] },
        { code: `parts.map(global.parseInt);`, errors: [{ messageId: "noMapParseInt" }] },
      ],
    });
  });
});
