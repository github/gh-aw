import { test } from "node:test";
import assert from "node:assert/strict";
import { loadEngine } from "./check.mjs";

// Sandbox values come from another realm: compare plain copies.
const plain = value => JSON.parse(JSON.stringify(value));
const T = loadEngine();

const entity = (id, extra = {}) => ({ id, kind: "concept", name: id.toUpperCase(), text: `About ${id}.`, path: "src", ...extra });
const relation = (from, verb, to, extra = {}) => ({ from, verb, to, text: `${from} ${verb} ${to}.`, path: "src", ...extra });
const deck = (extra = {}) => ({ id: "demo", title: "Demo", subject: "src/demo", summary: "A demo deck.", entities: [entity("a"), entity("b")], relations: [relation("a", "has-many", "b")], ...extra });

const sampleCards = () =>
  T.cards(
    deck({
      entities: [entity("a"), entity("b"), entity("c")],
      relations: [relation("a", "has-many", "b"), relation("a", "has-a", "b"), relation("a", "has-many", "c")],
    })
  );

test("vocabulary lists the ten kinds and the ten verbs in order", () => {
  assert.deepEqual(plain(T.KINDS), ["module", "object", "struct", "enum", "error", "invariant", "constant", "directory", "file", "concept"]);
  assert.deepEqual(Object.keys(T.VERBS), ["has-a", "has-many", "is-like", "implements", "extends", "indexed-by", "part-of", "requires", "guarantees", "has-type"]);
});

test("validate accepts a minimal deck", () => {
  assert.deepEqual(plain(T.validate(deck())), []);
});

test("validate rejects each broken rule", () => {
  const rejects = (def, fragment) => {
    const messages = T.validate(def);
    assert.ok(
      messages.some(m => m.includes(fragment)),
      `${fragment}: ${JSON.stringify(messages)}`
    );
  };
  rejects(deck({ id: "Bad_ID" }), "deck: id must be lower-case kebab-case");
  rejects(deck({ summary: " " }), "demo: summary must be a non-empty string of at most 240 characters");
  rejects(deck({ entities: [] }), "entities must list 1 to 500 entities");
  rejects(deck({ entities: [entity("a"), entity("a")], relations: [] }), "entities[1] (a): duplicate id");
  rejects(deck({ entities: [entity("a", { kind: "thing" }), entity("b")] }), 'entities[0] (a): unknown kind "thing"');
  rejects(deck({ entities: [entity("a", { text: "" }), entity("b")] }), "entities[0] (a): text must be a non-empty string of at most 280 characters");
  rejects(deck({ entities: [entity("a", { text: "x".repeat(281) }), entity("b")] }), "entities[0] (a): text must be");
  for (const path of ["../x", "/x", "a/./b"]) rejects(deck({ entities: [entity("a", { path }), entity("b")] }), "entities[0] (a): path must be a repository-relative path");
  rejects(deck({ entities: [entity("a", { path: "x.go", anchor: "one\ntwo" }), entity("b")] }), "entities[0] (a): anchor must be a single-line string");
  rejects(deck({ relations: [relation("a", "has-a", "z")] }), 'relations[0]: unknown entity "z"');
  rejects(deck({ relations: [relation("a", "has-a", "a")] }), "relations[0]: relates an entity to itself");
  rejects(deck({ relations: [relation("a", "owns", "b")] }), 'relations[0]: unknown verb "owns"');
  rejects(deck({ relations: [relation("a", "has-a", "b"), relation("a", "has-a", "b")] }), "relations[1]: duplicate relation");
  assert.deepEqual(plain(T.validate(null)), ["deck: not an object"]);
});

test("cards follow entity order, then verb order, with relations in authored order", () => {
  const list = sampleCards();
  assert.deepEqual(plain(list.map(c => c.id)), ["a", "a.has-a", "a.has-many", "b", "c"]);
  const many = list.find(c => c.id === "a.has-many");
  assert.equal(many.type, "relation");
  assert.deepEqual(plain(many.relations.map(r => r.to)), ["b", "c"]);
});

test("session starts at the start card, else the first card not known", () => {
  const list = sampleCards();
  assert.equal(T.session(list).pos, 0);
  assert.equal(T.session(list, ["a"]).pos, 1);
  assert.equal(T.session(list, [], "a.has-many").pos, 2);
  assert.deepEqual([...T.session(list, ["a", "gone"]).known], ["a"]);
});

test("session navigation stops at both ends and clears the flip", () => {
  const s = T.session(sampleCards());
  assert.equal(s.prev(), false);
  assert.ok(s.flip());
  assert.ok(s.next());
  assert.equal(s.flipped, false);
  while (s.current()) assert.ok(s.next());
  assert.equal(s.pos, s.queue.length);
  assert.equal(s.current(), null);
  assert.equal(s.next(), false);
  assert.equal(s.flip(), false);
  assert.ok(s.prev());
  assert.equal(s.current().id, "c");
});

test("session grading needs a flip; Again queues a card once", () => {
  const s = T.session(sampleCards());
  assert.equal(s.grade(true), false);
  assert.equal(s.pos, 0);
  assert.deepEqual([...s.known], []);
  s.flip();
  assert.ok(s.grade(true));
  assert.deepEqual([...s.known], ["a"]);
  assert.equal(s.pos, 1);
  s.flip();
  assert.ok(s.grade(false));
  assert.equal(s.known.has("a.has-a"), false);
  assert.equal(s.queue.length, 6);
  assert.equal(s.queue.at(-1), 1);
  s.prev();
  s.flip();
  assert.ok(s.grade(false));
  assert.equal(s.queue.length, 6);
});

test("review rebuilds the queue from missed cards; reset forgets progress", () => {
  const list = sampleCards();
  const all = T.session(
    list,
    list.map(c => c.id)
  );
  assert.equal(all.review(), false);
  const s = T.session(list, ["a", "b"]);
  assert.ok(s.review());
  assert.deepEqual(plain(s.queue), plain(s.missed()));
  assert.deepEqual(plain(s.queue), [1, 2, 4]);
  assert.equal(s.pos, 0);
  s.reset();
  assert.equal(s.known.size, 0);
  assert.deepEqual(plain(s.queue), [0, 1, 2, 3, 4]);
});

test("gesture maps swipes left to next and right to previous", () => {
  assert.equal(T.gesture(-60, 5), "next");
  assert.equal(T.gesture(60, 5), "prev");
  assert.equal(T.gesture(5, -5), "tap");
  assert.equal(T.gesture(30, 0), "none");
  assert.equal(T.gesture(-60, 80), "none");
});

test("hash names a deck and an optional card", () => {
  assert.deepEqual(plain(T.parseHash("#workqueue/work.has-many")), { deck: "workqueue", card: "work.has-many" });
  assert.deepEqual(plain(T.parseHash("")), { deck: "", card: "" });
  assert.equal(T.formatHash("a"), "#a");
  assert.equal(T.formatHash("a", "b.c"), "#a/b.c");
});

test("the engine loads without a DOM and registers nothing", () => {
  assert.equal(loadEngine().decks.length, 0);
});
