# ИИ2 — python-ансамбль прогноза акций для tradertip

Система прогнозирования поведения акций: ансамбль **LightGBM + TCN + Attention**
с мета-моделью (meta-labeling по Лопесу де Прадо), фильтрами и риск-менеджментом.
Обучается на ТЕХ ЖЕ данных, что собирает ИИ-модуль основной программы
(`ai_strategy_data/raw/YYYY/MM/DD/<ТИКЕР>.txt` → экспорт в M15 CSV),
и пишет прогнозы в `ai_strategy_data/ai2/predictions.json`, которые движок Go
подставляет в набор как стратегии **«ИИ2-модуль»** (14-я) и **«ИИ2-прогноз»** (15-я).

## Установка

```bash
cd trading_system
python3.11 -m venv .venv && source .venv/bin/activate
pip install -r requirements.txt
```

FALLBACK-и: без `lightgbm` — sklearn HistGradientBoosting; без `torch` —
ансамбль из табличной модели; без `matplotlib` — метрики без графиков.

## Запуск

```bash
# Прод: все тикеры из экспорта Go (tradertip должен поработать с --ai2)
python main.py --dir ../ai_strategy_data/ai2/csv-complete

# Быстрый прогон / отдельные тикеры
python main.py --dir ../ai_strategy_data/ai2/csv-complete --tickers SBER,GAZP --quick

# Один CSV / синтетика (проверка системы без реальных данных)
python main.py --data data.csv
python main.py --synthetic --rows 10000
```

Выход: `predictions.json` (atomic write) + графики fold-ов в `out/`, модели в `models/`.

## История MOEX ISS для обучения

Из корня TraderTip выгрузите закрытые московские даты и запустите обычный ансамбль на полученном CSV.

```sh
go run ./cmd/ai2export --iss-from 2026-10-06 --iss-through 2026-11-19 \
  --iss-capture ./ai_strategy_data/ai2/iss-capture --tickers AFLT,BSPB
trading_system/.venv/bin/python trading_system/main.py --quick \
  --dir ./ai_strategy_data/ai2/csv-iss-reconciled --out ./ai_strategy_data/ai2/iss-research-predictions.json
```

Экспорт проверяет дневные OHLC и объём по минутным свечам ISS. При совпадении в каждый M15 входят фактически наблюдавшиеся минуты. Пустые интервалы остаются пропусками. При расхождении CSV по этой бумаге сохраняет прежние данные, обработка списка продолжается. В один запрос можно включить до 60 дат и дозагрузить другие периоды в тот же CSV. При повторной загрузке общей даты значения должны совпасть. Команда сохраняет ответы ISS и печатает идентификаторы минутного и дневного снимков и контрольную сумму CSV.

CSV `iss-daily-reconciled-m15-v1` использует закрытую историю для обучения и диагностики. Автоматическая публикация через `--follow-closed` по-прежнему требует источник `complete-m15-share-volume-v2` и свежую закрытую M15.

## Контракт с Go-программой

```
Go (tradertip --ai2)                              Python (trading_system/)
────────────────────                              ────────────────────────
runAI2Export: raw/*.txt ──M15──▶ csv-complete/<ТИКЕР>.csv ──▶ DataLoader.load_dir
NewAI2 ◀── predictions.json (direction/confidence/expected_return/forecast[])
  ├─ «ИИ2-модуль»   = direction × confidence после независимого допуска
  ├─ «ИИ2-прогноз»  = expected_return / 0.012 после независимого допуска
  └─ график: forecast[] — проверенные цены и интервалы по отдельным горизонтам
```

## Архитектура

```
CSV (M15) → FeatureEngineer (~50 признаков)
                 ├─▶ LightGBM (регрессия доходности, early stopping)
                 ├─▶ TCN (dilated causal conv, asym. loss)
                 └─▶ SimpleAttention (2×MHA, asym. loss)
                         │
              meta-features (mean/std/agreement/proxy)
                         │
              MetaModel (logistic/mlp) — meta-labeling:
              «прибыльна ли сделка по сигналу?» (с учётом комиссий)
                         │
              FilterManager (ADX/волат/объём/календарь/DD/лимит сделок)
                         │
              direction, confidence, risk, size → бэктест → метрики
```

## Признаки (основные группы)

