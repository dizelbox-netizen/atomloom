"""Загрузка и предобработка данных: CSV, синтетика, walk-forward окна.

Прод-формат CSV — экспорт Go-программы (ai_strategy_data/ai2/csv/<ТИКЕР>.csv):
    date,open,high,low,close,volume      (date — RFC3339 с офсетом МСК)

ИСПРАВЛЕНО: %v -> %s в logger.warning (Python формат).
"""
from __future__ import annotations

import logging
import hashlib
import io
import re
from decimal import Decimal
from typing import Iterator, Tuple

import numpy as np
import pandas as pd
from pathlib import Path

COMPLETE_M15_CONTRACT = "complete-m15-share-volume-v2"
AUDITED_RESEARCH_M15_CONTRACT = "daily-audited-m15-research-v1"
ISS_RECONCILED_M15_CONTRACT = "iss-daily-reconciled-m15-v1"
SANDBOX_ISS_M15_CONTRACT = "sandbox-iss-m15-v1"

logger = logging.getLogger("ai2.data")


class DataLoader:
    """Загрузка и базовая предобработка OHLCV-данных."""

    @staticmethod
    def load_csv(path: str, *, allow_audited_research: bool = False) -> pd.DataFrame:
        """Загрузка CSV с колонками date,open,high,low,close,volume."""
        with open(path, "rb") as source:
            raw = source.read(64 * 1024 * 1024 + 1)
        complete_prefix = b"# tradertip-complete-m15-shares-csv-v2 sha256="
        research_prefix = b"# tradertip-audited-history-m15-research-v1 sha256="
        reconciled_prefix = b"# tradertip-iss-daily-reconciled-m15-v1 sha256="
        sandbox_prefix = b"# tradertip-sandbox-iss-m15-v1 sha256="
        complete = raw.startswith(complete_prefix)
        research = allow_audited_research and raw.startswith(research_prefix)
        reconciled = raw.startswith(reconciled_prefix)
        sandbox = raw.startswith(sandbox_prefix)
        if sandbox:
            prefix, contract = sandbox_prefix, SANDBOX_ISS_M15_CONTRACT
        elif reconciled:
            prefix, contract = reconciled_prefix, ISS_RECONCILED_M15_CONTRACT
        elif research:
            prefix, contract = research_prefix, AUDITED_RESEARCH_M15_CONTRACT
        elif complete:
            prefix, contract = complete_prefix, COMPLETE_M15_CONTRACT
        else:
            prefix, contract = b"# tradertip-declared-shares-csv-v1 sha256=", "declared-share-volume-v1"
        if len(raw) > 64 * 1024 * 1024 or not raw.startswith(prefix):
            raise ValueError(f"{path}: declared share-volume CSV contract required; legacy units unverified")
        marker, separator, body = raw.partition(b"\n")
        expected = marker[len(prefix):]
        if (not separator or not re.fullmatch(rb"[0-9a-f]{64}", expected)
                or not body.endswith(b"\n") or hashlib.sha256(body).hexdigest().encode() != expected):
            raise ValueError(f"{path}: CSV body checksum or complete body differs")
        if not body.startswith(b"date,open,high,low,close,volume\n"):
            raise ValueError(f"{path}: canonical OHLCV header required")
        df = pd.read_csv(io.BytesIO(body), dtype="string", keep_default_na=False)
        if list(df.columns) != ["date", "open", "high", "low", "close", "volume"] or len(df) > 500000:
            raise ValueError(f"{path}: CSV columns or row budget invalid")
        number = re.compile(r"-?(?:0|[1-9][0-9]*)(?:\.[0-9]+)?(?:[eE][+-]?[0-9]+)?\Z")
        timestamp = re.compile(r"[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:00(?:\.0+)?(?:Z|[+-][0-9]{2}:[0-9]{2})\Z")
        for value in df["date"]:
            if (not timestamp.fullmatch(value)
                    or not value.endswith("Z") and (int(value[-5:-3]) > 23 or int(value[-2:]) > 59)):
                raise ValueError(f"{path}: whole-minute RFC3339 timestamps with an offset required")
        df["date"] = pd.to_datetime(df["date"], utc=True, format="mixed")
        df = df.set_index("date")
        if df.empty or df.index.hasnans or not df.index.is_unique or not df.index.is_monotonic_increasing:
            raise ValueError(f"{path}: expected nonempty, unique, ordered timestamps")
        if (complete or research or reconciled or sandbox) and (df.index.minute % 15 != 0).any():
            raise ValueError(f"{path}: complete M15 timestamp is off the 15-minute grid")
        cols = ["open", "high", "low", "close", "volume"]
        for column in cols:
            for value in df[column]:
                if len(value) > 128 or not number.fullmatch(value):
                    raise ValueError(f"{path}: invalid numeric syntax")
        volumes = []
        for value in df["volume"]:
            if "e" in value.lower() and abs(int(value.lower().split("e")[1])) > 128:
                raise ValueError(f"{path}: volume exponent outside boundary")
            count = Decimal(value)
            if not count.is_finite() or count != count.to_integral_value() or count < 0 or count > 2**53:
                raise ValueError(f"{path}: share volume must be an exact bounded integer")
            volumes.append(int(count))
        df["volume"] = np.asarray(volumes, dtype=np.int64)
        for column in cols[:-1]:
            df[column] = df[column].astype(float)
        if not np.isfinite(df[cols].to_numpy(dtype=float)).all():
            raise ValueError(f"{path}: non-finite OHLCV; data must be repaired explicitly")
        if ((df[["open", "high", "low", "close"]] <= 0).any().any()
                or (df.high < df[["open", "low", "close"]].max(axis=1)).any()
                or (df.low > df[["open", "high", "close"]].min(axis=1)).any()):
            raise ValueError(f"{path}: invalid OHLCV bounds")
        df.attrs.update(volume_unit="historical_observed_counts" if research else "shares", source_contract=contract,
                        body_sha256=expected.decode(), source_independently_attested=False)
        gaps = df.index.to_series().diff().dt.total_seconds()
        big = gaps[gaps > gaps.median() * 4]
        if len(big):
            logger.info("%s: %d large gaps; exchange calendar validation still required", path, len(big))
        return df

    @staticmethod
    def load_dir(directory: str, tickers: list[str] | None = None) -> dict[str, pd.DataFrame]:
        """Загрузка всех CSV каталога: {тикер: df}."""
        d = Path(directory)
        out: dict[str, pd.DataFrame] = {}
        for p in sorted(d.glob("*.csv")) if d.is_dir() else []:
            name = p.stem.upper()
            if tickers and name not in tickers:
                continue
            try:
                df = DataLoader.load_csv(str(p))
            except Exception as e:
                raise ValueError(f"dataset rejected: {p}: {e}") from e
            if len(df) >= 60:
                out[name] = df
        logger.info("load_dir: %d тикеров из %s", len(out), d)
        return out

    @staticmethod
    def generate_synthetic_data(n_rows: int = 10000, start_price: float = 100.0,
                                seed: int = 42) -> pd.DataFrame:
        """Синтетика: GBM + суточная сезонность + шум."""
        rng = np.random.default_rng(seed)
        n = n_rows
        drift = 0.00002
        vol = 0.0015
        season = np.sin(np.arange(n) / (96.0 / (2 * np.pi))) * 0.0008
        noise = rng.normal(0, 0.0006, n)
        rets = drift + season + noise + rng.normal(0, vol, n) * 0.5
        close = start_price * np.exp(np.cumsum(rets))
        open_ = np.roll(close, 1)
        open_[0] = start_price
        spread = np.abs(rng.normal(0, 0.002, n))
        high = np.maximum(open_, close) * (1 + spread)
        low = np.minimum(open_, close) * (1 - np.abs(rng.normal(0, 0.002, n)))
        vol_arr = rng.integers(500, 5000, n).astype(float)
        idx = pd.date_range("2024-01-02 10:00", periods=n, freq="15min", tz="Europe/Moscow")
        df = pd.DataFrame({"open": open_, "high": high, "low": low,
                           "close": close, "volume": vol_arr}, index=idx)
        return df

    @staticmethod
    def split_walk_forward(df: pd.DataFrame, train_days: int, test_days: int,
                           step_days: int, embargo_bars: int = 10) -> Iterator[Tuple[pd.DataFrame, pd.DataFrame]]:
        """Генератор walk-forward окон (train, test) с purge gap."""
        if min(train_days, test_days, step_days) <= 0 or embargo_bars < 0:
            raise ValueError("invalid walk-forward window")
        if df.empty:
            return
        if not df.index.is_unique or not df.index.is_monotonic_increasing:
            raise ValueError("walk-forward requires ordered unique timestamps")
        if step_days < test_days:
            raise ValueError("overlapping test windows would duplicate out-of-sample returns")
        start = df.index[0]
        end = df.index[-1]
        train_delta = pd.Timedelta(days=train_days)
        test_delta = pd.Timedelta(days=test_days)
        step_delta = pd.Timedelta(days=step_days)
        t0 = start + train_delta
        while t0 + test_delta <= end:
            train = df[(df.index >= t0 - train_delta) & (df.index < t0)]
            if embargo_bars:
                train = train.iloc[:-embargo_bars]
            test = df[(df.index >= t0) & (df.index < t0 + test_delta)]
            if len(train) > 100 and len(test) > 20:
                yield train, test
            else:
                logger.debug("skip: train=%d test=%d at %s", len(train), len(test), t0)
            t0 += step_delta
