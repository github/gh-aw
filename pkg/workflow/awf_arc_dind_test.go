//go:build !integration

package workflow

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/feature/runner"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestArcDindDockerHostDetection(t *testing.T) {
	tests := []struct {
		name            string
		dockerHost      string
		wantDockerHost  bool
		wantDockerHostV string
	}{
		{"tcp://localhost:2375", "tcp://localhost:2375", true, "tcp://localhost:2375"},
		{"tcp://127.0.0.1:2375", "tcp://127.0.0.1:2375", true, "tcp://127.0.0.1:2375"},
		{"tcp://dind:2375 (K8s service name)", "tcp://dind:2375", true, "tcp://dind:2375"},
		{"tcp://172.30.0.5:2375 (pod IP)", "tcp://172.30.0.5:2375", true, "tcp://172.30.0.5:2375"},
		{"tcp://dind-sidecar.default.svc:2376", "tcp://dind-sidecar.default.svc:2376", true, "tcp://dind-sidecar.default.svc:2376"},
		{"unix socket (not tcp)", "unix:///var/run/docker.sock", false, ""},
		{"bare path", "/var/run/docker.sock", false, ""},
		{"empty (unset)", "", false, ""},
	}

	config := AWFCommandConfig{Run: NewMainEngineRun(&WorkflowData{
		Slices: FeatureSlices{Runner: runner.Config{Topology: runner.TopologyArcDind}},
	})}
	patch, probe, hostRef := buildArcDindDockerHostSettings(config, nil)
	assert.Equal(t, buildArcDindChrootConfigPatchBody(), patch,
		"explicit ARC DinD must patch the chroot config independently of DOCKER_HOST")
	config.Run.phase = runPhaseDetection
	detectionPatch, _, _ := buildArcDindDockerHostSettings(config, nil)
	assert.Equal(t, buildArcDindChrootConfigPatchBodyBash(), detectionPatch,
		"explicit ARC DinD detection must also patch the chroot config independently of DOCKER_HOST")

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cmd := exec.Command("bash", "-c", probe+"\nprintf '%s\\n' "+hostRef)
			cmd.Env = append(cmd.Environ(), "DOCKER_HOST="+tt.dockerHost)
			out, err := cmd.CombinedOutput()
			require.NoError(t, err, "bash script should succeed, output: %s", string(out))

			if tt.wantDockerHost {
				assert.Equal(t, "--docker-host\n"+tt.wantDockerHostV+"\n", string(out))
			} else {
				assert.Equal(t, "\n", string(out))
			}
		})
	}
}

func TestBuildAWFCommand_IncludesChrootInjectScript(t *testing.T) {
	t.Run("chroot inject script present when AWF version supports it", func(t *testing.T) {
		config := AWFCommandConfig{
			EngineName:    "copilot",
			EngineCommand: "copilot --prompt-file /tmp/prompt.txt",
			LogFile:       "/tmp/gh-aw/agent-stdio.log",
			Run: NewMainEngineRun(&WorkflowData{
				EngineConfig: &EngineConfig{ID: "copilot"},
				Slices: FeatureSlices{Network: NetworkPermissions{
					Firewall: &FirewallConfig{
						Enabled: true,
						Version: string(constants.AWFChrootConfigMinVersion),
					},
				}},
			}),
		}

		command := BuildAWFCommand(config)
		assert.Contains(t, command, awfArcDindChrootBinariesSourcePath,
			"command should include the expected binariesSourcePath constant")
		assert.Contains(t, command, awfArcDindChrootIdentityHome,
			"command should include the expected identity.home constant")
		assert.Contains(t, command, `node "${RUNNER_TEMP}/gh-aw/actions/patch_awf_chroot_config.cjs"`,
			"command should invoke the repository JavaScript helper for chroot config patching")
		assert.NotContains(t, command, "python3 - <<'PY'",
			"command should not inject an inline Python heredoc")
		assert.Contains(t, command, `if [[ "${DOCKER_HOST:-}" =~ ^tcp:// ]]; then`+"\n"+
			buildArcDindChrootConfigPatchBody()+"\nfi",
			"without explicit ARC DinD, the chroot patch must remain TCP-only")
	})

	t.Run("chroot inject script absent when AWF version too old", func(t *testing.T) {
		config := AWFCommandConfig{
			EngineName:    "copilot",
			EngineCommand: "copilot --prompt-file /tmp/prompt.txt",
			LogFile:       "/tmp/gh-aw/agent-stdio.log",
			Run: NewMainEngineRun(&WorkflowData{
				EngineConfig: &EngineConfig{ID: "copilot"},
				Slices: FeatureSlices{Network: NetworkPermissions{
					Firewall: &FirewallConfig{
						Enabled: true,
						Version: "v0.27.0",
					},
				}},
			}),
		}
		command := BuildAWFCommand(config)
		assert.NotContains(t, command, "binariesSourcePath",
			"command should NOT include chroot inject script for old AWF version")
	})
}

