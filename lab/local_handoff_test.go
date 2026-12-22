package lab

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"strings"
	"sync/atomic"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func reviewedHandoffFixture(t *testing.T) (al.Snapshot, LocalHandoffSources, string, *atomic.Int32) {
	t.Helper()
	var r al.Registry
	count := new(atomic.Int32)
	if e := r.Register(al.Func{
		Descriptor: al.Spec{Name: "review.echo", Version: "1.0.0", Inputs: al.Ports{"value": al.Int}, Output: al.Int, Effect: al.Pure},
		Apply: func(_ context.Context, in al.Inputs) (any, error) {
			count.Add(1)
			if in["value"] == int64(math.MinInt64) {
				t.Error("verifier ran the intended job")
			}
			return in["value"], nil
		},
	}); e != nil {
		t.Fatal(e)
	}
	if e := r.Register(al.Func{
		Descriptor: al.Spec{Name: "review.blocked", Version: "1.0.0", Inputs: al.Ports{"value": al.Int}, Output: al.Int, Effect: al.Write, Capabilities: []string{"fixture.write"}},
		Apply: func(context.Context, al.Inputs) (any, error) {
			t.Error("verifier invoked an unsupported effect")
			return nil, nil
		},
	}); e != nil {
		t.Fatal(e)
	}
	s := r.Snapshot()
	candidate := []byte(`{"schema":1,"name":"reviewed_echo","inputs":{"n":"int64"},"steps":[{"id":"echo","use":"review.echo@1.0.0","with":{"value":{"ref":"inputs.n"}}}],"outputs":{"result":{"ref":"steps.echo"}}}`)
	job := append([]byte(`{"schema":1,"id":"private-synthetic-job","inputs":{"n":-9223372036854775808},"max_attempts":2,"formula":`), candidate...)
	job = append(job, '}')
	input := LocalHandoffSources{
		Contract:  []byte(`{"description":"private synthetic normalization","inputs":{"n":"int64"},"outputs":{"result":"int64"},"allow":["review.echo@1.0.0"]}`),
		Candidate: candidate,
		Oracle:    []byte(`[{"case_id":"private-oracle-a","input":{"n":9223372036854775807},"expected":{"result":9223372036854775807}},{"case_id":"private-oracle-b","input":{"n":5},"expected":{"result":5}}]`),
		Job:       job,
	}
	p, e := (al.Compiler{Atoms: s}).CompileJSON(candidate)
	if e != nil {
		t.Fatal(e)
	}
	reviewHandoffFixture(t, &input, p.Hash())
	return s, input, p.Hash(), count
}

func reviewHandoffFixture(t *testing.T, input *LocalHandoffSources, plan string) string {
	t.Helper()
	review := LocalHandoffReview{
		Schema: 1, Purpose: LocalHandoffPurpose, ContractSHA256: chainDigest(input.Contract),
		CandidateSHA256: chainDigest(input.Candidate), OracleSHA256: chainDigest(input.Oracle),
		JobSHA256: chainDigest(input.Job), PlanSHA256: plan,
	}
	var e error
	input.Review, e = json.Marshal(review)
	if e != nil {
		t.Fatal(e)
	}
	return chainDigest(input.Review)
}

func TestVerifyLocalHandoffExecutesOnlyDistinctOracle(t *testing.T) {
	ctx := context.Background()
	s, source, plan, calls := reviewedHandoffFixture(t)
	pin := chainDigest(source.Review)
	got, e := VerifyLocalHandoff(ctx, s, source, pin)
	want := LocalHandoffReport{"review_checked", plan, pin, 2}
	if e != nil || got != want || calls.Load() != 2 {
		t.Fatalf("verification %+v %v, calls %d", got, e, calls.Load())
	}
	raw, e := json.Marshal(got)
	if e != nil {
		t.Fatal(e)
	}
	for _, secret := range []string{"private-synthetic-job", "private-oracle", "private synthetic normalization", "-9223372036854775808", "9223372036854775807", "review.echo", "reviewed_echo"} {
		if bytes.Contains(raw, []byte(secret)) {
			t.Fatal("result contained a raw source or private label")
		}
	}
	// A semantically identical candidate in a differently formatted Job
	// is accepted only if the owner reviewed the new exact job bytes.
	moved := source
	moved.Job = bytes.Replace(moved.Job, []byte(`"formula":`), []byte(`"formula": `), 1)
	calls.Store(0)
	if _, e := VerifyLocalHandoff(ctx, s, moved, pin); !al.Is(e, al.Conflict) || calls.Load() != 0 {
		t.Fatalf("unreviewed respelling: %v calls=%d", e, calls.Load())
	}
	movedPin := reviewHandoffFixture(t, &moved, plan)
	if got, e := VerifyLocalHandoff(ctx, s, moved, movedPin); e != nil || got.PlanSHA256 != plan || calls.Load() != 2 {
		t.Fatalf("reviewed respelling %+v %v calls=%d", got, e, calls.Load())
	}
}

