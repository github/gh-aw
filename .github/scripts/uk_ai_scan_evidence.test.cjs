const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const { collectScan, assessScans } = require("./uk_ai_scan_evidence.cjs");

const timestamp = "2026-12-01T12:00:00.000Z";
const now = () => new Date(timestamp);
const alert = number => ({ number, state: "open", secret: "sensitive-fixture-value" });
const collect = (source, result) => collectScan(source, "github/gh-aw", { run: () => result, now });
const success = (source, pages) => collect(source, { status: 0, stdout: JSON.stringify(pages) });

for (const source of ["code-scanning", "secret-scanning"]) {
  test(`${source}: successful empty read is a verified zero`, () => {
    const evidence = success(source, [[]]);
    assert.deepEqual(evidence, {
      source,
      status: "available",
      checked_at: timestamp,
      observed_at: timestamp,
      count: 0,
      alert_numbers: [],
    });
  });

  test(`${source}: successful non-empty paginated read retains only alert numbers`, () => {
    const pages = [Array.from({ length: 100 }, (_, index) => alert(index + 1)), [alert(101)]];
    const evidence = success(source, pages);
    assert.equal(evidence.count, 101);
    assert.equal(evidence.status, "available");
    assert.deepEqual(
      evidence.alert_numbers,
      Array.from({ length: 101 }, (_, index) => index + 1)
    );
    assert.ok(!JSON.stringify(evidence).includes("sensitive-fixture-value"));
  });

  for (const [index, result] of [
    { status: 1, stderr: "sensitive-fixture-value" },
    { status: null, error: new Error("sensitive-fixture-value") },
    { status: 1, stdout: JSON.stringify([[alert(1)]]) },
    { status: 0, stdout: "not json sensitive-fixture-value" },
    { status: 0, stdout: "" },
    ...[[], {}, [null], [{ message: "sensitive-fixture-value" }], [[{}]], [[alert(1), alert(1)]], [[alert(1)], []], [[{ number: 1, state: "closed" }]], [[{ number: -1, state: "open" }]]].map(pages => ({
      status: 0,
      stdout: JSON.stringify(pages),
    })),
  ].entries()) {
    test(`${source}: rejects incomplete/malformed read case ${index + 1}`, () => {
      const evidence = collect(source, result);
      assert.notEqual(evidence.status, "available");
      assert.equal(evidence.observed_at, null);
      assert.equal(evidence.checked_at, timestamp);
      assert.ok(!("count" in evidence));
      assert.ok(!("alert_numbers" in evidence));
      assert.ok(!JSON.stringify(evidence).includes("sensitive-fixture-value"));
    });
  }
}

test("collector requests complete pagination and captures diagnostics without printing them", () => {
  collectScan("secret-scanning", "github/gh-aw", {
    now,
    run(command, args, options) {
      assert.equal(command, "gh");
      assert.deepEqual(args, ["api", "--paginate", "--slurp", "repos/github/gh-aw/secret-scanning/alerts?state=open&per_page=100"]);
      assert.deepEqual(options.stdio, ["ignore", "pipe", "pipe"]);
      assert.ok(options.timeout > 0);
      return { status: 0, stdout: "[[]]" };
    },
  });
});

const complete = () => ["code-scanning", "secret-scanning"].map(source => success(source, [[]]));

test("fresh complete reads, including zero, permit complete coverage", () => {
  assert.equal(assessScans(complete(), now()).status, "complete");
});

test("missing, unavailable, partial and malformed required sources block clean decisions", () => {
  for (const status of ["unavailable", "partial", "malformed"]) {
    const sources = complete();
    sources[1] = { source: "secret-scanning", status };
    const result = assessScans(sources, now());
    assert.equal(result.status, "incomplete");
    assert.equal(result.sources[1].source, "secret-scanning");
    assert.ok(!("count" in result.sources[1]));
  }
  assert.equal(assessScans([], now()).status, "incomplete");
});

test("stale, invalid or future freshness timestamps block clean decisions and remove counts", () => {
  for (const observed_at of ["2026-11-30T11:59:59Z", "invalid", null, "2026-12-01T12:00:01Z"]) {
    const sources = complete();
    sources[0].observed_at = observed_at;
    const result = assessScans(sources, now());
    assert.equal(result.status, "incomplete");
    assert.equal(result.sources[0].status, "stale");
    assert.ok(!("count" in result.sources[0]));
  }
});

test("workflow requires scan coverage before noop and names the escalation reviewer", () => {
  const workflow = fs.readFileSync(path.join(__dirname, "../workflows/uk-ai-operational-resilience.md"), "utf8");
  assert.ok(workflow.includes("node .github/scripts/uk_ai_scan_evidence.cjs"));
  assert.ok(!workflow.includes('|| echo "[]"'));
  assert.ok(workflow.includes("Never call `noop` or describe the run as clean"));
  assert.ok(workflow.includes("@dsyme"));
  assert.ok(workflow.includes("24 hours"));
  assert.match(workflow, /create-issue:\s*\n\s*expires: false/);
});
