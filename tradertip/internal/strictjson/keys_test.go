package strictjson

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestCheckRejectsExactASCIICaseAndUnicodeSimpleFoldDuplicates(t *testing.T) {
	for _, raw := range []string{`{"fee":1,"fee":2}`, `{"fee":1,"FEE":2}`, `{"shares":1,"ſhares":2}`, `{"k":1,"K":2}`, `{"nested":{"source":1,"ſource":2}}`} {
		if err := Check([]byte(raw)); err == nil {
			t.Fatalf("ambiguous keys accepted: %s", raw)
		}
	}
	var decoded struct {
		Shares int `json:"shares"`
	}
	if json.Unmarshal([]byte(`{"shares":1,"ſhares":2}`), &decoded) != nil || decoded.Shares != 2 {
		t.Fatal("test does not reproduce encoding/json's Unicode field alias")
	}
}

func TestCheckKeepsSeparateObjectScopesAndExactNumericTokens(t *testing.T) {
	for _, raw := range []string{`{"id":1,"nested":{"id":2}}`, `[{"fee":1},{"fee":2}]`, `{"data":[1e1000000,9223372036854775807]}`, `null`} {
		if err := Check([]byte(raw)); err != nil {
			t.Fatalf("unambiguous JSON rejected: %s %v", raw, err)
		}
	}
}

func TestCheckBoundsNestingAndRejectsTrailingOrBrokenDocuments(t *testing.T) {
	valid := strings.Repeat("[", 32) + "0" + strings.Repeat("]", 32)
	if err := Check([]byte(valid)); err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{"[" + valid + "]", `{} {}`, `{"x":`, ``} {
		if err := Check([]byte(raw)); err == nil {
			t.Fatal("unbounded, trailing or incomplete JSON accepted")
		}
	}
}
