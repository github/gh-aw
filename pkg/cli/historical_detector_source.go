package cli

import (
	"archive/zip"
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/workflow/ghcli"
)

const (
	maxDetectorArtifactBytes      = int64(64 * 1024 * 1024)
	maxDetectorExtractedBytes     = uint64(64 * 1024 * 1024)
	maxDetectorSessionBytes       = int64(64 * 1024 * 1024)
	maxDetectorArtifactEntryCount = 10000
)

type detectorArtifact struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	SizeInBytes int64  `json:"size_in_bytes"`
}

func newDetectorRunSource(dir string, scope parser.GitHubURLComponents, maxBytes int64) detectorRunSource {
	return func(ctx context.Context, run WorkflowRun, grader string) (result graderArtifactResult, reason string, err error) {
		runDir, err := os.MkdirTemp(dir, "run-")
		if err != nil {
			return result, "", err
		}
		defer func() { err = errors.Join(err, os.RemoveAll(runDir)) }()
		artifacts, err := listDetectorArtifacts(ctx, run.DatabaseID, scope)
		if err != nil {
			return result, "", err
		}
		selected := selectDetectorArtifacts(artifacts)
		if len(selected) == 0 {
			prefix, err := detectorArtifactPrefix(ctx, run, scope)
			if err != nil {
				return result, "", err
			}
			if prefix != "" {
				selected = selectDetectorArtifactsWithPrefix(artifacts, prefix)
			}
		}
		if len(selected) == 0 {
			return result, exclusionArtifactUnavailable, nil
		}
		var downloadedBytes int64
		var extractedBytes uint64
		for _, artifact := range selected {
			if artifact.ID <= 0 || artifact.SizeInBytes < 0 {
				return result, "", fmt.Errorf("run %d: invalid detector artifact metadata", run.DatabaseID)
			}
			if artifact.SizeInBytes > maxBytes-downloadedBytes {
				return result, "", fmt.Errorf("run %d: detector artifact download exceeds the %d-byte limit", run.DatabaseID, maxBytes)
			}
			archivePath, size, err := downloadDetectorArtifact(ctx, runDir, artifact.ID, scope, maxBytes-downloadedBytes)
			if err != nil {
				return result, "", fmt.Errorf("run %d: %w", run.DatabaseID, err)
			}
			downloadedBytes += size
			if err := extractDetectorArtifact(archivePath, runDir, detectorArtifactKind(artifact.Name), uint64(maxBytes), &extractedBytes); err != nil {
				_ = os.Remove(archivePath)
				return result, "", fmt.Errorf("run %d: %w", run.DatabaseID, err)
			}
			if err := os.Remove(archivePath); err != nil {
				return result, "", fmt.Errorf("remove detector artifact archive: %w", err)
			}
		}
		return readHistoricalDetectorRun(ctx, runDir, run, grader)
	}
}

func listDetectorArtifacts(ctx context.Context, runID int64, scope parser.GitHubURLComponents) ([]detectorArtifact, error) {
	endpoint := fmt.Sprintf("repos/%s/%s/actions/runs/%d/artifacts", scope.Owner, scope.Repo, runID)
	args := []string{"api", "--paginate", endpoint, "--jq", ".artifacts[] | select(.expired == false) | {id, name, size_in_bytes}"}
	if scope.Host != "" {
		args = append(args, "--hostname", scope.Host)
	}
	output, err := ghcli.ExecGHContext(ctx, args...).Output()
	if err != nil {
		return nil, fmt.Errorf("failed to list available artifacts for run %d: %w", runID, err)
	}
	decoder := json.NewDecoder(bytes.NewReader(output))
	var artifacts []detectorArtifact
	for {
		var artifact detectorArtifact
		if err := decoder.Decode(&artifact); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			return nil, fmt.Errorf("invalid artifact metadata for run %d: %w", runID, err)
		}
		if artifact.ID <= 0 || artifact.Name == "" || artifact.SizeInBytes < 0 {
			return nil, fmt.Errorf("invalid artifact metadata for run %d", runID)
		}
		artifacts = append(artifacts, artifact)
	}
	return artifacts, nil
}

func selectDetectorArtifacts(artifacts []detectorArtifact) []detectorArtifact {
	var selected []detectorArtifact
	for _, name := range []string{constants.UsageArtifactName.String(), constants.GradersArtifactName.String()} {
		for _, artifact := range artifacts {
			if artifact.Name == name {
				selected = append(selected, artifact)
				break
			}
		}
	}
	return selected
}

