// @ts-check
"use strict";
// @safe-outputs-exempt SEC-005 — a Claim adapter's target-repo is the literal repository validateClaimAdapter validates ("fixed repository scope"); authorizeEffect rejects a conflicting explicit repo and x.assertAuthorized enforces the per-Claim profile allowlist before any effect.

// Trusted Claim adapters: validation of compiled adapter configurations, the
// prepare job step, projection of prepared payloads, and the github_rest and
// github_graphql effects.

const fs = require("node:fs");
const path = require("node:path");
const { plainError, queueError, errorCode, canonicalGeneric, decodeStrict, sha256Text, sortedKeys } = require("./work_queue_codec.cjs");
const { closed, has, plainObject, safeInteger, parseSafeInteger, isBlank, boundedBytes, REPOSITORY_PART_PATTERN } = require("./work_queue_validate.cjs");
const { ENUMS, LIMITS, PATTERNS, fields } = require("./work_queue_runtime_schema.cjs");
const { readBounded } = require("./work_queue_runtime.cjs");
const { normalizeSafeOutputName } = require("./safe_output_names.cjs");
const files = require("./work_queue_adapter_files.cjs");

/** @typedef {Record<string, any>} Obj */

const claim = () => require("./work_queue_claim.cjs");
const effects = () => require("./work_queue_effects.cjs");

/** A string config value, or "". @param {Obj} config @param {string} key */
function configString(config, key) {
  return typeof config[key] === "string" ? config[key] : "";
}

/** config[key] as a safe integer (a JSON number or a decimal string); fallback when absent, null, 0 or ""; null when invalid. @param {Obj} config @param {string} key @param {number} fallback @returns {number | null} */
function configNumber(config, key, fallback) {
  const value = config[key];
  if (value === undefined || value === null || value === "" || value === 0) return fallback;
  return typeof value === "string" ? parseSafeInteger(value) : safeInteger(value);
}

/** A string-array config value (non-strings dropped), else fallback. @param {Obj} config @param {string} key @param {string[]} fallback */
function configStrings(config, key, fallback) {
  return Array.isArray(config[key]) ? config[key].filter(value => typeof value === "string") : fallback;
}

/** UpperCamel of a snake_case name. @param {string} kind */
const upperCamel = kind => kind.replace(/(?:^|_)([a-z])/g, (_, letter) => letter.toUpperCase());

/** The effect fields a built-in adapter type may set; null for other types. @param {string} kind @returns {string[] | null} */
function builtinAdapterFields(kind) {
  let optional;
  try {
    optional = fields(`${upperCamel(kind)}Effect`).optional;
  } catch {
    return null;
  }
  return kind === "create_issue" ? optional : [...optional, ...ENUMS.ResourceNumberField];
}

/** Requires the explicit resource numbers of a built-in effect to be positive canonical decimals that agree. @param {Obj} message */
function builtinTargetNumber(message) {
  const numbers = new Set();
  for (const field of ENUMS.ResourceNumberField) {
    if (!has(message, field)) continue;
    const value = message[field];
    const number = safeInteger(value);
    if (number === null ? typeof value !== "string" || !PATTERNS.nativeDecimal.test(value) : number < 1) throw plainError("Native builtin Claim effect requires a positive canonical resource number");
    numbers.add(number === null ? value : String(number));
  }
  if (numbers.size > 1) throw plainError("Native builtin Claim effect contains conflicting explicit resource numbers");
}

/** The effect fields an adapter maps or fixes. @param {Obj} adapter @returns {string[]} */
function adapterDeclarations(adapter) {
  const declared = plainObject(adapter.expected) ? sortedKeys(adapter.expected) : [];
  for (const field of plainObject(adapter["field-map"]) ? sortedKeys(adapter["field-map"]) : []) {
    if (!declared.includes(field)) {
      declared.push(field);
    }
  }
  return declared;
}

