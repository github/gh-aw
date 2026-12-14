package workflow

import (
	"bytes"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/feature/enclaves"
	"github.com/github/gh-aw/pkg/workflow/feature/runner"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func cloudHypervisorEnclaveWorkflowData(script, agent bool) *WorkflowData {
	data := enclaveWorkflowData(script, agent, 30, 120)
	data.NetworkPermissions.Firewall.Version = string(constants.AWFEnclaveCloudHypervisorMinVersion)
	for _, enclave := range data.Slices.Enclaves.Entries {
		enclave.Runtime = string(AgentRuntimeCloudHypervisor)
	}
	return data
}

func TestHasCloudHypervisorEnclaves(t *testing.T) {
	assert.False(t, hasCloudHypervisorEnclaves(nil))
	assert.False(t, hasCloudHypervisorEnclaves(&WorkflowData{Slices: FeatureSlices{Enclaves: enclaves.Config{Entries: []*EnclaveConfig{nil}}}}))
	assert.False(t, hasCloudHypervisorEnclaves(enclaveWorkflowData(true, true, 30, 120)))
	assert.True(t, hasCloudHypervisorEnclaves(cloudHypervisorEnclaveWorkflowData(true, false)))
	assert.True(t, hasCloudHypervisorEnclaves(cloudHypervisorEnclaveWorkflowData(false, true)))
}

func TestValidateCloudHypervisorEnclaveVersion(t *testing.T) {
	for _, version := range []string{"", "v0.28.11", "v0.28.37", "v0.28.46", "v0.28.47", "v0.28.48", "v0.29.28", "v0.29.29", "latest"} {
		t.Run(version, func(t *testing.T) {
			data := cloudHypervisorEnclaveWorkflowData(true, false)
			data.NetworkPermissions.Firewall.Version = version
			err := validateEnclavesConfig(data)
			switch version {
			case "", "v0.29.29", "latest":
				require.ErrorContains(t, err, "require sandbox.agent.runtime: cloud-hypervisor")
			case "v0.28.47", "v0.28.48", "v0.29.28":
				require.NoError(t, err)
			default:
				require.ErrorContains(t, err, "requires AWF v0.28.47 or newer")
			}
		})
	}
}

func TestValidateCloudHypervisorPrimaryEnclaveVersion(t *testing.T) {
	for _, version := range []string{"", "v0.28.47", "v0.28.50", "v0.28.51", "v0.28.52", "latest", "main"} {
		t.Run(version, func(t *testing.T) {
			data := cloudHypervisorEnclaveWorkflowData(true, false)
			data.Slices.Sandbox.Agent.Runtime = AgentRuntimeCloudHypervisor
			data.NetworkPermissions.Firewall.Version = version
			err := validateEnclavesConfig(data)
			supported := version == "v0.28.51" || version == "v0.28.52" || version == "latest"
			if version == "" {
				supported = versionAtLeast("", string(constants.DefaultFirewallVersion), "v0.28.51")
			}
			if supported {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, "requires AWF v0.28.51 or newer")
				if version == "" {
					require.ErrorContains(t, err, "effective version is "+string(constants.DefaultFirewallVersion))
				}
			}
		})
	}
}

func TestValidateCloudHypervisorEnclaveAWFArgs(t *testing.T) {
	for _, primary := range []string{"docker", "cloud-hypervisor"} {
		for _, runtime := range []string{"docker", "cloud-hypervisor", "sbx", "nvx", "gvisor", "custom-runtime", "", "--debug"} {
			for _, equals := range []bool{false, true} {
				args := []string{"--container-runtime", runtime}
				if equals {
					args = []string{"--container-runtime=" + runtime}
				}
				t.Run(primary+"/"+strings.Join(args, " "), func(t *testing.T) {
					err := validateCloudHypervisorEnclaveAWFArgs(args, primary)
					if runtime == primary {
						require.NoError(t, err)
					} else {
						require.ErrorContains(t, err, "requires --container-runtime "+primary)
					}
				})
			}
		}
		t.Run(primary+"/missing value", func(t *testing.T) {
			require.ErrorContains(t, validateCloudHypervisorEnclaveAWFArgs([]string{"--container-runtime"}, primary), "requires --container-runtime "+primary)
		})
		t.Run(primary+"/duplicate override", func(t *testing.T) {
			require.Error(t, validateCloudHypervisorEnclaveAWFArgs([]string{"--container-runtime=" + primary, "--container-runtime=gvisor"}, primary))
		})
	}
}

