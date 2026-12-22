package main

import (
	"context"
	"encoding/json"
	"os"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestApprovalReceipts(t *testing.T) {
	data, err := os.ReadFile("../server/skills/oms-mr-approve/flow-v2.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct{ Document, Sample, Expected json.RawMessage }
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	s := newService()
	ctx := context.Background()
	q := request{Protocol: protocolV2, Document: fixture.Document, Input: fixture.Sample, Action: "validate"}
	plan, err := s.handle(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	q.ExpectPlan = plan.(al.Inputs)["hash"].(string)
	q.Run, q.Action = "sample", "simulate"
	expected, err := al.Decode(fixture.Expected)
	if err != nil {
		t.Fatal(err)
	}
	preview, err := s.handle(ctx, q)
	if err != nil || !reflect.DeepEqual(preview.(al.Inputs)["outputs"], expected) {
		t.Fatalf("preview: %v, %v", preview, err)
	}

	q.Action = "run"
	q.Answers = make(map[string]string)
	for i, step := range approvalSteps {
		value, err := s.handle(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		res := value.(al.Inputs)
		question, ok := res["question"].(al.Inputs)
		if !ok || res["status"] != "waiting" || res["completed"] != i+5 || res["outputs"] != nil ||
			question["step"] != step.name || question["op"] != step.op() {
			t.Fatalf("%s: unexpected host request: %v", step.name, res)
		}
		if step.name == "open_mr" && question["url"] != "https://gitlab.ozon.ru/sample/project/-/merge_requests/42" {
			t.Fatal("MR URL not bound to the message")
		}
		q.Checkpoint = res["checkpoint"].(*al.Checkpoint)
		if step.name == "click_approve" {
			q.Answers[step.name] = "unsupported"
			if _, err := s.handle(ctx, q); !al.Is(err, al.Invalid) {
				t.Fatal("accepted an invalid receipt", err)
			}
		}
		q.Answers[step.name] = step.answers[0]
	}
	value, err := s.handle(ctx, q)
	if err != nil || !reflect.DeepEqual(value.(al.Inputs)["outputs"], expected) {
		t.Fatalf("final receipt: %v, %v", value, err)
	}
}

func TestApprovalDeniedSourceSkipsEveryOperation(t *testing.T) {
	in := al.Inputs{"channel": true, "sender": false, "repository": true, "url": "https://example.invalid"}
	names := []string{"inspected", "opened", "button", "clicked", "confirmed", "reacted", "actions"}
	for i, step := range approvalSteps {
		// There is deliberately no session. No operation should ever request a receipt.
		got, err := step.evaluate(context.Background(), in, false)
		if err != nil {
			t.Fatal(step.name, err)
		}
		in[names[i]] = got
	}
	if in["clicked"] != "skipped" || len(in["actions"].([]string)) != 0 {
		t.Fatal("rejected source produced an action")
	}
}
