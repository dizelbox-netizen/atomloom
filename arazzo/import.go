// Package arazzo imports a small compile-only offline subset of Arazzo 1.0.1.
package arazzo

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"maps"
	"regexp"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
)

const MaxDocumentBytes = 256 << 10

var ident = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]{0,63}$`)
var alias = regexp.MustCompile(`^\./[A-Za-z][A-Za-z0-9_-]{0,63}\.json$`)
var route = regexp.MustCompile(`^(/[A-Za-z0-9_-]+)+$`)

type ImportReport struct {
	Status        string          `json:"status"`
	WorkflowID    string          `json:"workflow_id"`
	PlanHash      string          `json:"plan_hash"`
	ArazzoSHA256  string          `json:"arazzo_sha256"`
	SourceSHA256  string          `json:"source_sha256"`
	MappingSHA256 string          `json:"mapping_sha256"`
	Document      json.RawMessage `json:"document"`
}
type operation struct {
	ports  al.Ports
	output al.Kind
}

func invalid() error { return al.Reject(al.Invalid) }
func object(v any, fields ...string) (al.Inputs, bool) {
	m, ok := v.(al.Inputs)
	if !ok || len(m) != len(fields) {
		return nil, false
	}
	for _, k := range fields {
		if _, has := m[k]; !has {
			return nil, false
		}
	}
	return m, true
}
func input(raw []byte) (al.Inputs, error) {
	if len(raw) > MaxDocumentBytes {
		return nil, al.Reject(al.Limit)
	}
	v, e := al.Decode(raw)
	if e != nil {
		return nil, al.Reject(al.CodeOf(e))
	}
	m, ok := v.(al.Inputs)
	if !ok {
		return nil, invalid()
	}
	return m, nil
}
func fingerprint(raw []byte) string   { d := sha256.Sum256(raw); return hex.EncodeToString(d[:]) }
func identifier(v any) (string, bool) { s, ok := v.(string); return s, ok && ident.MatchString(s) }
func info(v any) bool {
	m, ok := object(v, "title", "version")
	if !ok {
		return false
	}
	title, t := m["title"].(string)
	version, w := m["version"].(string)
	return t && w && title != "" && version != "" && len(title) <= 256 && len(version) <= 64
}
func scalar(v any) al.Kind {
	m, ok := v.(al.Inputs)
	if !ok {
		return ""
	}
	switch m["type"] {
	case "boolean":
		if len(m) == 1 {
			return al.Bool
		}
	case "string":
		if len(m) == 1 {
			return al.String
		}
	case "integer":
		if len(m) == 2 && m["format"] == "int64" {
			return al.Int
		}
	}
	return ""
}
func query(v any, values bool) (string, al.Inputs, bool) {
	var fields []string
	if values {
		fields = []string{"name", "in", "value"}
	} else {
		fields = []string{"name", "in", "required", "schema"}
	}
	m, ok := object(v, fields...)
	if !ok || m["in"] != "query" {
		return "", nil, false
	}
	name, ok := identifier(m["name"])
	return name, m, ok
}
func sourceOperations(doc al.Inputs) (map[string]operation, error) {
	m, ok := object(doc, "openapi", "info", "paths")
	if !ok || m["openapi"] != "3.1.0" || !info(m["info"]) {
		return nil, invalid()
	}
	paths, ok := m["paths"].(al.Inputs)
	if !ok || len(paths) == 0 {
		return nil, invalid()
	}
	if len(paths) > 64 {
		return nil, al.Reject(al.Limit)
	}
	out := map[string]operation{}
	for path, raw := range paths {
		item, ok := object(raw, "get")
		if !route.MatchString(path) || len(path) > 256 || !ok {
			return nil, invalid()
		}
		op, ok := object(item["get"], "operationId", "parameters", "responses")
		if !ok {
			return nil, invalid()
		}
		id, ok := identifier(op["operationId"])
		if !ok {
			return nil, invalid()
		}
		if _, exists := out[id]; exists {
			return nil, al.Reject(al.Conflict)
		}
		params, ok := op["parameters"].([]any)
		if !ok {
			return nil, invalid()
		}
		if len(params) > 16 {
			return nil, al.Reject(al.Limit)
		}
		ports := al.Ports{}
		for _, p := range params {
			name, param, ok := query(p, false)
			if !ok || ports[name] != "" || param["required"] != true {
				return nil, invalid()
			}
			kind := scalar(param["schema"])
			if kind == "" {
				return nil, invalid()
			}
			ports[name] = kind
		}
		response, ok := object(op["responses"], "200")
		if !ok {
			return nil, invalid()
		}
		success, ok := object(response["200"], "description", "content")
		if !ok {
			return nil, invalid()
		}
		if d, ok := success["description"].(string); !ok || d == "" || len(d) > 256 {
			return nil, invalid()
		}
		media, ok := object(success["content"], "application/json")
		if !ok {
			return nil, invalid()
		}
		schema, ok := object(media["application/json"], "schema")
		if !ok {
			return nil, invalid()
		}
		kind := scalar(schema["schema"])
		if kind == "" {
			return nil, invalid()
		}
		out[id] = operation{ports, kind}
	}
	return out, nil
}
func workflowInputs(v any) (al.Ports, error) {
	m, ok := object(v, "type", "properties", "required")
	if !ok || m["type"] != "object" {
		return nil, invalid()
	}
	props, pOK := m["properties"].(al.Inputs)
	req, rOK := m["required"].([]any)
	if !pOK || !rOK || len(props) != len(req) {
		return nil, invalid()
	}
	if len(props) > 16 {
		return nil, al.Reject(al.Limit)
	}
	out := al.Ports{}
	for _, v := range req {
		k, ok := identifier(v)
		if !ok || out[k] != "" {
			return nil, invalid()
		}
		kind := scalar(props[k])
		if kind == "" {
			return nil, invalid()
		}
		out[k] = kind
	}
	return out, nil
}

// Import validates explicitly supplied bytes and compiles a detached pure
// formula. It never resolves the nominal source alias or invokes handlers.
func Import(ctx context.Context, s al.Snapshot, arazzoJSON, openAPIJSON, mappingJSON []byte, sourceAlias, workflowID string) (ImportReport, error) {
	fail := func(e error) (ImportReport, error) { return ImportReport{}, al.Reject(al.CodeOf(e)) }
	if ctx.Err() != nil {
		return fail(al.Reject(al.Canceled))
	}
	if !alias.MatchString(sourceAlias) || !ident.MatchString(workflowID) {
		return fail(invalid())
	}
	a, e := input(arazzoJSON)
	if e != nil {
		return fail(e)
	}
	m, ok := object(a, "arazzo", "info", "sourceDescriptions", "workflows")
	if !ok || m["arazzo"] != "1.0.1" || !info(m["info"]) {
		return fail(invalid())
	}
	sources, ok := m["sourceDescriptions"].([]any)
	if !ok || len(sources) != 1 {
		return fail(invalid())
	}
	src, ok := object(sources[0], "name", "type", "url")
	if !ok || src["type"] != "openapi" || src["url"] != sourceAlias {
		return fail(invalid())
	}
	if _, ok := identifier(src["name"]); !ok {
		return fail(invalid())
	}
	flows, ok := m["workflows"].([]any)
	if !ok || len(flows) != 1 {
		return fail(invalid())
	}
	flow, ok := object(flows[0], "workflowId", "inputs", "steps", "outputs")
	if !ok || flow["workflowId"] != workflowID {
		return fail(invalid())
	}
	ports, e := workflowInputs(flow["inputs"])
	if e != nil {
		return fail(e)
	}
	doc, e := input(openAPIJSON)
	if e != nil {
		return fail(e)
	}
	operations, e := sourceOperations(doc)
	if e != nil {
		return fail(e)
	}
	bindings, e := input(mappingJSON)
	if e != nil {
		return fail(e)
	}
	if len(bindings) == 0 {
		return fail(invalid())
	}
	if len(bindings) > 64 {
		return fail(al.Reject(al.Limit))
	}
	for id, raw := range bindings {
		name, ok := raw.(string)
		op, declared := operations[id]
		if !ok || !declared || !al.ValidOperationKey(name) {
			return fail(invalid())
		}
		spec, registered := s.Lookup(name)
		if !registered || spec.Effect != al.Pure || len(spec.Capabilities) != 0 {
			return fail(al.Reject(al.Denied))
		}
		if !maps.Equal(spec.Inputs, op.ports) || spec.Output != op.output {
			return fail(al.Reject(al.Conflict))
		}
	}
	steps, ok := flow["steps"].([]any)
	if !ok || len(steps) == 0 {
		return fail(invalid())
	}
	if len(steps) > 32 {
		return fail(al.Reject(al.Limit))
	}
	f := al.New(workflowID, ports)
	// Only selected expression forms are interpreted, not arbitrary URI, pointer,
	// template fragments or literals starting with the reserved expression sigil.
	declared := map[string]struct {
		step string
		kind al.Kind
	}{}
	ref := func(v any, kind al.Kind) (al.Expr, bool) {
		if text, ok := v.(string); ok && strings.HasPrefix(text, "$") {
			if name, ok := strings.CutPrefix(text, "$inputs."); ok && ports[name] == kind {
				return al.Ref("inputs." + name), true
			}
			if x, ok := declared[text]; ok && x.kind == kind {
				return al.Ref("steps." + x.step), true
			}
			return al.Expr{}, false
		}
		return al.Value(v), al.KindOf(v) == kind
	}
	ids := map[string]bool{}
	previous := ""
	for _, raw := range steps {
		if ctx.Err() != nil {
			return fail(al.Reject(al.Canceled))
		}
		st, ok := object(raw, "stepId", "operationId", "parameters", "outputs")
		if !ok {
			return fail(invalid())
		}
		id, idOK := identifier(st["stepId"])
		opName, opOK := identifier(st["operationId"])
		if !idOK || !opOK || ids[id] {
			return fail(invalid())
		}
		atom, ok := bindings[opName].(string)
		if !ok {
			return fail(al.Reject(al.Denied))
		}
		op := operations[opName]
		ps, ok := st["parameters"].([]any)
		if !ok || len(ps) != len(op.ports) {
			return fail(invalid())
		}
		args := al.Args{}
		for _, p := range ps {
			name, param, ok := query(p, true)
			if !ok || op.ports[name] == "" {
				return fail(invalid())
			}
			if _, dup := args[name]; dup {
				return fail(invalid())
			}
			value, ok := ref(param["value"], op.ports[name])
			if !ok {
				return fail(invalid())
			}
			args[name] = value
		}
		if previous == "" {
			f.Add(id, atom, args)
		} else {
			f.Add(id, atom, args, previous)
		}
		previous, ids[id] = id, true
		if _, ok := object(st["outputs"], "value"); !ok || st["outputs"].(al.Inputs)["value"] != "$response.body" {
			return fail(invalid())
		}
		declared["$steps."+id+".outputs.value"] = struct {
			step string
			kind al.Kind
		}{id, op.output}
	}
	outputs, ok := flow["outputs"].(al.Inputs)
	if !ok || len(outputs) == 0 {
		return fail(invalid())
	}
	if len(outputs) > 16 {
		return fail(al.Reject(al.Limit))
	}
	for name, v := range outputs {
		key, ok := v.(string)
		if !ok || !ident.MatchString(name) {
			return fail(invalid())
		}
		value, ok := declared[key]
		if !ok {
			return fail(invalid())
		}
		f.Outputs[name] = al.Ref("steps." + value.step)
	}
	p, e := al.Compile(s, f)
	if e != nil {
		return fail(e)
	}
	if e = p.RequirePure(); e != nil {
		return fail(e)
	}
	if ctx.Err() != nil {
		return fail(al.Reject(al.Canceled))
	}
	return ImportReport{"import_review_only", workflowID, p.Hash(), fingerprint(arazzoJSON), fingerprint(openAPIJSON), fingerprint(mappingJSON), p.Canonical()}, nil
}
