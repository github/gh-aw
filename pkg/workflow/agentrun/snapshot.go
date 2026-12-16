package agentrun

import "reflect"

// Resolved settings are acyclic data. Copy their exported reference fields on
// both sides of the boundary, including typed values inside YAML maps. A JSON
// round trip would drop non-serialized fields and change numeric types.
func snapshot[T any](src T) T {
	dst := src
	copyReferences(reflect.ValueOf(&dst).Elem())
	return dst
}

func copyReferences(v reflect.Value) {
	switch v.Kind() {
	case reflect.Struct:
		for i := range v.NumField() {
			if field := v.Field(i); field.CanSet() {
				copyReferences(field)
			}
		}
	case reflect.Pointer, reflect.Interface:
		if v.IsNil() {
			return
		}
		value := reflect.New(v.Elem().Type())
		value.Elem().Set(v.Elem())
		copyReferences(value.Elem())
		if v.Kind() == reflect.Interface {
			v.Set(value.Elem())
		} else {
			v.Set(value)
		}
	case reflect.Slice:
		if v.IsNil() {
			return
		}
		dst := reflect.MakeSlice(v.Type(), v.Len(), v.Len())
		reflect.Copy(dst, v)
		v.Set(dst)
		for i := range v.Len() {
			copyReferences(v.Index(i))
		}
	case reflect.Map:
		if v.IsNil() {
			return
		}
		dst := reflect.MakeMapWithSize(v.Type(), v.Len())
		iter := v.MapRange()
		for iter.Next() {
			value := reflect.New(v.Type().Elem()).Elem()
			value.SetIterValue(iter)
			copyReferences(value)
			dst.SetMapIndex(iter.Key(), value)
		}
		v.Set(dst)
	}
}
