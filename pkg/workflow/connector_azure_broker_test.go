//go:build !integration

package workflow

import (
	"encoding/json"
	"fmt"
	"maps"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/connectors"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"
)

func connectorAzureSource(t *testing.T) string {
	t.Helper()
	return connectorAzureSourceWith(t, nil)
}

// connectorAzureSourceWith adds extra azure-oidc fields per credential name.
func connectorAzureSourceWith(t *testing.T, extra map[string]map[string]string) string {
	t.Helper()
	doc, err := parser.ExtractFrontmatterFromContent("---\n" + awConnectorSource(t) + "---\n")
	require.NoError(t, err)
	tracker := doc.Frontmatter["connectors"].(map[string]any)["tracker"].(map[string]any)
	creds := tracker["credentials"].(map[string]any)
	for _, name := range []string{"reader", "writer"} {
		credential := creds[name].(map[string]any)
		delete(credential, "secret")
		azure := map[string]string{
			"azure-client-id": "${{ vars." + name + "_ID }}",
			"azure-tenant-id": "12345678-1234-1234-1234-123456789012",
			"azure-scope":     "https://api.example.com/.default",
		}
		maps.Copy(azure, extra[name])
		credential["azure-oidc"] = azure
	}
	tracker["mcp-servers"] = map[string]any{"remote": map[string]any{
		"url": "https://api.example.com/mcp", "credential": "reader", "readOnly": true,
		"tools": map[string]any{"native_read": map[string]any{"inputs": map[string]any{}}}, "maxResponseBytes": 65536,
	}}
	source, err := yaml.Marshal(doc.Frontmatter)
	require.NoError(t, err)
	return string(source)
}

func TestConnectorAzureBrokerPhaseIsolation(t *testing.T) {
	const read = "tools:\n  tracker: [get-issue]\n"
	const remote = "tools:\n  tracker: {remote: [native_read]}\n"
	const write = "safe-outputs:\n  environment: connector-publish\n  tracker-add-comment:\n"
	for _, tc := range []struct {
		name, selection string
		reader, writer  bool
	}{
		{"import-only", "", false, false},
		{"reader", read, true, false},
		{"remote", remote, true, false},
		{"writer", write, false, true},
		{"combined", read + write, true, true},
		{"staged", read + "safe-outputs:\n  tracker-add-comment:\n    staged: true\n", true, false},
		{"conditional", "safe-outputs:\n  environment: connector-publish\n  tracker-add-comment:\n    staged: ${{ inputs.stage }}\n", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, root := awConnectorCompiler(t)
			data, err := c.ParseWorkflowString(awConnectorHeader+connectorAzureSource(t)+tc.selection+"---\nReview.\n", root+"/proof.md")
			require.NoError(t, err)
			build := c.standaloneSteps()
			routes := build.settings.bindConnectorRoutes(data.Connectors.Resolved, data.SafeOutputs)
			readers := routes["agent"].brokers
			writers := routes["safe-output"].brokers
			require.Equal(t, tc.reader, len(readers) > 0)
			require.Equal(t, tc.writer, len(writers) > 0)
			if tc.reader {
				require.Len(t, readers, 1)
				require.Equal(t, "reader", readers[0].name)
				require.Empty(t, readers[0].staged)
			}
			if tc.writer {
				require.Len(t, writers, 1)
				require.Equal(t, "writer", writers[0].name)
				require.Equal(t, tc.name == "conditional", writers[0].staged != "")
			}
			output, err := c.CompileToYAML(data, root+"/proof.md")
			require.NoError(t, err)
			var workflow struct {
				Jobs map[string]struct {
					Permissions map[string]string
					Environment string
					Steps       []map[string]any
				}
			}
			require.NoError(t, yaml.Unmarshal([]byte(output), &workflow))
			total := 0
			for jobID, job := range workflow.Jobs {
				require.Equal(t, tc.writer && jobID == "safe_outputs", job.Environment == "connector-publish", jobID)
				for _, step := range job.Steps {
					run, _ := step["run"].(string)
					if !strings.HasPrefix(run, "node \"$RUNNER_TEMP/gh-aw/actions/connector_azure_oidc.cjs\" start") {
						continue
					}
					total++
					require.Equal(t, "write", job.Permissions["id-token"])
					writer := step["name"] == "Start connector Azure OIDC broker tracker/writer"
					if writer {
						require.Equal(t, "safe_outputs", jobID)
						require.Equal(t, tc.name == "conditional", step["if"] != nil)
					} else {
						require.Equal(t, "agent", jobID)
					}
				}
				usesFederation := jobID == "agent" && tc.reader || jobID == "safe_outputs" && tc.writer
				if jobID != "activation" && jobID != "conclusion" && !usesFederation {
					require.NotEqual(t, "write", job.Permissions["id-token"], jobID)
				}
			}
			want := 0
			if tc.reader {
				want++
			}
			if tc.writer {
				want++
			}
			require.Equal(t, want, total)
			require.Equal(t, want, strings.Count(output, "Stop connector Azure OIDC broker "))
			require.Equal(t, want, strings.Count(output, "GH_AW_CONNECTOR_BROKER_TIMEOUT_MINUTES:"))
			for _, name := range []string{"reader", "writer"} {
				secret := connectorAppSecret("tracker", name)
				require.NotContains(t, output, "${{ secrets."+secret)
				require.NotContains(t, output, "steps."+connectorAppStepID(secret)+".outputs.token")
			}
			agent, err := json.Marshal(workflow.Jobs["agent"].Steps)
			require.NoError(t, err)
			require.NotContains(t, string(agent), "vars.writer_ID")
			require.Equal(t, tc.reader, strings.Contains(string(agent), connectorAzureMount(connectorAppSecret("tracker", "reader"))))
			require.NotContains(t, string(agent), connectorAzureMount(connectorAppSecret("tracker", "writer")))
			require.Equal(t, tc.writer, strings.Contains(output, "vars.writer_ID"))
			require.Equal(t, tc.reader, strings.Contains(string(agent), "privateHostSocketDirs"))
		})
	}
}

