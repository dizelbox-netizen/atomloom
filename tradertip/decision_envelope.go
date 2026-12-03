package main

// Isolated decision witness. Replay has no broker, credentials, file or clock
// reads. Capture invokes supplied observers: callers must use isolated copies,
// not attach this helper to live providers with their own mutable side effects.
// This does not replay Cycle, executions, provider side effects or portfolio P/L.
import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"reflect"
	"sort"
	"strings"
	"time"

	"tradertip/internal/proactive"
	"tradertip/internal/tune"
)

const decisionEnvelopeVersion = "decision-envelope-v8-ai-trade-inputs"
const decisionEnvelopeMaxBytes = 16 << 20

type decisionFields map[string]json.RawMessage

type decisionQuoteTrace struct {
	AI2ObservationID      string `json:",omitempty"`
	AIObservationID       string `json:",omitempty"`
	ForecastObservationID string `json:",omitempty"`
	Signal                string
	Score, Model, Edge    float64
	Blocked               bool
}
type decisionQuote struct {
	Fields decisionFields
	Trace  decisionQuoteTrace
}
type decisionGate struct {
	Peak, Knife, Wall int
	Last              time.Time
	StopVeto          bool
}

// An explicit zero observation means metadata was unavailable. The recorder
// may replay its zero lot only when the original resolver also returned zero.
type decisionInstrument struct {
	Lot     int
	Tick    float64
	KnownAt time.Time
	Source  string
}
type decisionState struct {
	Positions map[string]int
	Average   map[string]float64
	LastTrade map[string]time.Time
	Scaled    map[string]bool
	Peak      map[string]float64
	Gates     map[string]*decisionGate
}
type decisionInputs struct {
	CycleInputsID        string                `json:",omitempty"`
	ReviewedSession      *sessionClockDecision `json:",omitempty"`
	At                   time.Time
	Config               decisionFields
	Quotes               []decisionQuote
	State                decisionState
	Free, Equity, Hurdle float64
	Instruments          map[string]decisionInstrument
}
type decisionServices struct{ Proactive, Rules, Tune, RejectSink bool }
type decisionCall struct {
	Method            string
	Request, Response json.RawMessage
}
type decisionRejection struct{ Ticker, Direction, Reason string }
type decisionCandidate struct {
	Quote          decisionQuote
	Direction, Tag string
	At             time.Time
}
type decisionOutputs struct {
	Actions     []Action
	Quotes      []decisionQuote
	State       decisionState
	Config      decisionFields
	Rejections  []decisionRejection
	Candidates  []decisionCandidate
	ScaleEvents []proactive.S2Event
}
type decisionEnvelope struct {
	Version, CodeID, SchemaID string
	Input                     decisionInputs
	Services                  decisionServices
	Calls                     []decisionCall
	Output                    decisionOutputs
	Digest                    string
}

// Internal live-typed inputs are copied BEFORE calling the decision function.
// Callers own synchronization; there is no attachment to the running engine.
type decisionArguments struct {
	CycleInputsID        string
	ReviewedSession      *sessionClockDecision
	At                   time.Time
	Config               EngineConfig
	Quotes               []Quote
	Positions            map[string]int
	Average              map[string]float64
	LastTrade            map[string]time.Time
	Scaled               map[string]bool
	Peak                 map[string]float64
	Gates                map[string]*gateCounts
	Free, Equity, Hurdle float64
	Instruments          map[string]decisionInstrument
}

func (a decisionArguments) effectiveConfig() EngineConfig {
	cfg := a.Config
	if a.ReviewedSession != nil && a.ReviewedSession.configuredWindowReason(cfg, a.At) == "" {
		cfg.NoEntryFirstMin = 0
	}
	return cfg
}

var decisionExternalFields = map[string]bool{"Proactive": true, "ProactiveRules": true, "NoteReject": true}
var decisionPrivateQuoteFields = map[string]bool{"traceSignal": true, "traceScore": true, "traceModel": true, "traceEdge": true, "traceBlocked": true, "ai2Observation": true, "ai2ObservationID": true, "aiObservation": true, "aiObservationID": true, "aiClassifierModel": true, "forecastObservation": true, "forecastObservationID": true, "forecastParameters": true}

