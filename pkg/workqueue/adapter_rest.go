//go:build !js && !wasm

package workqueue

import (
	"context"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

var (
	restAdapterRoute     = regexp.MustCompile(`^/repos/\{owner\}/\{repo\}/[A-Za-z0-9_{}./-]+$`)
	restRouteSelector    = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)
	restAdapterMethods   = []string{"POST", "PUT", "PATCH"}
	restReservedFields   = []string{"owner", "repo", "method", "url", "baseUrl", "headers", "request", "token", "auth", "data", "mediaType", "__proto__", "constructor", "prototype", "claim_handle", "claim_id", "work_id", "dispatch_id", "receipt_id"}
	maxAdapterInputBytes = 1024 * 1024
)

// restRouteFields are the {selectors} of a fixed repository-relative REST route.
func restRouteFields(route any) ([]string, error) {
	text, ok := route.(string)
	if !ok || !restAdapterRoute.MatchString(text) || strings.Contains(text, "..") || strings.Contains(text, "//") {
		return nil, plainError("E001: Trusted REST adapter requires a fixed repository-relative route")
	}
	fields := []string{}
	for _, match := range routeTemplateField.FindAllStringSubmatch(text, -1) {
		fields = append(fields, match[1])
	}
	if strings.ContainsAny(routeTemplateField.ReplaceAllString(text, ""), "{}") {
		return nil, plainError("Malformed trusted REST adapter route")
	}
	return fields, nil
}

// validateRESTAdapter checks a github_rest adapter's fixed request.
func validateRESTAdapter(adapter object) error {
	request, err := closed(adapter["request"], []string{"method", "route", "permission"}, nil, "trusted REST adapter request", "ledger_invalid")
	if err != nil {
		return err
	}
	if method, _ := request["method"].(string); !slices.Contains(restAdapterMethods, method) {
		return plainError("Trusted REST adapter requires an explicit supported mutation method")
	}
	if permission, _ := request["permission"].(string); !slices.Contains(adapterWritePermission, permission) {
		return plainError("Trusted REST adapter requires an explicit native write permission")
	}
	fields, err := restRouteFields(request["route"])
	if err != nil {
		return err
	}
	declared := adapterDeclarations(adapter)
	if len(declared) == 0 || len(declared) > 64 || slices.ContainsFunc(declared, func(field string) bool {
		return !adapterMessageField.MatchString(field) || slices.Contains(restReservedFields, field)
	}) {
		return plainError("Trusted REST adapter has invalid or reserved effect fields")
	}
	for _, field := range fields {
		if field != "owner" && field != "repo" && !slices.Contains(declared, field) {
			return plainError("Trusted REST route contains an unbound selector")
		}
	}
	return nil
}

// adapterInputFields are the adapter's fixed fields plus the message's mapped ones.
func adapterInputFields(adapter, message object, missing string) (object, error) {
	fields := object{}
	if expected, ok := adapter["expected"].(object); ok {
		for key, value := range expected {
			fields[key] = jsonClone(value)
		}
	}
	if fieldMap, ok := adapter["field-map"].(object); ok {
		for _, field := range sortedKeys(fieldMap) {
			value, ok := message[field]
			if !ok {
				return nil, plainError(missing)
			}
			fields[field] = value
		}
	}
	return fields, nil
}

// adapterStagedResult is a staged adapter's preview result.
func adapterStagedResult(handle string) object {
	return object{"success": true, "staged": true, "claim_handle": handle}
}

// executeRESTAdapter performs a github_rest adapter effect.
func (x *claimExecution) executeRESTAdapter(ctx context.Context, effect claimEffectRequest, staged bool) (object, error) {
	adapterValue, message := effect.Adapter, effect.Message
	adapter, ok := jsonClone(adapterValue).(object)
	if !ok {
		return nil, queueError("request_invalid", "Claim adapter must be an object")
	}
	if err := validateRESTAdapter(adapter); err != nil {
		return nil, err
	}
	target, _ := adapter["target-repo"].(string)
	if repo, ok := message["repo"]; ok && repo != target {
		return nil, plainError("Explicit Claim repository conflicts with its trusted REST adapter")
	}
	if _, err := x.assertAuthorized(ctx, withField(message, "repo", target), !staged); err != nil {
		return nil, err
	}
	if staged {
		return adapterStagedResult(x.identity.ClaimHandle), nil
	}
	owner, repo := splitRepository(target)
	fields, err := adapterInputFields(adapter, message, "Trusted REST adapter is missing a declared input field")
	if err != nil {
		return nil, err
	}
	if err := boundedBytes(fields, maxAdapterInputBytes, "adapter input"); err != nil {
		if ErrorCode(err) == "resource_limit" {
			return nil, plainError("Trusted REST effect input exceeds its byte ceiling")
		}
		return nil, err
	}
	request, _ := adapter["request"].(object)
	template, _ := request["route"].(string)
	values := withField(withField(fields, "owner", owner), "repo", repo)
	var failure error
	route := routeTemplateField.ReplaceAllStringFunc(template, func(field string) string {
		value := values[field[1:len(field)-1]]
		text, isText := value.(string)
		if number, isNumber := safeInteger(value); isNumber {
			text, isText = strconv.FormatInt(number, 10), true
		}
		if !isText || utf16Length(text) > 256 || !restRouteSelector.MatchString(text) || text == "." || text == ".." {
			failure = plainError("Trusted REST route requires a bounded concrete selector")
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
		return nil, plainError("Trusted REST response has no lossless native resource identity")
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
