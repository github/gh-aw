//go:build !integration

package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/testutil"
	"github.com/stretchr/testify/require"
)

// TestCollectPackageIncludesRecursive tests the recursive include dependency collection
func TestCollectPackageIncludesRecursive(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name          string
		content       string
		setupFiles    map[string]string // file path -> content
		baseDir       string
		expectedCount int
		expectedPaths []string
		expectedError bool
	}{
		{
			name: "single include",
			content: `---
on: push
---
@include shared/common.md

# My Workflow`,
			setupFiles: map[string]string{
				"shared/common.md": `# Common config`,
			},
			expectedCount: 1,
			expectedPaths: []string{"shared/common.md"},
		},
		{
			name: "optional include with missing file",
			content: `@include? shared/optional.md
# My Workflow`,
			setupFiles:    map[string]string{}, // no files
			expectedCount: 1,                   // dependency is recorded even if file missing
			expectedPaths: []string{"shared/optional.md"},
		},
		{
			name: "include with section reference",
			content: `@include shared/config.md#section
# My Workflow`,
			setupFiles: map[string]string{
				"shared/config.md": `# Config`,
			},
			expectedCount: 1,
			expectedPaths: []string{"shared/config.md"}, // section reference stripped
		},
		{
			name: "nested includes",
			content: `@include level1.md
# Workflow`,
			setupFiles: map[string]string{
				"level1.md": `@include level2.md
# Level 1`,
				"level2.md": `# Level 2`,
			},
			expectedCount: 2,
			expectedPaths: []string{"level1.md", "level2.md"},
		},
		{
			name: "duplicate includes skipped",
			content: `@include shared/common.md
@include shared/common.md
# Workflow`,
			setupFiles: map[string]string{
				"shared/common.md": `# Common`,
			},
			expectedCount: 1, // duplicate skipped
			expectedPaths: []string{"shared/common.md"},
		},
		{
			name:          "no includes",
			content:       `# Simple workflow with no includes`,
			setupFiles:    map[string]string{},
			expectedCount: 0,
			expectedPaths: []string{},
		},
		{
			name: "whitespace variations",
			content: `@include  	  shared/file1.md
@include shared/file2.md  
# Workflow`,
			setupFiles: map[string]string{
				"shared/file1.md": `# File 1`,
				"shared/file2.md": `# File 2`,
			},
			expectedCount: 2,
			expectedPaths: []string{"shared/file1.md", "shared/file2.md"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			// Create temp directory for test
			tmpDir := testutil.TempDir(t, "test-*")

			// Setup test files
			for path, content := range tt.setupFiles {
				fullPath := filepath.Join(tmpDir, path)
				dir := filepath.Dir(fullPath)
				if err := os.MkdirAll(dir, 0755); err != nil {
					t.Fatalf("Failed to create directory %s: %v", dir, err)
				}
				if err := os.WriteFile(fullPath, []byte(content), 0644); err != nil {
					t.Fatalf("Failed to write file %s: %v", fullPath, err)
				}
			}

			// Collect includes
			var dependencies []IncludeDependency
			seen := make(map[string]struct {
			})
			err := collectLocalIncludeDependenciesRecursive(tt.content, tmpDir, &dependencies, seen, false)

			// Check error expectation
			if tt.expectedError && err == nil {
				t.Errorf("Expected error but got none")
			}
			if !tt.expectedError && err != nil {
				t.Errorf("Unexpected error: %v", err)
			}

			// Check count
			if len(dependencies) != tt.expectedCount {
				t.Errorf("Expected %d dependencies, got %d", tt.expectedCount, len(dependencies))
			}

			// Check paths
			foundPaths := make(map[string]struct {
			})
			for _, dep := range dependencies {
				foundPaths[dep.TargetPath] = struct {
				}{}
			}
			for _, expectedPath := range tt.expectedPaths {
				if _, ok := foundPaths[expectedPath]; !ok {
					t.Errorf("Expected to find path %s in dependencies", expectedPath)
				}
			}
		})
	}
}

func openWorkflowRootForTest(t *testing.T, dir string) *os.Root {
	t.Helper()
	root, err := os.OpenRoot(dir)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, root.Close()) })
	return root
}

