//go:build !integration

package gitutil_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/github/gh-aw/pkg/gitutil"
)

// TestSpec_PublicAPI_ValidateGitRef validates the unsafe ref forms explicitly
// rejected by the README.md contract.
func TestSpec_PublicAPI_ValidateGitRef(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		ref     string
		wantErr bool
	}{
		{name: "ordinary branch name is accepted", ref: "feature/spec-tests"},
		{name: "empty ref is rejected", ref: "", wantErr: true},
		{name: "leading dash is rejected", ref: "--upload-pack=evil", wantErr: true},
		{name: "NUL byte is rejected", ref: "main\x00evil", wantErr: true},
		{name: "leading NUL byte is rejected", ref: "\x00main", wantErr: true},
		{name: "trailing NUL byte is rejected", ref: "main\x00", wantErr: true},
		{name: "object traversal expression is rejected", ref: "main..other", wantErr: true},
		{name: "leading double dot is rejected", ref: "..main", wantErr: true},
		{name: "trailing double dot is rejected", ref: "main..", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := gitutil.ValidateGitRef(tt.ref)
			if tt.wantErr {
				assert.Error(t, err, "ValidateGitRef(%q) should reject the documented unsafe form", tt.ref)
				return
			}
			assert.NoError(t, err, "ValidateGitRef(%q) should accept an ordinary ref", tt.ref)
		})
	}
}

// TestSpec_PublicAPI_ValidateGitPath validates the unsafe path forms explicitly
// rejected by the README.md contract.
func TestSpec_PublicAPI_ValidateGitPath(t *testing.T) {
	t.Parallel()
	absolutePath := "/repo/file.txt"
	if runtime.GOOS == "windows" {
		absolutePath = `C:\repo\file.txt`
	}
	tests := []struct {
		name    string
		path    string
		wantErr bool
	}{
		{name: "repository relative path is accepted", path: "docs/spec.md"},
		{name: "empty path is rejected", path: "", wantErr: true},
		{name: "leading dash is rejected", path: "--help", wantErr: true},
		{name: "absolute path is rejected", path: absolutePath, wantErr: true},
		{name: "parent directory is rejected", path: "..", wantErr: true},
		{name: "leading traversal is rejected after cleaning", path: "safe/../../outside", wantErr: true},
		{name: "cleaned parent directory is rejected", path: "safe/../..", wantErr: true},
		{name: "leading parent segment is rejected", path: "../outside", wantErr: true},
		{name: "leading dot segment does not conceal traversal", path: "./../outside", wantErr: true},
		{name: "repeated separators do not conceal traversal", path: "safe//../../outside", wantErr: true},
		{name: "trailing separator does not conceal parent directory", path: "../", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := gitutil.ValidateGitPath(tt.path)
			if tt.wantErr {
				assert.Error(t, err, "ValidateGitPath(%q) should reject the documented unsafe form", tt.path)
				return
			}
			assert.NoError(t, err, "ValidateGitPath(%q) should accept a repository-relative path", tt.path)
		})
	}
}

// TestSpec_PublicAPI_WorkingDirectories validates the successful behavior of
// the os.Getwd wrapper and the documented UserHomeDir public signature.
func TestSpec_PublicAPI_WorkingDirectories(t *testing.T) {
	t.Parallel()

	wantWorkingDirectory, err := os.Getwd()
	require.NoError(t, err, "os.Getwd should establish the documented comparison value")
	workingDirectory, err := gitutil.Getwd()
	require.NoError(t, err, "Getwd should return the current working directory")
	assert.Equal(t, wantWorkingDirectory, workingDirectory, "Getwd should behave like os.Getwd")

	userHomeDir := gitutil.UserHomeDir
	assert.NotNil(t, userHomeDir, "UserHomeDir should expose the documented public signature")
	// SPEC_AMBIGUITY: The README requires actionable recovery guidance but does
	// not define its text or a measurable acceptance rule for error messages.
}

