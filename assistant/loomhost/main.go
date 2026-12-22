// Command loomhost runs trusted operations for the local application.
// Its sole listener is a private Unix domain socket. Only the launcher can configure a trusted browser adapter.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/webdata"
)

const protocol = 1

type taskStatus struct {
	ID     string `json:"id"`
	Status string `json:"status"`
}

type request struct {
	Protocol   int               `json:"protocol"`
	RequestID  string            `json:"request_id"`
	ExpectPlan string            `json:"expect_plan"`
	Config     *connectorConfig  `json:"config,omitempty"`
	Connectors []connectorPin    `json:"connectors,omitempty"`
	Action     string            `json:"action"`
	Key        string            `json:"key"`
	Document   json.RawMessage   `json:"document"`
	Input      json.RawMessage   `json:"input"`
	Run        string            `json:"run"`
	Statuses   *[]taskStatus     `json:"statuses"`
	Checkpoint *al.Checkpoint    `json:"checkpoint"`
	Answers    map[string]string `json:"answers"`
}

type active struct {
	cancel           context.CancelFunc
	step             string
	completed, total int
}

type service struct {
	httpHost   *httpHost
	catalog    al.Snapshot
	connectors *connectorCache
	mu         sync.Mutex
	runs       map[string]*active
	canceled   map[string]time.Time
	slots      chan struct{}
}

func newService() *service {
	catalog := buildCatalog()
	return &service{catalog: catalog.all, connectors: newConnectorCache(catalog.public),
		runs: map[string]*active{}, slots: make(chan struct{}, 4)}
}

type sessionKey struct{}

type session struct {
	statuses *[]taskStatus
	answers  map[string]string
	question al.Inputs
	step     string
}

type catalogs struct{ public, all al.Snapshot }

// Construct the public bindings once per process. Never register a private or
// request-scoped handler on this base. HTTP handlers require their own fork,
// while the browser compiler forks the supplied registry internally.
var publicBase = sync.OnceValue(func() *al.Registry {
	r := std.Registry()
	if e := webdata.Register(r); e != nil {
		panic(e)
	}
	return r
})

// Take the public snapshot before adding even the pure private operations.
// Both snapshots share immutable atom implementations, never session state.
func buildCatalog() catalogs {
	r := publicBase().Fork()
	public := r.Snapshot()
	registerReview(r)
	registerInbox(r)
	registerIntegrations(r)
	register := func(name string, in al.Ports, out al.Kind, fn func(*session, al.Inputs) (any, error)) {
		e := r.Register(al.Func{Descriptor: al.Spec{Name: name, Version: "1.0.0", Inputs: in, Output: out, Effect: al.Read, Capabilities: []string{name}},
			Apply: func(ctx context.Context, args al.Inputs) (any, error) {
				current, _ := ctx.Value(sessionKey{}).(*session)
				if current == nil {
					return nil, al.Reject(al.Denied)
				}
				return fn(current, args)
			}})
		if e != nil {
			panic(e)
		}
	}
	register("assistant.statuses", al.Ports{}, al.Records, func(s *session, _ al.Inputs) (any, error) {
		if s.statuses == nil {
			return nil, al.Reject(al.Unavailable)
		}
		return *s.statuses, nil
	})
	for _, op := range []string{"assistant.reason", "assistant.owner"} {
		register(op, al.Ports{"request": al.String}, al.String, func(s *session, in al.Inputs) (any, error) {
			msg := in["request"].(string)
			if len(msg) > 2048 {
				return nil, al.Reject(al.Limit)
			}
			if v, ok := s.answers[s.step]; ok {
				if v == "" || len(v) > 2048 {
					return nil, al.Reject(al.Invalid)
				}
				return v, nil
			}
			s.question = al.Inputs{"op": op, "request": msg, "step": s.step}
			return nil, al.Reject(al.Pending)
		})
	}
	return catalogs{public: public, all: r.Snapshot()}
}

