package workqueue

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/github/gh-aw/pkg/workqueue/protocol"
)

// Queue operation spans: one span per outermost
// operation; nested reads and publications add their counts to it. Spans are
// emitted only when GITHUB_AW_OTEL_TRACE_ID is a valid trace ID.

const telemetryPrefix = "gh-aw.work_queue."

var (
	telemetryTraceIDPattern = regexp.MustCompile(runtimePatternTelemetryTraceID)
	telemetryOutcomes       = runtimeEnums["TelemetryOutcome"]
	telemetryReasons        = runtimeEnums["TelemetryReason"]
	telemetryRequests       = runtimeEnums["TelemetryRequest"]
	telemetryTransitions    = runtimeEnums["TelemetryTransition"]
	telemetryQueueErrors    = runtimeEnums["TelemetryQueueError"]
)

type telemetryValueKind uint8

const (
	telemetryStringKind telemetryValueKind = iota
	telemetryIntKind
	telemetryBoolKind
)

type telemetryValue struct {
	kind telemetryValueKind
	text string
	num  int64
	flag bool
}

func stringValue(value string) telemetryValue {
	return telemetryValue{kind: telemetryStringKind, text: value}
}

func intValue(value int64) telemetryValue {
	return telemetryValue{kind: telemetryIntKind, num: value}
}

func boolValue(value bool) telemetryValue {
	return telemetryValue{kind: telemetryBoolKind, flag: value}
}

// telemetryAttribute is one span attribute.
type telemetryAttribute struct {
	Key   string
	Value telemetryValue
}

// spanExporter exports one queue span: OTLP (otlp.go), or nothing in WASM
// builds (telemetry_wasm.go). Tests replace it.
var spanExporter = defaultSpanExporter

// telemetryResult is what an observed operation reports about its verified result.
type telemetryResult struct {
	State     *protocol.Projection
	Committed bool
	Recovered bool
	Commit    *protocol.QueueCommit
	// Outcome is a string result state (started, bound, …), Reason a dispatch reason.
	Outcome string
	Reason  string
}

// queueOperation accumulates the attributes of one outermost operation.
type queueOperation struct {
	names      []string
	attributes map[string]telemetryValue
	snapshot   *protocol.Projection
	err        error
}

type queueOperationKey struct{}

func (operation *queueOperation) set(key string, value telemetryValue) {
	name := telemetryPrefix + key
	if _, ok := operation.attributes[name]; !ok {
		operation.names = append(operation.names, name)
	}
	operation.attributes[name] = value
}

func (operation *queueOperation) increment(key string) {
	current, ok := operation.attributes[telemetryPrefix+key]
	if ok && current.kind != telemetryIntKind {
		operation.err = errors.New("workqueue telemetry counter is not an integer")
		return
	}
	operation.set(key, intValue(current.num+1))
}

func activeQueueOperation(ctx context.Context) *queueOperation {
	operation, _ := ctx.Value(queueOperationKey{}).(*queueOperation)
	return operation
}

// publicationAttempt counts one compare-and-swap attempt of the active operation.
func publicationAttempt(ctx context.Context) {
	if operation := activeQueueOperation(ctx); operation != nil {
		operation.increment("publication.attempts")
	}
}

// publicationRecovery counts a lost ("conflict") or unknown ("ambiguous") write.
func publicationRecovery(ctx context.Context, kind string) {
	if operation := activeQueueOperation(ctx); operation != nil {
		operation.increment("publication." + kind)
	}
}

func (operation *queueOperation) capture(result telemetryResult) {
	if result.State != nil {
		operation.snapshot = result.State
	}
	if result.Committed && !result.Recovered {
		operation.increment("publication.commits")
		if result.Commit != nil {
			for _, raw := range result.Commit.Operations {
				var header struct {
					Kind string `json:"kind"`
				}
				if json.Unmarshal(raw, &header) == nil && containsString(telemetryTransitions, header.Kind) {
					operation.increment("committed." + header.Kind)
				}
			}
		}
	}
	if result.Recovered {
		operation.increment("publication.recovered")
	}
	if result.Commit != nil && containsString(telemetryRequests, result.Commit.Request.Kind) {
		operation.set("request.kind", stringValue(result.Commit.Request.Kind))
	}
	if containsString(telemetryReasons, result.Reason) {
		operation.set("reason", stringValue(result.Reason))
	}
}

