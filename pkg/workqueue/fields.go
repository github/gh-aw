package workqueue

import (
	"reflect"

	"github.com/github/gh-aw/pkg/wireshape"
)

// shape is the closed field sets of one wire record.
type shape struct {
	required []string
	optional []string
}

// fieldsOf derives the closed field sets of wire struct T from its json tags,
// so the structs in types.go are the single schema source. It panics if T is
// not a wire struct; callers pass only the package's own wire types.
func fieldsOf[T any]() (required, optional []string) {
	inferred, err := wireshape.Infer(reflect.TypeFor[T]())
	if err != nil {
		panic(err)
	}
	return inferred.Required, inferred.Optional
}

func shapeOf[T any]() shape {
	required, optional := fieldsOf[T]()
	return shape{required, optional}
}
