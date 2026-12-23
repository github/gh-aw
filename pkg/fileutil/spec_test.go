//go:build !integration

package fileutil_test

import (
	"archive/tar"
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/github/gh-aw/pkg/fileutil"
)

// TestSpec_PublicAPI_EnsureParentDir validates recursive parent creation and
// the documented empty-path error.
func TestSpec_PublicAPI_EnsureParentDir(t *testing.T) {
	t.Parallel()

	t.Run("creates missing parent directories", func(t *testing.T) {
		t.Parallel()
		parent := filepath.Join(t.TempDir(), "nested", "parent")
		err := fileutil.EnsureParentDir(filepath.Join(parent, "output.txt"), 0o750)
		require.NoError(t, err, "EnsureParentDir should create nested parents")
		assert.True(t, fileutil.DirExists(parent), "the requested parent directory should exist")
	})

	t.Run("rejects an empty path", func(t *testing.T) {
		t.Parallel()
		assert.Error(t, fileutil.EnsureParentDir("", 0o750),
			"EnsureParentDir should reject an empty path")
	})
}

// TestSpec_PublicAPI_ValidateExecutablePath validates the documented absolute
// path, symlink resolution, regular-file, and executable-bit contracts.
func TestSpec_PublicAPI_ValidateExecutablePath(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	executable := filepath.Join(dir, "tool")
	require.NoError(t, os.WriteFile(executable, []byte("tool"), 0o700),
		"test executable should be created")

	resolved, err := fileutil.ValidateExecutablePath(executable)
	require.NoError(t, err, "an absolute executable file should be accepted")
	assert.Equal(t, executable, resolved, "the resolved executable path should be returned")

	symlink := filepath.Join(dir, "tool-link")
	require.NoError(t, os.Symlink(executable, symlink),
		"test symlink to executable should be created")
	symlinkResolved, err := fileutil.ValidateExecutablePath(symlink)
	require.NoError(t, err, "an absolute symlink to an executable should be accepted")
	assert.Equal(t, executable, symlinkResolved,
		"ValidateExecutablePath should return the resolved executable path")

	require.Error(t, func() error {
		_, err := fileutil.ValidateExecutablePath("relative-tool")
		return err
	}(), "a relative executable path should be rejected")

	require.Error(t, func() error {
		_, err := fileutil.ValidateExecutablePath(dir)
		return err
	}(), "a directory should be rejected as a non-regular executable")

	if runtime.GOOS != "windows" {
		nonExecutable := filepath.Join(dir, "non-executable")
		require.NoError(t, os.WriteFile(nonExecutable, []byte("tool"), 0o600),
			"test non-executable should be created")
		_, err := fileutil.ValidateExecutablePath(nonExecutable)
		assert.Error(t, err, "a file without executable bits should be rejected on non-Windows systems")
	}
}

// TestSpec_PublicAPI_ResolveExecutablePath validates PATH lookup, validation,
// and the documented empty-name and missing-command errors.
func TestSpec_PublicAPI_ResolveExecutablePath(t *testing.T) {
	dir := t.TempDir()
	executable := filepath.Join(dir, "spec-tool")
	require.NoError(t, os.WriteFile(executable, []byte("tool"), 0o700),
		"test executable should be created")
	t.Setenv("PATH", dir)

	resolved, err := fileutil.ResolveExecutablePath("spec-tool")
	require.NoError(t, err, "a command present on PATH should resolve")
	assert.Equal(t, executable, resolved, "ResolveExecutablePath should return the validated absolute path")

	_, err = fileutil.ResolveExecutablePath("")
	require.Error(t, err, "an empty executable name should be rejected")

	_, err = fileutil.ResolveExecutablePath("missing-spec-tool")
	require.Error(t, err, "a command absent from PATH should return an error")
	var lookPathError *exec.Error
	require.ErrorAs(t, err, &lookPathError,
		"a missing command should return an exec.LookPath error")
	assert.Equal(t, reflect.TypeFor[*exec.Error](), reflect.TypeOf(err),
		"the underlying exec.LookPath error should be returned unchanged, not wrapped")
}

