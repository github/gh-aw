//go:build !js && !wasm

package workqueue

import (
	"cmp"
	"context"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workqueue/protocol"
)

var issuesLog = logger.New("workqueue:issues")

// Issue projection: Work becomes task Issues ("cards")
// with lifecycle comments, each issue-mode pool gets a board Issue, and every
// Issue mutation is recorded by its own tracker_link commit.

// issueMaxProjected bounds the Work projected per invocation.
const issueMaxProjected = 50

// issueStatusCategory is the planning-status category of each Work state.
var issueStatusCategory = map[string]string{"available": "planned", "claimed": "started", "completed": "completed", "cancelled": "not_planned"}

// issueProjection is the outcome of one best-effort Issue projection pass.
type issueProjection struct {
	Created   int      `json:"created"`
	Commented int      `json:"commented"`
	Closed    int      `json:"closed"`
	Updated   int      `json:"updated"`
	Warnings  []string `json:"warnings"`
}

// issueEndedAttempts are, per Work, its cancelled Claims in attempt order,
// numbered back from the Work's attempts.
func issueEndedAttempts(state protocol.Projection) map[string][]issueEndedAttempt {
	type ended struct {
		claim    *protocol.ClaimState
		dispatch *protocol.DispatchState
	}
	groups := map[string][]ended{}
	for _, claim := range state.Claims {
		if claim.State == "cancelled" {
			groups[claim.WorkID] = append(groups[claim.WorkID], ended{claim, state.Dispatches[claim.DispatchID]})
		}
	}
	compareRun := func(a, b string) int {
		if len(a) != len(b) {
			return len(a) - len(b)
		}
		return strings.Compare(a, b)
	}
	launched := func(dispatch *protocol.DispatchState) int {
		if dispatch.Launch != nil {
			return 1
		}
		return 0
	}
	result := map[string][]issueEndedAttempt{}
	for workID, group := range groups {
		slices.SortStableFunc(group, func(left, right ended) int {
			if order := left.claim.Attempt - right.claim.Attempt; order != 0 {
				return order
			}
			if order := compareRun(left.dispatch.ReservedBy.RunID, right.dispatch.ReservedBy.RunID); order != 0 {
				return order
			}
			if order := left.dispatch.ReservedBy.RunAttempt - right.dispatch.ReservedBy.RunAttempt; order != 0 {
				return order
			}
			if order := launched(left.dispatch) - launched(right.dispatch); order != 0 {
				return order
			}
			if left.dispatch.Launch != nil && right.dispatch.Launch != nil {
				if order := compareRun(left.dispatch.Launch.RunID, right.dispatch.Launch.RunID); order != 0 {
					return order
				}
			}
			return strings.Compare(left.claim.ClaimID, right.claim.ClaimID)
		})
		attempts := state.Works[workID].Attempts
		items := make([]issueEndedAttempt, len(group))
		for index, entry := range group {
			item := issueEndedAttempt{Number: attempts - len(group) + index + 1, Reason: entry.claim.CancellationReason}
			if entry.claim.CancellationMessage != "" {
				item.Message = new(entry.claim.CancellationMessage)
			}
			if entry.dispatch.Run != nil {
				item.Run = &issueRun{RunID: entry.dispatch.Run.RunID, RunAttempt: entry.dispatch.Run.RunAttempt}
			} else if entry.dispatch.Launch != nil {
				item.Run = &issueRun{RunID: entry.dispatch.Launch.RunID}
			}
			items[index] = item
		}
		result[workID] = items
	}
	return result
}

