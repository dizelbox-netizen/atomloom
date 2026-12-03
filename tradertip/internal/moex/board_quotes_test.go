package moex

import (
	"math"
	"strings"
	"testing"
	"time"
)

func TestBoardQuotesSeparatesQuoteTimeFromServerTime(t *testing.T) {
	doc, err := decodeReferenceResponse(strings.NewReader(`{
		"securities":{"columns":["SECID","BOARDID","PREVPRICE","PREVDATE"],
			"data":[["BSPB","TQBR",250,"2026-11-18"],["FESH","TQBR",null,null],
				["FUTURE","TQBR",10,"2026-11-18"],["EMPTY","TQBR",10,"2026-11-18"],
				["OTHER","TQTF",10,"2026-11-18"]]},
		"marketdata":{"columns":["SECID","BOARDID","LAST","NUMTRADES","TIME","UPDATETIME","SYSTIME"],
			"data":[["BSPB","TQBR",245,80,"17:29:51","17:30:00","2026-11-19 17:45:00"],
				["FESH","TQBR",70,5,"17:29:00","17:30:00","2026-11-19 17:45:00"],
				["FUTURE","TQBR",10,2,"17:46:00","17:46:00","2026-11-19 17:46:00"],
				["EMPTY","TQBR",10,0,"17:29:50","17:30:00","2026-11-19 17:45:00"],
				["OTHER","TQTF",10,80,"17:29:51","17:30:00","2026-11-19 17:45:00"]]}
	}`))
	if err != nil {
		t.Fatal(err)
	}
	received := time.Date(2026, 11, 19, 17, 45, 0, 0, moscowLoc)
	q, err := decodeBoardQuotes(doc, received)
	if err != nil || len(q) != 2 {
		t.Fatalf("board quotes: %+v, %v", q, err)
	}
	bspb := q["BSPB"]
	if bspb.Price != 245 || bspb.ChangePct == nil || math.Abs(*bspb.ChangePct+2) > 1e-10 ||
		bspb.PreviousClose != 250 || bspb.PreviousDate != "2026-11-18" ||
		!bspb.UpdatedAt.Equal(received.Add(-15*time.Minute)) ||
		!bspb.TradedAt.Equal(received.Add(-15*time.Minute-9*time.Second)) {
		t.Fatalf("BSPB lost actual reported price time or daily change: %+v", bspb)
	}
	if fesh := q["FESH"]; fesh.Price != 70 || fesh.ChangePct != nil || fesh.PreviousClose != 0 || fesh.PreviousDate != "" {
		t.Fatalf("unavailable reference became a price change: %+v", fesh)
	}
}
