import { Linter } from "eslint";
import { describe, it } from "vitest";
import { noPathStartsWithoutSeparatorRule } from "./no-path-startswith-without-separator";

function check(code: string) {
  const linter = new Linter();
  const messages = linter.verify(code, {
    languageOptions: { ecmaVersion: 2022, sourceType: "commonjs" },
    plugins: { test: { rules: { rule: noPathStartsWithoutSeparatorRule } } },
    rules: { "test/rule": "error" },
  });
  console.log("CODE:", code);
  console.log("FLAGGED:", messages.length > 0);
  console.log("---");
}

describe("probe3", () => {
  it("runs", () => {
    // previously reported false negatives - re-verify against new code
    check(`const path = require("path"); const root = path.resolve(base); let prefix; prefix = root; dest.startsWith(prefix);`);
    check(`const path = require("path"); function f(roots) { for (const root of roots) { dest.startsWith(root); } }`);
    check(`const path = require("path"); function f() { let root = path.resolve(base) + path.sep; root = root.slice(0,-1); dest.startsWith(root); }`);

    // new area: aliases for path-derived receivers (flavors.size>0 branch via isUnresolvedRoot)
    check(`const path = require("path"); function f(file, root) { let current = path.resolve(file); let alias = current; return alias.startsWith(root); }`);
    check(`const path = require("path"); function f(file) { let current = path.resolve(file); let alias = current; return alias.startsWith(alias); }`);
    check(`const path = require("path"); function f(file, root) { const target = path.resolve(file); let alias; alias = root; return target.startsWith(alias); }`);
    check(`const path = require("path"); function f(file, root) { const target = path.resolve(file); let alias = root; return target.startsWith(alias); }`);
    check(`const path = require("path"); function f(file, opts) { const target = path.resolve(file); let alias = opts.root; return target.startsWith(alias); }`);
    check(`const path = require("path"); function f(file, root) { const target = path.resolve(file); const alias = root + path.sep; return target.startsWith(alias.slice(0,-1)); }`);
  });
});
