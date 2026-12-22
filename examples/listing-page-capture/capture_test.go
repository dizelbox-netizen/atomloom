// Only synthetic test endpoints and in-memory artifacts; no runnable downloader.
package listingcapture

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/webdata"
)

const cardSelector = "main > article.listing"
const allowedPhoto = "/photo/a.png"

type proofPhoto struct {
	png []byte
	pin string
}

type captureProof struct {
	scan         al.Inputs
	photo        *proofPhoto
	reason       string
	photoWarning string
}

func fail(reason string) captureProof {
	// No partial observations or side effects escape the rejected capture.
	return captureProof{reason: reason}
}

func fixtureBytes(ctx context.Context, c *http.Client, fixture *httptest.Server, path, mime string, cap int64) ([]byte, bool) {
	if path != "/" && path != allowedPhoto {
		return nil, false
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, fixture.URL+path, nil)
	if err != nil {
		return nil, false
	}
	reply, err := c.Do(request)
	if err != nil {
		return nil, false
	}
	defer reply.Body.Close()
	if reply.StatusCode != http.StatusOK || reply.Header.Get("Content-Type") != mime || reply.ContentLength > cap {
		return nil, false
	}
	b, err := io.ReadAll(io.LimitReader(reply.Body, cap+1))
	return b, err == nil && int64(len(b)) <= cap
}

func selection(ctx context.Context, c al.Compiler, html, sel string) ([]any, bool) {
	value, err := c.Invoke(ctx, "html.select_elements@1.0.0", al.Inputs{"html": html, "selector": sel}, al.Limits{})
	rows, ok := value.([]any)
	return rows, ok && err == nil
}

func capture(ctx context.Context, c al.Compiler, fixture *httptest.Server, selector string) captureProof {
	client := fixture.Client()
	client.Timeout = time.Second
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	raw, ok := fixtureBytes(ctx, client, fixture, "/", "text/html; charset=utf-8", 32<<10)
	if !ok {
		return fail("page_response")
	}
	challenge, ok := selection(ctx, c, string(raw), "[data-challenge]")
	if !ok || len(challenge) != 0 {
		return fail("challenge_or_parser")
	}
	header, ok := selection(ctx, c, string(raw), "main[data-schema=\"listing-fixture-v1\"]")
	if !ok || len(header) != 1 {
		return fail("source_schema")
	}
	meta := header[0].(al.Inputs)["attributes"].(al.Inputs)
	if len(meta) != 5 || meta["data-source"] != "local-synthetic" || meta["data-scope"] != "Киров" {
		return fail("source_schema")
	}
	if meta["data-complete"] != "yes" {
		return fail("incomplete")
	}
	cards, ok := selection(ctx, c, string(raw), selector)
	countText, hasCount := meta["data-count"].(string)
	count, err := strconv.Atoi(countText)
	if !ok || !hasCount || err != nil || count != 2 || len(cards) != count {
		return fail("selector_or_coverage")
	}
	listings := make([]any, 0, count)
	seen := make(map[string]bool)
	wantPhoto := false
	warning := ""
	for _, card := range cards {
		row := card.(al.Inputs)
		attrs := row["attributes"].(al.Inputs)
		id, validID := attrs["data-id"].(string)
		state, validState := attrs["data-status"].(string)
		price, validPrice := attrs["data-price-minor"].(string)
		title, validTitle := row["text"].(string)
		photo, hasPhoto := attrs["data-photo"]
		fields := 5
		if hasPhoto {
			fields++
		}
		if row["tag"] != "article" || attrs["class"] != "listing" || len(attrs) != fields ||
			!validID || (id != "a" && id != "b") || seen[id] ||
			!validState || (state != "active" && state != "sold_confirmed") ||
			!validPrice || attrs["data-currency"] != "RUB" || !validTitle || len(title) == 0 || len(title) > 256 {
			return fail("card_schema")
		}
		seen[id] = true
		n, err := strconv.ParseInt(price, 10, 64)
		if err != nil || n < 0 || strconv.FormatInt(n, 10) != price {
			return fail("price")
		}
		listing := al.Inputs{"external_id": id, "title": title, "price": al.Inputs{"currency": "RUB", "minor": n}, "status": state}
		if hasPhoto {
			if id != "a" || photo != allowedPhoto {
				warning = "photo_reference"
			} else {
				wantPhoto = true
			}
		}
		listings = append(listings, listing)
	}

	var photo *proofPhoto
	if wantPhoto && warning == "" {
		photo, warning = readFixturePhoto(ctx, client, fixture)
		if photo != nil {
			for _, value := range listings {
				listing := value.(al.Inputs)
				if listing["external_id"] == "a" {
					listing["photo_ref"] = "sha256:" + photo.pin
				}
			}
		}
	}
	return captureProof{
		photo: photo, photoWarning: warning,
		scan: al.Inputs{"source": "local-synthetic", "scope": "Киров", "captured_at": int64(200), "complete": true, "listings": listings},
	}
}

