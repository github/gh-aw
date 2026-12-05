//go:build !integration

package cli

import (
	"archive/zip"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/fileutil"
	"github.com/github/gh-aw/pkg/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLogsBuildBulkDownloadArgs(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		owner    string
		repo     string
		hostname string
		repoFlag string
	}{
		{name: "default host", owner: "octo", repo: "repo", repoFlag: "octo/repo"},
		{name: "github.com", owner: "octo", repo: "repo", hostname: "github.com", repoFlag: "github.com/octo/repo"},
		{name: "enterprise host", owner: "octo", repo: "repo", hostname: "ghe.example.com", repoFlag: "ghe.example.com/octo/repo"},
		{name: "implicit repository"},
		{name: "missing owner", repo: "repo", hostname: "ghe.example.com"},
		{name: "missing repo", owner: "octo", hostname: "ghe.example.com"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			outputDir := filepath.Join("logs", "run-42")
			args := buildBulkDownloadArgs(downloadArtifactsOptions{
				runID:     42,
				outputDir: outputDir,
				owner:     tt.owner,
				repo:      tt.repo,
				hostname:  tt.hostname,
			}, nil)
			want := []string{"run", "download", "42", "--dir", outputDir}
			if tt.repoFlag != "" {
				want = append(want, "-R", tt.repoFlag)
			}
			assert.Equal(t, want, args)
		})
	}
}

func TestLogsBuildBulkDownloadArgsWithArtifactNames(t *testing.T) {
	args := buildBulkDownloadArgs(downloadArtifactsOptions{
		runID:     42,
		outputDir: "logs/run-42",
	}, []string{"usage", "agent"})

	assert.Equal(t, []string{
		"run", "download", "42", "--dir", "logs/run-42",
		"--name", "usage", "--name", "agent",
	}, args)
}

func TestListRunArtifactNamesPreservesExplicitPublicHost(t *testing.T) {
	dir := t.TempDir()
	argsFile := filepath.Join(dir, "args")
	fakeGH := filepath.Join(dir, "gh")
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > \"$GH_AW_TEST_GH_ARGS\"\nprintf '%s\\n' 'usage-artifact'\n"
	require.NoError(t, os.WriteFile(fakeGH, []byte(script), 0o755))
	t.Setenv("GH_AW_TEST_GH_ARGS", argsFile)
	t.Setenv("GH_HOST", "ghe.example.com")
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

	names, err := listRunArtifactNames(context.Background(), 42, "octo", "repo", "github.com", false)

	require.NoError(t, err)
	assert.Equal(t, []string{"usage-artifact"}, names)
	args, err := os.ReadFile(argsFile)
	require.NoError(t, err)
	assert.Equal(t, []string{
		"api", "--paginate", "repos/octo/repo/actions/runs/42/artifacts",
		"--jq", ".artifacts[].name", "--hostname", "github.com",
	}, strings.Fields(string(args)))
}

func TestDownloadWorkflowLogs(t *testing.T) {
	t.Skip("Skipping slow network-dependent test")

	// Test the DownloadWorkflowLogs function
	// This should either fail with auth error (if not authenticated)
	// or succeed with no results (if authenticated but no workflows match)
	err := DownloadWorkflowLogs(context.Background(), LogsDownloadOptions{
		Count:       1,
		OutputDir:   "./test-logs",
		SummaryFile: "summary.json",
	})

	// If GitHub CLI is authenticated, the function may succeed but find no results
	// If not authenticated, it should return an auth error
	if err != nil {
		// If there's an error, it should be an authentication or workflow-related error
		errMsg := strings.ToLower(err.Error())
		if !strings.Contains(errMsg, "authentication required") &&
			!strings.Contains(errMsg, "failed to list workflow runs") &&
			!strings.Contains(errMsg, "exit status 1") {
			t.Errorf("Expected authentication error, workflow listing error, or no error, got: %v", err)
		}
	}
	// If err is nil, that's also acceptable (authenticated case with no results)

	// Clean up
	os.RemoveAll("./test-logs")
}

func TestDirExists(t *testing.T) {
	t.Parallel()
	tmpDir := testutil.TempDir(t, "test-*")

	// Test existing directory
	if !fileutil.DirExists(tmpDir) {
		t.Errorf("DirExists should return true for existing directory")
	}

	// Test non-existing directory
	nonExistentDir := filepath.Join(tmpDir, "does-not-exist")
	if fileutil.DirExists(nonExistentDir) {
		t.Errorf("DirExists should return false for non-existing directory")
	}

	// Test file vs directory
	testFile := filepath.Join(tmpDir, "testfile")
	err := os.WriteFile(testFile, []byte("test"), 0644)
	if err != nil {
		t.Fatalf("Failed to create test file: %v", err)
	}

	if fileutil.DirExists(testFile) {
		t.Errorf("DirExists should return false for a file")
	}
}

func TestIsDirEmpty(t *testing.T) {
	t.Parallel()
	tmpDir := testutil.TempDir(t, "test-*")

	// Test empty directory
	emptyDir := filepath.Join(tmpDir, "empty")
	err := os.Mkdir(emptyDir, 0755)
	if err != nil {
		t.Fatalf("Failed to create empty directory: %v", err)
	}

	if !fileutil.IsDirEmpty(emptyDir) {
		t.Errorf("IsDirEmpty should return true for empty directory")
	}

	// Test directory with files
	nonEmptyDir := filepath.Join(tmpDir, "nonempty")
	err = os.Mkdir(nonEmptyDir, 0755)
	if err != nil {
		t.Fatalf("Failed to create non-empty directory: %v", err)
	}

	testFile := filepath.Join(nonEmptyDir, "testfile")
	err = os.WriteFile(testFile, []byte("test"), 0644)
	if err != nil {
		t.Fatalf("Failed to create test file: %v", err)
	}

	if fileutil.IsDirEmpty(nonEmptyDir) {
		t.Errorf("IsDirEmpty should return false for directory with files")
	}

	// Test non-existing directory
	nonExistentDir := filepath.Join(tmpDir, "does-not-exist")
	if !fileutil.IsDirEmpty(nonExistentDir) {
		t.Errorf("IsDirEmpty should return true for non-existing directory")
	}
}

func TestErrNoArtifacts(t *testing.T) {
	t.Parallel()
	// Test that ErrNoArtifacts is properly defined and can be used with errors.Is
	err := ErrNoArtifacts
	if !errors.Is(err, ErrNoArtifacts) {
		t.Errorf("errors.Is should return true for ErrNoArtifacts")
	}

	// Test wrapping
	wrappedErr := errors.New("wrapped: " + ErrNoArtifacts.Error())
	if errors.Is(wrappedErr, ErrNoArtifacts) {
		t.Errorf("errors.Is should return false for wrapped error that doesn't use errors.Wrap")
	}
}

func TestIsNonZipArtifactError(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		output   string
		expected bool
	}{
		{
			name:     "zip: not a valid zip file",
			output:   "error downloading github~gh-aw~39RTHX.dockerbuild: error extracting zip archive: zip: not a valid zip file",
			expected: true,
		},
		{
			name:     "generic extraction error without zip signature",
			output:   "error downloading some-artifact: error extracting zip archive: unexpected EOF",
			expected: false,
		},
		{
			name:     "both patterns present",
			output:   "error extracting zip archive: zip: not a valid zip file",
			expected: true,
		},
		{
			name:     "unrelated error",
			output:   "exit status 1: some other failure",
			expected: false,
		},
		{
			name:     "empty output",
			output:   "",
			expected: false,
		},
		{
			name:     "no artifacts found",
			output:   "no valid artifacts found",
			expected: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := isNonZipArtifactError([]byte(tt.output))
			if result != tt.expected {
				t.Errorf("isNonZipArtifactError(%q) = %v, want %v", tt.output, result, tt.expected)
			}
		})
	}
}

