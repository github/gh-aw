package cli

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/ghcli"
)

var logsDeliveryJobLogLog = logger.New("cli:logs_delivery_job_log")

// deliveryJobLogMaxBytes bounds the safe_outputs job log read when artifacts are unavailable.
const deliveryJobLogMaxBytes = 32 << 20

// deliverySourceJobLog marks delivery established from the safe_outputs job log rather than artifacts.
const deliverySourceJobLog = "job_log"

var (
	jobLogTimestamp     = regexp.MustCompile(`^\x{FEFF}?\d{4}-\d{2}-\d{2}T[\d:.]+Z ?`)
	jobLogANSI          = regexp.MustCompile(`\x1b\[[0-9;]*[A-Za-z]`)
	jobLogMessage       = regexp.MustCompile(`^Processing message \d+/\d+: (\S+)$`)
	jobLogSummaryHeader = "=== Processing Summary ==="
)

// fetchSafeOutputsJobLog reads one job's log; tests replace it.
var fetchSafeOutputsJobLog = func(ctx context.Context, repo string, jobID int64) ([]byte, error) {
	args, err := repositoryAPIArgs(repo, "", fmt.Sprintf("actions/jobs/%d/logs", jobID), "--allow-escape-sequences")
	if err != nil {
		return nil, err
	}
	return ghcli.RunGHContext(ctx, "Reading safe_outputs job log...", args...)
}

func isNonEffectSafeOutputType(itemType string) bool {
	switch itemType {
	case "noop", "request_continuation", "report_missing_tool", "missing_tool", "report_missing_data", "missing_data", "report_incomplete":
		return true
	}
	return false
}

// jobLogShowsNoDelivery reports why a run's safe_outputs job applied no output, or "" when the job's
// evidence cannot establish that. It is used only when no artifact or retained record exists.
func jobLogShowsNoDelivery(ctx context.Context, run ProcessedRun) string {
	var job *JobInfoWithDuration
	for i := range run.JobDetails {
		if run.JobDetails[i].Name != string(constants.SafeOutputsJobName) {
			continue
		}
		if job != nil {
			return ""
		}
		job = &run.JobDetails[i]
	}
	if job == nil || job.Status != "completed" || job.RunID != run.Run.DatabaseID ||
		run.Run.Attempt > 0 && job.RunAttempt != run.Run.Attempt {
		return ""
	}
	if job.Conclusion == "skipped" {
		return "safe_outputs job skipped"
	}
	if job.ID <= 0 {
		return ""
	}
	data, err := fetchSafeOutputsJobLog(ctx, logsOutcomeRepository(run.Run), job.ID)
	if err != nil || len(data) > deliveryJobLogMaxBytes {
		logsDeliveryJobLogLog.Printf("safe_outputs job log unavailable: run=%d bytes=%d err=%v", run.Run.DatabaseID, len(data), err)
		return ""
	}
	return classifySafeOutputsJobLog(string(data))
}

// classifySafeOutputsJobLog returns a reason when the log proves no output was applied, else "".
// The handler creates the items manifest on every processing path, so an upload that found no file
// means nothing was applied. Otherwise the processing summary must cover every processed message,
// none may fail, every message must be a non-effect type, and no manifest entry may be logged.
func classifySafeOutputsJobLog(text string) string {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	var types []string
	total, failed, summary := -1, -1, false
	for _, raw := range lines {
		line := jobLogTimestamp.ReplaceAllString(jobLogANSI.ReplaceAllString(raw, ""), "")
		switch {
		case strings.Contains(line, "No files were found with the provided path: /tmp/gh-aw/safe-output-items.jsonl"):
			return "safe-output items upload found no manifest"
		case strings.HasPrefix(line, "📝 Manifest: logged "):
			return ""
		case line == jobLogSummaryHeader:
			summary = true
		case summary && total < 0 && strings.HasPrefix(line, "Total messages: "):
			total = atoiOr(strings.TrimPrefix(line, "Total messages: "), -1)
		case summary && failed < 0 && strings.HasPrefix(line, "Failed: "):
			failed = atoiOr(strings.TrimPrefix(line, "Failed: "), -1)
		default:
			if match := jobLogMessage.FindStringSubmatch(line); match != nil {
				types = append(types, match[1])
			}
		}
	}
	if !summary || total != len(types) || total <= 0 || failed != 0 {
		return ""
	}
	for _, itemType := range types {
		if !isNonEffectSafeOutputType(itemType) {
			return ""
		}
	}
	return "safe_outputs handler processed only non-effect messages"
}

func atoiOr(value string, fallback int) int {
	n, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil {
		return fallback
	}
	return n
}
