// @ts-check
"use strict";

// The GitHub of work queue differential scenarios (Go fakeGitHub of
// pkg/workqueue/fake_github_test.go and the routes every scenario test file
// registers). It serves canned data, records a write log, and keeps the queue
// ledger in Git Data objects (refs/commits/trees/blobs) whose identities follow
// the Go fake's serial, so ledger heads equal the goldens. The client is a real
// @octokit/core instance whose fetch is the fake: request parsing, errors and
// GraphQL behave as under actions/github-script.

const { createHash } = require("node:crypto");
const { gunzipSync } = require("node:zlib");
const { queueError, marshalJSON, utf8Compare } = require("./work_queue_codec.cjs");
const { FILE_NAME, DEFAULT_BRANCH } = require("./work_queue_schema.cjs");

/**
 * @typedef {{method: string, route: string, params: unknown}} FakeWrite
 * @typedef {{method: string, path: string, query: URLSearchParams, body: any, match: string[]}} FakeRequest
 * @typedef {[number, unknown] | [number, unknown, Record<string, string>]} FakeResponse
 * @typedef {{method: string, pattern: RegExp, ledger: boolean, scope: string, serve: (f: FakeState, request: FakeRequest) => FakeResponse}} FakeRoute
 * @typedef {{path: string, mode: string, type: string, sha: string}} FakeTreeEntry
 * @typedef {{tree: string, parents: string[], message: string}} FakeCommit
 * @typedef {{method: string, route: string, status: number, times: number, body: unknown}} FakeFailure
 * @typedef {{
 *   data: Record<string, any>,
 *   writes: FakeWrite[],
 *   failures: FakeFailure[],
 *   races: string[],
 *   owner: string,
 *   repo: string,
 *   branch: string,
 *   serial: number,
 *   blobs: Map<string, string>,
 *   trees: Map<string, FakeTreeEntry[]>,
 *   commits: Map<string, FakeCommit>,
 *   refs: Map<string, string>,
 *   runSerial: number,
 *   scope: string,
 *   intercept?: FakeIntercept,
 * }} FakeState
 * @typedef {(request: {method: string, path: string, body: any}) => FakeResponse | undefined} FakeIntercept
 */

/** The API origin of fake responses (pagination links). */
const API_URL = "https://api.github.com";
/** The projector token's account ID (Go issueScenarioViewer). */
const ISSUE_SCENARIO_VIEWER = 41898282;
/** The default token of the fake's client. */
const DEFAULT_TOKEN = "scenario-token";
const REPO = String.raw`/repos/([^/]+)/([^/]+)`;

/** @type {FakeRoute[]} */
const ROUTES = [];

/**
 * Registers a route of scope ("" = shared) in match order.
 * @param {string} scope
 * @param {string} method
 * @param {string} pattern
 * @param {boolean} ledger Git Data traffic of the queue ledger, excluded from writes
 * @param {FakeRoute["serve"]} serve
 */
function route(scope, method, pattern, ledger, serve) {
  ROUTES.push({ method, pattern: new RegExp(`^${pattern}$`), ledger, scope, serve });
}

/** @returns {FakeResponse} */
function notFound() {
  return [404, { message: "Not Found" }];
}

/**
 * A string or number as text, else "" (Go fakeString).
 * @param {unknown} value
 * @returns {string}
 */
function fakeString(value) {
  if (typeof value === "string") {
    return value;
  }
  return typeof value === "number" ? String(value) : "";
}

/**
 * @param {unknown} value
 * @returns {value is Record<string, any>}
 */
function isMap(value) {
  return value !== null && typeof value === "object" && !Array.isArray(value);
}

/**
 * The map member of value at key, or undefined (Go value[key].(map[string]any)).
 * @param {unknown} value
 * @param {string} key
 * @returns {Record<string, any> | undefined}
 */
function mapAt(value, key) {
  const member = isMap(value) ? value[key] : undefined;
  return isMap(member) ? member : undefined;
}

/**
 * The array member of value at key, or undefined.
 * @param {unknown} value
 * @param {string} key
 * @returns {any[] | undefined}
 */
function listAt(value, key) {
  const member = isMap(value) ? value[key] : undefined;
  return Array.isArray(member) ? member : undefined;
}

/**
 * Go strconv.Atoi: a decimal integer, else 0.
 * @param {string | null} text
 * @returns {number}
 */
function atoi(text) {
  return text !== null && /^[+-]?[0-9]+$/.test(text) ? Number.parseInt(text, 10) : 0;
}

/**
 * Go url.QueryEscape.
 * @param {string} text
 * @returns {string}
 */
