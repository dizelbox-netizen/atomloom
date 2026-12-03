package aistrat

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"hash"
	"math"
	"sort"
	"time"
)

// NetworkCalibrationFit binds local source bytes, the actual rolling models,
// their one-step errors and the final refit. It grants no trading authority.
// The final model is retained explicitly so this receipt is inspectable without
// substituting the currently installed network or a mutable checkpoint.
type NetworkCalibrationFit struct {
	Version          string                    `json:"version"`
	AlgorithmSHA256  string                    `json:"algorithmSHA256"`
	Days             int                       `json:"days"`
	WarmupDays       int                       `json:"warmupDays"`
	RetrainWindow    int                       `json:"retrainWindow"`
	BlockDays        int                       `json:"blockDays"`
	FinalModel       *fnet                     `json:"finalModel"`
	Blocks           []networkCalibrationBlock `json:"blocks"`
	Targets          int                       `json:"targets"`
	AvailableThrough time.Time                 `json:"availableThrough"`
	TableSHA256      string                    `json:"tableSHA256"`
}

type networkCalibrationBlock struct {
	From             time.Time                `json:"from"`
	To               time.Time                `json:"to"`
	Training         []forecastFitSeries      `json:"training"`
	TrainingThrough  time.Time                `json:"trainingThrough"`
	WeightsSHA256    string                   `json:"weightsSHA256"`
	Model            *fnet                    `json:"model"`
	Evaluation       []forecastFitSeries      `json:"evaluation"`
	ErrorsSHA256     string                   `json:"errorsSHA256"`
	Targets          int                      `json:"targets"`
	AvailableThrough time.Time                `json:"availableThrough"`
	Totals           []shapeCalibrationTotals `json:"totals"`
}

func networkCalibrationAlgorithmHashFor(forecastAlgorithm string) string {
	raw, _ := json.Marshal(struct {
		Version, NetworkAlgorithm, ErrorCodec string
		MinimumWarmupSeries, MinCount         int
	}{"network-calibration-raw-one-step-v1", forecastAlgorithm, "network-calibration-errors-v1-le-ieee754", 30, calibMinN})
	return trainingHash(raw)
}

type networkCalibrationTrace struct {
	fit        *NetworkCalibrationFit
	algorithm  string
	current    *networkCalibrationBlock
	stream     hash.Hash
	references int
	step       int
	err        error
}

func newNetworkCalibrationTrace(days, warmup, window, block int, forecastAlgorithm string) *networkCalibrationTrace {
	return &networkCalibrationTrace{algorithm: forecastAlgorithm, fit: &NetworkCalibrationFit{Version: "network-calibration-fit-v1",
		AlgorithmSHA256: networkCalibrationAlgorithmHashFor(forecastAlgorithm), Days: days, WarmupDays: warmup,
		RetrainWindow: window, BlockDays: block, Blocks: []networkCalibrationBlock{}}}
}

func (t *networkCalibrationTrace) begin(m *fnet, train, evaluation []wfDay, step int) error {
	if t.current != nil || len(t.fit.Blocks) >= 4096 {
		return fmt.Errorf("network calibration block budget exceeded or unclosed block")
	}
	training, _, err := forecastSelectionForAlgorithm(train, step, fnetSampleCap, t.algorithm)
	if err != nil {
		return err
	}
	selected, _, err := forecastSelection(evaluation, step, 0)
	if err != nil {
		return err
	}
	if len(selected) == 0 || len(training) == 0 || len(training)+len(selected) > shapeCalMaxReferences-t.references {
		return fmt.Errorf("network calibration reference budget exceeded or empty selection")
	}
	weights, err := forecastWeightsHash(m)
	if err != nil {
		return err
	}
	t.references += len(training) + len(selected)
	t.step = step
	b := &networkCalibrationBlock{From: forecastDate(evaluation[0].date).UTC(), To: forecastDate(evaluation[len(evaluation)-1].date).UTC(),
		Training: training, WeightsSHA256: weights, Evaluation: selected, Totals: []shapeCalibrationTotals{}}
	b.Model = cloneCalibrationNetwork(m)
	for _, s := range training {
		if end := s.Date.Add(time.Duration(s.LastMinute+step) * time.Minute); end.After(b.TrainingThrough) {
			b.TrainingThrough = end
		}
	}
	t.current, t.stream = b, sha256.New()
	t.stream.Write([]byte("network-calibration-errors-v1\x00"))
	return nil
}

