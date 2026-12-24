// Package webdata provides bounded document processing and an opt-in HTTP reader.
package webdata

import (
	"context"
	"crypto/tls"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/provenance"
	"golang.org/x/net/html"
)

func Attr(n *html.Node, k string) string {
	for _, a := range n.Attr {
		if a.Key == k {
			return a.Val
		}
	}
	return ""
}

func Walk(n *html.Node, fn func(*html.Node)) {
	if n == nil {
		return
	}
	fn(n)
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		Walk(c, fn)
	}
}

func Parse(src string) (*html.Node, error) {
	if len(src) > 1<<20 {
		return nil, al.Reject(al.Limit)
	}
	root, e := html.Parse(strings.NewReader(src))
	if e != nil {
		return nil, al.Reject(al.Invalid)
	}
	return root, nil
}

func Extract(src string) (al.Inputs, error) {
	root, e := Parse(src)
	if e != nil {
		return nil, e
	}
	var b strings.Builder
	links := []any{}
	var visit func(*html.Node)
	visit = func(n *html.Node) {
		if n.Type == html.ElementNode {
			switch n.Data {
			case "script", "style":
				return
			case "a":
				if h := Attr(n, "href"); h != "" {
					links = append(links, h)
				}
			}
		}
		if n.Type == html.TextNode {
			b.WriteString(n.Data)
			b.WriteByte(' ')
		}
		for x := n.FirstChild; x != nil; x = x.NextSibling {
			visit(x)
		}
	}
	visit(root)
	return al.Inputs{"text": strings.Join(strings.Fields(b.String()), " "), "links": links}, nil
}

func Feed(src string, page, pages int64) (any, error) {
	root, e := Parse(src)
	if e != nil {
		return nil, e
	}
	var section *html.Node
	count := 0
	Walk(root, func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "section" && Attr(n, "id") == "feed" {
			section = n
			count++
		}
	})
	if count != 1 || Attr(section, "data-view") != "current" || Attr(section, "data-complete") != "yes" || page < 1 || pages < page || Attr(section, "data-page") != strconv.FormatInt(page, 10) || Attr(section, "data-pages") != strconv.FormatInt(pages, 10) {
		return nil, al.Reject(al.Unavailable)
	}
	rows := []any{}
	valid := true
	Walk(section, func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "article" {
			id := Attr(n, "data-id")
			if id == "" {
				valid = false
			}
			rows = append(rows, al.Inputs{"id": id})
		}
	})
	if !valid || strconv.Itoa(len(rows)) != Attr(section, "data-count") {
		return nil, al.Reject(al.Unavailable)
	}
	return rows, nil
}

