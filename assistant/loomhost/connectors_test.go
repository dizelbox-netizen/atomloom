package main

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
)

func connectorDoc(name string) al.Formula {
	f := al.New(name, al.Ports{"text": al.String})
	f.Outputs["value"] = f.Add("trim", "text.trim@1.0.0", al.Args{"text": al.Ref("inputs.text")})
	return f
}

func bridgeCall(action string) al.Inputs {
	return al.Inputs{"protocol": 2, "request_id": "test", "action": action}
}

func registerConnector(t *testing.T, s *service, name string) (al.Formula, connectorPin) {
	t.Helper()
	f := connectorDoc(name)
	q := bridgeCall("validate")
	q["document"] = f
	hash := postJSON(t, s, "/v2", q, 200)["result"].(al.Inputs)["hash"].(string)
	pin := connectorPin{name, hash, connectorConfig{strings.Repeat("a", 64), strings.Repeat("b", 64)}}
	q["action"], q["config"], q["expect_plan"] = "connector_put", pin.Config, hash
	got := postJSON(t, s, "/v2", q, 200)["result"].(al.Inputs)
	if len(got) != 4 || got["name"] != pin.Name || got["hash"] != hash || got["cached"] != true ||
		!reflect.DeepEqual(got["config"], al.Inputs{"id": pin.Config.ID, "revision": pin.Config.Revision}) {
		t.Fatal(got)
	}
	return f, pin
}

func rejectConnector(t *testing.T, s *service, q al.Inputs, code string) al.Inputs {
	t.Helper()
	envelope := postJSON(t, s, "/v2", q, 422)
	detail := envelope["error"].(al.Inputs)
	if envelope["state"] != "failed" || envelope["result"] != nil || detail["code"] != code {
		t.Fatal(envelope)
	}
	return detail
}

func TestV2ConnectorDependenciesAndFreshInputs(t *testing.T) {
	s := newService()
	f, a := registerConnector(t, s, "trim")
	_, b := registerConnector(t, s, "another")
	q := bridgeCall("connector_check")
	q["connectors"] = []connectorPin{a, b}
	check := postJSON(t, s, "/v2", q, 200)["result"].(al.Inputs)
	if check["valid"] != true || len(check["connectors"].([]any)) != 2 {
		t.Fatal(check)
	}
	q["action"], q["document"], q["expect_plan"] = "validate", f, a.Hash
	direct := postJSON(t, s, "/v2", q, 200)["result"].(al.Inputs)
	if direct["connector_plan_reused"] != true || direct["hash"] != a.Hash || !reflect.DeepEqual(check["connectors"], direct["connectors"]) {
		t.Fatal(direct)
	}
	// A real skill copies the steps, changes the document name and remaps ports.
	parent := al.New("skill", al.Ports{"phrase": al.String})
	parent.Outputs["value"] = parent.Add("copied", "text.trim@1.0.0", al.Args{"text": al.Ref("inputs.phrase")})
	q["document"] = parent
	delete(q, "expect_plan")
	v := postJSON(t, s, "/v2", q, 200)["result"].(al.Inputs)
	if v["connector_plan_reused"] != false || v["hash"] == a.Hash {
		t.Fatal(v)
	}
	q["connectors"], q["expect_plan"], q["run"] = []connectorPin{b, a}, v["hash"], "skill"
	for _, action := range []string{"run", "simulate"} {
		q["action"], q["input"] = action, al.Inputs{"phrase": "   " + action + "   "}
		result := postJSON(t, s, "/v2", q, 200)["result"].(al.Inputs)
		if result["connector_plan_reused"] != true || result["hash"] != v["hash"] || result["outputs"].(al.Inputs)["value"] != action ||
			result["connectors"].([]any)[0].(al.Inputs)["name"] != b.Name {
			t.Fatal(result)
		}
	}
	q["input"] = al.Inputs{"phrase": true}
	rejectConnector(t, s, q, "invalid_input")
	q["input"], q["expect_plan"] = al.Inputs{"phrase": "new"}, a.Hash
	rejectConnector(t, s, q, "version_drift")
	q["connectors"], q["expect_plan"] = []connectorPin{a}, v["hash"]
	if got := postJSON(t, s, "/v2", q, 200)["result"].(al.Inputs); got["connector_plan_reused"] != false {
		t.Fatal("a different dependency set hit", got)
	}
	parent.Steps[0].With["text"] = al.Value("changed constant")
	q["document"] = parent
	rejectConnector(t, s, q, "version_drift")
}

