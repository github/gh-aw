package workqueue

import (
	"encoding/json"
	"maps"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

var (
	workShape          = shapeOf[WorkDefinition]()
	resourceShape      = shapeOf[Resource]()
	workEdgeShape      = shapeOf[workEdge]()
	externalEdgeShape  = shapeOf[externalEdge]()
	issueConditions    = []string{"completed", "closed", "approved"}
	pullConditions     = []string{"merged"}
	observationState   = []string{"ready", "waiting", "failed", "unknown"}
	continuationShape  = shapeOf[WorkContinuation]()
	continuationRoutes = []string{"workqueue", "issue"}
	steeringShape      = shapeOf[WorkSteering]()
	replacementShape   = shapeOf[Replacement]()
)

const (
	// continuationMessageBytes bounds the remaining-work context of a continuation.
	continuationMessageBytes = 16384
	// continuationRemainingMax bounds the automatic hops a continuation may still spend.
	continuationRemainingMax = 15
	// steerMessageBytes bounds one steering message in canonical JSON bytes.
	steerMessageBytes = 1024
	// steerMessages bounds the steering messages one Work carries.
	steerMessages = 8
	// cancellationMessageBytes bounds one Claim cancellation message in canonical JSON bytes.
	cancellationMessageBytes = 1024
)

// gateKey identifies an external dependency gate independently of repository renames.
func gateKey(resource Resource, condition string) string {
	data, _ := marshalJSON(map[string]string{"host": resource.Host, "repository_id": resource.RepositoryID, "resource_id": resource.ResourceID, "kind": resource.Kind, "condition": condition}) // strings cannot fail to encode
	return string(data)
}

func issueKey(resource Resource) string {
	data, _ := marshalJSON([]string{resource.Host, resource.RepositoryID, resource.ResourceID}) // strings cannot fail to encode
	return string(data)
}

func conditionsFor(kind string) []string {
	if kind == "issue" {
		return issueConditions
	}
	return pullConditions
}

// validateResourceValue validates a generic Issue or Pull Request coordinate and returns its typed form.
func validateResourceValue(value any) (Resource, error) {
	resource, err := closed(value, resourceShape.required, resourceShape.optional, "resource", "resource_invalid")
	if err != nil {
		return Resource{}, err
	}
	kind, ok := resource["kind"].(string)
	if !ok || kind != "issue" && kind != "pull_request" {
		return Resource{}, queueError("resource_invalid", "resource kind must be Issue or Pull Request")
	}
	host, err := identity(resource["host"], "host")
	if err != nil {
		return Resource{}, err
	}
	repository, err := identity(resource["repository"], "repository")
	if err != nil {
		return Resource{}, err
	}
	expected, err := expectedResourceHost()
	if err != nil {
		return Resource{}, err
	}
	if host != expected || !repositoryPattern.MatchString(repository) {
		return Resource{}, queueError("resource_unauthorized", "resource host/repository must be normalized GitHub coordinates")
	}
	repositoryID, err := decimal(resource["repository_id"], "repository_id", "resource_invalid")
	if err != nil {
		return Resource{}, err
	}
	resourceID, err := decimal(resource["resource_id"], "resource_id", "resource_invalid")
	if err != nil {
		return Resource{}, err
	}
	number, err := decimal(resource["number"], "number", "resource_invalid")
	if err != nil {
		return Resource{}, err
	}
	return Resource{Kind: kind, Host: host, Repository: repository, RepositoryID: repositoryID, ResourceID: resourceID, Number: number}, nil
}

// validateTrackerValue validates a Work tracker: an Issue, or a project item
// identified by its ProjectV2Item node ID and its project number.
func validateTrackerValue(value any) (Resource, error) {
	resource, err := closed(value, resourceShape.required, resourceShape.optional, "tracker", "resource_invalid")
	if err != nil {
		return Resource{}, err
	}
	switch resource["kind"] {
	case "issue":
		return validateResourceValue(value)
	case "project_item":
	default:
		return Resource{}, queueError("resource_invalid", "tracker must be an Issue or a project item")
	}
	host, err := identity(resource["host"], "host")
	if err != nil {
		return Resource{}, err
	}
	repository, err := identity(resource["repository"], "repository")
	if err != nil {
		return Resource{}, err
	}
	expected, err := expectedResourceHost()
	if err != nil {
		return Resource{}, err
	}
	if host != expected || !repositoryPattern.MatchString(repository) {
		return Resource{}, queueError("resource_unauthorized", "resource host/repository must be normalized GitHub coordinates")
	}
	repositoryID, err := decimal(resource["repository_id"], "repository_id", "resource_invalid")
	if err != nil {
		return Resource{}, err
	}
	resourceID, ok := resource["resource_id"].(string)
	if !ok || resourceID == "" || len(resourceID) > 256 || strings.ContainsFunc(resourceID, func(r rune) bool { return r < 0x20 || r == 0x7f }) {
		return Resource{}, queueError("resource_invalid", "invalid resource_id")
	}
	if strings.Trim(resourceID, "0123456789") == "" {
		return Resource{}, queueError("resource_invalid", "a project item tracker is identified by its node ID")
	}
	number, err := decimal(resource["number"], "number", "resource_invalid")
	if err != nil {
		return Resource{}, err
	}
	return Resource{Kind: "project_item", Host: host, Repository: repository, RepositoryID: repositoryID, ResourceID: resourceID, Number: number}, nil
}

// validateDependencyValue validates one predecessor edge and returns its edge key.
func validateDependencyValue(value any) (string, error) {
	if dependency, ok := value.(map[string]any); ok && dependency["kind"] == "work" {
		if _, err := closed(dependency, workEdgeShape.required, workEdgeShape.optional, "Work edge", "dependency_invalid"); err != nil {
			return "", err
		}
		id, err := identity(dependency["work_id"], "predecessor Work")
		if err != nil {
			return "", err
		}
		return "work:" + id, nil
	}
	dependency, err := closed(value, externalEdgeShape.required, externalEdgeShape.optional, "external edge", "dependency_invalid")
	if err != nil {
		return "", err
	}
	resource, err := validateResourceValue(dependency["resource"])
	if err != nil {
		return "", err
	}
	condition, ok := dependency["condition"].(string)
	if dependency["kind"] != resource.Kind || !ok || !slices.Contains(conditionsFor(resource.Kind), condition) {
		return "", queueError("dependency_invalid", "typed external condition does not match resource")
	}
	return "gate:" + gateKey(resource, condition), nil
}

func edgeKey(dependency Dependency) string {
	if dependency.Kind == "work" {
		return "work:" + dependency.WorkID
	}
	return "gate:" + gateKey(*dependency.Resource, dependency.Condition)
}

// validateWorkValue is the structural validation of one Work operation.
func validateWorkValue(value any) (object, error) {
	node, err := closed(value, workShape.required, workShape.optional, "Work", "request_invalid")
	if err != nil {
		return nil, err
	}
	if node["kind"] != "Work" {
		return nil, queueError("request_invalid", "graph admission requires Work operations")
	}
	identities := make(map[string]string, 5)
	for _, field := range []string{"work_id", "graph_id", "node_key", "pool", "worker_profile"} {
		text, err := identity(node[field], field)
		if err != nil {
			return nil, err
		}
		identities[field] = text
	}
	workID := identities["work_id"]
	if workID != NodeID(identities["graph_id"], identities["node_key"]) {
		return nil, queueError("work_identity_invalid", "Work identity must bind graph_id/node_key")
	}
	if _, err := integer(node["priority"], 1, 5, "priority"); err != nil {
		return nil, err
	}
	if !plainObject(node["payload"]) {
		return nil, queueError("work_invalid", "payload must be a JSON object")
	}
	if err := boundedBytes(node["payload"], payloadBytes, "Work payload"); err != nil {
		return nil, err
	}
	workBytes, err := workPayloadBytes(node)
	if err != nil {
		return nil, err
	}
	workEdges, approvals, err := validateWorkEdges(node["depends_on"])
	if err != nil {
		return nil, err
	}
	expected := 0
	if continuation, ok := node["continuation"].(map[string]any); ok && continuation["route"] == "issue" {
		expected = 1
	}
	if approvals != expected {
		return nil, queueError("request_invalid", "exactly an issue-routed continuation carries one approval gate")
	}
	if err := validateWorkReferences(node, workID); err != nil {
		return nil, err
	}
	if has(node, "deadline") {
		if _, err := integer(node["deadline"], 1, deadlineMinutesMax, "deadline"); err != nil {
			return nil, err
		}
	}
	// A worker receives its payload and continuation plus each predecessor's recorded effects.
	if workBytes+workEdges*effectsBytes > assignmentBytes {
		return nil, queueError("assignment_limit", "Work payload and predecessor effects cannot fit one assignment")
	}
	return node, nil
}

// workPayloadBytes validates the optional continuation and returns the canonical
// bytes it shares with the payload under PayloadBytes.
func workPayloadBytes(node object) (int, error) {
	payload, err := canonicalGeneric(node["payload"])
	if err != nil {
		return 0, err
	}
	total := len(payload)
	if has(node, "continuation") {
		if err := validateContinuationValue(node["continuation"]); err != nil {
			return 0, err
		}
		data, err := canonicalGeneric(node["continuation"])
		if err != nil {
			return 0, err
		}
		total += len(data)
	}
	if total > payloadBytes {
		return 0, queueError("resource_limit", "Work payload and continuation exceed %d canonical bytes", payloadBytes)
	}
	return total, nil
}

// jsSpace reports whether r is in JavaScript's `\s` class.
func jsSpace(r rune) bool {
	return r == 0xFEFF || r != 0x85 && unicode.IsSpace(r)
}

// validateContinuationValue is the structural validation of a Work `continuation`.
func validateContinuationValue(value any) error {
	continuation, err := closed(value, continuationShape.required, continuationShape.optional, "continuation", "request_invalid")
	if err != nil {
		return err
	}
	route, ok := continuation["route"].(string)
	if !ok || !slices.Contains(continuationRoutes, route) {
		return queueError("request_invalid", "continuation route must be one of %s", strings.Join(continuationRoutes, ", "))
	}
	message, ok := continuation["message"].(string)
	if !ok {
		return queueError("invalid_unicode", "strings must contain valid Unicode scalar values")
	}
	if strings.IndexFunc(message, func(r rune) bool { return !jsSpace(r) }) < 0 {
		return queueError("request_invalid", "continuation message must be nonblank")
	}
	if len(message) > continuationMessageBytes {
		return queueError("resource_limit", "continuation message exceeds %d UTF-8 bytes", continuationMessageBytes)
	}
	number, ok := continuation["remaining"].(json.Number)
	remaining, parseErr := strconv.ParseInt(string(number), 10, 64)
	if !ok || parseErr != nil || remaining < 0 || remaining > continuationRemainingMax {
		return queueError("request_invalid", "continuation remaining must be an integer 0..%d", continuationRemainingMax)
	}
	if route == "issue" && remaining != 0 {
		return queueError("request_invalid", "an issue-routed continuation carries no automatic budget")
	}
	return nil
}

// validateMessage validates one bounded protocol message: valid Unicode, nonblank, at most limit canonical bytes, never truncated.
func validateMessage(value any, limit int, name string) error {
	message, ok := value.(string)
	if !ok {
		return queueError("invalid_unicode", "strings must contain valid Unicode scalar values")
	}
	if strings.IndexFunc(message, func(r rune) bool { return !jsSpace(r) }) < 0 {
		return queueError("request_invalid", "%s must be nonblank", name)
	}
	return boundedBytes(message, limit, name)
}

// validateSteerMessage validates one WorkSteer message.
func validateSteerMessage(value any) error {
	return validateMessage(value, steerMessageBytes, "steer message")
}

// validateCancellationMessage validates one ClaimCancellation message.
func validateCancellationMessage(value any) error {
	return validateMessage(value, cancellationMessageBytes, "cancellation message")
}

// validateSteeringValue is the structural validation of a checkpoint Work `steering`.
func validateSteeringValue(value any) error {
	entries, ok := value.([]any)
	if !ok || len(entries) < 1 || len(entries) > steerMessages {
		return queueError("checkpoint_invalid", "checkpoint Work steering must hold 1..%d messages", steerMessages)
	}
	seen := map[string]struct{}{}
	for _, entry := range entries {
		record, err := closed(entry, steeringShape.required, steeringShape.optional, "checkpoint Work steering", "checkpoint_invalid")
		if err != nil {
			return err
		}
		commentID, err := identity(record["comment_id"], "comment_id")
		if err != nil {
			return err
		}
		if err := validateSteerMessage(record["message"]); err != nil {
			return err
		}
		if _, repeated := seen[commentID]; repeated {
			return queueError("checkpoint_invalid", "checkpoint Work steering repeats a comment")
		}
		seen[commentID] = struct{}{}
	}
	return nil
}

// validateWorkEdges validates a Work's predecessor list and returns its counts of
// Work edges and approval gates.
func validateWorkEdges(value any) (int, int, error) {
	edges, ok := value.([]any)
	if !ok || len(edges) > predecessors {
		return 0, 0, queueError("resource_limit", "Work may declare at most %d predecessors", predecessors)
	}
	seen := map[string]struct{}{}
	workEdges, approvals := 0, 0
	for _, edge := range edges {
		key, err := validateDependencyValue(edge)
		if err != nil {
			return 0, 0, err
		}
		if _, duplicate := seen[key]; duplicate {
			return 0, 0, queueError("dependency_invalid", "duplicate predecessor")
		}
		seen[key] = struct{}{}
		if strings.HasPrefix(key, "work:") {
			workEdges++
		} else if fields, ok := edge.(map[string]any); ok && fields["condition"] == "approved" {
			approvals++
		}
	}
	return workEdges, approvals, nil
}

// validateWorkReferences validates a Work's optional subject, backing Issue and replacement.
func validateWorkReferences(node object, workID string) error {
	if has(node, "subject") {
		if _, err := validateResourceValue(node["subject"]); err != nil {
			return err
		}
	}
	if has(node, "tracker") {
		if _, err := validateTrackerValue(node["tracker"]); err != nil {
			return err
		}
	}
	if has(node, "replacement_of") {
		replacement, err := closed(node["replacement_of"], replacementShape.required, replacementShape.optional, "replacement", "request_invalid")
		if err != nil {
			return err
		}
		replaced, err := identity(replacement["work_id"], "replaced Work")
		if err != nil {
			return err
		}
		if replaced == workID {
			return queueError("work_invalid", "Work cannot replace itself")
		}
	}
	return nil
}

// validateWork checks one typed Work definition structurally.
func validateWork(work WorkDefinition) error {
	value, err := genericValue(work)
	if err != nil {
		return err
	}
	_, err = validateWorkValue(value)
	return err
}

// newWork builds a Work definition whose identity binds graph and node key.
func newWork(graphID, nodeKey, pool, profile string, priority int, payload []byte, dependsOn []Dependency) (WorkDefinition, error) {
	canonicalPayload, err := canonical(payload)
	if err != nil {
		return WorkDefinition{}, err
	}
	if dependsOn == nil {
		dependsOn = []Dependency{}
	}
	work := WorkDefinition{Kind: "Work", WorkID: NodeID(graphID, nodeKey), GraphID: graphID, NodeKey: nodeKey, Pool: pool, Priority: priority, WorkerProfile: profile, Payload: canonicalPayload, DependsOn: dependsOn}
	return work, validateWork(work)
}

// approvalGate returns the approval edge of an issue-routed continuation.
func approvalGate(work WorkDefinition) *Dependency {
	if work.Continuation == nil || work.Continuation.Route != "issue" {
		return nil
	}
	for index := range work.DependsOn {
		if edge := &work.DependsOn[index]; edge.Kind == "issue" && edge.Condition == "approved" {
			return edge
		}
	}
	return nil
}

// continuationChild is the successor a finish commit admits for a completed
// parent: inherited graph, pool,
// scheduling, profile, payload and subject; the parent edge, plus the approval
// gate of an issue-routed continuation.
func continuationChild(parent WorkDefinition, continuation WorkContinuation, approval *Resource) (WorkDefinition, error) {
	nodeKey := "continuation:" + parent.WorkID
	dependsOn := []Dependency{{Kind: "work", WorkID: parent.WorkID}}
	if approval != nil {
		resource := *approval
		dependsOn = append(dependsOn, Dependency{Kind: "issue", Resource: &resource, Condition: "approved"})
	}
	child := WorkDefinition{Kind: "Work", WorkID: NodeID(parent.GraphID, nodeKey), GraphID: parent.GraphID, NodeKey: nodeKey, Pool: parent.Pool, Priority: parent.Priority, WorkerProfile: parent.WorkerProfile, Payload: slices.Clone(parent.Payload), DependsOn: dependsOn, Continuation: &continuation, Deadline: parent.Deadline}
	if parent.Subject != nil {
		subject := *parent.Subject
		child.Subject = &subject
	}
	return child, validateWork(child)
}

func pendingWork(state string) bool {
	return state == "available" || state == "claimed"
}

type graphIndex struct {
	pool     string
	vertices map[string]struct{}
}

// admissionIndex is derived bookkeeping, rebuilt from Works whenever absent.
type admissionIndex struct {
	graphs    map[string]*graphIndex
	pending   map[string]int
	trackers  map[string]string
	approvals map[string]string
}

func (state *Projection) admissionIndex() *admissionIndex {
	if state.admission == nil {
		index := &admissionIndex{graphs: map[string]*graphIndex{}, pending: map[string]int{}, trackers: map[string]string{}, approvals: map[string]string{}}
		for _, work := range state.Works {
			index.add(work)
		}
		state.admission = index
	}
	return state.admission
}

func (index *admissionIndex) add(work *WorkState) {
	graph := index.graphs[work.GraphID]
	if graph == nil {
		graph = &graphIndex{pool: work.Pool, vertices: map[string]struct{}{}}
		index.graphs[work.GraphID] = graph
	}
	graph.vertices["work:"+work.WorkID] = struct{}{}
	for _, edge := range work.DependsOn {
		if edge.Kind != "work" {
			graph.vertices[edgeKey(edge)] = struct{}{}
		}
	}
	if pendingWork(work.State) {
		index.pending[work.Pool]++
	}
	if work.Tracker != nil {
		index.trackers[issueKey(*work.Tracker)] = work.WorkID
	}
	if approval := approvalGate(work.WorkDefinition); approval != nil {
		index.approvals[issueKey(*approval.Resource)] = work.WorkID
	}
}

func (state *Projection) setWorkState(work *WorkState, next string) {
	previous := work.State
	work.State = next
	if state.admission != nil && pendingWork(previous) != pendingWork(next) {
		if pendingWork(next) {
			state.admission.pending[work.Pool]++
		} else {
			state.admission.pending[work.Pool]--
		}
	}
}

// validateGraphAdmission validates new Work against the projection: DAG shape,
// graph bounds and the per-pool pending ceiling. Existing Work is never re-validated.
func (state *Projection) validateGraphAdmission(nodes []any) error {
	index := state.admissionIndex()
	admitted, order, err := admitWorkNodes(index, nodes)
	if err != nil {
		return err
	}
	if err := state.checkAdmissionBounds(index, admitted, order); err != nil {
		return err
	}
	return detectCycles(admitted)
}

// admitWorkNodes validates and decodes new Work in submission order and enforces
// one Work per backing Issue.
func admitWorkNodes(index *admissionIndex, nodes []any) (map[string]WorkDefinition, []string, error) {
	admitted := map[string]WorkDefinition{}
	order := []string{}
	for _, value := range nodes {
		node, err := validateWorkValue(value)
		if err != nil {
			return nil, nil, err
		}
		var work WorkDefinition
		if err := decodeInto(node, &work); err != nil {
			return nil, nil, err
		}
		if _, duplicate := admitted[work.WorkID]; duplicate {
			return nil, nil, queueError("graph_invalid", "duplicate node key within one submission")
		}
		admitted[work.WorkID] = work
		order = append(order, work.WorkID)
		if err := index.checkIssueBindings(work, admitted, order[:len(order)-1]); err != nil {
			return nil, nil, err
		}
	}
	return admitted, order, nil
}

// checkIssueBindings enforces one Work per backing Issue and one successor per
// approval Issue; finish admits continuations one at a time, so the approval
// check consults only the index.
func (index *admissionIndex) checkIssueBindings(work WorkDefinition, admitted map[string]WorkDefinition, earlier []string) error {
	if work.Tracker != nil {
		key := issueKey(*work.Tracker)
		if owner, ok := index.trackers[key]; ok && owner != work.WorkID {
			return queueError("tracker_binding_conflict", "one Work per tracker")
		}
		for _, id := range earlier {
			other := admitted[id]
			if other.Tracker != nil && issueKey(*other.Tracker) == key {
				return queueError("tracker_binding_conflict", "one Work per tracker")
			}
		}
	}
	if approval := approvalGate(work); approval != nil {
		if owner, ok := index.approvals[issueKey(*approval.Resource)]; ok && owner != work.WorkID {
			return queueError("issue_binding_conflict", "one successor per approval Issue")
		}
	}
	return nil
}

// checkAdmissionBounds checks predecessors, graph pools, graph vertex counts and
// per-pool pending counts of new Work.
func (state *Projection) checkAdmissionBounds(index *admissionIndex, admitted map[string]WorkDefinition, order []string) error {
	graphVertices := map[string]map[string]struct{}{}
	graphOrder := []string{}
	graphPools := map[string]string{}
	pending := map[string]int{}
	for _, id := range order {
		node := admitted[id]
		existing := index.graphs[node.GraphID]
		vertices, ok := graphVertices[node.GraphID]
		if !ok {
			vertices = map[string]struct{}{}
			if existing != nil {
				maps.Copy(vertices, existing.vertices)
			}
			graphOrder = append(graphOrder, node.GraphID)
		}
		vertices["work:"+node.WorkID] = struct{}{}
		if err := state.addEdgeVertices(node, admitted, vertices); err != nil {
			return err
		}
		graphVertices[node.GraphID] = vertices
		pool, known := graphPools[node.GraphID]
		if !known && existing != nil {
			pool, known = existing.pool, true
		}
		if known && pool != node.Pool {
			return queueError("graph_invalid", "graph must stay in one pool")
		}
		graphPools[node.GraphID] = node.Pool
		count, counted := pending[node.Pool]
		if !counted {
			count = index.pending[node.Pool]
		}
		pending[node.Pool] = count + 1
	}
	for _, graph := range graphOrder {
		if len(graphVertices[graph]) > graphNodes {
			return queueError("resource_limit", "graph exceeds %d Work and gate vertices", graphNodes)
		}
	}
	for _, count := range pending {
		if count > maxPendingWork {
			return queueError("resource_limit", "pool exceeds %d pending Work", maxPendingWork)
		}
	}
	return nil
}

// addEdgeVertices requires every Work predecessor of node to exist in its graph and
// pool, and adds its external gates to the graph vertices.
func (state *Projection) addEdgeVertices(node WorkDefinition, admitted map[string]WorkDefinition, vertices map[string]struct{}) error {
	for _, edge := range node.DependsOn {
		if edge.Kind != "work" {
			vertices[edgeKey(edge)] = struct{}{}
			continue
		}
		graph, pool, found := state.predecessorPlacement(edge.WorkID, admitted)
		if !found || graph != node.GraphID || pool != node.Pool {
			return queueError("dependency_invalid", "missing, foreign, or self predecessor of %s", node.NodeKey)
		}
	}
	return nil
}

// predecessorPlacement returns the graph and pool of new or existing Work.
func (state *Projection) predecessorPlacement(id string, admitted map[string]WorkDefinition) (graph, pool string, found bool) {
	if node, ok := admitted[id]; ok {
		return node.GraphID, node.Pool, true
	}
	if work, ok := state.Works[id]; ok {
		return work.GraphID, work.Pool, true
	}
	return "", "", false
}

// detectCycles reports the first Work dependency cycle among newly admitted Work,
// visiting depth-first roots in Work identity order.
func detectCycles(admitted map[string]WorkDefinition) error {
	colors := map[string]int{}
	path := []string{}
	var visit func(id string) error
	visit = func(id string) error {
		colors[id] = 1
		path = append(path, id)
		for _, edge := range admitted[id].DependsOn {
			if _, isNew := admitted[edge.WorkID]; edge.Kind != "work" || !isNew || colors[edge.WorkID] == 2 {
				continue
			}
			if colors[edge.WorkID] == 1 {
				cycle := []string{}
				for _, entry := range path[slices.Index(path, edge.WorkID):] {
					cycle = append(cycle, admitted[entry].NodeKey)
				}
				cycle = append(cycle, admitted[edge.WorkID].NodeKey)
				return queueError("dependency_cycle", "%s", strings.Join(cycle, " -> "))
			}
			if err := visit(edge.WorkID); err != nil {
				return err
			}
		}
		colors[id] = 2
		path = path[:len(path)-1]
		return nil
	}
	for _, id := range slices.Sorted(maps.Keys(admitted)) {
		if colors[id] == 2 {
			continue
		}
		if err := visit(id); err != nil {
			return err
		}
	}
	return nil
}

// DependencyStatus reports whether every predecessor edge of work is satisfied.
func (state Projection) DependencyStatus(work *WorkState) (bool, string) {
	for _, edge := range work.DependsOn {
		if edge.Kind == "work" {
			parent := state.Works[edge.WorkID]
			if parent == nil || parent.State == "cancelled" {
				return false, "dependency_failed"
			}
			if parent.State != "completed" {
				return false, "dependency_pending"
			}
			continue
		}
		observation, ok := state.Observations[gateKey(*edge.Resource, edge.Condition)]
		if !ok {
			return false, "external_unobserved"
		}
		if observation.State != "ready" {
			return false, "external_waiting"
		}
	}
	return true, "ready"
}

// HasFailedDependency reports whether work has any Work predecessor that is missing or cancelled.
func (state Projection) HasFailedDependency(work *WorkState) bool {
	for _, edge := range work.DependsOn {
		if edge.Kind != "work" {
			continue
		}
		parent := state.Works[edge.WorkID]
		if parent == nil || parent.State == "cancelled" {
			return true
		}
	}
	return false
}

func (state Projection) resultReferences(work *WorkState) ([]ResultReference, error) {
	refs := []ResultReference{}
	for _, edge := range work.DependsOn {
		if edge.Kind != "work" {
			continue
		}
		parent := state.Works[edge.WorkID]
		if parent == nil || parent.State != "completed" {
			return nil, queueError("dependency_pending", "predecessor Work has not completed")
		}
		refs = append(refs, ResultReference{WorkID: parent.WorkID, ResultCommitID: parent.CompletionID, Descriptor: parent.Effects})
	}
	return refs, nil
}

// Gates lists, per predecessor edge of work, "" for a Work edge and the observed
// state (or "unobserved") of an external gate; nil when work has no external gate.
func (state Projection) Gates(work *WorkState) []string {
	if work == nil || !slices.ContainsFunc(work.DependsOn, func(edge Dependency) bool { return edge.Kind != "work" }) {
		return nil
	}
	gates := make([]string, len(work.DependsOn))
	for index, edge := range work.DependsOn {
		if edge.Kind == "work" {
			continue
		}
		gates[index] = "unobserved"
		if observation, ok := state.Observations[gateKey(*edge.Resource, edge.Condition)]; ok {
			gates[index] = observation.State
		}
	}
	return gates
}
