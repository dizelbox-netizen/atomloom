package strictjson

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
)

// Overlay applies canonical non-null fields to an owned copy of a typed
// configuration. Unknown/aliased keys and decoding errors leave target intact.
// Callers supply file byte limits and domain-specific semantic validation.
func Overlay(raw []byte, target any) error {
	v := reflect.ValueOf(target)
	if v.Kind() != reflect.Pointer || v.IsNil() || v.Elem().Kind() != reflect.Struct || Check(raw) != nil {
		return fmt.Errorf("invalid configuration overlay")
	}
	budget := 65536
	if err := overlayShape(raw, v.Elem().Type(), &budget); err != nil {
		return err
	}
	owned := reflect.New(v.Elem().Type())
	defaults, err := json.Marshal(target)
	if err != nil || json.Unmarshal(defaults, owned.Interface()) != nil || json.Unmarshal(raw, owned.Interface()) != nil {
		return fmt.Errorf("invalid configuration value")
	}
	v.Elem().Set(owned.Elem())
	return nil
}

func overlayShape(raw []byte, typ reflect.Type, budget *int) error {
	*budget = *budget - 1
	if *budget < 0 || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return fmt.Errorf("null configuration value or node budget")
	}
	for typ.Kind() == reflect.Pointer {
		typ = typ.Elem()
	}
	switch typ.Kind() {
	case reflect.Struct:
		var fields map[string]json.RawMessage
		if json.Unmarshal(raw, &fields) != nil || fields == nil {
			return fmt.Errorf("configuration object required")
		}
		allowed := map[string]reflect.Type{}
		for i := 0; i < typ.NumField(); i++ {
			f := typ.Field(i)
			if f.PkgPath != "" {
				continue
			}
			name := strings.Split(f.Tag.Get("json"), ",")[0]
			if name == "-" {
				continue
			}
			if name == "" {
				name = f.Name
			}
			allowed[name] = f.Type
		}
		for name, value := range fields {
			field, ok := allowed[name]
			if !ok {
				return fmt.Errorf("unknown or noncanonical configuration key")
			}
			if err := overlayShape(value, field, budget); err != nil {
				return err
			}
		}
	case reflect.Slice, reflect.Array:
		var values []json.RawMessage
		if json.Unmarshal(raw, &values) != nil || values == nil || len(values) > 4096 {
			return fmt.Errorf("configuration array invalid or over budget")
		}
		if typ.Kind() == reflect.Array && len(values) != typ.Len() {
			return fmt.Errorf("configuration array length differs")
		}
		for _, value := range values {
			if err := overlayShape(value, typ.Elem(), budget); err != nil {
				return err
			}
		}
	}
	return nil
}