/** The {selectors} of a fixed repository-relative REST route. @param {unknown} route @returns {string[]} */
function restRouteFields(route) {
  if (typeof route !== "string" || !PATTERNS.restRoute.test(route) || route.includes("..") || route.includes("//")) throw plainError("E001: Trusted REST adapter requires a fixed repository-relative route");
  const template = new RegExp(PATTERNS.routeTemplateField.source, "g");
  const selectors = [...route.matchAll(template)].map(match => match[1]);
  if (/[{}]/.test(route.replace(template, ""))) throw plainError("Malformed trusted REST adapter route");
  return selectors;
}

/** Requires 1..64 declared fields that match pattern and avoid reserved names. @param {Obj} adapter @param {RegExp} pattern @param {readonly string[]} reserved @param {string} message */
function requireDeclarations(adapter, pattern, reserved, message) {
  const declared = adapterDeclarations(adapter);
  if (declared.length === 0 || declared.length > 64 || declared.some(field => !pattern.test(field) || reserved.includes(field))) throw plainError(message);
  return declared;
}

/** Checks a github_rest adapter's fixed request. @param {Obj} adapter */
function validateRESTAdapter(adapter) {
  const request = closed(adapter.request, ["method", "route", "permission"], null, "trusted REST adapter request", "ledger_invalid");
  if (!ENUMS.RESTAdapterMethod.includes(request.method)) throw plainError("Trusted REST adapter requires an explicit supported mutation method");
  if (!ENUMS.AdapterWritePermission.includes(request.permission)) throw plainError("Trusted REST adapter requires an explicit native write permission");
  const selectors = restRouteFields(request.route);
  const declared = requireDeclarations(adapter, PATTERNS.adapterField, ENUMS.RESTReservedField, "Trusted REST adapter has invalid or reserved effect fields");
  if (selectors.some(field => field !== "owner" && field !== "repo" && !declared.includes(field))) throw plainError("Trusted REST route contains an unbound selector");
}

/** Checks a github_graphql adapter's fixed mutation. @param {Obj} adapter */
function validateGraphQLAdapter(adapter) {
  const { required, optional } = fields("GraphQLAdapterConfig");
  const config = closed(adapter.graphql, required, optional, "trusted GraphQL adapter", "ledger_invalid");
  const reserved = ENUMS.GraphQLReservedField;
  for (const field of ["mutation", "input-type", "response-field", "resource-type"]) {
    const name = config[field];
    if (typeof name !== "string" || name.length > 128 || !PATTERNS.graphQLName.test(name) || reserved.includes(name)) throw plainError("E001: Trusted GraphQL adapter requires fixed native operation names");
  }
  if (!ENUMS.GraphQLRepositoryInput.includes(config["repository-input"])) throw plainError("Trusted GraphQL adapter requires explicit repository input binding");
  if (!ENUMS.AdapterWritePermission.includes(config.permission)) throw plainError("Trusted GraphQL adapter requires an explicit native write permission");
  requireDeclarations(adapter, PATTERNS.graphQLName, reserved, "Trusted GraphQL adapter has invalid or reserved effect fields");
  const field = config["repository-field"];
  if (typeof field !== "string" || field.length > 256 || !PATTERNS.graphQLPath.test(field) || field.split(".").some(component => reserved.includes(component)))
    throw plainError("Trusted GraphQL adapter requires a bounded native repository field path");
}

/** Checks a compiled Claim adapter configuration. @param {unknown} value @returns {Obj} */
function validateClaimAdapter(value) {
  const { required, optional } = fields("ClaimAdapter");
  const adapter = closed(value, required, optional, "trusted Claim adapter", "ledger_invalid");
  const kind = adapter["effect-type"];
  if (!ENUMS.AdapterMode.includes(adapter.mode) || !ENUMS.AdapterEffect.includes(kind)) throw plainError("Unsupported trusted Claim adapter effect");
  if (typeof adapter["target-repo"] !== "string" || !PATTERNS.adapterRepository.test(adapter["target-repo"])) throw plainError("Trusted Claim adapter requires a fixed repository scope");
  const allowed = builtinAdapterFields(kind);
  for (const name of ["field-map", "expected"]) {
    const record = adapter[name];
    if ((record !== undefined && record !== null && !plainObject(record)) || (allowed && plainObject(record) && Object.keys(record).some(field => !allowed.includes(field)))) throw plainError("Unknown trusted Claim adapter effect field");
  }
  const fieldMap = plainObject(adapter["field-map"]) ? adapter["field-map"] : {};
  if (Object.values(fieldMap).some(source => typeof source !== "string" || !PATTERNS.adapterField.test(source))) throw plainError("Trusted Claim adapter field mappings must be explicit message fields");
  if (plainObject(adapter.expected) && Object.keys(fieldMap).some(field => has(adapter.expected, field))) throw plainError("Trusted Claim adapter cannot map and fix the same effect field");
  for (const [effectType, key, label] of [
    ["github_rest", "request", "REST request"],
    ["git_tree", "git-tree", "Code"],
    ["github_graphql", "graphql", "GraphQL"],
  ]) {
    if (kind === effectType) {
      ADAPTERS[effectType].validate?.(adapter);
    } else if (has(adapter, key)) throw plainError(`${label} configuration requires ${effectType} effect-type`);
  }
  return adapter;
}

