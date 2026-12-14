//go:build !integration

package workflow

import (
	"crypto/sha256"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/exp/golden"
	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/stringutil"
	"github.com/github/gh-aw/pkg/testutil"
	"github.com/stretchr/testify/require"
)

const hostContractEngine = `---
engine:
  id: harness-engine
  version: "1.45.0"
  display-name: Harness Engine
  behaviors:
    secret-strategy: universal-llm-consumer
    execution:
      command-name: harness-engine
      step-name: Execute Harness Engine
---
`

// Review intentional compiler changes before refreshing with:
// go test ./pkg/workflow -run '^TestCompilerHostContract$' -update
func TestCompilerHostContract(t *testing.T) {
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if strings.HasPrefix(key, "GH_AW_") || strings.HasPrefix(key, "GITHUB_") {
			t.Setenv(key, "")
		}
	}
	t.Setenv("GH_HOST", "github.com")
	t.Setenv("NO_COLOR", "1")
	t.Setenv("GH_AW_DEFAULT_UTC", "+00:00")
	t.Setenv("PATH", "")
	t.Setenv("HOME", ".")
	defer SetVersion(GetVersion())
	SetVersion("dev")
	defer SetIsRelease(IsRelease())
	SetIsRelease(false)

	transport := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = transport })
	http.DefaultTransport = engineReleaseRoundTripper(func(req *http.Request) (*http.Response, error) {
		t.Errorf("unexpected network request to %s", req.URL.Host)
		return nil, fmt.Errorf("offline compilation")
	})

	packageDir, err := os.Getwd()
	require.NoError(t, err)
	var baseline strings.Builder
	for _, fixture := range []struct {
		name, frontmatter string
	}{
		{"imported", `on: workflow_dispatch
engine:
  id: harness-engine
  model: copilot/gpt-5
imports:
  - shared/engine.md`},
		{"reusable", `on:
  workflow_call:
    secrets:
      REPORT_KEY:
        required: true
engine: copilot`},
		{"staged", `on: workflow_dispatch
engine: copilot
safe-outputs:
  staged: true
  create-issue:
    max: 1`},
		{"invalid", `on: workflow_dispatch
engine: copilot
safe-outputs:
  dispatch-workflow:
    workflows: [invalid, missing]`},
	} {
		source := "---\n" + fixture.frontmatter + "\npermissions:\n  contents: read\n  copilot-requests: none\n---\n# Host contract\nSummarize changes.\n"
		for _, host := range []string{"file", "string", "verification"} {
			t.Logf("%s/%s", fixture.name, host)
			fmt.Fprintf(&baseline, "[%s/%s]\n", fixture.name, host)
			checkContractHost(t, &baseline, host, fixture.name, source)
		}
	}
	t.Chdir(packageDir)
	golden.RequireEqual(t, baseline.String())
}

func checkContractHost(t *testing.T, baseline *strings.Builder, host, name, source string) {
	t.Chdir(t.TempDir())
	path := filepath.Join(constants.WorkflowsDir, name+".md")
	shared := filepath.Join(constants.WorkflowsDir, "shared", "engine.md")
	require.NoError(t, os.MkdirAll(filepath.Dir(shared), constants.DirPermOwnerOnly))
	require.NoError(t, os.WriteFile(shared, []byte(hostContractEngine), constants.FilePermSensitive))
	require.NoError(t, os.WriteFile(path, []byte(source), constants.FilePermSensitive))
	want := hostContractTree(t)

	var output string
	var err error
	stderr := testutil.CaptureStderr(t, func() {
		output, err = compileContractHost(host, path, source)
	})
	fmt.Fprintf(baseline, "stderr: %q\n", stderr)
	if name == "invalid" {
		require.Error(t, err)
		require.Empty(t, output)
		require.ErrorContains(t, err, "Found 2 dispatch-workflow errors:")
		fmt.Fprintf(baseline, "error: %q\n", err.Error())
	} else {
		require.NoError(t, err, "%s", stderr)
		if host == "file" {
			lock := stringutil.MarkdownToLockFile(path)
			raw, readErr := os.ReadFile(lock)
			require.NoError(t, readErr)
			output = string(raw)
			want[filepath.ToSlash(lock)] = output
		}
		require.NotEmpty(t, output)
		if name == "staged" {
			require.True(t, testAWFConfigPayloadRE.MatchString(output), "missing AWF config")
			require.True(t, testContainerPinRE.MatchString(output), "missing container digest")
		}
		// Fingerprint every byte, including headers, inline prompts and runtime pins.
		fmt.Fprintf(baseline, "yaml sha256: %x\n", sha256.Sum256([]byte(output)))
	}
	require.Equal(t, want, hostContractTree(t))
}

func compileContractHost(host, path, source string) (string, error) {
	var c *Compiler
	if host == "verification" {
		c = NewAuthorizationVerificationCompiler(".")
	} else {
		c = NewCompiler(WithWorkflowIdentifier(filepath.ToSlash(path)))
		c.gitRoot = "."
		c.GetSharedActionResolver().offline = true
		c.getSharedImportCache().SetLocalOnlyRoot(".")
		c.SetPriorManifests(map[string]*GHAWManifest{
			stringutil.MarkdownToLockFile(path): {Version: currentGHAWManifestVersion},
		})
	}
	c.engineReleaseNow = func() time.Time { return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) }
	c.engineReleaseCache = &engineReleaseCache{entries: map[string]engineReleaseMetadata{}}
	c.SetRepositorySlug("example/project")
	switch host {
	case "file":
		return "", c.CompileWorkflow(path)
	case "string":
		data, err := c.ParseWorkflowString(source, path)
		if err != nil {
			return "", err
		}
		return c.CompileToYAML(data, path)
	default:
		_, output, err := c.CompileAuthorizationSnapshot(path)
		return output, err
	}
}

func hostContractTree(t *testing.T) map[string]string {
	t.Helper()
	files := make(map[string]string)
	require.NoError(t, fs.WalkDir(os.DirFS("."), ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			files[path+"/"] = ""
			return nil
		}
		data, err := os.ReadFile(path)
		files[path] = string(data)
		return err
	}))
	return files
}
