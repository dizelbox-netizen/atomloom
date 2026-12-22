//go:build !atomloom_experimental_no_preview_samples

package studio

import (
	"bytes"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	caption "github.com/dizelbox-netizen/atomloom/examples/caption-timing-summary"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestStudioSRTTimingSampleClosedRedactedAndExact(t *testing.T) {
	wb := local{snapshot: std.Registry().Snapshot(), slots: make(chan struct{}, 1)}
	source, stock := caption.Fixture()
	const origin = "http://127.0.0.1:7071"
	const raw = "\ufeff1\r\n00:00:00,100 --> 00:00:00,300\r\nНе показывать\r\n\r\n2\r\n00:00:00,200 --> 00:00:00,450\r\ncaption private\r\n\r\n3\r\n00:00:00,800 --> 00:00:01,000\r\nз\r\n"
	sample := func(text string, gap, limit any) string {
		b, _ := json.Marshal(al.Inputs{"srt": text, "short_gap_ms": gap, "witness_limit": limit})
		return string(b)
	}
	post := func(dst, orig, src, inputs, pin string, extra al.Inputs, expect int) al.Inputs {
		t.Helper()
		fields := al.Inputs{"formula": src, "inputs": inputs, "execute": true}
		if pin != "" {
			fields[srtTimingSamplePin] = pin
		}
		for k, v := range extra {
			fields[k] = v
		}
		b, _ := json.Marshal(fields)
		req := httptest.NewRequest(http.MethodPost, origin+dst, bytes.NewReader(b))
		req.Header.Set("Content-Type", "application/json")
		if orig != "" {
			req.Header.Set("Origin", orig)
		}
		w := httptest.NewRecorder()
		wb.ServeHTTP(w, req)
		if w.Code != expect {
			t.Fatalf("want %d got %d: %s", expect, w.Code, w.Body.String())
		}
		v, e := al.Decode(w.Body.Bytes())
		if e != nil {
			t.Fatal(e)
		}
		d := v.(al.Inputs)
		if expect != 200 && (len(d) != 1 || d["error"] == nil) {
			t.Fatal("unexpected denial metadata")
		}
		if strings.Contains(w.Body.String(), "caption private") || strings.Contains(w.Body.String(), "Не показывать") {
			t.Fatal("caption echoed")
		}
		return d
	}
	expected := func(withWitness bool) al.Inputs {
		witnesses := []any{}
		if withWitness {
			witnesses = append(witnesses, al.Inputs{"left_id": "1", "right_id": "2", "start": int64(200), "end": int64(300)})
		}
		return al.Inputs{"cue_count": int64(3), "overlap_count": int64(1), "truncated": !withWitness, "overlap_witnesses_ms": witnesses,
			"short_gap_count": int64(1), "short_gaps_ms": []any{al.Inputs{"start": int64(450), "end": int64(800), "duration": int64(350)}}}
	}
	for _, limit := range []int{0, 1} {
		d := post("/api/preview", origin, source, sample(raw, int64(math.MaxInt64), limit), srtTimingStockPlan, nil, 200)
		outer, err := al.Decode([]byte(d["outputs"].(string)))
		if err != nil || len(d) != 2 || d["hash"] != srtTimingStockPlan || !reflect.DeepEqual(outer, expected(limit > 0)) {
			t.Fatal(outer, err)
		}
	}
	good := sample(raw, 351, 1)
	for _, bad := range []string{
		sample(raw, 0, 1), sample(raw, 1, 65), sample(raw, "351", 1), strings.Replace(good, "351", "9223372036854775808", 1),
		strings.Replace(good, `"witness_limit":1`, `"witness_limit":1,"witness_limit":1`, 1),
		sample(strings.Replace(raw, " --> ", " x ", 1), 1, 1),
	} {
		post("/api/preview", origin, source, bad, srtTimingStockPlan, nil, 422)
	}
	post("/api/preview", origin, source, sample(strings.Repeat("x", srtTimingSampleMax+1), 1, 1), srtTimingStockPlan, nil, 413)
	post("/api/preview", origin, source, sample(strings.Repeat("x", srtTimingSampleMax), 1, 1), srtTimingStockPlan, nil, 422) // reaches native malformed SRT, not local byte cap
	post("/api/preview", origin, source+"\n", good, srtTimingStockPlan, nil, 422)
	post("/api/preview", origin, source, good, strings.Repeat("0", 64), nil, 422)
	post("/api/preview", origin, source, good, srtTimingStockPlan, al.Inputs{"trace": "top_level"}, 400)
	post("/api/preview", origin, source, good, srtTimingStockPlan, al.Inputs{"execute": false}, 400)
	post("/api/preview", "", source, good, srtTimingStockPlan, nil, 403)
	post("/api/preview-stream", origin, source, good, srtTimingStockPlan, nil, 400)
	if d := post("/api/preview", "", source, stock, "", nil, 200); d["graph"] == nil {
		t.Fatal("ordinary preview changed")
	}
}
