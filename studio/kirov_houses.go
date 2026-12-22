package studio

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	kirov "github.com/dizelbox-netizen/atomloom/examples/kirov-houses"
)

type kirovOperations struct {
	path    func() (string, error)
	saved   func(string) (al.Inputs, error)
	refresh func(context.Context, string, string, func(string, int, int), func(kirov.SourceProgress)) (al.Inputs, error)
}

func (wb *local) kirovHouses(w http.ResponseWriter, r *http.Request) {
	serveKirovHouses(w, r, kirovOperations{path: kirov.StatePath, saved: kirov.Saved, refresh: kirov.RefreshFormula})
}

func serveKirovHouses(w http.ResponseWriter, r *http.Request, ops kirovOperations) {
	h := w.Header()
	if r.URL.Path != "/api/kirov-houses" {
		if r.URL.Path == "/kirov-houses" && r.Method == http.MethodGet {
			http.Redirect(w, r, "/#kirov-live", http.StatusTemporaryRedirect)
			return
		}
		if r.Method != http.MethodGet {
			h.Set("Allow", http.MethodGet)
			respondError(w, 405, al.Reject(al.Denied))
			return
		}
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodPost {
		h.Set("Allow", http.MethodPost)
		respondError(w, 405, al.Reject(al.Denied))
		return
	}
	if r.Header.Get("Origin") != "http://"+r.Host || (r.Header.Get("Sec-Fetch-Site") != "" && r.Header.Get("Sec-Fetch-Site") != "same-origin") {
		respondError(w, 403, al.Reject(al.Denied))
		return
	}
	mimeType, _, e := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if e != nil || mimeType != "application/json" {
		respondError(w, 415, al.Reject(al.Invalid))
		return
	}
	b, e := io.ReadAll(http.MaxBytesReader(w, r.Body, 7*kirov.MaxWorkflowSource+128))
	if e != nil {
		respondError(w, 400, al.Reject(al.Invalid))
		return
	}
	raw, e := al.Decode(b)
	m, ok := raw.(al.Inputs)
	op, named := m["op"].(string)
	source, supplied := m["formula"].(string)
	editor := op == "inspect" || op == "execute" || op == "inspect-saved"
	if e != nil || !ok || !named || (!editor && op != "saved" && op != "refresh" && op != "check") ||
		(len(m) != 1 && (op == "saved" || len(m) != 2 || !supplied)) || ((editor || op == "check") && !supplied) {
		respondError(w, 400, al.Reject(al.Invalid))
		return
	}
	if !supplied {
		source = kirov.WorkflowFormula()
	}
	var reply al.Inputs
	var graph graphView
	if op != "saved" {
		p, err := kirov.InspectFormula(source)
		if err != nil {
			msg := "Формула не прошла проверку."
			var detail *al.Error
			if errors.As(err, &detail) {
				switch detail.Stage {
				case "parse":
					msg = detail.Node + ": " + detail.Message
				case "editor":
					msg = detail.Message
				}
			}
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(422)
			_ = json.NewEncoder(w).Encode(al.Inputs{"diagnostic": msg})
			return
		}
		if op == "check" {
			respondJSON(w, al.Inputs{"contract": p.Contract()})
			return
		}
		canonical := p.Canonical()
		graph, err = compiledGraph(p, canonical)
		if err != nil {
			respondError(w, 500, al.Reject(al.Failed))
			return
		}
		if editor {
			contract, ce := json.MarshalIndent(p.Contract(), "", "  ")
			if ce != nil {
				respondError(w, 500, al.Reject(al.Failed))
				return
			}
			reply = al.Inputs{"hash": p.Hash(), "canonical": string(canonical), "graph": graph, "contract_json": string(contract)}
			if op == "inspect" {
				details, err := formulaDetails(canonical, source, graph)
				if err != nil {
					respondError(w, 500, al.Reject(al.Failed))
					return
				}
				reply["details"] = details
				respondJSON(w, reply)
				return
			}
		}
	}
	path, e := ops.path()
	if e != nil {
		respondError(w, 503, e)
		return
	}
	if op == "saved" || op == "inspect-saved" {
		out, e := ops.saved(path)
		if e != nil {
			respondError(w, 422, e)
			return
		}
		if editor {
			addKirovResult(reply, out)
			respondJSON(w, reply)
			return
		}
		respondJSON(w, al.Inputs{"saved": out})
		return
	}
	if e := http.NewResponseController(w).SetWriteDeadline(time.Now().Add(38 * time.Second)); e != nil {
		respondError(w, 503, al.Reject(al.Unavailable))
		return
	}
	ctx, stop := context.WithTimeout(r.Context(), 34*time.Second)
	defer stop()
	stream := startPreviewStream(w, stop)
	if stream == nil {
		respondError(w, 503, al.Reject(al.Unavailable))
		return
	}
	stream.line([]byte(`{"type":"accepted"}`))
	if ctx.Err() != nil {
		return
	}
	onStep := stream.observer(graph.Steps)
	out, e := ops.refresh(ctx, path, source, onStep, func(report kirov.SourceProgress) {
		event := al.Inputs{"type": "source", "source": report.Source, "status": report.Status, "candidates": report.Candidates}
		if report.DocumentSteps != nil {
			event["document_steps"] = report.DocumentSteps
		}
		frame, e := json.Marshal(event)
		if e == nil {
			stream.line(frame)
		}
	})
	if e != nil {
		stream.fail(al.CodeOf(e))
		return
	}
	if editor {
		addKirovResult(reply, out)
		stream.finish(reply)
		return
	}
	stream.finish(out)
}

func addKirovResult(reply al.Inputs, out al.Inputs) {
	if out == nil {
		reply["kirov_count"] = -1
		return
	}
	b, _ := json.MarshalIndent(out, "", "  ")
	// Avoid exceeding the streaming envelope when pretty-printed output is large.
	if len(b) > maxResponse*3/4 {
		b, _ = json.Marshal(out)
	}
	reply["outputs"] = string(b)
	if rows, ok := out["listings"].([]any); ok {
		reply["kirov_count"] = len(rows)
	}
}
