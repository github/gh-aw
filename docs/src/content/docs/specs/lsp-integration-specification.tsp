namespace GhAw.LspIntegration;

// LSP-only projection of the workflow schema, not a replacement for it.
@minLength(1)
scalar NonemptyString extends string;

model ServerDefinition {
  command: NonemptyString;
  args?: string[];
  @doc("At least one key; values are nonempty LSP language identifiers.")
  fileExtensions: Record<NonemptyString>;
  version?: NonemptyString;
}

@doc("Server keys match ^[a-zA-Z0-9_-]+$. The workflow schema rejects extra fields in each definition.")
model Servers is Record<ServerDefinition>;

model StructuralDiffOptions {
  @doc("Checkout-relative Git globs. An empty or omitted list admits all eligible paths.")
  includes?: NonemptyString[];
  @doc("Checkout-relative Git globs applied after includes and before either capture opens source.")
  excludes?: NonemptyString[];
  @doc("Publish unkeyed edit fingerprints that are linkable across runs and repositories.")
  "cross-run-fingerprints"?: boolean = false;
}

@pattern("^[0-9a-f]{64}$")
scalar ReleaseSha256 extends string;

model ReleasePin {
  version: NonemptyString;
  sha256: ReleaseSha256;
}

model MarksmanPin {
  @pattern("^[0-9]{4}-[0-9]{2}-[0-9]{2}$")
  version: string;
  @doc("At least one digest, keyed by linux-x64, linux-arm64, or macos.")
  sha256: Record<ReleaseSha256>;
}

model LspInstallPins {
  image?: ReleasePin;
  java?: ReleasePin;
  typescript?: ReleasePin;
  markdown?: MarksmanPin;
}

model LspOptions {
  @doc("Built-in selectors; the permitted set depends on the selected consumers.")
  languages?: NonemptyString[];
  @doc("Explicit true is deprecated; omit for the default or set false to disable native LSP.")
  agent?: boolean = true;
  mcp?: boolean = false;
  @doc("Opts in to MCP source mutations. Independent of tools.edit. A configured filesystem policy or Cloud Hypervisor keeps MCP read-only.")
  refactor?: boolean = false;
  "structural-diffs"?: boolean = false;
  @doc("Enables structural diffs with optional filters and cross-run fingerprints. Cannot be combined with structural-diffs: false.")
  "structural-diff"?: StructuralDiffOptions;
  servers?: Servers;
  pins?: LspInstallPins;
}

model NoToolsLsp {
  lsp?: never;
}

model LegacyLspFrontmatter {
  lsp: Servers;
  tools?: NoToolsLsp;
}

model ToolsLspFrontmatter {
  lsp?: never;
  tools: { lsp: LspOptions };
}

model NoLspFrontmatter {
  lsp?: never;
  tools?: NoToolsLsp;
}

alias LspFrontmatter = LegacyLspFrontmatter | ToolsLspFrontmatter | NoLspFrontmatter;

@minLength(1)
@maxLength(512)
@doc("Primary-checkout-relative and accepted by isSourcePath; snapshot-backed for list_symbols and live-worktree-backed for workspace/refactoring tools.")
scalar SourcePath extends string;

@pattern("^[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}$")
scalar SymbolId extends string;

@minValue(0)
scalar LspUInteger extends int32;

@minValue(0)
@maxValue(500)
scalar SymbolOffset extends int32;

model Position {
  line: LspUInteger;
  character: LspUInteger;
}

model Range {
  start: Position;
  end: Position;
}

model SymbolEntry {
  id: SymbolId;
  path: SourcePath;
  @maxLength(256)
  name: string;
  kind: LspUInteger;
  range: Range;
  selectionRange: Range;
  parent_id?: SymbolId;
}

model ListSymbolsArguments {
  path: SourcePath;
  offset?: SymbolOffset = 0;
}

model GetSymbolArguments {
  id: SymbolId;
}

@minLength(1)
@maxLength(256)
scalar SymbolQuery extends string;

@minValue(1)
@maxValue(26)
scalar SymbolKind extends int32;