func TestConnectorAzureBrokerCleanupUsesSelectedBrokers(t *testing.T) {
	c, _ := awConnectorCompiler(t)
	build := c.standaloneSteps()
	brokers := []connectorRoute{
		{alias: "tracker", name: "second", secret: connectorAppSecret("tracker", "second")},
		{alias: "tracker", name: "first", secret: connectorAppSecret("tracker", "first")},
	}
	output := renderedSharedSteps(connectorAzureBrokerCleanupSteps(build.getActionPin("actions/upload-artifact"), "", "agent", brokers))
	require.Less(t, strings.Index(output, "broker tracker/second"), strings.Index(output, "broker tracker/first"))
	require.Contains(t, output, "Stop connector Azure OIDC broker tracker/second")
	a := "steps." + connectorAppStepID(brokers[0].secret)
	b := "steps." + connectorAppStepID(brokers[1].secret)
	require.Contains(t, output, "("+a+".outcome == 'success' || "+b+".outcome == 'success')")
	require.Contains(t, output, a+"_stop.outcome == 'success')) && ("+b+".outcome == 'skipped'")
	require.Contains(t, output, b+"_stop.outcome == 'success'")
}

func TestConnectorAzureBrokerEvidenceArtifacts(t *testing.T) {
	const read = "tools:\n  tracker: [get-issue]\n"
	const write = "safe-outputs:\n  environment: connector-publish\n  tracker-add-comment:\n"
	for _, tc := range []struct {
		name, selection string
		reader, writer  bool
	}{
		{"import-only", "", false, false},
		{"reader", read, true, false},
		{"writer", write, false, true},
		{"both", read + write, true, true},
		{"staged", read + "safe-outputs:\n  tracker-add-comment:\n    staged: true\n", true, false},
		{"conditional", "safe-outputs:\n  environment: connector-publish\n  tracker-add-comment:\n    staged: ${{ inputs.stage }}\n", false, true},
	} {
		for _, workflowCall := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/call=%t", tc.name, workflowCall), func(t *testing.T) {
				c, root := awConnectorCompiler(t)
				header := awConnectorHeader
				prefix := ""
				if workflowCall {
					header = strings.Replace(header, "on: workflow_dispatch\n", "on: workflow_call\n", 1)
					prefix = "${{ needs.activation.outputs.artifact_prefix }}"
				}
				source := connectorAzureSource(t)
				require.NoError(t, os.WriteFile(filepath.Join(root, "connector.md"), []byte("---\n"+source+"---\n"), 0600))
				data, err := c.ParseWorkflowString(header+"imports: [connector.md]\n"+tc.selection+"---\nReview.\n", root+"/proof.md")
				require.NoError(t, err)
				output, err := c.CompileToYAML(data, root+"/proof.md")
				require.NoError(t, err)
				var workflow struct {
					Jobs map[string]struct {
						Permissions map[string]string
						Steps       []map[string]any
					}
				}
				require.NoError(t, yaml.Unmarshal([]byte(output), &workflow))
				conclusion := workflow.Jobs["conclusion"]
				require.Equal(t, "read", conclusion.Permissions["actions"])
				for _, phase := range []struct {
					name, job string
					selected  bool
				}{{"agent", "agent", tc.reader}, {"safe-output", "safe_outputs", tc.writer}} {
					job := workflow.Jobs[phase.job]
					uploadName := "Upload Azure token broker " + phase.name + " evidence"
					downloadName := "Download Azure token broker " + phase.name + " evidence"
					upload, stop, publish, clear, download, generation, manifest := -1, -1, -1, -1, -1, -1, -1
					for i, step := range job.Steps {
						name, _ := step["name"].(string)
						if strings.HasPrefix(name, "Stop connector Azure OIDC broker ") {
							stop = i
							env := step["env"].(map[string]any)
							require.NotContains(t, env, "GH_AW_CONNECTOR_AUDIT_OUTPUT")
						}
						if name == "Publish sanitized Azure token broker evidence" {
							publish = i
							require.Equal(t, "publish_azure_broker_audit", step["id"])
							require.Equal(t, "always()", step["if"])
							require.Equal(t, true, step["continue-on-error"])
							credential := "reader"
							if phase.name == "safe-output" {
								credential = "writer"
							}
							require.Equal(t, "${{ "+connectorAzureDirectory(connectorAppSecret("tracker", credential))+" }}", step["env"].(map[string]any)["GH_AW_CONNECTOR_AUDIT_DIRECTORY_0"])
							require.Equal(t, "node \"$RUNNER_TEMP/gh-aw/actions/connector_azure_oidc.cjs\" publish", step["run"])
						}
						if name == uploadName {
							upload = i
							condition := step["if"].(string)
							require.Contains(t, condition, "always() && steps.publish_azure_broker_audit.outcome == 'success' && steps.publish_azure_broker_audit.outputs.path != ''")
							credential := "reader"
							if phase.name == "safe-output" {
								credential = "writer"
							}
							broker := "steps." + connectorAppStepID(connectorAppSecret("tracker", credential))
							require.Contains(t, condition, broker+".outcome == 'success'")
							require.Contains(t, condition, broker+".outcome == 'skipped'")
							require.Contains(t, condition, broker+"_stop.outcome == 'success'")
							require.Equal(t, true, step["continue-on-error"])
							require.Equal(t, strings.Split(c.getActionPin("actions/upload-artifact"), " #")[0], step["uses"])
							with := step["with"].(map[string]any)
							require.Equal(t, prefix+"azure-token-broker-"+phase.name, with["name"])
							require.Equal(t, "${{ steps.publish_azure_broker_audit.outputs.path }}", with["path"])
							require.Equal(t, "ignore", with["if-no-files-found"])
						}
					}
					for i, step := range conclusion.Steps {
						switch step["name"] {
						case "Download Safe Outputs Items Manifest":
							manifest = i
						case "Clear Azure token broker evidence directory":
							clear = i
							require.Equal(t, "clear_azure_broker_evidence", step["id"])
							require.Equal(t, "always()", step["if"])
							require.Contains(t, step["run"], "rm -rf -- /tmp/gh-aw/azure-broker")
							require.Contains(t, step["run"], "test ! -L /tmp/gh-aw")
						case downloadName:
							download = i
							require.Equal(t, "always() && steps.clear_azure_broker_evidence.outcome == 'success'", step["if"])
							require.Equal(t, true, step["continue-on-error"])
							require.Equal(t, strings.Split(c.getActionPin("actions/download-artifact"), " #")[0], step["uses"])
							with := step["with"].(map[string]any)
							require.Equal(t, prefix+"azure-token-broker-"+phase.name, with["name"])
							require.Equal(t, "/tmp/gh-aw/azure-broker/"+phase.name, with["path"])
						case "Generate usage activity summary and unified session":
							generation = i
							require.Equal(t, "always() && steps.clear_azure_broker_evidence.outcome == 'success'", step["if"])
						}
					}
					require.NotEqual(t, -1, generation)
					require.GreaterOrEqual(t, clear, 0)
					require.GreaterOrEqual(t, manifest, 0)
					require.Less(t, manifest, clear)
					require.Less(t, clear, generation)
					if phase.selected {
						require.NotEqual(t, -1, stop)
						require.Less(t, publish, stop)
						require.Greater(t, upload, stop)
						require.Equal(t, len(job.Steps)-1, upload)
						require.GreaterOrEqual(t, download, 0)
						require.Less(t, clear, download)
						require.Less(t, download, generation)
					} else {
						require.Equal(t, -1, stop)
						require.Equal(t, -1, publish)
						require.Equal(t, -1, upload)
						require.Equal(t, -1, download)
					}
				}
			})
		}
	}
}

