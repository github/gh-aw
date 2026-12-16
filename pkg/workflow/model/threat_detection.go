package model

import (
	"encoding/json"
)

// UnmarshalJSON supports string/array/object forms for
// safe-outputs.threat-detection.runs-on while storing a normalized runs-on YAML
// snippet for downstream rendering.
func (c *ThreatDetectionConfig) UnmarshalJSON(data []byte) error {
	type alias ThreatDetectionConfig
	aux := &struct {
		RunsOn any `json:"runs-on,omitempty"`
		*alias
	}{
		alias: (*alias)(c),
	}

	if err := json.Unmarshal(data, aux); err != nil {
		runsOnUnmarshalLog.Printf("Failed to unmarshal ThreatDetectionConfig: %v", err)
		return err
	}

	c.RunsOn = RenderRunsOnSnippet(aux.RunsOn)
	runsOnUnmarshalLog.Printf("Unmarshaled ThreatDetectionConfig with runs-on snippet (%d bytes)", len(c.RunsOn))
	return nil
}

// ThreatDetectionConfig holds configuration for threat detection in agent output
type ThreatDetectionConfig struct {
	NpmLockfilePackages []string      `yaml:"npm-lockfile-packages,omitempty"`
	Prompt              string        `yaml:"prompt,omitempty"`            // Additional custom prompt instructions to append
	Steps               []any         `yaml:"steps,omitempty"`             // Array of extra job steps to run before engine execution
	PostSteps           []any         `yaml:"post-steps,omitempty"`        // Array of extra job steps to run after engine execution
	EngineTimeout       *string       `yaml:"engine-timeout,omitempty"`    // Per-attempt wall-clock timeout passed to threat-detect (--engine-timeout)
	MaxTurns            *int          `yaml:"max-turns,omitempty"`         // Detector-only max turns override passed to threat-detect (--max-turns)
	Retries             *int          `yaml:"retries,omitempty"`           // Detector-only retries override passed to threat-detect (--retries)
	MaxAICredits        int64         `yaml:"max-ai-credits,omitempty"`    // Maximum AI credits budget for threat-detection engine execution
	Model               string        `yaml:"model,omitempty"`             // Model override for threat detection engine execution
	CACert              string        `yaml:"ca-cert,omitempty"`           // Host CA certificate path override (inherits the agent path for matching engines)
	DisableCACert       bool          `yaml:"-"`                           // Explicitly disable inheriting sandbox.agent.ca-cert
	EngineConfig        *EngineConfig `yaml:"engine-config,omitempty"`     // Extended engine configuration for threat detection
	EngineDisabled      bool          `yaml:"-"`                           // Internal flag: true when engine is explicitly set to false
	RunsOn              string        `yaml:"runs-on,omitempty"`           // Runner override for the detection job
	Environment         string        `yaml:"environment,omitempty"`       // GitHub Actions environment override for the detection job (defaults to top-level environment when OIDC is used)
	ContinueOnError     *bool         `yaml:"continue-on-error,omitempty"` // When true (default), detection failures produce warnings instead of blocking safe outputs
	ReportAsIssue       *bool         `yaml:"report-as-issue,omitempty"`   // When true (default), detection warnings/failures create/update the "[aw] Detection Runs" tracking issue
	EnabledExpr         *string       `yaml:"-"`                           // Expression form of the enabled flag, e.g. "${{ inputs.enable-threat-detection }}"
	ContinueOnErrorExpr *string       `yaml:"-"`                           // Expression form of continue-on-error, e.g. "${{ inputs.coe }}"

	// Authored override keys distinguish omitted settings from explicit false/empty values.
	EngineFields map[string]any `json:"-" yaml:"-"`
}

// IsContinueOnError reports whether detection failures should produce warnings instead of errors.
// Defaults to true (continue) when not explicitly set.
// Note: when ContinueOnErrorExpr is set, the value is determined at runtime; this method returns
// true as a safe compile-time default (matches the default behaviour).
func (td *ThreatDetectionConfig) IsContinueOnError() bool {
	return td.ContinueOnError == nil || *td.ContinueOnError
}

// IsReportAsIssueEnabled reports whether detection warnings/failures should create
// or update the "[aw] Detection Runs" tracking issue. Defaults to true (enabled)
// when not explicitly set, preserving existing behaviour.
func (td *ThreatDetectionConfig) IsReportAsIssueEnabled() bool {
	return td == nil || td.ReportAsIssue == nil || *td.ReportAsIssue
}

// HasRunnableDetection reports whether this config will produce a detection job
// that actually executes. Returns false when the engine is disabled and no
// custom steps are configured, since the job would have nothing to run.
// When EnabledExpr is set, detection is conditionally enabled at runtime so we always
// compile the detection job.
func (td *ThreatDetectionConfig) HasRunnableDetection() bool {
	if td.EnabledExpr != nil {
		return true
	}
	return !td.EngineDisabled || len(td.Steps) > 0 || len(td.PostSteps) > 0
}

// IsConditional reports whether detection is expression-controlled (enabled/disabled at runtime).
// When true the detection job is always compiled but its if: condition includes the caller
// expression so GitHub Actions evaluates it at runtime.
func (td *ThreatDetectionConfig) IsConditional() bool {
	return td.EnabledExpr != nil
}