// issueDependencyBlocker is the first unmet dependency of work (JS dependencyStatus), or nil.
func issueDependencyBlocker(state protocol.Projection, work *protocol.WorkState) *issueBlocker {
	for _, edge := range work.DependsOn {
		if edge.Kind == "work" {
			parent := state.Works[edge.WorkID]
			if parent == nil || parent.State == "cancelled" {
				return &issueBlocker{Reason: "dependency_failed", WorkID: new(edge.WorkID)}
			}
			if parent.State != "completed" {
				return &issueBlocker{Reason: "dependency_pending", WorkID: new(edge.WorkID)}
			}
			continue
		}
		observation, ok := state.Observations[protocol.GateKey(*edge.Resource, edge.Condition)]
		if !ok {
			return &issueBlocker{Reason: "external_unobserved", Resource: edge.Resource, Condition: edge.Condition}
		}
		if observation.State != "ready" {
			return &issueBlocker{Reason: "external_waiting", Resource: edge.Resource, Condition: edge.Condition}
		}
	}
	return nil
}

// issueProjector is one projection pass.
type issueProjector struct {
	ctx        context.Context
	runtime    *runtime
	api        issueAPI
	queue      queue
	policy     *PolicyEnv
	config     IssuesEnv
	docs       issueDocuments
	repository string
	branch     string
	result     *issueProjection

	current protocol.Projection
	// version counts replacements of current (positions are recomputed per version).
	version int

	self       *string
	selfDone   bool
	repoID     string
	names      map[string]string
	namesDone  bool
	boards     map[string]issueRecord
	written    map[string]bool
	indexed    int
	positions  map[string]int
	endedByWID map[string][]issueEndedAttempt
	// blockersOff is set when the dependency API is unavailable to the token;
	// it stops dependency writes for the run.
	blockersOff bool
}

// missingBlockers are the trackers of the task Issues, in the queue's
// repository (matched by ID, so renames keep matching), of work's pending Work
// predecessors, or nil when the card already shows that many open blockers or
// carries no dependency summary.
func (p *issueProjector) missingBlockers(issue issueRecord, work *protocol.WorkState) []protocol.Resource {
	if p.blockersOff || issue.Dependencies == nil {
		return nil
	}
	repoID, err := p.localRepoID()
	if err != nil {
		return nil
	}
	var trackers []protocol.Resource
	for _, edge := range work.DependsOn {
		if edge.Kind != "work" {
			continue
		}
		blocker := p.current.Works[edge.WorkID]
		if blocker != nil && protocol.PendingWork(blocker.State) && blocker.Tracker != nil && blocker.Tracker.Kind == "issue" && blocker.Tracker.RepositoryID == repoID {
			trackers = append(trackers, *blocker.Tracker)
		}
	}
	if issue.Dependencies.BlockedBy >= len(trackers) {
		return nil
	}
	return trackers
}

// syncBlockers marks a card as blocked by those of blockers it is not yet
// blocked by; it reports whether it wrote. Tracker IDs come from the ledger, so
// a link is written only for the ID GitHub returns for the tracker's Issue
// number, and only when it matches the tracker.
func (p *issueProjector) syncBlockers(issue issueRecord, blockers []protocol.Resource) (bool, error) {
	if len(blockers) == 0 {
		return false, nil
	}
	linked, err := p.api.blockedBy(p.ctx, issue.Number)
	if err != nil {
		return false, p.blockersFailed(err)
	}
	wrote := false
	for _, tracker := range blockers {
		if slices.Contains(linked, tracker.ResourceID) {
			continue
		}
		number, err := strconv.Atoi(tracker.Number)
		if err != nil {
			continue
		}
		blocker, err := p.api.get(p.ctx, number)
		if err != nil {
			return wrote, err
		}
		if blocker.ID.String() != tracker.ResourceID || blocker.isPullRequest() {
			issuesLog.Printf("Issue #%d does not match tracker %s; not linking it as a blocker", number, tracker.ResourceID)
			continue
		}
		if err := p.api.addBlockedBy(p.ctx, issue.Number, tracker.ResourceID); err != nil {
			return wrote, p.blockersFailed(err)
		}
		wrote = true
	}
	return wrote, nil
}

func (p *issueProjector) blockersFailed(err error) error {
	switch httpStatus(err) {
	case http.StatusForbidden, http.StatusNotFound, http.StatusGone:
		p.blockersOff = true
	}
	return err
}

func (p *issueProjector) warn(text string) {
	p.result.Warnings = append(p.result.Warnings, text)
	p.runtime.Warning(text)
}