func decisionEncodeFields(value any, external map[string]bool, private map[string]bool) (decisionFields, error) {
	v := reflect.ValueOf(value)
	typ := v.Type()
	out := make(decisionFields, typ.NumField())
	for i := 0; i < typ.NumField(); i++ {
		field := typ.Field(i)
		if field.PkgPath != "" {
			if private[field.Name] {
				continue
			}
			return nil, fmt.Errorf("unrecorded private field %s", field.Name)
		}
		if external[field.Name] {
			out[field.Name] = json.RawMessage("null")
			continue
		}
		raw, err := json.Marshal(v.Field(i).Interface())
		if err != nil {
			return nil, fmt.Errorf("field %s: %w", field.Name, err)
		}
		out[field.Name] = raw
	}
	return out, nil
}

func decisionDecodeFields(fields decisionFields, target any, external, private map[string]bool) error {
	v := reflect.ValueOf(target).Elem()
	typ := v.Type()
	count := 0
	for i := 0; i < typ.NumField(); i++ {
		field := typ.Field(i)
		if field.PkgPath != "" {
			if private[field.Name] {
				continue
			}
			return fmt.Errorf("unrecorded private field %s", field.Name)
		}
		count++
		raw, ok := fields[field.Name]
		if !ok {
			return fmt.Errorf("missing required field %s", field.Name)
		}
		if external[field.Name] {
			if string(bytes.TrimSpace(raw)) != "null" {
				return fmt.Errorf("external object %s must use recorded service", field.Name)
			}
			continue
		}
		if err := decisionStrictJSON(raw, v.Field(i).Addr().Interface()); err != nil {
			return fmt.Errorf("field %s: %w", field.Name, err)
		}
	}
	if len(fields) != count {
		return fmt.Errorf("unexpected field in decision snapshot")
	}
	return nil
}

func decisionQuoteSnapshot(q Quote) (decisionQuote, error) {
	f, err := decisionEncodeFields(q, nil, decisionPrivateQuoteFields)
	return decisionQuote{Fields: f, Trace: decisionQuoteTrace{AI2ObservationID: q.ai2ObservationID, AIObservationID: q.aiObservationID, ForecastObservationID: q.forecastObservationID, Signal: string(q.traceSignal), Score: q.traceScore, Model: q.traceModel, Edge: q.traceEdge, Blocked: q.traceBlocked}}, err
}
func (w decisionQuote) restore() (Quote, error) {
	var q Quote
	if err := decisionDecodeFields(w.Fields, &q, nil, decisionPrivateQuoteFields); err != nil {
		return q, err
	}
	q.traceSignal = strategySignal(w.Trace.Signal)
	if w.Trace.AI2ObservationID != "" && !decisionValidHash(w.Trace.AI2ObservationID) {
		return q, fmt.Errorf("invalid AI2 observation identity")
	}
	q.ai2ObservationID = w.Trace.AI2ObservationID
	if w.Trace.AIObservationID != "" && !decisionValidHash(w.Trace.AIObservationID) {
		return q, fmt.Errorf("invalid AI recommendation observation identity")
	}
	q.aiObservationID = w.Trace.AIObservationID
	if w.Trace.ForecastObservationID != "" && !decisionValidHash(w.Trace.ForecastObservationID) {
		return q, fmt.Errorf("invalid forecast observation identity")
	}
	q.forecastObservationID = w.Trace.ForecastObservationID
	q.traceScore, q.traceModel, q.traceEdge, q.traceBlocked = w.Trace.Score, w.Trace.Model, w.Trace.Edge, w.Trace.Blocked
	return q, nil
}

func decisionStateSnapshot(a decisionArguments) decisionState {
	s := decisionState{Positions: a.Positions, Average: a.Average, LastTrade: a.LastTrade, Scaled: a.Scaled, Peak: a.Peak}
	if a.Gates != nil {
		s.Gates = map[string]*decisionGate{}
	}
	for ticker, g := range a.Gates {
		if g == nil {
			s.Gates[ticker] = nil
			continue
		}
		s.Gates[ticker] = &decisionGate{Peak: g.peak, Knife: g.knife, Wall: g.wall, Last: g.last, StopVeto: g.stopVeto}
	}
	return s
}

