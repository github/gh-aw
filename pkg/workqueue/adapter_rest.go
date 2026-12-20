//go:build !js && !wasm

package workqueue

import (
	"context"
	"github.com/github/gh-aw/pkg/workqueue/protocol"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/github/gh-aw/pkg/sliceutil"
)

var (
	maxAdapterInputBytes = 1024 * 1024
)

// restRouteFields are the {selectors} of a fixed repository-relative REST route.
func restRouteFields(route any) ([]string, error) {
	text, ok := route.(string)
	if !ok || !RESTRoutePattern.MatchString(text) || strings.Contains(text, "..") || strings.Contains(text, "//") {
		return nil, protocol.PlainError("E001: Trusted REST adapter requires a fixed repository-relative route")
	}
	fields := []string{}
	for _, match := range RouteTemplateField.FindAllStringSubmatch(text, -1) {
		fields = append(fields, match[1])
	}
	if strings.ContainsAny(RouteTemplateField.ReplaceAllString(text, ""), "{}") {
		return nil, protocol.PlainError("Malformed trusted REST adapter route")
	}
	return fields, nil
}

// validateRESTAdapter checks a github_rest adapter's fixed request.
func validateRESTAdapter(adapter object) error {
	request, err := protocol.Closed(adapter["request"], []string{"method", "route", "permission"}, nil, "trusted REST adapter request", "ledger_invalid")
	if err != nil {
		return err
	}
	if method, _ := request["method"].(string); !slices.Contains(RESTAdapterMethods, method) {
		return protocol.PlainError("Trusted REST adapter requires an explicit supported mutation method")
	}
	if permission, _ := request["permission"].(string); !slices.Contains(AdapterWritePermissions, permission) {
		return protocol.PlainError("Trusted REST adapter requires an explicit native write permission")
	}
	fields, err := restRouteFields(request["route"])
	if err != nil {
		return err
	}
	declared := adapterDeclarations(adapter)
	if len(declared) == 0 || len(declared) > 64 || slices.ContainsFunc(declared, func(field string) bool {
		return !AdapterFieldPattern.MatchString(field) || slices.Contains(RESTReservedFields, field)
	}) {
		return protocol.PlainError("Trusted REST adapter has invalid or reserved effect fields")
	}
	for _, field := range fields {
		if field != "owner" && field != "repo" && !slices.Contains(declared, field) {
			return protocol.PlainError("Trusted REST route contains an unbound selector")
		}
	}
	return nil
}

// adapterStagedResult is a staged adapter's preview result.
func adapterStagedResult(handle string) object {
	return object{"success": true, "staged": true, "claim_handle": handle}
}

// authorizeEffect authorizes message on repository, its adapter's trusted
// destination; conflict rejects a message naming another. A staged effect ends
// with its preview result.
func (x *claimExecution) authorizeEffect(ctx context.Context, message object, repository, conflict string, staged bool) (object, object, error) {
	if value, ok := message["repo"]; ok && value != repository {
		return nil, nil, protocol.PlainError(conflict)
	}
	authorized, err := x.assertAuthorized(ctx, withField(message, "repo", repository), !staged)
	if err != nil || !staged {
		return authorized, nil, err
	}
	return nil, adapterStagedResult(x.identity.ClaimHandle), nil
}

// openAdapter validates a private copy of the effect's kind adapter, authorizes
// the message on the adapter's fixed repository and returns the bounded effect
// input: the adapter's fixed fields plus the message's mapped ones. A staged
// effect ends with its preview result.
func (x *claimExecution) openAdapter(ctx context.Context, effect claimEffectRequest, kind string, validate func(object) error, staged bool) (object, object, object, error) {
	adapter, ok := jsonClone(effect.Adapter).(object)
	if !ok {
		return nil, nil, nil, protocol.QueueError("request_invalid", "Claim adapter must be an object")
	}
	if err := validate(adapter); err != nil {
		return nil, nil, nil, err
	}
	target, _ := adapter["target-repo"].(string)
	if _, preview, err := x.authorizeEffect(ctx, effect.Message, target, "Explicit Claim repository conflicts with its trusted "+kind+" adapter", staged); preview != nil || err != nil {
		return nil, nil, preview, err
	}
	fields := object{}
	if expected, ok := adapter["expected"].(object); ok {
		for key, value := range expected {
			fields[key] = jsonClone(value)
		}
	}
	if fieldMap, ok := adapter["field-map"].(object); ok {
		for _, field := range sliceutil.SortedKeys(fieldMap) {
			value, ok := effect.Message[field]
			if !ok {
				return nil, nil, nil, protocol.PlainError("Trusted " + kind + " adapter is missing a declared input field")
			}
			fields[field] = value
		}
	}
	if err := protocol.BoundedBytes(fields, maxAdapterInputBytes, "adapter input"); err != nil {
		if protocol.ErrorCode(err) == "resource_limit" {
			return nil, nil, nil, protocol.PlainError("Trusted " + kind + " effect input exceeds its byte ceiling")
		}
		return nil, nil, nil, err
	}
	return adapter, fields, nil, nil
}

// executeRESTAdapter performs a github_rest adapter effect.
func (x *claimExecution) executeRESTAdapter(ctx context.Context, effect claimEffectRequest, staged bool) (object, error) {
	adapter, fields, preview, err := x.openAdapter(ctx, effect, "REST", validateRESTAdapter, staged)
	if preview != nil || err != nil {
		return preview, err
	}
	target, _ := adapter["target-repo"].(string)
	owner, repo := splitRepository(target)
	request, _ := adapter["request"].(object)
	template, _ := request["route"].(string)
	values := withField(withField(fields, "owner", owner), "repo", repo)
	var failure error
	route := RouteTemplateField.ReplaceAllStringFunc(template, func(field string) string {
		value := values[field[1:len(field)-1]]
		text, isText := value.(string)
		if number, isNumber := protocol.SafeInteger(value); isNumber {
			text, isText = strconv.FormatInt(number, 10), true
		}
		if !isText || utf16Length(text) > 256 || !protocol.RepositoryPartPattern.MatchString(text) || text == "." || text == ".." {
			failure = protocol.PlainError("Trusted REST route requires a bounded concrete selector")
			return ""
		}
		return encodeURIComponent(text)
	})
	if failure != nil {
		return nil, failure
	}
	selectors, _ := restRouteFields(template)
	body := object{}
	for key, value := range fields {
		if !slices.Contains(selectors, key) {
			body[key] = value
		}
	}
	method, _ := request["method"].(string)
	call := restEffectCall{Names: []string{"request"}, Method: method, Route: method + " " + route, URL: envAPIBase(x.rt.Env) + route, Params: body}
	if len(body) > 0 {
		call.Body = body
	}
	data, err := x.restWrite(ctx, call)
	if err != nil {
		return nil, err
	}
	id, err := nativeDecimalIdentity(data["id"])
	if err != nil {
		return nil, protocol.PlainError("Trusted REST response has no lossless native resource identity")
	}
	return object{"success": true, "repo": target, "id": id}, nil
}

// withField returns a copy of record with key set.
func withField(record object, key string, value any) object {
	copied := make(object, len(record)+1)
	maps.Copy(copied, record)
	copied[key] = value
	return copied
}
