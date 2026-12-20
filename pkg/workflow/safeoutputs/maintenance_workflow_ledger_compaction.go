package safeoutputs

// ledgerRequestCompactionHandlerKey is the safe-output type that asks Agentic Maintenance to
// compact a ledger. It only dispatches maintenance; it never compacts directly.
const LedgerRequestCompactionHandlerKey = "ledger_request_compaction"