function queryEscape(text) {
  return encodeURIComponent(text)
    .replace(/[!'()*]/g, char => `%${char.charCodeAt(0).toString(16).toUpperCase()}`)
    .replace(/%20/g, "+");
}

/**
 * A query with sorted keys (Go url.Values.Encode).
 * @param {URLSearchParams} query
 * @returns {string}
 */
function canonicalQuery(query) {
  const keys = [...new Set(query.keys())].sort(utf8Compare);
  return keys.flatMap(key => query.getAll(key).map(value => `${queryEscape(key)}=${queryEscape(value)}`)).join("&");
}

/**
 * The canned object at keys of data, creating maps (Go fakeGitHub.object).
 * @param {FakeState} f
 * @param {...string} keys
 * @returns {Record<string, any>}
 */
function object(f, ...keys) {
  let current = f.data;
  for (const key of keys) {
    if (!isMap(current[key])) {
      current[key] = {};
    }
    current = current[key];
  }
  return current;
}

/**
 * A Git object identity of the fake's serial.
 * @param {FakeState} f
 * @param {string} prefix
 * @returns {string}
 */
function nextID(f, prefix) {
  f.serial++;
  return createHash("sha1").update(`${prefix}-${f.serial}`).digest("hex");
}

/**
 * Commits contents as the queue log on top of parent ("" = root).
 * @param {FakeState} f
 * @param {string} contents
 * @param {string} parent
 * @param {string} [message]
 * @returns {string}
 */
function installLedger(f, contents, parent, message = "") {
  const blob = nextID(f, "blob");
  const tree = nextID(f, "tree");
  const commit = nextID(f, "commit");
  f.blobs.set(blob, contents);
  f.trees.set(tree, [{ path: FILE_NAME, mode: "100644", type: "blob", sha: blob }]);
  f.commits.set(commit, { tree, parents: parent === "" ? [] : [parent], message });
  f.refs.set(`heads/${f.branch}`, commit);
  return commit;
}

/**
 * Commits the next racing ledger on the queue branch head.
 * @param {FakeState} f
 */
function race(f) {
  const content = f.races.shift();
  if (content !== undefined) {
    installLedger(f, content, f.refs.get(`heads/${f.branch}`) ?? "");
  }
}

/**
 * The routes of scope in match order: its own, then the shared ones.
 * @param {string} scope
 * @returns {FakeRoute[]}
 */
function routesOf(scope) {
  return [...(scope === "" ? [] : ROUTES.filter(candidate => candidate.scope === scope)), ...ROUTES.filter(candidate => candidate.scope === "")];
}

/**
 * Serves one request (Go fakeGitHub.serve).
 * @param {FakeState} f
 * @param {string} method
 * @param {string} rawPath path with optional query
 * @param {unknown} body decoded JSON body, undefined without one
 * @returns {{status: number, headers: Record<string, string>, text: string}}
 */
function serve(f, method, rawPath, body) {
  const separator = rawPath.indexOf("?");
  const path = separator < 0 ? rawPath : rawPath.slice(0, separator);
  const rawQuery = separator < 0 ? "" : rawPath.slice(separator + 1);
  const query = new URLSearchParams(rawQuery);
  const routeText = rawQuery === "" ? path : `${path}?${canonicalQuery(query)}`;
  const headers = { "x-github-request-id": "0001:0002:0003:0004:0005", "content-type": "application/json; charset=utf-8" };
  const intercepted = f.intercept?.({ method, path, body });
  if (intercepted) {
    if (method !== "GET") {
      f.writes.push({ method, route: routeText, params: body ?? null });
    }
    return { status: intercepted[0], headers, text: intercepted[1] === null || intercepted[1] === undefined ? "{}" : marshalJSON(intercepted[1]) };
  }
  for (const candidate of routesOf(f.scope)) {
    if (candidate.method !== method) {
      continue;
    }
    const match = candidate.pattern.exec(path);
    if (!match) {
      continue;
    }
    if (!candidate.ledger && method !== "GET") {
      f.writes.push({ method, route: routeText, params: body ?? null });
    }
    for (const failure of f.failures) {
      if (failure.times >= 0 && failure.method === method && failure.route === routeText) {
        if (failure.times > 0) {
          failure.times--;
          if (failure.times === 0) {
            failure.times = -1;
          }
        }
        const text = failure.body === null || failure.body === undefined ? `{"message":"injected failure"}` : marshalJSON(failure.body);
        return { status: failure.status, headers, text };
      }
    }
    const [status, response, extra] = candidate.serve(f, { method, path, query, body, match: [...match] });
    return { status, headers: { ...headers, ...extra }, text: response === null || response === undefined ? "{}" : marshalJSON(response) };
  }
  return { status: 404, headers, text: `{"message":"Not Found"}` };
}

/**
 * The fake's fetch: serves a request of the Octokit client.
 * @param {FakeState} f
 * @returns {(url: string, init?: {method?: string, body?: unknown}) => Promise<Response>}
 */
function fakeFetch(f) {
  return async (url, init = {}) => {
    const rawPath = String(url).replace(/^[a-z]+:\/\/[^/]+/i, "");
    let body;
    // Octokit sends "" for a PATCH or PUT without data: no body.
    if (typeof init.body === "string" && init.body !== "") {
      try {
        body = JSON.parse(init.body);
      } catch {
        body = init.body;
      }
    }
    const { status, headers, text } = serve(f, (init.method ?? "GET").toUpperCase(), rawPath, body);
    return new Response(status === 204 || status === 205 || status === 304 ? null : text, { status, headers });
  };
}

/**
 * Every item of a paginated GET, following `link: rel="next"` (Octokit
 * plugin-paginate-rest).
 * @param {any} client
 * @param {string | Record<string, unknown>} routeOrOptions
 * @param {Record<string, unknown> | ((response: any, done: () => void) => unknown[])} [parameters]
 * @param {(response: any, done: () => void) => unknown[]} [mapFn]
 * @returns {Promise<any[]>}
 */
async function paginateFake(client, routeOrOptions, parameters, mapFn) {
  if (typeof parameters === "function") {
    mapFn = parameters;
    parameters = undefined;
  }
  const options = client.request.endpoint(routeOrOptions, parameters);
  /** @type {string | undefined} */
  let url = options.url;
  /** @type {any[]} */
  const results = [];
  let earlyExit = false;
  while (url && !earlyExit) {
    const response = normalizeListResponse(await client.request({ method: options.method, url, headers: options.headers }));
    const items = mapFn
      ? mapFn(response, () => {
          earlyExit = true;
        })
      : response.data;
    results.push(...items);
    url = ((response.headers.link || "").match(/<([^<>]+)>;\s*rel="next"/) || [])[1];
  }
  return results;
}

/**
 * The list of a search-style response (Octokit normalizePaginatedListResponse).
 * @param {any} response
 * @returns {any}
 */
function normalizeListResponse(response) {
  if (!response.data) {
    return { ...response, data: [] };
  }
  if (!(("total_count" in response.data || "total_commits" in response.data) && !("url" in response.data))) {
    return response;
  }
  const data = { ...response.data };
  for (const key of ["incomplete_results", "repository_selection", "total_count", "total_commits"]) {
    delete data[key];
  }
  return { ...response, data: data[Object.keys(data)[0]] };
}

/**
 * A pagination link header when page < last (GitHub list semantics).
 * @param {FakeRequest} request
 * @param {number} page
 * @param {number} perPage
 * @param {number} total
 * @returns {Record<string, string>}
 */
function pageLink(request, page, perPage, total) {
  if (page * perPage >= total) {
    return {};
  }
  const query = new URLSearchParams(request.query);
  query.set("page", String(page + 1));
  query.set("per_page", String(perPage));
  return { link: `<${API_URL}${request.path}?${query}>; rel="next"` };
}

/**
 * page and per_page of a list request; absent values take GitHub's defaults
 * (Octokit pagination omits them on the first page).
 * @param {FakeRequest} request
 * @returns {{page: number, perPage: number}}
 */
function pageOf(request) {
  const page = request.query.has("page") ? atoi(request.query.get("page")) : 1;
  const perPage = request.query.has("per_page") ? atoi(request.query.get("per_page")) : 30;
  return { page, perPage };
}

/**
 * The page of list a list request selects, with its link header.
 * @param {FakeRequest} request
 * @param {any[]} list
 * @returns {[any[], Record<string, string>]}
 */
function pageSlice(request, list) {
  const { page, perPage } = pageOf(request);
  const start = Math.max(0, Math.min(list.length, (page - 1) * perPage));
  const end = Math.max(start, Math.min(list.length, page * perPage));
  return [list.slice(start, end), pageLink(request, page, perPage, list.length)];
}

// Shared routes (fake_github_test.go, scenario_lifecycle_test.go).
route("", "GET", REPO, false, f => [200, { id: 1, node_id: "R_1", full_name: `${f.owner}/${f.repo}`, default_branch: "main", size: 1, ...object(f, "repository") }]);
route("", "GET", `${REPO}/git/ref/(.+)`, true, (f, request) => {
  let ref = "";
  try {
    ref = decodeURIComponent(request.match[3]);
  } catch {
    ref = "";
  }
  if (ref === "heads/main") {
    return [200, { ref: "refs/heads/main", object: { sha: "a".repeat(40), type: "commit" } }];
  }
  const sha = f.refs.get(ref);
  return sha === undefined ? notFound() : [200, { ref: `refs/${ref}`, object: { sha, type: "commit" } }];
});
route("", "GET", `${REPO}/git/commits/([0-9a-f]+)`, true, (f, request) => {
  const commit = f.commits.get(request.match[3]);
  if (!commit) {
    return notFound();
  }
  return [200, { sha: request.match[3], tree: { sha: commit.tree }, parents: commit.parents.map(sha => ({ sha })), message: commit.message }];
});
route("", "GET", `${REPO}/git/trees/([0-9a-f]+)`, true, (f, request) => {
  const entries = f.trees.get(request.match[3]);
  return entries ? [200, { sha: request.match[3], truncated: false, tree: entries }] : notFound();
});
route("", "POST", `${REPO}/git/trees`, true, (f, request) => {
  /** @type {Map<string, FakeTreeEntry>} */
  const entries = new Map();
  const base = isMap(request.body) ? request.body.base_tree : undefined;
  if (typeof base === "string") {
    for (const entry of f.trees.get(base) ?? []) {
      entries.set(entry.path, entry);
    }
  }
  for (const item of listAt(request.body, "tree") ?? []) {
    const entry = isMap(item) ? item : {};
    entries.set(fakeString(entry.path), { path: fakeString(entry.path), mode: fakeString(entry.mode), type: fakeString(entry.type), sha: fakeString(entry.sha) });
  }
  const sha = nextID(f, "tree");
  f.trees.set(sha, [...entries.values()]);
  return [201, { sha }];
});
route("", "POST", `${REPO}/git/commits`, true, (f, request) => {
  const body = isMap(request.body) ? request.body : {};
  const sha = nextID(f, "commit");
  f.commits.set(sha, { tree: fakeString(body.tree), parents: (listAt(body, "parents") ?? []).map(fakeString), message: fakeString(body.message) });
  return [201, { sha }];
});
// Leased ref deletion (test-only ?sha= lease): Claim-branch pruning.
route("", "DELETE", `${REPO}/git/(refs/.+)`, false, (f, request) => {
  const ref = request.match[3].replace(/^refs\//, "");
  const current = f.refs.get(ref) ?? "";
  if (current === "" || current !== (request.query.get("sha") ?? "")) {
    return [422, { message: "stale info" }];
  }
  f.refs.delete(ref);
  return [204, null];
});
route("", "GET", `${REPO}/actions/runs/([0-9]+)`, false, (f, request) => {
  const runs = object(f, "runs");
  return Object.hasOwn(runs, request.match[3]) ? [200, runs[request.match[3]]] : notFound();
});
route("", "GET", `${REPO}/actions/runs/([0-9]+)/attempts/([0-9]+)`, false, (f, request) => {
  const attempts = object(f, "run_attempts");
  const key = `${request.match[3]}/${request.match[4]}`;
  return Object.hasOwn(attempts, key) ? [200, attempts[key]] : notFound();
});

// Claim scenarios (scenario_claims_test.go). Git Data writes return native
// identities: blobs their Git object ID and created refs their object; they
// precede the scope's other routes.
route("claims", "POST", `${REPO}/git/refs`, true, (f, request) => {
  const body = isMap(request.body) ? request.body : {};
  const ref = fakeString(body.ref).replace(/^refs\//, "");
  if (f.refs.has(ref)) {
    return [422, { message: "Reference already exists" }];
  }
  f.refs.set(ref, fakeString(body.sha));
  return [201, { ref: `refs/${ref}`, object: { sha: f.refs.get(ref), type: "commit" } }];
});
route("claims", "POST", `${REPO}/git/blobs`, true, (f, request) => {
  const body = isMap(request.body) ? request.body : {};
  const text = fakeString(body.content);
  const content = body.encoding === "base64" ? Buffer.from(text, "base64") : Buffer.from(text, "utf8");
  nextID(f, "blob");
  const sha = createHash("sha1")
    .update(Buffer.concat([Buffer.from(`blob ${content.length}\0`, "utf8"), content]))
    .digest("hex");
  f.blobs.set(sha, content.toString("utf8"));
  return [201, { sha }];
});
/**
 * A claims-scope Issue: identity plus its canned members.
 * @param {FakeState} f
 * @param {string} number
 */
function claimIssue(f, number) {
  return { id: Number(`1${number}`), number: Number(number), ...object(f, "issues", number) };
}
route("claims", "GET", `${REPO}/issues/([0-9]+)`, false, (f, request) => [200, claimIssue(f, request.match[3])]);
route("claims", "PATCH", `${REPO}/issues/([0-9]+)`, false, (f, request) => [200, claimIssue(f, request.match[3])]);
route("claims", "POST", `${REPO}/issues/([0-9]+)/comments`, false, (f, request) => [201, { id: 77, issue_url: `${API_URL}/repos/${request.match[1]}/${request.match[2]}/issues/${request.match[3]}` }]);
route("claims", "GET", `${REPO}/issues/comments/([0-9]+)`, false, (f, request) => [200, { id: Number(request.match[3]), issue_url: `${API_URL}/repos/${request.match[1]}/${request.match[2]}/issues/7` }]);
route("claims", "PATCH", `${REPO}/issues/comments/([0-9]+)`, false, (f, request) => [200, { id: Number(request.match[3]) }]);
route("claims", "POST", `${REPO}/check-runs`, false, () => [201, { id: 600 }]);
route("claims", "GET", `${REPO}/commits/(.+)`, false, () => [200, { sha: "c".repeat(40) }]);
/**
 * Records a compressed upload decompressed: gzip bytes differ between
 * compressors, their content must not.
 * @param {FakeState} f
 * @param {string} field
 */
function gunzipWrite(f, field) {
  const write = f.writes[f.writes.length - 1];
  const params = isMap(write.params) ? write.params : {};
  let content;
  try {
    content = gunzipSync(Buffer.from(fakeString(params[field]), "base64"));
  } catch {
    return;
  }
  write.params = { ...params, [field]: { gunzipped: content.toString("utf8") } };
}
route("claims", "POST", `${REPO}/code-scanning/sarifs`, false, f => {
  gunzipWrite(f, "sarif");
  return [202, { id: "sarif-1" }];
});
route("claims", "GET", `${REPO}/code-scanning/sarifs/(.+)`, false, f => {
  const status = object(f, "sarif").status;
  return [200, { processing_status: typeof status === "string" && status !== "" ? status : "complete" }];
});
route("claims", "PUT", `${REPO}/code-coverage/report`, false, f => {
  gunzipWrite(f, "coverage_report");
  return [201, { id: "report-1" }];
});
route("claims", "GET", `${REPO}/code-coverage/reports/(.+)`, false, () => [200, { processing_status: "processing" }]);
route("claims", "POST", "/graphql", false, (f, request) => {
  const query = fakeString(isMap(request.body) ? request.body.query : undefined);
  const variables = mapAt(request.body, "variables");
  const nameWithOwner = `${f.owner}/${f.repo}`;
  const repository = { nameWithOwner, databaseId: 1 };
  if (query.includes("WorkQueueEffectTargets")) {
    const nodes = (listAt(variables, "ids") ?? []).map(id => {
      switch (fakeString(id)) {
        case "R_1":
          return { __typename: "Repository", id: "R_1", nameWithOwner, databaseId: 1 };
        case "I_7":
          return { __typename: "Issue", id: "I_7", databaseId: 17, number: 7, repository };
        default:
          return { __typename: "Issue", id, databaseId: 9, number: 9, repository: { nameWithOwner: "other/repo", databaseId: 2 } };
      }
    });
    return [200, { data: { nodes } }];
  }
  if (query.includes("ClaimAdapterRepository")) {
    return [200, { data: { repository: { id: "R_1", nameWithOwner } } }];
  }
  if (query.includes("ClaimAdapterEffect")) {
    return [200, { data: { addThing: { thing: { id: "T_1", __typename: "Thing", repository: { nameWithOwner } } } } }];
  }
  return [200, { data: { addComment: { clientMutationId: null } } }];
});

// Control scenarios (scenario_control_test.go). Worker launch: the created run
// is canned under "runs"; "launches" lists per-launch overrides of the created
// run ({"omit_run_id": true} drops the run identity from the response).
route("control", "POST", `${REPO}/actions/workflows/([^/]+)/dispatches`, false, (f, request) => {
  /** @type {Record<string, any>} */
  let overrides = {};
  const queue = f.data.launches;
  if (Array.isArray(queue) && queue.length > 0) {
    overrides = isMap(queue[0]) ? queue[0] : {};
    f.data.launches = queue.slice(1);
  }
  const id = nextRunID(f);
  const head = fakeString(f.data.head_sha) || "c".repeat(40);
  /** @type {Record<string, any>} */
  const run = { id: Number(id), repository: { full_name: `${f.owner}/${f.repo}` }, path: `.github/workflows/${request.match[3]}`, event: "workflow_dispatch", head_sha: head, status: "queued" };
  for (const [key, value] of Object.entries(overrides)) {
    if (key !== "omit_run_id") {
      run[key] = value;
    }
  }
  object(f, "runs")[id] = run;
  if (overrides.omit_run_id === true) {
    return [200, {}];
  }
  return [200, { workflow_run_id: Number(id), run_url: `${API_URL}/repos/${f.owner}/${f.repo}/actions/runs/${id}`, html_url: `https://github.com/${f.owner}/${f.repo}/actions/runs/${id}` }];
});
route("control", "GET", `${REPO}/actions/runs/([0-9]+)/attempts/([0-9]+)/jobs`, false, (f, request) => {
  const jobs = object(f, "jobs")[`${request.match[3]}/${request.match[4]}`] ?? [];
  return [200, { total_count: jobs.length, jobs }];
});
route("control", "GET", `${REPO}/actions/workflows/([^/]+)/runs`, false, (f, request) => {
  const runs = object(f, "workflow_runs")[request.match[3]] ?? [];
  return [200, { total_count: runs.length, workflow_runs: runs }];
});
for (const kind of ["issues", "pulls"]) {
  route("control", "GET", `${REPO}/${kind}/([0-9]+)`, false, (f, request) => {
    const items = object(f, kind);
    return Object.hasOwn(items, request.match[3]) ? [200, items[request.match[3]]] : notFound();
  });
}
route("control", "GET", `${REPO}/collaborators/([^/]+)/permission`, false, (f, request) => {
  const permissions = object(f, "permissions");
  return Object.hasOwn(permissions, request.match[3]) ? [200, permissions[request.match[3]]] : notFound();
});

// Issue scenarios (scenario_issues_test.go): "issues" (number → REST Issue),
// "comments" (number → comments), "blocked_by", "planning_statuses",
// "permissions" (login → permission response), "viewer" (account ID).
/**
 * @param {FakeState} f
 * @param {string} number
 * @returns {Record<string, any> | undefined}
 */
function issueOf(f, number) {
  return mapAt(object(f, "issues"), number);
}
/**
 * @param {FakeState} f
 * @param {string} number
 * @returns {any[]}
 */
function commentsOf(f, number) {
  return listAt(object(f, "comments"), number) ?? [];
}
/**
 * An Issue response with its comment count and dependency summary.
 * @param {FakeState} f
 * @param {string} number
 * @param {Record<string, any> | undefined} value
 */
function withCount(f, number, value) {
  /** @type {Record<string, any>} */
  const copied = { ...value, comments: commentsOf(f, number).length };
  if ("blocked_by" in f.data) {
    const count = (listAt(object(f, "blocked_by"), number) ?? []).length;
    copied.issue_dependencies_summary = { blocked_by: count, blocking: 0, total_blocked_by: count, total_blocking: 0 };
  }
  return copied;
}
/**
 * An Issue's blocked-by list, or undefined when the dependency API or the Issue is absent.
 * @param {FakeState} f
 * @param {string} number
 * @returns {any[] | undefined}
 */
function blockedBy(f, number) {
  if (!("blocked_by" in f.data) || issueOf(f, number) === undefined) {
    return undefined;
  }
  return listAt(object(f, "blocked_by"), number) ?? [];
}
/**
 * Draws the next value of a named counter starting at start.
 * @param {FakeState} f
 * @param {string} name
 * @param {number} start
 * @returns {number}
 */
function counter(f, name, start) {
  const counters = object(f, "counters");
  const next = typeof counters[name] === "number" ? counters[name] : start;
  counters[name] = next + 1;
  return next;
}
/**
 * @param {FakeState} f
 * @param {string} name
 */
function statusNamed(f, name) {
  const statuses = Array.isArray(f.data.planning_statuses) ? f.data.planning_statuses : [];
  return statuses.find(item => isMap(item) && item.name === name);
}
/**
 * Labels as objects: names become {name}.
 * @param {unknown} value
 * @returns {any[]}
 */
function labelsOf(value) {
  return (Array.isArray(value) ? value : []).map(item => (typeof item === "string" ? { name: item } : item));
}
route("issues", "GET", `${REPO}/issues`, false, (f, request) => {
  const label = request.query.get("labels") ?? "";
  const state = request.query.get("state") ?? "";
  const numbers = [];
  for (const [key, value] of Object.entries(object(f, "issues"))) {
    const item = isMap(value) ? value : {};
    if (item.state !== state || !labelsOf(item.labels).some(entry => isMap(entry) && entry.name === label)) {
      continue;
    }
    numbers.push(atoi(key));
  }
  numbers.sort((a, b) => b - a);
  const [page, link] = pageSlice(request, numbers);
  return [200, page.map(number => withCount(f, String(number), issueOf(f, String(number)))), link];
});
route("issues", "POST", `${REPO}/issues`, false, (f, request) => {
  const body = isMap(request.body) ? request.body : {};
  const number = counter(f, "issue", 100);
  /** @type {Record<string, any>} */
  const created = {
    id: 5000 + number,
    number,
    title: body.title ?? null,
    body: body.body ?? null,
    state: "open",
    labels: labelsOf(body.labels),
    user: { id: ISSUE_SCENARIO_VIEWER, type: "Bot", login: "github-actions[bot]" },
  };
  if (Array.isArray(f.data.planning_statuses) && f.data.planning_statuses.length > 0) {
    created.status = f.data.planning_statuses[0];
  }
  object(f, "issues")[String(number)] = created;
  return [201, withCount(f, String(number), created)];
});
route("issues", "GET", String.raw`${REPO}/issues/(\d+)`, false, (f, request) => {
  const item = issueOf(f, request.match[3]);
  return item ? [200, withCount(f, request.match[3], item)] : notFound();
});
route("issues", "PATCH", String.raw`${REPO}/issues/(\d+)`, false, (f, request) => {
  const item = issueOf(f, request.match[3]);
  if (!item) {
    return notFound();
  }
  const body = isMap(request.body) ? request.body : {};
  for (const field of ["title", "body", "state", "state_reason"]) {
    if (field in body) {
      item[field] = body[field];
    }
  }
  if (typeof body.status === "string") {
    const status = statusNamed(f, body.status);
    if (!status) {
      return [422, { message: "unknown status" }];
    }
    item.status = status;
  }
  return [200, withCount(f, request.match[3], item)];
});
route("issues", "GET", String.raw`${REPO}/issues/(\d+)/dependencies/blocked_by`, false, (f, request) => {
  const list = blockedBy(f, request.match[3]);
  return list ? [200, [...list]] : notFound();
});
route("issues", "POST", String.raw`${REPO}/issues/(\d+)/dependencies/blocked_by`, false, (f, request) => {
  const list = blockedBy(f, request.match[3]);
  if (!list) {
    return notFound();
  }
  object(f, "blocked_by")[request.match[3]] = [...list, { id: isMap(request.body) ? (request.body.issue_id ?? null) : null }];
  return [201, withCount(f, request.match[3], issueOf(f, request.match[3]))];
});
route("issues", "GET", String.raw`${REPO}/issues/(\d+)/comments`, false, (f, request) => {
  const [page, link] = pageSlice(request, commentsOf(f, request.match[3]));
  return [200, page, link];
});
route("issues", "POST", String.raw`${REPO}/issues/(\d+)/comments`, false, (f, request) => {
  if (!issueOf(f, request.match[3])) {
    return notFound();
  }
  const comment = { id: counter(f, "comment", 9000), body: isMap(request.body) ? (request.body.body ?? null) : null, user: { id: ISSUE_SCENARIO_VIEWER, type: "Bot" } };
  object(f, "comments")[request.match[3]] = [...commentsOf(f, request.match[3]), comment];
  return [201, comment];
});
route("issues", "POST", String.raw`${REPO}/issues/comments/(\d+)/reactions`, false, (f, request) => [201, { id: 1, content: isMap(request.body) ? (request.body.content ?? null) : null }]);
route("issues", "GET", `${REPO}/collaborators/([^/]+)/permission`, false, (f, request) => {
  const permissions = object(f, "permissions");
  return Object.hasOwn(permissions, request.match[3]) ? [200, permissions[request.match[3]]] : notFound();
});
route("issues", "GET", `${REPO}/planning-statuses`, false, f => ("planning_statuses" in f.data ? [200, f.data.planning_statuses] : notFound()));
// GraphQL reads (the projector's viewer identity) are not writes.
route("issues", "POST", "/graphql", true, (f, request) => {
  const query = isMap(request.body) ? request.body.query : undefined;
  if (typeof query !== "string" || !query.includes("viewer")) {
    return [200, { errors: [{ message: "unsupported fake query" }] }];
  }
  const viewer = "viewer" in f.data ? f.data.viewer : ISSUE_SCENARIO_VIEWER;
  return [200, { data: { viewer: { databaseId: viewer } } }];
});

/**
 * Allocates a workflow run ID for a launched dispatch.
 * @param {FakeState} f
 * @returns {string}
 */
function nextRunID(f) {
  f.runSerial++;
  return String(f.runSerial - 1);
}

/**
 * The fake's ledger store over its queue branch (Go fakeGitHubLedger).
 * @param {FakeState} f
 * @param {() => any} client
 * @returns {import("./work_queue_store.cjs").LedgerStore & {close(): void}}
 */
function ledgerStore(f, client) {
  const headRef = `heads/${f.branch}`;
  return {
    async head() {
      return f.refs.get(headRef) ?? "";
    },
    async read(head) {
      const commit = f.commits.get(head);
      if (!commit) {
        throw new Error(`unknown commit ${head}`);
      }
      const entry = (f.trees.get(commit.tree) ?? []).find(candidate => candidate.path === FILE_NAME);
      if (!entry) {
        throw queueError("ledger_invalid", "existing queue must contain exactly one regular log");
      }
      return { data: Buffer.from(f.blobs.get(entry.sha) ?? "", "utf8"), tree: commit.tree };
    },
    async write(parent, _baseTree, content, message) {
      race(f);
      if ((f.refs.get(headRef) ?? "") !== parent) {
        throw queueError("publication_conflict", "reference update failed: queue head changed");
      }
      return installLedger(f, Buffer.from(content).toString("utf8"), parent, message);
    },
    async defaultBranch() {
      return "main";
    },
    async advertisedRef(ref) {
      return f.refs.get(ref.replace(/^refs\//, "")) ?? "";
    },
    // Goes through the fake's leased-deletion route, so the deletion is recorded as a write.
    async deleteRef(ref, expected) {
      await client().request({ method: "DELETE", url: `/repos/${f.owner}/${f.repo}/git/${ref}?sha=${expected}` });
    },
    close() {},
  };
}

/**
 * A fake GitHub of repository whose queue branch holds ledger. data is the
 * scenario's canned state ("repository", "runs", "issues", "fail", "race",
 * "refs", …), deep-copied; scope selects a scenario file's own routes ahead of
 * the shared ones ("claims", "control", "issues"). intercept sees every
 * request first; when it answers, its response replaces the routes' and a
 * non-GET request is recorded as a write (Go nativeEffectRig overrides).
 * @param {{repository?: string, branch?: string, data?: Record<string, any> | null, ledger?: string, scope?: string, intercept?: FakeIntercept}} [options]
 */
function createFakeGitHub({ repository = "owner/repo", branch = DEFAULT_BRANCH, data, ledger = "", scope = "", intercept } = {}) {
  const slash = repository.indexOf("/");
  const canned = data ? JSON.parse(JSON.stringify(data)) : {};
  /** @type {FakeState} */
  const f = {
    data: canned,
    writes: [],
    failures: Array.isArray(canned.fail) ? JSON.parse(JSON.stringify(canned.fail)).map(normalizeFailure) : [],
    races: Array.isArray(canned.race) ? canned.race.map(fakeString) : [],
    owner: slash < 0 ? repository : repository.slice(0, slash),
    repo: slash < 0 ? "" : repository.slice(slash + 1),
    branch,
    serial: 0,
    blobs: new Map(),
    trees: new Map(),
    commits: new Map(),
    refs: new Map(isMap(canned.refs) ? Object.entries(canned.refs).map(([ref, sha]) => [ref, fakeString(sha)]) : []),
    runSerial: 200,
    scope,
    intercept,
  };
  if (ledger !== "") {
    installLedger(f, ledger, "");
  }
  const { Octokit } = require("@octokit/core");
  /** @type {Map<string, any>} */
  const clients = new Map();
  /**
   * The Octokit client of token, one per token; all share the fake.
   * @param {string} [token]
   * @returns {any}
   */
  function getOctokit(token = DEFAULT_TOKEN) {
    let client = clients.get(token);
    if (!client) {
      client = new Octokit({ auth: token, request: { fetch: fakeFetch(f) }, log: { debug() {}, info() {}, warn() {}, error() {} } });
      client.paginate = (/** @type {any} */ routeOrOptions, /** @type {any} */ parameters, /** @type {any} */ mapFn) => paginateFake(client, routeOrOptions, parameters, mapFn);
      clients.set(token, client);
    }
    return client;
  }
  const client = getOctokit();
  return {
    client,
    getOctokit,
    /** The canned data, mutable by routes and callers. */
    data: f.data,
    /** Recorded writes in request order: {method, route, params} (Go fakeWrite). */
    writes: f.writes,
    /** A ledger store over the fake's queue branch. */
    store: () => ledgerStore(f, () => client),
    /** The queue log at the branch head, or "" without a branch. */
    ledger() {
      const head = f.refs.get(`heads/${f.branch}`);
      if (head === undefined) {
        return "";
      }
      const entry = (f.trees.get(f.commits.get(head)?.tree ?? "") ?? []).find(candidate => candidate.path === FILE_NAME);
      return entry ? (f.blobs.get(entry.sha) ?? "") : "";
    },
    /**
     * The canned object at keys (e.g. "runs", "200"), creating maps.
     * @param {...string} keys
     */
    object: (...keys) => object(f, ...keys),
    /** Allocates a workflow run ID for a launched dispatch. */
    nextRunID: () => nextRunID(f),
    /**
     * The Git refs of the fake ("heads/<branch>" → commit).
     * @returns {Map<string, string>}
     */
    refs: () => f.refs,
    /** The fake's Git objects: blobs (SHA → content), trees (SHA → entries), commits (SHA → commit). */
    objects: () => ({ blobs: f.blobs, trees: f.trees, commits: f.commits }),
  };
}

/**
 * A failure injection of data.fail (Go fakeFailure; an absent times is 0, every match).
 * @param {any} value
 * @returns {FakeFailure}
 */
function normalizeFailure(value) {
  const failure = isMap(value) ? value : {};
  return { method: fakeString(failure.method), route: fakeString(failure.route), status: typeof failure.status === "number" ? failure.status : 0, times: typeof failure.times === "number" ? failure.times : 0, body: failure.body ?? null };
}

module.exports = { createFakeGitHub, ISSUE_SCENARIO_VIEWER, DEFAULT_TOKEN };
