// Package workspacejob constructs and checks a Worker submission artifact without a store.
package workspacejob

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
	"github.com/dizelbox-netizen/atomloom/workerqueue"
)

const MaxJobBytes = (512 << 10) + 4096

type Job struct {
	Schema   int             `json:"schema"`
	ID       string          `json:"id"`
	Formula  json.RawMessage `json:"formula"`
	Inputs   al.Inputs       `json:"inputs"`
	Attempts int             `json:"max_attempts"`
}

type Submission struct {
	ID       string
	Formula  al.Formula
	Inputs   al.Inputs
	Attempts int
	Document json.RawMessage
}

// Build emits the exact schema-1 job and checks native admission without running or enqueuing it.
func Build(ctx context.Context, atoms al.Snapshot, formula, inputText, expectedPlan, id string, attempts int) (Job, workerqueue.Snapshot, error) {
	docSource := []byte(formula)
	compiler := al.Compiler{Atoms: atoms}
	var p *al.Plan
	var authored *textdsl.Bundle
	var err error
	if textdsl.IsBundle(docSource) {
		bundle, parseErr := textdsl.ParseBundle(docSource)
		if parseErr != nil {
			return Job{}, workerqueue.Snapshot{}, safe(parseErr)
		}
		authored = &bundle
		p, err = bundle.Compile(compiler)
	} else {
		p, err = textdsl.CompileWorkflowDocument(docSource, compiler)
	}
	if err != nil {
		return Job{}, workerqueue.Snapshot{}, safe(err)
	}
	if p.Hash() != expectedPlan {
		return Job{}, workerqueue.Snapshot{}, al.Reject(al.Conflict)
	}
	if err = p.RequirePure(); err != nil {
		return Job{}, workerqueue.Snapshot{}, safe(err)
	}

	document := p.Canonical()
	if authored != nil {
		// Match compile-text: keep the complete portable bundle, not just
		// the canonical entry, even when definitions is an empty object.
		document, err = json.Marshal(authored.JSONDocument(p))
		if err != nil {
			return Job{}, workerqueue.Snapshot{}, al.Reject(al.Invalid)
		}
	} else {
		_, portable, err := textdsl.ParseBundleDocumentJSON(docSource)
		if err != nil {
			return Job{}, workerqueue.Snapshot{}, safe(err)
		}
		if portable {
			document = docSource
		}
	}
	if ctx.Err() != nil {
		return Job{}, workerqueue.Snapshot{}, al.Reject(al.Canceled)
	}
	inputs, err := DecodeInputs(inputText)
	if err != nil {
		return Job{}, workerqueue.Snapshot{}, err
	}
	export := Job{1, id, document, inputs, attempts}
	wire, err := json.Marshal(export)
	if err != nil {
		return Job{}, workerqueue.Snapshot{}, al.Reject(al.Invalid)
	}
	if len(wire)+1 > MaxJobBytes {
		return Job{}, workerqueue.Snapshot{}, al.Reject(al.Limit)
	}
	admitted, err := DecodeJob(wire, true)
	if err != nil {
		return Job{}, workerqueue.Snapshot{}, safe(err)
	}
	if admitted.Document == nil {
		document, err = json.Marshal(admitted.Formula)
		if err != nil {
			return Job{}, workerqueue.Snapshot{}, al.Reject(al.Invalid)
		}
	} else {
		document = admitted.Document
	}
	identity, err := workerqueue.CheckDocument(ctx, atoms, admitted.ID, document, admitted.Inputs, admitted.Attempts)
	if err != nil {
		return Job{}, workerqueue.Snapshot{}, safe(err)
	}
	if identity.PlanHash != expectedPlan {
		return Job{}, workerqueue.Snapshot{}, al.Reject(al.Conflict)
	}
	if ctx.Err() != nil {
		return Job{}, workerqueue.Snapshot{}, al.Reject(al.Canceled)
	}
	return export, identity, nil
}

func safe(err error) error { return al.Reject(al.CodeOf(err)) }

func DecodeJob(raw []byte, allowBundle bool) (Submission, error) {
	var empty Submission
	v, e := al.Decode(raw)
	if e != nil {
		return empty, e
	}
	body, ok := v.(al.Inputs)
	if !ok || len(body) != 5 || body["schema"] != int64(1) {
		return empty, al.Reject(al.Invalid)
	}
	id, idOK := body["id"].(string)
	f, formulaOK := body["formula"].(al.Inputs)
	inputs, inputOK := body["inputs"].(al.Inputs)
	attempts, attemptOK := body["max_attempts"].(int64)
	if !idOK || !formulaOK || !inputOK || !attemptOK || attempts < 1 || attempts > 16 {
		return empty, al.Reject(al.Invalid)
	}
	formula, e := json.Marshal(f)
	if e != nil {
		return empty, al.Reject(al.Invalid)
	}
	if allowBundle {
		_, bundle, e := textdsl.ParseBundleDocumentJSON(formula)
		if e != nil {
			return empty, e
		}
		if bundle {
			return Submission{ID: id, Inputs: inputs, Attempts: int(attempts), Document: formula}, nil
		}
	}
	document, e := al.Parse(formula)
	if e != nil {
		return empty, e
	}
	return Submission{ID: id, Formula: document, Inputs: inputs, Attempts: int(attempts)}, nil
}

// DecodeWorkspace validates the exact supplied workspace bytes and optional byte pin.
func DecodeWorkspace(raw []byte, expectedWorkspace string) (string, string, error) {
	if expectedWorkspace != "" {
		sum := sha256.Sum256(raw)
		if hex.EncodeToString(sum[:]) != expectedWorkspace {
			return "", "", al.Reject(al.Conflict)
		}
	}
	v, err := al.Decode(raw)
	if err != nil {
		return "", "", al.Reject(al.CodeOf(err))
	}
	w, ok := v.(al.Inputs)
	if !ok || len(w) != 4 || w["format"] != "atomloom.studio.workspace" || w["version"] != int64(1) {
		return "", "", al.Reject(al.Invalid)
	}
	formula, fs := w["formula"].(string)
	inputs, is := w["inputs"].(string)
	if !fs || !is || strings.TrimSpace(formula) == "" {
		return "", "", al.Reject(al.Invalid)
	}
	if len(formula) > 256<<10 || len(inputs) > 512<<10 {
		return "", "", al.Reject(al.Limit)
	}
	return formula, inputs, nil
}
func DecodeInputs(inputs string) (al.Inputs, error) {
	bindings := al.Inputs{}
	if strings.TrimSpace(inputs) != "" {
		parsed, err := al.Decode([]byte(inputs))
		if err != nil {
			return nil, al.Reject(al.CodeOf(err))
		}
		var ok bool
		bindings, ok = parsed.(al.Inputs)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
	}
	return bindings, nil
}
