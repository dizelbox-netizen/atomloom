//go:build darwin || linux || freebsd

package projectdata

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func projectRoot(t *testing.T) string {
	t.Helper()
	p, e := filepath.EvalSymlinks(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	return p
}
func plan(t *testing.T, p *Project, key string) *al.Plan {
	t.Helper()
	r := &al.Registry{}
	if e := p.Register(r); e != nil {
		t.Fatal(e)
	}
	ps := ports[key]
	f := al.New("sample", ps)
	args := al.Args{}
	for k := range ps {
		args[k] = al.Ref("inputs." + k)
	}
	f.Outputs["result"] = f.Add("step", key, args)
	if _, e := al.Compile(r.Snapshot(), f); !al.Is(e, al.Denied) {
		t.Fatalf("effect not denied: %v", e)
	}
	out, e := (al.Compiler{Atoms: r.Snapshot(), Allow: map[al.Effect]bool{al.Read: true, al.Write: true}}).Compile(f)
	if e != nil {
		t.Fatal(e)
	}
	return out
}
func guard(t *testing.T, p *Project, key, name, operation string) *al.Guard {
	t.Helper()
	g, e := p.Guard(al.Identity{Host: "synthetic", Subject: "owner", Run: "run", Operation: operation}, []Permission{{key, name}})
	if e != nil {
		t.Fatal(e)
	}
	return g
}
func execute(t *testing.T, p *al.Plan, g *al.Guard, in al.Inputs) al.Inputs {
	t.Helper()
	r, e := p.Execute(t.Context(), in, al.Limits{Guard: g})
	if e != nil {
		t.Fatal(e)
	}
	return r["result"].(al.Inputs)
}
func TestActualProjectDataLifecycle(t *testing.T) {
	root := projectRoot(t)
	p, e := Open(root, true)
	if e != nil {
		t.Fatal(e)
	}
	defer func() { p.Close() }()
	if _, e = Open(root, false); !al.Is(e, al.Conflict) {
		t.Fatalf("exclusive process lock %v", e)
	}
	name := "observations.json"
	in := al.Inputs{"name": name, "format": "json", "content": `{"rows":[{"price":9223372036854775807}]}`}
	create := plan(t, p, CreateKey)
	if _, e = create.Execute(t.Context(), in, al.Limits{}); !al.Is(e, al.Denied) {
		t.Fatal("missing guard", e)
	}
	denied := guard(t, p, CreateKey, "other.json", "denied")
	if _, e = create.Execute(t.Context(), in, al.Limits{Guard: denied}); !al.Is(e, al.Denied) {
		t.Fatal("wrong name", e)
	}
	g := guard(t, p, CreateKey, name, "create")
	result := execute(t, create, g, in)
	m := result["meta"].(al.Inputs)
	if result["status"] != "stored" || m["revision"] != int64(1) || m["sha256"] != hash([]byte(in["content"].(string))) {
		t.Fatal(result)
	}
	if _, e = os.Stat(filepath.Join(root, "data", "state.json")); e != nil {
		t.Fatal(e)
	}
	if x := execute(t, create, g, in); x["status"] != "stored" || x["meta"].(al.Inputs)["revision"] != int64(1) {
		t.Fatal(x)
	}
	changed := al.Inputs{"name": name, "format": "text", "content": "must not overwrite"}
	if _, e = create.Execute(t.Context(), changed, al.Limits{Guard: g}); !al.Is(e, al.Conflict) {
		t.Fatal("same operation change", e)
	}
	if x := execute(t, create, guard(t, p, CreateKey, name, "dup"), changed); x["status"] != "exists" {
		t.Fatal(x)
	}
	replace := plan(t, p, ReplaceKey)
	cas := al.Inputs{"name": name, "format": "text", "content": "next\n", "prior_sha256": m["sha256"], "prior_revision": int64(1)}
	if x := execute(t, replace, guard(t, p, ReplaceKey, name, "cas"), cas); x["status"] != "stored" || x["meta"].(al.Inputs)["revision"] != int64(2) {
		t.Fatal(x)
	}
	if x := execute(t, replace, guard(t, p, ReplaceKey, name, "stale"), cas); x["status"] != "stale" {
		t.Fatal(x)
	}
	read := plan(t, p, ReadKey)
	if x := execute(t, read, guard(t, p, ReadKey, name, "read"), al.Inputs{"name": name}); x["content"] != "next\n" {
		t.Fatal(x)
	}
	stat := execute(t, plan(t, p, StatKey), guard(t, p, StatKey, name, "stat"), al.Inputs{"name": name})
	if _, ok := stat["content"]; ok {
		t.Fatal("stat leaked content")
	}
	list := execute(t, plan(t, p, ListKey), guard(t, p, ListKey, "", "list"), al.Inputs{})
	if len(list["objects"].([]any)) != 1 {
		t.Fatal(list)
	}
	oldID := p.ID()
	if e = p.Close(); e != nil {
		t.Fatal(e)
	}
	p, e = Open(root, false)
	if e != nil || p.ID() != oldID {
		t.Fatal(e)
	}
	// Reopened exact operation replay recovers old receipt without rewriting current object.
	if x := execute(t, plan(t, p, CreateKey), guard(t, p, CreateKey, name, "create"), in); x["meta"].(al.Inputs)["revision"] != int64(1) {
		t.Fatal(x)
	}
	if x := execute(t, plan(t, p, ReadKey), guard(t, p, ReadKey, name, "after"), al.Inputs{"name": name}); x["content"] != "next\n" || x["meta"].(al.Inputs)["revision"] != int64(2) {
		t.Fatal(x)
	}
}

type lostReply struct{ base al.Provider }

func (l lostReply) Apply(c context.Context, k string, in al.Inputs) (al.Receipt, error) {
	r, e := l.base.Apply(c, k, in)
	if e != nil {
		return r, e
	}
	return al.Receipt{}, errors.New("synthetic lost reply")
}
func (l lostReply) Lookup(c context.Context, k string) (al.Receipt, error) {
	return l.base.Lookup(c, k)
}
func TestProjectDataLostReplyAndConcurrentCAS(t *testing.T) {
	root := projectRoot(t)
	p, e := Open(root, true)
	if e != nil {
		t.Fatal(e)
	}
	defer func() { p.Close() }()
	key := "table.json"
	in := al.Inputs{"name": key, "format": "json", "content": "[1,2]"}
	g := guard(t, p, CreateKey, key, "lost")
	g.Providers[CreateKey] = lostReply{g.Providers[CreateKey]}
	c := plan(t, p, CreateKey)
	if _, e = c.Execute(t.Context(), in, al.Limits{Guard: g}); !al.Is(e, al.Unknown) {
		t.Fatal(e)
	}
	p.Close()
	p, e = Open(root, false)
	if e != nil {
		t.Fatal(e)
	}
	result := execute(t, plan(t, p, CreateKey), guard(t, p, CreateKey, key, "lost"), in)
	if result["status"] != "stored" {
		t.Fatal(result)
	}
	prior := result["meta"].(al.Inputs)
	pl := plan(t, p, ReplaceKey)
	results := make(chan string, 2)
	var wg sync.WaitGroup
	for _, s := range []string{"left", "right"} {
		g := guard(t, p, ReplaceKey, key, "cas-"+s)
		wg.Add(1)
		go func() {
			defer wg.Done()
			r, e := pl.Execute(t.Context(), al.Inputs{"name": key, "format": "text", "content": s, "prior_sha256": prior["sha256"], "prior_revision": int64(1)}, al.Limits{Guard: g})
			if e != nil {
				results <- e.Error()
				return
			}
			results <- r["result"].(al.Inputs)["status"].(string)
		}()
	}
	wg.Wait()
	close(results)
	statuses := map[string]int{}
	for s := range results {
		statuses[s]++
	}
	if statuses["stored"] != 1 || statuses["stale"] != 1 {
		t.Fatal(statuses)
	}
}
func TestProjectDataPathIsolationRegistryAndNoMutation(t *testing.T) {
	a, b := projectRoot(t), projectRoot(t)
	p, e := Open(a, true)
	if e != nil {
		t.Fatal(e)
	}
	defer p.Close()
	q, e := Open(b, true)
	if e != nil {
		t.Fatal(e)
	}
	defer q.Close()
	// A Guard from project B must not authorize even a Read callback bound to A.
	read := plan(t, p, ReadKey)
	if _, e = read.Execute(t.Context(), al.Inputs{"name": "x"}, al.Limits{Guard: guard(t, q, ReadKey, "x", "cross")}); !al.Is(e, al.Denied) {
		t.Fatal("cross-project read", e)
	}
	for _, name := range []string{"../outside", "a/b", "/tmp/x", "C:\\x", "CON", "con.txt", "a.", "a:ads", ".gitignore", "x\\y"} {
		if _, e = p.Guard(al.Identity{Host: "h", Subject: "s", Run: "r", Operation: "o"}, []Permission{{ReadKey, name}}); !al.Is(e, al.Denied) {
			t.Fatal(name, e)
		}
	}
	c := plan(t, p, CreateKey)
	g := guard(t, p, CreateKey, "x", "bad")
	for _, v := range []al.Inputs{{"name": "x", "format": "json", "content": "{\"a\":1,\"a\":2}"}, {"name": "x", "format": "text", "content": strings.Repeat("x", MaxContent+1)}} {
		if _, e = c.Execute(t.Context(), v, al.Limits{Guard: g}); !al.Is(e, al.Denied) {
			t.Fatal("invalid content", e)
		}
	}
	if x := execute(t, read, guard(t, p, ReadKey, "x", "missing"), al.Inputs{"name": "x"}); x["found"] != false {
		t.Fatal(x)
	}
	reg := &Registry{}
	if e = reg.Register("owner-a", "Lab A", p); e != nil {
		t.Fatal(e)
	}
	if e = reg.Register("owner-b", "Lab B", q); e != nil {
		t.Fatal(e)
	}
	if e = reg.Register("owner-b", "Collision", p); !al.Is(e, al.Conflict) {
		t.Fatal(e)
	}
	if _, e = reg.Inspect(t.Context(), "owner-b", p.ID()); !al.Is(e, al.Denied) {
		t.Fatal(e)
	}
	if x, e := reg.List(t.Context(), "owner-a"); e != nil || len(x) != 1 || x[0].(al.Inputs)["project_id"] != p.ID() {
		t.Fatal(x, e)
	}
	if x, e := reg.Inspect(t.Context(), "owner-a", p.ID()); e != nil || x["objects"] != int64(0) || x["bytes"] != int64(0) {
		t.Fatal(x, e)
	}
	external := projectRoot(t)
	link := filepath.Join(external, "data")
	if e = os.Symlink(filepath.Join(a, "data"), link); e != nil {
		t.Fatal(e)
	}
	if _, e = Open(external, true); !al.Is(e, al.Denied) {
		t.Fatal("symlink data", e)
	}
	unrelated := projectRoot(t)
	os.Mkdir(filepath.Join(unrelated, "data"), 0700)
	if _, e = Open(unrelated, true); e == nil {
		t.Fatal("adopted unrelated data")
	}
}

func TestProjectDataCopiedIdentityAndHistory(t *testing.T) {
	root := projectRoot(t)
	p, e := Open(root, true)
	if e != nil {
		t.Fatal(e)
	}
	defer p.Close()
	in := al.Inputs{"name": "report", "format": "text", "content": "private synthetic content"}
	execute(t, plan(t, p, CreateKey), guard(t, p, CreateKey, "report", "one"), in)
	reg := &Registry{}
	if e = reg.Register("owner", "Local Lab", p); e != nil {
		t.Fatal(e)
	}
	h, e := reg.History(t.Context(), "owner", p.ID(), 1)
	if e != nil || len(h) != 1 {
		t.Fatal(h, e)
	}
	row := h[0].(al.Inputs)
	if row["name"] != "report" || row["status"] != "stored" {
		t.Fatal(row)
	}
	if _, ok := row["content"]; ok {
		t.Fatal("history content leak")
	}
	if _, ok := row["input_sha256"]; ok {
		t.Fatal("history input digest leak")
	}
	if _, e = reg.History(t.Context(), "foreign", p.ID(), 1); !al.Is(e, al.Denied) {
		t.Fatal(e)
	}
	cloneRoot := projectRoot(t)
	data := filepath.Join(cloneRoot, "data")
	if e = os.Mkdir(data, 0700); e != nil {
		t.Fatal(e)
	}
	for _, n := range []string{"state.json", "store.lock"} {
		raw, e := os.ReadFile(filepath.Join(root, "data", n))
		if e != nil {
			t.Fatal(e)
		}
		if e = os.WriteFile(filepath.Join(data, n), raw, 0600); e != nil {
			t.Fatal(e)
		}
	}
	q, e := Open(cloneRoot, false)
	if e != nil {
		t.Fatal(e)
	}
	defer q.Close()
	if q.ID() != p.ID() || q.mount == p.mount {
		t.Fatal("copy identity")
	}
	if e = reg.Register("owner", "Clone", q); !al.Is(e, al.Conflict) {
		t.Fatal(e)
	}
	if _, e = plan(t, p, ReadKey).Execute(t.Context(), al.Inputs{"name": "report"}, al.Limits{Guard: guard(t, q, ReadKey, "report", "cross-copy")}); !al.Is(e, al.Denied) {
		t.Fatal("cross copy", e)
	}
	// A path replacement before the Guard transaction cannot mutate the replacement.
	c := plan(t, p, CreateKey)
	g := guard(t, p, CreateKey, "another", "new")
	if e = os.Rename(filepath.Join(root, "data"), filepath.Join(root, "retired")); e != nil {
		t.Fatal(e)
	}
	if e = os.Mkdir(filepath.Join(root, "data"), 0700); e != nil {
		t.Fatal(e)
	}
	if _, e = c.Execute(t.Context(), al.Inputs{"name": "another", "format": "text", "content": "not written"}, al.Limits{Guard: g}); !al.Is(e, al.Denied) {
		t.Fatal("replaced path", e)
	}
	dir, e := os.ReadDir(filepath.Join(root, "data"))
	if e != nil || len(dir) != 0 {
		t.Fatal("replacement mutated", dir, e)
	}
}

func TestProjectDataV2StrictJSONAndTrustChain(t *testing.T) {
	root := projectRoot(t)
	p, e := Open(root, true)
	if e != nil {
		t.Fatal(e)
	}
	defer p.Close()
	c := plan(t, p, CreateKey)
	g := guard(t, p, CreateKey, "json", "bad-json")
	var before uint64
	if e = p.db.View(func(s al.State) error { before = s.Revision; return nil }); e != nil {
		t.Fatal(e)
	}
	for _, raw := range []string{`{"x":"\ud800"}`, `{"x":"\udc00"}`, `{"x":"\ud800\u0041"}`, `{"\ud800":1}`, `{"x":"\ud800\\udc00"}`} {
		in := al.Inputs{"name": "json", "format": "json", "content": raw}
		if _, e = c.Execute(t.Context(), in, al.Limits{Guard: g}); !al.Is(e, al.Denied) {
			t.Fatal("malformed scalar", raw, e)
		}
	}
	if e = p.db.View(func(s al.State) error {
		if len(s.Intents) != 0 || s.Revision != before {
			return al.Reject(al.Conflict)
		}
		return nil
	}); e != nil {
		t.Fatal("malformed persisted intent", e)
	}
	for i, raw := range []string{`{"x":"\ud83d\ude00"}`, `{"x":"\ufffd"}`, `{"x":"�"}`, `{"x":"\\ud800"}`} {
		name := fmt.Sprintf("ok%d", i)
		in := al.Inputs{"name": name, "format": "json", "content": raw}
		if x := execute(t, c, guard(t, p, CreateKey, name, "unicode-"+name), in); x["status"] != "stored" {
			t.Fatal(x)
		}
		if x := execute(t, plan(t, p, ReadKey), guard(t, p, ReadKey, name, "read-"+name), al.Inputs{"name": name}); x["content"] != raw {
			t.Fatal("bytes changed", x)
		}
	}
	outer := projectRoot(t)
	w := filepath.Join(outer, "writable")
	if e = os.Mkdir(w, 0700); e != nil {
		t.Fatal(e)
	}
	if e = os.Chmod(w, 0777); e != nil {
		t.Fatal(e)
	}
	child := filepath.Join(w, "project")
	if e = os.Mkdir(child, 0700); e != nil {
		t.Fatal(e)
	}
	if _, e = Open(child, true); !al.Is(e, al.Denied) {
		t.Fatal("foreign writable ancestor", e)
	}
	if _, e = os.Lstat(filepath.Join(child, "data")); !os.IsNotExist(e) {
		t.Fatal("refusal created data", e)
	}
	if _, e = Open(w, true); !al.Is(e, al.Denied) {
		t.Fatal("writable project root", e)
	}
}
func TestProjectDataV2IntentQuotaAndKnownReplay(t *testing.T) {
	root := projectRoot(t)
	p, e := Open(root, true)
	if e != nil {
		t.Fatal(e)
	}
	defer p.Close()
	c := plan(t, p, CreateKey)
	in := al.Inputs{"name": "known", "format": "text", "content": "saved"}
	g := guard(t, p, CreateKey, "known", "known")
	execute(t, c, g, in)
	lostIn := al.Inputs{"name": "lost", "format": "text", "content": "stored before reply"}
	lost := guard(t, p, CreateKey, "lost", "lost")
	lost.Providers[CreateKey] = lostReply{lost.Providers[CreateKey]}
	if _, e = c.Execute(t.Context(), lostIn, al.Limits{Guard: lost}); !al.Is(e, al.Unknown) {
		t.Fatal(e)
	}
	// Synthetic direct fixture of already reserved failed actions. No actual
	// external action or provider dispatch. The normal Guard handles new attempts.
	if e = p.db.Update(func(s *al.State) error {
		for i := 0; len(s.Intents) < MaxIntents; i++ {
			k := fmt.Sprintf("%064x", i)
			s.Intents[k] = al.Intent{RequestID: k, Decision: "allow", Status: "intent"}
		}
		return nil
	}); e != nil {
		t.Fatal(e)
	}
	var revision uint64
	if e = p.db.View(func(s al.State) error { revision = s.Revision; return nil }); e != nil {
		t.Fatal(e)
	}
	fresh := guard(t, p, CreateKey, "fresh", "fresh")
	if _, e = c.Execute(t.Context(), al.Inputs{"name": "fresh", "format": "text", "content": "not created"}, al.Limits{Guard: fresh}); !al.Is(e, al.Limit) {
		t.Fatal("fresh at quota", e)
	}
	if e = p.db.View(func(s al.State) error {
		if s.Revision != revision || len(s.Intents) != MaxIntents {
			return al.Reject(al.Conflict)
		}
		if _, ok := s.Data[objectPrefix+"fresh"]; ok {
			return al.Reject(al.Conflict)
		}
		return nil
	}); e != nil {
		t.Fatal("quota mutated state", e)
	}
	if x := execute(t, c, g, in); x["status"] != "stored" {
		t.Fatal(x)
	}
	reg := &Registry{}
	if e = reg.Register("owner", "Quota Lab", p); e != nil {
		t.Fatal(e)
	}
	meta, e := reg.Inspect(t.Context(), "owner", p.ID())
	if e != nil || meta["unknown_intents"] != int64(1) || meta["pending_intents"] != int64(MaxIntents-2) || meta["confirmed_intents"] != int64(1) {
		t.Fatal(meta, e)
	}
	if x := execute(t, c, guard(t, p, CreateKey, "lost", "lost"), lostIn); x["status"] != "stored" {
		t.Fatal(x)
	}
	meta, e = reg.Inspect(t.Context(), "owner", p.ID())
	if e != nil || meta["unknown_intents"] != int64(0) || meta["confirmed_intents"] != int64(2) || meta["intents"] != int64(MaxIntents) {
		t.Fatal(meta, e)
	}
}

func TestProjectDataV3SameDirectoryForeignState(t *testing.T) {
	a, e := Open(projectRoot(t), true)
	if e != nil {
		t.Fatal(e)
	}
	defer a.Close()
	b, e := Open(projectRoot(t), true)
	if e != nil {
		t.Fatal(e)
	}
	defer b.Close()
	if a.ID() == b.ID() {
		t.Fatal("distinct identity")
	}
	req := al.Inputs{"name": "same", "format": "text", "content": "own"}
	pa, ga := plan(t, a, CreateKey), guard(t, a, CreateKey, "same", "create-own")
	own := execute(t, pa, ga, req)
	rr := own["meta"].(al.Inputs)
	readPlan, readGuard := plan(t, a, ReadKey), guard(t, a, ReadKey, "same", "read-own")
	casPlan, casGuard := plan(t, a, ReplaceKey), guard(t, a, ReplaceKey, "same", "cas-own")
	reg := &Registry{}
	if e = reg.Register("owner", "Mine", a); e != nil {
		t.Fatal(e)
	}
	execute(t, plan(t, b, CreateKey), guard(t, b, CreateKey, "same", "foreign"), al.Inputs{"name": "same", "format": "text", "content": "foreign confidential synthetic"})
	var foreignKey string
	if e = b.db.View(func(s al.State) error {
		for k := range s.Intents {
			foreignKey = k
		}
		return nil
	}); e != nil || !pinPattern.MatchString(foreignKey) {
		t.Fatal(e)
	}
	foreign, e := os.ReadFile(filepath.Join(b.data, "state.json"))
	if e != nil {
		t.Fatal(e)
	}
	file := filepath.Join(a.data, "state.json")
	// Simulate an accidental valid store-state replacement, not a hostile race.
	if e = os.WriteFile(file, foreign, 0600); e != nil {
		t.Fatal(e)
	}
	if e = a.check(); e != nil {
		t.Fatal("directory identity changed", e)
	}
	denied := func(v any, e error) {
		t.Helper()
		if v != nil || !al.Is(e, al.Conflict) {
			t.Fatalf("foreign state admitted: %v %v", v, e)
		}
	}
	for _, key := range []string{ReadKey, StatKey, ListKey} {
		denied(a.read(t.Context(), key, al.Inputs{"name": "same"}))
	}
	if x, e := reg.Inspect(t.Context(), "owner", a.ID()); x != nil || !al.Is(e, al.Conflict) {
		t.Fatal(x, e)
	}
	if x, e := reg.History(t.Context(), "owner", a.ID(), 8); x != nil || !al.Is(e, al.Conflict) {
		t.Fatal(x, e)
	}
	if _, e = readPlan.Execute(t.Context(), al.Inputs{"name": "same"}, al.Limits{Guard: readGuard}); e == nil {
		t.Fatal("compiled read admitted")
	}
	cas := al.Inputs{"name": "same", "format": "text", "content": "must not write", "prior_revision": rr["revision"], "prior_sha256": rr["sha256"]}
	if _, e = casPlan.Execute(t.Context(), cas, al.Limits{Guard: casGuard}); e == nil {
		t.Fatal("compiled CAS admitted")
	}
	for _, op := range []string{CreateKey, ReplaceKey} {
		x, e := (provider{a, op}).Lookup(t.Context(), foreignKey)
		if x.Confirmed || x.Value != nil || !al.Is(e, al.Conflict) {
			t.Fatal("lookup", x, e)
		}
		in := req
		if op == ReplaceKey {
			in = cas
		}
		x, e = (provider{a, op}).Apply(t.Context(), foreignKey, in)
		if x.Confirmed || x.Value != nil || !al.Is(e, al.Conflict) {
			t.Fatal("apply", x, e)
		}
	}
	checked := checkedStore{a}
	if e = checked.View(func(al.State) error { t.Fatal("foreign View callback"); return nil }); !al.Is(e, al.Conflict) {
		t.Fatal(e)
	}
	if e = checked.Update(func(*al.State) error { t.Fatal("foreign Update callback"); return nil }); !al.Is(e, al.Conflict) {
		t.Fatal(e)
	}
	got, e := os.ReadFile(file)
	if e != nil || !bytes.Equal(got, foreign) {
		t.Fatal("foreign bytes mutated", e)
	}
	if p, e := Open(a.root, false); p != nil || !al.Is(e, al.Conflict) {
		t.Fatal("lock/recreate", e)
	}
}
