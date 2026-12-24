package main

import (
	"context"
	"encoding/json"
	"io"
	"net/netip"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/apphost"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

// app-serve-reducer is a separate opt-in, owner-local foreground command.
// The stateless serve command and existing app manifest schemas are unchanged.
func appServeReducer(ctx context.Context, args []string, out io.Writer) error {
	if ctx == nil || out == nil || len(args) < 2 || !queueCLIPath(args[1]) {
		return al.Reject(al.Invalid)
	}
	opts, e := workerTLSFlags(args[2:], []string{"--store", "--initial", "--expect-plan", "--expect-initial", "--max-receipts", "--token-file", "--addr"}, nil)
	if e != nil {
		return e
	}
	addr, e := netip.ParseAddrPort(opts["--addr"])
	if e != nil || addr.Addr() != netip.AddrFrom4([4]byte{127, 0, 0, 1}) || addr.String() != opts["--addr"] {
		return al.Reject(al.Denied)
	}
	if !formulaPin(opts["--expect-plan"]) || !formulaPin(opts["--expect-initial"]) {
		return al.Reject(al.Invalid)
	}
	n, e := intervalDecimal(opts["--max-receipts"])
	if e != nil || n < 1 || n > apphost.MaxDurableReducerReceipts {
		return al.Reject(al.Invalid)
	}
	if !queueStoreBuilt {
		return al.Reject(al.Unavailable)
	}
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	raw, e := readHubFile(args[1], int64(al.MaxBytes))
	if e != nil {
		return al.Reject(al.CodeOf(e))
	}
	// Fixed stock pure catalog only. No host effect catalog, user-defined
	// executable, pack path, external provider or network operation is
	// added by this distinct profile.
	p, e := textdsl.CompileWorkflowDocument(raw, al.Compiler{Atoms: std.Registry().Snapshot()})
	if e != nil {
		return al.Reject(al.CodeOf(e))
	}
	if p.Hash() != opts["--expect-plan"] {
		return al.Reject(al.Conflict)
	}
	initial, e := readHubFile(opts["--initial"], apphost.MaxDurableReducerStateBytes)
	if e != nil {
		return al.Reject(al.CodeOf(e))
	}
	spec := apphost.DurableReducerSpec{PlanSHA256: opts["--expect-plan"], InitialSHA256: opts["--expect-initial"], MaxReceipts: int(n)}
	// Validate exact reviewed plan, initial bytes and shape using only an
	// empty in-memory Store. No file store, listener or execution yet.
	if _, e = apphost.OpenDurableReducer(ctx, &al.Memory{}, p, spec, initial); e != nil {
		return al.Reject(al.CodeOf(e))
	}
	token, e := readReducerTokenFile(opts["--token-file"])
	if e != nil {
		return al.Reject(al.CodeOf(e))
	}
	defer clear(token)
	if e = apphost.CheckDurableReducerToken(token); e != nil {
		return al.Reject(al.CodeOf(e))
	}
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	// Reserve only the reviewed IPv4 loopback endpoint before taking the
	// owner-selected private store. Nothing serves or announces until all
	// durable binding checks succeed.
	listener, e := apphost.OpenLoopback(ctx, addr.String())
	if e != nil {
		return al.Reject(al.CodeOf(e))
	}
	defer listener.Close()
	store, closeStore, e := openQueueCLISubmitStore(opts["--store"])
	if e != nil {
		return al.Reject(al.CodeOf(e))
	}
	defer closeStore()
	reducer, e := apphost.OpenDurableReducer(ctx, store, p, spec, initial)
	if e != nil {
		return al.Reject(al.CodeOf(e))
	}
	authority := listener.Addr().String()
	handler, e := apphost.NewDurableReducerHandler(reducer, authority, token)
	clear(token)
	if e != nil {
		return al.Reject(al.CodeOf(e))
	}
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	// Announce only the bound numeric address. It is not a readiness or
	// authentication receipt and contains no token, path, state or input.
	line, e := json.Marshal(struct {
		Address string `json:"address"`
	}{authority})
	if e != nil {
		return al.Reject(al.Failed)
	}
	line = append(line, '\n')
	if n, e := out.Write(line); e != nil || n != len(line) {
		return al.Reject(al.Failed)
	}
	if e = apphost.ServeHandler(ctx, listener, handler); e != nil {
		return al.Reject(al.CodeOf(e))
	}
	return nil
}
