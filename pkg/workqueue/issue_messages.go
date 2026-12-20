//go:build !js && !wasm

package workqueue

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/github/gh-aw/pkg/workqueue/protocol"
)

// Issue card, board and comment documents.

var (
	issueMarker  = regexp.MustCompile(`<!-- gh-aw-work-queue-issue:([^\s>]+) -->`)
	boardMarker  = regexp.MustCompile(`<!-- gh-aw-work-queue-board:([^\s>]+) -->`)
	renderMarker = regexp.MustCompile(`<!-- gh-aw-work-queue-render:([0-9a-f]{16}) -->`)
	// issueInlineBreaks are the backtick and line-break runs inline text drops.
	issueInlineBreaks = regexp.MustCompile("[`\r\n]+")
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

// issueText renders untrusted ledger text for Issues: the sanitizer's allowed
// domains come from the job environment.
type issueText struct{ domains []string }

func newIssueText(getenv func(string) string) issueText {
	return issueText{domains: defaultAllowedDomains(getenv)}
}

// inline is single-line, sanitized, backtick-free text.
func (t issueText) inline(value string) string {
	value = issueInlineBreaks.ReplaceAllString(stripExecutionProvenance(value, true), " ")
	return sanitizeText(reportTrim(value), sanitizeOptions{AllowedDomains: t.domains})
}

// lastMarker is the value of the last marker of body: the projector writes its
// markers after every ledger-origin block.
func lastMarker(marker *regexp.Regexp, body string) string {
	if matches := marker.FindAllStringSubmatch(body, -1); matches != nil {
		return matches[len(matches)-1][1]
	}
	return ""
}

func markedWorkID(body string) string { return lastMarker(issueMarker, body) }

func markedBoardPool(body string) string { return lastMarker(boardMarker, body) }

func renderedDigest(body string) string { return lastMarker(renderMarker, body) }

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
	return strings.TrimRightFunc(string(runes[:limit-1]), protocol.IsSpace) + "…"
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

func (t issueText) payloadText(work *protocol.WorkState, field string) string {
	var payload map[string]any
	if json.Unmarshal(work.Payload, &payload) != nil {
		return ""
	}
	if value, ok := payload[field].(string); ok {
		return t.inline(value)
	}
	return ""
}

func issueIsContinuation(work *protocol.WorkState) bool {
	return strings.HasPrefix(work.NodeKey, issueContinuation)
}

// issueTitle is the task Issue title: the payload title, else the subject, else
// `<pool>: <node key>`; a continuation adds "(follow-up)".
func (t issueText) issueTitle(work *protocol.WorkState, config IssuesEnv, normalize reportText) (string, error) {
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

// text appends ledger-origin text, sanitized to one line.
func (t issueText) text(l *line, value string) { l.ledger(t.inline(value)) }

// code appends ledger-origin text, sanitized to one line, as a code span.
func (t issueText) code(l *line, value string) { l.ledgerCode(t.inline(value)) }

// issueRun is a worker or submitting run: its ID and (when non-zero) attempt.
type issueRun struct {
	RunID      string `json:"run_id"`
	RunAttempt int    `json:"run_attempt,omitempty"`
}

func issueRunLink(l *line, repository string, run issueRun, text string) {
	url := "https://github.com/" + repository + "/actions/runs/" + run.RunID
	if run.RunAttempt != 0 {
		url += "/attempts/" + strconv.Itoa(run.RunAttempt)
	}
	l.link(url, func(l *line) { l.trusted(text) })
}

func issueLedgerLink(l *line, repository, branch string) {
	segments := strings.Split(branch, "/")
	for index, segment := range segments {
		segments[index] = encodeURIComponent(segment)
	}
	l.trusted("Ledger: ").link("https://github.com/"+repository+"/blob/"+strings.Join(segments, "/")+"/work-queue.jsonl", func(l *line) { l.code("work-queue.jsonl") })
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
	Reason    string             `json:"reason"`
	WorkID    *string            `json:"work_id,omitempty"`
	Issue     *string            `json:"issue,omitempty"`
	Resource  *protocol.Resource `json:"resource,omitempty"`
	Condition string             `json:"condition,omitempty"`
}

// issueCardBlocker is one Work predecessor of a card's Work: its local task
// Issue number when it has one, and its Work state, empty once removed.
type issueCardBlocker struct {
	WorkID string  `json:"work_id"`
	Issue  *string `json:"issue,omitempty"`
	State  string  `json:"state,omitempty"`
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
	BlockedBy   []issueCardBlocker  `json:"blockedBy,omitempty"`
	ParentIssue *string             `json:"parentIssue,omitempty"`
	Run         *issueRun           `json:"run,omitempty"`
	Creator     *protocol.Actor     `json:"creator,omitempty"`
	Attempts    []issueEndedAttempt `json:"attempts,omitempty"`
}

func (t issueText) resourceRef(l *line, resource protocol.Resource, repository string) {
	if resource.Repository == repository {
		l.ref(resource.Number)
		return
	}
	t.text(l, resource.Repository+"#"+resource.Number)
}

func (t issueText) taskRef(l *line, issue *string, workID string) {
	if issue != nil {
		l.ref(*issue)
		return
	}
	l.trusted("task ")
	t.code(l, workID[:min(8, len(workID))])
}

// blockedBy lists the Work predecessors of a card's Work and where each stands.
func (t issueText) blockedBy(m *markdown, blockers []issueCardBlocker) {
	if len(blockers) == 0 {
		return
	}
	m.heading("Blocked by")
	items := make([]func(*markdown), len(blockers))
	for index, blocker := range blockers {
		standing := "cancelled or removed"
		switch {
		case protocol.PendingWork(blocker.State):
			standing = "pending"
		case blocker.State == "completed":
			standing = "done"
		}
		items[index] = func(m *markdown) {
			m.paragraph(func(l *line) {
				t.taskRef(l, blocker.Issue, blocker.WorkID)
				l.trusted(" · " + standing)
			})
		}
	}
	m.list(items...)
}

func issueFinishedOn(work *protocol.WorkState) string {
	if work.Attempts == 0 {
		return "on the first try"
	}
	return "on attempt " + strconv.Itoa(work.Attempts+1)
}

func (t issueText) reasonPhrase(l *line, reason string) {
	if phrase, ok := reasonPhrases[reason]; ok {
		l.trusted(phrase)
		return
	}
	t.code(l, cmp.Or(reason, "unknown"))
}

func (t issueText) attemptItem(attempt issueEndedAttempt, repository string) func(*markdown) {
	return func(m *markdown) {
		m.paragraph(func(l *line) {
			l.strong("Attempt " + strconv.Itoa(attempt.Number)).trusted(" ended: ")
			t.reasonPhrase(l, attempt.Reason)
			if attempt.Run != nil {
				l.trusted(" · ")
				issueRunLink(l, repository, *attempt.Run, "worker run")
			}
		})
		if attempt.Message != nil {
			m.quote(func(m *markdown) { m.paragraph(func(l *line) { t.text(l, *attempt.Message) }) })
		}
	}
}

func (t issueText) waitingOn(l *line, blocker issueBlocker, repository string) {
	workID := ""
	if blocker.WorkID != nil {
		workID = *blocker.WorkID
	}
	switch blocker.Reason {
	case "dependency_pending":
		l.trusted("for ")
		t.taskRef(l, blocker.Issue, workID)
		l.trusted(" to finish")
	case "dependency_failed":
		l.trusted("blocked because ")
		t.taskRef(l, blocker.Issue, workID)
		l.trusted(" was cancelled or removed")
	case "external_unobserved", "external_waiting":
		if blocker.Condition == "approved" {
			l.trusted("for approval on ")
			t.resourceRef(l, *blocker.Resource, repository)
			return
		}
		l.trusted("for ")
		t.resourceRef(l, *blocker.Resource, repository)
		l.trusted(" to be " + blocker.Condition)
	default:
		l.trusted("on its dependencies")
	}
}

func (t issueText) headline(l *line, work *protocol.WorkState, view issueCardView) {
	switch work.State {
	case "available":
		if view.Blocker != nil {
			l.strong("Waiting").trusted(" · ")
			t.waitingOn(l, *view.Blocker, view.Repository)
			return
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
		l.strong("Queued").trusted(fmt.Sprintf("%s · priority %d%s", place, work.Priority, retry))
	case "claimed":
		l.strong("Running").trusted(fmt.Sprintf(" · attempt %d of %d", work.Attempts+1, view.MaxAttempts))
		if view.Run != nil {
			l.trusted(" · ")
			issueRunLink(l, view.Repository, *view.Run, "watch the run")
		}
	case "completed":
		l.strong("Done").trusted(" · finished " + issueFinishedOn(work))
	default:
		l.strong("Not planned").trusted(" · ")
		t.reasonPhrase(l, work.CancellationReason)
	}
}

func (t issueText) boardLink(m *markdown, work *protocol.WorkState, view issueCardView) {
	url, before, after := "", "View all ", " tasks"
	switch {
	case view.Board != nil:
		url, before, after = fmt.Sprintf("https://github.com/%s/issues/%d", view.Repository, *view.Board), "View the ", " board"
	case view.PoolLabel != "":
		url = "https://github.com/" + view.Repository + "/issues?q=" + encodeURIComponent(`is:issue label:"`+view.PoolLabel+`"`)
	default:
		return
	}
	m.paragraph(func(l *line) {
		l.link(url, func(l *line) {
			l.trusted(before)
			t.text(l, work.Pool)
			l.trusted(after)
		})
	})
}

func (t issueText) subject(l *line, work *protocol.WorkState) {
	l.trusted("Subject: ")
	repository := t.inline(work.Subject.Repository)
	if number := work.Subject.Number; canonicalRepositoryPattern.MatchString(repository) && protocol.DecimalPattern.MatchString(number) {
		t.text(l, repository)
		l.ref(number)
		return
	}
	t.code(l, work.Subject.Repository+"#"+work.Subject.Number)
}

// cardBlocks writes the task card content without its markers. Ledger-origin
// sections come in the order the size guard cuts them last first.
func (t issueText) cardBlocks(m *markdown, work *protocol.WorkState, view issueCardView) {
	repository := view.Repository
	m.paragraph(func(l *line) { t.headline(l, work, view) })
	intent := cmp.Or(t.payloadText(work, "description"), t.payloadText(work, "task"), t.payloadText(work, "plan"))
	m.section(func(m *markdown) { m.paragraph(func(l *line) { l.ledger(issueClip(intent, 300)) }) })
	t.boardLink(m, work, view)
	t.blockedBy(m, view.BlockedBy)
	if issueIsContinuation(work) {
		m.paragraph(func(l *line) {
			l.trusted("Follows up on ")
			t.taskRef(l, view.ParentIssue, strings.TrimPrefix(work.NodeKey, issueContinuation))
			l.trusted(".")
		})
		if work.Continuation != nil {
			m.section(func(m *markdown) {
				m.details("Handoff from the previous run", func(m *markdown) {
					m.ledgerCodeBlock("text", stripExecutionProvenance(work.Continuation.Message, true))
				})
			})
		}
	}
	if len(work.Steering) > 0 {
		m.section(func(m *markdown) {
			m.heading("Steering")
			items := make([]func(*markdown), len(work.Steering))
			for index, entry := range work.Steering {
				items[index] = func(m *markdown) { m.paragraph(func(l *line) { t.text(l, entry.Message) }) }
			}
			m.list(items...)
		})
	}
	if len(view.Attempts) > 0 {
		m.section(func(m *markdown) {
			m.heading("Earlier attempts")
			items := make([]func(*markdown), len(view.Attempts))
			for index, attempt := range view.Attempts {
				items[index] = t.attemptItem(attempt, repository)
			}
			m.list(items...)
		})
	}
	if work.State == "available" || work.State == "claimed" {
		steer := " comment on this Issue. Comments from people with write access reach the next attempt; 👀 means it was recorded, 😕 that it was rejected."
		cancel := " close this Issue."
		if work.State == "claimed" {
			steer += " The running attempt keeps its original instructions."
			cancel += " The running worker is not stopped, but it can no longer complete the task."
		}
		m.heading("What you can do")
		m.list(
			func(m *markdown) { m.paragraph(func(l *line) { l.strong("Steer it:").trusted(steer) }) },
			func(m *markdown) { m.paragraph(func(l *line) { l.strong("Cancel it:").trusted(cancel) }) },
		)
	}
	m.details("Technical details", func(m *markdown) {
		items := []func(*markdown){
			func(m *markdown) { m.paragraph(func(l *line) { l.trusted("Work: "); t.code(l, work.WorkID) }) },
			func(m *markdown) {
				m.paragraph(func(l *line) {
					l.trusted("Graph: ")
					t.code(l, work.GraphID)
					l.trusted(" · node: ")
					t.code(l, work.NodeKey)
				})
			},
			func(m *markdown) {
				m.paragraph(func(l *line) {
					l.trusted("Pool: ")
					t.code(l, work.Pool)
					l.trusted(" · worker: ")
					t.code(l, work.WorkerProfile)
				})
			},
		}
		if work.Subject != nil {
			items = append(items, func(m *markdown) { m.paragraph(func(l *line) { t.subject(l, work) }) })
		}
		if creator := view.Creator; creator != nil {
			items = append(items, func(m *markdown) {
				m.paragraph(func(l *line) {
					l.trusted("Submitted by: ")
					t.code(l, cmp.Or(creator.Workflow, creator.Role))
					if creator.RunID != "" {
						l.trusted(" · ")
						issueRunLink(l, repository, issueRun{RunID: creator.RunID, RunAttempt: creator.RunAttempt}, "run "+creator.RunID)
					}
				})
			})
		}
		items = append(items, func(m *markdown) { m.paragraph(func(l *line) { issueLedgerLink(l, repository, view.Branch) }) })
		m.list(items...)
	})
}

// cardDigest digests a card's rendered content and its title.
func cardDigest(content, title string) string {
	sum := sha256.Sum256([]byte(strconv.Itoa(issueCardLayout) + "\n" + title + "\n" + content))
	return hex.EncodeToString(sum[:])[:16]
}

// issueBoardContent is one pool's board: its title, kanban view and digest.
type issueBoardContent struct {
	Title, View, Digest      string
	pool, repository, branch string
}

func (t issueText) boardContent(state protocol.Projection, pool string, config IssuesEnv, repository, branch string) issueBoardContent {
	title := t.boardTitle(pool, config)
	view := renderPool(state, pool)
	sum := sha256.Sum256([]byte(strconv.Itoa(issueBoardLayout) + "\n" + title + "\n" + view))
	return issueBoardContent{Title: title, View: view, Digest: hex.EncodeToString(sum[:])[:16], pool: pool, repository: repository, branch: branch}
}

// boardBlocks writes a board: its kanban view, legend, ledger link and markers.
func (content issueBoardContent) boardBlocks(m *markdown) {
	lines := strings.Split(strings.TrimSuffix(content.View, "\n"), "\n")
	if strings.HasPrefix(lines[0], "| ") {
		rows := [][]func(*line){boardCells(lines[0])}
		for _, text := range lines[2:] {
			rows = append(rows, boardCells(text))
		}
		m.table(rows)
	} else {
		for _, text := range lines {
			m.paragraph(boardCell(text))
		}
	}
	m.paragraph(func(l *line) {
		l.trusted("Each card links to its task Issue: comment there to steer the task's next attempt, or close it to take the task off the queue. ").
			code("P1").trusted(" is dispatched before ").code("P5").trusted("; ").code("blocked").
			trusted(" tasks wait on another task. Done and Not planned tasks stay listed until the next ledger checkpoint.")
	})
	m.paragraph(func(l *line) { issueLedgerLink(l, content.repository, content.branch) })
	m.marker("gh-aw-work-queue-board", content.pool)
	m.marker("gh-aw-work-queue-render", content.Digest)
}

// boardCells splits a RenderPool table row into cells.
func boardCells(text string) []func(*line) {
	parts := strings.Split(strings.TrimSuffix(strings.TrimPrefix(text, "| "), " |"), " | ")
	cells := make([]func(*line), len(parts))
	for index, part := range parts {
		cells[index] = boardCell(reportTrim(part))
	}
	return cells
}

var boardCellToken = regexp.MustCompile("`[^`]*`|#[1-9][0-9]*")

// boardCell writes RenderPool text (ASCII labels) as code spans, Issue references and text.
func boardCell(text string) func(*line) {
	return func(l *line) {
		last := 0
		for _, span := range boardCellToken.FindAllStringIndex(text, -1) {
			l.trusted(text[last:span[0]])
			if token := text[span[0]:span[1]]; strings.HasPrefix(token, "#") {
				l.ref(token[1:])
			} else {
				l.code(token[1 : len(token)-1])
			}
			last = span[1]
		}
		l.trusted(text[last:])
	}
}

func claimComment(work *protocol.WorkState, claim *protocol.ClaimState, dispatch *protocol.DispatchState, repository string, maxAttempts int) func(*markdown) {
	run := fmt.Sprintf("https://github.com/%s/actions/runs/%s/attempts/%d", repository, dispatch.Run.RunID, dispatch.Run.RunAttempt)
	return func(m *markdown) {
		m.paragraph(func(l *line) {
			l.trusted("🏃 ").strong(fmt.Sprintf("Attempt %d of %d started", work.Attempts+1, maxAttempts)).trusted(" · ").
				link(run, func(l *line) { l.trusted("watch the worker run") })
		})
		m.marker("gh-aw-work-queue", work.WorkID+":claim-"+claim.ClaimID)
	}
}

func (t issueText) terminalComment(work *protocol.WorkState) func(*markdown) {
	return func(m *markdown) {
		m.paragraph(func(l *line) {
			if work.State == "completed" {
				l.trusted("🎉 ").strong("Done!").trusted(" Finished " + issueFinishedOn(work) + ".")
				return
			}
			l.trusted("🚫 ").strong("Not planned:").trusted(" ")
			t.reasonPhrase(l, work.CancellationReason)
			l.trusted(".")
		})
		m.marker("gh-aw-work-queue", work.WorkID+":"+work.State)
	}
}

func orphanComment(workID string) func(*markdown) {
	return func(m *markdown) {
		m.paragraph(func(l *line) { l.trusted("🧹 This task is no longer in the work queue, so this Issue is closed.") })
		m.marker("gh-aw-work-queue", workID+":orphaned")
	}
}

func duplicateComment(workID, card string) func(*markdown) {
	return func(m *markdown) {
		m.paragraph(func(l *line) {
			l.trusted("🧹 This Issue duplicates ").ref(card).trusted(", the card of the same task, so it is closed.")
		})
		m.marker("gh-aw-work-queue", workID+":duplicate")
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
	decimal := func(name string) string {
		if value := getenv(name); protocol.DecimalPattern.MatchString(value) {
			return value
		}
		return ""
	}
	return issueFooterContext{Workflow: getenv("GITHUB_WORKFLOW"), ServerURL: getenv("GITHUB_SERVER_URL"), RunID: decimal("GITHUB_RUN_ID"), RunAttempt: decimal("GITHUB_RUN_ATTEMPT"), Owner: owner, Repo: repo}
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
	workflowName := cmp.Or(getenv("GH_AW_WORKFLOW_NAME"), context.Workflow, issueWorkflowName(getenv))
	return issueDocuments{getenv: getenv, text: newIssueText(getenv), report: reportText{secrets: redactSecretValues(getenv, environ)}, context: context, workflowName: workflowName}
}

// footer writes the run attribution `> Generated by [<workflow>](<run>)`.
func (d issueDocuments) footer(m *markdown) {
	workflowName := cmp.Or(d.getenv("GH_AW_WORKFLOW_NAME"), d.context.Workflow, issueWorkflowName(d.getenv))
	server := strings.TrimRight(cmp.Or(d.context.ServerURL, d.getenv("GITHUB_SERVER_URL"), "https://github.com"), "/")
	runURL := server + "/" + d.context.Owner + "/" + d.context.Repo + "/actions"
	if d.context.RunID != "" {
		runURL += "/runs/" + d.context.RunID
		if d.context.RunAttempt != "" {
			runURL += "/attempts/" + d.context.RunAttempt
		}
	}
	m.quote(func(m *markdown) {
		m.paragraph(func(l *line) { l.trusted("Generated by ").link(runURL, func(l *line) { l.ledger(workflowName) }) })
	})
}

// render writes build, the footer and this run's provenance, fitted to reportMaxBody.
func (d issueDocuments) render(build func(*markdown)) (string, error) {
	m := &markdown{text: d.report}
	build(m)
	d.footer(m)
	if err := m.executionProvenance(d.workflowName, d.getenv); err != nil {
		return "", err
	}
	return m.fit()
}

// issue renders an Issue: its normalized title and body.
func (d issueDocuments) issue(title string, build func(*markdown)) (string, string, error) {
	title, err := d.report.title(title)
	if err != nil {
		return "", "", err
	}
	if title == "" {
		return "", "", reportError("Report title must not be empty")
	}
	body, err := d.render(build)
	return title, body, err
}

// comment renders a projector comment.
func (d issueDocuments) comment(build func(*markdown)) (string, error) { return d.render(build) }

// board renders a pool's board Issue.
func (d issueDocuments) board(content issueBoardContent) (string, string, error) {
	return d.issue(content.Title, content.boardBlocks)
}

// cardDigest is the render digest of a card's current content.
func (d issueDocuments) cardDigest(work *protocol.WorkState, view issueCardView, title string) string {
	m := &markdown{text: d.report}
	d.text.cardBlocks(m, work, view)
	return cardDigest(m.String(), title)
}

// card renders a task card: its title and body with the Work and digest markers.
func (d issueDocuments) card(work *protocol.WorkState, view issueCardView, config IssuesEnv) (string, string, error) {
	title, err := d.text.issueTitle(work, config, d.report)
	if err != nil {
		return "", "", err
	}
	return d.issue(title, func(m *markdown) {
		d.text.cardBlocks(m, work, view)
		digest := cardDigest(m.String(), title)
		m.marker("gh-aw-work-queue-issue", work.WorkID)
		m.marker("gh-aw-work-queue-render", digest)
	})
}
