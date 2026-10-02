"""Генерация признаков: технические, ценовые, объёмные, временные, статистические.

Все признаки строятся ТОЛЬКО из прошлых данных (rolling/shift) — утечек нет;
целевая переменная — только future (shift(-h)). Без ta/talib — чистый pandas.

ИСПРАВЛЕНО: сырые OHLCV+ATR сохраняются в *_raw колонках до нормализации.
Бэктест использует *_raw, а не z-score → корректные цены и стопы.
"""
from __future__ import annotations

import logging
from typing import Optional

import numpy as np
import pandas as pd

logger = logging.getLogger("ai2.features")

# Признаки, которые НЕ нормализуются z-score (циклические/бинарные/целевая).
NON_NORMALIZED = {"dow_sin", "dow_cos", "hod_sin", "hod_cos", "moh_sin", "moh_cos",
                  "is_market_open", "is_first_30min", "is_last_30min", "minutes_to_close",
                  "target", "future_return"}

# Колонки, которые сохраняются в сыром виде (не нормализуются, не идут в модели).
RAW_COLUMNS = {"open_raw", "high_raw", "low_raw", "close_raw", "volume_raw",
                "atr_raw", "vwap_raw"}


def _rsi(close: pd.Series, period: int = 14) -> pd.Series:
    """RSI по Уайлдеру (ewm)."""
    delta = close.diff()
    gain = delta.clip(lower=0).ewm(alpha=1 / period, adjust=False).mean()
    loss = (-delta.clip(upper=0)).ewm(alpha=1 / period, adjust=False).mean()
    rs = gain / loss.replace(0, np.nan)
    return (100 - 100 / (1 + rs)).fillna(50.0)


def _true_range(df: pd.DataFrame) -> pd.Series:
    return pd.concat([df["high"] - df["low"],
                      (df["high"] - df["close"].shift()).abs(),
                      (df["low"] - df["close"].shift()).abs()], axis=1).max(axis=1)


def _adx(df: pd.DataFrame, period: int = 14) -> pd.Series:
    """ADX (упрощённая Wilder-реализация на ewm)."""
    up = df["high"].diff()
    dn = -df["low"].diff()
    plus_dm = pd.Series(np.where((up > dn) & (up > 0), up, 0.0), index=df.index)
    minus_dm = pd.Series(np.where((dn > up) & (dn > 0), dn, 0.0), index=df.index)
    atr = _true_range(df).ewm(alpha=1 / period, adjust=False).mean()
    pdi = (plus_dm.ewm(alpha=1 / period, adjust=False).mean() / atr.replace(0, np.nan) * 100).fillna(0)
    mdi = (minus_dm.ewm(alpha=1 / period, adjust=False).mean() / atr.replace(0, np.nan) * 100).fillna(0)
    dx = (pdi - mdi).abs() / (pdi + mdi).replace(0, np.nan) * 100
    return dx.ewm(alpha=1 / period, adjust=False).mean().fillna(0)


