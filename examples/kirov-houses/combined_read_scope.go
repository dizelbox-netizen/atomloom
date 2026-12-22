package kirovhouses

import (
	"context"
	"io"
	"strings"
	"sync"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
	"golang.org/x/net/html"
)

// scopedReadSession is an authorization boundary, not a listing parser.
// It gives one formula branch its exact configured page sequence, plus
// card URLs actually mentioned by those replies, and no outside URLs.
type scopedReadSession struct {
	mu                         sync.Mutex
	catalog, card              sourceDoc
	pages, cards               int
	pagesFetched, cardsFetched int
	seenCards                  map[string]bool
	permittedCards             map[string]bool
}

func newScopedReadSession(catalog, card sourceDoc) *scopedReadSession {
	session := &scopedReadSession{catalog: catalog, card: card, seenCards: map[string]bool{}, permittedCards: map[string]bool{}}
	if catalog.site == "m2bomber" {
		session.permittedCards[bootstrapCard] = true
	}
	return session
}

func (s *scopedReadSession) permit(path string, limit int64) bool {
	if s.catalog.allowed(path) {
		return s.cards == 0 && s.pages < 4 && path == s.catalog.catalogPage(s.pages+1) && limit == s.catalog.max
	}
	return s.card.allowed(path) && s.permittedCards[path] && !s.seenCards[path] && s.cards < s.card.queueLimit() && limit == s.card.max
}

func (s *scopedReadSession) check(url string, limit int64) bool {
	p, ok := strings.CutPrefix(url, s.catalog.anchor)
	s.mu.Lock()
	defer s.mu.Unlock()
	return ok && s.permit(p, limit)
}

func (s *scopedReadSession) read(ctx context.Context, get getPublic, url string, limit int64) ([]byte, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	path, ok := strings.CutPrefix(url, s.catalog.anchor)
	s.mu.Lock()
	defer s.mu.Unlock()
	if !ok || !s.permit(path, limit) {
		return nil, al.Reject(al.Denied)
	}
	listing := s.catalog.allowed(path)
	if listing {
		s.pages++
	} else {
		s.cards++
		s.seenCards[path] = true
	}
	raw, e := get(ctx, path)
	if e != nil {
		return nil, e
	}
	if int64(len(raw)) > limit {
		return nil, al.Reject(al.Limit)
	}
	if listing {
		s.pagesFetched++
		if e = s.addPageLinks(ctx, raw); e != nil {
			return nil, e
		}
	}
	if !listing {
		s.cardsFetched++
	}
	return raw, nil
}

func (s *scopedReadSession) addPageLinks(ctx context.Context, raw []byte) error {
	if !utf8.Valid(raw) {
		return al.Reject(al.Invalid)
	}
	z := html.NewTokenizer(strings.NewReader(string(raw)))
	for i := 0; ; i++ {
		if i&127 == 0 && ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		switch z.Next() {
		case html.ErrorToken:
			if z.Err() == io.EOF {
				return nil
			}
			return al.Reject(al.Invalid)
		case html.StartTagToken, html.SelfClosingTagToken:
			name, more := z.TagName()
			if string(name) != "a" {
				continue
			}
			for more {
				key, value, rest := z.TagAttr()
				more = rest
				if string(key) != "href" {
					continue
				}
				path := strings.TrimPrefix(string(value), s.catalog.anchor)
				if s.card.allowed(path) {
					if len(s.permittedCards) >= 1024 && !s.permittedCards[path] {
						return al.Reject(al.Limit)
					}
					s.permittedCards[path] = true
				}
			}
		}
	}
}
