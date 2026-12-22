package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestAppReplayPreflightDoesNotDispatch(t *testing.T) {
	var calls atomic.Int64
	reg := new(al.Registry)
	err := reg.Register(al.Func{
		Descriptor: al.Spec{Name: "fixture.count", Version: "1.0.0", Inputs: al.Ports{}, Output: al.Int, Effect: al.Pure},
		Apply: func(context.Context, al.Inputs) (any, error) {
			calls.Add(1)
			return int64(17), nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, s := context.Background(), reg.Snapshot()
	root := t.TempDir()
	write := func(file, raw string) string {
		p := filepath.Join(root, file)
		if err := os.WriteFile(p, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	const raw = `{"schema":1,"name":"synthetic-app","operations":{"fixture.probe@1.0.0":{"schema":1,"name":"probe","inputs":{},"steps":[{"id":"compute","use":"fixture.count@1.0.0","with":{}}],"outputs":{"n":{"ref":"steps.compute"}}}},"routes":[{"method":"GET","path":"/count","use":"fixture.probe@1.0.0","format":"json","output":"n"}]}`
	manifest := write("app.json", raw)
	changed := write("changed.json", raw+" ")
	lock, err := appLockCommand(ctx, s, []string{"app-lock", manifest})
	if err != nil || calls.Load() != 0 {
		t.Fatalf("compile dispatched: calls=%d err=%v", calls.Load(), err)
	}
	data, err := json.Marshal(lock)
	if err != nil {
		t.Fatal(err)
	}
	lockPath := write("lock.json", string(data))
	const item = `{"method":"GET","target":"/count","input":null,"status":200,"format":"json","expected":17}`
	okSuite := write("ok.json", `{"schema":1,"cases":[`+item+`]}`)
	badSuite := write("bad.json", `{"schema":1,"cases":[`+item+`,{"method":"GET","target":"//not-local","input":null,"status":200,"format":"json","expected":17}]}`)
	for _, test := range []struct {
		app, suite string
		code       al.Code
	}{
		{manifest, badSuite, al.Invalid},
		{changed, okSuite, al.Conflict},
	} {
		got, err := appReplayCommand(ctx, s, []string{"replay-app", test.app, test.suite, "--lock", lockPath})
		if got != nil || !al.Is(err, test.code) || calls.Load() != 0 {
			t.Fatalf("invalid replay dispatched: calls=%d err=%v", calls.Load(), err)
		}
	}
	got, err := appReplayCommand(ctx, s, []string{"replay-app", manifest, okSuite, "--lock", lockPath})
	if err != nil || calls.Load() != 1 || got.(al.Inputs)["passed"] != true {
		t.Fatalf("valid replay failed: calls=%d err=%v report=%+v", calls.Load(), err, got)
	}
}
