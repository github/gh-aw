#!/usr/bin/env node
// @ts-check
"use strict";

// Spec triangulation runner. For every module with a specs/<module>/triangulation.json
// manifest it checks the generated schema against the TypeSpec source and both
// implementations, simulates the TLA+ trace module with TLC, replays each
// simulated behavior on the Go and JavaScript drivers, compares them with each
// other and with the TLA+ state, and fuzzes replay with mutated ledgers. A
// manifest with "refinement" also replays every behavior through the runtime of
// that driver and compares the runtime's ledger with the TLA+ state.
//
//   run (--all | --module <name>) --out <abs dir> [--scenario <file>]… [--seed-offset <int>]
//   recent --out <file>
//
// A --scenario file must live under the module's scenarios directory or under
// /tmp/gh-aw/agent/spec-triangulation/scenarios.
//
// Exit codes of run: 0 passed, 1 findings, 2 tool_error or setup_incomplete.

const crypto = require("node:crypto");
const fs = require("node:fs");
const path = require("node:path");
const { spawnSync } = require("node:child_process");

const ROOT = path.resolve(__dirname, "../..");
const OTEL = path.join(ROOT, "specs/otel");
const TARGETED_SCENARIOS = "/tmp/gh-aw/agent/spec-triangulation/scenarios";
const SIGNATURE_PATTERN = /^[0-9a-f]{12}$/;
const SCRIPT = path.relative(ROOT, __filename);
const TLC_TIMEOUT_MS = 5 * 60 * 1000;
const DRIVER_TIMEOUT_MS = 20 * 60 * 1000;
const MAX_BUFFER = 1 << 30;
const REPLACEMENTS = [{ delete: true }, { value: null }, { value: 1 }, { value: 0 }, { value: "" }, { value: "x" }, { value: true }, { value: [] }, { value: {} }];

/** The actions of WorkQueueV6Trace; scenario mute and require_actions name them. */
const TRACE_ACTIONS = Object.freeze(["Submit", "CancelWork", "CollectGarbage", "Plan", "LaunchOK", "LaunchFail", "DispatcherEnd", "RunStart", "RunComplete", "Rerun", "Bind", "Complete", "Fail", "Terminate", "MaintainRelease"]);

/** A run that cannot start: a missing tool, jar or driver. */
class SetupError extends Error {}
/** A run that started but could not finish a leg; leg names it when it is not the guarded one. */
class ToolError extends Error {
  /**
   * @param {string} message
   * @param {string} [leg]
   */
  constructor(message, leg) {
    super(message);
    this.leg = leg;
  }
}
/** A scenario file that breaks the scenario rules. */
class ScenarioError extends Error {
  constructor(message) {
    super(`scenario_invalid: ${message}`);
    this.code = "scenario_invalid";
  }
}

// ---------------------------------------------------------------------------
// TLA+ values and TLC trace files

const TOKEN = /\s*(<<|>>|\|->|:>|@@|[[\]{}(),]|"(?:[^"\\]|\\.)*"|-?\d+|[A-Za-z_][A-Za-z0-9_]*)/y;

function tokenize(text) {
  const tokens = [];
  TOKEN.lastIndex = 0;
  let index = 0;
  while (index < text.length) {
    if (/^\s*$/.test(text.slice(index))) break;
    TOKEN.lastIndex = index;
    const match = TOKEN.exec(text);
    if (!match) throw new Error(`unexpected TLA+ text at ${index}: ${text.slice(index, index + 20)}`);
    tokens.push(match[1]);
    index = TOKEN.lastIndex;
  }
  return tokens;
}

/**
 * Parses a TLC value: sequences << … >> and sets { … } become arrays, records
 * [k |-> v, …] objects, functions (k :> v @@ …) objects keyed by the key's JSON,
 * strings, integers and booleans their JavaScript values.
 * @param {string} text
 */
function parseTlaValue(text) {
  const tokens = tokenize(text);
  let position = 0;
  const peek = () => tokens[position];
  const next = () => {
    if (position >= tokens.length) throw new Error("unexpected end of TLA+ value");
    return tokens[position++];
  };
  const expect = token => {
    const actual = next();
    if (actual !== token) throw new Error(`expected ${token}, found ${actual}`);
  };
  const list = close => {
    const values = [];
    if (peek() === close) {
      next();
      return values;
    }
    for (;;) {
      values.push(value());
      const separator = next();
      if (separator === close) return values;
      if (separator !== ",") throw new Error(`expected , or ${close}, found ${separator}`);
    }
  };
  const value = () => {
    const token = next();
    if (token === "<<") return list(">>");
    if (token === "{") return list("}");
    if (token === "[") {
      const record = {};
      if (peek() === "]") {
        next();
        return record;
      }
      for (;;) {
        const key = next();
        if (!/^[A-Za-z_]/.test(key)) throw new Error(`invalid record field ${key}`);
        expect("|->");
        record[key] = value();
        const separator = next();
        if (separator === "]") return record;
        if (separator !== ",") throw new Error(`expected , or ], found ${separator}`);
      }
    }
    if (token === "(") {
      const first = value();
      if (peek() !== ":>") {
        expect(")");
        return first;
      }
      const fn = {};
      let key = first;
      for (;;) {
        expect(":>");
        fn[typeof key === "string" ? key : JSON.stringify(key)] = value();
        const separator = next();
        if (separator === ")") return fn;
        if (separator !== "@@") throw new Error(`expected @@ or ), found ${separator}`);
        key = value();
      }
    }
    if (token === "TRUE") return true;
    if (token === "FALSE") return false;
    if (token.startsWith('"')) return JSON.parse(token);
    if (/^-?\d+$/.test(token)) return Number(token);
    throw new Error(`unexpected TLA+ token ${token}`);
  };
  const result = value();
  if (position !== tokens.length) throw new Error(`trailing TLA+ text: ${tokens.slice(position, position + 3).join(" ")}`);
  return result;
}

/**
 * Parses a TLC trace file: STATE_n == blocks of `/\ var = value`.
 * @param {string} text
 * @returns {Record<string, any>[]}
 */
function parseTrace(text) {
  const states = [];
  let current = null;
  let name = null;
  let buffer = [];
  const flush = () => {
    if (current && name !== null) current[name] = parseTlaValue(buffer.join("\n"));
    name = null;
    buffer = [];
  };
  for (const line of text.split(/\r?\n/)) {
    const header = /^STATE_(\d+)\s*==\s*$/.exec(line);
    if (header) {
      flush();
      if (Number(header[1]) !== states.length + 1) throw new Error(`trace state ${header[1]} out of order`);
      current = {};
      states.push(current);
      continue;
    }
    if (!current) continue;
    if (/^={4,}\s*$/.test(line)) {
      flush();
      current = null;
      continue;
    }
    const conjunct = /^\/\\ ([A-Za-z_][A-Za-z0-9_]*) = (.*)$/.exec(line);
    if (conjunct) {
      flush();
      name = conjunct[1];
      buffer = [conjunct[2]];
    } else if (name !== null) {
      buffer.push(line);
    }
  }
  flush();
  return states;
}

// ---------------------------------------------------------------------------
// Scenarios

const SCENARIO_KEYS = ["name", "description", "constants", "mute", "require_actions", "seed", "depth", "traces", "faults", "mutations"];
const CONSTANT_KEYS = ["NumWorks", "Priority", "Blockers", "DispatchSlots", "Concurrency", "MaxAttempts", "MaxRunAttempts"];

const isObject = value => value !== null && typeof value === "object" && !Array.isArray(value);

function integerIn(value, low, high, label) {
  if (!Number.isInteger(value) || value < low || value > high) throw new ScenarioError(`${label} must be an integer in ${low}..${high}`);
  return value;
}

