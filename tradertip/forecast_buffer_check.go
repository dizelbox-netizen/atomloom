package main

// Research-only binding of an observed provider call to the consumed decision.
// Explicit callback observations are evidence inputs, never execution grants.
import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"reflect"
	"time"

	"tradertip/internal/aistrat"
	"tradertip/internal/executionprofile"
	"tradertip/internal/forecastbuffer"
	"tradertip/internal/researchstore"
	"tradertip/internal/strategy"
)

type forecastBufferBinding struct {
	Status                string    `json:"status"`
	ReadOnly              bool      `json:"readOnly"`
	ComponentOnly         bool      `json:"componentOnly"`
	SourceProfileID       string    `json:"sourceProfileID"`
	BufferID              string    `json:"bufferID"`
	ParametersID          string    `json:"parametersID"`
	TraceSHA256           string    `json:"traceSHA256"`
	DecisionSHA256        string    `json:"decisionSHA256"`
	CodeID                string    `json:"codeID"`
	At                    time.Time `json:"at"`
	Ticker                string    `json:"ticker"`
	Branch                string    `json:"branch"`
	ProviderScore         float64   `json:"providerScore"`
	ProviderFired         bool      `json:"providerFired"`
	OriginID              string    `json:"originID,omitempty"`
	FullProfileReady      bool      `json:"fullProfileReady"`
	IndependentlyAttested bool      `json:"independentlyAttested"`
	ValidatedOOS          bool      `json:"validatedOOS"`
	ExecutionAuthorized   bool      `json:"executionAuthorized"`
	LiveApproved          bool      `json:"liveApproved"`
}

func forecastBufferComponents(raw []byte) (*executionprofile.Snapshot, *forecastbuffer.Snapshot, *aistrat.ParametersSnapshot, error) {
	source, err := executionprofile.Parse(raw)
	if err != nil {
		return nil, nil, nil, err
	}
	var doc struct {
		Components []struct{ Name, Artifact string }
	}
	if err = json.Unmarshal(source.Artifact(), &doc); err != nil {
		return nil, nil, nil, err
	}
	var buffer *forecastbuffer.Snapshot
	var parameters *aistrat.ParametersSnapshot
	for _, part := range doc.Components {
		switch part.Name {
		case "forecastBuffer":
			buffer, err = forecastbuffer.Parse([]byte(part.Artifact))
		case "ai":
			parameters, err = aistrat.ParseParameters([]byte(part.Artifact))
		}
		if err != nil {
			return nil, nil, nil, err
		}
	}
	if buffer == nil || parameters == nil {
		return nil, nil, nil, fmt.Errorf("captured buffer and upstream parameters required")
	}
	return source, buffer, parameters, nil
}