// TestSpec_ThreadSafety_Validators validates the README guarantee that exported
// pure validation helpers are safe for concurrent use.
func TestSpec_ThreadSafety_Validators(t *testing.T) {
	t.Parallel()
	const workers = 16
	var waitGroup sync.WaitGroup
	for range workers {
		waitGroup.Go(func() {
			assert.True(t, gitutil.IsHexString("aB01"), "concurrent IsHexString call should retain documented behavior")
			assert.True(t, gitutil.IsValidFullSHA("da39a3ee5e6b4b0d3255bfef95601890afd80709"), "concurrent SHA validation should retain documented behavior")
			assert.True(t, gitutil.IsValidFullSHACaseInsensitive("DA39A3EE5E6B4B0D3255BFEF95601890AFD80709"),
				"concurrent case-insensitive SHA validation should accept the documented uppercase form")
			assert.NoError(t, gitutil.ValidateGitRef("feature/spec"), "concurrent ref validation should remain safe")
			assert.NoError(t, gitutil.ValidateGitPath("docs/spec.md"), "concurrent path validation should remain safe")
		})
	}
	waitGroup.Wait()
}

// TestSpec_PublicAPI_IsHexString validates the documented behavior of
// IsHexString as described in the package README.md.
//
// Specification: Returns true if s consists entirely of hexadecimal characters
// (0–9, a–f, A–F). Returns false for the empty string.
func TestSpec_PublicAPI_IsHexString(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		input    string
		expected bool
	}{
		{
			name:     "lowercase hex digits returns true",
			input:    "abcdef0123456789",
			expected: true,
		},
		{
			name:     "uppercase hex digits returns true",
			input:    "ABCDEF0123456789",
			expected: true,
		},
		{
			name:     "mixed case hex digits returns true",
			input:    "AbCdEf01",
			expected: true,
		},
		{
			name:     "numeric only returns true",
			input:    "123456",
			expected: true,
		},
		{
			name:     "non-hex character returns false",
			input:    "abcg",
			expected: false,
		},
		{
			name:     "empty string returns false (documented edge case)",
			input:    "",
			expected: false,
		},
		{
			name:     "string with space returns false",
			input:    "abc def",
			expected: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			result := gitutil.IsHexString(tt.input)
			assert.Equal(t, tt.expected, result,
				"IsHexString(%q) should match documented behavior", tt.input)
		})
	}
}

// TestSpec_PublicAPI_ExtractBaseRepo validates the documented behavior of
// ExtractBaseRepo as described in the package README.md.
//
// Specification: Extracts the owner/repo portion from an action path that may
// include a sub-folder.
//
// The README example maps "github/codeql-action/upload-sarif" to
// "github/codeql-action".
func TestSpec_PublicAPI_ExtractBaseRepo(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{
			name:     "two-segment path returns as-is",
			input:    "actions/checkout",
			expected: "actions/checkout",
		},
		{
			name:     "three-segment path strips sub-folder (documented example)",
			input:    "github/codeql-action/upload-sarif",
			expected: "github/codeql-action",
		},
		{
			name:     "four-segment path returns owner/repo only",
			input:    "owner/repo/sub/path",
			expected: "owner/repo",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			result := gitutil.ExtractBaseRepo(tt.input)
			assert.Equal(t, tt.expected, result,
				"ExtractBaseRepo(%q) should extract owner/repo portion", tt.input)
		})
	}
}

// TestSpec_PublicAPI_IsValidFullSHA validates the documented behavior of
// IsValidFullSHA as described in the package README.md.
//
// Specification: Returns true if s is a valid 40-character lowercase hexadecimal
// SHA (the standard Git commit SHA format). Use this for strict SHA validation
// when the full 40-character form is required.
func TestSpec_PublicAPI_IsValidFullSHA(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		input    string
		expected bool
	}{
		{
			name:     "40-character lowercase hex returns true",
			input:    "da39a3ee5e6b4b0d3255bfef95601890afd80709",
			expected: true,
		},
		{
			name:     "40-character with uppercase hex returns false (must be lowercase)",
			input:    "DA39A3EE5E6B4B0D3255BFEF95601890AFD80709",
			expected: false,
		},
		{
			name:     "40-character mixed-case hex returns false",
			input:    "da39A3EE5e6b4b0d3255bfef95601890afd80709",
			expected: false,
		},
		{
			name:     "39 characters returns false (too short)",
			input:    "da39a3ee5e6b4b0d3255bfef95601890afd8070",
			expected: false,
		},
		{
			name:     "41 characters returns false (too long)",
			input:    "da39a3ee5e6b4b0d3255bfef95601890afd807091",
			expected: false,
		},
		{
			name:     "empty string returns false",
			input:    "",
			expected: false,
		},
		{
			name:     "non-hex character in 40-char string returns false",
			input:    "za39a3ee5e6b4b0d3255bfef95601890afd80709",
			expected: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			result := gitutil.IsValidFullSHA(tt.input)
			assert.Equal(t, tt.expected, result,
				"IsValidFullSHA(%q) should match documented behavior", tt.input)
		})
	}
}

