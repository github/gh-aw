// @ts-check
"use strict";

// Differential scenario runner (Go runGoScenario of pkg/workqueue/scenario_test.go):
// runs scripted steps of the work queue runtime in process against a fake
// GitHub and reports each step's observable effects {exit, outputs, summary,
// files, ledger, api_writes} as canonical JSON, equal to the goldens
// specs/work-queue/fixtures/golden/scenario/<name>.jsonl.

const { randomUUID } = require("node:crypto");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const { canonicalValue, goJSON, marshalJSON } = require("./work_queue_codec.cjs");
const { DEFAULT_BRANCH } = require("./work_queue_schema.cjs");
const { createFakeGitHub } = require("./work_queue_fake_github.test_helpers.cjs");

/**
 * @typedef {{
 *   entry: string,
 *   args?: string[],
 *   options?: Record<string, any>,
 *   now?: number,
 *   env?: Record<string, string>,
 *   event?: Record<string, any>,
 *   files?: Record<string, string>,
 * }} ScenarioStep
 * @typedef {{ledger?: string, policy?: unknown, github?: Record<string, any>, steps: ScenarioStep[]}} Scenario
 * @typedef {ReturnType<typeof createFakeGitHub>} FakeGitHub
 * @typedef {ReturnType<typeof createFakeCore>} FakeCore
 * @typedef {{
 *   fake: FakeGitHub,
 *   core: FakeCore,
 *   context: GitHubContext,
 *   env: NodeJS.ProcessEnv,
 *   now: () => number,
 *   newUUID: () => string,
 *   runtime: () => any,
 * }} EntryScope
 * @typedef {(step: ScenarioStep, scope: EntryScope) => Promise<void>} ScenarioEntry
 */

const SCENARIO_REPOSITORY = "owner/repo";
/** Host variables a step keeps besides its scenario environment. */
const HOST_ENV = /^(PATH|HOME|TMPDIR|TMP|TEMP|TZ|LANG|SystemRoot|NODE_.*|VITEST.*|__VITEST.*)$/;
const GO_ESCAPED = /[<>&\u2028\u2029]/g;

/**
 * JSON of a generic value as Go json.Marshal writes it: keys sorted, <, >, &,
 * U+2028 and U+2029 escaped.
 * @param {unknown} value
 * @returns {string}
 */
function goMarshal(value) {
  return marshalJSON(value).replace(GO_ESCAPED, char => `\\u${char.charCodeAt(0).toString(16).padStart(4, "0")}`);
}

/**
 * The seeded UUID sequence a step draws from.
 * @returns {string[]}
 */
function scenarioUUIDs() {
  return Array.from({ length: 64 }, (_, index) => `00000000-0000-4000-8000-${"0".repeat(10)}${String.fromCharCode(97 + Math.floor(index / 26))}${String.fromCharCode(97 + (index % 26))}`);
}

/**
 * The base job environment of a step in dir.
 * @param {unknown} policy
 * @param {ScenarioStep} step
 * @param {string} dir
 * @returns {Record<string, string>}
 */
function scenarioEnv(policy, step, dir) {
  /** @type {Record<string, string>} */
  const env = {
    GITHUB_REPOSITORY: SCENARIO_REPOSITORY,
    GITHUB_SERVER_URL: "https://github.com",
    GITHUB_API_URL: "https://api.github.com",
    GITHUB_RUN_ID: "100",
    GITHUB_RUN_ATTEMPT: "1",
    GITHUB_WORKFLOW_REF: `${SCENARIO_REPOSITORY}/.github/workflows/scenario.yml@refs/heads/main`,
    GITHUB_SHA: "c".repeat(40),
    GITHUB_REF: "refs/heads/main",
    GITHUB_TOKEN: "scenario-token",
    RUNNER_TEMP: path.join(dir, "runner"),
    GITHUB_OUTPUT: path.join(dir, ".output"),
    GITHUB_STEP_SUMMARY: path.join(dir, ".summary"),
    GITHUB_ENV: path.join(dir, ".env"),
    GITHUB_EVENT_PATH: path.join(dir, ".event.json"),
  };
  if (policy !== undefined && policy !== null) {
    env.GH_AW_WORK_QUEUE_POLICY = goMarshal(policy);
  }
  for (const [key, value] of Object.entries(step.env ?? {})) {
    env[key] = value.replaceAll("$DIR", dir);
  }
  return env;
}

