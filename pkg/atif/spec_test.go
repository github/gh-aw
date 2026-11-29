//go:build !integration

package atif_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/github/gh-aw/pkg/atif"
)

// TestSpec_Constants_ATIFSchema validates the schema version and input bound
// documented in the README "Constants" table.
func TestSpec_Constants_ATIFSchema(t *testing.T) {
	tests := []struct {
		name     string
		actual   any
		expected any
	}{
		{name: "schema version", actual: atif.SchemaVersion, expected: "ATIF-v1.8"},
		{name: "maximum session bytes", actual: atif.MaxSessionBytes, expected: 64 * 1024 * 1024},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.expected, tt.actual, "%s must match the README specification", tt.name)
		})
	}
}

// TestSpec_Types_PublicTypes verifies that every struct documented in the
// README "Types" table is part of the public package surface.
func TestSpec_Types_PublicTypes(t *testing.T) {
	tests := []struct {
		name  string
		value any
	}{
		{name: "Trajectory", value: atif.Trajectory{}},
		{name: "Agent", value: atif.Agent{}},
		{name: "Step", value: atif.Step{}},
		{name: "ToolCall", value: atif.ToolCall{}},
		{name: "Observation", value: atif.Observation{}},
		{name: "ObservationResult", value: atif.ObservationResult{}},
		{name: "FinalMetrics", value: atif.FinalMetrics{}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, reflect.Struct, reflect.TypeOf(tt.value).Kind(), "%s must remain an exported struct as documented", tt.name)
		})
	}
}

// TestSpec_PublicAPI_ConvertRejectsInvalidInput validates the README contract
// that invalid unified-session JSONL is returned as an error.
func TestSpec_PublicAPI_ConvertRejectsInvalidInput(t *testing.T) {
	tests := []struct {
		name  string
		input string
	}{
		{name: "malformed JSON", input: "{"},
		{name: "non-object JSON", input: "[]\n"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := atif.Convert(context.Background(), strings.NewReader(tt.input))
			require.Error(t, err, "Convert should reject %s per the README error-handling contract", tt.name)
		})
	}
}

// TestSpec_PublicAPI_ConvertEnforcesInputLimit validates the documented 64 MiB
// bound without retaining the full input in memory.
func TestSpec_PublicAPI_ConvertEnforcesInputLimit(t *testing.T) {
	input := io.LimitReader(&repeatingReader{pattern: []byte(" \n")}, int64(atif.MaxSessionBytes)+1)

	_, err := atif.Convert(context.Background(), input)

	require.Error(t, err, "Convert should reject input exceeding the README's 64 MiB bound")
}

// TestSpec_PublicAPI_ConvertAndEncode exercises README / Usage Example using
// the compatibility fixtures documented under Dependencies. Parallel cases use
// independent streams and trajectories as required by Thread Safety.
// SPEC_AMBIGUITY: The README does not define the source JSONL schema or exact
// emitted subset; use its documented fixtures without inventing record formats.
func TestSpec_PublicAPI_ConvertAndEncode(t *testing.T) {
	t.Parallel()

	for _, name := range []string{"session", "partial"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			input, err := os.Open("testdata/" + name + ".jsonl")
			require.NoError(t, err, "the documented compatibility fixture should be readable")
			t.Cleanup(func() {
				assert.NoError(t, input.Close(), "the compatibility fixture should close successfully")
			})

			trajectory, err := atif.Convert(context.Background(), input)
			require.NoError(t, err, "the README usage example should convert a valid session stream")
			require.NotNil(t, trajectory, "successful conversion should produce a trajectory")
			assert.Equal(t, atif.SchemaVersion, trajectory.SchemaVersion, "conversion should emit the documented ATIF schema version")
			require.NoError(t, trajectory.Validate(), "a converted trajectory should satisfy emitted-subset validation")

			var output bytes.Buffer
			require.NoError(t, atif.Encode(&output, trajectory), "the README usage example should encode a valid converted trajectory")
			assert.True(t, json.Valid(output.Bytes()), "Encode should emit valid JSON")
			assert.True(t, bytes.HasSuffix(output.Bytes(), []byte("\n")), "Encode should append a trailing newline")
			assert.Contains(t, string(bytes.TrimSpace(output.Bytes())), "\n", "Encode should format the trajectory across lines")

			expected, err := json.Marshal(trajectory)
			require.NoError(t, err, "the converted trajectory should be JSON-serializable")
			assert.JSONEq(t, string(expected), output.String(), "Encode should preserve the converted trajectory in formatted JSON")
		})
	}
}

