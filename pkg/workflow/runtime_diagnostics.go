package workflow

import (
	"regexp"
	"sort"
	"strings"

	"github.com/github/gh-aw/pkg/stringutil"
)

// RuntimeDiagnosticRecordVersion identifies the exported diagnostic record contract.
type RuntimeDiagnosticRecordVersion string

const RuntimeDiagnosticRecordVersionV1 RuntimeDiagnosticRecordVersion = "v1"

// RuntimeDiagnosticTool identifies a supported package-manager command.
type RuntimeDiagnosticTool string

const (
	RuntimeDiagnosticToolNPM   RuntimeDiagnosticTool = "npm"
	RuntimeDiagnosticToolUV    RuntimeDiagnosticTool = "uv"
	RuntimeDiagnosticToolNuGet RuntimeDiagnosticTool = "nuget"
	RuntimeDiagnosticToolPip   RuntimeDiagnosticTool = "pip"
	RuntimeDiagnosticToolYarn  RuntimeDiagnosticTool = "yarn"
	RuntimeDiagnosticToolPNPM  RuntimeDiagnosticTool = "pnpm"
	RuntimeDiagnosticToolBun   RuntimeDiagnosticTool = "bun"
)

// RuntimeDiagnosticRuntimeIdentifier identifies the runtime definition
// associated with a package-manager classifier.
type RuntimeDiagnosticRuntimeIdentifier string

const (
	RuntimeDiagnosticRuntimeNode   RuntimeDiagnosticRuntimeIdentifier = "node"
	RuntimeDiagnosticRuntimeUV     RuntimeDiagnosticRuntimeIdentifier = "uv"
	RuntimeDiagnosticRuntimeDotNet RuntimeDiagnosticRuntimeIdentifier = "dotnet"
)

// RuntimeDiagnosticStatus distinguishes absent evidence from incomplete evidence
// and ambiguous evidence.
type RuntimeDiagnosticStatus string

const (
	RuntimeDiagnosticStatusClassified  RuntimeDiagnosticStatus = "classified"
	RuntimeDiagnosticStatusIncomplete  RuntimeDiagnosticStatus = "incomplete"
	RuntimeDiagnosticStatusUnsupported RuntimeDiagnosticStatus = "unsupported"
	RuntimeDiagnosticStatusConflict    RuntimeDiagnosticStatus = "conflict"
)

// RuntimeDiagnosticReason is a sanitized explanation for a classification result.
type RuntimeDiagnosticReason string

const (
	RuntimeDiagnosticReasonClassified             RuntimeDiagnosticReason = "classified"
	RuntimeDiagnosticReasonMissingEvidence        RuntimeDiagnosticReason = "missing_evidence"
	RuntimeDiagnosticReasonUnsupportedOperation   RuntimeDiagnosticReason = "unsupported_operation"
	RuntimeDiagnosticReasonAmbiguousCommand       RuntimeDiagnosticReason = "ambiguous_command"
	RuntimeDiagnosticReasonConflictingEvidence    RuntimeDiagnosticReason = "conflicting_evidence"
	RuntimeDiagnosticReasonConflictingDiagnostics RuntimeDiagnosticReason = "conflicting_diagnostics"
)

// RuntimeDiagnosticOperation identifies a recognized package-manager operation.
type RuntimeDiagnosticOperation string

const (
	RuntimeDiagnosticOperationInstall    RuntimeDiagnosticOperation = "install"
	RuntimeDiagnosticOperationCI         RuntimeDiagnosticOperation = "ci"
	RuntimeDiagnosticOperationUpdate     RuntimeDiagnosticOperation = "update"
	RuntimeDiagnosticOperationAdd        RuntimeDiagnosticOperation = "add"
	RuntimeDiagnosticOperationRun        RuntimeDiagnosticOperation = "run"
	RuntimeDiagnosticOperationSync       RuntimeDiagnosticOperation = "sync"
	RuntimeDiagnosticOperationPipInstall RuntimeDiagnosticOperation = "pip-install"
	RuntimeDiagnosticOperationLock       RuntimeDiagnosticOperation = "lock"
	RuntimeDiagnosticOperationRestore    RuntimeDiagnosticOperation = "restore"
	RuntimeDiagnosticOperationBuild      RuntimeDiagnosticOperation = "build"
	RuntimeDiagnosticOperationTest       RuntimeDiagnosticOperation = "test"
	RuntimeDiagnosticOperationPublish    RuntimeDiagnosticOperation = "publish"
	RuntimeDiagnosticOperationAudit      RuntimeDiagnosticOperation = "audit"
)

// RuntimeDiagnosticCategory is a stable normalized failure category.
type RuntimeDiagnosticCategory string

