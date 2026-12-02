const fs = require("node:fs");
const { createHash } = require("node:crypto");

const filename = "npm-lockfile-metadata.json";
const packagePattern = /^(?:@[a-z0-9][a-z0-9._-]*\/)?[a-z0-9][a-z0-9._-]*$/;
const fingerprint = (resolved, integrity) =>
  createHash("sha256")
    .update(JSON.stringify([resolved, integrity]))
    .digest("base64");

async function snapshot(names, allowed, request = fetch) {
  if (!names.length || names.length > 8 || names.some(name => name.length > 214 || !packagePattern.test(name))) throw new Error("Invalid npm-lockfile-packages configuration");
  const result = Object.create(null);
  for (const name of names) {
    result[name] = null;
    if (!allowed) continue;
    // Nothing from the patch (not even the version) enters the request.
    const signal = AbortSignal.timeout(3000);
    try {
      const response = await request(`https://registry.npmjs.org/${encodeURIComponent(name)}`, {
        headers: { accept: "application/vnd.npm.install-v1+json" },
        credentials: "omit",
        redirect: "error",
        signal,
      });
      if (!response.ok || !response.body) throw new Error("Registry metadata unavailable");
      const chunks = [];
      let bytes = 0;
      for await (const chunk of response.body) {
        bytes += chunk.length;
        if (bytes > 4 * 1024 * 1024) throw new Error("Registry metadata exceeds size limit");
        chunks.push(chunk);
      }
      const metadata = JSON.parse(Buffer.concat(chunks).toString("utf8"));
      if (metadata.name !== name || !metadata.versions || typeof metadata.versions !== "object") throw new Error("Invalid registry metadata");
      const versions = Object.create(null);
      const entries = Object.entries(metadata.versions);
      if (entries.length > 4096) throw new Error("Registry version limit exceeded");
      for (const [v, info] of entries) {
        if (v.length <= 64) {
          versions[v] =
            info?.version === v && typeof info.dist?.tarball === "string" && info.dist.tarball.length > 0 && typeof info.dist?.integrity === "string" && info.dist.integrity.length > 0
              ? fingerprint(info.dist.tarball, info.dist.integrity)
              : null;
        }
      }
      result[name] = versions;
    } catch {
      // Optional corroboration; a denied or unreadable registry is not a finding.
      process.stderr.write(`npm lockfile verification unavailable for ${name}\n`);
    }
  }
  return result;
}

if (require.main === module) {
  snapshot((process.env.NPM_LOCKFILE_PACKAGES || "").split(" "), process.env.NPM_METADATA_ALLOWED === "true").then(result => {
    fs.writeFileSync(`/tmp/gh-aw/threat-detection-inputs/${filename}`, JSON.stringify(result), { flag: "wx", mode: 0o644 });
  });
}

module.exports = { snapshot, fingerprint, filename };