func decisionInputSnapshot(a decisionArguments) (decisionInputs, error) {
	if err := decisionIndependentInputs(a); err != nil {
		return decisionInputs{}, err
	}
	f, err := decisionEncodeFields(a.Config, decisionExternalFields, nil)
	if err != nil {
		return decisionInputs{}, err
	}
	w := decisionInputs{CycleInputsID: a.CycleInputsID, ReviewedSession: a.ReviewedSession, At: a.At, Config: f,
		State: decisionStateSnapshot(a), Free: a.Free, Equity: a.Equity, Hurdle: a.Hurdle, Instruments: a.Instruments}
	if a.Quotes != nil {
		w.Quotes = make([]decisionQuote, 0, len(a.Quotes))
	}
	for _, q := range a.Quotes {
		snap, err := decisionQuoteSnapshot(q)
		if err != nil {
			return w, err
		}
		w.Quotes = append(w.Quotes, snap)
	}
	// Round trip detaches ALL maps/slices/pointers, including nested configuration.
	raw, err := json.Marshal(w)
	if err != nil {
		return w, err
	}
	if len(raw) > decisionEnvelopeMaxBytes {
		return w, fmt.Errorf("decision input too large")
	}
	var copy decisionInputs
	if err = decisionStrictJSON(raw, &copy); err != nil {
		return copy, err
	}
	_, err = copy.restoreQuotes()
	return copy, err
}

func (w decisionInputs) restoreQuotes() ([]Quote, error) {
	if w.At.IsZero() || len(w.Quotes) > 4096 || (w.CycleInputsID != "" && !decisionValidHash(w.CycleInputsID)) {
		return nil, fmt.Errorf("invalid decision time or universe size")
	}
	if w.ReviewedSession != nil && (!w.ReviewedSession.At.Equal(w.At) || !validReviewedDecisionOpening(*w.ReviewedSession)) {
		return nil, fmt.Errorf("invalid reviewed decision opening")
	}
	var quotes []Quote
	if w.Quotes != nil {
		quotes = make([]Quote, 0, len(w.Quotes))
	}
	seen := map[string]bool{}
	for _, wire := range w.Quotes {
		q, err := wire.restore()
		if err != nil {
			return nil, err
		}
		if q.Ticker == "" || seen[q.Ticker] {
			return nil, fmt.Errorf("empty or repeated ticker")
		}
		seen[q.Ticker] = true
		instrument, ok := w.Instruments[q.Ticker]
		if !ok || instrument != (decisionInstrument{}) && (instrument.Lot <= 0 || !finiteReplay(instrument.Tick) || instrument.Tick <= 0 ||
			instrument.Source == "" || instrument.KnownAt.IsZero() || instrument.KnownAt.After(w.At)) {
			return nil, fmt.Errorf("missing/invalid contemporaneous instrument evidence for %s", q.Ticker)
		}
		quotes = append(quotes, q)
	}
	return quotes, nil
}

func (w decisionInputs) restore() (decisionArguments, error) {
	// Restoring each time prevents replay from consuming/mutating its witness.
	raw, err := json.Marshal(w)
	if err != nil {
		return decisionArguments{}, err
	}
	var copy decisionInputs
	if err = decisionStrictJSON(raw, &copy); err != nil {
		return decisionArguments{}, err
	}
	quotes, err := copy.restoreQuotes()
	if err != nil {
		return decisionArguments{}, err
	}
	a := decisionArguments{CycleInputsID: copy.CycleInputsID, ReviewedSession: copy.ReviewedSession, At: copy.At,
		Free: copy.Free, Equity: copy.Equity, Hurdle: copy.Hurdle, Instruments: copy.Instruments, Quotes: quotes,
		Positions: copy.State.Positions, Average: copy.State.Average, LastTrade: copy.State.LastTrade, Scaled: copy.State.Scaled, Peak: copy.State.Peak}
	if err = decisionDecodeFields(copy.Config, &a.Config, decisionExternalFields, nil); err != nil {
		return a, err
	}
	if copy.State.Gates != nil {
		a.Gates = map[string]*gateCounts{}
	}
	for ticker, g := range copy.State.Gates {
		if g == nil {
			a.Gates[ticker] = nil
			continue
		}
		a.Gates[ticker] = &gateCounts{peak: g.Peak, knife: g.Knife, wall: g.Wall, last: g.Last, stopVeto: g.StopVeto}
	}
	return a, nil
}

