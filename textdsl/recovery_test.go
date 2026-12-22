package textdsl

import (
	"bytes"
	"context"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

const recoveryHead = "loom 1; formula recovery; input n: int64;\n"
const recoveryTail = " output result=$steps.x;"

func TestTextRecoveryCanonicalParity(t *testing.T) {
	const source = `loom 1; formula recovery; input n: int64;
retry tried attempts 3 delay_ms 5# comment
  then integer.add@1.0.0(left=$inputs.n, right=0);
fallback x first integer.add@1.0.0 else integer.multiply@1.0.0(left=$steps.tried, right=0);
output result=$steps.x;`
	const document = `{
		"schema":1,"name":"recovery","inputs":{"n":"int64"},
		"steps":[
			{"id":"tried","use":"integer.add@1.0.0","with":{"left":{"ref":"inputs.n"},"right":{"value":0}},
			 "control":{"op":"retry","attempts":3,"delay_ms":5}},
			{"id":"x","use":"integer.add@1.0.0","with":{"left":{"ref":"steps.tried"},"right":{"value":0}},
			 "control":{"op":"fallback","cases":{"else":"integer.multiply@1.0.0"}}}
		],"outputs":{"result":{"ref":"steps.x"}}
	}`
	c := al.Compiler{Atoms: std.Registry().Snapshot()}
	fromJSON, err := c.CompileJSON([]byte(document))
	if err != nil {
		t.Fatal(err)
	}
	fromText := compileRecoveryText(t, c, source)
	if fromText.Hash() != fromJSON.Hash() || !bytes.Equal(fromText.Canonical(), fromJSON.Canonical()) {
		t.Fatalf("text differs from native JSON:\n%s\n%s", fromText.Canonical(), fromJSON.Canonical())
	}
	for _, plan := range []*al.Plan{fromText, fromJSON} {
		out, err := plan.Run(context.Background(), al.Inputs{"n": int64(math.MaxInt64)})
		if err != nil || out["result"] != int64(math.MaxInt64) {
			t.Fatalf("expected exact result without alternate branch, got %#v (%v)", out, err)
		}
	}
	zero := compileRecoveryText(t, c, strings.Replace(source, "delay_ms 5", "delay_ms 0", 1))
	omitted := compileRecoveryText(t, c, strings.Replace(source, "delay_ms 5", "", 1))
	if zero.Hash() != omitted.Hash() || !bytes.Equal(zero.Canonical(), omitted.Canonical()) || zero.Hash() == fromText.Hash() {
		t.Fatal("omitted and explicit zero delay must be the same native plan, distinct from a positive delay")
	}
}

func TestTextRecoveryMalformedDeclarations(t *testing.T) {
	const call = " then integer.add@1.0.0(left=1,right=2);"
	for _, tc := range []struct {
		statement string
		code      al.Code
	}{
		{"retry x attempts 0" + call, al.Limit},
		{"retry x attempts 11" + call, al.Limit},
		{"retry x attempts 999999999999999999999" + call, al.Limit},
		{"retry x attempts 2 delay_ms 60001" + call, al.Limit},
		{"retry x attempts 2 delay_ms 999999999999999999999" + call, al.Limit},
		{"retry x attempts 1.5" + call, al.Invalid},
		{"retry x attempts -1" + call, al.Invalid},
		{"retry x attempts +1" + call, al.Invalid},
		{"retry x attempts 01" + call, al.Invalid},
		{"retry x attempts $inputs.n" + call, al.Invalid},
		{"retry x attempts \"1\"" + call, al.Invalid},
		{"retry x attempts1" + call, al.Invalid},
		{"retry x attempts 1then integer.add@1.0.0(left=1,right=2);", al.Invalid},
		{"retry x attempts 2 delay_ms 00" + call, al.Invalid},
		{"retry x attempts 2 delay_ms -1" + call, al.Invalid},
		{"retry x attempts 2 delay_ms 0.0" + call, al.Invalid},
		{"retry x attempts 2 delay_ms $inputs.n" + call, al.Invalid},
		{"retry x attempts 2 delay_ms" + call, al.Invalid},
		{"retry x attempts 2 delay_ms 1 delay_ms 1" + call, al.Invalid},
		{"retry x delay_ms 1" + call, al.Invalid},
		{"retry x attempts 2 integer.add@1.0.0(left=1,right=2);", al.Invalid},
		{"retry x attempts 1 then integer.add(left=1,right=2);", al.Version},
		{"fallback x then integer.add@1.0.0 else integer.multiply@1.0.0(left=1,right=2);", al.Invalid},
		{"fallback x first integer.add@1.0.0(left=1,right=2);", al.Invalid},
		{"fallback x first integer.add@1.0.0 else (left=1,right=2);", al.Version},
		{"fallback x first integer.add@1.0.0 else integer.multiply(left=1,right=2);", al.Version},
		{"fallback x first integer.add@1.0.0 else integer.multiply@1.0.0 else integer.add@1.0.0(left=1,right=2);", al.Invalid},
		{"fallback x first integer.add@1.0.0 else integer.multiply@1.0.0(left=1,left=2);", al.Invalid},
	} {
		t.Run(tc.statement, func(t *testing.T) {
			_, err := Parse([]byte(recoveryHead + tc.statement + recoveryTail))
			if !al.Is(err, tc.code) || !strings.Contains(err.Error(), "parse line 2, column ") {
				t.Fatalf("wanted %s and source coordinates, got %v", tc.code, err)
			}
		})
	}
}

type recoveryClock struct{ slept []time.Duration }

func (*recoveryClock) Now() time.Time { return time.Unix(0, 0) }
func (c *recoveryClock) Sleep(ctx context.Context, d time.Duration) error {
	c.slept = append(c.slept, d)
	return ctx.Err()
}

func compileRecoveryText(t *testing.T, c al.Compiler, source string) *al.Plan {
	t.Helper()
	f, err := Parse([]byte(source))
	if err != nil {
		t.Fatal(err)
	}
	p, err := c.Compile(f)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func recoveryAtom(name string, effect al.Effect, output al.Kind, apply func(context.Context, al.Inputs) (any, error)) al.Func {
	s := al.Spec{Name: name, Version: "1.0.0", Inputs: al.Ports{"when": al.Int}, Output: output, Effect: effect}
	if effect != al.Pure {
		s.Capabilities = []string{"fixture.read"}
	}
	return al.Func{Descriptor: s, Apply: apply}
}

func TestTextRecoveryUsesNativeTemporaryAndLimits(t *testing.T) {
	const retry = "retry x attempts 3 delay_ms 5 then fixture.main@1.0.0(when=$inputs.n);"
	const fallback = "fallback x first fixture.main@1.0.0 else fixture.backup@1.0.0(when=$inputs.n);"
	const max = "retry x attempts 10 delay_ms 60000 then fixture.main@1.0.0(when=$inputs.n);"
	maxSleeps := make([]time.Duration, 9)
	for i := range maxSleeps {
		maxSleeps[i] = 60 * time.Second << i
	}
	for _, tc := range []struct {
		name, statement   string
		mainCode, alt     al.Code
		failures, cap     int
		wantMain, wantAlt int
		wantCode          al.Code
		wantSleeps        []time.Duration
	}{
		{name: "retry recovers", statement: retry, mainCode: al.Temporary, failures: 2, wantMain: 3, wantSleeps: []time.Duration{5 * time.Millisecond, 10 * time.Millisecond}},
		{name: "retry exhausts", statement: retry, mainCode: al.Temporary, failures: 3, wantMain: 3, wantCode: al.Temporary, wantSleeps: []time.Duration{5 * time.Millisecond, 10 * time.Millisecond}},
		{name: "zero extra attempts", statement: "retry x attempts 1 delay_ms 60000 then fixture.main@1.0.0(when=$inputs.n);", mainCode: al.Temporary, failures: 1, wantMain: 1, wantCode: al.Temporary},
		{name: "maximum native literals", statement: max, mainCode: al.Temporary, failures: 10, wantMain: 10, wantCode: al.Temporary, wantSleeps: maxSleeps},
		{name: "runtime retry budget", statement: max, mainCode: al.Temporary, failures: 10, cap: 1, wantMain: 2, wantCode: al.Limit, wantSleeps: []time.Duration{time.Minute}},
		{name: "fallback recovers", statement: fallback, mainCode: al.Temporary, failures: 1, wantMain: 1, wantAlt: 1},
		{name: "fallback success is lazy", statement: fallback, wantMain: 1},
		{name: "fallback never retries alternate", statement: fallback, mainCode: al.Temporary, failures: 1, alt: al.Temporary, wantMain: 1, wantAlt: 1, wantCode: al.Temporary},
		{name: "fallback propagates alternate failure", statement: fallback, mainCode: al.Temporary, failures: 1, alt: al.Invalid, wantMain: 1, wantAlt: 1, wantCode: al.Invalid},
		{name: "retry propagates invalid", statement: retry, mainCode: al.Invalid, failures: 1, wantMain: 1, wantCode: al.Invalid},
		{name: "retry propagates canceled", statement: retry, mainCode: al.Canceled, failures: 1, wantMain: 1, wantCode: al.Canceled},
		{name: "fallback propagates invalid", statement: fallback, mainCode: al.Invalid, failures: 1, wantMain: 1, wantCode: al.Invalid},
		{name: "fallback propagates unavailable", statement: fallback, mainCode: al.Unavailable, failures: 1, wantMain: 1, wantCode: al.Unavailable},
		{name: "fallback propagates canceled", statement: fallback, mainCode: al.Canceled, failures: 1, wantMain: 1, wantCode: al.Canceled},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var r al.Registry
			main, backup := 0, 0
			for _, atom := range []al.Func{
				recoveryAtom("fixture.main", al.Pure, al.Int, func(_ context.Context, in al.Inputs) (any, error) {
					main++
					if main <= tc.failures {
						return nil, al.Reject(tc.mainCode)
					}
					return in["when"], nil
				}),
				recoveryAtom("fixture.backup", al.Pure, al.Int, func(_ context.Context, in al.Inputs) (any, error) {
					backup++
					if tc.alt != "" {
						return nil, al.Reject(tc.alt)
					}
					return in["when"], nil
				}),
			} {
				if err := r.Register(atom); err != nil {
					t.Fatal(err)
				}
			}
			p := compileRecoveryText(t, al.Compiler{Atoms: r.Snapshot()}, recoveryHead+tc.statement+recoveryTail)
			clock := &recoveryClock{}
			out, err := p.Execute(context.Background(), al.Inputs{"n": int64(math.MaxInt64)}, al.Limits{
				Retries: tc.cap, Clock: clock, Jitter: func(d time.Duration) time.Duration { return d },
			})
			if main != tc.wantMain || backup != tc.wantAlt || !slices.Equal(clock.slept, tc.wantSleeps) {
				t.Fatalf("main=%d alternate=%d waits=%v (%v)", main, backup, clock.slept, err)
			}
			if tc.wantCode == "" {
				if err != nil || out["result"] != int64(math.MaxInt64) {
					t.Fatalf("want exact success, got %#v (%v)", out, err)
				}
			} else if !al.Is(err, tc.wantCode) || out != nil {
				t.Fatalf("want %s and no output, got %#v (%v)", tc.wantCode, out, err)
			}
		})
	}
}

