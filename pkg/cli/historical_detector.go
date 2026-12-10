package cli

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/detector"
	"github.com/spf13/cobra"
)

func newHistoricalDetectorCommand() *cobra.Command {
	var grader, config string
	cmd := &cobra.Command{
		Use:   "detect <run-directory>...",
		Short: "Evaluate a historical detector over recorded grader values, offline",
		Long: "Select downloaded run directories from one repository, workflow, branch, and event. " +
			"Replays recorded numerical grader values in creation order and writes the final result as JSON.",
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, dirs []string) error {
			if strings.TrimSpace(grader) == "" {
				return errors.New("--grader requires a recorded grader ID")
			}
			var cfg detector.Config
			dec := json.NewDecoder(strings.NewReader(config))
			dec.DisallowUnknownFields()
			if err := dec.Decode(&cfg); err != nil {
				return fmt.Errorf("invalid --config: %w", err)
			}
			if err := dec.Decode(new(any)); err != io.EOF {
				return errors.New("--config must be a single JSON object")
			}
			return replayHistoricalDetector(cmd.OutOrStdout(), dirs, grader, cfg)
		},
	}
	cmd.Flags().StringVar(&grader, "grader", "", "Recorded grader ID whose primary numeric value to observe")
	cmd.Flags().StringVar(&config, "config", "", "Threshold detector configuration as a JSON object")
	_ = cmd.MarkFlagRequired("grader")
	_ = cmd.MarkFlagRequired("config")
	return cmd
}

type detectorCohort struct {
	Host       string `json:"host"`
	Repository string `json:"repository"`
	Workflow   string `json:"workflow"`
	Branch     string `json:"branch"`
	Event      string `json:"event"`
}

type detectorMetric struct {
	Implementation graderArtifactImplementation `json:"implementation"`
	Unit           string                       `json:"unit,omitempty"`
	PrimaryMetric  string                       `json:"primaryMetric,omitempty"`
	Observed       bool                         `json:"observed,omitempty"`
	SchemaVersion  int                          `json:"schemaVersion"`
	ConfigDigest   string                       `json:"configDigest,omitempty"`
}

type detectorRunRef struct {
	ID      int64  `json:"runId"`
	Attempt int    `json:"attempt"`
	Source  string `json:"source,omitempty"`
}

type historicalSample struct {
	detectorRunRef
	at          time.Time
	cohort      detectorCohort
	experiments map[string]string
	metric      *detectorMetric
	value       *float64
}

func replayHistoricalDetector(out io.Writer, dirs []string, grader string, cfg detector.Config) error {
	state, err := detector.NewThreshold(cfg)
	if err != nil {
		return fmt.Errorf("invalid --config: %w", err)
	}
	var cohort detectorCohort
	var metric *detectorMetric
	var experiments map[string]string
	samples := make([]historicalSample, 0, len(dirs))
	seen := make(map[int64]bool)
	for _, dir := range dirs {
		s, err := readHistoricalSample(dir, grader)
		if err != nil {
			return fmt.Errorf("%s: %w", dir, err)
		}
		if len(samples) == 0 {
			cohort = s.cohort
		} else if s.cohort != cohort {
			return fmt.Errorf("run %d is from a different host, repository, workflow, branch, or event; select a single cohort", s.ID)
		}
		if seen[s.ID] {
			return fmt.Errorf("duplicate run %d: select only one attempt per run", s.ID)
		}
		seen[s.ID] = true
		if s.value != nil {
			if metric != nil && (*metric != *s.metric || !maps.Equal(experiments, s.experiments)) {
				return fmt.Errorf("run %d differs in grader implementation, recorded config, result schema, evidence mode, unit, primary metric, or experiment assignments; select comparable runs", s.ID)
			}
			metric, experiments = s.metric, s.experiments
		}
		samples = append(samples, s)
	}
	slices.SortFunc(samples, func(a, b historicalSample) int {
		return cmp.Or(a.at.Compare(b.at), cmp.Compare(a.ID, b.ID))
	})
	runs := make([]detectorRunRef, 0, len(samples))
	for _, sample := range samples {
		if err := state.Observe(sample.value); err != nil {
			return fmt.Errorf("run %d, grader %q: %w", sample.ID, grader, err)
		}
		runs = append(runs, sample.detectorRunRef)
	}
	return json.NewEncoder(out).Encode(struct {
		Cohort      detectorCohort    `json:"cohort"`
		Grader      string            `json:"grader"`
		Metric      *detectorMetric   `json:"metric,omitempty"`
		Experiments map[string]string `json:"experiments,omitempty"`
		Config      detector.Config   `json:"config"`
		Result      detector.Result   `json:"result"`
		Runs        []detectorRunRef  `json:"runs"`
	}{cohort, grader, metric, experiments, cfg, state.Evaluate(), runs})
}

func readHistoricalSample(dir, grader string) (historicalSample, error) {
	pr, err := offlineGradingRun(dir, offlineGradingDirectoryID(filepath.Base(filepath.Clean(dir))))
	if err != nil {
		return historicalSample{}, err
	}
	run := pr.Run
	host, repo, err := offlineRunIdentityParts(run)
	if err != nil {
		return historicalSample{}, err
	}
	if host == "" || repo == "" || run.WorkflowPath == "" || run.HeadBranch == "" || run.Event == "" || run.CreatedAt.IsZero() || run.Attempt <= 0 {
		return historicalSample{}, errors.New("cached run metadata must identify the host, repository, workflow path, branch, event, creation time, and attempt")
	}
	parsed, err := url.Parse(run.URL)
	if err != nil || parsed.Scheme != "https" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" ||
		!strings.EqualFold(parsed.Path, fmt.Sprintf("/%s/actions/runs/%d", repo, run.DatabaseID)) {
		return historicalSample{}, errors.New("cached run URL does not match its repository and run ID")
	}
	s := historicalSample{detectorRunRef: detectorRunRef{ID: run.DatabaseID, Attempt: run.Attempt}, at: run.CreatedAt,
		cohort: detectorCohort{strings.ToLower(host), strings.ToLower(repo), run.WorkflowPath, run.HeadBranch, run.Event}}
	path := findGraderFile(dir, constants.GraderResultsFilename.String())
	if path == "" {
		err := readHistoricalSession(dir, run, grader, &s)
		return s, err
	}
	data, err := regradeReadEvidence(path, maxGraderResultsBytes)
	if err != nil {
		return s, err
	}
	rel, err := filepath.Rel(dir, path)
	if err != nil {
		return s, err
	}
	s.Source = filepath.ToSlash(rel)
	err = decodeHistoricalGrades(data, grader, false, &s)
	if err == nil && s.value != nil {
		manifest, readErr := regradeReadEvidence(filepath.Join(filepath.Dir(path), constants.GraderManifestFilename.String()), maxGraderResultsBytes)
		if readErr == nil {
			s.metric.ConfigDigest, err = historicalGraderConfig(manifest, grader)
		} else if !errors.Is(readErr, os.ErrNotExist) {
			err = readErr
		}
	}
	return s, err
}
