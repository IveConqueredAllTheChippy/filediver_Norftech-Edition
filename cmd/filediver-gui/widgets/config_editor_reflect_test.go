package widgets

import (
	"reflect"
	"strings"
	"testing"

	"github.com/xypwn/filediver/app/appconfig"
)

// The editor's reflect calls must not panic for any field, advanced ones included.
func TestConfigEditorFieldsReflect(t *testing.T) {
	var cfg appconfig.Config
	configV := reflect.ValueOf(&cfg).Elem()
	for _, field := range appconfig.ConfigFields.Fields {
		if field.IsCategory {
			continue
		}
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Errorf("field %v (tags %v): %v", field.Name, field.Tags, r)
				}
			}()
			valV := configV
			for name := range strings.SplitSeq(field.Name, ".") {
				valV = valV.FieldByName(name)
			}
			defaultVal := field.DefaultValue()
			_ = valV.Equal(reflect.ValueOf(defaultVal))
			valV.Set(reflect.ValueOf(defaultVal))
			switch field.Type.Kind() {
			case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
				reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
				reflect.Float32, reflect.Float64:
				_ = valV.Addr()
				if field.RangeMin != nil && field.RangeMax != nil {
					minPtr := reflect.New(valV.Type())
					maxPtr := reflect.New(valV.Type())
					minPtr.Elem().Set(reflect.ValueOf(field.RangeMin))
					maxPtr.Elem().Set(reflect.ValueOf(field.RangeMax))
				}
			}
			_ = configEditorFieldFullHelp(field)
		}()
	}
	for _, adv := range []bool{false, true} {
		for _, q := range []string{"", "a", "-x"} {
			_ = configEditorShownFields(q, adv)
		}
	}
}
