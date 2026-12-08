package cli

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/fileutil"
	"github.com/github/gh-aw/pkg/setutil"

	"github.com/github/gh-aw/pkg/console"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/parser"
)

var packagesLog = logger.New("cli:packages")

// Pre-compiled regexes for package processing (performance optimization)
var (
	includePattern = regexp.MustCompile(`^@include(\?)?\s+(.+)$`)
)

// collectLocalIncludeDependencies collects dependencies for package-based workflows
func collectLocalIncludeDependencies(content, packagePath string, verbose bool) ([]IncludeDependency, error) {
	packagesLog.Printf("Collecting include dependencies: packagePath=%s, content_size=%d", packagePath, len(content))
	var dependencies []IncludeDependency
	seen := make(map[string]struct {
	})

	if verbose {
		fmt.Fprintln(os.Stderr, console.FormatInfoMessage("Collecting package dependencies from: "+packagePath))
	}

	err := collectLocalIncludeDependenciesRecursive(content, packagePath, &dependencies, seen, verbose)
	packagesLog.Printf("Collected %d include dependencies from %s", len(dependencies), packagePath)
	return dependencies, err
}

// collectLocalIncludeDependenciesRecursive recursively processes @include directives in package content
func collectLocalIncludeDependenciesRecursive(content, baseDir string, dependencies *[]IncludeDependency, seen map[string]struct {
}, verbose bool) error {
	return collectLocalIncludeDependenciesAtRoot(content, baseDir, baseDir, dependencies, seen, verbose)
}

func collectLocalIncludeDependenciesAtRoot(content, rootSourceDir, currentSourceDir string, dependencies *[]IncludeDependency, seen map[string]struct {
}, verbose bool) error {
	for line := range strings.SplitSeq(content, "\n") {
		if matches := includePattern.FindStringSubmatch(line); matches != nil {
			isOptional := matches[1] == "?"
			includePath := strings.TrimSpace(matches[2])

			// Handle section references (file.md#Section)
			var filePath string
			if strings.Contains(includePath, "#") {
				parts := strings.SplitN(includePath, "#", 2)
				filePath = parts[0]
			} else {
				filePath = includePath
			}

			// Resolve each include relative to the file that contains it.
			fullSourcePath := filepath.Clean(filepath.Join(currentSourceDir, filePath))

			// Skip if we've already processed this file
			if setutil.Contains(seen, fullSourcePath) {
				continue
			}

			targetPath, err := filepath.Rel(rootSourceDir, fullSourcePath)
			if err != nil {
				return fmt.Errorf("failed to resolve include target %s relative to %s: %w", fullSourcePath, rootSourceDir, err)
			}

			// Preserve the include's path relative to the workflow's source directory.
			dep := IncludeDependency{
				SourcePath: fullSourcePath,
				TargetPath: targetPath,
				IsOptional: isOptional,
			}
			*dependencies = append(*dependencies, dep)

			if verbose {
				fmt.Fprintln(os.Stderr, console.FormatInfoMessage(fmt.Sprintf("Found include dependency: %s -> %s", fullSourcePath, targetPath)))
			}

			// Read the included file and process its includes recursively
			includedContent, err := os.ReadFile(fullSourcePath)
			if err != nil {
				if isOptional {
					continue
				}
				if verbose {
					fmt.Fprintln(os.Stderr, console.FormatWarningMessage(fmt.Sprintf("Could not read include file %s: %v", fullSourcePath, err)))
				}
				return fmt.Errorf("could not read required include file %s: %w", fullSourcePath, err)
			}

			// Extract markdown content from the included file
			markdownContent, err := parser.ExtractMarkdownContent(string(includedContent))
			if err != nil {
				if isOptional {
					continue
				}
				if verbose {
					fmt.Fprintln(os.Stderr, console.FormatWarningMessage(fmt.Sprintf("Could not extract markdown from %s: %v", fullSourcePath, err)))
				}
				return fmt.Errorf("could not extract markdown from required include file %s: %w", fullSourcePath, err)
			}

			seen[fullSourcePath] = struct{}{}

			// Recursively process includes in the included file
			includedDir := filepath.Dir(fullSourcePath)
			if err := collectLocalIncludeDependenciesAtRoot(markdownContent, rootSourceDir, includedDir, dependencies, seen, verbose); err != nil {
				return fmt.Errorf("failed to process includes in %s: %w", fullSourcePath, err)
			}
		}
	}
	return nil
}

