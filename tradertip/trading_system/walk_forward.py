"""Chronological validation: purged fit/early-stop/meta partitions and causal execution.

Each fold fits the historical no-buy filter on training data and reports a paired
portfolio-path comparison with and without that filter on the same test bars.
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
from validation import split_training, predict_at
from entry_regimes import EntryRegimeFilter

logger = logging.getLogger("ai2.walkforward")


class WalkForwardValidator:
    """Разбивает данные на окна, обучает ансамбль, валидирует на OOS и бэктестит."""

    def __init__(self, cfg) -> None:
        self.cfg = cfg
        self.fe = FeatureEngineer(cfg)
        self.fm = FilterManager()
        self.mc = MetricsCalculator()

    def run(self, data: pd.DataFrame, index_df: Optional[pd.DataFrame] = None,
            models_dir: str = "models", out_dir: str = "out") -> dict:
        cfg = self.cfg
        windows: list[dict] = []
        all_equity: list[pd.Series] = []
        failed = []
        Path(models_dir).mkdir(parents=True, exist_ok=True)
        Path(out_dir).mkdir(parents=True, exist_ok=True)
        folds = list(DataLoader.split_walk_forward(
            data, cfg.TRAIN_SIZE_DAYS, cfg.TEST_SIZE_DAYS, cfg.STEP_DAYS, cfg.EMBARGO_BARS))
        if not folds:
            logger.warning("walk-forward: ни одного окна (мало данных)")
            return {"windows": [], "aggregate": {}, "status": "insufficient_data"}
        for i, (train, test) in enumerate(folds):
            logger.info("окно %d/%d: train %s...%s (%d), test %s...%s (%d)",
                        i + 1, len(folds), train.index[0].date(), train.index[-1].date(),
                        len(train), test.index[0].date(), test.index[-1].date(), len(test))
            try:
                m, meta_X, meta_y = self._run_window(
                    train, test, index_df, models_dir, out_dir, i, data)
            except Exception as e:
                logger.exception("окно %d упало: %s", i + 1, e)
                failed.append({"fold": i, "error": str(e)})
                continue
            windows.append(m)
            if m.get("equity") is not None:
                eq = m.pop("equity")
                previous = all_equity[-1].iloc[-1] if all_equity else 100000.
                all_equity.append(eq * (previous / eq.attrs["initial_capital"]))
        agg = self._aggregate(windows)
        agg["total_trades"] = sum(w.get("total_trades", 0) for w in windows)
        agg["compounded_return"] = float(all_equity[-1].iloc[-1] / 100000 - 1) if all_equity else 0.
        agg["no_buy_bars"] = sum(w.get("no_buy_bars", 0) for w in windows)
        agg["expected_windows"] = len(folds)
        agg["failed_windows"] = len(failed)
        agg["validation_complete"] = not failed and bool(windows)
        return {"windows": windows, "aggregate": agg,
                "status": "failed" if failed else "complete", "failures": failed,
                "equity": pd.concat(all_equity).sort_index() if all_equity else pd.Series(dtype=float)}

    def _run_window(self, train: pd.DataFrame, test: pd.DataFrame,
                    index_df: Optional[pd.DataFrame], models_dir: str, out_dir: str,
                    fold: int, history: Optional[pd.DataFrame] = None) -> tuple[dict, Optional[pd.DataFrame], Optional[np.ndarray]]:
        """Одно окно: признаки → обучение → мета → фильтры → бэктест.

        Returns:
            (метрики окна, meta_X для пула, meta_y для пула)
        """
        cfg = self.cfg
        tr, te, full = self.prepare_window(train, test, index_df, history)
        if len(tr) < 200 or len(te) < 30:
            raise ValueError(f"мало строк после признаков (train={len(tr)}, test={len(te)})")
        feats = self.fe.feature_columns(tr)
        fit, validation, calibration = split_training(tr)
        models = build_models(cfg)
        preds_val: dict[str, np.ndarray] = {}
        preds_te: dict[str, np.ndarray] = {}
        for mdl in models:
            mdl.fit(fit[feats].values, fit.target.values, validation[feats].values, validation.target.values)
            preds_te[mdl.name] = predict_at(mdl, full[feats], te.index)
            preds_val[mdl.name] = predict_at(mdl, full.loc[:train.index[-1], feats], calibration.index)
            mdl.save(Path(models_dir) / f"fold{fold}_{mdl.name}.pkl")
        # Calibration labels are disjoint from model fitting/early stopping.
        # Временная мета-модель для этого окна (для бэктеста)
        meta = MetaModel(cfg.META_MODEL_TYPE, cfg.META_THRESHOLD)
        X_meta_val_local = meta.prepare_meta_features(preds_val, calibration.index)
        dir_val = np.sign(X_meta_val_local["mean_pred"].values)
        y_meta_val = meta.meta_label(
            calibration.future_return.values, direction=dir_val,
            commission=cfg.COMMISSION_PCT, slippage=cfg.SLIPPAGE_PCT)
        meta.fit(X_meta_val_local, y_meta_val)
        # Прогноз на test
        X_meta_te = meta.prepare_meta_features(preds_te, te.index)
        meta_out = meta.predict(X_meta_te)
        # ИСПРАВЛЕНО: per-bar фильтры (DataFrame)
        flags_df = self.fm.apply_all_per_bar(full, cfg).loc[te.index]
        decided = meta.decide(meta_out, flags_df, hard_filters=cfg.HARD_FILTERS)
        step = pd.Timedelta(cfg.TIMEFRAME) if cfg.CONTINUOUS_LABELS else None
        regime = EntryRegimeFilter(cfg.FORECAST_HORIZON, cfg.COMMISSION_PCT, cfg.SLIPPAGE_PCT, bar_step=step)
        regime.fit(train.loc[:fit.index[-1]])
        regime_source = history.loc[:test.index[-1]] if history is not None else pd.concat([train, test])
        veto = regime.evaluate(regime_source).loc[te.index]
        unrestricted = decided.copy()
        decided = regime.apply(decided, veto)
        # Missing inference features suppress a decision, while the original
        # market bar still participates in stop/target checks and valuations.
        bt = Backtester(initial_capital=100000, commission=cfg.COMMISSION_PCT,
                        slippage=cfg.SLIPPAGE_PCT, stop_loss_atr=cfg.STOP_LOSS_ATR_MULT,
                        take_profit_atr=cfg.TAKE_PROFIT_ATR_MULT,
                        kelly_fraction=cfg.KELLY_FRACTION, max_position_pct=cfg.MAX_POSITION_PCT,
                        allow_short=cfg.ALLOW_SHORT, risk_per_trade=cfg.RISK_PER_TRADE,
                        short_borrow_annual=cfg.SHORT_BORROW_ANNUAL, entry_step=step)
        atr_raw = te["atr_raw" if "atr_raw" in te.columns else "atr"].reindex(test.index)
        res = bt.run(decided.reindex(test.index, fill_value=0), test, atr_raw,
                     max_dd_day=cfg.MAX_DRAWDOWN_DAY_PCT, max_trades_day=cfg.MAX_TRADES_PER_DAY)
        m = self.mc.calculate(res["equity_curve"], res["trades"])
        baseline = bt.run(unrestricted.reindex(test.index, fill_value=0), test, atr_raw,
                          max_dd_day=cfg.MAX_DRAWDOWN_DAY_PCT, max_trades_day=cfg.MAX_TRADES_PER_DAY)
        m["without_no_buy"] = self.mc.calculate(baseline["equity_curve"], baseline["trades"])
        m["no_buy_periods"] = regime.periods(veto)
        m["no_buy_bars"] = int(veto.no_buy.sum())
        m["regime_statistics"] = regime.stats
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
        # Return calibration evidence for diagnostics; never refit using test labels.
        return m, X_meta_val_local, y_meta_val

    def prepare_window(self, train, test, index_df=None, history=None):
        if train.empty or test.empty or train.index[-1] >= test.index[0]:
            raise ValueError("train must precede test")
        # Compute labels using train alone: no test price can label a training row.
        tr = self.fe.build_all(train, index_df)
        source = history if history is not None else pd.concat([train, test])
        source = source.loc[train.index[0]:test.index[-1]]
        full = self.fe.build_features(source, index_df)
        te = full.loc[full.index.intersection(test.index)]
        if len(tr) and (tr.target_end >= test.index[0]).any():
            raise ValueError("training label reaches test period")
        return tr, te, full

    @staticmethod
    def _aggregate(windows: list[dict]) -> dict:
        if not windows:
            return {}
        keys = ["total_return", "sharpe_ratio", "max_drawdown", "hit_rate",
                "total_trades", "profit_factor", "expectancy"]
        agg = {}
        for k in keys:
            vals = [w[k] for w in windows if w.get(k) is not None]
            if vals:
                agg[f"mean_{k}"] = float(np.mean(vals))
                agg[f"std_{k}"] = float(np.std(vals))
        agg["n_windows"] = len(windows)
        return agg
