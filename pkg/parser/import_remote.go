// Package parser provides functions for parsing and processing workflow markdown files.
// import_remote.go handles remote import origin tracking and queue item types for
// resolving imports fetched from remote GitHub repositories via the workflowspec format.
package parser

import (
	"errors"
	"fmt"
	"path"
	"strings"

	"github.com/github/gh-aw/pkg/gitutil"
	"github.com/github/gh-aw/pkg/logger"
)

var importRemoteLog = logger.New("parser:import_remote")

func parseWorkflowSpecParts(spec string) (string, string, string, string, string, error) {
	cleanSpec, _, _ := strings.Cut(spec, "#")
	pathPart, ref, hasRef := strings.Cut(cleanSpec, "@")
	if !hasRef {
		ref = "main"
	}
	if err := gitutil.ValidateGitRef(ref); err != nil {
		return "", "", "", "", "", fmt.Errorf("invalid workflowspec ref: %w", err)
	}
	first, remaining, hasSlash := strings.Cut(pathPart, "/")
	if !hasSlash {
		return "", "", "", "", "", errors.New("invalid workflowspec: must be owner/repo/path[@ref]")
	}
	second, remaining, hasSlash := strings.Cut(remaining, "/")
	if !hasSlash {
		return "", "", "", "", "", errors.New("invalid workflowspec: must be owner/repo/path[@ref]")
	}
	third, filePath, hasPath := strings.Cut(remaining, "/")
	if hasPath && strings.Contains(first, ".") {
		host, owner, repo := first, second, third
		if !IsGitHubHost(host) {
			return "", "", "", "", "", fmt.Errorf("invalid workflowspec host %q — expected a GitHub host: 'github.com', 'raw.githubusercontent.com', '*.ghe.com' or '*.github.com' (for example: 'github.com/owner/repo/workflows/ci.md@main')", host)
		}
		if !IsValidGitHubIdentifier(owner) || !IsValidGitHubRepositoryName(repo) {
			return "", "", "", "", "", fmt.Errorf("invalid workflowspec repository '%s/%s' — expected 'host/owner/repo/path[@ref]' format (for example: 'github.com/github/gh-aw/workflows/ci.md@main')", owner, repo)
		}
		if host == "raw.githubusercontent.com" {
			host = "github.com"
		}
		if err := gitutil.ValidateGitPath(filePath); err != nil {
			return "", "", "", "", "", fmt.Errorf("invalid workflowspec path: %w", err)
		}
		return host, owner, repo, filePath, ref, nil
	}
	if err := gitutil.ValidateGitPath(remaining); err != nil {
		return "", "", "", "", "", fmt.Errorf("invalid workflowspec path: %w", err)
	}
	return "", first, second, remaining, ref, nil
}

// remoteImportOrigin tracks the remote repository context for an imported file.
// When a file is fetched from a remote GitHub repository via workflowspec,
// its nested relative imports must be resolved against the same remote repo.
type remoteImportOrigin struct {
	Host     string // Explicit GitHub host, or empty for the configured default host
	Owner    string // Repository owner (e.g., "elastic")
	Repo     string // Repository name (e.g., "ai-github-actions")
	Ref      string // Git ref - branch, tag, or SHA (e.g., "main", "v1.0.0", "abc123...")
	BasePath string // Base directory path within the repo (e.g., "gh-agent-workflows" for gh-agent-workflows/gh-aw-workflows/file.md)
}

// importQueueItem represents a file to be imported with its context
type importQueueItem struct {
	importPath   string              // Original import path (e.g., "file.md" or "file.md#Section")
	fullPath     string              // Resolved absolute file path
	sectionName  string              // Optional section name (from file.md#Section syntax)
	baseDir      string              // Base directory for resolving nested imports
	inputs       map[string]any      // Optional input values from parent import
	remoteOrigin *remoteImportOrigin // Remote origin context (non-nil when imported from a remote repo)
	content      []byte              // Cached file content for dependency-ordered field merging
	frontmatter  map[string]any      // Parsed frontmatter after input substitution
	priority     int                 // Declaration-order priority of the top-level sibling branch that discovered this import
}

// parseRemoteOrigin extracts the remote origin (owner, repo, ref, basePath) from a workflowspec path.
// Returns nil, nil if the path is not a valid workflowspec.
// Format: owner/repo/path[@ref] where ref defaults to "main" if not specified.
// BasePath is derived from the parent workflowspec path and used for resolving nested relative imports.
// For example, "elastic/ai-github-actions/gh-agent-workflows/gh-aw-workflows/file.md@main"
// produces BasePath="gh-agent-workflows" so nested imports resolve relative to that directory.
func parseRemoteOrigin(spec string) (*remoteImportOrigin, error) {
	importRemoteLog.Printf("Parsing remote import origin from spec: %q", spec)
	// Remove section reference if present
	cleanSpec := spec
	if before, _, ok := strings.Cut(spec, "#"); ok {
		cleanSpec = before
	}

	pathPart, _, _ := strings.Cut(cleanSpec, "@")
	slashParts := strings.Split(pathPart, "/")
	if len(slashParts) < 3 {
		// Preserve ref validation even for paths that are not workflowspecs.
		_, ref, hasRef := strings.Cut(cleanSpec, "@")
		if hasRef {
			if err := gitutil.ValidateGitRef(ref); err != nil {
				return nil, err
			}
		}
		importRemoteLog.Printf("Spec %q has fewer than 3 path components; not a valid workflowspec", spec)
		return nil, nil
	}
	host, owner, repo, filePath, ref, err := parseWorkflowSpecParts(cleanSpec)
	if err != nil {
		return nil, err
	}
	basePath := path.Dir(filePath)
	if basePath == "." {
		basePath = ""
	}
	return &remoteImportOrigin{
		Host:     host,
		Owner:    owner,
		Repo:     repo,
		Ref:      ref,
		BasePath: basePath,
	}, nil
}
