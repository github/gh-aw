package workflow

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/bom"
	"github.com/github/gh-aw/pkg/workflow/model"
)

const sbomEntryHeader = "# gh-aw-sbom-entry: "
const raiAssessmentHeader = "# gh-aw-rai-assessment: "

// WithSBOMMetadata records allowlisted effective compiler dependencies only when
// SBOM export is requested. No environment, headers, or arbitrary arguments are
// copied. The resulting exact lock is sufficient for historical regeneration.
func WithSBOMMetadata(lock []byte, data *WorkflowData, result *CompileResult) ([]byte, error) {
	if data == nil && result == nil {
		return lock, nil
	}
	input := bom.Input{}
	if data != nil {
		input.RAI = compileRAIRecord(data)
		for _, spec := range data.Document.ImportedFiles {
			input.Entries = append(input.Entries, sbomReference(sbomLogicalImport(spec), "import", "file"))
		}
		for _, spec := range data.Document.IncludedFiles {
			input.Entries = append(input.Entries, sbomReference(sbomLogicalImport(spec), "include", "file"))
		}
		for _, spec := range data.Document.RepositoryImports {
			input.Entries = append(input.Entries, sbomReference(sbomLogicalImport(spec), "repository-import", "file"))
		}
		if data.Document.AgentImportSpec != "" {
			input.Entries = append(input.Entries, sbomReference(sbomLogicalImport(data.Document.AgentImportSpec), "agent-import", "file"))
		}
		for _, source := range []map[string]any{data.Tools.MCPConnectionTools(), data.Tools.MCPServerDeclarations()} {
			for name, raw := range source {
				config, ok := raw.(map[string]any)
				if !ok {
					continue
				}
				if nested, ok := config["mcp"].(map[string]any); ok {
					config = nested
				}
				collectSBOMMCPMetadata(&input, name, config)
			}
		}
	}
	if result != nil {
		if result.CompiledVersion != "" {
			input.Entries = append(input.Entries, bom.Entry{
				Type: "application", Name: "gh-aw", Version: result.CompiledVersion, Kind: "compiler", State: "declared",
			})
		}
		for _, requirement := range result.RuntimeRequirements {
			if requirement.Runtime == nil {
				continue
			}
			version := requirement.Version
			if version == "" {
				version = requirement.Runtime.DefaultVersion
			}
			input.Entries = append(input.Entries, bom.Entry{
				Type: "platform", Name: requirement.Runtime.ID, Version: version, Kind: "runtime", State: sbomVersionState(version),
			})
		}
	}
	var headers []string
	for _, entry := range mergeSBOMEntries(input.Entries) {
		encoded, err := json.Marshal(entry)
		if err != nil {
			return nil, fmt.Errorf("encode workflow SBOM metadata: %w", err)
		}
		headers = append(headers, sbomEntryHeader+string(encoded))
	}
	if input.RAI != nil {
		encoded, err := json.Marshal(input.RAI)
		if err != nil {
			return nil, fmt.Errorf("encode workflow RAI assessment: %w", err)
		}
		headers = append(headers, raiAssessmentHeader+string(encoded))
	}
	slices.Sort(headers)
	headers = slices.Compact(headers)
	// Replacing rather than accumulating headers keeps repeated export stable.
	var clean bytes.Buffer
	inHeader := true
	for line := range bytes.SplitAfterSeq(lock, []byte{'\n'}) {
		if !bytes.HasPrefix(line, []byte("#")) && len(bytes.TrimSpace(line)) != 0 {
			inHeader = false
		}
		if !inHeader || (!bytes.HasPrefix(line, []byte(sbomEntryHeader)) && !bytes.HasPrefix(line, []byte(raiAssessmentHeader))) {
			clean.Write(line)
		}
	}
	content := clean.Bytes()
	offset := 0
	for line := range bytes.SplitAfterSeq(content, []byte{'\n'}) {
		if !bytes.HasPrefix(line, []byte("# gh-aw-metadata:")) &&
			!bytes.HasPrefix(line, []byte("# frontmatter-hash:")) &&
			!bytes.HasPrefix(line, []byte("# gh-aw-manifest:")) {
			break
		}
		offset += len(line)
	}
	if len(headers) == 0 {
		return content, nil
	}
	var output bytes.Buffer
	output.Write(content[:offset])
	if offset > 0 && content[offset-1] != '\n' {
		output.WriteByte('\n')
	}
	for _, header := range headers {
		output.WriteString(header)
		output.WriteByte('\n')
	}
	output.Write(content[offset:])
	return output.Bytes(), nil
}