/** The Claim's prepared payload file of an adapter type. @param {string} base @param {string} handle @param {string} kind @param {Obj} assignment */
function preparedAdapterFile(base, handle, kind, assignment) {
  return path.join(claim().claimArtifactPath(base, handle, assignment), "adapters", `${sha256Text(kind)}.json`);
}

/** A staged adapter's preview result. @param {string} handle */
function adapterStagedResult(handle) {
  return { success: true, staged: true, claim_handle: handle };
}

/** Authorizes message on repository, its adapter's trusted destination; conflict rejects a message naming another. A staged effect ends with its preview. @param {any} x @param {Obj} message @param {string} repository @param {string} conflict @param {boolean} staged @returns {Promise<{message: Obj, preview: Obj | null}>} */
async function authorizeEffect(x, message, repository, conflict, staged) {
  if (has(message, "repo") && message.repo !== repository) throw plainError(conflict);
  const authorized = await x.assertAuthorized({ ...message, repo: repository }, !staged);
  return staged ? { message: authorized, preview: adapterStagedResult(x.identity.claim_handle) } : { message: authorized, preview: null };
}

/** Validates a private copy of the effect's adapter, authorizes the message on the adapter's repository and returns the bounded effect input. @param {any} x @param {{adapter: unknown, message: Obj}} effect @param {string} kind @param {(adapter: Obj) => void} validate @param {boolean} staged */
async function openAdapter(x, effect, kind, validate, staged) {
  const adapter = files.cloneAdapter(effect.adapter);
  validate(adapter);
  const { preview } = await authorizeEffect(x, effect.message, adapter["target-repo"], `Explicit Claim repository conflicts with its trusted ${kind} adapter`, staged);
  /** @type {Obj} */
  const input = plainObject(adapter.expected) ? structuredClone(adapter.expected) : {};
  if (preview) return { adapter, input, preview };
  for (const field of plainObject(adapter["field-map"]) ? sortedKeys(adapter["field-map"]) : []) {
    if (!has(effect.message, field)) throw plainError(`Trusted ${kind} adapter is missing a declared input field`);
    input[field] = effect.message[field];
  }
  try {
    boundedBytes(input, LIMITS.adapterInputBytes, "adapter input");
  } catch (error) {
    throw errorCode(error) === "resource_limit" ? plainError(`Trusted ${kind} effect input exceeds its byte ceiling`) : error;
  }
  return { adapter, input, preview };
}

/** @param {string} repository @returns {string[]} */
const split = repository => effects().splitRepository(repository);