// link publishes one tracker_link operation unless absent no longer holds.
func (p *issueProjector) link(value any, absent func(protocol.Projection) bool) error {
	operation, err := protocol.Op(value)
	if err != nil {
		return err
	}
	published, err := p.queue.Publish(p.ctx, "tracker_link", protocol.TrackerLinkParameters{Operations: []protocol.Operation{operation}}, func(latest protocol.Projection, _ protocol.Request) ([]protocol.Operation, error) {
		if absent(latest) {
			return []protocol.Operation{operation}, nil
		}
		return nil, nil
	})
	if err != nil {
		return err
	}
	p.current = published.State
	p.version++
	return nil
}

// byProjector reports whether author is the token's own principal; an
// unverifiable principal reuses nothing.
func (p *issueProjector) byProjector(author string) bool {
	if !p.selfDone {
		p.selfDone = true
		if id, err := p.api.writerID(p.ctx); err != nil {
			p.warn("Work queue projector identity is unverified; marked Issues and comments are not reused: " + issueErrorMessage(err))
		} else {
			p.self = &id
		}
	}
	return p.self != nil && author != "" && author == *p.self
}

func (p *issueProjector) localRepoID() (string, error) {
	if p.repoID == "" {
		id, err := p.api.repositoryID(p.ctx)
		if err != nil {
			return "", err
		}
		p.repoID = id
	}
	return p.repoID, nil
}

// syncStatus moves a card to the status category of its Work; it reports whether it wrote.
func (p *issueProjector) syncStatus(issue issueRecord, work *protocol.WorkState) (bool, error) {
	category := issueStatusCategory[work.State]
	if issue.Status == nil || issue.statusCategory() == category {
		return false, nil
	}
	if !p.namesDone {
		p.namesDone = true
		names, err := p.api.statusNames(p.ctx)
		if err != nil {
			p.warn("Work queue Issue statuses could not be read: " + issueErrorMessage(err))
		}
		p.names = names
	}
	name := p.names[category]
	if name == "" {
		return false, nil
	}
	return true, p.api.setStatus(p.ctx, issue.Number, name)
}

func (p *issueProjector) projectPool(pool string) bool {
	return p.policy.Pools[pool].Mode == "project"
}

func (p *issueProjector) poolLabel(pool string) string { return p.config.Label + ":" + pool }

func (p *issueProjector) lacksPoolLabel(issue issueRecord, pool string) bool {
	return p.projectPool(pool) && !slices.Contains(issue.labelNames(), p.poolLabel(pool))
}

func (p *issueProjector) labelCard(issue issueRecord, work *protocol.WorkState) error {
	if p.lacksPoolLabel(issue, work.Pool) {
		return p.api.addLabels(p.ctx, issue.Number, []string{p.poolLabel(work.Pool)})
	}
	return nil
}

// commentOnce comments once per marker (among the projector's recent comments)
// on the exact Issue resourceID.
func (p *issueProjector) commentOnce(number int, resourceID, marker string, body func(*markdown)) (issueComment, issueRecord, error) {
	issue, err := p.api.get(p.ctx, number)
	if err != nil {
		return issueComment{}, issueRecord{}, err
	}
	if issue.ID.String() != resourceID {
		return issueComment{}, issueRecord{}, reportError("Issue #" + strconv.Itoa(number) + " is not Issue " + resourceID)
	}
	comments, err := p.api.recentComments(p.ctx, number, issue.Comments)
	if err != nil {
		return issueComment{}, issueRecord{}, err
	}
	for _, comment := range comments {
		if strings.Contains(comment.Body, marker) && p.byProjector(comment.Author) {
			return comment, issue, nil
		}
	}
	rendered, err := p.docs.comment(body)
	if err != nil {
		return issueComment{}, issueRecord{}, err
	}
	comment, err := p.api.comment(p.ctx, number, rendered)
	if err != nil {
		return issueComment{}, issueRecord{}, err
	}
	p.result.Commented++
	return comment, issue, nil
}