func captureDecisionEnvelope(a decisionArguments, codeID string, deps decisionDependencies, provider tune.ParamProvider) (*decisionEnvelope, error) {
	var policyErr error
	a.Config, provider, _, policyErr = prepareDecisionProfile(a.Config, provider)
	if policyErr != nil {
		return nil, policyErr
	}
	if !decisionValidHash(codeID) {
		return nil, fmt.Errorf("explicit code SHA256 required")
	}
	input, err := decisionInputSnapshot(a)
	if err != nil {
		return nil, err
	}
	services := decisionServices{Proactive: decisionNonNil(deps.Proactive), Rules: decisionNonNil(deps.Rules), Tune: decisionNonNil(provider), RejectSink: a.Config.NoteReject != nil}
	tape := &decisionTape{recording: true, live: deps, provider: provider}
	output, err := executeDecisionWitness(input, services, tape)
	if err != nil {
		return nil, err
	}
	e := &decisionEnvelope{Version: decisionEnvelopeVersion, CodeID: codeID, SchemaID: decisionSchemaID(), Input: input, Services: services, Calls: tape.calls, Output: output}
	e.Digest, err = decisionEnvelopeDigest(e)
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(e)
	if err != nil {
		return nil, err
	}
	if len(raw) > decisionEnvelopeMaxBytes {
		return nil, fmt.Errorf("decision envelope too large")
	}
	return e, nil
}

func replayDecisionEnvelope(raw []byte, expectedCodeID string) (*decisionOutputs, error) {
	return replayDecisionEnvelopeProactive(raw, expectedCodeID, nil)
}
func replayDecisionEnvelopeProactive(raw []byte, expectedCodeID string, native decisionProactive) (*decisionOutputs, error) {
	if len(raw) > decisionEnvelopeMaxBytes || !decisionValidHash(expectedCodeID) {
		return nil, fmt.Errorf("size or expected code identity invalid")
	}
	var e decisionEnvelope
	if err := decisionStrictJSON(raw, &e); err != nil {
		return nil, err
	}
	if e.Version != decisionEnvelopeVersion || e.CodeID != expectedCodeID || e.SchemaID != decisionSchemaID() {
		return nil, fmt.Errorf("decision version/code/schema mismatch")
	}
	digest, err := decisionEnvelopeDigest(&e)
	if err != nil {
		return nil, err
	}
	if digest != e.Digest {
		return nil, fmt.Errorf("decision digest mismatch")
	}
	tape := &decisionTape{calls: e.Calls}
	actual, err := executeDecisionWitnessProactive(e.Input, e.Services, tape, native)
	if err != nil {
		return nil, err
	}
	a, _ := json.Marshal(actual)
	b, _ := json.Marshal(e.Output)
	if !bytes.Equal(a, b) {
		return nil, fmt.Errorf("decision output or state transition mismatch")
	}
	return &actual, nil
}

func executeDecisionWitness(input decisionInputs, services decisionServices, tape *decisionTape) (result decisionOutputs, resultErr error) {
	return executeDecisionWitnessProactive(input, services, tape, nil)
}
func executeDecisionWitnessProactive(input decisionInputs, services decisionServices, tape *decisionTape, native decisionProactive) (result decisionOutputs, resultErr error) {
	return executeDecisionWitnessWithRejection(input, services, tape, native, nil)
}

