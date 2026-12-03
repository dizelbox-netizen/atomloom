package behavior

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestBehaviorSourceRegressionLegacyLoaderRejectsUnsafePassports(t *testing.T) {
	f, _ := draftFixture(t)
	original, err := json.Marshal(f)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"duplicate", "null-passport", "future", "unknown"} {
		t.Run(name, func(t *testing.T) {
			raw := append([]byte(nil), original...)
			var doc map[string]json.RawMessage
			if json.Unmarshal(raw, &doc) != nil {
				t.Fatal("fixture")
			}
			switch name {
			case "duplicate":
				raw = append([]byte(`{"schema":"discarded",`), raw[1:]...)
			case "null-passport":
				doc["tickers"] = json.RawMessage(`{"FIXTURE":null}`)
				raw, _ = json.Marshal(doc)
			case "future":
				doc["built"], _ = json.Marshal(time.Now().AddDate(1, 0, 0))
				raw, _ = json.Marshal(doc)
			case "unknown":
				doc["unreviewed"] = json.RawMessage(`true`)
				raw, _ = json.Marshal(doc)
			}
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "stock-behavior.json"), raw, 0600); err != nil {
				t.Fatal(err)
			}
			if Load(dir) != nil {
				t.Fatal("unsafe source silently accepted")
			}
		})
	}
}