/**
 * Writes the step's event and files and truncates the command files so the
 * report holds only this step's outputs.
 * @param {ScenarioStep} step
 * @param {string} dir
 */
function prepareScenarioStep(step, dir) {
  fs.mkdirSync(path.join(dir, "runner"), { recursive: true });
  fs.writeFileSync(path.join(dir, ".event.json"), goMarshal(step.event ?? {}));
  for (const name of [".output", ".summary", ".env"]) {
    fs.writeFileSync(path.join(dir, name), "");
  }
  for (const [name, content] of Object.entries(step.files ?? {})) {
    const file = path.join(dir, ...name.split("/"));
    fs.mkdirSync(path.dirname(file), { recursive: true });
    fs.writeFileSync(file, content.replaceAll("$DIR", dir));
  }
}

/**
 * Parses name<<DELIMITER heredoc and name=value records of GITHUB_OUTPUT.
 * @param {string} data
 * @returns {Record<string, string>}
 */
function parseCommandFile(data) {
  /** @type {Record<string, string>} */
  const values = {};
  const lines = data.split("\n");
  for (let index = 0; index < lines.length; index++) {
    const heredoc = lines[index].indexOf("<<");
    if (heredoc < 0) {
      const equals = lines[index].indexOf("=");
      if (equals >= 0) {
        values[lines[index].slice(0, equals)] = lines[index].slice(equals + 1);
      }
      continue;
    }
    const name = lines[index].slice(0, heredoc);
    const delimiter = lines[index].slice(heredoc + 2);
    const value = [];
    for (index++; index < lines.length && lines[index] !== delimiter; index++) {
      value.push(lines[index]);
    }
    values[name] = value.join("\n");
  }
  return values;
}

/**
 * Every regular file under dir whose name does not start with ".", by slash path.
 * @param {string} dir
 * @param {string} [prefix]
 * @param {Record<string, string>} [files]
 * @returns {Record<string, string>}
 */
function readFiles(dir, prefix = "", files = {}) {
  for (const entry of fs.readdirSync(path.join(dir, prefix), { withFileTypes: true })) {
    const name = prefix === "" ? entry.name : `${prefix}/${entry.name}`;
    if (entry.isDirectory()) {
      readFiles(dir, name, files);
    } else if (!entry.name.startsWith(".")) {
      files[name] = fs.readFileSync(path.join(dir, name), "utf8");
    }
  }
  return files;
}

/**
 * A step's observable effects as canonical JSON; consumes the fake's write log.
 * @param {FakeGitHub} fake
 * @param {string} dir
 * @param {number} exit
 * @returns {string}
 */
function collectScenarioReport(fake, dir, exit) {
  const outputs = parseCommandFile(fs.readFileSync(path.join(dir, ".output"), "utf8"));
  for (const [name, value] of Object.entries(outputs)) {
    outputs[name] = value.replaceAll(dir, "$DIR");
  }
  const files = readFiles(dir);
  for (const [name, value] of Object.entries(files)) {
    files[name] = value.replaceAll(dir, "$DIR");
  }
  return canonicalValue({
    exit,
    outputs,
    summary: fs.readFileSync(path.join(dir, ".summary"), "utf8").replaceAll(dir, "$DIR"),
    files,
    ledger: fake.ledger(),
    api_writes: fake.writes.splice(0),
  });
}

/**
 * A command value as @actions/core writes it.
 * @param {unknown} value
 * @returns {string}
 */
function toCommandValue(value) {
  if (value === null || value === undefined) {
    return "";
  }
  return typeof value === "string" || value instanceof String ? String(value) : JSON.stringify(value);
}

/**
 * Appends a key-value record to the GITHUB_<command> file (@actions/core file commands).
 * @param {string} command
 * @param {string} key
 * @param {unknown} value
 */
