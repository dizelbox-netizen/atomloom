// Package protocol handles one pure AtomLoom JSON request over standard streams.
package protocol

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

// Version is the supported JSON wire version.
const Version = 1

// Adapter uses a trusted, statically linked registry snapshot. Formula control
// is pure-policy-only: this is not an OS sandbox for Go implementations,
// which can perform any action permitted to the containing process.
// The zero value exposes an empty catalog and reports a development build.
type Adapter struct {
	Atoms al.Snapshot
	Build string
}

const topLevelTraceScope = "top_level"

type completedStep struct {
	ID         string  `json:"id"`
	OutputKind al.Kind `json:"output_kind"`
	State      string  `json:"state"`
}

type executionTrace struct {
	Scope string          `json:"scope"`
	Steps []completedStep `json:"steps"`
}

var requestID = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9._-]{0,95}$")
var planPin = regexp.MustCompile("^[0-9a-f]{64}$")

func fieldsOnly(in al.Inputs, keys ...string) bool {
	for k := range in {
		found := false
		for _, allowed := range keys {
			if k == allowed {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}
func protocolFailure(out io.Writer, id string, code al.Code, message string) int {
	return protocolReply(out, al.Inputs{"protocol": Version, "request_id": id, "state": "failed",
		"error": al.Inputs{"code": code, "message": message}})
}

func protocolReply(out io.Writer, data al.Inputs) int {
	b, err := json.Marshal(data)
	if err != nil || len(b)+1 > al.MaxBytes {
		return 1
	}
	if n, err := out.Write(append(b, '\n')); err != nil || n != len(b)+1 {
		return 1
	}
	return 0
}

// Invoke reads a single bounded UTF-8 message, reports formula failures in-band,
// and never accepts checkpoint, filesystem, provider or guard authority. It
// returns CLI status 0 for a protocol reply (including a structured rejection).
func (a Adapter) Invoke(ctx context.Context, in io.Reader, out, stderr io.Writer) int {
	raw, err := io.ReadAll(io.LimitReader(in, al.MaxBytes+1))
	if err != nil || len(raw) > al.MaxBytes {
		_, _ = io.WriteString(stderr, "invalid protocol input size\n")
		return 1
	}
	v, err := al.Decode(raw)
	if err != nil {
		_, _ = io.WriteString(stderr, "invalid protocol JSON\n")
		return 1
	}
	envelope, ok := v.(al.Inputs)
	id, _ := envelope["request_id"].(string)
	if !ok || !requestID.MatchString(id) {
		_, _ = io.WriteString(stderr, "invalid protocol request identity\n")
		return 1
	}
	if envelope["protocol"] != int64(Version) {
		return protocolFailure(out, id, al.Version, "unsupported protocol version")
	}
	payload, ok := envelope["payload"].(al.Inputs)
	op, opOK := envelope["op"].(string)
	if len(envelope) != 4 || !fieldsOnly(envelope, "protocol", "request_id", "op", "payload") || !ok || !opOK {
		return protocolFailure(out, id, al.Invalid, "invalid request envelope")
	}
	body := al.Inputs{"protocol": Version, "request_id": id, "state": "completed"}
	if op == "capabilities" {
		if len(payload) != 0 {
			return protocolFailure(out, id, al.Invalid, "capabilities payload must be empty")
		}
		version := a.Build
		if version == "" || len(version) > 128 {
			version = "(devel)"
		}
		catalog := []al.Spec{}
		for _, atom := range a.Atoms.Catalog() {
			if atom.Effect == al.Pure {
				catalog = append(catalog, atom)
			}
		}
		body["capabilities"] = al.Inputs{"build": version, "protocols": []int{Version}, "formula_schemas": []int{1},
			"operations": []string{"capabilities", "validate", "explain", "run", "contract", "compile_text", "render_text", "atom_search", "measure"}, "atoms": catalog, "effects": []string{"pure"}}
		if b, err := json.Marshal(body); err != nil || len(b)+1 > al.MaxBytes {
			return protocolFailure(out, id, al.Limit, "response exceeds protocol limit")
		}
		return protocolReply(out, body)
	}
	if op == "atom_search" {
		q, e := DecodeAtomSearchPayload(payload)
		if e != nil {
			return safeProtocolError(out, id, e, nil)
		}
		page, e := a.Atoms.Search(q)
		if e != nil {
			return safeProtocolError(out, id, e, nil)
		}
		body["page"] = page
		if b, e := json.Marshal(body); e != nil || len(b)+1 > al.MaxBytes {
			return protocolFailure(out, id, al.Limit, "response exceeds protocol limit")
		}
		return protocolReply(out, body)
	}
	if op == "compile_text" {
		source, ok := payload["source"].(string)
		if len(payload) != 1 || !ok || source == "" {
			return protocolFailure(out, id, al.Invalid, "source must be formula text")
		}
		var plan *al.Plan
		var formula any
		compiler := al.Compiler{Atoms: a.Atoms}
		raw := []byte(source)
		if textdsl.IsBundle(raw) {
			b, e := textdsl.ParseBundle(raw)
			if e == nil {
				plan, e = b.Compile(compiler)
			}
			if e != nil {
				return safeProtocolError(out, id, e, nil)
			}
			formula = b.JSONDocument(plan)
		} else {
			f, e := textdsl.Parse(raw)
			if e == nil {
				plan, e = compiler.Compile(f)
			}
			if e != nil {
				return safeProtocolError(out, id, e, nil)
			}
			formula = json.RawMessage(plan.Canonical())
		}
		body["plan_hash"], body["formula"], body["contract"] = plan.Hash(), formula, plan.Contract()

		if b, err := json.Marshal(body); err != nil || len(b)+1 > al.MaxBytes {
			return protocolFailure(out, id, al.Limit, "response exceeds protocol limit")
		}
		return protocolReply(out, body)
	}
	if op != "validate" && op != "explain" && op != "run" && op != "contract" && op != "render_text" && op != "measure" {
		return protocolFailure(out, id, al.Denied, "operation is not supported by this pure profile")
	}
	failFormula := func(err error) int {
		if op == "measure" {
			return protocolFailure(out, id, al.CodeOf(err), "measurement rejected or failed")
		}
		return safeProtocolError(out, id, err, nil)
	}
	fields := []string{"formula"}
	if op != "contract" && op != "render_text" {
		fields = append(fields, "inputs")
	}
	if op == "run" {
		fields = append(fields, "trace", "expect_plan")
	}
	if !fieldsOnly(payload, fields...) {
		return protocolFailure(out, id, al.Invalid, "unknown formula payload field")
	}
	var expectedPlan string
	if value, present := payload["expect_plan"]; present {
		expectedPlan, ok = value.(string)
		if !ok || !planPin.MatchString(expectedPlan) {
			return protocolFailure(out, id, al.Invalid, "invalid expected plan hash")
		}
	}
	var trace *executionTrace
	if value, present := payload["trace"]; present {
		scope, ok := value.(string)
		if !ok || scope != topLevelTraceScope {
			return protocolFailure(out, id, al.Invalid, "unsupported run trace scope")
		}
		trace = &executionTrace{Scope: scope}
	}
	formula, ok := payload["formula"].(al.Inputs)
	if !ok {
		return protocolFailure(out, id, al.Invalid, "formula must be an object")
	}
	formulaBytes, err := json.Marshal(formula)
	if err != nil {
		return protocolFailure(out, id, al.Invalid, "invalid formula")
	}
	c := al.Compiler{Atoms: a.Atoms}
	plan, err := textdsl.CompileDocumentJSON(formulaBytes, c)
	if err != nil {
		return failFormula(err)
	}
	if expectedPlan != "" && expectedPlan != plan.Hash() {
		return protocolFailure(out, id, al.Version, "compiled plan does not match expected hash")
	}
	var inputs al.Inputs
	if value, present := payload["inputs"]; present {
		inputs, ok = value.(al.Inputs)
		if !ok {
			return protocolFailure(out, id, al.Invalid, "inputs must be an object")
		}
		if err = plan.ValidateInputs(inputs); err != nil {
			return failFormula(err)
		}
	}
	if op != "measure" {
		body["plan_hash"] = plan.Hash()
	}
	switch op {
	case "measure":
		if inputs == nil {
			return protocolFailure(out, id, al.Invalid, "measure requires inputs")
		}
		stats, err := plan.Measure(ctx, inputs, al.Limits{Timeout: 10 * time.Second, Steps: 100000, Bytes: 16 << 20})
		if err != nil {
			return failFormula(err)
		}
		body["stats"] = stats
	case "render_text":
		rendered, e := textdsl.RenderDocumentJSON(formulaBytes)
		if e != nil {
			return safeProtocolError(out, id, e, nil)
		}
		copy, e := textdsl.CompileWorkflowDocument(rendered, c)
		if e != nil {
			return safeProtocolError(out, id, e, nil)
		}
		if copy.Hash() != plan.Hash() {
			return protocolFailure(out, id, al.Conflict, "rendered plan identity changed")
		}
		body["source"] = string(rendered)
	case "validate":
		body["valid"] = true
		body["inputs_checked"] = inputs != nil
	case "explain":
		body["plan"] = plan.Explain()
	case "contract":
		body["contract"] = plan.Contract()
	case "run":
		if inputs == nil {
			return protocolFailure(out, id, al.Invalid, "run requires inputs")
		}
		limits := al.Limits{Timeout: 10 * time.Second, Steps: 100000, Bytes: 16 << 20}
		if trace != nil {
			nodes := plan.Explain().Nodes
			trace.Steps = make([]completedStep, 0, len(nodes))
			kinds := make(map[string]al.Kind, len(nodes))
			for _, node := range nodes {
				kinds[node.ID] = node.Atom.Output
			}
			// OnStep fires only for completed top-level logical steps. It
			// does not identify actual native dispatches (e.g. on cache hits).
			limits.OnStep = func(id string, _, _ int) {
				trace.Steps = append(trace.Steps, completedStep{id, kinds[id], "completed"})
			}
		}
		outputs, err := plan.Execute(ctx, inputs, limits)
		if err != nil {
			return safeProtocolError(out, id, err, trace)
		}
		body["outputs"] = outputs
		if trace != nil {
			body["trace"] = trace
		}
	}
	if b, err := json.Marshal(body); err != nil || len(b)+1 > al.MaxBytes {
		return protocolFailure(out, id, al.Limit, "response exceeds protocol limit")
	}
	return protocolReply(out, body)
}

func safeProtocolError(out io.Writer, id string, err error, trace *executionTrace) int {
	detail := al.Inputs{"code": al.CodeOf(err), "message": "formula rejected or failed"}
	var item *al.Error
	if errors.As(err, &item) && item != nil && len(item.Node) <= 128 && len(item.Stage) <= 64 {
		// Stage/node are controlled by the compiler/error taxonomy; never emit
		// arbitrary error strings, values or stderr from an atom.
		detail["stage"], detail["node"] = item.Stage, item.Node
	}
	body := al.Inputs{"protocol": Version, "request_id": id, "state": "failed", "error": detail}
	if trace != nil {
		body["trace"] = trace
	}
	return protocolReply(out, body)
}