model FindSymbolArguments {
  query: SymbolQuery;
  @doc("Checkout-relative path prefix; a trailing slash is ignored.")
  path?: SourcePath;
  kind?: SymbolKind;
  offset?: SymbolOffset = 0;
}

model FindReferencesArguments {
  id: SymbolId;
  offset?: SymbolOffset = 0;
}

model RenameArguments {
  action: "rename";
  path: SourcePath;
  position: Position;
  @minLength(1)
  @maxLength(256)
  new_name: string;
}

model MoveArguments {
  action: "move";
  path: SourcePath;
  range: Range;
  destination: SourcePath;
}

model ExtractArguments {
  action: "extract";
  path: SourcePath;
  range: Range;
  kind: "function" | "method" | "variable" | "constant";
}

alias RefactorArguments = RenameArguments | MoveArguments | ExtractArguments;

alias RefactorResult = { status: "not_supported"; } | {
  status: "applied";
  files: SourcePath[];
};

model ReferenceEntry {
  path: SourcePath;
  range: Range;
}

model ListSymbolsResult {
  @maxItems(50)
  symbols: SymbolEntry[];
  next_offset: SymbolOffset | null;
  truncated: boolean;
}

model GetSymbolResult {
  symbol: SymbolEntry;
}

model FindSymbolResult {
  @maxItems(50)
  symbols: SymbolEntry[];
  next_offset: SymbolOffset | null;
  truncated: boolean;
}

model FindReferencesResult {
  @maxItems(50)
  references: ReferenceEntry[];
  next_offset: SymbolOffset | null;
  truncated: boolean;
}

@maxLength(128)
scalar StringRequestId extends string;

alias RequestId = safeint | StringRequestId;

alias ToolCallParams = {
  name: "list_symbols";
  arguments: ListSymbolsArguments;
} | {
  name: "get_symbol";
  arguments: GetSymbolArguments;
} | {
  name: "find_symbol";
  arguments: FindSymbolArguments;
} | {
  name: "find_references";
  arguments: FindReferencesArguments;
} | {
  name: "refactor";
  arguments: RefactorArguments;
};

model ToolsCallRequest {
  jsonrpc: "2.0";
  id: RequestId;
  method: "tools/call";
  params: ToolCallParams;
}

model TextContent {
  type: "text";
  text: string;
}

model ToolCallSuccess {
  @doc("The text is JSON encoding ListSymbolsResult, GetSymbolResult, FindSymbolResult, or FindReferencesResult, according to the tool name.")
  content: [TextContent];
}

alias ToolFailureMessage =
  "Expected a tool name and arguments"
  | "Tool arguments must be an object"
  | "Expected a symbol ID from list_symbols or find_symbol"
  | "Unknown or stale symbol ID; call list_symbols or find_symbol again"
  | "Unknown LSP tool"
  | "Expected a checkout-relative source path and an optional valid offset"
  | "File is not available in the LSP source snapshot"
  | "LSP session has reached its 32-request indexing limit"
  | "Language server could not list document symbols"
  | "Expected a symbol query, optional checkout-relative path prefix, optional symbol kind, and an optional valid offset"
  | "Expected a symbol ID from list_symbols or find_symbol and an optional valid offset"
  | "File is not available in the workspace"
  | "LSP workspace server is unavailable for this session"
  | "LSP workspace server did not become ready within the startup limit"
  | "LSP session has reached its 128-query workspace limit"
  | "Language server could not find workspace symbols"
  | "Language server could not find references"
  | "LSP workspace is initializing; wait a few seconds and retry the same call"
  | "LSP workspace query is still running; retry shortly"
  | "LSP symbol operation failed";

model ToolCallFailure {
  isError: true;
  @doc("The text is a plain diagnostic, not JSON.")
  content: [{ type: "text"; text: ToolFailureMessage }];
}

model ToolsCallReply {
  jsonrpc: "2.0";
  id: RequestId;
  result: ToolCallSuccess | ToolCallFailure;
}

