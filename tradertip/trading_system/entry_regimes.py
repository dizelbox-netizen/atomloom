"""Historical no-buy regimes, fitted only on the training partition.

Fixed, interpretable buckets; no threshold search over the test period. Labels
measure a hypothetical next-open long held h bars, after round-trip costs.
They are a veto hypothesis, not a claim about the strategy's eventual stop exit.
"""
from __future__ import annotations

import math
import numpy as np
import pandas as pd
from validation import continuous_horizons


class EntryRegimeFilter:
    VERSION = "entry-regimes-v1"

    def __init__(self, horizon=10, commission=.0005, slippage=.001, min_samples=30, bar_step=None):
        if horizon < 1 or min_samples < 2:
            raise ValueError("invalid horizon/sample count")
        self.horizon = horizon
        self.cost = 2 * (commission + slippage)
        self.min_samples = min_samples
        self.bar_step = bar_step
        self.vol_threshold = None
        self.stats = {}
        self.trained_until = None

    @staticmethod
    def raw(frame):
        out = pd.DataFrame(index=frame.index)
        for c in ("open", "high", "low", "close", "volume"):
            out[c] = frame[c + "_raw"] if c + "_raw" in frame else frame[c]
        if not out.index.is_unique or not out.index.is_monotonic_increasing:
            raise ValueError("unordered/duplicate regime history")
        return out

    def states(self, frame):
        d = self.raw(frame)
        volatility = d.close.pct_change().rolling(20).std()
        trend = d.close / d.close.rolling(50).mean() - 1
        # The denominator excludes the current volume. All values are known at close.
        liquidity = d.volume / d.volume.shift(1).rolling(20).mean().replace(0, np.nan)
        ready = trend.notna() & volatility.notna() & liquidity.notna()
        result = pd.Series("unknown", index=d.index, dtype=object)
        if self.vol_threshold is None:
            return result
        result.loc[ready] = (
            np.where(trend[ready] < 0, "down", "up") + pd.Series("/", index=d.index[ready])
            + np.where(volatility[ready] > self.vol_threshold, "high_vol", "normal_vol")
            + "/" + np.where(liquidity[ready] < .7, "thin", "liquid"))
        return result

    def fit(self, train):
        d = self.raw(train)
        self.stats = {}
        self.trained_until = d.index[-1] if len(d) else None
        vol = d.close.pct_change().rolling(20).std().dropna()
        self.vol_threshold = float(vol.quantile(.8)) if len(vol) else None
        states = self.states(d)
        net = d.close.shift(-self.horizon) / d.open.shift(-1) - 1 - self.cost
        if self.bar_step is not None:
            net = net.where(continuous_horizons(d.index, self.horizon, self.bar_step))
        # Nonoverlapping horizon labels. Do not count hundreds of overlapping
        # bars as hundreds of independent observations.
        sample = pd.DataFrame({"state": states, "net": net}).iloc[::self.horizon]
        sample = sample[(sample.state != "unknown") & np.isfinite(sample.net)]
        for name, group in sample.groupby("state"):
            n = len(group)
            mean = float(group.net.mean())
            # Conservative descriptive interval; dependence across regimes and
            # multiple tests still require portfolio OOS confirmation.
            half = 2.576 * float(group.net.std(ddof=1)) / math.sqrt(n) if n > 1 else None
            self.stats[name] = {"samples": n, "mean_net": mean,
                                "upper_99": mean + half if half is not None else None}
        return self

    def evaluate(self, history):
        states = self.states(history)
        observed = {state: stat["upper_99"] for state, stat in self.stats.items()
                    if state != "unknown" and stat and stat["samples"] >= self.min_samples}
        insufficient = ~states.isin(observed.keys())
        negative = states.isin([state for state, upper in observed.items() if upper is not None and upper <= 0])
        reasons = np.select(
            [insufficient, negative],
            ["insufficient independent historical observations", "historically negative long return after costs"],
            default="")
        return pd.DataFrame({"no_buy": insufficient | negative, "reason": reasons, "regime": states})

    @staticmethod
    def apply(signals, decisions):
        if not signals.index.equals(decisions.index):
            raise ValueError("regime and signal timestamps must match")
        result = signals.copy()
        blocked = (result.direction > 0) & decisions.no_buy
        result.loc[blocked, "direction"] = 0
        result.loc[blocked, "position_size_hint"] = 0.
        return result

    @staticmethod
    def periods(decisions):
        """Compress causal historical decisions; the boundary is signal-close time."""
        periods, current = [], None
        for ts, row in decisions.iterrows():
            if not row.no_buy:
                current = None
                continue
            if current is None or current["reason"] != row.reason or current["regime"] != row.regime:
                current = {"from": ts.isoformat(), "through": ts.isoformat(),
                           "reason": row.reason, "regime": row.regime,
                           "effective": "next_bar_open"}
                periods.append(current)
            current["through"] = ts.isoformat()
        return periods
