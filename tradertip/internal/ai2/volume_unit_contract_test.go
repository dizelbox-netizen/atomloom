package ai2

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
	"tradertip/internal/moex"
)

func TestVolumeContractCSVRejectsBeforeReplacingShares(t *testing.T) {
	p := filepath.Join(t.TempDir(), "synthetic.csv")
	old := []byte("existing canonical share dataset\n")
	if err := os.WriteFile(p, old, 0600); err != nil {
		t.Fatal(err)
	}
	b := moex.Candle{Begin: time.Date(2020, 1, 2, 10, 0, 0, 0, time.UTC), Open: 100, High: 100, Low: 100, Close: 100, Volume: 7}
	if f := reflect.ValueOf(&b).Elem().FieldByName("VolumeUnit"); f.IsValid() {
		f.SetString("lots")
	}
	err := WriteCSV(p, []moex.Candle{b})
	after, readErr := os.ReadFile(p)
	if err == nil || readErr != nil || string(after) != string(old) {
		t.Fatal("CSV export erased lot units or replaced canonical data", err, readErr, string(after))
	}
}