class FeatureEngineer:
    """Генерация всех признаков; build_all() собирает полный конвейер."""

    def __init__(self, cfg) -> None:
        self.cfg = cfg

    def add_technical(self, df: pd.DataFrame) -> pd.DataFrame:
        """RSI, MACD (line/signal/hist), Bollinger (upper/mid/lower/width), ATR, VWAP, ADX, Stochastic, CCI."""
        cfg = self.cfg
        c = df["close"]
        df["rsi"] = _rsi(c, cfg.RSI_PERIOD)
        ema_f = c.ewm(span=cfg.MACD_FAST, adjust=False).mean()
        ema_s = c.ewm(span=cfg.MACD_SLOW, adjust=False).mean()
        df["macd"] = ema_f - ema_s
        df["macd_signal"] = df["macd"].ewm(span=cfg.MACD_SIGNAL, adjust=False).mean()
        df["macd_hist"] = df["macd"] - df["macd_signal"]
        mid = c.rolling(cfg.BB_PERIOD).mean()
        std = c.rolling(cfg.BB_PERIOD).std()
        df["bb_mid"] = mid
        df["bb_upper"] = mid + cfg.BB_STD * std
        df["bb_lower"] = mid - cfg.BB_STD * std
        df["bb_width"] = (df["bb_upper"] - df["bb_lower"]) / mid.replace(0, np.nan)
        df["atr"] = _true_range(df).ewm(alpha=1 / cfg.ATR_PERIOD, adjust=False).mean()
        tp = (df["high"] + df["low"] + df["close"]) / 3
        vol_sum = df["volume"].rolling(cfg.VWAP_PERIOD).sum().replace(0, np.nan)
        df["vwap"] = (tp * df["volume"]).rolling(cfg.VWAP_PERIOD).sum() / vol_sum
        df["adx"] = _adx(df, cfg.ATR_PERIOD)
        low_n = df["low"].rolling(cfg.RSI_PERIOD).min()
        high_n = df["high"].rolling(cfg.RSI_PERIOD).max()
        df["stoch"] = 100 * (c - low_n) / (high_n - low_n).replace(0, np.nan)
        tp_sma = tp.rolling(cfg.ATR_PERIOD).mean()
        md = (tp - tp_sma).abs().rolling(cfg.ATR_PERIOD).mean()
        df["cci"] = (tp - tp_sma) / (0.015 * md.replace(0, np.nan))
        return df

    def add_price_features(self, df: pd.DataFrame) -> pd.DataFrame:
        """Доходности, лог-доходности, диапазоны и геометрия свечи."""
        c = df["close"]
        for k in (1, 5, 10):
            df[f"return_{k}"] = c.pct_change(k)
        df["log_return_1"] = np.log(c / c.shift(1))
        df["log_return_5"] = np.log(c / c.shift(5))
        df["high_low_range"] = (df["high"] - df["low"]) / c.replace(0, np.nan)
        df["close_open_range"] = (df["close"] - df["open"]) / df["open"].replace(0, np.nan)
        body = (df["close"] - df["open"])
        rng = (df["high"] - df["low"]).replace(0, np.nan)
        df["body_size"] = body / rng
        df["upper_shadow"] = (df["high"] - df[["open", "close"]].max(axis=1)) / rng
        df["lower_shadow"] = (df[["open", "close"]].min(axis=1) - df["low"]) / rng
        return df

    def add_volume_features(self, df: pd.DataFrame) -> pd.DataFrame:
        """Объёмные признаки: delta, MA, ratio, OBV, z-score."""
        v = df["volume"]
        df["volume_delta"] = v.diff()
        df["volume_ma_20"] = v.rolling(20).mean()
        df["volume_ratio"] = v / df["volume_ma_20"].replace(0, np.nan)
        obv = (np.sign(df["close"].diff()) * v).cumsum()
        df["obv"] = obv
        df["volume_zscore_60"] = (v - v.rolling(60).mean()) / v.rolling(60).std().replace(0, np.nan)
        return df

    def add_time_features(self, df: pd.DataFrame) -> pd.DataFrame:
        """Циклическое кодирование времени (sin/cos) + сессионные флаги."""
        idx = df.index
        dow = idx.dayofweek
        hod = idx.hour
        moh = idx.minute
        df["dow_sin"] = np.sin(2 * np.pi * dow / 7)
        df["dow_cos"] = np.cos(2 * np.pi * dow / 7)
        df["hod_sin"] = np.sin(2 * np.pi * hod / 24)
        df["hod_cos"] = np.cos(2 * np.pi * hod / 24)
        df["moh_sin"] = np.sin(2 * np.pi * moh / 60)
        df["moh_cos"] = np.cos(2 * np.pi * moh / 60)
        df["is_market_open"] = ((hod >= 10) & (hod < 23)).astype(int)
        df["is_first_30min"] = ((hod == 10) & (moh < 30)).astype(int)
        df["is_last_30min"] = ((hod == 22) & (moh >= 30)).astype(int)
        df["minutes_to_close"] = pd.Series(23 * 60 - (hod * 60 + moh), index=df.index).clip(lower=0)
        return df

    def add_statistical_features(self, df: pd.DataFrame, window: int = 60) -> pd.DataFrame:
        """Скользящие статистики по окну: mean/std/skew/kurt, z-score, автокорреляции."""
        c = df["close"]
        r = df["return_1"] if "return_1" in df.columns else c.pct_change()
        df["rolling_mean_60"] = c.rolling(window).mean()
        df["rolling_std_60"] = c.rolling(window).std()
        df["rolling_skew_60"] = r.rolling(window).skew()
        df["rolling_kurt_60"] = r.rolling(window).kurt()
        df["zscore_close_60"] = (c - c.rolling(window).mean()) / c.rolling(window).std().replace(0, np.nan)
        df["zscore_volume_60"] = (df["volume"] - df["volume"].rolling(window).mean()) / df["volume"].rolling(window).std().replace(0, np.nan)
        df["autocorr_lag1"] = r.rolling(window).apply(lambda x: x.autocorr(1) if len(x) > 2 else 0, raw=False)
        df["autocorr_lag5"] = r.rolling(window).apply(lambda x: x.autocorr(5) if len(x) > 6 else 0, raw=False)
        return df

    def add_cross_asset_features(self, df: pd.DataFrame, index_df: Optional[pd.DataFrame] = None) -> pd.DataFrame:
        """Кросс-актив признаки (если предоставлен датафрейм индекса)."""
        if index_df is None:
            return df
        idx_close = index_df["close"].reindex(df.index, method="ffill")
        df["rel_strength"] = df["close"] / idx_close.replace(0, np.nan)
        df["rolling_corr_20"] = df["return_1"].rolling(20).corr(idx_close.pct_change().reindex(df.index, method="ffill"))
        beta = (df["return_1"].rolling(60).cov(idx_close.pct_change().reindex(df.index, method="ffill"))
                / idx_close.pct_change().reindex(df.index, method="ffill").rolling(60).var().replace(0, np.nan))
        df["beta_to_index_60"] = beta
        return df

    def add_target(self, df: pd.DataFrame, horizon: int = 10,
                   target_type: str = "return") -> pd.DataFrame:
        """Целевая переменная: future return / direction / ordinal."""
        cfg = self.cfg
        h = horizon
        df["future_return"] = df["close"].shift(-h) / df["close"] - 1
        if target_type == "return":
            df["target"] = df["future_return"]
        elif target_type == "direction":
            df["target"] = np.sign(df["future_return"])
        elif target_type == "ordinal":
            thresholds = [-0.01, -0.003, 0.003, 0.01]
            df["target"] = pd.cut(df["future_return"], bins=[-np.inf] + thresholds + [np.inf],
                                  labels=[0, 1, 2, 3, 4]).astype(float)
        df = df.dropna(subset=["target"])
        return df

    def normalize_features(self, df: pd.DataFrame, window: int = 60) -> pd.DataFrame:
        """Z-score нормализация по скользящему окну; НЕ трогает raw, time, target.

        ИСПРАВЛЕНО: сохраняет сырые OHLCV+ATR в *_raw перед нормализацией.
        """
        # Сохраняем сырые значения для бэктеста
        for col in ["open", "high", "low", "close", "volume", "atr", "vwap"]:
            if col in df.columns:
                df[f"{col}_raw"] = df[col].copy()

        # Нормализуем всё, кроме NON_NORMALIZED и RAW_COLUMNS
        skip = NON_NORMALIZED | RAW_COLUMNS
        cols = [c for c in df.columns if c not in skip and pd.api.types.is_numeric_dtype(df[c])]
        for col in cols:
            m = df[col].rolling(window).mean()
            s = df[col].rolling(window).std().replace(0, np.nan)
            df[col] = ((df[col] - m) / s).clip(-5, 5)
        return df

    def build_all(self, df: pd.DataFrame, index_df: Optional[pd.DataFrame] = None) -> pd.DataFrame:
        """Полный конвейер признаков → нормализация → target."""
        cfg = self.cfg
        df = df.copy()
        df = self.add_technical(df)
        df = self.add_price_features(df)
        df = self.add_volume_features(df)
        df = self.add_time_features(df)
        df = self.add_statistical_features(df, cfg.ZSCORE_WINDOW)
        if index_df is not None:
            df = self.add_cross_asset_features(df, index_df)
        df = self.add_target(df, cfg.FORECAST_HORIZON, cfg.TARGET_TYPE)
        df = self.normalize_features(df, cfg.ZSCORE_WINDOW)
        df = df.dropna()
        logger.info("features: %d строк, %d колонок", len(df), len(df.columns))
        return df

    def feature_columns(self, df: pd.DataFrame) -> list[str]:
        """Список колонок-признаков для моделей (без target, raw, служебных)."""
        skip = NON_NORMALIZED | RAW_COLUMNS | {"target", "future_return"}
        return [c for c in df.columns if c not in skip and pd.api.types.is_numeric_dtype(df[c])]