func readFixturePhoto(ctx context.Context, client *http.Client, fixture *httptest.Server) (*proofPhoto, string) {
	b, ok := fixtureBytes(ctx, client, fixture, allowedPhoto, "image/png", 8<<10)
	if !ok {
		return nil, "photo_response"
	}
	config, err := png.DecodeConfig(bytes.NewReader(b))
	if err != nil || config.Width < 1 || config.Height < 1 || config.Width > 64 || config.Height > 64 {
		return nil, "photo_dimensions"
	}
	img, err := png.Decode(bytes.NewReader(b))
	if err != nil {
		return nil, "photo_decode"
	}
	var canonical bytes.Buffer
	if err := png.Encode(&canonical, img); err != nil || canonical.Len() > 8<<10 {
		return nil, "photo_encode"
	}
	return &proofPhoto{png: canonical.Bytes(), pin: fmt.Sprintf("%x", sha256.Sum256(canonical.Bytes()))}, ""
}

func TestSyntheticListingCaptureToRegistry(t *testing.T) {
	reg := std.Registry()
	if err := webdata.Register(reg); err != nil {
		t.Fatal(err)
	}
	compiler := al.Compiler{Atoms: reg.Snapshot()}
	img := image.NewNRGBA(image.Rect(0, 0, 7, 5))
	img.SetNRGBA(1, 1, color.NRGBA{R: 180, G: 130, B: 92, A: 255})
	var pngBytes bytes.Buffer
	if err := png.Encode(&pngBytes, img); err != nil {
		t.Fatal(err)
	}
	const page = `<main data-schema="listing-fixture-v1" data-source="local-synthetic" data-scope="Киров" data-count="2" data-complete="yes">
<article class="listing" data-id="a" data-status="active" data-price-minor="9007199254740993" data-currency="RUB" data-photo="/photo/a.png">Дом у реки</article>
<article class="listing" data-id="b" data-status="sold_confirmed" data-price-minor="30000" data-currency="RUB">Участок в Кирове</article>
</main>`
	for _, tc := range []struct {
		name, html, selector, photoMode, want, photoWarning string
		photoRequests                                       int
	}{
		{"complete", page, cardSelector, "ok", "", "", 1},
		{"selector-matches-zero", page, "article.no-such-card", "ok", "selector_or_coverage", "", 0},
		{"captcha", `<div data-challenge="captcha">Synthetic challenge</div>` + page, cardSelector, "ok", "challenge_or_parser", "", 0},
		{"login", `<div data-challenge="login">Synthetic login</div>` + page, cardSelector, "ok", "challenge_or_parser", "", 0},
		{"missing-count", strings.Replace(page, "data-count=\"2\"", "data-other=\"2\"", 1), cardSelector, "ok", "selector_or_coverage", "", 0},
		{"incomplete", strings.Replace(page, "complete=\"yes\"", "complete=\"no\"", 1), cardSelector, "ok", "incomplete", "", 0},
		{"wrong-source", strings.Replace(page, "local-synthetic", "another-source", 1), cardSelector, "ok", "source_schema", "", 0},
		{"inexact-price", strings.Replace(page, "9007199254740993", "09007199254740993", 1), cardSelector, "ok", "price", "", 0},
		{"remote-photo", strings.Replace(page, allowedPhoto, "https://example.invalid/remote.png", 1), cardSelector, "ok", "", "photo_reference", 0},
		{"photo-redirect", page, cardSelector, "redirect", "", "photo_response", 1},
		{"photo-missing", page, cardSelector, "missing", "", "photo_response", 1},
		{"photo-wrong-mime", page, cardSelector, "mime", "", "photo_response", 1},
		{"photo-bad-png", page, cardSelector, "bad-png", "", "photo_dimensions", 1},
		{"photo-too-large", page, cardSelector, "large", "", "photo_response", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			paths := make(chan string, 8)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				paths <- r.URL.Path
				switch r.URL.Path {
				case "/":
					w.Header().Set("Content-Type", "text/html; charset=utf-8")
					_, _ = io.WriteString(w, tc.html)
				case allowedPhoto:
					w.Header().Set("Content-Type", "image/png")
					switch tc.photoMode {
					case "redirect":
						http.Redirect(w, r, "/not-allowed.png", http.StatusFound)
					case "missing":
						w.WriteHeader(http.StatusNotFound)
					case "mime":
						w.Header().Set("Content-Type", "text/plain")
						_, _ = w.Write(pngBytes.Bytes())
					case "bad-png":
						_, _ = io.WriteString(w, "not a raster file")
					case "large":
						_, _ = w.Write(make([]byte, (8<<10)+1))
					default:
						_, _ = w.Write(pngBytes.Bytes())
					}
				default:
					http.NotFound(w, r)
				}
			}))
			ctx, stop := context.WithTimeout(context.Background(), 3*time.Second)
			got := capture(ctx, compiler, server, tc.selector)
			stop()
			server.Close()
			close(paths)
			var allPaths []string
			for path := range paths {
				allPaths = append(allPaths, path)
			}
			if len(allPaths) != 1+tc.photoRequests || allPaths[0] != "/" || tc.photoRequests == 1 && allPaths[1] != allowedPhoto {
				t.Fatal(allPaths)
			}
			if got.reason != tc.want {
				t.Fatalf("got reason %q, want %q", got.reason, tc.want)
			}
			if tc.want != "" {
				if got.scan != nil || got.photo != nil {
					t.Fatal("failed capture produced potentially misleading observations or bytes")
				}
				return
			}
			if got.scan["complete"] != true || got.photoWarning != tc.photoWarning {
				t.Fatalf("complete or warning mismatch: %q", got.photoWarning)
			}
			if tc.photoWarning != "" {
				if got.photo != nil {
					t.Fatal("failed photo leaked bytes or a pin")
				}
			} else {
				if got.photo == nil || len(got.photo.png) == 0 || got.photo.pin != fmt.Sprintf("%x", sha256.Sum256(got.photo.png)) {
					t.Fatal("successful capture lacks exact image pin")
				}
				picture, err := png.Decode(bytes.NewReader(got.photo.png))
				if err != nil || picture.Bounds().Dx() != 7 || picture.Bounds().Dy() != 5 {
					t.Fatal("synthetic pixels missing", err)
				}
			}
			previous := al.Inputs{"source": "local-synthetic", "scope": "Киров", "captured_at": nil, "listings": []any{}}
			result, err := compiler.Invoke(context.Background(), "property.reconcile_scan@1.0.0", al.Inputs{"previous": previous, "scan": got.scan}, al.Limits{})
			if err != nil {
				t.Fatal(err)
			}
			out := result.(al.Inputs)
			rows := out["state"].(al.Inputs)["listings"].([]any)
			first := rows[0].(al.Inputs)
			second := rows[1].(al.Inputs)
			events := out["events"].([]any)
			if len(rows) != 2 || len(events) != 2 || first["title"] != "Дом у реки" ||
				first["price"].(al.Inputs)["minor"] != int64(9007199254740993) ||
				second["status"] != "sold_confirmed" ||
				events[1].(al.Inputs)["kind"] != "sold_confirmed" {
				t.Fatal("native registry result mismatch", out)
			}
			if got.photo == nil {
				if _, has := first["photo_ref"]; has {
					t.Fatal("failed photo leaked a reference to registry")
				}
				t.Logf("listing and exact price retained with warning %s", got.photoWarning)
			} else {
				if first["photo_ref"] != "sha256:"+got.photo.pin {
					t.Fatal("successful thumbnail pin not retained")
				}
				t.Logf("real HTML -> native registry: %s, exact price %d, PNG 7x5 %s", first["title"], first["price"].(al.Inputs)["minor"], got.photo.pin)
			}
		})
	}
}
