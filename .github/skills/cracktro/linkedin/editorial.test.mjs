import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { createRequire } from "node:module";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { describe, test } from "node:test";
import { fileURLToPath } from "node:url";
import { loadLayout } from "../build/layout.js";
import { loadSlides } from "../build/slides.js";
import { check, contentSlides, decodeView, deepLink, inventory, LEDGER, readLedger, record, select, setStatus, similarity } from "./editorial.mjs";

const layout = loadLayout();
const deck = inventory(loadSlides(layout.slides));
const URL_ = "https://example.test/deck/";

/** @param {string} id @param {string} heading @param {string} summary @param {string[]} keywords @param {boolean} [header] */
const slide = (id, heading, summary, keywords, header = false) => ({ id, heading, summary: header ? `Band header (${heading}): ${summary}` : summary, keywords, illustrative: false, captions: [], line: 1 });
const items = inventory([
  slide("title", "Title", "Opening title slide.", ["title"]),
  slide("security", "Security", "Defence in depth.", ["security"], true),
  slide("firewall", "Network firewall", "An egress firewall allowlists the domains the agent may reach.", ["firewall", "egress", "allowlist", "network"]),
  slide("safe-outputs", "Safe outputs", "The agent proposes writes; a separate job with write permissions applies them after validation.", ["safe outputs", "permissions", "write job"]),
  slide("threat-detection", "Threat detection", "A detection job scans the agent's proposed outputs for prompt injection before they apply.", ["threat detection", "prompt injection", "safe outputs"]),
  slide("ops", "Operations", "Running agents at scale.", ["ops"], true),
  slide("cost", "Token cost", "Token budgets and model routing keep agent cost predictable.", ["cost", "tokens", "budget", "model routing"]),
  slide("cache", "Prompt caching", "Prompt caching cuts token cost for repeated context.", ["prompt caching", "tokens", "cost"]),
  slide("finale", "Finale", "Thanks.", ["finale"]),
]);

const entry = (/** @type {Partial<import("./editorial.mjs").Entry>} */ e) => ({
  id: "li-x",
  date: "2026-01-06",
  title: "T",
  concept: "",
  summary: "",
  keywords: [],
  related: [],
  slides: ["firewall"],
  link: URL_,
  issue: null,
  status: "proposed",
  ...e,
});

