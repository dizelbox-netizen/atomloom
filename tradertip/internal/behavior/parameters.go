package behavior

// A parameters-only adapter. It never loads a passport file, market history,
// runtime context, broker state, or a deployment grant.
import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"sort"
	"strings"
	"time"

	"tradertip/internal/strictjson"
)

const ParametersSchema = "behavior-parameters-v1"
const ParametersMaxBytes = 8 << 20

type parametersDocument struct {
	Schema    string          `json:"schema"`
	Scope     string          `json:"scope"`
	Passports json.RawMessage `json:"passports"`
	Policy    json.RawMessage `json:"policy"`
}
type ParametersSnapshot struct {
	raw, id     string
	passports   map[string]*StockBehavior
	passportIDs map[string]string
}
type ParametersInfo struct {
	Available           bool     `json:"available"`
	Schema              string   `json:"schema"`
	Scope               string   `json:"scope"`
	ID                  string   `json:"id,omitempty"`
	Tickers             []string `json:"tickers"`
	FullProfileReady    bool     `json:"fullProfileReady"`
	ExecutionAuthorized bool     `json:"executionAuthorized"`
	LiveAuthorized      bool     `json:"liveAuthorized"`
}

func parametersHash(raw []byte) string { sum := sha256.Sum256(raw); return hex.EncodeToString(sum[:]) }

// Explicit names intentionally ignore JSON tags, including GapStat's json:"-".
// Adding a field to a native type requires a reviewed schema update.
var parameterContracts = map[reflect.Type]string{
	reflect.TypeOf(StockBehavior{}): "Ticker Days First Last RangeMed VolMed ADR Gaps StreakUp StreakDn Drawdowns Week Momentum Character",
	reflect.TypeOf(GapStat{}):       "Lo Hi N UpClose Mean Stable",
	reflect.TypeOf(StreakStat{}):    "K N Continue Mean Stable",
	reflect.TypeOf(DDStat{}):        "Bucket N Up5 Mean5 RecMed Stable",
	reflect.TypeOf(WeekStat{}):      "Wd N Mean Up",
}

