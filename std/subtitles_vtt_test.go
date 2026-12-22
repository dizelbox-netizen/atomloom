package std

import (
	"context"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestVTTDecode(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	invoke := func(text string) (any, error) {
		return c.Invoke(context.Background(), "vtt.decode@1.0.0", al.Inputs{"text": text}, al.Limits{})
	}
	const head = "WEBVTT\n\n"
	const tail = "00:01.125 --> 00:02.000\nКиров 🚦\n<v label>&amp;</v>"
	const next = "00:00:02.000 --> 00:00:03.010\nsecond"
	want := []any{
		al.Inputs{"start_ms": int64(1125), "end_ms": int64(2000), "text": "Киров 🚦\n<v label>&amp;</v>"},
		al.Inputs{"start_ms": int64(2000), "end_ms": int64(3010), "text": "second"},
	}
	if v, e := invoke("\ufeff" + strings.ReplaceAll(head+tail+"\n\n"+next+"\n\n", "\n", "\r\n")); e != nil || !reflect.DeepEqual(v, want) {
		t.Fatal(v, e)
	}
	if v, e := invoke(head); e != nil || !reflect.DeepEqual(v, []any{}) {
		t.Fatal(v, e)
	}
	if v, e := invoke(head + "99:59:59.998 --> 99:59:59.999\nlast"); e != nil || v.([]any)[0].(al.Inputs)["end_ms"] != int64(359999999) {
		t.Fatal(v, e)
	}
	for _, bad := range []string{
		"WEBVTT", "WEBVTT header\n\n" + tail, "WEBVTT\n" + tail,
		head + "first-id\n" + tail, head + "NOTE note\n\n" + tail, head + "STYLE\nbody\n\n" + tail, head + "REGION\nbody\n\n" + tail,
		head + "00:01.125 --> 00:02.000 align:start\nx", head + "00:61.000 --> 01:01.001\nx",
		head + "00:01,000 --> 00:02.000\nx", head + "00:01.000-->00:02.000\nx",
		head + "00:01.000 --> 00:01.000\nx", head + tail + "\n\n00:01.999 --> 00:02.022\nx",
		head + "00:01.000 --> 00:02.000\n\nx", head + "00:01.000 --> 00:02.000\nx\rbreak",
		head + "00:01.000 --> 00:02.000\ncue --> misleading", head + tail + "\n\n" + next + "\n\n\n",
	} {
		if v, e := invoke(bad); v != nil || !al.Is(e, al.Invalid) {
			t.Fatal(bad, v, e)
		}
	}
	if v, e := invoke(head + "00:01.000 --> 00:02.000\n" + strings.Repeat("x", srtMaxCueBytes+1)); v != nil || !al.Is(e, al.Limit) {
		t.Fatal(v, e)
	}
	if v, e := invoke(strings.Repeat("x", srtMaxBytes+1)); v != nil || !al.Is(e, al.Limit) {
		t.Fatal(v, e)
	}
}
