package studio

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	batch "github.com/dizelbox-netizen/atomloom/examples/kirov-saved-card-batch"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/webdata"
)

func TestPreviewKirovBatchSample(t *testing.T) {
	const origin = "http://127.0.0.1:7071"
	const marker = "synthetic-private-body-no-echo"
	encode := func(v any) string {
		t.Helper()
		raw, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	stock, sample, e := batch.Fixture()
	if e != nil {
		t.Fatal(e)
	}
	read := func(s string) al.Inputs {
		t.Helper()
		v, e := al.Decode([]byte(s))
		if e != nil {
			t.Fatal(e)
		}
		return v.(al.Inputs)
	}
	in := read(sample)
	bareCards := in["cards"].([]any)
	m2 := maps.Clone(bareCards[0].(al.Inputs))
	m2["html"] = m2["html"].(string) + "<!-- " + marker + " -->"
	mir := maps.Clone(bareCards[3].(al.Inputs))
	in["cards"] = []any{m2, mir}

	reg := std.Registry()
	if e := webdata.Register(reg); e != nil {
		t.Fatal(e)
	}
	wb := &local{snapshot: reg.Snapshot(), slots: make(chan struct{}, 1)}
	callRaw := func(ctx context.Context, path, raw string, status int, origins ...string) al.Inputs {
		t.Helper()
		r := httptest.NewRequest("POST", origin+path, strings.NewReader(raw)).WithContext(ctx)
		r.Header.Set("Content-Type", "application/json")
		for _, o := range origins {
			r.Header.Add("Origin", o)
		}
		w := httptest.NewRecorder()
		wb.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("status %d vs %d, got %s", w.Code, status, w.Body.String())
		}
		body := w.Body.String()
		if strings.Contains(body, marker) {
			t.Fatal("raw HTML echoed")
		}
		return read(body)
	}
	request := func(inputs al.Inputs) al.Inputs {
		return al.Inputs{"formula": stock, "inputs": encode(inputs), "execute": true, kirovBatchSamplePin: kirovBatchSampleStockPlan}
	}
	call := func(m al.Inputs, status int) al.Inputs {
		t.Helper()
		return callRaw(t.Context(), "/api/preview", encode(m), status, origin)
	}
	bad := func(m al.Inputs, status int, code al.Code) {
		t.Helper()
		out := call(m, status)
		if !reflect.DeepEqual(out, al.Inputs{"error": al.Inputs{"code": string(code)}}) {
			t.Fatal(out)
		}
	}
	result := call(request(in), 200)
	if len(result) != 4 || result["hash"] != kirovBatchSampleStockPlan || result["outputs"] != nil || result["graph"] != nil || result["trace"] != nil {
		t.Fatal("unexpected closed reply fields")
	}
	plan, bundled, e := wb.compilePreviewDocument(stock)
	if e != nil || !bundled || plan.Hash() != kirovBatchSampleStockPlan {
		t.Fatal(e)
	}
	plain, e := plan.Execute(t.Context(), in, al.Limits{})
	if e != nil {
		t.Fatal(e)
	}
	if result["next_snapshot"] != encode(plain["next_snapshot"]) || !reflect.DeepEqual(result["card_outcomes"], plain["card_outcomes"]) {
		t.Fatal("opaque snapshot or outcomes drifted")
	}
	encodedSnapshot := result["next_snapshot"].(string)
	v, e := al.Decode([]byte(encodedSnapshot))
	if e != nil {
		t.Fatal(e)
	}
	next := v.([]any)
	var retained, untouched int
	for _, r := range next {
		row := r.(al.Inputs)
		switch row["id"] {
		case "mirkvartir:00000000000000000102":
			retained++
			if _, ok := row["status"]; ok {
				t.Fatal("inferred status for untouched prior")
			}
		case "m2bomber:00000000000000000105":
			untouched++
			if row["price_rub"] != int64(9223372036854775807) {
				t.Fatal("lost exact price")
			}
		}
	}
	if retained != 1 || untouched != 1 || !strings.Contains(encodedSnapshot, "9223372036854775807") {
		t.Fatal("prior carry-forward lost")
	}
	summary := result[kirovLocalSummaryKey].(al.Inputs)
	if summary["coverage"] != kirovLocalCoverage || summary["new"].(al.Inputs)["total"] != int64(1) ||
		summary["price_changes"].(al.Inputs)["total"] != int64(1) || summary["unobserved"].(al.Inputs)["total"] != int64(1) {
		t.Fatal("partial detached summary")
	}
	repeat := maps.Clone(in)
	repeat["previous"] = next
	again := call(request(repeat), 200)
	if encodedSnapshot != again["next_snapshot"] || again[kirovLocalSummaryKey].(al.Inputs)["new"].(al.Inputs)["total"] != int64(0) {
		t.Fatal("repeat exact snapshot drift")
	}
	missing := maps.Clone(in)
	missing["cards"] = []any{m2, bareCards[1]}
	miss := call(request(missing), 200)
	if miss["card_outcomes"].([]any)[1].(al.Inputs)["state"] != "no_positive_observation" || strings.Contains(miss["next_snapshot"].(string), `"sold"`) {
		t.Fatal("inferred sale on nonpositive")
	}

	photoCall := func(inputs al.Inputs, ids ...string) {
		t.Helper()
		q := request(inputs)
		q[kirovBatchPhotoScopeKey] = true
		report := call(q, 200)
		projected, ok := report["photo_scope_ids"].([]any)
		if !ok || len(report) != 5 || report["hash"] != kirovBatchSampleStockPlan || len(projected) != len(ids) {
			t.Fatalf("unexpected photo scope shape: %v", projected)
		}
		for i, id := range ids {
			if projected[i] != id {
				t.Fatalf("unexpected photo scope order/change: %v", projected)
			}
		}
		delete(report, "photo_scope_ids")
		if !reflect.DeepEqual(report, call(request(inputs), 200)) {
			t.Fatal("scope projection changed existing response")
		}
	}
	const photoA = "m2bomber:00000000000000000101"
	const b = "mirkvartir:00000000000000000104"
	m2Latitude := func(newLat string) string {
		t.Helper()
		const priorLat = `property="place:location:latitude" content="0.2"`
		html := m2["html"].(string)
		if strings.Count(html, priorLat) != 1 {
			t.Fatal("expected one synthetic latitude control")
		}
		return strings.Replace(html, priorLat, fmt.Sprintf(`property="place:location:latitude" content="%s"`, newLat), 1)
	}
	photoCall(in, photoA, b)
	photoCall(repeat, photoA, b) // unchanged current rows still inside
	for _, oldLat := range []int64{200000, 500000} {
		moved := maps.Clone(in)
		outside := maps.Clone(m2)
		outside["html"] = m2Latitude("0.5")
		moved["cards"] = []any{outside, mir}
		untouched := al.Inputs{"id": photoA, "source": "m2bomber", "price_rub": int64(7654300), "lat_e6": oldLat, "lon_e6": int64(200000)}
		moved["previous"] = append([]any{untouched}, in["previous"].([]any)...)
		q := request(moved)
		report := call(q, 200)
		if report["card_outcomes"].([]any)[0].(al.Inputs)["state"] != "observed" ||
			!strings.Contains(report["next_snapshot"].(string), "7654300") {
			t.Fatal("outside sample was not a parsed positive with retained old row")
		}
		photoCall(moved, b) // old inside excluded via unobserved; old outside excluded via geo
	}
	inside := maps.Clone(in)
	onBoundary := maps.Clone(m2)
	onBoundary["html"] = m2Latitude("0.1")
	inside["cards"] = []any{onBoundary, mir}
	photoCall(inside, photoA, b)
	photoCall(missing, photoA)
	for _, invalid := range []any{false, "true", []any{}, nil} {
		q := request(in)
		q[kirovBatchPhotoScopeKey] = invalid
		bad(q, 400, al.Invalid)
	}

	ordinary := call(al.Inputs{"formula": stock, "inputs": sample, "execute": true}, 200)
	if ordinary["outputs"] == nil || ordinary[kirovSnapshotSpanKey] == nil || ordinary["next_snapshot"] != nil {
		t.Fatal("ordinary Preview changed")
	}
	q := request(in)
	q["execute"] = false
	bad(q, 400, al.Invalid)
	q = request(in)
	q["trace"] = true
	bad(q, 400, al.Invalid)
	q = request(in)
	q[kirovBatchSamplePin] = strings.Repeat("0", 64)
	bad(q, 422, al.Conflict)
	q = request(in)
	q["formula"] = stock + "\n"
	bad(q, 422, al.Conflict)
	q = request(in)
	q["inputs"] = strings.TrimSuffix(q["inputs"].(string), "}") + `,"cards":[]}`
	bad(q, 422, al.Invalid)
	for _, badCards := range [][]any{{m2}, {mir, m2}, {m2, mir, mir}, {m2, m2}} {
		qin := maps.Clone(in)
		qin["cards"] = badCards
		bad(request(qin), 422, al.Invalid)
	}
	for key, value := range map[string]any{"id": "m2bomber:00000000000000000100", "other": marker, "html": "\ufeff" + marker, "url": "https://example.invalid/"} {
		a := maps.Clone(m2)
		a[key] = value
		qin := maps.Clone(in)
		qin["cards"] = []any{a, mir}
		bad(request(qin), 422, al.Invalid)
	}
	a := maps.Clone(m2)
	a["html"] = strings.Repeat(" ", kirovBatchSampleHTMLBytes+1)
	qin := maps.Clone(in)
	qin["cards"] = []any{a, mir}
	bad(request(qin), 413, al.Limit)
	a["html"] = m2["html"].(string) + strings.Repeat(" ", kirovBatchSampleHTMLBytes-len(m2["html"].(string)))
	call(request(qin), 200)
	const oldCanonicalID = "/obj/00000000000000000101/"
	if strings.Count(m2["html"].(string), oldCanonicalID) != 1 {
		t.Fatal("expected exactly one canonical HTML identity to mutate")
	}
	a["html"] = strings.Replace(m2["html"].(string), oldCanonicalID, "/obj/00000000000000000999/", 1)
	bad(request(qin), 422, al.Invalid)
	prior := maps.Clone(in["previous"].([]any)[0].(al.Inputs))
	prior["html"] = marker
	qin = maps.Clone(in)
	qin["previous"] = []any{prior}
	bad(request(qin), 422, al.Invalid)
	delete(prior, "html")
	prior["status"] = "sold"
	bad(request(qin), 422, al.Invalid)
	delete(prior, "status")
	prior["price_rub"] = "9223372036854775807"
	bad(request(qin), 422, al.Invalid)
	qin = maps.Clone(in)
	qin["polygon"] = []any{al.Inputs{"lat_e6": 0, "lon_e6": 0, "note": marker}}
	bad(request(qin), 422, al.Invalid)
	qraw := encode(request(in))
	callRaw(t.Context(), "/api/preview?", qraw, 400, origin)
	callRaw(t.Context(), "/api/preview-stream", qraw, 400, origin)
	callRaw(t.Context(), "/api/preview", qraw, 403)
	callRaw(t.Context(), "/api/preview", qraw, 403, origin, origin)
	callRaw(t.Context(), "/api/preview", qraw, 403, "http://127.0.0.1:8")
	ctx, stop := context.WithCancel(t.Context())
	stop()
	closed := callRaw(ctx, "/api/preview", qraw, 422, origin)
	if closed["error"].(al.Inputs)["code"] != string(al.Canceled) {
		t.Fatal(closed)
	}
}

func TestKirovBatchSampleReceiptCap(t *testing.T) {
	a := al.Inputs{"source": "m2bomber", "id": "m2bomber:123", "state": "no_positive_observation"}
	b := al.Inputs{"source": "mirkvartir", "id": "mirkvartir:1234567", "state": "no_positive_observation"}
	cards := []any{a, b}
	out := al.Inputs{"coverage": kirovLocalCoverage, "card_outcomes": cards,
		"new": []any{}, "price_changes": []any{}, "unobserved": []any{}, "next_snapshot": []any{}}
	if got, e := kirovBatchSampleReceipt(out, cards); e != "" || got["next_snapshot"] != "[]" {
		t.Fatal(got, e)
	}
	rows := make([]any, 64)
	for i := range rows {
		rows[i] = al.Inputs{"source": "m2bomber", "id": fmt.Sprintf("m2bomber:%03d", i),
			"price_rub": int64(1), "lat_e6": int64(-2), "lon_e6": int64(-3), "description": strings.Repeat("x", 4096)}
	}
	out["next_snapshot"] = rows
	if got, e := kirovBatchSampleReceipt(out, cards); e != al.Limit || got != nil {
		t.Fatal(e)
	}
}
