package baltimorepublicproperty

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func runBaltimorePublicProperty(ctx context.Context, path string, p *al.Plan, onStep func(string, int, int)) (al.Inputs, error) {
	return publicPropertyRun(ctx, path, func(ctx context.Context, previous al.Inputs) (al.Inputs, error) {
		return executeBaltimorePublicProperty(ctx, previous["source_host"].(string), previous["listings"].([]any), p, onStep)
	})
}

func TestBaltimoreFormulaDurableReplayWithoutLiveRequests(t *testing.T) {
	const first = `{"features":[{"attributes":{"BlockLot":"A1","FullAddress":"Fixture 1","DispoOccupancyType":"Vacant","Neighborhood":"Demo"}}]}`
	const second = `{"features":[{"attributes":{"BlockLot":"A1","FullAddress":"Fixture 1","DispoOccupancyType":"Vacant","Neighborhood":"Demo"}},{"attributes":{"BlockLot":"A2","FullAddress":"Fixture 2","DispoOccupancyType":null,"Neighborhood":"Demo"}}]}`
	const truncated = `{"exceededTransferLimit":true,"features":[]}`
	input := first
	calls := 0
	plan, e := buildBaltimorePlan(func(context.Context, al.Inputs) (any, error) {
		calls++
		return parseBaltimoreOpenBid([]byte(input))
	})
	if e != nil {
		t.Fatal(e)
	}
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "registry.json")
	assertRun := func(wantChanges, wantHistory int) {
		t.Helper()
		out, e := runBaltimorePublicProperty(ctx, path, plan, nil)
		if e != nil {
			t.Fatal(e)
		}
		m := out
		if len(m["changes"].([]any)) != wantChanges || m["retained_change_batches"] != wantHistory {
			t.Fatal(m)
		}
	}
	if _, e = plan.Run(ctx, al.Inputs{"previous": []any{}}); !al.Is(e, al.Denied) || calls != 0 {
		t.Fatal(e, calls)
	}
	assertRun(1, 1)
	assertRun(0, 1)
	input = second
	assertRun(1, 2)
	before, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	input = truncated
	if _, e = runBaltimorePublicProperty(ctx, path, plan, nil); !al.Is(e, al.Limit) {
		t.Fatal(e)
	}
	after, e := os.ReadFile(path)
	if e != nil || !bytes.Equal(before, after) || calls != 4 {
		t.Fatal(e, calls)
	}
	if e = os.Mkdir(path+".lock", 0700); e != nil {
		t.Fatal(e)
	}
	if _, e = runBaltimorePublicProperty(ctx, path, plan, nil); !al.Is(e, al.Conflict) || calls != 4 {
		t.Fatal(e, calls)
	}
}

func TestBaltimoreReadRejectsAmbiguousRows(t *testing.T) {
	for _, raw := range []string{
		`{"error":{"code":403}}`,
		`{"features":[{"attributes":{"BlockLot":"A1","FullAddress":null}}]}`,
		`{"features":[],"exceededTransferLimit":"true"}`,
		`{"features":[{"attributes":{"BlockLot":"A1","FullAddress":"Fixture","DispoOccupancyType":null,"Neighborhood":null}},{"attributes":{"BlockLot":"A1","FullAddress":"Fixture","DispoOccupancyType":null,"Neighborhood":null}}]}`,
	} {
		if got, err := parseBaltimoreOpenBid([]byte(raw)); got != nil || !al.Is(err, al.Invalid) {
			t.Fatal(got, err)
		}
	}
}

