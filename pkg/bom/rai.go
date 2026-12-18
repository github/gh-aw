package bom

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
)

const (
	RAIRecordVersion = 1
	RAIPropertyName  = "gh-aw:rai-assessment"
)

type RAIState string

const (
	RAIStateResolved      RAIState = "resolved"
	RAIStateUnresolved    RAIState = "unresolved"
	RAIStateDisabled      RAIState = "disabled"
	RAIStateNotApplicable RAIState = "not_applicable"
)

type RAISetting struct {
	State RAIState `json:"state"`
	Value string   `json:"value,omitempty"`
}

type RAISafeOutput struct {
	Type         string      `json:"type"`
	State        RAIState    `json:"state"`
	Staging      RAISetting  `json:"staging"`
	LocalStaging *RAISetting `json:"local_staging,omitempty"`
}

type RAISafeOutputs struct {
	State         RAIState        `json:"state"`
	GlobalStaging RAISetting      `json:"global_staging"`
	Outputs       []RAISafeOutput `json:"outputs,omitempty"`
}

type RAIThreatDetection struct {
	State     RAIState   `json:"state"`
	Mode      RAISetting `json:"mode"`
	Reference RAISetting `json:"reference"`
}

type RAISandbox struct {
	State            RAIState   `json:"state"`
	Selected         RAISetting `json:"selected"`
	AgentRuntime     RAISetting `json:"agent_runtime"`
	Network          RAISetting `json:"network"`
	ToolRestrictions RAISetting `json:"tool_restrictions"`
	Firewall         RAISetting `json:"firewall"`
}

type RAISBOMLink struct {
	State  RAIState `json:"state"`
	Ref    string   `json:"ref,omitempty"`
	SHA256 string   `json:"sha256,omitempty"`
}

// RAIAssessment maps compile-time configuration evidence to Standard goals.
type RAIAssessment struct {
	Standard    string                 `json:"standard"`
	StandardURL string                 `json:"standard_url"`
	Scope       string                 `json:"scope"`
	Disclaimer  string                 `json:"disclaimer"`
	Findings    []RAIAssessmentFinding `json:"findings"`
}

type RAIAssessmentFinding struct {
	ID          string   `json:"id"`
	Principle   string   `json:"principle"`
	Goal        string   `json:"goal"`
	Status      string   `json:"status"`
	Evidence    []string `json:"evidence"`
	Limitations string   `json:"limitations"`
	NextStep    string   `json:"next_step"`
}

type RAIRecord struct {
	Version         int                `json:"version"`
	Phase           string             `json:"phase"`
	SafeOutputs     RAISafeOutputs     `json:"safe_outputs"`
	ThreatDetection RAIThreatDetection `json:"threat_detection"`
	Sandbox         RAISandbox         `json:"sandbox"`
	Assessment      *RAIAssessment     `json:"assessment,omitempty"`
	SBOM            *RAISBOMLink       `json:"sbom,omitempty"`
}

