"""Генерация признаков: технические, ценовые, объёмные, временные, статистические.

Все признаки строятся ТОЛЬКО из прошлых данных (rolling/shift) — утечек нет;
целевая переменная — только future (shift(-h)). Без ta/talib — чистый pandas.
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
        body = (df["close"] - df["open"]).abs()
        rng = (df["high"] - df["low"]).replace(0, np.nan)
        df["body_size"] = body / c.replace(0, np.nan)
        df["upper_shadow"] = (df["high"] - df[["open", "close"]].max(axis=1)) / rng
        df["lower_shadow"] = (df[["open", "close"]].min(axis=1) - df["low"]) / rng
        df["candle_body_ratio"] = body / rng
        return df

    def add_volume_features(self, df: pd.DataFrame) -> pd.DataFrame:
        """Дельта объёма, средний объём, volume_ratio, OBV, z-score объёма, накопленная дельта."""
        v = df["volume"]
        df["volume_delta"] = v.diff()
        df["volume_ma_20"] = v.rolling(20).mean()
        df["volume_ratio"] = v / df["volume_ma_20"].replace(0, np.nan)
        df["obv"] = (np.sign(df["close"].diff()).fillna(0) * v).cumsum()
        m, s = v.rolling(self.cfg.ZSCORE_WINDOW).mean(), v.rolling(self.cfg.ZSCORE_WINDOW).std()
        df["volume_zscore_60"] = (v - m) / s.replace(0, np.nan)
        df["cumulative_delta"] = (np.sign(df["close"].diff()).fillna(0) * v).rolling(20).sum()
        return df

    def add_time_features(self, df: pd.DataFrame) -> pd.DataFrame:
        """Циклическое sin/cos-кодирование времени + служебные флаги сессии.

        Рабочая сессия Мосбиржи (для флагов): 10:00–18:45 основная, вечер до 23:50.
        minutes_to_close — минуты до 23:50 (конец вечерней сессии).
        """
        idx = df.index
        if idx.tz is None:
            idx = idx.tz_localize("Europe/Moscow")
        else:
            idx = idx.tz_convert("Europe/Moscow")
        dow = idx.dayofweek.astype(float)
        hod = idx.hour.astype(float)
        moh = idx.minute.astype(float)
        df["dow_sin"] = np.sin(2 * np.pi * dow / 7)
        df["dow_cos"] = np.cos(2 * np.pi * dow / 7)
        df["hod_sin"] = np.sin(2 * np.pi * hod / 24)
        df["hod_cos"] = np.cos(2 * np.pi * hod / 24)
        df["moh_sin"] = np.sin(2 * np.pi * moh / 60)
        df["moh_cos"] = np.cos(2 * np.pi * moh / 60)
        minutes = hod * 60 + moh
        df["is_market_open"] = pd.Series((minutes >= 600) & (minutes <= 1430), index=df.index).astype(int)
        df["is_first_30min"] = pd.Series((minutes >= 600) & (minutes < 630), index=df.index).astype(int)
        df["is_last_30min"] = pd.Series((minutes >= 1420) & (minutes < 1430), index=df.index).astype(int)
        df["minutes_to_close"] = pd.Series(1430 - minutes, index=df.index).clip(lower=0)
        return df

    def add_statistical_features(self, df: pd.DataFrame, window: int = 60) -> pd.DataFrame:
        """Скользящие статистики: mean/std/skew/kurtosis, z-score цены, упрощённый Хёрст, автокорреляции."""
        c = df["close"]
        r = np.log(c / c.shift(1))
        df["roll_mean"] = c.rolling(window).mean()
        df["roll_std"] = c.rolling(window).std()
        df["roll_skew"] = r.rolling(window).skew()
        df["roll_kurtosis"] = r.rolling(window).kurt()
        df["zscore_close"] = (c - df["roll_mean"]) / df["roll_std"].replace(0, np.nan)
        df["autocorr_lag1"] = r.rolling(window).apply(lambda x: x.autocorr(1), raw=False)
        df["autocorr_lag5"] = r.rolling(window).apply(lambda x: x.autocorr(5), raw=False)
        # Упрощённый Хёрст по rescaled range на скользящем окне (грубая оценка).
        def hurst(x: np.ndarray) -> float:
            if len(x) < 20 or np.std(x) == 0:
                return 0.5
            lags = range(2, min(20, len(x) // 2))
            tau = [np.std(x[lag:] - x[:-lag]) for lag in lags]
            tau = [t for t in tau if t > 0]
            if len(tau) < 2:
                return 0.5
            return float(np.polyfit(np.log(list(lags)[:len(tau)]), np.log(tau), 1)[0])
        df["hurst"] = r.rolling(window).apply(lambda x: hurst(x.values), raw=False)
        return df

    def add_cross_asset_features(self, df: pd.DataFrame, index_df: Optional[pd.DataFrame] = None) -> pd.DataFrame:
        """Связь с индексом: корреляция 20, бета 60, относительная сила. Без index_df — пропуск."""
        if index_df is None or "close" not in index_df.columns:
            return df
        idx_close = index_df["close"].reindex(df.index, method="ffill")
        ret, idx_ret = df["close"].pct_change(), idx_close.pct_change()
        df["corr_index_20"] = ret.rolling(20).corr(idx_ret)
        cov = ret.rolling(60).cov(idx_ret)
        var = idx_ret.rolling(60).var().replace(0, np.nan)
        df["beta_index_60"] = cov / var
        df["relative_strength"] = df["close"] / idx_close.replace(0, np.nan)
        return df

    def add_target(self, df: pd.DataFrame, horizon: int = 10, target_type: str = "return") -> pd.DataFrame:
        """Целевая переменная из БУДУЩЕГО: return | direction | ordinal.

        future_return = close[t+h]/close[t] - 1. Последние h строк (нет будущего) удаляются.
        """
        future = df["close"].shift(-horizon)
        df["future_return"] = (future / df["close"] - 1)
        if target_type == "return":
            df["target"] = df["future_return"]
        elif target_type == "direction":
            df["target"] = (df["future_return"] > 0).astype(float)
        elif target_type == "ordinal":
            q = df["future_return"].quantile([0.2, 0.4, 0.6, 0.8])
            df["target"] = np.digitize(df["future_return"], q.values)
        else:
            raise ValueError(f"неизвестный target_type: {target_type}")
        return df.iloc[:-horizon]

    def normalize_features(self, df: pd.DataFrame, window: int = 60) -> pd.DataFrame:
        """Z-score нормализация по СКОЛЬЗЯЩЕМУ окну (без утечки: только прошлое), клип [-5, 5].

        Важно: rolling-нормализация не требует fit на train — окно смотрит только назад,
        поэтому walk-forward не нарушается. Time-features и target не трогаем.
        """
        cols = [c for c in df.columns if c not in NON_NORMALIZED]
        for col in cols:
            m = df[col].rolling(window, min_periods=window // 2).mean()
            s = df[col].rolling(window, min_periods=window // 2).std().replace(0, np.nan)
            df[col] = ((df[col] - m) / s).clip(-5, 5)
        return df

    def build_all(self, df: pd.DataFrame, normalize: bool = True) -> pd.DataFrame:
        """Полный конвейер признаков + target. Логирует shape и список колонок."""
        cfg = self.cfg
        df = self.add_technical(df)
        df = self.add_price_features(df)
        df = self.add_volume_features(df)
        df = self.add_time_features(df)
        df = self.add_statistical_features(df, cfg.ZSCORE_WINDOW)
        df = self.add_target(df, cfg.FORECAST_HORIZON, cfg.TARGET_TYPE)
        if normalize:
            df = self.normalize_features(df, cfg.NORM_WINDOW)
        df = df.dropna()
        logger.info("build_all: shape=%s, %d признаков", df.shape, len(df.columns) - 2)
        logger.debug("колонки: %s", list(df.columns))
        return df

    def feature_columns(self, df: pd.DataFrame) -> list[str]:
        """Список колонок-признаков (без target/future_return)."""
        return [c for c in df.columns if c not in ("target", "future_return")]


