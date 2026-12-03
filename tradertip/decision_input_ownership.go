package main

import (
	"fmt"
	"reflect"
	"sort"
	"time"
)

// A value snapshot cannot preserve aliasing/cycles. Reject shared mutable
// storage rather than silently replaying a different state graph. This is an
// offline capture precondition; it does not constrain production decide().
func decisionIndependentInputs(a decisionArguments) error {
	type address struct {
		kind reflect.Kind
		ptr  uintptr
	}
	type region struct{ start, end uintptr }
	seen := map[address]bool{}
	var slices []region
	nodes := 0
	var walk func(reflect.Value, int) error
	walk = func(v reflect.Value, depth int) error {
		nodes++
		if nodes > 1000000 || depth > 64 {
			return fmt.Errorf("decision input graph exceeds budget")
		}
		if !v.IsValid() || v.Type() == reflect.TypeOf(time.Time{}) {
			return nil
		}
		switch v.Kind() {
		case reflect.Map, reflect.Pointer:
			if v.IsNil() {
				return nil
			}
			key := address{v.Kind(), uintptr(v.UnsafePointer())}
			if seen[key] {
				return fmt.Errorf("shared/cyclic mutable input %s is unsupported", v.Type())
			}
			seen[key] = true
			if v.Kind() == reflect.Pointer {
				return walk(v.Elem(), depth+1)
			}
			it := v.MapRange()
			for it.Next() {
				if err := walk(it.Value(), depth+1); err != nil {
					return err
				}
			}
		case reflect.Slice:
			if v.Len() == 0 {
				return nil
			}
			if size := v.Type().Elem().Size(); size > 0 {
				r := region{v.Pointer(), v.Pointer() + uintptr(v.Len())*size}
				slices = append(slices, r)
			}
			for i := 0; i < v.Len(); i++ {
				if err := walk(v.Index(i), depth+1); err != nil {
					return err
				}
			}
		case reflect.Interface:
			if !v.IsNil() {
				return walk(v.Elem(), depth+1)
			}
		case reflect.Struct:
			for i := 0; i < v.NumField(); i++ {
				f := v.Type().Field(i)
				if f.PkgPath != "" || (v.Type() == reflect.TypeOf(EngineConfig{}) && decisionExternalFields[f.Name]) {
					continue
				}
				if err := walk(v.Field(i), depth+1); err != nil {
					return err
				}
			}
		}
		return nil
	}
	if err := walk(reflect.ValueOf(a), 0); err != nil {
		return err
	}
	sort.Slice(slices, func(i, j int) bool { return slices[i].start < slices[j].start })
	for i := 1; i < len(slices); i++ {
		if slices[i].start < slices[i-1].end {
			return fmt.Errorf("overlapping input slices are unsupported")
		}
	}
	return nil
}
