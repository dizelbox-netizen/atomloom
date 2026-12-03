package aistrat

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func forecastFitFixture(t *testing.T) (*AIStrategy, string, []wfDay, HistoricalInputReport) {
	t.Helper()
	s := NewAIStrategy(trainingTestConfig(t), nil)
	root, first := t.TempDir(), forecastTrainingDay().AddDate(0, 0, -10)
	for i := 0; i < 8; i++ {
		for _, ticker := range []string{"SBER", "GAZP"} {
			forecastTrainingFile(t, root, first.AddDate(0, 0, i), ticker, 5, -1)
		}
	}
	days, inputs, err := readForecastInputs(root, 5, time.Time{}, forecastTrainingDay())
	if err != nil {
		t.Fatal(err)
	}
	if n, err := s.buildForecastNet(root, time.Time{}); err != nil || n != 228 {
		t.Fatal(n, err)
	}
	return s, root, days, inputs
}

func TestForecastFitTrainingPersistsInputAndWeightBinding(t *testing.T) {
	s := NewAIStrategy(trainingTestConfig(t), nil)
	root := t.TempDir()
	day := forecastTrainingDay().AddDate(0, 0, -2)
	forecastTrainingFile(t, root, day, "SBER", 5, -1)
	n, err := s.buildForecastNet(root, time.Time{})
	if err != nil || n != 19 {
		t.Fatal(n, err)
	}
	v, err := readForecastSnapshot(s.cfg)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := readForecastObject(s.cfg, v.manifest.Network)
	if err != nil {
		t.Fatal(err)
	}
	var wire map[string]json.RawMessage
	if json.Unmarshal(raw, &wire) != nil || len(wire["fit"]) == 0 {
		t.Fatal("saved network lost the actual training input/weight receipt")
	}
}

func TestForecastInitializationAndLegacyFitReadback(t *testing.T) {
	var features [fnetIn]float64
	for i := range features {
		features[i] = float64(i) / 20
	}
	if initial := newFnet().predictReturn(&features); initial != 0 {
		t.Fatalf("an unfitted network predicts a nonzero return: %g", initial)
	}
	s, root, _, _ := forecastFitFixture(t)
	for _, algorithm := range []string{legacyForecastAlgorithmHash(), prefixForecastAlgorithmHash()} {
		oldModel, oldFit := *s.fnet, *s.fnet.Fit
		oldFit.AlgorithmSHA256 = algorithm
		oldModel.Fit = &oldFit
		encoded, err := json.Marshal(oldModel)
		if err != nil {
			t.Fatal(err)
		}
		if err := VerifyForecastFitInputs(encoded, root); err != nil {
			t.Fatal("known legacy lineage stopped verifying", algorithm, err)
		}
	}
}

func TestForecastFitParameterObservationRejectsFutureTrainingInputs(t *testing.T) {
	s := NewAIStrategy(trainingTestConfig(t), nil)
	root := t.TempDir()
	day := forecastTrainingDay().AddDate(0, 0, -2)
	forecastTrainingFile(t, root, day, "SBER", 5, -1)
	if _, err := s.buildForecastNet(root, time.Time{}); err != nil {
		t.Fatal(err)
	}
	view, err := s.SnapshotParameters()
	if err != nil {
		t.Fatal(err)
	}
	if err := view.CheckDeclaredAvailability(day.Add(12 * time.Hour)); err == nil {
		t.Fatal("network trained through 15:00 accepted for a 12:00 observation")
	}
}

