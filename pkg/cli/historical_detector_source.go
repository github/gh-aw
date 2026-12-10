package cli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/parser"
)

func newDetectorRunSource(dir string, scope parser.GitHubURLComponents, verbose bool) detectorRunSource {
	return func(ctx context.Context, run WorkflowRun, grader string) (result graderArtifactResult, reason string, err error) {
		runDir, err := os.MkdirTemp(dir, "run-")
		if err != nil {
			return result, "", err
		}
		defer func() { err = errors.Join(err, os.RemoveAll(runDir)) }()
		names, err := listAvailableRunArtifactNames(ctx, run.DatabaseID, scope.Owner, scope.Repo, scope.Host, verbose)
		if err != nil {
			return result, "", err
		}
		selected := make([]string, 0, 2)
		for _, name := range []string{constants.UsageArtifactName.String(), constants.GradersArtifactName.String()} {
			if slices.Contains(names, name) {
				selected = append(selected, name)
			}
		}
		if len(selected) == 0 {
			return result, exclusionArtifactUnavailable, nil
		}
		if err := downloadArtifactsByName(ctx, downloadArtifactsOptions{
			runID: run.DatabaseID, outputDir: runDir, owner: scope.Owner, repo: scope.Repo, hostname: scope.Host,
			verbose: verbose, failOnDownloadError: true,
		}, selected); err != nil {
			return result, "", err
		}
		return readHistoricalDetectorRun(ctx, runDir, run, grader)
	}
}

func readHistoricalDetectorRun(ctx context.Context, dir string, run WorkflowRun, grader string) (graderArtifactResult, string, error) {
	filename := constants.GraderResultsFilename.String()
	unverified := false
	for _, path := range []string{filepath.Join(dir, "graders", filename), filepath.Join(dir, "usage", "graders", filename)} {
		doc, err := readDetectorArtifact(path)
		if err != nil {
			return graderArtifactResult{}, "", err
		}
		if doc != nil {
			if detectorRunMatches(doc.Run, run) {
				return selectDetectorResult(doc, grader)
			}
			unverified = true
		}
	}
	path := filepath.Join(dir, "usage", "aw_session.jsonl")
	doc, err := readDetectorSession(ctx, path)
	if err != nil {
		return graderArtifactResult{}, "", err
	}
	if doc == nil {
		if unverified {
			return graderArtifactResult{}, "unverified_run_attempt", nil
		}
		return graderArtifactResult{}, exclusionArtifactUnavailable, nil
	}
	if !detectorRunMatches(doc.Run, run) {
		return graderArtifactResult{}, "unverified_run_attempt", nil
	}
	return selectDetectorResult(doc, grader)
}

func detectorRunMatches(id graderArtifactRun, run WorkflowRun) bool {
	return run.Attempt > 0 && id.Attempt == run.Attempt && id.ID == strconv.FormatInt(run.DatabaseID, 10)
}

func openDetectorSource(path string) (*os.File, error) {
	if err := validateSubagentSessionSource(path); err != nil {
		return nil, err
	}
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("detector source is not a regular file: %s", filepath.Base(path))
	}
	return os.Open(path)
}

func decodeDetectorArtifact(raw []byte) (*graderResultsArtifact, error) {
	var doc graderResultsArtifact
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("invalid recorded grader results: %w", err)
	}
	if doc.Version != 2 || doc.Results == nil {
		return nil, errors.New("detector requires full schema-v2 grader results")
	}
	return &doc, nil
}

func readDetectorArtifact(path string) (doc *graderResultsArtifact, err error) {
	f, err := openDetectorSource(path)
	if err != nil || f == nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	raw, err := io.ReadAll(io.LimitReader(f, maxGraderResultsBytes+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > maxGraderResultsBytes {
		return nil, errors.New("recorded grader results exceed the size limit")
	}
	return decodeDetectorArtifact(raw)
}

func readDetectorSession(ctx context.Context, path string) (doc *graderResultsArtifact, err error) {
	f, err := openDetectorSource(path)
	if err != nil || f == nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	reader := bufio.NewReader(f)
	header := false
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		raw, oversized, readErr := readUnifiedSessionLine(reader)
		if oversized {
			return nil, errors.New("oversized unified session record")
		}
		if len(bytes.TrimSpace(raw)) != 0 {
			var event unifiedDetectionEvent
			if err := json.Unmarshal(raw, &event); err != nil {
				return nil, fmt.Errorf("invalid unified session event: %w", err)
			}
			if !header {
				if err := validateUnifiedDetectionHeader(event); err != nil {
					return nil, err
				}
				header = true
			} else if event.Type == "grader.result" && event.Provenance.Component == "grader" && event.Provenance.Phase == "conclusion" {
				if doc != nil {
					return nil, errors.New("unified session contains multiple conclusion grader results")
				}
				doc, err = decodeDetectorArtifact(event.Data)
				if err != nil {
					return nil, err
				}
			}
		}
		if errors.Is(readErr, io.EOF) {
			break
		}
		if readErr != nil {
			return nil, readErr
		}
	}
	if !header {
		return nil, errors.New("unified session is missing its format header")
	}
	return doc, nil
}

func selectDetectorResult(doc *graderResultsArtifact, grader string) (graderArtifactResult, string, error) {
	var match *graderArtifactResult
	for i := range doc.Results {
		entry := &doc.Results[i]
		if entry.ID != grader {
			continue
		}
		if match != nil {
			return graderArtifactResult{}, "", fmt.Errorf("duplicate result for grader %q", grader)
		}
		match = entry
	}
	if match == nil {
		return graderArtifactResult{}, exclusionGraderMissing, nil
	}
	switch match.Status {
	case "observed":
		return graderArtifactResult{}, exclusionGraderObserved, nil
	case "unavailable":
		return graderArtifactResult{}, exclusionGraderUnavailable, nil
	case "error":
		return graderArtifactResult{}, exclusionGraderFailed, nil
	case "pass", "fail":
		var value *float64
		if err := json.Unmarshal(match.Value, &value); err != nil || value == nil || math.IsInf(*value, 0) || math.IsNaN(*value) {
			return graderArtifactResult{}, exclusionInvalidValue, nil
		}
		if match.Implementation.ID == "" || match.Implementation.Version < 1 {
			return graderArtifactResult{}, "", fmt.Errorf("grader %q lacks implementation identity", grader)
		}
		return *match, "", nil
	default:
		return graderArtifactResult{}, "", fmt.Errorf("grader %q has unsupported status %q", grader, match.Status)
	}
}
