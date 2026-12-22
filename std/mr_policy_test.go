package std

import (
	"context"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func mrFixture() al.Inputs {
	head := strings.Repeat("b", 40)
	return al.Inputs{
		"rule": al.Inputs{
			"id": "owner-config", "revision": int64(7), "enabled": true, "source": "synthetic-dm",
			"sender": "synthetic-sender", "instance": "synthetic-forge", "project": int64(214),
			"target": "release/main", "reviewer": "synthetic-reviewer", "expires_ms": int64(1_000_001),
		},
		"event": al.Inputs{
			"id": "synthetic-delivery", "rule_id": "owner-config", "rule_revision": int64(7),
			"authenticated": true, "direct": true, "source": "synthetic-dm", "sender": "synthetic-sender",
			"instance": "synthetic-forge", "project": int64(214), "iid": int64(19), "observed_head": head,
		},
		"current": al.Inputs{
			"verified": true, "instance": "synthetic-forge", "project": int64(214), "iid": int64(19),
			"head": head, "target": "release/main", "state": "open", "draft": false, "ready": true,
			"observed_ms": int64(700_000), "now_ms": int64(1_000_000),
		},
		"prior": al.Inputs{
			"instance": "synthetic-forge", "project": int64(214), "iid": int64(19),
			"head": head, "reviewer": "synthetic-reviewer", "state": "none",
		},
	}
}

func TestSyntheticMRPolicyDecision(t *testing.T) {
	var r al.Registry
	if err := registerMRPolicy(&r); err != nil {
		t.Fatal(err)
	}
	const operation = "review.mr_policy_decide@1.0.0"
	s := r.Snapshot()
	atom, ok := s.Lookup(operation)
	if !ok || atom.Effect != al.Pure || len(atom.Capabilities) != 0 {
		t.Fatalf("not a pure bounded policy operation: %v %v", atom, ok)
	}
	c := al.Compiler{Atoms: s}
	for _, tc := range []struct {
		name, object, key string
		value             any
		decision, reason  string
		code              al.Code
	}{
		{name: "direct-mr-with-no-message-source-field", decision: "eligible", reason: "rule_matched"},
		{"unauthenticated", "event", "authenticated", false, "deny", "transport_not_authorized", ""},
		{"not-a-direct-message", "event", "direct", false, "deny", "transport_not_authorized", ""},
		{"disabled", "rule", "enabled", false, "deny", "rule_disabled", ""},
		{"exact-expiry", "rule", "expires_ms", int64(1_000_000), "deny", "rule_expired", ""},
		{"rule-revision-changed", "event", "rule_revision", int64(6), "deny", "rule_revision_mismatch", ""},
		{"rule-id-changed", "event", "rule_id", "other", "deny", "rule_revision_mismatch", ""},
		{"similar-source-not-equal", "event", "source", "Synthetic-dm", "deny", "rule_scope_mismatch", ""},
		{"sender-not-equal", "event", "sender", "other", "deny", "rule_scope_mismatch", ""},
		{"wrong-project", "event", "project", int64(215), "deny", "rule_scope_mismatch", ""},
		{"wrong-instance", "event", "instance", "other-forge", "deny", "rule_scope_mismatch", ""},
		{"stale-by-one-ms", "current", "observed_ms", int64(699_999), "manual", "evidence_not_current", ""},
		{"future-by-one-ms", "current", "observed_ms", int64(1_000_001), "manual", "evidence_not_current", ""},
		{"unverified-evidence", "current", "verified", false, "manual", "evidence_not_current", ""},
		{"wrong-mr", "current", "iid", int64(20), "deny", "resource_scope_mismatch", ""},
		{"wrong-target", "current", "target", "release/main2", "deny", "resource_scope_mismatch", ""},
		{"closed", "current", "state", "closed", "deny", "resource_not_open", ""},
		{"current-head-changed", "current", "head", strings.Repeat("c", 40), "manual", "head_not_current", ""},
		{"missing-not-observed", "event", "observed_head", "", "manual", "head_not_current", ""},
		{"prior-applied-at-head", "prior", "state", "applied", "deny", "already_applied", ""},
		{"prior-pending", "prior", "state", "pending", "manual", "prior_needs_reconciliation", ""},
		{"prior-unresolved", "prior", "state", "unknown", "manual", "prior_needs_reconciliation", ""},
		{"prior-for-another-reviewer", "prior", "reviewer", "other-reviewer", "manual", "prior_scope_mismatch", ""},
		{"prior-for-another-head", "prior", "head", strings.Repeat("c", 40), "manual", "prior_scope_mismatch", ""},
		{"draft", "current", "draft", true, "manual", "readiness_not_confirmed", ""},
		{"not-ready", "current", "ready", false, "manual", "readiness_not_confirmed", ""},
		{"unsupported-message-text", "event", "text", "", "", "", al.Invalid},
		{"positive-id-required", "event", "iid", int64(0), "", "", al.Invalid},
		{"rule-selector-not-a-pattern", "rule", "target", "*", "", "", al.Invalid},
		{"invalid-head", "current", "head", strings.Repeat("F", 40), "", "", al.Invalid},
		{"invalid-clock", "current", "now_ms", int64(253402300800000), "", "", al.Invalid},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := mrFixture()
			if tc.object != "" {
				in[tc.object].(al.Inputs)[tc.key] = tc.value
			}
			got, err := c.Invoke(context.Background(), operation, in, al.Limits{Bytes: 16384})
			if tc.code != "" {
				if !al.Is(err, tc.code) || got != nil {
					t.Fatalf("got %v / %v, want error %s", got, err, tc.code)
				}
				return
			}
			want := al.Inputs{"decision": tc.decision, "reason": tc.reason}
			if err != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("got %v / %v, want %v", got, err, want)
			}
		})
	}

	// The durable host binds prior evidence to the revision and reviewer,
	// not to message delivery ID. A second delivery cannot reset it.
	repeat := mrFixture()
	repeat["event"].(al.Inputs)["id"] = "different-delivery"
	repeat["prior"].(al.Inputs)["state"] = "applied"
	got, err := c.Invoke(context.Background(), operation, repeat, al.Limits{Bytes: 16384})
	if err != nil || !reflect.DeepEqual(got, al.Inputs{"decision": "deny", "reason": "already_applied"}) {
		t.Fatalf("new delivery changed the decision: %v %v", got, err)
	}
}
