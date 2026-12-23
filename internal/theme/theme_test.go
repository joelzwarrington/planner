package theme

import (
	"reflect"
	"testing"
)

func TestDefaultIsComplete(t *testing.T) {
	for _, isDark := range []bool{true, false} {
		v := reflect.ValueOf(Default().Tokens(isDark))
		for i := range v.NumField() {
			if v.Field(i).IsNil() {
				t.Errorf("dark %v: %s has no color", isDark, v.Type().Field(i).Name)
			}
		}
	}
}