func TestValidateCloudHypervisorEnclaves(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*WorkflowData)
		want   string
	}{
		{"static script", func(*WorkflowData) {}, ""},
		{"image override", func(data *WorkflowData) { data.Slices.Enclaves.Entries[0].Image = "custom:latest" }, ".image is incompatible"},
		{"mixed default", func(data *WorkflowData) {
			data.Slices.Enclaves.Entries = append(data.Slices.Enclaves.Entries, &EnclaveConfig{Agent: &AgentEnclaveConfig{Model: "gpt-5"}, Repos: enclaveTestRepos()})
		}, "cannot be mixed"},
		{"mixed Docker", func(data *WorkflowData) {
			data.Slices.Enclaves.Entries = append(data.Slices.Enclaves.Entries, &EnclaveConfig{Runtime: "docker", Agent: &AgentEnclaveConfig{Model: "gpt-5"}, Repos: enclaveTestRepos()})
		}, "cannot be mixed"},
		{"ARC DinD", func(data *WorkflowData) { data.Slices.Runner = runner.Config{Topology: runner.TopologyArcDind} }, "runner.topology: arc-dind"},
		{"self-hosted with supported primary pin", func(data *WorkflowData) {
			data.NetworkPermissions.Firewall.Version = string(constants.AWFSelfHostedMicroVMMinVersion)
			data.RunsOn = "runs-on: self-hosted"
		}, "GitHub-hosted"},
		{"container job", func(data *WorkflowData) { data.Container = "container: ubuntu:24.04" }, "without container"},
		{"primary sbx", func(data *WorkflowData) { data.Slices.Sandbox.Agent.Runtime = "sbx" }, "sandbox.agent.runtime: sbx"},
		{"primary VM", func(data *WorkflowData) {
			data.Slices.Sandbox.Agent.Runtime = AgentRuntimeCloudHypervisor
			data.NetworkPermissions.Firewall.Version = string(constants.AWFCloudHypervisorPrimaryEnclaveMinVersion)
		}, ""},
		{"primary VM with default enclave", func(data *WorkflowData) {
			data.Slices.Sandbox.Agent.Runtime = AgentRuntimeCloudHypervisor
			data.Slices.Enclaves.Entries[0].Runtime = ""
		}, "set runtime: cloud-hypervisor on every enclave entry"},
		{"primary VM with Docker enclave", func(data *WorkflowData) {
			data.Slices.Sandbox.Agent.Runtime = AgentRuntimeCloudHypervisor
			data.Slices.Enclaves.Entries[0].Runtime = "docker"
		}, "set runtime: cloud-hypervisor on every enclave entry"},
		{"primary NVX", func(data *WorkflowData) { data.Slices.Sandbox.Agent.Runtime = "nvx" }, "sandbox.agent.runtime: nvx"},
		{"primary docker-sudo-iptables", func(data *WorkflowData) {
			data.Slices.Sandbox.Agent.Runtime = AgentRuntimeDockerSudoIptables
		}, "sandbox.agent.runtime: docker-sudo-iptables"},
		{"gh-proxy", func(data *WorkflowData) {
			data.Tools["github"] = map[string]any{"mode": "gh-proxy"}
		}, "tools.github.mode: gh-proxy"},
		{"agent path prefix", func(data *WorkflowData) {
			data.Slices.Sandbox.Agent.Args = []string{"--docker-host-path-prefix", "/shared"}
		}, "--docker-host-path-prefix"},
		{"firewall path prefix", func(data *WorkflowData) {
			data.NetworkPermissions.Firewall.Args = []string{"--docker-host-path-prefix=/shared"}
		}, "--docker-host-path-prefix"},
		{"script DinD", func(data *WorkflowData) { data.Slices.Sandbox.Agent.Args = []string{"--enable-dind"} }, "--enable-dind"},
		{"primary runtime argument", func(data *WorkflowData) {
			data.Slices.Sandbox.Agent.Args = []string{"--container-runtime", "sbx"}
		}, "requires --container-runtime docker"},
		{"primary firewall runtime argument", func(data *WorkflowData) {
			data.NetworkPermissions.Firewall.Args = []string{"--container-runtime=nvx"}
		}, "requires --container-runtime docker"},
		{"primary VM gvisor argument", func(data *WorkflowData) {
			data.Slices.Sandbox.Agent.Runtime = AgentRuntimeCloudHypervisor
			data.Slices.Sandbox.Agent.Args = []string{"--container-runtime", "gvisor"}
		}, "requires --container-runtime cloud-hypervisor"},
		{"primary VM custom firewall runtime argument", func(data *WorkflowData) {
			data.Slices.Sandbox.Agent.Runtime = AgentRuntimeCloudHypervisor
			data.NetworkPermissions.Firewall.Args = []string{"--container-runtime=custom-runtime"}
		}, "requires --container-runtime cloud-hypervisor"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data := cloudHypervisorEnclaveWorkflowData(true, false)
			tt.mutate(data)
			err := validateEnclavesConfig(data)
			if tt.want == "" {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, tt.want)
			}
		})
	}
	t.Run("dynamic VM", func(t *testing.T) {
		data := dynamicEnclaveWorkflowData()
		data.Slices.Enclaves.Entries[0].Runtime = string(AgentRuntimeCloudHypervisor)
		require.ErrorContains(t, validateEnclavesConfig(data), ".dynamic is incompatible")
	})
	t.Run("primary VM requires static script enclave", func(t *testing.T) {
		data := cloudHypervisorEnclaveWorkflowData(false, true)
		data.Slices.Sandbox.Agent.Runtime = AgentRuntimeCloudHypervisor
		require.ErrorContains(t, validateEnclavesConfig(data), "use a static script enclave")
	})
	t.Run("primary VM rejects conflicting AWF container runtime", func(t *testing.T) {
		data := cloudHypervisorEnclaveWorkflowData(true, false)
		data.Slices.Sandbox.Agent.Runtime = AgentRuntimeCloudHypervisor
		data.Slices.Sandbox.Agent.Args = []string{"--container-runtime", "docker"}
		require.ErrorContains(t, validateEnclavesConfig(data), "requires --container-runtime cloud-hypervisor")
	})
	t.Run("Docker primary rejects conflicting AWF container runtime", func(t *testing.T) {
		data := cloudHypervisorEnclaveWorkflowData(true, false)
		data.Slices.Sandbox.Agent.Args = []string{"--container-runtime=cloud-hypervisor"}
		require.ErrorContains(t, validateEnclavesConfig(data), "requires --container-runtime docker")
	})
	t.Run("Docker remains supported", func(t *testing.T) {
		data := enclaveWorkflowData(true, true, 30, 120)
		data.Slices.Sandbox.Agent.Args = []string{"--enable-dind"}
		require.NoError(t, validateEnclavesConfig(data))
	})
}

