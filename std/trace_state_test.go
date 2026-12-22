package std

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

const traceStateAtom = "trace.decode_tracestate@1.0.0"

func traceStatePair(key, value string) al.Inputs { return al.Inputs{"key": key, "value": value} }

func TestTracestateOrderAndValueBytes(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	spec, ok := c.Atoms.Lookup(traceStateAtom)
	if !ok || spec.Effect != al.Pure || len(spec.Capabilities) != 0 ||
		spec.Output != al.Records || !reflect.DeepEqual(spec.Inputs, al.Ports{"value": al.String}) {
		t.Fatal("unexpected tracestate contract")
	}
	tests := []struct {
		raw  string
		want []any
	}{
		{"", []any{}},
		{" \t, \t,\t ", []any{}},
		{" \tgateway=  opaque  part\t  , \t,0a_*/-@node-a=Case/:~!+ \t, last=1  , ",
			[]any{traceStatePair("gateway", "  opaque  part"), traceStatePair("0a_*/-@node-a", "Case/:~!+"), traceStatePair("last", "1")}},
		{"same=1,same@node=2", []any{traceStatePair("same", "1"), traceStatePair("same@node", "2")}},
		{"abc=   x \t", []any{traceStatePair("abc", "   x")}},
	}
	for _, tc := range tests {
		got, err := c.Invoke(context.Background(), traceStateAtom, al.Inputs{"value": tc.raw}, al.Limits{})
		if err != nil || !reflect.DeepEqual(got, tc.want) {
			t.Errorf("raw %q: got %#v/%v, want %#v", tc.raw, got, err, tc.want)
		}
	}
}

func TestTracestateASCIIValueGrammar(t *testing.T) {
	for i := 0; i <= 127; i++ {
		char := byte(i)
		value := string([]byte{char, 'b'})
		raw := "a=" + value
		got, err := decodeTracestate(al.Inputs{"value": raw})
		if char >= 0x20 && char <= 0x7e && char != '=' && char != ',' {
			want := []any{traceStatePair("a", value)}
			if err != nil || !reflect.DeepEqual(got, want) {
				t.Errorf("printable ASCII 0x%02x not preserved: %#v/%v", char, got, err)
			}
		} else if got != nil || !al.Is(err, al.Invalid) {
			t.Errorf("nonvalue ASCII 0x%02x produced %#v/%v", char, got, err)
		}
	}
}

func TestTracestateStrictRejections(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	for _, tc := range []struct {
		raw  string
		code al.Code
	}{
		{"ok=x,ok=y", al.Conflict}, {"ok=x, ,ok=x", al.Conflict},
		{"ok=x,1simple=y", al.Invalid}, {"ok=x,X=y", al.Invalid},
		{"ok=x,_t@sys=y", al.Invalid}, {"ok=x,t@1sys=y", al.Invalid}, {"ok=x,t@Sys=y", al.Invalid},
		{"ok=x,a.b=z", al.Invalid}, {"ok=x,a@@b=z", al.Invalid}, {"ok=x,a@=z", al.Invalid},
		{"ok=x,@b=z", al.Invalid}, {"ok=x,{=z", al.Invalid}, {"ok=x,=z", al.Invalid},
		{"ok=x,key", al.Invalid}, {"ok=x,key= ", al.Invalid}, {"ok=x,key=x=y", al.Invalid},
		{"ok=x,key =z", al.Invalid}, {"ok=x,key\t=z", al.Invalid},
		{"ok=x,key=\tvalue", al.Invalid}, {"ok=x,key=va\tlue", al.Invalid},
		{"ok=x,key=雪", al.Invalid}, {"ok=x,key=nonbreak\u00a0", al.Invalid},
		{"ok=x,key=\x00", al.Invalid}, {"ok=x,key=value\r", al.Invalid}, {"ok=x,key=value\n", al.Invalid},
		{"ok=x,key=value\x7f", al.Invalid}, {"ok=x,key=value\r\nx", al.Invalid},
		{"ok=x,traceState=synthetic-private-looking-marker", al.Invalid},
	} {
		got, err := c.Invoke(context.Background(), traceStateAtom, al.Inputs{"value": tc.raw}, al.Limits{})
		if got != nil || !al.Is(err, tc.code) {
			t.Errorf("input of %d bytes: got %#v/%v, want %s", len(tc.raw), got, err, tc.code)
		}
		if err != nil && strings.Contains(err.Error(), "synthetic-private-looking-marker") {
			t.Fatal("invalid source data was echoed")
		}
	}
}

func TestTracestateProfileBounds(t *testing.T) {
	check := func(raw string, count int, code al.Code) {
		t.Helper()
		value, err := decodeTracestate(al.Inputs{"value": raw})
		if code != "" {
			if value != nil || !al.Is(err, code) {
				t.Fatalf("input of %d bytes: expected %s and zero records, got %v/%v", len(raw), code, value, err)
			}
			return
		}
		out, ok := value.([]any)
		if err != nil || !ok || len(out) != count {
			t.Fatalf("input of %d bytes: got %d records/%v, expected %d", len(raw), len(out), err, count)
		}
	}
	check(strings.Repeat(",", traceStateMaxMembers-1), 0, "")
	check(strings.Repeat(",", traceStateMaxMembers-1)+"a=v", 1, "")
	check(strings.Repeat(",", traceStateMaxMembers)+"a=v", 0, al.Limit)

	key := strings.Repeat("a", traceStateMaxKey)
	tenant := "1" + strings.Repeat("q", traceStateMaxTenant-1)
	system := strings.Repeat("r", traceStateMaxSystem)
	value := strings.Repeat(" ", traceStateMaxValue-1) + "x"
	check(key+"="+value, 1, "")
	check(key+"a=x", 0, al.Limit)
	check(tenant+"@"+system+"="+value, 1, "")
	check(tenant+"a@r=x", 0, al.Limit)
	check("0@"+system+"a=x", 0, al.Limit)
	check("a="+value+"x", 0, al.Limit)
	check("a="+value+strings.Repeat(" ", 512), 1, "")

	members := make([]string, traceStateMaxMembers)
	for i := range members {
		members[i] = fmt.Sprintf("k%02d%s=%s", i, key[3:], strings.Repeat("w", traceStateMaxValue))
	}
	raw := strings.Join(members, ",")
	if len(raw) != traceStateMaxMembers*(traceStateMaxKey+1+traceStateMaxValue)+traceStateMaxMembers-1 ||
		len(raw) >= traceStateMaxBytes {
		t.Fatal("invalid test fixture size")
	}
	exact := strings.Repeat("\t", traceStateMaxBytes-len(raw)) + raw
	check(exact, traceStateMaxMembers, "")
	check(exact+" ", 0, al.Limit)
	check(strings.Repeat(" ", traceStateMaxBytes), 0, "")
}
