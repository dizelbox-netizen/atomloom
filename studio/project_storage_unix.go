//go:build darwin || linux || freebsd

package studio

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/apphost"
	housepolygonregistry "github.com/dizelbox-netizen/atomloom/examples/house-polygon-registry"
	"github.com/dizelbox-netizen/atomloom/projectdata"
)

//go:embed assets/project-storage.html assets/project-storage.js assets/project-storage.css
var storageAssets embed.FS

const storagePath = "/project-storage"
const storageAPI = "/api/project-storage"

var storagePin = regexp.MustCompile("^[0-9a-f]{64}$")
var storagePorts = map[string]al.Ports{
	projectdata.ReadKey: {"name": al.String}, projectdata.StatKey: {"name": al.String}, projectdata.ListKey: {},
	projectdata.CreateKey:  {"name": al.String, "format": al.String, "content": al.String},
	projectdata.ReplaceKey: {"name": al.String, "format": al.String, "content": al.String, "prior_sha256": al.String, "prior_revision": al.Int},
}

type StorageHost struct {
	Registry                   *projectdata.DurableRegistry
	Project                    *projectdata.Project
	Owner, Token, ApprovedRoot string
	Permissions                []projectdata.Permission
}
type storagePanel struct {
	p                             *projectdata.Project
	projectID, owner, token, host string
	permissions                   []projectdata.Permission
	snapshot                      al.Snapshot
	metadata                      http.Handler
	limit                         chan struct{}
}

