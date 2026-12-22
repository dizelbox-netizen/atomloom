package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/webdata"
)

func TestActionSequenceCommands(t *testing.T) {
	root := "../../examples/action-sequence/"
	file, observations := root+"sequence.json", root+"replies.json"
	value, err := command(t.Context(), []string{"action-sequence-plan", file})
	if err != nil {
		t.Fatal(err)
	}
	p := value.(webdata.ActionSequencePlan)
	if len(p.Stages) != 2 || p.Stages[1].Bind["confirmed"].Stage != "finish" {
		t.Fatal("wrong plan")
	}
	raw, err := os.ReadFile(observations)
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		key, word      string
		replace        any
		stop, delivery string
	}{
		{"finish", "check", true, "", "simulated"},
		{"finish", "check", false, "finish", ""},
		{"record", "before", "done", "", "skipped"},
		{"record", "after", "pending", "record", "simulated"},
	}
	for _, tc := range cases {
		v, err := al.Decode(raw)
		if err != nil {
			t.Fatal(err)
		}
		v.(al.Inputs)["stages"].(al.Inputs)[tc.key].(al.Inputs)[tc.word] = tc.replace
		data, _ := json.Marshal(v)
		path := filepath.Join(t.TempDir(), "observations.json")
		if err = os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		got, err := command(t.Context(), []string{"replay-action-sequence", file, "--replay", path})
		if err != nil {
			t.Fatal(err)
		}
		r := got.(webdata.ActionSequenceResult)
		if r.Scope != p.Scope || r.Mode != "replay" || r.Verified != (tc.stop == "") || r.StoppedAt != tc.stop ||
			tc.stop == "finish" && len(r.Stages) != 1 || tc.stop != "finish" && (len(r.Stages) != 2 || r.Stages[1].Delivery != tc.delivery) {
			t.Fatal(r)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := command(ctx, []string{"action-sequence-plan", file}); !al.Is(err, al.Canceled) {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"action-sequence-plan"}, {"action-sequence-plan", "-"}, {"action-sequence-plan", file, "--store", "sensitive"},
		{"replay-action-sequence", file}, {"replay-action-sequence", file, "--live", "sensitive"},
		{"replay-action-sequence", file, "--replay", observations, "--driver", "sensitive"},
		{"replay-action-sequence", file, "--replay", file},
	} {
		var out, diagnostics bytes.Buffer
		if execute(t.Context(), args, &out, &diagnostics) == 0 || out.Len() != 0 || bytes.Contains(diagnostics.Bytes(), []byte("sensitive")) || !json.Valid(diagnostics.Bytes()) {
			t.Fatal(args[0])
		}
	}
}
