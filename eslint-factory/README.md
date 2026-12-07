# ESLint Factory

This project hosts custom ESLint linters for `/actions/setup/js`.

## Goals

- Mine recurring JavaScript/TypeScript defects in `actions/setup/js`.
- Implement custom ESLint rules in TypeScript.
- Compile rules to `dist/` and run them against `actions/setup/js` scripts.

## Commands

- `npm run build` — compile rule sources.
- `npm run lint:setup-js` — build and lint all `../actions/setup/js/**/*.cjs` files.
- `npm run lint:setup-js:changed` — build and lint `../actions/setup/js/*.cjs` files.

Append `-- --format json` to either lint command for structured diagnostics. The monster pre-check uses JSON to select the assigned rule's diagnostics.

## Factory lifecycle and formal validation

The [bounded TLA+ model and executable code comparison](../specs/eslint-factory/README.md)
cover the dispatcher and miner/refiner/monster Claim lifecycle. Queue policy,
authorized producers and worker profiles are provisioned externally; these
workflows do not install an automatic miner → refiner → monster DAG. Issue
creation is not queue admission. Workers use authenticated version-3 assignments
with immutable original membership; permitted homogeneous batches require each
output to retain its originating Claim scope. Completion alone is neither
verified delivery nor a Result, and output count contracts are per Claim rather
than automatically run-wide.

The JS/TS mining goals above do not describe current scan coverage: configured
rules apply to non-test CJS files. Most rules warn; the HTTP response-error-listener
and ad hoc JSONL parser rules are errors. Monster's precheck marks a scan clean on ESLint exit zero,
**including warning-only diagnostics**. Installation/build/tool failures are not
evidence of defect-free source. Build/test/quality bars and the prompt's three
total Copilot assignments are agent obligations, not guarantees proved by the
finite model. The linked checker records assumptions, source/tool identities,
negative controls and validated readable traces without live effects.

## Rules

