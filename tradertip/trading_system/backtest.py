"""Causal single-instrument simulator: close signal -> next open, signed cash ledger.

One position at a time. OHLC ambiguity is resolved stop-first. This is a research
adapter, not a claim that a bar touch guarantees a live fill.
"""
from __future__ import annotations

from dataclasses import dataclass
import math
import numpy as np
import pandas as pd

from validation import continuous_horizons


@dataclass
class Backtester:
    initial_capital: float = 100000.0
    commission: float = 0.0005
    slippage: float = 0.001
    stop_loss_atr: float = 2.0
    take_profit_atr: float = 3.0
    kelly_fraction: float = 0.25
    max_position_pct: float = 0.25
    risk_per_trade: float = 0.0025
    short_borrow_annual: float = 0.18
    allow_short: bool = False
    lot_size: int = 1
    entry_step: pd.Timedelta | None = None

    def run(self, signals: pd.DataFrame, price_data: pd.DataFrame,
            atr_data: pd.Series, max_dd_day: float = 0.03,
            max_trades_day: int = 10) -> dict:
        """Signals and ATR refer to the CLOSE of their indexed bar, never its open."""
        self._validate(signals, price_data, atr_data, max_dd_day, max_trades_day)
        columns = {c: c + "_raw" if c + "_raw" in price_data else c
                   for c in ("open", "high", "low", "close")}
        prices = price_data[[columns[c] for c in columns]].copy()
        prices.columns = list(columns)
        values = prices.to_numpy(dtype=float)
        if not np.isfinite(values).all() or (values <= 0).any():
            raise ValueError("OHLC must be finite and positive")
        if ((prices.high < prices[["open", "close", "low"]].max(axis=1)) |
                (prices.low > prices[["open", "close", "high"]].min(axis=1))).any():
            raise ValueError("invalid OHLC range")
        # Forward fill only: an unknown historical ATR may not borrow a future value.
        delayed_atr = atr_data.astype(float).ffill().shift(1)
        delayed_signals = signals.shift(1)
        if self.entry_step is not None:
            contiguous_open = np.zeros(len(prices), dtype=bool)
            contiguous_open[1:] = continuous_horizons(prices.index, 1, self.entry_step)[:-1]
            # A pending signal expires at a missing interval or Moscow midnight.
            # Existing positions are still checked on every observed price bar.
            delayed_signals.loc[~contiguous_open, "direction"] = 0
        cash, previous_equity = self.initial_capital, self.initial_capital
        day_start, day, halted, entries = cash, None, False, 0
        pos, previous_time = None, None
        curve, trades = {}, []
        for ts, bar in prices.iterrows():
            if day != ts.date():
                day, day_start, halted, entries = ts.date(), previous_equity, False, 0
            if pos is not None and pos["dir"] < 0 and previous_time is not None:
                # Calendar days, including weekends/holidays. Broker tariffs remain
                # an input assumption; no trading-day/365 approximation.
                days = (ts.date() - previous_time.date()).days
                fee = pos["shares"] * pos["last_mark"] * self.short_borrow_annual * days / 365
                cash -= fee
                pos["borrow"] += fee
            open_equity = cash + (self._position_value(pos, bar.open) if pos else 0)
            if max_dd_day > 0 and open_equity <= day_start * (1 - max_dd_day):
                halted = True
            held_at_open = pos is not None
            if pos is not None:
                price, reason = self._check_exit(pos, bar.high, bar.low, bar.open)
                if price is not None:
                    cash = self._close(cash, pos, price, ts, reason, trades)
                    pos = None
            # A position exited inside this bar cannot be reopened at its earlier open.
            if not held_at_open and not halted and entries < max_trades_day:
                sig, atr = delayed_signals.loc[ts], delayed_atr.loc[ts]
                direction = sig.get("direction", 0)
                if pd.notna(direction) and direction != 0 and np.isfinite(atr) and atr > 0:
                    direction = int(direction)
                    if direction > 0 or self.allow_short:
                        entry = bar.open * (1 + direction * self.slippage)
                        size = self._position_size(cash, float(sig["confidence"]), atr,
                                                   float(sig.get("position_size_hint", 1)))
                        size = min(size, cash * self.risk_per_trade * entry / (self.stop_loss_atr * atr),
                                   cash / (1 + self.commission))
                        shares = math.floor(size / entry / self.lot_size) * self.lot_size
                        if shares > 0 and entry - direction * self.stop_loss_atr * atr > 0 and entry + direction * self.take_profit_atr * atr > 0:
                            fee = shares * entry * self.commission
                            cash -= direction * shares * entry + fee
                            pos = {"dir": direction, "entry": entry, "shares": shares,
                                   "stop": entry - direction * self.stop_loss_atr * atr,
                                   "take": entry + direction * self.take_profit_atr * atr,
                                   "fee_in": fee, "borrow": 0., "time_in": ts, "last_mark": bar.close}
                            entries += 1
                            price, reason = self._check_exit(pos, bar.high, bar.low, bar.open)
                            if price is not None:
                                cash = self._close(cash, pos, price, ts, reason, trades)
                                pos = None
            equity = cash + (self._position_value(pos, bar.close) if pos else 0)
            if max_dd_day > 0 and equity <= day_start * (1 - max_dd_day):
                halted = True
            curve[ts] = equity  # Include halted/empty bars in risk and return statistics.
            if pos:
                pos["last_mark"] = bar.close
            previous_equity, previous_time = equity, ts
        if pos is not None:
            ts = prices.index[-1]
            cash = self._close(cash, pos, prices.close.iloc[-1], ts, "end_of_sample", trades)
            curve[ts] = cash
        equity = pd.Series(curve, dtype=float)
        equity.attrs["initial_capital"] = self.initial_capital
        return {"equity_curve": equity, "trades": pd.DataFrame(trades),
                "initial_capital": self.initial_capital, "final_capital": cash,
                "assumptions": {"execution": "next_contiguous_open" if self.entry_step is not None else "next_open",
                                "ambiguity": "stop_first",
                                "commission": self.commission, "slippage": self.slippage,
                                "short_borrow_annual": self.short_borrow_annual, "lot_size": self.lot_size}}

    def _validate(self, signals, prices, atr, max_dd, max_trades):
        idx = prices.index
        if not isinstance(idx, pd.DatetimeIndex) or not idx.is_unique or not idx.is_monotonic_increasing:
            raise ValueError("prices require a unique, increasing DatetimeIndex")
        if not signals.index.equals(idx) or not atr.index.equals(idx):
            raise ValueError("signal, price and ATR indices must match exactly")
        for field in ("direction", "confidence"):
            if field not in signals or not np.isfinite(signals[field].to_numpy(dtype=float)).all():
                raise ValueError(f"invalid signal {field}")
        if not signals.direction.isin([-1, 0, 1]).all() or not signals.confidence.between(0, 1).all():
            raise ValueError("invalid signal direction/confidence")
        if "position_size_hint" in signals:
            x = signals.position_size_hint
            if not np.isfinite(x).all() or not x.between(0, 1).all():
                raise ValueError("invalid position_size_hint")
        for key, value in vars(self).items():
            if isinstance(value, (float, int)) and not math.isfinite(value):
                raise ValueError(f"invalid {key}")
        if self.initial_capital <= 0 or self.stop_loss_atr <= 0 or self.take_profit_atr <= 0:
            raise ValueError("capital and ATR multiples must be positive")
        if not 0 <= self.commission < 1 or not 0 <= self.slippage < 1 or self.short_borrow_annual < 0:
            raise ValueError("invalid costs")
        if not 0 < self.risk_per_trade <= 1 or not 0 < self.max_position_pct <= 1:
            raise ValueError("invalid risk limits")
        if not 0 <= self.kelly_fraction <= 1 or self.lot_size < 1 or int(self.lot_size) != self.lot_size:
            raise ValueError("invalid sizing")
        if not 0 <= max_dd < 1 or not math.isfinite(max_trades) or max_trades < 0 or int(max_trades) != max_trades:
            raise ValueError("invalid daily limits")

    @staticmethod
    def _check_exit(pos, high, low, open_price=None):
        stop, take, direction = pos["stop"], pos["take"], pos["dir"]
        if open_price is not None:
            if (direction > 0 and open_price <= stop) or (direction < 0 and open_price >= stop):
                return open_price, "stop_gap"
            if (direction > 0 and open_price >= take) or (direction < 0 and open_price <= take):
                return open_price, "take_gap"
        if (direction > 0 and low <= stop) or (direction < 0 and high >= stop):
            return stop, "stop"
        if (direction > 0 and high >= take) or (direction < 0 and low <= take):
            return take, "take"
        return None, None

    @staticmethod
    def _position_value(pos, price):
        return pos["dir"] * pos["shares"] * price

    def _close(self, cash, pos, price, ts, reason, trades):
        fill = price * (1 - pos["dir"] * self.slippage)
        fee = pos["shares"] * fill * self.commission
        pnl = pos["dir"] * pos["shares"] * (fill - pos["entry"]) - pos["fee_in"] - fee - pos["borrow"]
        cash += pos["dir"] * pos["shares"] * fill - fee
        trades.append({"time_in": pos["time_in"], "time_out": ts, "dir": pos["dir"],
                       "entry": pos["entry"], "exit": fill, "shares": pos["shares"],
                       "commission": pos["fee_in"] + fee, "borrow": pos["borrow"],
                       "pnl": pnl, "reason": reason})
        return cash

    def _position_size(self, capital, confidence, atr, size_multiplier):
        p = float(np.clip(confidence, 0, 1))
        b = self.take_profit_atr / self.stop_loss_atr
        fraction = max((p * b - (1 - p)) / b, 0) * self.kelly_fraction
        return min(capital * fraction * size_multiplier, capital * self.max_position_pct)
