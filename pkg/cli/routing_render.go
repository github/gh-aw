package cli

import (
	"fmt"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/github/gh-aw/pkg/console"
	"github.com/github/gh-aw/pkg/workflow"
)

func formatRoutingFloat(value *float64, format string) string {
	if value == nil {
		return "-"
	}
	return fmt.Sprintf(format, *value)
}

func formatRoutingLastOK(value *bool) string {
	if value == nil {
		return "-"
	}
	if *value {
		return "yes"
	}
	return "no"
}

func printRoutingStatus(w io.Writer, status RoutingStatus) error {
	var text strings.Builder
	line := func(parts ...string) {
		for _, part := range parts {
			text.WriteString(part)
		}
		text.WriteByte('\n')
	}
	line(console.FormatInfoMessage(fmt.Sprintf("Routing history for %s (%s)", status.Workflow, status.Branch)))
	if status.Updated != nil {
		line("  Updated:     ", status.Updated.At)
	}
	line("  Last run:    ", strconv.FormatInt(status.LastRun, 10))
	if status.Generation != nil {
		line("  Generation:  since run ", strconv.FormatInt(status.Generation.SinceRun, 10))
	}
	if status.ResetAfterRun > 0 {
		line("  Reset after: run ", strconv.FormatInt(status.ResetAfterRun, 10))
	}
	if status.ReconciledThrough != nil {
		reconciled := "through run " + strconv.FormatInt(*status.ReconciledThrough, 10)
		if status.UnresolvedRuns != nil && len(*status.UnresolvedRuns) > 0 {
			reconciled += fmt.Sprintf(" (%d unresolved)", len(*status.UnresolvedRuns))
		}
		line("  Reconciled:  ", reconciled)
	}
	line("  Unexplained: ", formatRoutingUnexplained(status.Unexplained, status.UnexplainedWindow))
	if status.NoTurnSkips > 0 {
		line("  No-turn skips: ", formatNoTurnSkips(status.NoTurnSkips, status.NoTurnCapacities))
	}
	line(console.FormatInfoMessage(status.Note))
	if len(status.Scopes) == 0 {
		line("\nNo evidence recorded yet.")
	}
	for _, scope := range status.Scopes {
		text.WriteString("\n")
		text.WriteString(routingScopeTable(scope, status.Mode == "observe"))
		if scope.NextAction != "" {
			line("  Next action: ", scope.NextAction)
		}
	}
	if recent := status.Recent; recent.Runs > 0 {
		line(formatRecentRoutingSummary(recent))
	}
	if status.Window != nil && status.Window.Since != nil {
		line(formatWindowRoutingSummary(status.Window))
	}
	_, err := io.WriteString(w, text.String())
	return err
}

func formatWindowRoutingSummary(window *RoutingWindowStatus) string {
	summary := fmt.Sprintf("\nWindow (since %s): %d runs, %d counted (%d wins, %d losses", *window.Since, window.Runs, window.Counted, window.Wins, window.Losses)
	if window.EffectiveSuccessRate != nil {
		summary += fmt.Sprintf(", %.1f%%", *window.EffectiveSuccessRate*100)
	}
	summary += fmt.Sprintf("); excused environment %d, other uncounted %d", window.ExcusedEnvironment, window.OtherUncounted)
	return summary
}

func formatRoutingUnexplained(unexplained int64, window *routingUnexplainedWindow) string {
	if window == nil {
		if unexplained > 0 {
			return fmt.Sprintf("%d (window not initialized)", unexplained)
		}
		return fmt.Sprintf("0 in last %d runs", routingUnexplainedWindowSize)
	}
	return fmt.Sprintf("%d in last %d runs (%d/%d runs tracked)", unexplained, routingUnexplainedWindowSize, len(window.Runs), routingUnexplainedWindowSize)
}

func formatNoTurnSkips(count int, capacities map[string]int) string {
	if len(capacities) == 0 {
		return strconv.Itoa(count)
	}
	parts := make([]string, 0, len(capacities))
	for _, capKey := range slices.Sorted(maps.Keys(capacities)) {
		parts = append(parts, fmt.Sprintf("capacity %s: %d", capKey, capacities[capKey]))
	}
	return fmt.Sprintf("%d (%s)", count, strings.Join(parts, ", "))
}