// TestSpec_PublicAPI_IsValidFullSHACaseInsensitive validates the documented
// behavior of IsValidFullSHACaseInsensitive as described in the package README.md.
func TestSpec_PublicAPI_IsValidFullSHACaseInsensitive(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		input    string
		expected bool
	}{
		{name: "40-character lowercase hex returns true", input: "da39a3ee5e6b4b0d3255bfef95601890afd80709", expected: true},
		{name: "40-character uppercase hex returns true", input: "DA39A3EE5E6B4B0D3255BFEF95601890AFD80709", expected: true},
		{name: "40-character mixed-case hex returns true", input: "da39A3EE5e6b4b0d3255bfef95601890afd80709", expected: true},
		{name: "39 characters returns false", input: "da39a3ee5e6b4b0d3255bfef95601890afd8070", expected: false},
		{name: "41 characters returns false", input: "da39a3ee5e6b4b0d3255bfef95601890afd807091", expected: false},
		{name: "empty string returns false", input: "", expected: false},
		{name: "non-hex character returns false", input: "za39a3ee5e6b4b0d3255bfef95601890afd80709", expected: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.expected, gitutil.IsValidFullSHACaseInsensitive(tt.input),
				"IsValidFullSHACaseInsensitive(%q) should match documented behavior", tt.input)
		})
	}
}

// TestSpec_PublicAPI_FindGitRoot validates the documented behavior of
// FindGitRoot as described in the package README.md.
//
// Specification: Returns the absolute path of the root directory of the current
// Git repository using pure Go filesystem traversal (no `git` subprocess);
// starts from the current working directory.
func TestSpec_PublicAPI_FindGitRoot(t *testing.T) {
	t.Parallel()
	t.Run("returns non-empty absolute path when in git repository", func(t *testing.T) {
		t.Parallel()
		root, err := gitutil.FindGitRoot()
		require.NoError(t, err, "FindGitRoot should not error when inside a git repository")
		assert.NotEmpty(t, root, "FindGitRoot should return a non-empty path")
		assert.True(t, filepath.IsAbs(root),
			"FindGitRoot should return an absolute path, got %q", root)
	})
}

// TestSpec_PublicAPI_FindGitRootFrom validates the documented behavior of
// FindGitRootFrom as described in the package README.md.
//
// Specification: Like FindGitRoot but starts from startDir; traverses upward
// looking for a .git directory or worktree marker file (a `.git` file starting
// with `gitdir:`).
func TestSpec_PublicAPI_FindGitRootFrom(t *testing.T) {
	t.Parallel()
	t.Run("returns absolute repository root when startDir is inside a repo", func(t *testing.T) {
		t.Parallel()
		// The current working directory of this test is inside the gh-aw
		// repository, so any subdirectory inside it should resolve to the
		// repository root.
		repoRoot, err := gitutil.FindGitRoot()
		require.NoError(t, err, "FindGitRoot should succeed inside the gh-aw repository")

		root, err := gitutil.FindGitRootFrom(repoRoot)
		require.NoError(t, err, "FindGitRootFrom should succeed when startDir is inside a repository")
		assert.NotEmpty(t, root, "FindGitRootFrom should return a non-empty path")
		assert.True(t, filepath.IsAbs(root),
			"FindGitRootFrom should return an absolute path, got %q", root)
	})

	t.Run("traverses upward from a subdirectory to locate the repository root", func(t *testing.T) {
		t.Parallel()
		repoRoot, err := gitutil.FindGitRoot()
		require.NoError(t, err, "FindGitRoot should succeed inside the gh-aw repository")

		// Start from a subdirectory of the repo; FindGitRootFrom should walk
		// upward and land on the same root.
		fromSub, err := gitutil.FindGitRootFrom(filepath.Join(repoRoot, "pkg", "gitutil"))
		require.NoError(t, err, "FindGitRootFrom should succeed from a subdirectory")
		assert.Equal(t, repoRoot, fromSub,
			"FindGitRootFrom from a subdirectory should return the same root as FindGitRoot")
	})

	t.Run("returns error when startDir is not inside a git repository", func(t *testing.T) {
		t.Parallel()
		// A directory created outside any git repository should produce an error.
		isolated := t.TempDir()
		_, err := gitutil.FindGitRootFrom(isolated)
		assert.Error(t, err,
			"FindGitRootFrom should return an error when startDir is not inside a git repository")
	})
}

