package std

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestSSEEncodePublic(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	const name = "sse.encode@1.0.0"
	spec, ok := c.Atoms.Lookup(name)
	if !ok || spec.Effect != al.Pure || len(spec.Capabilities) != 0 ||
		spec.Output != al.String || !reflect.DeepEqual(spec.Inputs, al.Ports{"rows": al.Records}) {
		t.Fatal("unexpected encode atom contract")
	}
	r0 := sseEvent("message", "", "")
	r1 := sseEvent(" тест:тип\x00", " \tx\nid: harmless\nretry:1\n\n", " alpha")
	r2 := sseEvent("message", "\x00\n", " alpha")
	r3 := sseEvent("message", "после сброса", "")
	rows := []any{r0, r1, r2, r2, r3}
	want := "data:\n\nid:  alpha\nevent:  тест:тип\x00\ndata:  \tx\ndata:id: harmless\ndata:retry:1\ndata:\ndata:\n\n" +
		"data:\x00\ndata:\n\ndata:\x00\ndata:\n\nid:\ndata:после сброса\n\n"
	got, err := c.Invoke(context.Background(), name, al.Inputs{"rows": rows}, al.Limits{})
	if err != nil || got != want {
		t.Fatalf("wrong canonical bytes: %q, %v; want %q", got, err, want)
	}
	actual, err := c.Invoke(context.Background(), "sse.decode@1.0.0", al.Inputs{"text": got}, al.Limits{})
	if err != nil || !reflect.DeepEqual(actual, rows) {
		t.Fatalf("decoded %#v, %v; want %#v", actual, err, rows)
	}
	got2, err := c.Invoke(context.Background(), name, al.Inputs{"rows": actual}, al.Limits{})
	if err != nil || got2 != got {
		t.Fatal("non-deterministic codec round-trip")
	}
}

func TestSSEEncodeClosedShape(t *testing.T) {
	first := sseEvent("message", "prior safe row", "")
	for _, invalid := range []any{
		al.Inputs{"event": "message", "data": ""},
		al.Inputs{"event": "message", "data": "", "last_event_id": "", "extra": ""},
		al.Inputs{"event": "message", "data": int64(0), "last_event_id": ""},
		al.Inputs{"event": nil, "data": "", "last_event_id": ""},
		al.Inputs{"event": "message", "data": "", "last_event_id": nil},
		sseEvent("", "", ""),
		sseEvent("not\none", "", ""),
		sseEvent("not\rone", "", ""),
		sseEvent("message", "", "not\none"),
		sseEvent("message", "", "not\rone"),
		sseEvent("message", "", "not\x00one"),
		sseEvent("message", "bad\rdata", ""),
		sseEvent("message", "\xff", ""),
		"not a row",
	} {
		got, err := encodeSSE([]any{first, invalid})
		if !al.Is(err, al.Invalid) || got != "" {
			t.Errorf("expected total refusal for %#v, got %q/%v", invalid, got, err)
		}
	}
	got, err := encodeSSE([]any{})
	if got != "" || err != nil {
		t.Fatalf("nonempty transcript for zero events: %q, %v", got, err)
	}
}

func TestSSEEncodeBoundaries(t *testing.T) {
	check := func(rows []any) string {
		t.Helper()
		text, err := encodeSSE(rows)
		if err != nil {
			t.Fatal(err)
		}
		got, err := decodeSSE(text)
		if err != nil || !reflect.DeepEqual(got, rows) {
			t.Fatalf("encoder emitted an unreplayable transcript of %d bytes, %v", len(text), err)
		}
		return text
	}
	refuse := func(rows []any) {
		t.Helper()
		if text, err := encodeSSE(rows); text != "" || !al.Is(err, al.Limit) {
			t.Fatalf("expected a bounded rejection and no bytes, got %d bytes and %v", len(text), err)
		}
	}
	one := func(data string) []any { return []any{sseEvent("message", data, "")} }
	exactLine := strings.Repeat("x", sseMaxLineBytes-len("data:"))
	check(one(exactLine))
	refuse(one(exactLine + "x"))
	check(one(" " + exactLine[2:]))
	refuse(one(" " + exactLine[1:]))
	exactData := strings.Repeat("x", 32768) + "\n" + strings.Repeat("y", 32767)
	check(one(exactData))
	refuse(one(exactData + "y"))

	per := strings.Repeat("x", sseMaxLineBytes-len("data:")-2)
	exactText := []any{sseEvent("message", per, ""), sseEvent("message", per, ""),
		sseEvent("message", per, ""), sseEvent("message", per, "")}
	if got := check(exactText); len(got) != sseMaxInputBytes {
		t.Fatalf("expected %d transcript bytes, got %d", sseMaxInputBytes, len(got))
	}
	// One extra byte still allows the final data line; the blank LF refuses.
	exactText[3] = sseEvent("message", per+"x", "")
	refuse(exactText)
	// Two extra bytes are rejected at the data line, not at its blank LF.
	exactText[3] = sseEvent("message", per+"xx", "")
	refuse(exactText)

	repeat := make([]any, sseMaxEvents)
	for i := range repeat {
		repeat[i] = sseEvent("message", "", "")
	}
	check(repeat)
	refuse(append(repeat, sseEvent("message", "", "")))

	id := strings.Repeat("<", 10000) + strings.Repeat("x", 1000)
	withID := sseEvent("message", "", id)
	raw, err := json.Marshal(withID)
	if err != nil {
		t.Fatal(err)
	}
	const count = 8
	room := sseMaxOutputBytes - (2 + count*len(raw) + (count - 1))
	if room < 1 || room > sseMaxLineBytes-len("data:") {
		t.Fatalf("wrong boundary fixture, room=%d", room)
	}
	bounded := []any{sseEvent("message", strings.Repeat("x", room), id)}
	for i := 1; i < count; i++ {
		bounded = append(bounded, withID)
	}
	out := check(bounded)
	if len(out) >= sseMaxInputBytes {
		t.Fatal("payload would test input bytes, not repeated decoded output")
	}
	bounded[0] = sseEvent("message", strings.Repeat("x", room+1), id)
	refuse(bounded)
}
