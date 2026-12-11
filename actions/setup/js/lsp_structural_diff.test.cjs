const { execFileSync } = require("node:child_process");
const { diffStructuralSnapshots } = require("./lsp_structural_diff.cjs");
const { MAX_FILE_BYTES, MAX_FILES, MAX_EDITS_PER_FILE, MAX_PUBLISHED_EDITS } = require("./structural_diff_limits.cjs");

const position = (line, character) => ({ line, character });
const range = (line, start, end) => ({ start: position(line, start), end: position(line, end) });
const symbol = (name, line, end, kind = 12) => ({ name, kind, range: range(line, 0, end) });
const unsupported = { semanticTokens: "unsupported", selectionRanges: "unsupported", references: "unsupported" };

function freeze(input) {
  if (input && typeof input === "object") {
    for (const value of Object.values(input)) freeze(value);
    Object.freeze(input);
  }
  return input;
}

it("pins the v1 structural diff and fingerprint as a public JSON golden vector", () => {
  const snapshot = text => ({ text, symbols: [symbol("sensitive", 0, text.length)], coverage: unsupported });
  const input = [{ path: "private/example.go", languageId: "go", before: snapshot("func sensitive() { return 42 }"), after: snapshot("func sensitive() { return 99 }") }];
  const result = diffStructuralSnapshots(freeze(input));
  expect(result).toEqual({
    version: 1,
    observations: [
      {
        pathId: "p1:f80f137dffd1db100179091e5aba0a69cc83a5f71fdacb557b6c1d89581cd45a",
        change: "modified",
        mode: "structural",
        fingerprint: "s1:20e3f3c0bf2129832c9183a42fe9b45c9a47e5ba7987ae63f12ced7bf176c635",
        edits: [
          {
            operation: "modified",
            fingerprint: "s1:20b8b4b3898af558dda1b3d753465844a5c24a50d2c2feb662a1f032c378b4bb",
            evidence: ["symbols"],
          },
        ],
        omittedEdits: 0,
      },
    ],
    groups: [],
    summary: {
      inputFiles: 1,
      structuralFiles: 1,
      mixedFiles: 0,
      textualFiles: 0,
      unavailableFiles: 0,
      unchangedFiles: 0,
      skippedFiles: 0,
      groups: 0,
      omittedGroups: 0,
    },
    coverage: {
      symbols: { available: 2, partial: 0, unsupported: 0, missing: 0 },
      semanticTokens: { available: 0, partial: 0, unsupported: 2, missing: 0 },
      selectionRanges: { available: 0, partial: 0, unsupported: 2, missing: 0 },
      references: { available: 0, partial: 0, unsupported: 2, missing: 0 },
    },
  });
  expect(JSON.stringify(result)).not.toMatch(/private|example\.go|sensitive|return/);
});

function migration({ repo = "first", filename = "src/a.go", line = 0, owner = "main", old = "42", replacement = "99", kind = 12, languageId = "go" } = {}) {
  const path = `${repo}/${filename}`;
  const snapshot = value => {
    const body = `func ${owner}() { return ${value} }`;
    return { text: `${"\n".repeat(line)}${body}`, symbols: [symbol(owner, line, body.length, kind)], uri: `file:///${path}` };
  };
  return { path, languageId, before: snapshot(old), after: snapshot(replacement) };
}

it("correlates exact structural edits across repositories and runs without changing legacy fingerprints", () => {
  const first = migration();
  const second = migration({ repo: "second", filename: "lib/b.go", line: 5, owner: "other" });
  const key = Buffer.alloc(32, 1);
  const baseline = diffStructuralSnapshots([first], key);
  const optedIn = diffStructuralSnapshots([first], key, true);
  const otherRun = diffStructuralSnapshots([second], Buffer.alloc(32, 2), true);
  const [
    {
      pathId,
      fingerprint,
      edits: [edit],
    },
  ] = otherRun.observations;
  const [
    {
      edits: [firstEdit],
    },
  ] = optedIn.observations;
  const { crossRunFingerprint, ...legacyEdit } = firstEdit;
  expect(crossRunFingerprint).toEqual({ version: 1, sha256: expect.stringMatching(/^[a-f0-9]{64}$/) });
  expect(edit.crossRunFingerprint).toEqual(crossRunFingerprint);
  expect(pathId).not.toBe(optedIn.observations[0].pathId);
  expect(fingerprint).not.toBe(optedIn.observations[0].fingerprint);
  expect(edit.fingerprint).not.toBe(legacyEdit.fingerprint);
  optedIn.observations[0].edits[0] = legacyEdit;
  expect(optedIn).toEqual(baseline);
});

