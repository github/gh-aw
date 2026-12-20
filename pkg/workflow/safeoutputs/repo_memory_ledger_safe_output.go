package safeoutputs

// Ledger mutations are audited, not requested. The trusted ledger MCP server appends
// one redacted `ledger_mutation` entry to the safe-output transaction log after each
// durable agent append. Declaring the type here lets the ingestion step accept those
// entries and lets the log-only handler report them in the safe-outputs job, so
// ledger writes are reviewable next to every other safe output.
const (
	// ledgerMutationHandlerKey is the safe-output type and handler key for ledger audit entries.
	LedgerMutationHandlerKey = "ledger_mutation"
	// LedgerMutationDefaultMax is the collector limit for ledger audit entries.
	LedgerMutationDefaultMax = LedgerMutationDefaultMax
)
