package marketmeta

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var archiveFixture = []byte(`{"splits":{"columns":["SECID","DATE","RATIO"],"data":[["A","2020-01-01",10]]}}`)

func fixtureArchive(t *testing.T) *Archive {
	t.Helper()
	a, err := newArchive(ArchiveSplits, 0, 200, archiveFixture, fixtureTime, fixtureTime.Add(time.Second), "")
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestArchiveReceiptRetainsExactBytesWithoutHistoricalAuthority(t *testing.T) {
	a := fixtureArchive(t)
	i := a.Info()
	if !i.StructureOK || !i.SourceComplete || i.Rows != 1 || len(i.Columns) != 3 || i.SourceSHA256 != digest(archiveFixture) ||
		i.HistoricalAvailabilityVerified || i.HistoricalUniverseComplete || i.CorporateActionsValidated || i.EconomicsValidated || i.ExecutionAuthorized || i.LiveAuthorized || !i.CapturedAt.Equal(fixtureTime.Add(time.Second)) {
		t.Fatal("receipt granted authority or lost evidence", i)
	}
	i.Columns[0] = "changed"
	source, artifact := a.Source(), a.Artifact()
	source[0], artifact[0] = 'x', 'x'
	if a.Info().Columns[0] != "SECID" || !bytes.Equal(a.Source(), archiveFixture) || digest(a.Artifact()) != i.ID {
		t.Fatal("returned mutable backing storage")
	}
	parsed, err := ParseArchive(a.Artifact())
	if err != nil || parsed.Info().ID != i.ID || !bytes.Equal(parsed.Source(), archiveFixture) {
		t.Fatal("receipt round trip", err)
	}
	if _, err := Parse(a.Artifact()); err == nil {
		t.Fatal("raw archive became historical trading metadata")
	}
}

func TestArchiveInvalidReceiptCannotBeParsed(t *testing.T) {
	a := fixtureArchive(t)
	mutations := []func(*archiveArtifact){
		func(d *archiveArtifact) { d.Schema = Schema },
		func(d *archiveArtifact) { d.Kind = "prices" },
		func(d *archiveArtifact) { d.Start = 1 },
		func(d *archiveArtifact) { d.SourceURL = "https://example.com" },
		func(d *archiveArtifact) { d.CapturedAt = d.StartedAt.Add(-time.Second) },
		func(d *archiveArtifact) { d.CapturedAt = d.StartedAt.Add(61 * time.Second) },
		func(d *archiveArtifact) { d.StartedAt = time.Time{} },
		func(d *archiveArtifact) { d.HTTPStatus = 0 },
		func(d *archiveArtifact) { d.SourceSHA256 = strings.Repeat("0", 64) },
		func(d *archiveArtifact) { d.SourceBase64 = "!!" },
		func(d *archiveArtifact) { d.ReadIssue = "secret-raw-error" },
		func(d *archiveArtifact) { d.ReadIssue = "archive_body_truncated" },
	}
	for n, mutate := range mutations {
		var d archiveArtifact
		if err := json.Unmarshal(a.Artifact(), &d); err != nil {
			t.Fatal(err)
		}
		mutate(&d)
		raw, err := json.Marshal(d)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := ParseArchive(raw); err == nil {
			t.Fatal("invalid receipt accepted", n)
		}
	}
	raw := a.Artifact()
	for _, invalid := range [][]byte{nil, append(raw, []byte(`{}`)...), bytes.Replace(raw, []byte(`"schema":`), []byte(`"unknown":true,"schema":`), 1), bytes.Replace(raw, []byte(`"schema":`), []byte(`"start":0,"schema":`), 1), bytes.Repeat([]byte("x"), MaxArchiveArtifactBytes+1)} {
		if _, err := ParseArchive(invalid); err == nil {
			t.Fatal("invalid JSON envelope admitted")
		}
	}
}

func TestArchiveStructuralFailuresRetainRejectedRawEvidence(t *testing.T) {
	cases := []struct{ raw, want string }{
		{``, "archive_source_json_invalid"},
		{`not-json`, "archive_source_json_invalid"},
		{`{"splits":{},"splits":{}}`, "archive_source_json_invalid"},
		{`{}`, "archive_source_table_invalid"},
		{`{"splits":{"columns":["A"],"data":null}}`, "archive_source_table_invalid"},
		{`{"splits":{"columns":["A","A"],"data":[]}}`, "archive_source_column_invalid"},
		{`{"splits":{"columns":[" A"],"data":[]}}`, "archive_source_column_invalid"},
		{`{"splits":{"columns":["A"],"data":[[1,2]]}}`, "archive_source_row_width_invalid"},
		{`{"splits":{"columns":["A"],"data":[[{}]]}}`, "archive_source_cell_not_scalar"},
	}
	for _, c := range cases {
		a, err := newArchive(ArchiveSplits, 0, 200, []byte(c.raw), fixtureTime, fixtureTime, "")
		if err != nil || a.Info().StructureOK || a.Info().StructureIssue != c.want || !bytes.Equal(a.Source(), []byte(c.raw)) {
			t.Fatal("rejection lost or misclassified", c.want, err)
		}
	}
	for _, body := range []string{`{"securities":{"columns":["SECID"],"data":[]}}`, `{"securities":{"columns":["SECID"],"data":[["A"]]},"securities.cursor":{"columns":["TOTAL"],"data":[[1]]}}`} {
		a, err := newArchive(ArchiveListing, 0, 200, []byte(body), fixtureTime, fixtureTime, "")
		if err != nil || !a.Info().StructureOK || a.Info().HistoricalUniverseComplete {
			t.Fatal("one/empty page acquired full universe authority", err)
		}
	}
}

type archiveReadFailure struct{ sent bool }

func (r *archiveReadFailure) Read(p []byte) (int, error) {
	if r.sent {
		return 0, errors.New("private-detail")
	}
	r.sent = true
	return copy(p, archiveFixture), nil
}

func TestArchiveFetcherOneFixedPublicRequestAndReceiptClock(t *testing.T) {
	for _, kind := range []string{ArchiveSplits, ArchiveListing} {
		calls, ticks := 0, 0
		body := string(archiveFixture)
		if kind == ArchiveListing {
			body = `{"securities":{"columns":["SECID"],"data":[]}}`
		}
		doer := doerFunc(func(r *http.Request) (*http.Response, error) {
			calls++
			endpoint, _ := ArchiveURL(kind, 0)
			if r.Method != "GET" || r.URL.String() != endpoint || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" || r.Body != nil {
				t.Fatal("request escaped public contract")
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
		})
		a, err := FetchArchive(context.Background(), doer, kind, 0, func() time.Time { ticks++; return fixtureTime.Add(time.Duration(ticks) * time.Second) })
		if err != nil || calls != 1 || ticks != 2 || !a.Info().StructureOK || !a.Info().CapturedAt.Equal(fixtureTime.Add(2*time.Second)) {
			t.Fatal("capture contract", err)
		}
	}
}

func TestArchiveFetcherPreservesHTTPPartialAndTruncatedResponses(t *testing.T) {
	cases := []struct {
		status int
		body   io.Reader
		want   string
		length int
	}{
		{503, strings.NewReader("failed"), "archive_http_not_ok", 6},
		{302, strings.NewReader("redirect"), "archive_http_not_ok", 8},
		{200, &archiveReadFailure{}, "archive_body_incomplete", len(archiveFixture)},
		{200, strings.NewReader(strings.Repeat("x", MaxArchiveSourceBytes+1)), "archive_body_truncated", MaxArchiveSourceBytes},
	}
	for _, c := range cases {
		calls := 0
		doer := doerFunc(func(*http.Request) (*http.Response, error) {
			calls++
			return &http.Response{StatusCode: c.status, Body: io.NopCloser(c.body)}, nil
		})
		a, err := FetchArchive(context.Background(), doer, ArchiveSplits, 0, func() time.Time { return fixtureTime })
		if err != nil || calls != 1 || a.Info().StructureIssue != c.want || a.Info().SourceBytes != c.length || a.Info().StructureOK {
			t.Fatal("failure body lost", c.want, err)
		}
		if _, err := ParseArchive(a.Artifact()); err != nil {
			t.Fatal("rejected response cannot be reloaded", err)
		}
	}
}

func TestArchiveFetcherRejectsInvalidSourcesAndTransportWithoutRetryOrSecrets(t *testing.T) {
	calls := 0
	doer := doerFunc(func(*http.Request) (*http.Response, error) { calls++; return nil, errors.New("secret-token") })
	for _, c := range []struct {
		kind  string
		start int
	}{{"prices", 0}, {ArchiveSplits, 1}, {ArchiveListing, -1}, {ArchiveListing, 10_000_001}} {
		if _, err := FetchArchive(context.Background(), doer, c.kind, c.start, nil); err == nil || calls != 0 {
			t.Fatal("invalid input reached network")
		}
	}
	if _, err := FetchArchive(nil, doer, ArchiveSplits, 0, nil); err == nil || calls != 0 {
		t.Fatal("nil context admitted")
	}
	if _, err := FetchArchive(context.Background(), doer, ArchiveSplits, 0, nil); err == nil || strings.Contains(err.Error(), "secret-token") || calls != 1 {
		t.Fatal("transport retried or exposed")
	}
}

func TestArchiveImmutablePublicationSharesReferenceSaveContract(t *testing.T) {
	a := fixtureArchive(t)
	dir := t.TempDir()
	path, err := SaveArchive(dir, a)
	if err != nil {
		t.Fatal(err)
	}
	if same, err := SaveArchive(dir, a); err != nil || same != path {
		t.Fatal("identical receipt not idempotent", err)
	}
	if raw, err := os.ReadFile(path); err != nil || !bytes.Equal(raw, a.Artifact()) {
		t.Fatal("saved bytes differ", err)
	}
	if err := os.WriteFile(path, bytes.Repeat([]byte("x"), len(a.Artifact())), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := SaveArchive(dir, a); err == nil {
		t.Fatal("conflict replaced")
	}
	linked := t.TempDir()
	if err := os.Symlink(path, filepath.Join(linked, a.Info().ID+".json")); err != nil {
		t.Fatal(err)
	}
	if _, err := SaveArchive(linked, a); err == nil {
		t.Fatal("symbolic destination followed")
	}
	if _, err := SaveArchive(t.TempDir(), nil); err == nil {
		t.Fatal("nil archive saved")
	}
	if _, err := saveArtifact(t.TempDir(), "wrong", a.Artifact()); err == nil {
		t.Fatal("forged filename identity saved")
	}
}
