// Package studio provides a local editor and pure formula preview.
package studio

import (
	"context"
	"embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"mime"
	"net"
	"net/http"
	"slices"
	"strings"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/apphost"
	housepolygonregistry "github.com/dizelbox-netizen/atomloom/examples/house-polygon-registry"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

//go:embed assets/index.html assets/studio.js assets/studio.css
var editorAssetFiles embed.FS

const (
	maxBody     = 1 << 20
	maxFormula  = 256 << 10
	maxInputs   = 512 << 10
	maxResponse = 1 << 20
	maxSteps    = 128
)

type stepView struct {
	ID             string    `json:"id"`
	Operation      string    `json:"operation"`
	Output         al.Kind   `json:"output"`
	Dependencies   []string  `json:"dependencies"`
	DirectInputs   []string  `json:"direct_inputs"`
	Control        string    `json:"control,omitempty"`
	Implementation string    `json:"implementation"`
	Effect         al.Effect `json:"effect"`
	Summary        string    `json:"summary,omitempty"`
	Source         string    `json:"source,omitempty"`
}
type graphView struct {
	Inputs         al.Ports                         `json:"inputs"`
	Steps          []stepView                       `json:"steps"`
	Outputs        al.Ports                         `json:"outputs"`
	OutputRefs     map[string]string                `json:"output_refs"`
	ControlTargets map[string][]compiledTarget      `json:"control_targets,omitempty"`
	PortBindings   map[string][]compiledPortBinding `json:"port_bindings,omitempty"`
}

type local struct {
	projectLab            *projectLab
	snapshot              al.Snapshot
	slots                 chan struct{}
	houseContractPlan     *al.Plan
	publicPropertyRefresh func(context.Context, func(string, int, int)) (al.Inputs, error)
	publicPropertySaved   func() (al.Inputs, bool, error)
	propertyReceiptRead   func() (*propertyReceipt, error)
	propertyReceiptWrite  func(propertyReceipt) error
}

// Serve runs the Studio only on an already bound numeric loopback listener.
func Serve(ctx context.Context, l net.Listener, snapshot al.Snapshot) error {
	// A missing entry in a custom Studio registry disables a sidecar only.
	housePlan, _ := (al.Compiler{Atoms: snapshot}).CompileJSON([]byte(housepolygonregistry.Formula()))
	wb := &local{snapshot: snapshot, slots: make(chan struct{}, 2), houseContractPlan: housePlan}
	wb.projectLab = newProjectLab(ctx, snapshot, wb.slots)
	configurePublicProperty(wb)
	return apphost.ServeHandler(ctx, l, wb)
}

func (wb *local) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Cross-Origin-Resource-Policy", "same-origin")
	h.Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self'; img-src https://ru.m2bomber.com https://media.mirkvartir.me; base-uri 'none'; frame-ancestors 'none'; form-action 'none'")
	if r.URL.RawQuery != "" || r.URL.EscapedPath() != r.URL.Path {
		http.NotFound(w, r)
		return
	}
	switch r.URL.Path {
	case "/kirov-houses", "/api/kirov-houses":
		wb.kirovHouses(w, r)
	case "/public-property", "/public-property.js", "/api/public-property":
		wb.handlePublicProperty(w, r)
	case "/lab-cookbook", "/lab-cookbook.js", "/lab-cookbook.css", "/lab-cookbook-data.json":
		serveLabCookbookAsset(w, r)
	case "/", "/studio.js", "/studio.css":
		serveEditorAsset(w, r)
	case "/api/studio-build":
		serveStudioBuild(w, r)
	case "/api/preview", "/api/preview-stream", "/api/authoring", "/api/measure", "/api/listing-sources", "/api/lab-demo", "/api/lab-compare", "/api/schedule-preview":
		if r.Method != http.MethodPost {
			h.Set("Allow", http.MethodPost)
			respondError(w, 405, al.Reject(al.Denied))
			return
		}
		if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" {
			respondError(w, 403, al.Reject(al.Denied))
			return
		}
		if r.URL.Path == "/api/listing-sources" || r.URL.Path == "/api/lab-demo" || r.URL.Path == "/api/lab-compare" || r.URL.Path == "/api/schedule-preview" {
			if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+r.Host {
				respondError(w, 403, al.Reject(al.Denied))
				return
			}
		}
		wb.handleAPI(w, r)
	default:
		http.NotFound(w, r)
	}
}

