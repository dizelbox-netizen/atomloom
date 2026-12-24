package main

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
	"os"
	"path/filepath"
	"testing"
)

func TestEventWorkerCLIClosedFlagsAndStrictSpec(t *testing.T) {
	pin := "0000000000000000000000000000000000000000000000000000000000000000"
	common := []string{"--event-document", "event.json", "--worker-document", "worker.json", "--route-spec", "spec.json", "--expect-route-spec", pin}
	if _, e := eventWorkerCLIFlags(append([]string{"event-worker-review"}, common...)); e != nil {
		t.Fatal(e)
	}
	for _, bad := range [][]string{
		append(append([]string{"event-worker-review"}, common...), "--store", "private"),
		append(append([]string{"event-worker-review"}, common[:6]...), "--worker-document", "duplicate"),
		append(append([]string{"event-worker-review"}, common[:6]...), "--expect-route-spec", "bad"),
	} {
		if _, e := eventWorkerCLIFlags(bad); al.CodeOf(e) != al.Invalid {
			t.Fatal(bad, e)
		}
	}
	d := t.TempDir()
	path := filepath.Join(d, "spec.json")
	// Raw independent pin is valid but closed shape/duplicate must still refuse,
	// before touching either non-existent formula document or a user store.
	for _, s := range []string{
		`{"schema":1,"schema":1,"queue_profile":"local-v1","attempts":1,"event_sha256":"x","event_plan_sha256":"x","worker_sha256":"x","worker_plan_sha256":"x"}`,
		`{"schema":1,"queue_profile":"local-v1","attempts":17,"event_sha256":"x","event_plan_sha256":"x","worker_sha256":"x","worker_plan_sha256":"x"}`,
		`{"schema":1,"queue_profile":"custom","attempts":1,"event_sha256":"x","event_plan_sha256":"x","worker_sha256":"x","worker_plan_sha256":"x"}`,
	} {
		if e := os.WriteFile(path, []byte(s), 0600); e != nil {
			t.Fatal(e)
		}
		opts := map[string]string{"--route-spec": path, "--expect-route-spec": eventWorkerCLIDigest([]byte(s)), "--event-document": filepath.Join(d, "missing-event"), "--worker-document": filepath.Join(d, "missing-worker")}
		if _, e := eventWorkerCLIProfileRead(opts); al.CodeOf(e) != al.Invalid {
			t.Fatal(s, e)
		}
		opts["--expect-route-spec"] = pin
		if _, e := eventWorkerCLIProfileRead(opts); al.CodeOf(e) != al.Conflict {
			t.Fatal("raw spec pin", e)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, e := eventWorkerRouteCLI(ctx, std.Registry().Snapshot(), nil, nil); al.CodeOf(e) != al.Canceled {
		t.Fatal(e)
	}
}
