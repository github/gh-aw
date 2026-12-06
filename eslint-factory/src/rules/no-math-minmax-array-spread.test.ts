import { RuleTester } from "eslint";
import * as tsParser from "@typescript-eslint/parser";
import { describe, expect, it } from "vitest";
import { noMathMinMaxArraySpreadRule } from "./no-math-minmax-array-spread";

const cjsRuleTester = new RuleTester({
  languageOptions: {
    ecmaVersion: 2022,
    sourceType: "commonjs",
  },
});

const tsRuleTester = new RuleTester({
  languageOptions: {
    parser: tsParser,
    ecmaVersion: 2022,
    sourceType: "module",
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
                "Avoid Math.max(0, ...values) — spreading an iterable of unknown size can throw `RangeError: Maximum call stack size exceeded`. Reduce the spread iterable with `Math.max` using `-Infinity` as the initializer, then combine the result with the fixed arguments, preserving the original argument evaluation and iteration order.",
            },
          ],
        },
        {
          code: `const smallest = Math.min(a, b, ...values);`,
          errors: [
            {
              message:
                "Avoid Math.min(a, b, ...values) — spreading an iterable of unknown size can throw `RangeError: Maximum call stack size exceeded`. Reduce the spread iterable with `Math.min` using `Infinity` as the initializer, then combine the result with the fixed arguments, preserving the original argument evaluation and iteration order.",
            },
          ],
        },
        {
          code: `Math["max"](...getValues(), computeFloor());`,
          errors: [
            {
              message:
                'Avoid Math["max"](...getValues(), computeFloor()) — spreading an iterable of unknown size can throw `RangeError: Maximum call stack size exceeded`. Reduce the spread iterable with `Math.max` using `-Infinity` as the initializer, then combine the result with the fixed arguments, preserving the original argument evaluation and iteration order.',
            },
          ],
        },
        { code: `Math.max(computeFloor(), ...getValues());`, errors: [{ messageId: "spreadWithFixedArguments" }] },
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
        `const a = [1]; Math.max(...(a || [2]));`,
        `const a = [1]; const b = [2]; Math.max(...(a || b));`,
        `Math.max(...(([1] || [2]) || [3]));`,
        `const a = [1]; const b = a || [2]; Math.max(...(b || [3]));`,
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
        { code: `const a = [1]; a.push(2); Math.max(...(a || [2]));`, errors: [{ messageId: "noMathMinMaxArraySpread" }] },
        { code: `const a = [1]; Math.max(...(a || unknown));`, errors: [{ messageId: "noMathMinMaxArraySpread" }] },
        { code: `const a = [1]; const b = a || [2]; a.push(...values); Math.max(...(b || [3]));`, errors: [{ messageId: "noMathMinMaxArraySpread" }] },
        { code: `const a = b; const b = a; Math.max(...(a || [2]));`, errors: [{ messageId: "noMathMinMaxArraySpread" }] },
      ],
    });
  });

  it("invalid: later loop and closure references can mutate bounded arrays before use", () => {
    cjsRuleTester.run("no-math-minmax-array-spread", noMathMinMaxArraySpreadRule, {
      valid: [
        `const buf = [a, b]; Math.max(...buf); buf.push(...more);`,
        `const buf = [a, b]; for (const x of runs) { Math.max(...buf); if (buf.length) log(x); }`,
        `const buf = [a, b]; Math.max(...buf); function size() { return buf.length; }`,
        `function run() { const buf = [a, b]; Math.max(...buf); buf.push(...more); }`,
        `const buf = [a, b]; Math.max(...buf); for (const x of runs) { buf.push(...x.values); }`,
        `for (const x of runs) { const buf = [a, b]; Math.max(...buf); buf.push(...x.values); }`,
      ],
      invalid: [
        `const buf = [a, b]; for (const x of runs) { console.log(Math.max(...buf)); buf.push(...x.values); }`,
        `for (const buf = [a, b]; running;) { Math.max(...buf); buf.push(...more); }`,
        `const buf = [a, b]; for (let i = 0; i < runs.length; i++) { Math.max(...buf); consume(buf); }`,
        `const buf = [a, b]; for (const key in runs) { Math.max(...buf); buf.length = runs[key]; }`,
        `const buf = [a, b]; while (running) { Math.max(...buf); buf[index] = value; }`,
        `const buf = [a, b]; do { Math.max(...buf); buf.length++; } while (running);`,
        `const buf = [a, b]; grow(); Math.max(...buf); function grow() { buf.push(...more); }`,
        `function grow() { buf.push(...more); } const buf = [a, b]; grow(); Math.max(...buf);`,
        `const buf = [a, b]; const grow = () => { buf.push(...more); }; grow(); Math.max(...buf);`,
        `const buf = [a, b]; run(); function run() { grow(); Math.max(...buf); } function grow() { consume(buf); }`,
        `const buf = [a, b]; Math.max(...buf); register(function () { buf.length = count; });`,
        `function run() { const buf = [a, b]; grow(); Math.max(...buf); function grow() { buf.push(...more); } }`,
      ].map(code => ({ code, errors: [{ messageId: "noMathMinMaxArraySpread" }] })),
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
        `const values = [1, 2]; Math.max.apply(null, values || [3]);`,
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
                "Avoid Math.min.apply(Math, values) — spreading an iterable of unknown size can throw `RangeError: Maximum call stack size exceeded`. Use `Array.from(values).reduce((a, b) => Math.min(a, b), Infinity)` instead — the `Infinity` initializer preserves the same result as `Math.min.apply(Math, values)` on an empty iterable.",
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
                "Avoid Math.max.apply(null, arguments) — spreading an iterable of unknown size can throw `RangeError: Maximum call stack size exceeded`. Use `Array.from(arguments).reduce((a, b) => Math.max(a, b), -Infinity)` instead — the `-Infinity` initializer preserves the same result as `Math.max.apply(null, arguments)` on an empty iterable.",
            },
          ],
        },
        { code: `Math.max.apply(null, [...values]);`, errors: [{ messageId: "noMathMinMaxArraySpread" }] },
        {
          code: `Math.max.call(null, 0, ...values);`,
          errors: [
            {
              message:
                "Avoid Math.max.call(null, 0, ...values) — spreading an iterable of unknown size can throw `RangeError: Maximum call stack size exceeded`. Reduce the spread iterable with `Math.max` using `-Infinity` as the initializer, then combine the result with the fixed arguments, preserving the original argument evaluation and iteration order.",
            },
          ],
        },
        {
          code: `Math.max.call(null, ...values, ...[5]);`,
          errors: [
            {
              message:
                "Avoid Math.max.call(null, ...values, ...[5]) — spreading an iterable of unknown size can throw `RangeError: Maximum call stack size exceeded`. Reduce each spread iterable with `Math.max` using `-Infinity` as the initializer, then combine the results and any fixed arguments with `Math.max`, preserving the original argument evaluation and iteration order.",
            },
          ],
        },
        { code: `Math["min"]["call"](Math, ...values);`, errors: [{ messageId: "spreadWithThisArgument" }] },
        { code: `Math.max.call(getThis(), ...values);`, errors: [{ messageId: "spreadWithThisArgument" }] },
        { code: `Math.max.call(null, ...(a || b));`, errors: [{ messageId: "noMathMinMaxArraySpread" }] },
        { code: `Math.max.apply(null, a || b);`, errors: [{ messageId: "noMathMinMaxArraySpread" }] },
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
          errors: [
            {
              message:
                "Avoid Math.min(...values) — spreading an iterable of unknown size can throw `RangeError: Maximum call stack size exceeded`. Use `Array.from(values).reduce((a, b) => Math.min(a, b), Infinity)` instead — the `Infinity` initializer preserves the same result as `Math.min(...values)` on an empty iterable.",
            },
          ],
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
          code: `Math.min(...map.values());`,
          errors: [
            {
              message:
                "Avoid Math.min(...map.values()) — spreading an iterable of unknown size can throw `RangeError: Maximum call stack size exceeded`. Use `Array.from(map.values()).reduce((a, b) => Math.min(a, b), Infinity)` instead — the `Infinity` initializer preserves the same result as `Math.min(...map.values())` on an empty iterable.",
            },
          ],
        },
        {
          code: `Math.max(...generator());`,
          errors: [
            {
              message:
                "Avoid Math.max(...generator()) — spreading an iterable of unknown size can throw `RangeError: Maximum call stack size exceeded`. Use `Array.from(generator()).reduce((a, b) => Math.max(a, b), -Infinity)` instead — the `-Infinity` initializer preserves the same result as `Math.max(...generator())` on an empty iterable.",
            },
          ],
        },
        {
          code: `const largest = Math.max(...[...values]);`,
          errors: [{ messageId: "noMathMinMaxArraySpread" }],
        },
      ],
    });
  });

  it("parenthesizes logical spread operands and reports multiple spreads once", () => {
    cjsRuleTester.run("no-math-minmax-array-spread", noMathMinMaxArraySpreadRule, {
      valid: [`Math.max(...([1] || [2]));`, `Math.min(...[1], ...[2]);`],
      invalid: [
        {
          code: `Math.max(...(a || b));`,
          errors: [
            {
              message:
                "Avoid Math.max(...(a || b)) — spreading an iterable of unknown size can throw `RangeError: Maximum call stack size exceeded`. Use `Array.from(a || b).reduce((a, b) => Math.max(a, b), -Infinity)` instead — the `-Infinity` initializer preserves the same result as `Math.max(...(a || b))` on an empty iterable.",
            },
          ],
        },
        {
          code: `Math.min(...a, ...b);`,
          errors: [
            {
              message:
                "Avoid Math.min(...a, ...b) — spreading an iterable of unknown size can throw `RangeError: Maximum call stack size exceeded`. Reduce each spread iterable with `Math.min` using `Infinity` as the initializer, then combine the results and any fixed arguments with `Math.min`, preserving the original argument evaluation and iteration order.",
            },
          ],
        },
        {
          code: `Math.max(...[1], 0, ...a);`,
          errors: [{ messageId: "multipleSpreads" }],
        },
      ],
    });
  });

  it("checks branches, awaited values, new iterables, and array literals with spreads", () => {
    cjsRuleTester.run("no-math-minmax-array-spread", noMathMinMaxArraySpreadRule, {
      valid: [
        `Math.max(...(cond ? [1] : [2, 3]));`,
        `Math.max(...(cond ? [1, 2].slice(0) : [3]));`,
        `const a = [1]; const b = [2]; Math.min(...(cond ? a : b));`,
        `const a = [1]; Math.max(...(cond ? a : a));`,
        `const a = [1]; Math.max(...(a || a));`,
        `Math.max(...([] || [1]));`,
        `Math.max(...([] ?? [1]));`,
        `async function f() { return Math.max(...(await [1, 2])); }`,
      ],
      invalid: [
        {
          code: `Math.max(...new Set(xs));`,
          errors: [
            {
              message:
                "Avoid Math.max(...new Set(xs)) — spreading an iterable of unknown size can throw `RangeError: Maximum call stack size exceeded`. Use `Array.from(new Set(xs)).reduce((a, b) => Math.max(a, b), -Infinity)` instead — the `-Infinity` initializer preserves the same result as `Math.max(...new Set(xs))` on an empty iterable.",
            },
          ],
        },
        { code: `Math.min(...new Map(entries));`, errors: [{ messageId: "noMathMinMaxArraySpread" }] },
        { code: `Math.max(...(cond ? a : b));`, errors: [{ messageId: "noMathMinMaxArraySpread" }] },
        { code: `Math.max(...(cond ? [1] : values));`, errors: [{ messageId: "noMathMinMaxArraySpread" }] },
        { code: `Math.max(...(cond ? values : [1]));`, errors: [{ messageId: "noMathMinMaxArraySpread" }] },
        { code: `Math.max(...(items || []));`, errors: [{ messageId: "noMathMinMaxArraySpread" }] },
        { code: `Math.max(...(items ?? []));`, errors: [{ messageId: "noMathMinMaxArraySpread" }] },
        { code: `Math.max(...([] && items));`, errors: [{ messageId: "noMathMinMaxArraySpread" }] },
        { code: `async function f() { return Math.max(...(await load())); }`, errors: [{ messageId: "noMathMinMaxArraySpread" }] },
        { code: `Math.max(...[...a, ...b]);`, errors: [{ messageId: "noMathMinMaxArraySpread" }] },
        {
          code: `Math.max(...[...values, ,]);`,
          errors: [
            {
              message:
                "Avoid Math.max(...[...values, ,]) — spreading an iterable of unknown size can throw `RangeError: Maximum call stack size exceeded`. Use `Array.from([...values, ,]).reduce((a, b) => Math.max(a, b), -Infinity)` instead — the `-Infinity` initializer preserves the same result as `Math.max(...[...values, ,])` on an empty iterable.",
            },
          ],
        },
        {
          code: `Math.max(...a, ...b);`,
          errors: [
            {
              message:
                "Avoid Math.max(...a, ...b) — spreading an iterable of unknown size can throw `RangeError: Maximum call stack size exceeded`. Reduce each spread iterable with `Math.max` using `-Infinity` as the initializer, then combine the results and any fixed arguments with `Math.max`, preserving the original argument evaluation and iteration order.",
            },
          ],
        },
        {
          code: `Math.max(...(a, b));`,
          errors: [
            {
              message:
                "Avoid Math.max(...(a, b)) — spreading an iterable of unknown size can throw `RangeError: Maximum call stack size exceeded`. Use `Array.from((a, b)).reduce((a, b) => Math.max(a, b), -Infinity)` instead — the `-Infinity` initializer preserves the same result as `Math.max(...(a, b))` on an empty iterable.",
            },
          ],
        },
      ],
    });
  });

  it("checks TypeScript wrappers without treating them as proof of boundedness", () => {
    tsRuleTester.run("no-math-minmax-array-spread", noMathMinMaxArraySpreadRule, {
      valid: [`Math.max(...([1, 2] as number[]));`, `Math.max(...([1, 2]!));`, `Math.max(...(<number[]>[1, 2]));`, `Math.max(...([1, 2] satisfies number[]));`, `Math.max(...((cond ? [1] : [2]) as number[]));`],
      invalid: [
        { code: `Math.max(...(x as number[]));`, errors: [{ messageId: "noMathMinMaxArraySpread" }] },
        { code: `Math.max(...x!);`, errors: [{ messageId: "noMathMinMaxArraySpread" }] },
        { code: `Math.max(...(<number[]>x));`, errors: [{ messageId: "noMathMinMaxArraySpread" }] },
        { code: `Math.max(...(x satisfies number[]));`, errors: [{ messageId: "noMathMinMaxArraySpread" }] },
        { code: `Math.max(...(([...x]) as number[]));`, errors: [{ messageId: "noMathMinMaxArraySpread" }] },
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
                'Avoid Math["max"](...values) — spreading an iterable of unknown size can throw `RangeError: Maximum call stack size exceeded`. Use `Array.from(values).reduce((a, b) => Math.max(a, b), -Infinity)` instead — the `-Infinity` initializer preserves the same result as `Math["max"](...values)` on an empty iterable.',
            },
          ],
        },
      ],
    });
  });
});
