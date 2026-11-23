"""Мета-модель: объединение прогнозов подмоделей + meta-labeling (Лопес де Прадо).

Primary-ансамбль предсказывает направление; мета-модель предсказывает БИНАРНУЮ метку
«сделка по этому сигналу будет прибыльной» (с учётом комиссий), что повышает
precision и режет ложные входы.

ИСПРАВЛЕНО:
1. meta_label принимает direction — метки корректны для шортов.
2. std_pred — массив, не скаляр при одной модели.
3. decide() поддерживает per-bar DataFrame от фильтров.
"""
from __future__ import annotations

import logging
from typing import Optional, Union

import numpy as np
import pandas as pd
from sklearn.linear_model import LogisticRegression
from sklearn.neural_network import MLPClassifier
from sklearn.preprocessing import StandardScaler

logger = logging.getLogger("ai2.meta")


class MetaModel:
    """Объединяет прогнозы подмоделей и выдаёт финальное решение с уверенностью."""

    def __init__(self, model_type: str = "logistic", threshold: float = 0.6) -> None:
        self.model_type = model_type
        self.threshold = threshold
        self.clf: Optional[object] = None
        self.scaler = StandardScaler()

    def prepare_meta_features(self, predictions: dict[str, np.ndarray], index=None) -> pd.DataFrame:
        """Собирает прогнозы подмоделей в мета-признаки."""
        names = sorted(predictions.keys())
        if not names:
            raise ValueError("нет прогнозов подмоделей")
        mat = np.column_stack([predictions[n] for n in names])
        if not np.isfinite(mat).all():
            raise ValueError("non-finite model prediction")
        out = pd.DataFrame({f"pred_{n}": predictions[n] for n in names}, index=index)
        out["agreement"] = 1 if len(names) == 1 else (np.sign(mat).std(axis=1) == 0).astype(int)
        out["mean_pred"] = mat.mean(axis=1)
        # ИСПРАВЛЕНО: массив, не скаляр
        out["std_pred"] = mat.std(axis=1) if len(names) >= 2 else np.zeros(len(mat))
        out["max_pred"] = mat.max(axis=1)
        out["min_pred"] = mat.min(axis=1)
        out["confidence_proxy"] = out["mean_pred"].abs() / (out["std_pred"] + 1e-9)
        return out

    def meta_label(self, future_return: np.ndarray,
                   direction: np.ndarray = None,
                   commission: float = 0.0005,
                   slippage: float = 0.001) -> np.ndarray:
        """Meta-label: 1 — сделка по направлению direction прибыльна после издержек.

        Args:
            future_return: фактическая доходность за горизонт.
            direction: предсказанное направление (+1/-1/0). Если None — берётся знак mean_pred.
            commission: комиссия за одну сторону (доля).
            slippage: проскальзывание (доля).
        Returns:
            Бинарный массив 0/1.
        """
        cost = 2 * (commission + slippage)
        if direction is None:
            raise ValueError("predicted direction is required; future returns cannot choose a trade")
        # Доходность сделки = направление × доходность рынка
        trade_return = direction * future_return
        return (trade_return > cost).astype(int)

    def fit(self, X_meta: pd.DataFrame, y_meta: np.ndarray) -> None:
        """Обучить мета-модель (бинарная классификация «сделка прибыльна?»)."""
        self.clf = None
        if len(np.unique(y_meta)) < 2:
            logger.warning("мета-модель: один класс — abstain, confidence=0")
            return
        X = self.scaler.fit_transform(X_meta.values)
        if self.model_type == "mlp":
            self.clf = MLPClassifier(hidden_layer_sizes=(32, 16), max_iter=200, random_state=42)
        else:
            self.clf = LogisticRegression(max_iter=500, class_weight="balanced", random_state=42)
        self.clf.fit(X, y_meta)
        logger.info("мета-модель (%s) обучена на %d примерах (pos: %d, neg: %d)",
                    self.model_type, len(y_meta), int(y_meta.sum()), int((1 - y_meta).sum()))

    def predict(self, X_meta: pd.DataFrame) -> pd.DataFrame:
        """Финальный прогноз: direction/confidence/expected_return/risk_score/position_size_hint."""
        mean = X_meta["mean_pred"].values
        std = X_meta["std_pred"].values
        direction = np.where(mean > 0, 1, np.where(mean < 0, -1, 0)).astype(int)
        confidence = np.zeros(len(mean))
        if self.clf is not None:
            proba = self.clf.predict_proba(self.scaler.transform(X_meta.values))[:, 1]
            confidence = np.clip(proba, 0.0, 1.0)
        risk = np.clip(std / (np.abs(mean) + 1e-9) / 2.0, 0.0, 1.0)
        size = np.clip(confidence * (1.0 - risk), 0.0, 1.0)
        return pd.DataFrame({
            "direction": direction,
            "confidence": confidence,
            "expected_return": mean,
            "risk_score": risk,
            "position_size_hint": size,
            "signal_agreement": X_meta["agreement"].values.astype(bool),
        }, index=X_meta.index)

    def decide(self, meta_output: pd.DataFrame, filter_flags,
                   hard_filters: bool = False) -> pd.DataFrame:
        out = meta_output.copy()
        if isinstance(filter_flags, pd.DataFrame):
            if not filter_flags.index.equals(out.index):
                raise ValueError("filter and prediction indices must match")
            allow = filter_flags["allow_trade"].values if "allow_trade" in filter_flags.columns else np.array([True] * len(out))
            mult = filter_flags["size_multiplier"].values if "size_multiplier" in filter_flags.columns else np.array([1.0] * len(out))
        else:
            allow = np.array([filter_flags.get("allow_trade", True)] * len(out))
            mult = np.array([float(filter_flags.get("size_multiplier", 1.0))] * len(out))
        for i in range(len(out)):
            if not allow[i] and hard_filters:
                out.iloc[i, out.columns.get_loc("direction")] = 0
                out.iloc[i, out.columns.get_loc("position_size_hint")] = 0.0
            elif not allow[i]:
                out.iloc[i, out.columns.get_loc("position_size_hint")] = min(out.iloc[i]["position_size_hint"] * 0.5, 1.0)
            else:
                out.iloc[i, out.columns.get_loc("position_size_hint")] = min(out.iloc[i]["position_size_hint"] * mult[i], 1.0)
        weak = out["confidence"] < self.threshold
        out.loc[weak, "direction"] = 0
        return out

