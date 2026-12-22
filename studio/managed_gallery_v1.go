package studio

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const galleryListV1Limit = 16
const galleryListV1Bytes = 16 << 10
const galleryRosterV1Limit = 1024
const galleryListQBytes = 128

type galleryListV1Item struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Kind        string `json:"kind"`
	Description string `json:"description"`
	Format      string `json:"format"`
}

type galleryListV1Cursor struct {
	Q    string `json:"q"`
	Kind string `json:"kind"`
	ID   string `json:"id"`
}

type galleryListV1Page struct {
	Items      []galleryListV1Item  `json:"items"`
	NextCursor *galleryListV1Cursor `json:"next_cursor"`
}

func validGalleryListText(s string, cap int) bool {
	return len(s) <= cap && utf8.ValidString(s) && strings.TrimSpace(s) == s && !strings.ContainsAny(s, "\x00\r\n")
}

func validGalleryV1ID(id string) bool {
	return len(id) <= 64 && managedGalleryID.MatchString(id)
}

func serveManagedGalleryV1(w http.ResponseWriter, r *http.Request, m al.Inputs, roster map[string]managedGalleryItem) {
	deny := func(status int, code al.Code) { respondError(w, status, al.Reject(code)) }
	if r.URL.Path != "/api/authoring" || r.URL.EscapedPath() != "/api/authoring" || r.URL.RawQuery != "" || r.URL.ForceQuery {
		deny(400, al.Invalid)
		return
	}
	if origin := r.Header.Get("Origin"); len(r.Header.Values("Origin")) > 1 ||
		(len(r.Header.Values("Origin")) == 1 && origin != "http://"+r.Host) {
		deny(403, al.Denied)
		return
	}
	if len(roster) > galleryRosterV1Limit {
		deny(422, al.Limit)
		return
	}
	if r.Context().Err() != nil {
		deny(422, al.Canceled)
		return
	}
	switch m["action"] {
	case "gallery_list_v1":
		page, e := listManagedGalleryV1(m, roster)
		if e != nil {
			deny(422, al.CodeOf(e))
			return
		}
		if r.Context().Err() != nil {
			deny(422, al.Canceled)
			return
		}
		respondJSON(w, al.Inputs{"items": page.Items, "next_cursor": page.NextCursor})
	case "gallery_item_v1":
		id, ok := m["id"].(string)
		if len(m) != 2 || !ok || !validGalleryV1ID(id) {
			deny(400, al.Invalid)
			return
		}
		item, exists := roster[id]
		if !exists {
			deny(404, al.Unavailable)
			return
		}
		if !validManagedGalleryItem(id, item) {
			deny(422, al.Conflict)
			return
		}
		source, inputs := item.fixture()
		if !strings.HasPrefix(source, managedGallerySourcePrefix(item.meta.Format)) || inputs == "" ||
			!utf8.ValidString(source) || !utf8.ValidString(inputs) {
			deny(422, al.Invalid)
			return
		}
		if len(source) > maxLazyGalleryFormula || len(inputs) > maxLazyGalleryInputs {
			deny(422, al.Limit)
			return
		}
		if r.Context().Err() != nil {
			deny(422, al.Canceled)
			return
		}
		respondJSON(w, al.Inputs{"id": id, "meta": item.meta, "formula": source, "inputs": inputs})
	default:
		deny(400, al.Invalid)
	}
}

func listManagedGalleryV1(m al.Inputs, roster map[string]managedGalleryItem) (galleryListV1Page, error) {
	var zero galleryListV1Page
	invalid := func() (galleryListV1Page, error) { return zero, al.Reject(al.Invalid) }
	if len(roster) > galleryRosterV1Limit {
		return zero, al.Reject(al.Limit)
	}
	q, qOK := m["q"].(string)
	if !qOK || !validGalleryListText(q, galleryListQBytes) {
		return invalid()
	}
	kind := ""
	count := 2
	if raw, has := m["kind"]; has {
		var ok bool
		kind, ok = raw.(string)
		if !ok || !validGalleryListText(kind, 96) {
			return invalid()
		}
		count++
	}
	last := ""
	if raw, has := m["cursor"]; has {
		c, ok := raw.(al.Inputs)
		cq, qOK := c["q"].(string)
		ck, kOK := c["kind"].(string)
		id, idOK := c["id"].(string)
		if !ok || len(c) != 3 || !qOK || !kOK || !idOK || cq != q || ck != kind || !validGalleryV1ID(id) {
			return invalid()
		}
		last = id
		count++
	}
	if len(m) != count {
		return invalid()
	}

	term := strings.ToLower(q)
	match := func(id string, m managedGalleryMeta) bool {
		if kind != "" && m.Kind != kind {
			return false
		}
		return term == "" || strings.Contains(id, term) || strings.Contains(strings.ToLower(m.Label), term) ||
			strings.Contains(strings.ToLower(m.Kind), term) || strings.Contains(strings.ToLower(m.Description), term)
	}
	if last != "" {
		item, exists := roster[last]
		if !exists || !validManagedGalleryItem(last, item) || !match(last, item.meta) {
			return invalid()
		}
	}
	ids := make([]string, 0, len(roster))
	for id, item := range roster {
		if !validManagedGalleryItem(id, item) {
			return zero, al.Reject(al.Conflict)
		}
		if id > last && match(id, item.meta) {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	page := galleryListV1Page{Items: make([]galleryListV1Item, 0, galleryListV1Limit)}
	for i, id := range ids {
		m := roster[id].meta
		var next *galleryListV1Cursor
		if i+1 < len(ids) {
			next = &galleryListV1Cursor{Q: q, Kind: kind, ID: id}
		}
		candidate := galleryListV1Page{Items: append(page.Items, galleryListV1Item{ID: id, Label: m.Label,
			Kind: m.Kind, Description: m.Description, Format: m.Format}), NextCursor: next}
		encoded, e := json.Marshal(candidate)
		if e != nil {
			return zero, al.Reject(al.Failed)
		}
		if len(encoded) > galleryListV1Bytes {
			if len(page.Items) == 0 {
				return zero, al.Reject(al.Limit)
			}
			break
		}
		page = candidate
		if len(page.Items) == galleryListV1Limit {
			break
		}
	}
	return page, nil
}
