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
            x_tr = torch.tensor(self.make_windows(X_train, seq), dtype=torch.float32)
            y_tr = torch.tensor(y_train[seq - 1:], dtype=torch.float32)
            x_va = y_va = None
            if X_val is not None and len(X_val) > seq:
                x_va = torch.tensor(self.make_windows(X_val, seq), dtype=torch.float32)
                y_va = torch.tensor(y_val[seq - 1:], dtype=torch.float32)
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
                return np.zeros(len(X))
            self.net.eval()
            with torch.no_grad():
                x = torch.tensor(self.make_windows(X, seq), dtype=torch.float32)
                out = self.net(x).squeeze(-1).numpy()
            pad = np.full(seq - 1, out[0])
            return np.concatenate([pad, out])

        def save(self, path: PathLike) -> None:
            torch.save({"state": self.net.state_dict(), "params": self.p}, path)

        def load(self, path: PathLike) -> "TorchEnsembleModel":
            d = torch.load(path, weights_only=False)
            self.p = d["params"]
            self.net = self.rebuild(self.p)
            self.net.load_state_dict(d["state"])
            return self

        def rebuild(self, p: dict) -> "tnn.Module":
            raise NotImplementedError


    class TCNModel(TorchEnsembleModel):
        """TCN-обёртка (dilations [1,2,4,8,16] — экспоненциальный receptive field)."""

        def __init__(self, params: dict) -> None:
            self.p = dict(params)
            self.name = "tcn"
            self.best_state = None
            self.net = TCNNet(self.p["input_dim"], self.p["num_channels"], self.p["kernel_size"],
                              self.p["dropout"], self.p.get("dilations", [1, 2, 4, 8, 16]))

        def rebuild(self, p: dict) -> "tnn.Module":
            return TCNNet(p["input_dim"], p["num_channels"], p["kernel_size"],
                          p["dropout"], p.get("dilations", [1, 2, 4, 8, 16]))


    class SimpleAttentionModel(TorchEnsembleModel):
        """Attention-модель (d_model×n_heads×num_layers) — долгие зависимости."""

        def __init__(self, params: dict) -> None:
            self.p = dict(params)
            self.name = "attn"
            self.best_state = None
            self.net = AttentionNet(self.p["input_dim"], self.p["d_model"], self.p["n_heads"],
                                    self.p["num_layers"], self.p["dropout"])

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
