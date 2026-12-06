import { RuleTester } from "eslint";
import { describe, it } from "vitest";
import { requireMkdirSyncTryCatchRule } from "./require-mkdirsync-try-catch";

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

describe("require-mkdirsync-try-catch", () => {
  it("valid: fs.mkdirSync inside try block passes (CommonJS)", () => {
    cjsRuleTester.run("require-mkdirsync-try-catch", requireMkdirSyncTryCatchRule, {
      valid: [
        `const fs = require("fs"); try { fs.mkdirSync(dir, { recursive: true }); } catch (e) {}`,
        `const fs = require("fs"); try { fs.mkdirSync(dir); } catch (e) {}`,
        `const fs = require("fs"); function f() { try { fs.mkdirSync(dir, { recursive: true }); } catch (e) {} }`,
        `const fs = require("fs"); try { fs["mkdirSync"](dir, { recursive: true }); } catch (e) {}`,
      ],
      invalid: [],
    });
  });

  it("valid: destructured mkdirSync inside try block passes", () => {
    cjsRuleTester.run("require-mkdirsync-try-catch", requireMkdirSyncTryCatchRule, {
      valid: [`const { mkdirSync } = require("fs"); try { mkdirSync(dir, { recursive: true }); } catch (e) {}`, `const { mkdirSync } = require("node:fs"); try { mkdirSync(dir); } catch (e) {}`],
      invalid: [],
    });
  });

  it("valid: non-fs receiver names with mkdirSync are ignored", () => {
    cjsRuleTester.run("require-mkdirsync-try-catch", requireMkdirSyncTryCatchRule, {
      valid: [`mockFs.mkdirSync(dir, { recursive: true });`, `storage.mkdirSync(dir);`, `myObj.mkdirSync(path);`, `const fs = require("mock-fs"); fs.mkdirSync(dir, { recursive: true });`],
      invalid: [],
    });
  });

  it("valid: other fs methods remain out of scope", () => {
    cjsRuleTester.run("require-mkdirsync-try-catch", requireMkdirSyncTryCatchRule, {
      valid: [`fs.existsSync(path);`, `fs.unlinkSync(path);`, `fs.statSync(path);`, `fs.readdirSync(dir);`, `const fs = require("fs"); fs.promises.mkdir(dir);`, `const fsPromises = require("fs").promises; fsPromises.mkdir(dir);`],
      invalid: [],
    });
  });

  it("valid: locally shadowed fs bindings are ignored", () => {
    cjsRuleTester.run("require-mkdirsync-try-catch", requireMkdirSyncTryCatchRule, {
      valid: [
        `const fs = require("fs"); function f(fs) { fs.mkdirSync(dir); }`,
        `const { mkdirSync } = require("fs"); function f(mkdirSync) { mkdirSync(dir); }`,
        `const { mkdirSync } = require("fs"); function f() { const mkdirSync = mock; mkdirSync(dir); }`,
      ],
      invalid: [],
    });
  });

  it("distinguishes protected calls from calls across try boundaries", () => {
    cjsRuleTester.run("require-mkdirsync-try-catch", requireMkdirSyncTryCatchRule, {
      valid: [
        `try { try {} catch { fs.mkdirSync(dir); } } catch {}`,
        `try { try {} finally { fs.mkdirSync(dir); } } catch {}`,
        `try { new Promise(resolve => { try { fs.mkdirSync(dir); } catch {} }); } catch {}`,
        `try { [dir].forEach(d => { fs.mkdirSync(d); }); } catch {}`,
        `try { function f() { try { fs.mkdirSync(dir); } catch {} } } catch {}`,
      ],
      invalid: [
        `try {} catch { fs.mkdirSync(dir); }`,
        `try {} finally { fs.mkdirSync(dir); }`,
        `try { new Promise(resolve => { fs.mkdirSync(dir); }); } catch {}`,
        `try { Promise.resolve().then(() => { fs.mkdirSync(dir); }); } catch {}`,
        `try { function f() { fs.mkdirSync(dir); } } catch {}`,
      ].map(code => ({
        code,
        errors: [{ messageId: "requireTryCatchNonRecursive", data: { arg: "dir" }, suggestions: 1 }],
      })),
    });
  });

  it("suggests valid try statements for unbraced if and else branches", () => {
    const wrapped = `try {\n  fs.mkdirSync(dir, { recursive: true });\n} catch (err) {\n  // TODO: handle filesystem failure for this fs.mkdirSync call.\n  throw new Error(\n    "fs.mkdirSync failed: " + (err instanceof Error ? err.message : String(err)),\n    { cause: err },\n  );\n}`;
    cjsRuleTester.run("require-mkdirsync-try-catch", requireMkdirSyncTryCatchRule, {
      valid: [],
      invalid: [
        { code: `if (x) fs.mkdirSync(dir, { recursive: true });`, output: `if (x) ${wrapped}` },
        { code: `if (x) work(); else fs.mkdirSync(dir, { recursive: true });`, output: `if (x) work(); else ${wrapped}` },
      ].map(({ code, output }) => ({
        code,
        errors: [{ messageId: "requireTryCatch", data: { arg: "dir" }, suggestions: [{ messageId: "wrapInTryCatch", output }] }],
      })),
    });
  });

  it("does not suggest wrapping declarations or expression-bodied arrows", () => {
    esmRuleTester.run("require-mkdirsync-try-catch", requireMkdirSyncTryCatchRule, {
      valid: [],
      invalid: [
        `const made = fs.mkdirSync(dir, { recursive: true });`,
        `export const made = fs.mkdirSync(dir, { recursive: true });`,
        `export default fs.mkdirSync(dir, { recursive: true });`,
        `const make = () => fs.mkdirSync(dir, { recursive: true });`,
      ].map(code => ({
        code,
        errors: [{ messageId: "requireTryCatch", data: { arg: "dir" }, suggestions: 0 }],
      })),
    });
  });

  it("invalid: bare fs.mkdirSync is flagged (CommonJS)", () => {
    cjsRuleTester.run("require-mkdirsync-try-catch", requireMkdirSyncTryCatchRule, {
      valid: [],
      invalid: [
        {
          code: `fs.mkdirSync(dir, { recursive: true });`,
          errors: [
            {
              messageId: "requireTryCatch",
              data: { arg: "dir" },
              suggestions: [
                {
                  messageId: "wrapInTryCatch",
                  output: `try {\n  fs.mkdirSync(dir, { recursive: true });\n} catch (err) {\n  // TODO: handle filesystem failure for this fs.mkdirSync call.\n  throw new Error(\n    "fs.mkdirSync failed: " + (err instanceof Error ? err.message : String(err)),\n    { cause: err },\n  );\n}`,
                },
              ],
            },
          ],
        },
        {
          code: `const fs = require("fs"); fs.mkdirSync(dir, { recursive: true });`,
          errors: [
            {
              messageId: "requireTryCatch",
              data: { arg: "dir" },
              suggestions: [
                {
                  messageId: "wrapInTryCatch",
                  output: `const fs = require("fs"); try {\n  fs.mkdirSync(dir, { recursive: true });\n} catch (err) {\n  // TODO: handle filesystem failure for this fs.mkdirSync call.\n  throw new Error(\n    "fs.mkdirSync failed: " + (err instanceof Error ? err.message : String(err)),\n    { cause: err },\n  );\n}`,
                },
              ],
            },
          ],
        },
        {
          code: `const fs = require("fs"); fs.mkdirSync(path.join(base, "subdir"), { recursive: true });`,
          errors: [
            {
              messageId: "requireTryCatch",
              data: { arg: `path.join(base, "subdir")` },
              suggestions: [
                {
                  messageId: "wrapInTryCatch",
                  output: `const fs = require("fs"); try {\n  fs.mkdirSync(path.join(base, "subdir"), { recursive: true });\n} catch (err) {\n  // TODO: handle filesystem failure for this fs.mkdirSync call.\n  throw new Error(\n    "fs.mkdirSync failed: " + (err instanceof Error ? err.message : String(err)),\n    { cause: err },\n  );\n}`,
                },
              ],
            },
          ],
        },
        {
          code: `const fs = require("fs"); function setup() { fs.mkdirSync(outputDir, { recursive: true }); }`,
          errors: [
            {
              messageId: "requireTryCatch",
              data: { arg: "outputDir" },
              suggestions: [
                {
                  messageId: "wrapInTryCatch",
                  output: `const fs = require("fs"); function setup() { try {\n  fs.mkdirSync(outputDir, { recursive: true });\n} catch (err) {\n  // TODO: handle filesystem failure for this fs.mkdirSync call.\n  throw new Error(\n    "fs.mkdirSync failed: " + (err instanceof Error ? err.message : String(err)),\n    { cause: err },\n  );\n} }`,
                },
              ],
            },
          ],
        },
      ],
    });
  });

  it("invalid: destructured mkdirSync outside try is flagged", () => {
    cjsRuleTester.run("require-mkdirsync-try-catch", requireMkdirSyncTryCatchRule, {
      valid: [],
      invalid: [
        {
          code: `const { mkdirSync } = require("fs"); mkdirSync(dir, { recursive: true });`,
          errors: [
            {
              messageId: "requireTryCatch",
              data: { arg: "dir" },
              suggestions: [
                {
                  messageId: "wrapInTryCatch",
                  output: `const { mkdirSync } = require("fs"); try {\n  mkdirSync(dir, { recursive: true });\n} catch (err) {\n  // TODO: handle filesystem failure for this fs.mkdirSync call.\n  throw new Error(\n    "fs.mkdirSync failed: " + (err instanceof Error ? err.message : String(err)),\n    { cause: err },\n  );\n}`,
                },
              ],
            },
          ],
        },
        {
          code: `const { mkdirSync } = require("node:fs"); mkdirSync(dir);`,
          errors: [
            {
              messageId: "requireTryCatchNonRecursive",
              data: { arg: "dir" },
              suggestions: [
                {
                  messageId: "wrapInTryCatch",
                  output: `const { mkdirSync } = require("node:fs"); try {\n  mkdirSync(dir);\n} catch (err) {\n  // TODO: inspect err.code for EEXIST and handle filesystem failure for this fs.mkdirSync call.\n  throw new Error(\n    "fs.mkdirSync failed: " + (err instanceof Error ? err.message : String(err)),\n    { cause: err },\n  );\n}`,
                },
              ],
            },
          ],
        },
      ],
    });
  });

  it("distinguishes known non-recursive options from recursive or unknown options", () => {
    const suggestion = (call: string, todo: string) =>
      `try {\n  ${call};\n} catch (err) {\n  // TODO: ${todo}\n  throw new Error(\n    "fs.mkdirSync failed: " + (err instanceof Error ? err.message : String(err)),\n    { cause: err },\n  );\n}`;

    cjsRuleTester.run("require-mkdirsync-try-catch", requireMkdirSyncTryCatchRule, {
      valid: [],
      invalid: [
        ...[
          "fs.mkdirSync(dir)",
          "fs.mkdirSync(dir, { mode: 0o700 })",
          "fs.mkdirSync(dir, { recursive: false })",
          `fs.mkdirSync(dir, { "recursive": false })`,
          "fs.mkdirSync(dir, { recursive: undefined })",
          "fs.mkdirSync(dir, { recursive: 0 })",
          "fs.mkdirSync(dir, { recursive: null })",
          `fs.mkdirSync(dir, { ["recursive"]: false })`,
          `fs.mkdirSync(dir, { ["mode"]: 0o700, ["recursive"]: 0 })`,
          "fs.mkdirSync(dir, 0o700)",
          `fs.mkdirSync(dir, "755")`,
          "fs.mkdirSync(dir, null)",
          "fs.mkdirSync(dir, undefined)",
        ].map(call => ({
          code: `${call};`,
          errors: [
            {
              messageId: "requireTryCatchNonRecursive",
              data: { arg: "dir" },
              suggestions: [
                {
                  messageId: "wrapInTryCatch",
                  output: suggestion(call, "inspect err.code for EEXIST and handle filesystem failure for this fs.mkdirSync call."),
                },
              ],
            },
          ],
        })),
        ...[
          "fs.mkdirSync(dir, { recursive: true })",
          "fs.mkdirSync(dir, options)",
          "fs.mkdirSync(dir, { ...options })",
          "fs.mkdirSync(dir, { recursive: true, ...options })",
          "fs.mkdirSync(dir, { [key]: true })",
          `fs.mkdirSync(dir, { ["recursive"]: true })`,
          `fs.mkdirSync(dir, { ["recursive"]: recursiveOption })`,
          "fs.mkdirSync(dir, { recursive: recursiveOption })",
          "fs.mkdirSync(dir, { get recursive() { return false; } })",
          "fs.mkdirSync(dir, { recursive() {} })",
          "fs.mkdirSync(dir, { recursive: false, recursive: true })",
          "fs.mkdirSync(dir, { __proto__: options })",
        ].map(call => ({
          code: `${call};`,
          errors: [
            {
              messageId: "requireTryCatch",
              data: { arg: "dir" },
              suggestions: [
                {
                  messageId: "wrapInTryCatch",
                  output: suggestion(call, "handle filesystem failure for this fs.mkdirSync call."),
                },
              ],
            },
          ],
        })),
        ...["fs.mkdirSync(dir, undefined)", "fs.mkdirSync(dir, { recursive: undefined })"].map(call => ({
          code: `function f(undefined) { ${call}; }`,
          errors: [
            {
              messageId: "requireTryCatch",
              data: { arg: "dir" },
              suggestions: [
                {
                  messageId: "wrapInTryCatch",
                  output: `function f(undefined) { ${suggestion(call, "handle filesystem failure for this fs.mkdirSync call.")} }`,
                },
              ],
            },
          ],
        })),
        {
          code: "fs.mkdirSync(...args);",
          errors: [
            {
              message:
                "Wrap fs.mkdirSync(...args) in try/catch — mkdirSync throws on permission denied, invalid path, or filesystem errors; " +
                "without a call-site try/catch, you lose the original error context and get a generic engine-level stack instead of a specific message with `{ cause }`.",
              suggestions: [
                {
                  messageId: "wrapInTryCatch",
                  output: suggestion("fs.mkdirSync(...args)", "handle filesystem failure for this fs.mkdirSync call."),
                },
              ],
            },
          ],
        },
      ],
    });
  });

  it("invalid: fs.mkdirSync in async function without try is flagged", () => {
    cjsRuleTester.run("require-mkdirsync-try-catch", requireMkdirSyncTryCatchRule, {
      valid: [],
      invalid: [
        {
          code: `const fs = require("fs"); async function run() { fs.mkdirSync(tmpDir, { recursive: true }); }`,
          errors: [
            {
              messageId: "requireTryCatch",
              data: { arg: "tmpDir" },
              suggestions: [
                {
                  messageId: "wrapInTryCatch",
                  output: `const fs = require("fs"); async function run() { try {\n  fs.mkdirSync(tmpDir, { recursive: true });\n} catch (err) {\n  // TODO: handle filesystem failure for this fs.mkdirSync call.\n  throw new Error(\n    "fs.mkdirSync failed: " + (err instanceof Error ? err.message : String(err)),\n    { cause: err },\n  );\n} }`,
                },
              ],
            },
          ],
        },
      ],
    });
  });

  it("invalid: fs.mkdirSync inside try/finally without catch is flagged", () => {
    cjsRuleTester.run("require-mkdirsync-try-catch", requireMkdirSyncTryCatchRule, {
      valid: [],
      invalid: [
        {
          code: `const fs = require("fs"); try { fs.mkdirSync(dir, { recursive: true }); } finally { cleanup(); }`,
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

  it("valid: fs.mkdirSync inside try block passes (ESM)", () => {
    esmRuleTester.run("require-mkdirsync-try-catch", requireMkdirSyncTryCatchRule, {
      valid: [`import * as fs from "fs"; try { fs.mkdirSync(dir, { recursive: true }); } catch (e) {}`],
      invalid: [],
    });
  });

  it("invalid: bare fs.mkdirSync is flagged (ESM)", () => {
    esmRuleTester.run("require-mkdirsync-try-catch", requireMkdirSyncTryCatchRule, {
      valid: [],
      invalid: [
        {
          code: `import * as fs from "fs"; fs.mkdirSync(dir, { recursive: true });`,
          errors: [
            {
              messageId: "requireTryCatch",
              data: { arg: "dir" },
              suggestions: [
                {
                  messageId: "wrapInTryCatch",
                  output: `import * as fs from "fs"; try {\n  fs.mkdirSync(dir, { recursive: true });\n} catch (err) {\n  // TODO: handle filesystem failure for this fs.mkdirSync call.\n  throw new Error(\n    "fs.mkdirSync failed: " + (err instanceof Error ? err.message : String(err)),\n    { cause: err },\n  );\n}`,
                },
              ],
            },
          ],
        },
        {
          code: `import { mkdirSync } from "fs"; mkdirSync(dir, { recursive: true });`,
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
