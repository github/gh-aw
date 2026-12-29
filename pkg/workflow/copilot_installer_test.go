//go:build !integration

package workflow

import (
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/feature/workflowpolicy"
	"github.com/stretchr/testify/require"
)

func TestCopilotSDKCompanionCLIPin(t *testing.T) {
	t.Parallel()

	const sdkDigest = "9c6645bbda3dee56b9d0059a654de521f7a117ec08719c84f1f6652d4ed7a6c9"
	cliOnlyPin := string(constants.DefaultCopilotVersion) + " --checksums-sha256 " + constants.DefaultCopilotChecksumsSHA256
	for _, tt := range []struct {
		name        string
		config      EngineConfig
		wantVersion string
		wantPin     string
	}{
		{"default npm SDK", EngineConfig{CopilotSDK: true}, "1.0.129", "1.0.129 --checksums-sha256 " + sdkDigest},
		{"Node.js driver", EngineConfig{CopilotSDK: true, Driver: "driver.cjs"}, "1.0.129", "1.0.129 --checksums-sha256 " + sdkDigest},
		{"explicit CLI pin", EngineConfig{CopilotSDK: true, Version: "1.0.101", ChecksumsSHA256: testEngineChecksumsPin}, "1.0.101", "1.0.101 --checksums-sha256 " + testEngineChecksumsPin},
		{"explicit CLI expression", EngineConfig{CopilotSDK: true, Version: "${{ inputs.cli-version }}"}, "${{ inputs.cli-version }}", `"${ENGINE_VERSION}"`},
		{"custom npm SDK version", EngineConfig{CopilotSDK: true, CopilotSDKPin: &copilotSDKNPMProjectPin{Version: "2.1.0", SHA256: testEngineChecksumsPin}}, string(constants.DefaultCopilotVersion), cliOnlyPin},
		{"Python SDK driver", EngineConfig{CopilotSDK: true, Driver: "driver.py"}, string(constants.DefaultCopilotVersion), cliOnlyPin},
		{"CLI only", EngineConfig{}, string(constants.DefaultCopilotVersion), cliOnlyPin},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			tt.config.ID = "copilot"
			data := &WorkflowData{DisplayName: "sdk-companion-cli-pin", Engine: &tt.config}
			engine := NewCopilotEngine()
			var lines []string
			for _, step := range engine.GetInstallationSteps(NewMainEngineRun(data)) {
				lines = append(lines, step...)
			}
			require.Contains(t, strings.Join(lines, "\n"), `install_copilot_cli.sh" `+tt.wantPin+" --")
			compiler := NewCompiler()
			registry := compiler.engineRegistry
			require.Equal(t, tt.wantVersion, getInstallationVersion(data, engine, registry))
			require.Equal(t, tt.wantVersion, getVersionForSetup(data, registry))
			require.Equal(t, tt.wantVersion, compiler.collectEngineVersionsForMetadata(data)["copilot"])
		})
	}
}

func TestCopilotInstallerPassesGitHubToken(t *testing.T) {
	t.Parallel()

	for _, version := range []string{"1.0.0", "${{ inputs.engine-version }}"} {
		step := stepsToString(generateCopilotInstallerSteps(version, "Install Copilot", false, "v1.0.0", "", "", "", 3).actions())
		if !strings.Contains(step, "GITHUB_TOKEN: ${{ github.token }}") {
			t.Errorf("Expected installer step for version %q to authenticate GitHub metadata requests, got:\n%s", version, step)
		}
	}
}

func TestCopilotEngineWithVersion(t *testing.T) {
	t.Parallel()

	// engine.version must be honored: when an explicit version is set it should be
	// passed to the installer and compat.json resolution must be skipped.
	engine := NewCopilotEngine()

	customVersion := "1.0.0"
	workflowData := &WorkflowData{
		DisplayName: "test-workflow",
		Engine: &EngineConfig{
			Version: customVersion,
		},
	}

	steps := engine.GetInstallationSteps(NewMainEngineRun(workflowData))

	// EngineConfig.Version must remain as the user-specified value.
	if workflowData.Engine.Version != customVersion {
		t.Fatalf("Expected engine config version to remain %q, got: %q", customVersion, workflowData.Engine.Version)
	}

	// Find the install step
	var installStep string
	for _, step := range steps {
		stepContent := strings.Join(step, "\n")
		if strings.Contains(stepContent, "install_copilot_cli.sh") {
			installStep = stepContent
			break
		}
	}

	if installStep == "" {
		t.Fatal("Could not find install step with install_copilot_cli.sh")
	}

	// Should pass the user-specified version to the installer (compat.json skipped).
	if !strings.Contains(installStep, `install_copilot_cli.sh" `+customVersion) {
		t.Errorf("Expected user-specified version %q in install step, got:\n%s", customVersion, installStep)
	}
	if !strings.Contains(installStep, `GH_AW_COPILOT_MIN_VERSION: "`+string(constants.CopilotSessionIDMinVersion)+`"`) {
		t.Errorf("Expected Copilot CLI feature minimum in install step, got:\n%s", installStep)
	}
	if strings.Contains(installStep, `install_copilot_cli.sh" `+string(constants.DefaultCopilotVersion)) {
		t.Errorf("Expected user-specified version, not default version, in install step:\n%s", installStep)
	}

	// Must pin GH_HOST: github.com to prevent workflow-level GHES overrides from
	// leaking into the Copilot CLI install step.
	if !strings.Contains(installStep, `GH_HOST: "github.com"`) {
		t.Errorf("Install step should pin GH_HOST: github.com to prevent GHES workflow-level overrides, got:\n%s", installStep)
	}
}

