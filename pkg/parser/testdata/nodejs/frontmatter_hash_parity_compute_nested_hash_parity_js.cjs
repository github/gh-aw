// Ported from an inline `node -e` script: keeps its argv layout and working-directory module resolution.
process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));

const fs = require("fs");
const { computeFrontmatterHash, computeBodyHash, createGitHubFileReader } = require(process.argv[1]);
const input = JSON.parse(fs.readFileSync(0, "utf8"));
const reads = new Set();
async function read(filePath) {
  if (!Object.hasOwn(input.files, filePath)) throw new Error("Unexpected parity fixture read: " + filePath);
  reads.add(filePath);
  return input.files[filePath];
}
const mode = process.argv[2];
const fileReader =
  mode === "github-api"
    ? createGitHubFileReader(
        {
          rest: {
            repos: {
              getContent: async ({ path }) => ({
                data: { encoding: "base64", content: Buffer.from(await read(path)).toString("base64") },
              }),
            },
          },
        },
        "fixture-owner",
        "fixture-repo",
        "fixture-revision"
      )
    : read;
(async () => {
  const frontmatter = await computeFrontmatterHash(input.workflowPath, { fileReader, readerMode: mode });
  const body = await computeBodyHash(input.workflowPath, { fileReader });
  process.stdout.write(JSON.stringify({ frontmatter, body, readPaths: [...reads].sort() }));
})().catch(error => {
  console.error(error);
  process.exitCode = 1;
});
