package workflow

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/github/gh-aw/pkg/workflow/feature/runtimes"
	"github.com/goccy/go-yaml"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNpmLiteralVersionRange(t *testing.T) {
	for _, step := range []GitHubActionStep{
		GenerateNpmInstallStepsWithScope("cli", ">=1.2.3", "Install", "cli", NPMInstallOptions{})[0],
		GenerateMicroVMNpmCLIInstallStep("cli", ">=1.2.3", "Install", "cli", false, false, 0),
	} {
		require.Contains(t, strings.Join(step, "\n"), "cli@'>=1.2.3'")
	}
}

func TestNpmEngineCooldownAtInstallationTime(t *testing.T) {
	npm, err := exec.LookPath("npm")
	if err != nil {
		t.Skip("npm is required for the local registry installation test")
	}
	configJSON, err := exec.Command(npm, "config", "list", "--json").Output()
	require.NoError(t, err)
	var config map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(configJSON, &config))
	if _, supported := config["min-release-age"]; !supported {
		t.Skip("npm with built-in min-release-age support is required")
	}

	var archive bytes.Buffer
	gz := gzip.NewWriter(&archive)
	tw := tar.NewWriter(gz)
	scripts := map[string]string{}
	for _, phase := range []string{"preinstall", "install", "postinstall"} {
		scripts[phase] = fmt.Sprintf(`node -e 'require("fs").appendFileSync(process.env.GH_AW_TEST_INSTALL_MARKER, "%s\n")'`, phase)
	}
	packageJSON, err := json.Marshal(map[string]any{
		"name": "cooldown-test", "version": "1.2.3",
		"bin": map[string]string{"cooldown-test": "cli.js"}, "scripts": scripts,
	})
	require.NoError(t, err)
	for name, content := range map[string]string{
		"package/package.json": string(packageJSON),
		"package/cli.js":       "#!/usr/bin/env node\n",
	} {
		require.NoError(t, tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(content)), Typeflag: tar.TypeReg}))
		_, err := tw.Write([]byte(content))
		require.NoError(t, err)
	}
	require.NoError(t, tw.Close())
	require.NoError(t, gz.Close())

	for _, test := range []struct {
		name    string
		ageDays int
		days    int
		allowed bool
		scripts bool
	}{
		{"recent-pinned-release", 1, 3, false, false},
		{"old-pinned-release", 8, 3, true, false},
		{"custom-cooldown-rejects", 4, 7, false, false},
		{"custom-cooldown-allows", 8, 7, true, false},
		{"disabled-cooldown", 1, 0, true, false},
		{"install-scripts-opt-in", 8, 0, true, true},
	} {
		for _, mode := range []string{"host", "global", "microVM"} {
			t.Run(test.name+"/"+mode, func(t *testing.T) {
				var downloads atomic.Int32
				registry := httptest.NewUnstartedServer(nil)
				registryURL := "http://" + registry.Listener.Addr().String()
				registry.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					switch r.URL.Path {
					case "/cooldown-test":
						w.Header().Set("Content-Type", "application/json")
						metadata := map[string]any{
							"name":      "cooldown-test",
							"dist-tags": map[string]string{"latest": "1.2.3"},
							"versions": map[string]any{"1.2.3": map[string]any{
								"name": "cooldown-test", "version": "1.2.3",
								"scripts": scripts,
								"bin":     map[string]string{"cooldown-test": "cli.js"},
								"dist":    map[string]string{"tarball": registryURL + "/archive.tgz"},
							}},
							"time": map[string]string{"1.2.3": time.Now().Add(-time.Duration(test.ageDays) * 24 * time.Hour).UTC().Format(time.RFC3339)},
						}
						if err := json.NewEncoder(w).Encode(metadata); err != nil {
							t.Errorf("encode package metadata: %v", err)
						}
					case "/archive.tgz":
						downloads.Add(1)
						_, _ = w.Write(archive.Bytes())
					default:
						http.NotFound(w, r)
					}
				})
				registry.Start()
				defer registry.Close()

				dir := t.TempDir()
				if _, supported := config["allow-scripts"]; supported {
					// npm 12 requires approval even without ignore-scripts. Approve only
					// the fixture so suppression cases still exercise ignore-scripts.
					require.NoError(t, os.WriteFile(filepath.Join(dir, ".npmrc"), []byte("allow-scripts=cooldown-test@1.2.3\n"), 0o600))
				}
				marker := filepath.Join(dir, "install-scripts.txt")
				days := test.days
				step := GenerateNpmInstallStepsWithScope("cooldown-test", "${{ inputs.version }}", "Install", "cooldown-test", NPMInstallOptions{
					CooldownDays:      &days,
					IsGlobal:          mode == "global",
					RunInstallScripts: test.scripts,
				})[0]
				if mode == "microVM" {
					step = GenerateMicroVMNpmCLIInstallStep("cooldown-test", "${{ inputs.version }}", "Install", "cooldown-test", test.scripts, true, days)
				}
				var parsed []struct {
					Run string            `yaml:"run"`
					Env map[string]string `yaml:"env"`
				}
				require.NoError(t, yaml.Unmarshal([]byte(strings.Join(step, "\n")), &parsed))
				require.Len(t, parsed, 1)
				ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
				defer cancel()
				cmd := exec.CommandContext(ctx, "bash", "-e", "-c", parsed[0].Run)
				cmd.Dir = dir
				cmd.Env = append(os.Environ(),
					"HOME="+dir, "RUNNER_TEMP="+dir,
					"NPM_CONFIG_REGISTRY="+registry.URL,
					"NPM_CONFIG_CACHE="+filepath.Join(dir, "cache"),
					"NPM_CONFIG_USERCONFIG="+filepath.Join(dir, ".npmrc"),
					"NPM_CONFIG_PREFIX="+filepath.Join(dir, "global"),
					"GH_AW_TEST_INSTALL_MARKER="+marker,
					"NPM_CONFIG_AUDIT=false", "NPM_CONFIG_FUND=false",
					"NPM_CONFIG_FETCH_RETRIES=0",
				)
				for name, value := range parsed[0].Env {
					if name == "ENGINE_VERSION" {
						value = "1.2.3"
					}
					cmd.Env = append(cmd.Env, name+"="+value)
				}
				output, err := cmd.CombinedOutput()
				if test.allowed {
					require.NoError(t, err, "%s", output)
					assert.Positive(t, downloads.Load())
				} else {
					require.Error(t, err, "%s", output)
					assert.Contains(t, string(output), "ETARGET")
					assert.Zero(t, downloads.Load(), "recent releases must be rejected before downloading the archive")
				}
				if test.allowed && test.scripts {
					content, err := os.ReadFile(marker)
					require.NoError(t, err)
					assert.Equal(t, "preinstall\ninstall\npostinstall\n", string(content))
				} else {
					_, err := os.Stat(marker)
					require.ErrorIs(t, err, os.ErrNotExist, "install lifecycle scripts must not run")
				}
			})
		}
	}
}

