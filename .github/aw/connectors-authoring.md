---
description: Authoring guide for connector declarations and their self-contained agent documentation blocks.
---

# Connectors: Authoring a Declaration

Load this file only when creating or extending a connector declaration. For the
contract, credential boundaries, and consumer workflows, start with
[connectors.md](connectors.md).

## Author or extend a declaration

For local development, use `gh aw connector <id> setup` for phase-specific
secret-name and provisioning guidance, then `gh aw connector <id> test` with
an explicit phase, capability, typed arguments, and approved import bindings.
Default secret names come from `import-schema`; Linear GraphQL defaults to
`LINEAR_READ_API_KEY`; its writer defaults to `LINEAR_WRITE_API_KEY`.
Override names through workflow `with` or CLI `--input`. Existing shared-key
consumers must explicitly bind both names to `LINEAR_API_KEY`; no token fallback
is performed.
Setup never reads or writes values. Reads use environment credentials and fail
with actionable missing-variable instructions; Actions secrets are not local
environment variables automatically.

Safe-output tests never write. Supply the matching trusted `--node-runtime`
when checking annotated title/body publication so the test covers sanitization
and generated footers, not only raw transport shape. Use `--file` for an editable
local declaration or normal-import wrapper. Never turn a conformance check into
a provider mutation, receiver deployment, or automatic login.

Before writing a declaration, read the rest of this file: field order, inference, readers, safe-output policies, retries, lookups, sanitization, and the required agent documentation block.

<!-- instruction-prefix-end -->

Use ordinary Markdown with `connectors.<id>` and an `import-schema`; no separate
definition, connection, or binding YAML file is required. The
[creation skill](../skills/create-connector/SKILL.md) supplies the bounded
authoring and offline-validation procedure. Reuse an existing provider
declaration and the shared runtime before adding custom code.

Order declaration fields as `experimental`, `docs`, `endpoints`, `credentials`,
`resources`, `inference`, `triggers`, `tools`, `mcp-servers`, then `safe-outputs`, omitting
unused fields. Put input `type` and `required` before its bounds, `enum`,
`pattern`, and `sanitize`. These are readability conventions, not semantic
ordering rules. Preserve array order, scalar quoting, and anchor dependencies.
Keep merge keys before explicit overrides for compiler compatibility.
Reuse provider-local anchors only for identical primitive schemas; independent
grants, credentials, request shapes, and response checks remain explicit.
Avoid extra alias nesting inside already-aliased containers unless the actual
Go/Node contract comparison passes; a generic YAML parse alone is insufficient.

For workflow inference, follow specification section 5.4: declare named
`inference` profiles with fixed endpoint/path/protocol, inference-only credentials
and exact model resource collections. Select one through main-workflow
`engine.inference: {connector: id, profile: name, model: alias}`; the compiler
adds that profile's endpoint host (and Entra login host for Azure OIDC) to the
firewall allowlist. Initially only Copilot OpenAI-compatible
Responses/Chat Completions are supported. This configures the existing engine;
it is not a reader, MCP method or safe output. Importing selects nothing.
Validate inference through offline consumer compilation, not a live read test.
Do not combine it with native provider overrides, routing or fallback. Keep
inference credentials out of reader/effect plans and state that staged workflows
still send prompts/context and incur inference charges.

For new REST/GraphQL readers, use a kebab-case selector and an unprefixed
snake_case `tool` name. Existing readers retain their advertised names,
including hyphenated and provider-prefixed names. The selector is not
automatically converted into the callable read-tool name. Hosted MCP native
names keep their exact provider spelling and case; never rename them for style.

Declare stability and sources alongside endpoints and credentials:

```yaml
connectors:
  notion:
    experimental: true
    docs:
      - https://developers.notion.com/reference/retrieve-a-page
      - https://developers.notion.com/reference/create-a-comment
    # The complete declaration also defines endpoints, credentials, and capabilities.
```

Use official provider references actually consulted when generating the
declaration, not search-result URLs or unsourced guesses. `docs` accepts an array
of unique HTTPS URLs without embedded credentials or template expressions.

Declare fixed HTTPS endpoints, phase-specific credentials, exact resource
collections, typed bounded inputs, fixed request shapes, and minimal response
projections. Check exact requested identities and required response evidence,
not only that a returned ID occurs somewhere in an allowlist. Use
`responseResourceInputs` when correlating a canonical numeric response ID with
a resource-constrained string input.

Bounded collection reads can use one array wildcard in `responseResources` and
`responseInputs`; every returned item must satisfy the exact grant/request.
Use `responseLimits: {"": 25}` for a root JSON array. Empty arrays are valid
empty reads, not discovered authority. Cursor traversal must remain explicit.

For safe-output policies, `checks` permits at most four fixed same-credential
reads of canonical operation inputs, after receipt resolution and before the
write. `responseWhen` can narrow identity, title/tag/area prefixes or reviewed
URL identity; it cannot grant targets or hydrate missing evidence. Staging
suppresses checks. `request.additionalPatch` carries reviewed authored fixed
entries, never an agent patch, and cannot override existing paths.

`request.binary` uses the shared staged-file artifact channel for bounded
regular-file bytes, not JSON/base64 payloads. The agent recorder stages a
content-addressed snapshot; the trusted host rechecks digest, byte/suffix policy,
isolation and rejected bytes before credentials. Node guarded file access
requires Linux. The declaration fixes the endpoint and the host fixes the root.
Use explicit upload/attach capabilities and authenticated attachment-ID receipts,
never a provider-returned arbitrary URL. Default creator proposal aliases are
allocated by the recorder but establish no authority until successful real
creation is validated.

