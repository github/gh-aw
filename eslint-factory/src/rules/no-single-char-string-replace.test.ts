import { RuleTester } from "eslint";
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
      ],
      invalid: [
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
});