func compileRAIRecord(data *WorkflowData) *bom.RAIRecord {
	record := &bom.RAIRecord{
		Version: bom.RAIRecordVersion,
		Phase:   "compile_assessment",
		SafeOutputs: bom.RAISafeOutputs{
			State:         bom.RAIStateDisabled,
			GlobalStaging: bom.RAISetting{State: bom.RAIStateNotApplicable},
		},
		ThreatDetection: bom.RAIThreatDetection{
			State:     bom.RAIStateNotApplicable,
			Mode:      bom.RAISetting{State: bom.RAIStateNotApplicable},
			Reference: bom.RAISetting{State: bom.RAIStateNotApplicable},
		},
		Sandbox: bom.RAISandbox{
			State:            bom.RAIStateDisabled,
			Selected:         bom.RAISetting{State: bom.RAIStateDisabled},
			AgentRuntime:     bom.RAISetting{State: bom.RAIStateDisabled},
			Network:          bom.RAISetting{State: bom.RAIStateNotApplicable},
			ToolRestrictions: bom.RAISetting{State: bom.RAIStateNotApplicable},
			Firewall:         bom.RAISetting{State: bom.RAIStateNotApplicable},
		},
	}
	if data.SafeOutputs != nil {
		record.SafeOutputs.GlobalStaging = compileRAIGlobalStaging(data.SafeOutputs.Staged)
		seen := make(map[string]bool)
		unresolvedOutputType := false
		addOutput := func(name string, local *TemplatableBool) {
			if name == "" || seen[name] {
				return
			}
			if model.IsExpression(name) {
				unresolvedOutputType = true
				return
			}
			seen[name] = true
			localStaging := compileRAILocalStaging(local)
			record.SafeOutputs.Outputs = append(record.SafeOutputs.Outputs, bom.RAISafeOutput{
				Type: name, State: bom.RAIStateResolved, Staging: compileRAIOutputStaging(data.SafeOutputs.Staged, local),
				LocalStaging: &localStaging,
			})
		}
		for _, handler := range safeOutputHandlers {
			if local, enabled := handlerStaging(data.SafeOutputs, handler.StructField); enabled {
				addOutput(handler.ToolName, local)
			}
		}
		for _, name := range slices.Sorted(maps.Keys(data.SafeOutputs.Scripts)) {
			addOutput(name, safeScriptAuthorizationStaged(data.SafeOutputs.Scripts[name]))
		}
		for _, name := range slices.Sorted(maps.Keys(data.SafeOutputs.Actions)) {
			addOutput(name, data.SafeOutputs.Actions[name].Staged)
		}
		for _, name := range slices.Sorted(maps.Keys(data.SafeOutputs.Jobs)) {
			addOutput(name, data.SafeOutputs.Jobs[name].Staged)
		}
		if data.SafeOutputs.DispatchRepository != nil {
			for _, name := range slices.Sorted(maps.Keys(data.SafeOutputs.DispatchRepository.Tools)) {
				addOutput(name, data.SafeOutputs.DispatchRepository.Tools[name].Staged)
			}
		}
		slices.SortFunc(record.SafeOutputs.Outputs, func(a, b bom.RAISafeOutput) int {
			return strings.Compare(a.Type, b.Type)
		})
		if len(record.SafeOutputs.Outputs) > 0 {
			record.SafeOutputs.State = bom.RAIStateResolved
			if unresolvedOutputType {
				record.SafeOutputs.State = bom.RAIStateUnresolved
			} else {
				for _, output := range record.SafeOutputs.Outputs {
					if output.Staging.State == bom.RAIStateUnresolved {
						record.SafeOutputs.State = bom.RAIStateUnresolved
						break
					}
				}
			}
		} else if unresolvedOutputType {
			record.SafeOutputs.State = bom.RAIStateUnresolved
		} else {
			record.SafeOutputs.GlobalStaging = bom.RAISetting{State: bom.RAIStateNotApplicable}
		}
		record.ThreatDetection = compileRAIThreatDetection(data.SafeOutputs)
	}
	record.Sandbox = compileRAISandbox(data)
	return record
}