func verifyForecastBufferBinding(profile, traceRaw, decision []byte, expectedCode string) (forecastBufferBinding, error) {
	var result forecastBufferBinding
	source, buffer, parameters, err := forecastBufferComponents(profile)
	if err != nil {
		return result, err
	}
	if _, err = replayDecisionEnvelope(decision, expectedCode); err != nil {
		return result, err
	}
	var envelope decisionEnvelope
	var trace bufferProviderTrace
	if err = decisionStrictJSON(decision, &envelope); err != nil {
		return result, err
	}
	if len(traceRaw) > forecastbuffer.MaxBytes+16<<20 {
		return result, fmt.Errorf("provider observation budget exceeded")
	}
	if err = decisionStrictJSON(traceRaw, &trace); err != nil {
		return result, err
	}
	if trace.Issue != "" || trace.Source == nil || trace.At.IsZero() || !trace.At.Equal(envelope.Input.At) {
		return result, fmt.Errorf("stable explicit provider observation required")
	}
	guard, err := parameters.ForecastSourceAt(trace.At, trace.Ticker, trace.At)
	if trace.ParametersID != "" && trace.ParametersID != parameters.Info().ID {
		return result, fmt.Errorf("forecast parameters differ from original provider snapshot")
	}
	if err != nil {
		return result, err
	}
	observed := *trace.Source
	// Generation is a process-local publication counter, not an immutable input.
	observed.Generation = 0
	if !reflect.DeepEqual(guard, observed) {
		return result, fmt.Errorf("provider source differs from captured parameters")
	}
	provider := strategy.Result{Name: strategy.AIProgName, Signal: strategy.Hold}
	branch := "source_refusal"
	originID := ""
	if guard.Issue != "" {
		if trace.Buffer != nil || trace.Fallback != nil {
			return result, fmt.Errorf("refused source must precede buffer and fallback")
		}
	} else {
		if buffer.State().Held[trace.Ticker] != envelope.Input.State.Positions[trace.Ticker] {
			return result, fmt.Errorf("buffer position differs from decision position")
		}
		if trace.Buffer == nil || !trace.Buffer.Stable || !trace.Buffer.At.Equal(trace.At) || trace.Buffer.Ticker != trace.Ticker || !bytes.Equal([]byte(trace.Buffer.State), buffer.Artifact()) {
			return result, fmt.Errorf("buffer observation differs from captured state")
		}
		entry, e := buffer.EntryAt(trace.Ticker, trace.At, trace.Buffer.AuthorityObserved)
		if e != nil {
			return result, e
		}
		if entry != trace.Buffer.Result {
			return result, fmt.Errorf("buffer result differs from replay")
		}
		originID, err = verifyBufferOrigin(buffer.State().Tasks[trace.Ticker], trace.Buffer.Origin, parameters)
		if err != nil {
			return result, err
		}
		if entry.Offered {
			if trace.Fallback != nil {
				return result, fmt.Errorf("offered buffer must precede fallback")
			}
			branch = "buffer"
			provider.Fired, provider.Score, provider.Signal = true, entry.Score, strategy.Buy
			if entry.Signal == "SELL" {
				provider.Signal, provider.Score = strategy.Sell, -entry.Score
			}
		} else {
			branch = "live_forecast_fallback"
			input := trace.Fallback
			if input == nil || input.Ticker != trace.Ticker || !input.At.Equal(trace.At) || !input.Day.Equal(trace.At) || input.Classification != nil {
				return result, fmt.Errorf("exact fallback input required")
			}
			replay, e := parameters.ReplayForecast(*input)
			if e != nil {
				return result, e
			}
			if replay.Plan != nil {
				switch replay.Plan.Signal {
				case "BUY":
					provider.Signal, provider.Score, provider.Fired = strategy.Buy, replay.Plan.Score, true
				case "SELL":
					provider.Signal, provider.Score, provider.Fired = strategy.Sell, -replay.Plan.Score, true
				}
			}
		}
	}
	matched := 0
	for _, wire := range envelope.Input.Quotes {
		quote, e := wire.restore()
		if e != nil {
			return result, e
		}
		if quote.Ticker != trace.Ticker {
			continue
		}
		matched++
		score, scoreOK := quote.StratsMap[strategy.AIProgName]
		fired, firedOK := quote.StratsFired[strategy.AIProgName]
		if !scoreOK || !firedOK || score != provider.Score || fired != provider.Fired {
			return result, fmt.Errorf("decision consumed another provider result")
		}
		if len(quote.Strats) != 0 && (len(quote.Strats) != strategy.NStrategies || quote.Strats[12] != provider.Score) {
			return result, fmt.Errorf("decision strategy vector differs")
		}
	}
	if matched != 1 {
		return result, fmt.Errorf("unique consumed ticker required")
	}
	result = forecastBufferBinding{Status: "VERIFIED_FORECAST_BUFFER_BINDING", ReadOnly: true, ComponentOnly: true, SourceProfileID: source.Info().ID, BufferID: buffer.ID(), ParametersID: parameters.Info().ID, TraceSHA256: researchstore.Hash(traceRaw), DecisionSHA256: researchstore.Hash(decision), CodeID: envelope.CodeID, At: trace.At, Ticker: trace.Ticker, Branch: branch, ProviderScore: provider.Score, ProviderFired: provider.Fired}
	result.OriginID = originID
	return result, nil
}

func runForecastBufferCheck(args []string, out, stderr io.Writer) error {
	f := flag.NewFlagSet("forecast-buffer-check", flag.ContinueOnError)
	f.SetOutput(stderr)
	p := f.String("profile", "", "captured source profile")
	ps := f.String("expected-profile-sha256", "", "independent profile pin")
	t := f.String("trace", "", "observed provider call")
	ts := f.String("expected-trace-sha256", "", "independent observation pin")
	d := f.String("decision", "", "consumed DecisionEnvelope")
	ds := f.String("expected-decision-sha256", "", "independent decision pin")
	code := f.String("code-sha256", "", "independently expected replay code")
	if err := f.Parse(args); err != nil {
		return err
	}
	if f.NArg() != 0 || *p == "" || *t == "" || *d == "" || !decisionValidHash(*ps) || !decisionValidHash(*ts) || !decisionValidHash(*ds) || !decisionValidHash(*code) {
		return fmt.Errorf("pinned profile, observation, decision and code required")
	}
	raws := make([][]byte, 3)
	for i, file := range []struct {
		path, pin string
		budget    int
	}{{*p, *ps, executionprofile.MaxBytes}, {*t, *ts, forecastbuffer.MaxBytes + 16<<20}, {*d, *ds, decisionEnvelopeMaxBytes}} {
		raw, err := researchstore.ReadFile(file.path, file.budget)
		if err != nil || researchstore.Hash(raw) != file.pin {
			return fmt.Errorf("forecast buffer input unavailable or identity differs")
		}
		raws[i] = raw
	}
	result, err := verifyForecastBufferBinding(raws[0], raws[1], raws[2], *code)
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(result)
}
