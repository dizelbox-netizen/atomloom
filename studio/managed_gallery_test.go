//go:build !atomloom_experimental_minimal_managed_gallery

package studio

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	fixture "github.com/dizelbox-netizen/atomloom/examples/point-in-time-lab"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestStudioManagedGalleryBoundedMetadataAndClosedLoader(t *testing.T) {
	wantIDs := []string{"market-history-body-trend", "market-history-body-reversion", "market-history-close-momentum-5", "market-history-close-reversion-5", "market-history-higher-high-low", "market-history-downtrend-rebound", "market-history-above-close-mean", "market-history-below-mean-rebound", "market-history-channel-breakout", "market-history-channel-false-breakdown", "market-history-upper-quartile-close", "market-history-lower-wick-rejection", "market-history-range-expansion", "market-history-range-compression", "market-history-volume-confirmation", "market-history-volume-capitulation", "market-history-bullish-engulfing", "market-history-inside-bar-breakout", "market-history-three-closes-rising", "market-history-price-volume-divergence", "multi-source-market-registry-research", "incident-handoff-lab", "saved-source-selection-lab", "api-contract-replay-lab", "flow-calibration-grid", "flow-calibration-shift", "flow-calibration-tradeoff", "saved-paper-bar-ledger", "resource-priority-lab", "embargoed-variant-evidence", "aligned-lag-comparison", "batch-label-review", "bea-release-vintages", "bipartite-candidate-audit", "binary-cpio-newc", "binary-score-diagnostics", "binary-tar-gzip", "binary-ustar", "calendar-snapshot-compare", "capacity-policy-versions", "caption-timing-audit", "caption-timing-summary", "catalog-tag-overlap", "cpio-newc-roundtrip", "cutoff-source-agreement", "dag-path-summary", "decimal-capacity-wire", "direct-docx-paragraphs", "direct-odt-paragraphs", "docx-odt-text-parity", "docx-paragraph-revisions", "docx-table-reconciliation", "dual-saved-pagination", "epub-local-spine", "equipment-drift-signal", "equipment-hysteresis", "event-tick-reconciliation", "fresh-value-band-runs", "full-inventory-reconcile", "git-status-review", "gpx-transform-summary", "graph-schedule-audit", "graph-slot-planning", "historical-archive-impact", "identifier-alias-chains", "jpeg-orientation-report", "json-leaf-inventory", "json-path-profile", "kirov-card-replay", "kirov-same-listing-photo-review", "kirov-saved-jpeg-binding", "keyed-interval-audit", "labeled-interval-coalescing", "linear-rational-series", "local-chart-layout", "local-csv-reconciliation", "local-eml-report", "local-search-areas", "local-syslog-summary", "local-wav-clip", "mail-multipart-inventory", "maintenance-calendar-export", "maintenance-cost-assignment", "maintenance-slot-assignment", "merged-html-table", "mono-pcm16-summary", "normalized-source-reconcile", "observation-history", "observation-revision-history", "paired-classification-transitions", "paired-order-agreement", "paired-sign-test", "parcel-invoice-audit", "partition-isolation", "pcm16-level-clip", "plain-docx-report", "png-pixel-regression", "point-in-time-lab", "point-provenance-audit", "portable-path-audit", "probability-calibration-review", "prometheus-snapshot-diff", "pure-transform", "record-contract-audit", "recurring-maintenance-assignment", "recurring-wall-minute-review", "review-label-distance", "robust-calibration-slope", "rolling-station-totals", "saved-binary-response-check", "saved-content-disposition", "saved-content-type-json", "saved-gpx-segment-summary", "saved-html-attributes", "saved-http-validators", "saved-jpeg-oriented-png", "saved-release-deadlines", "saved-rss-capture-compare", "saved-sequence-reconciliation", "saved-span-review", "session-bucket-audit", "snapshot-field-audit", "snapshot-field-summary", "source-agreement-audit", "sqlite-foreign-key-audit", "sqlite-query-plan-review", "sqlite-schema-audit", "state-timeline-compare", "static-stock-change-chart", "stereo-pcm16-balance", "stock-rollforward-audit", "temporal-split-audit", "text-xlsx-report", "three-csv-merge", "time-weighted-quantiles", "typed-dsv-cell-audit", "typed-table-header-alignment", "typed-xml-import", "wall-minute-preview", "warehouse-csv-xlsx", "weighted-telemetry-thresholds", "xml-attribute-alignment", "xml-path-profile", "zip-content-reconciliation", "raster-mask-wave54", "web-contract-wave55", "stream-observability-wave56", "planning-wave57", "relational-schema-wave58", "transfer-wave59", "measurement-wave60", "systems-wave61", "causal-wave62", "finite-game-wave63", "spatial-wave64", "finite-model-wave65", "reliability-wave66", "constraint-wave67", "timeseries-wave68", "geometry-wave69", "ml-wave70", "text-wave71", "finance-wave72", "consistency-wave73", "decision-wave74", "raster-science-wave75", "science-wave76", "worksheet-wave77", "mining-wave78", "logistics-wave79", "robust-wave80", "synthetic-evidence-audit-lab", "package-wave81", "sampling-wave82", "test-engineering-wave83", "spectral-wave84", "tensor-wave85", "factor-wave86", "queueing-wave87", "dsp-wave88", "layout-wave89", "network-wave90", "energy-wave91", "topology-wave92", "inspection-wave93", "codec-wave94", "quantum-wave95", "combinatorial-wave96", "collective-wave97", "hierarchy-wave98", "storage-wave99", "spatial-cad-wave100", "privacy-wave101", "formal-wave102", "experiment-wave103", "ingestion-wave104", "planning-wave105", "dom-wave106", "synthesis-wave107", "observability-wave108", "corpus-wave109", "knowledge-wave110", "policy-wave117", "workflow-wave118", "ledger-wave119", "astronomy-wave120", "identity-wave125", "apiwire-wave126", "observational-wave127", "measurement-wave128"}
	if len(managedGallery) != len(wantIDs) {
		t.Fatal("unexpected scope change")
	}
	wb := local{slots: make(chan struct{}, 1)} // No registry or evaluator is needed to open a fixture.
	page := httptest.NewRecorder()
	wb.ServeHTTP(page, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:7071/", nil))
	body := page.Body.String()
	_, raw, found := strings.Cut(body, `<script id="embedded-example-data" type="application/json">`)
	raw, _, closed := strings.Cut(raw, "</script>")
	if page.Code != 200 || !found || !closed || len(raw) > maxGalleryBytes ||
		!strings.Contains(body, "data-managed-gallery-v1") {
		t.Fatal("invalid bounded gallery bootstrap")
	}
	var payload map[string]json.RawMessage
	if json.Unmarshal([]byte(raw), &payload) != nil || len(payload) != len(galleryExamples()) {
		t.Fatal("unexpected gallery roster")
	}
	call := func(id, origin, site string, code int, extra bool) *httptest.ResponseRecorder {
		t.Helper()
		args := al.Inputs{"action": "builtin_example", "id": id}
		if extra {
			args["path"] = "unknown-fixture"
		}
		raw, err := json.Marshal(args)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:7071/api/authoring", bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", origin)
		req.Header.Set("Sec-Fetch-Site", site)
		w := httptest.NewRecorder()
		wb.ServeHTTP(w, req)
		if w.Code != code || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal(w.Code, code)
		}
		return w
	}
	for _, id := range wantIDs {
		item, exists := managedGallery[id]
		if !exists || !validManagedGalleryItem(id, item) {
			t.Fatal("managed metadata invalid")
		}
		if _, inBoot := payload[id]; inBoot || strings.Contains(body, `<option value="`+id+`"`) {
			t.Fatal("managed example leaked into bootstrap or static picker", id)
		}
		response := call(id, "http://127.0.0.1:7071", "same-origin", 200, false)
		data, e := al.Decode(response.Body.Bytes())
		source, sample := item.fixture()
		prefix := managedGallerySourcePrefix(item.meta.Format)
		if prefix == "" || !strings.HasPrefix(source, prefix) ||
			(strings.HasPrefix(id, "market-history-") || id == "multi-source-market-registry-research" || id == "incident-handoff-lab" || id == "saved-source-selection-lab" || id == "api-contract-replay-lab" || id == "flow-calibration-grid" || id == "flow-calibration-shift" || id == "flow-calibration-tradeoff" || id == "saved-paper-bar-ledger" || id == "resource-priority-lab" || id == "capacity-policy-versions" || id == "caption-timing-audit" || id == "batch-label-review" || id == "prometheus-snapshot-diff" || id == "maintenance-calendar-export" || id == "docx-paragraph-revisions" || id == "decimal-capacity-wire" || id == "pcm16-level-clip" || id == "warehouse-csv-xlsx" || id == "point-in-time-lab" || id == "recurring-wall-minute-review" || id == "pure-transform" || id == "gpx-transform-summary" || id == "saved-gpx-segment-summary" || id == "dual-saved-pagination" || id == "kirov-saved-jpeg-binding" || id == "kirov-same-listing-photo-review" || id == "cutoff-source-agreement") != (item.meta.Format == "loom_bundle") {
			t.Fatal("not an exact source format", id)
		}
		if e != nil || !reflect.DeepEqual(data, al.Inputs{"id": id, "formula": source, "inputs": sample}) ||
			len(source) > maxLazyGalleryFormula || len(sample) > maxLazyGalleryInputs {
			t.Fatal("not exact closed fixtures", id, e)
		}
	}
	// Unmigrated examples, special live and path-shaped IDs gain no loader.
	for _, id := range []string{"zip-text-bundle", "kirov-live", "../snapshot-field-summary", "unknown"} {
		call(id, "", "", 404, false)
	}
	call(wantIDs[0], "http://127.0.0.1:7072", "same-origin", 403, false)
	call(wantIDs[0], "", "cross-site", 403, false)
	call(wantIDs[0], "", "same-origin", 400, true)
	if !strings.Contains(body, `<option value="kirov-live">`) || !strings.Contains(body, `<option value="kirov-saved-card-batch">`) {
		t.Fatal("legacy/special picker changed")
	}
	t.Logf("actual initial gallery payload: %d/%d bytes; %d fixtures", len(raw), maxGalleryBytes, len(payload))
}