func TestConnectorAzureBrokerClearUntrustedEvidence(t *testing.T) {
	c, root := awConnectorCompiler(t)
	data, err := c.ParseWorkflowString(awConnectorHeader+connectorAzureSource(t)+"---\nReview.\n", root+"/proof.md")
	require.NoError(t, err)
	output, err := c.CompileToYAML(data, root+"/proof.md")
	require.NoError(t, err)
	var workflow struct {
		Jobs map[string]struct {
			Steps []map[string]any
		}
	}
	require.NoError(t, yaml.Unmarshal([]byte(output), &workflow))
	var clear string
	for _, step := range workflow.Jobs["conclusion"].Steps {
		if step["name"] == "Clear Azure token broker evidence directory" {
			require.Equal(t, "bash", step["shell"])
			clear = step["run"].(string)
		}
	}
	require.NotEmpty(t, clear)
	workspace := t.TempDir()
	target := filepath.Join(workspace, "gh-aw")
	require.NoError(t, os.MkdirAll(filepath.Join(target, "azure-broker", "agent"), 0700))
	require.NoError(t, os.WriteFile(filepath.Join(target, "azure-broker", "agent", "azure_token_broker.jsonl"), []byte("spoof"), 0600))
	run := strings.ReplaceAll(clear, "/tmp/gh-aw", strconv.Quote(target))
	require.NoError(t, exec.Command("bash", "-e", "-o", "pipefail", "-c", run).Run())
	_, err = os.Lstat(filepath.Join(target, "azure-broker"))
	require.True(t, os.IsNotExist(err))

	require.NoError(t, os.Symlink(workspace, filepath.Join(target, "azure-broker")))
	require.NoError(t, exec.Command("bash", "-e", "-o", "pipefail", "-c", run).Run())
	_, err = os.Lstat(filepath.Join(target, "azure-broker"))
	require.True(t, os.IsNotExist(err))

	require.NoError(t, os.Remove(target))
	require.NoError(t, os.Symlink(workspace, target))
	require.Error(t, exec.Command("bash", "-e", "-o", "pipefail", "-c", run).Run())
}