func TestForecastFitExactSelectionRestartAndDetachedParameters(t *testing.T) {
	s, root, days, inputs := forecastFitFixture(t)
	f := s.fnet.Fit
	if f == nil || f.Method != "chronological_85_15_dates" || f.TrainingExamples != 228 || f.ValidationExamples != 76 || len(f.Training) != 12 || len(f.Validation) != 4 || f.InputsSHA256 != inputs.ID() {
		t.Fatal("wrong date split or sample accounting", f)
	}
	plain := newFnet()
	training := make([]fSeries, 12)
	for i, d := range days[:12] {
		training[i] = fSeries{closes: d.closes, mins: d.mins, date: d.date}
	}
	plain.train(training, nil)
	want, _ := forecastWeightsHash(plain)
	got, _ := forecastWeightsHash(s.fnet)
	if got != want {
		t.Fatal("receipt changed the learned mathematical weights")
	}
	network, _ := json.Marshal(s.fnet)
	if err := VerifyForecastFitInputs(network, root); err != nil {
		t.Fatal("offline source/selection reconstruction", err)
	}
	restarted := NewAIStrategy(s.cfg, nil)
	if err := restarted.loadForecastSnapshot(); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(s.fnet)
	again, _ := json.Marshal(restarted.fnet)
	if !bytes.Equal(raw, again) {
		t.Fatal("restart lost exact weights or lineage")
	}
	view, err := restarted.SnapshotParameters()
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := ParseParameters(view.Artifact())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.Join(parsed.Info().MissingBindings, ","), "forecast_network_fit_lineage") {
		t.Fatal("known local fit still omitted")
	}
	if parsed.Info().FullStrategyReady || parsed.Info().ExecutionAuthorized || parsed.Info().LiveAuthorized || !strings.Contains(strings.Join(parsed.Info().MissingBindings, ","), "input_data_provenance") {
		t.Fatal("fit receipt fabricated full/economic approval")
	}
	if err := parsed.CheckDeclaredAvailability(days[15].date.Add(12 * time.Hour)); err == nil {
		t.Fatal("validation inputs from the future ignored")
	}
	if err := parsed.CheckDeclaredAvailability(days[15].date.Add(16 * time.Hour)); err != nil {
		t.Fatal(err)
	}
	// Export only these synthetic inputs for a separate arithmetic reader.
	if output := os.Getenv("TRADERTIP_FORECAST_FIT_EXPORT"); output != "" {
		if err := os.Mkdir(output, 0700); err != nil {
			t.Fatal(err)
		}
		for _, file := range inputs.Files {
			raw, err := os.ReadFile(filepath.Join(root, file.Path))
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(output, "raw", file.Path)
			if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, raw, 0600); err != nil {
				t.Fatal(err)
			}
		}
		for name, raw := range map[string][]byte{"network.json": raw, "parameters.json": view.Artifact()} {
			if err := os.WriteFile(filepath.Join(output, name), raw, 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestForecastFitInputBytesChangeIdentityWithoutChangingWeights(t *testing.T) {
	s, root, _, inputs := forecastFitFixture(t)
	old := s.fnet.Fit.InputsSHA256
	weights, _ := forecastWeightsHash(s.fnet)
	p := filepath.Join(root, inputs.Files[0].Path)
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, append(raw, '\n'), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.buildForecastNet(root, time.Time{}); err != nil {
		t.Fatal(err)
	}
	current, _ := forecastWeightsHash(s.fnet)
	if weights != current || old == s.fnet.Fit.InputsSHA256 {
		t.Fatal("raw receipt and numeric/model identity conflated")
	}
}

func TestForecastFitSampleCapRecordsExactPartialSeries(t *testing.T) {
	_, _, days, _ := forecastFitFixture(t)
	rows, n, err := forecastSelection(days, 5, 37)
	if err != nil || n != 37 || len(rows) != 2 || rows[0].Examples != 19 || rows[0].Points != 60 || rows[1].Examples != 18 || rows[1].Points != 59 || rows[1].LastMinute != 890 {
		t.Fatal("sample cap did not retain exactly the first 37 targets", rows, n, err)
	}
}

func TestForecastFitSampleCapSpansChronologicalWindowAndRecordsValues(t *testing.T) {
	_, _, days, _ := forecastFitFixture(t)
	const cap = 37
	rows, n, err := forecastSelectionForAlgorithm(days, 5, cap, forecastAlgorithmHash())
	if err != nil || n != cap || len(rows) != len(days) || !rows[len(rows)-1].Date.Equal(days[len(days)-1].date) {
		t.Fatal("sample cap excluded dates", rows, n, err)
	}
	shortenedFromStart := false
	seen := 0
	for i, row := range rows {
		d := days[i]
		seen += row.Examples
		if want := (i + 1) * cap / len(days); seen != want {
			t.Fatalf("series %d cumulative examples %d, want %d", i, seen, want)
		}
		start := (row.FirstMinute - d.mins[0]) / 5
		shortenedFromStart = shortenedFromStart || start > 0
		d.closes, d.mins = d.closes[start:], d.mins[start:]
		if row.ValuesSHA256 != forecastValuesHash(d, row.Points) || row.LastMinute != d.mins[row.Points-1] {
			t.Fatal("receipt does not bind the selected training window", row)
		}
	}
	if !shortenedFromStart {
		t.Fatal("all partial series selected only the earliest anchor")
	}
	first, _ := json.Marshal(rows)
	second, _, err := forecastSelectionForAlgorithm(days, 5, cap, forecastAlgorithmHash())
	again, _ := json.Marshal(second)
	if err != nil || string(first) != string(again) {
		t.Fatal("training sample did not reproduce", err)
	}
}

func TestForecastFitTamperingRejectedBeforeUse(t *testing.T) {
	s, _, _, _ := forecastFitFixture(t)
	raw, err := json.Marshal(s.fnet)
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"weights", "algorithm", "inputs", "selection", "count", "availability", "date", "path", "overlap", "future"} {
		t.Run(kind, func(t *testing.T) {
			var net fnet
			if err := json.Unmarshal(raw, &net); err != nil {
				t.Fatal(err)
			}
			f := net.Fit
			switch kind {
			case "weights":
				net.B2 += .001
			case "algorithm":
				f.AlgorithmSHA256 = strings.Repeat("a", 64)
			case "inputs":
				f.Inputs.Files[0].SHA256 = strings.Repeat("b", 64)
			case "selection":
				f.Training[0].ValuesSHA256 = strings.Repeat("c", 64)
			case "count":
				f.TrainingExamples++
			case "availability":
				f.AvailableThrough = f.AvailableThrough.Add(-time.Hour)
			case "date":
				f.Inputs.Files[0].Date = f.Inputs.Files[0].Date.AddDate(0, 0, -1)
				f.InputsSHA256 = f.Inputs.ID()
			case "path":
				f.Inputs.Files[0].Path = "../../../escape.txt"
				f.InputsSHA256 = f.Inputs.ID()
			case "overlap":
				f.Validation[0].Date = f.Training[0].Date
				f.SelectionSHA256 = forecastSelectionHash(f.Training, f.Validation)
			case "future":
				f.Inputs.Before = f.Inputs.Files[0].Date
				f.InputsSHA256 = f.Inputs.ID()
			}
			mutated, _ := json.Marshal(net)
			if _, err := parseForecastNetwork(mutated); err == nil {
				t.Fatal("modified network/receipt accepted", kind)
			}
		})
	}
}

func TestForecastFitLegacyRemainsExplicitlyUnknown(t *testing.T) {
	s := NewAIStrategy(trainingTestConfig(t), nil)
	net := newFnet()
	raw, _ := json.Marshal(net)
	if bytes.Contains(raw, []byte(`"fit"`)) {
		t.Fatal("legacy weights acquired fabricated lineage")
	}
	if err := net.save(s.forecastNetPath()); err != nil {
		t.Fatal(err)
	}
	if err := s.loadForecastSnapshot(); err != nil {
		t.Fatal(err)
	}
	view, err := s.SnapshotParameters()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(view.Info().MissingBindings, ","), "forecast_network_fit_lineage") {
		t.Fatal("legacy unknown provenance disappeared")
	}
}

