# Setup Action

This action copies workflow script files to the agent environment.

## Description

This action runs in all workflow jobs to provide scripts that can be used instead of being inlined in the workflow. This includes scripts for activation jobs, agent jobs, and safe-output jobs.

The action copies runtime `.cjs` JavaScript files (excluding tests) from the `js/` directory and `.sh` shell scripts from the `sh/` directory.

### Sandboxed threat detector

`detect_threats.cjs` is the sandbox-side producer for `conclude_threat_detection.cjs`.
Compiled workflows run this bundled detector in the sandbox by default. The
host passes a trusted launch descriptor separately from the agent's staged
artifacts, then reads the staged verdict with `conclude_threat_detection.cjs`.
For an imported engine, the sandbox writes only a candidate report. After a
successful run, `publish_threat_detection.cjs` rechecks it against the original
inputs and writes the verdict for conclusion.
`features.gh-aw-detection` is deprecated and ignored: omitted, `true`, and `false` all select bundled detection after recompilation. The compiler warns when the flag is declared; remove it, as a future compiler may reject it. Existing locks pinned to older actions keep their compiled behavior. Use `safe-outputs.threat-detection: false` or `enabled: false` to disable detection; the runtime skip guard is unchanged.

Example sandbox invocation:

```sh
node detect_threats.cjs --launch-config launch.json \
  --output detection_result.json artifacts/
```

For a gh-aw harness, the descriptor supplies `command` and an `args` prefix
(for example, `node` and `["/opt/gh-aw/copilot_harness.cjs", "copilot"]`).
`convention` (`copilot`, `claude`, or `codex`) selects the argument and prompt
transport independently of the executable name. Optional `model`, `provider`,
`env`, and `cwd` are host-resolved values. Set `mode` to `direct` for a bare
CLI that reads its prompt on stdin instead of a harness that takes `--prompt-file`.
Never load this descriptor from model-authored artifacts.

The detector converts supported Git bundles to diff text offline, in a
disposable object store. Incremental bundles need their prerequisite objects
in the local `$GITHUB_WORKSPACE` checkout; the detector never fetches them.
An unreadable or over-limit bundle is an inspection warning, not evidence of
a clean patch or a threat.

The detector uses the main agent's Node.js process runner for process-group
termination and bounded output draining; Python is not required. Detached
descendants that leave the process group are cleaned up by the enclosing sandbox.
Report validation runs independently of process cleanup. Engine output is hidden
by default; compiled workflows enable a live transcript with `[engine]` prefixes.
Codex runs with the private output directory as its writable workspace, not
the repository; the general temporary directories are not granted for writing.

Only `detection_result.json` is publishable. The adjacent
`detection_result_full.json` contains private reasons and must stay local.
Both destinations are invalidated at the start of each assessment, so a
failed rerun cannot publish an earlier verdict.
The detector checks each attempt's private sink against the original artifact
eligibility, even when the reporting command accepted it. Exit codes are 0
(clean), 1 (finding), and 2 (no usable verdict); stderr ends with a
`THREAT_DETECTION_STATUS:` line for the host conclusion.

JavaScript reads compiled lock metadata and manifests through the bounded JSON
header helper, without parsing the workflow body. The runtime lives entirely in
this action and consumes compiler-produced JSON metadata. Setup does not compile
or install Go code, provision a native metadata helper, or install a parser
package.

The lock manifest stores a compact top-level `agent_metadata` map, keyed by
unique normalized frontmatter SHA-256 prefixes. Prefixes start at 20 hexadecimal
characters and extend as needed to avoid collisions; lookup supports full
digests and abbreviated keys. Agent values contain only `name`, `model`, and
`tools`. There is no `markdown_metadata` wrapper or per-entry `sha256`, `kind`,
or `value` envelope, and no JSON-encoded strings. Information already present in
`gh-aw-metadata` or the rest of `gh-aw-manifest` is omitted and reused through
`metadata_refs`, mapping destination JSON pointers to existing header pointers.
Compiler rejections are stored separately in `metadata_errors`.
Empty per-source projections are omitted; `agent_metadata: {}` marks a compiled
manifest with no agent records. No per-source `{}`, `null`, or
`{"empty":true}` entries are stored. Missing source metadata is treated as an
empty object, without parsing the uncompiled source or adopting any of its
declared fields.
Reference-only and rejected sources need no value entry: their reference/error
maps carry the source key. There is no `metadata_empty` field or opaque hash
encoding.
The runtime resolves these references from the same immutable lock before
installing records; missing, recursive, overlapping, or conflicting references
are rejected. The existing header fields remain the source of truth.
Matching values are referenced regardless of JSON type, including booleans,
numbers, and empty containers. For Pi, the compiler stores only nonblank string
descriptions from inline skill headers under separate source digests. The
runtime discards the author header and writes metadata using the skill marker
name and the compiled description, or a generated description if none is
available. Copilot, Codex, and Claude discard the author header and use the
marker name with a generated description. Claude stages these files at
`.claude/skills/<name>/SKILL.md` so the bare-mode workflow plugin can load them.
Repository skill files are installed unchanged. The `skills` safe-update
inventory contains only directory-derived names, sources, scopes, and content
digests.
Authored agent descriptions are not stored in these maps. Pi advertises agent
names only; Codex and Claude use the agent name for required native descriptions.

