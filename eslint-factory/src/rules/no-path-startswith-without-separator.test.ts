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
        errors: test.errors.map(error => ({ ...error, suggestions: [1, 4, 6, 7, 8, 9, 11, 12, 13, 14, 15, 16].includes(index) ? 1 : 0 })),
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
          suggestions: [0, 3, 4, 8, 9, 10, 11, 12, 13, 16, 17, 18, 19, 20, 21, 23, 24].includes(index) ? 1 : 0,
        })),
      })),
    });
  });

  it("recognizes equivalent prefix checks without flagging non-prefix searches", () => {
    const checks = [
      (root: string) => `dest["startsWith"](${root})`,
      (root: string) => `String.prototype.startsWith.call(dest, ${root})`,
      (root: string) => `String["prototype"]["startsWith"]["call"](dest, ${root})`,
      ...["===", "!==", "==", "!="].flatMap(operator => [
        (root: string) => `dest.indexOf(${root}) ${operator} 0`,
        (root: string) => `dest?.indexOf(${root}) ${operator} 0`,
        (root: string) => `0 ${operator} dest.indexOf(${root}, 0)`,
        (root: string) => `dest.lastIndexOf(${root}, 0) ${operator} 0`,
        (root: string) => `dest?.lastIndexOf(${root}, 0) ${operator} 0`,
        (root: string) => `0 ${operator} dest.lastIndexOf(${root}, 0)`,
        (root: string) => `dest.slice(0, (${root}).length) ${operator} ${root}`,
        (root: string) => `dest?.slice(0, (${root}).length) ${operator} ${root}`,
        (root: string) => `${root} ${operator} dest.slice(0, (${root}).length)`,
      ]),
    ];
    const prelude = `const path = require("path"); const root = path.resolve(base); const dest = path.resolve(target);`;
    ruleTester.run("no-path-startswith-without-separator", noPathStartsWithoutSeparatorRule, {
      valid: [
        ...checks.flatMap(check => ["root + path.sep", "path.join(base, path.sep)", "path.normalize('/repo/')", "path.resolve('/')", "'prefix'"].map(root => `${prelude} ${check(root)};`)),
        ...[
          `dest.indexOf(root)`,
          `dest.indexOf(root) === -1`,
          `dest.indexOf(root, 1) === 0`,
          `dest.lastIndexOf(root) === 0`,
          `dest.lastIndexOf(root, 1) === 0`,
          `[root].indexOf(path.resolve(base)) === 0`,
          `[root].lastIndexOf(path.resolve(base), 0) === 0`,
          `const roots = [root]; const alias = roots; alias.indexOf(root) === 0`,
          `const roots = [root]; roots.lastIndexOf(root, 0) !== 0`,
          `allowedRoots.indexOf(path.resolve(candidate)) === 0`,
          `allowedRoots?.lastIndexOf(path.resolve(candidate), 0) === 0`,
          `let value = []; value = input; value.indexOf(root) === 0`,
          `let a = b; let b = a; a.indexOf(root) === 0`,
          `const [value] = [unknown]; value.indexOf(root) === 0;`,
          `const [...value] = ['a']; value.indexOf(root) === 0;`,
          `const [value] = [...values, 'a']; value.indexOf(root) === 0;`,
          `dest.slice(1, root.length) === root`,
          `dest.slice(0, other.length) === root`,
          `dest.slice(0, root.length + 1) === root`,
          `dest.slice(0, root.length) === other`,
          `dest[method](root)`,
          `other.prototype.startsWith.call(dest, root)`,
          `function f(String) { return String.prototype.startsWith.call(dest, root); }`,
          `String = other; String.prototype.startsWith.call(dest, root)`,
        ].map(code => `${prelude} ${code};`),
        ...checks.map(check => `const path = require("other"); const root = path.resolve(base); const dest = "value"; ${check("root")};`),
      ],
      invalid: [
        ...checks.flatMap(check =>
          ["root", "path.resolve(base)", "path.join(base, 'child')", "path.normalize(base)"].map(root => ({
            code: `${prelude} ${check(root)};`,
            errors: [{ messageId: "noBarePathPrefix", suggestions: root === "root" || check(root).includes("slice(") ? 0 : 1 }],
          }))
        ),
        {
          code: `${prelude} dest.slice(0, path.resolve( base /* length */ ).length) === path.resolve(base);`,
          errors: [{ messageId: "noBarePathPrefix", suggestions: 0 }],
        },
        {
          code: `${prelude} const [value] = ['/work/repo-evil']; value.indexOf(root) === 0; value.lastIndexOf(root, 0) === 0;`,
          errors: [
            { messageId: "noBarePathPrefix", suggestions: 0 },
            { messageId: "noBarePathPrefix", suggestions: 0 },
          ],
        },
        {
          code: `${prelude} const value = '/work/repo-evil'; const alias = value; alias.indexOf(path.resolve(base)) === 0;`,
          errors: [{ messageId: "noBarePathPrefix", suggestions: 1 }],
        },
        {
          code: `${prelude} path.resolve(target)?.indexOf(root) === 0;`,
          errors: [{ messageId: "noBarePathPrefix", suggestions: 0 }],
        },
      ],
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
      ].map((code, index) => ({ code, errors: [{ messageId: "noBarePathPrefix", suggestions: [0, 1, 2, 4, 5, 6].includes(index) ? 1 : 0 }] })),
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
              suggestions: [{ messageId: "appendSeparator", output: `const nodePath = require("node:path"); dest.startsWith(nodePath.join(nodePath.resolve(root), nodePath.sep));` }],
            },
          ],
        },
        {
          code: `const p = require("path"); dest.startsWith(p.win32.join(root));`,
          errors: [
            {
              messageId: "noBarePathPrefix",
              data: { name: "p.win32.join(root)" },
              suggestions: [{ messageId: "appendSeparator", output: `const p = require("path"); dest.startsWith(p.win32.join(p.win32.join(root), p.win32.sep));` }],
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
              suggestions: [{ messageId: "appendSeparator", output: `const pathRoot = require("path"); url.startsWith(pathRoot.join(pathRoot.resolve(root), pathRoot.sep));` }],
            },
          ],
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
});
