package std

import (
	"context"
	"encoding/base64"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestSavedByteToolsGoldens(t *testing.T) {
	blob := func(b ...byte) string { return base64.StdEncoding.EncodeToString(b) }
	data := func(s string) al.Inputs { return al.Inputs{"data": s} }
	frame := func(start, size int64) al.Inputs { return al.Inputs{"start": start, "payload_bytes": size} }
	wire := append([]byte("123456789"), 0xcb, 0xf4, 0x39, 0x26, 0, 0, 0, 1)
	crc := func(frames ...any) al.Inputs {
		return al.Inputs{"data": blob(wire...), "endian": "big", "frames": frames}
	}
	words := func(b []byte, w int64, s bool) al.Inputs {
		return al.Inputs{"data": blob(b...), "width": w, "signed": s, "endian": "little"}
	}
	c := al.Compiler{Atoms: Registry().Snapshot()}
	for _, tc := range []struct {
		name          string
		ok, bad, over al.Inputs
		want          string
	}{
		{"binary.diff_changed_byte_ranges", al.Inputs{"before": blob(0, 1, 2, 3, 4), "after": blob(0, 8, 9, 3, 4, 5)},
			al.Inputs{"before": "AB==", "after": ""}, al.Inputs{"before": blob(make([]byte, savedByteCap+1)...), "after": ""},
			`{"before_bytes":5,"after_bytes":6,"ranges":[{"start":1,"end":3},{"start":5,"end":6}]}`},
		{"binary.decode_fixed_integer_words", words([]byte{0xff, 0xff, 0, 0x80, 0x34, 0x12}, 2, true),
			words([]byte{0}, 2, false), words(make([]byte, 513), 1, false),
			`[{"offset":0,"value_decimal":"-1"},{"offset":2,"value_decimal":"-32768"},{"offset":4,"value_decimal":"4660"}]`},
		{"binary.find_zero_byte_runs", al.Inputs{"data": blob(0, 0, 1, 0, 2, 0, 0, 0), "minimum": int64(2)},
			al.Inputs{"data": "", "minimum": int64(0)}, al.Inputs{"data": blob(make([]byte, savedByteCap+1)...), "minimum": int64(1)},
			`[{"start":0,"end":2},{"start":5,"end":8}]`},
		{"binary.audit_crc32_frames", crc(frame(0, 9), frame(13, 0)), crc(frame(0, 9), frame(12, 0)),
			al.Inputs{"data": blob(make([]byte, savedByteCap+1)...), "endian": "big", "frames": []any{}},
			`{"frame_count":2,"mismatch_ordinals":[1]}`},
		{"text.audit_saved_conflict_markers", al.Inputs{"text": "intro\n<<<<<<< secret\na\n||||||| base\nb\n=======\nc\n>>>>>>> secret\n<<<<<<<\n=======\n>>>>>>>"},
			al.Inputs{"text": "<<<<<<<\n<<<<<<<\n=======\n>>>>>>>"},
			al.Inputs{"text": strings.Repeat("x", savedByteCap+1)},
			`{"regions":[{"start":1,"base":3,"separator":5,"end":7},{"start":8,"base":null,"separator":9,"end":10}]}`},
		{"binary.inspect_unicode_bom", data(blob(0xff, 0xfe, 0, 0, 0x41)), data("AA"), data(blob(make([]byte, savedByteCap+1)...)),
			`{"bom":"UTF-32LE","payload_start":4}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			invoke := func(ctx context.Context, in al.Inputs) (any, error) {
				return c.Invoke(ctx, tc.name+"@1.0.0", in, al.Limits{Steps: 2, Bytes: 2 << 20})
			}
			expected, e := al.Decode([]byte(tc.want))
			if e != nil {
				t.Fatal(e)
			}
			got, e := invoke(t.Context(), tc.ok)
			if e != nil || !reflect.DeepEqual(got, expected) {
				t.Fatalf("got %#v want %#v err=%v", got, expected, e)
			}
			if got, e := invoke(t.Context(), tc.bad); got != nil || !al.Is(e, al.Invalid) {
				t.Fatalf("invalid accepted %#v %v", got, e)
			}
			if got, e := invoke(t.Context(), tc.over); got != nil || !al.Is(e, al.Limit) {
				t.Fatalf("over cap accepted %#v %v", got, e)
			}
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			if got, e := invoke(ctx, tc.ok); got != nil || !al.Is(e, al.Canceled) {
				t.Fatalf("canceled yielded %#v %v", got, e)
			}
		})
	}
}

func TestSavedByteToolsAdditionalEdges(t *testing.T) {
	ctx := t.Context()
	for _, tc := range []struct {
		data, bom string
		offset    int64
	}{
		{"", "", 0}, {"77u/", "UTF-8", 3}, {"/v8=", "UTF-16BE", 2}, {"AAD+/w==", "UTF-32BE", 4}, {"//0=", "", 0},
	} {
		got, e := inspectUnicodeBOM(ctx, al.Inputs{"data": tc.data})
		var value any
		if tc.bom != "" {
			value = tc.bom
		}
		if e != nil || !reflect.DeepEqual(got, al.Inputs{"bom": value, "payload_start": tc.offset}) {
			t.Fatalf("BOM mismatch: %v %v", got, e)
		}
	}
	for _, s := range []string{"=======", "<<<<<<<\n>>>>>>>", "<<<<<<<\n|||||||\n|||||||\n=======\n>>>>>>>"} {
		if got, e := auditConflictMarkers(ctx, al.Inputs{"text": s}); got != nil || !al.Is(e, al.Invalid) {
			t.Fatal("bad markers accepted")
		}
	}
}
