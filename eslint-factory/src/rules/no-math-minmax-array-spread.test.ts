import { RuleTester } from "eslint";
import { describe, expect, it } from "vitest";
import { noMathMinMaxArraySpreadRule } from "./no-math-minmax-array-spread";

const cjsRuleTester = new RuleTester({
  languageOptions: {
    ecmaVersion: 2022,
    sourceType: "commonjs",
  },
});

describe("no-math-minmax-array-spread", () => {
  it("uses the correct docs URL", () => {
    expect(noMathMinMaxArraySpreadRule.meta.docs.url).toBe("https://github.com/github/gh-aw/tree/main/eslint-factory#no-math-minmax-array-spread");
  });

  it("valid: fixed-argument Math.min / Math.max calls are accepted", () => {
    cjsRuleTester.run("no-math-minmax-array-spread", noMathMinMaxArraySpreadRule, {
      valid: [`const largest = Math.max(a, b);`, `const smallest = Math.min(0, count);`, `const clamped = Math.min(Math.max(value, 0), 100);`],
      invalid: [],
    });
  });

  it("invalid: mixed spread forms with fixed arguments are flagged", () => {
    cjsRuleTester.run("no-math-minmax-array-spread", noMathMinMaxArraySpreadRule, {
      valid: [],
      invalid: [
        {
          code: `const largest = Math.max(0, ...values);`,
          errors: [
            {
              message:
                "Avoid Math.max(0, ...values) — spreading an array of unknown size can throw `RangeError: Maximum call stack size exceeded`. Use `values.reduce((a, b) => Math.max(a, b), 0)` instead — the `0` initializer preserves the same result as `Math.max(0, ...values)` on an empty array.",
            },
          ],
        },
        {
          code: `const smallest = Math.min(a, b, ...values);`,
          errors: [
            {
              message:
                "Avoid Math.min(a, b, ...values) — spreading an array of unknown size can throw `RangeError: Maximum call stack size exceeded`. Use `values.reduce((a, b) => Math.min(a, b), Math.min(a, b))` instead — the `Math.min(a, b)` initializer preserves the same result as `Math.min(a, b, ...values)` on an empty array.",
            },
          ],
        },
      ],
    });
  });

  it("valid: spreading an inline array literal without spreads is statically bounded", () => {
    cjsRuleTester.run("no-math-minmax-array-spread", noMathMinMaxArraySpreadRule, {
      valid: [`const largest = Math.max(...[1, 2, 3]);`, `const smallest = Math.min(...[a, b]);`, `const clamped = Math.max(...[1, 2, 3], 0);`],
      invalid: [],
    });
  });

  it("valid: const arrays bounded by literals, filter, or slice are accepted", () => {
    cjsRuleTester.run("no-math-minmax-array-spread", noMathMinMaxArraySpreadRule, {
      valid: [
        `const times = [reset, retryAt].filter(value => Number.isFinite(value)); Math.max(...times);`,
        `const times = [a, b]; Math.min(...times);`,
        `const times = [a, b, c].slice(1).filter(Boolean); Math.max(...times);`,
        `const times = [a, b]; if (times.length) Math.max(...times);`,
      ],
      invalid: [],
    });
  });

  it("invalid: unknown or mutable array bindings remain unbounded", () => {
    cjsRuleTester.run("no-math-minmax-array-spread", noMathMinMaxArraySpreadRule, {
      valid: [],
      invalid: [
        { code: `const times = runs.map(run => run.duration); Math.max(...times);`, errors: [{ messageId: "noMathMinMaxArraySpread" }] },
        { code: `let times = [a, b]; times = runs; Math.max(...times);`, errors: [{ messageId: "noMathMinMaxArraySpread" }] },
        { code: `const values = [a, b]; values.push(...runtimeValues); Math.max(...values);`, errors: [{ messageId: "noMathMinMaxArraySpread" }] },
        { code: `const values = [a, b]; values.length = count; Math.max(...values);`, errors: [{ messageId: "noMathMinMaxArraySpread" }] },
        { code: `const values = [a, b]; consume(values); Math.max(...values);`, errors: [{ messageId: "noMathMinMaxArraySpread" }] },
        { code: `const times = [...runs, a]; Math.min(...times);`, errors: [{ messageId: "noMathMinMaxArraySpread" }] },
        { code: `function f(times) { return Math.min(...times); }`, errors: [{ messageId: "noMathMinMaxArraySpread" }] },
      ],
    });
  });

  it("valid: a shadowed Math binding is ignored", () => {
    cjsRuleTester.run("no-math-minmax-array-spread", noMathMinMaxArraySpreadRule, {
      valid: [
        `const Math = { max: values => values[0] };
const largest = Math.max(...values);`,
      ],
      invalid: [],
    });
  });

  it("valid: bounded apply arguments and unrelated or shadowed calls are accepted", () => {
    cjsRuleTester.run("no-math-minmax-array-spread", noMathMinMaxArraySpreadRule, {
      valid: [
        `Math.max.apply(Math, [1, 2, 3]);`,
        `const values = [1, 2]; Math.min.apply(null, values);`,
        `function f(Math, values) { Math.max.apply(null, values); Math.min.call(null, ...values); }`,
        `Math.round.apply(null, values);`,
        `other.max.apply(null, values);`,
        `Math.max.apply(null);`,
        `Math.max.apply(null, undefined);`,
        `Math.max.call(null, 1, 2);`,
      ],
      invalid: [],
    });
  });

  it("invalid: apply and call with unbounded arrays are flagged", () => {
    cjsRuleTester.run("no-math-minmax-array-spread", noMathMinMaxArraySpreadRule, {
      valid: [],
      invalid: [
        {
          code: `Math.min.apply(Math, values);`,
          errors: [
            {
              message:
                "Avoid Math.min.apply(Math, values) — spreading an array of unknown size can throw `RangeError: Maximum call stack size exceeded`. Use `Array.from(values).reduce((a, b) => Math.min(a, b), Infinity)` instead — the `Infinity` initializer preserves the same result as `Math.min.apply(Math, values)` on an empty array.",
            },
          ],
        },
        { code: `Math.max.apply(null, values);`, errors: [{ messageId: "noMathMinMaxArraySpread" }] },
        { code: `Math["max"]["apply"](null, stats.values);`, errors: [{ messageId: "noMathMinMaxArraySpread" }] },
        { code: `Math.min.apply(null, getValues());`, errors: [{ messageId: "noMathMinMaxArraySpread" }] },
        { code: `function f(undefined) { Math.max.apply(null, undefined); }`, errors: [{ messageId: "noMathMinMaxArraySpread" }] },
        {
          code: `function f() { Math.max.apply(null, arguments); }`,
          errors: [
            {
              message:
                "Avoid Math.max.apply(null, arguments) — spreading an array of unknown size can throw `RangeError: Maximum call stack size exceeded`. Use `Array.from(arguments).reduce((a, b) => Math.max(a, b), -Infinity)` instead — the `-Infinity` initializer preserves the same result as `Math.max.apply(null, arguments)` on an empty array.",
            },
          ],
        },
        { code: `Math.max.apply(null, [...values]);`, errors: [{ messageId: "noMathMinMaxArraySpread" }] },
        {
          code: `Math.max.call(null, 0, ...values);`,
          errors: [
            {
              message:
                "Avoid Math.max.call(null, 0, ...values) — spreading an array of unknown size can throw `RangeError: Maximum call stack size exceeded`. Use `values.reduce((a, b) => Math.max(a, b), 0)` instead — the `0` initializer preserves the same result as `Math.max.call(null, 0, ...values)` on an empty array.",
            },
          ],
        },
        {
          code: `Math.max.call(null, ...values, ...[5]);`,
          errors: [
            {
              message:
                "Avoid Math.max(...values) — spreading an array of unknown size can throw `RangeError: Maximum call stack size exceeded`. Use `values.reduce((a, b) => Math.max(a, b), -Infinity)` instead — the `-Infinity` initializer preserves the same result as `Math.max(...values)` on an empty array.",
            },
          ],
        },
        { code: `Math["min"]["call"](Math, ...values);`, errors: [{ messageId: "noMathMinMaxArraySpread" }] },
      ],
    });
  });

  it("valid: reduce-based alternatives and unrelated spread calls are accepted", () => {
    cjsRuleTester.run("no-math-minmax-array-spread", noMathMinMaxArraySpreadRule, {
      valid: [`const largest = values.reduce((a, b) => Math.max(a, b), -Infinity);`, `const joined = fn(...values);`, `const rounded = Math.round(...values);`],
      invalid: [],
    });
  });

  it("invalid: spreading an identifier into Math.min / Math.max is flagged", () => {
    cjsRuleTester.run("no-math-minmax-array-spread", noMathMinMaxArraySpreadRule, {
      valid: [],
      invalid: [
        {
          code: `const smallest = Math.min(...values);`,
          errors: [{ messageId: "noMathMinMaxArraySpread" }],
        },
        {
          code: `const largest = Math.max(...values);`,
          errors: [{ messageId: "noMathMinMaxArraySpread" }],
        },
      ],
    });
  });

  it("invalid: spreading a member expression or call expression is flagged", () => {
    cjsRuleTester.run("no-math-minmax-array-spread", noMathMinMaxArraySpreadRule, {
      valid: [],
      invalid: [
        {
          code: `const largest = Math.max(...stats.durations);`,
          errors: [{ messageId: "noMathMinMaxArraySpread" }],
        },
        {
          code: `const smallest = Math.min(...runs.map(run => run.duration).filter(Boolean));`,
          errors: [{ messageId: "noMathMinMaxArraySpread" }],
        },
        {
          code: `const largest = Math.max(...[...values]);`,
          errors: [{ messageId: "noMathMinMaxArraySpread" }],
        },
      ],
    });
  });

  it("invalid: computed Math access is flagged and the message names the reduce fix", () => {
    cjsRuleTester.run("no-math-minmax-array-spread", noMathMinMaxArraySpreadRule, {
      valid: [],
      invalid: [
        {
          code: `const largest = Math["max"](...values);`,
          errors: [
            {
              message:
                "Avoid Math.max(...values) — spreading an array of unknown size can throw `RangeError: Maximum call stack size exceeded`. Use `values.reduce((a, b) => Math.max(a, b), -Infinity)` instead — the `-Infinity` initializer preserves the same result as `Math.max(...values)` on an empty array.",
            },
          ],
        },
      ],
    });
  });
});
