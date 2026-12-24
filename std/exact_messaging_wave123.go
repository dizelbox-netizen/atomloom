package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"sort"
	"strconv"
	"strings"
)

func registerMessagingWave123(r *al.Registry) error {
	for _, a := range []struct {
		name  string
		ports al.Ports
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"messaging.match_bounded_mqtt_topic_filters", al.Ports{"topic": al.String, "filters": al.Array}, m123Match},
		{"messaging.bounded_mqtt_filter_inclusion_witness", al.Ports{"subset": al.String, "superset": al.String}, m123Inclusion},
		{"messaging.replay_declared_retained_message_snapshot", al.Ports{"events": al.Records}, m123Retained},
		{"messaging.audit_saved_sender_qos_packet_lifecycle", al.Ports{"events": al.Records}, m123QoS},
		{"messaging.minimum_move_partition_target_assignment_int", al.Ports{"owners": al.Array, "targets": al.Array}, m123Assignment},
		{"messaging.replay_declared_queue_visibility_receipts_int", al.Ports{"messages": al.Records, "events": al.Records, "visibility": al.Int}, m123Visibility},
		{"messaging.audit_declared_outbox_commit_delivery_int", al.Ports{"transactions": al.Records, "messages": al.Records, "observations": al.Records}, m123Outbox},
		{"messaging.replay_contiguous_partition_ack_frontiers_int", al.Ports{"partitions": al.Records, "acks": al.Records}, m123Ack},
		{"messaging.replay_fixed_expiry_message_dedup_int", al.Ports{"events": al.Records, "ttl": al.Int}, m123Dedup},
		{"messaging.plan_declared_shared_subscription_fanout", al.Ports{"subscriptions": al.Records, "topics": al.Array}, m123Fanout},
		{"messaging.audit_generation_fenced_partition_commits_int", al.Ports{"events": al.Records}, m123Fence},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: a.name, Version: "1.0.0", Inputs: a.ports, Output: al.Object, Effect: al.Pure}, Apply: a.fn}); e != nil {
			return e
		}
	}
	return nil
}
func m123Err(c al.Code) (any, error) { return nil, al.Reject(c) }
func m123Start(ctx context.Context, in al.Inputs, n int) error {
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	if len(in) != n {
		return al.Reject(al.Invalid)
	}
	return nil
}
func m123N(v any, lo, hi int64) (int64, error) {
	x, ok := v.(int64)
	if !ok || x < lo {
		return 0, al.Reject(al.Invalid)
	}
	if x > hi {
		return 0, al.Reject(al.Limit)
	}
	return x, nil
}
func m123Array(v any, min, max int) ([]any, error) {
	a, ok := v.([]any)
	if !ok || len(a) < min {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > max {
		return nil, al.Reject(al.Limit)
	}
	return a, nil
}
func m123Ints(v any, min, max int, lo, hi int64) ([]int64, error) {
	a, e := m123Array(v, min, max)
	if e != nil {
		return nil, e
	}
	o := make([]int64, len(a))
	for i, x := range a {
		o[i], e = m123N(x, lo, hi)
		if e != nil {
			return nil, e
		}
	}
	return o, nil
}
func m123Row(v any, keys ...string) (al.Inputs, error) {
	m, ok := v.(al.Inputs)
	if !ok || len(m) != len(keys) {
		return nil, al.Reject(al.Invalid)
	}
	for _, k := range keys {
		if _, ok := m[k]; !ok {
			return nil, al.Reject(al.Invalid)
		}
	}
	return m, nil
}
func m123Text(v any, min, max int) (string, error) {
	s, ok := v.(string)
	if !ok || len(s) < min {
		return "", al.Reject(al.Invalid)
	}
	if len(s) > max {
		return "", al.Reject(al.Limit)
	}
	for i := 0; i < len(s); i++ {
		if s[i] < 32 || s[i] > 126 {
			return "", al.Reject(al.Invalid)
		}
	}
	return s, nil
}
func m123ID(v any, empty bool) (string, error) {
	min := 1
	if empty {
		min = 0
	}
	s, e := m123Text(v, min, 64)
	if e != nil {
		return "", e
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune("_.:-", rune(c))) {
			return "", al.Reject(al.Invalid)
		}
	}
	return s, nil
}
func m123Tick(v any) (int64, error) { return m123N(v, -1000000000000000, 1000000000000000) }
func m123Topic(v any, filter bool) ([]string, error) {
	s, e := m123Text(v, 1, 135)
	if e != nil {
		return nil, e
	}
	p := strings.Split(s, "/")
	if len(p) > 8 {
		return nil, al.Reject(al.Limit)
	}
	for i, t := range p {
		if filter && (t == "+" || t == "#") {
			if t == "#" && i != len(p)-1 {
				return nil, al.Reject(al.Invalid)
			}
			continue
		}
		if len(t) > 16 {
			return nil, al.Reject(al.Limit)
		}
		for j := 0; j < len(t); j++ {
			c := t[j]
			if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune("_.:$-", rune(c))) {
				return nil, al.Reject(al.Invalid)
			}
		}
	}
	return p, nil
}
func m123Advance(f []string, pos int, t string, first bool) int {
	if pos < 0 || pos == len(f) {
		return -1
	}
	p := f[pos]
	if first && strings.HasPrefix(t, "$") && (p == "+" || p == "#") {
		return -1
	}
	if p == "#" {
		return pos
	}
	if p == "+" || p == t {
		return pos + 1
	}
	return -1
}
func m123Accept(f []string, pos int) bool {
	return pos == len(f) || pos >= 0 && pos < len(f) && f[pos] == "#"
}
func m123Matches(f, t []string) bool {
	pos := 0
	for i, s := range t {
		pos = m123Advance(f, pos, s, i == 0)
	}
	return m123Accept(f, pos)
}
func m123Match(ctx context.Context, in al.Inputs) (any, error) {
	if e := m123Start(ctx, in, 2); e != nil {
		return nil, e
	}
	t, e := m123Topic(in["topic"], false)
	if e != nil {
		return nil, e
	}
	a, e := m123Array(in["filters"], 0, 128)
	if e != nil {
		return nil, e
	}
	ids := []any{}
	for i, v := range a {
		if ctx.Err() != nil {
			return m123Err(al.Canceled)
		}
		f, e := m123Topic(v, true)
		if e != nil {
			return nil, e
		}
		if m123Matches(f, t) {
			ids = append(ids, int64(i))
		}
	}
	return al.Inputs{"matching_ordinals": ids}, nil
}
func m123Inclusion(ctx context.Context, in al.Inputs) (any, error) {
	if e := m123Start(ctx, in, 2); e != nil {
		return nil, e
	}
	a, e := m123Topic(in["subset"], true)
	if e != nil {
		return nil, e
	}
	b, e := m123Topic(in["superset"], true)
	if e != nil {
		return nil, e
	}
	lit := map[string]bool{"": true}
	for _, f := range [][]string{a, b} {
		for _, s := range f {
			if s != "+" && s != "#" {
				lit[s] = true
			}
		}
	}
	for _, prefix := range []string{"x", "$x"} {
		for i := 0; ; i++ {
			s := prefix + strconv.Itoa(i)
			if !lit[s] {
				lit[s] = true
				break
			}
		}
	}
	alphabet := []string{}
	for x := range lit {
		alphabet = append(alphabet, x)
	}
	sort.Strings(alphabet)
	type state struct {
		a, b, depth int
		singleEmpty bool
	}
	type node struct {
		st   state
		path []string
	}
	q := []node{{state{0, 0, 0, false}, nil}}
	seen := map[state]bool{}
	for len(q) > 0 {
		if ctx.Err() != nil {
			return m123Err(al.Canceled)
		}
		n := q[0]
		q = q[1:]
		if seen[n.st] {
			continue
		}
		seen[n.st] = true
		s := n.st
		if s.depth > 0 && !s.singleEmpty && m123Accept(a, s.a) && !m123Accept(b, s.b) {
			return al.Inputs{"included": false, "witness": strings.Join(n.path, "/")}, nil
		}
		if s.depth == 8 || s.a < 0 {
			continue
		}
		for _, t := range alphabet {
			z := state{m123Advance(a, s.a, t, s.depth == 0), m123Advance(b, s.b, t, s.depth == 0), s.depth + 1, s.depth == 0 && t == ""}
			if !seen[z] {
				p := append(append([]string{}, n.path...), t)
				q = append(q, node{z, p})
			}
		}
	}
	return al.Inputs{"included": true, "witness": nil}, nil
}
func m123Retained(ctx context.Context, in al.Inputs) (any, error) {
	if e := m123Start(ctx, in, 1); e != nil {
		return nil, e
	}
	a, e := m123Array(in["events"], 0, 256)
	if e != nil {
		return nil, e
	}
	live := map[string]al.Inputs{}
	for i, x := range a {
		if ctx.Err() != nil {
			return m123Err(al.Canceled)
		}
		m, e := m123Row(x, "topic", "kind", "payload")
		if e != nil {
			return nil, e
		}
		t, e := m123Topic(m["topic"], false)
		if e != nil {
			return nil, e
		}
		kind, e := m123ID(m["kind"], false)
		if e != nil {
			return nil, e
		}
		p, e := m123Text(m["payload"], 0, 1024)
		if e != nil {
			return nil, e
		}
		s := strings.Join(t, "/")
		switch kind {
		case "put":
			if p == "" {
				return m123Err(al.Invalid)
			}
			live[s] = al.Inputs{"topic": s, "payload": p, "ordinal": int64(i)}
		case "drop":
			if p != "" {
				return m123Err(al.Invalid)
			}
			delete(live, s)
		default:
			return m123Err(al.Invalid)
		}
	}
	ks := []string{}
	for k := range live {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	rows := []any{}
	for _, k := range ks {
		rows = append(rows, live[k])
	}
	return al.Inputs{"retained": rows}, nil
}
func m123QoS(ctx context.Context, in al.Inputs) (any, error) {
	if e := m123Start(ctx, in, 1); e != nil {
		return nil, e
	}
	a, e := m123Array(in["events"], 0, 256)
	if e != nil {
		return nil, e
	}
	type packet struct {
		qos           int64
		digest, phase string
	}
	live := map[int64]packet{}
	rows := []any{}
	for i, x := range a {
		if ctx.Err() != nil {
			return m123Err(al.Canceled)
		}
		m, e := m123Row(x, "id", "qos", "kind", "digest")
		if e != nil {
			return nil, e
		}
		id, e := m123N(m["id"], 1, 65535)
		if e != nil {
			return nil, e
		}
		q, e := m123N(m["qos"], 1, 2)
		if e != nil {
			return nil, e
		}
		k, e := m123ID(m["kind"], false)
		if e != nil {
			return nil, e
		}
		d, e := m123ID(m["digest"], false)
		if e != nil {
			return nil, e
		}
		if k != "publish" && k != "puback" && k != "pubrec" && k != "pubrel" && k != "pubcomp" {
			return m123Err(al.Invalid)
		}
		p, ok := live[id]
		status := "unexpected"
		if !ok && k == "publish" {
			live[id] = packet{q, d, "published"}
			status = "opened"
		} else if ok {
			if p.qos != q || p.digest != d {
				status = "identity_conflict"
			} else {
				switch {
				case k == "publish" && p.phase == "published":
					status = "repeat"
				case q == 1 && k == "puback" && p.phase == "published":
					delete(live, id)
					status = "completed"
				case q == 2 && k == "pubrec" && p.phase == "published":
					p.phase = "received"
					live[id] = p
					status = "advanced"
				case q == 2 && k == "pubrec" && (p.phase == "received" || p.phase == "released"):
					status = "repeat"
				case q == 2 && k == "pubrel" && p.phase == "received":
					p.phase = "released"
					live[id] = p
					status = "advanced"
				case q == 2 && k == "pubrel" && p.phase == "released":
					status = "repeat"
				case q == 2 && k == "pubcomp" && p.phase == "released":
					delete(live, id)
					status = "completed"
				}
			}
		}
		rows = append(rows, al.Inputs{"ordinal": int64(i), "status": status})
	}
	ids := []int64{}
	for id := range live {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	pending := []any{}
	for _, id := range ids {
		p := live[id]
		pending = append(pending, al.Inputs{"id": id, "qos": p.qos, "digest": p.digest, "phase": p.phase})
	}
	return al.Inputs{"events": rows, "pending": pending}, nil
}
func m123Assignment(ctx context.Context, in al.Inputs) (any, error) {
	if e := m123Start(ctx, in, 2); e != nil {
		return nil, e
	}
	t, e := m123Ints(in["targets"], 1, 64, 0, 512)
	if e != nil {
		return nil, e
	}
	a, e := m123Ints(in["owners"], 0, 512, -1, int64(len(t)-1))
	if e != nil {
		return nil, e
	}
	sum := int64(0)
	for _, v := range t {
		sum += v
	}
	if sum != int64(len(a)) {
		return m123Err(al.Invalid)
	}
	rem := append([]int64{}, t...)
	out := make([]int64, len(a))
	for i, v := range a {
		if ctx.Err() != nil {
			return m123Err(al.Canceled)
		}
		out[i] = -1
		if v >= 0 && rem[v] > 0 {
			out[i] = v
			rem[v]--
		}
	}
	for i, v := range out {
		if v >= 0 {
			continue
		}
		for j, n := range rem {
			if n > 0 {
				out[i] = int64(j)
				rem[j]--
				break
			}
		}
	}
	ids := []any{}
	moved, fresh := int64(0), int64(0)
	for i, v := range out {
		ids = append(ids, v)
		if a[i] < 0 {
			fresh++
		} else if a[i] != v {
			moved++
		}
	}
	return al.Inputs{"owners": ids, "moved": moved, "newly_assigned": fresh}, nil
}
func m123Visibility(ctx context.Context, in al.Inputs) (any, error) {
	if e := m123Start(ctx, in, 3); e != nil {
		return nil, e
	}
	raw, e := m123Array(in["messages"], 0, 128)
	if e != nil {
		return nil, e
	}
	events, e := m123Array(in["events"], 1, 256)
	if e != nil {
		return nil, e
	}
	ttl, e := m123N(in["visibility"], 1, 1000000000000000)
	if e != nil {
		return nil, e
	}
	type msg struct {
		ready, deadline int64
		receipt         string
		done            bool
	}
	state := map[string]msg{}
	for _, x := range raw {
		m, e := m123Row(x, "id", "ready")
		if e != nil {
			return nil, e
		}
		id, e := m123ID(m["id"], false)
		if e != nil {
			return nil, e
		}
		t, e := m123Tick(m["ready"])
		if e != nil {
			return nil, e
		}
		if _, ok := state[id]; ok {
			return m123Err(al.Invalid)
		}
		state[id] = msg{ready: t}
	}
	seen := map[string]bool{}
	rows := []any{}
	now := int64(-1000000000000000)
	for i, x := range events {
		if ctx.Err() != nil {
			return m123Err(al.Canceled)
		}
		m, e := m123Row(x, "at", "id", "kind", "receipt")
		if e != nil {
			return nil, e
		}
		t, e := m123Tick(m["at"])
		if e != nil {
			return nil, e
		}
		if t < now {
			return m123Err(al.Invalid)
		}
		now = t
		id, e := m123ID(m["id"], false)
		if e != nil {
			return nil, e
		}
		k, e := m123ID(m["kind"], false)
		if e != nil {
			return nil, e
		}
		r, e := m123ID(m["receipt"], false)
		if e != nil {
			return nil, e
		}
		if k != "claim" && k != "ack" && k != "release" {
			return m123Err(al.Invalid)
		}
		v, ok := state[id]
		status := "unknown_message"
		if ok {
			active := v.receipt != "" && t < v.deadline
			if v.done {
				status = "already_acked"
			} else if k == "claim" {
				switch {
				case seen[r]:
					status = "receipt_reused"
				case t < v.ready || active:
					status = "not_visible"
				default:
					v.receipt = r
					v.deadline = t + ttl
					seen[r] = true
					status = "claimed"
				}
			} else if !active || v.receipt != r {
				status = "stale_receipt"
			} else if k == "ack" {
				v.done = true
				v.receipt = ""
				status = "acked"
			} else {
				v.receipt = ""
				v.ready = t
				status = "released"
			}
			state[id] = v
		}
		rows = append(rows, al.Inputs{"ordinal": int64(i), "status": status})
	}
	ids := []string{}
	for id := range state {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	final := []any{}
	for _, id := range ids {
		v := state[id]
		s := "visible"
		var receipt, deadline any
		if v.done {
			s = "acked"
		} else if now < v.ready {
			s = "not_ready"
		} else if v.receipt != "" && now < v.deadline {
			s = "leased"
			receipt = v.receipt
			deadline = v.deadline
		}
		final = append(final, al.Inputs{"id": id, "status": s, "receipt": receipt, "deadline": deadline})
	}
	return al.Inputs{"events": rows, "messages": final, "as_of": now}, nil
}
func m123Outbox(ctx context.Context, in al.Inputs) (any, error) {
	if e := m123Start(ctx, in, 3); e != nil {
		return nil, e
	}
	tx, e := m123Array(in["transactions"], 0, 128)
	if e != nil {
		return nil, e
	}
	msgs, e := m123Array(in["messages"], 0, 128)
	if e != nil {
		return nil, e
	}
	obs, e := m123Array(in["observations"], 0, 256)
	if e != nil {
		return nil, e
	}
	type decision struct {
		kind string
		at   int64
	}
	dec := map[string]decision{}
	for _, x := range tx {
		m, e := m123Row(x, "tx", "decision", "at")
		if e != nil {
			return nil, e
		}
		id, e := m123ID(m["tx"], false)
		if e != nil {
			return nil, e
		}
		k, e := m123ID(m["decision"], false)
		if e != nil {
			return nil, e
		}
		t, e := m123Tick(m["at"])
		if e != nil {
			return nil, e
		}
		if _, ok := dec[id]; ok || k != "commit" && k != "abort" {
			return m123Err(al.Invalid)
		}
		dec[id] = decision{k, t}
	}
	type message struct {
		tx, digest       string
		published, acked bool
	}
	data := map[string]message{}
	ids := []string{}
	for _, x := range msgs {
		m, e := m123Row(x, "id", "tx", "digest")
		if e != nil {
			return nil, e
		}
		id, e := m123ID(m["id"], false)
		if e != nil {
			return nil, e
		}
		t, e := m123ID(m["tx"], false)
		if e != nil {
			return nil, e
		}
		d, e := m123ID(m["digest"], false)
		if e != nil {
			return nil, e
		}
		if _, ok := data[id]; ok {
			return m123Err(al.Invalid)
		}
		data[id] = message{tx: t, digest: d}
		ids = append(ids, id)
	}
	rows := []any{}
	now := int64(-1000000000000000)
	for i, x := range obs {
		if ctx.Err() != nil {
			return m123Err(al.Canceled)
		}
		m, e := m123Row(x, "id", "kind", "digest", "at")
		if e != nil {
			return nil, e
		}
		id, e := m123ID(m["id"], false)
		if e != nil {
			return nil, e
		}
		k, e := m123ID(m["kind"], false)
		if e != nil {
			return nil, e
		}
		d, e := m123ID(m["digest"], false)
		if e != nil {
			return nil, e
		}
		t, e := m123Tick(m["at"])
		if e != nil {
			return nil, e
		}
		if t < now || k != "publish" && k != "ack" {
			return m123Err(al.Invalid)
		}
		now = t
		v, ok := data[id]
		status := "unknown_message"
		if ok {
			z, known := dec[v.tx]
			switch {
			case d != v.digest:
				status = "digest_conflict"
			case !known:
				status = "unknown_transaction"
			case z.kind != "commit" || t < z.at:
				status = "no_commit_evidence"
			case k == "publish":
				if v.published {
					status = "repeat_publish"
				} else {
					status = "published"
					v.published = true
				}
			case !v.published:
				status = "ack_without_publish"
			default:
				if v.acked {
					status = "repeat_ack"
				} else {
					v.acked = true
					status = "acked"
				}
			}
			data[id] = v
		}
		rows = append(rows, al.Inputs{"ordinal": int64(i), "status": status})
	}
	final := []any{}
	for _, id := range ids {
		v := data[id]
		z, ok := dec[v.tx]
		s := "pending"
		if !ok {
			s = "unknown_transaction"
		} else if z.kind == "abort" {
			s = "aborted"
		} else if v.acked {
			s = "ack_evidence"
		} else if v.published {
			s = "published_unacked"
		}
		final = append(final, al.Inputs{"id": id, "status": s})
	}
	return al.Inputs{"observations": rows, "messages": final}, nil
}
func m123Ack(ctx context.Context, in al.Inputs) (any, error) {
	if e := m123Start(ctx, in, 2); e != nil {
		return nil, e
	}
	raw, e := m123Array(in["partitions"], 1, 64)
	if e != nil {
		return nil, e
	}
	acks, e := m123Array(in["acks"], 0, 512)
	if e != nil {
		return nil, e
	}
	type part struct {
		first, end, next int64
		pending          map[int64]bool
	}
	state := map[string]*part{}
	ids := []string{}
	for _, x := range raw {
		m, e := m123Row(x, "partition", "start", "end")
		if e != nil {
			return nil, e
		}
		id, e := m123ID(m["partition"], false)
		if e != nil {
			return nil, e
		}
		s, e := m123N(m["start"], 0, 1000000000000000)
		if e != nil {
			return nil, e
		}
		t, e := m123N(m["end"], 0, 1000000000000000)
		if e != nil {
			return nil, e
		}
		if t < s || state[id] != nil {
			return m123Err(al.Invalid)
		}
		state[id] = &part{s, t, s, map[int64]bool{}}
		ids = append(ids, id)
	}
	rows := []any{}
	for i, x := range acks {
		if ctx.Err() != nil {
			return m123Err(al.Canceled)
		}
		m, e := m123Row(x, "partition", "offset")
		if e != nil {
			return nil, e
		}
		id, e := m123ID(m["partition"], false)
		if e != nil {
			return nil, e
		}
		o, e := m123N(m["offset"], 0, 1000000000000000)
		if e != nil {
			return nil, e
		}
		p := state[id]
		s := "unknown_partition"
		var next any
		if p != nil {
			switch {
			case o < p.first || o >= p.end:
				s = "out_of_range"
			case o < p.next || p.pending[o]:
				s = "duplicate"
			default:
				p.pending[o] = true
				s = "accepted"
				for p.pending[p.next] {
					delete(p.pending, p.next)
					p.next++
				}
			}
			next = p.next
		}
		rows = append(rows, al.Inputs{"ordinal": int64(i), "status": s, "next": next})
	}
	final := []any{}
	sort.Strings(ids)
	for _, id := range ids {
		p := state[id]
		ks := []int64{}
		for k := range p.pending {
			ks = append(ks, k)
		}
		sort.Slice(ks, func(i, j int) bool { return ks[i] < ks[j] })
		pending := []any{}
		for _, k := range ks {
			pending = append(pending, k)
		}
		final = append(final, al.Inputs{"partition": id, "next": p.next, "pending": pending, "complete": p.next == p.end})
	}
	return al.Inputs{"acks": rows, "partitions": final}, nil
}
func m123Dedup(ctx context.Context, in al.Inputs) (any, error) {
	if e := m123Start(ctx, in, 2); e != nil {
		return nil, e
	}
	a, e := m123Array(in["events"], 0, 256)
	if e != nil {
		return nil, e
	}
	ttl, e := m123N(in["ttl"], 1, 1000000000000000)
	if e != nil {
		return nil, e
	}
	type entry struct {
		digest string
		expiry int64
	}
	state := map[string]entry{}
	now := int64(-1000000000000000)
	rows := []any{}
	for i, x := range a {
		if ctx.Err() != nil {
			return m123Err(al.Canceled)
		}
		m, e := m123Row(x, "key", "digest", "at")
		if e != nil {
			return nil, e
		}
		k, e := m123ID(m["key"], false)
		if e != nil {
			return nil, e
		}
		d, e := m123ID(m["digest"], false)
		if e != nil {
			return nil, e
		}
		t, e := m123Tick(m["at"])
		if e != nil {
			return nil, e
		}
		if t < now {
			return m123Err(al.Invalid)
		}
		now = t
		v, ok := state[k]
		s := "accepted"
		if ok && t < v.expiry {
			if d == v.digest {
				s = "duplicate"
			} else {
				s = "conflict"
			}
		} else {
			v = entry{d, t + ttl}
			state[k] = v
		}
		rows = append(rows, al.Inputs{"ordinal": int64(i), "status": s, "expiry": v.expiry})
	}
	return al.Inputs{"events": rows}, nil
}
func m123Fanout(ctx context.Context, in al.Inputs) (any, error) {
	if e := m123Start(ctx, in, 2); e != nil {
		return nil, e
	}
	raw, e := m123Array(in["subscriptions"], 0, 128)
	if e != nil {
		return nil, e
	}
	topics, e := m123Array(in["topics"], 0, 256)
	if e != nil {
		return nil, e
	}
	type sub struct {
		member, group string
		filter        []string
	}
	subs := []sub{}
	seen := map[[3]string]bool{}
	for _, x := range raw {
		m, e := m123Row(x, "member", "group", "filter")
		if e != nil {
			return nil, e
		}
		u, e := m123ID(m["member"], false)
		if e != nil {
			return nil, e
		}
		g, e := m123ID(m["group"], true)
		if e != nil {
			return nil, e
		}
		f, e := m123Topic(m["filter"], true)
		if e != nil {
			return nil, e
		}
		k := [3]string{u, g, strings.Join(f, "/")}
		if seen[k] {
			return m123Err(al.Invalid)
		}
		seen[k] = true
		subs = append(subs, sub{u, g, f})
	}
	cursor := map[string]string{}
	rows := []any{}
	for i, x := range topics {
		if ctx.Err() != nil {
			return m123Err(al.Canceled)
		}
		t, e := m123Topic(x, false)
		if e != nil {
			return nil, e
		}
		groups := map[string]map[string]bool{}
		for _, s := range subs {
			if m123Matches(s.filter, t) {
				if groups[s.group] == nil {
					groups[s.group] = map[string]bool{}
				}
				groups[s.group][s.member] = true
			}
		}
		names := []string{}
		for g := range groups {
			names = append(names, g)
		}
		sort.Strings(names)
		ordinary, shared := []any{}, []any{}
		for _, g := range names {
			members := []string{}
			for u := range groups[g] {
				members = append(members, u)
			}
			sort.Strings(members)
			if g == "" {
				for _, u := range members {
					ordinary = append(ordinary, u)
				}
			} else {
				j := sort.SearchStrings(members, cursor[g])
				for j < len(members) && members[j] <= cursor[g] {
					j++
				}
				if j == len(members) {
					j = 0
				}
				u := members[j]
				cursor[g] = u
				shared = append(shared, al.Inputs{"group": g, "member": u})
			}
		}
		rows = append(rows, al.Inputs{"ordinal": int64(i), "ordinary": ordinary, "shared": shared})
	}
	return al.Inputs{"deliveries": rows}, nil
}
func m123Fence(ctx context.Context, in al.Inputs) (any, error) {
	if e := m123Start(ctx, in, 1); e != nil {
		return nil, e
	}
	a, e := m123Array(in["events"], 0, 256)
	if e != nil {
		return nil, e
	}
	type part struct {
		owner              string
		generation, offset int64
		hasOffset          bool
	}
	state := map[string]part{}
	now := int64(-1000000000000000)
	rows := []any{}
	for i, x := range a {
		if ctx.Err() != nil {
			return m123Err(al.Canceled)
		}
		m, e := m123Row(x, "partition", "consumer", "generation", "at", "kind", "offset")
		if e != nil {
			return nil, e
		}
		id, e := m123ID(m["partition"], false)
		if e != nil {
			return nil, e
		}
		u, e := m123ID(m["consumer"], false)
		if e != nil {
			return nil, e
		}
		g, e := m123N(m["generation"], 1, 1000000000000000)
		if e != nil {
			return nil, e
		}
		t, e := m123Tick(m["at"])
		if e != nil {
			return nil, e
		}
		if t < now {
			return m123Err(al.Invalid)
		}
		now = t
		k, e := m123ID(m["kind"], false)
		if e != nil {
			return nil, e
		}
		o, e := m123N(m["offset"], -1, 1000000000000000)
		if e != nil {
			return nil, e
		}
		if k == "commit" {
			if o < 0 {
				return m123Err(al.Invalid)
			}
		} else if (k != "grant" && k != "revoke") || o != -1 {
			return m123Err(al.Invalid)
		}
		p := state[id]
		s := "fenced"
		switch k {
		case "grant":
			if p.owner == "" && g > p.generation {
				p.owner = u
				p.generation = g
				s = "granted"
			} else if p.owner == u && p.generation == g {
				s = "repeat_grant"
			}
		case "revoke":
			if p.owner == u && p.generation == g {
				p.owner = ""
				s = "revoked"
			}
		case "commit":
			if p.owner == u && p.generation == g {
				if p.hasOffset && o < p.offset {
					s = "offset_regression"
				} else if p.hasOffset && o == p.offset {
					s = "repeat_commit"
				} else {
					p.offset = o
					p.hasOffset = true
					s = "committed"
				}
			}
		}
		state[id] = p
		rows = append(rows, al.Inputs{"ordinal": int64(i), "status": s})
	}
	ids := []string{}
	for id := range state {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	final := []any{}
	for _, id := range ids {
		p := state[id]
		var u, o any
		if p.owner != "" {
			u = p.owner
		}
		if p.hasOffset {
			o = p.offset
		}
		final = append(final, al.Inputs{"partition": id, "owner": u, "generation": p.generation, "offset": o})
	}
	return al.Inputs{"events": rows, "partitions": final}, nil
}