func (t *networkCalibrationTrace) observe(d wfDay, i, step int, predicted, target, errValue float64) {
	if t.err != nil {
		return
	}
	if t.current == nil || t.fit.Targets >= shapeCalMaxTargets || !coreFinite(predicted) || !coreFinite(target) || !coreFinite(errValue) {
		t.err = fmt.Errorf("invalid network calibration observation or target budget exceeded")
		return
	}
	var b [8]byte
	binary.LittleEndian.PutUint64(b[:], uint64(len(d.ticker)))
	t.stream.Write(b[:])
	t.stream.Write([]byte(d.ticker))
	for _, value := range []uint64{uint64(forecastDate(d.date).Unix()), uint64(d.mins[i]), uint64(d.mins[i+1]), math.Float64bits(predicted), math.Float64bits(target), math.Float64bits(errValue)} {
		binary.LittleEndian.PutUint64(b[:], value)
		t.stream.Write(b[:])
	}
	t.current.Targets++
	t.fit.Targets++
	through := forecastDate(d.date).Add(time.Duration(d.mins[i+1]+step) * time.Minute)
	if through.After(t.current.AvailableThrough) {
		t.current.AvailableThrough = through.UTC()
	}
}

func (t *networkCalibrationTrace) end(acc *wfAcc) error {
	if t.err != nil {
		return t.err
	}
	if t.current == nil || t.current.Targets != acc.n || acc.n == 0 {
		return fmt.Errorf("network calibration block has no actual observations")
	}
	keys := make([]string, 0, len(acc.calSum))
	for ticker := range acc.calSum {
		keys = append(keys, ticker)
	}
	sort.Strings(keys)
	for _, ticker := range keys {
		if acc.calSum[ticker] == nil || acc.calCnt[ticker] == nil {
			return fmt.Errorf("network calibration aggregate incomplete")
		}
		t.current.Totals = append(t.current.Totals, shapeCalibrationTotals{ticker, *acc.calSum[ticker], *acc.calCnt[ticker]})
	}
	t.current.ErrorsSHA256 = hex.EncodeToString(t.stream.Sum(nil))
	t.fit.Blocks = append(t.fit.Blocks, *t.current)
	t.current, t.stream = nil, nil
	return nil
}

func (t *networkCalibrationTrace) finish(model *fnet, c *fCalibStore) error {
	if t.err != nil {
		return t.err
	}
	if t.current != nil || model == nil || model.Fit == nil {
		return fmt.Errorf("network calibration trace incomplete")
	}
	t.fit.FinalModel = model
	t.fit.AvailableThrough = model.Fit.AvailableThrough
	t.fit.TableSHA256 = shapeCalibrationTableHash(c)
	c.NetworkFit = t.fit
	if err := t.fit.validate(c); err != nil {
		return err
	}
	raw, err := json.Marshal(c)
	if err != nil || len(raw) > trainingMaxBytes {
		return fmt.Errorf("network calibration exceeds artifact byte budget")
	}
	return nil
}

