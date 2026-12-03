package aistrat

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"path"
	"time"
)

// This is a verifiable declaration of local input bytes and sample selection,
// not feed authentication, evidence of historical model existence or approval.
type ForecastFitLineage struct {
	Version            string                `json:"version"`
	Method             string                `json:"method"`
	AlgorithmSHA256    string                `json:"algorithmSHA256"`
	WeightsSHA256      string                `json:"weightsSHA256"`
	Inputs             HistoricalInputReport `json:"inputs"`
	InputsSHA256       string                `json:"inputsSHA256"`
	Training           []forecastFitSeries   `json:"training"`
	Validation         []forecastFitSeries   `json:"validation"`
	SelectionSHA256    string                `json:"selectionSHA256"`
	TrainingExamples   int                   `json:"trainingExamples"`
	ValidationExamples int                   `json:"validationExamples"`
	AvailableThrough   time.Time             `json:"availableThrough"`
}

type forecastFitSeries struct {
	Ticker       string    `json:"ticker"`
	Date         time.Time `json:"date"`
	FirstMinute  int       `json:"firstMinute"`
	LastMinute   int       `json:"lastTargetMinute"`
	Points       int       `json:"points"`
	Examples     int       `json:"examples"`
	ValuesSHA256 string    `json:"valuesSHA256"`
}

type ForecastTrainingInfo struct {
	Examples           int    `json:"examples"`
	From               string `json:"from"`
	Through            string `json:"through"`
	ValidationExamples int    `json:"validation_examples"`
}

func (f *ForecastFitLineage) trainingInfo() *ForecastTrainingInfo {
	if f == nil || len(f.Training) == 0 {
		return nil
	}
	// The validated selection is ordered by session date. Use its bounds,
	// excluding files read but unused and observations reserved for validation.
	return &ForecastTrainingInfo{
		Examples: f.TrainingExamples, ValidationExamples: f.ValidationExamples,
		From:    f.Training[0].Date.In(mskZone).Format(time.DateOnly),
		Through: f.Training[len(f.Training)-1].Date.In(mskZone).Format(time.DateOnly),
	}
}

func (f *ForecastFitLineage) singleTrainingTicker() string {
	if f == nil || len(f.Training) == 0 {
		return ""
	}
	ticker := f.Training[0].Ticker
	for _, row := range f.Training[1:] {
		if row.Ticker != ticker {
			return ""
		}
	}
	return ticker
}

func forecastAlgorithmHash() string {
	return forecastAlgorithmHashFor("simple-return-autoregressive-tanh-mlp-huber-chronological-spans-v4")
}

func prefixForecastAlgorithmHash() string {
	return forecastAlgorithmHashFor("simple-return-autoregressive-tanh-mlp-huber-zero-head-v3")
}

func legacyForecastAlgorithmHash() string {
	return forecastAlgorithmHashFor("simple-return-autoregressive-tanh-mlp-huber-v2")
}

func knownForecastAlgorithm(algorithm string) bool {
	return algorithm == forecastAlgorithmHash() || algorithm == prefixForecastAlgorithmHash() || algorithm == legacyForecastAlgorithmHash()
}

func forecastAlgorithmHashFor(version string) string {
	// Explicit mathematical contract. Code/toolchain identity remains a
	// separate release requirement and is never inferred from this version.
	raw, _ := json.Marshal(struct {
		Version                                          string
		ValuesCodec                                      string
		Window, Hidden, Inputs, SampleCap, Epochs, Batch int
		LearningRate, HuberDelta, ReturnClip, LevelClip  float64
		Seed                                             int64
	}{version, "forecast-fit-values-v1-le-ieee754", fnetK, fnetHidden, fnetIn,
		fnetSampleCap, fnetEpochs, fnetBatch, fnetLR, fnetHuberDelta, .05, .2, fnetSeed})
	return trainingHash(raw)
}

