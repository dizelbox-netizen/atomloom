package provenance

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func sourceTestBytes(t *testing.T, v any) []byte {
	t.Helper()
	b, e := json.Marshal(v)
	if e != nil {
		t.Fatal(e)
	}
	return b
}

func TestSourceInventoryIndependentProofAndEligibility(t *testing.T) {
	p := sourcePolicy{Schema: 1, Origins: []string{"https://Archive.Example:443"}, Formats: []string{"csv"},
		Coverage: sourceInterval{100, 200}, Reference: 260, MaxAge: 40}
	data := []byte("sample,temperature\na,18\n")
	digest := sourceDigest(data)
	m := sourceManifest{Schema: 1, Sources: []sourceRecord{
		{"sensor-ok", "https://archive.example", "csv", "v1", 220, sourceInterval{100, 200}, digest},
		{"sensor-untrusted", "https://archive.example.invalid", "csv", "v1", 230, sourceInterval{100, 220}, digest},
		{"sensor-stale", "https://archive.example", "json", "v1", 210, sourceInterval{100, 199}, digest},
		{"sensor-mismatch", "https://archive.example", "csv", "v1", 230, sourceInterval{100, 200}, digest},
		{"sensor-missing", "https://archive.example", "csv", "v1", 240, sourceInterval{100, 240}, digest},
		{"sensor-future", "https://archive.example", "csv", "v1", 261, sourceInterval{100, 240}, sourceDigest(nil)},
	}}
	evidence := []SourceEvidence{{"sensor-ok", data}, {"sensor-untrusted", data}, {"sensor-mismatch", []byte("different")}, {"sensor-future", nil}}
	raw := sourceTestBytes(t, m)
	result, e := InspectSourceInventory(sourceTestBytes(t, p), raw, sourceDigest(raw), evidence)
	if e != nil || result.Ready != 1 || result.ManifestSHA256 != sourceDigest(raw) || len(result.Sources) != 6 {
		t.Fatalf("bad inventory %#v: %v", result, e)
	}
	want := []SourceInventoryItem{
		{"sensor-future", "ineligible", []string{"acquired_after_reference"}, "verified_local_bytes", false},
		{"sensor-mismatch", "eligible", []string{}, "digest_mismatch", false},
		{"sensor-missing", "eligible", []string{}, "missing_local_evidence", false},
		{"sensor-ok", "eligible", []string{}, "verified_local_bytes", true},
		{"sensor-stale", "ineligible", []string{"format_not_allowed", "coverage_incomplete", "acquisition_too_old"}, "missing_local_evidence", false},
		{"sensor-untrusted", "ineligible", []string{"origin_not_allowed"}, "verified_local_bytes", false},
	}
	if got := sourceTestBytes(t, result.Sources); !bytes.Equal(got, sourceTestBytes(t, want)) {
		t.Fatalf("bad proof table %s", got)
	}
	all := sourceTestBytes(t, result)
	for _, hidden := range []string{"archive.example", "temperature", "acquired_unix"} {
		if bytes.Contains(all, []byte(hidden)) {
			t.Fatalf("inventory exposed %q", hidden)
		}
	}
	slices.Reverse(m.Sources)
	slices.Reverse(evidence)
	reordered := sourceTestBytes(t, m)
	next, e := InspectSourceInventory(sourceTestBytes(t, p), reordered, sourceDigest(reordered), evidence)
	if e != nil || !bytes.Equal(sourceTestBytes(t, next.Sources), sourceTestBytes(t, want)) || next.ManifestSHA256 == result.ManifestSHA256 {
		t.Fatalf("inventory order was not deterministic: %#v, %v", next, e)
	}
}

func TestSourceInventoryFailsClosed(t *testing.T) {
	p := sourcePolicy{Schema: 1, Origins: []string{"https://archive.example"}, Formats: []string{"csv"},
		Coverage: sourceInterval{100, 200}, Reference: 260, MaxAge: 40}
	m := sourceManifest{Schema: 1, Sources: []sourceRecord{
		{"sensor", "https://archive.example", "csv", "v1", 220, sourceInterval{100, 200}, sourceDigest(nil)},
	}}
	pr, mr := sourceTestBytes(t, p), sourceTestBytes(t, m)
	for _, tc := range []struct {
		name         string
		policy, data []byte
		pin          string
		evidence     []SourceEvidence
		code         al.Code
	}{
		{"wrong manifest pin before parsing", pr, []byte("not metadata"), sourceDigest(mr), nil, al.Conflict},
		{"missing pin", pr, mr, "", nil, al.Invalid},
		{"duplicate evidence", pr, mr, "", []SourceEvidence{{ID: "sensor"}, {ID: "sensor"}}, al.Invalid},
		{"unknown evidence", pr, mr, "", []SourceEvidence{{ID: "other"}}, al.Invalid},
		{"excess evidence", pr, mr, "", []SourceEvidence{{ID: "sensor", Bytes: make([]byte, MaxSourceEvidenceBytes+1)}}, al.Limit},
		{"origin path", pr, bytes.Replace(mr, []byte("archive.example"), []byte("archive.example/status"), 1), "", nil, al.Invalid},
		{"origin user credentials", pr, bytes.Replace(mr, []byte("archive.example"), []byte("person@archive.example"), 1), "", nil, al.Invalid},
		{"origin explicit insecure port", pr, bytes.Replace(mr, []byte("archive.example"), []byte("archive.example:444"), 1), "", nil, al.Invalid},
		{"origin ip", pr, bytes.Replace(mr, []byte("archive.example"), []byte("127.0.0.1"), 1), "", nil, al.Invalid},
		{"reversed range", pr, bytes.Replace(mr, []byte(`"end_unix":200`), []byte(`"end_unix":99`), 1), "", nil, al.Invalid},
		{"null timestamp", bytes.Replace(pr, []byte(`"max_age_seconds":40`), []byte(`"max_age_seconds":null`), 1), mr, "", nil, al.Invalid},
		{"duplicate wire keys", pr, bytes.Replace(mr, []byte(`"schema":1`), []byte(`"schema":1,"schema":1`), 1), "", nil, al.Invalid},
		{"noncanonical key", pr, bytes.Replace(mr, []byte(`"id":`), []byte(`"ID":`), 1), "", nil, al.Invalid},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pin := tc.pin
			if pin == "" && tc.name != "missing pin" {
				pin = sourceDigest(tc.data)
			}
			result, e := InspectSourceInventory(tc.policy, tc.data, pin, tc.evidence)
			if !al.Is(e, tc.code) || result.Schema != 0 || result.Sources != nil || strings.Contains(e.Error(), "archive") {
				t.Fatalf("wanted %s, got %#v: %v", tc.code, result, e)
			}
		})
	}
}
