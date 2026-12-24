package studio

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"maps"
	"net/http"
	"os"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/internal/serviceartifact"
	"github.com/dizelbox-netizen/atomloom/lab"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/textdsl"
	"github.com/dizelbox-netizen/atomloom/webdata"
)

func TestStudioStructuralCrossover(t *testing.T) {
	read := func(name string) []byte {
		t.Helper()
		raw, e := os.ReadFile("../examples/structural-crossover/" + name)
		if e != nil {
			t.Fatal(e)
		}
		return raw
	}
	receiver, donor := read("receiver.loom"), read("donor.loom")
	reg := std.Registry()
	if e := webdata.Register(reg); e != nil {
		t.Fatal(e)
	}
	s := reg.Snapshot()
	plan := func(raw []byte) string {
		t.Helper()
		p, e := textdsl.CompileWorkflowDocument(raw, al.Compiler{Atoms: s})
		if e != nil {
			t.Fatal(e)
		}
		return p.Hash()
	}
	b64 := func(raw []byte) string { return base64.StdEncoding.EncodeToString(raw) }
	pin := serviceartifact.Digest
	wb := &local{snapshot: s, slots: make(chan struct{}, 1)}
	origin := []string{"http://127.0.0.1:7071"}
	m := al.Inputs{"action": "lab_structural_crossover_inspect", "receiver_base64": b64(receiver), "receiver_sha256": pin(receiver), "receiver_plan": plan(receiver), "donor_base64": b64(donor), "donor_sha256": pin(donor), "donor_plan": plan(donor)}
	post := func(body al.Inputs, ctx context.Context, o []string) (int, []byte) {
		t.Helper()
		r := studioOutputDraftPost(t, wb, ctx, http.MethodPost, "/api/authoring", "same-origin", o, body)
		return r.Code, bytes.Clone(r.Body.Bytes())
	}
	bad := func(body al.Inputs, status int, code al.Code) {
		t.Helper()
		got, raw := post(body, t.Context(), origin)
		want, _ := json.Marshal(al.Inputs{"error": al.Inputs{"code": code}})
		if got != status || !bytes.Equal(bytes.TrimSpace(raw), want) {
			t.Fatal(got, string(raw), status, code)
		}
	}
	status, raw := post(m, t.Context(), origin)
	var ins lab.CrossoverInspection
	if status != 200 || json.Unmarshal(raw, &ins) != nil || ins.Status != "inspected_crossover" || ins.Receiver.PlanSHA256 != m["receiver_plan"] || ins.Donor.PlanSHA256 != m["donor_plan"] || len(ins.Receiver.Steps) != 5 || len(ins.Donor.Steps) != 4 {
		t.Fatal(status, string(raw))
	}
	if bytes.Contains(raw, []byte("\"value\"")) || bytes.Contains(raw, receiver) || bytes.Contains(raw, donor) {
		t.Fatal("literal/source leaked in metadata")
	}
	if !reflect.DeepEqual(ins.Receiver.Contract.Allow, []string{"integer.add@1.0.0", "integer.multiply@1.0.0"}) || !reflect.DeepEqual(ins.Receiver.Contract.Allow, ins.Donor.Contract.Allow) {
		t.Fatal(ins)
	}
	var option lab.CrossoverOutputView
	for _, o := range ins.Donor.Outputs {
		if o.Name == "result" {
			option = o
		}
	}
	if option.Step != "root" || option.Kind != al.Int || !reflect.DeepEqual(option.Required, al.Ports{"u": al.Int, "v": al.Int}) {
		t.Fatal(option)
	}
	q := lab.CrossoverRequest{Schema: 1, ReceiverPlan: ins.Receiver.PlanSHA256, DonorPlan: ins.Donor.PlanSHA256, ReceiverContract: ins.Receiver.Contract, DonorContract: ins.Donor.Contract, Target: "target", DonorOutput: "result", Bindings: map[string]string{"u": "steps.cross_1", "v": "inputs.x"}}
	prepare := func(q lab.CrossoverRequest) al.Inputs {
		t.Helper()
		raw, e := json.Marshal(q)
		if e != nil {
			t.Fatal(e)
		}
		p := maps.Clone(m)
		p["action"] = "lab_structural_crossover_prepare"
		p["allow_ack"] = true
		p["request_base64"] = b64(raw)
		p["request_sha256"] = pin(raw)
		return p
	}
	p := prepare(q)
	status, raw = post(p, t.Context(), origin)
	var result lab.CrossoverReport
	if status != 200 || json.Unmarshal(raw, &result) != nil || result.Status != "unscored_crossover" || result.FormulaSHA256 != pin([]byte(result.FormulaJSON)) || result.PlanSHA256 != plan([]byte(result.FormulaJSON)) || result.RequestSHA256 != p["request_sha256"] || !reflect.DeepEqual(result.Imported, map[string]string{"a": "cross_2", "b": "cross_3", "root": "target"}) || !reflect.DeepEqual(result.Retained, []string{"cross_1", "keep", "main"}) || !reflect.DeepEqual(result.Removed, []string{"obsolete", "target"}) || !reflect.DeepEqual(result.ExcludedDonor, []string{"unrelated"}) {
		t.Fatal(status, string(raw))
	}
	for _, key := range []string{"receiver_sha256", "donor_sha256", "receiver_plan", "donor_plan"} {
		v := maps.Clone(m)
		v[key] = strings.Repeat("0", 64)
		bad(v, 409, al.Conflict)
	}
	for _, o := range [][]string{nil, {"http://other.invalid"}, {origin[0], origin[0]}} {
		status, _ := post(m, t.Context(), o)
		if status != 403 {
			t.Fatal(status)
		}
	}
	v := maps.Clone(p)
	v["allow_ack"] = false
	bad(v, 400, al.Invalid)
	v = maps.Clone(p)
	v["request_sha256"] = strings.Repeat("0", 64)
	bad(v, 409, al.Conflict)
	wrong := q
	wrong.Bindings = map[string]string{"u": "steps.main", "v": "inputs.x"}
	bad(prepare(wrong), 422, al.Invalid)
	wrong = q
	wrong.Bindings = map[string]string{"v": "inputs.x"}
	bad(prepare(wrong), 422, al.Invalid)
	wrong = q
	wrong.ReceiverContract.Allow = append([]string{}, q.ReceiverContract.Allow...)
	wrong.ReceiverContract.Allow = append(wrong.ReceiverContract.Allow, "integer.subtract@1.0.0")
	wrong.DonorContract.Allow = wrong.ReceiverContract.Allow
	bad(prepare(wrong), 409, al.Conflict)
	v = maps.Clone(m)
	v["receiver_base64"] = b64(bytes.Repeat([]byte{'x'}, lab.MaxDraftBytes+1))
	bad(v, 413, al.Limit)
	v = maps.Clone(m)
	v["holdout"] = "not permitted"
	bad(v, 400, al.Invalid)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	status, _ = post(m, ctx, origin)
	if status != 422 {
		t.Fatal(status)
	}
}
