package std

import (
	"context"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

const jsonSeqEncodeAtom = "jsonseq.encode@1.0.0"

func TestJSONSeqEncodeReplay(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	spec, ok := c.Atoms.Lookup(jsonSeqEncodeAtom)
	if !ok || spec.Effect != al.Pure || len(spec.Capabilities) != 0 ||
		spec.Output != al.String || !reflect.DeepEqual(spec.Inputs, al.Ports{"values": al.Array}) {
		t.Fatal("unexpected JSON sequence encoder contract")
	}
	values := []any{al.Inputs{"z": []any{}, "a": "😀\x1e\n\r<&\u2028\u2029"},
		int64(-9223372036854775808), int64(9223372036854775807), false, true,
		nil, "", al.Inputs{}, []any{false, nil, int64(0)}, false}
	want := frameJSONSeq(`{"a":"😀\u001e\n\r\u003c\u0026\u2028\u2029","z":[]}`) +
		frameJSONSeq("-9223372036854775808") + frameJSONSeq("9223372036854775807") +
		frameJSONSeq("false") + frameJSONSeq("true") + frameJSONSeq("null") +
		frameJSONSeq(`""`) + frameJSONSeq("{}") + frameJSONSeq("[false,null,0]") + frameJSONSeq("false")
	for _, tc := range []struct {
		values []any
		want   string
	}{{values, want}, {[]any{}, ""}} {
		var last any
		for range 8 {
			got, err := c.Invoke(context.Background(), jsonSeqEncodeAtom, al.Inputs{"values": tc.values}, al.Limits{})
			if err != nil || got != tc.want {
				t.Fatalf("encoding mismatch: %#v / %v, want %q", got, err, tc.want)
			}
			last = got
		}
		got, err := c.Invoke(context.Background(), jsonSeqAtom, al.Inputs{"text": last}, al.Limits{})
		if err != nil || !reflect.DeepEqual(got, tc.values) {
			t.Fatalf("replay mismatch: %#v / %v", got, err)
		}
	}
}

func TestJSONSeqEncodeBounds(t *testing.T) {
	units := func(n int) []any {
		val := make([]any, n)
		for i := range val {
			val[i] = int64(0)
		}
		return val
	}
	nest := func(depth int) any {
		var v any = int64(0)
		for range depth - 1 {
			v = []any{v}
		}
		return v
	}
	long := strings.Repeat("x", jsonSeqMaxRecord-2)
	transcript := func(delta int) []any {
		return []any{long, long, long, strings.Repeat("x", jsonSeqMaxRecord-10+delta)}
	}
	tests := []struct {
		name    string
		yes, no []any
	}{
		{"depth", []any{nest(47)}, []any{nest(48)}},
		{"frames", units(jsonSeqMaxItems), units(jsonSeqMaxItems + 1)},
		{"nodes", []any{units(16000), units(jsonIntakeMaxNodes - 16002)}, []any{units(16000), units(jsonIntakeMaxNodes - 16001)}},
		{"body bytes", []any{long}, []any{long + "x"}},
		{"escaped body bytes", []any{strings.Repeat("&", (jsonSeqMaxRecord-2)/6) + strings.Repeat("z", (jsonSeqMaxRecord-2)%6)}, []any{strings.Repeat("&", (jsonSeqMaxRecord-2)/6+1)}},
		{"transcript bytes", transcript(0), transcript(1)},
	}
	c := al.Compiler{Atoms: Registry().Snapshot()}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			result, err := c.Invoke(ctx, jsonSeqEncodeAtom, al.Inputs{"values": tc.yes}, al.Limits{})
			if err != nil {
				t.Fatalf("boundary refused: %v", err)
			}
			if tc.name == "transcript bytes" && len(result.(string)) != jsonSeqMaxInput {
				t.Fatalf("broken transcript boundary: %d", len(result.(string)))
			}
			replayed, err := c.Invoke(ctx, jsonSeqAtom, al.Inputs{"text": result}, al.Limits{})
			if err != nil || !reflect.DeepEqual(replayed, tc.yes) {
				t.Fatalf("valid boundary could not replay: %v", err)
			}
			if tc.name == "depth" {
				refused, err := encodeJSONSeq(al.Inputs{"values": tc.no})
				if refused != nil || !al.Is(err, al.Limit) {
					t.Fatalf("native depth preflight returned zero=%v error=%v", refused == nil, err)
				}
			}
			refused, err := c.Invoke(ctx, jsonSeqEncodeAtom, al.Inputs{"values": tc.no}, al.Limits{})
			if refused != nil || !al.Is(err, al.Limit) {
				t.Fatalf("one over returned zero=%v error=%v", refused == nil, err)
			}
		})
	}
}

func TestJSONSeqEncodeInvalidHandlerValues(t *testing.T) {
	var nilMap al.Inputs
	var nilArray []any
	cycle := al.Inputs{}
	cycle["self"] = cycle
	for i, tc := range []struct {
		value any
		code  al.Code
	}{
		{nilArray, al.Invalid}, {false, al.Invalid}, {[]any{"safe", float64(1)}, al.Invalid},
		{[]any{int(1)}, al.Invalid}, {[]any{map[string]string{}}, al.Invalid},
		{[]any{nilMap}, al.Invalid}, {[]any{nilArray}, al.Invalid}, {[]any{"\xff"}, al.Invalid},
		{[]any{al.Inputs{"\xff": "safe"}}, al.Invalid}, {[]any{cycle}, al.Limit},
	} {
		got, err := encodeJSONSeq(al.Inputs{"values": tc.value})
		if got != nil || !al.Is(err, tc.code) {
			t.Errorf("case %d returned nil=%v error=%v", i, got == nil, err)
		}
	}
}