describe("selection", () => {
  test("is deterministic per seed and never features band headers, the title or the finale", () => {
    const a = select(deck, [], { seed: "2026-01-06" }),
      b = select(deck, [], { seed: "2026-01-06" });
    assert.deepEqual(a, b);
    const banned = new Set([deck[0].id, deck.at(-1)?.id, ...deck.filter(it => it.header).map(it => it.id)]);
    for (const seed of ["a", "b", "c", "d", "e", "f"]) {
      const res = select(deck, [], { seed });
      assert.ok(res.slides.length <= 12);
      for (const s of res.slides) assert.ok(!banned.has(s.id), `${seed}: ${s.id}`);
      const idx = res.slides.map(s => deck.findIndex(it => it.id === s.id));
      assert.deepEqual(
        idx,
        [...idx].sort((x, y) => x - y),
        "deck order"
      );
    }
    assert.deepEqual(
      contentSlides(items).map(it => it.id),
      ["firewall", "safe-outputs", "threat-detection", "cost", "cache"]
    );
  });

  test("gathers related slides around the anchor and favours concepts the ledger has not covered", () => {
    const covered = [entry({ concept: "Network firewall egress allowlist", summary: "safe outputs permissions write job threat detection prompt injection", keywords: ["firewall", "safe outputs", "threat detection"] })];
    let fresh = 0;
    for (let i = 0; i < 200; i++) {
      const res = select(items, covered, { seed: String(i), min: 2 });
      if (res.anchor?.id === "cost" || res.anchor?.id === "cache") fresh++;
      if (res.anchor?.id === "cost")
        assert.ok(
          res.slides.some(s => s.id === "cache"),
          "related slide joins the anchor"
        );
    }
    // weighted, not exclusive: covered areas stay reachable for a genuinely different narrative
    assert.ok(fresh >= 150, `${fresh}/200 anchors on uncovered concepts`);
  });

  test("brings an example's pattern slide along, or leaves the example out when it does not fit", () => {
    const rows = [{ id: "threat-detection", parent: "safe-outputs" }];
    for (let i = 0; i < 50; i++) {
      const res = select(items, [], { seed: String(i), min: 1, deck: rows }),
        ids = res.slides.map(s => s.id);
      if (ids.includes("threat-detection")) assert.ok(ids.includes("safe-outputs"), `${i}: ${ids}`);
      assert.doesNotThrow(() => deepLink(items, ids, "T", URL_, rows));
      const one = select(items, [], { seed: String(i), max: 1, min: 1, deck: rows });
      assert.notDeepEqual(
        one.slides.map(s => s.id),
        ["threat-detection"]
      );
    }
  });

  test("anchors always fit with their complete valid parent chains", () => {
    const rows = [
      { id: "firewall", parent: "missing" },
      { id: "safe-outputs", parent: "threat-detection" },
      { id: "threat-detection", parent: "safe-outputs" },
      { id: "cache", parent: "cost" },
    ];
    for (let i = 0; i < 50; i++) {
      for (const max of [1, 2]) {
        const res = select(items, [], { seed: String(i), min: 1, max, deck: rows });
        const ids = res.slides.map(s => s.id);
        assert.ok(ids.includes(res.anchor.id), `${i}: anchor must be included`);
        assert.ok(!ids.some(id => ["firewall", "safe-outputs", "threat-detection"].includes(id)));
        assert.ok(ids.length <= max);
        assert.doesNotThrow(() => deepLink(items, ids, "T", URL_, rows));
      }
    }
  });

  test("reports no valid anchor when every chain is invalid or too long", () => {
    const only = items.filter(it => ["title", "firewall", "safe-outputs", "finale"].includes(it.id));
    for (const rows of [
      [
        { id: "firewall", parent: "missing" },
        { id: "safe-outputs", parent: "title" },
      ],
      [
        { id: "firewall", parent: "safe-outputs" },
        { id: "safe-outputs", parent: "firewall" },
      ],
    ]) {
      const res = select(only, [], { min: 1, max: 1, deck: rows });
      assert.equal(res.anchor, null);
      assert.deepEqual(res.slides, []);
      assert.equal(res.sufficient, false);
      assert.match(res.warnings.join(" "), /skip the run/);
    }
  });

  test("includes transitive parents and excludes chains exceeding the cap", () => {
    const rows = [
      { id: "threat-detection", parent: "safe-outputs" },
      { id: "safe-outputs", parent: "firewall" },
    ];
    let sawChain = false;
    for (let i = 0; i < 100; i++) {
      const small = select(items, [], { seed: String(i), min: 1, max: 2, related: 0, deck: rows });
      assert.ok(small.slides.some(s => s.id === small.anchor.id));
      assert.ok(!small.slides.some(s => s.id === "threat-detection"));
      const large = select(items, [], { seed: String(i), min: 1, max: 3, related: 0, deck: rows });
      const ids = large.slides.map(s => s.id);
      if (ids.includes("threat-detection")) {
        sawChain = true;
        assert.ok(ids.includes("safe-outputs") && ids.includes("firewall"));
        assert.doesNotThrow(() => deepLink(items, ids, "T", URL_, rows));
      }
    }
    assert.ok(sawChain);
  });

  test("rejects invalid selection bounds", () => {
    for (const opts of [{ max: 0 }, { max: 13 }, { max: NaN }, { max: 1.5 }, { min: 0 }, { min: 1.5 }, { min: NaN }, { min: 5, max: 4 }]) {
      assert.throws(() => select(items, [], opts), /must be an integer/);
    }
  });

  test("reports insufficient material", () => {
    const res = select(items, [], { seed: "x", min: 5 });
    assert.equal(res.sufficient, false);
    assert.match(res.warnings.join(" "), /skip the run/);
  });
});

describe("selection CLI", () => {
  const script = fileURLToPath(new URL("./editorial.mjs", import.meta.url));
  const run = (...args) => spawnSync(process.execPath, [script, "select", "--ledger", `${script}.missing`, ...args], { encoding: "utf8" });

  test("rejects malformed, out-of-range and inconsistent bounds", () => {
    for (const flag of ["--min", "--max"]) {
      for (const value of ["", "0", "-1", "1.5", "1e1", "NaN", "Infinity", "9999999999999999999999", "13"]) {
        const res = run(flag, value);
        assert.equal(res.status, 2, `${flag} ${value}: ${res.stderr}`);
        assert.match(res.stderr, /must be/);
        assert.equal(res.stdout, "");
      }
    }
    assert.equal(run("--min", "5", "--max", "4").status, 2);
    assert.equal(run("--max", "2").status, 2, "default minimum must also fit");
  });

  test("accepts valid bounds", () => {
    const res = run("--min", "1", "--max", "2", "--seed", "test");
    assert.equal(res.status, 0, res.stderr);
    const result = JSON.parse(res.stdout);
    assert.ok(result.slides.length >= 1 && result.slides.length <= 2);
    assert.ok(result.slides.some(s => s.id === result.anchor.id));
  });
});

