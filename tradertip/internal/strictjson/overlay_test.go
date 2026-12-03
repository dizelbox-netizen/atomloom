package strictjson

import (
	"reflect"
	"testing"
)

func TestOverlayDoesNotLeakPartialUpdatesOrAliases(t *testing.T) {
	type child struct {
		Count  int       `json:"count"`
		Values []float64 `json:"values"`
	}
	type config struct {
		Name  string `json:"name"`
		Child child  `json:"child"`
	}
	original := config{Name: "original", Child: child{Count: 7, Values: []float64{.2, .3}}}
	for _, raw := range []string{`{"name":"partial","child":{"count":"bad"}}`, `{"name":"a","NAME":"b"}`, `{"child":{"count":null}}`, `{"child":{"unknown":2}}`, `null`, `{"child":{"values":[null]}}`} {
		value := original
		if err := Overlay([]byte(raw), &value); err == nil || !reflect.DeepEqual(value, original) {
			t.Fatal("failed overlay modified original", raw, value, err)
		}
	}
	value := original
	if err := Overlay([]byte(`{"child":{"count":9}}`), &value); err != nil || value.Child.Count != 9 || value.Name != "original" {
		t.Fatal(value, err)
	}
	value.Child.Values[0] = 99
	if original.Child.Values[0] != .2 {
		t.Fatal("successful overlay still aliases defaults")
	}
}
