"""Модели ансамбля: LightGBM + TCN + SimpleAttention (+ базовый класс).

Fallback-иерархия:
  - lightgbm недоступен → sklearn.ensemble.HistGradientBoostingRegressor (тот же интерфейс).
  - torch недоступен   → TCN/Attention пропускаются (ансамбль = табличная модель).
Асимметричный loss (ложная покупка дороже) — в нейросетях.
"""
from __future__ import annotations

import logging
import pickle
from pathlib import Path
from typing import Any, Optional, Union

import numpy as np

logger = logging.getLogger("ai2.models")

try:
    import torch
    import torch.nn as tnn
    TORCH_OK = True
except Exception:  # noqa: BLE001 — torch опционален
    TORCH_OK = False

try:
    import lightgbm as lgb
    LGBM_OK = True
except Exception:  # noqa: BLE001 — lightgbm опционален
    LGBM_OK = False

from sklearn.ensemble import HistGradientBoostingRegressor
from sklearn.preprocessing import StandardScaler

PathLike = Union[str, "Path"]


def set_seed(seed: int) -> None:
    """Воспроизводимость: numpy/torch seeds + детерминизм где возможно."""
    np.random.seed(seed)
    if TORCH_OK:
        torch.manual_seed(seed)
        try:
            torch.use_deterministic_algorithms(True, warn_only=True)
        except Exception:  # noqa: BLE001
            pass


class BaseModel:
    """Базовый класс: fit/predict/save/load/feature_importance."""

    def fit(self, X_train: np.ndarray, y_train: np.ndarray,
            X_val: Optional[np.ndarray] = None, y_val: Optional[np.ndarray] = None) -> None:
        raise NotImplementedError

    def predict(self, X: np.ndarray) -> np.ndarray:
        raise NotImplementedError

    def save(self, path: PathLike) -> None:  # noqa: F821 — объявлено ниже
        raise NotImplementedError

    def load(self, path: PathLike) -> "BaseModel":  # noqa: F821
        raise NotImplementedError

    def feature_importance(self) -> dict[str, float]:
        return {}


PathLike = Union[str, "Path"]


class LightGBMModel(BaseModel):
    """Табличная модель: LightGBM + early stopping по val RMSE (fallback sklearn HGB)."""

    def __init__(self, params: dict, name: str = "lgbm") -> None:
        self.params = params
        self.name = name
        self.model: Any = None

    def fit(self, X_train, y_train, X_val=None, y_val=None) -> None:
        if LGBM_OK:
            self.model = lgb.LGBMRegressor(**self.params)
            eval_set = [(X_val, y_val)] if X_val is not None else None
            self.model.fit(X_train, y_train, eval_set=eval_set, eval_metric="rmse",
                           callbacks=[lgb.early_stopping(50, verbose=False)] if eval_set else None)
        else:
            logger.warning("lightgbm недоступен — fallback на HistGradientBoostingRegressor")
            self.model = HistGradientBoostingRegressor(
                max_iter=min(int(self.params.get("n_estimators", 500)), 500),
                learning_rate=float(self.params.get("learning_rate", 0.05)),
                max_depth=int(self.params.get("max_depth", 6)),
                l2_regularization=float(self.params.get("reg_lambda", 1.0)),
                random_state=42)
            self.model.fit(X_train, y_train)

    def predict(self, X: np.ndarray) -> np.ndarray:
        return np.asarray(self.model.predict(X), dtype=float)

    def save(self, path: PathLike) -> None:
        with open(path, "wb") as f:
            pickle.dump({"params": self.params, "model": self.model}, f)

    def load(self, path: PathLike) -> "LightGBMModel":
        with open(path, "rb") as f:
            d = pickle.load(f)
        self.params, self.model = d["params"], d["model"]
        return self

    def feature_importance(self) -> dict[str, float]:
        if self.model is None or not hasattr(self.model, "feature_importances_"):
            return {}
        return {str(i): float(v) for i, v in enumerate(self.model.feature_importances_)}


