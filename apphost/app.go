// Package apphost compiles declarative AtomLoom applications into bounded HTTP handlers.
package apphost

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

const (
	maxManifest = 1 << 20
	maxBody     = 256 << 10
	maxResponse = 1 << 20
)

var (
	id        = regexp.MustCompile("^[a-zA-Z][a-zA-Z0-9_-]{0,63}$")
	routePath = regexp.MustCompile("^(/[a-zA-Z0-9_-]+)*/?$")
)

type manifest struct {
	Schema     int                        `json:"schema"`
	Name       string                     `json:"name"`
	Operations map[string]json.RawMessage `json:"operations"`
	Routes     []routeConfig              `json:"routes"`
}

type routeConfig struct {
	Method          string          `json:"method"`
	Path            string          `json:"path"`
	Use             string          `json:"use"`
	Format          string          `json:"format"`
	Output          string          `json:"output"`
	RequestObject   json.RawMessage `json:"request_object,omitempty"`
	RequestRecords  json.RawMessage `json:"request_records,omitempty"`
	ResponseRecords json.RawMessage `json:"response_records,omitempty"`
	ResponseObject  json.RawMessage `json:"response_object,omitempty"`
}

// Route describes the public request and response contract, not its implementation.
type Route struct {
	Method string   `json:"method"`
	Path   string   `json:"path"`
	Format string   `json:"format"`
	Output string   `json:"output"`
	Inputs al.Ports `json:"inputs"`
	Plan   string   `json:"plan"`
}

// Report contains stable startup metadata. Formulas are not exposed via HTTP.
type Report struct {
	Name       string            `json:"name"`
	Operations map[string]string `json:"operations"`
	Routes     []Route           `json:"routes"`
}

type compiledRoute struct {
	cfg             routeConfig
	plan            *al.Plan
	requestObject   *requestObjectRule
	requestRecords  []requestRecordsRule
	responseRecords *recordRule
	responseObject  *responseObjectRule
}

type Application struct {
	report Report
	routes map[string]map[string]compiledRoute
	slots  chan struct{}
}

// Compile validates every named operation, including unused operations, before
// serving. The HTTP profile intentionally grants no host effects or capabilities.
func Compile(raw []byte, atoms al.Snapshot) (*Application, error) {
	return CompileWith(raw, al.Compiler{Atoms: atoms})
}

