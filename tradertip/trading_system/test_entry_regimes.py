import tempfile
import unittest
from unittest.mock import patch
import numpy as np
import pandas as pd

from config import Config
from data_loader import COMPLETE_M15_CONTRACT, SANDBOX_ISS_M15_CONTRACT
from entry_regimes import EntryRegimeFilter
from test_causality import history
from walk_forward import WalkForwardValidator


class RegimeTests(unittest.TestCase):
    def test_entry_screen_identifies_the_check_that_prevented_pass(self):
        from main import screen_entry

        cfg = Config()
        report = {"status": "complete", "aggregate": {"n_windows": 3, "total_trades": 100, "compounded_return": .02}}
        options = dict(verified_input=True, confidence=.6, direction=1, regime_blocked=False,
                       regime_reason="", market_blocked=False)
        for expected, report_options, overrides in [
            ("passed", {}, {}),
            ("passed", {}, {"direction": -1}),
            ("input_coverage_unconfirmed", {}, {"verified_input": False}),
            ("walk_forward_skipped", {"status": "skipped"}, {}),
            ("walk_forward_insufficient_data", {"status": "insufficient_data"}, {}),
            ("walk_forward_failed", {"status": "failed"}, {}),
            ("confidence_below_threshold", {}, {"confidence": .54}),
            ("confidence_below_threshold", {}, {"confidence": float("nan")}),
            ("regime_negative", {}, {"direction": 0, "regime_blocked": True,
                                     "regime_reason": "historically negative long return after costs"}),
            ("regime_insufficient_history", {}, {"direction": 0, "regime_blocked": True}),
            ("market_filter", {}, {"direction": 0, "market_blocked": True}),
            ("no_direction", {}, {"direction": 0}),
            ("too_few_windows", {"aggregate": {**report["aggregate"], "n_windows": 2}}, {}),
            ("too_few_trades", {"aggregate": {**report["aggregate"], "total_trades": 99}}, {}),
            ("nonpositive_return", {"aggregate": {**report["aggregate"], "compounded_return": -.01}}, {}),
        ]:
            with self.subTest(expected=expected):
                actual = screen_entry(cfg, {**report, **report_options}, **{**options, **overrides})
                self.assertEqual(actual["reason"], expected)
                self.assertEqual((actual["minimum_windows"], actual["minimum_trades"]), (3, 100))

    def test_no_labels_from_incomplete_future_and_no_future_fit_dependency(self):
        data = history(1400)
        r = EntryRegimeFilter(min_samples=3).fit(data.iloc[:1000])
        before = r.evaluate(data.iloc[:1100]).copy()
        changed = data.copy()
        changed.iloc[1100:, changed.columns.get_indexer(["open", "high", "low", "close"])] *= 2
        after = r.evaluate(changed).iloc[:1100]
        pd.testing.assert_frame_equal(before, after)
        r2 = EntryRegimeFilter(min_samples=3).fit(changed.iloc[:1000])
        self.assertEqual(r.stats, r2.stats)
        self.assertLessEqual(sum(x["samples"] for x in r.stats.values()), (1000-10)//10)

    def test_insufficient_history_abstains_without_blocking_short_reduction_semantics(self):
        data = history(70)
        r = EntryRegimeFilter().fit(data)
        decisions = r.evaluate(data).tail(3)
        self.assertTrue(decisions.no_buy.all())
        signals = pd.DataFrame({"direction": [1, -1, 0], "confidence": [1., 1., 1.],
                                "position_size_hint": [1., 1., 1.]}, index=decisions.index)
        actual = r.apply(signals, decisions)
        self.assertEqual(actual.direction.tolist(), [0, -1, 0])
        self.assertEqual(signals.direction.tolist(), [1, -1, 0])

    def test_negative_regime_and_periods_are_explained(self):
        data = history(700)
        r = EntryRegimeFilter().fit(data)
        state = r.states(data).iloc[-1]
        r.stats[state] = {"samples": 100, "mean_net": -.01, "upper_99": -.002}
        decision = r.evaluate(data).tail(1)
        self.assertTrue(decision.no_buy.iloc[0])
        self.assertIn("negative", decision.reason.iloc[0])
        periods = r.periods(decision)
        self.assertEqual(periods[0]["from"], data.index[-1].isoformat())
        self.assertEqual(periods[0]["effective"], "next_bar_open")

    def test_failed_fold_is_never_reported_as_success(self):
        cfg = Config(TRAIN_SIZE_DAYS=600, TEST_SIZE_DAYS=100, STEP_DAYS=100)
        wf = WalkForwardValidator(cfg)
        with tempfile.TemporaryDirectory() as tmp, patch.object(wf, "_run_window", side_effect=ValueError("broken model")):
            result = wf.run(history(1000), models_dir=tmp, out_dir=tmp)
        self.assertEqual(result["status"], "failed")
        self.assertFalse(result["aggregate"]["validation_complete"])
        self.assertGreater(len(result["failures"]), 0)

    def test_current_prediction_uses_latest_bar_and_never_auto_approves(self):
        from main import FeatureEngineer, predict_ticker
        calls = []

        class Model:
            name = "stub"
            def fit(self, *args):
                pass
            def predict(self, X):
                calls.append(len(X))
                # With only the last row, this deliberately rejects missing sequence context.
                if len(X) < 60:
                    raise ValueError("missing context")
                return np.full(len(X), .01)
        class PathModel:
            def __init__(self, *args):
                pass
            def fit(self, *args):
                pass
            def calibrate_bands(self, *args):
                pass
            def validate(self, *args):
                return {10: {"status": "no_baseline_improvement"}}
            def predict_last_nodes(self, X):
                if not np.isfinite(X).all():
                    raise ValueError("path received no usable observation")
                return {10: (-.01, .01, .03)}
        cfg = Config()
        cfg._skip_wf = True
        data = history(900)
        data.attrs["source_contract"] = COMPLETE_M15_CONTRACT
        with patch("main.build_models", return_value=[Model()]), patch("main.PathQuantiles", PathModel):
            result = predict_ticker(cfg, data, ticker="TEST")
        self.assertEqual(len(calls), 1, "calibration and latest bar should share one model pass")
        self.assertEqual(result["source_bar"], data.index[-1].isoformat())
        self.assertEqual(result["as_of"], (data.index[-1] + pd.Timedelta(cfg.TIMEFRAME)).isoformat())
        self.assertEqual(result["source_close"], float(data["close"].iloc[-1]))
        self.assertEqual(result["expected_return_horizon_minutes"], cfg.FORECAST_HORIZON * 15)
        self.assertFalse(result["meta_pass"])
        self.assertEqual(result["entry_check"]["reason"], "walk_forward_skipped")
        self.assertEqual(result["execution_approval"], "research_only")
        self.assertEqual(result["forecast"], [])
        self.assertEqual(result["forecast_quality"]["status"], "no_verified_horizons")
        self.assertIn("no_buy_reason", result)

        data.attrs["source_contract"] = "declared-share-volume-v1"
        with patch("main.build_models", return_value=[Model()]), patch("main.PathQuantiles", PathModel), \
                patch.object(PathModel, "validate", return_value={10: {"status": "passed"}}):
            legacy = predict_ticker(cfg, data, ticker="TEST")
        self.assertEqual(legacy["forecast"], [])
        self.assertEqual(legacy["forecast_quality"]["status"], "input_coverage_unconfirmed")
        self.assertEqual(legacy["entry_check"]["reason"], "input_coverage_unconfirmed")

        original_features = FeatureEngineer.build_features

        def missing_last_feature_row(self, frame, index_df=None):
            return original_features(self, frame, index_df).iloc[:-1]

        data.iloc[-1, data.columns.get_indexer(["open", "high", "low", "close"])] *= 2
        with patch.object(FeatureEngineer, "build_features", missing_last_feature_row):
            with self.assertRaisesRegex(ValueError, "latest market bar has no valid feature vector"):
                predict_ticker(cfg, data, ticker="TEST")

    def test_forecast_path_contains_only_evaluated_horizons(self):
        from main import build_path_from_nodes
        at = pd.Timestamp("2026-11-02 10:00", tz="Europe/Moscow")
        nodes = {2: (-.02, .01, .04)}
        path, issue = build_path_from_nodes(at, 100, nodes)
        self.assertEqual(issue, "passed")
        self.assertEqual(path, [
            {"time": "2026-11-02T10:30:00+03:00", "price": 101., "lo": 98., "hi": 104.}
        ])
        self.assertEqual(build_path_from_nodes(at, 100, {2: (.03, .01, .04)}),
                         ([], "invalid_forecast_values"))
        self.assertEqual(build_path_from_nodes(at.replace(hour=23, minute=45), 100, nodes),
                         ([], "outside_observation_day"))

    def test_sandbox_chart_reuses_prior_sessions_and_recalculates_the_latest_features(self):
        from main import predict_ticker

        fits, path_fits, inference = [], [], []

        class Model:
            name = "stub"

            def fit(self, *inputs):
                fits.append(inputs)

            def predict(self, features):
                return np.full(len(features), .01)

        class PathModel:
            def __init__(self, horizons, params, index, step):
                self.index = index

            def fit(self, features, closes, cut):
                path_fits.append((self.index, features, closes, cut))

            def calibrate_bands(self, features, closes, cut, evaluation_cut):
                self.calibration_cut = evaluation_cut

            def validate(self, features, closes, cut):
                if cut != self.calibration_cut:
                    raise ValueError("calibration and evaluation boundaries disagree")
                return {10: {"status": "no_baseline_improvement", "samples": len(closes) - cut}}

            def predict_last_nodes(self, features):
                inference.append(features)
                return {10: (-.01, .01, .03)}

            def predict_market_nodes(self, features, calibrated):
                return {**calibrated, 24: (.02, .02, .02)}

        cfg = Config(CONTINUOUS_LABELS=True)
        cfg._skip_wf = True
        bars = history(1200)
        bars.index = pd.date_range(end="2026-11-21 14:00", periods=len(bars), freq="15min", tz="Europe/Moscow")
        bars.attrs["source_contract"] = SANDBOX_ISS_M15_CONTRACT
        with patch("main.build_models", side_effect=lambda cfg: [Model()]), patch("main.PathQuantiles", PathModel):
            earlier = predict_ticker(cfg, bars.iloc[:-1], ticker="TEST")
            later = predict_ticker(cfg, bars, ticker="TEST")
        for result in (earlier, later):
            self.assertEqual(result["entry_check"]["reason"], "sandbox_independent_review_required")
            self.assertEqual(result["execution_approval"], "research_only")
            self.assertFalse(result["meta_pass"])
            self.assertEqual(result["forecast"], [])
            research = result["market_research_path"]
            self.assertEqual(len(research), 2)
            self.assertEqual(set(research[1]), {"time", "price"})
            self.assertEqual(pd.Timestamp(research[1]["time"]) - pd.Timestamp(result["as_of"]), pd.Timedelta(hours=6))
        for first, last in zip(fits[0], fits[1], strict=True):
            np.testing.assert_array_equal(first, last)
        self.assertTrue(path_fits[0][0].equals(path_fits[1][0]))
        self.assertLess(path_fits[1][0][-1], bars.index[-1].normalize())
        for first, last in zip(path_fits[0][1:], path_fits[1][1:], strict=True):
            np.testing.assert_array_equal(first, last)
        self.assertFalse(np.array_equal(inference[0], inference[1]))
        self.assertEqual(earlier["forecast_quality"], later["forecast_quality"])
        self.assertNotEqual(earlier["source_bar"], later["source_bar"])
        self.assertEqual(later["execution_approval"], "research_only")


if __name__ == "__main__":
    unittest.main()
