package webdata

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

func epubFixture(opf string, order []string) (string, string) {
	c := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?><container version="1.0" xmlns="%s"><rootfiles><rootfile full-path="%s" media-type="application/oebps-package+xml"/></rootfiles></container>`, epubContainerNS, opf)
	var spine strings.Builder
	for _, i := range order {
		mode := ""
		if i == "gallery" {
			mode = ` linear="no"`
		}
		fmt.Fprintf(&spine, `<p:itemref idref="%s"%s/>`, i, mode)
	}
	p := fmt.Sprintf(`<?xml version="1.0"?><!-- inert --><p:package xmlns:p="%s" xmlns:dc="http://purl.org/dc/elements/1.1/" version="3.0" unique-identifier="pub"><p:metadata><dc:identifier id="pub">urn:example:generated</dc:identifier><dc:title>Generated</dc:title><dc:language>en</dc:language><p:meta property="dcterms:modified">2026-01-01T00:00:00Z</p:meta></p:metadata><p:manifest><p:item id="last" href="text/end.xhtml" media-type="application/xhtml+xml"/><p:item id="first" href="text/start.xhtml" media-type="application/xhtml+xml"/><p:item id="gallery" href="gallery.xhtml" media-type="application/xhtml+xml"/><p:item id="toc" href="nav.xhtml" media-type="application/xhtml+xml" properties="nav"/></p:manifest><p:spine>%s</p:spine></p:package>`, epubPackageNS, spine.String())
	return c, p
}

func epubCompiler(t *testing.T) al.Compiler {
	t.Helper()
	var reg al.Registry
	if err := std.Register(&reg); err != nil {
		t.Fatal(err)
	}
	if err := Register(&reg); err != nil {
		t.Fatal(err)
	}
	return al.Compiler{Atoms: reg.Snapshot()}
}

func TestEPUBSpineMembersReadsZIPInSpineOrder(t *testing.T) {
	engine := epubCompiler(t)
	for _, prefix := range []string{"", "Books/Vol/"} {
		for _, order := range [][]string{{"first", "gallery", "last"}, {"last", "first", "gallery"}} {
			t.Run(prefix+strings.Join(order, "-"), func(t *testing.T) {
				c, p := epubFixture(prefix+"package.opf", order)
				var buf bytes.Buffer
				w := zip.NewWriter(&buf)
				header := &zip.FileHeader{Name: "mimetype", Method: zip.Store, CRC32: 0x2cab616f, CompressedSize64: 20, UncompressedSize64: 20}
				m, err := w.CreateRaw(header)
				if err != nil {
					t.Fatal(err)
				}
				if _, err = m.Write([]byte("application/epub+zip")); err != nil {
					t.Fatal(err)
				}
				fingerprints := map[string]string{"last": "text/end.xhtml", "first": "text/start.xhtml", "gallery": "gallery.xhtml"}
				xhtml := func(body string) string {
					return `<html xmlns="http://www.w3.org/1999/xhtml"><head><title>Generated</title></head><body>` + body + `</body></html>`
				}
				for _, entry := range [][2]string{
					{prefix + "text/end.xhtml", xhtml("<p>last</p>")},
					{"META-INF/container.xml", c},
					{prefix + "text/start.xhtml", xhtml("<p>first</p>")},
					{prefix + "nav.xhtml", xhtml(`<nav xmlns:epub="http://www.idpf.org/2007/ops" epub:type="toc"><ol><li><a href="text/start.xhtml">Start</a></li></ol></nav>`)},
					{prefix + "package.opf", p},
					{prefix + "gallery.xhtml", xhtml("<p>gallery</p>")},
				} {
					dst, err := w.Create(entry[0])
					if err != nil {
						t.Fatal(err)
					}
					if _, err = dst.Write([]byte(entry[1])); err != nil {
						t.Fatal(err)
					}
				}
				if err := w.Close(); err != nil {
					t.Fatal(err)
				}
				data := base64.StdEncoding.EncodeToString(buf.Bytes())
				read := func(path string) string {
					t.Helper()
					s, err := engine.Invoke(t.Context(), "archive.zip_read_text@1.0.0", al.Inputs{"data": data, "path": path}, al.Limits{})
					if err != nil {
						t.Fatal(err)
					}
					return s.(string)
				}
				got, err := engine.Invoke(t.Context(), "epub.spine_members@1.0.0", al.Inputs{
					"container": read("META-INF/container.xml"), "package": read(prefix + "package.opf"),
				}, al.Limits{})
				if err != nil {
					t.Fatal(err)
				}
				want := make([]any, 0, len(order))
				for _, i := range order {
					want = append(want, al.Inputs{"id": i, "member_path": prefix + fingerprints[i], "linear": i != "gallery"})
				}
				if !reflect.DeepEqual(got, want) {
					t.Fatalf("got %#v want %#v", got, want)
				}
				for j, row := range got.([]any) {
					gotText := read(row.(al.Inputs)["member_path"].(string))
					if gotText != xhtml("<p>"+order[j]+"</p>") {
						t.Fatalf("wrong chapter %d: %q", j, gotText)
					}
				}
			})
		}
	}
}

func TestEPUBSpineMembersRejectsAmbiguousOrUnsupportedInputs(t *testing.T) {
	engine := epubCompiler(t)
	c, p := epubFixture("Books/Vol/package.opf", []string{"first", "gallery", "last"})
	for _, bad := range []string{"../gallery.xhtml", "a/../gallery.xhtml", "https://example.org/gallery.xhtml", "//example.org/a.xhtml", "gallery.xhtml#p", "gallery.xhtml?q=1", "%2e%2e/gallery.xhtml", "/gallery.xhtml", "a//gallery.xhtml", "a\\gallery.xhtml", "con.xhtml", "gallery.xhtml.", "gallery.xhtml/"} {
		got, err := engine.Invoke(t.Context(), "epub.spine_members@1.0.0", al.Inputs{"container": c, "package": strings.Replace(p, "gallery.xhtml", bad, 1)}, al.Limits{})
		if got != nil || !al.Is(err, al.Invalid) {
			t.Errorf("href %q accepted: %v %v", bad, got, err)
		}
	}
	cases := []struct {
		name, c, p string
		kind       al.Code
	}{
		{"case-alias", c, strings.Replace(p, "gallery.xhtml", "TEXT/START.xhtml", 1), al.Conflict},
		{"duplicate-id", c, strings.Replace(p, `id="gallery"`, `id="last"`, 1), al.Conflict},
		{"duplicate-idref", c, strings.Replace(p, `idref="gallery"`, `idref="last"`, 1), al.Conflict},
		{"dangling-idref", c, strings.Replace(p, `idref="gallery"`, `idref="typo"`, 1), al.Invalid},
		{"wrong-namespace", c, strings.Replace(p, epubPackageNS, "urn:wrong", 1), al.Invalid},
		{"linear-empty", c, strings.Replace(p, `linear="no"`, `linear=""`, 1), al.Invalid},
		{"all-nonlinear", c, strings.Replace(strings.Replace(p, `idref="first"`, `idref="first" linear="no"`, 1), `idref="last"`, `idref="last" linear="no"`, 1), al.Invalid},
		{"xml-base", c, strings.Replace(p, `id="gallery"`, `id="gallery" xml:base="../other/"`, 1), al.Invalid},
		{"foreign-fallback", c, strings.Replace(p, `id="gallery"`, `id="gallery" fallback="first"`, 1), al.Invalid},
		{"extra-root", c, p + "<extra/>", al.Invalid},
		{"doctype", strings.Replace(c, "<container", `<!DOCTYPE container><container`, 1), p, al.Invalid},
		{"multiple-rootfiles", strings.Replace(c, "</rootfiles>", `<rootfile full-path="other.opf" media-type="application/oebps-package+xml"/></rootfiles>`, 1), p, al.Invalid},
		{"xml-limit", c, p + strings.Repeat(" ", epubXMLBytes), al.Limit},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := engine.Invoke(t.Context(), "epub.spine_members@1.0.0", al.Inputs{"container": tc.c, "package": tc.p}, al.Limits{})
			if got != nil || !al.Is(err, tc.kind) {
				t.Fatalf("wanted %v, got %v / %v", tc.kind, got, err)
			}
		})
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got, err := epubSpineMembers(ctx, c, p); got != nil || !al.Is(err, al.Canceled) {
		t.Fatalf("missed cancellation: %v / %v", got, err)
	}
}

func TestEPUBSpineMembersValidatesBothXMLDeclarations(t *testing.T) {
	r := epubCompiler(t)
	c, p := epubFixture("package.opf", []string{"first", "gallery", "last"})
	_, c, _ = strings.Cut(c, "?>")
	_, p, _ = strings.Cut(p, "?>")
	legitimate := "\ufeff<?xml\nversion = '1.0' encoding = \"utf-8\"\tstandalone='no' ?>\n"
	out, err := r.Invoke(t.Context(), "epub.spine_members@1.0.0", al.Inputs{"container": legitimate + c, "package": legitimate + p}, al.Limits{})
	if err != nil || len(out.([]any)) != 3 {
		t.Fatalf("valid declarations failed: %#v %v", out, err)
	}
	for _, malformed := range []string{
		"<?xml nonsense?>", "<?xml?>", "<?xml version='1.0' version='1.0'?>",
		"<?xml version='1.0' encoding='UTF-16'?>", "<?xml version='1.0' standalone='maybe'?>",
		"<?xml version='1.0'?> <!DOCTYPE gpx SYSTEM 'https://example.invalid/gpx.dtd'>",
	} {
		for _, in := range []al.Inputs{{"container": malformed + c, "package": p}, {"container": c, "package": malformed + p}} {
			out, err := r.Invoke(t.Context(), "epub.spine_members@1.0.0", in, al.Limits{})
			if out != nil || !al.Is(err, al.Invalid) {
				t.Errorf("unsupported declaration %q accepted: %#v %v", malformed, out, err)
			}
		}
	}
}