func (f *NetworkCalibrationFit) validate(c *fCalibStore) error {
	if f == nil {
		return nil
	}
	if c == nil || c.Step <= 0 || c.Step > 1440 || 1440%c.Step != 0 || c.Fit != nil || c.Basis != calibrationBasisNetwork || f.Version != "network-calibration-fit-v1" ||
		f.FinalModel == nil || f.FinalModel.Fit == nil || f.FinalModel.Fit.Method != "walk_forward_final_refit" ||
		f.AlgorithmSHA256 != networkCalibrationAlgorithmHashFor(f.FinalModel.Fit.AlgorithmSHA256) ||
		f.Days <= 0 || f.Days > 1000000 || f.WarmupDays <= 0 || f.WarmupDays > 1000000 || f.RetrainWindow < f.WarmupDays || f.RetrainWindow > 1000000 || f.BlockDays <= 0 || f.BlockDays > 1000000 ||
		len(f.Blocks) == 0 || len(f.Blocks) > 4096 || f.Blocks == nil || f.TableSHA256 != shapeCalibrationTableHash(c) {
		return fmt.Errorf("invalid network calibration identity or configuration")
	}
	if err := f.FinalModel.Fit.validate(f.FinalModel); err != nil {
		return err
	}
	inputs := f.FinalModel.Fit.Inputs
	if inputs.IntervalMinutes != c.Step || !inputs.From.Equal(inputs.Before.AddDate(0, 0, -f.Days)) || !f.AvailableThrough.Equal(f.FinalModel.Fit.AvailableThrough) {
		return fmt.Errorf("network calibration source window or availability differs")
	}
	files := map[string]HistoricalFileReceipt{}
	for _, v := range inputs.Files {
		files[v.Path] = v
	}
	references, targets := 0, 0
	sums, counts := map[string]*[24]float64{}, map[string]*[24]int{}
	var previous time.Time
	for _, block := range f.Blocks {
		weights, weightErr := forecastWeightsHash(block.Model)
		if !forecastDate(block.From).Equal(block.From) || !forecastDate(block.To).Equal(block.To) || block.From.Before(inputs.From) || !block.To.Before(inputs.Before) ||
			block.To.Before(block.From) || !block.To.Before(block.From.AddDate(0, 0, f.BlockDays)) || !previous.IsZero() && !block.From.After(previous) ||
			block.Model == nil || block.Model.Fit != nil || weightErr != nil || weights != block.WeightsSHA256 || !trainingDigest(block.WeightsSHA256) || !trainingDigest(block.ErrorsSHA256) || block.Totals == nil {
			return fmt.Errorf("invalid network calibration block")
		}
		previous = block.To
		validateSelection := func(rows []forecastFitSeries, limit int) (int, time.Time, error) {
			if rows == nil || len(rows) == 0 || len(rows) > shapeCalMaxReferences-references {
				return 0, time.Time{}, fmt.Errorf("network calibration selection absent or too large")
			}
			references += len(rows)
			n := 0
			var through time.Time
			for i, row := range rows {
				file, ok := files[row.Date.In(mskZone).Format("2006/01/02")+"/"+row.Ticker+".txt"]
				end := row.Date.Add(time.Duration(row.LastMinute+c.Step) * time.Minute)
				if !ok || !trainingTicker(row.Ticker) || !forecastDate(row.Date).Equal(row.Date) || !trainingDigest(row.ValuesSHA256) ||
					row.Examples <= 0 || row.Examples > shapeCalMaxTargets-n || row.Points != row.Examples+fnetK+1 || row.Points > file.CompleteBars || row.FirstMinute < 0 ||
					row.FirstMinute%c.Step != 0 || row.LastMinute != row.FirstMinute+(row.Points-1)*c.Step || row.LastMinute+c.Step > 1440 ||
					row.Date.Add(time.Duration(row.FirstMinute)*time.Minute).Before(file.FirstBegin) || end.After(file.AvailableThrough) {
					return 0, through, fmt.Errorf("network calibration selection is not bound to input")
				}
				if i > 0 {
					prev := rows[i-1]
					if row.Date.Before(prev.Date) || row.Date.Equal(prev.Date) && (row.Ticker < prev.Ticker || row.Ticker == prev.Ticker && row.FirstMinute <= prev.LastMinute) {
						return 0, through, fmt.Errorf("network calibration selection order or overlap invalid")
					}
				}
				n += row.Examples
				if end.After(through) {
					through = end
				}
			}
			if limit > 0 && n > limit {
				return 0, through, fmt.Errorf("network training sample budget exceeded")
			}
			return n, through, nil
		}
		_, trainedThrough, err := validateSelection(block.Training, fnetSampleCap)
		if err != nil {
			return err
		}
		n, evalThrough, err := validateSelection(block.Evaluation, 0)
		if err != nil {
			return err
		}
		if !trainedThrough.Equal(block.TrainingThrough) || trainedThrough.After(block.From) || !evalThrough.Equal(block.AvailableThrough) || evalThrough.After(f.AvailableThrough) ||
			!block.Evaluation[0].Date.Equal(block.From) || !block.Evaluation[len(block.Evaluation)-1].Date.Equal(block.To) || n != block.Targets || n > shapeCalMaxTargets-targets {
			return fmt.Errorf("network calibration timing or target count differs")
		}
		for _, row := range block.Training {
			if !row.Date.Before(block.From) {
				return fmt.Errorf("network calibration model uses future targets")
			}
		}
		perTicker := map[string]int{}
		for _, row := range block.Evaluation {
			if row.Date.Before(block.From) || row.Date.After(block.To) {
				return fmt.Errorf("network evaluation outside block")
			}
			perTicker[row.Ticker] += row.Examples
		}
		if len(perTicker) != len(block.Totals) {
			return fmt.Errorf("network calibration aggregate ticker set differs")
		}
		for i, total := range block.Totals {
			if i > 0 && block.Totals[i-1].Ticker >= total.Ticker || !finiteVector(total.Sum[:], 24, false) {
				return fmt.Errorf("network calibration aggregate order or values invalid")
			}
			expected, ok := perTicker[total.Ticker]
			if !ok {
				return fmt.Errorf("network calibration aggregate ticker unbound")
			}
			if sums[total.Ticker] == nil {
				sums[total.Ticker], counts[total.Ticker] = &[24]float64{}, &[24]int{}
			}
			counted := 0
			for h, n := range total.Count {
				if n < 0 || n > expected-counted || n == 0 && total.Sum[h] != 0 {
					return fmt.Errorf("network calibration aggregate count invalid")
				}
				counted += n
				sums[total.Ticker][h] += total.Sum[h]
				counts[total.Ticker][h] += n
			}
			if counted != expected {
				return fmt.Errorf("network calibration aggregate count differs")
			}
		}
		targets += n
	}
	if targets <= 0 || targets != f.Targets || len(c.Per) != len(sums) {
		return fmt.Errorf("network calibration totals differ")
	}
	for ticker, sum := range sums {
		actual, ok := c.Per[ticker]
		if !ok {
			return fmt.Errorf("network calibration ticker absent")
		}
		for h, n := range counts[ticker] {
			expected := 0.
			if n >= calibMinN {
				expected = sum[h] / float64(n)
			}
			if actual[h] != expected {
				return fmt.Errorf("network calibration table differs from raw aggregates")
			}
		}
	}
	return nil
}

