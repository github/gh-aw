import { RuleTester } from "eslint";
import * as tsParser from "@typescript-eslint/parser";
import { describe, it } from "vitest";
import { requireNanCheckAfterEnvNumericParseRule } from "./require-nan-check-after-env-numeric-parse";

const tsRuleTester = new RuleTester({
  languageOptions: {
    parser: tsParser,
    ecmaVersion: 2022,
    sourceType: "module",
  },
});

describe("require-nan-check-after-env-numeric-parse TypeScript", () => {
  it("detects TypeScript assertions and non-null expressions", () => {
    tsRuleTester.run("require-nan-check-after-env-numeric-parse", requireNanCheckAfterEnvNumericParseRule, {
      valid: [`const n = Number(process.env.PORT as string); if (Number.isNaN(n)) throw new Error();`, `const n = Number(process.env.PORT!); if (Number.isFinite(n)) use(n);`, `const n = Number(value as string);`],
      invalid: [
        { code: `const n = Number(process.env.PORT as string);`, errors: [{ messageId: "requireNaNCheck", data: { name: "n" } }] },
        { code: `const n = Number(process.env.PORT!);`, errors: [{ messageId: "requireNaNCheck", data: { name: "n" } }] },
        { code: `const raw = process.env.PORT as string; const n = +raw;`, errors: [{ messageId: "requireNaNCheck", data: { name: "n" } }] },
      ],
    });
  });

  it("recognizes wrapped validation arguments for the parsed binding", () => {
    tsRuleTester.run("require-nan-check-after-env-numeric-parse", requireNanCheckAfterEnvNumericParseRule, {
      valid: [
        `const n = Number(process.env.PORT); if (Number.isNaN(n as number)) throw new Error();`,
        `const n = Number(process.env.PORT); if (Number.isFinite(n!)) use(n);`,
        `const n = Number(process.env.PORT); if (isNaN(+n)) throw new Error();`,
        `const n = Number(process.env.PORT); if (isNaN(+(Number(n!) as number))) throw new Error();`,
      ],
      invalid: [
        { code: `const n = Number(process.env.PORT); const other = 1; if (Number.isNaN(other as number)) throw new Error();`, errors: [{ messageId: "requireNaNCheck", data: { name: "n" } }] },
        { code: `const n = Number(process.env.PORT); function check(n: number) { return isNaN(+n!); }`, errors: [{ messageId: "requireNaNCheck", data: { name: "n" } }] },
      ],
    });
  });
});
