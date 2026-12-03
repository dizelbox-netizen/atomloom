package aistrat

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"hash"
	"math"
	"path"
	"sort"
	"strings"
	"time"
)

const (
	shapeCalMaxEvaluations = 100000
	shapeCalMaxReferences  = 2000000
	shapeCalMaxTargets     = 100000000
)

// ShapeCalibrationFit binds local input bytes, numerical series, actual model
// windows/parameters and raw-error streams. It is neither feed authentication
// nor proof of historical model publication, independent OOS or trading release.
type ShapeCalibrationFit struct {
	Version           string                   `json:"version"`
	AlgorithmSHA256   string                   `json:"algorithmSHA256"`
	Inputs            HistoricalInputReport    `json:"inputs"`
	InputsSHA256      string                   `json:"inputsSHA256"`
	ApplicationShape  ShapeCfg                 `json:"applicationShape"`
	ApplicationSHA256 string                   `json:"applicationSHA256"`
	EvaluationShape   ShapeCfg                 `json:"evaluationShape"`
	IntervalMinutes   int                      `json:"intervalMinutes"`
	EvalDays          int                      `json:"evalDays"`
	BlockDays         int                      `json:"blockDays"`
	ReadDays          int                      `json:"readDays"`
	Series            []shapeCalibrationSeries `json:"series"`
	Blocks            []shapeCalibrationBlock  `json:"blocks"`
	Targets           int                      `json:"targets"`
	AvailableThrough  time.Time                `json:"availableThrough"`
	TableSHA256       string                   `json:"tableSHA256"`
}
type shapeCalibrationSeries struct {
	Ticker       string    `json:"ticker"`
	Date         time.Time `json:"date"`
	FirstMinute  int       `json:"firstMinute"`
	LastMinute   int       `json:"lastMinute"`
	Points       int       `json:"points"`
	ValuesSHA256 string    `json:"valuesSHA256"`
}
type shapeCalibrationEvaluation struct {
	Series           int       `json:"series"`
	Training         []int     `json:"training"`
	TrainingThrough  time.Time `json:"trainingThrough"`
	ParametersSHA256 string    `json:"parametersSHA256"`
	ErrorsSHA256     string    `json:"errorsSHA256"`
	Targets          int       `json:"targets"`
	AvailableThrough time.Time `json:"availableThrough"`
}
type shapeCalibrationTotals struct {
	Ticker string      `json:"ticker"`
	Sum    [24]float64 `json:"sum"`
	Count  [24]int     `json:"count"`
}
type shapeCalibrationBlock struct {
	From        time.Time                    `json:"from"`
	To          time.Time                    `json:"to"`
	Evaluations []shapeCalibrationEvaluation `json:"evaluations"`
	Totals      []shapeCalibrationTotals     `json:"totals"`
}

func shapeCalibrationAlgorithmHash() string {
	raw, _ := json.Marshal(struct {
		Version, SeriesCodec, ErrorCodec                  string
		MinCount, Shrink, PointStep, FromMinute, MinAhead int
	}{"shape-calibration-raw-errors-v1", "forecast-fit-values-v1-le-ieee754", "shape-calibration-errors-v1-le-ieee754", calibMinN, calibShrinkN, swEvalPointStep, swEvalFromMin, swEvalMinAhead})
	return trainingHash(raw)
}
func shapeConfigurationHash(shape ShapeCfg) string {
	raw, err := json.Marshal(shape)
	if err != nil {
		return ""
	}
	return trainingHash(raw)
}
func shapeCalibrationTableHash(c *fCalibStore) string {
	if c == nil {
		return ""
	}
	copy := *c
	copy.Fit = nil
	copy.NetworkFit = nil
	raw, err := json.Marshal(copy)
	if err != nil {
		return ""
	}
	return trainingHash(raw)
}
func shapeParametersHash(sp *shapeProfile) (string, error) {
	item, err := captureParameterShape(sp)
	if err != nil {
		return "", err
	}
	raw, err := json.Marshal(item)
	if err != nil {
		return "", err
	}
	return trainingHash(raw), nil
}
func shapeSeriesKey(ticker string, date time.Time) string {
	return ticker + "\x00" + forecastDate(date).UTC().Format(time.RFC3339)
}
func shapeSeriesThrough(s shapeCalibrationSeries, step int) time.Time {
	return s.Date.Add(time.Duration(s.LastMinute+step) * time.Minute)
}

