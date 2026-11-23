"""Конфигурация ИИ2: все параметры и гиперпараметры системы.

Единственный источник настроек; импортируется main.py и передаётся в модули.
Воспроизводимость фиксируется в CONFIG.seed.
"""
from __future__ import annotations

from dataclasses import dataclass, field


@dataclass
class Config:
    """Все параметры системы (Google-style docstring не нужен — поля самодокументирующие)."""

    # ── Данные ────────────────────────────────────────────────────────────────
    DATA_FILE: str = "data.csv"          # один CSV (date,open,high,low,close,volume)
    DATA_DIR: str = ""                   # каталог CSV по тикерам (прод: ai_strategy_data/ai2/csv)
    TIMEFRAME: str = "15min"
    CONTINUOUS_LABELS: bool = False
    TRAIN_SIZE_DAYS: int = 365
    TEST_SIZE_DAYS: int = 30
    STEP_DAYS: int = 30
    EMBARGO_BARS: int = 10               # purge gap между train и test (баров)
    MIN_ROWS: int = 500                  # меньше строк — тикер пропускается

    # ── Признаки ─────────────────────────────────────────────────────────────
    RSI_PERIOD: int = 14
    MACD_FAST: int = 12
    MACD_SLOW: int = 26
    MACD_SIGNAL: int = 9
    BB_PERIOD: int = 20
    BB_STD: float = 2.0
    ATR_PERIOD: int = 14
    VWAP_PERIOD: int = 20
    ZSCORE_WINDOW: int = 60

    # ── Модели ───────────────────────────────────────────────────────────────
    LGBM_PARAMS: dict = field(default_factory=lambda: {
        "objective": "regression",
        "n_estimators": 500,
        "learning_rate": 0.05,
        "max_depth": 6,
        "num_leaves": 31,
        "min_child_samples": 20,
        "subsample": 0.8,
        "colsample_bytree": 0.8,
        "reg_alpha": 0.1,
        "reg_lambda": 1.0,
        "n_jobs": 1,  # Native LightGBM training must coexist with the Torch backends.
        "verbose": -1,
    })

    TCN_PARAMS: dict = field(default_factory=lambda: {
        "num_channels": [64, 64, 64],
        "kernel_size": 3,
        "dropout": 0.3,
        "input_dim": 20,
        "seq_len": 60,
        "output_dim": 1,
        "batch_size": 256,
        "max_epochs": 100,
        "patience": 10,
        "lr": 1e-3,
        "weight_decay": 1e-5,
    })

    ATTENTION_PARAMS: dict = field(default_factory=lambda: {
        "d_model": 64,
        "n_heads": 4,
        "num_layers": 2,
        "dropout": 0.2,
        "seq_len": 60,
        "input_dim": 20,
        "batch_size": 256,
        "max_epochs": 100,
        "lr": 1e-3,
    })

    # ── Мета-модель ──────────────────────────────────────────────────────────
    META_THRESHOLD: float = 0.55         # мин confidence для сигнала (0.6 давал полную тишину:
                                         # фактические confidence 0.43–0.64, медиана 0.495)
    META_MODEL_TYPE: str = "logistic"    # logistic | mlp
    HARD_FILTERS: bool = False           # жёсткие фильтры: ADX/волатильность/объём зануляют
                                         # сигнал. По умолчанию мягко — режут только размер:
                                         # ADX(15м) ≤ 20 у ВСЕХ бумаг РФ → жёсткий режим давал
                                         # 0 сигналов всегда (торговые гейты — у движка Go).

    # ── Риск-менеджмент ──────────────────────────────────────────────────────
    COMMISSION_PCT: float = 0.0005       # 0.05% на сделку
    SLIPPAGE_PCT: float = 0.001          # 0.1% от цены
    STOP_LOSS_ATR_MULT: float = 2.0
    TAKE_PROFIT_ATR_MULT: float = 3.0
    ALLOW_SHORT: bool = False
    RISK_PER_TRADE: float = 0.0025
    SHORT_BORROW_ANNUAL: float = 0.18
    MAX_POSITION_PCT: float = 0.10       # максимум 10% капитала на позицию
    KELLY_FRACTION: float = 0.25         # fractional Kelly
    MAX_DRAWDOWN_DAY_PCT: float = 0.01   # стоп на день
    MAX_TRADES_PER_DAY: int = 10

    # ── Фильтры ──────────────────────────────────────────────────────────────
    ADX_THRESHOLD: int = 20              # ниже — боковик
    VOLUME_RATIO_THRESHOLD: float = 0.7  # мин объём от среднего
    ATR_HIGH_MULT: float = 2.5           # волатильность выше нормы
    CORRELATION_THRESHOLD: float = 0.7   # корреляция с индексом

    # ── Целевая переменная ───────────────────────────────────────────────────
    FORECAST_HORIZON: int = 10           # баров вперёд
    TARGET_TYPE: str = "return"          # return | direction | ordinal

    # ── Многогоризонтный путь прогноза (PathQuantiles) ───────────────────────
    # По каждому горизонту (M15-баров от последнего бара) — медианная модель
    # будущей доходности; путь строится из предсказаний по горизонтам, конус
    # 10/90% — из OOS-остатков. Горизонт сигнала (FORECAST_HORIZON) добавляется
    # автоматически; путь диагностический, не голосует в торговом ансамбле.
    PATH_HORIZONS: tuple = (2, 6, 12, 24, 36)   # 30м, 1.5ч, 3ч, 6ч, 9ч
    PATH_MODEL_PARAMS: dict = field(default_factory=lambda: {
        "n_estimators": 120,   # деревьев на горизонт
        "learning_rate": 0.06,
        "num_leaves": 15,
        "max_rows": 8000,      # прореживание длинной истории
        "n_jobs": 1,
    })

    # ── Воспроизводимость / выход ────────────────────────────────────────────
    SEED: int = 42
    MODELS_DIR: str = "models"           # сохранение моделей окна
    OUTPUT_DIR: str = "out"              # графики/метрики
    NORM_WINDOW: int = 60                # окно z-score нормализации признаков
    SEQ_LEN: int = 60                    # длина входа нейросетей (баров)


CONFIG = Config()