// copyIncludeDependenciesFromPackageWithForce copies include dependencies from package filesystem with force option
func copyIncludeDependenciesFromPackageWithForce(dependencies []IncludeDependency, githubWorkflowsDir string, verbose bool, force bool, tracker *FileTracker) error {
	root, err := os.OpenRoot(githubWorkflowsDir)
	if err != nil {
		return fmt.Errorf("failed to open workflow directory %s: %w", githubWorkflowsDir, err)
	}
	defer root.Close()
	return copyIncludeDependenciesFromPackageWithForceAtRoot(dependencies, githubWorkflowsDir, root, verbose, force, tracker)
}

func copyIncludeDependenciesFromPackageWithForceAtRoot(dependencies []IncludeDependency, githubWorkflowsDir string, root *os.Root, verbose bool, force bool, tracker *FileTracker) error {
	packagesLog.Printf("Copying %d include dependencies to %s (force=%t)", len(dependencies), githubWorkflowsDir, force)
	normalizedDependencies := make([]IncludeDependency, len(dependencies))
	for i, dep := range dependencies {
		if dep.TargetPath == "" {
			return fmt.Errorf("invalid include target %q: path must be relative to the workflow directory", dep.TargetPath)
		}
		dep.TargetPath = filepath.Clean(dep.TargetPath)
		if dep.TargetPath == "." || !filepath.IsLocal(dep.TargetPath) {
			return fmt.Errorf("invalid include target %q: path must be relative to the workflow directory", dep.TargetPath)
		}
		targetPath := filepath.Join(githubWorkflowsDir, dep.TargetPath)
		if err := fileutil.ValidatePathWithinBase(githubWorkflowsDir, targetPath); err != nil {
			return fmt.Errorf("invalid include target %q: %w", dep.TargetPath, err)
		}
		normalizedDependencies[i] = dep
	}

	for _, dep := range normalizedDependencies {
		// Create the target path in .github/workflows
		targetPath := filepath.Join(githubWorkflowsDir, dep.TargetPath)

		// Create target directory if it doesn't exist
		targetDir := filepath.Dir(targetPath)
		if err := root.MkdirAll(filepath.Dir(dep.TargetPath), constants.DirPermPublic); err != nil {
			return fmt.Errorf("failed to create directory %s: %w", targetDir, err)
		}

		// Read source content from package
		sourceContent, err := os.ReadFile(dep.SourcePath)
		if err != nil {
			if dep.IsOptional {
				// For optional includes, just show an informational message and skip
				if verbose {
					fmt.Fprintln(os.Stderr, console.FormatInfoMessage(fmt.Sprintf("Optional include file not found: %s (you can create this file to configure the workflow)", dep.TargetPath)))
				}
				continue
			}
			return fmt.Errorf("failed to read required include file %s: %w", dep.SourcePath, err)
		}

		// Check if target file already exists
		info, err := root.Lstat(dep.TargetPath)
		fileExists := err == nil
		if err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("failed to inspect include file %s: %w", targetPath, err)
		}
		if fileExists && info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("failed to inspect include file %s: symlink targets are not allowed", targetPath)
		}
		if fileExists {
			existingContent, err := root.ReadFile(dep.TargetPath)
			if err != nil {
				return fmt.Errorf("failed to read existing include file %s: %w", targetPath, err)
			}
			// File exists, compare contents
			if bytes.Equal(existingContent, sourceContent) {
				// Contents are the same, skip
				if verbose {
					fmt.Fprintln(os.Stderr, console.FormatInfoMessage(fmt.Sprintf("Include file %s already exists with same content, skipping", dep.TargetPath)))
				}
				continue
			}

			// Contents are different
			if !force {
				fmt.Fprintln(os.Stderr, console.FormatInfoMessage(fmt.Sprintf("Include file %s already exists with different content, skipping (use --force to overwrite)", dep.TargetPath)))
				continue
			}

			// Force is enabled, overwrite
			fmt.Fprintln(os.Stderr, console.FormatInfoMessage("Overwriting existing include file: "+dep.TargetPath))
		}

		if tracker != nil {
			if fileExists {
				if err := tracker.TrackModifiedAtRoot(targetPath, root, dep.TargetPath); err != nil {
					return fmt.Errorf("failed to track existing include file %s: %w", targetPath, err)
				}
			} else if err := tracker.TrackCreatedAtRoot(targetPath, dep.TargetPath); err != nil {
				return fmt.Errorf("failed to track new include file %s: %w", targetPath, err)
			}
		}

		// Write through the rooted filesystem so symlinks cannot escape the target directory.
		if err := root.WriteFile(dep.TargetPath, sourceContent, constants.FilePermPublic); err != nil {
			return fmt.Errorf("failed to write include file %s: %w", targetPath, err)
		}

		if verbose {
			fmt.Fprintln(os.Stderr, console.FormatInfoMessage(fmt.Sprintf("Copied include file: %s -> %s", dep.SourcePath, targetPath)))
		}
	}

	return nil
}