it("distinguishes language, direction, changed text and symbol shape, and excludes textual fallback", () => {
  const fingerprint = change => diffStructuralSnapshots([change], undefined, true).observations[0].edits[0].crossRunFingerprint?.sha256;
  const original = fingerprint(migration());
  for (const change of [migration({ replacement: "98" }), migration({ old: "99", replacement: "42" }), migration({ kind: 14 }), migration({ languageId: "typescript" })]) {
    expect(fingerprint(change)).toEqual(expect.any(String));
    expect(fingerprint(change)).not.toBe(original);
  }
  const { before, after, ...change } = migration();
  expect(fingerprint({ ...change, before: { text: before.text }, after: { text: after.text } })).toBeUndefined();
});

it("reproduces the version 1 digest in fresh Node processes", () => {
  const script = `
    const { randomBytes } = require("node:crypto");
    const { diffStructuralSnapshots } = require(process.argv[1]);
    const edit = diffStructuralSnapshots([JSON.parse(process.argv[2])], randomBytes(32), true).observations[0].edits[0];
    process.stdout.write(JSON.stringify(edit.crossRunFingerprint));
  `;
  const run = change => JSON.parse(execFileSync(process.execPath, ["-e", script, require.resolve("./lsp_structural_diff.cjs"), JSON.stringify(change)], { encoding: "utf8" }));
  const first = run(migration());
  expect(first).toEqual(run(migration({ repo: "new", filename: "pkg/new.go", line: 3 })));
  expect(first).toEqual({ version: 1, sha256: "ac7ced7273ab00945263eb32ac46707bb25f8756ccc8348ea68378b1685892b9" });
});

it("groups the same concrete structural edit across languages and not unrelated or textual edits", () => {
  const snapshot = (lines, kinds = [12, 12], order = [0, 1]) => ({
    text: lines.join("\n"),
    symbols: order.map(i => symbol(`private_name_${i}`, i + 1, lines[i + 1].length, kinds[i])),
  });
  const change = (path, languageId, prefix, old, replacement, suffix, kinds) => ({
    path,
    languageId,
    before: snapshot(["header", `${prefix}${old}`, `${suffix}1`], kinds),
    after: snapshot(["header", `${prefix}${replacement}`, `${suffix}2`], kinds, [1, 0]),
  });
  const changes = [
    change("a.go", "go", "var local string = ", '"stable"', '"guarded"', "// count "),
    change("b.ts", "typescript", "const other = ", '"stable"', '"guarded"', "// length "),
    change("different.ts", "typescript", "const other = ", '"stable"', '"changed"', "// length "),
    change("different-kind.ts", "typescript", "const other = ", '"stable"', '"guarded"', "// length ", [14, 12]),
    { path: "text.txt", languageId: "text", before: { text: '"stable"' }, after: { text: '"guarded"' } },
  ];
  const result = diffStructuralSnapshots(changes);
  const pair = result.observations.filter(observation => changes.slice(0, 2).some(change => diffStructuralSnapshots([change]).observations[0].pathId === observation.pathId));
  expect(pair[0].edits[0].fingerprint).toBe(pair[1].edits[0].fingerprint);
  const target = result.groups.find(group => group.fingerprint === pair[0].edits[0].fingerprint);
  expect(target).toEqual({ fingerprint: pair[0].edits[0].fingerprint, operation: "modified", occurrences: 2, pathIds: pair.map(observation => observation.pathId) });
});

