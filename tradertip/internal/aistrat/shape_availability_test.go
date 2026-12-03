package aistrat

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func shapeAvailabilityFixture(t *testing.T) (*AIStrategy, time.Time, time.Time) {
	t.Helper()
	s, date := mkASForecast(t, risingDay(100))
	y, m, d := date.In(mskZone).Date()
	day := time.Date(y, m, d, 0, 0, 0, 0, mskZone)
	days := shapeAvailabilityDays(day)
	sp := buildShapeProfile("SBER", days, 5, 1, 1, 0, 2)
	if sp.nDays != 7 || len(sp.days) != 7 || !sp.days[6].date.Before(day) {
		t.Fatal("future selection control was not excluded")
	}
	s.cfg.Shape.MinDays = 1
	s.applyShapeHistory(map[string]*shapeProfile{"SBER": sp}, ShapeHistoryQuality{}, "")
	return s, day, day.Add(12 * time.Hour)
}

func shapeAvailabilityDays(day time.Time) []dayL {
	days := make([]dayL, 8)
	for i := 0; i < 7; i++ {
		date := day.AddDate(0, 0, i-7)
		days[i] = dayL{date: date, dow: date.Weekday(), closes: []float64{100, 100.1, 100.2}, mins: []int{600, 605, 610}}
	}
	days[7] = dayL{date: day, dow: day.Weekday(), closes: []float64{100, 300, 50}, mins: []int{900, 905, 910}}
	return days
}

func TestShapeAvailabilityExcludedFutureInputRejectsOrdinaryForecast(t *testing.T) {
	s, day, at := shapeAvailabilityFixture(t)
	if got := s.ForecastAt(day, "SBER", at); len(got) != 0 {
		t.Fatal("outlier filtering erased the known future input from ordinary forecast guard", len(got))
	}
}

func TestShapeAvailabilityExcludedFutureInputRejectsDetachedParameters(t *testing.T) {
	s, _, at := shapeAvailabilityFixture(t)
	v, err := s.SnapshotParameters()
	if err != nil {
		t.Fatal(err)
	}
	if err := v.CheckDeclaredAvailability(at); err == nil {
		t.Fatal("shape selection inputs from the future disappeared in detached parameters")
	}
}

func TestShapeAvailabilityExactBoundarySurvivesSnapshotReplay(t *testing.T) {
	s, day, _ := shapeAvailabilityFixture(t)
	bound := day.Add(15*time.Hour + 15*time.Minute)
	sp := s.shape("SBER")
	if !sp.selectionThrough.Equal(bound) {
		t.Fatal("selection bound omitted last excluded candle", sp.selectionThrough)
	}
	if got := s.ForecastViewAt(day, "SBER", bound.Add(-time.Nanosecond)); got.Source.Issue != "forecast_inputs_after_request" {
		t.Fatal("nanosecond before bound accepted")
	}
	actual := s.ForecastViewAt(day, "SBER", bound)
	if actual.Source.Issue != "" || !actual.Source.InputsAvailableThrough.Equal(bound) || len(actual.Forecast) == 0 {
		t.Fatal("exact bound control", actual.Source)
	}
	v, err := s.SnapshotParameters()
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := ParseParameters(v.Artifact())
	if err != nil || parsed.Info().ID != v.Info().ID {
		t.Fatal("selection bound lost in round trip", err)
	}
	replay, err := parsed.Replay(ParametersInput{Day: day, At: bound.UTC(), Ticker: "SBER", Bars: s.DayBars(day, "SBER")})
	if err != nil || !reflect.DeepEqual(replay.Forecast, actual.Forecast) {
		t.Fatal("bound or mathematics changed on detached replay", err)
	}
	if parsed.Info().FullStrategyReady || replay.ValidatedOOS || replay.ExecutionAuthorized || replay.LiveAuthorized {
		t.Fatal("time bound invented authority")
	}
	if output := os.Getenv("TRADERTIP_SHAPE_BOUND_EXPORT"); output != "" {
		if err := os.Mkdir(output, 0700); err != nil {
			t.Fatal(err)
		}
		input := []parameterDay{}
		for _, d := range shapeAvailabilityDays(day) {
			input = append(input, parameterDay{Date: d.date, Weekday: d.dow, Closes: d.closes, Minutes: d.mins})
		}
		inputs, _ := json.Marshal(input)
		result, _ := json.Marshal(map[string]any{"step": 5, "outlierMult": 2, "sourceBefore": s.ForecastSourceAt(day, "SBER", day.Add(12*time.Hour)), "sourceExact": actual.Source})
		for name, raw := range map[string][]byte{"inputs.json": inputs, "parameters.json": v.Artifact(), "result.json": result} {
			if err := os.WriteFile(filepath.Join(output, name), raw, 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	// The retained model mathematics do not change after this bound-only fix.
	captured, err := captureParameterShape(sp)
	if err != nil {
		t.Fatal(err)
	}
	legacy := restoreParameterShape(captured)
	legacy.selectionThrough = time.Time{}
	s.applyShapeHistory(map[string]*shapeProfile{"SBER": legacy}, ShapeHistoryQuality{}, "")
	if got := s.ForecastAt(day, "SBER", bound); !reflect.DeepEqual(got, actual.Forecast) {
		t.Fatal("selection metadata changed price path")
	}
}

func TestShapeAvailabilityLegacyV2RemainsUnknownWithoutInventedBound(t *testing.T) {
	s, _, at := shapeAvailabilityFixture(t)
	v, err := s.SnapshotParameters()
	if err != nil {
		t.Fatal(err)
	}
	var wire parameterDocument
	if json.Unmarshal(v.Artifact(), &wire) != nil {
		t.Fatal("fixture document")
	}
	wire.Shapes["SBER"].SelectionThrough = "" // exact optional field absent in old v2
	raw, err := json.Marshal(wire)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte("selectionThrough")) {
		t.Fatal("legacy field was not actually absent")
	}
	legacy, err := ParseParameters(raw)
	if err != nil {
		t.Fatal("old canonical v2 rejected", err)
	}
	if !bytes.Equal(raw, legacy.Artifact()) || !legacy.shapes["SBER"].selectionThrough.IsZero() {
		t.Fatal("old artifact was rewritten with an invented selection bound")
	}
	if err := legacy.CheckDeclaredAvailability(at); err != nil {
		t.Fatal("retained-only legacy diagnostics should remain readable", err)
	}
	if !strings.Contains(strings.Join(legacy.Info().MissingBindings, ","), "shape_training_provenance") || legacy.Info().ExecutionAuthorized {
		t.Fatal("legacy unknown promoted")
	}
	if legacy.Info().ID == v.Info().ID {
		t.Fatal("dropping selection bound did not change artifact identity")
	}
}

func TestShapeAvailabilityInvalidSelectionBoundRejected(t *testing.T) {
	s, day, _ := shapeAvailabilityFixture(t)
	v, err := s.SnapshotParameters()
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"garbage", "0001-01-01T00:00:00Z", day.AddDate(0, 0, -10).UTC().Format(time.RFC3339Nano), day.Add(16 * time.Hour).Format(time.RFC3339Nano)} {
		var wire parameterDocument
		json.Unmarshal(v.Artifact(), &wire)
		wire.Shapes["SBER"].SelectionThrough = bad
		raw, _ := json.Marshal(wire)
		if _, err := ParseParameters(raw); err == nil {
			t.Fatal("invalid/earlier/noncanonical selection time accepted", bad)
		}
	}
}
