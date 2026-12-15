//go:build !js && !wasm

package workqueue

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Issue card, board and comment documents (work_queue_issue_messages.cjs).

var (
	issueMarker  = regexp.MustCompile(`<!-- gh-aw-work-queue-issue:([^\s>]+) -->`)
	boardMarker  = regexp.MustCompile(`<!-- gh-aw-work-queue-board:([^\s>]+) -->`)
	renderMarker = regexp.MustCompile(`<!-- gh-aw-work-queue-render:([0-9a-f]{16}) -->`)
	// issueInlineBreaks are the backtick and line-break runs inline text drops.
	issueInlineBreaks = regexp.MustCompile("[`\r\n]+")
	issueSubjectRepo  = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)
)

const (
	// issueBoardLabel labels the per-pool board Issue beside the projection label.
	issueBoardLabel = "wq-board"
	// issueCardLayout and issueBoardLayout version the rendered card and board:
	// bumping one rewrites every Issue once.
	issueCardLayout    = 2
	issueBoardLayout   = 2
	issueContinuation  = "continuation:"
	issueCommentsTitle = "Work queue status"
)

// issueReasonPhrases are ledger cancellation reasons in task words.
var issueReasonPhrases = map[string]string{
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

// issueText renders untrusted ledger text for Issues: the sanitizer's allowed
// domains come from the job environment.
type issueText struct{ domains []string }

func newIssueText(getenv func(string) string) issueText {
	return issueText{domains: DefaultAllowedDomains(getenv)}
}

// inline is single-line, sanitized, backtick-free text.
func (t issueText) inline(value string) string {
	value = issueInlineBreaks.ReplaceAllString(stripExecutionProvenance(value, true), " ")
	return SanitizeText(reportTrim(value), SanitizeOptions{AllowedDomains: t.domains})
}

func markedWorkID(body string) string {
	if match := issueMarker.FindStringSubmatch(body); match != nil {
		return match[1]
	}
	return ""
}

func markedBoardPool(body string) string {
	if match := boardMarker.FindStringSubmatch(body); match != nil {
		return match[1]
	}
	return ""
}

func renderedDigest(body string) string {
	if match := renderMarker.FindStringSubmatch(body); match != nil {
		return match[1]
	}
	return ""
}

// issueCommentMarker is the idempotence marker of a projection comment.
func issueCommentMarker(workID, state string) string {
	return "<!-- gh-aw-work-queue:" + workID + ":" + state + " -->"
}

// issueClip cuts text to at most limit code points with an ellipsis.
func issueClip(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return strings.TrimRightFunc(string(runes[:limit-1]), jsWhitespace) + "…"
}

// issueOrdinal is the English ordinal of a positive integer.
func issueOrdinal(n int) string {
	if n%100 >= 11 && n%100 <= 13 {
		return strconv.Itoa(n) + "th"
	}
	suffix := "th"
	if digit := n % 10; digit >= 1 && digit <= 3 {
		suffix = []string{"", "st", "nd", "rd"}[digit]
	}
	return strconv.Itoa(n) + suffix
}

func (t issueText) payloadText(work *WorkState, field string) string {
	var payload map[string]any
	if json.Unmarshal(work.Payload, &payload) != nil {
		return ""
	}
	if value, ok := payload[field].(string); ok {
		return t.inline(value)
	}
	return ""
}

func issueIsContinuation(work *WorkState) bool {
	return strings.HasPrefix(work.NodeKey, issueContinuation)
}

// issueTitle is the task Issue title: the payload title, else the subject, else
// `<pool>: <node key>`; a continuation adds "(follow-up)".
func (t issueText) issueTitle(work *WorkState, config IssuesEnv, normalize reportText) (string, error) {
	followUp := issueIsContinuation(work)
	base := t.payloadText(work, "title")
	if base == "" && work.Subject != nil {
		base = t.inline(work.Subject.Repository + "#" + work.Subject.Number)
	}
	if base == "" && !followUp && work.NodeKey != "root" {
		base = t.inline(work.Pool) + ": " + t.inline(work.NodeKey)
	}
	base = issueClip(base, 200)
	name := base
	switch {
	case base != "" && followUp:
		name = base + " (follow-up)"
	case base == "":
		kind := "task"
		if followUp {
			kind = "follow-up"
		}
		name = t.inline(work.Pool) + " " + kind + " " + work.WorkID[:min(8, len(work.WorkID))]
	}
	return normalize.title(config.TitlePrefix + " " + name)
}

func (t issueText) boardTitle(pool string, config IssuesEnv) string {
	return config.TitlePrefix + " " + t.inline(pool) + " board"
}

// Node constructors (the JavaScript object literals; see writeCardDigestNode).

func issueLiteral(value string) *reportNode {
	return &reportNode{Type: "text", Value: value, Tainted: reportProvenance(false)}
}

func issueLiteralCode(value string) *reportNode {
	return &reportNode{Type: "code", Value: value, Tainted: reportProvenance(false)}
}

func (t issueText) ledgerCode(value string) *reportNode {
	return &reportNode{Type: "code", Value: t.inline(value), Tainted: reportProvenance(true)}
}

func (t issueText) ledgerText(value string) *reportNode {
	return &reportNode{Type: "text", Value: t.inline(value), Tainted: reportProvenance(true)}
}

func issueParagraph(children ...*reportNode) *reportNode {
	return &reportNode{Type: "paragraph", Children: children, Tainted: reportProvenance(false)}
}

func issueStrong(word string) *reportNode {
	return &reportNode{Type: "strong", Children: []*reportNode{issueLiteral(word)}, Tainted: reportProvenance(false)}
}

func issueRef(number string) *reportNode {
	return &reportNode{Type: "issue_reference", Number: number, Tainted: reportProvenance(false)}
}

func issueLink(url string, children ...*reportNode) *reportNode {
	return &reportNode{Type: "link", URL: url, Children: children, Tainted: reportProvenance(false)}
}

func issueHeading(text string) *reportNode {
	return &reportNode{Type: "heading", Level: 3, Children: []*reportNode{issueLiteral(text)}, Tainted: reportProvenance(false)}
}

func issueList(items ...[]*reportNode) *reportNode {
	return &reportNode{Type: "list", Items: items, Tainted: reportProvenance(false)}
}

// issueMarkerNode is a compact <!-- name:value --> marker.
func issueMarkerNode(name, value string) *reportNode {
	return &reportNode{Type: "xml_marker", Name: name, Value: value, hasValue: true, Compact: true, Tainted: reportProvenance(false)}
}

// issueRun is a worker or submitting run: its ID and (when non-zero) attempt.
type issueRun struct {
	RunID      string `json:"run_id"`
	RunAttempt int    `json:"run_attempt,omitempty"`
}

func issueRunLink(repository string, run issueRun, text string) *reportNode {
	url := "https://github.com/" + repository + "/actions/runs/" + run.RunID
	if run.RunAttempt != 0 {
		url += "/attempts/" + strconv.Itoa(run.RunAttempt)
	}
	return issueLink(url, issueLiteral(text))
}

func issueLedgerLink(repository, branch string) *reportNode {
	segments := strings.Split(branch, "/")
	for index, segment := range segments {
		segments[index] = encodeURIComponent(segment)
	}
	return issueLink("https://github.com/"+repository+"/blob/"+strings.Join(segments, "/")+"/work-queue.jsonl", issueLiteralCode("work-queue.jsonl"))
}

// encodeURIComponent is the JavaScript function.
func encodeURIComponent(value string) string {
	var out strings.Builder
	for _, char := range []byte(value) {
		if reportAlnum(char) || strings.IndexByte("-_.!~*'()", char) >= 0 {
			out.WriteByte(char)
		} else {
			fmt.Fprintf(&out, "%%%02X", char)
		}
	}
	return out.String()
}

// issueEndedAttempt is one cancelled Claim of a Work.
type issueEndedAttempt struct {
	Number  int       `json:"number"`
	Reason  string    `json:"reason"`
	Message *string   `json:"message,omitempty"`
	Run     *issueRun `json:"run,omitempty"`
}

// issueBlocker is the first unmet dependency of available Work.
type issueBlocker struct {
	Reason    string    `json:"reason"`
	WorkID    *string   `json:"work_id,omitempty"`
	Issue     *string   `json:"issue,omitempty"`
	Resource  *Resource `json:"resource,omitempty"`
	Condition string    `json:"condition,omitempty"`
}

// issueCardView holds the projection inputs of one card besides its Work.
type issueCardView struct {
	Repository  string              `json:"repository"`
	Branch      string              `json:"branch"`
	Board       *int                `json:"board,omitempty"`
	PoolLabel   string              `json:"poolLabel,omitempty"`
	Position    int                 `json:"position,omitempty"`
	MaxAttempts int                 `json:"maxAttempts"`
	Blocker     *issueBlocker       `json:"blocker,omitempty"`
	ParentIssue *string             `json:"parentIssue,omitempty"`
	Run         *issueRun           `json:"run,omitempty"`
	Creator     *Actor              `json:"creator,omitempty"`
	Attempts    []issueEndedAttempt `json:"attempts,omitempty"`
}

func (t issueText) resourceRef(resource Resource, repository string) *reportNode {
	if resource.Repository == repository {
		return issueRef(resource.Number)
	}
	return t.ledgerText(resource.Repository + "#" + resource.Number)
}

func (t issueText) taskRef(issue *string, workID string) []*reportNode {
	if issue != nil {
		return []*reportNode{issueRef(*issue)}
	}
	return []*reportNode{issueLiteral("task "), t.ledgerCode(workID[:min(8, len(workID))])}
}

func issueFinishedOn(work *WorkState) string {
	if work.Attempts == 0 {
		return "on the first try"
	}
	return "on attempt " + strconv.Itoa(work.Attempts+1)
}

func (t issueText) reasonPhrase(reason string) *reportNode {
	if phrase, ok := issueReasonPhrases[reason]; ok {
		return issueLiteral(phrase)
	}
	if reason == "" {
		reason = "unknown"
	}
	return t.ledgerCode(reason)
}

func (t issueText) attemptItem(attempt issueEndedAttempt, repository string) []*reportNode {
	line := issueParagraph(issueStrong("Attempt "+strconv.Itoa(attempt.Number)), issueLiteral(" ended: "), t.reasonPhrase(attempt.Reason))
	if attempt.Run != nil {
		line.Children = append(line.Children, issueLiteral(" · "), issueRunLink(repository, *attempt.Run, "worker run"))
	}
	if attempt.Message == nil {
		return []*reportNode{line}
	}
	return []*reportNode{line, {Type: "quote", Children: []*reportNode{issueParagraph(t.ledgerText(*attempt.Message))}, Tainted: reportProvenance(false)}}
}

func (t issueText) waitingOn(blocker issueBlocker, repository string) []*reportNode {
	workID := ""
	if blocker.WorkID != nil {
		workID = *blocker.WorkID
	}
	switch blocker.Reason {
	case "dependency_pending":
		return append(append([]*reportNode{issueLiteral("for ")}, t.taskRef(blocker.Issue, workID)...), issueLiteral(" to finish"))
	case "dependency_failed":
		return append(append([]*reportNode{issueLiteral("blocked because ")}, t.taskRef(blocker.Issue, workID)...), issueLiteral(" was cancelled or removed"))
	case "external_unobserved", "external_waiting":
		if blocker.Condition == "approved" {
			return []*reportNode{issueLiteral("for approval on "), t.resourceRef(*blocker.Resource, repository)}
		}
		return []*reportNode{issueLiteral("for "), t.resourceRef(*blocker.Resource, repository), issueLiteral(" to be " + blocker.Condition)}
	}
	return []*reportNode{issueLiteral("on its dependencies")}
}

func (t issueText) headline(work *WorkState, view issueCardView) *reportNode {
	switch work.State {
	case "available":
		if view.Blocker != nil {
			return issueParagraph(append([]*reportNode{issueStrong("Waiting"), issueLiteral(" · ")}, t.waitingOn(*view.Blocker, view.Repository)...)...)
		}
		place := ""
		if view.Position == 1 {
			place = " · next in line"
		} else if view.Position > 1 {
			place = " · " + issueOrdinal(view.Position) + " in line"
		}
		retry := ""
		if work.Attempts > 0 {
			retry = fmt.Sprintf(" · attempt %d of %d next", work.Attempts+1, view.MaxAttempts)
		}
		return issueParagraph(issueStrong("Queued"), issueLiteral(fmt.Sprintf("%s · priority %d%s", place, work.Priority, retry)))
	case "claimed":
		line := issueParagraph(issueStrong("Running"), issueLiteral(fmt.Sprintf(" · attempt %d of %d", work.Attempts+1, view.MaxAttempts)))
		if view.Run != nil {
			line.Children = append(line.Children, issueLiteral(" · "), issueRunLink(view.Repository, *view.Run, "watch the run"))
		}
		return line
	case "completed":
		return issueParagraph(issueStrong("Done"), issueLiteral(" · finished "+issueFinishedOn(work)))
	}
	return issueParagraph(issueStrong("Not planned"), issueLiteral(" · "), t.reasonPhrase(work.CancellationReason))
}

func (t issueText) boardLink(work *WorkState, view issueCardView) []*reportNode {
	if view.Board != nil {
		return []*reportNode{issueParagraph(issueLink(fmt.Sprintf("https://github.com/%s/issues/%d", view.Repository, *view.Board), issueLiteral("View the "), t.ledgerText(work.Pool), issueLiteral(" board")))}
	}
	if view.PoolLabel != "" {
		url := "https://github.com/" + view.Repository + "/issues?q=" + encodeURIComponent(`is:issue label:"`+view.PoolLabel+`"`)
		return []*reportNode{issueParagraph(issueLink(url, issueLiteral("View all "), t.ledgerText(work.Pool), issueLiteral(" tasks")))}
	}
	return nil
}

func (t issueText) subjectItems(work *WorkState) [][]*reportNode {
	if work.Subject == nil {
		return nil
	}
	repository := t.inline(work.Subject.Repository)
	number := work.Subject.Number
	if issueSubjectRepo.MatchString(repository) && reportIssueNumber.MatchString(number) {
		return [][]*reportNode{{issueParagraph(issueLiteral("Subject: "), t.ledgerText(repository), &reportNode{Type: "issue_reference", Number: number, Tainted: reportProvenance(true)})}}
	}
	return [][]*reportNode{{issueParagraph(issueLiteral("Subject: "), t.ledgerCode(work.Subject.Repository+"#"+work.Subject.Number))}}
}

// cardBlocks is the task card content without its markers.
func (t issueText) cardBlocks(work *WorkState, view issueCardView) []*reportNode {
	repository := view.Repository
	blocks := []*reportNode{t.headline(work, view)}
	intent := t.payloadText(work, "description")
	if intent == "" {
		intent = t.payloadText(work, "task")
	}
	if intent == "" {
		intent = t.payloadText(work, "plan")
	}
	if intent != "" {
		blocks = append(blocks, issueParagraph(&reportNode{Type: "text", Value: issueClip(intent, 300), Tainted: reportProvenance(true)}))
	}
	blocks = append(blocks, t.boardLink(work, view)...)
	if issueIsContinuation(work) {
		follows := append(append([]*reportNode{issueLiteral("Follows up on ")}, t.taskRef(view.ParentIssue, strings.TrimPrefix(work.NodeKey, issueContinuation))...), issueLiteral("."))
		blocks = append(blocks, issueParagraph(follows...))
		if work.Continuation != nil && reportTrim(work.Continuation.Message) != "" {
			blocks = append(blocks, &reportNode{
				Type: "details", Summary: "Handoff from the previous run", Tainted: reportProvenance(false),
				Children: []*reportNode{{Type: "code_block", Language: "text", Value: stripExecutionProvenance(work.Continuation.Message, true), Tainted: reportProvenance(true)}},
			})
		}
	}
	if len(work.Steering) > 0 {
		items := make([][]*reportNode, len(work.Steering))
		for index, entry := range work.Steering {
			items[index] = []*reportNode{issueParagraph(t.ledgerText(entry.Message))}
		}
		blocks = append(blocks, issueHeading("Steering"), issueList(items...))
	}
	if len(view.Attempts) > 0 {
		items := make([][]*reportNode, len(view.Attempts))
		for index, attempt := range view.Attempts {
			items[index] = t.attemptItem(attempt, repository)
		}
		blocks = append(blocks, issueHeading("Earlier attempts"), issueList(items...))
	}
	if work.State == "available" || work.State == "claimed" {
		steer := " comment on this Issue. Comments from people with write access reach the next attempt; 👀 means it was recorded, 😕 that it was rejected."
		cancel := " close this Issue."
		if work.State == "claimed" {
			steer += " The running attempt keeps its original instructions."
			cancel += " The running worker is not stopped, but it can no longer complete the task."
		}
		blocks = append(blocks, issueHeading("What you can do"), issueList(
			[]*reportNode{issueParagraph(issueStrong("Steer it:"), issueLiteral(steer))},
			[]*reportNode{issueParagraph(issueStrong("Cancel it:"), issueLiteral(cancel))},
		))
	}
	items := [][]*reportNode{
		{issueParagraph(issueLiteral("Work: "), t.ledgerCode(work.WorkID))},
		{issueParagraph(issueLiteral("Graph: "), t.ledgerCode(work.GraphID), issueLiteral(" · node: "), t.ledgerCode(work.NodeKey))},
		{issueParagraph(issueLiteral("Pool: "), t.ledgerCode(work.Pool), issueLiteral(" · worker: "), t.ledgerCode(work.WorkerProfile))},
	}
	items = append(items, t.subjectItems(work)...)
	if creator := view.Creator; creator != nil {
		name := creator.Workflow
		if name == "" {
			name = creator.Role
		}
		submitted := []*reportNode{issueLiteral("Submitted by: "), t.ledgerCode(name)}
		if creator.RunID != "" {
			submitted = append(submitted, issueLiteral(" · "), issueRunLink(repository, issueRun{RunID: creator.RunID, RunAttempt: creator.RunAttempt}, "run "+creator.RunID))
		}
		items = append(items, []*reportNode{issueParagraph(submitted...)})
	}
	items = append(items, []*reportNode{issueParagraph(issueLiteral("Ledger: "), issueLedgerLink(repository, view.Branch))})
	return append(blocks, &reportNode{Type: "details", Summary: "Technical details", Children: []*reportNode{issueList(items...)}, Tainted: reportProvenance(false)})
}

// cardDigest digests everything a card shows (its blocks before normalization,
// serialized as JSON.stringify serializes the JavaScript objects) and its title.
func cardDigest(blocks []*reportNode, title string) string {
	var out strings.Builder
	out.WriteString(`{"layout":` + strconv.Itoa(issueCardLayout) + `,"title":`)
	writeJSString(&out, title)
	out.WriteString(`,"blocks":`)
	writeCardDigestNodes(&out, blocks)
	out.WriteByte('}')
	sum := sha256.Sum256([]byte(out.String()))
	return hex.EncodeToString(sum[:])[:16]
}

func writeCardDigestNodes(out *strings.Builder, nodes []*reportNode) {
	out.WriteByte('[')
	for index, node := range nodes {
		if index > 0 {
			out.WriteByte(',')
		}
		writeCardDigestNode(out, node)
	}
	out.WriteByte(']')
}

// writeCardDigestNode writes a card node with the key order of its JavaScript constructor.
func writeCardDigestNode(out *strings.Builder, node *reportNode) {
	key := func(name string) { out.WriteString(`,"` + name + `":`) }
	out.WriteString(`{"type":`)
	writeJSString(out, node.Type)
	switch node.Type {
	case "text", "code":
		key("value")
		writeJSString(out, node.Value)
	case "issue_reference":
		key("number")
		writeJSString(out, node.Number)
	case "link":
		key("url")
		writeJSString(out, node.URL)
		key("children")
		writeCardDigestNodes(out, node.Children)
	case "heading":
		key("level")
		out.WriteString(strconv.Itoa(node.Level))
		key("children")
		writeCardDigestNodes(out, node.Children)
	case "list":
		key("ordered")
		out.WriteString(strconv.FormatBool(node.Ordered))
		key("items")
		out.WriteByte('[')
		for index, item := range node.Items {
			if index > 0 {
				out.WriteByte(',')
			}
			writeCardDigestNodes(out, item)
		}
		out.WriteByte(']')
	case "details":
		key("summary")
		writeJSString(out, node.Summary)
		key("children")
		writeCardDigestNodes(out, node.Children)
	case "code_block":
		key("language")
		writeJSString(out, node.Language)
		key("value")
		writeJSString(out, node.Value)
	default:
		key("children")
		writeCardDigestNodes(out, node.Children)
	}
	if node.Tainted != nil {
		key("agentTainted")
		out.WriteString(strconv.FormatBool(*node.Tainted))
	}
	out.WriteByte('}')
}

// issueBody is the card body: its blocks, the Work marker and the render digest.
func (t issueText) issueBody(work *WorkState, view issueCardView, title string) []*reportNode {
	blocks := t.cardBlocks(work, view)
	return append(blocks, issueMarkerNode("gh-aw-work-queue-issue", work.WorkID), issueMarkerNode("gh-aw-work-queue-render", cardDigest(blocks, title)))
}

// issueBoardContent is one pool's board: its title, kanban view, digest and tail.
type issueBoardContent struct {
	Title, View, Digest string
	Tail                []*reportNode
}

func (t issueText) boardContent(state Projection, pool string, config IssuesEnv, repository, branch string) issueBoardContent {
	title := t.boardTitle(pool, config)
	view := RenderPool(state, pool)
	sum := sha256.Sum256([]byte(strconv.Itoa(issueBoardLayout) + "\n" + title + "\n" + view))
	digest := hex.EncodeToString(sum[:])[:16]
	return issueBoardContent{Title: title, View: view, Digest: digest, Tail: []*reportNode{
		issueParagraph(
			issueLiteral("Each card links to its task Issue: comment there to steer the task's next attempt, or close it to take the task off the queue. "),
			issueLiteralCode("P1"), issueLiteral(" is dispatched before "), issueLiteralCode("P5"), issueLiteral("; "), issueLiteralCode("blocked"),
			issueLiteral(" tasks wait on another task. Done and Not planned tasks stay listed until the next ledger checkpoint."),
		),
		issueParagraph(issueLiteral("Ledger: "), issueLedgerLink(repository, branch)),
		issueMarkerNode("gh-aw-work-queue-board", pool),
		issueMarkerNode("gh-aw-work-queue-render", digest),
	}}
}

// boardViewBlocks imports a RenderPool kanban view as report blocks: its table
// (an Issue reference `#N`, code spans and text per cell) or its one paragraph.
func boardViewBlocks(view string) []*reportNode {
	lines := strings.Split(strings.TrimSuffix(view, "\n"), "\n")
	if !strings.HasPrefix(lines[0], "| ") {
		blocks := []*reportNode{}
		for _, line := range lines {
			if reportTrim(line) != "" {
				blocks = append(blocks, &reportNode{Type: "paragraph", Children: boardCellInlines(line), Tainted: reportProvenance(false)})
			}
		}
		return blocks
	}
	cells := func(line string) [][]*reportNode {
		parts := strings.Split(strings.TrimSuffix(strings.TrimPrefix(line, "| "), " |"), " | ")
		result := make([][]*reportNode, len(parts))
		for index, part := range parts {
			result[index] = boardCellInlines(reportTrim(part))
		}
		return result
	}
	table := &reportNode{Type: "table", Headers: cells(lines[0]), Tainted: reportProvenance(false)}
	for _, line := range lines[2:] {
		table.Rows = append(table.Rows, cells(line))
	}
	return []*reportNode{table}
}

var boardCellToken = regexp.MustCompile("`[^`]*`|#[1-9][0-9]*")

// boardCellInlines splits rendered kanban text into code spans, Issue references and text.
func boardCellInlines(text string) []*reportNode {
	nodes := []*reportNode{}
	last := 0
	for _, span := range boardCellToken.FindAllStringIndex(text, -1) {
		if span[0] > last {
			nodes = append(nodes, issueLiteral(text[last:span[0]]))
		}
		token := text[span[0]:span[1]]
		if strings.HasPrefix(token, "#") {
			nodes = append(nodes, issueRef(token[1:]))
		} else {
			nodes = append(nodes, issueLiteralCode(token[1:len(token)-1]))
		}
		last = span[1]
	}
	if last < len(text) {
		nodes = append(nodes, issueLiteral(text[last:]))
	}
	return nodes
}

func claimComment(work *WorkState, claim *ClaimState, dispatch *DispatchState, repository string, maxAttempts int) []*reportNode {
	run := fmt.Sprintf("https://github.com/%s/actions/runs/%s/attempts/%d", repository, dispatch.Run.RunID, dispatch.Run.RunAttempt)
	return []*reportNode{
		issueParagraph(issueLiteral("🏃 "), issueStrong(fmt.Sprintf("Attempt %d of %d started", work.Attempts+1, maxAttempts)), issueLiteral(" · "), issueLink(run, issueLiteral("watch the worker run"))),
		issueMarkerNode("gh-aw-work-queue", work.WorkID+":claim-"+claim.ClaimID),
	}
}

func (t issueText) terminalComment(work *WorkState) []*reportNode {
	outcome := issueParagraph(issueLiteral("🚫 "), issueStrong("Not planned:"), issueLiteral(" "), t.reasonPhrase(work.CancellationReason), issueLiteral("."))
	if work.State == "completed" {
		outcome = issueParagraph(issueLiteral("🎉 "), issueStrong("Done!"), issueLiteral(" Finished "+issueFinishedOn(work)+"."))
	}
	return []*reportNode{outcome, issueMarkerNode("gh-aw-work-queue", work.WorkID+":"+work.State)}
}

func orphanComment(workID string) []*reportNode {
	return []*reportNode{issueParagraph(issueLiteral("🧹 This task is no longer in the work queue, so this Issue is closed.")), issueMarkerNode("gh-aw-work-queue", workID+":orphaned")}
}

func duplicateComment(workID, card string) []*reportNode {
	return []*reportNode{
		issueParagraph(issueLiteral("🧹 This Issue duplicates "), issueRef(card), issueLiteral(", the card of the same task, so it is closed.")),
		issueMarkerNode("gh-aw-work-queue", workID+":duplicate"),
	}
}

// issueFooterContext is the Actions context of the run attribution footer.
type issueFooterContext struct {
	Workflow   string `json:"workflow"`
	ServerURL  string `json:"serverUrl"`
	RunID      string `json:"runId"`
	RunAttempt string `json:"runAttempt"`
	Owner      string `json:"owner"`
	Repo       string `json:"repo"`
}

// issueWorkflowName is the attribution name of this run.
func issueWorkflowName(getenv func(string) string) string {
	for _, name := range []string{getenv("GH_AW_WORKFLOW_NAME"), getenv("GITHUB_WORKFLOW")} {
		if name != "" {
			return name
		}
	}
	return "Work queue"
}

// issueFooterContextOf is the @actions/github context of the job environment.
func issueFooterContextOf(getenv func(string) string) issueFooterContext {
	owner, repo, _ := strings.Cut(getenv("GITHUB_REPOSITORY"), "/")
	return issueFooterContext{Workflow: getenv("GITHUB_WORKFLOW"), ServerURL: getenv("GITHUB_SERVER_URL"), RunID: jsParseInt(getenv("GITHUB_RUN_ID")), RunAttempt: jsParseInt(getenv("GITHUB_RUN_ATTEMPT")), Owner: owner, Repo: repo}
}

// workQueueFooter is the run attribution of projector Issues and comments:
// `> Generated by [<workflow>](<run>)` and the agentic-workflow marker.
func workQueueFooter(context issueFooterContext, getenv func(string) string) []*reportNode {
	workflowName := getenv("GH_AW_WORKFLOW_NAME")
	if workflowName == "" {
		workflowName = context.Workflow
	}
	if workflowName == "" {
		workflowName = issueWorkflowName(getenv)
	}
	server := context.ServerURL
	if server == "" {
		server = getenv("GITHUB_SERVER_URL")
	}
	if server == "" {
		server = "https://github.com"
	}
	server = strings.TrimRight(server, "/")
	runID := context.RunID
	if runID == "" || runID == "0" || runID == "NaN" {
		runID = getenv("GITHUB_RUN_ID")
		if runID == "" {
			runID = "undefined"
		}
	}
	attempt := context.RunAttempt
	if attempt == "" || attempt == "0" || attempt == "NaN" {
		attempt = getenv("GITHUB_RUN_ATTEMPT")
	}
	runURL := server + "/" + context.Owner + "/" + context.Repo + "/actions/runs/" + runID
	if attempt != "" {
		runURL += "/attempts/" + attempt
	}
	fields := agenticWorkflowMetadata(workflowName, runURL, getenv)
	return []*reportNode{
		{Type: "quote", Tainted: reportProvenance(false), Children: []*reportNode{issueParagraph(issueLiteral("Generated by "), issueLink(runURL, issueLiteral(workflowName)))}},
		{Type: "xml_marker", Name: fields[0].Key, Value: fields[0].Value, hasValue: true, Fields: fields[1:], Tainted: reportProvenance(false)},
	}
}

// issueDocuments renders the projector's Issue and comment bodies for one job
// environment: sanitized ledger text, the attribution footer and provenance.
type issueDocuments struct {
	getenv       func(string) string
	text         issueText
	report       reportText
	context      issueFooterContext
	workflowName string
}

// newIssueDocuments binds rendering to an environment; environ lists its variable names.
func newIssueDocuments(getenv func(string) string, environ []string) issueDocuments {
	context := issueFooterContextOf(getenv)
	workflowName := getenv("GH_AW_WORKFLOW_NAME")
	if workflowName == "" {
		workflowName = context.Workflow
	}
	if workflowName == "" {
		workflowName = issueWorkflowName(getenv)
	}
	return issueDocuments{getenv: getenv, text: newIssueText(getenv), report: reportText{secrets: redactSecretValues(getenv, environ)}, context: context, workflowName: workflowName}
}

func (d issueDocuments) footer() []*reportNode { return workQueueFooter(d.context, d.getenv) }

// issue renders an Issue of title and blocks (plus footer) with provenance.
func (d issueDocuments) issue(title string, blocks []*reportNode) (string, string, error) {
	document, err := appendReportProvenance(report{Title: title, Children: append(slices.Clone(blocks), d.footer()...)}, d.workflowName, d.getenv)
	if err != nil {
		return "", "", err
	}
	return d.report.renderIssue(document)
}

// comment renders a projector comment of blocks (plus footer) with provenance.
func (d issueDocuments) comment(blocks []*reportNode) (string, error) {
	document, err := appendReportProvenance(report{Title: issueCommentsTitle, Children: append(slices.Clone(blocks), d.footer()...)}, d.workflowName, d.getenv)
	if err != nil {
		return "", err
	}
	_, body, err := d.report.renderSized(document, reportMaxBody)
	return body, err
}

// board renders a pool's board Issue: its kanban view, tail and footer.
func (d issueDocuments) board(content issueBoardContent) (string, string, error) {
	return d.issue(content.Title, append(boardViewBlocks(content.View), content.Tail...))
}

// card renders a task card: its title, body and digest.
func (d issueDocuments) card(work *WorkState, view issueCardView, config IssuesEnv) (string, string, error) {
	title, err := d.text.issueTitle(work, config, d.report)
	if err != nil {
		return "", "", err
	}
	return d.issue(title, d.text.issueBody(work, view, title))
}