func (wb *local) handleAPI(w http.ResponseWriter, r *http.Request) {
	media, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/json" || (params["charset"] != "" && params["charset"] != "utf-8") {
		respondError(w, 415, al.Reject(al.Invalid))
		return
	}
	// Bound concurrency before reading/parsing data.
	select {
	case wb.slots <- struct{}{}:
		defer func() { <-wb.slots }()
	default:
		respondError(w, 503, al.Reject(al.Unavailable))
		return
	}
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if err != nil {
		var over *http.MaxBytesError
		if errors.As(err, &over) {
			respondError(w, 413, al.Reject(al.Limit))
			return
		}
		respondError(w, 400, al.Reject(al.Invalid))
		return
	}
	raw, err := al.Decode(b)
	if err != nil {
		respondError(w, 400, err)
		return
	}
	m, ok := raw.(al.Inputs)
	if !ok {
		respondError(w, 400, al.Reject(al.Invalid))
		return
	}
	action, _ := m["action"].(string)
	if r.URL.Path == "/api/authoring" && (action == "event_worker_review" || strings.HasPrefix(action, "lab_project_")) {
		if err := checkStructuredSampleOuterJSON(b); err != nil {
			definitionImportError(w, 400, al.CodeOf(err))
			return
		}
	}
	if r.URL.Path == "/api/preview" {
		if _, present := m["sample_fragments"]; present {
			if err := checkStructuredSampleOuterJSON(b); err != nil {
				respondError(w, 400, err)
				return
			}
		}
	}
	switch r.URL.Path {
	case "/api/authoring":
		wb.authoring(w, r, m)
	case "/api/measure":
		wb.measure(w, r, m)
	case "/api/lab-demo":
		wb.labDemo(w, r, m)
	case "/api/lab-compare":
		wb.labCompare(w, r, m)
	case "/api/schedule-preview":
		schedulePreview(w, m)
	case "/api/listing-sources":
		wb.listingSources(w, r, m)
	default:
		wb.preview(w, r, m)
	}
}

func isTextFormula(source string) bool {
	rest := strings.TrimLeft(source, " \t\r\n")
	for strings.HasPrefix(rest, "#") {
		_, tail, ok := strings.Cut(rest, "\n")
		if !ok {
			return true
		}
		rest = strings.TrimLeft(tail, " \t\r\n")
	}
	return rest == "loom" || strings.HasPrefix(rest, "loom ") || strings.HasPrefix(rest, "loom\t") ||
		strings.HasPrefix(rest, "loom\r") || strings.HasPrefix(rest, "loom\n")
}

func parseEditorFormula(source string) (al.Formula, error) {
	if isTextFormula(source) {
		return textdsl.Parse([]byte(source))
	}
	return al.Parse([]byte(source))
}

func (wb *local) compilePreviewDocument(source string) (*al.Plan, bool, error) {
	c := al.Compiler{Atoms: wb.snapshot}
	raw := []byte(source)
	var bundle textdsl.Bundle
	var hasBundle bool
	var err error
	if textdsl.IsBundle(raw) {
		hasBundle = true
		bundle, err = textdsl.ParseBundle(raw)
	} else if !isTextFormula(source) {
		bundle, hasBundle, err = textdsl.ParseBundleDocumentJSON(raw)
	}
	if err != nil {
		return nil, hasBundle, err
	}
	if hasBundle {
		if len(bundle.Entry.Steps) > maxSteps {
			return nil, true, al.Reject(al.Limit)
		}
		for _, def := range bundle.Definitions {
			if len(def.Steps) > maxSteps {
				return nil, true, al.Reject(al.Limit)
			}
		}
		p, e := bundle.Compile(c)
		return p, true, e
	}

	f, e := parseEditorFormula(source)
	if e != nil {
		return nil, false, e
	}
	if len(f.Steps) > maxSteps {
		return nil, false, al.Reject(al.Limit)
	}
	p, e := c.Compile(f)
	return p, false, e
}

