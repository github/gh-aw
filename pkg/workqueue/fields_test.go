package workqueue

import (
	"slices"
	"testing"

	"github.com/github/gh-aw/pkg/workqueue/protocol"
)

type fieldsOfBase struct {
	Kind string `json:"kind"`
	Note string `json:"note,omitempty"`
}

type fieldsOfRecord struct {
	fieldsOfBase
	ID      string  `json:"id"`
	Run     *string `json:"run"`
	At      int64   `json:"at,omitzero"`
	Ignored string  `json:"-"`
	hidden  string  //nolint:unused // verifies fieldsOf skips unexported fields.
}

func TestFieldsOfSplitsRequiredAndOptionalInFieldOrder(t *testing.T) {
	required, optional := protocol.FieldsOf[fieldsOfRecord]()
	if want := []string{"kind", "id", "run"}; !slices.Equal(required, want) {
		t.Fatalf("required = %v, want %v", required, want)
	}
	if want := []string{"note", "at"}; !slices.Equal(optional, want) {
		t.Fatalf("optional = %v, want %v", optional, want)
	}
}

func TestCheckpointWorkRecordExtendsWorkDefinition(t *testing.T) {
	// restoreWorks rebuilds the Work definition from the checkpoint record, so
	// every definition field must be a record field of the same requiredness.
	for _, field := range protocol.WorkShape.Required {
		if !slices.Contains(protocol.WorkRecordShape.Required, field) {
			t.Fatalf("checkpoint Work record lacks required definition field %q", field)
		}
	}
	for _, field := range protocol.WorkShape.Optional {
		if !slices.Contains(protocol.WorkRecordShape.Optional, field) {
			t.Fatalf("checkpoint Work record lacks optional definition field %q", field)
		}
	}
}