func TestConnectorMissBeforeRunAndExpiry(t *testing.T) {
	s := newService()
	now := time.Unix(100, 0)
	s.connectors.now = func() time.Time { return now }
	f, a := registerConnector(t, s, "trim")
	_, b := registerConnector(t, s, "second")
	q := bridgeCall("validate")
	q["document"], q["expect_plan"], q["run"] = f, a.Hash, "busy"
	q["input"], q["checkpoint"] = al.Inputs{"text": 1}, al.Inputs{}
	s.runs["busy"] = &active{}
	miss := func(pin connectorPin) {
		t.Helper()
		q["connectors"] = []connectorPin{b, pin}
		for _, action := range []string{"validate", "simulate", "run"} {
			q["action"] = action
			d := rejectConnector(t, s, q, "connector_missing")
			if d["stage"] != "connectors" || d["node"] != pin.Name {
				t.Fatal(d)
			}
		}
	}
	miss(connectorPin{"other", a.Hash, a.Config})
	miss(connectorPin{a.Name, b.Hash, a.Config})
	miss(connectorPin{a.Name, a.Hash, connectorConfig{a.Config.Revision, a.Config.Revision}})
	miss(connectorPin{a.Name, a.Hash, connectorConfig{a.Config.ID, a.Config.ID}})
	now = now.Add(connectorTTL - time.Second)
	held, err := s.connectors.acquire(request{Connectors: []connectorPin{a, b}})
	if err != nil || len(held.pins) != 2 {
		t.Fatal(err)
	}
	_, b = registerConnector(t, s, "second")
	now = now.Add(time.Second)
	miss(a)
	if held.pins[0].plan.Hash() != a.Hash {
		t.Fatal("ongoing acquisition lost its plan")
	}
	if len(s.runs) != 1 {
		t.Fatal("registered a new run before detecting the missing dependency")
	}
}

func TestConnectorWireBoundaryAndPublicRegistry(t *testing.T) {
	s := newService()
	f, pin := registerConnector(t, s, "sample")
	q := bridgeCall("connector_put")
	q["config"], q["expect_plan"], q["document"] = pin.Config, pin.Hash, f
	bad := maps.Clone(q)
	bad["input"] = al.Inputs{}
	rejectConnector(t, s, bad, "invalid_input")
	bad = maps.Clone(q)
	bad["expect_plan"] = strings.Repeat("0", 64)
	rejectConnector(t, s, bad, "version_drift")
	for _, badConfig := range []any{nil, al.Inputs{"id": pin.Config.ID}, al.Inputs{"ID": pin.Config.ID, "revision": pin.Config.Revision},
		al.Inputs{"id": strings.ToUpper(pin.Config.ID), "revision": pin.Config.Revision},
		al.Inputs{"id": pin.Config.ID, "revision": 1},
		al.Inputs{"id": pin.Config.ID, "revision": pin.Config.Revision, "extra": "private fixture"}} {
		bad = maps.Clone(q)
		bad["config"] = badConfig
		rejectConnector(t, s, bad, "invalid_input")
		check := bridgeCall("connector_check")
		check["connectors"] = []al.Inputs{{"name": pin.Name, "hash": pin.Hash, "config": badConfig}}
		d := rejectConnector(t, s, check, "invalid_input")
		if strings.Contains(fmt.Sprint(d), "private fixture") {
			t.Fatal("echoed a rejected configuration")
		}
	}
	check := bridgeCall("connector_check")
	for _, pins := range []any{nil, []any{}, []al.Inputs{{"Name": pin.Name, "hash": pin.Hash, "config": pin.Config}},
		[]al.Inputs{{"name": pin.Name, "hash": pin.Hash, "config": pin.Config, "unexpected": true}}} {
		check["connectors"] = pins
		rejectConnector(t, s, check, "invalid_input")
	}
	check["connectors"] = make([]connectorPin, maxConnectorPins+1)
	rejectConnector(t, s, check, "limit")
	check["connectors"], check["action"] = []connectorPin{pin}, "status"
	rejectConnector(t, s, check, "invalid_input")
	q["protocol"] = 1
	if r := postJSON(t, s, "/v1", q, 422); r["code"] != "invalid_version" {
		t.Fatal(r)
	}
	for _, key := range []string{"connectors", "Config"} {
		v1 := al.Inputs{"protocol": 1, "action": "validate", "document": f, key: nil}
		if r := postJSON(t, s, "/v1", v1, 422); r["code"] != "invalid_version" {
			t.Fatal(r)
		}
	}
	q["protocol"] = 2
	read := al.New("read", al.Ports{})
	read.Outputs["rows"] = read.Add("rows", "assistant.statuses@1.0.0", al.Args{})
	local := al.New("local", al.Ports{})
	local.Outputs["out"] = local.Add("review", "assistant.review_prompt@1.0.0", al.Args{"rows": al.Value([]any{}), "instruction": al.Value("demo")})
	branch := connectorDoc("branch")
	branch.Steps[0].Control = &al.Control{Op: "fallback", Cases: map[string]string{"else": "assistant.review_prompt@1.0.0"}}
	for _, doc := range []al.Formula{read, local, branch} {
		q["document"] = doc
		rejectConnector(t, s, q, "invalid_version")
	}
	// Even a private operation with a pure specification cannot enter the parent cache.
	for _, doc := range []al.Formula{read, local} {
		v := bridgeCall("validate")
		v["document"], v["connectors"] = doc, []connectorPin{pin}
		for range 2 {
			result := postJSON(t, s, "/v2", v, 200)["result"].(al.Inputs)
			if result["connector_plan_reused"] != false {
				t.Fatal(result)
			}
		}
	}
	if len(s.connectors.parents.entries) != 0 {
		t.Fatal("cached private operation")
	}
}

