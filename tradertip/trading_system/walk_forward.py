"""Walk-forward валидация всей системы с purge/embargo между train и test."""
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
        """Границы purge: из train удаляются последние embargo_bars перед test_start."""
        gap = pd.Timedelta(minutes=15 * embargo_bars)
        return train_end - gap, test_start + gap

    def run(self, data: pd.DataFrame, index_df: Optional[pd.DataFrame] = None,
            models_dir: str = "models", out_dir: str = "out") -> dict:
        """Полный walk-forward цикл.

        Args:
            data: OHLCV одного тикера (DatetimeIndex).
            index_df: опциональный OHLCV индекса (кросс-актив признаки).
        Returns:
            {"windows": [метрики окна…], "aggregate": {...}, "equity": pd.Series}
        """
        cfg = self.cfg
        windows: list[dict] = []
        all_equity: list[pd.Series] = []
        Path(models_dir).mkdir(parents=True, exist_ok=True)
        Path(out_dir).mkdir(parents=True, exist_ok=True)
        folds = list(DataLoader.split_walk_forward(
            data, cfg.TRAIN_SIZE_DAYS, cfg.TEST_SIZE_DAYS, cfg.STEP_DAYS, cfg.EMBARGO_BARS))
        if not folds:
            logger.warning("walk-forward: ни одного окна (мало данных)")
            return {"windows": [], "aggregate": {}}
        for i, (train, test) in enumerate(folds):
            logger.info("окно %d/%d: train %s…%s (%d), test %s…%s (%d)",
                        i + 1, len(folds), train.index[0].date(), train.index[-1].date(),
                        len(train), test.index[0].date(), test.index[-1].date(), len(test))
            try:
                m = self._run_window(train, test, index_df, models_dir, out_dir, i)
            except Exception as e:  # noqa: BLE001 — окно не должно ронять валидацию
                logger.exception("окно %d упало: %s", i + 1, e)
                continue
            windows.append(m)
            if m.get("equity") is not None:
                all_equity.append(m.pop("equity"))
        agg = self._aggregate(windows)
        return {"windows": windows, "aggregate": agg,
                "equity": pd.concat(all_equity).sort_index() if all_equity else pd.Series(dtype=float)}

    def _run_window(self, train: pd.DataFrame, test: pd.DataFrame,
                    index_df: Optional[pd.DataFrame], models_dir: str, out_dir: str,
                    fold: int) -> dict:
        """Одно окно: признаки → обучение подмоделей → мета → фильтры → бэктест."""
        cfg = self.cfg
        tr = self.fe.build_all(train.copy())
        te = self.fe.build_all(test.copy())
        if len(tr) < 200 or len(te) < 30:
            raise ValueError(f"мало строк после признаков (train={len(tr)}, test={len(te)})")
        feats = self.fe.feature_columns(tr)
        X_tr, y_tr = tr[feats].values, tr["target"].values.astype(float)
        X_te, y_te = te[feats].values, te["target"].values.astype(float)
        # Валидационный хвост train (последние 20%).
        cut = int(len(X_tr) * 0.8)
        models = build_models(cfg)
        preds_val: dict[str, np.ndarray] = {}
        preds_te: dict[str, np.ndarray] = {}
        for mdl in models:
            mdl.fit(X_tr[:cut], y_tr[:cut], X_tr[cut:], y_tr[cut:])
            preds_te[mdl.name] = mdl.predict(X_te)
            preds_val[mdl.name] = mdl.predict(X_tr[cut:])
            mdl.save(Path(models_dir) / f"fold{fold}_{mdl.name}.pkl")
        # Мета-модель на ВАЛИДАЦИОННОЙ части train (meta-labeling: прибыльна ли сделка).
        meta = MetaModel(cfg.META_MODEL_TYPE, cfg.META_THRESHOLD)
        X_meta_val = meta.prepare_meta_features(preds_val)
        y_meta_val = meta.meta_label(y_tr[cut:], cfg.COMMISSION_PCT, cfg.SLIPPAGE_PCT)
        meta.fit(X_meta_val, y_meta_val)
        X_meta_te = meta.prepare_meta_features(preds_te)
        meta_out = meta.predict(X_meta_te)
        # Фильтры на test-данных (по барам — вердикт общий на окно).
        flags = self.fm.apply_all(te, equity=1e9, equity_day_start=1e9, trades_today=0, cfg=cfg)
        decided = meta.decide(meta_out, flags)
        # Бэктест на test.
        bt = Backtester(initial_capital=100000, commission=cfg.COMMISSION_PCT,
                        slippage=cfg.SLIPPAGE_PCT, stop_loss_atr=cfg.STOP_LOSS_ATR_MULT,
                        take_profit_atr=cfg.TAKE_PROFIT_ATR_MULT,
                        kelly_fraction=cfg.KELLY_FRACTION, max_position_pct=cfg.MAX_POSITION_PCT)
        res = bt.run(decided.set_index(te.index), te, te["atr"], cfg.MAX_DRAWDOWN_DAY_PCT,
                     cfg.MAX_TRADES_PER_DAY)
        metrics = self.mc.calculate(res["equity_curve"], res["trades"])
        metrics["fold"] = fold
        metrics["n_signals"] = int((decided["direction"] != 0).sum())
        metrics["blocked_reasons"] = flags["reasons_blocked"]
        metrics["equity"] = res["equity_curve"]
        self.mc.plot_equity_curve(res["equity_curve"], str(Path(out_dir) / f"fold{fold}_equity.png"))
        self.mc.plot_trades(te, res["trades"], str(Path(out_dir) / f"fold{fold}_trades.png"))
        logger.info("окно %d: OOS hit rate %.1f%%, Sharpe %.2f, сделок %d",
                    fold + 1, metrics.get("hit_rate", 0) * 100,
                    metrics.get("sharpe_ratio", 0), metrics.get("total_trades", 0))
        return metrics

    def _aggregate(self, windows: list[dict]) -> dict:
        """Средние ± std метрик по окнам."""
        keys = ["total_return", "sharpe_ratio", "sortino_ratio", "max_drawdown",
                "hit_rate", "profit_factor", "total_trades", "expectancy"]
        out: dict = {}
        for k in keys:
            vals = [w.get(k, np.nan) for w in windows if w.get(k) is not None]
            vals = [v for v in vals if np.isfinite(v)]
            if vals:
                out[k] = float(np.mean(vals))
                out[k + "_std"] = float(np.std(vals))
        return out
