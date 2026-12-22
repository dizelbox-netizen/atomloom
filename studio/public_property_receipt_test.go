//go:build !atomloom_experimental_no_property_demo

package studio

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestPropertySavedReportsPreviousFailureWithoutReplaying(t *testing.T) {
	path := filepath.Join(t.TempDir(), "last.json")
	runs := 0
	wb := &local{
		publicPropertySaved: func() (al.Inputs, bool, error) { return nil, false, nil },
		publicPropertyRefresh: func(context.Context, func(string, int, int)) (al.Inputs, error) {
			runs++
			return nil, &al.Error{Code: al.Unavailable, Stage: "property_source", Node: "connect_timeout", Message: "raw private detail"}
		},
		propertyReceiptRead:  func() (*propertyReceipt, error) { return readPropertyReceipt(path) },
		propertyReceiptWrite: func(r propertyReceipt) error { return writePropertyReceipt(path, r) },
	}
	const origin = "http://127.0.0.1:7071"
	post := func(op string) string {
		req := httptest.NewRequest(http.MethodPost, origin+"/api/public-property", strings.NewReader(`{"op":"`+op+`"}`))
		req.Header.Set("Origin", origin)
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		wb.ServeHTTP(w, req)
		return w.Body.String()
	}
	if r := post("saved"); runs != 0 || !strings.Contains(r, `"last_run":null`) {
		t.Fatal(runs, r)
	}
	_ = post("refresh")
	if runs != 1 {
		t.Fatal(runs)
	}
	before, err := os.ReadFile(path)
	if err != nil || bytes.Contains(before, []byte("raw private detail")) {
		t.Fatal(err, string(before))
	}
	if r := post("saved"); runs != 1 || !strings.Contains(r, `"found":false`) ||
		!strings.Contains(r, `"outcome":"failed"`) || !strings.Contains(r, `"diagnostic":"connect_timeout"`) {
		t.Fatal(runs, r)
	}
	if after, err := os.ReadFile(path); err != nil || !bytes.Equal(before, after) {
		t.Fatal(err)
	}
}
