const { inspect } = require("./threat_artifacts.cjs");
const { fingerprint, filename } = require("./stage_npm_metadata.cjs");

// Read only complete metadata tuples visible in a single unified-diff hunk.
// Never infer a package from a URL or join fields across hunks or files.
function compareDiff(diff, metadata, observations) {
  let lock = false;
  let hunk = false;
  let entry;
  function finish() {
    if (entry?.changed && entry.version && entry.resolved && entry.integrity && observations.length < 32) {
      const versions = metadata[entry.name];
      const expected = versions && Object.hasOwn(versions, entry.version) && versions[entry.version];
      const status = !expected ? "unavailable" : expected === fingerprint(entry.resolved, entry.integrity) ? "match" : "mismatch";
      observations.push({ package: entry.name, version: entry.version.slice(0, 64), status });
    }
    entry = undefined;
  }
  for (const line of diff.split("\n")) {
    if (observations.length === 32) break;
    if (line.startsWith("diff --git ") || line.startsWith("commit ")) {
      finish();
      lock = hunk = false;
    } else if (!hunk && line.startsWith("+++ ")) {
      lock = /^\+\+\+ b\/(?:[^"\t\n]+\/)?package-lock\.json$/.test(line);
    } else if (line.startsWith("@@ ")) {
      finish();
      hunk = lock;
    } else if (hunk && (line[0] === "+" || line[0] === " ")) {
      const text = line.slice(1);
      if (/^ {0,4}\S/.test(text)) {
        finish();
        const key = /^    "((?:[^"\\]+\/)?node_modules\/([^"\\]+))": \{$/.exec(text);
        if (key && Object.hasOwn(metadata, key[2])) entry = { name: key[2], changed: line[0] === "+" };
      } else if (entry) {
        const field = /^      "(version|resolved|integrity)": "([^"\\]{1,2048})",?$/.exec(text);
        if (field) {
          entry[field[1]] = field[2];
          entry.changed ||= line[0] === "+";
        }
      }
    }
  }
  finish();
}

function npmEvidence(dir, patches) {
  const snapshot = inspect(dir, filename, { limit: 4 * 1024 * 1024 });
  if (snapshot.status !== "ok") return { status: "unavailable" };
  const metadata = JSON.parse(snapshot.content);
  const observations = [];
  const budget = { remaining: 1024 * 1024 };
  for (const file of patches.files.filter(name => name.endsWith(".patch")).slice(0, 8)) {
    const input = inspect(dir, file, { budget });
    if (input.status === "ok") compareDiff(input.content, metadata, observations);
  }
  for (const { diff } of patches.bundleDiffs) compareDiff(diff, metadata, observations);
  return { observations, scope: "Only listed tuples were checked. Match confirms registry metadata, not package safety. Mismatch needs investigation. Missing or unavailable is not evidence of a threat." };
}

module.exports = { npmEvidence, compareDiff };
