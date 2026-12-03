package publicquotes

import (
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const testID = "01234567-1234-4234-a234-0123456789ab"

func save(t *testing.T, root, name string, value any) {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "research/quote-observations", name), raw, 0600); err != nil {
		t.Fatal(err)
	}
}

func fixture(t *testing.T) (string, time.Time, map[string]any, map[string]any, map[string]any) {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "research/quote-observations")
	if err := os.MkdirAll(filepath.Join(path, "captures", testID), 0700); err != nil {
		t.Fatal(err)
	}
	policy := []byte("{\"intervalSeconds\":300,\"maxRequestsPerDay\":288,\"maxResponseBytes\":1048576,\"schema\":\"public-quotes-policy-v1\",\"symbols\":[\"SBER\",\"GAZP\",\"LKOH\"],\"timeoutSeconds\":15}\n")
	if digest(policy) != PolicySHA256 {
		t.Fatal("fixture policy differs")
	}
	if err := os.WriteFile(filepath.Join(path, "policy.json"), policy, 0600); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 11, 10, 0, 2, 0, time.UTC)
	source := map[string]any{
		"dataversion": map[string]any{"columns": []string{"trade_date", "trade_session_date"}, "data": [][]any{{"2026-11-11", "2026-11-11"}}},
		"marketdata":  map[string]any{"columns": []string{"SECID", "BOARDID", "BID", "OFFER", "UPDATETIME", "SYSTIME", "TRADINGSTATUS"}, "data": [][]any{{"SBER", "TQBR", 100, 100.02, "12:59:59", "2026-11-11 13:00:00", "T"}}},
	}
	save(t, root, filepath.Join("captures", testID, "source.json"), source)
	raw, _ := os.ReadFile(filepath.Join(path, "captures", testID, "source.json"))
	finish := map[string]any{"status": "RECORDED", "attemptID": testID, "capturedAt": now.Add(-time.Second), "sourceSHA256": digest(raw), "requestRoundTripMillis": 50, "quoteCount": 1, "executionAuthorized": false, "validatedOOS": false, "liveApproved": false}
	status := map[string]any{"status": "RECORDED", "attemptID": testID, "observedAt": now, "policySHA256": PolicySHA256, "sourceSHA256": digest(raw), "producerSourceSHA256": map[string]string{"public_quotes.py": "fbd955b6803421b156584f825362b186a53cbe325b9adff21385ac2c906ea2b0", "lab_supervisor.py": "74d1f77ad0c14ea0255a01e2860c425a1f0c7ef11719cf90b3d07b3d27cc8614"}, "attemptCounts": map[string]int{"RECORDED": 1}, "latestAttempt": []string{testID, "RECORDED"}, "executionAuthorized": false, "validatedOOS": false, "liveApproved": false}
	query := url.Values{"iss.meta": {"on"}, "iss.only": {"securities,marketdata,dataversion"}, "securities": {"SBER,GAZP,LKOH"}, "securities.columns": {"SECID,BOARDID,LOTSIZE,MINSTEP"}, "marketdata.columns": {"SECID,BOARDID,BID,OFFER,BIDDEPTHT,OFFERDEPTHT,SPREAD,LAST,UPDATETIME,SYSTIME,TRADINGSTATUS,TIME"}}
	start := map[string]any{"attemptID": testID, "policySHA256": PolicySHA256, "requestStartedAt": now.Add(-2 * time.Second), "executionAuthorized": false, "url": "https://iss.moex.com/iss/engines/stock/markets/shares/boards/TQBR/securities.json?" + query.Encode()}
	save(t, root, filepath.Join("captures", testID, "started.json"), start)
	save(t, root, filepath.Join("captures", testID, "finished.json"), finish)
	save(t, root, "status.json", status)
	return root, now, status, finish, source
}

func TestHandCalculatedPricesSpreadAndClocks(t *testing.T) {
	root, now, _, _, _ := fixture(t)
	view, err := Load(root, now)
	if err != nil || !view.Available || view.State != "RECORDED" || view.CollectionStale || view.CaptureStale || len(view.Quotes) != 1 || strings.Join(view.MissingSymbols, ",") != "GAZP,LKOH" {
		t.Fatalf("%+v %v", view, err)
	}
	quote := view.Quotes[0]
	if *quote.Bid != "100" || *quote.Ask != "100.02" || *quote.DisplayedSpreadRub != "0.02" || *quote.SourceAgeAtCaptureSeconds != 2 || len(quote.Problems) != 0 || *view.RequestRTTMillis != 50 {
		t.Fatalf("incorrect hand calculation: %+v", quote)
	}
	if view.ExecutionAuthorized || view.ValidatedOOS || view.LiveApproved || !view.ReadOnly {
		t.Fatal("unexpected authority")
	}
}