func (r RAIRecord) Validate() error {
	if r.Version != RAIRecordVersion {
		return fmt.Errorf("unsupported RAI record version %d", r.Version)
	}
	if r.Phase != "compile_assessment" && r.Phase != "runtime_posture" {
		return errors.New("invalid RAI record phase")
	}
	if r.Assessment != nil {
		if r.Phase != "compile_assessment" {
			return errors.New("runtime RAI records must not include compile-time findings")
		}
		if err := r.Assessment.validate(); err != nil {
			return fmt.Errorf("assessment: %w", err)
		}
	}
	if err := validateRAIState(r.SafeOutputs.State); err != nil {
		return fmt.Errorf("safe_outputs: %w", err)
	}
	if err := validateRAISetting(r.SafeOutputs.GlobalStaging); err != nil {
		return fmt.Errorf("safe_outputs.global_staging: %w", err)
	}
	seen := make(map[string]bool, len(r.SafeOutputs.Outputs))
	for _, output := range r.SafeOutputs.Outputs {
		if output.Type == "" || seen[output.Type] {
			return errors.New("RAI safe output types must be nonempty and unique")
		}
		if strings.Contains(output.Type, "${{") || strings.Contains(output.Type, "}}") || strings.ContainsAny(output.Type, "\r\n") {
			return errors.New("RAI safe output types must not contain expressions or line breaks")
		}
		seen[output.Type] = true
		if err := validateRAIState(output.State); err != nil {
			return fmt.Errorf("safe_outputs.%s: %w", output.Type, err)
		}
		if err := validateRAISetting(output.Staging); err != nil {
			return fmt.Errorf("safe_outputs.%s.staging: %w", output.Type, err)
		}
		if output.Staging.State == RAIStateResolved && output.Staging.Value != "staged" && output.Staging.Value != "direct" {
			return fmt.Errorf("safe_outputs.%s.staging has an invalid value", output.Type)
		}
		if output.LocalStaging != nil {
			if err := validateRAISetting(*output.LocalStaging); err != nil {
				return fmt.Errorf("safe_outputs.%s.local_staging: %w", output.Type, err)
			}
			if output.LocalStaging.State == RAIStateResolved && output.LocalStaging.Value != "staged" && output.LocalStaging.Value != "direct" {
				return fmt.Errorf("safe_outputs.%s.local_staging has an invalid value", output.Type)
			}
		}
	}
	for name, control := range map[string]RAIState{
		"threat_detection": r.ThreatDetection.State,
		"sandbox":          r.Sandbox.State,
	} {
		if err := validateRAIState(control); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	for name, setting := range map[string]RAISetting{
		"threat_detection.mode":      r.ThreatDetection.Mode,
		"threat_detection.reference": r.ThreatDetection.Reference,
		"sandbox.selected":           r.Sandbox.Selected,
		"sandbox.agent_runtime":      r.Sandbox.AgentRuntime,
		"sandbox.network":            r.Sandbox.Network,
		"sandbox.tool_restrictions":  r.Sandbox.ToolRestrictions,
		"sandbox.firewall":           r.Sandbox.Firewall,
	} {
		if err := validateRAISetting(setting); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	settings := map[string]RAISetting{
		"threat_detection.mode":      r.ThreatDetection.Mode,
		"threat_detection.reference": r.ThreatDetection.Reference,
		"sandbox.selected":           r.Sandbox.Selected,
		"sandbox.agent_runtime":      r.Sandbox.AgentRuntime,
		"sandbox.network":            r.Sandbox.Network,
		"sandbox.tool_restrictions":  r.Sandbox.ToolRestrictions,
		"sandbox.firewall":           r.Sandbox.Firewall,
	}
	for name, allowed := range map[string][]string{
		"threat_detection.mode":      {"engine", "custom_steps"},
		"threat_detection.reference": {"gh-aw:threat-detection"},
		"sandbox.selected":           {"awf"},
		"sandbox.agent_runtime":      {"docker", "docker-sudo-iptables", "cloud-hypervisor", "nvx"},
		"sandbox.network":            {"allowlist", "blocklist", "allowlist_and_blocklist", "deny_all"},
		"sandbox.tool_restrictions":  {"github_allowlist"},
		"sandbox.firewall":           {"enabled", "disabled"},
	} {
		if err := validateRAIEnumSetting(name, settings[name], allowed); err != nil {
			return err
		}
	}
	if r.SBOM != nil {
		if r.Phase != "runtime_posture" {
			return errors.New("compile-time RAI records must not link to an SBOM")
		}
		if err := validateRAIState(r.SBOM.State); err != nil {
			return fmt.Errorf("sbom: %w", err)
		}
		if r.SBOM.State == RAIStateResolved {
			decoded, err := hex.DecodeString(r.SBOM.SHA256)
			if !bomLinkPattern.MatchString(r.SBOM.Ref) || err != nil || len(decoded) != 32 || r.SBOM.SHA256 != strings.ToLower(r.SBOM.SHA256) {
				return errors.New("resolved RAI SBOM link requires a reference and SHA-256")
			}
		} else if r.SBOM.Ref != "" || r.SBOM.SHA256 != "" {
			return errors.New("unresolved RAI SBOM link must omit its values")
		}
	} else if r.Phase == "runtime_posture" {
		return errors.New("runtime RAI records require an SBOM link state")
	}
	return nil
}

func (a RAIAssessment) validate() error {
	if a.Standard == "" || a.StandardURL == "" || a.Scope == "" || a.Disclaimer == "" || len(a.Findings) == 0 {
		return errors.New("RAI assessment requires a standard, URL, scope, disclaimer, and findings")
	}
	seen := make(map[string]bool, len(a.Findings))
	for _, finding := range a.Findings {
		if finding.ID == "" || seen[finding.ID] {
			return errors.New("RAI assessment finding IDs must be nonempty and unique")
		}
		seen[finding.ID] = true
		if finding.Principle == "" || finding.Goal == "" || len(finding.Evidence) == 0 || finding.Limitations == "" || finding.NextStep == "" {
			return fmt.Errorf("RAI finding %q requires a principle, goal, evidence, limitations, and next step", finding.ID)
		}
		if finding.Status != "needs_review" && (finding.Status != "present" || finding.ID != "accountability-human-oversight") {
			return fmt.Errorf("RAI finding %q has an invalid status", finding.ID)
		}
	}
	return nil
}

func validateRAISetting(setting RAISetting) error {
	if err := validateRAIState(setting.State); err != nil {
		return err
	}
	if setting.State == RAIStateResolved {
		if setting.Value == "" {
			return errors.New("resolved RAI setting requires a value")
		}
	} else if setting.Value != "" {
		return errors.New("unresolved RAI setting must omit its value")
	}
	return nil
}

func validateRAIEnumSetting(name string, setting RAISetting, allowed []string) error {
	if setting.State != RAIStateResolved {
		return nil
	}
	if slices.Contains(allowed, setting.Value) {
		return nil
	}
	return fmt.Errorf("%s has an unsupported value", name)
}

func validateRAIState(state RAIState) error {
	switch state {
	case RAIStateResolved, RAIStateUnresolved, RAIStateDisabled, RAIStateNotApplicable:
		return nil
	default:
		return fmt.Errorf("invalid RAI state %q", state)
	}
}

func RAIRecordFromSBOM(data []byte) (*RAIRecord, error) {
	if err := Validate(data); err != nil {
		return nil, err
	}
	var document struct {
		Metadata struct {
			Properties []struct {
				Name  string `json:"name"`
				Value string `json:"value"`
			} `json:"properties"`
		} `json:"metadata"`
	}
	if err := json.Unmarshal(data, &document); err != nil {
		return nil, err
	}
	var record *RAIRecord
	for _, property := range document.Metadata.Properties {
		if property.Name != RAIPropertyName {
			continue
		}
		if record != nil {
			return nil, errors.New("duplicate RAI SBOM record")
		}
		var parsed RAIRecord
		if err := json.Unmarshal([]byte(property.Value), &parsed); err != nil {
			return nil, fmt.Errorf("decode RAI SBOM record: %w", err)
		}
		if err := parsed.Validate(); err != nil {
			return nil, fmt.Errorf("validate RAI SBOM record: %w", err)
		}
		if parsed.Phase != "compile_assessment" {
			return nil, errors.New("CycloneDX SBOM RAI record must have phase compile_assessment")
		}
		record = &parsed
	}
	return record, nil
}
