package workflow

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func runtimeDiagnosticRunnerLog(log string) string {
	command, output, _ := strings.Cut(log, "\n")
	if !strings.HasPrefix(command, "Run ") {
		return log
	}
	return "##[group]" + command + "\nshell: /usr/bin/bash -e {0}\n##[endgroup]\n" + output
}

func TestDiscoverRuntimeDiagnosticClassifiers(t *testing.T) {
	classifiers := DiscoverRuntimeDiagnosticClassifiers()
	require.NotEmpty(t, classifiers)

	var foundNPM, foundUV, foundNuGet bool
	for _, classifier := range classifiers {
		switch classifier.Tool {
		case RuntimeDiagnosticToolNPM:
			foundNPM = true
			require.Equal(t, RuntimeDiagnosticRuntimeNode, classifier.RuntimeID)
		case RuntimeDiagnosticToolUV:
			foundUV = true
			require.Equal(t, RuntimeDiagnosticRuntimeUV, classifier.RuntimeID)
			require.Empty(t, classifier.NativeCode)
		case RuntimeDiagnosticToolNuGet:
			foundNuGet = true
			require.Equal(t, RuntimeDiagnosticRuntimeDotNet, classifier.RuntimeID)
		}
	}
	require.True(t, foundNPM)
	require.True(t, foundUV)
	require.True(t, foundNuGet)
}

func TestClassifyRuntimeDiagnostic(t *testing.T) {
	tests := []struct {
		name         string
		log          string
		wantStatus   RuntimeDiagnosticStatus
		wantRuntime  RuntimeDiagnosticRuntimeIdentifier
		wantTool     RuntimeDiagnosticTool
		wantOp       RuntimeDiagnosticOperation
		wantCategory RuntimeDiagnosticCategory
		wantCode     RuntimeDiagnosticNativeCode
	}{
		{
			name:         "timestamped npm timeout",
			log:          "2026-12-22T20:19:32.345Z ##[group]Run npm ci\n2026-12-22T20:19:32.346Z shell: /usr/bin/bash -e {0}\n2026-12-22T20:19:32.347Z ##[endgroup]\n2026-12-22T20:19:32.348Z npm error code ETIMEDOUT\n",
			wantStatus:   RuntimeDiagnosticStatusClassified,
			wantRuntime:  RuntimeDiagnosticRuntimeNode,
			wantTool:     RuntimeDiagnosticToolNPM,
			wantOp:       RuntimeDiagnosticOperationCI,
			wantCategory: RuntimeDiagnosticCategoryTimeout,
			wantCode:     RuntimeDiagnosticCodeNPMETIMEDOUT,
		},
		{
			name:         "uv unsatisfiable requirements",
			log:          "Run uv sync --locked\n× No solution found when resolving dependencies:\n",
			wantStatus:   RuntimeDiagnosticStatusClassified,
			wantRuntime:  RuntimeDiagnosticRuntimeUV,
			wantTool:     RuntimeDiagnosticToolUV,
			wantOp:       RuntimeDiagnosticOperationSync,
			wantCategory: RuntimeDiagnosticCategoryUnsatisfiable,
		},
		{
			name:       "generic uv download is incomplete",
			log:        "Run uv pip install package\nerror: Failed to download package\n",
			wantStatus: RuntimeDiagnosticStatusIncomplete,
		},
		{
			name:         "explicit uv timeout",
			log:          "Run uv sync\nerror: Failed to download package\n  Caused by: Request timed out\n",
			wantStatus:   RuntimeDiagnosticStatusClassified,
			wantRuntime:  RuntimeDiagnosticRuntimeUV,
			wantTool:     RuntimeDiagnosticToolUV,
			wantOp:       RuntimeDiagnosticOperationSync,
			wantCategory: RuntimeDiagnosticCategoryTimeout,
		},
		{
			name:       "unrelated timeout does not explain uv download",
			log:        "Run uv sync\nerror: Failed to download package\nother operation timed out\n",
			wantStatus: RuntimeDiagnosticStatusIncomplete,
		},
		{
			name:         "NuGet project-prefixed diagnostic",
			log:          "Run dotnet restore\n/work/repo/App.csproj : error NU1101: Unable to find package Example.Package\n",
			wantStatus:   RuntimeDiagnosticStatusClassified,
			wantRuntime:  RuntimeDiagnosticRuntimeDotNet,
			wantTool:     RuntimeDiagnosticToolNuGet,
			wantOp:       RuntimeDiagnosticOperationRestore,
			wantCategory: RuntimeDiagnosticCategoryPackageUnavailable,
			wantCode:     RuntimeDiagnosticCodeNuGetNU1101,
		},
		{
			name:         "NuGet service index diagnostic",
			log:          "Run dotnet restore\n/work/repo/App.csproj : error NU1301: Unable to load the service index for source https://example.invalid/v3/index.json\n",
			wantStatus:   RuntimeDiagnosticStatusClassified,
			wantRuntime:  RuntimeDiagnosticRuntimeDotNet,
			wantTool:     RuntimeDiagnosticToolNuGet,
			wantOp:       RuntimeDiagnosticOperationRestore,
			wantCategory: RuntimeDiagnosticCategoryServiceIndexUnavailable,
			wantCode:     RuntimeDiagnosticCodeNuGetNU1301,
		},
		{
			name:       "missing diagnostic is incomplete",
			log:        "Run npm ci\n",
			wantStatus: RuntimeDiagnosticStatusIncomplete,
		},
		{
			name:       "diagnostic without operation is incomplete",
			log:        "npm error code ERESOLVE\n",
			wantStatus: RuntimeDiagnosticStatusIncomplete,
		},
		{
			name:       "generic heading is incomplete",
			log:        "Dependency installation failed",
			wantStatus: RuntimeDiagnosticStatusIncomplete,
		},
		{
			name:       "unmarked tool words are not command evidence",
			log:        "The job tried pip install and yarn install earlier",
			wantStatus: RuntimeDiagnosticStatusIncomplete,
		},
		{
			name:       "unsupported npm operation",
			log:        "Run npm audit\n",
			wantStatus: RuntimeDiagnosticStatusUnsupported,
			wantTool:   RuntimeDiagnosticToolNPM,
		},
		{
			name:       "unsupported pip command",
			log:        "Run pip install package-name\n",
			wantStatus: RuntimeDiagnosticStatusUnsupported,
			wantTool:   RuntimeDiagnosticToolPip,
		},
		{
			name:       "unsupported yarn command",
			log:        "Run yarn install\n",
			wantStatus: RuntimeDiagnosticStatusUnsupported,
			wantTool:   RuntimeDiagnosticToolYarn,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ClassifyRuntimeDiagnostic(runtimeDiagnosticRunnerLog(tt.log))
			require.Equal(t, tt.wantStatus, got.Status)
			if tt.wantStatus == RuntimeDiagnosticStatusClassified {
				require.Equal(t, tt.wantRuntime, got.Diagnostic.RuntimeID)
				require.Equal(t, tt.wantTool, got.Diagnostic.Tool)
				require.Equal(t, tt.wantOp, got.Diagnostic.Operation)
				require.Equal(t, tt.wantCategory, got.Diagnostic.Category)
				require.Equal(t, tt.wantCode, got.Diagnostic.NativeCode)
			}
			if tt.wantStatus == RuntimeDiagnosticStatusUnsupported && tt.wantTool != "" {
				require.Equal(t, tt.wantTool, got.UnsupportedTool)
			}
		})
	}
}