func executeDecisionWitnessWithRejection(input decisionInputs, services decisionServices, tape *decisionTape, native decisionProactive, replay *rejectedRuleReplay) (result decisionOutputs, resultErr error) {
	// Corrupt witnesses and unexpected provider failures must not escape into
	// the caller as successful decisions (or crash an offline audit batch).
	defer func() {
		if recover() != nil {
			result = decisionOutputs{}
			resultErr = fmt.Errorf("decision witness evaluation panicked")
		}
	}()
	if len(tape.calls) > decisionMaxCalls {
		return decisionOutputs{}, fmt.Errorf("dependency call budget exceeded")
	}
	a, err := input.restore()
	if err != nil {
		return decisionOutputs{}, err
	}
	var out decisionOutputs
	deps := decisionDependencies{replayRejection: replay}
	deps.ScaleEvent = func(event proactive.S2Event) { out.ScaleEvents = append(out.ScaleEvents, event) }
	if services.Proactive {
		deps.Proactive = &decisionProactiveTape{tape}
		if native != nil && replay != nil {
			deps.Proactive = native
		} else if native != nil {
			deps.Proactive = &verifiedRuntimeProactive{native: native, recorded: &decisionProactiveTape{tape}, tape: tape}
		}
	} else if native != nil {
		return decisionOutputs{}, fmt.Errorf("proactive runtime supplied for disabled service")
	}
	if services.Rules {
		deps.Rules = &decisionRulesTape{tape}
	}
	// An alternate rule needs order terms and rejection reasons. Full witness
	// capture and verification still record the quote and state transitions.
	summaryOnly := replay != nil && replay.summaryOnly
	deps.Candidate = func(q *Quote, dir, tag string, at time.Time) {
		if summaryOnly {
			if q.Ticker == replay.ticker && dir == "long" && replay.nextCandidateTag == "" {
				replay.nextCandidateTag = tag
			}
			return
		}
		snap, err := decisionQuoteSnapshot(*q)
		if err != nil {
			tape.err = err
			return
		}
		out.Candidates = append(out.Candidates, decisionCandidate{Quote: snap, Direction: dir, Tag: tag, At: at})
	}
	if services.RejectSink {
		a.Config.NoteReject = func(ticker, dir, reason string) {
			out.Rejections = append(out.Rejections, decisionRejection{ticker, dir, reason})
		}
	}
	var provider tune.ParamProvider
	if services.Tune {
		provider = &decisionTuneTape{tape}
	}
	out.Actions = decideWithDependencies(a.effectiveConfig(), a.Quotes, a.Positions, a.Free, a.Equity,
		func(ticker string) int {
			v, ok := a.Instruments[ticker]
			if !ok {
				tape.err = fmt.Errorf("unrecorded lot request")
				return 0
			}
			return v.Lot
		},
		a.LastTrade, a.At, a.Average, a.Scaled, a.Hurdle, a.Peak, a.Gates, deps, provider)
	if tape.err != nil {
		return decisionOutputs{}, tape.err
	}
	if !tape.recording && tape.next != len(tape.calls) {
		return decisionOutputs{}, fmt.Errorf("unused dependency responses")
	}
	if !summaryOnly {
		out.State = decisionStateSnapshot(a)
		if a.Quotes != nil {
			out.Quotes = make([]decisionQuote, 0, len(a.Quotes))
		}
		for _, q := range a.Quotes {
			snap, err := decisionQuoteSnapshot(q)
			if err != nil {
				return out, err
			}
			out.Quotes = append(out.Quotes, snap)
		}
		out.Config, err = decisionEncodeFields(a.Config, decisionExternalFields, nil)
		if err != nil {
			return out, err
		}
	}
	// Validate and detach result before accepting it as evidence.
	raw, err := json.Marshal(out)
	if err != nil {
		return decisionOutputs{}, err
	}
	var copy decisionOutputs
	if err = decisionStrictJSON(raw, &copy); err != nil {
		return copy, err
	}
	return copy, nil
}

func decisionEnvelopeDigest(e *decisionEnvelope) (string, error) {
	c := *e
	c.Digest = ""
	raw, err := json.Marshal(c)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", sha256.Sum256(raw)), nil
}
func decisionValidHash(s string) bool {
	b, err := hex.DecodeString(s)
	return err == nil && len(b) == sha256.Size
}
func decisionNonNil(v any) bool {
	if v == nil {
		return false
	}
	r := reflect.ValueOf(v)
	switch r.Kind() {
	case reflect.Pointer, reflect.Interface, reflect.Func, reflect.Map, reflect.Slice:
		return !r.IsNil()
	}
	return true
}

// Hash recursive type structure, including JSON tags and normally omitted
// private fields. Type additions cannot silently become replay defaults.
func decisionSchemaID() string {
	// A command is compiled as package "main", while go test uses its module
	// import path. These describe the same root types, not different schemas.
	// v3 canonicalizes only that root namespace; all field/type/tag checks stay.
	rootPackage := reflect.TypeOf(EngineConfig{}).PkgPath()
	var b strings.Builder
	seen := map[reflect.Type]bool{}
	var walk func(reflect.Type)
	walk = func(t reflect.Type) {
		packageID := t.PkgPath()
		if packageID == rootPackage {
			packageID = "tradertip/main"
		}
		fmt.Fprintf(&b, "%s:%s;", packageID, t.String())
		if seen[t] {
			return
		}
		seen[t] = true
		switch t.Kind() {
		case reflect.Pointer, reflect.Slice, reflect.Array:
			walk(t.Elem())
		case reflect.Map:
			walk(t.Key())
			walk(t.Elem())
		case reflect.Struct:
			for i := 0; i < t.NumField(); i++ {
				f := t.Field(i)
				fmt.Fprintf(&b, "%s:%s;", f.Name, string(f.Tag))
				walk(f.Type)
			}
		}
	}
	for _, v := range []any{decisionEnvelope{}, EngineConfig{}, Quote{}, gateCounts{}, Action{}, tune.EntryCtx{}, tune.Thresholds{}, proactive.BranchSnapshot{}, decisionFilterRequest{}, decisionFilterResponse{}, decisionBranchRequest{}, decisionBranchResponse{}, decisionExitRequest{}, decisionExitResponse{}, decisionResistanceRequest{}} {
		walk(reflect.TypeOf(v))
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(b.String())))
}

