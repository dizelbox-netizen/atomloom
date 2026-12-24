package std

import (
	"bytes"
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"testing"
)

func TestBibliographyWave131Example(t *testing.T) {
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
	input := read("../examples/bibliography-wave131/input.json")
	want := read("../examples/bibliography-wave131/expected.json")
	for _, q := range []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		keys []string
	}{
		{"identifiers", b131Identifiers, []string{"identifiers"}},
		{"indices", b131Indices, []string{"counts"}},
		{"age", b131Age, []string{"works", "citations", "cutoff_year", "age_starts"}},
		{"credit", b131Credit, []string{"papers"}},
		{"normalize", b131Normalize, []string{"reference", "targets"}},
		{"cocitation", b131Cocitation, []string{"papers"}},
		{"coupling", b131Coupling, []string{"papers"}},
		{"overlap", b131Overlap, []string{"works", "citations"}},
		{"diversity", b131Diversity, []string{"categories", "distances", "observations"}},
		{"disruption", b131Disruption, []string{"papers", "focal", "end_year"}},
		{"review", b131Review, []string{"reviews"}},
	} {
		t.Run(q.name, func(t *testing.T) {
			i := al.Inputs{}
			for _, k := range q.keys {
				i[k] = input[q.name+"_"+k]
			}
			before, _ := json.Marshal(i)
			got, e := q.fn(t.Context(), i)
			if e != nil {
				t.Fatal(e)
			}
			x, _ := json.Marshal(got)
			y, _ := json.Marshal(want[q.name])
			if !bytes.Equal(x, y) {
				t.Fatalf("got %s want %s", x, y)
			}
			after, _ := json.Marshal(i)
			if !bytes.Equal(before, after) {
				t.Fatal("mutation")
			}
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			if v, e := q.fn(ctx, i); v != nil || !al.Is(e, al.Canceled) {
				t.Fatalf("canceled %v %v", v, e)
			}
		})
	}
}
func TestBibliographyWave131Refusals(t *testing.T) {
	for _, q := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		raw  string
		code al.Code
	}{
		{b131Identifiers, "{\"identifiers\":[{\"kind\":\"unsupported\",\"value\":\"123\"}]}", al.Invalid},
		{b131Identifiers, "{\"identifiers\":[{\"kind\":\"isbn10\",\"value\":\"\"}]}", al.Invalid},
		{b131Indices, "{\"counts\":[true]}", al.Invalid},
		{b131Indices, "{\"counts\":[-1]}", al.Invalid},
		{b131Indices, "{\"counts\":[0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0]}", al.Limit},
		{b131Age, "{\"works\":[{\"id\":\"a\",\"year\":2020},{\"id\":\"b\",\"year\":2022},{\"id\":\"c\",\"year\":null},{\"id\":\"d\",\"year\":2026}],\"citations\":[{\"citing\":\"b\",\"cited\":\"a\"},{\"citing\":\"a\",\"cited\":\"b\"},{\"citing\":\"d\",\"cited\":\"a\"},{\"citing\":\"c\",\"cited\":\"a\"},{\"citing\":\"z\",\"cited\":\"a\"}],\"cutoff_year\":2024,\"age_starts\":[1,2]}", al.Invalid},
		{b131Age, "{\"works\":[{\"id\":\"a\",\"year\":2020},{\"id\":\"a\",\"year\":2020}],\"citations\":[{\"citing\":\"b\",\"cited\":\"a\"},{\"citing\":\"a\",\"cited\":\"b\"},{\"citing\":\"d\",\"cited\":\"a\"},{\"citing\":\"c\",\"cited\":\"a\"},{\"citing\":\"z\",\"cited\":\"a\"}],\"cutoff_year\":2024,\"age_starts\":[0,2,5]}", al.Conflict},
		{b131Age, "{\"works\":[{\"id\":\"a\",\"year\":2020},{\"id\":\"b\",\"year\":2022},{\"id\":\"c\",\"year\":null},{\"id\":\"d\",\"year\":2026}],\"citations\":[{\"citing\":\"b\",\"cited\":\"a\"},{\"citing\":\"b\",\"cited\":\"a\"}],\"cutoff_year\":2024,\"age_starts\":[0,2,5]}", al.Conflict},
		{b131Credit, "{\"papers\":[{\"id\":\"a\",\"authors\":[],\"citations\":1}]}", al.Invalid},
		{b131Credit, "{\"papers\":[{\"id\":\"a\",\"authors\":[\"u\",\"u\"],\"citations\":1}]}", al.Conflict},
		{b131Normalize, "{\"reference\":[{\"id\":\"r1\",\"field\":\"A\",\"year\":2020,\"citations\":2},{\"id\":\"r2\",\"field\":\"A\",\"year\":2020,\"citations\":6},{\"id\":\"r3\",\"field\":\"B\",\"year\":2020,\"citations\":0}],\"targets\":[{\"id\":\"r1\",\"field\":\"A\",\"year\":2020,\"citations\":2}]}", al.Conflict},
		{b131Normalize, "{\"reference\":[{\"id\":\"r1\",\"field\":\"A\",\"year\":2020,\"citations\":2},{\"id\":\"r2\",\"field\":\"A\",\"year\":2020,\"citations\":6},{\"id\":\"r3\",\"field\":\"B\",\"year\":2020,\"citations\":0}],\"targets\":[{\"id\":\"x\",\"field\":\"A\",\"year\":0,\"citations\":1}]}", al.Invalid},
		{b131Cocitation, "{\"papers\":[{\"id\":\"x\",\"references\":[\"a\",\"a\"]}]}", al.Conflict},
		{b131Cocitation, "{\"papers\":[{\"id\":\"x\",\"references\":[\"x\"]}]}", al.Conflict},
		{b131Coupling, "{\"papers\":[{\"id\":\"p0\",\"references\":[]},{\"id\":\"p1\",\"references\":[]},{\"id\":\"p2\",\"references\":[]},{\"id\":\"p3\",\"references\":[]},{\"id\":\"p4\",\"references\":[]},{\"id\":\"p5\",\"references\":[]},{\"id\":\"p6\",\"references\":[]},{\"id\":\"p7\",\"references\":[]},{\"id\":\"p8\",\"references\":[]},{\"id\":\"p9\",\"references\":[]},{\"id\":\"p10\",\"references\":[]},{\"id\":\"p11\",\"references\":[]},{\"id\":\"p12\",\"references\":[]},{\"id\":\"p13\",\"references\":[]},{\"id\":\"p14\",\"references\":[]},{\"id\":\"p15\",\"references\":[]},{\"id\":\"p16\",\"references\":[]},{\"id\":\"p17\",\"references\":[]},{\"id\":\"p18\",\"references\":[]},{\"id\":\"p19\",\"references\":[]},{\"id\":\"p20\",\"references\":[]},{\"id\":\"p21\",\"references\":[]},{\"id\":\"p22\",\"references\":[]},{\"id\":\"p23\",\"references\":[]},{\"id\":\"p24\",\"references\":[]},{\"id\":\"p25\",\"references\":[]},{\"id\":\"p26\",\"references\":[]},{\"id\":\"p27\",\"references\":[]},{\"id\":\"p28\",\"references\":[]},{\"id\":\"p29\",\"references\":[]},{\"id\":\"p30\",\"references\":[]},{\"id\":\"p31\",\"references\":[]},{\"id\":\"p32\",\"references\":[]},{\"id\":\"p33\",\"references\":[]},{\"id\":\"p34\",\"references\":[]},{\"id\":\"p35\",\"references\":[]},{\"id\":\"p36\",\"references\":[]},{\"id\":\"p37\",\"references\":[]},{\"id\":\"p38\",\"references\":[]},{\"id\":\"p39\",\"references\":[]},{\"id\":\"p40\",\"references\":[]},{\"id\":\"p41\",\"references\":[]},{\"id\":\"p42\",\"references\":[]},{\"id\":\"p43\",\"references\":[]},{\"id\":\"p44\",\"references\":[]},{\"id\":\"p45\",\"references\":[]},{\"id\":\"p46\",\"references\":[]},{\"id\":\"p47\",\"references\":[]},{\"id\":\"p48\",\"references\":[]},{\"id\":\"p49\",\"references\":[]},{\"id\":\"p50\",\"references\":[]},{\"id\":\"p51\",\"references\":[]},{\"id\":\"p52\",\"references\":[]},{\"id\":\"p53\",\"references\":[]},{\"id\":\"p54\",\"references\":[]},{\"id\":\"p55\",\"references\":[]},{\"id\":\"p56\",\"references\":[]},{\"id\":\"p57\",\"references\":[]},{\"id\":\"p58\",\"references\":[]},{\"id\":\"p59\",\"references\":[]},{\"id\":\"p60\",\"references\":[]},{\"id\":\"p61\",\"references\":[]},{\"id\":\"p62\",\"references\":[]},{\"id\":\"p63\",\"references\":[]},{\"id\":\"p64\",\"references\":[]}]}", al.Limit},
		{b131Overlap, "{\"works\":[{\"id\":\"a\",\"authors\":[]}],\"citations\":[]}", al.Invalid},
		{b131Overlap, "{\"works\":[{\"id\":\"a\",\"authors\":[\"u\",\"v\"]},{\"id\":\"b\",\"authors\":[\"u\",\"w\"]},{\"id\":\"c\",\"authors\":[\"z\"]},{\"id\":\"d\",\"authors\":null}],\"citations\":[{\"citing\":\"a\",\"cited\":\"a\"}]}", al.Conflict},
		{b131Diversity, "{\"categories\":[\"a\",\"b\"],\"distances\":[[0,1],[2,0]],\"observations\":[]}", al.Invalid},
		{b131Diversity, "{\"categories\":[\"a\"],\"distances\":[[0]],\"observations\":[\"b\"]}", al.Invalid},
		{b131Disruption, "{\"papers\":[{\"id\":\"f\",\"references\":[\"r1\",\"r2\"],\"year\":2020},{\"id\":\"a\",\"references\":[\"f\"],\"year\":2021},{\"id\":\"b\",\"references\":[\"r1\",\"f\"],\"year\":2022},{\"id\":\"c\",\"references\":[\"r2\"],\"year\":2023},{\"id\":\"d\",\"references\":[],\"year\":2023},{\"id\":\"e\",\"references\":[\"f\"],\"year\":2024}],\"focal\":\"absent\",\"end_year\":2023}", al.Invalid},
		{b131Disruption, "{\"papers\":[{\"id\":\"f\",\"references\":[\"r1\",\"r2\"],\"year\":2020},{\"id\":\"a\",\"references\":[\"f\"],\"year\":2021},{\"id\":\"b\",\"references\":[\"r1\",\"f\"],\"year\":2022},{\"id\":\"c\",\"references\":[\"r2\"],\"year\":2023},{\"id\":\"d\",\"references\":[],\"year\":2023},{\"id\":\"e\",\"references\":[\"f\"],\"year\":2024}],\"focal\":\"f\",\"end_year\":2019}", al.Invalid},
		{b131Disruption, "{\"papers\":[{\"id\":\"f\",\"references\":[\"r1\",\"r2\"],\"year\":2020},{\"id\":\"a\",\"references\":[\"f\"],\"year\":2021},{\"id\":\"b\",\"references\":[\"r1\",\"f\"],\"year\":2022},{\"id\":\"c\",\"references\":[\"r2\"],\"year\":2023},{\"id\":\"d\",\"references\":[],\"year\":2023},{\"id\":\"e\",\"references\":[\"f\"],\"year\":2024},{\"id\":\"early\",\"references\":[\"f\"],\"year\":2019}],\"focal\":\"f\",\"end_year\":2023}", al.Conflict},
		{b131Review, "{\"reviews\":[{\"id\":\"r\",\"studies\":[\"s\",\"s\"]}]}", al.Conflict},
		{b131Review, "{\"reviews\":[{\"id\":\"r\",\"studies\":null},{\"id\":\"r\",\"studies\":[]}]}", al.Conflict},
	} {
		v, e := al.Decode([]byte(q.raw))
		if e != nil {
			t.Fatal(e)
		}
		i := v.(al.Inputs)
		before, _ := json.Marshal(i)
		got, e := q.fn(t.Context(), i)
		if got != nil || !al.Is(e, q.code) {
			t.Fatalf("got %v %v want %s input %s", got, e, q.code, q.raw)
		}
		after, _ := json.Marshal(i)
		if !bytes.Equal(before, after) {
			t.Fatal("mutation on refusal")
		}
	}
}
