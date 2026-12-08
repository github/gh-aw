import { execFileSync } from "node:child_process";

function git(...args) {
  return execFileSync("git", args, { encoding: "utf8", maxBuffer: 64 * 1024 * 1024 });
}

function resolveTag(tag) {
  return { tag, commit: git("rev-parse", "--verify", "--end-of-options", `refs/tags/${tag}^{commit}`).trim() };
}

function pullRequest(subject) {
  const match = subject.match(/^Merge pull request #([1-9]\d*) from /) ?? subject.match(/ \(#([1-9]\d*)\)$/);
  return match ? Number(match[1]) : null;
}

function inventory(baseTag, headTag) {
  const base = resolveTag(baseTag);
  const head = resolveTag(headTag);
  if (base.commit === head.commit || git("merge-base", base.commit, head.commit).trim() !== base.commit) {
    throw new Error(`${baseTag} must precede ${headTag} in its Git history`);
  }

  const log = git("log", "--format=%H%x00%s", "-z", `${base.commit}..${head.commit}`).split("\0");
  log.pop();
  const commits = [];
  for (let i = 0; i < log.length; i += 2) {
    const [sha, subject] = [log[i], log[i + 1]];
    commits.push({ sha, subject, pullRequest: pullRequest(subject) });
  }
  const changedPaths = git("diff", "--no-renames", "--name-only", "-z", base.commit, head.commit).split("\0").slice(0, -1);
  const linked = commits.filter(({ pullRequest }) => pullRequest !== null);
  return {
    base,
    head,
    counts: {
      commits: commits.length,
      pullRequestReferences: new Set(linked.map(({ pullRequest }) => pullRequest)).size,
      unlinkedCommits: commits.length - linked.length,
      changedPaths: changedPaths.length,
    },
    commits,
    changedPaths,
  };
}

const tags = process.argv.slice(2);
if (tags.length !== 2 || tags.some(tag => !tag || tag.startsWith("-"))) {
  console.error("Usage: node inventory.mjs BASE_TAG TARGET_TAG");
  process.exitCode = 1;
} else {
  try {
    console.log(JSON.stringify(inventory(...tags), null, 2));
  } catch (error) {
    console.error(error.stderr?.trim() || error.message);
    process.exitCode = 1;
  }
}
