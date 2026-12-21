package workqueue

import (
	"reflect"
	"slices"
	"testing"

	"github.com/github/gh-aw/pkg/wireshape"
)

// TestRuntimeSchemaPolicyEnvMatchesWireStructs pins the generated policy
// environment records to the Go wire structs that encode GH_AW_WORK_QUEUE_POLICY.
func TestRuntimeSchemaPolicyEnvMatchesWireStructs(t *testing.T) {
	for name, wire := range map[string]reflect.Type{
		"PolicyEnv":    reflect.TypeFor[policyEnvWire](),
		"PolicyPool":   reflect.TypeFor[policyEnvPoolWire](),
		"PolicyIssues": reflect.TypeFor[IssuesEnv](),
	} {
		shape, err := wireshape.Infer(wire)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		record, ok := runtimeRecords[name]
		if !ok {
			t.Fatalf("runtime.tsp declares no record %s", name)
		}
		if !slices.Equal(shape.Required, record.Required) || !slices.Equal(shape.Optional, record.Optional) {
			t.Errorf("%s: wire struct %+v, runtime.tsp %+v", name, shape, record)
		}
	}
}
