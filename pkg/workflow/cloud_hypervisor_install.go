// This file generates GitHub Actions steps required to prepare AWF's preview
// cloud-hypervisor microVM runtime for primary agents and enclaves.

package workflow

import (
	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
)

var cloudHypervisorInstallLog = logger.New("workflow:cloud_hypervisor_install")

func generateCloudHypervisorKVMAccessStep() GitHubActionStep {
	cloudHypervisorInstallLog.Print("Generating cloud-hypervisor KVM access step")
	return GitHubActionStep([]string{
		"      - name: Grant runner access to KVM",
		"        if: runner.environment == 'github-hosted'",
		`        run: bash "${RUNNER_TEMP}/gh-aw/actions/cloud_hypervisor_kvm_access.sh"`,
	})
}

func generateCloudHypervisorHostPreflightStep(data *WorkflowData) GitHubActionStep {
	cloudHypervisorInstallLog.Print("Generating cloud-hypervisor host eligibility preflight step")
	step := GitHubActionStep{"      - name: Check host eligibility for cloud-hypervisor"}
	if !canAttemptSelfHostedEnclaves(data) {
		step = append(step, "        if: runner.environment == 'github-hosted'")
	}
	return append(step, `        run: bash "${RUNNER_TEMP}/gh-aw/actions/cloud_hypervisor_host_preflight.sh"`)
}

// Labels and runner groups do not always identify the actual runner at compile time.
func generateMicroVMRunnerGuard(data *WorkflowData) GitHubActionStep {
	var reason string
	switch {
	case hasCloudHypervisorEnclaves(data) && !canAttemptSelfHostedEnclaves(data):
		reason = selfHostedEnclaveRequirement
	case !isCloudHypervisorRuntime(data) && !isNVXRuntime(data):
		return nil
	case getAgentConfig(data).Command != "":
		reason = "Remove sandbox.agent.command to use the verified AWF release on a self-hosted microVM runner."
	case !supportsSelfHostedMicroVM(data):
		reason = "Set sandbox.agent.version to a concrete AWF release " + string(constants.AWFSelfHostedMicroVMMinVersion) + " or newer for self-hosted microVM runners."
	default:
		return nil
	}
	return GitHubActionStep{
		"      - name: Check microVM runner compatibility",
		"        if: runner.environment != 'github-hosted'",
		"        run: |",
		`          echo "::error::` + reason + `"`,
		"          exit 1",
	}
}

func generateCloudHypervisorBundleSetupStep(awfVersion string) GitHubActionStep {
	cloudHypervisorInstallLog.Printf("Generating cloud-hypervisor bundle setup step for AWF version %q", awfVersion)
	return GitHubActionStep([]string{
		"      - name: Download and verify cloud-hypervisor bundle",
		"        id: cloud-hypervisor-bundle",
		"        env:",
		"          GH_AW_AWF_VERSION: " + awfVersion,
		`        run: bash "${RUNNER_TEMP}/gh-aw/actions/cloud_hypervisor_setup_bundle.sh"`,
	})
}

func generateCloudHypervisorEnclaveArtifactsStep() GitHubActionStep {
	return GitHubActionStep([]string{
		"      - name: Download and verify cloud-hypervisor enclave artifacts",
		"        env:",
		"          GH_TOKEN: ${{ github.token }}",
		"          GH_AW_AWF_VERSION: ${{ steps.cloud-hypervisor-bundle.outputs.release_tag }}",
		`        run: bash "${RUNNER_TEMP}/gh-aw/actions/cloud_hypervisor_setup_enclave_artifacts.sh"`,
	})
}

func appendCloudHypervisorSetupSteps(steps []GitHubActionStep, workflowData *WorkflowData) []GitHubActionStep {
	if !isCloudHypervisorRuntime(workflowData) && !hasCloudHypervisorEnclaves(workflowData) {
		return steps
	}

	steps = append(steps, generateCloudHypervisorKVMAccessStep())
	steps = append(steps, generateCloudHypervisorHostPreflightStep(workflowData))
	steps = append(steps, generateCloudHypervisorBundleSetupStep(getAWFVersionForSetup(workflowData)))
	// Server VMs use the primary bundle and the pinned OCI image, not repository executor rootfs images.
	if hasCloudHypervisorEnclaves(workflowData) && workflowData.Slices.Enclaves.Server() == nil {
		steps = append(steps, generateCloudHypervisorEnclaveArtifactsStep())
	}
	return steps
}

func generateAWFInstallationStepForWorkflow(version string, workflowData *WorkflowData) GitHubActionStep {
	agentConfig := getAgentConfig(workflowData)
	if len(connectorAzureReaderSecrets(workflowData)) > 0 && agentConfig != nil {
		privileged := *agentConfig
		privileged.Runtime = AgentRuntimeCloudHypervisor
		return generateAWFInstallationStep(version, &privileged)
	}
	if hasCloudHypervisorEnclaves(workflowData) && agentConfig != nil && agentConfig.Command == "" {
		// Enclave VMs require a privileged host AWF, installed on sudo's secure_path.
		// This does not change the primary agent's Docker runtime profile.
		privileged := *agentConfig
		privileged.Runtime = AgentRuntimeCloudHypervisor
		return generateAWFInstallationStep(version, &privileged)
	}
	steps := generateAWFInstallationStep(version, agentConfig)
	if enclavesEnabled(workflowData) && !hasCloudHypervisorEnclaves(workflowData) && !isCloudHypervisorRuntime(workflowData) &&
		awfVersionAtLeast(getFirewallConfig(workflowData), constants.AWFDockerEnclaveSetupMinVersion) {
		steps = append(generateDockerEnclaveStorageHelperInstallStep(version, agentConfig), steps...)
	}
	return steps
}
