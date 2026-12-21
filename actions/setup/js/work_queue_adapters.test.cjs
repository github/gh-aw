// @ts-check
import { describe, it, expect, afterEach } from "vitest";
import { createRequire } from "module";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";

const req = createRequire(import.meta.url);
const {
  ADAPTERS: ADAPTER_TABLE,
  validateClaimAdapter,
  configNumber,
  graphSelection,
  restRouteFields,
  builtinAdapterFields,
  preparedAdapterFile,
  adapterProject,
  prepareAdapterContext,
  loadPartitionedAgentOutput,
  runPrepareClaimAdapter,
} = req("./work_queue_adapters.cjs");
const { ENUMS } = req("./work_queue_runtime_schema.cjs");
const claim = req("./work_queue_claim.cjs");
const { SCENARIO_ENTRIES, SCENARIO_REPOSITORY, runScenarioStep } = req("./work_queue_scenario.test_helpers.cjs");
const { createFakeGitHub } = req("./work_queue_fake_github.test_helpers.cjs");

const dirs = [];
/** @param {string} prefix */
function tempDir(prefix) {
  const dir = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), prefix)));
  dirs.push(dir);
  return dir;
}
afterEach(() => {
  for (const dir of dirs.splice(0)) fs.rmSync(dir, { recursive: true, force: true });
});

const { decodeStrict } = req("./work_queue_codec.cjs");
const { expectGolden, oracleResult } = req("./work_queue_golden.test_helpers.cjs");

const REV = "a".repeat(40);
const GQL = `"mutation":"addThing","input-type":"AddThingInput","response-field":"thing","resource-type":"Thing"`;
const ADAPTERS = [
  `{"mode":"prepared","effect-type":"add_comment","target-repo":"o/r","field-map":{"body":"text"}}`,
  `{"mode":"prepared","effect-type":"add_comment","target-repo":"o/r","field-map":{"title":"text"}}`,
  `{"mode":"prepared","effect-type":"add_comment","target-repo":"o/r","field-map":{"body":"1x"}}`,
  `{"mode":"prepared","effect-type":"add_comment","target-repo":"o/r","field-map":{"body":"x"},"expected":{"body":"y"}}`,
  `{"mode":"other","effect-type":"add_comment","target-repo":"o/r"}`,
  `{"mode":"prepared","effect-type":"add_comment","target-repo":"o"}`,
  `{"mode":"prepared","effect-type":"add_comment","target-repo":"o/r","unknown":1}`,
  `{"mode":"prepared","effect-type":"add_comment","target-repo":"o/r","request":{}}`,
  `{"mode":"prepared","effect-type":"add_comment","target-repo":"o/r","field-map":[]}`,
  `{"mode":"prepared","effect-type":"github_rest","target-repo":"o/r","field-map":{"body":"body","issue_number":"n"},"request":{"method":"POST","route":"/repos/{owner}/{repo}/issues/{issue_number}/comments","permission":"issues"}}`,
  `{"mode":"prepared","effect-type":"github_rest","target-repo":"o/r","field-map":{"body":"body"},"request":{"method":"POST","route":"/repos/{owner}/{repo}/issues/{issue_number}/comments","permission":"issues"}}`,
  `{"mode":"prepared","effect-type":"github_rest","target-repo":"o/r","field-map":{"body":"body"},"request":{"method":"GET","route":"/repos/{owner}/{repo}/issues","permission":"issues"}}`,
  `{"mode":"prepared","effect-type":"github_rest","target-repo":"o/r","field-map":{"body":"body"},"request":{"method":"POST","route":"/repos/{owner}/{repo}/issues","permission":"admin"}}`,
  `{"mode":"prepared","effect-type":"github_rest","target-repo":"o/r","field-map":{"body":"body"},"request":{"method":"POST","route":"/orgs/x","permission":"issues"}}`,
  `{"mode":"prepared","effect-type":"github_rest","target-repo":"o/r","field-map":{"body":"body"},"request":{"method":"POST","route":"/repos/{owner}/{repo}/a/../b","permission":"issues"}}`,
  `{"mode":"prepared","effect-type":"github_rest","target-repo":"o/r","field-map":{"owner":"x"},"request":{"method":"POST","route":"/repos/{owner}/{repo}/issues","permission":"issues"}}`,
  `{"mode":"prepared","effect-type":"github_rest","target-repo":"o/r","request":{"method":"POST","route":"/repos/{owner}/{repo}/issues","permission":"issues"}}`,
  `{"mode":"prepared","effect-type":"github_rest","target-repo":"o/r","field-map":{"body":"body"},"request":{"method":"POST","route":"/repos/{owner}/{repo}/x{","permission":"issues"}}`,
  `{"mode":"prepared","effect-type":"github_graphql","target-repo":"o/r","field-map":{"body":"body"},"graphql":{${GQL},"repository-field":"repository.nameWithOwner","repository-input":"repositoryId","permission":"issues"}}`,
  `{"mode":"prepared","effect-type":"github_graphql","target-repo":"o/r","field-map":{"body":"body"},"graphql":{"mutation":"query","input-type":"AddThingInput","response-field":"thing","resource-type":"Thing","repository-field":"repository.nameWithOwner","repository-input":"repositoryId","permission":"issues"}}`,
  `{"mode":"prepared","effect-type":"github_graphql","target-repo":"o/r","field-map":{"body":"body"},"graphql":{${GQL},"repository-field":"repository.nameWithOwner","repository-input":"owner","permission":"issues"}}`,
  `{"mode":"prepared","effect-type":"github_graphql","target-repo":"o/r","field-map":{"body":"body"},"graphql":{${GQL},"repository-field":"repo.owner","repository-input":"none","permission":"issues"}}`,
  `{"mode":"prepared","effect-type":"github_graphql","target-repo":"o/r","field-map":{"body":"body"},"graphql":{"mutation":"addThing"}}`,
  `{"mode":"script","effect-type":"git_tree","target-repo":"o/r","field-map":{"files":"files"},"git-tree":{"orphan-memory-path":"m.json","branch-prefix":"memory/x"}}`,
  `{"mode":"prepared","effect-type":"git_tree","target-repo":"o/r","field-map":{"files":"files"},"git-tree":{"orphan-memory-path":"m.json","branch-prefix":"memory/x"}}`,
  `{"mode":"script","effect-type":"git_tree","target-repo":"o/r","field-map":{"files":"files"},"git-tree":{"orphan-memory-path":"m.json","branch-prefix":"bad prefix"}}`,
  `{"mode":"prepared","effect-type":"git_tree","target-repo":"o/r","field-map":{"files":"files","title":"title"},"git-tree":{"base-revision":"${REV}","branch-prefix":"code","pull-request":true,"base-branch":"main"}}`,
  `{"mode":"prepared","effect-type":"git_tree","target-repo":"o/r","field-map":{"files":"files"},"git-tree":{"base-revision":"${REV}","branch-prefix":"code","pull-request":true,"base-branch":"main"}}`,
  `{"mode":"prepared","effect-type":"git_tree","target-repo":"o/r","field-map":{"files":"files"},"git-tree":{"base-revision":"main","branch-prefix":"code"}}`,
  `{"mode":"prepared","effect-type":"git_tree","target-repo":"o/r","field-map":{"files":"files"},"git-tree":{"base-revision":"${REV}","branch-prefix":"code","pull-request":"yes"}}`,
  `{"mode":"prepared","effect-type":"git_tree","target-repo":"o/r","field-map":{"title":"title"},"git-tree":{"base-revision":"${REV}","branch-prefix":"code"}}`,
];

