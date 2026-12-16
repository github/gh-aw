package connectors

import "reflect"

// WireTypes names the compiled plan records whose field sets
// actions/setup/js validates. The names are $defs keys of
// actions/setup/js/wire_shapes.schema.json under "connectors.".
func WireTypes() map[string]reflect.Type {
	return map[string]reflect.Type{
		"CompiledPlan":           reflect.TypeFor[compiledPlan](),
		"Connection":             reflect.TypeFor[Connection](),
		"Binding":                reflect.TypeFor[Binding](),
		"Credential":             reflect.TypeFor[Credential](),
		"SecretRef":              reflect.TypeFor[SecretRef](),
		"Input":                  reflect.TypeFor[Input](),
		"Value":                  reflect.TypeFor[Value](),
		"Request":                reflect.TypeFor[Request](),
		"BinaryRequest":          reflect.TypeFor[BinaryRequest](),
		"Patch":                  reflect.TypeFor[Patch](),
		"Operation":              reflect.TypeFor[Operation](),
		"ReadTool":               reflect.TypeFor[ReadTool](),
		"RetryPolicy":            reflect.TypeFor[RetryPolicy](),
		"TrustedInput":           reflect.TypeFor[TrustedInput](),
		"TrustedPreflight":       reflect.TypeFor[TrustedPreflight](),
		"InputLookup":            reflect.TypeFor[InputLookup](),
		"CreatedResource":        reflect.TypeFor[CreatedResource](),
		"CreatedResourceReceipt": reflect.TypeFor[createdResourceReceipt](),
		"HTTPMCP":                reflect.TypeFor[HTTPMCP](),
		"MCPTool":                reflect.TypeFor[MCPTool](),
		"Trigger":                reflect.TypeFor[Trigger](),
		"EventPredicate":         reflect.TypeFor[EventPredicate](),
		"EventFilter":            reflect.TypeFor[EventFilter](),
		"EventVariant":           reflect.TypeFor[EventVariant](),
	}
}
