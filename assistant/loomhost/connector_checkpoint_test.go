package main

import (
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

// An owner response must resume the exact connector set that asked the
// question, even if other versions already exist in the same warm cache.
func TestConnectorCheckpointBindsResolvedRevisions(t *testing.T) {
	s := newService()
	part, first := registerConnector(t, s, "trim")
	_, other := registerConnector(t, s, "other")
	rotated := first
	rotated.Config.Revision = strings.Repeat("d", 64)
	put := bridgeCall("connector_put")
	put["config"], put["expect_plan"], put["document"] = rotated.Config, rotated.Hash, part
	postJSON(t, s, "/v2", put, 200)

	f := al.New("prompt", al.Ports{"text": al.String})
	trim := f.Add("trim", "text.trim@1.0.0", al.Args{"text": al.Ref("inputs.text")})
	f.Outputs["answer"] = f.Add("review", "assistant.owner@1.0.0", al.Args{"request": trim})
	q := bridgeCall("validate")
	q["document"], q["connectors"] = f, []connectorPin{first, other}
	q["expect_plan"] = postJSON(t, s, "/v2", q, 200)["result"].(al.Inputs)["hash"]
	q["action"], q["run"], q["input"] = "run", "same-run", al.Inputs{"text": "  example  "}
	waiting := postJSON(t, s, "/v2", q, 200)["result"].(al.Inputs)
	if waiting["status"] != "waiting" || waiting["checkpoint"] == nil {
		t.Fatal(waiting)
	}
	q["checkpoint"], q["answers"] = waiting["checkpoint"], al.Inputs{"review": "yes"}
	for name, pins := range map[string][]connectorPin{
		"rotation": {rotated, other}, "removed": {first}, "unbound": nil,
	} {
		t.Run(name, func(t *testing.T) {
			if pins == nil {
				delete(q, "connectors")
			} else {
				q["connectors"] = pins
			}
			rejectConnector(t, s, q, "conflict")
		})
	}
	q["connectors"] = []connectorPin{other, first, other}
	resumed := postJSON(t, s, "/v2", q, 200)["result"].(al.Inputs)
	if resumed["status"] != "succeeded" || resumed["outputs"].(al.Inputs)["answer"] != "yes" {
		t.Fatal(resumed)
	}
}
