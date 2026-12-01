"use strict";

const { execFileSync } = require("node:child_process");
const fs = require("node:fs");
const path = require("node:path");

const OSV_QUERY_BATCH = "https://api.osv.dev/v1/querybatch";

function parseModules(output) {
  const modules = [];
  let start = -1;
  let depth = 0;
  let quoted = false;
  let escaped = false;

  for (let index = 0; index < output.length; index++) {
    const character = output[index];
    if (depth === 0) {
      if (/\s/.test(character)) continue;
      if (character !== "{") throw new Error("Invalid Go module JSON stream");
      start = index;
      depth = 1;
    } else if (quoted) {
      if (escaped) escaped = false;
      else if (character === "\\") escaped = true;
      else if (character === '"') quoted = false;
    } else if (character === '"') {
      quoted = true;
    } else if (character === "{") {
      depth++;
    } else if (character === "}" && --depth === 0) {
      modules.push(JSON.parse(output.slice(start, index + 1)));
    }
  }

  if (depth !== 0 || modules.length === 0) throw new Error("Incomplete Go module JSON stream");
  return modules;
}

function selectedDependencies(modules) {
  const mainModules = modules.filter(module => module.Main === true);
  if (mainModules.length !== 1 || typeof mainModules[0].Path !== "string" || !mainModules[0].Path) {
    throw new Error("Expected one main Go module");
  }
  const dependencies = modules
    .filter(module => module.Main !== true)
    .map(dependency => {
      if (typeof dependency.Path !== "string" || !dependency.Path || typeof dependency.Version !== "string" || !dependency.Version) {
        throw new Error("Invalid selected Go module");
      }

      const replacement = dependency.Replace;
      if (replacement && (typeof replacement.Path !== "string" || !replacement.Path || typeof replacement.Version !== "string" || !replacement.Version)) {
        throw new Error(`Cannot query OSV for the local replacement of ${dependency.Path}`);
      }

      return {
        path: dependency.Path,
        version: dependency.Version,
        effective_path: replacement?.Path ?? dependency.Path,
        effective_version: replacement?.Version ?? dependency.Version,
        replaced: Boolean(replacement),
      };
    });
  return { module: mainModules[0].Path, dependencies };
}

async function scan(dependencies, request = fetch) {
  const advisoryIDs = dependencies.map(() => new Set());
  const seenTokens = dependencies.map(() => new Set());
  let pending = dependencies.map((_, index) => ({ index }));
  let pages = 0;

  while (pending.length > 0) {
    if (++pages > 100) throw new Error("OSV querybatch pagination exceeded 100 requests");
    const queries = pending.map(({ index, token }) => ({
      package: { ecosystem: "Go", name: dependencies[index].effective_path },
      version: dependencies[index].effective_version,
      ...(token ? { page_token: token } : {}),
    }));
    const response = await request(OSV_QUERY_BATCH, {
      method: "POST",
      headers: { "content-type": "application/json" },
      body: JSON.stringify({ queries }),
      signal: AbortSignal.timeout(30000),
    });
    if (!response.ok) throw new Error(`OSV querybatch failed with HTTP ${response.status}`);
    const data = await response.json();
    if (!Array.isArray(data.results) || data.results.length !== pending.length) {
      throw new Error("OSV querybatch returned an incomplete result set");
    }

    const next = [];
    for (const [position, result] of data.results.entries()) {
      const { index } = pending[position];
      if (!result || typeof result !== "object" || Array.isArray(result) || result.error !== undefined || (result.vulns !== undefined && !Array.isArray(result.vulns))) {
        throw new Error("OSV querybatch returned an invalid result");
      }
      for (const advisory of result.vulns ?? []) {
        if (typeof advisory?.id !== "string" || !/^[A-Za-z0-9][A-Za-z0-9._:-]*$/.test(advisory.id)) {
          throw new Error("OSV querybatch returned an invalid advisory ID");
        }
        advisoryIDs[index].add(advisory.id);
      }
      if (result.next_page_token !== undefined) {
        const token = result.next_page_token;
        if (typeof token !== "string" || !token || seenTokens[index].has(token)) {
          throw new Error("OSV querybatch returned an invalid or repeated page token");
        }
        seenTokens[index].add(token);
        next.push({ index, token });
      }
    }
    pending = next;
  }

  return dependencies.flatMap((dependency, index) => (advisoryIDs[index].size ? [{ ...dependency, advisories: [...advisoryIDs[index]].sort() }] : []));
}

async function main(outputPath) {
  const output = execFileSync("go", ["list", "-mod=readonly", "-m", "-json", "all"], {
    encoding: "utf8",
    maxBuffer: 8 * 1024 * 1024,
  });
  const { module, dependencies } = selectedDependencies(parseModules(output));
  const findings = await scan(dependencies);
  const report = {
    module,
    scanned_at: new Date().toISOString(),
    dependencies_scanned: dependencies.length,
    dependencies,
    replacements: dependencies.filter(dependency => dependency.replaced),
    findings,
  };
  fs.mkdirSync(path.dirname(outputPath), { recursive: true });
  fs.writeFileSync(outputPath, `${JSON.stringify(report, null, 2)}\n`);
  console.log(`OSV scanned ${dependencies.length} selected Go modules; ${findings.length} have advisories.`);
}

if (require.main === module) {
  if (process.argv.length !== 3) {
    console.error("Usage: node go-osv-scan.cjs OUTPUT_FILE");
    process.exitCode = 1;
  } else {
    main(process.argv[2]).catch(error => {
      console.error(`Go OSV scan failed: ${error.message}`);
      process.exitCode = 1;
    });
  }
}

module.exports = { OSV_QUERY_BATCH, parseModules, selectedDependencies, scan };