func selectDetectorArtifactsWithPrefix(artifacts []detectorArtifact, prefix string) []detectorArtifact {
	var selected []detectorArtifact
	for _, suffix := range []string{constants.UsageArtifactName.String(), constants.GradersArtifactName.String()} {
		for _, artifact := range artifacts {
			if artifact.Name == prefix+suffix {
				selected = append(selected, artifact)
				break
			}
		}
	}
	return selected
}

func detectorArtifactPrefix(ctx context.Context, run WorkflowRun, scope parser.GitHubURLComponents) (string, error) {
	if run.Attempt <= 0 {
		return "", nil
	}
	endpoint := fmt.Sprintf("repos/%s/%s/actions/runs/%d/attempts/%d/jobs", scope.Owner, scope.Repo, run.DatabaseID, run.Attempt)
	args := []string{"api", "--paginate", endpoint, "--jq", `.jobs[] | select(.name == "activation") | .id`}
	if scope.Host != "" {
		args = append(args, "--hostname", scope.Host)
	}
	output, err := ghcli.ExecGHContext(ctx, args...).Output()
	if err != nil {
		return "", fmt.Errorf("failed to resolve the detector artifact prefix for run %d: %w", run.DatabaseID, err)
	}
	var activationIDs []int64
	for line := range strings.SplitSeq(strings.TrimSpace(string(output)), "\n") {
		if line == "" {
			continue
		}
		id, err := strconv.ParseInt(line, 10, 64)
		if err != nil || id <= 0 {
			return "", fmt.Errorf("invalid activation job ID for detector run %d", run.DatabaseID)
		}
		activationIDs = append(activationIDs, id)
	}
	if len(activationIDs) != 1 {
		return "", nil
	}
	return fmt.Sprintf("call-%d-", activationIDs[0]), nil
}

type detectorSizeWriter struct {
	writer   io.Writer
	limit    int64
	written  int64
	exceeded bool
}

func (w *detectorSizeWriter) Write(data []byte) (int, error) {
	remaining := w.limit - w.written
	if int64(len(data)) > remaining {
		w.exceeded = true
		n, err := w.writer.Write(data[:max(int64(0), remaining)])
		w.written += int64(n)
		if err != nil {
			return n, err
		}
		return n, errors.New("detector artifact exceeds its compressed-byte limit")
	}
	n, err := w.writer.Write(data)
	w.written += int64(n)
	return n, err
}

func downloadDetectorArtifact(ctx context.Context, dir string, artifactID int64, scope parser.GitHubURLComponents, limit int64) (string, int64, error) {
	file, err := os.CreateTemp(dir, ".detector-artifact-*.zip")
	if err != nil {
		return "", 0, err
	}
	archivePath := file.Name()
	endpoint := fmt.Sprintf("repos/%s/%s/actions/artifacts/%d/zip", scope.Owner, scope.Repo, artifactID)
	args := []string{"api", endpoint}
	if scope.Host != "" {
		args = append(args, "--hostname", scope.Host)
	}
	cmd := ghcli.ExecGHContext(ctx, args...)
	writer := &detectorSizeWriter{writer: file, limit: limit}
	cmd.Stdout = writer
	cmd.Stderr = io.Discard
	err = cmd.Run()
	closeErr := file.Close()
	if writer.exceeded {
		_ = os.Remove(archivePath)
		return "", writer.written, errors.New("detector artifact exceeds its compressed-byte limit")
	}
	if err != nil {
		_ = os.Remove(archivePath)
		return "", writer.written, fmt.Errorf("failed to download detector artifact %d: %w", artifactID, err)
	}
	if closeErr != nil {
		_ = os.Remove(archivePath)
		return "", writer.written, closeErr
	}
	return archivePath, writer.written, nil
}

func detectorArtifactKind(name string) string {
	if strings.HasSuffix(name, constants.GradersArtifactName.String()) {
		return constants.GradersArtifactName.String()
	}
	return constants.UsageArtifactName.String()
}

