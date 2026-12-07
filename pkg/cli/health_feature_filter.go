package cli

import (
	"encoding/base64"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/parser"
)

const (
	healthWorkflowSourceMaxBytes       = 1 << 20
	healthWorkflowSourcesMaxTotalBytes = 16 << 20
)

// healthFeatureFilter matches workflows whose source frontmatter declares
// features.<Name>, optionally with a specific Value.
type healthFeatureFilter struct {
	Name     string
	Value    string
	HasValue bool
}

func parseHealthFeatureFilters(specs []string) ([]healthFeatureFilter, error) {
	filters := make([]healthFeatureFilter, 0, len(specs))
	for _, spec := range specs {
		name, value, hasValue := strings.Cut(strings.TrimSpace(spec), "=")
		name, value = strings.TrimSpace(name), strings.TrimSpace(value)
		if name == "" || (hasValue && value == "") {
			return nil, fmt.Errorf("invalid --feature %q: use NAME or NAME=VALUE (e.g. system-prompt=lazy)", spec)
		}
		filters = append(filters, healthFeatureFilter{Name: name, Value: value, HasValue: hasValue})
	}
	return filters, nil
}

func normalizeHealthFeatureSpecs(specs []string) []string {
	normalized := make([]string, 0, len(specs))
	for _, spec := range specs {
		name, value, hasValue := strings.Cut(strings.TrimSpace(spec), "=")
		spec = strings.TrimSpace(name)
		if hasValue {
			spec += "=" + strings.TrimSpace(value)
		}
		normalized = append(normalized, spec)
	}
	slices.Sort(normalized)
	return slices.Compact(normalized)
}

func healthFeaturesMatch(frontmatter map[string]any, filters []healthFeatureFilter) bool {
	features, _ := frontmatter["features"].(map[string]any)
	for _, filter := range filters {
		value, exists := features[filter.Name]
		if !exists || value == nil {
			return false
		}
		if enabled, isBool := value.(bool); isBool && !enabled && !filter.HasValue {
			return false
		}
		if filter.HasValue && fmt.Sprint(value) != filter.Value {
			return false
		}
	}
	return true
}

func healthWorkflowSourcePath(lockPath string) string {
	return strings.TrimSuffix(lockPath, ".lock.yml") + ".md"
}

// readHealthWorkflowSource reads a bounded workflow Markdown blob. Source
// responses are transient projections and are removed from the checkpoint cache.
func readHealthWorkflowSource(blobSHA string, maxBytes int, collection *HealthCollection) ([]byte, error) {
	if collection.localGit != nil {
		if out, err := collection.localGit.blob(blobSHA); err == nil {
			collection.LocalRevisionReads++
			if len(out) > maxBytes {
				return nil, fmt.Errorf("workflow source blob %s exceeds the %d-byte feature-filter limit", blobSHA, maxBytes)
			}
			return out, nil
		}
	}
	endpoint := path.Join(healthRepositoryEndpoint(collection.repoOverride), "git/blobs", blobSHA)
	cacheKey := endpoint + "\x00--jq\x00.content"
	out, err := healthAPI(collection, endpoint, "--jq", ".content")
	collection.RevisionLookups++
	delete(collection.fleetResponses, cacheKey)
	if err != nil {
		return nil, err
	}
	maxEncodedBytes := base64.StdEncoding.EncodedLen(maxBytes) + 2
	if len(out) > maxEncodedBytes {
		return nil, fmt.Errorf("workflow source blob %s exceeds the %d-byte feature-filter limit", blobSHA, maxBytes)
	}
	encoded := strings.Map(func(r rune) rune {
		if r == '\n' || r == '\r' || r == ' ' {
			return -1
		}
		return r
	}, string(out))
	content, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return nil, fmt.Errorf("invalid workflow source blob %s: %w", blobSHA, err)
	}
	if len(content) > maxBytes {
		return nil, fmt.Errorf("workflow source blob %s exceeds the %d-byte feature-filter limit", blobSHA, maxBytes)
	}
	return content, nil
}

// applyHealthFleetFeatureFilter removes registered workflows whose pinned
// default-branch source does not declare the requested features.
func applyHealthFleetFeatureFilter(state *healthFleetState, collection *HealthCollection) error {
	if len(state.Features) == 0 {
		return nil
	}
	filters, err := parseHealthFeatureFilters(state.Features)
	if err != nil {
		return err
	}
	featureMatches := make(map[string]bool, len(state.FeatureMatches))
	for workflowPath, matched := range state.FeatureMatches {
		featureMatches[workflowPath] = matched
	}
	snapshot := healthWorkflowFiles(state.Scope.Branch, collection)
	if snapshot.err != nil {
		return snapshot.err
	}
	sourceSizes := make(map[string]int64)
	var totalSourceBytes int64
	for _, w := range state.Workflows {
		if _, checked := featureMatches[w.Path]; checked {
			continue
		}
		sourcePath := healthWorkflowSourcePath(w.Path)
		blobSHA := snapshot.files[sourcePath]
		if blobSHA == "" {
			continue
		}
		size, known := snapshot.sizes[sourcePath]
		if !known && collection.localGit != nil {
			var err error
			size, err = collection.localGit.blobSize(blobSHA)
			if err != nil {
				return fmt.Errorf("cannot determine workflow source size for %q: %w", w.Path, err)
			}
			known = true
		}
		if !known {
			return fmt.Errorf("workflow source size is unavailable for %q", w.Path)
		}
		if size > healthWorkflowSourceMaxBytes {
			return fmt.Errorf("workflow source %q exceeds the %d-byte feature-filter limit", w.Path, healthWorkflowSourceMaxBytes)
		}
		totalSourceBytes += size
		if totalSourceBytes > healthWorkflowSourcesMaxTotalBytes {
			return fmt.Errorf("workflow sources exceed the %d-byte feature-filter limit", healthWorkflowSourcesMaxTotalBytes)
		}
		sourceSizes[w.Path] = size
	}
	filtered := make([]GitHubWorkflow, 0, len(state.Workflows))
	excluded := make([]string, 0)
	for _, w := range state.Workflows {
		matched, checked := featureMatches[w.Path]
		if !checked {
			matched = false
			if blobSHA := snapshot.files[healthWorkflowSourcePath(w.Path)]; blobSHA != "" {
				content, err := readHealthWorkflowSource(blobSHA, int(sourceSizes[w.Path]), collection)
				if err != nil {
					return err
				}
				result, err := parser.ExtractFrontmatterFromContent(string(content))
				if err != nil {
					return fmt.Errorf("cannot parse workflow source frontmatter for %q: %w", w.Path, err)
				}
				matched = healthFeaturesMatch(result.Frontmatter, filters)
			}
			featureMatches[w.Path] = matched
		}
		if !matched {
			excluded = append(excluded, w.Path)
			continue
		}
		filtered = append(filtered, w)
	}
	for _, workflowPath := range excluded {
		delete(state.Verified, workflowPath)
	}
	state.FeatureMatches = featureMatches
	state.Workflows = filtered
	collection.workflows = state.Workflows
	return nil
}

func healthFeatureExcludedCount(state *healthFleetState) int {
	excluded := 0
	for _, matched := range state.FeatureMatches {
		if !matched {
			excluded++
		}
	}
	return excluded
}

func validateHealthFeatureCheckpoint(saved, requested []string, requestedSet bool) error {
	if requestedSet && !slices.Equal(saved, requested) {
		return errors.New("health checkpoint feature filter does not match; omit --feature to resume")
	}
	return nil
}