The compiler interprets authored frontmatter;
the runtime matches the normalized source SHA-256 digest to the catalog and
reads JSON. JSON frontmatter also requires catalog provenance; valid JSON alone
is not trusted. Run `gh aw compile` after changing repository or imported
agent frontmatter to regenerate these maps. Missing or stale source
records yield no declared configuration; explicit compiler rejections still
fail rather than falling back to runtime parsing.

Engine copies use canonical JSON authorized by compiler artifact values.
Trusted scalar, name, and model edits retain exact derived digests in the
existing `aw_info.json` metadata cache for downstream processes. Arbitrary
generated JSON without provenance contributes no metadata. Author source files
are not rewritten. Model inventory workflows inspect workflow source files on demand through
agentic-workflows MCP tooling; model configuration is not copied into lock
manifests.

Header delimiters accept BOM prefixes and surrounding whitespace, stop at the
first closing fence, and reject unterminated headers.

All files are copied to the destination directory (default: `${{ runner.temp }}/gh-aw/actions`). These files are generated by running `make actions-build` and are committed to the repository.

## Engine harnesses

Claude, Codex, and Copilot share the retry state machine in
`js/harness_retry_runner.cjs`: attempt telemetry, backoff, cancellation, runtime
guard exit normalization, and Retry-After limits. Shared operational helpers
handle safe-output observation and fresh AWF invocation-budget evidence.
Engine adapters retain native error classification, authentication rules,
and session resume/restart decisions.

Post-result watchdogs and late-exit success checks observe only terminal
safe-output written during the current attempt. Previously staged output
remains available to whole-run budget enforcement, but cannot arm a new
attempt's watchdog or turn an unrelated failure into late-exit success.

## Usage

```yaml
- name: Setup Scripts
  uses: ./actions/setup
  with:
    # Destination directory for script files
    # Default: ${{ runner.temp }}/gh-aw/actions
    destination: ${{ runner.temp }}/gh-aw/actions
```

## Inputs

### `destination`

**Optional** Destination directory for script files.

Default: `${{ runner.temp }}/gh-aw/actions`

## Outputs

### `files-copied`

The number of runtime JavaScript, JSON, and shell files copied to the destination directory.

## Example

```yaml
steps:
  - uses: actions/checkout@v7
    with:
      sparse-checkout: |
        actions
  
  - name: Setup Scripts
    uses: ./actions/setup
    with:
      destination: ${{ runner.temp }}/gh-aw/actions
```

## Files Included

This action copies files from `actions/setup/`, including:

### JavaScript Files
- Activation job scripts (check_stop_time, check_skip_if_match, check_command_position, etc.)
- Agent job scripts (compute_text, create_issue, create_pull_request, etc.)
- Safe output scripts (safe_outputs_*, safe_inputs_*, messages, etc.)
- Prompt rendering scripts (`create_prompt.cjs`, `interpolate_prompt.cjs`, etc.)
  retain an opaque author-owned view in `aw-prompts/prompt-literal-values.json`.
  Placeholder substitution and validation use this provenance across activation
  and deferred agent-job passes, while prompt and inline instruction files remain
  fully rendered. Only compiler-declared deferred bindings are interpreted again;
  placeholder-like text inside evaluated context stays literal. Inline metadata
  is read from compiler records before context restoration, and evaluated
  values are serialized as JSON scalar values rather than executable structure.
  Interpolation and renderer diagnostics report counts and branch outcomes, not
  prompt previews, variable names, values, or opaque tokens. Provenance debug
  logs report retained/discarded value counts and fixed rejection reasons.
  Prompt artifacts still contain rendered content and must be treated as sensitive.
