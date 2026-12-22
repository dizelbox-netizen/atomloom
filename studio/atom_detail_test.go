package studio

import (
	"bytes"
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestStudioAtomDetailExactPureDescriptor(t *testing.T) {
	r := std.Registry()
	calls := 0
	for _, spec := range []al.Spec{
		{Name: "sample.identity", Version: "1.0.0", Effect: al.Pure, Inputs: al.Ports{"arg": al.String}, Output: al.String},
		{Name: "sample.identity", Version: "1.0.1", Effect: al.Pure, Inputs: al.Ports{"arg": al.Int}, Output: al.Int},
		{Name: "sample.read", Version: "1.0.0", Effect: al.Read, Inputs: al.Ports{"arg": al.String}, Output: al.String, Capabilities: []string{"source.read"}},
	} {
		if err := r.Register(al.Func{Descriptor: spec, Apply: func(context.Context, al.Inputs) (any, error) { calls++; return nil, nil }}); err != nil {
			t.Fatal(err)
		}
	}
	wb := local{snapshot: r.Snapshot(), slots: make(chan struct{}, 1)}
	for _, tc := range []struct {
		key, origin string
		code        int
		kind        al.Kind
	}{
		{"sample.identity@1.0.0", "", 200, al.String},
		{"sample.identity@1.0.1", "", 200, al.Int},
		{"sample.identity", "", 400, ""},
		{"sample.identity@1.0.2", "", 404, ""},
		{"sample.read@1.0.0", "", 404, ""},
		{"sample.identity@1.0.0", "http://127.0.0.1:7072", 403, ""},
	} {
		raw, _ := json.Marshal(al.Inputs{"action": "atom_detail", "operation": tc.key})
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:7071/api/authoring", bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		if tc.origin != "" {
			req.Header.Set("Origin", tc.origin)
		}
		w := httptest.NewRecorder()
		wb.ServeHTTP(w, req)
		if w.Code != tc.code || calls != 0 {
			t.Fatalf("%s: %d %d %s", tc.key, w.Code, calls, w.Body)
		}
		if tc.code != 200 {
			if strings.Contains(w.Body.String(), tc.key) || strings.Contains(w.Body.String(), "source.read") {
				t.Fatal(w.Body)
			}
			continue
		}
		var v struct{ Atom al.Spec }
		if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil || v.Atom.Key() != tc.key || v.Atom.Inputs["arg"] != tc.kind || v.Atom.Output != tc.kind {
			t.Fatal(err, w.Body)
		}
	}
}

func TestStudioAtomDetailCuratedStarterMetadata(t *testing.T) {
	stock := std.Registry().Snapshot()
	var registry al.Registry
	calls := 0
	requirements := []struct {
		key     string
		phrases []string
	}{
		{"records.join_known_asof_keyed@1.0.0", []string{"уже доступное к моменту решения", "от наблюдения, а не от публикации", "правая часть пары — null"}},
		{"records.audit_source_agreement@1.0.0", []string{"отсутствие поля и отсутствие записи", "совпадение не доказывает точность"}},
		{"metrics.linear_fit_int@1.0.0", []string{"наименьших квадратов", "точными дробями", "все значения x одинаковы"}},
		{"metrics.counter_intervals_int@1.0.0", []string{"сброс, пропуск", "1024 записей", "не угадывает расход"}},
		{"graph.required_path_nodes@1.0.0", []string{"каждом пути", "128 вершин", "не учитывает длительности"}},
		{"image.png_alpha_bounds@1.0.0", []string{"1–65535", "found=false", "нулевой прямоугольник"}},
		{"image.pad_png_transparent@1.0.0", []string{"без изменения масштаба", "RGBA16", "полностью прозрачен"}},
		{"archive.zip_create_bytes@1.0.0", []string{"детерминированный ZIP", "коллизии", "без записи на диск"}},
		{"archive.zip_read_bytes@1.0.0", []string{"нулевой CRC", "выбранного файла", "не извлекает файлы"}},
		{"time.decode_elapsed_duration@1.0.0", []string{"наносекунды без округления", "86400 секунд", "без календарных"}},
		{"encoding.windows1251_decode@1.0.0", []string{"256 КиБ", "0x98 отклоняется", "без подстановки"}},
		{"worksheet.encode_xlsx_typed@1.0.0", []string{"15 десятичных цифр", "null пропускается", "не превращается в формулу"}},
		{"graph.shortest_path_hops@1.0.0", []string{"наименьшим числом рёбер", "4096 вершин", "длительности не являются весами"}},
		{"records.match_ordered_quantities_int@1.0.0", []string{"порядок входных строк", "128 строк на сторону", "Не резервирует товары"}},
		{"time.split_intervals_by_grid_int@1.0.0", []string{"Сохраняет исходный ID", "2048 фрагментов", "Перекрытия не объединяет"}},
		{"metrics.theil_sen_slope_int@1.0.0", []string{"медиану наклонов", "от 2 до 128", "с разными x"}},
		{"image.jpeg_oriented_png@1.0.0", []string{"JPEG в PNG", "ориентацию EXIF", "Не проверяет происхождение"}},
	}
	for _, tc := range requirements {
		spec, ok := stock.Lookup(tc.key)
		if !ok || !authorPure(spec) {
			t.Fatalf("%s: expected a registered pure version", tc.key)
		}
		if e := registry.Register(al.Func{Descriptor: spec, Apply: func(context.Context, al.Inputs) (any, error) {
			calls++
			return nil, al.Reject(al.Failed)
		}}); e != nil {
			t.Fatal(e)
		}
	}
	wb := local{snapshot: registry.Snapshot(), slots: make(chan struct{}, 1)}
	detail := func(t *testing.T, key string) *httptest.ResponseRecorder {
		t.Helper()
		raw, e := json.Marshal(al.Inputs{"action": "atom_detail", "operation": key})
		if e != nil {
			t.Fatal(e)
		}
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:7071/api/authoring", bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		wb.ServeHTTP(w, req)
		if calls != 0 {
			t.Fatal("metadata lookup applied an atom")
		}
		return w
	}
	for _, tc := range requirements {
		t.Run(tc.key, func(t *testing.T) {
			want, _ := stock.Lookup(tc.key)
			w := detail(t, tc.key)
			var payload struct {
				Atom    al.Spec
				Summary string
			}
			if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &payload) != nil ||
				payload.Atom.Key() != want.Key() || !maps.Equal(payload.Atom.Inputs, want.Inputs) ||
				payload.Atom.Output != want.Output || !authorPure(payload.Atom) {
				t.Fatalf("unexpected metadata response: %d %s", w.Code, w.Body)
			}
			for _, phrase := range tc.phrases {
				if !strings.Contains(payload.Summary, phrase) {
					t.Fatalf("missing metadata phrase %q", phrase)
				}
			}
			unknown := want.Name + "@99.0.0"
			w = detail(t, unknown)
			if w.Code != http.StatusNotFound || strings.Contains(w.Body.String(), unknown) {
				t.Fatalf("unexpected missing-version response: %d %s", w.Code, w.Body)
			}
		})
	}
}
