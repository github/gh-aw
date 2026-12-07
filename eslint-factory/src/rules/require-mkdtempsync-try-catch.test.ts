import { Linter, RuleTester } from "eslint";
import * as tsParser from "@typescript-eslint/parser";
import { describe, expect, it } from "vitest";
import { requireMkdtempSyncTryCatchRule } from "./require-mkdtempsync-try-catch";
import { requireFsSyncTryCatchRule } from "./require-fs-sync-try-catch";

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

function expectedSuggestion(statement: string, methodName = "mkdtempSync"): string {
  return `{\n  let _mkdtempPrefix;\n  try {\n    ${statement}\n  } catch (err) {\n    throw new Error(\n      "fs.${methodName} failed for prefix " + (typeof _mkdtempPrefix === "string" ? _mkdtempPrefix : "<unavailable>") + ": " + (err instanceof Error ? err.message : String(err)),\n      { cause: err },\n    );\n  }\n}`;
}

function expectedDeclaration(name: string, statement: string, methodName = "mkdtempSync"): string {
  return `let ${name};\nlet _mkdtempPrefix;\ntry {\n  ${statement}\n} catch (err) {\n  throw new Error(\n    "fs.${methodName} failed for prefix " + (typeof _mkdtempPrefix === "string" ? _mkdtempPrefix : "<unavailable>") + ": " + (err instanceof Error ? err.message : String(err)),\n    { cause: err },\n  );\n}`;
}

