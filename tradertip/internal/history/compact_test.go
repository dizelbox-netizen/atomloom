package history

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

func packed(t *testing.T, text string) []byte {
	t.Helper()
	var out bytes.Buffer
	w := gzip.NewWriter(&out)
	if _, e := w.Write([]byte(text)); e != nil {
		t.Fatal(e)
	}
	if e := w.Close(); e != nil {
		t.Fatal(e)
	}
	return out.Bytes()
}
func config(raw []byte) Config {
	return Config{Ticker: "SBER", SHA256: digest(raw), VolumeUnit: "shares", Session: Session,
		From: time.Date(2022, 1, 10, 0, 0, 0, 0, msk), Until: time.Date(2022, 1, 11, 0, 0, 0, 0, msk), TargetMinutes: 5}
}
func row(at string, open, high, low, close, volume int) string {
	return fmt.Sprintf(`{"b":%q,"o":%d,"h":%d,"l":%d,"c":%d,"v":%d}`, at, open, high, low, close, volume)
}
func minute(at string) string { return row("2022-01-10 "+at, 100, 103, 99, 101, 10) }

func TestCompactHandCalculatedClosedAggregationAndCoverage(t *testing.T) {
	rows := []string{minute("09:59"), minute("10:00"), row("2022-01-10 10:01", 101, 108, 98, 104, 20), minute("10:02"), minute("10:03"), row("2022-01-10 10:04", 102, 106, 100, 105, 30), minute("10:05"), minute("10:07"), minute("18:00")}
	raw := packed(t, "["+strings.Join(rows, ",")+"]")
	cs, a, e := LoadCompactGzip(bytes.NewReader(raw), config(raw))
	if e != nil || len(cs) != 1 {
		t.Fatalf("aggregation: %+v %v", a, e)
	}
	c := cs[0]
	if c.Open != 100 || c.High != 108 || c.Low != 98 || c.Close != 105 || c.Volume != 80 || c.Begin.Hour() != 10 || c.Begin.Minute() != 0 {
		t.Fatal("manual OHLCV mismatch", c)
	}
	if a.SourceRows != 9 || a.SelectedRows != 7 || a.OutsideSession != 2 || a.MissingObservedSlots != 473 || a.ExpectedBuckets != 96 || a.MissingWholeBuckets != 94 || len(a.Sessions) != 1 || len(a.Incomplete) != 1 || a.Incomplete[0].Observed != 2 || a.Coverage.LatestAvailableAt != c.Begin.Add(5*time.Minute) || a.EconomicsValidated || a.LiveAuthorized {
		t.Fatal("coverage or authority mismatch", a)
	}
	encoded, _ := json.Marshal(cs)
	if a.CandlesSHA256 != digest(encoded) || a.SourceSHA256 != digest(raw) {
		t.Fatal("identity missing")
	}
}

func TestCompactRejectsInvalidRowsWithoutPartialOutput(t *testing.T) {
	valid := minute("10:00")
	for name, bad := range map[string]string{
		"duplicate":         valid,
		"unordered":         minute("09:59"),
		"invalid_date":      strings.Replace(minute("10:01"), "2022-01-10", "2022-02-30", 1),
		"offset":            strings.Replace(minute("10:01"), "10:01", "10:01+03:00", 1),
		"seconds":           strings.Replace(minute("10:01"), "10:01", "10:01:01", 1),
		"low_above_close":   row("2022-01-10 10:01", 100, 103, 102, 101, 10),
		"high_below_open":   row("2022-01-10 10:01", 104, 103, 99, 101, 10),
		"negative_volume":   row("2022-01-10 10:01", 100, 103, 99, 101, -1),
		"fractional_volume": strings.Replace(minute("10:01"), `"v":10`, `"v":1.00000000000000001`, 1),
		"large_volume":      strings.Replace(minute("10:01"), `"v":10`, `"v":9007199254740993`, 1),
		"null_volume":       strings.Replace(minute("10:01"), `"v":10`, `"v":null`, 1),
		"string_volume":     strings.Replace(minute("10:01"), `"v":10`, `"v":"10"`, 1),
		"missing_price":     strings.Replace(minute("10:01"), `"o":100,`, "", 1),
		"duplicate_key":     strings.Replace(minute("10:01"), `"o":100`, `"o":100,"o":101`, 1),
		"unknown_key":       strings.Replace(minute("10:01"), `"o":100`, `"o":100,"lot":1`, 1),
		"nonfinite":         strings.Replace(minute("10:01"), `"o":100`, `"o":1e999`, 1),
	} {
		t.Run(name, func(t *testing.T) {
			raw := packed(t, "["+valid+","+bad+"]")
			cs, a, e := LoadCompactGzip(bytes.NewReader(raw), config(raw))
			if e == nil || len(cs) != 0 || a.Status != "REJECTED" || a.Reason == "" {
				t.Fatal("invalid source accepted", a, e)
			}
		})
	}
}