func TestVerifyLocalHandoffPreflightsEveryArtifactBeforeInvocation(t *testing.T) {
	ctx := context.Background()
	s, source, plan, calls := reviewedHandoffFixture(t)
	pin := chainDigest(source.Review)
	for _, tc := range []struct {
		name   string
		edit   func(*LocalHandoffSources)
		rebind bool
		code   al.Code
	}{
		{"raw contract", func(src *LocalHandoffSources) { src.Contract = append(bytes.Clone(src.Contract), ' ') }, false, al.Conflict},
		{"raw candidate", func(src *LocalHandoffSources) { src.Candidate = append(bytes.Clone(src.Candidate), ' ') }, false, al.Conflict},
		{"raw oracle", func(src *LocalHandoffSources) { src.Oracle = append(bytes.Clone(src.Oracle), ' ') }, false, al.Conflict},
		{"raw job", func(src *LocalHandoffSources) {
			src.Job = bytes.Replace(src.Job, []byte(`"max_attempts":2`), []byte(`"max_attempts":1`), 1)
		}, false, al.Conflict},
		{"raw review", func(src *LocalHandoffSources) { src.Review = append(bytes.Clone(src.Review), ' ') }, false, al.Conflict},
		{"different job formula", func(src *LocalHandoffSources) {
			src.Job = bytes.Replace(src.Job, []byte(`{"ref":"steps.echo"}`), []byte(`{"ref":"inputs.n"}`), 1)
		}, true, al.Conflict},
		{"overlapping normalized input", func(src *LocalHandoffSources) {
			src.Job = bytes.Replace(src.Job, []byte(`{"n":-9223372036854775808}`), []byte(`{ "n":5 }`), 1)
		}, true, al.Conflict},
		{"job wrong type", func(src *LocalHandoffSources) {
			src.Job = bytes.Replace(src.Job, []byte(`-9223372036854775808`), []byte(`"wrong"`), 1)
		}, true, al.Invalid},
		{"invalid job id", func(src *LocalHandoffSources) {
			src.Job = bytes.Replace(src.Job, []byte(`"private-synthetic-job"`), []byte(`"../job"`), 1)
		}, true, al.Invalid},
		{"unsupported attempt count", func(src *LocalHandoffSources) {
			src.Job = bytes.Replace(src.Job, []byte(`"max_attempts":2`), []byte(`"max_attempts":0`), 1)
		}, true, al.Invalid},
		{"effectful contract", func(src *LocalHandoffSources) {
			src.Contract = bytes.Replace(src.Contract, []byte(`"review.echo@1.0.0"`), []byte(`"review.blocked@1.0.0"`), 1)
		}, true, al.Denied},
		{"unallowlisted job version", func(src *LocalHandoffSources) {
			src.Job = bytes.Replace(src.Job, []byte(`"review.echo@1.0.0"`), []byte(`"review.echo@2.0.0"`), 1)
		}, true, al.Denied},
		{"missing oracle", func(src *LocalHandoffSources) { src.Oracle = []byte(`[]`) }, true, al.Invalid},
		{"unexpected oracle value", func(src *LocalHandoffSources) {
			src.Oracle = bytes.Replace(src.Oracle, []byte(`"case_id":"private-oracle-a"`), []byte(`"case_id":"private-oracle-a","unexpected":null`), 1)
		}, true, al.Invalid},
		{"too large", func(src *LocalHandoffSources) { src.Review = bytes.Repeat([]byte(" "), MaxHandoffReviewBytes+1) }, false, al.Limit},
	} {
		t.Run(tc.name, func(t *testing.T) {
			modified := source
			tc.edit(&modified)
			check := pin
			if tc.rebind {
				check = reviewHandoffFixture(t, &modified, plan)
			}
			if out, e := VerifyLocalHandoff(ctx, s, modified, check); out != (LocalHandoffReport{}) || !al.Is(e, tc.code) || calls.Load() != 0 {
				t.Fatalf("report %+v error %v want %s calls %d", out, e, tc.code, calls.Load())
			}
		})
	}
	for _, raw := range [][]byte{
		append([]byte(`{"schema":1,`), source.Review[1:]...),
		bytes.Replace(source.Review, []byte(`"purpose":"pure-local-worker-handoff"`), []byte(`"purpose":null`), 1),
		bytes.Replace(source.Review, []byte(`"schema":1`), []byte(`"schema":2`), 1),
	} {
		bad := source
		bad.Review = raw
		if out, e := VerifyLocalHandoff(ctx, s, bad, chainDigest(raw)); out != (LocalHandoffReport{}) || !al.Is(e, al.Invalid) || calls.Load() != 0 {
			t.Fatalf("bad review %+v %v", out, e)
		}
	}
	wrongPlan := source
	check := reviewHandoffFixture(t, &wrongPlan, strings.Repeat("0", 64))
	if _, e := VerifyLocalHandoff(ctx, s, wrongPlan, check); !al.Is(e, al.Conflict) || calls.Load() != 0 {
		t.Fatalf("wrong plan ran handler: %v", e)
	}
	wrongOracle := source
	wrongOracle.Oracle = bytes.Replace(wrongOracle.Oracle, []byte(`"expected":{"result":9223372036854775807}`), []byte(`"expected":{"result":9223372036854775806}`), 1)
	check = reviewHandoffFixture(t, &wrongOracle, plan)
	if out, e := VerifyLocalHandoff(ctx, s, wrongOracle, check); out != (LocalHandoffReport{}) || !al.Is(e, al.Invalid) || calls.Load() != 1 {
		t.Fatalf("wrong oracle did not fail after only that case: %+v %v calls %d", out, e, calls.Load())
	}
}
