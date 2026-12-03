"""Record the frozen Sandbox price range before its matching candles close."""

from collections import Counter
import hashlib
import json
import math
from pathlib import Path
import re

import lightgbm as lgb
import numpy as np
import pandas as pd

from data_loader import DataLoader, SANDBOX_ISS_M15_CONTRACT
from morning_range import MorningRange
from publication import ARCHIVE_TICKER, M15, MSK, _timestamp, _write_json, publication_lock
from validation import continuous_horizons


FEATURES = ("return1", "return2", "return6", "candle", "range", "volatility", "minuteSin", "minuteCos")
HORIZON = 2 * M15
MIN_RETURNS = 400
RANGE_LAG = 6
POOLED_FLAT = "pooled_flat"


def digest(raw):
    return hashlib.sha256(raw).hexdigest()


class Unavailable(ValueError):
    pass


def latest_features(frame):
    close = frame.close
    index = frame.index
    consecutive = continuous_horizons(index, 1, M15)
    returns = (close / close.shift(1) - 1).where(np.roll(consecutive, 1))
    if returns.count() < MIN_RETURNS:
        raise Unavailable("insufficient_volatility_history")
    if not continuous_horizons(index, RANGE_LAG, M15)[-RANGE_LAG - 1]:
        raise Unavailable("input_has_gap")
    volatility = float(returns.ewm(span=60, min_periods=20, adjust=False).std().clip(lower=.0005).iloc[-1])
    if not math.isfinite(volatility):
        raise Unavailable("invalid_volatility")
    candle = frame.iloc[-1]
    raw = [candle.close / close.iloc[-lag - 1] - 1 for lag in (1, 2, RANGE_LAG)]
    raw.extend((candle.close / candle.open - 1, candle.high / candle.low - 1))
    local = index[-1].tz_convert(MSK)
    angle = (local.hour * 60 + local.minute) * (2 * np.pi / 1440)
    return [[*np.clip(np.array(raw) / volatility, -8, 8), volatility, np.sin(angle), np.cos(angle)]]


def valid_band(band):
    return len(band) == 2 and all(math.isfinite(v) for v in band) and band[0] <= 0 <= band[1]


def read_calendar_snapshot(raw):
    try:
        snapshot = json.loads(raw)
    except ValueError:
        return {}
    return snapshot if isinstance(snapshot, dict) else {}


def verify_calendar_evidence(evidence, source, target, published):
    try:
        captured, expires, start, stop = (
            _timestamp(evidence[key]) for key in ("capturedAt", "validUntil", "from", "until")
        )
        identities = all(re.fullmatch(r"[a-f0-9]{64}", evidence[key]) for key in ("calendarID", "recordID"))
    except (KeyError, TypeError, ValueError):
        raise Unavailable("forecast_calendar_unavailable") from None
    if not identities or not captured <= published < expires:
        raise Unavailable("forecast_calendar_unavailable")
    if not start <= source or not start <= captured <= published < stop:
        raise Unavailable("forecast_outside_confirmed_phase")
    if target > min(stop, expires):
        raise Unavailable("forecast_range_no_remaining_time")


def calendar_evidence(snapshot, row, at):
    ticker = row["ticker"]
    windows = snapshot.get("phases")
    if not isinstance(windows, dict) or ticker not in windows:
        raise Unavailable("forecast_calendar_unavailable")
    if windows[ticker] is None:
        raise Unavailable("forecast_outside_confirmed_phase")
    phase = windows[ticker]
    if not isinstance(phase, dict):
        raise Unavailable("forecast_calendar_unavailable")
    evidence = {**phase, **{key: snapshot.get(key) for key in ("capturedAt", "validUntil", "calendarID")}}
    verify_calendar_evidence(evidence, _timestamp(row["sourceBar"]), _timestamp(row["targetAt"]), at)
    return evidence


def session_m15_warmup(snapshot, ticker, closed, origin, at):
    if snapshot is None:
        return False
    try:
        phase = calendar_evidence(snapshot, {
            "ticker": ticker, "sourceBar": (origin - M15).isoformat(), "targetAt": (origin + HORIZON).isoformat(),
        }, at)
    except Unavailable:
        return False
    start = _timestamp(phase["from"]).tz_convert(origin.tz).ceil(M15)
    if not start < origin < start + (RANGE_LAG + 1) * M15:
        return False
    expected = pd.date_range(start, origin, freq=M15, inclusive="left")
    return bool(closed.volume.reindex(expected).gt(0).all())