func TestFreshCollectorDoesNotMakeOldCaptureFresh(t *testing.T) {
	root, now, status, _, _ := fixture(t)
	status["status"] = "ALREADY_OBSERVED_BUCKET"
	delete(status, "sourceSHA256")
	status["observedAt"] = now.Add(time.Hour)
	save(t, root, "status.json", status)
	view, err := Load(root, now.Add(time.Hour))
	if err != nil || view.CollectionStale || !view.CaptureStale || len(view.Quotes) != 1 {
		t.Fatalf("%+v %v", view, err)
	}
	view, err = Load(root, now.Add(2*time.Hour))
	if err != nil || !view.CollectionStale || !view.CaptureStale {
		t.Fatalf("stale view: %+v %v", view, err)
	}
}

func TestFailedAndInterruptedAttemptsDoNotResurrectPrices(t *testing.T) {
	for _, state := range []string{"FAILED", "INTERRUPTED", "STARTED"} {
		t.Run(state, func(t *testing.T) {
			root, now, status, _, _ := fixture(t)
			status["status"] = "ALREADY_OBSERVED_BUCKET"
			delete(status, "sourceSHA256")
			status["latestAttempt"] = []string{testID, state}
			status["attemptCounts"] = map[string]int{state: 1}
			save(t, root, "status.json", status)
			view, err := Load(root, now)
			if err != nil || !view.Available || view.State != state || len(view.Quotes) != 0 || view.CapturedAt != nil || !view.CaptureStale {
				t.Fatalf("%+v %v", view, err)
			}
		})
	}
}

