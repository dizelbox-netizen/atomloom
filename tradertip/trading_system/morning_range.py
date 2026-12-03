"""Read and apply a frozen calibration for the beginning of the TQBR morning phase."""

from datetime import date
import hashlib
import json
import math
import re

import numpy as np
import pandas as pd

from publication import ARCHIVE_TICKER, M15, MSK, _timestamp


MORNING_METHOD = "morning_rolling"
MORNING_START = 7 * 60
MORNING_SLOTS = {7 * 60 + 30, 8 * 60, 8 * 60 + 30}


def valid_bounds(bounds):
    return len(bounds) == 2 and all(math.isfinite(v) for v in bounds) and bounds[0] <= 0 <= bounds[1]


class MorningRange:
    def __init__(self, raw):
        artifact = json.loads(raw)
        self.registered = _timestamp(artifact["registeredAt"])
        self.history_before = _timestamp(artifact["historyBefore"])
        if (artifact["schema"] != "ai2-morning-range-v1"
                or artifact["scope"] != "prospective_chart_evaluation"
                or artifact["executionAuthorized"] is not False
                or self.history_before >= self.registered
                or not re.fullmatch(r"[a-f0-9]{64}", artifact["replaySHA256"])):
            raise ValueError("invalid morning range calibration")
        self.identity = hashlib.sha256(raw).hexdigest()
        self.slots = {}
        cutoff = self.history_before.tz_convert(MSK).date()
        for key, slot in artifact["slots"].items():
            minute = int(key)
            sessions = [date.fromisoformat(value) for value in slot["calibrationSessions"]]
            if (minute not in MORNING_SLOTS or str(minute) != key
                    or type(slot["calibrationWindows"]) is not int or slot["calibrationWindows"] < 200
                    or len(sessions) != 20 or sessions != sorted(set(sessions)) or sessions[-1] >= cutoff):
                raise ValueError("invalid morning range time or calibration coverage")
            models = slot["tickers"]
            if not models or any(not ARCHIVE_TICKER.fullmatch(ticker) or not math.isfinite(model["medianVolatility"])
                                 or model["medianVolatility"] <= 0 or not valid_bounds(model["rolling"])
                                 or not valid_bounds(model["static"]) for ticker, model in models.items()):
                raise ValueError("invalid morning range model")
            self.slots[minute] = models
        if not self.slots:
            raise ValueError("morning range has no calibrated times")
        self.tickers = frozenset(ticker for models in self.slots.values() for ticker in models)

    def observation(self, ticker, closed, origin, at, calendar):
        local = origin.tz_convert(MSK)
        slot = local.hour * 60 + local.minute
        model = self.slots.get(slot, {}).get(ticker)
        if model is None or origin <= self.registered or at >= origin + pd.Timedelta(minutes=10):
            return None
        start = local.normalize() + pd.Timedelta(minutes=MORNING_START)
        phases = (calendar or {}).get("phases")
        phase = phases.get(ticker) if isinstance(phases, dict) else None
        try:
            phase_start = _timestamp(phase["from"])
        except (KeyError, TypeError, ValueError):
            return None
        if phase_start != start:
            return None
        rows = closed.reindex(pd.date_range(start.tz_convert(origin.tz), origin, freq=M15, inclusive="left"))
        if not rows.volume.gt(0).all():
            return None
        spreads = np.log(rows.high / rows.low)
        volatility = float(np.sqrt(np.mean(spreads * spreads)))
        scale = math.sqrt(float(np.clip(volatility / model["medianVolatility"], 0.5, 2.0)))
        anchor = float(rows.close.iloc[-1])
        bands = {name: [anchor * math.exp(scale * bound / 10000) for bound in model[key]]
                 for name, key in (("scaled", "rolling"), ("fixed", "static"))}
        if not all(math.isfinite(price) and price > 0 for band in bands.values() for price in band):
            return None
        return {"candidateSHA256": self.identity, "rangeMethod": MORNING_METHOD, "anchor": anchor,
                "calibrationBefore": self.history_before.isoformat(),
                "center": anchor, "volatility": volatility, **bands}
