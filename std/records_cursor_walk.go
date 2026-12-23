package std

import (
	"context"
	"unicode"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	cursorWalkRows       = 256
	cursorWalkTokenBytes = 512
)

func registerCursorWalkAudit(r *al.Registry) error {
	return r.Register(al.Func{Descriptor: al.Spec{Name: "records.audit_cursor_walk", Version: "1.0.0",
		Inputs: al.Ports{"pages": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: auditCursorWalk})
}

func walkCursor(v any) (string, error) {
	// Empty is reserved internally for the explicit null sentinel and may
	// never be supplied as a string.
	if v == nil {
		return "", nil
	}
	s, ok := v.(string)
	if !ok || s == "" {
		return "", al.Reject(al.Invalid)
	}
	if len(s) > cursorWalkTokenBytes {
		return "", al.Reject(al.Limit)
	}
	if !utf8.ValidString(s) {
		return "", al.Reject(al.Invalid)
	}
	for _, r := range s {
		// The general JSON decoder can replace lone surrogate escapes.
		if r == utf8.RuneError || unicode.IsControl(r) {
			return "", al.Reject(al.Invalid)
		}
	}
	return s, nil
}

func auditCursorWalk(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	pages, ok := in["pages"].([]any)
	if !ok || len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	if len(pages) > cursorWalkRows {
		return nil, al.Reject(al.Limit)
	}
	byCursor := make(map[string]int, len(pages))
	next := make([]string, len(pages))
	for i, item := range pages {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row, valid := item.(al.Inputs)
		current, c := row["cursor"]
		successor, s := row["next_cursor"]
		if !valid || len(row) != 2 || !c || !s {
			return nil, al.Reject(al.Invalid)
		}
		key, err := walkCursor(current)
		if err != nil {
			return nil, err
		}
		next[i], err = walkCursor(successor)
		if err != nil {
			return nil, err
		}
		if _, duplicate := byCursor[key]; duplicate {
			return nil, al.Reject(al.Conflict)
		}
		byCursor[key] = i
	}

	state := "missing_initial"
	ordered, unvisited := make([]any, 0, len(pages)), make([]any, 0, len(pages))
	seen := make([]bool, len(pages))
	var revisit any
	key := ""
	for {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		i, present := byCursor[key]
		if !present {
			if len(ordered) > 0 {
				state = "missing_successor"
			}
			break
		}
		if seen[i] {
			state, revisit = "cycle", int64(i)
			break
		}
		seen[i] = true
		ordered = append(ordered, int64(i))
		key = next[i]
		if key == "" {
			state = "terminal"
			break
		}
	}
	for i, visited := range seen {
		if !visited {
			unvisited = append(unvisited, int64(i))
		}
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return al.Inputs{"state": state, "page_count": int64(len(pages)), "walk_ordinals": ordered,
		"unvisited_ordinals": unvisited, "unvisited_count": int64(len(unvisited)), "revisit_ordinal": revisit}, nil
}