const (
	RuntimeDiagnosticCategoryDependencyResolution    RuntimeDiagnosticCategory = "dependency-resolution"
	RuntimeDiagnosticCategoryPackageUnavailable      RuntimeDiagnosticCategory = "package-unavailable"
	RuntimeDiagnosticCategoryNetwork                 RuntimeDiagnosticCategory = "network"
	RuntimeDiagnosticCategoryAuthorization           RuntimeDiagnosticCategory = "authorization"
	RuntimeDiagnosticCategoryCompatibility           RuntimeDiagnosticCategory = "compatibility"
	RuntimeDiagnosticCategoryIntegrity               RuntimeDiagnosticCategory = "integrity"
	RuntimeDiagnosticCategoryFilesystem              RuntimeDiagnosticCategory = "filesystem"
	RuntimeDiagnosticCategoryBuild                   RuntimeDiagnosticCategory = "build"
	RuntimeDiagnosticCategoryTimeout                 RuntimeDiagnosticCategory = "timeout"
	RuntimeDiagnosticCategoryUnsatisfiable           RuntimeDiagnosticCategory = "unsatisfiable"
	RuntimeDiagnosticCategoryServiceIndexUnavailable RuntimeDiagnosticCategory = "service-index-unavailable"
)

// RuntimeDiagnosticNativeCode is a stable native package-manager code.
type RuntimeDiagnosticNativeCode string

const (
	RuntimeDiagnosticCodeNPMERESOLVE     RuntimeDiagnosticNativeCode = "ERESOLVE"
	RuntimeDiagnosticCodeNPMEBADENGINE   RuntimeDiagnosticNativeCode = "EBADENGINE"
	RuntimeDiagnosticCodeNPME401         RuntimeDiagnosticNativeCode = "E401"
	RuntimeDiagnosticCodeNPME403         RuntimeDiagnosticNativeCode = "E403"
	RuntimeDiagnosticCodeNPME404         RuntimeDiagnosticNativeCode = "E404"
	RuntimeDiagnosticCodeNPME429         RuntimeDiagnosticNativeCode = "E429"
	RuntimeDiagnosticCodeNPMENOENT       RuntimeDiagnosticNativeCode = "ENOENT"
	RuntimeDiagnosticCodeNPMETARGET      RuntimeDiagnosticNativeCode = "ETARGET"
	RuntimeDiagnosticCodeNPMEINTEGRITY   RuntimeDiagnosticNativeCode = "EINTEGRITY"
	RuntimeDiagnosticCodeNPMECONNRESET   RuntimeDiagnosticNativeCode = "ECONNRESET"
	RuntimeDiagnosticCodeNPMECONNREFUSED RuntimeDiagnosticNativeCode = "ECONNREFUSED"
	RuntimeDiagnosticCodeNPMEAIAgain     RuntimeDiagnosticNativeCode = "EAI_AGAIN"
	RuntimeDiagnosticCodeNPMENotFound    RuntimeDiagnosticNativeCode = "ENOTFOUND"
	RuntimeDiagnosticCodeNPMETIMEDOUT    RuntimeDiagnosticNativeCode = "ETIMEDOUT"
	RuntimeDiagnosticCodeNuGetNU1101     RuntimeDiagnosticNativeCode = "NU1101"
	RuntimeDiagnosticCodeNuGetNU1102     RuntimeDiagnosticNativeCode = "NU1102"
	RuntimeDiagnosticCodeNuGetNU1107     RuntimeDiagnosticNativeCode = "NU1107"
	RuntimeDiagnosticCodeNuGetNU1202     RuntimeDiagnosticNativeCode = "NU1202"
	RuntimeDiagnosticCodeNuGetNU1301     RuntimeDiagnosticNativeCode = "NU1301"
	RuntimeDiagnosticCodeNuGetNU1605     RuntimeDiagnosticNativeCode = "NU1605"
)

// RuntimeDiagnosticClassifier describes one supported, enum-only classifier
// signature.
type RuntimeDiagnosticClassifier struct {
	RecordVersion RuntimeDiagnosticRecordVersion     `json:"record_version"`
	RuntimeID     RuntimeDiagnosticRuntimeIdentifier `json:"runtime_id"`
	Tool          RuntimeDiagnosticTool              `json:"package_manager"`
	Operation     RuntimeDiagnosticOperation         `json:"operation"`
	Category      RuntimeDiagnosticCategory          `json:"category"`
	NativeCode    RuntimeDiagnosticNativeCode        `json:"native_code,omitempty"`
}

// RuntimeDiagnosticClassification contains only stable enum values. Diagnostic
// is populated only when Status is classified.
type RuntimeDiagnosticClassification struct {
	Status          RuntimeDiagnosticStatus      `json:"status"`
	Reason          RuntimeDiagnosticReason      `json:"reason"`
	UnsupportedTool RuntimeDiagnosticTool        `json:"unsupported_tool,omitempty"`
	Diagnostic      *RuntimeDiagnosticClassifier `json:"diagnostic,omitempty"`
}

