// Local loopback acceptance for this example only.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/apphost"
	"github.com/dizelbox-netizen/atomloom/packs"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/webdata"
)

func run(example, source, pack, pin string) error {
	read := func(path string) ([]byte, error) { return os.ReadFile(path) }
	payload, e := read(filepath.Join(source, "input.json"))
	if e != nil {
		return e
	}
	oracle, e := read(filepath.Join(source, "expected.json"))
	if e != nil {
		return e
	}
	expected, e := al.Decode(oracle)
	if e != nil {
		return e
	}
	raw, e := read(pack)
	if e != nil {
		return e
	}
	r := std.Registry()
	if e = webdata.Register(r); e != nil {
		return e
	}
	lib := packs.New(r.Snapshot())
	if e = lib.InstallPinned(raw, pin); e != nil {
		return e
	}
	appBytes, e := read(filepath.Join(example, "app.json"))
	if e != nil {
		return e
	}
	app, e := apphost.CompileWith(appBytes, lib.Compiler())
	if e != nil {
		return e
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	listener, e := apphost.OpenLoopback(ctx, "127.0.0.1:0")
	if e != nil {
		return e
	}
	defer listener.Close()
	done := make(chan error, 1)
	go func() { done <- apphost.Serve(ctx, listener, app) }()
	transport := &http.Transport{}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 4 * time.Second}
	post := func(path string, body []byte) (int, any, error) {
		resp, e := client.Post("http://"+listener.Addr().String()+path, "application/json", bytes.NewReader(body))
		if e != nil {
			return 0, nil, e
		}
		defer resp.Body.Close()
		raw, e := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		if e != nil {
			return 0, nil, e
		}
		got, e := al.Decode(raw)
		return resp.StatusCode, got, e
	}
	code, got, e := post("/compare", payload)
	if e != nil || code != 200 || !reflect.DeepEqual(got, expected) {
		return fmt.Errorf("loopback parity failed: status %d: %v", code, e)
	}
	for _, tc := range []struct {
		path, body string
		status     int
	}{
		{"/compare", `{"before":[],"before":[]}`, 400},
		{"/compare", `{"unknown":[]}`, 422},
		{"/unknown", `{}`, 404},
	} {
		code, _, e = post(tc.path, []byte(tc.body))
		if e != nil || code != tc.status {
			return fmt.Errorf("loopback rejection failed: status %d: %v", code, e)
		}
	}
	sample, e := al.Decode(payload)
	if e != nil {
		return e
	}
	marked := sample.(al.Inputs)
	marker := "<b>label</b>"
	first := marked["before"].([]any)[0].(al.Inputs)
	first[marker] = first["state_code"]
	delete(first, "state_code")
	marked["before_priority"] = append([]any{marker}, marked["before_priority"].([]any)...)
	body, e := json.Marshal(marked)
	if e != nil {
		return e
	}
	report, e := client.Post("http://"+listener.Addr().String()+"/report", "application/json", bytes.NewReader(body))
	if e != nil {
		return e
	}
	page, e := io.ReadAll(io.LimitReader(report.Body, 1<<20))
	report.Body.Close()
	kind, _, mediaErr := mime.ParseMediaType(report.Header.Get("Content-Type"))
	view := string(page)
	if e != nil || mediaErr != nil || report.StatusCode != 200 || kind != "text/html" ||
		!strings.Contains(report.Header.Get("Content-Security-Policy"), "sandbox") ||
		!strings.Contains(view, "<td>9007199254740992</td><td>active</td><td>&lt;b&gt;label&lt;/b&gt;</td>") ||
		!strings.Contains(view, "<td>9007199254740993</td><td>closed_confirmed</td><td>display_state</td>") ||
		strings.Contains(view, marker) {
		return fmt.Errorf("wrong report media, policy or escaped contents")
	}
	cancel()
	if e = <-done; e != nil {
		return e
	}
	fmt.Println("Ephemeral local POST /compare: exact CLI parity and malformed/unknown requests rejected.")
	return nil
}

func main() {
	if len(os.Args) != 5 {
		os.Exit(2)
	}
	if e := run(os.Args[1], os.Args[2], os.Args[3], os.Args[4]); e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
}