describe("validateClaimAdapter", () => {
  it("implements exactly the declared adapter kinds", () => {
    expect(Object.keys(ADAPTER_TABLE).sort()).toEqual([...ENUMS.AdapterKind].sort());
  });

  it("reproduces golden validateAdapter/cases", () => {
    const lines = ADAPTERS.map(text => oracleResult(() => (validateClaimAdapter(decodeStrict(text)), true)));
    expectGolden("validateAdapter", "cases", lines, ADAPTERS);
  });

  it("derives built-in effect fields from the generated records", () => {
    expect(builtinAdapterFields("create_issue")).toEqual(["title", "body", "labels", "assignees", "milestone"]);
    expect(builtinAdapterFields("add_comment")).toEqual(["body", "item_number", "issue_number", "pull_request_number"]);
    expect(builtinAdapterFields("github_rest")).toBeNull();
  });
});

describe("config readers", () => {
  it.each([
    [{}, 7],
    [{ max: null }, 7],
    [{ max: "" }, 7],
    [{ max: 0 }, 7],
    [{ max: "12" }, 12],
    [{ max: "0" }, 0],
    [{ max: "-3" }, -3],
    [{ max: 5 }, 5],
    [{ max: "9007199254740991" }, 9007199254740991],
    [{ max: "abc" }, null],
    [{ max: "1.5" }, null],
    [{ max: " 4" }, null],
    [{ max: "9007199254740992" }, null],
    [{ max: 2.5 }, null],
    [{ max: true }, null],
    [{ max: [1] }, null],
  ])("configNumber(%j) = %s", (config, want) => expect(configNumber(config, "max", 7)).toBe(want));
});