func TestCopyIncludeDependenciesRejectsEscapingTargets(t *testing.T) {
	t.Parallel()
	for _, force := range []bool{false, true} {
		t.Run(fmt.Sprintf("force=%t", force), func(t *testing.T) {
			t.Parallel()
			parent := t.TempDir()
			target := filepath.Join(parent, "workflows")
			require.NoError(t, os.Mkdir(target, 0755))
			source := filepath.Join(parent, "source.md")
			require.NoError(t, os.WriteFile(source, []byte("new content"), 0644))
			outside := filepath.Join(parent, "outside.md")
			require.NoError(t, os.WriteFile(outside, []byte("original"), 0644))
			linkedDirAvailable := os.Symlink(parent, filepath.Join(target, "linked-dir")) == nil
			linkedFileAvailable := os.Symlink(outside, filepath.Join(target, "linked-file")) == nil
			danglingAvailable := os.Symlink(filepath.Join(parent, "missing.md"), filepath.Join(target, "dangling")) == nil

			for _, name := range []string{
				"../outside.md", "sub/../../outside.md", filepath.Join(parent, "absolute.md"),
				"linked-dir/outside.md", "linked-file", "dangling",
			} {
				t.Run(name, func(t *testing.T) {
					switch name {
					case "linked-dir/outside.md":
						if !linkedDirAvailable {
							t.Skip("symlink creation is unavailable")
						}
					case "linked-file":
						if !linkedFileAvailable {
							t.Skip("symlink creation is unavailable")
						}
					case "dangling":
						if !danglingAvailable {
							t.Skip("symlink creation is unavailable")
						}
					}
					tracker := NewFileTracker()
					root := openWorkflowRootForTest(t, target)
					err := copyIncludeDependenciesFromPackageWithForceAtRoot([]IncludeDependency{
						{SourcePath: source, TargetPath: "safe.md"},
						{SourcePath: source, TargetPath: name},
					}, target, root, false, force, tracker)
					require.Error(t, err)
					require.NoFileExists(t, filepath.Join(target, "safe.md"))
					data, err := os.ReadFile(outside)
					require.NoError(t, err)
					require.Equal(t, "original", string(data))
					require.NoFileExists(t, filepath.Join(parent, "missing.md"))
				})
			}
		})
	}
}

func TestCollectLocalIncludeDependenciesNestedTargetsAreWorkflowRelative(t *testing.T) {
	sourceDir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(sourceDir, "shared"), 0755))
	require.NoError(t, os.WriteFile(filepath.Join(sourceDir, "shared", "a.md"), []byte("@include ../c.md\n@include b.md\n"), 0644))
	require.NoError(t, os.WriteFile(filepath.Join(sourceDir, "c.md"), []byte("# C\n"), 0644))
	require.NoError(t, os.WriteFile(filepath.Join(sourceDir, "shared", "b.md"), []byte("# B\n"), 0644))

	dependencies, err := collectLocalIncludeDependencies("@include shared/a.md\n", sourceDir, false)
	require.NoError(t, err)
	targetPaths := make([]string, 0, len(dependencies))
	for _, dependency := range dependencies {
		targetPaths = append(targetPaths, dependency.TargetPath)
	}
	require.ElementsMatch(t, []string{"shared/a.md", "c.md", "shared/b.md"}, targetPaths)
}

func TestCollectLocalIncludeDependenciesAcceptsLongMarkdownLines(t *testing.T) {
	content := strings.Repeat("x", 70*1024)
	dependencies, err := collectLocalIncludeDependencies(content, t.TempDir(), false)
	require.NoError(t, err)
	require.Empty(t, dependencies)
}

func TestCollectLocalIncludeDependenciesPropagatesRequiredNestedReadErrors(t *testing.T) {
	sourceDir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(sourceDir, "shared"), 0755))
	require.NoError(t, os.WriteFile(filepath.Join(sourceDir, "shared", "a.md"), []byte("@include missing.md\n"), 0644))

	_, err := collectLocalIncludeDependencies("@include shared/a.md\n", sourceDir, false)
	require.ErrorContains(t, err, "required include file")
}

