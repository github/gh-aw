import { RuleTester } from "eslint";
import * as tsParser from "@typescript-eslint/parser";
import { describe, it } from "vitest";
import { requireNewUrlTryCatchRule } from "./require-new-url-try-catch";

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

const tsRuleTester = new RuleTester({
  languageOptions: {
    parser: tsParser,
    ecmaVersion: 2022,
    sourceType: "module",
  },
});

describe("require-new-url-try-catch", () => {
  it("valid: new URL with string literal is always safe (CommonJS)", () => {
    cjsRuleTester.run("require-new-url-try-catch", requireNewUrlTryCatchRule, {
      valid: [
        `const u = new URL("https://github.com");`,
        `const u = new URL("https://github.com/owner/repo");`,
        `const u = new URL(\`https://github.com/static\`);`,
        `const u = new URL("https://github.com" + "/owner/repo");`,
        `const u = new URL("https://github.com" + \`/static\` + "/path");`,
      ],
      invalid: [],
    });
  });

  it("valid: new URL inside try block passes (CommonJS)", () => {
    cjsRuleTester.run("require-new-url-try-catch", requireNewUrlTryCatchRule, {
      valid: [
        `try { const u = new URL(urlStr); } catch (e) {}`,
        `try { return new URL(urlStr); } catch (e) {}`,
        `function f() { try { new URL(urlStr); } catch (e) {} }`,
        `try { const u = new URL(process.env.GITHUB_SERVER_URL); } catch (e) {}`,
      ],
      invalid: [],
    });
  });

  it("valid: new URL inside try block passes (ES module)", () => {
    esmRuleTester.run("require-new-url-try-catch", requireNewUrlTryCatchRule, {
      valid: [`try { const u = new URL(urlStr); } catch (e) {}`],
      invalid: [],
    });
  });

  it("only recognizes catch-protected try blocks", () => {
    cjsRuleTester.run("require-new-url-try-catch", requireNewUrlTryCatchRule, {
      valid: [`try { new URL(x); } catch {} finally {}`, `try { try {} catch { new URL(x); } } catch {}`, `try { try {} finally { new URL(x); } } catch {}`],
      invalid: [
        { code: `try { new URL(x); } finally {}`, errors: [{ messageId: "requireTryCatch", suggestions: 1 }] },
        { code: `try {} catch { new URL(x); }`, errors: [{ messageId: "requireTryCatch", suggestions: 1 }] },
        { code: `try {} finally { new URL(x); }`, errors: [{ messageId: "requireTryCatch", suggestions: 1 }] },
      ],
    });
  });

  it("only crosses known synchronous function boundaries", () => {
    cjsRuleTester.run("require-new-url-try-catch", requireNewUrlTryCatchRule, {
      valid: [
        `try { return list.map(u => new URL(u)); } catch {}`,
        `try { list.forEach(function (u) { new URL(u); }); } catch {}`,
        `try { (() => new URL(x))(); } catch {}`,
        `try { (function () { return new URL(x); })(); } catch {}`,
        `try { handlers.push(u => { try { return new URL(u); } catch {} }); } catch {}`,
        `try { setTimeout(() => { try { new URL(x); } catch {} }, 0); } catch {}`,
      ],
      invalid: [
        { code: `try { function parse(u) { return new URL(u); } } catch {}`, errors: [{ messageId: "requireTryCatch", suggestions: 1 }] },
        { code: `try { handlers.push(u => new URL(u)); } catch {}`, errors: [{ messageId: "requireTryCatch", suggestions: [] }] },
        { code: `try { const parse = function (u) { return new URL(u); }; } catch {}`, errors: [{ messageId: "requireTryCatch", suggestions: 1 }] },
        { code: `try { unknown(u => new URL(u)); } catch {}`, errors: [{ messageId: "requireTryCatch", suggestions: [] }] },
        { code: `try { list.map(async u => new URL(u)); } catch {}`, errors: [{ messageId: "requireTryCatch", suggestions: [] }] },
        { code: `try { (async () => new URL(x))(); } catch {}`, errors: [{ messageId: "requireTryCatch", suggestions: [] }] },
        { code: `try { (function* () { new URL(x); })(); } catch {}`, errors: [{ messageId: "requireTryCatch", suggestions: 1 }] },
        { code: `try { list.map(null, u => new URL(u)); } catch {}`, errors: [{ messageId: "requireTryCatch", suggestions: [] }] },
        { code: `try { new Promise(resolve => new URL(x)); } catch {}`, errors: [{ messageId: "requireTryCatch", suggestions: [] }] },
        { code: `try { promise.then(() => new URL(x)); } catch {}`, errors: [{ messageId: "requireTryCatch", suggestions: [] }] },
        { code: `try { emitter.on("data", () => new URL(x)); } catch {}`, errors: [{ messageId: "requireTryCatch", suggestions: [] }] },
        { code: `try { setTimeout(() => (() => new URL(x))(), 0); } catch {}`, errors: [{ messageId: "requireTryCatch", suggestions: [] }] },
      ],
    });
  });

  it("treats awaited promise callbacks as deferred", () => {
    esmRuleTester.run("require-new-url-try-catch", requireNewUrlTryCatchRule, {
      valid: [],
      invalid: [{ code: `try { await Promise.resolve().then(() => new URL(x)); } catch {}`, errors: [{ messageId: "requireTryCatch", suggestions: [] }] }],
    });
  });

  it("valid: URL shadowed by a local binding is not the global constructor (CommonJS)", () => {
    cjsRuleTester.run("require-new-url-try-catch", requireNewUrlTryCatchRule, {
      valid: [
        // URL is a parameter — not the global; should not flag
        `function parse(URL, value) { return new URL(value); }`,
        // URL is locally imported/assigned
        `const URL = require("./my-url"); const u = new URL(variable);`,
      ],
      invalid: [],
    });
  });

  it("recognizes Node URL destructuring without mistaking other bindings", () => {
    cjsRuleTester.run("require-new-url-try-catch", requireNewUrlTryCatchRule, {
      valid: [
        `const { URL } = require("url"); try { new URL(x); } catch {}`,
        `const { URL: NodeURL } = require("node:url"); try { new NodeURL(x); } catch {}`,
        `const { URL } = require("./my-url"); new URL(x);`,
        `const { other: URL } = require("url"); new URL(x);`,
        `function f(require) { const { URL } = require("url"); new URL(x); }`,
        `const { URL } = require("url"); function f(URL) { new URL(x); }`,
        `let { URL } = require("url"); URL = custom; new URL(x);`,
        `require = () => ({ URL: class {} }); const { URL: NodeURL } = require("url"); new NodeURL(x);`,
        `/* global require */ require = fake; const { URL } = require("url"); new URL(x);`,
        `const { URL: NodeURL = fallback } = require("./other"); new NodeURL(x);`,
        `let { URL: NodeURL = fallback } = require("url"); NodeURL = custom; new NodeURL(x);`,
      ],
      invalid: [
        { code: `const { URL } = require("url"); new URL(x);`, errors: [{ messageId: "requireTryCatch", suggestions: 1 }] },
        { code: `const { URL } = require("node:url"); new URL(x);`, errors: [{ messageId: "requireTryCatch", suggestions: 1 }] },
        { code: `const { URL: NodeURL } = require("url"); new NodeURL(x);`, errors: [{ messageId: "requireTryCatch", suggestions: 1 }] },
        { code: `const { URL: NodeURL = fallback } = require("node:url"); new NodeURL(x);`, errors: [{ messageId: "requireTryCatch", suggestions: 1 }] },
        { code: `const { URL = fallback } = require("url"); new URL(x);`, errors: [{ messageId: "requireTryCatch", suggestions: 1 }] },
      ],
    });
  });

  it("recognizes Node URL module member and alias forms", () => {
    cjsRuleTester.run("require-new-url-try-catch", requireNewUrlTryCatchRule, {
      valid: [
        `const url = require("url"); try { new url.URL(x); } catch {}`,
        `const url = require("./other"); new url.URL(x);`,
        `let url = require("url"); url = other; new url.URL(x);`,
        `const url = require("url"); function f(url) { new url.URL(x); }`,
        `function f(require) { const url = require("url"); new url.URL(x); }`,
        `require = fake; const url = require("url"); new url.URL(x);`,
        `require = fake; new (require("url").URL)(x);`,
        `const URL = require("./other").URL; new URL(x);`,
        `const url = require("url"); new url[dynamic](x);`,
        `const a = b, b = a; new a.URL(x);`,
      ],
      invalid: [
        { code: `const url = require("url"); new url.URL(x);`, errors: [{ messageId: "requireTryCatch", suggestions: 1 }] },
        { code: `const url = require("node:url"); new url["URL"](x);`, errors: [{ messageId: "requireTryCatch", suggestions: 1 }] },
        { code: `new (require("url").URL)(x);`, errors: [{ messageId: "requireTryCatch", suggestions: 1 }] },
        { code: `const URL = require("url").URL; new URL(x);`, errors: [{ messageId: "requireTryCatch", suggestions: 1 }] },
        { code: `const url = require("node:url"); const NodeURL = url.URL; new NodeURL(x);`, errors: [{ messageId: "requireTryCatch", suggestions: 1 }] },
        { code: `const url = require("url"); const { URL: NodeURL } = url; new NodeURL(x);`, errors: [{ messageId: "requireTryCatch", suggestions: 1 }] },
      ],
    });
    esmRuleTester.run("require-new-url-try-catch", requireNewUrlTryCatchRule, {
      valid: [`import * as url from "./other"; new url.URL(x);`, `import * as url from "url"; function f(url) { new url.URL(x); }`, `import url from "url"; try { new url.URL(x); } catch {}`],
      invalid: [
        { code: `import * as url from "url"; new url.URL(x);`, errors: [{ messageId: "requireTryCatch", suggestions: 1 }] },
        { code: `import url from "node:url"; new url.URL(x);`, errors: [{ messageId: "requireTryCatch", suggestions: 1 }] },
        { code: `import { default as url } from "url"; new url.URL(x);`, errors: [{ messageId: "requireTryCatch", suggestions: 1 }] },
      ],
    });
  });

  it("recognizes named Node URL imports", () => {
    esmRuleTester.run("require-new-url-try-catch", requireNewUrlTryCatchRule, {
      valid: [
        `import { URL } from "url"; try { new URL(x); } catch {}`,
        `import { URL as NodeURL } from "node:url"; try { new NodeURL(x); } catch {}`,
        `import { URL } from "./my-url"; new URL(x);`,
        `import { other as URL } from "url"; new URL(x);`,
        `import URL from "url"; new URL(x);`,
        `import { URL } from "url"; function f(URL) { new URL(x); }`,
      ],
      invalid: [
        { code: `import { URL } from "url"; new URL(x);`, errors: [{ messageId: "requireTryCatch", suggestions: 1 }] },
        { code: `import { URL } from "node:url"; new URL(x);`, errors: [{ messageId: "requireTryCatch", suggestions: 1 }] },
        { code: `import { URL as NodeURL } from "node:url"; new NodeURL(x);`, errors: [{ messageId: "requireTryCatch", suggestions: 1 }] },
      ],
    });
  });

  it("recognizes unshadowed global-object URL constructors", () => {
    cjsRuleTester.run("require-new-url-try-catch", requireNewUrlTryCatchRule, {
      valid: [
        `try { new globalThis.URL(x); new global.URL(x); new window.URL(x); } catch {}`,
        `function f(globalThis, global, window) { new globalThis.URL(x); new global.URL(x); new window.URL(x); }`,
        `new other.URL(x);`,
        `new globalThis[dynamic](x);`,
        `new globalThis.URL("https://example.com");`,
      ],
      invalid: [
        { code: `new globalThis.URL(x);`, errors: [{ messageId: "requireTryCatch", suggestions: 1 }] },
        { code: `new global.URL(x);`, errors: [{ messageId: "requireTryCatch", suggestions: 1 }] },
        { code: `new window.URL(x);`, errors: [{ messageId: "requireTryCatch", suggestions: 1 }] },
        { code: `new globalThis["URL"](x);`, errors: [{ messageId: "requireTryCatch", suggestions: 1 }] },
      ],
    });
  });

  it("reports spread arguments with their source text", () => {
    cjsRuleTester.run("require-new-url-try-catch", requireNewUrlTryCatchRule, {
      valid: [`try { new URL(...args); } catch {}`, `try { new URL("/path", ...args); } catch {}`],
      invalid: [
        { code: `new URL(...args);`, errors: [{ messageId: "requireTryCatch", data: { args: "...args", position: " (first argument)" }, suggestions: 1 }] },
        { code: `new URL("/path", ...args);`, errors: [{ messageId: "requireTryCatch", data: { args: '"/path", ...args', position: " (base argument)" }, suggestions: 1 }] },
      ],
    });
  });

  it("valid: new URL with import.meta.url as base is safe (ES module)", () => {
    esmRuleTester.run("require-new-url-try-catch", requireNewUrlTryCatchRule, {
      valid: [
        // First arg is static, base is import.meta.url — never throws
        `new URL("./relative/path", import.meta.url);`,
        `const u = new URL(import.meta.url);`,
        // First arg is dynamic but we're inside try
        `try { new URL(path, import.meta.url); } catch (e) {}`,
      ],
      invalid: [],
    });
  });

  it("invalid: bare new URL(variable) reports requireTryCatch (CommonJS)", () => {
    cjsRuleTester.run("require-new-url-try-catch", requireNewUrlTryCatchRule, {
      valid: [],
      invalid: [
        {
          // ExpressionStatement — suggestion is safe (no bindings go out of scope)
          code: `new URL(endpoint);`,
          errors: [
            {
              messageId: "requireTryCatch",
              data: { args: "endpoint", position: " (first argument)" },
              suggestions: [
                {
                  messageId: "wrapInTryCatch",
                  output: `try {\n  new URL(endpoint);\n} catch (err) {\n  // TODO: handle invalid URL for this new URL(...) call.\n  throw new Error(\n    "URL constructor call failed: " + (err instanceof Error ? err.message : String(err)),\n    { cause: err },\n  );\n}`,
                },
              ],
            },
          ],
        },
        {
          // A declaration without later uses is reported without a hoisting suggestion.
          code: `const u = new URL(urlStr);`,
          errors: [
            {
              messageId: "requireTryCatch",
              data: { args: "urlStr", position: " (first argument)" },
            },
          ],
        },
      ],
    });
  });

  it("invalid: new URL(process.env.VAR) without fallback (CommonJS)", () => {
    cjsRuleTester.run("require-new-url-try-catch", requireNewUrlTryCatchRule, {
      valid: [],
      invalid: [
        {
          // VariableDeclaration — no suggestion (wrapping would put `u` out of scope)
          code: `const u = new URL(process.env.GITHUB_SERVER_URL);`,
          errors: [
            {
              messageId: "requireTryCatch",
              data: { args: "process.env.GITHUB_SERVER_URL", position: " (first argument)" },
            },
          ],
        },
      ],
    });
  });

  it("invalid: new URL with template literal containing expressions (CommonJS)", () => {
    cjsRuleTester.run("require-new-url-try-catch", requireNewUrlTryCatchRule, {
      valid: [],
      invalid: [
        {
          // VariableDeclaration without later uses — no suggestion
          code: "const u = new URL(`https://${host}/path`);",
          errors: [
            {
              messageId: "requireTryCatch",
              data: { args: "`https://${host}/path`", position: " (first argument)" },
            },
          ],
        },
      ],
    });
  });

  it("invalid: new URL with string concatenation containing variables (CommonJS)", () => {
    cjsRuleTester.run("require-new-url-try-catch", requireNewUrlTryCatchRule, {
      valid: [],
      invalid: [
        {
          code: `const u = new URL(host + "/x");`,
          errors: [
            {
              messageId: "requireTryCatch",
              data: { args: 'host + "/x"', position: " (first argument)" },
            },
          ],
        },
      ],
    });
  });

  it("invalid: new URL reports in ES module", () => {
    esmRuleTester.run("require-new-url-try-catch", requireNewUrlTryCatchRule, {
      valid: [],
      invalid: [
        {
          // VariableDeclaration without later uses — no suggestion
          code: `const u = new URL(urlStr);`,
          errors: [
            {
              messageId: "requireTryCatch",
              data: { args: "urlStr", position: " (first argument)" },
            },
          ],
        },
      ],
    });
  });

  it("invalid: dynamic second argument (base) without try/catch is flagged (ES module)", () => {
    esmRuleTester.run("require-new-url-try-catch", requireNewUrlTryCatchRule, {
      valid: [],
      invalid: [
        {
          // ExpressionStatement with dynamic base — suggestion is safe
          code: `new URL("/path", base);`,
          errors: [
            {
              messageId: "requireTryCatch",
              data: { args: '"/path", base', position: " (base argument)" },
              suggestions: [
                {
                  messageId: "wrapInTryCatch",
                  output: `try {\n  new URL("/path", base);\n} catch (err) {\n  // TODO: handle invalid URL for this new URL(...) call.\n  throw new Error(\n    "URL constructor call failed: " + (err instanceof Error ? err.message : String(err)),\n    { cause: err },\n  );\n}`,
                },
              ],
            },
          ],
        },
        {
          // Both args are dynamic — flag on first arg; ExpressionStatement so suggestion is provided
          code: `new URL(urlStr, base);`,
          errors: [
            {
              messageId: "requireTryCatch",
              data: { args: "urlStr, base", position: " (first argument)" },
              suggestions: [
                {
                  messageId: "wrapInTryCatch",
                  output: `try {\n  new URL(urlStr, base);\n} catch (err) {\n  // TODO: handle invalid URL for this new URL(...) call.\n  throw new Error(\n    "URL constructor call failed: " + (err instanceof Error ? err.message : String(err)),\n    { cause: err },\n  );\n}`,
                },
              ],
            },
          ],
        },
      ],
    });
  });

  it("invalid: new URL() with no arguments always throws (CommonJS)", () => {
    cjsRuleTester.run("require-new-url-try-catch", requireNewUrlTryCatchRule, {
      valid: [],
      invalid: [
        {
          // ExpressionStatement — suggestion wraps the whole call
          code: `new URL();`,
          errors: [
            {
              messageId: "requireTryCatch",
              data: { args: "", position: "" },
              suggestions: [
                {
                  messageId: "wrapInTryCatch",
                  output: `try {\n  new URL();\n} catch (err) {\n  // TODO: handle invalid URL for this new URL(...) call.\n  throw new Error(\n    "URL constructor call failed: " + (err instanceof Error ? err.message : String(err)),\n    { cause: err },\n  );\n}`,
                },
              ],
            },
          ],
        },
      ],
    });
  });

  it("invalid: const and let declarations with later reads offer a hoisting suggestion", () => {
    cjsRuleTester.run("require-new-url-try-catch", requireNewUrlTryCatchRule, {
      valid: [],
      invalid: [
        {
          code: `function f() {\n  const u = new URL(urlStr);\n  return u;\n}`,
          errors: [
            {
              messageId: "requireTryCatch",
              suggestions: [
                {
                  messageId: "wrapInTryCatch",
                  output: `function f() {\n  let u;\n  try {\n    u = new URL(urlStr);\n  } catch (err) {\n    // TODO: handle invalid URL for this new URL(...) call.\n    throw new Error(\n      "URL constructor call failed: " + (err instanceof Error ? err.message : String(err)),\n      { cause: err },\n    );\n  }\n  return u;\n}`,
                },
              ],
            },
          ],
        },
        {
          code: `function f() {\n  let u = new URL(urlStr);\n  return u;\n}`,
          errors: [
            {
              messageId: "requireTryCatch",
              suggestions: [
                {
                  messageId: "wrapInTryCatch",
                  output: `function f() {\n  let u;\n  try {\n    u = new URL(urlStr);\n  } catch (err) {\n    // TODO: handle invalid URL for this new URL(...) call.\n    throw new Error(\n      "URL constructor call failed: " + (err instanceof Error ? err.message : String(err)),\n      { cause: err },\n    );\n  }\n  return u;\n}`,
                },
              ],
            },
          ],
        },
      ],
    });
  });

  it("invalid: hoisting suggestions preserve preceding same-line statements", () => {
    cjsRuleTester.run("require-new-url-try-catch", requireNewUrlTryCatchRule, {
      valid: [],
      invalid: [
        {
          code: `function f() {\n  const a = 1; const u = new URL(urlStr);\n  return u;\n}`,
          errors: [
            {
              messageId: "requireTryCatch",
              suggestions: [
                {
                  messageId: "wrapInTryCatch",
                  output: `function f() {\n  const a = 1; let u;\n  try {\n    u = new URL(urlStr);\n  } catch (err) {\n    // TODO: handle invalid URL for this new URL(...) call.\n    throw new Error(\n      "URL constructor call failed: " + (err instanceof Error ? err.message : String(err)),\n      { cause: err },\n    );\n  }\n  return u;\n}`,
                },
              ],
            },
          ],
        },
      ],
    });
  });

  it("invalid: hoisting suggestions preserve TypeScript annotations", () => {
    tsRuleTester.run("require-new-url-try-catch", requireNewUrlTryCatchRule, {
      valid: [],
      invalid: [
        {
          code: `function f() {\n  const u: URL & { cached?: boolean } = new URL(urlStr);\n  return u;\n}`,
          errors: [
            {
              messageId: "requireTryCatch",
              suggestions: [
                {
                  messageId: "wrapInTryCatch",
                  output: `function f() {\n  let u: URL & { cached?: boolean };\n  try {\n    u = new URL(urlStr);\n  } catch (err) {\n    // TODO: handle invalid URL for this new URL(...) call.\n    throw new Error(\n      "URL constructor call failed: " + (err instanceof Error ? err.message : String(err)),\n      { cause: err },\n    );\n  }\n  return u;\n}`,
                },
              ],
            },
          ],
        },
      ],
    });
  });

  it("invalid: declarations with pre-initialization references do not offer a hoisting suggestion", () => {
    cjsRuleTester.run("require-new-url-try-catch", requireNewUrlTryCatchRule, {
      valid: [],
      invalid: [
        {
          code: `function f() {\n  console.log(u);\n  const u = new URL(urlStr);\n  return u;\n}`,
          errors: [{ messageId: "requireTryCatch", suggestions: [] }],
        },
        {
          code: `function f() {\n  const u = new URL(typeof u, "https://example.com");\n  return u;\n}`,
          errors: [{ messageId: "requireTryCatch", suggestions: [] }],
        },
      ],
    });
  });

  it("invalid: destructuring declarations do not offer a suggestion", () => {
    cjsRuleTester.run("require-new-url-try-catch", requireNewUrlTryCatchRule, {
      valid: [],
      invalid: [
        {
          code: `function f() {\n  const { hostname } = new URL(urlStr);\n  return hostname;\n}`,
          errors: [{ messageId: "requireTryCatch", suggestions: [] }],
        },
      ],
    });
  });

  it("invalid: new URL in arrow-expression body has no wrappable ancestor — no suggestion emitted (CommonJS)", () => {
    cjsRuleTester.run("require-new-url-try-catch", requireNewUrlTryCatchRule, {
      valid: [],
      invalid: [
        {
          // Arrow expression body is not a statement — findEnclosingStatement returns null, so suggestions is []
          code: `const f = () => new URL(urlStr);`,
          errors: [{ messageId: "requireTryCatch", suggestions: [] }],
        },
      ],
    });
  });

  it("invalid: new URL inside setTimeout callback is not protected by outer try (CommonJS)", () => {
    cjsRuleTester.run("require-new-url-try-catch", requireNewUrlTryCatchRule, {
      valid: [],
      invalid: [
        {
          // The outer try does NOT protect the URL call: isDeferredCallback detects the
          // setTimeout boundary and crossedDeferredBoundary = true.
          code: `try { setTimeout(() => { new URL(urlStr); }, 0); } catch(e) {}`,
          errors: [
            {
              messageId: "requireTryCatch",
              suggestions: [
                {
                  messageId: "wrapInTryCatch",
                  output: `try { setTimeout(() => { try {\n  new URL(urlStr);\n} catch (err) {\n  // TODO: handle invalid URL for this new URL(...) call.\n  throw new Error(\n    "URL constructor call failed: " + (err instanceof Error ? err.message : String(err)),\n    { cause: err },\n  );\n} }, 0); } catch(e) {}`,
                },
              ],
            },
          ],
        },
      ],
    });
  });
});