type shapeCalibrationTrace struct {
	fit         *ShapeCalibrationFit
	index       map[string]int
	pending     []shapeCalibrationEvaluation
	current     *shapeCalibrationEvaluation
	stream      hash.Hash
	references  int
	evaluations int
	err         error
}

func newShapeCalibrationTrace(input shapeHistoryRead, application, evaluation ShapeCfg, evalDays, blockDays, readDays int) (*shapeCalibrationTrace, error) {
	fit := &ShapeCalibrationFit{Version: "shape-calibration-fit-v1", AlgorithmSHA256: shapeCalibrationAlgorithmHash(), Inputs: input.report, InputsSHA256: input.report.ID(), ApplicationShape: application, ApplicationSHA256: shapeConfigurationHash(application), EvaluationShape: evaluation, IntervalMinutes: input.report.IntervalMinutes, EvalDays: evalDays, BlockDays: blockDays, ReadDays: readDays, Series: []shapeCalibrationSeries{}, Blocks: []shapeCalibrationBlock{}}
	t := &shapeCalibrationTrace{fit: fit, index: map[string]int{}, pending: []shapeCalibrationEvaluation{}}
	if len(input.days) > 500000 {
		return nil, fmt.Errorf("shape calibration series budget exceeded")
	}
	for _, day := range input.days {
		d := day.dayL
		if len(d.closes) < 2 || len(d.closes) != len(d.mins) {
			return nil, fmt.Errorf("invalid shape calibration series")
		}
		key := shapeSeriesKey(day.ticker, d.date)
		if _, ok := t.index[key]; ok {
			return nil, fmt.Errorf("duplicate shape calibration day")
		}
		t.index[key] = len(fit.Series)
		numeric := wfDay{ticker: day.ticker, date: d.date, closes: d.closes, mins: d.mins}
		fit.Series = append(fit.Series, shapeCalibrationSeries{day.ticker, forecastDate(d.date).UTC(), d.mins[0], d.mins[len(d.mins)-1], len(d.closes), forecastValuesHash(numeric, len(d.closes))})
	}
	if len(input.report.Artifact()) > trainingMaxBytes/2 {
		return nil, fmt.Errorf("shape calibration receipt exceeds input byte budget")
	}
	for _, file := range input.report.Files {
		if file.AvailableThrough.After(fit.AvailableThrough) {
			fit.AvailableThrough = file.AvailableThrough.UTC()
		}
	}
	return t, nil
}
func (t *shapeCalibrationTrace) begin(ticker string, d dayL, training []dayL, sp *shapeProfile) error {
	if t.err != nil {
		return t.err
	}
	if t.evaluations >= shapeCalMaxEvaluations || t.references > shapeCalMaxReferences-len(training) {
		return fmt.Errorf("shape calibration trace budget exceeded")
	}
	series, ok := t.index[shapeSeriesKey(ticker, d.date)]
	if !ok {
		return fmt.Errorf("shape calibration observation is unbound")
	}
	model, err := shapeParametersHash(sp)
	if err != nil {
		return err
	}
	e := &shapeCalibrationEvaluation{Series: series, Training: []int{}, ParametersSHA256: model}
	for _, day := range training {
		index, ok := t.index[shapeSeriesKey(ticker, day.date)]
		if !ok {
			return fmt.Errorf("shape calibration training day is unbound")
		}
		e.Training = append(e.Training, index)
		if through := shapeSeriesThrough(t.fit.Series[index], t.fit.IntervalMinutes); through.After(e.TrainingThrough) {
			e.TrainingThrough = through
		}
	}
	t.references += len(training)
	t.current = e
	t.stream = sha256.New()
	t.stream.Write([]byte("shape-calibration-errors-v1\x00"))
	t.stream.Write([]byte(ticker))
	t.stream.Write([]byte{0})
	var b [8]byte
	binary.LittleEndian.PutUint64(b[:], uint64(forecastDate(d.date).Unix()))
	t.stream.Write(b[:])
	return nil
}
func (t *shapeCalibrationTrace) observe(anchor, target int, predicted, actual, errValue float64) {
	if t == nil || t.err != nil {
		return
	}
	if t.current == nil || !coreFinite(predicted) || !coreFinite(actual) || !coreFinite(errValue) || predicted <= 0 || actual <= 0 || target <= anchor {
		t.err = fmt.Errorf("invalid shape calibration error observation")
		return
	}
	if t.fit.Targets >= shapeCalMaxTargets {
		t.err = fmt.Errorf("shape calibration target budget exceeded")
		return
	}
	var b [8]byte
	for _, value := range []uint64{uint64(anchor), uint64(target), math.Float64bits(predicted), math.Float64bits(actual), math.Float64bits(errValue)} {
		binary.LittleEndian.PutUint64(b[:], value)
		t.stream.Write(b[:])
	}
	t.current.Targets++
	t.fit.Targets++
	through := t.fit.Series[t.current.Series].Date.Add(time.Duration(target+t.fit.IntervalMinutes) * time.Minute)
	if through.After(t.current.AvailableThrough) {
		t.current.AvailableThrough = through
	}
}
func (t *shapeCalibrationTrace) end() error {
	if t.err != nil {
		return t.err
	}
	if t.current == nil {
		return fmt.Errorf("shape calibration trace has no model")
	}
	if t.current.Targets > 0 {
		t.evaluations++
		t.current.ErrorsSHA256 = hex.EncodeToString(t.stream.Sum(nil))
		t.pending = append(t.pending, *t.current)
	}
	t.current = nil
	t.stream = nil
	return nil
}
func (t *shapeCalibrationTrace) block(from, to time.Time, sums map[string]*[24]float64, counts map[string]*[24]int) {
	if t.err != nil {
		return
	}
	if len(t.pending) == 0 {
		return
	}
	b := shapeCalibrationBlock{From: forecastDate(from).UTC(), To: forecastDate(to).UTC(), Evaluations: t.pending, Totals: []shapeCalibrationTotals{}}
	keys := make([]string, 0, len(sums))
	for key := range sums {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		if sums[key] == nil || counts[key] == nil {
			t.err = fmt.Errorf("incomplete shape calibration aggregate")
			return
		}
		b.Totals = append(b.Totals, shapeCalibrationTotals{key, *sums[key], *counts[key]})
	}
	t.fit.Blocks = append(t.fit.Blocks, b)
	t.pending = []shapeCalibrationEvaluation{}
}
func (t *shapeCalibrationTrace) finish(c *fCalibStore) error {
	if t.err != nil {
		return t.err
	}
	if t.current != nil || len(t.pending) > 0 {
		return fmt.Errorf("shape calibration trace not finalized")
	}
	t.fit.TableSHA256 = shapeCalibrationTableHash(c)
	c.Fit = t.fit
	if err := t.fit.validate(c); err != nil {
		return err
	}
	raw, err := json.Marshal(c)
	if err != nil || len(raw) > trainingMaxBytes {
		return fmt.Errorf("shape calibration object exceeds byte budget")
	}
	return nil
}

