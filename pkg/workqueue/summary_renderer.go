//go:build !js && !wasm

package workqueue

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// Step-summary rendering of queue state and updates (work_queue_summary_renderer.cjs).
// Only metadata of a validated projection is rendered, never Work payloads or receipts.

const (
	maxSummaryRows     = 32
	maxSummaryBytes    = 32 * 1024
	maxUpdateSummaries = 8
	updatesHeading     = "### Work queue updates\n\nEach entry below is one change this step saved to the work queue, oldest first. Expand an entry to see the tasks it touched and where the change is recorded.\n\n"
	updatesCapped      = "Later work queue changes in this step are not shown here; the ledger history has every change.\n\n"
)

var (
	summaryRepositoryPattern = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)
	summaryDecimalPattern    = regexp.MustCompile(`^[1-9][0-9]*$`)
	summaryGitSHAPattern     = regexp.MustCompile(`^(?:[0-9a-f]{40}|[0-9a-f]{64})$`)
	summaryBranchPattern     = regexp.MustCompile(`^[A-Za-z0-9._/-]+$`)
	summaryHostPattern       = regexp.MustCompile(`^(?:[a-z0-9.-]+|\[[0-9a-f:.]+\])$`)
	summaryControlPattern    = regexp.MustCompile("[\u0000-\u001f\u007f-\u009f\u061c\u200b-\u200f\u2028-\u202e\u2060-\u2069\ufeff]")
	summaryEscaper           = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&#39;", "`", "&#96;", "|", "&#124;")
	// summaryCredentialPatterns are the built-in credential patterns of redact_secrets.cjs.
	summaryCredentialPatterns = []*regexp.Regexp{
		regexp.MustCompile(`ghp_[0-9a-zA-Z]{36}`),
		regexp.MustCompile(`ghs_[0-9A-Za-z._-]{36,}`),
		regexp.MustCompile(`gho_[0-9a-zA-Z]{36}`),
		regexp.MustCompile(`ghu_[0-9a-zA-Z]{36}`),
		regexp.MustCompile(`github_pat_[0-9a-zA-Z_]{82}`),
		regexp.MustCompile(`ghr_[0-9a-zA-Z]{36}`),
		regexp.MustCompile(`AccountKey=[a-zA-Z0-9+/]{86}==`),
		regexp.MustCompile(`\?sv=[0-9-]{1,20}&s[rts]=[\w\-]{1,20}&sig=[A-Za-z0-9%+/=]{1,200}`),
		regexp.MustCompile(`AIzaSy[0-9A-Za-z_-]{33}`),
		regexp.MustCompile(`ya29\.[0-9A-Za-z_-]{1,800}`),
		regexp.MustCompile(`AKIA[0-9A-Z]{16}`),
		regexp.MustCompile(`sk-[a-zA-Z0-9]{48}`),
		regexp.MustCompile(`sk-proj-[a-zA-Z0-9]{48,64}`),
		regexp.MustCompile(`sk-ant-api03-[a-zA-Z0-9_-]{95}`),
		regexp.MustCompile(`lin_api_[0-9A-Za-z]{40}`),
		regexp.MustCompile(`glc_[0-9A-Za-z+/=_-]{20,}`),
	}
	updateSummaryCounts sync.Map
)

// summaryStatus are the task status words of the step summary.
var summaryStatus = map[string]string{"available": "Pending", "claimed": "Running", "completed": "Completed", "cancelled": "Cancelled"}

// summaryReasons explain cancellation and release reasons.
var summaryReasons = map[string]string{
	"attempts_exhausted":       "it used all of its attempts",
	"tracker_closed":           "its tracking issue was closed",
	"worker_contract_obsolete": "its worker definition changed, so the task is obsolete",
	"operator":                 "a maintainer or operator requested it",
	"deadline_exceeded":        "its deadline passed",
	"dependency_failed":        "a task it depends on was cancelled",
	"worker_failed":            "the worker did not report the task completed",
	"worker_terminated":        "the worker run was stopped",
	"launch_failed":            "the worker run could not be started",
	"run_terminal":             "the worker run ended without finishing it",
	"run_missing":              "the worker run could not be found",
}

