package std

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	testTraceID  = "000001091e000000000000000000003f"
	testParentID = "0000048000000042"
	traceAtom    = "trace.decode_traceparent@1.0.0"
)

func TestTraceparentV00FlagsAndIdentity(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	spec, ok := c.Atoms.Lookup(traceAtom)
	if !ok || spec.Effect != al.Pure || len(spec.Capabilities) != 0 ||
		spec.Output != al.Object || !reflect.DeepEqual(spec.Inputs, al.Ports{"value": al.String}) {
		t.Fatal("unexpected traceparent atom contract")
	}
	for raw := 0; raw < 256; raw++ {
		value := fmt.Sprintf("00-%s-%s-%02x", testTraceID, testParentID, raw)
		want := al.Inputs{
			"version": "00", "trace_id": testTraceID, "parent_id": testParentID,
			"trace_flags": int64(raw), "sampled": raw%2 == 1,
		}
		got, err := c.Invoke(context.Background(), traceAtom, al.Inputs{"value": value}, al.Limits{})
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("flags %02x: got %v/%v, want %v", raw, got, err, want)
		}
	}
}

func TestTraceparentV00StrictRejections(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	base := "00-" + testTraceID + "-" + testParentID + "-01"
	for _, tc := range []struct {
		value string
		code  al.Code
	}{
		{"", al.Invalid}, {base + " ", al.Invalid}, {"\t" + base, al.Invalid},
		{base + "\r\n", al.Invalid}, {"traceparent:" + base, al.Invalid},
		{base[:54], al.Invalid}, {base + "-01", al.Invalid}, {base + "," + base, al.Invalid},
		{strings.ReplaceAll(base, "-", "_"), al.Invalid},
		{"00-" + strings.Repeat("0", 32) + "-" + testParentID + "-01", al.Invalid},
		{"00-" + testTraceID + "-" + strings.Repeat("0", 16) + "-01", al.Invalid},
		{strings.Replace(base, "003f", "003F", 1), al.Invalid},
		{strings.Replace(base, testParentID, "A"+testParentID[1:], 1), al.Invalid},
		{base[:53] + "0G", al.Invalid}, {base[:53] + "1\xc0", al.Invalid},
		{base[:53] + "0\x00", al.Invalid},
		{"ff" + base[2:], al.Invalid}, {"FF" + base[2:], al.Invalid},
		{"fA" + base[2:], al.Invalid}, {"01" + base[2:] + "-f0", al.Invalid},
		{"01" + base[2:], al.Version}, {"fe" + base[2:], al.Version},
		{strings.Repeat("not-to-echo", 8192), al.Invalid},
	} {
		got, err := c.Invoke(context.Background(), traceAtom, al.Inputs{"value": tc.value}, al.Limits{})
		if got != nil || !al.Is(err, tc.code) {
			t.Errorf("input of %d bytes: got %v/%v, want %s", len(tc.value), got, err, tc.code)
		}
		if err != nil && strings.Contains(err.Error(), "not-to-echo") {
			t.Fatal("rejected source value leaked")
		}
	}
	for _, invalid := range []al.Inputs{
		{}, {"value": int64(1)}, {"value": base, "source": "not-to-echo"},
	} {
		if got, err := c.Invoke(context.Background(), traceAtom, invalid, al.Limits{}); got != nil || !al.Is(err, al.Invalid) {
			t.Errorf("invalid input contract produced %v/%v", got, err)
		}
	}
}