func compileRAIGlobalStaging(staged *TemplatableBool) bom.RAISetting {
	if staged == nil {
		return bom.RAISetting{State: bom.RAIStateResolved, Value: "direct"}
	}
	if model.IsExpression(staged.String()) {
		return bom.RAISetting{State: bom.RAIStateUnresolved}
	}
	if string(*staged) == "true" {
		return bom.RAISetting{State: bom.RAIStateResolved, Value: "staged"}
	}
	return bom.RAISetting{State: bom.RAIStateResolved, Value: "direct"}
}

func compileRAIOutputStaging(global, local *TemplatableBool) bom.RAISetting {
	if global != nil && string(*global) == "true" || local != nil && string(*local) == "true" {
		return bom.RAISetting{State: bom.RAIStateResolved, Value: "staged"}
	}
	if global != nil && model.IsExpression(global.String()) || local != nil && model.IsExpression(local.String()) {
		return bom.RAISetting{State: bom.RAIStateUnresolved}
	}
	return bom.RAISetting{State: bom.RAIStateResolved, Value: "direct"}
}

func compileRAILocalStaging(local *TemplatableBool) bom.RAISetting {
	if local == nil {
		return bom.RAISetting{State: bom.RAIStateResolved, Value: "direct"}
	}
	if model.IsExpression(local.String()) {
		return bom.RAISetting{State: bom.RAIStateUnresolved}
	}
	if string(*local) == "true" {
		return bom.RAISetting{State: bom.RAIStateResolved, Value: "staged"}
	}
	return bom.RAISetting{State: bom.RAIStateResolved, Value: "direct"}
}

func compileRAIThreatDetection(config *SafeOutputsConfig) bom.RAIThreatDetection {
	if config.ThreatDetection == nil {
		return bom.RAIThreatDetection{
			State:     bom.RAIStateDisabled,
			Mode:      bom.RAISetting{State: bom.RAIStateDisabled},
			Reference: bom.RAISetting{State: bom.RAIStateDisabled},
		}
	}
	detection := config.ThreatDetection
	if detection.EnabledExpr != nil {
		return bom.RAIThreatDetection{
			State:     bom.RAIStateUnresolved,
			Mode:      bom.RAISetting{State: bom.RAIStateUnresolved},
			Reference: bom.RAISetting{State: bom.RAIStateUnresolved},
		}
	}
	if !detection.HasRunnableDetection() {
		return bom.RAIThreatDetection{
			State:     bom.RAIStateDisabled,
			Mode:      bom.RAISetting{State: bom.RAIStateDisabled},
			Reference: bom.RAISetting{State: bom.RAIStateDisabled},
		}
	}
	mode := "engine"
	reference := bom.RAISetting{State: bom.RAIStateResolved, Value: "gh-aw:threat-detection"}
	if detection.EngineDisabled {
		mode = "custom_steps"
		reference = bom.RAISetting{State: bom.RAIStateNotApplicable}
	}
	return bom.RAIThreatDetection{
		State:     bom.RAIStateResolved,
		Mode:      bom.RAISetting{State: bom.RAIStateResolved, Value: mode},
		Reference: reference,
	}
}