type summaryHeadline struct {
	singular func(task string, operation map[string]any) string
	plural   func(count int) string
}

func pluralHeadline(format string) func(int) string {
	return func(count int) string { return fmt.Sprintf(format, count) }
}

func taskHeadline(format string) func(string, map[string]any) string {
	return func(task string, _ map[string]any) string { return fmt.Sprintf(format, task) }
}

// summaryHeadlines are per operation kind the singular and plural titles.
var summaryHeadlines = map[string]summaryHeadline{
	"Work":              {taskHeadline("task %s added"), pluralHeadline("%d tasks added")},
	"Observation":       {func(string, map[string]any) string { return "dependency check recorded" }, pluralHeadline("%d dependency checks recorded")},
	"Claim":             {taskHeadline("task %s handed to a worker"), pluralHeadline("%d tasks handed to workers")},
	"Dispatch":          {taskHeadline("worker run started for task %s"), pluralHeadline("%d worker runs started")},
	"Bound":             {taskHeadline("worker run picked up task %s"), pluralHeadline("%d worker runs picked up their tasks")},
	"Completion":        {taskHeadline("task %s completed"), pluralHeadline("%d tasks completed")},
	"ClaimCancellation": {taskHeadline("attempt at task %s ended early"), pluralHeadline("%d attempts ended early")},
	"Release":           {taskHeadline("task %s taken back from its worker"), pluralHeadline("%d tasks taken back from their workers")},
	"WorkCancellation": {func(task string, operation map[string]any) string {
		reason, _ := operation["reason"].(string)
		if phrase, ok := summaryReasons[reason]; ok {
			return "task " + task + " cancelled: " + phrase
		}
		return "task " + task + " cancelled"
	}, pluralHeadline("%d tasks cancelled")},
	"TrackerLink":   {taskHeadline("tracking issue linked to task %s"), pluralHeadline("%d tracking issues linked")},
	"TrackerUpdate": {taskHeadline("tracking comment recorded for task %s"), pluralHeadline("%d tracking comments recorded")},
	"WorkSteer":     {taskHeadline("maintainer instruction recorded for task %s"), pluralHeadline("%d maintainer instructions recorded")},
}

var unknownHeadline = summaryHeadline{func(string, map[string]any) string { return "ledger change recorded" }, pluralHeadline("%d ledger changes recorded")}

// summaryRedact replaces built-in credential patterns with [redacted].
func summaryRedact(content string) string {
	var spans [][2]int
	for _, pattern := range summaryCredentialPatterns {
		for _, match := range pattern.FindAllStringIndex(content, -1) {
			spans = append(spans, [2]int{match[0], match[1]})
		}
	}
	if len(spans) == 0 {
		return content
	}
	slices.SortFunc(spans, func(a, b [2]int) int {
		if a[0] != b[0] {
			return a[0] - b[0]
		}
		return b[1] - a[1]
	})
	var out strings.Builder
	cursor := 0
	for _, span := range spans {
		if span[0] < cursor {
			cursor = max(cursor, span[1])
			continue
		}
		out.WriteString(content[cursor:span[0]])
		out.WriteString("[redacted]")
		cursor = span[1]
	}
	out.WriteString(content[cursor:])
	return out.String()
}

// summaryText is redacted, control-stripped, truncated, HTML-escaped display text.
func summaryText(value string, limit int) string {
	content := summaryControlPattern.ReplaceAllString(summaryRedact(value), " ")
	if utf8.RuneCountInString(content) > limit {
		content = string([]rune(content)[:limit]) + "..."
	}
	return summaryEscaper.Replace(content)
}

func summaryCode(value string, limit int) string {
	return "<code>" + summaryText(value, limit) + "</code>"
}

// summaryString is String(value) of a decoded JSON field.
func summaryString(value any) string {
	switch value := value.(type) {
	case nil:
		return "undefined"
	case string:
		return value
	case json.Number:
		return value.String()
	}
	return fmt.Sprint(value)
}

func summaryLink(url, label string) string {
	if url == "" {
		return label
	}
	return `<a href="` + url + `">` + label + `</a>`
}