function issueFileCommand(command, key, value) {
  const file = process.env[`GITHUB_${command}`];
  if (!file) {
    throw new Error(`Unable to find environment variable for file command ${command}`);
  }
  const delimiter = `ghadelimiter_${randomUUID()}`;
  fs.appendFileSync(file, `${key}<<${delimiter}${os.EOL}${toCommandValue(value)}${os.EOL}${delimiter}${os.EOL}`, "utf8");
}

/** The job summary builder of @actions/core, writing GITHUB_STEP_SUMMARY. */
class Summary {
  constructor() {
    this._buffer = "";
  }

  /**
   * @param {string} tag
   * @param {string | null} content
   * @param {Record<string, string>} [attrs]
   */
  wrap(tag, content, attrs = {}) {
    const html = Object.entries(attrs)
      .map(([key, value]) => ` ${key}="${value}"`)
      .join("");
    return content ? `<${tag}${html}>${content}</${tag}>` : `<${tag}${html}>`;
  }

  /** @param {{overwrite?: boolean}} [options] */
  async write(options) {
    const file = process.env.GITHUB_STEP_SUMMARY;
    if (!file) {
      throw new Error("Unable to find environment variable for $GITHUB_STEP_SUMMARY. Check if your runtime environment supports job summaries.");
    }
    (options?.overwrite ? fs.writeFileSync : fs.appendFileSync)(file, this._buffer, "utf8");
    return this.emptyBuffer();
  }

  async clear() {
    return this.emptyBuffer().write({ overwrite: true });
  }

  stringify() {
    return this._buffer;
  }

  isEmptyBuffer() {
    return this._buffer.length === 0;
  }

  emptyBuffer() {
    this._buffer = "";
    return this;
  }

  /**
   * @param {string} text
   * @param {boolean} [addEOL]
   * @returns {this}
   */
  addRaw(text, addEOL = false) {
    this._buffer += text;
    return addEOL ? this.addEOL() : this;
  }

  addEOL() {
    return this.addRaw(os.EOL);
  }

  /**
   * @param {string} code
   * @param {string} [lang]
   */
  addCodeBlock(code, lang) {
    return this.addRaw(this.wrap("pre", this.wrap("code", code), lang ? { lang } : {})).addEOL();
  }

  /**
   * @param {string[]} items
   * @param {boolean} [ordered]
   */
  addList(items, ordered = false) {
    return this.addRaw(this.wrap(ordered ? "ol" : "ul", items.map(item => this.wrap("li", item)).join(""))).addEOL();
  }

  /** @param {Array<Array<string | {data: string, header?: boolean, colspan?: string, rowspan?: string}>>} rows */
  addTable(rows) {
    const body = rows
      .map(row =>
        this.wrap(
          "tr",
          row
            .map(cell => {
              if (typeof cell === "string") {
                return this.wrap("td", cell);
              }
              const { header, data, colspan, rowspan } = cell;
              return this.wrap(header ? "th" : "td", data, { ...(colspan && { colspan }), ...(rowspan && { rowspan }) });
            })
            .join("")
        )
      )
      .join("");
    return this.addRaw(this.wrap("table", body)).addEOL();
  }

  /**
   * @param {string} label
   * @param {string} content
   */
  addDetails(label, content) {
    return this.addRaw(this.wrap("details", this.wrap("summary", label) + content)).addEOL();
  }

  /**
   * @param {string} src
   * @param {string} alt
   * @param {{width?: string, height?: string}} [options]
   */
  addImage(src, alt, options) {
    const { width, height } = options || {};
    return this.addRaw(this.wrap("img", null, { src, alt, ...(width && { width }), ...(height && { height }) })).addEOL();
  }

  /**
   * @param {string} text
   * @param {number | string} [level]
   */
  addHeading(text, level) {
    const tag = `h${level}`;
    return this.addRaw(this.wrap(["h1", "h2", "h3", "h4", "h5", "h6"].includes(tag) ? tag : "h1", text)).addEOL();
  }

  addSeparator() {
    return this.addRaw(this.wrap("hr", null)).addEOL();
  }

  addBreak() {
    return this.addRaw(this.wrap("br", null)).addEOL();
  }

  /**
   * @param {string} text
   * @param {string} [cite]
   */
  addQuote(text, cite) {
    return this.addRaw(this.wrap("blockquote", text, cite ? { cite } : {})).addEOL();
  }

