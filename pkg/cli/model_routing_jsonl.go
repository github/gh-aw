package cli

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const modelRoutingJSONLPath = "api-proxy-logs/model-routing.jsonl"

type modelRoutingRecord struct {
	Schema           string `json:"_schema"`
	Stage            string `json:"stage"`
	Purpose          string `json:"purpose"`
	Attempt          int    `json:"attempt"`
	ClassifierModel  string `json:"classifier_model"`
	ClassifierEffort string `json:"classifier_effort"`
	Objective        struct {
		Goal string `json:"goal"`
		Mode string `json:"mode"`
	} `json:"objective"`
	Provider               string             `json:"provider"`
	Labels                 ModelRoutingLabels `json:"labels"`
	Mode                   string             `json:"mode"`
	ClassifierAttempts     int                `json:"classifier_attempts"`
	DegradedClassification bool               `json:"degraded_classification"`
	DegradedReason         string             `json:"degraded_reason"`
	SelectedID             string             `json:"selected_id"`
	SelectedProvider       string             `json:"selected_provider"`
	SelectedModel          string             `json:"selected_model"`
	SelectedEffort         string             `json:"selected_effort"`
	WireModel              string             `json:"wire_model"`
	Endpoint               string             `json:"endpoint"`
	RankedChoices          []json.RawMessage  `json:"ranked_choices"`
	Router                 struct {
		Name    string `json:"name"`
		Version string `json:"version"`
	} `json:"router"`
	LatencyMs       int      `json:"latency_ms"`
	Code            string   `json:"code"`
	Detail          string   `json:"detail"`
	RequestID       string   `json:"request_id"`
	Routed          string   `json:"routed"`
	Deviations      []string `json:"deviations"`
	RequestedModel  string   `json:"requested_model"`
	RequestedEffort string   `json:"requested_effort"`
	Outcome         string   `json:"outcome"`
}

func findModelRoutingFile(runDir string) string {
	primary := filepath.Join(runDir, "sandbox", "firewall", "logs", modelRoutingJSONLPath)
	if modelRoutingFileExists(primary) {
		return primary
	}
	audit := filepath.Join(runDir, "sandbox", "firewall", "audit", modelRoutingJSONLPath)
	if modelRoutingFileExists(audit) {
		return audit
	}
	if legacy := findLegacyAPIProxyLogFile(runDir, modelRoutingJSONLPath); legacy != "" {
		return legacy
	}
	var found string
	if err := filepath.WalkDir(runDir, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil || entry.IsDir() {
			return nil
		}
		if entry.Name() == "model-routing.jsonl" {
			found = path
			return filepath.SkipAll
		}
		return nil
	}); err != nil {
		tokenUsageSubagentLog.Printf("failed to search for model routing records: %v", err)
	}
	return found
}

func modelRoutingFileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

func readSideLogRequestsIfMatchingSelection(path string, summary *ModelRoutingSummary) []modelRoutingRecord {
	file, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer func() {
		if closeErr := file.Close(); closeErr != nil {
			tokenUsageSubagentLog.Printf("failed to close model routing records: %v", closeErr)
		}
	}()
	records, err := readModelRoutingRecords(file)
	if err != nil {
		return nil
	}
	var lastSelection *modelRoutingRecord
	var requests []modelRoutingRecord
	for i := range records {
		switch records[i].Stage {
		case "selection":
			lastSelection = &records[i]
		case "request":
			requests = append(requests, records[i])
		}
	}
	if lastSelection != nil {
		sideModel := firstNonEmpty(lastSelection.SelectedModel, lastSelection.WireModel)
		summaryModel := firstNonEmpty(summary.SelectedModel, summary.WireModel)
		if sideModel != "" && summaryModel != "" && sideModel != summaryModel &&
			lastSelection.WireModel != summary.WireModel {
			return nil
		}
		if lastSelection.SelectedEffort != "" && summary.SelectedEffort != "" &&
			lastSelection.SelectedEffort != summary.SelectedEffort {
			return nil
		}
	}
	return requests
}

