"""Time boundaries shared by model fitting, walk-forward and current inference."""
from __future__ import annotations

import numpy as np
import pandas as pd


def continuous_horizons(index: pd.DatetimeIndex, horizon: int, step: pd.Timedelta) -> np.ndarray:
    """Identify returns with all expected bars on the same Moscow trading date."""
    if horizon <= 0 or step <= pd.Timedelta(0):
        raise ValueError("positive forecast horizon and bar interval required")
    if index.tz is None or not index.is_unique or not index.is_monotonic_increasing:
        raise ValueError("forecast clock requires unique ordered timestamps with offsets")
    eligible = np.zeros(len(index), dtype=bool)
    if len(index) <= horizon:
        return eligible
    day = index.tz_convert("Europe/Moscow").normalize()
    breaks = (index[1:] - index[:-1] != step) | (day[1:] != day[:-1])
    segment = np.r_[0, np.cumsum(breaks)]
    eligible[:-horizon] = segment[:-horizon] == segment[horizon:]
    return eligible


def split_training(frame: pd.DataFrame):
    """Fit, early-stopping and meta-calibration sets with non-overlapping labels.

    target_end records the last market observation used by a label. Row counts
    alone cannot purge labels after missing bars or feature warm-up removal.
    """
    if len(frame) < 150 or "target_end" not in frame:
        raise ValueError("insufficient labeled history for three training partitions")
    validation_start = frame.index[int(len(frame) * .6)]
    meta_start = frame.index[int(len(frame) * .8)]
    fit = frame[(frame.index < validation_start) & (frame.target_end < validation_start)]
    validation = frame[(frame.index >= validation_start) & (frame.index < meta_start)
                       & (frame.target_end < meta_start)]
    meta = frame[frame.index >= meta_start]
    if min(len(fit), len(validation), len(meta)) < 20:
        raise ValueError("insufficient history after purging labels")
    return fit, validation, meta


def predict_at(model, features: pd.DataFrame, target_index: pd.Index) -> np.ndarray:
    """Supply historical sequence context, then select predictions at exact times."""
    if not target_index.isin(features.index).all():
        raise ValueError("prediction times missing from feature history")
    values = np.asarray(model.predict(features.to_numpy(dtype=float)), dtype=float)
    if values.shape != (len(features),):
        raise ValueError("model prediction length does not match feature history")
    result = pd.Series(values, index=features.index).loc[target_index].to_numpy()
    if not np.isfinite(result).all():
        raise ValueError("insufficient sequence context or non-finite prediction")
    return result
