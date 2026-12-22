package studio

import (
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestStudioCarryWorkspaceInput(t *testing.T) {
	const source = "loom 1;\r\n# keep author bytes\r\nformula carry_fixture; " +
		"input previous:records; input current:records; input tag:string; " +
		"let copied=fixture.copy_records@1.0.0(rows=$inputs.current); " +
		"output next=$steps.copied; output note=$inputs.tag;"
	const sample = `{"previous":[],"current":[{"n":-9223372036854775808}],"tag":"шаг"}`
	const result = `{"next":[{"n":9223372036854775807}],"note":"do not carry"}`
	calls := 0
	var registry al.Registry
	for _, effect := range []al.Effect{al.Pure, al.Read} {
		spec := al.Spec{Name: "fixture.copy_records", Version: "1.0.0", Effect: effect,
			Inputs: al.Ports{"rows": al.Records}, Output: al.Records}
		if effect == al.Read {
			spec.Name = "fixture.read_records"
			spec.Capabilities = []string{"fixture"}
		}
		if err := registry.Register(al.Func{Descriptor: spec, Apply: func(_ context.Context, in al.Inputs) (any, error) {
			calls++
			return in["rows"], nil
		}}); err != nil {
			t.Fatal(err)
		}
	}
	wb := &local{snapshot: registry.Snapshot(), slots: make(chan struct{}, 1)}
	plan, _, err := wb.compilePreviewDocument(source)
	if err != nil {
		t.Fatal(err)
	}
	request := al.Inputs{
		"action": "carry_workspace_input", "formula": source, "inputs": sample, "result": result,
		"expected_source": studioOutputDraftPin(source), "expected_inputs": studioOutputDraftPin(sample),
		"expected_result": studioOutputDraftPin(result), "expected_plan": plan.Hash(),
		"output": "next", "input": "previous",
	}
	origin := []string{"http://127.0.0.1:7071"}
	good := studioOutputDraftPost(t, wb, t.Context(), http.MethodPost, "/api/authoring", "same-origin", origin, request)
	var reply map[string]string
	if err := json.Unmarshal(good.Body.Bytes(), &reply); err != nil || good.Code != 200 || len(reply) != 2 ||
		reply["hash"] != plan.Hash() || reply["inputs"] !=
		`{"current":[{"n":-9223372036854775808}],"previous":[{"n":9223372036854775807}],"tag":"шаг"}` || calls != 0 {
		t.Fatalf("carry result: %d %s; dispatches=%d", good.Code, good.Body, calls)
	}
	bad := func(req al.Inputs, path string, origins []string, code int, kind al.Code) {
		t.Helper()
		w := studioOutputDraftPost(t, wb, t.Context(), http.MethodPost, path, "same-origin", origins, req)
		studioOutputDraftRefused(t, w, code, kind)
		if calls != 0 {
			t.Fatal("unexpected handler dispatch")
		}
	}
	bad(request, "/api/authoring", nil, 403, al.Denied)
	bad(request, "/api/authoring", append(append([]string{}, origin...), origin...), 403, al.Denied)
	query := studioOutputDraftPost(t, wb, t.Context(), http.MethodPost,
		"/api/authoring?unsafe=1", "same-origin", origin, request)
	if query.Code != 404 || query.Body.String() != "404 page not found\n" || calls != 0 {
		t.Fatal("shared route guard must reject query before action dispatch")
	}
	for _, key := range []string{"expected_source", "expected_plan", "expected_inputs", "expected_result"} {
		m := maps.Clone(request)
		m[key] = strings.Repeat("0", 64)
		bad(m, "/api/authoring", origin, 422, al.Conflict)
	}
	for _, key := range []string{"execute", "profile", "filename"} {
		m := maps.Clone(request)
		m[key] = "unexpected"
		bad(m, "/api/authoring", origin, 400, al.Invalid)
	}
	for _, v := range []string{
		`{"next":[],"note":"ok","extra":1}`, `{"next":[]}`,
		`{"next":[],"next":[],"note":"ok"}`, `{"next":[],"note":null}`,
		`{"next":[5],"note":"ok"}`, `{"next":[{"n":9223372036854775808}],"note":"ok"}`,
	} {
		m := maps.Clone(request)
		m["result"], m["expected_result"] = v, studioOutputDraftPin(v)
		bad(m, "/api/authoring", origin, 422, al.Invalid)
	}
	m := maps.Clone(request)
	m["input"] = "tag"
	bad(m, "/api/authoring", origin, 422, al.Invalid)
	m = maps.Clone(request)
	impure := strings.Replace(source, "fixture.copy_records@", "fixture.read_records@", 1)
	m["formula"], m["expected_source"] = impure, studioOutputDraftPin(impure)
	bad(m, "/api/authoring", origin, 422, al.Denied)
	m = maps.Clone(request)
	m["result"] = strings.Repeat("x", maxInputs+1)
	bad(m, "/api/authoring", origin, 413, al.Limit)
	// Independent raw fields fit, but their JSON string escaping can make
	// the enclosing request exceed the shared authoring body limit.
	largeRequest := func(padding string) al.Inputs {
		t.Helper()
		sampleBytes, e := json.Marshal(al.Inputs{
			"previous": []any{}, "current": []any{}, "tag": "sample-mark-" + padding,
		})
		if e != nil {
			t.Fatal(e)
		}
		resultBytes, e := json.Marshal(al.Inputs{"next": []any{
			al.Inputs{"note": "carried-mark-" + padding},
		}, "note": "omitted"})
		if e != nil || len(sampleBytes) > maxInputs || len(resultBytes) > maxInputs {
			t.Fatal("individual raw field exceeded fixture limit", e)
		}
		huge := maps.Clone(request)
		huge["inputs"], huge["expected_inputs"] = string(sampleBytes), studioOutputDraftPin(string(sampleBytes))
		huge["result"], huge["expected_result"] = string(resultBytes), studioOutputDraftPin(string(resultBytes))
		return huge
	}
	tooWide := largeRequest(strings.Repeat("\\", 150<<10))
	encoded, err := json.Marshal(tooWide)
	if err != nil || len(encoded) <= maxBody {
		t.Fatal("fixture must exceed aggregate envelope", err)
	}
	rejected := studioOutputDraftPost(t, wb, t.Context(), http.MethodPost, "/api/authoring", "same-origin", origin, tooWide)
	if rejected.Code != 413 || strings.Contains(rejected.Body.String(), "sample-mark-") ||
		strings.Contains(rejected.Body.String(), "carried-mark-") || calls != 0 {
		t.Fatal("aggregate limit disclosed payload or dispatched")
	}

	tooMerged := largeRequest(strings.Repeat("x", 280<<10))
	encoded, err = json.Marshal(tooMerged)
	if err != nil || len(encoded) >= maxBody {
		t.Fatal("merged-output case must fit transport envelope", err)
	}
	bad(tooMerged, "/api/authoring", origin, 422, al.Limit)

}
