package workflow

import "testing"

// TestExtractSafeOutputsConfig_UseSamplesDisablesThreatDetection verifies
// that --use-samples force-disables threat detection so the deterministic
// replay isn't perturbed by an LLM-backed detection job.
func TestExtractSafeOutputsConfig_UseSamplesDisablesThreatDetection(t *testing.T) {
	frontmatter := map[string]any{
		"safe-outputs": map[string]any{
			"create-issue": map[string]any{
				"samples": []any{
					map[string]any{"title": "x", "body": "y"},
				},
			},
		},
	}

	t.Run("default mode applies threat-detection", func(t *testing.T) {
		c := NewCompiler()
		cfg := c.extractSafeOutputsConfig(frontmatter)
		if cfg == nil {
			t.Fatal("expected non-nil SafeOutputsConfig")
		}
		if cfg.ThreatDetection == nil {
			t.Fatal("expected default threat-detection to be applied in default mode")
		}
	})

	t.Run("use-samples preserves parsed threat-detection and suppresses it at compile time (default)", func(t *testing.T) {
		c := NewFileCompiler(CompilerOptions{UseSamples: true})
		cfg := c.extractSafeOutputsConfig(frontmatter)
		if cfg == nil {
			t.Fatal("expected non-nil SafeOutputsConfig")
		}
		if cfg.ThreatDetection == nil {
			t.Fatal("expected parse-time extraction to preserve authored threat-detection")
		}
		data := &WorkflowData{SafeOutputs: cfg}
		compiled, err := bindWorkflow(c.standaloneSteps(), data, "", policyBinding)
		if err != nil {
			t.Fatal(err)
		}
		if compiled.SafeOutputs.ThreatDetection != nil {
			t.Fatal("expected threat-detection to be force-disabled on the compile copy under --use-samples")
		}
		if data.SafeOutputs.ThreatDetection == nil {
			t.Fatal("expected caller-owned SafeOutputs.ThreatDetection to remain intact")
		}
	})

	t.Run("use-samples preserves parsed threat-detection and suppresses it at compile time (explicit true)", func(t *testing.T) {
		fm := map[string]any{
			"safe-outputs": map[string]any{
				"threat-detection": true,
				"create-issue": map[string]any{
					"samples": []any{
						map[string]any{"title": "x", "body": "y"},
					},
				},
			},
		}
		c := NewFileCompiler(CompilerOptions{UseSamples: true})
		cfg := c.extractSafeOutputsConfig(fm)
		if cfg == nil {
			t.Fatal("expected non-nil SafeOutputsConfig")
		}
		if cfg.ThreatDetection == nil {
			t.Fatal("expected parse-time extraction to preserve explicit threat-detection")
		}
		data := &WorkflowData{SafeOutputs: cfg}
		compiled, err := bindWorkflow(c.standaloneSteps(), data, "", policyBinding)
		if err != nil {
			t.Fatal(err)
		}
		if compiled.SafeOutputs.ThreatDetection != nil {
			t.Fatal("expected explicit threat-detection: true to be force-disabled on the compile copy under --use-samples")
		}
		if data.SafeOutputs.ThreatDetection == nil {
			t.Fatal("expected caller-owned SafeOutputs.ThreatDetection to remain intact")
		}
	})
}

// TestSamplesFeatureFlagEnablesReplay verifies that the per-workflow
// `features: samples: true` opt-in behaves like the hidden --use-samples flag.
func TestSamplesFeatureFlagEnablesReplay(t *testing.T) {
	c := NewCompiler()
	data, err := c.ParseWorkflowString(`---
on: workflow_dispatch
features:
  samples: true
safe-outputs:
  create-issue:
    samples:
      - title: x
        body: y
---

Replay sample outputs.
`, "samples-feature.md")
	if err != nil {
		t.Fatalf("ParseWorkflowString failed: %v", err)
	}
	if !data.WorkflowPolicy.SamplesEnabled() {
		t.Fatal("expected features.samples: true to enable samples replay")
	}
	if data.SafeOutputs == nil {
		t.Fatal("expected non-nil SafeOutputsConfig")
	}
	if data.SafeOutputs.ThreatDetection != nil {
		t.Fatal("expected threat-detection to be force-disabled under features.samples: true")
	}

	disabledPolicy, err := resolveWorkflowPolicy(map[string]any{"features": map[string]any{"samples": false}}, nil)
	if err != nil || disabledPolicy.SamplesEnabled() {
		t.Fatalf("expected features.samples: false to leave samples replay disabled (useSamples=%v, err=%v)", disabledPolicy.SamplesEnabled(), err)
	}
	emptyPolicy, err := resolveWorkflowPolicy(map[string]any{}, nil)
	if err != nil || emptyPolicy.SamplesEnabled() {
		t.Fatalf("expected missing features.samples to leave samples replay disabled (useSamples=%v, err=%v)", emptyPolicy.SamplesEnabled(), err)
	}
}
