package safeoutputs

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/workflow/model"
)

// Continuation routes. A route turns an accepted request_continuation into one
// trusted follow-up task; without a route the request is metadata only.
const (
	RequestContinuationRouteWorkqueue = "workqueue"
	RequestContinuationRouteIssue     = RouteIssue
	RequestContinuationRouteDispatch  = RouteDispatch

	// requestContinuationMaxDepthLimit bounds the automatic hop budget of one chain.
	requestContinuationMaxDepthLimit = 16
	// RequestContinuationInputName is the workflow_dispatch input a dispatch receiver declares.
	RequestContinuationInputName = "gh_aw_continuation"
	// requestContinuationAdmitAuthorization is the logical authorization name for
	// queue child admission at the worker finalizer.
	RequestContinuationAdmitAuthorization = "request_continuation:admit"
)

var RequestContinuationWorkflowIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]*$`)

func (c *safeOutputDecoder) parseRequestContinuationConfig(outputMap map[string]any) *model.RequestContinuationConfig {
	value, exists := outputMap["request-continuation"]
	if !exists || value == false {
		return nil
	}
	config := &model.RequestContinuationConfig{}
	config.Max = DefaultIntStr(1)
	fields, ok := value.(map[string]any)
	if !ok {
		return config
	}
	ParseBase(fields, &config.BaseSafeOutputConfig, 1)
	config.ParseError = parseRequestContinuationRouteFields(fields, config)
	return config
}

// parseRequestContinuationRouteFields reads the routed form's literal fields. Advisory
// forms (no route, workflow or max-depth key) keep the metadata-only parsing above.
func parseRequestContinuationRouteFields(fields map[string]any, config *model.RequestContinuationConfig) error {
	_, hasRoute := fields["route"]
	_, hasWorkflow := fields["workflow"]
	_, hasDepth := fields["max-depth"]
	if !hasRoute && !hasWorkflow && !hasDepth {
		return nil
	}
	for _, key := range SortedMapKeys(fields) {
		if !slices.Contains([]string{"route", "workflow", "max-depth", "max", "authorization"}, key) {
			return fmt.Errorf("safe-outputs.request-continuation.%s: unknown field for a continuation route; allowed fields are route, workflow, max-depth and max", key)
		}
	}
	if hasRoute {
		route, ok := fields["route"].(string)
		if !ok || strings.Contains(route, "${{") {
			return errors.New("safe-outputs.request-continuation.route: must be a literal workqueue, issue or dispatch")
		}
		if route != RequestContinuationRouteWorkqueue && route != RequestContinuationRouteIssue && route != RequestContinuationRouteDispatch {
			return fmt.Errorf("safe-outputs.request-continuation.route: unsupported route %q; use workqueue, issue or dispatch", route)
		}
		config.Route = route
	}
	if hasWorkflow {
		workflow, ok := fields["workflow"].(string)
		if !ok || !RequestContinuationWorkflowIDPattern.MatchString(workflow) || strings.Contains(workflow, "..") || strings.HasSuffix(workflow, ".md") || strings.HasSuffix(workflow, ".yml") || strings.HasSuffix(workflow, ".yaml") {
			return errors.New("safe-outputs.request-continuation.workflow: must be one literal workflow ID in this repository (a file basename without extension, not a path, pattern or expression)")
		}
		config.Workflow = workflow
	}
	if hasDepth {
		depth, ok := literalInteger(fields["max-depth"])
		if !ok || depth < 1 || depth > requestContinuationMaxDepthLimit {
			return fmt.Errorf("safe-outputs.request-continuation.max-depth: must be a literal integer from 1 to %d", requestContinuationMaxDepthLimit)
		}
		config.MaxDepth = depth
	}
	if config.Route == "" {
		if hasWorkflow {
			return errors.New("safe-outputs.request-continuation.workflow: requires route: dispatch")
		}
		return errors.New("safe-outputs.request-continuation.max-depth: requires route: workqueue or dispatch")
	}
	if raw, present := fields["max"]; present {
		if max, ok := literalInteger(raw); !ok || max != 1 {
			return errors.New("safe-outputs.request-continuation.max: a routed continuation accepts exactly one request; omit max or set max: 1")
		}
	}
	if hasWorkflow && config.Route != RequestContinuationRouteDispatch {
		return fmt.Errorf("safe-outputs.request-continuation.workflow: is only valid with route: dispatch, not route: %s", config.Route)
	}
	if config.Route == RequestContinuationRouteDispatch && !hasWorkflow {
		return errors.New("safe-outputs.request-continuation.workflow: route: dispatch requires the target workflow ID")
	}
	if hasDepth && config.Route == RequestContinuationRouteIssue {
		return errors.New("safe-outputs.request-continuation.max-depth: is not valid with route: issue; every issue-gated successor needs its own approval")
	}
	if config.MaxDepth == 0 && config.Route != RequestContinuationRouteIssue {
		config.MaxDepth = 1
	}
	return nil
}

// literalInteger accepts YAML/JSON integer literals (JSON imports decode as float64).
func literalInteger(value any) (int, bool) {
	switch v := value.(type) {
	case int:
		return v, true
	case int64:
		return int(v), v >= math.MinInt32 && v <= math.MaxInt32
	case uint64:
		return int(v), v <= math.MaxInt32
	case float64:
		return int(v), v == math.Trunc(v) && v >= math.MinInt32 && v <= math.MaxInt32
	default:
		return 0, false
	}
}

func SortedMapKeys(values map[string]any) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}

// RequestContinuationRoute returns the configured route, or "" for the advisory form.
func RequestContinuationRoute(config *model.SafeOutputsConfig) string {
	if config == nil || config.RequestContinuation == nil {
		return ""
	}
	return config.RequestContinuation.Route
}

// IsRoutedRequestContinuation reports whether request_continuation hands off work.
func IsRoutedRequestContinuation(config *model.SafeOutputsConfig) bool {
	return RequestContinuationRoute(config) != ""
}

// RequestContinuationMaxDepth is the compiled hop budget. Issue routes report the default
// of 1 for the manager's depth check; their gated successors always carry remaining 0.
func RequestContinuationMaxDepth(config *model.RequestContinuationConfig) int {
	if config == nil || config.Route == "" {
		return 0
	}
	if config.MaxDepth > 0 {
		return config.MaxDepth
	}
	return 1
}

// safeOutputHandlerBuiltin reports the effective builtin classification of a handler.
// A routed request_continuation authorizes future execution, so it never receives
// the advisory builtin exemption from global authorization.
func safeOutputHandlerBuiltin(config *model.SafeOutputsConfig, handler safeOutputHandlerDescriptor) bool {
	if handler.Key == "request-continuation" && IsRoutedRequestContinuation(config) {
		return false
	}
	return handler.Builtin
}
