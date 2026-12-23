// Package serviceartifact prepares and checks a path-free, pure foreground
// service package. No public function starts a formula or opens a Store.
package serviceartifact

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/internal/workspacejob"
	"github.com/dizelbox-netizen/atomloom/jobs"
	"github.com/dizelbox-netizen/atomloom/textdsl"
	"github.com/dizelbox-netizen/atomloom/workerqueue"
)

const (
	MaxWorkspaceBytes = 384 << 10
	MaxObjectBytes    = 128 << 10
	MaxPackageBytes   = 768 << 10
	format            = "atomloom.watch-worker-service"
)

// QueueConfig is the identical fixed stock local queue policy used by the CLI.
func QueueConfig() workerqueue.Config {
	return workerqueue.Config{Nodes: []string{"local-a", "local-b"}, Lease: 20 * time.Second, RetryDelay: time.Second}
}

type Review struct {
	Workspace    string
	WorkspaceSHA string
	PlanSHA      string
}
type Settings struct {
	EverySeconds   int64  `json:"every_seconds"`
	MaxSlots       int64  `json:"max_slots"`
	WorkerAttempts int64  `json:"worker_attempts"`
	Node           string `json:"node"`
}
type Contract struct {
	WorkspaceSHA string   `json:"workspace_sha256"`
	PlanSHA      string   `json:"plan_sha256"`
	Inputs       al.Ports `json:"inputs"`
	Outputs      al.Ports `json:"outputs"`
}
type Report struct {
	PackageSHA string   `json:"package_sha256"`
	Schedule   Contract `json:"schedule"`
	Worker     Contract `json:"worker"`
	Settings   Settings `json:"settings"`
}
type Checked struct {
	Schedule   *al.Plan
	Spec       jobs.Spec
	Worker     []byte
	WorkerPlan string
	Settings   Settings
	Report     Report
}