func decodeInputs(raw json.RawMessage) (al.Inputs, error) {
	v, err := al.Decode(raw)
	if err != nil {
		return nil, err
	}
	in, ok := v.(al.Inputs)
	if !ok {
		return nil, &al.Error{Code: al.Invalid, Stage: "inputs", Node: "inputs", Message: "expected input object"}
	}
	return in, nil
}

// The public registry snapshot is the source of truth for both the editor
// catalog and every target resolved by the compiler, including unused branches.
func (s *service) origin(key string) string {
	if _, ok := s.connectors.compiler.Atoms.Lookup(key); ok {
		return "library"
	}
	return "assistant"
}

func (s *service) handle(ctx context.Context, q request) (any, error) {
	if q.Protocol != protocol && q.Protocol != protocolV2 {
		return nil, al.Reject(al.Version)
	}
	if q.Protocol != protocolV2 && (q.Config != nil || q.Connectors != nil || q.Action == "connector_put" || q.Action == "connector_check") {
		return nil, al.Reject(al.Version)
	}
	if q.Action == "status" || q.Action == "cancel" {
		s.mu.Lock()
		defer s.mu.Unlock()
		// An owner stop can arrive between the Python lease check and
		// registration of the live request. Retain a short fence for that
		// single-use run ID, longer than the transport and execution limits.
		if q.Protocol == protocolV2 && q.Action == "cancel" && requestID.MatchString(q.Run) && s.runs[q.Run] == nil {
			if s.canceled == nil {
				s.canceled = make(map[string]time.Time)
			}
			now := time.Now()
			maps.DeleteFunc(s.canceled, func(_ string, until time.Time) bool { return !now.Before(until) })
			if len(s.canceled) >= 1024 {
				return nil, al.Reject(al.Limit)
			}
			s.canceled[q.Run] = now.Add(30 * time.Second)
		}
		r := s.runs[q.Run]
		if r == nil {
			return al.Inputs{"status": "inactive"}, nil
		}
		if q.Action == "cancel" {
			r.cancel()
		}
		return al.Inputs{"status": "running", "completed": r.completed, "total": r.total, "step": r.step}, nil
	}
	select {
	case s.slots <- struct{}{}:
		defer func() { <-s.slots }()
	default:
		return nil, al.Reject(al.Limit)
	}
	catalog := s.catalog
	c := al.Compiler{Atoms: catalog, Allow: map[al.Effect]bool{al.Read: true}}
	readable := map[string]bool{"assistant.statuses": true, "assistant.reason": true, "assistant.owner": true}
	registerApprovalPolicy(readable)
	for _, port := range integrationPorts {
		readable[port.name] = true
	}
	switch q.Action {
	case "action_sequence_plan", "action_sequence_replay":
		if q.Protocol != protocolV2 {
			return nil, al.Reject(al.Version)
		}
		if q.Action == "action_sequence_plan" {
			return webdata.PlanActionSequence(publicBase(), q.Document)
		}
		return webdata.ReplayActionSequence(ctx, publicBase(), q.Document, q.Input)
	case "browser_profiles", "browser_plan", "browser_replay":
		return inspectBrowser(ctx, q)
	case "http_check", "http_execute", "browser_check", "browser_execute":
		return s.dispatchExternal(ctx, q)
	case "http_profile":
		if q.Protocol != protocolV2 {
			return nil, al.Reject(al.Version)
		}
		return webdata.NewReader(nil).Atom().Spec(), nil
	case "http_profiles":
		if q.Protocol != protocolV2 {
			return nil, al.Reject(al.Version)
		}
		return al.Inputs{"get": webdata.NewReader(nil).Atom().Spec(), "post": webdata.PostJSONIfSpec()}, nil
	case "http_plan":
		return planHTTP(q)
	case "http_replay":
		return replayHTTP(ctx, q)
	case "http_sequence_replay", "http_action_replay":
		return replayHTTPSequence(ctx, q)
	case "connector_put":
		return s.connectors.put(q)
	case "connector_check":
		if _, err := s.connectors.acquire(q); err != nil {
			return nil, err
		}
		return al.Inputs{"valid": true, "connectors": q.Connectors}, nil
	case "gaps":
		f, err := al.Parse(q.Document)
		if err != nil {
			return nil, err
		}
		// A control block can only select a pure target, even in an unused case.
		gaps := c.Gaps(f, readable)
		seen := make(map[string]bool, len(gaps))
		for _, gap := range gaps {
			seen[gap.Operation] = true
		}
		for _, step := range f.Steps {
			if step.Control == nil {
				continue
			}
			for _, key := range append([]string{step.Use}, slices.Sorted(maps.Values(step.Control.Cases))...) {
				if spec, ok := catalog.Lookup(key); ok && spec.Effect != al.Pure && !seen[key] {
					gaps = append(gaps, al.Gap{Operation: key, Reason: al.Denied})
					seen[key] = true
				}
			}
		}
		return al.Inputs{"gaps": gaps}, nil
	case "atoms":
		return al.Inputs{"protocol": protocol, "atoms": catalog.Catalog()}, nil
	case "atom":
		spec, ok := catalog.Lookup(q.Key)
		if !ok {
			return nil, &al.Error{Code: al.Version, Stage: "lookup", Node: "key", Message: "unknown atom version"}
		}
		return spec, nil
	case "catalog":
		list := c.Catalog()
		// The connector compiler sees exactly the public registry snapshot.
		// A namespace or an effect (even Pure) does not establish provenance.
		origins := make(map[string]string, len(list.Atoms))
		for _, atom := range list.Atoms {
			key := atom.Key()
			origins[key] = s.origin(key)
		}
		return struct {
			al.Catalog
			Protocol       int               `json:"protocol"`
			ControlEffects []al.Effect       `json:"control_effects"`
			Origins        map[string]string `json:"origins"`
		}{list, protocol, []al.Effect{al.Pure}, origins}, nil
	case "operators":
		return al.Inputs{"protocol": protocol, "operators": al.Operators()}, nil
	case "schema":
		return al.Schema(), nil
	}
	var p *al.Plan
	var pinned *connectorLease
	var e error
	if len(q.Connectors) != 0 {
		// One atomic snapshot for the entire call. Eviction during a run
		// affects future callers only, including any checkpoint resumes.
		pinned, e = s.connectors.acquire(q)
		if e != nil {
			return nil, e
		}
		defer runtime.KeepAlive(pinned)
		p = pinned.plan
	}
	reused := p != nil
	if !reused {
		p, e = c.CompileJSON(q.Document)
		if e != nil {
			return nil, e
		}
	}
	// Compare the very plan that will execute, including when resuming a
	// checkpoint. Do this before decoding inputs, registering a run or
	// asking the host for any capability.
	if q.ExpectPlan != "" && p.Hash() != q.ExpectPlan {
		return nil, &al.Error{Code: "version_drift", Stage: "compile", Node: "expect_plan",
			Message: "compiled plan does not match expected hash"}
	}
	view := p.Explain()
	for _, node := range view.Nodes {
		// The compiler includes every alternate branch in the node's effect.
		if node.Control != nil && node.Atom.Effect != al.Pure {
			return nil, &al.Error{Code: al.Denied, Stage: "policy", Node: node.ID + ".control",
				Message: "this host only allows pure control targets"}
		}
	}
	if q.Action == "explain" || q.Action == "validate" {
		check := q.Action == "validate" && q.Input != nil
		if check {
			in, err := decodeInputs(q.Input)
			if err != nil {
				return nil, err
			}
			if err := p.ValidateInputs(in); err != nil {
				return nil, err
			}
		}
		result := al.Inputs{"plan": view, "inputs": p.Inputs(), "name": p.Name(), "hash": p.Hash(),
			"valid": true, "inputs_checked": check, "capabilities": p.Capabilities()}
		if q.Protocol == protocolV2 && q.Action == "validate" {
			origins := make(map[string]string)
			for _, node := range view.Nodes {
				for _, atom := range node.Targets {
					origins[atom.Key()] = s.origin(atom.Key())
				}
			}
			result["origins"] = origins
		}
		q.reportConnectors(result, reused)
		s.connectors.remember(pinned, p, view, len(q.Document))
		return result, nil
	}
	if q.Action != "run" && q.Action != "simulate" || q.Run == "" || len(q.Run) > 128 {
		return nil, al.Reject(al.Invalid)
	}
	in, e := decodeInputs(q.Input)
	if e != nil {
		return nil, e
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	current := &active{cancel: cancel, total: len(view.Nodes)}
	s.mu.Lock()
	if s.runs[q.Run] != nil {
		s.mu.Unlock()
		return nil, al.Reject(al.Conflict)
	}
	s.runs[q.Run] = current
	s.mu.Unlock()
	defer func() { s.mu.Lock(); delete(s.runs, q.Run); s.mu.Unlock() }()
	cp := q.Checkpoint
	if cp == nil {
		cp = &al.Checkpoint{}
	}
	host := &session{statuses: q.Statuses, answers: q.Answers}
	ctx = context.WithValue(ctx, sessionKey{}, host)
	identity := al.Identity{Subject: "owner", Host: "local", Run: q.Run, Operation: q.Run}
	if pinned != nil {
		// AtomLoom binds checkpoints to this identity. The flat plan hash
		// alone does not cover connector versions or account revisions.
		identity.Host = fmt.Sprintf("local:connectors:%x", pinned.key.dependencies)
	}
	g := &al.Guard{Identity: identity,
		Describe: func(spec al.Spec, _ al.Inputs) (al.Terms, error) { return al.Terms{Resource: spec.Name}, nil },
		Policy: func(_ context.Context, r al.Request) al.Decision {
			if r.Effect != al.Read || !readable[r.Resource] {
				return al.Deny
			}
			host.step = view.Nodes[len(cp.Results)].ID
			return al.Allow
		}}
	limits := al.Limits{Checkpoint: cp, Guard: g, Workers: 4, Steps: 20000, Bytes: 8 << 20, Timeout: 8 * time.Second,
		OnStep: func(id string, n, total int) { s.mu.Lock(); current.step = id; current.completed = n; s.mu.Unlock() }}
	if q.Action == "simulate" {
		limits.OnSimulation = func(al.Event) {}
		limits.Simulate = map[string]func(context.Context, al.Inputs) (any, error){
			"assistant.statuses@1.0.0": func(context.Context, al.Inputs) (any, error) { return []taskStatus{{"example", "open"}}, nil },
			"assistant.owner@1.0.0":    func(context.Context, al.Inputs) (any, error) { return "simulated approval", nil },
			"assistant.reason@1.0.0": func(_ context.Context, in al.Inputs) (any, error) {
				if strings.HasPrefix(in["request"].(string), "Верни JSON-объект, где каждому id") {
					return `{"C":"Проверить сразу","B":"Плановая обработка"}`, nil
				}
				return "simulated interpretation", nil
			},
		}
		registerApprovalSimulation(limits.Simulate)
		for _, port := range integrationPorts {
			limits.Simulate[port.name+"@1.0.0"] = func(ctx context.Context, in al.Inputs) (any, error) {
				return port.read(ctx, in, true)
			}
		}
	}
	out, e := p.Execute(ctx, in, limits)
	result := al.Inputs{"hash": p.Hash(), "completed": len(cp.Results), "total": len(view.Nodes), "mode": q.Action}
	q.reportConnectors(result, reused)
	if al.Is(e, al.Pending) && host.question != nil {
		result["status"] = "waiting"
		result["question"] = host.question
		result["checkpoint"] = cp
		return result, nil
	}
	if e != nil {
		return nil, e
	}
	result["status"] = "succeeded"
	s.connectors.remember(pinned, p, view, len(q.Document))
	result["outputs"] = out
	if q.Action == "simulate" && q.Checkpoint == nil && len(cp.Results) == len(view.Nodes) {
		// Only the owner-supplied example and simulated ports were used.
		// Never send the checkpoint, live data or unbounded values to the UI.
		trace := make(map[string]json.RawMessage)
		budget := 32 << 10
		for i, raw := range cp.Results {
			if len(raw) <= 4096 && len(raw) <= budget {
				trace[view.Nodes[i].ID] = raw
				budget -= len(raw)
			}
		}
		if encoded, err := json.Marshal(out); err == nil && len(encoded) < al.MaxBytes/2 {
			result["step_values"] = trace
		}
	}
	return result, nil
}

func (s *service) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == "POST" && r.URL.Path == "/v2" {
		s.serveV2(w, r)
		return
	}
	if r.Method != "POST" || r.URL.Path != "/v1" {
		w.WriteHeader(405)
		return
	}
	b, e := io.ReadAll(http.MaxBytesReader(w, r.Body, al.MaxBytes))
	var req request
	var out any
	if e == nil {
		var value any
		value, e = al.Decode(b)
		// Reject v2 dependency metadata even when JSON null or a
		// case-insensitive alias would disappear during unmarshalling.
		if fields, ok := value.(al.Inputs); ok {
			for key := range fields {
				if strings.EqualFold(key, "connectors") || strings.EqualFold(key, "config") {
					e = al.Reject(al.Version)
					break
				}
			}
		}
	}
	if e == nil {
		e = json.Unmarshal(b, &req)
	}
	if e == nil && req.Protocol != protocol {
		e = al.Reject(al.Version)
	}
	if e == nil {
		out, e = s.handle(r.Context(), req)
	}
	if e != nil {
		w.WriteHeader(422)
		if detail, ok := e.(*al.Error); ok {
			json.NewEncoder(w).Encode(detail)
		} else {
			json.NewEncoder(w).Encode(al.Inputs{"code": "invalid_input"})
		}
		return
	}
	json.NewEncoder(w).Encode(out)
}