  /**
   * @param {string} text
   * @param {string} href
   */
  addLink(text, href) {
    return this.addRaw(this.wrap("a", text, { href })).addEOL();
  }
}

/**
 * A recording @actions/core: outputs, exported variables and the summary go to
 * the GITHUB_OUTPUT/GITHUB_ENV/GITHUB_STEP_SUMMARY files in the file-command
 * format; log lines and failures are recorded in `records`.
 */
function createFakeCore() {
  /** @type {{info: string[], warning: string[], error: string[], notice: string[], debug: string[], failed: string[], secrets: string[]}} */
  const records = { info: [], warning: [], error: [], notice: [], debug: [], failed: [], secrets: [] };
  /** @param {unknown} message */
  const text = message => (message instanceof Error ? message.toString() : String(message));
  /**
   * @param {string} name
   * @param {{required?: boolean, trimWhitespace?: boolean}} [options]
   */
  const getInput = (name, options) => {
    const value = process.env[`INPUT_${name.replace(/ /g, "_").toUpperCase()}`] || "";
    if (options?.required && !value) {
      throw new Error(`Input required and not supplied: ${name}`);
    }
    return options?.trimWhitespace === false ? value : value.trim();
  };
  return {
    records,
    summary: new Summary(),
    /**
     * @param {string} name
     * @param {unknown} value
     */
    setOutput(name, value) {
      issueFileCommand("OUTPUT", name, value);
    },
    /**
     * @param {string} name
     * @param {unknown} value
     */
    exportVariable(name, value) {
      process.env[name] = toCommandValue(value);
      issueFileCommand("ENV", name, value);
    },
    /** @param {string | Error} message */
    setFailed(message) {
      records.failed.push(text(message));
      records.error.push(text(message));
    },
    /** @param {string} message */
    info(message) {
      records.info.push(text(message));
    },
    /** @param {string | Error} message */
    warning(message) {
      records.warning.push(text(message));
    },
    /** @param {string | Error} message */
    error(message) {
      records.error.push(text(message));
    },
    /** @param {string | Error} message */
    notice(message) {
      records.notice.push(text(message));
    },
    /** @param {string} message */
    debug(message) {
      records.debug.push(text(message));
    },
    isDebug: () => false,
    /** @param {string} secret */
    setSecret(secret) {
      records.secrets.push(secret);
    },
    getInput,
    /** @param {string} name */
    getBooleanInput(name) {
      const value = getInput(name);
      if (["true", "True", "TRUE"].includes(value)) {
        return true;
      }
      if (["false", "False", "FALSE"].includes(value)) {
        return false;
      }
      throw new TypeError(`Input does not meet YAML 1.2 "Core Schema" specification: ${name}`);
    },
    /** @param {string} name */
    getMultilineInput(name) {
      return getInput(name)
        .split("\n")
        .filter(line => line !== "");
    },
    /** @param {string} name */
    startGroup(name) {
      records.info.push(name);
    },
    endGroup() {},
    /**
     * @template T
     * @param {string} name
     * @param {() => Promise<T>} fn
     * @returns {Promise<T>}
     */
    async group(name, fn) {
      records.info.push(name);
      return fn();
    },
    /** @param {string} entry */
    addPath(entry) {
      process.env.PATH = `${entry}${path.delimiter}${process.env.PATH ?? ""}`;
    },
    /**
     * @param {string} name
     * @param {unknown} value
     */
    saveState(name, value) {
      process.env[`STATE_${name}`] = toCommandValue(value);
    },
    /** @param {string} name */
    getState(name) {
      return process.env[`STATE_${name}`] || "";
    },
  };
}

