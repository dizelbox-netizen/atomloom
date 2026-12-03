package filljournal

import (
	"context"
	"encoding/json"
	"math"
	"reflect"
	"testing"
)

func sizingRecord(t *testing.T, r Record, price, distance float64) Record {
	t.Helper()
	raw, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	var values map[string]any
	if err := json.Unmarshal(raw, &values); err != nil {
		t.Fatal(err)
	}
	o := values["order"].(map[string]any)
	o["sizing_limit_price"], o["sizing_stop_dist"] = price, distance
	raw, err = json.Marshal(values)
	if err != nil {
		t.Fatal(err)
	}
	var out Record
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestFillSizingRejectsInvalidPairs(t *testing.T) {
	for _, pair := range [][2]float64{{0, .02}, {100, 0}, {-100, .02}, {100, -.02}} {
		if err := sizingRecord(t, record(10, 10, 0, 0), pair[0], pair[1]).Validate(); err == nil {
			t.Errorf("invalid sizing pair accepted: %v", pair)
		}
	}
}

func TestFillSizingRejectsNonfiniteValues(t *testing.T) {
	for _, name := range []string{"SizingLimitPrice", "SizingStopDist"} {
		for _, value := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
			r := sizingRecord(t, record(10, 10, 0, 0), 100, .02)
			field := reflect.ValueOf(r.Order).Elem().FieldByName(name)
			if !field.IsValid() {
				t.Fatal("missing sizing field", name)
			}
			field.SetFloat(value)
			if err := r.Validate(); err == nil {
				t.Fatalf("nonfinite sizing value accepted: %s=%v", name, value)
			}
		}
	}
}

func TestFillSizingCannotChangeWithinOrder(t *testing.T) {
	for _, pair := range [][2]float64{{101, .02}, {100, .03}, {0, 0}} {
		path, _ := writeJournal(t, sizingRecord(t, record(5, 5, 0, 0), 100, .02), sizingRecord(t, record(5, 10, 0, 0), pair[0], pair[1]))
		if _, err := Read(context.Background(), path); err == nil {
			t.Errorf("sizing binding changed within order: %v", pair)
		}
	}
}

func TestFillSizingLegacyPrefixDoesNotBecomeComplete(t *testing.T) {
	for _, legacy := range []bool{false, true} {
		first := sizingRecord(t, record(5, 5, 0, 0), 100, .02)
		if legacy {
			first = record(5, 5, 0, 0)
		}
		path, _ := writeJournal(t, first, sizingRecord(t, record(5, 10, 0, 0), 100, .02))
		j, err := Read(context.Background(), path)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(j.Orders["order"])
		var result struct {
			Complete bool `json:"sizingCoverageComplete"`
		}
		if err != nil || json.Unmarshal(raw, &result) != nil || result.Complete == legacy {
			t.Fatalf("invented or lost sizing coverage: legacy=%v result=%s err=%v", legacy, raw, err)
		}
	}
}