func (p *issueProjector) closeDuplicate(issue issueRecord, work *protocol.WorkState) error {
	if _, _, err := p.commentOnce(issue.Number, issue.ID.String(), issueCommentMarker(work.WorkID, "duplicate"), duplicateComment(work.WorkID, work.Tracker.Number)); err != nil {
		return err
	}
	if err := p.api.close(p.ctx, issue.Number, "not_planned"); err != nil {
		return err
	}
	p.result.Closed++
	return nil
}

// automated reports whether an Issue may be rewritten in place: authored by a
// bot or by the projector itself.
func (p *issueProjector) automated(issue issueRecord) bool {
	return issue.User != nil && issue.User.Type == "Bot" || p.byProjector(issue.authorID())
}

func (p *issueProjector) localIssue(work *protocol.WorkState) *string {
	if work != nil && work.Tracker != nil && work.Tracker.Kind == "issue" && work.Tracker.Repository == p.repository {
		return new(work.Tracker.Number)
	}
	return nil
}

// viewOf is the card view of work in the current projection.
func (p *issueProjector) viewOf(work *protocol.WorkState) issueCardView {
	if p.indexed != p.version {
		p.indexed = p.version
		p.positions = map[string]int{}
		pools := map[string]bool{}
		for _, item := range p.current.Works {
			pools[item.Pool] = true
		}
		for pool := range pools {
			for index, item := range p.current.EligibleWork(pool) {
				p.positions[item.WorkID] = index + 1
			}
		}
		p.endedByWID = issueEndedAttempts(p.current)
	}
	view := issueCardView{Repository: p.repository, Branch: p.branch, Position: p.positions[work.WorkID], MaxAttempts: attemptsOf(p.policy).For(work.Pool), Attempts: p.endedByWID[work.WorkID]}
	if board, ok := p.boards[work.Pool]; ok {
		view.Board = new(board.Number)
	}
	if p.projectPool(work.Pool) {
		view.PoolLabel = p.poolLabel(work.Pool)
	}
	if work.State == "available" {
		if blocker := issueDependencyBlocker(p.current, work); blocker != nil {
			if blocker.WorkID != nil {
				blocker.Issue = p.localIssue(p.current.Works[*blocker.WorkID])
			}
			view.Blocker = blocker
		}
	}
	for _, edge := range work.DependsOn {
		if edge.Kind != "work" {
			continue
		}
		blocker := issueCardBlocker{WorkID: edge.WorkID}
		if parent := p.current.Works[edge.WorkID]; parent != nil {
			blocker.Issue, blocker.State = p.localIssue(parent), parent.State
		}
		view.BlockedBy = append(view.BlockedBy, blocker)
	}
	if parent, ok := strings.CutPrefix(work.NodeKey, issueContinuation); ok {
		view.ParentIssue = p.localIssue(p.current.Works[parent])
	}
	if work.State == "claimed" {
		if claim := p.current.Claims[work.ClaimID]; claim != nil && claim.State == "open" {
			if dispatch := p.current.Dispatches[claim.DispatchID]; dispatch != nil && dispatch.State == "bound" && dispatch.Run != nil {
				view.Run = &issueRun{RunID: dispatch.Run.RunID, RunAttempt: dispatch.Run.RunAttempt}
			}
		}
	}
	if creator, ok := p.current.WorkCreators[work.WorkID]; ok {
		view.Creator = &creator
	}
	return view
}

func (p *issueProjector) cardLabels(pool string) []string {
	if p.projectPool(pool) {
		return []string{p.config.Label, p.poolLabel(pool)}
	}
	return []string{p.config.Label}
}

// writeCard creates (number 0) or rewrites a card, optionally closing it.
func (p *issueProjector) writeCard(number int, work *protocol.WorkState, fields map[string]any) (issueRecord, error) {
	title, body, err := p.docs.card(work, p.viewOf(work), p.config)
	if err != nil {
		return issueRecord{}, err
	}
	if number == 0 {
		return p.api.create(p.ctx, title, body, p.cardLabels(work.Pool))
	}
	update := map[string]any{"title": title, "body": body}
	maps.Copy(update, fields)
	return p.api.update(p.ctx, number, update)
}