- Utility scripts (sanitize_*, validate_*, generate_*, etc.)

### Shell Scripts (7 files from `sh/`)
- `create_gh_aw_tmp_dir.sh` - Creates temporary directory structure
- `start_mcp_scripts_server.sh` - Starts MCP Scripts HTTP server
- `print_prompt_summary.sh` - Prints prompt summary to logs
- `generate_git_patch.sh` - Generates git patches
- `create_cache_memory_dir.sh` - Creates cache-memory directory
- `validate_multi_secret.sh` - Validates that at least one secret from a list is configured

All files are copied from the committed `js/` and `sh/` directories which contain the source of truth for all JavaScript and shell scripts.

### Agent step summary publication

The compiler publishes the agent's step summary only after every built-in and
custom secret-masking step succeeds. Unreadable directories fail redaction rather
than silently bypassing its coverage. `append_agent_step_summary.sh` delegates to
the Node.js publisher, which reuses the shared guarded-file reader's Linux
directory-relative descriptors and no-follow opens for every path component.
Only isolated regular files up to 10 MiB are accepted; source and ancestor
symlinks cannot redirect publication. Missing or empty summaries remain a no-op;
unsafe inputs fail with a diagnostic without publishing their content. As with
other guarded asset readers, unsupported platforms fail closed.

## AWF release downloads

The AWF installer retries release downloads up to eight times with exponential
backoff and a 180-second retry budget. Each transfer has a 15-second connection
timeout. Manifests and bundles have a 60-second total timeout; platform binaries
instead abort after 60 seconds below one byte per second, allowing slow downloads
that continue making progress. The retry budget is not a hard wall-clock limit:
scheduled backoff and in-progress transfers can exceed it (immediately failing
requests can start a final attempt around 255 seconds). A missing optional bundle
(HTTP 404) falls back to the platform binary without retries; transient bundle
HTTP errors still use curl's standard retries. Failed downloads report the asset,
release, HTTP status, and curl exit code, with a separate diagnostic for local
write failures, without logging signed redirect URLs. Checksum verification remains
mandatory before installation or execution.

## OTLP credential masking

Setup registers runner masks before sending its OTLP span. Full header strings
remain masked. Individual plain header values are masked only when they contain
at least eight characters and are not entirely digits. This policy also applies
to percent-encoded values after decoding, so placeholders such as `X-No-Auth=true`
do not register a standalone `true` mask that suppresses boolean job outputs.

Bearer and Basic credentials retain the four-character minimum, including bare
tokens and decoded Basic-auth passwords. JavaScript setup covers
`OTEL_EXPORTER_OTLP_HEADERS`, `GH_AW_OTLP_ALL_HEADERS`, and headers in
`GH_AW_OTLP_ENDPOINTS`, including disabled endpoints. Artifact and step-summary
redaction keep the broader four-character collection policy for plain header
values; the runner-mask policy does not reduce that redaction.

## Development

### Decisions client

`js/decisions_client.cjs` exports
`invokeDecisions({ baseURL, apiKey?, integrationId?, model, input, questions, timeoutMs?, fetchImpl?, onUsage? })`.
It sends the whole question array in one `POST` to `<baseURL>/decisions` and
returns the response, including its named answers, model, and token usage.
The helper supports `predicate`, `choice`, and `score` questions, string or
boolean choice values, and text/image/JSON question instructions.

The caller supplies a provider API base URL (for example
`https://api.openai.com/v1`) and its credential. No proxy or sandbox is required. The default
timeout is 120 seconds. The client rejects invalid batches, mismatched answers,
HTTP failures, and redirects without retrying or logging provider bodies.
Refusals remain typed answers for the caller to handle. It requires no SDK,
Actions globals, or agentic engine.

The optional `integrationId` adds the `Copilot-Integration-Id` request header.
Copilot evals set it to `agentic-workflows`, matching the firewall's default
integration identity. OpenAI evals omit it.

The optional `onUsage(usage, model)` callback runs after receiving JSON, before
answer validation, so callers can collect costs even when the answer batch is
invalid. Evals use it to save response token usage and catalog-derived AIC and
USD costs to the accounting artifact.

Live Decisions API coverage is provided by Copilot evals rather than a separate
integration smoke test.

### Synthetic message previews