func storageHash(s string) string { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:]) }
func storagePeer(q *http.Request, host string) bool {
	ip, port, e := net.SplitHostPort(q.RemoteAddr)
	n, ne := strconv.Atoi(port)
	a := net.ParseIP(ip)
	return e == nil && ne == nil && n > 0 && n <= 65535 && a != nil && a.IsLoopback() && q.Host == host && q.URL.RawQuery == "" && !q.URL.ForceQuery && !q.URL.IsAbs() && q.URL.Host == "" && q.URL.EscapedPath() == q.URL.Path
}
func storageHeaders(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self'; base-uri 'none'; frame-ancestors 'none'; form-action 'none'")
}
func storageReply(w http.ResponseWriter, status int, v any) {
	b, e := json.Marshal(v)
	if e != nil || len(b) > 1<<20 {
		status = 500
		b = []byte(`{"error":"unavailable"}`)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(b)
}
func storageDeny(w http.ResponseWriter, status int, e error) {
	storageReply(w, status, al.Inputs{"error": string(al.CodeOf(e))})
}
func storageAuth(q *http.Request, token string) bool {
	a := q.Header.Values("Authorization")
	return len(a) == 1 && subtle.ConstantTimeCompare([]byte(a[0]), []byte("Bearer "+token)) == 1
}
func newStoragePanel(host string, c StorageHost) (*storagePanel, error) {
	ip, port, e := net.SplitHostPort(host)
	n, ne := strconv.Atoi(port)
	a := net.ParseIP(ip)
	if e != nil || ne != nil || n < 1 || n > 65535 || a == nil || !a.IsLoopback() || c.Registry == nil || c.Project == nil || !storagePin.MatchString(c.Token) || c.Owner == "" {
		return nil, al.Reject(al.Denied)
	}
	// Host-selected scope is validated against the durable owner association.
	bound, e := c.Registry.HostProject(context.Background(), c.Owner, c.Project.ID(), c.ApprovedRoot)
	if e != nil || bound != c.Project {
		return nil, al.Reject(al.Denied)
	}
	perms := append([]projectdata.Permission(nil), c.Permissions...)
	if _, e = c.Project.Guard(al.Identity{Host: "project-storage-studio-v1", Subject: c.Owner, Run: "setup", Operation: "setup"}, perms); e != nil {
		return nil, e
	}
	r := &al.Registry{}
	if e = c.Project.Register(r); e != nil {
		return nil, e
	}
	p := &storagePanel{p: c.Project, projectID: c.Project.ID(), owner: c.Owner, token: c.Token, host: host, permissions: perms, snapshot: r.Snapshot(), limit: make(chan struct{}, 1)}
	p.metadata, e = projectdata.MetadataHTTP(c.Registry, host, func(q *http.Request) (string, bool) { return p.owner, storageAuth(q, p.token) })
	if e != nil {
		return nil, e
	}
	return p, nil
}
func (p *storagePanel) permission(key string, in al.Inputs) bool {
	name, _ := in["name"].(string)
	for _, q := range p.permissions {
		if q.Atom == key && q.Name == name {
			return true
		}
	}
	return false
}

type storagePrepared struct {
	plan                     *al.Plan
	key, sourcePin, inputPin string
	in                       al.Inputs
}

func (p *storagePanel) prepare(source, input string) (storagePrepared, error) {
	var out storagePrepared
	if source == "" || input == "" || len(source) > 16<<10 || len(input) > 448<<10 {
		return out, al.Reject(al.Limit)
	}
	if e := checkStructuredSampleOuterJSON([]byte(source)); e != nil {
		return out, e
	}
	if e := checkStructuredSampleOuterJSON([]byte(input)); e != nil {
		return out, e
	}
	v, e := al.Decode([]byte(source))
	if e != nil {
		return out, e
	}
	doc, ok := v.(al.Inputs)
	if !ok || len(doc) != 5 {
		return out, al.Reject(al.Invalid)
	}
	ss, ok := doc["steps"].([]any)
	if !ok || len(ss) != 1 {
		return out, al.Reject(al.Invalid)
	}
	s, ok := ss[0].(al.Inputs)
	if !ok || len(s) != 3 || s["id"] != "storage" {
		return out, al.Reject(al.Invalid)
	}
	key, ok := s["use"].(string)
	ps, known := storagePorts[key]
	if !ok || !known {
		return out, al.Reject(al.Denied)
	}
	args, ak := s["with"].(al.Inputs)
	ports, pk := doc["inputs"].(al.Inputs)
	outputs, ok := doc["outputs"].(al.Inputs)
	if !ak || !pk || !ok || len(args) != len(ps) || len(ports) != len(ps) || len(outputs) != 1 {
		return out, al.Reject(al.Invalid)
	}
	for name, kind := range ps {
		ref, ok := args[name].(al.Inputs)
		if !ok || len(ref) != 1 || ref["ref"] != "inputs."+name || ports[name] != string(kind) {
			return out, al.Reject(al.Invalid)
		}
	}
	result, ok := outputs["result"].(al.Inputs)
	if !ok || len(result) != 1 || result["ref"] != "steps.storage" {
		return out, al.Reject(al.Invalid)
	}
	z, e := al.Decode([]byte(input))
	if e != nil {
		return out, e
	}
	in, ok := z.(al.Inputs)
	if !ok {
		return out, al.Reject(al.Invalid)
	}
	if e = projectdata.CheckInvocation(key, in); e != nil {
		return out, e
	}
	if !p.permission(key, in) {
		return out, al.Reject(al.Denied)
	}
	plan, e := (al.Compiler{Atoms: p.snapshot, Allow: map[al.Effect]bool{al.Read: true, al.Write: true}}).CompileJSON([]byte(source))
	if e != nil {
		return out, e
	}
	return storagePrepared{plan, key, storageHash(source), storageHash(input), in}, nil
}
func (p *storagePanel) ServeHTTP(w http.ResponseWriter, q *http.Request) {
	storageHeaders(w)
	if !storagePeer(q, p.host) {
		storageDeny(w, 403, al.Reject(al.Denied))
		return
	}
	if q.URL.Path == projectdata.RegistryPath {
		p.metadata.ServeHTTP(w, q)
		return
	}
	if q.URL.Path != storageAPI {
		paths := map[string]string{storagePath: "assets/project-storage.html", storagePath + ".js": "assets/project-storage.js", storagePath + ".css": "assets/project-storage.css"}
		file, ok := paths[q.URL.Path]
		if !ok || q.Method != http.MethodGet {
			http.NotFound(w, q)
			return
		}
		if origin := q.Header.Get("Origin"); origin != "" && origin != "http://"+p.host {
			storageDeny(w, 403, al.Reject(al.Denied))
			return
		}
		b, e := storageAssets.ReadFile(file)
		if e != nil {
			storageDeny(w, 500, al.Reject(al.Unavailable))
			return
		}
		typ := "text/html; charset=utf-8"
		if file == "assets/project-storage.html" {
			w.Header().Set("Referrer-Policy", "same-origin")
		}
		if strings.HasSuffix(file, ".js") {
			typ = "text/javascript; charset=utf-8"
		} else if strings.HasSuffix(file, ".css") {
			typ = "text/css; charset=utf-8"
		}
		w.Header().Set("Content-Type", typ)
		_, _ = w.Write(b)
		return
	}
	origins, types, site := q.Header.Values("Origin"), q.Header.Values("Content-Type"), q.Header.Values("Sec-Fetch-Site")
	if q.Method != http.MethodPost || len(origins) != 1 || origins[0] != "http://"+p.host || len(types) != 1 || types[0] != "application/json" || len(site) > 1 || len(site) == 1 && site[0] != "same-origin" || !storageAuth(q, p.token) {
		storageDeny(w, 403, al.Reject(al.Denied))
		return
	}
	if len(q.TransferEncoding) != 0 || q.ContentLength < 1 || q.ContentLength > 1<<20 {
		storageDeny(w, 413, al.Reject(al.Limit))
		return
	}
	select {
	case p.limit <- struct{}{}:
		defer func() { <-p.limit }()
	default:
		storageDeny(w, 503, al.Reject(al.Unavailable))
		return
	}
	raw, e := io.ReadAll(io.LimitReader(q.Body, 1<<20+1))
	if e != nil || int64(len(raw)) != q.ContentLength || len(raw) > 1<<20 {
		storageDeny(w, 413, al.Reject(al.Limit))
		return
	}
	if e = checkStructuredSampleOuterJSON(raw); e != nil {
		storageDeny(w, 422, e)
		return
	}
	v, e := al.Decode(raw)
	if e != nil {
		storageDeny(w, 422, e)
		return
	}
	m, ok := v.(al.Inputs)
	if !ok {
		storageDeny(w, 422, al.Reject(al.Invalid))
		return
	}
	action, _ := m["action"].(string)
	if action == "session" && len(m) == 1 {
		perms := []any{}
		for _, x := range p.permissions {
			perms = append(perms, al.Inputs{"atom": x.Atom, "name": x.Name})
		}
		storageReply(w, 200, al.Inputs{"project_id": p.projectID, "permissions": perms, "mode": "single_effect"})
		return
	}
	if action != "inspect" && action != "execute" {
		storageDeny(w, 422, al.Reject(al.Invalid))
		return
	}
	if m["project_id"] != p.projectID {
		storageDeny(w, 403, al.Reject(al.Denied))
		return
	}
	source, sok := m["formula"].(string)
	input, iok := m["inputs"].(string)
	if !sok || !iok || action == "inspect" && len(m) != 4 || action == "execute" && len(m) != 9 {
		storageDeny(w, 422, al.Reject(al.Invalid))
		return
	}
	if action == "execute" {
		fp, fok := m["source_sha256"].(string)
		ip, ipok := m["inputs_sha256"].(string)
		pp, pok := m["plan_sha256"].(string)
		op, ook := m["operation_id"].(string)
		if m["confirm"] != true || !fok || !ipok || !pok || !ook || !storagePin.MatchString(fp) || !storagePin.MatchString(ip) || !storagePin.MatchString(pp) || !storagePin.MatchString(op) || fp != storageHash(source) || ip != storageHash(input) {
			storageDeny(w, 422, al.Reject(al.Conflict))
			return
		}
	}
	ready, e := p.prepare(source, input)
	if e != nil {
		storageDeny(w, 422, e)
		return
	}
	proof := al.Inputs{"project_id": p.projectID, "source_sha256": ready.sourcePin, "inputs_sha256": ready.inputPin, "plan_sha256": ready.plan.Hash(), "atom": ready.key}
	if action == "inspect" {
		proof["preview"] = ready.plan.Explain()
		proof["executed"] = false
		storageReply(w, 200, proof)
		return
	}
	if m["plan_sha256"] != ready.plan.Hash() {
		storageDeny(w, 409, al.Reject(al.Conflict))
		return
	}
	op := m["operation_id"].(string)
	g, e := p.p.Guard(al.Identity{Host: "project-storage-studio-v1", Subject: p.owner, Run: "storage-v1:" + op + ":" + ready.sourcePin + ":" + ready.inputPin, Operation: op}, p.permissions)
	if e != nil {
		storageDeny(w, 403, e)
		return
	}
	ctx, cancel := context.WithTimeout(q.Context(), 5*time.Second)
	defer cancel()
	events := []any{}
	g.Notify = func(e al.Event) {
		events = append(events, al.Inputs{"action": e.Action, "request_id": e.RequestID, "key": e.Key, "state": e.State})
	}
	value, e := ready.plan.Execute(ctx, ready.in, al.Limits{Guard: g, Workers: 1, Steps: 8, Bytes: 1 << 20, Timeout: 5 * time.Second})
	if e != nil {
		storageDeny(w, 409, e)
		return
	}
	proof["operation_id"] = op
	proof["result"] = value
	proof["events"] = events
	proof["executed"] = true
	storageReply(w, 200, proof)
}

// ServeWithProjectStorage serves the same stock Studio plus an explicit
// project storage section. The default Serve remains unchanged and pure.
// Optional rendered HTML/build identity includes the exact extra nav link.
func ServeWithProjectStorage(ctx context.Context, l net.Listener, snapshot al.Snapshot, c StorageHost) error {
	if l == nil {
		return al.Reject(al.Denied)
	}
	addr, ok := l.Addr().(*net.TCPAddr)
	if !ok || !addr.IP.IsLoopback() || addr.Zone != "" {
		return al.Reject(al.Denied)
	}
	panel, e := newStoragePanel(addr.String(), c)
	if e != nil {
		return e
	}
	housePlan, _ := (al.Compiler{Atoms: snapshot}).CompileJSON([]byte(housepolygonregistry.Formula()))
	wb := &local{snapshot: snapshot, slots: make(chan struct{}, 2), houseContractPlan: housePlan}
	wb.projectLab = newProjectLab(ctx, snapshot, wb.slots)
	configurePublicProperty(wb)
	assets, e := buildEditorAssetsWithBootstrap(editorAssetFiles, func(page []byte) []byte {
		page = embedLabTuneExample(embedLabExample(embedGallery(page)))
		anchor := []byte(`<a href="#sources" data-studio-nav="sources">Источники</a>`)
		if bytes.Count(page, anchor) != 1 {
			return nil
		}
		return bytes.Replace(page, anchor, append(append([]byte{}, anchor...), []byte(` <a href="/project-storage">Хранилища</a>`)...), 1)
	})
	if e != nil {
		return e
	}
	return apphost.ServeHandler(ctx, l, http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		switch q.URL.Path {
		case storagePath, storagePath + ".js", storagePath + ".css", storageAPI, projectdata.RegistryPath:
			panel.ServeHTTP(w, q)
		case "/":
			if !storagePeer(q, addr.String()) || q.Method != http.MethodGet {
				http.NotFound(w, q)
				return
			}
			storageHeaders(w)
			w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self'; img-src https://ru.m2bomber.com https://media.mirkvartir.me; base-uri 'none'; frame-ancestors 'none'; form-action 'none'")
			w.Header().Set("Content-Type", assets.routes["/"].contentType)
			_, _ = w.Write(assets.routes["/"].body)
		case "/api/studio-build":
			if !storagePeer(q, addr.String()) || q.Method != http.MethodGet {
				http.NotFound(w, q)
				return
			}
			storageHeaders(w)
			storageReply(w, 200, assets.identity)
		default:
			wb.ServeHTTP(w, q)
		}
	}))
}