// The consuming half of a Claim adapter (Go projectClaimAdapter,
// loadPreparedPayload, projectAdapterMessage, builtinTargetNumber).
describe("adapterProject", () => {
  const assignment = { dispatch_id: "d1", claims: [{ handle: "h1", claim_id: "c1", work_id: "w1", work: { task: "x" }, result_refs: [] }] };
  const runtime = { env: {}, core: { info() {} } };
  const message = { type: "summarize", text: "hi" };
  const input = { ...message, claim_handle: "h1" };
  const comment = { mode: "prepared", "effect-type": "add_comment", "target-repo": "o/r", "field-map": { body: "text" } };

  /**
   * Writes a prepared artifact for the Claim of assignment and projects message through adapter.
   * @param {{prepared?: unknown, adapter?: unknown, message?: unknown, file?: (file: string) => string}} options
   */
  function project({ prepared, adapter = comment, message: original = message, file = f => f } = {}) {
    const base = tempDir("wq-adapter-project-");
    const filename = preparedAdapterFile(base, "h1", "summarize", assignment);
    fs.mkdirSync(path.dirname(filename), { recursive: true });
    fs.writeFileSync(filename, JSON.stringify(prepared ?? { version: 3, claim_handle: "h1", type: "summarize", messages: [{ input, payload: { text: "hello" } }] }));
    return adapterProject(runtime, { assignment, type: "summarize", message: original, adapter, file: file(filename) }).projected;
  }

  it("projects the prepared payload onto the adapter's effect", () => {
    expect(project()).toEqual({ type: "add_comment", claim_handle: "h1", repo: "o/r", body: "hello" });
    const numbered = { ...comment, "field-map": { body: "text", issue_number: "n" } };
    expect(project({ adapter: numbered, prepared: { version: 3, claim_handle: "h1", type: "summarize", messages: [{ input, payload: { text: "x", n: "7" } }] } })).toMatchObject({ issue_number: "7" });
  });

  const payload = (/** @type {unknown} */ value, extra = []) => ({ version: 3, claim_handle: "h1", type: "summarize", messages: [{ input, payload: value }, ...extra] });
  it.each([
    ["explicit foreign repository", { message: { ...message, repo: "x/y" } }, "Custom Claim output explicit repository conflicts with its trusted adapter"],
    ["foreign version", { prepared: { ...payload({ text: "x" }), version: 2 } }, "Prepared Claim adapter artifact has foreign immutable attribution"],
    ["foreign handle", { prepared: { ...payload({ text: "x" }), claim_handle: "h2" } }, "Prepared Claim adapter artifact has foreign immutable attribution"],
    ["foreign type", { prepared: { ...payload({ text: "x" }), type: "other" } }, "Prepared Claim adapter artifact has foreign immutable attribution"],
    ["too many messages", { prepared: { ...payload({ text: "x" }), messages: Array(129).fill({ input: {}, payload: {} }) } }, "Prepared Claim adapter artifact has foreign immutable attribution"],
    ["unknown artifact field", { prepared: { ...payload({ text: "x" }), x: 1 } }, "prepared Claim adapter artifact"],
    ["unknown message field", { prepared: payload({ text: "x" }, [{ input, payload: {}, x: 1 }]) }, "prepared Claim adapter message"],
    ["payload not an object", { prepared: payload(["x"]) }, "Prepared Claim adapter payload must be an object"],
    ["no matching input", { prepared: { ...payload({}), messages: [{ input: { ...input, text: "other" }, payload: {} }] } }, "Prepared Claim adapter requires one exact original scoped input"],
    ["two matching inputs", { prepared: payload({ text: "x" }, [{ input, payload: { text: "y" } }]) }, "Prepared Claim adapter requires one exact original scoped input"],
    ["undeclared payload field", { prepared: payload({ text: "x", title: "t" }) }, "Prepared Claim adapter emitted an undeclared effect field or selector"],
    ["missing mapped field", { prepared: payload({}) }, "Prepared Claim adapter is missing mapped field text"],
    ["artifact outside the Claim namespace", { file: (/** @type {string} */ f) => path.join(path.dirname(path.dirname(path.dirname(f))), "x.json") }, "artifact directory is outside its original Claim namespace"],
    [
      "artifact not a regular file",
      {
        file: (/** @type {string} */ f) => {
          fs.rmSync(f);
          fs.mkdirSync(f);
          return f;
        },
      },
      "Prepared Claim adapter artifact is not a bounded regular file",
    ],
  ])("rejects %s", (_, options, text) => {
    expect(() => project(options)).toThrow(text);
  });

  it.each([
    ["zero", { n: 0 }, "Native builtin Claim effect requires a positive canonical resource number"],
    ["non-canonical decimal", { n: "07" }, "Native builtin Claim effect requires a positive canonical resource number"],
    ["fraction", { n: 1.5 }, "noncanonical_number"],
    ["boolean", { n: true }, "Native builtin Claim effect requires a positive canonical resource number"],
    ["conflicting numbers", { n: 1, m: "2" }, "Native builtin Claim effect contains conflicting explicit resource numbers"],
  ])("rejects a built-in resource number: %s", (_, numbers, text) => {
    const adapter = { ...comment, "field-map": { body: "text", ...Object.fromEntries(Object.keys(numbers).map(key => [key === "n" ? "issue_number" : "pull_request_number", key])) } };
    expect(() => project({ adapter, prepared: payload({ text: "x", ...numbers }) })).toThrow(text);
  });

  it("accepts agreeing resource numbers", () => {
    const adapter = { ...comment, "field-map": { body: "text", issue_number: "n", pull_request_number: "m" } };
    expect(project({ adapter, prepared: payload({ text: "x", n: 3, m: "3" }) })).toMatchObject({ issue_number: 3, pull_request_number: "3" });
  });
});