function closedKeys(value, keys, label, required = keys) {
  if (!isObject(value)) throw new ScenarioError(`${label} must be an object`);
  for (const key of Object.keys(value)) {
    if (!keys.includes(key)) throw new ScenarioError(`${label} has unknown key ${JSON.stringify(key)}`);
  }
  for (const key of required) {
    if (!(key in value)) throw new ScenarioError(`${label} requires ${key}`);
  }
}

function actionSubset(value, label, actions) {
  if (value === undefined) return [];
  if (!Array.isArray(value)) throw new ScenarioError(`${label} must be an array`);
  const seen = new Set();
  for (const action of value) {
    if (typeof action !== "string" || !actions.includes(action)) throw new ScenarioError(`${label} names unknown action ${JSON.stringify(action)}`);
    if (seen.has(action)) throw new ScenarioError(`${label} repeats ${action}`);
    seen.add(action);
  }
  return [...value];
}

/**
 * Validates a scenario before any TLA+ text is generated and returns it with defaults.
 * @param {unknown} value parsed scenario file
 * @param {readonly string[]} actions action names of the trace module
 */
function validateScenario(value, actions = TRACE_ACTIONS) {
  closedKeys(value, SCENARIO_KEYS, "scenario", ["name", "constants", "seed", "depth", "traces"]);
  const scenario = /** @type {any} */ value;
  if (typeof scenario.name !== "string" || !/^[a-z0-9][a-z0-9-]{0,63}$/.test(scenario.name)) throw new ScenarioError("name must match ^[a-z0-9][a-z0-9-]{0,63}$");
  if (scenario.description !== undefined && typeof scenario.description !== "string") throw new ScenarioError("description must be a string");
  closedKeys(scenario.constants, CONSTANT_KEYS, "constants");
  const c = scenario.constants;
  const numWorks = integerIn(c.NumWorks, 1, 4, "NumWorks");
  if (!Array.isArray(c.Priority) || c.Priority.length !== numWorks) throw new ScenarioError("Priority needs one entry per Work");
  c.Priority.forEach((priority, index) => integerIn(priority, 1, 5, `Priority[${index}]`));
  if (!Array.isArray(c.Blockers) || c.Blockers.length !== numWorks) throw new ScenarioError("Blockers needs one entry per Work");
  c.Blockers.forEach((blockers, index) => {
    if (!Array.isArray(blockers)) throw new ScenarioError(`Blockers[${index}] must be an array`);
    blockers.forEach(blocker => integerIn(blocker, 1, index, `Blockers[${index}] entry`));
    if (new Set(blockers).size !== blockers.length) throw new ScenarioError(`Blockers[${index}] repeats a Work`);
  });
  integerIn(c.Concurrency, 1, 2, "Concurrency");
  const maxAttempts = integerIn(c.MaxAttempts, 1, 3, "MaxAttempts");
  integerIn(c.MaxRunAttempts, 1, 3, "MaxRunAttempts");
  integerIn(c.DispatchSlots, numWorks * maxAttempts, 12, "DispatchSlots");
  const mute = actionSubset(scenario.mute, "mute", actions);
  const requireActions = actionSubset(scenario.require_actions, "require_actions", actions);
  integerIn(scenario.seed, 0, 0xffffffff, "seed");
  integerIn(scenario.depth, 1, 200, "depth");
  integerIn(scenario.traces, 1, 2000, "traces");
  const mutations = scenario.mutations === undefined ? 0 : integerIn(scenario.mutations, 0, 2000, "mutations");
  let faults = { conflict: 0, ambiguous: 0 };
  if (scenario.faults !== undefined) {
    closedKeys(scenario.faults, ["conflict", "ambiguous"], "faults", []);
    for (const key of ["conflict", "ambiguous"]) {
      const rate = scenario.faults[key] ?? 0;
      if (typeof rate !== "number" || !Number.isFinite(rate) || rate < 0 || rate > 0.5) throw new ScenarioError(`faults.${key} must be a number in [0, 0.5]`);
      faults[key] = rate;
    }
  }
  return {
    name: scenario.name,
    description: scenario.description ?? "",
    constants: { ...c, Priority: [...c.Priority], Blockers: c.Blockers.map(list => [...list]) },
    mute,
    require_actions: requireActions,
    seed: scenario.seed,
    depth: scenario.depth,
    traces: scenario.traces,
    faults,
    mutations,
  };
}

// ---------------------------------------------------------------------------
// Helpers

/** Stable signature of a finding: 12 hex digits of SHA-256 over [module, kind, key]. */
function signature(module, kind, key) {
  return crypto
    .createHash("sha256")
    .update(JSON.stringify([module, kind, key]))
    .digest("hex")
    .slice(0, 12);
}