type runtimeDiagnosticPattern struct {
	code     RuntimeDiagnosticNativeCode
	category RuntimeDiagnosticCategory
	pattern  *regexp.Regexp
}

type runtimeDiagnosticRule struct {
	operation RuntimeDiagnosticOperation
	patterns  []runtimeDiagnosticPattern
}

func newRuntimeDiagnosticRule(operation RuntimeDiagnosticOperation, patterns ...runtimeDiagnosticPattern) runtimeDiagnosticRule {
	return runtimeDiagnosticRule{operation: operation, patterns: patterns}
}

func diagnosticPattern(code RuntimeDiagnosticNativeCode, category RuntimeDiagnosticCategory, pattern *regexp.Regexp) runtimeDiagnosticPattern {
	return runtimeDiagnosticPattern{code: code, category: category, pattern: pattern}
}

var (
	npmDiagnosticPatterns = []runtimeDiagnosticPattern{
		diagnosticPattern(RuntimeDiagnosticCodeNPMERESOLVE, RuntimeDiagnosticCategoryDependencyResolution, regexp.MustCompile(`(?im)^\s*npm\s+(?:ERR!|error)\s+(?:code\s+)?ERESOLVE\b`)),
		diagnosticPattern(RuntimeDiagnosticCodeNPMEBADENGINE, RuntimeDiagnosticCategoryCompatibility, regexp.MustCompile(`(?im)^\s*npm\s+(?:ERR!|error)\s+(?:code\s+)?EBADENGINE\b`)),
		diagnosticPattern(RuntimeDiagnosticCodeNPME401, RuntimeDiagnosticCategoryAuthorization, regexp.MustCompile(`(?im)^\s*npm\s+(?:ERR!|error)\s+(?:code\s+)?E401\b`)),
		diagnosticPattern(RuntimeDiagnosticCodeNPME403, RuntimeDiagnosticCategoryAuthorization, regexp.MustCompile(`(?im)^\s*npm\s+(?:ERR!|error)\s+(?:code\s+)?E403\b`)),
		diagnosticPattern(RuntimeDiagnosticCodeNPME404, RuntimeDiagnosticCategoryPackageUnavailable, regexp.MustCompile(`(?im)^\s*npm\s+(?:ERR!|error)\s+(?:code\s+)?E404\b`)),
		diagnosticPattern(RuntimeDiagnosticCodeNPME429, RuntimeDiagnosticCategoryNetwork, regexp.MustCompile(`(?im)^\s*npm\s+(?:ERR!|error)\s+(?:code\s+)?E429\b`)),
		diagnosticPattern(RuntimeDiagnosticCodeNPMENOENT, RuntimeDiagnosticCategoryFilesystem, regexp.MustCompile(`(?im)^\s*npm\s+(?:ERR!|error)\s+(?:code\s+)?ENOENT\b`)),
		diagnosticPattern(RuntimeDiagnosticCodeNPMETARGET, RuntimeDiagnosticCategoryPackageUnavailable, regexp.MustCompile(`(?im)^\s*npm\s+(?:ERR!|error)\s+(?:code\s+)?ETARGET\b`)),
		diagnosticPattern(RuntimeDiagnosticCodeNPMEINTEGRITY, RuntimeDiagnosticCategoryIntegrity, regexp.MustCompile(`(?im)^\s*npm\s+(?:ERR!|error)\s+(?:code\s+)?EINTEGRITY\b`)),
		diagnosticPattern(RuntimeDiagnosticCodeNPMECONNRESET, RuntimeDiagnosticCategoryNetwork, regexp.MustCompile(`(?im)^\s*npm\s+(?:ERR!|error)\s+(?:code\s+)?ECONNRESET\b`)),
		diagnosticPattern(RuntimeDiagnosticCodeNPMECONNREFUSED, RuntimeDiagnosticCategoryNetwork, regexp.MustCompile(`(?im)^\s*npm\s+(?:ERR!|error)\s+(?:code\s+)?ECONNREFUSED\b`)),
		diagnosticPattern(RuntimeDiagnosticCodeNPMEAIAgain, RuntimeDiagnosticCategoryNetwork, regexp.MustCompile(`(?im)^\s*npm\s+(?:ERR!|error)\s+(?:code\s+)?EAI_AGAIN\b`)),
		diagnosticPattern(RuntimeDiagnosticCodeNPMENotFound, RuntimeDiagnosticCategoryNetwork, regexp.MustCompile(`(?im)^\s*npm\s+(?:ERR!|error)\s+(?:code\s+)?ENOTFOUND\b`)),
		diagnosticPattern(RuntimeDiagnosticCodeNPMETIMEDOUT, RuntimeDiagnosticCategoryTimeout, regexp.MustCompile(`(?im)^\s*npm\s+(?:ERR!|error)\s+(?:code\s+)?ETIMEDOUT\b`)),
	}

	uvDiagnosticPatterns = []runtimeDiagnosticPattern{
		diagnosticPattern("", RuntimeDiagnosticCategoryUnsatisfiable, regexp.MustCompile(`(?im)^\s*(?:error:\s*)?(?:×\s*)?no solution found\b`)),
		diagnosticPattern("", RuntimeDiagnosticCategoryPackageUnavailable, regexp.MustCompile(`(?im)^\s*(?:error:\s*)?(?:×\s*)?no matching distribution found\b`)),
		diagnosticPattern("", RuntimeDiagnosticCategoryTimeout, regexp.MustCompile(`(?ims)^\s*(error:\s*)?(×\s*)?failed to download[^\n]*(\n[ \t]*Caused by:[^\n]*){0,3}\n[ \t]*Caused by:[^\n]*(?:\b(?:operation|request|connection|network|download|read|write|connect|socket)\s+timed out\b|\btimeout\s+error\b)`)),
		diagnosticPattern("", RuntimeDiagnosticCategoryIntegrity, regexp.MustCompile(`(?im)^\s*(?:error:\s*)?(?:×\s*)?hash mismatch\b`)),
		diagnosticPattern("", RuntimeDiagnosticCategoryBuild, regexp.MustCompile(`(?im)^\s*(?:error:\s*)?(?:×\s*)?failed to build\b`)),
	}

	nugetDiagnosticPatterns = []runtimeDiagnosticPattern{
		diagnosticPattern(RuntimeDiagnosticCodeNuGetNU1101, RuntimeDiagnosticCategoryPackageUnavailable, regexp.MustCompile(`(?im)^\s*(?:.+\s:\s*)?error\s+NU1101\s*:`)),
		diagnosticPattern(RuntimeDiagnosticCodeNuGetNU1102, RuntimeDiagnosticCategoryPackageUnavailable, regexp.MustCompile(`(?im)^\s*(?:.+\s:\s*)?error\s+NU1102\s*:`)),
		diagnosticPattern(RuntimeDiagnosticCodeNuGetNU1107, RuntimeDiagnosticCategoryDependencyResolution, regexp.MustCompile(`(?im)^\s*(?:.+\s:\s*)?error\s+NU1107\s*:`)),
		diagnosticPattern(RuntimeDiagnosticCodeNuGetNU1202, RuntimeDiagnosticCategoryCompatibility, regexp.MustCompile(`(?im)^\s*(?:.+\s:\s*)?error\s+NU1202\s*:`)),
		diagnosticPattern(RuntimeDiagnosticCodeNuGetNU1301, RuntimeDiagnosticCategoryServiceIndexUnavailable, regexp.MustCompile(`(?im)^\s*(?:.+\s:\s*)?error\s+NU1301\s*:`)),
		diagnosticPattern(RuntimeDiagnosticCodeNuGetNU1605, RuntimeDiagnosticCategoryDependencyResolution, regexp.MustCompile(`(?im)^\s*(?:.+\s:\s*)?error\s+NU1605\s*:`)),
	}

	npmDiagnosticRules = []runtimeDiagnosticRule{
		newRuntimeDiagnosticRule(RuntimeDiagnosticOperationInstall, npmDiagnosticPatterns...),
		newRuntimeDiagnosticRule(RuntimeDiagnosticOperationCI, npmDiagnosticPatterns...),
		newRuntimeDiagnosticRule(RuntimeDiagnosticOperationUpdate, npmDiagnosticPatterns...),
		newRuntimeDiagnosticRule(RuntimeDiagnosticOperationAdd, npmDiagnosticPatterns...),
		newRuntimeDiagnosticRule(RuntimeDiagnosticOperationRun, npmDiagnosticPatterns...),
		newRuntimeDiagnosticRule(RuntimeDiagnosticOperationPublish, npmDiagnosticPatterns...),
	}

	uvDiagnosticRules = []runtimeDiagnosticRule{
		newRuntimeDiagnosticRule(RuntimeDiagnosticOperationSync, uvDiagnosticPatterns...),
		newRuntimeDiagnosticRule(RuntimeDiagnosticOperationPipInstall, uvDiagnosticPatterns...),
		newRuntimeDiagnosticRule(RuntimeDiagnosticOperationAdd, uvDiagnosticPatterns...),
		newRuntimeDiagnosticRule(RuntimeDiagnosticOperationLock, uvDiagnosticPatterns...),
		newRuntimeDiagnosticRule(RuntimeDiagnosticOperationRun, uvDiagnosticPatterns...),
	}

	nugetDiagnosticRules = []runtimeDiagnosticRule{
		newRuntimeDiagnosticRule(RuntimeDiagnosticOperationRestore, nugetDiagnosticPatterns...),
		newRuntimeDiagnosticRule(RuntimeDiagnosticOperationAdd, nugetDiagnosticPatterns...),
		newRuntimeDiagnosticRule(RuntimeDiagnosticOperationBuild, nugetDiagnosticPatterns...),
		newRuntimeDiagnosticRule(RuntimeDiagnosticOperationTest, nugetDiagnosticPatterns...),
		newRuntimeDiagnosticRule(RuntimeDiagnosticOperationPublish, nugetDiagnosticPatterns...),
	}
)

