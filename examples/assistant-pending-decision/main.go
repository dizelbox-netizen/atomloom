// Command assistant-pending-decision demonstrates a detached, read-only
// synthetic pending decision. No mode can approve or apply an action.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/process"
)

const (
	mode     = "synthetic_pending_demo"
	atomName = "fixture.mark_fixture"
	atomKey  = atomName + "@1.0.0"
	runID    = "pending-fixture"
	stepID   = "mark"
)

type clock struct{}

func (clock) Now() time.Time                             { return time.Unix(100, 0).UTC() }
func (clock) Sleep(context.Context, time.Duration) error { return al.Reject(al.Denied) }

type observer struct{ apply, lookup int }

func (p *observer) Apply(context.Context, string, al.Inputs) (al.Receipt, error) {
	p.apply++
	return al.Receipt{}, al.Reject(al.Denied)
}
func (p *observer) Lookup(context.Context, string) (al.Receipt, error) {
	p.lookup++
	return al.Receipt{}, al.Reject(al.Denied)
}

type pendingView struct {
	Mode     string `json:"mode"`
	Status   string `json:"status"`
	Request  string `json:"request_id"`
	Run      string `json:"run_id"`
	Plan     string `json:"plan_sha256"`
	Revision uint64 `json:"revision"`
	Step     string `json:"step"`
	Action   string `json:"action"`
}

func observe(ctx context.Context, makePending bool) (any, error) {
	const hidden = "synthetic-private-fixture-marker"
	reg := new(al.Registry)
	directCalls := 0
	if err := reg.Register(al.Func{Descriptor: al.Spec{Name: atomName, Version: "1.0.0", Effect: al.Write,
		Capabilities: []string{atomName}, Inputs: al.Ports{"label": al.String}, Output: al.Bool},
		Apply: func(context.Context, al.Inputs) (any, error) {
			directCalls++
			return nil, al.Reject(al.Denied)
		},
	}); err != nil {
		return nil, err
	}
	f := al.New("fixture-pending-decision", al.Ports{"label": al.String})
	f.Outputs["marked"] = f.Add(stepID, atomKey, al.Args{"label": al.Ref("inputs.label")})
	if _, err := al.Compile(reg.Snapshot(), f); !al.Is(err, al.Denied) {
		return nil, errors.New("default compile policy changed")
	}
	p, err := (al.Compiler{Atoms: reg.Snapshot(), Allow: map[al.Effect]bool{al.Write: true}}).Compile(f)
	if err != nil {
		return nil, err
	}

	db := &al.Memory{}
	trap := new(observer)
	h := process.Host{DB: db, Clock: clock{}}
	r, err := h.Start(runID, p, 1, 1)
	if err != nil {
		return nil, err
	}
	var observed al.Event
	var bound al.Request
	notifications := 0
	g := al.Guard{
		Identity: al.Identity{Subject: "synthetic-owner", Host: "synthetic-host", Operation: "fixed-mark"},
		Store:    db, Providers: map[string]al.Provider{atomKey: trap},
		Describe: func(al.Spec, al.Inputs) (al.Terms, error) { return al.Terms{Resource: "fixture", Revision: "1"}, nil },
		Policy: func(_ context.Context, q al.Request) al.Decision {
			if !makePending || q.Subject != "synthetic-owner" || q.Host != "synthetic-host" ||
				q.Run != runID || q.Atom != atomKey || q.Plan != p.Hash() {
				return al.Deny
			}
			bound = q
			return al.Ask
		},
		Notify: func(event al.Event) {
			notifications++
			observed = event
		},
	}
	r, err = h.Tick(ctx, runID, r.Revision, p, func(context.Context, int, string) (al.Inputs, string, error) {
		return al.Inputs{"label": hidden}, "local-fixture", nil
	}, al.Limits{Guard: &g, Timeout: time.Second})
	if err != nil {
		return nil, err
	}
	if directCalls != 0 || trap.apply != 0 || trap.lookup != 0 || len(r.Results) != 0 || r.Offset != 0 || r.Revision != 3 {
		return nil, errors.New("fixture unexpectedly executed or advanced")
	}
	if err := db.View(func(s al.State) error {
		if len(s.Grants) != 0 || len(s.Intents) != 0 || len(s.Spent) != 0 {
			return errors.New("fixture created authority or an effect intent")
		}
		_, waiting := s.Data["ask/"+bound.ID()]
		if waiting != makePending {
			return errors.New("pending record did not match fixture mode")
		}
		return nil
	}); err != nil {
		return nil, err
	}
	if !makePending {
		if r.Status != process.Rejected || r.Error != al.Denied || notifications != 0 {
			return nil, errors.New("default deny changed")
		}
		return al.Inputs{"mode": mode, "status": "denied", "code": string(al.Denied)}, nil
	}
	if r.Status != process.Approval || r.Error != al.Pending || notifications != 1 ||
		observed.State != "waiting" || observed.Action != atomKey || observed.RequestID != bound.ID() || bound.Path != stepID+".main" {
		return nil, errors.New("pending event did not match the exact reviewed step")
	}
	return pendingView{mode, "action_required", observed.RequestID, r.ID, r.Hash, r.Revision, stepID, observed.Action}, nil
}

func main() {
	if len(os.Args) != 1 && (len(os.Args) != 2 || os.Args[1] != "show-pending") {
		fmt.Fprintln(os.Stderr, `{"code":"invalid_input"}`)
		os.Exit(1)
	}
	reply, err := observe(context.Background(), len(os.Args) == 2)
	if err != nil {
		fmt.Fprintln(os.Stderr, `{"code":"fixture_failed"}`)
		os.Exit(1)
	}
	if json.NewEncoder(os.Stdout).Encode(reply) != nil {
		os.Exit(1)
	}
}