describe("require-mkdtempsync-try-catch", () => {
  for (const methodName of ["mkdtempSync", "mkdtempDisposableSync"]) {
    it(`resolves indirect ${methodName} calls and names the method in suggestions`, () => {
      const forms = [
        { setup: `const fs = require("fs"); const mk = fs.${methodName}; `, call: "mk" },
        { setup: `const fs = require("node:fs"); const { ${methodName} } = fs; `, call: methodName },
        { setup: `const fs = require("fs"); const { ${methodName}: mk } = fs; `, call: "mk" },
        { setup: `const fs = require("fs"); `, call: `(0, fs.${methodName})` },
        { setup: "", call: `(prepare(), (0, fs.${methodName}))` },
        { setup: "", call: `fs.${methodName}` },
        { setup: "", call: `require("node:fs").${methodName}` },
        { setup: `const { ${methodName}: mk } = require("fs"); `, call: "(0, mk)" },
      ];
      cjsRuleTester.run("require-mkdtempsync-try-catch", requireMkdtempSyncTryCatchRule, {
        valid: forms.map(({ setup, call }) => `${setup}try { ${call}(p); } catch (e) {}`),
        invalid: forms.map(({ setup, call }) => ({
          code: `${setup}${call}(p);`,
          errors: [
            {
              messageId: "requireTryCatch",
              data: { methodName },
              suggestions: [
                {
                  messageId: "wrapInTryCatch",
                  data: { methodName },
                  output: `${setup}${expectedSuggestion(`${call}((_mkdtempPrefix = p));`, methodName)}`,
                },
              ],
            },
          ],
        })),
      });
    });

    it(`ignores reassigned and shadowed ${methodName} bindings`, () => {
      cjsRuleTester.run("require-mkdtempsync-try-catch", requireMkdtempSyncTryCatchRule, {
        valid: [
          `const fs = require("fs"); let mk = fs.${methodName}; mk = other; mk(p);`,
          `let fs = require("fs"); fs = mock; const mk = fs.${methodName}; mk(p);`,
          `let fs = require("fs"); fs = mock; fs.${methodName}(p);`,
          `const fs = require("fs"); let { ${methodName}: mk } = fs; mk = other; mk(p);`,
          `let { ${methodName}: mk } = require("fs"); mk = other; (0, mk)(p);`,
          `const fs = require("fs"); const mk = fs.${methodName}; function run(mk) { mk(p); }`,
          `const fs = require("fs"); function run(fs) { const mk = fs.${methodName}; mk(p); }`,
          `const fs = require("fs"); function run(fs) { const { ${methodName}: mk } = fs; mk(p); }`,
          `const fs = require("fs"); function run(fs) { (0, fs.${methodName})(p); }`,
          `function run(require) { const fs = require("fs"); const mk = fs.${methodName}; mk(p); }`,
          `const fs = require("mock-fs"); const { ${methodName}: mk } = fs; mk(p);`,
          `const fs = require("fs"); (fs.${methodName}, other)(p);`,
        ],
        invalid: [],
      });
    });

    it(`resolves ESM ${methodName} extraction and sequence calls`, () => {
      esmRuleTester.run("require-mkdtempsync-try-catch", requireMkdtempSyncTryCatchRule, {
        valid: [
          `import fs from "node:fs"; const mk = fs.${methodName}; try { mk(p); } catch (e) {}`,
          `import * as fs from "fs"; const { ${methodName}: mk } = fs; try { mk(p); } catch (e) {}`,
          `import { ${methodName} as mk } from "fs"; try { (0, mk)(p); } catch (e) {}`,
          `import { ${methodName} as mk } from "fs"; function run(mk) { (0, mk)(p); }`,
        ],
        invalid: [`import fs from "node:fs"; const mk = fs.${methodName}; mk(p);`, `import * as fs from "fs"; const { ${methodName}: mk } = fs; mk(p);`, `import { ${methodName} as mk } from "fs"; (0, mk)(p);`].map(code => ({
          code,
          errors: [{ messageId: "requireTryCatch", data: { methodName }, suggestions: 1 }],
        })),
      });
    });
  }

  it("uses the disposable method name when hoisting a declaration", () => {
    cjsRuleTester.run("require-mkdtempsync-try-catch", requireMkdtempSyncTryCatchRule, {
      valid: [],
      invalid: [
        {
          code: `const dir = fs.mkdtempDisposableSync(prefix);`,
          errors: [
            {
              messageId: "requireTryCatch",
              data: { methodName: "mkdtempDisposableSync" },
              suggestions: [
                {
                  messageId: "hoistConstInTryCatch",
                  data: { methodName: "mkdtempDisposableSync" },
                  output: expectedDeclaration("dir", "dir = fs.mkdtempDisposableSync((_mkdtempPrefix = prefix));", "mkdtempDisposableSync"),
                },
              ],
            },
          ],
        },
      ],
    });
  });

  it("valid: fs.mkdtempSync inside try block passes (CommonJS)", () => {
    cjsRuleTester.run("require-mkdtempsync-try-catch", requireMkdtempSyncTryCatchRule, {
      valid: [
        `const fs = require("fs"); try { fs.mkdtempSync(path.join(os.tmpdir(), "prefix-")); } catch (e) {}`,
        `const fs = require("fs"); function f() { try { fs.mkdtempSync(prefix); } catch (e) {} }`,
        `const fs = require("fs"); try { fs["mkdtempSync"](prefix); } catch (e) {}`,
        `try {} catch (e) { try { fs.mkdtempSync(prefix); } catch (inner) {} }`,
        `try {} finally { try { fs.mkdtempSync(prefix); } catch (inner) {} }`,
        `class Example { static { try { fs.mkdtempSync(prefix); } catch (e) {} } }`,
        `switch (value) { case 1: try { fs.mkdtempSync(prefix); } catch (e) {} break; }`,
      ],
      invalid: [],
    });
  });

  it("valid: destructured mkdtempSync inside try block passes", () => {
    cjsRuleTester.run("require-mkdtempsync-try-catch", requireMkdtempSyncTryCatchRule, {
      valid: [`const { mkdtempSync } = require("fs"); try { mkdtempSync(prefix); } catch (e) {}`, `const { mkdtempSync } = require("node:fs"); try { mkdtempSync(prefix); } catch (e) {}`],
      invalid: [],
    });
  });

  it("valid: non-fs receiver names with mkdtempSync are ignored", () => {
    cjsRuleTester.run("require-mkdtempsync-try-catch", requireMkdtempSyncTryCatchRule, {
      valid: [`mockFs.mkdtempSync(prefix);`, `storage.mkdtempSync(prefix);`, `myObj.mkdtempSync(prefix);`, `const fs = require("mock-fs"); fs.mkdtempSync(prefix);`],
      invalid: [],
    });
  });

  it("valid: other fs methods remain out of scope", () => {
    cjsRuleTester.run("require-mkdtempsync-try-catch", requireMkdtempSyncTryCatchRule, {
      valid: [`fs.existsSync(path);`, `fs.mkdirSync(dir);`, `fs.statSync(path);`, `fs.readdirSync(dir);`],
      invalid: [],
    });
  });

  it("resolves aliases and respects shadowing and callback boundaries", () => {
    cjsRuleTester.run("require-mkdtempsync-try-catch", requireMkdtempSyncTryCatchRule, {
      valid: [
        `const { mkdtempSync: mk } = require("fs"); try { mk(p); } catch (e) {}`,
        `try { require("node:fs").mkdtempSync(p); } catch (e) {}`,
        `function run(fs) { fs.mkdtempSync(p); }`,
        `const fs = require("fs"); function run(fs) { fs.mkdtempSync(p); }`,
        `try { arr.forEach(() => { try { fs.mkdtempSync(p); } catch (e) {} }); } catch (e) {}`,
        `try { arr.forEach(() => fs.mkdtempSync(p)); arr.map(() => fs.mkdtempSync(p)); } catch (e) {}`,
        `try { (() => fs.mkdtempSync(p))(); } catch (e) {}`,
        `require("mock-fs").mkdtempSync(p);`,
        `function run(require) { require("fs").mkdtempSync(p); }`,
        `function run() { const require = loader; require("node:fs").mkdtempSync(p); }`,
      ],
      invalid: [
        {
          code: `const { mkdtempSync: mk } = require("fs"); mk(p);`,
          errors: [{ messageId: "requireTryCatch", suggestions: 1 }],
        },
        {
          code: `require("fs").mkdtempSync(p);`,
          errors: [{ messageId: "requireTryCatch", suggestions: 1 }],
        },
        {
          code: `try { new Worker(() => fs.mkdtempSync(p)); } catch (e) {}`,
          errors: [{ messageId: "requireTryCatch", suggestions: [] }],
        },
        {
          code: `try { arr.forEach(async () => fs.mkdtempSync(p)); } catch (e) {}`,
          errors: [{ messageId: "requireTryCatch", suggestions: [] }],
        },
        {
          code: `fs.mkdtempSync(...args);`,
          errors: [{ messageId: "requireTryCatch", suggestions: [] }],
        },
        {
          code: `fs.mkdtempSync();`,
          errors: [{ messageId: "requireTryCatch", suggestions: [] }],
        },
        {
          code: `try { new Worker(() => { fs.mkdtempSync(p); }); } catch (e) {}`,
          errors: [{ messageId: "requireTryCatch", suggestions: 1 }],
        },
        {
          code: `try { setTimeout(() => { fs.mkdtempSync(p); }, 0); } catch (e) {}`,
          errors: [{ messageId: "requireTryCatch", suggestions: 1 }],
        },
        {
          code: `const tmpDir = fs.mkdtempSync(prefix); try { use(tmpDir); } finally { fs.rmSync(tmpDir); }`,
          errors: [
            {
              message: "Wrap fs.mkdtempSync(...) in try/catch — include the failed directory prefix in the error message and preserve the original error with `{ cause }`; a subsequent cleanup try/finally does not catch creation failures.",
              suggestions: 1,
            },
          ],
        },
      ],
    });
  });

  it("only treats try blocks with a catch as protection", () => {
    cjsRuleTester.run("require-mkdtempsync-try-catch", requireMkdtempSyncTryCatchRule, {
      valid: [`try { try {} catch (e) { fs.mkdtempSync(prefix); } } catch (outer) {}`, `try { try {} finally { fs.mkdtempSync(prefix); } } catch (outer) {}`],
      invalid: [
        {
          code: `try {} catch (e) { fs.mkdtempSync(prefix); }`,
          errors: [{ messageId: "requireTryCatch", suggestions: 1 }],
        },
        {
          code: `try {} catch (e) {} finally { fs.mkdtempSync(prefix); }`,
          errors: [{ messageId: "requireTryCatch", suggestions: 1 }],
        },
        {
          code: `class Example { static { try {} catch (e) { fs.mkdtempSync(prefix); } } }`,
          errors: [{ messageId: "requireTryCatch", suggestions: 1 }],
        },
        {
          code: `switch (value) { case 1: try {} finally { fs.mkdtempSync(prefix); } break; }`,
          errors: [{ messageId: "requireTryCatch", suggestions: 1 }],
        },
      ],
    });
  });

  it("uses a stable diagnostic for long, multiline, missing, and spread arguments", () => {
    const message = "Wrap fs.mkdtempSync(...) in try/catch — include the failed directory prefix in the error message and preserve the original error with `{ cause }`; a subsequent cleanup try/finally does not catch creation failures.";
    cjsRuleTester.run("require-mkdtempsync-try-catch", requireMkdtempSyncTryCatchRule, {
      valid: [],
      invalid: [
        {
          code: `fs.mkdtempSync(path.join(os.tmpdir(), "a-very-long-directory-prefix-for-a-workflow-"));`,
          errors: [{ message, suggestions: 1 }],
        },
        {
          code: `fs.mkdtempSync(path.join(\n  os.tmpdir(),\n  "prefix-"\n));`,
          errors: [{ message, suggestions: 1 }],
        },
        {
          code: `fs.mkdtempSync();`,
          errors: [{ message, suggestions: [] }],
        },
        {
          code: `fs.mkdtempSync(...args);`,
          errors: [{ message, suggestions: [] }],
        },
      ],
    });
  });

  it("hoists single identifier declarations without wrapping the surrounding callback", () => {
    cjsRuleTester.run("require-mkdtempsync-try-catch", requireMkdtempSyncTryCatchRule, {
      valid: [],
      invalid: [
        {
          code: `function setup() { const dir = fs.mkdtempSync(prefix); use(dir); }`,
          errors: [{ messageId: "requireTryCatch", suggestions: [{ messageId: "hoistConstInTryCatch", output: `function setup() { ${expectedDeclaration("dir", "dir = fs.mkdtempSync((_mkdtempPrefix = prefix));")} use(dir); }` }] }],
        },
        {
          code: `it("x", () => { let dir = fs.mkdtempSync(prefix); use(dir); });`,
          errors: [{ messageId: "requireTryCatch", suggestions: [{ messageId: "wrapInTryCatch", output: `it("x", () => { ${expectedDeclaration("dir", "dir = fs.mkdtempSync((_mkdtempPrefix = prefix));")} use(dir); });` }] }],
        },
        {
          code: `const dir = fs.mkdtempSync((prepare(), prefix));`,
          errors: [{ messageId: "requireTryCatch", suggestions: [{ messageId: "hoistConstInTryCatch", output: expectedDeclaration("dir", "dir = fs.mkdtempSync(((_mkdtempPrefix = (prepare(), prefix))));") }] }],
        },
        {
          code: `fs.mkdtempSync((prepare(), prefix));`,
          errors: [{ messageId: "requireTryCatch", suggestions: [{ messageId: "wrapInTryCatch", output: expectedSuggestion("fs.mkdtempSync(((_mkdtempPrefix = (prepare(), prefix))));") }] }],
        },
        ...[
          `it("x", () => { const { dir } = fs.mkdtempSync(prefix); });`,
          `it("x", () => { const dir = fs.mkdtempSync(prefix), other = 1; });`,
          `it("x", () => { const dir = wrap(fs.mkdtempSync(prefix)); });`,
          `it("x", () => fs.mkdtempSync(prefix));`,
          `for (let dir = fs.mkdtempSync(prefix); dir; ) break;`,
          `const dir = fs.mkdtempSync(dir);`,
          `const /* keep */ dir = fs.mkdtempSync(prefix);`,
        ].map(code => ({ code, errors: [{ messageId: "requireTryCatch" as const, suggestions: [] }] })),
      ],
    });
  });

  it("hoists an ESM declaration", () => {
    esmRuleTester.run("require-mkdtempsync-try-catch", requireMkdtempSyncTryCatchRule, {
      valid: [],
      invalid: [
        {
          code: `import { mkdtempSync } from "node:fs"; const dir = mkdtempSync(prefix); use(dir);`,
          errors: [
            { messageId: "requireTryCatch", suggestions: [{ messageId: "hoistConstInTryCatch", output: `import { mkdtempSync } from "node:fs"; ${expectedDeclaration("dir", "dir = mkdtempSync((_mkdtempPrefix = prefix));")} use(dir);` }] },
          ],
        },
        {
          code: `import { mkdtempSync } from "node:fs"; export const dir = mkdtempSync(prefix);`,
          errors: [{ messageId: "requireTryCatch", suggestions: [] }],
        },
      ],
    });
  });

  it("preserves TypeScript annotations when hoisting", () => {
    const tsRuleTester = new RuleTester({ languageOptions: { parser: tsParser, ecmaVersion: 2022, sourceType: "module" } });
    tsRuleTester.run("require-mkdtempsync-try-catch", requireMkdtempSyncTryCatchRule, {
      valid: [],
      invalid: [
        {
          code: `const dir: string = fs.mkdtempSync(prefix); use(dir);`,
          errors: [{ messageId: "requireTryCatch", suggestions: [{ messageId: "hoistConstInTryCatch", output: `${expectedDeclaration("dir: string", "dir = fs.mkdtempSync((_mkdtempPrefix = prefix));")} use(dir);` }] }],
        },
      ],
    });
  });

  it("resolves default fs imports", () => {
    esmRuleTester.run("require-mkdtempsync-try-catch", requireMkdtempSyncTryCatchRule, {
      valid: [`import fs from "node:fs"; try { fs.mkdtempSync(p); } catch (e) {}`],
      invalid: [
        {
          code: `import fs from "node:fs"; fs.mkdtempSync(p);`,
          errors: [{ messageId: "requireTryCatch", suggestions: 1 }],
        },
      ],
    });
  });

  it("invalid: bare fs.mkdtempSync is flagged (CommonJS)", () => {
    cjsRuleTester.run("require-mkdtempsync-try-catch", requireMkdtempSyncTryCatchRule, {
      valid: [],
      invalid: [
        {
          code: `fs.mkdtempSync(path.join(os.tmpdir(), "gh-aw-"));`,
          errors: [
            {
              messageId: "requireTryCatch",
              suggestions: [
                {
                  messageId: "wrapInTryCatch",
                  output: expectedSuggestion(`fs.mkdtempSync((_mkdtempPrefix = path.join(os.tmpdir(), "gh-aw-")));`),
                },
              ],
            },
          ],
        },
        {
          code: `const fs = require("fs"); const tmpDir = fs.mkdtempSync(prefix);`,
          errors: [
            {
              messageId: "requireTryCatch",
              suggestions: 1,
            },
          ],
        },
        {
          code: `const fs = require("fs"); let tmpDir; tmpDir = fs.mkdtempSync(prefix);`,
          errors: [
            {
              messageId: "requireTryCatch",
              suggestions: [
                {
                  messageId: "wrapInTryCatch",
                  output: `const fs = require("fs"); let tmpDir; ${expectedSuggestion("tmpDir = fs.mkdtempSync((_mkdtempPrefix = prefix));")}`,
                },
              ],
            },
          ],
        },
        {
          code: `const fs = require("fs"); function setup() { fs.mkdtempSync(prefix); }`,
          errors: [
            {
              messageId: "requireTryCatch",
              suggestions: [
                {
                  messageId: "wrapInTryCatch",
                  output: `const fs = require("fs"); function setup() { ${expectedSuggestion("fs.mkdtempSync((_mkdtempPrefix = prefix));")} }`,
                },
              ],
            },
          ],
        },
      ],
    });
  });

  it("invalid: destructured mkdtempSync outside try is flagged", () => {
    cjsRuleTester.run("require-mkdtempsync-try-catch", requireMkdtempSyncTryCatchRule, {
      valid: [],
      invalid: [
        {
          code: `const { mkdtempSync } = require("fs"); mkdtempSync(prefix);`,
          errors: [
            {
              messageId: "requireTryCatch",
              suggestions: [
                {
                  messageId: "wrapInTryCatch",
                  output: `const { mkdtempSync } = require("fs"); ${expectedSuggestion("mkdtempSync((_mkdtempPrefix = prefix));")}`,
                },
              ],
            },
          ],
        },
      ],
    });
  });

  it("invalid: fs.mkdtempSync in async function without try is flagged", () => {
    cjsRuleTester.run("require-mkdtempsync-try-catch", requireMkdtempSyncTryCatchRule, {
      valid: [],
      invalid: [
        {
          code: `const fs = require("fs"); async function run() { let tempDir; tempDir = fs.mkdtempSync(prefix); }`,
          errors: [
            {
              messageId: "requireTryCatch",
              suggestions: [
                {
                  messageId: "wrapInTryCatch",
                  output: `const fs = require("fs"); async function run() { let tempDir; ${expectedSuggestion("tempDir = fs.mkdtempSync((_mkdtempPrefix = prefix));")} }`,
                },
              ],
            },
          ],
        },
      ],
    });
  });

  it("invalid: fs.mkdtempSync inside try/finally without catch is flagged", () => {
    cjsRuleTester.run("require-mkdtempsync-try-catch", requireMkdtempSyncTryCatchRule, {
      valid: [],
      invalid: [
        {
          code: `const fs = require("fs"); try { fs.mkdtempSync(prefix); } finally { cleanup(); }`,
          errors: [
            {
              messageId: "requireTryCatch",
              suggestions: 1,
            },
          ],
        },
      ],
    });
  });

  it("valid: fs.mkdtempSync inside try block passes (ESM)", () => {
    esmRuleTester.run("require-mkdtempsync-try-catch", requireMkdtempSyncTryCatchRule, {
      valid: [`import * as fs from "fs"; try { fs.mkdtempSync(prefix); } catch (e) {}`],
      invalid: [],
    });
  });

  it("invalid: bare fs.mkdtempSync is flagged (ESM)", () => {
    esmRuleTester.run("require-mkdtempsync-try-catch", requireMkdtempSyncTryCatchRule, {
      valid: [],
      invalid: [
        {
          code: `import * as fs from "fs"; fs.mkdtempSync(prefix);`,
          errors: [
            {
              messageId: "requireTryCatch",
              suggestions: [
                {
                  messageId: "wrapInTryCatch",
                  output: `import * as fs from "fs"; ${expectedSuggestion("fs.mkdtempSync((_mkdtempPrefix = prefix));")}`,
                },
              ],
            },
          ],
        },
        {
          code: `import { mkdtempSync } from "fs"; mkdtempSync(prefix);`,
          errors: [
            {
              messageId: "requireTryCatch",
              suggestions: 1,
            },
          ],
        },
      ],
    });
  });

  it("detects inline require calls in the fs sync rule", () => {
    cjsRuleTester.run("require-fs-sync-try-catch", requireFsSyncTryCatchRule, {
      valid: [],
      invalid: [{ code: `require("node:fs").readFileSync(0, "utf8");`, errors: [{ messageId: "requireTryCatch", suggestions: 1 }] }],
    });
  });

  it.each(["mkdtempSync", "mkdtempDisposableSync"])("captures the actual prefix once and preserves the original error for %s", methodName => {
    const source = `(0, fs.${methodName})(nextPrefix());`;
    const linter = new Linter();
    const [diagnostic] = linter.verify(source, {
      languageOptions: { ecmaVersion: 2022, sourceType: "commonjs" },
      plugins: { test: { rules: { mkdtemp: requireMkdtempSyncTryCatchRule } } },
      rules: { "test/mkdtemp": "error" },
    });
    const fix = diagnostic.suggestions![0].fix;
    const output = source.slice(0, fix.range[0]) + fix.text + source.slice(fix.range[1]);
    const cause = new Error("denied");
    let evaluations = 0;
    const nextPrefix = () => {
      evaluations++;
      return "/tmp/example-";
    };
    const fs = {
      [methodName]: () => {
        throw cause;
      },
    };
    try {
      new Function("fs", "nextPrefix", output)(fs, nextPrefix);
      throw new Error("expected an error");
    } catch (err) {
      expect(err).toHaveProperty("message", `fs.${methodName} failed for prefix /tmp/example-: denied`);
      expect(err).toHaveProperty("cause", cause);
    }
    expect(evaluations).toBe(1);
  });

  it("keeps the hoisted binding available and evaluates the prefix once", () => {
    const source = `const dir = fs.mkdtempSync(nextPrefix()); return dir;`;
    const [diagnostic] = new Linter().verify(source, {
      languageOptions: { ecmaVersion: 2022, sourceType: "commonjs" },
      plugins: { test: { rules: { mkdtemp: requireMkdtempSyncTryCatchRule } } },
      rules: { "test/mkdtemp": "error" },
    });
    const fix = diagnostic.suggestions![0].fix;
    const output = source.slice(0, fix.range[0]) + fix.text + source.slice(fix.range[1]);
    let evaluations = 0;
    const nextPrefix = () => {
      evaluations++;
      return "/tmp/example-";
    };
    const fs = { mkdtempSync: (prefix: string) => `${prefix}created` };
    expect(new Function("fs", "nextPrefix", output)(fs, nextPrefix)).toBe("/tmp/example-created");
    expect(evaluations).toBe(1);
  });

  it("reports the actual prefix from a sequence expression", () => {
    const source = `const dir = fs.mkdtempSync((prepare(), prefix));`;
    const [diagnostic] = new Linter().verify(source, {
      languageOptions: { ecmaVersion: 2022, sourceType: "commonjs" },
      plugins: { test: { rules: { mkdtemp: requireMkdtempSyncTryCatchRule } } },
      rules: { "test/mkdtemp": "error" },
    });
    const fix = diagnostic.suggestions![0].fix;
    const output = source.slice(0, fix.range[0]) + fix.text + source.slice(fix.range[1]);
    const cause = new Error("denied");
    let evaluations = 0;
    const prepare = () => {
      evaluations++;
      return "wrong";
    };
    const fs = {
      mkdtempSync: (value: string) => {
        expect(value).toBe("actual");
        throw cause;
      },
    };
    expect(() => new Function("fs", "prepare", "prefix", output)(fs, prepare, "actual")).toThrow("fs.mkdtempSync failed for prefix actual: denied");
    expect(evaluations).toBe(1);
  });
});
