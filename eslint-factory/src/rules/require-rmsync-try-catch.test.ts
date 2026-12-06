import { RuleTester } from "eslint";
import { describe, expect, it } from "vitest";
import { requireRmSyncTryCatchRule } from "./require-rmsync-try-catch";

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

describe("require-rmsync-try-catch", () => {
  it("explains force and cleanup handling accurately", () => {
    const messages = requireRmSyncTryCatchRule.meta.messages;
    expect(messages.requireTryCatchForce).not.toMatch(/invalid path|missing path/i);
    expect(messages.requireCleanupTryCatchForce).not.toMatch(/invalid path|missing path/i);
    expect(messages.requireCleanupTryCatch).toMatch(/log and swallow/i);
    expect(messages.requireCleanupTryCatchForce).toMatch(/log and swallow/i);
  });

  it("uses cleanup guidance in catch and finally blocks", () => {
    cjsRuleTester.run("require-rmsync-try-catch", requireRmSyncTryCatchRule, {
      valid: [`try { work(); } catch (error) { handle(error); } finally { try { fs.rmSync(dir, { force: true }); } catch (error) { console.warn(error); } }`],
      invalid: [
        {
          code: `try { work(); } catch (error) { handle(error); } finally { if (dir) fs.rmSync(dir, { force: true, recursive: true }); }`,
          errors: [
            {
              messageId: "requireCleanupTryCatchForce",
              data: { arg: "dir" },
              suggestions: [
                {
                  messageId: "wrapCleanupInTryCatch",
                  output: `try { work(); } catch (error) { handle(error); } finally { if (dir) try {\n  fs.rmSync(dir, { force: true, recursive: true });\n} catch (err) {\n  console.warn("fs.rmSync cleanup failed: " + String(err));\n} }`,
                },
              ],
            },
          ],
        },
        {
          code: `try { work(); } catch (error) { fs.rmSync(dir, { force: true }); }`,
          errors: [
            {
              messageId: "requireCleanupTryCatchForce",
              data: { arg: "dir" },
              suggestions: [
                {
                  messageId: "wrapCleanupInTryCatch",
                  output: `try { work(); } catch (error) { try {\n  fs.rmSync(dir, { force: true });\n} catch (err) {\n  console.warn("fs.rmSync cleanup failed: " + String(err));\n} }`,
                },
              ],
            },
          ],
        },
        {
          code: `try { work(); } finally { fs.rmSync(dir); }`,
          errors: [{ messageId: "requireCleanupTryCatch", data: { arg: "dir" }, suggestions: 1 }],
        },
        {
          code: `try { work(); } catch (error) { fs.rmSync(dir, { force: true, ...options }); }`,
          errors: [{ messageId: "requireCleanupTryCatch", data: { arg: "dir" }, suggestions: 1 }],
        },
        {
          code: `try { work(); } finally { fs.rmSync(dir, { force: true, force: false }); }`,
          errors: [{ messageId: "requireCleanupTryCatch", data: { arg: "dir" }, suggestions: 1 }],
        },
        {
          code: `try { work(); } finally { fs.rmSync(dir, { ...options, ["force"]: true }); }`,
          errors: [{ messageId: "requireCleanupTryCatchForce", data: { arg: "dir" }, suggestions: 1 }],
        },
        {
          code: `try { work(); } finally { const cleanup = () => { fs.rmSync(dir); }; }`,
          errors: [{ messageId: "requireTryCatch", data: { arg: "dir" }, suggestions: 1 }],
        },
        {
          code: `fs.rmSync(dir, { force: true });`,
          errors: [
            {
              messageId: "requireTryCatchForce",
              data: { arg: "dir" },
              suggestions: [
                {
                  messageId: "wrapInTryCatch",
                  output: `try {\n  fs.rmSync(dir, { force: true });\n} catch (err) {\n  // TODO: handle filesystem failure for this fs.rmSync call.\n  throw new Error(\n    "fs.rmSync failed: " + (err instanceof Error ? err.message : String(err)),\n    { cause: err },\n  );\n}`,
                },
              ],
            },
          ],
        },
      ],
    });
  });

  it("stops the shared statement search at function boundaries", () => {
    cjsRuleTester.run("require-rmsync-try-catch", requireRmSyncTryCatchRule, {
      valid: [],
      invalid: [
        `it("x", () => { const result = fs.rmSync(dir); });`,
        `it("x", function () { const result = fs.rmSync(dir); });`,
        `it("x", function callback() { const result = fs.rmSync(dir); });`,
        `it("x", () => { function callback() { const result = fs.rmSync(dir); } });`,
        `it("x", () => fs.rmSync(dir));`,
        `items.forEach(p => fs.rmSync(p));`,
      ].map(code => ({ code, errors: [{ messageId: "requireTryCatch" as const, suggestions: [] }] })),
    });
  });

  it("valid: fs.rmSync inside try block passes (CommonJS)", () => {
    cjsRuleTester.run("require-rmsync-try-catch", requireRmSyncTryCatchRule, {
      valid: [
        `const fs = require("fs"); try { fs.rmSync(dir, { recursive: true }); } catch (e) {}`,
        `const fs = require("fs"); try { fs.rmSync(dir); } catch (e) {}`,
        `const fs = require("fs"); function f() { try { fs.rmSync(dir, { recursive: true }); } catch (e) {} }`,
        `const fs = require("fs"); try { fs["rmSync"](dir, { recursive: true }); } catch (e) {}`,
      ],
      invalid: [],
    });
  });

  it("valid: destructured rmSync inside try block passes", () => {
    cjsRuleTester.run("require-rmsync-try-catch", requireRmSyncTryCatchRule, {
      valid: [`const { rmSync } = require("fs"); try { rmSync(dir, { recursive: true }); } catch (e) {}`, `const { rmSync } = require("node:fs"); try { rmSync(dir); } catch (e) {}`],
      invalid: [],
    });
  });

  it("valid: non-fs receiver names with rmSync are ignored", () => {
    cjsRuleTester.run("require-rmsync-try-catch", requireRmSyncTryCatchRule, {
      valid: [`mockFs.rmSync(dir, { recursive: true });`, `storage.rmSync(dir);`, `myObj.rmSync(path);`, `const fs = require("mock-fs"); fs.rmSync(dir, { recursive: true });`],
      invalid: [],
    });
  });

  it("valid: other fs methods remain out of scope", () => {
    cjsRuleTester.run("require-rmsync-try-catch", requireRmSyncTryCatchRule, {
      valid: [`fs.existsSync(path);`, `fs.unlinkSync(path);`, `fs.statSync(path);`, `fs.readdirSync(dir);`],
      invalid: [],
    });
  });

  it("invalid: bare fs.rmSync is flagged (CommonJS)", () => {
    cjsRuleTester.run("require-rmsync-try-catch", requireRmSyncTryCatchRule, {
      valid: [],
      invalid: [
        {
          code: `fs.rmSync(dir, { recursive: true });`,
          errors: [
            {
              messageId: "requireTryCatch",
              data: { arg: "dir" },
              suggestions: [
                {
                  messageId: "wrapInTryCatch",
                  output: `try {\n  fs.rmSync(dir, { recursive: true });\n} catch (err) {\n  // TODO: handle filesystem failure for this fs.rmSync call.\n  throw new Error(\n    "fs.rmSync failed: " + (err instanceof Error ? err.message : String(err)),\n    { cause: err },\n  );\n}`,
                },
              ],
            },
          ],
        },
        {
          code: `const fs = require("fs"); fs.rmSync(dir, { recursive: true });`,
          errors: [
            {
              messageId: "requireTryCatch",
              data: { arg: "dir" },
              suggestions: [
                {
                  messageId: "wrapInTryCatch",
                  output: `const fs = require("fs"); try {\n  fs.rmSync(dir, { recursive: true });\n} catch (err) {\n  // TODO: handle filesystem failure for this fs.rmSync call.\n  throw new Error(\n    "fs.rmSync failed: " + (err instanceof Error ? err.message : String(err)),\n    { cause: err },\n  );\n}`,
                },
              ],
            },
          ],
        },
        {
          code: `const fs = require("fs"); fs.rmSync(path.join(base, "subdir"), { recursive: true });`,
          errors: [
            {
              messageId: "requireTryCatch",
              data: { arg: `path.join(base, "subdir")` },
              suggestions: [
                {
                  messageId: "wrapInTryCatch",
                  output: `const fs = require("fs"); try {\n  fs.rmSync(path.join(base, "subdir"), { recursive: true });\n} catch (err) {\n  // TODO: handle filesystem failure for this fs.rmSync call.\n  throw new Error(\n    "fs.rmSync failed: " + (err instanceof Error ? err.message : String(err)),\n    { cause: err },\n  );\n}`,
                },
              ],
            },
          ],
        },
        {
          code: `const fs = require("fs"); function setup() { fs.rmSync(outputDir, { recursive: true }); }`,
          errors: [
            {
              messageId: "requireTryCatch",
              data: { arg: "outputDir" },
              suggestions: [
                {
                  messageId: "wrapInTryCatch",
                  output: `const fs = require("fs"); function setup() { try {\n  fs.rmSync(outputDir, { recursive: true });\n} catch (err) {\n  // TODO: handle filesystem failure for this fs.rmSync call.\n  throw new Error(\n    "fs.rmSync failed: " + (err instanceof Error ? err.message : String(err)),\n    { cause: err },\n  );\n} }`,
                },
              ],
            },
          ],
        },
      ],
    });
  });

  it("invalid: destructured rmSync outside try is flagged", () => {
    cjsRuleTester.run("require-rmsync-try-catch", requireRmSyncTryCatchRule, {
      valid: [],
      invalid: [
        {
          code: `const { rmSync } = require("fs"); rmSync(dir, { recursive: true });`,
          errors: [
            {
              messageId: "requireTryCatch",
              data: { arg: "dir" },
              suggestions: [
                {
                  messageId: "wrapInTryCatch",
                  output: `const { rmSync } = require("fs"); try {\n  rmSync(dir, { recursive: true });\n} catch (err) {\n  // TODO: handle filesystem failure for this fs.rmSync call.\n  throw new Error(\n    "fs.rmSync failed: " + (err instanceof Error ? err.message : String(err)),\n    { cause: err },\n  );\n}`,
                },
              ],
            },
          ],
        },
        {
          code: `const { rmSync } = require("node:fs"); rmSync(dir);`,
          errors: [
            {
              messageId: "requireTryCatch",
              data: { arg: "dir" },
              suggestions: [
                {
                  messageId: "wrapInTryCatch",
                  output: `const { rmSync } = require("node:fs"); try {\n  rmSync(dir);\n} catch (err) {\n  // TODO: handle filesystem failure for this fs.rmSync call.\n  throw new Error(\n    "fs.rmSync failed: " + (err instanceof Error ? err.message : String(err)),\n    { cause: err },\n  );\n}`,
                },
              ],
            },
          ],
        },
      ],
    });
  });

  it("invalid: fs.rmSync in async function without try is flagged", () => {
    cjsRuleTester.run("require-rmsync-try-catch", requireRmSyncTryCatchRule, {
      valid: [],
      invalid: [
        {
          code: `const fs = require("fs"); async function run() { fs.rmSync(tmpDir, { recursive: true }); }`,
          errors: [
            {
              messageId: "requireTryCatch",
              data: { arg: "tmpDir" },
              suggestions: [
                {
                  messageId: "wrapInTryCatch",
                  output: `const fs = require("fs"); async function run() { try {\n  fs.rmSync(tmpDir, { recursive: true });\n} catch (err) {\n  // TODO: handle filesystem failure for this fs.rmSync call.\n  throw new Error(\n    "fs.rmSync failed: " + (err instanceof Error ? err.message : String(err)),\n    { cause: err },\n  );\n} }`,
                },
              ],
            },
          ],
        },
      ],
    });
  });

  it("invalid: fs.rmSync inside try/finally without catch is flagged", () => {
    cjsRuleTester.run("require-rmsync-try-catch", requireRmSyncTryCatchRule, {
      valid: [],
      invalid: [
        {
          code: `const fs = require("fs"); try { fs.rmSync(dir, { recursive: true }); } finally { cleanup(); }`,
          errors: [
            {
              messageId: "requireTryCatch",
              data: { arg: "dir" },
              suggestions: 1,
            },
          ],
        },
      ],
    });
  });

  it("valid: fs.rmSync inside try block passes (ESM)", () => {
    esmRuleTester.run("require-rmsync-try-catch", requireRmSyncTryCatchRule, {
      valid: [`import * as fs from "fs"; try { fs.rmSync(dir, { recursive: true }); } catch (e) {}`],
      invalid: [],
    });
  });

  it("invalid: bare fs.rmSync is flagged (ESM)", () => {
    esmRuleTester.run("require-rmsync-try-catch", requireRmSyncTryCatchRule, {
      valid: [],
      invalid: [
        {
          code: `import * as fs from "fs"; fs.rmSync(dir, { recursive: true });`,
          errors: [
            {
              messageId: "requireTryCatch",
              data: { arg: "dir" },
              suggestions: [
                {
                  messageId: "wrapInTryCatch",
                  output: `import * as fs from "fs"; try {\n  fs.rmSync(dir, { recursive: true });\n} catch (err) {\n  // TODO: handle filesystem failure for this fs.rmSync call.\n  throw new Error(\n    "fs.rmSync failed: " + (err instanceof Error ? err.message : String(err)),\n    { cause: err },\n  );\n}`,
                },
              ],
            },
          ],
        },
        {
          code: `import { rmSync } from "fs"; rmSync(dir, { recursive: true });`,
          errors: [
            {
              messageId: "requireTryCatch",
              data: { arg: "dir" },
              suggestions: 1,
            },
          ],
        },
      ],
    });
  });
});