func parametersValue(raw []byte, v reflect.Value, depth int) error {
	if depth > 16 {
		return fmt.Errorf("behavior parameters nesting exceeds budget")
	}
	null := bytes.Equal(bytes.TrimSpace(raw), []byte("null"))
	if v.Type() == reflect.TypeOf(time.Time{}) {
		if null {
			return fmt.Errorf("behavior time missing")
		}
		return json.Unmarshal(raw, v.Addr().Interface())
	}
	switch v.Kind() {
	case reflect.Struct:
		names, ok := parameterContracts[v.Type()]
		fields := strings.Fields(names)
		if !ok || len(fields) != v.NumField() {
			return fmt.Errorf("behavior parameter field contract incomplete")
		}
		var object map[string]json.RawMessage
		if null || json.Unmarshal(raw, &object) != nil || len(object) != len(fields) {
			return fmt.Errorf("behavior parameter fields missing or unknown")
		}
		for i, name := range fields {
			if v.Type().Field(i).Name != name || v.Type().Field(i).PkgPath != "" {
				return fmt.Errorf("behavior native field contract changed")
			}
			value, ok := object[name]
			if !ok {
				return fmt.Errorf("behavior parameter field missing")
			}
			if e := parametersValue(value, v.Field(i), depth+1); e != nil {
				return e
			}
		}
	case reflect.Slice:
		if null {
			v.SetZero()
			return nil
		}
		var values []json.RawMessage
		if json.Unmarshal(raw, &values) != nil || len(values) > 8192 {
			return fmt.Errorf("behavior parameter array invalid")
		}
		v.Set(reflect.MakeSlice(v.Type(), len(values), len(values)))
		for i, value := range values {
			if e := parametersValue(value, v.Index(i), depth+1); e != nil {
				return e
			}
		}
	case reflect.Int, reflect.Float64, reflect.String, reflect.Bool:
		if null || json.Unmarshal(raw, v.Addr().Interface()) != nil {
			return fmt.Errorf("behavior parameter scalar invalid")
		}
	default:
		return fmt.Errorf("behavior parameter type unaudited")
	}
	return nil
}
func makeParameters(doc parametersDocument) (*ParametersSnapshot, error) {
	policy, _ := json.Marshal(PolicySnapshot())
	if doc.Schema != ParametersSchema || doc.Scope != "parameters_only" || !bytes.Equal(doc.Policy, policy) {
		return nil, fmt.Errorf("behavior parameter policy or schema differs")
	}
	var rawPassports map[string]json.RawMessage
	if strictjson.Check(doc.Passports) != nil || json.Unmarshal(doc.Passports, &rawPassports) != nil || len(rawPassports) == 0 || len(rawPassports) > 8192 {
		return nil, fmt.Errorf("behavior passports missing or outside budget")
	}
	view := &ParametersSnapshot{passports: map[string]*StockBehavior{}, passportIDs: map[string]string{}}
	for ticker, raw := range rawPassports {
		if len(ticker) > 32 {
			return nil, fmt.Errorf("behavior ticker too long")
		}
		var sb StockBehavior
		if e := parametersValue(raw, reflect.ValueOf(&sb).Elem(), 0); e != nil {
			return nil, e
		}
		// Check structure and statistics without claiming availability at a market
		// observation. CheckAvailableAt performs that distinct causal check.
		if e := sb.ValidateAt(ticker, sb.Last.AddDate(0, 0, 2)); e != nil {
			return nil, e
		}
		binding, _ := json.Marshal(map[string]json.RawMessage{"passport": raw, "policy": doc.Policy})
		view.passports[ticker] = &sb
		view.passportIDs[ticker] = parametersHash(binding)
	}
	raw, e := json.Marshal(doc)
	if e != nil || len(raw) > ParametersMaxBytes {
		return nil, fmt.Errorf("behavior parameters exceed budget")
	}
	view.raw, view.id = string(raw), parametersHash(raw)
	return view, nil
}
func CaptureParameters(passports, policy []byte) (*ParametersSnapshot, error) {
	if len(passports) == 0 || len(passports) > ParametersMaxBytes || len(policy) == 0 || len(policy) > 64<<10 || strictjson.Check(passports) != nil || strictjson.Check(policy) != nil {
		return nil, fmt.Errorf("behavior parameter source invalid")
	}
	return makeParameters(parametersDocument{ParametersSchema, "parameters_only", append(json.RawMessage(nil), passports...), append(json.RawMessage(nil), policy...)})
}
func ParseParameters(raw []byte) (*ParametersSnapshot, error) {
	if len(raw) == 0 || len(raw) > ParametersMaxBytes || strictjson.Check(raw) != nil {
		return nil, fmt.Errorf("behavior parameter artifact invalid")
	}
	var doc parametersDocument
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&doc) != nil {
		return nil, fmt.Errorf("behavior parameter artifact fields invalid")
	}
	view, e := makeParameters(doc)
	if e != nil {
		return nil, e
	}
	if !bytes.Equal(view.Artifact(), raw) {
		return nil, fmt.Errorf("behavior parameter artifact not canonical")
	}
	return view, nil
}
func (v *ParametersSnapshot) Artifact() []byte {
	if v == nil {
		return nil
	}
	return []byte(v.raw)
}
func (v *ParametersSnapshot) Info() ParametersInfo {
	i := ParametersInfo{Schema: ParametersSchema, Scope: "parameters_only", Tickers: []string{}}
	if v != nil {
		i.Available = true
		i.ID = v.id
		for ticker := range v.passports {
			i.Tickers = append(i.Tickers, ticker)
		}
		sort.Strings(i.Tickers)
	}
	return i
}
func (v *ParametersSnapshot) ConfigurationArtifacts() ([]byte, []byte) {
	if v == nil {
		return nil, nil
	}
	var doc parametersDocument
	_ = json.Unmarshal(v.Artifact(), &doc)
	return append([]byte(nil), doc.Passports...), append([]byte(nil), doc.Policy...)
}
func (v *ParametersSnapshot) PassportID(ticker string) string {
	if v == nil {
		return ""
	}
	return v.passportIDs[ticker]
}
func (v *ParametersSnapshot) CheckAvailableAt(at time.Time) error {
	if v == nil || at.IsZero() {
		return fmt.Errorf("behavior explicit observation required")
	}
	for _, ticker := range v.Info().Tickers {
		if e := v.passports[ticker].ValidateAt(ticker, at); e != nil {
			return e
		}
	}
	return nil
}

// PriorAt evaluates a supplied research context. This does not attest that the
// context came from actual, sufficiently complete market observations.
func (v *ParametersSnapshot) PriorAt(ticker string, ctx DayCtx, at time.Time) (Prior, error) {
	if v == nil || v.passports[ticker] == nil {
		return Prior{}, fmt.Errorf("behavior passport absent")
	}
	if e := v.passports[ticker].ValidateAt(ticker, at); e != nil {
		return Prior{}, e
	}
	for _, n := range []float64{ctx.GapPct, ctx.DDPct} {
		if math.IsNaN(n) || math.IsInf(n, 0) {
			return Prior{}, fmt.Errorf("behavior context nonfinite")
		}
	}
	if ctx.GapPct <= -100 || ctx.DDPct < 0 || ctx.DDPct >= 100 || ctx.Streak < -20 || ctx.Streak > 20 {
		return Prior{}, fmt.Errorf("behavior context invalid")
	}
	return v.passports[ticker].Prior(ctx), nil
}

// NativePassportsArtifact matches the actual decision wire representation. The
// full parameter artifact separately retains fields native JSON omits.
func (v *ParametersSnapshot) NativePassportsArtifact() []byte {
	if v == nil {
		return nil
	}
	raw, _ := json.Marshal(v.passports)
	return raw
}