func TestCopilotEngineWithoutVersion(t *testing.T) {
	t.Parallel()

	engine := NewCopilotEngine()

	workflowData := &WorkflowData{
		DisplayName: "test-workflow",
		Engine:      &EngineConfig{},
	}

	steps := engine.getInstallationSteps(NewMainEngineRun(workflowData), actionPinServices{compiledVersion: "v0.99.0"}).actions()

	// EngineConfig.Version must remain empty — no normalization mutation.
	if workflowData.Engine.Version != "" {
		t.Fatalf("Expected engine config version to remain empty (no mutation), got: %q", workflowData.Engine.Version)
	}

	// Find the install step
	var installStep string
	for _, step := range steps {
		stepContent := strings.Join(step, "\n")
		if strings.Contains(stepContent, "install_copilot_cli.sh") {
			installStep = stepContent
			break
		}
	}

	if installStep == "" {
		t.Fatal("Could not find install step with install_copilot_cli.sh")
	}

	if !strings.Contains(installStep, `install_copilot_cli.sh" `+string(constants.DefaultCopilotVersion)+` --checksums-sha256 `+constants.DefaultCopilotChecksumsSHA256) {
		t.Errorf("Install step must bind the compiler default version and checksum; got:\n%s", installStep)
	}

	if strings.Contains(installStep, "GH_AW_COMPILED_VERSION:") {
		t.Errorf("Pinned default must not use runtime compatibility resolution; got:\n%s", installStep)
	}

	// Must still pin GH_HOST to github.com.
	if !strings.Contains(installStep, `GH_HOST: "github.com"`) {
		t.Errorf("Install step should pin GH_HOST: github.com to prevent GHES workflow-level overrides, got:\n%s", installStep)
	}
}

func TestCopilotEngineWithWebSearchWithoutPinnedVersionIncludesMinVersion(t *testing.T) {
	t.Parallel()

	engine := NewCopilotEngine()
	workflowData := &WorkflowData{
		DisplayName: "test-workflow",
		Engine:      &EngineConfig{},
		Tools: NewTools(map[string]any{
			"web-search": nil,
		}),
	}

	steps := engine.getInstallationSteps(NewMainEngineRun(workflowData), actionPinServices{compiledVersion: "v0.99.0"}).actions()

	var installStep string
	for _, step := range steps {
		stepContent := strings.Join(step, "\n")
		if strings.Contains(stepContent, "install_copilot_cli.sh") {
			installStep = stepContent
			break
		}
	}

	if installStep == "" {
		t.Fatal("Could not find install step with install_copilot_cli.sh")
	}
	if !strings.Contains(installStep, `GH_AW_COPILOT_MIN_VERSION: "`+string(constants.CopilotSessionIDMinVersion)+`"`) {
		t.Errorf("Copilot model verification requires the session selector minimum, got:\n%s", installStep)
	}
	if !strings.Contains(installStep, `install_copilot_cli.sh" `+string(constants.DefaultCopilotVersion)+` --checksums-sha256 `+constants.DefaultCopilotChecksumsSHA256) {
		t.Errorf("Install step must bind the compiler default version and checksum; got:\n%s", installStep)
	}
}

func TestCopilotEngineWithWebSearchExpressionVersionIncludesMinVersion(t *testing.T) {
	t.Parallel()

	engine := NewCopilotEngine()
	expressionVersion := "${{ inputs.engine-version }}"
	workflowData := &WorkflowData{
		DisplayName: "test-workflow",
		Engine: &EngineConfig{
			Version: expressionVersion,
		},
		Tools: NewTools(map[string]any{
			"web-search": nil,
		}),
	}

	steps := engine.getInstallationSteps(NewMainEngineRun(workflowData), actionPinServices{compiledVersion: "v0.99.0"}).actions()

	var installStep string
	for _, step := range steps {
		stepContent := strings.Join(step, "\n")
		if strings.Contains(stepContent, "install_copilot_cli.sh") {
			installStep = stepContent
			break
		}
	}

	if installStep == "" {
		t.Fatal("Could not find install step with install_copilot_cli.sh")
	}
	if !strings.Contains(installStep, "ENGINE_VERSION: "+expressionVersion) {
		t.Errorf("Expected ENGINE_VERSION env var with expression, got:\n%s", installStep)
	}
	if !strings.Contains(installStep, `GH_AW_COPILOT_MIN_VERSION: "`+string(constants.CopilotSessionIDMinVersion)+`"`) {
		t.Errorf("Copilot model verification requires the session selector minimum, got:\n%s", installStep)
	}
	if !strings.Contains(installStep, `"${ENGINE_VERSION}"`) {
		t.Errorf(`Expected install step to pass resolved ENGINE_VERSION to script, got:\n%s`, installStep)
	}
}

