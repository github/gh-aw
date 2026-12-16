// Ported from an inline `node -e` script: keeps its argv layout and working-directory module resolution.
process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));

const path = require("node:path");
const root = process.argv[1];
const { createSessionLookups } = require(path.join(root, "grader_session.cjs"));
const { analyzeRevisionEvidence } = require(path.join(root, "revision_evidence_graders.cjs"));
const sessions = JSON.parse(require("node:fs").readFileSync(0, "utf8"));
process.stdout.write(
  JSON.stringify(
    sessions.map(encoded => {
      try {
        return analyzeRevisionEvidence(createSessionLookups(JSON.parse(new TextDecoder().decode(Buffer.from(encoded, "base64")))));
      } catch (error) {
        return { error: String(error) };
      }
    })
  )
);
