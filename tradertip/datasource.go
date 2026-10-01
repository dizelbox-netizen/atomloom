package main

// Файл datasource.go — выбор источника рыночных данных (свечей) для расчёта
// индикаторов и сигналов. Код работает через абстракцию CandleSource; реализации:
// публичный API MOEX ISS (moex.Client) и Т-Инвестиции (broker.Tinkoff). Флаг
// --data-source выбирает явно, режим auto по умолчанию отдаёт приоритет
// Т-Инвестициям на реальном (боевом) счёте, во всех остальных случаях — MOEX.

import (
	"context"
	"strings"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/moex"
)

// CandleSource — источник исторических свечей (OHLCV) за период [from, till]
// по биржевому тикеру. Отдаёт канонический тип moex.Candle, на который опираются
// индикаторы и веб-дашборд, поэтому реализации конвертируют свой формат.
type CandleSource interface {
	Candles(ctx context.Context, ticker string, intervalMinutes int, from, till time.Time) ([]moex.Candle, error)
}

// resolveDataSource выбирает источник рыночных данных по режиму --data-source.
//   - "moex" — публичный API MOEX ISS (по умолчанию без токена);
//   - "tinkoff" — история свечей подключённого брокера Т-Инвестиций (нужен токен);
//   - "raw" — локальное хранилище 1-минутных баров ИИ-модуля (офлайн-бэктесты);
//   - "auto" (по умолчанию) — при подключённом брокере Т-Инвестиций (задан токен)
//     берём Т-Инвестиции (свечи в реальном времени, и в песочнице тоже), иначе
//     (бумажный портфель, без токена, бэктест) — бесплатный MOEX ISS.
//
// Возвращает выбранный источник и его человекочитаемое имя. При явном "tinkoff"
// без подключённого брокера источник — nil (вызывающий код завершит запуск).
func resolveDataSource(mode string, br broker.Broker, fallback *moex.Client, rawDir string) (CandleSource, string) {
	var tk *broker.Tinkoff
	if b, ok := br.(*broker.Tinkoff); ok {
		tk = b
	}
	switch strings.ToLower(mode) {
	case "moex":
		return fallback, "MOEX ISS"
	case "tinkoff":
		if tk == nil {
			return nil, "источник данных \"tinkoff\" требует --broker tinkoff и токен"
		}
		return tk, "Т-Инвестиции"
	case "raw":
		if rawDir == "" {
			return nil, "источник данных \"raw\" требует каталог хранилища (--raw-dir)"
		}
		return &rawSource{root: rawDir}, "локальные бары ИИ-модуля (" + rawDir + ")"
	default: // "auto" и всё неизвестное
		// У Т-Инвестиций свечи идут в реальном времени (без 15-минутной задержки
		// бесплатного MOEX ISS) и в песочнице тоже — реальные котировки настоящих бумаг.
		// Поэтому при подключённом брокере Т-Инвестиций (задан токен) всегда предпочитаем
		// его: иначе графики/индикаторы отстают на задержку MOEX (~15 мин) и выглядят
		// «рваными». MOEX остаётся явным выбором --data-source moex.
		if tk != nil {
			return tk, "Т-Инвестиции"
		}
		return fallback, "MOEX ISS"
	}
}
