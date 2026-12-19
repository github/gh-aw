package workflow

import (
	"github.com/github/gh-aw/pkg/workflow/model"
)

type (
	TriggerSummary = model.TriggerSummary
	triggerInput   = model.TriggerInput
	checkoutPair   = model.CheckoutPair
)

func triggerMapping(on any) map[string]any {
	if name, ok := on.(string); ok {
		return map[string]any{name: nil}
	}
	mapping, _ := on.(map[string]any)
	return mapping
}
