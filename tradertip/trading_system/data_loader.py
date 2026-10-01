"""Загрузка и предобработка данных: CSV, синтетика, walk-forward окна.

Прод-формат CSV — экспорт Go-программы (ai_strategy_data/ai2/csv/<ТИКЕР>.csv):
    date,open,high,low,close,volume      (date — RFC3339 с офсетом МСК)
"""
from __future__ import annotations

import logging
from typing import Iterator, Tuple

import numpy as np
import pandas as pd

logger = logging.getLogger("ai2.data")


class DataLoader:
    """Загрузка и базовая предобработка OHLCV-данных."""

    @staticmethod
    def load_csv(path: str) -> pd.DataFrame:
        """Загрузка CSV с колонками date,open,high,low,close,volume.

        Args:
            path: путь к файлу.

        Returns:
            DataFrame с DatetimeIndex (UTC+MSK), отсортированный, без дубликатов/NaN.

        Raises:
            FileNotFoundError: файл не существует.
            ValueError: нет обязательных колонок.
        """
        df = pd.read_csv(path)
        need = {"date", "open", "high", "low", "close", "volume"}
        missing = need - set(df.columns)
        if missing:
            raise ValueError(f"нет колонок {missing} в {path}")
        df["date"] = pd.to_datetime(df["date"], utc=True, format="mixed")
        df = df.set_index("date").sort_index()
        dup = df.index.duplicated()
        if dup.any():
            logger.warning("%s: удалено %d дубликатов времени", path, int(dup.sum()))
            df = df[~dup]
        before = len(df)
        df = df.dropna(subset=["open", "high", "low", "close", "volume"])
        if len(df) < before:
            logger.warning("%s: удалено %d строк с NaN", path, before - len(df))
        gaps = df.index.to_series().diff().dt.total_seconds()
        big = gaps[gaps > gaps.median() * 4]
        if len(big):
            logger.info("%s: %d крупных пауз во времени (праздники/ночь) — ок", path, len(big))
        return df

    @staticmethod
    def load_dir(directory: str, tickers: list[str] | None = None) -> dict[str, pd.DataFrame]:
        """Загрузка всех CSV каталога: {тикер: df}. Файл без данных — пропускается."""
        out: dict[str, pd.DataFrame] = {}
        for p in sorted(directory.glob("*.csv")) if directory.is_dir() else []:
            name = p.stem.upper()
            if tickers and name not in tickers:
                continue
            try:
                df = DataLoader.load_csv(str(p))
            except Exception as e:  # noqa: BLE001 — битый файл не должен ронять прогон
                logger.warning("%s: %v", p, e)
                continue
            if len(df) >= 60:
                out[name] = df
        logger.info("load_dir: %d тикеров из %s", len(out), directory)
        return out

    @staticmethod
    def generate_synthetic_data(n_rows: int = 10000, start_price: float = 100.0,
                                seed: int = 42) -> pd.DataFrame:
        """Синтетика для прогона без реальных данных: GBM + суточная сезонность + шум.

        Args:
            n_rows: число 15-мин баров.
            start_price: стартовая цена.
            seed: зерно генератора.

        Returns:
            DataFrame с колонками open,high,low,close,volume и частотой 15 минут.
        """
        rng = np.random.default_rng(seed)
        n = n_rows
        drift = 0.00002
        vol = 0.0015
        season = np.sin(np.arange(n) / (96.0 / (2 * np.pi))) * 0.0008  # суточная волна
        noise = rng.normal(0, 0.0006, n)
        rets = drift + season + noise + rng.normal(0, vol, n) * 0.5
        close = start_price * np.exp(np.cumsum(rets))
        open_ = np.roll(close, 1)
        open_[0] = start_price
        spread = np.abs(rng.normal(0, 0.002, n)) * close
        high = np.maximum(open_, close) * (1 + spread)
        low = np.minimum(open_, close) * (1 - np.abs(rng.normal(0, 0.002, n)))
        vol = rng.integers(500, 5000, n).astype(float)
        idx = pd.date_range("2024-01-02 10:00", periods=n, freq="15min", tz="Europe/Moscow")
        df = pd.DataFrame({"open": open_, "high": high, "low": low, "close": close, "volume": vol}, index=idx)
        return df

    @staticmethod
    def split_walk_forward(df: pd.DataFrame, train_days: int, test_days: int,
                           step_days: int, embargo_bars: int = 10) -> Iterator[Tuple[pd.DataFrame, pd.DataFrame]]:
        """Генератор walk-forward окон (train, test) с purge gap (embargo).

        Args:
            df: данные с DatetimeIndex.
            train_days: длина обучающего окна, календарных дней.
            test_days: длина тестового окна.
            step_days: шаг сдвига окна.
            embargo_bars: сколько баров в конце train удаляется перед test.

        Yields:
            Кортежи (train_df, test_df).
        """
        start = df.index[0]
        end = df.index[-1]
        train_delta = pd.Timedelta(days=train_days)
        test_delta = pd.Timedelta(days=test_days)
        step_delta = pd.Timedelta(days=step_days)
        t0 = start + train_delta
        while t0 + test_delta <= end:
            train = df[(df.index >= t0 - train_delta) & (df.index < t0 - pd.Timedelta(minutes=15 * embargo_bars))]
            test = df[(df.index >= t0) & (df.index < t0 + test_delta)]
            if len(train) > 100 and len(test) > 20:
                yield train, test
            else:
                logger.warning("окно %s: мало данных (train=%d test=%d) — пропуск", t0.date(), len(train), len(test))
            t0 += step_delta
