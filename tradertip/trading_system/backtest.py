"""Бэктест-движок с учётом реальности: комиссии, проскальзывание, ATR-стопы/тейки,
задержка исполнения 1 бар (сигнал на закрытии — вход на следующем открытии).

ИСПРАВЛЕНО:
1. Cash flow для шортов: вход → cash растёт (продажа), выход → cash падает (выкуп).
2. Использует *_raw цены вместо z-score: close_raw, open_raw, atr_raw.
3. Mark-to-market для шортов: shares * (2*entry - price).
4. ATR заполняется через ffill/bfill — стопы проверяются на каждом баре.
"""
from __future__ import annotations

import logging
from dataclasses import dataclass
from typing import Optional

import numpy as np
import pandas as pd

logger = logging.getLogger("ai2.backtest")


@dataclass
class Backtester:
    """Симулятор торговли по сигналам мета-модели."""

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
            price_data: OHLCV-DataFrame с тем же индексом (с *_raw колонками).
            atr_data: серия ATR (сырые значения, не z-score).
        Returns:
            {"equity_curve": pd.Series, "trades": pd.DataFrame}
        """
        cash = self.initial_capital
        equity_curve: dict = {}
        trades: list[dict] = []
        pos: Optional[dict] = None
        day_start_equity = cash
        trades_today = 0
        cur_day = None

        # Заполняем NaN в ATR
        atr_filled = atr_data.ffill().bfill()

        # Определяем колонки для сырых цен
        close_col = "close_raw" if "close_raw" in price_data.columns else "close"
        open_col = "open_raw" if "open_raw" in price_data.columns else "open"
        high_col = "high_raw" if "high_raw" in price_data.columns else "high"
        low_col = "low_raw" if "low_raw" in price_data.columns else "low"

        for ts, row in price_data.iterrows():
            if cur_day != ts.date():
                cur_day = ts.date()
                if pos is not None:
                    day_start_equity = cash + self._position_value(pos, float(row[close_col]))
                else:
                    day_start_equity = cash
                trades_today = 0

            price = float(row[close_col])
            o = float(row[open_col])
            h = float(row[high_col])
            l = float(row[low_col])
            atr = float(atr_filled.get(ts, atr_filled.iloc[0] if len(atr_filled) > 0 else 1.0))

            # 1) Проверка стоп/тейк для открытой позиции
            if pos is not None:
                exit_price, reason = self._check_exit(pos, h, l)
                if exit_price is not None:
                    cash = self._close(cash, pos, exit_price, ts, reason, trades)
                    pos = None

            # 2) Дневная просадка — стоп на день
            if pos is None and day_start_equity > 0:
                dd = (day_start_equity - cash) / day_start_equity
                if dd >= max_dd_day:
                    continue

            # 3) Новый сигнал: вход на открытии текущего бара
            sig = signals.loc[ts] if ts in signals.index else None
            if sig is not None and pos is None and int(sig["direction"]) != 0:
                if trades_today >= max_trades_day:
                    continue
                if atr > 0:
                    dirn = int(sig["direction"])
                    entry = o * (1 + dirn * self.slippage)
                    size = self._position_size(cash, float(sig["confidence"]), atr,
                                               float(sig.get("position_size_hint", 1.0)))
                    if size > 0:
                        shares = size / entry
                        fee = shares * entry * self.commission
                        if dirn > 0:  # long: покупка — cash уменьшается
                            cash -= shares * entry + fee
                        else:  # short: продажа — cash увеличивается
                            cash += shares * entry - fee
                        pos = {"dir": dirn, "entry": entry, "shares": shares,
                               "stop": entry - dirn * self.stop_loss_atr * atr,
                               "take": entry + dirn * self.take_profit_atr * atr,
                               "fee_in": fee, "time_in": ts}
                        trades_today += 1

            equity_curve[ts] = cash + (self._position_value(pos, price) if pos else 0.0)

        # Принудительное закрытие в конце данных
        if pos is not None:
            ts = price_data.index[-1]
            cash = self._close(cash, pos, float(price_data[close_col].iloc[-1]), ts, "eod", trades)
            equity_curve[ts] = cash

        eq = pd.Series(equity_curve).sort_index()
        logger.info("бэктест: %d сделок, финальный капитал %.2f", len(trades), cash)
        return {"equity_curve": eq, "trades": pd.DataFrame(trades)}

    @staticmethod
    def _check_exit(pos: dict, high: float, low: float) -> tuple[Optional[float], Optional[str]]:
        """Проверка достижения стопа или тейка по high/low бара."""
        if pos["dir"] > 0:  # long: стоп снизу, тейк сверху
            if low <= pos["stop"]:
                return pos["stop"], "stop"
            if high >= pos["take"]:
                return pos["take"], "take"
        else:  # short: стоп сверху, тейк снизу
            if high >= pos["stop"]:
                return pos["stop"], "stop"
            if low <= pos["take"]:
                return pos["take"], "take"
        return None, None

    @staticmethod
    def _position_value(pos: dict, price: float) -> float:
        """Mark-to-market стоимость позиции (для equity curve)."""
        if pos["dir"] > 0:  # long
            return pos["shares"] * price
        else:  # short: стоимость = shares * (2*entry - price)
            return pos["shares"] * (2 * pos["entry"] - price)

    def _close(self, cash: float, pos: dict, price: float, ts, reason: str,
               trades: list) -> float:
        """Закрытие позиции с комиссией/проскальзыванием; запись в журнал."""
        if pos["dir"] > 0:  # long: продаём
            slip_price = price * (1 - self.slippage)
            gross = pos["shares"] * slip_price
            fee = gross * self.commission
            pnl = gross - fee - pos["shares"] * pos["entry"] - pos["fee_in"]
            cash += gross - fee
        else:  # short: выкупаем
            slip_price = price * (1 + self.slippage)
            cost = pos["shares"] * slip_price
            fee = cost * self.commission
            pnl = pos["shares"] * pos["entry"] - cost - fee - pos["fee_in"]
            cash -= cost + fee
        trades.append({"time_in": pos["time_in"], "time_out": ts, "dir": pos["dir"],
                       "entry": pos["entry"], "exit": price, "shares": pos["shares"],
                       "pnl": pnl, "reason": reason})
        return cash

    def _position_size(self, capital: float, confidence: float, atr: float,
                       size_multiplier: float) -> float:
        """Fractional Kelly: f = (p*b - q)/b, ограничение MAX_POSITION_PCT."""
        p = float(np.clip(confidence, 0.01, 0.99))
        q = 1.0 - p
        b = max(self.take_profit_atr / self.stop_loss_atr, 0.1)
        f = max((p * b - q) / b, 0.0) * self.kelly_fraction
        size = capital * f * size_multiplier
        return min(size, capital * self.max_position_pct)