func TestConnectorAzureReaderPrivateSocketConfig(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("private connector sockets require Linux")
	}
	for _, engine := range []string{"copilot", "claude", "codex", "gemini", "pi"} {
		t.Run(engine, func(t *testing.T) {
			c, root := awConnectorCompiler(t)
			source := strings.Replace(awConnectorHeader, "engine: copilot", "engine: "+engine, 1)
			data, err := c.ParseWorkflowString(source+connectorAzureSource(t)+"tools:\n  tracker: [get-issue]\n---\nReview.\n", root+"/proof.md")
			require.NoError(t, err)
			output, err := c.CompileToYAML(data, root+"/proof.md")
			require.NoError(t, err)
			var workflow struct {
				Jobs map[string]struct {
					Steps []struct {
						ID  string
						Run string
						Env map[string]string
					}
				}
			}
			require.NoError(t, yaml.Unmarshal([]byte(output), &workflow))
			var run string
			for _, step := range workflow.Jobs["agent"].Steps {
				if step.ID == "agentic_execution" {
					run = step.Run
					require.Equal(t, "${{ "+connectorAzureDirectory(connectorAppSecret("tracker", "reader"))+" }}", step.Env[connectorAzurePrivateDirEnv(0)])
				} else {
					require.NotContains(t, step.Env, connectorAzurePrivateDirEnv(0))
				}
			}
			require.Contains(t, run, "privateHostSocketDirs")
			require.Contains(t, run, "--exclude-env "+connectorAzurePrivateDirEnv(0))
			require.Contains(t, run, "/usr/local/bin/awf")
			installed := false
			for _, step := range workflow.Jobs["agent"].Steps {
				if strings.Contains(step.Run, "install_awf_binary.sh") {
					installed = true
					require.NotContains(t, step.Run, "--rootless")
				}
			}
			require.True(t, installed)
			for line := range strings.SplitSeq(run, "\n") {
				if !strings.HasPrefix(line, "node -e ") || !strings.Contains(line, "privateHostSocketDirs") {
					continue
				}
				temp, err := os.MkdirTemp("", "aw-")
				require.NoError(t, err)
				t.Cleanup(func() { require.NoError(t, os.RemoveAll(temp)) })
				require.NoError(t, os.Mkdir(filepath.Join(temp, "gh-aw"), 0o700))
				configPath := filepath.Join(temp, "gh-aw", "awf-config.json")
				require.NoError(t, os.WriteFile(configPath, []byte(`{"filesystem":{"allowWrite":["/workspace"]}}`), 0o600))
				directory := filepath.Join(temp, `dir "with $special"`)
				require.NoError(t, os.Mkdir(directory, 0o700))
				listener, err := net.Listen("unix", filepath.Join(directory, "token.sock"))
				require.NoError(t, err)
				defer listener.Close()
				cmd := exec.Command("bash", "-c", line)
				cmd.Env = append(os.Environ(), "RUNNER_TEMP="+temp, connectorAzurePrivateDirEnv(0)+"="+directory)
				require.NoError(t, cmd.Run())
				content, err := os.ReadFile(configPath)
				require.NoError(t, err)
				var config struct {
					Filesystem struct {
						AllowWrite            []string
						PrivateHostSocketDirs []string
					}
				}
				require.NoError(t, json.Unmarshal(content, &config))
				require.Equal(t, []string{directory}, config.Filesystem.PrivateHostSocketDirs)
				require.Equal(t, []string{"/workspace"}, config.Filesystem.AllowWrite)
				cmd = exec.Command("bash", "-c", line)
				cmd.Env = append(os.Environ(), "RUNNER_TEMP="+temp, connectorAzurePrivateDirEnv(0)+"=")
				require.Error(t, cmd.Run())
				require.NoError(t, listener.Close())
				cmd = exec.Command("bash", "-c", line)
				cmd.Env = append(os.Environ(), "RUNNER_TEMP="+temp, connectorAzurePrivateDirEnv(0)+"="+directory)
				require.Error(t, cmd.Run())
				require.NoError(t, os.WriteFile(filepath.Join(directory, "token.sock"), nil, 0o600))
				cmd = exec.Command("bash", "-c", line)
				cmd.Env = append(os.Environ(), "RUNNER_TEMP="+temp, connectorAzurePrivateDirEnv(0)+"="+directory)
				require.Error(t, cmd.Run())
				cmd = exec.Command("bash", "-c", line)
				cmd.Env = append(os.Environ(), "RUNNER_TEMP="+temp, connectorAzurePrivateDirEnv(0)+"=relative")
				require.Error(t, cmd.Run())
				return
			}
			t.Fatal("missing private socket config update")
		})
	}
}

