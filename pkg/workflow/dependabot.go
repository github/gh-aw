//go:build !js && !wasm

package workflow

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/github/gh-aw/pkg/console"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/diagnostics"
)

var dependabotLog = logger.New("workflow:dependabot")

const managedDependabotIgnoreComment = "Managed by gh aw compile. Version-locked to the gh-aw compiler; do not bump."

const dependabotConfigRelativePath = ".github/dependabot.yml"

// PackageJSON represents the structure of a package.json file
type PackageJSON struct {
	Comment         string            `json:"_comment,omitempty"`
	Name            string            `json:"name"`
	Private         bool              `json:"private"`
	License         string            `json:"license,omitempty"`
	Dependencies    map[string]string `json:"dependencies,omitempty"`
	DevDependencies map[string]string `json:"devDependencies,omitempty"`
}

// DependabotConfig represents the structure of .github/dependabot.yml
type DependabotConfig struct {
	Version int                     `yaml:"version"`
	Updates []DependabotUpdateEntry `yaml:"updates"`
	Extra   map[string]any          `yaml:",inline"`
}

// DependabotUpdateEntry represents a single update configuration in dependabot.yml
type DependabotUpdateEntry struct {
	PackageEcosystem string `yaml:"package-ecosystem"`
	Directory        string `yaml:"directory"`
	PullRequestLimit *int   `yaml:"open-pull-requests-limit,omitempty"`
	Schedule         struct {
		Interval string         `yaml:"interval"`
		Extra    map[string]any `yaml:",inline"`
	} `yaml:"schedule"`
	Extra map[string]any `yaml:",inline"`
}

// NpmDependency represents a parsed npm package with version
type NpmDependency struct {
	Name    string
	Version string // semver range or specific version
}

// PipDependency represents a parsed pip package with version
type PipDependency struct {
	Name    string
	Version string // version specifier (e.g., ==1.0.0, >=2.0.0)
}

// GoDependency represents a parsed Go package
type GoDependency struct {
	Path    string // import path (e.g., github.com/user/repo)
	Version string // version or pseudo-version
}

type manifestWriter struct {
	verbose     bool
	fileTracker FileCreationTracker
	strict      bool
	report      *diagnostics.Reporter
}

// GenerateDependabotManifests generates manifest files and dependabot.yml for detected dependencies
func (c *Compiler) GenerateDependabotManifests(ctx context.Context, workflowDataList []*WorkflowData, workflowDir string, forceOverwrite bool) error {
	writer := manifestWriter{verbose: c.verbose, fileTracker: c.fileTracker, strict: c.effectiveStrictMode(), report: &c.report}
	dependabotLog.Print("Starting Dependabot manifest generation")

	// Track which ecosystems have dependencies
	ecosystems := make(map[string]struct {
	})

	if added, err := writer.generateNpmManifests(ctx, c.collectNpmDependencies(workflowDataList), workflowDir, forceOverwrite); err != nil {
		return err
	} else if added {
		ecosystems["npm"] = struct{}{}
	}

	if added, err := writer.generatePipManifests(c.collectPipDependencies(workflowDataList), workflowDir, forceOverwrite); err != nil {
		return err
	} else if added {
		ecosystems["pip"] = struct{}{}
	}

	if added, err := writer.generateGoManifests(c.collectGoDependencies(workflowDataList), workflowDir, forceOverwrite); err != nil {
		return err
	} else if added {
		ecosystems["gomod"] = struct{}{}
	}

	configDir := filepath.Dir(workflowDir)
	sdkDirectories, err := writer.generateCopilotSDKNpmInventories(c.engineBinding, workflowDataList, configDir)
	if err != nil {
		return err
	}

	// If no dependencies found at all, skip
	if len(ecosystems) == 0 && len(sdkDirectories) == 0 {
		dependabotLog.Print("No dependencies found, skipping manifest generation")
		if c.verbose {
			fmt.Fprintln(os.Stderr, console.FormatInfoMessage("No dependencies detected in workflows, skipping Dependabot manifest generation"))
		}
		return nil
	}

	// Generate dependabot.yml with all detected ecosystems
	dependabotPath := filepath.Join(configDir, "dependabot.yml")
	if err := writer.generateDependabotConfig(dependabotPath, ecosystems, forceOverwrite, sdkDirectories...); err != nil {
		if err := writer.handleManifestGenerationError("dependabot.yml", err); err != nil {
			return err
		}
	}

	if c.verbose {
		fmt.Fprintln(os.Stderr, console.FormatSuccessMessage("Successfully generated Dependabot manifests"))
	}

	return nil
}

// handleManifestGenerationError reports a manifest generation failure, returning an error in
// strict mode or recording a warning and returning nil otherwise.
func (c manifestWriter) handleManifestGenerationError(manifestName string, err error) error {
	if c.strict {
		return fmt.Errorf("failed to generate %s: %w", manifestName, err)
	}
	c.report.IncrementWarningCount()
	fmt.Fprintln(os.Stderr, console.FormatWarningMessage(fmt.Sprintf("Failed to generate %s: %v", manifestName, err)))
	return nil
}