func TestForecastFitWalkForwardRefitDoesNotClaimOwnOOS(t *testing.T) {
	s := NewAIStrategy(trainingTestConfig(t), nil)
	root, first := t.TempDir(), forecastTrainingDay().AddDate(0, 0, -20)
	for i := 0; i < 16; i++ {
		for _, tk := range []string{"GAZP", "SBER"} {
			forecastTrainingFile(t, root, first.AddDate(0, 0, i), tk, 5, -1)
		}
	}
	report, err := s.WalkForwardForecast(root, 730, 1, 10, 1)
	if err != nil {
		t.Fatal(err)
	}
	f := s.fnet.Fit
	if report.Examples <= 0 || f == nil || f.Method != "walk_forward_final_refit" || f.TrainingExamples != 608 || f.ValidationExamples != 0 || len(f.Validation) != 0 {
		t.Fatal("final refit inherited previous models' OOS", report, f)
	}
	view, err := s.SnapshotParameters()
	if err != nil {
		t.Fatal(err)
	}
	missing := strings.Join(view.Info().MissingBindings, ",")
	if s.fCalib.NetworkFit == nil || strings.Contains(missing, "network_calibration_lineage") || !strings.Contains(missing, "independent_evaluation") || view.Info().FullStrategyReady || view.Info().ExecutionAuthorized || view.Info().LiveAuthorized {
		t.Fatal("actual calibration receipt lost or promoted into independent release")
	}
}