class RangeTransfer:
    def __init__(self, raw, base_identity):
        config = json.loads(raw)
        self.registered = _timestamp(config["registeredAt"])
        self.tickers = set(config["tickers"])
        self.scaled, self.gaussian = config["scaled"], config["gaussian"]
        if (config["schema"] != "ai2-research-range-transfer-v1"
                or config["scope"] != "prospective_chart_evaluation"
                or config["executionAuthorized"] is not False
                or config["baseCandidateSHA256"] != base_identity
                or not re.fullmatch(r"[a-f0-9]{64}", config["replaySHA256"])
                or _timestamp(config["evidenceThrough"]) >= self.registered
                or not self.tickers or len(self.tickers) != len(config["tickers"])
                or not all(ARCHIVE_TICKER.fullmatch(ticker) for ticker in self.tickers)
                or not valid_band(self.scaled) or not valid_band(self.gaussian)):
            raise ValueError("invalid transfer calibration")
        self.identity = digest(raw)


class Candidate:
    def __init__(self, root):
        raw = (root / "range-candidate.json").read_bytes()
        candidate = json.loads(raw)
        model = (root / "range-center.txt").read_bytes()
        if (candidate["schema"] != "ai2-research-price-range-v1"
                or candidate["scope"] != "prospective_chart_evaluation"
                or candidate["executionAuthorized"] is not False
                or candidate["horizonMinutes"] != 30
                or tuple(candidate["featureOrder"]) != FEATURES
                or digest(model) != candidate["modelSHA256"]):
            raise ValueError("price range candidate differs from its contract")
        self.registered = _timestamp(candidate["registeredAt"])
        if _timestamp(candidate["evidenceThrough"]) >= self.registered:
            raise ValueError("registration must be after the evaluation cutoff")
        self.coefficients = candidate["coefficients"]
        self.control = candidate["fixedControl"]
        if (set(self.coefficients) != set(self.control)
                or not all(ARCHIVE_TICKER.fullmatch(ticker) for ticker in self.coefficients)
                or not all(valid_band(band) for bands in (self.coefficients, self.control) for band in bands.values())):
            raise ValueError("invalid price range coefficients")
        self.identity = digest(raw)
        self.morning = None
        try:
            morning_raw = (root / "range-morning.json").read_bytes()
        except FileNotFoundError:
            pass
        else:
            self.morning = MorningRange(morning_raw)
        self.transfer = None
        try:
            transfer_raw = (root / "range-transfer.json").read_bytes()
        except FileNotFoundError:
            pass
        else:
            self.transfer = RangeTransfer(transfer_raw, self.identity)
            if self.transfer.tickers & self.coefficients.keys():
                raise ValueError("transfer would replace an existing calibration")
        self.model = lgb.Booster(model_str=model.decode())
        if self.model.num_feature() != len(FEATURES):
            raise ValueError("invalid model feature count")

    def transfer_for(self, ticker):
        if self.transfer is not None and ticker in self.transfer.tickers:
            return self.transfer
        return None

    def observation(self, ticker, frame, at, *, calendar=None):
        transfer = self.transfer_for(ticker)
        registered = transfer.registered if transfer else self.registered
        if frame.attrs.get("source_contract") != SANDBOX_ISS_M15_CONTRACT:
            raise Unavailable("unconfirmed_m15_input")
        closed = frame.loc[frame.index + M15 <= at]
        if closed.empty:
            raise Unavailable("no_closed_candle")
        origin = closed.index[-1] + M15
        if origin <= registered:
            raise Unavailable("awaiting_first_candle_after_registration")
        target = origin + HORIZON
        if target <= at:
            raise Unavailable("closed_candle_too_old")
        day = origin.tz_convert(MSK).date()
        if target.tz_convert(MSK).date() != day or (origin - M15).tz_convert(MSK).date() != day:
            raise Unavailable("forecast_crosses_date")
        morning = getattr(self, "morning", None)
        if morning is not None:
            early = morning.observation(ticker, closed, origin, at, calendar)
            if early is not None:
                return {**early, "schema": "ai2-sandbox-range-observation-v1", "ticker": ticker, "scope": "research_only",
                        "sourceBar": (origin - M15).isoformat(), "sourceBodySHA256": frame.attrs["body_sha256"],
                        "asOf": origin.isoformat(), "targetAt": target.isoformat()}
        if ticker not in self.coefficients and not transfer:
            raise Unavailable("range_not_calibrated")
        try:
            features = latest_features(closed)
        except Unavailable as error:
            if str(error) == "input_has_gap" and session_m15_warmup(calendar, ticker, closed, origin, at):
                raise Unavailable("awaiting_session_m15") from None
            raise
        volatility = features[0][FEATURES.index("volatility")]
        center = 0. if transfer else float(self.model.predict(features, num_threads=1)[0]) * volatility
        anchor = float(closed.close.iloc[-1])

        def prices(bounds, scale):
            return [anchor * (1 + center + v * scale) for v in bounds]

        if transfer:
            scaled, control = prices(transfer.scaled, volatility), prices(transfer.gaussian, volatility)
        else:
            scaled, control = prices(self.coefficients[ticker], volatility), prices(self.control[ticker], 1)
        price = anchor * (1 + center)
        if any(not math.isfinite(v) or v <= 0 for v in [price, *scaled, *control]):
            raise Unavailable("invalid_price_range")
        row = {
            "schema": "ai2-sandbox-range-observation-v1",
            "candidateSHA256": transfer.identity if transfer else self.identity, "ticker": ticker, "scope": "research_only",
            "sourceBar": (origin - M15).isoformat(), "sourceBodySHA256": frame.attrs["body_sha256"],
            "asOf": origin.isoformat(), "targetAt": target.isoformat(), "anchor": anchor,
            "center": price, "volatility": float(volatility), "scaled": scaled, "fixed": control,
        }
        if transfer:
            row["rangeMethod"] = POOLED_FLAT
        return row


