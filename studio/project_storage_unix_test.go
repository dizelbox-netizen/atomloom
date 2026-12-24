//go:build darwin || linux || freebsd

package studio

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/projectdata"
)

func storageTestRoot(t *testing.T) string {
	t.Helper()
	p, e := filepath.EvalSymlinks(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	if e = os.Chmod(p, 0700); e != nil {
		t.Fatal(e)
	}
	return p
}
func storageTestFormula(key string) string {
	ps := storagePorts[key]
	f := al.New("project_storage", ps)
	args := al.Args{}
	for k := range ps {
		args[k] = al.Ref("inputs." + k)
	}
	f.Outputs["result"] = f.Add("storage", key, args)
	b, _ := json.Marshal(f)
	return string(b)
}
func TestProjectStorageStudioActualLoopback(t *testing.T) {
	server, root := storageTestRoot(t), storageTestRoot(t)
	p, e := projectdata.Open(root, true)
	if e != nil {
		t.Fatal(e)
	}
	reg, e := projectdata.OpenDurableRegistry(server, true)
	if e != nil {
		t.Fatal(e)
	}
	if e = reg.Register(t.Context(), "synthetic-owner", "Lab", p); e != nil {
		t.Fatal(e)
	}
	pid := p.ID()
	token := strings.Repeat("a", 64)
	permissions := []projectdata.Permission{{Atom: projectdata.CreateKey, Name: "dataset"}, {Atom: projectdata.ReplaceKey, Name: "dataset"}, {Atom: projectdata.ReadKey, Name: "dataset"}, {Atom: projectdata.StatKey, Name: "dataset"}, {Atom: projectdata.ListKey, Name: ""}}
	l, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	url := "http://" + l.Addr().String()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	result := make(chan error, 1)
	go func() {
		result <- ServeWithProjectStorage(ctx, l, (&al.Registry{}).Snapshot(), StorageHost{Registry: reg, Project: p, Owner: "synthetic-owner", Token: token, ApprovedRoot: root, Permissions: permissions})
	}()
	client := &http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
	get := func(path string) []byte {
		t.Helper()
		r, e := client.Get(url + path)
		if e != nil {
			t.Fatal(e)
		}
		defer r.Body.Close()
		b, e := io.ReadAll(r.Body)
		if e != nil || r.StatusCode != 200 {
			t.Fatal(r.StatusCode, e, string(b))
		}
		return b
	}
	page := get("/")
	if !bytes.Contains(page, []byte(`href="/project-storage"`)) {
		t.Fatal("existing Studio navigation missing")
	}
	build, e := al.Decode(get("/api/studio-build"))
	if e != nil || build.(al.Inputs)["html_sha256"] != storageHash(string(page)) {
		t.Fatal("rendered identity mismatch", e)
	}
	if !bytes.Contains(get(storagePath), []byte("Хранилища проектов")) {
		t.Fatal("page missing")
	}
	send := func(path string, body al.Inputs, auth, origin string, status int) al.Inputs {
		t.Helper()
		b, _ := json.Marshal(body)
		q, e := http.NewRequest(http.MethodPost, url+path, bytes.NewReader(b))
		if e != nil {
			t.Fatal(e)
		}
		q.Header.Set("Authorization", "Bearer "+auth)
		q.Header.Set("Origin", origin)
		q.Header.Set("Content-Type", "application/json")
		r, e := client.Do(q)
		if e != nil {
			t.Fatal(e)
		}
		defer r.Body.Close()
		raw, e := io.ReadAll(r.Body)
		if e != nil || r.StatusCode != status {
			t.Fatal(r.StatusCode, status, string(raw), e)
		}
		if bytes.Contains(raw, []byte(root)) || bytes.Contains(raw, []byte(server)) || bytes.Contains(raw, []byte(token)) {
			t.Fatal("private path/token leak")
		}
		v, e := al.Decode(raw)
		if e != nil {
			t.Fatal(e)
		}
		return v.(al.Inputs)
	}
	send(storageAPI, al.Inputs{"action": "session"}, "wrong", url, 403)
	send(storageAPI, al.Inputs{"action": "session"}, token, "http://wrong.invalid", 403)
	if got := send(storageAPI, al.Inputs{"action": "session"}, token, url, 200); got["project_id"] != pid {
		t.Fatal(got)
	}
	inspect := func(key, input string) al.Inputs {
		f := storageTestFormula(key)
		m := al.Inputs{"action": "inspect", "project_id": pid, "formula": f, "inputs": input}
		p := send(storageAPI, m, token, url, 200)
		if p["executed"] != false || p["source_sha256"] != storageHash(f) || p["inputs_sha256"] != storageHash(input) {
			t.Fatal(p)
		}
		return al.Inputs{"action": "execute", "project_id": pid, "formula": f, "inputs": input, "source_sha256": p["source_sha256"], "inputs_sha256": p["inputs_sha256"], "plan_sha256": p["plan_sha256"], "operation_id": strings.Repeat("1", 64), "confirm": true}
	}
	exec := func(m al.Inputs, status int) al.Inputs {
		t.Helper()
		x := send(storageAPI, m, token, url, status)
		if status != 200 {
			return x
		}
		if x["executed"] != true || x["plan_sha256"] != m["plan_sha256"] {
			t.Fatal(x)
		}
		return x["result"].(al.Inputs)["result"].(al.Inputs)
	}
	create := inspect(projectdata.CreateKey, `{"name":"dataset","format":"json","content":"{\"a\":9223372036854775807}"}`)
	list := inspect(projectdata.ListKey, `{}`)
	list["operation_id"] = strings.Repeat("2", 64)
	if x := exec(list, 200); len(x["objects"].([]any)) != 0 {
		t.Fatal("inspect ran", x)
	}
	bad := al.Inputs{}
	for k, v := range create {
		bad[k] = v
	}
	bad["inputs_sha256"] = strings.Repeat("0", 64)
	exec(bad, 422)
	bad["inputs_sha256"] = create["inputs_sha256"]
	bad["source_sha256"] = strings.Repeat("0", 64)
	exec(bad, 422)
	bad["source_sha256"] = create["source_sha256"]
	bad["plan_sha256"] = strings.Repeat("0", 64)
	exec(bad, 409)

	if x := exec(list, 200); len(x["objects"].([]any)) != 0 {
		t.Fatal("wrong pin ran", x)
	}
	first := exec(create, 200)
	m := first["meta"].(al.Inputs)
	if first["status"] != "stored" || m["revision"] != int64(1) {
		t.Fatal(first)
	}
	if x := exec(create, 200); x["status"] != "stored" || x["meta"].(al.Inputs)["revision"] != int64(1) {
		t.Fatal("replay", x)
	}
	// Even whitespace-only changes require a distinct operation ID. The actual
	// semantic plan remains the same but raw source/input pins bind the Guard run.
	changed := inspect(projectdata.CreateKey, create["inputs"].(string)+" ")
	if changed["plan_sha256"] != create["plan_sha256"] {
		t.Fatal("unexpected plan change")
	}
	exec(changed, 409)

	read := inspect(projectdata.ReadKey, `{"name":"dataset"}`)
	read["operation_id"] = strings.Repeat("3", 64)
	if x := exec(read, 200); x["content"] != `{"a":9223372036854775807}` {
		t.Fatal(x)
	}
	stat := inspect(projectdata.StatKey, `{"name":"dataset"}`)
	stat["operation_id"] = strings.Repeat("4", 64)
	if x := exec(stat, 200); x["found"] != true || x["meta"].(al.Inputs)["revision"] != int64(1) {
		t.Fatal(x)
	}
	body, _ := json.Marshal(al.Inputs{"name": "dataset", "format": "text", "content": "updated", "prior_revision": int64(1), "prior_sha256": m["sha256"]})
	cas := inspect(projectdata.ReplaceKey, string(body))
	cas["operation_id"] = strings.Repeat("5", 64)
	if x := exec(cas, 200); x["status"] != "stored" || x["meta"].(al.Inputs)["revision"] != int64(2) {
		t.Fatal(x)
	}
	cas["operation_id"] = strings.Repeat("6", 64)
	if x := exec(cas, 200); x["status"] != "stale" || x["meta"].(al.Inputs)["revision"] != int64(2) {
		t.Fatal(x)
	}
	if x := exec(read, 200); x["content"] != "updated" {
		t.Fatal(x)
	}
	if x := exec(list, 200); len(x["objects"].([]any)) != 1 {
		t.Fatal(x)
	}
	if x := send(projectdata.RegistryPath, al.Inputs{"action": "history", "project_id": pid, "limit": 8}, token, url, 200); len(x["receipts"].([]any)) != 3 {
		t.Fatal("write receipt count", x)
	}
	send(storageAPI, al.Inputs{"action": "inspect", "project_id": pid, "formula": storageTestFormula(projectdata.ReadKey), "inputs": `{"name":"ungranted"}`}, token, url, 422)
	send(storageAPI, al.Inputs{"action": "inspect", "project_id": strings.Repeat("b", 64), "formula": storageTestFormula(projectdata.ListKey), "inputs": "{}"}, token, url, 403)
	if e = reg.Refresh(t.Context(), "synthetic-owner", pid); e != nil {
		t.Fatal(e)
	}
	cancel()
	select {
	case e = <-result:
		if e != nil {
			t.Fatal(e)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("shutdown")
	}
	if e = reg.Close(); e != nil {
		t.Fatal(e)
	}
	if e = p.Close(); e != nil {
		t.Fatal(e)
	}
	reg, e = projectdata.OpenDurableRegistry(server, false)
	if e != nil {
		t.Fatal(e)
	}
	defer reg.Close()
	off, e := reg.Inspect(t.Context(), "synthetic-owner", pid)
	if e != nil || off["status"] != "offline" || off["metadata_current"] != false || off["metadata"].(al.Inputs)["objects"] != int64(1) {
		t.Fatal(off, e)
	}
	if e = reg.Rehydrate(t.Context(), "synthetic-owner", pid, root); e != nil {
		t.Fatal(e)
	}
	again, e := reg.HostProject(t.Context(), "synthetic-owner", pid, root)
	if e != nil || again.ID() != pid {
		t.Fatal(e)
	}
	panel, e := newStoragePanel("127.0.0.1:12345", StorageHost{Registry: reg, Project: again, Owner: "synthetic-owner", Token: token, ApprovedRoot: root, Permissions: permissions})
	if e != nil {
		t.Fatal(e)
	}
	// Forged direct peer with valid token/Host/Origin and forwarded loopback refused.
	q := httptest.NewRequest(http.MethodPost, storageAPI, strings.NewReader(`{"action":"session"}`))
	q.Host = "127.0.0.1:12345"
	q.RemoteAddr = "192.0.2.5:123"
	q.Header.Set("Origin", "http://127.0.0.1:12345")
	q.Header.Set("Content-Type", "application/json")
	q.Header.Set("Authorization", "Bearer "+token)
	q.Header.Set("X-Forwarded-For", "127.0.0.1")
	w := httptest.NewRecorder()
	panel.ServeHTTP(w, q)
	if w.Code != 403 {
		t.Fatal(w.Code, w.Body.String())
	}
}
