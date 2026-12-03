package marketmeta

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"
)

const volumeDefinitionFixture = `{"history":{"columns":["name","title","type","precision"],"data":[["VOLUME","Объем сделок за день, штук ценных бумаг","number",0]]}}`
const volumeDailyFixture = `{"history":{"columns":["SECID","BOARDID","TRADEDATE","VOLUME","TRADINGSESSION"],"data":[["A","TQBR","2019-11-05",600,3]]}}`
const volumePageFixture = `{"candles":{"columns":["begin","volume"],"data":[["2019-11-05 09:59:00",100],["2019-11-05 10:00:00",200],["2019-11-05 10:02:00",300]]}}`
const volumeTerminalFixture = `{"candles":{"columns":["begin","volume"],"data":[]}}`

func volumeInputFixture() VolumeSourceInput {
	return VolumeSourceInput{Ticker: "A", Day: "2019-11-05", Definition: []byte(volumeDefinitionFixture), Daily: []byte(volumeDailyFixture), Pages: [][]byte{[]byte(volumePageFixture), []byte(volumeTerminalFixture)}}
}

func TestVolumeSourceHandComputedSumGapAndNoAuthority(t *testing.T) {
	input := volumeInputFixture()
	before, _ := json.Marshal(input)
	r, err := CompareVolumeSources(input)
	if err != nil || r.Status != "MATCHED_OBSERVED_TOTALS" || r.DailyVolume != "600" || r.CandleVolume != "600" || r.Difference != "0" || r.Ratio != "1" || r.Rows != 3 || r.Pages != 2 || r.UnobservedMinuteSlots != 1 || !r.ObservedTerminal || r.FirstBegin != "2019-11-05 09:59:00" || r.LastBegin != "2019-11-05 10:02:00" {
		t.Fatal("manual comparison disagrees", r, err)
	}
	if r.HistoricalAvailabilityVerified || r.HistoricalCompletenessVerified || r.LegacyVolumeUnitsVerified || r.CalendarVerified || r.LiquidityVerified || r.EconomicsValidated || r.ExecutionAuthorized || r.LiveAuthorized {
		t.Fatal("sample match granted authority")
	}
	r.PageSHA256[0] = "changed"
	after, _ := json.Marshal(input)
	if !bytes.Equal(before, after) {
		t.Fatal("input mutated")
	}
	again, err := CompareVolumeSources(input)
	if err != nil || again.PageSHA256[0] == "changed" {
		t.Fatal("returned shared report state", err)
	}
}

func TestVolumeSourceReorderedColumnsAndMultiplePagesAgree(t *testing.T) {
	input := volumeInputFixture()
	input.Daily = []byte(`{"history":{"columns":["VOLUME","TRADEDATE","BOARDID","SECID","TRADINGSESSION"],"data":[[600,"2019-11-05","TQBR","A",3]]}}`)
	input.Pages = [][]byte{[]byte(`{"candles":{"columns":["volume","begin"],"data":[[100,"2019-11-05 09:59:00"]]}}`), []byte(`{"candles":{"columns":["begin","volume"],"data":[["2019-11-05 10:00:00",200],["2019-11-05 10:02:00",300]]}}`), []byte(volumeTerminalFixture)}
	r, err := CompareVolumeSources(input)
	if err != nil || r.CandleVolume != "600" || r.Rows != 3 || r.Pages != 3 {
		t.Fatal("page/order-dependent sum", r, err)
	}
}

func TestVolumeSourceMismatchRetainedWithoutFittingLotMultiplier(t *testing.T) {
	input := volumeInputFixture()
	input.Pages[0] = []byte(strings.ReplaceAll(strings.ReplaceAll(strings.ReplaceAll(volumePageFixture, ",100]", ",10]"), ",200]", ",20]"), ",300]", ",30]"))
	r, err := CompareVolumeSources(input)
	if err != nil || r.Status != "DIFFERENT_OBSERVED_TOTALS" || r.CandleVolume != "60" || r.DailyVolume != "600" || r.Difference != "-540" || r.Ratio != "1/10" || r.LegacyVolumeUnitsVerified {
		t.Fatal("mismatch hidden or rescaled", r, err)
	}
}

func TestVolumeSourceZeroTotalsAreNotUnitEvidence(t *testing.T) {
	input := volumeInputFixture()
	input.Daily = []byte(strings.Replace(volumeDailyFixture, ",600,", ",0,", 1))
	input.Pages = [][]byte{[]byte(volumeTerminalFixture)}
	r, err := CompareVolumeSources(input)
	if err != nil || r.Status != "ZERO_TOTALS_NO_UNIT_EVIDENCE" || r.Ratio != "" || r.Rows != 0 {
		t.Fatal("zero totals became evidence", r, err)
	}
}

func TestVolumeSourceScalarNumbersStayExactAndBounded(t *testing.T) {
	for _, value := range []string{"100", "100.0", "1e2", "0"} {
		n, ok := exactObservedVolume(json.RawMessage(value))
		if !ok || n != 100 && value != "0" {
			t.Fatal("exact number rejected", value)
		}
	}
	for _, value := range []string{`"100"`, "null", "true", "-1", "1.5", "1e99999999", "9007199254740993", strings.Repeat("1", 129)} {
		if _, ok := exactObservedVolume(json.RawMessage(value)); ok {
			t.Fatal("bad number admitted", value)
		}
	}
}