// The prepare job step of a Claim adapter (Go runPrepareClaimAdapter,
// loadPartitionedAgentOutput, prepareAdapterContext) in the open Claim of the
// effect scenario fixture.
describe("prepare-claim-adapter", () => {
  const fixture = JSON.parse(fs.readFileSync(path.join(__dirname, "..", "..", "..", "specs", "work-queue", "fixtures", "scenarios", "S16.json"), "utf8"));
  const base = fixture.scenario.steps[0];
  const adapter = { mode: "prepared", "effect-type": "add_comment", "target-repo": SCENARIO_REPOSITORY, "field-map": { body: "text" } };
  const config = { GH_AW_CLAIM_ADAPTER_CONFIG: JSON.stringify(adapter), GH_AW_CLAIM_ADAPTER_INDEX: "0", GH_AW_CLAIM_ADAPTER_TYPE: "summarize", GH_AW_AGENT_OUTPUT: "$DIR/agent_output.json" };
  const output = JSON.stringify({
    items: [
      { type: "summarize", text: "hi" },
      { type: "other", text: "x" },
      { type: "summarize", claim_handle: "h2" },
    ],
  });

  /**
   * Runs fn(runtime) as the worker step of the fixture with env patched (null deletes) and extra files.
   * @param {Record<string, string | null>} env
   * @param {Record<string, string>} files
   * @param {(runtime: any) => Promise<unknown>} fn
   */
  async function inStep(env, files, fn) {
    const fake = createFakeGitHub({ repository: SCENARIO_REPOSITORY, branch: "main", data: {}, ledger: fixture.scenario.ledger, scope: "claims" });
    const stepEnv = { ...base.env, ...config, ...env };
    for (const [key, value] of Object.entries(stepEnv)) if (value === null) delete stepEnv[key];
    /** @type {{failure: any, value: unknown, info: string[]}} */
    const result = { failure: null, value: undefined, info: [] };
    SCENARIO_ENTRIES.adapters_test = async (_step, scope) => {
      try {
        result.value = await fn(scope.runtime());
      } catch (error) {
        result.failure = error;
      }
      result.info = scope.core.records.info;
    };
    try {
      const report = await runScenarioStep(fake, { ...base, entry: "adapters_test", env: stepEnv, files: { ...base.files, "agent_output.json": output, ...files } }, { dir: tempDir("wq-adapter-prepare-"), policy: fixture.scenario.policy });
      return { ...result, report: JSON.parse(report) };
    } finally {
      delete SCENARIO_ENTRIES.adapters_test;
    }
  }

  it.each([
    ["no snapshot", { GH_AW_WORK_QUEUE_ENABLED: null }, {}, "ERR_VALIDATION: Claim adapter preparation requires the authenticated immutable worker snapshot", null],
    ["no agent output", { GH_AW_AGENT_OUTPUT: null }, {}, "ERR_VALIDATION: Claim adapter preparation cannot load agent output", "No GH_AW_AGENT_OUTPUT environment variable found"],
    ["empty agent output", {}, { "agent_output.json": " \n" }, "ERR_VALIDATION: Claim adapter preparation cannot load agent output", "Agent output content is empty"],
    ["agent output without items", {}, { "agent_output.json": "{}" }, "ERR_VALIDATION: Claim adapter preparation cannot load agent output", "No valid items found in agent output"],
    ["malformed agent output", {}, { "agent_output.json": "{" }, "ERR_VALIDATION: Claim adapter preparation cannot load agent output: Error parsing agent output JSON: ", null],
    ["non-decimal slot", { GH_AW_CLAIM_ADAPTER_INDEX: "x" }, {}, "GH_AW_CLAIM_ADAPTER_INDEX must be a decimal integer", null],
    ["slot out of bounds", { GH_AW_CLAIM_ADAPTER_INDEX: "16" }, {}, "ERR_VALIDATION: Claim adapter slot must be within the original bounded assignment", null],
  ])("fails with %s", async (_, env, files, text, info) => {
    const { failure, info: lines, report } = await inStep(env, files, runtime => runPrepareClaimAdapter(runtime));
    expect(failure?.message).toContain(text);
    if (info) expect(lines).toContain(info);
    expect(report.outputs).toEqual({});
  });

  it("names the unreadable agent output file", async () => {
    const { failure, info } = await inStep({ GH_AW_AGENT_OUTPUT: "$DIR/absent.json" }, {}, runtime => runPrepareClaimAdapter(runtime));
    const reason = info.find(line => line.startsWith("Error reading agent output file: "));
    expect(reason).toMatch(/^Error reading agent output file: ENOENT: no such file or directory, open '\/.*\/absent\.json'$/);
    expect(failure.message).toBe(`ERR_VALIDATION: Claim adapter preparation cannot load agent output: ${reason}`);
  });

  it.each([
    ["staged", { GH_AW_SAFE_OUTPUTS_STAGED: "true" }, "Staged Claim adapter preparation skipped before execution Claims"],
    ["another slot", { GH_AW_CLAIM_ADAPTER_INDEX: "1" }, null],
    ["no selected message", { GH_AW_CLAIM_ADAPTER_TYPE: "absent" }, null],
  ])("stays inactive: %s", async (_, env, info) => {
    const { failure, info: lines, report } = await inStep(env, {}, runtime => runPrepareClaimAdapter(runtime));
    expect(failure).toBeNull();
    expect(report.outputs).toEqual({ active: "false" });
    if (info) expect(lines).toContain(info);
  });

  it("writes the Claim's adapter input and assignment", async () => {
    const root = tempDir("wq-adapter-root-");
    const { failure, value } = await inStep({}, {}, async runtime => {
      const scope = claim.readClaimScopeContext(runtime, runtime.event(), true);
      const { items } = loadPartitionedAgentOutput(runtime, scope);
      return prepareAdapterContext(runtime, runtime.github("queue"), scope.assignment, adapter, "0", "summarize", items, root);
    });
    expect(failure).toBeNull();
    const prepared = /** @type {any} */ value;
    expect(prepared).toMatchObject({ active: true, claimHandle: "h1", payload: { type: "summarize", text: "hi", claim_handle: "h1" } });
    expect(path.dirname(path.dirname(prepared.directory))).toBe(root);
    expect(prepared.outputFile).toBe(preparedAdapterFile(root, "h1", "summarize", JSON.parse(fs.readFileSync(prepared.assignmentFile, "utf8"))));
    expect(JSON.parse(fs.readFileSync(prepared.inputFile, "utf8"))).toEqual({ version: 3, claim_handle: "h1", type: "summarize", messages: [{ type: "summarize", text: "hi", claim_handle: "h1" }] });
    expect((fs.statSync(prepared.inputFile).mode & 0o777).toString(8)).toBe("400");
  });

  it("refuses a target outside the Claim's effect scope", async () => {
    const { failure } = await inStep({ GH_AW_CLAIM_ADAPTER_CONFIG: JSON.stringify({ ...adapter, "target-repo": "other/repo" }) }, {}, runtime => runPrepareClaimAdapter(runtime));
    expect(failure).toMatchObject({ code: "E004", message: "work_queue_effect_scope_denied" });
  });

  it("exports the prepared Claim files to the adapter job", async () => {
    /** @type {string} */
    let directory = "";
    try {
      const names = ["GH_AW_CLAIM_HANDLE", "GH_AW_CLAIM_INPUT", "GH_AW_AGENT_OUTPUT", "GH_AW_CLAIM_OUTPUT", "GH_AW_CLAIM_ASSIGNMENT", "GH_AW_CLAIM_ARTIFACTS"];
      const { failure, report, value } = await inStep({}, {}, async runtime => {
        // The step's fixed artifact root is /tmp/gh-aw; this Claim's namespace is unique to the fixture.
        directory = claim.claimArtifactPath("/tmp/gh-aw", "h1", claim.readClaimScopeContext(runtime, runtime.event(), true).assignment);
        fs.rmSync(directory, { recursive: true, force: true });
        await runPrepareClaimAdapter(runtime);
        return names.map(name => runtime.env[name]);
      });
      expect(failure).toBeNull();
      expect(report.outputs).toEqual({ active: "true", payload: '{"claim_handle":"h1","text":"hi","type":"summarize"}', directory, claim_handle: "h1" });
      const input = path.join(directory, "adapter-input.json");
      const assignmentFile = path.join(directory, "original-assignment.json");
      expect(value).toEqual(["h1", input, input, preparedAdapterFile("/tmp/gh-aw", "h1", "summarize", JSON.parse(fs.readFileSync(assignmentFile, "utf8"))), assignmentFile, directory]);
      expect(fs.readFileSync(path.join(directory, "adapter-input.json"), "utf8")).toBe('{"claim_handle":"h1","messages":[{"claim_handle":"h1","text":"hi","type":"summarize"}],"type":"summarize","version":3}\n');
    } finally {
      if (directory) fs.rmSync(directory, { recursive: true, force: true });
    }
  });
});

