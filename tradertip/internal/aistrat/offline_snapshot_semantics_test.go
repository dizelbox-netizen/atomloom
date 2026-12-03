package aistrat

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"
)

func snapshotSemanticRows() []LabeledBar {
	row := trainingTestRow(0)
	prior := Bar{Time: row.Bar.Time.Add(-5 * time.Minute), Close: 99, Volume: 900}
	row.Observation = observationContext(&prior)
	row.Observation.IntervalMinutes, row.Bar.DurationMinutes = 5, 5
	row.IndN = append([]string(nil), indicatorOrder()...)
	for i := range row.Ind {
		row.Ind[i] = float64(i+1) / 7
	}
	row.Strats = []StrategyOut{{Name: "композит", Signal: "Buy", Score: .5, Fired: true}}
	row.KnifeLows, row.BarsFromMin = 2, 7
	row.RangePos, row.MinDistPct, row.MaxDistPct = .25, .15, .4
	row.CtxRets = [6]float64{1, 2, 3, 4, 5, 6}
	row.GapPct, row.RetDayPct, row.RetWeekPct, row.PosDay = .1, .2, .3, .25
	row.GainPct, row.ExitPrice, row.ExitTime = .6, 104, row.Bar.Time.Add(20*time.Minute)
	row.TakeProfits = []TakeProfit{{Time: row.Bar.Time.Add(15 * time.Minute), Price: 103}}
	return []LabeledBar{row}
}

func snapshotJSONCopy(t *testing.T, rows []LabeledBar) []LabeledBar {
	t.Helper()
	raw, err := offlineDatasetBytesContext(context.Background(), rows)
	if err != nil {
		t.Fatal(err)
	}
	var value struct{ Rows []LabeledBar }
	if err := json.Unmarshal(raw, &value); err != nil {
		t.Fatal(err)
	}
	return value.Rows
}

func snapshotCheckAgainstJSON(t *testing.T, current, captured []LabeledBar) {
	t.Helper()
	left, le := offlineDatasetBytesContext(context.Background(), current)
	right, re := offlineDatasetBytesContext(context.Background(), captured)
	got, err := offlineDatasetEqualContext(context.Background(), current, captured)
	if le != nil || re != nil {
		// The initial serializer validates row schema as well as encoding.
		// A concurrent change to ticker/target may be rejected by inequality
		// before the equality fence needs a schema error of its own.
		if got {
			t.Fatal("invalid JSON input passed consistency check", got, err)
		}
		return
	}
	if err != nil || got != bytes.Equal(left, right) {
		t.Fatal("typed fence differs from original JSON byte comparison", got, err)
	}
}

type snapshotLeafStep struct {
	index int
	field bool
}

type snapshotLeaf struct {
	path []snapshotLeafStep
	name string
}

func snapshotLeaves(v reflect.Value, path []snapshotLeafStep, name string) []snapshotLeaf {
	if v.Type() == reflect.TypeOf(time.Time{}) {
		return []snapshotLeaf{{path: append([]snapshotLeafStep(nil), path...), name: name}}
	}
	var out []snapshotLeaf
	switch v.Kind() {
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			field := v.Type().Field(i)
			if field.PkgPath == "" {
				out = append(out, snapshotLeaves(v.Field(i), append(path, snapshotLeafStep{i, true}), name+"."+field.Name)...)
			}
		}
	case reflect.Array, reflect.Slice:
		for i := 0; i < v.Len(); i++ {
			out = append(out, snapshotLeaves(v.Index(i), append(path, snapshotLeafStep{i, false}), name+"."+string(rune('a'+i)))...)
		}
	default:
		out = append(out, snapshotLeaf{path: append([]snapshotLeafStep(nil), path...), name: name})
	}
	return out
}

func TestOfflineSnapshotFenceMatchesJSONForEveryRecordedField(t *testing.T) {
	base := snapshotSemanticRows()
	baseline := snapshotJSONCopy(t, base)
	snapshotCheckAgainstJSON(t, base, baseline)
	leaves := snapshotLeaves(reflect.ValueOf(base[0]), nil, "row")
	for _, leaf := range leaves {
		t.Run(leaf.name, func(t *testing.T) {
			current := snapshotJSONCopy(t, base)
			field := reflect.ValueOf(&current[0]).Elem()
			for _, step := range leaf.path {
				if step.field {
					field = field.Field(step.index)
				} else {
					field = field.Index(step.index)
				}
			}
			if field.Type() == reflect.TypeOf(time.Time{}) {
				field.Set(reflect.ValueOf(field.Interface().(time.Time).Add(time.Nanosecond)))
			} else {
				switch field.Kind() {
				case reflect.Bool:
					field.SetBool(!field.Bool())
				case reflect.String:
					field.SetString(field.String() + "changed")
				case reflect.Float64:
					field.SetFloat(field.Float() + .125)
				case reflect.Int:
					field.SetInt(field.Int() + 1)
				default:
					t.Fatal("add an explicit mutation for new recorded type", field.Type())
				}
			}
			snapshotCheckAgainstJSON(t, current, baseline)
		})
	}
	t.Logf("SRI1_FENCE_FIELDS=%d", len(leaves))
}

