package behavior

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func behaviorParameterFixture(t *testing.T) ([]byte, []byte) {
	t.Helper()
	raw := []byte(`{"SBER":{"ADR":0,"Character":"","Days":120,"Drawdowns":[{"Bucket":2,"N":100,"Up5":0.3,"Mean5":-1,"RecMed":20,"Stable":true}],"First":"2023-01-01T00:00:00Z","Gaps":[{"Lo":-999,"Hi":-2,"N":0,"UpClose":0,"Mean":0,"Stable":false},{"Lo":-2,"Hi":-1,"N":0,"UpClose":0,"Mean":0,"Stable":false},{"Lo":-1,"Hi":-0.3,"N":0,"UpClose":0,"Mean":0,"Stable":false},{"Lo":-0.3,"Hi":0.3,"N":0,"UpClose":0,"Mean":0,"Stable":false},{"Lo":0.3,"Hi":1,"N":0,"UpClose":0,"Mean":0,"Stable":false},{"Lo":1,"Hi":2,"N":150,"UpClose":0.2,"Mean":-0.6,"Stable":true},{"Lo":2,"Hi":999,"N":0,"UpClose":0,"Mean":0,"Stable":false}],"Last":"2023-12-31T00:00:00Z","Momentum":0,"RangeMed":0,"StreakDn":null,"StreakUp":[{"K":3,"N":200,"Continue":0.65,"Mean":0.5,"Stable":true}],"Ticker":"SBER","VolMed":0,"Week":null}}`)
	policy, e := json.Marshal(PolicySnapshot())
	if e != nil {
		t.Fatal(e)
	}
	return raw, policy
}
func TestBehaviorParametersManualPriorAndRoundTrip(t *testing.T) {
	raw, policy := behaviorParameterFixture(t)
	v, e := CaptureParameters(raw, policy)
	if e != nil {
		t.Fatal(e)
	}
	decoded, e := ParseParameters(v.Artifact())
	if e != nil || decoded.Info().ID != v.Info().ID {
		t.Fatal(e)
	}
	at := time.Date(2024, 1, 2, 10, 0, 0, 0, time.UTC)
	for _, test := range []struct {
		ctx         DayCtx
		score       float64
		long, short bool
	}{
		{DayCtx{GapPct: 1.2}, .3, false, false},
		{DayCtx{Streak: 3}, .09, false, true},
		{DayCtx{DDPct: 15}, 0, true, false},
		{DayCtx{}, 0, false, false},
	} {
		p, e := v.PriorAt("SBER", test.ctx, at)
		if e != nil || math.Abs(p.MinScoreAdd-test.score) > 1e-12 || p.VetoLong != test.long || p.VetoShort != test.short {
			t.Fatal("manual arithmetic", p, e)
		}
	}
	if folder := os.Getenv("TRADERTIP_BEHAVIOR_PARAMETERS_EXPORT"); folder != "" {
		if e := os.MkdirAll(folder, 0700); e != nil {
			t.Fatal(e)
		}
		if e := os.WriteFile(filepath.Join(folder, "parameters.json"), v.Artifact(), 0600); e != nil {
			t.Fatal(e)
		}
		cases := []map[string]any{}
		for _, ctx := range []DayCtx{{GapPct: 1.2}, {Streak: 3}, {DDPct: 15}, {}, {GapPct: 1.2, Streak: 3, DDPct: 15}, {Streak: 3, DDPct: 15}, {GapPct: 0.3}, {DDPct: 5}, {DDPct: 10}} {
			prior, e := v.PriorAt("SBER", ctx, at)
			if e != nil {
				t.Fatal(e)
			}
			cases = append(cases, map[string]any{"ticker": "SBER", "at": at, "context": ctx, "prior": prior, "passportID": v.PassportID("SBER")})
		}
		value, e := json.Marshal(cases)
		if e != nil {
			t.Fatal(e)
		}
		if e = os.WriteFile(filepath.Join(folder, "cases.json"), value, 0600); e != nil {
			t.Fatal(e)
		}
	}
	if v.Info().FullProfileReady || v.Info().ExecutionAuthorized || v.Info().LiveAuthorized {
		t.Fatal("capture granted authority")
	}
	raw[0] = '!'
	policy[0] = '!'
	artifact := v.Artifact()
	artifact[0] = '!'
	info := v.Info()
	info.Tickers[0] = "OTHER"
	if v.Info().Tickers[0] != "SBER" || v.Artifact()[0] != '{' {
		t.Fatal("shared state")
	}
	passports, pol := v.ConfigurationArtifacts()
	passports[0] = '!'
	pol[0] = '!'
	if _, e := ParseParameters(v.Artifact()); e != nil {
		t.Fatal(e)
	}
}
func TestBehaviorParametersRejectMalformedOrIncompleteValues(t *testing.T) {
	for _, name := range []string{"null-int", "null-bool", "missing-gap-bound", "missing-native-field", "unknown-field", "policy", "nil-passport", "bad-stat", "duplicate-key", "empty", "future-policy"} {
		t.Run(name, func(t *testing.T) {
			raw, policy := behaviorParameterFixture(t)
			switch name {
			case "null-int":
				raw = bytes.Replace(raw, []byte(`"Days":120`), []byte(`"Days":null`), 1)
			case "null-bool":
				raw = bytes.Replace(raw, []byte(`"Stable":false`), []byte(`"Stable":null`), 1)
			case "missing-gap-bound":
				raw = bytes.Replace(raw, []byte(`"Lo":-999,`), nil, 1)
			case "missing-native-field":
				raw = bytes.Replace(raw, []byte(`"Character":"",`), nil, 1)
			case "unknown-field":
				raw = bytes.Replace(raw, []byte(`"Character":""`), []byte(`"Character":"","Extra":1`), 1)
			case "policy":
				policy = bytes.Replace(policy, []byte(`"maxScoreAdd":0.3`), []byte(`"maxScoreAdd":0.9`), 1)
			case "nil-passport":
				raw = []byte(`{"SBER":null}`)
			case "bad-stat":
				raw = bytes.Replace(raw, []byte(`"UpClose":0.2`), []byte(`"UpClose":2`), 1)
			case "duplicate-key":
				raw = bytes.Replace(raw, []byte(`"Days":120`), []byte(`"Days":120,"Days":121`), 1)
			case "empty":
				raw = []byte(`{}`)
			case "future-policy":
				policy = append(policy, ' ')
			}
			if _, e := CaptureParameters(raw, policy); e == nil {
				t.Fatal("invalid parameters accepted")
			}
		})
	}
}
func TestBehaviorParametersAvailabilityAndContextAreExplicit(t *testing.T) {
	raw, policy := behaviorParameterFixture(t)
	v, e := CaptureParameters(raw, policy)
	if e != nil {
		t.Fatal(e)
	}
	for _, at := range []time.Time{{}, time.Date(2023, 12, 31, 23, 0, 0, 0, time.FixedZone("MSK", 3*3600))} {
		if v.CheckAvailableAt(at) == nil {
			t.Fatal("passport used before daily data were available")
		}
	}
	at := time.Date(2024, 1, 2, 10, 0, 0, 0, time.UTC)
	for _, ctx := range []DayCtx{{GapPct: math.NaN()}, {GapPct: math.Inf(1)}, {GapPct: -100}, {DDPct: 100}, {DDPct: -1}, {Streak: 21}} {
		if _, e := v.PriorAt("SBER", ctx, at); e == nil {
			t.Fatal("invalid explicit context accepted")
		}
	}
	if _, e := v.PriorAt("OTHER", DayCtx{}, at); e == nil {
		t.Fatal("missing passport became neutral")
	}
	if v.PassportID("OTHER") != "" {
		t.Fatal("invented passport ID")
	}
	var nilView *ParametersSnapshot
	if nilView.CheckAvailableAt(at) == nil || nilView.PassportID("SBER") != "" || nilView.Artifact() != nil || nilView.Info().Available {
		t.Fatal("nil view became available")
	}
}
func TestBehaviorParametersIdentityPreservesHiddenAndDescriptiveFields(t *testing.T) {
	raw, policy := behaviorParameterFixture(t)
	first, e := CaptureParameters(raw, policy)
	if e != nil {
		t.Fatal(e)
	}
	for _, change := range [][2]string{{`"Lo":-999`, `"Lo":-998`}, {`"Character":""`, `"Character":"changed"`}, {`"Mean":-0.6`, `"Mean":-0.7`}} {
		changed := bytes.Replace(raw, []byte(change[0]), []byte(change[1]), 1)
		next, e := CaptureParameters(changed, policy)
		if e != nil || next.Info().ID == first.Info().ID || next.PassportID("SBER") == first.PassportID("SBER") {
			t.Fatal("field disappeared", change, e)
		}
	}
	for _, changed := range [][]byte{append(first.Artifact(), '\n'), bytes.Replace(first.Artifact(), []byte(`"scope":"parameters_only"`), []byte(`"scope":"parameters_only","liveAuthorized":true`), 1), bytes.Replace(first.Artifact(), []byte(ParametersSchema), []byte("other"), 1)} {
		if _, e := ParseParameters(changed); e == nil {
			t.Fatal("forged artifact accepted")
		}
	}
	if len(first.PassportID("SBER")) != 64 || strings.Trim(first.PassportID("SBER"), "0123456789abcdef") != "" {
		t.Fatal("identity missing")
	}
}