// TestSpec_Variables_ErrNotGitRepository validates the documented sentinel-error
// contract for ErrNotGitRepository.
//
// Specification (Variables + Behavioral contracts):
//   - ErrNotGitRepository is the sentinel error returned by FindGitRoot and
//     FindGitRootFrom when no .git entry is found while traversing up to the
//     filesystem root.
//   - FindGitRoot and FindGitRootFrom MUST return ErrNotGitRepository (not a
//     wrapped error) when the filesystem root is reached without finding a .git
//     entry.
//
// The README usage example relies on errors.Is(err, gitutil.ErrNotGitRepository),
// so the returned error must satisfy that comparison.
func TestSpec_Variables_ErrNotGitRepository(t *testing.T) {
	t.Parallel()
	require.Error(t, gitutil.ErrNotGitRepository,
		"ErrNotGitRepository should be a non-nil sentinel error value")

	// A directory created outside any git repository should surface the
	// documented sentinel error.
	isolated := t.TempDir()
	_, err := gitutil.FindGitRootFrom(isolated)
	require.Error(t, err,
		"FindGitRootFrom should error when startDir is not inside a git repository")
	assert.Same(t, gitutil.ErrNotGitRepository, err,
		"FindGitRootFrom should return the documented sentinel without wrapping")
}

// TestSpec_PublicAPI_FindGitRoot_NoRepository derives from the README's
// unwrapped sentinel contract for discovery from the current working directory.
func TestSpec_PublicAPI_FindGitRoot_NoRepository(t *testing.T) {
	isolated := t.TempDir()
	_, err := gitutil.FindGitRootFrom(isolated)
	require.Same(t, gitutil.ErrNotGitRepository, err,
		"the fixture must be outside a repository to exercise the missing-repository contract")
	t.Chdir(isolated)

	_, err = gitutil.FindGitRoot()
	assert.Same(t, gitutil.ErrNotGitRepository, err,
		"FindGitRoot should return the documented sentinel without wrapping")
}

// TestSpec_PublicAPI_FindGitRootFrom_Markers validates the README contract for
// repository directories and valid worktree marker files.
func TestSpec_PublicAPI_FindGitRootFrom_Markers(t *testing.T) {
	tests := []struct {
		name      string
		marker    string
		directory bool
		valid     bool
	}{
		{name: "git directory", directory: true, valid: true},
		{name: "worktree marker", marker: "gitdir: /example/worktree\n", valid: true},
		{name: "leading space", marker: " gitdir: /example/worktree\n"},
		{name: "leading newline", marker: "\ngitdir: /example/worktree\n"},
		{name: "unrelated git file", marker: "not a worktree marker\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			child := filepath.Join(root, "subdirectory")
			require.NoError(t, os.Mkdir(child, 0o755), "test subdirectory should be created")
			parentRoot, parentErr := gitutil.FindGitRootFrom(filepath.Dir(root))
			marker := filepath.Join(root, ".git")
			if tt.directory {
				require.NoError(t, os.Mkdir(marker, 0o755), "git directory should be created")
			} else {
				require.NoError(t, os.WriteFile(marker, []byte(tt.marker), 0o600), "git marker file should be created")
			}
			got, err := gitutil.FindGitRootFrom(child)
			if tt.valid {
				require.NoError(t, err, "documented marker should identify a repository")
				assert.Equal(t, root, got, "root should be the directory containing the marker")
			} else if parentErr != nil {
				assert.Same(t, gitutil.ErrNotGitRepository, err, "unrelated marker should yield the exact documented sentinel")
				assert.Empty(t, got, "unrelated marker should not produce a repository root")
			} else {
				require.NoError(t, err, "parent repository should remain discoverable")
				assert.Equal(t, parentRoot, got, "unrelated marker should not be treated as a worktree")
			}
		})
	}
}