func TestTextRecoveryRespectsNativeEffectsAndTypes(t *testing.T) {
	var r al.Registry
	calls := 0
	never := func(context.Context, al.Inputs) (any, error) { calls++; return nil, al.Reject(al.Failed) }
	for _, atom := range []al.Func{
		recoveryAtom("fixture.pure", al.Pure, al.Int, never),
		recoveryAtom("fixture.out", al.Pure, al.String, never),
		recoveryAtom("fixture.read", al.Read, al.Int, never),
		recoveryAtom("fixture.write", al.Write, al.Int, never),
	} {
		if err := r.Register(atom); err != nil {
			t.Fatal(err)
		}
	}
	pure := al.Compiler{Atoms: r.Snapshot()}
	effectEnabled := al.Compiler{Atoms: r.Snapshot(), Allow: map[al.Effect]bool{al.Read: true, al.Write: true}}
	const reads = "retry x attempts 2 then fixture.read@1.0.0(when=$inputs.n);"
	const backupRead = "fallback x first fixture.pure@1.0.0 else fixture.read@1.0.0(when=$inputs.n);"
	for _, tc := range []struct {
		statement string
		compiler  al.Compiler
		code      al.Code
	}{
		{reads, pure, al.Denied},
		{backupRead, pure, al.Denied},
		{"retry x attempts 2 then fixture.write@1.0.0(when=$inputs.n);", effectEnabled, al.Denied},
		{"fallback x first fixture.pure@1.0.0 else fixture.write@1.0.0(when=$inputs.n);", effectEnabled, al.Denied},
		{"fallback x first fixture.pure@1.0.0 else fixture.out@1.0.0(when=$inputs.n);", pure, al.Invalid},
		{"fallback x first fixture.pure@1.0.0 else fixture.pure@1.1.0(when=$inputs.n);", pure, al.Version},
		{"retry x attempts 2 then fixture.pure@1.0.0(when=\"wrong\");", pure, al.Invalid},
	} {
		f, err := Parse([]byte(recoveryHead + tc.statement + recoveryTail))
		if err != nil {
			t.Fatal(err)
		}
		if _, err = tc.compiler.Compile(f); !al.Is(err, tc.code) || calls != 0 {
			t.Fatalf("wanted %s before invocation, got %v (calls=%d)", tc.code, err, calls)
		}
	}
	// Parsing binds only existing Control objects. Explicit native Allow retains
	// its existing read support, while the stock pure compiler denies reads.
	// The native runtime still requires a host guard, regardless of authoring.
	for _, source := range []string{reads, strings.Replace(backupRead, "first fixture.pure", "first fixture.read", 1)} {
		readPlan := compileRecoveryText(t, effectEnabled, recoveryHead+source+recoveryTail)
		if _, err := readPlan.Run(context.Background(), al.Inputs{"n": int64(1)}); !al.Is(err, al.Denied) || calls != 0 {
			t.Fatalf("read ran without host guard, got %v (calls=%d)", err, calls)
		}
	}
}
