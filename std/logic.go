package std

import (
	"reflect"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
)

func logic(r *al.Registry) error {
	for _, k := range []al.Kind{al.String, al.Int, al.Bool, al.Object, al.Array, al.Records, al.Money} {
		if e := add(r, "object.get_"+string(k), al.Ports{"object": al.Object, "field": al.String}, k, func(i al.Inputs) (any, error) {
			v, ok := i["object"].(al.Inputs)[i["field"].(string)]
			if !ok || !al.Matches(k, v) {
				return bad()
			}
			return v, nil
		}); e != nil {
			return e
		}
		if e := add(r, "logic.equal_"+string(k), al.Ports{"a": k, "b": k}, al.Bool, func(i al.Inputs) (any, error) { return reflect.DeepEqual(i["a"], i["b"]), nil }); e != nil {
			return e
		}
	}
	for _, v := range []struct {
		name string
		in   al.Ports
		fn   handler
	}{
		{"has", al.Ports{"object": al.Object, "field": al.String}, func(i al.Inputs) (any, error) { _, ok := i["object"].(al.Inputs)[i["field"].(string)]; return ok, nil }},
		{"not", al.Ports{"a": al.Bool}, func(i al.Inputs) (any, error) { return !i["a"].(bool), nil }},
		{"and", al.Ports{"a": al.Bool, "b": al.Bool}, func(i al.Inputs) (any, error) { return i["a"].(bool) && i["b"].(bool), nil }},
		{"or", al.Ports{"a": al.Bool, "b": al.Bool}, func(i al.Inputs) (any, error) { return i["a"].(bool) || i["b"].(bool), nil }},
		{"greater", al.Ports{"a": al.Int, "b": al.Int}, func(i al.Inputs) (any, error) { return i["a"].(int64) > i["b"].(int64), nil }},
		{"less", al.Ports{"a": al.Int, "b": al.Int}, func(i al.Inputs) (any, error) { return i["a"].(int64) < i["b"].(int64), nil }},
		{"in", al.Ports{"text": al.String, "set": al.Array}, func(i al.Inputs) (any, error) { return slices.Contains(i["set"].([]any), i["text"]), nil }},
	} {
		if e := add(r, "logic."+v.name, v.in, al.Bool, v.fn); e != nil {
			return e
		}
	}
	return nil
}