// CompileWith links an application to a host-selected library of named formulas.
// Any effect grants from the caller's compiler are intentionally ignored.
func CompileWith(raw []byte, library al.Compiler) (*Application, error) {
	if len(raw) > maxManifest {
		return nil, al.Reject(al.Limit)
	}
	// Core Decode rejects duplicate keys and bounds structural complexity.
	decoded, err := al.Decode(raw)
	if err != nil {
		return nil, err
	}
	doc, ok := decoded.(al.Inputs)
	if !ok || !exactFields(doc, "schema", "name", "operations", "routes") {
		return nil, al.Reject(al.Invalid)
	}
	version, ok := doc["schema"].(int64)
	if !ok || (version != 1 && version != 2 && version != 3 && version != 4 && version != 5) {
		return nil, al.Reject(al.Invalid)
	}
	routes, ok := doc["routes"].([]any)
	if !ok || len(routes) == 0 || len(routes) > 64 {
		return nil, al.Reject(al.Invalid)
	}
	objectRules := make([]*responseObjectRule, len(routes))
	hasResponseObject, hasRequestObject := false, false
	requestObjects := make([]*requestObjectRule, len(routes))
	for i, route := range routes {
		object, ok := route.(al.Inputs)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		if raw, optsIn := object["request_object"]; optsIn {
			if version != 5 || object["method"] != "POST" || object["format"] != "json" {
				return nil, al.Reject(al.Invalid)
			}
			rule, err := parseRequestObject(raw)
			if err != nil {
				return nil, err
			}
			requestObjects[i], hasRequestObject = &rule, true
			object = maps.Clone(object)
			delete(object, "request_object")
		}
		if raw, optsIn := object["response_object"]; optsIn {
			if version < 4 || object["method"] != "POST" || object["format"] != "json" ||
				!(exactFields(object, "method", "path", "use", "format", "output", "response_object") ||
					exactFields(object, "method", "path", "use", "format", "output", "request_records", "response_object")) {
				return nil, al.Reject(al.Invalid)
			}
			rule, err := parseResponseObject(raw)
			if err != nil {
				return nil, err
			}
			objectRules[i], hasResponseObject = &rule, true
			continue
		}
		if !(exactFields(object, "method", "path", "use", "format", "output") ||
			version >= 2 && exactFields(object, "method", "path", "use", "format", "output", "request_records") ||
			version >= 3 && (exactFields(object, "method", "path", "use", "format", "output", "response_records") || exactFields(object, "method", "path", "use", "format", "output", "request_records", "response_records"))) {
			return nil, al.Reject(al.Invalid)
		}
	}
	if version == 4 && !hasResponseObject || version == 5 && !hasRequestObject {
		return nil, al.Reject(al.Invalid)
	}
	var m manifest
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&m); err != nil || int64(m.Schema) != version || !id.MatchString(m.Name) ||
		m.Operations == nil || len(m.Operations) > 96 || len(m.Routes) == 0 || len(m.Routes) > 64 {
		return nil, al.Reject(al.Invalid)
	}
	a := &Application{
		report: Report{Name: m.Name, Operations: map[string]string{}},
		routes: map[string]map[string]compiledRoute{},
		slots:  make(chan struct{}, 16),
	}
	forms := make(map[string]al.Formula, len(m.Operations)+len(library.Formulas))
	maps.Copy(forms, library.Formulas)
	private := map[string]bool{}
	add := func(k string, f al.Formula) error {
		if !al.ValidOperationKey(k) {
			return fmt.Errorf("operation %q: %w", k, al.Reject(al.Version))
		}
		_, exists := forms[k]
		if _, native := library.Atoms.Lookup(k); native || exists {
			return fmt.Errorf("operation %q: %w", k, al.Reject(al.Conflict))
		}
		forms[k] = f
		return nil
	}
	for _, k := range slices.Sorted(maps.Keys(m.Operations)) {
		b, recognized, e := textdsl.ParseBundleDocumentJSON(m.Operations[k])
		if e != nil {
			return nil, fmt.Errorf("operation %q: %w", k, e)
		}
		if recognized {
			if e = add(k, b.Entry); e != nil {
				return nil, e
			}
			for _, key := range slices.Sorted(maps.Keys(b.Definitions)) {
				if _, conflict := m.Operations[key]; conflict {
					return nil, fmt.Errorf("internal operation %q: %w", key, al.Reject(al.Conflict))
				}
				if len(private) >= 96 {
					return nil, al.Reject(al.Limit)
				}
				if e = add(key, b.Definitions[key]); e != nil {
					return nil, e
				}
				private[key] = true
			}
		} else {
			f, e := al.Parse(m.Operations[k])
			if e != nil {
				return nil, fmt.Errorf("operation %q: %w", k, e)
			}
			if e = add(k, f); e != nil {
				return nil, e
			}
		}
	}

	c := al.Compiler{Atoms: library.Atoms, Formulas: forms}
	for _, key := range slices.Sorted(maps.Keys(private)) {
		if _, e := c.Compile(forms[key]); e != nil {
			return nil, fmt.Errorf("internal operation %q: %w", key, e)
		}
	}
	plans := make(map[string]*al.Plan, len(forms))
	for _, k := range slices.Sorted(maps.Keys(m.Operations)) {
		f := forms[k]
		if gaps := c.Gaps(f, nil); len(gaps) != 0 {
			return nil, fmt.Errorf("operation %q requires %q: %w", k, gaps[0].Operation, al.Reject(gaps[0].Reason))
		}
		p, e := c.Compile(f)
		if e != nil {
			return nil, fmt.Errorf("operation %q: %w", k, e)
		}
		a.report.Operations[k] = p.Hash()
		plans[k] = p
	}
	for routeIndex, route := range m.Routes {
		if (route.Method != "GET" && route.Method != "POST") || len(route.Path) > 200 ||
			!strings.HasPrefix(route.Path, "/") || !routePath.MatchString(route.Path) || !al.ValidOperationKey(route.Use) ||
			(route.Path != "/" && strings.HasSuffix(route.Path, "/")) {
			return nil, fmt.Errorf("route %q %q: %w", route.Method, route.Path, al.Reject(al.Invalid))
		}
		if private[route.Use] {
			return nil, fmt.Errorf("route %q references internal bundle operation: %w", route.Path, al.Reject(al.Denied))
		}

		p, ok := plans[route.Use]
		if !ok {
			f, found := forms[route.Use]
			if !found {
				return nil, fmt.Errorf("route %q %q: %w", route.Method, route.Path, al.Reject(al.Version))
			}
			if gaps := c.Gaps(f, nil); len(gaps) != 0 {
				return nil, fmt.Errorf("route %q requires %q: %w", route.Path, gaps[0].Operation, al.Reject(gaps[0].Reason))
			}
			var e error
			p, e = c.Compile(f)
			if e != nil {
				return nil, fmt.Errorf("route %q: %w", route.Path, e)
			}
			plans[route.Use] = p
			a.report.Operations[route.Use] = p.Hash()
		}
		k, found := p.Explain().Outputs[route.Output]
		if !found || !(route.Format == "json" || (route.Format == "text" || route.Format == "html") && k == al.String) {
			return nil, fmt.Errorf("route %q %q: %w", route.Method, route.Path, al.Reject(al.Invalid))
		}
		inputs := p.Inputs()
		if route.Method == "GET" {
			for _, kind := range inputs {
				if kind != al.String && kind != al.Int && kind != al.Bool {
					return nil, fmt.Errorf("route %q: GET requires scalar inputs: %w", route.Path, al.Reject(al.Invalid))
				}
			}
		}
		if a.routes[route.Path] == nil {
			a.routes[route.Path] = map[string]compiledRoute{}
		}
		if _, exists := a.routes[route.Path][route.Method]; exists {
			return nil, fmt.Errorf("duplicate %s %s: %w", route.Method, route.Path, al.Reject(al.Conflict))
		}
		requestObject := requestObjects[routeIndex]
		if requestObject != nil && inputs[requestObject.port] != al.Object {
			return nil, al.Reject(al.Invalid)
		}
		var rules []requestRecordsRule
		if route.RequestRecords != nil {
			if route.Method != "POST" || route.Format != "json" {
				return nil, al.Reject(al.Invalid)
			}
			var e error
			rules, e = parseRequestRecords(route.RequestRecords, inputs)
			if e != nil {
				return nil, e
			}
		}
		var response *recordRule
		if route.ResponseRecords != nil {
			if route.Method != "POST" || route.Format != "json" || k != al.Records {
				return nil, al.Reject(al.Invalid)
			}
			obj, e := al.Decode(route.ResponseRecords)
			if e != nil {
				return nil, e
			}
			r, e := parseRecordRule(obj)
			if e != nil {
				return nil, e
			}
			response = &r
		}
		object := objectRules[routeIndex]
		if object != nil && k != al.Object {
			return nil, al.Reject(al.Invalid)
		}
		a.routes[route.Path][route.Method] = compiledRoute{
			cfg: route, plan: p, requestObject: requestObject, requestRecords: rules, responseRecords: response, responseObject: object,
		}
		a.report.Routes = append(a.report.Routes, Route{route.Method, route.Path, route.Format, route.Output, inputs, p.Hash()})
	}
	return a, nil
}

