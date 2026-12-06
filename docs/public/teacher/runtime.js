/// <reference path="./runtime.d.ts" />
// Teacher flashcard runtime: a reusable, content-free engine for flashcard decks that teach one part of a codebase.
// Classic script (no build, works from file://); load it before the deck scripts that call TeacherDeck.deck(def).
// It owns the model (validation, cards), the review session, the page, navigation, URL hash and stored progress.
// Nothing here touches the page until start() runs on DOMContentLoaded, so Node can load it in a vm sandbox.
(() => {
  // ---------- vocabulary ----------
  /** @type {TeacherDeck.Kind[]} */
  const KINDS = ["module", "object", "struct", "enum", "error", "invariant", "constant", "directory", "file", "concept"];
  /** @type {Record<TeacherDeck.Verb, string>} */
  const VERBS = {
    "has-a": "has a",
    "has-many": "has many",
    "is-like": "is like",
    implements: "implements",
    extends: "extends",
    "indexed-by": "is indexed by",
    "part-of": "is part of",
    requires: "requires",
    guarantees: "guarantees",
    "has-type": "has type",
  };
  /** @type {TeacherDeck.Verb[]} */
  const VERB_ORDER = /** @type {TeacherDeck.Verb[]} */ (Object.keys(VERBS));

  // ---------- model ----------
  /** @type {TeacherDeck.Deck[]} */
  const decks = [];
  const deck = def => {
    decks.push(def);
  };

  const ID = /^[a-z0-9]+(?:-[a-z0-9]+)*$/;
  const ID_MESSAGE = "id must be lower-case kebab-case, at most 48 characters";
  const isId = v => typeof v === "string" && v.length <= 48 && ID.test(v);
  const isText = (v, max) => typeof v === "string" && v.trim() !== "" && v.length <= max;
  const isObject = v => v !== null && typeof v === "object" && !Array.isArray(v);
  const textMessage = (field, max) => `${field} must be a non-empty string of at most ${max} characters`;
  const isPath = p => typeof p === "string" && p !== "" && !p.startsWith("/") && !p.endsWith("/") && !p.includes("\\") && !p.split("/").some(s => s === "." || s === "..");
  const isAnchor = a => typeof a === "string" && a !== "" && a.length <= 160 && !/[\r\n]/.test(a);
  const checkEvidence = (item, label, out) => {
    if (!isPath(item.path)) out.push(`${label}: path must be a repository-relative path`);
    if (item.anchor !== undefined && !isAnchor(item.anchor)) out.push(`${label}: anchor must be a single-line string of at most 160 characters`);
  };

  // Messages for every rule a deck breaks; empty when the deck is valid. Source paths are checked by check.mjs.
  const validate = def => {
    if (!isObject(def)) return ["deck: not an object"];
    const at = `${isId(def.id) ? def.id : "deck"}: `;
    const out = [];
    if (!isId(def.id)) out.push(ID_MESSAGE);
    for (const [field, max] of /** @type {[string, number][]} */ ([
      ["title", 80],
      ["subject", 120],
      ["summary", 240],
    ]))
      if (!isText(def[field], max)) out.push(textMessage(field, max));
    if (!Array.isArray(def.entities) || def.entities.length < 1 || def.entities.length > 500) {
      out.push("entities must list 1 to 500 entities");
      return out.map(m => at + m);
    }
    const ids = new Set();
    def.entities.forEach((raw, i) => {
      const e = isObject(raw) ? raw : {};
      const label = `entities[${i}]${typeof e.id === "string" ? ` (${e.id})` : ""}`;
      if (!isId(e.id)) out.push(`${label}: ${ID_MESSAGE}`);
      else if (ids.has(e.id)) out.push(`${label}: duplicate id`);
      else ids.add(e.id);
      if (!KINDS.includes(e.kind)) out.push(`${label}: unknown kind "${e.kind}"`);
      if (!isText(e.name, 80)) out.push(`${label}: ${textMessage("name", 80)}`);
      if (!isText(e.text, 280)) out.push(`${label}: ${textMessage("text", 280)}`);
      checkEvidence(e, label, out);
    });
    if (!Array.isArray(def.relations) || def.relations.length > 2000) {
      out.push("relations must be a list of at most 2000 relations");
      return out.map(m => at + m);
    }
    const seen = new Set();
    def.relations.forEach((raw, i) => {
      const r = isObject(raw) ? raw : {};
      const label = `relations[${i}]`;
      for (const end of [r.from, r.to]) if (!ids.has(end)) out.push(`${label}: unknown entity "${end}"`);
      if (typeof r.from === "string" && r.from === r.to) out.push(`${label}: relates an entity to itself`);
      if (typeof r.verb !== "string" || !Object.prototype.hasOwnProperty.call(VERBS, r.verb)) out.push(`${label}: unknown verb "${r.verb}"`);
      if (!isText(r.text, 240)) out.push(`${label}: ${textMessage("text", 240)}`);
      checkEvidence(r, label, out);
      const key = JSON.stringify([r.from, r.verb, r.to]);
      if (seen.has(key)) out.push(`${label}: duplicate relation`);
      seen.add(key);
    });
    return out.map(m => at + m);
  };

  // One card per entity in curriculum order, each followed by one card per verb (VERBS order) it relates through.
  const cards = def => {
    /** @type {Map<string, TeacherDeck.Relation[]>} */
    const groups = new Map();
    for (const r of def.relations) {
      const key = `${r.from}.${r.verb}`;
      if (groups.has(key)) groups.get(key).push(r);
      else groups.set(key, [r]);
    }
    /** @type {TeacherDeck.Card[]} */
    const out = [];
    for (const e of def.entities) {
      out.push({ id: e.id, type: "entity", entity: e, relations: [] });
      for (const verb of VERB_ORDER) {
        const relations = groups.get(`${e.id}.${verb}`);
        if (relations) out.push({ id: `${e.id}.${verb}`, type: "relation", entity: e, verb, relations });
      }
    }
    return out;
  };

  // ---------- session ----------
  // A review of one deck's cards: a queue of card indexes, a position in it (queue.length is the end screen), the flip
  // state and the set of card ids graded "Got it". Pure: the view stores `known` and renders the state.
  const session = (list, known = [], startId) => {
    const ids = new Set(list.map(c => c.id));
    const all = () => list.map((_, i) => i);
    /** @type {TeacherDeck.Session} */
    const s = {
      cards: list,
      known: new Set([...known].filter(id => ids.has(id))),
      queue: all(),
      pos: 0,
      flipped: false,
      current: () => (s.pos < s.queue.length ? list[s.queue[s.pos]] : null),
      flip: () => {
        if (!s.current()) return false;
        s.flipped = !s.flipped;
        return true;
      },
      next: () => {
        if (s.pos >= s.queue.length) return false;
        s.pos++;
        s.flipped = false;
        return true;
      },
      prev: () => {
        if (s.pos <= 0) return false;
        s.pos--;
        s.flipped = false;
        return true;
      },
      goto: cardId => {
        const at = s.queue.findIndex(n => list[n].id === cardId);
        if (at < 0) return false;
        s.pos = at;
        s.flipped = false;
        return true;
      },
      grade: isKnown => {
        const card = s.current();
        if (!card || !s.flipped) return false;
        if (isKnown) s.known.add(card.id);
        else {
          s.known.delete(card.id);
          const n = s.queue[s.pos];
          if (!s.queue.slice(s.pos + 1).includes(n)) s.queue.push(n);
        }
        s.next();
        return true;
      },
      missed: () => all().filter(i => !s.known.has(list[i].id)),
      review: () => {
        const missed = s.missed();
        if (!missed.length) return false;
        s.queue = missed;
        s.pos = 0;
        s.flipped = false;
        return true;
      },
      restart: () => {
        s.queue = all();
        s.pos = 0;
        s.flipped = false;
      },
      reset: () => {
        s.known.clear();
        s.restart();
      },
    };
    const opening = startId === undefined ? -1 : list.findIndex(c => c.id === startId);
    const unknown = list.findIndex(c => !s.known.has(c.id));
    s.pos = opening >= 0 ? opening : unknown >= 0 ? unknown : 0;
    return s;
  };

  // Classifies a touch or pen drag (cracktro's thresholds): a short move is a tap, a mostly horizontal move of more than
  // 50px navigates. Swiping left (dx < 0) shows the next card, swiping right the previous one.
  /** @returns {"next" | "prev" | "tap" | "none"} */
  const gesture = (dx, dy) => {
    const ax = Math.abs(dx);
    const ay = Math.abs(dy);
    if (ax < 10 && ay < 10) return "tap";
    if (ax > 50 && ax > ay) return dx < 0 ? "next" : "prev";
    return "none";
  };

  // `#<deck>/<card id>`: the deck and, optionally, the card to open.
  const parseHash = hash => {
    let text = String(hash || "").replace(/^#/, "");
    try {
      text = decodeURIComponent(text);
    } catch {
      // keep the raw text of a malformed escape
    }
    const slash = text.indexOf("/");
    return slash < 0 ? { deck: text, card: "" } : { deck: text.slice(0, slash), card: text.slice(slash + 1) };
  };
  const formatHash = (id, card) => (card ? `#${id}/${card}` : `#${id}`);

  // ---------- styles ----------
  const CSS = `
html, body { margin: 0; height: 100%; background: #0d1117; color-scheme: dark; }
.tq {
  --tq-bg: #0d1117; --tq-surface: #151b23; --tq-border: #30363d; --tq-text: #f0f6fc; --tq-body: #c9d1d9; --tq-muted: #9198a1;
  --tq-accent: #4493f8; --tq-accent-2: #79c0ff; --tq-warn: #db6d28; --tq-warn-2: #ffa657;
  --tq-sans: "Mona Sans", ui-sans-serif, system-ui, -apple-system, "Segoe UI", sans-serif;
  --tq-mono: "Monaspace Neon", ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
  min-height: 100dvh; box-sizing: border-box; display: grid; grid-template-rows: auto auto 1fr auto; gap: 12px; overflow-x: hidden;
  padding: max(12px, env(safe-area-inset-top)) max(12px, env(safe-area-inset-right)) max(12px, env(safe-area-inset-bottom)) max(12px, env(safe-area-inset-left));
  font: 400 clamp(16px, 2.4vw, 20px)/1.45 var(--tq-sans); color: var(--tq-body); background: var(--tq-bg);
}
.tq *, .tq *::before, .tq *::after { box-sizing: border-box; }
.tq [hidden] { display: none !important; }
.tq button { font: inherit; color: inherit; cursor: pointer; min-width: 48px; min-height: 48px; border-radius: 12px; }
.tq a { color: var(--tq-accent-2); }
.tq code { font-family: var(--tq-mono); color: var(--tq-accent-2); font-size: .9em; overflow-wrap: anywhere; }
.tq kbd { font-family: var(--tq-mono); font-size: .75em; border: 1px solid currentColor; border-radius: 4px; padding: 0 5px; margin-left: 6px; opacity: .8; }
.tq :focus-visible { outline: 2px solid var(--tq-accent-2); outline-offset: 3px; }
.tq-top { display: flex; flex-wrap: wrap; align-items: baseline; gap: 4px 16px; width: 100%; max-width: 880px; margin: 0 auto; }
.tq-home { display: inline-flex; align-items: center; min-height: 48px; }
.tq-title { flex: 1 1 auto; min-width: 0; margin: 0; font-size: 1.25em; line-height: 1.2; color: var(--tq-text); }
.tq-count { color: var(--tq-muted); font-variant-numeric: tabular-nums; }
.tq-bar { width: 100%; max-width: 880px; height: 6px; margin: 0 auto; border-radius: 3px; background: var(--tq-border); overflow: hidden; }
.tq-bar > i { display: block; height: 100%; width: 0; background: var(--tq-accent); transition: width .3s ease; }
.tq-stage {
  display: grid; grid-template-columns: auto minmax(0, 720px) auto; grid-template-areas: "prev card next";
  justify-content: center; align-items: center; gap: 16px; touch-action: pan-y; min-width: 0;
}
.tq-prev { grid-area: prev; } .tq-next { grid-area: next; }
.tq .tq-nav { justify-self: center; width: 56px; height: 56px; padding: 0; border-radius: 50%; border: 1px solid var(--tq-border); background: var(--tq-surface); font-size: 1.75em; line-height: 1; color: var(--tq-text); }
.tq .tq-nav:disabled { opacity: .35; cursor: default; }
.tq-card { grid-area: card; perspective: 1200px; min-height: min(62dvh, 520px); cursor: pointer; min-width: 0; border-radius: 20px; }
.tq-inner { display: grid; grid-template-columns: minmax(0, 1fr); min-height: inherit; transform-style: preserve-3d; transition: transform .45s ease; }
.tq-card.is-flipped .tq-inner { transform: rotateY(180deg); }
.tq-face {
  grid-area: 1 / 1; backface-visibility: hidden; -webkit-backface-visibility: hidden; background: var(--tq-surface); border: 1px solid var(--tq-border);
  border-radius: 20px; padding: clamp(20px, 4vw, 40px); display: grid; grid-template-columns: minmax(0, 1fr); gap: 14px; align-content: center;
  overflow-y: auto; max-height: 72dvh; min-width: 0;
}
.tq-back { transform: rotateY(180deg); align-content: start; }
.tq-card.is-known .tq-face { border-color: var(--tq-accent); }
.tq-meta { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; }
.tq-kind { justify-self: start; font-family: var(--tq-mono); text-transform: uppercase; font-size: .75em; letter-spacing: .04em; color: var(--tq-muted); border: 1px solid var(--tq-border); border-radius: 999px; padding: 2px 10px; }
.tq-known { font-size: .75em; color: var(--tq-accent-2); border: 1px solid var(--tq-accent); border-radius: 999px; padding: 2px 10px; }
.tq-q { margin: 0; font-size: clamp(1.5em, 4vw, 2.2em); line-height: 1.2; color: var(--tq-text); overflow-wrap: anywhere; }
.tq-ask { margin: 0; color: var(--tq-text); }
.tq-hint { margin: 0; color: var(--tq-muted); font-size: .8em; }
.tq-back h3 { margin: 0; font-size: 1.2em; line-height: 1.3; color: var(--tq-text); overflow-wrap: anywhere; }
.tq-a { margin: 0; }
.tq-src { margin: 0; font-size: .8em; color: var(--tq-muted); white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.tq-answers { margin: 0; padding-left: 1.4em; display: grid; gap: 14px; }
.tq-answers b { color: var(--tq-text); margin-right: 8px; }
.tq-answers p { margin: 4px 0 0; }
.tq-grade { display: grid; grid-template-columns: 1fr 1fr; gap: 12px; width: 100%; max-width: 720px; margin: 0 auto; }
.tq-grade button { min-height: 52px; font-weight: 600; }
.tq-again { background: transparent; border: 2px solid var(--tq-warn); color: var(--tq-warn-2) !important; }
.tq-got { background: var(--tq-accent); border: 2px solid var(--tq-accent); color: var(--tq-bg) !important; }
.tq-list, .tq-done, .tq-error { grid-area: card; display: grid; gap: 14px; align-content: start; min-width: 0; }
.tq-done, .tq-error { background: var(--tq-surface); border: 1px solid var(--tq-border); border-radius: 20px; padding: clamp(20px, 4vw, 40px); }
.tq-done h2, .tq-error h2 { margin: 0; color: var(--tq-text); }
.tq-done p, .tq-error p, .tq-list p { margin: 0; }
.tq-actions { display: flex; flex-wrap: wrap; gap: 12px; }
.tq-actions button { background: var(--tq-bg); border: 1px solid var(--tq-border); padding: 8px 16px; }
.tq-notice { color: var(--tq-warn-2); }
.tq-decks { list-style: none; margin: 0; padding: 0; display: grid; gap: 12px; }
.tq-deck { display: grid; gap: 4px; padding: 16px 20px; border: 1px solid var(--tq-border); border-radius: 16px; background: var(--tq-surface); color: var(--tq-body) !important; text-decoration: none; }
.tq-deck strong { color: var(--tq-text); font-size: 1.1em; }
.tq-deck span { color: var(--tq-muted); font-size: .85em; }
@media (max-width: 700px) {
  .tq-stage { grid-template-columns: 1fr 1fr; grid-template-areas: "card card" "prev next"; }
}
@media (prefers-reduced-motion: reduce) {
  .tq-inner { transition: none; }
  .tq-bar > i { transition: none; }
}
`;

  // ---------- view ----------
  const h = (tag, attrs = {}, ...kids) => {
    const el = document.createElement(tag);
    for (const [k, v] of Object.entries(attrs)) {
      if (v == null || v === false) continue;
      if (k in el && k !== "class") el[k] = v;
      else el.setAttribute(k, v);
    }
    el.append(...kids.flat().filter(k => k != null));
    return el;
  };
  // Text with `backtick` spans as <code>: odd segments are code.
  const rich = text =>
    String(text)
      .split("`")
      .map((part, i) => (i % 2 ? h("code", {}, part) : document.createTextNode(part)));

  // Known card ids per deck, in localStorage under a key holding the deck id; memory when storage is unavailable.
  const storeKey = id => `teacher:${id}:known`;
  /** @type {Map<string, string[]>} */
  const memory = new Map();
  const loadKnown = id => {
    try {
      const raw = localStorage.getItem(storeKey(id));
      const list = raw ? JSON.parse(raw) : null;
      if (Array.isArray(list)) return list.filter(x => typeof x === "string");
    } catch {
      // private mode, file:// or a malformed value: fall back to memory
    }
    return memory.get(id) || [];
  };
  const saveKnown = (id, set) => {
    const list = [...set];
    memory.set(id, list);
    try {
      localStorage.setItem(storeKey(id), JSON.stringify(list));
    } catch {
      // memory keeps progress for this page load
    }
  };

  /** @type {Record<string, HTMLElement>} */
  const ui = {};
  /** @type {{ def: TeacherDeck.Deck, s: TeacherDeck.Session, byId: Map<string, TeacherDeck.Entity> } | null} */
  let active = null;
  /** @type {{ title: string, messages: string[] } | null} */
  let problems = null;
  let notice = "";
  let written = "";
  let swipedAt = 0;
  /** @type {{ x: number, y: number } | null} */
  let touchStart = null;

  const view = () => (problems ? "error" : !active ? "home" : active.s.current() ? "deck" : "done");

  const build = () => {
    ui.home = h("a", { class: "tq-home", href: "#" }, "Decks");
    ui.title = h("h1", { class: "tq-title" });
    ui.count = h("span", { class: "tq-count", "aria-live": "polite" });
    ui.fill = h("i");
    ui.bar = h("div", { class: "tq-bar", role: "progressbar", "aria-label": "Known cards", "aria-valuemin": "0" }, ui.fill);
    ui.prev = h("button", { class: "tq-nav tq-prev", type: "button", "aria-label": "Previous card" }, "‹");
    ui.next = h("button", { class: "tq-nav tq-next", type: "button", "aria-label": "Next card" }, "›");
    ui.slot = h("div");
    ui.stage = h("main", { class: "tq-stage" }, ui.prev, ui.slot, ui.next);
    ui.again = h("button", { class: "tq-again", type: "button" }, "Again ", h("kbd", {}, "1"));
    ui.got = h("button", { class: "tq-got", type: "button" }, "Got it ", h("kbd", {}, "2"));
    ui.grade = h("footer", { class: "tq-grade", hidden: true }, ui.again, ui.got);
    ui.root = h("div", { class: "tq" }, h("header", { class: "tq-top" }, ui.home, ui.title, ui.count), ui.bar, ui.stage, ui.grade);
  };

  const kind = k => h("span", { class: "tq-kind" }, k);
  const source = ev => h("p", { class: "tq-src", title: ev.anchor ? `${ev.path} · ${ev.anchor}` : ev.path }, ev.path, ev.anchor ? [" · ", h("code", {}, ev.anchor)] : null);
  const hint = () => h("p", { class: "tq-hint" }, "Tap, click or press Space to flip");

  const faces = (card, isKnown) => {
    const e = card.entity;
    const meta = k => h("div", { class: "tq-meta" }, kind(k), isKnown ? h("span", { class: "tq-known" }, "✓ Known") : null);
    if (card.type === "entity")
      return [
        [meta(e.kind), h("h2", { class: "tq-q" }, e.name), h("p", { class: "tq-ask" }, "What is it?"), hint()],
        [meta(e.kind), h("h3", {}, e.name), h("p", { class: "tq-a" }, rich(e.text)), source(e)],
      ];
    const n = card.relations.length;
    const reads = `${e.name} ${VERBS[card.verb]}`;
    return [
      [meta(e.kind), h("h2", { class: "tq-q" }, `${reads} …?`), h("p", { class: "tq-ask" }, n === 1 ? "1 answer" : `${n} answers`), hint()],
      [
        meta(e.kind),
        h("h3", {}, reads),
        h(
          "ol",
          { class: "tq-answers" },
          card.relations.map(r => {
            const to = active.byId.get(r.to);
            return h("li", {}, h("b", {}, to.name), kind(to.kind), h("p", {}, rich(r.text)), source({ path: r.path }));
          })
        ),
      ],
    ];
  };

  // Applies the flip state to the card on screen without rebuilding it, so the turn animates.
  const showFlip = () => {
    const card = ui.stage.querySelector(".tq-card");
    if (!active || !card) return;
    const flipped = active.s.flipped;
    card.classList.toggle("is-flipped", flipped);
    card.setAttribute("aria-pressed", String(flipped));
    for (const face of card.querySelectorAll(".tq-face")) {
      const hide = face.classList.contains("tq-front") === flipped;
      /** @type {HTMLElement} */ (face).inert = hide;
      face.setAttribute("aria-hidden", String(hide));
    }
    card.setAttribute("aria-describedby", flipped ? "tq-back" : "tq-front");
    ui.grade.hidden = !flipped;
  };

  const homeView = () => {
    const items = decks.map((d, i) => {
      const messages = validate(d);
      const id = isObject(d) && typeof d.id === "string" ? d.id : "";
      if (messages.length) {
        const title = (isObject(d) && typeof d.title === "string" && d.title) || id || `Deck ${i + 1}`;
        const n = messages.length;
        return h("li", {}, h("a", { class: "tq-deck", href: formatHash(id) }, h("strong", {}, title), h("span", {}, `Invalid deck: ${n} ${n === 1 ? "problem" : "problems"}`)));
      }
      const list = cards(d);
      const ids = new Set(list.map(c => c.id));
      const known = new Set(loadKnown(d.id).filter(x => ids.has(x))).size;
      return h("li", {}, h("a", { class: "tq-deck", href: formatHash(d.id) }, h("strong", {}, d.title), h("p", {}, d.summary), h("span", {}, `${list.length} cards · ${known} known`)));
    });
    return h("div", { class: "tq-list" }, notice ? h("p", { class: "tq-notice", role: "status" }, notice) : null, items.length ? h("ul", { class: "tq-decks" }, items) : h("p", {}, "No decks yet. Run scaffold.mjs with --deck."));
  };

  // The stage keeps its ‹ and › buttons; the middle slot holds the card, the end panel, the deck list or the problems.
  const setSlot = node => {
    ui.slot.replaceWith(node);
    ui.slot = node;
  };

  const render = () => {
    const was = document.activeElement;
    const v = view();
    ui.root.dataset.view = v;
    ui.home.hidden = v === "home" || decks.length <= 1;
    ui.bar.hidden = v === "home" || v === "error";
    ui.prev.hidden = ui.next.hidden = v === "home" || v === "error";
    ui.grade.hidden = true;
    ui.count.textContent = "";
    /** @type {HTMLElement | null} */
    let focus = null;
    if (v === "home") {
      ui.title.textContent = document.title;
      setSlot(homeView());
    } else if (v === "error") {
      ui.title.textContent = problems.title;
      setSlot(
        h(
          "section",
          { class: "tq-error" },
          h("h2", {}, "This deck has problems"),
          h(
            "ul",
            {},
            problems.messages.map(m => h("li", {}, m))
          ),
          h("p", {}, "Run check.mjs and fix the deck file.")
        )
      );
    } else {
      const { def, s } = active;
      const total = s.cards.length;
      const known = s.known.size;
      ui.title.textContent = def.title;
      ui.bar.setAttribute("aria-valuemax", String(total));
      ui.bar.setAttribute("aria-valuenow", String(known));
      ui.fill.style.width = `${total ? (known / total) * 100 : 0}%`;
      ui.prev.toggleAttribute("disabled", s.pos === 0);
      const card = s.current();
      ui.next.toggleAttribute("disabled", !card);
      if (card) {
        ui.count.textContent = `${s.pos + 1} / ${s.queue.length} · ${known} of ${total} known`;
        const isKnown = s.known.has(card.id);
        const [front, back] = faces(card, isKnown);
        focus = h(
          "div",
          { class: `tq-card${isKnown ? " is-known" : ""}`, role: "button", tabindex: "0", "aria-pressed": "false", "aria-label": "Flashcard. Press to flip." },
          h("div", { class: "tq-inner" }, h("div", { class: "tq-face tq-front", id: "tq-front" }, front), h("div", { class: "tq-face tq-back", id: "tq-back" }, back))
        );
        setSlot(focus);
        showFlip();
      } else {
        ui.count.textContent = `Done · ${known} of ${total} known`;
        const missed = s.missed().length;
        focus = h(
          "section",
          { class: "tq-done", tabindex: "-1" },
          h("h2", {}, "Deck complete"),
          h("p", {}, `${known} of ${total} cards known.`),
          h(
            "div",
            { class: "tq-actions" },
            missed ? h("button", { type: "button", "data-action": "review" }, `Review missed (${missed})`) : null,
            h("button", { type: "button", "data-action": "restart" }, "Start over"),
            h("button", { type: "button", "data-action": "reset" }, "Reset progress")
          )
        );
        setSlot(focus);
      }
    }
    // Focus follows the card when the focused element was the card (or the end panel), or is gone: replaced, hidden or disabled.
    const lost = was && was !== document.body && (!was.isConnected || document.activeElement !== was || was.classList.contains("tq-card") || was.classList.contains("tq-done"));
    if (focus && lost) focus.focus({ preventScroll: true });
  };

  // Renders the session and mirrors its card into the URL; `save` stores the known set first.
  const update = (save = false) => {
    if (save) saveKnown(active.def.id, active.s.known);
    render();
    const card = active.s.current();
    written = formatHash(active.def.id, card ? card.id : "");
    if (location.hash !== written) history.replaceState(null, "", written);
  };

  const open = (def, card) => {
    const messages = validate(def);
    if (messages.length) {
      problems = { title: (isObject(def) && ((typeof def.title === "string" && def.title) || def.id)) || "Deck", messages };
      return render();
    }
    const list = cards(def);
    active = { def, s: session(list, loadKnown(def.id), card || undefined), byId: new Map(def.entities.map(e => [e.id, e])) };
    update();
  };

  const route = () => {
    const { deck: id, card } = parseHash(location.hash);
    active = problems = null;
    notice = "";
    if (!id) return decks.length === 1 ? open(decks[0], "") : render();
    const def = decks.find(d => isObject(d) && d.id === id);
    if (!def) {
      notice = `No deck named "${id}".`;
      return render();
    }
    open(def, card);
  };

  // ---------- input ----------
  const flip = () => {
    if (active.s.flip()) showFlip();
  };
  const grade = isKnown => {
    if (active.s.grade(isKnown)) update(true);
  };
  const move = step => {
    if (step()) update();
  };

  const onClick = e => {
    const target = /** @type {Element} */ (e.target);
    const v = view();
    if (!target.closest || (v !== "deck" && v !== "done")) return;
    if (Date.now() - swipedAt < 400) return;
    const s = active.s;
    if (target.closest(".tq-prev")) move(s.prev);
    else if (target.closest(".tq-next")) move(s.next);
    else if (target.closest(".tq-again")) grade(false);
    else if (target.closest(".tq-got")) grade(true);
    else if (target.closest(".tq-card")) flip();
    else {
      const action = target.closest("[data-action]")?.getAttribute("data-action");
      if (action === "review") move(s.review);
      else if (action === "restart") {
        s.restart();
        update();
      } else if (action === "reset" && confirm("Reset progress for this deck?")) {
        s.reset();
        update(true);
      }
    }
  };

  const onKey = e => {
    const v = view();
    if ((v !== "deck" && v !== "done") || e.ctrlKey || e.metaKey || e.altKey) return;
    const s = active.s;
    switch (e.key) {
      case "ArrowRight":
        e.preventDefault();
        return move(s.next);
      case "ArrowLeft":
        e.preventDefault();
        return move(s.prev);
      case "Home":
        e.preventDefault();
        return move(() => s.queue.length > 0 && s.goto(s.cards[s.queue[0]].id));
      case " ":
      case "Enter": {
        const target = /** @type {Element} */ (e.target);
        if (target.closest && target.closest("button, a")) return;
        e.preventDefault();
        return flip();
      }
      case "1":
        return grade(false);
      case "2":
        return grade(true);
    }
  };

  // Touch and pen swipes on the stage; mouse drags are left alone so text can be selected.
  const onPointerDown = e => {
    if (!e.isPrimary || (e.pointerType !== "touch" && e.pointerType !== "pen")) return;
    touchStart = { x: e.clientX, y: e.clientY };
  };
  const onPointerUp = e => {
    if (!touchStart || !e.isPrimary) return;
    const g = gesture(e.clientX - touchStart.x, e.clientY - touchStart.y);
    touchStart = null;
    const v = view();
    if ((v !== "deck" && v !== "done") || (g !== "next" && g !== "prev")) return;
    const s = active.s;
    if (g === "next" ? s.next() : s.prev()) {
      swipedAt = Date.now();
      update();
    }
  };

  // ---------- start ----------
  const start = () => {
    document.head.append(h("style", {}, CSS));
    build();
    document.body.append(ui.root);
    ui.root.addEventListener("click", onClick);
    ui.stage.addEventListener("pointerdown", onPointerDown);
    ui.stage.addEventListener("pointerup", onPointerUp);
    ui.stage.addEventListener("pointercancel", () => (touchStart = null));
    window.addEventListener("keydown", onKey);
    window.addEventListener("hashchange", () => {
      if (location.hash !== written) route();
    });
    route();
  };

  window.TeacherDeck = { KINDS, VERBS, decks, deck, validate, cards, session, gesture, parseHash, formatHash };
  if (typeof document !== "undefined") document.addEventListener("DOMContentLoaded", start);
})();
