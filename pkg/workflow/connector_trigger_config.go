package workflow

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/github/gh-aw/pkg/connectors"
	"github.com/github/gh-aw/pkg/console"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/parser"
)

var connectorTriggerConfigLog = logger.New("workflow:connector_trigger_config")

const (
	// ConnectorRemediationKind distinguishes remediation payloads from lock
	// metadata that shares the gh-aw-metadata header format.
	ConnectorRemediationKind = "connector-trigger-remediation"
	// ConnectorRemediationSchemaVersion versions the remediation payload.
	ConnectorRemediationSchemaVersion = "v1"
	// ConnectorTriggerConfigRuleID identifies trigger configuration schema failures.
	ConnectorTriggerConfigRuleID = "connector-trigger-config"

	connectorDiagnosticPrefix = "GHAW-CTC-"
)

var connectorRemediationHeaderPattern = regexp.MustCompile(`(?m)^\s*#\s*gh-aw-metadata:\s*(\{.+\})\s*$`)

// ConnectorRemediationConnector identifies the connector whose schema failed.
type ConnectorRemediationConnector struct {
	Alias      string `json:"alias"`
	ID         string `json:"id"`
	APIVersion string `json:"api_version,omitempty"`
	// Digest content-addresses the declared connector spec, standing in for a
	// version because connector declarations carry no version field.
	Digest string `json:"digest,omitempty"`
}

// ConnectorRemediationFailure is one schema violation. It never includes the
// offending configuration value.
type ConnectorRemediationFailure struct {
	ID         string   `json:"id"`
	Path       string   `json:"path"`
	Line       int      `json:"line,omitempty"`
	Column     int      `json:"column,omitempty"`
	Keyword    string   `json:"keyword"`
	SchemaPath string   `json:"schema_path"`
	Message    string   `json:"message"`
	Properties []string `json:"properties,omitempty"`
}

// ConnectorRemediationMetadata is the machine-readable payload emitted as a
// "# gh-aw-metadata:" header when a trigger configuration fails its schema.
type ConnectorRemediationMetadata struct {
	SchemaVersion   string                        `json:"schema_version"`
	Kind            string                        `json:"kind"`
	CompilerVersion string                        `json:"compiler_version,omitempty"`
	Workflow        string                        `json:"workflow,omitempty"`
	Connector       ConnectorRemediationConnector `json:"connector"`
	Trigger         string                        `json:"trigger"`
	Path            string                        `json:"path"`
	Failures        []ConnectorRemediationFailure `json:"failures"`
	Remediation     string                        `json:"remediation,omitempty"`
}

// ConnectorTriggerConfigError reports connector trigger configurations that
// fail their connector-provided configSchema. Remediation text is data: it is
// printed and recorded, never executed.
type ConnectorTriggerConfigError struct {
	File     string
	Triggers []ConnectorRemediationMetadata
}

func (e *ConnectorTriggerConfigError) Error() string {
	var output strings.Builder
	for _, trigger := range e.Triggers {
		// Source context is deliberately omitted: it would echo configuration values.
		line, column := 0, 0
		for _, failure := range trigger.Failures {
			if failure.Line > 0 && (line == 0 || failure.Line < line || failure.Line == line && failure.Column < column) {
				line, column = failure.Line, failure.Column
			}
		}
		var message strings.Builder
		fmt.Fprintf(&message, "connector %q trigger %q configuration does not match the connector's configSchema:", trigger.Connector.Alias, trigger.Trigger)
		for _, failure := range trigger.Failures {
			fmt.Fprintf(&message, "\n  %s", failure.Path)
			if failure.Line > 0 {
				fmt.Fprintf(&message, " (line %d, col %d)", failure.Line, failure.Column)
			}
			fmt.Fprintf(&message, ": %s [%s %s; %s]", failure.Message, failure.Keyword, failure.SchemaPath, failure.ID)
		}
		output.WriteString(strings.TrimRight(console.FormatErrorStderr(console.CompilerError{
			Position: console.ErrorPosition{File: e.File, Line: line, Column: column},
			Type:     "error",
			Message:  message.String(),
		}), "\n"))
		output.WriteString("\n")
	}
	output.WriteString(RenderConnectorRemediation(e.Triggers))
	return output.String()
}

