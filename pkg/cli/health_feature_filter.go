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
		if filter.HasValue && fmt.Sprint(value) != filter.Value {
			return false
		}
	}
	return true
}

func healthWorkflowSourcePath(lockPath string) string {
	return strings.TrimSuffix(lockPath, ".lock.yml") + ".md"
}

// readHealthWorkflowSource reads a workflow Markdown blob. The raw base64
// projection keeps responses distinguishable from lock headers in checkpoints.
func readHealthWorkflowSource(blobSHA string, collection *HealthCollection) ([]byte, error) {
	if collection.localGit != nil {
		if out, err := collection.localGit.blob(blobSHA); err == nil {
			collection.LocalRevisionReads++
			return out, nil
		}
	}
	endpoint := path.Join(healthRepositoryEndpoint(collection.repoOverride), "git/blobs", blobSHA)
	out, err := healthAPI(collection, endpoint, "--jq", ".content")
	collection.RevisionLookups++
	if err != nil {
		return nil, err
	}
	encoded := strings.Map(func(r rune) rune {
		if r == '\n' || r == '\r' || r == ' ' {
			return -1
		}
		return r
	}, string(out))
	content, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		delete(collection.fleetResponses, endpoint+"\x00--jq\x00.content")
		return nil, fmt.Errorf("invalid workflow source blob %s: %w", blobSHA, err)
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
	if state.FeatureMatches == nil {
		state.FeatureMatches = make(map[string]bool)
	}
	snapshot := healthWorkflowFiles(state.Scope.Branch, collection)
	if snapshot.err != nil {
		return snapshot.err
	}
	var filterErr error
	state.Workflows = slices.DeleteFunc(state.Workflows, func(w GitHubWorkflow) bool {
		if filterErr != nil {
			return false
		}
		if matched, checked := state.FeatureMatches[w.Path]; checked {
			return !matched
		}
		matched := false
		if blobSHA := snapshot.files[healthWorkflowSourcePath(w.Path)]; blobSHA != "" {
			content, err := readHealthWorkflowSource(blobSHA, collection)
			if err != nil {
				filterErr = err
				return false
			}
			result, err := parser.ExtractFrontmatterFromContent(string(content))
			if err != nil {
				healthLog.Printf("Workflow source frontmatter unavailable for %q: %v", w.Path, err)
			} else {
				matched = healthFeaturesMatch(result.Frontmatter, filters)
			}
		}
		state.FeatureMatches[w.Path] = matched
		if !matched {
			delete(state.Verified, w.Path)
		}
		return !matched
	})
	if filterErr != nil {
		return filterErr
	}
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