| Rule | Description |
|---|---|
| [`no-ad-hoc-jsonl-parser`](#no-ad-hoc-jsonl-parser) | Require shared JSONL iterators instead of manual line decoding or per-record parser restarts |
| [`no-async-foreach-callback`](#no-async-foreach-callback) | Disallow `async` callbacks passed to `Array.prototype.forEach()`, which ignores returned promises |
| [`no-core-exportvariable-non-string`](#no-core-exportvariable-non-string) | Require explicit string values for `core.exportVariable` calls |
| [`no-core-setoutput-non-string`](#no-core-setoutput-non-string) | Require explicit string values for `core.setOutput` calls |
| [`no-deprecated-string-substr`](#no-deprecated-string-substr) | Disallow deprecated `String.prototype.substr()` calls |
| [`no-dynamic-string-replacement`](#no-dynamic-string-replacement) | Disallow dynamic replacement values passed to `String.prototype.replace()` or `replaceAll()` |
| [`no-empty-catch-block`](#no-empty-catch-block) | Disallow undocumented empty `catch` blocks |
| [`no-direct-git-execfilesync`](#no-direct-git-execfilesync) | Require Git `execFileSync()` calls to use the centralized helper |
| [`no-duplicate-constant-values`](#no-duplicate-constant-values) | Report constants with duplicate static primitive values in the same file |
| [`no-child-process-interpolated-command`](#no-child-process-interpolated-command) | Disallow interpolated command strings in shell-evaluated `child_process` calls |
| [`no-github-request-interpolated-route`](#no-github-request-interpolated-route) | Disallow interpolated route arguments in Octokit `.request()` calls |
| [`no-json-stringify-error`](#no-json-stringify-error) | Disallow `JSON.stringify()` on caught error variables |
| [`no-json-stringify-equality`](#no-json-stringify-equality) | Disallow comparing two `JSON.stringify()` results for equality |
| [`no-json-stringify-set-or-map`](#no-json-stringify-set-or-map) | Disallow `JSON.stringify()` directly on `Set` or `Map` instances |
| [`no-math-minmax-array-spread`](#no-math-minmax-array-spread) | Disallow spreading an iterable of unknown size into `Math.min(...)` / `Math.max(...)` |
| [`no-map-parseint-callback`](#no-map-parseint-callback) | Disallow passing `parseInt` directly as an array callback, because the element index is used as the radix |
| [`no-path-startswith-without-separator`](#no-path-startswith-without-separator) | Disallow `startsWith()` containment checks against a bare `path.resolve/join/normalize` result |
| [`no-misplaced-error-code-definition`](#no-misplaced-error-code-definition) | Require exported error-code constants to be defined in `error_codes.cjs` |
| [`no-single-char-string-replace`](#no-single-char-string-replace) | Disallow `String.prototype.replace()` with a single-character string pattern, which replaces only the first occurrence |
| [`no-split-filter-trim-without-trim-map`](#no-split-filter-trim-without-trim-map) | Require split values to be trimmed before filtering out empty entries |
| [`no-string-fallback-for-non-string-message`](#no-string-fallback-for-non-string-message) | Disallow stringifying a container object instead of its non-string `.message` value in a fallback |
| [`no-throw-plain-object`](#no-throw-plain-object) | Disallow throwing or rejecting with plain object literals |
| [`no-unsafe-catch-error-property`](#no-unsafe-catch-error-property) | Disallow unsafe property access on `catch` error bindings |
| [`no-unsafe-promise-catch-error-property`](#no-unsafe-promise-catch-error-property) | Disallow unsafe property access in promise rejection handlers |
| [`prefer-get-error-message`](#prefer-get-error-message) | Prefer `getErrorMessage(err)` over the inline ternary pattern |
| [`prefer-core-logging`](#prefer-core-logging) | Prefer `@actions/core` logging over `console.log` / `console.info` / `console.debug` |
| [`prefer-number-isnan`](#prefer-number-isnan) | Prefer `Number.isNaN()` over global `isNaN()` |
| [`prefer-structured-clone`](#prefer-structured-clone) | Prefer `structuredClone(...)` over `JSON.parse(JSON.stringify(...))` for deep-cloning data |
| [`require-async-entrypoint-catch`](#require-async-entrypoint-catch) | Require `.catch(...)` on bare async entrypoint calls |
| [`require-await-core-summary-write`](#require-await-core-summary-write) | Require `await` on `core.summary.write()` calls |
| [`require-decodeuricomponent-try-catch`](#require-decodeuricomponent-try-catch) | Require try/catch around `decodeURIComponent(...)` and `decodeURI(...)` on dynamic input |
| [`require-error-cause-in-rethrow`](#require-error-cause-in-rethrow) | Require `{ cause: err }` when rethrowing inside a `catch` block |
| [`require-error-code-in-thrown-error`](#require-error-code-in-thrown-error) | Require standardized error codes in thrown errors when `error_codes.cjs` is imported |
| [`require-error-code-for-github-api-throw`](#require-error-code-for-github-api-throw) | Require standardized error codes for `throw new Error(...)` after GitHub API calls |
| [`require-fetch-response-body-try-catch`](#require-fetch-response-body-try-catch) | Require try/catch around `.json()` or `.text()` on Responses from `fetch(...)` |
| [`require-fetch-timeout`](#require-fetch-timeout) | Require `fetch(...)` calls to include a non-nullish abort `signal` option |
| [`require-fetch-try-catch`](#require-fetch-try-catch) | Require try/catch around awaited `fetch(...)` calls, including chained promise forms without rejection handlers |
| [`require-fs-chmod-try-catch`](#require-fs-chmod-try-catch) | Require try/catch around `fs.chmodSync` and `fs.fchmodSync` |
| [`require-fs-close-sync`](#require-fs-close-sync) | Require `fs.openSync(...)` file descriptors to be closed with `fs.closeSync(fd)` in the same function |
| [`require-fs-io-try-catch`](#require-fs-io-try-catch) | Require try/catch around `fs.statSync`, `readdirSync`, `copyFileSync`, `unlinkSync`, and `renameSync` |
| [`require-fs-sync-try-catch`](#require-fs-sync-try-catch) | Require try/catch around `fs.readFileSync`, `writeFileSync`, and `appendFileSync` |
| [`require-http-response-error-listener`](#require-http-response-error-listener) | Require an `'error'` listener on response objects in `http` / `https` request and get callbacks |
| [`require-json-parse-try-catch`](#require-json-parse-try-catch) | Require try/catch around `JSON.parse(...)` calls |
| [`require-mkdirsync-try-catch`](#require-mkdirsync-try-catch) | Require try/catch around `fs.mkdirSync` calls |
| [`require-mkdtempsync-try-catch`](#require-mkdtempsync-try-catch) | Require try/catch around `fs.mkdtempSync` and `fs.mkdtempDisposableSync` calls |
| [`require-realpathsync-try-catch`](#require-realpathsync-try-catch) | Require try/catch around `fs.realpathSync` calls |
| [`require-new-url-try-catch`](#require-new-url-try-catch) | Require try/catch around `new URL(variable)` calls |
| [`require-parseInt-radix`](#require-parseInt-radix) | Require an explicit radix argument to `parseInt()` |
| [`require-nan-check-after-env-numeric-parse`](#require-nan-check-after-env-numeric-parse) | Require NaN validation after parsing numeric values from `process.env` |
| [`require-nan-check-after-split-index-parse`](#require-nan-check-after-split-index-parse) | Require NaN validation after parsing a `split(...)[index]` value |
| [`require-invalid-date-check-before-compare`](#require-invalid-date-check-before-compare) | Require Invalid Date validation before relational comparisons |
| [`require-return-after-core-setfailed`](#require-return-after-core-setfailed) | Require a control-transfer statement after `core.setFailed()` |
| [`require-execsync-try-catch`](#require-execsync-try-catch) | Require try/catch around `execSync(...)` calls from `child_process` |
| [`require-execfilesync-try-catch`](#require-execfilesync-try-catch) | Require try/catch around `execFileSync(...)` calls from `child_process` |
| [`require-sync-exec-timeout`](#require-sync-exec-timeout) | Require positive timeouts for synchronous `child_process` calls |
| [`require-spawn-error-listener`](#require-spawn-error-listener) | Require an `'error'` event listener on async `spawn(...)` child processes |
| [`require-spawnsync-error-check`](#require-spawnsync-error-check) | Require checking `result.error` after `spawnSync` calls |
| [`prefer-get-error-message-over-string`](#prefer-get-error-message-over-string) | Prefer `getErrorMessage(err)` over `String(err)` when interpolating a caught error |
| [`require-rmsync-try-catch`](#require-rmsync-try-catch) | Require try/catch around `fs.rmSync` calls |
| [`no-core-error-then-process-exit`](#no-core-error-then-process-exit) | Disallow `core.error()` immediately followed by `process.exit(nonzero)` |
| [`no-core-error-then-process-exitcode`](#no-core-error-then-process-exitcode) | Disallow `core.error()` immediately followed by `process.exitCode = nonzero` |
| [`no-exec-interpolated-command`](#no-exec-interpolated-command) | Disallow interpolated command strings passed to `@actions/exec` |
| [`no-setfailed-then-exit-zero`](#no-setfailed-then-exit-zero) | Disallow resetting the exit code to success after `core.setFailed()` |
| [`no-err-stack-then-string-fallback`](#no-err-stack-then-string-fallback) | Disallow the `err.stack \|\| String(err)` fallback pattern |
| [`no-caught-error-interpolation`](#no-caught-error-interpolation) | Disallow directly interpolating a caught error in a template literal |
| [`no-core-error-then-setfailed`](#no-core-error-then-setfailed) | Disallow a redundant `core.error()` call immediately before `core.setFailed()` with the same message |
| [`require-escaped-regexp-interpolation`](#require-escaped-regexp-interpolation) | Require regex-escaping of interpolated values in `new RegExp()` template literals |
| [`require-lastindex-reset-before-global-exec-loop`](#require-lastindex-reset-before-global-exec-loop) | Require resetting stateful regexes before global `exec()` loops |
| [`require-page-counter-increment-in-while-true-loop`](#require-page-counter-increment-in-while-true-loop) | Require page counters to advance in unconditional pagination loops |
| [`require-getexecoutput-exitcode-check`](#require-getexecoutput-exitcode-check) | Require `exitCode` / returned exit code to be read after `getExecOutput()` or `exec()` with `{ ignoreReturnCode: true }` |
| [`prefer-actions-exec-over-child-process`](#prefer-actions-exec-over-child-process) | Prefer `@actions/exec` over `child_process` to spawn processes that run to completion |
| [`no-unguarded-async-timer-callback`](#no-unguarded-async-timer-callback) | Require async timer callbacks to wrap their entire body in try/catch |
| [`require-finite-check-before-date-toisostring`](#require-finite-check-before-date-toisostring) | Validate dynamic dates before calling `toISOString()` or `toJSON()` |
| [`require-null-check-with-typeof-object`](#require-null-check-with-typeof-object) | Require a null check for the same value alongside `typeof value === "object"` |
| [`require-per-page-on-github-list-call`](#require-per-page-on-github-list-call) | Require explicit `per_page` values on paginated Octokit REST calls |

### `no-ad-hoc-jsonl-parser`

Reject `JSON.parse` on records obtained from newline splitting, shared raw-line
readers, `LineFramer`, or `readline`. Detect inline and named array callbacks,
`"line"` event handlers, indexed line-array access, simple local aliases, and
local helper calls receiving those records.
Also reject restarting a shared JSONL parser inside those per-line contexts.
CommonJS and ESM helper imports, including aliases, are resolved by binding.

Pass the complete text to `iterateJsonl` or `iterateJsonlEvents`, use
`readJsonlFile` for files, or consume `streamJsonl` for chunk streams. Callback
protocols keep one `JsonlParser` instance per stream. Iterating parsed records
normally and reading independent files in an outer loop are allowed.

The central `jsonl_helpers.cjs` implementation is exempt. Whole-document JSON
parsing, unrelated delimiters, shadowed bindings, and unknown input sources are
not reported. The rule does not perform whole-program data-flow analysis or
automatically rewrite parsing policies.

### `no-empty-catch-block`

Disallow empty `catch` blocks, which silently swallow errors that otherwise remain invisible in CI logs.

Empty catch blocks are allowed only when their comment explicitly documents an intentional no-op with `intentional`, `best-effort`, or `best effort` (case-insensitive). Otherwise, log the error, assign a fallback value, or rethrow it.

### `no-direct-git-execfilesync`

Require direct `child_process.execFileSync()` calls with `git` or a path ending in `/git` to use the centralized `execGitFileSync` helper from `git_helpers.cjs`. This applies to aliased child-process imports and simple immutable executable variables as well. The `git_helpers.cjs` implementation itself is exempt.

### `no-duplicate-constant-values`

Inventory module-level `const` declarations with static primitive initializers and report each declaration after the first one that uses the same value in a file. The diagnostic names both constants and shows the duplicated value.

The rule compares string, number, boolean, `null`, bigint, regular-expression, static template-literal, and signed numeric initializers. To avoid collisions in their small value spaces, it reports duplicate numeric, boolean, and `null` values only when at least three module-level constants share them. Dynamic expressions, object and array literals, destructuring declarations, function-local declarations, and `let` or `var` declarations are ignored.

### `no-deprecated-string-substr`

Disallow calls to the deprecated Annex B `String.prototype.substr()`, whose arguments are `(start, length)` rather than the `(start, end)` used by `slice()`. Calls with omitted or extra arguments are also reported.

Migrate while preserving the original behavior: `substr()` defaults `start` to `0`, an omitted `length` extends to the end, and a negative `start` counts from the end. In particular, `.slice(start, start + length)` is not a general replacement for negative starts.

### `no-github-request-interpolated-route`

Disallow template literals with interpolations or string concatenation expressions as the route argument of Octokit `.request()` calls.

Using an interpolated route bypasses Octokit's typed route dispatch, can silently produce malformed paths when values contain special characters, and prevents static analysis of the route string.

**Detected Octokit clients:**
- Well-known names: `github`, `octokit`, `githubClient`, `octokitClient`.
- `context.github` — the GitHub context object's client property.
- Identifiers initialized by calling `getOctokit(...)` directly or via known module objects (`github.getOctokit(...)`, `actions.getOctokit(...)`). (Known module object names currently: `github`, `actions`.)
- Simple `const` aliases of any of the above:
  `const gh = github`, `const client = getOctokit(token)`, `const myClient = context.github`.

**Flagged forms:**
- `` github.request(`GET /repos/${owner}/${repo}`, ...) `` — template literal with interpolations.
- `github.request("GET /repos/" + owner + "/" + repo, ...)` — string concatenation.
- `` github.request(`POST ${endpoint}`, ...) `` — opaque whole-route helper; thread a typed route from the caller instead of interpolating the entire path.
- `` context.github.request(`GET /repos/${owner}/${repo}`, ...) `` — `context.github` client.
- `` const gh = github; gh.request(`GET /repos/${owner}/${repo}`, ...) `` — aliased client.
- `` const client = getOctokit(token); client.request(`GET /repos/${owner}/${repo}`, ...) `` — `getOctokit` result alias.

**Out of scope:**
- `this.github.request(...)` — `this`-based member expressions are not resolved.
- `github.request(route, ...)` when `route` cannot be resolved to a write-once local initializer or a top-level `const` initializer. Top-level `let`/`var`, reassigned bindings, and enclosing-function locals are not resolved.
- `github.request("GET /repos/".concat(owner), ...)` — `.concat()`-built routes are not inspected.
- `github.request("GET /repos" + "/{owner}/{repo}", ...)` — compile-time constant concatenations are accepted.

**Safe alternative:**
```js
github.request("GET /repos/{owner}/{repo}", { owner, repo });
```

For helpers that receive the entire route as a parameter, there is no mechanical `{owner}` / `{repo}` rewrite. Pass a typed route string from the caller instead of interpolating `POST ${endpoint}` or `"POST " + endpoint` at the helper call site.

### `no-core-exportvariable-non-string`

Require `core.exportVariable(name, value)` calls to pass an explicit string value for the targeted low-false-positive cases: numeric literals, boolean literals, `null`, `undefined`, and `.length` member accesses.

Why: GitHub Actions environment variables exported by `core.exportVariable` are always strings. Relying on implicit coercion can silently emit `"null"`, `"undefined"`, `"true"`, or other unintended values into downstream expressions that read the variable.

**Detected forms:**
- `core.exportVariable("MY_VAR", 42)` — numeric literal value.
- `core.exportVariable("MY_FLAG", true)` / `...false` — boolean literal value.
- `core.exportVariable("MY_VAR", null)` / `...undefined` — null or undefined value.
- `core.exportVariable("MY_COUNT", items.length)` — `.length` member access.
- `core["exportVariable"]("MY_VAR", 42)` — computed string-literal property access.
- `coreObj.exportVariable("MY_VAR", 42)` — the `coreObj` alias for `@actions/core`.

**Out of scope:**
- Variable references (e.g. `core.exportVariable("MY_VAR", someVariable)`) — the rule does not resolve variable types.
- Methods other than `exportVariable` — use `no-core-setoutput-non-string` for `setOutput`.
- Objects whose name is not in the known `@actions/core` alias list (`core`, `coreObj`).

**Safe alternatives:**
- `core.exportVariable("MY_COUNT", String(items.length))` — explicit coercion.
- `core.exportVariable("MY_VAR", "")` — empty-string semantics when `null` / `undefined` is intended to mean "not set".

### `no-json-stringify-error`

Disallow `JSON.stringify()` on caught error variables. `Error` properties (`message`, `stack`, etc.) are non-enumerable, so `JSON.stringify(err)` silently produces `{}`.

**Detected scopes:**
- `try { } catch (err) { }` — catch-clause bindings.
- `p.catch(err => ...)` — inline arrow or function callbacks passed as the first argument to `.catch()`.
- `p.then(onFulfilled, err => ...)` — inline rejection handlers passed as the **second** argument to `.then()`, which are semantically equivalent to `.catch()`.

**Out of scope:** named-reference handlers such as `p.catch(handler)` or `p.then(ok, handler)` — the rule does not follow references across files or scopes.

Flagged forms:
- `JSON.stringify(err)` where `err` is a catch-clause or inline rejection-handler parameter.
- `JSON.stringify(err, null, 2)` (with replacer/space arguments).

Safe alternatives:
- `getErrorMessage(err)` from `error_helpers.cjs` (auto-suggested fix).
- `JSON.stringify({ message: err.message, stack: err.stack })` — explicitly serializing safe string properties.

### `no-math-minmax-array-spread`

Disallow spreading an iterable of unknown size into `Math.min(...)` / `Math.max(...)`. Spreading a large iterable into call arguments can throw `RangeError: Maximum call stack size exceeded` (the limit is engine and version dependent, commonly in the tens of thousands of elements). Iterables built from workflow runs, API responses, or file scans have no static size bound, so the crash only appears on large inputs.

**Detected forms:**
- `Math.max(...values)` / `Math.min(...values)` — identifier spread.
- `Math.max(...stats.durations)` — member expression spread.
- `Math.min(...runs.map(run => run.duration))` — call expression spread.
- `Math.max(...new Set(values))`, `Math.max(...(items ?? []))`, and `Math.max(...[...a, ...b])` — other potentially unbounded iterables.
- Conditional expressions, awaited values, and TypeScript wrappers around potentially unbounded values.
- `Math.max(0, ...values)` and `Math.min(a, b, ...values)` — fixed arguments do not bound the spread.
- `Math.max(...(a || b))` — logical expression spread.
- `Math.min(...a, ...b)` — one diagnostic for the call if any spread is unbounded, even with fixed arguments.
- `Math["max"](...values)` — computed access to the same methods.
- `Math.min.apply(Math, values)` / `Math.max.apply(null, values)` — unbounded argument arrays passed to `apply`.
- `Math.max.call(null, 0, ...values)` — unbounded spread after the `this` argument, with or without fixed arguments.

**Out of scope:**
- `Math.max(...[1, 2, 3])` — inline array literals without spreads are statically bounded by the source.
- Conditionals and logical expressions whose operands are all provably bounded.
- Calls where `Math` is shadowed by a local declaration.
- Destructured aliases such as `const { max } = Math; max(...values)`.

**Bounded-array heuristic:** `const` arrays initialized from fixed-size literals, optionally through `filter` or `slice`, are accepted only when no potentially mutating or escaping reference is found before use. References in shared loops or functions capturing the binding are checked regardless of source order; plain `.length` reads remain allowed. This is a conservative syntactic check, not control-flow or call-graph analysis: even an uncalled closure or a non-mutating method can cause a report. Straight-line references after use are ignored, and the rule does not model custom array methods or iterators.

**Safe alternative:**
- `values.reduce((a, b) => Math.max(a, b), -Infinity)` / `values.reduce((a, b) => Math.min(a, b), Infinity)` — folds the array without expanding it into arguments, using the same identity value `Math.max()` / `Math.min()` return on an empty array so the empty-input result matches the spread form instead of throwing.
- For calls with fixed arguments or multiple spreads, reduce each array separately, then combine the results and fixed arguments with the same Math method. Preserve the original argument evaluation and iteration order when rewriting calls with side effects.
- For array-like `apply` arguments such as `arguments`, use `Array.from(arguments).reduce(...)` to create an array before reducing.
- The direct `.reduce()` alternative applies only to known dense arrays. Use `Array.from(iterable).reduce(...)` when the operand may be a non-array iterable or a sparse array, so holes are visited as `undefined` as they are by spread. Include any fixed arguments in the initial value.

### `no-map-parseint-callback`

Disallow passing global `parseInt`, `Number.parseInt`, `globalThis.parseInt`, `window.parseInt`, or `self.parseInt` directly to `.map()`, `.flatMap()`, or `Array.from()` as a mapper. These callbacks receive the element index as their second argument, which `parseInt` interprets as the radix. For example, `['1', '2', '3'].map(parseInt)` returns `[1, NaN, NaN]`. Use `.map(value => parseInt(value, 10))` or `Array.from(values, value => parseInt(value, 10))` instead. Do not use `.map(Number)` as a replacement: `Number` converts the whole string (`12px` becomes `NaN`, an empty string becomes `0`, `1.5` stays `1.5`, and `0x10` becomes `16`), while `parseInt(value, 10)` reads a leading decimal integer. The suggestion preserves `thisArg` and any other trailing arguments, including their evaluation. This rule accepts no options.

Optional chaining is supported. Computed property names are recognized when they are string literals or template literals without substitutions. Locally shadowed global bindings are ignored.

The rule also flags `.filter()`, `.some()`, `.every()`, `.find()`, `.findIndex()`, and `.forEach()` callbacks: they pass the index as the second argument even when the callback result is used as a predicate or discarded. `.reduce()` and `.reduceRight()` are excluded because their callbacks use a different argument order.

### `no-path-startswith-without-separator`

Disallow `value.startsWith(root)` where `root` is a bare `path.resolve()`/`path.join()`/`path.normalize()` result (directly or via a single-assignment variable). `/work/repo-evil` passes a `startsWith("/work/repo")` check. Compare against `root.endsWith(path.sep) ? root : root + path.sep` (plus `=== root`) or use `path.relative()` and reject `relative === ".."`, `relative.startsWith(".." + path.sep)`, or `path.isAbsolute(relative)`.

The rule does not restrict the receiver when the argument is a bare path result: even a URL or log line is reported. It also reports unresolved root identifiers and member expressions when the receiver is a path call or a variable derived from one, including a variable walked upward with `path.dirname()`. Literal prefixes and known separator-terminated values are excluded. This heuristic does not infer that a parameter receiver is a path.

The rule resolves `path` and `node:path` imports and `require()` bindings, including aliases, destructured methods and separators, and `posix` and `win32` variants. It recognizes `path.join()` when its last argument, or `path.normalize()` when its argument, ends syntactically in a compatible path separator binding or a string or template literal ending in `/` for generic and POSIX paths, or `\` for explicit `win32` paths. It also recognizes these terminators as the last operand of a `+` expression. A single literal `/` passed to generic or POSIX `path.resolve()` is recognized as a filesystem root. Other `path.resolve()` calls are treated as bare. This is a conservative syntactic check: it does not prove that earlier `path.join()` arguments are nonempty, and it flags forward-slash terminators for `win32` even though Node normalizes them. A root-relative Windows path can also prefix UNC paths; use a drive-qualified resolved path for containment.

For direct calls on a path module binding, the rule suggests adding the matching separator only when missing, evaluating the path call once. The suggestion excludes a non-root directory itself; allow equality separately when needed.

### `no-split-filter-trim-without-trim-map`

Disallow filtering delimiter-separated `.split()` results by whether `value.trim()` is nonempty without trimming the retained values. For example, `.split(",").filter(value => value.trim())` removes blank entries but preserves whitespace in the others. Use `.split(",").map(value => value.trim()).filter(Boolean)` instead.

### `no-misplaced-error-code-definition`

Require exported constants whose names end in `_ERROR_CODE` or `_REASON_CODE` to be defined in the centralized `error_codes.cjs` registry. Local-only constants are allowed because they do not establish a shared code outside the registry.

**Flagged form:**
```js
const POLICY_FILE_PROTECTION_DENIED_REASON_CODE = "POLICY_FILE_PROTECTION_DENIED";
module.exports = { POLICY_FILE_PROTECTION_DENIED_REASON_CODE };
```

**Safe alternative:**
Define and export the constant from `error_codes.cjs`, then import it where needed.

### `prefer-number-isnan`

Prefer `Number.isNaN()` over global `isNaN()` to avoid silent coercion of non-numeric inputs.

Global `isNaN()` coerces its argument before testing, so `isNaN("123")` returns `false` because `"123"` coerces to the number `123` — masking that the input was a string. `Number.isNaN()` is strict and does not coerce, making numeric validation reliable when handling raw inputs such as environment variables or API strings.

Flagged forms:
- `isNaN(x)`
- `globalThis.isNaN(x)` / `globalThis["isNaN"](x)`
- `window.isNaN(x)` / `window["isNaN"](x)`
- `global.isNaN(x)` / `global["isNaN"](x)`

Locally shadowed bindings (e.g. `const isNaN = Number.isNaN`) are intentionally excluded.

### `prefer-structured-clone`

Prefer `structuredClone(...)` over `JSON.parse(JSON.stringify(...))` for deep-cloning data. The JSON round trip is slower, drops values such as `undefined` and functions, converts `Date` instances to strings, and throws on circular references.

**Detected forms:**
- `JSON.parse(JSON.stringify(value))`
- `JSON["parse"](JSON["stringify"](value))`

The rule only reports a `JSON.stringify(...)` call with exactly one argument, because replacer or indentation arguments change the round-trip semantics.

The rule suggests replacing the round trip with `structuredClone(value)` unless `value` is an identifier that is assigned a function-valued property, initialized with a function-valued object property, or checked with `typeof value.property === "function"` anywhere in the file. Those identifiers are still reported, but without a suggestion, because `structuredClone` throws on functions while JSON serialization silently drops them.

### `no-throw-plain-object`

Disallow throwing or rejecting with plain object literals. Plain objects lack a `.stack` trace and a meaningful `.message` string, making errors hard to debug and incompatible with catch-clause error utilities such as `getErrorMessage`.

**Detected forms:**
- `throw { message: "not found" }` — object literal with a `message` property.
- `throw { code: 500, message: "internal" }` — object literal with extra fields.
- `throw {}` — empty object literal.
- `throw { ...base, code: 1 }` — spread elements or computed keys (no autofix suggestion, only an error).
- `throw cond ? { message: "x" } : new Error("y")` — conditional result branches.
- `throw err || { message: "x" }` — logical result branches (`&&`, `||`, `??`).
- `const e = { message: "x" }; throw e` — `const` object-literal bindings (no suggestion).
- `Promise.reject({ message: "x" })` — rejection through the unshadowed global `Promise`.
- `new Promise((_, reject) => reject({ message: "x" }))` — calls to the second parameter of an inline executor, resolved by binding rather than parameter name.

Parentheses and TypeScript assertions are unwrapped. The same result-branch and `const` checks apply to rejection arguments. Reassigned executor callbacks are not checked.

**Out of scope:**
- `throw err` — identifier references other than direct `const` object-literal bindings are not checked.
- Aliased Promise APIs and executors defined outside `new Promise(...)` are not resolved.
- `throw new Error(...)` — `Error` constructor calls are always accepted.
- `throw Object.assign(new Error(...), { ... })` — already in the recommended form.

**JSON-RPC exemption:** Objects that match the JSON-RPC error shape `{ code: <negative integer literal>, message: <any>, data?: <any> }` are intentionally exempt in all detected forms, including rejections. At protocol boundaries, the receiver reads these fields directly instead of using a stack trace. Only plain `code`, `message`, and optional `data` keys are allowed, and `message` must appear once. Parentheses, as in `-(32602)`, are allowed; named constants, positive or fractional codes, and missing required keys do not qualify.

**Safe alternatives:**
- `throw new Error(message)` — minimal form.
- `throw Object.assign(new Error(message), { code, ... })` — attaches extra context while preserving the stack trace.

The rule suggests passing a string literal or template literal `message` to `Error` and attaching any remaining properties with `Object.assign(...)`. With no `message`, it suggests `new Error()` instead. Other message expressions (including shorthand `{ message }`) are reported without a suggestion, because `Error` could coerce the value. The rule also withholds suggestions for comments inside the literal, duplicate `message` keys, `__proto__` keys, spreads, computed keys, methods, and accessors, or when moving template interpolation could change evaluation order. Objects inside TypeScript assertion wrappers are reported without suggestions to avoid invalidating types such as `as const`.

### `no-core-setoutput-non-string`

Require `core.setOutput(name, value)` calls to pass an explicit string value for the targeted low-false-positive cases: numeric literals, boolean literals, `null`, `undefined`, and `.length` member accesses.

Why: GitHub Actions step outputs are strings. Relying on implicit coercion can silently emit `"null"`, `"undefined"`, `"true"`, or other unintended values into downstream expressions.

Typical fixes:
- `core.setOutput("count", String(count))`
- `core.setOutput("optional", "")` when empty-string semantics are intended for `null` / `undefined`

### `no-unsafe-catch-error-property`

Disallow direct access to `.message`, `.stack`, `.code`, `.status`, `.cause`, or `.name` on a `catch (err)` binding unless the code first proves the thrown value is safe to inspect.

Accepted guards:
- `getErrorMessage(err)`
- `err instanceof Error`
- `typeof err === "object" && err !== null`

Why: JavaScript can throw non-`Error` values, so `err.message` is not always safe.

### `no-unsafe-promise-catch-error-property`

Disallow the same unsafe error-property accesses inside inline promise rejection handlers such as `.catch(err => ...)`.

This rule mirrors `no-unsafe-catch-error-property`, but for promise rejection values rather than `catch` clauses. Truthiness checks such as `err && err.message` are recognized for the accessed property.

### `prefer-get-error-message`

Prefer `getErrorMessage(err)` over the repeated pattern `err instanceof Error ? err.message : String(err)`.

Why: `getErrorMessage(err)` centralizes safe error extraction and also sanitizes HTML error-page responses in the gh-aw runtime helpers.

### `require-async-entrypoint-catch`

Require bare calls to module-scope async entrypoints such as `main()` to be chained with `.catch(...)` when they are invoked outside an async context.

Flagged form:
- `main();`

Safe alternatives:
- `main().catch(err => { ... });`
- `await main();` when already inside an async function

### `require-await-core-summary-write`

Require `core.summary.write()` (including known aliases and fluent `core.summary.*().write()` chains) to be awaited when used as a bare expression.

Why: `core.summary.write()` returns a promise. Dropping it can truncate or lose the step summary if the process exits first.

Intentional exception:
- `void core.summary.write()` is treated as an explicit deliberate discard marker.

### `require-error-cause-in-rethrow`

Require rethrown `new Error(...)` values inside a `catch` block to preserve the original failure with `{ cause: err }` when the new message already references the caught error or a direct alias of it.

Flagged form:
- `throw new Error(\`failed: ${getErrorMessage(err)}\`);`

Safe alternative:
- `throw new Error(\`failed: ${getErrorMessage(err)}\`, { cause: err });`

### `require-fetch-try-catch`

Require awaited `fetch(...)` calls to be wrapped in `try/catch`, including member-chained promise forms rooted in `fetch(...)`.

Why: `fetch` rejects with `TypeError` on network failures (DNS errors, connection refused, timeouts surfaced as aborts, etc.). Without either an enclosing `try/catch` or an explicit promise rejection handler, the action crashes with an unhelpful uncaught exception.

**Flagged forms:**
- `await fetch(url);`
- `await fetch(url).then(res => res.json());`
- `await fetch(url).then(ok).finally(cleanup);`

**Not flagged:**
- `try { await fetch(url).then(res => res.json()); } catch (err) {}`
- `await fetch(url).catch(handleFetchError);`
- `await fetch(url).then(onFulfilled, onRejected);`

**Out of scope:**
- locally shadowed `fetch` bindings such as `async function f(fetch) { await fetch(url); }`
- named-reference rejection handlers are not inspected for correctness; the rule only checks that `.catch(handler)` or `.then(ok, onErr)` is present on the awaited fetch chain

### `require-fetch-response-body-try-catch`

Require awaited `.json()` or `.text()` calls on a `fetch(...)` response to be wrapped in `try/catch`. Reading a response body can reject when the stream errors, and `.json()` can also reject for invalid JSON; an unhandled rejection crashes the action with an unhelpful exception.

**Flagged forms:**
- `await fetch(url).json();`
- `const response = await fetch(url); await response.text();`

The rule recognizes direct global `fetch(...)` chains and identifiers assigned from a bare `await fetch(...)`. It supports direct or string-literal computed body methods, such as `response["json"]()`.

**Not flagged:**
- `try { await fetch(url).json(); } catch (err) {}`
- `try { await response.text(); } catch (err) {}` when `response` was assigned from `await fetch(...)`

**Out of scope:**
- body methods other than `.json()` and `.text()`
- response values not resolved to a bare `await fetch(...)`
- calls in deferred callbacks nested within a `try` block, because that `try` cannot catch their asynchronous failures

### `require-fetch-timeout`

Require `fetch(...)` calls to include a `signal` option so requests can be aborted instead of hanging indefinitely.

Why: without an abort signal, a stalled network call can block the action until the workflow/job timeout ends it.

**Flagged forms:**
- `fetch(url);`
- `fetch(url, null);`
- `fetch(url, undefined);`
- `fetch(url, { method: "GET" });`
- `const options = { method: "GET" }; fetch(url, options);`
- `fetch(url, { signal: null });`
- `fetch(url, { ...options, signal: null });`
- `const fetch = require("node-fetch"); fetch(url);`
- `globalThis.fetch(url, { method: "GET" });`

**Not flagged:**
- `fetch(url, { signal: AbortSignal.timeout(10_000) });`
- `fetch(url, { signal: controller.signal });`
- `const options = { signal }; fetch(url, options);`
- `fetch(url, options);` (parameters and other unresolvable options are not inspected)
- `fetch(url, { ...options });` (spread may already include `signal`)
- `obj.fetch(url);` (only global `fetch` calls are in scope)

The rule checks imported, required, and global-object-destructured `fetch` bindings but ignores locally defined function shadows. It inspects same-scope `const` object initializers only when the binding has no other uses that could mutate or expose the object. Object spreads remain permissive unless a later explicit nullish `signal` overrides them. Choose an appropriate timeout for the request, following the `AbortSignal.timeout(...)` convention in `actions/setup/js`.

### `require-fs-io-try-catch`

Require `fs.statSync`, `fs.readdirSync`, `fs.copyFileSync`, `fs.unlinkSync`, and `fs.renameSync` calls to be wrapped in `try/catch`.

Why: these synchronous filesystem methods throw on missing files, permission errors (`EACCES`), busy resources (`EBUSY`), and other I/O failures. An unhandled throw crashes the action without surfacing a useful diagnostic message.

**Detected forms:**
- `fs.statSync(path)` — direct call on a known `require("fs")` result.
- `fs["readdirSync"](dir)` — computed string-literal property access.
- `const { unlinkSync } = require("fs"); unlinkSync(path)` — destructured binding from `require("fs")` or `require("node:fs")`.
- ESM namespace imports: `import * as fs from "fs"; fs.copyFileSync(src, dest)`.
- ESM named imports: `import { renameSync } from "fs"; renameSync(src, dest)`.
- Bare unbound identifiers: `statSync(path)` when `statSync` is not a locally bound variable.

**Out of scope:**
- Objects whose `require` source is not the Node `fs` / `node:fs` module.
- `try { ... } finally { ... }` without a `catch` clause is still flagged.

**Safe alternative:**
```js
try {
  fs.statSync(filePath);
} catch (err) {
  throw new Error("fs.statSync failed: " + (err instanceof Error ? err.message : String(err)), { cause: err });
}
```

### `require-fs-chmod-try-catch`

Require `fs.chmodSync` and `fs.fchmodSync` calls to be wrapped in `try/catch`.

Why: these calls can throw for missing files or descriptors, permission errors, and unsupported filesystems. A call-site catch preserves useful error context.

**Detected forms:**
- `fs.chmodSync(path, mode)` and `fs["chmodSync"](path, mode)`.
- `fs.fchmodSync(fd, mode)`.
- Bindings imported or required from `fs` / `node:fs`, including destructured bindings.

**Out of scope:**
- Objects that are not resolved to the Node `fs` / `node:fs` module.
- `try { ... } finally { ... }` without a `catch` clause is still flagged.

### `require-fs-close-sync`

Require file descriptors returned by `fs.openSync(...)` to be closed with `fs.closeSync(fd)` in the same enclosing function.

Why: unclosed descriptors leak file handles for the lifetime of the process and can eventually surface as unrelated `EMFILE` failures.

**Detected forms:**
- `const fd = fs.openSync(path, "w")` with no matching `fs.closeSync(fd)` in the same enclosing function.
- `let fd; fd = fs.openSync(path, "w")` with no matching `fs.closeSync(fd)` in the same enclosing function.

**Accepted close forms** (in the same enclosing function):
- `fs.closeSync(fd)`, including inside `try`/`finally`.
- Property access and single-level aliases such as `fs.closeSync(handle.fd)` after `const handle = { fd }`, or `fs.closeSync(alias)` after `const alias = fd`.

**Out of scope:**
- Destructured bindings and inline argument forms such as `consume(fs.openSync(...))`.
- Close calls placed in a nested function, including cleanup callbacks such as `const cleanup = () => fs.closeSync(fd)`, and cross-function close pairs (open in one function, close in another). Only closes in the same enclosing function count.
- Strict control-flow proof. A `fs.closeSync(fd)` anywhere in the enclosing function body is accepted.

### `require-fs-sync-try-catch`

Require `fs.readFileSync`, `fs.writeFileSync`, and `fs.appendFileSync` calls to be wrapped in `try/catch`.

Why: these synchronous filesystem calls throw on missing files, permission errors, and disk failures, which otherwise crash the action without useful context.

Current scope:
- direct `fs.readFileSync(...)`
- known `require("fs")` aliases
- destructured aliases such as `const { readFileSync } = require("fs")`

Diagnostics identify the resolved fs method by name, even when the call uses an alias.
For a used, single-identifier `const` or `let` declaration, the rule can suggest
hoisting the binding and assigning it inside a try/catch; this converts `const` to `let`.

### `require-json-parse-try-catch`

Require `JSON.parse(...)` calls to be wrapped in `try/catch`.

Why: malformed JSON should produce a controlled failure path in runtime scripts rather than an uncaught exception.

Out of scope:
- aliased or destructured `JSON.parse` references such as `const parse = JSON.parse`

### `require-parseInt-radix`

Require `parseInt()` to include an explicit radix argument.

Flagged forms:
- `parseInt(value)`
- `Number.parseInt(value)`
- `globalThis.parseInt(value)`

The rule also rejects statically known invalid radices, including values that coerce to zero and enable implicit base detection. Dynamic radix expressions are not evaluated; global-object paths such as `globalThis.Number.NaN`, `window.Number.NaN`, and `global.Number.NaN` are not checked.

Optional calls and direct `.call` invocations are checked. `.apply` is checked when its argument list is an array literal without relevant spreads; unknown argument lists are out of scope. Aliases, destructured references, and `self.parseInt` are out of scope.

Why: omitting the radix allows implicit base detection, which can silently accept prefixes such as `0x`.

### `require-nan-check-after-env-numeric-parse`

Require NaN validation after parsing numeric values from `process.env`.

Why: `parseInt`, `parseFloat`, `Number.parseInt`, `Number.parseFloat`, and `Number()` silently return `NaN` for malformed environment input (empty string, typo, unexpected value). An unvalidated `NaN` can propagate silently into comparisons (e.g. rate-limit thresholds, size limits, timeouts), loop bounds, or GitHub API payloads without any error surfacing.

**Detected parse forms (first argument must trace back to `process.env`):**
- `parseInt(process.env.FOO, 10)` — global `parseInt`
- `parseFloat(process.env.FOO)` — global `parseFloat`
- `Number.parseInt(process.env.FOO, 10)` — `Number.parseInt`
- `Number.parseFloat(process.env.FOO)` — `Number.parseFloat`
- `Number(process.env.FOO)` — `Number` conversion function
- `+process.env.FOO` — unary numeric conversion

**Detected env-access patterns in the first argument:**
- Direct: `process.env.FOO`
- Logical fallbacks: `process.env.FOO || "default"`, `process.env.FOO ?? "default"`
- Optional chaining: `process.env.FOO?.trim()`
- Ternary: `process.env.FOO ? process.env.FOO : "default"`
- `String(process.env.FOO)`, template literals, and one-level `const` aliases, including `const { FOO } = process.env`
- TypeScript assertions and non-null expressions: `process.env.FOO as string`, `process.env.FOO!`

The rule tracks conversions assigned to an identifier in a declaration or an `=` assignment, including logical expressions and arguments to the unshadowed global `Math.min`, `Math.max`, `Math.floor`, `Math.round`, `Math.ceil`, and `Math.trunc`. Only `||` replaces a `NaN` left operand; conversions on the left of `??` or `&&`, and on the right of any logical operator, still require validation. Inline conversions, object properties, member assignments, class fields, destructuring or default assignment targets, destructured aliases with defaults, and aliases beyond one level are out of scope.

**Considered validated when** the same binding is passed as the sole argument to `Number.isNaN(...)`, `isNaN(...)`, `Number.isFinite(...)`, `isFinite(...)`, `Number.isInteger(...)`, or `Number.isSafeInteger(...)`, optionally wrapped in an unshadowed global `Number(...)` conversion, unary `+`, or TypeScript assertion or non-null expression. The rule also recognizes `n !== n`, truthiness conditions in `if`, ternary, and loop tests, and identifiers on the left of `||` or `&&` (not `??`). Checks can occur anywhere in the file, including after first use; the rule does not analyze control flow or whether a check occurs after each assignment.

**Safe pattern:**
```js
const maxRuns = parseInt(process.env.MAX_RUNS, 10);
if (Number.isNaN(maxRuns)) throw new Error("MAX_RUNS must be a valid integer");
```

### `require-mkdirsync-try-catch`

Require `fs.mkdirSync` calls to be wrapped in `try/catch`.

Why: `mkdirSync` throws synchronously on permission errors, invalid paths, or unexpected filesystem state. An unhandled throw crashes the action without surfacing a useful diagnostic.

For known non-recursive calls, the diagnostic and suggestion also note that an existing directory throws `EEXIST` and that the catch should inspect `err.code`. Calls with `{ recursive: true }` do not throw `EEXIST` for an existing directory; calls with unknown options or spreads use the generic diagnostic and suggestion.

**Detected forms:**
- `fs.mkdirSync(dir)` / `fs.mkdirSync(dir, { recursive: true })` — direct calls on a known `require("fs")` result.
- `fs["mkdirSync"](dir, ...)` — computed string-literal property access.
- `const { mkdirSync } = require("fs"); mkdirSync(dir)` — destructured binding from `require("fs")` or `require("node:fs")`.
- ESM namespace imports: `import * as fs from "fs"; fs.mkdirSync(dir)`.
- ESM named imports: `import { mkdirSync } from "fs"; mkdirSync(dir)`.

**Out of scope:**
- Objects whose `require` source is not the Node `fs` / `node:fs` module (e.g. `mockFs.mkdirSync`, `storage.mkdirSync`, or `const fs = require("mock-fs"); fs.mkdirSync`).
- Other `fs` methods such as `existsSync` — use `require-fs-sync-try-catch` for `readFileSync`, `writeFileSync`, and `appendFileSync`; use `require-fs-io-try-catch` for `statSync`, `readdirSync`, `copyFileSync`, `unlinkSync`, and `renameSync`.
- `try { ... } finally { ... }` without a `catch` clause is still flagged.

**Safe alternative:**
```js
try {
  fs.mkdirSync(dir, { recursive: true });
} catch (err) {
  throw new Error("fs.mkdirSync failed: " + (err instanceof Error ? err.message : String(err)), { cause: err });
}
```

### `require-mkdtempsync-try-catch`

Require `fs.mkdtempSync` and `fs.mkdtempDisposableSync` calls to be wrapped in `try/catch`.

Why: Both methods throw synchronously when the parent directory does not exist, permissions are denied, or disk space is exhausted. A call-site catch can name the failed directory prefix while preserving the native error as its cause. A subsequent cleanup `try/finally` does not catch creation failures, so this idiom is still flagged.

A catch outside a known deferred callback, an async function, or a constructor callback is not considered protection. Other callbacks are assumed synchronous.

**Detected forms:**
- `fs.mkdtempSync(prefix)` — direct call on a known `require("fs")` result.
- `fs["mkdtempSync"](prefix)` — computed string-literal property access.
- `require("fs").mkdtempSync(prefix)` — direct call on the module.
- `const { mkdtempSync } = require("fs"); mkdtempSync(prefix)` — destructured binding from `require("fs")` or `require("node:fs")`.
- ESM namespace and default imports: `import * as fs from "fs"; fs.mkdtempSync(prefix)` or `import fs from "node:fs"`.
- ESM named imports: `import { mkdtempSync } from "fs"; mkdtempSync(prefix)`.
- Method extraction and destructuring from a bound fs object: `const mk = fs.mkdtempSync; mk(prefix)` or `const { mkdtempSync } = fs; mkdtempSync(prefix)`.
- Sequence callees: `(0, fs.mkdtempSync)(prefix)`.

The same forms are detected for `mkdtempDisposableSync`; diagnostics and suggestions use the actual method name.

**Out of scope:**
- Reassigned bindings and bindings shadowed by parameters or local declarations.
- Objects whose `require` source is not the Node `fs` / `node:fs` module (e.g. `mockFs.mkdtempSync`, `storage.mkdtempSync`, or `const fs = require("mock-fs"); fs.mkdtempSync`).
- Other `fs` methods such as `mkdirSync` — use `require-mkdirsync-try-catch`; use `require-fs-io-try-catch` for `statSync`, `readdirSync`, `copyFileSync`, `unlinkSync`, and `renameSync`.
- `try { ... } finally { ... }` without a `catch` clause is still flagged.

**Suggestion limitations:** Single-identifier `const` and `let` declarations can be hoisted when the call is the initializer and the declaration has no comments or self-references. The suggestion changes `const` to `let`, making the binding reassignable; review this change before applying it. Other declarations, expression-bodied callbacks (including synchronous callbacks), missing arguments, and spread arguments receive no suggestion. Suggestions capture the prefix once at the call site; if it is not a string or its evaluation fails, the message uses `<unavailable>`.

**Safe alternative:**
```js
try {
  const tmpDir = fs.mkdtempSync(prefix);
  // use tmpDir here
} catch (err) {
  throw new Error(`fs.mkdtempSync failed for prefix ${prefix}`, { cause: err });
}
```

### `require-realpathsync-try-catch`

Require `fs.realpathSync` calls to be wrapped in `try/catch`.

Why: `realpathSync` throws synchronously when the target path is missing, permissions are denied, or a symlink cycle is encountered. Handle the error at the call site, either by propagating it with context or using an appropriate fallback. For path containment or symlink checks, treat failure as denial rather than using an unresolved path.

**Detected forms:**
- `fs.realpathSync(path)` — direct call on a known `require("fs")` result.
- `fs["realpathSync"](path)` — computed string-literal property access.
- `fs.realpathSync.native(path)` — including computed `"native"` access and named imports.
- `const rp = fs.realpathSync; rp(path)` — stable aliases of a method on a known fs binding.
- `fs.realpathSync?.(path)` — optional calls.
- `const { realpathSync } = require("fs"); realpathSync(path)` — destructured binding from `require("fs")` or `require("node:fs")`.
- ESM namespace imports: `import * as fs from "fs"; fs.realpathSync(path)`.
- ESM named imports: `import { realpathSync } from "fs"; realpathSync(path)`.

**Out of scope:**
- Objects whose `require` source is not the Node `fs` / `node:fs` module.
- Aliases of `realpathSync.native` and multi-step aliases such as `const rp2 = rp` are not tracked.
- Calls inside a `try` block with a `catch` clause, unless a deferred boundary is recognized.
- `try { ... } finally { ... }` without a `catch` clause is still flagged.

Function declarations are treated as deferred boundaries even if called synchronously inside the `try`. The rule does not follow callbacks stored in variables, so it may miss a deferred arrow or function expression declared inside a `try` and passed by reference.

**Suggestions:** expression and return statements can be wrapped in `try/catch`. For a direct initializer of a single `const` or `let` identifier in a block, the suggestion hoists it as `let` and assigns inside the `try` to preserve its scope. Review the change from `const` to `let` before applying it. Multi-declarator statements, loop headers, top-level declarations, and other unsafe declaration forms receive no suggestion.

**Safe alternative:**
```js
try {
  const resolved = fs.realpathSync(path);
} catch (err) {
  throw new Error("fs.realpathSync failed: " + (err instanceof Error ? err.message : String(err)), { cause: err });
}
```

### `require-new-url-try-catch`

Require `new URL(variable)` calls to be wrapped in `try/catch`.

An enclosing `try` protects synchronous IIFEs and callbacks passed as the first argument to known synchronous array methods such as `map` and `forEach`. This is a name-based approximation: custom methods with the same names are assumed synchronous. Other function boundaries, including async functions and promise callbacks, require their own `try/catch`, even when the promise is awaited.

### `require-decodeuricomponent-try-catch`

Require `decodeURIComponent(...)` and `decodeURI(...)` on dynamic input to be wrapped in `try/catch`.

Malformed percent-encoded input throws `URIError` and can crash the action if left unhandled.

Why: the `URL` constructor throws a `TypeError` when given an invalid or relative URL string, which crashes the action with an unhelpful uncaught exception.

**Detected forms:**
- `new URL(urlStr)` — first argument is a runtime-dynamic expression.
- `new URL(process.env.GITHUB_SERVER_URL)` — environment variable reference.
- `` new URL(`https://${host}/path`) `` — template literal with expressions.
- `new URL(host + "/x")` — string concatenation containing a variable.
- `new URL("/path", base)` — dynamic second (base) argument.
- `new URL(...args)` — spread arguments, which may contain invalid values or no arguments.
- `new globalThis.URL(urlStr)`, `new global.URL(urlStr)`, and `new window.URL(urlStr)` — unshadowed global-object constructors.
- `new NodeURL(urlStr)` when `NodeURL` is a named `URL` import or destructured `require` binding from `url` or `node:url`.
- `new url.URL(urlStr)` for Node URL namespace imports or `require` bindings, including direct `require("url").URL` and aliases of that member.
- `new URL()` — zero arguments (always throws `TypeError` at runtime).

**Out of scope (not flagged):**
- `new URL("https://github.com")` — compile-time constant string literal or static concatenation.
- `` new URL(`https://github.com/static`) `` — template literal with no expressions.
- `new URL("https://github.com" + "/owner/repo")` — concatenation of string literals only.
- `new URL(import.meta.url)` — `import.meta.url` is always a valid absolute URL in ES modules.
- `new URL("./relative/path", import.meta.url)` — `import.meta.url` as the base is safe.
- `function parse(URL, value) { return new URL(value); }` — `URL` shadowed by an unrelated local binding is not the global constructor.
- Calls already inside a `try` block with a `catch` clause.

**Known limitation — no autofix for `VariableDeclaration`:** when the flagged `new URL(...)` appears as the initializer of a variable declaration (`const u = new URL(urlStr)`), the rule reports the error but emits no autofix suggestion. Wrapping that statement in `try { ... } catch { ... }` would move subsequent uses of `u` outside the `try` block, leaving them referencing an undeclared binding. Only `ExpressionStatement` and `ReturnStatement` positions receive an autofix suggestion.

**Safe alternative:**
```js
try {
  const u = new URL(urlStr);
  // use u here
} catch (err) {
  throw new Error("URL constructor call failed: " + (err instanceof Error ? err.message : String(err)), { cause: err });
}
```

### `require-return-after-core-setfailed`

Require a `return`, `throw`, `break`, `continue`, or `process.exit()` statement immediately after `core.setFailed()` to prevent execution from continuing after a failure is declared.

Why: `core.setFailed()` only marks the action as failed at the end of the run — it does **not** stop execution. Any code that follows continues to run in a failed state, which can produce misleading output or unexpected side effects.

**Detected forms:**
- `core.setFailed(...)` — direct non-computed call on a known `@actions/core` alias (`core`, `coreObj`).
- `core["setFailed"](...)` — computed string-literal property access.
- `const c = core; c.setFailed(...)` — single-assignment alias for a core-like object.
- `const { setFailed } = core; setFailed(...)` — destructured binding from a core-like object (including renamed destructuring such as `const { setFailed: sf } = core`).

**Accepted control-transfer statements:**
- `return` / `return value`
- `throw new Error(...)`
- `process.exit(...)`
- `break` (only when no executable continuation follows the loop, switch, or labeled target within the current function)
- `continue` (inside a loop body)

**Out of scope:**
- Calls on unrecognized objects: `other.setFailed("bad")` is not flagged.
- `setFailed("bad")` as a bare identifier call (not destructured from a core alias) is not flagged.

Diagnostics identify the continuation statement's kind and line, distinguishing direct siblings, outer-block code, and post-loop or post-switch code. A `break` with executable code after its target is reported even when the break is outside the immediate block containing `core.setFailed()`.

**Known limitation:** `continue` remains accepted for loop guards, even though later iterations and post-loop statements can still run in a failed state.

When a block ends with `core.setFailed()` followed by a call that may perform cleanup, no return suggestion is offered because it would skip that call. Preserve required cleanup, then return or throw before further work; the diagnostic requires manual review rather than assuming the call is safe to skip.

An enclosing `finally` block also counts as a continuation after a break. No return suggestion is offered for this continuation because `finally` still executes after return; preserve cleanup and guard or move further work out of `finally`.

**Cross-block fall-through:** the rule also flags `core.setFailed(...)` that is the last statement of a nested block when the enclosing block has a subsequent statement that would execute unconditionally after the nested block exits:
```js
// Flagged — doMore() runs after setFailed even though they are in different blocks
function f() {
  if (!ok) {
    core.setFailed("msg");
  }
  doMore();
}
```

**Safe alternative:**
```js
if (!ok) {
  core.setFailed("msg");
  return;
}
doMore(); // only reached when ok is true
```

### `require-spawnsync-error-check`

Require `spawnSync` result variables to check `result.error` in addition to `result.status`.

Why: when `spawnSync` cannot spawn the child process (e.g. `ENOENT`, `ETIMEDOUT`), `result.status` is `null` and `result.error` holds the actual `Error`. Checking only `result.status` silently swallows spawn-level failures or reports a misleading "exit null" diagnostic.

**Detected forms:**
- `const result = spawnSync(cmd, args)` — unqualified `spawnSync` identifier.
- `const result = childProcess.spawnSync(...)` — `childProcess` namespace alias.
- `const result = child_process.spawnSync(...)` — `child_process` namespace alias.
- Object-destructuring: `const { status, error } = spawnSync(...)` — the destructured `error` binding must appear in a guard position.
- Renamed destructuring: `const { error: spawnError } = spawnSync(...)` — the renamed binding must appear in a guard position.
- String-literal key: `const { "error": spawnError } = spawnSync(...)`.

**Accepted guard positions for `.error`:**
- `if (result.error) throw result.error;` — direct truthiness check as an `if` test.
- `if (result.error !== undefined) throw result.error;` — binary comparison as an `if` test.
- `if (result.status !== 0 || result.error) throw result.error;` — `.error` on the right side of `||` where the full expression is the `if` test.
- `throw result.error;` / `return result.error;` — direct throw or return.
- `const e = result.error; if (e) throw e;` — single-assignment immutable alias that is later guarded.

**Out of scope (not recognized as valid guards):**
- `result.error && result.error.message` — right-hand side of `&&` is not an independent guard.
- `result.error || new Error("fallback")` — `||` right-hand operand is not a guard.
- `result.error ?? null` — nullish coalescing is not a guard.
- `core.info(String(result.error))` — logging without a conditional check does not count.
- `AssignmentExpression` forms (`result = spawnSync(...)`) and inline chains (`spawnSync(...).status`) are not analyzed.
- Passing the result object to a helper function that internally checks `.error` is not recognized.
- Mutable aliases (`let e = result.error; e = undefined; if (e) throw e`) are rejected because the original value may have been discarded before the guard.

### `prefer-core-logging`

Prefer `@actions/core` logging methods (`core.info`, `core.debug`) over `console.log`, `console.info`, and `console.debug`.

`core.*` logging methods integrate with the GitHub Actions annotation system (errors and warnings appear as file annotations in the UI) and produce structured log output. `global.core` is always available via `shim.cjs` in the Node.js context and via `github-script` in the Actions context.

**Covered methods and their replacements:**

| `console.*` method | Suggested replacement |
|---|---|
| `console.log` | `core.info` |
| `console.info` | `core.info` |
| `console.debug` | `core.debug` |

**Intentionally excluded: `console.error` and `console.warn`**

`console.error` and `console.warn` write to **`process.stderr`**, while `core.error` and `core.warning` emit GitHub Actions workflow commands to **`process.stdout`**. For processes that own stdout as a data/protocol channel — such as stdio MCP servers and transports — replacing stderr logging with stdout logging would corrupt the JSON-RPC stream. Because the stream change is not behavior-preserving, the rule never reports `console.error` or `console.warn` and offers no suggestion to replace them.

**Why the exclusion does not extend to `log` / `info` / `debug`**

The risk above comes from the stream *change* (stderr → stdout), not from workflow commands as such. `console.log`, `console.info`, and `console.debug` already write to `process.stdout` (`console.debug` is an alias of `console.log` in Node.js), and their replacements also write to `process.stdout` — `core.info` writes a plain message, `core.debug` writes a `::debug::` workflow command. Since both sides use the same stream, the substitution cannot move output onto a stdio protocol channel that was previously clean: a process that owns stdout for framing is already corrupting it by calling `console.log` at all. No stdio-owning file exclusion is therefore applied to these three methods.


### `no-child-process-interpolated-command`

Disallow interpolated template literals and dynamic string concatenation as command arguments to shell-evaluated `child_process` calls.

Why: command strings evaluated by a shell (`exec`, `execSync`, `spawn` / `spawnSync` with `shell: true`, and `execFile` / `execFileSync` with `shell: true`) can become shell-injection vectors when command content is assembled dynamically.

**Detected forms (when bound to `child_process` / `node:child_process`):**
- `const { execSync } = require("child_process"); execSync(\`git checkout ${branch}\`)`
- `const cp = require("child_process"); cp.exec("git checkout " + branch)`
- `const run = cp.execSync; run("git checkout " + branch)` — member alias call.
- `spawn(\`git checkout ${branch}\`, { shell: true })` — shell-enabled spawn.
- `execFileSync("git " + branch, ["status"], { shell: true })` — shell-enabled execFileSync.
- `spawn("git checkout " + branch, ...opts)` — spread options are treated conservatively as potentially shell-enabled.
- ESM imports are recognized (`import { execSync } from "node:child_process"`).
- `` execSync(`git checkout ${branch}`.trim()) `` — chained string-normalizing methods (`trim`, `trimStart`, `trimEnd`, `toLowerCase`, `toUpperCase`, `toLocaleLowerCase`, `toLocaleUpperCase`, `replace`, `replaceAll`, `normalize`) are unwrapped before the check.
- `` execSync("git checkout PLACEHOLDER".replace("PLACEHOLDER", () => branch)) `` — a `.replace()` / `.replaceAll()` replacer callback's return value is also inspected.

**Not flagged:**
- Fully static command strings (`"git status"`, `` `git status` ``, and fully static `+` concatenations), including when a string-normalizing method is chained onto them.
- `spawn(cmd, [args])` / `spawnSync(cmd, [args])` without `shell: true`.
- `execFile` / `execFileSync` without `shell: true`.

**Out of scope:** github-script's injected `exec.exec(...)` / `exec.getExecOutput(...)`. Those are covered by `no-exec-interpolated-command`, which targets `@actions/exec` argument-splitting correctness rather than shell injection.

**Safer alternatives:**
- Use a static executable and pass arguments as an array (`execFileSync("git", ["checkout", branch])`).
- Avoid `shell: true` unless strictly required.


### `require-execsync-try-catch`

Require `execSync` calls sourced from `child_process` to be wrapped in `try/catch`.

Why: `execSync` throws an `Error` containing child-process result fields (for example `status`, `signal`, `stdout`, `stderr`) when the child process exits with a non-zero status code or is killed by a signal. An unhandled throw crashes the action without surfacing a useful diagnostic.

**Detected forms:**
- `const { execSync } = require("child_process"); execSync(...)` — destructured.
- `const cp = require("child_process"); cp.execSync(...)` — namespace access.
- `const run = cp.execSync; run(...)` — aliased via member expression.
- `import { execSync } from "child_process"; execSync(...)` — ESM named import.
- Both `"child_process"` and `"node:child_process"` specifiers are recognized.

**Not flagged:**
- `execSync` from any module other than `child_process` / `node:child_process`.
- Calls already inside an enclosing `try { ... } catch { ... }` block.

### `require-execfilesync-try-catch`

Require `execFileSync` calls sourced from `child_process` to be wrapped in `try/catch`.

Why: `execFileSync` has identical throw-on-failure semantics to `execSync` — it throws an `Error` containing child-process result fields (for example `status`, `signal`, `stdout`, `stderr`) when the child process exits with a non-zero status code or is killed by a signal. An unhandled throw crashes the action without surfacing a useful diagnostic.

**Detected forms:**
- `const { execFileSync } = require("child_process"); execFileSync(...)` — destructured.
- `const cp = require("child_process"); cp.execFileSync(...)` — namespace access.
- `const run = cp.execFileSync; run(...)` — aliased via member expression.
- `import { execFileSync } from "child_process"; execFileSync(...)` — ESM named import.
- Both `"child_process"` and `"node:child_process"` specifiers are recognized.

**Not flagged:**
- `execFileSync` from any module other than `child_process` / `node:child_process`.
- Calls already inside an enclosing `try { ... } catch { ... }` block.

**Out of scope:** `execFile` (the async, callback-based sibling) is intentionally excluded. The async form accepts a callback and does not throw synchronously; errors are delivered through the callback or the returned `ChildProcess` event emitter, so a synchronous try/catch provides no protection.

### `require-spawn-error-listener`

Require child processes created with async `spawn()` to register an `'error'` event listener.

Why: when `spawn()` cannot launch the executable (for example `ENOENT` or `EACCES`), Node emits an `'error'` event on the returned `ChildProcess` instead of throwing synchronously. Without an attached listener, that event is unhandled and crashes the action.

**Detected forms (when bound to `child_process` / `node:child_process`):**
- `const { spawn } = require("child_process"); const child = spawn(...)`
- `const cp = require("child_process"); const child = cp.spawn(...)`
- `import { spawn } from "child_process"; const child = spawn(...)`

The rule then looks for `child.on("error", ...)` or `child.once("error", ...)` on that same variable anywhere it is referenced, including nested callbacks in the same file.

**Out of scope:**
- Assignment-expression forms such as `child = spawn(...)`
- Inline chains such as `spawn(...).on("error", ...)`
- Passing the child process to a helper function that registers the listener later
- `spawn` identifiers that are not bound to Node's `child_process` module

### `prefer-get-error-message-over-string`

Prefer `getErrorMessage(err)` over `String(err)` when interpolating a caught error into a template literal, when `getErrorMessage` is already resolvable in scope.

`String(err)` on an `Error` produces the redundant `"Error: message"` prefix and does not sanitize GitHub's HTML error-page responses, while `getErrorMessage(err)` handles both correctly. Several `actions/setup/js` files already import `getErrorMessage` elsewhere yet still call `String(err)` at other call sites in the same file — this rule catches that inconsistency.

**Detected forms:**
- `` `Failed: ${String(err)}` `` — `String(...)` wrapping a caught-error identifier inside a template literal expression, when `getErrorMessage` is resolvable in the enclosing scope (import, function declaration, or earlier declaration).

**Not flagged:**
- `String(err)` outside of a template literal.
- `String(value)` where `value` is not a caught error (not bound by a `catch` clause or the first parameter of an inline `.catch()`/`.then()` rejection handler).
- `String(err)` when `getErrorMessage` is not resolvable in scope.
- Tagged template literals — values are passed to the tag function as-is, not string-coerced.

The rule provides an autofix suggestion that replaces `String(err)` with `getErrorMessage(err)`.

### `require-rmsync-try-catch`

Require `fs.rmSync` calls in `actions/setup/js` scripts to be wrapped in `try/catch`.

`rmSync` throws synchronously on permission errors, invalid paths, or unexpected filesystem state; an unhandled throw crashes the action without surfacing a useful diagnostic.

**Not flagged:** Calls already inside an enclosing `try { ... } catch { ... }` block.

The rule recognizes aliases of the Node.js `fs` module and `rmSync`, and treats an unbound `fs` identifier as the module. A locally bound `fs`, such as a function parameter, is not treated as the module unless its binding resolves to `fs`. An outer `try` does not guard a deferred callback; put the `try/catch` inside the callback instead.

### `no-core-error-then-process-exit`

Disallow `core.error()` immediately followed by `process.exit(nonzero)`.

Prefer `core.setFailed(msg)` to signal action failure; it marks the action failed and allows post-action cleanup hooks to run. In standalone `node` scripts, `process.exit(nonzero)` does fail the step, but `core.setFailed` is more portable.

The rule provides an autofix suggestion that replaces `core.error(msg); process.exit(...);` with `core.setFailed(msg); return;`.

### `no-core-error-then-process-exitcode`

Disallow `core.error()` immediately followed by `process.exitCode = nonzero`.

Prefer `core.setFailed(msg)` to signal action failure; it marks the action failed and allows post-action cleanup hooks to run. Unlike `process.exit(1)`, `process.exitCode = 1` does not halt execution immediately.

The rule provides an autofix suggestion that replaces `core.error(msg); process.exitCode = nonzero;` with `core.setFailed(msg);` (at module top level) or `core.setFailed(msg); return;` (inside `main()`).

### `no-exec-interpolated-command`

Disallow passing an interpolated template literal or dynamic string concatenation as the command argument to `@actions/exec`'s `exec.exec(...)` / `exec.getExecOutput(...)` calls.

`@actions/exec` splits the command string by spaces, so values containing spaces silently break argument boundaries. Use a static command string and pass all arguments in the `args` array instead, for example `exec.exec("git", ["checkout", branchName])`.

**Detected forms:**
- `` exec.exec(`git checkout ${branchName}`) `` — interpolated template literal.
- `exec.exec("git " + branchName)` — dynamic string concatenation.
- `` exec.exec(`git checkout ${branchName}`.trim()) `` — chained string-normalizing methods (`trim`, `trimStart`, `trimEnd`, `toLowerCase`, `toUpperCase`, `toLocaleLowerCase`, `toLocaleUpperCase`, `replace`, `replaceAll`, `normalize`) are unwrapped before the check.
- `` exec.exec("git checkout PLACEHOLDER".replace("PLACEHOLDER", () => branchName)) `` — a `.replace()` / `.replaceAll()` replacer callback's return value is also inspected.

**Not flagged:**
- Static command strings, including string concatenation of only static expressions and chained string-normalizing methods on them.
- Arguments passed correctly via the `args` array.

Write-once local initializers and top-level `const` initializers are inspected, including aliases and precisely resolvable destructuring. Top-level `let`/`var`, reassigned bindings, and enclosing-function locals are not resolved.

### `no-setfailed-then-exit-zero`

Disallow resetting the exit code to success (`process.exit(0)` or `process.exitCode = 0`) after `core.setFailed()`.

Doing so silently resets the exit code to success, hiding the failure that `core.setFailed()` already recorded.

**Detected forms:**
- `core.setFailed(msg); process.exit(0);`
- `core.setFailed(msg); process.exitCode = 0;`

The rule provides an autofix suggestion: replace `process.exit(0)` with `return;`, or remove the `process.exitCode = 0;` assignment.

### `no-err-stack-then-string-fallback`

Disallow the `err.stack || String(err)` (and equivalent) fallback pattern for formatting caught errors.

Prefer `getErrorMessage(err)` from `error_helpers.cjs`. The `err.stack` ternary/logical-OR pattern surfaces noisy stack frames; `getErrorMessage()` returns a clean, consistent message.

**Detected forms:**
- `err && err.stack ? err.stack : String(err)`
- `err instanceof Error ? err.stack : String(err)`
- `err.stack || String(err)`

The rule provides an autofix suggestion that replaces the pattern with `getErrorMessage(err)` (ensure `getErrorMessage` is imported from `error_helpers.cjs` before applying).

### `no-string-fallback-for-non-string-message`

Disallow `typeof <x>.message === "string" ? <x>.message : String(<container>)` when the fallback stringifies a different container object instead of the `.message` value itself.

Why: when `.message` exists but is non-string (for example an object), stringifying the container often yields `"[object Object]"` and loses the intended message value.

**Flagged form:**
```js
return typeof err.message === "string" ? err.message : String(err);
```

**Safe alternative:**
```js
return typeof err.message === "string" ? err.message : String(err.message);
```

### `no-caught-error-interpolation`

Disallow directly interpolating a caught error variable in a template literal (for example `` `Failed: ${err}` ``).

Directly interpolating a caught error is unsafe — for `Error` objects it produces `"Error: message"` (a redundant prefix); for non-`Error` throws it produces `"[object Object]"`. Use `${getErrorMessage(err)}` if it is available, or `${String(err)}` as an import-free alternative.

**Not flagged:**
- Error variables passed through `getErrorMessage(...)` or `String(...)` before interpolation.
- Identifiers that are not caught-error bindings (not bound by a `catch` clause, an inline `.catch()`/`.then()` rejection handler, or an inline `'error'` event listener).

The rule provides autofix suggestions to wrap the interpolated expression in `getErrorMessage(err)` (when resolvable in scope) or `String(err)` (import-free fallback).

### `no-core-error-then-setfailed`

Disallow a redundant `core.error()` call immediately before `core.setFailed()` with the same message.

`core.error()` immediately before `core.setFailed()` with the same message is redundant: `core.setFailed()` already logs an error annotation and marks the action failed.

The rule provides an autofix suggestion that removes the redundant `core.error()` call.

### `require-escaped-regexp-interpolation`

Require interpolated values inside a `new RegExp()` template literal to be passed through a regex-escaping helper (or already marked as escaped) before use.

Interpolating an unescaped, user- or runtime-controlled value directly into a `new RegExp(...)` template literal allows regex metacharacters (`. * + ? ^ $ { } ( ) | [ ] \`) in that value to change the meaning of the pattern, which can cause unintended matches or a ReDoS-prone expression.

**Detected forms:**
- `` new RegExp(`^${value}$`) `` — interpolated identifier not passed through an escaping helper and not obviously pre-escaped.

**Not flagged:**
- `` new RegExp(`^${escapeRegExp(value)}$`) `` — interpolated value passed through a call whose name matches an escaping-helper pattern (contains both "escape" and "reg", e.g. `escapeRegExp`, `utils.escapeRegex`).
- `` new RegExp(`^${escapedValue}$`) `` — interpolated identifier whose name starts with `escaped` (e.g. `escapedValue`, `ESCAPED_NAME`).
- Static (non-interpolated) template literals.

### `no-json-stringify-equality`

Disallow comparing two `JSON.stringify()` results with an equality operator (`===`, `!==`, `==`, `!=`). `JSON.stringify()` output depends on object key insertion order, so two deeply-equal objects built with keys inserted in a different order serialize to different strings and are reported as unequal.

**Flagged form:**
```js
return JSON.stringify(normalizedLeft) === JSON.stringify(normalizedRight);
```

**Safe alternative:**
```js
return deepEqual(normalizedLeft, normalizedRight);
```

**Not flagged:**
- `JSON.stringify(value) === "{}"` — only one operand is a `JSON.stringify()` call, so no key-order ambiguity exists.
- Non-equality operators such as `<`, `>` or `+`.
- A locally shadowed `JSON` binding.

### `no-json-stringify-set-or-map`

Disallow `JSON.stringify()` directly on `Set` and `Map` instances. Their entries are not own enumerable properties, so serialization silently produces `{}`.

**Flagged form:**
```js
const serverNames = new Set(["api", "web"]);
JSON.stringify(serverNames);
```

**Safe alternatives:**
```js
JSON.stringify([...serverNames]);
JSON.stringify(Object.fromEntries(cache));
```

### `require-nan-check-after-split-index-parse`

Require NaN validation after assigning a numeric value parsed from a split element to a local identifier. A malformed delimited string can otherwise silently pass `NaN` to downstream API calls. The rule recognizes indexed access, `pop()`, `at()`, and destructured elements, including `const`-bound split arrays, with `parseInt`, `parseFloat`, `Number`, or unary `+`.

Checks must follow the declaration or assignment and protect the path to each use. Direct property assignments, object properties, and parses in arguments or returns are not tracked; assign the result to a local identifier before validating it. The rule recognizes NaN, finite and integer checks, as well as suitable truthiness and comparison guards. Truthiness checks also reject `0`, while `??` does not replace `NaN`. A range rejection such as `n < 0 || n > max` alone does not reject `NaN`.

The analysis is conservative: consuming an assignment expression immediately or writing to the identifier again is reported, even if a later check or reassignment is guarded. Use separate identifiers for separately validated values.

**Flagged form:**
```js
const discussionNumber = parseInt(endpoint.split(":")[1], 10);
getDiscussionNodeId(owner, repo, discussionNumber);
```

**Safe alternative:**
```js
const discussionNumber = parseInt(endpoint.split(":")[1], 10);
if (Number.isNaN(discussionNumber)) throw new Error("invalid discussion number");
getDiscussionNodeId(owner, repo, discussionNumber);
```

### `require-error-code-in-thrown-error`

Require errors thrown in files that import `error_codes.cjs` to include an imported standardized `ERR_*` code. This keeps error-code coverage consistent for log and dashboard filtering.

**Flagged form:**
```js
const { ERR_API } = require("./error_codes.cjs");
throw new Error("failed to fetch");
```

**Safe alternative:**
```js
const { ERR_API } = require("./error_codes.cjs");
throw new Error(`${ERR_API}: failed to fetch`);
```

### `require-error-code-for-github-api-throw`

In files that already import `./error_codes.cjs`, require `throw new Error(...)` messages to include a standardized code when an earlier call in the same function uses `githubClient.rest.*`, `.paginate(...)`, or `.graphql(...)`.

**Flagged form:**
```js
const { ERR_API } = require("./error_codes.cjs");
await githubClient.rest.pulls.get({ owner, repo, pull_number });
throw new Error("failed to fetch pull request");
```

**Safe alternative:**
```js
const { ERR_API } = require("./error_codes.cjs");
await githubClient.rest.pulls.get({ owner, repo, pull_number });
throw new Error(`${ERR_API}: failed to fetch pull request`);
```

### `require-invalid-date-check-before-compare`

Require validation of `new Date(...)` and `Date.parse(...)` results before relational comparisons. Invalid dates and NaN timestamps compare as neither greater nor less than other values, silently defeating time-window checks.

**Flagged form:**
```js
const createdAt = new Date(run.created_at);
if (createdAt < cutoff) archive(run);
```

**Safe alternative:**
```js
const createdAt = new Date(run.created_at);
if (Number.isNaN(createdAt.getTime())) throw new Error("invalid created_at");
if (createdAt < cutoff) archive(run);
```

### `require-sync-exec-timeout`

Require `execSync`, `execFileSync`, and `spawnSync` calls from `child_process` to use a positive `timeout`. Without one, a hung child process can block the action until the job-level timeout kills it.

**Flagged form:**
```js
const { execSync } = require("child_process");
execSync("git status");
```

**Safe alternative:**
```js
const { execSync } = require("child_process");
execSync("git status", { timeout: 5_000 });
```

### `require-lastindex-reset-before-global-exec-loop`

Require module-scoped global or sticky regexes to reset `.lastIndex` before a `while ((match = RE.exec(text)))` loop. Stateful regexes otherwise resume from a previous invocation and can skip matches.

**Flagged form:**
```js
const RE = /foo/g;
while ((match = RE.exec(text)) !== null) process(match);
```

**Safe alternative:**
```js
const RE = /foo/g;
RE.lastIndex = 0;
while ((match = RE.exec(text)) !== null) process(match);
```

### `require-page-counter-increment-in-while-true-loop`

Require a `let` or `var` counter immediately preceding an unconditional loop to be incremented or reassigned when used by the loop. Recognized initializers are numeric literals, unary `+` or `-` applied to numeric literals, and direct calls named `Number` or `parseInt`. Other initializers, including identifiers, other calls, and member calls such as `Number.parseInt`, are not inferred. `const` declarations are not checked.

The rule checks block-bodied `while` loops with a truthy boolean, numeric, or string literal condition, and `for (;;)` loops. A `break` must exit the loop (including a labeled break to an enclosing label); breaks targeting nested loops or switches do not qualify. The break is a heuristic and need not be a pagination exit. Consecutive variable declarations may separate the counter from the loop, and labels may wrap it. An advance must occur on every reachable path to the next iteration, including paths through `continue`. Loops with no recognized advance are reported even if no path reaches another iteration. The check uses ESLint's control-flow graph and may conservatively report an advance in `finally` after a `continue` in `try`, or an advance in a class static initializer.

The diagnostic points to the first counter reference in the loop and includes the declaration line. When no advance or loop-targeting `continue` exists and the final statement can fall through, an optional suggestion adds an increment at the end.

**Flagged form:**
```js
let page = 1;
while (true) {
  const { data } = await github.rest.issues.listComments({ page });
  if (data.length === 0) break;
}
```

**Safe alternative:**
```js
let page = 1;
while (true) {
  const { data } = await github.rest.issues.listComments({ page });
  if (data.length === 0) break;
  page++;
}
```

Destructuring reassignments such as `({ nextPage: page } = res)` or `[page] = [page + 1]` also count as reassigning the counter. Statically known destructured values use the same reset, self-assignment, and subtraction checks as plain assignments. Compound arithmetic and bitwise assignments follow their equivalent binary assignments; known literal no-op or reset operands are not counted. Logical `&&=` assignments with a non-literal right-hand side are recognized, but `||=` and `??=` are not because a numeric counter initializer is already non-nullish and may be truthy. These are syntactic heuristics, not proof that the value changes. `for…in` / `for…of` heads do not count as advancement because the collection may be empty or contain non-advancing values.

### `require-http-response-error-listener`

Require the response object passed to `http.request()` / `http.get()` / `https.request()` / `https.get()` callbacks to register an `'error'` event listener.

Why: Node emits `'error'` on the `IncomingMessage` (the response) — not on the request — for socket-level failures that occur while the body is streamed, such as reset connections, decompression failures, or aborted sockets. A `req.on("error", ...)` listener does not catch those, so the unhandled response `'error'` event becomes an uncaught exception that crashes the action.

**Flagged form:**
```js
const http = require("http");
const req = http.request(options, res => {
  let data = "";
  res.on("data", chunk => {
    data += chunk;
  });
  res.on("end", () => resolve(data));
});
req.on("error", reject);
```

**Safe alternative:**
```js
const http = require("http");
const req = http.request(options, res => {
  let data = "";
  res.on("data", chunk => {
    data += chunk;
  });
  res.on("end", () => resolve(data));
  res.on("error", reject);
});
req.on("error", reject);
```

**Out of scope:**
- `http`/`https` identifiers that are not statically bound through `require("http")` / `require("https")` / `require("node:http")` / `require("node:https")`, including bindings created by a locally shadowed `require` or reassigned after initialization
- Request calls without a response callback, or callbacks whose response parameter is destructured
- `fetch`-based HTTP calls (covered by `require-fetch-try-catch` and `require-fetch-timeout`) and non-standard HTTP client libraries

### `require-getexecoutput-exitcode-check`

Require the `exitCode` returned by `@actions/exec`'s `getExecOutput()` or the exit code returned by `exec()` to be read (destructured, accessed, or captured) whenever the call passes `{ ignoreReturnCode: true }`.

Why: `getExecOutput()` and `exec()` throw automatically on a non-zero exit code by default. Passing `ignoreReturnCode: true` suppresses that behavior, making the caller solely responsible for detecting failure. Discarding `exitCode` or the returned exit code (e.g. only destructuring `{ stdout }` from `getExecOutput()`, or a bare `await exec.exec(...)` statement whose returned exit code is never captured) silently swallows command failures — the action proceeds with empty or stale output as if the command had succeeded.

**Flagged form:**
```js
const { stdout } = await exec.getExecOutput("git", ["diff", "--name-only"], { ignoreReturnCode: true });
return stdout.split("\n");

await exec.exec("git", ["diff", "--exit-code", "."], { ignoreReturnCode: true });
```

**Safe alternative:**
```js
const { stdout, exitCode } = await exec.getExecOutput("git", ["diff", "--name-only"], { ignoreReturnCode: true });
if (exitCode !== 0) {
  throw new Error(`git diff failed with exit code ${exitCode}`);
}
return stdout.split("\n");

const exitCode = await exec.exec("git", ["diff", "--exit-code", "."], { ignoreReturnCode: true });
if (exitCode !== 0) {
  throw new Error(`git diff failed with exit code ${exitCode}`);
}
```

**Out of scope:**
- Calls without `ignoreReturnCode: true` in a statically-inspectable options object (the default throw-on-failure behavior already surfaces failures)
- Options whose `ignoreReturnCode` value can't be statically resolved: a non-object-literal identifier (`options`), an options literal built only from spreads (`{ ...opts }`), or one where a spread follows the flag (`{ ignoreReturnCode: true, ...opts }`). An explicit `ignoreReturnCode: true` written after a spread (`{ ...opts, ignoreReturnCode: true }`) is resolvable and still checked
- Results forwarded to a helper function that checks `exitCode` internally, or destructured into an array pattern

### `prefer-actions-exec-over-child-process`

Prefer `@actions/exec`'s `exec()` / `getExecOutput()` over `child_process`'s `exec()`, `execSync()`, `execFile()`, and `execFileSync()` to spawn processes.

Why: modules loaded by `actions/github-script` steps already provide the `@actions/exec` toolkit (bound to `exec` and passed through by `setupGlobals`) without needing an extra dependency. `child_process.exec()` / `execSync()` / `execFile()` / `execFileSync()` all run a command to completion and return or capture its output — exactly what `@actions/exec`'s `exec()` and `getExecOutput()` already do, with consistent GitHub Actions logging, cross-platform argument handling, and (for `getExecOutput()`) throw-on-non-zero-exit behavior built in.

**Flagged form:**
```js
const { execFileSync } = require("child_process");
const branch = execFileSync("git", ["rev-parse", "--abbrev-ref", "HEAD"], { encoding: "utf8" }).trim();
```

**Safe alternative:**
```js
const { stdout } = await exec.getExecOutput("git", ["rev-parse", "--abbrev-ref", "HEAD"]);
const branch = stdout.trim();
```

`promisify()`-wrapped bindings are resolved too, so `const execAsync = promisify(exec); await execAsync("git status");` is flagged as well. Since a promisified `exec()` / `execFile()` resolves to the captured output rather than a `ChildProcess` handle, the handle-retention exemption below does not apply to those calls.

**Scope:** only files carrying the `/// <reference types="@actions/github-script" />` triple-slash reference are checked. That marker is how `actions/setup/js` identifies modules loaded by `actions/github-script` steps, which are the only ones guaranteed to have the `exec` global. The directory also contains standalone Node entry points (for example the mcp-scripts MCP server) and the modules they load; those processes never get `setupGlobals()`-injected toolkit globals — `shim.cjs` only backfills `core` and `context`, not `exec` — so they carry no marker and the rule stays silent there.

**Out of scope:**
- `child_process.spawn()` and `child_process.spawnSync()` — used for long-running, detached, or interactively-streamed processes (background servers, sidecars, and similar) for which `@actions/exec` has no equivalent, since `exec()` / `getExecOutput()` always wait for the command to finish before resolving
- `exec()` / `execFile()` calls that retain the returned `ChildProcess` handle (used as a value: assigned, returned, member-accessed, passed to another call, ...) — those callers can write to `child.stdin`, stream `child.stdout`, or manage the process lifecycle, which `@actions/exec` cannot express; only calls whose result is discarded (pure callback style) are flagged
- Calls to `exec`/`execSync`/`execFile`/`execFileSync` from any module other than `child_process` (or `node:child_process`)

### `no-async-foreach-callback`

Disallow `async` callbacks passed to `Array.prototype.forEach()`. `forEach()` ignores each callback's returned promise, so the work is not sequenced and rejections can go unhandled.

Calls using `.forEach(...)`, `["forEach"](...)`, or a no-substitution template literal (`` [`forEach`](...) ``) are checked, including escaped spellings whose cooked value is `forEach`. Named callbacks are resolved when bound to a single, unreassigned function declaration or a `const` initialized with a function expression or arrow function. Parameters, imports, mutable bindings, and dynamically computed property names are not resolved.

Callback references are resolved across any number of enclosing function scopes, respecting shadowing. Unlike the command initializer resolution used by the exec, child-process, and GitHub request rules, enclosing-function locals are included here because these unreassigned callback bindings retain their async function identity.

**Flagged form:**
```js
items.forEach(async item => {
  await processItem(item);
});
```

**Safe alternatives:**
```js
for (const item of items) {
  await processItem(item);
}

await Promise.all(items.map(async item => processItem(item)));
```

### `no-single-char-string-replace`

Disallow `String.prototype.replace()` with a single-character string pattern, which only replaces the first occurrence. Use `replaceAll()` or a global regular expression when every occurrence should be replaced.

**Flagged form:**
```js
const normalized = value.replace("_", "-");
```

**Safe alternative:**
```js
const normalized = value.replaceAll("_", "-");
```

**Intentional first-match uses:** Add an `eslint-disable-next-line` comment with a reason when the input is guaranteed to contain the character at most once:
```js
// eslint-disable-next-line gh-aw-custom/no-single-char-string-replace -- This value contains at most one delimiter.
const normalized = value.replace("|", "-");
```

**Allow-list:** `toISOString().replace("T", ...)` is exempt because ISO timestamps contain one date/time separator. This also applies to an unchanged `const` initialized directly from `toISOString()`. Replacing `"T"` with `" "` or `""` is also exempt for identifiers or properties ending in `timestamp`, `time`, `date`, `at`, or `iso` (case-insensitive), including `.slice()` and safe `.replace()` chains rooted in such names. An intermediate `.replace()` must use a string or regex literal pattern and a literal replacement containing neither `T` nor `$`. This is a naming heuristic, not proof that the value is an ISO timestamp. The pattern may also be a local, unchanged `const` initialized to `"T"`.

**Limitations:** With TypeScript parser type information, receivers that are provably non-string are skipped. The bundled ESLint configuration does not enable type-aware parsing; this filtering applies only when a consumer configures it. Without type information, the rule considers identifiers, string literals, template literals, calls, member expressions, `new String()`, and supported wrappers and conditional or logical expressions containing them; these can still refer to non-string objects. Unknown types may also be reported. The rule cannot determine whether replacing only the first occurrence is intentional, and `replaceAll()` suggestions can change behavior or fail for non-string receivers. Review each suggestion and suppress intentional or false-positive cases with a reason.

### `no-dynamic-string-replacement`

Disallow dynamic replacement values passed to `String.prototype.replace()` or `replaceAll()`. Replacement strings interpret sequences such as `$&`, `$1`, and `$$`; return dynamic values from a replacer function instead.

**Flagged form:**
```js
const message = template.replace(/\{NAME\}/g, process.env.NAME || "Unnamed Workflow");
```

**Safe alternative:**
```js
const message = template.replace(/\{NAME\}/g, () => process.env.NAME || "Unnamed Workflow");
```

### `no-unguarded-async-timer-callback`

Disallow async callbacks passed to `setTimeout()`, `setInterval()`, or `setImmediate()` unless the entire callback body is wrapped in `try/catch`. These timer functions discard the callback's returned promise, so uncaught errors become unhandled rejections.

### `require-finite-check-before-date-toisostring`

Require validation of dynamic values passed to `new Date(...)` before calling `toISOString()` or `toJSON()`, since invalid dates throw a `RangeError`. Validate the input with `Number.isFinite()` / `Number.isNaN()` or wrap the serialization in `try/catch`.

### `require-per-page-on-github-list-call`

Require an explicit `per_page` value on Octokit REST `list*` calls whose endpoints support pagination, `repos.compareCommits`, `repos.compareCommitsWithBasehead`, and `search.{issuesAndPullRequests,code,commits,repos,users,topics,labels}`. `repos.listLanguages` is excluded because it returns all languages and does not accept `per_page`. Statically invalid values such as `per_page: undefined`, `per_page: void 0`, `per_page: null`, and `per_page: 0` are also reported; dynamic values are allowed. Search calls intentionally using `per_page: 1` for counts are valid. Search results are capped at 1,000 even when paginating.

The rule checks object literals, TypeScript-wrapped expressions, and local `const` object arguments that are not mutated or otherwise exposed. It also checks spreads of local object literals and `context.repo`. It does not report a call if an unresolved spread might supply `per_page`, or if a local argument may have been mutated. Set the rule option `{ checkPaginate: true }` to also check `github.paginate(listMethod, options)`. This check is off by default: pagination retrieves all pages, but the default page size of 30 can require more requests.

**Flagged form:**
```js
const comments = await github.rest.issues.listComments({ owner, repo, issue_number: 1 });
```

**Safe alternatives:**
```js
const page = await github.rest.issues.listComments({ owner, repo, issue_number: 1, per_page: 100 });
const allComments = await github.paginate(github.rest.issues.listComments, { owner, repo, issue_number: 1, per_page: 100 });
```

### `require-null-check-with-typeof-object`

Require a null check for the same value when `typeof value === "object"` or `typeof value == "object"` is used. `typeof null` is `"object"`, so a `null` value passes these checks and later property access (for example `value.counts` or `Object.values(value)`) throws a `TypeError`. Inequality comparisons (`!==` and `!=`) exclude `null` and are not flagged. In `actions/setup/js` this shows up when parsing state files and API payloads where `null` is a valid JSON value.

**Flagged forms:**
```js
const ok = !!parsed && typeof parsed.counts === "object"; // parsed.counts may be null
const states = typeof result === "object" ? Object.values(result.claims || {}) : [];
```

**Safe alternatives:**
```js
const ok = !!parsed && parsed.counts !== null && typeof parsed.counts === "object";
const states = result && typeof result === "object" ? Object.values(result.claims || {}) : [];
```

**Not flagged:**
- A null/truthiness guard for the same value makes the conjunction fail for `null`, or a top-level early-exit `if` in the same function exits for `null`/falsy values before the check without an intervening write to the root, a computed key, or a member along the guarded path.
- For identifiers without intervening writes, enclosing `if`/ternary branches and earlier exits in enclosing blocks, loops, or the program also guard the check. Guards can extend into nested function expressions when the binding is not reassigned.
- A loose comparison against `undefined` (`value != undefined`) excludes `null`; strict comparisons (`!== undefined` or `=== undefined`) do not.
- Other `typeof` comparisons such as `"string"` or `"function"`.
- Unsupported `typeof` operands, including call expressions (`typeof fn() === "object"`) and computed access with expression keys (`value[getKey()]`). Member chains with identifier or literal keys are supported; computed subjects and their guards are matched by source text (for example `value[key] != null && typeof value[key] === "object"`).
- Intervening writes are tracked syntactically; mutations through aliases, arbitrary calls, and deferred generator execution are not analyzed.