describe("REST and GraphQL shapes", () => {
  it("lists route selectors and rejects malformed routes", () => {
    expect(restRouteFields("/repos/{owner}/{repo}/issues/{issue_number}")).toEqual(["owner", "repo", "issue_number"]);
    expect(() => restRouteFields("/repos/{owner}/{repo}/x}")).toThrow("Malformed trusted REST adapter route");
    expect(() => restRouteFields("/repos/{owner}/{repo}//x")).toThrow("E001");
  });

  it("renders sorted selections and rejects scalar/object conflicts", () => {
    expect(graphSelection(["repository.nameWithOwner", "repository.owner.login"])).toBe("__typename id repository { nameWithOwner owner { login } }");
    expect(() => graphSelection(["id.x"])).toThrow("conflicting scalar and object projections");
    expect(() => graphSelection(["a.b", "a"])).toThrow("conflicting scalar and object projections");
  });
});

// Go adapter_rest_test.go and adapter_graphql_test.go: github_rest and
// github_graphql effects executed as the worker of the open Claim.
describe("trusted API adapters", () => {
  const { ADAPTERS: KINDS } = req("./work_queue_adapters.cjs");
  const { errorCode } = req("./work_queue_codec.cjs");
  const { httpStatus } = req("./work_queue_runtime.cjs");
  const { LIMITS } = req("./work_queue_runtime_schema.cjs");
  const { inClaimExecution } = req("./work_queue_scenario.test_helpers.cjs");

  const REST = `{"mode":"prepared","effect-type":"github_rest","target-repo":"owner/repo","field-map":{"issue_number":"issue","body":"text"},"request":{"method":"POST","route":"/repos/{owner}/{repo}/issues/{issue_number}/comments","permission":"issues"}}`;
  const GRAPHQL = `{"mode":"prepared","effect-type":"github_graphql","target-repo":"owner/repo","field-map":{"body":"text"},"graphql":{"mutation":"addThing","input-type":"AddThingInput","response-field":"thing","resource-type":"Thing","repository-field":"repository.nameWithOwner","repository-input":"repositoryId","permission":"issues"}}`;
  /** @param {(adapter: any) => void} [edit] */
  const restAdapter = edit => {
    const adapter = JSON.parse(REST);
    edit?.(adapter);
    return adapter;
  };
  /** @param {(adapter: any, config: any) => void} [edit] */
  const graphqlAdapter = edit => {
    const adapter = JSON.parse(GRAPHQL);
    edit?.(adapter, adapter.graphql);
    return adapter;
  };
  /** Answers GraphQL requests whose query contains operation. @param {string} operation @param {number} status @param {unknown} body */
  const graphqlAnswer = (operation, status, body) => (/** @type {any} */ request) => (request.path === "/graphql" && String(request.body?.query).includes(operation) ? [status, body] : undefined);
  /** @param {unknown} thing */
  const mutationAnswer = thing => graphqlAnswer("ClaimAdapterEffect", 200, { data: { addThing: { thing } } });
  /** @param {unknown} id @param {string} name */
  const repositoryAnswer = (id, name) => graphqlAnswer("ClaimAdapterRepository", 200, { data: { repository: { id, nameWithOwner: name } } });
  /** @param {string} method */
  const postAnswer = (method, /** @type {number} */ status, /** @type {unknown} */ body) => (/** @type {any} */ request) => (request.method === method ? [status, body] : undefined);
  /** @param {any} report */
  const writes = report => report.api_writes.map((/** @type {any} */ write) => ({ method: write.method, path: write.route, body: write.params }));

  /**
   * Executes an adapter effect; returns its result or failure with the fake.
   * @param {string} kind @param {unknown} adapter @param {string} message @param {{env?: Record<string, string>, intercept?: any, staged?: boolean, outputType?: string}} [options]
   * @returns {Promise<any>}
   */
  async function execute(kind, adapter, message, { env, intercept, staged = false, outputType = "" } = {}) {
    /** @type {any[]} */
    let records = [];
    let identity;
    let target;
    try {
      const { value, report } = await inClaimExecution(
        async x => {
          x.outputType = outputType;
          identity = x.identity;
          try {
            return await KINDS[kind].execute(x, { kind, adapter, message: decodeStrict(message) }, staged);
          } finally {
            records = x.effectRecords();
            target = x.targetRepository;
          }
        },
        { env, intercept }
      );
      return { value, report, records, identity, target };
    } catch (error) {
      return { error, records };
    }
  }
  /** @param {any} outcome @param {{code?: string, error?: string, status?: number}} want */
  function expectRejection(outcome, { code = "", error, status }) {
    expect(outcome.error).toBeInstanceOf(Error);
    if (status !== undefined) {
      expect(httpStatus(outcome.error)).toBe(status);
      return;
    }
    expect(errorCode(outcome.error)).toBe(code);
    if (error !== undefined) expect(outcome.error.message).toBe(error);
  }

  it("github_rest posts the routed request and records its effect", async () => {
    const outcome = await execute("github_rest", restAdapter(), `{"type":"github_rest","issue_number":7,"body":"from adapter"}`, { outputType: "custom_comment" });
    expect(outcome.error).toBeUndefined();
    expect(outcome.value).toEqual({ success: true, repo: SCENARIO_REPOSITORY, id: "77" });
    expect(writes(outcome.report)).toEqual([{ method: "POST", path: "/repos/owner/repo/issues/7/comments", body: { body: "from adapter" } }]);
    expect(outcome.records).toHaveLength(1);
    expect(outcome.records[0]).toMatchObject({ outcome: "succeeded", output_type: "custom_comment" });
  });

  it("github_rest staged sends nothing", async () => {
    const outcome = await execute("github_rest", restAdapter(), `{"type":"github_rest","issue_number":"7","body":"x"}`, { staged: true });
    expect(outcome.value).toEqual({ success: true, staged: true, claim_handle: outcome.identity.claim_handle });
    expect(writes(outcome.report)).toEqual([]);
  });

  const restMessage = `{"type":"github_rest","issue_number":"7","body":"x"}`;
  it.each([
    ["adapter not an object", [], restMessage, {}, { code: "request_invalid", error: "request_invalid: Claim adapter must be an object" }],
    ["request missing", restAdapter(a => delete a.request), restMessage, {}, { code: "ledger_invalid" }],
    ["read method", restAdapter(a => (a.request.method = "GET")), restMessage, {}, { error: "Trusted REST adapter requires an explicit supported mutation method" }],
    ["unknown permission", restAdapter(a => (a.request.permission = "admin")), restMessage, {}, { error: "Trusted REST adapter requires an explicit native write permission" }],
    ["foreign route", restAdapter(a => (a.request.route = "/user/repos")), restMessage, {}, { error: "E001: Trusted REST adapter requires a fixed repository-relative route" }],
    ["traversing route", restAdapter(a => (a.request.route = "/repos/{owner}/{repo}/../x")), restMessage, {}, { error: "E001: Trusted REST adapter requires a fixed repository-relative route" }],
    ["malformed route", restAdapter(a => (a.request.route = "/repos/{owner}/{repo}/issues/{issue_number")), restMessage, {}, { error: "Malformed trusted REST adapter route" }],
    ["reserved field", restAdapter(a => (a["field-map"].token = "t")), restMessage, {}, { error: "Trusted REST adapter has invalid or reserved effect fields" }],
    ["no declared fields", restAdapter(a => delete a["field-map"]), restMessage, {}, { error: "Trusted REST adapter has invalid or reserved effect fields" }],
    ["unbound selector", restAdapter(a => (a.request.route = "/repos/{owner}/{repo}/issues/{number}/comments")), restMessage, {}, { error: "Trusted REST route contains an unbound selector" }],
    ["conflicting repository", restAdapter(), `{"type":"github_rest","repo":"other/repo","issue_number":"7","body":"x"}`, {}, { error: "Explicit Claim repository conflicts with its trusted REST adapter" }],
    ["unbound run attempt", restAdapter(), restMessage, { env: { GITHUB_RUN_ATTEMPT: "2" } }, { code: "claim_not_authorized" }],
    ["missing declared field", restAdapter(), `{"type":"github_rest","issue_number":"7"}`, {}, { error: "Trusted REST adapter is missing a declared input field" }],
    ["input over byte ceiling", restAdapter(), `{"type":"github_rest","issue_number":"7","body":"${"x".repeat(LIMITS.adapterInputBytes)}"}`, {}, { error: "Trusted REST effect input exceeds its byte ceiling" }],
    ["traversing selector", restAdapter(), `{"type":"github_rest","issue_number":"../x","body":"x"}`, {}, { error: "Trusted REST route requires a bounded concrete selector" }],
    ["dot selector", restAdapter(), `{"type":"github_rest","issue_number":".","body":"x"}`, {}, { error: "Trusted REST route requires a bounded concrete selector" }],
    ["object selector", restAdapter(), `{"type":"github_rest","issue_number":{},"body":"x"}`, {}, { error: "Trusted REST route requires a bounded concrete selector" }],
    ["native write fails", restAdapter(), restMessage, { intercept: postAnswer("POST", 502, { message: "down" }) }, { status: 502 }],
    ["response without identity", restAdapter(), restMessage, { intercept: postAnswer("POST", 201, { id: "x" }) }, { error: "Trusted REST response has no lossless native resource identity" }],
  ])("github_rest rejects %s", async (_, adapter, message, options, want) => {
    expectRejection(await execute("github_rest", adapter, message, options), want);
  });

  it.each([
    ["repository id", "repositoryId", { body: "thing", repositoryId: "R_1" }, true],
    ["repository name", "repositoryNameWithOwner", { body: "thing", repositoryNameWithOwner: SCENARIO_REPOSITORY }, false],
  ])("github_graphql binds the %s", async (_, input, variables, lookup) => {
    const outcome = await execute(
      "github_graphql",
      graphqlAdapter((_, config) => (config["repository-input"] = input)),
      `{"type":"github_graphql","body":"thing"}`
    );
    expect(outcome.error).toBeUndefined();
    expect(outcome.value).toEqual({ success: true, repo: SCENARIO_REPOSITORY, id: "T_1" });
    const sent = writes(outcome.report);
    let lookups = 0;
    for (const write of sent) {
      expect([write.method, write.path]).toEqual(["POST", "/graphql"]);
      if (String(write.body.query).includes("ClaimAdapterRepository")) {
        expect(write.body.variables).toEqual({ owner: "owner", name: "repo" });
        lookups++;
      }
    }
    expect(lookups === 1).toBe(lookup);
    const mutation = sent[sent.length - 1].body;
    expect(mutation.query).toBe("mutation ClaimAdapterEffect($input:AddThingInput!) { addThing(input:$input) { thing { __typename id repository { nameWithOwner } } } }");
    expect(mutation.variables).toEqual({ input: variables });
    expect(outcome.target).toBe("");
  });

  it("github_graphql staged sends nothing", async () => {
    const outcome = await execute("github_graphql", graphqlAdapter(), `{"type":"github_graphql","body":"thing"}`, { staged: true });
    expect(outcome.value).toEqual({ success: true, staged: true, claim_handle: outcome.identity.claim_handle });
    expect(writes(outcome.report)).toEqual([]);
  });

  const graphqlMessage = `{"type":"github_graphql","body":"thing"}`;
  it.each([
    ["adapter not an object", "adapter", graphqlMessage, {}, { code: "request_invalid", error: "request_invalid: Claim adapter must be an object" }],
    ["graphql config missing", graphqlAdapter(a => delete a.graphql), graphqlMessage, {}, { code: "ledger_invalid" }],
    ["reserved mutation name", graphqlAdapter((_, c) => (c.mutation = "query")), graphqlMessage, {}, { error: "E001: Trusted GraphQL adapter requires fixed native operation names" }],
    ["invalid input type", graphqlAdapter((_, c) => (c["input-type"] = "Add-Thing")), graphqlMessage, {}, { error: "E001: Trusted GraphQL adapter requires fixed native operation names" }],
    ["unknown repository input", graphqlAdapter((_, c) => (c["repository-input"] = "owner")), graphqlMessage, {}, { error: "Trusted GraphQL adapter requires explicit repository input binding" }],
    ["unknown permission", graphqlAdapter((_, c) => (c.permission = "admin")), graphqlMessage, {}, { error: "Trusted GraphQL adapter requires an explicit native write permission" }],
    ["reserved field", graphqlAdapter(a => (a["field-map"].repositoryId = "id")), graphqlMessage, {}, { error: "Trusted GraphQL adapter has invalid or reserved effect fields" }],
    ["reserved repository field component", graphqlAdapter((_, c) => (c["repository-field"] = "repository.owner")), graphqlMessage, {}, { error: "Trusted GraphQL adapter requires a bounded native repository field path" }],
    ["repository field path too deep", graphqlAdapter((_, c) => (c["repository-field"] = "a.b.c.d.e.f.g.h.i")), graphqlMessage, {}, { error: "Trusted GraphQL adapter requires a bounded native repository field path" }],
    ["conflicting repository", graphqlAdapter(), `{"type":"github_graphql","repo":"other/repo","body":"thing"}`, {}, { error: "Explicit Claim repository conflicts with its trusted GraphQL adapter" }],
    ["unbound run attempt", graphqlAdapter(), graphqlMessage, { env: { GITHUB_RUN_ATTEMPT: "2" } }, { code: "claim_not_authorized" }],
    ["missing declared field", graphqlAdapter(), `{"type":"github_graphql"}`, {}, { error: "Trusted GraphQL adapter is missing a declared input field" }],
    ["input over byte ceiling", graphqlAdapter(), `{"type":"github_graphql","body":"${"x".repeat(LIMITS.adapterInputBytes)}"}`, {}, { error: "Trusted GraphQL effect input exceeds its byte ceiling" }],
    ["repository lookup fails", graphqlAdapter(), graphqlMessage, { intercept: graphqlAnswer("ClaimAdapterRepository", 502, { message: "down" }) }, { status: 502 }],
    ["repository identity mismatch", graphqlAdapter(), graphqlMessage, { intercept: repositoryAnswer("R_1", "other/repo") }, { error: "Trusted GraphQL repository identity mismatch" }],
    ["repository without node id", graphqlAdapter(), graphqlMessage, { intercept: repositoryAnswer("", SCENARIO_REPOSITORY) }, { error: "Trusted GraphQL response has no exact native node identity" }],
    ["conflicting selection", graphqlAdapter((_, c) => (c["repository-field"] = "id.nameWithOwner")), graphqlMessage, {}, { error: "GraphQL selection contains conflicting scalar and object projections" }],
    ["mutation without a resolvable repository", graphqlAdapter((_, c) => (c["repository-input"] = "none")), graphqlMessage, {}, { error: "Claim GraphQL effect has no resolved node targets" }],
    ["mutation fails", graphqlAdapter(), graphqlMessage, { intercept: graphqlAnswer("ClaimAdapterEffect", 502, { message: "down" }) }, { status: 502 }],
    [
      "mutation without node id",
      graphqlAdapter(),
      graphqlMessage,
      { intercept: mutationAnswer({ __typename: "Thing", repository: { nameWithOwner: SCENARIO_REPOSITORY } }) },
      { error: "Trusted GraphQL response has no exact native node identity" },
    ],
    [
      "mutation of another type",
      graphqlAdapter(),
      graphqlMessage,
      { intercept: mutationAnswer({ id: "T_1", __typename: "Issue", repository: { nameWithOwner: SCENARIO_REPOSITORY } }) },
      { error: "GraphQL mutation returned a foreign native resource" },
    ],
    ["mutation without repository field", graphqlAdapter(), graphqlMessage, { intercept: mutationAnswer({ id: "T_1", __typename: "Thing", repository: {} }) }, { error: "GraphQL mutation response is missing a declared field" }],
    [
      "mutation in another repository",
      graphqlAdapter(),
      graphqlMessage,
      { intercept: mutationAnswer({ id: "T_1", __typename: "Thing", repository: { nameWithOwner: "other/repo" } }) },
      { error: "GraphQL mutation returned a foreign native resource" },
    ],
  ])("github_graphql rejects %s", async (_, adapter, message, options, want) => {
    expectRejection(await execute("github_graphql", adapter, message, options), want);
  });
});
