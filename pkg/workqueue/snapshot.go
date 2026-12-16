package workqueue

import (
	"encoding/json"
	"errors"
	"slices"
)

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

// scriptError is a validation failure without a protocol code; Name is the
// error class the activation contract reports ("TypeError" or "Error").
type scriptError struct {
	Name    string
	Message string
}

func (e *scriptError) Error() string { return e.Message }

func typeError(message string) error { return &scriptError{Name: "TypeError", Message: message} }

func plainError(message string) error { return &scriptError{Name: "Error", Message: message} }

// errorKey identifies a failure for comparison: the protocol code, else the
// error class and message of a ScriptError, else the message.
func errorKey(err error) string {
	if code := ErrorCode(err); code != "" {
		return code
	}
	var script *scriptError
	if errors.As(err, &script) {
		return script.Name + ": " + script.Message
	}
	return err.Error()
}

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
	if len(data) > maxSnapshotParseBytes {
		return snapshotEnvelope{}, typeError("work queue snapshot exceeds its bounded input limit")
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
		return snapshotEnvelope{}, typeError("work queue snapshot must be protocol v6")
	}
	envelope := snapshotEnvelope{}
	switch sha := snapshot["sha"].(type) {
	case nil:
	case string:
		envelope.SHA = &sha
	default:
		return snapshotEnvelope{}, typeError("work queue snapshot has an invalid ledger")
	}
	log, ok := snapshot["transactionLog"].(string)
	if !ok {
		return snapshotEnvelope{}, typeError("work queue snapshot has an invalid ledger")
	}
	if len(log) > maxParseBytes {
		return snapshotEnvelope{}, typeError("work queue ledger exceeds its bounded input limit")
	}
	envelope.TransactionLog = log
	if envelope.Origin, ok = snapshot["origin"].(object); !ok {
		return snapshotEnvelope{}, typeError("work queue snapshot origin is invalid")
	}
	role, _ := snapshot["role"].(string)
	if !slices.Contains(snapshotRoles, role) {
		return snapshotEnvelope{}, typeError("work queue snapshot role is invalid")
	}
	envelope.Role = role
	if worker := snapshot["worker"]; worker != nil {
		if role != "worker" {
			return snapshotEnvelope{}, typeError("only a worker snapshot carries an assignment")
		}
		if envelope.Worker, err = normalizeAssignment(worker); err != nil {
			return snapshotEnvelope{}, err
		}
	}
	if visible, present := snapshot["visible_work_ids"]; present {
		ids, ok := visible.([]any)
		if !ok {
			return snapshotEnvelope{}, typeError("work queue snapshot visibility is invalid")
		}
		envelope.hasVisible = true
		envelope.VisibleWorkIDs = make([]string, len(ids))
		for index, id := range ids {
			text, ok := id.(string)
			if !ok {
				return snapshotEnvelope{}, typeError("work queue snapshot visibility is invalid")
			}
			envelope.VisibleWorkIDs[index] = text
		}
	}
	return envelope, nil
}
