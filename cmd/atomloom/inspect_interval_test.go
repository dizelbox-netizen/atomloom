package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestInspectIntervalCLI(t *testing.T) {
	for _, tc := range []struct{ argv, out, code string }{
		{"100 140 10 --policy catch_up --limit 2", `{"due":[100,110],"skipped":0,"next_due":120,"remaining":3}`, ""},
		{"100 140 10 --limit 2 --policy skip", `{"due":[140],"skipped":4,"next_due":150,"remaining":0}`, ""},
		{"9223372036854775807 9223372036854775807 1 --policy skip --limit 1", "", "limit"},
		{"-9223372036854775808 9223372036854775807 1 --policy catch_up --limit 1", "", "limit"},
		{"01 2 1 --policy catch_up --limit 1", "", "invalid_input"},
		{"1 2 1 --policy skip --policy catch_up", "", "invalid_input"},
	} {
		var out, err bytes.Buffer
		rc := execute(t.Context(), append([]string{"inspect-interval"}, strings.Fields(tc.argv)...), &out, &err)
		if tc.code == "" {
			if rc != 0 || err.Len() != 0 || out.String() != tc.out+"\n" {
				t.Fatalf("%s: %d %s %s", tc.argv, rc, &out, &err)
			}
		} else if rc != 1 || out.Len() != 0 || !strings.Contains(err.String(), `"code":"`+tc.code+`"`) {
			t.Fatalf("%s: %d %s %s", tc.argv, rc, &out, &err)
		}
	}
}