func TestCompactRejectsSnapshotIdentityFooterAndTrailingContent(t *testing.T) {
	valid := "[" + minute("10:00") + "]"
	good := packed(t, valid)
	badFooter := append([]byte(nil), good...)
	badFooter[len(badFooter)-8] ^= 1
	for name, raw := range map[string][]byte{
		"hash":              good,
		"footer":            badFooter,
		"truncated":         good[:len(good)-3],
		"trailing_json":     packed(t, valid+` {"x":1}`),
		"second_gzip_array": append(append([]byte(nil), good...), good...),
		"not_array":         packed(t, `{}`),
		"empty":             packed(t, `[]`),
	} {
		t.Run(name, func(t *testing.T) {
			c := config(raw)
			if name == "hash" {
				c.SHA256 = strings.Repeat("0", 64)
			}
			cs, a, e := LoadCompactGzip(bytes.NewReader(raw), c)
			if e == nil || cs != nil || a.Status != "REJECTED" {
				t.Fatal("invalid snapshot accepted", a, e)
			}
		})
	}
}

func TestCompactExplicitBoundariesUnitsAndNoWholeSessionImputation(t *testing.T) {
	raw := packed(t, "["+strings.Join([]string{row("2022-01-09 10:00", 100, 101, 99, 100, 0), minute("10:00"), row("2022-01-11 10:00", 100, 101, 99, 100, 0)}, ",")+"]")
	c := config(raw)
	c.TargetMinutes = 1
	cs, a, e := LoadCompactGzip(bytes.NewReader(raw), c)
	if e != nil || len(cs) != 1 || a.BeforeWindow != 1 || a.AfterWindow != 1 || len(a.Sessions) != 1 || a.Sessions[0].MissingSlots != 479 {
		t.Fatal("window/zero volume mismatch", a, e)
	}
	for _, change := range []func(*Config){
		func(c *Config) { c.VolumeUnit = "lots" },
		func(c *Config) { c.VolumeUnit = "" },
		func(c *Config) { c.Session = "" },
		func(c *Config) { c.From = time.Time{} },
		func(c *Config) { c.Until = c.From },
		func(c *Config) { c.Until = c.Until.Add(-time.Minute) },
		func(c *Config) { c.TargetMinutes = 7 },
		func(c *Config) { c.Ticker = "../SBER" },
	} {
		bad := c
		change(&bad)
		if out, _, e := LoadCompactGzip(bytes.NewReader(raw), bad); e == nil || out != nil {
			t.Fatal("missing declaration accepted", bad)
		}
	}
}

func TestCompactIncompleteBucketCannotBecomeFutureFilledCandle(t *testing.T) {
	rows := []string{minute("10:00"), minute("10:01"), minute("10:02"), minute("10:04"), minute("10:05"), minute("10:06"), minute("10:07"), minute("10:08"), minute("10:09")}
	raw := packed(t, "["+strings.Join(rows, ",")+"]")
	cs, a, e := LoadCompactGzip(bytes.NewReader(raw), config(raw))
	if e != nil || len(cs) != 1 || cs[0].Begin.Minute() != 5 || len(a.Incomplete) != 1 || a.Incomplete[0].Observed != 4 {
		t.Fatal("missing minute manufactured", a, e)
	}
	// Future observations are excluded and do not change the historical OHLCV.
	future := packed(t, "["+strings.Join(rows, ",")+","+row("2022-01-11 10:00", 200, 201, 199, 200, 100)+"]")
	other, _, e := LoadCompactGzip(bytes.NewReader(future), config(future))
	x, _ := json.Marshal(cs)
	y, _ := json.Marshal(other)
	if e != nil || !bytes.Equal(x, y) {
		t.Fatal("future altered historical candles", e)
	}
}

func TestCompactExactVolumeAndAggregateOverflow(t *testing.T) {
	for text, want := range map[string]int64{"1e3": 1000, "10.00": 10, "0": 0, "9007199254740991": 9007199254740991} {
		v, ok := shares(json.RawMessage(text))
		if !ok || v != want {
			t.Fatal(text, v, ok)
		}
	}
	for _, text := range []string{"1.00000000000000001", "9007199254740992", "1e9999999", "0.1", "null", "\"1\""} {
		if _, ok := shares(json.RawMessage(text)); ok {
			t.Fatal("inexact quantity accepted", text)
		}
	}
	rows := []string{}
	for i := 0; i < 5; i++ {
		rows = append(rows, strings.Replace(minute(fmt.Sprintf("10:0%d", i)), `"v":10`, `"v":9007199254740990`, 1))
	}
	raw := packed(t, "["+strings.Join(rows, ",")+"]")
	cs, a, e := LoadCompactGzip(bytes.NewReader(raw), config(raw))
	if e == nil || cs != nil || !strings.Contains(a.Reason, "aggregate share volume") {
		t.Fatal("aggregate overflow accepted", a, e)
	}
}
