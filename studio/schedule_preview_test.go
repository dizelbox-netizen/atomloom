package studio

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSchedulePreviewExactNoAuthority(t *testing.T) {
	wb := &local{slots: make(chan struct{}, 1)}
	input := `{"next_due":"9007199254740993","as_of":"9007199254741003","period":"2","max_slots":"2","policy":"catch_up"}`
	for _, tc := range []struct {
		body, origin, want string
		status             int
	}{
		{input, "http://127.0.0.1", `{"due":["9007199254740993","9007199254740995"],"next_due":"9007199254740997","remaining":"4","skipped":"0"}`, 200},
		{strings.Replace(input, "catch_up", "skip", 1), "", `{"due":["9007199254741003"],"next_due":"9007199254741005","remaining":"0","skipped":"5"}`, 200},
		{strings.Replace(input, `"2","max`, `"02","max`, 1), "", `invalid_input`, 400},
		{strings.Replace(input, `"9007199254740993"`, `9007199254740993`, 1), "", `invalid_input`, 400},
		{strings.Replace(input, `"9007199254741003"`, `"9223372036854775808"`, 1), "", `invalid_input`, 400},
		{`{"next_due":"9223372036854775807","as_of":"9223372036854775807","period":"1","max_slots":"1","policy":"skip"}`, "", `limit`, 422},
		{strings.TrimSuffix(input, "}") + `,"store":"untrusted"}`, "", `invalid_input`, 400},
		{input, "http://different.invalid", `policy_denied`, 403},
	} {
		r := httptest.NewRequest("POST", "http://127.0.0.1/api/schedule-preview", strings.NewReader(tc.body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", tc.origin)
		w := httptest.NewRecorder()
		wb.ServeHTTP(w, r)
		if w.Code != tc.status || !strings.Contains(w.Body.String(), tc.want) {
			t.Fatalf("%d expected %d: %s", w.Code, tc.status, w.Body)
		}
	}
}