func TestBuildArcDindChrootConfigPatchBodyBashWritesConfigOnce(t *testing.T) {
	body := buildArcDindChrootConfigPatchBodyBash()

	assert.Equal(t, 1, strings.Count(body, `> "${RUNNER_TEMP}/gh-aw/awf-config.json"`))
}

func TestRewriteArcDindPath(t *testing.T) {
	t.Run("rewrites tmp gh-aw prefix", func(t *testing.T) {
		assert.Equal(t, "${RUNNER_TEMP}/gh-aw/aw-prompts/prompt.txt", rewriteArcDindPath("/tmp/gh-aw/aw-prompts/prompt.txt"))
	})

	t.Run("rewrites multiple occurrences", func(t *testing.T) {
		input := "/tmp/gh-aw/a /tmp/gh-aw/b"
		expected := "${RUNNER_TEMP}/gh-aw/a ${RUNNER_TEMP}/gh-aw/b"
		assert.Equal(t, expected, rewriteArcDindPath(input))
	})

	t.Run("leaves unrelated paths unchanged", func(t *testing.T) {
		assert.Equal(t, "/tmp/not-gh-aw/file.txt", rewriteArcDindPath("/tmp/not-gh-aw/file.txt"))
	})
}

func TestRewriteArcDindEngineCommand(t *testing.T) {
	command := "copilot --prompt-file /tmp/gh-aw/aw-prompts/prompt.txt"
	rewritten := rewriteArcDindEngineCommand(command)

	assert.Contains(t, rewritten, "export HOME=${RUNNER_TEMP}/gh-aw/home")
	assert.Contains(t, rewritten, "copilot --prompt-file ${RUNNER_TEMP}/gh-aw/aw-prompts/prompt.txt")
}

func TestArcDindEngineCommandExportsPrompt(t *testing.T) {
	command := WrapCommandInShell(rewriteArcDindEngineCommand("printenv GH_AW_PROMPT"))
	cmd := exec.Command("bash", "-c", command)
	cmd.Env = append(cmd.Environ(), "RUNNER_TEMP=/runner/shared temp", "GH_AW_PROMPT="+constants.AwPromptsFile)
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "%s", out)
	assert.Equal(t, "/runner/shared temp/gh-aw/aw-prompts/prompt.txt\n", string(out))
}

