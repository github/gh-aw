import { RuleTester } from "eslint";
import { describe, it } from "vitest";
import { requireRealpathSyncTryCatchRule } from "./require-realpathsync-try-catch";

const cjsRuleTester = new RuleTester({ languageOptions: { ecmaVersion: 2022, sourceType: "commonjs" } });
const esmRuleTester = new RuleTester({ languageOptions: { ecmaVersion: 2022, sourceType: "module" } });

describe("require-realpathsync-try-catch", () => {
  it("allows calls inside try/catch and ignores non-fs receivers", () => {
    cjsRuleTester.run("require-realpathsync-try-catch", requireRealpathSyncTryCatchRule, {
      valid: [
        `const fs = require("fs"); try { fs.realpathSync(path); } catch (e) {}`,
        `const { realpathSync } = require("node:fs"); try { realpathSync(path); } catch (e) {}`,
        `mockFs.realpathSync(path);`,
        `const fs = require("mock-fs"); fs.realpathSync(path);`,
        `const fs = require("fs"); const rp = fs.realpathSync; try { rp(path); } catch (e) {}`,
        `const fs = require("fs"); try { fs.realpathSync.native(path); } catch (e) {}`,
        `const fs = require("fs"); try { fs.realpathSync?.(path); } catch (e) {}`,
        `const mockFs = require("mock-fs"); mockFs.realpathSync.native(path);`,
        `const fs = require("fs"); let rp = fs.realpathSync; rp = other; rp(path);`,
        `try { try {} catch (e) { fs.realpathSync(path); } } catch (e) {}`,
        `try { try {} finally { fs.realpathSync(path); } } catch (e) {}`,
        `try { function run() { try { fs.realpathSync(path); } catch (e) {} } } catch (e) {}`,
        `const fs = require("fs"); const native = fs.realpathSync.native; native(path);`,
        `try { const run = () => fs.realpathSync(path); queueMicrotask(run); } catch (e) {}`,
      ],
      invalid: [],
    });
  });

  it("flags CommonJS calls and suggests rethrowing with the original cause", () => {
    cjsRuleTester.run("require-realpathsync-try-catch", requireRealpathSyncTryCatchRule, {
      valid: [],
      invalid: [
        {
          code: `fs.realpathSync(unresolved);`,
          errors: [
            {
              message: /fs\.realpathSync\(unresolved\).*handle failure.*treat failure as denial/,
              suggestions: [
                {
                  messageId: "wrapInTryCatch",
                  output: `try {
  fs.realpathSync(unresolved);
} catch (err) {
  throw new Error(
    "fs.realpathSync failed: " + (err instanceof Error ? err.message : String(err)),
    { cause: err },
  );
}`,
                },
              ],
            },
          ],
        },
        {
          code: `const fs = require("fs"); fs["realpathSync"](root);`,
          errors: [{ messageId: "requireTryCatch", data: { arg: "root" }, suggestions: 1 }],
        },
        {
          code: `const { realpathSync } = require("fs"); realpathSync(directoryPath);`,
          errors: [{ messageId: "requireTryCatch", data: { arg: "directoryPath" }, suggestions: 1 }],
        },
        {
          code: `const fs = require("fs"); const rp = fs.realpathSync; rp(path);`,
          errors: [{ messageId: "requireTryCatch", data: { arg: "path" }, suggestions: 1 }],
        },
        {
          code: `const fs = require("node:fs"); fs.realpathSync.native(path);`,
          errors: [{ messageId: "requireTryCatch", data: { arg: "path" }, suggestions: 1 }],
        },
        {
          code: `fs["realpathSync"]["native"](path);`,
          errors: [{ messageId: "requireTryCatch", data: { arg: "path" }, suggestions: 1 }],
        },
        {
          code: `const { realpathSync: rp } = require("fs"); rp.native(path);`,
          errors: [{ messageId: "requireTryCatch", data: { arg: "path" }, suggestions: 1 }],
        },
        {
          code: `const fs = require("fs"); fs.realpathSync?.(path);`,
          errors: [{ messageId: "requireTryCatch", data: { arg: "path" }, suggestions: 1 }],
        },
      ],
    });
  });

  it("handles ESM namespace and named imports", () => {
    esmRuleTester.run("require-realpathsync-try-catch", requireRealpathSyncTryCatchRule, {
      valid: [`import * as fs from "fs"; try { fs.realpathSync(path); } catch (e) {}`],
      invalid: [
        {
          code: `import * as fs from "node:fs"; fs.realpathSync(path);`,
          errors: [{ messageId: "requireTryCatch", data: { arg: "path" }, suggestions: 1 }],
        },
        {
          code: `import { realpathSync } from "fs"; realpathSync(path);`,
          errors: [{ messageId: "requireTryCatch", data: { arg: "path" }, suggestions: 1 }],
        },
        {
          code: `import { realpathSync as rp } from "node:fs"; rp.native(path);`,
          errors: [{ messageId: "requireTryCatch", data: { arg: "path" }, suggestions: 1 }],
        },
      ],
    });
  });

  it("flags calls in async functions and try/finally without catch", () => {
    cjsRuleTester.run("require-realpathsync-try-catch", requireRealpathSyncTryCatchRule, {
      valid: [],
      invalid: [
        {
          code: `async function run() { fs.realpathSync(path); }`,
          errors: [{ messageId: "requireTryCatch", suggestions: 1 }],
        },
        {
          code: `try { fs.realpathSync(path); } finally { cleanup(); }`,
          errors: [{ messageId: "requireTryCatch", suggestions: 1 }],
        },
        {
          code: `try {} catch (e) { fs.realpathSync(path); }`,
          errors: [{ messageId: "requireTryCatch", suggestions: 1 }],
        },
        {
          code: `try {} catch (e) {} finally { fs.realpathSync(path); }`,
          errors: [{ messageId: "requireTryCatch", suggestions: 1 }],
        },
        {
          code: `try { function run() { fs.realpathSync(path); } } catch (e) {}`,
          errors: [{ messageId: "requireTryCatch", suggestions: 1 }],
        },
        {
          code: `try { function run() { return fs.realpathSync(path); } run(); } catch (e) {}`,
          errors: [{ messageId: "requireTryCatch", suggestions: 1 }],
        },
      ],
    });
  });

  it("preserves declaration scope and avoids unsafe declaration suggestions", () => {
    cjsRuleTester.run("require-realpathsync-try-catch", requireRealpathSyncTryCatchRule, {
      valid: [],
      invalid: [
        {
          code: `function run() {
    const root = fs.realpathSync(path);
    return root;
  }`,
          errors: [
            {
              messageId: "requireTryCatch",
              suggestions: [
                {
                  messageId: "wrapInTryCatch",
                  output: `function run() {
    let root;
    try {
      root = fs.realpathSync(path);
    } catch (err) {
      throw new Error(
        "fs.realpathSync failed: " + (err instanceof Error ? err.message : String(err)),
        { cause: err },
      );
    }
    return root;
  }`,
                },
              ],
            },
          ],
        },
        {
          code: `function run() {
    let root = fs.realpathSync(path);
    return root;
  }`,
          errors: [
            {
              messageId: "requireTryCatch",
              suggestions: [
                {
                  messageId: "wrapInTryCatch",
                  output: `function run() {
    let root;
    try {
      root = fs.realpathSync(path);
    } catch (err) {
      throw new Error(
        "fs.realpathSync failed: " + (err instanceof Error ? err.message : String(err)),
        { cause: err },
      );
    }
    return root;
  }`,
                },
              ],
            },
          ],
        },
        {
          code: `function run() { let root; root = fs.realpathSync(path); return root; }`,
          errors: [{ messageId: "requireTryCatch", suggestions: 1 }],
        },
        {
          code: `function run() { const root = fs.realpathSync(path), other = root; return other; }`,
          errors: [{ messageId: "requireTryCatch", suggestions: 0 }],
        },
        {
          code: `function run() { const root = fs.realpathSync(root); return root; }`,
          errors: [{ messageId: "requireTryCatch", suggestions: 0 }],
        },
        {
          code: `function run() { use(root); const root = fs.realpathSync(path); }`,
          errors: [{ messageId: "requireTryCatch", suggestions: 0 }],
        },
        {
          code: `function run() { const { root } = fs.realpathSync(path); return root; }`,
          errors: [{ messageId: "requireTryCatch", suggestions: 0 }],
        },
        {
          code: `function run() { const root = normalize(fs.realpathSync(path)); return root; }`,
          errors: [{ messageId: "requireTryCatch", suggestions: 0 }],
        },
        {
          code: `function run() { const /* preserve */ root = fs.realpathSync(path); return root; }`,
          errors: [{ messageId: "requireTryCatch", suggestions: 0 }],
        },
        {
          code: `for (let root = fs.realpathSync(path); root; root = null) {}`,
          errors: [{ messageId: "requireTryCatch", suggestions: 0 }],
        },
        {
          code: `const root = fs.realpathSync(path);`,
          errors: [{ messageId: "requireTryCatch", suggestions: 0 }],
        },
      ],
    });
  });
});