// summaryView renders one projection with one server base.
type summaryView struct {
	state Projection
	base  string
}

func (v summaryView) runURL(runID string, attempt int) string {
	if v.base == "" || !summaryRepositoryPattern.MatchString(v.state.Repository) || !summaryDecimalPattern.MatchString(runID) {
		return ""
	}
	suffix := ""
	if attempt >= 1 {
		suffix = fmt.Sprintf("/attempts/%d", attempt)
	}
	return v.base + "/" + v.state.Repository + "/actions/runs/" + runID + suffix
}

func (v summaryView) resourceURL(kind, repository, number string) string {
	if v.base == "" || (kind != "issue" && kind != "pull_request") || !summaryRepositoryPattern.MatchString(repository) || !summaryDecimalPattern.MatchString(number) {
		return ""
	}
	path := "issues"
	if kind == "pull_request" {
		path = "pull"
	}
	return v.base + "/" + repository + "/" + path + "/" + number
}

func (v summaryView) commentURL(tracker *Resource, id string) string {
	if tracker == nil || tracker.Kind != "issue" || !summaryDecimalPattern.MatchString(id) {
		return ""
	}
	issue := v.resourceURL(tracker.Kind, tracker.Repository, tracker.Number)
	if issue == "" {
		return ""
	}
	return issue + "#issuecomment-" + id
}

func (v summaryView) commitURL(sha string) string {
	if v.base == "" || !summaryRepositoryPattern.MatchString(v.state.Repository) || !summaryGitSHAPattern.MatchString(sha) {
		return ""
	}
	return v.base + "/" + v.state.Repository + "/commit/" + sha
}

func (v summaryView) historyURL(branch string) string {
	if v.base == "" || !summaryRepositoryPattern.MatchString(v.state.Repository) || !summaryBranchPattern.MatchString(branch) {
		return ""
	}
	return v.base + "/" + v.state.Repository + "/commits/" + branch
}

