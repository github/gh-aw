package workflow

import (
	"errors"
	"fmt"
	"path"
	"regexp"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/actions"
)

const behaviorPackageManagerPip = "pip"

var (
	pythonRequirementName      = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
	pythonRequirementVersion   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9.+!_-]*$`)
	pythonRequirementSHA256    = regexp.MustCompile(`^[0-9a-f]{64}$`)
	pythonPackageNameSeparator = regexp.MustCompile(`[-_.]+`)
	pythonPackagesEngineID     = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)
)

// normalizePythonPackageName applies the PEP 503 name normalization.
func normalizePythonPackageName(name string) string {
	return strings.ToLower(pythonPackageNameSeparator.ReplaceAllString(name, "-"))
}

// pythonPackagesRoot is mounted into the agent sandbox and is not uploaded as an artifact.
func pythonPackagesRoot(engineID string, data *EngineRun) string {
	if data != nil && workflowRunPhase(data) == runPhaseDetection {
		// runner.temp/gh-aw is mounted read-only at the same path in AWF,
		// including when the Docker daemon cannot see the runner's /tmp.
		return path.Join(constants.GhAwRootDir, "agent", engineID+"-python")
	}
	return constants.TmpGhAwAgentDir + engineID + "-python"
}

func pythonPackagesSitePath(engineID string, data *EngineRun) string {
	return path.Join(pythonPackagesRoot(engineID, data), "site-packages")
}

func (e *BehaviorDefinedEngine) pipInstallation() *EngineInstallationDefinition {
	behavior := e.behavior()
	if behavior == nil || behavior.Installation == nil || behavior.Installation.PackageManager != behaviorPackageManagerPip ||
		len(behavior.Installation.Requirements) == 0 {
		return nil
	}
	return behavior.Installation
}

func pipInstallationVersion(def *EngineDefinition, install *EngineInstallationDefinition) string {
	if install.Version != "" {
		return install.Version
	}
	return def.Version
}

// validatePipInstallation requires complete, exactly pinned, hash-locked
// requirements that include the engine package at the engine version.
// A pip installation without requirements remains metadata for engines that
// install themselves in custom steps.
func validatePipInstallation(def *EngineDefinition) error {
	install := def.Behaviors.Installation
	if install == nil {
		return nil
	}
	if len(install.Requirements) == 0 {
		if len(install.ExcludeDependencies) > 0 {
			return errors.New("'exclude-dependencies' requires hash-locked pip 'requirements'")
		}
		return nil
	}
	if install.PackageManager != behaviorPackageManagerPip {
		return errors.New("'requirements' requires package-manager 'pip'")
	}
	if !pythonPackagesEngineID.MatchString(def.ID) {
		return fmt.Errorf("engine id %q must contain only lowercase letters, digits, and hyphens to use pip installation", def.ID)
	}
	if install.PackageName == "" {
		return errors.New("pip installation requires 'package-name'")
	}
	version := pipInstallationVersion(def, install)
	if version == "" {
		return errors.New("pip installation requires 'version' or an engine version")
	}
	packageName := normalizePythonPackageName(install.PackageName)
	seen := make(map[string]struct{})
	foundPackage := false
	for index, requirement := range install.Requirements {
		switch {
		case !pythonRequirementName.MatchString(requirement.Name):
			return fmt.Errorf("pip requirements[%d].name %q is not a valid distribution name", index, requirement.Name)
		case !pythonRequirementVersion.MatchString(requirement.Version):
			return fmt.Errorf("pip requirements[%d] (%s).version %q must be an exact version", index, requirement.Name, requirement.Version)
		case !pythonRequirementSHA256.MatchString(requirement.SHA256):
			return fmt.Errorf("pip requirements[%d] (%s).sha256 must be 64 lowercase hex characters", index, requirement.Name)
		}
		name := normalizePythonPackageName(requirement.Name)
		if _, duplicate := seen[name]; duplicate {
			return fmt.Errorf("pip requirements[%d] duplicates package %q", index, requirement.Name)
		}
		seen[name] = struct{}{}
		if name == packageName {
			if requirement.Version != version {
				return fmt.Errorf("pip requirements pin %s==%s, but the engine version is %s", requirement.Name, requirement.Version, version)
			}
			foundPackage = true
		}
	}
	if !foundPackage {
		return fmt.Errorf("pip requirements must pin package %q at version %s", install.PackageName, version)
	}
	excluded := make(map[string]struct{})
	for _, dependency := range install.ExcludeDependencies {
		if !pythonRequirementName.MatchString(dependency) {
			return fmt.Errorf("pip exclude-dependencies entry %q is not a valid distribution name", dependency)
		}
		name := normalizePythonPackageName(dependency)
		if _, pinned := seen[name]; pinned {
			return fmt.Errorf("pip exclude-dependencies cannot exclude pinned package %q", dependency)
		}
		if _, duplicate := excluded[name]; duplicate {
			return fmt.Errorf("pip exclude-dependencies duplicates package %q", dependency)
		}
		excluded[name] = struct{}{}
	}
	return nil
}

func validatePipInstallationRuntime(def *EngineDefinition, workflowData *WorkflowData) error {
	if def == nil || def.Behaviors == nil || def.Behaviors.Installation == nil ||
		len(def.Behaviors.Installation.ExcludeDependencies) == 0 {
		return nil
	}

	minimumVersion := "0.13.14"
	if workflowData != nil {
		version := workflowData.Runtimes.Merged["uv"].Version
		if version != "" && !strings.EqualFold(version, "latest") {
			if versionAtLeast(version, "", minimumVersion) {
				return nil
			}
			return fmt.Errorf("engine definition %q behaviors.installation.exclude-dependencies requires runtimes.uv.version %s or newer; found %q", def.ID, minimumVersion, version)
		}
	}
	return fmt.Errorf("engine definition %q behaviors.installation.exclude-dependencies requires an explicitly pinned runtimes.uv.version of %s or newer", def.ID, minimumVersion)
}

// pipRequirementsLines renders the requirements in pip's hash-checking format.
func pipRequirementsLines(requirements []EnginePythonRequirement) []string {
	lines := make([]string, 0, len(requirements))
	for _, requirement := range requirements {
		lines = append(lines, requirement.Name+"=="+requirement.Version+" --hash=sha256:"+requirement.SHA256)
	}
	return lines
}

const pipInstalledVersionCheck = `import os
import re
import sys
from importlib.metadata import distributions