// publishBoard creates (number 0) or rewrites a pool's board unless it is current.
func (p *issueProjector) publishBoard(pool string, number int) error {
	content := p.docs.text.boardContent(p.current, pool, p.config, p.repository, p.branch)
	if board, ok := p.boards[pool]; ok && renderedDigest(board.body()) == content.Digest && board.Title == content.Title {
		return nil
	}
	title, body, err := p.docs.board(content)
	if err != nil {
		return err
	}
	var data issueRecord
	if number == 0 {
		data, err = p.api.create(p.ctx, title, body, []string{p.config.Label, issueBoardLabel})
	} else {
		data, err = p.api.update(p.ctx, number, map[string]any{"title": title, "body": body})
	}
	if err != nil {
		return err
	}
	p.boards[pool] = data
	if number == 0 {
		p.result.Created++
	} else {
		p.result.Updated++
	}
	return nil
}

// projection is the lifecycle task of work, or nil when it has none.
func (p *issueProjector) projection(work *protocol.WorkState, marked map[string]issueRecord) func() error {
	if work.Tracker == nil {
		if work.State != "available" && work.State != "claimed" {
			return nil
		}
		return func() error {
			id, err := p.localRepoID()
			if err != nil {
				return err
			}
			issue, ok := marked[work.WorkID]
			if !ok {
				if issue, err = p.writeCard(0, work, nil); err != nil {
					return err
				}
				p.result.Created++
				p.written[work.WorkID] = true
			}
			host, err := p.runtime.Host()
			if err != nil {
				return err
			}
			resource := issueResourceOf(issue, host, p.repository, id)
			if err := p.link(protocol.TrackerLinkOperation{Kind: "TrackerLink", WorkID: work.WorkID, Tracker: resource}, func(latest protocol.Projection) bool {
				current := latest.Works[work.WorkID]
				return current == nil || current.Tracker == nil
			}); err != nil {
				return err
			}
			if linked := p.current.Works[work.WorkID]; linked != nil && linked.Tracker != nil && linked.Tracker.ResourceID != issue.ID.String() {
				return p.closeDuplicate(issue, linked)
			}
			if _, err := p.syncStatus(issue, work); err != nil {
				return err
			}
			if err := p.labelCard(issue, work); err != nil {
				return err
			}
			_, err = p.syncBlockers(issue, p.missingBlockers(issue, work))
			return err
		}
	}
	number, err := strconv.Atoi(work.Tracker.Number)
	if err != nil {
		number = 0
	}
	resourceID := work.Tracker.ResourceID
	if work.State == "claimed" {
		claim := p.current.Claims[work.ClaimID]
		if claim == nil || claim.State != "open" || claim.TrackerUpdate != "" {
			return nil
		}
		dispatch := p.current.Dispatches[claim.DispatchID]
		if dispatch == nil || dispatch.State != "bound" {
			return nil
		}
		return func() error {
			comment, _, err := p.commentOnce(number, resourceID, issueCommentMarker(work.WorkID, "claim-"+claim.ClaimID), claimComment(work, claim, dispatch, p.repository, attemptsOf(p.policy).For(work.Pool)))
			if err != nil {
				return err
			}
			return p.link(protocol.TrackerUpdateOperation{Kind: "TrackerUpdate", WorkID: work.WorkID, UpdateID: comment.ID, ClaimID: claim.ClaimID}, func(latest protocol.Projection) bool {
				current := latest.Claims[claim.ClaimID]
				return current == nil || current.TrackerUpdate == ""
			})
		}
	}
	if (work.State == "completed" || work.State == "cancelled") && work.TrackerUpdate == "" {
		return func() error {
			comment, issue, err := p.commentOnce(number, resourceID, issueCommentMarker(work.WorkID, work.State), p.docs.text.terminalComment(work))
			if err != nil {
				return err
			}
			card := markedWorkID(issue.body()) == work.WorkID && p.automated(issue)
			reason := "not_planned"
			if work.State == "completed" {
				reason = "completed"
			}
			var closed issueRecord
			if card {
				if closed, err = p.writeCard(number, work, map[string]any{"state": "closed", "state_reason": reason}); err != nil {
					return err
				}
				p.written[work.WorkID] = true
			} else if issue.State == "open" {
				if err := p.api.close(p.ctx, number, reason); err != nil {
					return err
				}
			}
			if issue.State == "open" {
				p.result.Closed++
			}
			if err := p.link(protocol.TrackerUpdateOperation{Kind: "TrackerUpdate", WorkID: work.WorkID, UpdateID: comment.ID}, func(latest protocol.Projection) bool {
				current := latest.Works[work.WorkID]
				return current == nil || current.TrackerUpdate == ""
			}); err != nil {
				return err
			}
			if !card {
				return nil
			}
			if _, err := p.syncStatus(closed, work); err != nil {
				return err
			}
			return p.labelCard(closed, work)
		}
	}
	return nil
}

