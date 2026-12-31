// @ts-check
// @safe-outputs-exempt USE-001 — work-queue runtime module, not a safe-output handler; it raises queueError with the work queue's own stable error codes (for example claim_scope_invalid), so the E001-E010 handler error codes do not apply.
"use strict";

// The effect gate of Claim executions: every REST and GraphQL write a Claim
// handler makes is resolved to its native targets, re-authorized against the
// ledger and recorded before it runs.

const { randomBytes } = require("node:crypto");
const { ENUMS, PATTERNS } = require("./work_queue_runtime_schema.cjs");
const { plainError, queueError, sortedKeys, utf8Length, decodeStrict, canonicalValue, hashBytes } = require("./work_queue_codec.cjs");
const { DECIMAL_PATTERN, has, plainObject, safeInteger, scalarText, memberInt, memberString, isSpace } = require("./work_queue_validate.cjs");
const { expectedGitHubHost, trustedGitHubAPIURL } = require("./work_queue_host.cjs");
const { rest, graphql, httpStatus } = require("./work_queue_runtime.cjs");
const { localGit } = require("./work_queue_git_store.cjs");
const { isStagedMode } = require("./safe_output_helpers.cjs");

/**
 * @typedef {Record<string, any>} JSONObject
 * @typedef {Record<string, string | undefined>} Env
 * @typedef {{names: string[], method: string, route: string, url: string, params: JSONObject, body?: unknown}} RestEffectCall
 *   one REST call of a Claim effect client after Octokit resolved it
 * @typedef {{repository: unknown, number: unknown, kind: string, expected?: JSONObject, operation?: string, branch_name?: unknown, expected_head_oid?: unknown}} EffectGateRecord
 * @typedef {{kind: "read" | "write", record?: EffectGateRecord, targets?: JSONObject[]}} EffectGate
 * @typedef {{kind: string, adapter: unknown, config: JSONObject, message: JSONObject | null, staged: boolean}} ClaimEffectRequest
 * @typedef {any} ClaimExecution the claimExecution of work_queue_claim.cjs
 */

/** The native operations a Claim's git writes are bound to. */
const GIT_EFFECT_OPERATIONS = [...ENUMS.GitTreeWriteOperation, "git.push"];
/** Request parameters that select an Issue, Pull Request or Discussion. */
const NUMBER_PARAMETERS = ["issue_number", "pull_number", "discussion_number"];
/** Request parameters copied into a REST target as they are. */
const SELECTOR_PARAMETERS = ["review_id", "release_id", "tag_name", "workflow_id", "check_run_id", "deployment_id"];
/** Request parameters Octokit consumes as selectors rather than body fields. */
const NATIVE_SELECTORS = ["branch", "ref", "path", "tree", "head", "head_repo"];
/** The native Git write kinds by Octokit method. @type {Record<string, string>} */
const GIT_EFFECT_KINDS = { createBlob: "git_blob", createTree: "git_tree", createCommit: "git_commit", createRef: "git_ref", updateRef: "git_ref" };
const ROUTE_FIELDS = new RegExp(PATTERNS.routeTemplateField.source, "g");

/** Resolves the native targets of GraphQL mutation node IDs. */
const EFFECT_NODE_QUERY = `query WorkQueueEffectTargets($ids: [ID!]!) {
  nodes(ids: $ids) {
    __typename
    id
    ... on Repository { nameWithOwner databaseId }
    ... on Ref { name prefix repository { nameWithOwner databaseId } }
    ... on Issue { databaseId number repository { nameWithOwner databaseId } }
    ... on PullRequest { databaseId number repository { nameWithOwner databaseId } }
    ... on Discussion { number repository { nameWithOwner databaseId } }
    ... on DiscussionCategory { repository { nameWithOwner databaseId } }
    ... on Label { repository { nameWithOwner databaseId } }
    ... on IssueComment { databaseId issue { __typename databaseId number repository { nameWithOwner databaseId } } }
    ... on PullRequestReview { pullRequest { __typename databaseId number repository { nameWithOwner databaseId } } }
    ... on PullRequestReviewComment { databaseId pullRequest { __typename databaseId number repository { nameWithOwner databaseId } } }
    ... on DiscussionComment { discussion { number repository { nameWithOwner databaseId } } }
  }
}`;

// ---------------------------------------------------------------------------
// Effect targets
// ---------------------------------------------------------------------------

/** GITHUB_API_URL (default https://api.github.com) without a trailing slash. @param {Env} env @returns {string} */
function envAPIBase(env) {
  return envAPIRaw(env).replace(/\/$/, "");
}

/** GITHUB_API_URL or the public API URL. @param {Env} env @returns {string} */
function envAPIRaw(env) {
  return env.GITHUB_API_URL || "https://api.github.com";
}

/** Whether GITHUB_API_URL is served by the configured GitHub server. @param {Env} env @returns {boolean} */
function envAPITrusted(env) {
  return trustedGitHubAPIURL(env.GITHUB_SERVER_URL ?? "", envAPIRaw(env));
}

/** Whether an identity holds control characters or lone surrogates. @param {string} value @returns {boolean} */
function invalidIdentityText(value) {
  return /[\x00-\x1f\x7f]|[\uD800-\uDBFF](?![\uDC00-\uDFFF])|(?<![\uD800-\uDBFF])[\uDC00-\uDFFF]/.test(value);
}

/**
 * A closed effect target: a canonical repository plus bounded identity fields, decimal native IDs, the configured host, an Issue or Pull Request kind and a nontraversing path.
 * @param {Env} env @param {unknown} resource @returns {JSONObject}
 */
function validateEffectResource(env, resource) {
  if (!plainObject(resource) || typeof resource.repository !== "string" || !PATTERNS.canonicalRepository.test(resource.repository)) {
    throw queueError("claim_scope_invalid", "effect target requires a canonical repository");
  }
  const order = ENUMS.EffectResourceField;
  /** @type {JSONObject} */
  const validated = { repository: resource.repository };
  for (const field of Object.keys(resource).sort((left, right) => order.indexOf(left) - order.indexOf(right))) {
    const value = resource[field];
    if (!order.includes(field) || typeof value !== "string" || value === "" || utf8Length(value) > 256 || invalidIdentityText(value)) {
      throw queueError("claim_scope_invalid", "effect target fields must be closed bounded nonempty identities");
    }
    if (ENUMS.EffectDecimalField.includes(field) && !DECIMAL_PATTERN.test(value)) throw queueError("claim_scope_invalid", "effect resource IDs must be positive canonical decimals");
    if (field === "host" && value !== expectedGitHubHost(env.GITHUB_SERVER_URL ?? "")) throw queueError("claim_scope_invalid", "effect target host is unsupported");
    if (field === "kind" && value !== "issue" && value !== "pull_request") throw queueError("claim_scope_invalid", "effect target has an unknown resource kind");
    if (field === "path" && (value.startsWith("/") || value.includes("\\") || value.split("/").some(part => part === "" || part === "." || part === ".."))) {
      throw queueError("claim_scope_invalid", "effect paths must be exact nontraversing repository-relative paths");
    }
    validated[field] = value;
  }
  return validated;
}

/** A lossless positive native ID: a safe integer or a canonical decimal string. @param {unknown} value @returns {string} */
function nativeDecimalIdentity(value) {
  const number = safeInteger(value);
  const text = number === null ? value : String(number);
  if (typeof text !== "string" || !PATTERNS.nativeDecimal.test(text)) throw plainError("Claim effect target requires a lossless positive native identity");
  return text;
}