normalize = lambda name: re.sub(r"[-_.]+", "-", name).lower()
name = os.environ["GH_AW_PYTHON_PACKAGE"]
expected = os.environ["GH_AW_PYTHON_PACKAGE_VERSION"]
found = [d.version for d in distributions(path=[os.environ["GH_AW_PYTHON_PACKAGES"]]) if normalize(d.metadata["Name"]) == normalize(name)]
if found != [expected]:
    sys.exit(f"Installed {name} versions {found} do not match the required version {expected}; update the hash-locked requirements with engine.version")
print(f"Verified {name}=={expected}")`

// buildPipInstallationSteps resolves hash-locked, binary-only requirements
// before the agent sandbox starts.
func (e *BehaviorDefinedEngine) buildPipInstallationSteps(install *EngineInstallationDefinition, workflowData *EngineRun) installation {
	version := pipInstallationVersion(e.definition, install)
	if workflowData != nil && workflowData.EngineConfig() != nil && workflowData.EngineConfig().Version != "" {
		version = workflowData.EngineConfig().Version
	}
	stepName := install.StepName
	if stepName == "" {
		stepName = "Install " + e.definition.DisplayName + " Python packages"
	}
	root := pythonPackagesRoot(e.definition.ID, workflowData)
	site := pythonPackagesSitePath(e.definition.ID, workflowData)
	requirementsFile := path.Join(root, "requirements.txt")
	rootArg, siteArg, requirementsArg := root, site, requirementsFile
	if workflowData != nil && workflowRunPhase(workflowData) == runPhaseDetection {
		// Paths with runner.temp belong in step env, not shell interpolation.
		rootArg = `"${GH_AW_PYTHON_PACKAGES%/site-packages}"`
		siteArg = `"$GH_AW_PYTHON_PACKAGES"`
		requirementsArg = path.Join(rootArg, "requirements.txt")
	}
	var step actions.RunStep
	step.Name = stepName
	step.SetEnv("GH_AW_PYTHON_PACKAGES", actions.Literal(site))
	step.SetEnv("GH_AW_PYTHON_PACKAGE", actions.Literal(install.PackageName))
	step.SetEnv("GH_AW_PYTHON_PACKAGE_VERSION", actions.Literal(version))
	step.SetEnv("GH_AW_PYTHON_REQUIREMENTS", actions.Literal(strings.Join(pipRequirementsLines(install.Requirements), "\n")+"\n"))
	if len(install.ExcludeDependencies) > 0 {
		step.SetEnv("GH_AW_PYTHON_EXCLUDES", actions.Literal(strings.Join(install.ExcludeDependencies, "\n")+"\n"))
	}
	step.SetEnv("GH_AW_PYTHON_VERSION_CHECK", actions.Literal(pipInstalledVersionCheck+"\n"))
	script := []string{
		"set -euo pipefail",
		"rm -rf " + rootArg,
		"mkdir -p " + siteArg,
		`printf '%s' "$GH_AW_PYTHON_REQUIREMENTS" > ` + requirementsArg,
	}
	if len(install.ExcludeDependencies) > 0 {
		excludesArg := path.Join(rootArg, "excludes.txt")
		script = append(script,
			`printf '%s' "$GH_AW_PYTHON_EXCLUDES" > `+excludesArg,
			`cd "$RUNNER_TEMP"`,
			`uv --no-config --no-cache --no-progress pip install --no-python-downloads --python "$(command -v python3)" \`,
			"  --excludes "+excludesArg+" \\",
		)
	} else {
		script = append(script, "python3 -I -m pip install --quiet --isolated --disable-pip-version-check --no-input --no-cache-dir \\")
	}
	script = append(script,
		"  --only-binary=:all: --require-hashes \\",
		`  --target "$GH_AW_PYTHON_PACKAGES" --requirement `+requirementsArg,
		`python3 -I -c "$GH_AW_PYTHON_VERSION_CHECK"`,
	)
	step.Run = strings.Join(script, "\n") + "\n"
	steps := installation{{typed: step}}
	if install.VerifyCommand != "" {
		verifyName := install.VerifyStepName
		if verifyName == "" {
			verifyName = "Verify " + e.definition.DisplayName + " installation"
		}
		verify := actions.RunStep{Run: install.VerifyCommand}
		verify.Name = verifyName
		verify.SetEnv("GH_AW_PYTHON_PACKAGES", actions.Literal(site))
		steps = append(steps, installStep{typed: verify})
	}
	return steps
}
