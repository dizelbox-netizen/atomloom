package std

import (
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	mrMaxLinks        = 32
	mrMaxLinkBytes    = 2048
	mrMaxProjectParts = 16
	mrReferenceMarker = "/-/merge_requests"
)

var (
	mrDNSLabel    = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?$`)
	mrProjectPart = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}$`)
)

func registerMRReference(r *al.Registry) error {
	return add(r, "review.mr_reference", al.Ports{"links": al.Array, "origin": al.String}, al.Object, mrReference)
}

func mrReferenceOrigin(raw string) (string, bool) {
	if !strings.HasPrefix(raw, "https://") || len(raw) > 8+253 {
		return "", false
	}
	host := strings.TrimPrefix(raw, "https://")
	for label := range strings.SplitSeq(host, ".") {
		if !mrDNSLabel.MatchString(label) {
			return "", false
		}
	}
	return strings.ToLower(host), true
}

// Compare DNS ASCII case only. Unicode case folding treats some non-ASCII
// code points as ASCII letters, which is not this configured origin.
func mrSameASCIIHost(got, expected string) bool {
	if len(got) != len(expected) {
		return false
	}
	for i := range len(got) {
		b := got[i]
		if b >= 'A' && b <= 'Z' {
			b += 'a' - 'A'
		}
		if b != expected[i] {
			return false
		}
	}
	return true
}

type mrReferenceID struct {
	project string
	iid     int64
}

// mrReference recognizes one exact resource from a caller-supplied structured
// link list. It never dereferences a URL or interprets message text.
func mrReference(in al.Inputs) (any, error) {
	host, ok := mrReferenceOrigin(in["origin"].(string))
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	links := in["links"].([]any)
	if len(links) > mrMaxLinks {
		return nil, al.Reject(al.Limit)
	}
	var first mrReferenceID
	ambiguous := false
	for _, value := range links {
		raw, ok := value.(string)
		if !ok || raw == "" {
			return nil, al.Reject(al.Invalid)
		}
		if len(raw) > mrMaxLinkBytes {
			return nil, al.Reject(al.Limit)
		}
		if !utf8.ValidString(raw) || strings.IndexFunc(raw, func(c rune) bool {
			return unicode.IsControl(c) || unicode.IsSpace(c)
		}) >= 0 {
			return nil, al.Reject(al.Invalid)
		}
		u, err := url.Parse(raw)
		if err != nil {
			return nil, al.Reject(al.Invalid)
		}
		// URL.Hostname is used only to identify candidates. Port, userinfo,
		// query, escape and exact path checks follow before recording one.
		if !mrSameASCIIHost(u.Hostname(), host) {
			continue
		}
		base, number, marker := strings.Cut(u.Path, mrReferenceMarker+"/")
		if !marker {
			if strings.HasSuffix(u.Path, mrReferenceMarker) {
				return nil, al.Reject(al.Invalid)
			}
			continue
		}
		if u.Scheme != "https" || !strings.HasPrefix(raw, "https://") ||
			!mrSameASCIIHost(u.Host, host) || u.User != nil || u.Opaque != "" ||
			strings.ContainsAny(raw, "%?#\\") || !strings.HasPrefix(base, "/") {
			return nil, al.Reject(al.Invalid)
		}
		project := base[1:]
		parts := strings.Split(project, "/")
		if len(parts) < 2 || len(parts) > mrMaxProjectParts {
			return nil, al.Reject(al.Invalid)
		}
		for _, part := range parts {
			if !mrProjectPart.MatchString(part) || strings.HasSuffix(part, ".") {
				return nil, al.Reject(al.Invalid)
			}
		}
		if number == "" || len(number) > 19 || number[0] == '0' ||
			strings.IndexFunc(number, func(c rune) bool { return c < '0' || c > '9' }) >= 0 {
			return nil, al.Reject(al.Invalid)
		}
		iid, err := strconv.ParseInt(number, 10, 64)
		if err != nil {
			return nil, al.Reject(al.Invalid)
		}
		id := mrReferenceID{project, iid}
		switch {
		case first.iid == 0:
			first = id
		case first != id:
			ambiguous = true
		}
	}
	switch {
	case ambiguous:
		return al.Inputs{"status": "ambiguous"}, nil
	case first.iid == 0:
		return al.Inputs{"status": "none"}, nil
	default:
		return al.Inputs{"status": "found", "project_path": first.project, "iid": first.iid}, nil
	}
}
