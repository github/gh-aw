package workqueue

import (
	"encoding/json"
	"slices"

	"github.com/github/gh-aw/pkg/logger"
)

var snapshotLog = logger.New("workqueue:snapshot")

// Bounded host inputs of an activation snapshot.
const (
	maxParseBytes         = 80 * 1024 * 1024
	maxSnapshotParseBytes = 161 * 1024 * 1024
)

// snapshotRoles are the runtime roles an activation snapshot may carry.
var snapshotRoles = []string{"observer", "dispatcher", "worker"}

var (
	snapshotRequired = []string{"version", "sha", "transactionLog", "origin", "role", "worker"}
	snapshotOptional = []string{"visible_work_ids"}
)

// inputError is a validation failure without a protocol code.
type inputError struct{ Message string }

func (e *inputError) Error() string { return e.Message }

func plainError(message string) error { return &inputError{Message: message} }

// snapshotEnvelope is a parsed v6 activation snapshot.
type snapshotEnvelope struct {
	SHA            *string
	TransactionLog string
	Origin         object
	Role           string
	// Worker is the normalized assignment, nil unless role is worker.
	Worker         object
	VisibleWorkIDs []string
	hasVisible     bool
}

// withoutLog is the envelope as a generic record, without its transaction log.
func (envelope snapshotEnvelope) withoutLog() object {
	record := object{"version": json.Number("6"), "origin": envelope.Origin, "role": envelope.Role}
	if envelope.SHA == nil {
		record["sha"] = nil
	} else {
		record["sha"] = *envelope.SHA
	}
	if envelope.Worker == nil {
		record["worker"] = nil
	} else {
		record["worker"] = envelope.Worker
	}
	if envelope.hasVisible {
		ids := make([]any, len(envelope.VisibleWorkIDs))
		for index, id := range envelope.VisibleWorkIDs {
			ids[index] = id
		}
		record["visible_work_ids"] = ids
	}
	return record
}

// parseSnapshotEnvelope parses and validates a v6 activation snapshot envelope.
func parseSnapshotEnvelope(data []byte) (snapshotEnvelope, error) {
	snapshotLog.Printf("Parsing snapshot envelope: size=%d bytes", len(data))
	if len(data) > maxSnapshotParseBytes {
		snapshotLog.Printf("Snapshot exceeds input limit: size=%d limit=%d", len(data), maxSnapshotParseBytes)
		return snapshotEnvelope{}, plainError("work queue snapshot exceeds its bounded input limit")
	}
	value, err := decodeStrict(data)
	if err != nil {
		return snapshotEnvelope{}, err
	}
	snapshot, err := closed(value, snapshotRequired, snapshotOptional, "work queue snapshot", "work_queue_snapshot_invalid")
	if err != nil {
		return snapshotEnvelope{}, err
	}
	if version, ok := snapshot["version"].(json.Number); !ok || string(version) != "6" {
		return snapshotEnvelope{}, plainError("work queue snapshot must be protocol v6")
	}
	envelope := snapshotEnvelope{}
	switch sha := snapshot["sha"].(type) {
	case nil:
	case string:
		envelope.SHA = &sha
	default:
		return snapshotEnvelope{}, plainError("work queue snapshot has an invalid ledger")
	}
	log, ok := snapshot["transactionLog"].(string)
	if !ok {
		return snapshotEnvelope{}, plainError("work queue snapshot has an invalid ledger")
	}
	if len(log) > maxParseBytes {
		return snapshotEnvelope{}, plainError("work queue ledger exceeds its bounded input limit")
	}
	envelope.TransactionLog = log
	if envelope.Origin, ok = snapshot["origin"].(object); !ok {
		return snapshotEnvelope{}, plainError("work queue snapshot origin is invalid")
	}
	role, _ := snapshot["role"].(string)
	if !slices.Contains(snapshotRoles, role) {
		return snapshotEnvelope{}, plainError("work queue snapshot role is invalid")
	}
	envelope.Role = role
	snapshotLog.Printf("Snapshot role resolved: role=%s", role)
	if worker := snapshot["worker"]; worker != nil {
		if role != "worker" {
			return snapshotEnvelope{}, plainError("only a worker snapshot carries an assignment")
		}
		if envelope.Worker, err = normalizeAssignment(worker); err != nil {
			return snapshotEnvelope{}, err
		}
	}
	if visible, present := snapshot["visible_work_ids"]; present {
		ids, ok := visible.([]any)
		if !ok {
			return snapshotEnvelope{}, plainError("work queue snapshot visibility is invalid")
		}
		envelope.hasVisible = true
		envelope.VisibleWorkIDs = make([]string, len(ids))
		for index, id := range ids {
			text, ok := id.(string)
			if !ok {
				return snapshotEnvelope{}, plainError("work queue snapshot visibility is invalid")
			}
			envelope.VisibleWorkIDs[index] = text
		}
	}
	return envelope, nil
}
