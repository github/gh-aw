package connectors

import (
	"encoding/json"
	"fmt"
)

// NewService freezes an AW declaration and its inline grants without file I/O.
func NewService(spec ConnectorSpec, connection Connection) (*Service, error) {
	return newInlineService(spec, connection, true)
}

// NewServiceFromCompiled freezes a compiler-normalized snapshot whose selected
// trigger config has already been validated against its declaration.
func NewServiceFromCompiled(spec ConnectorSpec, connection Connection) (*Service, error) {
	return newInlineService(spec, connection, false)
}

func newInlineService(spec ConnectorSpec, connection Connection, declaration bool) (*Service, error) {
	data, err := json.Marshal(struct {
		Spec       ConnectorSpec
		Connection Connection
	}{spec, connection})
	if err != nil {
		return nil, fmt.Errorf("encode connector declaration: %w", err)
	}
	var frozen struct {
		Spec       ConnectorSpec
		Connection Connection
	}
	if err := Decode(data, &frozen); err != nil {
		return nil, err
	}
	if declaration {
		err = frozen.Spec.ValidateDeclaration()
	} else {
		err = frozen.Spec.Validate()
	}
	if err != nil {
		return nil, err
	}
	if err := validateConnection(frozen.Spec, frozen.Connection); err != nil {
		return nil, err
	}
	return &Service{
		spec: frozen.Spec, connection: frozen.Connection,
		definition: "aw:" + frozen.Spec.ID, path: "aw:" + frozen.Spec.ID,
	}, nil
}
