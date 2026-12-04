import { RuleTester } from "eslint";
import tsParser from "@typescript-eslint/parser";
import { describe, expect, it } from "vitest";
import { noThrowPlainObjectRule } from "./no-throw-plain-object";

const ruleTester = new RuleTester({
  languageOptions: {
    ecmaVersion: 2022,
    sourceType: "commonjs",
  },
});

describe("no-throw-plain-object", () => {
  it("uses the correct docs URL", () => {
    expect(noThrowPlainObjectRule.meta.docs.url).toBe("https://github.com/github/gh-aw/tree/main/eslint-factory#no-throw-plain-object");
  });

  it("hasSuggestions enabled", () => {
    expect(noThrowPlainObjectRule.meta.hasSuggestions).toBe(true);
  });

  it("checks conditional and logical result branches, including parentheses", () => {
    ruleTester.run("no-throw-plain-object", noThrowPlainObjectRule, {
      valid: [
        `throw cond ? new Error("a") : new Error("b");`,
        `throw cond && new Error("x");`,
        `throw err || new Error("x");`,
        `throw err ?? new Error("x");`,
        `throw ({}) && new Error("x");`,
        `throw ({ test: true }) ? new Error("a") : new Error("b");`,
        `throw cond ? { code: -32602, message: "x" } : new Error("b");`,
        `throw err || { code: -32602, message: "x" };`,
      ],
      invalid: [
        `throw cond ? { message: "x" } : new Error("b");`,
        `throw cond ? new Error("a") : { message: "x" };`,
        `throw cond && ({ message: "x" });`,
        `throw err || { message: "x" };`,
        `throw err ?? { message: "x" };`,
        `throw ({ message: "x" }) || err;`,
        `throw ({ message: "x" }) ?? err;`,
        `throw cond ? (err || ({ message: "x" })) : new Error("b");`,
      ].map(code => ({
        code,
        errors: [
          {
            messageId: "noThrowPlainObject",
            suggestions: [{ messageId: "useObjectAssign", output: code.replace('{ message: "x" }', 'new Error("x")') }],
          },
        ],
      })),
    });
  });

  it("reports each unsafe branch independently", () => {
    ruleTester.run("no-throw-plain-object", noThrowPlainObjectRule, {
      valid: [],
      invalid: [
        {
          code: `throw cond ? { message: "a" } : { message: "b" };`,
          errors: [
            {
              messageId: "noThrowPlainObject",
              suggestions: [{ messageId: "useObjectAssign", output: `throw cond ? new Error("a") : { message: "b" };` }],
            },
            {
              messageId: "noThrowPlainObject",
              suggestions: [{ messageId: "useObjectAssign", output: `throw cond ? { message: "a" } : new Error("b");` }],
            },
          ],
        },
      ],
    });
  });

  it("checks TypeScript expression wrappers", () => {
    ruleTester.run("no-throw-plain-object", noThrowPlainObjectRule, {
      valid: [`throw (new Error("x") as unknown);`, `throw ({ code: -32602, message: "x" } as const);`, `Promise.reject(({ code: -32602, message: "x" }) as const);`].map(code => ({ code, languageOptions: { parser: tsParser } })),
      invalid: [
        `throw (({ message: "x" }) as unknown);`,
        `throw ({ message: "x" } as const);`,
        `throw (<unknown>{ message: "x" });`,
        `throw ({ message: "x" }!);`,
        `throw ({ message: "x" } satisfies object);`,
        `throw ({ message: "x" } satisfies { message: "x" });`,
        `throw ((cond ? { message: "x" } : new Error("b")) as unknown);`,
        `throw ((err || { message: "x" }) as const);`,
        `Promise.reject(({ message: "x" } as unknown));`,
        `new Promise((_, reject) => reject(({ message: "x" } as unknown)));`,
      ].map(code => ({
        code,
        languageOptions: { parser: tsParser },
        errors: [{ messageId: "noThrowPlainObject", suggestions: [] }],
      })),
    });
  });

  it("checks Promise.reject and inline executor rejection bindings", () => {
    ruleTester.run("no-throw-plain-object", noThrowPlainObjectRule, {
      valid: [
        `Promise.reject(new Error("x"));`,
        `Promise.reject({ code: -32602, message: "x", data: {} });`,
        `new Promise((_, reject) => reject(new Error("x")));`,
        `new Promise((_, reject) => reject({ code: -32602, message: "x" }));`,
        `new Promise((_, reject) => { function f(reject) { reject({ message: "x" }); } });`,
        `new Promise((_, reject) => { reject = other; reject({ message: "x" }); });`,
        `new Promise((resolve) => resolve({ message: "x" }));`,
        `new Promise(({ reject }) => reject({ message: "x" }));`,
        `new OtherPromise((_, reject) => reject({ message: "x" }));`,
        `function f(Promise) { Promise.reject({ message: "x" }); new Promise((_, reject) => reject({ message: "x" })); }`,
        `const Promise = { reject(x) {} }; Promise.reject({ message: "x" });`,
        `reject({ message: "x" });`,
        `object.reject({ message: "x" });`,
        `Promise.resolve({ message: "x" });`,
        `Promise[method]({ message: "x" });`,
        `Promise.reject();`,
        `Promise.reject(...args);`,
        `new Promise((_, reject) => reject());`,
      ],
      invalid: [
        `Promise.reject({ message: "x" });`,
        `return Promise.reject({ message: "x" });`,
        `Promise["reject"]({ message: "x" });`,
        `Promise.reject(cond ? { message: "x" } : new Error("b"));`,
        `new Promise((_, reject) => reject({ message: "x" }));`,
        `new Promise((resolve, fail) => fail({ message: "x" }));`,
        `new Promise(function(resolve, fail) { fail({ message: "x" }); });`,
        `new Promise((_, reject) => { function nested() { reject({ message: "x" }); } });`,
        `new Promise((_, reject) => reject(err || { message: "x" }));`,
      ].map(code => ({
        code,
        errors: [
          {
            messageId: "noThrowPlainObject",
            suggestions: [{ messageId: "useObjectAssign", output: code.replace('{ message: "x" }', 'new Error("x")') }],
          },
        ],
      })),
    });
  });

  it("resolves const object bindings without suggesting a declaration rewrite", () => {
    ruleTester.run("no-throw-plain-object", noThrowPlainObjectRule, {
      valid: [
        `let e = { message: "x" }; e = new Error("x"); throw e;`,
        `var e = { message: "x" }; throw e;`,
        `const e = new Error("x"); throw e;`,
        `const e = { code: -32602, message: "x" }; throw e;`,
        `const e = { code: -32602, message: "x" }; Promise.reject(e);`,
        `const e = { message: "x" }; function f(e) { throw e; }`,
        `const { e } = source; throw e;`,
        `const e = makeError(); throw e;`,
      ],
      invalid: [`const e = { message: "x" }; throw e;`, `const e = {}; throw cond ? e : new Error("b");`, `const e = {}; Promise.reject(e);`, `const e = {}; new Promise((_, reject) => reject(e));`].map(code => ({
        code,
        errors: [{ messageId: "noThrowPlainObject", type: "Identifier", suggestions: [] }],
      })),
    });
  });

  it("valid: throwing Error instances is allowed", () => {
    ruleTester.run("no-throw-plain-object", noThrowPlainObjectRule, {
      valid: [
        `throw new Error("something went wrong");`,
        `throw new TypeError("bad type");`,
        `throw new RangeError("out of range");`,
        `throw Object.assign(new Error("msg"), { code: -32602 });`,
        `throw err;`,
        `throw error;`,
        `const e = new Error("x"); throw e;`,
        `throw new Error(JSON.stringify({ code: -32602, message: "bad" }));`,
      ],
      invalid: [],
    });
  });

  it("valid: JSON-RPC error shape is exempt (negative code + message + optional data)", () => {
    ruleTester.run("no-throw-plain-object", noThrowPlainObjectRule, {
      valid: [
        // Acceptance-criteria examples — must NOT be flagged
        `throw { code: -32602, message: "Invalid params" };`,
        `throw { code: -(32602), message };`,
        `throw { "code": -32602, "message": msg };`,
        `throw { code: -32603, message: msg };`,
        `throw { code: -32603, message: msg, data: {} };`,
        // Template-literal message (common in mcp_server_core.cjs)
        "throw { code: -32601, message: `Method not found: ${method}` };",
        // Function-call message (common in safe_outputs_handlers.cjs)
        `throw { code: -32602, message: getErrorMessage(error) };`,
      ],
      invalid: [
        // Positive code → not a valid JSON-RPC error code, still flagged
        {
          code: `throw { code: 500, message: "internal" };`,
          errors: [
            {
              message: /JSON-RPC.*negative integer literal.*message.*optional.*data/,
              suggestions: [
                {
                  messageId: "useObjectAssign",
                  output: `throw Object.assign(new Error("internal"), { code: 500 });`,
                },
              ],
            },
          ],
        },
        // Fractional negative code → not a valid JSON-RPC integer code, still flagged
        {
          code: `throw { code: -1.5, message: "fractional" };`,
          errors: [
            {
              messageId: "noThrowPlainObject",
              suggestions: [
                {
                  messageId: "useObjectAssign",
                  output: `throw Object.assign(new Error("fractional"), { code: -1.5 });`,
                },
              ],
            },
          ],
        },
        // Negative zero is not strictly negative, still flagged
        {
          code: `throw { code: -0, message: "zero" };`,
          errors: [
            {
              messageId: "noThrowPlainObject",
              suggestions: [
                {
                  messageId: "useObjectAssign",
                  output: `throw Object.assign(new Error("zero"), { code: -0 });`,
                },
              ],
            },
          ],
        },
        // No message → still flagged
        {
          code: `throw { code: -32602 };`,
          errors: [
            {
              messageId: "noThrowPlainObject",
              suggestions: [
                {
                  messageId: "useObjectAssign",
                  output: `throw Object.assign(new Error(), { code: -32602 });`,
                },
              ],
            },
          ],
        },
        // Extra key beyond code/message/data → still flagged
        {
          code: `throw { code: -32602, message: "oops", extra: "field" };`,
          errors: [
            {
              messageId: "noThrowPlainObject",
              suggestions: [
                {
                  messageId: "useObjectAssign",
                  output: `throw Object.assign(new Error("oops"), { code: -32602, extra: "field" });`,
                },
              ],
            },
          ],
        },
      ],
    });
  });

  it("invalid: throwing a plain object literal is flagged with suggestion", () => {
    ruleTester.run("no-throw-plain-object", noThrowPlainObjectRule, {
      valid: [],
      invalid: [
        {
          code: `throw { message: "not found" };`,
          errors: [
            {
              messageId: "noThrowPlainObject",
              suggestions: [
                {
                  messageId: "useObjectAssign",
                  output: `throw new Error("not found");`,
                },
              ],
            },
          ],
        },
        {
          code: `if (bad) { throw { code: 500, message: "internal" }; }`,
          errors: [
            {
              messageId: "noThrowPlainObject",
              suggestions: [
                {
                  messageId: "useObjectAssign",
                  output: `if (bad) { throw Object.assign(new Error("internal"), { code: 500 }); }`,
                },
              ],
            },
          ],
        },
        {
          code: `function f() { throw {}; }`,
          errors: [
            {
              messageId: "noThrowPlainObject",
              suggestions: [
                {
                  messageId: "useObjectAssign",
                  output: `function f() { throw new Error(); }`,
                },
              ],
            },
          ],
        },
      ],
    });
  });

  it("suggestion: data without code or message is not exempt and uses new Error()", () => {
    ruleTester.run("no-throw-plain-object", noThrowPlainObjectRule, {
      valid: [],
      invalid: [
        {
          code: `throw { data: {} };`,
          errors: [
            {
              messageId: "noThrowPlainObject",
              suggestions: [
                {
                  messageId: "useObjectAssign",
                  output: `throw Object.assign(new Error(), { data: {} });`,
                },
              ],
            },
          ],
        },
      ],
    });
  });

  it("suggestion: a quoted message key and template value are supported", () => {
    ruleTester.run("no-throw-plain-object", noThrowPlainObjectRule, {
      valid: [],
      invalid: [
        {
          code: 'throw { code: 500, "message": `bad ${field}` };',
          errors: [
            {
              messageId: "noThrowPlainObject",
              suggestions: [
                {
                  messageId: "useObjectAssign",
                  output: "throw Object.assign(new Error(`bad ${field}`), { code: 500 });",
                },
              ],
            },
          ],
        },
      ],
    });
  });

  it("reports without suggesting a potentially lossy or reordered rewrite", () => {
    ruleTester.run("no-throw-plain-object", noThrowPlainObjectRule, {
      valid: [],
      invalid: [
        `throw { message };`,
        `throw { code: 500, message };`,
        `throw { message: errObj };`,
        `throw { message: { detail: "bad" } };`,
        `throw { message: undefined };`,
        `throw { message: null };`,
        `throw { message: 42 };`,
        `throw { message: getMessage() };`,
        `throw { message: "one", "message": "two" };`,
        `throw { code: -32602, message: "one", message: "two" };`,
        `throw { message: "bad", __proto__: proto };`,
        `throw { message: "bad", "__proto__": proto };`,
        `throw { __proto__ };`,
        `throw { /* keep this */ };`,
        `throw { message: (/* keep this */ "bad") };`,
        `throw { message: "bad", code: 42 /* keep this */ };`,
        "throw { code: getCode(), message: `bad ${field}` };",
        `const INVALID_PARAMS = -32602; throw { code: INVALID_PARAMS, message };`,
      ].map(code => ({
        code,
        errors: [{ messageId: "noThrowPlainObject", suggestions: [] }],
      })),
    });
  });

  it("valid: JSON-RPC shape with code, message, data is exempt", () => {
    ruleTester.run("no-throw-plain-object", noThrowPlainObjectRule, {
      valid: [`throw { code: -32602, message: "Invalid params", data: { field: "name" } };`],
      invalid: [],
    });
  });

  it("skip suggestion: computed key", () => {
    ruleTester.run("no-throw-plain-object", noThrowPlainObjectRule, {
      valid: [],
      invalid: [
        {
          code: `throw { [key]: "value" };`,
          errors: [
            {
              messageId: "noThrowPlainObject",
              suggestions: [],
            },
          ],
        },
      ],
    });
  });

  it("skip suggestion: spread element", () => {
    ruleTester.run("no-throw-plain-object", noThrowPlainObjectRule, {
      valid: [],
      invalid: [
        {
          code: `throw { ...base, code: 1 };`,
          errors: [
            {
              messageId: "noThrowPlainObject",
              suggestions: [],
            },
          ],
        },
      ],
    });
  });
});