// Stable cross-language encoding: domain, uint64 LE ticker length, UTF-8
// ticker, int64 LE UTC midnight, uint64 LE count, then (minute, float64 close).
func forecastValuesHash(day wfDay, points int) string {
	h := sha256.New()
	h.Write([]byte("forecast-fit-values-v1\x00"))
	var b [8]byte
	put := func(v uint64) { binary.LittleEndian.PutUint64(b[:], v); h.Write(b[:]) }
	put(uint64(len(day.ticker)))
	h.Write([]byte(day.ticker))
	put(uint64(forecastDate(day.date).Unix()))
	put(uint64(points))
	for i := 0; i < points; i++ {
		put(uint64(day.mins[i]))
		put(math.Float64bits(day.closes[i]))
	}
	return hex.EncodeToString(h.Sum(nil))
}

func forecastWeightsHash(m *fnet) (string, error) {
	if m == nil {
		return "", fmt.Errorf("forecast network absent")
	}
	copy := *m
	copy.Fit = nil
	raw, err := json.Marshal(copy)
	if err != nil {
		return "", err
	}
	return trainingHash(raw), nil
}

func forecastSelectionHash(train, validation []forecastFitSeries) string {
	raw, _ := json.Marshal(struct{ Training, Validation []forecastFitSeries }{train, validation})
	return trainingHash(raw)
}

func forecastSelection(days []wfDay, step, limit int) ([]forecastFitSeries, int, error) {
	return forecastSelectionForAlgorithm(days, step, limit, prefixForecastAlgorithmHash())
}

func forecastSelectionForAlgorithm(days []wfDay, step, limit int, algorithm string) ([]forecastFitSeries, int, error) {
	out := []forecastFitSeries{}
	count := 0
	for _, day := range days {
		if !trainingTicker(day.ticker) || len(day.closes) != len(day.mins) || len(day.closes) <= fnetK+1 {
			return nil, 0, fmt.Errorf("invalid fit input series")
		}
	}
	for _, span := range forecastSampleSpans(len(days), func(i int) int { return len(days[i].closes) }, limit, algorithm == forecastAlgorithmHash()) {
		day := days[span.series]
		day.closes, day.mins = day.closes[span.offset:], day.mins[span.offset:]
		n := span.count
		points := fnetK + 1 + n
		for i := 0; i < points; i++ {
			if !coreFinite(day.closes[i]) || day.closes[i] <= 0 || day.mins[i] < 0 || day.mins[i]+step > 1440 ||
				i > 0 && day.mins[i] != day.mins[i-1]+step {
				return nil, 0, fmt.Errorf("invalid fit numeric observations")
			}
		}
		out = append(out, forecastFitSeries{Ticker: day.ticker, Date: forecastDate(day.date).UTC(),
			FirstMinute: day.mins[0], LastMinute: day.mins[points-1], Points: points, Examples: n, ValuesSHA256: forecastValuesHash(day, points)})
		count += n
	}
	return out, count, nil
}

func captureForecastFit(m *fnet, method, algorithm string, inputs HistoricalInputReport, training, validation []wfDay) (*ForecastFitLineage, error) {
	fit := &ForecastFitLineage{Version: "forecast-fit-lineage-v1", Method: method, AlgorithmSHA256: algorithm, Inputs: inputs, InputsSHA256: inputs.ID()}
	var err error
	fit.WeightsSHA256, err = forecastWeightsHash(m)
	if err != nil {
		return nil, err
	}
	fit.Training, fit.TrainingExamples, err = forecastSelectionForAlgorithm(training, inputs.IntervalMinutes, fnetSampleCap, algorithm)
	if err != nil {
		return nil, err
	}
	fit.Validation, fit.ValidationExamples, err = forecastSelection(validation, inputs.IntervalMinutes, 0)
	if err != nil {
		return nil, err
	}
	fit.SelectionSHA256 = forecastSelectionHash(fit.Training, fit.Validation)
	for _, file := range inputs.Files {
		if file.AvailableThrough.After(fit.AvailableThrough) {
			fit.AvailableThrough = file.AvailableThrough.UTC()
		}
	}
	if err := fit.validate(m); err != nil {
		return nil, err
	}
	return fit, nil
}

