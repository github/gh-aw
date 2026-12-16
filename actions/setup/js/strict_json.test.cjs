import { describe, expect, it } from "vitest";
const assert = require("node:assert/strict");
const { MAX_PARSE_BYTES, MAX_SNAPSHOT_PARSE_BYTES, canonical, canonicalBytes, parseStrictJSON, utf8Compare } = require("./strict_json.cjs");

describe("strict JSON canonical codec", () => {
  it("sorts object members by UTF-8 bytes, independently of insertion and Unicode UTF-16 order", () => {
    const a = { "\u{10000}": "𐀀", "\uE000": "", "2": 2, "10": 10, "<>&": "<>&", __proto__: null };
    const b = Object.fromEntries(Object.entries(a).reverse());
    assert.equal(canonical(a), canonical(b));
    assert.equal(canonical(a), '{"10":10,"2":2,"<>&":"<>&","":"","𐀀":"𐀀"}');
    assert.equal(utf8Compare("\uE000", "\u{10000}"), -1);
    assert.equal(canonicalBytes("é"), 4);
  });
  it("matches byte ordering across fast-path keys, BMP boundaries and surrogate fallback", () => {
    const values = ["", "\0", "a", "aa", "work_id", "\x7f", "\u0080", "\u00e9", "\u07ff", "\u0800", "\ud7ff", "\ue000", "\uffff", "\u{10000}", "\u{10ffff}", "\ud800", "\udc00"];
    for (const left of values)
      for (const right of values) {
        assert.equal(utf8Compare(left, right), Buffer.compare(Buffer.from(left, "utf8"), Buffer.from(right, "utf8")));
      }
  });
  it("rejects duplicate decoded keys, unsafe numeric IDs, invalid Unicode, and unknown JSON values", () => {
    for (const input of ['{"x":1,"x":2}', '{"x":1,"\\u0078":2}', '{"x":{"a":1,"a":1}}', "9007199254740992", "1.0", "1e0", "-0", '"\\uD800"', "[1,]", '{"a":1,}']) {
      assert.throws(() => parseStrictJSON(input), /codec_invalid|duplicate_key|noncanonical_number|invalid_unicode/);
    }
    for (const input of [undefined, NaN, Infinity, 1.1, 9007199254740992, 1n, "\uD800", new Date()]) {
      assert.throws(() => canonical(input), /codec_invalid|noncanonical_number|invalid_unicode/);
    }
    assert.equal(canonical(parseStrictJSON('{"__proto__":{},"value":0}')), '{"__proto__":{},"value":0}');
  });
  it("preserves independently specified codec rejection codes", () => {
    const fixture = require("../../../specs/work-queue/fixtures/canonical.json");
    for (const test of fixture.error_codes) {
      assert.throws(() => parseStrictJSON(test.input), { code: test.code }, test.name);
    }
    for (const value of ["\uD800", "\uDC00"]) {
      assert.throws(() => parseStrictJSON(`"${value}"`), { code: "invalid_unicode" });
      assert.throws(() => canonical(value), { code: "invalid_unicode" });
    }
    for (const input of ['"\\uZZZZ"', '"\\x00"', '"unterminated']) {
      assert.throws(() => parseStrictJSON(input), { code: "codec_invalid" });
    }
  });
  it("uses invalid_unicode for every unpaired scalar without reclassifying malformed JSON", () => {
    for (const text of ['"\\ud800"', '"\\udc00"', '"\\ud800x"', '"\\ud800\\u0041"', '"\\ud800\\ud800\\udc00"', '"\\udc00\\ud800"', '{"\\ud800":1}', '{"outer":[{"value":"\\udc00"}]}'])
      assert.throws(() => parseStrictJSON(text), { code: "invalid_unicode" }, text);
    for (const scalar of ["\ud800", "\udc00", "\ud800x", "x\udc00", "\ud800\ud800\udc00", "\udc00\ud800"]) {
      for (const text of [`"${scalar}"`, `{"${scalar}":1}`, `{"outer":["${scalar}"]}`]) assert.throws(() => parseStrictJSON(text), { code: "invalid_unicode" });
      for (const value of [scalar, { [scalar]: 1 }, { outer: [scalar] }]) assert.throws(() => canonical(value), { code: "invalid_unicode" });
    }
    for (const text of ['"\\ud80"', '"\\ud800\\uZZZZ"', '"\\ud800\\x00"', '"\\ud800']) assert.throws(() => parseStrictJSON(text), { code: "codec_invalid" }, text);
    const paired = "\ud83d\ude00";
    assert.equal(parseStrictJSON('"\\ud83d\\ude00"'), paired);
    assert.equal(canonical(parseStrictJSON(`"${paired}"`)), `"${paired}"`);
  });
  it("rejects typed nonintegral, unsafe and negative-zero values without changing them", () => {
    const fixture = require("../../../specs/work-queue/fixtures/canonical.json");
    for (const test of fixture.typed_number_rejections) {
      assert.throws(() => canonical(JSON.parse(test.input)), { code: test.code }, test.name);
    }
  });
  it("applies all independent typed numeric literals before any lossy JSON encoding", () => {
    const fixture = require("../../../specs/work-queue/fixtures/canonical-typed.json");
    assert.equal(fixture.cases.length, 25);
    for (const test of fixture.cases) {
      const number = test.literal === "NaN" ? NaN : test.literal === "+Infinity" ? Infinity : test.literal === "-Infinity" ? -Infinity : Number(test.literal);
      const value = test.container === "object" ? { value: number } : test.container === "array" ? [number] : test.container === "nested" ? { payload: { numbers: [number], sentinel: "9007199254740993" } } : number;
      if (Object.hasOwn(test, "code")) assert.throws(() => canonical(value), { code: test.code }, test.name);
      else assert.equal(canonical(value), test.expected, test.name);
    }
    for (const value of [undefined, 1n, new Date(), [undefined]]) assert.throws(() => canonical(value), { code: "codec_invalid" });
  });
  it("bounds JSON nesting before unbounded recursion", () => {
    assert.throws(() => parseStrictJSON("[".repeat(66) + "0" + "]".repeat(66)), /resource_limit/);
  });
  it("permits bounded snapshot framing above 80 MiB without enlarging default wire parsing", () => {
    assert.equal(MAX_PARSE_BYTES, 80 * 1024 * 1024);
    assert.equal(MAX_SNAPSHOT_PARSE_BYTES, 161 * 1024 * 1024);
    const decodedLength = (MAX_PARSE_BYTES - 2) / 2;
    const transactionLog = `"${"\\\\".repeat(decodedLength)}"`;
    const frame = `{"transactionLog":${JSON.stringify(transactionLog)}}`;
    assert.equal(Buffer.byteLength(transactionLog), MAX_PARSE_BYTES);
    assert.ok(Buffer.byteLength(frame) > 2 * MAX_PARSE_BYTES);
    assert.ok(Buffer.byteLength(frame) <= MAX_SNAPSHOT_PARSE_BYTES);
    assert.throws(() => parseStrictJSON(frame), { code: "resource_limit" });
    const snapshot = parseStrictJSON(frame, { maxBytes: MAX_SNAPSHOT_PARSE_BYTES });
    assert.equal(snapshot.transactionLog, transactionLog);
    assert.equal(parseStrictJSON(snapshot.transactionLog).length, decodedLength);
    assert.throws(() => parseStrictJSON(frame), { code: "resource_limit" });
  });
  it("validates framing overrides and counts UTF-8 bytes at the exact boundary", () => {
    assert.equal(parseStrictJSON('"é"', { maxBytes: 4 }), "é");
    assert.throws(() => parseStrictJSON('"é"', { maxBytes: 3 }), { code: "resource_limit" });
    for (const maxBytes of [0, -1, 1.5, NaN, Infinity, null, "4", MAX_SNAPSHOT_PARSE_BYTES + 1]) {
      assert.throws(() => parseStrictJSON("null", { maxBytes }), { code: "resource_limit" });
    }
    assert.equal(parseStrictJSON("null", { maxBytes: MAX_SNAPSHOT_PARSE_BYTES }), null);
  });
  it("retains every strict codec guard with the larger framing limit", () => {
    const options = { maxBytes: MAX_SNAPSHOT_PARSE_BYTES };
    for (const test of require("../../../specs/work-queue/fixtures/canonical.json").error_codes) {
      assert.throws(() => parseStrictJSON(test.input, options), { code: test.code }, test.name);
    }
    assert.throws(() => parseStrictJSON("[".repeat(66) + "0" + "]".repeat(66), options), { code: "resource_limit" });
    assert.throws(() => parseStrictJSON(`[${"0,".repeat(16384)}0]`, options), { code: "resource_limit" });
    assert.equal(canonical(parseStrictJSON('{"__proto__":{},"value":0}', options)), '{"__proto__":{},"value":0}');
  });
});

describe("strict JSON numeric options", () => {
  it("allows finite observations while checking exact integer tokens at selected paths", () => {
    const options = { finiteNumbersIn: true, exactIntegerAt: path => path.join(".") === "items.0.count" };
    expect(parseStrictJSON('{"items":[{"count":1e2,"measure":0.5}]}', options).items[0]).toMatchObject({ count: 100, measure: 0.5 });
    for (const token of ["1.0000000000000001", "1e-9999", "9007199254740991.1", "9007199254740992"]) {
      expect(() => parseStrictJSON(`{"items":[{"count":${token}}]}`, options)).toThrow(/noncanonical_number/);
    }
    expect(() => parseStrictJSON('{"items":[{"count":1,"count":2}]}', options)).toThrow(/duplicate_key/);
    expect(() => parseStrictJSON('{"measure":0.5}')).toThrow(/noncanonical_number/);
    expect(parseStrictJSON('{"measure":0.5}', { finiteNumbersIn: "measure" }).measure).toBe(0.5);
  });
});