/** Converts an independently resolved native target into a validated effect resource; receipt kinds and display fields are dropped. @param {Env} env @param {unknown} resource @returns {JSONObject} */
function canonicalResourceTarget(env, resource) {
  if (!plainObject(resource)) throw plainError("Claim effect target requires an independently resolved resource");
  /** @type {JSONObject} */
  const target = {};
  for (const field of sortedKeys(resource)) {
    let value = resource[field];
    if (field === "id" || field === "url") continue;
    const key = field === "target_run_id" ? "run_id" : field;
    if (!ENUMS.EffectResourceField.includes(key)) throw plainError(`Unsupported Claim effect target field: ${field}`);
    if (key === "kind" && typeof value === "string" && ENUMS.EffectReceiptKind.includes(value)) continue;
    if (ENUMS.EffectDecimalField.includes(key)) value = nativeDecimalIdentity(value);
    target[key] = value;
  }
  if (has(resource, "id") && ENUMS.EffectIdentityKind.includes(resource.kind)) {
    const field = resource.kind === "comment" ? "comment_id" : "resource_id";
    const identity = nativeDecimalIdentity(resource.id);
    if (has(target, field) && target[field] !== identity) throw plainError("Claim effect target contains conflicting native identities");
    target[field] = identity;
  }
  validateEffectResource(env, target);
  return target;
}

/** Splits owner/name. @param {string} repository @returns {[string, string]} */
function splitRepository(repository) {
  const slash = repository.indexOf("/");
  return slash < 0 ? [repository, ""] : [repository.slice(0, slash), repository.slice(slash + 1)];
}

/** Reads one REST object. @param {any} client @param {string} path @returns {Promise<any>} */
async function restGet(client, path) {
  return rest(client, "GET", path);
}

/** Binds a target to its repository's host and native ID. @param {Env} env @param {any} client @param {unknown} resource @returns {Promise<JSONObject>} */
async function resolveRepositoryTarget(env, client, resource) {
  const target = canonicalResourceTarget(env, resource);
  if (!envAPITrusted(env)) throw plainError("Claim effect API endpoint does not match the configured GitHub server");
  target.host = expectedGitHubHost(env.GITHUB_SERVER_URL ?? "");
  const [owner, name] = splitRepository(target.repository);
  const data = await restGet(client, `/repos/${encodeURIComponent(owner)}/${encodeURIComponent(name)}`);
  if (!plainObject(data) || data.full_name !== target.repository) throw plainError("Claim effect repository identity mismatch");
  const identity = nativeDecimalIdentity(data.id);
  if (has(target, "repository_id") && target.repository_id !== identity) throw plainError("Claim effect repository identity changed");
  target.repository_id = identity;
  return target;
}

/** Whether data names the Issue or Pull Request number. @param {unknown} data @param {string} number @returns {boolean} */
function sameNativeNumber(data, number) {
  return plainObject(data) && nativeDecimalIdentity(data.number) === number;
}

/** Binds an Issue or Pull Request target to the native identity read back as data. @param {Env} env @param {any} client @param {JSONObject} resource @param {any} data @returns {Promise<JSONObject>} */
async function resolveParentResourceTarget(env, client, resource, data) {
  const number = nativeDecimalIdentity(resource.number);
  if (!sameNativeNumber(data, number)) throw plainError("Claim effect parent identity mismatch");
  let kind = resource.kind;
  const repository = resource.repository;
  if (kind === "issue" && data.pull_request != null) {
    if (!plainObject(data.pull_request) || data.pull_request.url !== `${envAPIBase(env)}/repos/${repository}/pulls/${number}`) {
      throw plainError("Claim Pull Request target cannot be independently resolved");
    }
    const [owner, name] = splitRepository(repository);
    data = await restGet(client, `/repos/${owner}/${name}/pulls/${number}`);
    if (!sameNativeNumber(data, number)) throw plainError("Claim Pull Request parent identity mismatch");
    kind = "pull_request";
  }
  const target = await resolveRepositoryTarget(env, client, { ...resource, kind, resource_id: nativeDecimalIdentity(data.id), number });
  const base = kind === "pull_request" && plainObject(data.base) ? data.base.repo : undefined;
  if (plainObject(base)) {
    if (base.full_name !== target.repository) throw plainError("Claim Pull Request repository identity mismatch");
    const identity = nativeDecimalIdentity(base.id);
    if (has(target, "repository_id") && target.repository_id !== identity) throw plainError("Claim Pull Request repository identity changed");
    target.repository_id = identity;
  }
  return target;
}

/** Parses an absolute URL as JavaScript does; failures are Go's text. @param {string} value @param {string} message @returns {URL} */
function parseURL(value, message) {
  try {
    return new URL(value);
  } catch {
    throw plainError(message);
  }
}

/** The owner/name a git push URL targets on the configured GitHub server. @param {Env} env @param {string} remote @returns {string} */
function gitPushRepository(env, remote) {
  const expected = parseURL(env.GITHUB_SERVER_URL || "https://github.com", "Invalid URL");
  let hostname;
  let pathname;
  if (PATTERNS.gitRemoteURL.test(remote)) {
    const parsed = parseURL(remote, "Invalid URL");
    ({ hostname, pathname } = parsed);
    if (parsed.port !== expected.port) throw plainError("Claim git push uses an unapproved server");
  } else {
    const match = PATTERNS.scpRemote.exec(remote);
    if (!match) throw plainError("Claim git push target is not a canonical GitHub remote");
    [, hostname, pathname] = match;
  }
  if (hostname.toLowerCase() !== expected.hostname.toLowerCase()) throw plainError("Claim git push uses an unapproved server");
  const repository = pathname.replace(/^\/+/, "").replace(/\.git$/, "");
  if (!PATTERNS.canonicalRepository.test(repository)) throw plainError("Claim git push repository is invalid");
  return repository;
}

/**
 * Authorizes a push to branch of repository and binds the branch's file targets to the native Git write operations while fn runs.
 * @template T @param {ClaimExecution} x @param {string} repository @param {string} branch @param {string[]} paths @param {() => T | Promise<T>} fn @returns {Promise<T>}
 */
async function withGitEffects(x, repository, branch, paths, fn) {
  await x.assertAuthorized({ type: "work_queue_git_effect", claim_handle: x.identity.claim_handle, repo: repository, branch_name: branch }, true);
  const target = await resolveRepositoryTarget(x.runtime.env, x.client, { repository, ref: `refs/heads/${branch}` });
  const unique = [...new Set(paths)];
  const resources = unique.length === 0 ? [target] : unique.map(path => ({ ...target, path }));
  return x.withResourceEffects(resources, GIT_EFFECT_OPERATIONS, fn);
}

/**
 * Every repository a push to remote reaches; each must be one the Claim may write, on its branch.
 * @param {ClaimExecution} x @param {string} remote @param {string} cwd @param {string} branch @returns {Promise<string[]>}
 */
async function authorizeGitPush(x, remote, cwd, branch) {
  remote ||= "origin";
  const direct = PATTERNS.gitRemoteURL.test(remote) || remote.includes(":");
  if (!direct && !PATTERNS.gitRemoteAlias.test(remote)) throw plainError("Claim git remote alias is invalid");
  const alias = `gh-aw-scope-${randomBytes(16).toString("hex")}`;
  const args = direct ? ["-c", `remote.${alias}.url=${remote}`, "remote", "-v"] : ["remote", "get-url", "--push", "--all", "--", remote];
  let resolved;
  try {
    resolved = localGit(args, { cwd, env: x.runtime.env });
  } catch (/** @type {any} */ failure) {
    throw plainError(`Failed to resolve Claim git remote: ${typeof failure.status === "number" ? `exit status ${failure.status}` : failure.message}`);
  }
  if (utf8Length(resolved) > 8192) throw plainError("Claim git remote targets exceed the byte bound");
  const prefix = `${alias}\t`;
  const urls = direct
    ? resolved
        .split("\n")
        .filter(line => line.startsWith(prefix) && line.endsWith(" (push)"))
        .map(line => line.slice(prefix.length, -" (push)".length))
    : resolved
        .trim()
        .split("\n")
        .filter(line => line !== "");
  if (urls.length === 0 || urls.length > 128) throw plainError("Claim git remote targets exceed the count bound");
  const repositories = [];
  for (const url of urls) {
    const repository = gitPushRepository(x.runtime.env, url);
    await withGitEffects(x, repository, branch, [], () => undefined);
    repositories.push(repository);
  }
  return repositories;
}