// TestSpec_PublicAPI_ValidateAbsolutePath validates the documented behavior:
// rejects empty paths, cleans with filepath.Clean, verifies cleaned path is absolute.
func TestSpec_PublicAPI_ValidateAbsolutePath(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name        string
		input       string
		wantErr     bool
		expectedOut string
	}{
		{
			name:    "rejects empty path",
			input:   "",
			wantErr: true,
		},
		{
			name:    "rejects relative path",
			input:   "relative/path",
			wantErr: true,
		},
		{
			name:        "accepts and returns clean absolute path",
			input:       "/usr/local/bin",
			wantErr:     false,
			expectedOut: "/usr/local/bin",
		},
		{
			name:        "cleans dot components from absolute path",
			input:       "/usr/./local/bin",
			wantErr:     false,
			expectedOut: "/usr/local/bin",
		},
		{
			name:        "cleans double-dot components from absolute path",
			input:       "/usr/local/../bin",
			wantErr:     false,
			expectedOut: "/usr/bin",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			result, err := fileutil.ValidateAbsolutePath(tt.input)
			if tt.wantErr {
				assert.Error(t, err, "expected error for input %q", tt.input)
				return
			}
			require.NoError(t, err, "unexpected error for input %q", tt.input)
			assert.Equal(t, tt.expectedOut, result, "cleaned path mismatch for input %q", tt.input)
		})
	}
}

// TestSpec_PublicAPI_ValidateAbsolutePathControlCharacters derives from Public
// API / Behavioral contracts: paths containing any unicode.IsControl character
// must be rejected, including non-ASCII control characters.
func TestSpec_PublicAPI_ValidateAbsolutePathControlCharacters(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name    string
		control string
	}{
		{name: "NUL", control: "\x00"},
		{name: "tab", control: "\t"},
		{name: "newline", control: "\n"},
		{name: "carriage return", control: "\r"},
		{name: "delete", control: "\x7f"},
		{name: "Unicode next line", control: "\u0085"},
		{name: "Unicode application program command", control: "\u009f"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "before"+tt.control+"after")
			_, err := fileutil.ValidateAbsolutePath(path)
			assert.Error(t, err, "absolute paths containing %s must be rejected", tt.name)
		})
	}
}

// TestSpec_PublicAPI_ResolvePathWithinBase covers the Public API contract for
// ancestor symlinks, absolute results, containment, and nonexistent suffixes.
func TestSpec_PublicAPI_ResolvePathWithinBase(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	target := filepath.Join(base, "target")
	require.NoError(t, os.Mkdir(target, 0o700), "create the contained target directory")
	insideLink := filepath.Join(base, "inside-link")
	require.NoError(t, os.Symlink(target, insideLink), "create the contained ancestor symlink")
	outsideLink := filepath.Join(base, "outside-link")
	require.NoError(t, os.Symlink(t.TempDir(), outsideLink), "create the escaping ancestor symlink")

	tests := []struct {
		name      string
		candidate string
		expected  string
		wantErr   bool
	}{
		{
			name:      "preserves nonexistent suffix",
			candidate: filepath.Join(target, "missing", "file.txt"),
			expected:  filepath.Join(target, "missing", "file.txt"),
		},
		{
			name:      "resolves ancestor symlink before preserving suffix",
			candidate: filepath.Join(insideLink, "missing", "file.txt"),
			expected:  filepath.Join(target, "missing", "file.txt"),
		},
		{
			name:      "rejects nonexistent suffix below escaping symlink",
			candidate: filepath.Join(outsideLink, "missing", "file.txt"),
			wantErr:   true,
		},
		{
			name:      "rejects path outside base",
			candidate: filepath.Join(base, "..", "outside.txt"),
			wantErr:   true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := fileutil.ResolvePathWithinBase(base, tt.candidate)
			if tt.wantErr {
				require.Error(t, err, "reject a candidate that escapes the resolved base")
				return
			}
			require.NoError(t, err, "resolve a candidate contained in the base")
			assert.True(t, filepath.IsAbs(got), "the resolved candidate must be absolute")
			assert.Equal(t, tt.expected, got, "resolve ancestors and preserve the nonexistent suffix")
		})
	}
}

