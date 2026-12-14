//go:build !integration

package workflow

import (
	"reflect"
	"testing"

	"github.com/stretchr/testify/assert"
)

// Keep the upper bounds tight when removing fields (ADR-87484).
const maxWorkflowDataFields = 100

const maxFrontmatterConfigFields = 20

func TestHubStructFieldCountRatchet(t *testing.T) {
	tests := []struct {
		name       string
		structType reflect.Type
		maxFields  int
	}{
		{
			name:       "WorkflowData",
			structType: reflect.TypeFor[WorkflowData](),
			maxFields:  maxWorkflowDataFields,
		},
		{
			name:       "FrontmatterConfig",
			structType: reflect.TypeFor[FrontmatterConfig](),
			maxFields:  maxFrontmatterConfigFields,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := tc.structType.NumField()
			assert.LessOrEqual(
				t,
				got,
				tc.maxFields,
				"%s has %d root fields (cap %d): keep optional settings in pkg/workflow/feature/<name>/ and core settings in their owning subsystem (see DEVGUIDE.md). Lower the cap when removing fields.",
				tc.name,
				got,
				tc.maxFields,
			)
			t.Logf("%s: %d/%d root fields", tc.name, got, tc.maxFields)
		})
	}
}
