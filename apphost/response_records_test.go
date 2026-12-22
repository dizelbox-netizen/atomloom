package apphost

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

const responseBase = `{"schema":1,"name":"rows","operations":{"fixture.echo@1.0.0":{"schema":1,"name":"echo","inputs":{"rows":"records"},"steps":[],"outputs":{"result":{"ref":"inputs.rows"}}}},"routes":[{"method":"POST","path":"/rows","use":"fixture.echo@1.0.0","format":"json","output":"result"}]}`
const responseClause = `"response_records":{"max_items":2,"fields":{"n":"int64","tag":"string","good":"bool"}}`

func responseManifest(base, clause string) string {
	return strings.Replace(strings.Replace(base, `"schema":1`, `"schema":3`, 1), `"output":"result"}`, `"output":"result",`+clause+`}`, 1)
}

func TestResponseRecordsContractAndEgress(t *testing.T) {
	var atoms al.Registry
	baseline, err := Compile([]byte(responseBase), atoms.Snapshot())
	if err != nil {
		t.Fatal(err)
	}
	raw := responseManifest(responseBase, responseClause)
	a, err := Compile([]byte(raw), atoms.Snapshot())
	if err != nil {
		t.Fatal(err)
	}
	c := a.Contract().Routes[0]
	if c.PlanHash != baseline.Contract().Routes[0].PlanHash {
		t.Fatal("changed engine plan hash")
	}
	schema, _ := json.Marshal(c.OutputSchema)
	const wantSchema = `{"items":{"additionalProperties":false,"properties":{"good":{"type":"boolean"},"n":{"maximum":9223372036854775807,"minimum":-9223372036854775808,"type":"integer"},"tag":{"type":"string"}},"required":["good","n","tag"],"type":"object"},"maxItems":2,"type":"array"}`
	if string(schema) != wantSchema {
		t.Fatal(string(schema))
	}
	c.OutputSchema["maxItems"] = int64(100)
	if _, err = a.PortablePOSTRoute(t.Context(), "/rows", c.PlanHash); !al.Is(err, al.Denied) {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		rows  string
		valid bool
	}{
		{`[]`, true},
		{`[{"good":true,"n":-9223372036854775808,"tag":"дом"},{"good":false,"n":9223372036854775807,"tag":""}]`, true},
		{`[{"good":true,"n":1,"tag":"ok"},{"good":false,"n":2,"tag":"private-sentinel","shadow":3}]`, false},
		{`[{"good":false,"n":"1","tag":"private-sentinel"}]`, false},
		{`[{"good":false,"n":1,"tag":null}]`, false},
		{`[{"good":false,"n":1}]`, false},
		{`[{"good":true,"n":1,"tag":""},{"good":true,"n":2,"tag":""},{"good":true,"n":3,"tag":"private-sentinel"}]`, false},
	} {
		body := `{"rows":` + tc.rows + `}`
		input, err := al.Decode([]byte(body))
		if err != nil {
			t.Fatal(err)
		}
		if err = a.CheckPOSTRequest(t.Context(), "/rows", c.PlanHash, input.(al.Inputs)); err != nil {
			t.Fatal(err)
		}
		got, err := a.InvokeRoute(t.Context(), "POST", "/rows", c.PlanHash, input.(al.Inputs))
		req := httptest.NewRequest("POST", "/rows", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		a.ServeHTTP(w, req)
		if tc.valid {
			b, _ := json.Marshal(got["result"])
			if err != nil || string(b) != tc.rows || w.Code != 200 || w.Body.String() != tc.rows {
				t.Fatal(err, w.Code, w.Body.String(), string(b))
			}
		} else if got != nil || !al.Is(err, al.Failed) || w.Code != 500 || w.Body.String() != `{"error":"failed"}`+"\n" {
			t.Fatal(got, err, w.Code, w.Body.String())
		}
	}
}

func TestResponseRecordsManifestClosedAndRequestCoexistence(t *testing.T) {
	var atoms al.Registry
	raw := responseManifest(responseBase, responseClause)
	for _, bad := range []string{
		strings.Replace(raw, `"schema":3`, `"schema":1`, 1),
		strings.Replace(raw, `"schema":3`, `"schema":2`, 1),
		strings.Replace(raw, `"POST"`, `"GET"`, 1),
		strings.Replace(raw, `"format":"json"`, `"format":"text"`, 1),
		strings.Replace(raw, `"rows":"records"`, `"rows":"object"`, 1),
		responseManifest(responseBase, `"response_records":null`),
		responseManifest(responseBase, responseClause+`,"unknown":true`),
		strings.Replace(raw, `"max_items":2`, `"max_items":1025`, 1),
		strings.Replace(raw, `"tag":"string"`, `"tag":"object"`, 1),
	} {
		if a, e := Compile([]byte(bad), atoms.Snapshot()); a != nil || !al.Is(e, al.Invalid) {
			t.Fatal(a, e, bad)
		}
	}
	both := responseManifest(responseBase, responseClause+`,"request_records":{"rows":{"max_items":1,"fields":{"n":"int64","tag":"string","good":"bool"}}}`)
	a, e := Compile([]byte(both), atoms.Snapshot())
	if e != nil {
		t.Fatal(e)
	}
	c := a.Contract().Routes[0]
	if c.InputSchema["properties"].(al.Inputs)["rows"].(al.Inputs)["maxItems"] != int64(1) || c.OutputSchema["maxItems"] != int64(2) {
		t.Fatal(c)
	}
}
