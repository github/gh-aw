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

  it("recognizes separator-terminated join arguments", () => {
    ruleTester.run("no-path-startswith-without-separator", noPathStartsWithoutSeparatorRule, {
      valid: [
        "dest.startsWith(path.join(base, `${name}/`));",
        "dest.startsWith(path.join(base, name + path.sep));",
        "dest.startsWith(path.join(base, `${name}${path.sep}`));",
        "dest.startsWith(path.join(base, `${name}${nodePath.sep}`));",
        "dest.startsWith(nodePath.join(base, `${name}${separator}`));",
        "dest.startsWith(path.join(base, name + (other + '/')));",
        String.raw`dest.startsWith(path.win32.join(base, "child\\"));`,
        String.raw`dest.startsWith(path.win32.join(base, name + "\\"));`,
        "dest.startsWith(path.win32.join(base, `${name}\\\\`));",
      ].map(code => `const path = require("path"); const nodePath = require("node:path"); const { sep: separator } = nodePath; ${code}`),
      invalid: [
        "dest.startsWith(path.join(base, `${name}/child`));",
        "dest.startsWith(path.join(base, `${name}${path.sep}child`));",
        "dest.startsWith(path.join(base, path.sep + name));",
        "dest.startsWith(path.join(base, name + other));",
        "dest.startsWith(path.join(base, `${name}${other.sep}`));",
        String.raw`dest.startsWith(path.posix.join(base, "child\\"));`,
      ].map(code => ({
        code: `const path = require("path"); ${code}`,
        errors: [{ messageId: "noBarePathPrefix", suggestions: 1 }],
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
        String.raw`const path = require("path"); dest.startsWith(path.win32.join(root, "\\"));`,
        `const path = require("path"); dest.startsWith(path.win32.join(root, "/"));`,
        `const path = require("path"); dest.startsWith(path.win32.join(root, path.posix.sep));`,
        `const path = require("path"); dest.startsWith(path.win32.normalize("C:/repo/")); dest.startsWith(path.win32.normalize("/"));`,
        "const path = require('path'); dest.startsWith(path.win32.join(root, `${name}/`));",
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
        `const { "resolve": r } = require("path"); dest.startsWith(r(root));`,
        `const path = require("path"); dest.startsWith(path.resolve("/", "child"));`,
        String.raw`const p = require("path/posix"); dest.startsWith(p.resolve("\\"));`,
        `const path = require("path"); dest.startsWith(path.win32.resolve("/"));`,
        String.raw`const p = require("path/win32"); dest.startsWith(p.resolve("\\"));`,
      ].map((code, index) => ({
        code,
        errors: Array.from({ length: index === 2 ? 2 : 1 }, () => ({
          messageId: "noBarePathPrefix",
          suggestions: [0, 3, 4, 8, 9, 10, 11, 12, 13, 16, 17, 18, 20, 21].includes(index) ? 1 : 0,
        })),
      })),
    });
  });

  it("tracks bare path values through aliases and writes", () => {
    ruleTester.run("no-path-startswith-without-separator", noPathStartsWithoutSeparatorRule, {
      valid: [
        `const path = require("path"); const root = path.resolve(base); function f(root) { return dest.startsWith(root); }`,
        `const path = require("path"); const root = path.join(base, path.sep); const prefix = root; dest.startsWith(prefix);`,
        `const path = require("path"); let root = path.resolve(base); root += path.sep; dest.startsWith(root);`,
        `const path = require("path"); let root = path.resolve(base); root = root + path.sep; dest.startsWith(root);`,
        `const path = require("path"); let root = path.resolve(base); root = path.join(base, path.sep); dest.startsWith(root);`,
        `const path = require("path"); let root = "prefix"; dest.startsWith(root); root = path.resolve(base);`,
        `const path = require("path"); let root = path.resolve(base); root += path.sep; dest.startsWith(root); root = other;`,
      ],
      invalid: [
        `const path = require("path"); const root = path.resolve(base); const prefix = root; dest.startsWith(prefix);`,
        `const { resolve: r } = require("node:path"); const root = r(base); const prefix = root; dest.startsWith(prefix);`,
        `const p = require("node:path"); let root = p.posix.join(base); dest.startsWith(root); root = other;`,
        `const p = require("path"); let root = p.win32.normalize(base); root = other; dest.startsWith(root);`,
        `const path = require("path"); let root; root = path.resolve(base); dest.startsWith(root);`,
        `const path = require("path"); var root = other; var root = path.resolve(base); dest.startsWith(root);`,
        `const path = require("path"); let root = path.resolve(base); if (condition) root = root + path.sep; dest.startsWith(root);`,
        `const path = require("path"); let root = path.resolve(base); dest.startsWith(root); root = root + path.sep;`,
        `const path = require("path"); let root = path.resolve(base); root = root + path.sep; root = path.resolve(other); dest.startsWith(root);`,
        `const path = require("path"); let root = path.posix.resolve(base); root = path.win32.join(base, path.win32.sep); dest.startsWith(root);`,
        `const path = require("path"); let root = path.resolve(base); while (condition) { root = root + path.sep; } dest.startsWith(root);`,
        `const path = require("path"); let root = path.resolve(base); root += path.sep; root = root.slice(0, -1); dest.startsWith(root);`,
        `const path = require("path"); let root = path.resolve(base); root += path.sep; root &&= path.resolve(other); dest.startsWith(root);`,
        `const path = require("path"); let root = "prefix"; while (condition) { dest.startsWith(root); root = path.resolve(base); }`,
        `const path = require("path"); let root = path.resolve(base); const prefix = root; root += path.sep; dest.startsWith(prefix);`,
      ].map(code => ({ code, errors: [{ messageId: "noBarePathPrefix", suggestions: 0 }] })),
    });
  });

  it("reports unresolved roots only for path-derived receivers", () => {
    ruleTester.run("no-path-startswith-without-separator", noPathStartsWithoutSeparatorRule, {
      valid: [
        `function f(file, root) { return path.resolve(file).startsWith(root + path.sep); }`,
        `function f(file) { return path.resolve(file).startsWith(".."); }`,
        `function f(name, prefix) { return name.startsWith(prefix); }`,
        `function f(file) { const root = path.resolve(base) + path.sep; return path.resolve(file).startsWith(root); }`,
        `function f(file) { const prefix = "example"; return path.resolve(file).startsWith(prefix); }`,
        `function f(file, root) { let current = path.resolve(file); current = other; return current.startsWith(root); }`,
        `function f(file, root) { let current = path.resolve(file); current += path.dirname(current); return current.startsWith(root); }`,
        `function f(path, file, root) { return path.resolve(file).startsWith(root); }`,
      ].map(code => `const path = require("path"); ${code}`),
      invalid: [
        `function f(file, root) { return path.resolve(file).startsWith(root); }`,
        `function f(file, root) { for (let current = path.resolve(file); current.startsWith(root); current = path.dirname(current)) {} }`,
        `function f(file, { root }) { const target = path.join(file); return target.startsWith(root); }`,
        `function f(file, root) { const target = path.resolve(file); const alias = target; return alias.startsWith(root); }`,
        `function f(file, opts) { const target = path.normalize(file); return target.startsWith(opts.root); }`,
        `function f(file) { const root = getRoot(); return path.resolve(file).startsWith(root); }`,
        `function f(file) { return path.resolve(file).startsWith(root); }`,
      ].map(code => ({ code: `const path = require("path"); ${code}`, errors: [{ messageId: "noBarePathPrefix", suggestions: 0 }] })),
    });
  });

  it("orders prefix writes without crossing deferred execution boundaries", () => {
    ruleTester.run("no-path-startswith-without-separator", noPathStartsWithoutSeparatorRule, {
      valid: [
        `var root = "prefix"; dest.startsWith(root); var root = path.resolve(base);`,
        `let root = path.resolve(base); root = root.endsWith(path.sep) ? root : root + path.sep; dest.startsWith(root);`,
        `let root = path.resolve(base); root += path.sep; if (ok) { dest.startsWith(root); }`,
        `let root = path.resolve(base); if (ok) root = other; root += path.sep; dest.startsWith(root);`,
        `let root = path.resolve(base); if (ok) { root = other; } root += path.sep; dest.startsWith(root);`,
        `let root = path.resolve(base); { root += path.sep; } dest.startsWith(root);`,
        `function check() { let root = path.resolve(base); root += path.sep; if (ok) { dest.startsWith(root); } }`,
        `let root = path.resolve(base); root += path.sep; path.resolve(file).startsWith(root);`,
        `let root = path.resolve(base); root += path.sep; if (ok) { path.resolve(file).startsWith(root); }`,
        `let root = path.resolve(base); root += path.sep; const prefix = root; root = path.resolve(other); dest.startsWith(prefix);`,
        `let root = path.resolve(base); root += path.sep; const prefix = root; root = path.resolve(other); path.resolve(file).startsWith(prefix);`,
        `let root = path.join(base, path.sep); const prefix = root; root = root.slice(0, -1); path.resolve(file).startsWith(prefix);`,
        `let root = path.join(base, path.sep); const prefix = root; root = root.slice(0, -1); dest.startsWith(prefix);`,
        `let root = path.join(base, path.sep); root = root.slice(0, -1); root += path.sep; dest.startsWith(root);`,
        `let root = path.resolve(base) + path.sep; dest.startsWith(root); path.resolve(file).startsWith(root);`,
        "let root = `${path.resolve(base)}${path.sep}`; dest.startsWith(root); path.resolve(file).startsWith(root);",
        `let root = "prefix"; if (ok) { dest.startsWith(root); } root = path.resolve(base);`,
        `let root = "prefix"; class Check { prefix = dest.startsWith(root); }`,
      ].map(code => `const path = require("path"); ${code}`),
      invalid: [
        `let root; const check = () => dest.startsWith(root); root = path.resolve(base); check();`,
        `let root; const check = function () { return dest.startsWith(root); }; root = path.resolve(base); check();`,
        `let root; function check() { return dest.startsWith(root); } root = path.resolve(base); check();`,
        `let root = path.resolve(base); root += path.sep; const check = () => dest.startsWith(root); root = path.resolve(other); check();`,
        `let root; class Check { prefix = dest.startsWith(root); } root = path.resolve(base); new Check();`,
        `let root = path.resolve(base); root += path.sep; class Check { prefix = dest.startsWith(root); } root = path.resolve(other); new Check();`,
        `var root = path.resolve(base); root += path.sep; var root = root.slice(0, -1); dest.startsWith(root);`,
        `let root = path.resolve(base); root = (dest.startsWith(root) ? root : fallback) + path.sep;`,
        `let root = path.resolve(base); root += (dest.startsWith(root) ? "" : "") + path.sep;`,
        `let root; root ??= path.resolve(base); dest.startsWith(root);`,
        `let root; root ||= path.resolve(base); dest.startsWith(root);`,
        `let root = "prefix"; root &&= path.resolve(base); dest.startsWith(root);`,
        `let root = path.join(base, path.sep); root = root.slice(0, -1); dest.startsWith(root);`,
        `let root = path.normalize("/repo/"); root = root.slice(0, -1); dest.startsWith(root);`,
        `let root = path.resolve(base) + path.sep; root = root.slice(0, -1); dest.startsWith(root);`,
        "let root = `${path.resolve(base)}${path.sep}`; root = root.slice(0, -1); dest.startsWith(root);",
        `let root = path.resolve("/"); root = other; dest.startsWith(root);`,
        `let root = "x"; ({ root } = { root: path.resolve(base) }); dest.startsWith(root);`,
        `let root = "x"; [root] = [path.resolve(base)]; dest.startsWith(root);`,
        `let root = "x"; ({ root } = roots); dest.startsWith(root);`,
        `let root = "x"; [root] = roots; dest.startsWith(root);`,
        `let root = "x"; for (root of roots) { dest.startsWith(root); }`,
        `let root = "x"; for (root in roots) { dest.startsWith(root); }`,
        `for (const root of roots) { dest.startsWith(root); }`,
        `for (let root in roots) { dest.startsWith(root); }`,
        `let root = path.join(base, path.sep); for (root of roots) {} dest.startsWith(root);`,
        `let root = path.resolve(base); if (ok) { root += path.sep; } dest.startsWith(root);`,
        `let root = path.resolve(base); root += path.sep; if (ok) { root = other; } dest.startsWith(root);`,
        `let root = path.resolve(base); const prefix = root; root += path.sep; path.resolve(file).startsWith(prefix);`,
        `let root = path.resolve(base); root += path.sep; while (ok) { dest.startsWith(root); root = other; }`,
      ].map(code => ({ code: `const path = require("path"); ${code}`, errors: [{ messageId: "noBarePathPrefix", suggestions: 0 }] })),
    });
  });

  it("classifies separators and writes using the receiver's path flavor", () => {
    ruleTester.run("no-path-startswith-without-separator", noPathStartsWithoutSeparatorRule, {
      valid: [
        `path.resolve(file).startsWith(path.sep); path.resolve(file).startsWith(path.posix.sep);`,
        `const { sep } = path; path.resolve(file).startsWith(sep);`,
        `const separator = path.posix.sep; path.posix.resolve(file).startsWith(separator);`,
        "const prefix = `example`; path.resolve(file).startsWith(prefix); path.resolve(file).startsWith(`example`);",
        "const prefix = `${root}${path.sep}`; path.resolve(file).startsWith(prefix);",
        "path.posix.resolve(file).startsWith(`${root}${path.posix.sep}`);",
        `let prefix; prefix = root + path.sep; path.resolve(file).startsWith(prefix);`,
        `let prefix = "literal"; prefix = root + path.sep; prefix = \`static\`; path.resolve(file).startsWith(prefix);`,
        `let prefix; prefix = path.join(root, path.sep); path.resolve(file).startsWith(prefix);`,
        `const { sep } = path; const prefix = root.endsWith(path.sep) ? root : root + sep; path.resolve(file).startsWith(prefix);`,
        `const prefix = root.endsWith(path.sep) ? root : root + path.sep; path.resolve(file).startsWith(prefix);`,
        `path.win32.resolve(file).startsWith(root.endsWith("/") ? root : root + "/");`,
        `let current = file; current = other; current.startsWith(root);`,
        `let current = path.resolve(file); current = path.dirname(other); current.startsWith(root);`,
        `let current = path.resolve(file); current = path.dirname(current); current = other; current.startsWith(root);`,
        `let current = file; current = fake.dirname(current); current.startsWith(root);`,
        `let current = file; current += path.dirname(current); current.startsWith(root);`,
        `let current = file; ({ current } = other); current.startsWith(root);`,
        `path.dirname(file).startsWith(root);`,
      ].map(code => `const path = require("path"); ${code}`),
      invalid: [
        `path.resolve(file).startsWith(opts.root);`,
        `path.posix.resolve(file).startsWith(path.win32.sep);`,
        `const { sep } = path.win32; path.posix.resolve(file).startsWith(sep);`,
        `const prefix = root + path.win32.sep; path.posix.resolve(file).startsWith(prefix);`,
        "const prefix = `${root}${path.win32.sep}`; path.posix.resolve(file).startsWith(prefix);",
        "const prefix = `${root}${path.posix.sep}child`; path.posix.resolve(file).startsWith(prefix);",
        `let prefix; prefix = root + path.sep; prefix = other; path.resolve(file).startsWith(prefix);`,
        `let prefix; prefix = root + path.sep; prefix += other; path.resolve(file).startsWith(prefix);`,
        `let prefix; prefix = root + path.sep; ({ prefix } = other); path.resolve(file).startsWith(prefix);`,
        `let prefix; prefix = root + path.posix.sep; prefix = root + path.win32.sep; path.posix.resolve(file).startsWith(prefix);`,
        `let prefix = root; prefix = root + path.sep; path.resolve(file).startsWith(prefix);`,
        `const prefix = root.endsWith(path.sep) ? other : root + path.sep; path.resolve(file).startsWith(prefix);`,
        `const prefix = root.endsWith(path.sep) ? root : other + path.sep; path.resolve(file).startsWith(prefix);`,
        `const prefix = root.endsWith(path.sep) ? root : root + path.posix.sep; path.resolve(file).startsWith(prefix);`,
        `const prefix = root.endsWith(path.sep) ? root + path.sep : root; path.resolve(file).startsWith(prefix);`,
        `const prefix = root.endsWith(unrelated.sep) ? root : root + unrelated.sep; path.resolve(file).startsWith(prefix);`,
        `const prefix = root.endsWith(path.win32.sep) ? root : root + path.win32.sep; path.posix.resolve(file).startsWith(prefix);`,
        `for (let current = file; current.startsWith(root); current = path.dirname(current)) {}`,
        `let current; current = path.dirname(current); current.startsWith(root);`,
        `path.dirname(path.resolve(file)).startsWith(root);`,
        `const current = path.dirname(path.resolve(file)); current.startsWith(root);`,
        `const current = path.posix.dirname(path.posix.resolve(file)); current.startsWith(root + path.win32.sep);`,
        `let current = file; current = path.posix.dirname(current); current = path.win32.dirname(current); current.startsWith(root + path.win32.sep);`,
        `path.posix.resolve(file).startsWith(path.win32.join(root, path.win32.sep));`,
      ].map(code => ({ code: `const path = require("path"); ${code}`, errors: [{ messageId: "noBarePathPrefix" }] })),
    });
  });

  it("recognizes imported separators", () => {
    const esmRuleTester = new RuleTester({ languageOptions: { ecmaVersion: 2022, sourceType: "module" } });
    esmRuleTester.run("no-path-startswith-without-separator", noPathStartsWithoutSeparatorRule, {
      valid: [`import { resolve, sep } from "path"; resolve(file).startsWith(sep);`, `import { posix, sep } from "path"; posix.resolve(file).startsWith(posix.sep);`],
      invalid: [{ code: `import { posix, win32 } from "path"; posix.resolve(file).startsWith(win32.sep);`, errors: [{ messageId: "noBarePathPrefix", suggestions: 0 }] }],
    });
  });

  it("resolves ES module imports", () => {
    const esmRuleTester = new RuleTester({ languageOptions: { ecmaVersion: 2022, sourceType: "module" } });
    esmRuleTester.run("no-path-startswith-without-separator", noPathStartsWithoutSeparatorRule, {
      valid: [
        `import path from "other"; dest.startsWith(path.resolve(root));`,
        `import path from "path"; function f(path) { return dest.startsWith(path.resolve(root)); }`,
        `import path from "node:path"; dest.startsWith(path.posix.join(root, path.posix.sep));`,
        `import * as p from "node:path"; dest.startsWith(p.posix.join(root, p.posix.sep));`,
        `import { join as j, sep as separator } from "node:path"; dest.startsWith(j(root, separator));`,
        String.raw`import { win32 as p } from "node:path"; dest.startsWith(p.join(root, "\\"));`,
        `require = fake; const p = require("path"); dest.startsWith(p.resolve(root));`,
      ],
      invalid: [
        `import nodePath from "path"; dest.startsWith(nodePath.resolve(root));`,
        `import p from "node:path"; dest.startsWith(p.win32.join(root));`,
        `import * as p from "path"; dest.startsWith(p.normalize(root));`,
        `import { resolve as r } from "node:path"; dest.startsWith(r(root));`,
        `import { posix as p } from "node:path"; dest.startsWith(p.resolve(root));`,
        `import p from "node:path/posix"; dest.startsWith(p.resolve(root));`,
        `import p from "path/win32"; dest.startsWith(p.resolve(root));`,
        `import { default as p } from "node:path"; dest.startsWith(p.resolve(root));`,
        `dest.startsWith(require("path").resolve(root));`,
      ].map((code, index) => ({ code, errors: [{ messageId: "noBarePathPrefix", suggestions: [0, 1, 2, 4, 5, 6, 7].includes(index) ? 1 : 0 }] })),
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
