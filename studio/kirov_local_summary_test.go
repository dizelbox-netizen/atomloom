package studio

import (
	"bytes"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	replay "github.com/dizelbox-netizen/atomloom/examples/kirov-local-replay"
	batch "github.com/dizelbox-netizen/atomloom/examples/kirov-saved-card-batch"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/webdata"
)

func TestKirovLocalSummaryProjection(t *testing.T) {
	priced := func(n int64) al.Inputs {
		return al.Inputs{"source": "m2bomber", "price_rub": n, "title": "not-for-summary",
			"photo_ref": "not-for-summary", "lat_e6": int64(57000000), "id": "not-for-summary"}
	}
	rows := make([]any, kirovLocalSummaryMax)
	for i := range rows {
		rows[i] = priced(math.MaxInt64 - int64(i))
	}
	changes := []any{al.Inputs{"source": "mirkvartir", "before_price_rub": int64(1),
		"after_price_rub": int64(math.MaxInt64), "url": "not-for-summary"}}
	output := al.Inputs{"new": rows, "unobserved": []any{}, "price_changes": changes, "coverage": kirovLocalCoverage}
	summary := describeKirovLocalResult("saved_card_batch", output)
	if summary == nil || summary.Schema != 1 || summary.Profile != "saved_card_batch" ||
		summary.New.Total != kirovLocalSummaryMax || len(summary.New.Rows) != 10 ||
		summary.Unobserved.Total != 0 || summary.Unobserved.Rows == nil ||
		summary.Changes.Total != 1 ||
		summary.Changes.Rows[0] != (kirovSummaryChange{"mirkvartir", "1", "9223372036854775807"}) {
		t.Fatal("unexpected typed projection")
	}
	for i, row := range summary.New.Rows {
		if row != (kirovSummaryPrice{"m2bomber", strconv.FormatInt(math.MaxInt64-int64(i), 10)}) {
			t.Fatal("native order or exact decimal changed")
		}
	}
	raw, err := json.Marshal(summary)
	if err != nil || !bytes.Contains(raw, []byte(`"unobserved":{"total":0,"rows":[]}`)) ||
		bytes.Contains(raw, []byte("not-for-summary")) || bytes.Contains(raw, []byte("lat_e6")) {
		t.Fatal("malformed or overbroad projection")
	}
	rawOutput := strings.Repeat("x", maxResponse-len(`{"outputs":""}`))
	reply := al.Inputs{"outputs": rawOutput}
	if base, err := json.Marshal(reply); err != nil || len(base) != maxResponse {
		t.Fatal("bad response-limit fixture")
	}
	attachKirovLocalSummary(reply, summary)
	if len(reply) != 1 || reply["outputs"] != rawOutput {
		t.Fatal("optional projection changed the successful limit-bound response")
	}
	badSource := priced(1)
	badSource["source"] = "unsupported"
	for _, invalid := range []any{append(slices.Clone(rows), priced(1)),
		[]any{priced(0)}, []any{priced(math.MinInt64)}, []any{badSource},
		[]any{al.Inputs{"source": "m2bomber", "price_rub": "123"}}, nil} {
		output["new"] = invalid
		if describeKirovLocalResult("saved_card_batch", output) != nil {
			t.Fatal("projection accepted inadmissible row")
		}
	}
	badTail := slices.Clone(rows)
	badTail[len(badTail)-1] = badSource
	output["new"] = badTail
	if describeKirovLocalResult("saved_card_batch", output) != nil {
		t.Fatal("undisplayed row was not validated")
	}
	output["new"] = rows
	output["coverage"] = "complete"
	if describeKirovLocalResult("saved_card_batch", output) != nil ||
		describeKirovLocalResult("unrelated", output) != nil {
		t.Fatal("unsupported profile or completeness claim admitted")
	}
}

func TestKirovLocalSummaryPreviewProfilesOnly(t *testing.T) {
	reg := std.Registry()
	if err := webdata.Register(reg); err != nil {
		t.Fatal(err)
	}
	wb := local{snapshot: reg.Snapshot(), slots: make(chan struct{}, 1)}
	pair, samples, err := replay.Fixture()
	if err != nil {
		t.Fatal(err)
	}
	many, err := batch.Bundle()
	if err != nil {
		t.Fatal(err)
	}
	v, err := al.Decode([]byte(samples))
	if err != nil {
		t.Fatal(err)
	}
	sample := v.(al.Inputs)
	m2URL := sample["m2_url"].(string)
	mirURL := sample["mir_url"].(string)
	batchSample, err := json.Marshal(al.Inputs{"previous": sample["previous"], "polygon": sample["polygon"],
		"cards": []any{
			al.Inputs{"id": "m2bomber:" + strings.Split(m2URL, "/")[4], "source": "m2bomber", "url": m2URL, "html": sample["m2_html"]},
			al.Inputs{"id": "mirkvartir:" + strings.Split(mirURL, "/")[3], "source": "mirkvartir", "url": mirURL, "html": sample["mir_html"]},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	call := func(formula, inputs string, execute bool, code int) al.Inputs {
		t.Helper()
		raw, e := json.Marshal(al.Inputs{"formula": formula, "inputs": inputs, "execute": execute})
		if e != nil {
			t.Fatal(e)
		}
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:7071/api/preview", bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		wb.ServeHTTP(w, req)
		if w.Code != code {
			t.Fatalf("unexpected preview status: %d; want %d", w.Code, code)
		}
		v, e := al.Decode(w.Body.Bytes())
		if e != nil {
			t.Fatal(e)
		}
		return v.(al.Inputs)
	}
	for _, tc := range []struct{ profile, source, inputs string }{
		{"two_saved_cards", pair, samples},
		{"saved_card_batch", many, string(batchSample)},
	} {
		t.Run(tc.profile, func(t *testing.T) {
			result := call(tc.source, tc.inputs, true, 200)
			sidecar, ok := result[kirovLocalSummaryKey].(al.Inputs)
			if !ok || len(sidecar) != 6 || sidecar["profile"] != tc.profile || sidecar["coverage"] != kirovLocalCoverage ||
				result["record_tables"] != nil {
				t.Fatal("expected only the scoped sidecar")
			}
			// A non-semantic authored change disables this exact matching profile
			// but must not change the native raw output by even one byte.
			edited := call(tc.source+"\n# not the approved source\n", tc.inputs, true, 200)
			if edited[kirovLocalSummaryKey] != nil || edited["outputs"] != result["outputs"] {
				t.Fatal("source fence or unchanged raw bytes violated")
			}
			for _, response := range []al.Inputs{
				call(tc.source, "", false, 200),
				call(tc.source, tc.inputs, false, 200),
				call(tc.source, "{}", true, 422),
			} {
				if response[kirovLocalSummaryKey] != nil {
					t.Fatal("sidecar advertised without a successful explicit preview")
				}
			}
		})
	}
}