`js/testdata/messages_preview.md` contains locally rendered previews of shared
comment, issue, pull-request body, and diagnostic templates. All fixture data is
synthetic; the test does not publish anything to GitHub. Agent-only instruction
templates are explicitly excluded.

Check for rendering changes:

```bash
npm --prefix actions/setup/js run test:js -- --no-file-parallelism messages_preview.test.cjs
```

After an intentional template change, run the same command with `--update` and
review the Markdown diff before committing it. New bundled Markdown templates
are included automatically unless explicitly excluded as agent instructions.

### Structured issue reports

All JavaScript GitHub issue creators publish through `js/issue_report.cjs`.
`createReportIssue(client, parameters, report?)` renders the report AST before
calling the supplied authenticated client's issue API. Existing issue Markdown
is imported when no document is supplied. GraphQL work-queue creation uses the
same `renderIssueParameters` boundary, as do staged safe-output previews.
Build the complete document before rendering: `buildIssueBodyReport` includes
headers, Claim attribution nodes, expiration, and trusted execution provenance.
Pass the object returned by `renderIssueParameters` directly to `createReportIssue`
to reuse its rendered content for publication and retries. Changing its title or
body, or copying the object, requires validation and rendering again.
Changing a prepared request's owner, repo, or headers is rejected before any API
write; build and render a fresh complete report for the intended target instead.
Linear uses the Markdown renderer. Jira requests use the shared Go connector
runtime's literal text-to-ADF encoder, not JavaScript provider handlers.

`js/report_ast.cjs` defines the typed inline and block nodes, normalization, and
GitHub Markdown renderer. The renderer owns escaping, HTTPS link validation,
heading levels, balanced details, code fences, and whitespace. It rejects raw
HTML/Markdown nodes and redacts diagnostic secrets before choosing delimiters.

`js/failure_report.cjs` builds reports from `md/agent_failure_issue.md`.
`js/report_markdown.cjs` imports the runtime template dialect: headings,
paragraphs, emphasis, links, images, bare HTTPS URLs, code, lists, task lists,
tables, quotes, alerts, separators, and details. Link destinations retain balanced
parentheses, and image sources use the same HTTPS validation as links.
Source paragraph newlines and explicit Markdown hard breaks use typed break nodes;
newlines in scalar metadata still normalize to spaces.
Templates are parsed **before** scalar metadata is substituted. Diagnostic
fragments enter through explicit block fields, with headings below the report
sections; unsupported HTML remains literal text. New programmatic report content
should use AST nodes rather than concatenated Markdown. Empty optional blocks
are omitted and rendering is deterministic. Complete fragments are redacted before
tokenization, and URL-domain policies apply to fully normalized content.

`js/report_footer.cjs` builds the footer from the shared attribution template and
model/cost metadata. Attribution, expiration, provenance, failure-match markers,
and the detection preamble are rendered with the document, not appended afterward.
Marker names and fields are validated; marker values cannot close an HTML comment
or inject another metadata field. Ordinary double hyphens in identifiers remain
unchanged. Unknown placeholders in user-configured footer templates remain literal;
internal templates retain strict missing-field validation. Expiration remains a
checked task-list item so existing cleanup and deduplication readers continue to work.

The issue publication importer explicitly enables typed metadata comments to
preserve grouping, execution provenance, managed islands, and work-queue IDs.
Diagnostic imports do not enable them. JSON metadata is serialized without HTML
delimiters while preserving decoded values. Configured mentions use explicit
mention nodes after the existing safe-output allowlist and budget checks; other
text cannot create notifications. Body limits apply after rendering, including
escaping and attribution. A repository-wide regression guards against direct
REST issue-creation calls outside the shared publisher.

Special syntax has semantic nodes rather than interpolated strings:
`closing_reference` records the closing action, issue number, optional
`owner/repo`, and an explicit `enabled` flag. Disabled references render an
escaped `#`, including in PR fallback issues; scalar text never becomes an active
closing directive. `structured_data` accepts JSON values and renders a safely
fenced JSON block. `xml_marker` holds a validated name, scalar value, and optional
key/value fields; `json_marker` holds an actual data object, not serialized JSON.
Footer provenance uses the same XML-marker node and renderer. Structured data
preserves entity-looking strings, redacts secrets, and rejects cycles, getters,
non-finite numbers, and other values JSON would silently drop or coerce.

### JSONL runtime helpers