/** The workflow context of @actions/github, read from the environment and event file. */
class GitHubContext {
  /** @param {NodeJS.ProcessEnv} env */
  constructor(env) {
    this.env = env;
    /** @type {Record<string, any>} */
    this.payload = {};
    if (env.GITHUB_EVENT_PATH && fs.existsSync(env.GITHUB_EVENT_PATH)) {
      this.payload = JSON.parse(fs.readFileSync(env.GITHUB_EVENT_PATH, "utf8"));
    }
    this.eventName = env.GITHUB_EVENT_NAME;
    this.sha = env.GITHUB_SHA;
    this.ref = env.GITHUB_REF;
    this.workflow = env.GITHUB_WORKFLOW;
    this.action = env.GITHUB_ACTION;
    this.actor = env.GITHUB_ACTOR;
    this.job = env.GITHUB_JOB;
    this.runAttempt = Number.parseInt(env.GITHUB_RUN_ATTEMPT ?? "", 10);
    this.runNumber = Number.parseInt(env.GITHUB_RUN_NUMBER ?? "", 10);
    this.runId = Number.parseInt(env.GITHUB_RUN_ID ?? "", 10);
    this.apiUrl = env.GITHUB_API_URL ?? "https://api.github.com";
    this.serverUrl = env.GITHUB_SERVER_URL ?? "https://github.com";
    this.graphqlUrl = env.GITHUB_GRAPHQL_URL ?? "https://api.github.com/graphql";
  }

  get issue() {
    const payload = this.payload;
    return { ...this.repo, number: (payload.issue || payload.pull_request || payload).number };
  }

  get repo() {
    if (this.env.GITHUB_REPOSITORY) {
      const [owner, repo] = this.env.GITHUB_REPOSITORY.split("/");
      return { owner, repo };
    }
    if (this.payload.repository) {
      return { owner: this.payload.repository.owner.login, repo: this.payload.repository.name };
    }
    throw new Error("context.repo requires a GITHUB_REPOSITORY environment variable like 'owner/repo'");
  }
}

/** Step options by Go flag; booleans take no value. */
const STEP_FLAGS = Object.freeze({
  "require-assignment": { option: "requireAssignment", boolean: true },
  "project-issues": { option: "projectIssues", boolean: true },
  snapshot: { option: "snapshot", boolean: false },
  "visible-work-ids-file": { option: "visibleWorkIdsFile", boolean: false },
});

/**
 * The main options of a step's Go flags; an unknown flag becomes its
 * lowerCamel option, which main rejects.
 * @param {string[]} args
 * @returns {Record<string, string | boolean>}
 */
function stepOptions(args) {
  /** @type {Record<string, string | boolean>} */
  const options = {};
  for (let index = 0; index < args.length; index++) {
    const match = /^--?([^=]+)(?:=(.*))?$/s.exec(args[index]);
    if (!match) {
      throw new Error(`unexpected work queue step argument "${args[index]}"`);
    }
    const [, flag, inline] = match;
    const known = /** @type {Record<string, {option: string, boolean: boolean}>} */ STEP_FLAGS[flag];
    const option = known ? known.option : flag.replace(/-([a-z])/g, (_, char) => char.toUpperCase());
    if (known?.boolean) {
      options[option] = inline === undefined ? true : inline === "true";
    } else if (inline !== undefined) {
      options[option] = inline;
    } else if (index + 1 < args.length) {
      options[option] = args[++index];
    } else {
      throw new Error(`flag needs an argument: --${flag}`);
    }
  }
  return options;
}

/**
 * Step options with $DIR replaced by the step directory, the parent of RUNNER_TEMP (Go claimDirOptions).
 * @param {NodeJS.ProcessEnv} env
 * @param {Record<string, any>} options
 * @returns {Record<string, any>}
 */
function claimDirOptions(env, options) {
  return JSON.parse(JSON.stringify(options).replaceAll("$DIR", JSON.stringify(path.dirname(env.RUNNER_TEMP ?? "")).slice(1, -1)));
}

/**
 * A Claim library failure as the Go scenario reports it: {ok: false, code, message, state?, suppressed?}.
 * @param {unknown} error
 * @returns {Record<string, any>}
 */
function claimScenarioFailure(error) {
  const { errorCode } = require("./work_queue_codec.cjs");
  const { httpStatus } = require("./work_queue_runtime.cjs");
  const { ClaimDeniedError } = require("./work_queue_claim.cjs");
  const status = httpStatus(error);
  /** @type {Record<string, any>} */
  const result = { ok: false, code: errorCode(error) || null, message: status ? `HTTP ${status}` : error instanceof Error ? error.message : String(error) };
  if (error instanceof ClaimDeniedError) {
    Object.assign(result, { state: error.state, suppressed: error.suppressed });
  }
  return result;
}