func TestIsCaseCollisionArtifactError(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		output   string
		expected bool
	}{
		{
			name:     "case-collision file exists error",
			output:   "error downloading repo-memory-default: error extracting zip archive: error extracting \"memory.md\": open /tmp/artifacts/repo-memory-default/memory.md: file exists",
			expected: true,
		},
		{
			name:     "generic extraction error without file exists",
			output:   "error downloading some-artifact: error extracting zip archive: unexpected EOF",
			expected: false,
		},
		{
			name:     "file exists without extraction context",
			output:   "open /tmp/out/file.txt: file exists",
			expected: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := isCaseCollisionArtifactError([]byte(tt.output))
			if result != tt.expected {
				t.Errorf("isCaseCollisionArtifactError(%q) = %v, want %v", tt.output, result, tt.expected)
			}
		})
	}
}

func TestIsDockerBuildArtifact(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		input    string
		expected bool
	}{
		{
			name:     "typical dockerbuild artifact",
			input:    "github~gh-aw~39RTHX.dockerbuild",
			expected: true,
		},
		{
			name:     "plain dockerbuild suffix",
			input:    "something.dockerbuild",
			expected: true,
		},
		{
			name:     "regular artifact name",
			input:    "agent",
			expected: false,
		},
		{
			name:     "activation artifact",
			input:    "activation",
			expected: false,
		},
		{
			name:     "dockerbuild as substring only",
			input:    "some.dockerbuild.txt",
			expected: false,
		},
		{
			name:     "empty name",
			input:    "",
			expected: false,
		},
		{
			name:     "firewall audit logs",
			input:    "firewall-audit-logs",
			expected: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := isDockerBuildArtifact(tt.input)
			if result != tt.expected {
				t.Errorf("isDockerBuildArtifact(%q) = %v, want %v", tt.input, result, tt.expected)
			}
		})
	}
}

func TestCriticalArtifactNames(t *testing.T) {
	t.Parallel()
	// Verify the list of critical artifacts includes the expected names
	expected := map[string]bool{
		constants.ActivationArtifactName.String():          true,
		constants.AgentArtifactName.String():               true,
		constants.AgentOutputFallbackArtifactName.String(): true,
	}

	if len(criticalArtifactNames) != len(expected) {
		t.Errorf("criticalArtifactNames has %d entries, want %d", len(criticalArtifactNames), len(expected))
	}

	for _, name := range criticalArtifactNames {
		if !expected[name] {
			t.Errorf("unexpected critical artifact name: %q", name)
		}
	}
}

func TestRetryCriticalArtifactsSkipsExisting(t *testing.T) {
	t.Parallel()
	// When a critical artifact directory already exists, retryCriticalArtifacts should
	// skip it (no gh CLI call). We verify by creating existing dirs and checking that
	// the function completes without error (gh CLI is not available in unit tests, so
	// only pre-existing dirs will be skipped; missing ones will fail the gh call silently).
	tmpDir := testutil.TempDir(t, "retry-critical-*")

	// Create all critical artifact dirs so none need downloading
	for _, name := range criticalArtifactNames {
		err := os.MkdirAll(filepath.Join(tmpDir, name), 0755)
		if err != nil {
			t.Fatalf("failed to create dir %s: %v", name, err)
		}
		// Add a file so DirExists returns true
		err = os.WriteFile(filepath.Join(tmpDir, name, "placeholder.txt"), []byte("test"), 0644)
		if err != nil {
			t.Fatalf("failed to create placeholder in %s: %v", name, err)
		}
	}

	// Should complete without panic or error — all dirs exist so no gh CLI calls are made
	retryCriticalArtifacts(context.Background(), downloadArtifactsOptions{runID: 12345, outputDir: tmpDir, verbose: false, owner: "owner", repo: "repo"})

	// Verify the directories are still intact
	for _, name := range criticalArtifactNames {
		dir := filepath.Join(tmpDir, name)
		if !fileutil.DirExists(dir) {
			t.Errorf("expected directory %s to still exist after retry", name)
		}
	}
}

func TestDownloadArtifactsByName_LogsArtifactNamesInCI(t *testing.T) {
	fakeBinDir := testutil.TempDir(t, "fake-gh-*")
	fakeGH := filepath.Join(fakeBinDir, "gh")
	argsLogPath := filepath.Join(fakeBinDir, "gh-args.log")
	fakeGHScript := "#!/bin/sh\nprintf '%s\\n' \"$*\" >> \"" + argsLogPath + "\"\nexit 0\n"
	require.NoError(t, os.WriteFile(fakeGH, []byte(fakeGHScript), 0o755))

	originalPath := os.Getenv("PATH")
	t.Setenv("PATH", fakeBinDir+string(os.PathListSeparator)+originalPath)
	t.Setenv("GITHUB_ACTIONS", "true")

	reader, writer, err := os.Pipe()
	require.NoError(t, err)
	originalStderr := os.Stderr
	os.Stderr = writer
	t.Cleanup(func() {
		os.Stderr = originalStderr
	})

	outputDir := t.TempDir()
	err = downloadArtifactsByName(context.Background(), downloadArtifactsOptions{runID: 12345, outputDir: outputDir}, []string{"usage"})
	require.NoError(t, err)

	require.NoError(t, writer.Close())
	output, err := io.ReadAll(reader)
	require.NoError(t, err)
	assert.Contains(t, string(output), "Downloading artifact: usage")

	argsLog, err := os.ReadFile(argsLogPath)
	require.NoError(t, err)
	assert.Contains(t, string(argsLog), "run download 12345 --name usage")
	assert.Contains(t, string(argsLog), "--dir ")
	assert.NotContains(t, string(argsLog), "--dir "+filepath.Join(outputDir, "usage"))
}

