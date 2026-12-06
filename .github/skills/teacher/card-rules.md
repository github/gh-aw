# Card rules

Rules for the text on cards: entity `name` and `text`, relation `text`. Field limits are in `deck-format.md`.

## Writing

- One fact per card. An entity's `text` says what the thing is in one to three sentences, at most 280 characters. A relation's `text` says why the relation holds, at most 240 characters.
- Put exact identifiers in backticks: types, fields, functions, files, error codes, values (`` `work_id` ``, `` `request_reused` ``).
- Define a term before a card uses it: order entities so a name is introduced before relation text depends on it.
- Give numbers with their meaning: "`8`: how many times publication tries", not "`8`".
- Plain words, short sentences, present tense. No praise, no filler, no "simply", "powerful" or "seamless".
- Say only what the cited source says. When the source is silent, leave the fact out rather than guess.
- An `is-like` relation names the analogy and where it stops ("Both say what a job may do. The three runtime roles choose an agent's tools; the seven actor roles authorize ledger operations.").
- Everything is public: no secrets, tokens, private repository names, people's names or handles.

## Review checklist

Run `node <skill-dir>/check.mjs <id>` first; it catches schema errors, missing paths and anchors that are not found. Then check by hand:

- [ ] Each anchor's line states the fact on the card, not just a word that happens to match.
- [ ] Each `text` matches its source: values, names, limits and conditions.
- [ ] Each kind fits the entity (`deck-format.md`, Kinds) and each verb reads correctly as "`from` verb `to`".
- [ ] No two entities name the same thing; no relation repeats another in the other direction without teaching something new.
- [ ] Every `is-like` states where the analogy stops.
- [ ] Every term a card uses is introduced by an earlier card or is common knowledge for a programmer.
- [ ] Nothing private or personal.
