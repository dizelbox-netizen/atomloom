package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/webdata"
)

func BenchmarkPublicRegistry(b *testing.B) {
	base := publicBase()
	b.Run("register", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if err := webdata.Register(std.Registry()); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("fork", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			_ = base.Fork()
		}
	})
}

func TestConcurrentProfileIsolation(t *testing.T) {
	stock := std.Registry()
	if err := webdata.Register(stock); err != nil {
		t.Fatal(err)
	}
	want := stock.Snapshot().Catalog()
	get := al.New("read", al.Ports{"url": al.String})
	get.Outputs["body"] = get.Add("get", "http.get@1.0.0", al.Args{"url": al.Ref("inputs.url")})
	doc, err := json.Marshal(get)
	if err != nil {
		t.Fatal(err)
	}
	var workers sync.WaitGroup
	for i := range 12 {
		workers.Go(func() {
			target := fmt.Sprintf("https://example.invalid/items/%d", i)
			input, err := json.Marshal(al.Inputs{"input": al.Inputs{"url": target}, "url": target, "body": target})
			if err != nil {
				t.Error(err)
				return
			}
			result, err := replayHTTP(t.Context(), request{Protocol: protocolV2, Document: doc, Input: input})
			if err != nil || result.(al.Inputs)["outputs"].(al.Inputs)["body"] != target {
				t.Errorf("replay %d crossed profile boundaries: %v, %v", i, result, err)
			}
			s := buildCatalog()
			if _, ok := s.all.Lookup("assistant.statuses@1.0.0"); !ok || !reflect.DeepEqual(want, s.public.Catalog()) {
				t.Error("host extensions escaped into the public registry")
			}
		})
	}
	workers.Wait()
	if !reflect.DeepEqual(want, publicBase().Snapshot().Catalog()) {
		t.Fatal("profile handlers changed the shared registry")
	}
}

func BenchmarkBuildCatalog(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		_ = buildCatalog()
	}
}

// The same single-step formula runs repeatedly. Compilation, request handling
// and the interpreter are measured. Process startup and socket I/O are not.
func BenchmarkBridgeShortFormula(b *testing.B) {
	s := newService()
	q := request{Protocol: protocolV2, RequestID: "probe", Action: "validate", Run: "short",
		Document: json.RawMessage(`{"schema":1,"name":"short","inputs":{"text":"string"},"steps":[{"id":"clean","use":"text.trim@1.0.0","with":{"text":{"ref":"inputs.text"}}}],"outputs":{"value":{"ref":"steps.clean"}}}`),
		Input:    json.RawMessage(`{"text":"  local  "}`)}
	out, err := s.handle(context.Background(), q)
	if err != nil {
		b.Fatal(err)
	}
	q.ExpectPlan = out.(al.Inputs)["hash"].(string)
	for _, action := range []string{"validate", "run"} {
		q.Action = action
		raw, err := json.Marshal(q)
		if err != nil {
			b.Fatal(err)
		}
		b.Run(action, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				rec := httptest.NewRecorder()
				s.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v2", bytes.NewReader(raw)))
				if rec.Code != http.StatusOK {
					b.Fatal(rec.Body.String())
				}
			}
		})
	}
}

func TestSharedCatalogKeepsSessionsSeparate(t *testing.T) {
	s := newService()
	f := al.New("separate", al.Ports{"text": al.String})
	f.Outputs["rows"] = f.Add("a_status", "assistant.statuses@1.0.0", al.Args{})
	owner := f.Add("b_owner", "assistant.owner@1.0.0", al.Args{"request": al.Ref("inputs.text")})
	f.Outputs["reply"] = f.Add("c_reason", "assistant.reason@1.0.0", al.Args{"request": owner})
	doc, err := json.Marshal(f)
	if err != nil {
		t.Fatal(err)
	}
	valid, err := s.handle(context.Background(), request{Protocol: protocol, Action: "validate", Document: doc})
	if err != nil {
		t.Fatal(err)
	}
	pin := valid.(al.Inputs)["hash"].(string)
	var workers sync.WaitGroup
	start := make(chan struct{})
	for worker := range cap(s.slots) {
		workers.Go(func() {
			<-start
			for iteration := range 20 {
				id := fmt.Sprintf("session-%d-%d", worker, iteration)
				input, _ := json.Marshal(al.Inputs{"text": id})
				rows := []taskStatus{{ID: id, Status: "open"}}
				q := request{Protocol: protocolV2, Action: "run", Document: doc, Input: input, Run: id,
					ExpectPlan: pin, Statuses: &rows, Answers: map[string]string{}}
				for _, step := range []struct{ name, op, message, answer string }{
					{"b_owner", "assistant.owner", id, id + "-owner"},
					{"c_reason", "assistant.reason", id + "-owner", id + "-reason"},
				} {
					result, err := s.handle(context.Background(), q)
					if err != nil {
						t.Errorf("%s waiting: %v", id, err)
						return
					}
					reply := result.(al.Inputs)
					want := al.Inputs{"op": step.op, "request": step.message, "step": step.name}
					if reply["status"] != "waiting" || !reflect.DeepEqual(reply["question"], want) {
						t.Errorf("%s: unexpected question %v", id, reply["question"])
						return
					}
					q.Checkpoint = reply["checkpoint"].(*al.Checkpoint)
					q.Statuses = nil // Resume must keep this run's original rows.
					q.Answers[step.name] = step.answer
				}
				result, err := s.handle(context.Background(), q)
				if err != nil {
					t.Errorf("%s completion: %v", id, err)
					return
				}
				want := al.Inputs{"rows": []any{al.Inputs{"id": id, "status": "open"}}, "reply": id + "-reason"}
				got := result.(al.Inputs)
				if got["status"] != "succeeded" || !reflect.DeepEqual(got["outputs"], want) {
					t.Errorf("%s: unexpected outputs %v", id, got["outputs"])
					return
				}
			}
		})
	}
	close(start)
	workers.Wait()
	if len(s.runs) != 0 {
		t.Fatal("completed runs still active")
	}
	// A new request without a source must never reuse another run's rows.
	_, err = s.handle(context.Background(), request{Protocol: protocolV2, Action: "run", Run: "empty",
		Input: json.RawMessage(`{"text":"empty"}`), Document: doc, ExpectPlan: pin})
	if !al.Is(err, al.Unavailable) {
		t.Fatal(err)
	}
}
