// Package wireshape derives the closed field sets of JSON wire records from Go
// struct tags and renders them as the JSON Schema that actions/setup/js reads.
package wireshape

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
)

// Shape is the closed field sets of one wire record, in struct field order. A
// field whose json tag lacks omitempty and omitzero is required.
type Shape struct {
	Required []string
	Optional []string
}

// Infer derives the Shape of a struct type from its json tags. Embedded
// structs contribute their fields, as encoding/json promotes them.
func Infer(t reflect.Type) (Shape, error) {
	if t.Kind() != reflect.Struct {
		return Shape{}, fmt.Errorf("wire record %s is not a struct", t)
	}
	var shape Shape
	for _, field := range reflect.VisibleFields(t) {
		tag := field.Tag.Get("json")
		name, options, _ := strings.Cut(tag, ",")
		if field.Anonymous {
			if name != "" {
				return Shape{}, fmt.Errorf("wire record %s: embedded field %s has a json name", t, field.Name)
			}
			continue
		}
		if !field.IsExported() || tag == "-" {
			continue
		}
		if name == "" {
			name = field.Name
		}
		flags := strings.Split(options, ",")
		if slices.Contains(flags, "omitempty") || slices.Contains(flags, "omitzero") {
			shape.Optional = append(shape.Optional, name)
		} else {
			shape.Required = append(shape.Required, name)
		}
	}
	return shape, nil
}

// Schema renders the named struct types as one JSON Schema document. Each
// $defs entry lists a record's required and optional field names and closes
// the record; field values are left unconstrained.
func Schema(title string, types map[string]reflect.Type) ([]byte, error) {
	defs := make(map[string]*jsonschema.Schema, len(types))
	for name, t := range types {
		shape, err := Infer(t)
		if err != nil {
			return nil, err
		}
		order := slices.Concat(shape.Required, shape.Optional)
		properties := make(map[string]*jsonschema.Schema, len(order))
		for _, field := range order {
			properties[field] = &jsonschema.Schema{}
		}
		defs[name] = &jsonschema.Schema{
			Type:                 "object",
			Properties:           properties,
			PropertyOrder:        order,
			Required:             shape.Required,
			AdditionalProperties: &jsonschema.Schema{Not: &jsonschema.Schema{}},
		}
	}
	data, err := json.MarshalIndent(&jsonschema.Schema{
		Schema:      "https://json-schema.org/draft/2020-12/schema",
		Title:       title,
		Description: "Generated from Go struct tags by `make sync-wire-shapes`; do not edit. Each $defs entry lists the required and optional fields of one closed wire record. Field values are validated in code, not by this schema.",
		Defs:        defs,
	}, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}