func TestConnectorAzureReaderMultiplePrivateSockets(t *testing.T) {
	var frontmatter map[string]any
	require.NoError(t, yaml.Unmarshal([]byte(connectorAzureSource(t)), &frontmatter))
	connectors := frontmatter["connectors"].(map[string]any)
	connectors["other"] = connectors["tracker"]
	source, err := yaml.Marshal(frontmatter)
	require.NoError(t, err)
	c, root := awConnectorCompiler(t)
	data, err := c.ParseWorkflowString(awConnectorHeader+string(source)+"tools:\n  tracker: [get-issue]\n  other: [get-issue]\n---\nReview.\n", root+"/proof.md")
	require.NoError(t, err)
	output, err := c.CompileToYAML(data, root+"/proof.md")
	require.NoError(t, err)
	for i, alias := range []string{"other", "tracker"} {
		require.Contains(t, output, connectorAzurePrivateDirEnv(i)+": ${{ "+connectorAzureDirectory(connectorAppSecret(alias, "reader"))+" }}")
		require.Contains(t, output, "--exclude-env "+connectorAzurePrivateDirEnv(i))
	}
	var workflow struct {
		Jobs map[string]struct {
			Steps []map[string]any
		}
	}
	require.NoError(t, yaml.Unmarshal([]byte(output), &workflow))
	steps := workflow.Jobs["agent"].Steps
	stops, uploads := 0, 0
	for i, step := range steps {
		name, _ := step["name"].(string)
		if strings.HasPrefix(name, "Stop connector Azure OIDC broker ") {
			stops++
			require.Less(t, i, len(steps)-1)
			require.NotContains(t, step["env"].(map[string]any), "GH_AW_CONNECTOR_AUDIT_OUTPUT")
		}
		if name == "Upload Azure token broker agent evidence" {
			uploads++
		}
	}
	require.Equal(t, 2, stops)
	publish := steps[len(steps)-4]
	require.Equal(t, "Publish sanitized Azure token broker evidence", publish["name"])
	for i, alias := range []string{"other", "tracker"} {
		require.Equal(t, "${{ "+connectorAzureDirectory(connectorAppSecret(alias, "reader"))+" }}", publish["env"].(map[string]any)[fmt.Sprintf("GH_AW_CONNECTOR_AUDIT_DIRECTORY_%d", i)])
	}
	require.Equal(t, "Upload Azure token broker agent evidence", steps[len(steps)-1]["name"])
	require.Equal(t, 1, uploads)
	condition := steps[len(steps)-1]["if"].(string)
	for _, alias := range []string{"other", "tracker"} {
		broker := "steps." + connectorAppStepID(connectorAppSecret(alias, "reader"))
		require.Contains(t, condition, broker+".outcome == 'success'")
		require.Contains(t, condition, broker+".outcome == 'skipped'")
		require.Contains(t, condition, broker+"_stop.outcome == 'success'")
	}
}

func TestConnectorAzureBrokerRejectsUnsafeRoutes(t *testing.T) {
	src := connectorAzureSource(t)
	const selection = "tools:\n  tracker: [get-issue]\nsafe-outputs:\n  tracker-add-comment:\n"
	for _, tc := range []struct{ name, replace, with, extra, err string }{
		{"client-expression", "vars.reader_ID", "github.actor", "", "UUIDs or standalone vars"},
		{"invalid-tenant", "12345678-1234-1234-1234-123456789012", "../common", "", "UUIDs or standalone vars"},
		{"invalid-scope", "https://api.example.com/.default", "dynamic", "", "single literal"},
		{"same-client", "vars.writer_ID", "vars.reader_ID", "", "separate client"},
		{"non-bearer", "scheme: bearer", "scheme: raw", "", "Authorization/bearer"},
		{"disabled", "", "", "sandbox:\n  agent: false\n", "sandbox"},
		{"host-access", "", "", "sandbox:\n  agent:\n    runtime: docker-sudo-iptables\n", "sandbox"},
		{"arc-dind", "", "", "runner:\n  topology: arc-dind\n", "privileged local Docker"},
		{"sibling-mount", "", "", "mcp-servers:\n  sibling:\n    type: stdio\n    container: node:22-alpine\n    mounts: ['${RUNNER_TEMP}:/mount:ro']\n", "sibling"},
		{"gateway-mount", "", "", "sandbox:\n  mcp:\n    mounts: ['${RUNNER_TEMP}:/mount:ro']\n", "trusted MCP gateway"},
		{"container", "", "", "container: ubuntu:latest\n", "custom host access"},
		{"services", "", "", "services:\n  redis:\n    image: redis:latest\n", "custom host access"},
		{"setup-steps", "", "", "jobs:\n  agent:\n    setup-steps:\n      - run: echo setup\n", "authored runner steps"},
		{"job-pre-steps", "", "", "jobs:\n  agent:\n    pre-steps:\n      - run: echo setup\n", "authored runner steps"},
		{"secret-masking", "", "", "secret-masking:\n  steps:\n    - run: echo setup\n", "authored runner steps"},
		{"mcp-scripts", "", "", "mcp-scripts:\n  example:\n    description: example\n    script: return 1;\n", "mcp-scripts"},
		{"old-awf", "", "", "sandbox:\n  agent:\n    version: v0.29.20\n", "private socket isolation"},
		{"latest-awf", "", "", "sandbox:\n  agent:\n    version: latest\n", "pinned AWF release"},
		{"prerelease-awf", "", "", "sandbox:\n  agent:\n    version: v0.30.0-rc.1\n", "pinned AWF release"},
		{"workflow-env", "", "", "env:\n  NODE_OPTIONS: --require=/tmp/hook.js\n", "workflow env"},
		{"engine-env", "engine: copilot", "engine:\n  id: copilot\n  env:\n    NODE_OPTIONS: --require=/tmp/hook.js", "", "engine.env"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, root := awConnectorCompiler(t)
			source := awConnectorHeader + src
			if tc.replace != "" {
				source = strings.ReplaceAll(source, tc.replace, tc.with)
			}

			_, err := c.ParseWorkflowString(source+tc.extra+selection+"---\nReview.\n", root+"/proof.md")
			require.ErrorContains(t, err, tc.err)
		})
	}
}

