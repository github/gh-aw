/** Public API of the classic-script teacher flashcard runtime. */
declare namespace TeacherDeck {
  type Kind = "module" | "object" | "struct" | "enum" | "error" | "invariant" | "constant" | "directory" | "file" | "concept";
  type Verb = "has-a" | "has-many" | "is-like" | "implements" | "extends" | "indexed-by" | "part-of" | "requires" | "guarantees" | "has-type";

  /** Where a fact was read: a repository-relative file or directory and, for a file, an exact single-line substring of it. */
  interface Evidence {
    path: string;
    anchor?: string;
  }
  /** A noun of the codebase. `text` is the back of its card; backticks mark code. */
  interface Entity extends Evidence {
    id: string;
    kind: Kind;
    name: string;
    text: string;
  }
  /** A verb linking two entities of the same deck. `text` says why it holds. */
  interface Relation extends Evidence {
    from: string;
    verb: Verb;
    to: string;
    text: string;
  }
  interface Deck {
    id: string;
    title: string;
    /** The skill argument this deck teaches, for example `pkg/workqueue`. */
    subject: string;
    summary: string;
    /** In curriculum order: cards follow this order. */
    entities: Entity[];
    relations: Relation[];
  }
  /** `entity` cards have id `<entity id>`; `relation` cards have id `<entity id>.<verb>` and at least one relation. */
  interface Card {
    id: string;
    type: "entity" | "relation";
    entity: Entity;
    verb?: Verb;
    relations: Relation[];
  }
  interface Session {
    readonly cards: Card[];
    readonly known: Set<string>;
    /** Card indexes in review order; `pos === queue.length` is the end screen. */
    queue: number[];
    pos: number;
    flipped: boolean;
    current(): Card | null;
    flip(): boolean;
    next(): boolean;
    prev(): boolean;
    goto(cardId: string): boolean;
    grade(known: boolean): boolean;
    missed(): number[];
    review(): boolean;
    restart(): void;
    reset(): void;
  }
  interface API {
    readonly KINDS: readonly Kind[];
    readonly VERBS: Readonly<Record<Verb, string>>;
    readonly decks: Deck[];
    deck(def: Deck): void;
    validate(def: unknown): string[];
    cards(def: Deck): Card[];
    session(list: Card[], known?: Iterable<string>, startId?: string): Session;
    gesture(dx: number, dy: number): "next" | "prev" | "tap" | "none";
    parseHash(hash: string): { deck: string; card: string };
    formatHash(deck: string, card?: string): string;
  }
}

declare const TeacherDeck: TeacherDeck.API;

interface Window {
  TeacherDeck: TeacherDeck.API;
}
