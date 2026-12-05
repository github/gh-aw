// Builds the Show evidence excerpts from pinned sources in data/evidence/ and writes EVIDENCE into cracktro/deck.js
// between @evidence-begin / @evidence-end. Re-pin: refetch the file at a new SHA, update `sha`, check the line range.
import fs from "node:fs";
const E = {
  triage: {
    repo: "dotnet/maui",
    wf: "issue-triage",
    sha: "f16eb7980531458370d47585f94719ad74e45708",
    a: 230,
    b: 245,
    mark: [230, 231, 234],
    title: "Labels come from an allowlist",
    note: "The triage agent can add at most ten labels, and only ones matching these patterns.",
  },
  review: {
    repo: "dotnet/aspnetcore",
    wf: "pull-request-review",
    sha: "2f4d08a81d3dee954507f39b067fe7f89234f661",
    a: 124,
    b: 145,
    mark: [126, 129, 143, 144],
    title: "One comment, PR write only in the output job",
    note: "The reviewer never holds write access; the output job posts at most one comment on the triggering PR.",
  },
  ci: {
    repo: "dotnet/fsharp",
    wf: "build-failure-analysis",
    sha: "7f7651df68cf859ee6befaf0a5509285ee01eb6a",
    a: 9,
    b: 25,
    mark: [10, 11, 23, 25],
    title: "Wake on a finished check, run only with a binlog",
    note: "A completed check run wakes the workflow; the agent only starts when a pre-step found a build log to read.",
  },
  fix: {
    repo: "dotnet/maui",
    wf: "daily-leak-hunter",
    sha: "cfdbf9195f0480689482dbc511ba83fd151718f7",
    a: 82,
    b: 92,
    mark: [85, 87, 90],
    title: "Only proven leaks become issues",
    note: "Each run files up to eight [leak-scan] issues, one per empirically confirmed leak, for the companion fixer.",
  },
  upkeep: {
    repo: "dotnet/maui",
    wf: "aw-version-update",
    sha: "bc0c25b046d8a868bf36a309dced228de912498b",
    a: 100,
    b: 110,
    mark: [100, 103, 105, 110],
    title: "Steady state is noop",
    note: "Most weeks the detector does nothing; an available gh-aw upgrade files exactly one tracking issue for a maintainer.",
  },
};
const out = {};
for (const [k, e] of Object.entries(E)) {
  const src = fs.readFileSync(`data/evidence/${e.repo.split("/")[1]}__${e.wf}.md`, "utf8").split("\n");
  const file = `.github/workflows/${e.wf}.md`;
  out[k] = { kind: "yaml", title: e.title, file: `${e.repo} · ${file}`, lines: src.slice(e.a - 1, e.b), first: e.a, mark: e.mark, note: e.note, href: `https://github.com/${e.repo}/blob/${e.sha}/${file}?plain=1#L${e.a}-L${e.b}` };
}
const deck = "cracktro/deck.js";
const src = fs.readFileSync(deck, "utf8");
const re = /(\/\/ @evidence-begin\n)[\s\S]*?(\n\s*\/\/ @evidence-end)/;
if (!re.test(src)) throw new Error("markers missing");
fs.writeFileSync(deck, src.replace(re, `$1  const EVIDENCE = ${JSON.stringify(out)};$2`));
console.log("evidence:", Object.keys(out).join(", "));
