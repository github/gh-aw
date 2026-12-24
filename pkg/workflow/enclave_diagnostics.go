package workflow

import (
	"fmt"

	"github.com/github/gh-aw/pkg/workflow/actions"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/feature/enclaves"
)

const (
	enclaveDiagnosticsRelease      = "v0.29.5"
	enclaveDiagnosticsRoot         = "/var/lib/awf-enclave-smoke-export"
	enclaveDiagnosticsUploadAction = "actions/upload-artifact@cf430e030ddbb5b0abf93d22962f4752f3646cd9"
	enclaveDiagnosticsRunKey       = "${{ github.run_id }}-${{ github.run_attempt }}"
	enclaveDiagnosticsInstallerSHA = "10408aa198071a605e3f6492c6a6071fb785376a58f32924e71ab6303ebb0599"
)

func enclaveDiagnosticsEnabled(input engineInput) bool {
	data := engineSettings(input)
	agent := getAgentConfig(data)
	return agent != nil && agent.EnclaveDebugPublic != nil && *agent.EnclaveDebugPublic
}

func validateEnclaveDiagnostics(data engineInput) error {
	run := engineSettings(data)
	return validateEnclaveDiagnosticsForSidecar(run, hasAWFRouterSidecar(run))
}

func validateEnclaveDiagnosticsForSidecar(data *EngineRun, sidecar bool) error {
	if !enclaveDiagnosticsEnabled(data) {
		return nil
	}
	reject := func(reason string) error {
		return fmt.Errorf("sandbox.agent.enclave-debug-public: %s; use static public-only default Docker enclaves with AWF %s", reason, enclaveDiagnosticsRelease)
	}
	agent := getAgentConfig(data)
	if !enclavesEnabled(data) || len(data.Enclaves().Entries) != 1 || !isAWFNetworkIsolationEnabled(data) ||
		(agent.Runtime != "" && agent.Runtime != AgentRuntimeDocker) ||
		isArcDindTopology(data) || agent.Command != "" || len(agent.Args) > 0 || len(agent.Mounts) > 0 {
		return reject("unsupported runtime or custom execution scope")
	}
	// The maintained collector and its semantics are release-pinned together.
	// New releases need reviewed collector/runtime pins, not a mutable tag fetch.
	version := agent.Version
	if version == "" {
		version = string(constants.DefaultFirewallVersion)
	}
	if !awfVersionAtLeast(getFirewallConfig(data), constants.AWFDockerEnclaveSetupMinVersion) || version != enclaveDiagnosticsRelease {
		return reject("the diagnostic collector is supported only for the reviewed AWF release")
	}
	// Closed manifests need enclave executor roles, which AWF's public-debug
	// policy rejects. Model routing also synthesizes a closed manifest.
	if len(agent.Images) > 0 || sidecar {
		return reject("explicit or model-routing image manifests are ineligible")
	}
	for _, enclave := range data.Enclaves().Entries {
		if enclave == nil || enclave.Dynamic != nil || enclave.Image != "" ||
			(enclave.Runtime != "" && enclave.Runtime != "docker") || len(enclave.Repos) == 0 {
			return reject("dynamic, mixed, custom-image or empty repository scope")
		}
		if enclave.MaxInvocations != 1 {
			return reject("public diagnostic fixtures require max-invocations: 1")
		}
		for _, repo := range enclave.Repos {
			if repo == nil || repo.Sensitivity != "public" || !enclaves.MatchesDynamicSelectorPattern(repo.Repo) {
				return reject("every repository must be a canonical static public repository")
			}
		}
	}
	return nil
}

