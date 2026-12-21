package planner

import (
	"reflect"
	"slices"
	"testing"

	"joelw.dev/planner/calendartxt"
)

// TestSetFields fails if a field is added to Event but not to setFields.
func TestSetFields(t *testing.T) {
	var from, e calendartxt.Event
	skip := []string{"Description", "Projects", "Contexts", "Tags"}
	v := reflect.ValueOf(&from).Elem()
	for i := range v.NumField() {
		field := v.Type().Field(i)
		if !field.IsExported() || slices.Contains(skip, field.Name) {
			continue
		}
		switch f := v.Field(i); f.Kind() {
		case reflect.String:
			f.SetString("x")
		case reflect.Bool:
			f.SetBool(true)
		case reflect.Int:
			f.SetInt(1)
		case reflect.Slice:
			f.Set(reflect.MakeSlice(f.Type(), 1, 1))
		case reflect.Pointer:
			f.Set(reflect.New(f.Type().Elem()))
		default:
			switch f.Interface().(type) {
			case calendartxt.Person:
				f.Set(reflect.ValueOf(calendartxt.Person{Name: "x"}))
			default:
				f.Set(reflect.ValueOf(Today()))
			}
		}
	}
	setFields(&e, from)
	if !reflect.DeepEqual(e, from) {
		t.Errorf("got\n%+v\nwant\n%+v", e, from)
	}
}
