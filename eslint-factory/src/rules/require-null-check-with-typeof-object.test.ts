import { RuleTester } from "eslint";
import { describe, expect, it } from "vitest";
import { requireNullCheckWithTypeofObjectRule } from "./require-null-check-with-typeof-object";

const cjsRuleTester = new RuleTester({
  languageOptions: {
    ecmaVersion: 2022,
    sourceType: "commonjs",
  },
});

const messageFor = (subject: string, operator = "===") => `\`typeof ${subject} ${operator} "object"\` is true for null; add \`${subject} !== null\` (or exit early on null).`;

describe("require-null-check-with-typeof-object", () => {
  it("uses the correct docs URL", () => {
    expect(requireNullCheckWithTypeofObjectRule.meta.docs.url).toBe("https://github.com/github/gh-aw/tree/main/eslint-factory#require-null-check-with-typeof-object");
  });

  it("invalid: typeof object checks with no null guard are flagged", () => {
    cjsRuleTester.run("require-null-check-with-typeof-object", requireNullCheckWithTypeofObjectRule, {
      valid: [],
      invalid: [
        {
          code: `const t = typeof value[key] === "object";`,
          errors: [{ message: messageFor("value[key]") }],
        },
        {
          code: `const t = typeof arr[0] === "object";`,
          errors: [{ message: messageFor("arr[0]") }],
        },
        {
          code: `const t = typeof value["key"] === "object";`,
          errors: [{ message: messageFor('value["key"]') }],
        },
        {
          code: `if (typeof value[key].nested === "object") use(value[key].nested);`,
          errors: [{ message: messageFor("value[key].nested"), suggestions: [{ messageId: "addNullCheck", output: `if (value[key].nested !== null && typeof value[key].nested === "object") use(value[key].nested);` }] }],
        },
        {
          code: `function f() { let value = {}; if (value == null) return; value = parse(); return typeof value === "object"; }`,
          errors: [{ message: messageFor("value") }],
        },
        {
          code: `function f(a) { if (a.b == null) return; a = parse(); return typeof a.b === "object"; }`,
          errors: [{ message: messageFor("a.b") }],
        },
        {
          code: `function f(a, key) { if (a[key] == null) return; a = parse(); return typeof a[key] === "object"; }`,
          errors: [{ message: messageFor("a[key]") }],
        },
        {
          code: `function f(value, condition) { if (value == null) return; if (condition) value = parse(); return typeof value === "object"; }`,
          errors: [{ message: messageFor("value") }],
        },
        {
          code: `function f(value) { if (value == null) return; ({ value } = parse()); return typeof value === "object"; }`,
          errors: [{ message: messageFor("value") }],
        },
        {
          code: `function f(value) { if (value == null) return; value++; return typeof value === "object"; }`,
          errors: [{ message: messageFor("value") }],
        },
        {
          code: `function f() { if (value == null) return; value = parse(); return typeof value === "object"; }`,
          errors: [{ message: messageFor("value") }],
        },
        {
          code: `function f(value) { if (value == null) return; (() => { value = null; })(); return typeof value === "object"; }`,
          errors: [{ message: messageFor("value") }],
        },
        {
          code: `function f(value) { if (value == null) return; let result; [value, result = typeof value === "object"] = [null]; return result; }`,
          errors: [{ message: messageFor("value") }],
        },
        ...[`function f(a, key, other) { if (a[key] == null) return; key = other; return typeof a[key] === "object"; }`, `function f(a, key) { if (a[key] == null) return; a[key] = null; return typeof a[key] === "object"; }`].map(code => ({
          code,
          errors: [{ message: messageFor("a[key]") }],
        })),
        {
          code: `function f(a) { if (a.b == null) return; a.b = null; return typeof a.b === "object"; }`,
          errors: [{ message: messageFor("a.b") }],
        },
        {
          code: `function f() { if (this.x == null) return; this.x = null; return typeof this.x === "object"; }`,
          errors: [{ message: messageFor("this.x") }],
        },
        {
          code: `function f(a) { if (a.b == null) return; [a.b] = [null]; return typeof a.b === "object"; }`,
          errors: [{ message: messageFor("a.b") }],
        },
        ...[
          `function f() { if (value == null) return; value = null; { return typeof value === "object"; } }`,
          `function f(value) { if (value == null) return; function reset() { value = null; } reset(); return typeof value === "object"; }`,
          `function f(value) { if (value == null) return; let result; [result = typeof value === "object"] = (value = null, []); }`,
          `function f(value) { if (value == null) return; const [result = typeof value === "object"] = (value = null, []); }`,
          `function f(value) { if (value == null) return; let x = ((() => { value = null; })(), typeof value === "object"); }`,
          `function f(value, items) { if (value == null) return; while (items.length) { const result = typeof value === "object"; use(result); value = next(); } }`,
        ].map(code => ({ code, errors: [{ message: messageFor("value") }] })),
        {
          code: `const ok = typeof value === "object" && f(value) && value !== null;`,
          errors: [{ message: messageFor("value"), suggestions: [{ messageId: "addNullCheck", output: `const ok = value !== null && typeof value === "object" && f(value) && value !== null;` }] }],
        },
        {
          code: `function f(headers) { if (typeof headers === "object") { return Object.values(headers); } }`,
          errors: [
            {
              message: messageFor("headers"),
              suggestions: [
                {
                  messageId: "addNullCheck",
                  output: `function f(headers) { if (headers !== null && typeof headers === "object") { return Object.values(headers); } }`,
                },
              ],
            },
          ],
        },
        {
          code: `if (other && typeof value === "object") use(value);`,
          errors: [
            {
              message: messageFor("value"),
              suggestions: [
                {
                  messageId: "addNullCheck",
                  output: `if (other && value !== null && typeof value === "object") use(value);`,
                },
              ],
            },
          ],
        },
        {
          code: `if (typeof value === "object" || other) use(value);`,
          errors: [{ message: messageFor("value"), suggestions: [] }],
        },
        {
          code: `if (typeof value === "object" && other || fallback) use(value);`,
          errors: [{ message: messageFor("value"), suggestions: [] }],
        },
        {
          code: `if (other && typeof value === "object" && fallback) use(value);`,
          errors: [{ message: messageFor("value"), suggestions: [{ messageId: "addNullCheck", output: `if (other && value !== null && typeof value === "object" && fallback) use(value);` }] }],
        },
        {
          code: `if (typeof value === "object" || other && fallback) use(value);`,
          errors: [{ message: messageFor("value"), suggestions: [] }],
        },
        {
          code: `if ((other || fallback) && typeof value === "object") use(value);`,
          errors: [{ message: messageFor("value"), suggestions: [] }],
        },
        {
          code: `if (!(other || fallback) && typeof value === "object") use(value);`,
          errors: [{ message: messageFor("value"), suggestions: [] }],
        },
        {
          code: `if (!(typeof value === "object" && other) || fallback) use(value);`,
          errors: [{ message: messageFor("value"), suggestions: [] }],
        },
        {
          code: `if (Boolean(typeof value === "object" && other) || fallback) use(value);`,
          errors: [{ message: messageFor("value"), suggestions: [] }],
        },
        {
          code: `if (!(typeof value === "object")) use(value);`,
          errors: [{ message: messageFor("value"), suggestions: [] }],
        },
        {
          code: `if (!(typeof value === "object") && other) use(value);`,
          errors: [{ message: messageFor("value"), suggestions: [] }],
        },
        {
          code: `if (!!(typeof value === "object")) return;`,
          errors: [{ message: messageFor("value"), suggestions: [] }],
        },
        {
          code: `const ok = typeof value === "object" || other;`,
          errors: [{ message: messageFor("value"), suggestions: [] }],
        },
        {
          code: `if (other || typeof value === "object") use(value);`,
          errors: [{ message: messageFor("value"), suggestions: [] }],
        },
        {
          code: `if (typeof a?.b === "object") use(a?.b);`,
          errors: [{ message: messageFor("a?.b"), suggestions: [{ messageId: "addNullCheck", output: `if (a?.b !== null && typeof a?.b === "object") use(a?.b);` }] }],
        },
        {
          code: `if (typeof a?.b === "object" || other) use(a?.b);`,
          errors: [{ message: messageFor("a?.b"), suggestions: [] }],
        },
        {
          code: `if (typeof this.x === "object") use(this.x);`,
          errors: [{ message: messageFor("this.x"), suggestions: [{ messageId: "addNullCheck", output: `if (this.x !== null && typeof this.x === "object") use(this.x);` }] }],
        },
        {
          code: `if (!(typeof value == "object")) return;`,
          errors: [{ message: messageFor("value", "=="), suggestions: [{ messageId: "addNullCheck", output: `if (!((value !== null && typeof value == "object"))) return;` }] }],
        },
        {
          code: `if (!("object" == typeof a?.b)) return;`,
          errors: [{ message: messageFor("a?.b", "=="), suggestions: [{ messageId: "addNullCheck", output: `if (!((a?.b !== null && "object" == typeof a?.b))) return;` }] }],
        },
        {
          code: `const states = typeof result === "object" ? Object.values(result.claims || {}) : [];`,
          errors: [
            {
              message: messageFor("result"),
              suggestions: [
                {
                  messageId: "addNullCheck",
                  output: `const states = result !== null && typeof result === "object" ? Object.values(result.claims || {}) : [];`,
                },
              ],
            },
          ],
        },
        {
          code: `const ok = !!parsed && typeof parsed.counts === "object";`,
          errors: [
            {
              message: messageFor("parsed.counts"),
              suggestions: [
                {
                  messageId: "addNullCheck",
                  output: `const ok = !!parsed && parsed.counts !== null && typeof parsed.counts === "object";`,
                },
              ],
            },
          ],
        },
        {
          code: `if (value !== undefined && typeof value === "object") Object.keys(value);`,
          errors: [
            {
              message: messageFor("value"),
              suggestions: [
                {
                  messageId: "addNullCheck",
                  output: `if (value !== undefined && value !== null && typeof value === "object") Object.keys(value);`,
                },
              ],
            },
          ],
        },
        {
          code: `const isObj = "object" === typeof value;`,
          errors: [{ message: messageFor("value") }],
        },
        {
          code: `function f(value) { if (value !== undefined) return; return typeof value === "object" ? Object.keys(value) : []; }`,
          errors: [
            {
              message: messageFor("value"),
              suggestions: [
                {
                  messageId: "addNullCheck",
                  output: `function f(value) { if (value !== undefined) return; return value !== null && typeof value === "object" ? Object.keys(value) : []; }`,
                },
              ],
            },
          ],
        },
        {
          code: `function f(a, b) { if (b !== null) {} return typeof a === "object"; }`,
          errors: [{ message: messageFor("a") }],
        },
        {
          code: `function f(a) { return typeof a === "object"; } function g(a) { if (a) {} }`,
          errors: [{ message: messageFor("a") }],
        },
        {
          code: `function f(value) { function helper(value) { if (value) return; } if (typeof value === "object") return Object.keys(value); }`,
          errors: [
            {
              message: messageFor("value"),
              suggestions: [
                {
                  messageId: "addNullCheck",
                  output: `function f(value) { function helper(value) { if (value) return; } if (value !== null && typeof value === "object") return Object.keys(value); }`,
                },
              ],
            },
          ],
        },
        {
          code: `function f(value, condition) { const result = condition && value; return typeof value === "object" ? Object.keys(value) : result; }`,
          errors: [
            {
              message: messageFor("value"),
              suggestions: [
                {
                  messageId: "addNullCheck",
                  output: `function f(value, condition) { const result = condition && value; return value !== null && typeof value === "object" ? Object.keys(value) : result; }`,
                },
              ],
            },
          ],
        },
        {
          code: `function f(value) { if (value) log("set"); return typeof value === "object" ? Object.keys(value) : []; }`,
          errors: [
            {
              message: messageFor("value"),
              suggestions: [
                {
                  messageId: "addNullCheck",
                  output: `function f(value) { if (value) log("set"); return value !== null && typeof value === "object" ? Object.keys(value) : []; }`,
                },
              ],
            },
          ],
        },
        {
          code: `if (value == null || typeof value === "object") Object.keys(value);`,
          errors: [{ message: messageFor("value") }],
        },
        {
          code: `function helper(x) { if (x) return; } const ok = typeof x === "object";`,
          errors: [{ message: messageFor("x") }],
        },
        {
          code: `if (value) { value = null; const ok = typeof value === "object"; }`,
          errors: [{ message: messageFor("value") }],
        },
        {
          code: `if (value) { function f(value) { return typeof value === "object"; } }`,
          errors: [{ message: messageFor("value") }],
        },
        {
          code: `function f(value) { if (value == null) return; const fn = () => typeof value === "object"; value = null; return fn; }`,
          errors: [{ message: messageFor("value") }],
        },
        {
          code: `function f(value) { if (value == null) return; function fn() { return typeof value === "object"; } return fn; }`,
          errors: [{ message: messageFor("value") }],
        },
        {
          code: `if (value) { use(value); } else { const ok = typeof value === "object"; }`,
          errors: [{ message: messageFor("value") }],
        },
        {
          code: `while (condition) { if (value == null) break; } const ok = typeof value === "object";`,
          errors: [{ message: messageFor("value") }],
        },
        {
          code: `if (obj.value) { obj.value = null; const ok = typeof obj.value === "object"; }`,
          errors: [{ message: messageFor("obj.value") }],
        },
        {
          code: `function f(value) { if (value) { value = null; return typeof value === "object"; } }`,
          errors: [{ message: messageFor("value") }],
        },
        {
          code: `function f(a, key) { if (a[key] == null) return; key = "other"; { return typeof a[key] === "object"; } }`,
          errors: [{ message: messageFor("a[key]") }],
        },
      ],
    });
  });

  it("valid: null or truthiness guards, and unrelated typeof checks, are accepted", () => {
    cjsRuleTester.run("require-null-check-with-typeof-object", requireNullCheckWithTypeofObjectRule, {
      valid: [
        { code: `const ok = value && typeof value === "object";` },
        { code: `const ok = value !== null && typeof value === "object";` },
        { code: `const ok = typeof value === "object" && value !== null;` },
        { code: `const ok = value != null && typeof value === "object";` },
        { code: `const ok = value[key] != null && typeof value[key] === "object";` },
        { code: `const ok = arr[0] !== null && typeof arr[0] === "object";` },
        { code: `const ok = value["key"] && typeof value["key"] === "object";` },
        { code: `const ok = value[key].nested != null && typeof value[key].nested === "object";` },
        { code: `function f(a, key) { if (a[key] == null) return; return typeof a[key] === "object"; }` },
        { code: `function f(value) { if (value != null) { return typeof value === "object"; } }` },
        { code: `function f(value) { value = parse(); if (value == null) return; return typeof value === "object"; }` },
        { code: `function f(value) { if (value == null) return; value = parse(); if (value == null) return; return typeof value === "object"; }` },
        { code: `function f(value) { if (value == null) return; { let value; value = parse(); } return typeof value === "object"; }` },
        { code: `function f(value, other) { if (value == null) return; other = parse(); return typeof value === "object"; }` },
        { code: `function f(value) { if (value == null) return; value = typeof value === "object" ? value : {}; }` },
        { code: `function f(value) { if (value == null) return; [value = typeof value === "object"] = []; }` },
        { code: `function f(value) { if (value == null) return; function reset() { value = null; } return typeof value === "object"; }` },
        { code: `function f(value) { if (value == null) return; const reset = () => { value = null; }; return typeof value === "object"; }` },
        { code: `function f(value) { if (value == null) return; (() => { value = null; })(typeof value === "object"); }` },
        { code: `function f(value) { if (value == null) return; function reset() { value = null; } reset(typeof value === "object"); }` },
        { code: `function f(value) { if (value == null) return; function reset() { value = null; } const alias = reset; return typeof value === "object"; }` },
        { code: `function f(value) { if (value == null) return; function reset() { value = null; } function later() { reset(); } return typeof value === "object"; }` },
        { code: `function f(value, a) { if (value == null) return; a[typeof value === "object"] = (value = null); }` },
        { code: `function f() { if (this.x == null) return; function reset() { this.x = null; } reset.call({}); return typeof this.x === "object"; }` },
        { code: `function f(a) { if (a.b == null) return; a.c = null; return typeof a.b === "object"; }` },
        { code: `function f(a) { if (a.b == null) return; a.b.c = null; return typeof a.b === "object"; }` },
        { code: `function f(value) { if (value == null) return; (function* () { value = null; })(); return typeof value === "object"; }` },
        { code: `function f(value) { if (value == null) return; for (value of [typeof value === "object"]) {} }` },
        { code: `const ok = typeof value === "object" && value !== undefined && value !== null;` },
        { code: `const ok = value != undefined && typeof value === "object";` },
        { code: `const ok = value !== null && typeof value === "object" && !Array.isArray(value);` },
        { code: `const ok = Boolean(value) && typeof value === "object";` },
        { code: `const ok = !value || typeof value !== "object";` },
        { code: `const ok = value == null || typeof value !== "object";` },
        { code: `const notObj = typeof value != "object";` },
        { code: `const notObj = typeof value !== "object";` },
        { code: `const ok = result?.target && typeof result.target === "object" ? result.target : undefined;` },
        { code: `if (a?.b !== null && typeof a?.b === "object") use(a?.b);` },
        { code: `if (this.x !== null && typeof this.x === "object") use(this.x);` },
        { code: `if (!(value !== null && typeof value == "object")) return;` },
        { code: `function f(headers) { if (headers == null) { return false; } if (typeof headers === "object") { return true; } return false; }` },
        { code: `function f(value) { if (value === null) return 1; return typeof value === "object" ? 2 : 3; }` },
        { code: `function f(value) { if (!value) return 1; if (typeof value === "object") return 2; return 3; }` },
        { code: `function f(obj) { if (obj.value == null) return; return typeof obj.value === "object"; }` },
        { code: `if (value) { if (typeof value === "object") use(value); }` },
        { code: `if (value == null) {} else { const ok = typeof value === "object"; }` },
        { code: `const r = value != null ? (typeof value === "object" ? 1 : 2) : 3;` },
        { code: `const r = value == null ? 3 : typeof value === "object";` },
        { code: `function f(v) { if (v == null) return; return items.map(i => typeof v === "object"); }` },
        { code: `function f(v) { if (v == null) return; return items.map(i => () => typeof v === "object"); }` },
        { code: `if (v == null) throw new Error("x"); const ok = typeof v === "object";` },
        { code: `for (const x of xs) { if (x == null) continue; if (typeof x === "object") use(x); }` },
        { code: `for (const x of xs) { if (x == null) break; if (typeof x === "object") use(x); }` },
        { code: `function f(v) { if (v == null) return; { const ok = typeof v === "object"; } }` },
        { code: `const isString = typeof value === "string";` },
        { code: `const isFn = typeof value === "function";` },
        { code: `const t = typeof value === kind;` },
        { code: `const t = typeof fn() === "object";` },
        { code: `const t = typeof value[getKey()] === "object";` },
      ],
      invalid: [],
    });
  });

  it("accepts program-level exits in modules", () => {
    const moduleRuleTester = new RuleTester({ languageOptions: { ecmaVersion: 2022, sourceType: "module" } });
    moduleRuleTester.run("require-null-check-with-typeof-object", requireNullCheckWithTypeofObjectRule, {
      valid: [{ code: `if (v == null) throw new Error("x"); const ok = typeof v === "object";` }],
      invalid: [],
    });
  });
});