func TestForecastFitRetrainingInvalidatesOldBinding(t *testing.T) {
	s, _, days, _ := forecastFitFixture(t)
	copy := *s.fnet
	copy.train([]fSeries{{closes: days[0].closes, mins: days[0].mins, date: days[0].date}}, nil)
	if copy.Fit != nil {
		t.Fatal("new weights retained the predecessor's fit receipt")
	}
	if err := s.fnet.Fit.validate(&copy); err == nil {
		t.Fatal("old fit accepted changed weights")
	}
}

func TestForecastFitReconstructionRejectsSelfConsistentFalseSelection(t *testing.T) {
	s, root, _, _ := forecastFitFixture(t)
	raw, _ := json.Marshal(s.fnet)
	var net fnet
	if err := json.Unmarshal(raw, &net); err != nil {
		t.Fatal(err)
	}
	net.Fit.Training[0].ValuesSHA256 = strings.Repeat("a", 64)
	net.Fit.SelectionSHA256 = forecastSelectionHash(net.Fit.Training, net.Fit.Validation)
	forged, _ := json.Marshal(net)
	if _, err := parseForecastNetwork(forged); err != nil {
		t.Fatal("declaration should remain structurally valid", err)
	}
	if err := VerifyForecastFitInputs(forged, root); err == nil {
		t.Fatal("self-consistent false numerical dataset accepted as verified source")
	}
	p := filepath.Join(root, net.Fit.Inputs.Files[0].Path)
	input, _ := os.ReadFile(p)
	if err := os.WriteFile(p, append(input, '\n'), 0600); err != nil {
		t.Fatal(err)
	}
	if err := VerifyForecastFitInputs(raw, root); err == nil {
		t.Fatal("changed raw bytes accepted")
	}
	legacy, _ := json.Marshal(newFnet())
	if err := VerifyForecastFitInputs(legacy, root); err == nil {
		t.Fatal("legacy provenance promoted to known")
	}
}

func TestForecastFitReproductionRecomputesWeightsFromRecordedAlgorithms(t *testing.T) {
	_, root, days, inputs := forecastFitFixture(t)
	for _, version := range []struct {
		name, algorithm, method string
	}{
		{"legacy", legacyForecastAlgorithmHash(), "chronological_85_15_dates"},
		{"zero_output", prefixForecastAlgorithmHash(), "chronological_85_15_dates"},
		{"walk_forward_final_refit", forecastAlgorithmHash(), "walk_forward_final_refit"},
	} {
		t.Run(version.name, func(t *testing.T) {
			training := make([]fSeries, len(days))
			for i, day := range days {
				training[i] = fSeries{closes: day.closes, mins: day.mins, date: day.date}
			}
			if version.method == "chronological_85_15_dates" {
				training, _ = splitForecastSeries(training)
			}
			m := initializeFnet(version.algorithm == legacyForecastAlgorithmHash())
			if err := m.trainWithAlgorithm(context.Background(), training, nil, version.algorithm); err != nil {
				t.Fatal(err)
			}
			fit, err := captureForecastFit(m, version.method, version.algorithm, inputs, days[:len(training)], days[len(training):])
			if err != nil {
				t.Fatal(err)
			}
			m.Fit = fit
			raw, err := json.Marshal(m)
			if err != nil {
				t.Fatal(err)
			}
			if err := VerifyForecastFitReproduction(raw, root); err != nil {
				t.Fatal(err)
			}
			m.B2 += .0001
			fit.WeightsSHA256, err = forecastWeightsHash(m)
			if err != nil {
				t.Fatal(err)
			}
			forged, err := json.Marshal(m)
			if err != nil {
				t.Fatal(err)
			}
			if err := VerifyForecastFitInputs(forged, root); err != nil {
				t.Fatal("input verification must still accept consistent files and selection", err)
			}
			if err := VerifyForecastFitReproduction(forged, root); err == nil || !strings.Contains(err.Error(), "weights differ") {
				t.Fatal("replay accepted a changed weight with a matching declared digest", err)
			}
		})
	}
}
