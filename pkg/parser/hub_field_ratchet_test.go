//go:build !integration

package parser

import (
	"reflect"
	"testing"

	"github.com/stretchr/testify/assert"
)

// Hub struct root field-count caps. Migrations should only hold or lower these
// values as per-feature import merge fields move onto ImportsResult.Frontmatters
// and standalone feature slices under pkg/workflow/feature/<name>/. Separate
// constants with blank lines to avoid gofmt rebase conflicts when parallel
// migration PRs tighten different caps.

const maxImportsResultFields = 69

const maxImportAccumulatorFields = 69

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
				"%s has %d root fields (cap %d): put new features in a standalone feature slice under pkg/workflow/feature/<name>/ reading ImportsResult.Frontmatters (see DEVGUIDE.md) instead of adding flattened fields to shared hub structs, and lower this cap as migrations delete fields",
				tc.name,
				got,
				tc.maxFields,
			)
			t.Logf("%s: %d/%d root fields", tc.name, got, tc.maxFields)
		})
	}
}