func (wb *local) preview(w http.ResponseWriter, r *http.Request, m al.Inputs) {
	if _, present := m["sample_fragments"]; present {
		wb.structuredSampleFragments(w, r, m)
		return
	}
	if _, present := m[kirovBatchSamplePin]; present {
		wb.previewKirovBatchSample(w, r, m)
		return
	}
	if _, present := m[jpegGeometrySamplePin]; present {
		wb.previewJPEGGeometrySample(w, r, m)
		return
	}
	if _, present := m[srtTimingSamplePin]; present {
		wb.previewSRTTimingSample(w, r, m)
		return
	}
	if _, present := m[wavMonoSamplePin]; present {
		wb.previewWAVMonoSample(w, r, m)
		return
	}
	_, gpxPlan := m["gpx_sample_plan"]
	_, gpxBundle := m["gpx_sample_bundle"]
	if gpxPlan || gpxBundle {
		wb.previewGPXSample(w, r, m)
		return
	}
	if _, present := m[pngPairSamplePin]; present {
		wb.previewPNGPairSample(w, r, m)
		return
	}
	if _, present := m["chart_layout"]; present {
		wb.previewChartLayout(w, r, m)
		return
	}
	if _, present := m["nested_step_detail"]; present {
		wb.previewNestedStep(w, r, m)
		return
	}
	if _, present := m["step_detail"]; present {
		wb.previewOneStep(w, r, m)
		return
	}
	formula, hasFormula := m["formula"].(string)
	inputs, hasInputs := m["inputs"].(string)
	execute, hasExecute := m["execute"].(bool)
	scope, hasTrace := m["trace"]
	parallelScope, hasParallelTrace := m["parallel_trace"]
	contract, hasContract := m["contract"]
	sampleFields, hasSampleFields := m["sample_fields"]
	stepValues, hasStepValues := m["step_values"]
	ifBranches, hasIFBranches := m["if_branches"]
	textExport, hasTextExport := m["plain_text_export"]
	epubPin, hasEPUBPin := m["epub_sample_plan"]
	if hasEPUBPin {
		if r.URL.Path != "/api/preview" || r.URL.EscapedPath() != "/api/preview" || r.URL.RawQuery != "" || r.URL.ForceQuery {
			respondError(w, 400, al.Reject(al.Invalid))
			return
		}
		origins := r.Header.Values("Origin")
		if len(origins) > 1 || len(origins) == 1 && origins[0] != "http://"+r.Host {
			respondError(w, 403, al.Reject(al.Denied))
			return
		}
	}

	streaming := r.URL.Path == "/api/preview-stream"
	fieldCount := 3
	if hasEPUBPin {
		fieldCount++
	}
	if hasTextExport {
		fieldCount++
	}
	if hasIFBranches {
		fieldCount++
	}
	if hasStepValues {
		fieldCount++
	}
	if hasTrace {
		fieldCount++
	}
	if hasParallelTrace {
		fieldCount++
	}
	if hasContract {
		fieldCount++
	}
	if hasSampleFields {
		fieldCount++
	}
	if !hasFormula || !hasInputs || !hasExecute || len(m) != fieldCount ||
		(streaming && (!execute || hasTrace)) ||
		(hasParallelTrace && (!streaming || parallelScope != previewParallelTraceScope || fieldCount != 4)) ||
		(hasEPUBPin && (!execute || streaming || fieldCount != 4)) ||
		(hasTrace && (!execute || scope != previewTopLevelScope)) ||
		(hasStepValues && (stepValues != true || !execute || streaming || hasTrace)) ||
		(hasIFBranches && (ifBranches != true || !execute || streaming || hasTrace || hasStepValues)) ||
		(hasTextExport && (textExport != true || !execute || streaming || hasStepValues || hasIFBranches)) ||
		(hasSampleFields && (sampleFields != true || execute || hasContract || inputs == "")) ||
		(hasContract && (contract != true || execute || inputs != "" || streaming)) {
		respondError(w, 400, al.Reject(al.Invalid))
		return
	}
	if hasStepValues || hasIFBranches || hasTextExport || hasParallelTrace {
		if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+r.Host {
			respondError(w, 403, al.Reject(al.Denied))
			return
		}
	}
	if len(formula) > maxFormula || len(inputs) > maxInputs {
		respondError(w, 413, al.Reject(al.Limit))
		return
	}
	p, bundle, err := wb.compilePreviewDocument(formula)
	if err != nil {
		respondSourceError(w, 422, err, formula, inputs, "formula")
		return
	}
	if hasParallelTrace && p.RequirePure() != nil {
		respondError(w, 422, al.Reject(al.Denied))
		return
	}
	if hasEPUBPin {
		stock, _ := managedGallery["epub-local-spine"].fixture()
		if bundle || formula != stock || epubPin != p.Hash() || p.RequirePure() != nil || len(p.Capabilities()) != 0 {
			respondError(w, 422, al.Reject(al.Conflict))
			return
		}
	}
	canonical := p.Canonical()
	graph, err := compiledGraph(p, canonical)
	if err != nil {
		respondError(w, 500, al.Reject(al.Failed))
		return
	}
	// The ordinary Studio compiler uses only the local registry for a flat
	// document. Bundles add their own definitions and are not eligible.
	if (hasStepValues || hasIFBranches) && bundle {
		respondError(w, 422, al.Reject(al.Denied))
		return
	}
	targets, bindings := graph.ControlTargets, graph.PortBindings
	graph.ControlTargets, graph.PortBindings = nil, nil
	isHouseRegistry := wb.houseContractPlan != nil && p.Hash() == wb.houseContractPlan.Hash() &&
		string(canonical) == string(wb.houseContractPlan.Canonical())
	reply := al.Inputs{"hash": p.Hash(), "canonical": string(canonical), "graph": graph}
	if bundle {
		// The entry still serves graph clients; never offer it as the
		// download for a bundle with resolved dependencies.
		reply["bundle"] = true
		if document, e := p.PortableJSON(); e == nil && len(document) <= maxFormula {
			reply["portable"] = string(document)
			if !execute && inputs == "" && strings.HasPrefix(strings.TrimSpace(formula), "{") {
				attachInspectedProjections(reply, inspectProjectedOutputs(r.Context(), p, string(document), wb.snapshot))
			}
		}
	}
	if hasContract {
		// Keep the schema as an opaque string so the browser does not round int64.
		raw, err := json.MarshalIndent(p.Contract(), "", "  ")
		if err != nil {
			respondError(w, 500, al.Reject(al.Failed))
			return
		}
		reply["contract_json"] = string(raw)
		if isHouseRegistry {
			reply["authored_input_schema_json"] = housepolygonregistry.NormalizedInputSchema()
		}
	}
	var kirovSummary *kirovLocalSummary
	var textOutput string
	var trace *previewExecutionTrace
	var stream *previewStream
	if inputs != "" || execute {
		v, err := al.Decode([]byte(inputs))
		if err != nil {
			respondSourceError(w, 422, err, formula, inputs, "inputs")
			return
		}
		in, ok := v.(al.Inputs)
		if !ok {
			respondSourceError(w, 422, al.Reject(al.Invalid), formula, inputs, "inputs")
			return
		}
		if hasEPUBPin {
			encoded, ok := in["archive_base64"].(string)
			const maxLocalEPUB = 192 << 10
			if ok && len(encoded) > base64.StdEncoding.EncodedLen(maxLocalEPUB) {
				respondError(w, 413, al.Reject(al.Limit))
				return
			}
			raw, err := base64.StdEncoding.Strict().DecodeString(encoded)
			if !ok || err != nil || len(raw) == 0 || base64.StdEncoding.EncodeToString(raw) != encoded {
				respondError(w, 422, al.Reject(al.Invalid))
				return
			}
		}
		if !execute {
			if err = p.ValidateInputs(in); err != nil {
				respondSourceErrorWithInputIssue(w, 422, err, formula, inputs, "inputs", sampleInputIssue(err, graph.Inputs, in))
				return
			}
			if hasSampleFields {
				fields, ok := editableSampleFields(graph.Inputs, in)
				if !ok {
					respondSourceError(w, 422, al.Reject(al.Invalid), formula, inputs, "inputs")
					return
				}
				reply["sample_fields"] = fields
			}
		} else {
			limits := al.Limits{Timeout: 2 * time.Second, Steps: 2048, Bytes: maxInputs, Workers: 2}
			if hasTrace {
				trace, limits.OnStep = collectPreviewTrace(graph.Steps)
			}
			ctx := r.Context()
			var parallelWriter *previewParallelWriter
			if streaming {
				if err := p.ValidateInputs(in); err != nil {
					respondSourceError(w, 422, err, formula, inputs, "inputs")
					return
				}
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				defer cancel()
				stream = startPreviewStream(w, cancel)
				if stream == nil {
					respondError(w, 500, al.Reject(al.Unavailable))
					return
				}
				if hasParallelTrace {
					parallelWriter, err = startPreviewParallelWriter(stream, graph.Steps)
					if err != nil {
						respondError(w, 500, err)
						return
					}
					defer parallelWriter.finish(al.PreviewParallelTraceSummary{})
					limits.OnStep = parallelWriter.completed
				} else {
					limits.OnStep = stream.observer(graph.Steps)
				}
			}
			var output al.Inputs
			var rows []al.PreviewStepValue
			var branches []al.PreviewIFBranch
			if hasStepValues {
				output, rows, err = p.ExecutePreviewValues(ctx, in, limits)
			} else if hasIFBranches {
				output, branches, err = p.ExecutePreviewIF(ctx, in, limits)
			} else if parallelWriter != nil {
				var summary al.PreviewParallelTraceSummary
				output, summary, err = p.ExecutePreviewParallel(ctx, in, limits, parallelWriter.events)
				parallelWriter.finish(summary)
			} else {
				output, err = p.Execute(ctx, in, limits)
			}
			if err != nil {
				if stream != nil {
					stream.fail(al.CodeOf(err))
				} else {
					respondSourceError(w, 422, err, formula, inputs, "")
				}
				return
			}
			b, err := json.MarshalIndent(output, "", "  ")
			if err != nil {
				if stream != nil {
					stream.fail(al.Failed)
				} else {
					respondError(w, 500, al.Reject(al.Failed))
				}
				return
			}
			reply["outputs"] = string(b)
			if hasTextExport && !isHouseRegistry {
				textOutput = plainTextOutput(p, graph.Outputs, output)
			}
			if span, ok := kirovSnapshotSpan(formula, bundle, graph, b); ok {
				reply[kirovSnapshotSpanKey] = span
			}
			if isHouseRegistry {
				if summary := housePreviewSummary(output); summary != nil {
					reply["house_run_summary"] = summary
				}
			}
			if profile := kirovLocalProfile(formula, bundle, graph); profile != "" {
				kirovSummary = describeKirovLocalResult(profile, output)
			} else {
				attachRecordPreview(reply, graph.Outputs, output)
			}
			if hasStepValues {
				reply["step_values"] = rows
			}
			if hasIFBranches {
				reply["if_branches"] = branches
			}
		}
	}
	attachGraphControlTargets(reply, targets)
	attachGraphPortBindings(reply, bindings)
	attachPreviewTrace(reply, trace, len(graph.Steps))
	attachPurePreviewTraceMarker(reply, p)
	if hasStepValues || hasIFBranches {
		key := "step_values"
		if hasIFBranches {
			key = "if_branches"
		}
		if raw, e := json.Marshal(reply); e != nil || len(raw) > maxResponse {
			// Preserve the ordinary terminal output whenever it still fits.
			delete(reply, key)
			reply[key+"_status"] = "response_limit"
			if base, e := json.Marshal(reply); e == nil && len(base) > maxResponse {
				delete(reply, key+"_status")
			}
		}
	}
	attachKirovLocalSummary(reply, kirovSummary)
	// Optional artifact metadata never makes a usable ordinary result fail.
	if _, ok := reply[kirovSnapshotSpanKey]; ok {
		if raw, e := json.Marshal(reply); e != nil || len(raw) > maxResponse {
			delete(reply, kirovSnapshotSpanKey)
		}
	}
	if stream != nil {
		stream.finish(reply)
		return
	}
	if textOutput != "" {
		reply[plainTextOutputKey] = textOutput
		if raw, e := json.Marshal(reply); e != nil || len(raw) > maxResponse {
			delete(reply, plainTextOutputKey)
		}
	}
	respondJSON(w, reply)
}