func TestConnectorAzureBrokerAgentID(t *testing.T) {
	const selection = "tools:\n  tracker: [get-issue]\nsafe-outputs:\n  environment: connector-publish\n  tracker-add-comment:\n"
	compile := func(t *testing.T, extra map[string]map[string]string) (string, error) {
		t.Helper()
		c, root := awConnectorCompiler(t)
		data, err := c.ParseWorkflowString(awConnectorHeader+connectorAzureSourceWith(t, extra)+selection+"---\nReview.\n", root+"/proof.md")
		if err != nil {
			return "", err
		}
		return c.CompileToYAML(data, root+"/proof.md")
	}

	t.Run("per-phase agent identities reach only their broker", func(t *testing.T) {
		output, err := compile(t, map[string]map[string]string{
			"reader": {"azure-agent-id": "${{ vars.reader_AGENT_ID }}"},
			"writer": {"azure-agent-id": "aaaaaaaa-1234-1234-1234-123456789012"},
		})
		require.NoError(t, err)
		var workflow struct {
			Jobs map[string]struct{ Steps []map[string]any }
		}
		require.NoError(t, yaml.Unmarshal([]byte(output), &workflow))
		brokerAgentIDs := map[string]string{}
		for jobID, job := range workflow.Jobs {
			for _, step := range job.Steps {
				if run, _ := step["run"].(string); strings.HasSuffix(strings.TrimSpace(run), "connector_azure_oidc.cjs\" start") {
					env, _ := step["env"].(map[string]any)
					id, _ := env["GH_AW_AZURE_AGENT_ID"].(string)
					require.Equal(t, "true", env["GH_AW_AZURE_AGENT_ID_REQUIRED"], jobID)
					brokerAgentIDs[jobID] = id
				}
			}
		}
		require.Equal(t, map[string]string{
			"agent":        "${{ vars.reader_AGENT_ID }}",
			"safe_outputs": "aaaaaaaa-1234-1234-1234-123456789012",
		}, brokerAgentIDs)
		require.Equal(t, 2, strings.Count(output, "GH_AW_AZURE_AGENT_ID:"))
	})

	t.Run("each broker receives the opposite tier identities for runtime separation", func(t *testing.T) {
		output, err := compile(t, map[string]map[string]string{
			"reader": {"azure-agent-id": "${{ vars.reader_AGENT_ID }}"},
			"writer": {"azure-agent-id": "${{ vars.writer_AGENT_ID }}"},
		})
		require.NoError(t, err)
		var workflow struct {
			Jobs map[string]struct{ Steps []map[string]any }
		}
		require.NoError(t, yaml.Unmarshal([]byte(output), &workflow))
		peers := map[string]string{}
		for jobID, job := range workflow.Jobs {
			for _, step := range job.Steps {
				if run, _ := step["run"].(string); strings.HasSuffix(strings.TrimSpace(run), "connector_azure_oidc.cjs\" start") {
					env, _ := step["env"].(map[string]any)
					peers[jobID], _ = env["GH_AW_AZURE_PEER_IDS"].(string)
				}
			}
		}
		require.Equal(t, map[string]string{
			"agent":        "${{ vars.writer_AGENT_ID }},${{ vars.writer_ID }}",
			"safe_outputs": "${{ vars.reader_AGENT_ID }},${{ vars.reader_ID }}",
		}, peers)
	})

	t.Run("omitted agent identity pins plain mode on every broker", func(t *testing.T) {
		output, err := compile(t, nil)
		require.NoError(t, err)
		require.Equal(t, 2, strings.Count(output, "GH_AW_AZURE_AGENT_ID: \"\"\n"))
		require.Equal(t, 2, strings.Count(output, "GH_AW_AZURE_AGENT_ID_REQUIRED: \"false\"\n"))
		require.NotContains(t, output, "GH_AW_AZURE_AGENT_ID_REQUIRED: \"true\"")
		require.NotContains(t, output, "GH_AW_AZURE_PEER_IDS")
	})

	for _, tc := range []struct {
		name   string
		reader map[string]string
		err    string
	}{
		{"expression", map[string]string{"azure-agent-id": "${{ github.actor }}"}, "azure-agent-id"},
		{"secret", map[string]string{"azure-agent-id": "${{ secrets.AGENT_ID }}"}, "azure-agent-id"},
		{"embedded vars", map[string]string{"azure-agent-id": "x${{ vars.reader_AGENT_ID }}"}, "azure-agent-id"},
		{"newline", map[string]string{"azure-agent-id": "${{ vars.reader_AGENT_ID }}\nGH_AW_AZURE_SCOPE: x"}, "azure-agent-id"},
		{"quote", map[string]string{"azure-agent-id": "aaaaaaaa-1234-1234-1234-12345678901\""}, "azure-agent-id"},
		{"same-as-blueprint", map[string]string{"azure-agent-id": "${{ vars.reader_ID }}"}, "distinct from azure-client-id"},
		{"same-as-blueprint literal case", map[string]string{"azure-client-id": "AAAAAAAA-1234-1234-1234-123456789012", "azure-agent-id": "aaaaaaaa-1234-1234-1234-123456789012"}, "distinct from azure-client-id"},
		{"usgovernment", map[string]string{"azure-agent-id": "aaaaaaaa-1234-1234-1234-123456789012", "azure-cloud": "usgovernment"}, "azure-cloud: public"},
		{"china", map[string]string{"azure-agent-id": "aaaaaaaa-1234-1234-1234-123456789012", "azure-cloud": "china"}, "azure-cloud: public"},
	} {
		t.Run("rejects "+tc.name, func(t *testing.T) {
			_, err := compile(t, map[string]map[string]string{"reader": tc.reader})
			require.ErrorContains(t, err, tc.err)
		})
	}

	t.Run("accepts explicit public cloud", func(t *testing.T) {
		_, err := compile(t, map[string]map[string]string{"reader": {"azure-agent-id": "aaaaaaaa-1234-1234-1234-123456789012", "azure-cloud": "public"}})
		require.NoError(t, err)
	})

	for _, tc := range []struct {
		name           string
		reader, writer map[string]string
	}{
		{"shared blueprint with different agents", map[string]string{"azure-client-id": "${{ vars.shared_ID }}", "azure-agent-id": "${{ vars.reader_AGENT_ID }}"}, map[string]string{"azure-client-id": "${{ vars.shared_ID }}", "azure-agent-id": "${{ vars.writer_AGENT_ID }}"}},
		{"shared agent across blueprints", map[string]string{"azure-agent-id": "${{ vars.shared_AGENT_ID }}"}, map[string]string{"azure-agent-id": "${{ vars.SHARED_AGENT_ID }}"}},
		{"writer agent equal to reader blueprint", nil, map[string]string{"azure-agent-id": "${{ vars.reader_ID }}"}},
	} {
		t.Run("rejects reader/writer "+tc.name, func(t *testing.T) {
			c, root := awConnectorCompiler(t)
			source := connectorAzureSourceWith(t, map[string]map[string]string{"reader": tc.reader, "writer": tc.writer})
			_, err := c.ParseWorkflowString(awConnectorHeader+source+selection+"---\nReview.\n", root+"/proof.md")
			require.ErrorContains(t, err, "separate client")
		})
	}

	t.Run("statically staged writer mints no agent identity", func(t *testing.T) {
		c, root := awConnectorCompiler(t)
		source := connectorAzureSourceWith(t, map[string]map[string]string{"writer": {"azure-agent-id": "bbbbbbbb-1234-1234-1234-123456789012"}})
		data, err := c.ParseWorkflowString(awConnectorHeader+source+"tools:\n  tracker: [get-issue]\nsafe-outputs:\n  tracker-add-comment:\n    staged: true\n---\nReview.\n", root+"/proof.md")
		require.NoError(t, err)
		output, err := c.CompileToYAML(data, root+"/proof.md")
		require.NoError(t, err)
		require.NotContains(t, output, "bbbbbbbb-1234-1234-1234-123456789012")
	})

	t.Run("rejects inference phase", func(t *testing.T) {
		registration := ConnectorRegistration{
			Spec:        &connectors.ConnectorSpec{Credentials: map[string]connectors.Credential{"model": {Phase: "inference", Header: "Authorization", Scheme: "bearer"}}},
			Credentials: map[string]connectors.SecretRef{"model": {Secret: connectorAppSecret("gateway", "model")}},
			AzureOIDC: map[string]*ConnectorAzureOIDC{"model": {
				TenantID: "12345678-1234-1234-1234-123456789012", ClientID: "${{ vars.model_ID }}",
				Scope: "https://cognitiveservices.azure.com/.default", AgentID: "aaaaaaaa-1234-1234-1234-123456789012",
			}},
		}
		require.ErrorContains(t, validateConnectorAzureOIDC("gateway", registration), "only for agent and safe-output")
	})
}

