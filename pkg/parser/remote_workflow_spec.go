//go:build !js && !wasm

package parser

import (
	"fmt"
	"os"
	"sync"

	"github.com/github/gh-aw/pkg/gitutil"
)

// downloadIncludeFromWorkflowSpec downloads an include file from GitHub using workflowspec.
// It first checks the cache, and only downloads if not cached.
func downloadIncludeFromWorkflowSpec(spec string, cache *ImportCache) (string, error) {
	remoteLog.Printf("Downloading from workflowspec: %s", spec)
	host, owner, repo, filePath, ref, err := parseWorkflowSpecParts(spec)
	if err != nil {
		return "", err
	}
	remoteLog.Printf("Parsed workflowspec: host=%s, owner=%s, repo=%s, file=%s, ref=%s", host, owner, repo, filePath, ref)

	if cache != nil && cache.readOnly {
		if !gitutil.IsValidFullSHACaseInsensitive(ref) {
			return "", fmt.Errorf("remote import %s is not pinned to a commit SHA; offline imports require a cached pinned import", spec)
		}
		if cachedPath, found := cache.Get(owner, repo, filePath, ref); found {
			remoteLog.Printf("Using cached import: %s/%s/%s@%s (SHA: %s)", owner, repo, filePath, ref, ref)
			return cachedPath, nil
		}
		return "", fmt.Errorf("remote import %s is not cached; populate the import cache with a trusted compile before using --read-only", spec)
	}
	ctx := cache.Context()
	if err := ctx.Err(); err != nil {
		return "", err
	}
	var sha string
	if cache != nil {
		sha, err = resolveRefToSHA(ctx, owner, repo, ref, host)
		if cancelErr := ctx.Err(); cancelErr != nil {
			return "", cancelErr
		}
		if err != nil {
			remoteLog.Printf("Failed to resolve ref to SHA, will skip cache: %v", err)
			sha = ""
		}
		if cache.requireStablePaths && sha == "" {
			return "", fmt.Errorf("cannot resolve remote import %s to a stable commit", spec)
		}
	}
	if sha != "" {
		if cachedPath, found := cache.Get(owner, repo, filePath, sha); found {
			remoteLog.Printf("Using cached import: %s/%s/%s@%s (SHA: %s)", owner, repo, filePath, ref, sha)
			return cachedPath, nil
		}
		// The branch or tag may move between cache lookup and download.
		ref = sha
	}

	remoteLog.Printf("Fetching file from GitHub: %s/%s/%s@%s", owner, repo, filePath, ref)
	content, err := DownloadFileFromGitHubForHost(ctx, owner, repo, filePath, ref, host)
	if cancelErr := ctx.Err(); cancelErr != nil {
		return "", cancelErr
	}
	if err != nil {
		return "", fmt.Errorf("failed to download include from %s: %w", spec, err)
	}
	remoteLog.Printf("Successfully downloaded file: size=%d bytes", len(content))

	if sha != "" {
		cachedPath, err := publishDownloadedInclude(cache, owner, repo, filePath, sha, content)
		if err != nil {
			if cache.requireStablePaths {
				return "", fmt.Errorf("cannot cache remote import %s: %w", spec, err)
			}
			remoteLog.Printf("Failed to cache import: %v", err)
		} else {
			remoteLog.Printf("Successfully cached download at: %s", cachedPath)
			return cachedPath, nil
		}
	}
	return writeDownloadedIncludeToTempFile(content)
}

var includePublishMu sync.Mutex

// Downloads run in parallel. Recheck before publishing so a late download
// never replaces a commit-pinned file that another worker is opening.
func publishDownloadedInclude(cache *ImportCache, owner, repo, path, sha string, content []byte) (string, error) {
	includePublishMu.Lock()
	defer includePublishMu.Unlock()
	if cached, ok := cache.Get(owner, repo, path, sha); ok {
		return cached, nil
	}
	return cache.Set(owner, repo, path, sha, content)
}

func writeDownloadedIncludeToTempFile(content []byte) (string, error) {
	tempFile, err := os.CreateTemp("", "gh-aw-include-*.md")
	if err != nil {
		return "", fmt.Errorf("failed to create temp file: %w", err)
	}
	cleanupOnError := true
	fileClosed := false
	defer func() {
		if cleanupOnError {
			if !fileClosed {
				if closeErr := tempFile.Close(); closeErr != nil {
					remoteLog.Printf("Warning: failed to close temp file during deferred cleanup: %v", closeErr)
				}
			}
			if rmErr := os.Remove(tempFile.Name()); rmErr != nil && !os.IsNotExist(rmErr) {
				remoteLog.Printf("Warning: failed to remove temp file %s: %v", tempFile.Name(), rmErr)
			}
		}
	}()
	if _, err := tempFile.Write(content); err != nil {
		if closeErr := tempFile.Close(); closeErr != nil {
			remoteLog.Printf("Warning: failed to close temp file during cleanup: %v", closeErr)
		}
		fileClosed = true
		return "", fmt.Errorf("failed to write temp file: %w", err)
	}
	if err := tempFile.Close(); err != nil {
		fileClosed = true
		return "", fmt.Errorf("failed to close temp file: %w", err)
	}
	cleanupOnError = false
	fileClosed = true
	return tempFile.Name(), nil
}