// Reject missing fields of our wire records as well as unknown fields and
// duplicate JSON keys. Explicit null is preserved for nil maps and pointers.
func decisionStrictJSON(raw []byte, out any) error {
	if len(raw) > decisionEnvelopeMaxBytes {
		return fmt.Errorf("JSON too large")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	if err := decisionUniqueKeys(dec, 0); err != nil {
		return err
	}
	if _, err := dec.Token(); err != io.EOF {
		return fmt.Errorf("trailing JSON")
	}
	if err := decisionRequiredFields(raw, reflect.TypeOf(out).Elem()); err != nil {
		return err
	}
	dec = json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	return dec.Decode(out)
}
func decisionRequiredFields(raw []byte, typ reflect.Type) error {
	if typ == reflect.TypeOf(json.RawMessage{}) {
		return nil
	}
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		switch typ.Kind() {
		case reflect.Map, reflect.Slice, reflect.Pointer, reflect.Interface:
			return nil
		}
		return fmt.Errorf("null required scalar/record %s", typ)
	}
	if typ.Kind() == reflect.Pointer {
		return decisionRequiredFields(raw, typ.Elem())
	}
	switch typ.Kind() {
	case reflect.Struct:
		// Standard timestamps have a scalar JSON contract. Other nested
		// records, including tune responses, require all non-optional fields.
		if typ == reflect.TypeOf(time.Time{}) {
			return nil
		}
		var values map[string]json.RawMessage
		if err := json.Unmarshal(raw, &values); err != nil {
			return err
		}
		for i := 0; i < typ.NumField(); i++ {
			f := typ.Field(i)
			if f.PkgPath != "" {
				continue
			}
			name := strings.Split(f.Tag.Get("json"), ",")[0]
			if name == "-" {
				continue
			}
			if name == "" {
				name = f.Name
			}
			v, ok := values[name]
			if !ok {
				if strings.Contains(f.Tag.Get("json"), ",omitempty") {
					continue
				}
				return fmt.Errorf("missing wire field %s.%s", typ.Name(), name)
			}
			if err := decisionRequiredFields(v, f.Type); err != nil {
				return err
			}
		}
	case reflect.Slice:
		var values []json.RawMessage
		if err := json.Unmarshal(raw, &values); err != nil {
			return err
		}
		for _, v := range values {
			if err := decisionRequiredFields(v, typ.Elem()); err != nil {
				return err
			}
		}
	case reflect.Map:
		var values map[string]json.RawMessage
		if err := json.Unmarshal(raw, &values); err != nil {
			return err
		}
		keys := make([]string, 0, len(values))
		for k := range values {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			if err := decisionRequiredFields(values[k], typ.Elem()); err != nil {
				return err
			}
		}
	}
	return nil
}

func decisionUniqueKeys(dec *json.Decoder, depth int) error {
	if depth > 64 {
		return fmt.Errorf("JSON depth exceeded")
	}
	tok, err := dec.Token()
	if err != nil {
		return err
	}
	d, ok := tok.(json.Delim)
	if !ok {
		return nil
	}
	switch d {
	case '{':
		seen := map[string]bool{}
		for dec.More() {
			k, err := dec.Token()
			if err != nil {
				return err
			}
			name, ok := k.(string)
			if !ok || seen[name] {
				return fmt.Errorf("duplicate JSON key")
			}
			seen[name] = true
			if err := decisionUniqueKeys(dec, depth+1); err != nil {
				return err
			}
		}
	case '[':
		for dec.More() {
			if err := decisionUniqueKeys(dec, depth+1); err != nil {
				return err
			}
		}
	default:
		return fmt.Errorf("invalid JSON delimiter")
	}
	_, err = dec.Token()
	return err
}