func TestCopilotEngineWithExpressionVersion(t *testing.T) {
	t.Parallel()

	// expression engine.version must be honored: the value must flow through env-var
	// injection (not embedded directly in the shell command) and compat.json must be skipped.
	engine := NewCopilotEngine()

	expressionVersion := "${{ inputs.engine-version }}"
	workflowData := &WorkflowData{
		DisplayName: "test-workflow",
		Engine: &EngineConfig{
			Version: expressionVersion,
		},
	}

	steps := engine.GetInstallationSteps(NewMainEngineRun(workflowData))

	// EngineConfig.Version must remain as the expression value.
	if workflowData.Engine.Version != expressionVersion {
		t.Fatalf("Expected engine config version to remain %q, got: %q", expressionVersion, workflowData.Engine.Version)
	}

	// Find the install step
	var installStep string
	for _, step := range steps {
		stepContent := strings.Join(step, "\n")
		if strings.Contains(stepContent, "install_copilot_cli.sh") {
			installStep = stepContent
			break
		}
	}

	if installStep == "" {
		t.Fatal("Could not find install step with install_copilot_cli.sh")
	}

	// Should use env var injection (not embed expression directly in shell command).
	if !strings.Contains(installStep, "ENGINE_VERSION: "+expressionVersion) {
		t.Errorf("Expected ENGINE_VERSION env var with expression, got:\n%s", installStep)
	}
	if !strings.Contains(installStep, `"${ENGINE_VERSION}"`) {
		t.Errorf(`Expected step to reference "$ENGINE_VERSION" in run command, got:\n%s`, installStep)
	}
	if strings.Contains(installStep, "install_copilot_cli.sh "+expressionVersion) {
		t.Errorf("Expression version should NOT be embedded directly in shell command, got:\n%s", installStep)
	}
}

func TestCopilotEngineWithExpressionVersionAndCompiledVersion(t *testing.T) {
	t.Parallel()

	// When engine.version is an expression AND compiledVersion is set, both ENGINE_VERSION
	// and GH_AW_COMPILED_VERSION must appear in the install step so the script can fall back
	// to compat.json resolution when the expression evaluates to an empty string at runtime.
	engine := NewCopilotEngine()

	expressionVersion := "${{ inputs.engine-version }}"
	workflowData := &WorkflowData{
		DisplayName: "test-workflow",
		Engine: &EngineConfig{
			Version: expressionVersion,
		},
	}

	steps := engine.getInstallationSteps(NewMainEngineRun(workflowData), actionPinServices{compiledVersion: "v0.99.0"}).actions()

	var installStep string
	for _, step := range steps {
		stepContent := strings.Join(step, "\n")
		if strings.Contains(stepContent, "install_copilot_cli.sh") {
			installStep = stepContent
			break
		}
	}

	if installStep == "" {
		t.Fatal("Could not find install step with install_copilot_cli.sh")
	}

	if !strings.Contains(installStep, "ENGINE_VERSION: "+expressionVersion) {
		t.Errorf("Expected ENGINE_VERSION env var with expression, got:\n%s", installStep)
	}
	if !strings.Contains(installStep, `GH_AW_COMPILED_VERSION: "v0.99.0"`) {
		t.Errorf("Expected GH_AW_COMPILED_VERSION env var when CompiledVersion is set, got:\n%s", installStep)
	}
}

func TestCopilotEngineWithVersionAndByokFeature(t *testing.T) {
	t.Parallel()

	// engine.version must be honored even when the BYOK feature flag is enabled.
	engine := NewCopilotEngine()
	workflowData := &WorkflowData{
		DisplayName: "test-workflow",
		Engine: &EngineConfig{
			Version: "1.0.0",
		},
		WorkflowPolicy: workflowpolicy.Resolved{Features: map[string]any{
			string(constants.ByokCopilotFeatureFlag): true,
		}},
	}

	steps := engine.GetInstallationSteps(NewMainEngineRun(workflowData))

	var installStep string
	for _, step := range steps {
		stepContent := strings.Join(step, "\n")
		if strings.Contains(stepContent, "install_copilot_cli.sh") {
			installStep = stepContent
			break
		}
	}

	if installStep == "" {
		t.Fatal("Could not find install step with install_copilot_cli.sh")
	}

	if !strings.Contains(installStep, `install_copilot_cli.sh" 1.0.0`) {
		t.Errorf("Expected user-specified version in install step, got:\n%s", installStep)
	}
	if strings.Contains(installStep, `install_copilot_cli.sh" `+string(constants.DefaultCopilotVersion)) {
		t.Errorf("Expected user-specified version, not default version, in install step:\n%s", installStep)
	}
}