func TestCopyIncludeDependenciesCleansTargetPathBeforeValidation(t *testing.T) {
	parent := t.TempDir()
	target := filepath.Join(parent, "workflows")
	require.NoError(t, os.Mkdir(target, 0755))
	source := filepath.Join(parent, "source.md")
	require.NoError(t, os.WriteFile(source, []byte("content"), 0644))

	root := openWorkflowRootForTest(t, target)
	err := copyIncludeDependenciesFromPackageWithForceAtRoot([]IncludeDependency{
		{SourcePath: source, TargetPath: "sub/../shared.md"},
	}, target, root, false, false, nil)
	require.NoError(t, err)
	content, err := os.ReadFile(filepath.Join(target, "shared.md"))
	require.NoError(t, err)
	require.Equal(t, "content", string(content))
}

func TestCopyIncludeDependenciesPropagatesRequiredReadErrors(t *testing.T) {
	targetDir := t.TempDir()
	root := openWorkflowRootForTest(t, targetDir)
	err := copyIncludeDependenciesFromPackageWithForceAtRoot([]IncludeDependency{
		{SourcePath: filepath.Join(t.TempDir(), "missing.md"), TargetPath: "missing.md"},
	}, targetDir, root, false, false, nil)
	require.ErrorContains(t, err, "failed to read required include file")
}

// TestCollectPackageIncludesRecursive_CircularReference tests handling of circular includes
func TestCollectPackageIncludesRecursive_CircularReference(t *testing.T) {
	t.Parallel()
	tmpDir := testutil.TempDir(t, "test-*")

	// Create circular reference: a.md includes b.md, b.md includes a.md
	aContent := `@include b.md
# File A`
	bContent := `@include a.md
# File B`

	if err := os.WriteFile(filepath.Join(tmpDir, "a.md"), []byte(aContent), 0644); err != nil {
		t.Fatalf("Failed to write a.md: %v", err)
	}
	if err := os.WriteFile(filepath.Join(tmpDir, "b.md"), []byte(bContent), 0644); err != nil {
		t.Fatalf("Failed to write b.md: %v", err)
	}

	// Collect includes starting from a.md
	var dependencies []IncludeDependency
	seen := make(map[string]struct{})
	err := collectLocalIncludeDependenciesRecursive(aContent, tmpDir, &dependencies, seen, false)

	if err != nil {
		t.Errorf("Unexpected error: %v", err)
	}

	// Should have exactly 2 dependencies (a.md and b.md), circular reference prevented by seen map
	if len(dependencies) != 2 {
		t.Errorf("Expected 2 dependencies (circular handled by seen map), got %d", len(dependencies))
	}
}

