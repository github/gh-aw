const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const { collectScan, assessScans, writeScanEvidence } = require("./uk_ai_scan_evidence.cjs");

const timestamp = "2026-12-01T12:00:00.000Z";
const now = () => new Date(timestamp);
const alert = number => ({ number, state: "open", secret: "sensitive-fixture-value" });
const readable = { status: 0, stdout: "HTTP/2.0 200 OK\r\n\r\n" };
const diagnostics = { http_status: 200, availability: "available", credential_read_access: "verified" };
const collect = (source, result) => collectScan(source, "github/gh-aw", { run: (_, args) => (args.includes("--silent") ? readable : result), now });
const success = (source, pages) => collect(source, { status: 0, stdout: JSON.stringify(pages) });

for (const source of ["code-scanning", "secret-scanning"]) {
  test(`${source}: successful empty read is a verified zero`, () => {
    const evidence = success(source, [[]]);
    assert.deepEqual(evidence, {
      source,
      status: "available",
      checked_at: timestamp,
      observed_at: timestamp,
      diagnostics,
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
      assert.deepEqual(options.stdio, ["ignore", "pipe", "pipe"]);
      assert.ok(options.timeout > 0);
      if (args.includes("--silent")) {
        assert.deepEqual(args, ["api", "--include", "--silent", "repos/github/gh-aw/secret-scanning/alerts?state=open&per_page=1"]);
        return readable;
      }
      assert.deepEqual(args, ["api", "--paginate", "--slurp", "repos/github/gh-aw/secret-scanning/alerts?state=open&per_page=100"]);
      return { status: 0, stdout: "[[]]" };
    },
  });
});

for (const source of ["code-scanning", "secret-scanning"]) {
  for (const [status, access] of [
    [401, "denied"],
    [403, "denied"],
    [404, "unknown"],
    [429, "unknown"],
    [503, "unknown"],
  ]) {
    test(`${source}: HTTP ${status} is redacted, incomplete and not retried`, () => {
      let calls = 0;
      const evidence = collectScan(source, "github/gh-aw", {
        now,
        run(_, args) {
          calls++;
          assert.ok(args.includes("--silent"));
          return {
            status: 1,
            stdout: `HTTP/2.0 ${status} Error\r\nX-Sensitive: sensitive-fixture-value\r\n\r\n`,
            stderr: "sensitive-fixture-value",
          };
        },
      });
      assert.equal(calls, 1);
      assert.deepEqual(evidence.diagnostics, { http_status: status, availability: "unknown", credential_read_access: access });
      assert.equal(evidence.status, "unavailable");
      assert.equal(evidence.observed_at, null);
      assert.ok(!("count" in evidence));
      const assessed = assessScans([evidence], now());
      assert.equal(assessed.status, "incomplete");
      assert.deepEqual(assessed.sources.find(item => item.source === source).diagnostics, evidence.diagnostics);
      assert.ok(!JSON.stringify(assessed).includes("sensitive-fixture-value"));
    });
  }
}

test("a missing, malformed, timed-out or failed status check never starts collection", () => {
  for (const result of [
    { status: 0, stdout: "" },
    { status: 0, stdout: "sensitive-fixture-value" },
    { status: 1, stdout: "HTTP/2.0 200 OK\r\n\r\n" },
    { status: null, error: new Error("sensitive-fixture-value") },
  ]) {
    let calls = 0;
    const evidence = collectScan("secret-scanning", "github/gh-aw", {
      now,
      run: () => {
        calls++;
        return result;
      },
    });
    assert.equal(calls, 1);
    assert.equal(evidence.status, "unavailable");
    assert.equal(evidence.diagnostics.availability, "unknown");
    assert.ok(!JSON.stringify(evidence).includes("sensitive-fixture-value"));
  }
});

test("a successful status check cannot turn failed pagination into complete evidence", () => {
  const evidence = collect("secret-scanning", { status: 1, stdout: JSON.stringify([[alert(1)]]), stderr: "sensitive-fixture-value" });
  assert.equal(evidence.status, "partial");
  assert.equal(evidence.observed_at, null);
  assert.deepEqual(evidence.diagnostics, diagnostics);
  assert.equal(assessScans([success("code-scanning", [[]]), evidence], now()).status, "incomplete");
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

test("scan evidence is written to distinct private directories without changing its contents", t => {
  const runnerTemp = fs.mkdtempSync(path.join(os.tmpdir(), "uk-ai-runner-"));
  t.after(() => fs.rmSync(runnerTemp, { recursive: true, force: true }));
  const full = assessScans([success("code-scanning", [[alert(42)]]), success("secret-scanning", [[]])], now());
  const incomplete = assessScans([success("code-scanning", [[]])], now());
  const first = writeScanEvidence(full, runnerTemp);
  const second = writeScanEvidence(incomplete, runnerTemp);
  assert.notEqual(first, second);

  for (const [dir, evidence] of [
    [first, full],
    [second, incomplete],
  ]) {
    assert.equal(path.dirname(dir), path.join(runnerTemp, "gh-aw"));
    assert.equal(fs.statSync(dir).mode & 0o777, 0o700);
    const files = {
      "open-code-scanning-alerts.json": evidence.sources[0],
      "open-secret-scanning-alerts.json": evidence.sources[1],
      "scan-evidence.json": evidence,
    };
    assert.deepEqual(fs.readdirSync(dir).sort(), Object.keys(files));
    for (const [name, content] of Object.entries(files)) {
      const fd = fs.openSync(path.join(dir, name), "r");
      try {
        assert.equal(fs.fstatSync(fd).mode & 0o777, 0o600);
        assert.deepEqual(JSON.parse(fs.readFileSync(fd, "utf8")), content);
      } finally {
        fs.closeSync(fd);
      }
    }
  }
});

test("workflow requires scan coverage before noop and names the escalation reviewer", () => {
  const workflow = fs.readFileSync(path.join(__dirname, "../workflows/uk-ai-operational-resilience.md"), "utf8");
  assert.ok(workflow.includes("node .github/scripts/uk_ai_scan_evidence.cjs"));
  assert.ok(!workflow.includes('|| echo "[]"'));
  assert.ok(workflow.includes("Never call `noop` or describe the run as clean"));
  assert.ok(workflow.includes("@dsyme"));
  assert.ok(workflow.includes("24 hours"));
});
