package cli

import (
	"reflect"

	"github.com/github/gh-aw/pkg/connectors"
	"github.com/github/gh-aw/pkg/wireshape"
	"github.com/github/gh-aw/pkg/workflow"
	"github.com/github/gh-aw/pkg/workqueue"
)

// cliWireTypes names the JavaScript-written work queue artifacts whose
// validated records the CLI reads.
var cliWireTypes = map[string]reflect.Type{
	"WorkQueueSnapshot":     reflect.TypeFor[currentWorkQueueEnvelope](),
	"WorkQueueFinishIntent": reflect.TypeFor[workQueueFinishIntent](),
}

// GenerateWireShapesSchema renders the closed wire records of every package
// as actions/setup/js/wire_shapes.schema.json. Names are "<domain>.<record>".
func GenerateWireShapesSchema() ([]byte, error) {
	types := map[string]reflect.Type{}
	for domain, registry := range map[string]map[string]reflect.Type{
		"workqueue":  workqueue.WireTypes(),
		"workflow":   workflow.WireTypes(),
		"connectors": connectors.WireTypes(),
		"cli":        cliWireTypes,
	} {
		for name, t := range registry {
			types[domain+"."+name] = t
		}
	}
	return wireshape.Schema("gh-aw wire records", types)
}
