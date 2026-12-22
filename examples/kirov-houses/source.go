package kirovhouses

import (
	"context"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"golang.org/x/net/html"
)

const origin = "https://ru.m2bomber.com"
const district = "/house-sell/uranskii-raion-132-382784"
const listingPages = 4

var contour = [][2]int64{{49425000, 58704000}, {49600000, 58704000}, {49600000, 58754000}, {49420000, 58754000}}

const cardCap = 32
const bootstrapCard = "/obj/1408950347/view/house-sell/oricevskii-raion-132-382789/prodaetsa-2-etaznyi-dom-70-m"

var cardPath = regexp.MustCompile(`^/obj/([0-9]{3,20})/view/house-sell/[a-z0-9-]+/[a-z0-9-]+/?$`)

type getPublic func(context.Context, string) ([]byte, error)

func httpGetter() (getPublic, func()) {
	transport := &http.Transport{DialContext: (&net.Dialer{Timeout: 5 * time.Second}).DialContext,
		TLSHandshakeTimeout: 5 * time.Second, ResponseHeaderTimeout: 8 * time.Second, MaxIdleConnsPerHost: 2}
	client := &http.Client{Transport: transport, Timeout: 11 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return func(ctx context.Context, path string) ([]byte, error) {
		if !cardPath.MatchString(path) && path != district && !strings.HasPrefix(path, district+"?page=") {
			return nil, al.Reject(al.Denied)
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, origin+path, nil)
		if err != nil {
			return nil, al.Reject(al.Invalid)
		}
		req.Header.Set("Accept", "text/html")
		res, err := client.Do(req)
		if err != nil {
			return nil, al.Reject(al.Unavailable)
		}
		defer res.Body.Close()
		if res.StatusCode == 404 || res.StatusCode == 410 {
			return nil, errGone
		}
		if res.StatusCode == 403 || res.StatusCode == 429 {
			return nil, al.Reject(al.Denied)
		}
		media, _, err := mime.ParseMediaType(res.Header.Get("Content-Type"))
		if res.StatusCode != 200 || err != nil || media != "text/html" {
			return nil, al.Reject(al.Unavailable)
		}
		b, err := io.ReadAll(io.LimitReader(res.Body, (1<<20)+1))
		if err != nil {
			return nil, al.Reject(al.Unavailable)
		}
		if len(b) > 1<<20 {
			return nil, al.Reject(al.Limit)
		}
		return b, nil
	}, transport.CloseIdleConnections
}

var errGone = errors.New("public listing unavailable")

func walk(n *html.Node, visit func(*html.Node)) {
	visit(n)
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		walk(child, visit)
	}
}
func attr(n *html.Node, k string) string {
	for _, a := range n.Attr {
		if a.Key == k {
			return a.Val
		}
	}
	return ""
}
func txt(n *html.Node) string {
	var out []string
	walk(n, func(n *html.Node) {
		if n.Type == html.TextNode {
			out = append(out, n.Data)
		}
	})
	return strings.Join(strings.Fields(strings.Join(out, " ")), " ")
}

// The operator's saved draft outline. This planar, integer test includes the edge.
func insideKirov(x, y int64) bool {
	// Bounding box rejects invalid and adversarially large restored coordinates
	// before doing integer cross-products.
	if x < 49_420_000 || x > 49_600_000 || y < 58_704_000 || y > 58_754_000 {
		return false
	}
	poly := contour
	for i, a := range poly {
		b := poly[(i+1)%len(poly)]
		if (b[0]-a[0])*(y-a[1])-(b[1]-a[1])*(x-a[0]) < 0 {
			return false
		}
	}
	return true
}

func collect(ctx context.Context, get getPublic, pause func(context.Context) error) (al.Inputs, error) {
	specs := documentSpecs()
	return collectM2WithPlans(ctx, get, pause, specs[0], specs[1])
}