Use `js/jsonl_helpers.cjs` instead of splitting files or maintaining chunk buffers:

```javascript
const fs = require("node:fs");
const { readJsonlFile, streamJsonl } = require("./jsonl_helpers.cjs");

for (const record of readJsonlFile(filePath)) {
  consume(record);
}

for await (const record of streamJsonl(fs.createReadStream(filePath))) {
  await consume(record);
}
```

Both iterators are lazy, retain at most the current line and input chunk, and close
their input on early termination. Multi-megabyte lines, split UTF-8 characters,
CRLF, and a final line without a newline are supported. Blank and malformed lines
are skipped; obviously non-JSON lines bypass `JSON.parse`. All JSON values are
supported, including `null`, `false`, and `0`.

`iterateJsonl(textOrLines, options)` handles existing text or complete-line iterables.
All JSONL iterators accept `lineFilter(line, lineNumber)`, `lineTransform(line, lineNumber)`, optional `maxLineLength`
(UTF-16 code units, unlimited by default), and `onError(error, lineNumber)`.
Errors have sanitized messages and physical, one-based line numbers. Filter,
callback, and I/O failures propagate. The length limit rejects oversized records
after framing; memory remains proportional to the largest line.
The filter receives trimmed text before decoding. The transform runs afterward on
trimmed text, allowing timestamp prefixes or keyed framing to be removed without
changing the event's original `rawLine`.

For an exact top-level field/value search, pass
`fieldFilter: { field: "type", value: "wanted" }`. All value/event iterators and
`JsonlParser` support this option. A fast string search skips records that cannot
match before `JSON.parse`; decoded candidates must have their own matching field.
Values may be strings, finite numbers, booleans, or `null`. Escaped keys/values
and alternate numeric spellings still match correctly. Filtering occurs after
`lineTransform`, and filtered records are omitted, not validated. Do not use this
option when every record must be validated or retained for redaction.

```javascript
let found = false;
for (const record of readJsonlFile(filePath, {
  fieldFilter: { field: "type", value: "wanted" },
})) {
  found = true;
  break; // No later records are decoded; the file closes immediately.
}
```

Use the same option with `iterateJsonl(text)` or `streamJsonl(chunks)`.
String inputs also short-circuit before line scanning when no match is possible.

Pass `schema` to validate decoded records using the lightweight memory schema
subset: `type`, `enum`, `required`, `properties`, `additionalProperties: false`,
`items`, `oneOf`, and `anyOf`. Unsupported schemas fail before reading input.
Schemas are prepared once per iterator or persistent parser; numeric enums also
check raw numeric tokens for rounding, without constraining unrelated numbers.
Schema failures are invalid events with reason `"schema"` and
`validationError: { path, message }`. Value iterators skip them unless
`strict: true` is set. Filters still omit records before validation.
For example: `readJsonlFile(filePath, { schema: { type: "object" }, strict: true })`.

Set `fatalUTF8: true` on byte-backed file, streaming, or persistent parsers to
report malformed UTF-8 as invalid events with reason `"encoding"`, preserving
physical line numbers. Set `jsonWhitespaceOnly: true` to reject non-JSON framing
whitespace such as BOM and NBSP. Memory schema validation enables both options;
the default tolerant log parsing behavior is unchanged.

For redaction or diagnostics that must retain rejected input, use
`iterateJsonlEvents(textOrLines)`, `readJsonlFileEvents(filePath)`, or
`streamJsonlEvents(chunks)`. Each event has `type` (`"json"` or `"invalid"`),
`rawLine` (including its original LF/CRLF terminator, if present), and `lineNumber`.
JSON events also have `value`; invalid events have a sanitized `error` and a
`reason` (`"syntax"`, `"too-long"`, `"blank"`, `"schema"`, or `"encoding"`). Blank lines are emitted but do
not invoke `onError`. No synthetic empty event follows a final newline.
Without a filter, concatenating `rawLine` reproduces the original text exactly.
Raw lines and schema paths are untrusted and may contain secrets; redact them before logging.

```javascript
const { iterateJsonlEvents, readJsonlFileEvents } = require("./jsonl_helpers.cjs");

for (const event of iterateJsonlEvents(text)) {
  writeRedacted(event.type === "json" ? redactJson(event.value) : redactText(event.rawLine));
  if (shouldStop()) break;
}

for (const event of readJsonlFileEvents(filePath)) {
  if (isWanted(event)) {
    consume(event);
    break; // Stops decoding and closes the file immediately.
  }
}
```