// sortedWorks are the Work of the configured pools in FIFO order.
func (p *issueProjector) sortedWorks(keep func(*protocol.WorkState) bool) []*protocol.WorkState {
	works := []*protocol.WorkState{}
	for _, work := range p.current.Works {
		if _, configured := p.policy.Pools[work.Pool]; configured && keep(work) {
			works = append(works, work)
		}
	}
	slices.SortFunc(works, func(a, b *protocol.WorkState) int { return protocol.FIFOCompare(a.Position, b.Position) })
	return works
}

// projectQueueIssues projects the queue onto Issues after a publication (best effort:
// every failure becomes a warning). state is the published projection, or nil
// to load the queue as the projector.
func projectQueueIssues(ctx context.Context, runtime *runtime, client gitHub, policy *PolicyEnv, state *protocol.Projection) issueProjection {
	result := issueProjection{Warnings: []string{}}
	if policy == nil || policy.Issues == nil {
		return result
	}
	p := &issueProjector{ctx: ctx, runtime: runtime, policy: policy, config: *policy.Issues, result: &result, boards: map[string]issueRecord{}, written: map[string]bool{}, indexed: -1}
	if err := p.run(client, state); err != nil {
		p.warn("Work queue Issue projection failed: " + issueErrorMessage(err))
	}
	issuesLog.Printf("projected Issues: created=%d commented=%d closed=%d updated=%d warnings=%d", result.Created, result.Commented, result.Closed, result.Updated, len(result.Warnings))
	return result
}

