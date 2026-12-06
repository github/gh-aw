#!/usr/bin/env node
// Story-rank receiver: a loopback HTTP endpoint the deck page POSTs to, so extracts and slide captures land on disk
// instead of passing through the agent's context.
//   node receive.mjs --dir "$TMPDIR/rank" [--port 4330]
// POST /<name> writes <dir>/<name>: a `data:<mime>;base64,` body is decoded (rank-extract.js `capture` JPEGs),
// anything else is written as text (`JSON.stringify(CracktroRank.result())` to /extract.json).
import http from "node:http";
import fs from "node:fs";
import path from "node:path";
import { pathToFileURL } from "node:url";

const SAFE = /^[\w.-]+$/;

/** @param {string} url @returns {string | null} a plain file name, or null for anything that could escape the dir */
export function fileName(url) {
  let name;
  try {
    name = decodeURIComponent(new URL(url, "http://x").pathname.slice(1));
  } catch {
    return null;
  }
  return SAFE.test(name) && name !== "." && name !== ".." ? name : null;
}

/** @param {string} body @returns {Buffer | string} */
export function decode(body) {
  const m = /^data:[\w.+/-]+;base64,(.*)$/s.exec(body);
  return m ? Buffer.from(m[1], "base64") : body;
}

export function serve(dir, port = 4330) {
  fs.mkdirSync(dir, { recursive: true });
  return http
    .createServer((req, res) => {
      res.setHeader("Access-Control-Allow-Origin", "*");
      res.setHeader("Access-Control-Allow-Headers", "*");
      if (req.method !== "POST") return res.end("ok");
      const name = fileName(req.url || "");
      if (!name) {
        res.statusCode = 400;
        return res.end("bad file name");
      }
      const parts = [];
      req.on("data", c => parts.push(c));
      req.on("end", () => {
        fs.writeFileSync(path.join(dir, name), decode(Buffer.concat(parts).toString("utf8")));
        console.log(`saved ${name}`);
        res.end(`saved ${name}`);
      });
    })
    .listen(port, "127.0.0.1");
}

if (import.meta.url === pathToFileURL(process.argv[1] || "").href) {
  const arg = k => {
    const i = process.argv.indexOf(k);
    return i > 0 ? process.argv[i + 1] : undefined;
  };
  const dir = arg("--dir");
  if (!dir) {
    console.error("usage: node receive.mjs --dir <folder> [--port 4330]");
    process.exit(2);
  }
  serve(path.resolve(dir), Number(arg("--port") || 4330));
  console.log(`receiving into ${path.resolve(dir)}`);
}
