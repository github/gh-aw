//go:build !integration

package parser

import (
	"reflect"
	"testing"

	"github.com/stretchr/testify/assert"
)

// Feature merges belong to consumers of Frontmatters and YAMLWorkflowImports,
// not to the parser's shared import structs.
const maxImportsResultFields = 18

const maxImportAccumulatorFields = 15

func TestHubStructFieldCountRatchet(t *testing.T) {
	tests := []struct {
		name       string
		structType reflect.Type
		maxFields  int
	}{
		{
			name:       "ImportsResult",
			structType: reflect.TypeFor[ImportsResult](),
			maxFields:  maxImportsResultFields,
		},
		{
			name:       "importAccumulator",
			structType: reflect.TypeFor[importAccumulator](),
			maxFields:  maxImportAccumulatorFields,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := tc.structType.NumField()
			assert.LessOrEqual(
				t,
				got,
				tc.maxFields,
				"%s has %d root fields (cap %d): put new features in a standalone feature slice under pkg/workflow/feature/<name>/ (see DEVGUIDE.md) instead of adding flattened fields to shared hub structs, and lower this cap as migrations delete fields",
				tc.name,
				got,
				tc.maxFields,
			)
			t.Logf("%s: %d/%d root fields", tc.name, got, tc.maxFields)
		})
	}
}