func Digest(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }
func pin(s string) bool {
	if len(s) != 64 {
		return false
	}
	b, e := hex.DecodeString(s)
	return e == nil && hex.EncodeToString(b) == s
}
func safe(e error) error { return al.Reject(al.CodeOf(e)) }
func object(text string) (al.Inputs, error) {
	if len(text) > MaxObjectBytes {
		return nil, al.Reject(al.Limit)
	}
	if !scalarStrings(text, false) {
		return nil, al.Reject(al.Invalid)
	}
	v, e := al.Decode([]byte(text))
	if e != nil {
		return nil, safe(e)
	}
	o, ok := v.(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	return o, nil
}
func validSettings(s Settings) bool {
	return s.EverySeconds >= 1 && s.EverySeconds <= 30*24*3600 && s.MaxSlots >= 1 && s.MaxSlots <= 32 && s.WorkerAttempts >= 1 && s.WorkerAttempts <= 16 && (s.Node == "local-a" || s.Node == "local-b")
}

// compile canonicalizes a full authored portable document, including all
// definitions, and checks the exact pinned semantic plan. No sample executes.
func compile(atoms al.Snapshot, source, pinSHA string) (*al.Plan, al.Inputs, error) {
	if !pin(pinSHA) || len(source) == 0 {
		return nil, nil, al.Reject(al.Invalid)
	}
	if len(source) > 256<<10 {
		return nil, nil, al.Reject(al.Limit)
	}
	c := al.Compiler{Atoms: atoms}
	raw := []byte(source)
	if !scalarStrings(source, textdsl.IsTextDocument(raw)) {
		return nil, nil, al.Reject(al.Invalid)
	}
	p, e := textdsl.CompileWorkflowDocument(raw, c)
	if e != nil {
		return nil, nil, safe(e)
	}
	if p.Hash() != pinSHA {
		return nil, nil, al.Reject(al.Conflict)
	}
	if e = p.RequirePure(); e != nil {
		return nil, nil, safe(e)
	}
	doc := p.Canonical()
	if textdsl.IsBundle(raw) {
		b, e := textdsl.ParseBundle(raw)
		if e != nil {
			return nil, nil, safe(e)
		}
		doc, e = json.Marshal(b.JSONDocument(p))
		if e != nil {
			return nil, nil, al.Reject(al.Invalid)
		}
	} else if b, ok, e := textdsl.ParseBundleDocumentJSON(raw); e != nil {
		return nil, nil, safe(e)
	} else if ok {
		doc, e = json.Marshal(b.JSONDocument(p))
		if e != nil {
			return nil, nil, al.Reject(al.Invalid)
		}
	}
	if len(doc) > 256<<10 {
		return nil, nil, al.Reject(al.Limit)
	}
	v, e := al.Decode(doc)
	if e != nil {
		return nil, nil, safe(e)
	}
	obj, ok := v.(al.Inputs)
	if !ok {
		return nil, nil, al.Reject(al.Invalid)
	}
	return p, obj, nil
}
func prepare(ctx context.Context, atoms al.Snapshot, r Review) (al.Inputs, error) {
	if !pin(r.WorkspaceSHA) || !pin(r.PlanSHA) {
		return nil, al.Reject(al.Invalid)
	}
	if len(r.Workspace) > MaxWorkspaceBytes {
		return nil, al.Reject(al.Limit)
	}
	if !scalarStrings(r.Workspace, false) {
		return nil, al.Reject(al.Invalid)
	}
	source, sample, e := workspacejob.DecodeWorkspace([]byte(r.Workspace), r.WorkspaceSHA)
	if e != nil {
		return nil, safe(e)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	p, doc, e := compile(atoms, source, r.PlanSHA)
	if e != nil {
		return nil, e
	}
	// A workspace must have a valid sample contract; values are discarded and
	// not executed. The explicitly edited initial/config supply actual bindings.
	if !scalarStrings(sample, false) {
		return nil, al.Reject(al.Invalid)
	}
	in, e := workspacejob.DecodeInputs(sample)
	if e != nil {
		return nil, safe(e)
	}
	if e = p.ValidateInputs(in); e != nil {
		return nil, safe(e)
	}
	return al.Inputs{"workspace_sha256": r.WorkspaceSHA, "plan_sha256": r.PlanSHA, "formula": doc}, nil
}

// Build independently verifies both exact original Workspace byte pins. It
// returns a private canonical package and compile-only contract report.
func Build(ctx context.Context, atoms al.Snapshot, schedule, worker Review, initial, config string, settings Settings) ([]byte, Report, error) {
	if ctx.Err() != nil {
		return nil, Report{}, al.Reject(al.Canceled)
	}
	if !validSettings(settings) {
		return nil, Report{}, al.Reject(al.Invalid)
	}
	i, e := object(initial)
	if e != nil {
		return nil, Report{}, e
	}
	c, e := object(config)
	if e != nil {
		return nil, Report{}, e
	}
	a, e := prepare(ctx, atoms, schedule)
	if e != nil {
		return nil, Report{}, e
	}
	b, e := prepare(ctx, atoms, worker)
	if e != nil {
		return nil, Report{}, e
	}
	// Canonical lexically ordered object keys; no user-chosen paths or samples.
	m := al.Inputs{"format": format, "version": int64(1), "schedule": a, "worker": b, "initial": i, "config": c,
		"settings": al.Inputs{"every_seconds": settings.EverySeconds, "max_slots": settings.MaxSlots, "worker_attempts": settings.WorkerAttempts, "node": settings.Node}}
	raw, e := json.Marshal(m)
	if e != nil {
		return nil, Report{}, al.Reject(al.Invalid)
	}
	raw = append(raw, '\n')
	checked, e := Check(ctx, atoms, raw, Digest(raw))
	if e != nil {
		return nil, Report{}, e
	}
	return raw, checked.Report, nil
}

// Check validates the exact caller-pinned canonical package, then repeats pure
// schedule/Worker route admission entirely in memory. Returned data is trusted
// only for the same exact package, not an approval or provenance assertion.
func Check(ctx context.Context, atoms al.Snapshot, raw []byte, expected string) (Checked, error) {
	var empty Checked
	bad := func() (Checked, error) { return empty, al.Reject(al.Invalid) }
	if ctx.Err() != nil {
		return empty, al.Reject(al.Canceled)
	}
	if len(raw) > MaxPackageBytes {
		return empty, al.Reject(al.Limit)
	}
	if !pin(expected) {
		return bad()
	}
	if Digest(raw) != expected {
		return empty, al.Reject(al.Conflict)
	}
	if !scalarStrings(string(raw), false) {
		return bad()
	}
	v, e := al.Decode(raw)
	if e != nil {
		return empty, safe(e)
	}
	m, ok := v.(al.Inputs)
	if !ok || len(m) != 7 || m["format"] != format || m["version"] != int64(1) {
		return bad()
	}
	canonical, e := json.Marshal(m)
	if e != nil || !bytes.Equal(raw, append(canonical, '\n')) {
		return bad()
	}
	cfg, ok := m["settings"].(al.Inputs)
	if !ok || len(cfg) != 4 {
		return bad()
	}
	ev, a := cfg["every_seconds"].(int64)
	t, b := cfg["max_slots"].(int64)
	n, c := cfg["worker_attempts"].(int64)
	node, d := cfg["node"].(string)
	settings := Settings{ev, t, n, node}
	if !a || !b || !c || !d || !validSettings(settings) {
		return bad()
	}
	i, a := m["initial"].(al.Inputs)
	co, b := m["config"].(al.Inputs)
	if !a || !b {
		return bad()
	}
	bind := func(key string) (*al.Plan, []byte, Contract, error) {
		x, ok := m[key].(al.Inputs)
		invalid := func() (*al.Plan, []byte, Contract, error) { return nil, nil, Contract{}, al.Reject(al.Invalid) }
		if !ok || len(x) != 3 {
			return invalid()
		}
		ws, a := x["workspace_sha256"].(string)
		ps, b := x["plan_sha256"].(string)
		f, c := x["formula"].(al.Inputs)
		if !a || !b || !c || !pin(ws) || !pin(ps) {
			return invalid()
		}
		doc, e := json.Marshal(f)
		if e != nil {
			return invalid()
		}
		p, canon, e := compile(atoms, string(doc), ps)
		if e != nil {
			return nil, nil, Contract{}, e
		}
		cwire, e := json.Marshal(canon)
		if e != nil || !bytes.Equal(cwire, doc) {
			return invalid()
		}
		return p, doc, Contract{ws, ps, p.Inputs(), p.Outputs()}, nil
	}
	p, _, sc, e := bind("schedule")
	if e != nil {
		return empty, e
	}
	_, worker, wc, e := bind("worker")
	if e != nil {
		return empty, e
	}
	spec := jobs.Spec{ID: p.FormulaName(), Every: time.Duration(ev) * time.Second, Initial: i, Config: co}
	// Reuse exactly the native route contract (pure, schedule state/result,
	// queue worker document/plan pins and attempts) without computing a slot.
	if _, e = jobs.NewQueuedCompiled(&al.Memory{}, p, spec, atoms, QueueConfig(), worker, wc.PlanSHA, int(n)); e != nil {
		return empty, safe(e)
	}
	if ctx.Err() != nil {
		return empty, al.Reject(al.Canceled)
	}
	return Checked{p, spec, worker, wc.PlanSHA, settings, Report{expected, sc, wc, settings}}, nil
}