func TestArcDindEngineExecutionPrompt(t *testing.T) {
	harness, err := NewBehaviorDefinedEngine(newHarnessEngineDefinition())
	require.NoError(t, err)

	for _, engine := range []CodingAgentEngine{harness, NewCodexEngine(), NewClaudeEngine(), NewCopilotEngine()} {
		t.Run(engine.GetID(), func(t *testing.T) {
			data := &WorkflowData{
				Name:         "test",
				EngineConfig: &EngineConfig{ID: engine.GetID()},
				Slices: FeatureSlices{Network: NetworkPermissions{
					Allowed:  []string{"defaults"},
					Firewall: &FirewallConfig{Enabled: true},
				}},
			}
			const promptExport = `export GH_AW_PROMPT="${RUNNER_TEMP}/gh-aw/aw-prompts/prompt.txt"`
			const promptEnv = "GH_AW_PROMPT: /tmp/gh-aw/aw-prompts/prompt.txt"
			logFile := "/tmp/gh-aw/test.log"

			standard := strings.Join(flattenSteps(engine.GetExecutionSteps(NewMainEngineRun(data), logFile)), "\n")
			assert.Contains(t, standard, promptEnv)
			assert.NotContains(t, standard, promptExport)

			data.Slices.Runner.Topology = runner.TopologyArcDind
			arc := strings.Join(flattenSteps(engine.GetExecutionSteps(NewMainEngineRun(data), logFile)), "\n")
			assert.Contains(t, arc, promptExport)
		})
	}
}

func TestBuildAWFImageTagWithDigests(t *testing.T) {
	t.Run("includes digest metadata for known firewall images", func(t *testing.T) {
		imageTag := strings.TrimPrefix(string(constants.DefaultFirewallVersion), "v")
		tag := buildAWFImageTagWithDigests(imageTag, nil)

		assert.Contains(t, tag, imageTag, "should keep original AWF tag")
		assert.Contains(t, tag, "squid=sha256:", "should include squid digest metadata")
		assert.Contains(t, tag, "agent=sha256:", "should include agent digest metadata")
		assert.Contains(t, tag, "api-proxy=sha256:", "should include api-proxy digest metadata")
		assert.Contains(t, tag, "cli-proxy=sha256:", "should include cli-proxy digest metadata")
	})

	t.Run("leaves tag unchanged when digests are unavailable", func(t *testing.T) {
		tag := buildAWFImageTagWithDigests("0.0.1", nil)
		assert.Equal(t, "0.0.1", tag, "should not append digest metadata when no pins are available")
	})

	t.Run("includes build-tools digest for arc-dind topology", func(t *testing.T) {
		imageTag := strings.TrimPrefix(string(constants.DefaultFirewallVersion), "v")
		buildToolsImage := constants.DefaultFirewallRegistry + "/build-tools:" + imageTag
		cache := &ActionCache{ContainerPins: make(map[string]ContainerPin)}
		cache.SetContainerPin(
			buildToolsImage,
			"sha256:1111111111111111111111111111111111111111111111111111111111111111",
			buildToolsImage+"@sha256:1111111111111111111111111111111111111111111111111111111111111111",
		)
		workflowData := &WorkflowData{
			Slices: FeatureSlices{Runner: runner.Config{Topology: runner.TopologyArcDind}},
		}
		tag := buildAWFImageTagWithDigestsWithCache(imageTag, workflowData, cache)

		assert.Contains(t, tag, "build-tools=sha256:", "should include build-tools digest metadata for arc-dind topology")
	})

	t.Run("excludes build-tools digest without arc-dind topology", func(t *testing.T) {
		imageTag := strings.TrimPrefix(string(constants.DefaultFirewallVersion), "v")
		tag := buildAWFImageTagWithDigests(imageTag, nil)

		assert.NotContains(t, tag, "build-tools=", "should not include build-tools digest metadata without arc-dind topology")
	})
}

