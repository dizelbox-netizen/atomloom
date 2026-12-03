package aistrat

import (
	"bytes"
	"context"
	"fmt"
	"math"
	"reflect"
	"strings"
	"time"
	"unicode/utf8"
)

// The first serialization/captured read owns the input bytes. The publication
// fence compares detached values without allocating/encoding that same full
// document again. Every checked row still consumes the shared row allowance;
// actual file reads and the first encoding retain their existing byte charges.
func offlineDatasetEqualContext(ctx context.Context, current, captured []LabeledBar) (bool, error) {
	if err := workCheck(ctx); err != nil {
		return false, err
	}
	// offlineDatasetBytesContext always emits rows:[], for both nil and empty.
	if len(current) != len(captured) {
		return false, nil
	}
	check := offlineJSONComparator{ctx: ctx, fields: map[reflect.Type][]offlineJSONField{}}
	for i := range current {
		if err := workSpend(ctx, "", 0, 1); err != nil {
			return false, err
		}
		equal, err := check.equal(reflect.ValueOf(current[i]), reflect.ValueOf(captured[i]))
		if err != nil || !equal {
			return equal, err
		}
	}
	return true, workCheck(ctx)
}

type offlineJSONField struct {
	index     int
	omitEmpty bool
}

type offlineJSONComparator struct {
	ctx    context.Context
	fields map[reflect.Type][]offlineJSONField
}

// Match the JSON semantics of the current LabeledBar schema, including time
// offsets, -0, omitted empty fields, nil slices and invalid UTF-8 replacement.
// Reflection visits new exported fields instead of silently forgetting them;
// unsupported types fail closed until their encoding is explicitly supported.
func (c *offlineJSONComparator) equal(a, b reflect.Value) (bool, error) {
	if a.Type() != b.Type() {
		return false, nil
	}
	if a.Type() == reflect.TypeOf(time.Time{}) {
		left, err := a.Interface().(time.Time).MarshalJSON()
		if err != nil {
			return false, err
		}
		right, err := b.Interface().(time.Time).MarshalJSON()
		return bytes.Equal(left, right), err
	}
	switch a.Kind() {
	case reflect.Bool:
		return a.Bool() == b.Bool(), nil
	case reflect.String:
		left, right := a.String(), b.String()
		if !utf8.ValidString(left) {
			left = string([]rune(left))
		}
		if !utf8.ValidString(right) {
			right = string([]rune(right))
		}
		return left == right, nil
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return a.Int() == b.Int(), nil
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return a.Uint() == b.Uint(), nil
	case reflect.Float32, reflect.Float64:
		left, right := a.Float(), b.Float()
		if math.IsNaN(left) || math.IsNaN(right) || math.IsInf(left, 0) || math.IsInf(right, 0) {
			return false, fmt.Errorf("nonfinite offline consistency value")
		}
		return math.Float64bits(left) == math.Float64bits(right), nil
	case reflect.Array, reflect.Slice:
		if a.Len() != b.Len() || a.Kind() == reflect.Slice && a.IsNil() != b.IsNil() {
			return false, nil
		}
		for i := 0; i < a.Len(); i++ {
			if i%1024 == 0 {
				if err := workCheck(c.ctx); err != nil {
					return false, err
				}
			}
			equal, err := c.equal(a.Index(i), b.Index(i))
			if err != nil || !equal {
				return equal, err
			}
		}
		return true, nil
	case reflect.Struct:
		fields, found := c.fields[a.Type()]
		if !found {
			for i := 0; i < a.NumField(); i++ {
				field := a.Type().Field(i)
				tag := strings.Split(field.Tag.Get("json"), ",")
				if field.PkgPath != "" || tag[0] == "-" {
					continue
				}
				entry := offlineJSONField{index: i}
				for _, option := range tag[1:] {
					entry.omitEmpty = entry.omitEmpty || option == "omitempty"
				}
				fields = append(fields, entry)
			}
			c.fields[a.Type()] = fields
		}
		for _, field := range fields {
			left, right := a.Field(field.index), b.Field(field.index)
			if field.omitEmpty {
				leftEmpty, rightEmpty := offlineJSONEmpty(left), offlineJSONEmpty(right)
				if leftEmpty != rightEmpty {
					return false, nil
				}
				if leftEmpty {
					continue
				}
			}
			equal, err := c.equal(left, right)
			if err != nil || !equal {
				return equal, err
			}
		}
		return true, nil
	default:
		return false, fmt.Errorf("unsupported offline consistency type %s", a.Type())
	}
}

func offlineJSONEmpty(v reflect.Value) bool {
	switch v.Kind() {
	case reflect.Array, reflect.Map, reflect.Slice, reflect.String:
		return v.Len() == 0
	case reflect.Bool, reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
		reflect.Float32, reflect.Float64, reflect.Interface, reflect.Pointer:
		return v.IsZero()
	}
	return false
}
