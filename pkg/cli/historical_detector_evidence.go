package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
)

// Full manifests may retain the grader's non-executable configuration. Do not
// publish configuration values or infer an identity for absent metadata.
func historicalGraderConfig(data []byte, grader string) (string, error) {
	var manifest struct {
		Version int `json:"version"`
		Graders []struct {
			ID     string          `json:"id"`
			Config json.RawMessage `json:"config"`
		} `json:"graders"`
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		return "", fmt.Errorf("invalid grader manifest: %w", err)
	}
	if manifest.Version != 1 && manifest.Version != 2 {
		return "", fmt.Errorf("unsupported grader manifest schema version %d", manifest.Version)
	}
	found := false
	var digest string
	for _, entry := range manifest.Graders {
		if entry.ID != grader {
			continue
		}
		if found {
			return "", fmt.Errorf("multiple definitions of grader %q", grader)
		}
		found = true
		if len(entry.Config) == 0 {
			continue
		}
		var config map[string]any
		decoder := json.NewDecoder(bytes.NewReader(entry.Config))
		decoder.UseNumber()
		if err := decoder.Decode(&config); err != nil {
			return "", fmt.Errorf("invalid recorded config for %q: %w", grader, err)
		}
		canonical, err := json.Marshal(config)
		if err != nil {
			return "", err
		}
		digest = regradeDigest(canonical)
	}
	return digest, nil
}

func decodeHistoricalGrades(data []byte, grader string, session bool, s *historicalSample) error {
	var artifact struct {
		Version int               `json:"version"`
		Run     graderArtifactRun `json:"run"`
		Context struct {
			Experiments map[string]string `json:"experiments"`
		} `json:"context"`
		Results []struct {
			graderArtifactResult
			Score   json.RawMessage `json:"score"`
			Passed  *bool           `json:"passed"`
			Unit    string          `json:"unit"`
			Metrics []struct {
				ID string `json:"id"`
			} `json:"metrics"`
		} `json:"results"`
	}
	if err := json.Unmarshal(data, &artifact); err != nil {
		return fmt.Errorf("invalid grader results: %w", err)
	}
	if artifact.Version != 1 && artifact.Version != 2 {
		return fmt.Errorf("unsupported grader result schema version %d", artifact.Version)
	}
	if artifact.Run.ID != "" && artifact.Run.ID != strconv.FormatInt(s.ID, 10) ||
		artifact.Run.Attempt != s.Attempt && !(artifact.Run.Attempt == 0 && s.Attempt == 1) {
		return errors.New("grader results do not match the selected run and attempt")
	}
	if artifact.Results == nil {
		if session {
			// Compact UAS notifications may retain aggregate counts but no grades.
			return nil
		}
		return errors.New("grader artifact is missing its results array")
	}
	for _, r := range artifact.Results {
		if r.ID != grader {
			continue
		}
		if s.metric != nil {
			return fmt.Errorf("grader %q has multiple results in this run", grader)
		}
		s.metric = &detectorMetric{SchemaVersion: artifact.Version, Implementation: r.Implementation, Unit: r.Unit, Observed: r.Status == "observed"}
		if len(r.Metrics) > 0 {
			s.metric.PrimaryMetric = r.Metrics[0].ID
		}
		s.experiments = artifact.Context.Experiments
		if artifact.Version == 1 && len(r.Value) == 0 {
			r.Value = r.Score
		}
		if artifact.Version == 1 && r.Status == "" && r.Passed != nil {
			if *r.Passed {
				r.Status = "pass"
			} else {
				r.Status = "fail"
			}
		}
		if len(r.Value) > 0 {
			if err := json.Unmarshal(r.Value, &s.value); err != nil {
				return fmt.Errorf("grader %q requires a finite numeric value or null: %w", grader, err)
			}
		}
		switch r.Status {
		case "pass", "fail", "observed":
			if s.value == nil {
				return fmt.Errorf("grader %q with status %q has no numeric value", grader, r.Status)
			}
		case "error", "unavailable":
			if s.value != nil {
				return fmt.Errorf("grader %q with status %q has a numeric value", grader, r.Status)
			}
		default:
			return fmt.Errorf("grader %q has unknown status %q", grader, r.Status)
		}
	}
	return nil
}

func readHistoricalSession(dir string, run WorkflowRun, grader string, s *historicalSample) error {
	path, err := findRegradeSessionPath(dir)
	if err != nil || path == "" {
		return err
	}
	data, err := regradeReadEvidence(path, maxAuditSearchSessionBytes)
	if err != nil {
		return err
	}
	if _, err := verifyUnifiedSessionCheckpoint(data); err != nil {
		return err
	}
	rel, err := filepath.Rel(dir, path)
	if err != nil {
		return err
	}
	header := false
	var configDigest string
	lineNo := 0
	for line := range bytes.SplitSeq(data, []byte("\n")) {
		lineNo++
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		var event unifiedDetectionEvent
		if err := json.Unmarshal(line, &event); err != nil {
			return fmt.Errorf("invalid unified session record on line %d: %w", lineNo, err)
		}
		if !header {
			if err := validateUnifiedDetectionHeader(event); err != nil {
				return err
			}
			header = true
			continue
		}
		switch event.Type {
		case "session.format":
			if event.Provenance.Component == "collector" {
				return errors.New("unified session contains multiple collector format headers")
			}
		case "workflow.info":
			if err := regradeValidateRecordedIdentity(run, event.Data); err != nil {
				return fmt.Errorf("workflow.info identity on line %d: %w", lineNo, err)
			}
		case "grader.manifest":
			if event.Provenance.Component != "grader" || event.Provenance.Phase != "conclusion" {
				continue
			}
			digest, err := historicalGraderConfig(event.Data, grader)
			if err != nil {
				return err
			}
			if configDigest != "" && configDigest != digest {
				return errors.New("conflicting recorded grader configurations")
			}
			configDigest = digest
		case "grader.result":
			legacy := event.Provenance.Phase == "agent" && event.Provenance.Path == "agent/graders/grader_results.json"
			if event.Provenance.Component != "grader" || !(event.Provenance.Phase == "conclusion" || legacy) {
				continue
			}
			if err := decodeHistoricalGrades(event.Data, grader, true, s); err != nil {
				return fmt.Errorf("grader.result on line %d: %w", lineNo, err)
			}
			if s.metric != nil && s.Source == "" {
				s.Source = fmt.Sprintf("%s:%d", filepath.ToSlash(rel), lineNo)
			}
		}
	}
	if !header {
		return errors.New("unified session is missing its leading session.format header")
	}
	if s.metric != nil {
		s.metric.ConfigDigest = configDigest
	}
	return nil
}