func (f *ForecastFitLineage) validate(m *fnet) error {
	if f == nil {
		return nil
	}
	weights, err := forecastWeightsHash(m)
	if err != nil || f.Version != "forecast-fit-lineage-v1" || f.Method != "chronological_85_15_dates" && f.Method != "walk_forward_final_refit" && f.Method != automaticForecastFitMethod ||
		f.WeightsSHA256 != weights || !knownForecastAlgorithm(f.AlgorithmSHA256) || f.InputsSHA256 != f.Inputs.ID() ||
		f.SelectionSHA256 != forecastSelectionHash(f.Training, f.Validation) || f.TrainingExamples <= 0 || f.TrainingExamples > fnetSampleCap || f.Training == nil || f.Validation == nil {
		return fmt.Errorf("invalid forecast fit identity or selection")
	}
	r := f.Inputs
	if r.Schema != "historical-inputs-v1" || r.Scope != "raw_file_read_receipts" || r.IntervalMinutes <= 0 || r.IntervalMinutes > 1440 || 1440%r.IntervalMinutes != 0 || r.Before.IsZero() || len(r.Files) == 0 || len(r.Files) > 500000 {
		return fmt.Errorf("invalid forecast fit input receipt")
	}
	if !forecastDate(r.Before).Equal(r.Before) || !r.From.IsZero() && (!forecastDate(r.From).Equal(r.From) || !r.From.Before(r.Before)) {
		return fmt.Errorf("invalid forecast fit calendar window")
	}
	files := map[string]HistoricalFileReceipt{}
	var through time.Time
	for i, file := range r.Files {
		if !trainingKey(file.Path) || path.Base(file.Path) == ".covered" || !trainingDigest(file.SHA256) ||
			file.Date.IsZero() || !forecastDate(file.Date).Equal(file.Date) || !file.Date.Before(r.Before) || !r.From.IsZero() && file.Date.Before(r.From) ||
			path.Dir(file.Path) != file.Date.In(mskZone).Format("2006/01/02") ||
			i > 0 && r.Files[i-1].Path >= file.Path || file.Rows < 0 || file.CompleteBars < 0 || file.IncompleteBuckets < 0 || file.Segments < 0 || file.FormingOrFuture < 0 {
			return fmt.Errorf("invalid forecast fit source file declaration")
		}
		if file.Rows > 0 && (file.SourceMinutes <= 0 || file.SourceMinutes > r.IntervalMinutes || r.IntervalMinutes%file.SourceMinutes != 0) {
			return fmt.Errorf("invalid forecast fit source interval")
		}
		if file.CompleteBars > file.Rows || file.CompleteBars > 0 && (file.Segments <= 0 || file.Segments > file.CompleteBars) ||
			file.CompleteBars == 0 && (!file.FirstBegin.IsZero() || !file.AvailableThrough.IsZero() || file.Segments != 0) {
			return fmt.Errorf("invalid forecast fit coverage declaration")
		}
		if file.CompleteBars > 0 && (file.FirstBegin.Before(file.Date) || file.AvailableThrough.After(file.Date.AddDate(0, 0, 1)) || !file.AvailableThrough.After(file.FirstBegin)) {
			return fmt.Errorf("invalid forecast fit source availability")
		}
		files[file.Path] = file
		if file.AvailableThrough.After(through) {
			through = file.AvailableThrough
		}
	}
	if f.AvailableThrough.IsZero() || !f.AvailableThrough.Equal(through) {
		return fmt.Errorf("forecast fit availability mismatch")
	}
	validate := func(rows []forecastFitSeries, expected int) (time.Time, time.Time, error) {
		count := 0
		var first, last time.Time
		var previous *forecastFitSeries
		for i := range rows {
			row := &rows[i]
			key := row.Date.In(mskZone).Format("2006/01/02") + "/" + row.Ticker + ".txt"
			file, ok := files[key]
			end := row.Date.Add(time.Duration(row.LastMinute+r.IntervalMinutes) * time.Minute)
			begin := row.Date.Add(time.Duration(row.FirstMinute) * time.Minute)
			if !ok || !trainingTicker(row.Ticker) || row.Date.IsZero() || !forecastDate(row.Date).Equal(row.Date) ||
				row.Examples <= 0 || row.Points != row.Examples+fnetK+1 || row.Points > file.CompleteBars || !trainingDigest(row.ValuesSHA256) ||
				row.FirstMinute < 0 || row.LastMinute+r.IntervalMinutes > 1440 || row.LastMinute != row.FirstMinute+(row.Points-1)*r.IntervalMinutes ||
				begin.Before(file.FirstBegin) || end.After(file.AvailableThrough) {
				return first, last, fmt.Errorf("forecast sample selection not bound to a source")
			}
			if previous != nil && (row.Date.Before(previous.Date) || row.Date.Equal(previous.Date) &&
				(row.Ticker < previous.Ticker || row.Ticker == previous.Ticker && row.FirstMinute <= previous.LastMinute)) {
				return first, last, fmt.Errorf("forecast sample order or overlap invalid")
			}
			if first.IsZero() {
				first = row.Date
			}
			last = row.Date
			count += row.Examples
			previous = row
		}
		if count != expected {
			return first, last, fmt.Errorf("forecast sample count mismatch")
		}
		return first, last, nil
	}
	_, trainLast, err := validate(f.Training, f.TrainingExamples)
	if err != nil {
		return err
	}
	valFirst, _, err := validate(f.Validation, f.ValidationExamples)
	if err != nil {
		return err
	}
	if !valFirst.IsZero() && !valFirst.After(trainLast) || f.Method == "walk_forward_final_refit" && len(f.Validation) > 0 {
		return fmt.Errorf("forecast fit validation is not a later independent date")
	}
	return nil
}