if TORCH_OK:

    def asymmetric_mse(y_pred: "torch.Tensor", y_true: "torch.Tensor") -> "torch.Tensor":
        """Асимметричный MSE: ложная покупка (pred>0, true<0) — ×2; упущенный рост (pred<0, true>0) — ×0.5."""
        error = y_true - y_pred
        penalty = torch.where((y_pred > 0) & (y_true < 0), 2.0,
                              torch.where((y_pred < 0) & (y_true > 0), 0.5, 1.0))
        return (penalty * error ** 2).mean()


    class CausalConvBlock(tnn.Module):
        """DilatedConv1d с causal padding (слева) → BN → ReLU → Dropout."""

        def __init__(self, in_ch: int, out_ch: int, kernel: int, dilation: int, dropout: float) -> None:
            super().__init__()
            self.pad = (kernel - 1) * dilation
            self.conv = tnn.Conv1d(in_ch, out_ch, kernel, dilation=dilation)
            self.bn = tnn.BatchNorm1d(out_ch)
            self.act = tnn.ReLU()
            self.drop = tnn.Dropout(dropout)

        def forward(self, x: "torch.Tensor") -> "torch.Tensor":
            z = tnn.functional.pad(x, (self.pad, 0))
            return self.drop(self.act(self.bn(self.conv(z))))


    class TCNNet(tnn.Module):
        """TCN: каскад дилатированных блоков → голова Linear (последний causal-шаг)."""

        def __init__(self, input_dim: int, num_channels: list[int], kernel_size: int,
                     dropout: float, dilations: list[int]) -> None:
            super().__init__()
            layers = []
            in_ch = input_dim
            for i, ch in enumerate(num_channels):
                d = dilations[min(i, len(dilations) - 1)]
                layers.append(CausalConvBlock(in_ch, ch, kernel_size, d, dropout))
                in_ch = ch
            self.body = tnn.Sequential(*layers)
            self.head = tnn.Linear(num_channels[-1], 1)

        def forward(self, x: "torch.Tensor") -> "torch.Tensor":
            z = self.body(x.transpose(1, 2))
            return self.head(z[:, :, -1])


    class AttentionLayer(tnn.Module):
        """MHA + LayerNorm + residual."""

        def __init__(self, d_model: int, n_heads: int, dropout: float) -> None:
            super().__init__()
            self.attn = tnn.MultiheadAttention(d_model, n_heads, dropout=dropout, batch_first=True)
            self.norm = tnn.LayerNorm(d_model)

        def forward(self, x: "torch.Tensor") -> "torch.Tensor":
            a, _ = self.attn(x, x, x, need_weights=False)
            return self.norm(x + a)


    class AttentionNet(tnn.Module):
        """Linear-проекция → sinusoidal PE → N×attention → GlobalAvgPool → Linear head."""

        def __init__(self, input_dim: int, d_model: int, n_heads: int, num_layers: int, dropout: float) -> None:
            super().__init__()
            self.proj = tnn.Linear(input_dim, d_model)
            self.layers = tnn.ModuleList([AttentionLayer(d_model, n_heads, dropout) for _ in range(num_layers)])
            self.head = tnn.Linear(d_model, 1)

        def forward(self, x: "torch.Tensor") -> "torch.Tensor":
            h = self.proj(x)
            h = h + self._pe(h)
            for layer in self.layers:
                h = layer(h)
            return self.head(h.mean(dim=1))

        @staticmethod
        def _pe(h: "torch.Tensor") -> "torch.Tensor":
            t, d = h.shape[1], h.shape[2]
            pe = torch.zeros(t, d, device=h.device)
            pos = torch.arange(t, dtype=torch.float32).unsqueeze(1)
            div = torch.exp(torch.arange(0, d, 2, dtype=torch.float32) * (-np.log(10000.0) / d))
            pe[:, 0::2] = torch.sin(pos * div)
            pe[:, 1::2] = torch.cos(pos * div)
            return pe.unsqueeze(0)


    class TorchEnsembleModel(BaseModel):
        """Обёртка torch-модели: окна (seq_len, features), Adam, ReduceLROnPlateau,
        early stopping (patience=10), асимметричный loss."""

        def __init__(self, net: "tnn.Module", params: dict, name: str) -> None:
            self.net = net
            self.p = params
            self.name = name
            self.best_state: Optional[dict] = None
            self.input_center = 0.0
            self.input_scale = 1.0
            self.return_scale = 1.0

        @staticmethod
        def make_windows(X: np.ndarray, seq_len: int) -> np.ndarray:
            """(N, F) → (N-seq_len+1, seq_len, F) — батч окон для seq-моделей.

            sliding_window_view двигает оконную ось в конец: (N', F, seq) —
            транспонируем в (N', seq, F), как ожидают TCN/Attention (batch_first).
            """
            if len(X) < seq_len:
                return np.empty((0, seq_len, X.shape[1]))
            w = np.lib.stride_tricks.sliding_window_view(X, seq_len, axis=0)
            return np.ascontiguousarray(w.transpose(0, 2, 1))

        def fit(self, X_train, y_train, X_val=None, y_val=None) -> None:
            seq = int(self.p["seq_len"])
            # Входная размерность сети всегда из фактических данных: жёсткий
            # input_dim в конфиге расходился с числом признаков после расширения
            # фичей → RuntimeError Conv1d «expected 20 channels, got 41» и падение
            # прогноза тикера целиком (LightGBM при этом учился нормально).
            n_in = int(X_train.shape[1])
            if n_in != int(self.p["input_dim"]):
                logger.info("%s: input_dim %d → %d (по факту признаков)",
                            self.name, self.p["input_dim"], n_in)
                self.p["input_dim"] = n_in
                self.net = self.rebuild(self.p)
                self.best_state = None
            # Raw technical features use different units, while returns are small
            # fractions. Fit scales on training data and restore return units at inference.
            scaler = StandardScaler().fit(X_train)
            self.input_center = scaler.mean_
            self.input_scale = scaler.scale_
            self.return_scale = max(float(np.std(y_train)), 1e-6)
            self.best_state = None
            scaled_train = (X_train - self.input_center) / self.input_scale
            x_tr = torch.tensor(self.make_windows(scaled_train, seq), dtype=torch.float32)
            y_tr = torch.tensor(y_train[seq - 1:] / self.return_scale, dtype=torch.float32)
            x_va = y_va = None
            if X_val is not None and len(X_val) > seq:
                scaled_val = (X_val - self.input_center) / self.input_scale
                x_va = torch.tensor(self.make_windows(scaled_val, seq), dtype=torch.float32)
                y_va = torch.tensor(y_val[seq - 1:] / self.return_scale, dtype=torch.float32)
            opt = torch.optim.Adam(self.net.parameters(), lr=float(self.p["lr"]),
                                   weight_decay=float(self.p.get("weight_decay", 1e-5)))
            sched = torch.optim.lr_scheduler.ReduceLROnPlateau(opt, patience=5, factor=0.5)
            bs = int(self.p.get("batch_size", 256))
            best, bad = float("inf"), 0
            for epoch in range(int(self.p.get("max_epochs", 100))):
                self.net.train()
                perm = torch.randperm(len(x_tr))
                for i in range(0, max(len(x_tr) - bs, 0) + 1, bs):
                    idx = perm[i:i + bs]
                    if len(idx) == 0:
                        continue
                    opt.zero_grad()
                    loss = asymmetric_mse(self.net(x_tr[idx]).squeeze(-1), y_tr[idx])
                    loss.backward()
                    opt.step()
                if x_va is None:
                    continue
                self.net.eval()
                with torch.no_grad():
                    val_loss = float(asymmetric_mse(self.net(x_va).squeeze(-1), y_va))
                sched.step(val_loss)
                if val_loss < best - 1e-7:
                    best, bad = val_loss, 0
                    self.best_state = {k: v.clone() for k, v in self.net.state_dict().items()}
                else:
                    bad += 1
                    if bad >= 10:
                        logger.info("%s: early stopping на эпохе %d (val=%.6f)", self.name, epoch, val_loss)
                        break
            if self.best_state is not None:
                self.net.load_state_dict(self.best_state)

        def predict(self, X: np.ndarray) -> np.ndarray:
            seq = int(self.p["seq_len"])
            if len(X) < seq:
                return np.full(len(X), np.nan)
            self.net.eval()
            with torch.no_grad():
                scaled = (X - self.input_center) / self.input_scale
                x = torch.tensor(self.make_windows(scaled, seq), dtype=torch.float32)
                out = self.net(x).squeeze(-1).numpy() * self.return_scale
            pad = np.full(seq - 1, np.nan)
            return np.concatenate([pad, out])

        def save(self, path: PathLike) -> None:
            torch.save({"state": self.net.state_dict(), "params": self.p,
                        "input_center": self.input_center, "input_scale": self.input_scale,
                        "return_scale": self.return_scale}, path)

        def load(self, path: PathLike) -> "TorchEnsembleModel":
            d = torch.load(path, weights_only=False)
            self.p = d["params"]
            self.net = self.rebuild(self.p)
            self.net.load_state_dict(d["state"])
            self.input_center = d.get("input_center", 0.0)
            self.input_scale = d.get("input_scale", 1.0)
            self.return_scale = d.get("return_scale", 1.0)
            return self

        def rebuild(self, p: dict) -> "tnn.Module":
            raise NotImplementedError


    class TCNModel(TorchEnsembleModel):
        """TCN-обёртка (dilations [1,2,4,8,16] — экспоненциальный receptive field)."""

        def __init__(self, params: dict) -> None:
            super().__init__(self.rebuild(params), dict(params), "tcn")

        def rebuild(self, p: dict) -> "tnn.Module":
            return TCNNet(p["input_dim"], p["num_channels"], p["kernel_size"],
                          p["dropout"], p.get("dilations", [1, 2, 4, 8, 16]))


    class SimpleAttentionModel(TorchEnsembleModel):
        """Attention-модель (d_model×n_heads×num_layers) — долгие зависимости."""

        def __init__(self, params: dict) -> None:
            super().__init__(self.rebuild(params), dict(params), "attn")

        def rebuild(self, p: dict) -> "tnn.Module":
            return AttentionNet(p["input_dim"], p["d_model"], p["n_heads"], p["num_layers"], p["dropout"])


