#!/usr/bin/env bash
set -euo pipefail

if [[ "$#" != 1 || ! "$1" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
  echo "Usage: $0 YAML_LANGUAGE_SERVER_VERSION (exact X.Y.Z release)" >&2
  exit 1
fi

project="$(cd "$(dirname "${BASH_SOURCE[0]}")/../actions/setup/yaml-lsp" && pwd)"
work="$(mktemp -d "${TMPDIR:-/tmp}/gh-aw-yaml-lsp.XXXXXX")"
trap 'rm -rf -- "$work"' EXIT
cp "$project"/{.npmrc,package.json} "$work/"
if [[ -f "$project/package-lock.json" ]]; then
  cp "$project/package-lock.json" "$work/previous-lock.json"
else
  echo '{"packages":{}}' > "$work/previous-lock.json"
fi

(
  cd "$work"
  npm install --package-lock-only --save-exact --ignore-scripts --no-audit --no-fund "yaml-language-server@$1"

  # Retain only canonical npmjs URLs with SHA-512 integrity so the checked-in
  # lock works with the runner's selected registry (see update-typescript-lsp.sh).
  node - "$1" previous-lock.json <<'NODE'
const { execFileSync } = require("node:child_process");
const fs = require("node:fs");
const [server, previousLock] = process.argv.slice(2);
const canonical = "https://registry.npmjs.org/";
const manifest = JSON.parse(fs.readFileSync("package.json", "utf8"));
const lock = JSON.parse(fs.readFileSync("package-lock.json", "utf8"));
const previous = JSON.parse(fs.readFileSync(previousLock, "utf8")).packages;
const sha512 = /^sha512-[A-Za-z0-9+/]{86}==$/;
const name = "yaml-language-server";
// Feed proxies may redirect tarballs to another host; take the mirror prefix from the server's own tarball URL.
const anchor = lock.packages[`node_modules/${name}`]?.resolved ?? "";
const prefix = anchor.slice(0, anchor.lastIndexOf(`${name}/-/`));
const mirror = new URL(prefix);
if (mirror.protocol !== "https:" || mirror.username || mirror.password || mirror.search || mirror.hash || !prefix.endsWith("/")) {
  throw new Error("An HTTPS npm registry without embedded credentials is required");
}
if (lock.lockfileVersion !== 3 || !lock.packages?.[""]) throw new Error("Expected an npm v3 lockfile");
if (manifest.dependencies?.[name] !== server || lock.packages[""].dependencies?.[name] !== server || lock.packages[`node_modules/${name}`]?.version !== server) {
  throw new Error(`Expected an exact ${name}@${server} pin in the manifest and lockfile`);
}
for (const [key, pkg] of Object.entries(lock.packages)) {
  if (!key) continue;
  const resolved = pkg.resolved ?? "";
  const source = resolved.startsWith(canonical) ? canonical : prefix;
  const path = resolved.slice(source.length);
  if (pkg.link || !resolved.startsWith(source) || !/^(?:@[\w.-]+\/)?[\w.-]+\/-\/[\w.+-]+\.tgz$/.test(path) || new URL(canonical + path).href !== canonical + path) {
    throw new Error(`Expected a registry tarball for ${key}`);
  }
  const old = previous[key];
  if (old?.resolved === canonical + path && sha512.test(old.integrity)) {
    if (sha512.test(pkg.integrity) && pkg.integrity !== old.integrity) throw new Error(`Registry checksum changed for the existing pin ${key}`);
    pkg.integrity = old.integrity;
  } else if (/^sha1-[A-Za-z0-9+/]{27}=$/.test(pkg.integrity)) {
    // Verify mirror SHA-1 metadata against the fetched archive before recording npm pack's SHA-512.
    const [{ shasum, integrity }] = JSON.parse(execFileSync("npm", ["pack", "--dry-run", "--json", "--ignore-scripts", prefix + path], { encoding: "utf8" }));
    if (`sha1-${Buffer.from(shasum, "hex").toString("base64")}` !== pkg.integrity) throw new Error(`Registry checksum does not match the archive for ${key}`);
    pkg.integrity = integrity;
  }
  if (!sha512.test(pkg.integrity)) throw new Error(`Expected SHA-512 integrity for ${key}`);
  pkg.resolved = canonical + path;
}
fs.writeFileSync("package-lock.json", JSON.stringify(lock, null, 2) + "\n");
NODE

  npm ci --ignore-scripts --replace-registry-host=npmjs --no-audit --no-fund
)

cp "$work"/{package.json,package-lock.json} "$project/"
printf 'Pinned YAML Language Server %s. Review both npm files before committing.\n' "$1"