// TestCopyIncludeDependenciesFromPackageWithForce tests copying include dependencies
func TestCopyIncludeDependenciesFromPackageWithForce(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name              string
		dependencies      []IncludeDependency
		setupSourceFiles  map[string]string // source path -> content
		setupTargetFiles  map[string]string // target path -> content
		force             bool
		expectFilesCount  int
		expectOverwritten map[string]bool // target path -> should be overwritten
	}{
		{
			name: "copy single dependency",
			dependencies: []IncludeDependency{
				{
					SourcePath: "source/file1.md",
					TargetPath: "file1.md",
					IsOptional: false,
				},
			},
			setupSourceFiles: map[string]string{
				"source/file1.md": "Content 1",
			},
			setupTargetFiles:  map[string]string{},
			force:             false,
			expectFilesCount:  1,
			expectOverwritten: map[string]bool{},
		},
		{
			name: "skip existing file without force",
			dependencies: []IncludeDependency{
				{
					SourcePath: "source/file1.md",
					TargetPath: "file1.md",
					IsOptional: false,
				},
			},
			setupSourceFiles: map[string]string{
				"source/file1.md": "New Content",
			},
			setupTargetFiles: map[string]string{
				"file1.md": "Old Content",
			},
			force:             false,
			expectFilesCount:  1,
			expectOverwritten: map[string]bool{"file1.md": false}, // should NOT be overwritten
		},
		{
			name: "overwrite existing file with force",
			dependencies: []IncludeDependency{
				{
					SourcePath: "source/file1.md",
					TargetPath: "file1.md",
					IsOptional: false,
				},
			},
			setupSourceFiles: map[string]string{
				"source/file1.md": "New Content",
			},
			setupTargetFiles: map[string]string{
				"file1.md": "Old Content",
			},
			force:             true,
			expectFilesCount:  1,
			expectOverwritten: map[string]bool{"file1.md": true}, // SHOULD be overwritten
		},
		{
			name: "skip optional missing file",
			dependencies: []IncludeDependency{
				{
					SourcePath: "source/optional.md",
					TargetPath: "optional.md",
					IsOptional: true,
				},
			},
			setupSourceFiles:  map[string]string{}, // file doesn't exist
			setupTargetFiles:  map[string]string{},
			force:             false,
			expectFilesCount:  0, // no file should be created
			expectOverwritten: map[string]bool{},
		},
		{
			name: "skip when content identical",
			dependencies: []IncludeDependency{
				{
					SourcePath: "source/file1.md",
					TargetPath: "file1.md",
					IsOptional: false,
				},
			},
			setupSourceFiles: map[string]string{
				"source/file1.md": "Same Content",
			},
			setupTargetFiles: map[string]string{
				"file1.md": "Same Content",
			},
			force:             false,
			expectFilesCount:  1,
			expectOverwritten: map[string]bool{}, // no overwrite needed
		},
		{
			name: "create nested directories",
			dependencies: []IncludeDependency{
				{
					SourcePath: "source/deeply/nested/file.md",
					TargetPath: "deeply/nested/file.md",
					IsOptional: false,
				},
			},
			setupSourceFiles: map[string]string{
				"source/deeply/nested/file.md": "Content",
			},
			setupTargetFiles:  map[string]string{},
			force:             false,
			expectFilesCount:  1,
			expectOverwritten: map[string]bool{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			// Create temp directories
			sourceDir := testutil.TempDir(t, "test-*")
			targetDir := testutil.TempDir(t, "test-*")

			// Setup source files
			for path, content := range tt.setupSourceFiles {
				fullPath := filepath.Join(sourceDir, path)
				dir := filepath.Dir(fullPath)
				if err := os.MkdirAll(dir, 0755); err != nil {
					t.Fatalf("Failed to create source directory %s: %v", dir, err)
				}
				if err := os.WriteFile(fullPath, []byte(content), 0644); err != nil {
					t.Fatalf("Failed to write source file %s: %v", fullPath, err)
				}
			}

			// Setup target files
			oldContent := make(map[string]string)
			for path, content := range tt.setupTargetFiles {
				fullPath := filepath.Join(targetDir, path)
				dir := filepath.Dir(fullPath)
				if err := os.MkdirAll(dir, 0755); err != nil {
					t.Fatalf("Failed to create target directory %s: %v", dir, err)
				}
				if err := os.WriteFile(fullPath, []byte(content), 0644); err != nil {
					t.Fatalf("Failed to write target file %s: %v", fullPath, err)
				}
				oldContent[path] = content
			}

			// Adjust dependency paths to use temp directories
			adjustedDeps := make([]IncludeDependency, len(tt.dependencies))
			for i, dep := range tt.dependencies {
				adjustedDeps[i] = IncludeDependency{
					SourcePath: filepath.Join(sourceDir, dep.SourcePath),
					TargetPath: dep.TargetPath,
					IsOptional: dep.IsOptional,
				}
			}

			// Copy dependencies
			root := openWorkflowRootForTest(t, targetDir)
			err := copyIncludeDependenciesFromPackageWithForceAtRoot(adjustedDeps, targetDir, root, false, tt.force, nil)
			if err != nil {
				t.Errorf("Unexpected error: %v", err)
			}

			// Count files in target directory
			fileCount := 0
			filepath.Walk(targetDir, func(path string, info os.FileInfo, err error) error {
				if err == nil && !info.IsDir() {
					fileCount++
				}
				return nil
			})

			if fileCount != tt.expectFilesCount {
				t.Errorf("Expected %d files in target, got %d", tt.expectFilesCount, fileCount)
			}

			// Check overwrites
			for targetPath, shouldOverwrite := range tt.expectOverwritten {
				fullPath := filepath.Join(targetDir, targetPath)
				newContent, err := os.ReadFile(fullPath)
				if err != nil {
					t.Errorf("Failed to read target file %s: %v", targetPath, err)
					continue
				}

				sourceContent := tt.setupSourceFiles[filepath.Join("source", targetPath)]
				oldContentStr := oldContent[targetPath]

				if shouldOverwrite {
					// File should have new content
					if string(newContent) != sourceContent {
						t.Errorf("File %s should be overwritten with new content, but wasn't", targetPath)
					}
				} else {
					// File should have old content (or be unchanged)
					if oldContentStr != "" && string(newContent) != oldContentStr {
						t.Errorf("File %s should NOT be overwritten, but was", targetPath)
					}
				}
			}
		})
	}
}

