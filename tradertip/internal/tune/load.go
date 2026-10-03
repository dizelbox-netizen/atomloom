// Загрузка обогащённого архива сделок (data/tune/enriched/**), созданного
// tunehist.Enrich, для атрибуции и обучения. Все сделки архива несут снимок
// контекста: "snapshot" (живой) или "raw-replay" (восстановленный).

package tune

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"tradertip/internal/trades"
)

// LoadEnriched читает весь обогащённый архив data/tune/enriched/<аккаунт>/…json
// и возвращает плоский список сделок. Ошибка отдельного файла не прерывает
// загрузку (возвращается с продолжением), только полностью пустой архив — ошибка.
func LoadEnriched(dataRoot string) ([]trades.Trade, error) {
	root := filepath.Join(dataRoot, "tune", "enriched")
	var out []trades.Trade
	err := filepath.WalkDir(root, func(path string, de fs.DirEntry, err error) error {
		if err != nil {
			if os.IsNotExist(err) {
				return fmt.Errorf("обогащённый архив %s не найден — запустите --tune-enrich", root)
			}
			return err
		}
		if de.IsDir() || filepath.Ext(de.Name()) != ".json" {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil // пропускаем нечитаемый файл, не срывая загрузку
		}
		var day []trades.Trade
		if json.Unmarshal(data, &day) != nil || len(day) == 0 {
			return nil
		}
		out = append(out, day...)
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("обогащённый архив %s пуст — запустите --tune-enrich", root)
	}
	return out, nil
}