func TestBuildAWFArgs_ImageTagIncludesDigests(t *testing.T) {
	// Use the default firewall version so this test tracks pin/version updates.
	config := AWFCommandConfig{
		EngineName:     "copilot",
		AllowedDomains: "github.com",
		Run: NewMainEngineRun(&WorkflowData{
			EngineConfig: &EngineConfig{ID: "copilot"},
			Slices: FeatureSlices{Network: NetworkPermissions{
				Firewall: &FirewallConfig{Enabled: true, Version: string(constants.DefaultFirewallVersion)},
			}},
		}),
	}

	// When the AWF version supports --config (default), --image-tag moves to the JSON config file.
	// Verify the config file JSON contains the image tag with digest metadata.
	awfConfigJSON, err := BuildAWFConfigJSON(config)
	require.NoError(t, err, "BuildAWFConfigJSON should not error")
	assert.Contains(t, awfConfigJSON, "imageTag", "expected imageTag in AWF config JSON")
	assert.Contains(t, awfConfigJSON, "squid=sha256:", "expected squid digest metadata in AWF config JSON")
	assert.Contains(t, awfConfigJSON, "agent=sha256:", "expected agent digest metadata in AWF config JSON")
	assert.Contains(t, awfConfigJSON, "api-proxy=sha256:", "expected api-proxy digest metadata in AWF config JSON")

	// --image-tag should NOT appear in the CLI args (it's in the config file).
	args := BuildAWFArgs(config)
	argsStr := strings.Join(args, " ")
	assert.NotContains(t, argsStr, "--image-tag", "expected --image-tag to be absent from CLI args when config file is used")
}

func TestBuildAWFCommand_ArcDindPreCreatesMountDirs(t *testing.T) {
	config := AWFCommandConfig{
		EngineName:    "copilot",
		EngineCommand: "copilot run",
		LogFile:       "/tmp/log.txt",
		PathSetup:     "export PATH=/usr/bin:$PATH",
		Run: NewMainEngineRun(&WorkflowData{
			Name:            "Test",
			EngineConfig:    &EngineConfig{ID: "copilot"},
			MarkdownContent: "test",
			Slices: FeatureSlices{Runner: runner.Config{Topology: runner.TopologyArcDind}, Sandbox: SandboxConfig{
				Agent: &AgentSandboxConfig{ID: "awf"},
			}},
		}),
	}

	command := BuildAWFCommand(config)

	const homeMount = `--mount "${RUNNER_TEMP}/gh-aw/home:${RUNNER_TEMP}/gh-aw/home:rw"`
	beforeMount, _, found := strings.Cut(command, homeMount)
	require.True(t, found, "the HOME bind should remain writable")
	_, setup := appendArcDindMountSettings("", "", true)
	require.Contains(t, beforeMount, setup, "mount source directories must be created before AWF starts")

	runnerTemp := filepath.Join(t.TempDir(), "runner temp")
	cmd := exec.Command("bash", "-ec", setup)
	cmd.Env = append(os.Environ(), "RUNNER_TEMP="+runnerTemp)
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "%s", out)
	for _, dir := range []string{"home/.docker", "home/.local", "sandbox/agent"} {
		info, err := os.Lstat(filepath.Join(runnerTemp, "gh-aw", dir))
		require.NoError(t, err)
		assert.True(t, info.IsDir(), "%s should be a real directory", dir)
	}

	// Verify the mounts themselves are present
	assert.Contains(t, command, `--mount "${RUNNER_TEMP}/gh-aw/sandbox/agent:${RUNNER_TEMP}/gh-aw/sandbox/agent:rw"`)
	assert.Contains(t, command, `export GH_AW_HARNESS_TELEMETRY_DIR="${RUNNER_TEMP}/gh-aw/sandbox/agent"`)
	assert.NotContains(t, command, "base/copilot-agents")

	config.Run.EngineConfig = &EngineConfig{ID: "copilot", CopilotSDK: true}
	command = BuildAWFCommand(config)
	assert.Contains(t, command, `cp -a "/tmp/gh-aw/base/copilot-agents/." "${RUNNER_TEMP}/gh-aw/base/copilot-agents/"`)
	assert.Contains(t, command, `--mount "${RUNNER_TEMP}/gh-aw/base/copilot-agents:/tmp/gh-aw/base/copilot-agents:ro"`)
	assert.Contains(t, command, `--mount "${RUNNER_TEMP}/gh-aw/.github/agents:/tmp/gh-aw/.github/agents:ro"`)

	config.Run.Slices.Runner.Topology = ""
	command = BuildAWFCommand(config)
	assert.NotContains(t, command, "${RUNNER_TEMP}/gh-aw/home/")
}