/** Performs a github_rest adapter effect. @param {any} x @param {{adapter: unknown, message: Obj}} effect @param {boolean} staged */
async function executeRESTAdapter(x, effect, staged) {
  const { adapter, input, preview } = await openAdapter(x, effect, "REST", validateRESTAdapter, staged);
  if (preview) return preview;
  const target = adapter["target-repo"];
  const [owner, repo] = split(target);
  const { method, route: template } = adapter.request;
  /** @type {Obj} */
  const values = { ...input, owner, repo };
  const route = template.replace(new RegExp(PATTERNS.routeTemplateField.source, "g"), (/** @type {string} */ _, /** @type {string} */ name) => {
    const value = values[name];
    const number = safeInteger(value);
    const text = number === null ? value : String(number);
    if (typeof text !== "string" || text.length > 256 || !REPOSITORY_PART_PATTERN.test(text) || text === "." || text === "..") throw plainError("Trusted REST route requires a bounded concrete selector");
    return encodeURIComponent(text);
  });
  const selectors = restRouteFields(template);
  const body = Object.fromEntries(Object.entries(input).filter(([key]) => !selectors.includes(key)));
  const E = effects();
  const data = await E.restWrite(x, { names: ["request"], method, route: `${method} ${route}`, url: E.envAPIBase(x.runtime.env) + route, params: body, ...(Object.keys(body).length > 0 ? { body } : {}) });
  let id;
  try {
    id = E.nativeDecimalIdentity(data?.id);
  } catch {
    throw plainError("Trusted REST response has no lossless native resource identity");
  }
  return { success: true, repo: target, id };
}

/** The sorted selection of id, __typename and paths. @param {string[]} paths */
function graphSelection(paths) {
  const conflict = () => plainError("GraphQL selection contains conflicting scalar and object projections");
  /** @type {Obj} */
  const root = {};
  for (const field of ["id", "__typename", ...paths]) {
    let node = root;
    const components = field.split(".");
    for (const [index, component] of components.entries()) {
      const last = index === components.length - 1;
      if (node[component] === true) {
        if (!last) throw conflict();
        break;
      }
      if (last) {
        if (node[component] !== undefined) throw conflict();
        node[component] = true;
      } else {
        node = node[component] ??= {};
      }
    }
  }
  /** @param {Obj} node @returns {string} */
  const render = node =>
    Object.keys(node)
      .sort()
      .map(key => (node[key] === true ? key : `${key} { ${render(node[key])} }`))
      .join(" ");
  return render(root);
}

/** An exact native node ID. @param {unknown} id @returns {string} */
function graphNodeIdentity(id) {
  if (typeof id !== "string" || id === "" || Buffer.byteLength(id) > 256 || effects().invalidIdentityText(id)) throw plainError("Trusted GraphQL response has no exact native node identity");
  return id;
}

const ADAPTER_REPOSITORY_QUERY = "query ClaimAdapterRepository($owner:String!,$name:String!) { repository(owner:$owner,name:$name) { id nameWithOwner } }";

/** Performs a github_graphql adapter effect. @param {any} x @param {{adapter: unknown, message: Obj}} effect @param {boolean} staged */
async function executeGraphQLAdapter(x, effect, staged) {
  const { adapter, input, preview } = await openAdapter(x, effect, "GraphQL", validateGraphQLAdapter, staged);
  if (preview) return preview;
  const config = adapter.graphql;
  const target = adapter["target-repo"];
  const { graphCall } = effects();
  const previous = x.targetRepository;
  x.targetRepository = target;
  try {
    if (config["repository-input"] === "repositoryId") {
      const [owner, name] = split(target);
      /** @type {any} */
      const response = await graphCall(x, ADAPTER_REPOSITORY_QUERY, { owner, name });
      const repository = response?.repository;
      if (repository?.nameWithOwner !== target) throw plainError("Trusted GraphQL repository identity mismatch");
      input.repositoryId = graphNodeIdentity(repository.id);
    } else if (config["repository-input"] === "repositoryNameWithOwner") {
      input.repositoryNameWithOwner = target;
    }
    const repositoryField = config["repository-field"];
    const mutation = config.mutation;
    const responseField = config["response-field"];
    const query = `mutation ClaimAdapterEffect($input:${config["input-type"]}!) { ${mutation}(input:$input) { ${responseField} { ${graphSelection([repositoryField])} } } }`;
    const node = (await graphCall(x, query, { input }))?.[mutation]?.[responseField];
    const id = graphNodeIdentity(node?.id);
    if (node.__typename !== config["resource-type"]) throw plainError("GraphQL mutation returned a foreign native resource");
    let observed = node;
    for (const component of repositoryField.split(".")) {
      if (!plainObject(observed) || !has(observed, component)) throw plainError("GraphQL mutation response is missing a declared field");
      observed = observed[component];
    }
    if (observed !== target) throw plainError("GraphQL mutation returned a foreign native resource");
    return { success: true, repo: target, id };
  } finally {
    x.targetRepository = previous;
  }
}