func diagnosticClassifiers(runtime *Runtime) []RuntimeDiagnosticClassifier {
	var classifiers []RuntimeDiagnosticClassifier
	for _, rule := range runtime.diagnosticRules {
		for _, pattern := range rule.patterns {
			classifiers = append(classifiers, RuntimeDiagnosticClassifier{
				RecordVersion: RuntimeDiagnosticRecordVersionV1,
				RuntimeID:     RuntimeDiagnosticRuntimeIdentifier(runtime.ID),
				Tool:          runtime.diagnosticTool,
				Operation:     rule.operation,
				Category:      pattern.category,
				NativeCode:    pattern.code,
			})
		}
	}
	return classifiers
}

func diagnosticClassifierKey(classifier RuntimeDiagnosticClassifier) string {
	return string(classifier.RecordVersion) + "\x00" + string(classifier.RuntimeID) + "\x00" +
		string(classifier.Tool) + "\x00" +
		string(classifier.Operation) + "\x00" + string(classifier.Category) + "\x00" +
		string(classifier.NativeCode)
}

// DiscoverRuntimeDiagnosticClassifiers returns the enum-only classifier catalog
// registered on known runtimes.
func DiscoverRuntimeDiagnosticClassifiers() []RuntimeDiagnosticClassifier {
	unique := make(map[string]RuntimeDiagnosticClassifier)
	for _, runtime := range knownRuntimes {
		for _, classifier := range diagnosticClassifiers(runtime) {
			unique[diagnosticClassifierKey(classifier)] = classifier
		}
	}
	keys := make([]string, 0, len(unique))
	for key := range unique {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	classifiers := make([]RuntimeDiagnosticClassifier, 0, len(keys))
	for _, key := range keys {
		classifiers = append(classifiers, unique[key])
	}
	return classifiers
}

var (
	diagnosticTimestampPrefix = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(\.[0-9]+)?(Z|[+-][0-9]{2}:[0-9]{2}) `)
	diagnosticSimpleCommand   = regexp.MustCompile(`^[A-Za-z0-9_./:-]+([ \t]+[A-Za-z0-9_./:=@+,%~-]+)*$`)
	diagnosticShellMetadata   = regexp.MustCompile(`^shell: .+\{0\}["']*$`)
)

type runtimeCommandEvidence struct {
	tool         RuntimeDiagnosticTool
	runtime      *Runtime
	operation    RuntimeDiagnosticOperation
	operationKey string
	hasOperation bool
	unsupported  bool
}

func stripDiagnosticTimestamps(stepLog string) string {
	lines := strings.Split(stepLog, "\n")
	for index, line := range lines {
		line = stringutil.StripANSI(line)
		lines[index] = diagnosticTimestampPrefix.ReplaceAllString(line, "")
	}
	return strings.Join(lines, "\n")
}

func commandExecutable(command string) string {
	command = strings.Trim(command, `"'`)
	if slash := strings.LastIndexAny(command, `/\`); slash >= 0 {
		command = command[slash+1:]
	}
	command = strings.ToLower(command)
	command = strings.TrimSuffix(strings.TrimSuffix(command, ".cmd"), ".exe")
	return command
}

func runtimeForExecutable(executable string) *Runtime {
	if executable == "" {
		return nil
	}
	for _, runtime := range knownRuntimes {
		if runtime.diagnosticTool != "" && runtime.diagnosticExecutable == executable {
			return runtime
		}
	}
	return nil
}

func unsupportedToolForExecutable(executable string) RuntimeDiagnosticTool {
	switch executable {
	case "pip", "pip3":
		return RuntimeDiagnosticToolPip
	case "yarn":
		return RuntimeDiagnosticToolYarn
	case "pnpm":
		return RuntimeDiagnosticToolPNPM
	case "bun":
		return RuntimeDiagnosticToolBun
	default:
		return ""
	}
}

func runtimeOperation(runtime *Runtime, fields []string) (RuntimeDiagnosticOperation, string, bool) {
	args := runtimeCommandArguments(runtime.diagnosticTool, fields)
	if len(args) == 0 {
		return "", "", false
	}
	first := args[0]
	second := ""
	if len(args) > 1 {
		second = args[1]
	}
	key := strings.ToLower(first)
	if (strings.EqualFold(first, "add") || strings.EqualFold(first, "pip")) && second != "" {
		key += " " + strings.ToLower(second)
	}

	var operation RuntimeDiagnosticOperation
	switch runtime.diagnosticTool {
	case RuntimeDiagnosticToolNPM:
		switch {
		case strings.EqualFold(first, "install"):
			operation = RuntimeDiagnosticOperationInstall
		case strings.EqualFold(first, "ci"):
			operation = RuntimeDiagnosticOperationCI
		case strings.EqualFold(first, "update"):
			operation = RuntimeDiagnosticOperationUpdate
		case strings.EqualFold(first, "add"):
			operation = RuntimeDiagnosticOperationAdd
		case strings.EqualFold(first, "run"):
			operation = RuntimeDiagnosticOperationRun
		case strings.EqualFold(first, "publish"):
			operation = RuntimeDiagnosticOperationPublish
		case strings.EqualFold(first, "audit"):
			operation = RuntimeDiagnosticOperationAudit
		}
	case RuntimeDiagnosticToolUV:
		switch {
		case strings.EqualFold(first, "sync"):
			operation = RuntimeDiagnosticOperationSync
		case strings.EqualFold(first, "pip") && strings.EqualFold(second, "install"):
			operation = RuntimeDiagnosticOperationPipInstall
		case strings.EqualFold(first, "add"):
			operation = RuntimeDiagnosticOperationAdd
		case strings.EqualFold(first, "lock"):
			operation = RuntimeDiagnosticOperationLock
		case strings.EqualFold(first, "run"):
			operation = RuntimeDiagnosticOperationRun
		}
	case RuntimeDiagnosticToolNuGet:
		switch {
		case strings.EqualFold(first, "restore"):
			operation = RuntimeDiagnosticOperationRestore
		case strings.EqualFold(first, "add") && (strings.EqualFold(second, "package") ||
			(len(args) > 2 && !strings.HasPrefix(second, "-") && strings.EqualFold(args[2], "package"))):
			operation = RuntimeDiagnosticOperationAdd
		case strings.EqualFold(first, "build"):
			operation = RuntimeDiagnosticOperationBuild
		case strings.EqualFold(first, "test"):
			operation = RuntimeDiagnosticOperationTest
		case strings.EqualFold(first, "publish"):
			operation = RuntimeDiagnosticOperationPublish
		}
	}

	for _, rule := range runtime.diagnosticRules {
		if rule.operation == operation && operation != "" {
			return operation, key, true
		}
	}
	return "", key, true
}

var (
	npmGlobalOptionsWithValues = map[string]struct{}{
		"--prefix": {}, "--cache": {}, "--loglevel": {}, "--registry": {},
		"--userconfig": {}, "--globalconfig": {}, "--init-module": {},
		"--script-shell": {}, "--workspace": {}, "--auth-type": {},
		"--fetch-retries": {}, "--fetch-timeout": {}, "--maxsockets": {},
		"--user-agent": {}, "-C": {}, "-w": {},
	}
	uvGlobalOptionsWithValues = map[string]struct{}{
		"--directory": {}, "--project": {}, "--config-file": {}, "--cache-dir": {},
		"--python": {}, "--default-index": {}, "--index-url": {},
		"--extra-index-url": {}, "--index-strategy": {}, "--color": {},
		"--allow-insecure-host": {},
		"--keyring-provider":    {},
	}
	dotnetGlobalOptionsWithValues = map[string]struct{}{
		"--additionalprobingpath": {}, "--additional-deps": {}, "--depsfile": {},
		"--fx-version": {}, "--roll-forward": {}, "--runtimeconfig": {},
		"--verbosity": {}, "--arch": {}, "--os": {},
	}
	npmGlobalFlags = map[string]struct{}{
		"--global": {}, "--global-style": {}, "--no-save": {}, "--save": {},
		"--no-audit": {}, "--no-fund": {}, "--ignore-scripts": {},
		"--foreground-scripts": {}, "--prefer-offline": {}, "--prefer-online": {},
		"--offline": {}, "--workspaces": {}, "--include-workspace-root": {},
		"--strict-ssl": {}, "--no-strict-ssl": {}, "--json": {}, "--silent": {},
		"--quiet": {}, "--verbose": {}, "--yes": {}, "--force": {}, "--legacy-peer-deps": {},
	}
	uvGlobalFlags = map[string]struct{}{
		"--offline": {}, "--no-cache": {}, "--no-color": {}, "--no-progress": {},
		"--quiet": {}, "-q": {}, "--verbose": {}, "--isolated": {}, "--no-config": {},
		"--system": {}, "--managed-python": {}, "--no-managed-python": {},
	}
	dotnetGlobalFlags = map[string]struct{}{
		"--disable-build-servers": {}, "--nologo": {}, "--interactive": {},
		"--diagnostics": {},
	}
)

func runtimeCommandArguments(tool RuntimeDiagnosticTool, fields []string) []string {
	if len(fields) < 2 {
		return nil
	}
	withValues, flags := map[string]struct{}{}, map[string]struct{}{}
	switch tool {
	case RuntimeDiagnosticToolNPM:
		withValues, flags = npmGlobalOptionsWithValues, npmGlobalFlags
	case RuntimeDiagnosticToolUV:
		withValues, flags = uvGlobalOptionsWithValues, uvGlobalFlags
	case RuntimeDiagnosticToolNuGet:
		withValues, flags = dotnetGlobalOptionsWithValues, dotnetGlobalFlags
	}
	for index := 1; index < len(fields); {
		arg := fields[index]
		if arg == "--" {
			return fields[index+1:]
		}
		if !strings.HasPrefix(arg, "-") {
			return fields[index:]
		}
		option := arg
		if name, _, hasValue := strings.Cut(arg, "="); hasValue {
			option = name
		}
		if _, ok := withValues[option]; ok {
			if option == arg {
				index += 2
			} else {
				index++
			}
			continue
		}
		if _, ok := flags[option]; ok {
			index++
			continue
		}
		return nil
	}
	return nil
}

// diagnosticCommands accepts only a single plainly expressed command. In
// Actions groups, lines before the runner's shell metadata are script lines,
// not command output. It returns only output logged after the verified group.
func diagnosticCommands(stepLog string) ([]string, string, bool) {
	var commands []string
	inGroup, metadata, environment, repeated := false, false, false, false
	lines := strings.Split(stepLog, "\n")
	for index, line := range lines {
		line = strings.TrimSpace(line)
		if inGroup {
			if line == "##[endgroup]" {
				if !metadata {
					return nil, "", true
				}
				return commands, strings.Join(lines[index+1:], "\n"), false
			}
			if diagnosticShellMetadata.MatchString(line) && !metadata {
				metadata = true
				continue
			}
			if metadata && line == "env:" && !environment {
				environment = true
				continue
			}
			if !metadata && !repeated && line == commands[0] {
				repeated = true
				continue
			}
			if line != "" && (!metadata || !environment || strings.HasPrefix(line, "shell:")) {
				return nil, "", true
			}
			continue
		}
		if body, ok := strings.CutPrefix(line, "##[group]Run "); ok {
			body = strings.TrimSpace(body)
			commands = append(commands, body)
			if !diagnosticSimpleCommand.MatchString(body) || len(commands) > 1 {
				return nil, "", true
			}
			inGroup, metadata, environment, repeated = true, false, false, false
		}
	}
	return commands, "", inGroup
}

func findRuntimeCommandEvidence(commands []string) ([]runtimeCommandEvidence, map[RuntimeDiagnosticTool]struct{}) {
	var evidence []runtimeCommandEvidence
	tools := make(map[RuntimeDiagnosticTool]struct{})
	for _, body := range commands {
		fields := strings.Fields(body)
		if len(fields) == 0 {
			continue
		}
		executable := commandExecutable(fields[0])
		if runtime := runtimeForExecutable(executable); runtime != nil {
			tools[runtime.diagnosticTool] = struct{}{}
			operation, key, hasOperation := runtimeOperation(runtime, fields)
			supported := false
			for _, rule := range runtime.diagnosticRules {
				if rule.operation == operation && operation != "" {
					supported = true
					break
				}
			}
			evidence = append(evidence, runtimeCommandEvidence{
				tool:         runtime.diagnosticTool,
				runtime:      runtime,
				operation:    operation,
				operationKey: key,
				hasOperation: hasOperation,
				unsupported:  hasOperation && !supported,
			})
			continue
		}
		if tool := unsupportedToolForExecutable(executable); tool != "" {
			tools[tool] = struct{}{}
			evidence = append(evidence, runtimeCommandEvidence{
				tool:         tool,
				operationKey: strings.ToLower(strings.Join(fields[1:], " ")),
				hasOperation: len(fields) > 1,
				unsupported:  len(fields) > 1,
			})
		}
	}
	return evidence, tools
}

func diagnosticEvidence(stepLog string) (map[string]RuntimeDiagnosticClassifier, map[RuntimeDiagnosticTool]struct{}) {
	found := make(map[string]RuntimeDiagnosticClassifier)
	tools := make(map[RuntimeDiagnosticTool]struct{})
	for _, runtime := range knownRuntimes {
		if runtime.diagnosticTool == "" {
			continue
		}
		seenPatterns := make(map[string]struct{})
		for _, rule := range runtime.diagnosticRules {
			for _, pattern := range rule.patterns {
				key := string(pattern.category) + "\x00" + string(pattern.code)
				if _, exists := seenPatterns[key]; exists {
					continue
				}
				seenPatterns[key] = struct{}{}
				if !pattern.pattern.MatchString(stepLog) {
					continue
				}
				found[key] = RuntimeDiagnosticClassifier{
					RecordVersion: RuntimeDiagnosticRecordVersionV1,
					RuntimeID:     RuntimeDiagnosticRuntimeIdentifier(runtime.ID),
					Tool:          runtime.diagnosticTool,
					Category:      pattern.category,
					NativeCode:    pattern.code,
				}
				tools[runtime.diagnosticTool] = struct{}{}
			}
		}
	}

	return found, tools
}

// ClassifyRuntimeDiagnostic inspects one step log. It returns only enum values.
// Unsupported is reserved for a positively identified tool and operation that
// has no registered classifier; unrelated or partial content is incomplete.
func ClassifyRuntimeDiagnostic(stepLog string) RuntimeDiagnosticClassification {
	stepLog = stripDiagnosticTimestamps(stepLog)
	commands, commandOutput, ambiguous := diagnosticCommands(stepLog)
	if ambiguous {
		return RuntimeDiagnosticClassification{Status: RuntimeDiagnosticStatusConflict, Reason: RuntimeDiagnosticReasonAmbiguousCommand}
	}
	commandEvidence, commandTools := findRuntimeCommandEvidence(commands)
	diagnostics, diagnosticTools := diagnosticEvidence(commandOutput)
	tools := make(map[RuntimeDiagnosticTool]struct{})
	for tool := range commandTools {
		tools[tool] = struct{}{}
	}
	for tool := range diagnosticTools {
		tools[tool] = struct{}{}
	}
	if len(tools) > 1 {
		return RuntimeDiagnosticClassification{Status: RuntimeDiagnosticStatusConflict, Reason: RuntimeDiagnosticReasonConflictingEvidence}
	}

	operationEvidence := make(map[string]runtimeCommandEvidence)
	for _, item := range commandEvidence {
		if item.hasOperation {
			operationEvidence[string(item.tool)+"\x00"+item.operationKey] = item
		}
	}
	if len(operationEvidence) > 1 {
		return RuntimeDiagnosticClassification{Status: RuntimeDiagnosticStatusConflict, Reason: RuntimeDiagnosticReasonConflictingEvidence}
	}
	if len(diagnostics) > 1 {
		return RuntimeDiagnosticClassification{Status: RuntimeDiagnosticStatusConflict, Reason: RuntimeDiagnosticReasonConflictingDiagnostics}
	}
	if len(operationEvidence) == 1 {
		for _, item := range operationEvidence {
			if item.unsupported {
				return RuntimeDiagnosticClassification{
					Status:          RuntimeDiagnosticStatusUnsupported,
					Reason:          RuntimeDiagnosticReasonUnsupportedOperation,
					UnsupportedTool: item.tool,
				}
			}
		}
	}
	if len(tools) == 0 {
		return RuntimeDiagnosticClassification{Status: RuntimeDiagnosticStatusIncomplete, Reason: RuntimeDiagnosticReasonMissingEvidence}
	}
	if len(operationEvidence) != 1 {
		return RuntimeDiagnosticClassification{Status: RuntimeDiagnosticStatusIncomplete, Reason: RuntimeDiagnosticReasonMissingEvidence}
	}
	if len(diagnostics) != 1 {
		return RuntimeDiagnosticClassification{Status: RuntimeDiagnosticStatusIncomplete, Reason: RuntimeDiagnosticReasonMissingEvidence}
	}

	var command runtimeCommandEvidence
	for _, item := range operationEvidence {
		command = item
	}
	var diagnostic RuntimeDiagnosticClassifier
	for _, item := range diagnostics {
		diagnostic = item
	}
	if command.operation == "" || command.tool != diagnostic.Tool {
		return RuntimeDiagnosticClassification{Status: RuntimeDiagnosticStatusConflict, Reason: RuntimeDiagnosticReasonConflictingEvidence}
	}
	diagnostic.Operation = command.operation
	return RuntimeDiagnosticClassification{
		Status:     RuntimeDiagnosticStatusClassified,
		Reason:     RuntimeDiagnosticReasonClassified,
		Diagnostic: &diagnostic,
	}
}