func checkNetworkCalibrationPair(m *fnet, c *fCalibStore) error {
	if c == nil || c.NetworkFit == nil {
		return nil
	}
	if m == nil || c.NetworkFit.FinalModel == nil || c.NetworkFit.FinalModel.Fit == nil {
		return fmt.Errorf("network calibration model missing")
	}
	expected := c.NetworkFit.FinalModel
	// Fixed arrays allow an exact comparison at the forecast preflight without
	// allocating and hashing tens of kilobytes for every ticker/cache read.
	if m.W1 != expected.W1 || m.B1 != expected.B1 || m.W2 != expected.W2 || m.B2 != expected.B2 {
		return fmt.Errorf("network calibration belongs to a different model")
	}
	return nil
}

func networkCalibrationWire(raw []byte) error {
	var wire struct {
		NetworkFit *struct {
			FinalModel json.RawMessage `json:"finalModel"`
			Blocks     []struct {
				Model  json.RawMessage `json:"model"`
				Totals []struct {
					Sum   []float64 `json:"sum"`
					Count []int     `json:"count"`
				} `json:"totals"`
			} `json:"blocks"`
		} `json:"networkFit"`
	}
	if json.Unmarshal(raw, &wire) != nil {
		return fmt.Errorf("invalid network calibration wire")
	}
	if wire.NetworkFit == nil {
		return nil
	}
	if _, err := parseForecastNetwork(wire.NetworkFit.FinalModel); err != nil {
		return err
	}
	for _, b := range wire.NetworkFit.Blocks {
		if _, err := parseForecastNetwork(b.Model); err != nil {
			return err
		}
		for _, t := range b.Totals {
			if len(t.Sum) != 24 || len(t.Count) != 24 {
				return fmt.Errorf("invalid network calibration aggregate dimensions")
			}
		}
	}
	return nil
}

