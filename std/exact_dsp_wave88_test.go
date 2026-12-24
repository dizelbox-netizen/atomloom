package std

import (
	"bytes"
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"os"
	"testing"
)

func TestDSPWave88ExactExample(t *testing.T) {
	read := func(p string) al.Inputs {
		b, e := os.ReadFile(p)
		if e != nil {
			t.Fatal(e)
		}
		v, e := al.Decode(b)
		if e != nil {
			t.Fatal(e)
		}
		return v.(al.Inputs)
	}
	d := read("../examples/dsp-wave88/input.json")
	want := read("../examples/dsp-wave88/expected.json")
	cases := []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		keys []string
	}{
		{"fir", d88FIR, []string{"samples", "coefficients", "scale", "input_history"}},
		{"iir", d88IIR, []string{"samples", "numerator", "denominator", "input_history", "output_history"}},
		{"resample", d88Resample, []string{"samples", "coefficients", "scale", "up", "down", "phase"}},
		{"cdf", d88CDF, []string{"values", "inverse", "levels"}},
		{"correlation", d88Correlation, []string{"left", "right", "max_lag"}},
		{"magnitude", d88Magnitude, []string{"coefficients", "scale", "cosine_numerator", "cosine_denominator"}},
		{"delay", d88Delay, []string{"coefficients", "cosine_numerator", "cosine_denominator"}},
		{"wiener", d88Wiener, []string{"autocorrelation", "crosscorrelation", "target_variance"}},
		{"deconv", d88Deconv, []string{"observed", "kernel"}},
		{"fb", d88FB, []string{"samples", "coefficients", "scale"}},
		{"quant", d88Quant, []string{"samples", "step", "minimum", "maximum", "initial_error"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			in := al.Inputs{}
			for _, k := range c.keys {
				in[k] = d[c.name+"_"+k]
			}
			got, e := c.fn(t.Context(), in)
			a, _ := json.Marshal(got)
			b, _ := json.Marshal(want[c.name])
			if e != nil || !bytes.Equal(a, b) {
				t.Fatal(e, string(a), string(b))
			}
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			if v, e := c.fn(ctx, in); v != nil || !al.Is(e, al.Canceled) {
				t.Fatal("cancel", v, e)
			}
		})
	}
}
func TestDSPWave88Boundaries(t *testing.T) {
	reject := func(f func(context.Context, al.Inputs) (any, error), in al.Inputs, code al.Code) {
		t.Helper()
		if v, e := f(t.Context(), in); v != nil || !al.Is(e, code) {
			t.Fatal(v, e)
		}
	}
	v := func(nums ...int64) []any {
		a := []any{}
		for _, n := range nums {
			a = append(a, n)
		}
		return a
	}
	reject(d88FIR, al.Inputs{"samples": v(1), "coefficients": v(1, 1), "scale": int64(1), "input_history": v()}, al.Invalid)
	reject(d88IIR, al.Inputs{"samples": v(1), "numerator": v(1), "denominator": v(1, 1), "input_history": v(), "output_history": []any{"2/4"}}, al.Invalid)
	reject(d88IIR, al.Inputs{"samples": v(1), "numerator": v(1), "denominator": v(0), "input_history": v(), "output_history": v()}, al.Invalid)
	reject(d88Resample, al.Inputs{"samples": v(1), "coefficients": v(1), "scale": int64(1), "up": int64(1), "down": int64(2), "phase": int64(2)}, al.Invalid)
	reject(d88CDF, al.Inputs{"values": v(math.MinInt64, math.MaxInt64, math.MinInt64), "inverse": false, "levels": int64(2)}, al.Limit)
	reject(d88Correlation, al.Inputs{"left": v(1), "right": v(1), "max_lag": int64(-1)}, al.Invalid)
	reject(d88Magnitude, al.Inputs{"coefficients": v(1), "scale": int64(1), "cosine_numerator": int64(2), "cosine_denominator": int64(1)}, al.Invalid)
	reject(d88Delay, al.Inputs{"coefficients": v(1, -1), "cosine_numerator": int64(1), "cosine_denominator": int64(1)}, al.Invalid)
	reject(d88Wiener, al.Inputs{"autocorrelation": v(1, 2), "crosscorrelation": v(0, 0), "target_variance": int64(1)}, al.Invalid)
	reject(d88Wiener, al.Inputs{"autocorrelation": v(1), "crosscorrelation": v(2), "target_variance": int64(1)}, al.Invalid)
	reject(d88Deconv, al.Inputs{"observed": v(1, 2), "kernel": v(0, 1)}, al.Invalid)
	reject(d88FB, al.Inputs{"samples": v(1), "coefficients": v(1), "scale": int64(0)}, al.Invalid)
	reject(d88Quant, al.Inputs{"samples": v(20), "step": int64(2), "minimum": int64(-4), "maximum": int64(4), "initial_error": int64(0)}, al.Invalid)
	reject(d88CDF, al.Inputs{"values": v(1, 2, 3), "inverse": false, "levels": int64(1)}, al.Invalid)
	reject(d88CDF, al.Inputs{"values": v(1, 2, 3), "inverse": false, "levels": int64(3)}, al.Invalid)
	reject(d88Quant, al.Inputs{"samples": v(-5), "step": int64(2), "minimum": int64(-4), "maximum": int64(4), "initial_error": int64(0)}, al.Invalid)
	reject(d88Quant, al.Inputs{"samples": v(6), "step": int64(2), "minimum": int64(-4), "maximum": int64(4), "initial_error": int64(0)}, al.Invalid)
	// Lower internal tie rounds down; upper exterior half tie stays inside. Lower exterior exact half ties to the outside and refuses (above).
	quant, e := d88Quant(t.Context(), al.Inputs{"samples": v(5, -2), "step": int64(2), "minimum": int64(-4), "maximum": int64(4), "initial_error": int64(0)})
	if e != nil {
		t.Fatal(e)
	}
	gotQuant, _ := json.Marshal(quant)
	wantQuant, _ := json.Marshal(map[string]any{"quantized": v(4, -2), "error_trace": v(1, 1), "next_error": int64(1)})
	if !bytes.Equal(gotQuant, wantQuant) {
		t.Fatal(string(gotQuant), string(wantQuant))
	}
	encoded, e := d88CDF(t.Context(), al.Inputs{"values": v(1, 4, 2, 6, 3), "inverse": false, "levels": int64(2)})
	if e != nil {
		t.Fatal(e)
	}
	decoded, e := d88CDF(t.Context(), al.Inputs{"values": encoded.(map[string]any)["values"], "inverse": true, "levels": int64(2)})
	if e != nil {
		t.Fatal(e)
	}
	gotCDF, _ := json.Marshal(decoded.(map[string]any)["values"])
	wantCDF, _ := json.Marshal(v(1, 4, 2, 6, 3))
	if !bytes.Equal(gotCDF, wantCDF) {
		t.Fatal(string(gotCDF), string(wantCDF))
	}
	// Exact state handoff restores the same concatenated IIR chunk.
	in := al.Inputs{"samples": v(2, 4, 2), "numerator": v(1), "denominator": v(2, -1), "input_history": v(), "output_history": []any{"0"}}
	all, e := d88IIR(t.Context(), in)
	if e != nil {
		t.Fatal(e)
	}
	in["samples"] = v(2)
	a, e := d88IIR(t.Context(), in)
	if e != nil {
		t.Fatal(e)
	}
	aa := a.(map[string]any)
	in["samples"] = v(4, 2)
	in["input_history"] = aa["next_input_history"]
	in["output_history"] = aa["next_output_history"]
	b, e := d88IIR(t.Context(), in)
	if e != nil {
		t.Fatal(e)
	}
	bb := b.(map[string]any)
	got := append(append([]any{}, aa["output"].([]any)...), bb["output"].([]any)...)
	x, _ := json.Marshal(got)
	y, _ := json.Marshal(all.(map[string]any)["output"])
	if !bytes.Equal(x, y) {
		t.Fatal(string(x), string(y))
	}
}
