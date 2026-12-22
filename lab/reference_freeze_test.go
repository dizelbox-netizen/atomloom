package lab

import (
	"bytes"
	"context"
	"slices"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestFrozenReferenceDraft(t *testing.T) {
	ctx := context.Background()
	s := std.Registry().Snapshot()
	c, traces, checks := referenceDraftTestFixture()
	c.Description = "private-contract-description"
	raw, pin, e := FreezeReferenceDraft(ctx, s, c, traces, checks)
	if e != nil || !validDigest(pin) {
		t.Fatal(e, pin)
	}
	for _, secret := range []string{"private-", "雪", "check-astral"} {
		if bytes.Contains(raw, []byte(secret)) {
			t.Fatal("raw fixture leaked", secret)
		}
	}
	slices.Reverse(c.Allow)
	slices.Reverse(traces)
	slices.Reverse(checks)
	more, pin2, e := FreezeReferenceDraft(ctx, s, c, traces, checks)
	if e != nil || pin != pin2 || !bytes.Equal(raw, more) {
		t.Fatal(e, pin, pin2)
	}
	f, e := OpenReferenceDraft(s, raw, pin)
	if e != nil {
		t.Fatal(e)
	}
	fresh := []Scenario{{ID: "additional", Family: "another-group", Input: al.Inputs{"title": " 🇩🇪 "}, Expected: al.Inputs{"normalized": "🇩🇪", "count": int64(2)}}}
	if report, e := f.Verify(ctx, fresh); e != nil || report.Cases != 1 || report.Status != "draft" {
		t.Fatal(report, e)
	}
	for _, prior := range []Scenario{
		{ID: traces[0].ID, Family: fresh[0].Family, Input: fresh[0].Input, Expected: fresh[0].Expected},
		{ID: fresh[0].ID, Family: traces[0].Family, Input: fresh[0].Input, Expected: fresh[0].Expected},
		{ID: fresh[0].ID, Family: checks[0].Family, Input: fresh[0].Input, Expected: fresh[0].Expected},
		{ID: fresh[0].ID, Family: fresh[0].Family, Input: checks[0].Input, Expected: checks[0].Expected},
	} {
		if out, e := f.Verify(ctx, []Scenario{prior}); !al.Is(e, al.Conflict) || out != (DraftReport{}) {
			t.Fatal(out, e)
		}
	}
	fresh[0].Expected["count"] = int64(1)
	if out, e := f.Verify(ctx, fresh); !al.Is(e, al.Invalid) || out != (DraftReport{}) {
		t.Fatal(out, e)
	}

	if _, e = OpenReferenceDraft(s, raw, pin[:12]); !al.Is(e, al.Conflict) {
		t.Fatal(e)
	}
	if _, e = OpenReferenceDraft(s, make([]byte, MaxReferenceArtifactBytes+1), pin); !al.Is(e, al.Limit) {
		t.Fatal(e)
	}
	for _, tc := range []struct {
		old, next string
		code      al.Code
	}{
		{`"type":"reference_draft"`, `"type":"chain"`, al.Invalid},
		{`"type":"reference_draft"`, `"type":"reference_draft","extra":1`, al.Invalid},
		{`"ref":"inputs.title"`, `"value":"hidden"`, al.Invalid},
		{`"name":"reference_draft"`, `"name":"changed"`, al.Conflict},
	} {
		altered := bytes.Replace(raw, []byte(tc.old), []byte(tc.next), 1)
		if bytes.Equal(raw, altered) {
			t.Fatal("broken edit", tc.old)
		}
		if _, e := OpenReferenceDraft(s, altered, chainDigest(altered)); !al.Is(e, tc.code) {
			t.Fatal(tc.old, e)
		}
	}
}