// TestSpec_PublicAPI_ValidateSameStepReferences checks README / Overview and
// Public API: an observation may reference a tool call in its own step, but a
// call elsewhere in the trajectory does not satisfy that reference.
func TestSpec_PublicAPI_ValidateSameStepReferences(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name    string
		wantErr bool
	}{
		{name: "same step"},
		{name: "unknown tool call", wantErr: true},
		{name: "different step", wantErr: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			input, err := os.Open("testdata/session.jsonl")
			require.NoError(t, err, "the documented compatibility fixture should be readable")
			t.Cleanup(func() {
				assert.NoError(t, input.Close(), "the compatibility fixture should close successfully")
			})
			trajectory, err := atif.Convert(context.Background(), input)
			require.NoError(t, err, "the fixture should provide a valid trajectory for reference validation")
			require.NoError(t, trajectory.Validate(), "the fixture should validate before testing its references")

			sourceStep, sourceResult := -1, -1
			for i, step := range trajectory.Steps {
				if step.Observation == nil {
					continue
				}
				for j, result := range step.Observation.Results {
					if result.SourceCallID != "" {
						sourceStep, sourceResult = i, j
						break
					}
				}
				if sourceStep >= 0 {
					break
				}
			}
			require.GreaterOrEqual(t, sourceStep, 0, "the session fixture should contain an observation referencing a tool call")

			switch tt.name {
			case "unknown tool call":
				// Empty tool-call lists ensure the original reference cannot
				// resolve, without assuming any undocumented ID syntax.
				for i := range trajectory.Steps {
					trajectory.Steps[i].ToolCalls = nil
				}
			case "different step":
				destinationStep := -1
				for i, step := range trajectory.Steps {
					if i != sourceStep &&
						step.Source == trajectory.Steps[sourceStep].Source &&
						len(step.ToolCalls) == 0 && step.Observation == nil {
						destinationStep = i
						break
					}
				}
				require.GreaterOrEqual(t, destinationStep, 0, "the session fixture should provide another step of the same source without tool activity")
				trajectory.Steps[destinationStep].Observation = &atif.Observation{
					Results: []atif.ObservationResult{
						trajectory.Steps[sourceStep].Observation.Results[sourceResult],
					},
				}
			}

			err = trajectory.Validate()
			if tt.wantErr {
				assert.Error(t, err, "an observation referencing a tool call outside its own step should fail validation")
			} else {
				assert.NoError(t, err, "an observation referencing a tool call in its own step should validate")
			}
		})
	}
}

// TestSpec_PublicAPI_ValidateRejectsInvalidTrajectory validates the README
// contract that invalid trajectories are reported as errors.
func TestSpec_PublicAPI_ValidateRejectsInvalidTrajectory(t *testing.T) {
	tests := []struct {
		name       string
		trajectory *atif.Trajectory
	}{
		{name: "empty trajectory", trajectory: &atif.Trajectory{}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Error(t, tt.trajectory.Validate(), "%s should fail README-specified trajectory validation", tt.name)
		})
	}
}

// TestSpec_PublicAPI_EncodeValidatesBeforeWriting validates the README contract
// that Encode rejects an invalid trajectory instead of silently emitting it.
func TestSpec_PublicAPI_EncodeValidatesBeforeWriting(t *testing.T) {
	tests := []struct {
		name       string
		trajectory *atif.Trajectory
	}{
		{name: "empty trajectory", trajectory: &atif.Trajectory{}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var output bytes.Buffer
			err := atif.Encode(&output, tt.trajectory)
			require.Error(t, err, "Encode should reject %s", tt.name)
			assert.Empty(t, output.Bytes(), "Encode should not emit an invalid trajectory for %s", tt.name)
		})
	}
}