func TestOfflineSnapshotFenceJSONRepresentationEdges(t *testing.T) {
	for _, kind := range []string{"nil_ind", "nil_names", "nil_strats", "empty_omitted_takeprofits", "same_offset", "changed_offset", "omitted_negative_zero", "written_negative_zero", "invalid_utf8", "nonfinite"} {
		t.Run(kind, func(t *testing.T) {
			base := snapshotSemanticRows()
			switch kind {
			case "nil_ind":
				base[0].Ind = nil
			case "nil_names":
				base[0].IndN = nil
			case "nil_strats":
				base[0].Strats = nil
			case "empty_omitted_takeprofits":
				base[0].TakeProfits = nil
			case "omitted_negative_zero":
				base[0].GapPct = 0
			case "written_negative_zero":
				base[0].Bar.Volume = 0
			case "invalid_utf8":
				base[0].IndN[0] = string([]byte{0xff, 0xfe})
			}
			captured := snapshotJSONCopy(t, base)
			current := snapshotJSONCopy(t, base)
			switch kind {
			case "nil_ind":
				current[0].Ind = []float64{}
			case "nil_names":
				current[0].IndN = []string{}
			case "nil_strats":
				current[0].Strats = []StrategyOut{}
			case "empty_omitted_takeprofits":
				current[0].TakeProfits = []TakeProfit{}
			case "same_offset":
				current[0].Bar.Time = base[0].Bar.Time.In(time.FixedZone("alias", 3*3600))
			case "changed_offset":
				current[0].Bar.Time = base[0].Bar.Time.UTC()
			case "omitted_negative_zero":
				current[0].GapPct = math.Copysign(0, -1)
			case "written_negative_zero":
				current[0].Bar.Volume = math.Copysign(0, -1)
			case "invalid_utf8":
				current[0].IndN[0] = string([]byte{0xff, 0xfe})
			case "nonfinite":
				current[0].Ind[0] = math.NaN()
			}
			snapshotCheckAgainstJSON(t, current, captured)
		})
	}
	snapshotCheckAgainstJSON(t, nil, []LabeledBar{})
}

func TestOfflineSnapshotFenceCancellationAndSharedRowBudget(t *testing.T) {
	rows := snapshotSemanticRows()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := offlineDatasetEqualContext(ctx, rows, rows); !errors.Is(err, context.Canceled) {
		t.Fatal("cancellation lost", err)
	}
	limits := DefaultWorkLimits()
	limits.MaxRows = 1
	ctx, release, work, err := newWorkContext(context.Background(), limits)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	rows = append(rows, rows[0])
	if _, err := offlineDatasetEqualContext(ctx, rows, rows); !errors.Is(err, ErrWorkBudget) {
		t.Fatal("shared row budget bypassed", err)
	}
	if work.snapshot().Rows != 1 || work.snapshot().Bytes != 0 {
		t.Fatal("fence encoded bytes or failed to account checked rows", work.snapshot())
	}
}

func TestOfflineSnapshotFencePreservesNestedMutationRefusal(t *testing.T) {
	for _, kind := range []string{"indicator", "label_maturity", "dense_context", "strategy_score"} {
		t.Run(kind, func(t *testing.T) {
			s, cfg := offlineTestFixture(t)
			before := s.mdl
			stored, err := readTrainingSnapshot(cfg)
			if err != nil {
				t.Fatal(err)
			}
			s.log = func(line string) {
				if !strings.Contains(line, "кандидат обучен; публикация модели") {
					return
				}
				s.mu.Lock()
				defer s.mu.Unlock()
				switch kind {
				case "indicator":
					s.dataset[0].Ind[0] += .1
				case "label_maturity":
					s.dataset[0].LabelKnownAt = s.dataset[0].LabelKnownAt.Add(time.Minute)
				case "dense_context":
					prior := Bar{Time: s.dataset[0].Bar.Time.Add(-time.Minute), Close: 98, Volume: 10}
					s.dataset[0].Observation = observationContext(&prior)
				case "strategy_score":
					s.dataset[0].Strats = []StrategyOut{{Name: cfg.StrategyNames[0], Score: 1}}
				}
			}
			out, err := s.TrainBackfillContext(context.Background())
			after, readErr := readTrainingSnapshot(cfg)
			if err == nil || out.Published || readErr != nil || s.mdl != before || after.id != stored.id {
				t.Fatal("nested input mutation published or lost baseline", out, err, readErr)
			}
		})
	}
}
