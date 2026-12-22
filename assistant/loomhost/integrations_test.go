package main

import (
	"context"
	"encoding/json"
	"os"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestIntegrationRecipeUsesRealCalculationsAndTypedReceipts(t *testing.T) {
	raw, err := os.ReadFile("../server/skills/oms-mr-approve/flow-v3.json")
	if err != nil {
		t.Fatal(err)
	}
	var f struct{ Document, Sample, Expected json.RawMessage }
	if err = json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	expected, err := al.Decode(f.Expected)
	if err != nil {
		t.Fatal(err)
	}
	s := newService()
	ctx := context.Background()
	q := request{Protocol: protocolV2, Action: "simulate", Document: f.Document, Input: f.Sample, Run: "scenario"}
	got, err := s.handle(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.(al.Inputs)["outputs"], expected) {
		t.Fatal(got)
	}
	q.ExpectPlan = got.(al.Inputs)["hash"].(string)
	q.Action = "run"
	q.Answers = map[string]string{}
	for i, p := range integrationPorts {
		got, err = s.handle(ctx, q)
		if err != nil {
			t.Fatal(i, err)
		}
		res := got.(al.Inputs)
		req, ok := res["question"].(al.Inputs)
		if !ok || req["op"] != p.name || res["status"] != "waiting" {
			t.Fatal(i, req)
		}
		args := req["args"].(al.Inputs)
		if len(args) != len(p.inputs) || args["example"] != nil || args["when"] != nil {
			t.Fatal(args)
		}
		q.Checkpoint = res["checkpoint"].(*al.Checkpoint)
		id := req["step"].(string)
		q.Answers[id] = "invalid json"
		if _, err = s.handle(ctx, q); err == nil {
			t.Fatal("accepted malformed receipt")
		}
		val := gotExample(t, f.Document, id)
		q.Answers[id] = val
	}
	got, err = s.handle(ctx, q)
	if err != nil || !reflect.DeepEqual(got.(al.Inputs)["outputs"], expected) {
		t.Fatal(err, got)
	}
}

func gotExample(t *testing.T, document json.RawMessage, id string) string {
	t.Helper()
	var doc struct {
		Steps []struct {
			ID   string
			With map[string]struct{ Value json.RawMessage }
		}
	}
	if err := json.Unmarshal(document, &doc); err != nil {
		t.Fatal(err)
	}
	for _, step := range doc.Steps {
		if step.ID == id {
			return string(step.With["example"].Value)
		}
	}
	t.Fatal(id)
	return ""
}
