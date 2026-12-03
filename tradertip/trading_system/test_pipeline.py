"""Integration checks use isolated files and synthetic data, never a broker."""
import tempfile
import hashlib
import unittest
from pathlib import Path
from unittest.mock import patch

import numpy as np
import pandas as pd

from backtest import Backtester
from config import Config
from data_loader import DataLoader
from features import FeatureEngineer, rolling_autocorrelation
from models import PathQuantiles, build_models
from test_causality import history
from walk_forward import WalkForwardValidator


class PipelineTests(unittest.TestCase):
    def test_batched_autocorrelation_matches_window_correlation_and_preserves_gaps(self):
        values = pd.Series(np.random.default_rng(314).normal(size=4700) * .004)
        values.iloc[30:100] = 0
        values.iloc[4500] = np.nan
        for lag in (1, 5):
            with np.errstate(invalid="ignore", divide="ignore"):
                expected = values.rolling(60).apply(lambda row: row.autocorr(lag))
            actual = rolling_autocorrelation(values, 60, lag)
            np.testing.assert_allclose(actual, expected.to_numpy(), atol=2e-14, equal_nan=True)
            np.testing.assert_allclose(actual[:4400], rolling_autocorrelation(values.iloc[:4400], 60, lag), equal_nan=True)
            self.assertTrue(np.isnan(actual[4500:4560]).all())

    def test_horizon_excludes_missing_bars_and_next_trading_date(self):
        times = pd.DatetimeIndex(["2026-10-01 23:00", "2026-10-01 23:15", "2026-10-01 23:45",
                                  "2026-10-02 00:00", "2026-10-02 00:15"], tz="Europe/Moscow")
        closes = np.array([100., 101., 104., 110., 111.])
        frame = pd.DataFrame({"close": closes}, index=times)
        labels = FeatureEngineer(Config(CONTINUOUS_LABELS=True)).add_target(frame.copy(), 1)
        self.assertEqual(labels.index.tolist(), [times[0], times[3]])
        self.assertEqual(labels.target_end.tolist(),
                         [times[1] + pd.Timedelta(minutes=15), times[4] + pd.Timedelta(minutes=15)])
        pq = PathQuantiles([1], index=times, step=pd.Timedelta(minutes=15))
        np.testing.assert_allclose(pq.targets(closes, 1), [0.01, np.nan, np.nan, 1 / 110, np.nan])

    def test_forecast_quality_measures_later_horizons_and_refuses_flat_model(self):
        step = pd.Timedelta(minutes=15)
        times = pd.date_range("2026-10-01", periods=8 * 96, freq=step, tz="Europe/Moscow")
        X = np.arange(len(times), dtype=float)[:, None]
        prices = 100 + np.arange(len(times)) * .01
        pq = PathQuantiles([2], index=times, step=step)
        truth = pq.targets(prices, 2)
        calibration_end = 4 * 96
        eval_origins = pq.non_overlapping_origins(X, truth, 2, calibration_end, len(prices))
        self.assertGreaterEqual(len(eval_origins), 20)
        self.assertTrue((np.diff(eval_origins) >= 2).all())

        class Model:
            def __init__(self):
                self.seen = []
                self.scale = 1.

            def predict(self, data):
                indices = data[:, 0].astype(int)
                self.seen.extend(indices)
                return truth[indices] * self.scale

        mdl = Model()
        pq.models[2] = mdl
        pq.calibrate_bands(X, prices, 2 * 96, calibration_end)
        self.assertTrue(all(i + 2 < calibration_end for i in mdl.seen))
        mdl.seen.clear()
        good = pq.validate(X, prices, calibration_end)[2]
        self.assertEqual(good["status"], "passed", good)
        self.assertEqual(good["coverage"], 1.)
        self.assertTrue(all(i >= calibration_end for i in mdl.seen))
        mdl.scale = 0.
        self.assertEqual(pq.validate(X, prices, calibration_end)[2]["status"], "no_baseline_improvement")

    def test_csv_rejects_ambiguous_or_invalid_data(self):
        good = history(5)
        bad = [good.iloc[[0, 1, 1, 3, 4]], good.iloc[::-1]]
        for column, value in [("close", np.nan), ("volume", -1), ("high", 1), ("low", np.inf)]:
            frame = good.copy()
            frame.iloc[2, frame.columns.get_loc(column)] = value
            bad.append(frame)
        with tempfile.TemporaryDirectory() as tmp:
            path = Path(tmp) / "bars.csv"
            for frame in bad:
                frame[["open", "high", "low", "close", "volume"]].set_axis(frame.index.map(lambda at: at.isoformat())).to_csv(path, index_label="date")
                body = path.read_bytes()
                path.write_bytes(b"# tradertip-declared-shares-csv-v1 sha256=" + hashlib.sha256(body).hexdigest().encode() + b"\n" + body)
                with self.assertRaises(ValueError):
                    DataLoader.load_csv(str(path))
            good[["open", "high", "low", "close", "volume"]].set_axis(good.index.map(lambda at: at.isoformat())).to_csv(path, index_label="date")
            body = path.read_bytes()
            path.write_bytes(b"# tradertip-declared-shares-csv-v1 sha256=" + hashlib.sha256(body).hexdigest().encode() + b"\n" + body)
            self.assertEqual(len(DataLoader.load_csv(str(path))), len(good))

    def test_path_horizon_does_not_compress_missing_features(self):
        X = np.arange(20., dtype=float).reshape(-1, 1)
        X[3] = np.nan
        closes = 100 + np.arange(20.) ** 2
        class Model:
            def fit(self, x, y):
                self.x, self.y = x, y
        model = Model()
        pq = PathQuantiles([2])
        with patch.object(pq, "_make", return_value=model):
            pq.fit(X, closes, 12)
        times = model.x[:, 0].astype(int)
        self.assertNotIn(3, times)
        np.testing.assert_allclose(model.y, closes[times+2]/closes[times]-1)
        self.assertLess((times+2).max(), 12)

    def test_path_with_one_training_row_skips_fit_and_reports_unavailable(self):
        values = np.arange(4., dtype=float)[:, None]
        prices = np.array([100., 101., 102., 103.])
        path = PathQuantiles([2])
        with patch.object(path, "_make") as make_model:
            path.fit(values, prices, cut=3)
        make_model.assert_not_called()
        path.calibrate_bands(values, prices, cut=3, end=4)
        self.assertEqual(path.validate(values, prices, cut=4)[2]["status"], "insufficient_training")
        self.assertEqual(path.predict_last_nodes(values[-1:]), {})

    def test_complete_walk_forward_window_with_real_tabular_model(self):
        cfg = Config()
        cfg.LGBM_PARAMS.update(n_estimators=8, n_jobs=1, verbosity=-1)
        data = history(1050)
        wf = WalkForwardValidator(cfg)
        from models import LightGBMModel
        with tempfile.TemporaryDirectory() as tmp, \
                patch("walk_forward.build_models", return_value=[LightGBMModel(cfg.LGBM_PARAMS)]), \
                patch.object(wf.mc, "plot_equity_curve"):
            metrics, meta_x, meta_y = wf._run_window(data.iloc[:900], data.iloc[910:], None, tmp, tmp, 0, data)
            self.assertTrue((Path(tmp) / "fold0_lgbm.pkl").exists())
        self.assertGreater(len(meta_x), 20)
        self.assertEqual(len(meta_x), len(meta_y))
        self.assertEqual(metrics["equity"].index[0], data.index[910])
        self.assertTrue(np.isfinite(metrics["equity"]).all())
        self.assertIn("without_no_buy", metrics)

    def test_walk_forward_keeps_stop_bar_without_inference_features(self):
        from models import LightGBMModel

        cfg = Config()
        cfg.LGBM_PARAMS.update(n_estimators=4, n_jobs=1, verbosity=-1)
        data = history(1050)
        test = data.iloc[910:].copy()
        test.loc[test.index[:3], ["open", "high", "low", "close"]] = 100.
        stop_at = test.index[2]
        test.loc[stop_at, "low"] = 1.
        data.loc[test.index] = test
        wf = WalkForwardValidator(cfg)
        prepare = wf.prepare_window
        backtest = Backtester.run
        outcomes = []

        def omit_feature_bar(*args):
            tr, te, full = prepare(*args)
            return tr, te.drop(stop_at), full.drop(stop_at)

        def select_first(meta, flags, **kwargs):
            positions = pd.DataFrame({"direction": 0, "confidence": 1., "position_size_hint": 1.}, index=meta.index)
            positions.loc[test.index[0], "direction"] = 1
            return positions

        def record(bt, signals, prices, atr, **kwargs):
            outcome = backtest(bt, signals, prices, atr, **kwargs)
            outcomes.append(outcome)
            return outcome

        with tempfile.TemporaryDirectory() as tmp, \
                patch.object(wf, "prepare_window", side_effect=omit_feature_bar), \
                patch("walk_forward.build_models", return_value=[LightGBMModel(cfg.LGBM_PARAMS)]), \
                patch("walk_forward.MetaModel.decide", side_effect=select_first), \
                patch("walk_forward.EntryRegimeFilter.apply", side_effect=lambda signals, veto: signals), \
                patch.object(Backtester, "run", autospec=True, side_effect=record), \
                patch.object(wf.mc, "plot_equity_curve"):
            wf._run_window(data.iloc[:900], test, None, tmp, tmp, 0, data)

        self.assertEqual(len(outcomes), 2)
        for outcome in outcomes:
            trade = outcome["trades"].iloc[0]
            self.assertEqual((trade.time_in, trade.time_out, trade.reason), (test.index[1], stop_at, "stop"))
            pd.testing.assert_index_equal(outcome["equity_curve"].index, test.index)

    def test_available_model_adapters_fit_predict_and_reload(self):
        cfg = Config()
        cfg.LGBM_PARAMS.update(n_estimators=5, n_jobs=1, verbosity=-1)
        cfg.TCN_PARAMS.update(seq_len=8, num_channels=[4, 4], dilations=[1, 2], max_epochs=1, batch_size=32)
        cfg.ATTENTION_PARAMS.update(seq_len=8, d_model=8, n_heads=2, num_layers=1, max_epochs=1, batch_size=32)
        rng = np.random.default_rng(42)
        X = rng.normal(size=(140, 4))
        y = .01 * X[:, 0]
        X[:, 1] *= 1e6
        with tempfile.TemporaryDirectory() as tmp:
            for model, restored in zip(build_models(cfg), build_models(cfg), strict=True):
                model.fit(X[:90], y[:90], X[90:120], y[90:120])
                expected = model.predict(X)[-10:]
                self.assertTrue(np.isfinite(expected).all(), model.name)
                path = Path(tmp) / (model.name + ".pkl")
                model.save(path)
                restored.load(path)
                np.testing.assert_allclose(restored.predict(X)[-10:], expected, rtol=1e-5, atol=1e-8)


if __name__ == "__main__":
    unittest.main()
