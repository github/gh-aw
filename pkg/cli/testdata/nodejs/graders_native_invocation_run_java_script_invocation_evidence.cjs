// Ported from an inline `node -e` script: keeps its argv layout and working-directory module resolution.
process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));

const fs = require("node:fs");
const path = require("node:path");
const root = process.argv[1];
const { createSessionLookups } = require(path.join(root, "grader_session.cjs"));
const { analyzeInvocationEvidence } = require(path.join(root, "invocation_evidence_graders.cjs"));
const sessions = JSON.parse(fs.readFileSync(0, "utf8"));
process.stdout.write(
  JSON.stringify(
    sessions.map(session => {
      try {
        return analyzeInvocationEvidence(createSessionLookups(session));
      } catch (error) {
        return { error: String(error.message) };
      }
    })
  )
);
