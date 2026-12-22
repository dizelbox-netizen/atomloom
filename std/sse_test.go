package std

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func sseEvent(event, data, id string) al.Inputs {
	return al.Inputs{"event": event, "data": data, "last_event_id": id}
}

func TestSSEPublicAtom(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	spec, ok := c.Atoms.Lookup("sse.decode@1.0.0")
	if !ok || spec.Effect != al.Pure || len(spec.Capabilities) != 0 ||
		spec.Output != al.Records || !reflect.DeepEqual(spec.Inputs, al.Ports{"text": al.String}) {
		t.Fatal("unexpected atom contract")
	}
	text := "\ufeff: keepalive\r\nid: Alpha\r\r" +
		"event: lost\r\n\r\n" +
		"data:\n\n" +
		"event: first\n" + "event: обновление\r\n" + "id: refused\x00X\n" +
		"data:  two\rdata:\tkept:colon\r\ndata\n\n" +
		"id\n" + "event: override\n" + "event:\n" + "data: \ufeffkept\x00end\n\n" +
		"Data: ignored\nunknown: ignored\nretry: 25\n\n" +
		"data: visible\n \ndata: still same\n\n" +
		"data: fully read but never dispatched\n"
	want := []any{
		sseEvent("message", "", "Alpha"),
		sseEvent("обновление", " two\n\tkept:colon\n", "Alpha"),
		sseEvent("message", "\ufeffkept\x00end", ""),
		sseEvent("message", "visible\nstill same", ""),
	}
	got, err := c.Invoke(context.Background(), "sse.decode@1.0.0", al.Inputs{"text": text}, al.Limits{})
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("wrong records: %#v, %v", got, err)
	}
}

func TestSSEDispatchBoundary(t *testing.T) {
	for _, tc := range []struct {
		text string
		want []any
	}{
		{"", []any{}},
		{"\ufeff", []any{}},
		{"\ufeff\ufeffdata: ignored\n\n", []any{}},
		{"data", []any{}},
		{"data\r", []any{}},
		{"data\r\n", []any{}},
		{"data\r\r\n", []any{sseEvent("message", "", "")}},
		{"data\r\n\n", []any{sseEvent("message", "", "")}},
		{"data\r\n\r", []any{sseEvent("message", "", "")}},
		{"data\n\r\n", []any{sseEvent("message", "", "")}},
		{"event: n\nid: z\n:\n\n", []any{}},
		{"id: n\n\nid: \x00\n\nid:\n\ndata\n\n", []any{sseEvent("message", "", "")}},
		{"id: x\n\nid: y\n\n\ndata\n\nid: partial", []any{sseEvent("message", "", "y")}},
		{"data\nDATA\nData\n data\n\n", []any{sseEvent("message", "", "")}},
		{"data\ndata\n\n", []any{sseEvent("message", "\n", "")}},
	} {
		got, err := decodeSSE(tc.text)
		if err != nil || !reflect.DeepEqual(got, tc.want) {
			t.Errorf("decode %q = %#v, %v; want %#v", tc.text, got, err, tc.want)
		}
	}
}

func TestSSEProfileLimits(t *testing.T) {
	small := func(text string, count int) {
		t.Helper()
		out, err := decodeSSE(text)
		if err != nil || len(out) != count {
			t.Fatalf("input of %d bytes produced %d records, %v; want %d", len(text), len(out), err, count)
		}
	}
	refuse := func(text string, code al.Code) {
		t.Helper()
		out, err := decodeSSE(text)
		if !al.Is(err, code) || out != nil {
			t.Fatalf("input of %d bytes must refuse: got %d rows, %v; want %s", len(text), len(out), err, code)
		}
	}
	exactInput := strings.Repeat(":"+strings.Repeat("x", (sseMaxInputBytes/4)-2)+"\n", 4)
	if len(exactInput) != sseMaxInputBytes {
		t.Fatal("wrong test fixture size")
	}
	small(exactInput, 0)
	refuse(exactInput+"\n", al.Limit)
	small(":"+strings.Repeat("x", sseMaxLineBytes-1)+"\r\n", 0)
	refuse(":"+strings.Repeat("x", sseMaxLineBytes)+"\n", al.Limit)
	refuse(":"+strings.Repeat("x", sseMaxLineBytes), al.Limit)
	frame := "data:" + strings.Repeat("x", 32768) + "\ndata:" + strings.Repeat("y", 32767)
	small(frame+"\n\n", 1)
	refuse(frame+"y\n\n", al.Limit)
	small(strings.Repeat("data\n\n", sseMaxEvents), sseMaxEvents)
	refuse(strings.Repeat("data\n\n", sseMaxEvents+1), al.Limit)
	refuse("data: invalid byte \xff\n\n", al.Invalid)

	// A single prior ID materializes repeatedly without repeating it in
	// the input. Test at the actual encoded record budget, with escaping.
	id := strings.Repeat("<", 10000) + strings.Repeat("x", 1000)
	raw, err := json.Marshal(sseEvent("message", "", id))
	if err != nil {
		t.Fatal(err)
	}
	const events = 8
	room := sseMaxOutputBytes - (2 + events*len(raw) + (events - 1))
	if room < 1 || room > sseMaxLineBytes-len("data:") {
		t.Fatalf("wrong boundary fixture, room=%d", room)
	}
	prefix := "id:" + id + "\n\n"
	tail := "\n\n" + strings.Repeat("data\n\n", events-1)
	exactOutput := prefix + "data:" + strings.Repeat("x", room) + tail
	got, err := decodeSSE(exactOutput)
	b, mErr := json.Marshal(got)
	if err != nil || mErr != nil || len(b) != sseMaxOutputBytes || len(got) != events {
		t.Fatalf("wrong exact output boundary: %d bytes, %d rows, %v, %v", len(b), len(got), err, mErr)
	}
	refuse(prefix+"data:"+strings.Repeat("x", room+1)+tail, al.Limit)
}
