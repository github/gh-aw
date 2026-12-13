package workqueue

import (
	"maps"
	"reflect"
)

// recordTypes names the closed wire records that are neither operations nor
// request parameters.
var recordTypes = map[string]reflect.Type{
	"QueueCommit":      reflect.TypeFor[QueueCommit](),
	"Request":          reflect.TypeFor[Request](),
	"Actor":            reflect.TypeFor[Actor](),
	"Resource":         reflect.TypeFor[Resource](),
	"WorkEdge":         reflect.TypeFor[workEdge](),
	"ExternalEdge":     reflect.TypeFor[externalEdge](),
	"WorkContinuation": reflect.TypeFor[WorkContinuation](),
	"Replacement":      reflect.TypeFor[Replacement](),
	"WorkSteering":     reflect.TypeFor[WorkSteering](),
	"DispatchProfile":  reflect.TypeFor[DispatchProfile](),
	"CheckpointState":  reflect.TypeFor[Projection](),
	"WorkState":        reflect.TypeFor[WorkState](),
	"Position":         reflect.TypeFor[Position](),
	"ClaimState":       reflect.TypeFor[ClaimState](),
	"DispatchState":    reflect.TypeFor[DispatchState](),
	"RunBinding":       reflect.TypeFor[RunBinding](),
	"LaunchRecord":     reflect.TypeFor[LaunchRecord](),
	"PolicyEnv":        reflect.TypeFor[policyEnvWire](),
	"PolicyIssues":     reflect.TypeFor[IssuesEnv](),
	"PolicyPool":       reflect.TypeFor[PoolEnv](),
	"Assignment":       reflect.TypeFor[Assignment](),
	"AssignmentClaim":  reflect.TypeFor[AssignmentClaim](),
	"ResultReference":  reflect.TypeFor[ResultReference](),
}

// operationTypes maps each closed operation kind to its wire struct.
var operationTypes = map[string]reflect.Type{
	"Work":              reflect.TypeFor[WorkDefinition](),
	"Observation":       reflect.TypeFor[ObservationOperation](),
	"Claim":             reflect.TypeFor[ClaimOperation](),
	"Dispatch":          reflect.TypeFor[DispatchOperation](),
	"Bound":             reflect.TypeFor[BoundOperation](),
	"Completion":        reflect.TypeFor[CompletionOperation](),
	"ClaimCancellation": reflect.TypeFor[ClaimCancellationOperation](),
	"WorkCancellation":  reflect.TypeFor[WorkCancellationOperation](),
	"Release":           reflect.TypeFor[ReleaseOperation](),
	"Checkpoint":        reflect.TypeFor[CheckpointOperation](),
	"TrackerLink":       reflect.TypeFor[TrackerLinkOperation](),
	"TrackerUpdate":     reflect.TypeFor[TrackerUpdateOperation](),
	"WorkSteer":         reflect.TypeFor[WorkSteerOperation](),
}

// parameterTypes maps each closed request kind to its parameters wire struct.
var parameterTypes = map[string]reflect.Type{
	"submit":        reflect.TypeFor[WorkIDsParameters](),
	"dispatch_next": reflect.TypeFor[DispatchParameters](),
	"launch":        reflect.TypeFor[DispatchIDParameters](),
	"bind":          reflect.TypeFor[DispatchIDParameters](),
	"finish":        reflect.TypeFor[DispatchIDParameters](),
	"release":       reflect.TypeFor[ReleaseParameters](),
	"cancel_work":   reflect.TypeFor[CancelWorkParameters](),
	"checkpoint":    reflect.TypeFor[CheckpointParameters](),
	"tracker_link":  reflect.TypeFor[TrackerLinkParameters](),
	"migrate":       reflect.TypeFor[WorkIDsParameters](),
}

var runtimeTypes = map[string]reflect.Type{
	"constants":    reflect.TypeFor[runtimeConstantsRequest](),
	"read":         reflect.TypeFor[runtimeReadRequest](),
	"replay":       reflect.TypeFor[runtimeReplayRequest](),
	"render":       reflect.TypeFor[runtimeRenderRequest](),
	"render_log":   reflect.TypeFor[runtimeRenderLogRequest](),
	"snapshot":     reflect.TypeFor[runtimeSnapshotRequest](),
	"submit_work":  reflect.TypeFor[runtimeSubmitWorkRequest](),
	"submit_graph": reflect.TypeFor[runtimeSubmitGraphRequest](),
	"cancel_work":  reflect.TypeFor[runtimeCancelWorkRequest](),
	"release":      reflect.TypeFor[runtimeReleaseRequest](),
	"checkpoint":   reflect.TypeFor[runtimeCheckpointRequest](),
}

// WireTypes names every closed work queue wire record: records by name,
// operations by kind, request parameters by "<kind>.parameters", and runtime
// bridge requests by "runtime.<op>". The names are $defs keys of
// actions/setup/js/wire_shapes.schema.json under "workqueue.".
func WireTypes() map[string]reflect.Type {
	types := maps.Clone(recordTypes)
	maps.Copy(types, operationTypes)
	for kind, t := range parameterTypes {
		types[kind+".parameters"] = t
	}
	for op, t := range runtimeTypes {
		types["runtime."+op] = t
	}
	return types
}