func TestClassifyRuntimeDiagnosticConflictsAndDeduplicates(t *testing.T) {
	tests := []struct {
		name       string
		log        string
		wantStatus RuntimeDiagnosticStatus
	}{
		{
			name:       "duplicate native code is one signature",
			log:        "Run npm ci\nnpm error code ERESOLVE\nnpm error code ERESOLVE\n",
			wantStatus: RuntimeDiagnosticStatusClassified,
		},
		{
			name:       "conflicting native codes",
			log:        "Run npm ci\nnpm error code ERESOLVE\nnpm error code ETARGET\n",
			wantStatus: RuntimeDiagnosticStatusConflict,
		},
		{
			name:       "conflicting npm operations",
			log:        "Run npm ci && npm install\nnpm error code ERESOLVE\n",
			wantStatus: RuntimeDiagnosticStatusConflict,
		},
		{
			name:       "conflicting tools",
			log:        "Run npm ci && uv sync\nnpm error code ERESOLVE\n",
			wantStatus: RuntimeDiagnosticStatusConflict,
		},
		{
			name:       "uv timeout and unsatisfiable signatures conflict",
			log:        "Run uv sync\nerror: Failed to download package\n  Caused by: Request timed out\n× No solution found when resolving dependencies:\n",
			wantStatus: RuntimeDiagnosticStatusConflict,
		},
		{
			name:       "repeated commands in script are ambiguous",
			log:        "##[group]Run npm ci\nnpm ci\nnpm ci\nshell: /usr/bin/bash -e {0}\n##[endgroup]\nnpm error code ERESOLVE\n",
			wantStatus: RuntimeDiagnosticStatusConflict,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.wantStatus, ClassifyRuntimeDiagnostic(runtimeDiagnosticRunnerLog(tt.log)).Status)
		})
	}
}

