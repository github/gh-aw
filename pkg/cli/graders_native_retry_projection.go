package cli

type nativeRetryInvocation struct {
	path, layer, rawScope string
}

type nativeRetryProjectedAttempt struct {
	path, layer string
	data        map[string]any
}

// Match the shared session attemptHistory projection: raw canonical attempts
// shadow compatibility rows at the original path, before alias normalization.
func nativeRetryProjectAttempts(events []nativeSessionEvent) []nativeRetryProjectedAttempt {
	type slot struct {
		nativeRetryInvocation
		ordinal int64
	}
	canonical := make(map[slot]bool)
	for _, event := range events {
		if event.Type == "harness.attempt" {
			ordinal, _ := nativeRetrySafeInteger(event.Data["attempt"]) // Already validated against its manifest.
			invocation := nativeRetryRawInvocation(event, nativeString(event.Data["layer"]), event.Data)
			canonical[slot{invocation, ordinal}] = true
		}
	}

	type key struct {
		nativeRetryInvocation
		rawID      string
		startedAt  float64
		hasStarted bool
	}
	var projection []nativeRetryProjectedAttempt
	indices := make(map[key]int)
	add := func(invocation nativeRetryInvocation, data map[string]any) {
		rawID := data["attemptId"]
		if rawID == nil {
			rawID = data["attempt"]
		}
		start, numeric := nativeRetryNumber(data["startedAt"])
		hasStart := numeric && finiteNative(start) && start >= 0
		if !hasStart {
			start = 0
		}
		indexKey := key{invocation, canonicalJSON(nativeRetryKeyValue(rawID)), start, hasStart}
		row := nativeRetryProjectedAttempt{invocation.path, invocation.layer, data}
		if index, exists := indices[indexKey]; exists {
			projection[index] = row
			return
		}
		indices[indexKey] = len(projection)
		projection = append(projection, row)
	}
	for _, event := range events {
		if event.Type == "harness.attempt" {
			invocation := nativeRetryRawInvocation(event, nativeString(event.Data["layer"]), event.Data)
			add(invocation, event.Data)
			continue
		}
		for _, layer := range []struct{ field, name string }{{"attemptResults", "harness"}, {"startupAttemptResults", "startup"}} {
			rows, _ := event.Data[layer.field].([]any)
			for _, raw := range rows {
				data, _ := raw.(map[string]any)
				ordinal, ok := nativeRetrySafeInteger(data["attempt"])
				if !ok || ordinal < 1 {
					continue
				}
				invocation := nativeRetryRawInvocation(event, layer.name, data)
				if !canonical[slot{invocation, ordinal}] {
					add(invocation, data)
				}
			}
		}
	}
	return projection
}

func nativeRetryRawInvocation(event nativeSessionEvent, layer string, data map[string]any) nativeRetryInvocation {
	rawScope := data["startupAttemptId"]
	if rawScope == nil {
		rawScope = ""
		if match := startupAttemptPattern.FindStringSubmatch(nativeString(data["attemptId"])); len(match) > 1 {
			rawScope = match[1]
		}
	}
	return nativeRetryInvocation{nativeString(event.Provenance["path"]), layer, canonicalJSON(nativeRetryKeyValue(rawScope))}
}

func nativeRetryKeyValue(raw any) any {
	if number, ok := nativeRetryNumber(raw); ok {
		if !finiteNative(number) {
			return nil
		}
		return number + 0 // JSON.stringify canonicalizes negative zero.
	}
	switch value := raw.(type) {
	case []any:
		normalized := make([]any, len(value))
		for index, item := range value {
			normalized[index] = nativeRetryKeyValue(item)
		}
		return normalized
	case map[string]any:
		normalized := make(map[string]any, len(value))
		for key, item := range value {
			normalized[key] = nativeRetryKeyValue(item)
		}
		return normalized
	default:
		return raw
	}
}