/** mulberry32 PRNG returning floats in [0, 1). */
function mulberry32(seed) {
  let a = seed >>> 0;
  return () => {
    a = (a + 0x6d2b79f5) >>> 0;
    let t = a;
    t = Math.imul(t ^ (t >>> 15), t | 1);
    t ^= t + Math.imul(t ^ (t >>> 7), t | 61);
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
}

/** JSON with object keys sorted, for comparing results. */
function canonicalJSON(value) {
  if (Array.isArray(value)) return `[${value.map(canonicalJSON).join(",")}]`;
  if (isObject(value)) {
    return `{${Object.keys(value)
      .sort()
      .map(key => `${JSON.stringify(key)}:${canonicalJSON(value[key])}`)
      .join(",")}}`;
  }
  return JSON.stringify(value === undefined ? null : value);
}

const sha256File = file => crypto.createHash("sha256").update(fs.readFileSync(file)).digest("hex");
const sha256Text = text => crypto.createHash("sha256").update(text).digest("hex");
const writeJSON = (file, value) => {
  fs.mkdirSync(path.dirname(file), { recursive: true });
  fs.writeFileSync(file, `${JSON.stringify(value, null, 2)}\n`);
};
const shellQuote = arg => (/^[A-Za-z0-9_./:=@%+,-]+$/.test(arg) ? arg : `'${String(arg).replace(/'/g, `'\\''`)}'`);
const commandLine = argv => argv.map(shellQuote).join(" ");
const pick = (random, values) => values[Math.floor(random() * values.length)];

/** Code of a driver result: its error code, a replay rejection code, or "ok". */
function resultCode(result) {
  if (!result || result.ok !== true) return result && typeof result.code === "string" ? result.code : "invalid_result";
  if (isObject(result.value) && typeof result.value.error === "string") return result.value.error;
  return "ok";
}

// ---------------------------------------------------------------------------
// Manifest, setup and drivers

function parseArgs(argv) {
  const options = { command: argv[0], scenarios: [], seedOffset: 0, all: false, module: null, out: null };
  for (let index = 1; index < argv.length; index++) {
    const arg = argv[index];
    const value = () => {
      if (index + 1 >= argv.length) throw new Error(`${arg} needs a value`);
      return argv[++index];
    };
    if (arg === "--all") options.all = true;
    else if (arg === "--module") options.module = value();
    else if (arg === "--out") options.out = value();
    else if (arg === "--scenario") options.scenarios.push(path.resolve(value()));
    else if (arg === "--seed-offset") {
      const offset = value();
      if (!/^-?\d+$/.test(offset)) throw new Error("--seed-offset must be an integer");
      options.seedOffset = Number(offset);
    } else throw new Error(`unknown argument ${arg}`);
  }
  return options;
}

function manifestPaths() {
  const specs = path.join(ROOT, "specs");
  return fs
    .readdirSync(specs, { withFileTypes: true })
    .filter(entry => entry.isDirectory() && fs.existsSync(path.join(specs, entry.name, "triangulation.json")))
    .map(entry => path.join(specs, entry.name, "triangulation.json"))
    .sort();
}

function loadManifest(file) {
  const manifest = JSON.parse(fs.readFileSync(file, "utf8"));
  manifest.dir = path.dirname(file);
  manifest.file = file;
  return manifest;
}

/** Expands ${VAR} in a driver argv; GH_AW_BIN defaults to <repo>/gh-aw. */
function expandArg(arg, env, missing) {
  return arg.replace(/\$\{([A-Z0-9_]+)\}/g, (_, name) => {
    const value = env[name] || (name === "GH_AW_BIN" ? path.join(ROOT, "gh-aw") : "");
    if (!value) missing.push(`environment variable ${name} is not set`);
    return value;
  });
}

function onPath(command, env) {
  for (const dir of (env.PATH || "").split(path.delimiter)) {
    if (dir && fs.existsSync(path.join(dir, command))) return true;
  }
  return false;
}

/** Driver argv by name, as declared in the manifest. */
function resolveDrivers(manifest, env, reasons) {
  const drivers = {};
  for (const [name, argv] of Object.entries(manifest.drivers)) {
    const missing = [];
    const expanded = argv.map(arg => expandArg(arg, env, missing));
    reasons.push(...missing.map(text => `driver ${name}: ${text}`));
    const program = expanded[0];
    if (program.includes("/") ? !fs.existsSync(path.resolve(ROOT, program)) : !onPath(program, env)) reasons.push(`driver ${name}: ${program} not found`);
    for (const arg of expanded.slice(1)) {
      if (/\.(c|m)?js$/.test(arg) && !fs.existsSync(path.resolve(ROOT, arg))) reasons.push(`driver ${name}: ${arg} not found`);
    }
    drivers[name] = expanded;
  }
  if (Object.keys(manifest.drivers).length !== 2) reasons.push("a manifest needs exactly two drivers");
  return drivers;
}

/** Checks the toolchain; returns the reasons the run cannot start. */
function checkSetup(manifest, env) {
  const reasons = [];
  const jar = env.TLA2TOOLS_JAR;
  let jarSha256 = null;
  if (!jar) reasons.push("TLA2TOOLS_JAR is not set");
  else if (!path.isAbsolute(jar)) reasons.push("TLA2TOOLS_JAR must be an absolute path");
  else if (!fs.existsSync(jar)) reasons.push(`TLA2TOOLS_JAR ${jar} does not exist`);
  else {
    const { TLC_SHA256 } = require("./work-queue-formal-check.cjs");
    jarSha256 = sha256File(jar);
    if (jarSha256 !== TLC_SHA256) reasons.push(`TLA2TOOLS_JAR SHA-256 ${jarSha256} is not the pinned ${TLC_SHA256}`);
  }
  const java = env.JAVA_BIN || "java";
  const javaVersion = spawnSync(java, ["-version"], { encoding: "utf8", env });
  if (javaVersion.error || javaVersion.status !== 0) reasons.push(`${java} cannot run`);
  for (const file of ["node_modules/.bin/tsp", "node_modules/ajv/dist/2020.js"]) {
    if (!fs.existsSync(path.join(OTEL, file))) reasons.push(`specs/otel/${file} is missing (npm ci --prefix specs/otel --ignore-scripts)`);
  }
  for (const [label, file] of [
    ["TLA+ spec", manifest.tla.spec],
    ["TLA+ trace module", manifest.tla.trace],
    ["TypeSpec source", manifest.typespec.source],
    ...(manifest.typespec.runtime ? [["TypeSpec runtime source", manifest.typespec.runtime]] : []),
    ["plug-in", manifest.plugin],
    ["scenarios", manifest.scenarios],
  ]) {
    if (!fs.existsSync(path.join(manifest.dir, file))) reasons.push(`${label} ${path.relative(ROOT, path.join(manifest.dir, file))} is missing`);
  }
  const drivers = resolveDrivers(manifest, env, reasons);
  if (manifest.refinement !== undefined && !(manifest.refinement in manifest.drivers)) reasons.push(`refinement driver ${manifest.refinement} is not one of the drivers`);
  const javaLine = (javaVersion.stderr || "").split("\n")[0].trim();
  return { reasons, drivers, java, jar, jarSha256, javaVersion: javaLine };
}

/**
 * Sends cases to a driver and returns its results in case order.
 * @param {string} name
 * @param {string[]} argv
 * @param {any[]} cases
 * @param {{commands: string[]}} record
 */
function callDriver(name, argv, cases, record) {
  if (cases.length === 0) return [];
  const command = commandLine(argv);
  if (!record.commands.includes(command)) record.commands.push(command);
  const child = spawnSync(argv[0], argv.slice(1), { cwd: ROOT, input: JSON.stringify({ cases }), maxBuffer: MAX_BUFFER, timeout: DRIVER_TIMEOUT_MS, encoding: "utf8" });
  const tail = text => (text || "").trim().split("\n").slice(-5).join("\n");
  if (child.error) throw new ToolError(`driver_failed:${name}: ${child.error.message}`);
  let response;
  try {
    response = JSON.parse(child.stdout);
  } catch {
    throw new ToolError(`driver_failed:${name}: exit ${child.status}, no JSON response: ${tail(child.stderr) || tail(child.stdout)}`);
  }
  const results = response?.result?.results;
  if (response?.ok !== true || !Array.isArray(results) || results.length !== cases.length) {
    throw new ToolError(`driver_failed:${name}: ${JSON.stringify(response?.error ?? response).slice(0, 500)}`);
  }
  return results;
}

// ---------------------------------------------------------------------------
// Schema leg

/** Compiles the TypeSpec file entry (the source or the runtime source) to JSON Schema files under outputDir. */
function compileTypeSpec(manifest, entry, outputDir, record) {
  fs.rmSync(outputDir, { recursive: true, force: true });
  fs.mkdirSync(outputDir, { recursive: true });
  // TypeSpec libraries resolve relative to the source file, so compile copies inside the locked toolchain.
  const staging = fs.mkdtempSync(path.join(OTEL, "node_modules/.triangulation-"));
  try {
    for (const file of [manifest.typespec.source, manifest.typespec.runtime]) {
      if (file) fs.copyFileSync(path.join(manifest.dir, file), path.join(staging, path.basename(file)));
    }
    const argv = [
      path.join(OTEL, "node_modules/.bin/tsp"),
      "compile",
      path.join(staging, path.basename(entry)),
      "--emit",
      "@typespec/json-schema",
      "--option",
      "@typespec/json-schema.file-type=json",
      "--option",
      "@typespec/json-schema.seal-object-schemas=true",
      "--output-dir",
      outputDir,
      "--warn-as-error",
    ];
    record.commands.push(commandLine(argv));
    const child = spawnSync(argv[0], argv.slice(1), { cwd: OTEL, encoding: "utf8", maxBuffer: MAX_BUFFER });
    if (child.status !== 0) throw new ToolError(`typespec_compile_failed: ${(child.stderr || child.stdout || "").trim().slice(0, 1000)}`);
  } finally {
    fs.rmSync(staging, { recursive: true, force: true });
  }
  const dir = path.join(outputDir, "@typespec/json-schema");
  const schemas = new Map();
  for (const file of fs.readdirSync(dir).sort()) {
    if (file.endsWith(".json")) schemas.set(file.slice(0, -5), JSON.parse(fs.readFileSync(path.join(dir, file), "utf8")));
  }
  return schemas;
}

/** The shapes every driver must report, derived from the emitted schemas. */
function expectedShapes(schemas) {
  const protocol = schemas.get("Protocol");
  const limits = schemas.get("Limits");
  if (!protocol || !limits) throw new ToolError("typespec_shapes: the TypeSpec source needs models Protocol and Limits");
  const literal = (schema, name) => schema.properties[name]?.const;
  const shapes = { version: literal(protocol, "version"), fileName: literal(protocol, "fileName"), defaultBranch: literal(protocol, "defaultBranch"), limits: {}, enums: {}, records: {} };
  for (const name of Object.keys(limits.properties)) shapes.limits[name] = literal(limits, name);
  for (const [name, schema] of schemas) {
    if (name === "Protocol" || name === "Limits") continue;
    if (schema.type === "object" && schema.properties) {
      const required = schema.required ?? [];
      const names = Object.keys(schema.properties);
      shapes.records[name] = { required: names.filter(key => required.includes(key)), optional: names.filter(key => !required.includes(key)) };
    } else if (Array.isArray(schema.anyOf) && schema.anyOf.length > 0 && schema.anyOf.every(variant => variant.type === "string" && typeof variant.const === "string")) {
      shapes.enums[name] = schema.anyOf.map(variant => variant.const);
    }
  }
  return shapes;
}

/** Shape mismatches of one driver: names such as QueueCommit, Role, limits.payloadBytes, version. */
function shapeMismatches(expected, actual) {
  const mismatches = [];
  if (!isObject(actual)) return [{ name: "shapes", expected, actual }];
  for (const name of ["version", "fileName", "defaultBranch"]) {
    if (expected[name] !== actual[name]) mismatches.push({ name, expected: expected[name], actual: actual[name] });
  }
  const limits = isObject(actual.limits) ? actual.limits : {};
  for (const name of new Set([...Object.keys(expected.limits), ...Object.keys(limits)])) {
    if (expected.limits[name] !== limits[name]) mismatches.push({ name: `limits.${name}`, expected: expected.limits[name], actual: limits[name] });
  }
  const enums = isObject(actual.enums) ? actual.enums : {};
  for (const name of new Set([...Object.keys(expected.enums), ...Object.keys(enums)])) {
    if (canonicalJSON(expected.enums[name]) !== canonicalJSON(enums[name])) mismatches.push({ name, expected: expected.enums[name], actual: enums[name] });
  }
  const records = isObject(actual.records) ? actual.records : {};
  const fieldSet = shape => (isObject(shape) ? { required: [...(shape.required ?? [])].sort(), optional: [...(shape.optional ?? [])].sort() } : null);
  for (const name of new Set([...Object.keys(expected.records), ...Object.keys(records)])) {
    const want = fieldSet(expected.records[name]);
    const got = fieldSet(records[name]);
    if (canonicalJSON(want) !== canonicalJSON(got)) mismatches.push({ name, expected: want, actual: got });
  }
  return mismatches;
}

function createValidator(schemas) {
  const ajvModule = require(path.join(OTEL, "node_modules/ajv/dist/2020"));
  const Ajv2020 = ajvModule.default || ajvModule;
  const ajv = new Ajv2020({ strict: false, allErrors: false, validateFormats: false });
  for (const schema of schemas.values()) ajv.addSchema(schema);
  return name => {
    const id = schemas.get(name)?.$id ?? `${name}.json`;
    const validate = ajv.getSchema(id);
    if (!validate) throw new ToolError(`schema_missing:${name}`);
    return validate;
  };
}

// ---------------------------------------------------------------------------
// Model leg

function tlcViolations(log) {
  const names = new Set();
  for (const match of log.matchAll(/Invariant (\w+) is violated/g)) names.add(match[1]);
  for (const match of log.matchAll(/The invariant of (\w+) is equal to FALSE/g)) names.add(match[1]);
  return [...names];
}

/** Runs TLC simulation for one scenario and returns its parsed traces. */
function simulate(context, scenario, seed) {
  const { manifest, setup, moduleOut, record, plugin } = context;
  const scratch = path.join(moduleOut, "scenarios", scenario.name);
  fs.rmSync(scratch, { recursive: true, force: true });
  fs.mkdirSync(path.join(scratch, "traces"), { recursive: true });
  for (const file of [manifest.tla.spec, manifest.tla.trace]) fs.copyFileSync(path.join(manifest.dir, file), path.join(scratch, path.basename(file)));
  const traceModule = path.basename(manifest.tla.trace, ".tla");
  for (const [file, text] of Object.entries(plugin.modelFiles(scenario, { traceModule, invariants: manifest.tla.invariants }))) fs.writeFileSync(path.join(scratch, file), text);
  const argv = [
    setup.java,
    "-XX:+UseParallelGC",
    "-cp",
    setup.jar,
    "tlc2.TLC",
    "-simulate",
    `num=${scenario.traces},file=${path.join(scratch, "traces/tr")}`,
    "-depth",
    String(scenario.depth),
    "-seed",
    String(seed),
    "-workers",
    "1",
    "-config",
    "MC.cfg",
    "-metadir",
    path.join(scratch, "states"),
    "MC.tla",
  ];
  record.commands.push(commandLine(argv));
  const child = spawnSync(argv[0], argv.slice(1), { cwd: scratch, encoding: "utf8", timeout: TLC_TIMEOUT_MS, maxBuffer: MAX_BUFFER });
  const log = `${child.stdout || ""}${child.stderr || ""}`;
  fs.mkdirSync(path.join(moduleOut, "tlc"), { recursive: true });
  fs.writeFileSync(path.join(moduleOut, "tlc", `${scenario.name}.log`), log);
  const version = /^TLC2 Version (.*)$/m.exec(log);
  if (version) record.versions.tlc = version[1].trim();
  const violations = tlcViolations(log);
  if (child.error) throw new ToolError(`tlc_failed:${scenario.name}: ${child.error.message}`);
  if (violations.length === 0 && (child.status !== 0 || !/Finished in/.test(log))) throw new ToolError(`tlc_failed:${scenario.name}: exit ${child.status}, see tlc/${scenario.name}.log`);
  const files = fs
    .readdirSync(path.join(scratch, "traces"))
    .filter(file => /^tr_\d+_\d+$/.test(file))
    .sort((a, b) => {
      const [, wa, na] = a.split("_").map(Number);
      const [, wb, nb] = b.split("_").map(Number);
      return wa - wb || na - nb;
    });
  const traces = files.map(file => ({ file: path.relative(moduleOut, path.join(scratch, "traces", file)), states: parseTrace(fs.readFileSync(path.join(scratch, "traces", file), "utf8")) }));
  const stateCount = traces.reduce((sum, trace) => sum + trace.states.length, 0);
  return { traces, violations, log, stateCount };
}

/** Action names logged by a trace, from the log variable of its last state. */
function traceActions(states) {
  const last = states[states.length - 1];
  return Array.isArray(last?.log) ? last.log.map(entry => entry.action) : [];
}

// ---------------------------------------------------------------------------
// Differential comparison

/** The first step where two trace results differ, or null. */
function traceDivergence(caseInput, left, right) {
  if (canonicalJSON(left) === canonicalJSON(right)) return null;
  if (left?.ok !== true || right?.ok !== true) return { step: -1, op: "trace", leftResult: left, rightResult: right };
  const leftSteps = left.value?.steps ?? [];
  const rightSteps = right.value?.steps ?? [];
  const count = Math.max(leftSteps.length, rightSteps.length);
  for (let step = 0; step < count; step++) {
    if (canonicalJSON(leftSteps[step]) !== canonicalJSON(rightSteps[step])) {
      return { step, op: caseInput.steps[step]?.op ?? "missing", leftResult: leftSteps[step] ?? null, rightResult: rightSteps[step] ?? null };
    }
  }
  return { step: count - 1, op: "ledger", leftResult: left.value?.ledger, rightResult: right.value?.ledger };
}

/** The driver case cut after a step. */
function cutCase(testCase, step) {
  if ((testCase.op !== "trace" && testCase.op !== "runtime_trace") || step < 0) return testCase;
  return { op: testCase.op, input: { ...testCase.input, steps: testCase.input.steps.slice(0, step + 1) } };
}

function stepCode(result) {
  if (result === null || result === undefined) return "missing";
  if (typeof result === "string") return "ledger";
  return result.ok === true ? "ok" : (result.code ?? "invalid_result");
}

function pathKey(segments) {
  return `/${segments.map(segment => (typeof segment === "number" ? "*" : segment)).join("/")}`;
}

/** Every path inside a JSON value except the root. */
function jsonPaths(value, prefix = [], paths = []) {
  if (Array.isArray(value)) {
    value.forEach((item, index) => {
      paths.push([...prefix, index]);
      jsonPaths(item, [...prefix, index], paths);
    });
  } else if (isObject(value)) {
    for (const key of Object.keys(value)) {
      paths.push([...prefix, key]);
      jsonPaths(value[key], [...prefix, key], paths);
    }
  }
  return paths;
}

function mutate(value, segments, replacement) {
  const copy = structuredClone(value);
  let parent = copy;
  for (const segment of segments.slice(0, -1)) parent = parent[segment];
  const last = segments[segments.length - 1];
  if (replacement.delete) {
    if (Array.isArray(parent)) parent.splice(/** @type {number} */ last, 1);
    else delete parent[last];
  } else {
    parent[last] = structuredClone(replacement.value);
  }
  return copy;
}

// ---------------------------------------------------------------------------
// Run

function newFindings(context) {
  const { manifest, options, moduleOut } = context;
  const names = Object.keys(context.setup.drivers);
  const findings = new Map();
  const add = ({ kind, key, detail, scenario = null, seed = null, trace = null, step = null, testCase = null, results = [null, null], tla = null, extra = {} }) => {
    const sig = signature(manifest.module, kind, key);
    if (findings.has(sig)) return sig;
    const reproduce = ["node", SCRIPT, "run", "--module", manifest.module];
    if (scenario) reproduce.push("--scenario", scenario.file);
    if (options.seedOffset) reproduce.push("--seed-offset", String(options.seedOffset));
    reproduce.push("--out", options.out);
    const finding = {
      signature: sig,
      module: manifest.module,
      kind,
      detail,
      scenario: scenario ? scenario.name : null,
      seed,
      trace,
      step,
      case: testCase,
      [names[0]]: results[0],
      [names[1]]: results[1],
      tla,
      reproduce: commandLine(reproduce),
      ...extra,
    };
    findings.set(sig, finding);
    writeJSON(path.join(moduleOut, "findings", `${sig}.json`), finding);
    return sig;
  };
  return { findings, add };
}

/** Resolves a --scenario file, refusing paths outside the allowed scenario roots. */
function scenarioPath(manifest, file) {
  const realRoots = [path.join(manifest.dir, manifest.scenarios), TARGETED_SCENARIOS].flatMap(root => (fs.existsSync(root) ? [fs.realpathSync(root)] : []));
  const real = fs.existsSync(file) ? fs.realpathSync(file) : null;
  if (!real || !realRoots.some(root => real.startsWith(root + path.sep))) {
    throw new ScenarioError(`${path.basename(file)}: --scenario must be an existing file under ${path.relative(ROOT, path.join(manifest.dir, manifest.scenarios))} or ${TARGETED_SCENARIOS}`);
  }
  return real;
}

function loadScenarioFiles(manifest, options) {
  const files =
    options.scenarios.length > 0
      ? options.scenarios.map(file => scenarioPath(manifest, file))
      : fs
          .readdirSync(path.join(manifest.dir, manifest.scenarios))
          .filter(file => file.endsWith(".json"))
          .sort()
          .map(file => path.join(manifest.dir, manifest.scenarios, file));
  return files.map(file => {
    let raw;
    try {
      raw = JSON.parse(fs.readFileSync(file, "utf8"));
    } catch {
      throw new ScenarioError(`${path.basename(file)}: not a readable JSON file`);
    }
    try {
      return { ...validateScenario(raw), file: path.relative(ROOT, file).startsWith("..") ? file : path.relative(ROOT, file), path: file };
    } catch (error) {
      if (error instanceof ScenarioError) throw new ScenarioError(`${path.basename(file)}: ${error.message.replace(/^scenario_invalid: /, "")}`);
      throw error;
    }
  });
}

function emptyLegs() {
  return {
    schema: { status: "skipped", check: null, records: 0, enums: 0, limits: 0, shape_mismatches: 0, ledger_lines: 0, states_validated: 0 },
    model: { status: "skipped", scenarios: [], traces: 0, traces_kept: 0, states: 0, state_checks: 0 },
    differential: { status: "skipped", cases: 0, steps: 0 },
    refinement: { status: "skipped", cases: 0, steps: 0, state_checks: 0, artifacts_validated: 0 },
    mutation: { status: "skipped", cases: 0, fixture_cases: 0 },
    corpus: { status: "skipped", cases: 0 },
    faults: { status: "skipped", conflicts: 0, ambiguous: 0 },
  };
}

/** Runs one scenario: model, differential, faults and mutation legs. */
function runScenario(context, scenario, findings, coverage, legs) {
  const { plugin, setup, record, actions } = context;
  const [leftName, rightName] = Object.keys(setup.drivers);
  const seed = scenario.seed + context.options.seedOffset;
  const random = mulberry32(seed);
  const simulation = simulate(context, scenario, seed);
  for (const name of simulation.violations) {
    findings.add({ kind: "model", key: [`invariant:${name}`], detail: `invariant:${name}`, scenario, seed, extra: { log: path.join("tlc", `${scenario.name}.log`) } });
  }
  const kept = simulation.traces.filter(trace => {
    const logged = new Set(traceActions(trace.states));
    return scenario.require_actions.every(action => logged.has(action));
  });
  legs.model.scenarios.push({ name: scenario.name, seed, traces: simulation.traces.length, kept: kept.length, states: simulation.stateCount, violations: simulation.violations });
  legs.model.traces += simulation.traces.length;
  legs.model.traces_kept += kept.length;
  legs.model.states += simulation.stateCount;
  if (kept.length === 0) throw new ToolError(`scenario_empty:${scenario.name}`);
  for (const trace of kept) {
    for (const action of new Set(traceActions(trace.states))) if (action in coverage.actions) coverage.actions[action]++;
  }

  const concrete = kept.map(trace => plugin.concretize(trace.states, scenario));
  for (const item of concrete) {
    for (const step of item.case.input.steps ?? []) {
      const draw = random();
      if (draw < scenario.faults.conflict) {
        step.conflicts = 1;
        legs.faults.conflicts++;
      } else if (draw < scenario.faults.conflict + scenario.faults.ambiguous) {
        step.ambiguous = true;
        legs.faults.ambiguous++;
      }
    }
  }
  const cases = concrete.map(item => item.case);
  const states = [];
  const ledgers = [];
  const left = callDriver(leftName, setup.drivers[leftName], cases, record);
  const right = callDriver(rightName, setup.drivers[rightName], cases, record);
  legs.differential.cases += cases.length;

  concrete.forEach((item, index) => {
    const trace = kept[index];
    const steps = item.case.input.steps ?? [];
    legs.differential.steps += steps.length;
    const divergence = traceDivergence(item.case.input, left[index], right[index]);
    if (divergence) {
      findings.add({
        kind: "differential",
        key: [divergence.op, stepCode(divergence.leftResult), stepCode(divergence.rightResult)],
        detail: `${divergence.op} step ${divergence.step}`,
        scenario,
        seed,
        trace: trace.file,
        step: divergence.step,
        testCase: cutCase(item.case, divergence.step),
        results: [divergence.leftResult, divergence.rightResult],
      });
    }
    const result = left[index];
    if (result?.ok !== true) throw new ToolError(`case_rejected:${scenario.name}:${trace.file}: ${leftName} ${stepCode(result)}`);
    const results = result.value.steps;
    for (let step = 0; step < results.length; step++) {
      const outcome = results[step].ok ? (results[step].committed ? "committed" : "noop") : results[step].code;
      const op = steps[step].op;
      coverage.outcomes[op] ??= {};
      coverage.outcomes[op][outcome] = (coverage.outcomes[op][outcome] ?? 0) + 1;
      states.push(results[step].state);
    }
    if (result.value.ledger) ledgers.push(result.value.ledger);
    for (const tag of item.tags) {
      const stepResult = results[tag.step];
      const abstraction = plugin.abstract(stepResult.state, { ...item.context, results: results.slice(0, tag.step + 1) });
      const expected = trace.states[tag.state];
      legs.model.state_checks++;
      const mismatch = plugin.compare(expected, abstraction);
      if (mismatch) {
        findings.add({
          kind: "model",
          key: [tag.action, mismatch.path],
          detail: `state: ${tag.action} ${mismatch.path} is ${JSON.stringify(mismatch.impl)}, TLA+ ${JSON.stringify(mismatch.tla)}`,
          scenario,
          seed,
          trace: trace.file,
          step: tag.step,
          testCase: cutCase(item.case, tag.step),
          results: [stepResult, right[index]?.value?.steps?.[tag.step] ?? null],
          tla: { state: tag.state + 1, action: tag.action, path: mismatch.path, expected: mismatch.tla, actual: mismatch.impl, abstraction, variables: { work: expected.work, attempt: expected.attempt } },
        });
        break;
      }
    }
  });

  if (context.validator) validateData(context.validator, ledgers, states, findings, legs);

  // Mutation: replay a prefix of a final ledger plus one mutated commit.
  const pool = ledgers;
  const mutationCases = [];
  const mutationPaths = [];
  for (let count = 0; count < scenario.mutations && pool.length > 0; count++) {
    const lines = pick(random, pool)
      .split("\n")
      .filter(line => line.length > 0)
      .map(line => JSON.parse(line));
    const index = Math.floor(random() * lines.length);
    const paths = jsonPaths(lines[index]);
    const segments = pick(random, paths);
    const replacement = pick(random, REPLACEMENTS);
    mutationCases.push({ op: "replay", input: { transactions: [...lines.slice(0, index), mutate(lines[index], segments, replacement)] } });
    mutationPaths.push(segments);
  }
  const leftMutations = callDriver(leftName, setup.drivers[leftName], mutationCases, record);
  const rightMutations = callDriver(rightName, setup.drivers[rightName], mutationCases, record);
  legs.mutation.cases += mutationCases.length;
  mutationCases.forEach((testCase, index) => {
    if (canonicalJSON(leftMutations[index]) === canonicalJSON(rightMutations[index])) return;
    const key = [pathKey(mutationPaths[index]), resultCode(leftMutations[index]), resultCode(rightMutations[index])];
    findings.add({ kind: "mutation", key, detail: `replay of a commit mutated at ${key[0]}`, scenario, seed, step: index, testCase, results: [leftMutations[index], rightMutations[index]] });
  });

  if (context.manifest.refinement) {
    try {
      runRefinement(context, scenario, kept, seed, findings, legs);
    } catch (error) {
      if (error instanceof ToolError) throw new ToolError(error.message, "refinement");
      throw error;
    }
  }
}

/**
 * The first disagreement of a runtime_trace result with its TLA+ behavior, or
 * null: path "case" for a rejected case, else the plug-in's mismatch at the
 * first tagged step whose abstracted ledger differs from the TLA+ state.
 * @param {any} plugin
 * @param {{case: any, tags: {step: number, state: number, action: string}[], context: any}} item
 * @param {any} result driver result of item.case
 * @param {{states: any[]}} trace
 * @returns {{path: string, code: string, tag: any, step: number, checks: number, mismatch?: any, abstraction?: any} | null}
 */
function refinementMismatch(plugin, item, result, trace) {
  if (result?.ok !== true) return { path: "case", code: stepCode(result), tag: null, step: -1, checks: 0 };
  const steps = result.value?.steps ?? [];
  for (const [index, tag] of item.tags.entries()) {
    const step = steps[tag.step];
    if (!step) return { path: "case", code: "missing", tag: null, step: tag.step, checks: index };
    const abstraction = plugin.abstract(step.state, { ...item.context, results: steps.slice(0, tag.step + 1) });
    const mismatch = plugin.compare(trace.states[tag.state], abstraction);
    if (mismatch) return { path: mismatch.path, code: stepCode(step), tag, step: tag.step, checks: index + 1, mismatch, abstraction };
  }
  return null;
}

/** Refinement leg of one scenario: every kept behavior through the runtime of the refinement driver. */
function runRefinement(context, scenario, kept, seed, findings, legs) {
  const { plugin, setup, record, manifest } = context;
  const name = manifest.refinement;
  const names = Object.keys(setup.drivers);
  const items = kept.map(trace => plugin.concretizeRuntime(trace.states, scenario));
  const results = callDriver(
    name,
    setup.drivers[name],
    items.map(item => item.case),
    record
  );
  legs.refinement.cases += items.length;
  items.forEach((item, index) => {
    const trace = kept[index];
    const result = results[index];
    const steps = result?.ok === true ? (result.value?.steps ?? []) : [];
    legs.refinement.steps += steps.length;
    const found = refinementMismatch(plugin, item, result, trace);
    legs.refinement.state_checks += found ? found.checks : item.tags.length;
    if (found) {
      const stepResult = found.step >= 0 ? (steps[found.step] ?? null) : result;
      const { tag, mismatch } = found;
      const expected = tag ? trace.states[tag.state] : null;
      findings.add({
        kind: "refinement",
        key: tag ? [tag.action, found.path] : ["case", found.code],
        detail: tag ? `runtime: ${tag.action} ${found.path} is ${JSON.stringify(mismatch.impl)}, TLA+ ${JSON.stringify(mismatch.tla)} (step ${found.code})` : `runtime: case ${found.code}`,
        scenario,
        seed,
        trace: trace.file,
        step: found.step,
        testCase: cutCase(item.case, found.step),
        results: names.map(driver => (driver === name ? stepResult : null)),
        tla: tag ? { state: tag.state + 1, action: tag.action, path: found.path, expected: mismatch.tla, actual: mismatch.impl, abstraction: found.abstraction, variables: { work: expected.work, attempt: expected.attempt } } : null,
      });
    }
    if (!context.runtimeValidator) return;
    steps.forEach((step, stepIndex) => {
      for (const artifact of step.artifacts ?? []) {
        const validate = context.runtimeValidator(artifact.model);
        legs.refinement.artifacts_validated++;
        if (!validate(artifact.value)) {
          findings.add({ kind: "schema", key: [`data:${artifact.model}`], detail: `data:${artifact.model}`, scenario, seed, trace: trace.file, step: stepIndex, extra: { errors: validate.errors, instance: artifact.value } });
        }
      }
    });
  });
}

/** Static fixture cases compared once per run. */
function fixtureCases(manifest) {
  const dir = path.join(manifest.dir, "fixtures");
  const cases = [];
  const read = name => (fs.existsSync(path.join(dir, name)) ? JSON.parse(fs.readFileSync(path.join(dir, name), "utf8")) : null);
  const codec = read("codec.json");
  for (const entry of codec?.codec ?? []) cases.push({ label: "codec.json#codec", case: { op: "canonical", input: { text: entry.input } } });
  const canonical = read("canonical.json");
  for (const entry of canonical?.valid ?? []) cases.push({ label: "canonical.json#valid", case: { op: "canonical", input: { text: entry.input } } });
  for (const text of canonical?.invalid ?? []) cases.push({ label: "canonical.json#invalid", case: { op: "canonical", input: { text } } });
  const prefix = read("canonical-prefix.json");
  for (const [label, commits] of [
    ["commits", prefix?.commits],
    ["steering.commits", prefix?.steering?.commits],
    ["deadline.commits", prefix?.deadline?.commits],
  ]) {
    for (let length = 1; length <= (commits?.length ?? 0); length++) cases.push({ label: `canonical-prefix.json#${label}`, case: { op: "replay", input: { transactions: commits.slice(0, length) } } });
  }
  return cases;
}