func Register(r *al.Registry) error {
	if e := registerWebAuditWave48(r); e != nil {
		return e
	}
	if e := registerWebAuditWave49(r); e != nil {
		return e
	}
	if e := registerWebAuditWave47(r); e != nil {
		return e
	}
	if e := registerWebAuditWave46(r); e != nil {
		return e
	}
	if e := registerWebAuditWave45(r); e != nil {
		return e
	}
	if e := registerWebAuditWave44(r); e != nil {
		return e
	}
	if e := registerWebAuditWave43(r); e != nil {
		return e
	}
	if e := registerWebPipelineWave42(r); e != nil {
		return e
	}
	if e := registerWebEvidenceWave41(r); e != nil {
		return e
	}
	if e := registerSavedWebMetadataWave40(r); e != nil {
		return e
	}
	if e := registerSavedWebStructures(r); e != nil {
		return e
	}
	if e := registerSavedWebContracts(r); e != nil {
		return e
	}
	if e := registerSavedWebDeclarations(r); e != nil {
		return e
	}
	if e := registerSavedWebContext(r); e != nil {
		return e
	}
	if e := registerSavedWebOrder(r); e != nil {
		return e
	}
	if e := registerSavedWebFields(r); e != nil {
		return e
	}
	if e := registerSavedWebReference(r); e != nil {
		return e
	}
	if e := registerSavedWebClosures(r); e != nil {
		return e
	}
	if e := registerSavedEvidenceTopologies(r); e != nil {
		return e
	}
	if e := registerSavedWorkflowShapes(r); e != nil {
		return e
	}
	if e := registerSavedWebBindings(r); e != nil {
		return e
	}
	if e := registerSavedWebRelations(r); e != nil {
		return e
	}
	if e := registerSavedReplayEvidence(r); e != nil {
		return e
	}
	if e := registerSavedWebObservations(r); e != nil {
		return e
	}
	if e := registerSavedWebComparisons(r); e != nil {
		return e
	}
	if e := registerSavedInventoryComposition(r); e != nil {
		return e
	}
	if e := registerSavedStructuredNavigation(r); e != nil {
		return e
	}
	if e := registerSavedAuthoredWeb(r); e != nil {
		return e
	}
	if e := registerSavedSnapshotContracts(r); e != nil {
		return e
	}
	if e := registerLocalWebComposition(r); e != nil {
		return e
	}
	if e := registerSavedWebMetadata(r); e != nil {
		return e
	}
	if e := registerSavedWebEvidence(r); e != nil {
		return e
	}
	if e := registerSavedContractComposition(r); e != nil {
		return e
	}
	if e := registerSavedBrowserStructure(r); e != nil {
		return e
	}
	if e := registerSavedWebPostprocessing(r); e != nil {
		return e
	}
	if e := registerSavedWebIntake(r); e != nil {
		return e
	}
	if e := registerSavedWebVariants(r); e != nil {
		return e
	}
	if e := registerSavedFieldTransforms(r); e != nil {
		return e
	}
	if e := registerStructuredSavedWeb(r); e != nil {
		return e
	}
	if e := registerSavedWebNormalization(r); e != nil {
		return e
	}
	if e := registerSavedWebCompose(r); e != nil {
		return e
	}
	if e := registerSavedDocumentComposition(r); e != nil {
		return e
	}
	if e := registerWebDocumentContracts(r); e != nil {
		return e
	}
	if e := registerSavedDeclarations(r); e != nil {
		return e
	}
	if e := registerSavedWebTransforms(r); e != nil {
		return e
	}
	if e := registerSavedWebReconciliation(r); e != nil {
		return e
	}
	if e := registerSavedWebShapes(r); e != nil {
		return e
	}
	if e := registerSyndicationAudits(r); e != nil {
		return e
	}
	if e := registerSavedWebAudits(r); e != nil {
		return e
	}
	if e := provenance.Register(r); e != nil {
		return e
	}
	if e := registerURLData(r); e != nil {
		return e
	}
	if err := registerHTMLCards(r); err != nil {
		return err
	}
	if e := registerStructuredFields(r); e != nil {
		return e
	}
	if e := registerHTMLSelectGroups(r); e != nil {
		return e
	}
	if e := registerHTMLSelect(r); e != nil {
		return e
	}
	if e := registerSrcset(r); e != nil {
		return e
	}
	if e := registerHTMLFormInventory(r); e != nil {
		return e
	}
	if e := registerOpenAPIDeclared(r); e != nil {
		return e
	}
	if e := registerStaticTable(r); e != nil {
		return e
	}
	if e := registerHTMLDocument(r); e != nil {
		return e
	}
	if e := r.Register(al.Func{Descriptor: al.Spec{Name: "html.extract", Version: "1.0.0", Inputs: al.Ports{"html": al.String}, Output: al.Object, Effect: al.Pure}, Apply: func(_ context.Context, i al.Inputs) (any, error) { return Extract(i["html"].(string)) }}); e != nil {
		return e
	}
	if e := r.Register(al.Func{Descriptor: al.Spec{Name: "html.feed", Version: "1.0.0", Inputs: al.Ports{"html": al.String, "page": al.Int, "pages": al.Int}, Output: al.Records, Effect: al.Pure}, Apply: func(_ context.Context, i al.Inputs) (any, error) {
		return Feed(i["html"].(string), i["page"].(int64), i["pages"].(int64))
	}}); e != nil {
		return e
	}
	if e := registerXMLFeeds(r); e != nil {
		return e
	}
	if e := registerSavedEntityTags(r); e != nil {
		return e
	}
	if e := registerSavedConditionalAudit(r); e != nil {
		return e
	}
	if e := registerSavedContentDisposition(r); e != nil {
		return e
	}
	if e := registerSavedMultipart(r); e != nil {
		return e
	}
	if e := registerRedirectAudit(r); e != nil {
		return e
	}
	if e := registerSavedContentRange(r); e != nil {
		return e
	}
	if e := registerSavedRangeSetAudit(r); e != nil {
		return e
	}
	if e := registerSavedContentType(r); e != nil {
		return e
	}
	if e := registerLinkHeader(r); e != nil {
		return e
	}
	if e := registerCacheControl(r); e != nil {
		return e
	}
	if e := registerSavedPlist(r); e != nil {
		return e
	}
	if e := registerRetryAfter(r); e != nil {
		return e
	}
	if e := registerSitemap(r); e != nil {
		return e
	}
	if e := registerGPX(r); e != nil {
		return e
	}
	if e := registerEPUBSpine(r); e != nil {
		return e
	}
	if e := registerWorksheet(r); e != nil {
		return e
	}
	if e := registerWorksheetResolve(r); e != nil {
		return e
	}
	if e := registerWorksheetODS(r); e != nil {
		return e
	}
	if e := registerWorksheetExported(r); e != nil {
		return e
	}
	return registerRecordFeeds(r)
}