func TestBaltimoreCompletionEventsPrecedeRegistryCommit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "registry.json")
	p, err := buildBaltimorePlan(func(context.Context, al.Inputs) (any, error) {
		return parseBaltimoreOpenBid([]byte(`{"features":[]}`))
	})
	if err != nil {
		t.Fatal(err)
	}
	var events []string
	_, err = runBaltimorePublicProperty(context.Background(), path, p, func(id string, i, total int) {
		if _, e := os.Stat(path); !os.IsNotExist(e) {
			t.Fatalf("registry written before %s: %v", id, e)
		}
		if total != 2 || i != len(events)+1 {
			t.Fatalf("unexpected counter %d/%d", i, total)
		}
		events = append(events, id)
	})
	if err != nil || len(events) != 2 || events[0] != "published" || events[1] != "changes" {
		t.Fatalf("%v: %v", events, err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
}

func TestBaltimoreResponseReasonsAndArcGISMetadata(t *testing.T) {
	const valid = `{"features":[],"spatialReference":{"tolerance":1.25e-6}}`
	for _, row := range []struct {
		media, body, diagnosis string
		status                 int
	}{
		{"application/json", valid, "", 200},
		{"text/plain; charset=UTF-8", valid, "", 200},
		{"text/plain", "<!doctype html>", "invalid_records", 200},
		{"text/html", valid, "response_format", 200},
		{"application/json", valid, "http_status", 503},
		{"application/json", `{"error":{"code":400,"message":"private detail"}}`, "api_rejected", 200},
		{"application/json", `{"features":[],"features":[]}`, "invalid_records", 200},
		{"application/json", `{"features":[],"exceededTransferLimit":true}`, "incomplete", 200},
	} {
		h := http.Header{}
		h.Set("Content-Type", row.media)
		data, err := parseBaltimoreResponse(&http.Response{Header: h, StatusCode: row.status, Body: io.NopCloser(strings.NewReader(row.body))})
		if Diagnostic(err) != row.diagnosis || row.diagnosis == "" && (data == nil || err != nil) ||
			row.diagnosis != "" && (data != nil || err == nil || strings.Contains(err.Error(), "private detail")) {
			t.Fatalf("%+v: %v, %v", row, data, err)
		}
	}
}

func TestReadSavedDoesNotCreateOrChangeRegistry(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	if state, found, err := ReadSaved(path); state != nil || found || err != nil {
		t.Fatal(state, found, err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	before := []byte(`{"schema":1,"listings":[],"history":[]}`)
	if err := os.WriteFile(path, before, 0600); err != nil {
		t.Fatal(err)
	}
	if state, found, err := ReadSaved(path); state == nil || !found || err != nil {
		t.Fatal(state, found, err)
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(after, before) {
		t.Fatal(err)
	}
}

func TestBaltimoreNewRunsUseOfficialHostAndLegacyStaysPinned(t *testing.T) {
	dir := t.TempDir()
	oldPath := filepath.Join(dir, "old.json")
	newPath := filepath.Join(dir, "new.json")
	badPath := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(oldPath, []byte(`{"schema":1,"listings":[],"history":[]}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(badPath, []byte(`{"schema":2,"source_host":"example.com","listings":[],"history":[]}`), 0600); err != nil {
		t.Fatal(err)
	}
	calls := 0
	for _, test := range []struct{ path, host string }{{newPath, baltimorePrimary}, {newPath, baltimorePrimary}, {oldPath, baltimoreLegacy}, {oldPath, baltimoreLegacy}, {badPath, ""}} {
		before := calls
		out, err := refreshObserved(context.Background(), test.path, nil, func(_ context.Context, host string) (any, error) {
			calls++
			if host != test.host || !strings.HasPrefix(baltimoreEndpoint(host), "https://"+test.host+"/") {
				t.Fatalf("unexpected source: %s", host)
			}
			return []any{}, nil
		})
		if test.host == "" {
			if out != nil || Diagnostic(err) != "registry_read" || calls != before {
				t.Fatal(out, err, calls)
			}
			continue
		}
		if err != nil || out["source_host"] != test.host || calls != before+1 {
			t.Fatal(out, err, calls)
		}
		if state, ok, err := ReadSaved(test.path); err != nil || !ok || state["source_host"] != test.host {
			t.Fatal(state, ok, err)
		}
	}
}