// TestSpec_PublicAPI_ReadFileWithinBase covers the Public API contract for
// existing files, contained symlinks, escaping symlinks, and a symlink base.
func TestSpec_PublicAPI_ReadFileWithinBase(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	content := []byte("README-derived file content\n")
	file := filepath.Join(base, "input.txt")
	require.NoError(t, os.WriteFile(file, content, 0o600), "create the contained input file")
	insideLink := filepath.Join(base, "input-link")
	require.NoError(t, os.Symlink(file, insideLink), "create a contained file symlink")
	outside := t.TempDir()
	outsideFile := filepath.Join(outside, "input.txt")
	require.NoError(t, os.WriteFile(outsideFile, content, 0o600), "create the outside fixture file")
	outsideLink := filepath.Join(base, "outside-link")
	require.NoError(t, os.Symlink(outsideFile, outsideLink), "create the escaping file symlink")
	baseLink := filepath.Join(t.TempDir(), "base-link")
	require.NoError(t, os.Symlink(base, baseLink), "create the symlink base fixture")

	tests := []struct {
		name      string
		base      string
		candidate string
		wantErr   bool
	}{
		{name: "reads contained file", base: base, candidate: file},
		{name: "reads contained symlink", base: base, candidate: insideLink},
		{name: "rejects escaping symlink", base: base, candidate: outsideLink, wantErr: true},
		{name: "rejects symlink base", base: baseLink, candidate: filepath.Join(baseLink, "input.txt"), wantErr: true},
		{name: "requires an existing file", base: base, candidate: filepath.Join(base, "missing.txt"), wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := fileutil.ReadFileWithinBase(tt.base, tt.candidate)
			if tt.wantErr {
				require.Error(t, err, "reject the invalid protected read")
				return
			}
			require.NoError(t, err, "read an existing file within the base")
			assert.Equal(t, content, got, "protected reads must preserve file content")
		})
	}
}

// TestSpec_ThreadSafety_ProtectedReads exercises the Thread Safety guarantee
// through concurrent exported calls on the same immutable file fixture.
func TestSpec_ThreadSafety_ProtectedReads(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	file := filepath.Join(base, "shared.txt")
	content := []byte("shared specification fixture")
	require.NoError(t, os.WriteFile(file, content, 0o600), "create the shared read-only fixture")
	for i := range 16 {
		t.Run(fmt.Sprintf("reader %d", i), func(t *testing.T) {
			t.Parallel()
			resolved, err := fileutil.ResolvePathWithinBase(base, file)
			require.NoError(t, err, "concurrent path resolution should succeed")
			assert.Equal(t, file, resolved, "concurrent resolution should preserve the file path")
			got, err := fileutil.ReadFileWithinBase(base, file)
			require.NoError(t, err, "concurrent protected reads should succeed")
			assert.Equal(t, content, got, "concurrent reads should return the complete content")
		})
	}
}

// TestSpec_PublicAPI_ValidatePathWithinBase validates that candidate must be within the base directory.
// Spec: "prevents both .. traversal and symlink escapes"
func TestSpec_PublicAPI_ValidatePathWithinBase(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	within := filepath.Join(base, "subdir", "file.txt")
	outside := filepath.Join(base, "..", "outside")

	t.Run("accepts path within base", func(t *testing.T) {
		t.Parallel()
		err := fileutil.ValidatePathWithinBase(base, within)
		assert.NoError(t, err, "path within base should be accepted")
	})

	t.Run("rejects path outside base", func(t *testing.T) {
		t.Parallel()
		err := fileutil.ValidatePathWithinBase(base, outside)
		assert.Error(t, err, "path outside base should be rejected")
	})

	t.Run("accepts base path itself", func(t *testing.T) {
		t.Parallel()
		err := fileutil.ValidatePathWithinBase(base, base)
		assert.NoError(t, err, "base path itself should be accepted")
	})

	t.Run("rejects symlink escaping base", func(t *testing.T) {
		outsideDir := t.TempDir()
		link := filepath.Join(base, "outside-link")
		require.NoError(t, os.Symlink(outsideDir, link),
			"test symlink to an outside directory should be created")
		err := fileutil.ValidatePathWithinBase(base, filepath.Join(link, "file.txt"))
		assert.Error(t, err, "a symlink resolving outside base should be rejected")
	})
}