// Reader pins approved HTTPS origins to host-supplied public IPs. It never uses a proxy.
type Reader struct {
	origins map[string]netip.Addr
	test    http.RoundTripper
	scoped  bool
}

func NewReader(origins map[string]netip.Addr) *Reader {
	r := &Reader{origins: map[string]netip.Addr{}}
	for k, a := range origins {
		if a.IsGlobalUnicast() && !a.IsPrivate() && a.Zone() == "" && a.Unmap() == a {
			r.origins[k] = a
		}
	}
	return r
}

func TestReader(origin string, rt http.RoundTripper) *Reader {
	return &Reader{origins: map[string]netip.Addr{origin: {}}, test: rt}
}

func (r *Reader) allowed(u *url.URL) bool {
	if u == nil || u.User != nil || u.Opaque != "" || u.Fragment != "" || u.Host == "" || u.Scheme != "https" && !(r.test != nil && u.Scheme == "http") {
		return false
	}
	_, ok := r.origins[u.Scheme+"://"+u.Host]
	return ok
}

func (r *Reader) Get(ctx context.Context, raw string) (string, error) {
	if r.scoped {
		// A retained registry never holds the URL, response or credentials.
		get, ok := ctx.Value(r).(scopedGET)
		if !ok {
			return "", al.Reject(al.Denied)
		}
		return get(ctx, raw)
	}
	u, e := url.Parse(raw)
	if e != nil || !r.allowed(u) {
		return "", al.Reject(al.Denied)
	}
	tr := readerTransport()
	tr.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, e := net.SplitHostPort(addr)
		if e != nil {
			return nil, al.Reject(al.Denied)
		}
		key := "https://" + net.JoinHostPort(host, port)
		a, ok := r.origins[key]
		if !ok && port == "443" {
			a, ok = r.origins["https://"+host]
		}
		if !ok || !a.IsValid() {
			return nil, al.Reject(al.Denied)
		}
		return (&net.Dialer{Timeout: 3 * time.Second}).DialContext(ctx, "tcp", net.JoinHostPort(a.String(), port))
	}
	client := http.Client{Transport: tr, Timeout: 8 * time.Second, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) > 4 || !r.allowed(req.URL) {
			return al.Reject(al.Denied)
		}
		req.Header = make(http.Header)
		return nil
	}}
	if r.test != nil {
		client.Transport = r.test
	}
	return requestText(ctx, &client, raw, "")
}

func readerTransport() *http.Transport {
	return &http.Transport{TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12}, MaxResponseHeaderBytes: 32768, DisableKeepAlives: true}
}

func requestText(ctx context.Context, client *http.Client, raw, bearer string) (string, error) {
	req, e := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if e != nil {
		return "", al.Reject(al.Invalid)
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	resp, e := client.Do(req)
	if e != nil {
		return "", al.Reject(al.Unavailable)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 || !slices.Contains([]string{"", "identity"}, resp.Header.Get("Content-Encoding")) {
		return "", al.Reject(al.Unavailable)
	}
	b, e := io.ReadAll(io.LimitReader(resp.Body, (1<<20)+1))
	if e != nil || len(b) > 1<<20 {
		return "", al.Reject(al.Limit)
	}
	return string(b), nil
}

func (r *Reader) Atom() al.Atom {
	return al.Func{Descriptor: al.Spec{Name: "http.get", Version: "1.0.0", Effect: al.Read, Capabilities: []string{"network.get"}, Inputs: al.Ports{"url": al.String}, Output: al.String}, Apply: func(ctx context.Context, i al.Inputs) (any, error) { return r.Get(ctx, i["url"].(string)) }}
}