func TestStudioPointInTimeLabManagedFixture(t *testing.T) {
	const id = "point-in-time-lab"
	source, inputs := fixture.Fixture()
	if len(source) > maxLazyGalleryFormula || len(inputs) > maxLazyGalleryInputs {
		t.Fatal("fixture exceeds managed cap")
	}
	post := func(wb local, path string, body al.Inputs) al.Inputs {
		t.Helper()
		raw, e := json.Marshal(body)
		if e != nil {
			t.Fatal(e)
		}
		req := httptest.NewRequest("POST", "http://127.0.0.1:7071"+path, bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", "http://127.0.0.1:7071")
		req.Header.Set("Sec-Fetch-Site", "same-origin")
		w := httptest.NewRecorder()
		wb.ServeHTTP(w, req)
		if w.Code != 200 {
			t.Fatalf("HTTP %d: %s", w.Code, w.Body.String())
		}
		value, e := al.Decode(w.Body.Bytes())
		if e != nil {
			t.Fatal(e)
		}
		return value.(al.Inputs)
	}
	// Empty registry proves gallery selection/hydration cannot compile or run.
	inert := local{slots: make(chan struct{}, 1)}
	listing := post(inert, "/api/authoring", al.Inputs{"action": "gallery_list_v1", "q": id})
	cards := listing["items"].([]any)
	if len(cards) != 1 || cards[0].(al.Inputs)["id"] != id || listing["next_cursor"] != nil {
		t.Fatal("not a discoverable exact card")
	}
	loaded := post(inert, "/api/authoring", al.Inputs{"action": "gallery_item_v1", "id": id})
	if len(loaded) != 4 || loaded["formula"] != source || loaded["inputs"] != inputs ||
		loaded["meta"].(al.Inputs)["format"] != "loom_bundle" || !strings.Contains(loaded["meta"].(al.Inputs)["help"].(string), "не запускает Lab") {
		t.Fatal("not exact managed materializer fixture")
	}
	running := local{snapshot: std.Registry().Snapshot(), slots: make(chan struct{}, 1)}
	request := al.Inputs{"formula": source, "inputs": inputs, "execute": false}
	check := post(running, "/api/preview", request)
	if check["outputs"] != nil || check["bundle"] != true {
		t.Fatal("inspection executed or lost portable scope")
	}
	request["execute"] = true
	preview := post(running, "/api/preview", request)
	result, e := al.Decode([]byte(preview["outputs"].(string)))
	if e != nil {
		t.Fatal(e)
	}
	want, e := al.Decode([]byte(`{
 "feature_audit":[
 {"available":9,"decision":12,"group":"pump-a","id":"a-early","observed":8,"value":8},
 {"available":13,"decision":14,"group":"pump-b","id":"b-baseline","observed":13,"value":20},
 {"available":15,"decision":16,"group":"pump-a","id":"a-later","observed":8,"value":80}],
 "split_document":{"schema":1,"dataset":"synthetic-pumps","revision":"v1","split":"validation","cases":[
 {"as_of_unix":12,"input":{"reading":8},"expected":{"needs_service":false},"id":"a-early","group":"pump-a"},
 {"as_of_unix":14,"input":{"reading":20},"expected":{"needs_service":true},"id":"b-baseline","group":"pump-b"},
 {"as_of_unix":16,"input":{"reading":80},"expected":{"needs_service":true},"id":"a-later","group":"pump-a"}]}
 }`))
	if e != nil || !reflect.DeepEqual(result, want) {
		t.Fatalf("user preview oracle: %v", e)
	}
}