def build_models(cfg) -> list[BaseModel]:
    """Фабрика ансамбля: LGBM + (при наличии torch) TCN + Attention."""
    set_seed(cfg.SEED)
    models: list[BaseModel] = [LightGBMModel(cfg.LGBM_PARAMS)]
    if TORCH_OK:
        models.append(TCNModel(cfg.TCN_PARAMS))
        models.append(SimpleAttentionModel(cfg.ATTENTION_PARAMS))
    else:
        logger.warning("torch недоступен — ансамбль только из табличной модели")
    return models


class PathQuantiles:
    """Многогоризонтный путь прогноза с конусом неопределённости.

    Прежний «путь прогноза» был линейной интерполяцией ОДНОГО числа
    (expected_return на горизонт 10 баров) с текстурным шумом — розовая линия
    не несла информации о ходе дня. Теперь по каждому горизонту (M15-баров
    от последнего бара: {2,6,12,24,36} — 30м, 1.5ч, 3ч, 6ч, 9ч) обучается
    СВОЯ медианная модель (objective=quantile, alpha=0.5) будущей доходности:
    путь строится из предсказаний по горизонтам. Это диагностический путь;
    он не входит в торговый ансамбль без отдельной walk-forward проверки.

    Конус 10/90% — квантили OOS-остатков модели на валидационном хвосте
    (честная ширина полосы): три отдельных квантильных модели на короткой
    истории тикера (1-5k строк) давали шумные полосы и 3× время обучения.
    """

    def __init__(self, horizons, params: Optional[dict] = None, index=None, step=None) -> None:
        self.horizons = tuple(sorted(set(int(h) for h in horizons)))
        self.p = dict(params or {})
        self.index, self.step = index, step
        self.models: dict[int, Any] = {}
        self.band: dict[int, tuple] = {}

    def _make(self):
        n = int(self.p.get("n_estimators", 120))
        lr = float(self.p.get("learning_rate", 0.06))
        leaves = int(self.p.get("num_leaves", 15))
        if LGBM_OK:
            return lgb.LGBMRegressor(objective="quantile", alpha=0.5, n_estimators=n,
                                     learning_rate=lr, num_leaves=leaves,
                                     min_child_samples=20, verbosity=-1,
                                     n_jobs=self.p.get("n_jobs"))
        return HistGradientBoostingRegressor(loss="quantile", quantile=0.5, max_iter=n,
                                             learning_rate=lr, max_leaf_nodes=leaves,
                                             min_samples_leaf=20, early_stopping=False,
                                             random_state=42)

    @staticmethod
    def horizon_returns(closes: np.ndarray, h: int) -> np.ndarray:
        """Доходность через h баров вперёд от каждого бара (NaN у хвоста)."""
        y = np.full(len(closes), np.nan)
        if 0 < h < len(closes):
            y[:-h] = closes[h:] / closes[:-h] - 1.0
        return y

    def targets(self, closes: np.ndarray, h: int) -> np.ndarray:
        from validation import continuous_horizons

        y = self.horizon_returns(closes, h)
        if self.index is not None:
            y[~continuous_horizons(self.index, h, self.step)] = np.nan
        return y

    @staticmethod
    def non_overlapping_origins(X: np.ndarray, y: np.ndarray, h: int, start: int, end: int) -> np.ndarray:
        last = start - h
        origins = []
        for i in range(start, max(start, min(end, len(y)) - h)):
            if i >= last + h and np.isfinite(y[i]) and np.isfinite(X[i]).all():
                origins.append(i)
                last = i
        return np.asarray(origins, dtype=int)

    @staticmethod
    def training_origins(X: np.ndarray, y: np.ndarray, horizon: int, cut: int, max_rows: int) -> np.ndarray:
        if max_rows < 1:
            raise ValueError("positive forecast training row limit required")
        idx = np.arange(max(0, min(cut, len(y)) - horizon))
        idx = idx[np.isfinite(X[idx]).all(axis=1) & np.isfinite(y[idx])]
        stride = max(1, (len(idx) + max_rows - 1) // max_rows)
        return idx[::stride]

    def fit(self, X: np.ndarray, closes: np.ndarray, cut: int) -> None:
        """Обучение медианы по горизонтам на train-части [:cut]. Строки с
        недостижимым будущим (NaN-цель) исключаются; при длинной истории —
        прореживание до max_rows."""
        max_rows = int(self.p.get("max_rows", 8000))
        for h in self.horizons:
            y = self.targets(closes, h)
            idx = self.training_origins(X, y, h, cut, max_rows)
            if len(idx) < 2:
                logger.warning("путь: горизонт %d — недостаточно обучающих строк (%d), пропущен", h, len(idx))
                continue
            m = self._make()
            m.fit(X[idx], y[idx])
            self.models[h] = m

    def calibrate_bands(self, X: np.ndarray, closes: np.ndarray, cut: int, end: int) -> None:
        """Fit 10/90% residual bounds only within the calibration partition."""
        for h in self.horizons:
            if h not in self.models:
                continue
            y = self.targets(closes, h)
            idx = self.non_overlapping_origins(X, y, h, cut, end)
            if len(idx) < 10:
                continue
            err = y[idx] - self.models[h].predict(X[idx])
            err = err[np.isfinite(err)]
            if len(err) < 10:
                continue
            self.band[h] = (float(np.quantile(err, 0.10)), float(np.quantile(err, 0.90)))

    def validate(self, X: np.ndarray, closes: np.ndarray, cut: int) -> dict:
        """Screen intervals on a subsequent partition held out from fit and calibration."""
        out = {}
        for h in self.horizons:
            y = self.targets(closes, h)
            idx = self.non_overlapping_origins(X, y, h, cut, len(closes))
            sessions = len(set(self.index[idx].tz_convert("Europe/Moscow").date)) if self.index is not None else 0
            result = {"samples": int(len(idx)), "sessions": sessions, "status": "insufficient_evaluation"}
            out[h] = result
            if h not in self.models:
                result["status"] = "insufficient_training"
                continue
            if h not in self.band:
                result["status"] = "insufficient_calibration"
                continue
            if len(idx) < 20 or sessions < 4:
                continue
            pred = self.models[h].predict(X[idx])
            act = y[idx]
            rmse_m = float(np.sqrt(np.mean((pred - act) ** 2)))
            rmse_flat = float(np.sqrt(np.mean(act ** 2)))
            if not np.isfinite(rmse_m) or not np.isfinite(rmse_flat) or rmse_flat <= 0:
                result["status"] = "invalid_evaluation"
                continue
            e10, e90 = self.band[h]
            coverage = float(np.mean((act >= pred + min(e10, 0.0)) & (act <= pred + max(e90, 0.0))))
            skill = 1.0 - rmse_m / rmse_flat
            result.update(model_rmse=rmse_m, flat_rmse=rmse_flat, skill=skill, coverage=coverage)
            if skill < 0.02:
                result["status"] = "no_baseline_improvement"
            elif coverage < 0.65:
                result["status"] = "insufficient_interval_coverage"
            else:
                result["status"] = "passed"
        return out

    def predict_median(self, X: np.ndarray, h: int) -> Optional[np.ndarray]:
        """Прогноз медианной модели горизонта h (для мета-ансамбля)."""
        m = self.models.get(h)
        return None if m is None else m.predict(X)

    def predict_last_nodes(self, x_last: np.ndarray) -> dict:
        """Узлы пути на последнем баре: {горизонт: (lo, med, hi)} — медиана
        плюс/минус квантили OOS-остатков (конус неопределённости)."""
        out = {}
        for h in self.horizons:
            if h not in self.models or h not in self.band:
                continue
            med = float(self.models[h].predict(x_last)[0])
            e10, e90 = self.band[h]
            out[h] = (med + min(e10, 0.0), med, med + max(e90, 0.0))
        return out

    def predict_market_nodes(self, x_last: np.ndarray, calibrated: dict) -> dict:
        """Reuse calibrated medians and evaluate the remaining fitted horizons."""
        nodes = dict(calibrated)
        for horizon in self.models.keys() - calibrated.keys():
            median = float(self.models[horizon].predict(x_last)[0])
            nodes[horizon] = (median, median, median)
        return nodes