// Extract only reference names from the already validated canonical program.
// Literal values stay out of the graph metadata, including nested objects.
func compiledGraph(p *al.Plan, canonical []byte) (graphView, error) {
	type ref struct {
		Path string `json:"ref"`
	}
	var structure struct {
		Steps []struct {
			ID   string         `json:"id"`
			With map[string]ref `json:"with"`
		} `json:"steps"`
		Outputs map[string]ref `json:"outputs"`
	}
	if err := json.Unmarshal(canonical, &structure); err != nil {
		return graphView{}, err
	}
	view := p.Explain()
	direct := make(map[string][]string, len(structure.Steps))
	stepArgs := make(map[string]map[string]ref, len(structure.Steps))
	for _, s := range structure.Steps {
		stepArgs[s.ID] = s.With
		names := []string{}
		for _, expr := range s.With {
			if name, ok := strings.CutPrefix(expr.Path, "inputs."); ok {
				names = append(names, name)
			}
		}
		slices.Sort(names)
		direct[s.ID] = slices.Compact(names)
	}
	steps := make([]stepView, 0, len(view.Nodes))
	bindings := make(map[string][]compiledPortBinding)
	for _, n := range view.Nodes {
		args := stepArgs[n.ID]
		for _, port := range slices.Sorted(maps.Keys(args)) {
			kind, ok := n.Atom.Inputs[port]
			if !ok {
				continue
			}
			bindings[n.ID] = append(bindings[n.ID], compiledPortBinding{Port: port, Kind: kind, Ref: args[port].Path})
		}
		control := ""
		if n.Control != nil {
			control = n.Control.Op
		}
		implementation := "native"
		if len(n.Plans) > 0 {
			implementation = "formula"
		}
		if control != "" {
			implementation = "control"
		}
		info := studioOperationInfo[n.Atom.Key()]
		if implementation == "native" && info.domain {
			implementation = "domain"
		}
		steps = append(steps, stepView{
			Implementation: implementation, Effect: n.Atom.Effect, Summary: info.summary, Source: info.file,
			ID: n.ID, Operation: n.Atom.Key(), Output: n.Atom.Output,
			Dependencies: append([]string{}, n.Dependencies...), DirectInputs: direct[n.ID], Control: control,
		})
	}
	refs := make(map[string]string, len(structure.Outputs))
	for name, expr := range structure.Outputs {
		refs[name] = expr.Path
	}
	return graphView{Inputs: p.Inputs(), Steps: steps, Outputs: view.Outputs, OutputRefs: refs, ControlTargets: graphControlTargets(view.Nodes), PortBindings: bindings}, nil
}

