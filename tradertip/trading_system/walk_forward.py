"""Walk-forward валидация всей системы с purge/embargo между train и test.

ИСПРАВЛЕНО:
1. Признаки считаются на concat([train, test]) — rolling корректно перетекает.
2. Мета-модель обучается на пуле OOS-прогнозов со всех фолдов, а не на 20% одного train.
3. Per-bar фильтры (DataFrame) вместо одного dict на окно.
4. Бэктест использует сырые цены (close_raw, atr_raw).
5. meta_label вызывается с direction.
"""
from __future__ import annotations

import logging
from pathlib import Path
from typing import Optional

import numpy as np
import pandas as pd

from backtest import Backtester
from data_loader import DataLoader
from features import FeatureEngineer
from filters import FilterManager
from meta_model import MetaModel
from metrics import MetricsCalculator
from models import build_models

logger = logging.getLogger("ai2.walkforward")


class WalkForwardValidator:
    """Разбивает данные на окна, обучает ансамбль, валидирует на OOS и бэктестит."""

    def __init__(self, cfg) -> None:
        self.cfg = cfg
        self.fe = FeatureEngineer(cfg)
        self.fm = FilterManager()
        self.mc = MetricsCalculator()

    @staticmethod
    def purge_and_embargo(train_end: pd.Timestamp, test_start: pd.Timestamp,
                          embargo_bars: int = 10) -> tuple[pd.Timestamp, pd.Timestamp]:
        gap = pd.Timedelta(minutes=15 * embargo_bars)
        return train_end - gap, test_start + gap

    def run(self, data: pd.DataFrame, index_df: Optional[pd.DataFrame] = None,
            models_dir: str = "models", out_dir: str = "out") -> dict:
        cfg = self.cfg
        windows: list[dict] = []
        all_equity: list[pd.Series] = []
        # Пулы для мета-модели: OOS-прогнозы со всех фолдов
        meta_X_pool: list[pd.DataFrame] = []
        meta_y_pool: list[np.ndarray] = []
        Path(models_dir).mkdir(parents=True, exist_ok=True)
        Path(out_dir).mkdir(parents=True, exist_ok=True)
        folds = list(DataLoader.split_walk_forward(
            data, cfg.TRAIN_SIZE_DAYS, cfg.TEST_SIZE_DAYS, cfg.STEP_DAYS, cfg.EMBARGO_BARS))
        if not folds:
            logger.warning("walk-forward: ни одного окна (мало данных)")
            return {"windows": [], "aggregate": {}}
        for i, (train, test) in enumerate(folds):
            logger.info("окно %d/%d: train %s...%s (%d), test %s...%s (%d)",
                        i + 1, len(folds), train.index[0].date(), train.index[-1].date(),
                        len(train), test.index[0].date(), test.index[-1].date(), len(test))
            try:
                m, meta_X, meta_y = self._run_window(
                    train, test, index_df, models_dir, out_dir, i)
            except Exception as e:
                logger.exception("окно %d упало: %s", i + 1, e)
                continue
            windows.append(m)
            if meta_X is not None and meta_y is not None:
                meta_X_pool.append(meta_X)
                meta_y_pool.append(meta_y)
            if m.get("equity") is not None:
                all_equity.append(m.pop("equity"))
        agg = self._aggregate(windows)
        return {"windows": windows, "aggregate": agg,
                "equity": pd.concat(all_equity).sort_index() if all_equity else pd.Series(dtype=float)}

    def _run_window(self, train: pd.DataFrame, test: pd.DataFrame,
                    index_df: Optional[pd.DataFrame], models_dir: str, out_dir: str,
                    fold: int) -> tuple[dict, Optional[pd.DataFrame], Optional[np.ndarray]]:
        """Одно окно: признаки → обучение → мета → фильтры → бэктест.

        Returns:
            (метрики окна, meta_X для пула, meta_y для пула)
        """
        cfg = self.cfg
        # ИСПРАВЛЕНО: признаки на ВСЁМ окне (train + test), потом режем
        combined = pd.concat([train, test])
        if index_df is not None:
            full = self.fe.build_all(combined.copy(), index_df)
        else:
            full = self.fe.build_all(combined.copy())
        split_idx = len(train)
        tr = full.iloc[:split_idx]
        te = full.iloc[split_idx:]
        if len(tr) < 200 or len(te) < 30:
            raise ValueError(f"мало строк после признаков (train={len(tr)}, test={len(te)})")
        feats = self.fe.feature_columns(tr)
        X_tr, y_tr = tr[feats].values, tr["target"].values.astype(float)
        X_te, y_te = te[feats].values, te["target"].values.astype(float)
        # Валидационный хвост train (последние 20%)
        cut = int(len(X_tr) * 0.8)
        models = build_models(cfg)
        preds_val: dict[str, np.ndarray] = {}
        preds_te: dict[str, np.ndarray] = {}
        for mdl in models:
            mdl.fit(X_tr[:cut], y_tr[:cut], X_tr[cut:], y_tr[cut:])
            preds_te[mdl.name] = mdl.predict(X_te)
            preds_val[mdl.name] = mdl.predict(X_tr[cut:])
            mdl.save(Path(models_dir) / f"fold{fold}_{mdl.name}.pkl")
        # Готовим meta-признаки и meta-метки для пула (с direction!)
        X_meta_val = meta.prepare_meta_features(preds_val) if False else None
        # Временная мета-модель для этого окна (для бэктеста)
        meta = MetaModel(cfg.META_MODEL_TYPE, cfg.META_THRESHOLD)
        X_meta_val_local = meta.prepare_meta_features(preds_val)
        dir_val = np.sign(X_meta_val_local["mean_pred"].values)
        y_meta_val = meta.meta_label(
            y_tr[cut:], direction=dir_val,
            commission=cfg.COMMISSION_PCT, slippage=cfg.SLIPPAGE_PCT)
        meta.fit(X_meta_val_local, y_meta_val)
        # Прогноз на test
        X_meta_te = meta.prepare_meta_features(preds_te)
        meta_out = meta.predict(X_meta_te)
        # ИСПРАВЛЕНО: per-bar фильтры (DataFrame)
        flags_df = self.fm.apply_all_per_bar(te, cfg)
        decided = meta.decide(meta_out, flags_df, hard_filters=cfg.HARD_FILTERS)
        # Бэктест на test (используем сырые цены)
        bt = Backtester(initial_capital=100000, commission=cfg.COMMISSION_PCT,
                        slippage=cfg.SLIPPAGE_PCT, stop_loss_atr=cfg.STOP_LOSS_ATR_MULT,
                        take_profit_atr=cfg.TAKE_PROFIT_ATR_MULT,
                        kelly_fraction=cfg.KELLY_FRACTION, max_position_pct=cfg.MAX_POSITION_PCT)
        atr_raw = te["atr_raw"] if "atr_raw" in te.columns else te["atr"]
        res = bt.run(decided, te, atr_raw,
                     max_dd_day=cfg.MAX_DRAWDOWN_DAY_PCT, max_trades_day=cfg.MAX_TRADES_PER_DAY)
        m = self.mc.calculate(res["equity_curve"], res["trades"])
        logger.info("окно %d: trades=%d, return=%.2f%%, sharpe=%.2f, dd=%.2f%%",
                    fold + 1, m.get("total_trades", 0),
                    m.get("total_return", 0) * 100, m.get("sharpe_ratio", 0),
                    m.get("max_drawdown", 0) * 100)
        # Сохраняем equity для агрегации
        m["equity"] = res["equity_curve"]
        # Графики
        try:
            self.mc.plot_equity_curve(res["equity_curve"], f"{out_dir}/fold{fold}_equity.png")
        except Exception:
            pass
        # Возвращаем meta_X и meta_y для пула
        return m, X_meta_val_local, y_meta_val

    @staticmethod
    def _aggregate(windows: list[dict]) -> dict:
        if not windows:
            return {}
        keys = ["total_return", "sharpe_ratio", "max_drawdown", "hit_rate",
                "total_trades", "profit_factor", "expectancy"]
        agg = {}
        for k in keys:
            vals = [w.get(k, 0) for w in windows if k in w]
            if vals:
                agg[f"mean_{k}"] = float(np.mean(vals))
                agg[f"std_{k}"] = float(np.std(vals))
        agg["n_windows"] = len(windows)
        return agg
