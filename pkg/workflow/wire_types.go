package workflow

import (
	"reflect"

	workqueuefeature "github.com/github/gh-aw/pkg/workflow/feature/workqueue"
)

// WireTypes names the compiled configuration records whose field sets
// actions/setup/js validates. The names are $defs keys of
// actions/setup/js/wire_shapes.schema.json under "workflow.".
func WireTypes() map[string]reflect.Type {
	return map[string]reflect.Type{
		"WorkQueueBackoff":           reflect.TypeFor[workqueuefeature.Backoff](),
		"WorkQueueDispatcher":        reflect.TypeFor[workQueueDispatcherConfig](),
		"WorkQueueClaimAdapter":      reflect.TypeFor[WorkQueueClaimAdapter](),
		"WorkQueueGitTree":           reflect.TypeFor[WorkQueueGitTree](),
		"WorkQueueRestRequest":       reflect.TypeFor[WorkQueueRestRequest](),
		"ConnectorWebhookSource":     reflect.TypeFor[ConnectorWebhookSource](),
		"WebhookCommandFilter":       reflect.TypeFor[WebhookCommandFilter](),
		"IssueStatusFilter":          reflect.TypeFor[IssueStatusFilterConfig](),
		"LedgerCompaction":           reflect.TypeFor[LedgerCompactionConfig](),
		"MemoryJSONSchema":           reflect.TypeFor[MemoryJSONSchemaConfig](),
		"WorkQueueMemoryPreparation": reflect.TypeFor[workQueueMemoryPreparation](),
	}
}
