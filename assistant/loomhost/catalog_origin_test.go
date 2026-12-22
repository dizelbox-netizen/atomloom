package main

import (
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestCatalogOriginsMatchExactCompilerSnapshots(t *testing.T) {
	s := newService()
	r := postJSON(t, s, "/v2", al.Inputs{"protocol": 2, "action": "catalog", "request_id": "origins"}, 200)["result"].(al.Inputs)
	origins := r["origins"].(al.Inputs)
	if len(origins) != len(s.catalog.Catalog()) {
		t.Fatalf("missing or extra versions in origins: %d", len(origins))
	}
	for _, atom := range s.catalog.Catalog() {
		want := "assistant"
		if _, ok := s.connectors.compiler.Atoms.Lookup(atom.Key()); ok {
			want = "library"
		}
		if origins[atom.Key()] != want {
			t.Errorf("wrong registry for %q", atom.Key())
		}
	}
	if origins["text.trim@1.0.0"] != "library" || origins["browser.open@1.0.0"] != "assistant" ||
		origins["assistant.match_channel@1.0.0"] != "assistant" || origins["http.get@1.0.0"] != nil {
		t.Fatalf("registry boundaries changed")
	}
}

func TestValidationReportsOnlyResolvedOrigins(t *testing.T) {
	s := newService()
	f := al.New("inventory", al.Ports{"value": al.String})
	f.Outputs["raw"] = f.Add("in", "text.trim@1.0.0", al.Args{"text": al.Ref("inputs.value")})
	f.Outputs["local"] = f.Add("stats", "assistant.statuses@1.0.0", al.Args{})
	q := al.Inputs{"protocol": 2, "action": "validate", "request_id": "origins", "document": f}
	data := postJSON(t, s, "/v2", q, 200)["result"].(al.Inputs)
	origins := data["origins"].(al.Inputs)
	if len(origins) != 2 || origins["text.trim@1.0.0"] != "library" || origins["assistant.statuses@1.0.0"] != "assistant" {
		t.Fatalf("incomplete or unrelated targets: %v", origins)
	}
}
