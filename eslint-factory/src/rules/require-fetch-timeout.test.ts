import { RuleTester } from "eslint";
import { describe, it } from "vitest";
import { requireFetchTimeoutRule } from "./require-fetch-timeout";

const cjsRuleTester = new RuleTester({
  languageOptions: {
    ecmaVersion: 2022,
    sourceType: "commonjs",
  },
});

describe("require-fetch-timeout", () => {
  it("valid: fetch with AbortSignal.timeout", () => {
    cjsRuleTester.run("require-fetch-timeout", requireFetchTimeoutRule, {
      valid: [
        `async function f() { const res = await fetch(url, { signal: AbortSignal.timeout(10000) }); }`,
        `async function f() { const res = await fetch(url, { method: "POST", signal: ac.signal }); }`,
        `async function f() { const res = await globalThis.fetch(url, { signal: AbortSignal.timeout(10000) }); }`,
      ],
      invalid: [],
    });
  });

  it("valid: fetch with spread options or identifier options object (unresolvable statically)", () => {
    cjsRuleTester.run("require-fetch-timeout", requireFetchTimeoutRule, {
      valid: [
        `async function f() { const res = await fetch(url, ...opts); }`,
        `async function f() { const res = await fetch(url, options); }`,
        `async function f() { const res = await fetch(url, { ...baseOptions }); }`,
        `async function f() { const options = { signal }; return fetch(url, options); }`,
        `async function f() { const options = { ...baseOptions }; return fetch(url, options); }`,
        `async function f(options) { return fetch(url, options); }`,
        `async function f() { let options = {}; options = { signal }; return fetch(url, options); }`,
        `async function f() { const options = {}; options.signal = signal; return fetch(url, options); }`,
        `async function f() { const options = {}; configure(options); return fetch(url, options); }`,
        `async function f() { const options = {}; const alias = options; alias.signal = signal; return fetch(url, options); }`,
        `async function f() { const options = {}; await fetch(url, options); return fetch(url, options); }`,
        `async function f() { let options = {}; return fetch(url, options); }`,
        `const options = {}; async function f() { return fetch(url, options); }`,
        `async function f(options) { { const options = { signal }; return fetch(url, options); } }`,
        { code: `import options from "config"; fetch(url, options);`, languageOptions: { sourceType: "module" } },
        { code: `export const options = {}; fetch(url, options);`, languageOptions: { sourceType: "module" } },
      ],
      invalid: [],
    });
  });

  it("valid: non-fetch calls are not flagged", () => {
    cjsRuleTester.run("require-fetch-timeout", requireFetchTimeoutRule, {
      valid: [
        `async function f() { const res = await axios.get(url); }`,
        `function fetch2() { return 1; }`,
        `obj.fetch(url);`,
        `async function f(fetch) { return fetch(url); }`,
        `async function f() { const fetch = (u) => Promise.resolve(u); return fetch(url); }`,
        `function f(globalThis) { return globalThis.fetch(url); }`,
        `function f(global) { const { fetch } = global; return fetch(url); }`,
        `function f() { const globalThis = { other: () => 1 }; const { other: fetch } = globalThis; return fetch(url); }`,
      ],
      invalid: [],
    });
  });

  it("tracks network-backed fetch bindings", () => {
    cjsRuleTester.run("require-fetch-timeout", requireFetchTimeoutRule, {
      valid: [
        `const fetch = require("node-fetch"); fetch(url, { signal });`,
        `const { fetch } = require("undici"); fetch(url, { signal });`,
        `const { fetch } = globalThis; fetch(url, { signal });`,
        `const { fetch } = global; fetch(url, { signal });`,
        `const { fetch = fallback } = globalThis; fetch(url, { signal });`,
        `const globalThis = require("globals"); globalThis.fetch(url, { signal });`,
        { code: `import fetch from "node-fetch"; fetch(url, { signal });`, languageOptions: { sourceType: "module" } },
        { code: `import { fetch } from "undici"; fetch(url, { signal });`, languageOptions: { sourceType: "module" } },
      ],
      invalid: [
        { code: `const fetch = require("node-fetch"); fetch(url);`, errors: [{ messageId: "requireSignal" }] },
        { code: `const fetch = require("undici").fetch; fetch(url);`, errors: [{ messageId: "requireSignal" }] },
        { code: `const { fetch } = require("undici"); fetch(url);`, errors: [{ messageId: "requireSignal" }] },
        { code: `const { fetch } = globalThis; fetch(url);`, errors: [{ messageId: "requireSignal" }] },
        { code: `const { fetch } = global; fetch(url);`, errors: [{ messageId: "requireSignal" }] },
        { code: `const { fetch = fallback } = globalThis; fetch(url);`, errors: [{ messageId: "requireSignal" }] },
        { code: `const globalThis = require("globals"); globalThis.fetch(url);`, errors: [{ messageId: "requireSignal" }] },
        { code: `const global = require("globals"); global.fetch(url);`, errors: [{ messageId: "requireSignal" }] },
        { code: `import fetch from "node-fetch"; fetch(url);`, languageOptions: { sourceType: "module" }, errors: [{ messageId: "requireSignal" }] },
        { code: `import { fetch } from "undici"; fetch(url);`, languageOptions: { sourceType: "module" }, errors: [{ messageId: "requireSignal" }] },
        { code: `import globalThis from "globals"; globalThis.fetch(url);`, languageOptions: { sourceType: "module" }, errors: [{ messageId: "requireSignal" }] },
      ],
    });
  });

  it("evaluates signal properties in order", () => {
    cjsRuleTester.run("require-fetch-timeout", requireFetchTimeoutRule, {
      valid: [
        `fetch(url, { signal: null, ...base });`,
        `fetch(url, { ...base, signal: null, signal });`,
        `fetch(url, { ...base, signal: undefined, ...other });`,
        `fetch(url, { ["signal"]: signal });`,
        `fetch(url, { signal: null, [key]: value });`,
      ],
      invalid: [
        { code: `fetch(url, { ...base, signal: undefined });`, errors: [{ messageId: "requireSignal" }] },
        { code: `fetch(url, { ...base, signal: null });`, errors: [{ messageId: "requireSignal" }] },
        { code: `fetch(url, { signal, signal: null });`, errors: [{ messageId: "requireSignal" }] },
        { code: `fetch(url, { ...base, ["signal"]: void 0 });`, errors: [{ messageId: "requireSignal" }] },
        { code: "fetch(url, { ...base, [`signal`]: null });", errors: [{ messageId: "requireSignal" }] },
        { code: `fetch(url, { [key]: value, signal: null });`, errors: [{ messageId: "requireSignal" }] },
        { code: `const options = { ...base, signal: null }; fetch(url, options);`, errors: [{ messageId: "requireSignal" }] },
      ],
    });
  });

  it("invalid: fetch with no options argument", () => {
    cjsRuleTester.run("require-fetch-timeout", requireFetchTimeoutRule, {
      valid: [],
      invalid: [
        {
          code: `async function f() { const res = await fetch(url); }`,
          errors: [{ messageId: "requireSignal" }],
        },
      ],
    });
  });

  it("invalid: fetch with options object missing signal", () => {
    cjsRuleTester.run("require-fetch-timeout", requireFetchTimeoutRule, {
      valid: [],
      invalid: [
        {
          code: `async function f() { const res = await fetch(url, { method: "POST", headers: { "Content-Type": "application/json" } }); }`,
          errors: [{ messageId: "requireSignal" }],
        },
        {
          code: `async function f() { const res = await fetch(url, { method: "GET" }); }`,
          errors: [{ messageId: "requireSignal" }],
        },
        {
          code: `async function f() { const options = { method: "GET" }; return fetch(url, options); }`,
          errors: [{ messageId: "requireSignal" }],
        },
        {
          code: `async function f() { const options = { signal: undefined }; return globalThis.fetch(url, options); }`,
          errors: [{ messageId: "requireSignal" }],
        },
        {
          code: `async function f() { const options = { signal: null }; return fetch(url, options); }`,
          errors: [{ messageId: "requireSignal" }],
        },
        {
          code: `async function f(options) { { const options = {}; return fetch(url, options); } }`,
          errors: [{ messageId: "requireSignal" }],
        },
        {
          code: `async function f() { const res = await globalThis.fetch(url, { method: "GET" }); }`,
          errors: [{ messageId: "requireSignal" }],
        },
        {
          code: `async function f() { const res = await global["fetch"](url, { method: "GET" }); }`,
          errors: [{ messageId: "requireSignal" }],
        },
        {
          code: `async function f() { const res = await fetch(url, { signal: null }); }`,
          errors: [{ messageId: "requireSignal" }],
        },
        {
          code: `async function f() { const res = await fetch(url, { signal: undefined }); }`,
          errors: [{ messageId: "requireSignal" }],
        },
        {
          code: `async function f() { const res = await fetch(url, { signal: void 0 }); }`,
          errors: [{ messageId: "requireSignal" }],
        },
        {
          code: `async function f() { const res = await fetch(url, undefined); }`,
          errors: [{ messageId: "requireSignal" }],
        },
        {
          code: `async function f() { const res = await fetch(url, null); }`,
          errors: [{ messageId: "requireSignal" }],
        },
      ],
    });
  });
});