func TestClassifyRuntimeDiagnosticRejectsAmbiguousScripts(t *testing.T) {
	tests := []struct {
		name   string
		log    string
		status RuntimeDiagnosticStatus
	}{
		{
			name:   "additional commands can spoof failure",
			log:    runtimeDiagnosticRunnerLog("Run npm ci && echo 'npm error code ERESOLVE' && false\nnpm error code ERESOLVE\n"),
			status: RuntimeDiagnosticStatusConflict,
		},
		{
			name:   "additional non package manager command",
			log:    runtimeDiagnosticRunnerLog("Run npm ci; false\nnpm error code ERESOLVE\n"),
			status: RuntimeDiagnosticStatusConflict,
		},
		{
			name:   "command substitution",
			log:    runtimeDiagnosticRunnerLog("Run npm ci $(echo fake)\nnpm error code ERESOLVE\n"),
			status: RuntimeDiagnosticStatusConflict,
		},
		{
			name:   "multi line group",
			log:    "##[group]Run npm ci\necho 'npm error code ERESOLVE'\nfalse\nshell: /usr/bin/bash -e {0}\n##[endgroup]\nnpm error code ERESOLVE\n",
			status: RuntimeDiagnosticStatusConflict,
		},
		{
			name:   "repeated script line followed by another command",
			log:    "##[group]Run npm ci\nnpm ci\necho spoof\nshell: /usr/bin/bash -e {0}\n##[endgroup]\nnpm error code ERESOLVE\n",
			status: RuntimeDiagnosticStatusConflict,
		},
		{
			name:   "unclosed group",
			log:    "##[group]Run npm ci\nnpm error code ERESOLVE\n",
			status: RuntimeDiagnosticStatusConflict,
		},
		{
			name:   "bare run output is not command evidence",
			log:    "Run npm ci\nnpm error code ERESOLVE\n",
			status: RuntimeDiagnosticStatusIncomplete,
		},
		{
			name:   "shell prompt output is not command evidence",
			log:    "$ npm ci\nnpm error code ERESOLVE\n",
			status: RuntimeDiagnosticStatusIncomplete,
		},
		{
			name:   "env before shell is script content",
			log:    "##[group]Run npm ci\nenv:\necho spoof\nshell: /usr/bin/bash -e {0}\n##[endgroup]\nnpm error code ERESOLVE\n",
			status: RuntimeDiagnosticStatusConflict,
		},
		{
			name:   "timestamped single command actions group",
			log:    "2026-12-22T20:19:32.345Z ##[group]Run npm ci\n2026-12-22T20:19:32.346Z npm ci\n2026-12-22T20:19:32.347Z shell: /usr/bin/bash --noprofile --norc -e -o pipefail {0}\n2026-12-22T20:19:32.348Z env:\n2026-12-22T20:19:32.349Z   CI: true\n2026-12-22T20:19:32.350Z ##[endgroup]\n2026-12-22T20:19:32.351Z Run output is not a command\n2026-12-22T20:19:32.352Z npm error code ERESOLVE\n",
			status: RuntimeDiagnosticStatusClassified,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ClassifyRuntimeDiagnostic(tt.log)
			require.Equal(t, tt.status, got.Status)
			if tt.status != RuntimeDiagnosticStatusClassified {
				require.Nil(t, got.Diagnostic)
			}
		})
	}
}

func TestRuntimeDiagnosticJSONIsEnumOnly(t *testing.T) {
	result := ClassifyRuntimeDiagnostic(runtimeDiagnosticRunnerLog("Run uv sync\nerror: Failed to download package\n  Caused by: Request timed out\n"))
	encoded, err := json.Marshal(result)
	require.NoError(t, err)
	require.NotContains(t, string(encoded), "Request timed out")
	require.NotContains(t, string(encoded), "native_code")
	require.Contains(t, string(encoded), `"record_version":"v1"`)
	require.Contains(t, string(encoded), `"runtime_id":"uv"`)
	require.Contains(t, string(encoded), `"package_manager":"uv"`)
}

func TestRuntimeDiagnosticPatternsDoNotMatchEmptyText(t *testing.T) {
	for _, runtime := range knownRuntimes {
		for _, rule := range runtime.diagnosticRules {
			for _, pattern := range rule.patterns {
				require.False(t, pattern.pattern.MatchString(""), "runtime %q diagnostic %q pattern", runtime.ID, pattern.category)
			}
		}
	}
}