// TestCopyIncludeDependenciesFromPackageWithForce_FileTracker tests file tracking
func TestCopyIncludeDependenciesFromPackageWithForce_FileTracker(t *testing.T) {
	repoDir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(repoDir, ".git"), 0755))
	t.Chdir(repoDir)
	sourceDir := testutil.TempDir(t, "test-*")
	targetDir := filepath.Join(repoDir, ".github", "workflows")
	require.NoError(t, os.MkdirAll(targetDir, 0755))

	// Create source file
	sourceFile := filepath.Join(sourceDir, "file.md")
	if err := os.WriteFile(sourceFile, []byte("Content"), 0644); err != nil {
		t.Fatalf("Failed to write source file: %v", err)
	}

	tracker := NewFileTracker()

	// Test 1: New file should be tracked as created
	deps := []IncludeDependency{
		{
			SourcePath: sourceFile,
			TargetPath: "file.md",
			IsOptional: false,
		},
	}

	root := openWorkflowRootForTest(t, targetDir)
	err := copyIncludeDependenciesFromPackageWithForceAtRoot(deps, targetDir, root, false, false, tracker)
	if err != nil {
		t.Errorf("Unexpected error: %v", err)
	}

	targetFile := filepath.Join(targetDir, "file.md")
	found := slices.Contains(tracker.CreatedFiles, targetFile)
	if !found {
		t.Errorf("File should be tracked as created, got CreatedFiles: %v", tracker.CreatedFiles)
	}

	// Test 2: Modified file should be tracked as modified
	tracker2 := NewFileTracker()
	// Update source content
	if err := os.WriteFile(sourceFile, []byte("New Content"), 0644); err != nil {
		t.Fatalf("Failed to update source file: %v", err)
	}

	err = copyIncludeDependenciesFromPackageWithForceAtRoot(deps, targetDir, root, false, true, tracker2)
	if err != nil {
		t.Errorf("Unexpected error: %v", err)
	}

	found = slices.Contains(tracker2.ModifiedFiles, targetFile)
	if !found {
		t.Errorf("File should be tracked as modified, got ModifiedFiles: %v", tracker2.ModifiedFiles)
	}
	require.Equal(t, "Content", string(tracker2.OriginalContent[targetFile]))
}

// TestIncludePattern tests the include pattern regex
func TestIncludePattern(t *testing.T) {
	t.Parallel()
	tests := []struct {
		line        string
		shouldMatch bool
		isOptional  bool
		path        string
	}{
		{
			line:        "@include shared/common.md",
			shouldMatch: true,
			isOptional:  false,
			path:        "shared/common.md",
		},
		{
			line:        "@include? shared/optional.md",
			shouldMatch: true,
			isOptional:  true,
			path:        "shared/optional.md",
		},
		{
			line:        "@include  shared/file.md  ",
			shouldMatch: true,
			isOptional:  false,
			path:        "shared/file.md",
		},
		{
			line:        "# Not an include",
			shouldMatch: false,
		},
		{
			line:        "@include file.md#section",
			shouldMatch: true,
			isOptional:  false,
			path:        "file.md#section",
		},
	}

	for _, tt := range tests {
		t.Run(tt.line, func(t *testing.T) {
			t.Parallel()
			matches := includePattern.FindStringSubmatch(tt.line)

			if tt.shouldMatch && matches == nil {
				t.Errorf("Expected line to match include pattern: %s", tt.line)
				return
			}
			if !tt.shouldMatch && matches != nil {
				t.Errorf("Expected line NOT to match include pattern: %s", tt.line)
				return
			}

			if tt.shouldMatch {
				isOptional := matches[1] == "?"
				if isOptional != tt.isOptional {
					t.Errorf("Expected isOptional=%v, got %v", tt.isOptional, isOptional)
				}

				path := strings.TrimSpace(matches[2])
				if path != tt.path {
					t.Errorf("Expected path=%s, got %s", tt.path, path)
				}
			}
		})
	}
}
