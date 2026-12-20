//go:build !js && !wasm

package workqueue

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/workqueue/protocol"
)

// The aw_context input of a worker launch (aw_context.cjs#buildAwContext as the
// dispatcher uses it): the dispatcher's OTLP trace and setup span, so the
// worker's spans join the tick that launched it.

// launchAwContextInput is the JSON {otel_trace_id, otel_parent_span_id} of the
// run's aw_context. It fails as buildAwContext does when the run's
// inbound aw_context carries an invalid webhook context.
func launchAwContextInput(runtime *runtime, payload object) (string, error) {
	if err := validateInboundWebhookContext(readInboundAwContext(payload)); err != nil {
		return "", err
	}
	data, err := protocol.MarshalJSON(struct {
		TraceID      string `json:"otel_trace_id"`
		ParentSpanID string `json:"otel_parent_span_id"`
	}{runtime.Getenv("GITHUB_AW_OTEL_TRACE_ID"), runtime.Getenv("GITHUB_AW_OTEL_PARENT_SPAN_ID")})
	return string(data), err
}

// parseInboundAwContext is an aw_context delivered as a JSON string
// (workflow_call, workflow_dispatch) or a plain object (repository_dispatch);
// anything else is absent.
func parseInboundAwContext(raw any) object {
	switch value := raw.(type) {
	case object:
		return value
	case string:
		trimmed := strings.TrimFunc(value, protocol.IsSpace)
		if trimmed == "" {
			return nil
		}
		decoder := json.NewDecoder(strings.NewReader(trimmed))
		decoder.UseNumber()
		var parsed any
		if decoder.Decode(&parsed) != nil || decoder.More() {
			return nil
		}
		context, _ := parsed.(object)
		return context
	}
	return nil
}

// readInboundAwContext is the run's inbound aw_context, if any.
func readInboundAwContext(payload object) object {
	inputs, _ := payload["inputs"].(object)
	if context := parseInboundAwContext(inputs["aw_context"]); context != nil {
		return context
	}
	client, _ := payload["client_payload"].(object)
	return parseInboundAwContext(client["aw_context"])
}

// webhookRejection is webhook_context.cjs#reject.
func webhookRejection(message string) error {
	return protocol.PlainError("ERR_VALIDATION: Webhook validation failed: " + message)
}

// validateInboundWebhookContext applies the structural rules of
// normalizeWebhookContext to an inbound aw_context.webhook: the closed webhook
// and delivery shapes, unique delivery identities and closed resource payload
// members.
func validateInboundWebhookContext(awContext object) error {
	if !protocol.Has(awContext, "webhook") {
		return nil
	}
	webhook, ok := awContext["webhook"].(object)
	if event, isString := webhook["event"].(string); !ok || !isString || event == "" {
		return webhookRejection("aw_context.webhook.event must be a supported webhook event")
	}
	for key := range webhook {
		if key != "event" && key != "deliveries" {
			return webhookRejection("aw_context.webhook accepts only event and deliveries")
		}
	}
	deliveries, ok := webhook["deliveries"].([]any)
	if !ok || len(deliveries) == 0 {
		return webhookRejection("aw_context.webhook.deliveries must be a non-empty array")
	}
	seen := map[string]any{}
	for _, value := range deliveries {
		delivery, ok := value.(object)
		id, isString := delivery["delivery_id"].(string)
		if !ok || !isString || protocol.IsBlank(id) || slices.ContainsFunc(mapKeys(delivery), func(key string) bool { return key != "delivery_id" && key != "payload" }) {
			return webhookRejection("each webhook delivery must contain a non-empty delivery_id and an inline payload, without per-delivery event overrides")
		}
		payload, ok := delivery["payload"].(object)
		if !ok {
			return webhookRejection("each webhook delivery payload must be an inline webhook object")
		}
		if prior, duplicate := seen[id]; duplicate && !reflect.DeepEqual(prior, delivery["payload"]) {
			return webhookRejection("duplicate webhook delivery_id has conflicting payloads")
		}
		for key := range payload {
			if key != "url" && key != "type" && key != "filters" {
				return webhookRejection("webhook payload accepts only a canonical resource URL, type array, and declared filter values; fetch resource details with an authenticated provider client")
			}
		}
		if _, duplicate := seen[id]; !duplicate {
			seen[id] = delivery["payload"]
		}
	}
	return nil
}

func mapKeys(record object) []string {
	keys := make([]string, 0, len(record))
	for key := range record {
		keys = append(keys, key)
	}
	return keys
}
