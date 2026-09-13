// Хранилище новостей в newsdata/. Каждая новость бакетится по дню выборки (пояс MSK)
// в файл newsdata/ГГГГ/ММ/ДД.json — JSON-массив статей дня (атомарная запись через
// .tmp+rename). Посторонние .json-файлы в каталоге (например net.json с весами сети)
// сделками/новостями не являются и при чтении пропускаются.
package news

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// Store — потокобезопасный доступ к новостям на диске (каталог newsdata/).
type Store struct {
	mu  sync.Mutex
	dir string
}

// NewStore открывает каталог новостей; при отсутствии создаёт его.
// Возвращает nil, если dir == "" (хранилище отключено).
func NewStore(dir string) (*Store, error) {
	if dir == "" {
		return nil, nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("news: каталог %s: %w", dir, err)
	}
	return &Store{dir: dir}, nil
}

// Enabled — включено ли хранилище.
func (s *Store) Enabled() bool { return s != nil }

// dailyJSON возвращает путь к файлу новостей за день t (в поясе торгов MSK).
func (s *Store) dailyJSON(t time.Time) string {
	msk := t.In(mskZone())
	return filepath.Join(s.dir, fmt.Sprintf("%04d/%02d/%02d.json",
		msk.Year(), int(msk.Month()), msk.Day()))
}

// Add дописывает статью в файл дня её выборки.
func (s *Store) Add(a Article) error {
	if s == nil {
		return nil
	}
	ft := a.FetchedAt
	if ft.IsZero() {
		ft = time.Now()
	}
	path := s.dailyJSON(ft)

	s.mu.Lock()
	defer s.mu.Unlock()

	var day []Article
	if data, err := os.ReadFile(path); err == nil && len(data) > 0 {
		if jerr := json.Unmarshal(data, &day); jerr != nil {
			return fmt.Errorf("news: чтение %s: %w", path, jerr)
		}
	}
	// Дедупликация по стабильному ID не дает повторным выборкам одного источника
	// раздувать файлы и статистику. Уже сохраненную статью не перезаписываем.
	for _, old := range day {
		if old.ID != "" && old.ID == a.ID {
			return nil
		}
	}
	day = append(day, a)
	return writeAtomic(path, day)
}

// writeAtomic пишет JSON-массив статей атомарно (временный файл + rename).
func writeAtomic(path string, arts []Article) error {
	data, err := json.MarshalIndent(arts, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// All возвращает все новости каталога, самые новые первыми.
func (s *Store) All() ([]Article, error) {
	if s == nil {
		return nil, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.loadAllLocked()
}

// loadAllLocked обходит дерево каталога при удержании блокировки; читаются только
// файлы дней newsdata/ГГГГ/ММ/ДД.json, прочие .json (например net.json) пропускаются.
func (s *Store) loadAllLocked() ([]Article, error) {
	var out []Article
	err := filepath.Walk(s.dir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() || filepath.Ext(path) != ".json" || strings.HasSuffix(path, ".tmp") {
			return nil
		}
		if !isDayFile(s.dir, path) {
			return nil // не файл новостей дня (например net.json)
		}
		data, rerr := os.ReadFile(path)
		if rerr != nil {
			return rerr
		}
		var day []Article
		if jerr := json.Unmarshal(data, &day); jerr != nil {
			return jerr
		}
		out = append(out, day...)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("news: чтение %s: %w", s.dir, err)
	}
	// Новые первыми.
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].FetchedAt.After(out[j].FetchedAt)
	})
	return out, nil
}

var dayFileRe = regexp.MustCompile(`^(\d{4})/(\d{2})/(\d{2})\.json$`)

// isDayFile возвращает true, если файл в хранилище — файл новостей дня вида
// newsdata/ГГГГ/ММ/ДД.json (а не, например, net.json с весами нейросети).
func isDayFile(dir, path string) bool {
	rel, err := filepath.Rel(dir, path)
	if err != nil {
		return false
	}
	return dayFileRe.MatchString(filepath.ToSlash(rel))
}

// Dates возвращает отсортированное множество дат (YYYY-MM-DD, МСК), для которых
// в хранилище есть новости.
func (s *Store) Dates() ([]string, error) {
	if s == nil {
		return nil, nil
	}
	set := map[string]bool{}
	err := filepath.Walk(s.dir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() || filepath.Ext(path) != ".json" {
			return nil
		}
		rel, rerr := filepath.Rel(s.dir, path)
		if rerr != nil {
			return nil
		}
		if m := dayFileRe.FindStringSubmatch(filepath.ToSlash(rel)); m != nil {
			set[m[1]+"-"+m[2]+"-"+m[3]] = true
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	var out []string
	for d := range set {
		out = append(out, d)
	}
	sort.Strings(out)
	return out, nil
}

// mskZone возвращает пояс торгов Московской биржи (UTC+3) — как в блоке trades.
func mskZone() *time.Location {
	return time.FixedZone("MSK", 3*60*60)
}