// checkpointRestoredKeys are the keys of a checkpoint state field in the order
// replay restored them, when the ledger starts with a checkpoint.
func checkpointRestoredKeys(state Projection, field string) []string {
	if len(state.Transactions) == 0 || len(state.Transactions[0].Operations) == 0 {
		return nil
	}
	var operation struct {
		Kind  string                     `json:"kind"`
		State map[string]json.RawMessage `json:"state"`
	}
	if json.Unmarshal(state.Transactions[0].Operations[0], &operation) != nil || operation.Kind != "Checkpoint" {
		return nil
	}
	var records map[string]json.RawMessage
	if json.Unmarshal(operation.State[field], &records) != nil {
		return nil
	}
	keys := make([]string, 0, len(records))
	for key := range records {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}

// orderedWorks returns Work in the ledger's insertion order: the checkpoint's
// in key order, then admitted Work by position.
func orderedWorks(state Projection) []*WorkState {
	works := make([]*WorkState, 0, len(state.Works))
	seen := map[string]bool{}
	for _, id := range checkpointRestoredKeys(state, "works") {
		if work := state.Works[id]; work != nil {
			works = append(works, work)
			seen[id] = true
		}
	}
	rest := make([]*WorkState, 0, len(state.Works)-len(works))
	for id, work := range state.Works {
		if !seen[id] {
			rest = append(rest, work)
		}
	}
	slices.SortFunc(rest, func(a, b *WorkState) int { return FIFOCompare(a.Position, b.Position) })
	return append(works, rest...)
}

// decodeOperation decodes one ledger operation for display.
func decodeOperation(operation Operation) map[string]any {
	record := map[string]any{}
	decoder := json.NewDecoder(strings.NewReader(string(operation)))
	decoder.UseNumber()
	_ = decoder.Decode(&record)
	return record
}

func fieldString(record map[string]any, key string) (string, bool) {
	value, ok := record[key].(string)
	return value, ok
}

type focusedSet struct {
	order []*WorkState
	ids   map[string]bool
}

func (v summaryView) focusedWorks(works []*WorkState, operations []map[string]any) focusedSet {
	selected := focusedSet{ids: map[string]bool{}}
	selectWork := func(id string) {
		if len(selected.order) < maxSummaryRows && !selected.ids[id] && v.state.Works[id] != nil {
			selected.ids[id] = true
			selected.order = append(selected.order, v.state.Works[id])
		}
	}
	for _, operation := range operations {
		if len(selected.order) >= maxSummaryRows {
			break
		}
		if id, ok := fieldString(operation, "work_id"); ok && id != "" {
			selectWork(id)
		}
		if id, ok := fieldString(operation, "dispatch_id"); ok && id != "" {
			if dispatch := v.state.Dispatches[id]; dispatch != nil {
				if claim := v.state.Claims[dispatch.Claims[0]]; claim != nil {
					selectWork(claim.WorkID)
				}
			}
		}
	}
	for _, work := range works {
		if len(selected.order) >= maxSummaryRows {
			break
		}
		if pendingWork(work.State) {
			selectWork(work.WorkID)
		}
	}
	for _, work := range works {
		if len(selected.order) >= maxSummaryRows {
			break
		}
		selectWork(work.WorkID)
	}
	return selected
}

func summaryDependencies(work *WorkState) string {
	if len(work.DependsOn) == 0 {
		return "none"
	}
	shown := []string{}
	for _, edge := range work.DependsOn[:min(4, len(work.DependsOn))] {
		if edge.Kind == "work" {
			shown = append(shown, summaryCode(edge.WorkID, 16))
		} else {
			shown = append(shown, summaryCode(edge.Kind, 48)+" gate")
		}
	}
	if len(work.DependsOn) > len(shown) {
		shown = append(shown, fmt.Sprintf("(+%d more)", len(work.DependsOn)-len(shown)))
	}
	return strings.Join(shown, ", ")
}

// workOf is the Work an operation concerns: named directly, or through the Claim of its Dispatch.
func (v summaryView) workOf(operation map[string]any) *WorkState {
	if id, ok := operation["work_id"]; ok {
		text, _ := id.(string)
		return v.state.Works[text]
	}
	dispatchID, _ := operation["dispatch_id"].(string)
	if dispatch := v.state.Dispatches[dispatchID]; dispatch != nil {
		if claim := v.state.Claims[dispatch.Claims[0]]; claim != nil {
			return v.state.Works[claim.WorkID]
		}
	}
	return nil
}

func firstUnits(text string, count int) string {
	if len(text) <= count {
		return text
	}
	return text[:count]
}

func taskName(work *WorkState, operation map[string]any) string {
	id := "unknown"
	if work != nil {
		id = work.WorkID
	} else if value, ok := operation["work_id"]; ok && value != nil {
		id = summaryString(value)
	}
	short := summaryText(firstUnits(id, 8), 8)
	if work != nil && work.Tracker != nil && work.Tracker.Kind == "issue" && summaryDecimalPattern.MatchString(work.Tracker.Number) {
		return "#" + work.Tracker.Number + " (" + short + ")"
	}
	return short
}

func (v summaryView) trackerLink(work *WorkState) string {
	if work == nil || work.Tracker == nil || work.Tracker.Kind != "issue" || !summaryDecimalPattern.MatchString(work.Tracker.Number) {
		return ""
	}
	return summaryLink(v.resourceURL(work.Tracker.Kind, work.Tracker.Repository, work.Tracker.Number), "#"+work.Tracker.Number)
}

func statusNow(work *WorkState) string {
	if work.State == "claimed" {
		return fmt.Sprintf("Running (attempt %d)", work.Attempts+1)
	}
	if work.State == "cancelled" && work.CancellationReason != "" {
		return "Cancelled (" + summaryCode(work.CancellationReason, 48) + ")"
	}
	if status, ok := summaryStatus[work.State]; ok {
		return status
	}
	return summaryCode(work.State, 48)
}

func queueCounts(works []*WorkState) string {
	counts := map[string]int{}
	for _, work := range works {
		counts[work.State]++
	}
	return fmt.Sprintf("%d pending, %d running, %d completed, %d cancelled", counts["available"], counts["claimed"], counts["completed"], counts["cancelled"])
}

func (v summaryView) headline(operations []map[string]any) string {
	kinds := []string{}
	groups := map[string][]map[string]any{}
	for _, operation := range operations {
		kind := summaryString(operation["kind"])
		if _, ok := groups[kind]; !ok {
			kinds = append(kinds, kind)
		}
		groups[kind] = append(groups[kind], operation)
	}
	if len(kinds) == 0 {
		return "Work queue updated"
	}
	parts := make([]string, 0, len(kinds))
	for _, kind := range kinds {
		headline, ok := summaryHeadlines[kind]
		if !ok {
			headline = unknownHeadline
		}
		group := groups[kind]
		if len(group) == 1 {
			parts = append(parts, headline.singular(taskName(v.workOf(group[0]), group[0]), group[0]))
		} else {
			parts = append(parts, headline.plural(len(group)))
		}
	}
	title := strings.Join(parts, "; ")
	return strings.ToUpper(title[:1]) + title[1:]
}

func reasonText(operation map[string]any) string {
	value, present := operation["reason"]
	if !present {
		return ""
	}
	reason := summaryString(value)
	if phrase, ok := summaryReasons[reason]; ok {
		return ": " + phrase + " (" + summaryCode(reason, 48) + ")"
	}
	return " (" + summaryCode(reason, 48) + ")"
}

// happened is what one operation did, in task words.
func (v summaryView) happened(commit *QueueCommit, operation map[string]any, work *WorkState) string {
	switch operation["kind"] {
	case "Work":
		followUp := ""
		if commit.Request.Kind == "finish" {
			followUp = " as a follow-up task"
		}
		return "Added to the queue" + followUp + " in pool " + summaryCode(summaryString(operation["pool"]), 48) + ". It waits for a dispatcher to hand it to a worker."
	case "Observation":
		resource, _ := operation["resource"].(map[string]any)
		kind, _ := resource["kind"].(string)
		repository, _ := resource["repository"].(string)
		number, _ := resource["number"].(string)
		return "Dependency checked: " + summaryLink(v.resourceURL(kind, repository, number), summaryText(summaryString(resource["repository"]), 48)+"#"+summaryText(summaryString(resource["number"]), 48)) +
			" is " + summaryCode(summaryString(operation["state"]), 48) + " for condition " + summaryCode(summaryString(operation["condition"]), 48) + "."
	case "Claim":
		attempts := 0
		if work != nil {
			attempts = work.Attempts
		}
		return fmt.Sprintf("Handed to a worker as attempt %d. Its worker run is being started.", attempts+1)
	case "Dispatch":
		return "Worker run started."
	case "Bound":
		return "The worker run picked up the task."
	case "Completion":
		return "Completed by its worker run."
	case "ClaimCancellation":
		return "The attempt ended without completing the task" + reasonText(operation) + "."
	case "Release":
		return "Taken back from its worker run" + reasonText(operation) + "."
	case "WorkCancellation":
		return "Cancelled" + reasonText(operation) + ". It will not run again."
	case "TrackerLink":
		if tracker, _ := operation["tracker"].(map[string]any); tracker["kind"] == "issue" {
			return "Linked to its tracking issue. Comment on the issue to steer the task; close the issue to cancel it."
		}
		return "Linked to its project card."
	case "TrackerUpdate":
		if work != nil && work.Tracker != nil && work.Tracker.Kind == "issue" {
			return "Status comment recorded on its tracking issue."
		}
		return "Tracker update recorded."
	case "WorkSteer":
		return "Maintainer instruction recorded. The worker receives it with its next attempt."
	}
	return "Ledger operation " + summaryCode(summaryString(operation["kind"]), 48) + " recorded."
}

func (v summaryView) provenance(operation map[string]any, work *WorkState) string {
	links := []string{}
	if work != nil && work.Subject != nil {
		links = append(links, summaryLink(v.resourceURL(work.Subject.Kind, work.Subject.Repository, work.Subject.Number), "about "+summaryText(work.Subject.Repository, 48)+"#"+summaryText(work.Subject.Number, 48)))
	}
	if work != nil && operation["kind"] != "Work" {
		if creator, ok := v.state.WorkCreators[work.WorkID]; ok && creator.RunID != "" {
			links = append(links, summaryLink(v.runURL(creator.RunID, creator.RunAttempt), "added by run "+summaryText(creator.RunID, 48)))
		}
	}
	dispatchID, ok := operation["dispatch_id"].(string)
	if !ok {
		claimID, ok := operation["claim_id"].(string)
		if !ok && work != nil {
			claimID = work.ClaimID
		}
		if claim := v.state.Claims[claimID]; claim != nil {
			dispatchID = claim.DispatchID
		}
	}
	if dispatch := v.state.Dispatches[dispatchID]; dispatch != nil {
		runID, attempt := "", 0
		if dispatch.Run != nil {
			runID, attempt = dispatch.Run.RunID, dispatch.Run.RunAttempt
		} else if dispatch.Launch != nil {
			runID = dispatch.Launch.RunID
		}
		if runID != "" {
			links = append(links, summaryLink(v.runURL(runID, attempt), "worker run "+summaryText(runID, 48)))
		}
	}
	if revision, ok := operation["revision"]; ok && operation["kind"] == "Dispatch" && revision != nil {
		text := summaryString(revision)
		links = append(links, summaryLink(v.commitURL(text), "worker code "+summaryText(firstUnits(text, 7), 7)))
	}
	var tracker *Resource
	if work != nil {
		tracker = work.Tracker
	}
	if id, ok := operation["update_id"]; ok && operation["kind"] == "TrackerUpdate" && id != nil {
		links = append(links, summaryLink(v.commentURL(tracker, summaryString(id)), "comment"))
	}
	if id, ok := operation["comment_id"]; ok && operation["kind"] == "WorkSteer" && id != nil {
		links = append(links, summaryLink(v.commentURL(tracker, summaryString(id)), "comment"))
	}
	if len(links) == 0 {
		return "none"
	}
	return strings.Join(links, " · ")
}

func (v summaryView) changeRow(commit *QueueCommit, operation map[string]any) string {
	work := v.workOf(operation)
	task, status := "n/a", "n/a"
	if work != nil {
		parts := []string{}
		if link := v.trackerLink(work); link != "" {
			parts = append(parts, link)
		}
		parts = append(parts, summaryCode(firstUnits(work.WorkID, 8), 8), summaryCode(work.NodeKey, 32))
		task = strings.Join(parts, " · ")
		status = statusNow(work)
	}
	return "| " + task + " | " + v.happened(commit, operation, work) + " | " + status + " | " + v.provenance(operation, work) + " |"
}

func (v summaryView) recordedBullets(commit *QueueCommit, sha, branch string) []string {
	bullets := []string{}
	if summaryGitSHAPattern.MatchString(sha) {
		bullet := "- Latest ledger entry "
		if commit != nil {
			bullet = "- Ledger entry "
		}
		bullet += summaryLink(v.commitURL(sha), summaryCode(sha[:7], 48))
		if branch != "" {
			bullet += " on branch " + summaryCode(branch, 48)
		}
		if history := v.historyURL(branch); history != "" {
			bullet += " (" + summaryLink(history, "history") + ")"
		}
		if commit != nil {
			bullet += ": the Git commit that saved this change."
		} else {
			bullet += ": the Git commit this view was read from."
		}
		bullets = append(bullets, bullet)
	}
	if commit != nil {
		actor := commit.Actor
		saved := "- Saved by the " + summaryCode(actor.Role, 48) + " role"
		if actor.Workflow != "" {
			saved += " of " + summaryCode(actor.Workflow, 96)
		}
		if actor.RunID != "" {
			saved += " in " + summaryLink(v.runURL(actor.RunID, actor.RunAttempt), fmt.Sprintf("run %s, attempt %d", summaryText(actor.RunID, 48), actor.RunAttempt))
		}
		bullets = append(bullets, saved+".")
		recorded := ""
		if commit.At >= -8640000000000000 && commit.At <= 8640000000000000 {
			recorded = ", recorded " + summaryCode(time.UnixMilli(commit.At).UTC().Format("2006-01-02T15:04:05")+"Z", 48)
		}
		bullets = append(bullets, "- Queue commit "+summaryCode(commit.ID, 24)+", request "+summaryCode(commit.Request.Kind, 48)+recorded+".")
	}
	return bullets
}

// summaryServerBase is the trusted GitHub server, or "" when every link degrades to its label.
func summaryServerBase(serverURL string) string {
	host, err := expectedGitHubHost(serverURL)
	if err != nil || !summaryHostPattern.MatchString(host) {
		return ""
	}
	return "https://" + host
}

// RenderWorkQueue renders the step-summary view of state, focused on commit
// when non-nil; sha and branch name the queue branch commit the state was read
// from or saved as; serverURL is GITHUB_SERVER_URL.
func RenderWorkQueue(state Projection, commit *QueueCommit, sha, branch, serverURL string) string {
	v := summaryView{state: state, base: summaryServerBase(serverURL)}
	var operations []map[string]any
	if commit != nil {
		for _, operation := range commit.Operations {
			operations = append(operations, decodeOperation(operation))
		}
	}
	works := orderedWorks(state)
	focused := v.focusedWorks(works, operations)
	active, unbound, open := 0, 0, 0
	for _, id := range state.dispatchOrder {
		dispatch := state.Dispatches[id]
		if dispatch.State == "closed" {
			continue
		}
		active++
		if dispatch.State != "bound" {
			unbound++
		}
	}
	for _, claim := range state.Claims {
		if claim.State == "open" {
			open++
		}
	}
	summaryLine := "Work queue now: no tasks"
	if commit != nil {
		summaryLine = v.headline(operations)
	} else if len(state.Works) > 0 {
		summaryLine = "Work queue now: " + queueCounts(works)
	}
	head := []string{"<details>", "<summary>" + summaryLine + "</summary>", ""}
	changesHeader := []string{}
	if len(operations) > 0 {
		changesHeader = []string{"**What changed**", "", "| Task | What happened | Status now | Links |", "| --- | --- | --- | --- |"}
	}
	bullets := v.recordedBullets(commit, sha, branch)
	recorded := []string{}
	if len(bullets) > 0 {
		recorded = append(append([]string{"**Where this is recorded**", ""}, bullets...), "")
	}
	tasks := fmt.Sprintf("%d tasks", len(state.Works))
	if len(state.Works) == 1 {
		tasks = "1 task"
	}
	queueLine := []string{}
	if commit != nil {
		after := "no tasks."
		if len(state.Works) > 0 {
			after = tasks + ": " + queueCounts(works) + "."
		}
		queueLine = []string{"**Queue after this change:** " + after, ""}
	}
	ledgerHead := []string{
		"<details>",
		"<summary>Ledger details</summary>",
		"",
		"Ledger terms: a Work node is a task, a Claim is one attempt at it, a Dispatch is one worker run launched for it.",
		"",
		fmt.Sprintf("%d Work nodes; %d open Claims; %d active Dispatches (%d not yet bound to a run).", len(state.Works), open, active, unbound),
		"",
		"This is committed ledger state, not a scheduling grant. Available Work may still be blocked by dependencies or pool capacity.",
		"",
		"### Work nodes and Claim ownership",
		"",
		"Updated nodes are shown first, followed by other unsettled Work. Identifiers are shortened for display; table order is not scheduler order. Concurrent writers can advance the ledger after this view.",
		"",
		"| Work / node | Profile | Priority | Pool | Work state | Attempts | Predecessors |",
		"| --- | --- | ---: | --- | --- | --- | --- |",
	}
	claimHeader := []string{"| Dispatch / handle | Claim | Work | Claim state | Dispatch state | Run |", "| --- | --- | --- | --- | --- | --- |"}
	bytes := len(strings.Join(slices.Concat(head, changesHeader, recorded, queueLine, ledgerHead, claimHeader), "\n"))
	row := func(target *[]string, line string) bool {
		length := len(line) + 1
		if bytes+length > maxSummaryBytes-2048 {
			return false
		}
		*target = append(*target, line)
		bytes += length
		return true
	}
	changeRows := []string{}
	for _, operation := range operations {
		if len(changeRows) >= maxSummaryRows || !row(&changeRows, v.changeRow(commit, operation)) {
			break
		}
	}
	workRows := []string{}
	for _, work := range focused.order {
		tracker := v.trackerLink(work)
		if tracker != "" {
			tracker += " "
		}
		line := fmt.Sprintf("| %s%s / %s | %s | %d | %s | %s | %d | %s |", tracker, summaryCode(work.WorkID, 16), summaryCode(work.NodeKey, 48), summaryCode(work.WorkerProfile, 48), work.Priority, summaryCode(work.Pool, 48), summaryCode(work.State, 48), work.Attempts, summaryDependencies(work))
		if !row(&workRows, line) {
			break
		}
	}
	claims := orderedClaims(state)
	claimRows := []string{}
	done := false
	for _, current := range []bool{true, false} {
		for _, isFocused := range []bool{true, false} {
			for _, claim := range claims {
				if done || (state.Works[claim.WorkID].ClaimID == claim.ClaimID) != current || focused.ids[claim.WorkID] != isFocused {
					continue
				}
				if len(claimRows) >= maxSummaryRows {
					done = true
					continue
				}
				dispatch := state.Dispatches[claim.DispatchID]
				run := "none"
				if dispatch.Run != nil {
					run = summaryLink(v.runURL(dispatch.Run.RunID, dispatch.Run.RunAttempt), fmt.Sprintf("%s attempt %d", summaryCode(dispatch.Run.RunID, 48), dispatch.Run.RunAttempt))
				}
				if !row(&claimRows, fmt.Sprintf("| %s / %s | %s | %s | %s | %s | %s |", summaryCode(claim.DispatchID, 16), summaryCode(claim.Handle, 48), summaryCode(claim.ClaimID, 16), summaryCode(claim.WorkID, 16), summaryCode(claim.State, 48), summaryCode(dispatch.State, 48), run)) {
					done = true
				}
			}
		}
	}
	changes := []string{}
	if len(changesHeader) > 0 {
		changes = append(changesHeader, changeRows...)
		if len(changeRows) < len(operations) {
			changes = append(changes, "", fmt.Sprintf("Showing %d of %d changes.", len(changeRows), len(operations)))
		}
		changes = append(changes, "")
	}
	shownWorks := len(workRows)
	if shownWorks == 0 {
		workRows = []string{"| No Work nodes shown | | | | | | |"}
	}
	shownClaims := len(claimRows)
	if shownClaims == 0 {
		claimRows = []string{"| No Claims shown | | | | | |"}
	}
	lines := slices.Concat(head, changes, recorded, queueLine, ledgerHead, workRows, []string{
		"",
		fmt.Sprintf("Showing %d of %d Work nodes.", shownWorks, len(state.Works)),
		"",
	}, claimHeader, claimRows, []string{
		"",
		fmt.Sprintf("Showing %d of %d Claims.", shownClaims, len(state.Claims)),
		"",
		"A Completion records the worker's effects; cancelled Claims cannot authorize effects.",
		"",
		"</details>",
		"",
		"</details>",
		"",
		"",
		"",
	})
	return strings.Join(lines, "\n")
}

// WriteWorkQueueUpdateSummary appends the summary of one committed queue update
// to the step summary: a heading before the first, at most eight entries and a
// capping note. Summary failures only warn: the ledger write already succeeded.
func WriteWorkQueueUpdateSummary(runtime *Runtime, state Projection, commit QueueCommit, sha, branch string) {
	value, _ := updateSummaryCounts.LoadOrStore(runtime, new(int))
	count := value.(*int)
	if *count > maxUpdateSummaries {
		return
	}
	*count++
	markdown := updatesCapped
	if *count-1 < maxUpdateSummaries {
		markdown = RenderWorkQueue(state, &commit, sha, branch, runtime.Getenv("GITHUB_SERVER_URL"))
		if *count == 1 {
			markdown = updatesHeading + markdown
		}
	}
	if err := runtime.Summary(markdown); err != nil {
		runtime.Warning("Queue update committed, but its step summary could not be written. Publication and Claim accounting are unchanged.")
	}
}

func init() { publishSummary = WriteWorkQueueUpdateSummary }
