// @ts-check
"use strict";

const { spawnSync } = require("node:child_process");
const { createHash } = require("node:crypto");
const fs = require("node:fs");
const path = require("node:path");

const checksums = {
  "1.3.1": "0e313b309ea58c71431ce86bb820936a3700e17e44eabce7bf2264617dc822db",
  "1.3.3": "8ee3ca32574c431285efbf4d4732f7f8d53e959370bc4a61646e4fa496f7f2b6",
  "1.3.6": "e88ed835cbc4af504f64dfe20175f5572dc2a425dbfa2fcf55c0358bb444d80c",
};
const fail = (result, action) => {
  if (result.error || result.signal || result.status !== 0) throw new Error(`${action} failed`);
};

/** @param {string} command @param {string|undefined} version @param {string} root */
function installAgy(command, version, root) {
  if (!version || !Object.hasOwn(checksums, version)) throw new Error("Agy requires a verified 1.3.1, 1.3.3 or 1.3.6 release");
  let binary = command;
  if (command === "agy") {
    if (process.platform !== "linux" || process.arch !== "x64") throw new Error("Experimental Agy installation supports Linux x64 only");
    const archive = path.join(root, "agy.tar.gz");
    fail(
      spawnSync(
        "curl",
        [
          "--fail",
          "--location",
          "--silent",
          "--show-error",
          "--proto",
          "=https",
          "--tlsv1.2",
          "--max-time",
          "120",
          "--output",
          archive,
          `https://github.com/google-antigravity/antigravity-cli/releases/download/${version}/agy_cli_linux_x64.tar.gz`,
        ],
        { stdio: ["ignore", "ignore", "inherit"], timeout: 125000 }
      ),
      "Agy download"
    );
    if (createHash("sha256").update(fs.readFileSync(archive)).digest("hex") !== checksums[version]) throw new Error("Agy archive checksum did not match");
    fail(spawnSync("tar", ["-xzf", archive, "-C", root, "--", "antigravity"], { stdio: ["ignore", "ignore", "inherit"], timeout: 60000 }), "Agy extraction");
    binary = path.join(root, "antigravity");
  }
  // Verification can run on the host before AWF removes engine credentials.
  // Do not expose the invoking step's secrets or loader options to the binary.
  const verification = spawnSync(binary, ["--version"], { encoding: "utf8", timeout: 10000, env: { PATH: process.env.PATH || "", HOME: root, TMPDIR: root } });
  fail(verification, "Agy version verification");
  if (verification.stdout.trim() !== version) throw new Error("Agy executable does not match engine.version");
  return binary;
}

module.exports = { installAgy };