model InvalidJsonReply {
  jsonrpc: "2.0";
  id: null;
  error: { code: -32700; message: "Invalid JSON" };
}

model InvalidRequestReply {
  jsonrpc: "2.0";
  id: null;
  error: { code: -32600; message: "Invalid request" };
}

model UnsupportedMethodReply {
  jsonrpc: "2.0";
  id: RequestId;
  error: { code: -32601; message: "Method not supported" };
}

alias JsonRpcErrorReply = InvalidJsonReply | InvalidRequestReply | UnsupportedMethodReply;

// The data members and event discriminants mirror UnifiedSessionEventDataMap.
@pattern("^p1:[a-f0-9]{64}(?![\\s\\S])")
scalar StructuralDiffPathId extends string;

@pattern("^s1:[a-f0-9]{64}(?![\\s\\S])")
scalar StructuralDiffFingerprint extends string;

@minValue(0)
scalar SessionCount extends safeint;

alias StructuralDiffOperation = "added" | "deleted" | "modified";
alias StructuralDiffFeature = "symbols" | "semanticTokens" | "selectionRanges" | "references";

@pattern("^[a-f0-9]{64}(?![\\s\\S])")
scalar StructuralDiffSha256 extends string;

model StructuralDiffCrossRunFingerprint {
  version: 1;
  sha256: StructuralDiffSha256;
}

model StructuralDiffEdit {
  `op`: StructuralDiffOperation;
  fp: StructuralDiffFingerprint;
  @maxItems(4)
  @doc("Features are unique within an edit.")
  ev: StructuralDiffFeature[];
  xfp?: StructuralDiffCrossRunFingerprint;
}

model StructuralDiffObservationData {
  pathId: StructuralDiffPathId;
  `op`: StructuralDiffOperation;
  mode: "structural" | "mixed" | "textual" | "unavailable";
  fp: StructuralDiffFingerprint | null;
  @maxItems(16)
  edits: StructuralDiffEdit[];
  omitted: SessionCount;
}

model StructuralDiffGroupData {
  fp: StructuralDiffFingerprint;
  `op`: StructuralDiffOperation;
  @minValue(2)
  @maxValue(384)
  n: int32;
  @minItems(2)
  @maxItems(64)
  @doc("Distinct paths supporting these retained edits; at most n.")
  pathIds: StructuralDiffPathId[];
}

model StructuralDiffFeatureCounts {
  available: SessionCount;
  partial: SessionCount;
  unsupported: SessionCount;
  missing: SessionCount;
}

model StructuralDiffSummary {
  inputFiles: SessionCount;
  structuralFiles: SessionCount;
  mixedFiles: SessionCount;
  textualFiles: SessionCount;
  unavailableFiles: SessionCount;
  unchangedFiles: SessionCount;
  skippedFiles: SessionCount;
  groups: SessionCount;
  omittedGroups: SessionCount;
}

model StructuralDiffReportCoverageData {
  version: 1;
  status: "complete" | "partial" | "unavailable";
  provenance: { source: "agent-worktree-snapshots"; analysis: "isolated-lsp"; attested: false };
  summary: StructuralDiffSummary;
  coverage: {
    symbols: StructuralDiffFeatureCounts;
    semanticTokens: StructuralDiffFeatureCounts;
    selectionRanges: StructuralDiffFeatureCounts;
    references: StructuralDiffFeatureCounts;
  };
  capture?: {
    @maxValue(20000)
    skippedFiles: SessionCount;
  };
}

model StructuralDiffUnavailableCoverageData {
  version: 1;
  status: "unavailable";
  reason: "download_unavailable" | "missing_artifact" | "invalid_artifact" | "redacted";
}

alias StructuralDiffCoverageData = StructuralDiffReportCoverageData | StructuralDiffUnavailableCoverageData;

alias StructuralDiffEvent =
  { type: "sdiff.observation"; data: StructuralDiffObservationData }
  | { type: "sdiff.group"; data: StructuralDiffGroupData }
  | { type: "sdiff.coverage"; data: StructuralDiffCoverageData };
