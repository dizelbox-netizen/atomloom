"""Contract tests for cash conservation, information timing and validation boundaries."""
import unittest
from unittest.mock import patch
import numpy as np
import pandas as pd

from backtest import Backtester
from config import Config
from data_loader import DataLoader
from features import FeatureEngineer
from filters import FilterManager
from main import build_path_from_nodes
from meta_model import MetaModel
from metrics import MetricsCalculator
from validation import split_training, predict_at
from walk_forward import WalkForwardValidator


def history(n=900):
    rng = np.random.default_rng(42)
    close = 100 * np.exp(np.cumsum(rng.normal(0, .01, n)))
    open_ = np.r_[close[0], close[:-1]]
    return pd.DataFrame({"open": open_, "close": close,
                         "high": np.maximum(open_, close) * 1.01,
                         "low": np.minimum(open_, close) * .99,
                         "volume": rng.integers(1000, 10000, n)},
                        index=pd.date_range("2022-01-01", periods=n, freq="D", tz="Europe/Moscow"))


def flat(n=4, direction=1, index=None):
    index = index if index is not None else pd.date_range("2026-01-05 10:00", periods=n, freq="15min")
    prices = pd.DataFrame({c: [100.] * n for c in ("open", "high", "low", "close")}, index=index)
    signals = pd.DataFrame({"direction": [direction] + [0] * (n-1), "confidence": [1.] * n,
                            "position_size_hint": [1.] * n}, index=index)
    return prices, signals, pd.Series(1., index=index)


class AccountingTests(unittest.TestCase):
    def test_flat_long_and_short_conserve_cash(self):
        for direction in (-1, 1):
            p, s, a = flat(direction=direction)
            r = Backtester(commission=0, slippage=0, allow_short=True).run(s, p, a)
            np.testing.assert_allclose(r["equity_curve"], 100000)
            self.assertEqual(r["trades"].iloc[0].pnl, 0)

    def test_signal_fills_next_bar_and_records_actual_fill(self):
        p, s, a = flat()
        p.iloc[1] = [110, 110, 110, 110]
        p.iloc[2:] = [110, 110, 110, 110]
        r = Backtester(slippage=.001).run(s, p, a)
        t = r["trades"].iloc[0]
        self.assertEqual(t.time_in, p.index[1])
        self.assertAlmostEqual(t.entry, 110.11)
        self.assertAlmostEqual(t.exit, 109.89)
        self.assertAlmostEqual(r["final_capital"] - 100000, r["trades"].pnl.sum())

    def test_intraday_signal_expires_at_a_missing_bar_or_midnight(self):
        for timestamps in [
            ["2026-01-09 10:00", "2026-01-09 10:30", "2026-01-09 10:45"],
            ["2026-01-09 23:45", "2026-01-10 00:00", "2026-01-10 00:15"],
        ]:
            with self.subTest(timestamps=timestamps):
                idx = pd.DatetimeIndex(timestamps, tz="Europe/Moscow").tz_convert("UTC")
                prices, signals, atr = flat(n=3, index=idx)
                simulator = Backtester(entry_step=pd.Timedelta(minutes=15))
                self.assertTrue(simulator.run(signals, prices, atr)["trades"].empty)
                signals.loc[idx[1], "direction"] = 1
                valid = simulator.run(signals, prices, atr)["trades"]
                self.assertEqual(valid.time_in.tolist(), [idx[2]])

    def test_entry_bar_stop_is_checked_and_stop_wins_ambiguity(self):
        p, s, a = flat()
        p.loc[p.index[1], ["high", "low"]] = [105, 95]
        r = Backtester(commission=0, slippage=0, allow_short=True).run(s, p, a)
        t = r["trades"].iloc[0]
        self.assertEqual(t.time_in, t.time_out)
        self.assertEqual(t.reason, "stop")
        self.assertEqual(t.exit, 98)

    def test_gap_stop_fills_at_available_open(self):
        p, s, a = flat()
        p.iloc[2] = [90, 90, 90, 90]
        r = Backtester(commission=0, slippage=0, allow_short=True).run(s, p, a)
        self.assertEqual(r["trades"].iloc[0].exit, 90)
        self.assertEqual(r["trades"].iloc[0].reason, "stop_gap")

    def test_borrow_charged_over_weekend(self):
        idx = pd.to_datetime(["2026-01-08", "2026-01-09", "2026-01-12"])
        p, s, a = flat(n=3, direction=-1, index=idx)
        r = Backtester(commission=0, slippage=0, short_borrow_annual=.365, allow_short=True).run(s, p, a)
        t = r["trades"].iloc[0]
        self.assertAlmostEqual(t.borrow, t.shares * 100 * .003)
        self.assertAlmostEqual(r["final_capital"] - 100000, t.pnl)

    def test_unknown_atr_cannot_use_future(self):
        p, s, a = flat()
        a.iloc[:2] = np.nan
        self.assertTrue(Backtester().run(s, p, a)["trades"].empty)

    def test_bad_indices_raise_instead_of_silent_no_trades(self):
        p, s, a = flat()
        s.index = pd.RangeIndex(len(s))
        with self.assertRaisesRegex(ValueError, "indices"):
            Backtester().run(s, p, a)

    def test_halted_days_still_record_all_equity_points(self):
        p, s, a = flat(n=5)
        s.direction = 1
        p.loc[p.index[1], "low"] = 90
        r = Backtester(commission=0, slippage=0).run(s, p, a, max_dd_day=.001)
        self.assertEqual(len(r["equity_curve"]), 5)
        self.assertEqual(len(r["trades"]), 1)

    def test_initial_equity_used_by_metrics(self):
        eq = pd.Series([999., 990.], index=pd.date_range("2026-01-01", periods=2))
        eq.attrs["initial_capital"] = 1000.
        m = MetricsCalculator().calculate(eq, pd.DataFrame())
        self.assertAlmostEqual(m["total_return"], -.01)
        self.assertAlmostEqual(m["max_drawdown"], -.01)
        self.assertIsNone(m["annual_return"])


class FeatureTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.raw = history()
        cls.fe = FeatureEngineer(Config())

    def test_inference_keeps_latest_and_training_drops_future_labels(self):
        f = self.fe.build_features(self.raw)
        tr = self.fe.build_all(self.raw)
        self.assertEqual(f.index[-1], self.raw.index[-1])
        self.assertEqual(tr.index[-1], self.raw.index[-11])
        self.assertNotIn("target", f)
        self.assertNotIn("target_end", self.fe.feature_columns(tr))

    def test_prefix_invariance(self):
        full = self.fe.build_features(self.raw)
        prefix = self.fe.build_features(self.raw.iloc[:600])
        pd.testing.assert_frame_equal(prefix, full.loc[prefix.index])

    def test_flat_positive_volume_candle_keeps_feature_window(self):
        raw = self.raw.copy()
        flat_at = len(raw) - 3
        price = raw.close.iloc[flat_at]
        raw.loc[raw.index[flat_at], ["open", "high", "low", "close"]] = price
        features = self.fe.build_features(raw)
        self.assertTrue(raw.index[-3:].isin(features.index).all())

    def test_time_features_and_path_use_moscow_dates(self):
        raw = self.raw.iloc[:1].copy()
        raw.index = pd.DatetimeIndex(["2026-11-18 07:15"], tz="UTC")
        features = self.fe.add_time_features(raw)
        self.assertEqual(int(features.is_first_30min.iloc[0]), 1)
        self.assertEqual(int(features.minutes_to_close.iloc[0]), 765)
        path, issue = build_path_from_nodes(pd.Timestamp("2026-11-18 20:30", tz="UTC"), 100,
                                            {1: (-.02, .01, .03), 3: (-.03, .01, .04)})
        self.assertEqual(issue, "passed")
        self.assertEqual([point["time"] for point in path], ["2026-11-18T23:45:00+03:00"])

    def test_walk_forward_uses_timestamps_and_train_only_labels(self):
        wf = WalkForwardValidator(Config())
        tr, te, _ = wf.prepare_window(self.raw.iloc[:650], self.raw.iloc[670:], history=self.raw)
        self.assertTrue((tr.target_end < self.raw.index[650]).all())
        self.assertEqual(te.index[0], self.raw.index[670])
        self.assertEqual(te.index[-1], self.raw.index[-1])
        altered = self.raw.copy()
        altered.loc[self.raw.index[670]:, "close"] *= 2
        tr2, _, _ = wf.prepare_window(altered.iloc[:650], altered.iloc[670:], history=altered)
        pd.testing.assert_frame_equal(tr, tr2)

    def test_inner_labels_do_not_cross_partition(self):
        fit, val, meta = split_training(self.fe.build_all(self.raw))
        self.assertLess(fit.target_end.max(), val.index[0])
        self.assertLess(val.target_end.max(), meta.index[0])

    def test_filters_use_raw_adx_and_allow_exchange_weekend_bars(self):
        index = pd.date_range("2026-01-09", periods=3)
        df = pd.DataFrame({"close_raw": [100.] * 3, "adx": [0.] * 3,
                           "adx_raw": [30.] * 3}, index=index)
        flags = FilterManager().apply_all_per_bar(df, Config())
        self.assertTrue(flags.allow_trade.all())
        with self.assertRaisesRegex(ValueError, "adx_raw"):
            FilterManager().apply_all_per_bar(df.drop(columns="adx_raw"), Config())

    def test_embargo_is_bars_not_fifteen_minutes(self):
        train, test = next(DataLoader.split_walk_forward(self.raw, 300, 50, 50, 10))
        self.assertEqual((test.index[0] - train.index[-1]).days, 11)


class MetaTests(unittest.TestCase):
    def test_index_preserved_and_single_class_abstains(self):
        m = MetaModel()
        idx = pd.date_range("2026-01-01", periods=3)
        x = m.prepare_meta_features({"x": np.array([.01, .01, .01])}, idx)
        m.fit(x, np.ones(3))
        prediction = m.predict(x)
        self.assertTrue(prediction.index.equals(idx))
        self.assertTrue((prediction.confidence == 0).all())
        with self.assertRaisesRegex(ValueError, "direction"):
            m.meta_label(np.array([.1]))

    def test_filters_cannot_be_applied_by_unrelated_row_number(self):
        idx = pd.date_range("2026-01-01", periods=2)
        out = pd.DataFrame({"confidence": [1., 1.]}, index=idx)
        with self.assertRaisesRegex(ValueError, "indices"):
            MetaModel().decide(out, pd.DataFrame({"allow_trade": [True, True]}))

    def test_prediction_gets_sequence_history(self):
        class Sequence:
            def predict(self, values):
                return np.r_[np.full(2, np.nan), values[2:, 0]]
        frame = pd.DataFrame({"x": [1., 2., 3., 4.]}, index=pd.date_range("2026-01-01", periods=4))
        np.testing.assert_allclose(predict_at(Sequence(), frame, frame.index[-1:]), [4])


if __name__ == "__main__":
    unittest.main()
