package workflow

import (
	"strings"
	"testing"
)

// These tests guard against randomized map iteration changing which invalid
// entry is reported. Each case has two invalid entries; the error must always
// name the first one in sorted key order.

func TestNormalizeWorkflowEnvReferencesReportsFirstKeyDeterministically(t *testing.T) {
	for range 50 {
		env := map[string]any{
			"B": "${{ env.B }}",
			"A": "${{ env.A }}",
		}
		err := normalizeWorkflowEnvReferences(env)
		if err == nil {
			t.Fatal("expected a recursive reference error, got nil")
		}
		if !strings.Contains(err.Error(), `"A"`) {
			t.Fatalf("expected the error to name the first sorted key %q, got: %v", "A", err)
		}
	}
}

func TestExtractCustomJobServicesReportsFirstServiceDeterministically(t *testing.T) {
	for range 50 {
		job := &Job{}
		configMap := map[string]any{
			"services": map[string]any{
				"db":    map[string]any{"image": "${{ github.event.issue.body }}"},
				"cache": map[string]any{"image": "${{ github.event.issue.title }}"},
			},
		}
		err := extractCustomJobServices(job, "build", configMap)
		if err == nil {
			t.Fatal("expected an untrusted-context error, got nil")
		}
		if !strings.Contains(err.Error(), "jobs.build.services.cache") {
			t.Fatalf("expected the error to name the first sorted service %q, got: %v", "cache", err)
		}
	}
}
