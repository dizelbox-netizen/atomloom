package std

import (
	"bytes"
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"testing"
)

func TestMediaWave135Example(t *testing.T) {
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
	d := read("../examples/media-wave135/input.json")
	want := read("../examples/media-wave135/expected.json")
	for _, c := range []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		keys []string
	}{
		{"decode", m135TCDecode, []string{"profile", "timecode"}},
		{"encode", m135TCEncode, []string{"profile", "frame"}},
		{"rescale", m135Rescale, []string{"durations", "numerator", "denominator"}},
		{"project", m135Project, []string{"edits", "cues"}},
		{"compose", m135Compose, []string{"first", "second", "intermediate_id"}},
		{"transitions", m135Transitions, []string{"durations", "protected", "targets", "weights"}},
		{"caption", m135Caption, []string{"tokens", "line_width", "max_lines", "min_duration", "max_duration", "ticks_per_second", "max_chars_per_second", "cue_cost"}},
		{"retime", m135Retime, []string{"cues", "min_gap"}},
		{"packet", m135Packet, []string{"packets"}},
		{"seek", m135Seek, []string{"frame_count", "keyframes", "requests", "cache_capacity"}},
		{"cadence", m135Cadence, []string{"boundaries", "origin", "step_numerator", "step_denominator", "count"}},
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
func TestMediaWave135Refusals(t *testing.T) {
	for _, c := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		raw  string
		code al.Code
	}{
		{m135TCDecode, `{"profile":false,"timecode":"00:01:00;02"}`, al.Invalid},
		{m135TCEncode, `{"profile":false,"frame":35964}`, al.Invalid},
		{m135Rescale, `{"durations":false,"numerator":2,"denominator":3}`, al.Invalid},
		{m135Project, `{"edits":false,"cues":[{"source":"a","start":2,"end":9},{"source":"b","start":21,"end":25},{"source":"c","start":1,"end":4}]}`, al.Invalid},
		{m135Compose, `{"first":false,"second":[{"source":"middle","source_start":2,"source_end":13,"destination_start":0,"destination_end":11,"reverse":true},{"source":"middle","source_start":0,"source_end":4,"destination_start":12,"destination_end":16,"reverse":false}],"intermediate_id":"middle"}`, al.Invalid},
		{m135Transitions, `{"durations":false,"protected":[2,2,3],"targets":[3,4],"weights":[1,2]}`, al.Invalid},
		{m135Caption, `{"tokens":false,"line_width":6,"max_lines":2,"min_duration":1,"max_duration":8,"ticks_per_second":1,"max_chars_per_second":4,"cue_cost":4}`, al.Invalid},
		{m135Retime, `{"cues":false,"min_gap":1}`, al.Invalid},
		{m135Packet, `{"packets":false}`, al.Invalid},
		{m135Seek, `{"frame_count":false,"keyframes":[0,3],"requests":[2,4,1],"cache_capacity":2}`, al.Invalid},
		{m135Cadence, `{"boundaries":false,"origin":-1,"step_numerator":3,"step_denominator":2,"count":7}`, al.Invalid},
		{m135TCDecode, `{"profile":"29.97df","timecode":"00:01:00;00"}`, al.Invalid},
		{m135TCDecode, `{"profile":"59.94df","timecode":"00:01:00;03"}`, al.Invalid},
		{m135TCDecode, `{"profile":"24","timecode":"24:00:00:00"}`, al.Invalid},
		{m135TCEncode, `{"profile":"29.97df","frame":2589408}`, al.Limit},
		{m135Rescale, `{"durations":[1],"numerator":1,"denominator":3}`, al.Invalid},
		{m135Project, `{"edits":[{"source":"a","source_start":0,"source_end":10,"destination_start":0,"destination_end":6,"reverse":false},{"source":"b","source_start":20,"source_end":30,"destination_start":5,"destination_end":12,"reverse":true},{"source":"a","source_start":0,"source_end":4,"destination_start":13,"destination_end":17,"reverse":false}],"cues":[{"source":"a","start":2,"end":9},{"source":"b","start":21,"end":25},{"source":"c","start":1,"end":4}]}`, al.Invalid},
		{m135Transitions, `{"durations":[6,5,7],"protected":[7,2,3],"targets":[3,4],"weights":[1,2]}`, al.Invalid},
		{m135Seek, `{"frame_count":5,"keyframes":[1],"requests":[2,4,1],"cache_capacity":2}`, al.Invalid},
		{m135Cadence, `{"boundaries":[0,2,2],"origin":-1,"step_numerator":3,"step_denominator":2,"count":7}`, al.Invalid},
		{m135Transitions, `{"durations":[257,5,7],"protected":[2,2,3],"targets":[3,4],"weights":[1,2]}`, al.Limit},
		{m135Seek, `{"frame_count":17,"keyframes":[0,3],"requests":[2,4,1],"cache_capacity":2}`, al.Limit},
	} {
		v, e := al.Decode([]byte(c.raw))
		if e != nil {
			t.Fatal(e)
		}
		got, e := c.fn(t.Context(), v.(al.Inputs))
		if got != nil || al.CodeOf(e) != c.code {
			t.Fatalf("%s result=%v got=%v want=%v", c.raw, got, e, c.code)
		}
	}
}
func TestMediaWave135TimecodeBoundaries(t *testing.T) {
	for _, p := range []string{"24", "25", "30", "50", "60", "29.97df", "59.94df"} {
		f, d, e := m135Profile(p)
		if e != nil {
			t.Fatal(e)
		}
		for minute := int64(0); minute < 1440; minute++ {
			start := minute*60*f - d*(minute-minute/10)
			for _, x := range []int64{start - 1, start, start + 1} {
				if x < 0 || x >= m135Day(f, d) {
					continue
				}
				a, e := m135TCEncode(t.Context(), al.Inputs{"profile": p, "frame": x})
				if e != nil {
					t.Fatal(e)
				}
				b, e := m135TCDecode(t.Context(), al.Inputs{"profile": p, "timecode": a.(map[string]any)["timecode"]})
				if e != nil || b.(map[string]any)["frame"] != x {
					t.Fatal(p, x, a, b, e)
				}
			}
		}
	}
}