// RenderConnectorRemediation prints each connector-provided remediation prompt
// once per connector trigger, followed by one "# gh-aw-metadata:" header per
// payload so downstream tooling can mine the compiler output.
func RenderConnectorRemediation(payloads []ConnectorRemediationMetadata) string {
	var output strings.Builder
	printed := map[string]bool{}
	for _, payload := range payloads {
		key := payload.Connector.ID + "\x00" + payload.Trigger
		if payload.Remediation == "" || printed[key] {
			continue
		}
		printed[key] = true
		fmt.Fprintf(&output, "Remediation for connector %q trigger %q:\n", payload.Connector.Alias, payload.Trigger)
		for promptLine := range strings.SplitSeq(strings.TrimRight(payload.Remediation, "\n"), "\n") {
			output.WriteString("  " + promptLine + "\n")
		}
	}
	for _, payload := range payloads {
		output.WriteString(payload.Header() + "\n")
	}
	return output.String()
}

// Header renders the payload in the "# gh-aw-metadata:" comment-header format.
func (m ConnectorRemediationMetadata) Header() string {
	data, err := json.Marshal(m)
	if err != nil {
		return ""
	}
	return "# gh-aw-metadata: " + string(data)
}

// ExtractConnectorRemediationMetadata mines remediation payloads from compiler
// output or any log containing "# gh-aw-metadata:" headers. Lock metadata and
// other header kinds are ignored.
func ExtractConnectorRemediationMetadata(content string) ([]ConnectorRemediationMetadata, error) {
	var payloads []ConnectorRemediationMetadata
	for _, match := range connectorRemediationHeaderPattern.FindAllStringSubmatch(content, -1) {
		var probe struct {
			Kind string `json:"kind"`
		}
		if json.Unmarshal([]byte(match[1]), &probe) != nil || probe.Kind != ConnectorRemediationKind {
			continue
		}
		var payload ConnectorRemediationMetadata
		if err := json.Unmarshal([]byte(match[1]), &payload); err != nil {
			return nil, fmt.Errorf("invalid connector remediation metadata: %w", err)
		}
		payloads = append(payloads, payload)
	}
	return payloads, nil
}

// connectorTriggerConfigFailure validates a selected trigger subtree against
// the trigger's configSchema. sitePath is the frontmatter path of the subtree.
func connectorTriggerConfigFailure(alias string, spec connectors.ConnectorSpec, name string, value any, sitePath []string) (*ConnectorRemediationMetadata, error) {
	trigger, exists := spec.Triggers[name]
	if !exists || trigger.ConfigSchema == nil {
		return nil, nil
	}
	violations, err := trigger.ValidateConfig(value)
	if err != nil {
		return nil, fmt.Errorf("connector %q trigger %q: %w", alias, name, err)
	}
	if len(violations) == 0 {
		return nil, nil
	}
	connectorTriggerConfigLog.Printf("Trigger config rejected: alias=%s trigger=%s violations=%d", alias, name, len(violations))
	payload := &ConnectorRemediationMetadata{
		SchemaVersion:   ConnectorRemediationSchemaVersion,
		Kind:            ConnectorRemediationKind,
		CompilerVersion: GetVersion(),
		Connector: ConnectorRemediationConnector{
			Alias: alias, ID: spec.ID, APIVersion: spec.APIVersion, Digest: connectorSpecDigest(spec),
		},
		Trigger:     name,
		Path:        jsonPointer(sitePath),
		Remediation: trigger.Remediation,
	}
	for _, violation := range violations {
		payload.Failures = append(payload.Failures, ConnectorRemediationFailure{
			ID:         connectorDiagnosticID(spec.ID, name, violation),
			Path:       jsonPointer(append(append([]string{}, sitePath...), violation.Path...)),
			Keyword:    violation.Keyword,
			SchemaPath: violation.SchemaPath,
			Message:    violation.Message,
			Properties: violation.Properties,
		})
	}
	return payload, nil
}