func (p *issueProjector) run(client gitHub, state *protocol.Projection) error {
	owner, repo, err := p.runtime.Repository()
	if err != nil {
		return err
	}
	p.api = issueAPI{client: client, owner: owner, repo: repo}
	p.repository = owner + "/" + repo
	p.branch = cmp.Or(p.runtime.branch, protocol.DefaultBranch)
	environ := make([]string, 0, len(p.runtime.Env))
	for name := range p.runtime.Env {
		environ = append(environ, name)
	}
	slices.Sort(environ)
	p.docs = newIssueDocuments(p.runtime.Getenv, environ)
	if p.queue, err = p.runtime.OpenQueue("projector", p.policy); err != nil {
		return err
	}
	if state != nil {
		p.current = *state
	} else {
		snapshot, err := p.queue.Load(p.ctx)
		if err != nil {
			return err
		}
		p.current = snapshot.State
	}

	labelled, err := p.api.listLabelledOpen(p.ctx, p.config.Label)
	if err != nil {
		p.warn("Work queue Issue listing failed: " + issueErrorMessage(err))
		labelled = nil
	}
	// Lost-link recovery and the orphan sweep consider only Issues the projector created.
	marked := map[string]issueRecord{}
	type markedIssue struct {
		workID string
		issue  issueRecord
	}
	markedIssues := []markedIssue{}
	for _, issue := range labelled {
		if workID := markedWorkID(issue.body()); workID != "" && p.byProjector(issue.authorID()) {
			if _, seen := marked[workID]; !seen {
				marked[workID] = issue
			}
			markedIssues = append(markedIssues, markedIssue{workID, issue})
		}
	}
	cards := map[string]issueRecord{}
	for _, issue := range labelled {
		workID := markedWorkID(issue.body())
		if workID == "" {
			continue
		}
		if _, seen := cards[workID]; seen {
			continue
		}
		if work := p.current.Works[workID]; work != nil && work.Tracker != nil && work.Tracker.ResourceID == issue.ID.String() && p.automated(issue) {
			cards[workID] = issue
		}
	}

	configured := make([]string, 0, len(p.policy.Pools))
	for pool := range p.policy.Pools {
		configured = append(configured, pool)
	}
	slices.Sort(configured)
	if err := p.collectBoards(labelled); err != nil {
		p.warn("Work queue board listing failed: " + issueErrorMessage(err))
	}
	for _, pool := range configured {
		if _, ok := p.boards[pool]; ok || p.projectPool(pool) || !p.poolHasWork(pool) {
			continue
		}
		if err := p.publishBoard(pool, 0); err != nil {
			p.warn("Work queue board for pool " + pool + " could not be created: " + issueErrorMessage(err))
		}
	}

	type task struct {
		work *protocol.WorkState
		run  func() error
	}
	tasks := []task{}
	for _, work := range p.sortedWorks(func(work *protocol.WorkState) bool { return work.Tracker == nil || work.Tracker.Kind == "issue" }) {
		run := p.projection(work, marked)
		if run == nil {
			continue
		}
		if work.Tracker != nil {
			id, err := p.localRepoID()
			if err != nil {
				return err
			}
			if work.Tracker.RepositoryID != id {
				p.runtime.Info("Work " + work.WorkID + ": tracking Issue " + work.Tracker.Repository + "#" + work.Tracker.Number + " is in another repository and is not projected")
				continue
			}
		}
		tasks = append(tasks, task{work, run})
	}
	for _, item := range tasks[:min(len(tasks), issueMaxProjected)] {
		if err := item.run(); err != nil {
			p.warn("Work queue Issue projection failed for Work " + item.work.WorkID + ": " + issueErrorMessage(err))
		}
	}

	// Card refresh spends what the lifecycle tasks left of the per-run budget, oldest first.
	budget := issueMaxProjected - min(len(tasks), issueMaxProjected)
	for _, work := range p.sortedWorks(func(*protocol.WorkState) bool { return true }) {
		if budget <= 0 {
			break
		}
		issue, ok := cards[work.WorkID]
		if !ok || p.written[work.WorkID] || work.State != "available" && work.State != "claimed" {
			continue
		}
		if err := p.refreshCard(issue, work, &budget); err != nil {
			p.warn("Work queue card #" + strconv.Itoa(issue.Number) + " could not be refreshed: " + issueErrorMessage(err))
		}
	}

	// Boards render the latest projection, after every link this run published.
	pools := make([]string, 0, len(p.boards))
	for pool := range p.boards {
		pools = append(pools, pool)
	}
	slices.Sort(pools)
	for _, pool := range pools {
		board := p.boards[pool]
		if err := p.publishBoard(pool, board.Number); err != nil {
			p.warn("Work queue board #" + strconv.Itoa(board.Number) + " could not be updated: " + issueErrorMessage(err))
		}
	}

	// Sweep the projector's orphaned, terminal unlinked, and duplicate marked Issues.
	for _, entry := range markedIssues {
		issue := entry.issue
		work := p.current.Works[entry.workID]
		switch {
		case work == nil:
			if err := p.closeWithComment(issue, issueCommentMarker(entry.workID, "orphaned"), orphanComment(entry.workID), "not_planned"); err != nil {
				p.warn("Work queue orphaned Issue #" + strconv.Itoa(issue.Number) + " could not be closed: " + issueErrorMessage(err))
			}
		case work.Tracker == nil && (work.State == "completed" || work.State == "cancelled"):
			reason := "not_planned"
			if work.State == "completed" {
				reason = "completed"
			}
			if err := p.closeWithComment(issue, issueCommentMarker(entry.workID, work.State), p.docs.text.terminalComment(work), reason); err != nil {
				p.warn("Work queue terminal Issue #" + strconv.Itoa(issue.Number) + " could not be closed: " + issueErrorMessage(err))
			}
		case work.Tracker != nil && work.Tracker.Kind == "issue" && work.Tracker.ResourceID != issue.ID.String():
			if err := p.closeDuplicate(issue, work); err != nil {
				p.warn("Work queue duplicate Issue #" + strconv.Itoa(issue.Number) + " could not be closed: " + issueErrorMessage(err))
			}
		}
	}
	return nil
}

