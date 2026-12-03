// Package strictjson rejects ambiguous object keys before typed decoding.
package strictjson

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"unicode"
)

// Check matches encoding/json's case-insensitive field matching, including
// Unicode simple-fold aliases. Schema validation remains the caller's job.
func Check(raw []byte) error {
	if !json.Valid(raw) {
		return fmt.Errorf("invalid JSON document")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	return keys(d, 0)
}

func folded(s string) string {
	var out strings.Builder
	for _, r := range s {
		least := r
		for next := unicode.SimpleFold(r); next != r; next = unicode.SimpleFold(next) {
			if next < least {
				least = next
			}
		}
		out.WriteRune(least)
	}
	return out.String()
}

func keys(d *json.Decoder, depth int) error {
	if depth > 32 {
		return fmt.Errorf("JSON nesting limit exceeded")
	}
	t, err := d.Token()
	if err != nil {
		return err
	}
	delim, ok := t.(json.Delim)
	if !ok {
		return nil
	}
	switch delim {
	case '{':
		seen := map[string]bool{}
		for d.More() {
			key, err := d.Token()
			if err != nil {
				return err
			}
			s, ok := key.(string)
			if !ok {
				return fmt.Errorf("invalid JSON key")
			}
			s = folded(s)
			if seen[s] {
				return fmt.Errorf("duplicate JSON key")
			}
			seen[s] = true
			if err := keys(d, depth+1); err != nil {
				return err
			}
		}
	case '[':
		for d.More() {
			if err := keys(d, depth+1); err != nil {
				return err
			}
		}
	default:
		return fmt.Errorf("unexpected JSON delimiter")
	}
	_, err = d.Token()
	return err
}