func TestDownloadRunArtifacts_IsolatesAndFlattensOverlappingArtifacts(t *testing.T) {
	fakeBinDir := testutil.TempDir(t, "fake-gh-*")
	fakeGH := filepath.Join(fakeBinDir, "gh")
	fakeGHScript := `#!/bin/sh
if [ "$1" = "api" ]; then
  printf '%s\n' "usage"
  printf '%s\n' "agent"
  exit 0
fi
name=""
dir=""
while [ $# -gt 0 ]; do
  case "$1" in
    --name) name="$2"; shift 2 ;;
    --dir) dir="$2"; shift 2 ;;
    *) shift ;;
  esac
done
mkdir -p "$dir"
if [ -e "$dir/shared.json" ]; then
  exit 1
fi
printf '%s' "$name" > "$dir/shared.json"
if [ "$name" = "agent" ]; then
  mkdir -p "$dir/mcp-logs" "$dir/sandbox/firewall/logs"
  printf '%s' '{}' > "$dir/mcp-logs/rpc-messages.jsonl"
  printf '%s' 'request' > "$dir/sandbox/firewall/logs/access.log"
fi
`
	require.NoError(t, os.WriteFile(fakeGH, []byte(fakeGHScript), 0o755))
	t.Setenv("PATH", fakeBinDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	outputDir := t.TempDir()
	err := downloadRunArtifacts(
		context.Background(),
		downloadArtifactsOptions{runID: 12345, outputDir: outputDir, owner: "github", repo: "gh-aw", artifactFilter: []string{"usage", "agent"}},
	)
	// This is the regression gate: both isolated downloads and final flattening
	// must tolerate overlapping shared.json files without aborting.
	require.NoError(t, err)

	assert.FileExists(t, filepath.Join(outputDir, "shared.json"))
	assert.FileExists(t, filepath.Join(outputDir, "mcp-logs", "rpc-messages.jsonl"))
	assert.FileExists(t, filepath.Join(outputDir, "sandbox", "firewall", "logs", "access.log"))
	assert.NoDirExists(t, filepath.Join(outputDir, "agent"))
}

func TestDownloadRunArtifacts_RetainsCachedEvidenceWhenAdditionalArtifactsDoNotExist(t *testing.T) {
	fakeBinDir := t.TempDir()
	fakeGH := filepath.Join(fakeBinDir, "gh")
	require.NoError(t, os.WriteFile(fakeGH, []byte("#!/bin/sh\nif [ \"$1\" = api ]; then\n  printf '%s\\n' info usage\n  exit 0\nfi\nexit 1\n"), 0o755))
	t.Setenv("PATH", fakeBinDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	for _, tt := range []struct {
		name   string
		filter []string
		kept   bool
	}{
		{"requested cached evidence", []string{"info", "usage", "safe-outputs-items", "agent-output-fallback"}, true},
		{"unrelated cached evidence", []string{"safe-outputs-items", "agent-output-fallback"}, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			outputDir := t.TempDir()
			require.NoError(t, markArtifactDownloaded(outputDir, "info"))
			require.NoError(t, markArtifactDownloaded(outputDir, "usage"))
			evidencePath := filepath.Join(outputDir, "aw_session.jsonl")
			require.NoError(t, os.WriteFile(evidencePath, []byte("recorded execution evidence\n"), 0o600))

			err := downloadRunArtifacts(context.Background(), downloadArtifactsOptions{
				runID: 12345, outputDir: outputDir, owner: "github", repo: "gh-aw", artifactFilter: tt.filter,
			})
			if tt.kept {
				require.NoError(t, err)
			} else {
				require.ErrorIs(t, err, ErrNoArtifacts)
			}
			evidence, err := os.ReadFile(evidencePath)
			require.NoError(t, err)
			assert.Equal(t, "recorded execution evidence\n", string(evidence))
		})
	}
}

func TestDownloadArtifactsByName_DoesNotCacheFailedStagingDirectory(t *testing.T) {
	fakeBinDir := testutil.TempDir(t, "fake-gh-*")
	fakeGH := filepath.Join(fakeBinDir, "gh")
	statePath := filepath.Join(fakeBinDir, "state")
	fakeGHScript := `#!/bin/sh
dir=""
while [ $# -gt 0 ]; do
  case "$1" in
    --dir) dir="$2"; shift 2 ;;
    *) shift ;;
  esac
done
mkdir -p "$dir"
if [ ! -e "` + statePath + `" ]; then
  : > "` + statePath + `"
  printf '%s' 'partial' > "$dir/partial.txt"
  exit 1
fi
printf '%s' 'complete' > "$dir/complete.txt"
`
	require.NoError(t, os.WriteFile(fakeGH, []byte(fakeGHScript), 0o755))
	t.Setenv("PATH", fakeBinDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	outputDir := t.TempDir()
	err := downloadArtifactsByName(context.Background(), downloadArtifactsOptions{runID: 12345, outputDir: outputDir}, []string{"usage"})
	// downloadArtifactsByName deliberately logs command failures and continues;
	// the regression check is that failed staging content is removed and does not
	// satisfy the cache.
	require.NoError(t, err)
	assert.NoDirExists(t, filepath.Join(outputDir, "usage"))
	assert.Equal(t, []string{"usage"}, findMissingFilterEntries([]string{"usage"}, outputDir))

	err = downloadArtifactsByName(context.Background(), downloadArtifactsOptions{runID: 12345, outputDir: outputDir}, []string{"usage"})
	require.NoError(t, err)
	assert.FileExists(t, filepath.Join(outputDir, "usage", "complete.txt"))
}

func TestDownloadRunArtifacts_UsageFallbackPrefersCompactInfo(t *testing.T) {
	for _, tt := range []struct {
		name      string
		infoName  string
		cached    bool
		harbor    bool
		usageInfo bool
	}{
		{name: "fresh", infoName: "info"},
		{name: "cached", infoName: "info", cached: true},
		{name: "prefixed fresh", infoName: "abc123-info"},
		{name: "prefixed cached", infoName: "abc123-info", cached: true},
		{name: "harbor compact info", infoName: "info", harbor: true},
		{name: "harbor prefixed compact info", infoName: "abc123-info", harbor: true},
		{name: "harbor usage metadata", infoName: "info", harbor: true, usageInfo: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			outputDir := t.TempDir()
			if tt.cached {
				usageDir := filepath.Join(outputDir, "usage")
				require.NoError(t, os.MkdirAll(usageDir, 0o755))
				require.NoError(t, os.WriteFile(filepath.Join(usageDir, "aw_session.jsonl"), []byte("{}\n"), 0o644))
			}
			fakeBinDir := t.TempDir()
			argsLogPath := filepath.Join(fakeBinDir, "gh-args.log")
			usageInfo := ""
			if tt.usageInfo {
				usageInfo = `printf '%s' '{"engine_id":"claude","dry_run":true}' > "$dir/aw_info.json"`
			}
			fakeGHScript := `#!/bin/sh
printf '%s\n' "$*" >> "` + argsLogPath + `"
if [ "$1" = "api" ]; then
  printf '%s\n' "activation" "usage" "` + tt.infoName + `"
  exit 0
fi
name=""
dir=""
while [ $# -gt 0 ]; do
  case "$1" in
    --name) name="$2"; shift 2 ;;
    --dir) dir="$2"; shift 2 ;;
    *) shift ;;
  esac
done
mkdir -p "$dir"
case "$name" in
  usage)
    printf '%s\n' '{}' > "$dir/aw_session.jsonl"
    printf '%s\n' '{}' > "$dir/token_usage.jsonl"
    ` + usageInfo + `
    ;;
  "` + tt.infoName + `")
    printf '%s' '{"engine_id":"claude","dry_run":true}' > "$dir/aw_info.json"
    ;;
  *) exit 1 ;;
esac
`
			require.NoError(t, os.WriteFile(filepath.Join(fakeBinDir, "gh"), []byte(fakeGHScript), 0o755))
			t.Setenv("PATH", fakeBinDir+string(os.PathListSeparator)+os.Getenv("PATH"))

			err := downloadRunArtifacts(context.Background(), downloadArtifactsOptions{
				runID: 12345, outputDir: outputDir, owner: "github", repo: "gh-aw",
				artifactFilter: ResolveArtifactFilter(logsHarborArtifactSets([]string{"usage"}, tt.harbor)),
			})
			require.NoError(t, err)
			awInfo, err := os.ReadFile(filepath.Join(outputDir, "aw_info.json"))
			require.NoError(t, err)
			assert.JSONEq(t, `{"engine_id":"claude","dry_run":true}`, string(awInfo))
			result := DownloadResult{LogsPath: outputDir}
			assert.False(t, applyRunFilters(t.Context(), result, runFilterOpts{engine: "claude", dryRun: true}, false))
			assert.True(t, applyRunFilters(t.Context(), result, runFilterOpts{engine: "copilot"}, false))
			assert.True(t, applyRunFilters(t.Context(), result, runFilterOpts{noDryRun: true}, false))
			argsLog, err := os.ReadFile(argsLogPath)
			require.NoError(t, err)
			if tt.usageInfo {
				assert.NotContains(t, string(argsLog), "--name "+tt.infoName)
			} else {
				assert.Contains(t, string(argsLog), "--name "+tt.infoName)
			}
			assert.NotContains(t, string(argsLog), "--name activation")
			if tt.harbor {
				assert.Contains(t, string(argsLog), "/12345/logs")
			} else {
				assert.NotContains(t, string(argsLog), "/12345/logs")
			}
			assert.NoDirExists(t, filepath.Join(outputDir, tt.infoName))
		})
	}
}

func TestDownloadRunArtifacts_UsageFallbackWhenArtifactListingFails(t *testing.T) {
	for _, cached := range []bool{false, true} {
		for _, infoResult := range []string{"metadata", "download failure", "missing metadata"} {
			cacheState := "fresh"
			if cached {
				cacheState = "cached"
			}
			t.Run(cacheState+"/"+infoResult, func(t *testing.T) {
				outputDir := t.TempDir()
				if cached {
					usageDir := filepath.Join(outputDir, "usage")
					require.NoError(t, os.MkdirAll(usageDir, 0o755))
					require.NoError(t, os.WriteFile(filepath.Join(usageDir, "aw_session.jsonl"), []byte("{}\n"), 0o644))
				}
				fakeBinDir := t.TempDir()
				argsLogPath := filepath.Join(fakeBinDir, "gh-args.log")
				fakeGHScript := `#!/bin/sh
printf '%s\n' "$*" >> "` + argsLogPath + `"
if [ "$1" = "api" ]; then
  printf '%s\n' 'artifact listing unavailable' >&2
  exit 1
fi
name=""
dir=""
while [ $# -gt 0 ]; do
  case "$1" in
    --name) name="$2"; shift 2 ;;
    --dir) dir="$2"; shift 2 ;;
    *) shift ;;
  esac
done
mkdir -p "$dir"
case "$name" in
  usage)
    printf '%s\n' '{}' > "$dir/aw_session.jsonl"
    ;;
  info)
    case "` + infoResult + `" in
      "download failure") exit 1 ;;
      "missing metadata") printf '%s\n' '{}' > "$dir/other.json"; exit 0 ;;
    esac
    printf '%s' '{"engine_id":"claude"}' > "$dir/aw_info.json"
    ;;
  activation)
    printf '%s' '{"engine_id":"copilot"}' > "$dir/aw_info.json"
    ;;
  *) exit 1 ;;
esac
`
				require.NoError(t, os.WriteFile(filepath.Join(fakeBinDir, "gh"), []byte(fakeGHScript), 0o755))
				t.Setenv("PATH", fakeBinDir+string(os.PathListSeparator)+os.Getenv("PATH"))

				err := downloadRunArtifacts(context.Background(), downloadArtifactsOptions{
					runID: 12345, outputDir: outputDir, owner: "github", repo: "gh-aw", artifactFilter: []string{"usage"},
				})
				require.NoError(t, err)
				awInfo, err := os.ReadFile(filepath.Join(outputDir, "aw_info.json"))
				require.NoError(t, err)
				argsLog, err := os.ReadFile(argsLogPath)
				require.NoError(t, err)
				log := string(argsLog)
				assert.Contains(t, log, "api --paginate repos/github/gh-aw/actions/runs/12345/artifacts")
				require.Contains(t, log, "run download 12345 --name info")
				if infoResult == "metadata" {
					assert.JSONEq(t, `{"engine_id":"claude"}`, string(awInfo))
					assert.NotContains(t, log, "--name activation")
				} else {
					assert.JSONEq(t, `{"engine_id":"copilot"}`, string(awInfo))
					require.Contains(t, log, "run download 12345 --name activation")
					assert.Less(t, strings.Index(log, "--name info"), strings.Index(log, "--name activation"))
				}
				assert.NotContains(t, log, "/12345/logs")
			})
		}
	}
}

func TestDownloadRunArtifacts_CachedUsageFallbackToActivation(t *testing.T) {
	tmpDir := testutil.TempDir(t, "usage-fallback-*")

	usageDir := filepath.Join(tmpDir, "usage")
	require.NoError(t, os.MkdirAll(usageDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(usageDir, "usage.jsonl"), []byte("{}\n"), 0o644))

	fakeBinDir := testutil.TempDir(t, "fake-gh-*")
	fakeGH := filepath.Join(fakeBinDir, "gh")
	argsLogPath := filepath.Join(fakeBinDir, "gh-args.log")
	fakeGHScript := "#!/bin/sh\n" +
		"printf '%s\\n' \"$*\" >> \"" + argsLogPath + "\"\n" +
		"if [ \"$1\" = \"api\" ]; then\n" +
		"  printf '%s\\n' \"abc123-activation\"\n" +
		"  exit 0\n" +
		"fi\n" +
		"if [ \"$1\" = \"run\" ] && [ \"$2\" = \"download\" ]; then\n" +
		"  name=\"\"\n" +
		"  dir=\"\"\n" +
		"  while [ $# -gt 0 ]; do\n" +
		"    if [ \"$1\" = \"--name\" ]; then\n" +
		"      name=\"$2\"\n" +
		"      shift 2\n" +
		"      continue\n" +
		"    fi\n" +
		"    if [ \"$1\" = \"--dir\" ]; then\n" +
		"      dir=\"$2\"\n" +
		"      shift 2\n" +
		"      continue\n" +
		"    fi\n" +
		"    shift\n" +
		"  done\n" +
		"  mkdir -p \"$dir\"\n" +
		"  printf '%s' '{\"engine_id\":\"claude\"}' > \"$dir/aw_info.json\"\n" +
		"  : > \"" + tmpDir + "/.fallback-download-$name\"\n" +
		"  exit 0\n" +
		"fi\n" +
		"exit 1\n"
	require.NoError(t, os.WriteFile(fakeGH, []byte(fakeGHScript), 0o755))

	originalPath := os.Getenv("PATH")
	t.Setenv("PATH", fakeBinDir+string(os.PathListSeparator)+originalPath)

	err := downloadRunArtifacts(context.Background(), downloadArtifactsOptions{runID: 12345, outputDir: tmpDir, verbose: false, owner: "github", repo: "gh-aw", artifactFilter: []string{"usage"}})
	require.NoError(t, err)

	assert.FileExists(t, filepath.Join(tmpDir, "aw_info.json"))
	assert.FileExists(t, filepath.Join(tmpDir, ".fallback-download-abc123-activation"))
	assert.NoDirExists(t, filepath.Join(tmpDir, "abc123-activation"))
	awInfo, err := os.ReadFile(filepath.Join(tmpDir, "aw_info.json"))
	require.NoError(t, err)
	assert.JSONEq(t, `{"engine_id":"claude"}`, string(awInfo))

	argsLog, err := os.ReadFile(argsLogPath)
	require.NoError(t, err)
	assert.Contains(t, string(argsLog), "api --paginate repos/github/gh-aw/actions/runs/12345/artifacts")
	assert.Contains(t, string(argsLog), "run download 12345 --name abc123-activation")
}

func TestDownloadRunArtifacts_InfoFallbackToActivation(t *testing.T) {
	tmpDir := testutil.TempDir(t, "info-fallback-*")

	fakeBinDir := testutil.TempDir(t, "fake-gh-*")
	fakeGH := filepath.Join(fakeBinDir, "gh")
	argsLogPath := filepath.Join(fakeBinDir, "gh-args.log")
	fakeGHScript := "#!/bin/sh\n" +
		"printf '%s\\n' \"$*\" >> \"" + argsLogPath + "\"\n" +
		"if [ \"$1\" = \"api\" ]; then\n" +
		"  printf '%s\\n' \"info\"\n" +
		"  printf '%s\\n' \"abc123-activation\"\n" +
		"  exit 0\n" +
		"fi\n" +
		"if [ \"$1\" = \"run\" ] && [ \"$2\" = \"download\" ]; then\n" +
		"  name=\"\"\n" +
		"  dir=\"\"\n" +
		"  while [ $# -gt 0 ]; do\n" +
		"    if [ \"$1\" = \"--name\" ]; then name=\"$2\"; shift 2; continue; fi\n" +
		"    if [ \"$1\" = \"--dir\" ]; then dir=\"$2\"; shift 2; continue; fi\n" +
		"    shift\n" +
		"  done\n" +
		"  if [ \"$name\" = \"info\" ]; then exit 1; fi\n" +
		"  mkdir -p \"$dir\"\n" +
		"  printf '%s' '{\"engine_id\":\"claude\"}' > \"$dir/aw_info.json\"\n" +
		"  exit 0\n" +
		"fi\n" +
		"exit 1\n"
	require.NoError(t, os.WriteFile(fakeGH, []byte(fakeGHScript), 0o755))
	t.Setenv("PATH", fakeBinDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	err := downloadRunArtifacts(context.Background(), downloadArtifactsOptions{runID: 12345, outputDir: tmpDir, owner: "github", repo: "gh-aw", artifactFilter: []string{"info"}})
	require.NoError(t, err)

	assert.FileExists(t, filepath.Join(tmpDir, "aw_info.json"))
	assert.NoDirExists(t, filepath.Join(tmpDir, "abc123-activation"))
	argsLog, err := os.ReadFile(argsLogPath)
	require.NoError(t, err)
	assert.Contains(t, string(argsLog), "run download 12345 --name info")
	assert.Contains(t, string(argsLog), "run download 12345 --name abc123-activation")
}

func TestDownloadRunArtifacts_UsesInfoArtifact(t *testing.T) {
	tmpDir := testutil.TempDir(t, "info-artifact-*")

	fakeBinDir := testutil.TempDir(t, "fake-gh-*")
	fakeGH := filepath.Join(fakeBinDir, "gh")
	argsLogPath := filepath.Join(fakeBinDir, "gh-args.log")
	fakeGHScript := "#!/bin/sh\n" +
		"printf '%s\\n' \"$*\" >> \"" + argsLogPath + "\"\n" +
		"if [ \"$1\" = \"api\" ]; then\n" +
		"  printf '%s\\n' \"info\"\n" +
		"  printf '%s\\n' \"abc123-activation\"\n" +
		"  exit 0\n" +
		"fi\n" +
		"if [ \"$1\" = \"run\" ] && [ \"$2\" = \"download\" ]; then\n" +
		"  dir=\"\"\n" +
		"  while [ $# -gt 0 ]; do\n" +
		"    if [ \"$1\" = \"--dir\" ]; then dir=\"$2\"; shift 2; continue; fi\n" +
		"    shift\n" +
		"  done\n" +
		"  mkdir -p \"$dir\"\n" +
		"  printf '%s' '{\"engine_id\":\"claude\"}' > \"$dir/aw_info.json\"\n" +
		"  exit 0\n" +
		"fi\n" +
		"exit 1\n"
	require.NoError(t, os.WriteFile(fakeGH, []byte(fakeGHScript), 0o755))
	t.Setenv("PATH", fakeBinDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	err := downloadRunArtifacts(context.Background(), downloadArtifactsOptions{runID: 12345, outputDir: tmpDir, owner: "github", repo: "gh-aw", artifactFilter: []string{"info"}})
	require.NoError(t, err)

	assert.FileExists(t, filepath.Join(tmpDir, "aw_info.json"))
	argsLog, err := os.ReadFile(argsLogPath)
	require.NoError(t, err)
	assert.Contains(t, string(argsLog), "run download 12345 --name info")
	assert.NotContains(t, string(argsLog), "--name abc123-activation")
}

func TestDownloadRunArtifacts_CachedUsageSkipsDockerBuildOnlyRun(t *testing.T) {
	outputDir := t.TempDir()
	usageDir := filepath.Join(outputDir, "usage")
	require.NoError(t, os.MkdirAll(usageDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(usageDir, "usage.jsonl"), []byte("{}\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(usageDir, "aw_info.json"), []byte("{}\n"), 0o644))

	fakeBinDir := t.TempDir()
	fakeGH := filepath.Join(fakeBinDir, "gh")
	argsLogPath := filepath.Join(fakeBinDir, "gh-args.log")
	fakeGHScript := "#!/bin/sh\n" +
		"printf '%s\\n' \"$*\" >> \"" + argsLogPath + "\"\n" +
		"printf '%s\\n' \"image.dockerbuild\"\n"
	require.NoError(t, os.WriteFile(fakeGH, []byte(fakeGHScript), 0o755))
	t.Setenv("PATH", fakeBinDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	err := downloadRunArtifacts(context.Background(), downloadArtifactsOptions{
		runID:          12345,
		outputDir:      outputDir,
		owner:          "github",
		repo:           "gh-aw",
		artifactFilter: []string{"usage"},
	})
	require.NoError(t, err)
	assert.NoFileExists(t, argsLogPath, "cached usage should avoid listing or downloading residual artifacts")
}

func TestPlanArtifactDownloadSkipsUnarchivedUnifiedSessions(t *testing.T) {
	fakeBinDir := t.TempDir()
	fakeGH := filepath.Join(fakeBinDir, "gh")
	require.NoError(t, os.WriteFile(fakeGH, []byte(`#!/bin/sh
[ "$1" = api ] || exit 1
printf '%s\n' uas.jsonl usage call-123-uas.jsonl call-123-usage deadbeef-uas.jsonl third-party-uas.jsonl agent
`), 0o755))
	t.Setenv("PATH", fakeBinDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	names, individual, done, err := planArtifactDownload(context.Background(), downloadArtifactsOptions{
		runID: 12345, outputDir: t.TempDir(), owner: "github", repo: "gh-aw",
	}, false)
	require.NoError(t, err)
	assert.Equal(t, []string{"usage", "call-123-usage", "third-party-uas.jsonl", "agent"}, names)
	assert.False(t, individual, "an unfiltered run with UAS should use one bulk download")
	assert.False(t, done)
}

func TestDownloadRunArtifacts_UsesAwInfoFromUsageArtifact(t *testing.T) {
	tmpDir := testutil.TempDir(t, "usage-aw-info-*")

	fakeBinDir := testutil.TempDir(t, "fake-gh-*")
	fakeGH := filepath.Join(fakeBinDir, "gh")
	argsLogPath := filepath.Join(fakeBinDir, "gh-args.log")
	fakeGHScript := "#!/bin/sh\n" +
		"printf '%s\\n' \"$*\" >> \"" + argsLogPath + "\"\n" +
		"if [ \"$1\" = \"api\" ]; then\n" +
		"  printf '%s\\n' \"usage\"\n" +
		"  exit 0\n" +
		"fi\n" +
		"if [ \"$1\" = \"run\" ] && [ \"$2\" = \"download\" ]; then\n" +
		"  name=\"\"\n" +
		"  dir=\"\"\n" +
		"  while [ $# -gt 0 ]; do\n" +
		"    if [ \"$1\" = \"--name\" ]; then name=\"$2\"; shift 2; continue; fi\n" +
		"    if [ \"$1\" = \"--dir\" ]; then dir=\"$2\"; shift 2; continue; fi\n" +
		"    shift\n" +
		"  done\n" +
		"  mkdir -p \"$dir\"\n" +
		"  if [ \"$name\" = \"usage\" ]; then\n" +
		"    printf '%s' '{\"engine_id\":\"claude\"}' > \"$dir/aw_info.json\"\n" +
		"    printf '%s' '{\"tokens\":1}' > \"$dir/usage.jsonl\"\n" +
		"    exit 0\n" +
		"  fi\n" +
		"fi\n" +
		"exit 1\n"
	require.NoError(t, os.WriteFile(fakeGH, []byte(fakeGHScript), 0o755))
	t.Setenv("PATH", fakeBinDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	err := downloadRunArtifacts(context.Background(), downloadArtifactsOptions{runID: 12345, outputDir: tmpDir, verbose: false, owner: "github", repo: "gh-aw", artifactFilter: []string{"usage"}})
	require.NoError(t, err)

	awInfo, err := os.ReadFile(filepath.Join(tmpDir, "aw_info.json"))
	require.NoError(t, err)
	assert.JSONEq(t, `{"engine_id":"claude"}`, string(awInfo))

	argsLog, err := os.ReadFile(argsLogPath)
	require.NoError(t, err)
	assert.Contains(t, string(argsLog), "run download 12345 --name usage")
	assert.NotContains(t, string(argsLog), "--name activation")
}

func TestDownloadRunArtifactsFallbackWhenListFails(t *testing.T) {
	tmpDir := testutil.TempDir(t, "test-download-fallback-*")

	fakeBinDir := testutil.TempDir(t, "fake-gh-*")
	fakeGH := filepath.Join(fakeBinDir, "gh")
	argsLogPath := filepath.Join(fakeBinDir, "gh-args.log")
	fakeGHScript := "#!/bin/sh\n" +
		"printf '%s\\n' \"$*\" >> \"" + argsLogPath + "\"\n" +
		"if [ \"$1\" = \"api\" ]; then\n" +
		"  echo \"list failed\" >&2\n" +
		"  exit 1\n" +
		"fi\n" +
		"if [ \"$1\" = \"run\" ] && [ \"$2\" = \"download\" ]; then\n" +
		"  name=\"\"\n" +
		"  dir=\"\"\n" +
		"  while [ $# -gt 0 ]; do\n" +
		"    if [ \"$1\" = \"--name\" ]; then\n" +
		"      name=\"$2\"\n" +
		"      shift 2\n" +
		"      continue\n" +
		"    fi\n" +
		"    if [ \"$1\" = \"--dir\" ]; then\n" +
		"      dir=\"$2\"\n" +
		"      shift 2\n" +
		"      continue\n" +
		"    fi\n" +
		"    shift\n" +
		"  done\n" +
		"  if [ \"$name\" = \"usage\" ]; then\n" +
		"    mkdir -p \"$dir\"\n" +
		"    printf '%s' '{\"tokens\":1}' > \"$dir/usage.jsonl\"\n" +
		"  fi\n" +
		"  exit 0\n" +
		"fi\n" +
		"exit 1\n"
	require.NoError(t, os.WriteFile(fakeGH, []byte(fakeGHScript), 0o755))

	originalPath := os.Getenv("PATH")
	t.Setenv("PATH", fakeBinDir+string(os.PathListSeparator)+originalPath)

	err := downloadRunArtifacts(context.Background(), downloadArtifactsOptions{
		runID:          12345,
		outputDir:      tmpDir,
		verbose:        false,
		owner:          "github",
		repo:           "gh-aw",
		artifactFilter: []string{"usage"},
	})
	require.NoError(t, err)

	argsLog, err := os.ReadFile(argsLogPath)
	require.NoError(t, err)
	assert.Contains(t, string(argsLog), "api --paginate repos/github/gh-aw/actions/runs/12345/artifacts")
	assert.Contains(t, string(argsLog), "run download 12345 --name usage")
}

func TestListWorkflowRunsWithPagination(t *testing.T) {
	// Test that listWorkflowRunsWithPagination properly adds beforeDate filter
	// Since we can't easily mock the GitHub CLI, we'll test with known auth issues

	// This should fail with authentication error (if not authenticated)
	// or succeed with empty results (if authenticated but no workflows match)
	runs, _, err := listWorkflowRunsWithPagination(ListWorkflowRunsOptions{
		WorkflowName:   "nonexistent-workflow",
		Limit:          5,
		BeforeDate:     "2024-01-01T00:00:00Z",
		ProcessedCount: 0,
		TargetCount:    5,
		Verbose:        false,
	})

	if err != nil {
		// If there's an error, it should be an authentication error or workflow not found
		if !strings.Contains(err.Error(), "authentication required") && !strings.Contains(err.Error(), "failed to list workflow runs") {
			t.Errorf("Expected authentication error or workflow error, got: %v", err)
		}
	} else {
		// If no error, should return empty results for nonexistent workflow
		if len(runs) > 0 {
			t.Errorf("Expected empty results for nonexistent workflow, got %d runs", len(runs))
		}
	}
}

func TestIterativeAlgorithmConstants(t *testing.T) {
	t.Parallel()
	// Test that our constants are reasonable
	if MaxIterations <= 0 {
		t.Errorf("MaxIterations should be positive, got %d", MaxIterations)
	}
	if MaxIterations > 20 {
		t.Errorf("MaxIterations seems too high (%d), could cause performance issues", MaxIterations)
	}

	if BatchSize <= 0 {
		t.Errorf("BatchSize should be positive, got %d", BatchSize)
	}
	if BatchSize > 100 {
		t.Errorf("BatchSize seems too high (%d), might hit GitHub API limits", BatchSize)
	}
}

func TestDownloadWorkflowLogsWithEngineFilter(t *testing.T) {
	t.Skip("Skipping slow network-dependent test")

	// Test that the engine filter parameter is properly validated and passed through
	tests := []struct {
		name        string
		engine      string
		expectError bool
		errorText   string
	}{
		{
			name:        "valid claude engine",
			engine:      "claude",
			expectError: false,
		},
		{
			name:        "valid codex engine",
			engine:      "codex",
			expectError: false,
		},
		{
			name:        "valid copilot engine",
			engine:      "copilot",
			expectError: false,
		},
		{
			name:        "empty engine (no filter)",
			engine:      "",
			expectError: false,
		},
		{
			name:        "invalid engine",
			engine:      "gpt",
			expectError: true,
			errorText:   "invalid engine value 'gpt'",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// This function should validate the engine parameter
			// If invalid, it would exit in the actual command but we can't test that easily
			// So we just test that valid engines don't cause immediate errors
			if !tt.expectError {
				// For valid engines, test that the function can be called without panic
				// It may still fail with auth errors, which is expected
				err := DownloadWorkflowLogs(context.Background(), LogsDownloadOptions{
					Count:       1,
					OutputDir:   "./test-logs",
					Engine:      tt.engine,
					SummaryFile: "summary.json",
				})

				// Clean up any created directories
				os.RemoveAll("./test-logs")

				// If there's an error, it should be auth or workflow-related, not parameter validation
				if err != nil {
					errMsg := strings.ToLower(err.Error())
					if strings.Contains(errMsg, "invalid engine") {
						t.Errorf("Got engine validation error for valid engine '%s': %v", tt.engine, err)
					}
				}
			}
		})
	}
}

func TestUnzipFile(t *testing.T) {
	t.Parallel()
	// Create a temporary directory for the test
	tmpDir := testutil.TempDir(t, "test-*")

	// Create a test zip file
	zipPath := filepath.Join(tmpDir, "test.zip")
	zipFile, err := os.Create(zipPath)
	if err != nil {
		t.Fatalf("Failed to create test zip file: %v", err)
	}

	zipWriter := zip.NewWriter(zipFile)

	// Add a test file to the zip
	testContent := "This is test content for workflow logs"
	writer, err := zipWriter.Create("test-log.txt")
	if err != nil {
		zipFile.Close()
		t.Fatalf("Failed to create file in zip: %v", err)
	}
	_, err = writer.Write([]byte(testContent))
	if err != nil {
		zipFile.Close()
		t.Fatalf("Failed to write content to zip: %v", err)
	}

	// Add a subdirectory with a file
	writer, err = zipWriter.Create("logs/job-1.txt")
	if err != nil {
		zipFile.Close()
		t.Fatalf("Failed to create subdirectory file in zip: %v", err)
	}
	_, err = writer.Write([]byte("Job 1 logs"))
	if err != nil {
		zipFile.Close()
		t.Fatalf("Failed to write subdirectory content to zip: %v", err)
	}

	// Close the zip writer
	err = zipWriter.Close()
	if err != nil {
		zipFile.Close()
		t.Fatalf("Failed to close zip writer: %v", err)
	}
	zipFile.Close()

	// Create a destination directory
	destDir := filepath.Join(tmpDir, "extracted")
	err = os.MkdirAll(destDir, 0755)
	if err != nil {
		t.Fatalf("Failed to create destination directory: %v", err)
	}

	// Test the unzipFile function
	err = unzipFile(zipPath, destDir, false)
	if err != nil {
		t.Fatalf("unzipFile failed: %v", err)
	}

	// Verify the extracted files
	extractedFile := filepath.Join(destDir, "test-log.txt")
	content, err := os.ReadFile(extractedFile)
	if err != nil {
		t.Fatalf("Failed to read extracted file: %v", err)
	}

	if string(content) != testContent {
		t.Errorf("Extracted content mismatch: got %q, want %q", string(content), testContent)
	}

	// Verify subdirectory file
	subdirFile := filepath.Join(destDir, "logs", "job-1.txt")
	content, err = os.ReadFile(subdirFile)
	if err != nil {
		t.Fatalf("Failed to read extracted subdirectory file: %v", err)
	}

	if string(content) != "Job 1 logs" {
		t.Errorf("Extracted subdirectory content mismatch: got %q, want %q", string(content), "Job 1 logs")
	}

	// Verify that extracted subdirectories have world-readable permissions (0755, not 0750)
	// so that non-root users (e.g., runner uid=1001) can browse the logs
	subdirPath := filepath.Join(destDir, "logs")
	info, err := os.Stat(subdirPath)
	if err != nil {
		t.Fatalf("Failed to stat extracted subdirectory: %v", err)
	}
	perm := info.Mode().Perm()
	if perm&0o005 == 0 {
		t.Errorf("Extracted subdirectory has restrictive permissions %04o (world-read/execute bits not set); expected 0755", perm)
	}
}

func TestUnzipFileZipSlipPrevention(t *testing.T) {
	t.Parallel()
	// Create a temporary directory for the test
	tmpDir := testutil.TempDir(t, "test-*")

	// Create a test zip file with a malicious path
	zipPath := filepath.Join(tmpDir, "malicious.zip")
	zipFile, err := os.Create(zipPath)
	if err != nil {
		t.Fatalf("Failed to create test zip file: %v", err)
	}

	zipWriter := zip.NewWriter(zipFile)

	// Try to create a file that escapes the destination directory
	writer, err := zipWriter.Create("../../../etc/passwd")
	if err != nil {
		zipFile.Close()
		t.Fatalf("Failed to create malicious file in zip: %v", err)
	}
	_, err = writer.Write([]byte("malicious content"))
	if err != nil {
		zipFile.Close()
		t.Fatalf("Failed to write malicious content to zip: %v", err)
	}

	err = zipWriter.Close()
	if err != nil {
		zipFile.Close()
		t.Fatalf("Failed to close zip writer: %v", err)
	}
	zipFile.Close()

	// Create a destination directory
	destDir := filepath.Join(tmpDir, "safe-extraction")
	err = os.MkdirAll(destDir, 0755)
	if err != nil {
		t.Fatalf("Failed to create destination directory: %v", err)
	}

	// Test that unzipFile rejects the malicious path
	err = unzipFile(zipPath, destDir, false)
	if err == nil {
		t.Error("Expected unzipFile to reject malicious path, but it succeeded")
	}

	if !strings.Contains(err.Error(), "invalid file path") {
		t.Errorf("Expected error about invalid file path, got: %v", err)
	}
}

func TestDownloadWorkflowRunLogsStructure(t *testing.T) {
	t.Parallel()
	// This test verifies that workflow logs are extracted into a workflow-logs subdirectory
	// Note: This test cannot fully test downloadWorkflowRunLogs without GitHub CLI authentication
	// So we test the directory creation and unzipFile behavior that mimics the workflow

	tmpDir := testutil.TempDir(t, "test-*")

	// Create a mock workflow logs zip file similar to what GitHub API returns
	zipPath := filepath.Join(tmpDir, "workflow-logs.zip")
	zipFile, err := os.Create(zipPath)
	if err != nil {
		t.Fatalf("Failed to create test zip file: %v", err)
	}

	zipWriter := zip.NewWriter(zipFile)

	// Add files that simulate GitHub Actions workflow logs structure
	logFiles := map[string]string{
		"1_job1.txt":        "Job 1 execution logs",
		"2_job2.txt":        "Job 2 execution logs",
		"3_build/build.txt": "Build step logs",
		"4_test/test-1.txt": "Test step 1 logs",
		"4_test/test-2.txt": "Test step 2 logs",
	}

	for filename, content := range logFiles {
		writer, err := zipWriter.Create(filename)
		if err != nil {
			zipFile.Close()
			t.Fatalf("Failed to create file %s in zip: %v", filename, err)
		}
		_, err = writer.Write([]byte(content))
		if err != nil {
			zipFile.Close()
			t.Fatalf("Failed to write content to %s: %v", filename, err)
		}
	}

	err = zipWriter.Close()
	if err != nil {
		zipFile.Close()
		t.Fatalf("Failed to close zip writer: %v", err)
	}
	zipFile.Close()

	// Create a run directory (simulating logs/run-12345)
	runDir := filepath.Join(tmpDir, "run-12345")
	err = os.MkdirAll(runDir, 0755)
	if err != nil {
		t.Fatalf("Failed to create run directory: %v", err)
	}

	// Create some other artifacts in the run directory (to verify they don't get mixed with logs)
	err = os.WriteFile(filepath.Join(runDir, "aw_info.json"), []byte(`{"engine_id": "claude"}`), 0644)
	if err != nil {
		t.Fatalf("Failed to create aw_info.json: %v", err)
	}

	// Create the workflow-logs subdirectory and extract logs there
	workflowLogsDir := filepath.Join(runDir, "workflow-logs")
	err = os.MkdirAll(workflowLogsDir, 0755)
	if err != nil {
		t.Fatalf("Failed to create workflow-logs directory: %v", err)
	}

	// Extract logs into the workflow-logs subdirectory (mimics downloadWorkflowRunLogs behavior)
	err = unzipFile(zipPath, workflowLogsDir, false)
	if err != nil {
		t.Fatalf("Failed to extract logs: %v", err)
	}

	// Verify that workflow-logs directory exists
	if !fileutil.DirExists(workflowLogsDir) {
		t.Error("workflow-logs directory should exist")
	}

	// Verify that log files are in the workflow-logs subdirectory, not in run root
	for filename := range logFiles {
		expectedPath := filepath.Join(workflowLogsDir, filename)
		if !fileutil.FileExists(expectedPath) {
			t.Errorf("Expected log file %s to be in workflow-logs subdirectory", filename)
		}

		// Verify the file is NOT in the run directory root
		wrongPath := filepath.Join(runDir, filename)
		if fileutil.FileExists(wrongPath) {
			t.Errorf("Log file %s should not be in run directory root", filename)
		}
	}

	// Verify that other artifacts remain in the run directory root
	awInfoPath := filepath.Join(runDir, "aw_info.json")
	if !fileutil.FileExists(awInfoPath) {
		t.Error("aw_info.json should remain in run directory root")
	}

	// Verify the content of one of the extracted log files
	testLogPath := filepath.Join(workflowLogsDir, "1_job1.txt")
	content, err := os.ReadFile(testLogPath)
	if err != nil {
		t.Fatalf("Failed to read extracted log file: %v", err)
	}

	expectedContent := "Job 1 execution logs"
	if string(content) != expectedContent {
		t.Errorf("Log file content mismatch: got %q, want %q", string(content), expectedContent)
	}

	// Verify nested directory structure is preserved
	nestedLogPath := filepath.Join(workflowLogsDir, "3_build", "build.txt")
	if !fileutil.FileExists(nestedLogPath) {
		t.Error("Nested log directory structure should be preserved")
	}
}

// TestFlattenActivationArtifact verifies that the activation artifact directory is correctly flattened
// so the audit command can find aw_info.json and prompt.txt in their expected locations.
// The activation artifact contains aw_info.json and aw-prompts/prompt.txt, and after flattening:
// - aw_info.json lands at the root output directory (required by audit for engine detection)
// - aw-prompts/prompt.txt lands at aw-prompts/prompt.txt under root (used by agent and audit)
func TestFlattenActivationArtifact(t *testing.T) {
	t.Parallel()
	tmpDir := testutil.TempDir(t, "test-flatten-activation-*")

	// Simulate the directory structure created by `gh run download` for the activation artifact
	activationDir := filepath.Join(tmpDir, "activation")
	awPromptsDir := filepath.Join(activationDir, "aw-prompts")
	if err := os.MkdirAll(awPromptsDir, 0755); err != nil {
		t.Fatalf("Failed to create aw-prompts dir: %v", err)
	}

	awInfoContent := `{"engine_id": "claude", "model": "claude-opus-4-5"}`
	if err := os.WriteFile(filepath.Join(activationDir, "aw_info.json"), []byte(awInfoContent), 0644); err != nil {
		t.Fatalf("Failed to create aw_info.json: %v", err)
	}
	promptContent := "You are a helpful assistant.\n\nPlease help with this task."
	if err := os.WriteFile(filepath.Join(awPromptsDir, "prompt.txt"), []byte(promptContent), 0644); err != nil {
		t.Fatalf("Failed to create prompt.txt: %v", err)
	}

	if err := flattenActivationArtifact(tmpDir, false); err != nil {
		t.Fatalf("flattenActivationArtifact failed: %v", err)
	}

	// aw_info.json should be at the root for the audit command
	awInfoPath := filepath.Join(tmpDir, "aw_info.json")
	if !fileutil.FileExists(awInfoPath) {
		t.Error("aw_info.json should be at the root output directory for audit engine detection")
	} else {
		content, err := os.ReadFile(awInfoPath)
		if err != nil {
			t.Fatalf("Failed to read aw_info.json: %v", err)
		}
		if string(content) != awInfoContent {
			t.Errorf("aw_info.json content mismatch: got %q, want %q", string(content), awInfoContent)
		}
	}

	// prompt.txt should be at aw-prompts/prompt.txt for the agent and audit command
	promptPath := filepath.Join(tmpDir, "aw-prompts", "prompt.txt")
	if !fileutil.FileExists(promptPath) {
		t.Error("prompt.txt should be at aw-prompts/prompt.txt in the root output directory")
	} else {
		content, err := os.ReadFile(promptPath)
		if err != nil {
			t.Fatalf("Failed to read prompt.txt: %v", err)
		}
		if string(content) != promptContent {
			t.Errorf("prompt.txt content mismatch: got %q, want %q", string(content), promptContent)
		}
	}

	// The activation/ directory should have been removed
	if fileutil.DirExists(filepath.Join(tmpDir, "activation")) {
		t.Error("activation/ directory should have been removed after flattening")
	}
}

// TestFlattenSafeOutputsItemsArtifact verifies that the safe-outputs-items artifact
// directory is correctly flattened so extractCreatedItemsFromManifest and
// loadResolvedTemporaryIDTargets can find their files at the run directory root.
// The artifact contains safe-output-items.jsonl and temporary-id-map.json.
func TestFlattenSafeOutputsItemsArtifact(t *testing.T) {
	t.Parallel()
	tmpDir := testutil.TempDir(t, "test-flatten-safe-outputs-items-*")

	// Simulate the directory structure created by `gh run download` for the safe-outputs-items artifact.
	safeOutputsDir := filepath.Join(tmpDir, "safe-outputs-items")
	if err := os.MkdirAll(safeOutputsDir, 0o755); err != nil {
		t.Fatalf("Failed to create safe-outputs-items dir: %v", err)
	}

	manifestContent := `{"id":"item1","safe":true}` + "\n"
	if err := os.WriteFile(filepath.Join(safeOutputsDir, "safe-output-items.jsonl"), []byte(manifestContent), 0o644); err != nil {
		t.Fatalf("Failed to create safe-output-items.jsonl: %v", err)
	}
	mapContent := `{"map":{"tmp-1":"real-1"}}`
	if err := os.WriteFile(filepath.Join(safeOutputsDir, "temporary-id-map.json"), []byte(mapContent), 0o644); err != nil {
		t.Fatalf("Failed to create temporary-id-map.json: %v", err)
	}

	if err := flattenSafeOutputsItemsArtifact(tmpDir, false); err != nil {
		t.Fatalf("flattenSafeOutputsItemsArtifact failed: %v", err)
	}

	// safe-output-items.jsonl must be at the root for extractCreatedItemsFromManifest.
	manifestPath := filepath.Join(tmpDir, "safe-output-items.jsonl")
	if !fileutil.FileExists(manifestPath) {
		t.Error("safe-output-items.jsonl should be at the root output directory after flattening")
	} else {
		content, err := os.ReadFile(manifestPath)
		if err != nil {
			t.Fatalf("Failed to read safe-output-items.jsonl: %v", err)
		}
		if string(content) != manifestContent {
			t.Errorf("safe-output-items.jsonl content mismatch: got %q, want %q", string(content), manifestContent)
		}
	}

	// temporary-id-map.json must also be at the root for loadResolvedTemporaryIDTargets.
	mapPath := filepath.Join(tmpDir, "temporary-id-map.json")
	if !fileutil.FileExists(mapPath) {
		t.Error("temporary-id-map.json should be at the root output directory after flattening")
	} else {
		content, err := os.ReadFile(mapPath)
		if err != nil {
			t.Fatalf("Failed to read temporary-id-map.json: %v", err)
		}
		if string(content) != mapContent {
			t.Errorf("temporary-id-map.json content mismatch: got %q, want %q", string(content), mapContent)
		}
	}

	// The safe-outputs-items/ subdirectory should have been removed.
	if fileutil.DirExists(filepath.Join(tmpDir, "safe-outputs-items")) {
		t.Error("safe-outputs-items/ directory should have been removed after flattening")
	}
}

// TestFlattenSafeOutputsItemsArtifactMissing verifies that flattenSafeOutputsItemsArtifact
// is a no-op (returns nil) when no safe-outputs-items artifact directory is present.
func TestFlattenSafeOutputsItemsArtifactMissing(t *testing.T) {
	t.Parallel()
	tmpDir := testutil.TempDir(t, "test-flatten-safe-outputs-items-missing-*")

	if err := flattenSafeOutputsItemsArtifact(tmpDir, false); err != nil {
		t.Errorf("flattenSafeOutputsItemsArtifact should return nil when artifact is absent, got: %v", err)
	}
}

// not the number of runs fetched when date filters are specified
func TestCountParameterBehavior(t *testing.T) {
	t.Parallel()
	// This test documents the expected behavior:
	// 1. When date filters (startDate/endDate) are specified, fetch ALL runs in that range
	// 2. Apply post-download filters (engine, staged, etc.)
	// 3. Limit final output to 'count' matching runs
	//
	// Without date filters:
	// 1. Fetch runs iteratively until we have 'count' runs with artifacts
	// 2. Apply filters during iteration (old behavior for backward compatibility)

	// Note: This is a documentation test - the actual logic is tested via integration tests
	// that require GitHub CLI authentication and a real repository

	tests := []struct {
		name             string
		startDate        string
		endDate          string
		count            int
		expectedFetchAll bool
	}{
		{
			name:             "with startDate should fetch all in range",
			startDate:        "2024-01-01",
			endDate:          "",
			count:            10,
			expectedFetchAll: true,
		},
		{
			name:             "with endDate should fetch all in range",
			startDate:        "",
			endDate:          "2024-12-31",
			count:            10,
			expectedFetchAll: true,
		},
		{
			name:             "with both dates should fetch all in range",
			startDate:        "2024-01-01",
			endDate:          "2024-12-31",
			count:            10,
			expectedFetchAll: true,
		},
		{
			name:             "without dates should use count as fetch limit",
			startDate:        "",
			endDate:          "",
			count:            10,
			expectedFetchAll: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// This documents the logic: when startDate or endDate is set, we fetch all
			fetchAllInRange := tt.startDate != "" || tt.endDate != ""

			if fetchAllInRange != tt.expectedFetchAll {
				t.Errorf("Expected fetchAllInRange=%v for startDate=%q endDate=%q, got %v",
					tt.expectedFetchAll, tt.startDate, tt.endDate, fetchAllInRange)
			}
		})
	}
}