func TestTamperedAndUnsupportedProvenanceIsUnknown(t *testing.T) {
	for _, change := range []string{"raw", "status_hash", "producer", "v1_status", "unsafe_id", "missing_authority", "true_authority", "future", "count", "finish_hash", "finish_authority", "finish_time", "missing_capture", "duplicate_json", "symlink", "policy"} {
		t.Run(change, func(t *testing.T) {
			root, now, status, finish, _ := fixture(t)
			path := filepath.Join(root, "research/quote-observations")
			source := filepath.Join(path, "captures", testID, "source.json")
			switch change {
			case "raw":
				if err := os.WriteFile(source, []byte("{}"), 0600); err != nil {
					t.Fatal(err)
				}
			case "status_hash":
				status["sourceSHA256"] = strings.Repeat("0", 64)
			case "producer":
				status["producerSourceSHA256"] = map[string]string{}
			case "v1_status":
				status["sourceSHA256"] = status["producerSourceSHA256"]
			case "unsafe_id":
				status["latestAttempt"] = []string{"../../private", "RECORDED"}
			case "missing_authority":
				delete(status, "executionAuthorized")
			case "true_authority":
				status["liveApproved"] = true
			case "future":
				status["observedAt"] = now.Add(time.Hour)
			case "count":
				status["attemptCounts"] = map[string]int{"RECORDED": -1}
			case "finish_hash":
				finish["sourceSHA256"] = strings.Repeat("0", 64)
			case "finish_authority":
				finish["validatedOOS"] = true
			case "finish_time":
				finish["capturedAt"] = now.Add(time.Minute)
			case "missing_capture":
				if err := os.Remove(source); err != nil {
					t.Fatal(err)
				}
			case "symlink":
				original := source + ".original"
				if err := os.Rename(source, original); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(original, source); err != nil {
					t.Fatal(err)
				}
			case "policy":
				if err := os.WriteFile(filepath.Join(path, "policy.json"), []byte("{}"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			save(t, root, "status.json", status)
			save(t, root, filepath.Join("captures", testID, "finished.json"), finish)
			if change == "duplicate_json" {
				raw, _ := os.ReadFile(filepath.Join(path, "status.json"))
				if err := os.WriteFile(filepath.Join(path, "status.json"), append([]byte(`{"status":"RECORDED",`), raw[1:]...), 0600); err != nil {
					t.Fatal(err)
				}
			}
			view, err := Load(root, now)
			if err == nil || view.Available || view.State != "UNKNOWN" || len(view.Quotes) != 0 || view.SourceSHA256 != "" {
				t.Fatalf("tamper accepted: %+v %v", view, err)
			}
		})
	}
}

func TestRawDataControlsEmptyMissingCrossedAndClosedQuotes(t *testing.T) {
	for _, change := range []string{"empty", "null", "crossed", "closed", "ambiguous_date", "future_clock", "duplicate_symbol", "wrong_board", "invalid_price", "missing_price", "bad_table"} {
		t.Run(change, func(t *testing.T) {
			root, now, status, finish, source := fixture(t)
			table := source["marketdata"].(map[string]any)
			row := table["data"].([][]any)[0]
			switch change {
			case "empty":
				table["data"] = [][]any{}
				finish["quoteCount"] = 0
			case "null":
				row[2] = nil
			case "crossed":
				row[3] = 99
			case "closed":
				row[6] = "N"
			case "ambiguous_date":
				row[5] = "2026-11-10 13:00:00"
			case "future_clock":
				row[4] = "13:00:10"
				row[5] = "2026-11-11 13:00:10"
			case "duplicate_symbol":
				table["data"] = [][]any{row, row}
				finish["quoteCount"] = 2
			case "wrong_board":
				row[1] = "OTHER"
			case "invalid_price":
				row[2] = -1
			case "missing_price":
				table["columns"] = []string{"SECID", "BOARDID", "OTHER", "OFFER", "UPDATETIME", "SYSTIME", "TRADINGSTATUS"}
			case "bad_table":
				table["columns"] = []string{"SECID", "SECID"}
			}
			save(t, root, filepath.Join("captures", testID, "source.json"), source)
			raw, _ := os.ReadFile(filepath.Join(root, "research/quote-observations/captures", testID, "source.json"))
			status["sourceSHA256"] = digest(raw)
			finish["sourceSHA256"] = digest(raw)
			save(t, root, "status.json", status)
			save(t, root, filepath.Join("captures", testID, "finished.json"), finish)
			view, err := Load(root, now)
			invalid := change == "duplicate_symbol" || change == "wrong_board" || change == "invalid_price" || change == "missing_price" || change == "bad_table"
			if invalid {
				if err == nil || view.Available {
					t.Fatalf("invalid raw accepted: %+v", view)
				}
				return
			}
			if err != nil || !view.Available {
				t.Fatal(err)
			}
			if change == "empty" {
				if len(view.Quotes) != 0 || len(view.MissingSymbols) != 3 {
					t.Fatal(view)
				}
				return
			}
			want := map[string]string{"null": "BBO_MISSING", "crossed": "BBO_LOCKED_OR_CROSSED", "closed": "SESSION_NOT_CONTINUOUS", "ambiguous_date": "QUOTE_DATE_AMBIGUOUS", "future_clock": "SOURCE_CLOCK_INCONSISTENT"}[change]
			if len(view.Quotes[0].Problems) != 1 || view.Quotes[0].Problems[0] != want {
				t.Fatal(view.Quotes[0])
			}
			if change == "null" && (view.Quotes[0].Bid != nil || view.Quotes[0].DisplayedSpreadRub != nil) {
				t.Fatal("null became zero")
			}
		})
	}
}

func TestNormalizedPricesCannotOverrideRawEvidence(t *testing.T) {
	root, now, _, _, _ := fixture(t)
	save(t, root, filepath.Join("captures", testID, "quotes.json"), map[string]any{"quotes": []any{map[string]any{"ticker": "SBER", "bid": "999999"}}})
	view, err := Load(root, now)
	if err != nil || *view.Quotes[0].Bid != "100" {
		t.Fatalf("%+v %v", view, err)
	}
}

func TestSourceIdentityAndStartAuthorizationAreRequired(t *testing.T) {
	for _, change := range []string{"url", "duplicate_parameter", "authorization", "missing_authorization", "time", "id", "status_state"} {
		t.Run(change, func(t *testing.T) {
			root, now, status, _, _ := fixture(t)
			name := filepath.Join("captures", testID, "started.json")
			raw, err := os.ReadFile(filepath.Join(root, "research/quote-observations", name))
			if err != nil {
				t.Fatal(err)
			}
			var start map[string]any
			if json.Unmarshal(raw, &start) != nil {
				t.Fatal("start fixture")
			}
			switch change {
			case "url":
				start["url"] = "https://example.invalid/quotes"
			case "duplicate_parameter":
				start["url"] = start["url"].(string) + "&securities=OTHER"
			case "authorization":
				start["executionAuthorized"] = true
			case "missing_authorization":
				delete(start, "executionAuthorized")
			case "time":
				start["requestStartedAt"] = now.Add(time.Hour)
			case "id":
				start["attemptID"] = "another"
			case "status_state":
				status["status"] = "FAILED"
			}
			save(t, root, name, start)
			save(t, root, "status.json", status)
			view, err := Load(root, now)
			if err == nil || view.Available || len(view.Quotes) != 0 {
				t.Fatalf("%+v %v", view, err)
			}
		})
	}
}