function runSchemaLeg(context, findings, legs) {
  const { manifest, setup, record, moduleOut } = context;
  const [leftName, rightName] = Object.keys(setup.drivers);
  const check = manifest.typespec.check;
  record.commands.push(commandLine(check));
  const child = spawnSync(check[0], check.slice(1), { cwd: ROOT, encoding: "utf8", maxBuffer: MAX_BUFFER });
  legs.schema.check = { command: commandLine(check), exit: child.status };
  if (child.error) throw new ToolError(`typespec_check_failed: ${child.error.message}`);
  if (child.status !== 0) {
    findings.add({ kind: "schema", key: ["stale_generated"], detail: "stale_generated", extra: { output: `${child.stdout || ""}${child.stderr || ""}`.trim().slice(0, 4000) } });
  }
  const schemas = compileTypeSpec(manifest, manifest.typespec.source, path.join(moduleOut, "schema"), record);
  record.hashes.schemas = sha256Text(canonicalJSON(Object.fromEntries(schemas)));
  if (manifest.typespec.runtime) {
    const runtimeSchemas = compileTypeSpec(manifest, manifest.typespec.runtime, path.join(moduleOut, "schema-runtime"), record);
    record.hashes.runtime_schemas = sha256Text(canonicalJSON(Object.fromEntries(runtimeSchemas)));
    context.runtimeValidator = createValidator(runtimeSchemas);
  }
  const expected = expectedShapes(schemas);
  legs.schema.records = Object.keys(expected.records).length;
  legs.schema.enums = Object.keys(expected.enums).length;
  legs.schema.limits = Object.keys(expected.limits).length;
  for (const name of [leftName, rightName]) {
    const [result] = callDriver(name, setup.drivers[name], [{ op: "shapes", input: null }], record);
    const mismatches = result?.ok === true ? shapeMismatches(expected, result.value) : [{ name: "shapes", expected: "ok", actual: result }];
    legs.schema.shape_mismatches += mismatches.length;
    for (const mismatch of mismatches) {
      const detail = `shape:${mismatch.name}:${name}`;
      findings.add({ kind: "schema", key: [detail], detail, extra: { expected: mismatch.expected, actual: mismatch.actual } });
    }
  }
  return schemas;
}

