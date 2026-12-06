import { Linter, RuleTester } from "eslint";
import { describe, expect, it } from "vitest";
import { noPathStartsWithoutSeparatorRule } from "./no-path-startswith-without-separator";

const ruleTester = new RuleTester({ languageOptions: { ecmaVersion: 2022, sourceType: "commonjs" } });

describe("no-path-startswith-without-separator", () => {
  it("uses the correct docs URL", () => {
    expect(noPathStartsWithoutSeparatorRule.meta.docs.url).toBe("https://github.com/github/gh-aw/tree/main/eslint-factory#no-path-startswith-without-separator");
  });

  it("validates path containment checks", () => {
    ruleTester.run("no-path-startswith-without-separator", noPathStartsWithoutSeparatorRule, {
      valid: [
        `const root = path.resolve(base) + path.sep; if (!dest.startsWith(root)) {}`,
        `const root = path.resolve(base); if (dest.startsWith(root + path.sep)) {}`,
        "const root = path.resolve(base); if (dest.startsWith(`${root}${path.sep}`)) {}",
        `if (dest.startsWith(path.join(base, path.sep))) {}`,
        `if (dest.startsWith(path.normalize("/work/repo/"))) {}`,
        `if (dest.startsWith(path.normalize(dir + path.sep))) {}`,
        "if (dest.startsWith(path.join(base, `${name}/`))) {}",
        `if (dest.startsWith(path.join(base, "a" + path.sep))) {}`,
        `const root = path.join(base, "a" + "/" + path.sep); dest.startsWith(root);`,
        `const root = path.join(base, path.sep); dest.startsWith(root);`,
        `const root = path.normalize("/work/repo/"); dest.startsWith(root);`,
        `dest.startsWith(path.resolve("/"));`,
        `const root = path.resolve("/"); dest.startsWith(root);`,
        `dest.startsWith(path.normalize("/"));`,
        `if (path.resolve(target).startsWith("/tmp/gh-aw/")) {}`,
        `function f(root) { return file.startsWith(root); }`,
        `const prefix = "github/gh-aw/"; s.startsWith(prefix);`,
        `let root = path.resolve(a); root = root + path.sep; dest.startsWith(root);`,
        `let root = path.resolve(a); if (condition) root = other; dest.startsWith(root);`,
        `var root = path.resolve(a); var root = other; dest.startsWith(root);`,
        `function f(root) { if (condition) root = path.resolve(a); return dest.startsWith(root); }`,
      ].map(code => `const path = require("path"); ${code}`),
      invalid: [
        { code: `const root = path.resolve(base); if (!dest.startsWith(root)) {}`, errors: [{ messageId: "noBarePathPrefix" }] },
        { code: `if (dest.startsWith(path.resolve(base))) {}`, errors: [{ messageId: "noBarePathPrefix" }] },
        { code: `const root = path.join(a, "b"); dest.startsWith(root);`, errors: [{ messageId: "noBarePathPrefix" }] },
        { code: `const root = path.normalize(a); dest.startsWith(root);`, errors: [{ messageId: "noBarePathPrefix" }] },
        { code: `if (dest.startsWith(path.join(base, "child"))) {}`, errors: [{ messageId: "noBarePathPrefix" }] },
        { code: `const root = path.normalize("/work/repo"); dest.startsWith(root);`, errors: [{ messageId: "noBarePathPrefix" }] },
        { code: `if (dest.startsWith(path.normalize("C:\\\\work\\\\repo\\\\"))) {}`, errors: [{ messageId: "noBarePathPrefix" }] },
        { code: "if (dest.startsWith(path.join(base, `${name}\\\\`))) {}", errors: [{ messageId: "noBarePathPrefix" }] },
        { code: `if (dest.startsWith(path.join(base, "repo\\\\"))) {}`, errors: [{ messageId: "noBarePathPrefix" }] },
        { code: `if (dest.startsWith(path.normalize(dir + "\\\\"))) {}`, errors: [{ messageId: "noBarePathPrefix" }] },
        { code: `const root = path.join(base, "repo\\\\"); dest.startsWith(root);`, errors: [{ messageId: "noBarePathPrefix" }] },
        { code: `if (dest.startsWith(path.resolve(base, "child/"))) {}`, errors: [{ messageId: "noBarePathPrefix" }] },
        { code: `if (dest.startsWith(path.join(base, ""))) {}`, errors: [{ messageId: "noBarePathPrefix" }] },
        { code: `if (dest.startsWith(path.join(base, "."))) {}`, errors: [{ messageId: "noBarePathPrefix" }] },
        { code: `if (dest.startsWith(path.normalize(path.sep + dir))) {}`, errors: [{ messageId: "noBarePathPrefix" }] },
        { code: "if (dest.startsWith(path.join(base, `${name}/child`))) {}", errors: [{ messageId: "noBarePathPrefix" }] },
        { code: `if (dest.startsWith(path.join(base, path.sep - 1))) {}`, errors: [{ messageId: "noBarePathPrefix" }] },
      ].map((test, index) => ({
        ...test,
        code: `const path = require("path"); ${test.code}`,
        errors: test.errors.map(error => ({ ...error, suggestions: [0, 2, 3, 5, 10].includes(index) ? 1 : 2 })),
      })),
    });
  });

  it("resolves path module bindings and respects shadows", () => {
    ruleTester.run("no-path-startswith-without-separator", noPathStartsWithoutSeparatorRule, {
      valid: [
        `function f(path) { return dest.startsWith(path.resolve(root)); }`,
        `const path = other; dest.startsWith(path.join(root));`,
        `dest.startsWith(path.resolve(root));`,
        `const nodePath = require("other"); dest.startsWith(nodePath.resolve(root));`,
        `function f(require) { const path = require("path"); return dest.startsWith(path.resolve(root)); }`,
        `require = () => ({ resolve: () => "prefix" }); const p = require("path"); dest.startsWith(p.resolve(root));`,
        `const path = require("path"); function f(path) { return dest.startsWith(path.resolve(root)); }`,
        `const { resolve } = other; dest.startsWith(resolve(root));`,
        `let path = require("path"); path = other; dest.startsWith(path.resolve(root));`,
        `const nodePath = require("node:path"); dest.startsWith(nodePath.join(root, nodePath.sep));`,
        `const { join: j, sep } = require("path"); dest.startsWith(j(root, sep));`,
        `const path = require("path"); dest.startsWith(path.posix.normalize("/repo/"));`,
        `const path = require("path"); dest.startsWith(path.win32.join(root, path.win32.sep));`,
        String.raw`const p = require("path/win32"); dest.startsWith(p.normalize("\\"));`,
        `const { resolve } = require("path/posix"); dest.startsWith(resolve("/"));`,
        String.raw`const p = require("path/win32"); dest.startsWith(p.normalize("C:\\repo\\")); dest.startsWith(p.join(root, "\\"));`,
        String.raw`const { join } = require("node:path/win32"); dest.startsWith(join(root, "\\"));`,
        `const path = require("path"); dest.startsWith(path.join(root, "/"));`,
        `const path = require("path"); dest.startsWith(path.join(root, path.posix.sep));`,
        `const { posix: { sep } } = require("node:path"); const p = require("path"); dest.startsWith(p.join(root, sep));`,
        `const { posix: { resolve } } = other; dest.startsWith(resolve(root));`,
        `const { posix: { resolve } } = require("path"); function f(resolve) { return dest.startsWith(resolve(root)); }`,
        `const path = require("path"); const root = path.resolve(base); { let path = other; dest.startsWith(root + path.sep); }`,
        `const { join: j, sep } = require("path"); dest.startsWith(j(root, name + sep));`,
        `const { "join": j, "sep": separator } = require("path"); dest.startsWith(j(root, separator));`,
        String.raw`const p = require("path/win32"); dest.startsWith(p.join(root, name + "\\"));`,
        "const p = require('path/win32'); dest.startsWith(p.join(root, `${name}\\\\`));",
      ],
      invalid: [
        `const nodePath = require("node:path"); nodePath.resolve(p).startsWith(nodePath.resolve(root));`,
        `const { resolve } = require("path"); resolve(p).startsWith(resolve(root));`,
        `const { join: j, normalize: n } = require("node:path"); dest.startsWith(j(root)); dest.startsWith(n(root));`,
        `const path = require("path"); path.posix.join(a, b).startsWith(path.posix.join(root));`,
        `const path = require("node:path"); dest.startsWith(path.win32.normalize(root));`,
        `dest.startsWith(require("path").resolve(root));`,
        `dest.startsWith(require("node:path").win32.join(root));`,
        `const path = require("path"); const { resolve: r } = path.posix; const root = r(base); dest.startsWith(root);`,
        `const p = require("path"); const alias = p; dest.startsWith(alias.resolve(root));`,
        `const path = require("path"); dest.startsWith(path.join(root, unrelated.sep));`,
        `const p = require("path/posix"); dest.startsWith(p.resolve(root));`,
        `const p = require("node:path/win32"); dest.startsWith(p.join(root));`,
        String.raw`const p = require("path/posix"); dest.startsWith(p.join(root, "\\"));`,
        `const path = require("path"); dest.startsWith(path.posix.join(root, path.win32.sep));`,
        `const { posix: { resolve: r } } = require("path"); dest.startsWith(r(root));`,
        `const { win32: { join: j } } = require("node:path"); dest.startsWith(j(root));`,
        `const path = require("path"); dest.startsWith(path.posix.join(root, name + path.win32.sep));`,
        String.raw`const p = require("path/posix"); dest.startsWith(p.join(root, name + "\\"));`,
        "const p = require('path/posix'); dest.startsWith(p.join(root, `${name}\\\\`));",
        `const p = require("path"); dest.startsWith(p.win32.normalize("C:/repo/"));`,
        "const p = require('path'); dest.startsWith(p.win32.join(root, `${name}/`));",
        `const p = require("path"); dest.startsWith(p.win32.join(root, p.posix.sep));`,
        `const { "resolve": r } = require("path"); dest.startsWith(r(root));`,
        `const path = require("path"); dest.startsWith(path.resolve("/", "child"));`,
        String.raw`const p = require("path/posix"); dest.startsWith(p.resolve("\\"));`,
        `const path = require("path"); dest.startsWith(path.win32.normalize("/"));`,
        `const path = require("path"); dest.startsWith(path.win32.resolve("/"));`,
        String.raw`const p = require("path/win32"); dest.startsWith(p.resolve("\\"));`,
      ].map((code, index) => ({
        code,
        errors: Array.from({ length: index === 2 ? 2 : 1 }, () => ({
          messageId: "noBarePathPrefix",
          suggestions: [0, 3].includes(index) ? 1 : [4, 8, 9, 10, 11, 12, 13, 16, 17, 18, 19, 20, 21, 23, 24].includes(index) ? 2 : 0,
        })),
      })),
    });
  });

  it("resolves ES module imports", () => {
    const esmRuleTester = new RuleTester({ languageOptions: { ecmaVersion: 2022, sourceType: "module" } });
    esmRuleTester.run("no-path-startswith-without-separator", noPathStartsWithoutSeparatorRule, {
      valid: [
        `import path from "other"; dest.startsWith(path.resolve(root));`,
        `import path from "path"; function f(path) { return dest.startsWith(path.resolve(root)); }`,
        `import path from "node:path"; dest.startsWith(path.posix.join(root, path.posix.sep));`,
        `import { join as j, sep as separator } from "node:path"; dest.startsWith(j(root, separator));`,
        `require = fake; const p = require("path"); dest.startsWith(p.resolve(root));`,
        `import root from "other"; dest.startsWith(root);`,
      ],
      invalid: [
        `import nodePath from "path"; dest.startsWith(nodePath.resolve(root));`,
        `import p from "node:path"; dest.startsWith(p.win32.join(root));`,
        `import * as p from "path"; dest.startsWith(p.normalize(root));`,
        `import { resolve as r } from "node:path"; dest.startsWith(r(root));`,
        `import p from "node:path/posix"; dest.startsWith(p.resolve(root));`,
        `import p from "path/win32"; dest.startsWith(p.resolve(root));`,
        `import { default as p } from "node:path"; dest.startsWith(p.resolve(root));`,
        `dest.startsWith(require("path").resolve(root));`,
      ].map((code, index) => ({ code, errors: [{ messageId: "noBarePathPrefix", suggestions: [0, 1, 2, 4, 5, 6].includes(index) ? 2 : 0 }] })),
    });
  });

  it("suggests the separator of the path object used by a direct call", () => {
    ruleTester.run("no-path-startswith-without-separator", noPathStartsWithoutSeparatorRule, {
      valid: [],
      invalid: [
        {
          code: `const nodePath = require("node:path"); dest.startsWith(nodePath.resolve(root));`,
          errors: [
            {
              messageId: "noBarePathPrefix",
              data: { name: "nodePath.resolve(root)" },
              suggestions: [
                { messageId: "appendSeparator", output: `const nodePath = require("node:path"); dest.startsWith(nodePath.join(nodePath.resolve(root), nodePath.sep));` },
                { messageId: "includeRoot", output: `const nodePath = require("node:path"); ((value, root, sep) => value === root || value.startsWith(root.endsWith(sep) ? root : root + sep))(dest, nodePath.resolve(root), nodePath.sep);` },
              ],
            },
          ],
        },
        {
          code: `const p = require("path"); dest.startsWith(p.win32.join(root));`,
          errors: [
            {
              messageId: "noBarePathPrefix",
              data: { name: "p.win32.join(root)" },
              suggestions: [
                { messageId: "appendSeparator", output: `const p = require("path"); dest.startsWith(p.win32.join(p.win32.join(root), p.win32.sep));` },
                { messageId: "includeRoot", output: `const p = require("path"); ((value, root, sep) => value === root || value.startsWith(root.endsWith(sep) ? root : root + sep))(dest, p.win32.join(root), p.win32.sep);` },
              ],
            },
          ],
        },
        {
          code: `const { resolve } = require("path"); dest.startsWith(resolve(root));`,
          errors: [{ messageId: "noBarePathPrefix", data: { name: "resolve(root)" }, suggestions: 0 }],
        },
        {
          code: `const p = require("path"); const root = p.resolve(base); function f(p) { dest.startsWith(root); }`,
          errors: [{ messageId: "noBarePathPrefix", data: { name: "root" }, suggestions: 0 }],
        },
        {
          code: `const pathRoot = require("path"); url.startsWith(pathRoot.resolve(root));`,
          errors: [
            {
              messageId: "noBarePathPrefix",
              data: { name: "pathRoot.resolve(root)" },
              suggestions: [
                { messageId: "appendSeparator", output: `const pathRoot = require("path"); url.startsWith(pathRoot.join(pathRoot.resolve(root), pathRoot.sep));` },
                { messageId: "includeRoot", output: `const pathRoot = require("path"); ((value, root, sep) => value === root || value.startsWith(root.endsWith(sep) ? root : root + sep))(url, pathRoot.resolve(root), pathRoot.sep);` },
              ],
            },
          ],
        },
        {
          code: `const p = require("path"); const root = p.win32.resolve(base); if (!dest.startsWith(root)) {}`,
          errors: [
            {
              messageId: "noBarePathPrefix",
              suggestions: [{ messageId: "includeRoot", output: `const p = require("path"); const root = p.win32.resolve(base); if (!(dest === root || dest.startsWith(root.endsWith(p.win32.sep) ? root : root + p.win32.sep))) {}` }],
            },
          ],
        },
        {
          code: `const p = require("path"); let root = p.resolve(base); dest.startsWith(root);`,
          errors: [{ messageId: "noBarePathPrefix", suggestions: 0 }],
        },
        {
          code: `const p = require("path"); const root = p.resolve(base); getDest().startsWith(root);`,
          errors: [{ messageId: "noBarePathPrefix", suggestions: 0 }],
        },
        {
          code: `const p = require("path"); const root = p.resolve(base); dest?.startsWith(root);`,
          errors: [{ messageId: "noBarePathPrefix", suggestions: 0 }],
        },
        {
          code: `const p = require("path"); const root = p.resolve(base); dest.startsWith(root, position);`,
          errors: [{ messageId: "noBarePathPrefix", suggestions: 0 }],
        },
        {
          code: `const pathRoot = require("path"); dest.startsWith(pathRoot /* binding */.posix.resolve(root));`,
          errors: [
            {
              messageId: "noBarePathPrefix",
              data: { name: "pathRoot /* binding */.posix.resolve(root)" },
              suggestions: [{ messageId: "appendSeparator", output: `const pathRoot = require("path"); dest.startsWith(pathRoot /* binding */.posix.join(pathRoot /* binding */.posix.resolve(root), pathRoot /* binding */.posix.sep));` }],
            },
          ],
        },
      ],
    });
  });

  it("preserves root separators and evaluates suggested path calls once", () => {
    const linter = new Linter();
    for (const [platform, cases] of [
      [
        "posix",
        [
          ["/", "/child", true],
          ["/work/repo", "/work/repo/child", true],
          ["/work/repo", "/work/repo-evil", false],
          ["/work/repo", "/work/repo", false],
        ],
      ],
      [
        "win32",
        [
          ["C:\\", "C:\\child", true],
          ["C:\\repo", "C:\\repo\\child", true],
          ["C:\\repo", "C:\\repo-evil", false],
          ["C:\\repo", "C:\\repo", false],
        ],
      ],
    ] as const) {
      const code = `const path = require("path"); result = dest.startsWith(path.${platform}.resolve(next()));`;
      const [diagnostic] = linter.verify(code, {
        languageOptions: { ecmaVersion: 2022, sourceType: "commonjs" },
        plugins: { test: { rules: { rule: noPathStartsWithoutSeparatorRule } } },
        rules: { "test/rule": "error" },
      });
      const fix = diagnostic.suggestions![0].fix;
      const output = code.slice(0, fix.range[0]) + fix.text + code.slice(fix.range[1]);
      for (const [root, dest, expected] of cases) {
        let calls = 0;
        const result = Function(
          "require",
          "dest",
          "next",
          `let result; ${output} return result;`
        )(require, dest, () => {
          calls++;
          return root;
        });
        expect(result).toBe(expected);
        expect(calls).toBe(1);
      }
    }
  });

  it("includes the root and descendants in equality-aware suggestions", () => {
    const linter = new Linter();
    for (const [platform, cases] of [
      [
        "posix",
        [
          ["/", "/child", true],
          ["/work/repo", "/work/repo", true],
          ["/work/repo", "/work/repo/child", true],
          ["/work/repo", "/work/repo-evil", false],
        ],
      ],
      [
        "win32",
        [
          ["C:\\", "C:\\child", true],
          ["C:\\repo", "C:\\repo", true],
          ["C:\\repo", "C:\\repo\\child", true],
          ["C:\\repo", "C:\\repo-evil", false],
        ],
      ],
    ] as const) {
      for (const direct of [true, false]) {
        const code = `const path = require("path"); ${direct ? "" : `const root = path.${platform}.resolve(next()); `}result = dest.startsWith(${direct ? `path.${platform}.resolve(next())` : "root"});`;
        const [diagnostic] = linter.verify(code, {
          languageOptions: { ecmaVersion: 2022, sourceType: "commonjs" },
          plugins: { test: { rules: { rule: noPathStartsWithoutSeparatorRule } } },
          rules: { "test/rule": "error" },
        });
        const fix = diagnostic.suggestions!.find(suggestion => suggestion.messageId === "includeRoot")!.fix;
        const output = code.slice(0, fix.range[0]) + fix.text + code.slice(fix.range[1]);
        for (const [root, dest, expected] of cases) {
          let calls = 0;
          const result = Function(
            "require",
            "dest",
            "next",
            `let result; ${output} return result;`
          )(require, dest, () => {
            calls++;
            return root;
          });
          expect(result).toBe(expected);
          expect(calls).toBe(1);
        }
      }
    }
  });

  it("keeps equality suggestions safe at semicolonless statement boundaries", () => {
    const linter = new Linter();
    for (const direct of [true, false]) {
      const call = `dest.startsWith(${direct ? 'p.resolve("/repo")' : "root"})`;
      for (const body of [
        `const root = p.resolve("/repo")\n${call}`,
        `const root = p.resolve("/repo")\nevents.push("before")\n${call}`,
        `const root = p.resolve("/repo")\nif (true) ${call}`,
        `const root = p.resolve("/repo")\nif (false) ${call}; else events.push("else")`,
        `const root = p.resolve("/repo")\nswitch (1) { case 1: events.push("before")\n${call} }`,
        `const root = p.resolve("/repo");\n(${call})`,
        `const root = p.resolve("/repo")\nconst result = ${call}`,
      ]) {
        const code = `const p = require("path"); ${body}`;
        const [diagnostic] = linter.verify(code, {
          languageOptions: { ecmaVersion: 2022, sourceType: "commonjs" },
          plugins: { test: { rules: { rule: noPathStartsWithoutSeparatorRule } } },
          rules: { "test/rule": "error" },
        });
        const suggestion = diagnostic.suggestions!.find(item => item.messageId === "includeRoot")!;
        expect(suggestion.desc).toContain("Lexical check only");
        expect(suggestion.desc).toContain("resolve both paths first");
        const { range, text } = suggestion.fix;
        const output = code.slice(0, range[0]) + text + code.slice(range[1]);
        const events: string[] = [];
        const dest = {
          startsWith(prefix: string) {
            events.push("checked");
            return "/repo/child".startsWith(prefix);
          },
        };
        Function("require", "dest", "events", output)(require, dest, events);
        expect(events).toEqual(body.includes("if (false)") ? ["else"] : body.includes('events.push("before")') ? ["before", "checked"] : ["checked"]);
      }
    }
  });
});