// VerifyNetworkCalibrationInputs reconstructs rolling training and raw errors
// using the declared local bytes. It neither writes nor authenticates the feed.
func VerifyNetworkCalibrationInputs(raw []byte, rawRoot string) error {
	var header struct {
		Step int `json:"step"`
	}
	if json.Unmarshal(raw, &header) != nil {
		return fmt.Errorf("invalid network calibration artifact")
	}
	c, err := parseForecastCalibration(raw, header.Step)
	if err != nil {
		return err
	}
	if c.NetworkFit == nil {
		return fmt.Errorf("network calibration provenance is unknown")
	}
	f := c.NetworkFit
	_, inputs, err := readForecastInputs(rawRoot, header.Step, f.FinalModel.Fit.Inputs.From, f.FinalModel.Fit.Inputs.Before)
	if err != nil {
		return err
	}
	if inputs.ID() != f.FinalModel.Fit.InputsSHA256 {
		return fmt.Errorf("network calibration raw input version differs")
	}
	view := &AIStrategy{cfg: Config{AnalysisIntervalMin: header.Step}}
	fit := f.FinalModel.Fit
	_, _, actual, err := view.networkCalibrationCandidateForAlgorithm(context.Background(), rawRoot,
		f.Days, f.WarmupDays, f.RetrainWindow, f.BlockDays, fit.Inputs.Before, fit.AlgorithmSHA256)
	if err != nil {
		return err
	}
	want, _ := json.Marshal(c)
	got, _ := json.Marshal(actual)
	if !bytes.Equal(want, got) {
		return fmt.Errorf("network calibration reconstruction differs from inputs/models/errors")
	}
	return nil
}

func cloneNetworkCalibrationFit(f *NetworkCalibrationFit) *NetworkCalibrationFit {
	if f == nil {
		return nil
	}
	out := *f
	out.FinalModel = cloneCalibrationNetwork(f.FinalModel)
	out.Blocks = make([]networkCalibrationBlock, len(f.Blocks))
	for i, b := range f.Blocks {
		out.Blocks[i] = b
		out.Blocks[i].Model = cloneCalibrationNetwork(b.Model)
		out.Blocks[i].Training = append([]forecastFitSeries{}, b.Training...)
		out.Blocks[i].Evaluation = append([]forecastFitSeries{}, b.Evaluation...)
		out.Blocks[i].Totals = append([]shapeCalibrationTotals{}, b.Totals...)
	}
	return &out
}

func cloneCalibrationNetwork(source *fnet) *fnet {
	if source == nil {
		return nil
	}
	model := *source
	if source.Fit != nil {
		fit := *source.Fit
		fit.Inputs.Files = append([]HistoricalFileReceipt{}, fit.Inputs.Files...)
		fit.Training = append([]forecastFitSeries{}, fit.Training...)
		fit.Validation = append([]forecastFitSeries{}, fit.Validation...)
		model.Fit = &fit
	}
	return &model
}