// ---------------------------------------------------------------------------
// REST effects
// ---------------------------------------------------------------------------

/** The origin of a URL: scheme, host and non-default port. @param {URL} parsed @returns {string} */
function urlOrigin(parsed) {
  return `${parsed.protocol}//${parsed.hostname.toLowerCase()}${parsed.port ? `:${parsed.port}` : ""}`;
}

/** A route or URL without its method prefix. @param {string} route @returns {string} */
function stripMethod(route) {
  return route.replace(PATTERNS.routeMethodPrefix, "");
}

/** The decoded path of a route or URL. @param {string} route @returns {string} */
function nativePathname(route) {
  const target = stripMethod(route);
  let pathname = target;
  if (PATTERNS.absoluteHTTP.test(target)) {
    pathname = parseURL(target, "Claim API target is not a valid URL").pathname || "/";
  } else if (/[?#]/.test(target)) {
    pathname = target.slice(0, target.search(/[?#]/));
  }
  try {
    return pathname
      .split("/")
      .map(segment => decodeURIComponent(segment))
      .join("/");
  } catch {
    throw plainError("Claim native target has malformed path encoding");
  }
}

/**
 * The repository a REST route addresses: its concrete /repos/{owner}/{repo} segment, else the owner and repo parameters of a templated route.
 * @param {Env} env @param {string} route @param {JSONObject} parameters @returns {string}
 */
function repositoryFromRoute(env, route, parameters) {
  const approved = parseURL(envAPIRaw(env), "Claim API target is not a valid URL");
  if (PATTERNS.absoluteHTTP.test(route) && urlOrigin(parseURL(route, "Claim API target is not a valid URL")) !== urlOrigin(approved)) {
    throw plainError("Claim effects cannot use an unapproved API origin");
  }
  const decoded = nativePathname(route);
  const prefix = approved.pathname.replace(/\/$/, "");
  const pathname = prefix !== "" && decoded.startsWith(`${prefix}/`) ? decoded.slice(prefix.length) : decoded;
  const match = PATTERNS.routeRepository.exec(pathname);
  if (match) return `${match[1]}/${match[2]}`;
  if ((pathname !== "" && !PATTERNS.templateRepository.test(pathname)) || typeof parameters.owner !== "string" || typeof parameters.repo !== "string") {
    throw plainError("Claim effect has no independently resolved repository target");
  }
  return `${parameters.owner}/${parameters.repo}`;
}

/** Refuses base URL overrides and foreign-origin routes. @param {Env} env @param {string} route @param {JSONObject} parameters */
function assertAPIOrigin(env, route, parameters) {
  const approved = parseURL(envAPIRaw(env), "Claim API target is not a valid URL");
  if (has(parameters, "baseUrl")) {
    const base = parseURL(typeof parameters.baseUrl === "string" ? parameters.baseUrl : "", "Claim API target is not a valid URL");
    if (base.href.replace(/\/$/, "") !== approved.href.replace(/\/$/, "")) throw plainError("Claim clients cannot override the approved API base URL");
  }
  const target = stripMethod(route);
  if (target.startsWith("//") || (PATTERNS.scheme.test(target) && urlOrigin(parseURL(target, "Claim API target is not a valid URL")) !== urlOrigin(approved))) {
    throw plainError("Claim clients cannot use an unapproved API origin");
  }
}

/** Classifies a REST write by its Octokit method and route. @param {string[]} names @param {string} route @param {JSONObject} parameters @returns {string} */
function restEffectKind(names, route, parameters) {
  const name = names[names.length - 1];
  const namespace = names.length > 1 ? names[1] : "";
  if (namespace === "git" && Object.hasOwn(GIT_EFFECT_KINDS, name)) return GIT_EFFECT_KINDS[name];
  if (PATTERNS.coverageRoute.test(route)) return "code_coverage";
  if (namespace === "codeScanning" && name === "uploadSarif") return "sarif";
  if (scalarText(parameters.comment_id) !== "" || PATTERNS.commentName.test(name) || PATTERNS.commentsRoute.test(route)) return "comment";
  if (namespace === "pulls") return "pull_request";
  if (namespace === "issues") return "issue";
  if (PATTERNS.checkRunsRoute.test(route)) return "check_run";
  if (PATTERNS.releasesRoute.test(route)) return "release";
  if (PATTERNS.deploymentsRoute.test(route)) return "deployment";
  if (PATTERNS.issuesRoute.test(route)) return "issue";
  if (PATTERNS.pullsRoute.test(route)) return "pull_request";
  return "unknown";
}

/** The concrete capture of pattern in pathname, unless it is still templated. @param {RegExp} pattern @param {string} pathname @returns {string | undefined} */
function concreteCapture(pattern, pathname) {
  const match = pattern.exec(pathname);
  return match && !match[1].includes("{") ? match[1] : undefined;
}

/**
 * Independently resolves the native target of a REST write: only selectors the endpoint consumes supply authority.
 * @param {ClaimExecution} x @param {string} route @param {JSONObject} parameters @param {string} namespace @param {JSONObject[] | null} compiled @returns {Promise<{number: number | null, resource: JSONObject}>}
 */
async function resolveRESTResource(x, route, parameters, namespace, compiled) {
  const env = x.runtime.env;
  const pathname = nativePathname(route);
  const concrete = pathname !== "" && !pathname.includes("{");
  const refs = PATTERNS.gitRefs.test(pathname);
  /** @type {JSONObject} */
  const resource = {};
  for (const field of SELECTOR_PARAMETERS) {
    if (has(parameters, field)) resource[field] = parameters[field];
  }
  if (has(parameters, "ref") && (refs || PATTERNS.sarifUpload.test(pathname) || PATTERNS.coverageUpload.test(pathname) || (pathname === "" && (namespace === "git" || namespace === "codeScanning")))) {
    resource.ref = parameters.ref;
  }
  if (has(parameters, "path") && (PATTERNS.contents.test(pathname) || (pathname === "" && namespace === "repos"))) resource.path = parameters.path;
  const pullCreation = PATTERNS.pullCreation.test(pathname) || (pathname === "" && namespace === "pulls");
  if (pullCreation && compiled?.some(target => has(target, "ref"))) {
    const head = typeof parameters.head === "string" ? parameters.head : "";
    if (head === "" || head.includes(":") || parameters.head_repo != null) throw plainError("Claim pull head requires an independently resolved native branch repository");
    resource.ref = `refs/heads/${head}`;
  }
  const path = concreteCapture(PATTERNS.concretePath, pathname);
  if (path !== undefined) {
    if (has(resource, "path") && resource.path !== path) throw plainError("Claim native file path conflicts with its request selector");
    resource.path = path;
  }
  const ref = concreteCapture(PATTERNS.concreteRef, pathname);
  if (ref !== undefined) {
    if (has(resource, "ref")) {
      if (typeof resource.ref !== "string") throw queueError("request_invalid", "resource.ref must be a string");
      if (resource.ref.replace(/^refs\//, "") !== ref.replace(/^refs\//, "")) throw plainError("Claim native ref conflicts with its request selector");
    }
    resource.ref = ref;
  }
  if (refs && !has(resource, "ref")) throw plainError("Claim native ref has no resolved effect selector");
  if (has(parameters, "branch") && has(resource, "path")) {
    if (typeof parameters.branch !== "string" || parameters.branch === "") throw plainError("Claim native branch is not a resolved string");
    const branchRef = `refs/heads/${parameters.branch}`;
    if (has(resource, "ref") && resource.ref !== branchRef) throw plainError("Claim native branch conflicts with its request selector");
    resource.ref = branchRef;
  }
  /** @type {unknown} */
  let number;
  const concreteNumber = PATTERNS.concreteNumber.exec(pathname);
  if (concreteNumber) {
    number = concreteNumber[1];
  } else if (!concrete) {
    number = NUMBER_PARAMETERS.map(key => parameters[key]).find(value => value != null);
  }
  const commentRoute = PATTERNS.commentRoute.exec(pathname);
  const commentID = commentRoute ? commentRoute[2] : concrete ? undefined : parameters.comment_id;
  if (commentID != null) {
    const commentText = scalarText(commentID);
    if (commentText === "") throw queueError("request_invalid", "comment_id must be a string or an integer");
    const repository = repositoryFromRoute(env, route, parameters);
    const [owner, name] = splitRepository(repository);
    const pulls = commentRoute ? commentRoute[1] === "pulls" : namespace === "pulls";
    const collection = pulls ? "pulls" : "issues";
    const data = await restGet(x.client, `/repos/${owner}/${name}/${collection}/comments/${encodeURIComponent(commentText)}`);
    if (!plainObject(data) || scalarText(data.id) !== commentText) throw plainError("Claim comment target identity mismatch");
    const parent = data[pulls ? "pull_request_url" : "issue_url"];
    const prefix = `${envAPIBase(env)}/repos/${repository}/${collection}/`;
    if (typeof parent !== "string" || !parent.startsWith(prefix) || !DECIMAL_PATTERN.test(parent.slice(prefix.length))) throw plainError("Claim comment target has no independently resolved parent");
    number = parent.slice(prefix.length);
    resource.comment_id = commentID;
  }
  /** @type {number | null} */
  let resolvedNumber = null;
  if (number !== undefined) {
    const identity = nativeDecimalIdentity(number);
    const value = Number(identity);
    if (!Number.isSafeInteger(value)) throw plainError("Claim resource number is invalid");
    resolvedNumber = value;
    const repository = repositoryFromRoute(env, route, parameters);
    const [owner, name] = splitRepository(repository);
    const pulls = namespace === "pulls" || pathname.includes("/pulls/");
    const data = await restGet(x.client, `/repos/${owner}/${name}/${pulls ? "pulls" : "issues"}/${identity}`);
    if (!plainObject(data) || safeInteger(data.number) !== value) throw plainError("Claim effect parent identity mismatch");
    Object.assign(resource, await resolveParentResourceTarget(env, x.client, { repository, kind: pulls ? "pull_request" : "issue", number: value }, data));
  }
  const run = PATTERNS.actionsRun.exec(pathname);
  if (run) {
    resource.target_run_id = run[1];
  } else if (has(parameters, "run_id") && !concrete) {
    resource.target_run_id = parameters.run_id;
  }
  if (typeof resource.ref === "string" && PATTERNS.headsTags.test(resource.ref)) resource.ref = `refs/${resource.ref}`;
  /** @type {JSONObject} */
  const target = { ...resource, repository: repositoryFromRoute(env, route, parameters) };
  if (resolvedNumber !== null) target.number = resolvedNumber;
  const resolved = has(resource, "repository_id") ? canonicalResourceTarget(env, target) : await resolveRepositoryTarget(env, x.client, target);
  return { number: resolvedNumber, resource: resolved };
}

/**
 * One resolved target of an effect, re-proved against the ledger and the profile's effect scope.
 * @param {ClaimExecution} x @param {string} repository @param {unknown} number a resolved resource number; undefined or null for none @param {JSONObject} resource @returns {Promise<JSONObject>}
 */
async function authorizeTarget(x, repository, number, resource) {
  if (x.targetRepository && repository !== x.targetRepository) throw plainError("Claim adapter effect target conflicts with its fixed repository");
  const { run_id: _runID, ...fields } = resource;
  /** @type {JSONObject} */
  const message = { ...fields, type: "work_queue_resource_effect", claim_handle: x.identity.claim_handle, repo: repository };
  /** @type {JSONObject} */
  const targetFields = { ...resource, repository };
  if (number != null) {
    message.item_number = number;
    targetFields.number = number;
  }
  const target = canonicalResourceTarget(x.runtime.env, targetFields);
  await x.authorize(message, { effect: true, resource: target, hasResource: true, requireCompletion: true });
  return target;
}

/** The compiled adapter targets of a REST call, if any. @param {ClaimExecution} x @param {RestEffectCall} call @returns {JSONObject[] | null} */
function compiledRESTResources(x, call) {
  for (const operation of [call.names.join("."), `request:${call.method} ${stripMethod(call.route)}`, `request:${call.method} ${stripMethod(call.url)}`]) {
    const targets = x.resourceEffects(operation);
    if (targets != null) return targets;
  }
  return null;
}

/**
 * Decides one REST call: reads pass, writes are resolved and every target is authorized before the write is recorded. A write's record always carries its expected state.
 * @param {ClaimExecution} x @param {RestEffectCall} call @returns {Promise<EffectGate>}
 */
async function gateREST(x, call) {
  const env = x.runtime.env;
  const params = call.params ?? {};
  if (call.names[0] === "paginate") {
    if (call.method !== "GET") throw plainError("Claim effect clients only paginate explicit read endpoints");
    assertAPIOrigin(env, call.route, params);
    return { kind: "read" };
  }
  assertAPIOrigin(env, call.route, params);
  if (["GET", "HEAD", "OPTIONS"].includes(call.method)) return { kind: "read" };
  assertAPIOrigin(env, call.url, params);
  const repository = repositoryFromRoute(env, call.url, params);
  const kind = restEffectKind(call.names, call.route, params);
  const compiled = compiledRESTResources(x, call);
  const name = call.names[call.names.length - 1];
  const namespace = call.names.length > 1 ? call.names[1] : "";
  const { number, resource } = await resolveRESTResource(x, call.url, params, namespace, compiled);
  const pathname = nativePathname(call.url);
  const gitWrite = namespace === "git" && ["createBlob", "createTree", "createCommit"].includes(name);
  const treeMutation = (namespace === "git" && name === "createTree") || PATTERNS.gitTrees.test(pathname);
  const stagedGitObject = gitWrite || PATTERNS.gitObjects.test(pathname);
  const releaseAsset = PATTERNS.releaseAsset.test(pathname);
  const semanticFileAdapter =
    stagedGitObject ||
    (namespace === "git" && (name === "createRef" || name === "updateRef")) ||
    ((call.method === "POST" || call.method === "PATCH") && PATTERNS.gitRefs.test(pathname)) ||
    kind === "sarif" ||
    kind === "code_coverage" ||
    (namespace === "pulls" && name === "create") ||
    (call.method === "POST" && PATTERNS.pullCreation.test(pathname)) ||
    PATTERNS.semanticUpload.test(pathname) ||
    releaseAsset;
  const resources = compiled ?? [resource];
  /** @type {JSONObject[]} */
  const targets = [];
  for (const target of resources) {
    if (compiled) {
      if (Object.keys(resource).some(field => target[field] !== resource[field])) throw plainError("Native adapter operation conflicts with its independently resolved Claim target");
      if (Object.keys(target).some(field => !has(resource, field) && !((field === "path" && semanticFileAdapter) || (field === "ref" && (stagedGitObject || releaseAsset))))) {
        throw plainError("Native adapter operation omits its protected Claim target selector");
      }
    }
    if (!treeMutation || compiled) targets.push(await authorizeTarget(x, repository, number, target));
  }
  if (treeMutation) {
    const entries = params.tree;
    if (!Array.isArray(entries) || entries.length < 1 || entries.length > 4096) throw plainError("Claim git tree requires a bounded concrete path set");
    for (const entry of entries) {
      const path = plainObject(entry) && typeof entry.path === "string" ? entry.path : "";
      if (path === "") throw plainError("Claim git tree has an unresolved effect path");
      let matched = 0;
      for (const target of resources) {
        if (has(target, "path") && target.path !== path) continue;
        matched++;
        // A compiled target was already authorized with this exact path.
        if (!compiled || target.path !== path) targets.push(await authorizeTarget(x, repository, number, { ...target, path }));
      }
      if (matched === 0) throw plainError("Claim git tree path is outside its protected adapter target set");
    }
  }
  const body = plainObject(call.body) ? call.body : {};
  /** @type {JSONObject} */
  const expected = {};
  for (const field of ENUMS.ExpectedEffectField) {
    if (has(body, field)) expected[field] = structuredClone(body[field]);
  }
  if (kind === "git_ref") {
    if (has(resource, "ref")) expected.ref = resource.ref;
    if (has(body, "sha")) expected.sha = body.sha;
  }
  return { kind: "write", record: { repository, number, kind, expected }, targets };
}

/** The path of a resolved request URL relative to the API base. @param {Env} env @param {string} requestURL @returns {string} */
function apiRequestPath(env, requestURL) {
  const target = stripMethod(requestURL);
  const base = envAPIBase(env);
  return target.startsWith(base) ? target.slice(base.length) : target;
}

/**
 * Wait for a newly created Git object or ref to propagate. For tree writes,
 * only a definitive rejection naming the content-verified blob is retryable.
 * @template T
 * @param {(attempt: number) => Promise<T>} request
 * @param {string} [blobSHA] Omitted for readback GETs.
 * @param {(status: number, retry: number, delay: number) => void} [onRetry]
 * @returns {Promise<T>}
 */
async function withGitVisibility(request, blobSHA, onRetry) {
  for (let attempt = 0; ; attempt++) {
    try {
      return await request(attempt);
    } catch (error) {
      const message = /** @type {any} */ error?.data?.message;
      // GitHub's observed 422 wording is deliberately matched exactly; unknown rejections fail closed.
      const retryable = blobSHA === undefined ? httpStatus(error) === 404 : httpStatus(error) === 422 && message === `tree.sha ${blobSHA} is not a valid blob`;
      if (!retryable || attempt >= 4) throw error;
      const delay = 500 * 2 ** attempt;
      onRetry?.(blobSHA === undefined ? 404 : 422, attempt + 1, delay);
      await new Promise(resolve =>
        setTimeout(function gitVisibilityRetry() {
          resolve(undefined);
        }, delay)
      );
    }
  }
}

/** @param {ClaimExecution} x */
const gitVisibilityLogger = x => (/** @type {number} */ status, /** @type {number} */ retry, /** @type {number} */ delay) => x.runtime.core.info(`Claim Git visibility retry: status ${status}, retry ${retry}, delay ${delay}ms`);

/** Gates, records and performs one REST call, returning its data object (null for a body that is not an object). @param {ClaimExecution} x @param {RestEffectCall} call @param {string} [verifiedBlob] @returns {Promise<JSONObject | null>} */
async function restWrite(x, call, verifiedBlob) {
  const gate = await gateREST(x, call);
  const record = gate.record;
  const attempt = record ? x.record({ repository: record.repository, number: record.number, kind: record.kind, expected: record.expected, outcome: "unknown" }) : null;
  const send = async (retry = 0) => {
    if (retry) await gateREST(x, call);
    return rest(x.client, call.method, apiRequestPath(x.runtime.env, call.url), { body: call.body ?? undefined });
  };
  const response = verifiedBlob && record?.kind === "git_tree" ? await withGitVisibility(send, verifiedBlob, gitVisibilityLogger(x)) : await send();
  const data = plainObject(response) ? response : null;
  if (attempt && record) {
    const fields = data ?? {};
    attempt.outcome = "succeeded";
    if (memberInt(fields, "number")) attempt.number = fields.number;
    const id = scalarText(fields.id);
    if (id !== "" && id !== "0") attempt.id = id;
    if (record.kind.startsWith("git_")) {
      const sha = memberString(fields, "sha") || (plainObject(fields.object) ? memberString(fields.object, "sha") : "");
      if (sha !== "") attempt.id = sha;
    }
  }
  return data;
}

/**
 * Builds and performs an Octokit endpoint call: template is the route with {placeholders}, parameters the method arguments (URL fields and body).
 * @param {ClaimExecution} x @param {string[]} names @param {string} method @param {string} template @param {JSONObject} parameters @param {string} [verifiedBlob] @returns {Promise<JSONObject | null>}
 */
async function restCall(x, names, method, template, parameters, verifiedBlob) {
  const used = new Set();
  /** @type {Error | undefined} */
  let failure;
  const path = template.replace(ROUTE_FIELDS, (_field, key) => {
    used.add(key);
    if (!Object.hasOwn(parameters, key)) {
      failure = plainError(`Claim native request is missing its ${key} parameter`);
      return "";
    }
    const text = scalarText(parameters[key]);
    if (text === "") {
      failure = queueError("request_invalid", `Claim native request parameter ${key} must be a non-empty string or an integer`);
      return "";
    }
    return encodeURIComponent(text);
  });
  if (failure) throw failure;
  const body = Object.fromEntries(Object.entries(parameters).filter(([key]) => !used.has(key)));
  const params = Object.fromEntries(Object.entries(parameters).filter(([key]) => !(used.has(key) && NATIVE_SELECTORS.includes(key))));
  /** @type {RestEffectCall} */
  const call = { names, method, route: names[0] === "request" ? `${method} ${template}` : template, url: envAPIBase(x.runtime.env) + path, params };
  if (method !== "GET" && Object.keys(body).length > 0) call.body = body;
  return restWrite(x, call, verifiedBlob);
}

// ---------------------------------------------------------------------------
// GraphQL effects
// ---------------------------------------------------------------------------

/** A sticky copy of an anchored pattern, matching at lastIndex. @param {RegExp} pattern @returns {RegExp} */
function sticky(pattern) {
  return new RegExp(pattern.source.replace(/^\^/, ""), `${pattern.flags}y`);
}

const GRAPH_STRING = sticky(PATTERNS.graphStringToken);
const GRAPH_NAME = sticky(PATTERNS.graphNameToken);
const GRAPH_NUMBER = sticky(PATTERNS.graphNumberToken);
const LINE_END = /[\r\n]/g;

/** The match of a sticky pattern at offset, or "". @param {RegExp} pattern @param {string} text @param {number} offset @returns {string} */
function tokenAt(pattern, text, offset) {
  pattern.lastIndex = offset;
  return pattern.exec(text)?.[0] ?? "";
}

/** The block string token at start, or "" when it is unterminated; \""" escapes a delimiter inside it. @param {string} query @param {number} start @returns {string} */
function graphBlockString(query, start) {
  for (let offset = start + 3; offset < query.length; offset++) {
    if (query.startsWith('\\"""', offset)) {
      offset += 3;
    } else if (query.startsWith('"""', offset)) {
      return query.slice(start, offset + 3);
    }
  }
  return "";
}

/** The tokens of a GraphQL document: comments and insignificant commas are dropped; strings (block strings included) are single tokens. @param {string} query @returns {string[]} */
function graphTokens(query) {
  const tokens = [];
  for (let offset = 0; offset < query.length;) {
    const char = String.fromCodePoint(query.codePointAt(offset) ?? 0);
    if (char === "," || isSpace(char)) {
      offset += char.length;
      continue;
    }
    if (char === "#") {
      // A comment ends at any GraphQL line terminator: LF, CR or CRLF.
      LINE_END.lastIndex = offset;
      const end = LINE_END.exec(query);
      offset = end ? end.index + 1 : query.length;
      continue;
    }
    let token;
    if (query.startsWith('"""', offset)) {
      token = graphBlockString(query, offset);
    } else if (char === '"') {
      token = tokenAt(GRAPH_STRING, query, offset);
    } else if (query.startsWith("...", offset)) {
      token = "...";
    } else if ("!$&():=@[]{|}".includes(char)) {
      token = char;
    } else if (char === "-" || (char >= "0" && char <= "9")) {
      token = tokenAt(GRAPH_NUMBER, query, offset);
    } else {
      token = tokenAt(GRAPH_NAME, query, offset);
    }
    if (token === "") throw plainError("Unsupported Claim GraphQL operation syntax");
    tokens.push(token);
    offset += token.length;
    if (tokens.length > 32768) throw plainError("Claim GraphQL operation size exceeded");
  }
  return tokens;
}

/** Sets an own enumerable member (a "__proto__" key included). @param {JSONObject} record @param {string} key @param {unknown} value */
function defineMember(record, key, value) {
  Object.defineProperty(record, key, { value, enumerable: true, writable: true, configurable: true });
}

/**
 * The arguments each root field of a mutation actually consumes; node and repository arguments must be variable-bound.
 * @param {string} query @param {JSONObject} variables @returns {{field: string, args: JSONObject}[]}
 */
function mutationArguments(query, variables) {
  const tokens = graphTokens(query);
  // A gated mutation is plain fields and arguments: no fragments, directives or block strings.
  if (tokens.some(token => token.startsWith('"""') || ["...", "@", "&", "|"].includes(token))) throw plainError("Unsupported Claim GraphQL operation syntax");
  let cursor = 0;
  const at = () => tokens[cursor] ?? "";
  const next = () => tokens[cursor++];
  /** @param {string} token */
  const expect = token => {
    if (next() !== token) throw plainError("Malformed Claim GraphQL operation");
  };
  const name = () => {
    const token = next() ?? "";
    if (PATTERNS.graphNameToken.exec(token)?.[0] !== token) throw plainError("Malformed Claim GraphQL field");
    return token;
  };
  /** The members up to close, each value at depth. @param {string} close @param {number} depth @returns {JSONObject} */
  const members = (close, depth) => {
    /** @type {JSONObject} */
    const result = {};
    while (at() !== close) {
      const key = name();
      expect(":");
      const variableBound = at() === "$";
      if (Object.hasOwn(result, key)) throw plainError("Duplicate Claim GraphQL argument");
      defineMember(result, key, value(depth));
      if (PATTERNS.graphNodeIDKey.test(key) && !variableBound) throw plainError("Claim GraphQL effects require variable-bound node targets");
      if (key === "repositoryNameWithOwner" && !variableBound) throw plainError("Claim GraphQL effects require variable-bound repositories");
    }
    expect(close);
    return result;
  };
  /** @param {number} depth @returns {unknown} */
  const value = depth => {
    if (depth > 16) throw plainError("Claim GraphQL argument depth exceeded");
    switch (at()) {
      case "$": {
        cursor++;
        const variable = name();
        if (!has(variables, variable)) throw plainError("Missing Claim GraphQL variable");
        return variables[variable];
      }
      case "{":
        cursor++;
        return members("}", depth + 1);
      case "[": {
        cursor++;
        const result = [];
        while (at() !== "]") {
          if (cursor >= tokens.length) throw plainError("Malformed Claim GraphQL value");
          result.push(value(depth + 1));
        }
        expect("]");
        return result;
      }
    }
    const token = next();
    if (token === undefined || "{}():!$=[]".includes(token[0])) throw plainError("Malformed Claim GraphQL value");
    if (token.startsWith('"')) return decodeStrict(token);
    return token === "null" ? null : token === "true" ? true : token === "false" ? false : token;
  };
  expect("mutation");
  if (at() !== "{" && at() !== "(") {
    name();
  }
  if (at() === "(") {
    let depth = 0;
    do {
      const token = next();
      if (token === undefined) throw plainError("Malformed Claim GraphQL variable definitions");
      depth += token === "(" ? 1 : token === ")" ? -1 : 0;
    } while (depth !== 0);
  }
  /** @type {{field: string, args: JSONObject}[]} */
  const roots = [];
  /** @param {number} depth */
  const selection = depth => {
    if (depth > 32) throw plainError("Claim GraphQL selection depth exceeded");
    expect("{");
    while (at() !== "}") {
      if (cursor >= tokens.length) throw plainError("Malformed Claim GraphQL field");
      let field = name();
      if (at() === ":") {
        cursor++;
        field = name();
      }
      let args = {};
      if (at() === "(") {
        cursor++;
        args = members(")", 0);
      }
      if (depth === 0) roots.push({ field, args });
      if (at() === "{") {
        selection(depth + 1);
      }
    }
    expect("}");
  };
  selection(0);
  if (cursor !== tokens.length || roots.length === 0) throw plainError("Claim GraphQL effects require one explicit mutation operation");
  return roots;
}

/** The members of a JSON container as [key, value] pairs: object keys in Go order, array indices as decimal keys; [] for a scalar. @param {unknown} value @returns {[string, unknown][]} */
function jsonEntries(value) {
  if (Array.isArray(value)) return value.map((nested, index) => [String(index), nested]);
  return plainObject(value) ? sortedKeys(value).map(key => [key, value[key]]) : [];
}

/** @param {unknown} value @returns {boolean} */
function isContainer(value) {
  return Array.isArray(value) || plainObject(value);
}

/** Gathers the node IDs a mutation's arguments name. @param {unknown} value @param {string[]} ids @param {number} depth */
function collectNodeIDs(value, ids, depth) {
  if (depth > 16) throw plainError("Claim effect target depth exceeded");
  for (const [key, nested] of jsonEntries(value)) {
    if (PATTERNS.clientMutationKey.test(key)) continue;
    if (PATTERNS.graphNodeIDKey.test(key)) {
      for (const id of Array.isArray(nested) ? nested : [nested]) {
        if (typeof id !== "string" || id === "" || utf8Length(id) > 256) throw plainError("Claim effect node target is invalid");
        if (!ids.includes(id)) ids.push(id);
      }
    } else if (isContainer(nested)) {
      collectNodeIDs(nested, ids, depth + 1);
    }
    if (ids.length > 128) throw plainError("Claim effect target count exceeded");
  }
}

/** A resolved transport object: undefined is {}, a non-object fails. @param {unknown} value @returns {JSONObject} */
function resolvedObject(value) {
  if (value === undefined) return {};
  if (!plainObject(value)) throw plainError("Claim transport requires resolved object parameters");
  return value;
}

/** The refs and paths a root mutation writes. @param {string} field @param {JSONObject} input @returns {{refs: string[], paths: string[]}} */
function graphCommitTargets(field, input) {
  const refs = [];
  const paths = [];
  if (field === "createCommitOnBranch") {
    const branch = input.branch;
    if (!plainObject(branch)) throw plainError("Claim GraphQL commit has no resolved branch");
    if (has(branch, "repositoryNameWithOwner")) {
      if (typeof branch.branchName !== "string" || branch.branchName === "") throw plainError("Claim GraphQL commit has no resolved branch name");
      refs.push(`refs/heads/${branch.branchName}`);
    } else if (typeof branch.id !== "string" || branch.id === "") {
      throw plainError("Claim GraphQL commit has no resolved branch target");
    }
    if (has(input, "fileChanges")) {
      const changes = input.fileChanges;
      if (!plainObject(changes)) throw plainError("Claim GraphQL commit has no resolved file changes");
      for (const key of ["additions", "deletions"]) {
        if (!has(changes, key)) continue;
        const items = changes[key];
        if (!Array.isArray(items) || items.length > 4096) throw plainError("Claim GraphQL commit requires bounded file changes");
        for (const change of items) {
          if (!plainObject(change) || typeof change.path !== "string" || change.path === "") throw plainError("Claim GraphQL commit has an unresolved file path");
          paths.push(change.path);
        }
      }
      if (paths.length > 4096) throw plainError("Claim GraphQL commit path count exceeded");
    }
  }
  if (field === "createRef" || field === "updateRefs") {
    const updates = field === "updateRefs" ? input.refUpdates : [input];
    if (!Array.isArray(updates) || updates.length === 0 || updates.length > 128) throw plainError("Claim GraphQL ref requires bounded native names");
    for (const update of updates) {
      const name = plainObject(update) && typeof update.name === "string" ? update.name : "";
      if (!name.startsWith("refs/") || name.length <= 5) throw plainError("Claim GraphQL ref has no resolved native name");
      refs.push(name);
    }
  }
  return { refs, paths };
}

/**
 * The native target of one resolved GraphQL node.
 * @param {JSONObject} node @param {string} host the configured host, "" when the API is not trusted @returns {{repository: string, number: string | undefined, target: JSONObject}}
 */
function graphNodeTarget(node, host) {
  const typename = node.__typename;
  const nested = ["issue", "pullRequest", "discussion"].map(key => node[key]).find(plainObject);
  const resource = resolvedObject(nested ?? node);
  const nativeRepository = resolvedObject(resource.repository);
  let repository = typeof nativeRepository.nameWithOwner === "string" ? nativeRepository.nameWithOwner : "";
  if (repository === "" && typename === "Repository" && typeof node.nameWithOwner === "string") repository = node.nameWithOwner;
  if (repository === "") throw plainError("Unsupported Claim GraphQL effect resource");
  /** @type {JSONObject} */
  const target = {};
  if (resource.__typename === "Issue") {
    target.kind = "issue";
  } else if (resource.__typename === "PullRequest") {
    target.kind = "pull_request";
  }
  if (has(resource, "databaseId") && typename !== "Repository") target.resource_id = nativeDecimalIdentity(resource.databaseId);
  if (typename === "Repository") {
    target.repository_id = nativeDecimalIdentity(node.databaseId);
  } else if (has(nativeRepository, "databaseId")) {
    target.repository_id = nativeDecimalIdentity(nativeRepository.databaseId);
  }
  if ((typename === "IssueComment" || typename === "PullRequestReviewComment") && has(node, "databaseId")) target.comment_id = nativeDecimalIdentity(node.databaseId);
  if (host !== "") target.host = host;
  if (typename === "Ref") {
    const name = typeof node.name === "string" ? node.name : "";
    const prefix = typeof node.prefix === "string" ? node.prefix : "";
    if (name === "" || !prefix.startsWith("refs/") || !prefix.endsWith("/")) throw plainError("Claim GraphQL Ref has no resolved native name");
    target.ref = prefix + name;
  }
  return { repository, number: has(resource, "number") ? nativeDecimalIdentity(resource.number) : undefined, target };
}

/** Authorizes every repository, node, ref and path a mutation writes. @param {ClaimExecution} x @param {string} query @param {JSONObject} variables @returns {Promise<{repositories: string[], targets: JSONObject[]}>} */
async function gateGraphMutation(x, query, variables) {
  const env = x.runtime.env;
  /** @type {string[]} */
  const repositories = [];
  /** @type {JSONObject[]} */
  const targets = [];
  /** @param {string} repository */
  const addRepository = repository => {
    if (!repositories.includes(repository)) repositories.push(repository);
  };
  for (const root of mutationArguments(query, variables)) {
    const { refs, paths } = graphCommitTargets(root.field, plainObject(root.args.input) ? root.args.input : {});
    /** @param {string} repository @param {unknown} number @param {JSONObject} target */
    const authorizeRoot = async (repository, number, target) => {
      for (const ref of refs.length > 0 ? refs : [target.ref]) {
        if (has(target, "ref") && ref !== target.ref) throw plainError("Claim GraphQL ref conflicts with its native node target");
        for (const path of paths.length > 0 ? paths : [undefined]) {
          const scoped = { ...target };
          if (ref != null) scoped.ref = ref;
          if (path !== undefined) scoped.path = path;
          targets.push(await authorizeTarget(x, repository, number, scoped));
        }
      }
    };
    /** @type {string[]} */
    const ids = [];
    collectNodeIDs(root.args, ids, 0);
    let named = 0;
    /** @param {unknown} value @param {number} depth */
    const namedRepositories = async (value, depth) => {
      if (depth > 16) throw plainError("Claim effect target depth exceeded");
      for (const [key, nested] of jsonEntries(value)) {
        if (key === "repositoryNameWithOwner") {
          if (typeof nested !== "string") throw plainError("Claim GraphQL repository target is invalid");
          await authorizeRoot(nested, undefined, await resolveRepositoryTarget(env, x.client, { repository: nested }));
          addRepository(nested);
          named++;
        } else if (isContainer(nested)) {
          await namedRepositories(nested, depth + 1);
        }
      }
    };
    await namedRepositories(root.args, 0);
    if (ids.length === 0) {
      if (named > 0) continue;
      throw plainError("Claim GraphQL effect has no resolved node targets");
    }
    const host = envAPITrusted(env) ? expectedGitHubHost(env.GITHUB_SERVER_URL ?? "") : "";
    const data = resolvedObject(await graphql(x.client, EFFECT_NODE_QUERY, { ids }));
    const nodes = data.nodes;
    if (!Array.isArray(nodes) || nodes.length !== ids.length) throw plainError("Claim GraphQL effect targets could not be independently resolved");
    for (const [index, value] of nodes.entries()) {
      const node = resolvedObject(value ?? null);
      if (node.id !== ids[index]) throw plainError("Claim GraphQL effect node identity mismatch");
      const { repository, number, target } = graphNodeTarget(node, host);
      await authorizeRoot(repository, number, target);
      addRepository(repository);
    }
  }
  return { repositories, targets };
}

/**
 * Whether a GraphQL document defines a mutation. Only its top-level definitions decide, so keywords in strings, comments or selections never do; a document whose definitions cannot be read is an error, never a read.
 * @param {string} query @returns {boolean}
 */
function isGraphMutation(query) {
  const tokens = graphTokens(query);
  const malformed = () => plainError("Malformed Claim GraphQL document");
  let mutation = false;
  let operations = 0;
  for (let index = 0; index < tokens.length;) {
    let kind = "query";
    if (tokens[index] !== "{") {
      kind = tokens[index];
      if (!ENUMS.GraphQLDocumentKind.includes(kind)) throw malformed();
      // The definition header runs to its selection set; braces in variable defaults are values.
      let parentheses = 0;
      while (index < tokens.length && (tokens[index] !== "{" || parentheses > 0)) {
        parentheses += tokens[index] === "(" ? 1 : tokens[index] === ")" ? -1 : 0;
        index++;
      }
      if (index === tokens.length) throw malformed();
    }
    let depth = 0;
    for (; index < tokens.length; index++) {
      if (tokens[index] === "{") {
        depth++;
      } else if (tokens[index] === "}" && --depth === 0) {
        index++;
        break;
      }
    }
    if (depth !== 0) throw malformed();
    mutation ||= kind === "mutation";
    if (kind !== "fragment") {
      operations++;
    }
  }
  if (operations === 0) throw malformed();
  return mutation;
}

/** The receipt ID of a GraphQL effect. @param {string} query @param {unknown} variables @param {unknown} response @returns {string} */
function graphEffectIdentity(query, variables, response) {
  return hashBytes(canonicalValue({ query, variables: variables ?? null, response: response ?? null }));
}

/**
 * The receipt fields of a single-root createCommitOnBranch mutation (its operation, branch and expected head; absent members stay absent), or null for any other operation.
 * @param {string} query @param {JSONObject} variables @returns {JSONObject | null}
 */
function commitOnBranchMutation(query, variables) {
  let roots;
  try {
    roots = mutationArguments(query, variables);
  } catch {
    return null;
  }
  if (roots.length !== 1 || roots[0].field !== "createCommitOnBranch") return null;
  const input = plainObject(roots[0].args.input) ? roots[0].args.input : {};
  const branch = plainObject(input.branch) ? input.branch : {};
  /** @type {JSONObject} */
  const fields = { operation: "createCommitOnBranch" };
  if (branch.branchName != null) fields.branch_name = branch.branchName;
  if (input.expectedHeadOid != null) fields.expected_head_oid = input.expectedHeadOid;
  return fields;
}

/** Gates and performs one GraphQL operation of the Claim's effect client. @param {ClaimExecution} x @param {string} query @param {JSONObject} variables @returns {Promise<unknown>} */
async function graphCall(x, query, variables) {
  if (!isGraphMutation(query)) return graphql(x.client, query, variables);
  const { repositories } = await gateGraphMutation(x, query, variables);
  const commit = commitOnBranchMutation(query, variables);
  const attempt = x.record({ repository: repositories.length === 1 ? repositories[0] : null, number: null, kind: "graphql", outcome: "unknown", ...commit });
  const response = await graphql(x.client, query, variables);
  attempt.id = graphEffectIdentity(query, variables, response);
  attempt.outcome = "succeeded";
  const oid = commit && plainObject(response) ? response.createCommitOnBranch?.commit?.oid : undefined;
  if (typeof oid === "string") attempt.commit = oid;
  return response;
}

// ---------------------------------------------------------------------------
// Handlers
// ---------------------------------------------------------------------------

/** The effect gate's decision on one client call of a Claim's effect client. @param {any} runtime @param {JSONObject} request @returns {Promise<EffectGate>} */
async function effectGate(runtime, request) {
  /** @type {ClaimExecution} */
  const x = await require("./work_queue_claim.cjs").openExecution(runtime, request);
  x.targetRepository = typeof request.target_repository === "string" ? request.target_repository : "";
  if (request.protocol === "graphql") {
    const query = typeof request.query === "string" ? request.query : "";
    const variables = plainObject(request.variables) ? request.variables : {};
    if (!isGraphMutation(query)) return { kind: "read" };
    const { repositories, targets } = await gateGraphMutation(x, query, variables);
    /** @type {EffectGate} */
    const gate = { kind: "write", record: { repository: repositories.length === 1 ? repositories[0] : null, number: null, kind: "graphql", ...commitOnBranchMutation(query, variables) } };
    if (targets.length > 0) gate.targets = targets;
    return gate;
  }
  if (!Array.isArray(request.names) || request.names.length === 0) throw plainError("Claim effect call requires its client property path");
  const method = typeof request.method === "string" ? request.method.toUpperCase() : "";
  const url = typeof request.url === "string" ? request.url : "";
  const route = typeof request.route === "string" && request.route !== "" ? request.route : url;
  /** @type {RestEffectCall} */
  const call = { names: request.names, method, route, url, params: plainObject(request.params) ? request.params : {}, body: request.body ?? null };
  if (Array.isArray(request.compiled_resources)) {
    // Go reads a non-object target as an empty one.
    const targets = request.compiled_resources.map(target => (plainObject(target) ? target : {}));
    x.resources = { targets, operations: [call.names.join("."), `request:${method} ${stripMethod(route)}`, `request:${method} ${stripMethod(url)}`] };
  }
  const gate = await gateREST(x, call);
  // Go omits an empty expected state and an empty target list.
  if (gate.record && Object.keys(gate.record.expected ?? {}).length === 0) delete gate.record.expected;
  if (gate.targets?.length === 0) delete gate.targets;
  return gate;
}

/** Authorizes a compiled adapter's concrete targets (or a branch's git writes) and returns them as bound. @param {any} runtime @param {JSONObject} request @returns {Promise<{targets: JSONObject[]}>} */
async function effectResources(runtime, request) {
  /** @type {ClaimExecution} */
  const x = await require("./work_queue_claim.cjs").openExecution(runtime, request);
  /** @type {JSONObject[]} */
  let targets = [];
  const capture = () => {
    targets = x.resources.targets;
  };
  if (request.git != null) {
    const git = request.git;
    await withGitEffects(x, git.repository ?? "", git.branch ?? "", git.paths ?? [], capture);
  } else {
    const resources = (request.resources ?? []).map((/** @type {unknown} */ resource) => {
      if (!plainObject(resource)) throw plainError("Claim effect target requires an independently resolved resource");
      return resource;
    });
    await x.withResourceEffects(resources, request.operations ?? [], capture);
  }
  return { targets };
}

/** Runs one Claim-scoped native effect handler through its adapter. @param {ClaimExecution} x @param {ClaimEffectRequest} effect @returns {Promise<JSONObject>} */
async function executeClaimEffect(x, effect) {
  const { ADAPTERS } = require("./work_queue_adapters.cjs");
  if (!Object.hasOwn(ADAPTERS, effect.kind)) throw queueError("request_invalid", `unsupported Claim effect ${JSON.stringify(effect.kind)}`);
  const outer = x.ledger;
  x.ledger = outer ?? { previous: undefined };
  try {
    return await ADAPTERS[effect.kind].execute(x, effect, effect.staged || isStagedMode(effect.config));
  } finally {
    x.ledger = outer;
  }
}

/** Executes one Claim-scoped native effect; returns its result and the effects it recorded. @param {any} runtime @param {JSONObject} request @returns {Promise<{result: JSONObject, effects: JSONObject[]}>} */
async function effectExecute(runtime, request) {
  /** @type {ClaimExecution} */
  const x = await require("./work_queue_claim.cjs").openExecution(runtime, request);
  x.ordinal = safeInteger(request.ordinal) ?? 0;
  if (!plainObject(request.message)) throw plainError("Claim effect requires an object message");
  const effect = {
    kind: typeof request.kind === "string" ? request.kind : "",
    adapter: request.adapter ?? null,
    config: plainObject(request.config) ? request.config : {},
    message: request.message,
    staged: request.staged === true,
  };
  const result = await executeClaimEffect(x, effect);
  return { result, effects: x.effectRecords() };
}

/** Authorizes every repository a git push to the request's remote reaches. @param {any} runtime @param {JSONObject} request @returns {Promise<{repositories: string[]}>} */
async function gitAuthorizePush(runtime, request) {
  /** @type {ClaimExecution} */
  const x = await require("./work_queue_claim.cjs").openExecution(runtime, request);
  const text = (/** @type {string} */ key) => (typeof request[key] === "string" ? request[key] : "");
  return { repositories: await authorizeGitPush(x, text("remote"), text("cwd"), text("branch")) };
}

module.exports = {
  envAPIBase,
  envAPITrusted,
  invalidIdentityText,
  validateEffectResource,
  nativeDecimalIdentity,
  canonicalResourceTarget,
  splitRepository,
  restGet,
  resolveRepositoryTarget,
  gitPushRepository,
  withGitEffects,
  authorizeGitPush,
  repositoryFromRoute,
  gateREST,
  restWrite,
  restCall,
  withGitVisibility,
  gitVisibilityLogger,
  mutationArguments,
  isGraphMutation,
  graphEffectIdentity,
  commitOnBranchMutation,
  graphCall,
  executeClaimEffect,
  effectGate,
  effectResources,
  effectExecute,
  gitAuthorizePush,
};
