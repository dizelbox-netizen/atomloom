package behavior

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"time"

	"tradertip/internal/strictjson"
)

const SourceMaxBytes = 8 << 20

type SourceEvidence struct {
	Schema                     string    `json:"schema"`
	Status                     string    `json:"status"`
	Reason                     string    `json:"reason,omitempty"`
	ObservedAt                 time.Time `json:"observedAt"`
	ReadOnly                   bool      `json:"readOnly"`
	Available                  bool      `json:"available"`
	Requested                  bool      `json:"requested"`
	EntryBlocked               bool      `json:"entryBlocked"`
	FilePresent                *bool     `json:"filePresent"`
	SourceSHA256               *string   `json:"sourceSHA256"`
	SourceBytes                *int      `json:"sourceBytes"`
	Passports                  *int      `json:"passports"`
	LegacyAggregateUnspecified bool      `json:"legacyAggregateUnspecified"`
	TrainingEligible           bool      `json:"trainingEligible"`
	ExecutionAuthorized        bool      `json:"executionAuthorized"`
	ValidatedOOS               bool      `json:"validatedOOS"`
	LiveApproved               bool      `json:"liveApproved"`
}

func NewSourceEvidence(at time.Time, requested bool) SourceEvidence {
	status := "DISABLED"
	if requested {
		status = "UNOBSERVED"
	}
	return SourceEvidence{Schema: "behavior-source-v1", Status: status, ObservedAt: at.UTC().Round(0), Requested: requested, ReadOnly: true, EntryBlocked: requested}
}
func (s SourceEvidence) Clone() SourceEvidence {
	if s.FilePresent != nil {
		v := *s.FilePresent
		s.FilePresent = &v
	}
	if s.SourceSHA256 != nil {
		v := *s.SourceSHA256
		s.SourceSHA256 = &v
	}
	if s.SourceBytes != nil {
		v := *s.SourceBytes
		s.SourceBytes = &v
	}
	if s.Passports != nil {
		v := *s.Passports
		s.Passports = &v
	}
	return s
}
func (f *File) Clone() *File {
	if f == nil {
		return nil
	}
	copy := *f
	copy.Tickers = CloneMap(f.Tickers)
	return &copy
}

var sourceTicker = regexp.MustCompile(`^[A-Z0-9_-]{1,32}$`)

// This format follows the persisted native JSON tags. The separately retained
// full parameter format intentionally includes fields native JSON omits.
func sourceShape(raw []byte, typ reflect.Type, nodes *int) error {
	*nodes--
	if *nodes < 0 {
		return fmt.Errorf("NODE_BUDGET")
	}
	null := bytes.Equal(bytes.TrimSpace(raw), []byte("null"))
	if typ == reflect.TypeOf(time.Time{}) {
		var at time.Time
		if null || json.Unmarshal(raw, &at) != nil {
			return fmt.Errorf("INVALID_TIME")
		}
		return nil
	}
	if typ.Kind() == reflect.Pointer {
		if null {
			return fmt.Errorf("NULL_RECORD")
		}
		return sourceShape(raw, typ.Elem(), nodes)
	}
	switch typ.Kind() {
	case reflect.Struct:
		var object map[string]json.RawMessage
		if null || json.Unmarshal(raw, &object) != nil {
			return fmt.Errorf("OBJECT_REQUIRED")
		}
		allowed := map[string]reflect.Type{}
		for i := 0; i < typ.NumField(); i++ {
			field := typ.Field(i)
			if field.PkgPath != "" {
				continue
			}
			tag := strings.Split(field.Tag.Get("json"), ",")
			name := tag[0]
			if name == "-" {
				continue
			}
			if name == "" {
				name = field.Name
			}
			allowed[name] = field.Type
			optional := false
			for _, part := range tag[1:] {
				if part == "omitempty" {
					optional = true
				}
			}
			if _, ok := object[name]; !ok && !optional {
				return fmt.Errorf("FIELD_MISSING")
			}
		}
		for name, value := range object {
			field, ok := allowed[name]
			if !ok {
				return fmt.Errorf("UNKNOWN_OR_NONCANONICAL_FIELD")
			}
			if err := sourceShape(value, field, nodes); err != nil {
				return err
			}
		}
	case reflect.Map:
		var object map[string]json.RawMessage
		if null || json.Unmarshal(raw, &object) != nil || len(object) == 0 || len(object) > 8192 {
			return fmt.Errorf("PASSPORT_MAP")
		}
		for name, value := range object {
			if !sourceTicker.MatchString(name) {
				return fmt.Errorf("TICKER_IDENTITY")
			}
			if err := sourceShape(value, typ.Elem(), nodes); err != nil {
				return err
			}
		}
	case reflect.Slice:
		if null {
			return nil
		} // Native optional/empty statistics serialize as null.
		var array []json.RawMessage
		if json.Unmarshal(raw, &array) != nil || len(array) > 8192 {
			return fmt.Errorf("ARRAY_BUDGET")
		}
		for _, value := range array {
			if err := sourceShape(value, typ.Elem(), nodes); err != nil {
				return err
			}
		}
	case reflect.Int, reflect.Float64, reflect.Bool, reflect.String:
		if null {
			return fmt.Errorf("NULL_SCALAR")
		}
	default:
		return fmt.Errorf("UNREVIEWED_TYPE")
	}
	return nil
}