func TestConnectorAzureBrokerRequiresAgentSandbox(t *testing.T) {
	for _, tc := range []struct {
		name, sandbox, selection string
		wantError                bool
	}{
		{"reader-disabled", "sandbox:\n  agent: false\n", "tools:\n  tracker: [get-issue]\n", true},
		{"remote-disabled", "sandbox:\n  agent: false\n", "tools:\n  tracker: {remote: [native_read]}\n", true},
		{"writer-disabled", "sandbox:\n  agent: false\n", "safe-outputs:\n  environment: publish\n  tracker-add-comment:\n", true},
		{"conditional-disabled", "sandbox:\n  agent: false\n", "safe-outputs:\n  environment: publish\n  tracker-add-comment:\n    staged: ${{ inputs.stage }}\n", true},
		{"staged-disabled", "sandbox:\n  agent: false\n", "safe-outputs:\n  threat-detection: false\n  tracker-add-comment:\n    staged: true\n", false},
		{"import-disabled", "sandbox:\n  agent: false\n", "", false},
		{"writer-default", "", "safe-outputs:\n  environment: publish\n  tracker-add-comment:\n", false},
		{"writer-enabled", "sandbox:\n  agent: awf\n", "safe-outputs:\n  environment: publish\n  tracker-add-comment:\n", false},
		{"reader-minimum-awf", "sandbox:\n  agent:\n    version: v0.29.21\n", "tools:\n  tracker: [get-issue]\n", false},
		{"reader-rootless-cli", "runner:\n  installation: rootless\n", "tools:\n  tracker: [get-issue]\n", false},
		{"import-arc-dind", "runner:\n  topology: arc-dind\n", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, root := awConnectorCompiler(t)
			data, err := c.ParseWorkflowString(awConnectorHeader+"strict: false\nfeatures:\n  dangerously-disable-sandbox-agent: true\n"+connectorAzureSource(t)+tc.sandbox+tc.selection+"---\nReview.\n", root+"/proof.md")
			if tc.wantError {
				require.ErrorContains(t, err, "connector Azure OIDC brokers require an enabled sandbox.agent")
				return
			}
			require.NoError(t, err)
			_, err = c.CompileToYAML(data, root+"/proof.md")
			require.NoError(t, err)
		})
	}
}