/** Projects a prepared payload onto the adapter's fixed effect type, repository, mapped and fixed fields. @param {any} x @param {Obj} message @param {Obj} adapter @param {Obj} payload */
function projectAdapterMessage(x, message, adapter, payload) {
  const normalized = x.normalize(message);
  /** @type {Obj} */
  const projected = { type: adapter["effect-type"], claim_handle: normalized.claim_handle, repo: adapter["target-repo"] };
  const fieldMap = plainObject(adapter["field-map"]) ? adapter["field-map"] : {};
  for (const destination of sortedKeys(fieldMap)) {
    const source = fieldMap[destination];
    if (!has(payload, source)) throw plainError(`Prepared Claim adapter is missing mapped field ${source}`);
    projected[destination] = payload[source];
  }
  Object.assign(projected, plainObject(adapter.expected) ? adapter.expected : {});
  if (builtinAdapterFields(adapter["effect-type"])) {
    builtinTargetNumber(projected);
  }
  return x.normalize(projected);
}

/** Reads the Claim's prepared payload for message. @param {any} x @param {Obj} message @param {Obj} adapter @param {string} filename */
function loadPreparedPayload(x, message, adapter, filename) {
  const handle = x.identity.claim_handle;
  claim().assertClaimArtifactFile(filename, path.dirname(path.dirname(filename)), handle, x.assignment);
  const data = readBounded(filename, { limit: LIMITS.preparedAdapterBytes, isolated: true, code: "Prepared Claim adapter artifact is not a bounded regular file" });
  const prepared = closed(decodeStrict(data), ["version", "claim_handle", "type", "messages"], null, "prepared Claim adapter artifact", "ledger_invalid");
  const messages = prepared.messages;
  if (prepared.version !== 3 || prepared.claim_handle !== handle || prepared.type !== message.type || !Array.isArray(messages) || messages.length > LIMITS.preparedAdapterMessages)
    throw plainError("Prepared Claim adapter artifact has foreign immutable attribution");
  const original = canonicalGeneric(message);
  let payload;
  let matches = 0;
  for (const value of messages) {
    const entry = closed(value, ["input", "payload"], null, "prepared Claim adapter message", "ledger_invalid");
    if (!plainObject(entry.payload)) throw plainError("Prepared Claim adapter payload must be an object");
    if (canonicalGeneric(entry.input) === original) {
      matches++;
      payload = entry.payload;
    }
  }
  if (matches !== 1) throw plainError("Prepared Claim adapter requires one exact original scoped input");
  const allowed = Object.values(plainObject(adapter["field-map"]) ? adapter["field-map"] : {});
  if (Object.keys(payload).some(key => !allowed.includes(key))) throw plainError("Prepared Claim adapter emitted an undeclared effect field or selector");
  return payload;
}

/** The consuming half of a Claim adapter: the original message's prepared payload projected onto the adapter's effect. @param {any} x @param {unknown} message @param {unknown} adapterValue @param {string} kind @param {string} filename */
function projectClaimAdapter(x, message, adapterValue, kind, filename) {
  const adapter = validateClaimAdapter(structuredClone(adapterValue));
  const original = x.normalize(message);
  if (has(original, "repo") && original.repo !== adapter["target-repo"]) throw plainError("Custom Claim output explicit repository conflicts with its trusted adapter");
  const scoped = { ...original, repo: adapter["target-repo"] };
  const file = filename || preparedAdapterFile(path.join("/tmp/gh-aw/claim-adapters", kind, "0"), x.identity.claim_handle, original.type, x.assignment);
  return projectAdapterMessage(x, scoped, adapter, loadPreparedPayload(x, original, adapter, file));
}

/** The adapter.project handler: {assignment, type, message, adapter, file} → {projected}. @param {any} runtime @param {Obj} request */
function adapterProject(runtime, request) {
  const assignment = has(request, "assignment") ? request.assignment : decodeStrict("");
  const x = claim().newClaimExecution(runtime, assignment, null);
  return { projected: projectClaimAdapter(x, request.message ?? null, request.adapter ?? null, request.type ?? "", request.file ?? "") };
}

