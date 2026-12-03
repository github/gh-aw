import { RuleTester } from "eslint";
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
      ].map(test => ({ ...test, code: `const path = require("path"); ${test.code}` })),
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
        String.raw`const p = require("path/win32"); dest.startsWith(p.normalize("C:\\repo\\")); dest.startsWith(p.join(root, "\\"));`,
        String.raw`const { join } = require("node:path/win32"); dest.startsWith(join(root, "\\"));`,
        `const path = require("path"); dest.startsWith(path.join(root, "/"));`,
        `const path = require("path"); dest.startsWith(path.join(root, path.posix.sep));`,
        `const { posix: { sep } } = require("node:path"); const p = require("path"); dest.startsWith(p.join(root, sep));`,
        `const { posix: { resolve } } = other; dest.startsWith(resolve(root));`,
        `const { posix: { resolve } } = require("path"); function f(resolve) { return dest.startsWith(resolve(root)); }`,
        `const path = require("path"); const root = path.resolve(base); { let path = other; dest.startsWith(root + path.sep); }`,
        `const { join: j, sep } = require("path"); dest.startsWith(j(root, name + sep));`,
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
      ].map((code, index) => ({ code, errors: Array.from({ length: index === 2 ? 2 : 1 }, () => ({ messageId: "noBarePathPrefix" })) })),
    });
  });

  it("resolves ES module imports", () => {
    const esmRuleTester = new RuleTester({ languageOptions: { ecmaVersion: 2022, sourceType: "module" } });
    esmRuleTester.run("no-path-startswith-without-separator", noPathStartsWithoutSeparatorRule, {
      valid: [
        `import path from "other"; dest.startsWith(path.resolve(root));`,
        `import path from "path"; function f(path) { return dest.startsWith(path.resolve(root)); }`,
        `import path from "node:path"; dest.startsWith(path.posix.join(root, path.posix.sep));`,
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
      ].map(code => ({ code, errors: [{ messageId: "noBarePathPrefix" }] })),
    });
  });
});