// VerifyForecastFitInputs re-reads an explicit offline raw root and checks exact
// bytes and numerical selections. It does not train, publish or authorize trades.
func VerifyForecastFitInputs(network []byte, rawRoot string) error {
	_, _, err := verifyForecastFitInputs(network, rawRoot)
	return err
}

// VerifyForecastFitReproduction checks the declared data and repeats the
// recorded training algorithm offline. The saved weights must match exactly.
func VerifyForecastFitReproduction(network []byte, rawRoot string) error {
	fit, training, err := verifyForecastFitInputs(network, rawRoot)
	if err != nil {
		return err
	}
	replayed := initializeFnet(fit.AlgorithmSHA256 == legacyForecastAlgorithmHash())
	if err := replayed.trainWithAlgorithm(context.Background(), training, nil, fit.AlgorithmSHA256); err != nil {
		return err
	}
	weights, err := forecastWeightsHash(replayed)
	if err != nil {
		return err
	}
	if weights != fit.WeightsSHA256 {
		return fmt.Errorf("forecast weights differ from the declared training run")
	}
	return nil
}

func verifyForecastFitInputs(network []byte, rawRoot string) (*ForecastFitLineage, []fSeries, error) {
	m, err := parseForecastNetwork(network)
	if err != nil {
		return nil, nil, err
	}
	if m.Fit == nil {
		return nil, nil, fmt.Errorf("forecast fit provenance is unknown")
	}
	f := m.Fit
	days, inputs, err := readForecastInputs(rawRoot, f.Inputs.IntervalMinutes, f.Inputs.From, f.Inputs.Before)
	if err != nil {
		return nil, nil, err
	}
	training := make([]fSeries, len(days))
	for i, day := range days {
		training[i] = fSeries{closes: day.closes, mins: day.mins, date: day.date}
	}
	switch f.Method {
	case "chronological_85_15_dates":
		training, _ = splitForecastSeries(training)
	case automaticForecastFitMethod:
		training, _ = splitForecastReviewSeries(training, f.Inputs.IntervalMinutes)
	}
	actual, err := captureForecastFit(m, f.Method, f.AlgorithmSHA256, inputs, days[:len(training)], days[len(training):])
	if err != nil {
		return nil, nil, err
	}
	want, err := json.Marshal(f)
	if err != nil {
		return nil, nil, err
	}
	got, err := json.Marshal(actual)
	if err != nil {
		return nil, nil, err
	}
	if string(want) != string(got) {
		return nil, nil, fmt.Errorf("forecast fit differs from actual raw inputs or sample selection")
	}
	return f, training, nil
}