// TestSpec_PublicAPI_ReadFileFromHEAD validates the documented behavior of
// ReadFileFromHEAD as described in the package README.md.
//
// Specification: Reads a file's content from the HEAD commit without touching
// the working tree; rejects paths that escape the repository.
func TestSpec_PublicAPI_ReadFileFromHEAD(t *testing.T) {
	t.Parallel()
	root, err := gitutil.FindGitRoot()
	if err != nil {
		t.Skip("not inside a git repository, skipping ReadFileFromHEAD tests")
	}

	t.Run("reads known file from HEAD without error", func(t *testing.T) {
		t.Parallel()
		content, err := gitutil.ReadFileFromHEAD(filepath.Join(root, "go.mod"), root)
		require.NoError(t, err, "ReadFileFromHEAD should read go.mod without error")
		assert.NotEmpty(t, content, "content of go.mod should not be empty")
	})

	t.Run("rejects path with .. traversal", func(t *testing.T) {
		t.Parallel()
		// The specification rejects paths that resolve outside the repository.
		outsidePath := filepath.Join(root, "..", "outside.txt")
		_, err := gitutil.ReadFileFromHEAD(outsidePath, root)
		require.Error(t, err, "ReadFileFromHEAD should reject path-traversal attempts")
	})

	t.Run("returns error when gitRoot is empty", func(t *testing.T) {
		t.Parallel()
		// Specification: gitRoot must be the repository root (from FindGitRoot)
		_, err := gitutil.ReadFileFromHEAD("go.mod", "")
		assert.Error(t, err, "ReadFileFromHEAD should return error when gitRoot is empty")
	})
}

// TestSpec_PublicAPI_CreateSourceTempDir checks the documented directory contract.
func TestSpec_PublicAPI_CreateSourceTempDir(t *testing.T) {
	dir, err := gitutil.CreateSourceTempDir("gitutil-spec-*")
	require.NoError(t, err, "CreateSourceTempDir should create a temporary directory")
	t.Cleanup(func() {
		assert.NoError(t, os.Remove(dir), "the temporary directory should be removable when empty")
	})
	assert.True(t, filepath.IsAbs(dir), "CreateSourceTempDir should return an absolute path")
	info, err := os.Stat(dir)
	require.NoError(t, err, "the returned temporary directory should exist")
	assert.True(t, info.IsDir(), "the returned path should identify a directory")
}

// TestSpec_PublicAPI_ConfigureRemoteCancellation derives from Public API /
// Functions: cancellable contexts must bound waits for inherited pipes.
func TestSpec_PublicAPI_ConfigureRemoteCancellation(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name     string
		canceled bool
	}{
		{name: "active cancellable context"},
		{name: "already canceled context", canceled: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if tt.canceled {
				cancel()
			}
			// The command is only configured, never started, so this checks the
			// exported cancellation API without invoking source authentication.
			cmd := exec.CommandContext(ctx, "git", "--version")
			gitutil.ConfigureRemoteCancellation(ctx, cmd)
			assert.Positive(t, cmd.WaitDelay,
				"inherited-pipe waits must have a finite bound for %s; the README specifies no fixed duration",
				tt.name)
		})
	}
}

// TestSpec_DesignDecision_FindGitRootWithoutGit enforces the README's pure-Go
// discovery guarantee for both the current directory and an explicit start.
func TestSpec_DesignDecision_FindGitRootWithoutGit(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err, "the temporary repository root should resolve")
	child := filepath.Join(root, "nested")
	require.NoError(t, os.Mkdir(child, 0o755), "the nested directory should be created")
	require.NoError(t, os.Mkdir(filepath.Join(root, ".git"), 0o755), "the repository marker should be created")
	t.Chdir(child)
	t.Setenv("PATH", "")

	tests := []struct {
		name string
		find func() (string, error)
	}{
		{name: "current directory", find: gitutil.FindGitRoot},
		{name: "explicit start", find: func() (string, error) { return gitutil.FindGitRootFrom(child) }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tt.find()
			require.NoError(t, err, "repository discovery should work without git on PATH")
			assert.Equal(t, root, got, "discovery should locate the marker above the nested directory")
		})
	}
}