/**
 * Runs fn(execution, options) in the snapshot Claim's execution, publishing
 * output "result" and appending the recorded effects (Go runClaimScenario).
 * @param {ScenarioStep} step
 * @param {EntryScope} scope
 * @param {(execution: any, options: Record<string, any>) => Promise<Record<string, any>>} fn
 */
async function runClaimScenario(step, scope, fn) {
  const claim = require("./work_queue_claim.cjs");
  const options = claimDirOptions(scope.env, step.options ?? {});
  const runtime = scope.runtime();
  const { payload, present } = claim.runEventPayload(runtime);
  const claimScope = claim.readClaimScopeContext(runtime, payload, present);
  const execution = claim.newClaimExecution(runtime, claimScope?.assignment, runtime.github("queue"));
  execution.staged = options.staged === true;
  execution.outputType = typeof options.output_type === "string" ? options.output_type : "";
  scope.core.setOutput("result", canonicalValue(await fn(execution, options)));
  claim.appendClaimEffects(execution.effectRecords(), claim.effectsFilePath(runtime.env));
}

/**
 * Scenario entries that are not runtime steps; component tests may add theirs.
 * @type {Record<string, ScenarioEntry>}
 */
const SCENARIO_ENTRIES = {
  async claim_authorize(step, scope) {
    await runClaimScenario(step, scope, async (execution, options) => {
      const authorization = { effect: options.effect === true, resource: options.resource, hasResource: Object.hasOwn(options, "resource"), requireCompletion: options.require_completion !== false };
      try {
        const { normalized, proof } = await execution.authorize(options.message, authorization);
        return { ok: true, message: normalized, proof };
      } catch (error) {
        return { ...claimScenarioFailure(error), proof: /** @type {any} */ error?.proof ?? null };
      }
    });
  },
  async claim_effect(step, scope) {
    await runClaimScenario(step, scope, async (execution, options) => {
      const { graphCall, restCall } = require("./work_queue_effects.cjs");
      execution.targetRepository = typeof options.target_repository === "string" ? options.target_repository : "";
      const { graphql, go } = options;
      const run = () => (graphql !== null && typeof graphql === "object" && !Array.isArray(graphql) ? graphCall(execution, graphql.query, graphql.variables) : restCall(execution, go.names, go.method, go.template, go.params));
      try {
        const value = Array.isArray(options.resources) ? await execution.withResourceEffects(options.resources, options.operations, run) : await run();
        return { ok: true, value: value ?? null };
      } catch (error) {
        return claimScenarioFailure(error);
      }
    });
  },
  async effect_execute(step, scope) {
    await runClaimScenario(step, scope, async (execution, options) => {
      const { executeClaimEffect } = require("./work_queue_effects.cjs");
      const object = (/** @type {unknown} */ value) => (value !== null && typeof value === "object" && !Array.isArray(value) ? value : null);
      const effect = { kind: options.kind, adapter: options.adapter ?? null, config: object(options.config) ?? {}, message: object(options.message), staged: false };
      try {
        return { ok: true, value: await executeClaimEffect(execution, effect) };
      } catch (error) {
        return claimScenarioFailure(error);
      }
    });
  },
  async operator_submit_work(step, { fake, core, env, now }) {
    const { openQueue } = require("./work_queue.cjs");
    const { actor, work = {} } = step.options ?? {};
    const queue = openQueue({ store: fake.store(), repository: env.GITHUB_REPOSITORY ?? "", branch: DEFAULT_BRANCH, actor, now });
    /** @type {import("./work_queue_plan.cjs").NewWorkRequest} */
    const request = { payload: goMarshal(work.payload ?? null), node_key: work.node_key ?? "", pool: work.pool ?? "", priority: work.priority ?? 0, worker_profile: work.worker_profile ?? "" };
    if (typeof work.graph_id === "string") {
      request.graph_id = work.graph_id;
    }
    const publication = await queue.submitWork(request);
    const { committed, recovered, head, request_id, commit_id, operations, work_ids } = publication;
    core.setOutput("publication", goJSON({ committed, recovered, head, request_id, commit_id, operations, work_ids }));
  },
  async operator_read(_step, { fake, core, env, now }) {
    const { openQueue } = require("./work_queue.cjs");
    const { serializeProjection } = require("./work_queue_checkpoint.cjs");
    const queue = openQueue({ store: fake.store(), repository: env.GITHUB_REPOSITORY ?? "", branch: DEFAULT_BRANCH, actor: {}, now });
    const { state } = await queue.read();
    core.setOutput("projection", serializeProjection(state));
  },
  // pkg/workqueue/scenario_issues_test.go: one projection pass with the queue token.
  async project_issues(_step, { core, runtime }) {
    const { projectQueueIssues } = require("./work_queue_issues.cjs");
    const scope = runtime();
    core.setOutput("projection", JSON.stringify(await projectQueueIssues(scope, scope.github("queue"), scope.policy(), null)));
  },
};

