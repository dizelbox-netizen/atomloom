package aistrat

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"tradertip/internal/strictjson"
)

type labelMetadata struct {
	KnownAt time.Time `json:"knownAt"`
	NoBuy   bool      `json:"noBuy"`
}

func encodeDatasetLine(lb LabeledBar) string {
	raw, _ := json.Marshal(labelMetadata{KnownAt: lb.LabelKnownAt, NoBuy: lb.NoBuy})
	return strings.TrimSuffix(encodeLine(lb.BarRecord), "\n") + "\t@label:" + string(raw) + "\t" + strconv.Itoa(lb.Target) + "\n"
}

// Legacy records remain inspectable but carry no invented label maturity.
func decodeDatasetLine(ticker, line string) (LabeledBar, bool) {
	line = strings.TrimRight(line, "\r\n")
	last := strings.LastIndexByte(line, '\t')
	if last < 0 {
		return LabeledBar{}, false
	}
	target, err := strconv.Atoi(line[last+1:])
	if err != nil || (target != TargetBuy && target != TargetSell && target != TargetHold) {
		return LabeledBar{}, false
	}
	body := line[:last]
	var meta labelMetadata
	if tab := strings.LastIndexByte(body, '\t'); tab >= 0 && strings.HasPrefix(body[tab+1:], "@label:") {
		raw := []byte(strings.TrimPrefix(body[tab+1:], "@label:"))
		d := json.NewDecoder(bytes.NewReader(raw))
		d.DisallowUnknownFields()
		if strictjson.Check(raw) != nil || d.Decode(&meta) != nil {
			return LabeledBar{}, false
		}
		body = body[:tab]
	}
	rec, ok := decodeLine(ticker, body)
	if !ok || rec.Observation.Schema == RawOHLCVSchema {
		return LabeledBar{}, false
	}
	if !meta.KnownAt.IsZero() && !meta.KnownAt.After(rec.Bar.Time) {
		return LabeledBar{}, false
	}
	if meta.NoBuy && (target != TargetHold || meta.KnownAt.IsZero()) {
		return LabeledBar{}, false
	}
	return LabeledBar{BarRecord: rec, Target: target, NoBuy: meta.NoBuy, LabelKnownAt: meta.KnownAt}, true
}

func latestLabelObservation(data []LabeledBar) time.Time {
	var at time.Time
	for _, r := range data {
		if r.LabelKnownAt.After(at) {
			at = r.LabelKnownAt
		}
	}
	return at
}