func generateEnclaveDiagnosticsPrepare() actions.RunStep {
	step := actions.RunStep{Run: fmt.Sprintf(`set -euo pipefail
staging_dir="${RUNNER_TEMP}/awf-collector-install-${DEBUG_RUN_KEY}"
installer_dir=""
cleanup() {
  rm -rf -- "$staging_dir"
  if [[ -n "$installer_dir" ]]; then /usr/bin/sudo -n /usr/bin/rm -rf -- "$installer_dir"; fi
}
trap cleanup EXIT
DIAGNOSTICS_STAGING="$staging_dir" NODE_OPTIONS= NODE_PATH= node "${RUNNER_TEMP}/gh-aw/actions/install_enclave_diagnostics.cjs"
installer_dir=$(/usr/bin/sudo -n /usr/bin/mktemp -d /var/lib/awf-enclave-diagnostics-install.XXXXXX)
[[ "$installer_dir" == /var/lib/awf-enclave-diagnostics-install.* ]]
installer_path="$installer_dir/install_enclave_diagnostics.py"
/usr/bin/sudo -n /usr/bin/install -o root -g root -m 0500 -- "${RUNNER_TEMP}/gh-aw/actions/install_enclave_diagnostics.py" "$installer_path"
installer_sha256=$(/usr/bin/sudo -n /usr/bin/sha256sum "$installer_path")
[[ "${installer_sha256%%%% *}" == "%s" ]]
/usr/bin/env -i PATH=/usr/bin:/bin LANG=C LC_ALL=C /usr/bin/sudo -n -- /usr/bin/python3 -I "$installer_path" "$staging_dir/node.tar.xz" "$staging_dir/collector.cjs"
/usr/bin/env -i PATH=/usr/bin:/bin LANG=C LC_ALL=C /usr/bin/sudo -n -- %s/node %s/collector.cjs prepare docker "$DEBUG_RUN_KEY" "$(id -u)" "$(id -g)"
`, enclaveDiagnosticsInstallerSHA, enclaveDiagnosticsRoot, enclaveDiagnosticsRoot)}
	step.Name = "Prepare public Docker enclave diagnostics"
	step.ID = "prepare_enclave_diagnostics"
	step.SetEnv("DEBUG_RUN_KEY", actions.Literal(enclaveDiagnosticsRunKey))
	return step
}

func generateEnclaveDiagnosticsCollect() actions.RunStep {
	step := actions.RunStep{Run: fmt.Sprintf(`set -euo pipefail
printf 'AWF execution outcome: %%s\n' "$EXECUTION_OUTCOME"
/usr/bin/env -i PATH=/usr/bin:/bin LANG=C LC_ALL=C /usr/bin/sudo -n -- %s/node %s/collector.cjs collect docker "$DEBUG_RUN_KEY" "$(id -u)" "$(id -g)"
`, enclaveDiagnosticsRoot, enclaveDiagnosticsRoot)}
	step.Name = "Collect public Docker enclave diagnostics"
	step.ID = "collect_enclave_diagnostics"
	step.If = actions.Context("always() && steps.prepare_enclave_diagnostics.outcome == 'success' && steps.agentic_execution.outcome != 'skipped'")
	step.SetEnv("DEBUG_RUN_KEY", actions.Literal(enclaveDiagnosticsRunKey))
	step.SetEnv("EXECUTION_OUTCOME", actions.Literal("${{ steps.agentic_execution.outcome }}"))
	return step
}

func enclaveDiagnosticsUploadStep() actions.ActionStep {
	step := actions.ActionStep{Uses: enclaveDiagnosticsUploadAction}
	step.Name = "Upload validated public enclave diagnostics or safe collection status"
	step.ID = "upload_enclave_diagnostics"
	step.If = actions.Context("always() && steps.prepare_enclave_diagnostics.outcome == 'success' && steps.collect_enclave_diagnostics.outcome != 'skipped'")
	step.SetWith("name", actions.Literal("public-enclave-debug-"+enclaveDiagnosticsRunKey))
	step.SetWith("path", actions.Literal(enclaveDiagnosticsRoot+"/"+enclaveDiagnosticsRunKey+"/upload/"))
	step.SetWith("if-no-files-found", actions.Literal("warn"))
	step.SetWith("retention-days", actions.Number(1))
	return step
}
