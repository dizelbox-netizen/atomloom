"""Фильтры и риск-менеджмент перед исполнением сигнала.

ИСПРАВЛЕНО:
1. apply_all_per_bar() — фильтры на каждый бар (DataFrame), а не один dict на всё окно.
2. Жёсткий/мягкий режим: волатильность уменьшает размер, а не блокирует в мягком режиме.
3. Старый apply_all() сохранён для совместимости.
"""
from __future__ import annotations

import logging
from datetime import datetime
from typing import Optional

import numpy as np
import pandas as pd

logger = logging.getLogger("ai2.filters")


class FilterManager:
    """Сбор и применение всех фильтров перед исполнением."""

    def apply_all_per_bar(self, df: pd.DataFrame, cfg,
                          now: Optional[datetime] = None) -> pd.DataFrame:
        """Per-bar фильтры: возвращает DataFrame с вердиктом на каждый бар.

        Returns:
            DataFrame: колонки allow_trade (bool), size_multiplier (float).
        """
        df = self.raw_units(df)
        n = len(df)
        result = pd.DataFrame(index=df.index)

        # --- Regime filter: ADX на каждом баре ---
        if "adx" in df.columns:
            result["allow_trade"] = df["adx"] > cfg.ADX_THRESHOLD
        else:
            result["allow_trade"] = True
        result["allow_trade"] = result["allow_trade"].astype(bool)

        # --- Volatility filter: ATR / long-term ATR на каждом баре ---
        size_mult = np.ones(n)
        if "atr" in df.columns and n >= 96:
            base = df["atr"].rolling(96).mean()
            ratio = df["atr"] / base.replace(0, np.nan)
            # Мягкий режим: высокая волатильность → ×0.5 размер
            size_mult = np.where(ratio > cfg.ATR_HIGH_MULT, 0.5,
                                 np.where(ratio > cfg.ATR_HIGH_MULT * 0.8, 0.7, 1.0))
            # Жёсткий режим: блокируем при экстремальной волатильности
            if getattr(cfg, 'HARD_FILTERS', False):
                result.loc[ratio > cfg.ATR_HIGH_MULT, "allow_trade"] = False
        result["size_multiplier"] = size_mult

        # --- Volume filter: на каждом баре ---
        if "volume" in df.columns and n >= 21:
            avg_vol = df["volume"].rolling(20).mean().shift(1)
            vol_ok = df["volume"] >= cfg.VOLUME_RATIO_THRESHOLD * avg_vol
            vol_ok = vol_ok.fillna(True)
            if getattr(cfg, 'HARD_FILTERS', False):
                result["allow_trade"] = result["allow_trade"] & vol_ok
            else:
                result.loc[~vol_ok, "size_multiplier"] *= 0.5

        # The source exchange calendar decides which sessions exist, including
        # MOEX weekend sessions. Never infer a closure from weekday alone.
        if "session_open" in df:
            result["allow_trade"] &= df["session_open"].astype(bool)

        return result

    @staticmethod
    def raw_units(df: pd.DataFrame) -> pd.DataFrame:
        """Risk thresholds are defined in market units, never in feature z-scores."""
        out = df.copy()
        normalized = "close_raw" in out
        for col in ("adx", "atr", "volume"):
            raw = col + "_raw"
            if raw in out:
                out[col] = out[raw]
            elif normalized and col in out:
                raise ValueError(f"missing {raw} for risk filters")
        return out

    # --- Старые методы (для совместимости) ---

    def regime_filter(self, df: pd.DataFrame, adx_threshold: int = 20) -> bool:
        df = self.raw_units(df)
        if "adx" not in df.columns or len(df) == 0:
            return True
        return bool(df["adx"].iloc[-1] > adx_threshold)

    def volatility_filter(self, df: pd.DataFrame, atr_mult: float = 2.5,
                          long_window: int = 96) -> tuple[bool, float]:
        df = self.raw_units(df)
        if "atr" not in df.columns or len(df) < long_window:
            return True, 1.0
        base = df["atr"].iloc[-long_window:].mean()
        cur = df["atr"].iloc[-1]
        if base <= 0:
            return True, 1.0
        ratio = cur / base
        if ratio > atr_mult:
            return False, 0.5
        if ratio > atr_mult * 0.8:
            return True, 0.5
        return True, 1.0

    def volume_filter(self, df: pd.DataFrame, ratio: float = 0.7) -> bool:
        df = self.raw_units(df)
        if "volume" not in df.columns or len(df) < 21:
            return True
        avg = df["volume"].iloc[-21:-1].mean()
        return bool(avg <= 0 or df["volume"].iloc[-1] >= ratio * avg)

    def calendar_filter(self, timestamp: datetime, events: Optional[dict] = None) -> bool:
        if events:
            for ev, _name in events.items():
                delta = abs((timestamp - ev).total_seconds())
                if delta <= 30 * 60:
                    return False
        return True

    def drawdown_filter(self, equity_day_start: float, equity_now: float,
                        max_dd: float = 0.03) -> bool:
        if equity_day_start <= 0:
            return True
        dd = (equity_day_start - equity_now) / equity_day_start
        return dd < max_dd

    def max_trades_filter(self, trades_today: int, max_trades: int = 10) -> bool:
        return trades_today < max_trades

    def apply_all(self, df: pd.DataFrame, equity: float, equity_day_start: float,
                  trades_today: int, cfg, now: Optional[datetime] = None) -> dict:
        """Старый интерфейс: один вердикт на последний бар (для совместимости)."""
        reasons: list[str] = []
        passed: list[str] = []
        mult = 1.0
        if not self.regime_filter(df, cfg.ADX_THRESHOLD):
            reasons.append(f"боковик (ADX <= {cfg.ADX_THRESHOLD})")
        else:
            passed.append("regime")
        ok_vol, m = self.volatility_filter(df, cfg.ATR_HIGH_MULT)
        if not ok_vol:
            reasons.append("волатильность выше нормы")
        else:
            mult *= m
            passed.append("volatility")
        if not self.volume_filter(df, cfg.VOLUME_RATIO_THRESHOLD):
            reasons.append("низкий объём")
        else:
            passed.append("volume")
        now = now or (df.index[-1].to_pydatetime() if len(df) else datetime.now())
        if not self.calendar_filter(now):
            reasons.append("календарь (выходной/событие)")
        else:
            passed.append("calendar")
        if not self.drawdown_filter(equity_day_start, equity, cfg.MAX_DRAWDOWN_DAY_PCT):
            reasons.append("дневная просадка >= лимита")
        else:
            passed.append("drawdown")
        if not self.max_trades_filter(trades_today, cfg.MAX_TRADES_PER_DAY):
            reasons.append("лимит сделок на день")
        else:
            passed.append("max_trades")
        allow = not reasons
        return {"allow_trade": allow, "size_multiplier": mult,
                "reasons_blocked": reasons, "filters_passed": passed}
