// Package sessionfeed verifies a reviewed TQBR schedule and its local source documents.
package sessionfeed

import (
	"bytes"
	"encoding/json"
	"net/url"
	"path/filepath"
	"strings"
	"time"
	"tradertip/internal/researchstore"
	"tradertip/internal/sessioncalendar"
	"tradertip/internal/strictjson"
)

// The configured file is an operator-controlled publication. A checksum binds
// the reviewed declaration to its receipt; it does not authenticate the publisher.
const Schema = "tqbr-runtime-schedule-v1"

type Publication struct {
	Schema                 string
	ObservedAt, ValidUntil time.Time
	CalendarID             string
	Calendar               json.RawMessage
}

// Each source document is an immutable sibling named by the reviewed record's
// SHA-256. The engine verifies the bytes offline; translating venue notices
// into phases remains the responsibility of the publisher.
// Verify reads only local content-addressed attachments beside the publication.
func Verify(path string, raw []byte, at time.Time) (*sessioncalendar.Calendar, Publication, string) {
	var pub Publication
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if strictjson.Check(raw) != nil || dec.Decode(&pub) != nil || pub.Schema != Schema ||
		pub.ObservedAt.IsZero() || pub.ValidUntil.IsZero() || !pub.ValidUntil.After(pub.ObservedAt) ||
		pub.ValidUntil.Sub(pub.ObservedAt) > 24*time.Hour || pub.ObservedAt.After(at) {
		return nil, pub, "calendar_invalid_publication"
	}
	cal, err := sessioncalendar.Parse(pub.Calendar)
	if err != nil || cal.ID() != pub.CalendarID {
		return nil, pub, "calendar_invalid_declaration"
	}
	var doc sessioncalendar.Document
	if json.Unmarshal(pub.Calendar, &doc) != nil {
		return nil, pub, "calendar_invalid_declaration"
	}
	verified := map[string]bool{}
	budget := 8 << 20
	for _, r := range doc.Records {
		u, err := url.Parse(r.SourceURL)
		if err != nil || u.Port() != "" || !(u.Hostname() == "moex.com" || strings.HasSuffix(u.Hostname(), ".moex.com")) ||
			r.KnownAt.After(pub.ObservedAt) {
			return nil, pub, "calendar_unverified_source"
		}
		if !verified[r.SourceSHA256] {
			if len(verified) >= 32 {
				return nil, pub, "calendar_unverified_source"
			}
			source, err := researchstore.ReadFile(filepath.Join(filepath.Dir(path), r.SourceSHA256+".source"), budget)
			if err != nil || len(source) == 0 || researchstore.Hash(source) != r.SourceSHA256 {
				return nil, pub, "calendar_unverified_source"
			}
			budget -= len(source)
			verified[r.SourceSHA256] = true
		}
	}
	return cal, pub, ""
}
