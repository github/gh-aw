package cli

import (
	"reflect"

	"github.com/github/gh-aw/pkg/connectors"
	"github.com/github/gh-aw/pkg/wireshape"
	"github.com/github/gh-aw/pkg/workflow"
)

// GenerateWireShapesSchema renders the closed wire records of every package
// as actions/setup/js/wire_shapes.schema.json. Names are "<domain>.<record>".
func GenerateWireShapesSchema() ([]byte, error) {
	types := map[string]reflect.Type{}
	for domain, registry := range map[string]map[string]reflect.Type{
		"workflow":   workflow.WireTypes(),
		"connectors": connectors.WireTypes(),
	} {
		for name, t := range registry {
			types[domain+"."+name] = t
		}
	}
	return wireshape.Schema("gh-aw wire records", types)
}