def store(directory, row, at):
    if at >= _timestamp(row["targetAt"]):
        raise Unavailable("forecast_finished_before_publication")
    if at < _timestamp(row["asOf"]):
        raise Unavailable("publication_before_source_close")
    origin = _timestamp(row["asOf"]).tz_convert(MSK)
    day = directory / origin.strftime("%Y-%m-%d")
    parent = day / row["ticker"]
    for component in (directory, day, parent):
        if component.is_symlink():
            raise ValueError(f"linked price range archive: {component}")
        component.mkdir(exist_ok=True)
    path = parent / f"{origin:%H%M}.json"
    if path.exists():
        return False
    _write_json(path, {**row, "publishedAt": at.isoformat()})
    return True


def observe(candidate, input_dir, output, tickers, calendar, now=lambda: pd.Timestamp.now(tz=MSK)):
    output.mkdir(parents=True, exist_ok=True)
    transfer = {ticker: candidate.transfer.identity for ticker in candidate.transfer.tickers} if candidate.transfer else {}
    calibrated = candidate.coefficients.keys() | transfer.keys()
    morning = getattr(candidate, "morning", None)
    if morning is not None:
        calibrated |= morning.tickers
    issues = {}
    counts = Counter()
    with publication_lock(output / "status.json"):
        for ticker in sorted(tickers or calibrated):
            if ticker not in calibrated:
                issues[ticker] = "range_not_calibrated"
                continue
            try:
                frame = DataLoader.load_csv(input_dir / f"{ticker}.csv")
                row = candidate.observation(ticker, frame, now(), calendar=calendar)
                at = now()
                row["calendar"] = calendar_evidence(calendar, row, at)
                archive = output / row["candidateSHA256"]
                counts["published" if store(archive, row, at) else "alreadyPublished"] += 1
            except FileNotFoundError:
                issues[ticker] = "m15_input_unavailable"
            except Unavailable as error:
                issues[ticker] = str(error)
            except ValueError:
                issues[ticker] = "invalid_m15_input"
        status = {
            "schema": "ai2-sandbox-range-status-v1", "candidateSHA256": candidate.identity,
            "observedAt": now().isoformat(), "calibrated": len(calibrated),
            "tickers": sorted(calibrated),
            "calendarCapturedAt": calendar.get("capturedAt"),
            "published": counts["published"], "alreadyPublished": counts["alreadyPublished"],
            "issues": issues,
        }
        if transfer:
            status["candidateByTicker"] = transfer
        _write_json(output / "status.json", status)
    return status