func shapeCalibrationTotalsTable(blocks []shapeCalibrationBlock, step int) (*fCalibStore, error) {
	sums := map[string]*[24]float64{}
	counts := map[string]*[24]int{}
	var allSum [24]float64
	var allCount [24]int
	for _, b := range blocks {
		for _, t := range b.Totals {
			if sums[t.Ticker] == nil {
				sums[t.Ticker] = &[24]float64{}
				counts[t.Ticker] = &[24]int{}
			}
			for h := 0; h < 24; h++ {
				sums[t.Ticker][h] += t.Sum[h]
				counts[t.Ticker][h] += t.Count[h]
				allSum[h] += t.Sum[h]
				allCount[h] += t.Count[h]
			}
		}
	}
	c := &fCalibStore{Basis: calibrationBasisShape, Step: step, Per: map[string][24]float64{}}
	for ticker, sum := range sums {
		var per [24]float64
		for h := 0; h < 24; h++ {
			if allCount[h] >= calibMinN {
				per[h] += allSum[h] / float64(allCount[h])
			}
			if n := counts[ticker][h]; n >= calibMinN {
				m := sum[h] / float64(n)
				g := 0.0
				if allCount[h] >= calibMinN {
					g = allSum[h] / float64(allCount[h])
				}
				per[h] += (m - g) * (float64(n) / float64(n+calibShrinkN))
			}
		}
		if !finiteVector(per[:], 24, false) {
			return nil, fmt.Errorf("nonfinite shape calibration aggregate")
		}
		c.Per[ticker] = per
	}
	return c, nil
}