func listen(path string) (net.Listener, error) {
	d, e := os.Lstat(filepath.Dir(path))
	if e != nil || !d.IsDir() || d.Mode().Perm()&0077 != 0 || !filepath.IsAbs(path) || d.Sys().(*syscall.Stat_t).Uid != uint32(os.Getuid()) {
		return nil, al.Reject(al.Denied)
	}
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		return nil, al.Reject(al.Conflict)
	}
	l, e := net.Listen("unix", path)
	if e != nil {
		return nil, e
	}
	if e = os.Chmod(path, 0600); e != nil {
		l.Close()
		return nil, e
	}
	return l, nil
}

func main() {
	path := flag.String("socket", "", "absolute private socket")
	grants := flag.String("http-grants", "", "private directory of reviewed external grants")
	python := flag.String("browser-python", "", "absolute trusted Python interpreter")
	driver := flag.String("browser-driver", "", "absolute trusted standalone browser adapter")
	initLedger := flag.Bool("init-http-ledger", false, "initialize a new private grants directory and journal, then exit")
	flag.Parse()
	if *initLedger {
		if *path != "" || initializeHTTP(*grants) != nil {
			fmt.Fprintln(os.Stderr, "cannot initialize private HTTP journal")
			os.Exit(1)
		}
		return
	}
	l, e := listen(*path)
	if e != nil {
		fmt.Fprintln(os.Stderr, "private socket unavailable")
		os.Exit(1)
	}
	defer l.Close()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	handler := newService()
	if *grants != "" {
		handler.httpHost = newHTTPHost(*grants, nil)
		defer handler.httpHost.pool.Close()
		if *python != "" && *driver != "" {
			program, err := webdata.LoadBrowserProgram(*python, *driver)
			if err != nil {
				fmt.Fprintln(os.Stderr, "browser adapter unavailable")
			} else {
				handler.httpHost.browser = program
			}
		}
	}
	srv := http.Server{Handler: handler, ReadTimeout: 5 * time.Second, WriteTimeout: 15 * time.Second, IdleTimeout: 15 * time.Second, MaxHeaderBytes: 8192}
	go func() { <-ctx.Done(); _ = srv.Close() }()
	if e = srv.Serve(l); e != nil && e != http.ErrServerClosed {
		fmt.Fprintln(os.Stderr, "host stopped")
		os.Exit(1)
	}
}