it("finds structural evidence from UTF-16 deltas, selection parents, and local references", () => {
  const doc = text => ({
    text: `🚀 ${text}\r\nneutral footer`,
    uri: "file:///private/rocket",
    semanticTokens: { legend: { tokenTypes: ["variable"], tokenModifiers: [] }, data: [0, 3, 4, 0, 0] },
    selectionRanges: [{ range: range(0, 0, 0), parent: { range: range(0, 0, 7) } }],
    references: [{ uri: "file:///private/rocket", range: range(0, 3, 7) }, { uri: "file:///private/invalid-other-file" }],
    coverage: { symbols: "unsupported", references: "partial" },
  });
  const result = diffStructuralSnapshots([{ path: "rocket", before: doc("hide"), after: doc("show") }]);
  expect(result.observations[0]).toMatchObject({ mode: "structural", edits: [{ operation: "modified", evidence: ["semanticTokens", "selectionRanges", "references"] }] });
  expect(result.coverage).toMatchObject({
    symbols: { unsupported: 2 },
    semanticTokens: { available: 2 },
    selectionRanges: { available: 2 },
    references: { partial: 2 },
  });
  expect(JSON.stringify(result)).not.toMatch(/rocket|hide|show|variable|file:\/\//);
});

it("recognizes the smart-selection parent ending at the final newline without accepting arbitrary out-of-bounds ranges", () => {
  const snapshot = end => ({ text: "const value = 1;\n", selectionRanges: [{ range: range(0, 6, 11), parent: { range: range(0, 0, end) } }] });
  const change = { path: "example", before: snapshot(17), after: { ...snapshot(18), text: "const value = 2;\n" } };
  const { coverage } = diffStructuralSnapshots([{ ...change, languageId: "typescript" }]);
  expect(coverage.selectionRanges).toEqual({ available: 1, partial: 1, unsupported: 0, missing: 0 });
  expect(diffStructuralSnapshots([{ ...change, languageId: "go" }]).coverage.selectionRanges.partial).toBe(2);
});

it("keeps a new leading declaration separate from an adjacent modified declaration", () => {
  const before = { text: "retained 1", symbols: [symbol("retained", 0, 10)] };
  const after = { text: "inserted\nretained 2", symbols: [symbol("inserted", 0, 8), symbol("retained", 1, 10)] };
  const { observations } = diffStructuralSnapshots([{ path: "leading", before, after }]);
  expect(observations[0]).toMatchObject({
    mode: "structural",
    edits: [
      { operation: "added", evidence: ["symbols"] },
      { operation: "modified", evidence: ["symbols"] },
    ],
  });
});

it("distinguishes mixed evidence, textual fallback, absent sides, and unavailable snapshots", () => {
  const mixed = (header, body) => ({
    text: `${header}\nunchanged\n${body}`,
    symbols: [{ name: "private", kind: 12, location: { range: range(2, 0, body.length) } }],
  });
  const result = diffStructuralSnapshots([
    { path: "mixed", before: mixed("# before", "left"), after: mixed("# after", "right") },
    { path: "new", before: null, after: { text: "", symbols: [], coverage: { symbols: "unsupported", references: "error" } } },
    { path: "gone", before: { text: "removed" }, after: null },
    { path: "unavailable", before: { text: "before" }, after: { text: null } },
    { path: "unchanged", before: { text: "same" }, after: { text: "same", symbols: [] } },
  ]);
  expect(result.observations).toEqual(
    expect.arrayContaining([
      expect.objectContaining({ change: "modified", mode: "mixed", edits: [expect.objectContaining({ evidence: [] }), expect.objectContaining({ evidence: ["symbols"] })] }),
      expect.objectContaining({ change: "added", mode: "textual", edits: [] }),
      expect.objectContaining({ change: "deleted", mode: "textual", edits: [expect.objectContaining({ operation: "deleted", evidence: [] })] }),
      expect.objectContaining({ change: "modified", mode: "unavailable", fingerprint: null, edits: [] }),
    ])
  );
  expect(result.summary).toMatchObject({ inputFiles: 5, mixedFiles: 1, unavailableFiles: 1, textualFiles: 2, unchangedFiles: 1 });
  expect(result.coverage.symbols).toEqual({ available: 3, partial: 0, unsupported: 1, missing: 4 });
  expect(result.coverage.references.missing).toBe(8);
});

it("replays byte-for-byte through JSON and arbitrary input or evidence order without mutating snapshots", () => {
  const snapshot = text => ({
    text: `first${text}\nsecond${text}\nthird${text}`,
    symbols: [symbol("first", 0, 6), symbol("second", 1, 7), symbol("third", 2, 6)],
    references: [{ range: range(2, 5, 6) }, { range: range(0, 5, 6) }],
    selectionRanges: [{ range: range(1, 0, 7) }],
  });
  const changes = ["/source/a", "/source/b"].map(path => ({ path, before: snapshot("1"), after: snapshot("2") }));
  const data = JSON.stringify(changes);
  const baseline = JSON.stringify(diffStructuralSnapshots(freeze(changes)));
  const replay = JSON.parse(data).reverse();
  for (const { before, after } of replay) {
    for (const side of [before, after]) {
      side.symbols.reverse();
      side.references.reverse();
    }
  }
  const replayed = diffStructuralSnapshots(freeze(replay));
  expect(JSON.stringify(replayed)).toBe(baseline);
  expect(JSON.stringify(changes)).toBe(data);
  expect(replayed.groups).toEqual([expect.objectContaining({ occurrences: 6, pathIds: replayed.observations.map(observation => observation.pathId) })]);
});

it("bounds oversized evidence, source, batches, and published edits without swallowing changes", () => {
  const oversizedEvidence = Array.from({ length: 4097 }, () => symbol("same", 0, 1));
  const path = "bounded";
  const bounded = diffStructuralSnapshots([{ path, before: { text: "1", symbols: oversizedEvidence }, after: { text: "2", symbols: [{ kind: 12 }] } }]);
  expect(bounded.coverage.symbols).toEqual({ available: 0, partial: 2, unsupported: 0, missing: 0 });
  expect(bounded.observations[0].mode).toBe("textual");
  expect(diffStructuralSnapshots([{ path, before: null, after: { text: "x".repeat(262145) } }]).summary).toMatchObject({ unavailableFiles: 1 });
  expect(diffStructuralSnapshots([{ path, before: null, after: { text: "é".repeat(MAX_FILE_BYTES / 2) } }]).summary.textualFiles).toBe(1);
  expect(diffStructuralSnapshots([{ path, before: null, after: { text: "é".repeat(MAX_FILE_BYTES / 2 + 1) } }]).summary.unavailableFiles).toBe(1);
  expect(diffStructuralSnapshots(Array(65).fill({ path, before: null, after: { text: "x" } })).summary).toMatchObject({ skippedFiles: 65 });

  const source = tail => ({
    text: Array.from({ length: 17 }, (_, i) => `line ${i}${i === 16 ? tail : ""}`).join("\n"),
    symbols: Array.from({ length: 17 }, (_, i) => symbol(`line_${i}`, i, `line ${i}${i === 16 ? tail : ""}`.length)),
  });
  const truncated = tail => diffStructuralSnapshots([{ path, before: null, after: source(tail) }]).observations[0];
  expect(truncated("first")).toMatchObject({ omittedEdits: 1, mode: "structural" });
  expect(truncated("first").edits).toHaveLength(16);
  expect(truncated("first").edits).toEqual(truncated("second").edits);
  expect(truncated("first").fingerprint).not.toBe(truncated("second").fingerprint);
});

it("keeps every file observation but caps the run-wide edit detail and groups only retained edits", () => {
  const lines = Array.from({ length: MAX_EDITS_PER_FILE }, (_, i) => `line ${i}`);
  const after = { text: lines.join("\n"), symbols: lines.map((line, i) => symbol(line, i, line.length)) };
  const changes = Array.from({ length: MAX_FILES }, (_, i) => ({ path: `file-${i}`, before: null, after }));
  const report = diffStructuralSnapshots(changes);
  expect(diffStructuralSnapshots([...changes].reverse())).toEqual(report);
  expect(report.observations).toHaveLength(MAX_FILES);
  expect(report.observations.reduce((sum, file) => sum + file.edits.length, 0)).toBe(MAX_PUBLISHED_EDITS);
  expect(report.observations.reduce((sum, file) => sum + file.omittedEdits, 0)).toBe(MAX_FILES * MAX_EDITS_PER_FILE - MAX_PUBLISHED_EDITS);
  expect(report.groups).toHaveLength(MAX_EDITS_PER_FILE);
  expect(report.groups.every(group => group.occurrences === MAX_PUBLISHED_EDITS / MAX_EDITS_PER_FILE)).toBe(true);
  expect(new Set(report.observations.map(file => file.fingerprint)).size).toBe(1);
});

it("preserves in-run grouping without linking published identifiers across analysis keys", () => {
  const after = { text: "new", symbols: [symbol("name", 0, 3)] };
  const changes = ["a", "b"].map(path => ({ path, before: null, after }));
  const key = Buffer.alloc(32, 1);
  const first = diffStructuralSnapshots(changes, key);
  const second = diffStructuralSnapshots(changes, Buffer.alloc(32, 2));
  expect(diffStructuralSnapshots([...changes].reverse(), key)).toEqual(first);
  expect(first.groups).toHaveLength(1);
  expect(second.groups).toHaveLength(1);
  expect(second.groups[0].fingerprint).not.toBe(first.groups[0].fingerprint);
  expect(second.observations.every(file => first.observations.every(other => other.pathId !== file.pathId && other.fingerprint !== file.fingerprint))).toBe(true);
});