Mark human text arguments explicitly with `sanitize: title` or `sanitize: body`.
Titles require at least 20 Unicode code points after sanitization. Use
`minLength: 1` for body inputs whose actor content must remain nonempty before
generated attribution. Do not mark resource IDs, labels, status values, or
URLs as body content. Existing sanitizers and protected generated footers run
in the shared trusted publisher before staging or delivery; raw transport
compatibility APIs do not silently perform this publication step.

String `maxLength` counts Unicode code points. Encoded plans, argument documents,
and HTTP responses have separate byte limits. Specify literal reviewed request
metadata through `request.headers`; never use it to bypass credential routing.
Declare automatic retries explicitly on an operation:

```yaml
retry:
  maxAttempts: 3
  backoffMs: 200
  retryOn: [429, 500, 502, 503, 504]
```

Attempts include the first request and are bounded to 1 through 4. Initial
backoff is 1 through 1000 milliseconds, doubles between attempts, and respects
`Retry-After` within the total 20-second request window. Only declared transient
HTTP statuses are retried; authorization failures, response-evidence failures,
redirects, and uncertain transport failures are not.

Write retries additionally require `idempotent: true` and a repeat-safe PUT,
PATCH, or DELETE contract. POST creates and append operations cannot retry.
An HTTP method alone does not prove idempotency: the declaration author must
verify that repeating the exact request cannot duplicate effects. Hosted HTTP
MCP transport does not inherit REST operation retry settings.

Do not add automatic pagination, event-URL fetches, or unsupported provider
functionality.

Some operations declare automatic `lookups` for exact shorthand targets. Supply
the declaration's separate alias and canonical-ID grants; resolution never adds
authority. Linear accepts `issue-references` such as `ENG-123`, creation
`team-references` keys/names, and `project-slugs`, with independent UUID grants.
The same selected-phase credential performs fixed bounded reads and verifies
identity, boundaries, and declared tuple membership before the operation.
Staged aliases remain unchanged and appear in `unresolvedInputs`; no canonical
identity or membership is verified until non-staged authorized execution.

Use operation-local `lookups` only when automatic alias resolution is necessary.
The shared contract allows at most four ordered GET/fixed-GraphQL reads on the
operation endpoint and credential. Each target has one exact alias resource
collection, one canonical projection already in the final resource grant, and
response identity checks. Dependencies may use only canonical inputs resolved
earlier; cycles and duplicate targets are rejected. An untargeted final read can
verify relationships after resolution. UUID-only calls skip the chain; when a
chain is needed, all its grants are checked before secret access and the entire
chain has a 20-second deadline. Lookups cannot mix with trusted-input or
creation-receipt bindings. `responseLimits` bounds named response arrays to
1 through 100 elements; require the first result separately when emptiness is
invalid. `responseAnyInputs` checks an exact string input against one to four
reviewed identity pointers, for example a team key or name. Always reject
pagination explicitly, independently of array length.

The compiler freezes selected plans and uses the Node runtime shipped by
`actions/setup`. Do not add a per-provider checkout, build, CLI installation,
runtime configuration loader, or native provider handler. Internal versioned
YAML fixtures are compatibility tests, not the public authoring interface.

Use `sanitize: body-plain` for literal provider text and ADF text nodes.
It preserves sanitizer/redaction rules and footer-inclusive code-point limits,
but emits plain-text attribution instead of Markdown escapes or HTML metadata
comments. Use `body` for Markdown APIs. Exact response identity and text evidence
remain required; never retry a write solely because verification failed.
For APIs that document whitespace compaction, `body-plain-compact` additionally
collapses repeated ASCII spaces and newlines before staging and delivery.

## Write self-contained agent documentation

Put exactly one matching XML documentation block inside an XML/HTML comment in
the declaration's Markdown body. Leave no prose outside the comment: the body
otherwise becomes an imported system prompt. Keep the declaration and its
documentation synchronized:

```xml
<!--
<connector-documentation id="provider" version="1">
  <purpose>Describe the bounded integration.</purpose>
  <credentials>Explain acquisition, scopes, secret storage, and routes.</credentials>
  <capabilities>Document every input, grant, read, effect, and limit.</capabilities>
  <limitations>State privacy, context, ingress, and delivery gaps.</limitations>
  <example>
    <frontmatter><![CDATA[Complete consumer YAML goes here.]]></frontmatter>
    <body><![CDATA[The complete consumer prompt goes here.]]></body>
  </example>
</connector-documentation>
-->
```

Use the real connector ID and complete content, not the placeholders above.
Do not include double-hyphen sequences or nested comments inside the wrapper.
These blocks are authoring documentation, not runtime instructions: matching
blocks are omitted before import input substitution and from rendered prompts,
including partial runtime imports. The full source remains security-scanned;
comment wrappers do not exempt suspicious hidden content. Keep executable
snippets out of comments; describe credential formats in import input metadata
and reference those inputs from the documentation.
Setup displays decoded guidance as fenced, untrusted reference data.
Other imported content remains untrusted.
Describe Markdown frontmatter delimiters rather than embedding them there.
Reconstruct each sample as an opening delimiter, YAML, closing delimiter, and
prompt. Keep secrets out of all components. Existing providers may use
`yaml`/`prompt` or `workflow-yaml`/`workflow-body` elements; parse their actual
structure rather than assuming a tag pair.