func formatRecentRoutingSummary(recent RoutingRecentRuns) string {
	summary := fmt.Sprintf("\nRecent runs (last %d): %d counted", recent.Runs, recent.Counted)
	reasons := make([]string, 0, len(recent.NotCounted))
	for _, reason := range slices.Sorted(maps.Keys(recent.NotCounted)) {
		reasons = append(reasons, fmt.Sprintf("%s %d", reason, recent.NotCounted[reason]))
	}
	if len(reasons) > 0 {
		summary += "; did not count: " + strings.Join(reasons, ", ")
	}
	quality, environment := map[string]int{}, map[string]int{}
	qualityNoCounted := 0
	for _, line := range recent.Lines {
		if line.Quality != nil {
			quality[*line.Quality]++
			if *line.Quality == "NO" && line.Counted {
				qualityNoCounted++
			}
		}
		if line.Environment != nil {
			environment[*line.Environment]++
		}
	}
	var judged []string
	for _, category := range []struct {
		name   string
		counts map[string]int
	}{{"quality", quality}, {"environment", environment}} {
		var counts []string
		for _, answer := range []string{"YES", "NO", "UNKNOWN"} {
			if count := category.counts[answer]; count > 0 {
				part := fmt.Sprintf("%s %d", answer, count)
				if category.name == "quality" && answer == "NO" {
					if qualityNoCounted == count {
						part += " (counted as failures)"
					} else if qualityNoCounted > 0 {
						part += fmt.Sprintf(" (%d counted as failures)", qualityNoCounted)
					}
				}
				counts = append(counts, part)
			}
		}
		if len(counts) > 0 {
			judged = append(judged, category.name+" "+strings.Join(counts, ", "))
		}
	}
	if len(judged) > 0 {
		summary += "; judge: " + strings.Join(judged, "; ")
	}
	return summary
}

func routingScopeTable(scope RoutingScopeStatus, historicalObserve bool) string {
	title := scope.Scope
	switch {
	case historicalObserve:
		title += " (historical observe: ordinary pick)"
	case scope.Incumbent != nil:
		title += " (incumbent " + *scope.Incumbent + ")"
	}
	rows := make([][]string, 0, len(scope.Pairs))
	for _, pair := range scope.Pairs {
		rows = append(rows, []string{
			pair.Pair,
			strconv.FormatInt(pair.Runs, 10),
			formatRoutingFloat(pair.Rate, "%.3f"),
			formatRoutingFloat(pair.Hopeful, "%.3f"),
			formatRoutingLastOK(pair.LastOK),
			formatRoutingFloat(pair.Credits, "%.1f"),
			strconv.FormatInt(pair.Bills, 10),
			strconv.FormatInt(pair.Tests, 10),
		})
	}
	return console.RenderTable(console.TableConfig{
		Title:    title,
		Headers:  []string{"Pair", "Runs", "Expected", "Hopeful", "Last OK", "Credits", "Bills", "Tests"},
		Rows:     rows,
		MaxWidth: console.DefaultTableWidth,
	})
}

func printRoutingList(w io.Writer, entries []RoutingHistoryListEntry) {
	if len(entries) == 0 {
		fmt.Fprintln(w, console.FormatInfoMessage("No routing histories found (branches matching "+workflow.RoutingHistoryBranchPrefix+"*)."))
		return
	}
	rows := make([][]string, 0, len(entries))
	for _, entry := range entries {
		rows = append(rows, []string{
			entry.Workflow,
			fmt.Sprintf("v%d", entry.StateVersion),
			strconv.Itoa(entry.Scopes),
			strconv.Itoa(entry.Pairs),
			strconv.FormatInt(entry.LastRun, 10),
			strconv.FormatInt(entry.Unexplained, 10),
			entry.UpdatedAt,
		})
	}
	fmt.Fprint(w, console.RenderTable(console.TableConfig{
		Title:    "Routing histories",
		Headers:  []string{"Workflow", "Format", "Scopes", "Pairs", "Last run", "Unexplained", "Updated"},
		Rows:     rows,
		MaxWidth: console.DefaultTableWidth,
	}))
}
