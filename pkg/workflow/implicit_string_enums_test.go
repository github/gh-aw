//go:build !integration

package workflow

import (
	"reflect"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/feature/activationfeedback"
	"github.com/github/gh-aw/pkg/workflow/feature/mcpscripts"
	"github.com/github/gh-aw/pkg/workflow/feature/runner"
)

func TestImplicitStringEnumFieldTypes(t *testing.T) {
	tests := []struct {
		name     string
		value    any
		typeName string
	}{
		{"safe outputs URLs", SafeOutputsConfig{}.URLs, "SafeOutputsURLsPolicy"},
		{"AI reaction", activationfeedback.ReactionConfig{}.Type, "ReactionType"},
		{"MCP script parameter", mcpscripts.Param{}.Type, "ParamType"},
		{"runner topology", runner.Config{}.Topology, "Topology"},
		{"runner installation", runner.Config{}.Installation, "Installation"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if actual := reflect.TypeOf(tt.value).Name(); actual != tt.typeName {
				t.Errorf("field type = %q, want %q", actual, tt.typeName)
			}
		})
	}
}
