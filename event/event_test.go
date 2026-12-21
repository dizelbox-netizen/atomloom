package event_test

import (
	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/event"
	"testing"
)

func TestEnvelope(t *testing.T) {
	e := event.Envelope{SpecVersion: "1.0", ID: "n-1", Source: "urn:example:events", Type: "example.notice.v1", Time: "2026-01-01T10:00:00Z", Data: al.Inputs{"n": 1}}
	obj, err := e.Object()
	if err != nil {
		t.Fatal(err)
	}
	e.Data["n"] = 2
	got, err := event.Parse(obj)
	if err != nil || got.Data["n"] != int64(1) {
		t.Fatal(got, err)
	}
	for k, v := range (al.Inputs{"id": "", "source": "relative", "type": false, "specversion": "0.3", "time": "yesterday", "data": []any{}}) {
		prev := obj[k]
		obj[k] = v
		if _, err := event.Parse(obj); !al.Is(err, al.Invalid) {
			t.Fatal(k, err)
		}
		obj[k] = prev
	}
	e.Data["n"] = 1.1
	if _, err := e.Object(); err == nil {
		t.Fatal("fractional number accepted")
	}
}