// IncludeDependency represents a file dependency from @include directives
type IncludeDependency struct {
	SourcePath string // Path in the source (local)
	TargetPath string // Relative path where it should be copied in .github/workflows
	IsOptional bool   // Whether this is an optional include (@include?)
}

// ExtractWorkflowDescription extracts the description field from workflow content string
func ExtractWorkflowDescription(content string) string {
	result, err := parser.ExtractFrontmatterFromContent(content)
	if err != nil {
		return ""
	}

	if desc, ok := result.Frontmatter["description"]; ok {
		if descStr, ok := desc.(string); ok {
			return descStr
		}
	}

	return ""
}

// ExtractWorkflowEngine extracts the engine field from workflow content string.
// Supports both string format (engine: copilot) and nested format (engine: { id: copilot }).
func ExtractWorkflowEngine(content string) string {
	result, err := parser.ExtractFrontmatterFromContent(content)
	if err != nil {
		return ""
	}

	if engine, ok := result.Frontmatter["engine"]; ok {
		// Handle string format: engine: copilot
		if engineStr, ok := engine.(string); ok {
			packagesLog.Printf("Extracted engine (string format): %s", engineStr)
			return engineStr
		}
		// Handle nested format: engine: { id: copilot }
		if engineMap, ok := engine.(map[string]any); ok {
			if id, ok := engineMap["id"]; ok {
				if idStr, ok := id.(string); ok {
					packagesLog.Printf("Extracted engine (nested format): %s", idStr)
					return idStr
				}
			}
		}
	}

	return ""
}

// ExtractWorkflowPrivateSetting extracts the private field from workflow content string.
// Returns the boolean value and whether the field was explicitly present.
func ExtractWorkflowPrivateSetting(content string) (bool, bool) {
	result, err := parser.ExtractFrontmatterFromContent(content)
	if err != nil {
		return false, false
	}

	if private, ok := result.Frontmatter["private"]; ok {
		if privateBool, ok := private.(bool); ok {
			return privateBool, true
		}
	}

	return false, false
}

// ExtractWorkflowPrivate extracts the private field from workflow content string.
// Returns true if the workflow has private: true in its frontmatter.
func ExtractWorkflowPrivate(content string) bool {
	privateBool, ok := ExtractWorkflowPrivateSetting(content)
	if ok {
		return privateBool
	}
	return false
}

// ExtractWorkflowDescriptionFromFile extracts the description field from a workflow file
func ExtractWorkflowDescriptionFromFile(filePath string) string {
	content, err := os.ReadFile(filePath)
	if err != nil {
		return ""
	}

	return ExtractWorkflowDescription(string(content))
}