/** Validates Go-produced ledger lines and step states against the emitted schemas. */
function validateData(validator, ledgers, states, findings, legs) {
  const checks = [
    ["QueueCommit", ledgers.flatMap(ledger => ledger.split("\n").filter(line => line.length > 0))],
    ["ProjectionRecord", states],
  ];
  for (const [name, texts] of checks) {
    const validate = validator(name);
    for (const text of texts) {
      const value = JSON.parse(text);
      if (name === "QueueCommit") legs.schema.ledger_lines++;
      else legs.schema.states_validated++;
      if (!validate(value)) {
        findings.add({ kind: "schema", key: [`data:${name}`], detail: `data:${name}`, extra: { errors: validate.errors, instance: value } });
        break;
      }
    }
  }
}

function runCorpus(context, findings, legs) {
  const { manifest, setup, record } = context;
  const [leftName, rightName] = Object.keys(setup.drivers);
  const dir = path.join(manifest.dir, manifest.corpus);
  if (!fs.existsSync(dir)) return;
  const stored = fs
    .readdirSync(dir)
    .filter(file => file.endsWith(".json"))
    .sort()
    .map(file => ({ file, finding: JSON.parse(fs.readFileSync(path.join(dir, file), "utf8")) }))
    .filter(entry => isObject(entry.finding.case));
  for (const entry of stored) {
    if (typeof entry.finding.signature !== "string" || !SIGNATURE_PATTERN.test(entry.finding.signature)) {
      throw new ToolError(`corpus ${entry.file}: signature must be 12 lowercase hex digits`);
    }
  }
  const cases = stored.map(entry => entry.finding.case);
  const left = callDriver(leftName, setup.drivers[leftName], cases, record);
  const right = callDriver(rightName, setup.drivers[rightName], cases, record);
  legs.corpus.cases = cases.length;
  stored.forEach((entry, index) => {
    if (canonicalJSON(left[index]) === canonicalJSON(right[index])) return;
    const finding = { ...entry.finding, corpus: path.relative(ROOT, path.join(dir, entry.file)), [leftName]: left[index], [rightName]: right[index] };
    findings.findings.set(finding.signature, finding);
    writeJSON(path.join(context.moduleOut, "findings", `${finding.signature}.json`), finding);
  });
}

