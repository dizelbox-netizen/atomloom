package main

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"sync"
	"syscall"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/webdata"
)

// Only the process launcher can choose this directory. An unconfigured
// host, including every replay-only installation, has no network authority.
type httpHost struct {
	dir         string
	pool        *webdata.HTTPPool
	browser     *webdata.BrowserProgram
	salt        [32]byte
	mu          sync.Mutex
	permissions map[string]string
}

func newHTTPHost(dir string, roots *x509.CertPool) *httpHost {
	h := &httpHost{dir: dir, pool: webdata.NewHTTPPool(roots), permissions: make(map[string]string)}
	rand.Read(h.salt[:])
	return h
}

func privateHTTPDir(dir string) bool {
	if !filepath.IsAbs(dir) || filepath.Clean(dir) != dir {
		return false
	}
	st, err := os.Lstat(dir)
	if err != nil || !st.IsDir() || st.Mode().Perm() != 0700 || st.Sys().(*syscall.Stat_t).Uid != uint32(os.Geteuid()) {
		return false
	}
	real, err := filepath.EvalSymlinks(dir)
	return err == nil && real == dir
}

func initializeHTTP(dir string) error {
	// Never repair/recreate a lost journal under existing grants.
	if !privateHTTPDir(filepath.Dir(dir)) || filepath.Clean(dir) != dir || os.Mkdir(dir, 0700) != nil || !privateHTTPDir(dir) {
		return al.Reject(al.Denied)
	}
	db, err := al.OpenFileStore(filepath.Join(dir, "ledger"))
	if err != nil {
		return err
	}
	return db.Close()
}

