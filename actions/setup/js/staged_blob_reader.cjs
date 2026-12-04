const { spawn } = require("child_process");
const fs = require("fs");
const ids = JSON.parse(fs.readFileSync(0, "utf8"));
const git = spawn("git", ["cat-file", "--batch"], {
  stdio: ["pipe", "pipe", "ignore"],
  env: { ...process.env, GIT_ALLOW_PROTOCOL: "", GIT_NO_LAZY_FETCH: "1", GIT_TERMINAL_PROMPT: "0" },
});
let index = 0,
  remaining = -1,
  header = "",
  binary = false,
  size = 0;
const result = {};
let failed = false;
git.on("error", () => {
  failed = true;
});
git.stdin.on("error", () => {
  failed = true;
});
git.stdout.on("data", chunk => {
  let pos = 0;
  while (pos < chunk.length && !failed) {
    if (remaining === -1) {
      const end = chunk.indexOf(10, pos);
      if (end < 0) {
        header += chunk.toString("ascii", pos);
        if (header.length > 200) failed = true;
        break;
      }
      header += chunk.toString("ascii", pos, end);
      const match = header.match(/^([0-9a-f]+) blob ([0-9]+)$/);
      if (!match || match[1] !== ids[index] || !Number.isSafeInteger(Number(match[2]))) {
        failed = true;
        break;
      }
      size = remaining = Number(match[2]);
      binary = false;
      header = "";
      pos = end + 1;
    } else if (remaining > 0) {
      const end = Math.min(chunk.length, pos + remaining);
      if (chunk.subarray(pos, end).includes(0)) binary = true;
      remaining -= end - pos;
      pos = end;
    } else {
      if (chunk[pos++] !== 10) {
        failed = true;
        break;
      }
      result[ids[index++]] = { size, binary };
      remaining = -1;
    }
  }
});
git.on("close", code => {
  if (failed || code !== 0 || index !== ids.length || remaining !== -1 || header) process.exitCode = 1;
  else process.stdout.write(JSON.stringify(result));
});
git.stdin.end(ids.join("\n") + "\n");