function legStatus(legs, findings, errors) {
  const kindLeg = { schema: "schema", model: "model", differential: "differential", refinement: "refinement", mutation: "mutation" };
  for (const leg of Object.keys(legs)) {
    if (legs[leg].status === "skipped") continue;
    legs[leg].status = "passed";
  }
  for (const finding of findings.findings.values()) {
    const leg = finding.corpus ? "corpus" : kindLeg[finding.kind];
    if (leg && legs[leg].status !== "skipped") legs[leg].status = "findings";
  }
  for (const error of errors) if (legs[error.leg]) legs[error.leg].status = "tool_error";
}

function versionOf(argv) {
  const child = spawnSync(argv[0], argv.slice(1), { encoding: "utf8" });
  return child.status === 0 ? `${child.stdout}${child.stderr}`.trim().split("\n")[0] : null;
}

/** Runs one module and writes <out>/<module>/result.json; returns its status. */
function runModule(manifest, options, env) {
  const moduleOut = path.join(options.out, manifest.module);
  fs.rmSync(moduleOut, { recursive: true, force: true });
  fs.mkdirSync(moduleOut, { recursive: true });
  const record = { commands: [], versions: { node: process.version }, hashes: {} };
  const legs = emptyLegs();
  const actions = TRACE_ACTIONS;
  const coverage = { actions: Object.fromEntries(actions.map(action => [action, 0])), outcomes: {} };
  const result = { schema_version: 1, module: manifest.module, status: "passed", reason: null, legs, coverage, findings: [], commands: record.commands, versions: record.versions, hashes: record.hashes };
  const finish = status => {
    result.status = status;
    writeJSON(path.join(moduleOut, "result.json"), result);
    return status;
  };

  const setup = checkSetup(manifest, env);
  result.drivers = setup.drivers;
  if (setup.reasons.length > 0) {
    result.reason = setup.reasons[0];
    result.reasons = setup.reasons;
    return finish("setup_incomplete");
  }
  record.versions.java = setup.javaVersion;
  record.versions.tsp = versionOf([path.join(OTEL, "node_modules/.bin/tsp"), "--version"]);
  record.hashes.tla2tools = setup.jarSha256;
  const sources = [manifest.typespec.source, manifest.typespec.runtime].filter(Boolean).map(file => path.join(manifest.dir, file));
  for (const file of [manifest.file, path.join(manifest.dir, manifest.tla.spec), path.join(manifest.dir, manifest.tla.trace), ...sources, path.join(manifest.dir, manifest.plugin)]) {
    record.hashes[path.relative(ROOT, file)] = sha256File(file);
  }
  for (const [name, argv] of Object.entries(setup.drivers)) {
    for (const arg of argv) {
      const file = path.resolve(ROOT, arg);
      if ((arg.includes("/") || /\.(c|m)?js$/.test(arg)) && fs.existsSync(file) && fs.statSync(file).isFile()) record.hashes[`driver:${name}:${arg}`] = sha256File(file);
    }
  }

  const plugin = require(path.join(manifest.dir, manifest.plugin));
  const findings = newFindings({ manifest, options, moduleOut, setup });
  const context = { manifest, options, setup, record, moduleOut, plugin, actions, validator: null, runtimeValidator: null };
  const errors = [];
  const guard = (leg, fn) => {
    try {
      if (legs[leg].status === "skipped") legs[leg].status = "running";
      return fn();
    } catch (error) {
      if (!(error instanceof ToolError) && !(error instanceof ScenarioError)) throw error;
      const failed = error instanceof ToolError && error.leg ? error.leg : /^(driver_failed|case_rejected)/.test(error.message) && leg === "model" ? "differential" : leg;
      errors.push({ leg: failed, reason: error.message });
      return undefined;
    }
  };

  const schemas = guard("schema", () => runSchemaLeg(context, findings, legs));
  if (schemas) context.validator = guard("schema", () => createValidator(schemas)) ?? null;
  let scenarios = [];
  guard("model", () => {
    scenarios = loadScenarioFiles(manifest, options);
    const names = new Set();
    for (const scenario of scenarios) {
      if (names.has(scenario.name)) throw new ScenarioError(`duplicate scenario name ${scenario.name}`);
      names.add(scenario.name);
      record.hashes[`scenario:${scenario.file}`] = sha256File(scenario.path);
    }
  });
  for (const leg of ["differential", "mutation", ...(manifest.refinement ? ["refinement"] : [])]) legs[leg].status = "running";
  if (scenarios.some(scenario => scenario.faults.conflict > 0 || scenario.faults.ambiguous > 0)) legs.faults.status = "running";
  for (const scenario of scenarios) {
    guard("model", () => runScenario(context, scenario, findings, coverage, legs));
  }
  guard("mutation", () => {
    const [leftName, rightName] = Object.keys(setup.drivers);
    const fixtures = fixtureCases(manifest);
    const cases = fixtures.map(entry => entry.case);
    const left = callDriver(leftName, setup.drivers[leftName], cases, record);
    const right = callDriver(rightName, setup.drivers[rightName], cases, record);
    legs.mutation.fixture_cases = cases.length;
    fixtures.forEach((entry, index) => {
      if (canonicalJSON(left[index]) === canonicalJSON(right[index])) return;
      const key = [entry.label, resultCode(left[index]), resultCode(right[index])];
      findings.add({ kind: "mutation", key, detail: `fixture ${entry.label}`, step: index, testCase: entry.case, results: [left[index], right[index]] });
    });
  });
  if (options.scenarios.length === 0) {
    legs.corpus.status = "running";
    guard("corpus", () => runCorpus(context, findings, legs));
  }

  legStatus(legs, findings, errors);
  result.findings = [...findings.findings.keys()];
  if (errors.length > 0) {
    result.reason = errors[0].reason;
    result.errors = errors;
    return finish("tool_error");
  }
  return finish(result.findings.length > 0 ? "findings" : "passed");
}