// TestSpec_PublicAPI_FileExists validates the documented behavior:
// returns true for regular files, false for directories and non-existent paths.
func TestSpec_PublicAPI_FileExists(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	regularFile := filepath.Join(dir, "regular.txt")
	require.NoError(t, os.WriteFile(regularFile, []byte("content"), 0600))

	t.Run("returns true for regular file", func(t *testing.T) {
		t.Parallel()
		assert.True(t, fileutil.FileExists(regularFile), "FileExists should return true for regular file")
	})

	t.Run("returns false for directory", func(t *testing.T) {
		t.Parallel()
		assert.False(t, fileutil.FileExists(dir), "FileExists should return false for directory")
	})

	t.Run("returns false for non-existent path", func(t *testing.T) {
		t.Parallel()
		assert.False(t, fileutil.FileExists(filepath.Join(dir, "nonexistent.txt")), "FileExists should return false for non-existent path")
	})
}

// TestSpec_PublicAPI_FileExistsSymlinks derives from Public API / Functions:
// FileExists follows symlinks and accepts existing entries that are not directories.
func TestSpec_PublicAPI_FileExistsSymlinks(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	file := filepath.Join(dir, "file.txt")
	require.NoError(t, os.WriteFile(file, []byte("specification fixture"), 0o600),
		"create the regular file target")
	for _, tt := range []struct {
		name   string
		target string
		want   bool
	}{
		{name: "file target", target: file, want: true},
		{name: "directory target", target: dir, want: false},
		{name: "missing target", target: filepath.Join(dir, "missing.txt"), want: false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			link := filepath.Join(t.TempDir(), "link")
			require.NoError(t, os.Symlink(tt.target, link), "create the %s symlink", tt.name)
			assert.Equal(t, tt.want, fileutil.FileExists(link),
				"FileExists must follow the symlink and classify its %s", tt.name)
		})
	}
}

// TestSpec_PublicAPI_DirExists validates the documented behavior:
// returns true for directories, false for regular files and non-existent paths.
func TestSpec_PublicAPI_DirExists(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	regularFile := filepath.Join(dir, "file.txt")
	require.NoError(t, os.WriteFile(regularFile, []byte("content"), 0600))

	t.Run("returns true for existing directory", func(t *testing.T) {
		t.Parallel()
		assert.True(t, fileutil.DirExists(dir), "DirExists should return true for directory")
	})

	t.Run("returns false for regular file", func(t *testing.T) {
		t.Parallel()
		assert.False(t, fileutil.DirExists(regularFile), "DirExists should return false for regular file")
	})

	t.Run("returns false for non-existent path", func(t *testing.T) {
		t.Parallel()
		assert.False(t, fileutil.DirExists(filepath.Join(dir, "nonexistent")), "DirExists should return false for non-existent path")
	})
}

// TestSpec_PublicAPI_IsDirEmpty validates the documented behavior:
// returns true when directory has no entries, true when directory cannot be read.
func TestSpec_PublicAPI_IsDirEmpty(t *testing.T) {
	t.Parallel()
	t.Run("returns true for empty directory", func(t *testing.T) {
		t.Parallel()
		emptyDir := t.TempDir()
		assert.True(t, fileutil.IsDirEmpty(emptyDir), "IsDirEmpty should return true for empty directory")
	})

	t.Run("returns false for non-empty directory", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dir, "file.txt"), []byte("x"), 0600))
		assert.False(t, fileutil.IsDirEmpty(dir), "IsDirEmpty should return false for non-empty directory")
	})

	t.Run("returns true for unreadable or non-existent path", func(t *testing.T) {
		t.Parallel()
		assert.True(t, fileutil.IsDirEmpty("/nonexistent/path/xyzzy"), "IsDirEmpty should return true when directory cannot be read")
	})
}

