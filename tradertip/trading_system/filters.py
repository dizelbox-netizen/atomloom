"""Фильтры и риск-менеджмент перед исполнением сигнала."""
from __future__ import annotations

import logging
from datetime import datetime
from typing import Optional

import numpy as np
import pandas as pd

logger = logging.getLogger("ai2.filters")


class FilterManager:
    """Сбор и применение всех фильтров перед исполнением."""

    def regime_filter(self, df: pd.DataFrame, adx_threshold: int = 20) -> bool:
        """True — рынок в тренде (ADX последнего бара > threshold); False — боковик."""
        if "adx" not in df.columns or len(df) == 0:
            return True
        return bool(df["adx"].iloc[-1] > adx_threshold)

    def volatility_filter(self, df: pd.DataFrame, atr_mult: float = 2.5,
                          long_window: int = 96) -> tuple[bool, float]:
        """(allow, size_multiplier): ATR выше atr_mult×долгосрочного среднего — блок или ×0.5."""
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
        """True — текущий объём ≥ ratio × средний за 20 (иначе низкая ликвидность)."""
        if "volume" not in df.columns or len(df) < 21:
            return True
        avg = df["volume"].iloc[-21:-1].mean()
        return bool(avg <= 0 or df["volume"].iloc[-1] >= ratio * avg)

    def calendar_filter(self, timestamp: datetime, events: Optional[dict] = None) -> bool:
        """True — торговать можно (не выходной; вне ±30 мин от событий, если заданы)."""
        if timestamp.weekday() >= 5:
            return False
        if events:
            for ev, _name in events.items():
                delta = abs((timestamp - ev).total_seconds())
                if delta <= 30 * 60:
                    return False
        return True

    def drawdown_filter(self, equity_day_start: float, equity_now: float,
                        max_dd: float = 0.03) -> bool:
        """True — дневная просадка меньше max_dd; False — стоп на день."""
        if equity_day_start <= 0:
            return True
        dd = (equity_day_start - equity_now) / equity_day_start
        return dd < max_dd

    def max_trades_filter(self, trades_today: int, max_trades: int = 10) -> bool:
        """True — лимит сделок за день не исчерпан."""
        return trades_today < max_trades

    def correlation_filter(self, stock_return: float, index_return: float,
                           corr: float = 0.7) -> bool:
        """True — сигнал не противоречит индексу при высокой корреляции (упрощ. по знаку)."""
        if abs(corr) < 0.7:
            return True
        return np.sign(stock_return) == np.sign(index_return)

    def apply_all(self, df: pd.DataFrame, equity: float, equity_day_start: float,
                  trades_today: int, cfg, now: Optional[datetime] = None) -> dict:
        """Все фильтры разом; возвращает вердикт с причинами.

        Returns:
            {"allow_trade": bool, "size_multiplier": float,
             "reasons_blocked": list[str], "filters_passed": list[str]}
        """
        reasons: list[str] = []
        passed: list[str] = []
        mult = 1.0
        if not self.regime_filter(df, cfg.ADX_THRESHOLD):
            reasons.append(f"боковик (ADX ≤ {cfg.ADX_THRESHOLD})")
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
            reasons.append("дневная просадка ≥ лимита")
        else:
            passed.append("drawdown")
        if not self.max_trades_filter(trades_today, cfg.MAX_TRADES_PER_DAY):
            reasons.append("лимит сделок на день")
        else:
            passed.append("max_trades")
        allow = not reasons
        return {"allow_trade": allow, "size_multiplier": mult,
                "reasons_blocked": reasons, "filters_passed": passed}
