package std

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestPrometheusTextSamplesExact(t *testing.T) {
	reg := new(al.Registry)
	if e := registerPrometheusText(reg); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: reg.Snapshot()}
	call := func(raw string) (any, error) {
		return c.Invoke(context.Background(), "metrics.prometheus_text_samples@1.0.0", al.Inputs{"text": raw}, al.Limits{})
	}
	raw := "# HELP note ignored\r\n# TYPE sensor gauge\n" + `sensor{note="a\nБ\"\\",unit="m",} +9007199254740993.010e+04 -9223372036854775808` + "\r\n" + `sensor:idle .125`
	want := []any{
		al.Inputs{"metric": "sensor", "labels": al.Inputs{"note": "a\nБ\"\\", "unit": "m"}, "value": "+9007199254740993.010e+04", "timestamp_ms": int64(-9223372036854775808)},
		al.Inputs{"metric": "sensor:idle", "labels": al.Inputs{}, "value": ".125", "timestamp_ms": nil},
	}
	got, e := call(raw)
	if e != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("unexpected %v / %v", got, e)
	}
	for _, s := range []string{
		`sensor{a="1",a="2"} 1`, "sensor 1\nsensor{} 2", `sensor{a="1",b="2"} 1` + "\n" + `sensor{b="2",a="1"} 2`,
		`sensor{a="\t"} 1`, `sensor{"tag"="x"} 1`, `"sensor" 1`, `sensor NaN`, `sensor +Inf`,
		`sensor 1 9223372036854775808`, `sensor 1 1.0`, "sensor 1\r", "sensor 1\n# EOF\n", `sensor 1 # exemplar`,
		"sensor 1\ninvalid_tail", "# \x00\n", "sensor{}1",
	} {
		if v, e := call(s); v != nil || !al.Is(e, al.Invalid) {
			t.Fatalf("invalid case yielded %v / %v", v, e)
		}
	}
	for _, s := range []string{strings.Repeat(" ", prometheusTextMaxBytes+1), strings.Repeat("\n", 4097), "m " + strings.Repeat("9", 129)} {
		if v, e := call(s); v != nil || !al.Is(e, al.Limit) {
			t.Fatalf("limited case yielded %v / %v", v, e)
		}
	}
	if v, e := call(""); e != nil || !reflect.DeepEqual(v, []any{}) {
		t.Fatalf("empty %v / %v", v, e)
	}
}

func TestPrometheusTextSamplesCardinality(t *testing.T) {
	reg := new(al.Registry)
	if e := registerPrometheusText(reg); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: reg.Snapshot()}
	invoke := func(text string) (any, error) {
		return c.Invoke(context.Background(), "metrics.prometheus_text_samples@1.0.0", al.Inputs{"text": text}, al.Limits{})
	}
	var labels, samples []string
	for i := 0; i < 2049; i++ {
		samples = append(samples, fmt.Sprintf("sensor{slot=\"%04d\"} 1", i))
		if i < 33 {
			labels = append(labels, fmt.Sprintf("tag%d=\"x\"", i))
		}
	}
	for _, tc := range []struct {
		text string
		rows int
		code al.Code
	}{
		{"sensor{" + strings.Join(labels[:32], ",") + "} 1", 1, ""},
		{"sensor{" + strings.Join(labels, ",") + "} 1", 0, al.Limit},
		{strings.Join(samples[:2048], "\n"), 2048, ""},
		{strings.Join(samples, "\n"), 0, al.Limit},
		{"sensor{b=\"y\",a=\"x\"} 1\nsensor{a=\"x\",b=\"y\"} 2 4", 0, al.Invalid},
	} {
		result, e := invoke(tc.text)
		if tc.code != "" {
			if result != nil || !al.Is(e, tc.code) {
				t.Fatalf("expected %s without rows, got %v (%v)", tc.code, result != nil, e)
			}
			continue
		}
		rows, ok := result.([]any)
		if e != nil || !ok || len(rows) != tc.rows {
			t.Fatalf("wanted %d rows: got %d (%v)", tc.rows, len(rows), e)
		}
	}
}