func parseModelRoutingFile(path string, usageEntries []TokenUsageEntry) *ModelRoutingSummary {
	file, err := os.Open(path)
	if err != nil {
		return &ModelRoutingSummary{Status: "unavailable"}
	}
	defer func() {
		if closeErr := file.Close(); closeErr != nil {
			tokenUsageSubagentLog.Printf("failed to close model routing records: %v", closeErr)
		}
	}()

	summary := &ModelRoutingSummary{
		Status:        "not_routed",
		RoutedCounts:  make(map[string]int),
		OutcomeCounts: make(map[string]int),
	}
	records, err := readModelRoutingRecords(file)
	if err != nil {
		return &ModelRoutingSummary{Status: "unavailable"}
	}
	requests := make([]modelRoutingRecord, 0, len(records))
	for _, record := range records {
		applyModelRoutingRecord(summary, &requests, record)
	}
	if summary.Status == "not_routed" && len(requests) > 0 {
		summary.Status = "selected"
	}
	applyModelRoutingRequests(summary, requests, usageEntries)
	return summary
}

func readModelRoutingRecords(source io.Reader) ([]modelRoutingRecord, error) {
	scanner := bufio.NewScanner(source)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	records := make([]modelRoutingRecord, 0)
	for scanner.Scan() {
		var record modelRoutingRecord
		if err := json.Unmarshal(scanner.Bytes(), &record); err != nil {
			continue
		}
		if !strings.HasPrefix(record.Schema, "model-routing/") {
			continue
		}
		records = append(records, record)
	}
	return records, scanner.Err()
}

func applyModelRoutingRecord(summary *ModelRoutingSummary, requests *[]modelRoutingRecord, record modelRoutingRecord) {
	if summary.Schema == "" {
		summary.Schema = record.Schema
	}
	switch record.Stage {
	case "classification":
		if summary.ClassifierModel == "" {
			summary.ClassifierModel = record.ClassifierModel
			summary.ClassifierEffort = record.ClassifierEffort
			summary.ClassifierAttempts = record.Attempt
		}
	case "selection":
		summary.Status = "selected"
		summary.Objective = record.Objective.Goal
		summary.ObjectiveMode = record.Objective.Mode
		summary.Provider = record.Provider
		summary.Labels = record.Labels
		summary.Mode = record.Mode
		summary.ClassifierModel = record.ClassifierModel
		summary.ClassifierEffort = record.ClassifierEffort
		summary.ClassifierAttempts = record.ClassifierAttempts
		summary.DegradedClassification = record.DegradedClassification
		summary.DegradedReason = record.DegradedReason
		summary.SelectedID = record.SelectedID
		summary.SelectedProvider = record.SelectedProvider
		summary.SelectedModel = record.SelectedModel
		summary.SelectedEffort = record.SelectedEffort
		summary.WireModel = record.WireModel
		summary.Endpoint = record.Endpoint
		summary.RouterName = record.Router.Name
		summary.RouterVersion = record.Router.Version
		summary.LatencyMs = record.LatencyMs
		summary.TopChoices = topModelRoutingChoices(record.RankedChoices)
	case "failure":
		summary.Status = "failed"
		summary.Failure = &ModelRoutingFailure{Code: record.Code, Detail: record.Detail}
	case "request":
		*requests = append(*requests, record)
	}
}

func topModelRoutingChoices(rawChoices []json.RawMessage) []ModelRoutingChoice {
	choices := make([]ModelRoutingChoice, 0, min(3, len(rawChoices)))
	for _, raw := range rawChoices {
		if len(choices) == 3 {
			break
		}
		var choice map[string]any
		if json.Unmarshal(raw, &choice) != nil {
			continue
		}
		choices = append(choices, ModelRoutingChoice{
			ID:       routingChoiceString(choice, "id", "choice_id", "selected_id"),
			Provider: routingChoiceString(choice, "provider", "selected_provider"),
			Model:    routingChoiceString(choice, "model", "selected_model"),
			Effort:   routingChoiceString(choice, "effort", "selected_effort"),
		})
	}
	return choices
}

func routingChoiceString(choice map[string]any, names ...string) string {
	for _, name := range names {
		if value, ok := choice[name].(string); ok {
			return value
		}
	}
	return ""
}