func extractDetectorArtifact(archivePath, runDir, kind string, extractionLimit uint64, totalExtracted *uint64) error {
	reader, err := zip.OpenReader(archivePath)
	if err != nil {
		return fmt.Errorf("open detector artifact archive: %w", err)
	}
	defer reader.Close()
	if len(reader.File) > maxDetectorArtifactEntryCount {
		return errors.New("detector artifact contains too many entries")
	}
	targets := make(map[string]string)
	for _, file := range reader.File {
		name := path.Clean(file.Name)
		if stripped, ok := strings.CutPrefix(name, "usage/"); ok {
			name = stripped
		}
		switch {
		case kind == constants.UsageArtifactName.String() && name == "aw_session.jsonl":
			targets[name] = filepath.Join("usage", "aw_session.jsonl")
		case kind == constants.UsageArtifactName.String() && name == "graders/grader_results.json":
			targets[name] = filepath.Join("usage", "graders", "grader_results.json")
		case kind == constants.GradersArtifactName.String() && name == "grader_results.json":
			targets[name] = filepath.Join("graders", "grader_results.json")
		case kind == constants.GradersArtifactName.String() && name == "graders/grader_results.json":
			targets[name] = filepath.Join("graders", "grader_results.json")
		}
	}
	seen := make(map[string]struct{}, len(targets))
	for _, file := range reader.File {
		name := path.Clean(file.Name)
		if stripped, ok := strings.CutPrefix(name, "usage/"); ok {
			name = stripped
		}
		destination, wanted := targets[name]
		if !wanted {
			continue
		}
		if _, duplicate := seen[destination]; duplicate {
			return fmt.Errorf("detector artifact contains duplicate result file %q", path.Base(destination))
		}
		seen[destination] = struct{}{}
		totalLimit := min(maxDetectorExtractedBytes, extractionLimit)
		if *totalExtracted > totalLimit {
			return errors.New("detector artifact exceeds its cumulative extracted-byte limit")
		}
		limit := totalLimit - *totalExtracted
		if kind == constants.GradersArtifactName.String() || strings.HasSuffix(destination, "grader_results.json") {
			limit = min(limit, uint64(maxGraderResultsBytes))
		} else {
			limit = min(limit, uint64(maxDetectorSessionBytes))
		}
		if file.UncompressedSize64 > limit {
			return errors.New("detector artifact exceeds its cumulative extracted-byte limit")
		}
		fullPath := filepath.Join(runDir, destination)
		if err := os.MkdirAll(filepath.Dir(fullPath), constants.DirPermOwnerOnly); err != nil {
			return err
		}
		if _, err := extractDetectorArtifactEntry(file, fullPath, limit); err != nil {
			return err
		}
		*totalExtracted += file.UncompressedSize64
	}
	return nil
}

func extractDetectorArtifactEntry(file *zip.File, destination string, limit uint64) (written uint64, err error) {
	source, err := file.Open()
	if err != nil {
		return 0, fmt.Errorf("open detector artifact entry: %w", err)
	}
	defer source.Close()
	output, err := os.OpenFile(destination, os.O_CREATE|os.O_EXCL|os.O_WRONLY, constants.FilePermSensitive)
	if err != nil {
		return 0, err
	}
	defer func() {
		if closeErr := output.Close(); closeErr != nil {
			_ = os.Remove(destination)
			err = errors.Join(err, closeErr)
		}
	}()
	writtenBytes, err := io.Copy(output, io.LimitReader(source, int64(limit)+1))
	if err != nil {
		_ = os.Remove(destination)
		return uint64(writtenBytes), err
	}
	if uint64(writtenBytes) > limit || uint64(writtenBytes) != file.UncompressedSize64 {
		_ = os.Remove(destination)
		return uint64(writtenBytes), errors.New("detector artifact entry exceeds its declared or allowed size")
	}
	return uint64(writtenBytes), nil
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
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if info.Size() > maxDetectorSessionBytes {
		return nil, errors.New("unified session exceeds the 64 MiB detector limit")
	}
	content, err := io.ReadAll(io.LimitReader(f, maxDetectorSessionBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(content)) > maxDetectorSessionBytes {
		return nil, errors.New("unified session exceeds the 64 MiB detector limit")
	}
	if _, err := verifyUnifiedSessionCheckpoint(content); err != nil {
		return nil, fmt.Errorf("invalid unified session checkpoint: %w", err)
	}
	reader := bufio.NewReader(bytes.NewReader(content))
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
		if (match.Implementation.ID == "gh-aw/custom-graders" || match.Implementation.ID == "gh-aw/operational-value") && match.Implementation.Digest == "" {
			return graderArtifactResult{}, "", fmt.Errorf("grader %q lacks the required implementation script digest", grader)
		}
		return *match, "", nil
	default:
		return graderArtifactResult{}, "", fmt.Errorf("grader %q has unsupported status %q", grader, match.Status)
	}
}