/** Writes the Claim's adapter input for its messages of kind (agent output items); inactive for another slot or no selected message. @param {any} runtime @param {any} client @param {unknown} assignmentValue @param {unknown} adapterValue @param {string} index @param {string} kind @param {unknown[]} messages @param {string} [artifactRoot] */
async function prepareAdapterContext(runtime, client, assignmentValue, adapterValue, index, kind, messages, artifactRoot = "") {
  const C = claim();
  const assignment = C.normalizeAssignment(assignmentValue);
  const adapter = validateClaimAdapter(adapterValue);
  const slot = parseSafeInteger(index);
  if (slot === null) throw queueError("request_invalid", "GH_AW_CLAIM_ADAPTER_INDEX must be a decimal integer");
  if (slot < 0 || slot >= LIMITS.claimAdapterSlots) throw plainError("ERR_VALIDATION: Claim adapter slot must be within the original bounded assignment");
  if (slot !== 0) return { active: false, claimHandle: "" };
  const x = C.newClaimExecution(runtime, assignment, client);
  const handle = x.identity.claim_handle;
  const selected = [];
  for (const input of messages) {
    let message;
    try {
      message = C.normalizeClaimScope(input, assignment);
    } catch {
      continue;
    }
    if (plainObject(input) && message.type === kind && message.claim_handle === handle) {
      selected.push({ ...input, claim_handle: handle });
    }
  }
  if (selected.length === 0) return { active: false, claimHandle: handle };
  const message = { type: "work_queue_adapter_prepare", claim_handle: handle, repo: adapter["target-repo"] };
  await x.authorize(message, {});
  const resource = await effects().resolveRepositoryTarget(runtime.env, client, { repository: adapter["target-repo"] });
  await x.authorize(message, { resource, hasResource: true });
  const root = artifactRoot || "/tmp/gh-aw";
  const directory = C.claimArtifactPath(root, handle, assignment);
  fs.mkdirSync(path.join(directory, "adapters"), { recursive: true, mode: 0o700 });
  C.assertClaimArtifactDirectory(directory, handle, assignment);
  const prepared = {
    active: true,
    claimHandle: handle,
    directory,
    inputFile: path.join(directory, "adapter-input.json"),
    outputFile: preparedAdapterFile(root, handle, kind, assignment),
    assignmentFile: path.join(directory, "original-assignment.json"),
    payload: selected[0],
  };
  fs.writeFileSync(prepared.inputFile, `${canonicalGeneric({ version: 3, claim_handle: handle, type: kind, messages: selected })}\n`, { flag: "wx", mode: 0o400 });
  fs.writeFileSync(prepared.assignmentFile, `${canonicalGeneric(assignment)}\n`, { flag: "wx", mode: 0o400 });
  return prepared;
}

/** loadAgentOutput({partitioning: true}) outside a Claim execution: every item normalized against the snapshot's Claim scope, failures kept as rejected items. ok false carries the load failure text. @param {any} runtime @param {any} scope @returns {{items: unknown[], ok: boolean, failure: string}} */
function loadPartitionedAgentOutput(runtime, scope) {
  const { info } = runtime.core;
  const filename = runtime.env.GH_AW_AGENT_OUTPUT ?? "";
  const fail = (/** @type {string} */ failure, /** @type {string} */ note = failure) => (note && info(note), { items: [], ok: false, failure });
  if (filename === "") return fail("", "No GH_AW_AGENT_OUTPUT environment variable found");
  let data;
  try {
    data = fs.readFileSync(filename);
  } catch (error) {
    const failure = `Error reading agent output file: ${/** @type {Error} */ error.message}`;
    return fail(failure);
  }
  if (isBlank(data.toString("utf8"))) return fail("", "Agent output content is empty");
  let parsed;
  try {
    parsed = decodeStrict(data);
  } catch (error) {
    return { items: [], ok: false, failure: `Error parsing agent output JSON: ${/** @type {Error} */ error.message}` };
  }
  if (!plainObject(parsed) || !Array.isArray(parsed.items)) return fail("", "No valid items found in agent output");
  const C = claim();
  const enabled = C.queueEnabled(runtime.env);
  const role = runtime.env.GH_AW_WORK_QUEUE_ROLE ?? "";
  const items = parsed.items.map((/** @type {any} */ item) => {
    const record = plainObject(item) ? item : null;
    if (record && typeof record.type === "string") {
      record.type = normalizeSafeOutputName(record.type);
    }
    try {
      return C.scopedMessage(item, C.normalizeRuntimeMessage(item, scope, "", enabled, role));
    } catch (error) {
      /** @type {Obj} */
      const rejected = { type: record?.type, _claimScopeError: /** @type {Error} */ error.message };
      if (record && has(record, "claim_handle")) {
        rejected.claim_handle = record.claim_handle;
      }
      if (errorCode(error)) {
        rejected._claimScopeErrorCode = errorCode(error);
      }
      return rejected;
    }
  });
  return { items, ok: true, failure: "" };
}

