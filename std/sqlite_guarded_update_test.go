package std

import (
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestSQLiteGuardedUpdate(t *testing.T) {
	compiler := al.Compiler{Atoms: Registry().Snapshot()}
	run := func(key, expected, replacement al.Inputs) (any, error) {
		return compiler.Invoke(t.Context(), "sql.sqlite_guarded_update_plan@1.0.0",
			al.Inputs{"table": "order", "key": key, "expected": expected, "replace": replacement}, al.Limits{})
	}
	key := al.Inputs{"id": int64(-9223372036854775808)}
	guards := al.Inputs{"ready": false, "description": nil}
	patch := al.Inputs{"ready": true, "description": "O'Neil; Киров"}
	want := al.Inputs{
		"statement":  `UPDATE "order" SET "description" = ?, "ready" = ? WHERE "id" = ? AND "description" IS NULL AND "ready" = ?`,
		"parameters": []any{"O'Neil; Киров", true, int64(-9223372036854775808), false},
	}
	if got, err := run(key, guards, patch); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v / %v", got, err)
	}
	for _, tc := range []struct {
		key, expect, patch al.Inputs
		code               al.Code
	}{
		{nil, guards, patch, al.Invalid},
		{al.Inputs{"id": nil}, guards, patch, al.Invalid},
		{al.Inputs{"id": []any{true}}, guards, patch, al.Invalid},
		{al.Inputs{"invalid;": true}, guards, patch, al.Invalid},
		{key, nil, patch, al.Invalid},
		{key, guards, nil, al.Invalid},
		{key, al.Inputs{"ID": int64(3)}, patch, al.Invalid},
		{key, guards, al.Inputs{"ID": int64(4)}, al.Invalid},
		{key, guards, al.Inputs{"ok": true, "OK": false}, al.Conflict},
	} {
		if got, err := run(tc.key, tc.expect, tc.patch); !al.Is(err, tc.code) || got != nil {
			t.Fatalf("%+v got %v / %v", tc, got, err)
		}
	}
}
