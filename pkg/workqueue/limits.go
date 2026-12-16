package workqueue

// Protocol v6 bounds. They are constants of the wire format, never Policy: the
// compiled policy environment carries only pool scheduling preferences.
const (
	payloadBytes         = 16 * 1024
	OperationsPerCommit  = 256
	graphNodes           = 4096
	predecessors         = 64
	assignmentBytes      = 48 * 1024
	effectsBytes         = 4096
	LedgerBytes          = 64 * 1024 * 1024
	checkpointAfterLines = 512
	// maxPendingWork bounds available plus claimed Work per pool during replay.
	maxPendingWork = 4096
	// retainedRequests bounds the request IDs a Checkpoint keeps: the most recent of
	// the log it folds, so request_reused deduplicates through at least the next epoch.
	retainedRequests = 4096
	// casAttempts bounds publication; each failed compare-and-swap re-reads the
	// ledger before retrying and the re-read is the only backoff.
	casAttempts = 8
	// deadlineMinutesMax bounds the optional Work deadline (minutes after admission).
	deadlineMinutesMax = 525600
	// conversionDeadlineMinutes is the 3-day deadline stamped when converting a v3 or v5 ledger.
	conversionDeadlineMinutes = 4320
)