func TestConnectorAzureWriterRequiresExclusiveEnvironment(t *testing.T) {
	const write = "safe-outputs:\n  tracker-add-comment:\n"
	for _, tc := range []struct{ name, selection, message string }{
		{"missing", write, "dedicated literal"},
		{"dynamic", write + "  environment: ${{ inputs.stage }}\n", "dedicated literal"},
		{"shared", "environment: Publish\n" + write + "  environment: publish\n", "must not share"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, root := awConnectorCompiler(t)
			data, err := c.ParseWorkflowString(awConnectorHeader+connectorAzureSource(t)+tc.selection+"---\nReview.\n", root+"/proof.md")
			require.NoError(t, err)
			_, err = c.CompileToYAML(data, root+"/proof.md")
			require.ErrorContains(t, err, tc.message)
		})
	}
}

func TestConnectorAzureWriterRejectsOtherJobEnvironments(t *testing.T) {
	const write = "safe-outputs:\n  environment: publish\n  tracker-add-comment:\n"
	for _, tc := range []struct {
		name, job, want string
	}{
		{"same name", "environment: publish", "must not share"},
		{"case insensitive", "environment: PUBLISH", "must not share"},
		{"object name", "environment:\n      name: publish", "must not share"},
		{"dynamic name", "environment: ${{ inputs.environment }}", "dynamically select"},
		{"distinct name", "environment: test", ""},
		{"no environment", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, root := awConnectorCompiler(t)
			jobs := "jobs:\n  other:\n    runs-on: ubuntu-latest\n    steps:\n      - run: echo ok\n"
			if tc.job != "" {
				jobs += "    " + tc.job + "\n"
			}
			data, err := c.ParseWorkflowString(awConnectorHeader+connectorAzureSource(t)+jobs+write+"---\nReview.\n", root+"/proof.md")
			require.NoError(t, err)
			_, err = c.CompileToYAML(data, root+"/proof.md")
			if tc.want == "" {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, "job other")
				require.ErrorContains(t, err, tc.want)
			}
		})
	}
}

func TestConnectorAzureWriterIdentityOnlyForLiveWrites(t *testing.T) {
	const read = "tools:\n  tracker: [get-issue]\n"
	for _, tc := range []struct {
		name, selection string
		forceStaged     bool
		wantError       bool
	}{
		{"live", "safe-outputs:\n  environment: publish\n  tracker-add-comment:\n", false, true},
		{"staged", "safe-outputs:\n  tracker-add-comment:\n    staged: true\n", false, false},
		{"forced", "safe-outputs:\n  tracker-add-comment:\n", true, false},
		{"conditional", "safe-outputs:\n  environment: publish\n  tracker-add-comment:\n    staged: ${{ inputs.stage }}\n", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, root := awConnectorCompiler(t)
			c.forceStaged = tc.forceStaged
			source := strings.ReplaceAll(connectorAzureSource(t), "vars.writer_ID", "vars.reader_ID")
			_, err := c.ParseWorkflowString(awConnectorHeader+source+read+tc.selection+"---\nReview.\n", root+"/proof.md")
			if tc.wantError {
				require.ErrorContains(t, err, "separate client")
			} else {
				require.NoError(t, err)
			}
		})
	}
}

func TestConnectorAzureBrokerRejectsWindows(t *testing.T) {
	for _, tc := range []struct{ name, selection, phase string }{
		{"reader", "runs-on: windows-latest\ntools:\n  tracker: [get-issue]\n", "agent"},
		{"writer", "safe-outputs:\n  runs-on: windows-latest\n  environment: publish\n  tracker-add-comment:\n", "safe-output"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, root := awConnectorCompiler(t)
			data, err := c.ParseWorkflowString(awConnectorHeader+connectorAzureSource(t)+tc.selection+"---\nReview.\n", root+"/proof.md")
			require.NoError(t, err)
			_, err = c.CompileToYAML(data, root+"/proof.md")
			require.ErrorContains(t, err, "connector Azure OIDC "+tc.phase+" requires a non-Windows runner")
		})
	}
}

func TestConnectorAzureWriterRejectsNativeInferenceIdentity(t *testing.T) {
	c, root := awConnectorCompiler(t)
	selection := "safe-outputs:\n  environment: publish\n  tracker-add-comment:\n"
	data, err := c.ParseWorkflowString(awConnectorHeader+connectorAzureSource(t)+selection+"---\nReview.\n", root+"/proof.md")
	require.NoError(t, err)
	data.Engine.Auth = &EngineAuthConfig{
		Type: "github-oidc", Provider: "azure", AzureClientID: "${{ vars.writer_ID }}",
	}
	require.ErrorContains(t, c.validateConnectorAzureBoundary(data), "separate client")
	data.Engine.Auth.AzureClientID = "${{ vars.other_ID }}"
	require.NoError(t, c.validateConnectorAzureBoundary(data))
}