func (f *ShapeCalibrationFit) validate(c *fCalibStore) error {
	if f == nil {
		return nil
	}
	if c == nil || c.Basis != calibrationBasisShape || f.Version != "shape-calibration-fit-v1" || f.AlgorithmSHA256 != shapeCalibrationAlgorithmHash() || f.IntervalMinutes != c.Step || f.IntervalMinutes <= 0 || f.IntervalMinutes > 1440 || 1440%f.IntervalMinutes != 0 || f.InputsSHA256 != f.Inputs.ID() || !trainingDigest(f.InputsSHA256) || f.TableSHA256 != shapeCalibrationTableHash(c) || f.ApplicationSHA256 != shapeConfigurationHash(f.ApplicationShape) || !trainingDigest(f.ApplicationSHA256) {
		return fmt.Errorf("invalid shape calibration identity")
	}
	expectedEval := f.ApplicationShape
	expectedEval.VolScale = 0
	got, _ := json.Marshal(f.EvaluationShape)
	want, _ := json.Marshal(expectedEval)
	window, err := shapeHistoryWindow(shapeProfileDays(f.ApplicationShape.Days))
	if err != nil || f.EvalDays <= 0 || f.EvalDays > 1000000 || f.BlockDays <= 0 || f.BlockDays > 1000000 || f.EvalDays > int(^uint(0)>>1)-window || f.ReadDays != f.EvalDays+window || !bytes.Equal(got, want) {
		return fmt.Errorf("invalid shape calibration evaluation configuration")
	}
	r := f.Inputs
	if r.Schema != "historical-inputs-v1" || r.Scope != "raw_file_read_receipts" || r.IntervalMinutes != c.Step || r.Before.IsZero() || !forecastDate(r.Before).Equal(r.Before) || !r.From.Equal(r.Before.AddDate(0, 0, -f.ReadDays)) || len(r.Files) == 0 || len(r.Files) > 500000 {
		return fmt.Errorf("invalid shape calibration input window")
	}
	files := map[string]HistoricalFileReceipt{}
	var through time.Time
	for i, file := range r.Files {
		ticker := strings.TrimSuffix(path.Base(file.Path), ".txt")
		if !trainingKey(file.Path) || !trainingTicker(ticker) || path.Ext(file.Path) != ".txt" || !trainingDigest(file.SHA256) || !forecastDate(file.Date).Equal(file.Date) || file.Date.Before(r.From) || !file.Date.Before(r.Before) || path.Dir(file.Path) != file.Date.In(mskZone).Format("2006/01/02") || i > 0 && r.Files[i-1].Path >= file.Path || file.Rows < 0 || file.CompleteBars < 0 || file.CompleteBars > file.Rows || file.IncompleteBuckets < 0 || file.FormingOrFuture < 0 || file.Segments < 0 {
			return fmt.Errorf("invalid shape calibration source receipt")
		}
		if file.Rows > 0 && (file.SourceMinutes <= 0 || file.SourceMinutes > c.Step || c.Step%file.SourceMinutes != 0) {
			return fmt.Errorf("invalid shape calibration source interval")
		}
		if file.CompleteBars > 0 && (file.Segments <= 0 || file.Segments > file.CompleteBars || file.FirstBegin.Before(file.Date) || file.AvailableThrough.After(file.Date.AddDate(0, 0, 1)) || !file.AvailableThrough.After(file.FirstBegin)) || file.CompleteBars == 0 && (!file.FirstBegin.IsZero() || !file.AvailableThrough.IsZero() || file.Segments != 0) {
			return fmt.Errorf("invalid shape calibration source coverage")
		}
		files[file.Path] = file
		if file.AvailableThrough.After(through) {
			through = file.AvailableThrough
		}
	}
	if f.AvailableThrough.IsZero() || !f.AvailableThrough.Equal(through) || f.Series == nil || len(f.Series) == 0 || len(f.Series) > 500000 || f.Blocks == nil || len(f.Blocks) == 0 || len(f.Blocks) > shapeCalMaxEvaluations {
		return fmt.Errorf("invalid shape calibration availability or registry")
	}
	byTicker := map[string][]int{}
	for i, s := range f.Series {
		key := s.Date.In(mskZone).Format("2006/01/02") + "/" + s.Ticker + ".txt"
		file, ok := files[key]
		if !ok || !trainingTicker(s.Ticker) || !forecastDate(s.Date).Equal(s.Date) || s.Points < 2 || s.Points != file.CompleteBars || file.Segments != 1 || file.IncompleteBuckets != 0 || file.FormingOrFuture != 0 || s.FirstMinute < 0 || s.FirstMinute%c.Step != 0 || s.LastMinute != s.FirstMinute+(s.Points-1)*c.Step || s.LastMinute+c.Step > 1440 || !trainingDigest(s.ValuesSHA256) || !s.Date.Add(time.Duration(s.FirstMinute)*time.Minute).Equal(file.FirstBegin) || !shapeSeriesThrough(s, c.Step).Equal(file.AvailableThrough) {
			return fmt.Errorf("invalid shape calibration numerical series")
		}
		if i > 0 {
			p := f.Series[i-1]
			if s.Date.Before(p.Date) || s.Date.Equal(p.Date) && s.Ticker <= p.Ticker {
				return fmt.Errorf("shape calibration series order invalid")
			}
		}
		byTicker[s.Ticker] = append(byTicker[s.Ticker], i)
	}
	evaluations, references, targets := 0, 0, 0
	seen := map[int]bool{}
	var previousBlockEnd time.Time
	for _, b := range f.Blocks {
		if b.From.IsZero() || !forecastDate(b.From).Equal(b.From) || !forecastDate(b.To).Equal(b.To) || b.To.Before(b.From) || !b.To.Before(b.From.AddDate(0, 0, f.BlockDays)) || !previousBlockEnd.IsZero() && !b.From.After(previousBlockEnd) || b.From.Before(r.Before.AddDate(0, 0, -f.EvalDays)) || !b.To.Before(r.Before) || len(b.Evaluations) == 0 || b.Evaluations == nil || b.Totals == nil {
			return fmt.Errorf("invalid shape calibration block")
		}
		previousBlockEnd = b.To
		blockTargets := 0
		perTicker := map[string]int{}
		previousSeries := -1
		for _, e := range b.Evaluations {
			evaluations++
			if evaluations > shapeCalMaxEvaluations || e.Series < 0 || e.Series >= len(f.Series) || e.Series <= previousSeries || seen[e.Series] || !trainingDigest(e.ParametersSHA256) || !trainingDigest(e.ErrorsSHA256) || e.Targets <= 0 || e.Targets > shapeCalMaxTargets-targets || e.Training == nil {
				return fmt.Errorf("invalid shape calibration model/error receipt")
			}
			previousSeries = e.Series
			seen[e.Series] = true
			s := f.Series[e.Series]
			if s.Date.Before(b.From) || s.Date.After(b.To) || !e.AvailableThrough.After(s.Date) || e.AvailableThrough.After(shapeSeriesThrough(s, c.Step)) {
				return fmt.Errorf("invalid calibration target availability")
			}
			indices := byTicker[s.Ticker]
			end := sort.Search(len(indices), func(j int) bool { return !f.Series[indices[j]].Date.Before(s.Date) })
			cut := s.Date.AddDate(0, 0, -window)
			start := sort.Search(end, func(j int) bool { return !f.Series[indices[j]].Date.Before(cut) })
			maxDays := shapeProfileDays(f.ApplicationShape.Days)
			if end-start > maxDays {
				start = end - maxDays
			}
			expected := indices[start:end]
			if len(expected) != len(e.Training) || references > shapeCalMaxReferences-len(e.Training) {
				return fmt.Errorf("shape calibration training window mismatch")
			}
			var trainingThrough time.Time
			for j, id := range e.Training {
				if id != expected[j] {
					return fmt.Errorf("shape calibration training selection mismatch")
				}
				if t := shapeSeriesThrough(f.Series[id], c.Step); t.After(trainingThrough) {
					trainingThrough = t
				}
			}
			if !trainingThrough.Equal(e.TrainingThrough) || trainingThrough.After(s.Date) {
				return fmt.Errorf("shape calibration model trained on future inputs")
			}
			references += len(e.Training)
			targets += e.Targets
			blockTargets += e.Targets
			perTicker[s.Ticker] += e.Targets
		}
		counted := 0
		if len(b.Totals) != len(perTicker) {
			return fmt.Errorf("shape calibration aggregate ticker set mismatch")
		}
		for i, t := range b.Totals {
			if !trainingTicker(t.Ticker) || i > 0 && b.Totals[i-1].Ticker >= t.Ticker || !finiteVector(t.Sum[:], 24, false) {
				return fmt.Errorf("invalid shape calibration block aggregate")
			}
			countedTicker := 0
			expectedTicker, ok := perTicker[t.Ticker]
			if !ok {
				return fmt.Errorf("shape calibration aggregate ticker is unbound")
			}
			for h, n := range t.Count {
				if n < 0 || n > expectedTicker-countedTicker || n == 0 && t.Sum[h] != 0 {
					return fmt.Errorf("invalid shape calibration aggregate count")
				}
				counted += n
				countedTicker += n
			}
			if countedTicker != expectedTicker {
				return fmt.Errorf("shape calibration aggregate ticker count mismatch")
			}
		}
		if counted != blockTargets {
			return fmt.Errorf("shape calibration aggregate differs from observations")
		}
	}
	if targets != f.Targets || targets <= 0 {
		return fmt.Errorf("shape calibration target count mismatch")
	}
	expectedTable, err := shapeCalibrationTotalsTable(f.Blocks, c.Step)
	if err != nil || shapeCalibrationTableHash(expectedTable) != f.TableSHA256 {
		return fmt.Errorf("shape calibration table differs from block aggregates")
	}
	return nil
}

