package kirovhouses

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"math"
	"mime"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"golang.org/x/net/html"
)

const mirOrigin = "https://dom.mirkvartir.ru"
const mirPhoto = "https://media.mirkvartir.me"
const mirPages = 4
const mirCardCap = 20

var mirIndex = "/" + url.QueryEscape("Кировская область") + "/" + url.QueryEscape("Юрьянский район") + "/"
var mirCardPath = regexp.MustCompile(`^/([0-9]{7,20})/$`)

func mirPage(n int) string {
	if n == 1 {
		return mirIndex
	}
	return mirIndex + "?" + mirCatalogRules["next_param"].(string) + "=" + strconv.Itoa(n)
}
func mirGetter() (getPublic, func()) {
	t := &http.Transport{DialContext: (&net.Dialer{Timeout: 5 * time.Second}).DialContext, TLSHandshakeTimeout: 5 * time.Second, ResponseHeaderTimeout: 8 * time.Second, MaxIdleConnsPerHost: 2}
	c := &http.Client{Transport: t, Timeout: 11 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return func(ctx context.Context, p string) ([]byte, error) {
		allowed := mirCardPath.MatchString(p)
		for i := 1; i <= mirPages; i++ {
			allowed = allowed || p == mirPage(i)
		}
		if !allowed {
			return nil, al.Reject(al.Denied)
		}
		req, e := http.NewRequestWithContext(ctx, http.MethodGet, mirOrigin+p, nil)
		if e != nil {
			return nil, al.Reject(al.Invalid)
		}
		req.Header.Set("Accept", "text/html")
		res, e := c.Do(req)
		if e != nil {
			return nil, al.Reject(al.Unavailable)
		}
		defer res.Body.Close()
		if res.StatusCode == 404 || res.StatusCode == 410 {
			return nil, errGone
		}
		if res.StatusCode == 403 || res.StatusCode == 429 {
			return nil, al.Reject(al.Denied)
		}
		media, _, e := mime.ParseMediaType(res.Header.Get("Content-Type"))
		if e != nil || res.StatusCode != 200 || media != "text/html" {
			return nil, al.Reject(al.Unavailable)
		}
		b, e := io.ReadAll(io.LimitReader(res.Body, (4<<20)+1))
		if e != nil || len(b) > 4<<20 {
			return nil, al.Reject(al.Limit)
		}
		return b, nil
	}, t.CloseIdleConnections
}

func parseMirSearch(b []byte, page int) ([]string, bool, error) {
	return parseMirSearchWithRules(b, page, mirCatalogRules)
}
func parseMirSearchWithRules(b []byte, page int, rules al.Inputs) ([]string, bool, error) {
	return parseMirSearchWithNext(b, mirOrigin+mirPage(page+1), rules)
}
func parseMirSearchWithNext(b []byte, nextURL string, rules al.Inputs) ([]string, bool, error) {
	allowedPath, e := regexp.Compile(rules["allowed_card_path"].(string))
	if e != nil {
		return nil, false, al.Reject(al.Invalid)
	}
	root, e := html.Parse(bytes.NewReader(b))
	if e != nil {
		return nil, false, al.Reject(al.Invalid)
	}
	header, next := false, false
	rows := []string{}
	walk(root, func(n *html.Node) {
		if n.Data == rules["heading_tag"] && strings.Contains(txt(n), rules["heading_region"].(string)) {
			header = true
		}
		if n.Data == rules["link_tag"] && nextURL != "" &&
			(attr(n, "href") == strings.TrimPrefix(nextURL, mirOrigin) || attr(n, "href") == nextURL) {
			next = true
		}
		if n.Data != rules["card_tag"] {
			return
		}
		var path string
		regional := false
		walk(n, func(a *html.Node) {
			if a.Data != rules["link_tag"] {
				return
			}
			link := attr(a, "href")
			if strings.HasPrefix(link, mirOrigin) {
				tail := strings.TrimPrefix(link, mirOrigin)
				if path == "" && allowedPath.MatchString(tail) {
					path = tail
				}
			}
			mark := strings.ToLower(txt(a))
			for _, place := range rules["locality_words"].([]any) {
				regional = regional || strings.Contains(mark, place.(string))
			}
		})
		if regional && path != "" {
			rows = append(rows, path)
		}
	})
	if !header {
		return nil, false, al.Reject(al.Invalid)
	}
	return rows, next, nil
}

type mirProduct struct {
	Type        string   `json:"@type"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Image       []string `json:"image"`
	Offer       struct {
		Price        json.Number `json:"price"`
		Currency     string      `json:"priceCurrency"`
		URL          string      `json:"url"`
		Availability string      `json:"availability"`
		Place        struct {
			Address struct {
				Street string `json:"streetAddress"`
				Region string `json:"addressRegion"`
			} `json:"address"`
			Geo struct {
				Lat json.Number `json:"latitude"`
				Lon json.Number `json:"longitude"`
			} `json:"geo"`
		} `json:"availableAtOrFrom"`
	} `json:"offers"`
}

// mirDecode reads exactly the JSON-LD paths declared in the live formula.
// UseNumber preserves decimal coordinate notation and exact integer prices.
func mirDecode(b []byte, fields al.Inputs) (mirProduct, error) {
	var p mirProduct
	var root map[string]any
	decoder := json.NewDecoder(bytes.NewReader(b))
	decoder.UseNumber()
	if err := decoder.Decode(&root); err != nil || root == nil {
		return p, al.Reject(al.Invalid)
	}
	if _, err := decoder.Token(); err != io.EOF {
		return p, al.Reject(al.Invalid)
	}
	value := func(name string) any {
		var cursor any = root
		for _, key := range strings.Split(fields[name].(string), ".") {
			obj, ok := cursor.(map[string]any)
			if !ok {
				return nil
			}
			cursor = obj[key]
		}
		return cursor
	}
	stringsInto := map[string]*string{"type": &p.Type, "title": &p.Name, "description": &p.Description,
		"currency": &p.Offer.Currency, "url": &p.Offer.URL, "availability": &p.Offer.Availability,
		"region": &p.Offer.Place.Address.Region, "street": &p.Offer.Place.Address.Street}
	for k, dst := range stringsInto {
		v := value(k)
		if v != nil {
			word, ok := v.(string)
			if !ok {
				return p, al.Reject(al.Invalid)
			}
			*dst = word
		}
	}
	nums := map[string]*json.Number{"price": &p.Offer.Price, "latitude": &p.Offer.Place.Geo.Lat, "longitude": &p.Offer.Place.Geo.Lon}
	for k, dst := range nums {
		v := value(k)
		if v == nil {
			continue
		}
		switch n := v.(type) {
		case json.Number:
			*dst = n
		case string:
			// Match encoding/json into json.Number, which also accepts valid quoted numbers.
			raw, _ := json.Marshal(n)
			if err := json.Unmarshal(raw, dst); err != nil {
				return p, al.Reject(al.Invalid)
			}
		default:
			return p, al.Reject(al.Invalid)
		}
	}
	if raw := value("photos"); raw != nil {
		list, ok := raw.([]any)
		if !ok {
			return p, al.Reject(al.Invalid)
		}
		for _, entry := range list {
			if entry == nil {
				continue
			}
			photo, ok := entry.(string)
			if !ok {
				return p, al.Reject(al.Invalid)
			}
			p.Image = append(p.Image, photo)
		}
	}
	return p, nil
}

func parseMirCard(p string, b []byte) (al.Inputs, error) {
	return parseMirCardWithRules(p, b, mirCardRules)
}
func parseMirCardWithRules(p string, b []byte, rules al.Inputs) (al.Inputs, error) {
	id := mirCardPath.FindStringSubmatch(p)
	if len(id) != 2 {
		return nil, al.Reject(al.Invalid)
	}
	root, e := html.Parse(bytes.NewReader(b))
	if e != nil {
		return nil, al.Reject(al.Invalid)
	}
	var product *mirProduct
	duplicate := false
	walk(root, func(n *html.Node) {
		if n.Data != rules["script_tag"] || attr(n, "type") != rules["script_type"] || n.FirstChild == nil {
			return
		}
		if x, e := mirDecode([]byte(n.FirstChild.Data), rules["fields"].(al.Inputs)); e == nil && x.Type == rules["product_type"] && x.Offer.URL == mirOrigin+p {
			if product != nil {
				duplicate = true
			}
			product = &x
		}
	})
	if product == nil || duplicate {
		return nil, al.Reject(al.Invalid)
	}
	offer := product.Offer
	lower := strings.ToLower(product.Name)
	matched := false
	for _, prefix := range rules["title_prefixes"].([]any) {
		matched = matched || strings.HasPrefix(lower, prefix.(string))
	}
	if !matched {
		return nil, nil
	}
	if !wordAllowed(rules["availability"].([]any), offer.Availability) {
		return nil, nil
	}
	if offer.Place.Address.Region != rules["region"] || offer.Place.Address.Street == "" || offer.Currency != rules["currency"] {
		return nil, al.Reject(al.Invalid)
	}
	lat, a := offer.Place.Geo.Lat.Float64()
	lon, c := offer.Place.Geo.Lon.Float64()
	if a != nil || c != nil || math.IsNaN(lat) || math.IsNaN(lon) || math.Abs(lat) > 90 || math.Abs(lon) > 180 {
		return nil, al.Reject(al.Invalid)
	}
	x, y := int64(math.Round(lon*1e6)), int64(math.Round(lat*1e6))
	rub, e := offer.Price.Int64()
	if e != nil || rub <= 0 {
		return nil, al.Reject(al.Invalid)
	}
	photos := []any{}
	for _, p := range product.Image {
		u, e := url.Parse(p)
		if e == nil && u.Scheme == "https" && u.Host == rules["photo_host"] && u.User == nil && u.RawQuery == "" && u.Fragment == "" && strings.HasPrefix(u.Path, rules["photo_prefix"].(string)) && len(p) < 240 {
			photos = append(photos, p)
			if int64(len(photos)) >= rules["photo_cap"].(int64) {
				break
			}
		}
	}
	desc := []rune(strings.Join(strings.Fields(product.Description), " "))
	if len(desc) > 500 {
		desc = desc[:500]
	}
	title, _, _ := strings.Cut(product.Name, ", купить")
	return al.Inputs{"id": "mirkvartir:" + id[1], "url": offer.URL, "source": "mirkvartir", "title": title,
		"address": offer.Place.Address.Region + ", " + offer.Place.Address.Street, "description": string(desc), "price_rub": rub,
		"lat_e6": y, "lon_e6": x, "photos": photos, "status": "observed"}, nil
}

func collectMir(ctx context.Context, get getPublic, pause func(context.Context) error) (al.Inputs, error) {
	specs := documentSpecs()
	return collectMirWithPlans(ctx, get, pause, specs[2], specs[3])
}

func collectMirWithPlans(ctx context.Context, get getPublic, pause func(context.Context) error, catalogDoc, cardDoc sourceDoc) (al.Inputs, error) {
	var metrics documentCounters
	paths, bounded, e := catalogDoc.walkCatalog(ctx, get, &metrics)
	if e != nil {
		return nil, e
	}
	rows, checked, failed, capHit, e := cardDoc.runQueue(ctx, get, pause, paths, &metrics)
	if e != nil {
		return nil, e
	}
	if failed > 0 && failed == checked {
		return nil, al.Reject(al.Unavailable)
	}
	return al.Inputs{"rows": rows, "cards_checked": int64(checked), "card_errors": int64(failed), "document_steps": metrics.report(), "coverage_limited": bounded || capHit}, nil

}