/** The prepare-claim-adapter step. @param {any} runtime */
async function runPrepareClaimAdapter(runtime) {
  const { core, env } = runtime;
  if (runtime.staged()) {
    core.info("Staged Claim adapter preparation skipped before execution Claims");
    core.setOutput("active", "false");
    return;
  }
  const { payload, present } = claim().runEventPayload(runtime);
  const scope = await claim().readClaimScopeContext(runtime, payload, present);
  if (!scope?.assignment) throw plainError("ERR_VALIDATION: Claim adapter preparation requires the authenticated immutable worker snapshot");
  const loaded = loadPartitionedAgentOutput(runtime, scope);
  if (!loaded.ok) throw plainError(`ERR_VALIDATION: Claim adapter preparation cannot load agent output${loaded.failure ? `: ${loaded.failure}` : ""}`);
  const adapter = decodeStrict(env.GH_AW_CLAIM_ADAPTER_CONFIG || "{}");
  const client = runtime.github("queue");
  const result = await prepareAdapterContext(runtime, client, scope.assignment, adapter, env.GH_AW_CLAIM_ADAPTER_INDEX ?? "", env.GH_AW_CLAIM_ADAPTER_TYPE ?? "", loaded.items);
  core.setOutput("active", result.active ? "true" : "false");
  if (!result.active) return;
  for (const [name, value] of [
    ["GH_AW_CLAIM_HANDLE", result.claimHandle],
    ["GH_AW_CLAIM_INPUT", result.inputFile],
    ["GH_AW_AGENT_OUTPUT", result.inputFile],
    ["GH_AW_CLAIM_OUTPUT", result.outputFile],
    ["GH_AW_CLAIM_ASSIGNMENT", result.assignmentFile],
    ["GH_AW_CLAIM_ARTIFACTS", result.directory],
  ]) {
    core.exportVariable(name, value);
  }
  core.setOutput("payload", canonicalGeneric(result.payload));
  core.setOutput("directory", result.directory);
  core.setOutput("claim_handle", result.claimHandle);
}

/** The trusted Claim adapters by kind: validate checks an adapter configuration, execute(x, effect, staged) performs one effect. @type {Record<string, {validate?: (adapter: Obj) => void, execute: (x: any, effect: any, staged: boolean) => Promise<Obj>}>} */
const ADAPTERS = {
  github_rest: { validate: validateRESTAdapter, execute: executeRESTAdapter },
  github_graphql: { validate: validateGraphQLAdapter, execute: executeGraphQLAdapter },
  git_tree: { validate: files.validateGitTreeAdapter, execute: files.executeGitTreeAdapter },
  upload_asset: { execute: files.executeUploadAsset },
  sarif: { execute: files.executeSARIF },
  code_coverage: { execute: files.executeCoverage },
};

module.exports = {
  ADAPTERS,
  configString,
  configNumber,
  configStrings,
  builtinAdapterFields,
  adapterDeclarations,
  adapterStagedResult,
  authorizeEffect,
  validateClaimAdapter,
  restRouteFields,
  graphSelection,
  graphNodeIdentity,
  preparedAdapterFile,
  projectClaimAdapter,
  adapterProject,
  prepareAdapterContext,
  loadPartitionedAgentOutput,
  runPrepareClaimAdapter,
};
