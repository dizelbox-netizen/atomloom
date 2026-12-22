package main

import (
	"testing"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestParseEventStatusAtStrict(t *testing.T) {
	got, err := parseEventStatusAt("2026-01-01T02:30:00.123456789+02:30")
	if err != nil || got.Format(time.RFC3339Nano) != "2026-01-01T00:00:00.123456789Z" {
		t.Fatalf("timestamp was not normalized: %v %v", got, err)
	}
	for _, raw := range []string{
		"", "2026-01-01T2:30:00Z", "2026-01-01T02:30:00,1Z", "2026-01-01T02:30:00.1234567890Z",
		"2026-01-01T02:30:00+00:60", "2026-01-01T02:30:00+24:00", "2026-01-01T02:30:00",
		"2026-01-01T02:30:00Z\n", "2026-02-29T02:30:00Z", "9999-12-31T23:45:00-01:00",
	} {
		if _, err := parseEventStatusAt(raw); !al.Is(err, al.Invalid) {
			t.Errorf("accepted invalid timestamp %q: %v", raw, err)
		}
	}
}
