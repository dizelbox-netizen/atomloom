"""Frozen M15 range candidate for the separate Sandbox research journal."""
import hashlib
import json
import math

import numpy as np

from data_loader import SANDBOX_ISS_M15_CONTRACT
from prospective_range import Unavailable, valid_band
from publication import ARCHIVE_TICKER, M15, MSK, _timestamp
from validation import continuous_horizons


class EveningRange:
    transfer = None

    def __init__(self, raw):
        plan = json.loads(raw)
        self.registered, self.first, self.end, evaluated = (
            _timestamp(plan[key]) for key in ("registeredAt", "earliestOrigin", "endExclusive", "evaluationBefore")
        )
        self.fixed = {ticker: row["fixed"] for ticker, row in plan["tickers"].items()}
        self.coefficients = {ticker: row["scaled"] for ticker, row in plan["tickers"].items()}
        interval = plan["interval"]
        if (plan["schema"] != "tradertip-ai2-m15-evening-prospective-v1"
                or plan["scope"] != "prospective_chart_evaluation" or plan["executionAuthorized"] is not False
                or not evaluated < self.registered < self.first < self.end
                or plan["horizonMinutes"] != 15 or plan["originFromMSK"] != "21:00"
                or plan["targetThroughMSK"] != "23:45"
                or (interval["halfLife"], interval["minScale"], interval["minVolatilityObservations"]) != (30, .0005, 20)
                or not self.coefficients
                or not all(ARCHIVE_TICKER.fullmatch(ticker) and row["calibrationWindows"] >= 40
                           and valid_band(self.fixed[ticker]) and valid_band(self.coefficients[ticker])
                           for ticker, row in plan["tickers"].items())):
            raise ValueError("evening range differs from its frozen contract")
        self.identity = hashlib.sha256(raw).hexdigest()

    def active(self, at):
        at = at.tz_convert(MSK)
        return self.first <= at < self.end and "21:00" <= at.strftime("%H:%M") < "23:45"

    def observation(self, ticker, frame, at, *, calendar):
        if frame.attrs.get("source_contract") != SANDBOX_ISS_M15_CONTRACT:
            raise Unavailable("unconfirmed_m15_input")
        closed = frame.loc[frame.index + M15 <= at]
        if closed.empty:
            raise Unavailable("no_closed_candle")
        origin = (closed.index[-1] + M15).tz_convert(MSK)
        target = origin + M15
        if not self.active(origin) or target >= self.end:
            raise Unavailable("outside_evening_range_window")
        if target <= at:
            raise Unavailable("closed_candle_too_old")
        if closed.volume.iloc[-1] <= 0:
            raise Unavailable("unconfirmed_m15_input")
        index = closed.index.tz_convert(MSK)
        closes = index + M15
        consecutive = continuous_horizons(index, 1, M15) & continuous_horizons(closes, 1, M15)
        consecutive = np.roll(consecutive, 1)
        consecutive[0] = False
        prices = closed.close
        changes = np.log(prices / prices.shift(1)).where(consecutive)
        scale = float(changes.pow(2).ewm(halflife=30, ignore_na=True, min_periods=20).mean()
                      .pow(.5).clip(lower=.0005).iloc[-1])
        if not math.isfinite(scale):
            raise Unavailable("insufficient_volatility_history")
        anchor = float(prices.iloc[-1])

        def bounds(band, multiplier):
            return [anchor * math.exp(edge * multiplier) for edge in band]

        fixed, scaled = bounds(self.fixed[ticker], 1), bounds(self.coefficients[ticker], scale)
        if any(not math.isfinite(price) or price <= 0 for price in (*fixed, *scaled)):
            raise Unavailable("invalid_price_range")
        return {
            "schema": "ai2-sandbox-range-observation-v1", "candidateSHA256": self.identity,
            "ticker": ticker, "scope": "research_only", "rangeMethod": "evening_m15",
            "sourceBar": (origin - M15).isoformat(), "sourceBodySHA256": frame.attrs["body_sha256"],
            "asOf": origin.isoformat(), "targetAt": target.isoformat(), "anchor": anchor, "center": anchor,
            "scaled": scaled, "fixed": fixed, "volatility": scale,
        }