function run(options, env) {
  if (!options.out || !path.isAbsolute(options.out)) throw new Error("run needs --out <absolute directory>");
  if (options.all === Boolean(options.module)) throw new Error("run needs exactly one of --all and --module <name>");
  let files;
  if (options.all) files = manifestPaths();
  else {
    if (!/^[a-z0-9][a-z0-9-]*$/.test(options.module)) throw new Error("--module must name a specs/<module> directory");
    files = [path.join(ROOT, "specs", options.module, "triangulation.json")];
    if (!fs.existsSync(files[0])) throw new Error(`no manifest ${path.relative(ROOT, files[0])}`);
  }
  if (options.all && options.scenarios.length > 0) throw new Error("--scenario needs --module");
  let exit = 0;
  for (const file of files) {
    const manifest = loadManifest(file);
    const status = runModule(manifest, options, env);
    const code = status === "passed" ? 0 : status === "findings" ? 1 : 2;
    exit = Math.max(exit, code);
    process.stdout.write(`${manifest.module}: ${status} (${path.join(options.out, manifest.module, "result.json")})\n`);
  }
  return exit;
}

// ---------------------------------------------------------------------------
// recent

function ghAPI(endpoint, env) {
  const child = spawnSync("gh", ["api", endpoint], { encoding: "utf8", env, maxBuffer: MAX_BUFFER });
  if (child.status !== 0) throw new Error(`gh api ${endpoint}: ${(child.stderr || "").trim()}`);
  return JSON.parse(child.stdout);
}