func TestConnectorEvictionAndAtomicRecency(t *testing.T) {
	s := newService()
	c := s.connectors
	c.byPin.countLimit = 2
	_, a := registerConnector(t, s, "first")
	_, b := registerConnector(t, s, "other")
	lookup := func(pins ...connectorPin) bool {
		_, err := c.acquire(request{Action: "connector_check", Connectors: pins})
		return err == nil
	}
	if !lookup(a) || lookup(b, connectorPin{Name: "missing"}) {
		t.Fatal("unexpected preflight")
	}
	_, d := registerConnector(t, s, "third")
	if lookup(b) || !lookup(a, d) {
		t.Fatal("failed preflight changed eviction order")
	}
	c.byPin.byteLimit = c.byPin.entries[d].size
	_, d = registerConnector(t, s, "third")
	if lookup(a) || !lookup(d) || c.byPin.sourceBytes != c.byPin.entries[d].size {
		t.Fatal("byte budget not applied")
	}
	if _, err := newService().connectors.acquire(request{Connectors: []connectorPin{d}}); !al.Is(err, "connector_missing") {
		t.Fatal("cache leaked across processes", err)
	}
}

func TestConnectorConcurrentLoadAndExecute(t *testing.T) {
	s := newService()
	f, pin := registerConnector(t, s, "text")
	source, _ := json.Marshal(f)
	parent, _ := json.Marshal(connectorDoc("parent"))
	var workers sync.WaitGroup
	for i := range cap(s.slots) {
		workers.Go(func() {
			for n := range 30 {
				id := fmt.Sprintf("worker-%d-%d", i, n)
				if i == 0 {
					_, err := s.handle(context.Background(), request{Protocol: 2, Action: "connector_put", Config: &pin.Config, Document: source, ExpectPlan: pin.Hash})
					if err != nil {
						t.Error(err)
						return
					}
					continue
				}
				input, _ := json.Marshal(al.Inputs{"text": " " + id + " "})
				q := request{Protocol: 2, Action: "validate", Document: parent, Input: input, Connectors: []connectorPin{pin}, Run: id}
				v, err := s.handle(context.Background(), q)
				if err != nil {
					t.Error(err)
					return
				}
				q.Action, q.ExpectPlan = "run", v.(al.Inputs)["hash"].(string)
				result, err := s.handle(context.Background(), q)
				if err != nil || result.(al.Inputs)["outputs"].(al.Inputs)["value"] != id {
					t.Error(result, err)
					return
				}
			}
		})
	}
	workers.Wait()
}

// Compare fresh compilation with a validated parent cache hit. Both paths
// recheck the expected plan hash and process the same 20-step document.
// Transport, JSON envelope decoding and external systems are excluded.
func BenchmarkConnectorPlanReuse(b *testing.B) {
	s := newService()
	doc, _ := json.Marshal(connectorDoc("part"))
	compiled, err := s.connectors.compiler.CompileJSON(doc)
	if err != nil {
		b.Fatal(err)
	}
	pin := connectorPin{"part", compiled.Hash(), connectorConfig{strings.Repeat("1", 64), strings.Repeat("2", 64)}}
	_, err = s.connectors.put(request{Document: doc, Config: &pin.Config, ExpectPlan: pin.Hash})
	if err != nil {
		b.Fatal(err)
	}
	f := al.New("parent", al.Ports{"text": al.String})
	ref := al.Ref("inputs.text")
	for i := range 20 {
		ref = f.Add("step"+string(rune('A'+i)), "text.trim@1.0.0", al.Args{"text": ref})
	}
	f.Outputs["result"] = ref
	raw, _ := json.Marshal(f)
	q := request{Protocol: 2, Action: "validate", Connectors: []connectorPin{pin}, Document: raw, Input: json.RawMessage(`{"text":"   demo   "}`), Run: "run"}
	ctx := context.Background()
	result, err := s.handle(ctx, q)
	if err != nil {
		b.Fatal(err)
	}
	q.ExpectPlan = result.(al.Inputs)["hash"].(string)
	for _, action := range []string{"validate", "run"} {
		q.Action = action
		for _, name := range []string{"compile", "cache"} {
			req := q
			if name == "compile" {
				req.Connectors = nil
			}
			b.Run(action+"/"+name, func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					got, err := s.handle(ctx, req)
					if err != nil || got.(al.Inputs)["hash"] != q.ExpectPlan || name == "cache" && got.(al.Inputs)["connector_plan_reused"] != true {
						b.Fatal(err)
					}
				}
			})
		}
	}
}