/**
 * Replaces process.env with the host variables of HOST_ENV plus env; returns the previous environment.
 * @param {Record<string, string>} env
 * @returns {Record<string, string | undefined>}
 */
function replaceProcessEnv(env) {
  const saved = { ...process.env };
  for (const key of Object.keys(process.env)) {
    if (!HOST_ENV.test(key)) {
      delete process.env[key];
    }
  }
  Object.assign(process.env, env);
  return saved;
}

/** @param {Record<string, string | undefined>} saved */
function restoreProcessEnv(saved) {
  for (const key of Object.keys(process.env)) {
    if (!(key in saved)) {
      delete process.env[key];
    }
  }
  Object.assign(process.env, saved);
}

/**
 * A Date whose clock reads now (argument-free construction and Date.now).
 * @param {DateConstructor} RealDate
 * @param {() => number} now
 * @returns {DateConstructor}
 */
function fixedDate(RealDate, now) {
  class FixedDate extends RealDate {
    /** @param {any[]} args */
    constructor(...args) {
      if (args.length === 0) {
        super(now());
      } else {
        // @ts-ignore spread of Date constructor arguments
        super(...args);
      }
    }

    static now() {
      return now();
    }
  }
  /** @type {any} */
  const fixed = FixedDate;
  return fixed;
}

/**
 * Runs one scenario step in dir against fake and returns its canonical report.
 * The step sees the scenario environment as process.env, a recording core, the
 * environment's workflow context and the fake's getOctokit as globals, the
 * step's clock as Date and its seeded UUID sequence; all are restored after.
 * Runtime steps run main(<entry with "-" for "_">, <options of args>, runtime)
 * of work_queue_step.cjs; other entries come from SCENARIO_ENTRIES.
 * @param {FakeGitHub} fake
 * @param {ScenarioStep} step
 * @param {{dir: string, policy?: unknown}} context
 * @returns {Promise<string>}
 */
async function runScenarioStep(fake, step, { dir, policy }) {
  prepareScenarioStep(step, dir);
  const uuids = scenarioUUIDs();
  const stepNow = step.now ?? 0;
  const now = () => stepNow;
  const newUUID = () => {
    const id = uuids.shift();
    if (id === undefined) {
      throw new Error("scenario UUID sequence exhausted");
    }
    return id;
  };
  /** @type {any} */
  const globals = global;
  const saved = { core: globals.core, context: globals.context, github: globals.github, getOctokit: globals.getOctokit, Date: globals.Date };
  const savedEnv = replaceProcessEnv(scenarioEnv(policy, step, dir));
  const core = createFakeCore();
  const context = new GitHubContext(process.env);
  globals.core = core;
  globals.context = context;
  globals.github = fake.client;
  globals.getOctokit = fake.getOctokit;
  globals.Date = fixedDate(saved.Date, now);
  /** @type {any} */
  let runtime;
  /** @type {EntryScope} */
  const scope = {
    fake,
    core,
    context,
    env: process.env,
    now,
    newUUID,
    runtime() {
      if (!runtime) {
        const { createRuntime } = require("./work_queue_runtime.cjs");
        runtime = createRuntime({ core, context, getOctokit: fake.getOctokit, env: process.env, now, newUUID, openStore: () => fake.store() });
      }
      return runtime;
    },
  };
  let exit = 1;
  try {
    const entry = Object.hasOwn(SCENARIO_ENTRIES, step.entry) ? SCENARIO_ENTRIES[step.entry] : undefined;
    if (entry) {
      await entry(step, scope);
      exit = 0;
    } else {
      const { main } = require("./work_queue_step.cjs");
      exit = await main(step.entry.replaceAll("_", "-"), stepOptions(step.args ?? []), scope.runtime());
    }
  } catch (error) {
    core.records.error.push(error instanceof Error ? error.message : String(error));
    exit = 1;
  } finally {
    globals.Date = saved.Date;
    globals.core = saved.core;
    globals.context = saved.context;
    globals.github = saved.github;
    globals.getOctokit = saved.getOctokit;
    restoreProcessEnv(savedEnv);
  }
  return collectScenarioReport(fake, dir, exit);
}

