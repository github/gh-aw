//go:build !integration

package uasdtw_test

import (
	"context"
	"reflect"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/github/gh-aw/pkg/uas"
	"github.com/github/gh-aw/pkg/uasdtw"
)

// SPEC_AMBIGUITY: The README does not provide concrete events or an expected
// result for its Compare example, so these checks cover its public types only.

// TestSpec_PublicAPI_CompareSignature checks the API used by the README example.
func TestSpec_PublicAPI_CompareSignature(t *testing.T) {
	var example func(context.Context, []uas.Event, []uas.Event, string, uasdtw.Options) (uasdtw.Result, error)
	assert.Equal(t, reflect.TypeOf(example), reflect.TypeOf(uasdtw.Compare),
		"Compare should accept the documented events, profile and options")
}

// TestSpec_Types_Options checks the options named in the README.
func TestSpec_Types_Options(t *testing.T) {
	optionsType := reflect.TypeOf(uasdtw.Options{})
	for _, name := range []string{"IncludePath", "Shared"} {
		t.Run(name, func(t *testing.T) {
			field, ok := optionsType.FieldByName(name)
			require.True(t, ok, "Options should expose the documented %s field", name)
			assert.Equal(t, reflect.Bool, field.Type.Kind(),
				"Options.%s should accept the documented boolean value", name)
		})
	}
}
