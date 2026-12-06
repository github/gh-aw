import { RuleTester } from "eslint";
import * as tsParser from "@typescript-eslint/parser";
import { describe, expect, it } from "vitest";
import { requireNanCheckAfterSplitIndexParseRule } from "./require-nan-check-after-split-index-parse";

const cjsRuleTester = new RuleTester({
  languageOptions: {
    ecmaVersion: 2022,
    sourceType: "commonjs",
  },
});

describe("require-nan-check-after-split-index-parse", () => {
  it("uses the correct docs URL", () => {
    expect(requireNanCheckAfterSplitIndexParseRule.meta.docs.url).toBe("https://github.com/github/gh-aw/tree/main/eslint-factory#require-nan-check-after-split-index-parse");
  });

  it("valid: parseInt from split(...)[index] validated with Number.isNaN", () => {
    cjsRuleTester.run("require-nan-check-after-split-index-parse", requireNanCheckAfterSplitIndexParseRule, {
      valid: [`const discussionNumber = parseInt(endpoint.split(":")[1], 10); if (Number.isNaN(discussionNumber)) throw new Error("invalid");`],
      invalid: [],
    });
  });

  it("valid: parseInt from split(...)[index] validated with global isNaN", () => {
    cjsRuleTester.run("require-nan-check-after-split-index-parse", requireNanCheckAfterSplitIndexParseRule, {
      valid: [`const discussionNumber = parseInt(endpoint.split(":")[1], 10); if (isNaN(discussionNumber)) throw new Error("invalid");`],
      invalid: [],
    });
  });

  it("valid: Number.parseInt from split(...)[index] validated with Number.isNaN", () => {
    cjsRuleTester.run("require-nan-check-after-split-index-parse", requireNanCheckAfterSplitIndexParseRule, {
      valid: [`const discussionNumber = Number.parseInt(endpoint.split(":")[1], 10); if (Number.isNaN(discussionNumber)) throw new Error("invalid");`],
      invalid: [],
    });
  });

  it("valid: truthiness guard on parsed value", () => {
    cjsRuleTester.run("require-nan-check-after-split-index-parse", requireNanCheckAfterSplitIndexParseRule, {
      valid: [`const discussionNumber = parseInt(endpoint.split(":")[1], 10); if (!discussionNumber) throw new Error("invalid");`],
      invalid: [],
    });
  });

  it("valid: parseInt not from split(...)[index] is not flagged", () => {
    cjsRuleTester.run("require-nan-check-after-split-index-parse", requireNanCheckAfterSplitIndexParseRule, {
      valid: [`const count = parseInt(rawValue, 10); doSomething(count);`],
      invalid: [],
    });
  });

  it("invalid: parseInt from split(...)[index] without NaN check", () => {
    cjsRuleTester.run("require-nan-check-after-split-index-parse", requireNanCheckAfterSplitIndexParseRule, {
      valid: [],
      invalid: [
        {
          code: `const discussionNumber = parseInt(endpoint.split(":")[1], 10); getDiscussionNodeId(owner, repo, discussionNumber);`,
          errors: [{ messageId: "requireNaNCheck", suggestions: 1 }],
        },
      ],
    });
  });

  it("invalid: Number.parseInt from split(...)[index] without NaN check", () => {
    cjsRuleTester.run("require-nan-check-after-split-index-parse", requireNanCheckAfterSplitIndexParseRule, {
      valid: [],
      invalid: [
        {
          code: `const discussionNumber = Number.parseInt(endpoint.split(":")[1], 10); getDiscussionNodeId(owner, repo, discussionNumber);`,
          errors: [{ messageId: "requireNaNCheck", suggestions: 1 }],
        },
      ],
    });
  });

  it("invalid: parseFloat from split(...)[index] without NaN check", () => {
    cjsRuleTester.run("require-nan-check-after-split-index-parse", requireNanCheckAfterSplitIndexParseRule, {
      valid: [],
      invalid: [
        {
          code: `const version = parseFloat(tag.split("v")[1]); doSomething(version);`,
          errors: [{ messageId: "requireNaNCheck", suggestions: 1 }],
        },
      ],
    });
  });

  it("invalid: parseInt from split-index accesses on both ternary branches without NaN check", () => {
    cjsRuleTester.run("require-nan-check-after-split-index-parse", requireNanCheckAfterSplitIndexParseRule, {
      valid: [],
      invalid: [
        {
          code: `const port = parseInt(useFallback ? fallbackEndpoint.split(":")[1] : endpoint.split(":")[1], 10); use(port);`,
          errors: [{ messageId: "requireNaNCheck", suggestions: 1 }],
        },
      ],
    });
  });

  it("invalid: parseInt from split-index accesses on both logical operands without NaN check", () => {
    cjsRuleTester.run("require-nan-check-after-split-index-parse", requireNanCheckAfterSplitIndexParseRule, {
      valid: [],
      invalid: [
        {
          code: `const port = parseInt(endpoint.split(":")[1] || alternateEndpoint.split(":")[1], 10); use(port);`,
          errors: [{ messageId: "requireNaNCheck", suggestions: 1 }],
        },
      ],
    });
  });

  it("invalid: parseInt from a split-index access with a non-split fallback without NaN check", () => {
    cjsRuleTester.run("require-nan-check-after-split-index-parse", requireNanCheckAfterSplitIndexParseRule, {
      valid: [],
      invalid: [
        {
          code: `const port = parseInt(endpoint.split(":")[1] ?? fallbackPort, 10); use(port);`,
          errors: [{ messageId: "requireNaNCheck", suggestions: 1 }],
        },
      ],
    });
  });

  it("invalid: same-named variable validated in one scope does not suppress an unvalidated occurrence in another scope", () => {
    cjsRuleTester.run("require-nan-check-after-split-index-parse", requireNanCheckAfterSplitIndexParseRule, {
      valid: [],
      invalid: [
        {
          code: `
function a() {
  const discussionNumber = parseInt(endpoint.split(":")[1], 10);
  if (!discussionNumber) throw new Error("invalid");
  return discussionNumber;
}
function b() {
  const discussionNumber = parseInt(endpoint.split(":")[1], 10);
  return getDiscussionNodeId(owner, repo, discussionNumber);
}
          `.trim(),
          errors: [{ messageId: "requireNaNCheck", suggestions: 1 }],
        },
      ],
    });
  });

  it("valid: locally shadowed parseInt is not treated as the global parser", () => {
    cjsRuleTester.run("require-nan-check-after-split-index-parse", requireNanCheckAfterSplitIndexParseRule, {
      valid: [`function parseInt(x) { return x; } const discussionNumber = parseInt(endpoint.split(":")[1]); getDiscussionNodeId(owner, repo, discussionNumber);`],
      invalid: [],
    });
  });

  it("valid: locally shadowed Number is not treated as the global Number", () => {
    cjsRuleTester.run("require-nan-check-after-split-index-parse", requireNanCheckAfterSplitIndexParseRule, {
      valid: [`function outer(Number) { const discussionNumber = Number.parseInt(endpoint.split(":")[1], 10); getDiscussionNodeId(owner, repo, discussionNumber); }`],
      invalid: [],
    });
  });

  it("invalid: locally shadowed isNaN does not count as validation", () => {
    cjsRuleTester.run("require-nan-check-after-split-index-parse", requireNanCheckAfterSplitIndexParseRule, {
      valid: [],
      invalid: [
        {
          code: `function isNaN(x) { return false; } const discussionNumber = parseInt(endpoint.split(":")[1], 10); if (isNaN(discussionNumber)) throw new Error("invalid"); getDiscussionNodeId(owner, repo, discussionNumber);`,
          errors: [{ messageId: "requireNaNCheck", suggestions: 1 }],
        },
      ],
    });
  });

  it("invalid: locally shadowed Number.isNaN does not count as validation", () => {
    cjsRuleTester.run("require-nan-check-after-split-index-parse", requireNanCheckAfterSplitIndexParseRule, {
      valid: [],
      invalid: [
        {
          code: `function outer(Number) { const discussionNumber = parseInt(endpoint.split(":")[1], 10); if (Number.isNaN(discussionNumber)) throw new Error("invalid"); getDiscussionNodeId(owner, repo, discussionNumber); }`,
          errors: [{ messageId: "requireNaNCheck" }],
        },
      ],
    });
  });

  it("invalid: multiple unvalidated split-index parse declarations are each reported", () => {
    cjsRuleTester.run("require-nan-check-after-split-index-parse", requireNanCheckAfterSplitIndexParseRule, {
      valid: [],
      invalid: [
        {
          code: `const a = parseInt(x.split(":")[1], 10); const b = parseInt(y.split(":")[1], 10); use(a, b);`,
          errors: [
            { messageId: "requireNaNCheck", suggestions: 1 },
            { messageId: "requireNaNCheck", suggestions: 1 },
          ],
        },
      ],
    });
  });

  it("recognizes guards only on paths that exclude NaN", () => {
    const declaration = `const n = parseInt(endpoint.split(":")[1], 10);`;
    cjsRuleTester.run("require-nan-check-after-split-index-parse", requireNanCheckAfterSplitIndexParseRule, {
      valid: [
        `${declaration} if (!Number.isInteger(n)) throw Error(); use(n);`,
        `${declaration} if (!Number.isSafeInteger(n)) returnValue(); else use(n);`,
        `${declaration} if (!n || n < 1) throw Error(); use(n);`,
        `${declaration} if (Number.isNaN(n) || n < 0) throw Error(); use(n);`,
        `${declaration} if (Number.isFinite(n) && n > 0) use(n);`,
        `${declaration} if (n !== n) throw Error(); use(n);`,
        `${declaration} if (n === n) use(n);`,
        `${declaration} if (n < 0 || n > max) use(n);`,
        `${declaration} const value = n || fallback; use(value);`,
        `${declaration} const value = Number.isNaN(n) ? fallback : n; use(value);`,
        `${declaration} Number.isFinite(n) && use(n);`,
        `const assert = require("node:assert"); ${declaration} assert(Number.isInteger(n)); use(n);`,
        `${declaration} if (Number.isNaN(n) === true) throw Error(); use(n);`,
        `${declaration} if (false === Number.isNaN(n)) use(n);`,
        `${declaration} if (!Number.isNaN(n)) use(n);`,
        `${declaration} { if (Number.isNaN(n)) throw Error(); use(n); }`,
        `${declaration} function f() { if (Number.isNaN(n)) throw Error(); use(n); }`,
      ],
      invalid: [
        `isNaN(n); var n = parseInt(endpoint.split(":")[1], 10); use(n);`,
        `${declaration} isNaN(n); use(n);`,
        `${declaration} use(n); if (Number.isNaN(n)) throw Error();`,
        `${declaration} if (flag) { if (Number.isNaN(n)) throw Error(); } use(n);`,
        `${declaration} function check() { if (Number.isNaN(n)) throw Error(); } use(n);`,
        `${declaration} if (n) use(n); else use(n);`,
        `${declaration} if (!n) use(n);`,
        `${declaration} if (n < 0 || n > max) throw Error(); use(n);`,
        `${declaration} const value = n ?? fallback; use(value);`,
        `${declaration} const value = n || fallback; use(n);`,
        `${declaration} if (Number.isNaN(n)) use(n);`,
        `${declaration} if (Number.isFinite(n) || flag) use(n);`,
        `${declaration} if (flag && Number.isNaN(n)) throw Error(); use(n);`,
        `${declaration} if (n === 1 || flag) use(n);`,
        `${declaration} assert(Number.isNaN(n)); use(n);`,
        `${declaration} if (n === false) throw Error(); use(n);`,
        `${declaration} if (n == false) throw Error(); use(n);`,
        `const { assert } = console; ${declaration} assert(!Number.isNaN(n)); use(n);`,
        `let assert = require("assert"); assert = other; ${declaration} assert(!Number.isNaN(n)); use(n);`,
        `${declaration} if (Number.isNaN(n)) throw Error(); function f() { use(n); }`,
        `let n = parseInt(endpoint.split(":")[1], 10); if (Number.isNaN(n)) throw Error(); n = NaN; use(n);`,
      ].map(code => ({ code, errors: [{ messageId: "requireNaNCheck", suggestions: 1 }] })),
    });
  });

  it("tracks split aliases, element selection, coercions, and assignments", () => {
    cjsRuleTester.run("require-nan-check-after-split-index-parse", requireNanCheckAfterSplitIndexParseRule, {
      valid: [
        `const parts = entry.split(":"); const n = parseInt(parts[1], 10); if (Number.isNaN(n)) throw Error(); use(n);`,
        `const n = Number(entry?.split(":")[1]); if (!Number.isFinite(n)) throw Error(); use(n);`,
        `const n = +entry.split(":").pop(); if (Number.isNaN(n)) throw Error(); use(n);`,
        `const n = Number(entry.split(":").at(-1)); if (Number.isNaN(n)) throw Error(); use(n);`,
        `const [, id] = entry.split(":"); const n = parseInt(id, 10); if (Number.isNaN(n)) throw Error(); use(n);`,
        `const [, id = "1"] = entry.split(":"); const n = parseInt(id, 10); if (Number.isNaN(n)) throw Error(); use(n);`,
        `let n; n = parseInt(entry.split(":")[1], 10); if (Number.isNaN(n)) throw Error(); use(n);`,
        `function f(n) { n = +entry.split(":")[1]; if (Number.isNaN(n)) throw Error(); return n; }`,
        `const parts = entry.split(":"); function f(parts) { const n = Number(parts[1]); use(n); }`,
        `let parts = entry.split(":"); const n = parseInt(parts[1], 10); use(n);`,
        `function f(Number) { const n = Number(entry.split(":")[1]); use(n); }`,
        `const [id] = other; const n = parseInt(id, 10); use(n);`,
      ],
      invalid: [
        `const parts = entry.split(":"); const n = parseInt(parts[1], 10); use(n);`,
        `const n = parseInt(entry?.split(":")[1], 10); use(n);`,
        `const n = parseInt(entry.split(":").pop(), 10); use(n);`,
        `const parts = entry.split(":"); const n = parseInt(parts.at(-1), 10); use(n);`,
        `const [, id] = entry.split(":"); const n = parseInt(id, 10); use(n);`,
        `const [, id = "1"] = entry.split(":"); const n = parseInt(id, 10); use(n);`,
        `const parts = entry.split(":"); const [id] = parts; const n = Number(id); use(n);`,
        `const n = Number(entry.split(":")[1]); use(n);`,
        `const n = +entry.split(":")[1]; use(n);`,
      ]
        .map(code => ({ code, errors: [{ messageId: "requireNaNCheck", suggestions: 1 }] }))
        .concat(
          [
            `let n; n = parseInt(entry.split(":")[1], 10); use(n);`,
            `function f(n) { n = Number(entry.split(":")[1]); return n; }`,
            `let n; if (!Number.isNaN(n)) { n = +entry.split(":")[1]; use(n); }`,
            `let n; n = +entry.split(":")[1]; if (Number.isNaN(n)) throw Error(); n = NaN; use(n);`,
            `let n; use(n = Number(entry.split(":")[1])); if (Number.isNaN(n)) throw Error();`,
            `let n; function send() { use(n); } n = +entry.split(":")[1]; send(); if (Number.isNaN(n)) throw Error();`,
          ].map(code => ({ code, errors: [{ messageId: "requireNaNCheck", suggestions: 0 }] }))
        ),
    });
  });

  it("unwraps TypeScript non-null and optional chain expressions", () => {
    const tsRuleTester = new RuleTester({ languageOptions: { parser: tsParser, ecmaVersion: 2022, sourceType: "module" } });
    tsRuleTester.run("require-nan-check-after-split-index-parse", requireNanCheckAfterSplitIndexParseRule, {
      valid: [`const parts = entry?.split(":")!; const n = Number(parts[1]!); if (Number.isNaN(n)) throw Error(); use(n);`],
      invalid: [`const parts = entry?.split(":")!; const n = Number(parts[1]!); use(n);`, `const n = +(entry?.split(":")[1]!); use(n);`].map(code => ({ code, errors: [{ messageId: "requireNaNCheck", suggestions: 1 }] })),
    });
  });

  it("suggests inserting a NaN check after a standalone declaration", () => {
    cjsRuleTester.run("require-nan-check-after-split-index-parse", requireNanCheckAfterSplitIndexParseRule, {
      valid: [],
      invalid: [
        {
          code: `const n = parseInt(endpoint.split(":")[1], 10); use(n);`,
          errors: [
            {
              messageId: "requireNaNCheck",
              suggestions: [
                {
                  messageId: "insertNaNCheck",
                  output: `const n = parseInt(endpoint.split(":")[1], 10);\nif (Number.isNaN(n)) { throw new Error("Invalid n"); } use(n);`,
                },
              ],
            },
          ],
        },
      ],
    });
  });
});
