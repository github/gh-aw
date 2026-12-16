package workflow

import (
	"github.com/github/gh-aw/pkg/workflow/model"
	"github.com/goccy/go-yaml"
)

// DefaultMarshalOptions retains the compiler's standard YAML formatting options.
var DefaultMarshalOptions = model.DefaultMarshalOptions

func marshalYAMLWithOptions(value any, options ...yaml.EncodeOption) ([]byte, error) {
	return model.MarshalYAMLWithOptions(value, options...)
}

func marshalYAMLWithImplicitMappingNulls(value any, options ...yaml.EncodeOption) ([]byte, error) {
	return marshalYAML(value, true, options...)
}

func marshalYAML(value any, implicitMappingNulls bool, options ...yaml.EncodeOption) ([]byte, error) {
	return model.MarshalYAML(value, implicitMappingNulls, options...)
}