// The fixed-size arrays in nested receipts need an explicit wire length check.
func shapeCalibrationWire(raw []byte) error {
	var wire struct {
		Fit *struct {
			Blocks []struct {
				Totals []struct {
					Sum   []float64 `json:"sum"`
					Count []int     `json:"count"`
				} `json:"totals"`
			} `json:"blocks"`
		} `json:"fit"`
	}
	if json.Unmarshal(raw, &wire) != nil {
		return fmt.Errorf("invalid shape calibration receipt wire")
	}
	if wire.Fit != nil {
		for _, b := range wire.Fit.Blocks {
			for _, t := range b.Totals {
				if len(t.Sum) != 24 || len(t.Count) != 24 {
					return fmt.Errorf("invalid shape calibration aggregate dimensions")
				}
			}
		}
	}
	return nil
}

// VerifyShapeCalibrationInputs is an offline deterministic reconstruction. It
// re-reads the exact source window and re-runs the recorded profile/path/error
// computation, with no broker, publication, mutable checkpoint or output files.
// It is not an independent implementation or an economic validation.
func VerifyShapeCalibrationInputs(calibration []byte, rawRoot string) error {
	var header struct {
		Step int `json:"step"`
	}
	if json.Unmarshal(calibration, &header) != nil {
		return fmt.Errorf("invalid calibration artifact")
	}
	c, err := parseForecastCalibration(calibration, header.Step)
	if err != nil {
		return err
	}
	if c.Fit == nil {
		return fmt.Errorf("shape calibration provenance is unknown")
	}
	f := c.Fit
	input, err := readShapeDays(rawRoot, f.IntervalMinutes, f.ReadDays, f.Inputs.Before)
	if err != nil {
		return err
	}
	if input.report.ID() != f.InputsSHA256 {
		return fmt.Errorf("shape calibration raw input version differs")
	}
	input = shapeHistoryRead{} // release duplicate input arrays before reconstruction
	view := &AIStrategy{cfg: Config{AnalysisIntervalMin: f.IntervalMinutes, Shape: f.ApplicationShape}}
	_, actual, err := view.shapeCalibrationCandidate(rawRoot, f.EvalDays, f.BlockDays, f.Inputs.Before)
	if err != nil {
		return err
	}
	want, _ := json.Marshal(c)
	got, _ := json.Marshal(actual)
	if !bytes.Equal(want, got) {
		return fmt.Errorf("shape calibration reconstruction differs from declared inputs/models/errors")
	}
	return nil
}

func cloneShapeCalibrationFit(f *ShapeCalibrationFit) *ShapeCalibrationFit {
	if f == nil {
		return nil
	}
	c := *f
	c.Inputs.Files = append([]HistoricalFileReceipt{}, f.Inputs.Files...)
	c.ApplicationShape = (Config{Shape: f.ApplicationShape}).Clone().Shape
	c.EvaluationShape = (Config{Shape: f.EvaluationShape}).Clone().Shape
	c.Series = append([]shapeCalibrationSeries{}, f.Series...)
	c.Blocks = make([]shapeCalibrationBlock, len(f.Blocks))
	for i, b := range f.Blocks {
		c.Blocks[i] = b
		c.Blocks[i].Totals = append([]shapeCalibrationTotals{}, b.Totals...)
		c.Blocks[i].Evaluations = make([]shapeCalibrationEvaluation, len(b.Evaluations))
		for j, e := range b.Evaluations {
			c.Blocks[i].Evaluations[j] = e
			c.Blocks[i].Evaluations[j].Training = append([]int{}, e.Training...)
		}
	}
	return &c
}