/** Actions whose implementation files a changed path touches. */
function touchedActions(manifest, files) {
  const touched = new Set();
  for (const [action, stems] of Object.entries(manifest.actions ?? {})) {
    if (files.some(file => stems.some(stem => file.includes(`/${stem}.go`) || file.includes(`work_queue_${stem}.cjs`)))) touched.add(action);
  }
  return [...touched].sort();
}

function recent(options, env) {
  if (!options.out) throw new Error("recent needs --out <file>");
  const repo = env.GITHUB_REPOSITORY;
  if (!repo) throw new Error("GITHUB_REPOSITORY is not set");
  const head = env.GITHUB_SHA || spawnSync("git", ["rev-parse", "HEAD"], { cwd: ROOT, encoding: "utf8" }).stdout.trim();
  const since = new Date(Date.now() - 24 * 60 * 60 * 1000).toISOString();
  const older = ghAPI(`repos/${repo}/commits?sha=${head}&until=${encodeURIComponent(since)}&per_page=1`, env);
  const base = Array.isArray(older) && older.length > 0 ? older[0].sha : null;
  const output = { since, base, head, modules: {} };
  let changed = [];
  let commits = [];
  if (base) {
    const comparison = ghAPI(`repos/${repo}/compare/${base}...${head}`, env);
    changed = (comparison.files ?? []).map(file => file.filename);
    commits = (comparison.commits ?? []).map(commit => commit.sha);
  }
  const commitFiles = new Map();
  for (const file of manifestPaths()) {
    const manifest = loadManifest(file);
    const watched = name => manifest.watch.some(prefix => name.startsWith(prefix));
    const files = changed.filter(watched).sort();
    const moduleCommits = [];
    if (files.length > 0) {
      for (const sha of commits.slice(-100)) {
        if (!commitFiles.has(sha)) {
          const detail = ghAPI(`repos/${repo}/commits/${sha}`, env);
          commitFiles.set(sha, { message: detail.commit?.message ?? "", files: (detail.files ?? []).map(entry => entry.filename) });
        }
        const entry = commitFiles.get(sha);
        if (entry.files.some(watched)) moduleCommits.push({ sha, message: entry.message });
      }
    }
    output.modules[manifest.module] = { files, commits: moduleCommits, touched_actions: touchedActions(manifest, files) };
  }
  writeJSON(path.resolve(options.out), output);
  return 0;
}

function main(argv, env) {
  let options;
  try {
    options = parseArgs(argv);
    if (options.command === "run") return run(options, env);
    if (options.command === "recent") return recent(options, env);
    throw new Error("usage: spec_triangulation.cjs run (--all | --module <name>) --out <abs dir> [--scenario <file>]… [--seed-offset <int>] | recent --out <file>");
  } catch (error) {
    process.stderr.write(`${error.message}\n`);
    return 2;
  }
}

if (require.main === module) {
  process.exitCode = main(process.argv.slice(2), process.env);
}

module.exports = { parseTlaValue, parseTrace, validateScenario, signature, mulberry32, canonicalJSON, shapeMismatches, expectedShapes, traceDivergence, refinementMismatch, jsonPaths, mutate, touchedActions, ScenarioError, TRACE_ACTIONS };
