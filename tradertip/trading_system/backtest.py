"""Бэктест-движок с учётом реальности: комиссии, проскальзывание, ATR-стопы/тейки,
задержка исполнения 1 бар (сигнал на закрытии — вход на следующем открытии)."""
from __future__ import annotations

import logging
from dataclasses import dataclass, field
from typing import Optional

import numpy as np
import pandas as pd

logger = logging.getLogger("ai2.backtest")


@dataclass
class Backtester:
    """Симулятор торговли по сигналам мета-модели.

    Args:
        initial_capital: стартовый капитал.
        commission: комиссия за сделку (доля).
        slippage: проскальзывание (доля цены).
        stop_loss_atr: множитель ATR для стоп-лосса.
        take_profit_atr: множитель ATR для тейк-профита.
        kelly_fraction: доля Kelly в размере позиции.
        max_position_pct: максимум капитала на позицию.
    """

    initial_capital: float = 100000.0
    commission: float = 0.0005
    slippage: float = 0.001
    stop_loss_atr: float = 2.0
    take_profit_atr: float = 3.0
    kelly_fraction: float = 0.25
    max_position_pct: float = 0.25

    def run(self, signals: pd.DataFrame, price_data: pd.DataFrame,
            atr_data: pd.Series, max_dd_day: float = 0.03,
            max_trades_day: int = 10) -> dict:
        """Прогон сигналов по истории.

        Args:
            signals: индекс-время; колонки direction, confidence, position_size_hint.
            price_data: OHLCV-DataFrame с тем же индексом.
            atr_data: серия ATR.
        Returns:
            {"equity_curve": pd.Series, "trades": pd.DataFrame, "metrics": dict}
        """
        cash = self.initial_capital
        equity_curve: dict = {}
        trades: list[dict] = []
        pos: Optional[dict] = None
        day_start_equity = cash
        trades_today = 0
        cur_day = None

        for ts, row in price_data.iterrows():
            if cur_day != ts.date():
                cur_day = ts.date()
                day_start_equity = cash + (pos["shares"] * pos["entry"] if pos else 0)
                trades_today = 0
            price = float(row["close"])
            o, h, l = float(row["open"]), float(row["high"]), float(row["low"])
            atr = float(atr_data.get(ts, np.nan))

            # 1) Ведение открытой позиции: стоп/тейк по HIGH/LOW бара.
            if pos is not None and not np.isnan(atr):
                exit_price, reason = None, None
                if pos["dir"] > 0:
                    if l <= pos["stop"]:
                        exit_price, reason = pos["stop"], "stop"
                    elif h >= pos["take"]:
                        exit_price, reason = pos["take"], "take"
                else:
                    if h >= pos["stop"]:
                        exit_price, reason = pos["stop"], "stop"
                    elif l <= pos["take"]:
                        exit_price, reason = pos["take"], "take"
                if exit_price is not None:
                    cash = self._close(cash, pos, exit_price, ts, reason, trades)
                    pos = None

            # 2) Новый сигнал: вход на ТЕКУЩЕМ открытии (сигнал прошлого закрытия, задержка 1 бар).
            sig = signals.loc[ts] if ts in signals.index else None
            if sig is not None and pos is None and int(sig["direction"]) != 0:
                if trades_today >= max_trades_day:
                    logger.debug("лимит сделок на день исчерпан: %s", ts)
                elif not np.isnan(atr) and atr > 0:
                    dirn = int(sig["direction"])
                    entry = o * (1 + dirn * self.slippage)
                    size = self._position_size(cash, float(sig["confidence"]), atr,
                                               float(sig.get("position_size_hint", 1.0)))
                    if size > 0:
                        shares = size / entry
                        fee = shares * entry * self.commission
                        cash -= shares * entry + fee
                        pos = {"dir": dirn, "entry": entry, "shares": shares,
                               "stop": entry - dirn * self.stop_loss_atr * atr,
                               "take": entry + dirn * self.take_profit_atr * atr,
                               "fee_in": fee, "time_in": ts}
                        trades_today += 1

            equity_curve[ts] = cash + (pos["shares"] * price if pos else 0.0)

        # Принудительное закрытие в конце данных по последней цене.
        if pos is not None:
            ts = price_data.index[-1]
            cash = self._close(cash, pos, float(price_data["close"].iloc[-1]), ts, "eod", trades)
            equity_curve[ts] = cash
        eq = pd.Series(equity_curve).sort_index()
        logger.info("бэктест: %d сделок, финальный капитал %.2f", len(trades), cash)
        return {"equity_curve": eq, "trades": pd.DataFrame(trades)}

    def _close(self, cash: float, pos: dict, price: float, ts, reason: str,
               trades: list) -> float:
        """Закрытие позиции с комиссией/проскальзыванием; запись в журнал сделок."""
        slip = 1 - pos["dir"] * self.slippage
        gross = pos["shares"] * price * slip
        fee = gross * self.commission
        pnl = gross - fee - pos["shares"] * pos["entry"] - pos["fee_in"]
        cash += gross - fee
        trades.append({"time_in": pos["time_in"], "time_out": ts, "dir": pos["dir"],
                       "entry": pos["entry"], "exit": price, "shares": pos["shares"],
                       "pnl": pnl, "reason": reason})
        return cash

    def _position_size(self, capital: float, confidence: float, atr: float,
                       size_multiplier: float) -> float:
        """Fractional Kelly: f = (p·b − q)/b, ограничение MAX_POSITION_PCT и мультипликатором."""
        p = float(np.clip(confidence, 0.01, 0.99))
        q = 1 - p
        # b (win/loss ratio) ≈ отношение тейка к стопу по ATR.
        b = self.take_profit_atr / max(self.stop_loss_atr, 1e-9)
        f = max(p * b - q, 0.0) / b
        size = capital * f * self.kelly_fraction * float(np.clip(size_multiplier, 0.0, 1.0))
        return float(min(size, self.max_position_pct * capital))
