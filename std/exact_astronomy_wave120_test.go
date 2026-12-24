package std

import (
	"bytes"
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"testing"
)

func TestAstronomyWave120Example(t *testing.T) {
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
	d := read("../examples/astronomy-wave120/input.json")
	want := read("../examples/astronomy-wave120/expected.json")
	for _, c := range []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		keys []string
	}{
		{"fold", s120Fold, []string{"observations", "epoch", "period", "bins"}},
		{"box", s120Box, []string{"training", "holdout", "candidates", "minimum_count"}},
		{"coverage", s120Coverage, []string{"exposures", "epoch", "period", "duration", "start", "end"}},
		{"aperture", s120Aperture, []string{"pixels", "variances", "source_mask", "background_mask"}},
		{"annulus", s120Annulus, []string{"pixels", "eligible", "center_x", "center_y", "inner_squared", "outer_squared", "clip_mad"}},
		{"calibration", s120Calibration, []string{"science", "bias", "dark", "flat", "exposure_numerator", "exposure_denominator", "flat_reference"}},
		{"difference", s120Difference, []string{"reference", "moving", "offset_x", "offset_y", "scale_numerator", "scale_denominator"}},
		{"angular", s120Angular, []string{"query", "catalogue"}},
		{"width", s120Width, []string{"samples"}},
		{"centroid", s120Centroid, []string{"samples", "lower", "upper", "rest", "kind"}},
		{"coadd", s120Coadd, []string{"frames"}},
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
			b, _ := json.Marshal(want[c.name])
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
func TestAstronomyWave120Boundaries(t *testing.T) {
	for _, c := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		raw  string
		code al.Code
	}{
		{s120Fold, `{"observations":[{"tick":-1,"flux":10,"weight":2},{"tick":0,"flux":2,"weight":1},{"tick":1,"flux":null,"weight":1},{"tick":4,"flux":4,"weight":3}],"epoch":0,"period":0,"bins":4}`, al.Invalid},
		{s120Box, `{"training":[{"tick":0,"flux":2,"weight":1},{"tick":1,"flux":10,"weight":1},{"tick":2,"flux":10,"weight":1},{"tick":3,"flux":10,"weight":1},{"tick":4,"flux":2,"weight":1},{"tick":5,"flux":10,"weight":1},{"tick":6,"flux":10,"weight":1},{"tick":7,"flux":10,"weight":1}],"holdout":[{"tick":0,"flux":1,"weight":1}],"candidates":[{"period":4,"epoch":0,"offset":0,"width":1},{"period":4,"epoch":0,"offset":1,"width":1}],"minimum_count":2}`, al.Invalid},
		{s120Coverage, `{"exposures":[{"start":-1,"end":2},{"start":1,"end":3},{"start":5,"end":7}],"epoch":0,"period":4,"duration":0,"start":-2,"end":8}`, al.Invalid},
		{s120Aperture, `{"pixels":[[1,2,3],[4,20,6],[7,null,9]],"variances":[[1,1,1],[1,4,1],[1,null,1]],"source_mask":[[true,true,false],[false,false,false],[false,false,true]],"background_mask":[[true,true,false],[false,false,false],[false,false,true]]}`, al.Invalid},
		{s120Annulus, `{"pixels":[[1,2,3],[4,20,6],[7,null,9]],"eligible":[[true,true,true],[true,true,true],[true,true,true]],"center_x":1,"center_y":1,"inner_squared":3,"outer_squared":3,"clip_mad":2}`, al.Invalid},
		{s120Calibration, `{"science":[[20,10],[null,5]],"bias":[[2,2],[2,2]],"dark":[[4,4],[4,4]],"flat":[[5,0],[5,10]],"exposure_numerator":1,"exposure_denominator":2,"flat_reference":0}`, al.Invalid},
		{s120Difference, `{"reference":[[1,2,3],[4,null,6]],"moving":[[1,2],[3,4]],"offset_x":1,"offset_y":0,"scale_numerator":1,"scale_denominator":0}`, al.Invalid},
		{s120Angular, `{"query":[0,0,0],"catalogue":[{"id":"opposite","vector":[-1,0,0]},{"id":"same","vector":[2,0,0]},{"id":"tilt","vector":[1,1,0]},{"id":"right","vector":[0,1,0]}]}`, al.Invalid},
		{s120Width, `{"samples":[{"wavelength":1,"flux":1,"continuum":0}]}`, al.Invalid},
		{s120Centroid, `{"samples":[{"wavelength":10,"flux":10,"continuum":10},{"wavelength":11,"flux":8,"continuum":10},{"wavelength":13,"flux":6,"continuum":10},{"wavelength":14,"flux":null,"continuum":10},{"wavelength":15,"flux":10,"continuum":10}],"lower":10,"upper":15,"rest":0,"kind":"absorption"}`, al.Invalid},
		{s120Coadd, `{"frames":[{"values":[[1]],"variances":[[0]]}]}`, al.Invalid},
		{s120Coverage, `{"exposures":[],"epoch":0,"period":1,"duration":1,"start":0,"end":129}`, al.Limit},
	} {
		v, e := al.Decode([]byte(c.raw))
		if e != nil {
			t.Fatal(e)
		}
		if _, e = c.fn(t.Context(), v.(al.Inputs)); al.CodeOf(e) != c.code {
			t.Fatalf("%s: got %v expected %v", c.raw, e, c.code)
		}
	}
}
