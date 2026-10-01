"""Мета-модель: объединение прогнозов подмоделей + meta-labeling (Лопес де Прадо).

Primary-ансамбль предсказывает направление; мета-модель предсказывает БИНАРНУЮ метку
«сделка по этому сигналу будет прибыльной» (с учётом комиссий/стопов), что повышает
precision и режет ложные входы.
"""
from __future__ import annotations

import logging
from typing import Optional

import numpy as np
import pandas as pd
from sklearn.linear_model import LogisticRegression
from sklearn.neural_network import MLPClassifier
from sklearn.preprocessing import StandardScaler

logger = logging.getLogger("ai2.meta")


class MetaModel:
    """Объединяет прогнозы подмоделей и выдаёт финальное решение с уверенностью."""

    def __init__(self, model_type: str = "logistic", threshold: float = 0.6) -> None:
        """Args:
            model_type: 'logistic' | 'mlp'.
            threshold: минимальная вероятность meta-label для входа.
        """
        self.model_type = model_type
        self.threshold = threshold
        self.clf: Optional[object] = None
        self.scaler = StandardScaler()

    def prepare_meta_features(self, predictions: dict[str, np.ndarray]) -> pd.DataFrame:
        """Собирает прогнозы подмоделей в мета-признаки.

        Args:
            predictions: {имя_модели: массив прогнозов доходности}.

        Returns:
            DataFrame: pred_<name>, agreement, mean/std/max/min, confidence_proxy.
        """
        names = sorted(predictions.keys())
        if not names:
            raise ValueError("нет прогнозов подмоделей")
        mat = np.column_stack([predictions[n] for n in names])
        out = pd.DataFrame({f"pred_{n}": predictions[n] for n in names})
        out["agreement"] = 1 if len(names) == 1 else (np.sign(mat).std(axis=1) == 0).astype(int)
        out["mean_pred"] = mat.mean(axis=1)
        out["std_pred"] = mat.std(axis=1) if len(names) >= 2 else 0.0
        out["max_pred"] = mat.max(axis=1)
        out["min_pred"] = mat.min(axis=1)
        out["confidence_proxy"] = out["mean_pred"].abs() / (out["std_pred"] + 1e-9)
        return out

    def meta_label(self, future_return: np.ndarray, commission: float = 0.0005,
                   slippage: float = 0.001) -> np.ndarray:
        """Meta-label: 1 — сделка по направлению прогноза прибыльна после издержек.

        Args:
            future_return: фактическая доходность за горизонт.
            commission: комиссия за одну сделку (доля).
            slippage: проскальзывание (доля).
        Returns:
            Бинарный массив 0/1.
        """
        cost = 2 * (commission + slippage)
        return (future_return > cost).astype(int)

    def fit(self, X_meta: pd.DataFrame, y_meta: np.ndarray) -> None:
        """Обучить мета-модель (бинарная классификация «сделка прибыльна?»)."""
        X = self.scaler.fit_transform(X_meta.values)
        if self.model_type == "mlp":
            self.clf = MLPClassifier(hidden_layer_sizes=(32, 16), max_iter=200, random_state=42)
        else:
            from sklearn.linear_model import LogisticRegression
            self.clf = LogisticRegression(max_iter=500, class_weight="balanced", random_state=42)
        if len(np.unique(y_meta)) < 2:
            logger.warning("мета-модель: один класс в y — fit пропущен, clf не обучен")
            return
        self.clf.fit(X, y_meta)
        logger.info("мета-модель (%s) обучена на %d примерах", self.model_type, len(y_meta))

    def predict(self, X_meta: pd.DataFrame) -> pd.DataFrame:
        """Финальный прогноз: direction/confidence/expected_return/risk_score/position_size_hint.

        Returns:
            DataFrame с колонками direction (1/-1/0), confidence (0..1),
            expected_return, risk_score (0..1), position_size_hint (0..1),
            signal_agreement (bool).
        """
        mean = X_meta["mean_pred"].values
        std = X_meta["std_pred"].values
        direction = np.where(mean > 0, 1, np.where(mean < 0, -1, 0)).astype(int)
        confidence = np.full(len(mean), 0.5)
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
        })

    def decide(self, meta_output: pd.DataFrame, filter_flags: dict,
               hard_filters: bool = False) -> pd.DataFrame:
        """Финальное решение с учётом фильтров.

        Args:
            meta_output: результат predict().
            filter_flags: dict от filters.FilterManager.apply_all (по строкам или общий).
            hard_filters: жёсткий режим — блок фильтров зануляет direction. По умолчанию
                мягкий: блок лишь режет position_size_hint вдвое (причины всё равно пишутся
                в predictions.json, а торговые гейты — у движка Go). Жёсткий режим с ADX(15м)
                блокировал ВСЕ бумаги РФ (ADX ≤ 20 — «боковик») и давал 0 сигналов всегда.

        Returns:
            DataFrame c direction=0 у слабых/заблокированных и скорректированным размером.
        """
        out = meta_output.copy()
        allow = filter_flags.get("allow_trade", True)
        mult = float(filter_flags.get("size_multiplier", 1.0))
        if not allow and hard_filters:
            reasons = ", ".join(filter_flags.get("reasons_blocked", [])) or "фильтр"
            logger.info("фильтры заблокировали торговлю: %s", reasons)
            out["direction"] = 0
            out["position_size_hint"] = 0.0
        elif not allow:
            out["position_size_hint"] = (out["position_size_hint"] * 0.5).clip(0, 1)
        else:
            out["position_size_hint"] = (out["position_size_hint"] * mult).clip(0, 1)
        # Порог мета-модели: ниже threshold — нет сделки.
        weak = out["confidence"] < self.threshold
        out.loc[weak, "direction"] = 0
        return out
