//go:build !js && !wasm

package workqueue

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

const awcontextBuildPayloadRule = "webhook payload accepts only a canonical resource URL, type array, and declared filter values; fetch resource details with an authenticated provider client"

func awcontextBuildWebhook(deliveries ...any) object {
	return object{"webhook": object{"event": "issues", "deliveries": deliveries}}
}

func awcontextBuildDelivery(id string, payload any) object {
	return object{"delivery_id": id, "payload": payload}
}

func TestAwcontextBuildParseInbound(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		raw  any
		want object
	}{
		{name: "object", raw: object{"a": "b"}, want: object{"a": "b"}},
		{name: "json string", raw: " \ufeff{\"n\":1}\n", want: object{"n": json.Number("1")}},
		{name: "blank string", raw: " \t"},
		{name: "invalid json", raw: "{"},
		{name: "trailing value", raw: `{} {}`},
		{name: "json array", raw: `[1]`},
		{name: "number", raw: json.Number("1")},
		{name: "absent", raw: nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tc.want, parseInboundAwContext(tc.raw))
		})
	}
}

func TestAwcontextBuildReadInbound(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		payload object
		want    object
	}{
		{name: "inputs win", payload: object{"inputs": object{"aw_context": `{"from":"inputs"}`}, "client_payload": object{"aw_context": object{"from": "client"}}}, want: object{"from": "inputs"}},
		{name: "client payload", payload: object{"inputs": object{"aw_context": ""}, "client_payload": object{"aw_context": object{"from": "client"}}}, want: object{"from": "client"}},
		{name: "none", payload: object{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tc.want, readInboundAwContext(tc.payload))
		})
	}
}

func TestAwcontextBuildValidateWebhook(t *testing.T) {
	t.Parallel()
	payload := object{"url": "https://github.com/o/r/issues/1", "type": []any{"issue"}}
	cases := []struct {
		name    string
		context object
		message string
	}{
		{name: "no webhook", context: object{"other": true}},
		{name: "nil context", context: nil},
		{name: "valid", context: awcontextBuildWebhook(awcontextBuildDelivery("d1", payload), awcontextBuildDelivery("d1", payload), awcontextBuildDelivery("d2", object{"filters": object{}}))},
		{name: "webhook not object", context: object{"webhook": "x"}, message: "aw_context.webhook.event must be a supported webhook event"},
		{name: "empty event", context: object{"webhook": object{"event": ""}}, message: "aw_context.webhook.event must be a supported webhook event"},
		{name: "extra member", context: object{"webhook": object{"event": "issues", "deliveries": []any{}, "extra": 1}}, message: "aw_context.webhook accepts only event and deliveries"},
		{name: "no deliveries", context: object{"webhook": object{"event": "issues"}}, message: "aw_context.webhook.deliveries must be a non-empty array"},
		{name: "empty deliveries", context: awcontextBuildWebhook(), message: "aw_context.webhook.deliveries must be a non-empty array"},
		{name: "delivery not object", context: awcontextBuildWebhook("x"), message: "each webhook delivery must contain a non-empty delivery_id"},
		{name: "blank delivery id", context: awcontextBuildWebhook(awcontextBuildDelivery(" ", payload)), message: "each webhook delivery must contain a non-empty delivery_id"},
		{name: "event override", context: awcontextBuildWebhook(object{"delivery_id": "d", "payload": payload, "event": "push"}), message: "each webhook delivery must contain a non-empty delivery_id and an inline payload, without per-delivery event overrides"},
		{name: "payload not object", context: awcontextBuildWebhook(awcontextBuildDelivery("d", "x")), message: "each webhook delivery payload must be an inline webhook object"},
		{name: "conflicting duplicate", context: awcontextBuildWebhook(awcontextBuildDelivery("d", payload), awcontextBuildDelivery("d", object{})), message: "duplicate webhook delivery_id has conflicting payloads"},
		{name: "payload extra member", context: awcontextBuildWebhook(awcontextBuildDelivery("d", object{"title": "x"})), message: awcontextBuildPayloadRule},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := validateInboundWebhookContext(tc.context)
			if tc.message == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, "ERR_VALIDATION: Webhook validation failed: "+tc.message)
		})
	}
}

func TestAwcontextBuildLaunchInput(t *testing.T) {
	t.Parallel()
	rt := &runtime{Env: map[string]string{"GITHUB_AW_OTEL_TRACE_ID": "trace<&>", "GITHUB_AW_OTEL_PARENT_SPAN_ID": "span"}}
	cases := []struct {
		name    string
		rt      *runtime
		payload object
		want    string
		message string
	}{
		{name: "trace and span", rt: rt, payload: object{}, want: `{"otel_trace_id":"trace<&>","otel_parent_span_id":"span"}`},
		{name: "unset env", rt: &runtime{Env: map[string]string{}}, payload: object{}, want: `{"otel_trace_id":"","otel_parent_span_id":""}`},
		{name: "invalid inbound webhook", rt: rt, payload: object{"inputs": object{"aw_context": `{"webhook":{}}`}}, message: "aw_context.webhook.event must be a supported webhook event"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := launchAwContextInput(tc.rt, tc.payload)
			if tc.message != "" {
				require.ErrorContains(t, err, tc.message)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
		})
	}
}