| Группа | Примеры |
|---|---|
| Технические | RSI14, MACD line/signal/hist, BB (upper/mid/lower/width), ATR14, VWAP20, ADX14, Stoch14, CCI20 |
| Ценовые | return_1/5/10, log_return_1/5, high_low_range, body_size, upper/lower_shadow, candle_body_ratio |
| Объёмные | volume_delta, volume_ma_20, volume_ratio, OBV, volume_zscore_60, cumulative_delta |
| Временные | dow/hod/minute sin-cos, is_market_open, is_first/last_30min, minutes_to_close |
| Статистические | roll_mean/std/skew/kurt, zscore_close, hurst (упрощ.), autocorr lag1/lag5 |
| Кросс-актив | corr_index_20, beta_index_60, relative_strength (если дан индекс) |

Нормализация — z-score по СКОЛЬЗЯЩЕМУ окну (без утечки), клип [-5,5];
целевая — future return за `FORECAST_HORIZON` (10) баров.

## Модели и их роли

- **LightGBM** — базовая табличная модель, устойчива на малых данных; importance.
- **TCN** — локальные паттерны, экспоненциальный receptive field (dilations 1..16);
  асимметричный loss: ложная покупка ×2, упущенный рост ×0.5.
- **SimpleAttention** — глобальные зависимости (2 слоя MHA, PE синусоидальный).
- **MetaModel** — не предсказывает доходность, а предсказывает «сделка прибыльна?»
  (meta-labeling); финальный сигнал проходит только при confidence ≥ `META_THRESHOLD`.

## Фильтры и риск

ADX ≥ 20 (иначе боковик), волатильность ≤ 2.5× долгосрочного ATR, объём ≥ 0.7× среднего,
календарь (выходные/события ±30 мин), дневная просадка < 3% (стоп дня), ≤ 10 сделок/день.
Размер позиции — fractional Kelly (0.25) × confidence × (1 − risk), ≤ 25% капитала.
Бэктест: комиссия 0.05%, проскальзывание 0.1%, стоп 2×ATR, тейк 3×ATR, вход по
ОТКРЫТИЮ следующего бара (задержка 1 бар).

## Интерпретация выхода predictions.json

| Поле | Смысл |
|---|---|
| `direction` | 1 buy, −1 sell, 0 hold |
| `confidence` | вероятность «сделка прибыльна» от мета-модели (0..1) |
| `expected_return` | средний прогноз доходности ансамбля за 10 баров |
| `risk_score` | разброс прогнозов подмоделей (0..1) |
| `position_size_hint` | подсказка размера позиции (0..1) |
| `signal_agreement` | все подмодели согласны по знаку |
| `meta_pass` | сигнал прошёл все проверки Python, включая достаточность и положительный результат отложенных окон после расходов |
| `entry_check` | первая непройденная проверка или `passed`, порог уверенности, фактическое и минимальное число окон и сделок и совокупная доходность |
| `forecast[]` | отдельные цены и интервалы для горизонтов, прошедших проверку относительно неизменной цены |
| `forecast_quality` | статус, контракт входных свечей и метрики проверки по горизонтам |

Go использует `entry_check` для пояснения решения в движке и на графиках. Качество ценовых точек проверяется отдельно. Для торгового сигнала движок проверяет независимый допуск, актуальность расчёта и ширину интервала.

## Параметры

Всё — в `config.py` (данные, признаки, модели, мета, риск, фильтры, seed).
Окна walk-forward переопределяются флагами `--train-days/--test-days/--step-days`.

## Известные ограничения

- Одна модель на тикер без кросс-обучения между бумагами (мало данных на новых тикерах).
- Для автоматической публикации входной M15 из `csv-complete` требует 15 закрытых минутных свечей. История со сверкой дневных OHLC и объёма доступна для обучения и диагностики через `csv-iss-reconciled`.
- Бэктест без стакана/частичных исполнений; ликвидность только через volume-фильтр.
- Correlation-фильтр упрощён (по знаку доходности, не по фактической корреляции окна).

## Дальнейшие шаги

- Temporal Fusion Transformer (multi-horizon, attention по признакам).
- RL-агент для сайзинга (уровень позиции вместо хинта).
- Онлайн-дообучение по мере прихода баров (как у ИИ-модуля Go).
- LLM-агент для новостного контекста (сентимент как отдельный признак).