func compileRAISandbox(data *WorkflowData) bom.RAISandbox {
	if !isSandboxEnabled(&data.Sandbox, &NetworkPermissions{Firewall: data.Network.Firewall}) {
		return bom.RAISandbox{
			State:            bom.RAIStateDisabled,
			Selected:         bom.RAISetting{State: bom.RAIStateDisabled},
			AgentRuntime:     bom.RAISetting{State: bom.RAIStateDisabled},
			Network:          bom.RAISetting{State: bom.RAIStateNotApplicable},
			ToolRestrictions: bom.RAISetting{State: bom.RAIStateNotApplicable},
			Firewall:         bom.RAISetting{State: bom.RAIStateNotApplicable},
		}
	}
	selected := "awf"
	if data.Sandbox.Agent != nil && data.Sandbox.Agent.EffectiveType() != "" {
		selected = string(data.Sandbox.Agent.EffectiveType())
	}
	if data.Sandbox.Type != "" {
		selected = string(data.Sandbox.Type)
	}
	runtime := "docker"
	if data.Sandbox.Agent != nil && data.Sandbox.Agent.Runtime != "" {
		runtime = string(data.Sandbox.Agent.Runtime)
	}
	network := bom.RAISetting{State: bom.RAIStateUnresolved}
	hasExpression := false
	for _, restriction := range append(slices.Clone(data.Network.Allowed), data.Network.Blocked...) {
		if model.IsExpression(restriction) {
			hasExpression = true
			break
		}
	}
	if !hasExpression {
		switch {
		case len(data.Network.Allowed) > 0 && len(data.Network.Blocked) > 0:
			network = bom.RAISetting{State: bom.RAIStateResolved, Value: "allowlist_and_blocklist"}
		case len(data.Network.Allowed) > 0:
			network = bom.RAISetting{State: bom.RAIStateResolved, Value: "allowlist"}
		case len(data.Network.Blocked) > 0:
			network = bom.RAISetting{State: bom.RAIStateResolved, Value: "blocklist"}
		case data.Network.ExplicitlyDefined:
			network = bom.RAISetting{State: bom.RAIStateResolved, Value: "deny_all"}
		}
	}
	firewall := bom.RAISetting{State: bom.RAIStateUnresolved}
	if data.Network.Firewall != nil {
		firewall = bom.RAISetting{State: bom.RAIStateResolved, Value: "disabled"}
		if data.Network.Firewall.Enabled {
			firewall.Value = "enabled"
		}
	}
	toolRestrictions := bom.RAISetting{State: bom.RAIStateNotApplicable}
	if data.Tools != nil && data.Tools.GitHub != nil && len(data.Tools.GitHub.Allowed) > 0 {
		toolRestrictions = bom.RAISetting{State: bom.RAIStateResolved, Value: "github_allowlist"}
	}
	return bom.RAISandbox{
		State:        bom.RAIStateResolved,
		Selected:     bom.RAISetting{State: bom.RAIStateResolved, Value: selected},
		AgentRuntime: bom.RAISetting{State: bom.RAIStateResolved, Value: runtime},
		Network:      network, ToolRestrictions: toolRestrictions, Firewall: firewall,
	}
}

func sbomLogicalImport(spec string) string {
	spec = filepath.ToSlash(spec)
	if filepath.IsAbs(spec) {
		return path.Base(spec)
	}
	return spec
}

func collectSBOMMCPMetadata(input *bom.Input, name string, config map[string]any) {
	if endpoint, ok := config["url"].(string); ok {
		if parsed, err := url.Parse(endpoint); err == nil && parsed.Host != "" && (parsed.Scheme == "https" || parsed.Scheme == "http") {
			origin := parsed.Scheme + "://" + parsed.Host
			entry := sbomReference(name, "mcp-server", "service")
			entry.Endpoints = []string{origin}
			input.Entries = append(input.Entries, entry)
		}
	}
	for _, key := range []string{"container", "image"} {
		if image, ok := config[key].(string); ok && !strings.ContainsAny(image, "?${ \t\n") {
			input.Entries = append(input.Entries, sbomContainer(image))
		}
	}
	command, _ := config["command"].(string)
	if command != "npx" && command != "uvx" {
		return
	}
	var args []string
	switch raw := config["args"].(type) {
	case []string:
		args = raw
	case []any:
		for _, value := range raw {
			if arg, ok := value.(string); ok {
				args = append(args, arg)
			}
		}
	}
	for _, arg := range args {
		if arg == "-y" || arg == "--yes" {
			continue
		}
		collectSBOMPackages(input, command+" "+arg)
		break
	}
}

func collectSBOMMetadata(input *bom.Input, lock string) error {
	for line := range strings.SplitSeq(lock, "\n") {
		if !strings.HasPrefix(line, "#") && strings.TrimSpace(line) != "" {
			break
		}
		if raw, found := strings.CutPrefix(line, sbomEntryHeader); found {
			var entry bom.Entry
			if err := json.Unmarshal([]byte(raw), &entry); err != nil {
				return fmt.Errorf("parse workflow SBOM metadata: %w", err)
			}
			input.Entries = append(input.Entries, entry)
			if entry.Kind == "compiler" && entry.Name == "gh-aw" && input.CompilerVersion == "" {
				input.CompilerVersion = entry.Version
			}
		}
		if raw, found := strings.CutPrefix(line, raiAssessmentHeader); found {
			if input.RAI != nil {
				return errors.New("duplicate workflow RAI assessment metadata")
			}
			var record bom.RAIRecord
			if err := json.Unmarshal([]byte(raw), &record); err != nil {
				return fmt.Errorf("parse workflow RAI assessment metadata: %w", err)
			}
			if err := record.Validate(); err != nil {
				return fmt.Errorf("validate workflow RAI assessment metadata: %w", err)
			}
			if record.Phase != "compile_assessment" {
				return errors.New("workflow SBOM metadata must contain a compile-time RAI assessment")
			}
			input.RAI = &record
		}
	}
	return nil
}
