package std

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestSRTTimingOnlyAudit(t *testing.T) {
	cue := func(id int, start, end int64, body string) string {
		return fmt.Sprintf("%d\n%s --> %s\n%s", id, srtStamp(start), srtStamp(end), body)
	}
	text := strings.Join([]string{cue(1, 200, 1000, "private fixture"), cue(2, 100, 300, "different"), cue(3, 100, 900, "same start"), cue(4, 1000, 1200, "touch")}, "\n\n")
	want := []any{al.Inputs{"id": "1", "start": int64(200), "end": int64(1000)}, al.Inputs{"id": "2", "start": int64(100), "end": int64(300)}, al.Inputs{"id": "3", "start": int64(100), "end": int64(900)}, al.Inputs{"id": "4", "start": int64(1000), "end": int64(1200)}}
	got, e := decodeSRTTimingForAudit(al.Inputs{"text": "\ufeff" + strings.ReplaceAll(text, "\n", "\r\n")})
	if e != nil || !reflect.DeepEqual(got, want) {
		t.Fatal(got, e)
	}
	if got, e = decodeSRTText(al.Inputs{"text": text}); got != nil || al.CodeOf(e) != al.Invalid {
		t.Fatal("old strict decoder weakened", got, e)
	}
	if got, e = decodeSRTTimingForAudit(al.Inputs{"text": ""}); e != nil || !reflect.DeepEqual(got, []any{}) {
		t.Fatal(got, e)
	}
	for _, v := range []struct {
		text string
		code al.Code
	}{
		{cue(1, 200, 100, "x"), al.Invalid}, {cue(1, 100, 100, "x"), al.Invalid},
		{cue(2, 0, 100, "x"), al.Invalid}, {cue(1, 0, 100, "   "), al.Invalid},
		{cue(1, 0, 100, "body\x00"), al.Invalid}, {cue(1, 0, 100, "bad\xff"), al.Invalid},
		{cue(1, 0, 100, strings.Repeat("é", 4097)), al.Limit},
		{strings.Repeat("a", srtMaxBytes+1), al.Limit},
	} {
		if got, e = decodeSRTTimingForAudit(al.Inputs{"text": v.text}); got != nil || al.CodeOf(e) != v.code {
			t.Fatal(got, e, v.code)
		}
	}
	rows := make([]string, srtMaxCues+1)
	for i := range rows {
		rows[i] = cue(i+1, 0, 100, "x")
	}
	if got, e = decodeSRTTimingForAudit(al.Inputs{"text": strings.Join(rows[:srtMaxCues], "\n\n")}); e != nil || len(got.([]any)) != srtMaxCues {
		t.Fatal(e)
	}
	if got, e = decodeSRTTimingForAudit(al.Inputs{"text": strings.Join(rows, "\n\n")}); got != nil || al.CodeOf(e) != al.Limit {
		t.Fatal(got, e)
	}
}
