import { RuleTester } from "eslint";
import { describe, expect, it } from "vitest";
import { requireParseIntRadixRule } from "./require-parseInt-radix";

const cjsRuleTester = new RuleTester({
  languageOptions: {
    ecmaVersion: 2022,
    sourceType: "commonjs",
  },
});

const esmRuleTester = new RuleTester({
  languageOptions: {
    ecmaVersion: 2022,
    sourceType: "module",
  },
});

describe("require-parseInt-radix", () => {
  it("uses the correct docs URL", () => {
    expect(requireParseIntRadixRule.meta.docs.url).toBe("https://github.com/github/gh-aw/tree/main/eslint-factory#require-parseInt-radix");
  });

  it("valid: explicit radix is accepted for direct and computed access", () => {
    cjsRuleTester.run("require-parseInt-radix", requireParseIntRadixRule, {
      valid: [
        `parseInt(str, 10);`,
        `parseInt(str, 16);`,
        `parseInt(str, 2);`,
        `parseInt(str, 36);`,
        `parseInt(str, 2.9);`,
        `parseInt(str, "10");`,
        `parseInt(str, 4294967298);`,
        `parseInt(str, 1 + 1);`,
        `parseInt(str, radix);`,
        `const radix = 0; parseInt(str, radix);`,
        `parseInt(str, getRadix());`,
        `parseInt(str, config.radix);`,
        `parseInt(str, void getRadix());`,
        `parseInt(str, /radix/);`,
        `parseInt(str, 2n ** 200000000n);`,
        `foo(str, 2n ** 200000000n);`,
        `parseInt(...[], 1);`,
        `parseInt(...["11", 2], 37);`,
        `parseInt.call(null, str, 10);`,
        `Number["parseInt"]["call"](null, str, 16);`,
        `globalThis.parseInt.apply(null, [str, 2]);`,
        `parseInt.apply(null, args);`,
        `parseInt.call(...args);`,
        `parseInt.call(null, ...args);`,
        `parseInt.apply(null, [...args]);`,
        `parseInt.apply(null, [str, ...args]);`,
        `parseInt[call](null, str);`,
        `Number[parseInt](str);`,
        `(0, parseInt)(str, 10);`,
        `Number[\`parseInt\`](str, 10);`,
        `Number[\`parse\${suffix}\`](str);`,
        `Number.parseInt(str, 10);`,
        `Number["parseInt"](str, 10);`,
        `globalThis.parseInt(str, 10);`,
        `globalThis["parseInt"](str, 10);`,
        `window.parseInt(str, 10);`,
        `window["parseInt"](str, 10);`,
        `global.parseInt(str, 10);`,
        `global["parseInt"](str, 10);`,
        // Non-literal identifier radix is accepted (cannot be statically verified but is not a known-bad literal)
        `parseInt(str, base);`,
        `Number.parseInt(str, radix);`,
      ],
      invalid: [],
    });
  });

  it("valid: non-parseInt calls are not flagged", () => {
    cjsRuleTester.run("require-parseInt-radix", requireParseIntRadixRule, {
      valid: [`foo.parseInt(x);`, `parseFloat(x);`],
      invalid: [],
    });
  });

  it("valid: aliased and destructured bindings remain out of scope", () => {
    esmRuleTester.run("require-parseInt-radix", requireParseIntRadixRule, {
      valid: [
        `const p = parseInt; p(value);`,
        `const { parseInt } = Number; parseInt(value);`,
        `const globalThis = { parseInt(value) { return value; } }; globalThis.parseInt(value);`,
        `const window = { parseInt(value) { return value; } }; window["parseInt"](value);`,
        `const global = { parseInt(value) { return value; } }; global.parseInt(value);`,
        `function f(undefined) { parseInt(str, undefined); }`,
        `const NaN = 10; parseInt(str, NaN);`,
        `function f(Infinity) { parseInt(str, Infinity); parseInt(str, -Infinity); }`,
        `function f(Number) { parseInt(str, Number.NaN); parseInt(str, Number.POSITIVE_INFINITY); parseInt(str, Number.NEGATIVE_INFINITY); }`,
        `function f(Number) { parseInt(str, Number?.NaN); }`,
        `parseInt(str, Number?.[radix]);`,
        `parseInt(str, globalThis.Number.NaN);`,
        `parseInt(str, window.Number.POSITIVE_INFINITY);`,
        `parseInt(str, global.Number.NEGATIVE_INFINITY);`,
        `function f(globalThis) { parseInt(str, globalThis.Number.NaN); }`,
        `parseInt?.(str, 10);`,
        `Number?.parseInt(str, 10);`,
        `self.parseInt(str);`,
        `function f(parseInt) { (0, parseInt)(str); }`,
        `function f(Number) { (0, Number[\`parseInt\`])(str); }`,
        `function f(parseInt) { parseInt.call(null, str); }`,
        `function f(Number) { Number.parseInt.apply(null, [str]); }`,
      ],
      invalid: [],
    });
  });

  it("invalid: global parseInt without radix is flagged", () => {
    cjsRuleTester.run("require-parseInt-radix", requireParseIntRadixRule, {
      valid: [],
      invalid: [
        {
          code: `parseInt(str);`,
          errors: [{ messageId: "requireRadix", suggestions: [{ messageId: "addRadix10", output: `parseInt(str, 10);` }] }],
        },
        {
          code: `parseInt?.(str);`,
          errors: [{ messageId: "requireRadix", suggestions: [{ messageId: "addRadix10", output: `parseInt?.(str, 10);` }] }],
        },
        {
          code: `Number?.parseInt(str);`,
          errors: [{ messageId: "requireRadix", suggestions: [{ messageId: "addRadix10", output: `Number?.parseInt(str, 10);` }] }],
        },
        {
          code: `parseInt(str.trim());`,
          errors: [{ messageId: "requireRadix", suggestions: [{ messageId: "addRadix10", output: `parseInt(str.trim(), 10);` }] }],
        },
        {
          code: `parseInt((a || b));`,
          errors: [{ messageId: "requireRadix", suggestions: [{ messageId: "addRadix10", output: `parseInt((a || b), 10);` }] }],
        },
        {
          code: `async function f() { parseInt((await x)); }`,
          errors: [{ messageId: "requireRadix", suggestions: [{ messageId: "addRadix10", output: `async function f() { parseInt((await x), 10); }` }] }],
        },
        {
          code: `parseInt(str,);`,
          errors: [{ messageId: "requireRadix", suggestions: [{ messageId: "addRadix10", output: `parseInt(str, 10,);` }] }],
        },
        {
          code: `parseInt((str),);`,
          errors: [{ messageId: "requireRadix", suggestions: [{ messageId: "addRadix10", output: `parseInt((str), 10,);` }] }],
        },
      ],
    });
  });

  it("invalid: Number.parseInt without radix is flagged (direct and computed access)", () => {
    cjsRuleTester.run("require-parseInt-radix", requireParseIntRadixRule, {
      valid: [],
      invalid: [
        {
          code: `Number.parseInt(str);`,
          errors: [{ messageId: "requireRadix", suggestions: [{ messageId: "addRadix10", output: `Number.parseInt(str, 10);` }] }],
        },
        {
          code: `Number.parseInt((x));`,
          errors: [{ messageId: "requireRadix", suggestions: [{ messageId: "addRadix10", output: `Number.parseInt((x), 10);` }] }],
        },
        {
          code: `Number["parseInt"](value);`,
          errors: [{ messageId: "requireRadix", suggestions: [{ messageId: "addRadix10", output: `Number["parseInt"](value, 10);` }] }],
        },
      ],
    });
  });

  it("invalid: global-object parseInt access without radix is flagged", () => {
    cjsRuleTester.run("require-parseInt-radix", requireParseIntRadixRule, {
      valid: [],
      invalid: [
        {
          code: `globalThis.parseInt(value);`,
          errors: [{ messageId: "requireRadix", suggestions: [{ messageId: "addRadix10", output: `globalThis.parseInt(value, 10);` }] }],
        },
        {
          code: `globalThis["parseInt"](value);`,
          errors: [{ messageId: "requireRadix", suggestions: [{ messageId: "addRadix10", output: `globalThis["parseInt"](value, 10);` }] }],
        },
        {
          code: `window.parseInt(value);`,
          errors: [{ messageId: "requireRadix", suggestions: [{ messageId: "addRadix10", output: `window.parseInt(value, 10);` }] }],
        },
        {
          code: `window["parseInt"](value);`,
          errors: [{ messageId: "requireRadix", suggestions: [{ messageId: "addRadix10", output: `window["parseInt"](value, 10);` }] }],
        },
        {
          code: `global.parseInt(value);`,
          errors: [{ messageId: "requireRadix", suggestions: [{ messageId: "addRadix10", output: `global.parseInt(value, 10);` }] }],
        },
        {
          code: `global["parseInt"](value);`,
          errors: [{ messageId: "requireRadix", suggestions: [{ messageId: "addRadix10", output: `global["parseInt"](value, 10);` }] }],
        },
      ],
    });
  });

  it("suggestion: inserts ', 10' for single-argument parseInt calls", () => {
    cjsRuleTester.run("require-parseInt-radix", requireParseIntRadixRule, {
      valid: [],
      invalid: [
        {
          code: `parseInt(str);`,
          errors: [
            {
              messageId: "requireRadix",
              suggestions: [{ messageId: "addRadix10", output: `parseInt(str, 10);` }],
            },
          ],
        },
        {
          code: `Number.parseInt(value);`,
          errors: [
            {
              messageId: "requireRadix",
              suggestions: [{ messageId: "addRadix10", output: `Number.parseInt(value, 10);` }],
            },
          ],
        },
        {
          code: `globalThis["parseInt"](value);`,
          errors: [
            {
              messageId: "requireRadix",
              suggestions: [{ messageId: "addRadix10", output: `globalThis["parseInt"](value, 10);` }],
            },
          ],
        },
      ],
    });
  });

  it("invalid: radix 0 is rejected (spec-equivalent to no radix)", () => {
    cjsRuleTester.run("require-parseInt-radix", requireParseIntRadixRule, {
      valid: [],
      invalid: [
        {
          code: `parseInt(str, 0);`,
          errors: [{ messageId: "invalidRadix", suggestions: [{ messageId: "addRadix10", output: `parseInt(str, 10);` }] }],
        },
        {
          code: `Number.parseInt(str, 0);`,
          errors: [{ messageId: "invalidRadix", suggestions: [{ messageId: "addRadix10", output: `Number.parseInt(str, 10);` }] }],
        },
        {
          code: `globalThis.parseInt(str, 0);`,
          errors: [{ messageId: "invalidRadix", suggestions: [{ messageId: "addRadix10", output: `globalThis.parseInt(str, 10);` }] }],
        },
        {
          code: `window["parseInt"](str, 0);`,
          errors: [{ messageId: "invalidRadix", suggestions: [{ messageId: "addRadix10", output: `window["parseInt"](str, 10);` }] }],
        },
        {
          code: `global.parseInt(str, 0);`,
          errors: [{ messageId: "invalidRadix", suggestions: [{ messageId: "addRadix10", output: `global.parseInt(str, 10);` }] }],
        },
      ],
    });
  });

  it("invalid: static radices use ToInt32 and suggestions replace the radix", () => {
    const radices = ["", "false", `"0"`, "1", "37", "-1", "0x0", "0.5", "void 0", "true", '"foo"', "2 ** 32", "1 + 0", "1n"];
    cjsRuleTester.run("require-parseInt-radix", requireParseIntRadixRule, {
      valid: [],
      invalid: radices.map(radix => {
        const expression = radix === "" ? `""` : radix;
        return {
          code: `parseInt(str, ${expression});`,
          errors: [{ messageId: "invalidRadix", suggestions: [{ messageId: "addRadix10", output: `parseInt(str, 10);` }] }],
        };
      }),
    });
  });

  it("invalid: template properties and sequence callees are recognized", () => {
    cjsRuleTester.run("require-parseInt-radix", requireParseIntRadixRule, {
      valid: [],
      invalid: [
        {
          code: `Number[\`parseInt\`](str);`,
          errors: [{ messageId: "requireRadix", suggestions: [{ messageId: "addRadix10", output: `Number[\`parseInt\`](str, 10);` }] }],
        },
        {
          code: `(0, parseInt)(str);`,
          errors: [{ messageId: "requireRadix", suggestions: [{ messageId: "addRadix10", output: `(0, parseInt)(str, 10);` }] }],
        },
        {
          code: `(0, Number[\`parseInt\`])(str, 37);`,
          errors: [{ messageId: "invalidRadix", suggestions: [{ messageId: "addRadix10", output: `(0, Number[\`parseInt\`])(str, 10);` }] }],
        },
      ],
    });
  });

  it("invalid: radix undefined is rejected (equivalent to no radix)", () => {
    cjsRuleTester.run("require-parseInt-radix", requireParseIntRadixRule, {
      valid: [],
      invalid: [
        {
          code: `parseInt(str, undefined);`,
          errors: [{ messageId: "invalidRadix", suggestions: [{ messageId: "addRadix10", output: `parseInt(str, 10);` }] }],
        },
        {
          code: `Number.parseInt(str, undefined);`,
          errors: [{ messageId: "invalidRadix", suggestions: [{ messageId: "addRadix10", output: `Number.parseInt(str, 10);` }] }],
        },
        {
          code: `globalThis.parseInt(str, undefined);`,
          errors: [{ messageId: "invalidRadix", suggestions: [{ messageId: "addRadix10", output: `globalThis.parseInt(str, 10);` }] }],
        },
        {
          code: `window["parseInt"](str, undefined);`,
          errors: [{ messageId: "invalidRadix", suggestions: [{ messageId: "addRadix10", output: `window["parseInt"](str, 10);` }] }],
        },
        {
          code: `global.parseInt(str, undefined);`,
          errors: [{ messageId: "invalidRadix", suggestions: [{ messageId: "addRadix10", output: `global.parseInt(str, 10);` }] }],
        },
      ],
    });
  });

  it("invalid: radix null is rejected (equivalent to no radix)", () => {
    cjsRuleTester.run("require-parseInt-radix", requireParseIntRadixRule, {
      valid: [],
      invalid: [
        {
          code: `parseInt(str, null);`,
          errors: [{ messageId: "invalidRadix", suggestions: [{ messageId: "addRadix10", output: `parseInt(str, 10);` }] }],
        },
        {
          code: `Number.parseInt(str, null);`,
          errors: [{ messageId: "invalidRadix", suggestions: [{ messageId: "addRadix10", output: `Number.parseInt(str, 10);` }] }],
        },
        {
          code: `globalThis.parseInt(str, null);`,
          errors: [{ messageId: "invalidRadix", suggestions: [{ messageId: "addRadix10", output: `globalThis.parseInt(str, 10);` }] }],
        },
        {
          code: `window["parseInt"](str, null);`,
          errors: [{ messageId: "invalidRadix", suggestions: [{ messageId: "addRadix10", output: `window["parseInt"](str, 10);` }] }],
        },
        {
          code: `global.parseInt(str, null);`,
          errors: [{ messageId: "invalidRadix", suggestions: [{ messageId: "addRadix10", output: `global.parseInt(str, 10);` }] }],
        },
      ],
    });
  });

  it("invalid: global NaN radix is rejected (equivalent to no radix)", () => {
    cjsRuleTester.run("require-parseInt-radix", requireParseIntRadixRule, {
      valid: [],
      invalid: [
        {
          code: `parseInt(str, NaN);`,
          errors: [{ messageId: "invalidRadix", suggestions: [{ messageId: "addRadix10", output: `parseInt(str, 10);` }] }],
        },
        {
          code: `Number.parseInt(str, NaN);`,
          errors: [{ messageId: "invalidRadix", suggestions: [{ messageId: "addRadix10", output: `Number.parseInt(str, 10);` }] }],
        },
        {
          code: `globalThis.parseInt(str, NaN);`,
          errors: [{ messageId: "invalidRadix", suggestions: [{ messageId: "addRadix10", output: `globalThis.parseInt(str, 10);` }] }],
        },
        {
          code: `window["parseInt"](str, NaN);`,
          errors: [{ messageId: "invalidRadix", suggestions: [{ messageId: "addRadix10", output: `window["parseInt"](str, 10);` }] }],
        },
        {
          code: `global.parseInt(str, NaN);`,
          errors: [{ messageId: "invalidRadix", suggestions: [{ messageId: "addRadix10", output: `global.parseInt(str, 10);` }] }],
        },
      ],
    });
  });

  it("reports the class of invalid radix values", () => {
    cjsRuleTester.run("require-parseInt-radix", requireParseIntRadixRule, {
      valid: [],
      invalid: [
        {
          code: `parseInt(str, undefined);`,
          errors: [{ messageId: "invalidRadix", data: { radix: "undefined", reason: "the value causes implicit base detection" }, suggestions: [{ messageId: "addRadix10", output: `parseInt(str, 10);` }] }],
        },
        { code: `parseInt(str, NaN);`, errors: [{ messageId: "invalidRadix", data: { radix: "NaN", reason: "the value causes implicit base detection" }, suggestions: [{ messageId: "addRadix10", output: `parseInt(str, 10);` }] }] },
        { code: `parseInt(str, 37);`, errors: [{ messageId: "invalidRadix", data: { radix: "37", reason: "the value is outside the range 2..36" }, suggestions: [{ messageId: "addRadix10", output: `parseInt(str, 10);` }] }] },
        { code: `parseInt(str, 10n);`, errors: [{ messageId: "invalidRadix", data: { radix: "10n", reason: "BigInt is not coercible to a number" }, suggestions: [{ messageId: "addRadix10", output: `parseInt(str, 10);` }] }] },
      ],
    });
  });

  it("rejects unshadowed non-finite radices", () => {
    const radices = [
      "Infinity",
      "-Infinity",
      "+Infinity",
      "Number.NaN",
      "Number.POSITIVE_INFINITY",
      "Number.NEGATIVE_INFINITY",
      'Number["NaN"]',
      "Number[`POSITIVE_INFINITY`]",
      "-Number.NEGATIVE_INFINITY",
      "Number?.NaN",
      "Number?.POSITIVE_INFINITY",
      "Number?.NEGATIVE_INFINITY",
      'Number?.["NaN"]',
      "-Number?.NaN",
      "(Number?.NaN) + 1",
    ];
    cjsRuleTester.run("require-parseInt-radix", requireParseIntRadixRule, {
      valid: [],
      invalid: radices.map(radix => ({
        code: `parseInt(str, ${radix});`,
        errors: [{ messageId: "invalidRadix", data: { radix, reason: "the value causes implicit base detection" }, suggestions: [{ messageId: "addRadix10", output: `parseInt(str, 10);` }] }],
      })),
    });
  });

  it("inspects call and apply argument lists and suggests the radix in the right place", () => {
    cjsRuleTester.run("require-parseInt-radix", requireParseIntRadixRule, {
      valid: [],
      invalid: [
        {
          code: `parseInt.call(null, str);`,
          errors: [{ messageId: "requireRadix", suggestions: [{ messageId: "addRadix10", output: `parseInt.call(null, str, 10);` }] }],
        },
        {
          code: `Number["parseInt"]["call"](null, str, 0);`,
          errors: [{ messageId: "invalidRadix", suggestions: [{ messageId: "addRadix10", output: `Number["parseInt"]["call"](null, str, 10);` }] }],
        },
        {
          code: `globalThis.parseInt.apply(null, [str]);`,
          errors: [{ messageId: "requireRadix", suggestions: [{ messageId: "addRadix10", output: `globalThis.parseInt.apply(null, [str, 10]);` }] }],
        },
        {
          code: `window.parseInt.apply(null, [str, 37]);`,
          errors: [{ messageId: "invalidRadix", suggestions: [{ messageId: "addRadix10", output: `window.parseInt.apply(null, [str, 10]);` }] }],
        },
        {
          code: `global.parseInt.apply(null, [str,,]);`,
          errors: [{ messageId: "invalidRadix", suggestions: [{ messageId: "addRadix10", output: `global.parseInt.apply(null, [str, 10,]);` }] }],
        },
        {
          code: `parseInt.apply(null, [(str),,]);`,
          errors: [{ messageId: "invalidRadix", suggestions: [{ messageId: "addRadix10", output: `parseInt.apply(null, [(str), 10,]);` }] }],
        },
        {
          code: `parseInt.apply(null, [(str),]);`,
          errors: [{ messageId: "requireRadix", suggestions: [{ messageId: "addRadix10", output: `parseInt.apply(null, [(str), 10,]);` }] }],
        },
        {
          code: `parseInt.apply(null, [,,]);`,
          errors: [{ messageId: "invalidRadix", suggestions: [{ messageId: "addRadix10", output: `parseInt.apply(null, [, 10,]);` }] }],
        },
      ],
    });
  });

  it("no broken fix for spread-element first argument", () => {
    cjsRuleTester.run("require-parseInt-radix", requireParseIntRadixRule, {
      valid: [],
      invalid: [
        {
          // Spread as the only argument: no suggestion should be offered
          code: `parseInt(...args);`,
          errors: [{ messageId: "requireRadix", suggestions: [] }],
        },
        {
          code: `Number.parseInt(...args);`,
          errors: [{ messageId: "requireRadix", suggestions: [] }],
        },
        {
          code: `globalThis.parseInt(...args);`,
          errors: [{ messageId: "requireRadix", suggestions: [] }],
        },
      ],
    });
  });
});
