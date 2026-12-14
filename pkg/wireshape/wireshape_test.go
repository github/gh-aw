//go:build !integration

package wireshape

import (
	"reflect"
	"slices"
	"testing"
)

func TestInfer(t *testing.T) {
	t.Parallel()

	type basicRecord struct {
		A       string `json:"a"`
		B       string `json:"b,omitempty"`
		C       int    `json:"c,omitzero"`
		Ignored string `json:"-"`
		D       string
		hidden  string
	}
	_ = basicRecord{hidden: ""}.hidden

	type embeddedFields struct {
		Base string `json:"base"`
		Opt  string `json:"opt,omitempty"`
	}

	type embeddingRecord struct {
		Own string `json:"own,omitempty"`
		embeddedFields
	}

	type namedEmbeddedRecord struct {
		embeddedFields `json:"x"`
	}

	tests := []struct {
		name         string
		typ          reflect.Type
		wantRequired []string
		wantOptional []string
		wantErr      bool
	}{
		{
			name:         "basic tags, untagged exported, ignored, unexported",
			typ:          reflect.TypeFor[basicRecord](),
			wantRequired: []string{"a", "D"},
			wantOptional: []string{"b", "c"},
		},
		{
			name:         "embedded struct after own optional field",
			typ:          reflect.TypeFor[embeddingRecord](),
			wantRequired: []string{"base"},
			wantOptional: []string{"own", "opt"},
		},
		{
			name:    "embedded struct with json name",
			typ:     reflect.TypeFor[namedEmbeddedRecord](),
			wantErr: true,
		},
		{
			name:    "non-struct type",
			typ:     reflect.TypeFor[string](),
			wantErr: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := Infer(tc.typ)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("Infer(%s) succeeded with %+v; want error", tc.typ, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("Infer(%s) error: %v", tc.typ, err)
			}
			if !slices.Equal(got.Required, tc.wantRequired) {
				t.Errorf("Required = %v, want %v", got.Required, tc.wantRequired)
			}
			if !slices.Equal(got.Optional, tc.wantOptional) {
				t.Errorf("Optional = %v, want %v", got.Optional, tc.wantOptional)
			}
		})
	}
}
