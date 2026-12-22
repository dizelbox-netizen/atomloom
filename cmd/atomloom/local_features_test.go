package main

import (
	"context"
	"runtime"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestLocalFeatures(t *testing.T) {
	value, e := command(context.Background(), []string{"local-features"})
	if e != nil {
		t.Fatal(e)
	}
	report := value.(localFeatureReport)
	if report.Schema != 1 || report.OS != runtime.GOOS || report.Arch != runtime.GOARCH ||
		len(report.Compiled) != 7 || !report.Compiled["pure_protocol"] || !report.Compiled["local_hub"] {
		t.Fatalf("invalid build report %+v", report)
	}
	durable := runtime.GOOS == "darwin" || runtime.GOOS == "linux" || runtime.GOOS == "freebsd" ||
		runtime.GOOS == "ios" || runtime.GOOS == "android"
	for _, key := range []string{"local_event", "local_watch", "local_queue", "local_checkpoint", "worker_tls_loopback"} {
		if report.Compiled[key] != durable {
			t.Fatalf("%s: amount %+v", key, report)
		}
	}
	if _, e := command(context.Background(), []string{"local-features", "--enable"}); !al.Is(e, al.Invalid) {
		t.Fatal(e)
	}
}
