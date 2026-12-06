import { RuleTester } from "eslint";
import { describe, expect, it } from "vitest";
import { requireNanCheckAfterEnvNumericParseRule } from "./require-nan-check-after-env-numeric-parse";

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

describe("require-nan-check-after-env-numeric-parse", () => {
  it("uses the correct docs URL", () => {
    expect(requireNanCheckAfterEnvNumericParseRule.meta.docs.url).toBe("https://github.com/github/gh-aw/tree/main/eslint-factory#require-nan-check-after-env-numeric-parse");
  });

  it("lists the accepted validation forms in its diagnostic", () => {
    expect(requireNanCheckAfterEnvNumericParseRule.meta.messages.requireNaNCheck).toContain("Number.isNaN");
    expect(requireNanCheckAfterEnvNumericParseRule.meta.messages.requireNaNCheck).toContain(", isNaN(");
    expect(requireNanCheckAfterEnvNumericParseRule.meta.messages.requireNaNCheck).toContain("Number.isFinite");
    expect(requireNanCheckAfterEnvNumericParseRule.meta.messages.requireNaNCheck).toContain(", isFinite(");
    expect(requireNanCheckAfterEnvNumericParseRule.meta.messages.requireNaNCheck).toContain("Number.isInteger");
    expect(requireNanCheckAfterEnvNumericParseRule.meta.messages.requireNaNCheck).toContain("Number.isSafeInteger");
    expect(requireNanCheckAfterEnvNumericParseRule.meta.messages.requireNaNCheck).toContain("!==");
    expect(requireNanCheckAfterEnvNumericParseRule.meta.messages.requireNaNCheck).toContain("truthiness");
    expect(requireNanCheckAfterEnvNumericParseRule.meta.messages.requireNaNCheck).toContain("logical fallback");
  });

  it("recognizes additional guards only for the parsed binding", () => {
    const guards = [
      `Number.isInteger(n);`,
      `Number.isSafeInteger(n);`,
      `n || fallback;`,
      `n && use(n);`,
      `!n || use(n);`,
      `while (n) { break; }`,
      `while (!n) { break; }`,
      `do {} while (n);`,
      `for (; n;) { break; }`,
      `for (; !n;) { break; }`,
      `if (n !== n) throw new Error();`,
      `Number.isNaN(Number(n));`,
      `isNaN(Number(n));`,
    ];
    cjsRuleTester.run("require-nan-check-after-env-numeric-parse", requireNanCheckAfterEnvNumericParseRule, {
      valid: guards.map(guard => `const n = Number(process.env.X); ${guard}`),
      invalid: [
        ...guards.map(guard => ({
          code: `const n = Number(process.env.X); const other = 1; ${guard.replace(/\bn\b/g, "other")}`,
          errors: [{ messageId: "requireNaNCheck" as const, data: { name: "n" } }],
        })),
        ...guards.map(guard => ({
          code: `const n = Number(process.env.X); function f(n) { ${guard} }`,
          errors: [{ messageId: "requireNaNCheck" as const, data: { name: "n" } }],
        })),
        ...[`n ?? fallback;`, `n !== other;`, `other !== n;`, `other || n;`, `other ?? n;`, `other && n;`, `isNaN(n.value);`, `Number.isNaN(Number(other));`, `Number.isNaN(transform(n));`, `for (;;) { break; }`].map(guard => ({
          code: `const n = Number(process.env.X); ${guard}`,
          errors: [{ messageId: "requireNaNCheck" as const, data: { name: "n" } }],
        })),
      ],
    });
  });

  it("only unwraps the global Number in validation arguments", () => {
    for (const tester of [cjsRuleTester, esmRuleTester]) {
      tester.run("require-nan-check-after-env-numeric-parse", requireNanCheckAfterEnvNumericParseRule, {
        valid: [
          `const n = parseInt(process.env.X, 10); if (isNaN(Number(Number(n)))) throw new Error();`,
          {
            code: `const n = parseInt(process.env.X, 10); if (isNaN(Number(n))) throw new Error();`,
            languageOptions: { globals: { Number: "readonly" } },
          },
        ],
        invalid: [
          `const n = parseInt(process.env.X, 10); { const Number = () => 0; if (isNaN(Number(n))) throw new Error(); }`,
          `const n = parseInt(process.env.X, 10); function check(Number) { if (isNaN(Number(n))) throw new Error(); }`,
          `const n = parseInt(process.env.X, 10); { if (isNaN(Number(n))) throw new Error(); const Number = () => 0; }`,
          `const n = parseInt(process.env.X, 10); { const Number = () => 0; if (isNaN(Number(Number(n)))) throw new Error(); }`,
        ].map(code => ({
          code,
          errors: [{ messageId: "requireNaNCheck" as const, data: { name: "n" } }],
        })),
      });
    }
  });

  it("tracks whole-env aliases and destructured defaults in CJS and ESM", () => {
    const parses = [
      `const env = process.env; const n = Number(env.X);`,
      `const env = process.env; const n = Number(env["X"]);`,
      `const { X = "1" } = process.env; const n = parseInt(X, 10);`,
      `const { X: x = "1" } = process.env; const n = parseInt(x, 10);`,
    ];
    for (const tester of [cjsRuleTester, esmRuleTester]) {
      tester.run("require-nan-check-after-env-numeric-parse", requireNanCheckAfterEnvNumericParseRule, {
        valid: [
          ...parses.map(code => `${code} if (Number.isNaN(n)) throw new Error();`),
          `const env = process.env; function f(env) { const n = Number(env.X); }`,
          `const env = process.env; { const env = { X: "1" }; const n = Number(env.X); }`,
          `let env = process.env; env = { X: "1" }; const n = Number(env.X);`,
          `const env = process.env; env = { X: "1" }; const n = Number(env.X);`,
          `const { X = "1" } = process.env; X = "2"; const n = Number(X);`,
        ],
        invalid: parses.map(code => ({
          code,
          errors: [{ messageId: "requireNaNCheck" as const, data: { name: "n" } }],
        })),
      });
    }
  });

  it("tracks logical-wrapped initializers and assignments without guarding the right operand", () => {
    cjsRuleTester.run("require-nan-check-after-env-numeric-parse", requireNanCheckAfterEnvNumericParseRule, {
      valid: [
        `const n = parseInt(process.env.X || "", 10) || DEFAULT;`,
        `let n; n = parseFloat(process.env.X) || DEFAULT;`,
        `const n = enabled && Number(process.env.X); if (Number.isInteger(n)) use(n);`,
        `const n = enabled && (Number(process.env.X) || DEFAULT);`,
        `const n = (Number(process.env.X) ?? DEFAULT) || DEFAULT;`,
        `let n; n = (+process.env.X && use()) || DEFAULT;`,
        `const n = Number(process.env.X) ?? DEFAULT; if (Number.isNaN(n)) throw new Error();`,
        `let n; n = +process.env.X && use(); if (Number.isNaN(n)) throw new Error();`,
      ],
      invalid: [
        ...["??", "&&"].flatMap(operator =>
          [`const n = Number(process.env.X) ${operator} DEFAULT;`, `const n = +process.env.X ${operator} use();`, `let n; n = +process.env.X ${operator} use();`, `const n = (Number(process.env.X) ${operator} DEFAULT) ?? DEFAULT;`].map(
            code => ({
              code,
              errors: [{ messageId: "requireNaNCheck" as const, data: { name: "n" } }],
            })
          )
        ),
        ...["||", "??", "&&"].flatMap(operator =>
          [`const n = enabled ${operator} Number(process.env.X);`, `let n; n = enabled ${operator} +process.env.X;`, `const n = enabled ${operator} (ready && Number(process.env.X));`].map(code => ({
            code,
            errors: [{ messageId: "requireNaNCheck" as const, data: { name: "n" } }],
          }))
        ),
      ],
    });
  });

  it("tracks NaN-propagating Math wrappers assigned to identifiers", () => {
    const wrappers = [
      `Math.min(1, Number(process.env.X))`,
      `Math.max(Number(process.env.X), 1)`,
      ...["floor", "round", "ceil", "trunc"].map(method => `Math.${method}(parseInt(process.env.X, 10))`),
      `Math.floor(Math.max(1, +process.env.X))`,
    ];
    cjsRuleTester.run("require-nan-check-after-env-numeric-parse", requireNanCheckAfterEnvNumericParseRule, {
      valid: [
        ...wrappers.map(expr => `const n = ${expr}; if (Number.isNaN(n)) throw new Error();`),
        `const n = Math.max(1, Number(process.env.X) || 0);`,
        `const n = Math.floor(1, Number(process.env.X));`,
        `const Math = { max: () => 1 }; const n = Math.max(1, Number(process.env.X));`,
        `const n = other.max(1, Number(process.env.X));`,
      ],
      invalid: wrappers.flatMap(expr =>
        [`const n = ${expr};`, `let n; n = ${expr};`].map(code => ({
          code,
          errors: [{ messageId: "requireNaNCheck" as const, data: { name: "n" } }],
        }))
      ),
    });
  });

  it("skips property and destructuring targets and accepts a guard after first use", () => {
    cjsRuleTester.run("require-nan-check-after-env-numeric-parse", requireNanCheckAfterEnvNumericParseRule, {
      valid: [`const cfg = { limit: Number(process.env.X) };`, `this.limit = parseInt(process.env.X, 10);`, `const [a] = [Number(process.env.X)];`, `const n = Number(process.env.X); use(n); if (Number.isNaN(n)) throw new Error();`],
      invalid: [],
    });
  });

  it("valid: parseInt from process.env validated with Number.isNaN", () => {
    cjsRuleTester.run("require-nan-check-after-env-numeric-parse", requireNanCheckAfterEnvNumericParseRule, {
      valid: [`const maxRuns = parseInt(process.env.MAX_RUNS, 10); if (Number.isNaN(maxRuns)) throw new Error("invalid MAX_RUNS");`, `const port = parseInt(process.env.PORT, 10); if (!Number.isNaN(port)) startServer(port);`],
      invalid: [],
    });
  });

  it("valid: parseInt from process.env validated with global isNaN", () => {
    cjsRuleTester.run("require-nan-check-after-env-numeric-parse", requireNanCheckAfterEnvNumericParseRule, {
      valid: [`const maxRuns = parseInt(process.env.MAX_RUNS, 10); if (isNaN(maxRuns)) throw new Error("invalid MAX_RUNS");`],
      invalid: [],
    });
  });

  it("valid: Number.parseInt from process.env validated with Number.isNaN", () => {
    cjsRuleTester.run("require-nan-check-after-env-numeric-parse", requireNanCheckAfterEnvNumericParseRule, {
      valid: [`const port = Number.parseInt(process.env.PORT, 10); if (Number.isNaN(port)) throw new Error("invalid PORT");`],
      invalid: [],
    });
  });

  it("valid: Number.parseFloat from process.env validated with Number.isNaN", () => {
    cjsRuleTester.run("require-nan-check-after-env-numeric-parse", requireNanCheckAfterEnvNumericParseRule, {
      valid: [`const delay = Number.parseFloat(process.env.DELAY); if (Number.isNaN(delay)) throw new Error("invalid DELAY");`],
      invalid: [],
    });
  });

  it("valid: Number() from process.env validated with Number.isNaN", () => {
    cjsRuleTester.run("require-nan-check-after-env-numeric-parse", requireNanCheckAfterEnvNumericParseRule, {
      valid: [`const runId = Number(process.env.RUN_ID); if (Number.isNaN(runId)) throw new Error("invalid RUN_ID");`],
      invalid: [],
    });
  });

  it("valid: parseFloat from process.env validated with Number.isNaN", () => {
    cjsRuleTester.run("require-nan-check-after-env-numeric-parse", requireNanCheckAfterEnvNumericParseRule, {
      valid: [`const rate = parseFloat(process.env.RATE); if (Number.isNaN(rate)) throw new Error("invalid RATE");`],
      invalid: [],
    });
  });

  it("valid: parseInt without process.env is not flagged", () => {
    cjsRuleTester.run("require-nan-check-after-env-numeric-parse", requireNanCheckAfterEnvNumericParseRule, {
      valid: [`const x = parseInt("42", 10);`, `const y = parseInt(someVariable, 10);`, `const z = Number("42");`],
      invalid: [],
    });
  });

  it("valid: env access validated with isNaN using logical fallback pattern", () => {
    cjsRuleTester.run("require-nan-check-after-env-numeric-parse", requireNanCheckAfterEnvNumericParseRule, {
      valid: [`const count = parseInt(process.env.COUNT || "0", 10); if (Number.isNaN(count)) throw new Error();`, `const count = parseInt(process.env.COUNT ?? "0", 10); if (Number.isNaN(count)) throw new Error();`],
      invalid: [],
    });
  });

  it("valid: env access validated with isNaN using optional chaining pattern", () => {
    cjsRuleTester.run("require-nan-check-after-env-numeric-parse", requireNanCheckAfterEnvNumericParseRule, {
      valid: [`const count = parseInt(process.env.COUNT?.trim(), 10); if (Number.isNaN(count)) throw new Error();`],
      invalid: [],
    });
  });

  it("valid: env access validated with isNaN using ternary pattern", () => {
    cjsRuleTester.run("require-nan-check-after-env-numeric-parse", requireNanCheckAfterEnvNumericParseRule, {
      valid: [`const delay = parseInt(process.env.DELAY ? process.env.DELAY : "1000", 10); if (Number.isNaN(delay)) throw new Error();`],
      invalid: [],
    });
  });

  it("invalid: parseInt from process.env without NaN check", () => {
    cjsRuleTester.run("require-nan-check-after-env-numeric-parse", requireNanCheckAfterEnvNumericParseRule, {
      valid: [],
      invalid: [
        {
          code: `const maxRuns = parseInt(process.env.MAX_RUNS, 10);`,
          errors: [{ messageId: "requireNaNCheck", data: { name: "maxRuns" } }],
        },
        {
          code: `const port = parseInt(process.env.PORT, 10); startServer(port);`,
          errors: [{ messageId: "requireNaNCheck", data: { name: "port" } }],
        },
      ],
    });
  });

  it("invalid: parseFloat from process.env without NaN check", () => {
    cjsRuleTester.run("require-nan-check-after-env-numeric-parse", requireNanCheckAfterEnvNumericParseRule, {
      valid: [],
      invalid: [
        {
          code: `const rate = parseFloat(process.env.RATE);`,
          errors: [{ messageId: "requireNaNCheck", data: { name: "rate" } }],
        },
      ],
    });
  });

  it("invalid: Number.parseInt from process.env without NaN check", () => {
    cjsRuleTester.run("require-nan-check-after-env-numeric-parse", requireNanCheckAfterEnvNumericParseRule, {
      valid: [],
      invalid: [
        {
          code: `const port = Number.parseInt(process.env.PORT, 10);`,
          errors: [{ messageId: "requireNaNCheck", data: { name: "port" } }],
        },
      ],
    });
  });

  it("invalid: Number.parseFloat from process.env without NaN check", () => {
    cjsRuleTester.run("require-nan-check-after-env-numeric-parse", requireNanCheckAfterEnvNumericParseRule, {
      valid: [],
      invalid: [
        {
          code: `const delay = Number.parseFloat(process.env.DELAY);`,
          errors: [{ messageId: "requireNaNCheck", data: { name: "delay" } }],
        },
      ],
    });
  });

  it("invalid: Number() from process.env without NaN check", () => {
    cjsRuleTester.run("require-nan-check-after-env-numeric-parse", requireNanCheckAfterEnvNumericParseRule, {
      valid: [],
      invalid: [
        {
          code: `const runId = Number(process.env.RUN_ID);`,
          errors: [{ messageId: "requireNaNCheck", data: { name: "runId" } }],
        },
      ],
    });
  });

  it("invalid: logical fallback env access without NaN check", () => {
    cjsRuleTester.run("require-nan-check-after-env-numeric-parse", requireNanCheckAfterEnvNumericParseRule, {
      valid: [],
      invalid: [
        {
          code: `const maxFileSize = parseInt(process.env.MAX_FILE_SIZE || "1000", 10);`,
          errors: [{ messageId: "requireNaNCheck", data: { name: "maxFileSize" } }],
        },
        {
          code: `const timeout = parseInt(process.env.TIMEOUT ?? "5000", 10);`,
          errors: [{ messageId: "requireNaNCheck", data: { name: "timeout" } }],
        },
      ],
    });
  });

  it("invalid: optional chaining env access without NaN check", () => {
    cjsRuleTester.run("require-nan-check-after-env-numeric-parse", requireNanCheckAfterEnvNumericParseRule, {
      valid: [],
      invalid: [
        {
          code: `const port = parseInt(process.env.PORT?.trim(), 10);`,
          errors: [{ messageId: "requireNaNCheck", data: { name: "port" } }],
        },
      ],
    });
  });

  it("invalid: ternary-wrapped env access without NaN check", () => {
    cjsRuleTester.run("require-nan-check-after-env-numeric-parse", requireNanCheckAfterEnvNumericParseRule, {
      valid: [],
      invalid: [
        {
          code: `const configuredDelay = parseInt(process.env.DELAY ? process.env.DELAY : "1000", 10);`,
          errors: [{ messageId: "requireNaNCheck", data: { name: "configuredDelay" } }],
        },
      ],
    });
  });

  it("invalid: multiple unvalidated env parse declarations are each reported", () => {
    cjsRuleTester.run("require-nan-check-after-env-numeric-parse", requireNanCheckAfterEnvNumericParseRule, {
      valid: [],
      invalid: [
        {
          code: `
const maxFileSize = parseInt(process.env.MAX_FILE_SIZE, 10);
const maxFileCount = parseInt(process.env.MAX_FILE_COUNT, 10);
          `.trim(),
          errors: [
            { messageId: "requireNaNCheck", data: { name: "maxFileSize" } },
            { messageId: "requireNaNCheck", data: { name: "maxFileCount" } },
          ],
        },
      ],
    });
  });

  it("tracks same-named bindings independently across scopes", () => {
    cjsRuleTester.run("require-nan-check-after-env-numeric-parse", requireNanCheckAfterEnvNumericParseRule, {
      valid: [`function a() { const count = Number(process.env.X); function guard() { if (Number.isNaN(count)) throw new Error(); } }`, `function a() { count = Number(process.env.X); } function b() { if (count) use(count); }`],
      invalid: [
        {
          code: `function a() { const count = Number(process.env.X); } function b() { const count = Number(process.env.Y); }`,
          errors: [
            { messageId: "requireNaNCheck", data: { name: "count" }, column: 30 },
            { messageId: "requireNaNCheck", data: { name: "count" }, column: 84 },
          ],
        },
        {
          code: `function a() { const count = Number(process.env.X); if (Number.isNaN(count)) throw new Error(); } function b() { const count = Number(process.env.Y); }`,
          errors: [{ messageId: "requireNaNCheck", data: { name: "count" }, column: 128 }],
        },
        {
          code: `function b(count) { if (Number.isNaN(count)) use(count); } function a() { const count = Number(process.env.X); }`,
          errors: [{ messageId: "requireNaNCheck", data: { name: "count" } }],
        },
        {
          code: `function a() { const count = Number(process.env.X); } function b() { const count = 1; if (count) use(count); }`,
          errors: [{ messageId: "requireNaNCheck", data: { name: "count" } }],
        },
        {
          code: `function b() { const count = 1; return count ? 1 : 0; } function a() { const count = Number(process.env.X); }`,
          errors: [{ messageId: "requireNaNCheck", data: { name: "count" } }],
        },
        {
          code: `function a() { const count = Number(process.env.X); function b(count) { if (count) use(count); } }`,
          errors: [{ messageId: "requireNaNCheck", data: { name: "count" } }],
        },
      ],
    });
  });

  it("valid: ESM import style — validated with Number.isNaN", () => {
    esmRuleTester.run("require-nan-check-after-env-numeric-parse", requireNanCheckAfterEnvNumericParseRule, {
      valid: [`const count = parseInt(process.env.COUNT, 10); if (Number.isNaN(count)) throw new Error();`],
      invalid: [],
    });
  });

  it("invalid: ESM import style — missing NaN check", () => {
    esmRuleTester.run("require-nan-check-after-env-numeric-parse", requireNanCheckAfterEnvNumericParseRule, {
      valid: [],
      invalid: [
        {
          code: `const count = parseInt(process.env.COUNT, 10);`,
          errors: [{ messageId: "requireNaNCheck", data: { name: "count" } }],
        },
      ],
    });
  });
  it("valid: Number.isFinite guard (build_checkout_manifest.cjs pattern)", () => {
    cjsRuleTester.run("require-nan-check-after-env-numeric-parse", requireNanCheckAfterEnvNumericParseRule, {
      valid: [
        `const count = Number.parseInt(process.env.GH_AW_CHECKOUT_MANIFEST_COUNT || "0", 10); if (!Number.isFinite(count) || count < 0) { throw new Error("invalid"); }`,
        `const runId = parseInt(process.env.GITHUB_RUN_ID || "0", 10); if (Number.isFinite(runId)) { use(runId); }`,
        `const configuredDelay = Number.parseInt(process.env.DELAY_MS || "", 10); const delay = Number.isFinite(configuredDelay) && configuredDelay >= 0 ? configuredDelay : 100;`,
        `const count = parseInt(process.env.COUNT, 10); if (isFinite(count)) { use(count); }`,
      ],
      invalid: [],
    });
  });

  it("valid: truthiness guard on parsed value", () => {
    cjsRuleTester.run("require-nan-check-after-env-numeric-parse", requireNanCheckAfterEnvNumericParseRule, {
      valid: [
        `const runId = Number(process.env.GITHUB_RUN_ID || 0); if (!runId) { return; } use(runId);`,
        `const port = parseInt(process.env.PORT, 10); if (port) { listen(port); }`,
        `const port = parseInt(process.env.PORT, 10); const value = port ? port : 8080;`,
      ],
      invalid: [],
    });
  });

  it("tracks assignments, unary plus, wrappers, and one-level const aliases", () => {
    cjsRuleTester.run("require-nan-check-after-env-numeric-parse", requireNanCheckAfterEnvNumericParseRule, {
      valid: [
        `const raw = process.env.X; const n = parseInt(raw, 10); if (Number.isNaN(n)) throw new Error();`,
        `const { X: raw } = process.env; let n; n = +raw; if (!Number.isFinite(n)) throw new Error();`,
        `let n; n = Number(String(process.env.X)); if (isNaN(n)) throw new Error();`,
        `n = Number(process.env.X); if (Number.isNaN(n)) throw new Error();`,
        `n = +process.env.X; if (!n) throw new Error();`,
        `n = Number(process.env.X); function f(n) { return Number.isNaN(n); } if (isFinite(n)) use(n);`,
        `const n = Number(\`\${process.env.X}\`); if (n) use(n);`,
        `const raw = "42"; const n = Number(raw);`,
        `let raw = process.env.X; const n = Number(raw);`,
        `const raw = process.env.X; const alias = raw; const n = Number(alias);`,
        `const raw = process.env.X; raw = "42"; const n = Number(raw);`,
        `const raw = process.env.X; function f(raw) { const n = Number(raw); }`,
        `Math.max(1, Number(process.env.X)); const obj = { limit: parseInt(process.env.X) };`,
        `const { x = Number(process.env.X) } = {}; class C { x = Number(process.env.X); }`,
      ],
      invalid: [
        { code: `const raw = process.env.X; const n = parseInt(raw, 10);`, errors: [{ messageId: "requireNaNCheck", data: { name: "n" }, type: "CallExpression" }] },
        { code: `const { X } = process.env; const n = Number(X);`, errors: [{ messageId: "requireNaNCheck", data: { name: "n" }, type: "CallExpression" }] },
        { code: `const { X: raw } = process.env; const n = Number(raw);`, errors: [{ messageId: "requireNaNCheck", data: { name: "n" } }] },
        { code: `function f() { const n = Number(raw); } const raw = process.env.X;`, errors: [{ messageId: "requireNaNCheck", data: { name: "n" } }] },
        { code: `let n; n = Number(process.env.X);`, errors: [{ messageId: "requireNaNCheck", data: { name: "n" }, type: "CallExpression", column: 12 }] },
        { code: `let n; n = +process.env.X;`, errors: [{ messageId: "requireNaNCheck", data: { name: "n" }, type: "UnaryExpression" }] },
        { code: `const n = +process.env.X;`, errors: [{ messageId: "requireNaNCheck", data: { name: "n" }, type: "UnaryExpression" }] },
        { code: `const n = parseInt(String(process.env.X));`, errors: [{ messageId: "requireNaNCheck", data: { name: "n" }, type: "CallExpression", column: 11 }] },
        { code: `const n = Number(process.env.X.trim());`, errors: [{ messageId: "requireNaNCheck", data: { name: "n" } }] },
        { code: `const n = Number(\`value: \${process.env.X}\`);`, errors: [{ messageId: "requireNaNCheck", data: { name: "n" } }] },
        { code: `const n = Number(process.env.X); function f(n) { return Number.isNaN(n); }`, errors: [{ messageId: "requireNaNCheck", data: { name: "n" } }] },
        { code: `n = Number(process.env.X);`, errors: [{ messageId: "requireNaNCheck", data: { name: "n" } }] },
        { code: `n = Number(process.env.X); function f(n) { return Number.isNaN(n); }`, errors: [{ messageId: "requireNaNCheck", data: { name: "n" } }] },
        { code: `if (Number.isNaN(n)) throw new Error(); function f() { const n = Number(process.env.X); }`, errors: [{ messageId: "requireNaNCheck", data: { name: "n" } }] },
        { code: `let n = Number(process.env.X); function f() { let n; if (n) use(n); }`, errors: [{ messageId: "requireNaNCheck", data: { name: "n" } }] },
        {
          code: `let n; n = Number(process.env.X); n = Number(process.env.Y);`,
          errors: [
            { messageId: "requireNaNCheck", data: { name: "n" } },
            { messageId: "requireNaNCheck", data: { name: "n" } },
          ],
        },
      ],
    });
  });
});
