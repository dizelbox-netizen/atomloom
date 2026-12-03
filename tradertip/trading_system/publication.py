"""Publish complete prediction snapshots as individual tickers finish."""
from contextlib import contextmanager
import json
import os
from pathlib import Path
import re
import tempfile

import pandas as pd

MSK = "Europe/Moscow"
M15 = pd.Timedelta(minutes=15)
ARCHIVE_TICKER = re.compile(r"[A-Za-z0-9_-]{1,32}")

@contextmanager
def publication_lock(path: Path):
    """Serialize read/merge/replace across producers, including manual runs."""
    with path.with_suffix(path.suffix + ".lock").open("a+b") as lock:
        if os.name == "nt":
            import msvcrt
            lock.seek(0)
            msvcrt.locking(lock.fileno(), msvcrt.LK_LOCK, 1)
        else:
            import fcntl
            fcntl.flock(lock.fileno(), fcntl.LOCK_EX)
        yield
        # Closing the descriptor releases the lock even after an exception.


def _timestamp(value) -> pd.Timestamp:
    if not isinstance(value, str):
        raise ValueError("publication requires an explicit timestamp")
    at = pd.Timestamp(value)
    if pd.isna(at) or at.tzinfo is None:
        raise ValueError("publication requires a timestamp with an offset")
    return at


def _invalid_constant(value):
    raise ValueError(f"invalid JSON numeric constant: {value}")


def read_predictions(path, timeframe, horizon, now) -> dict:
    try:
        with path.open("rb") as source:
            raw = source.read((16 << 20) + 1)
        if len(raw) > 16 << 20:
            return {}
        json_text = json.loads(raw, parse_constant=_invalid_constant)
        if (json_text["timeframe"], json_text["horizon"]) != (timeframe, horizon):
            return {}
        generation = _timestamp(json_text["generated_at"])
        if generation > now:
            return {}
        previous = json_text["tickers"]
        if not isinstance(previous, dict):
            return {}
    except (FileNotFoundError, KeyError, TypeError, ValueError, OverflowError):
        return {}

    retained = {}
    for ticker, prediction in previous.items():
        try:
            if prediction["schema_version"] != "causal-v2" or prediction["execution_approval"] != "research_only":
                continue
            known = _timestamp(prediction["as_of"])
            published = _timestamp(prediction.get("published_at", json_text["generated_at"]))
            until = _timestamp(prediction["valid_until"])
            if not known <= published <= generation or until <= known:
                continue
            # Historical records retain their actual publication time even
            # when the next generation contains a different refreshed ticker.
            retained[ticker] = {**prediction, "published_at": published.isoformat()}
        except (KeyError, TypeError, ValueError, OverflowError):
            continue
    return retained


def _write_json(path, value):
    encoded = json.dumps(value, ensure_ascii=False, allow_nan=False).encode()
    if len(encoded) > 16 << 20:
        raise ValueError("publication exceeds reader size budget")
    temp_path = None
    try:
        with tempfile.NamedTemporaryFile(dir=path.parent, prefix=path.name + ".", delete=False) as target:
            temp_path = Path(target.name)
            target.write(encoded)
            target.flush()
            os.fsync(target.fileno())
        temp_path.replace(path)
    finally:
        if temp_path is not None:
            temp_path.unlink(missing_ok=True)


def _archive_published_prediction(output: Path, ticker: str, record: dict):
    if not ARCHIVE_TICKER.fullmatch(ticker):
        return
    known = _timestamp(record["as_of"]).tz_convert(MSK)
    published = _timestamp(record["published_at"]).tz_convert(MSK)
    if (known != known.floor("15min") or known.date() != published.date()
            or not known <= published < min(_timestamp(record["valid_until"]), known + 2 * M15)):
        return
    root = output.with_suffix(".history")
    day = root / known.strftime("%Y-%m-%d")
    directory = day / ticker
    path = directory / (known.strftime("%H%M") + ".json")
    for component in (root, day, directory):
        if component.is_symlink():
            raise ValueError("linked prediction history directory")
        component.mkdir(exist_ok=True)
    # The first publication for a candle remains the historical observation.
    if not path.exists():
        _write_json(path, {"ticker": ticker, "record": record})


def publish_input_status(output: Path, issues: dict):
    output.parent.mkdir(parents=True, exist_ok=True)
    with publication_lock(output):
        _write_json(output.with_suffix(".inputs.json"), {
            "observed_at": pd.Timestamp.now(tz=MSK).isoformat(),
            "issues": issues,
        })


def publish_prediction(path: Path, timeframe: str, horizon: int, ticker: str, prediction: dict,
                       *, merge: bool, require_fresh: bool = False) -> bool:
    path.parent.mkdir(parents=True, exist_ok=True)
    with publication_lock(path):
        now = pd.Timestamp.now(tz=MSK)
        known = _timestamp(prediction["as_of"])
        if known > now:
            raise ValueError("prediction depends on a future candle close")
        if require_fresh and now >= _timestamp(prediction["valid_until"]):
            return False
        previous = read_predictions(path, timeframe, horizon, now)
        tickers = previous if merge else {}
        # A retry for the same source candle preserves the first publication.
        if ticker in tickers and _timestamp(tickers[ticker]["as_of"]) >= known:
            return False
        if timeframe == "15min":
            # Archive the already published observations before replacing them.
            # After an interruption the old observation remains in the current file or history.
            for symbol in ([ticker] if merge else previous):
                if symbol in previous:
                    _archive_published_prediction(path, symbol, previous[symbol])
        tickers[ticker] = {**prediction, "published_at": now.isoformat()}
        output = {"generated_at": now.isoformat(), "timeframe": timeframe, "horizon": horizon, "tickers": tickers}
        _write_json(path, output)
    return True