func (h *httpHost) readFile(name string, limit int64) ([]byte, error) {
	if !privateHTTPDir(h.dir) || !privateHTTPDir(filepath.Dir(h.dir)) {
		return nil, al.Reject(al.Denied)
	}
	f, err := os.OpenFile(filepath.Join(h.dir, name), os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, al.Reject(al.Denied)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || info.Size() > limit {
		return nil, al.Reject(al.Denied)
	}
	st := info.Sys().(*syscall.Stat_t)
	if st.Uid != uint32(os.Geteuid()) || st.Nlink != 1 {
		return nil, al.Reject(al.Denied)
	}
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || len(b) == 0 || int64(len(b)) > limit {
		return nil, al.Reject(al.Denied)
	}
	return b, nil
}

type httpGrant struct {
	revision          string
	expires           int64
	gets              []webdata.HTTPGet
	post              webdata.HTTPPost
	bearer, operation string
	browserScope      string
	actions           []any
}

var skillSlug = regexp.MustCompile("^[a-zа-яё0-9-]{1,128}$")
var grantOperation = regexp.MustCompile("^[A-Za-z0-9._:-]{1,128}$")
var grantBearer = regexp.MustCompile("^[A-Za-z0-9._~+/-]+=*$")

// Distinct authorized inputs may reuse a connection. A changed or revoked
// permission must retire the transport even when its bearer is unchanged.
func (h *httpHost) load(key string, scope al.Inputs) (httpGrant, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	g, err := h.readGrant(key, scope)
	prior, known := h.permissions[key]
	if known && (err != nil || prior != g.revision) {
		h.pool.Invalidate()
		delete(h.permissions, key)
	}
	if err == nil {
		if !known && len(h.permissions) >= 256 {
			h.pool.Invalidate()
			clear(h.permissions)
		}
		h.permissions[key] = g.revision
	}
	return g, err
}

func (h *httpHost) readGrant(key string, scope al.Inputs) (httpGrant, error) {
	var g httpGrant
	deny := al.Reject(al.Denied)
	if !planPin.MatchString(key) {
		return g, deny
	}
	raw, err := h.readFile(key+".json", al.MaxBytes)
	if err != nil {
		return g, deny
	}
	data, err := decodeInputs(raw)
	if err != nil || !reflect.DeepEqual(scope, data["scope"]) {
		return g, deny
	}
	g.expires, _ = data["expires"].(int64)
	if g.expires <= time.Now().Unix() {
		return g, deny
	}
	n := 3
	if pin, ok := data["browser_scope"]; ok {
		n = 4 // scope, expiry, browser scope and the entire action list
		g.browserScope, _ = pin.(string)
		g.actions, _ = data["actions"].([]any)
		if !planPin.MatchString(g.browserScope) || len(g.actions) < 2 || len(g.actions) > 12 {
			return g, deny
		}
		if op, exists := data["operation"]; exists {
			n++
			g.operation, _ = op.(string)
			if !grantOperation.MatchString(g.operation) {
				return g, deny
			}
		}
	} else {
		rows, _ := data["gets"].([]any)
		g.gets, err = decodeHTTPGets(rows)
		if err != nil {
			return g, deny
		}

		if post, exists := data["post"]; exists {
			n += 2
			g.operation, _ = data["operation"].(string)
			g.post, err = decodeHTTPPost(post)
			if err != nil || !grantOperation.MatchString(g.operation) {
				return g, deny
			}
		}
	}
	if id, exists := data["credential"]; exists {
		n++
		name, _ := id.(string)
		if !connectorName.MatchString(name) {
			return g, deny
		}
		secret, err := h.readFile(name+".token", webdata.MaxHTTPBearerBytes)
		if err != nil || !grantBearer.Match(secret) {
			return g, deny
		}
		g.bearer = string(secret)
	}
	if n != len(data) {
		return g, deny
	}
	// Opaque, per-process revision. Neither a secret nor an offline token
	// verifier crosses the socket. Restart forces another preflight.
	mac := hmac.New(sha256.New, h.salt[:])
	mac.Write(raw)
	mac.Write([]byte{0})
	mac.Write([]byte(g.bearer))
	g.revision = hex.EncodeToString(mac.Sum(nil))
	return g, nil
}

func (s *service) dispatchExternal(ctx context.Context, q request) (any, error) {
	deny := al.Reject(al.Denied)
	h := s.httpHost
	if q.Protocol != protocolV2 || h == nil || !planPin.MatchString(q.ExpectPlan) {
		return nil, deny
	}
	fields, err := decodeInputs(q.Input)
	if err != nil {
		return nil, deny
	}
	scope, _ := fields["scope"].(al.Inputs)
	input, _ := scope["input"].(al.Inputs)
	browser := q.Action == "browser_check" || q.Action == "browser_execute"
	live := q.Action == "http_execute" || q.Action == "browser_execute"
	scopeSize, fieldCount := 7, 1 // the exact manual grant and its scope
	inbox, _ := scope["inbox"].(al.Inputs)
	resource, _ := fields["resource_id"].(int64)
	if _, exists := scope["inbox"]; exists {
		if !browser || inbox == nil || resource <= 0 {
			return nil, deny
		}
		scopeSize++
		fieldCount++
	}
	if live {
		fieldCount++
	}
	skill, _ := scope["skill"].(string)
	template, _ := scope["skill_sha256"].(string)
	rev, _ := scope["binding_rev"].(int64)
	version, _ := scope["version"].(int64)
	name, _ := scope["formula"].(string)
	doc, err := decodeInputs(q.Document)
	if err != nil || len(fields) != fieldCount || len(scope) != scopeSize || input == nil || !skillSlug.MatchString(skill) || !planPin.MatchString(template) ||
		!connectorName.MatchString(name) || name != doc["name"] || rev <= 0 || version <= 0 || scope["hash"] != q.ExpectPlan {
		return nil, deny
	}
	g, err := h.load(q.Key, scope)
	if err != nil {
		return nil, deny
	}
	if browser != (g.browserScope != "") || browser && h.browser == nil {
		return nil, deny
	}
	revision := g.revision
	if inbox != nil {
		revision = inboxRevision(g.revision, resource)
	}
	if live && (fields["revision"] != revision || !requestID.MatchString(q.Run)) || !live && q.Run != "" {
		return nil, deny
	}
	var plan webdata.HTTPPlan
	write := g.operation != ""
	var allowGET bool
	if browser {
		plan, input, allowGET, err = g.planBrowser(q.Document, doc, input, inbox, resource)
	} else if write {
		plan, err = webdata.PlanHTTPAction(publicBase().Fork(), q.Document, input, webdata.HTTPActionOptions{Gets: g.gets, Post: g.post, PlanHash: q.ExpectPlan})
	} else {
		plan, err = webdata.PlanHTTPSequence(publicBase().Fork(), q.Document, input, webdata.HTTPSequenceOptions{Gets: g.gets})
	}
	if err != nil || plan.PlanHash != q.ExpectPlan || !plan.InputsChecked {
		return nil, deny
	}
	ledger := filepath.Join(h.dir, "ledger")
	if write {
		if _, err := al.ReadExistingFileStore(ledger); err != nil {
			return nil, deny
		}
	}
	result := al.Inputs{"hash": plan.PlanHash, "revision": revision, "expires": g.expires, "write": write, "steps": plan.Steps, "mode": "http_check"}
	if browser {
		result["mode"] = "browser_check"
		result["scope_sha256"] = g.browserScope
	}
	if !live {
		return result, nil
	}

	ctx, cancel := context.WithDeadline(ctx, time.Unix(g.expires, 0))
	defer cancel()
	ctx, stop := context.WithTimeout(ctx, 10*time.Second)
	defer stop()
	current := &active{cancel: stop, total: len(plan.Steps)}
	s.mu.Lock()
	if time.Now().Before(s.canceled[q.Run]) {
		s.mu.Unlock()
		return nil, al.Reject(al.Canceled)
	}
	if s.runs[q.Run] != nil {
		s.mu.Unlock()
		return nil, al.Reject(al.Conflict)
	}
	s.runs[q.Run] = current
	s.mu.Unlock()
	defer func() { s.mu.Lock(); delete(s.runs, q.Run); s.mu.Unlock() }()
	ctx = webdata.WithHTTPOnStep(ctx, func(id string, n, total int) {
		s.mu.Lock()
		current.step, current.completed, current.total = id, n, total
		s.mu.Unlock()
	})
	// Re-read the grant even after queueing for a pooled connection. This
	// includes the interval between the last inspection and submission.
	authorize := func(ctx context.Context, step string) error {
		now, e := h.load(q.Key, scope)
		if e != nil || now.revision != g.revision || ctx.Err() != nil {
			return deny
		}
		return nil
	}
	ctx = webdata.WithHTTPAuthorization(ctx, authorize)
	if browser {
		return h.runBrowser(ctx, q, input, g, allowGET, ledger, plan.Steps, authorize, result)
	}
	registry := publicBase().Fork()
	var out webdata.HTTPResult
	if write {
		db, err := al.OpenExistingFileStore(ledger)
		if err != nil {
			return nil, deny
		}
		defer db.Close()
		res, err := h.pool.RunHTTPAction(ctx, registry, q.Document, input, webdata.HTTPActionOptions{Gets: g.gets, Post: g.post,
			Bearer: g.bearer, Operation: g.operation, Store: db, PlanHash: q.ExpectPlan})
		if err != nil {
			return nil, al.Reject(al.CodeOf(err))
		}
		out = res.HTTPResult
		result["delivery"] = res.Delivery
	} else {
		out, err = h.pool.RunHTTPSequence(ctx, registry, q.Document, input, webdata.HTTPSequenceOptions{Gets: g.gets, Bearer: g.bearer})
		if err != nil {
			return nil, al.Reject(al.CodeOf(err))
		}
	}
	if out.PlanHash != plan.PlanHash || !slices.Equal(out.Steps, plan.Steps) || authorize(ctx, "") != nil {
		return nil, deny
	}
	result["mode"], result["run"], result["outputs"] = "http_execute", q.Run, out.Outputs
	return result, nil
}