func collectM2WithPlans(ctx context.Context, get getPublic, pause func(context.Context) error, catalogDoc, cardDoc sourceDoc) (al.Inputs, error) {
	var metrics documentCounters
	paths, bounded, e := catalogDoc.walkCatalog(ctx, get, &metrics)
	if e != nil {
		return nil, e
	}
	if !slices.Contains(paths, bootstrapCard) {
		paths = append([]string{bootstrapCard}, paths...)
	}
	rows, checked, failed, capHit, e := cardDoc.runQueue(ctx, get, pause, paths, &metrics)
	if e != nil {
		return nil, e
	}

	// Network/parse failures aren't evidence that a property has vanished.
	if failed == checked {
		return nil, al.Reject(al.Unavailable)
	}
	return al.Inputs{"rows": rows, "cards_checked": int64(checked), "card_errors": int64(failed), "document_steps": metrics.report(), "coverage_limited": bounded || capHit || failed > 0}, nil
}

func waitCard(ctx context.Context) error {
	timer := time.NewTimer(250 * time.Millisecond)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// SourceProgress is emitted only when a real source read has finished.
type SourceProgress struct {
	Source        string    `json:"source"`
	Status        string    `json:"status"`
	Candidates    int64     `json:"candidates"`
	DocumentSteps al.Inputs `json:"document_steps,omitempty"`
}

func scan(ctx context.Context, notify func(SourceProgress), specs []sourceDoc, program combinedProgram) (al.Inputs, error) {
	a, endA := httpGetter()
	defer endA()
	b, endB := mirGetter()
	defer endB()
	if len(program) > 0 {
		return reportScopedParallel(ctx, specs, a, b, waitCard, program, notify)
	}
	return scanParallel(ctx, notify,
		func(ctx context.Context) (al.Inputs, error) {
			return collectM2WithPlans(ctx, a, waitCard, specs[0], specs[1])
		},
		func(ctx context.Context) (al.Inputs, error) {
			return collectMirWithPlans(ctx, b, waitCard, specs[2], specs[3])
		})
}

func scanParallel(ctx context.Context, notify func(SourceProgress), first, second func(context.Context) (al.Inputs, error)) (al.Inputs, error) {
	type result struct {
		name string
		data al.Inputs
		err  error
	}
	replies := make(chan result, 2)
	go func() { out, err := first(ctx); replies <- result{"m2bomber", out, err} }()
	go func() { out, err := second(ctx); replies <- result{"mirkvartir", out, err} }()
	byName := map[string]result{}
	for range 2 {
		var r result
		select {
		case r = <-replies:
		case <-ctx.Done():
			return nil, al.Reject(al.Canceled)
		}
		byName[r.name] = r
		if notify != nil {
			event := SourceProgress{Source: r.name, Status: "unavailable"}
			if r.err == nil {
				event.Status = "read"
				event.Candidates = int64(len(r.data["rows"].([]any)))
				event.DocumentSteps, _ = r.data["document_steps"].(al.Inputs)
			}
			notify(event)
		}
	}
	rows := []any{}
	sources := al.Inputs{}
	var cardCount, cardErrors int64
	limited, success := false, false
	for _, name := range []string{"m2bomber", "mirkvartir"} {
		r := byName[name]
		if r.err != nil {
			limited = true
			sources[name] = al.Inputs{"status": "unavailable", "code": string(al.CodeOf(r.err))}
			continue
		}
		success = true
		got, n, bad := r.data["rows"].([]any), r.data["cards_checked"].(int64), r.data["card_errors"].(int64)
		rows = append(rows, got...)
		cardCount += n
		cardErrors += bad
		partial := r.data["coverage_limited"].(bool)
		limited = limited || partial
		summary := al.Inputs{"status": "read", "cards_checked": n, "limited": partial}
		if metrics, ok := r.data["document_steps"].(al.Inputs); ok {
			summary["document_steps"] = metrics
		}
		sources[name] = summary
	}
	if !success {
		return nil, al.Reject(al.Unavailable)
	}
	return al.Inputs{"rows": rows, "cards_checked": cardCount, "card_errors": cardErrors, "coverage_limited": limited, "sources": sources}, nil
}