The event iterators support `break`, `return`, and explicit iterator `.return()`;
they do not decode later records, even in an already-read chunk. Async iterators
also close their upstream source. Value-only iterators accept `{ strict: true }`
to throw on any invalid record, including blank lines, instead of skipping it.
Create one iterator per input; do not restart a parser for each manually split line.
There is no exported standalone record decoder.

Ledger, work-queue, and repo-memory JSONL readers use these shared iterators.
File-backed usage and audit ledgers stream directly from disk. Queue readers
retain bounded buffers where transport-wide UTF-8 validation is required and
apply `parseStrictJSON` to each original `rawLine`, preserving duplicate-key,
numeric, Unicode, and resource checks. Shared framing does not make corrupted
queue history skippable or replace canonical-byte and hash verification.

Callback-driven protocols use one persistent `JsonlParser` per stream:

```javascript
const { JsonlParser } = require("./jsonl_helpers.cjs");
const parser = new JsonlParser();
source.on("data", chunk => {
  for (const event of parser.push(chunk)) consumeEvent(event);
});
source.on("end", () => {
  for (const event of parser.finish()) consumeEvent(event);
});
```

`push` and `finish` return lazy event iterators. Consume each iterator completely
before feeding more input; stopping an iterator is appropriate only when abandoning
that stream. Invalid protocol events can be rejected using `event.error`.
`JsonlParser`, `streamJsonlEvents`, and `streamJsonl` also accept an opt-in
`maxPendingRecordLength` (positive safe integer). It counts raw UTF-16 code units,
including LF/CRLF, per record, not total stream size or UTF-8 bytes. Framing checks
the bound before retaining fragments or joining a complete record, even when a
single chunk contains the whole record. Exceeding it releases pending fragments
and throws a sanitized, terminal `RangeError`; abandon the parser and terminate
the source rather than expecting an invalid event or calling `finish` afterward.
The default remains unlimited, and `maxLineLength` retains its separate
after-framing behavior. The Agy harness and Pi sub-agent runner explicitly use
16,777,216 UTF-16 code units per raw record and terminate children on overflow,
while allowing legitimate multi-megabyte records.
Custom repair or framing formats can use `iterateLines(text)`, `readLines(filePath)`,
`streamLines(chunks)`, or `LineFramer.push(chunk)` / `finish()` without duplicating
line buffering. `parseJsonlContent` remains an eager compatibility wrapper for
callers that require an array; prefer iterators when results need not be retained.

The `js/` and `sh/` directories contain the source of truth for all JavaScript and shell script files. These files are manually edited and committed to the repository.

**To update JavaScript files:**

```bash
# Edit files in actions/setup/js/
# Format the JavaScript files
make fmt-cjs

# Lint the JavaScript files  
make lint-cjs

# Commit the changes
git add actions/setup/js/
git commit -m "Update JavaScript files"
```

**To update shell scripts:**

```bash
# Edit files in actions/setup/sh/
# Commit the changes
git add actions/setup/sh/
git commit -m "Update shell scripts"
```

**Note:** JavaScript and shell files are NOT embedded in the binary. They are copied at runtime by `setup.sh` from `actions/setup/js/` and `actions/setup/sh/` to `${{ runner.temp }}/gh-aw/actions` where workflows can access them.

The separate MCP Scripts and safe-outputs directories use the explicit `MCP_SCRIPTS_FILES` and `SAFE_OUTPUTS_FILES` lists in `setup.sh`. Update these lists when adding or removing their runtime modules, including transitive local dependencies. Check deployment completeness with:

```bash
cd actions/setup/js
npx vitest run setup_sh_file_lists.test.cjs
```

### MCP gateway step summaries

Gateway summaries share a 1000 KiB UTF-8 byte budget, including any existing
content in the step summary file, below GitHub Actions' 1024 KiB limit.
Oversized sections become bounded, collapsed diagnostic previews with an explicit
truncation notice. Each section receives a share of the remaining budget so large
logs do not crowd out rate-limit, steering, or filtering diagnostics. Complete
redacted gateway logs remain under `mcp-logs/` in the existing agent artifact.

## Testing Locally

You can test this action locally using the provided test script:

```bash
./test-setup-local.sh
```

This script will:
1. Check if `js/` directory exists (runs `make actions-build` if needed)
2. Run setup.sh with test configuration
3. Verify all files are copied correctly