func DecodeSource(raw []byte, at time.Time) (*File, SourceEvidence, error) {
	e := NewSourceEvidence(at, true)
	present := true
	e.FilePresent = &present
	fail := func(reason string) (*File, SourceEvidence, error) {
		e.Status = "REVIEW_REQUIRED"
		e.Reason = reason
		return nil, e, fmt.Errorf("behavior source: %s", reason)
	}
	if at.IsZero() || len(raw) == 0 || len(raw) > SourceMaxBytes || strictjson.Check(raw) != nil {
		return fail("JSON_TIME_OR_BUDGET")
	}
	nodes := 262144
	if sourceShape(raw, reflect.TypeOf(File{}), &nodes) != nil {
		return fail("NATIVE_FIELD_CONTRACT")
	}
	var f File
	if json.Unmarshal(raw, &f) != nil || f.Schema != Schema || f.Built.IsZero() || f.Built.After(at) || f.Days < 0 {
		return fail("SCHEMA_OR_BUILD_TIME")
	}
	total := 0
	for ticker, s := range f.Tickers {
		if s.ValidateAt(ticker, at) != nil || s.ValidateAt(ticker, f.Built) != nil || s.Days > 1000000 || len(s.Week) > 5 {
			return fail("PASSPORT_IDENTITY_STATISTICS_OR_TIME")
		}
		for _, g := range s.Gaps {
			if g.N > s.Days {
				return fail("EVENT_COUNT_EXCEEDS_HISTORY")
			}
		}
		for _, list := range [][]StreakStat{s.StreakUp, s.StreakDn} {
			for _, st := range list {
				if st.N > s.Days {
					return fail("EVENT_COUNT_EXCEEDS_HISTORY")
				}
			}
		}
		for _, dd := range s.Drawdowns {
			if dd.N > s.Days {
				return fail("EVENT_COUNT_EXCEEDS_HISTORY")
			}
		}
		seen := map[int]bool{}
		for _, day := range s.Week {
			if seen[day.Wd] || day.N > s.Days {
				return fail("WEEK_STATISTICS")
			}
			seen[day.Wd] = true
		}
		total += s.Days
	}
	if f.Days != 0 && f.Days != total {
		return fail("AGGREGATE_DAYS_DIFFER")
	}
	digest, size, count := parametersHash(raw), len(raw), len(f.Tickers)
	e.Status = "LOADED"
	e.Available = true
	e.EntryBlocked = false
	e.SourceSHA256 = &digest
	e.SourceBytes = &size
	e.Passports = &count
	e.LegacyAggregateUnspecified = f.Days == 0
	return &f, e, nil
}

// An explicitly requested absent source is a hold, not an instruction to
// silently drop the filter. No default file, directory or rules are created.
func ReadSource(dir string, at time.Time) (*File, SourceEvidence, error) {
	e := NewSourceEvidence(at, true)
	if at.IsZero() {
		e.Status = "REVIEW_REQUIRED"
		e.Reason = "OBSERVATION_TIME_REQUIRED"
		return nil, e, fmt.Errorf("behavior source: OBSERVATION_TIME_REQUIRED")
	}
	raw, err := ReadStudyMember(filepath.Join(dir, "stock-behavior.json"), SourceMaxBytes)
	if os.IsNotExist(err) {
		present := false
		e.FilePresent = &present
		e.Status = "MISSING"
		e.Reason = "REQUESTED_SOURCE_MISSING"
		return nil, e, fmt.Errorf("behavior source: REQUESTED_SOURCE_MISSING")
	}
	if err != nil {
		e.Status = "REVIEW_REQUIRED"
		e.Reason = "SOURCE_UNAVAILABLE_OR_UNSAFE"
		return nil, e, fmt.Errorf("behavior source: SOURCE_UNAVAILABLE_OR_UNSAFE")
	}
	return DecodeSource(raw, at)
}