func TestEnclavesCloudHypervisorExperimentalWarning(t *testing.T) {
	const warning = "Using experimental feature: enclaves cloud-hypervisor runtime"
	for _, tc := range []struct {
		name string
		data *WorkflowData
		want bool
	}{
		{"script", cloudHypervisorEnclaveWorkflowData(true, false), true},
		{"agent", cloudHypervisorEnclaveWorkflowData(false, true), true},
		{"both emit once", cloudHypervisorEnclaveWorkflowData(true, true), true},
		{"Docker", enclaveWorkflowData(true, true, 30, 120), false},
		{"no enclaves", &WorkflowData{}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			compiler := NewCompiler()
			var output bytes.Buffer
			compiler.emitExperimentalFeatureWarningsTo(tc.data, &output)
			if tc.want {
				assert.Contains(t, output.String(), warning)
				assert.Equal(t, 1, compiler.GetWarningCount())
			} else {
				assert.NotContains(t, output.String(), warning)
				assert.Zero(t, compiler.GetWarningCount())
			}
		})
	}
}

func TestValidateCloudHypervisorAgentEnclave(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*WorkflowData)
		want   string
	}{
		{"default Copilot route", func(*WorkflowData) {}, ""},
		{"both VM executors", func(data *WorkflowData) {
			data.Slices.Enclaves.Entries = append(data.Slices.Enclaves.Entries, &EnclaveConfig{Runtime: "cloud-hypervisor", Script: &ScriptEnclaveConfig{}, Repos: enclaveTestRepos()})
		}, ""},
		{"missing model", func(data *WorkflowData) { data.Slices.Enclaves.Entries[0].Agent.Model = "" }, "agent.model is required"},
		{"blank model", func(data *WorkflowData) { data.Slices.Enclaves.Entries[0].Agent.Model = " " }, "agent.model is required"},
		{"DinD", func(data *WorkflowData) { data.Slices.Sandbox.Agent.Args = []string{"--enable-dind"} }, "--enable-dind"},
		{"firewall DinD", func(data *WorkflowData) { data.NetworkPermissions.Firewall.Args = []string{"--enable-dind=true"} }, "--enable-dind"},
		{"disabled DinD", func(data *WorkflowData) { data.Slices.Sandbox.Agent.Args = []string{"--enable-dind=false"} }, ""},
		{"disabled API proxy", func(data *WorkflowData) { data.Slices.Sandbox.Agent.Args = []string{"--no-enable-api-proxy"} }, "requires the API proxy"},
		{"unimplemented engine", func(data *WorkflowData) { data.Slices.Enclaves.Entries[0].Agent.Engine = "codex" }, "not implemented"},
		{"static GitHub tools", func(data *WorkflowData) {
			data.Slices.Enclaves.Entries[0].Agent.Tools = &AgentEnclaveToolsConfig{GitHub: &AgentEnclaveGitHubToolConfig{Allowed: []string{"issue_read"}}}
		}, "scoped executor bearer handoff"},
		{"legacy GitHub profile", func(data *WorkflowData) {
			data.Slices.Enclaves.Entries[0].Agent.GitHub = &AgentEnclaveGitHubConfig{CLI: enclaveGitHubIssuesProfile}
		}, "scoped executor bearer handoff"},
		{"OpenAI primary has no Copilot route", func(data *WorkflowData) {
			data.EngineConfig = &EngineConfig{ID: "codex"}
		}, "configured Copilot API proxy provider route"},
		{"OpenAI primary filters enclave credential", func(data *WorkflowData) {
			data.EngineConfig = &EngineConfig{ID: "codex", Env: map[string]string{
				"COPILOT_PROVIDER_API_KEY": "${{ secrets.ENCLAVE_KEY }}",
			}}
		}, "configured Copilot API proxy provider route"},
		{"GitHub-backed Codex primary", func(data *WorkflowData) {
			data.EngineConfig = &EngineConfig{ID: "codex", LLMProvider: LLMProviderGitHub}
		}, ""},
		{"GitHub-backed Claude primary", func(data *WorkflowData) {
			data.EngineConfig = &EngineConfig{ID: "claude", LLMProvider: LLMProviderGitHub}
		}, ""},
		{"blank credential override", func(data *WorkflowData) {
			data.EngineConfig = &EngineConfig{ID: "copilot", Env: map[string]string{"COPILOT_GITHUB_TOKEN": ""}}
		}, "configured Copilot API proxy provider route"},
		{"blank sandbox credential override", func(data *WorkflowData) {
			data.Slices.Sandbox.Agent.Env = map[string]string{"COPILOT_GITHUB_TOKEN": ""}
		}, "configured Copilot API proxy provider route"},
		{"BYOK route", func(data *WorkflowData) {
			data.EngineConfig = &EngineConfig{ID: "copilot", Env: map[string]string{
				"COPILOT_PROVIDER_BASE_URL": "https://provider.example.com",
				"COPILOT_PROVIDER_API_KEY":  "${{ secrets.PROVIDER_KEY }}",
			}}
		}, ""},
		{"BYOK target alone is not a route", func(data *WorkflowData) {
			data.EngineConfig = &EngineConfig{ID: "copilot", Env: map[string]string{
				"COPILOT_PROVIDER_BASE_URL": "https://provider.example.com",
			}}
		}, "configured Copilot API proxy provider route"},
		{"automatic BYOK provider", func(data *WorkflowData) {
			data.EngineConfig = &EngineConfig{ID: "copilot", LLMProvider: LLMProviderAnthropic}
		}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data := cloudHypervisorEnclaveWorkflowData(false, true)
			tt.mutate(data)
			err := validateEnclavesConfig(data)
			if tt.want == "" {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, tt.want)
			}
		})
	}
}
