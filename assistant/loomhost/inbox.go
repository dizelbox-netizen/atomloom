package main

import (
	"context"
	"regexp"
	"slices"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/event"
)

var projectPattern = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]*(/[A-Za-z0-9_][A-Za-z0-9_.-]*)+$`)
var iidPattern = regexp.MustCompile(`^[1-9][0-9]{0,11}$`)

func matches(list any, value any) bool {
	xs, ok := list.([]any)
	s, valid := value.(string)
	return ok && valid && s != "" && slices.Contains(xs, any(s))
}

// The v1 plan remains pinned for installed rules. V2 asks the authenticated
// inbox worker for a receipt at each operation instead.
func registerInbox(r *al.Registry) {
	registerApprovalSteps(r)
	add := func(name string, ports al.Ports, out al.Kind, fn func(al.Inputs) (any, error)) {
		if err := r.Register(al.Func{Descriptor: al.Spec{Name: "assistant." + name, Version: "1.0.0", Inputs: ports, Output: out, Effect: al.Pure},
			Apply: func(_ context.Context, in al.Inputs) (any, error) { return fn(in) }}); err != nil {
			panic(err)
		}
	}
	for _, field := range []string{"channel", "sender", "repository"} {
		add("match_"+field, al.Ports{"event": al.Object, "policy": al.Object}, al.Bool, func(in al.Inputs) (any, error) {
			e, err := event.Parse(in["event"].(al.Inputs))
			if err != nil {
				return nil, err
			}
			if e.Source != "urn:assistant:chatzone" || e.Type != "inbox.message.v1" {
				return false, nil
			}
			d, p := e.Data, in["policy"].(al.Inputs)
			switch field {
			case "channel":
				switch d["channel_type"] {
				case "direct":
					return p["direct"] == true && d["scope"] == "personal", nil
				case "open", "private":
					return d["scope"] == "work" && matches(p["channels"], d["channel"]), nil
				}
			case "sender":
				id, _ := d["sender"].(string)
				return p["team"] == "oms-local" && id != "" && id != p["owner_id"] && matches(p["member_ids"], id), nil
			case "repository":
				project, _ := d["repository"].(string)
				iid, _ := d["iid"].(string)
				return d["request"] == true && projectPattern.MatchString(project) && !strings.Contains(project, "..") &&
					iidPattern.MatchString(iid) && matches(p["repositories"], project) &&
					d["url"] == "https://gitlab.ozon.ru/"+project+"/-/merge_requests/"+iid, nil
			}
			return false, nil
		})
	}
	add("approval_plan", al.Ports{"channel": al.Bool, "sender": al.Bool, "repository": al.Bool}, al.Array, func(in al.Inputs) (any, error) {
		if in["channel"] == true && in["sender"] == true && in["repository"] == true {
			return []string{"safari.approve", "chatzone.approved", "inbox.resolve"}, nil
		}
		return []string{}, nil
	})
}