func exactFields(doc al.Inputs, keys ...string) bool {
	if len(doc) != len(keys) {
		return false
	}
	for _, k := range keys {
		if _, exists := doc[k]; !exists {
			return false
		}
	}
	return true
}

func (a *Application) Report() Report {
	r := a.report
	r.Operations = maps.Clone(r.Operations)
	r.Routes = slices.Clone(r.Routes)
	for i := range r.Routes {
		r.Routes[i].Inputs = maps.Clone(r.Routes[i].Inputs)
	}
	return r
}

func replyError(w http.ResponseWriter, status int, code string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": code})
}

func queryInput(r *http.Request, ports al.Ports) (al.Inputs, bool) {
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil || len(query) != len(ports) {
		return nil, false
	}
	out := al.Inputs{}
	for k, kind := range ports {
		v := query[k]
		if len(v) != 1 {
			return nil, false
		}
		switch kind {
		case al.String:
			out[k] = v[0]
		case al.Bool:
			if v[0] != "true" && v[0] != "false" {
				return nil, false
			}
			out[k] = v[0] == "true"
		case al.Int:
			n, e := strconv.ParseInt(v[0], 10, 64)
			if e != nil {
				return nil, false
			}
			out[k] = n
		}
	}
	return out, true
}

func (a *Application) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'; frame-ancestors 'none'; form-action 'none'")
	w.Header().Set("Referrer-Policy", "no-referrer")
	methods := a.routes[r.URL.Path]
	if len(methods) == 0 || r.URL.EscapedPath() != r.URL.Path {
		replyError(w, 404, "route_not_found")
		return
	}
	route, ok := methods[r.Method]
	if !ok {
		w.Header().Set("Allow", strings.Join(slices.Sorted(maps.Keys(methods)), ", "))
		replyError(w, 405, "method_not_allowed")
		return
	}
	select {
	case a.slots <- struct{}{}:
		defer func() { <-a.slots }()
	default:
		replyError(w, 503, "busy")
		return
	}
	var input al.Inputs
	if r.Method == "GET" {
		if len(r.URL.RawQuery) > 8192 {
			replyError(w, 414, "limit")
			return
		}
		input, ok = queryInput(r, route.plan.Inputs())
		if !ok {
			replyError(w, 400, "invalid_input")
			return
		}
	} else {
		contentType, _, e := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if e != nil || contentType != "application/json" || r.URL.RawQuery != "" {
			replyError(w, 415, "expected_json_body")
			return
		}
		data, e := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
		if e != nil {
			replyError(w, 413, "invalid_or_oversize_body")
			return
		}
		v, e := al.Decode(data)
		input, ok = v.(al.Inputs)
		if e != nil || !ok {
			replyError(w, 400, "invalid_input")
			return
		}
	}
	out, err := route.execute(r.Context(), input)
	if err != nil {
		code := al.CodeOf(err)
		status := 422
		if code == al.Canceled {
			status = 504
		}
		if code == al.Failed {
			status = 500
		}
		replyError(w, status, string(code))
		return
	}
	v := out[route.cfg.Output]
	ctype := "application/json"
	var payload []byte
	if route.cfg.Format == "json" {
		payload, err = json.Marshal(v)
	} else {
		payload = []byte(v.(string))
		ctype = "text/plain"
		if route.cfg.Format == "html" {
			ctype = "text/html"
		}
	}
	if err != nil || len(payload) > maxResponse {
		replyError(w, 500, "response_limit")
		return
	}
	w.Header().Set("Content-Type", ctype+"; charset=utf-8")
	_, _ = w.Write(payload)
}
