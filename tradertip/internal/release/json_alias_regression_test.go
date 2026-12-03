package release

import (
	"encoding/json"
	"strings"
	"testing"
)

// This file also runs unchanged against the frozen pre-fix source.
func TestReleaseJSONAliasRegression(t *testing.T) {
	for _, text := range []string{
		`{"scope":"LIVE","Scope":"AI2_SANDBOX"}`,
		`{"status":"REJECTED","ſtatus":"VALIDATED_OOS"}`,
		`{"binding":{"codeSHA256":"first","CODESHA256":"second"}}`,
	} {
		if CheckJSON([]byte(text)) == nil {
			t.Fatal("Go-equivalent keys accepted as distinct review fields", text)
		}
	}
}

func TestReleaseCertificateAliasRegression(t *testing.T) {
	r, _, key := releaseFixture(t)
	c, err := Sign(r, key)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	ambiguous := strings.Replace(string(raw), `"status":"VALIDATED_OOS"`, `"status":"REJECTED","Status":"VALIDATED_OOS"`, 1)
	if ambiguous == string(raw) {
		t.Fatal("fixture did not introduce alias")
	}
	if _, err := Decode([]byte(ambiguous)); err == nil {
		t.Fatal("certificate decoder accepted conflicting review labels")
	}
}
