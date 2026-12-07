import { Linter, RuleTester } from "eslint";
import * as tsParser from "@typescript-eslint/parser";
import path from "node:path";
import ts from "typescript";
import { describe, expect, it } from "vitest";
import { noSingleCharStringReplaceRule } from "./no-single-char-string-replace";

const ruleTester = new RuleTester({ languageOptions: { ecmaVersion: 2022, sourceType: "commonjs" } });

describe("no-single-char-string-replace", () => {
  it("uses the correct docs URL", () => {
    expect(noSingleCharStringReplaceRule.meta.docs.url).toBe("https://github.com/github/gh-aw/tree/main/eslint-factory#no-single-char-string-replace");
  });

  it("valid and invalid cases", () => {
    ruleTester.run("no-single-char-string-replace", noSingleCharStringReplaceRule, {
      valid: [
        `s.replaceAll("_", "-");`,
        `s.replace(/_/g, "-");`,
        `s.replace("/tmp/gh-aw/", "");`,
        `s.replace("", "x");`,
        `s.replace("_");`,
        `location.replace("/");`,
        `s["replace"]("_", "-");`,
        `s[\n  "replace"\n]("_", "-");`,
        `s.replace(sep, "-");`,
        "s.replace(``, r);",
        "s.replace(`ab`, r);",
        "s.replace(`${x}`, r);",
        `s.replace("😀x", r);`,
        `d.toISOString().replace("T", " ");`,
        `const ts = d.toISOString(); ts.replace("T", " ");`,
        `timestamp.replace("T", " ");`,
        `event.timestamp.replace("T", " ");`,
        String.raw`event.timestamp.replace("T", " ").replace(/\.\d+Z$/, "Z");`,
        String.raw`timestamp.replace("T", " ").replace(/\.\d+Z$/, "Z");`,
        `event["timestamp"].replace("T", "");`,
        `createdAt.slice(0, 19).replace("T", " ");`,
        `event.date.replace(/Z$/, "").slice(0, 19).replace("T", " ");`,
        `timestamp.replace(/Z$/, " zone").replace("T", " ");`,
        `timestamp.replace("ZZ", "").replace("T", " ");`,
        `const sep = "T"; event.ISO.replace(sep, \` \`);`,
        `time?.slice(0, 19).replace("T", " ");`,
        `let sep = "/"; s.replace(sep, "-");`,
        `var sep = "/"; s.replace(sep, "-");`,
        `const sep = "//"; s.replace(sep, "-");`,
        `const { sep } = { sep: "/" }; s.replace(sep, "-");`,
        `const sep = "/"; function f(sep) { s.replace(sep, "-"); }`,
        `const sep = "T"; d.toISOString().replace(sep, " ");`,
        `new Wrapper().replace("-", "_");`,
        `({ replace(a, b) {} }).replace("-", "_");`,
        `42..replace("-", "_");`,
        `// eslint-disable-next-line rule-to-test/no-single-char-string-replace -- The input has exactly one separator.\ns.replace("-", "_");`,
      ],
      invalid: [
        {
          code: `const ts = d.toISOString(); function f(ts) { return ts.replace("T", " "); }`,
          errors: [{ messageId: "singleCharReplace", suggestions: [{ messageId: "useReplaceAll", output: `const ts = d.toISOString(); function f(ts) { return ts.replaceAll("T", " "); }` }] }],
        },
        {
          code: `let ts = d.toISOString(); ts.replace("T", " ");`,
          errors: [{ messageId: "singleCharReplace", suggestions: [{ messageId: "useReplaceAll", output: `let ts = d.toISOString(); ts.replaceAll("T", " ");` }] }],
        },
        {
          code: `const ts = d.toISOString(); ts.replace(".", "-");`,
          errors: [{ messageId: "singleCharReplace", suggestions: [{ messageId: "useReplaceAll", output: `const ts = d.toISOString(); ts.replaceAll(".", "-");` }] }],
        },
        {
          code: `const ts = other(); ts.replace("T", " ");`,
          errors: [{ messageId: "singleCharReplace", suggestions: [{ messageId: "useReplaceAll", output: `const ts = other(); ts.replaceAll("T", " ");` }] }],
        },
        {
          code: `name.replace("T", " ");`,
          errors: [{ messageId: "singleCharReplace", suggestions: [{ messageId: "useReplaceAll", output: `name.replaceAll("T", " ");` }] }],
        },
        {
          code: `s.replace("a", "b");`,
          errors: [{ messageId: "singleCharReplace", suggestions: [{ messageId: "useReplaceAll", output: `s.replaceAll("a", "b");` }] }],
        },
        {
          code: `timestamp.replace("T", "-");`,
          errors: [{ messageId: "singleCharReplace", suggestions: [{ messageId: "useReplaceAll", output: `timestamp.replaceAll("T", "-");` }] }],
        },
        {
          code: `timestamp.replace("a", "b");`,
          errors: [{ messageId: "singleCharReplace", suggestions: [{ messageId: "useReplaceAll", output: `timestamp.replaceAll("a", "b");` }] }],
        },
        {
          code: `name.slice(0, 19).replace("T", " ");`,
          errors: [{ messageId: "singleCharReplace", suggestions: [{ messageId: "useReplaceAll", output: `name.slice(0, 19).replaceAll("T", " ");` }] }],
        },
        {
          code: `timestamp.concat("T").replace("T", " ");`,
          errors: [{ messageId: "singleCharReplace", suggestions: [{ messageId: "useReplaceAll", output: `timestamp.concat("T").replaceAll("T", " ");` }] }],
        },
        {
          code: `timestamp.replace(/Z$/, "T").replace("T", " ");`,
          errors: [{ messageId: "singleCharReplace", suggestions: [{ messageId: "useReplaceAll", output: `timestamp.replace(/Z$/, "T").replaceAll("T", " ");` }] }],
        },
        {
          code: `timestamp.replace(/.*/, "$&$&").slice(0, 50).replace("T", " ");`,
          errors: [{ messageId: "singleCharReplace", suggestions: [{ messageId: "useReplaceAll", output: `timestamp.replace(/.*/, "$&$&").slice(0, 50).replaceAll("T", " ");` }] }],
        },
        {
          code: `timestamp.replace(/Z$/, replacement).replace("T", " ");`,
          errors: [{ messageId: "singleCharReplace", suggestions: [{ messageId: "useReplaceAll", output: `timestamp.replace(/Z$/, replacement).replaceAll("T", " ");` }] }],
        },
        {
          code: `timestamp.replace(pattern, "").replace("T", " ");`,
          errors: [{ messageId: "singleCharReplace", suggestions: [{ messageId: "useReplaceAll", output: `timestamp.replace(pattern, "").replaceAll("T", " ");` }] }],
        },
        {
          code: `event[key].replace("T", " ");`,
          errors: [{ messageId: "singleCharReplace", suggestions: [{ messageId: "useReplaceAll", output: `event[key].replaceAll("T", " ");` }] }],
        },
        {
          code: `name.replace("_", "-");`,
          errors: [{ messageId: "singleCharReplace", suggestions: [{ messageId: "useReplaceAll", output: `name.replaceAll("_", "-");` }] }],
        },
        {
          code: `a.replace(".", "\\\\.").trim();`,
          errors: [{ messageId: "regexEscapeReplace", suggestions: [{ messageId: "useReplaceAll", output: `a.replaceAll(".", "\\\\.").trim();` }] }],
        },
        {
          code: String.raw`exprForm.replace(".", "\\.");`,
          errors: [{ messageId: "regexEscapeReplace", suggestions: [{ messageId: "useReplaceAll", output: String.raw`exprForm.replaceAll(".", "\\.");` }] }],
        },
        {
          code: `d.toISOString().replace(".", "-");`,
          errors: [{ messageId: "singleCharReplace", suggestions: [{ messageId: "useReplaceAll", output: `d.toISOString().replaceAll(".", "-");` }] }],
        },
        {
          code: `"a-b".replace("-", "_");`,
          errors: [{ messageId: "singleCharReplace", suggestions: [{ messageId: "useReplaceAll", output: `"a-b".replaceAll("-", "_");` }] }],
        },
        {
          code: "`a-b`.replace('-', '_');",
          errors: [{ messageId: "singleCharReplace", suggestions: [{ messageId: "useReplaceAll", output: "`a-b`.replaceAll('-', '_');" }] }],
        },
        {
          code: "s.replace(`x`, r);",
          errors: [{ messageId: "singleCharReplace", suggestions: [{ messageId: "useReplaceAll", output: "s.replaceAll(`x`, r);" }] }],
        },
        {
          code: "s.replace(`\\u{1F600}`, r);",
          errors: [{ messageId: "singleCharReplace", suggestions: [{ messageId: "useReplaceAll", output: "s.replaceAll(`\\u{1F600}`, r);" }] }],
        },
        {
          code: `s?.replace("_", "-");`,
          errors: [{ messageId: "singleCharReplace", suggestions: [{ messageId: "useReplaceAll", output: `s?.replaceAll("_", "-");` }] }],
        },
        {
          code: `s.replace?.("_", "-");`,
          errors: [{ messageId: "singleCharReplace", suggestions: [{ messageId: "useReplaceAll", output: `s.replaceAll?.("_", "-");` }] }],
        },
        {
          code: `s.replace("😀", r);`,
          errors: [{ messageId: "singleCharReplace", suggestions: [{ messageId: "useReplaceAll", output: `s.replaceAll("😀", r);` }] }],
        },
        {
          code: `s.replace("_", () => "-");`,
          errors: [{ messageId: "singleCharReplace", suggestions: [{ messageId: "useReplaceAll", output: `s.replaceAll("_", () => "-");` }] }],
        },
        {
          code: `const SEP = "/"; s.replace(SEP, "-");`,
          errors: [{ messageId: "singleCharReplace", suggestions: [{ messageId: "useReplaceAll", output: `const SEP = "/"; s.replaceAll(SEP, "-");` }] }],
        },
        {
          code: "const sep = `😀`; s.replace(sep, fn);",
          errors: [{ messageId: "singleCharReplace", suggestions: [{ messageId: "useReplaceAll", output: "const sep = `😀`; s.replaceAll(sep, fn);" }] }],
        },
        {
          code: `const sep = "/"; { const sep = "."; s.replace(sep, fn); }`,
          errors: [{ messageId: "singleCharReplace", data: { pattern: "." }, suggestions: [{ messageId: "useReplaceAll", output: `const sep = "/"; { const sep = "."; s.replaceAll(sep, fn); }` }] }],
        },
        {
          code: String.raw`p.replace("/", "\\");`,
          errors: [{ messageId: "singleCharReplace", suggestions: [{ messageId: "useReplaceAll", output: String.raw`p.replaceAll("/", "\\");` }] }],
        },
        {
          code: String.raw`s.replace("\n", "\\n");`,
          errors: [{ messageId: "singleCharReplace", suggestions: [{ messageId: "useReplaceAll", output: String.raw`s.replaceAll("\n", "\\n");` }] }],
        },
        {
          code: String.raw`const sep = "."; s.replace(sep, "\\" + sep);`,
          errors: [{ messageId: "regexEscapeReplace", suggestions: [{ messageId: "useReplaceAll", output: String.raw`const sep = "."; s.replaceAll(sep, "\\" + sep);` }] }],
        },
        {
          code: String.raw`const sep = "."; s.replace(".", "\\" + sep);`,
          errors: [{ messageId: "regexEscapeReplace", suggestions: [{ messageId: "useReplaceAll", output: String.raw`const sep = "."; s.replaceAll(".", "\\" + sep);` }] }],
        },
        {
          code: 'const sep = "."; s.replace(sep, `\\\\${sep}`);',
          errors: [{ messageId: "regexEscapeReplace", suggestions: [{ messageId: "useReplaceAll", output: 'const sep = "."; s.replaceAll(sep, `\\\\${sep}`);' }] }],
        },
        {
          code: String.raw`const sep = "."; s.replace(sep, "\\" + other);`,
          errors: [{ messageId: "singleCharReplace", suggestions: [{ messageId: "useReplaceAll", output: String.raw`const sep = "."; s.replaceAll(sep, "\\" + other);` }] }],
        },
        {
          code: `s?.replace(".", fn);`,
          errors: [{ messageId: "singleCharReplace", suggestions: [{ messageId: "useReplaceAll", output: `s?.replaceAll(".", fn);` }] }],
        },
        {
          code: `location.replace("/", extra);`,
          errors: [{ messageId: "singleCharReplace", suggestions: [{ messageId: "useReplaceAll", output: `location.replaceAll("/", extra);` }] }],
        },
        {
          code: `s\n  .replace(\n    "_",\n    "-"\n  );`,
          errors: [{ messageId: "singleCharReplace", suggestions: [{ messageId: "useReplaceAll", output: `s\n  .replaceAll(\n    "_",\n    "-"\n  );` }] }],
        },
      ],
    });
  });

  it("checks wrapped receivers without type information", () => {
    const tester = new RuleTester({ languageOptions: { parser: tsParser, ecmaVersion: 2022, sourceType: "module" } });
    const expressions = ["(s as string)", "(<string>s)", "s!", "(s satisfies string)", "(await s)", "(condition ? a : b)", "(a ?? b)", "(obj?.value)", 'new String("a-a")'];
    tester.run("no-single-char-string-replace", noSingleCharStringReplaceRule, {
      valid: [
        '({ replace() {} } as object).replace("-", "_");',
        '(condition ? new Wrapper() : {}).replace("-", "_");',
        '(date.toISOString() as string).replace("T", " ");',
        '(await date.toISOString()).replace("T", " ");',
        '(timestamp as string).slice(0, 19).replace("T", " ");',
      ],
      invalid: expressions.map(expression => ({
        code: `${expression}.replace("-", "_");`,
        errors: [{ messageId: "singleCharReplace", suggestions: [{ messageId: "useReplaceAll", output: `${expression}.replaceAll("-", "_");` }] }],
      })),
    });
  });

  it("supports the documented suppression in the configured plugin", () => {
    const linter = new Linter();
    const config = {
      plugins: { "gh-aw-custom": { rules: { "no-single-char-string-replace": noSingleCharStringReplaceRule } } },
      rules: { "gh-aw-custom/no-single-char-string-replace": "error" as const },
    };
    expect(linter.verify('s.replace("-", "_");', config)).toHaveLength(1);
    expect(linter.verify('// eslint-disable-next-line gh-aw-custom/no-single-char-string-replace -- One delimiter.\ns.replace("-", "_");', config)).toEqual([]);
  });

  it("uses type information when available", () => {
    const filename = path.resolve("virtual-replace-test.ts");
    const code = `
      export {};
      declare const wrapper: { replace(a: string, b: string): void };
      declare const text: string;
      declare const unknown: any;
      declare const mixed: string | { replace(a: string, b: string): void };
      declare const boxed: String;
      declare const intersection: { replace(a: string, b: string): void } & { id: number };
      declare const branded: string & { readonly brand: unique symbol };
      declare const uncertain: unknown & { replace(a: string, b: string): void };
      declare const condition: boolean;
      class Text extends String {}
      class DerivedText extends Text {}
      declare const derived: DerivedText;
      wrapper.replace("-", "_");
      text.replace("-", "_");
      unknown.replace("-", "_");
      mixed.replace("-", "_");
      ("a" + "b").replace("-", "_");
      boxed.replace("-", "_");
      intersection.replace("-", "_");
      branded.replace("-", "_");
      uncertain.replace("-", "_");
      (condition ? "a-a" : "b-b").replace("-", "_");
      new String("a-a").replace("-", "_");
      derived.replace("-", "_");
    `;
    const options: ts.CompilerOptions = { target: ts.ScriptTarget.ES2022, strict: true };
    const host = ts.createCompilerHost(options);
    const originalGetSourceFile = host.getSourceFile.bind(host);
    host.getSourceFile = (name, languageVersion, onError, shouldCreateNewSourceFile) =>
      name === filename ? ts.createSourceFile(name, code, languageVersion, true) : originalGetSourceFile(name, languageVersion, onError, shouldCreateNewSourceFile);
    const program = ts.createProgram([filename], options, host);
    const linter = new Linter();
    const messages = linter.verify(
      code,
      {
        files: ["**/*.ts"],
        languageOptions: { parser: tsParser, parserOptions: { programs: [program] } },
        plugins: { test: { rules: { replace: noSingleCharStringReplaceRule } } },
        rules: { "test/replace": "error" },
      },
      { filename }
    );

    expect(messages.map(message => code.split("\n")[message.line - 1].trim())).toEqual([
      'text.replace("-", "_");',
      'unknown.replace("-", "_");',
      'mixed.replace("-", "_");',
      '("a" + "b").replace("-", "_");',
      'boxed.replace("-", "_");',
      'branded.replace("-", "_");',
      '(condition ? "a-a" : "b-b").replace("-", "_");',
      'new String("a-a").replace("-", "_");',
      'derived.replace("-", "_");',
    ]);
    expect(messages.every(message => message.messageId === "singleCharReplace")).toBe(true);
  });
});