// TestSpec_PublicAPI_CopyFile validates the documented behavior:
// copies src to dst using buffered I/O, creates dst if not exist, truncates if exists.
func TestSpec_PublicAPI_CopyFile(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	src := filepath.Join(dir, "source.txt")
	content := []byte("hello specification test")

	require.NoError(t, os.WriteFile(src, content, 0600))

	t.Run("copies file content to new destination", func(t *testing.T) {
		t.Parallel()
		dst := filepath.Join(dir, "destination-copy.txt")
		err := fileutil.CopyFile(src, dst)
		require.NoError(t, err, "CopyFile should not error for valid src/dst")
		got, err := os.ReadFile(dst)
		require.NoError(t, err)
		assert.Equal(t, content, got, "destination should have same content as source")
	})

	t.Run("truncates existing destination", func(t *testing.T) {
		t.Parallel()
		dst := filepath.Join(dir, "destination-truncate.txt")
		require.NoError(t, os.WriteFile(dst, []byte("old content that is longer"), 0600))
		err := fileutil.CopyFile(src, dst)
		require.NoError(t, err, "CopyFile should not error when destination exists")
		got, err := os.ReadFile(dst)
		require.NoError(t, err)
		assert.Equal(t, content, got, "destination should be truncated and overwritten with source content")
	})
}

// makeTar builds an in-memory tar archive with named entries.
func makeTar(entries map[string][]byte) []byte {
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for name, data := range entries {
		hdr := &tar.Header{
			Name: name,
			Mode: 0600,
			Size: int64(len(data)),
		}
		_ = tw.WriteHeader(hdr)
		_, _ = tw.Write(data)
	}
	_ = tw.Close()
	return buf.Bytes()
}

// TestSpec_PublicAPI_ExtractFileFromTar validates extraction and security guarantees.
// Spec: extracts single file by path, skips entries with unsafe names.
func TestSpec_PublicAPI_ExtractFileFromTar(t *testing.T) {
	t.Parallel()
	t.Run("extracts file at specified path from tar", func(t *testing.T) {
		t.Parallel()
		want := []byte("binary content")
		data := makeTar(map[string][]byte{
			"bin/gh": want,
			"other":  []byte("other content"),
		})
		got, err := fileutil.ExtractFileFromTar(data, "bin/gh")
		require.NoError(t, err, "ExtractFileFromTar should not error for present file")
		assert.Equal(t, want, got, "extracted content should match file in archive")
	})

	t.Run("returns error when path is not present in tar", func(t *testing.T) {
		t.Parallel()
		data := makeTar(map[string][]byte{"other": []byte("data")})
		_, err := fileutil.ExtractFileFromTar(data, "bin/gh")
		assert.Error(t, err, "should error when requested path is not in archive")
	})

	t.Run("rejects a matching entry over 32 MiB", func(t *testing.T) {
		t.Parallel()
		data := makeTar(map[string][]byte{"large": bytes.Repeat([]byte("x"), 32<<20+1)})
		_, err := fileutil.ExtractFileFromTar(data, "large")
		require.Error(t, err, "a requested tar file larger than 32 MiB must be rejected")
	})

	t.Run("rejects caller-supplied absolute path", func(t *testing.T) {
		t.Parallel()
		data := makeTar(map[string][]byte{"bin/gh": []byte("x")})
		_, err := fileutil.ExtractFileFromTar(data, "/bin/gh")
		assert.Error(t, err, "absolute caller path should be rejected")
	})

	t.Run("rejects caller-supplied path with .. traversal", func(t *testing.T) {
		t.Parallel()
		data := makeTar(map[string][]byte{"bin/gh": []byte("x")})
		_, err := fileutil.ExtractFileFromTar(data, "../bin/gh")
		assert.Error(t, err, "path traversal in caller path should be rejected")
	})

	t.Run("skips tar entries with unsafe names", func(t *testing.T) {
		t.Parallel()
		var buf bytes.Buffer
		tw := tar.NewWriter(&buf)
		for _, name := range []string{"../outside.txt", "/absolute.txt", "dist/binary"} {
			require.NoError(t, tw.WriteHeader(&tar.Header{Name: name, Mode: 0o600, Size: 4}),
				"write the in-memory tar entry")
			_, err := tw.Write([]byte("data"))
			require.NoError(t, err, "write the in-memory tar payload")
		}
		require.NoError(t, tw.Close(), "finish the in-memory tar archive")

		got, err := fileutil.ExtractFileFromTar(buf.Bytes(), "dist/binary")
		require.NoError(t, err, "unsafe entries must not prevent extracting a subsequent safe entry")
		assert.Equal(t, []byte("data"), got, "extract the requested safe payload after skipping unsafe names")
	})
}
