package std

import (
	"bytes"
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"testing"
)

func TestObservationalWave127Example(t *testing.T) {
	read := func(p string) al.Inputs {
		t.Helper()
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
	d := read("../examples/observational-wave127/input.json")
	want := read("../examples/observational-wave127/expected.json")
	for _, c := range []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		keys []string
	}{
		{"manski", o127Manski, []string{"rows", "lower", "upper"}},
		{"lee", o127Lee, []string{"treated_selected", "control_selected", "treated_total", "control_total"}},
		{"iv", o127IV, []string{"table"}},
		{"monotone", o127Monotone, []string{"table"}},
		{"mediation", o127Mediation, []string{"mediator_control", "mediator_treated", "outcome_control", "outcome_treated", "scale"}},
		{"did", o127DID, []string{"units"}},
		{"balance", o127Balance, []string{"rows", "scale"}},
		{"benefit", o127Benefit, []string{"control_probability", "treated_probability", "scale"}},
		{"ar", o127AR, []string{"outcomes", "received", "observed", "assignments", "effects", "alpha_numerator", "alpha_denominator"}},
		{"placebo", o127Placebo, []string{"units", "target"}},
		{"bias", o127Bias, []string{"observed_difference", "treated_prevalence", "control_prevalence", "confounder_effect", "scale"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			in := al.Inputs{}
			for _, k := range c.keys {
				in[k] = d[c.name+"_"+k]
			}
			before, _ := json.Marshal(in)
			got, e := c.fn(t.Context(), in)
			if e != nil {
				t.Fatal(e)
			}
			a, e := json.Marshal(got)
			if e != nil {
				t.Fatal(e)
			}
			b, e := json.Marshal(want[c.name])
			if e != nil {
				t.Fatal(e)
			}
			if !bytes.Equal(a, b) {
				t.Fatal(string(a), string(b))
			}
			after, _ := json.Marshal(in)
			if !bytes.Equal(before, after) {
				t.Fatal("mutation")
			}
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			if _, e = c.fn(ctx, in); al.CodeOf(e) != al.Canceled {
				t.Fatal("cancellation", e)
			}
		})
	}
}
func TestObservationalWave127Refusals(t *testing.T) {
	for _, c := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		raw  string
		code al.Code
	}{
		{o127Manski, `{"rows":false,"lower":0,"upper":10}`, al.Invalid},
		{o127Lee, `{"treated_selected":false,"control_selected":[2,5],"treated_total":4,"control_total":3}`, al.Invalid},
		{o127IV, `{"table":false}`, al.Invalid},
		{o127Monotone, `{"table":false}`, al.Invalid},
		{o127Mediation, `{"mediator_control":false,"mediator_treated":[1,3],"outcome_control":[2,4],"outcome_treated":[4,8],"scale":4}`, al.Invalid},
		{o127DID, `{"units":false}`, al.Invalid},
		{o127Balance, `{"rows":false,"scale":4}`, al.Invalid},
		{o127Benefit, `{"control_probability":false,"treated_probability":3,"scale":5}`, al.Invalid},
		{o127AR, `{"outcomes":false,"received":[0,1,0,1],"observed":[0,0,1,1],"assignments":[[0,0,1,1],[0,1,0,1],[0,1,1,0],[1,0,0,1],[1,0,1,0],[1,1,0,0]],"effects":[-1,0,1,2],"alpha_numerator":1,"alpha_denominator":3}`, al.Invalid},
		{o127Placebo, `{"units":false,"target":0}`, al.Invalid},
		{o127Bias, `{"observed_difference":false,"treated_prevalence":[1,3],"control_prevalence":[2,4],"confounder_effect":[-2,6],"scale":5}`, al.Invalid},
		{o127Lee, `{"treated_selected":[1],"control_selected":[1,2],"treated_total":3,"control_total":2}`, al.Invalid},
		{o127IV, `{"table":[[0,0,0,0],[1,0,0,0]]}`, al.Invalid},
		{o127AR, `{"outcomes":[1,2],"received":[0,1],"observed":[0,1],"assignments":[[1,0]],"effects":[0],"alpha_numerator":1,"alpha_denominator":2}`, al.Invalid},
		{o127Bias, `{"observed_difference":1,"treated_prevalence":[2,1],"control_prevalence":[0,1],"confounder_effect":[0,1],"scale":2}`, al.Invalid},

		{o127IV, `{"table":[[1000001,0,0,0],[1,0,0,0]]}`, al.Limit},
		{o127Benefit, `{"control_probability":1,"treated_probability":1,"scale":1000001}`, al.Limit},
		{o127AR, `{"outcomes":[1,2],"received":[0,1],"observed":[0,1],"assignments":[[0,1]],"effects":[0,1,2,3,4,5,6,7,8,9,10,11,12,13,14,15,16,17,18,19,20,21,22,23,24,25,26,27,28,29,30,31,32],"alpha_numerator":1,"alpha_denominator":2}`, al.Limit},
	} {
		v, e := al.Decode([]byte(c.raw))
		if e != nil {
			t.Fatal(e)
		}
		got, e := c.fn(t.Context(), v.(al.Inputs))
		if got != nil || al.CodeOf(e) != c.code {
			t.Fatalf("%s: result=%v got %v want %v", c.raw, got, e, c.code)
		}
	}
}
