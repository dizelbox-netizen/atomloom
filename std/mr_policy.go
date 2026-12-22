package std

import (
	"regexp"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	mrEvidenceTTLMillis = int64(300_000)
	mrLatestUnixMillis  = int64(253402300799999)
)

var (
	mrIdentifier = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:-]{0,127}$`)
	mrTarget     = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_./-]{0,127}$`)
	mrHead       = regexp.MustCompile(`^([0-9a-f]{40}|[0-9a-f]{64})$`)
)

type mrRule struct {
	id, source, sender, instance, target, reviewer string
	revision, project, expires                     int64
	enabled                                        bool
}

type mrEvent struct {
	id, rule, source, sender, instance, observedHead string
	ruleRevision, project, iid                       int64
	authenticated, direct                            bool
}

type mrCurrent struct {
	instance, head, target, state string
	project, iid, observed, now   int64
	verified, draft, ready        bool
}

type mrPrior struct {
	instance, head, reviewer, state string
	project, iid                    int64
}

func mrRecord(in al.Inputs, key string, expectedFields int) (al.Inputs, bool) {
	value, ok := in[key].(al.Inputs)
	return value, ok && len(value) == expectedFields
}

type mrReader struct {
	object al.Inputs
	valid  bool
}

func (r *mrReader) token(key string, pattern *regexp.Regexp, emptyOK bool) string {
	v, ok := r.object[key].(string)
	r.valid = r.valid && ok && ((emptyOK && v == "") || (len(v) <= 128 && pattern.MatchString(v)))
	return v
}

func (r *mrReader) positive(key string) int64 {
	v, ok := r.object[key].(int64)
	r.valid = r.valid && ok && v > 0
	return v
}

func (r *mrReader) timestamp(key string) int64 {
	v := r.positive(key)
	r.valid = r.valid && v <= mrLatestUnixMillis
	return v
}

func (r *mrReader) boolean(key string) bool {
	v, ok := r.object[key].(bool)
	r.valid = r.valid && ok
	return v
}

func (r *mrReader) oneOf(key string, values ...string) string {
	v, ok := r.object[key].(string)
	if ok {
		for _, candidate := range values {
			if v == candidate {
				return v
			}
		}
	}
	r.valid = false
	return v
}

func readMRPolicy(in al.Inputs) (mrRule, mrEvent, mrCurrent, mrPrior, bool) {
	ro, rok := mrRecord(in, "rule", 10)
	eo, eok := mrRecord(in, "event", 11)
	co, cok := mrRecord(in, "current", 11)
	po, pok := mrRecord(in, "prior", 6)
	r, e, c, p := mrReader{ro, rok}, mrReader{eo, eok}, mrReader{co, cok}, mrReader{po, pok}
	rule := mrRule{
		id: r.token("id", mrIdentifier, false), revision: r.positive("revision"), enabled: r.boolean("enabled"),
		source: r.token("source", mrIdentifier, false), sender: r.token("sender", mrIdentifier, false),
		instance: r.token("instance", mrIdentifier, false), project: r.positive("project"),
		target: r.token("target", mrTarget, false), reviewer: r.token("reviewer", mrIdentifier, false),
		expires: r.timestamp("expires_ms"),
	}
	event := mrEvent{
		id: e.token("id", mrIdentifier, false), rule: e.token("rule_id", mrIdentifier, false),
		ruleRevision: e.positive("rule_revision"), authenticated: e.boolean("authenticated"), direct: e.boolean("direct"),
		source: e.token("source", mrIdentifier, false), sender: e.token("sender", mrIdentifier, false),
		instance: e.token("instance", mrIdentifier, false), project: e.positive("project"), iid: e.positive("iid"),
		observedHead: e.token("observed_head", mrHead, true),
	}
	current := mrCurrent{
		verified: c.boolean("verified"), instance: c.token("instance", mrIdentifier, false),
		project: c.positive("project"), iid: c.positive("iid"), head: c.token("head", mrHead, true),
		target: c.token("target", mrTarget, false), state: c.oneOf("state", "open", "closed", "merged"),
		draft: c.boolean("draft"), ready: c.boolean("ready"), observed: c.timestamp("observed_ms"), now: c.timestamp("now_ms"),
	}
	prior := mrPrior{
		instance: p.token("instance", mrIdentifier, false), project: p.positive("project"), iid: p.positive("iid"),
		head: p.token("head", mrHead, false), reviewer: p.token("reviewer", mrIdentifier, false),
		state: p.oneOf("state", "none", "applied", "pending", "unknown"),
	}
	return rule, event, current, prior, r.valid && e.valid && c.valid && p.valid
}

func registerMRPolicy(r *al.Registry) error {
	return add(r, "review.mr_policy_decide", al.Ports{
		"rule": al.Object, "event": al.Object, "current": al.Object, "prior": al.Object,
	}, al.Object, mrPolicyDecide)
}

// mrPolicyDecide is a literal, local eligibility projection of host-attested
// facts. It authenticates nothing, starts no request, and grants no authority.
// A host must independently authenticate and recheck the rule, head and
// atomic disposition immediately before any separately authorized action.
func mrPolicyDecide(in al.Inputs) (any, error) {
	r, e, c, p, ok := readMRPolicy(in)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	out := func(decision, reason string) (any, error) {
		return al.Inputs{"decision": decision, "reason": reason}, nil
	}
	switch {
	case !e.authenticated || !e.direct:
		return out("deny", "transport_not_authorized")
	case !r.enabled:
		return out("deny", "rule_disabled")
	case c.now >= r.expires:
		return out("deny", "rule_expired")
	case e.rule != r.id || e.ruleRevision != r.revision:
		return out("deny", "rule_revision_mismatch")
	case e.source != r.source || e.sender != r.sender || e.instance != r.instance || e.project != r.project:
		return out("deny", "rule_scope_mismatch")
	case !c.verified || c.observed > c.now || c.now-c.observed > mrEvidenceTTLMillis:
		return out("manual", "evidence_not_current")
	case c.instance != e.instance || c.project != e.project || c.iid != e.iid || c.target != r.target:
		return out("deny", "resource_scope_mismatch")
	case c.state != "open":
		return out("deny", "resource_not_open")
	case c.head == "" || e.observedHead == "" || c.head != e.observedHead:
		return out("manual", "head_not_current")
	case c.draft || !c.ready:
		return out("manual", "readiness_not_confirmed")
	case p.instance != c.instance || p.project != c.project || p.iid != c.iid || p.head != c.head || p.reviewer != r.reviewer:
		return out("manual", "prior_scope_mismatch")
	case p.state == "applied":
		return out("deny", "already_applied")
	case p.state != "none":
		return out("manual", "prior_needs_reconciliation")
	default:
		return out("eligible", "rule_matched")
	}
}