func (p *issueProjector) poolHasWork(pool string) bool {
	for _, work := range p.current.Works {
		if work.Pool == pool {
			return true
		}
	}
	return false
}

// collectBoards keeps the first automated board Issue of each issue-mode pool
// and closes the others (duplicates and boards of project-mode pools).
func (p *issueProjector) collectBoards(labelled []issueRecord) error {
	candidates := map[int]issueRecord{}
	for _, issue := range labelled {
		candidates[issue.Number] = issue
	}
	boards, err := p.api.listLabelledOpen(p.ctx, issueBoardLabel)
	if err != nil {
		return err
	}
	for _, issue := range boards {
		candidates[issue.Number] = issue
	}
	numbers := make([]int, 0, len(candidates))
	for number := range candidates {
		numbers = append(numbers, number)
	}
	slices.Sort(numbers)
	for _, number := range numbers {
		issue := candidates[number]
		pool := markedBoardPool(issue.body())
		if pool == "" || !p.automated(issue) {
			continue
		}
		if _, kept := p.boards[pool]; !kept && !p.projectPool(pool) {
			p.boards[pool] = issue
			continue
		}
		if err := p.api.close(p.ctx, issue.Number, ""); err != nil {
			p.warn("Work queue board Issue #" + strconv.Itoa(issue.Number) + " could not be closed: " + issueErrorMessage(err))
			continue
		}
		p.result.Closed++
	}
	return nil
}

// refreshCard rewrites a stale card body, moves its status and adds its pool label.
func (p *issueProjector) refreshCard(issue issueRecord, work *protocol.WorkState, budget *int) error {
	view := p.viewOf(work)
	title, err := p.docs.text.issueTitle(work, p.config, p.docs.report)
	if err != nil {
		return err
	}
	stale := renderedDigest(issue.body()) != p.docs.cardDigest(work, view, title) || issue.Title != title
	moved := issue.Status != nil && issue.statusCategory() != issueStatusCategory[work.State]
	unlabelled := p.lacksPoolLabel(issue, work.Pool)
	blockers := p.missingBlockers(issue, work)
	if !stale && !moved && !unlabelled && len(blockers) == 0 {
		return nil
	}
	*budget--
	changed := stale
	if stale {
		if _, err := p.writeCard(issue.Number, work, nil); err != nil {
			return err
		}
	}
	if moved {
		wrote, err := p.syncStatus(issue, work)
		if err != nil {
			return err
		}
		changed = changed || wrote
	}
	if unlabelled {
		if err := p.labelCard(issue, work); err != nil {
			return err
		}
		changed = true
	}
	if len(blockers) > 0 {
		wrote, err := p.syncBlockers(issue, blockers)
		if err != nil {
			return err
		}
		changed = changed || wrote
	}
	if changed {
		p.result.Updated++
	}
	return nil
}

// closeWithComment comments once and closes a marked Issue.
func (p *issueProjector) closeWithComment(issue issueRecord, marker string, body func(*markdown), reason string) error {
	if _, _, err := p.commentOnce(issue.Number, issue.ID.String(), marker, body); err != nil {
		return err
	}
	if err := p.api.close(p.ctx, issue.Number, reason); err != nil {
		return err
	}
	p.result.Closed++
	return nil
}
