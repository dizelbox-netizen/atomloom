package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"regexp"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/process"
)

const (
	prefixWireProfile = "pure-prefix-v1"
	prefixWireVersion = 1
	prefixWireBytes   = 1 << 20
)

var (
	prefixWireRequestID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,95}$`)
	prefixWireHostID    = regexp.MustCompile(`^[A-Za-z0-9._-]{1,128}$`)
)

type prefixWireOptions struct {
	store, id, plan string
	revision        uint64
}

type prefixWireReply struct {
	Profile    string               `json:"profile"`
	Protocol   int                  `json:"protocol"`
	RequestID  string               `json:"request_id"`
	Status     string               `json:"status"`
	Checkpoint process.PrefixStatus `json:"checkpoint"`
	Outputs    *al.Inputs           `json:"outputs,omitempty"`
}

var prefixWireLimits = process.PrefixLimits{Steps: 1024, Bytes: 512 << 10, Retries: 1, TimeoutMS: 1000}

// prefixWireStore requires explicit provenance of a run from this profile.
// The marker is committed atomically alongside PrefixHost.Start by the same
// Store transaction. A generic checkpoint run can't opt into this profile.
// The underlying pure checkpoint keeps its existing public read-only status.
type prefixWireStore struct {
	al.Store
	id    string
	start bool
}

func (s prefixWireStore) markerKey() string { return "pure-prefix-wire/v1/" + s.id }

func (s prefixWireStore) check(state al.State) error {
	// PrefixHost's current stored format is prefix-checkpoint/v1. Check its
	// closed profile limits before any resumed work, rather than allowing a
	// generic checkpoint budget to cross this narrower wire boundary.
	record, exists := state.Data["prefix-checkpoint/v1/"+s.id]
	if !exists {
		return al.Reject(al.Unavailable)
	}
	if len(record) > 2<<20 || string(state.Data[s.markerKey()]) != "1" {
		return al.Reject(al.Conflict)
	}
	var stored struct {
		Limits json.RawMessage `json:"limits"`
	}
	expected, err := json.Marshal(prefixWireLimits)
	if err != nil || json.Unmarshal(record, &stored) != nil || !bytes.Equal(stored.Limits, expected) {
		return al.Reject(al.Conflict)
	}
	return nil
}

func (s prefixWireStore) View(fn func(al.State) error) error {
	return s.Store.View(func(state al.State) error {
		if err := s.check(state); err != nil {
			return err
		}
		return fn(state)
	})
}

func (s prefixWireStore) Update(fn func(*al.State) error) error {
	return s.Store.Update(func(state *al.State) error {
		if !s.start {
			if err := s.check(*state); err != nil {
				return err
			}
			return fn(state)
		}
		if _, exists := state.Data[s.markerKey()]; exists {
			return al.Reject(al.Conflict)
		}
		if err := fn(state); err != nil {
			return err
		}
		state.Data[s.markerKey()] = json.RawMessage("1")
		return nil
	})
}

func parsePrefixWireOptions(args []string) (prefixWireOptions, error) {
	var opts prefixWireOptions
	if len(args) != 8 {
		return opts, al.Reject(al.Invalid)
	}
	values := make(map[string]string, 4)
	for i := 0; i < len(args); i += 2 {
		k, v := args[i], args[i+1]
		switch k {
		case "--store", "--id", "--expect-plan", "--expect-revision":
		default:
			return opts, al.Reject(al.Invalid)
		}
		if _, ok := values[k]; ok || !checkpointPath(v) {
			return opts, al.Reject(al.Invalid)
		}
		values[k] = v
	}
	opts.store, opts.id, opts.plan = values["--store"], values["--id"], values["--expect-plan"]
	if !prefixWireHostID.MatchString(opts.id) || !formulaPin(opts.plan) {
		return opts, al.Reject(al.Invalid)
	}
	if v := values["--expect-revision"]; v != "0" {
		var err error
		opts.revision, err = checkpointNumber(v, 128)
		if err != nil {
			return opts, err
		}
	}
	return opts, nil
}

func invokePrefixCommand(ctx context.Context, atoms al.Snapshot, args []string, stdin io.Reader) (any, error) {
	value, err := invokePrefix(ctx, atoms, args, stdin)
	if err != nil {
		// Never forward parser nodes, supplied strings, filenames or diagnostics.
		return nil, al.Reject(al.CodeOf(err))
	}
	return value, nil
}

func invokePrefix(ctx context.Context, atoms al.Snapshot, args []string, stdin io.Reader) (any, error) {
	if !eventStoreBuilt {
		return nil, al.Reject(al.Unavailable)
	}
	if len(args) == 1 && args[0] == "--capabilities" {
		return al.Inputs{"profile": prefixWireProfile, "protocol": prefixWireVersion, "operations": []string{"start", "resume"}}, nil
	}
	opts, err := parsePrefixWireOptions(args)
	if err != nil {
		return nil, err
	}
	if stdin == nil {
		return nil, al.Reject(al.Invalid)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	raw, err := io.ReadAll(io.LimitReader(stdin, prefixWireBytes+1))
	if err != nil {
		return nil, al.Reject(al.Unavailable)
	}
	if len(raw) > prefixWireBytes {
		return nil, al.Reject(al.Limit)
	}
	value, err := al.Decode(raw)
	if err != nil {
		return nil, err
	}
	envelope, ok := value.(al.Inputs)
	if !ok || len(envelope) != 5 || !fieldsOnly(envelope, "profile", "protocol", "request_id", "op", "payload") ||
		envelope["profile"] != prefixWireProfile || envelope["protocol"] != int64(prefixWireVersion) {
		return nil, al.Reject(al.Invalid)
	}
	id, _ := envelope["request_id"].(string)
	op, _ := envelope["op"].(string)
	payload, ok := envelope["payload"].(al.Inputs)
	start := opts.revision == 0
	if !prefixWireRequestID.MatchString(id) || !ok ||
		(start && (op != "start" || len(payload) != 2 || !fieldsOnly(payload, "formula", "inputs"))) ||
		(!start && (op != "resume" || len(payload) != 1 || !fieldsOnly(payload, "formula"))) {
		return nil, al.Reject(al.Invalid)
	}
	doc, ok := payload["formula"].(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	docBytes, err := json.Marshal(doc)
	if err != nil {
		return nil, al.Reject(al.Invalid)
	}
	formula, err := al.Parse(docBytes)
	if err != nil {
		return nil, err
	}
	plan, err := al.Compile(atoms, formula)
	if err != nil {
		return nil, err
	}
	if err := plan.RequirePure(); err != nil {
		return nil, err
	}
	if plan.Hash() != opts.plan {
		return nil, al.Reject(al.Conflict)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	reply := prefixWireReply{Profile: prefixWireProfile, Protocol: prefixWireVersion, RequestID: id, Status: "waiting"}

	if start {
		in, ok := payload["inputs"].(al.Inputs)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		// Preflight the identical strict host contract before touching the store.
		probe := process.PrefixHost{DB: &al.Memory{}}
		if _, err := probe.Start(ctx, opts.id, plan, in, prefixWireLimits); err != nil {
			return nil, err
		}
		db, closeStore, err := openWatchStore(opts.store)
		if err != nil {
			return nil, err
		}
		defer closeStore()
		reply.Checkpoint, err = (process.PrefixHost{DB: prefixWireStore{Store: db, id: opts.id, start: true}}).Start(ctx, opts.id, plan, in, prefixWireLimits)
		if err != nil {
			return nil, err
		}
		return reply, nil
	}
	db, closeStore, err := openExistingEventStore(opts.store)
	if err != nil {
		return nil, err
	}
	defer closeStore()
	host := process.PrefixHost{DB: prefixWireStore{Store: db, id: opts.id}}
	reply.Checkpoint, err = host.Advance(ctx, opts.id, opts.revision, plan)
	if err != nil {
		return nil, err
	}
	if reply.Checkpoint.Done {
		outputs, err := host.Result(opts.id)
		if err != nil {
			return nil, err
		}
		reply.Status, reply.Outputs = "completed", &outputs
	}
	return reply, nil
}