func respondJSON(w http.ResponseWriter, reply al.Inputs) {
	rawReply, err := json.Marshal(reply)
	if err != nil {
		respondError(w, 500, al.Reject(al.Failed))
		return
	}
	if len(rawReply) > maxResponse {
		respondError(w, 422, al.Reject(al.Limit))
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(rawReply)
}

func respondError(w http.ResponseWriter, status int, err error) {
	respondSourceError(w, status, err, "", "", "")
}

func respondSourceError(w http.ResponseWriter, status int, err error, formula, inputs, editor string) {
	respondSourceErrorWithInputIssue(w, status, err, formula, inputs, editor, nil)
}

func respondSourceErrorWithInputIssue(w http.ResponseWriter, status int, err error, formula, inputs, editor string, issue al.Inputs) {
	detail := al.Inputs{"code": al.CodeOf(err)}
	var e *al.Error
	if errors.As(err, &e) && safeErrorField(e.Stage, 64) {
		detail["stage"] = e.Stage
		if safeErrorField(e.Node, 128) {
			detail["node"] = e.Node
		}
	}
	if issue != nil {
		detail["input_issue"] = issue
	}
	reply := al.Inputs{"error": detail}
	if editor != "" || formula != "" {
		if location := sourceLocation(formula, inputs, err, editor); location != nil {
			reply["location"] = location
		}
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(reply)
}

func safeErrorField(text string, limit int) bool {
	if len(text) > limit {
		return false
	}
	for _, c := range text {
		if (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') && (c < '0' || c > '9') &&
			!strings.ContainsRune("._-$[]", c) {
			return false
		}
	}
	return true
}