func TestNpmEngineInstallPathsUseBuiltinCooldown(t *testing.T) {
	for _, days := range []int{0, 3, 7} {
		hostSteps := GenerateNpmInstallSteps("example-engine", "1.2.3", "Install", "example", NPMInstallOptions{
			CooldownDays: &days,
		})
		host := strings.Join(hostSteps[0], "\n")
		assert.Contains(t, host, "run: npm install -g example-engine@1.2.3")
		assert.Contains(t, host, "NPM_CONFIG_IGNORE_SCRIPTS: \"true\"")
		microVM := strings.Join(GenerateMicroVMNpmCLIInstallStep("example-engine", "1.2.3", "Install microVM", "example", false, true, days), "\n")
		for name, step := range map[string]string{"host": host, "microVM": microVM} {
			t.Run(fmt.Sprintf("%s/%d", name, days), func(t *testing.T) {
				assert.Contains(t, step, fmt.Sprintf("NPM_CONFIG_MIN_RELEASE_AGE: \"%d\"", days))
				assert.NotContains(t, step, "npm --version")
				assert.NotContains(t, step, "NPM_VERSION")
				assert.NotContains(t, step, "awk")
			})
		}
	}
}

// TestResolveRuntimeCooldown_NilWorkflowData verifies nil WorkflowData defaults to
// cooldown enabled (true).
func TestResolveRuntimeCooldown_NilWorkflowData(t *testing.T) {
	assert.True(t, resolveRuntimeCooldown(WorkflowData{}.Runtimes, "node"))
}

func TestResolveRuntimeCooldownPrecedence(t *testing.T) {
	for _, tt := range []struct {
		name         string
		main, merged *bool
		want         bool
	}{
		{"default enabled", nil, nil, true},
		{"import disables", nil, new(false), false},
		{"main disables despite import", new(false), new(true), false},
		{"main enables despite import", new(true), new(false), true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			data := &WorkflowData{
				Runtimes: runtimes.Resolved{
					Main:   map[string]runtimes.Entry{"node": {Cooldown: tt.main}},
					Merged: map[string]runtimes.Entry{"node": {Cooldown: tt.merged}},
				},
			}
			assert.Equal(t, tt.want, resolveRuntimeCooldown(data.Runtimes, "node"))
		})
	}
}