// TestSpec_PublicAPI_ReadFileFromHEAD_LiteralCommittedContent enforces the
// README's contract to resolve literal tree entries from HEAD.
func TestSpec_PublicAPI_ReadFileFromHEAD_LiteralCommittedContent(t *testing.T) {
	t.Parallel()
	gitPath, err := exec.LookPath("git")
	require.NoError(t, err, "git is required for the documented HEAD-reading API")
	root := t.TempDir()
	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command(gitPath, args...)
		cmd.Dir = root
		// This disposable local fixture uses no user configuration or hooks.
		cmd.Env = []string{
			"GIT_CONFIG_NOSYSTEM=1",
			"GIT_CONFIG_SYSTEM=" + os.DevNull,
			"GIT_CONFIG_GLOBAL=" + os.DevNull,
		}
		output, err := cmd.CombinedOutput()
		require.NoError(t, err, "local fixture git command %v should succeed: %s", args, output)
	}
	runGit("init", "--quiet", "--template=")
	files := []struct {
		name    string
		content string
	}{
		{name: "spec.txt", content: "committed specification\n"},
		{name: "literal[1].txt", content: "literal brackets in filename\n"},
		{name: "literal1.txt", content: "a different tree entry\n"},
		{name: "literal space.txt", content: "literal spaces in filename\n"},
	}
	for _, file := range files {
		require.NoError(t, os.WriteFile(filepath.Join(root, file.name), []byte(file.content), 0o600),
			"the committed fixture %q should be written", file.name)
	}
	runGit("add", "--", ".")
	runGit("-c", "user.name=Specification Test", "-c", "user.email=spec@example.invalid",
		"-c", "core.hooksPath="+os.DevNull, "-c", "commit.gpgsign=false",
		"commit", "--quiet", "-m", "Create README contract fixture")

	for _, file := range files {
		t.Run(file.name, func(t *testing.T) {
			path := filepath.Join(root, file.name)
			require.NoError(t, os.WriteFile(path, []byte("uncommitted change\n"), 0o600),
				"the working copy should differ from HEAD")
			got, err := gitutil.ReadFileFromHEAD(path, root)
			require.NoError(t, err, "ReadFileFromHEAD should resolve the literal filename %q", file.name)
			assert.Equal(t, file.content, got, "ReadFileFromHEAD should return committed bytes for %q", file.name)
		})
	}

	t.Run("concurrent reads return committed contents", func(t *testing.T) {
		type readResult struct {
			name, expected, actual string
			err                    error
		}
		results := make(chan readResult, len(files)*8)
		var workers sync.WaitGroup
		for _, file := range files {
			for range 8 {
				workers.Go(func() {
					got, err := gitutil.ReadFileFromHEAD(filepath.Join(root, file.name), root)
					results <- readResult{name: file.name, expected: file.content, actual: got, err: err}
				})
			}
		}
		workers.Wait()
		close(results)
		for result := range results {
			require.NoError(t, result.err, "concurrent HEAD reading should succeed for %q", result.name)
			assert.Equal(t, result.expected, result.actual,
				"concurrent HEAD reading should return committed bytes for %q", result.name)
		}
	})
}

// TestSpec_ThreadSafety_FindGitRootFrom derives from the README Thread Safety
// guarantee that exported repository-discovery functions are safe concurrently.
func TestSpec_ThreadSafety_FindGitRootFrom(t *testing.T) {
	t.Parallel()
	root, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err, "the temporary repository root should resolve")
	child := filepath.Join(root, "nested")
	require.NoError(t, os.Mkdir(child, 0o755), "the nested directory should be created")
	require.NoError(t, os.Mkdir(filepath.Join(root, ".git"), 0o755), "the repository marker should be created")
	var workers sync.WaitGroup
	for range 16 {
		workers.Go(func() {
			got, err := gitutil.FindGitRootFrom(child)
			require.NoError(t, err, "concurrent discovery should succeed for the documented git directory marker")
			assert.Equal(t, root, got, "each concurrent discovery should return the same repository root")
		})
	}
	workers.Wait()
}