func containsString(values []string, value string) bool {
	return slices.Contains(values, value)
}

// snapshotAttributes are counts of the committed projection; never a decision input.
func snapshotAttributes(state *protocol.Projection) []telemetryAttribute {
	counts := map[string]int64{}
	for _, work := range state.Works {
		counts["work."+work.State]++
	}
	for _, claim := range state.Claims {
		if claim.State == "open" {
			counts["claims.open"]++
		}
	}
	for _, dispatch := range state.Dispatches {
		counts["dispatches."+dispatch.State]++
	}
	attributes := []telemetryAttribute{{"work.total", intValue(int64(len(state.Works)))}}
	for _, key := range []string{"work.available", "work.claimed", "work.completed", "work.cancelled", "claims.open", "dispatches.reserved", "dispatches.started", "dispatches.bound"} {
		attributes = append(attributes, telemetryAttribute{key, intValue(counts[key])})
	}
	return attributes
}

// telemetryErrorType is the queue error code of err, else its control classification.
func telemetryErrorType(err error) string {
	if code := protocol.ErrorCode(err); containsString(telemetryQueueErrors, code) {
		return code
	}
	return telemetryControlErrorType(err)
}

// observeQueueOperation runs execute as queue operation operation of repository's
// branch; nested calls contribute to the outermost operation's single span.
func observeQueueOperation(ctx context.Context, getenv func(string) string, repository, branch, operation string, execute func(context.Context) (telemetryResult, error)) error {
	if getenv == nil {
		getenv = os.Getenv
	}
	traceID := getenv("GITHUB_AW_OTEL_TRACE_ID")
	if !telemetryTraceIDPattern.MatchString(traceID) || traceID == strings.Repeat("0", 32) {
		_, err := execute(ctx)
		return err
	}
	if parent := activeQueueOperation(ctx); parent != nil {
		result, err := execute(ctx)
		if err == nil {
			parent.capture(result)
		}
		return err
	}
	start := time.Now()
	current := &queueOperation{attributes: map[string]telemetryValue{}}
	current.set("operation", stringValue(operation))
	for _, key := range []string{"publication.attempts", "publication.conflict", "publication.ambiguous", "publication.commits", "publication.recovered"} {
		current.set(key, intValue(0))
	}
	result, err := execute(context.WithValue(ctx, queueOperationKey{}, current))
	isError := false
	if err != nil {
		isError = true
		current.set("error.type", stringValue(telemetryErrorType(err)))
	} else {
		current.capture(result)
		if containsString(telemetryOutcomes, result.Outcome) {
			current.set("outcome", stringValue(result.Outcome))
			isError = result.Outcome == "blocked"
		}
	}
	owner, repo, _ := strings.Cut(repository, "/")
	if identity, err := json.Marshal([]string{strings.ToLower(owner), strings.ToLower(repo), branch}); err == nil {
		sum := sha256.Sum256(identity)
		current.set("queue.id", stringValue(hex.EncodeToString(sum[:])))
	}
	current.set("snapshot.present", boolValue(current.snapshot != nil))
	if current.snapshot != nil {
		for _, attribute := range snapshotAttributes(current.snapshot) {
			current.set(attribute.Key, attribute.Value)
		}
	}
	if current.err != nil {
		fmt.Fprintln(os.Stderr, "[work-queue] Telemetry emission failed; queue state and publication are unchanged.")
		return err
	}
	attributes := make([]telemetryAttribute, 0, len(current.names))
	for _, name := range current.names {
		attributes = append(attributes, telemetryAttribute{name, current.attributes[name]})
	}
	spanExporter(getenv, "work_queue."+operation, attributes, start, time.Now(), isError)
	return err
}