/**
 * Runs every step of a scenario fixture {scope, scenario} in a fresh
 * directory and fake GitHub; returns the step reports.
 * @param {{scope?: string, scenario: Scenario}} fixture
 * @returns {Promise<string[]>}
 */
async function runScenario({ scope = "", scenario }) {
  const fake = createFakeGitHub({ repository: SCENARIO_REPOSITORY, branch: DEFAULT_BRANCH, data: scenario.github, ledger: scenario.ledger ?? "", scope });
  const dir = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), "gh-aw-wq-scenario-")));
  try {
    const reports = [];
    for (const step of scenario.steps) {
      reports.push(await runScenarioStep(fake, step, { dir, policy: scenario.policy }));
    }
    return reports;
  } finally {
    fs.rmSync(dir, { recursive: true, force: true });
  }
}

/**
 * Runs fn in the execution of the open, bound and completed Claim of the
 * effect scenario fixture (S16), as the worker run bound to it, against the
 * claims-scoped fake (Go newAPIAdapterHarness, effectResourceExecution).
 * env overrides the step environment, data and intercept configure the fake.
 * Resolves fn's value with the step's report (its api_writes are the
 * execution's writes); a failure of fn rejects.
 * @param {(execution: any, fake: ReturnType<typeof createFakeGitHub>) => Promise<unknown>} fn
 * @param {{env?: Record<string, string>, data?: Record<string, any>, intercept?: any}} [options]
 * @returns {Promise<{value: unknown, fake: ReturnType<typeof createFakeGitHub>, report: any}>}
 */
async function inClaimExecution(fn, { env = {}, data = {}, intercept } = {}) {
  const fixture = JSON.parse(fs.readFileSync(path.join(__dirname, "..", "..", "..", "specs", "work-queue", "fixtures", "scenarios", "S16.json"), "utf8")).scenario;
  const fake = createFakeGitHub({ repository: SCENARIO_REPOSITORY, branch: DEFAULT_BRANCH, data, ledger: fixture.ledger, scope: "claims", intercept });
  const step = fixture.steps[0];
  const dir = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), "gh-aw-wq-execution-")));
  /** @type {{value?: unknown, failure?: unknown, failed: boolean}} */
  const outcome = { failed: false };
  SCENARIO_ENTRIES.claim_execution_test = (step, scope) =>
    runClaimScenario(step, scope, async execution => {
      try {
        outcome.value = await fn(execution, fake);
      } catch (error) {
        Object.assign(outcome, { failure: error, failed: true });
      }
      return {};
    });
  let report;
  try {
    report = JSON.parse(await runScenarioStep(fake, { ...step, entry: "claim_execution_test", env: { ...step.env, ...env } }, { dir, policy: fixture.policy }));
  } finally {
    delete SCENARIO_ENTRIES.claim_execution_test;
    fs.rmSync(dir, { recursive: true, force: true });
  }
  if (outcome.failed) throw outcome.failure;
  return { value: outcome.value, fake, report };
}

module.exports = {
  SCENARIO_REPOSITORY,
  SCENARIO_ENTRIES,
  claimDirOptions,
  claimScenarioFailure,
  runClaimScenario,
  scenarioUUIDs,
  scenarioEnv,
  prepareScenarioStep,
  parseCommandFile,
  collectScenarioReport,
  createFakeCore,
  GitHubContext,
  stepOptions,
  runScenarioStep,
  runScenario,
  inClaimExecution,
};
