package apphost

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
)

// The durable reducer is a distinct, opt-in stateful local application
// profile. It is not part of the stateless Application manifest or its routes.
const (
	MaxDurableReducerRequestBytes = 256 << 10
	MaxDurableReducerStateBytes   = 256 << 10
	MaxDurableReducerReceiptBytes = 256 << 10
	MaxDurableReducerJournalBytes = 2 << 20
	MaxDurableReducerReceipts     = 32
)

const durableReducerKey = "apphost/durable-reducer/v1"

var durableReducerRequestID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$`)
var durableReducerSHA = regexp.MustCompile(`^[0-9a-f]{64}$`)
var durableReducerReplay = errors.New("durable reducer replay without store update")

// DurableReducerSpec pins one capability-free pure entry plan and the exact
// initial JSON bytes. A single dedicated Store belongs to this profile for
// its lifetime; changing the binding or receipt limit requires a new Store.
type DurableReducerSpec struct {
	PlanSHA256    string `json:"plan_sha256"`
	InitialSHA256 string `json:"initial_sha256"`
	MaxReceipts   int    `json:"max_receipts"`
}

// DurableReducerReceipt is a committed result, not the reducer's state,
// input body, authorization, execution attestation or provenance proof.
// The complete canonical encoded receipt is persisted and replayed.
type DurableReducerReceipt struct {
	Schema        int64  `json:"schema"`
	RequestID     string `json:"request_id"`
	RequestSHA256 string `json:"request_sha256"`
	PlanSHA256    string `json:"plan_sha256"`
	Ordinal       int64  `json:"ordinal"`
	Result        any    `json:"result"`
}

type durableReducerRecord struct {
	Schema   int64                   `json:"schema"`
	Binding  string                  `json:"binding"`
	State    al.Inputs               `json:"state"`
	Receipts []DurableReducerReceipt `json:"receipts"`
}

// DurableReducer uses a trusted transactional Store and registered pure
// handlers. The plan runs while the Store transaction is held so duplicate
// requests cannot both dispatch. Handlers must not reenter that Store.
// This is neither an OS sandbox nor a facility for external effects.
type DurableReducer struct {
	store      al.Store
	plan       *al.Plan
	spec       DurableReducerSpec
	initial    []byte
	binding    string
	resultKind al.Kind
}

func reducerDigest(b []byte) string {
	return fmt.Sprintf("%x", sha256.Sum256(b))
}

func reducerObject(raw []byte, cap int) (al.Inputs, error) {
	if len(raw) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(raw) > cap {
		return nil, al.Reject(al.Limit)
	}
	v, e := al.Decode(raw)
	if e != nil {
		return nil, al.Reject(al.CodeOf(e))
	}
	m, ok := v.(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	return m, nil
}

func reducerKind(k al.Kind) bool {
	switch k {
	case al.Int, al.String, al.Bool, al.Object, al.Array, al.Records, al.Money, al.Null:
		return true
	default:
		return false
	}
}

// OpenDurableReducer performs read-only admission: the Store must be empty
// (format 1, revision zero) or contain exactly this profile's canonical bound
// record. No initial state or receipt is written until a successful Apply.
func OpenDurableReducer(ctx context.Context, store al.Store, p *al.Plan, spec DurableReducerSpec, initialJSON []byte) (*DurableReducer, error) {
	if ctx == nil || store == nil || p == nil || !durableReducerSHA.MatchString(spec.PlanSHA256) ||
		!durableReducerSHA.MatchString(spec.InitialSHA256) || spec.MaxReceipts < 1 || spec.MaxReceipts > MaxDurableReducerReceipts {
		return nil, al.Reject(al.Invalid)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if p.Hash() != spec.PlanSHA256 {
		return nil, al.Reject(al.Conflict)
	}
	if e := p.RequirePure(); e != nil {
		return nil, al.Reject(al.CodeOf(e))
	}
	out := p.Explain().Outputs
	if !reflect.DeepEqual(p.Inputs(), al.Ports{"state": al.Object, "request": al.Object}) ||
		len(out) != 2 || out["state"] != al.Object || !reducerKind(out["result"]) {
		return nil, al.Reject(al.Invalid)
	}
	// Bound before copying. The exact initial bytes are pinned, even if two
	// encodings happen to decode to the same typed object.
	if len(initialJSON) > MaxDurableReducerStateBytes {
		return nil, al.Reject(al.Limit)
	}
	initialJSON = bytes.Clone(initialJSON)
	if reducerDigest(initialJSON) != spec.InitialSHA256 {
		return nil, al.Reject(al.Conflict)
	}
	initial, e := reducerObject(initialJSON, MaxDurableReducerStateBytes)
	if e != nil {
		return nil, e
	}
	canonicalInitial, e := json.Marshal(initial)
	if e != nil || len(canonicalInitial) > MaxDurableReducerStateBytes {
		return nil, al.Reject(al.Limit)
	}
	// The pinned semantic plan, exact initial bytes, fixed protocol and
	// receipt policy are all part of the persistent binding.
	raw, e := json.Marshal([]any{"atomloom/durable-reducer/v1", spec})
	if e != nil {
		return nil, al.Reject(al.Invalid)
	}
	d := &DurableReducer{store: store, plan: p, spec: spec, initial: canonicalInitial, binding: reducerDigest(raw), resultKind: out["result"]}
	e = store.View(func(s al.State) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		_, err := d.readRecord(s)
		return err
	})
	if e != nil {
		return nil, al.Reject(al.CodeOf(e))
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return d, nil
}

func reducerStateBytes(m al.Inputs) ([]byte, error) {
	v, e := json.Marshal(m)
	if e != nil {
		return nil, al.Reject(al.Invalid)
	}
	if len(v) > MaxDurableReducerStateBytes {
		return nil, al.Reject(al.Limit)
	}
	if _, e = reducerObject(v, MaxDurableReducerStateBytes); e != nil {
		return nil, e
	}
	return v, nil
}

func reducerReceiptBytes(r DurableReducerReceipt, kind al.Kind) ([]byte, error) {
	if !al.Matches(kind, r.Result) {
		return nil, al.Reject(al.Invalid)
	}
	raw, e := json.Marshal(r)
	if e != nil {
		return nil, al.Reject(al.Invalid)
	}
	if len(raw) > MaxDurableReducerReceiptBytes {
		return nil, al.Reject(al.Limit)
	}
	// Reject unsupported nested values before publication (e.g. an
	// incorrectly declared trusted handler returning a non-integer float).
	if _, e = reducerObject(raw, MaxDurableReducerReceiptBytes); e != nil {
		return nil, e
	}
	return raw, nil
}

func (d *DurableReducer) decodeRecord(raw []byte, revision uint64) (durableReducerRecord, error) {
	bad := func() (durableReducerRecord, error) { return durableReducerRecord{}, al.Reject(al.Conflict) }
	m, e := reducerObject(raw, MaxDurableReducerJournalBytes)
	if e != nil || !exactFields(m, "schema", "binding", "state", "receipts") || m["schema"] != int64(1) || m["binding"] != d.binding {
		return bad()
	}
	state, ok := m["state"].(al.Inputs)
	rows, has := m["receipts"].([]any)
	if !ok || !has || len(rows) < 1 || len(rows) > d.spec.MaxReceipts || revision != uint64(len(rows)) {
		return bad()
	}
	if _, e := reducerStateBytes(state); e != nil {
		return bad()
	}
	record := durableReducerRecord{Schema: 1, Binding: d.binding, State: state, Receipts: make([]DurableReducerReceipt, 0, len(rows))}
	ids := make(map[string]bool, len(rows))
	for i, value := range rows {
		row, ok := value.(al.Inputs)
		if !ok || !exactFields(row, "schema", "request_id", "request_sha256", "plan_sha256", "ordinal", "result") ||
			row["schema"] != int64(1) || row["plan_sha256"] != d.spec.PlanSHA256 || row["ordinal"] != int64(i+1) {
			return bad()
		}
		id, idOK := row["request_id"].(string)
		pin, pinOK := row["request_sha256"].(string)
		if !idOK || !pinOK || !durableReducerRequestID.MatchString(id) || !durableReducerSHA.MatchString(pin) || ids[id] {
			return bad()
		}
		r := DurableReducerReceipt{1, id, pin, d.spec.PlanSHA256, int64(i + 1), row["result"]}
		if _, e := reducerReceiptBytes(r, d.resultKind); e != nil {
			return bad()
		}
		ids[id] = true
		record.Receipts = append(record.Receipts, r)
	}
	canonical, e := json.Marshal(record)
	if e != nil || !bytes.Equal(canonical, raw) {
		return bad()
	}
	return record, nil
}

func (d *DurableReducer) readRecord(s al.State) (durableReducerRecord, error) {
	bad := func() (durableReducerRecord, error) { return durableReducerRecord{}, al.Reject(al.Conflict) }
	if s.Format != 1 || len(s.Intents) != 0 || len(s.Grants) != 0 || len(s.Spent) != 0 {
		return bad()
	}
	raw, ok := s.Data[durableReducerKey]
	if ok {
		if len(s.Data) != 1 || len(raw) == 0 {
			return bad()
		}
		return d.decodeRecord(raw, s.Revision)
	}
	if s.Revision != 0 || len(s.Data) != 0 {
		return bad()
	}
	initial, e := reducerObject(d.initial, MaxDurableReducerStateBytes)
	if e != nil {
		return bad()
	}
	return durableReducerRecord{Schema: 1, Binding: d.binding, State: initial, Receipts: []DurableReducerReceipt{}}, nil
}

// Apply accepts one exact encoded JSON object and an explicit caller request
// ID. A successful new request atomically commits both next state and its
// canonical receipt. Repeating the same ID and byte digest returns that same
// receipt without re-executing or touching the Store revision. A changed body
// under the same ID conflicts. No request body or state is returned.
// Cancellation observed by the final context check inside the transaction
// callback discards the transaction. After that check, the Store may publish
// even if the context becomes canceled. The lock and storage publication
// are not interrupted by the context; the plan timeout bounds computation,
// not total call latency. An I/O error after publication may leave an
// ambiguous reply; repeating the same ID and exact original bytes resolves
// a committed result.
func (d *DurableReducer) Apply(ctx context.Context, id string, requestJSON []byte) ([]byte, error) {
	if d == nil || ctx == nil || !durableReducerRequestID.MatchString(id) {
		return nil, al.Reject(al.Invalid)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(requestJSON) > MaxDurableReducerRequestBytes {
		return nil, al.Reject(al.Limit)
	}
	requestJSON = bytes.Clone(requestJSON)
	request, e := reducerObject(requestJSON, MaxDurableReducerRequestBytes)
	if e != nil {
		return nil, e
	}
	pin := reducerDigest(requestJSON)
	var reply []byte
	e = d.store.Update(func(s *al.State) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		record, err := d.readRecord(*s)
		if err != nil {
			return err
		}
		for _, prior := range record.Receipts {
			if prior.RequestID != id {
				continue
			}
			if prior.RequestSHA256 != pin {
				return al.Reject(al.Conflict)
			}
			reply, err = reducerReceiptBytes(prior, d.resultKind)
			if err != nil {
				return al.Reject(al.Conflict)
			}
			if ctx.Err() != nil {
				return al.Reject(al.Canceled)
			}
			// Store callback errors abort the write completely. A normal
			// nil return would increment the revision even on replay.
			return durableReducerReplay
		}
		if len(record.Receipts) >= d.spec.MaxReceipts {
			return al.Reject(al.Limit)
		}
		result, err := d.plan.Execute(ctx, al.Inputs{"state": record.State, "request": request}, al.Limits{Steps: 10000, Bytes: 4 << 20, Timeout: 3 * time.Second})
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if err != nil {
			return al.Reject(al.CodeOf(err))
		}
		next, ok := result["state"].(al.Inputs)
		v, present := result["result"]
		if !ok || !present || !al.Matches(d.resultKind, v) {
			return al.Reject(al.Failed)
		}
		if _, err := reducerStateBytes(next); err != nil {
			return err
		}
		r := DurableReducerReceipt{1, id, pin, d.spec.PlanSHA256, int64(len(record.Receipts) + 1), v}
		reply, err = reducerReceiptBytes(r, d.resultKind)
		if err != nil {
			return err
		}
		record.State = next
		record.Receipts = append(record.Receipts, r)
		raw, err := json.Marshal(record)
		if err != nil {
			return al.Reject(al.Invalid)
		}
		if len(raw) > MaxDurableReducerJournalBytes {
			return al.Reject(al.Limit)
		}
		// The full persisted envelope must pass the same structural,
		// canonical and exact-integer check used on a future restart.
		if _, err = d.decodeRecord(raw, s.Revision+1); err != nil {
			return al.Reject(al.Invalid)
		}
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if s.Data == nil {
			s.Data = map[string]json.RawMessage{}
		}
		s.Data[durableReducerKey] = raw
		return nil
	})
	if e != nil && !errors.Is(e, durableReducerReplay) {
		return nil, al.Reject(al.CodeOf(e))
	}
	if !bytes.Equal(bytes.TrimSpace(reply), reply) || len(reply) == 0 {
		return nil, al.Reject(al.Failed)
	}
	return bytes.Clone(reply), nil
}