describe("deduplication", () => {
  const ledger = [
    entry({
      id: "li-sec",
      concept: "Defence in depth for agents: safe outputs separate the agent from write permissions",
      summary: "The agent runs read-only and proposes writes; a separate job validates and applies them.",
      keywords: ["safe outputs", "permissions", "least privilege", "write job"],
      slides: ["safe-outputs", "firewall"],
    }),
  ];

  test("flags the same concept told with different slides", () => {
    const p = {
      title: "Least privilege",
      concept: "Separating the agent from write permissions with safe outputs",
      summary: "A read-only agent proposes writes that a separate job validates and applies.",
      keywords: ["safe outputs", "least privilege", "permissions"],
      slides: ["threat-detection", "cache"],
    };
    const [m] = similarity(p, ledger);
    assert.equal(m.duplicate, true);
    assert.deepEqual(m.sharedSlides, []);
    assert.equal(check(items, ledger, p, URL_).ok, false);
  });

  test("allows a shared slide in a genuinely different narrative", () => {
    const p = {
      title: "Token economics",
      concept: "Keeping agent token cost predictable",
      summary: "Budgets, model routing and prompt caching bound what each run spends.",
      keywords: ["token cost", "model routing", "prompt caching"],
      slides: ["safe-outputs", "cost", "cache"],
    };
    const [m] = similarity(p, ledger);
    assert.equal(m.duplicate, false);
    assert.deepEqual(m.sharedSlides, ["safe-outputs"]);
    assert.equal(check(items, ledger, p, URL_).ok, true);
  });

  test("blocks a repeat on the next run, reading the ledger projection or a JSONL file", () => {
    const dir = mkdtempSync(join(tmpdir(), "editorial-"));
    try {
      const p = {
        title: "Token economics",
        concept: "Keeping agent token cost predictable",
        summary: "Budgets, model routing and prompt caching bound what each run spends.",
        keywords: ["token cost", "model routing", "prompt caching"],
        slides: ["cache", "cost"],
      };
      assert.deepEqual(readLedger(join(dir, "missing.db")), [], "first run: no projection yet");
      const first = record(items, [], p, URL_, "2026-01-06");
      assert.equal(first.entry?.id, "li-2026-01-06-keeping-agent-token-cost-predictable");
      assert.deepEqual(first.entry?.slides, ["cost", "cache"], "deck order");
      assert.equal(first.entry?.status, "proposed");
      // what the trusted persistence job materializes from `ledger_append` insert: a `state(key, value)` table
      const db = join(dir, "ledger.db"),
        { DatabaseSync } = createRequire(import.meta.url)("node:sqlite"),
        w = new DatabaseSync(db);
      w.exec("CREATE TABLE state (key TEXT PRIMARY KEY, value TEXT NOT NULL)");
      w.prepare("INSERT INTO state VALUES (?, ?)").run(first.entry?.id, JSON.stringify(first.entry));
      w.close();
      const jsonl = join(dir, "ledger.jsonl");
      writeFileSync(jsonl, JSON.stringify(first.entry) + "\n");
      for (const file of [db, jsonl]) {
        const ledger = readLedger(file);
        assert.deepEqual(ledger, [first.entry]);
        const again = record(items, ledger, { ...p, concept: "Predictable token cost for agents", slides: ["cost", "cache", "firewall"] }, URL_, "2026-01-07");
        assert.equal(again.ok, false, file);
        assert.equal(again.entry, null);
      }
      const done = setStatus(readLedger(db), "li-2026-01-06-keeping-agent-token-cost-predictable", "published", 42);
      assert.deepEqual([done[0].status, done[0].issue], ["published", 42]);
      assert.throws(() => setStatus(done, done[0].id, "live"), /status must be/);
      writeFileSync(jsonl, "{}\n");
      assert.throws(() => readLedger(jsonl), /ledger\.jsonl:1: ledger entry needs a non-empty "id"/);
      assert.equal(LEDGER, "linkedin-publications");
    } finally {
      rmSync(dir, { recursive: true, force: true });
    }
  });
});

describe("deep links", () => {
  test("encode the exact slide collection in deck order as the runtime decodes it", () => {
    const ids = [deck[40].id, deck[12].id, deck[25].id];
    const link = deepLink(deck, ids, "  Safe outputs, end to end  ", layout.url);
    const u = new URL(link.url);
    assert.equal(`${u.origin}${u.pathname}`, layout.url.split(/[?#]/)[0]);
    assert.equal(u.searchParams.get("slide"), deck[12].id);
    assert.deepEqual(decodeView(link.url), { t: "Safe outputs, end to end", s: [deck[12].id, deck[25].id, deck[40].id] });
    assert.doesNotMatch(u.searchParams.get("view") || "", /[+/=]/, "base64url without padding");
    assert.equal(deepLink(deck, ids, "Safe outputs, end to end", layout.url).url, link.url, "deterministic");
  });

  test("truncates the title like the runtime and keeps non-ASCII text", () => {
    const t = "Défense en profondeur ".repeat(6);
    assert.equal(decodeView(deepLink(items, ["firewall"], t, URL_).url).t, t.trim().slice(0, 80));
  });

  test("rejects unknown, duplicate and orphaned example slides", () => {
    assert.throws(() => deepLink(items, ["firewall", "nope"], "T", URL_), /unknown slide ids: nope/);
    assert.throws(() => deepLink(items, ["firewall", "firewall"], "T", URL_), /duplicate/);
    assert.throws(() => deepLink(items, [], "T", URL_), /no slides/);
    assert.throws(() => deepLink(items, ["firewall"], "T", ""), /no `url`/);
    const rows = [{ id: "safe-outputs" }, { id: "threat-detection", parent: "safe-outputs" }];
    assert.throws(() => deepLink(items, ["threat-detection", "cost"], "T", URL_, rows), /threat-detection \(needs safe-outputs\)/);
    assert.deepEqual(deepLink(items, ["threat-detection", "safe-outputs"], "T", URL_, rows).slides, ["safe-outputs", "threat-detection"]);
  });
});
