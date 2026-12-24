// This file generates GitHub Actions steps required to prepare AWF's preview
// cloud-hypervisor microVM runtime for primary agents and enclaves.

package workflow

import (
	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/actions"
)

var cloudHypervisorInstallLog = logger.New("workflow:cloud_hypervisor_install")

func generateCloudHypervisorKVMAccessStep() actions.RunStep {
	cloudHypervisorInstallLog.Print("Generating cloud-hypervisor KVM access step")
	step := actions.RunStep{Run: `bash "${RUNNER_TEMP}/gh-aw/actions/cloud_hypervisor_kvm_access.sh"`}
	step.Name = "Grant runner access to KVM"
	step.If = actions.Context("runner.environment == 'github-hosted'")
	return step
}

func generateCloudHypervisorHostPreflightStep(data *EngineRun) actions.RunStep {
	cloudHypervisorInstallLog.Print("Generating cloud-hypervisor host eligibility preflight step")
	step := actions.RunStep{Run: `bash "${RUNNER_TEMP}/gh-aw/actions/cloud_hypervisor_host_preflight.sh"`}
	step.Name = "Check host eligibility for cloud-hypervisor"
	if !canAttemptSelfHostedEnclaves(data) {
		step.If = actions.Context("runner.environment == 'github-hosted'")
	}
	return step
}

// Labels and runner groups do not always identify the actual runner at compile time.
func generateMicroVMRunnerGuard(data *EngineRun) actions.Step {
	var reason string
	switch {
	case hasCloudHypervisorEnclaves(data) && !canAttemptSelfHostedEnclaves(data):
		reason = selfHostedEnclaveRequirement
	case !isCloudHypervisorRuntime(getAgentConfig(data)) && !isNVXRuntime(getAgentConfig(data)):
		return nil
	case getAgentConfig(data).Command != "":
		reason = "Remove sandbox.agent.command to use the verified AWF release on a self-hosted microVM runner."
	case !supportsSelfHostedMicroVM(data):
		reason = "Set sandbox.agent.version to a concrete AWF release " + string(constants.AWFSelfHostedMicroVMMinVersion) + " or newer for self-hosted microVM runners."
	default:
		return nil
	}
	step := actions.RunStep{Run: `echo "::error::` + reason + "\"\nexit 1\n"}
	step.Name = "Check microVM runner compatibility"
	step.If = actions.Context("runner.environment != 'github-hosted'")
	return step
}

func generateCloudHypervisorBundleSetupStep(awfVersion string) actions.RunStep {
	cloudHypervisorInstallLog.Printf("Generating cloud-hypervisor bundle setup step for AWF version %q", awfVersion)
	step := actions.RunStep{Run: `bash "${RUNNER_TEMP}/gh-aw/actions/cloud_hypervisor_setup_bundle.sh"`}
	step.Name = "Download and verify cloud-hypervisor bundle"
	step.ID = "cloud-hypervisor-bundle"
	step.SetEnv("GH_AW_AWF_VERSION", actions.Literal(awfVersion))
	return step
}

func generateCloudHypervisorEnclaveArtifactsStep() actions.RunStep {
	step := actions.RunStep{Run: `bash "${RUNNER_TEMP}/gh-aw/actions/cloud_hypervisor_setup_enclave_artifacts.sh"`}
	step.Name = "Download and verify cloud-hypervisor enclave artifacts"
	step.SetEnv("GH_TOKEN", actions.Literal("${{ github.token }}"))
	step.SetEnv("GH_AW_AWF_VERSION", actions.Literal("${{ steps.cloud-hypervisor-bundle.outputs.release_tag }}"))
	return step
}

func appendCloudHypervisorSetupSteps(steps installation, workflowData *EngineRun) installation {
	if !isCloudHypervisorRuntime(getAgentConfig(workflowData)) && !hasCloudHypervisorEnclaves(workflowData) {
		return steps
	}

	steps = append(steps, installStep{typed: generateCloudHypervisorKVMAccessStep()})
	steps = append(steps, installStep{typed: generateCloudHypervisorHostPreflightStep(workflowData)})
	steps = append(steps, installStep{typed: generateCloudHypervisorBundleSetupStep(getAWFVersionForSetup(getFirewallConfig(workflowData)))})
	// Server VMs use the primary bundle and the pinned OCI image, not repository executor rootfs images.
	if hasCloudHypervisorEnclaves(workflowData) && workflowData.Enclaves().Server() == nil {
		steps = append(steps, installStep{typed: generateCloudHypervisorEnclaveArtifactsStep()})
	}
	return steps
}

func generateAWFInstallationStepForWorkflow(version string, workflowData *EngineRun) installation {
	agentConfig := getAgentConfig(workflowData)
	var steps installation
	if agentConfig != nil && (len(connectorAzureReaderSecrets(workflowData)) > 0 || hasCloudHypervisorEnclaves(workflowData)) {
		// Enclave VMs require a privileged host AWF, installed on sudo's secure_path.
		// This does not change the primary agent's Docker runtime profile.
		privileged := *agentConfig
		privileged.Runtime = AgentRuntimeCloudHypervisor
		agentConfig = &privileged
	} else if enclavesEnabled(workflowData) && !hasCloudHypervisorEnclaves(workflowData) && !isCloudHypervisorRuntime(getAgentConfig(workflowData)) &&
		awfVersionAtLeast(getFirewallConfig(workflowData), constants.AWFDockerEnclaveSetupMinVersion) {
		if helper := generateDockerEnclaveStorageHelperInstallStep(version, agentConfig); helper != nil {
			steps = append(steps, installStep{kind: installAWF, typed: helper})
		}
	}
	if binary := generateAWFInstallationStep(version, agentConfig); binary != nil {
		step := engineScriptStep(binary)
		step.kind = installAWF
		steps = append(steps, step)
	}
	return steps
}