// connectorDiagnosticID is stable across attempts: it excludes YAML positions
// and selection syntax so the same defect mines to the same identifier.
func connectorDiagnosticID(connectorID, trigger string, violation connectors.ConfigViolation) string {
	sum := sha256.Sum256([]byte(strings.Join([]string{connectorID, trigger, jsonPointer(violation.Path), violation.SchemaPath}, "\x00")))
	return connectorDiagnosticPrefix + strings.ToUpper(hex.EncodeToString(sum[:])[:12])
}

func connectorSpecDigest(spec connectors.ConnectorSpec) string {
	data, err := json.Marshal(spec)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func jsonPointer(segments []string) string {
	var pointer strings.Builder
	for _, segment := range segments {
		pointer.WriteString("/")
		pointer.WriteString(strings.NewReplacer("~", "~0", "/", "~1").Replace(segment))
	}
	return pointer.String()
}

// accumulateConnectorTriggerConfigError merges schema failures so every
// rejected trigger is reported in one pass; other errors are returned as is.
func accumulateConnectorTriggerConfigError(accumulated **ConnectorTriggerConfigError, err error) error {
	var configErr *ConnectorTriggerConfigError
	if !errors.As(err, &configErr) {
		return err
	}
	if *accumulated == nil {
		*accumulated = &ConnectorTriggerConfigError{}
	}
	(*accumulated).Triggers = append((*accumulated).Triggers, configErr.Triggers...)
	return nil
}

func connectorTriggerConfigResult(accumulated *ConnectorTriggerConfigError) error {
	if accumulated == nil {
		return nil
	}
	return accumulated
}

// locateConnectorTriggerConfigError attaches file and YAML positions. Paths
// are located against the original frontmatter text, which still contains the
// selection keys that connector normalization consumes.
func locateConnectorTriggerConfigError(err error, path string, result *parser.FrontmatterResult, content string) {
	var configErr *ConnectorTriggerConfigError
	if !errors.As(err, &configErr) {
		return
	}
	configErr.File = path
	workflowName := filepath.Base(path)
	frontmatterYAML := ""
	start := 0
	if result != nil {
		frontmatterYAML = strings.Join(result.FrontmatterLines, "\n")
		start = result.FrontmatterStart
	}
	for index := range configErr.Triggers {
		trigger := &configErr.Triggers[index]
		if path != "" {
			trigger.Workflow = workflowName
		}
		if frontmatterYAML == "" || start <= 0 {
			continue
		}
		for failureIndex := range trigger.Failures {
			failure := &trigger.Failures[failureIndex]
			location := locateConnectorFailure(frontmatterYAML, trigger.Path, *failure)
			if location.Found {
				failure.Line = location.Line + start - 1
				failure.Column = location.Column
			}
		}
	}
}

func locateConnectorFailure(frontmatterYAML, sitePath string, failure ConnectorRemediationFailure) parser.JSONPathLocation {
	candidates := []string{}
	if len(failure.Properties) != 0 {
		candidates = append(candidates, failure.Path+jsonPointer(failure.Properties[:1]))
	}
	candidates = append(candidates, failure.Path, sitePath)
	for _, candidate := range candidates {
		if location := parser.LocateJSONPathInYAML(frontmatterYAML, candidate); location.Found {
			return location
		}
	}
	return parser.JSONPathLocation{}
}

// ConnectorRemediationPayloads returns remediation metadata carried by err.
func ConnectorRemediationPayloads(err error) []ConnectorRemediationMetadata {
	var configErr *ConnectorTriggerConfigError
	if !errors.As(err, &configErr) {
		return nil
	}
	return configErr.Triggers
}
