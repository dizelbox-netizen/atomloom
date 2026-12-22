//go:build darwin || linux || freebsd

package process

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestPrefixCheckpointCrashBeforeParallelJoin(t *testing.T) {
	const checkpointed = 41
	ctx, stop := context.WithTimeout(t.Context(), 20*time.Second)
	defer stop()
	want, limits := branchReference(t)
	if dir := os.Getenv("ATOMLOOM_BRANCH_CRASH_DIR"); dir != "" {
		db, err := al.OpenFileStore(dir)
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		started := make(chan struct{})
		fixture := branchFixture{
			beforeFast: func(ctx context.Context) error {
				select {
				case <-started:
					return nil
				case <-ctx.Done():
					return al.Reject(al.Canceled)
				}
			},
			beforeSlow: func(ctx context.Context) error {
				close(started)
				<-ctx.Done()
				return al.Reject(al.Canceled)
			},
		}
		plan := fixture.plan(t)
		host := PrefixHost{DB: db}
		s, err := host.StartWithWorkers(ctx, "sample", plan, branchInput(), limits, 3)
		if err != nil {
			t.Fatal(err)
		}
		// Abrupt process death inside the callback, after FileStore fsync
		// and before the response or any top-level commit. No deferred Close.
		host.DB = afterPrefixWrite{db, func() error {
			if fixture.cached.Load() == 1 && fixture.parts.Load() == 2 && fixture.retried.Load() == 2 && fixture.slow.Load() == 1 {
				os.Exit(checkpointed)
			}
			return al.Reject(al.Failed)
		}}
		_, err = host.Advance(ctx, "sample", s.Revision, plan)
		t.Fatalf("missed crash: %v", err)
	}
	dir := filepath.Join(t.TempDir(), "private")
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestPrefixCheckpointCrashBeforeParallelJoin$")
	cmd.Env = []string{"ATOMLOOM_BRANCH_CRASH_DIR=" + dir}
	log, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != checkpointed {
		t.Fatalf("child: %v %s", err, log)
	}
	db, err := al.OpenExistingFileStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	host := PrefixHost{DB: db}
	r, err := host.get("sample")
	if err != nil || r.Status.Completed != 0 || r.Status.Revision != 1 || len(r.Pending) != 1 ||
		r.Pending["main"].Steps != 7 || r.Pending["main"].Retries != 1 || len(r.Result) != 0 {
		t.Fatalf("lost private branch or published half a join: %+v %v", r, err)
	}
	var resumed branchFixture
	done, err := host.Advance(ctx, "sample", r.Status.Revision, resumed.plan(t))
	if err != nil || !done.Done || done.Revision != 2 || resumed.cached.Load() != 0 || resumed.parts.Load() != 0 ||
		resumed.retried.Load() != 0 || resumed.slow.Load() != 1 {
		t.Fatal(done, err)
	}
	got, err := host.Result("sample")
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatal(got, err)
	}
	assertBranchAccounting(t, host, limits)
	t.Logf("crash after main, slow in flight; restart: main=0 slow=1, exact budget: steps=%d bytes=%d retries=%d", limits.Steps, limits.Bytes, limits.Retries)
}