func TestVolumeSourceAggregateDoesNotOverflowInt64(t *testing.T) {
	if strconv.IntSize < 64 {
		t.Skip("aggregate fixture uses64-bit scalar input")
	}
	input := volumeInputFixture()
	input.Daily = []byte(strings.Replace(volumeDailyFixture, ",600,", ",9007199254740992,", 1))
	input.Pages = nil
	at := time.Date(2019, 11, 5, 0, 0, 0, 0, time.UTC)
	for start := 0; start < 1024; start += 500 {
		rows := []string{}
		for i := start; i < start+500 && i < 1024; i++ {
			rows = append(rows, fmt.Sprintf(`[%q,9007199254740992]`, at.Add(time.Duration(i)*time.Minute).Format("2006-01-02 15:04:05")))
		}
		input.Pages = append(input.Pages, []byte(`{"candles":{"columns":["begin","volume"],"data":[`+strings.Join(rows, ",")+`]}}`))
	}
	input.Pages = append(input.Pages, []byte(volumeTerminalFixture))
	r, err := CompareVolumeSources(input)
	// 1024 * 2^53 = 2^63; expected ratio is exactly1024, with no float conversion.
	if err != nil || r.CandleVolume != "9223372036854775808" || r.Ratio != "1024" || r.Rows != 1024 || r.Status != "DIFFERENT_OBSERVED_TOTALS" {
		t.Fatal("aggregate overflow or silent repair", r, err)
	}
}

func TestVolumeSourceBadDailyOrDefinitionNeverReturnsPartialResult(t *testing.T) {
	for _, mutate := range []func(*VolumeSourceInput){
		func(i *VolumeSourceInput) { i.Ticker = "private-token!" },
		func(i *VolumeSourceInput) { i.Day = "2019-02-30" },
		func(i *VolumeSourceInput) {
			i.Definition = []byte(strings.Replace(volumeDefinitionFixture, "Объем сделок за день, штук ценных бумаг", "Объем", 1))
		},
		func(i *VolumeSourceInput) {
			i.Definition = []byte(strings.Replace(volumeDefinitionFixture, `"VOLUME"`, `"VALUE"`, 1))
		},
		func(i *VolumeSourceInput) {
			i.Daily = []byte(strings.Replace(volumeDailyFixture, `"TQBR"`, `"OTHER"`, 1))
		},
		func(i *VolumeSourceInput) { i.Daily = []byte(strings.Replace(volumeDailyFixture, `"A"`, `"B"`, 1)) },
		func(i *VolumeSourceInput) {
			i.Daily = []byte(strings.Replace(volumeDailyFixture, "2019-11-05", "2019-11-06", 1))
		},
		func(i *VolumeSourceInput) {
			i.Daily = []byte(strings.Replace(volumeDailyFixture, ",600,3]", ",600,1]", 1))
		},
		func(i *VolumeSourceInput) {
			i.Daily = []byte(strings.Replace(volumeDailyFixture, ",600,3]", ",null,3]", 1))
		},
		func(i *VolumeSourceInput) { i.Daily = []byte(`{"history":{"columns":["VOLUME"],"data":[]}}`) },
		func(i *VolumeSourceInput) { i.Daily = []byte(`{"history":{},"history":{}}`) },
	} {
		input := volumeInputFixture()
		mutate(&input)
		r, err := CompareVolumeSources(input)
		var typed *VolumeSourceError
		if r != nil || !errors.As(err, &typed) || strings.Contains(err.Error(), "private-token") {
			t.Fatal("bad input admitted or leaked", r, err)
		}
	}
}

func TestVolumeSourceRejectsClockSchemaAndTerminalErrors(t *testing.T) {
	for _, mutate := range []func(*VolumeSourceInput){
		func(i *VolumeSourceInput) { i.Pages = i.Pages[:1] },
		func(i *VolumeSourceInput) { i.Pages = append(i.Pages, []byte(volumePageFixture)) },
		func(i *VolumeSourceInput) { i.Pages = [][]byte{i.Pages[0], i.Pages[0], i.Pages[1]} },
		func(i *VolumeSourceInput) {
			i.Pages[0] = []byte(strings.Replace(volumePageFixture, "09:59:00", "09:59:01", 1))
		},
		func(i *VolumeSourceInput) {
			i.Pages[0] = []byte(strings.Replace(volumePageFixture, "2019-11-05", "2019-11-06", 1))
		},
		func(i *VolumeSourceInput) {
			i.Pages[0] = []byte(strings.Replace(volumePageFixture, ",100]", ",1.5]", 1))
		},
		func(i *VolumeSourceInput) {
			i.Pages[0] = []byte(`{"candles":{"columns":["begin","volume","price"],"data":[]}}`)
		},
		func(i *VolumeSourceInput) {
			i.Pages[0] = []byte(`{"candles":{"columns":["begin","volume"],"data":[["2019-11-05 09:59:00"]]}}`)
		},
		func(i *VolumeSourceInput) {
			i.Pages[0] = []byte(`{"candles":{"columns":["begin","volume","volume"],"data":[]}}`)
		},
		func(i *VolumeSourceInput) { i.Pages = nil },
		func(i *VolumeSourceInput) { i.Pages = make([][]byte, MaxVolumeComparisonPages+1) },
		func(i *VolumeSourceInput) { i.Pages[0] = bytes.Repeat([]byte("x"), MaxVolumeSourceBytes+1) },
	} {
		input := volumeInputFixture()
		mutate(&input)
		if r, err := CompareVolumeSources(input); r != nil || err == nil {
			t.Fatal("bad candle chain admitted", r, err)
		}
	}
}
