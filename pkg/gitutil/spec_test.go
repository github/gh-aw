//go:build !integration

package gitutil_test

import (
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
		{name: "object traversal expression is rejected", ref: "main..other", wantErr: true},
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
			assert.NoError(t, gitutil.ValidateGitRef("feature/spec"), "concurrent ref validation should remain safe")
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
			input:    "da39a3ee5e6b4b0d3255bfef95601890afd807",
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
		{name: "39 characters returns false", input: "da39a3ee5e6b4b0d3255bfef95601890afd807", expected: false},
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
				assert.Equal(t, parentErr, err, "unrelated marker should not hide the parent traversal result")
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

// TestSpec_PublicAPI_ReadFileFromHEAD_CommittedContents enforces the README
// contract that literal file contents come from HEAD rather than the worktree.
func TestSpec_PublicAPI_ReadFileFromHEAD_CommittedContents(t *testing.T) {
	t.Parallel()
	gitPath, err := exec.LookPath("git")
	require.NoError(t, err, "the documented HEAD reader requires git on PATH")
	root := t.TempDir()
	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command(gitPath, args...)
		cmd.Dir = root
		// These local fixture commands need no inherited configuration or auth.
		cmd.Env = []string{
			"GIT_CONFIG_NOSYSTEM=1",
			"GIT_CONFIG_SYSTEM=" + os.DevNull,
			"GIT_CONFIG_GLOBAL=" + os.DevNull,
			"GIT_AUTHOR_NAME=Specification Test",
			"GIT_AUTHOR_EMAIL=spec@example.invalid",
			"GIT_COMMITTER_NAME=Specification Test",
			"GIT_COMMITTER_EMAIL=spec@example.invalid",
		}
		output, err := cmd.CombinedOutput()
		require.NoError(t, err, "local fixture git %v should succeed: %s", args, output)
	}
	runGit("-c", "init.templateDir=", "init", "--initial-branch=main")

	tests := []struct {
		name     string
		file     string
		contents string
	}{
		{name: "ordinary file", file: "readme.txt", contents: "committed specification\n"},
		{name: "literal glob characters", file: "notes[1].txt", contents: "literal bracket name\n"},
		{name: "file with spaces", file: "release notes.txt", contents: "first line\nsecond line\n"},
	}
	for _, tt := range tests {
		require.NoError(t, os.WriteFile(filepath.Join(root, tt.file), []byte(tt.contents), 0o600),
			"the committed fixture %q should be written", tt.file)
	}
	runGit("add", "--", ".")
	runGit("-c", "core.hooksPath=", "commit", "-m", "Create README contract fixtures", "--no-gpg-sign")

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(root, tt.file)
			require.NoError(t, os.WriteFile(path, []byte("uncommitted replacement\n"), 0o600),
				"the working copy should differ from HEAD")
			got, err := gitutil.ReadFileFromHEAD(path, root)
			require.NoError(t, err, "ReadFileFromHEAD should resolve the literal tracked name %q", tt.file)
			assert.Equal(t, tt.contents, got, "ReadFileFromHEAD should return the exact committed bytes for %q", tt.file)
		})
	}
}

// TestSpec_DesignDecision_FindGitRootWithoutGit enforces the README guarantee
// of pure Go discovery and the unwrapped sentinel for a missing repository.
func TestSpec_DesignDecision_FindGitRootWithoutGit(t *testing.T) {
	for _, marker := range []bool{false, true} {
		name := "no repository marker"
		if marker {
			name = "repository marker"
		}
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			child := filepath.Join(root, "nested")
			require.NoError(t, os.Mkdir(child, 0o755), "the nested starting directory should exist")
			if marker {
				require.NoError(t, os.Mkdir(filepath.Join(root, ".git"), 0o755),
					"the documented repository marker should exist")
			}
			t.Chdir(child)
			t.Setenv("PATH", "")
			for _, discover := range []struct {
				name string
				call func() (string, error)
			}{
				{name: "FindGitRoot", call: gitutil.FindGitRoot},
				{name: "FindGitRootFrom", call: func() (string, error) { return gitutil.FindGitRootFrom(child) }},
			} {
				got, err := discover.call()
				if marker {
					require.NoError(t, err, "%s should work without a git executable", discover.name)
					assert.Equal(t, root, got, "%s should find the ancestor containing .git", discover.name)
				} else {
					assert.Same(t, gitutil.ErrNotGitRepository, err,
						"%s should return the sentinel directly without a git executable", discover.name)
				}
			}
		})
	}
}
